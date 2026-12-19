package rsssub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/local/115-direct/internal/organize"
)

// Overridable in unit tests so we never hit live 115 servers during unit tests.
var shareSnapCheckEndpoint = "https://webapi.115.com/share/snap"

var deadShareErrRE = regexp.MustCompile(`(?i)已过期|已取消|已失效|不存在|已删除|违规|禁止访问|share_state=|未找到可整理的视频|分享内容为空|提取码|访问码`)

type ProbedEpisode struct {
	Season  int `json:"season"`
	Episode int `json:"episode"`
}

type ShareCheckStatus struct {
	InfoHash               string          `json:"info_hash"`
	Alive                  bool            `json:"alive"`
	Reason                 string          `json:"reason,omitempty"`
	Title                  string          `json:"title,omitempty"`
	TopNames               []string        `json:"top_names,omitempty"`
	TopDirIDs              []string        `json:"top_dir_ids,omitempty"`
	ChildNames             []string        `json:"child_names,omitempty"`
	DetectedResolution     int             `json:"detected_resolution,omitempty"`
	ChildrenProbed         bool            `json:"children_probed,omitempty"`
	ProbedEpisodes         []ProbedEpisode `json:"probed_episodes,omitempty"`
	ProbedEpisodesComplete bool            `json:"probed_episodes_complete,omitempty"`
	CheckedAt              time.Time       `json:"checked_at"`
}

type shareCheckCache struct {
	mu    sync.RWMutex
	items map[string]ShareCheckStatus
}

func newShareCheckCache() *shareCheckCache {
	return &shareCheckCache{items: map[string]ShareCheckStatus{}}
}

func (c *shareCheckCache) get(hash string) (ShareCheckStatus, bool) {
	if c == nil {
		return ShareCheckStatus{}, false
	}
	key := strings.ToLower(strings.TrimSpace(hash))
	c.mu.RLock()
	st, ok := c.items[key]
	c.mu.RUnlock()
	if !ok {
		return ShareCheckStatus{}, false
	}
	ttl := 30 * time.Minute
	if !st.Alive {
		// Dead/expired 115 links never come back to life; cache longer.
		ttl = 6 * time.Hour
	}
	if time.Since(st.CheckedAt) > ttl {
		return ShareCheckStatus{}, false
	}
	return st, true
}

func (c *shareCheckCache) put(st ShareCheckStatus) {
	if c == nil || strings.TrimSpace(st.InfoHash) == "" {
		return
	}
	key := strings.ToLower(strings.TrimSpace(st.InfoHash))
	st.InfoHash = key
	if st.CheckedAt.IsZero() {
		st.CheckedAt = time.Now()
	}
	c.mu.Lock()
	if len(c.items) > 1000 {
		c.items = map[string]ShareCheckStatus{}
	}
	c.items[key] = st
	c.mu.Unlock()
}

// flexInt64 handles 115 API fields that arrive as either JSON number or quoted string.
type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" || s == `""` {
		*f = 0
		return nil
	}
	s = strings.Trim(s, `"`)
	var v int64
	if _, err := fmt.Sscanf(s, "%d", &v); err == nil {
		*f = flexInt64(v)
	}
	return nil
}

// flexString handles 115 API ID fields that arrive as JSON string, number, or null.
type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" || s == `""` {
		*f = ""
		return nil
	}
	*f = flexString(strings.Trim(s, `"`))
	return nil
}

func detectMaxResolution(names ...string) int {
	best := 0
	for _, n := range names {
		if strings.TrimSpace(n) == "" {
			continue
		}
		if r := organize.ParseQuality(n).Resolution; r > best {
			best = r
		}
	}
	return best
}

func isVideoFileName(name string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(name))) {
	case ".mkv", ".mp4", ".avi", ".ts", ".m2ts", ".mov", ".wmv", ".flv", ".rmvb", ".webm", ".iso":
		return true
	default:
		return false
	}
}

