package rsssub

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/store"
)

type FilterSpec struct {
	IncludeKeywords    []string `json:"include_keywords"`
	ExcludeKeywords    []string `json:"exclude_keywords"`
	Groups             []string `json:"groups"`
	MinResolution      int      `json:"min_resolution"`
	ExcludeBatch       bool     `json:"exclude_batch"`
	IncludeRegex       string   `json:"include_regex,omitempty"`
	ExcludeRegex       string   `json:"exclude_regex,omitempty"`
	TMDBKind           string   `json:"tmdb_kind,omitempty"`
	TMDBID             int64    `json:"tmdb_id,omitempty"`
	ExpectedYear       int      `json:"expected_year,omitempty"`
	StrictYear         bool     `json:"strict_year,omitempty"`
	SourceSeason       int      `json:"source_season,omitempty"`
	Season             int      `json:"season,omitempty"`
	EpisodeOffset      int      `json:"episode_offset,omitempty"`
	SkipInLibrary      bool     `json:"skip_in_library"`
	AllowUpgrade       bool     `json:"allow_upgrade"`
	SkipWatchedUpgrade bool     `json:"skip_watched_upgrade"`
}

type SearchItem struct {
	Kind                 string        `json:"kind"` // magnet | share115
	InfoHash             string        `json:"info_hash"`
	Title                string        `json:"title"`
	Subtitle             string        `json:"subtitle,omitempty"`
	Indexer              string        `json:"indexer,omitempty"`
	DetailURL            string        `json:"detail_url,omitempty"`
	CanInspectFiles      bool          `json:"can_inspect_files,omitempty"`
	Seeders              *int          `json:"seeders,omitempty"`
	Peers                *int          `json:"peers,omitempty"`
	Leechers             *int          `json:"leechers,omitempty"`
	Grabs                *int          `json:"grabs,omitempty"`
	DownloadVolumeFactor *float64      `json:"download_volume_factor,omitempty"`
	UploadVolumeFactor   *float64      `json:"upload_volume_factor,omitempty"`
	Magnet               string        `json:"magnet,omitempty"`
	TorrentURL           string        `json:"-"`
	DeferredTorrent      bool          `json:"deferred_torrent,omitempty"`
	IsPrivateTorrent     bool          `json:"is_private_torrent,omitempty"`
	ShareURL             string        `json:"share_url,omitempty"`
	ShareCode            string        `json:"share_code,omitempty"`
	Link                 string        `json:"link,omitempty"`
	Sources              []string      `json:"sources"`
	SourceNames          []string      `json:"source_names"`
	PubDate              *time.Time    `json:"pub_date,omitempty"`
	SizeBytes            int64         `json:"size_bytes,omitempty"`
	TMDBHintKind         string        `json:"tmdb_hint_kind,omitempty"`
	TMDBHintID           int64         `json:"tmdb_hint_id,omitempty"`
	Parsed               ParsedRelease `json:"parsed"`
	YearMismatch         bool          `json:"year_mismatch"` // false is an explicit verdict, not a missing field
	Matched              bool          `json:"matched"`
	FilterReason         string        `json:"filter_reason,omitempty"`
	LibraryStatus        string        `json:"library_status"` // new | in_library | upgrade | seen_hash
	LibraryNote          string        `json:"library_note,omitempty"`
	Actionable           bool          `json:"actionable"` // Matched && (new || upgrade)
	work                 workMatch
}

type LibrarySummary struct {
	TMDBKind         string         `json:"tmdb_kind"`
	TMDBID           int64          `json:"tmdb_id"`
	TotalEpisodes    int            `json:"total_episodes"`
	HasMovie         bool           `json:"has_movie,omitempty"`
	MovieCount       int            `json:"movie_count,omitempty"`
	MovieBestQuality string         `json:"movie_best_quality,omitempty"`
	Seasons          []SeasonDigest `json:"seasons,omitempty"`
}

type SeasonDigest struct {
	Season     int   `json:"season"`
	Count      int   `json:"count"`
	MaxEpisode int   `json:"max_episode"`
	Episodes   []int `json:"episodes"`
}

