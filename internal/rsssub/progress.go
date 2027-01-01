package rsssub

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type EpisodeProgressItem struct {
	Episode           int     `json:"episode"`
	Status            string  `json:"status"` // organized | organizing | downloading | failed | skipped | missing | unaired
	Quality           string  `json:"quality,omitempty"`
	Title             string  `json:"title,omitempty"`
	Error             string  `json:"error,omitempty"`
	OfflinePercent    float64 `json:"offline_percent,omitempty"`
	OfflineSpeed      float64 `json:"offline_speed,omitempty"`
	OfflinePeers      int64   `json:"offline_peers,omitempty"`
	OfflineStatusText string  `json:"offline_status_text,omitempty"`
}

type SeasonProgress struct {
	Season           int                   `json:"season"`
	TotalKnown       int                   `json:"total_known"` // aired/known episodes to track
	TMDBEpisodeCount int                   `json:"tmdb_episode_count,omitempty"`
	UnairedCount     int                   `json:"unaired_count,omitempty"`
	OrganizedCount   int                   `json:"organized_count"`
	OrganizingCount  int                   `json:"organizing_count"`
	DownloadingCount int                   `json:"downloading_count"`
	FailedCount      int                   `json:"failed_count"`
	SkippedCount     int                   `json:"skipped_count"`
	MissingCount     int                   `json:"missing_count"`
	LatestOrganized  int                   `json:"latest_organized"`
	OrganizedRanges  string                `json:"organized_ranges,omitempty"`
	ActiveRanges     string                `json:"active_ranges,omitempty"`
	MissingRanges    string                `json:"missing_ranges,omitempty"`
	Episodes         []EpisodeProgressItem `json:"episodes,omitempty"`
}

type SubscriptionProgress struct {
	Lifecycle            string           `json:"lifecycle"` // subscribing | incomplete | completed
	CatalogPending       bool             `json:"catalog_pending,omitempty"`
	TMDBStatus           string           `json:"tmdb_status,omitempty"`
	TMDBEnded            bool             `json:"tmdb_ended,omitempty"`
	TMDBTotalEpisodes    int              `json:"tmdb_total_episodes,omitempty"`
	TMDBAiredEpisodes    int              `json:"tmdb_aired_episodes,omitempty"`
	NextEpisodeText      string           `json:"next_episode_text,omitempty"`
	PosterURL            string           `json:"poster_url,omitempty"`
	TotalEpisodes        int              `json:"total_episodes"`
	OrganizedEpisodes    int              `json:"organized_episodes"`
	OrganizingEpisodes   int              `json:"organizing_episodes"`
	DownloadingEpisodes  int              `json:"downloading_episodes"`
	FailedEpisodes       int              `json:"failed_episodes"`
	MissingEpisodes      int              `json:"missing_episodes"`
	FailedLinkCount      int              `json:"failed_link_count"`
	OfflineAvgPercent    float64          `json:"offline_avg_percent,omitempty"`
	OfflineTotalSpeed    float64          `json:"offline_total_speed,omitempty"`
	LatestEpisodeLabel   string           `json:"latest_episode_label,omitempty"`
	LatestOrganizedLabel string           `json:"latest_organized_label,omitempty"`
	OrganizedSummary     string           `json:"organized_summary,omitempty"`
	ActiveSummary        string           `json:"active_summary,omitempty"`
	MissingSummary       string           `json:"missing_summary,omitempty"`
	Seasons              []SeasonProgress `json:"seasons,omitempty"`
}

type SubscriptionWithProgress struct {
	store.RSSSubscription
	Progress *SubscriptionProgress `json:"progress,omitempty"`
	Schedule *ScheduleState        `json:"schedule,omitempty"`
}

type RSSItemWithProgress struct {
	store.RSSItem
	OfflinePercent    float64 `json:"offline_percent,omitempty"`
	OfflineSpeed      float64 `json:"offline_speed,omitempty"`
	OfflinePeers      int64   `json:"offline_peers,omitempty"`
	OfflineStatusText string  `json:"offline_status_text,omitempty"`
}

// ReconcileOrganizingItems syncs rss_items currently marked "organizing" against
// local transfer_jobs status in SQLite (pure local query, <2ms, no 115 API calls)
// so the UI always sees real-time organized/failed progress immediately.
func (s *Service) ReconcileOrganizingItems(ctx context.Context) int {
	if s == nil || s.Store == nil {
		return 0
	}
	orgItems, err := s.Store.ListRSSItemsByStatus(ctx, []string{"organizing"}, 200)
	if err != nil || len(orgItems) == 0 {
		return 0
	}
	changed := 0
	for i := range orgItems {
		it := &orgItems[i]
		if it.JobID == "" {
			continue
		}
		job, jErr := s.Store.GetJob(ctx, it.JobID)
		if jErr != nil {
			continue
		}
		switch job.Status {
		case "completed":
			it.Status = "organized"
			it.Error = ""
			if s.Store.PutRSSItem(ctx, it) == nil {
				changed++
			}
		case "failed":
			it.Status = "failed"
			it.Error = job.Error
			if s.Store.PutRSSItem(ctx, it) == nil {
				changed++
			}
		}
	}
	return changed
}

