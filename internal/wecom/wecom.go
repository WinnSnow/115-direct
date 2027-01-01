package wecom

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/syncer"
)

type ExtraApp struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Mode                 string   `json:"mode,omitempty"` // "push_only" | "bidirectional" | "cms_forward"
	Enabled              bool     `json:"enabled"`
	CorpID               string   `json:"corp_id"`
	AgentID              string   `json:"agent_id,omitempty"`
	Secret               string   `json:"secret,omitempty"`
	ForwardURL           string   `json:"forward_url,omitempty"`
	DisableMenuSync      bool     `json:"disable_menu_sync,omitempty"`
	CallbackEnabled      bool     `json:"callback_enabled,omitempty"`
	Token                string   `json:"token,omitempty"`
	EncodingAESKey       string   `json:"encoding_aes_key,omitempty"`
	CallbackAccessToken  string   `json:"callback_access_token,omitempty"`
	CallbackBaseURL      string   `json:"callback_base_url,omitempty"`
	ShareEnabled         *bool    `json:"share_enabled,omitempty"`
	ShareRepeatPolicy    string   `json:"share_repeat_policy,omitempty"`
	ShareCheckMinutes    *int     `json:"share_check_minutes,omitempty"`
	MenuEnabled          bool     `json:"menu_enabled,omitempty"`
	MenuOrganize         bool     `json:"menu_organize,omitempty"`
	MenuFullSync         bool     `json:"menu_full_sync,omitempty"`
	MenuIncrementalSync  bool     `json:"menu_incremental_sync,omitempty"`
	AllowUsers           []string `json:"allow_users,omitempty"`
	AlertUsers           []string `json:"alert_users,omitempty"`
	AlertPanAuth         *bool    `json:"alert_pan_auth,omitempty"`
	AlertPlaybackFail    *bool    `json:"alert_playback_fail,omitempty"`
	AlertOrganizeFail    *bool    `json:"alert_organize_fail,omitempty"`
	NotifyIngestDone     *bool    `json:"notify_ingest_done,omitempty"`
	AlertDownloadFail    *bool    `json:"alert_download_fail,omitempty"`
	NotifyQBDownloadDone bool     `json:"notify_qb_download_done,omitempty"`
	NotifyQBUploadDone   bool     `json:"notify_qb_upload_done,omitempty"`
}

func (e ExtraApp) EffectiveMode() string {
	m := strings.ToLower(strings.TrimSpace(e.Mode))
	if m == "cms_forward" || m == "bidirectional" || m == "push_only" {
		return m
	}
	if strings.TrimSpace(e.ForwardURL) != "" {
		return "cms_forward"
	}
	if e.CallbackEnabled {
		return "bidirectional"
	}
	return "push_only"
}

func (e ExtraApp) MenuSyncForbidden() bool {
	return e.DisableMenuSync || e.EffectiveMode() == "cms_forward" || e.EffectiveMode() == "push_only" || !e.CallbackEnabled
}

type AppInfo struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	CorpID          string `json:"corp_id"`
	AgentID         string `json:"agent_id"`
	Enabled         bool   `json:"enabled"`
	CallbackEnabled bool   `json:"callback_enabled"`
	IsPrimary       bool   `json:"is_primary"`
}