// LibraryIndex summarizes active library episodes/movies for one TMDB title so
// RSS subscriptions can avoid re-downloading episodes already in the library
// and optionally allow higher-quality upgrades.
type LibraryIndex struct {
	Kind         string
	TMDBID       int64
	Episodes     map[int]map[int]store.Quality // season -> episode -> best existing quality
	SeasonTotals map[int]int                   // optional TMDB aired/total episode counts per season
	Watched      *store.WatchedState           // optional Jellyfin watched status (only populated when AllowUpgrade && SkipWatchedUpgrade)
	HasMovie     bool
	MovieCount   int
	MovieBest    store.Quality
}

func (l *LibraryIndex) hasAnyEpisode() bool {
	if l == nil {
		return false
	}
	for _, eps := range l.Episodes {
		if len(eps) > 0 {
			return true
		}
	}
	return false
}

func BuildLibraryIndex(ctx context.Context, st *store.Store, kind string, tmdbID int64) (*LibraryIndex, error) {
	if st == nil || tmdbID <= 0 || (kind != "tv" && kind != "movie") {
		return nil, nil
	}
	links, err := st.ListLinks(ctx)
	if err != nil {
		return nil, err
	}
	idx := &LibraryIndex{
		Kind:     kind,
		TMDBID:   tmdbID,
		Episodes: map[int]map[int]store.Quality{},
	}
	for _, l := range links {
		if l.Deleted != "" || l.Unavailable || l.Suppressed != "" {
			continue
		}
		if l.Kind != kind || l.TMDBID != tmdbID {
			continue
		}
		if kind == "movie" {
			if !idx.HasMovie || organize.CompareQuality(l.Quality, idx.MovieBest) > 0 {
				idx.MovieBest = l.Quality
			}
			idx.HasMovie = true
			idx.MovieCount++
			continue
		}
		if l.Season <= 0 || l.Episode <= 0 {
			continue
		}
		end := l.EpisodeEnd
		if end < l.Episode || end-l.Episode > 50 {
			end = l.Episode
		}
		if idx.Episodes[l.Season] == nil {
			idx.Episodes[l.Season] = map[int]store.Quality{}
		}
		for ep := l.Episode; ep <= end; ep++ {
			if prev, exists := idx.Episodes[l.Season][ep]; !exists || organize.CompareQuality(l.Quality, prev) > 0 {
				idx.Episodes[l.Season][ep] = l.Quality
			}
		}
	}
	return idx, nil
}

func (idx *LibraryIndex) Summary() *LibrarySummary {
	if idx == nil {
		return nil
	}
	sum := &LibrarySummary{
		TMDBKind:         idx.Kind,
		TMDBID:           idx.TMDBID,
		HasMovie:         idx.HasMovie,
		MovieCount:       idx.MovieCount,
		MovieBestQuality: formatQualitySummary(idx.MovieBest),
	}
	seasons := make([]int, 0, len(idx.Episodes))
	for s := range idx.Episodes {
		seasons = append(seasons, s)
	}
	sort.Ints(seasons)
	for _, s := range seasons {
		eps := make([]int, 0, len(idx.Episodes[s]))
		maxEp := 0
		for ep := range idx.Episodes[s] {
			eps = append(eps, ep)
			if ep > maxEp {
				maxEp = ep
			}
		}
		sort.Ints(eps)
		sum.TotalEpisodes += len(eps)
		sum.Seasons = append(sum.Seasons, SeasonDigest{
			Season:     s,
			Count:      len(eps),
			MaxEpisode: maxEp,
			Episodes:   eps,
		})
	}
	return sum
}

type compiledFilter struct {
	spec   FilterSpec
	incREs []*regexp.Regexp
	excREs []*regexp.Regexp
}

func compileKeywordMatcher(kw string) (*regexp.Regexp, string, error) {
	kw = strings.TrimSpace(kw)
	if kw == "" {
		return nil, "", nil
	}
	if len(kw) >= 2 && strings.HasPrefix(kw, "/") && strings.HasSuffix(kw, "/") {
		re, err := regexp.Compile("(?i)" + kw[1:len(kw)-1])
		if err != nil {
			return nil, "", fmt.Errorf("无效正则 %s: %w", kw, err)
		}
		return re, "", nil
	}
	return nil, strings.ToLower(kw), nil
}

