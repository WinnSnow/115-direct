package tvbox

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

type line struct {
	Name, Group, URL string
	provider         string
	preferred        bool   // computed during publication, not part of the upstream cache
	Label            string `json:",omitempty"`
	Logo             string `json:",omitempty"`
	TVGID            string `json:",omitempty"`
	UA               string `json:",omitempty"`
	Referer          string `json:",omitempty"`
	Origin           string `json:",omitempty"`
}

type playlist struct {
	Key     string
	Rows    []line
	Guides  []string
	Skipped int
}

func document(data []byte) []byte {
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	if !utf8.Valid(data) {
		if converted, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data); err == nil {
			return converted
		}
	}
	return data
}

func field(m map[string]any, key string) string {
	switch x := m[key].(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	}
	return ""
}

func array(v any) []any {
	a, _ := v.([]any)
	return a
}

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func parseJSON(b []byte) (any, error) {
	if !json.Valid(b) {
		b = withoutJSONComments(b)
		if !json.Valid(b) {
			return nil, errJSON
		}
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var doc any
	if err := d.Decode(&doc); err != nil {
		return nil, errors.New("JSON 配置读取失败")
	}
	return doc, nil
}

func first(ss ...string) string {
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

func (p *playlist) guide(base, locations string) {
	for _, raw := range strings.Split(locations, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.ContainsAny(raw, "{}") { // TVBox API templates are not XMLTV feeds.
			continue
		}
		if loc := resolve(base, raw); strings.HasPrefix(loc, "http://") || strings.HasPrefix(loc, "https://") {
			p.Guides = append(p.Guides, loc)
		}
	}
}

func (p *playlist) add(base, raw string, l line) {
	raw = strings.TrimSpace(raw)
	l.Name = strings.TrimSpace(l.Name)
	l.Group = first(l.Group, "其他")
	l.URL = resolve(base, raw)
	u, err := url.Parse(l.URL)
	if raw == "" || err != nil || u.Hostname() == "" || l.Name == "" ||
		strings.ContainsAny(raw, "\r\n\x00") || len(l.URL) > 8192 || len(l.Name) > 512 || len(l.Group) > 512 ||
		strings.IndexFunc(l.UA+l.Referer+l.Origin, unicode.IsControl) >= 0 ||
		len(l.UA)+len(l.Referer)+len(l.Origin)+len(l.TVGID)+len(l.Logo)+len(l.Label) > 8192 {
		p.Skipped++
		return
	}
	switch u.Scheme {
	case "http", "https", "rtmp", "rtmps", "rtsp", "rtp", "udp":
		p.Rows = append(p.Rows, l)
	default:
		p.Skipped++
	}
}

func (p *playlist) addLabelled(base, raw string, l line) {
	// The TVBox $label convention applies to TXT and JSON, never to M3U
	// (where '$' may be a literal character in a signed URL).
	if i := strings.LastIndexByte(raw, '$'); i > 0 && !strings.ContainsAny(raw[i+1:], "/?=&") {
		l.Label, raw = raw[i+1:], raw[:i]
	}
	p.add(base, raw, l)
}

// Whitelist three transport fields. Prefer the exact key and otherwise pick
// deterministically even if a provider sends conflicting case variants.
func headerValue(m map[string]any, key string) string {
	if _, ok := m[key]; !ok {
		match := ""
		for k := range m {
			if strings.EqualFold(k, key) && (match == "" || k < match) {
				match = k
			}
		}
		if match == "" {
			return ""
		}
		key = match
	}
	value, _ := m[key].(string)
	if strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "\x00" // reject the row; never strip an injection into a valid header
	}
	return strings.TrimSpace(value)
}

func applyHeaders(row *line, m map[string]any) {
	h := object(m["header"])
	if h == nil {
		h = object(m["headers"])
	}
	row.UA = first(headerValue(m, "ua"), headerValue(h, "User-Agent"), row.UA)
	row.Referer = first(headerValue(m, "referer"), headerValue(h, "Referer"), row.Referer)
	row.Origin = first(headerValue(m, "origin"), headerValue(h, "Origin"), row.Origin)
}

// Parse exactly the same identity when importing and when editing inline lists.
func jsonLine(base string, group, channel map[string]any, l line) line {
	l.Group = first(field(group, "group"), field(group, "name"), l.Group)
	l.Name = field(channel, "name")
	l.Logo = resolve(base, field(channel, "logo"))
	l.TVGID = first(field(channel, "tvgId"), field(channel, "tvg-id"))
	applyHeaders(&l, group)
	applyHeaders(&l, channel)
	return l
}

// Older TVBox uses group/channels, newer LiveConfig uses name/channel.
func (p *playlist) groups(base string, groups []any, defaults line) {
	for _, item := range groups {
		g := object(item)
		channels := array(g["channel"])
		if len(channels) == 0 {
			channels = array(g["channels"])
		}
		for _, v := range channels {
			c := object(v)
			l := jsonLine(base, g, c, defaults)
			urls := array(c["urls"])
			if len(urls) == 0 {
				urls = []any{field(c, "url")}
			}
			for _, v := range urls {
				raw, _ := v.(string)
				p.addLabelled(base, raw, l)
			}
			p.guide(base, field(c, "epg"))
		}
	}
}

var attributes = regexp.MustCompile(`([A-Za-z0-9_-]+)\s*=\s*"([^"]*)"`)

func attrs(text string) map[string]string {
	m := map[string]string{}
	for _, a := range attributes.FindAllStringSubmatch(text, -1) {
		m[strings.ToLower(a[1])] = strings.TrimSpace(a[2])
	}
	return m
}

func extInf(raw string, base string, defaults line) line {
	var quoted bool
	for i, ch := range raw {
		if ch == '"' {
			quoted = !quoted
		}
		if ch == ',' && !quoted {
			defaults.Name, raw = strings.TrimSpace(raw[i+1:]), raw[:i]
			break
		}
	}
	a := attrs(raw)
	defaults.Name = first(defaults.Name, a["tvg-name"], a["tvg-id"])
	defaults.Group = first(a["group-title"], defaults.Group)
	defaults.TVGID, defaults.Logo = a["tvg-id"], resolve(base, a["tvg-logo"])
	defaults.UA = first(a["http-user-agent"], defaults.UA)
	defaults.Referer = first(a["http-referer"], a["http-referrer"], defaults.Referer)
	defaults.Origin = first(a["http-origin"], defaults.Origin)
	return defaults
}

func setOption(l *line, key, value string) {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "ua", "http-user-agent":
		l.UA = strings.TrimSpace(value)
	case "referer", "http-referrer", "http-referer":
		l.Referer = strings.TrimSpace(value)
	case "origin", "http-origin":
		l.Origin = strings.TrimSpace(value)
	}
}