// cachedOfflineTaskIndex fetches live 115 offline tasks (magnet + ed2k) with a 5-second TTL
// so UI polling stays responsive without putting pressure on 115 API rate limits.
func (s *Service) cachedOfflineTaskIndex(ctx context.Context) (map[string]pan115.OfflineTask, map[string]pan115.OfflineTask) {
	if s == nil || s.Pan == nil {
		return nil, nil
	}
	offlineProvider, ok := s.Pan.(pan115.OfflineProvider)
	if !ok {
		return nil, nil
	}
	s.offlineSnapMu.RLock()
	if time.Since(s.offlineSnapAt) < 5*time.Second && (s.offlineByHash != nil || s.offlineByURL != nil) {
		byHash, byURL := s.offlineByHash, s.offlineByURL
		s.offlineSnapMu.RUnlock()
		return byHash, byURL
	}
	s.offlineSnapMu.RUnlock()

	byHash := map[string]pan115.OfflineTask{}
	byURL := map[string]pan115.OfflineTask{}
	fetchCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for page := int64(1); page <= 2; page++ {
		res, err := offlineProvider.ListOfflineTasks(fetchCtx, page)
		if err != nil {
			break
		}
		for _, t := range res.Tasks {
			if h := strings.ToLower(strings.TrimSpace(t.InfoHash)); h != "" {
				byHash[h] = t
			}
			if u := strings.TrimSpace(t.URL); u != "" {
				byURL[u] = t
			}
		}
		if page >= res.PageCount || len(res.Tasks) == 0 {
			break
		}
	}

	s.offlineSnapMu.Lock()
	s.offlineSnapAt = time.Now()
	s.offlineByHash = byHash
	s.offlineByURL = byURL
	s.offlineSnapMu.Unlock()
	return byHash, byURL
}

func (s *Service) matchOfflineTask(ctx context.Context, it store.RSSItem, byHash, byURL map[string]pan115.OfflineTask) (pan115.OfflineTask, bool) {
	if len(byHash) == 0 && len(byURL) == 0 {
		return pan115.OfflineTask{}, false
	}
	if t, ok := byHash[strings.ToLower(strings.TrimSpace(it.InfoHash))]; ok {
		return t, true
	}
	if u := strings.TrimSpace(it.Magnet); u != "" {
		if t, ok := byURL[u]; ok {
			return t, true
		}
	}
	if s.Store != nil && it.ID != "" {
		var meta struct {
			OfflineHash string `json:"offline_hash"`
		}
		if s.Store.GetSetting(ctx, "rss_item_meta:"+it.ID, &meta) == nil && meta.OfflineHash != "" {
			if t, ok := byHash[strings.ToLower(strings.TrimSpace(meta.OfflineHash))]; ok {
				return t, true
			}
		}
	}
	return pan115.OfflineTask{}, false
}

func (s *Service) enrichItemsWithLiveOffline(ctx context.Context, items []store.RSSItem) ([]RSSItemWithProgress, map[string]pan115.OfflineTask) {
	hasDownloading := false
	for _, it := range items {
		if it.Status == "queued" || it.Status == "downloading" {
			hasDownloading = true
			break
		}
	}
	var byHash, byURL map[string]pan115.OfflineTask
	if hasDownloading {
		byHash, byURL = s.cachedOfflineTaskIndex(ctx)
	}
	matched := map[string]pan115.OfflineTask{}
	out := make([]RSSItemWithProgress, 0, len(items))
	for _, it := range items {
		row := RSSItemWithProgress{RSSItem: it}
		if (it.Status == "queued" || it.Status == "downloading") && (len(byHash) > 0 || len(byURL) > 0) {
			if t, ok := s.matchOfflineTask(ctx, it, byHash, byURL); ok {
				row.OfflinePercent = t.Percent
				row.OfflineSpeed = t.RateDownload
				row.OfflinePeers = t.Peers
				row.OfflineStatusText = t.StatusText
				matched[it.ID] = t
			}
		}
		out = append(out, row)
	}
	return out, matched
}

func (s *Service) ListItemsWithProgress(ctx context.Context, subID string, limit int) ([]RSSItemWithProgress, error) {
	items, _, err := s.HistoryPage(ctx, subID, store.RecordFilter{Limit: limit})
	return items, err
}

func (s *Service) HistoryPage(ctx context.Context, subID string, f store.RecordFilter) ([]RSSItemWithProgress, store.RSSHistoryStats, error) {
	s.ReconcileOrganizingItems(ctx)
	items, stats, err := s.Store.RSSHistoryPage(ctx, subID, f)
	if err != nil {
		return nil, stats, err
	}
	enriched, _ := s.enrichItemsWithLiveOffline(ctx, items)
	return enriched, stats, nil
}

// ListSubscriptionsSnapshot is the read-only first paint. The client only
// needs a second (live) request on a cache miss, stale schedule or active job.
func (s *Service) ListSubscriptionsSnapshot(ctx context.Context) ([]SubscriptionWithProgress, bool, error) {
	return s.listSubscriptions(ctx, true)
}

func (s *Service) ListSubscriptionsWithProgress(ctx context.Context) ([]SubscriptionWithProgress, error) {
	items, _, err := s.listSubscriptions(ctx, false)
	return items, err
}

