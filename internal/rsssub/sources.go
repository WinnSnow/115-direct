package rsssub

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type SourceMeta struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Category       string `json:"category"` // anime | general | tv
	Description    string `json:"description"`
	SupportsSearch bool   `json:"supports_search"`
	DefaultEnabled bool   `json:"default_enabled"`
}

var builtinSources = []SourceMeta{
	{
		ID:             "pansou",
		Name:           "PanSou 盘搜",
		Category:       "general",
		Description:    "局域网 PanSou 聚合搜索（115 分享秒转存 + 磁力，覆盖 108 频道与 70 插件）",
		SupportsSearch: true,
		DefaultEnabled: true,
	},
	{
		ID:             "tg",
		Name:           "TG 公开频道",
		Category:       "general",
		Description:    "直连公开 TG 频道（QukanMovie、Lsp115 自动解 telegra.ph），内置广告过滤",
		SupportsSearch: true,
		DefaultEnabled: true,
	},
	{
		ID:             "mikan",
		Name:           "蜜柑计划 Mikan",
		Category:       "anime",
		Description:    "国漫/日漫主力源，压制组与集数最规整（自动容错 mikanime.tv 镜像）",
		SupportsSearch: true,
		DefaultEnabled: true,
	},
	{
		ID:             "acgnx",
		Name:           "AcgnX 末日动漫",
		Category:       "anime",
		Description:    "国漫/日漫直出标准磁力链接，响应快",
		SupportsSearch: true,
		DefaultEnabled: true,
	},
	{
		ID:             "nyaa",
		Name:           "Nyaa",
		Category:       "anime",
		Description:    "4K 国漫（GM-Team）、日漫与亚洲剧集覆盖最全",
		SupportsSearch: true,
		DefaultEnabled: true,
	},
	{
		ID:             "bt4g",
		Name:           "BT4G 全网磁力",
		Category:       "general",
		Description:    "电影、4K 国产剧、美剧与国漫综合磁力聚合源",
		SupportsSearch: true,
		DefaultEnabled: true,
	},
	{
		ID:             "dmhy",
		Name:           "动漫花园 DMHY",
		Category:       "anime",
		Description:    "老牌动漫资源库，直出磁力（单次 XML 较大）",
		SupportsSearch: true,
		DefaultEnabled: false,
	},
	{
		ID:             "comicat",
		Name:           "漫猫 Comicat",
		Category:       "anime",
		Description:    "动漫/国漫稳定备用镜像源",
		SupportsSearch: true,
		DefaultEnabled: false,
	},
	{
		ID:             "eztv",
		Name:           "EZTV 美剧",
		Category:       "tv",
		Description:    "欧美剧集实时更新源（支持本地关键词过滤）",
		SupportsSearch: false,
		DefaultEnabled: false,
	},
	{
		ID:             "yts",
		Name:           "YTS 电影",
		Category:       "general",
		Description:    "欧美 4K/1080p 电影压制版专属源（支持英文片名搜索）",
		SupportsSearch: true,
		DefaultEnabled: false,
	},
}

func BuiltinSources() []SourceMeta {
	out := make([]SourceMeta, len(builtinSources))
	copy(out, builtinSources)
	return out
}

func DefaultSourceIDs() []string {
	var out []string
	for _, s := range builtinSources {
		if s.DefaultEnabled {
			out = append(out, s.ID)
		}
	}
	return out
}

func sourceName(id string) string {
	for _, s := range builtinSources {
		if s.ID == id {
			return s.Name
		}
	}
	if id == "custom" {
		return "自定义 RSS"
	}
	return id
}

