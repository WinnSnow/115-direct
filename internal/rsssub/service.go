package rsssub

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
	"github.com/local/115-direct/internal/wecom"
)

type AlertFunc func(ctx context.Context, kind, dedupKey, title, body string)

type Service struct {
	Store   *store.Store
	Pan     pan115.Provider
	Jobs    *organize.Service
	TMDB    TMDBClient
	HTTP       *http.Client
	Alert      AlertFunc
	Watched    func(ctx context.Context, kind string, tmdbID int64) store.WatchedState
	tgCache    *telegraphCache
	shareCache *shareCheckCache

	syncMu          sync.Mutex
	offlineSnapMu   sync.RWMutex
	offlineSnapAt   time.Time
	offlineByHash   map[string]pan115.OfflineTask
	offlineByURL    map[string]pan115.OfflineTask
	detailMetaMu    sync.RWMutex
	detailMetaCache map[string]discoverMetaCacheEntry
	doubanTMDBCache map[string]doubanTMDBMapEntry
}

func NewService(st *store.Store, pan pan115.Provider, jobs *organize.Service, httpClient *http.Client) *Service {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Service{
		Store:      st,
		Pan:        pan,
		Jobs:       jobs,
		HTTP:       httpClient,
		tgCache:    newTelegraphCache(),
		shareCache: newShareCheckCache(),
	}
}

func (s *Service) ExternalConfig(ctx context.Context) ExternalSourcesConfig {
	cfg := DefaultExternalSourcesConfig()
	if s.Store != nil {
		var saved ExternalSourcesConfig
		if err := s.Store.GetSetting(ctx, "rss_external_sources", &saved); err == nil {
			cfg = saved
		}
	}
	if cfg.TGChannels == nil {
		cfg.TGChannels = []string{}
	}
	if cfg.AdBlockWords == nil {
		cfg.AdBlockWords = []string{}
	}
	return cfg
}

func (s *Service) SaveExternalConfig(ctx context.Context, cfg ExternalSourcesConfig) (ExternalSourcesConfig, error) {
	prev := s.ExternalConfig(ctx)
	cfg.PanSouURL = strings.TrimRight(strings.TrimSpace(cfg.PanSouURL), "/")
	cfg.PanSouToken = strings.TrimSpace(cfg.PanSouToken)
	if cfg.PanSouToken == "********" {
		cfg.PanSouToken = prev.PanSouToken
	}
	if cfg.PanSouURL != "" {
		if _, err := validateCustomRSSURL(cfg.PanSouURL); err != nil {
			return cfg, fmt.Errorf("PanSou 地址无效，须为 http:// 或 https:// 开头")
		}
	}
	cfg.CMSMode = cfg.EffectiveCMSMode()
	cfg.CMSURL = strings.TrimRight(strings.TrimSpace(cfg.CMSURL), "/")
	cfg.CMSToken = strings.TrimSpace(cfg.CMSToken)
	if cfg.CMSToken == "********" {
		cfg.CMSToken = prev.CMSToken
	}
	if cfg.CMSURL != "" {
		if _, err := validateCustomRSSURL(cfg.CMSURL); err != nil {
			return cfg, fmt.Errorf("CMS 服务地址无效，须为 http:// 或 https:// 开头")
		}
	}
	cfg.CMSForwardURL = strings.TrimSpace(cfg.CMSForwardURL)
	cfg.CMSWeComCorpID = strings.TrimSpace(cfg.CMSWeComCorpID)
	cfg.CMSWeComToken = strings.TrimSpace(cfg.CMSWeComToken)
	if cfg.CMSWeComToken == "********" {
		cfg.CMSWeComToken = prev.CMSWeComToken
	}
	cfg.CMSWeComAESKey = strings.TrimSpace(cfg.CMSWeComAESKey)
	if cfg.CMSWeComAESKey == "********" {
		cfg.CMSWeComAESKey = prev.CMSWeComAESKey
	}
	if cfg.CMSForwardURL != "" {
		if _, err := validateCustomRSSURL(cfg.CMSForwardURL); err != nil {
			return cfg, fmt.Errorf("CMS 企微转发地址无效，须为 http:// 或 https:// 开头")
		}
	}
	cleanedCh := make([]string, 0, len(cfg.TGChannels))
	seen := map[string]bool{}
	for _, raw := range cfg.TGChannels {
		ch := NormalizeTGChannelName(raw)
		if ch == "" || seen[strings.ToLower(ch)] {
			continue
		}
		seen[strings.ToLower(ch)] = true
		cleanedCh = append(cleanedCh, ch)
	}
	cfg.TGChannels = cleanedCh
	cfg.AdBlockWords = cleanSlice(cfg.AdBlockWords)
	if s.Store != nil {
		if err := s.Store.PutSetting(ctx, "rss_external_sources", cfg); err != nil {
			return cfg, err
		}
		if cfg.EffectiveCMSMode() == "wecom_forward" && cfg.CMSForwardURL != "" {
			s.syncCMSAppToWeComSettings(ctx, cfg)
		}
	}
	return cfg, nil
}

func (s *Service) syncCMSAppToWeComSettings(ctx context.Context, cfg ExternalSourcesConfig) {
	var wc wecom.Config
	_ = s.Store.GetSetting(ctx, "wecom", &wc)
	updated := false
	for i := range wc.ExtraApps {
		if wc.ExtraApps[i].EffectiveMode() == "cms_forward" || strings.EqualFold(wc.ExtraApps[i].ID, "cms_wecom") {
			wc.ExtraApps[i].Mode = "cms_forward"
			wc.ExtraApps[i].Enabled = cfg.CMSEnabled
			wc.ExtraApps[i].DisableMenuSync = true
			wc.ExtraApps[i].CallbackEnabled = false
			wc.ExtraApps[i].MenuEnabled = false
			wc.ExtraApps[i].ForwardURL = cfg.CMSForwardURL
			wc.ExtraApps[i].CorpID = cfg.CMSWeComCorpID
			wc.ExtraApps[i].Token = cfg.CMSWeComToken
			wc.ExtraApps[i].EncodingAESKey = cfg.CMSWeComAESKey
			updated = true
			break
		}
	}
	if !updated {
		wc.ExtraApps = append(wc.ExtraApps, wecom.ExtraApp{
			ID:              "cms_wecom",
			Name:            "Cloud Media Sync",
			Mode:            "cms_forward",
			Enabled:         cfg.CMSEnabled,
			DisableMenuSync: true,
			CallbackEnabled: false,
			MenuEnabled:     false,
			ForwardURL:      cfg.CMSForwardURL,
			CorpID:          cfg.CMSWeComCorpID,
			Token:           cfg.CMSWeComToken,
			EncodingAESKey:  cfg.CMSWeComAESKey,
		})
	}
	_ = s.Store.PutSetting(ctx, "wecom", wc)
}

func (s *Service) CheckPanSou(ctx context.Context, baseURL, token string) PanSouHealth {
	cfg := s.ExternalConfig(ctx)
	if strings.TrimSpace(baseURL) == "" {
		baseURL = cfg.PanSouURL
	}
	if strings.TrimSpace(token) == "" || strings.TrimSpace(token) == "********" {
		token = cfg.PanSouToken
	}
	return CheckPanSouHealth(ctx, s.HTTP, baseURL, token)
}

func (s *Service) CheckCMS(ctx context.Context, probe ExternalSourcesConfig) CMSPushHealth {
	saved := s.ExternalConfig(ctx)
	if strings.TrimSpace(probe.CMSMode) == "" {
		probe.CMSMode = saved.EffectiveCMSMode()
	}
	if strings.TrimSpace(probe.CMSURL) == "" {
		probe.CMSURL = saved.CMSURL
	}
	if strings.TrimSpace(probe.CMSToken) == "" || strings.TrimSpace(probe.CMSToken) == "********" {
		probe.CMSToken = saved.CMSToken
	}
	if strings.TrimSpace(probe.CMSForwardURL) == "" {
		probe.CMSForwardURL = saved.CMSForwardURL
	}
	if strings.TrimSpace(probe.CMSWeComCorpID) == "" {
		probe.CMSWeComCorpID = saved.CMSWeComCorpID
	}
	if strings.TrimSpace(probe.CMSWeComToken) == "" || strings.TrimSpace(probe.CMSWeComToken) == "********" {
		probe.CMSWeComToken = saved.CMSWeComToken
	}
	if strings.TrimSpace(probe.CMSWeComAESKey) == "" || strings.TrimSpace(probe.CMSWeComAESKey) == "********" {
		probe.CMSWeComAESKey = saved.CMSWeComAESKey
	}
	return CheckCMSPushConfig(ctx, s.HTTP, probe)
}

func (s *Service) PushToCMS(ctx context.Context, items []CMSPushItem) (CMSPushSummary, error) {
	cfg := s.ExternalConfig(ctx)
	if !cfg.CMSEnabled {
		return CMSPushSummary{}, fmt.Errorf("请先启用并保存 CMS 一键转存配置")
	}
	if len(items) == 0 {
		return CMSPushSummary{}, fmt.Errorf("请至少选择一条要转存到 CMS 的资源")
	}
	// Pre-flight verify 115 share links so expired/cancelled shares are excluded before forwarding to CMS.
	results := make([]CMSPushItemResult, len(items))
	aliveItems := make([]CMSPushItem, 0, len(items))
	aliveOrigIdx := make([]int, 0, len(items))
	preFailed := 0
	for i, it := range items {
		fullURL, key, code := Normalize115Share(it.URL, "", "")
		if key != "" {
			if err := s.verify115ShareBeforeSubmit(ctx, SearchItem{
				Kind:      "share115",
				InfoHash:  key,
				ShareURL:  fullURL,
				ShareCode: code,
			}); err != nil {
				preFailed++
				results[i] = CMSPushItemResult{
					Title:  it.Title,
					URL:    it.URL,
					OK:     false,
					Status: "failed",
					Error:  err.Error(),
				}
				continue
			}
		}
		aliveItems = append(aliveItems, it)
		aliveOrigIdx = append(aliveOrigIdx, i)
	}
	summary := CMSPushSummary{
		Mode:    cfg.EffectiveCMSMode(),
		Failed:  preFailed,
		Results: results,
	}
	if len(aliveItems) > 0 {
		pushed, err := PushItemsToCMSConfig(ctx, s.HTTP, cfg, aliveItems)
		if err != nil {
			return pushed, err
		}
		summary.Mode = pushed.Mode
		summary.Submitted += pushed.Submitted
		summary.Failed += pushed.Failed
		for j, res := range pushed.Results {
			if j < len(aliveOrigIdx) {
				summary.Results[aliveOrigIdx[j]] = res
			}
		}
	}
	summary.OK = summary.Submitted > 0 && summary.Failed == 0
	if s.Store != nil {
		s.Store.Audit(ctx, "transfer", fmt.Sprintf("推送资源至 Cloud Media Sync(%s)：成功 %d 条，失败/失效排除 %d 条", cfg.EffectiveCMSMode(), summary.Submitted, summary.Failed))
	}
	return summary, nil
}