func (s *Service) listSubscriptions(ctx context.Context, local bool) ([]SubscriptionWithProgress, bool, error) {
	if !local {
		s.ReconcileOrganizingItems(ctx)
	}
	subs, err := s.Store.ListRSSSubscriptions(ctx)
	if err != nil {
		return nil, false, err
	}
	if len(subs) == 0 {
		return []SubscriptionWithProgress{}, false, nil
	}

	links, err := s.Store.ListRSSLinks(ctx)
	if err != nil {
		return nil, false, err
	}
	byTitle := make(map[catalogKey][]store.MediaLink)
	for _, l := range links {
		key := catalogKey{l.Kind, l.TMDBID}
		byTitle[key] = append(byTitle[key], l)
	}
	catalogs := s.listCatalogs(ctx, subs, local)
	var byHash, byURL map[string]pan115.OfflineTask
	var offlineLoaded, refresh bool
	out := make([]SubscriptionWithProgress, 0, len(subs))
	now := time.Now()
	for _, sub := range subs {
		items, err := s.Store.ListRSSItemsBySubscription(ctx, sub.ID, 500)
		if err != nil {
			return nil, false, err
		}
		liveTasks := map[string]pan115.OfflineTask{}
		for _, it := range items {
			if it.Status == "organizing" {
				refresh = true
			}
			if it.Status != "queued" && it.Status != "downloading" {
				continue
			}
			refresh = true
			if !offlineLoaded {
				offlineLoaded = true
				if local {
					s.offlineSnapMu.RLock()
					if time.Since(s.offlineSnapAt) < 5*time.Second {
						byHash, byURL = s.offlineByHash, s.offlineByURL
					}
					s.offlineSnapMu.RUnlock()
				} else {
					byHash, byURL = s.cachedOfflineTaskIndex(ctx)
				}
			}
			if t, ok := s.matchOfflineTask(ctx, it, byHash, byURL); ok {
				liveTasks[it.ID] = t
			}
		}

		key := catalogKey{sub.TMDBKind, sub.TMDBID}
		titleLinks, meta := byTitle[key], catalogs[key]
		var det *tmdb.Details
		if meta != nil {
			det = meta.details
		}
		var prog *SubscriptionProgress
		if sub.TMDBKind == "tv" && meta != nil && !hasRegularSeason(det, sub.Season) {
			// No catalog yet: raw release numbers can represent an entirely
			// different season layout. Never offer backfill on that basis.
			prog = pendingCatalogProgress(&sub, items, titleLinks)
		} else {
			prog = buildSubscriptionProgressFull(&sub, items, titleLinks, liveTasks, det)
			sub.DownloadingCount = prog.DownloadingEpisodes + prog.OrganizingEpisodes
			sub.OrganizedCount = prog.OrganizedEpisodes
		}
		if prog.Lifecycle == "completed" && sub.Enabled && sub.LastStatus != "completed" && sub.LastStatus != "reopened" {
			// A stale catalog is display-only; never archive a subscription on it.
			if sub.TMDBKind == "tv" && meta != nil && !meta.fresh {
				prog.Lifecycle = classifyLifecycle(&sub, &SubscriptionProgress{})
			} else if local {
				refresh = true
			} else {
				sub.Enabled = false
				sub.LastStatus = "completed"
				sub.LastMessage = "已全部完结入库，自动归入已完成订阅"
				if err := s.Store.ArchiveRSSSubscription(ctx, sub.ID, sub.LastMessage); err != nil {
					return nil, false, err
				}
			}
		}

		schedule, pending := s.listSchedule(ctx, &sub, items, titleLinks, meta, local, now)
		refresh = refresh || pending
		if sub.TMDBKind == "tv" && !prog.TMDBEnded && prog.NextEpisodeText == "" && schedule.NextAirLabel != "" {
			prog.NextEpisodeText = schedule.NextAirLabel
			if schedule.NextAirDate != "" {
				prog.NextEpisodeText += " · " + schedule.NextAirDate
			}
		}
		out = append(out, SubscriptionWithProgress{RSSSubscription: sub, Progress: prog, Schedule: schedule})
	}
	return out, local && refresh, nil
}

func hasRegularSeason(det *tmdb.Details, scope int) bool {
	if det != nil && det.Kind == "tv" {
		for _, season := range det.Seasons {
			if season.Number > 0 && (scope == 0 || scope == season.Number) {
				return true
			}
		}
	}
	return false
}

func pendingCatalogProgress(sub *store.RSSSubscription, items []store.RSSItem, links []store.MediaLink) *SubscriptionProgress {
	p := &SubscriptionProgress{CatalogPending: true, PosterURL: subscriptionPoster(sub, links)}
	for _, it := range items {
		if it.Status == "failed" {
			p.FailedLinkCount++
		}
		if sub.Season > 0 && it.Season > 0 && sub.Season != it.Season {
			continue
		}
		switch it.Status {
		case "downloading", "queued":
			p.DownloadingEpisodes++
		case "organizing":
			p.OrganizingEpisodes++
		}
	}
	p.Lifecycle = classifyLifecycle(sub, p)
	return p
}

func statusRank(st string) int {
	switch st {
	case "organized", "completed":
		return 5
	case "organizing":
		return 4
	case "downloading", "queued":
		return 3
	case "failed":
		return 2
	case "skipped":
		return 1
	default:
		return 0
	}
}

func normalizeEpStatus(st string) string {
	switch st {
	case "completed", "organized":
		return "organized"
	case "organizing":
		return "organizing"
	case "queued", "downloading":
		return "downloading"
	case "failed":
		return "failed"
	case "skipped":
		return "skipped"
	default:
		return "missing"
	}
}

func BuildSubscriptionProgress(sub *store.RSSSubscription, items []store.RSSItem, links []store.MediaLink) *SubscriptionProgress {
	return buildSubscriptionProgressFull(sub, items, links, nil, nil)
}

func subscriptionPoster(sub *store.RSSSubscription, links []store.MediaLink) string {
	if sub.TMDBID <= 0 {
		return ""
	}
	for _, l := range links {
		if l.Deleted != "" || l.Unavailable || l.Suppressed != "" || l.Kind != sub.TMDBKind || l.TMDBID != sub.TMDBID {
			continue
		}
		if path := strings.TrimSpace(l.OutputPath); path != "" {
			return buildPosterURL(sub, path)
		}
	}
	return buildPosterURL(sub, "")
}

