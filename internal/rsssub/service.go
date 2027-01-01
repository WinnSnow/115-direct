package rsssub

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
	"github.com/local/115-direct/internal/wecom"
)

type AlertFunc func(ctx context.Context, kind, dedupKey string, msg notice.Message)

type cachedFeedXML struct {
	Body      []byte
	FetchedAt time.Time
}

type cachedTorrentRef struct {
	URL           string
	StripTrackers bool
	SeenAt        time.Time
}

type CustomFeedHealth struct {
	OK              bool     `json:"ok"`
	ID              string   `json:"id,omitempty"`
	Name            string   `json:"name,omitempty"`
	URL             string   `json:"url,omitempty"`
	Count           int      `json:"count"`
	DirectHashCount int      `json:"direct_hash_count"`
	DeferredCount   int      `json:"deferred_count"`
	ElapsedMs       int64    `json:"elapsed_ms"`
	SampleTitles    []string `json:"sample_titles,omitempty"`
	Error           string   `json:"error,omitempty"`
}

type QBSubmitter interface {
	IsEnabled(ctx context.Context) bool
	FallbackPolicy(ctx context.Context) (enabled bool, afterMinutes int)
	SubmitMagnet(ctx context.Context, title, magnet, infoHash, source, subID, targetCID string) (*store.QBTask, error)
	SubmitTorrentBytes(ctx context.Context, title, filename string, data []byte, infoHash string, sizeBytes int64, source, subID, targetCID string) (*store.QBTask, error)
}

type Service struct {
	Store           *store.Store
	Pan             pan115.Provider
	Jobs            *organize.Service
	TMDB            TMDBClient
	HTTP            *http.Client
	DoubanHTTP      *http.Client // optional client for Douban subject and suggestion lookups
	CMSJellyfinHTTP *http.Client
	shareProbe      func(ctx context.Context, rawURL, code string) (ShareCheckStatus, bool)
	Alert           AlertFunc
	Watched         func(ctx context.Context, kind string, tmdbID int64) store.WatchedState
	QB              QBSubmitter
	tgCache         *telegraphCache
	shareCache      shareCheckCache
	inspections     torrentInspectCache

	syncMu              sync.Mutex
	externalConfigMu    sync.Mutex
	cmsSyncMu           sync.Mutex
	cmsSyncWake         chan struct{}
	offlineSnapMu       sync.RWMutex
	offlineSnapAt       time.Time
	offlineByHash       map[string]pan115.OfflineTask
	offlineByURL        map[string]pan115.OfflineTask
	detailMetaMu        sync.RWMutex
	detailMetaCache     map[string]discoverMetaCacheEntry
	doubanSubjectCache  map[string]doubanSubjectCacheEntry
	doubanTMDBCache     map[string]doubanTMDBMapEntry
	torrentCacheMu      sync.RWMutex
	torrentPersistMu    sync.Mutex
	torrentLastSweep    time.Time
	torrentURLCache     map[string]cachedTorrentRef
	resolvedTorrentURLs map[string]string
	resolvedHashes      map[string]string
	resolvedLoaded      bool
	feedCacheMu         sync.RWMutex
	customFeedCache     map[string]cachedFeedXML
}