type SearchRequest struct {
	Query           string   `json:"query"`
	Sources         []string `json:"sources"`
	CustomURL       string   `json:"custom_url"`
	IncludeKeywords []string `json:"include_keywords"`
	ExcludeKeywords []string `json:"exclude_keywords"`
	Groups          []string `json:"groups"`
	MinResolution   int      `json:"min_resolution"`
	ExcludeBatch    bool     `json:"exclude_batch"`
	IncludeRegex    string   `json:"include_regex"`
	ExcludeRegex    string   `json:"exclude_regex"`
	TMDBKind        string   `json:"tmdb_kind"`
	TMDBID          int64    `json:"tmdb_id"`
	SourceSeason    int      `json:"source_season"`
	Season          int      `json:"season"`
	EpisodeOffset   int      `json:"episode_offset"`
	SkipInLibrary      bool     `json:"skip_in_library"`
	AllowUpgrade       bool     `json:"allow_upgrade"`
	SkipWatchedUpgrade *bool    `json:"skip_watched_upgrade,omitempty"`
	AutoMatchTMDB      bool     `json:"auto_match_tmdb,omitempty"`
	SubscriptionID  string   `json:"subscription_id,omitempty"`
}

type GroupCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type SourceStatus struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	OK         bool   `json:"ok"`
	Count      int    `json:"count"`
	ElapsedMs  int64  `json:"elapsed_ms"`
	Error      string `json:"error,omitempty"`
}

type SearchStats struct {
	Total      int `json:"total"`
	Matched    int `json:"matched"`
	Filtered   int `json:"filtered"`
	Actionable int `json:"actionable"`
	InLibrary  int `json:"in_library"`
	Upgrade    int `json:"upgrade"`
	Seen       int `json:"seen"`
}

type SearchResult struct {
	Items          []SearchItem       `json:"items"`
	Groups         []GroupCount       `json:"groups"`
	Stats          SearchStats        `json:"stats"`
	SourceResults  []SourceStatus     `json:"source_results"`
	LibrarySummary *LibrarySummary    `json:"library_summary,omitempty"`
	MatchedTMDB    *tmdb.Candidate    `json:"matched_tmdb,omitempty"`
	AutoAlign      []AutoAlignMapping `json:"auto_align,omitempty"`
	TMDBSeasons    []int              `json:"tmdb_seasons,omitempty"`
}

type CreateSubscriptionRequest struct {
	Name            string   `json:"name"`
	Query           string   `json:"query"`
	Sources         []string `json:"sources"`
	CustomURL       string   `json:"custom_url"`
	IncludeKeywords []string `json:"include_keywords"`
	ExcludeKeywords []string `json:"exclude_keywords"`
	Groups          []string `json:"groups"`
	MinResolution   int      `json:"min_resolution"`
	ExcludeBatch    *bool    `json:"exclude_batch"`
	IncludeRegex    string   `json:"include_regex"`
	ExcludeRegex    string   `json:"exclude_regex"`
	TMDBKind        string   `json:"tmdb_kind"`
	TMDBID          int64    `json:"tmdb_id"`
	TMDBTitle       string   `json:"tmdb_title"`
	SourceSeason    int      `json:"source_season"`
	Season          int      `json:"season"`
	EpisodeOffset   int      `json:"episode_offset"`
	SkipInLibrary      *bool    `json:"skip_in_library"`
	AllowUpgrade       bool     `json:"allow_upgrade"`
	SkipWatchedUpgrade *bool    `json:"skip_watched_upgrade"`
	AutoOrganize       *bool    `json:"auto_organize"`
	TargetCID       string   `json:"target_cid"`
	DeliveryTarget  string   `json:"delivery_target"` // "115" (default) | "cms"
	IntervalMinutes int      `json:"interval_minutes"`
	Enabled         *bool    `json:"enabled"`
	// SeedMode controls initial historical items when creating a subscription:
	//   skip_existing   (default) - mark current matching items as skipped so only future drops trigger offline
	//   download_latest           - offline the latest N (LatestCount, default 1) actionable items, skip older ones
	//   selected                  - offline SelectedHashes, skip all other current items
	//   download_all              - offline all current actionable items (capped at 15)
	SeedMode       string   `json:"seed_mode"`
	LatestCount    int      `json:"latest_count"`
	SelectedHashes []string `json:"selected_hashes"`
	// AsyncSeed saves the subscription immediately and runs the initial search/backfill
	// in the background so TMDB/Douban 1-click subscribe never blocks the UI.
	AsyncSeed bool `json:"async_seed,omitempty"`
}

type CheckSummary struct {
	Subscription *store.RSSSubscription `json:"subscription"`
	Fetched      int                    `json:"fetched"`
	Matched      int                    `json:"matched"`
	Submitted    int                    `json:"submitted"`
	SkippedLib   int                    `json:"skipped_library"`
	SkippedSeen  int                    `json:"skipped_seen"`
	Failed       int                    `json:"failed"`
	Items        []store.RSSItem        `json:"items,omitempty"`
	Error        string                 `json:"error,omitempty"`
}

type BatchCheckSummary struct {
	Checked   int `json:"checked"`
	Updated   int `json:"updated"`
	Submitted int `json:"submitted"`
	Skipped   int `json:"skipped"`
	Failed    int `json:"failed"`
}

type OfflineSyncSummary struct {
	Checked    int `json:"checked"`
	QueuedJobs int `json:"queued_jobs"`
	Organized  int `json:"organized"`
	Completed  int `json:"completed"`
	Failed     int `json:"failed"`
}

type DirectOfflineItem struct {
	Kind         string     `json:"kind"` // magnet | share115
	InfoHash     string     `json:"info_hash"`
	Title        string     `json:"title"`
	Magnet       string     `json:"magnet"`
	ShareURL     string     `json:"share_url"`
	ShareCode    string     `json:"share_code"`
	Source       string     `json:"source"`
	Season       int        `json:"season"`
	Episode      int        `json:"episode"`
	EpisodeEnd   int        `json:"episode_end"`
	QualityLabel string     `json:"quality_label"`
	PubDate      *time.Time `json:"pub_date,omitempty"`
}

type DirectOfflineRequest struct {
	Items        []DirectOfflineItem `json:"items"`
	TMDBKind     string              `json:"tmdb_kind"`
	TMDBID       int64               `json:"tmdb_id"`
	Season       int                 `json:"season"`
	AutoOrganize *bool               `json:"auto_organize"`
	TargetCID    string              `json:"target_cid"`
}

