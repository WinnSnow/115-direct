package rsssub

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

const tmdbScheduleCacheMaxAge = 12 * time.Hour

// tmdbFreshClient is optionally implemented by the real TMDB client so schedule
// lookups can bound cache staleness (air dates shift) without widening TMDBClient.
type tmdbFreshClient interface {
	DetailsFresh(ctx context.Context, kind string, id int64, maxAge time.Duration) (*tmdb.Details, error)
	SeasonFresh(ctx context.Context, id int64, number int, maxAge time.Duration) (*tmdb.SeasonDetails, error)
}

func (s *Service) tmdbDetailsFresh(ctx context.Context, kind string, id int64, maxAge time.Duration) (*tmdb.Details, error) {
	if fc, ok := s.TMDB.(tmdbFreshClient); ok {
		return fc.DetailsFresh(ctx, kind, id, maxAge)
	}
	return s.TMDB.Details(ctx, kind, id)
}

func (s *Service) tmdbSeasonFresh(ctx context.Context, id int64, number int, maxAge time.Duration) (*tmdb.SeasonDetails, error) {
	if fc, ok := s.TMDB.(tmdbFreshClient); ok {
		return fc.SeasonFresh(ctx, id, number, maxAge)
	}
	return s.TMDB.Season(ctx, id, number)
}

// ScheduleFor loads TMDB metadata (12h bounded cache) and evaluates the schedule for one subscription.
func (s *Service) ScheduleFor(ctx context.Context, sub *store.RSSSubscription, items []store.RSSItem, links []store.MediaLink, det *tmdb.Details, now time.Time) *ScheduleState {
	if sub == nil {
		return nil
	}
	if sub.SmartSchedule && sub.TMDBID > 0 && det == nil && s.TMDB != nil && (sub.TMDBKind == "tv" || sub.TMDBKind == "movie") {
		tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		d, err := s.tmdbDetailsFresh(tCtx, sub.TMDBKind, sub.TMDBID, tmdbScheduleCacheMaxAge)
		cancel()
		if err == nil {
			det = d
		}
	}
	var seasons map[int]*tmdb.SeasonDetails
	if sub.SmartSchedule && det != nil && det.Kind == "tv" {
		seasons = s.fetchSeasonScheduleMap(ctx, sub, det, buildCoveredEpisodes(sub, items, links), tmdbScheduleCacheMaxAge)
	}
	return EvaluateSchedule(sub, items, links, det, seasons, now)
}

// ScheduleState describes when a subscription should next execute a resource search
// based on TMDB episode air dates / movie release dates and current library coverage.
type ScheduleState struct {
	Mode         string     `json:"mode"` // smart_waiting | smart_window | smart_backoff | smart_upgrade | smart_tba | completed | fixed | paused
	Due          bool       `json:"due"`
	NextCheckAt  *time.Time `json:"next_check_at,omitempty"`
	NextAirDate  string     `json:"next_air_date,omitempty"`
	NextAirLabel string     `json:"next_air_label,omitempty"`
	Reason       string     `json:"reason,omitempty"`
}

func parseTMDBDate(raw string, loc *time.Location) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if len(s) < 10 {
		return time.Time{}, false
	}
	if loc == nil {
		loc = time.Local
	}
	t, err := time.ParseInLocation("2006-01-02", s[:10], loc)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func buildCoveredEpisodes(sub *store.RSSSubscription, items []store.RSSItem, links []store.MediaLink) map[int]map[int]bool {
	covered := map[int]map[int]bool{}
	mark := func(season, ep, epEnd int) {
		if season <= 0 || ep <= 0 || ep > 5000 {
			return
		}
		if sub != nil && sub.Season > 0 && season != sub.Season {
			return
		}
		if epEnd < ep || epEnd-ep > 200 {
			epEnd = ep
		}
		if covered[season] == nil {
			covered[season] = map[int]bool{}
		}
		for e := ep; e <= epEnd; e++ {
			covered[season][e] = true
		}
	}
	if sub != nil && sub.TMDBID > 0 && sub.TMDBKind == "tv" {
		for _, l := range links {
			if l.Deleted != "" || l.Unavailable || l.Suppressed != "" {
				continue
			}
			if l.Kind == "tv" && l.TMDBID == sub.TMDBID {
				mark(l.Season, l.Episode, l.EpisodeEnd)
			}
		}
	}
	for _, it := range items {
		if statusRank(normalizeEpStatus(it.Status)) >= 3 {
			mark(it.Season, it.Episode, it.EpisodeEnd)
		}
	}
	return covered
}

