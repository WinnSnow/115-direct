package wecom

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

var (
	confirmReplyRE = regexp.MustCompile(`^(?:确认|确认匹配|选|选择)?\s*([1-9])$`)
	confirmJobRE   = regexp.MustCompile(`^(?:确认|确认匹配)\s+([A-Za-z0-9_-]{6,32})\s+([1-9])$`)
)

func boolDefaultTrue(v *bool) bool {
	return v == nil || *v
}

func AlertEnabled(cfg Config, category string) bool {
	if !cfg.Enabled {
		return false
	}
	switch category {
	case "pan_auth":
		return boolDefaultTrue(cfg.AlertPanAuth)
	case "playback_fail":
		return boolDefaultTrue(cfg.AlertPlaybackFail)
	case "organize_fail":
		return boolDefaultTrue(cfg.AlertOrganizeFail)
	case "ingest_done":
		return boolDefaultTrue(cfg.NotifyIngestDone)
	default:
		return true
	}
}

func AlertRecipients(cfg Config) string {
	list := cfg.AlertUsers
	if len(list) == 0 {
		list = cfg.AllowUsers
	}
	cleaned := make([]string, 0, len(list))
	for _, item := range list {
		item = strings.TrimSpace(item)
		if item != "" {
			cleaned = append(cleaned, item)
		}
	}
	if len(cleaned) == 0 {
		return "@all"
	}
	return strings.Join(cleaned, "|")
}

func (h *Handler) NotifyAlert(ctx context.Context, category, dedupKey, title, body string) {
	if h == nil || h.Config == nil {
		return
	}
	rootCfg, err := h.Config(ctx)
	if err != nil {
		return
	}
	type targetApp struct {
		name string
		cfg  Config
	}
	targets := make([]targetApp, 0, 1+len(rootCfg.ExtraApps))
	if AlertEnabled(rootCfg, category) {
		targets = append(targets, targetApp{name: "主应用", cfg: rootCfg})
	}
	for _, app := range rootCfg.ExtraApps {
		if strings.TrimSpace(app.AgentID) == "" || strings.TrimSpace(app.Secret) == "" {
			continue
		}
		appCfg := app.AsConfig(rootCfg.CallbackBaseURL)
		if AlertEnabled(appCfg, category) {
			targets = append(targets, targetApp{name: app.Name, cfg: appCfg})
		}
	}
	if len(targets) == 0 {
		return
	}
	cooldown := 5 * time.Minute
	if category == "pan_auth" || category == "playback_fail" {
		cooldown = 30 * time.Minute
	} else if category == "ingest_done" {
		cooldown = 0
	}
	if dedupKey != "" && cooldown > 0 {
		now := time.Now()
		h.mu.Lock()
		if h.alertCooldowns == nil {
			h.alertCooldowns = map[string]time.Time{}
		}
		if last, ok := h.alertCooldowns[dedupKey]; ok && now.Sub(last) < cooldown {
			h.mu.Unlock()
			return
		}
		if len(h.alertCooldowns) > 256 {
			for k, t := range h.alertCooldowns {
				if now.Sub(t) > time.Hour {
					delete(h.alertCooldowns, k)
				}
			}
		}
		h.alertCooldowns[dedupKey] = now
		h.mu.Unlock()
	}
	content := strings.TrimSpace(fmt.Sprintf("【115 Direct · %s】\n%s", strings.TrimSpace(title), strings.TrimSpace(body)))
	for _, t := range targets {
		if err := h.sendWithConfig(ctx, t.cfg, AlertRecipients(t.cfg), content); err != nil && h.Store != nil {
			h.Store.Log(context.Background(), "wecom", "warning", fmt.Sprintf("企业微信(%s)主动告警推送失败：%s", t.name, err.Error()))
		}
	}
}

func (h *Handler) SendTestAlert(ctx context.Context) error {
	return h.SendTestAlertForApp(ctx, "")
}

