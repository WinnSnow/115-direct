package rsssub

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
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
	Kind                 string // magnet | share115
	SourceID             string
	SourceName           string
	Title                string
	Subtitle             string   `json:"subtitle,omitempty"`
	Indexer              string   `json:"indexer,omitempty"`
	DetailURL            string   `json:"detail_url,omitempty"`
	CanInspectFiles      bool     `json:"can_inspect_files,omitempty"`
	Seeders              *int     `json:"seeders,omitempty"`
	Peers                *int     `json:"peers,omitempty"`
	Leechers             *int     `json:"leechers,omitempty"`
	leechersInferred     bool     // Recompute from the merged swarm unless a site explicitly reported it.
	Grabs                *int     `json:"grabs,omitempty"`
	DownloadVolumeFactor *float64 `json:"download_volume_factor,omitempty"`
	UploadVolumeFactor   *float64 `json:"upload_volume_factor,omitempty"`
	SearchText           string   `json:"-"` // optional plain-text description/subtitle used for local keyword matching
	Link                 string
	Magnet               string
	TorrentURL           string `json:"-"` // server-side only (may contain PT passkey); resolved on-demand to pure infoHash magnet
	ShareURL             string
	ShareCode            string
	InfoHash             string // 40-hex for magnet, "115:<shareid>" for share115, "torrent:<key>" for deferred .torrent
	PubDate              *time.Time
	SizeBytes            int64
	IsPrivateTorrent     bool
	TMDBHintKind         string
	TMDBHintID           int64
	torznabTMDBID        int64 // Untyped source IDs are only evidence for matching, not a new library binding.
	imdbID               int64
	noTitle              bool // The query was substituted for a missing feed title.
}

type xmlRSS struct {
	Channel struct {
		Items []xmlRSSItem `xml:"item"`
	} `xml:"channel"`
	Entries []xmlAtomEntry `xml:"entry"`
}