func compileFilter(spec FilterSpec) (*compiledFilter, error) {
	cf := &compiledFilter{spec: spec}
	if strings.TrimSpace(spec.IncludeRegex) != "" {
		re, err := regexp.Compile("(?i)" + strings.TrimSpace(spec.IncludeRegex))
		if err != nil {
			return nil, fmt.Errorf("包含正则无效: %w", err)
		}
		cf.incREs = append(cf.incREs, re)
	}
	if strings.TrimSpace(spec.ExcludeRegex) != "" {
		re, err := regexp.Compile("(?i)" + strings.TrimSpace(spec.ExcludeRegex))
		if err != nil {
			return nil, fmt.Errorf("排除正则无效: %w", err)
		}
		cf.excREs = append(cf.excREs, re)
	}
	for _, kw := range spec.IncludeKeywords {
		re, _, err := compileKeywordMatcher(kw)
		if err != nil {
			return nil, err
		}
		if re != nil {
			cf.incREs = append(cf.incREs, re)
		}
	}
	for _, kw := range spec.ExcludeKeywords {
		re, _, err := compileKeywordMatcher(kw)
		if err != nil {
			return nil, err
		}
		if re != nil {
			cf.excREs = append(cf.excREs, re)
		}
	}
	return cf, nil
}

func (spec *FilterSpec) yearMismatch(year int) bool {
	if year <= 0 || spec.ExpectedYear <= 0 {
		return false
	}
	switch spec.TMDBKind {
	case "movie":
		return year != spec.ExpectedYear
	case "tv":
		// Later seasons often use their own air year instead of the premiere year.
		return year < spec.ExpectedYear-1
	}
	return false
}

