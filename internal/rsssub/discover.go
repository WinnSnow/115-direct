package rsssub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

// TMDBDiscoverClient is an optional interface implemented by *tmdb.Client for trending/discover lists.
type TMDBDiscoverClient interface {
	DiscoverList(ctx context.Context, category string, page int) ([]tmdb.Candidate, error)
}

// TMDBSearchPageClient is an optional interface implemented by *tmdb.Client for paginated search.
type TMDBSearchPageClient interface {
	SearchPage(ctx context.Context, query string, page int) ([]tmdb.Candidate, error)
}

type DiscoverRequest struct {
	Source string `json:"source"` // tmdb_cn_tv | tmdb_on_air | tmdb_trending_tv | tmdb_anime | tmdb_trending_movie | douban_tv | douban_movie
	Query  string `json:"query"`
	Kind   string `json:"kind"` // "" | tv | movie
	Page   int    `json:"page"`
}

type DiscoverItem struct {
	Source                string  `json:"source"` // tmdb | douban
	Kind                  string  `json:"kind"`   // tv | movie
	TMDBID                int64   `json:"tmdb_id,omitempty"`
	IMDbID                string  `json:"imdb_id,omitempty"`
	DoubanID              string  `json:"douban_id,omitempty"`
	Title                 string  `json:"title"`
	OriginalTitle         string  `json:"original_title,omitempty"`
	Year                  int     `json:"year,omitempty"`
	Date                  string  `json:"date,omitempty"`
	Rating                float64 `json:"rating,omitempty"`
	DoubanRating          float64 `json:"douban_rating,omitempty"`
	Overview              string  `json:"overview,omitempty"`
	Subtitle              string  `json:"subtitle,omitempty"`
	EpisodesInfo          string  `json:"episodes_info,omitempty"`
	PosterPath            string  `json:"poster_path,omitempty"`
	PosterURL             string  `json:"poster_url,omitempty"`
	DoubanURL             string  `json:"douban_url,omitempty"`
	Subscribed            bool    `json:"subscribed,omitempty"`
	SubscriptionID        string  `json:"subscription_id,omitempty"`
	SubscriptionLifecycle string  `json:"subscription_lifecycle,omitempty"`
	LibraryEpisodes       int     `json:"library_episodes,omitempty"`
	LibraryInLib          bool    `json:"library_in_lib,omitempty"`
}

type DiscoverResponse struct {
	Source      string         `json:"source"`
	Query       string         `json:"query,omitempty"`
	Page        int            `json:"page"`
	HasMore     bool           `json:"has_more"`
	Total       int            `json:"total,omitempty"`
	Items       []DiscoverItem `json:"items"`
	FallbackMsg string         `json:"fallback_message,omitempty"`
}

type DiscoverDetailRequest struct {
	Kind     string
	TMDBID   int64
	DoubanID string
	Title    string
	Year     int
}

type ExistingSubBrief struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Season    int    `json:"season"`
	Lifecycle string `json:"lifecycle"`
	Enabled   bool   `json:"enabled"`
}

type DiscoverDetailResponse struct {
	Kind                  string               `json:"kind"`
	TMDBID                int64                `json:"tmdb_id,omitempty"`
	IMDbID                string               `json:"imdb_id,omitempty"`
	DoubanID              string               `json:"douban_id,omitempty"`
	DoubanURL             string               `json:"douban_url,omitempty"`
	DoubanRating          float64              `json:"douban_rating,omitempty"`
	Title                 string               `json:"title"`
	OriginalTitle         string               `json:"original_title,omitempty"`
	Year                  int                  `json:"year,omitempty"`
	Date                  string               `json:"date,omitempty"`
	Rating                float64              `json:"rating,omitempty"`
	Runtime               int                  `json:"runtime,omitempty"`
	Genres                []string             `json:"genres,omitempty"`
	Overview              string               `json:"overview,omitempty"`
	PosterURL             string               `json:"poster_url,omitempty"`
	BackdropURL           string               `json:"backdrop_url,omitempty"`
	Status                string               `json:"status,omitempty"`
	TMDBEnded             bool                 `json:"tmdb_ended,omitempty"`
	InProduction          bool                 `json:"in_production,omitempty"`
	EpisodeCount          int                  `json:"episode_count,omitempty"`
	LastEpisode           *tmdb.EpisodeBrief   `json:"last_episode_to_air,omitempty"`
	NextEpisode           *tmdb.EpisodeBrief   `json:"next_episode_to_air,omitempty"`
	Seasons               []tmdb.SeasonSummary `json:"seasons,omitempty"`
	Aka                   []string             `json:"aka,omitempty"`
	LibraryBySeason       map[int]int          `json:"library_by_season,omitempty"`
	LibraryTotalEpisodes  int                  `json:"library_total_episodes,omitempty"`
	LibraryInLib          bool                 `json:"library_in_lib,omitempty"`
	ExistingSubscriptions []ExistingSubBrief   `json:"existing_subscriptions,omitempty"`
	SuggestedQuery        string               `json:"suggested_query"`
	SuggestedSeason       int                  `json:"suggested_season,omitempty"`
	TMDBResolved          bool                 `json:"tmdb_resolved"`
}

var (
	reDoubanSubjectURL = regexp.MustCompile(`(?i)(?:(?:movie|m)\.douban\.com/(?:(?:movie|tv)/)?subject/|douban[:/])(\d{5,12})`)
	reDoubanYear4      = regexp.MustCompile(`\b((?:19|20)\d{2})\b`)
	reDoubanHost       = regexp.MustCompile(`^img[0-9a-z-]*\.doubanio\.com$`)
)

type doubanCacheEntry struct {
	items     []DiscoverItem
	total     int
	fetchedAt time.Time
}

type doubanSubjectCacheEntry struct {
	subject   *doubanSubject
	fetchedAt time.Time
}

type doubanTMDBMapEntry struct {
	kind      string
	tmdbID    int64
	fetchedAt time.Time
}

type discoverMetaCacheEntry struct {
	detail    DiscoverDetailResponse
	fetchedAt time.Time
}

var (
	doubanCacheMu sync.RWMutex
	doubanCache   = map[string]doubanCacheEntry{}
	doubanHTTP    = &http.Client{Timeout: 8 * time.Second}
)

type doubanSubject struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	OriginalTitle string   `json:"original_title"`
	Year          string   `json:"year"`
	Type          string   `json:"type"` // tv | movie
	EpisodesCount int      `json:"episodes_count"`
	Rating        float64  `json:"rating"`
	Intro         string   `json:"intro"`
	PosterRawURL  string   `json:"poster_raw_url"`
	Aka           []string `json:"aka"`
	PubDate       string   `json:"pubdate"`
	Genres        []string `json:"genres"`
}

