package rsssub

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	tgMsgTextRE   = regexp.MustCompile(`(?s)<div class="tgme_widget_message_text[^"]*"[^>]*>(.*?)</div>`)
	tgMsgTimeRE   = regexp.MustCompile(`<time[^>]*datetime="([^"]+)"`)
	tgInlineBtnRE = regexp.MustCompile(`(?s)<a[^>]*class="tgme_widget_message_inline_button[^"]*"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	htmlHrefRE    = regexp.MustCompile(`href="([^"]+)"`)
	htmlBrRE      = regexp.MustCompile(`(?i)<br\b[^>]*>`)
	htmlTagRE     = regexp.MustCompile(`<[^>]+>`)
	telegraphRE      = regexp.MustCompile(`(?i)^https?://telegra\.ph/[^\s"'<>]+`)
	tmdbLinkRE       = regexp.MustCompile(`(?i)https?://(?:www\.)?themoviedb\.org/(movie|tv)/(\d+)`)
	ed2kLinkRE       = regexp.MustCompile(`(?i)ed2k://\|file\|([^|<>"]+)\|(\d+)\|([0-9a-fA-F]{32})\|(?:/|[^\s"'<>]*)`)
	tgProgressSxxRE  = regexp.MustCompile(`(?i)播出进度\s*[:：][^\n]*?\bS(\d{1,2})(?:E\d{1,4})?\b`)
	tgProgressCnRE   = regexp.MustCompile(`播出进度\s*[:：][^\n]*?第\s*(\d{1,2}|[一二两兩三四五六七八九十]+)\s*季`)
	htmlHrSplitRE    = regexp.MustCompile(`(?i)<hr\b[^>]*>`)
	htmlStrongHeadRE = regexp.MustCompile(`(?is)<(?:strong|h[2-4]|b)[^>]*>(.*?)</(?:strong|h[2-4]|b)>`)
	tgAuthorTailRE   = regexp.MustCompile(`(?i)\s*(?:👤|@[\w]+).*$`)
)

// extractTGProgressSeason parses the current season from Lsp115 / @tpbox_bot style
// progress lines such as "📡 播出进度：🔄 更新至 S04E08" or "播出进度：更新至 第4季".
func extractTGProgressSeason(plainText string) int {
	if m := tgProgressSxxRE.FindStringSubmatch(plainText); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 50 {
			return n
		}
	}
	if m := tgProgressCnRE.FindStringSubmatch(plainText); len(m) == 2 {
		if n := parseSeasonToken(m[1]); n > 0 && n <= 50 {
			return n
		}
	}
	return 0
}

// NormalizeED2K extracts canonical ed2k URL, canonical key ("ed2k:<32-hex-md4>"),
// decoded filename, and file size from an ed2k://|file|... link.
func NormalizeED2K(raw string) (fullURL, canonicalKey, fileName string, sizeBytes int64) {
	m := ed2kLinkRE.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) < 4 {
		return "", "", "", 0
	}
	rawName := strings.TrimSpace(m[1])
	sizeStr := strings.TrimSpace(m[2])
	md4 := strings.ToLower(strings.TrimSpace(m[3]))
	if rawName == "" || len(md4) != 32 {
		return "", "", "", 0
	}
	sz, _ := strconv.ParseInt(sizeStr, 10, 64)
	decodedName := rawName
	if unesc, err := url.PathUnescape(rawName); err == nil && strings.TrimSpace(unesc) != "" {
		decodedName = strings.TrimSpace(unesc)
	}
	fullURL = fmt.Sprintf("ed2k://|file|%s|%s|%s|/", rawName, sizeStr, strings.ToUpper(md4))
	canonicalKey = "ed2k:" + md4
	return fullURL, canonicalKey, decodedName, sz
}

type telegraphResource struct {
	kind      string // "share115" | "magnet"
	key       string // "115:<id>" | 40-hex | "ed2k:<32-hex>"
	shareURL  string
	shareCode string
	magnet    string // magnet:?... or ed2k://...
	fileName  string
	sizeBytes int64
}