// extractProbedEpisodes parses video filenames from a leaf directory listing (containing NO
// unprobed subdirectories). Returns (episodes, true) only when at least one video file exists
// and EVERY video file cleanly parses to valid (season, episode) numbers, so multi-season folder
// trees or generically-named files are never falsely skipped.
func extractProbedEpisodes(names []string, defaultSeason int) ([]ProbedEpisode, bool) {
	seen := map[ProbedEpisode]bool{}
	videoCount := 0
	for _, n := range names {
		if !isVideoFileName(n) {
			continue
		}
		videoCount++
		p := ParseRelease(n, 0, 0)
		if !p.HasEpisode || p.Episode <= 0 {
			return nil, false
		}
		season := p.Season
		if season <= 0 {
			season = defaultSeason
		}
		if season <= 0 {
			return nil, false
		}
		end := p.EpisodeEnd
		if end < p.Episode || end-p.Episode > 20 {
			end = p.Episode
		}
		for ep := p.Episode; ep <= end; ep++ {
			seen[ProbedEpisode{Season: season, Episode: ep}] = true
		}
	}
	if videoCount == 0 || len(seen) == 0 {
		return nil, false
	}
	out := make([]ProbedEpisode, 0, len(seen))
	for pe := range seen {
		out = append(out, pe)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Season != out[j].Season {
			return out[i].Season < out[j].Season
		}
		return out[i].Episode < out[j].Episode
	})
	return out, true
}

func formatProbedEpisodesSummary(eps []ProbedEpisode) string {
	if len(eps) == 0 {
		return ""
	}
	bySeason := map[int][]int{}
	seasons := []int{}
	for _, pe := range eps {
		if _, ok := bySeason[pe.Season]; !ok {
			seasons = append(seasons, pe.Season)
		}
		bySeason[pe.Season] = append(bySeason[pe.Season], pe.Episode)
	}
	sort.Ints(seasons)
	parts := make([]string, 0, len(seasons))
	for _, s := range seasons {
		rng := formatEpisodeRanges(bySeason[s])
		if rng != "" {
			parts = append(parts, fmt.Sprintf("S%02d %s", s, rng))
		}
	}
	return strings.Join(parts, " · ")
}