func (cf *compiledFilter) evaluate(item *SearchItem, lib *LibraryIndex, seenHashes map[string]string, seenEpisodes map[int]map[int]string, failedEpisodes map[int]map[int]bool, shareCache *shareCheckCache) {
	// Keep unrelated releases in "全部" without attributing this work's
	// year, library episodes or upgrade status to them.
	if reason := item.work.reason(); reason != "" {
		item.Matched, item.Actionable = false, false
		item.FilterReason, item.LibraryStatus = reason, "new"
		return
	}
	titleLower := strings.ToLower(item.Title)
	matched := true
	reason := ""

	allow115SeasonPack := item.Kind == "share115" && item.Parsed.IsSeasonPack && !item.Parsed.IsNonVideo && cf.spec.TMDBKind != "movie"
	deferredResProbe := false

	if item.Kind == "share115" && shareCache != nil {
		if st, ok := shareCache.get(item.InfoHash); ok && !st.Alive {
			matched = false
			reason = "115 链接已失效：" + nonEmpty(st.Reason, "已过期")
		}
	}
	if matched && cf.spec.ExcludeBatch && item.Parsed.IsNonVideo {
		matched = false
		reason = "已排除非正片音频/OST"
	}
	if matched && cf.spec.ExcludeBatch && item.Parsed.IsBatch && !allow115SeasonPack {
		matched = false
		reason = "已排除合集/非正片"
	}
	if matched && cf.spec.ExcludeBatch && cf.spec.TMDBKind == "tv" && cf.spec.TMDBID > 0 && !item.Parsed.HasEpisode && !allow115SeasonPack {
		matched = false
		reason = "未识别有效集号（疑似合集/OST/番外）"
	}
	if matched && cf.spec.MinResolution > 0 {
		effRes := item.Parsed.Quality.Resolution
		probedRes := 0
		if effRes == 0 && item.Kind == "share115" && shareCache != nil {
			if st, ok := shareCache.get(item.InfoHash); ok && st.Alive && st.DetectedResolution > 0 {
				effRes = st.DetectedResolution
				probedRes = st.DetectedResolution
			}
		}
		if effRes < cf.spec.MinResolution {
			// For 115 share whole-season packs whose title omits resolution (e.g. "塔尔萨之王 第一季和第二季"),
			// allow through Search with zero HTTP overhead and lazily verify real resolution inside
			// the share right before submitting (strictly rejecting unknown resolution and incomplete
			// nested packs for populated libraries in Submit/CheckSubscription).
			if effRes == 0 && allow115SeasonPack {
				deferredResProbe = true
			} else if effRes == 0 {
				reason = fmt.Sprintf("未识别清晰度（要求 ≥ %dP）", cf.spec.MinResolution)
				matched = false
			} else if probedRes > 0 {
				reason = fmt.Sprintf("115 分享实测清晰度 %dP 低于 %dP", probedRes, cf.spec.MinResolution)
				matched = false
			} else {
				reason = fmt.Sprintf("清晰度 %dP 低于 %dP", effRes, cf.spec.MinResolution)
				matched = false
			}
		}
	}
	if matched && len(cf.spec.Groups) > 0 {
		hitGroup := false
		for _, g := range cf.spec.Groups {
			g = strings.TrimSpace(g)
			if g == "" {
				continue
			}
			if strings.EqualFold(item.Parsed.Group, g) || strings.Contains(titleLower, strings.ToLower(g)) {
				hitGroup = true
				break
			}
		}
		if !hitGroup {
			matched = false
			reason = "发布组不匹配"
		}
	}
	if matched && cf.spec.SourceSeason > 0 && item.Parsed.HasEpisode && item.Parsed.RawSeason > 0 && item.Parsed.RawSeason != cf.spec.SourceSeason {
		matched = false
		reason = fmt.Sprintf("源季号 S%02d 与筛选源季 S%02d 不符", item.Parsed.RawSeason, cf.spec.SourceSeason)
	}
	if matched && item.Parsed.IsSeasonPack && item.Parsed.RawSeason > 0 {
		sStart := item.Parsed.RawSeason
		sEnd := item.Parsed.SeasonEnd
		if sEnd < sStart {
			sEnd = sStart
		}
		wantSeason := cf.spec.SourceSeason
		wantLabel := "筛选源季"
		if wantSeason <= 0 {
			wantSeason = cf.spec.Season
			wantLabel = "目标季"
		}
		if wantSeason > 0 && (wantSeason < sStart || wantSeason > sEnd) {
			matched = false
			if sEnd > sStart {
				reason = fmt.Sprintf("季范围 S%02d-S%02d 与%s S%02d 不符", sStart, sEnd, wantLabel, wantSeason)
			} else {
				reason = fmt.Sprintf("季号 S%02d 与%s S%02d 不符", sStart, wantLabel, wantSeason)
			}
		}
	}
	if matched {
		for _, kw := range cf.spec.IncludeKeywords {
			kw = strings.TrimSpace(kw)
			if kw == "" || (strings.HasPrefix(kw, "/") && strings.HasSuffix(kw, "/")) {
				continue
			}
			if !strings.Contains(titleLower, strings.ToLower(kw)) {
				matched = false
				reason = "缺少包含词：" + kw
				break
			}
		}
	}
	if matched {
		for _, re := range cf.incREs {
			if !re.MatchString(item.Title) {
				matched = false
				reason = "未匹配包含正则"
				break
			}
		}
	}
	if matched {
		for _, kw := range cf.spec.ExcludeKeywords {
			kw = strings.TrimSpace(kw)
			if kw == "" || (strings.HasPrefix(kw, "/") && strings.HasSuffix(kw, "/")) {
				continue
			}
			if strings.Contains(titleLower, strings.ToLower(kw)) {
				matched = false
				reason = "命中排除词：" + kw
				break
			}
		}
	}
	if matched {
		for _, re := range cf.excREs {
			if re.MatchString(item.Title) {
				matched = false
				reason = "命中排除正则"
				break
			}
		}
	}

	item.YearMismatch = cf.spec.yearMismatch(item.Parsed.DetectedYear)
	if cf.spec.StrictYear && item.YearMismatch {
		matched = false
		reason = fmt.Sprintf("年份不符（资源 %d ≠ 目标 %d）", item.Parsed.DetectedYear, cf.spec.ExpectedYear)
	}
	item.Matched = matched
	item.FilterReason = reason

	// Direction 2: Seen hash + Local Library Episode/Quality check
	item.LibraryStatus = "new"
	item.LibraryNote = ""

	isRecoveringFailedEp := false
	if len(failedEpisodes) > 0 && item.Parsed.HasEpisode && item.Parsed.Season > 0 && item.Parsed.Episode > 0 {
		if fmap := failedEpisodes[item.Parsed.Season]; len(fmap) > 0 {
			end := item.Parsed.EpisodeEnd
			if end < item.Parsed.Episode {
				end = item.Parsed.Episode
			}
			for ep := item.Parsed.Episode; ep <= end; ep++ {
				if fmap[ep] {
					isRecoveringFailedEp = true
					break
				}
			}
		}
	}

	if st, seen := seenHashes[item.InfoHash]; seen {
		if st == "skipped" && isRecoveringFailedEp {
			// Primary candidate for this episode failed (e.g. expired 115 share);
			// unlock this previously skipped alternate candidate for automatic fallback!
			item.LibraryStatus = "new"
			item.LibraryNote = "主链接失效 · 候选兜底可用"
		} else {
			item.LibraryStatus = "seen_hash"
			switch st {
			case "organized":
				item.LibraryNote = "已入库完成"
			case "organizing":
				item.LibraryNote = "正在整理入库"
			case "downloading", "queued":
				item.LibraryNote = "已在 115 离线队列"
			case "completed":
				item.LibraryNote = "已提交转存/离线"
			case "failed":
				item.LibraryNote = "链接已失效/失败（已排除）"
			case "skipped":
				item.LibraryNote = "已标记跳过历史"
			default:
				item.LibraryNote = "已处理 (" + st + ")"
			}
		}
	} else if len(seenEpisodes) > 0 && item.Parsed.HasEpisode && item.Parsed.Season > 0 && item.Parsed.Episode > 0 {
		// Cross-check episode deduplication: even when every drop uses a brand-new 115 share code
		// (or when delivering to CMS where 115-direct's local library is empty), skip any episode
		// already tracked (submitted / organized / skipped) under this subscription — UNLESS
		// this episode has an unresolved failure needing a fallback candidate.
		epMap := seenEpisodes[item.Parsed.Season]
		if len(epMap) > 0 {
			end := item.Parsed.EpisodeEnd
			if end < item.Parsed.Episode {
				end = item.Parsed.Episode
			}
			allTracked := true
			lastStatus := ""
			for ep := item.Parsed.Episode; ep <= end; ep++ {
				st, ok := epMap[ep]
				if !ok || (st == "skipped" && failedEpisodes[item.Parsed.Season][ep]) {
					allTracked = false
					break
				}
				if lastStatus == "" || lastStatus == "skipped" {
					lastStatus = st
				}
			}
			if allTracked {
				item.LibraryStatus = "seen_hash"
				if lastStatus == "skipped" {
					item.LibraryNote = "已跳过 " + item.Parsed.EpisodeLabel + "（换分享码自动去重）"
				} else {
					item.LibraryNote = "已追过 " + item.Parsed.EpisodeLabel + "（换分享码自动去重）"
				}
			}
		}
	}
	if item.LibraryStatus == "new" && lib != nil && cf.spec.SkipInLibrary {
		if lib.Kind == "movie" && lib.HasMovie {
			watchedBlocked := false
			watchedNote := ""
			if cf.spec.AllowUpgrade && cf.spec.SkipWatchedUpgrade && lib.Watched != nil && lib.Watched.Configured {
				if !lib.Watched.Reachable {
					watchedBlocked = true
					watchedNote = "Jellyfin 暂不可达 · 保守免洗版"
				} else if lib.Watched.MoviePlayed {
					watchedBlocked = true
					watchedNote = "已观看 · 免洗版"
				}
			}
			if cf.spec.AllowUpgrade && !watchedBlocked && organize.CompareQuality(item.Parsed.Quality, lib.MovieBest) > 0 {
				item.LibraryStatus = "upgrade"
				item.LibraryNote = fmt.Sprintf("可洗版升级：%s → %s", nonEmpty(formatQualitySummary(lib.MovieBest), "旧版"), nonEmpty(item.Parsed.QualityLabel, "新版"))
			} else {
				item.LibraryStatus = "in_library"
				if watchedNote != "" && organize.CompareQuality(item.Parsed.Quality, lib.MovieBest) > 0 {
					item.LibraryNote = watchedNote
				} else if best := formatQualitySummary(lib.MovieBest); best != "" {
					item.LibraryNote = "库中已有该电影（" + best + "）"
				} else {
					item.LibraryNote = "库中已有该电影"
				}
			}
		} else if lib.Kind == "tv" && item.Parsed.HasEpisode && item.Parsed.Season > 0 && item.Parsed.Episode > 0 {
			seasonMap := lib.Episodes[item.Parsed.Season]
			if len(seasonMap) > 0 {
				allExist := true
				canUpgradeAny := false
				blockedByWatched := false
				blockedByUnreachable := false
				var upgradeFrom store.Quality
				end := item.Parsed.EpisodeEnd
				if end < item.Parsed.Episode {
					end = item.Parsed.Episode
				}
				for ep := item.Parsed.Episode; ep <= end; ep++ {
					existingQ, ok := seasonMap[ep]
					if !ok {
						allExist = false
						break
					}
					if cf.spec.AllowUpgrade && organize.CompareQuality(item.Parsed.Quality, existingQ) > 0 {
						if cf.spec.SkipWatchedUpgrade && lib.Watched != nil && lib.Watched.Configured {
							if !lib.Watched.Reachable {
								blockedByUnreachable = true
								continue
							}
							if lib.Watched.IsEpisodePlayed(item.Parsed.Season, ep) {
								blockedByWatched = true
								continue
							}
						}
						canUpgradeAny = true
						upgradeFrom = existingQ
					}
				}
				if allExist {
					if canUpgradeAny {
						item.LibraryStatus = "upgrade"
						item.LibraryNote = fmt.Sprintf("可洗版升级 %s：%s → %s",
							item.Parsed.EpisodeLabel,
							nonEmpty(formatQualitySummary(upgradeFrom), "旧版"),
							nonEmpty(item.Parsed.QualityLabel, "新版"))
					} else {
						item.LibraryStatus = "in_library"
						if blockedByWatched {
							item.LibraryNote = "已观看 " + item.Parsed.EpisodeLabel + " · 免洗版"
						} else if blockedByUnreachable {
							item.LibraryNote = "Jellyfin 暂不可达 · 保守免洗版"
						} else {
							item.LibraryNote = "库中已有 " + item.Parsed.EpisodeLabel
						}
					}
				}
			}
		} else if lib.Kind == "tv" && item.Parsed.IsSeasonPack && item.Parsed.RawSeason > 0 && len(lib.SeasonTotals) > 0 {
			sStart := item.Parsed.RawSeason
			sEnd := item.Parsed.SeasonEnd
			if sEnd < sStart {
				sEnd = sStart
			}
			allSeasonsFull := true
			for s := sStart; s <= sEnd; s++ {
				wantCnt := lib.SeasonTotals[s]
				if wantCnt <= 0 || len(lib.Episodes[s]) < wantCnt {
					allSeasonsFull = false
					break
				}
			}
			if allSeasonsFull {
				item.LibraryStatus = "in_library"
				item.LibraryNote = "库中已有 " + nonEmpty(item.Parsed.EpisodeLabel, fmt.Sprintf("S%02d 全季", sStart))
			}
		}
	}

	if item.Matched && item.LibraryStatus == "new" && item.LibraryNote == "" && deferredResProbe {
		item.LibraryNote = fmt.Sprintf("提交前自动探测 ≥ %dP", cf.spec.MinResolution)
	}

	item.Actionable = item.Matched && (item.LibraryStatus == "new" || item.LibraryStatus == "upgrade")
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}