func isMovieCovered(sub *store.RSSSubscription, items []store.RSSItem, links []store.MediaLink) bool {
	if sub != nil && sub.TMDBID > 0 && sub.TMDBKind == "movie" {
		for _, l := range links {
			if l.Deleted != "" || l.Unavailable || l.Suppressed != "" {
				continue
			}
			if l.Kind == "movie" && l.TMDBID == sub.TMDBID {
				return true
			}
		}
	}
	for _, it := range items {
		if statusRank(normalizeEpStatus(it.Status)) >= 3 {
			return true
		}
	}
	return false
}

// relevantTMDBSeasons picks which seasons need SeasonDetails fetched for schedule/progress.
// Historical seasons that are already 100% covered in library are skipped to minimize TMDB calls.
func relevantTMDBSeasons(sub *store.RSSSubscription, det *tmdb.Details, covered map[int]map[int]bool) []int {
	if sub == nil || det == nil || det.Kind != "tv" {
		return nil
	}
	if sub.Season > 0 {
		return []int{sub.Season}
	}
	maxSeason := 0
	for _, sd := range det.Seasons {
		if sd.Number > maxSeason && sd.EpisodeCount > 0 {
			maxSeason = sd.Number
		}
	}
	needed := map[int]bool{}
	if maxSeason > 0 {
		needed[maxSeason] = true
	}
	if det.NextEpisode != nil && det.NextEpisode.Season > 0 {
		needed[det.NextEpisode.Season] = true
	}
	if det.LastEpisode != nil && det.LastEpisode.Season > 0 {
		needed[det.LastEpisode.Season] = true
	}
	for _, sd := range det.Seasons {
		if sd.Number <= 0 || sd.EpisodeCount <= 0 {
			continue
		}
		if len(covered[sd.Number]) < sd.EpisodeCount {
			needed[sd.Number] = true
		}
	}
	out := make([]int, 0, len(needed))
	for sNum := range needed {
		out = append(out, sNum)
	}
	sort.Ints(out)
	return out
}

func (s *Service) fetchSeasonScheduleMap(ctx context.Context, sub *store.RSSSubscription, det *tmdb.Details, covered map[int]map[int]bool, maxAge time.Duration) map[int]*tmdb.SeasonDetails {
	out := map[int]*tmdb.SeasonDetails{}
	if s == nil || s.TMDB == nil || sub == nil || sub.TMDBID <= 0 || det == nil || det.Kind != "tv" {
		return out
	}
	seasonNums := relevantTMDBSeasons(sub, det, covered)
	for _, sNum := range seasonNums {
		tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		sd, err := s.tmdbSeasonFresh(tCtx, sub.TMDBID, sNum, maxAge)
		cancel()
		if err == nil && sd != nil {
			out[sNum] = sd
		}
	}
	return out
}

func formatMissingBrief(eps []epAirRef) string {
	if len(eps) == 0 {
		return ""
	}
	bySeason := map[int][]int{}
	seasons := []int{}
	for _, e := range eps {
		if _, ok := bySeason[e.season]; !ok {
			seasons = append(seasons, e.season)
		}
		bySeason[e.season] = append(bySeason[e.season], e.ep)
	}
	sort.Ints(seasons)
	parts := make([]string, 0, len(seasons))
	for _, s := range seasons {
		parts = append(parts, fmt.Sprintf("S%02d %s", s, formatEpisodeRanges(bySeason[s])))
	}
	joined := strings.Join(parts, " · ")
	if len([]rune(joined)) > 36 {
		return fmt.Sprintf("缺 %d 集（如 S%02dE%02d）", len(eps), eps[0].season, eps[0].ep)
	}
	return joined
}

type epAirRef struct {
	season  int
	ep      int
	airDate string
	airTime time.Time
	hasDate bool
}

func formatIntervalText(d time.Duration) string {
	mins := int(d / time.Minute)
	if mins >= 1440 && mins%1440 == 0 {
		return fmt.Sprintf("%d 天", mins/1440)
	}
	if mins >= 60 && mins%60 == 0 {
		return fmt.Sprintf("%d 小时", mins/60)
	}
	return fmt.Sprintf("%d 分钟", mins)
}

func clampNextTime(candidate time.Time, earlier *time.Time) time.Time {
	if earlier != nil && !earlier.IsZero() && earlier.Before(candidate) {
		return *earlier
	}
	return candidate
}

