package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/local/115-direct/internal/subtitles"
)

func (s *Server) subtitleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	page, size := 1, 20
	if q.Has("page") {
		page, _ = strconv.Atoi(q.Get("page"))
	}
	if q.Has("size") {
		size, _ = strconv.Atoi(q.Get("size"))
	}
	if page < 1 || page > 1000000 || size < 1 || size > 100 || len(q.Get("q")) > 600 {
		writeError(w, 400, "bad_params", "查询参数无效")
		return
	}
	switch q.Get("status") {
	case "", "all", "synced", "protected", "pending", "empty", "failed":
	default:
		writeError(w, 400, "bad_params", "无效的字幕状态")
		return
	}
	if s.Subtitles == nil {
		writeError(w, 503, "disabled", "字幕管理服务未启动")
		return
	}
	v, err := s.Subtitles.View(r.Context(), q.Get("status"), q.Get("q"), page, size)
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) subtitleSettings(w http.ResponseWriter, r *http.Request) {
	var opts subtitles.Settings
	if !decodeJSON(w, r, &opts) {
		return
	}
	if err := opts.Validate(); err != nil {
		writeError(w, 400, "bad_formats", err.Error())
		return
	}
	if s.Subtitles == nil {
		writeError(w, 503, "disabled", "字幕管理服务未启动")
		return
	}
	if err := s.Subtitles.Save(r.Context(), opts); err != nil {
		writeInternal(w, err)
		return
	}
	s.audit(r, "organize", "已更新外挂字幕同步策略")
	writeJSON(w, 200, opts)
}
func (s *Server) subtitleSync(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Scope    string `json:"scope"`
		RemoteID string `json:"remote_id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if s.Subtitles == nil {
		writeError(w, 503, "disabled", "字幕管理服务未启动")
		return
	}
	if err := s.Subtitles.Sync(r.Context(), req.Scope, strings.TrimSpace(req.RemoteID)); err != nil {
		code := 400
		if errors.Is(err, subtitles.ErrBusy) {
			code = 409
		}
		writeError(w, code, "subtitle_sync", err.Error())
		return
	}
	s.audit(r, "organize", "启动外挂字幕同步 "+req.Scope)
	writeJSON(w, 202, s.Subtitles.Progress())
}
func (s *Server) subtitleStop(w http.ResponseWriter, r *http.Request) {
	if s.Subtitles == nil {
		writeError(w, 503, "disabled", "字幕管理服务未启动")
		return
	}
	s.Subtitles.Cancel()
	s.audit(r, "organize", "停止外挂字幕同步")
	writeJSON(w, 200, s.Subtitles.Progress())
}
