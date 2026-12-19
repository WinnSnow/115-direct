package rsssub

import (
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
	case "passkey", "key", "token", "auth", "authkey", "secret", "sign", "sig", "pwd", "password",
		"apikey", "api_key", "rsskey", "rss_key", "cookie", "credential", "downhash", "dlkey", "torrent_pass":
		return true
	}
	return strings.Contains(k, "passkey") || strings.Contains(k, "token") || strings.Contains(k, "secret") || strings.Contains(k, "apikey")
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
		return trimmed, false
	}
	hasSecret := false
	if u.User != nil {
		if _, hasPwd := u.User.Password(); hasPwd {
			u.User = url.UserPassword(u.User.Username(), "********")
			hasSecret = true
		}
	}
	if u.RawQuery != "" {
		parts := strings.Split(u.RawQuery, "&")
		for i, part := range parts {
			if part == "" {
				continue
			}
			k, v, hasEq := strings.Cut(part, "=")
			decK, _ := url.QueryUnescape(k)
			if decK == "" {
				decK = k
			}
			if isSensitiveRSSQueryKey(decK) && hasEq && v != "" {
				parts[i] = k + "=********"
				hasSecret = true
			}
		}
		u.RawQuery = strings.Join(parts, "&")
	}
	return u.String(), hasSecret
}

// RedactURLInError removes sensitive query parameters from error messages that may embed a request URL.
func RedactURLInError(err error, rawURL string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if rawURL != "" && strings.Contains(msg, rawURL) {
		masked, _ := MaskRSSURL(rawURL)
		msg = strings.ReplaceAll(msg, rawURL, masked)
		return fmt.Errorf("%s", msg)
	}
	if u, parseErr := url.Parse(strings.TrimSpace(rawURL)); parseErr == nil && u.RawQuery != "" {
		for _, part := range strings.Split(u.RawQuery, "&") {
			k, v, hasEq := strings.Cut(part, "=")
			if hasEq && len(v) >= 6 && isSensitiveRSSQueryKey(k) && strings.Contains(msg, v) {
				msg = strings.ReplaceAll(msg, v, "********")
			}
		}
		if msg != err.Error() {
			return fmt.Errorf("%s", msg)
		}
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
