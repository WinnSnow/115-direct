package wecom

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/organize"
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
	case "download_fail":
		if cfg.AlertDownloadFail == nil {
			// Respect installations that previously opted out of task failures.
			return boolDefaultTrue(cfg.AlertOrganizeFail)
		}
		return *cfg.AlertDownloadFail
	case "qb_download_done":
		return cfg.NotifyQBDownloadDone
	case "qb_upload_done":
		return cfg.NotifyQBUploadDone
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
	h.Alert(ctx, category, dedupKey, notice.Message{Title: title, Body: body})
}

func (h *Handler) Alert(ctx context.Context, category, dedupKey string, msg notice.Message) {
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
	// Keep the outcome of completion reminders discoverable without storing
	// recipients, credentials or the original message body.
	recordCompletion := h.Store != nil && (category == "qb_upload_done" || category == "qb_download_done" || (category == "ingest_done" && strings.HasPrefix(dedupKey, "done:")))
	summary := ""
	if recordCompletion {
		label, _, _ := strings.Cut(msg.Body, "\n")
		summary = strings.TrimSpace(notice.Line(msg.Title) + " " + notice.Line(label))
	}
	if len(targets) == 0 {
		if recordCompletion {
			h.Store.Audit(ctx, "wecom", "没有启用此提醒的可用应用，已跳过推送："+summary)
		}
		return
	}
	cooldown := 5 * time.Minute
	if category == "pan_auth" || category == "playback_fail" {
		cooldown = 30 * time.Minute
	} else if category == "ingest_done" || category == "qb_download_done" || category == "qb_upload_done" {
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
	icon := "🎬"
	switch category {
	case "qb_download_done":
		icon = "⬇️"
	case "qb_upload_done":
		icon = "⬆️"
	case "ingest_done":
		if strings.HasPrefix(dedupKey, "rss:") || strings.HasPrefix(dedupKey, "sub:") {
			icon = "🔎"
		}
	case "pan_auth", "playback_fail", "organize_fail", "download_fail":
		msg.Title = "⚠️ " + msg.Title
	}
	content, article := msg.Text(), h.mediaArticle(ctx, msg, icon)
	for _, t := range targets {
		err := h.sendWithConfig(ctx, t.cfg, AlertRecipients(t.cfg), content, article)
		if h.Store == nil {
			continue
		}
		if err != nil {
			detail := err.Error()
			if recordCompletion {
				detail = summary + " · " + detail
			}
			h.Store.Log(context.Background(), "wecom", "warning", fmt.Sprintf("企业微信(%s)主动告警推送失败：%s", notice.Line(t.name), detail))
		} else if recordCompletion {
			h.Store.Audit(ctx, "wecom", fmt.Sprintf("企业微信(%s)接口已接受推送：%s", notice.Line(t.name), summary))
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
	audience := fmt.Sprintf("%d 位成员", len(strings.Split(recipients, "|")))
	if recipients == "@all" {
		audience = "全部成员"
	}
	msg := notice.Text("推送测试成功", fmt.Sprintf("%s · %s · %s", notice.Line(appName), audience, time.Now().Format("1 月 2 日 15:04")))
	return h.sendWithConfig(ctx, cfg, recipients, msg, nil)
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
			"【115 Direct · 企微指令】",
			"• 发送 115 分享链接：自动转存并刮削整理",
			"• 发送 magnet: / ed2k:// 链接：直接提交 115 离线下载到接收目录",
			"• 检查更新 <分享链接>：立即核对新集并增量转存",
			"• 按候选编号回复，多项待匹配时发送「确认 任务编号 选项」",
			"• /状态：查看 115 凭证、媒体库、追更与 302 运行概览",
			"• /追更：查看 115 分享追更及最近检查结果",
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
		h.reply(ctx, sender, notice.Text("离线下载未提交", "115 服务未就绪，请稍后重试。"))
		return
	}
	targetCID := ""
	if h.Jobs != nil {
		targetCID = h.Jobs.Directories(ctx).InboxCID
	}
	if _, err := provider.AddOfflineTasks(ctx, links, targetCID); err != nil {
		h.audit(ctx, "企业微信离线下载提交失败："+err.Error())
		h.reply(ctx, sender, notice.Text("115 离线下载提交失败", "请检查链接和 115 登录状态后重试。"))
		return
	}
	destination := "115 接收目录"
	if targetCID == "" {
		destination = "115 默认目录"
	}
	h.audit(ctx, fmt.Sprintf("企业微信已提交 %d 条 115 离线下载任务 -> CID=%s", len(links), targetCID))
	h.reply(ctx, sender, notice.Text("已提交 115 离线下载", fmt.Sprintf("共 %d 条 · %s\n下载完成后可点击「网盘整理」。", len(links), destination)))
}

func (h *Handler) handleConfirmCandidate(ctx context.Context, sender, jobID string, pick int) {
	reply := func(title, body string) { h.reply(ctx, sender, notice.Text(title, body)) }
	if h.Store == nil || h.Jobs == nil {
		reply("匹配服务未就绪", "请稍后重试。")
		return
	}
	var target *store.TransferJob
	if jobID != "" {
		j, err := h.Store.GetJob(ctx, jobID)
		if err != nil || (j.Sender != "" && j.Sender != sender) {
			reply("未找到匹配任务", "请检查消息中的任务编号。")
			return
		}
		target = j
	} else {
		jobs, err := h.Store.ListWaitingMatchJobs(ctx, sender, 5)
		if err != nil {
			reply("查询待匹配任务失败", "请稍后重试。")
			return
		}
		if len(jobs) == 0 {
			reply("暂无待匹配任务", "无需确认。")
			return
		}
		if len(jobs) > 1 {
			lines := []string{"有多项待匹配，请复制对应指令，末位为候选编号。"}
			for _, j := range jobs {
				var candidates []tmdb.Candidate
				if json.Unmarshal(j.Candidates, &candidates) != nil || len(candidates) == 0 {
					continue
				}
				lines = append(lines, organize.ReleaseLabel(j.Title)+"\n"+fmt.Sprintf("确认 %s %d", j.ID, pick))
			}
			lines = append(lines, "全部任务可在「入库与追更 → 分享转存」查看。")
			reply("请选择匹配任务", strings.Join(lines, "\n"))
			return
		}
		target = &jobs[0]
	}
	if target.Status != "waiting_match" {
		reply("任务状态已更新", "无需再次确认匹配。")
		return
	}
	var candidates []tmdb.Candidate
	if err := json.Unmarshal(target.Candidates, &candidates); err != nil || len(candidates) == 0 {
		reply("请手动匹配", "打开「入库与追更 → 分享转存」，选择「人工选 TMDB」。")
		return
	}
	if pick < 1 || pick > len(candidates) {
		reply("候选编号超出范围", fmt.Sprintf("共有 %d 项，请按原消息中的编号回复。", len(candidates)))
		return
	}
	chosen := candidates[pick-1]
	if _, err := h.Jobs.ConfirmMatch(ctx, target.ID, chosen.Kind, chosen.ID); err != nil {
		h.audit(ctx, "企业微信确认匹配失败："+err.Error())
		reply("确认匹配失败", "请到「入库与追更 → 分享转存」查看任务并重试。")
		return
	}
	h.audit(ctx, fmt.Sprintf("企业微信交互确认匹配：任务=%s -> %s/%d (%s)", target.ID, chosen.Kind, chosen.ID, chosen.Title))
	reply("已确认匹配", notice.Candidate(chosen.Title, chosen.Kind, chosen.Year)+"\n已重新加入整理队列。")
}

func (h *Handler) defaultStatusSnapshot(ctx context.Context) string {
	return h.SystemStatus(ctx, "", -1)
}

// SystemStatus keeps the command and the server-provided health snapshot in sync.
func (h *Handler) SystemStatus(ctx context.Context, panState string, redirects int) string {
	if h.Store == nil {
		return notice.Text("系统状态", "存储服务未就绪。")
	}
	var lines []string
	if media, err := h.Store.ListMedia(ctx); err == nil {
		count := strconv.Itoa(len(media))
		for i := len(count) - 3; i > 0; i -= 3 {
			count = count[:i] + "," + count[i:]
		}
		info := "媒体 " + count + " 条"
		if panState != "" {
			info = panState + " · " + info
		}
		lines = append(lines, info)
	} else if panState != "" {
		lines = append(lines, panState)
	}
	if jobs, err := h.Store.ListJobs(ctx, 200); err == nil {
		waiting, failed := 0, 0
		for _, j := range jobs {
			switch j.Status {
			case "waiting_match":
				waiting++
			case "failed":
				failed++
			}
		}
		lines = append(lines, fmt.Sprintf("待匹配 %d 项 · 整理失败 %d 项", waiting, failed))
	}
	if subs, err := h.Store.ListSubscriptions(ctx); err == nil {
		enabled := 0
		for _, s := range subs {
			if s.Enabled {
				enabled++
			}
		}
		lines = append(lines, fmt.Sprintf("分享追更已启用 %d/%d 项", enabled, len(subs)))
	}
	if redirects >= 0 {
		lines = append(lines, fmt.Sprintf("近期直链跳转 %d 次", redirects))
	}
	return notice.Text("系统状态", strings.Join(lines, "\n"))
}

func (h *Handler) subscriptionsSnapshot(ctx context.Context) string {
	const title = "115 分享追更"
	if h.Store == nil {
		return notice.Text(title, "存储服务未就绪。")
	}
	subs, err := h.Store.ListSubscriptions(ctx)
	if err != nil {
		return notice.Text(title, "读取订阅失败，请稍后重试。")
	}
	if len(subs) == 0 {
		return notice.Text(title, "暂无分享订阅，可在「入库与追更 → 追更订阅」添加。")
	}
	statuses := map[string]string{"updated": "有更新", "up_to_date": "暂无更新", "error": "检查失败"}
	var body strings.Builder
	for i, s := range subs {
		state := "已启用"
		if !s.Enabled {
			state = "已暂停"
		}
		checked := "尚未检查"
		if s.LastCheckedAt != nil {
			checked = "上次检查 " + s.LastCheckedAt.Local().Format("1 月 2 日 15:04")
			if status := statuses[s.LastStatus]; status != "" {
				checked += " · " + status
			}
		}
		label, _, _ := strings.Cut(notice.Line(s.Name), " · ")
		if label == "" {
			label = "未命名订阅"
		}
		block := fmt.Sprintf("%s · %s\n%s\n每 %d 分钟检查一次", notice.WithResolution(notice.Name(label, 0), organize.ParseQuality(s.Name).Resolution), state, checked, s.IntervalMinutes)
		if i >= 12 || body.Len()+len(block) > 1880 {
			fmt.Fprintf(&body, "\n另有 %d 项，请在网页端查看。", len(subs)-i)
			break
		}
		if i > 0 {
			body.WriteString("\n\n")
		}
		body.WriteString(block)
	}
	return notice.Text(fmt.Sprintf("%s · %d 项", title, len(subs)), body.String())
}