func extractDoubanID(q string) string {
	m := reDoubanSubjectURL.FindStringSubmatch(strings.TrimSpace(q))
	if len(m) >= 2 {
		return m[1]
	}
	return ""
}

func doubanPosterProxyURL(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return ""
	}
	return "/api/v1/rss/discover/poster?url=" + url.QueryEscape(u)
}

func tmdbPosterProxyURL(path string) string {
	p := strings.TrimSpace(path)
	if p == "" {
		return ""
	}
	return "/api/v1/tmdb/image?path=" + url.QueryEscape(p)
}

var mediaKeyReplacer = strings.NewReplacer(" ", "", "：", ":", "·", "", "-", "", "—", "", "《", "", "》", "", "（", "(", "）", ")")

func normalizeMediaKey(title string) string {
	return mediaKeyReplacer.Replace(strings.ToLower(strings.TrimSpace(title)))
}

func (s *Service) doubanClient() *http.Client {
	if s.DoubanHTTP != nil {
		return s.DoubanHTTP
	}
	return doubanHTTP
}

func (s *Service) DiscoverMedia(ctx context.Context, req DiscoverRequest) (*DiscoverResponse, error) {
	source := strings.ToLower(strings.TrimSpace(req.Source))
	if source == "" {
		source = "tmdb_cn_tv"
	}
	query := strings.TrimSpace(req.Query)
	kindFilter := mediaKind(req.Kind)
	page := req.Page
	if page <= 0 {
		page = 1
	}

	resp := &DiscoverResponse{Source: source, Query: query, Page: page, Items: []DiscoverItem{}}

	// 1. Direct Douban URL or douban:<id> paste -> fetch Douban subject + resolve TMDB!
	if dbID := extractDoubanID(query); dbID != "" {
		sub, err := s.fetchDoubanSubject(ctx, dbID, kindFilter)
		if err != nil {
			return nil, fmt.Errorf("解析豆瓣条目失败：%w", err)
		}
		item := discoverItemFromDoubanSubject(sub)
		if kindFilter != "" && item.Kind != kindFilter {
			return resp, nil
		}
		if cand := s.resolveDoubanToTMDB(ctx, sub.Title, sub.OriginalTitle, sub.Aka, parseIntSafe(sub.Year), item.Kind); cand != nil {
			item.TMDBID = cand.ID
			item.Kind = cand.Kind
			if cand.PosterPath != "" {
				item.PosterPath = cand.PosterPath
				item.PosterURL = tmdbPosterProxyURL(cand.PosterPath)
			}
			if cand.Rating > 0 {
				item.Rating = cand.Rating
			}
			if item.OriginalTitle == "" {
				item.OriginalTitle = cand.OriginalTitle
			}
		}
		resp.Items = []DiscoverItem{item}
		s.enrichDiscoverItems(ctx, resp.Items)
		return resp, nil
	}

	// 2. Keyword search -> TMDB search (paginated) + lightweight Douban suggest blend on page 1!
	if query != "" {
		var tmdbItems []tmdb.Candidate
		var tmdbErr error
		var dbItems []DiscoverItem

		var wg sync.WaitGroup
		if s.TMDB != nil {
			wg.Add(1)
			go func() {
				defer wg.Done()
				tCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				defer cancel()
				if sp, ok := s.TMDB.(TMDBSearchPageClient); ok {
					tmdbItems, tmdbErr = sp.SearchPage(tCtx, query, page)
				} else if page == 1 {
					tmdbItems, tmdbErr = s.TMDB.Search(tCtx, query)
				}
			}()
		}
		if page == 1 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				dCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				defer cancel()
				if list, err := s.searchDoubanSuggest(dCtx, query); err == nil {
					dbItems = list
				}
			}()
		}
		wg.Wait()

		resp.Items = mergeDiscoverItems(tmdbItems, dbItems, kindFilter)

		if len(resp.Items) == 0 && tmdbErr != nil {
			return nil, fmt.Errorf("搜索 TMDB 失败：%w", tmdbErr)
		}
		resp.HasMore = len(tmdbItems) >= 18 && page < 5
		s.enrichDiscoverItems(ctx, resp.Items)
		return resp, nil
	}

	// 3. Discovery Wall (no query) - exact 24-item pages (divisible by 2,3,4,6,8 -> zero trailing empty grid slots!)
	const pageSize = 24
	switch source {
	case "douban_tv", "douban_tv_hot", "douban_movie", "douban_movie_top":
		collection := "tv_domestic"
		fallbackCat := "cn_tv"
		switch source {
		case "douban_tv_hot":
			collection = "tv_hot"
			fallbackCat = "trending_tv"
		case "douban_movie":
			collection = "movie_showing"
			fallbackCat = "now_playing"
		case "douban_movie_top":
			collection = "movie_hot_gaia"
			fallbackCat = "trending_movie"
		}
		start := (page - 1) * pageSize
		items, total, err := fetchDoubanCollection(ctx, collection, start, pageSize)
		if err != nil || (len(items) == 0 && page == 1) {
			// Graceful fallback to TMDB so the discovery wall never breaks!
			resp.FallbackMsg = "豆瓣榜单暂时受限，已自动回退到 TMDB 热播榜"
			cands, hasMore, tErr := s.fetchTMDBDiscoverBatch(ctx, fallbackCat, page, pageSize)
			if tErr == nil {
				for _, c := range cands {
					resp.Items = append(resp.Items, discoverItemFromTMDBCandidate(c))
				}
				resp.HasMore = hasMore
			} else if err != nil {
				return nil, fmt.Errorf("加载豆瓣榜单失败：%w", err)
			}
		} else {
			resp.Items = items
			resp.Total = total
			resp.HasMore = len(items) > 0 && (total == 0 || start+len(items) < total) && page < 10
		}
	default:
		cat := strings.TrimPrefix(source, "tmdb_")
		switch cat {
		case "cn_tv", "on_the_air", "trending_tv", "us_tv", "jpkr_tv", "anime", "trending_movie", "now_playing":
		default:
			cat = "cn_tv"
		}
		cands, hasMore, err := s.fetchTMDBDiscoverBatch(ctx, cat, page, pageSize)
		if err != nil {
			return nil, fmt.Errorf("加载 TMDB 发现榜单失败：%w", err)
		}
		for _, c := range cands {
			if kindFilter != "" && c.Kind != kindFilter {
				continue
			}
			resp.Items = append(resp.Items, discoverItemFromTMDBCandidate(c))
		}
		resp.HasMore = hasMore
	}

	s.enrichDiscoverItems(ctx, resp.Items)
	return resp, nil
}