func parsePlaylist(b []byte, base string, defaults line) (playlist, string, error) {
	var p playlist
	b = playlistDocument(b)
	if len(b) == 0 {
		return p, "", errors.New("直播列表为空")
	}
	format := "txt"
	switch b[0] {
	case '<':
		return p, "", errHTML
	case '[', '{':
		v, err := parseJSON(b)
		if err != nil {
			return p, "", err
		}
		format = "json"
		if groups := array(v); groups != nil {
			p.groups(base, groups, defaults)
		} else {
			root := object(v)
			applyHeaders(&defaults, root)
			p.groups(base, array(root["groups"]), defaults)
			for _, src := range array(root["lives"]) {
				live := object(src)
				d := defaults
				applyHeaders(&d, live)
				p.groups(base, []any{live}, d)
				p.groups(base, array(live["groups"]), d)
				p.guide(base, field(live, "epg"))
			}
		}
	default:
		upper := bytes.ToUpper(b)
		if bytes.Contains(upper, []byte("#EXT-X-TARGETDURATION")) || bytes.Contains(upper, []byte("#EXT-X-STREAM-INF")) ||
			bytes.Contains(upper, []byte("#EXT-X-MEDIA-SEQUENCE")) {
			return p, "", errors.New("这是视频 HLS 清单，请填写频道列表而不是单个播放地址")
		}
		if bytes.Contains(upper, []byte("#EXTM3U")) || bytes.Contains(upper, []byte("#EXTINF:")) {
			format = "m3u"
		}
		scan := bufio.NewScanner(bytes.NewReader(b))
		scan.Buffer(make([]byte, 4096), 128<<10)
		var pending *line
		for scan.Scan() {
			s := strings.TrimSpace(scan.Text())
			if s == "" {
				continue
			}
			if format == "m3u" {
				tag, _, _ := strings.Cut(s, ":")
				switch {
				case len(s) >= 7 && strings.EqualFold(s[:7], "#EXTM3U"):
					a := attrs(s)
					p.guide(base, first(a["x-tvg-url"], a["url-tvg"], a["tvg-url"]))
				case strings.EqualFold(tag, "#EXTINF"):
					if pending != nil {
						p.Skipped++
					}
					item := extInf(s, base, defaults)
					pending = &item
				case pending != nil && strings.EqualFold(tag, "#EXTVLCOPT"):
					key, value, _ := strings.Cut(strings.TrimPrefix(s, tag+":"), "=")
					setOption(pending, key, value)
				case pending != nil && !strings.HasPrefix(s, "#"):
					p.add(base, s, *pending)
					pending = nil
				}
				continue
			}
			if strings.HasPrefix(s, "#") {
				continue
			}
			name, raw, ok := strings.Cut(s, ",")
			if !ok {
				key, value, _ := strings.Cut(s, "=")
				setOption(&defaults, key, value)
				continue
			}
			if strings.HasPrefix(strings.TrimSpace(raw), "#genre#") {
				defaults.Group = strings.TrimSpace(name)
				continue
			}
			l := defaults
			l.Name = name
			for _, link := range strings.Split(raw, "#") {
				if strings.Contains(link, "://") || strings.HasPrefix(link, "/") || strings.HasPrefix(link, "./") {
					p.addLabelled(base, link, l)
				} else {
					p.Skipped++
				}
			}
		}
		if scan.Err() != nil {
			return p, "", errors.New("直播列表单行过长")
		}
		if pending != nil {
			p.Skipped++
		}
	}
	if len(p.Rows) == 0 {
		return p, "", errors.New("未识别到带播放地址的频道，请检查订阅格式")
	}
	return p, format, nil
}
