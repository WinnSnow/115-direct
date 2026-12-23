package rsssub

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// CustomRSSFeed represents a user-defined persistent RSS/Atom feed (such as PTTime / NexusPHP / RSSHub)
// that can be reused across searches and subscriptions. Sensitive query parameters (e.g. passkey)
// are stored encrypted in SQLite settings and masked in API responses and logs.
type CustomRSSFeed struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	URL            string `json:"url"`
	Enabled        bool   `json:"enabled"`
	DefaultEnabled bool   `json:"default_enabled"`
	StripTrackers  bool   `json:"strip_trackers"`
	HasSecretURL   bool   `json:"has_secret_url,omitempty"`
}

// ExternalSourcesConfig stores user-configurable PanSou, public TG channels, persistent custom RSS feeds, and CMS push target settings.
type ExternalSourcesConfig struct {
	PanSouEnabled  bool            `json:"pansou_enabled"`
	PanSouURL      string          `json:"pansou_url"`
	PanSouToken    string          `json:"pansou_token,omitempty"`
	TGChannels     []string        `json:"tg_channels"`
	CustomFeeds    []CustomRSSFeed `json:"custom_feeds"`
	AdBlockWords   []string        `json:"ad_block_words"`
	CMSEnabled         bool   `json:"cms_enabled"`
	CMSMode            string `json:"cms_mode,omitempty"` // "wecom_forward" | "open_api"
	CMSURL             string `json:"cms_url,omitempty"`
	CMSToken           string `json:"cms_token,omitempty"`
	CMSForwardURL      string `json:"cms_forward_url,omitempty"`
	CMSWeComCorpID     string `json:"cms_wecom_corp_id,omitempty"`
	CMSWeComToken      string `json:"cms_wecom_token,omitempty"`
	CMSWeComAESKey     string `json:"cms_wecom_aes_key,omitempty"`
	CMSAutoSyncEnabled bool   `json:"cms_auto_sync_enabled,omitempty"`
	CMSJellyfinURL     string `json:"cms_jellyfin_url,omitempty"`
	CMSJellyfinAPIKey  string `json:"cms_jellyfin_api_key,omitempty"`
}

func isSensitiveRSSQueryKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	switch k {
	case "passkey", "key", "token", "auth", "authkey", "secret", "sign", "sig", "signature", "uid", "pwd", "password",
		"jackett_apikey", "apikey", "api_key", "rsskey", "rss_key", "cookie", "credential", "downhash", "dlkey", "torrent_pass":
		return true
	}
	return strings.Contains(k, "passkey") || strings.Contains(k, "token") || strings.Contains(k, "secret") || strings.Contains(k, "apikey")
}

// Free text (descriptions, filenames, errors) can contain links embedded in
// prose, or isolated query fragments. Never display those as resource metadata.
var (
	rssTextURLRE    = regexp.MustCompile(`(?i)(?:https?://|magnet:\?|ed2k://|ftp://|www\.)[^\s<>"']+`)
	rssAssignmentRE = regexp.MustCompile(`(?i)\b([a-z0-9_-]+)\s*=\s*`)
)

func hasRSSCredential(text string, includePath bool) bool {
	// A magnet tracker or redirect target may itself contain an encoded URL.
	for range 2 {
		if !strings.Contains(text, "%") {
			break
		}
		decoded, err := url.QueryUnescape(text)
		if err != nil {
			break
		}
		text = decoded
	}
	if !strings.Contains(text, "=") {
		return false
	}
	for _, match := range rssAssignmentRE.FindAllStringSubmatch(text, -1) {
		if isSensitiveRSSQueryKey(match[1]) || (includePath && strings.EqualFold(match[1], "path")) {
			return true
		}
	}
	return false
}

func publicRSSText(text string) string {
	text = strings.TrimSpace(rssTextURLRE.ReplaceAllString(text, ""))
	if hasRSSCredential(text, true) {
		return ""
	}
	return text
}