func NewService(st *store.Store, pan pan115.Provider, jobs *organize.Service, httpClient *http.Client) *Service {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Service{
		Store:       st,
		Pan:         pan,
		Jobs:        jobs,
		HTTP:        httpClient,
		tgCache:     newTelegraphCache(),
		cmsSyncWake: make(chan struct{}, 1),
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
	if cfg.CustomFeeds == nil {
		cfg.CustomFeeds = []CustomRSSFeed{}
	}
	if cfg.AdBlockWords == nil {
		cfg.AdBlockWords = []string{}
	}
	return cfg
}

func (s *Service) SaveExternalConfig(ctx context.Context, cfg ExternalSourcesConfig) (ExternalSourcesConfig, error) {
	return s.saveExternalConfig(ctx, cfg, false)
}

// SaveCMSConfig shares the external-source configuration, but a CMS-only
// edit must not replace feeds, their credentials or the PanSou/TG settings.
func (s *Service) SaveCMSConfig(ctx context.Context, cfg ExternalSourcesConfig) (ExternalSourcesConfig, error) {
	return s.saveExternalConfig(ctx, cfg, true)
}

func (s *Service) saveExternalConfig(ctx context.Context, cfg ExternalSourcesConfig, cmsOnly bool) (ExternalSourcesConfig, error) {
	s.externalConfigMu.Lock()
	defer s.externalConfigMu.Unlock()
	prev := DefaultExternalSourcesConfig()
	if s.Store != nil {
		var saved ExternalSourcesConfig
		if err := s.Store.GetSetting(ctx, "rss_external_sources", &saved); err == nil {
			prev = saved
		} else if !store.IsMissingSetting(err) {
			return cfg, fmt.Errorf("读取已保存的外部源配置失败")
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
	cfg.CMSJellyfinURL = strings.TrimRight(strings.TrimSpace(cfg.CMSJellyfinURL), "/")
	cfg.CMSJellyfinAPIKey = strings.TrimSpace(cfg.CMSJellyfinAPIKey)
	if cfg.CMSJellyfinAPIKey == "********" {
		cfg.CMSJellyfinAPIKey = prev.CMSJellyfinAPIKey
	}
	if cfg.CMSJellyfinURL != "" {
		if _, err := validateCustomRSSURL(cfg.CMSJellyfinURL); err != nil {
			return cfg, fmt.Errorf("CMS Jellyfin 地址无效，须为 http:// 或 https:// 开头")
		}
	}
	if cmsOnly {
		cfg.PanSouEnabled, cfg.PanSouURL, cfg.PanSouToken = prev.PanSouEnabled, prev.PanSouURL, prev.PanSouToken
		cfg.CustomFeeds, cfg.TGChannels, cfg.AdBlockWords = prev.CustomFeeds, prev.TGChannels, prev.AdBlockWords
		return s.persistExternalConfig(ctx, cfg)
	}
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

	prevFeedsByID := map[string]CustomRSSFeed{}
	for _, pf := range prev.CustomFeeds {
		if pf.ID != "" {
			prevFeedsByID[strings.ToLower(pf.ID)] = pf
		}
	}
	cleanedFeeds := make([]CustomRSSFeed, 0, len(cfg.CustomFeeds))
	seenFeedID := map[string]bool{}
	for idx, rawFeed := range cfg.CustomFeeds {
		id := strings.ToLower(strings.TrimSpace(rawFeed.ID))
		id = strings.TrimPrefix(id, "rss:")
		name := publicRSSText(rawFeed.Name)
		rawURL := strings.TrimSpace(rawFeed.URL)
		if name == "" && rawURL == "" {
			continue
		}
		if id != "" {
			if prevFeed, ok := prevFeedsByID[id]; ok {
				if rawURL == "" || strings.Contains(rawURL, "********") {
					rawURL = prevFeed.URL
				}
			}
		}
		if rawURL == "" {
			return cfg, fmt.Errorf("第 %d 个自定义 RSS 源缺少链接地址", idx+1)
		}
		// Validate URL template (temporarily replace {query}/{imdbid} placeholders if present).
		testURL := strings.ReplaceAll(rawURL, "{query}", "test")
		testURL = strings.ReplaceAll(testURL, "{imdbid}", "tt0133093")
		if _, err := validateCustomRSSURL(testURL); err != nil {
			return cfg, fmt.Errorf("自定义 RSS 源「%s」地址无效，须为 http:// 或 https:// 开头", nonEmpty(name, fmt.Sprintf("#%d", idx+1)))
		}
		if name == "" {
			if u, uErr := url.Parse(testURL); uErr == nil && u.Host != "" {
				name = u.Host
			} else {
				name = fmt.Sprintf("自定义 RSS #%d", idx+1)
			}
		}
		if id == "" || seenFeedID[id] || hasRSSCredential(id, true) {
			id = "feed-" + randomHexID(4)
		}
		seenFeedID[id] = true
		cleanedFeeds = append(cleanedFeeds, CustomRSSFeed{
			ID:             id,
			Name:           name,
			URL:            rawURL,
			Enabled:        rawFeed.Enabled,
			DefaultEnabled: rawFeed.DefaultEnabled,
			StripTrackers:  rawFeed.StripTrackers,
		})
	}
	cfg.CustomFeeds = cleanedFeeds
	return s.persistExternalConfig(ctx, cfg)
}

func (s *Service) persistExternalConfig(ctx context.Context, cfg ExternalSourcesConfig) (ExternalSourcesConfig, error) {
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

// AllSources returns builtin sources followed by all enabled persistent custom RSS feeds.
func (s *Service) AllSources(ctx context.Context) []SourceMeta {
	out := BuiltinSources()
	ext := s.ExternalConfig(ctx)
	for _, f := range ext.CustomFeeds {
		if !f.Enabled || strings.TrimSpace(f.URL) == "" {
			continue
		}
		supportsSearch := strings.Contains(f.URL, "{query}") || strings.Contains(f.URL, "{imdbid}")
		desc := "常驻自定义 RSS 源（按需本地算纯 InfoHash，不传 Passkey / Tracker）"
		if supportsSearch {
			desc = "常驻自定义 RSS 搜索源（按片名或 IMDb 编号检索）"
		}
		out = append(out, SourceMeta{
			ID:             "rss:" + f.ID,
			Name:           publicRSSText(f.Name),
			Category:       "custom",
			Description:    desc,
			SupportsSearch: supportsSearch,
			DefaultEnabled: f.DefaultEnabled,
		})
	}
	return out
}

func defaultSourceIDsFor(ext ExternalSourcesConfig) []string {
	out := DefaultSourceIDs()
	for _, f := range ext.CustomFeeds {
		if f.Enabled && f.DefaultEnabled && strings.TrimSpace(f.URL) != "" {
			out = append(out, "rss:"+f.ID)
		}
	}
	return out
}

func hasPersistentRSSSource(sources []string) bool {
	for _, id := range sources {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(id)), "rss:") {
			return true
		}
	}
	return false
}

func (s *Service) rememberTorrentURL(key, rawURL string, stripTrackers bool) {
	if key == "" || rawURL == "" {
		return
	}
	now := time.Now()
	s.torrentCacheMu.Lock()
	defer s.torrentCacheMu.Unlock()
	if s.torrentURLCache == nil {
		s.torrentURLCache = map[string]cachedTorrentRef{}
	}
	if len(s.torrentURLCache) > 2000 && now.Sub(s.torrentLastSweep) >= time.Minute {
		s.torrentLastSweep = now
		for k, v := range s.torrentURLCache {
			if now.Sub(v.SeenAt) > 4*time.Hour {
				delete(s.torrentURLCache, k)
			}
		}
	}
	s.torrentURLCache[key] = cachedTorrentRef{URL: rawURL, StripTrackers: stripTrackers, SeenAt: now}
}

func (s *Service) lookupTorrentURL(key string) (cachedTorrentRef, bool) {
	s.torrentCacheMu.RLock()
	defer s.torrentCacheMu.RUnlock()
	if s.torrentURLCache == nil {
		return cachedTorrentRef{}, false
	}
	ref, ok := s.torrentURLCache[key]
	if !ok || time.Since(ref.SeenAt) > 6*time.Hour {
		return cachedTorrentRef{}, false
	}
	return ref, true
}

func (s *Service) lookupResolvedTorrentHash(ctx context.Context, deferredKey string) string {
	k := strings.ToLower(strings.TrimSpace(deferredKey))
	if !strings.HasPrefix(k, "torrent:") {
		return ""
	}
	s.torrentCacheMu.RLock()
	if s.resolvedLoaded {
		h := s.resolvedHashes[k]
		s.torrentCacheMu.RUnlock()
		return h
	}
	s.torrentCacheMu.RUnlock()

	s.torrentCacheMu.Lock()
	defer s.torrentCacheMu.Unlock()
	if !s.resolvedLoaded {
		s.resolvedHashes = map[string]string{}
		if s.Store != nil {
			var saved map[string]string
			if err := s.Store.GetSetting(ctx, "rss_torrent_hashes", &saved); err == nil && saved != nil {
				for sk, sv := range saved {
					if ch := CanonicalInfoHash(sv); ch != "" {
						s.resolvedHashes[strings.ToLower(sk)] = ch
					}
				}
			}
		}
		s.resolvedLoaded = true
	}
	return s.resolvedHashes[k]
}

func (s *Service) saveResolvedTorrentHash(ctx context.Context, deferredKey, infoHash string) {
	k := strings.ToLower(strings.TrimSpace(deferredKey))
	h := CanonicalInfoHash(infoHash)
	if !strings.HasPrefix(k, "torrent:") || h == "" {
		return
	}
	// Ensure existing persisted map is loaded before writing back.
	_ = s.lookupResolvedTorrentHash(ctx, k)
	s.torrentPersistMu.Lock()
	defer s.torrentPersistMu.Unlock()
	s.torrentCacheMu.Lock()
	if s.resolvedHashes == nil {
		s.resolvedHashes = map[string]string{}
	}
	if s.resolvedHashes[k] == h {
		s.torrentCacheMu.Unlock()
		return
	}
	// Cap persisted cache size to keep settings compact.
	if len(s.resolvedHashes) >= 2000 {
		for oldK := range s.resolvedHashes {
			delete(s.resolvedHashes, oldK)
			if len(s.resolvedHashes) < 1600 {
				break
			}
		}
	}
	s.resolvedHashes[k] = h
	if s.Store == nil {
		s.torrentCacheMu.Unlock()
		return
	}
	snapshot := maps.Clone(s.resolvedHashes)
	s.torrentCacheMu.Unlock()
	_ = s.Store.PutSetting(ctx, "rss_torrent_hashes", snapshot)
}

func (s *Service) resolveDeferredTorrent(ctx context.Context, item *SearchItem) error {
	if item == nil {
		return fmt.Errorf("条目为空")
	}
	deferredKey := strings.ToLower(strings.TrimSpace(item.InfoHash))
	if cached := s.lookupResolvedTorrentHash(ctx, deferredKey); cached != "" {
		if targetURL := strings.TrimSpace(item.TorrentURL); targetURL != "" {
			s.rememberResolvedTorrentURL(ctx, cached, targetURL)
		} else if ref, ok := s.lookupTorrentURL(deferredKey); ok && strings.TrimSpace(ref.URL) != "" {
			s.rememberResolvedTorrentURL(ctx, cached, ref.URL)
		}
		item.InfoHash = cached
		item.Magnet = buildMagnet(cached, item.Title)
		item.DeferredTorrent = false
		return nil
	}
	targetURL := strings.TrimSpace(item.TorrentURL)
	if targetURL == "" {
		if ref, ok := s.lookupTorrentURL(deferredKey); ok {
			targetURL = ref.URL
		}
	}
	if targetURL == "" {
		return fmt.Errorf("种子临时缓存已过期，请重新搜索后再提交")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := s.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	raw, err := fetchTorrentBytes(reqCtx, client, targetURL)
	if err != nil {
		return err
	}
	hash, totalSize, private, err := ParseTorrentInfoHash(raw)
	if err != nil {
		return fmt.Errorf("解析 PT 种子 InfoHash 失败: %w", err)
	}
	s.saveResolvedTorrentHash(ctx, deferredKey, hash)
	s.rememberResolvedTorrentURL(ctx, hash, targetURL)
	// Always construct a clean, trackerless, passkey-free magnet URI.
	item.InfoHash = hash
	item.Magnet = buildMagnet(hash, item.Title)
	item.DeferredTorrent = false
	item.IsPrivateTorrent = item.IsPrivateTorrent || private
	if item.SizeBytes == 0 && totalSize > 0 {
		item.SizeBytes = totalSize
	}
	return nil
}

func (s *Service) rememberResolvedTorrentURL(ctx context.Context, infoHash, rawURL string) {
	infoHash = strings.ToLower(strings.TrimSpace(infoHash))
	rawURL = strings.TrimSpace(rawURL)
	if infoHash == "" || rawURL == "" {
		return
	}
	s.rememberTorrentURL(infoHash, rawURL, true)
	s.persistResolvedTorrentURLs(ctx, []string{infoHash})
}

// Persist at most one encrypted snapshot per search, not one per Jackett row.
// Serialize writers so an older snapshot can never overwrite a newer one.
// The full set remains available in memory, including without SQLite.
func (s *Service) persistResolvedTorrentURLs(ctx context.Context, hashes []string) {
	if s.Store == nil || len(hashes) == 0 {
		return
	}
	s.torrentPersistMu.Lock()
	defer s.torrentPersistMu.Unlock()
	s.ensureResolvedTorrentURLsLoaded(ctx)
	s.torrentCacheMu.Lock()
	if s.resolvedTorrentURLs == nil {
		s.resolvedTorrentURLs = map[string]string{}
	}
	const maxSaved = 400
	changed := false
	for _, h := range hashes[:min(maxSaved, len(hashes))] {
		if rawURL := s.torrentURLCache[h].URL; rawURL != "" && s.resolvedTorrentURLs[h] != rawURL {
			s.resolvedTorrentURLs[h] = rawURL
			changed = true
		}
	}
	if !changed {
		s.torrentCacheMu.Unlock()
		return
	}
	if len(s.resolvedTorrentURLs) > maxSaved {
		// Keep this search's URLs first, then fill spare slots from older searches.
		trimmed := make(map[string]string, maxSaved)
		for _, h := range hashes[:min(maxSaved, len(hashes))] {
			trimmed[h] = s.resolvedTorrentURLs[h]
		}
		for h, rawURL := range s.resolvedTorrentURLs {
			if len(trimmed) >= maxSaved {
				break
			}
			trimmed[h] = rawURL
		}
		s.resolvedTorrentURLs = trimmed
	}
	snapshot := maps.Clone(s.resolvedTorrentURLs)
	s.torrentCacheMu.Unlock()
	_ = s.Store.PutSetting(ctx, "rss_qb_torrent_urls", snapshot)
}

func (s *Service) ensureResolvedTorrentURLsLoaded(ctx context.Context) {
	s.torrentCacheMu.RLock()
	loaded := s.resolvedTorrentURLs != nil
	s.torrentCacheMu.RUnlock()
	if loaded {
		return
	}
	loadedMap := map[string]string{}
	if s.Store != nil {
		_ = s.Store.GetSetting(ctx, "rss_qb_torrent_urls", &loadedMap)
	}
	s.torrentCacheMu.Lock()
	if s.resolvedTorrentURLs == nil {
		s.resolvedTorrentURLs = loadedMap
	}
	s.torrentCacheMu.Unlock()
}

func (s *Service) lookupResolvedTorrentURL(ctx context.Context, infoHash string) string {
	infoHash = strings.ToLower(strings.TrimSpace(infoHash))
	if infoHash == "" {
		return ""
	}
	if ref, ok := s.lookupTorrentURL(infoHash); ok {
		return ref.URL
	}
	s.ensureResolvedTorrentURLsLoaded(ctx)
	s.torrentCacheMu.RLock()
	defer s.torrentCacheMu.RUnlock()
	if s.resolvedTorrentURLs == nil {
		return ""
	}
	return s.resolvedTorrentURLs[infoHash]
}

func safeTorrentFilename(title, hash string) string {
	name := strings.TrimSpace(title)
	if name == "" {
		name = hash
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		if b.Len() >= 80 {
			break
		}
	}
	cleaned := strings.Trim(b.String(), "_.")
	if cleaned == "" {
		cleaned = "task"
	}
	return cleaned + ".torrent"
}

const (
	customFeedCacheFreshTTL = 3 * time.Minute
	customFeedCacheStaleTTL = 30 * time.Minute
)

// fetchCustomFeedXMLCached fetches a custom/PT RSS feed with a 3-minute fresh in-memory cache
// (avoiding PT HTTP 429 rate limits on repeated searches/tests) and serves stale XML up to 30 minutes
// if the upstream site returns HTTP 429.
func (s *Service) fetchCustomFeedXMLCached(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	s.feedCacheMu.RLock()
	cached, hasCached := s.customFeedCache[rawURL]
	s.feedCacheMu.RUnlock()
	if hasCached && time.Since(cached.FetchedAt) < customFeedCacheFreshTTL {
		return cached.Body, nil
	}
	body, err := fetchFeedURL(ctx, client, rawURL)
	if err != nil {
		if hasCached && isFeedRateLimited(err) && time.Since(cached.FetchedAt) < customFeedCacheStaleTTL {
			return cached.Body, nil
		}
		return nil, err
	}
	s.feedCacheMu.Lock()
	if s.customFeedCache == nil {
		s.customFeedCache = map[string]cachedFeedXML{}
	}
	if len(s.customFeedCache) > 100 {
		for k, v := range s.customFeedCache {
			if time.Since(v.FetchedAt) > customFeedCacheStaleTTL {
				delete(s.customFeedCache, k)
			}
		}
	}
	s.customFeedCache[rawURL] = cachedFeedXML{Body: body, FetchedAt: time.Now()}
	s.feedCacheMu.Unlock()
	return body, nil
}

// CheckCustomFeed tests fetching and parsing a persistent custom RSS URL (or a saved feed by ID)
// without leaking any passkey or downloading any .torrent files.
func (s *Service) CheckCustomFeed(ctx context.Context, feedID, rawURL string, stripTrackers bool) CustomFeedHealth {
	started := time.Now()
	ext := s.ExternalConfig(ctx)
	cleanID := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(feedID), "rss:"))
	targetURL := strings.TrimSpace(rawURL)
	name := ""
	if cleanID != "" {
		for _, f := range ext.CustomFeeds {
			if strings.ToLower(f.ID) == cleanID {
				name = publicRSSText(f.Name)
				if targetURL == "" || strings.Contains(targetURL, "********") {
					targetURL = f.URL
				}
				break
			}
		}
	}
	if targetURL == "" {
		return CustomFeedHealth{OK: false, ID: cleanID, Name: name, Error: "请先填写自定义 RSS 链接"}
	}
	fetchTarget := strings.ReplaceAll(targetURL, "{query}", "")
	fetchTarget = strings.ReplaceAll(fetchTarget, "{imdbid}", "")
	if _, err := validateCustomRSSURL(fetchTarget); err != nil {
		return CustomFeedHealth{OK: false, ID: cleanID, Name: name, Error: err.Error()}
	}
	maskedURL, _ := MaskRSSURL(targetURL)
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := s.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	body, err := s.fetchCustomFeedXMLCached(reqCtx, client, fetchTarget)
	elapsed := time.Since(started).Milliseconds()
	if err != nil {
		return CustomFeedHealth{OK: false, ID: cleanID, Name: name, URL: maskedURL, ElapsedMs: elapsed, Error: err.Error()}
	}
	items, err := parseFeedXMLWithOptions("rss:"+nonEmpty(cleanID, "probe"), nonEmpty(name, "自定义 RSS"), body, stripTrackers)
	if err != nil {
		return CustomFeedHealth{OK: false, ID: cleanID, Name: name, URL: maskedURL, ElapsedMs: elapsed, Error: err.Error()}
	}
	directCnt, deferredCnt := 0, 0
	samples := make([]string, 0, 3)
	for _, it := range items {
		if it.TorrentURL != "" && it.Magnet == "" {
			deferredCnt++
		} else {
			directCnt++
		}
		if len(samples) < 3 {
			samples = append(samples, it.Title)
		}
	}
	return CustomFeedHealth{
		OK:              true,
		ID:              cleanID,
		Name:            name,
		URL:             maskedURL,
		Count:           len(items),
		DirectHashCount: directCnt,
		DeferredCount:   deferredCnt,
		ElapsedMs:       elapsed,
		SampleTitles:    samples,
	}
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
	Query              string   `json:"query"`
	MediaTitle         string   `json:"media_title,omitempty"` // Selected work, independent of the editable feed query.
	MediaAliases       []string `json:"media_aliases,omitempty"`
	Sources            []string `json:"sources"`
	CustomURL          string   `json:"custom_url"`
	IncludeKeywords    []string `json:"include_keywords"`
	ExcludeKeywords    []string `json:"exclude_keywords"`
	Groups             []string `json:"groups"`
	MinResolution      int      `json:"min_resolution"`
	ExcludeBatch       bool     `json:"exclude_batch"`
	IncludeRegex       string   `json:"include_regex"`
	ExcludeRegex       string   `json:"exclude_regex"`
	TMDBKind           string   `json:"tmdb_kind"`
	TMDBID             int64    `json:"tmdb_id"`
	ExpectedYear       int      `json:"expected_year,omitempty"`
	IMDbID             string   `json:"imdb_id,omitempty"`
	OriginalTitle      string   `json:"original_title,omitempty"`
	StrictYear         bool     `json:"strict_year,omitempty"`
	SourceSeason       int      `json:"source_season"`
	Season             int      `json:"season"`
	EpisodeOffset      int      `json:"episode_offset"`
	SkipInLibrary      bool     `json:"skip_in_library"`
	AllowUpgrade       bool     `json:"allow_upgrade"`
	SkipWatchedUpgrade *bool    `json:"skip_watched_upgrade,omitempty"`
	AutoMatchTMDB      bool     `json:"auto_match_tmdb,omitempty"`
	SubscriptionID     string   `json:"subscription_id,omitempty"`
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
	TMDBCandidates []tmdb.Candidate   `json:"tmdb_candidates,omitempty"`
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
	DeliveryTarget  string   `json:"delivery_target"` // "115" (default) | "both" | "cms"
	IntervalMinutes int      `json:"interval_minutes"`
	SmartSchedule   *bool    `json:"smart_schedule"`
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

type searchTMDBMeta struct {
	query         string
	matched       *tmdb.Candidate
	candidates    []tmdb.Candidate
	details       *tmdb.Details
	originalTitle string
	imdbID        string
}

// Resolve identity once before starting any feed workers. Both the optional
// search and its detail lookup share a deadline; ordinary feeds still run if
// TMDB is slow or unavailable. Explicit request metadata takes precedence.
func (s *Service) resolveSearchTMDB(ctx context.Context, req SearchRequest, spec *FilterSpec) searchTMDBMeta {
	meta := searchTMDBMeta{
		query:         strings.TrimSpace(req.Query),
		originalTitle: strings.TrimSpace(req.OriginalTitle),
		imdbID:        strings.TrimSpace(req.IMDbID),
	}
	autoMatch := spec.TMDBID == 0 && req.AutoMatchTMDB && meta.query != ""
	if autoMatch {
		base, year := splitMediaYear(meta.query)
		meta.query = base
		if spec.ExpectedYear <= 0 {
			spec.ExpectedYear = year
		}
	}
	if s.TMDB == nil {
		return meta
	}
	tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if autoMatch {
		inferred := ""
		if spec.Season > 0 || spec.SourceSeason > 0 {
			inferred = "tv"
		}
		cands, err := s.TMDB.Search(tCtx, meta.query)
		if err != nil {
			return meta
		}
		meta.matched = pickBestTMDBCandidate(cands, req.Query, spec.TMDBKind, inferred, spec.ExpectedYear)
		if meta.matched == nil {
			return meta
		}
		spec.TMDBKind, spec.TMDBID = meta.matched.Kind, meta.matched.ID
		if spec.ExpectedYear <= 0 {
			meta.candidates = tmdbAlternatives(cands, meta.matched, meta.query)
		}
	}
	needDetails := autoMatch || meta.imdbID == "" || meta.originalTitle == "" || spec.ExpectedYear <= 0 || spec.TMDBKind == ""
	if spec.TMDBID > 0 && needDetails {
		if det, err := s.mediaDetails(tCtx, spec.TMDBKind, spec.TMDBID); err == nil && det != nil {
			// An undated search hit may turn out to be an older film. Don't
			// send its IMDb ID to any feeds or attribute its library status.
			if autoMatch && spec.TMDBKind == "movie" && spec.yearMismatch(det.Year) {
				spec.TMDBID, meta.matched = 0, nil
				return meta
			}
			meta.details = det
			spec.TMDBKind = nonEmpty(spec.TMDBKind, det.Kind)
			meta.originalTitle = nonEmpty(meta.originalTitle, strings.TrimSpace(det.OriginalTitle))
			meta.imdbID = nonEmpty(meta.imdbID, strings.TrimSpace(det.IMDbID))
			if spec.ExpectedYear <= 0 {
				spec.ExpectedYear = det.Year
			}
		}
	}
	if meta.matched != nil {
		meta.originalTitle = nonEmpty(meta.originalTitle, strings.TrimSpace(meta.matched.OriginalTitle))
		if spec.ExpectedYear <= 0 {
			spec.ExpectedYear = meta.matched.Year
		}
	}
	return meta
}

func largerReported[T int | float64](a, b *T) *T {
	if a == nil || (b != nil && *b > *a) {
		return b
	}
	return a
}

// A zero count or a freeleech factor is a real report, not missing metadata.
func (it *SearchItem) mergeFeedMetadata(raw RawFeedItem) {
	betterDeal := raw.DownloadVolumeFactor != nil &&
		(it.DownloadVolumeFactor == nil || *raw.DownloadVolumeFactor < *it.DownloadVolumeFactor)
	if raw.TorrentURL != "" && (it.TorrentURL == "" || betterDeal) {
		// Keep the actual download and the post in sync with the promotion.
		it.TorrentURL = raw.TorrentURL
		it.Indexer = nonEmpty(raw.Indexer, it.Indexer)
		it.DetailURL = nonEmpty(raw.DetailURL, it.DetailURL)
	}
	it.Subtitle = nonEmpty(it.Subtitle, raw.Subtitle)
	it.Indexer = nonEmpty(it.Indexer, raw.Indexer)
	it.DetailURL = nonEmpty(it.DetailURL, raw.DetailURL)
	it.CanInspectFiles = it.CanInspectFiles || raw.CanInspectFiles
	it.IsPrivateTorrent = it.IsPrivateTorrent || raw.IsPrivateTorrent
	it.Seeders = largerReported(it.Seeders, raw.Seeders)
	it.Peers = largerReported(it.Peers, raw.Peers)
	if !raw.leechersInferred {
		it.Leechers = largerReported(it.Leechers, raw.Leechers)
	}
	it.Grabs = largerReported(it.Grabs, raw.Grabs)
	it.UploadVolumeFactor = largerReported(it.UploadVolumeFactor, raw.UploadVolumeFactor)
	if betterDeal {
		it.DownloadVolumeFactor = raw.DownloadVolumeFactor
	}
}

func (s *Service) Search(ctx context.Context, req SearchRequest) (*SearchResult, error) {
	customURL := strings.TrimSpace(req.CustomURL)
	if strings.Contains(customURL, "********") {
		// The subscription editor sends the masked URL back for a test search.
		// Only reuse the exact saved address; never splice a key into a new URL.
		var saved string
		if id := strings.TrimSpace(req.SubscriptionID); id != "" && s.Store != nil {
			if sub, err := s.Store.GetRSSSubscription(ctx, id); err == nil {
				if masked, sensitive := MaskRSSURL(sub.CustomURL); sensitive && masked == customURL {
					saved = sub.CustomURL
				}
			}
		}
		if saved == "" {
			return nil, fmt.Errorf("专用 RSS 地址已脱敏，请重新填写完整链接")
		}
		customURL = saved
	}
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
	extCfg := s.ExternalConfig(ctx)
	if len(sources) == 0 && customURL == "" {
		sources = defaultSourceIDsFor(extCfg)
	}

	skipWatched := true
	if req.SkipWatchedUpgrade != nil {
		skipWatched = *req.SkipWatchedUpgrade
	}
	cf, err := compileFilter(FilterSpec{
		IncludeKeywords:    req.IncludeKeywords,
		ExcludeKeywords:    req.ExcludeKeywords,
		Groups:             req.Groups,
		MinResolution:      req.MinResolution,
		ExcludeBatch:       req.ExcludeBatch,
		IncludeRegex:       req.IncludeRegex,
		ExcludeRegex:       req.ExcludeRegex,
		TMDBKind:           mediaKind(req.TMDBKind),
		TMDBID:             req.TMDBID,
		ExpectedYear:       req.ExpectedYear,
		StrictYear:         req.StrictYear,
		SourceSeason:       req.SourceSeason,
		Season:             req.Season,
		EpisodeOffset:      req.EpisodeOffset,
		SkipInLibrary:      req.SkipInLibrary,
		AllowUpgrade:       req.AllowUpgrade,
		SkipWatchedUpgrade: skipWatched,
	})
	if err != nil {
		return nil, err
	}
	spec := &cf.spec
	meta := s.resolveSearchTMDB(ctx, req, spec)
	work := newWorkMatcher(req, spec, meta)
	query := meta.query

	customFeedByID := map[string]CustomRSSFeed{}
	for _, f := range extCfg.CustomFeeds {
		if f.ID != "" {
			customFeedByID[strings.ToLower(f.ID)] = f
		}
	}

	// Enrich custom/Torznab search with TMDB bilingual titles (e.g. "塔尔萨之王" + "Tulsa King")
	// and IMDb ID when bound to TMDB so English-only PT releases match Chinese searches cleanly.
	matchTerms := []string{}
	addMatchTerm := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		norm := normalizeLocalMatchText(s)
		if norm == "" {
			return
		}
		for _, prev := range matchTerms {
			if normalizeLocalMatchText(prev) == norm {
				return
			}
		}
		matchTerms = append(matchTerms, s)
	}
	addMatchTerm(query)
	addMatchTerm(meta.originalTitle)
	if meta.details != nil {
		addMatchTerm(meta.details.Title)
	} else if meta.matched != nil {
		addMatchTerm(meta.matched.Title)
	}
	addMatchTerm(meta.imdbID)

	type fetchJob struct {
		kind          string // rss | pansou | tg
		id            string
		label         string
		urls          []string
		tgChannel     string
		localQuery    bool
		stripTrackers bool
		mergeAllURLs  bool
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
		if strings.HasPrefix(id, "rss:") {
			feedID := strings.TrimPrefix(id, "rss:")
			feed, ok := customFeedByID[feedID]
			if !ok || !feed.Enabled || strings.TrimSpace(feed.URL) == "" {
				continue
			}
			feedURL := feed.URL
			localQ := query != ""
			var feedURLs []string
			mergeAll := false
			if strings.Contains(feedURL, "{imdbid}") && meta.imdbID != "" {
				u := strings.ReplaceAll(feedURL, "{imdbid}", url.QueryEscape(meta.imdbID))
				u = strings.ReplaceAll(u, "{query}", url.QueryEscape(nonEmpty(meta.originalTitle, query)))
				feedURLs = append(feedURLs, u)
				localQ = false
			} else if strings.Contains(feedURL, "{query}") {
				seenU := map[string]bool{}
				for _, term := range matchTerms {
					u := strings.ReplaceAll(feedURL, "{query}", url.QueryEscape(term))
					u = strings.ReplaceAll(u, "{imdbid}", url.QueryEscape(meta.imdbID))
					if !seenU[u] {
						seenU[u] = true
						feedURLs = append(feedURLs, u)
					}
					if len(feedURLs) >= 2 {
						break
					}
				}
				if len(feedURLs) == 0 {
					u := strings.ReplaceAll(feedURL, "{query}", "")
					u = strings.ReplaceAll(u, "{imdbid}", "")
					feedURLs = append(feedURLs, u)
				}
				localQ = false
				mergeAll = len(feedURLs) > 1
			} else if !strings.Contains(feedURL, "{imdbid}") {
				feedURLs = []string{feedURL}
			}
			jobs = append(jobs, fetchJob{
				kind:          "rss",
				id:            "rss:" + feed.ID,
				label:         publicRSSText(feed.Name),
				urls:          feedURLs,
				localQuery:    localQ,
				stripTrackers: feed.StripTrackers,
				mergeAllURLs:  mergeAll,
			})
			continue
		}
		urls, localQ := buildSourceURLs(id, query)
		if len(urls) == 0 {
			continue
		}
		jobs = append(jobs, fetchJob{kind: "rss", id: id, label: sourceName(id), urls: urls, localQuery: localQ})
	}
	if customURL != "" {
		jobs = append(jobs, fetchJob{kind: "rss", id: "custom", label: "自定义 RSS", urls: []string{customURL}, localQuery: query != "", stripTrackers: true})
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
					results[idx] = fetchOut{status: SourceStatus{ID: fj.id, Name: fj.label, OK: false, ElapsedMs: elapsed, Error: RedactURLInError(err, extCfg.PanSouURL).Error()}}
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
					results[idx] = fetchOut{status: SourceStatus{ID: fj.id, Name: fj.label, OK: false, ElapsedMs: elapsed, Error: RedactURLInError(err, "").Error()}}
					return
				}
				results[idx] = fetchOut{status: SourceStatus{ID: fj.id, Name: fj.label, OK: true, Count: len(parsed), ElapsedMs: elapsed}, items: parsed}
				return
			}

			if len(fj.urls) == 0 {
				// An IMDb-only template must never become a literal or unbounded query.
				results[idx].status = SourceStatus{ID: fj.id, Name: fj.label, Error: "缺少 IMDb 编号，已跳过该源"}
				return
			}
			var parsed []RawFeedItem
			var lastErr error
			useCustomCache := strings.HasPrefix(fj.id, "rss:") || fj.id == "custom"
			fetchTimeout := 12 * time.Second
			if useCustomCache {
				fetchTimeout = 25 * time.Second
			}
			succeeded := 0
			for _, u := range fj.urls {
				reqCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
				var data []byte
				var err error
				if useCustomCache {
					data, err = s.fetchCustomFeedXMLCached(reqCtx, s.HTTP, u)
				} else {
					data, err = fetchFeedURL(reqCtx, s.HTTP, u)
				}
				cancel()
				if err != nil {
					lastErr = err
					continue
				}
				batch, pErr := parseFeedXMLWithOptions(fj.id, fj.label, data, fj.stripTrackers)
				if pErr != nil {
					lastErr = pErr
					continue
				}
				succeeded++
				parsed = append(parsed, batch...)
				if !fj.mergeAllURLs {
					lastErr = nil
					break
				}
			}
			elapsed := time.Since(started).Milliseconds()
			if succeeded == 0 && lastErr != nil {
				results[idx] = fetchOut{
					status: SourceStatus{ID: fj.id, Name: fj.label, OK: false, ElapsedMs: elapsed, Error: lastErr.Error()},
				}
				return
			}
			if fj.localQuery && len(matchTerms) > 0 {
				filtered := parsed[:0]
				for _, it := range parsed {
					hay := it.Title
					if it.SearchText != "" {
						hay += " " + it.SearchText
					}
					if matchesAnyLocalTerm(hay, matchTerms) || (work != nil && work.match(&it).reason() == "") {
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
	wg.Wait()

	// Deduplicate across sources by canonical key (40-hex infoHash for magnets, "115:<id>" for 115 shares).
	byHash := map[string]*SearchItem{}
	order := []string{}
	sourceStatuses := make([]SourceStatus, 0, len(results))
	for _, r := range results {
		sourceStatuses = append(sourceStatuses, r.status)
		for _, raw := range r.items {
			// Resolve aliases before deduplication, but register only the winning
			// download after all feeds have completed. Worker order is irrelevant.
			if raw.TorrentURL != "" && strings.HasPrefix(raw.InfoHash, "torrent:") {
				if h := s.lookupResolvedTorrentHash(ctx, raw.InfoHash); h != "" {
					raw.InfoHash, raw.Magnet = h, buildMagnet(h, raw.Title)
				}
			}
			if raw.SourceID == "pansou" || strings.HasPrefix(raw.SourceID, "tg:") {
				// Non-XML sources can also carry reposted Jackett links in a note.
				raw.Title = publicRSSText(raw.Title)
				raw.SourceName = publicRSSText(raw.SourceName)
				if raw.SizeBytes == 0 {
					raw.SizeBytes = feedSizeFromText(raw.Title)
				}
			}
			kind := raw.Kind
			if kind == "" {
				kind = "magnet"
			}
			match := work.match(&raw)
			existing, ok := byHash[raw.InfoHash]
			if !ok {
				it := &SearchItem{
					work:         match,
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
				it.mergeFeedMetadata(raw)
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
			if existing.work == workUnconfirmed && match.reason() == "" {
				existing.Title, existing.Subtitle = raw.Title, raw.Subtitle
				existing.Parsed = ParseRelease(raw.Title, req.Season, req.EpisodeOffset)
			}
			existing.work = max(existing.work, match)
			existing.mergeFeedMetadata(raw)
			// A yearless alias of the same hash must not hide a dated remake.
			// For strict checks, conflicting years are grounds to skip the hash.
			if spec.ExpectedYear > 0 && spec.TMDBKind == "movie" && existing.Title != raw.Title && match.reason() == "" {
				year := detectReleaseYear(raw.Title)
				if year > 0 && (existing.Parsed.DetectedYear == 0 || (spec.StrictYear && spec.yearMismatch(year))) {
					existing.Title = raw.Title
					existing.Parsed = ParseRelease(raw.Title, req.Season, req.EpisodeOffset)
				}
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
			if !existing.IsPrivateTorrent && strings.Contains(raw.Magnet, "&tr=") && !strings.Contains(existing.Magnet, "&tr=") {
				existing.Magnet = raw.Magnet
			}
		}
	}

	// The best subtitle or the .torrent may come from a later source. Resolve
	// both before season-pack detection, auto-alignment and library filtering.
	var resolvedURLs []string
	for _, h := range order {
		it := byHash[h]
		enrichParsedFromSubtitle(&it.Parsed, it.Subtitle, req.Season, req.EpisodeOffset)
		if it.Leechers == nil {
			it.Leechers = inferredLeechers(it.Peers, it.Seeders)
		}
		switch {
		case it.Kind == "share115":
			it.CanInspectFiles = it.ShareURL != ""
		case it.TorrentURL != "":
			s.rememberTorrentURL(h, it.TorrentURL, true)
			it.CanInspectFiles = true
			it.DeferredTorrent = strings.HasPrefix(h, "torrent:")
			if !it.DeferredTorrent {
				resolvedURLs = append(resolvedURLs, h)
				it.TorrentURL = ""
			}
		case it.Kind == "magnet" && CanonicalInfoHash(h) != "":
			it.CanInspectFiles = s.lookupResolvedTorrentURL(ctx, h) != ""
		}
		if it.IsPrivateTorrent && it.Magnet != "" {
			it.Magnet = buildMagnet(h, it.Title)
		}
	}
	s.persistResolvedTorrentURLs(ctx, resolvedURLs)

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
	// Reuse pre-fetch details for season packs and episode alignment.
	if libIdx != nil && libIdx.Kind == "tv" && len(libIdx.Episodes) > 0 && s.TMDB != nil {
		hasSeasonPack := false
		for _, h := range order {
			if byHash[h].work.reason() == "" && byHash[h].Parsed.IsSeasonPack {
				hasSeasonPack = true
				break
			}
		}
		if hasSeasonPack {
			if meta.details == nil {
				tCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				meta.details, _ = s.TMDB.Details(tCtx, "tv", spec.TMDBID)
				cancel()
			}
			if meta.details != nil && len(meta.details.Seasons) > 0 {
				libIdx.SeasonTotals = make(map[int]int, len(meta.details.Seasons))
				for _, sd := range meta.details.Seasons {
					if sd.Number > 0 && sd.EpisodeCount > 0 {
						libIdx.SeasonTotals[sd.Number] = sd.EpisodeCount
					}
				}
			}
		}
	}
	// Automatic TMDB air-date season/episode alignment when manual Season/Offset are unset (0).
	var autoAlign []AutoAlignMapping
	var tmdbSeasons []int
	if spec.TMDBKind == "tv" && spec.TMDBID > 0 && spec.Season == 0 && spec.EpisodeOffset == 0 && s.TMDB != nil {
		ptrList := make([]*SearchItem, 0, len(order))
		for _, h := range order {
			if it := byHash[h]; it.work.reason() == "" {
				ptrList = append(ptrList, it)
			}
		}
		if meta.details != nil {
			autoAlign, tmdbSeasons = alignWithTMDBDetails(ctx, s.TMDB, spec.TMDBID, meta.details, ptrList)
		} else {
			autoAlign, tmdbSeasons = autoAlignItemsWithTMDB(ctx, s.TMDB, spec.TMDBID, ptrList)
		}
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
	// Self-heal interactive search: if a hash is still marked queued/downloading in rss_items
	// but was already removed from 115 offline (e.g. deleted in 115 app/web or before sync),
	// release it immediately so the user can see and re-download it (e.g. via qBittorrent).
	if strings.TrimSpace(req.SubscriptionID) == "" && len(seenHashes) > 0 {
		hasPending := false
		for _, st := range seenHashes {
			if st == "downloading" || st == "queued" {
				hasPending = true
				break
			}
		}
		if hasPending {
			if liveHashes, ok := s.liveOfflineHashes(ctx); ok {
				stale := make([]string, 0)
				for h, st := range seenHashes {
					if (st == "downloading" || st == "queued") && !strings.HasPrefix(h, "115:") {
						if _, active := liveHashes[h]; !active {
							delete(seenHashes, h)
							stale = append(stale, h)
						}
					}
				}
				if len(stale) > 0 && s.Store != nil {
					_, _ = s.Store.DeletePendingRSSItemsByHashes(ctx, stale)
				}
			}
		}
	}

	items := make([]SearchItem, 0, len(order))
	groupFreq := map[string]int{}
	stats := SearchStats{}
	for _, h := range order {
		it := byHash[h]
		cf.evaluate(it, libIdx, seenHashes, seenEpisodes, failedEpisodes, &s.shareCache)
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

	// Keep older adaptations at the bottom, even if they were just re-uploaded.
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.YearMismatch != b.YearMismatch {
			return !a.YearMismatch
		}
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
		Items:          items,
		Groups:         groups,
		Stats:          stats,
		SourceResults:  sourceStatuses,
		MatchedTMDB:    meta.matched,
		TMDBCandidates: meta.candidates,
		AutoAlign:      autoAlign,
		TMDBSeasons:    tmdbSeasons,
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
	extCfg := s.ExternalConfig(ctx)
	sources := cleanSlice(req.Sources)
	if len(sources) == 0 && customURL == "" {
		sources = defaultSourceIDsFor(extCfg)
	}
	if query == "" && customURL == "" && !hasPersistentRSSSource(sources) {
		return nil, nil, fmt.Errorf("请输入追更关键字、选择常驻自定义 RSS 源或填写自定义 RSS 链接")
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
	smartSchedule := true
	if req.SmartSchedule != nil {
		smartSchedule = *req.SmartSchedule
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
		var feedNames []string
		for _, id := range sources {
			if strings.HasPrefix(strings.ToLower(id), "rss:") {
				fid := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(id), "rss:"))
				for _, f := range extCfg.CustomFeeds {
					if strings.ToLower(f.ID) == fid && strings.TrimSpace(f.Name) != "" {
						feedNames = append(feedNames, f.Name)
						break
					}
				}
			}
		}
		if len(feedNames) > 0 {
			name = strings.Join(feedNames, " + ")
		} else {
			name = "自定义 RSS 追更"
		}
	}

	deliveryTarget := strings.ToLower(strings.TrimSpace(req.DeliveryTarget))
	if deliveryTarget == "" {
		deliveryTarget = "115"
	}
	if deliveryTarget != "115" && deliveryTarget != "both" && deliveryTarget != "cms" {
		return nil, nil, fmt.Errorf("入库目标仅支持 115、both 或 cms")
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
		SmartSchedule:   smartSchedule,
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
		_ = s.Store.UpdateRSSCheckResult(ctx, sub)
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
		_ = s.Store.UpdateRSSCheckResult(ctx, sub)
		return &CheckSummary{Subscription: sub, Error: err.Error()}, err
	}

	selectedSet := map[string]bool{}
	for _, h := range selectedHashes {
		hTrim := strings.ToLower(strings.TrimSpace(h))
		if strings.HasPrefix(hTrim, "115:") || strings.HasPrefix(hTrim, "ed2k:") || strings.HasPrefix(hTrim, "torrent:") {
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
	if seedMode == "download_all" && sub.ExcludeBatch && sub.TMDBKind != "movie" {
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

	sub.LastNewCount = sum.Submitted
	if sum.Submitted > 0 {
		targetLabel := submissionTarget(sub, sum.Items)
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
	_ = s.Store.UpdateRSSCheckResult(ctx, sub)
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
		_ = s.Store.UpdateRSSCheckResult(ctx, sub)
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

	sub.LastNewCount = sum.Submitted
	switch {
	case sum.Submitted > 0:
		targetLabel := submissionTarget(sub, sum.Items)
		sub.LastStatus = "updated"
		if sum.Failed > 0 {
			sub.LastMessage = fmt.Sprintf("发现 %d 个新资源已提交 %s（已自动排除 %d 条失效链接并兜底，跳过库中已有 %d · 已追过 %d）", sum.Submitted, targetLabel, sum.Failed, sum.SkippedLib, sum.SkippedSeen)
		} else {
			sub.LastMessage = fmt.Sprintf("发现 %d 个新资源已提交 %s（跳过库中已有 %d · 已追过 %d）", sum.Submitted, targetLabel, sum.SkippedLib, sum.SkippedSeen)
		}
		s.Store.Audit(ctx, "subscription", fmt.Sprintf("追更命中：%s · 提交 %d 条至 %s", sub.Name, sum.Submitted, targetLabel))
		s.notifyRSSItems(ctx, sub, sum.Items, "追更已提交 "+targetLabel, "rss:")
	case sum.Failed > 0:
		sub.LastStatus = "error"
		sub.LastMessage = fmt.Sprintf("本次命中 %d 条链接已失效或提交失败（已自动排除，等待新可用资源）", sum.Failed)
	default:
		if sub.LastStatus != "reopened" {
			sub.LastStatus = "up_to_date"
		}
		sub.LastMessage = fmt.Sprintf("暂无新集（拉取 %d 条 · 命中规则 %d 条 · 跳过已有 %d 条）", sum.Fetched, sum.Matched, sum.SkippedLib+sum.SkippedSeen)
	}
	_ = s.Store.UpdateRSSCheckResult(ctx, sub)
	return sum, nil
}

func (s *Service) CheckDueSubscriptions(ctx context.Context, forceAll bool) (BatchCheckSummary, error) {
	subs, err := s.Store.ListRSSSubscriptions(ctx)
	if err != nil {
		return BatchCheckSummary{}, err
	}
	var out BatchCheckSummary
	now := time.Now()
	var links []store.MediaLink
	linksLoaded := false
	for _, sub := range subs {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if !sub.Enabled {
			out.Skipped++
			continue
		}
		if !forceAll {
			if sub.SmartSchedule && sub.TMDBID > 0 {
				if !linksLoaded {
					links, _ = s.Store.ListLinks(ctx)
					linksLoaded = true
				}
				items, _ := s.Store.ListRSSItemsBySubscription(ctx, sub.ID, 500)
				subCopy := sub
				if st := s.ScheduleFor(ctx, &subCopy, items, links, nil, now); st != nil && !st.Due {
					out.Skipped++
					continue
				}
			} else if sub.LastCheckedAt != nil {
				interval := time.Duration(sub.IntervalMinutes) * time.Minute
				if interval < 10*time.Minute {
					interval = 10 * time.Minute
				}
				if now.Sub(*sub.LastCheckedAt) < interval {
					out.Skipped++
					continue
				}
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
		deferredTorrent := false
		if fullED2K, edKey, _, _ := NormalizeED2K(magnet); edKey != "" {
			hash = edKey
			magnet = fullED2K
		} else if strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw.InfoHash)), "torrent:") {
			hash = strings.ToLower(strings.TrimSpace(raw.InfoHash))
			deferredTorrent = true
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
			InfoHash:        hash,
			Title:           strings.TrimSpace(raw.Title),
			Magnet:          magnet,
			DeferredTorrent: deferredTorrent,
			Sources:         []string{nonEmpty(raw.Source, "manual")},
			PubDate:         raw.PubDate,
			Parsed:          parsed,
		}
		rec, err := s.submitSearchItemOffline(ctx, "manual", si, req.TargetCID, req.TMDBKind, req.TMDBID, autoOrg, "115")
		if err != nil {
			return out, err
		}
		out = append(out, *rec)
	}
	return out, nil
}

func (s *Service) torrentForQB(ctx context.Context, key, rawURL string) ([]byte, string, int64, error) {
	if cached := s.inspections.forQB(key, rawURL); cached != nil {
		return append([]byte(nil), cached.data...), cached.result.InfoHash, cached.result.TotalSizeBytes, nil
	}
	client := s.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	data, err := fetchTorrentBytes(reqCtx, client, rawURL)
	if err != nil {
		return nil, "", 0, fmt.Errorf("拉取 PT 种子失败：%w", err)
	}
	hash, size, _, err := ParseTorrentInfoHash(data)
	if err != nil {
		return nil, "", 0, fmt.Errorf("解析 PT 种子 InfoHash 失败：%w", err)
	}
	if strings.HasPrefix(key, "torrent:") {
		s.saveResolvedTorrentHash(ctx, key, hash)
		s.rememberResolvedTorrentURL(ctx, hash, rawURL)
	}
	return data, hash, size, nil
}

// SubmitDirectQB sends selected search items (PT .torrent bytes with private tracker intact,
// or magnet links) directly to qBittorrent tagged with the configured 115-direct tag.
func (s *Service) SubmitDirectQB(ctx context.Context, req DirectOfflineRequest) ([]store.QBTask, error) {
	if s.QB == nil || !s.QB.IsEnabled(ctx) {
		return nil, fmt.Errorf("qBittorrent 协作下载尚未启用，请先在「入库与追更 → qB 下载」完成配置")
	}
	if len(req.Items) == 0 {
		return nil, fmt.Errorf("请至少选择一条资源")
	}
	if len(req.Items) > 20 {
		return nil, fmt.Errorf("单次最多提交 20 条 qB 下载任务")
	}
	out := make([]store.QBTask, 0, len(req.Items))
	for _, raw := range req.Items {
		kind := strings.ToLower(strings.TrimSpace(raw.Kind))
		if kind == "share115" || strings.TrimSpace(raw.ShareURL) != "" {
			return out, fmt.Errorf("115 分享链接请直接点击「秒转存」，无需走 qBittorrent")
		}
		magnet := strings.TrimSpace(raw.Magnet)
		if _, edKey, _, _ := NormalizeED2K(magnet); edKey != "" {
			return out, fmt.Errorf("ED2K 链接不支持 qBittorrent，请点击「离线」走 115 离线下载")
		}
		source := nonEmpty(raw.Source, "manual")
		rawHash := strings.ToLower(strings.TrimSpace(raw.InfoHash))
		hash := CanonicalInfoHash(rawHash)
		deferred := strings.HasPrefix(rawHash, "torrent:")
		if deferred {
			hash = rawHash
		} else if hash == "" && magnet != "" {
			magnet, hash = ExtractMagnetAndHash(raw.Title, "", magnet)
		}
		if rawURL := s.lookupResolvedTorrentURL(ctx, hash); rawURL != "" {
			data, resolved, size, err := s.torrentForQB(ctx, hash, rawURL)
			if err != nil {
				return out, err
			}
			qt, err := s.QB.SubmitTorrentBytes(ctx, raw.Title, safeTorrentFilename(raw.Title, resolved), data, resolved, size, source, "manual", req.TargetCID)
			if err != nil {
				return out, err
			}
			out = append(out, *qt)
			continue
		}
		if deferred {
			return out, fmt.Errorf("种子临时缓存已过期，请重新搜索后再提交给 qBittorrent")
		}
		// Never submit a trackerless magnet for a custom/PT RSS item (private PT torrents
		// with DHT disabled will hang forever on "Downloading metadata / metaDL").
		if strings.HasPrefix(strings.ToLower(source), "rss:") && !strings.Contains(strings.ToLower(magnet), "&tr=") {
			return out, fmt.Errorf("该 PT 种子下载链接尚未缓存或已过期，请先重新点一次「搜索」再点击「qB 下载」")
		}
		if magnet == "" && hash != "" {
			magnet = buildMagnet(hash, raw.Title)
		}
		if magnet == "" {
			continue
		}
		qt, err := s.QB.SubmitMagnet(ctx, raw.Title, magnet, hash, source, "manual", req.TargetCID)
		if err != nil {
			return out, err
		}
		out = append(out, *qt)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("未找到可提交至 qBittorrent 的有效磁力或种子条目")
	}
	return out, nil
}

func (s *Service) recordFailedRSSItem(ctx context.Context, subID string, item SearchItem, errMsg string) {
	if item.Kind == "share115" && item.InfoHash != "" && deadShareErrRE.MatchString(errMsg) {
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
			} else if sub.MinResolution > 0 && item.Parsed.Quality.Resolution == 0 {
				msg := fmt.Sprintf("115 分享未识别出清晰度，无法确认满足订阅要求 ≥ %dP，已自动跳过", sub.MinResolution)
				s.recordFailedRSSItem(ctx, subID, item, msg)
				if s.Store != nil {
					s.Store.Log(ctx, "subscription", "info", fmt.Sprintf("%s：%s", item.Title, msg))
				}
				return nil, fmt.Errorf("%s", msg)
			}
			if !st.ProbedEpisodesComplete && item.Parsed.IsSeasonPack && sub.SkipInLibrary && sub.TMDBKind == "tv" && sub.TMDBID > 0 && s.Store != nil {
				if libIdx, lErr := BuildLibraryIndex(ctx, s.Store, "tv", sub.TMDBID); lErr == nil && libIdx.hasAnyEpisode() {
					msg := "本地库已收录该剧，该合集包目录过深未能核实集数，已自动跳过以免误转存老资源"
					s.recordSkippedRSSItem(ctx, subID, item, msg)
					return nil, fmt.Errorf("%w: %s", errShareAlreadyCovered, msg)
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

	// TMDB season existence & episode upper-bound sanity guard for ALL candidates (share115 & offline magnet/PT):
	// prevents transferring multi-season dumps into non-existent seasons (e.g. merged TMDB S01 anime
	// receiving S02 -> TMDB 404) and catches wildly misaligned auto-align numbers (e.g. S03E94 -> S01E163).
	if subID != "" && subID != "manual" && tmdbKind == "tv" && tmdbID > 0 && s.TMDB != nil {
		if det, dErr := s.TMDB.Details(ctx, "tv", tmdbID); dErr == nil && det != nil && len(det.Seasons) > 0 {
			if msg := validateTMDBSeasonAndEpisode(det, item.Parsed); msg != "" {
				s.recordFailedRSSItem(ctx, subID, item, msg)
				if s.Store != nil {
					s.Store.Log(ctx, "subscription", "warning", fmt.Sprintf("%s：%s", item.Title, msg))
				}
				return nil, fmt.Errorf("%s", msg)
			}
		}
	}

	// Resolve deferred PT/custom .torrent items on-demand (ONLY for chosen candidates about to be submitted):
	// downloads the .torrent metadata, computes canonical SHA-1 infoHash locally, and builds a pure
	// trackerless/passkey-free magnet URI so 115 offline NEVER receives private PT trackers or passkeys.
	if item.Kind != "share115" && (strings.HasPrefix(strings.ToLower(item.InfoHash), "torrent:") || (item.Magnet == "" && item.TorrentURL != "")) {
		if err := s.resolveDeferredTorrent(ctx, &item); err != nil {
			s.recordFailedRSSItem(ctx, subID, item, err.Error())
			return nil, err
		}
		if subID != "" && subID != "manual" && s.Store != nil {
			if seen, sErr := s.Store.RSSSeenHashes(ctx, subID); sErr == nil {
				if prevSt := seen[item.InfoHash]; prevSt != "" && prevSt != "failed" {
					return nil, fmt.Errorf("%w: 种子解析后的 InfoHash (%s) 已在追更记录中", errShareAlreadyCovered, item.InfoHash[:10])
				}
			}
		}
	}

	// Safety guard: never forward trackers/passkeys for custom/PT feeds, and never submit raw HTTP .torrent URLs to 115.
	if item.Kind != "share115" && item.Magnet != "" {
		if hasPersistentRSSSource(item.Sources) {
			item.Magnet = stripMagnetTrackers(item.Magnet, item.Title)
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
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(item.Magnet)), "magnet:") &&
		!strings.HasPrefix(strings.ToLower(strings.TrimSpace(item.Magnet)), "ed2k://") {
		return nil, fmt.Errorf("拒绝提交非磁力/电驴链接至 115 离线（保护 PT Passkey 安全）")
	}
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

func (s *Service) InvalidateOfflineSnap() {
	s.offlineSnapMu.Lock()
	s.offlineSnapAt = time.Time{}
	s.offlineByHash = nil
	s.offlineByURL = nil
	s.offlineSnapMu.Unlock()
}

func (s *Service) liveOfflineHashes(ctx context.Context) (map[string]pan115.OfflineTask, bool) {
	offlineProvider, ok := s.Pan.(pan115.OfflineProvider)
	if !ok {
		return nil, false
	}
	s.offlineSnapMu.RLock()
	if s.offlineByHash != nil && time.Since(s.offlineSnapAt) < 15*time.Second {
		cached := s.offlineByHash
		s.offlineSnapMu.RUnlock()
		return cached, true
	}
	s.offlineSnapMu.RUnlock()

	byHash := map[string]pan115.OfflineTask{}
	byURL := map[string]pan115.OfflineTask{}
	for page := int64(1); page <= 2; page++ {
		res, err := offlineProvider.ListOfflineTasks(ctx, page)
		if err != nil {
			return nil, false
		}
		for _, t := range res.Tasks {
			h := strings.ToLower(strings.TrimSpace(t.InfoHash))
			if h != "" {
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
	return byHash, true
}

// SyncOfflineTasks checks active RSS offline items against 115 offline task status,
// triggers automatic organization once download completes, and automatically runs a
// fallback check for any subscription whose primary 115 share or offline task failed.
func (s *Service) SyncOfflineTasks(ctx context.Context) (OfflineSyncSummary, error) {
	// Delay network notifications until the sync lock has been released.
	events := offlineNotices{handedOff: make(map[*store.RSSSubscription][]store.RSSItem), failed: make(map[string][]store.RSSItem)}
	sum, failedSubs, err := s.syncOfflineTasksLocked(ctx, events)
	for sub, items := range events.handedOff {
		s.notifyRSSItems(ctx, sub, items, "追更已转交 qB 下载", "rss:qb:")
	}
	for _, subID := range failedSubs {
		if ctx.Err() != nil {
			break
		}
		s.Store.Log(ctx, "subscription", "info", fmt.Sprintf("检测到主链路失败，自动为订阅 %s 触发兜底巡检", subID))
		replacement, _ := s.CheckSubscription(ctx, subID)
		s.notifyOfflineFailures(ctx, subID, events.failed[subID], replacement)
	}
	return sum, err
}

func (s *Service) syncOfflineTasksLocked(ctx context.Context, events offlineNotices) (OfflineSyncSummary, []string, error) {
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
			// If a pure-hash private PT offline task has stayed at 0% / 0 B past the configured
			// fallback threshold, 115 has no cloud cache -> hand off the real .torrent to qBittorrent!
			if s.QB != nil && task.Percent <= 0.01 && task.Size == 0 && task.RateDownload <= 0 {
				if fbEnabled, fbMin := s.QB.FallbackPolicy(ctx); fbEnabled && time.Since(it.CreatedAt) >= time.Duration(fbMin)*time.Minute {
					if origURL := s.lookupResolvedTorrentURL(ctx, it.InfoHash); origURL != "" {
						rawBytes, qbHash, totalSize, fErr := s.torrentForQB(ctx, it.InfoHash, origURL)
						if fErr == nil {
							if _, qErr := s.QB.SubmitTorrentBytes(ctx, it.Title, safeTorrentFilename(it.Title, qbHash), rawBytes, qbHash, totalSize, it.Source, it.SubscriptionID, ""); qErr == nil {
								_ = offlineProvider.DeleteOfflineTasks(ctx, []string{task.InfoHash}, false)
								it.Status = "qb_handed_off"
								it.Error = ""
								if err := s.Store.PutRSSItem(ctx, it); err != nil {
									return sum, failedSubs, err
								}
								if sub := loadSub(it.SubscriptionID); sub != nil {
									events.handedOff[sub] = append(events.handedOff[sub], *it)
								}
								s.Store.Audit(ctx, "qbittorrent", fmt.Sprintf("115 离线超过 %d 分钟无缓存（0%%），已自动取消并转交 qBittorrent 下载：%s", fbMin, it.Title))
								continue
							}
						}
					}
				}
			}
			// Still downloading in 115 cloud.
			continue
		}
		if found && task.Status == -1 {
			it.Status = "failed"
			it.Error = "115 离线下载失败"
			if err := s.Store.PutRSSItem(ctx, it); err != nil {
				return sum, failedSubs, err
			}
			events.failed[it.SubscriptionID] = append(events.failed[it.SubscriptionID], *it)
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
			if !found && time.Since(it.CreatedAt) > 5*time.Minute {
				_ = s.Pan.Delete(ctx, it.StageCID)
				if it.SubscriptionID == "manual" {
					_ = s.Store.DeleteRSSItem(ctx, it.ID)
				} else {
					it.Status = "failed"
					it.StageCID = ""
					it.Error = "离线任务已从 115 移除且暂存目录为空"
					if err := s.Store.PutRSSItem(ctx, it); err != nil {
						return sum, failedSubs, err
					}
					events.failed[it.SubscriptionID] = append(events.failed[it.SubscriptionID], *it)
					addFailedSub(it.SubscriptionID)
					sum.Failed++
				}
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

// Seed, scheduled checks and backfills all resolve the bound movie year in Search.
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
		StrictYear:         sub.TMDBKind == "movie" && sub.TMDBID > 0,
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

func normalizeLocalMatchText(s string) string {
	r := strings.NewReplacer(".", " ", "_", " ", "-", " ", "·", " ", "：", " ", ":", " ", "/", " ")
	return strings.ToLower(strings.TrimSpace(strings.Join(strings.Fields(r.Replace(s)), " ")))
}

func matchesAnyLocalTerm(haystack string, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	lowHay := strings.ToLower(haystack)
	normHay := normalizeLocalMatchText(haystack)
	for _, term := range terms {
		tLow := strings.ToLower(strings.TrimSpace(term))
		if tLow != "" && strings.Contains(lowHay, tLow) {
			return true
		}
		tNorm := normalizeLocalMatchText(term)
		if tNorm != "" && strings.Contains(normHay, tNorm) {
			return true
		}
	}
	return false
}

func validateTMDBSeasonAndEpisode(det *tmdb.Details, parsed ParsedRelease) string {
	if det == nil || len(det.Seasons) == 0 || det.Kind != "tv" {
		return ""
	}
	season := parsed.Season
	if season <= 0 {
		return ""
	}
	var matched *tmdb.SeasonSummary
	for i := range det.Seasons {
		if det.Seasons[i].Number == season {
			matched = &det.Seasons[i]
			break
		}
	}
	if season > 1 && matched == nil {
		return fmt.Sprintf("TMDB 无第 %d 季（如为分季发布请先配置季映射/集数偏移），已跳过以免触发 404", season)
	}
	if parsed.HasEpisode && parsed.Episode > 0 {
		maxKnown := 0
		if matched != nil && matched.EpisodeCount > maxKnown {
			maxKnown = matched.EpisodeCount
		}
		if det.LastEpisode != nil && det.LastEpisode.Season == season && det.LastEpisode.Episode > maxKnown {
			maxKnown = det.LastEpisode.Episode
		}
		if det.NextEpisode != nil && det.NextEpisode.Season == season && det.NextEpisode.Episode > maxKnown {
			maxKnown = det.NextEpisode.Episode
		}
		if maxKnown > 0 && parsed.Episode > maxKnown+10 {
			return fmt.Sprintf("解析集号 S%02dE%02d 超出 TMDB 已知总集数（%d 集），疑似季集对齐偏差，已拦截", season, parsed.Episode, maxKnown)
		}
	}
	return ""
}

func IsNotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