func randomHexID(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Service) Search(ctx context.Context, req SearchRequest) (*SearchResult, error) {
	query := strings.TrimSpace(req.Query)
	customURL := strings.TrimSpace(req.CustomURL)
	if customURL != "" {
		validated, err := validateCustomRSSURL(customURL)
		if err != nil {
			return nil, err
		}
		customURL = validated
	}
	sources := make([]string, 0, len(req.Sources))
	seenSrc := map[string]bool{}
	for _, id := range req.Sources {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" || seenSrc[id] {
			continue
		}
		seenSrc[id] = true
		sources = append(sources, id)
	}
	if len(sources) == 0 && customURL == "" {
		sources = DefaultSourceIDs()
	}

	skipWatched := true
	if req.SkipWatchedUpgrade != nil {
		skipWatched = *req.SkipWatchedUpgrade
	}
	spec := FilterSpec{
		IncludeKeywords:    req.IncludeKeywords,
		ExcludeKeywords:    req.ExcludeKeywords,
		Groups:             req.Groups,
		MinResolution:      req.MinResolution,
		ExcludeBatch:       req.ExcludeBatch,
		IncludeRegex:       req.IncludeRegex,
		ExcludeRegex:       req.ExcludeRegex,
		TMDBKind:           strings.TrimSpace(req.TMDBKind),
		TMDBID:             req.TMDBID,
		SourceSeason:       req.SourceSeason,
		Season:             req.Season,
		EpisodeOffset:      req.EpisodeOffset,
		SkipInLibrary:      req.SkipInLibrary,
		AllowUpgrade:       req.AllowUpgrade,
		SkipWatchedUpgrade: skipWatched,
	}
	cf, err := compileFilter(spec)
	if err != nil {
		return nil, err
	}

	extCfg := s.ExternalConfig(ctx)

	type fetchJob struct {
		kind       string // rss | pansou | tg
		id         string
		label      string
		urls       []string
		tgChannel  string
		localQuery bool
	}
	jobs := make([]fetchJob, 0, len(sources)+4)
	for _, id := range sources {
		if id == "pansou" {
			if extCfg.PanSouEnabled && extCfg.PanSouURL != "" {
				jobs = append(jobs, fetchJob{kind: "pansou", id: "pansou", label: "PanSou 盘搜"})
			}
			continue
		}
		if id == "tg" {
			for _, ch := range extCfg.TGChannels {
				ch = NormalizeTGChannelName(ch)
				if ch != "" {
					jobs = append(jobs, fetchJob{kind: "tg", id: "tg:" + ch, label: "TG·" + ch, tgChannel: ch})
				}
			}
			continue
		}
		if strings.HasPrefix(id, "tg:") {
			if ch := NormalizeTGChannelName(strings.TrimPrefix(id, "tg:")); ch != "" {
				jobs = append(jobs, fetchJob{kind: "tg", id: "tg:" + ch, label: "TG·" + ch, tgChannel: ch})
			}
			continue
		}
		urls, localQ := buildSourceURLs(id, query)
		if len(urls) == 0 {
			continue
		}
		jobs = append(jobs, fetchJob{kind: "rss", id: id, label: sourceName(id), urls: urls, localQuery: localQ})
	}
	if customURL != "" {
		jobs = append(jobs, fetchJob{kind: "rss", id: "custom", label: "自定义 RSS", urls: []string{customURL}, localQuery: query != ""})
	}
	if len(jobs) == 0 {
		return nil, fmt.Errorf("请至少选择一个检索源（或配置 PanSou / TG 频道 / 自定义 RSS）")
	}

	type fetchOut struct {
		status SourceStatus
		items  []RawFeedItem
	}
	results := make([]fetchOut, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func(idx int, fj fetchJob) {
			defer wg.Done()
			started := time.Now()
			if fj.kind == "pansou" {
				reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
				parsed, err := fetchPanSou(reqCtx, s.HTTP, extCfg, query)
				cancel()
				elapsed := time.Since(started).Milliseconds()
				if err != nil {
					results[idx] = fetchOut{status: SourceStatus{ID: fj.id, Name: fj.label, OK: false, ElapsedMs: elapsed, Error: err.Error()}}
					return
				}
				results[idx] = fetchOut{status: SourceStatus{ID: fj.id, Name: fj.label, OK: true, Count: len(parsed), ElapsedMs: elapsed}, items: parsed}
				return
			}
			if fj.kind == "tg" {
				reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				parsed, err := fetchTGChannel(reqCtx, s.HTTP, s.tgCache, fj.tgChannel, query, extCfg.AdBlockWords)
				cancel()
				elapsed := time.Since(started).Milliseconds()
				if err != nil {
					results[idx] = fetchOut{status: SourceStatus{ID: fj.id, Name: fj.label, OK: false, ElapsedMs: elapsed, Error: err.Error()}}
					return
				}
				results[idx] = fetchOut{status: SourceStatus{ID: fj.id, Name: fj.label, OK: true, Count: len(parsed), ElapsedMs: elapsed}, items: parsed}
				return
			}

			var body []byte
			var lastErr error
			for _, u := range fj.urls {
				reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
				data, err := fetchFeedURL(reqCtx, s.HTTP, u)
				cancel()
				if err == nil {
					body = data
					lastErr = nil
					break
				}
				lastErr = err
			}
			elapsed := time.Since(started).Milliseconds()
			if lastErr != nil {
				results[idx] = fetchOut{
					status: SourceStatus{ID: fj.id, Name: fj.label, OK: false, ElapsedMs: elapsed, Error: lastErr.Error()},
				}
				return
			}
			parsed, err := parseFeedXML(fj.id, fj.label, body)
			if err != nil {
				results[idx] = fetchOut{
					status: SourceStatus{ID: fj.id, Name: fj.label, OK: false, ElapsedMs: elapsed, Error: err.Error()},
				}
				return
			}
			if fj.localQuery && query != "" {
				qLower := strings.ToLower(query)
				filtered := parsed[:0]
				for _, it := range parsed {
					if strings.Contains(strings.ToLower(it.Title), qLower) {
						filtered = append(filtered, it)
					}
				}
				parsed = filtered
			}
			if len(extCfg.AdBlockWords) > 0 {
				clean := parsed[:0]
				for _, it := range parsed {
					if !IsAdSpam(it.Title, extCfg.AdBlockWords) {
						clean = append(clean, it)
					}
				}
				parsed = clean
			}
			results[idx] = fetchOut{
				status: SourceStatus{ID: fj.id, Name: fj.label, OK: true, Count: len(parsed), ElapsedMs: elapsed},
				items:  parsed,
			}
		}(i, j)
	}
	// Optionally fetch TMDB search candidates concurrently while fetching RSS feeds so
	// we can auto-match movie vs TV using both exact title and RSS episodic signals.
	var tmdbCands []tmdb.Candidate
	var tmdbWG sync.WaitGroup
	if req.AutoMatchTMDB && spec.TMDBID == 0 && query != "" && s.TMDB != nil {
		tmdbWG.Add(1)
		go func() {
			defer tmdbWG.Done()
			tCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			if cands, err := s.TMDB.Search(tCtx, query); err == nil {
				tmdbCands = cands
			}
		}()
	}

	wg.Wait()
	tmdbWG.Wait()

	// Deduplicate across sources by canonical key (40-hex infoHash for magnets, "115:<id>" for 115 shares).
	byHash := map[string]*SearchItem{}
	order := []string{}
	sourceStatuses := make([]SourceStatus, 0, len(results))
	for _, r := range results {
		sourceStatuses = append(sourceStatuses, r.status)
		for _, raw := range r.items {
			kind := raw.Kind
			if kind == "" {
				kind = "magnet"
			}
			existing, ok := byHash[raw.InfoHash]
			if !ok {
				it := &SearchItem{
					Kind:         kind,
					InfoHash:     raw.InfoHash,
					Title:        raw.Title,
					Magnet:       raw.Magnet,
					ShareURL:     raw.ShareURL,
					ShareCode:    raw.ShareCode,
					Link:         raw.Link,
					Sources:      []string{raw.SourceID},
					SourceNames:  []string{raw.SourceName},
					PubDate:      raw.PubDate,
					SizeBytes:    raw.SizeBytes,
					TMDBHintKind: raw.TMDBHintKind,
					TMDBHintID:   raw.TMDBHintID,
					Parsed:       ParseRelease(raw.Title, req.Season, req.EpisodeOffset),
				}
				byHash[raw.InfoHash] = it
				order = append(order, raw.InfoHash)
				continue
			}
			if !containsStr(existing.Sources, raw.SourceID) {
				existing.Sources = append(existing.Sources, raw.SourceID)
				existing.SourceNames = append(existing.SourceNames, raw.SourceName)
			}
			if existing.PubDate == nil && raw.PubDate != nil {
				existing.PubDate = raw.PubDate
			}
			if existing.SizeBytes == 0 && raw.SizeBytes > 0 {
				existing.SizeBytes = raw.SizeBytes
			}
			if existing.ShareCode == "" && raw.ShareCode != "" {
				existing.ShareCode = raw.ShareCode
				existing.ShareURL = raw.ShareURL
			}
			if existing.TMDBHintID == 0 && raw.TMDBHintID > 0 {
				existing.TMDBHintKind = raw.TMDBHintKind
				existing.TMDBHintID = raw.TMDBHintID
			}
			// Prefer a richer magnet (with trackers) if available.
			if strings.Contains(raw.Magnet, "&tr=") && !strings.Contains(existing.Magnet, "&tr=") {
				existing.Magnet = raw.Magnet
			}
		}
	}

	var matchedTMDB *tmdb.Candidate
	if len(tmdbCands) > 0 && spec.TMDBID == 0 {
		episodicCount := 0
		for _, h := range order {
			if byHash[h].Parsed.HasEpisode {
				episodicCount++
			}
		}
		inferredKind := ""
		if len(order) > 0 {
			if episodicCount*100 >= len(order)*35 {
				inferredKind = "tv"
			} else if episodicCount*100 <= len(order)*15 {
				inferredKind = "movie"
			}
		}
		if picked := pickBestTMDBCandidate(tmdbCands, query, spec.TMDBKind, inferredKind); picked != nil {
			matchedTMDB = picked
			spec.TMDBKind = picked.Kind
			spec.TMDBID = picked.ID
			cf.spec.TMDBKind = picked.Kind
			cf.spec.TMDBID = picked.ID
		}
	}

	var libIdx *LibraryIndex
	if spec.TMDBID > 0 && (spec.TMDBKind == "tv" || spec.TMDBKind == "movie") {
		if idx, libErr := BuildLibraryIndex(ctx, s.Store, spec.TMDBKind, spec.TMDBID); libErr == nil {
			libIdx = idx
		}
	}
	if libIdx != nil && spec.AllowUpgrade && spec.SkipWatchedUpgrade && s.Watched != nil {
		ws := s.Watched(ctx, spec.TMDBKind, spec.TMDBID)
		libIdx.Watched = &ws
	}
	// Populate TMDB per-season episode totals only when library already has episodes AND
	// search results include a whole-season pack (cached in TMDB client, 0 extra HTTP for normal searches).
	if libIdx != nil && libIdx.Kind == "tv" && len(libIdx.Episodes) > 0 && s.TMDB != nil {
		hasSeasonPack := false
		for _, h := range order {
			if byHash[h].Parsed.IsSeasonPack {
				hasSeasonPack = true
				break
			}
		}
		if hasSeasonPack {
			tCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			if det, dErr := s.TMDB.Details(tCtx, "tv", spec.TMDBID); dErr == nil && det != nil && len(det.Seasons) > 0 {
				libIdx.SeasonTotals = make(map[int]int, len(det.Seasons))
				for _, sd := range det.Seasons {
					if sd.Number > 0 && sd.EpisodeCount > 0 {
						libIdx.SeasonTotals[sd.Number] = sd.EpisodeCount
					}
				}
			}
			cancel()
		}
	}
	// Automatic TMDB air-date season/episode alignment when manual Season/Offset are unset (0).
	var autoAlign []AutoAlignMapping
	var tmdbSeasons []int
	if spec.TMDBKind == "tv" && spec.TMDBID > 0 && spec.Season == 0 && spec.EpisodeOffset == 0 && s.TMDB != nil {
		ptrList := make([]*SearchItem, 0, len(order))
		for _, h := range order {
			ptrList = append(ptrList, byHash[h])
		}
		autoAlign, tmdbSeasons = autoAlignItemsWithTMDB(ctx, s.TMDB, spec.TMDBID, ptrList)
	}
	var seenHashes map[string]string
	var seenEpisodes map[int]map[int]string
	var failedEpisodes map[int]map[int]bool
	if s.Store != nil {
		if m, seenErr := s.Store.RSSSeenHashes(ctx, req.SubscriptionID); seenErr == nil {
			seenHashes = m
		}
		if strings.TrimSpace(req.SubscriptionID) != "" {
			if em, epErr := s.Store.RSSSeenEpisodes(ctx, req.SubscriptionID); epErr == nil {
				seenEpisodes = em
			}
			if fm, fErr := s.Store.RSSFailedEpisodes(ctx, req.SubscriptionID); fErr == nil {
				failedEpisodes = fm
			}
		}
	}
	if seenHashes == nil {
		seenHashes = map[string]string{}
	}

	items := make([]SearchItem, 0, len(order))
	groupFreq := map[string]int{}
	stats := SearchStats{}
	for _, h := range order {
		it := byHash[h]
		cf.evaluate(it, libIdx, seenHashes, seenEpisodes, failedEpisodes, s.shareCache)
		if it.Parsed.Group != "" {
			groupFreq[it.Parsed.Group]++
		}
		stats.Total++
		if it.Matched {
			stats.Matched++
		} else {
			stats.Filtered++
		}
		if it.Actionable {
			stats.Actionable++
		}
		switch it.LibraryStatus {
		case "in_library":
			stats.InLibrary++
		case "upgrade":
			stats.Upgrade++
		case "seen_hash":
			stats.Seen++
		}
		items = append(items, *it)
	}

	// Sort newest first; items without pubDate stay in feed order after dated ones (or by episode desc).
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.PubDate != nil && b.PubDate != nil {
			if !a.PubDate.Equal(*b.PubDate) {
				return a.PubDate.After(*b.PubDate)
			}
		} else if a.PubDate != nil {
			return true
		} else if b.PubDate != nil {
			return false
		}
		if a.Parsed.HasEpisode && b.Parsed.HasEpisode {
			if a.Parsed.Season != b.Parsed.Season {
				return a.Parsed.Season > b.Parsed.Season
			}
			if a.Parsed.Episode != b.Parsed.Episode {
				return a.Parsed.Episode > b.Parsed.Episode
			}
		}
		return false
	})

	groups := make([]GroupCount, 0, len(groupFreq))
	for name, cnt := range groupFreq {
		groups = append(groups, GroupCount{Name: name, Count: cnt})
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Count != groups[j].Count {
			return groups[i].Count > groups[j].Count
		}
		return groups[i].Name < groups[j].Name
	})
	if len(groups) > 20 {
		groups = groups[:20]
	}

	out := &SearchResult{
		Items:         items,
		Groups:        groups,
		Stats:         stats,
		SourceResults: sourceStatuses,
		MatchedTMDB:   matchedTMDB,
		AutoAlign:     autoAlign,
		TMDBSeasons:   tmdbSeasons,
	}
	if libIdx != nil {
		out.LibrarySummary = libIdx.Summary()
	}
	return out, nil
}