// MaskRSSURL masks sensitive query parameters (such as passkey/token/downhash) and URL credentials
// while keeping the host, path, and non-secret parameters readable.
func MaskRSSURL(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		// Never return malformed, potentially credential-bearing input verbatim.
		return "********", true
	}
	if hasRSSCredential(u.Path, true) {
		return "********", true
	}
	query, err := url.QueryUnescape(u.RawQuery)
	if err != nil {
		return "********", true
	}
	hasSecret := false
	// Jackett's /dl/ path is an encrypted download token. "path" on a
	// regular detail page, however, may be a perfectly public directory.
	privatePath := isLikelyTorrentDownloadURL(trimmed, "") ||
		strings.Contains(strings.ToLower(query), "jackett_apikey")
	if u.User != nil {
		// A username alone can be a credential too.
		u.User = url.User("********")
		hasSecret = true
	}
	if u.RawQuery != "" {
		parts := strings.Split(u.RawQuery, "&")
		for i, part := range parts {
			if part == "" {
				continue
			}
			k, v, hasEq := strings.Cut(part, "=")
			decK, _ := url.QueryUnescape(k)
			if hasRSSCredential(decK, privatePath) {
				// The entire assignment was encoded as a single query key.
				parts[i] = "********"
				hasSecret = true
				continue
			}
			if hasEq && v != "" && (isSensitiveRSSQueryKey(decK) ||
				(privatePath && strings.EqualFold(strings.TrimSpace(decK), "path")) ||
				hasRSSCredential(part, privatePath) || hasRSSCredential(v, true)) {
				parts[i] = k + "=********"
				hasSecret = true
			}
		}
		u.RawQuery = strings.Join(parts, "&")
	}
	if hasRSSCredential(u.Fragment, true) {
		u.Fragment = ""
		hasSecret = true
	}
	masked := u.String()
	if u.User != nil {
		masked = strings.Replace(masked, u.User.String()+"@", "********@", 1)
	}
	return masked, hasSecret
}

// RedactURLInError removes sensitive query parameters from error messages that may embed a request URL.
func RedactURLInError(err error, rawURL string) error {
	if err == nil {
		return nil
	}
	// url.Error may include a redirect target, an escaped copy, or only part of
	// the failing URL. Do not attempt literal replacement of individual secrets.
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	var status *feedHTTPError
	if errors.As(err, &status) {
		// Keep numeric HTTP status and Retry-After, not an upstream response body.
		return status
	}
	if errors.Is(err, errTorrentTooLarge) {
		return errTorrentTooLarge
	}
	if _, sensitive := MaskRSSURL(rawURL); sensitive || hasRSSCredential(err.Error(), true) {
		return fmt.Errorf("请求上游站点失败，请检查网络和鉴权配置")
	}
	return err
}

func (c ExternalSourcesConfig) Masked() ExternalSourcesConfig {
	out := c
	if strings.TrimSpace(out.PanSouToken) != "" {
		out.PanSouToken = "********"
	}
	if strings.TrimSpace(out.CMSToken) != "" {
		out.CMSToken = "********"
	}
	if strings.TrimSpace(out.CMSWeComToken) != "" {
		out.CMSWeComToken = "********"
	}
	if strings.TrimSpace(out.CMSWeComAESKey) != "" {
		out.CMSWeComAESKey = "********"
	}
	if strings.TrimSpace(out.CMSJellyfinAPIKey) != "" {
		out.CMSJellyfinAPIKey = "********"
	}
	if len(c.CustomFeeds) > 0 {
		maskedFeeds := make([]CustomRSSFeed, len(c.CustomFeeds))
		for i, f := range c.CustomFeeds {
			mf := f
			mf.Name = publicRSSText(f.Name)
			maskedURL, hasSecret := MaskRSSURL(f.URL)
			mf.URL = maskedURL
			mf.HasSecretURL = hasSecret
			maskedFeeds[i] = mf
		}
		out.CustomFeeds = maskedFeeds
	} else {
		out.CustomFeeds = []CustomRSSFeed{}
	}
	return out
}

func (c ExternalSourcesConfig) EffectiveCMSMode() string {
	mode := strings.ToLower(strings.TrimSpace(c.CMSMode))
	if mode == "wecom_forward" || mode == "open_api" {
		return mode
	}
	if strings.TrimSpace(c.CMSForwardURL) != "" {
		return "wecom_forward"
	}
	return "open_api"
}

func DefaultExternalSourcesConfig() ExternalSourcesConfig {
	return ExternalSourcesConfig{
		PanSouEnabled: true,
		PanSouURL:     "http://192.168.31.142:7124",
		TGChannels:    []string{"QukanMovie", "Lsp115"},
		CustomFeeds:   []CustomRSSFeed{},
		AdBlockWords:  []string{},
	}
}

