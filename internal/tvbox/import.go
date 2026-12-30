package tvbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
)

type feed struct {
	ID, Name, URL string
	Config        json.RawMessage `json:",omitempty"`
	// Literal input fingerprint -> current review ID, never a playback grant.
	MOVVODInputs map[string]string `json:",omitempty"`
	LiveCount    int
	Lists        []playlist
}

type source struct {
	ID, Name, URL  string
	Inline         string `json:",omitempty"`
	Enabled        bool
	Kind           string
	DisabledSites  []string               `json:",omitempty"`
	DisabledLines  map[string]bool        `json:",omitempty"`
	Checks         map[string]CheckResult `json:",omitempty"`
	PreferredLives map[string]string      `json:",omitempty"`
	MOVLivePairs   []MOVLivePair          `json:",omitempty"`
	MOVVODReviews  map[string]string      `json:",omitempty"`
	CheckedAt      time.Time
	UpdatedAt      time.Time
	LastError      string `json:",omitempty"`
	Warnings       []string
	Feeds          []feed
	Guide          *guide
}

func stableID(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:12])
}

func suggestedName(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "本地订阅"
	}
	name := path.Base(u.Path)
	if name == "/" || name == "." || len(name) > 100 {
		return u.Hostname()
	}
	return first(strings.TrimSuffix(name, path.Ext(name)), u.Hostname())
}

func marshal(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil
	}
	return bytes.TrimRight(b.Bytes(), "\n")
}

// Rehosting a config changes the meaning of "./". Rebase references without
// rewriting class names, script content, or unknown scalar fields.
func rebase(v any, base string, depth int, parent string) error {
	if depth > 64 {
		return errors.New("配置嵌套过深")
	}
	ref := func(s string) string {
		if strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") || strings.HasPrefix(s, "/") {
			link, suffix, has := strings.Cut(s, ";md5;")
			res := resolve(base, link)
			if has {
				res += ";md5;" + suffix
			}
			return res
		}
		return s
	}
	switch value := v.(type) {
	case map[string]any:
		for key, child := range value {
			if str, ok := child.(string); ok {
				switch key {
				case "url", "spider", "jar", "api", "ext", "playUrl", "epg", "logo", "wallpaper", "json", "config":
					value[key] = ref(str)
				}
			} else if err := rebase(child, base, depth+1, key); err != nil {
				return err
			}
		}
	case []any:
		for i, item := range value {
			if str, ok := item.(string); ok {
				switch parent {
				case "urls", "headers", "doh", "proxy", "rules":
					value[i] = ref(str)
				}
			} else if err := rebase(item, base, depth+1, parent); err != nil {
				return err
			}
		}
	}
	return nil
}

func siteContainer(doc map[string]any) map[string]any {
	if video := object(doc["video"]); array(video["sites"]) != nil {
		return video
	}
	return doc
}

func (im *importer) warn(text string) {
	if len(im.warnings) < 10 && !slices.Contains(im.warnings, text) {
		im.warnings = append(im.warnings, text)
	}
}

func liveKey(feedID string, v map[string]any) string {
	return stableID(feedID, field(v, "url"), first(field(v, "name"), field(v, "group")))
}

func (im *importer) loadLive(f *feed, previous feed, v map[string]any, base string) {
	var d line
	applyHeaders(&d, v)
	d.Group = field(v, "name")
	raw := field(v, "url")
	key := liveKey(f.ID, v)
	p := playlist{Key: key}
	p.groups(base, []any{v}, d)
	p.groups(base, array(v["groups"]), d)
	if len(p.Rows) == 0 && raw != "" && field(v, "api") == "" && !strings.HasPrefix(raw, "proxy://") {
		// Fetch channel lists only, never an individual channel's URL.
		loc := resolve(base, raw)
		b, final, err := im.fetch(loc, d.UA, false)
		if err == nil {
			p, _, err = parsePlaylist(b, final, d)
			p.Key = key
		}
		if err != nil {
			for _, cached := range previous.Lists {
				if cached.Key == key {
					im.warn("直播列表更新失败，已保留上次结果：" + err.Error())
					f.Lists = append(f.Lists, cached)
					return
				}
			}
			im.warn("直播列表未导入：" + err.Error())
			return
		}
	}
	if len(p.Rows) == 0 {
		im.warn("部分直播配置依赖客户端解析，已保留在原仓")
		return
	}
	p.guide(base, field(v, "epg"))
	f.Lists = append(f.Lists, p)
}