func (s *Service) CreateSubscription(ctx context.Context, req CreateSubscriptionRequest) (*store.RSSSubscription, *CheckSummary, error) {
	query := strings.TrimSpace(req.Query)
	customURL := strings.TrimSpace(req.CustomURL)
	if customURL != "" {
		v, err := validateCustomRSSURL(customURL)
		if err != nil {
			return nil, nil, err
		}
		customURL = v
	}
	sources := cleanSlice(req.Sources)
	if len(sources) == 0 && customURL == "" {
		sources = DefaultSourceIDs()
	}
	if query == "" && customURL == "" {
		return nil, nil, fmt.Errorf("请输入追更关键字或自定义 RSS 链接")
	}
	if req.TMDBKind != "" && req.TMDBKind != "tv" && req.TMDBKind != "movie" {
		return nil, nil, fmt.Errorf("媒体类型仅支持 tv 或 movie")
	}
	interval := req.IntervalMinutes
	if interval < 10 {
		interval = 60
	}
	if interval > 10080 {
		interval = 10080
	}
	excludeBatch := true
	if req.ExcludeBatch != nil {
		excludeBatch = *req.ExcludeBatch
	}
	skipInLib := true
	if req.SkipInLibrary != nil {
		skipInLib = *req.SkipInLibrary
	}
	skipWatchedUpgrade := true
	if req.SkipWatchedUpgrade != nil {
		skipWatchedUpgrade = *req.SkipWatchedUpgrade
	}
	autoOrg := true
	if req.AutoOrganize != nil {
		autoOrg = *req.AutoOrganize
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	// Validate regexes upfront before saving.
	if _, err := compileFilter(FilterSpec{
		IncludeKeywords: req.IncludeKeywords,
		ExcludeKeywords: req.ExcludeKeywords,
		IncludeRegex:    req.IncludeRegex,
		ExcludeRegex:    req.ExcludeRegex,
	}); err != nil {
		return nil, nil, err
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = strings.TrimSpace(req.TMDBTitle)
	}
	if name == "" {
		name = query
	}
	if name == "" {
		name = "自定义 RSS 追更"
	}

	deliveryTarget := strings.ToLower(strings.TrimSpace(req.DeliveryTarget))
	if deliveryTarget == "" {
		deliveryTarget = "115"
	}
	if deliveryTarget != "115" && deliveryTarget != "cms" {
		return nil, nil, fmt.Errorf("入库目标仅支持 115 或 cms")
	}

	sub := &store.RSSSubscription{
		ID:              "rss-" + randomHexID(6),
		Name:            name,
		Query:           query,
		Sources:         sources,
		CustomURL:       customURL,
		IncludeKeywords: cleanSlice(req.IncludeKeywords),
		ExcludeKeywords: cleanSlice(req.ExcludeKeywords),
		Groups:          cleanSlice(req.Groups),
		MinResolution:   req.MinResolution,
		ExcludeBatch:    excludeBatch,
		IncludeRegex:    strings.TrimSpace(req.IncludeRegex),
		ExcludeRegex:    strings.TrimSpace(req.ExcludeRegex),
		TMDBKind:        strings.TrimSpace(req.TMDBKind),
		TMDBID:          req.TMDBID,
		TMDBTitle:       strings.TrimSpace(req.TMDBTitle),
		SourceSeason:    req.SourceSeason,
		Season:          req.Season,
		EpisodeOffset:   req.EpisodeOffset,
		SkipInLibrary:      skipInLib,
		AllowUpgrade:       req.AllowUpgrade,
		SkipWatchedUpgrade: skipWatchedUpgrade,
		AutoOrganize:       autoOrg,
		TargetCID:       strings.TrimSpace(req.TargetCID),
		DeliveryTarget:  deliveryTarget,
		IntervalMinutes: interval,
		Enabled:         enabled,
		LastStatus:      "idle",
	}

	if err := s.Store.PutRSSSubscription(ctx, sub); err != nil {
		return nil, nil, err
	}
	s.Store.Audit(ctx, "subscription", fmt.Sprintf("新增 RSS 磁力追更订阅：%s (%s)", sub.Name, sub.ID))

	seedMode := strings.TrimSpace(req.SeedMode)
	if seedMode == "" {
		seedMode = "skip_existing"
	}
	if req.AsyncSeed {
		sub.LastStatus = "checking"
		sub.LastMessage = "订阅已创建，正在后台首轮搜源并匹配入库…"
		_ = s.Store.PutRSSSubscription(ctx, sub)
		subCopy := *sub
		latest := req.LatestCount
		selected := append([]string(nil), req.SelectedHashes...)
		go func() {
			bgCtx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()
			_, _ = s.seedInitialSubscription(bgCtx, &subCopy, seedMode, latest, selected)
		}()
		return sub, &CheckSummary{Subscription: sub}, nil
	}
	summary, _ := s.seedInitialSubscription(ctx, sub, seedMode, req.LatestCount, req.SelectedHashes)
	return sub, summary, nil
}

func candidateTierRank(it SearchItem) int {
	if it.Kind == "share115" {
		return 3
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(it.Magnet)), "ed2k://") {
		return 2
	}
	return 1
}

func (s *Service) seedInitialSubscription(ctx context.Context, sub *store.RSSSubscription, seedMode string, latestCount int, selectedHashes []string) (*CheckSummary, error) {
	searchRes, err := s.Search(ctx, searchReqFromSub(sub))
	now := time.Now().UTC()
	sub.LastCheckedAt = &now
	if err != nil {
		sub.LastStatus = "error"
		sub.LastMessage = "初始抓取失败：" + err.Error()
		_ = s.Store.PutRSSSubscription(ctx, sub)
		return &CheckSummary{Subscription: sub, Error: err.Error()}, err
	}

	selectedSet := map[string]bool{}
	for _, h := range selectedHashes {
		hTrim := strings.ToLower(strings.TrimSpace(h))
		if strings.HasPrefix(hTrim, "115:") || strings.HasPrefix(hTrim, "ed2k:") {
			selectedSet[hTrim] = true
		} else if ch := CanonicalInfoHash(hTrim); ch != "" {
			selectedSet[ch] = true
		}
	}
	if latestCount <= 0 {
		latestCount = 1
	}
	if latestCount > 15 {
		latestCount = 15
	}

	sum := &CheckSummary{
		Subscription: sub,
		Fetched:      searchRes.Stats.Total,
		Matched:      searchRes.Stats.Matched,
	}

	// Prefer 115 instant shares -> ed2k instant offline -> magnet offline when choosing per episode.
	orderedItems := make([]SearchItem, len(searchRes.Items))
	copy(orderedItems, searchRes.Items)
	sort.SliceStable(orderedItems, func(i, j int) bool {
		return candidateTierRank(orderedItems[i]) > candidateTierRank(orderedItems[j])
	})

	claimedEp := map[string]bool{}
	claimedSeasons := map[int]bool{}
	isItemAlreadyClaimed := func(it SearchItem) bool {
		if it.Parsed.IsSeasonPack && it.Parsed.RawSeason > 0 {
			sStart := it.Parsed.RawSeason
			sEnd := it.Parsed.SeasonEnd
			if sEnd < sStart {
				sEnd = sStart
			}
			for s := sStart; s <= sEnd; s++ {
				if !claimedSeasons[s] {
					return false
				}
			}
			return true
		}
		if !it.Parsed.HasEpisode || it.Parsed.Season <= 0 || it.Parsed.Episode <= 0 {
			return false
		}
		if claimedSeasons[it.Parsed.Season] {
			return true
		}
		end := it.Parsed.EpisodeEnd
		if end < it.Parsed.Episode {
			end = it.Parsed.Episode
		}
		for ep := it.Parsed.Episode; ep <= end; ep++ {
			if !claimedEp[fmt.Sprintf("S%02dE%02d", it.Parsed.Season, ep)] {
				return false
			}
		}
		return true
	}
	markItemClaimed := func(it SearchItem, rec *store.RSSItem) {
		if rec != nil && rec.Season > 0 && rec.Episode > 0 {
			end := rec.EpisodeEnd
			if end < rec.Episode || end-rec.Episode > 200 {
				end = rec.Episode
			}
			for ep := rec.Episode; ep <= end; ep++ {
				claimedEp[fmt.Sprintf("S%02dE%02d", rec.Season, ep)] = true
			}
			return
		}
		if it.Parsed.IsSeasonPack && it.Parsed.RawSeason > 0 {
			sStart := it.Parsed.RawSeason
			sEnd := it.Parsed.SeasonEnd
			if sEnd < sStart {
				sEnd = sStart
			}
			for s := sStart; s <= sEnd; s++ {
				claimedSeasons[s] = true
			}
			return
		}
		if !it.Parsed.HasEpisode || it.Parsed.Season <= 0 || it.Parsed.Episode <= 0 {
			return
		}
		end := it.Parsed.EpisodeEnd
		if end < it.Parsed.Episode {
			end = it.Parsed.Episode
		}
		for ep := it.Parsed.Episode; ep <= end; ep++ {
			claimedEp[fmt.Sprintf("S%02dE%02d", it.Parsed.Season, ep)] = true
		}
	}

	// Smart 1-click gap-filling for seedMode == "download_all" with real-time fallback:
	// Try the best batch pack covering missing early episodes (e.g. "1-18"); if it is expired/cancelled,
	// immediately record it as failed and fall back to the next pack (e.g. "1-14") or singles/magnets!
	triedGapHashes := map[string]bool{}
	if seedMode == "download_all" && sub.ExcludeBatch {
		libCovered := map[string]bool{}
		if sub.SkipInLibrary && searchRes.LibrarySummary != nil {
			for _, sd := range searchRes.LibrarySummary.Seasons {
				for _, ep := range sd.Episodes {
					libCovered[fmt.Sprintf("S%02dE%02d", sd.Season, ep)] = true
				}
			}
		}
		minSingleBySeason := map[int]int{}
		singleCovered := map[string]bool{}
		for _, it := range orderedItems {
			if !it.Matched || !it.Actionable || !it.Parsed.HasEpisode || it.Parsed.Season <= 0 || it.Parsed.Episode <= 0 {
				continue
			}
			s := it.Parsed.Season
			if prev, ok := minSingleBySeason[s]; !ok || it.Parsed.Episode < prev {
				minSingleBySeason[s] = it.Parsed.Episode
			}
			end := it.Parsed.EpisodeEnd
			if end < it.Parsed.Episode {
				end = it.Parsed.Episode
			}
			for ep := it.Parsed.Episode; ep <= end; ep++ {
				singleCovered[fmt.Sprintf("S%02dE%02d", s, ep)] = true
			}
		}
		for season, minEp := range minSingleBySeason {
			if minEp <= 1 {
				continue
			}
			gapEps := map[int]bool{}
			for ep := 1; ep < minEp; ep++ {
				k := fmt.Sprintf("S%02dE%02d", season, ep)
				if !libCovered[k] && !singleCovered[k] {
					gapEps[ep] = true
				}
			}
			for len(gapEps) > 0 && sum.Submitted < 50 {
				bestIdx := -1
				bestGain := 0
				for idx, cand := range orderedItems {
					if triedGapHashes[cand.InfoHash] || cand.LibraryStatus == "seen_hash" {
						continue
					}
					if !cand.Parsed.IsBatch || !cand.Parsed.HasEpisode || cand.Parsed.Season != season || cand.Parsed.Episode <= 0 {
						continue
					}
					if nonVideoRE.MatchString(cand.Title) {
						continue
					}
					if sub.SourceSeason > 0 && cand.Parsed.RawSeason > 0 && cand.Parsed.RawSeason != sub.SourceSeason {
						continue
					}
					end := cand.Parsed.EpisodeEnd
					if end < cand.Parsed.Episode {
						end = cand.Parsed.Episode
					}
					gain := 0
					for ep := cand.Parsed.Episode; ep <= end; ep++ {
						if gapEps[ep] {
							gain++
						}
					}
					if gain == 0 {
						continue
					}
					if bestIdx < 0 {
						bestIdx = idx
						bestGain = gain
						continue
					}
					prev := orderedItems[bestIdx]
					better := false
					if gain != bestGain {
						better = gain > bestGain
					} else if candidateTierRank(cand) != candidateTierRank(prev) {
						better = candidateTierRank(cand) > candidateTierRank(prev)
					} else if cand.Parsed.Quality.Resolution != prev.Parsed.Quality.Resolution {
						better = cand.Parsed.Quality.Resolution > prev.Parsed.Quality.Resolution
					}
					if better {
						bestIdx = idx
						bestGain = gain
					}
				}
				if bestIdx < 0 {
					break
				}
				chosen := orderedItems[bestIdx]
				triedGapHashes[chosen.InfoHash] = true
				rec, subErr := s.submitSearchItemOffline(ctx, sub.ID, chosen, sub.TargetCID, sub.TMDBKind, sub.TMDBID, sub.AutoOrganize, sub.DeliveryTarget)
				if subErr != nil {
					// Dead/expired gap pack: do NOT claim its episodes, fall back to next pack or singles!
					sum.Failed++
					continue
				}
				sum.Submitted++
				sum.Items = append(sum.Items, *rec)
				end := chosen.Parsed.EpisodeEnd
				if end < chosen.Parsed.Episode {
					end = chosen.Parsed.Episode
				}
				packMeetsRes := sub.MinResolution == 0 || chosen.Parsed.Quality.Resolution >= sub.MinResolution
				for ep := chosen.Parsed.Episode; ep <= end; ep++ {
					wasGap := gapEps[ep]
					delete(gapEps, ep)
					if wasGap || packMeetsRes {
						claimedEp[fmt.Sprintf("S%02dE%02d", season, ep)] = true
					}
				}
			}
		}
	}

	toSkip := []SearchItem{}
	for _, it := range orderedItems {
		if triedGapHashes[it.InfoHash] || !it.Matched {
			continue
		}
		switch seedMode {
		case "skip_existing":
			toSkip = append(toSkip, it)
		case "selected":
			if selectedSet[it.InfoHash] {
				rec, subErr := s.submitSearchItemOffline(ctx, sub.ID, it, sub.TargetCID, sub.TMDBKind, sub.TMDBID, sub.AutoOrganize, sub.DeliveryTarget)
				if errors.Is(subErr, errShareAlreadyCovered) {
					sum.SkippedSeen++
				} else if subErr != nil {
					sum.Failed++
				} else {
					markItemClaimed(it, rec)
					sum.Submitted++
					sum.Items = append(sum.Items, *rec)
				}
			} else {
				toSkip = append(toSkip, it)
			}
		case "download_latest":
			if it.Actionable && !it.Parsed.IsSeasonPack && sum.Submitted < latestCount && !isItemAlreadyClaimed(it) {
				rec, subErr := s.submitSearchItemOffline(ctx, sub.ID, it, sub.TargetCID, sub.TMDBKind, sub.TMDBID, sub.AutoOrganize, sub.DeliveryTarget)
				if errors.Is(subErr, errShareAlreadyCovered) {
					sum.SkippedSeen++
				} else if subErr != nil {
					// Primary candidate failed (e.g. expired 115 share): keep episode unclaimed so fallback magnet/share runs!
					sum.Failed++
				} else {
					markItemClaimed(it, rec)
					sum.Submitted++
					sum.Items = append(sum.Items, *rec)
				}
			} else if !isItemAlreadyClaimed(it) {
				// Only mark older un-targeted episodes as skipped; never poison fallback alternates for episodes we grabbed.
				toSkip = append(toSkip, it)
			} else {
				sum.SkippedSeen++
			}
		case "download_all":
			if !it.Actionable {
				continue
			}
			if isItemAlreadyClaimed(it) {
				// Do NOT write skipped rows for alternate candidates: RSSSeenEpisodes already deduplicates
				// succeeded episodes, while keeping alternates clean if a primary link fails asynchronously!
				sum.SkippedSeen++
				continue
			}
			if sum.Submitted >= 50 {
				continue
			}
			rec, subErr := s.submitSearchItemOffline(ctx, sub.ID, it, sub.TargetCID, sub.TMDBKind, sub.TMDBID, sub.AutoOrganize, sub.DeliveryTarget)
			if errors.Is(subErr, errShareAlreadyCovered) {
				sum.SkippedSeen++
				continue
			}
			if subErr != nil {
				// Dead 115 share -> immediately leave episode unclaimed so alternate 115 share or magnet runs next!
				sum.Failed++
				continue
			}
			markItemClaimed(it, rec)
			sum.Submitted++
			sum.Items = append(sum.Items, *rec)
		default:
			toSkip = append(toSkip, it)
		}
	}

	for _, it := range toSkip {
		_ = s.Store.PutRSSItem(ctx, &store.RSSItem{
			ID:             "ri-" + randomHexID(6),
			SubscriptionID: sub.ID,
			InfoHash:       it.InfoHash,
			Title:          it.Title,
			Magnet:         nonEmpty(it.ShareURL, it.Magnet),
			Source:         strings.Join(it.Sources, ","),
			Season:         it.Parsed.Season,
			Episode:        it.Parsed.Episode,
			EpisodeEnd:     it.Parsed.EpisodeEnd,
			QualityLabel:   it.Parsed.QualityLabel,
			Status:         "skipped",
			PubDate:        it.PubDate,
		})
		sum.SkippedSeen++
	}

	targetLabel := "115 入库"
	if sub.DeliveryTarget == "cms" {
		targetLabel = "CMS 转存"
	}
	sub.LastNewCount = sum.Submitted
	if sum.Submitted > 0 {
		sub.LastStatus = "updated"
		if sum.Failed > 0 {
			sub.LastMessage = fmt.Sprintf("初始化完成：提交 %d 项 %s（已自动排除 %d 条失效链接并兜底，跳过 %d 项）", sum.Submitted, targetLabel, sum.Failed, sum.SkippedSeen)
		} else {
			sub.LastMessage = fmt.Sprintf("初始化完成：提交 %d 项 %s，跳过其余 %d 项", sum.Submitted, targetLabel, sum.SkippedSeen)
		}
	} else if sum.Failed > 0 {
		sub.LastStatus = "error"
		sub.LastMessage = fmt.Sprintf("初始化未成功：命中 %d 条链接均已失效或提交失败，请等待新资源或更换清晰度", sum.Failed)
	} else {
		sub.LastStatus = "up_to_date"
		if sum.SkippedSeen > 0 {
			sub.LastMessage = fmt.Sprintf("初始化完成：已跳过历史 %d 项，将自动追踪今后新更新", sum.SkippedSeen)
		} else {
			sub.LastMessage = "首轮搜源完成：暂未发现可用资源，将按计划自动巡检追新"
		}
	}
	// Do not resurrect if user deleted the subscription while async initial search was running.
	if _, err := s.Store.GetRSSSubscription(ctx, sub.ID); err == nil {
		_ = s.Store.PutRSSSubscription(ctx, sub)
	}
	return sum, nil
}