func buildPosterURL(sub *store.RSSSubscription, sampleOutputPath string) string {
	if sub == nil || (sub.TMDBID <= 0 && sampleOutputPath == "") {
		return ""
	}
	q := url.Values{}
	if sampleOutputPath != "" {
		q.Set("output_path", sampleOutputPath)
	}
	if sub.TMDBKind != "" {
		q.Set("kind", sub.TMDBKind)
	}
	if sub.TMDBID > 0 {
		q.Set("tmdb_id", fmt.Sprintf("%d", sub.TMDBID))
	}
	q.Set("w", "360")
	return "/api/v1/media/poster?" + q.Encode()
}

func isTMDBEnded(det *tmdb.Details) bool {
	if det == nil {
		return false
	}
	st := strings.ToLower(strings.TrimSpace(det.Status))
	if st == "ended" || st == "canceled" || st == "cancelled" {
		return true
	}
	if det.Kind == "tv" && st != "" && !det.InProduction && det.NextEpisode == nil && det.LastEpisode != nil && strings.EqualFold(det.LastEpisode.Type, "finale") {
		return true
	}
	return false
}

func buildSubscriptionProgressFull(sub *store.RSSSubscription, items []store.RSSItem, links []store.MediaLink, liveTasks map[string]pan115.OfflineTask, det *tmdb.Details) *SubscriptionProgress {
	if sub == nil {
		return nil
	}
	prog := &SubscriptionProgress{PosterURL: subscriptionPoster(sub, links)}
	for _, it := range items {
		if it.Status == "failed" {
			prog.FailedLinkCount++
		}
	}

	if det != nil {
		prog.TMDBStatus = det.Status
		prog.TMDBEnded = isTMDBEnded(det)
		if det.NextEpisode != nil && det.NextEpisode.Season > 0 && det.NextEpisode.Episode > 0 && (sub.Season == 0 || sub.Season == det.NextEpisode.Season) {
			lbl := fmt.Sprintf("S%02dE%02d", det.NextEpisode.Season, det.NextEpisode.Episode)
			if det.NextEpisode.AirDate != "" {
				lbl += " · " + det.NextEpisode.AirDate
			}
			prog.NextEpisodeText = lbl
		}
	}

	// Movie subscription
	if sub.TMDBKind == "movie" {
		inLib := false
		for _, l := range links {
			if l.Deleted != "" || l.Unavailable || l.Suppressed != "" {
				continue
			}
			if l.Kind == "movie" && sub.TMDBID > 0 && l.TMDBID == sub.TMDBID {
				inLib = true
				break
			}
		}
		best := 0
		var activeTask *pan115.OfflineTask
		for _, it := range items {
			if r := statusRank(it.Status); r > best {
				best = r
			}
			if (it.Status == "downloading" || it.Status == "queued") && liveTasks != nil {
				if t, ok := liveTasks[it.ID]; ok {
					cp := t
					activeTask = &cp
				}
			}
		}
		prog.TotalEpisodes = 1
		prog.TMDBTotalEpisodes = 1
		if inLib || best >= 5 {
			prog.OrganizedEpisodes = 1
			prog.OrganizedSummary = "电影已入库"
		} else if best == 4 {
			prog.OrganizingEpisodes = 1
			prog.ActiveSummary = "正在整理入库"
		} else if best == 3 {
			prog.DownloadingEpisodes = 1
			if activeTask != nil {
				prog.OfflineAvgPercent = activeTask.Percent
				prog.OfflineTotalSpeed = activeTask.RateDownload
				prog.ActiveSummary = fmt.Sprintf("115 离线下载中 %.1f%%", activeTask.Percent)
			} else {
				prog.ActiveSummary = "115 离线下载中"
			}
		} else if best == 2 {
			prog.FailedEpisodes = 1
			prog.MissingEpisodes = 1
		}
		prog.Lifecycle = classifyLifecycle(sub, prog)
		return prog
	}

	// Only TMDB's regular seasons contribute to a bound show's progress.
	// A release group may split a single continuous season across S02/S03.
	// Keep such rows in history, not in the set of episodes to backfill.
	hasCatalog := false
	tmdbTotalBySeason := map[int]int{}
	tmdbAiredBySeason := map[int]int{}
	if det != nil && det.Kind == "tv" {
		for _, sd := range det.Seasons {
			if sd.Number <= 0 {
				continue
			}
			hasCatalog = true
			if sub.Season > 0 && sd.Number != sub.Season {
				continue
			}
			tmdbTotalBySeason[sd.Number] = sd.EpisodeCount
			if sd.EpisodeCount <= 0 {
				continue
			}
			if prog.TMDBEnded {
				tmdbAiredBySeason[sd.Number] = sd.EpisodeCount
			} else if det.LastEpisode != nil && det.LastEpisode.Season > 0 {
				if sd.Number < det.LastEpisode.Season {
					tmdbAiredBySeason[sd.Number] = sd.EpisodeCount
				} else if sd.Number == det.LastEpisode.Season && det.LastEpisode.Episode > 0 {
					aired := det.LastEpisode.Episode
					if aired > sd.EpisodeCount {
						aired = sd.EpisodeCount
					}
					tmdbAiredBySeason[sd.Number] = aired
				}
			}
		}
	}

	type epCell struct {
		status            string
		rank              int
		quality           string
		title             string
		errMsg            string
		offlinePercent    float64
		offlineSpeed      float64
		offlinePeers      int64
		offlineStatusText string
		hasOfflineTask    bool
	}
	bySeason := map[int]map[int]*epCell{}
	maxEpBySeason := map[int]int{}
	putCell := func(season, ep int, st, quality, title, errMsg string, task *pan115.OfflineTask) {
		if season <= 0 || ep <= 0 || ep > 5000 {
			return
		}
		if sub.Season > 0 && season != sub.Season {
			return
		}
		norm := normalizeEpStatus(st)
		r := statusRank(norm)
		// An untracked hand-off is not an episode count. Its eventual library
		// link is authoritative even when the TMDB last-air pointer lags.
		if r == 0 {
			return
		}
		if hasCatalog {
			planned, exists := tmdbTotalBySeason[season]
			if !exists {
				return
			}
			// Failed/skipped candidates can explain a real gap, but never
			// make a future episode (or an entire season) count as aired.
			if r < 3 && ep > tmdbAiredBySeason[season] {
				return
			}
			if planned > 0 && ep > planned+10 && norm != "organized" {
				return
			}
		}
		if ep > maxEpBySeason[season] {
			maxEpBySeason[season] = ep
		}
		if bySeason[season] == nil {
			bySeason[season] = map[int]*epCell{}
		}
		cur := bySeason[season][ep]
		if cur == nil || r > cur.rank {
			c := &epCell{
				status:  norm,
				rank:    r,
				quality: quality,
				title:   title,
				errMsg:  errMsg,
			}
			if task != nil && norm == "downloading" {
				c.offlinePercent = task.Percent
				c.offlineSpeed = task.RateDownload
				c.offlinePeers = task.Peers
				c.offlineStatusText = task.StatusText
				c.hasOfflineTask = true
			}
			bySeason[season][ep] = c
		} else if cur != nil && r == cur.rank {
			if cur.quality == "" && quality != "" {
				cur.quality = quality
			}
			if task != nil && norm == "downloading" && !cur.hasOfflineTask {
				cur.offlinePercent = task.Percent
				cur.offlineSpeed = task.RateDownload
				cur.offlinePeers = task.Peers
				cur.offlineStatusText = task.StatusText
				cur.hasOfflineTask = true
			}
		}
	}

	// 1. Active library episodes
	if sub.TMDBID > 0 {
		for _, l := range links {
			if l.Deleted != "" || l.Unavailable || l.Suppressed != "" {
				continue
			}
			if l.Kind != "tv" || l.TMDBID != sub.TMDBID || l.Season <= 0 || l.Episode <= 0 {
				continue
			}
			end := l.EpisodeEnd
			if end < l.Episode || end-l.Episode > 50 {
				end = l.Episode
			}
			qLabel := formatQualitySummary(l.Quality)
			for ep := l.Episode; ep <= end; ep++ {
				putCell(l.Season, ep, "organized", qLabel, l.OutputPath, "", nil)
			}
		}
	}

	// 2. Tracked rss_items
	for _, it := range items {
		if it.Season <= 0 || it.Episode <= 0 {
			continue
		}
		end := it.EpisodeEnd
		if end < it.Episode || end-it.Episode > 200 {
			end = it.Episode
		}
		var tPtr *pan115.OfflineTask
		if liveTasks != nil {
			if t, ok := liveTasks[it.ID]; ok {
				cp := t
				tPtr = &cp
			}
		}
		for ep := it.Episode; ep <= end; ep++ {
			putCell(it.Season, ep, it.Status, it.QualityLabel, it.Title, it.Error, tPtr)
		}
	}

	if det != nil && det.NextEpisode != nil {
		next := det.NextEpisode
		if cell := bySeason[next.Season][next.Episode]; cell != nil && cell.rank >= 3 {
			prog.NextEpisodeText = ""
		}
	}
	if hasCatalog {
		// Ensure seasons tracked by TMDB are visible even before any episode is grabbed
		for sNum, airedCnt := range tmdbAiredBySeason {
			if airedCnt > maxEpBySeason[sNum] {
				maxEpBySeason[sNum] = airedCnt
			}
		}
		// Entirely upcoming seasons affect the plan, not the latest aired
		// label or the number of episodes missing today.
		for sNum := range tmdbTotalBySeason {
			if _, ok := maxEpBySeason[sNum]; !ok {
				maxEpBySeason[sNum] = 0
			}
		}
	}

	if len(maxEpBySeason) == 0 {
		for _, it := range items {
			if it.Season > 0 && (hasCatalog || (sub.Season > 0 && it.Season != sub.Season)) {
				continue
			}
			switch normalizeEpStatus(it.Status) {
			case "organized":
				prog.OrganizedEpisodes++
			case "organizing":
				prog.OrganizingEpisodes++
			case "downloading":
				prog.DownloadingEpisodes++
			case "failed":
				prog.FailedEpisodes++
			}
		}
		prog.Lifecycle = classifyLifecycle(sub, prog)
		return prog
	}

	seasons := make([]int, 0, len(maxEpBySeason))
	for s := range maxEpBySeason {
		seasons = append(seasons, s)
	}
	sort.Ints(seasons)

	orgParts := []string{}
	missParts := []string{}
	maxSeasonOverall, maxEpOverall := 0, 0
	maxOrgSeason, maxOrgEp := 0, 0
	var pctSum float64
	var pctCount int
	var speedSum float64
	var missingSeason, missingEpisode int

	for _, s := range seasons {
		airedMax := maxEpBySeason[s]
		tmdbPlanned := tmdbTotalBySeason[s]
		if tmdbPlanned < airedMax {
			tmdbPlanned = airedMax
		}
		unaired := 0
		if tmdbPlanned > airedMax {
			unaired = tmdbPlanned - airedMax
		}
		epMap := bySeason[s]
		sp := SeasonProgress{
			Season:           s,
			TotalKnown:       airedMax,
			TMDBEpisodeCount: tmdbPlanned,
			UnairedCount:     unaired,
		}
		if airedMax > 0 && (s > maxSeasonOverall || (s == maxSeasonOverall && airedMax > maxEpOverall)) {
			maxSeasonOverall, maxEpOverall = s, airedMax
		}
		orgList := []int{}
		activeList := []int{}
		missList := []int{}

		displayMax := tmdbPlanned
		if displayMax < airedMax {
			displayMax = airedMax
		}
		gridStart := 1
		if displayMax > 200 {
			gridStart = displayMax - 199
		}
		sp.Episodes = make([]EpisodeProgressItem, 0, max(0, displayMax-gridStart+1))

		for ep := 1; ep <= airedMax; ep++ {
			cell := epMap[ep]
			st := "missing"
			var q, title, errMsg, offSt string
			var offPct, offSpd float64
			var offPeers int64
			if cell != nil {
				st = cell.status
				q = cell.quality
				title = cell.title
				errMsg = cell.errMsg
				offPct = cell.offlinePercent
				offSpd = cell.offlineSpeed
				offPeers = cell.offlinePeers
				offSt = cell.offlineStatusText
				if cell.hasOfflineTask {
					pctSum += cell.offlinePercent
					pctCount++
					speedSum += cell.offlineSpeed
				}
			}
			switch st {
			case "organized":
				sp.OrganizedCount++
				sp.LatestOrganized = ep
				orgList = append(orgList, ep)
				if s > maxOrgSeason || (s == maxOrgSeason && ep > maxOrgEp) {
					maxOrgSeason, maxOrgEp = s, ep
				}
			case "organizing":
				sp.OrganizingCount++
				activeList = append(activeList, ep)
			case "downloading":
				sp.DownloadingCount++
				activeList = append(activeList, ep)
			case "failed":
				sp.FailedCount++
				sp.MissingCount++
				missList = append(missList, ep)
			case "skipped":
				sp.SkippedCount++
				sp.MissingCount++
				missList = append(missList, ep)
			default:
				sp.MissingCount++
				missList = append(missList, ep)
			}
			if ep >= gridStart {
				sp.Episodes = append(sp.Episodes, EpisodeProgressItem{
					Episode:           ep,
					Status:            st,
					Quality:           q,
					Title:             title,
					Error:             errMsg,
					OfflinePercent:    offPct,
					OfflineSpeed:      offSpd,
					OfflinePeers:      offPeers,
					OfflineStatusText: offSt,
				})
			}
		}
		// Append unaired TMDB planned episodes as "unaired" (NOT counted as missing!)
		for ep := airedMax + 1; ep <= displayMax; ep++ {
			if ep >= gridStart {
				sp.Episodes = append(sp.Episodes, EpisodeProgressItem{
					Episode: ep,
					Status:  "unaired",
				})
			}
		}

		if len(missList) == 1 {
			missingSeason, missingEpisode = s, missList[0]
		}
		sp.OrganizedRanges = formatEpisodeRanges(orgList)
		sp.ActiveRanges = formatEpisodeRanges(activeList)
		sp.MissingRanges = formatEpisodeRanges(missList)

		if sp.OrganizedRanges != "" {
			orgParts = append(orgParts, fmt.Sprintf("S%02d %s", s, sp.OrganizedRanges))
		}
		if sp.MissingRanges != "" {
			missParts = append(missParts, fmt.Sprintf("S%02d %s", s, sp.MissingRanges))
		}

		prog.TotalEpisodes += sp.TotalKnown
		prog.TMDBTotalEpisodes += sp.TMDBEpisodeCount
		prog.TMDBAiredEpisodes += tmdbAiredBySeason[s]
		prog.OrganizedEpisodes += sp.OrganizedCount
		prog.OrganizingEpisodes += sp.OrganizingCount
		prog.DownloadingEpisodes += sp.DownloadingCount
		prog.FailedEpisodes += sp.FailedCount
		prog.MissingEpisodes += sp.MissingCount
		prog.Seasons = append(prog.Seasons, sp)
	}

	if sub.Season == 0 && prog.TMDBTotalEpisodes == 0 && det != nil && det.EpisodeCount > 0 {
		prog.TMDBTotalEpisodes = det.EpisodeCount
	}
	if pctCount > 0 {
		prog.OfflineAvgPercent = pctSum / float64(pctCount)
		prog.OfflineTotalSpeed = speedSum
	}
	if maxSeasonOverall > 0 && maxEpOverall > 0 {
		prog.LatestEpisodeLabel = fmt.Sprintf("S%02dE%02d", maxSeasonOverall, maxEpOverall)
	}
	if maxOrgSeason > 0 && maxOrgEp > 0 {
		prog.LatestOrganizedLabel = fmt.Sprintf("S%02dE%02d", maxOrgSeason, maxOrgEp)
	}
	prog.OrganizedSummary = strings.Join(orgParts, " · ")
	prog.MissingSummary = strings.Join(missParts, " · ")

	activeParts := []string{}
	if prog.DownloadingEpisodes > 0 {
		if pctCount > 0 {
			activeParts = append(activeParts, fmt.Sprintf("离线下载 %d 集（均 %.1f%%）", prog.DownloadingEpisodes, prog.OfflineAvgPercent))
		} else {
			activeParts = append(activeParts, fmt.Sprintf("离线下载 %d 集", prog.DownloadingEpisodes))
		}
	}
	if prog.OrganizingEpisodes > 0 {
		activeParts = append(activeParts, fmt.Sprintf("整理入库 %d 集", prog.OrganizingEpisodes))
	}
	prog.ActiveSummary = strings.Join(activeParts, " · ")
	prog.Lifecycle = classifyLifecycle(sub, prog)
	// Keep actively chasing ongoing shows in "subscribing" if the only missing episode
	// is the brand-new episode that aired within the last 48 hours.
	if prog.Lifecycle == "incomplete" && prog.FailedEpisodes == 0 && sub.LastStatus != "error" &&
		sub.Enabled && !prog.TMDBEnded && prog.MissingEpisodes == 1 && det != nil && det.LastEpisode != nil {
		last := det.LastEpisode
		if last.Season == missingSeason && last.Episode == missingEpisode {
			if airTime, ok := parseTMDBDate(last.AirDate, time.Local); ok {
				if age := time.Since(airTime); age >= 0 && age <= 48*time.Hour {
					prog.Lifecycle = "subscribing"
				}
			}
		}
	}
	return prog
}

