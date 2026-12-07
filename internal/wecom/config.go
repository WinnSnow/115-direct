package wecom

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var (
	accessTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)
	extraAppIDPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{2,48}$`)
)

func validateBaseURL(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("公网管理地址须为有效的 HTTP/HTTPS 地址，不含账号、查询参数或片段")
	}
	return nil
}

func (c Config) Validate() error {
	if c.ShareRepeatPolicy != "" && c.ShareRepeatPolicy != "updates" && c.ShareRepeatPolicy != "skip" {
		return fmt.Errorf("重复分享策略须为检查更新或直接提示已转存")
	}
	if c.ShareCheckMinutes != nil && (*c.ShareCheckMinutes < 0 || *c.ShareCheckMinutes > 1440) {
		return fmt.Errorf("重复分享检查间隔须为0至1440分钟")
	}
	if c.MenuEnabled && !c.MenuOrganize && !c.MenuFullSync && !c.MenuIncrementalSync {
		return fmt.Errorf("启用企业微信应用菜单时至少选择一个按钮")
	}
	if c.Enabled && c.CallbackAccessToken == "" {
		return fmt.Errorf("启用企业微信前请配置回调入口 Token")
	}
	if c.CallbackAccessToken != "" && !accessTokenPattern.MatchString(c.CallbackAccessToken) {
		return fmt.Errorf("回调入口 Token 须为32至128位字母、数字、下划线或短横线，建议使用随机生成")
	}
	if err := validateBaseURL(c.CallbackBaseURL); err != nil {
		return err
	}
	if len(c.ExtraApps) > 16 {
		return fmt.Errorf("扩展企业微信应用最多配置 16 个")
	}
	seenIDs := map[string]bool{}
	for _, app := range c.ExtraApps {
		id := strings.TrimSpace(app.ID)
		if id == "" || strings.EqualFold(id, "primary") || !extraAppIDPattern.MatchString(id) {
			return fmt.Errorf("扩展企业微信应用 ID「%s」无效，须为 2 至 48 位字母、数字、下划线或短横线且不能为 primary", id)
		}
		key := strings.ToLower(id)
		if seenIDs[key] {
			return fmt.Errorf("扩展企业微信应用 ID 重复：%s", id)
		}
		seenIDs[key] = true
		name := strings.TrimSpace(app.Name)
		if name == "" || len([]rune(name)) > 60 {
			return fmt.Errorf("扩展企业微信应用「%s」名称不能为空且不超过 60 字", id)
		}
		mode := app.EffectiveMode()
		if app.ForwardURL != "" {
			u, err := url.Parse(strings.TrimSpace(app.ForwardURL))
			if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
				return fmt.Errorf("应用「%s」CMS 转发地址须为有效的 HTTP/HTTPS 地址", name)
			}
		}
		if mode == "cms_forward" {
			if app.Enabled && strings.TrimSpace(app.ForwardURL) == "" {
				return fmt.Errorf("应用「%s」启用 CMS 企微加密转发时必须填写转发地址（FORWARD_URL）", name)
			}
			// CMS apps manage their own WeCom menus & callbacks; never validate or require local callback/menu fields.
			continue
		}
		if app.ShareRepeatPolicy != "" && app.ShareRepeatPolicy != "updates" && app.ShareRepeatPolicy != "skip" {
			return fmt.Errorf("应用「%s」重复分享策略无效", name)
		}
		if app.ShareCheckMinutes != nil && (*app.ShareCheckMinutes < 0 || *app.ShareCheckMinutes > 1440) {
			return fmt.Errorf("应用「%s」重复分享检查间隔须为 0 至 1440 分钟", name)
		}
		if app.CallbackEnabled && !app.DisableMenuSync && app.MenuEnabled && !app.MenuOrganize && !app.MenuFullSync && !app.MenuIncrementalSync {
			return fmt.Errorf("应用「%s」启用菜单时至少选择一个按钮", name)
		}
		if app.Enabled && app.CallbackEnabled && app.CallbackAccessToken == "" {
			return fmt.Errorf("应用「%s」启用双向回调前请配置回调入口 Token", name)
		}
		if app.CallbackAccessToken != "" && !accessTokenPattern.MatchString(app.CallbackAccessToken) {
			return fmt.Errorf("应用「%s」回调入口 Token 须为 32 至 128 位字母、数字、下划线或短横线", name)
		}
		if err := validateBaseURL(app.CallbackBaseURL); err != nil {
			return fmt.Errorf("应用「%s」%w", name, err)
		}
	}
	return nil
}

func (c Config) CallbackURL() (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	if c.CallbackBaseURL == "" || c.CallbackAccessToken == "" {
		return "", fmt.Errorf("请先保存公网管理地址与回调入口 Token")
	}
	u, err := url.Parse(c.CallbackBaseURL)
	if err != nil {
		return "", err
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/callbacks/wecom"
	u.RawPath = ""
	u.RawQuery = url.Values{"access_token": {c.CallbackAccessToken}}.Encode()
	return u.String(), nil
}

func (c Config) CallbackURLForApp(appID string) (string, error) {
	id := strings.TrimSpace(appID)
	if id == "" || strings.EqualFold(id, "primary") {
		return c.CallbackURL()
	}
	if err := c.Validate(); err != nil {
		return "", err
	}
	app, ok := c.FindExtraApp(id)
	if !ok {
		return "", fmt.Errorf("未找到指定的企业微信应用：%s", id)
	}
	baseURL := strings.TrimSpace(app.CallbackBaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(c.CallbackBaseURL)
	}
	if baseURL == "" || app.CallbackAccessToken == "" {
		return "", fmt.Errorf("请先为应用「%s」保存公网回调基础地址与回调入口 Token", app.Name)
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return "", err
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/callbacks/wecom/" + url.PathEscape(app.ID)
	u.RawPath = ""
	u.RawQuery = url.Values{"access_token": {app.CallbackAccessToken}}.Encode()
	return u.String(), nil
}