func (s *Service) CheckSubscription(ctx context.Context, id string) (*CheckSummary, error) {
	return s.checkSubscriptionWithLimit(ctx, id, 15)
}

func (s *Service) checkSubscriptionWithLimit(ctx context.Context, id string, maxPerCheck int) (*CheckSummary, error) {
	sub, err := s.Store.GetRSSSubscription(ctx, id)
	if err != nil {
		return nil, err
	}
	s.ReconcileOrganizingItems(ctx)
	now := time.Now().UTC()
	sub.LastCheckedAt = &now

	searchRes, err := s.Search(ctx, searchReqFromSub(sub))
	if err != nil {
		sub.LastStatus = "error"
		sub.LastMessage = err.Error()
		sub.LastNewCount = 0
		_ = s.Store.PutRSSSubscription(ctx, sub)
		s.Store.Log(ctx, "subscription", "warning", fmt.Sprintf("RSS 追更巡检失败：%s · %s", sub.Name, err.Error()))
		return &CheckSummary{Subscription: sub, Error: err.Error()}, err
	}

	sum := &CheckSummary{
		Subscription: sub,
		Fetched:      searchRes.Stats.Total,
		Matched:      searchRes.Stats.Matched,
	}

	if maxPerCheck <= 0 {
		maxPerCheck = 15
	}
	// Prefer 115 instant shares -> ed2k instant offline -> magnet offline when multiple exist per episode.
	orderedItems := make([]SearchItem, len(searchRes.Items))
	copy(orderedItems, searchRes.Items)
	sort.SliceStable(orderedItems, func(i, j int) bool {
		return candidateTierRank(orderedItems[i]) > candidateTierRank(orderedItems[j])
	})
	// Track episodes and whole seasons already queued in this same pass so duplicate groups/packs don't both fire.
	claimedEp := map[string]bool{}
	claimedSeasons := map[int]bool{}
	for _, it := range orderedItems {
		if !it.Matched {
			continue
		}
		if it.LibraryStatus == "seen_hash" {
			sum.SkippedSeen++
			continue
		}
		if it.LibraryStatus == "in_library" {
			sum.SkippedLib++
			// Record hash as skipped so repeated checks stay quiet.
			_ = s.Store.PutRSSItem(ctx, &store.RSSItem{
				ID:             "ri-" + randomHexID(6),
				SubscriptionID: sub.ID,
				InfoHash:       it.InfoHash,
				Title:          it.Title,
				Magnet:         nonEmpty(it.ShareURL, it.Magnet),
				Source:         strings.Join(it.Sources, ","),
				Season:         it.Parsed.Season,
				Episode:        it.Parsed.Episode,
				EpisodeEnd:     it.Parsed.EpisodeEnd,
				QualityLabel:   it.Parsed.QualityLabel,
				Status:         "skipped",
				Error:          it.LibraryNote,
				PubDate:        it.PubDate,
			})
			continue
		}
		if !it.Actionable {
			continue
		}
		if it.Parsed.IsSeasonPack && it.Parsed.RawSeason > 0 {
			sStart := it.Parsed.RawSeason
			sEnd := it.Parsed.SeasonEnd
			if sEnd < sStart {
				sEnd = sStart
			}
			allClaimed := true
			for s := sStart; s <= sEnd; s++ {
				if !claimedSeasons[s] {
					allClaimed = false
					break
				}
			}
			if allClaimed {
				sum.SkippedSeen++
				continue
			}
		} else if it.Parsed.HasEpisode && it.Parsed.Season > 0 && it.Parsed.Episode > 0 {
			if claimedSeasons[it.Parsed.Season] {
				sum.SkippedSeen++
				continue
			}
			end := it.Parsed.EpisodeEnd
			if end < it.Parsed.Episode {
				end = it.Parsed.Episode
			}
			allClaimed := true
			for ep := it.Parsed.Episode; ep <= end; ep++ {
				if !claimedEp[fmt.Sprintf("S%02dE%02d", it.Parsed.Season, ep)] {
					allClaimed = false
					break
				}
			}
			if allClaimed {
				sum.SkippedSeen++
				continue
			}
		}
		if sum.Submitted >= maxPerCheck {
			break
		}
		rec, subErr := s.submitSearchItemOffline(ctx, sub.ID, it, sub.TargetCID, sub.TMDBKind, sub.TMDBID, sub.AutoOrganize, sub.DeliveryTarget)
		if errors.Is(subErr, errShareAlreadyCovered) {
			sum.SkippedSeen++
			continue
		}
		if subErr != nil {
			// Primary candidate failed (e.g. expired 115 share or below min resolution): keep episode/season UNCLAIMED so fallback candidate runs next!
			sum.Failed++
			s.Store.Log(ctx, "subscription", "warning", fmt.Sprintf("追更候选失效，自动尝试兜底：%s · %s", it.Title, subErr.Error()))
			continue
		}
		if rec != nil && rec.Season > 0 && rec.Episode > 0 {
			end := rec.EpisodeEnd
			if end < rec.Episode || end-rec.Episode > 200 {
				end = rec.Episode
			}
			for ep := rec.Episode; ep <= end; ep++ {
				claimedEp[fmt.Sprintf("S%02dE%02d", rec.Season, ep)] = true
			}
		} else if it.Parsed.IsSeasonPack && it.Parsed.RawSeason > 0 {
			sStart := it.Parsed.RawSeason
			sEnd := it.Parsed.SeasonEnd
			if sEnd < sStart {
				sEnd = sStart
			}
			for s := sStart; s <= sEnd; s++ {
				claimedSeasons[s] = true
			}
		} else if it.Parsed.HasEpisode && it.Parsed.Season > 0 && it.Parsed.Episode > 0 {
			end := it.Parsed.EpisodeEnd
			if end < it.Parsed.Episode {
				end = it.Parsed.Episode
			}
			for ep := it.Parsed.Episode; ep <= end; ep++ {
				claimedEp[fmt.Sprintf("S%02dE%02d", it.Parsed.Season, ep)] = true
			}
		}
		sum.Submitted++
		sum.Items = append(sum.Items, *rec)
	}

	targetLabel := "115 入库"
	if sub.DeliveryTarget == "cms" {
		targetLabel = "CMS 转存"
	}
	sub.LastNewCount = sum.Submitted
	switch {
	case sum.Submitted > 0:
		sub.LastStatus = "updated"
		if sum.Failed > 0 {
			sub.LastMessage = fmt.Sprintf("发现 %d 个新资源已提交 %s（已自动排除 %d 条失效链接并兜底，跳过库中已有 %d · 已追过 %d）", sum.Submitted, targetLabel, sum.Failed, sum.SkippedLib, sum.SkippedSeen)
		} else {
			sub.LastMessage = fmt.Sprintf("发现 %d 个新资源已提交 %s（跳过库中已有 %d · 已追过 %d）", sum.Submitted, targetLabel, sum.SkippedLib, sum.SkippedSeen)
		}
		s.Store.Audit(ctx, "subscription", fmt.Sprintf("追更命中：%s · 提交 %d 条至 %s", sub.Name, sum.Submitted, targetLabel))
		if s.Alert != nil {
			lines := make([]string, 0, len(sum.Items))
			for _, it := range sum.Items {
				label := it.Title
				if it.Season > 0 && it.Episode > 0 {
					label = fmt.Sprintf("S%02dE%02d · %s", it.Season, it.Episode, it.Title)
				}
				lines = append(lines, "• "+label)
			}
			s.Alert(ctx, "ingest_done", "rss:"+sub.ID+":"+sum.Items[0].InfoHash, "追更发现新集并已提交"+targetLabel,
				fmt.Sprintf("订阅：%s\n本次提交 %d 条至 %s：\n%s", sub.Name, sum.Submitted, targetLabel, strings.Join(lines, "\n")))
		}
	case sum.Failed > 0:
		sub.LastStatus = "error"
		sub.LastMessage = fmt.Sprintf("本次命中 %d 条链接已失效或提交失败（已自动排除，等待新可用资源）", sum.Failed)
	default:
		if sub.LastStatus != "reopened" {
			sub.LastStatus = "up_to_date"
		}
		sub.LastMessage = fmt.Sprintf("暂无新集（拉取 %d 条 · 命中规则 %d 条 · 跳过已有 %d 条）", sum.Fetched, sum.Matched, sum.SkippedLib+sum.SkippedSeen)
	}
	_ = s.Store.PutRSSSubscription(ctx, sub)
	return sum, nil
}