// fetchTMDBDiscoverBatch stitches TMDB's 20-item pages into exact 24-item UI pages so every grid
// row (2/3/4/6/8 columns) fills completely with zero empty trailing slots.
func (s *Service) fetchTMDBDiscoverBatch(ctx context.Context, category string, uiPage, pageSize int) ([]tmdb.Candidate, bool, error) {
	if uiPage <= 0 {
		uiPage = 1
	}
	if pageSize <= 0 {
		pageSize = 24
	}
	startIdx := (uiPage - 1) * pageSize
	endIdx := uiPage * pageSize
	firstPage := startIdx/20 + 1
	lastPage := (endIdx-1)/20 + 1

	// Fetch required TMDB pages in parallel (at most 2 pages; cached 30m in tmdb.Client)
	pageResults := make([][]tmdb.Candidate, lastPage-firstPage+1)
	pageErrs := make([]error, lastPage-firstPage+1)
	var wg sync.WaitGroup
	for p := firstPage; p <= lastPage; p++ {
		wg.Add(1)
		go func(tp, slot int) {
			defer wg.Done()
			pageResults[slot], pageErrs[slot] = s.fetchTMDBDiscover(ctx, category, tp)
		}(p, p-firstPage)
	}
	wg.Wait()

	if pageErrs[0] != nil {
		return nil, false, pageErrs[0]
	}

	combined := make([]tmdb.Candidate, 0, len(pageResults)*20)
	fullPages := true
	for i, list := range pageResults {
		if pageErrs[i] != nil {
			fullPages = false
			break
		}
		combined = append(combined, list...)
		if len(list) < 20 {
			fullPages = false
		}
	}
	baseOffset := (firstPage - 1) * 20
	relStart := startIdx - baseOffset
	if relStart < 0 {
		relStart = 0
	}
	if relStart >= len(combined) {
		return []tmdb.Candidate{}, false, nil
	}
	relEnd := relStart + pageSize
	if relEnd > len(combined) {
		relEnd = len(combined)
	}
	slice := combined[relStart:relEnd]
	// Deduplicate within page
	out := make([]tmdb.Candidate, 0, len(slice))
	seen := map[string]bool{}
	for _, c := range slice {
		k := fmt.Sprintf("%s:%d", c.Kind, c.ID)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, c)
	}
	hasMore := fullPages && uiPage < 10 && len(combined) >= relEnd
	return out, hasMore, nil
}

// Keep each TMDB identity, even if several films share a title and year. Year
// zero indexes the entire name/kind group for unambiguous weak matches only.
func mergeDiscoverItems(cands []tmdb.Candidate, suggestions []DiscoverItem, kind string) []DiscoverItem {
	type mediaKey struct {
		title, kind string
		year        int
	}
	items := make([]DiscoverItem, 0, len(cands)+len(suggestions))
	seenKey := make(map[mediaKey][]int)
	for _, c := range cands {
		if kind != "" && c.Kind != kind {
			continue
		}
		key := mediaKey{normalizeMediaKey(c.Title), c.Kind, c.Year}
		if c.Year > 0 {
			seenKey[key] = append(seenKey[key], len(items))
			key.year = 0
		}
		seenKey[key] = append(seenKey[key], len(items))
		items = append(items, discoverItemFromTMDBCandidate(c))
	}

	// A weak match must be one-to-one in both directions. For example, a
	// single undated TMDB hit cannot disambiguate two dated Douban remakes.
	doubanCount := make(map[mediaKey]int)
	for _, d := range suggestions {
		doubanCount[mediaKey{normalizeMediaKey(d.Title), d.Kind, 0}]++
	}
	seenDouban := make(map[string]bool)
	for _, d := range suggestions {
		if (kind != "" && d.Kind != kind) || (d.DoubanID != "" && seenDouban[d.DoubanID]) {
			continue
		}
		seenDouban[d.DoubanID] = true
		key := mediaKey{normalizeMediaKey(d.Title), d.Kind, d.Year}
		hits := seenKey[key]
		if d.Year == 0 || len(hits) == 0 {
			key.year = 0
			hits = seenKey[key]
			if doubanCount[key] != 1 || (len(hits) == 1 && d.Year > 0 && items[hits[0]].Year > 0) {
				hits = nil
			}
		}
		if len(hits) != 1 || items[hits[0]].DoubanID != "" {
			items = append(items, d)
			continue
		}
		it := &items[hits[0]]
		it.DoubanID, it.DoubanURL, it.DoubanRating = d.DoubanID, d.DoubanURL, d.DoubanRating
		it.EpisodesInfo = d.EpisodesInfo
		it.OriginalTitle = nonEmpty(it.OriginalTitle, d.OriginalTitle)
		it.PosterURL = nonEmpty(it.PosterURL, d.PosterURL)
		if it.Year == 0 {
			it.Year = d.Year
		}
	}
	return items
}

func discoverItemFromTMDBCandidate(c tmdb.Candidate) DiscoverItem {
	return DiscoverItem{
		Source:        "tmdb",
		Kind:          c.Kind,
		TMDBID:        c.ID,
		Title:         c.Title,
		OriginalTitle: c.OriginalTitle,
		Year:          c.Year,
		Date:          c.Date,
		Rating:        c.Rating,
		Overview:      c.Overview,
		PosterPath:    c.PosterPath,
		PosterURL:     tmdbPosterProxyURL(c.PosterPath),
	}
}

func discoverItemFromDoubanSubject(sub *doubanSubject) DiscoverItem {
	kind := sub.Type
	if kind != "tv" && kind != "movie" {
		if sub.EpisodesCount > 0 {
			kind = "tv"
		} else {
			kind = "movie"
		}
	}
	epInfo := ""
	if sub.EpisodesCount > 0 {
		epInfo = fmt.Sprintf("共 %d 集", sub.EpisodesCount)
	}
	return DiscoverItem{
		Source:        "douban",
		Kind:          kind,
		DoubanID:      sub.ID,
		DoubanURL:     "https://movie.douban.com/subject/" + sub.ID + "/",
		Title:         sub.Title,
		OriginalTitle: sub.OriginalTitle,
		Year:          parseIntSafe(sub.Year),
		Date:          sub.PubDate,
		DoubanRating:  sub.Rating,
		Overview:      sub.Intro,
		EpisodesInfo:  epInfo,
		PosterURL:     doubanPosterProxyURL(sub.PosterRawURL),
	}
}