var (
	// Pure ad / cross-promotion posts to drop completely.
	adSpamMessageRE = regexp.MustCompile(`(?i)(?:#频道互推|#相似推荐|加入互推|赚邀请奖励|TG必备的搜索引擎|快搜kuai|@kuai\b|成人极速版|成人抖音|澳门新葡京|葡京娱乐|博彩|约炮|同城交友|免费看片|福利视频|梯子推荐|便宜机场|机场推荐|邀请码注册|返佣)`)

	// Ad / footer lines inside an otherwise valid media post to strip out.
	adFooterLineRE = regexp.MustCompile(`(?i)^\s*(?:✈️|🤖|🔍|🙋|📢|👉|🤝|🍄|🍿|📎|🔗|📖|🔖|👥|🌍|🗣|⭐️|🌟|📽|📡|🏷|📝|📅|🆔|📁|🎉|---+|===+|机场[:：]|投稿[:：]|投稿人[:：]|搜索[:：]|链接[:：]|标签[:：]|简介[:：]|剧情简介[:：]|发行时间[:：]|首播日期[:：]|主演[:：]|评分[:：]|类型[:：]|地区[:：]|语言[:：]|播出进度[:：]|#频道互推|#相似推荐|机器人[:：])`)

	// Inline spam prefixes often prepended to BT4G / pan notes.
	inlinePromoPrefixRE = regexp.MustCompile(`(?i)(?:❣️\s*)?[【\[](?:更多高清影视请访问|不太灵影视发布|高清剧集网发布|91成人[^】\]]*|[^】\]]*(?:\.xyz|\.cc|\.top|成人|抖音|手机搜|请访问))[^】\]]*[】\]]\s*(?:❣️\s*)?`)

	// Trailing spam tags inside a single-line note.
	inlinePromoSuffixRE = regexp.MustCompile(`(?i)(?:✈️\s*机场.*|🤖\s*投稿.*|🔍\s*搜索.*|红杏云.*|糖果云.*|乌龟云.*|蘑菇Emby.*)$`)

	// Leading label prefix like "名称: " or "资源名称："
	noteNamePrefixRE = regexp.MustCompile(`^\s*(?:名称|片名|剧名|资源名称|资源标题)\s*[:：]\s*`)
)

// IsAdSpam returns true if the full post/title clearly represents pure spam/cross-promotion.
func IsAdSpam(text string, extraBlockWords []string) bool {
	if adSpamMessageRE.MatchString(text) {
		return true
	}
	low := strings.ToLower(text)
	for _, w := range extraBlockWords {
		w = strings.ToLower(strings.TrimSpace(w))
		if w != "" && strings.Contains(low, w) {
			return true
		}
	}
	return false
}

// CleanMediaTitle strips promotional prefixes, airport/bot footer lines, and noise
// from a TG post or PanSou note while preserving movie/show title, season/episode,
// resolution, HDR/codec, and file size.
func CleanMediaTitle(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	lines := strings.Split(raw, "\n")
	kept := make([]string, 0, 3)
	sizeLine := ""
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		if strings.HasPrefix(l, "💾") {
			sizeVal := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(l, "💾"), "大小："))
			sizeVal = strings.TrimSpace(strings.TrimPrefix(sizeVal, "大小:"))
			if sizeVal != "" && sizeLine == "" {
				sizeLine = sizeVal
			}
			continue
		}
		if adFooterLineRE.MatchString(l) {
			continue
		}
		l = inlinePromoPrefixRE.ReplaceAllString(l, "")
		l = inlinePromoSuffixRE.ReplaceAllString(l, "")
		l = noteNamePrefixRE.ReplaceAllString(l, "")
		// Trim decorative leading media icons
		l = strings.TrimLeft(l, "📺🎥🎬🗂📀✨🔥💎 ")
		// Remove stray trailing " 0" rating placeholder occasionally seen in QukanMovie titles
		l = regexp.MustCompile(`\s+0$`).ReplaceAllString(l, "")
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
			continue
		}
		kept = append(kept, l)
		if len(kept) >= 2 {
			break
		}
	}
	if len(kept) == 0 {
		fallback := strings.TrimSpace(inlinePromoPrefixRE.ReplaceAllString(raw, ""))
		fallback = strings.TrimSpace(strings.Split(fallback, "\n")[0])
		return fallback
	}
	title := strings.Join(kept, " · ")
	if sizeLine != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(sizeLine)) {
		title += " [" + sizeLine + "]"
	}
	return strings.TrimSpace(title)
}

func NormalizeTGChannelName(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimPrefix(s, "t.me/s/")
	s = strings.TrimPrefix(s, "t.me/")
	s = strings.TrimPrefix(s, "telegram.me/s/")
	s = strings.TrimPrefix(s, "telegram.me/")
	s = strings.TrimPrefix(s, "@")
	if idx := strings.IndexAny(s, "/?# "); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}