func (s *Service) CheckDueSubscriptions(ctx context.Context, forceAll bool) (BatchCheckSummary, error) {
	subs, err := s.Store.ListRSSSubscriptions(ctx)
	if err != nil {
		return BatchCheckSummary{}, err
	}
	var out BatchCheckSummary
	now := time.Now()
	for _, sub := range subs {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if !sub.Enabled {
			out.Skipped++
			continue
		}
		if !forceAll && sub.LastCheckedAt != nil {
			interval := time.Duration(sub.IntervalMinutes) * time.Minute
			if interval < 10*time.Minute {
				interval = 10 * time.Minute
			}
			if now.Sub(*sub.LastCheckedAt) < interval {
				out.Skipped++
				continue
			}
		}
		out.Checked++
		res, checkErr := s.CheckSubscription(ctx, sub.ID)
		if checkErr != nil {
			out.Failed++
			continue
		}
		if res != nil && res.Submitted > 0 {
			out.Updated++
			out.Submitted += res.Submitted
		}
	}
	return out, nil
}

func (s *Service) SubmitDirectOffline(ctx context.Context, req DirectOfflineRequest) ([]store.RSSItem, error) {
	if len(req.Items) == 0 {
		return nil, fmt.Errorf("请至少选择一条资源")
	}
	if len(req.Items) > 20 {
		return nil, fmt.Errorf("单次最多提交 20 条离线任务")
	}
	autoOrg := true
	if req.AutoOrganize != nil {
		autoOrg = *req.AutoOrganize
	}
	out := make([]store.RSSItem, 0, len(req.Items))
	for _, raw := range req.Items {
		kind := strings.ToLower(strings.TrimSpace(raw.Kind))
		if kind == "" && strings.TrimSpace(raw.ShareURL) != "" {
			kind = "share115"
		}
		if kind == "share115" {
			su, key, code := Normalize115Share(raw.ShareURL, raw.ShareCode, raw.Title)
			if key == "" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw.InfoHash)), "115:") {
				su, key, code = Normalize115Share(raw.Magnet, raw.ShareCode, raw.Title)
			}
			if key == "" {
				continue
			}
			parsed := ParseRelease(raw.Title, req.Season, 0)
			if raw.Season > 0 {
				parsed.Season = raw.Season
			}
			if raw.Episode > 0 {
				parsed.Episode = raw.Episode
				parsed.EpisodeEnd = raw.EpisodeEnd
				if parsed.EpisodeEnd < parsed.Episode {
					parsed.EpisodeEnd = parsed.Episode
				}
			}
			if raw.QualityLabel != "" {
				parsed.QualityLabel = raw.QualityLabel
			}
			si := SearchItem{
				Kind:      "share115",
				InfoHash:  key,
				Title:     strings.TrimSpace(raw.Title),
				ShareURL:  su,
				ShareCode: code,
				Sources:   []string{nonEmpty(raw.Source, "manual")},
				PubDate:   raw.PubDate,
				Parsed:    parsed,
			}
			rec, err := s.submitSearchItemOffline(ctx, "manual", si, req.TargetCID, req.TMDBKind, req.TMDBID, autoOrg, "115")
			if err != nil {
				return out, err
			}
			out = append(out, *rec)
			continue
		}

		magnet := strings.TrimSpace(raw.Magnet)
		hash := ""
		if fullED2K, edKey, _, _ := NormalizeED2K(magnet); edKey != "" {
			hash = edKey
			magnet = fullED2K
		} else {
			hash = CanonicalInfoHash(raw.InfoHash)
			if hash == "" && magnet != "" {
				magnet, hash = ExtractMagnetAndHash(raw.Title, "", magnet)
			}
			if hash == "" {
				continue
			}
			if magnet == "" {
				magnet = buildMagnet(hash, raw.Title)
			}
		}
		parsed := ParseRelease(raw.Title, req.Season, 0)
		if raw.Season > 0 {
			parsed.Season = raw.Season
			parsed.Mapped = parsed.Season != parsed.RawSeason || parsed.Episode != parsed.RawEpisode
		}
		if raw.Episode > 0 {
			parsed.Episode = raw.Episode
			parsed.EpisodeEnd = raw.EpisodeEnd
			if parsed.EpisodeEnd < parsed.Episode {
				parsed.EpisodeEnd = parsed.Episode
			}
			parsed.Mapped = parsed.Season != parsed.RawSeason || parsed.Episode != parsed.RawEpisode
		}
		if raw.QualityLabel != "" {
			parsed.QualityLabel = raw.QualityLabel
		}
		si := SearchItem{
			InfoHash: hash,
			Title:    strings.TrimSpace(raw.Title),
			Magnet:   magnet,
			Sources:  []string{nonEmpty(raw.Source, "manual")},
			PubDate:  raw.PubDate,
			Parsed:   parsed,
		}
		rec, err := s.submitSearchItemOffline(ctx, "manual", si, req.TargetCID, req.TMDBKind, req.TMDBID, autoOrg, "115")
		if err != nil {
			return out, err
		}
		out = append(out, *rec)
	}
	return out, nil
}

func (s *Service) recordFailedRSSItem(ctx context.Context, subID string, item SearchItem, errMsg string) {
	if item.Kind == "share115" && item.InfoHash != "" && deadShareErrRE.MatchString(errMsg) {
		if s.shareCache == nil {
			s.shareCache = newShareCheckCache()
		}
		s.shareCache.put(ShareCheckStatus{
			InfoHash:  item.InfoHash,
			Alive:     false,
			Reason:    strings.TrimSpace(errMsg),
			CheckedAt: time.Now(),
		})
	}
	if s.Store == nil || subID == "" || subID == "manual" || item.InfoHash == "" {
		return
	}
	_ = s.Store.PutRSSItem(ctx, &store.RSSItem{
		ID:             "ri-" + randomHexID(6),
		SubscriptionID: subID,
		InfoHash:       item.InfoHash,
		Title:          item.Title,
		Magnet:         nonEmpty(item.ShareURL, item.Magnet),
		Source:         strings.Join(item.Sources, ","),
		Season:         item.Parsed.Season,
		Episode:        item.Parsed.Episode,
		EpisodeEnd:     item.Parsed.EpisodeEnd,
		QualityLabel:   item.Parsed.QualityLabel,
		Status:         "failed",
		Error:          errMsg,
		PubDate:        item.PubDate,
	})
}

var errShareAlreadyCovered = errors.New("share episodes already covered")

func (s *Service) recordSkippedRSSItem(ctx context.Context, subID string, item SearchItem, note string) {
	if s.Store == nil || subID == "" || subID == "manual" || item.InfoHash == "" {
		return
	}
	_ = s.Store.PutRSSItem(ctx, &store.RSSItem{
		ID:             "ri-" + randomHexID(6),
		SubscriptionID: subID,
		InfoHash:       item.InfoHash,
		Title:          item.Title,
		Magnet:         nonEmpty(item.ShareURL, item.Magnet),
		Source:         strings.Join(item.Sources, ","),
		Season:         item.Parsed.Season,
		Episode:        item.Parsed.Episode,
		EpisodeEnd:     item.Parsed.EpisodeEnd,
		QualityLabel:   item.Parsed.QualityLabel,
		Status:         "skipped",
		Error:          note,
		PubDate:        item.PubDate,
	})
}