type Config struct {
	Enabled              bool       `json:"enabled"`
	CorpID               string     `json:"corp_id"`
	AgentID              string     `json:"agent_id"`
	Secret               string     `json:"secret"`
	Token                string     `json:"token"`
	EncodingAESKey       string     `json:"encoding_aes_key"`
	CallbackAccessToken  string     `json:"callback_access_token"`
	CallbackBaseURL      string     `json:"callback_base_url"`
	ShareEnabled         *bool      `json:"share_enabled,omitempty"`
	ShareRepeatPolicy    string     `json:"share_repeat_policy,omitempty"`
	ShareCheckMinutes    *int       `json:"share_check_minutes,omitempty"`
	MenuEnabled          bool       `json:"menu_enabled,omitempty"`
	MenuOrganize         bool       `json:"menu_organize,omitempty"`
	MenuFullSync         bool       `json:"menu_full_sync,omitempty"`
	MenuIncrementalSync  bool       `json:"menu_incremental_sync,omitempty"`
	AllowUsers           []string   `json:"allow_users"`
	AlertUsers           []string   `json:"alert_users,omitempty"`
	AlertPanAuth         *bool      `json:"alert_pan_auth,omitempty"`
	AlertPlaybackFail    *bool      `json:"alert_playback_fail,omitempty"`
	AlertOrganizeFail    *bool      `json:"alert_organize_fail,omitempty"`
	NotifyIngestDone     *bool      `json:"notify_ingest_done,omitempty"`
	AlertDownloadFail    *bool      `json:"alert_download_fail,omitempty"`
	NotifyQBDownloadDone bool       `json:"notify_qb_download_done,omitempty"`
	NotifyQBUploadDone   bool       `json:"notify_qb_upload_done,omitempty"`
	ExtraApps            []ExtraApp `json:"extra_apps,omitempty"`
}

func boolPtr(v bool) *bool { return &v }

func (e ExtraApp) AsConfig(parentBaseURL string) Config {
	baseURL := strings.TrimSpace(e.CallbackBaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(parentBaseURL)
	}
	// Extra apps default operational alerts to opt-in (false) so adding a push-only
	// app (e.g. CMS WeCom) does not unexpectedly spam it with 115-direct alerts.
	panAuth := e.AlertPanAuth
	if panAuth == nil {
		panAuth = boolPtr(false)
	}
	playbackFail := e.AlertPlaybackFail
	if playbackFail == nil {
		playbackFail = boolPtr(false)
	}
	orgFail := e.AlertOrganizeFail
	if orgFail == nil {
		orgFail = boolPtr(false)
	}
	ingestDone := e.NotifyIngestDone
	if ingestDone == nil {
		ingestDone = boolPtr(false)
	}
	downloadFail := e.AlertDownloadFail
	if downloadFail == nil {
		downloadFail = boolPtr(false)
	}
	return Config{
		AlertDownloadFail:    downloadFail,
		NotifyQBDownloadDone: e.NotifyQBDownloadDone,
		NotifyQBUploadDone:   e.NotifyQBUploadDone,
		Enabled:              e.Enabled,
		CorpID:               strings.TrimSpace(e.CorpID),
		AgentID:              strings.TrimSpace(e.AgentID),
		Secret:               e.Secret,
		Token:                e.Token,
		EncodingAESKey:       e.EncodingAESKey,
		CallbackAccessToken:  e.CallbackAccessToken,
		CallbackBaseURL:      baseURL,
		ShareEnabled:         e.ShareEnabled,
		ShareRepeatPolicy:    e.ShareRepeatPolicy,
		ShareCheckMinutes:    e.ShareCheckMinutes,
		MenuEnabled:          e.MenuEnabled && !e.MenuSyncForbidden(),
		MenuOrganize:         e.MenuOrganize,
		MenuFullSync:         e.MenuFullSync,
		MenuIncrementalSync:  e.MenuIncrementalSync,
		AllowUsers:           e.AllowUsers,
		AlertUsers:           e.AlertUsers,
		AlertPanAuth:         panAuth,
		AlertPlaybackFail:    playbackFail,
		AlertOrganizeFail:    orgFail,
		NotifyIngestDone:     ingestDone,
	}
}

func (c Config) FindExtraApp(appID string) (ExtraApp, bool) {
	id := strings.TrimSpace(appID)
	for _, app := range c.ExtraApps {
		if strings.EqualFold(strings.TrimSpace(app.ID), id) {
			return app, true
		}
	}
	return ExtraApp{}, false
}