// classifyLifecycle maps every subscription into exactly one of 3 clean buckets:
//   - "completed":  fully done (manually marked, movie in library w/o upgrade, or TMDB Ended + 100% episodes in library)
//   - "incomplete": unfinished / has missing aired episodes, failures, errors, or paused while incomplete
//   - "subscribing": actively chasing ongoing show / downloading / organizing cleanly
func classifyLifecycle(sub *store.RSSSubscription, prog *SubscriptionProgress) string {
	if sub == nil || prog == nil {
		return "subscribing"
	}
	// Manual explicit completion always wins
	if sub.LastStatus == "completed" {
		return "completed"
	}
	// Newly created subscription running its background first-round search stays cleanly in "subscribing"
	if sub.LastStatus == "checking" {
		return "subscribing"
	}
	activeWork := prog.DownloadingEpisodes + prog.OrganizingEpisodes
	// Auto-complete unless user explicitly reopened it
	if sub.LastStatus != "reopened" && activeWork == 0 && !sub.AllowUpgrade {
		if sub.TMDBKind == "movie" && prog.OrganizedEpisodes >= 1 {
			return "completed"
		}
		if sub.TMDBKind == "tv" && prog.TMDBEnded && prog.TMDBTotalEpisodes > 0 &&
			prog.OrganizedEpisodes >= prog.TMDBTotalEpisodes && prog.MissingEpisodes == 0 {
			return "completed"
		}
	}
	// Unfinished / needs attention bucket
	if prog.MissingEpisodes > 0 || prog.FailedEpisodes > 0 || sub.LastStatus == "error" || !sub.Enabled {
		return "incomplete"
	}
	return "subscribing"
}