func (s *Service) submitSearchItemOffline(ctx context.Context, subID string, item SearchItem, targetCID, tmdbKind string, tmdbID int64, autoOrganize bool, deliveryTarget string) (*store.RSSItem, error) {
	var sub *store.RSSSubscription
	if subID != "" && subID != "manual" && s.Store != nil {
		if fetched, sErr := s.Store.GetRSSSubscription(ctx, subID); sErr == nil && fetched != nil {
			sub = fetched
		}
	}

	// Pre-flight check for ALL 115 share links (both CMS & 115 direct):
	// catch expired (share_state=7), cancelled (errno=4100010), or empty shares BEFORE
	// creating doomed transfer jobs or pushing dead links to CMS, and record them as failed
	// so the caller immediately falls back to the next live share or magnet!
	if item.Kind == "share115" && strings.TrimSpace(item.ShareURL) != "" {
		st, err := s.probe115ShareBeforeSubmit(ctx, item)
		if err != nil {
			s.recordFailedRSSItem(ctx, subID, item, err.Error())
			return nil, err
		}
		// Lazy 1-level pre-submit probe (ONLY for chosen candidate about to be submitted —
		// zero overhead during Search!): verifies real resolution AND leaf-level episodes
		// so redundant older shares on rolling telegra.ph pages are skipped before transfer.
		if sub != nil && st.Alive && (item.Parsed.IsSeasonPack || (sub.MinResolution > 0 && item.Parsed.Quality.Resolution == 0)) {
			st = s.probe115ShareResolution(ctx, item, st)
			if st.DetectedResolution > 0 {
				if item.Parsed.Quality.Resolution == 0 {
					item.Parsed.Quality.Resolution = st.DetectedResolution
				}
				if item.Parsed.QualityLabel == "" {
					item.Parsed.QualityLabel = formatQualitySummary(item.Parsed.Quality)
				}
				if sub.MinResolution > 0 && st.DetectedResolution < sub.MinResolution {
					msg := fmt.Sprintf("115 分享实测清晰度为 %dP，低于订阅要求 ≥ %dP，已自动跳过", st.DetectedResolution, sub.MinResolution)
					s.recordFailedRSSItem(ctx, subID, item, msg)
					if s.Store != nil {
						s.Store.Log(ctx, "subscription", "info", fmt.Sprintf("%s：%s", item.Title, msg))
					}
					return nil, fmt.Errorf("%s", msg)
				}
			}
			if st.ProbedEpisodesComplete && len(st.ProbedEpisodes) > 0 && s.Store != nil {
				// Enrich Season/Episode/EpisodeEnd when all leaf files belong to one season.
				sameSeason := st.ProbedEpisodes[0].Season
				minEp, maxEp := st.ProbedEpisodes[0].Episode, st.ProbedEpisodes[0].Episode
				for _, pe := range st.ProbedEpisodes[1:] {
					if pe.Season != sameSeason {
						sameSeason = 0
						break
					}
					if pe.Episode < minEp {
						minEp = pe.Episode
					}
					if pe.Episode > maxEp {
						maxEp = pe.Episode
					}
				}
				if sameSeason > 0 && minEp > 0 {
					item.Parsed.Season = sameSeason
					item.Parsed.Episode = minEp
					item.Parsed.EpisodeEnd = maxEp
				}

				seenEps, _ := s.Store.RSSSeenEpisodes(ctx, subID)
				failedEps, _ := s.Store.RSSFailedEpisodes(ctx, subID)
				var libIdx *LibraryIndex
				if sub.SkipInLibrary && sub.TMDBID > 0 && sub.TMDBKind == "tv" {
					libIdx, _ = BuildLibraryIndex(ctx, s.Store, "tv", sub.TMDBID)
				}
				var watched store.WatchedState
				if sub.AllowUpgrade && sub.SkipWatchedUpgrade && s.Watched != nil && sub.TMDBID > 0 && sub.TMDBKind == "tv" {
					watched = s.Watched(ctx, "tv", sub.TMDBID)
				}
				allCovered := true
				for _, pe := range st.ProbedEpisodes {
					covered := false
					if em := seenEps[pe.Season]; len(em) > 0 {
						if prevSt, ok := em[pe.Episode]; ok && !(prevSt == "skipped" && failedEps[pe.Season][pe.Episode]) {
							covered = true
						}
					}
					if !covered && libIdx != nil {
						if existingQ, ok := libIdx.Episodes[pe.Season][pe.Episode]; ok {
							canWash := sub.AllowUpgrade && st.DetectedResolution > 0 && st.DetectedResolution > existingQ.Resolution
							if canWash && sub.SkipWatchedUpgrade && watched.Configured && (!watched.Reachable || watched.IsEpisodePlayed(pe.Season, pe.Episode)) {
								canWash = false
							}
							if !canWash {
								covered = true
							}
						}
					}
					if !covered {
						allCovered = false
						break
					}
				}
				if allCovered {
					summary := formatProbedEpisodesSummary(st.ProbedEpisodes)
					note := fmt.Sprintf("分享内集数（%s）均已入库或在追更队列，已自动跳过", summary)
					s.recordSkippedRSSItem(ctx, subID, item, note)
					return nil, fmt.Errorf("%w: %s", errShareAlreadyCovered, note)
				}
			}
		}
		// Content sanity guard: catch poisoned / mislabeled 115 shares (e.g. a 1995 movie
		// advertised as a 2022 TV series) BEFORE transferring or polluting the 115 library!
		if subID != "" && subID != "manual" && st.Alive && (st.Title != "" || len(st.TopNames) > 0 || len(st.ChildNames) > 0) {
			var subTitle, subOrigTitle string
			var subYear int
			if sub != nil {
				subTitle = nonEmpty(sub.TMDBTitle, nonEmpty(sub.Query, sub.Name))
			}
			if tmdbID > 0 && (tmdbKind == "tv" || tmdbKind == "movie") && s.TMDB != nil {
				if det, dErr := s.TMDB.Details(ctx, tmdbKind, tmdbID); dErr == nil && det != nil {
					if det.Title != "" {
						subTitle = det.Title
					}
					subOrigTitle = det.OriginalTitle
					subYear = det.Year
				}
			}
			if mismatch := CheckShareContentMatchesSubscription(st, subTitle, subOrigTitle, tmdbKind, subYear); mismatch != "" {
				s.recordFailedRSSItem(ctx, subID, item, mismatch)
				if s.Store != nil {
					s.Store.Log(ctx, "subscription", "warning", mismatch)
				}
				return nil, fmt.Errorf("%s", mismatch)
			}
		}
	}

	// Channel 0: Deliver directly to Cloud Media Sync (CMS) when subscription targets CMS.
	if strings.EqualFold(strings.TrimSpace(deliveryTarget), "cms") {
		cfg := s.ExternalConfig(ctx)
		if !cfg.CMSEnabled {
			return nil, fmt.Errorf("CMS 一键转存未启用，请先在外部配置中开启 CMS")
		}
		targetURL := nonEmpty(item.ShareURL, item.Magnet)
		if targetURL == "" {
			return nil, fmt.Errorf("条目缺少可推送至 CMS 的分享或磁力链接")
		}
		sum, err := pushItemsToCMSConfig(ctx, s.HTTP, cfg, []CMSPushItem{{
			Title: item.Title,
			URL:   targetURL,
			Kind:  item.Kind,
		}}, false)
		if err != nil {
			if deadShareErrRE.MatchString(err.Error()) {
				s.recordFailedRSSItem(ctx, subID, item, err.Error())
			}
			return nil, fmt.Errorf("推送至 CMS 失败: %w", err)
		}
		if sum.Failed > 0 || sum.Submitted == 0 {
			errMsg := "CMS 拒绝转存"
			if len(sum.Results) > 0 && sum.Results[0].Error != "" {
				errMsg = sum.Results[0].Error
			}
			s.recordFailedRSSItem(ctx, subID, item, errMsg)
			return nil, fmt.Errorf("%s", errMsg)
		}
		status := "organized"
		note := "已推送至 CMS 转存"
		if len(sum.Results) > 0 && sum.Results[0].Message != "" {
			note = sum.Results[0].Message
		}
		rec := &store.RSSItem{
			ID:             "ri-" + randomHexID(6),
			SubscriptionID: subID,
			InfoHash:       item.InfoHash,
			Title:          item.Title,
			Magnet:         targetURL,
			Source:         strings.Join(item.Sources, ","),
			Season:         item.Parsed.Season,
			Episode:        item.Parsed.Episode,
			EpisodeEnd:     item.Parsed.EpisodeEnd,
			QualityLabel:   item.Parsed.QualityLabel,
			Status:         status,
			Error:          note,
			PubDate:        item.PubDate,
		}
		if err := s.Store.PutRSSItem(ctx, rec); err != nil {
			return nil, err
		}
		s.Store.Audit(ctx, "transfer", fmt.Sprintf("聚合追更自动投递至 CMS：%s", item.Title))
		return rec, nil
	}

	// Channel 1: Direct 115 Share Instant Transfer (reuses existing share transfer + incremental snap + organize pipeline!)
	if item.Kind == "share115" && item.ShareURL != "" {
		if s.Jobs == nil {
			return nil, fmt.Errorf("转存服务未就绪")
		}
		useKind := tmdbKind
		useID := tmdbID
		if useID == 0 && item.TMDBHintID > 0 {
			useKind = item.TMDBHintKind
			useID = item.TMDBHintID
		}
		job, err := s.Jobs.SubmitShareMessage(ctx, "", item.ShareURL, item.ShareCode, useKind, useID, organize.ShareSubmissionOptions{
			CheckUpdates:       true,
			CheckInterval:      0,
			Force:              true,
			AllowUpgrade:       sub != nil && sub.AllowUpgrade,
			SkipWatchedUpgrade: sub == nil || sub.SkipWatchedUpgrade,
		})
		if err != nil {
			if deadShareErrRE.MatchString(err.Error()) {
				s.recordFailedRSSItem(ctx, subID, item, err.Error())
			}
			return nil, fmt.Errorf("115 分享秒转存失败: %w", err)
		}
		status := "organizing"
		note := ""
		if job.Duplicate {
			status = "organized"
			note = job.SubmissionMessage
		}
		rec := &store.RSSItem{
			ID:             "ri-" + randomHexID(6),
			SubscriptionID: subID,
			InfoHash:       item.InfoHash,
			Title:          item.Title,
			Magnet:         item.ShareURL,
			Source:         strings.Join(item.Sources, ","),
			Season:         item.Parsed.Season,
			Episode:        item.Parsed.Episode,
			EpisodeEnd:     item.Parsed.EpisodeEnd,
			QualityLabel:   item.Parsed.QualityLabel,
			Status:         status,
			JobID:          job.ID,
			Error:          note,
			PubDate:        item.PubDate,
		}
		if err := s.Store.PutRSSItem(ctx, rec); err != nil {
			return nil, err
		}
		s.Store.Audit(ctx, "transfer", fmt.Sprintf("聚合追更 115 秒转存：%s -> 任务 %s", item.Title, job.ID))
		return rec, nil
	}

	// Channel 2: Magnet 115 Cloud Offline Download
	offlineProvider, ok := s.Pan.(pan115.OfflineProvider)
	if !ok {
		return nil, fmt.Errorf("当前 115 接口不支持离线下载")
	}
	baseCID := strings.TrimSpace(targetCID)
	if baseCID == "" && s.Jobs != nil {
		baseCID = s.Jobs.Directories(ctx).InboxCID
	}
	if baseCID == "" {
		return nil, fmt.Errorf("未配置 115 接收目录（InboxCID），无法提交离线任务")
	}

	itemID := "ri-" + randomHexID(6)
	stageName := fmt.Sprintf("[接收中-rss-%s] %s", itemID[3:], truncateRunes(sanitizeFolderName(item.Title), 64))
	stageCID, err := s.Pan.Mkdir(ctx, baseCID, stageName)
	if err != nil {
		return nil, fmt.Errorf("创建离线暂存目录失败: %w", err)
	}

	offlineHashes, err := offlineProvider.AddOfflineTasks(ctx, []string{item.Magnet}, stageCID)
	if err != nil {
		// Clean up empty staging directory if 115 rejected the offline submission.
		_ = s.Pan.Delete(ctx, stageCID)
		return nil, fmt.Errorf("提交 115 离线失败: %w", err)
	}
	offlineHash := ""
	if len(offlineHashes) > 0 {
		offlineHash = strings.ToLower(strings.TrimSpace(offlineHashes[0]))
	}

	rec := &store.RSSItem{
		ID:             itemID,
		SubscriptionID: subID,
		InfoHash:       item.InfoHash,
		Title:          item.Title,
		Magnet:         item.Magnet,
		Source:         strings.Join(item.Sources, ","),
		Season:         item.Parsed.Season,
		Episode:        item.Parsed.Episode,
		EpisodeEnd:     item.Parsed.EpisodeEnd,
		QualityLabel:   item.Parsed.QualityLabel,
		Status:         "downloading",
		StageCID:       stageCID,
		PubDate:        item.PubDate,
	}
	if err := s.Store.PutRSSItem(ctx, rec); err != nil {
		return nil, err
	}
	// Persist per-item organize metadata (explicit TMDB, force-map flag, and 115 offline hash for ed2k/magnet tracking).
	if subID == "manual" || item.Parsed.Mapped || (offlineHash != "" && offlineHash != strings.ToLower(item.InfoHash)) {
		_ = s.Store.PutSetting(ctx, "rss_item_meta:"+rec.ID, map[string]any{
			"tmdb_kind":     tmdbKind,
			"tmdb_id":       tmdbID,
			"force_map":     item.Parsed.Mapped,
			"auto_organize": autoOrganize,
			"offline_hash":  offlineHash,
		})
	}
	s.Store.Audit(ctx, "offline", fmt.Sprintf("RSS 自动离线：%s -> CID=%s", item.Title, stageCID))
	return rec, nil
}