func (h *Handler) SendTestAlertForApp(ctx context.Context, appID string) error {
	rootCfg, err := h.Config(ctx)
	if err != nil {
		return err
	}
	cfg, appName, _, ok := rootCfg.AppConfig(appID)
	if !ok {
		return fmt.Errorf("未找到指定的企业微信应用：%s", appID)
	}
	if !cfg.Enabled {
		return fmt.Errorf("请先启用并保存企业微信应用「%s」配置", appName)
	}
	if strings.TrimSpace(cfg.CorpID) == "" || strings.TrimSpace(cfg.AgentID) == "" || strings.TrimSpace(cfg.Secret) == "" {
		return fmt.Errorf("请先为应用「%s」保存完整的 CorpID、AgentID 与 Secret", appName)
	}
	recipients := AlertRecipients(cfg)
	msg := fmt.Sprintf("【115 Direct · %s 通道测试】\n推送时间：%s\n接收对象：%s\n通道已连通，后续消息与链接推送将通过此企业微信应用送达。",
		appName, time.Now().Format("2006-01-02 15:04:05"), recipients)
	return h.sendWithConfig(ctx, cfg, recipients, msg)
}

func (h *Handler) handleCommand(ctx context.Context, sender, raw string) bool {
	text := strings.TrimSpace(raw)
	if text == "" {
		return false
	}
	lower := strings.ToLower(text)
	switch lower {
	case "/帮助", "帮助", "/help", "help":
		h.reply(ctx, sender, strings.Join([]string{
			"【115 Direct 企微指令】",
			"• 发送 115 分享链接：自动转存并刮削整理",
			"• 发送 magnet: / ed2k:// 链接：直接提交 115 离线下载到接收目录",
			"• 检查更新 <分享链接>：立即核对新集并增量转存",
			"• 回复 1~9 或「确认 1」：确认最新待匹配影片的 TMDB 候选",
			"• /状态：查看 115 凭证、媒体库、追更与 302 运行概览",
			"• /追更：查看当前启用中的分享追更订阅列表",
		}, "\n"))
		return true
	case "/状态", "状态", "/status":
		if h.StatusSnapshot != nil {
			h.reply(ctx, sender, h.StatusSnapshot(ctx))
			return true
		}
		h.reply(ctx, sender, h.defaultStatusSnapshot(ctx))
		return true
	case "/追更", "追更", "/subs":
		h.reply(ctx, sender, h.subscriptionsSnapshot(ctx))
		return true
	}

	// Magnet / ED2K offline download directly from WeCom!
	if offlineLinks := pan115.ExtractOfflineLinks(text, false); len(offlineLinks) > 0 {
		h.handleOfflineLinks(ctx, sender, offlineLinks)
		return true
	}

	// Interactive TMDB candidate confirmation: "1" / "确认 1" / "确认 <jobID> 1"
	var jobID string
	var pick int
	if m := confirmJobRE.FindStringSubmatch(text); len(m) == 3 {
		jobID = m[1]
		pick, _ = strconv.Atoi(m[2])
	} else if m := confirmReplyRE.FindStringSubmatch(text); len(m) == 2 {
		pick, _ = strconv.Atoi(m[1])
	} else {
		return false
	}
	h.handleConfirmCandidate(ctx, sender, jobID, pick)
	return true
}

func (h *Handler) handleOfflineLinks(ctx context.Context, sender string, links []string) {
	provider, ok := h.Pan.(pan115.OfflineProvider)
	if !ok || provider == nil {
		h.reply(ctx, sender, "当前 115 接口尚未就绪，暂不支持离线下载。")
		return
	}
	targetCID := ""
	if h.Jobs != nil {
		targetCID = h.Jobs.Directories(ctx).InboxCID
	}
	if _, err := provider.AddOfflineTasks(ctx, links, targetCID); err != nil {
		h.audit(ctx, "企业微信离线下载提交失败："+err.Error())
		h.reply(ctx, sender, "115 离线下载提交失败："+err.Error())
		return
	}
	h.audit(ctx, fmt.Sprintf("企业微信已提交 %d 条 115 离线下载任务 -> CID=%s", len(links), targetCID))
	h.reply(ctx, sender, fmt.Sprintf("已提交 %d 条离线下载任务至 115 接收目录。秒离或下载完成后可点击「网盘整理」或等待定时整理自动入库。", len(links)))
}

