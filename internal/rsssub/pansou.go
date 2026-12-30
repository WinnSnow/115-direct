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
)

var share115URLRE = regexp.MustCompile(`(?i)https?://(?:www\.)?(?:115\.com|115cdn\.com|anxia\.com)/s/([A-Za-z0-9_-]+)(?:\?[^\s"'<>#]*)?`)
var share115PwdRE = regexp.MustCompile(`(?i)(?:password|pwd)=([A-Za-z0-9]{4,8})`)
var share115TextPwdRE = regexp.MustCompile(`(?:提取码|访问码|密码)\s*[:：]?\s*([A-Za-z0-9]{4})\b`)

// Normalize115Share extracts canonical 115 share URL, share key ("115:<id>"), and password.
func Normalize115Share(rawURL, fallbackPwd, fallbackText string) (fullURL, canonicalKey, code string) {
	u := strings.TrimSpace(rawURL)
	// Strip HTML entity junk such as "&amp;#" from telegra.ph links
	u = strings.ReplaceAll(u, "&amp;", "&")
	u = strings.TrimRight(u, "&#.,;)]}）】>")
	m := share115URLRE.FindStringSubmatch(u)
	if len(m) < 2 {
		return "", "", ""
	}
	shareID := m[1]
	matchedURL := strings.TrimRight(m[0], "&#.,;)]}）】>")

	code = strings.TrimSpace(fallbackPwd)
	if pm := share115PwdRE.FindStringSubmatch(matchedURL); len(pm) == 2 {
		code = pm[1]
	}
	if code == "" && fallbackText != "" {
		if pm := share115TextPwdRE.FindStringSubmatch(fallbackText); len(pm) == 2 {
			code = pm[1]
		}
	}

	fullURL = "https://115cdn.com/s/" + shareID
	if code != "" {
		fullURL += "?password=" + url.QueryEscape(code)
	}
	canonicalKey = "115:" + strings.ToLower(shareID)
	return fullURL, canonicalKey, code
}

type PanSouHealth struct {
	OK            bool   `json:"ok"`
	URL           string `json:"url"`
	ChannelsCount int    `json:"channels_count"`
	PluginCount   int    `json:"plugin_count"`
	Error         string `json:"error,omitempty"`
}

func CheckPanSouHealth(ctx context.Context, client *http.Client, baseURL, token string) PanSouHealth {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return PanSouHealth{OK: false, Error: "未配置 PanSou 地址"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/health", nil)
	if err != nil {
		return PanSouHealth{OK: false, URL: base, Error: err.Error()}
	}
	if strings.TrimSpace(token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}
	resp, err := client.Do(req)
	if err != nil {
		return PanSouHealth{OK: false, URL: base, Error: err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return PanSouHealth{OK: false, URL: base, Error: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	var payload struct {
		Channels      []string `json:"channels"`
		ChannelsCount int      `json:"channels_count"`
		Plugins       []string `json:"plugins"`
		PluginCount   int      `json:"plugin_count"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return PanSouHealth{OK: false, URL: base, Error: "返回 JSON 解析失败"}
	}
	chCnt := payload.ChannelsCount
	if chCnt == 0 {
		chCnt = len(payload.Channels)
	}
	plCnt := payload.PluginCount
	if plCnt == 0 {
		plCnt = len(payload.Plugins)
	}
	return PanSouHealth{OK: true, URL: base, ChannelsCount: chCnt, PluginCount: plCnt}
}

func fetchPanSou(ctx context.Context, client *http.Client, cfg ExternalSourcesConfig, query string) ([]RawFeedItem, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.PanSouURL), "/")
	if !cfg.PanSouEnabled || base == "" {
		return nil, nil
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	endpoint := base + "/api/search?kw=" + url.QueryEscape(q) + "&cloud_types=115,magnet,ed2k&res=merge"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "115-direct/2.0")
	if strings.TrimSpace(cfg.PanSouToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.PanSouToken))
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}

	var doc struct {
		Code int `json:"code"`
		Data struct {
			MergedByType map[string][]struct {
				URL      string `json:"url"`
				Password string `json:"password"`
				Note     string `json:"note"`
				Datetime string `json:"datetime"`
				Source   string `json:"source"`
			} `json:"merged_by_type"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("PanSou 返回格式解析失败: %w", err)
	}

	out := make([]RawFeedItem, 0, 64)
	for cloudType, arr := range doc.Data.MergedByType {
		ct := strings.ToLower(strings.TrimSpace(cloudType))
		for _, item := range arr {
			note := strings.TrimSpace(item.Note)
			if IsAdSpam(note, cfg.AdBlockWords) {
				continue
			}
			cleanTitle := CleanMediaTitle(note)
			noTitle := cleanTitle == ""
			if noTitle {
				cleanTitle = q
			}
			pub := parseRSSDate(item.Datetime)
			subSrc := strings.TrimSpace(item.Source)
			srcLabel := "PanSou"
			if subSrc != "" {
				short := strings.TrimPrefix(strings.TrimPrefix(subSrc, "tg:"), "plugin:")
				srcLabel = "PanSou·" + short
			}

			switch ct {
			case "115":
				shareURL, key, code := Normalize115Share(item.URL, item.Password, note)
				if key == "" {
					continue
				}
				out = append(out, RawFeedItem{
					Kind:       "share115",
					SourceID:   "pansou",
					SourceName: srcLabel,
					Title:      cleanTitle,
					noTitle:    noTitle,
					Link:       shareURL,
					ShareURL:   shareURL,
					ShareCode:  code,
					InfoHash:   key,
					PubDate:    pub,
				})
			case "magnet":
				mag, hash := ExtractMagnetAndHash(cleanTitle, "", item.URL)
				if hash == "" {
					continue
				}
				out = append(out, RawFeedItem{
					Kind:       "magnet",
					SourceID:   "pansou",
					SourceName: srcLabel,
					Title:      cleanTitle,
					noTitle:    noTitle,
					Magnet:     mag,
					InfoHash:   hash,
					PubDate:    pub,
				})
			case "ed2k":
				full, key, fname, sz := NormalizeED2K(item.URL)
				if key == "" {
					continue
				}
				if noTitle {
					cleanTitle = "" // The ed2k filename is better evidence than the query.
				}
				out = append(out, RawFeedItem{
					Kind:       "magnet",
					SourceID:   "pansou",
					SourceName: srcLabel,
					Title:      formatResourceTitle(cleanTitle, fname),
					Link:       full,
					Magnet:     full,
					InfoHash:   key,
					PubDate:    pub,
					SizeBytes:  sz,
				})
			}
		}
	}
	return out, nil
}