func (s *Service) fetchTMDBDiscover(ctx context.Context, category string, page int) ([]tmdb.Candidate, error) {
	if s.TMDB == nil {
		return nil, fmt.Errorf("未配置 TMDB API")
	}
	dc, ok := s.TMDB.(TMDBDiscoverClient)
	if !ok {
		return nil, fmt.Errorf("当前 TMDB 客户端不支持发现榜单")
	}
	return dc.DiscoverList(ctx, category, page)
}

func (s *Service) enrichDiscoverItems(ctx context.Context, items []DiscoverItem) {
	if s == nil || s.Store == nil || len(items) == 0 {
		return
	}
	subs, _ := s.Store.ListRSSSubscriptions(ctx)
	links, _ := s.Store.ListLinks(ctx)

	type subInfo struct {
		id        string
		lifecycle string
	}
	subByTMDB := map[string]subInfo{}
	subByTitle := map[string]subInfo{}
	for _, sub := range subs {
		lc := "subscribing"
		if sub.LastStatus == "completed" {
			lc = "completed"
		} else if sub.LastStatus == "error" || !sub.Enabled {
			lc = "incomplete"
		}
		info := subInfo{id: sub.ID, lifecycle: lc}
		if sub.TMDBID > 0 && sub.TMDBKind != "" {
			k := fmt.Sprintf("%s:%d", sub.TMDBKind, sub.TMDBID)
			if _, exists := subByTMDB[k]; !exists || lc != "completed" {
				subByTMDB[k] = info
			}
			// A bound subscription belongs to its TMDB version, not every
			// same-name Douban-only release.
			continue
		}
		for _, candidateName := range []string{sub.TMDBTitle, sub.Query, sub.Name} {
			nk := normalizeMediaKey(candidateName)
			if nk != "" {
				if _, exists := subByTitle[nk]; !exists || lc != "completed" {
					subByTitle[nk] = info
				}
			}
		}
	}

	libEpsByTMDB := map[string]map[string]bool{}
	libMovieByTMDB := map[int64]bool{}
	for _, l := range links {
		if l.Deleted != "" || l.Unavailable || l.Suppressed != "" || l.TMDBID <= 0 {
			continue
		}
		if l.Kind == "movie" {
			libMovieByTMDB[l.TMDBID] = true
			continue
		}
		if l.Kind == "tv" && l.Season > 0 && l.Episode > 0 {
			k := fmt.Sprintf("tv:%d", l.TMDBID)
			if libEpsByTMDB[k] == nil {
				libEpsByTMDB[k] = map[string]bool{}
			}
			end := l.EpisodeEnd
			if end < l.Episode || end-l.Episode > 50 {
				end = l.Episode
			}
			for ep := l.Episode; ep <= end; ep++ {
				libEpsByTMDB[k][fmt.Sprintf("%d:%d", l.Season, ep)] = true
			}
		}
	}

	for i := range items {
		it := &items[i]
		if it.TMDBID > 0 {
			k := fmt.Sprintf("%s:%d", it.Kind, it.TMDBID)
			if si, ok := subByTMDB[k]; ok {
				it.Subscribed = true
				it.SubscriptionID = si.id
				it.SubscriptionLifecycle = si.lifecycle
			}
			if it.Kind == "movie" {
				if libMovieByTMDB[it.TMDBID] {
					it.LibraryInLib = true
					it.LibraryEpisodes = 1
				}
			} else if eps := libEpsByTMDB[k]; len(eps) > 0 {
				it.LibraryInLib = true
				it.LibraryEpisodes = len(eps)
			}
		} else if nk := normalizeMediaKey(it.Title); nk != "" {
			if si, ok := subByTitle[nk]; ok {
				it.Subscribed = true
				it.SubscriptionID = si.id
				it.SubscriptionLifecycle = si.lifecycle
			}
		}
	}
}

func cloneDiscoverDetailMeta(src DiscoverDetailResponse) *DiscoverDetailResponse {
	cp := src
	if src.Genres != nil {
		cp.Genres = append([]string(nil), src.Genres...)
	}
	if src.Aka != nil {
		cp.Aka = append([]string(nil), src.Aka...)
	}
	if src.Seasons != nil {
		cp.Seasons = append([]tmdb.SeasonSummary(nil), src.Seasons...)
	}
	if src.LastEpisode != nil {
		ep := *src.LastEpisode
		cp.LastEpisode = &ep
	}
	if src.NextEpisode != nil {
		ep := *src.NextEpisode
		cp.NextEpisode = &ep
	}
	cp.LibraryBySeason = map[int]int{}
	cp.LibraryTotalEpisodes = 0
	cp.LibraryInLib = false
	cp.ExistingSubscriptions = nil
	return &cp
}

func (s *Service) getCachedDetailMeta(key string) (*DiscoverDetailResponse, bool) {
	if s == nil || key == "" {
		return nil, false
	}
	s.detailMetaMu.RLock()
	ent, ok := s.detailMetaCache[key]
	s.detailMetaMu.RUnlock()
	if !ok || time.Since(ent.fetchedAt) >= 15*time.Minute {
		return nil, false
	}
	return cloneDiscoverDetailMeta(ent.detail), true
}

func (s *Service) putCachedDetailMeta(key string, detail DiscoverDetailResponse) {
	if s == nil || key == "" {
		return
	}
	clean := cloneDiscoverDetailMeta(detail)
	s.detailMetaMu.Lock()
	if s.detailMetaCache == nil {
		s.detailMetaCache = map[string]discoverMetaCacheEntry{}
	}
	if len(s.detailMetaCache) >= 512 {
		s.detailMetaCache = map[string]discoverMetaCacheEntry{}
	}
	s.detailMetaCache[key] = discoverMetaCacheEntry{detail: *clean, fetchedAt: time.Now()}
	s.detailMetaMu.Unlock()
}

func (s *Service) getCachedDoubanTMDB(doubanID string) (string, int64, bool) {
	if s == nil || doubanID == "" {
		return "", 0, false
	}
	s.detailMetaMu.RLock()
	ent, ok := s.doubanTMDBCache[doubanID]
	s.detailMetaMu.RUnlock()
	if !ok || ent.tmdbID <= 0 || time.Since(ent.fetchedAt) >= 30*time.Minute {
		return "", 0, false
	}
	return ent.kind, ent.tmdbID, true
}

