package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/local/115-direct/internal/wecom"
)

func decodeOptionalAppID(r *http.Request) string {
	if r.Body == nil {
		return ""
	}
	var req struct {
		AppID string `json:"app_id"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	if id := strings.TrimSpace(req.AppID); id != "" {
		return id
	}
	return strings.TrimSpace(r.URL.Query().Get("app_id"))
}

func (s *Server) wecomAppCallback(w http.ResponseWriter, r *http.Request) {
	if s.WeCom == nil {
		writeError(w, http.StatusServiceUnavailable, "wecom_unavailable", "企业微信服务尚未就绪")
		return
	}
	s.WeCom.ServeAppHTTP(w, r, urlParam(r, "appID"))
}

// Reveal the saved URL only on an explicit authenticated, CSRF-checked action.
func (s *Server) wecomCallbackURL(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	appID := decodeOptionalAppID(r)
	var c wecom.Config
	if err := s.Store.GetSetting(r.Context(), "wecom", &c); err != nil {
		writeError(w, 400, "wecom_not_configured", "请先保存企业微信设置")
		return
	}
	address, err := c.CallbackURLForApp(appID)
	if err != nil {
		writeError(w, 400, "invalid_wecom_callback", err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"url": address})
}

func (s *Server) syncWecomMenu(w http.ResponseWriter, r *http.Request) {
	if s.WeCom == nil {
		writeError(w, http.StatusServiceUnavailable, "wecom_unavailable", "企业微信服务尚未就绪")
		return
	}
	appID := decodeOptionalAppID(r)
	if err := s.WeCom.SyncMenuForApp(r.Context(), appID); err != nil {
		s.Store.Audit(r.Context(), "settings", "企业微信应用菜单同步失败："+err.Error())
		writeError(w, http.StatusBadGateway, "wecom_menu_failed", err.Error())
		return
	}
	s.Store.Audit(r.Context(), "settings", "企业微信应用菜单已同步")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) listWecomApps(w http.ResponseWriter, r *http.Request) {
	var c wecom.Config
	_ = s.Store.GetSetting(r.Context(), "wecom", &c)
	items := c.ListApps()
	if items == nil {
		items = []wecom.AppInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) pushWecomMessage(w http.ResponseWriter, r *http.Request) {
	if s.WeCom == nil {
		writeError(w, http.StatusServiceUnavailable, "wecom_unavailable", "企业微信服务尚未就绪")
		return
	}
	var req struct {
		AppID   string `json:"app_id"`
		ToUser  string `json:"touser"`
		Title   string `json:"title"`
		URL     string `json:"url"`
		Message string `json:"message"`
		Items   []struct {
			Title string `json:"title"`
			URL   string `json:"url"`
		} `json:"items"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	content := strings.TrimSpace(req.Message)
	if content == "" {
		if len(req.Items) > 0 {
			lines := make([]string, 0, len(req.Items)*2)
			for i, it := range req.Items {
				if i >= 20 {
					break
				}
				u := strings.TrimSpace(it.URL)
				t := strings.TrimSpace(it.Title)
				if u == "" && t == "" {
					continue
				}
				if t != "" && u != "" {
					lines = append(lines, fmt.Sprintf("%s\n%s", t, u))
				} else if u != "" {
					lines = append(lines, u)
				} else {
					lines = append(lines, t)
				}
			}
			content = strings.Join(lines, "\n\n")
		} else {
			t := strings.TrimSpace(req.Title)
			u := strings.TrimSpace(req.URL)
			if t != "" && u != "" {
				content = t + "\n" + u
			} else if u != "" {
				content = u
			} else {
				content = t
			}
		}
	}
	if strings.TrimSpace(content) == "" {
		writeError(w, 400, "empty_message", "推送内容或链接不能为空")
		return
	}
	if err := s.WeCom.PushMessage(r.Context(), req.AppID, req.ToUser, content); err != nil {
		writeError(w, 400, "wecom_push_failed", err.Error())
		return
	}
	target := strings.TrimSpace(req.AppID)
	if target == "" {
		target = "primary"
	}
	s.audit(r, "wecom", fmt.Sprintf("手动推送消息至企业微信应用(%s)", target))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