func (c Config) AppConfig(appID string) (cfg Config, name string, callbackEnabled bool, ok bool) {
	id := strings.TrimSpace(appID)
	if id == "" || strings.EqualFold(id, "primary") {
		return c, "主应用", c.Enabled, true
	}
	app, found := c.FindExtraApp(id)
	if !found {
		return Config{}, "", false, false
	}
	return app.AsConfig(c.CallbackBaseURL), strings.TrimSpace(app.Name), app.CallbackEnabled, true
}

func (c Config) ListApps() []AppInfo {
	out := make([]AppInfo, 0, 1+len(c.ExtraApps))
	if c.Enabled && strings.TrimSpace(c.CorpID) != "" && strings.TrimSpace(c.AgentID) != "" {
		out = append(out, AppInfo{
			ID:              "primary",
			Name:            "主应用（115-direct）",
			CorpID:          strings.TrimSpace(c.CorpID),
			AgentID:         strings.TrimSpace(c.AgentID),
			Enabled:         true,
			CallbackEnabled: true,
			IsPrimary:       true,
		})
	}
	for _, app := range c.ExtraApps {
		if !app.Enabled || strings.TrimSpace(app.CorpID) == "" || strings.TrimSpace(app.AgentID) == "" || strings.TrimSpace(app.Secret) == "" {
			continue
		}
		out = append(out, AppInfo{
			ID:              strings.TrimSpace(app.ID),
			Name:            strings.TrimSpace(app.Name),
			CorpID:          strings.TrimSpace(app.CorpID),
			AgentID:         strings.TrimSpace(app.AgentID),
			Enabled:         true,
			CallbackEnabled: app.CallbackEnabled && app.EffectiveMode() == "bidirectional",
			IsPrimary:       false,
		})
	}
	return out
}

type cachedToken struct {
	value string
	until time.Time
}

type Handler struct {
	Store          *store.Store
	Pan            pan115.Provider
	Jobs           *organize.Service
	Sync           *syncer.Service
	Config         func(context.Context) (Config, error)
	StatusSnapshot func(context.Context) string
	HTTP           *http.Client
	mu             sync.Mutex
	tokens         map[string]cachedToken
	alertCooldowns map[string]time.Time
}

func (h *Handler) InvalidateToken() {
	h.mu.Lock()
	h.tokens = nil
	h.mu.Unlock()
}

func (h *Handler) invalidateTokenKey(corpID, secret string) {
	h.mu.Lock()
	if h.tokens != nil {
		delete(h.tokens, corpID+"\x00"+secret)
	}
	h.mu.Unlock()
}

func encodeSender(appID, user string) string {
	id := strings.TrimSpace(appID)
	if id == "" || strings.EqualFold(id, "primary") {
		return user
	}
	return id + "::" + user
}

func splitSender(sender string) (appID, user string) {
	if idx := strings.Index(sender, "::"); idx > 0 {
		return sender[:idx], sender[idx+2:]
	}
	return "", sender
}

var (
	tmdbRE = regexp.MustCompile(`(?i)tmdb\s*[:：=]\s*(movie|tv)\s*[:：=]\s*(\d+)`)
)

func NewHandler(st *store.Store, jobs *organize.Service, loader func(context.Context) (Config, error)) *Handler {
	return &Handler{Store: st, Jobs: jobs, Config: loader, HTTP: &http.Client{Timeout: 15 * time.Second}}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.ServeAppHTTP(w, r, "")
}