func (s *Service) putCachedDoubanTMDB(doubanID, kind string, tmdbID int64) {
	if s == nil || doubanID == "" || tmdbID <= 0 || (kind != "tv" && kind != "movie") {
		return
	}
	s.detailMetaMu.Lock()
	if s.doubanTMDBCache == nil {
		s.doubanTMDBCache = map[string]doubanTMDBMapEntry{}
	}
	if len(s.doubanTMDBCache) >= 512 {
		s.doubanTMDBCache = map[string]doubanTMDBMapEntry{}
	}
	s.doubanTMDBCache[doubanID] = doubanTMDBMapEntry{kind: kind, tmdbID: tmdbID, fetchedAt: time.Now()}
	s.detailMetaMu.Unlock()
}

func (s *Service) GetDiscoverDetail(ctx context.Context, req DiscoverDetailRequest) (*DiscoverDetailResponse, error) {
	kind := mediaKind(req.Kind)
	tmdbID := req.TMDBID
	doubanID := strings.TrimSpace(req.DoubanID)
	reqTitle := strings.TrimSpace(req.Title)

	cacheKey := fmt.Sprintf("%s:%d:%s:%s:%d", kind, tmdbID, doubanID, reqTitle, req.Year)
	var out *DiscoverDetailResponse
	if cached, ok := s.getCachedDetailMeta(cacheKey); ok {
		out = cached
	}

	if out == nil {
		var dbSub *doubanSubject
		var tmdbDet *tmdb.Details
		var preCand *tmdb.Candidate
		preScore := -1.0

		// Check if doubanID -> TMDB ID mapping is already cached from an earlier view.
		if tmdbID <= 0 && doubanID != "" {
			if cKind, cID, ok := s.getCachedDoubanTMDB(doubanID); ok {
				kind = cKind
				tmdbID = cID
			}
		}

		// Stage 1: Fetch Douban subject AND TMDB search/details IN PARALLEL!
		// Previously Douban -> TMDB Search (up to 4x serial) -> TMDB Details ran sequentially (~1.5-2.3s).
		var wg sync.WaitGroup
		if doubanID != "" {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if sub, err := s.fetchDoubanSubject(ctx, doubanID, kind); err == nil && sub != nil {
					dbSub = sub
				}
			}()
		}
		if s.TMDB != nil {
			if tmdbID > 0 && (kind == "tv" || kind == "movie") {
				wg.Add(1)
				go func(k string, id int64) {
					defer wg.Done()
					if det, err := s.mediaDetails(ctx, k, id); err == nil && det != nil {
						tmdbDet = det
					}
				}(kind, tmdbID)
			} else if tmdbID <= 0 && reqTitle != "" {
				wg.Add(1)
				go func() {
					defer wg.Done()
					cand, score := s.searchBestTMDBForQuery(ctx, reqTitle, reqTitle, "", req.Year, kind, true)
					preCand = cand
					preScore = score
					// Confident match right away (e.g. exact title + kind = 90, or exact title + exact year = 85):
					// immediately fetch TMDB details without waiting for Douban to finish!
					if cand != nil && score >= 85 {
						if det, err := s.mediaDetails(ctx, cand.Kind, cand.ID); err == nil && det != nil {
							tmdbDet = det
						}
					}
				}()
			}
		}
		wg.Wait()

		alreadySearched, targetYear := reqTitle, req.Year
		if dbSub != nil {
			if kind == "" || req.TMDBID <= 0 {
				kind = mediaKind(dbSub.Type)
			}
			if y := parseIntSafe(dbSub.Year); y > 0 {
				targetYear = y
			}
			// The parallel title lookup may have run without the subject's year.
			// Re-rank with the actual Douban metadata before caching any mapping.
			if req.TMDBID <= 0 && preCand != nil && ((targetYear > 0 && preCand.Year != targetYear) || (kind != "" && preCand.Kind != kind)) {
				preCand, preScore, tmdbDet, alreadySearched = nil, -1, nil, ""
			}
		}
		if tmdbDet != nil {
			tmdbID = tmdbDet.ID
			kind = tmdbDet.Kind
		}

		// Stage 2: Only if Stage 1 did not already resolve TMDB details, refine using Douban's
		// full title / original_title / aka / year (searching remaining aliases concurrently).
		if tmdbDet == nil && s.TMDB != nil {
			if tmdbID <= 0 {
				title := reqTitle
				orig := ""
				var aka []string
				if dbSub != nil {
					if dbSub.Title != "" {
						title = dbSub.Title
					}
					orig = dbSub.OriginalTitle
					aka = dbSub.Aka
				}
				if preCand != nil && preScore >= 85 && (kind == "" || preCand.Kind == kind) {
					tmdbID = preCand.ID
					kind = preCand.Kind
				} else if title != "" {
					if cand := s.resolveDoubanToTMDBWithSeed(ctx, title, orig, aka, targetYear, kind, alreadySearched, preCand, preScore); cand != nil {
						tmdbID = cand.ID
						kind = cand.Kind
					}
				}
			}
			if tmdbID > 0 && (kind == "tv" || kind == "movie") {
				if det, err := s.mediaDetails(ctx, kind, tmdbID); err == nil && det != nil {
					tmdbDet = det
				}
			}
		}

		// Search results may lack a year or come from an older mapping cache.
		// Never cache or display an association disproved by the full details.
		if tmdbDet != nil {
			wrongYear := targetYear > 0 && tmdbDet.Year > 0 && targetYear != tmdbDet.Year
			wrongKind := dbSub != nil && dbSub.Type != "" && dbSub.Type != tmdbDet.Kind
			if wrongYear || wrongKind {
				if req.TMDBID > 0 {
					dbSub, doubanID = nil, ""
				} else {
					tmdbDet, tmdbID = nil, 0
					if dbSub != nil {
						kind = dbSub.Type
					}
				}
			}
		}
		if dbSub != nil && tmdbDet != nil {
			s.putCachedDoubanTMDB(doubanID, kind, tmdbID)
		}

		out = &DiscoverDetailResponse{
			Kind:            kind,
			TMDBID:          tmdbID,
			DoubanID:        doubanID,
			Year:            req.Year,
			LibraryBySeason: map[int]int{},
		}
		if doubanID != "" {
			out.DoubanURL = "https://movie.douban.com/subject/" + doubanID + "/"
		}
		if dbSub != nil {
			out.Title = dbSub.Title
			out.OriginalTitle = dbSub.OriginalTitle
			out.Year = targetYear
			out.Date = dbSub.PubDate
			out.DoubanRating = dbSub.Rating
			out.Overview = dbSub.Intro
			out.Aka = dbSub.Aka
			out.Genres = dbSub.Genres
			out.EpisodeCount = dbSub.EpisodesCount
			out.PosterURL = doubanPosterProxyURL(dbSub.PosterRawURL)
		}

		if tmdbDet != nil {
			out.TMDBResolved = true
			out.Kind = tmdbDet.Kind
			out.TMDBID = tmdbDet.ID
			out.IMDbID = tmdbDet.IMDbID
			out.Title = tmdbDet.Title
			if len(tmdbDet.SearchTitles) > 0 {
				out.Aka = cleanSlice(slices.Concat(tmdbDet.SearchTitles, out.Aka))
			}
			if tmdbDet.OriginalTitle != "" {
				out.OriginalTitle = tmdbDet.OriginalTitle
			}
			if tmdbDet.Year > 0 {
				out.Year = tmdbDet.Year
			}
			if tmdbDet.Date != "" {
				out.Date = tmdbDet.Date
			}
			out.Rating = tmdbDet.Rating
			out.Runtime = tmdbDet.Runtime
			if len(tmdbDet.Genres) > 0 {
				out.Genres = tmdbDet.Genres
			}
			if strings.TrimSpace(tmdbDet.Overview) != "" {
				out.Overview = tmdbDet.Overview
			}
			if tmdbDet.PosterPath != "" {
				out.PosterURL = tmdbPosterProxyURL(tmdbDet.PosterPath)
			}
			if tmdbDet.BackdropPath != "" {
				out.BackdropURL = tmdbPosterProxyURL(tmdbDet.BackdropPath)
			}
			out.Status = tmdbDet.Status
			out.TMDBEnded = isTMDBEnded(tmdbDet)
			out.InProduction = tmdbDet.InProduction
			out.EpisodeCount = tmdbDet.EpisodeCount
			out.LastEpisode = tmdbDet.LastEpisode
			out.NextEpisode = tmdbDet.NextEpisode

			// Filter out Season 0 specials from primary season picker unless only Season 0 exists
			var regular []tmdb.SeasonSummary
			for _, sd := range tmdbDet.Seasons {
				if sd.Number > 0 {
					regular = append(regular, sd)
				}
			}
			if len(regular) > 0 {
				out.Seasons = regular
			} else {
				out.Seasons = tmdbDet.Seasons
			}
		}

		if out.Title == "" {
			out.Title = reqTitle
		}
		if out.Kind == "" {
			out.Kind = "tv"
		}
		if out.Title == "" && !out.TMDBResolved {
			return nil, fmt.Errorf("未找到对应的作品详情")
		}

		// Pick best default season: latest aired / next airing season, else last regular season
		if out.Kind == "tv" && len(out.Seasons) > 0 {
			if out.NextEpisode != nil && out.NextEpisode.Season > 0 {
				out.SuggestedSeason = out.NextEpisode.Season
			} else if out.LastEpisode != nil && out.LastEpisode.Season > 0 {
				out.SuggestedSeason = out.LastEpisode.Season
			} else {
				out.SuggestedSeason = out.Seasons[len(out.Seasons)-1].Number
			}
			if len(out.Seasons) == 1 {
				out.SuggestedSeason = out.Seasons[0].Number
			}
		}
		out.SuggestedQuery = cleanSearchTitle(out.Title)

		if out.TMDBResolved || dbSub != nil {
			s.putCachedDetailMeta(cacheKey, *out)
		}
	}

	// Always cross-check live local library (targeted SQL lookup) & existing subscriptions
	if s.Store != nil {
		if out.TMDBID > 0 {
			links, _ := s.Store.ListLinksByTMDB(ctx, out.Kind, out.TMDBID)
			seenBySeason := map[int]map[int]bool{}
			for _, l := range links {
				if l.Deleted != "" || l.Unavailable || l.Suppressed != "" || l.TMDBID != out.TMDBID || l.Kind != out.Kind {
					continue
				}
				if out.Kind == "movie" {
					out.LibraryInLib = true
					out.LibraryTotalEpisodes = 1
					continue
				}
				if l.Season > 0 && l.Episode > 0 {
					if seenBySeason[l.Season] == nil {
						seenBySeason[l.Season] = map[int]bool{}
					}
					end := l.EpisodeEnd
					if end < l.Episode || end-l.Episode > 50 {
						end = l.Episode
					}
					for ep := l.Episode; ep <= end; ep++ {
						seenBySeason[l.Season][ep] = true
					}
				}
			}
			for sNum, epSet := range seenBySeason {
				out.LibraryBySeason[sNum] = len(epSet)
				out.LibraryTotalEpisodes += len(epSet)
			}
			if out.LibraryTotalEpisodes > 0 {
				out.LibraryInLib = true
			}
		}

		subs, _ := s.Store.ListRSSSubscriptions(ctx)
		titleKey := normalizeMediaKey(out.Title)
		for _, sub := range subs {
			matched := false
			if out.TMDBID > 0 && sub.TMDBID == out.TMDBID && sub.TMDBKind == out.Kind {
				matched = true
			} else if out.TMDBID == 0 && sub.TMDBID == 0 && titleKey != "" &&
				(normalizeMediaKey(sub.Query) == titleKey || normalizeMediaKey(sub.TMDBTitle) == titleKey) {
				matched = true
			}
			if !matched {
				continue
			}
			lc := "subscribing"
			if sub.LastStatus == "completed" {
				lc = "completed"
			} else if sub.LastStatus == "error" || !sub.Enabled {
				lc = "incomplete"
			}
			out.ExistingSubscriptions = append(out.ExistingSubscriptions, ExistingSubBrief{
				ID:        sub.ID,
				Name:      sub.Name,
				Season:    sub.Season,
				Lifecycle: lc,
				Enabled:   sub.Enabled,
			})
		}
	}

	return out, nil
}