// CheckPublic115Share probes 115's public /share/snap endpoint to verify whether a
// 115 share link is still active (state=true, share_state=1, not expired, non-empty).
// Transient network/5xx errors return alive=true, transient=true so live links aren't falsely blacklisted.
func CheckPublic115Share(ctx context.Context, client *http.Client, rawURL, fallbackCode string) (st ShareCheckStatus, transient bool) {
	fullURL, key, code := Normalize115Share(rawURL, fallbackCode, "")
	if key == "" {
		return ShareCheckStatus{InfoHash: "", Alive: false, Reason: "无效的 115 分享链接", CheckedAt: time.Now()}, false
	}
	shareCode := strings.TrimPrefix(key, "115:")
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	q := url.Values{
		"share_code":   {shareCode},
		"receive_code": {code},
		"offset":       {"0"},
		"limit":        {"50"},
		"cid":          {"0"},
		"format":       {"json"},
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, shareSnapCheckEndpoint+"?"+q.Encode(), nil)
	if err != nil {
		return ShareCheckStatus{InfoHash: key, Alive: true, CheckedAt: time.Now()}, true
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Referer", fullURL)

	resp, err := client.Do(req)
	if err != nil {
		return ShareCheckStatus{InfoHash: key, Alive: true, CheckedAt: time.Now()}, true
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 || resp.StatusCode == 429 {
		return ShareCheckStatus{InfoHash: key, Alive: true, CheckedAt: time.Now()}, true
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return ShareCheckStatus{InfoHash: key, Alive: true, CheckedAt: time.Now()}, true
	}
	var doc struct {
		State bool   `json:"state"`
		Errno int    `json:"errno"`
		Error string `json:"error"`
		Data  struct {
			List      []json.RawMessage `json:"list"`
			ShareInfo struct {
				Title      string    `json:"share_title"`
				ShareState flexInt64 `json:"share_state"`
				ExpireTime flexInt64 `json:"expire_time"`
			} `json:"shareinfo"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return ShareCheckStatus{InfoHash: key, Alive: true, CheckedAt: time.Now()}, true
	}
	now := time.Now()
	if !doc.State {
		reason := strings.TrimSpace(doc.Error)
		if reason == "" {
			reason = fmt.Sprintf("分享已失效 (errno=%d)", doc.Errno)
		}
		// Newly created shares temporarily return "正在生成文件快照": treat as not-ready AND transient
		// so callers do NOT push prematurely to CMS and shareCache does NOT blacklist the link as dead.
		isSnapshotPending := strings.Contains(reason, "快照")
		return ShareCheckStatus{InfoHash: key, Alive: false, Reason: reason, CheckedAt: now}, isSnapshotPending
	}
	if s := int64(doc.Data.ShareInfo.ShareState); s != 0 && s != 1 {
		reason := "链接已过期或已取消"
		if s == 7 {
			reason = "链接已过期"
		} else if s == 6 {
			reason = "分享已取消"
		}
		return ShareCheckStatus{InfoHash: key, Alive: false, Reason: reason, Title: doc.Data.ShareInfo.Title, CheckedAt: now}, false
	}
	if exp := int64(doc.Data.ShareInfo.ExpireTime); exp > 0 && now.Unix() > exp {
		return ShareCheckStatus{InfoHash: key, Alive: false, Reason: "链接已过期", Title: doc.Data.ShareInfo.Title, CheckedAt: now}, false
	}
	if len(doc.Data.List) == 0 {
		return ShareCheckStatus{InfoHash: key, Alive: false, Reason: "分享内容为空", Title: doc.Data.ShareInfo.Title, CheckedAt: now}, false
	}
	topNames := make([]string, 0, len(doc.Data.List))
	topDirIDs := make([]string, 0, len(doc.Data.List))
	for _, rawItem := range doc.Data.List {
		var entry struct {
			Name string     `json:"n"`
			CID  flexString `json:"cid"`
			FID  flexString `json:"fid"`
		}
		if json.Unmarshal(rawItem, &entry) == nil {
			if name := strings.TrimSpace(entry.Name); name != "" {
				topNames = append(topNames, name)
			}
			// In 115 /share/snap responses, directories carry non-empty "cid" and null/empty "fid",
			// whereas files carry a non-empty "fid" (and "cid" holds the parent folder ID).
			cid := strings.TrimSpace(string(entry.CID))
			fid := strings.TrimSpace(string(entry.FID))
			if fid == "" && cid != "" && cid != "0" {
				topDirIDs = append(topDirIDs, cid)
			}
		}
	}
	shareTitle := strings.TrimSpace(doc.Data.ShareInfo.Title)
	detectedRes := detectMaxResolution(shareTitle)
	if r := detectMaxResolution(topNames...); r > detectedRes {
		detectedRes = r
	}
	var probedEps []ProbedEpisode
	probedComplete := false
	if len(topDirIDs) == 0 && len(doc.Data.List) < 50 {
		defSeason := extractExplicitSeason(shareTitle)
		probedEps, probedComplete = extractProbedEpisodes(topNames, defSeason)
	}
	return ShareCheckStatus{
		InfoHash:               key,
		Alive:                  true,
		Title:                  shareTitle,
		TopNames:               topNames,
		TopDirIDs:              topDirIDs,
		DetectedResolution:     detectedRes,
		ProbedEpisodes:         probedEps,
		ProbedEpisodesComplete: probedComplete,
		CheckedAt:              now,
	}, false
}

func fetch115ShareDirEntries(ctx context.Context, client *http.Client, shareCode, receiveCode, fullURL, dirCID string) (names []string, subDirIDs []string, ok bool) {
	if shareCode == "" || dirCID == "" || dirCID == "0" {
		return nil, nil, false
	}
	if client == nil {
		client = &http.Client{Timeout: 6 * time.Second}
	}
	q := url.Values{
		"share_code":   {shareCode},
		"receive_code": {receiveCode},
		"offset":       {"0"},
		"limit":        {"100"},
		"cid":          {dirCID},
		"format":       {"json"},
	}
	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, shareSnapCheckEndpoint+"?"+q.Encode(), nil)
	if err != nil {
		return nil, nil, false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Referer", fullURL)

	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, nil, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return nil, nil, false
	}
	var doc struct {
		State bool `json:"state"`
		Data  struct {
			List []json.RawMessage `json:"list"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &doc) != nil || !doc.State {
		return nil, nil, false
	}
	for _, rawItem := range doc.Data.List {
		var entry struct {
			Name string     `json:"n"`
			CID  flexString `json:"cid"`
			FID  flexString `json:"fid"`
		}
		if json.Unmarshal(rawItem, &entry) == nil {
			if name := strings.TrimSpace(entry.Name); name != "" {
				names = append(names, name)
			}
			cid := strings.TrimSpace(string(entry.CID))
			fid := strings.TrimSpace(string(entry.FID))
			if fid == "" && cid != "" && cid != "0" && cid != dirCID {
				subDirIDs = append(subDirIDs, cid)
			}
		}
	}
	return names, subDirIDs, true
}

// Probe115ShareChildren lazily inspects 1 level down (and at most 1 nested subdir if still
// indeterminate, capped at 2 HTTP requests total) inside an alive 115 share so unlabeled packs
// (e.g. "塔尔萨之王 第一季和第二季") can be verified for real resolution right before submission
// without adding any latency to Search.
func Probe115ShareChildren(ctx context.Context, client *http.Client, rawURL, fallbackCode string, st ShareCheckStatus) ShareCheckStatus {
	if !st.Alive {
		return st
	}
	bestRes := st.DetectedResolution
	if r := detectMaxResolution(st.Title); r > bestRes {
		bestRes = r
	}
	if r := detectMaxResolution(st.TopNames...); r > bestRes {
		bestRes = r
	}
	if r := detectMaxResolution(st.ChildNames...); r > bestRes {
		bestRes = r
	}
	if st.ChildrenProbed || len(st.TopDirIDs) == 0 {
		st.DetectedResolution = bestRes
		return st
	}
	fullURL, key, code := Normalize115Share(rawURL, fallbackCode, "")
	if key == "" {
		st.DetectedResolution = bestRes
		return st
	}
	shareCode := strings.TrimPrefix(key, "115:")

	probedAny := false
	names1, subDirs1, ok1 := fetch115ShareDirEntries(ctx, client, shareCode, code, fullURL, st.TopDirIDs[0])
	if ok1 {
		probedAny = true
		st.ChildNames = append(st.ChildNames, names1...)
		if r := detectMaxResolution(names1...); r > bestRes {
			bestRes = r
		}
		if len(st.TopDirIDs) == 1 && len(subDirs1) == 0 && len(names1) < 100 {
			defSeason := extractExplicitSeason(st.Title)
			if defSeason == 0 && len(st.TopNames) > 0 {
				defSeason = extractExplicitSeason(st.TopNames[0])
			}
			if eps, complete := extractProbedEpisodes(names1, defSeason); complete {
				st.ProbedEpisodes = eps
				st.ProbedEpisodesComplete = true
			}
		}
	}

	// At most 1 additional request when resolution is still indeterminate:
	// try second top-level dir, or 1 nested season folder inside the first top-level dir.
	if bestRes == 0 {
		nextCID := ""
		fromNested := false
		if len(st.TopDirIDs) >= 2 {
			nextCID = st.TopDirIDs[1]
		} else if len(subDirs1) > 0 {
			nextCID = subDirs1[0]
			fromNested = true
		}
		if nextCID != "" {
			if names2, subDirs2, ok2 := fetch115ShareDirEntries(ctx, client, shareCode, code, fullURL, nextCID); ok2 {
				probedAny = true
				st.ChildNames = append(st.ChildNames, names2...)
				if r := detectMaxResolution(names2...); r > bestRes {
					bestRes = r
				}
				if fromNested && len(st.TopDirIDs) == 1 && len(subDirs1) == 1 && len(subDirs2) == 0 && len(names2) < 100 && !st.ProbedEpisodesComplete {
					defSeason := extractExplicitSeason(st.Title)
					if eps, complete := extractProbedEpisodes(names2, defSeason); complete {
						st.ProbedEpisodes = eps
						st.ProbedEpisodesComplete = true
					}
				}
			}
		}
	}

	st.DetectedResolution = bestRes
	if probedAny {
		st.ChildrenProbed = true
		st.CheckedAt = time.Now()
	}
	return st
}

type ShareCheckInput struct {
	InfoHash  string `json:"info_hash"`
	ShareURL  string `json:"share_url"`
	ShareCode string `json:"share_code"`
}

// CheckSharesBatch validates a batch of 115 share links concurrently (3 workers, cached)
// for instant UI dead-link filtering.
func (s *Service) CheckSharesBatch(ctx context.Context, items []ShareCheckInput) map[string]ShareCheckStatus {
	if s.shareCache == nil {
		s.shareCache = newShareCheckCache()
	}
	out := make(map[string]ShareCheckStatus, len(items))
	var mu sync.Mutex
	toCheck := make([]ShareCheckInput, 0, len(items))
	seen := map[string]bool{}
	for _, it := range items {
		full, key, code := Normalize115Share(it.ShareURL, it.ShareCode, "")
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if cached, ok := s.shareCache.get(key); ok {
			out[key] = cached
			continue
		}
		toCheck = append(toCheck, ShareCheckInput{InfoHash: key, ShareURL: full, ShareCode: code})
		if len(toCheck) >= 30 {
			break
		}
	}
	if len(toCheck) == 0 {
		return out
	}

	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, it := range toCheck {
		wg.Add(1)
		go func(item ShareCheckInput) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			st, transient := CheckPublic115Share(ctx, s.HTTP, item.ShareURL, item.ShareCode)
			if !transient {
				s.shareCache.put(st)
			}
			mu.Lock()
			out[item.InfoHash] = st
			mu.Unlock()
		}(it)
	}
	wg.Wait()
	return out
}

var (
	shareTVMarkerRE    = regexp.MustCompile(`(?i)\bS\d{1,2}(?:E\d{1,3})?\b|\bEP?\d{1,3}\b|第\s*\d{1,3}\s*[季集话話]|全\s*\d{1,3}\s*[集话話]|更[新至]|Season\s*\d{1,2}`)
	shareYearRE        = regexp.MustCompile(`(?:^|[\s.(\[【（_-])((?:19|20)\d{2})(?:$|[\s.)\]】）_-])`)
	shareMovieSignalRE = regexp.MustCompile(`(?i)\b(?:REMUX|BluRay|Blu-?Ray|BDRip|UHD|BDRemux)\b|原盘|电影版|剧场版`)
	shareGenericNameRE = regexp.MustCompile(`(?i)^(?:season\s*\d+|s\d{1,2}|第\d+季|4k|2160p|1080p|hdr|dv|合集|资源|视频|movie|tv|新建文件夹|分享文件|[\d._-]+)$`)
)

func shareTitleOverlap(actual string, targets ...string) bool {
	normActual := strings.ToLower(strings.TrimSpace(actual))
	if normActual == "" {
		return true
	}
	// Extract meaningful Chinese runs (>=2 chars) and ASCII words (>=3 chars) from each target.
	for _, rawTarget := range targets {
		t := strings.ToLower(strings.TrimSpace(rawTarget))
		if t == "" {
			continue
		}
		// Strip trailing "第X季" / "· 4K" decoration from subscription names
		if idx := strings.Index(t, "·"); idx > 0 {
			t = strings.TrimSpace(t[:idx])
		}
		if idx := strings.Index(t, " 第"); idx > 0 {
			t = strings.TrimSpace(t[:idx])
		}
		// Collect CJK runes
		var cjk []rune
		for _, r := range t {
			if unicode.Is(unicode.Han, r) {
				cjk = append(cjk, r)
			}
		}
		if len(cjk) >= 2 {
			// Full CJK title or any 2-char CJK bigram match
			if strings.Contains(normActual, string(cjk)) {
				return true
			}
			for i := 0; i+1 < len(cjk); i++ {
				if strings.Contains(normActual, string(cjk[i:i+2])) {
					return true
				}
			}
		}
		// Collect ASCII alphanumeric tokens >= 3 chars (ignoring generic release tokens)
		stop := map[string]bool{"the": true, "and": true, "for": true, "with": true, "season": true, "1080p": true, "2160p": true, "hdr": true, "web": true, "mkv": true, "mp4": true}
		var buf strings.Builder
		tokens := []string{}
		for _, r := range t {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				buf.WriteRune(r)
			} else if buf.Len() > 0 {
				w := buf.String()
				if len(w) >= 3 && !stop[w] {
					tokens = append(tokens, w)
				}
				buf.Reset()
			}
		}
		if buf.Len() > 0 {
			w := buf.String()
			if len(w) >= 3 && !stop[w] {
				tokens = append(tokens, w)
			}
		}
		for _, w := range tokens {
			if strings.Contains(normActual, w) {
				return true
			}
		}
	}
	return false
}

// CheckShareContentMatchesSubscription inspects the real 115 share title / top entry
// names returned by /share/snap and catches clearly poisoned / mismatched shares
// (e.g. a 1995 REMUX movie mislabeled as a 2022 TV series) BEFORE transfer.
func CheckShareContentMatchesSubscription(st ShareCheckStatus, subTitle, subOrigTitle, tmdbKind string, subYear int) string {
	subTitle = strings.TrimSpace(subTitle)
	subOrigTitle = strings.TrimSpace(subOrigTitle)
	if subTitle == "" && subOrigTitle == "" {
		return ""
	}
	// Combine real share title and top-level entries for inspection
	displayName := strings.TrimSpace(st.Title)
	if displayName == "" && len(st.TopNames) > 0 {
		displayName = strings.TrimSpace(st.TopNames[0])
	}
	if displayName == "" {
		return ""
	}
	// Strip file extension / trailing "等N个文件" when checking generic names
	baseCheck := strings.TrimSpace(regexp.MustCompile(`等\d+个文件$`).ReplaceAllString(displayName, ""))
	if shareGenericNameRE.MatchString(baseCheck) {
		return ""
	}
	combined := displayName
	if len(st.TopNames) > 0 {
		combined = combined + " " + strings.Join(st.TopNames, " ")
	}
	if len(st.ChildNames) > 0 {
		combined = combined + " " + strings.Join(st.ChildNames, " ")
	}
	// If any token overlaps with the subscribed show/movie title or original title -> valid!
	if shareTitleOverlap(combined, subTitle, subOrigTitle) {
		return ""
	}
	hasTVMarkers := shareTVMarkerRE.MatchString(combined)
	var actualYear int
	if m := shareYearRE.FindStringSubmatch(combined); len(m) >= 2 {
		actualYear, _ = strconv.Atoi(m[1])
	}
	yearDiff := 0
	if subYear > 0 && actualYear > 0 {
		yearDiff = actualYear - subYear
		if yearDiff < 0 {
			yearDiff = -yearDiff
		}
	}

	kind := strings.ToLower(strings.TrimSpace(tmdbKind))
	// Case 1: TV subscription receives a clearly unrelated non-episodic movie (different year or BluRay/REMUX film)
	if kind == "tv" && !hasTVMarkers {
		if yearDiff >= 2 || shareMovieSignalRE.MatchString(combined) || (actualYear > 0 && len(st.TopNames) <= 2) {
			return fmt.Sprintf("疑似错链：分享实际内容为「%s」，与订阅剧集「%s」不符，已自动拦截", displayName, nonEmpty(subTitle, subOrigTitle))
		}
	}
	// Case 2: Movie subscription receives a clearly unrelated TV series
	if kind == "movie" && hasTVMarkers {
		return fmt.Sprintf("疑似错链：分享实际内容为剧集「%s」，与订阅电影「%s」不符，已自动拦截", displayName, nonEmpty(subTitle, subOrigTitle))
	}
	// Case 3: Wildly mismatched year (>=3 years apart) with zero title overlap
	if yearDiff >= 3 && !hasTVMarkers {
		return fmt.Sprintf("疑似错链：分享实际内容为「%s」（年份 %d），与订阅「%s」（%d）不符，已自动拦截", displayName, actualYear, nonEmpty(subTitle, subOrigTitle), subYear)
	}
	return ""
}

func (s *Service) verify115ShareBeforeSubmit(ctx context.Context, item SearchItem) error {
	_, err := s.probe115ShareBeforeSubmit(ctx, item)
	return err
}

func (s *Service) probe115ShareBeforeSubmit(ctx context.Context, item SearchItem) (ShareCheckStatus, error) {
	if item.Kind != "share115" || strings.TrimSpace(item.ShareURL) == "" {
		return ShareCheckStatus{Alive: true}, nil
	}
	if s.shareCache == nil {
		s.shareCache = newShareCheckCache()
	}
	if cached, ok := s.shareCache.get(item.InfoHash); ok {
		if !cached.Alive {
			return cached, fmt.Errorf("115 链接已失效：%s", nonEmpty(cached.Reason, "链接已过期"))
		}
		return cached, nil
	}
	st, transient := CheckPublic115Share(ctx, s.HTTP, item.ShareURL, item.ShareCode)
	if !transient {
		s.shareCache.put(st)
	}
	if !st.Alive {
		return st, fmt.Errorf("115 链接已失效：%s", nonEmpty(st.Reason, "链接已过期"))
	}
	return st, nil
}

func (s *Service) probe115ShareResolution(ctx context.Context, item SearchItem, st ShareCheckStatus) ShareCheckStatus {
	if !st.Alive || st.ChildrenProbed || len(st.TopDirIDs) == 0 {
		return st
	}
	updated := Probe115ShareChildren(ctx, s.HTTP, item.ShareURL, item.ShareCode, st)
	if updated.ChildrenProbed && s.shareCache != nil {
		s.shareCache.put(updated)
	}
	return updated
}