// EvaluateSchedule computes the exact scheduling decision for a subscription at time now.
// Manual triggers (CheckSubscription / CheckDueSubscriptions(forceAll=true)) bypass Due=false.
func EvaluateSchedule(
	sub *store.RSSSubscription,
	items []store.RSSItem,
	links []store.MediaLink,
	det *tmdb.Details,
	seasons map[int]*tmdb.SeasonDetails,
	now time.Time,
) *ScheduleState {
	if sub == nil {
		return &ScheduleState{Mode: "paused", Due: false, Reason: "订阅无效"}
	}
	if now.IsZero() {
		now = time.Now()
	}
	loc := now.Location()
	if loc == nil {
		loc = time.Local
		now = now.In(loc)
	}
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	if sub.LastStatus == "completed" {
		return &ScheduleState{Mode: "completed", Due: false, Reason: "已完结归档，无需继续搜索"}
	}
	if !sub.Enabled {
		return &ScheduleState{Mode: "paused", Due: false, Reason: "定时巡检已暂停"}
	}

	baseInterval := time.Duration(sub.IntervalMinutes) * time.Minute
	if baseInterval < 10*time.Minute {
		baseInterval = 10 * time.Minute
	}

	// Never checked before -> run first check immediately.
	if sub.LastCheckedAt == nil {
		t := now
		mode := "smart_window"
		if !sub.SmartSchedule || sub.TMDBID <= 0 {
			mode = "fixed"
		}
		return &ScheduleState{
			Mode:        mode,
			Due:         true,
			NextCheckAt: &t,
			Reason:      "等待首次追更巡检",
		}
	}
	lastChecked := sub.LastCheckedAt.In(loc)

	// Fixed-interval fallback when smart schedule is disabled or TMDB metadata is absent.
	if !sub.SmartSchedule || sub.TMDBID <= 0 || det == nil {
		next := lastChecked.Add(baseInterval)
		return &ScheduleState{
			Mode:        "fixed",
			Due:         !now.Before(next),
			NextCheckAt: &next,
			Reason:      fmt.Sprintf("固定周期 · 每 %s巡检", formatIntervalText(baseInterval)),
		}
	}

	// Movie subscription
	if sub.TMDBKind == "movie" {
		if isMovieCovered(sub, items, links) {
			if !sub.AllowUpgrade {
				return &ScheduleState{
					Mode:   "completed",
					Due:    false,
					Reason: "电影已入库，无需继续搜索",
				}
			}
			washInterval := baseInterval
			if washInterval < 6*time.Hour {
				washInterval = 6 * time.Hour
			}
			next := lastChecked.Add(washInterval)
			return &ScheduleState{
				Mode:        "smart_upgrade",
				Due:         !now.Before(next),
				NextCheckAt: &next,
				Reason:      fmt.Sprintf("洗版低频巡检 · 每 %s", formatIntervalText(washInterval)),
			}
		}
		if relStart, ok := parseTMDBDate(det.Date, loc); ok {
			if relStart.After(todayStart) {
				next := relStart
				return &ScheduleState{
					Mode:         "smart_waiting",
					Due:          false,
					NextCheckAt:  &next,
					NextAirDate:  det.Date[:10],
					NextAirLabel: "上映日",
					Reason:       fmt.Sprintf("未到上映日，%s 00:00 自动开搜", det.Date[:10]),
				}
			}
			if now.Sub(relStart) <= 14*24*time.Hour {
				next := lastChecked.Add(baseInterval)
				return &ScheduleState{
					Mode:        "smart_window",
					Due:         !now.Before(next),
					NextCheckAt: &next,
					Reason:      fmt.Sprintf("新片上映窗口 · 每 %s巡检", formatIntervalText(baseInterval)),
				}
			}
		}
		backoff := baseInterval
		if backoff < 6*time.Hour {
			backoff = 6 * time.Hour
		}
		next := lastChecked.Add(backoff)
		return &ScheduleState{
			Mode:        "smart_backoff",
			Due:         !now.Before(next),
			NextCheckAt: &next,
			Reason:      fmt.Sprintf("等待片源低频补齐 · 每 %s巡检", formatIntervalText(backoff)),
		}
	}

	// TV subscription: evaluate exact per-episode air dates from TMDB SeasonDetails + NextEpisode.
	covered := buildCoveredEpisodes(sub, items, links)
	ended := isTMDBEnded(det)

	type epKey struct{ s, e int }
	seenEp := map[epKey]bool{}
	var allRefs []epAirRef

	seasonNums := make([]int, 0, len(seasons))
	for sNum := range seasons {
		if sNum <= 0 {
			continue
		}
		if sub.Season > 0 && sNum != sub.Season {
			continue
		}
		seasonNums = append(seasonNums, sNum)
	}
	sort.Ints(seasonNums)
	for _, sNum := range seasonNums {
		sd := seasons[sNum]
		if sd == nil {
			continue
		}
		for _, ep := range sd.Episodes {
			if ep.Number <= 0 {
				continue
			}
			k := epKey{s: sNum, e: ep.Number}
			if seenEp[k] {
				continue
			}
			seenEp[k] = true
			airT, ok := parseTMDBDate(ep.Date, loc)
			airStr := ""
			if ok {
				airStr = ep.Date[:10]
			}
			allRefs = append(allRefs, epAirRef{
				season:  sNum,
				ep:      ep.Number,
				airDate: airStr,
				airTime: airT,
				hasDate: ok,
			})
		}
	}
	// Fallback: also include det.NextEpisode if its season wasn't in seasons map.
	if det.NextEpisode != nil && det.NextEpisode.Season > 0 && det.NextEpisode.Episode > 0 {
		if sub.Season == 0 || det.NextEpisode.Season == sub.Season {
			k := epKey{s: det.NextEpisode.Season, e: det.NextEpisode.Episode}
			if !seenEp[k] {
				seenEp[k] = true
				airT, ok := parseTMDBDate(det.NextEpisode.AirDate, loc)
				airStr := ""
				if ok {
					airStr = det.NextEpisode.AirDate[:10]
				}
				allRefs = append(allRefs, epAirRef{
					season:  det.NextEpisode.Season,
					ep:      det.NextEpisode.Episode,
					airDate: airStr,
					airTime: airT,
					hasDate: ok,
				})
			}
		}
	}

	// If TMDB had no episode-level data at all, fall back gracefully to fixed interval.
	if len(allRefs) == 0 {
		if ended && !sub.AllowUpgrade && len(covered) > 0 {
			return &ScheduleState{Mode: "completed", Due: false, Reason: "全剧已完结且已入库，无需继续搜索"}
		}
		next := lastChecked.Add(baseInterval)
		return &ScheduleState{
			Mode:        "fixed",
			Due:         !now.Before(next),
			NextCheckAt: &next,
			Reason:      fmt.Sprintf("TMDB 暂无分集排期 · 每 %s巡检", formatIntervalText(baseInterval)),
		}
	}

	var freshMissing []epAirRef
	var olderMissing []epAirRef
	var newestOlderAir time.Time
	var nextUpcoming *epAirRef
	tbaCount := 0

	for i := range allRefs {
		ref := allRefs[i]
		// Always track earliest future episode (even if somehow pre-grabbed, skip covered ones for waking up).
		if covered[ref.season][ref.ep] {
			continue
		}
		if !ref.hasDate {
			tbaCount++
			continue
		}
		if ref.airTime.After(todayStart) {
			if nextUpcoming == nil || ref.airTime.Before(nextUpcoming.airTime) ||
				(ref.airTime.Equal(nextUpcoming.airTime) && (ref.season < nextUpcoming.season || (ref.season == nextUpcoming.season && ref.ep < nextUpcoming.ep))) {
				cp := ref
				nextUpcoming = &cp
			}
			continue
		}
		// Episode has aired on or before today and is NOT yet covered!
		if now.Sub(ref.airTime) <= 48*time.Hour {
			freshMissing = append(freshMissing, ref)
		} else {
			olderMissing = append(olderMissing, ref)
			if newestOlderAir.IsZero() || ref.airTime.After(newestOlderAir) {
				newestOlderAir = ref.airTime
			}
		}
	}

	var nextAirAt *time.Time
	nextAirDate := ""
	nextAirLabel := ""
	if nextUpcoming != nil {
		t := nextUpcoming.airTime
		nextAirAt = &t
		nextAirDate = nextUpcoming.airDate
		nextAirLabel = fmt.Sprintf("S%02dE%02d", nextUpcoming.season, nextUpcoming.ep)
	}

	// Priority 1: Freshly aired missing episode (air date today or within last 48 hours) -> active window!
	if len(freshMissing) > 0 {
		next := lastChecked.Add(baseInterval)
		return &ScheduleState{
			Mode:         "smart_window",
			Due:          !now.Before(next),
			NextCheckAt:  &next,
			NextAirDate:  nextAirDate,
			NextAirLabel: nextAirLabel,
			Reason:       fmt.Sprintf("播映窗口积极追新（%s）· 每 %s巡检", formatMissingBrief(freshMissing), formatIntervalText(baseInterval)),
		}
	}

	// Priority 2: Older missing episode (>48h past air date) -> gentle backoff, waking early if next episode arrives sooner.
	if len(olderMissing) > 0 {
		backoff := baseInterval
		if now.Sub(newestOlderAir) <= 14*24*time.Hour {
			if backoff < 6*time.Hour {
				backoff = 6 * time.Hour
			}
		} else {
			if backoff < 24*time.Hour {
				backoff = 24 * time.Hour
			}
		}
		next := clampNextTime(lastChecked.Add(backoff), nextAirAt)
		reason := fmt.Sprintf("缺集低频补齐（%s）· 每 %s", formatMissingBrief(olderMissing), formatIntervalText(backoff))
		if nextAirDate != "" {
			reason += fmt.Sprintf(" · 下集 %s (%s)", nextAirLabel, nextAirDate[5:])
		}
		return &ScheduleState{
			Mode:         "smart_backoff",
			Due:          !now.Before(next),
			NextCheckAt:  &next,
			NextAirDate:  nextAirDate,
			NextAirLabel: nextAirLabel,
			Reason:       reason,
		}
	}

	// Priority 3: All aired episodes are 100% covered!
	if ended && nextUpcoming == nil && tbaCount == 0 && !sub.AllowUpgrade {
		return &ScheduleState{
			Mode:   "completed",
			Due:    false,
			Reason: "全剧已完结且已入库，无需继续搜索",
		}
	}

	if nextUpcoming != nil {
		if sub.AllowUpgrade {
			washInterval := baseInterval
			if washInterval < 6*time.Hour {
				washInterval = 6 * time.Hour
			}
			next := clampNextTime(lastChecked.Add(washInterval), nextAirAt)
			return &ScheduleState{
				Mode:         "smart_upgrade",
				Due:          !now.Before(next),
				NextCheckAt:  &next,
				NextAirDate:  nextAirDate,
				NextAirLabel: nextAirLabel,
				Reason:       fmt.Sprintf("洗版低频巡检 · 每 %s（下集 %s · %s）", formatIntervalText(washInterval), nextAirLabel, nextAirDate[5:]),
			}
		}
		// Completely sleep until the exact air date 00:00 of the next episode!
		return &ScheduleState{
			Mode:         "smart_waiting",
			Due:          !now.Before(*nextAirAt),
			NextCheckAt:  nextAirAt,
			NextAirDate:  nextAirDate,
			NextAirLabel: nextAirLabel,
			Reason:       fmt.Sprintf("按排期休眠 · 等 %s 播映（%s 00:00 开搜）", nextAirLabel, nextAirDate),
		}
	}

	// No upcoming episode date announced yet (between seasons or TBA episodes).
	if sub.AllowUpgrade {
		washInterval := baseInterval
		if washInterval < 12*time.Hour {
			washInterval = 12 * time.Hour
		}
		next := lastChecked.Add(washInterval)
		return &ScheduleState{
			Mode:        "smart_upgrade",
			Due:         !now.Before(next),
			NextCheckAt: &next,
			Reason:      fmt.Sprintf("洗版低频巡检 · 每 %s（TMDB 暂无下集排期）", formatIntervalText(washInterval)),
		}
	}
	if tbaCount > 0 {
		tbaInterval := baseInterval
		if tbaInterval < 24*time.Hour {
			tbaInterval = 24 * time.Hour
		}
		next := lastChecked.Add(tbaInterval)
		return &ScheduleState{
			Mode:        "smart_tba",
			Due:         !now.Before(next),
			NextCheckAt: &next,
			Reason:      fmt.Sprintf("待定集数低频巡检 · 每 %s（TMDB 未标注播映日）", formatIntervalText(tbaInterval)),
		}
	}
	// Between seasons (Returning Series, 0 unaired/TBA episodes): do 0 resource searches;
	// TMDB metadata refreshes every 12h and will automatically wake when a new season/date is added.
	return &ScheduleState{
		Mode:   "smart_tba",
		Due:    false,
		Reason: "本季已播集齐 · 静默等待 TMDB 公布下季/下集排期",
	}
}
