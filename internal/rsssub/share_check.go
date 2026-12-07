package rsssub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Overridable in unit tests so we never hit live 115 servers during unit tests.
var shareSnapCheckEndpoint = "https://webapi.115.com/share/snap"

var deadShareErrRE = regexp.MustCompile(`(?i)已过期|已取消|已失效|不存在|已删除|违规|禁止访问|share_state=|未找到可整理的视频|分享内容为空|提取码|访问码`)

type ShareCheckStatus struct {
	InfoHash  string    `json:"info_hash"`
	Alive     bool      `json:"alive"`
	Reason    string    `json:"reason,omitempty"`
	Title     string    `json:"title,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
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
		"limit":        {"1"},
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
		return ShareCheckStatus{InfoHash: key, Alive: false, Reason: reason, CheckedAt: now}, false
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
	return ShareCheckStatus{
		InfoHash:  key,
		Alive:     true,
		Title:     doc.Data.ShareInfo.Title,
		CheckedAt: now,
	}, false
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

func (s *Service) verify115ShareBeforeSubmit(ctx context.Context, item SearchItem) error {
	if item.Kind != "share115" || strings.TrimSpace(item.ShareURL) == "" {
		return nil
	}
	if s.shareCache == nil {
		s.shareCache = newShareCheckCache()
	}
	if cached, ok := s.shareCache.get(item.InfoHash); ok {
		if !cached.Alive {
			return fmt.Errorf("115 链接已失效：%s", nonEmpty(cached.Reason, "链接已过期"))
		}
		return nil
	}
	st, transient := CheckPublic115Share(ctx, s.HTTP, item.ShareURL, item.ShareCode)
	if !transient {
		s.shareCache.put(st)
	}
	if !st.Alive {
		return fmt.Errorf("115 链接已失效：%s", nonEmpty(st.Reason, "链接已过期"))
	}
	return nil
}