func (h *Handler) ServeAppHTTP(w http.ResponseWriter, r *http.Request, appID string) {
	rootCfg, err := h.Config(r.Context())
	if err != nil {
		h.callbackError(w, r, http.StatusServiceUnavailable, "callback not configured", "企业微信回调未启用或配置读取失败")
		return
	}
	cfg, appName, cbEnabled, ok := rootCfg.AppConfig(appID)
	if !ok || !cfg.Enabled || (strings.TrimSpace(appID) != "" && !strings.EqualFold(strings.TrimSpace(appID), "primary") && !cbEnabled) {
		h.callbackError(w, r, http.StatusServiceUnavailable, "callback not configured", fmt.Sprintf("企业微信应用(%s)回调未启用或不存在", strings.TrimSpace(appName)))
		return
	}
	if cfg.CallbackAccessToken == "" {
		h.callbackError(w, r, http.StatusServiceUnavailable, "callback access token not configured", "企业微信回调入口 Token 未配置")
		return
	}
	// Gate all methods before reading or decoding the callback body.
	values := r.URL.Query()["access_token"]
	var supplied string
	if len(values) == 1 {
		supplied = values[0]
	}
	expectedHash, suppliedHash := sha256.Sum256([]byte(cfg.CallbackAccessToken)), sha256.Sum256([]byte(supplied))
	if supplied == "" || subtle.ConstantTimeCompare(expectedHash[:], suppliedHash[:]) != 1 {
		h.callbackError(w, r, http.StatusForbidden, "callback access denied", "企业微信回调入口 Token 缺失或不匹配，请核对企业微信后台的完整回调地址")
		return
	}
	if r.Method == http.MethodGet {
		h.verify(w, r, cfg)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var envelope struct {
		Encrypt string `xml:"Encrypt"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		h.callbackError(w, r, http.StatusRequestEntityTooLarge, "invalid callback body", "企业微信回调正文读取失败或超过大小限制")
		return
	}
	if xml.Unmarshal(body, &envelope) != nil || envelope.Encrypt == "" {
		h.callbackError(w, r, http.StatusBadRequest, "invalid callback payload", "企业微信回调缺少有效的加密消息")
		return
	}
	expectedSig := Signature(cfg.Token, r.URL.Query().Get("timestamp"), r.URL.Query().Get("nonce"), envelope.Encrypt)
	if subtle.ConstantTimeCompare([]byte(expectedSig), []byte(r.URL.Query().Get("msg_signature"))) != 1 {
		h.callbackError(w, r, http.StatusForbidden, "signature mismatch", "企业微信回调签名校验失败，请核对企业微信签名 Token")
		return
	}
	plain, err := Decrypt(cfg.EncodingAESKey, cfg.CorpID, envelope.Encrypt)
	if err != nil {
		h.callbackError(w, r, http.StatusBadRequest, "decrypt failed", "企业微信回调解密失败，请核对 EncodingAESKey 和企业 ID")
		return
	}
	var message struct {
		FromUser    string `xml:"FromUserName"`
		MsgType     string `xml:"MsgType"`
		Content     string `xml:"Content"`
		URL         string `xml:"Url"`
		Title       string `xml:"Title"`
		Description string `xml:"Description"`
		MsgID       string `xml:"MsgId"`
		CreateTime  int64  `xml:"CreateTime"`
		Event       string `xml:"Event"`
		EventKey    string `xml:"EventKey"`
	}
	if xml.Unmarshal(plain, &message) != nil {
		h.callbackError(w, r, http.StatusBadRequest, "invalid message XML", "企业微信回调解密后的消息 XML 解析失败")
		return
	}
	if message.MsgType == "text" || message.MsgType == "link" || message.MsgType == "event" {
		if !allowed(cfg.AllowUsers, message.FromUser) {
			h.audit(r.Context(), fmt.Sprintf("企业微信(%s)消息被 UserID 白名单拒绝：%s", appName, message.FromUser))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("success"))
			return
		}
		dedup := message.MsgID
		if dedup == "" {
			sum := sha256.Sum256([]byte(message.FromUser + strconv.FormatInt(message.CreateTime, 10) + message.MsgType + message.Event + message.EventKey + message.Content + message.URL + message.Title + message.Description))
			dedup = hex.EncodeToString(sum[:])
		}
		if strings.TrimSpace(appID) != "" && !strings.EqualFold(strings.TrimSpace(appID), "primary") {
			dedup = strings.TrimSpace(appID) + ":" + dedup
		}
		fresh := true
		if h.Store != nil {
			fresh, err = h.Store.DeduplicateMessage(r.Context(), dedup)
			if err != nil {
				h.callbackError(w, r, http.StatusInternalServerError, "message storage failed", "企业微信消息去重记录保存失败，请重试")
				return
			}
		}
		if fresh {
			routedSender := encodeSender(appID, message.FromUser)
			h.audit(r.Context(), fmt.Sprintf("企业微信(%s)消息已接收：类型=%s 事件=%s 按钮=%s", appName, message.MsgType, message.Event, message.EventKey))
			if message.MsgType == "link" {
				go h.handleText(routedSender, message.URL+"\n"+message.Title+"\n"+message.Description)
			} else if message.MsgType == "text" {
				go h.handleText(routedSender, message.Content)
			} else {
				go h.handleEvent(routedSender, message.Event, message.EventKey)
			}
		} else {
			h.audit(r.Context(), fmt.Sprintf("企业微信(%s)重复消息已忽略", appName))
		}
	} else {
		h.audit(r.Context(), fmt.Sprintf("企业微信(%s)消息已忽略：不支持的消息类型=%s，请发送文字或链接卡片", appName, message.MsgType))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("success"))
}

func (h *Handler) callbackError(w http.ResponseWriter, r *http.Request, status int, response, reason string) {
	if h.Store != nil {
		h.Store.Log(r.Context(), "wecom", "warning", fmt.Sprintf("%s：方法=%s 状态=%d", reason, r.Method, status))
	}
	http.Error(w, response, status)
}

func (h *Handler) audit(ctx context.Context, message string) {
	if h.Store != nil {
		h.Store.Audit(ctx, "wecom", message)
	}
}

func (h *Handler) handleEvent(sender, event, key string) {
	if !strings.EqualFold(event, "click") {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	rootCfg, err := h.Config(ctx)
	if err != nil {
		return
	}
	appID, _ := splitSender(sender)
	cfg, _, _, ok := rootCfg.AppConfig(appID)
	if !ok {
		return
	}
	if !cfg.MenuEnabled {
		_ = h.Send(ctx, sender, "应用菜单操作未启用，请在系统设置中开启并同步菜单。")
		return
	}
	switch key {
	case "115_organize":
		if !cfg.MenuOrganize {
			_ = h.Send(ctx, sender, "网盘整理按钮已关闭。")
			return
		}
		if h.Jobs == nil {
			_ = h.Send(ctx, sender, "整理服务尚未就绪。")
			return
		}
		result, err := h.Jobs.ReconcileLibrary(ctx)
		if err != nil {
			_ = h.Send(ctx, sender, notice.Text("网盘整理失败", "请检查 115 登录状态和整理目录后重试。"))
			return
		}
		_ = h.Send(ctx, sender, notice.Text("网盘整理完成", fmt.Sprintf("新建目录 %d 个 · 移动 %d 项 · 跳过 %d 项", result.Created, result.Moved, result.Skipped)))
	case "115_full_sync", "115_incremental_sync":
		full := key == "115_full_sync"
		if full && !cfg.MenuFullSync || !full && !cfg.MenuIncrementalSync {
			_ = h.Send(ctx, sender, "该同步按钮已关闭。")
			return
		}
		if h.Sync == nil {
			_ = h.Send(ctx, sender, "同步服务尚未就绪。")
			return
		}
		if err := h.Sync.Queue(full); err != nil {
			_ = h.Send(ctx, sender, notice.Text("同步未启动", "请到「入库与追更 → 媒体同步」查看运行状态。"))
			return
		}
		if full {
			_ = h.Send(ctx, sender, notice.Text("全量同步已排队", "无需重复提交。"))
		} else {
			_ = h.Send(ctx, sender, notice.Text("增量同步已排队", "无需重复提交。"))
		}
	}
}

type menuButton struct {
	Type string `json:"type"`
	Name string `json:"name"`
	Key  string `json:"key"`
}

// SyncMenu applies the enabled buttons to the primary WeCom application menu.
func (h *Handler) SyncMenu(ctx context.Context) error {
	return h.SyncMenuForApp(ctx, "")
}

// SyncMenuForApp applies the enabled buttons to a specific WeCom application menu.
func (h *Handler) SyncMenuForApp(ctx context.Context, appID string) error {
	rootCfg, err := h.Config(ctx)
	if err != nil {
		return err
	}
	cfg, appName, _, ok := rootCfg.AppConfig(appID)
	if !ok {
		return fmt.Errorf("未找到指定的企业微信应用：%s", appID)
	}
	if strings.TrimSpace(appID) != "" && !strings.EqualFold(strings.TrimSpace(appID), "primary") {
		if extra, found := rootCfg.FindExtraApp(appID); found && extra.MenuSyncForbidden() {
			return fmt.Errorf("应用「%s」已禁用自定义菜单同步，以保护 CMS 或原有企业微信菜单不被覆盖", appName)
		}
	}
	if strings.TrimSpace(cfg.CorpID) == "" || strings.TrimSpace(cfg.AgentID) == "" || strings.TrimSpace(cfg.Secret) == "" {
		return fmt.Errorf("请先为应用「%s」配置 CorpID、AgentID 与 Secret", appName)
	}
	token, err := h.token(ctx, cfg)
	if err != nil {
		return err
	}
	endpoint := "https://qyapi.weixin.qq.com/cgi-bin/menu/"
	menuQuery := "?access_token=" + url.QueryEscape(token) + "&agentid=" + url.QueryEscape(cfg.AgentID)
	if !cfg.MenuEnabled {
		endpoint += "delete" + menuQuery
	} else {
		buttons := make([]menuButton, 0, 3)
		if cfg.MenuOrganize {
			buttons = append(buttons, menuButton{Type: "click", Name: "网盘整理", Key: "115_organize"})
		}
		if cfg.MenuFullSync {
			buttons = append(buttons, menuButton{Type: "click", Name: "全量同步", Key: "115_full_sync"})
		}
		if cfg.MenuIncrementalSync {
			buttons = append(buttons, menuButton{Type: "click", Name: "增量同步", Key: "115_incremental_sync"})
		}
		if len(buttons) == 0 {
			return fmt.Errorf("至少启用一个企业微信应用按钮")
		}
		endpoint += "create" + menuQuery
		body, _ := json.Marshal(map[string]any{"button": buttons})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		return h.menuResponse(req, cfg)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	return h.menuResponse(req, cfg)
}

func (h *Handler) menuResponse(req *http.Request, cfg Config) error {
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var result struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return fmt.Errorf("WeCom menu HTTP %d: %w", resp.StatusCode, err)
	}
	if result.ErrCode != 0 {
		if result.ErrCode == 40014 || result.ErrCode == 42001 {
			h.invalidateTokenKey(cfg.CorpID, cfg.Secret)
		}
		return fmt.Errorf("WeCom menu: %d %s", result.ErrCode, result.ErrMsg)
	}
	return nil
}

func (h *Handler) verify(w http.ResponseWriter, r *http.Request, cfg Config) {
	encrypted := r.URL.Query().Get("echostr")
	expectedSig := Signature(cfg.Token, r.URL.Query().Get("timestamp"), r.URL.Query().Get("nonce"), encrypted)
	if subtle.ConstantTimeCompare([]byte(expectedSig), []byte(r.URL.Query().Get("msg_signature"))) != 1 {
		h.callbackError(w, r, http.StatusForbidden, "signature mismatch", "企业微信回调地址验证签名失败，请核对企业微信签名 Token")
		return
	}
	plain, err := Decrypt(cfg.EncodingAESKey, cfg.CorpID, encrypted)
	if err != nil {
		h.callbackError(w, r, http.StatusBadRequest, "decrypt failed", "企业微信回调地址验证解密失败，请核对 EncodingAESKey 和企业 ID")
		return
	}
	h.audit(r.Context(), "企业微信回调地址验证成功")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(plain)
}

func (h *Handler) handleText(sender, content string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	rootCfg, err := h.Config(ctx)
	if err != nil {
		h.audit(ctx, "企业微信分享消息处理失败：配置读取失败")
		return
	}
	appID, _ := splitSender(sender)
	cfg, _, _, ok := rootCfg.AppConfig(appID)
	if !ok {
		h.audit(ctx, "企业微信分享消息处理失败：未找到对应应用配置")
		return
	}
	if h.handleCommand(ctx, sender, content) {
		return
	}
	if cfg.ShareEnabled != nil && !*cfg.ShareEnabled {
		h.audit(ctx, "企业微信分享消息已忽略：分享链接自动识别与转存已关闭")
		h.reply(ctx, sender, "分享链接自动识别与转存已关闭。")
		return
	}
	message, err := pan115.ParseShareMessage(content)
	if err != nil {
		h.audit(ctx, "企业微信分享消息解析失败："+err.Error())
		h.reply(ctx, sender, notice.Text("未识别分享链接", "请检查 115 分享链接和提取码，或发送 /帮助 查看指令。"))
		return
	}
	if h.Jobs == nil {
		h.audit(ctx, "企业微信分享任务创建失败：转存服务尚未就绪")
		h.reply(ctx, sender, "转存服务尚未就绪。")
		return
	}
	kind := ""
	var tmdbID int64
	if match := tmdbRE.FindStringSubmatch(content); len(match) == 3 {
		kind = strings.ToLower(match[1])
		tmdbID, _ = strconv.ParseInt(match[2], 10, 64)
	}
	minutes := 10
	if cfg.ShareCheckMinutes != nil {
		minutes = *cfg.ShareCheckMinutes
	}
	force := strings.HasPrefix(strings.TrimSpace(content), "检查更新") || strings.HasPrefix(strings.TrimSpace(content), "檢查更新")
	job, err := h.Jobs.SubmitShareMessage(ctx, sender, message.URL, message.Code, kind, tmdbID, organize.ShareSubmissionOptions{CheckUpdates: cfg.ShareRepeatPolicy != "skip", CheckInterval: time.Duration(minutes) * time.Minute, Force: force})
	if err != nil {
		h.audit(context.Background(), "企业微信分享任务创建失败："+err.Error())
		h.reply(context.Background(), sender, notice.Text("分享转存未提交", "请检查分享是否有效、提取码是否正确，以及分享中是否包含视频。"))
		return
	}
	h.reply(ctx, sender, h.Jobs.ShareReceipt(ctx, job))
}

func (h *Handler) reply(ctx context.Context, user, content string) {
	if err := h.Send(ctx, user, content); err != nil && h.Store != nil {
		h.Store.Log(context.Background(), "wecom", "warning", "企业微信消息回复失败："+err.Error())
	}
}

func (h *Handler) Send(ctx context.Context, user, content string) error {
	return h.sendToUser(ctx, user, content, nil)
}

func (h *Handler) SendNotice(ctx context.Context, user string, msg notice.Message) error {
	return h.sendToUser(ctx, user, msg.Text(), h.mediaArticle(ctx, msg, "🎬"))
}

func (h *Handler) sendToUser(ctx context.Context, user, content string, article *newsArticle) error {
	appID, realUser := splitSender(user)
	rootCfg, err := h.Config(ctx)
	if err != nil {
		return err
	}
	cfg, _, _, ok := rootCfg.AppConfig(appID)
	if !ok || !cfg.Enabled {
		return nil
	}
	if strings.TrimSpace(realUser) == "" {
		realUser = AlertRecipients(cfg)
	}
	return h.sendWithConfig(ctx, cfg, realUser, content, article)
}

func (h *Handler) PushMessage(ctx context.Context, appID, user, content string) error {
	if strings.TrimSpace(content) == "" {
		return fmt.Errorf("推送内容不能为空")
	}
	rootCfg, err := h.Config(ctx)
	if err != nil {
		return err
	}
	cfg, appName, _, ok := rootCfg.AppConfig(appID)
	if !ok {
		return fmt.Errorf("未找到指定的企业微信应用：%s", appID)
	}
	if !cfg.Enabled {
		return fmt.Errorf("企业微信应用「%s」未启用", appName)
	}
	if strings.TrimSpace(cfg.CorpID) == "" || strings.TrimSpace(cfg.AgentID) == "" || strings.TrimSpace(cfg.Secret) == "" {
		return fmt.Errorf("企业微信应用「%s」未配置完整的 CorpID、AgentID 与 Secret", appName)
	}
	target := strings.TrimSpace(user)
	if target == "" {
		target = AlertRecipients(cfg)
	}
	return h.sendWithConfig(ctx, cfg, target, content, nil)
}

func (h *Handler) sendWithConfig(ctx context.Context, cfg Config, user, content string, article *newsArticle) error {
	token, err := h.token(ctx, cfg)
	if err != nil {
		return err
	}
	message := map[string]any{"touser": user, "agentid": cfg.AgentID}
	if article != nil {
		message["msgtype"] = "news"
		message["news"] = map[string]any{"articles": []*newsArticle{article}}
	} else {
		message["msgtype"] = "text"
		message["text"] = map[string]string{"content": content}
		message["safe"] = 0
	}
	payload, _ := json.Marshal(message)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://qyapi.weixin.qq.com/cgi-bin/message/send?access_token="+url.QueryEscape(token), strings.NewReader(string(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var result struct {
		ErrCode        *int   `json:"errcode"`
		ErrMsg         string `json:"errmsg"`
		InvalidUser    string `json:"invaliduser"`
		UnlicensedUser string `json:"unlicenseduser"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return fmt.Errorf("WeCom send HTTP %d: %w", resp.StatusCode, err)
	}
	if result.ErrCode == nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("企业微信未确认接收消息（HTTP %d）", resp.StatusCode)
	}
	if *result.ErrCode != 0 {
		if *result.ErrCode == 40014 || *result.ErrCode == 42001 {
			h.invalidateTokenKey(cfg.CorpID, cfg.Secret)
		}
		// Retry only an explicitly rejected card. An ambiguous response or
		// partial delivery could otherwise duplicate a successful receipt.
		if article != nil && result.InvalidUser == "" && result.UnlicensedUser == "" {
			return h.sendWithConfig(ctx, cfg, user, content, nil)
		}
		return fmt.Errorf("WeCom send: %d %s", *result.ErrCode, result.ErrMsg)
	}
	if result.InvalidUser != "" || result.UnlicensedUser != "" {
		return fmt.Errorf("部分接收人无效或未获许可，请检查成员和应用可见范围")
	}
	return nil
}

