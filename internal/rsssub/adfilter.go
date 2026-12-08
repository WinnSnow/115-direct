package rsssub

import (
	"regexp"
	"strings"
)

// ExternalSourcesConfig stores user-configurable PanSou, public TG channels, and CMS push target settings.
type ExternalSourcesConfig struct {
	PanSouEnabled  bool     `json:"pansou_enabled"`
	PanSouURL      string   `json:"pansou_url"`
	PanSouToken    string   `json:"pansou_token,omitempty"`
	TGChannels     []string `json:"tg_channels"`
	AdBlockWords   []string `json:"ad_block_words"`
	CMSEnabled     bool     `json:"cms_enabled"`
	CMSMode        string   `json:"cms_mode,omitempty"` // "wecom_forward" | "open_api"
	CMSURL         string   `json:"cms_url,omitempty"`
	CMSToken       string   `json:"cms_token,omitempty"`
	CMSForwardURL  string   `json:"cms_forward_url,omitempty"`
	CMSWeComCorpID string   `json:"cms_wecom_corp_id,omitempty"`
	CMSWeComToken  string   `json:"cms_wecom_token,omitempty"`
	CMSWeComAESKey string   `json:"cms_wecom_aes_key,omitempty"`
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
