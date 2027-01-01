package qbit

import (
	"context"
	"fmt"
	"strings"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/store"
)

type taskNotice struct {
	task                         store.QBTask
	category, key, title, detail string
}

func downloadError(state string) bool {
	return strings.EqualFold(state, "error") || strings.EqualFold(state, "missingFiles")
}

// Compare the previous durable snapshot with the newly persisted one. A
// retry, a process restart, or the next poll must not replay a completed step.
func taskNotices(prev, next store.QBTask) []taskNotice {
	var out []taskNotice
	add := func(category, key, title, detail string) {
		out = append(out, taskNotice{next, category, "qb:" + key + ":" + next.Hash, title, detail})
	}
	if prev.CompletedAt == nil && next.CompletedAt != nil {
		detail := ""
		if len(next.UploadTaskIDs) > 0 && next.UploadedAt == nil {
			detail = "已加入 115 上传队列。"
		}
		if next.Status != "failed" && next.Error == "" {
			add("qb_download_done", "download", "qB 下载完成", detail)
		}
	}
	if prev.UploadedAt == nil && next.UploadedAt != nil {
		add("qb_upload_done", "upload", "已上传至 115", "")
	}
	if next.Status == "downloading" && downloadError(next.QBState) && !downloadError(prev.QBState) {
		detail := "请在 qB 下载器中检查任务和存储空间。"
		if strings.EqualFold(next.QBState, "missingFiles") {
			detail = "下载文件缺失，请在 qB 下载器中检查保存目录。"
		}
		add("download_fail", "download-failed", "qB 下载失败", detail)
	}
	if next.Error != "" && prev.Error == "" && (next.Status == "uploading" || next.Status == "failed") {
		title := "回传 115 失败"
		reason := "请检查 115 登录状态和网络，"
		switch {
		case strings.Contains(next.Error, "上传已完成但本地映射失败"):
			title = "上传后登记失败"
			reason = "文件已上传，请检查待整理目录，"
			if strings.Contains(next.Error, "no space left on device") {
				reason = "文件已上传，本地空间不足。清理空间后，"
			}
		case strings.Contains(next.Error, "未找到可上传的视频"):
			reason = "未找到可上传的视频。请检查挂载目录，"
		case strings.Contains(next.Error, "接收目录"):
			reason = "请先配置 115 接收目录，"
		case strings.Contains(next.Error, "目录") || strings.Contains(next.Error, "挂载") || strings.Contains(next.Error, "no such file") || strings.Contains(next.Error, "permission denied"):
			reason = "请检查挂载路径和权限，"
		}
		add("download_fail", "upload-failed", title, reason+"到「qB 下载」点击「重试上传」。")
	}
	return out
}

func (s *Service) sendNotices(ctx context.Context, events []taskNotice) {
	for _, e := range events {
		task := e.task
		msg := notice.Message{Title: e.title, Body: organize.ReleaseLabel(task.Title)}
		if task.SubscriptionID != "" && task.SubscriptionID != "manual" {
			if sub, err := s.Store.GetRSSSubscription(ctx, task.SubscriptionID); err == nil {
				if item, err := s.Store.GetRSSItemByHash(ctx, sub.ID, task.Hash); err == nil {
					msg.Body = organize.RSSItemLabel(sub, *item)
					if e.category != "download_fail" {
						msg.Artwork = organize.RSSArtwork(sub, *item)
					}
				}
			}
		}
		if e.category != "download_fail" {
			if task.SizeBytes >= 1<<30 {
				msg.Body += fmt.Sprintf(" · %.2f GiB", float64(task.SizeBytes)/(1<<30))
			} else if task.SizeBytes >= 1<<20 {
				msg.Body += fmt.Sprintf(" · %.1f MiB", float64(task.SizeBytes)/(1<<20))
			}
		}
		if e.detail != "" {
			msg.Body += "\n" + e.detail
		}
		s.Alert(ctx, e.category, e.key, msg)
	}
}

// IsManagedUpload waits for the current sync to publish its task IDs. A small
// upload can fail while the parent torrent is still being queued.
func (s *Service) IsManagedUpload(ctx context.Context, id string) bool {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	ok, err := s.Store.IsQBUpload(ctx, id)
	return err == nil && ok
}
