package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/qbit"
	"github.com/local/115-direct/internal/rsssub"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/uploader"
)

func (s *Server) getQBConfig(w http.ResponseWriter, r *http.Request) {
	if s.QB == nil {
		writeJSON(w, 200, qbit.DefaultConfig().Masked())
		return
	}
	writeJSON(w, 200, s.QB.GetConfig(r.Context()).Masked())
}

func (s *Server) saveQBConfig(w http.ResponseWriter, r *http.Request) {
	if s.QB == nil {
		writeError(w, 503, "qb_unavailable", "qBittorrent 服务未就绪")
		return
	}
	var cfg qbit.Config
	if !decodeJSON(w, r, &cfg) {
		return
	}
	saved, err := s.QB.SaveConfig(r.Context(), cfg)
	if err != nil {
		writeError(w, 400, "qb_config_invalid", err.Error())
		return
	}
	s.audit(r, "qbittorrent", fmt.Sprintf("更新 qBittorrent 配置：enabled=%v, tag=%s, cleanup=%dh", saved.Enabled, saved.Tag, saved.CleanupAfterHours))
	writeJSON(w, 200, saved)
}

func (s *Server) testQBConnection(w http.ResponseWriter, r *http.Request) {
	if s.QB == nil {
		writeError(w, 503, "qb_unavailable", "qBittorrent 服务未就绪")
		return
	}
	var override *qbit.Config
	if r.Body != nil && r.ContentLength != 0 {
		var draft qbit.Config
		if decodeJSON(w, r, &draft) {
			if strings.TrimSpace(draft.URL) != "" || strings.TrimSpace(draft.LocalDownloadDir) != "" {
				override = &draft
			}
		} else {
			return
		}
	}
	res := s.QB.TestConnection(r.Context(), override)
	writeJSON(w, 200, res)
}