type telegraphEntry struct {
	resources      []telegraphResource
	tmdbKind       string
	tmdbID         int64
	progressSeason int
	cachedAt       time.Time
}

type telegraphCache struct {
	mu    sync.RWMutex
	items map[string]telegraphEntry
}

func newTelegraphCache() *telegraphCache {
	return &telegraphCache{items: map[string]telegraphEntry{}}
}

func (c *telegraphCache) get(u string) (telegraphEntry, bool) {
	c.mu.RLock()
	e, ok := c.items[u]
	c.mu.RUnlock()
	if !ok || time.Since(e.cachedAt) > 30*time.Minute {
		return telegraphEntry{}, false
	}
	return e, true
}

func (c *telegraphCache) put(u string, e telegraphEntry) {
	e.cachedAt = time.Now()
	c.mu.Lock()
	if len(c.items) > 500 {
		// Simple eviction when cache grows large
		c.items = map[string]telegraphEntry{}
	}
	c.items[u] = e
	c.mu.Unlock()
}

// extractAllResourcesFromText collects ALL distinct 115 share links, magnet links, and ed2k links
// from hrefs and plain text so fallback magnets/ed2k alongside 115 shares are never dropped.
func extractAllResourcesFromText(hrefs []string, plainText string, fallbackTitle string, maxItems int) []telegraphResource {
	if maxItems <= 0 {
		maxItems = 60
	}
	seen := map[string]bool{}
	out := make([]telegraphResource, 0, 8)
	add := func(r telegraphResource) {
		if r.key == "" || seen[r.key] || len(out) >= maxItems {
			return
		}
		seen[r.key] = true
		out = append(out, r)
	}

	// 1. All 115 share links (hrefs + plain text)
	for _, h := range hrefs {
		if su, key, code := Normalize115Share(h, "", plainText); key != "" {
			add(telegraphResource{kind: "share115", key: key, shareURL: su, shareCode: code})
		}
	}
	for _, rawMatch := range share115URLRE.FindAllString(plainText, -1) {
		if su, key, code := Normalize115Share(rawMatch, "", plainText); key != "" {
			add(telegraphResource{kind: "share115", key: key, shareURL: su, shareCode: code})
		}
	}

	// 2. All magnet links (hrefs + plain text)
	scanMagnets := func(src string) {
		for _, m := range magnetRawRE.FindAllString(src, -1) {
			if h := extractHashFromMagnet(m); h != "" {
				norm := normalizeMagnet(h, fallbackTitle, m)
				dn := ""
				if u, err := url.Parse(m); err == nil {
					dn = strings.TrimSpace(u.Query().Get("dn"))
				}
				add(telegraphResource{kind: "magnet", key: h, magnet: norm, fileName: dn})
			}
		}
	}
	for _, h := range hrefs {
		scanMagnets(h)
	}
	scanMagnets(plainText)

	// 3. All ed2k links (hrefs + plain text — e.g. Lsp115's 4K HDR per-episode telegra.ph lists!)
	scanED2K := func(src string) {
		for _, rawMatch := range ed2kLinkRE.FindAllString(src, -1) {
			if full, key, fname, sz := NormalizeED2K(rawMatch); key != "" {
				add(telegraphResource{kind: "magnet", key: key, magnet: full, fileName: fname, sizeBytes: sz})
			}
		}
	}
	for _, h := range hrefs {
		scanED2K(h)
	}
	scanED2K(plainText)

	return out
}

func formatResourceTitle(baseTitle, fileName string) string {
	base := strings.TrimSpace(baseTitle)
	fn := strings.TrimSpace(fileName)
	if fn == "" {
		return base
	}
	ext := strings.ToLower(filepath.Ext(fn))
	switch ext {
	case ".mkv", ".mp4", ".avi", ".ts", ".m2ts", ".mov", ".rmvb", ".iso":
		fn = strings.TrimSuffix(fn, filepath.Ext(fn))
	}
	fn = strings.TrimSpace(fn)
	if fn == "" {
		return base
	}
	if base == "" {
		return fn
	}
	if strings.Contains(strings.ToLower(fn), strings.ToLower(base)) {
		return fn
	}
	if strings.Contains(strings.ToLower(base), strings.ToLower(fn)) {
		return base
	}
	return base + " · " + fn
}