type xmlEnclosure struct {
	URL    string `xml:"url,attr"`
	Length string `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

type xmlTorznabAttr struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

type xmlIndexer struct {
	ID   string `xml:"id,attr"`
	Name string `xml:",chardata"`
}

func (x *xmlIndexer) label() string {
	if x == nil {
		return ""
	}
	return nonEmpty(strings.TrimSpace(x.Name), strings.TrimSpace(x.ID))
}

// Feeds use CDATA, escaped HTML, or literal child elements interchangeably.
// Decoding directly into a string would silently lose text inside child tags.
type xmlFeedText string

func (s *xmlFeedText) UnmarshalXML(dec *xml.Decoder, _ xml.StartElement) error {
	var b strings.Builder
	for depth := 1; depth > 0; {
		token, err := dec.Token()
		if err != nil {
			return err
		}
		switch t := token.(type) {
		case xml.StartElement:
			depth++
			b.WriteByte(' ')
		case xml.EndElement:
			depth--
			b.WriteByte(' ')
		case xml.CharData:
			b.Write(t)
		}
	}
	*s = xmlFeedText(strings.TrimSpace(b.String()))
	return nil
}

// Element local names are the same for Torznab and Newznab namespaces.
type xmlFeedMetadata struct {
	TorznabAttrs []xmlTorznabAttr `xml:"attr"`
	Description  xmlFeedText      `xml:"description"`
	Comments     string           `xml:"comments"`
	Grabs        string           `xml:"grabs"`
	Jackett      *xmlIndexer      `xml:"jackettindexer"`
	Prowlarr     *xmlIndexer      `xml:"prowlarrindexer"`
	Size         string           `xml:"size"`
	InfoHash     string           `xml:"infoHash"`
	MagnetURI    string           `xml:"magnetURI"`
}

type xmlRSSItem struct {
	xmlFeedMetadata
	Title     string         `xml:"title"`
	Link      string         `xml:"link"`
	GUID      string         `xml:"guid"`
	PubDate   string         `xml:"pubDate"`
	Enclosure []xmlEnclosure `xml:"enclosure"`
	Torrent   struct {
		InfoHash      string `xml:"infoHash"`
		MagnetURI     string `xml:"magnetURI"`
		ContentLength string `xml:"contentLength"`
		PubDate       string `xml:"pubDate"`
	} `xml:"torrent"`
}

type xmlAtomLink struct {
	Href   string `xml:"href,attr"`
	Length string `xml:"length,attr"`
	Rel    string `xml:"rel,attr"`
	Type   string `xml:"type,attr"`
}

type xmlAtomEntry struct {
	xmlFeedMetadata
	Title   string        `xml:"title"`
	ID      string        `xml:"id"`
	Updated string        `xml:"updated"`
	Links   []xmlAtomLink `xml:"link"`
	Summary xmlFeedText   `xml:"summary"`
	Content xmlFeedText   `xml:"content"`
}

// Normalize Atom links and metadata so RSS, Atom and Torznab use one parser.
func (e xmlAtomEntry) rssItem() xmlRSSItem {
	it := xmlRSSItem{
		xmlFeedMetadata: e.xmlFeedMetadata,
		Title:           e.Title, GUID: e.ID, PubDate: e.Updated,
	}
	if it.Description == "" {
		it.Description = e.Summary + " " + e.Content
	}
	for _, link := range e.Links {
		if link.Href == "" {
			continue
		}
		if it.Link == "" || strings.EqualFold(link.Rel, "alternate") {
			it.Link = link.Href
		}
		enc := xmlEnclosure{URL: link.Href, Type: link.Type}
		if strings.EqualFold(link.Rel, "enclosure") || isLikelyTorrentDownloadURL(link.Href, link.Type) {
			enc.Length = link.Length
		}
		it.Enclosure = append(it.Enclosure, enc)
	}
	return it
}

var (
	btihHexRE     = regexp.MustCompile(`(?i)urn:btih:([0-9a-f]{40})\b`)
	btihBase32RE  = regexp.MustCompile(`(?i)urn:btih:([a-z2-7]{32})\b`)
	urlHashHexRE  = regexp.MustCompile(`(?i)(?:/Episode/|/show-|/Download/[^/]+/|/torrent/download/)([0-9a-f]{40})\b`)
	queryHashRE   = regexp.MustCompile(`(?i)(?:^|&)(?:info)?hash=([0-9a-f]{40})(?:&|$|#)`)
	torrentHashRE = regexp.MustCompile(`(?i)\b([0-9a-f]{40})\.torrent\b`)
	feedSizeRE    = regexp.MustCompile(`(?i)(?:^|[^0-9])([0-9]+(?:\.[0-9]+)?)\s*([kmgt])i?b\b`)
	magnetRawRE   = regexp.MustCompile(`(?i)magnet:\?(?:[^&\s"'<>]+&)*xt=urn:btih:[A-Za-z0-9]{32,40}[^\s"'<>]*`)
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

func feedMagnet(field string) string {
	m := magnetRawRE.FindString(field)
	if m == "" {
		return ""
	}
	// A magnet-looking substring inside a signed proxy URL isn't public.
	if before, _, _ := strings.Cut(field, m); hasRSSCredential(before, true) {
		return ""
	}
	return m
}

// ExtractMagnetAndHash resolves a canonical 40-char hex infoHash and usable magnet URI
// from RSS item fields (direct magnet, infoHash tag, Mikan/Comicat torrent URL, etc.).
func ExtractMagnetAndHash(title string, explicitHash string, candidates ...string) (string, string) {
	if h := CanonicalInfoHash(explicitHash); h != "" {
		// Check if any candidate is already a full magnet URI with trackers for this hash
		for _, c := range candidates {
			if m := feedMagnet(c); m != "" {
				if mh := extractHashFromMagnet(m); mh == h {
					return normalizeMagnet(h, title, m), h
				}
			}
		}
		return buildMagnet(h, title), h
	}
	for _, c := range candidates {
		if m := feedMagnet(c); m != "" {
			if h := extractHashFromMagnet(m); h != "" {
				return normalizeMagnet(h, title, m), h
			}
		}
	}
	// Only infer a hash from the actual file path. Jackett's path/file query
	// values (or credentials ending in .torrent) aren't torrent identifiers.
	for _, c := range candidates {
		path, query, hasQuery := strings.Cut(c, "?")
		if !hasQuery {
			query = c
		}
		if m := queryHashRE.FindStringSubmatch(query); len(m) == 2 {
			h := strings.ToLower(m[1])
			return buildMagnet(h, title), h
		}
		if hasRSSCredential(path, true) {
			continue
		}
		m := urlHashHexRE.FindStringSubmatch(path)
		if m == nil {
			m = torrentHashRE.FindStringSubmatch(path)
		}
		if len(m) == 2 {
			h := strings.ToLower(m[1])
			return buildMagnet(h, title), h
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
	if hasRSSCredential(original, true) {
		return buildMagnet(infoHash, publicRSSText(title))
	}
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
	s = htmlTagRE.ReplaceAllString(html.UnescapeString(s), " ")
	return strings.Join(strings.Fields(s), " ")
}

// Bare numbers are byte counts only in structured size fields, never in titles.
func parseFeedSize(value string) int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if n, err := strconv.ParseInt(value, 10, 64); err == nil && n > 0 {
		return n
	}
	return feedSizeFromText(value)
}

func feedSizeFromText(text string) int64 {
	m := feedSizeRE.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil || n <= 0 {
		return 0
	}
	// Torrent indexes commonly label binary sizes as GB as well as GiB.
	shift := 10 * (1 + strings.Index("kmgt", strings.ToLower(m[2])))
	size := n * float64(int64(1)<<shift)
	if size >= math.MaxInt64 {
		return 0
	}
	return int64(size)
}

func feedCount(text string) *int {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

func feedFactor(text string) *float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return nil
	}
	return &n
}

func inferredLeechers(peers, seeders *int) *int {
	if peers == nil || seeders == nil {
		return nil
	}
	n := max(0, *peers-*seeders)
	return &n
}

// Only direct, public web pages are safe for the original-post button.
// A masked Jackett proxy link is neither a detail page nor a usable URL.
func feedDetailURL(candidates ...string) string {
	for _, raw := range candidates {
		raw = strings.TrimSpace(raw)
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
			u.User != nil || isLikelyTorrentDownloadURL(raw, "") || strings.Contains(raw, "****") ||
			strings.IndexFunc(raw, unicode.IsSpace) >= 0 || strings.ContainsAny(raw, "<>\"\\") {
			continue
		}
		if _, sensitive := MaskRSSURL(raw); !sensitive && !hasRSSCredential(raw, false) {
			return raw
		}
	}
	return ""
}

func feedSubtitle(title, summary string) string {
	// Strip links completely (including masked ones) instead of rendering
	// download URLs and magnet payloads as part of the subtitle.
	text := strings.Join(strings.Fields(publicRSSText(summary)), " ")
	if strings.Trim(text, " |·/,;，；、-") == "" || normalizeLocalMatchText(text) == normalizeLocalMatchText(title) {
		return ""
	}
	return truncateRunes(text, 240)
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
	if parsed, err := url.Parse(u); err != nil || parsed.Hostname() == "" {
		return false
	}
	if strings.Contains(strings.ToLower(mimeType), "bittorrent") {
		return true
	}
	if decoded, err := url.PathUnescape(low); err == nil {
		low = strings.ToLower(decoded)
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
	// Without an independent GUID/detail page, the opaque path may be the
	// only distinction between two proxy downloads. It is hashed, never returned.
	if strings.Contains(strings.ToLower(pick), "/dl/") && strings.Contains(strings.ToLower(pick), "path=") {
		sum := sha256.Sum256([]byte(pick))
		return "torrent:" + hex.EncodeToString(sum[:12])
	}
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
		return nil, fmt.Errorf("解析 RSS XML 失败，请检查订阅源返回的内容")
	}
	for _, entry := range doc.Entries {
		doc.Channel.Items = append(doc.Channel.Items, entry.rssItem())
	}
	out := make([]RawFeedItem, 0, len(doc.Channel.Items))
	for _, it := range doc.Channel.Items {
		title := publicRSSText(it.Title)
		if title == "" {
			continue
		}
		cands := []string{it.MagnetURI, it.Torrent.MagnetURI, it.Link, it.GUID, string(it.Description)}
		item := RawFeedItem{
			Kind: "magnet", SourceID: sourceID, SourceName: sourceLabel,
			Title:   strings.TrimSpace(inlinePromoPrefixRE.ReplaceAllString(title, "")),
			Indexer: nonEmpty(it.Jackett.label(), it.Prowlarr.label()),
		}
		var size int64
		var private, minimumSeeding bool
		var torrentURL string
		pages := []string{it.Comments, it.GUID, it.Link}
		for _, enc := range it.Enclosure {
			cands = append([]string{enc.URL}, cands...)
			if size == 0 {
				size = parseFeedSize(enc.Length)
			}
			if isLikelyTorrentDownloadURL(enc.URL, enc.Type) {
				download := strings.TrimSpace(enc.URL)
				if torrentURL == "" {
					torrentURL = download
				}
				// Some enclosure URLs identify a torrent only by MIME type.
				for i, page := range pages {
					if strings.TrimSpace(page) == download {
						pages[i] = ""
					}
				}
			}
		}
		item.DetailURL = feedDetailURL(pages...)
		item.Link = feedDetailURL(pages[2])
		explicitHash := strings.TrimSpace(it.InfoHash)
		if explicitHash == "" {
			explicitHash = strings.TrimSpace(it.Torrent.InfoHash)
		}
		for _, attr := range it.TorznabAttrs {
			switch strings.ToLower(strings.TrimSpace(attr.Name)) {
			case "tmdbid", "tmdb_id":
				if id, err := strconv.ParseInt(strings.TrimSpace(attr.Value), 10, 64); err == nil && id > 0 {
					item.torznabTMDBID = id
				}
			case "imdbid", "imdb_id":
				item.imdbID = imdbNumber(attr.Value)
			case "infohash":
				if explicitHash == "" {
					if h := CanonicalInfoHash(attr.Value); h != "" {
						explicitHash = h
					}
				}
			case "magneturl", "magneturi":
				if v := strings.TrimSpace(attr.Value); v != "" {
					cands = append([]string{v}, cands...)
				}
			case "size":
				if size == 0 {
					size = parseFeedSize(attr.Value)
				}
			case "indexer":
				item.Indexer = nonEmpty(item.Indexer, strings.TrimSpace(attr.Value))
			case "seeders":
				item.Seeders = feedCount(attr.Value)
			case "peers":
				item.Peers = feedCount(attr.Value)
			case "leechers":
				item.Leechers = feedCount(attr.Value)
			case "grabs":
				item.Grabs = feedCount(attr.Value)
			case "downloadvolumefactor":
				item.DownloadVolumeFactor = feedFactor(attr.Value)
			case "uploadvolumefactor":
				item.UploadVolumeFactor = feedFactor(attr.Value)
			case "minimumratio", "minimumseedtime":
				minimumSeeding = true
			case "type":
				private = private || strings.EqualFold(strings.TrimSpace(attr.Value), "private")
			case "private", "isprivate", "is_private":
				switch strings.ToLower(strings.TrimSpace(attr.Value)) {
				case "1", "true", "yes", "private":
					private = true
				}
			}
		}
		item.Indexer = publicRSSText(item.Indexer)
		if item.Grabs == nil {
			item.Grabs = feedCount(it.Grabs)
		}
		if item.Leechers == nil {
			item.Leechers = inferredLeechers(item.Peers, item.Seeders)
			item.leechersInferred = item.Leechers != nil
		}
		summary := stripHTMLSummary(string(it.Description))
		item.Subtitle = feedSubtitle(item.Title, summary)
		item.SearchText = truncateRunes(publicRSSText(summary), 400)
		if size == 0 {
			size = parseFeedSize(it.Size)
		}
		if size == 0 {
			size = parseFeedSize(it.Torrent.ContentLength)
		}
		if size == 0 {
			size = feedSizeFromText(title)
		}
		if size == 0 {
			size = feedSizeFromText(summary)
		}
		if torrentURL == "" && isLikelyTorrentDownloadURL(it.Link, "") {
			torrentURL = strings.TrimSpace(it.Link)
		}
		if torrentURL == "" && isLikelyTorrentDownloadURL(it.GUID, "") {
			torrentURL = strings.TrimSpace(it.GUID)
		}
		// NexusPHP / PTTime feeds frequently put the bare 40-char hex infoHash directly in <guid>.
		if explicitHash == "" {
			if gh := CanonicalInfoHash(it.GUID); gh != "" {
				explicitHash = gh
			}
		}
		magnet, hash := ExtractMagnetAndHash(item.Title, explicitHash, cands...)
		if torrentURL != "" {
			// A synthetic trackerless magnet built from a GUID/infohash isn't
			// evidence of a public torrent. Only a real magnet in the feed is.
			if _, auth := MaskRSSURL(torrentURL); auth && (hash == "" || it.Jackett != nil || item.Indexer != "" ||
				(item.DownloadVolumeFactor != nil && minimumSeeding)) {
				publicMagnet := false
				for _, candidate := range cands {
					if m := feedMagnet(candidate); m != "" && extractHashFromMagnet(m) == hash && !hasRSSCredential(m, true) {
						publicMagnet = true
						break
					}
				}
				private = private || !publicMagnet
			}
			if hash == "" {
				hash = deferredTorrentKey(sourceID, torrentURL, it.GUID, nonEmpty(item.DetailURL, it.Link))
			}
			item.TorrentURL = torrentURL
			item.CanInspectFiles = true
		}
		if hash == "" {
			continue
		}
		if magnet != "" && (stripTrackers || private || hasRSSCredential(magnet, true)) {
			magnet = buildMagnet(hash, item.Title)
		}
		item.IsPrivateTorrent = private
		item.InfoHash, item.Magnet, item.SizeBytes = hash, magnet, size
		item.PubDate = parseRSSDate(it.PubDate)
		if item.PubDate == nil {
			item.PubDate = parseRSSDate(it.Torrent.PubDate)
		}
		out = append(out, item)
	}
	return out, nil
}

func validateCustomRSSURL(raw string) (string, error) {
	if strings.Contains(raw, "********") {
		return "", fmt.Errorf("自定义 RSS 地址已脱敏，请重新填写完整链接")
	}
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
		if seconds, err := strconv.ParseUint(strings.TrimSpace(e.RetryAfter), 10, 32); err == nil {
			return fmt.Sprintf("HTTP 429（站点限流，建议 %d 秒后再试）", seconds)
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

var errTorrentTooLarge = errors.New("种子文件超过 4 MiB 大小限制")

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
	const maxTorrentBytes = 4 << 20
	if resp.ContentLength > maxTorrentBytes {
		return nil, errTorrentTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxTorrentBytes+1))
	if err != nil {
		return nil, RedactURLInError(err, rawURL)
	}
	if len(data) > maxTorrentBytes {
		return nil, errTorrentTooLarge
	}
	return data, nil
}