func cleanSearchTitle(title string) string {
	t := strings.TrimSpace(title)
	return strings.Join(strings.Fields(t), " ")
}

func scoreTMDBCandidate(c tmdb.Candidate, normTarget, normOrig string, year int, preferredKind string, isPrimaryTop bool) float64 {
	// A same-name remake from another known year is not an alias, even if
	// it is the most popular (or only) TMDB result for a Douban-only title.
	if (year > 0 && c.Year > 0 && year != c.Year) || (preferredKind != "" && c.Kind != preferredKind) {
		return -1
	}
	score := 0.0
	if preferredKind != "" {
		score += 35
	}
	nc := normalizeMediaKey(c.Title)
	no := normalizeMediaKey(c.OriginalTitle)
	if nc == normTarget || no == normTarget || (normOrig != "" && (no == normOrig || nc == normOrig)) {
		score += 55
	} else if normTarget != "" && nc != "" && (strings.Contains(nc, normTarget) || strings.Contains(normTarget, nc)) {
		score += 30
	}
	if year > 0 && c.Year == year {
		score += 30
	}
	if isPrimaryTop {
		score += 5
	}
	return score
}

func (s *Service) searchBestTMDBForQuery(ctx context.Context, query, targetTitle, origTitle string, year int, preferredKind string, isPrimary bool) (*tmdb.Candidate, float64) {
	if s == nil || s.TMDB == nil || strings.TrimSpace(query) == "" {
		return nil, -1
	}
	tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	cands, err := s.TMDB.Search(tCtx, query)
	cancel()
	if err != nil || len(cands) == 0 {
		return nil, -1
	}
	normTarget := normalizeMediaKey(targetTitle)
	normOrig := normalizeMediaKey(origTitle)
	var best *tmdb.Candidate
	bestScore := -1.0
	for i := range cands {
		sc := scoreTMDBCandidate(cands[i], normTarget, normOrig, year, preferredKind, isPrimary && i == 0)
		if sc > bestScore {
			cp := cands[i]
			best = &cp
			bestScore = sc
		}
	}
	return best, bestScore
}