func extractTelegraphResources(body, plainText string) []telegraphResource {
	sections := htmlHrSplitRE.Split(body, -1)
	if len(sections) <= 1 {
		hrefs := make([]string, 0, 16)
		for _, m := range htmlHrefRE.FindAllStringSubmatch(body, -1) {
			if h := strings.TrimSpace(m[1]); h != "" {
				hrefs = append(hrefs, h)
			}
		}
		return extractAllResourcesFromText(hrefs, plainText, "", 60)
	}

	// Lsp115 / @tpbox_bot telegra.ph pages append each new 115 share in a new <hr> block at the
	// bottom of the article. Walk <hr> sections bottom-to-top so the newest/most-complete share
	// (e.g. S04E01-E08 appended last) is always ranked ahead of older partial shares, while
	// preserving per-section headings whenever they add season/quality info.
	seen := map[string]bool{}
	out := make([]telegraphResource, 0, 16)
	addRes := func(r telegraphResource) {
		if r.key == "" || seen[r.key] || len(out) >= 60 {
			return
		}
		seen[r.key] = true
		out = append(out, r)
	}

	for i := len(sections) - 1; i >= 0; i-- {
		sec := sections[i]
		secPlain := htmlTagRE.ReplaceAllString(htmlBrRE.ReplaceAllString(sec, "\n"), " ")
		secHrefs := make([]string, 0, 8)
		for _, m := range htmlHrefRE.FindAllStringSubmatch(sec, -1) {
			if h := strings.TrimSpace(m[1]); h != "" {
				secHrefs = append(secHrefs, h)
			}
		}
		secRes := extractAllResourcesFromText(secHrefs, secPlain, "", 60)
		if len(secRes) == 0 {
			continue
		}
		heading := ""
		if hm := htmlStrongHeadRE.FindStringSubmatch(sec); len(hm) == 2 {
			hText := strings.TrimSpace(htmlTagRE.ReplaceAllString(hm[1], " "))
			hText = strings.TrimSpace(tgAuthorTailRE.ReplaceAllString(hText, ""))
			hText = strings.TrimLeft(hText, "📂📁📺🎥🎬🗂📀✨🔥💎🔗 ")
			hText = strings.TrimSpace(hText)
			if hText != "" && len([]rune(hText)) <= 120 {
				heading = hText
			}
		}
		for _, r := range secRes {
			if r.kind == "share115" && r.fileName == "" && heading != "" {
				r.fileName = heading
			}
			addRes(r)
		}
	}
	return out
}

