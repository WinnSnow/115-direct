package rsssub

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/local/115-direct/internal/store"
)

var cmsBackoff = [...]time.Duration{
	5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second,
	80 * time.Second, 160 * time.Second, 5 * time.Minute, 10 * time.Minute,
}

func (s *Service) wakeCMSSync() {
	select {
	case s.cmsSyncWake <- struct{}{}:
	default:
	}
}

// RunCMSSync is a single cancellable worker, not a goroutine per file.
// Only due outbox rows are processed. Restarts never scan the media library.
func (s *Service) RunCMSSync(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		ids, err := s.Store.DueCMSSync(ctx, time.Now())
		if err != nil && ctx.Err() == nil {
			slog.Warn("读取 CMS 同步队列失败")
		}
		for _, id := range ids {
			if ctx.Err() != nil {
				return
			}
			work, cancel := context.WithTimeout(ctx, 90*time.Second)
			_, err := s.runCMSJob(work, id, time.Now().UTC())
			cancel()
			if err != nil && ctx.Err() == nil {
				slog.Warn("处理 CMS 同步队列失败，将从上次检查点恢复", "task", id)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-s.cmsSyncWake:
		case <-tick.C:
		}
	}
}

func cmsState(t *store.CMSSyncTask, status, message string, next time.Time) {
	t.Status, t.Message, t.NextAt = status, message, nil
	if !next.IsZero() {
		at := next.UTC()
		t.NextAt = &at
	}
}

func cmsRetry(t *store.CMSSyncTask, now time.Time, status, message string) {
	if t.Attempts >= len(cmsBackoff) {
		cmsState(t, "failed", message+"，自动重试已用尽", time.Time{})
		return
	}
	cmsState(t, status, message, now.Add(cmsBackoff[t.Attempts]))
	t.Attempts++
}

func (s *Service) cmsCurrent(ctx context.Context, t *store.CMSSyncTask) (ExternalSourcesConfig, error) {
	var cfg ExternalSourcesConfig
	if err := s.Store.GetSetting(ctx, "rss_external_sources", &cfg); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return cfg, err
	}
	reason, err := s.cmsPolicy(ctx, cfg, t.Data.SubscriptionID)
	if err != nil {
		return cfg, err
	}
	if reason != "" || cmsTarget(cfg) != t.Data.Target {
		cmsState(t, "stopped", "同步已关闭、投递策略或目标已变更，已停止处理", time.Time{})
	}
	return cfg, nil
}