func (s *Service) resolveDoubanToTMDB(ctx context.Context, title, origTitle string, aka []string, year int, preferredKind string) *tmdb.Candidate {
	return s.resolveDoubanToTMDBWithSeed(ctx, title, origTitle, aka, year, preferredKind, "", nil, -1)
}

func (s *Service) resolveDoubanToTMDBWithSeed(ctx context.Context, title, origTitle string, aka []string, year int, preferredKind, alreadySearched string, seedCand *tmdb.Candidate, seedScore float64) *tmdb.Candidate {
	if s == nil || s.TMDB == nil {
		return nil
	}
	queries := []string{}
	addQ := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		if alreadySearched != "" && strings.EqualFold(v, alreadySearched) {
			return
		}
		for _, ex := range queries {
			if strings.EqualFold(ex, v) {
				return
			}
		}
		queries = append(queries, v)
	}
	addQ(title)
	if idx := strings.Index(title, " 第"); idx > 0 {
		addQ(title[:idx])
	}
	addQ(origTitle)
	for _, a := range aka {
		if len(queries) >= 4 {
			break
		}
		addQ(a)
	}

	best := seedCand
	bestScore := seedScore
	if bestScore >= 85 {
		return best
	}

	// Run the primary title query first (if not already run in Stage 1); if confident (>= 85),
	// return immediately without spawning alias queries.
	startIdx := 0
	if alreadySearched == "" && len(queries) > 0 {
		if c, sc := s.searchBestTMDBForQuery(ctx, queries[0], title, origTitle, year, preferredKind, true); sc > bestScore {
			best = c
			bestScore = sc
		}
		startIdx = 1
		if bestScore >= 85 {
			return best
		}
	}

	// Run remaining fallback queries (stripped season, original title, aka) IN PARALLEL!
	rem := queries[startIdx:]
	if len(rem) > 0 {
		type qRes struct {
			cand  *tmdb.Candidate
			score float64
		}
		results := make([]qRes, len(rem))
		var wg sync.WaitGroup
		for idx, q := range rem {
			wg.Add(1)
			go func(slot int, query string) {
				defer wg.Done()
				c, sc := s.searchBestTMDBForQuery(ctx, query, title, origTitle, year, preferredKind, false)
				results[slot] = qRes{cand: c, score: sc}
			}(idx, q)
		}
		wg.Wait()
		for _, r := range results {
			if r.score > bestScore {
				best = r.cand
				bestScore = r.score
			}
		}
	}

	if bestScore < 40 {
		return nil
	}
	return best
}