func formatEpisodeRanges(eps []int) string {
	if len(eps) == 0 {
		return ""
	}
	sort.Ints(eps)
	parts := []string{}
	start := eps[0]
	prev := eps[0]
	emit := func(a, b int) {
		if a == b {
			parts = append(parts, fmt.Sprintf("E%02d", a))
		} else {
			parts = append(parts, fmt.Sprintf("E%02d-E%02d", a, b))
		}
	}
	for i := 1; i < len(eps); i++ {
		if eps[i] == prev {
			continue
		}
		if eps[i] == prev+1 {
			prev = eps[i]
			continue
		}
		emit(start, prev)
		start = eps[i]
		prev = eps[i]
	}
	emit(start, prev)
	return strings.Join(parts, ", ")
}

// BackfillMissingEpisodes unlocks any stale "skipped" items for episodes that still lack
// a healthy/active copy and immediately runs a check (cap 30) to backfill in one click.
func (s *Service) BackfillMissingEpisodes(ctx context.Context, id string) (*CheckSummary, error) {
	sub, err := s.Store.GetRSSSubscription(ctx, id)
	if err != nil {
		return nil, err
	}
	s.ReconcileOrganizingItems(ctx)
	items, err := s.Store.ListRSSItemsBySubscription(ctx, id, 500)
	if err != nil {
		return nil, err
	}
	links, _ := s.Store.ListLinks(ctx)

	healthy := map[int]map[int]bool{}
	markHealthy := func(season, ep, epEnd int) {
		if season <= 0 || ep <= 0 {
			return
		}
		if epEnd < ep || epEnd-ep > 200 {
			epEnd = ep
		}
		if healthy[season] == nil {
			healthy[season] = map[int]bool{}
		}
		for e := ep; e <= epEnd; e++ {
			healthy[season][e] = true
		}
	}
	if sub.TMDBID > 0 && sub.TMDBKind == "tv" {
		for _, l := range links {
			if l.Deleted != "" || l.Unavailable || l.Suppressed != "" {
				continue
			}
			if l.Kind == "tv" && l.TMDBID == sub.TMDBID {
				markHealthy(l.Season, l.Episode, l.EpisodeEnd)
			}
		}
	}
	for _, it := range items {
		switch normalizeEpStatus(it.Status) {
		case "organized", "organizing", "downloading":
			markHealthy(it.Season, it.Episode, it.EpisodeEnd)
		}
	}

	unlocked := 0
	for _, it := range items {
		if it.Status != "skipped" {
			continue
		}
		if it.Season > 0 && it.Episode > 0 {
			end := it.EpisodeEnd
			if end < it.Episode || end-it.Episode > 200 {
				end = it.Episode
			}
			allHealthy := true
			for ep := it.Episode; ep <= end; ep++ {
				if healthy[it.Season] == nil || !healthy[it.Season][ep] {
					allHealthy = false
					break
				}
			}
			if allHealthy {
				continue
			}
		}
		if s.Store.DeleteRSSItem(ctx, it.ID) == nil {
			unlocked++
		}
	}
	if unlocked > 0 {
		s.Store.Log(ctx, "subscription", "info", fmt.Sprintf("追更补齐缺失：%s · 解锁 %d 条历史跳过记录并重新检索", sub.Name, unlocked))
	}
	return s.checkSubscriptionWithLimit(ctx, id, 30)
}