func (h *Handler) token(ctx context.Context, cfg Config) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := cfg.CorpID + "\x00" + cfg.Secret
	if h.tokens != nil {
		if cached, ok := h.tokens[key]; ok && cached.value != "" && time.Now().Before(cached.until) {
			return cached.value, nil
		}
	}
	endpoint := "https://qyapi.weixin.qq.com/cgi-bin/gettoken?corpid=" + url.QueryEscape(cfg.CorpID) + "&corpsecret=" + url.QueryEscape(cfg.Secret)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var result struct {
		AccessToken string `json:"access_token"`
		Expires     int    `json:"expires_in"`
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return "", fmt.Errorf("WeCom token HTTP %d: %w", resp.StatusCode, err)
	}
	if result.ErrCode != 0 || result.AccessToken == "" {
		return "", fmt.Errorf("WeCom token: %d %s", result.ErrCode, result.ErrMsg)
	}
	if h.tokens == nil {
		h.tokens = map[string]cachedToken{}
	}
	ttl := result.Expires - 120
	if ttl < 60 {
		ttl = 60
	}
	h.tokens[key] = cachedToken{
		value: result.AccessToken,
		until: time.Now().Add(time.Duration(ttl) * time.Second),
	}
	return result.AccessToken, nil
}

func allowed(list []string, user string) bool {
	if len(list) == 0 {
		return true
	}
	for _, item := range list {
		if item == user {
			return true
		}
	}
	return false
}
