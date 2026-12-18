package subtitles

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

const agent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"

func allowedCDN(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Port() != "" && u.Port() != "443" && u.Port() != "80" {
		return false
	}
	for _, suffix := range []string{".115cdn.com", ".115.com", ".anxia.com", ".115cdn.net", ".115img.com", ".115cloud.com"} {
		if strings.HasSuffix(strings.ToLower(u.Hostname()), suffix) {
			return true
		}
	}
	return false
}

func (s *Manager) fetch(ctx context.Context, file pan115.Entry) ([]byte, error) {
	if file.PickCode == "" || file.Size <= 0 || file.Size > maxBytes {
		return nil, errors.New("字幕缺少下载标识或大小超限（8 MiB）")
	}
	if b, err := hex.DecodeString(file.SHA1); err != nil || len(b) != sha1.Size {
		return nil, errors.New("115 未提供有效的字幕 SHA1")
	}
	var err error
	for i := 0; i < 3; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(i) * time.Second):
			}
		}
		if c, ok := s.jobs.Pan.(interface{ RateLimitStatus() pan115.RateLimitStatus }); ok && c.RateLimitStatus().InCooldown {
			return nil, errors.New("115 正在冷却，请稍后重试")
		}
		var b []byte
		b, err = s.attempt(ctx, file)
		if err == nil {
			if int64(len(b)) != file.Size || !strings.EqualFold(fmt.Sprintf("%x", sha1.Sum(b)), file.SHA1) {
				return nil, errors.New("字幕大小或 SHA1 不符，保留本地文件")
			}
			return b, nil
		}
	}
	return nil, err
}

func (s *Manager) attempt(ctx context.Context, file pan115.Entry) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	raw, _, err := s.jobs.Pan.DownloadURL(ctx, file.PickCode, agent)
	if err != nil {
		return nil, errors.New("获取 115 字幕下载地址失败")
	}
	if !allowedCDN(raw) {
		return nil, errors.New("115 返回的字幕地址无效")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, errors.New("字幕请求地址无效")
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", file.Size-1))
	// Do not forward account cookies. Signed links must not enter errors or logs.
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, errors.New("连接 115 字幕服务器失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("字幕服务器返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, file.Size+1))
	if err != nil {
		return nil, errors.New("读取字幕时连接中断")
	}
	return body, nil
}

type directory struct {
	entries []pan115.Entry
	err     error
}
type catalog struct {
	pan   pan115.Provider
	cache map[string]directory
	next  time.Time
}

// A batch lists each ancestor once. No recursive walk of unrelated cloud folders.
func (c *catalog) list(ctx context.Context, cid string) ([]pan115.Entry, error) {
	if d, ok := c.cache[cid]; ok {
		return d.entries, d.err
	}
	if wait := time.Until(c.next); wait > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	c.next = time.Now().Add(300 * time.Millisecond)
	list, err := c.pan.List(ctx, cid)
	if err != nil {
		err = errors.New("读取 115 分类目录失败，请检查账号和网络")
	}
	c.cache[cid] = directory{list, err}
	return list, err
}

func (c *catalog) folder(ctx context.Context, root, rel string) ([]pan115.Entry, error) {
	if root == "" || !filepath.IsLocal(rel) {
		return nil, errors.New("115 分类目录或来源路径无效")
	}
	cid := root
	parent := filepath.Dir(rel)
	if parent != "." {
		for _, seg := range strings.Split(filepath.ToSlash(parent), "/") {
			rows, err := c.list(ctx, cid)
			if err != nil {
				return nil, err
			}
			found := ""
			for _, r := range rows {
				if r.Directory && r.Name == seg {
					if found != "" {
						return nil, errors.New("115 存在同名目录，已跳过")
					}
					found = r.ID
				}
			}
			if found == "" {
				return nil, errors.New("未找到 115 来源目录，请先同步媒体映射")
			}
			cid = found
		}
	}
	return c.list(ctx, cid)
}

var suffixRE = regexp.MustCompile(`(?i)^([. _\-\[\]()]+(chi|zho|chs|cht|zh|cn|hans|hant|hk|tw|chseng|chteng|tweng|cneng|zheng|chinese|简体|繁体|简中|繁中|简英|繁英|中英|双语|中文|英中|英文|en|eng|english|ja|jpn|jp|ko|kor|sdh|forced|default|cc|简体中文|繁體中文|简体双语|繁体双语|簡體|繁體|簡中|繁中|簡英|雙語|sub|fr|fre|fra|es|spa|de|ger|deu|it|ita|pt|por|ru|rus|ar|ara|th|tha|vi|vie|id|ind))+[\])]*$`)

func stem(n string) string { return strings.TrimSuffix(n, filepath.Ext(n)) }
func matches(base, sidecar string) bool {
	base = strings.ToLower(base)
	sub := strings.ToLower(stem(sidecar))
	return base != "" && (sub == base || strings.HasPrefix(sub, base) && suffixRE.MatchString(sub[len(base):]))
}

// A season number alone cannot distinguish re-edits of one episode. Retain
// the pending STRM stem as an alias for videos renamed after an RSS import.
func candidates(m store.MediaEntry, l store.MediaLink, files []pan115.Entry, opts Settings) ([]pan115.Entry, error) {
	var video *pan115.Entry
	for i := range files {
		if files[i].ID == m.RemoteID && !files[i].Directory {
			video = &files[i]
			break
		}
	}
	if video == nil || m.SHA1 != "" && !strings.EqualFold(video.SHA1, m.SHA1) || video.Name != m.Name {
		return nil, errors.New("115 视频版本或名称已变化，请先同步媒体映射")
	}
	bases := []string{stem(video.Name)}
	if alias := stem(filepath.Base(l.SourcePath)); l.SourcePath != "" && alias != "" && !strings.EqualFold(alias, bases[0]) {
		bases = append(bases, alias)
	}
	// Include retired video files still present on 115. A filename shared
	// by two cuts (including .mkv vs .mp4) is not a safe match for either.
	var others []string
	for _, f := range files {
		if !f.Directory && f.ID != m.RemoteID && isVideo(f.Name) {
			others = append(others, stem(f.Name))
		}
	}
	var out []pan115.Entry
	seen := map[string]bool{}
	for _, f := range files {
		if f.Directory || f.ID == "" || !slices.Contains(opts.Formats, strings.ToLower(strings.TrimPrefix(filepath.Ext(f.Name), "."))) {
			continue
		}
		for _, base := range bases {
			if !matches(base, f.Name) {
				continue
			}
			if slices.ContainsFunc(others, func(b string) bool { return matches(b, f.Name) }) {
				break
			}
			key := strings.ToUpper(f.SHA1)
			if key == "" {
				key = f.ID
			}
			if !seen[key] {
				out = append(out, f)
				seen[key] = true
			}
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func isVideo(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mkv", ".avi", ".mp4", ".mov", ".m4v", ".ts", ".m2ts", ".wmv", ".iso", ".flv", ".webm":
		return true
	}
	return false
}
