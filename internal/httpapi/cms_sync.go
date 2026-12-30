package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/local/115-direct/internal/rsssub"
)

func (s *Server) saveCMSSyncConfig(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "CMS 同步服务未就绪")
		return
	}
	var req struct {
		rsssub.ExternalSourcesConfig
		Enabled *bool `json:"cms_enabled"`
		Auto    *bool `json:"cms_auto_sync_enabled"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Enabled == nil || req.Auto == nil {
		writeError(w, 400, "invalid_cms_config", "请明确指定 CMS 推送和手动任务自动同步设置")
		return
	}
	cfg := req.ExternalSourcesConfig
	cfg.CMSEnabled, cfg.CMSAutoSyncEnabled = *req.Enabled, *req.Auto
	saved, err := s.RSS.SaveCMSConfig(r.Context(), cfg)
	if err != nil {
		writeError(w, 400, "invalid_cms_config", err.Error())
		return
	}
	s.audit(r, "settings", "更新 CMS 推送与入库后自动同步配置")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, saved.Masked())
}

func (s *Server) listCMSSync(w http.ResponseWriter, r *http.Request) {
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}
	items, total, err := s.Store.ListCMSSyncTasks(r.Context(), 20, offset)
	if err != nil {
		writeInternal(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"items": items, "total": total, "offset": offset})
}

func (s *Server) retryCMSSync(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "CMS 同步服务未就绪")
		return
	}
	var req struct {
		Resend bool `json:"resend"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	id := urlParam(r, "id")
	if err := s.RSS.RetryCMSSync(r.Context(), id, req.Resend); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "not_found", "同步任务不存在")
		} else {
			writeError(w, 409, "cms_retry_failed", err.Error())
		}
		return
	}
	s.audit(r, "cms_sync", "手动重试 CMS 同步任务："+id)
	writeJSON(w, 202, map[string]bool{"ok": true})
}

func (s *Server) listLegacyCMSBatches(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "CMS 同步服务未就绪")
		return
	}
	items, err := s.RSS.LegacyCMSBatches(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) repairLegacyCMS(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "CMS 同步服务未就绪")
		return
	}
	var req struct {
		Hash    string `json:"hash"`
		Confirm string `json:"confirm"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Hash == "" || len(req.Hash) > 128 {
		writeError(w, 400, "invalid_batch", "请选择一个历史 qB 任务")
		return
	}
	out, err := s.RSS.RepairLegacyCMS(r.Context(), req.Hash, req.Confirm)
	if err != nil {
		writeError(w, 409, "cms_repair_failed", err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if out.Queued {
		s.audit(r, "cms_sync", "已确认补发旧版 qB 任务："+out.Title)
		writeJSON(w, 202, out)
		return
	}
	writeJSON(w, 200, out)
}