func resolveTelegraphShare(ctx context.Context, client *http.Client, cache *telegraphCache, rawURL string) telegraphEntry {
	cleanURL := strings.TrimSpace(html.UnescapeString(rawURL))
	if !telegraphRE.MatchString(cleanURL) {
		return telegraphEntry{}
	}
	if cache != nil {
		if hit, ok := cache.get(cleanURL); ok {
			return hit
		}
	}
	// Safely encode UTF-8 paths (e.g. https://telegra.ph/小城良方-2026-11-12)
	reqURL := cleanURL
	if parsed, err := url.Parse(cleanURL); err == nil {
		reqURL = parsed.String()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, reqURL, nil)
	if err != nil {
		return telegraphEntry{}
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	resp, err := client.Do(req)
	if err != nil {
		return telegraphEntry{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return telegraphEntry{}
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return telegraphEntry{}
	}
	body := html.UnescapeString(string(bodyBytes))
	plainText := htmlTagRE.ReplaceAllString(htmlBrRE.ReplaceAllString(body, "\n"), " ")

	entry := telegraphEntry{
		progressSeason: extractTGProgressSeason(plainText),
	}
	for _, m := range htmlHrefRE.FindAllStringSubmatch(body, -1) {
		href := strings.TrimSpace(m[1])
		if href == "" {
			continue
		}
		if entry.tmdbID == 0 {
			if tm := tmdbLinkRE.FindStringSubmatch(href); len(tm) == 3 {
				if id, err := strconv.ParseInt(tm[2], 10, 64); err == nil && id > 0 {
					entry.tmdbKind = strings.ToLower(tm[1])
					entry.tmdbID = id
				}
			}
		}
	}
	entry.resources = extractTelegraphResources(body, plainText)
	if cache != nil {
		cache.put(cleanURL, entry)
	}
	return entry
}

func fetchTGChannel(ctx context.Context, client *http.Client, tgCache *telegraphCache, channelName, query string, adBlockWords []string) ([]RawFeedItem, error) {
	ch := NormalizeTGChannelName(channelName)
	if ch == "" {
		return nil, fmt.Errorf("TG 频道名无效")
	}
	pageURL := "https://t.me/s/" + url.PathEscape(ch)
	if q := strings.TrimSpace(query); q != "" {
		pageURL += "?q=" + url.QueryEscape(q)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	pageHTML := string(bodyBytes)
	blocks := strings.Split(pageHTML, `<div class="tgme_widget_message_wrap`)
	if len(blocks) <= 1 {
		if strings.Contains(pageHTML, "tgme_page_extra") {
			return nil, fmt.Errorf("该 TG 链接不是公开频道（群组或私密频道不支持网页抓取）")
		}
		return []RawFeedItem{}, nil
	}

	type pendingTelegraph struct {
		title          string
		pub            *time.Time
		telegraphURL   string
		hintKind       string
		hintID         int64
		progressSeason int
	}

	out := make([]RawFeedItem, 0, 32)
	pendingTG := make([]pendingTelegraph, 0, 12)
	seenPendingURL := map[string]bool{}
	srcID := "tg:" + ch
	srcLabel := "TG·" + ch

	// Walk newest blocks first (t.me/s lists oldest -> newest, so iterate in reverse)
	for i := len(blocks) - 1; i >= 1; i-- {
		blk := blocks[i]
		tm := tgMsgTextRE.FindStringSubmatch(blk)
		if len(tm) < 2 {
			continue
		}
		textHTML := tm[1]
		plainText := html.UnescapeString(htmlTagRE.ReplaceAllString(htmlBrRE.ReplaceAllString(textHTML, "\n"), ""))
		if IsAdSpam(plainText, adBlockWords) {
			continue
		}

		var pub *time.Time
		if dtM := tgMsgTimeRE.FindStringSubmatch(blk); len(dtM) == 2 {
			pub = parseRSSDate(dtM[1])
		}
		cleanTitle := CleanMediaTitle(plainText)
		if cleanTitle == "" {
			continue
		}

		// Collect all links inside message text and inline buttons
		textHrefs := []string{}
		for _, hm := range htmlHrefRE.FindAllStringSubmatch(textHTML, -1) {
			textHrefs = append(textHrefs, html.UnescapeString(hm[1]))
		}
		btnHrefs := []string{}
		for _, bm := range tgInlineBtnRE.FindAllStringSubmatch(blk, -1) {
			btnHrefs = append(btnHrefs, html.UnescapeString(bm[1]))
		}

		// Extract optional TMDB link directly if present in text
		var hintKind string
		var hintID int64
		for _, h := range textHrefs {
			if tmdbM := tmdbLinkRE.FindStringSubmatch(h); len(tmdbM) == 3 {
				if id, err := strconv.ParseInt(tmdbM[2], 10, 64); err == nil && id > 0 {
					hintKind = strings.ToLower(tmdbM[1])
					hintID = id
					break
				}
			}
		}

		// 1. Extract ALL direct 115 share, magnet, and ed2k links inside message text or buttons
		progressSeason := extractTGProgressSeason(plainText)
		allHrefs := append(append([]string{}, textHrefs...), btnHrefs...)
		directRes := extractAllResourcesFromText(allHrefs, plainText, cleanTitle, 30)
		for _, res := range directRes {
			itemTitle := formatResourceTitle(cleanTitle, res.fileName)
			if res.kind == "share115" && progressSeason > 0 {
				if parsed := ParseRelease(itemTitle, 0, 0); !parsed.HasEpisode && !parsed.IsSeasonPack {
					itemTitle = fmt.Sprintf("%s 第%d季", itemTitle, progressSeason)
				}
			}
			out = append(out, RawFeedItem{
				Kind:         res.kind,
				SourceID:     srcID,
				SourceName:   srcLabel,
				Title:        itemTitle,
				Link:         nonEmpty(res.shareURL, res.magnet),
				ShareURL:     res.shareURL,
				ShareCode:    res.shareCode,
				Magnet:       res.magnet,
				InfoHash:     res.key,
				PubDate:      pub,
				SizeBytes:    res.sizeBytes,
				TMDBHintKind: hintKind,
				TMDBHintID:   hintID,
			})
		}

		// 2. Also queue whitelisted telegra.ph resource buttons (e.g. Lsp115's "📎 查看资源")
		//    which often hold 115 shares, magnet fallbacks, or full per-episode ed2k 4K HDR lists!
		if len(pendingTG) < 12 {
			for _, h := range append(btnHrefs, textHrefs...) {
				if telegraphRE.MatchString(h) && !seenPendingURL[h] {
					seenPendingURL[h] = true
					pendingTG = append(pendingTG, pendingTelegraph{
						title:          cleanTitle,
						pub:            pub,
						telegraphURL:   h,
						hintKind:       hintKind,
						hintID:         hintID,
						progressSeason: progressSeason,
					})
					break
				}
			}
		}
	}

	// Concurrently resolve up to 12 telegra.ph pages (cached 30 min)
	if len(pendingTG) > 0 {
		resolved := make([][]RawFeedItem, len(pendingTG))
		var wg sync.WaitGroup
		sem := make(chan struct{}, 6)
		for idx, p := range pendingTG {
			wg.Add(1)
			go func(i int, item pendingTelegraph) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				entry := resolveTelegraphShare(ctx, client, tgCache, item.telegraphURL)
				if len(entry.resources) == 0 {
					return
				}
				useKind := item.hintKind
				useID := item.hintID
				if useID == 0 && entry.tmdbID > 0 {
					useKind = entry.tmdbKind
					useID = entry.tmdbID
				}
				pSeason := item.progressSeason
				if pSeason == 0 {
					pSeason = entry.progressSeason
				}
				batch := make([]RawFeedItem, 0, len(entry.resources))
				for _, res := range entry.resources {
					itemTitle := formatResourceTitle(item.title, res.fileName)
					if res.kind == "share115" && pSeason > 0 {
						if parsed := ParseRelease(itemTitle, 0, 0); !parsed.HasEpisode && !parsed.IsSeasonPack {
							itemTitle = fmt.Sprintf("%s 第%d季", itemTitle, pSeason)
						}
					}
					batch = append(batch, RawFeedItem{
						Kind:         res.kind,
						SourceID:     srcID,
						SourceName:   srcLabel,
						Title:        itemTitle,
						Link:         nonEmpty(res.shareURL, res.magnet),
						ShareURL:     res.shareURL,
						ShareCode:    res.shareCode,
						Magnet:       res.magnet,
						InfoHash:     res.key,
						PubDate:      item.pub,
						SizeBytes:    res.sizeBytes,
						TMDBHintKind: useKind,
						TMDBHintID:   useID,
					})
				}
				resolved[i] = batch
			}(idx, p)
		}
		wg.Wait()
		for _, batch := range resolved {
			out = append(out, batch...)
		}
	}

	return out, nil
}