// No network operation holds a SQLite transaction. The revision check also
// prevents a stale worker from overwriting a manual retry.
func (s *Service) runCMSJob(ctx context.Context, id string, now time.Time) (*store.CMSSyncTask, error) {
	s.cmsSyncMu.Lock()
	defer s.cmsSyncMu.Unlock()
	t, err := s.Store.CMSSyncTask(ctx, id)
	if err != nil {
		return nil, err
	}
	if t.NextAt == nil || now.Before(*t.NextAt) {
		return t, nil
	}
	before, message := t.Status, t.Message
	cfg, err := s.cmsCurrent(ctx, t)
	if err != nil {
		return nil, err
	}
	if t.Status == "collecting" {
		ids, waiting, err := s.Store.CMSSyncBatch(ctx, t.Data.QBHash, t.ID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			cmsState(t, "stopped", "qB 任务已移除", time.Time{})
		case err != nil:
			return nil, err
		case waiting != "" && now.Sub(t.CreatedAt) >= 24*time.Hour:
			cmsState(t, "failed", waiting+"，请处理后重试", time.Time{})
		case waiting != "":
			cmsState(t, "collecting", waiting, now.Add(15*time.Second))
		case len(ids) == 0:
			cmsState(t, "skipped", "本批次没有新增文件", time.Time{})
		default:
			t.Data.RemoteIDs, t.FileCount = ids, len(ids)
			cmsState(t, "queued", "整批已就绪，核对目标 Jellyfin", now)
		}
	}
	switch t.Status {
	case "sending", "submitted", "transferred", "verifying":
		s.verifyCMSDelivery(ctx, cfg, t, now)
	case "queued", "retrying", "snapshot":
		if err := s.prepareCMSDelivery(ctx, cfg, t, now); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.Store.SaveCMSSyncTask(ctx, t); err != nil {
		return nil, err
	}
	if before != t.Status || message != t.Message {
		level := "info"
		if t.Status == "failed" || t.Status == "unconfirmed" || t.Status == "retrying" {
			level = "warning"
		}
		s.Store.Log(ctx, "cms_sync", level, t.Message+"："+t.Title)
	}
	return t, nil
}

// A failed transfer can be retried. An unconfirmed send is verification-only
// unless the admin explicitly requested a fresh missing-only delivery.
func (s *Service) RetryCMSSync(ctx context.Context, id string, resend bool) error {
	t, err := s.Store.CMSSyncTask(ctx, id)
	if err != nil {
		return err
	}
	if t.Status != "failed" && t.Status != "unconfirmed" {
		return errors.New("仅失败或结果待确认的任务可以重试")
	}
	cfg, err := s.cmsCurrent(ctx, t)
	if err != nil {
		return err
	}
	if t.Status == "stopped" || !cmsConfigured(cfg) {
		return errors.New("请检查 CMS 投递策略、原目标地址和连接配置")
	}
	now := time.Now().UTC()
	t.Attempts, t.Data.Failures = 0, 0
	if t.Status == "unconfirmed" && !resend {
		// Keep verification read-only across subsequent polls and restarts,
		// even when the original HTTP response was positive.
		t.Data.Uncertain = true
		cmsState(t, "verifying", "重新核验 CMS 与 Jellyfin，未重复发送", now)
	} else if t.Data.QBHash != "" && len(t.Data.RemoteIDs) == 0 {
		cmsState(t, "collecting", "重新检查 qB 整批完成情况", now)
	} else {
		if t.Status == "unconfirmed" {
			// A partially indexed pack must not be forwarded wholesale.
			t.Data.OriginalURL, t.Data.ShareURL = "", ""
		}
		t.Data.Transferred, t.Data.Uncertain = false, false
		cmsState(t, "queued", "已安排重新核对缺失内容", now)
	}
	if err := s.Store.SaveCMSSyncTask(ctx, t); err != nil {
		return err
	}
	s.wakeCMSSync()
	return nil
}

func cmsRejected(t *store.CMSSyncTask, now time.Time, message string) {
	t.Data.Failures++
	if t.Data.Failures >= 3 {
		cmsState(t, "failed", message+"，请检查 CMS 后手动重试", time.Time{})
		return
	}
	// A definite rejection is not an ambiguous HTTP timeout. Limit redelivery
	// independently from snapshot polling and verify the library each time.
	t.Attempts = t.Data.Failures
	cmsState(t, "retrying", message+"，将重新核对缺失内容", now.Add(time.Duration(t.Data.Failures)*time.Minute))
}

func (s *Service) verifyCMSDelivery(ctx context.Context, cfg ExternalSourcesConfig, t *store.CMSSyncTask, now time.Time) {
	d := &t.Data
	if t.Status == "sending" {
		d.Uncertain = true
	}
	failed := false
	if !d.Transferred && cfg.EffectiveCMSMode() == "wecom_forward" {
		summary := CMSPushSummary{Submitted: 1, Results: []CMSPushItemResult{{URL: d.ShareURL, OK: true, Status: "submitted"}}}
		readCMSReceipts(ctx, s.HTTP, resolveCMSListURL(cfg.CMSForwardURL), &summary, []int{0})
		switch summary.Results[0].Status {
		case "success", "skipped":
			d.Transferred, d.Uncertain = true, false
		case "failed":
			failed = true
		}
	}
	jf := s.cmsJellyfinClient(cfg.CMSJellyfinURL, cfg.CMSJellyfinAPIKey)
	presence := jf.PresenceByTMDB(ctx, d.Kind, d.TMDBID)
	var missing []store.CMSEpisode
	checked := presence.Configured && presence.Reachable
	if checked {
		for _, ep := range d.Episodes {
			if !presence.HasEpisode(ep.Season, ep.Episode) {
				missing = append(missing, ep)
			}
		}
		if (d.Kind == "movie" && presence.HasMovie) || (d.Kind == "tv" && len(d.Episodes) > 0 && len(missing) == 0) {
			cmsState(t, "indexed", "已核实目标 Jellyfin 入库", time.Time{})
			return
		}
	}
	if failed {
		if d.Uncertain {
			// A receipt may refer to a previous send of this same URL. Do not
			// silently turn a read-only verification into a fresh delivery.
			cmsState(t, "unconfirmed", "发现转存失败回执，未重复发送，请核对后再补发", time.Time{})
			return
		}
		cmsRejected(t, now, "CMS 回执显示转存失败")
		return
	}
	status, msg := "submitted", "已发送，等待目标 Jellyfin 入库"
	if cfg.EffectiveCMSMode() == "wecom_forward" {
		msg = "已发送，等待 CMS 转存回执"
	}
	if d.Transferred {
		status, msg = "transferred", "CMS 已转存，等待 Jellyfin 入库"
	} else if d.Uncertain {
		status, msg = "verifying", "发送结果待确认，仅核验，不重复推送"
	}
	if !checked {
		msg += "；目标 Jellyfin 暂时不可达"
	} else if len(missing) > 0 && len(missing) < len(d.Episodes) {
		msg += fmt.Sprintf("；仍缺 %d 集", len(missing))
	}
	if t.Attempts >= 11 {
		cmsState(t, "unconfirmed", msg+"；核验超时", time.Time{})
		return
	}
	t.Attempts++
	cmsState(t, status, msg, now.Add(cmsBackoff[min(t.Attempts, len(cmsBackoff)-1)]))
}