func buildSourceURLs(sourceID, query string) ([]string, bool) {
	q := strings.TrimSpace(query)
	esc := url.QueryEscape(q)
	switch sourceID {
	case "mikan":
		if q == "" {
			return []string{
				"https://mikanani.me/RSS/Classic",
				"https://mikanime.tv/RSS/Classic",
			}, false
		}
		return []string{
			"https://mikanani.me/RSS/Search?searchstr=" + esc,
			"https://mikanime.tv/RSS/Search?searchstr=" + esc,
		}, false
	case "acgnx":
		if q == "" {
			return []string{"https://share.acgnx.se/rss.xml"}, false
		}
		return []string{"https://share.acgnx.se/rss.xml?keyword=" + esc}, false
	case "nyaa":
		if q == "" {
			return []string{"https://nyaa.si/?page=rss&c=0_0&f=0"}, false
		}
		return []string{"https://nyaa.si/?page=rss&q=" + esc + "&c=0_0&f=0"}, false
	case "bt4g":
		if q == "" {
			return []string{"https://bt4gprx.com/search?q=2160p&page=rss"}, false
		}
		return []string{"https://bt4gprx.com/search?q=" + esc + "&page=rss"}, false
	case "dmhy":
		if q == "" {
			return []string{"https://share.dmhy.org/topics/rss/rss.xml"}, false
		}
		return []string{"https://share.dmhy.org/topics/rss/rss.xml?keyword=" + esc}, false
	case "comicat":
		if q == "" {
			return []string{"https://www.comicat.org/rss.xml"}, false
		}
		return []string{"https://www.comicat.org/rss-" + url.PathEscape(q) + ".xml"}, false
	case "eztv":
		return []string{"https://eztvx.to/ezrss.xml"}, true // client-side filter when query set
	case "yts":
		if q == "" {
			return []string{"https://yts.lt/rss/0/2160p/all/0/en"}, false
		}
		return []string{"https://yts.lt/rss/" + url.PathEscape(q) + "/all/all/0/en"}, false
	default:
		return nil, false
	}
}

type RawFeedItem struct {
	Kind         string // magnet | share115
	SourceID     string
	SourceName   string
	Title        string
	SearchText   string // optional plain-text description/subtitle used for local keyword matching
	Link         string
	Magnet       string
	TorrentURL   string // server-side only (may contain PT passkey); resolved on-demand to pure infoHash magnet
	ShareURL     string
	ShareCode    string
	InfoHash     string // 40-hex for magnet, "115:<shareid>" for share115, "torrent:<key>" for deferred .torrent
	PubDate      *time.Time
	SizeBytes    int64
	TMDBHintKind string
	TMDBHintID   int64
}

type xmlRSS struct {
	Channel struct {
		Items []xmlRSSItem `xml:"item"`
	} `xml:"channel"`
	Entries []xmlAtomEntry `xml:"entry"`
}

type xmlEnclosure struct {
	URL    string `xml:"url,attr"`
	Length int64  `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

type xmlTorznabAttr struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

type xmlRSSItem struct {
	Title        string           `xml:"title"`
	Link         string           `xml:"link"`
	GUID         string           `xml:"guid"`
	Description  string           `xml:"description"`
	PubDate      string           `xml:"pubDate"`
	Size         int64            `xml:"size"`
	Enclosure    []xmlEnclosure   `xml:"enclosure"`
	TorznabAttrs []xmlTorznabAttr `xml:"attr"`
	InfoHash     string           `xml:"infoHash"`
	MagnetURI    string           `xml:"magnetURI"`
	Torrent      struct {
		InfoHash      string `xml:"infoHash"`
		MagnetURI     string `xml:"magnetURI"`
		ContentLength int64  `xml:"contentLength"`
		PubDate       string `xml:"pubDate"`
	} `xml:"torrent"`
}

type xmlAtomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type xmlAtomEntry struct {
	Title   string        `xml:"title"`
	ID      string        `xml:"id"`
	Updated string        `xml:"updated"`
	Links   []xmlAtomLink `xml:"link"`
	Summary string        `xml:"summary"`
}

var (
	btihHexRE    = regexp.MustCompile(`(?i)urn:btih:([0-9a-f]{40})\b`)
	btihBase32RE = regexp.MustCompile(`(?i)urn:btih:([a-z2-7]{32})\b`)
	urlHashHexRE = regexp.MustCompile(`(?i)(?:hash=|/Episode/|/show-|/Download/[^/]+/|/torrent/download/)([0-9a-f]{40})\b`)
	bareHex40RE  = regexp.MustCompile(`(?i)\b([0-9a-f]{40})\b`)
	magnetRawRE  = regexp.MustCompile(`(?i)magnet:\?xt=urn:btih:[A-Za-z0-9]{32,40}[^\s"'<>]*`)
)

// CanonicalInfoHash converts a 40-char hex or 32-char base32 BTIH hash into canonical lowercase 40-char hex.
func CanonicalInfoHash(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) == 40 {
		if _, err := hex.DecodeString(s); err == nil {
			return strings.ToLower(s)
		}
	}
	if len(s) == 32 {
		decoded, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(s))
		if err == nil && len(decoded) == 20 {
			return hex.EncodeToString(decoded)
		}
	}
	return ""
}