func (s *Server) listQBTasks(w http.ResponseWriter, r *http.Request) {
	if s.QB == nil {
		writeJSON(w, 200, map[string]any{
			"tasks":  []store.QBTask{},
			"counts": qbit.TaskCounts{},
			"config": qbit.DefaultConfig().Masked(),
		})
		return
	}
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	if status == "" {
		status = "all"
	}
	switch status {
	case "all", "downloading", "uploading", "uploaded", "cleaned", "failed":
	default:
		writeError(w, 400, "invalid_status", "任务分类仅支持 all、downloading、uploading、uploaded、cleaned 或 failed")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	syncErrMsg := ""
	if r.URL.Query().Get("sync") == "1" || strings.EqualFold(r.URL.Query().Get("sync"), "true") {
		if _, err := s.QB.Sync(r.Context()); err != nil {
			syncErrMsg = err.Error()
		}
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	tasks, counts, err := s.QB.ListTasks(r.Context(), status, limit, offset)
	if err != nil {
		writeInternal(w, err)
		return
	}
	var ids []string
	for _, task := range tasks {
		ids = append(ids, task.UploadTaskIDs...)
	}
	uploads, err := s.QB.Store.UploadProgressTasks(r.Context(), ids)
	if err != nil {
		writeInternal(w, err)
		return
	}
	progress := make(map[string]uploader.Progress, len(uploads))
	for _, file := range uploads {
		progress[file.ID] = s.Upload.Progress(file)
	}
	type taskView struct {
		store.QBTask
		Progress115 *uploader.Progress `json:"upload_progress,omitempty"`
	}
	views := make([]taskView, 0, len(tasks))
	for _, task := range tasks {
		views = append(views, taskView{task, uploader.GroupProgress(task.UploadTaskIDs, progress)})
	}
	writeJSON(w, 200, map[string]any{
		"tasks":      views,
		"counts":     counts,
		"status":     status,
		"config":     s.QB.GetConfig(r.Context()).Masked(),
		"sync_error": syncErrMsg,
	})
}

func (s *Server) addQBTasks(w http.ResponseWriter, r *http.Request) {
	if s.QB == nil {
		writeError(w, 503, "qb_unavailable", "qBittorrent 服务未就绪")
		return
	}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			writeError(w, 400, "invalid_multipart", "解析种子文件表单失败："+err.Error())
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			file, header, err = r.FormFile("torrent")
		}
		if err != nil {
			writeError(w, 400, "missing_file", "请上传 .torrent 种子文件")
			return
		}
		defer file.Close()
		raw, err := io.ReadAll(io.LimitReader(file, 10<<20))
		if err != nil {
			writeError(w, 400, "read_failed", "读取种子文件失败")
			return
		}
		hash, totalSize, _, err := rsssub.ParseTorrentInfoHash(raw)
		if err != nil {
			writeError(w, 400, "invalid_torrent", "无效的 .torrent 种子文件："+err.Error())
			return
		}
		title := strings.TrimSpace(r.FormValue("title"))
		if title == "" && header != nil {
			title = strings.TrimSuffix(header.Filename, ".torrent")
		}
		filename := "task.torrent"
		if header != nil && strings.TrimSpace(header.Filename) != "" {
			filename = header.Filename
		}
		targetCID := strings.TrimSpace(r.FormValue("target_cid"))
		task, err := s.QB.SubmitTorrentBytes(r.Context(), title, filename, raw, hash, totalSize, "manual", "", targetCID)
		if err != nil {
			writeError(w, 502, "qb_add_failed", err.Error())
			return
		}
		s.audit(r, "qbittorrent", "手动上传种子到 qBittorrent："+task.Title)
		writeJSON(w, 200, map[string]any{"ok": true, "submitted": 1, "tasks": []store.QBTask{*task}})
		return
	}

	var input struct {
		Text      string   `json:"text"`
		URLs      []string `json:"urls"`
		TargetCID string   `json:"target_cid"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	combined := strings.TrimSpace(input.Text)
	if len(input.URLs) > 0 {
		combined = strings.TrimSpace(combined + "\n" + strings.Join(input.URLs, "\n"))
	}
	links := pan115.ExtractOfflineLinks(combined, true)
	if len(links) == 0 {
		writeError(w, 400, "invalid_links", "未识别到有效的磁力（magnet:）或种子链接")
		return
	}
	if len(links) > 20 {
		writeError(w, 400, "too_many_links", "单次最多提交 20 条 qB 下载任务")
		return
	}
	submitted := make([]store.QBTask, 0, len(links))
	for _, u := range links {
		if strings.HasPrefix(strings.ToLower(u), "ed2k://") {
			writeError(w, 400, "ed2k_unsupported", "ED2K 链接不支持 qBittorrent，请在 115 离线下载页提交")
			return
		}
		t, err := s.QB.SubmitMagnet(r.Context(), "", u, "", "manual", "", input.TargetCID)
		if err != nil {
			writeError(w, 502, "qb_add_failed", err.Error())
			return
		}
		submitted = append(submitted, *t)
	}
	s.audit(r, "qbittorrent", fmt.Sprintf("手动提交 %d 条任务到 qBittorrent", len(submitted)))
	writeJSON(w, 200, map[string]any{"ok": true, "submitted": len(submitted), "tasks": submitted})
}

func (s *Server) syncQBTasks(w http.ResponseWriter, r *http.Request) {
	if s.QB == nil {
		writeError(w, 503, "qb_unavailable", "qBittorrent 服务未就绪")
		return
	}
	sum, err := s.QB.Sync(r.Context())
	if err != nil {
		writeError(w, 502, "qb_sync_failed", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "summary": sum})
}

func (s *Server) retryQBUpload(w http.ResponseWriter, r *http.Request) {
	if s.QB == nil {
		writeError(w, 503, "qb_unavailable", "qBittorrent 服务未就绪")
		return
	}
	hash := urlParam(r, "hash")
	task, err := s.QB.RetryUpload(r.Context(), hash)
	if err != nil {
		writeError(w, 400, "qb_retry_failed", err.Error())
		return
	}
	s.audit(r, "qbittorrent", "触发 qB 任务重新上传 115："+task.Title)
	writeJSON(w, 200, map[string]any{"ok": true, "task": task})
}

func (s *Server) deleteQBTask(w http.ResponseWriter, r *http.Request) {
	if s.QB == nil {
		writeError(w, 503, "qb_unavailable", "qBittorrent 服务未就绪")
		return
	}
	hash := urlParam(r, "hash")
	deleteFiles := r.URL.Query().Get("delete_files") == "1" || strings.EqualFold(r.URL.Query().Get("delete_files"), "true")
	removeRecord := r.URL.Query().Get("remove_record") == "1" || strings.EqualFold(r.URL.Query().Get("remove_record"), "true")
	if err := s.QB.DeleteTask(r.Context(), hash, deleteFiles, removeRecord); err != nil {
		writeError(w, 502, "qb_delete_failed", err.Error())
		return
	}
	s.audit(r, "qbittorrent", fmt.Sprintf("删除 qB 任务 %s（delete_files=%v, remove_record=%v）", hash, deleteFiles, removeRecord))
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) submitRSSQB(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var req rsssub.DirectOfflineRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	tasks, err := s.RSS.SubmitDirectQB(r.Context(), req)
	if err != nil {
		writeError(w, 400, "rss_qb_failed", err.Error())
		return
	}
	s.audit(r, "qbittorrent", "RSS 聚合搜索提交 qBittorrent 下载："+strconv.Itoa(len(tasks))+" 条")
	writeJSON(w, 200, map[string]any{"ok": true, "submitted": len(tasks), "tasks": tasks})
}