func (h *Handler) handleConfirmCandidate(ctx context.Context, sender, jobID string, pick int) {
	if h.Store == nil || h.Jobs == nil {
		h.reply(ctx, sender, "整理服务尚未就绪，暂无法确认匹配。")
		return
	}
	var target *store.TransferJob
	if jobID != "" {
		j, err := h.Store.GetJob(ctx, jobID)
		if err != nil {
			h.reply(ctx, sender, "未找到对应任务："+jobID)
			return
		}
		target = j
	} else {
		jobs, err := h.Store.ListWaitingMatchJobs(ctx, sender, 5)
		if err != nil || len(jobs) == 0 {
			h.reply(ctx, sender, "当前没有待人工确认匹配的整理任务。")
			return
		}
		target = &jobs[0]
	}
	if target.Status != "waiting_match" {
		h.reply(ctx, sender, fmt.Sprintf("任务 %s 当前状态为 %s，无需确认匹配。", target.ID, target.Status))
		return
	}
	var candidates []tmdb.Candidate
	if err := json.Unmarshal(target.Candidates, &candidates); err != nil || len(candidates) == 0 {
		h.reply(ctx, sender, fmt.Sprintf("任务 %s 缺少可用候选列表，请前往网页端手动检索 TMDB 编号。", target.ID))
		return
	}
	if pick < 1 || pick > len(candidates) {
		h.reply(ctx, sender, fmt.Sprintf("编号超出范围：当前共有 %d 个候选，请回复 1~%d。", len(candidates), len(candidates)))
		return
	}
	chosen := candidates[pick-1]
	if _, err := h.Jobs.ConfirmMatch(ctx, target.ID, chosen.Kind, chosen.ID); err != nil {
		h.reply(ctx, sender, "确认匹配失败："+err.Error())
		return
	}
	kindLabel := "电影"
	if chosen.Kind == "tv" {
		kindLabel = "剧集"
	}
	yearSuffix := ""
	if chosen.Year > 0 {
		yearSuffix = fmt.Sprintf(" (%d)", chosen.Year)
	}
	h.audit(ctx, fmt.Sprintf("企业微信交互确认匹配：任务=%s -> %s/%d (%s)", target.ID, chosen.Kind, chosen.ID, chosen.Title))
	h.reply(ctx, sender, fmt.Sprintf("已确认匹配：[%s] %s%s（TMDB %d），任务已自动重新入队整理。", kindLabel, chosen.Title, yearSuffix, chosen.ID))
}

func (h *Handler) defaultStatusSnapshot(ctx context.Context) string {
	lines := []string{"【115 Direct 系统状态】"}
	if h.Store == nil {
		return strings.Join(append(lines, "存储服务未就绪"), "\n")
	}
	if media, err := h.Store.ListMedia(ctx); err == nil {
		lines = append(lines, fmt.Sprintf("• 媒体台账：%d 条", len(media)))
	}
	if jobs, err := h.Store.ListJobs(ctx, 100); err == nil {
		waiting, failed := 0, 0
		for _, j := range jobs {
			if j.Status == "waiting_match" {
				waiting++
			} else if j.Status == "failed" {
				failed++
			}
		}
		lines = append(lines, fmt.Sprintf("• 整理任务：待匹配 %d / 失败 %d", waiting, failed))
	}
	if subs, err := h.Store.ListSubscriptions(ctx); err == nil {
		enabled := 0
		for _, s := range subs {
			if s.Enabled {
				enabled++
			}
		}
		lines = append(lines, fmt.Sprintf("• 分享追更：启用 %d / 共 %d 个", enabled, len(subs)))
	}
	return strings.Join(lines, "\n")
}

func (h *Handler) subscriptionsSnapshot(ctx context.Context) string {
	if h.Store == nil {
		return "存储服务未就绪。"
	}
	subs, err := h.Store.ListSubscriptions(ctx)
	if err != nil {
		return "读取追更订阅失败：" + err.Error()
	}
	if len(subs) == 0 {
		return "当前暂无 115 分享追更订阅，可在网页端「转存与同步 → 追更订阅」中添加。"
	}
	lines := []string{fmt.Sprintf("【115 分享追更订阅（共 %d 项）】", len(subs))}
	for i, s := range subs {
		if i >= 12 {
			lines = append(lines, fmt.Sprintf("…其余 %d 项请在网页端查看", len(subs)-12))
			break
		}
		state := "启用"
		if !s.Enabled {
			state = "暂停"
		}
		checked := "尚未检查"
		if s.LastCheckedAt != nil {
			checked = s.LastCheckedAt.Local().Format("01-02 15:04")
		}
		title := strings.TrimSpace(s.Name)
		if title == "" {
			title = s.ShareURL
		}
		lines = append(lines, fmt.Sprintf("%d. [%s] %s · 每 %d 分 · 上次 %s（%s）", i+1, state, title, s.IntervalMinutes, checked, s.LastStatus))
	}
	return strings.Join(lines, "\n")
}