// ExtractMagnetAndHash resolves a canonical 40-char hex infoHash and usable magnet URI
// from RSS item fields (direct magnet, infoHash tag, Mikan/Comicat torrent URL, etc.).
func ExtractMagnetAndHash(title string, explicitHash string, candidates ...string) (string, string) {
	if h := CanonicalInfoHash(explicitHash); h != "" {
		// Check if any candidate is already a full magnet URI with trackers for this hash
		for _, c := range candidates {
			if m := magnetRawRE.FindString(c); m != "" {
				if mh := extractHashFromMagnet(m); mh == h {
					return normalizeMagnet(h, title, m), h
				}
			}
		}
		return buildMagnet(h, title), h
	}
	for _, c := range candidates {
		if m := magnetRawRE.FindString(c); m != "" {
			if h := extractHashFromMagnet(m); h != "" {
				return normalizeMagnet(h, title, m), h
			}
		}
	}
	for _, c := range candidates {
		if m := urlHashHexRE.FindStringSubmatch(c); len(m) == 2 {
			if h := CanonicalInfoHash(m[1]); h != "" {
				return buildMagnet(h, title), h
			}
		}
	}
	for _, c := range candidates {
		if strings.Contains(strings.ToLower(c), ".torrent") || strings.Contains(strings.ToLower(c), "hash=") {
			if m := bareHex40RE.FindStringSubmatch(c); len(m) == 2 {
				if h := CanonicalInfoHash(m[1]); h != "" {
					return buildMagnet(h, title), h
				}
			}
		}
	}
	return "", ""
}

func extractHashFromMagnet(magnet string) string {
	if m := btihHexRE.FindStringSubmatch(magnet); len(m) == 2 {
		return CanonicalInfoHash(m[1])
	}
	if m := btihBase32RE.FindStringSubmatch(magnet); len(m) == 2 {
		return CanonicalInfoHash(m[1])
	}
	return ""
}

func buildMagnet(infoHash, title string) string {
	if strings.TrimSpace(title) == "" {
		return "magnet:?xt=urn:btih:" + infoHash
	}
	return "magnet:?xt=urn:btih:" + infoHash + "&dn=" + url.QueryEscape(strings.TrimSpace(title))
}

func normalizeMagnet(infoHash, title, original string) string {
	// Always ensure canonical 40-char hex BTIH so 115 offline accepts Base32 magnets reliably.
	if m := btihBase32RE.FindStringSubmatch(original); len(m) == 2 {
		return btihBase32RE.ReplaceAllString(original, "urn:btih:"+infoHash)
	}
	if strings.TrimSpace(original) != "" {
		return strings.TrimSpace(original)
	}
	return buildMagnet(infoHash, title)
}

func parseRSSDate(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	layouts := []string{
		time.RFC1123Z,
		time.RFC1123,
		time.RFC3339,
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon,2 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 MST",
		"Mon,2 Jan 2006 15:04:05 MST",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

func stripHTMLSummary(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = htmlTagRE.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) > 400 {
		s = string(runes[:400])
	}
	return s
}

func isLikelyTorrentDownloadURL(rawURL, mimeType string) bool {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return false
	}
	low := strings.ToLower(u)
	if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
		return false
	}
	if strings.Contains(strings.ToLower(mimeType), "bittorrent") {
		return true
	}
	return strings.Contains(low, ".torrent") || strings.Contains(low, "download.php") || strings.Contains(low, "/download/") || strings.Contains(low, "/dl/")
}

