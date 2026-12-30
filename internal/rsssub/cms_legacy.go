package rsssub

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/local/115-direct/internal/store"
)

type CMSRepairPreview struct {
	Title     string `json:"title"`
	FileCount int    `json:"file_count"`
	Message   string `json:"message"`
	Confirm   string `json:"confirm,omitempty"`
	Queued    bool   `json:"queued"`
}

func (s *Service) LegacyCMSBatches(ctx context.Context) ([]store.LegacyCMSBatch, error) {
	items, err := s.Store.LegacyCMSBatches(ctx)
	for i := range items {
		items[i].Title = nonEmpty(publicRSSText(items[i].Title), "旧版 qB 任务")
	}
	return items, err
}

// RepairLegacyCMS previews a single explicitly selected old qB task. The
// second request recomputes the selection. Never enqueue new files or switch
// recipients between the preview and the operator's confirmation.
func (s *Service) RepairLegacyCMS(ctx context.Context, hash, confirm string) (CMSRepairPreview, error) {
	var out CMSRepairPreview
	cfg := s.ExternalConfig(ctx)
	if !cmsConfigured(cfg) || !cfg.CMSAutoSyncEnabled {
		return out, errors.New("请先检查手动任务自动同步设置和目标连接配置")
	}
	d, err := s.Store.LegacyCMSFiles(ctx, hash)
	if err != nil {
		return out, store.ErrLegacyCMSBatch
	}
	d.Title = nonEmpty(publicRSSText(d.Title), fmt.Sprintf("%s:%d", d.Kind, d.TMDBID))
	d.Target, d.SubscriptionID = cmsTarget(cfg), "manual"
	id := cmsID("legacy-qb", hash, d.Target, d.Kind, fmt.Sprint(d.TMDBID))
	out.Title = d.Title
	if t, err := s.Store.CMSSyncTask(ctx, id); err == nil {
		out.Message = "该任务已登记，请在同步记录中查看进度或重试"
		out.Title = t.Title
		return out, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	jf := s.cmsJellyfinClient(cfg.CMSJellyfinURL, cfg.CMSJellyfinAPIKey)
	p := jf.PresenceByTMDB(ctx, d.Kind, d.TMDBID)
	if !p.Configured || !p.Reachable {
		return out, errors.New("目标 Jellyfin 暂时不可达，未发送")
	}
	files, reason, err := s.missingCMSFiles(ctx, &d, p)
	if err != nil {
		return out, err
	}
	if len(files) == 0 {
		out.Message = reason
		return out, nil
	}
	var eps []store.CMSEpisode
	for _, f := range files {
		eps = append(eps, f.episodes...)
	}
	d.RemoteIDs = cmsIDs(files)
	out.Title = cmsWorkTitle(&d, eps)
	out.FileCount = len(files)
	out.Message = fmt.Sprintf("核对后可补发 %d 个文件，尚未创建分享", len(files))
	out.Confirm = cmsID(id, out.Title, strings.Join(d.RemoteIDs, ","))
	if confirm == "" {
		return out, nil
	}
	if confirm != out.Confirm {
		return out, errors.New("缺集、文件或目标已变更，请重新核对")
	}
	task := &store.CMSSyncTask{ID: id, Title: out.Title, Source: "qb_repair", Status: "queued", Message: "已确认补发，等待再次核对目标 Jellyfin", FileCount: len(files), Data: d}
	if err := s.Store.RegisterCMSSync(ctx, task, "", nil); err != nil {
		return out, err
	}
	out.Queued, out.Confirm, out.Message = true, "", "补发已排队，请在同步记录中查看"
	s.wakeCMSSync()
	return out, nil
}