// CreateSubscriptionShare locates the archived 115 cloud folder (or active media file IDs)
// for a subscription and generates a 115 share link with optional expiry and custom password.
func (s *Service) CreateSubscriptionShare(ctx context.Context, subID string, opts pan115.CreateShareOptions) (*pan115.CreatedShare, error) {
	creator, ok := s.Pan.(pan115.ShareCreator)
	if !ok {
		return nil, fmt.Errorf("当前 115 接口不支持创建分享链接")
	}
	sub, err := s.Store.GetRSSSubscription(ctx, subID)
	if err != nil {
		return nil, err
	}
	s.ReconcileOrganizingItems(ctx)

	targetIDs := []string{}
	targetFolderPath := ""
	items, _ := s.Store.ListRSSItemsBySubscription(ctx, sub.ID, 500)
	for _, it := range items {
		if it.JobID == "" {
			continue
		}
		var pl struct {
			CID  string `json:"cid"`
			Path string `json:"path"`
		}
		if s.Store.GetSetting(ctx, "placement:"+it.JobID, &pl) == nil && strings.TrimSpace(pl.CID) != "" {
			targetIDs = []string{strings.TrimSpace(pl.CID)}
			targetFolderPath = strings.TrimSpace(pl.Path)
			break
		}
	}

	activeFileCount := 0
	if sub.TMDBID > 0 {
		links, _ := s.Store.ListLinks(ctx)
		activeRemoteIDs := make([]string, 0, 32)
		var sampleRemotePath string
		for _, l := range links {
			if l.Deleted != "" || l.Unavailable || l.Suppressed != "" {
				continue
			}
			if l.Kind != sub.TMDBKind || l.TMDBID != sub.TMDBID || strings.TrimSpace(l.RemoteID) == "" {
				continue
			}
			activeRemoteIDs = append(activeRemoteIDs, strings.TrimSpace(l.RemoteID))
			if sampleRemotePath == "" {
				if me, err := s.Store.GetMediaByRemoteID(ctx, l.RemoteID); err == nil && strings.TrimSpace(me.RemotePath) != "" {
					sampleRemotePath = strings.TrimSpace(me.RemotePath)
				}
			}
		}
		activeFileCount = len(activeRemoteIDs)
		if len(targetIDs) == 0 && sampleRemotePath != "" && s.Jobs != nil {
			if libCID := strings.TrimSpace(s.Jobs.Directories(ctx).LibraryCID); libCID != "" {
				if folderCID := s.resolveShowFolderCID(ctx, libCID, sampleRemotePath); folderCID != "" {
					targetIDs = []string{folderCID}
					targetFolderPath = sampleRemotePath
				}
			}
		}
		if len(targetIDs) == 0 && len(activeRemoteIDs) > 0 {
			if len(activeRemoteIDs) > 100 {
				activeRemoteIDs = activeRemoteIDs[:100]
			}
			targetIDs = activeRemoteIDs
		}
	}

	if len(targetIDs) == 0 {
		return nil, fmt.Errorf("未找到「%s」已归档到 115 网盘的目录或视频文件，请等待入库完成后再试", sub.Name)
	}

	// Auto-clean legacy "[接收中-...]" show folder name on 115 before creating share link so
	// 115 share pages and CMS receive a clean show title ("Title (Year)").
	if len(targetIDs) == 1 && strings.Contains(targetFolderPath, "[接收中-") && s.Pan != nil {
		cleanTitle := strings.TrimSpace(sub.TMDBTitle)
		if cleanTitle == "" {
			cleanTitle = strings.TrimSpace(sub.Name)
		}
		if cleanTitle != "" {
			desired := cleanTitle
			if s.TMDB != nil && sub.TMDBID > 0 && (sub.TMDBKind == "tv" || sub.TMDBKind == "movie") {
				if det, dErr := s.TMDB.Details(ctx, sub.TMDBKind, sub.TMDBID); dErr == nil && det != nil && det.Year > 0 {
					desired = fmt.Sprintf("%s (%d)", cleanTitle, det.Year)
				}
			}
			_ = s.Pan.Rename(ctx, targetIDs[0], desired)
		}
	}

	created, err := creator.CreateShare(ctx, targetIDs, opts)
	if err != nil {
		return nil, err
	}
	if created.ShareTitle == "" || strings.Contains(created.ShareTitle, "[接收中-") {
		created.ShareTitle = sub.Name
	}
	if activeFileCount > created.FileCount {
		created.FileCount = activeFileCount
	}
	s.Store.Audit(ctx, "share", fmt.Sprintf("追更订阅一键生成 115 分享：%s -> %s", sub.Name, created.ShareCode))
	return created, nil
}

func (s *Service) resolveShowFolderCID(ctx context.Context, libraryCID, remotePath string) string {
	parts := strings.Split(strings.Trim(remotePath, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	dirParts := parts[:len(parts)-1]
	if len(dirParts) >= 2 && strings.HasPrefix(strings.ToLower(dirParts[len(dirParts)-1]), "season ") {
		dirParts = dirParts[:len(dirParts)-1]
	}
	cur := libraryCID
	for _, seg := range dirParts {
		entries, err := s.Pan.List(ctx, cur)
		if err != nil {
			return ""
		}
		found := ""
		for _, e := range entries {
			if e.Directory && e.Name == seg {
				found = e.ID
				break
			}
		}
		if found == "" {
			return ""
		}
		cur = found
	}
	if cur == libraryCID {
		return ""
	}
	return cur
}