// deferredTorrentKey generates a deterministic, secret-free deduplication key ("torrent:<24-hex>").
// It prefers a stable <guid>/<link> (e.g. https://audiences.me/details.php?id=12345) over
// Jackett's /dl/?path=CfDJ8... enclosure URL whose ASP.NET DataProtection IV changes per request.
func deferredTorrentKey(sourceID, rawURL, guid, link string) string {
	pick := ""
	for _, cand := range []string{strings.TrimSpace(guid), strings.TrimSpace(link)} {
		if cand == "" {
			continue
		}
		low := strings.ToLower(cand)
		if strings.Contains(low, "/dl/") && strings.Contains(low, "path=") {
			continue
		}
		pick = cand
		break
	}
	if pick == "" {
		pick = strings.TrimSpace(rawURL)
	}
	masked, _ := MaskRSSURL(pick)
	if !strings.HasPrefix(strings.ToLower(masked), "http://") && !strings.HasPrefix(strings.ToLower(masked), "https://") {
		if u, err := url.Parse(strings.TrimSpace(rawURL)); err == nil && u.Host != "" {
			masked = strings.ToLower(u.Host) + "|" + masked
		} else if sourceID != "" {
			masked = strings.ToLower(sourceID) + "|" + masked
		}
	}
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(masked))))
	return "torrent:" + hex.EncodeToString(sum[:12])
}

func stripMagnetTrackers(magnet, title string) string {
	if h := extractHashFromMagnet(magnet); h != "" {
		return buildMagnet(h, title)
	}
	return magnet
}

func parseFeedXML(sourceID, sourceLabel string, body []byte) ([]RawFeedItem, error) {
	return parseFeedXMLWithOptions(sourceID, sourceLabel, body, false)
}

func parseFeedXMLWithOptions(sourceID, sourceLabel string, body []byte, stripTrackers bool) ([]RawFeedItem, error) {
	var doc xmlRSS
	dec := xml.NewDecoder(strings.NewReader(string(body)))
	dec.Strict = false
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("解析 RSS XML 失败: %w", err)
	}
	out := make([]RawFeedItem, 0, len(doc.Channel.Items)+len(doc.Entries))
	for _, it := range doc.Channel.Items {
		title := strings.TrimSpace(it.Title)
		if title == "" {
			continue
		}
		cands := []string{it.MagnetURI, it.Torrent.MagnetURI, it.Link, it.GUID, it.Description}
		var size int64 = it.Torrent.ContentLength
		if size == 0 && it.Size > 0 {
			size = it.Size
		}
		var torrentURL string
		for _, enc := range it.Enclosure {
			cands = append([]string{enc.URL}, cands...)
			if enc.Length > 0 && size == 0 {
				size = enc.Length
			}
			if torrentURL == "" && isLikelyTorrentDownloadURL(enc.URL, enc.Type) {
				torrentURL = strings.TrimSpace(enc.URL)
			}
		}
		explicitHash := strings.TrimSpace(it.InfoHash)
		if explicitHash == "" {
			explicitHash = strings.TrimSpace(it.Torrent.InfoHash)
		}
		for _, attr := range it.TorznabAttrs {
			switch strings.ToLower(strings.TrimSpace(attr.Name)) {
			case "infohash":
				if explicitHash == "" {
					if h := CanonicalInfoHash(attr.Value); h != "" {
						explicitHash = h
					}
				}
			case "magneturl":
				if v := strings.TrimSpace(attr.Value); v != "" {
					cands = append([]string{v}, cands...)
				}
			case "size":
				if size == 0 {
					if n, pErr := strconv.ParseInt(strings.TrimSpace(attr.Value), 10, 64); pErr == nil && n > 0 {
						size = n
					}
				}
			}
		}
		if torrentURL == "" && isLikelyTorrentDownloadURL(it.Link, "") {
			torrentURL = strings.TrimSpace(it.Link)
		}
		// NexusPHP / PTTime feeds frequently put the bare 40-char hex infoHash directly in <guid>.
		if explicitHash == "" {
			if gh := CanonicalInfoHash(it.GUID); gh != "" {
				explicitHash = gh
			}
		}
		cleanTitle := strings.TrimSpace(inlinePromoPrefixRE.ReplaceAllString(title, ""))
		magnet, hash := ExtractMagnetAndHash(cleanTitle, explicitHash, cands...)
		if hash != "" && stripTrackers {
			magnet = buildMagnet(hash, cleanTitle)
		}
		if hash == "" && torrentURL != "" {
			hash = deferredTorrentKey(sourceID, torrentURL, it.GUID, it.Link)
		}
		if hash == "" {
			continue
		}
		pub := parseRSSDate(it.PubDate)
		if pub == nil {
			pub = parseRSSDate(it.Torrent.PubDate)
		}
		safeLink, _ := MaskRSSURL(strings.TrimSpace(it.Link))
		item := RawFeedItem{
			Kind:       "magnet",
			SourceID:   sourceID,
			SourceName: sourceLabel,
			Title:      cleanTitle,
			SearchText: stripHTMLSummary(it.Description),
			Link:       safeLink,
			Magnet:     magnet,
			InfoHash:   hash,
			PubDate:    pub,
			SizeBytes:  size,
		}
		if torrentURL != "" {
			item.TorrentURL = torrentURL
		}
		out = append(out, item)
	}
	for _, e := range doc.Entries {
		title := strings.TrimSpace(e.Title)
		if title == "" {
			continue
		}
		cands := []string{e.ID, e.Summary}
		link := ""
		torrentURL := ""
		for _, l := range e.Links {
			if l.Href != "" {
				cands = append([]string{l.Href}, cands...)
				if link == "" {
					link = l.Href
				}
				if torrentURL == "" && (strings.EqualFold(l.Rel, "enclosure") || isLikelyTorrentDownloadURL(l.Href, l.Type)) {
					if isLikelyTorrentDownloadURL(l.Href, l.Type) {
						torrentURL = strings.TrimSpace(l.Href)
					}
				}
			}
		}
		explicitHash := CanonicalInfoHash(e.ID)
		cleanTitle := strings.TrimSpace(inlinePromoPrefixRE.ReplaceAllString(title, ""))
		magnet, hash := ExtractMagnetAndHash(cleanTitle, explicitHash, cands...)
		if hash != "" && stripTrackers {
			magnet = buildMagnet(hash, cleanTitle)
		}
		if hash == "" && torrentURL != "" {
			hash = deferredTorrentKey(sourceID, torrentURL, e.ID, link)
		}
		if hash == "" {
			continue
		}
		safeLink, _ := MaskRSSURL(strings.TrimSpace(link))
		item := RawFeedItem{
			Kind:       "magnet",
			SourceID:   sourceID,
			SourceName: sourceLabel,
			Title:      cleanTitle,
			SearchText: stripHTMLSummary(e.Summary),
			Link:       safeLink,
			Magnet:     magnet,
			InfoHash:   hash,
			PubDate:    parseRSSDate(e.Updated),
		}
		if torrentURL != "" {
			item.TorrentURL = torrentURL
		}
		out = append(out, item)
	}
	return out, nil
}

func validateCustomRSSURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("自定义 RSS 地址须为有效的 http/https 链接")
	}
	return u.String(), nil
}

const rssFetchUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

type feedHTTPError struct {
	StatusCode int
	RetryAfter string
}

func (e *feedHTTPError) Error() string {
	if e.StatusCode == http.StatusTooManyRequests {
		if strings.TrimSpace(e.RetryAfter) != "" {
			return fmt.Sprintf("HTTP 429（站点限流，建议 %s 秒后再试）", strings.TrimSpace(e.RetryAfter))
		}
		return "HTTP 429（站点频率限制，请等待 1~5 分钟后再试）"
	}
	return fmt.Sprintf("HTTP %d", e.StatusCode)
}

func isFeedRateLimited(err error) bool {
	if err == nil {
		return false
	}
	if he, ok := err.(*feedHTTPError); ok && he.StatusCode == http.StatusTooManyRequests {
		return true
	}
	return strings.Contains(err.Error(), "HTTP 429")
}

func fetchFeedURL(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, RedactURLInError(err, rawURL)
	}
	req.Header.Set("User-Agent", rssFetchUserAgent)
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml;q=0.9, */*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, RedactURLInError(err, rawURL)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &feedHTTPError{StatusCode: resp.StatusCode, RetryAfter: resp.Header.Get("Retry-After")}
	}
	// 8 MiB cap prevents pathological feeds from exhausting memory.
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, RedactURLInError(err, rawURL)
	}
	return data, nil
}

func fetchTorrentBytes(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, RedactURLInError(err, rawURL)
	}
	req.Header.Set("User-Agent", rssFetchUserAgent)
	req.Header.Set("Accept", "application/x-bittorrent, application/octet-stream;q=0.9, */*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, RedactURLInError(err, rawURL)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载种子文件失败：%w", &feedHTTPError{StatusCode: resp.StatusCode, RetryAfter: resp.Header.Get("Retry-After")})
	}
	// 4 MiB cap is generous for any legitimate .torrent metadata file.
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, RedactURLInError(err, rawURL)
	}
	return data, nil
}