// SyncOfflineTasks checks active RSS offline items against 115 offline task status,
// triggers automatic organization once download completes, and automatically runs a
// fallback check for any subscription whose primary 115 share or offline task failed.
func (s *Service) SyncOfflineTasks(ctx context.Context) (OfflineSyncSummary, error) {
	sum, failedSubs, err := s.syncOfflineTasksLocked(ctx)
	for _, subID := range failedSubs {
		if ctx.Err() != nil {
			break
		}
		s.Store.Log(ctx, "subscription", "info", fmt.Sprintf("检测到主链路失败，自动为订阅 %s 触发兜底巡检", subID))
		_, _ = s.CheckSubscription(ctx, subID)
	}
	return sum, err
}

func (s *Service) syncOfflineTasksLocked(ctx context.Context) (OfflineSyncSummary, []string, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	var sum OfflineSyncSummary
	failedSubSet := map[string]bool{}
	failedSubs := []string{}
	addFailedSub := func(subID string) {
		if subID == "" || subID == "manual" || failedSubSet[subID] {
			return
		}
		failedSubSet[subID] = true
		failedSubs = append(failedSubs, subID)
	}

	// 1. Reconcile items currently in "organizing" state against transfer_jobs.
	orgItems, err := s.Store.ListRSSItemsByStatus(ctx, []string{"organizing"}, 200)
	if err != nil {
		return sum, failedSubs, err
	}
	for i := range orgItems {
		it := &orgItems[i]
		if it.JobID == "" {
			continue
		}
		job, jErr := s.Store.GetJob(ctx, it.JobID)
		if jErr != nil {
			continue
		}
		if job.Status == "completed" {
			it.Status = "organized"
			it.Error = ""
			_ = s.Store.PutRSSItem(ctx, it)
			sum.Organized++
		} else if job.Status == "failed" {
			it.Status = "failed"
			it.Error = job.Error
			_ = s.Store.PutRSSItem(ctx, it)
			if strings.HasPrefix(strings.ToLower(it.InfoHash), "115:") && deadShareErrRE.MatchString(job.Error) {
				if s.shareCache == nil {
					s.shareCache = newShareCheckCache()
				}
				s.shareCache.put(ShareCheckStatus{
					InfoHash:  it.InfoHash,
					Alive:     false,
					Reason:    strings.TrimSpace(job.Error),
					CheckedAt: time.Now(),
				})
			}
			addFailedSub(it.SubscriptionID)
			sum.Failed++
		}
	}

	// 2. Check items waiting for 115 offline download completion.
	pending, err := s.Store.ListRSSItemsByStatus(ctx, []string{"queued", "downloading"}, 200)
	if err != nil {
		return sum, failedSubs, err
	}
	if len(pending) == 0 {
		return sum, failedSubs, nil
	}
	offlineProvider, ok := s.Pan.(pan115.OfflineProvider)
	if !ok {
		return sum, failedSubs, nil
	}

	taskByHash := map[string]pan115.OfflineTask{}
	taskByURL := map[string]pan115.OfflineTask{}
	for page := int64(1); page <= 2; page++ {
		res, listErr := offlineProvider.ListOfflineTasks(ctx, page)
		if listErr != nil {
			return sum, failedSubs, listErr
		}
		for _, t := range res.Tasks {
			h := strings.ToLower(strings.TrimSpace(t.InfoHash))
			if h != "" {
				taskByHash[h] = t
			}
			if u := strings.TrimSpace(t.URL); u != "" {
				taskByURL[u] = t
			}
		}
		if page >= res.PageCount || len(res.Tasks) == 0 {
			break
		}
	}

	subCache := map[string]*store.RSSSubscription{}
	loadSub := func(id string) *store.RSSSubscription {
		if id == "" || id == "manual" {
			return nil
		}
		if v, ok := subCache[id]; ok {
			return v
		}
		v, err := s.Store.GetRSSSubscription(ctx, id)
		if err != nil {
			return nil
		}
		subCache[id] = v
		return v
	}

	for i := range pending {
		it := &pending[i]
		sum.Checked++
		task, found := taskByHash[strings.ToLower(it.InfoHash)]
		if !found && strings.TrimSpace(it.Magnet) != "" {
			task, found = taskByURL[strings.TrimSpace(it.Magnet)]
		}
		var meta struct {
			TMDBKind     string `json:"tmdb_kind"`
			TMDBID       int64  `json:"tmdb_id"`
			ForceMap     bool   `json:"force_map"`
			AutoOrganize *bool  `json:"auto_organize"`
			OfflineHash  string `json:"offline_hash"`
		}
		hasMeta := s.Store.GetSetting(ctx, "rss_item_meta:"+it.ID, &meta) == nil
		if !found && hasMeta && meta.OfflineHash != "" {
			task, found = taskByHash[strings.ToLower(meta.OfflineHash)]
		}

		if found && (task.Status == 0 || task.Status == 1) {
			// Still downloading in 115 cloud.
			continue
		}
		if found && task.Status == -1 {
			it.Status = "failed"
			it.Error = "115 离线下载失败"
			_ = s.Store.PutRSSItem(ctx, it)
			addFailedSub(it.SubscriptionID)
			sum.Failed++
			continue
		}

		// Either task.Status == 2 (completed), or task was cleared from 115 offline list after completion.
		if !found && time.Since(it.CreatedAt) < 2*time.Minute {
			// Give 115 a short grace window to surface the task in ListOfflineTasks.
			continue
		}
		if it.StageCID == "" {
			if found && task.Status == 2 {
				it.Status = "completed"
				_ = s.Store.PutRSSItem(ctx, it)
				sum.Completed++
			}
			continue
		}

		entries, listErr := s.Pan.List(ctx, it.StageCID)
		if listErr != nil {
			continue
		}
		if len(entries) == 0 {
			if !found && time.Since(it.CreatedAt) > 24*time.Hour {
				it.Status = "failed"
				it.Error = "离线任务已消失且暂存目录为空"
				_ = s.Store.PutRSSItem(ctx, it)
				addFailedSub(it.SubscriptionID)
				sum.Failed++
			}
			continue
		}

		autoOrg := true
		tmdbKind := ""
		var tmdbID int64
		forceMap := false
		allowUpgrade := false
		skipWatchedUpgrade := true
		if sub := loadSub(it.SubscriptionID); sub != nil {
			autoOrg = sub.AutoOrganize
			tmdbKind = sub.TMDBKind
			tmdbID = sub.TMDBID
			forceMap = sub.Season > 0 || sub.EpisodeOffset != 0
			allowUpgrade = sub.AllowUpgrade
			skipWatchedUpgrade = sub.SkipWatchedUpgrade
		}
		if hasMeta {
			if tmdbKind == "" {
				tmdbKind = meta.TMDBKind
			}
			if tmdbID == 0 {
				tmdbID = meta.TMDBID
			}
			if meta.ForceMap {
				forceMap = true
			}
			if it.SubscriptionID == "manual" && meta.AutoOrganize != nil {
				autoOrg = *meta.AutoOrganize
			}
		}

		if !autoOrg || s.Jobs == nil {
			it.Status = "completed"
			it.Error = ""
			_ = s.Store.PutRSSItem(ctx, it)
			sum.Completed++
			continue
		}

		jobID := "rss-" + randomHexID(8)
		rawEntries, _ := json.Marshal(entries)
		job := &store.TransferJob{
			ID:       jobID,
			Source:   "rss",
			Status:   "queued",
			StageCID: it.StageCID,
			TMDBKind: tmdbKind,
			TMDBID:   tmdbID,
			Title:    it.Title,
			Expected: rawEntries,
			Actual:   rawEntries,
		}
		if err := s.Store.CreateJob(ctx, job); err != nil {
			it.Error = "创建整理任务失败: " + err.Error()
			_ = s.Store.PutRSSItem(ctx, it)
			sum.Failed++
			continue
		}
		if err := s.Store.UpdateJob(ctx, job); err != nil {
			it.Error = "更新整理任务失败: " + err.Error()
			_ = s.Store.PutRSSItem(ctx, it)
			sum.Failed++
			continue
		}
		if it.Season > 0 || it.Episode > 0 || allowUpgrade {
			_ = s.Store.PutSetting(ctx, "rss_job_hint:"+jobID, map[string]any{
				"season":               it.Season,
				"episode":              it.Episode,
				"episode_end":          it.EpisodeEnd,
				"allow_multi":          it.EpisodeEnd > it.Episode,
				"force":                forceMap,
				"allow_upgrade":        allowUpgrade,
				"skip_watched_upgrade": skipWatchedUpgrade,
			})
		}
		s.Jobs.Enqueue(jobID)
		it.Status = "organizing"
		it.JobID = jobID
		it.Error = ""
		_ = s.Store.PutRSSItem(ctx, it)
		s.Store.Audit(ctx, "subscription", fmt.Sprintf("RSS 离线完成，已自动入队整理：%s (任务 %s)", it.Title, jobID))
		sum.QueuedJobs++
	}

	return sum, failedSubs, nil
}

func searchReqFromSub(sub *store.RSSSubscription) SearchRequest {
	skipWatched := sub.SkipWatchedUpgrade
	return SearchRequest{
		Query:              sub.Query,
		Sources:            sub.Sources,
		CustomURL:          sub.CustomURL,
		IncludeKeywords:    sub.IncludeKeywords,
		ExcludeKeywords:    sub.ExcludeKeywords,
		Groups:             sub.Groups,
		MinResolution:      sub.MinResolution,
		ExcludeBatch:       sub.ExcludeBatch,
		IncludeRegex:       sub.IncludeRegex,
		ExcludeRegex:       sub.ExcludeRegex,
		TMDBKind:           sub.TMDBKind,
		TMDBID:             sub.TMDBID,
		SourceSeason:       sub.SourceSeason,
		Season:             sub.Season,
		EpisodeOffset:      sub.EpisodeOffset,
		SkipInLibrary:      sub.SkipInLibrary,
		AllowUpgrade:       sub.AllowUpgrade,
		SkipWatchedUpgrade: &skipWatched,
		SubscriptionID:     sub.ID,
	}
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func cleanSlice(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func sanitizeFolderName(name string) string {
	r := strings.NewReplacer("/", " ", "\\", " ", ":", "-", "*", "", "?", "", "\"", "", "<", "", ">", "", "|", "-")
	s := strings.TrimSpace(strings.Join(strings.Fields(r.Replace(name)), " "))
	if s == "" {
		return "rss-item"
	}
	return s
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func IsNotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