func fetchDoubanCollection(ctx context.Context, collection string, start, count int) ([]DiscoverItem, int, error) {
	if start < 0 {
		start = 0
	}
	if count <= 0 || count > 40 {
		count = 24
	}
	cacheKey := fmt.Sprintf("col:%s:%d:%d", collection, start, count)
	doubanCacheMu.RLock()
	if ent, ok := doubanCache[cacheKey]; ok && time.Since(ent.fetchedAt) < 30*time.Minute {
		cp := make([]DiscoverItem, len(ent.items))
		copy(cp, ent.items)
		total := ent.total
		doubanCacheMu.RUnlock()
		return cp, total, nil
	}
	doubanCacheMu.RUnlock()

	endpoint := fmt.Sprintf("https://m.douban.com/rexxar/api/v2/subject_collection/%s/items?start=%d&count=%d", url.PathEscape(collection), start, count)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148")
	req.Header.Set("Referer", "https://m.douban.com/tv/")
	req.Header.Set("Accept", "application/json")

	resp, err := doubanHTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("douban HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Total int `json:"total"`
		Items []struct {
			ID           string `json:"id"`
			Title        string `json:"title"`
			Type         string `json:"type"`
			Year         string `json:"year"`
			CardSubtitle string `json:"card_subtitle"`
			Info         string `json:"info"`
			EpisodesInfo string `json:"episodes_info"`
			Rating       struct {
				Value float64 `json:"value"`
			} `json:"rating"`
			Pic struct {
				Large  string `json:"large"`
				Normal string `json:"normal"`
			} `json:"pic"`
			Cover *struct {
				URL string `json:"url"`
			} `json:"cover"`
		} `json:"subject_collection_items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, 0, err
	}
	items := make([]DiscoverItem, 0, len(payload.Items))
	for _, raw := range payload.Items {
		if strings.TrimSpace(raw.ID) == "" || strings.TrimSpace(raw.Title) == "" {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(raw.Type))
		if kind != "tv" && kind != "movie" {
			if strings.HasPrefix(collection, "movie") {
				kind = "movie"
			} else {
				kind = "tv"
			}
		}
		year := parseIntSafe(raw.Year)
		subtitle := strings.TrimSpace(raw.CardSubtitle)
		if subtitle == "" {
			subtitle = strings.TrimSpace(raw.Info)
		}
		if year == 0 && subtitle != "" {
			if m := reDoubanYear4.FindStringSubmatch(subtitle); len(m) >= 2 {
				year = parseIntSafe(m[1])
			}
		}
		posterRaw := raw.Pic.Large
		if posterRaw == "" {
			posterRaw = raw.Pic.Normal
		}
		if posterRaw == "" && raw.Cover != nil {
			posterRaw = raw.Cover.URL
		}
		items = append(items, DiscoverItem{
			Source:       "douban",
			Kind:         kind,
			DoubanID:     raw.ID,
			DoubanURL:    "https://movie.douban.com/subject/" + raw.ID + "/",
			Title:        strings.TrimSpace(raw.Title),
			Year:         year,
			DoubanRating: raw.Rating.Value,
			Subtitle:     subtitle,
			EpisodesInfo: strings.TrimSpace(raw.EpisodesInfo),
			PosterURL:    doubanPosterProxyURL(posterRaw),
		})
	}
	doubanCacheMu.Lock()
	doubanCache[cacheKey] = doubanCacheEntry{items: items, total: payload.Total, fetchedAt: time.Now()}
	doubanCacheMu.Unlock()
	return items, payload.Total, nil
}

func (s *Service) searchDoubanSuggest(ctx context.Context, query string) ([]DiscoverItem, error) {
	endpoint := "https://movie.douban.com/j/subject_suggest?q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://movie.douban.com/")
	req.Header.Set("Accept", "application/json")

	resp, err := s.doubanClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("douban suggest HTTP %d", resp.StatusCode)
	}
	var list []struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		SubTitle string `json:"sub_title"`
		Year     string `json:"year"`
		Episode  string `json:"episode"`
		Img      string `json:"img"`
		Type     string `json:"type"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&list); err != nil {
		return nil, err
	}
	out := make([]DiscoverItem, 0, len(list))
	for _, it := range list {
		if strings.TrimSpace(it.ID) == "" || strings.TrimSpace(it.Title) == "" {
			continue
		}
		if it.Type != "" && it.Type != "movie" && it.Type != "tv" {
			continue
		}
		kind := nonEmpty(it.Type, "movie")
		epInfo := ""
		if ep := parseIntSafe(it.Episode); ep > 0 {
			kind = "tv"
			epInfo = fmt.Sprintf("共 %d 集", ep)
		}
		orig := strings.TrimSpace(it.SubTitle)
		if strings.EqualFold(orig, strings.TrimSpace(it.Title)) {
			orig = ""
		}
		out = append(out, DiscoverItem{
			Source:        "douban",
			Kind:          kind,
			DoubanID:      it.ID,
			DoubanURL:     "https://movie.douban.com/subject/" + it.ID + "/",
			Title:         strings.TrimSpace(it.Title),
			OriginalTitle: orig,
			Year:          parseIntSafe(it.Year),
			EpisodesInfo:  epInfo,
			PosterURL:     doubanPosterProxyURL(it.Img),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Year > out[j].Year
	})
	return out, nil
}

func (s *Service) fetchDoubanSubject(ctx context.Context, id string, preferredKind ...string) (*doubanSubject, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("empty douban id")
	}
	s.detailMetaMu.RLock()
	ent, ok := s.doubanSubjectCache[id]
	s.detailMetaMu.RUnlock()
	if ok && ent.subject != nil && time.Since(ent.fetchedAt) < 30*time.Minute {
		cp := *ent.subject
		return &cp, nil
	}

	order := []string{"tv", "movie"}
	if len(preferredKind) > 0 && strings.EqualFold(strings.TrimSpace(preferredKind[0]), "movie") {
		order = []string{"movie", "tv"}
	}
	var lastErr error
	for _, endpointKind := range order {
		u := fmt.Sprintf("https://m.douban.com/rexxar/api/v2/%s/%s", endpointKind, url.PathEscape(id))
		rCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		req, err := http.NewRequestWithContext(rCtx, http.MethodGet, u, nil)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148")
		req.Header.Set("Referer", "https://m.douban.com/movie/subject/"+id+"/")
		req.Header.Set("Accept", "application/json")
		resp, err := s.doubanClient().Do(req)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		cancel()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("douban subject HTTP %d", resp.StatusCode)
			continue
		}
		var raw struct {
			ID            string   `json:"id"`
			Title         string   `json:"title"`
			OriginalTitle string   `json:"original_title"`
			Year          string   `json:"year"`
			Type          string   `json:"type"`
			EpisodesCount int      `json:"episodes_count"`
			Intro         string   `json:"intro"`
			Aka           []string `json:"aka"`
			PubDate       []string `json:"pubdate"`
			Genres        []string `json:"genres"`
			Rating        struct {
				Value float64 `json:"value"`
			} `json:"rating"`
			Pic struct {
				Large  string `json:"large"`
				Normal string `json:"normal"`
			} `json:"pic"`
		}
		if err := json.Unmarshal(body, &raw); err != nil || strings.TrimSpace(raw.Title) == "" {
			lastErr = fmt.Errorf("invalid douban subject payload")
			continue
		}
		poster := raw.Pic.Large
		if poster == "" {
			poster = raw.Pic.Normal
		}
		pub := ""
		if len(raw.PubDate) > 0 {
			pub = raw.PubDate[0]
		}
		kind := raw.Type
		if kind != "tv" && kind != "movie" {
			kind = endpointKind
		}
		sub := &doubanSubject{
			ID:            raw.ID,
			Title:         strings.TrimSpace(raw.Title),
			OriginalTitle: strings.TrimSpace(raw.OriginalTitle),
			Year:          strings.TrimSpace(raw.Year),
			Type:          kind,
			EpisodesCount: raw.EpisodesCount,
			Rating:        raw.Rating.Value,
			Intro:         strings.TrimSpace(raw.Intro),
			PosterRawURL:  poster,
			Aka:           raw.Aka,
			PubDate:       pub,
			Genres:        raw.Genres,
		}
		s.detailMetaMu.Lock()
		if s.doubanSubjectCache == nil || len(s.doubanSubjectCache) >= 512 {
			s.doubanSubjectCache = map[string]doubanSubjectCacheEntry{}
		}
		cp := *sub
		s.doubanSubjectCache[id] = doubanSubjectCacheEntry{subject: &cp, fetchedAt: time.Now()}
		s.detailMetaMu.Unlock()
		return sub, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("douban subject not found")
	}
	return nil, lastErr
}

// FetchDoubanPoster proxies strictly allowlisted *.doubanio.com poster images with Referer header.
func FetchDoubanPoster(ctx context.Context, rawURL string) ([]byte, string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || !reDoubanHost.MatchString(strings.ToLower(u.Hostname())) {
		return nil, "", fmt.Errorf("invalid douban image URL")
	}
	if !strings.HasPrefix(u.Path, "/view/photo/") || strings.Contains(u.Path, "..") {
		return nil, "", fmt.Errorf("invalid douban image path")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Referer", "https://movie.douban.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	resp, err := doubanHTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("douban image HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > 4<<20 {
		return nil, "", fmt.Errorf("douban image too large")
	}
	ct := http.DetectContentType(data)
	if !strings.HasPrefix(ct, "image/") {
		return nil, "", fmt.Errorf("invalid douban image content")
	}
	return data, ct, nil
}

func parseIntSafe(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// Keep unused store import satisfied when compiling
var _ = store.RSSSubscription{}
