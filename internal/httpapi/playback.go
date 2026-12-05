package httpapi

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/local/115-direct/internal/jellyfin"
	"github.com/local/115-direct/internal/pan115"
)

func (s *Server) diagnosePlayback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.Gateway == nil {
		writeError(w, 503, "gateway_unavailable", "播放网关未启动")
		return
	}
	var input struct {
		Path      string `json:"path"`
		UserAgent string `json:"user_agent"`
		CheckLink bool   `json:"check_link"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.UserAgent == "" {
		input.UserAgent = r.UserAgent()
	}
	if len(input.UserAgent) > 512 || strings.ContainsAny(input.UserAgent, "\r\n") {
		writeError(w, 400, "invalid_user_agent", "客户端 UA 格式无效")
		return
	}
	path, clean, err := secureLocalPath(s.strmRoot(r.Context()), input.Path)
	if err != nil || clean == "." || !strings.EqualFold(filepath.Ext(path), ".strm") {
		writeError(w, 400, "invalid_path", "请选择一个 STRM 文件")
		return
	}
	file, err := os.Open(path)
	if err != nil {
		writeError(w, 404, "not_found", "STRM 文件不存在")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		writeError(w, 400, "invalid_file", "STRM 文件不可读取")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(file, 64<<10))
	if err != nil {
		writeInternal(w, err)
		return
	}
	id, ok := s.Gateway.MediaID(strings.TrimSpace(string(raw)))
	if !ok {
		writeError(w, 400, "invalid_media_signature", "不是本项目生成的有效 STRM")
		return
	}
	writeJSON(w, 200, s.Gateway.Diagnose(r.Context(), id, input.UserAgent, input.CheckLink))
}

func (s *Server) playbackEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	items := []jellyfin.PlaybackEvent{}
	if s.Gateway != nil {
		items = s.Gateway.PlaybackEvents(r.URL.Query().Get("media_id"))
	}
	if s.Store != nil && len(items) > 0 {
		names := map[string]string{}
		for i := range items {
			id := items[i].MediaID
			if id == "" || items[i].MediaName != "" {
				continue
			}
			name, ok := names[id]
			if !ok {
				if m, err := s.Store.GetMedia(r.Context(), id); err == nil && m != nil {
					name = m.Name
				}
				names[id] = name
			}
			items[i].MediaName = name
		}
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) playbackStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 {
		days = 7
	}
	report, err := s.Store.PlaybackStats(r.Context(), days, 50)
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, report)
}

func (s *Server) panRateLimitStatus(w http.ResponseWriter, _ *http.Request) {
	if dp, ok := s.Pan.(*pan115.DriverProvider); ok && dp != nil {
		writeJSON(w, 200, dp.RateLimitStatus())
		return
	}
	writeJSON(w, 200, pan115.RateLimitStatus{Config: pan115.DefaultRateLimitConfig()})
}

func (s *Server) clearPanCooldown(w http.ResponseWriter, r *http.Request) {
	if dp, ok := s.Pan.(*pan115.DriverProvider); ok && dp != nil {
		dp.ClearCooldown()
		s.audit(r, "settings", "管理员手动解除 115 防风控冷静期")
		writeJSON(w, 200, dp.RateLimitStatus())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