func (im *importer) readFeed(src *source, old map[string]feed, name, loc string, inline []byte, depth int) error {
	if depth > 3 || len(im.seen) >= 48 {
		return errors.New("多仓嵌套或数量超出限制")
	}
	if im.seen[loc] {
		return errors.New("重复或循环引用的订阅")
	}
	im.seen[loc] = true
	b, base := inline, loc
	if len(b) > maxDocument {
		return errors.New("订阅超过大小限制")
	}
	if len(inline) == 0 {
		var err error
		b, base, err = im.fetch(loc, "", false)
		if err != nil {
			return err
		}
	}
	b = playlistDocument(b)
	if len(b) == 0 {
		return errors.New("订阅内容为空")
	}
	f := feed{ID: stableID(src.ID, loc), Name: name, URL: loc}
	if b[0] != '{' {
		list, format, err := parsePlaylist(b, base, line{})
		if err != nil {
			return err
		}
		if depth == 0 {
			src.Kind = format
		}
		f.LiveCount, f.Lists = 1, []playlist{list}
		src.Feeds = append(src.Feeds, f)
		return nil
	}
	v, err := parseJSON(b)
	if err != nil {
		return err
	}
	doc := object(v)
	f.prepareMOVVOD(old[f.ID], doc, b)
	if err := rebase(doc, base, 0, ""); err != nil {
		return err
	}
	if links := array(doc["urls"]); len(links) > 0 {
		if depth == 0 {
			src.Kind = "depot"
		}
		start := len(src.Feeds)
		for _, entry := range links {
			m := object(entry)
			link := resolve(base, field(m, "url"))
			if link == "" {
				continue
			}
			if len(src.Feeds) >= 48 || im.ctx.Err() != nil {
				im.warn("订阅数量或更新时间达到上限")
				break
			}
			before := len(src.Feeds)
			err := im.readFeed(src, old, first(field(m, "name"), suggestedName(link)), link, nil, depth+1)
			if err != nil && len(src.Feeds) == before {
				id := stableID(src.ID, link)
				if cached, ok := old[id]; ok && !slices.ContainsFunc(src.Feeds, func(f feed) bool { return f.ID == id }) {
					src.Feeds = append(src.Feeds, cached)
					im.warn("部分子仓使用上次缓存：" + err.Error())
				} else {
					im.warn("已跳过部分子仓：" + err.Error())
				}
			}
		}
		if len(src.Feeds) == start {
			return errors.New("多仓中没有可读取的子仓")
		}
		return nil
	}
	lives := array(doc["lives"])
	sites := array(siteContainer(doc)["sites"])
	if len(lives) == 0 && len(array(doc["groups"])) == 0 && !slices.ContainsFunc(sites, func(entry any) bool {
		return siteKey(object(entry)) != ""
	}) {
		return errors.New("不是 TVBox 配置，未找到站点、子仓或直播列表")
	}
	if len(sites) > 3000 || len(lives) > 1000 {
		return errors.New("站点或直播列表数量超出限制")
	}
	if depth == 0 {
		src.Kind = "config"
		if len(sites) == 0 {
			src.Kind = "json"
		}
	}
	// Keep the entire configuration, including spider, parses, flags, headers,
	// rules and fields understood only by the subscribing client.
	if len(sites) != 0 || len(lives) != 0 {
		f.Config = marshal(doc)
	}
	f.LiveCount = len(lives)
	if len(array(doc["groups"])) != 0 {
		f.LiveCount++
		im.loadLive(&f, old[f.ID], doc, base)
	}
	for _, live := range lives {
		im.loadLive(&f, old[f.ID], object(live), base)
	}
	if len(sites) == 0 && len(f.Lists) == 0 && len(old[f.ID].Lists) > 0 {
		return errors.New("直播源未返回可用列表")
	}
	src.Feeds = append(src.Feeds, f)
	return nil
}

func importSource(ctx context.Context, client *http.Client, src source) (source, error) {
	work, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	im := importer{ctx: work, http: client, seen: make(map[string]bool)}
	old := make(map[string]feed, len(src.Feeds))
	for _, f := range src.Feeds {
		old[f.ID] = f
	}
	src.Feeds = nil
	if err := im.readFeed(&src, old, src.Name, src.URL, []byte(src.Inline), 0); err != nil {
		return source{}, err
	}
	var guides []string
	rows, size := 0, 0
	for _, f := range src.Feeds {
		size += len(f.Config)
		for _, list := range f.Lists {
			for _, loc := range list.Guides {
				if len(guides) < 6 && !slices.Contains(guides, loc) {
					guides = append(guides, loc)
				}
			}
			rows += len(list.Rows)
			for _, l := range list.Rows {
				size += len(l.Name) + len(l.URL) + len(l.UA) + len(l.Group) + len(l.Referer) + len(l.Logo) + len(l.Origin) + len(l.TVGID) + len(l.Label) + 128
			}
		}
	}
	if size > 12<<20 || rows > 25000 {
		return source{}, fmt.Errorf("订阅过大，请拆分后导入（共 %d 条线路）", rows)
	}
	src.Guide = im.selectGuide(guides, src.Guide)
	src.Warnings, src.LastError = im.warnings, ""
	src.CheckedAt = time.Now().UTC()
	src.UpdatedAt = src.CheckedAt
	pruneChecks(&src, old)
	return src, nil
}
