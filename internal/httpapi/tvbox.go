package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/local/115-direct/internal/tvbox"
	"github.com/skip2/go-qrcode"
)

// Mounted inside the admin + CSRF group, never on the public gateway.
func (s *Server) tvboxRoutes(api chi.Router) {
	api.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			if s.TVBox == nil {
				writeError(w, 503, "tvbox_unavailable", "影视源服务未加载")
				return
			}
			if revision := r.Header.Get("X-MOV-Confirm-Empty"); revision != "" {
				r = r.WithContext(tvbox.ConfirmMOVEmpty(r.Context(), revision))
			}
			next.ServeHTTP(w, r)
		})
	})
	api.Get("/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, s.TVBox.View())
	})
	api.Get("/links", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, s.TVBox.Links())
	})
	api.Get("/last-request", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, s.TVBox.LastRequest())
	})
	api.Get("/channels/{id}/lines", func(w http.ResponseWriter, r *http.Request) {
		links := s.TVBox.LineLinks(urlParam(r, "id"))
		if len(links) == 0 {
			writeError(w, 404, "not_found", "该频道尚未分发")
			return
		}
		writeJSON(w, 200, links)
	})
	api.Get("/qr/{file}", func(w http.ResponseWriter, r *http.Request) {
		link := s.TVBox.Links()[urlParam(r, "file")]
		if link == "" {
			writeError(w, 404, "not_found", "订阅地址尚未启用")
			return
		}
		png, err := qrcode.Encode(link, qrcode.Medium, 320)
		if err != nil {
			writeInternal(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	})
	api.Put("/settings", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			tvbox.Settings
			Token string `json:"token"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		s.tvboxResult(w, r, s.TVBox.Configure(r.Context(), req.Settings, req.Token), "更新影视源分发设置")
	})
	api.Post("/token", func(w http.ResponseWriter, r *http.Request) {
		s.tvboxResult(w, r, s.TVBox.Rotate(r.Context()), "重置影视源订阅令牌")
	})
	api.Post("/mov/token", func(w http.ResponseWriter, r *http.Request) {
		s.tvboxResult(w, r, s.TVBox.RotateMOV(r.Context()), "重置 MOV 独立订阅令牌")
	})
	api.Get("/mov/batch", func(w http.ResponseWriter, r *http.Request) {
		options, err := s.TVBox.MOVBatchOptions()
		if err != nil {
			writeTVBoxError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, options)
	})
	api.Put("/mov/batch", func(w http.ResponseWriter, r *http.Request) {
		var req tvbox.MOVBatch
		if !decodeJSON(w, r, &req) {
			return
		}
		s.tvboxResult(w, r, s.TVBox.ApplyMOVBatch(r.Context(), req), "联动调整影视源筛选和 MOV 频道置顶")
	})
	save := func(w http.ResponseWriter, r *http.Request) {
		var req tvbox.Subscription
		if !decodeJSON(w, r, &req) {
			return
		}
		s.tvboxResult(w, r, s.TVBox.SaveSource(r.Context(), urlParam(r, "id"), req), "保存影视源订阅")
	}
	api.Post("/sources", save)
	api.Put("/sources/{id}", save)
	api.Get("/sources/{id}/inspection", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.TVBox.Inspect(urlParam(r, "id"))
		if err != nil {
			writeError(w, 404, "not_found", err.Error())
			return
		}
		writeJSON(w, 200, items)
	})
	api.Post("/sources/{id}/check", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IDs []string `json:"ids"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		results, err := s.TVBox.Check(r.Context(), urlParam(r, "id"), req.IDs)
		if err != nil {
			writeTVBoxError(w, err)
			return
		}
		s.audit(r, "settings", "检测影视源可达性")
		writeJSON(w, 200, results)
	})
	api.Delete("/sources/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.tvboxResult(w, r, s.TVBox.Delete(r.Context(), urlParam(r, "id")), "移除影视源订阅")
	})
	api.Post("/sources/{id}/refresh", func(w http.ResponseWriter, r *http.Request) {
		s.tvboxResult(w, r, s.TVBox.Refresh(r.Context(), urlParam(r, "id")), "刷新影视源订阅")
	})
	api.Post("/sources/{id}/move", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Delta int `json:"delta"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		s.tvboxResult(w, r, s.TVBox.Move(r.Context(), urlParam(r, "id"), req.Delta), "调整影视源顺序")
	})
	api.Put("/channels/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req tvbox.ChannelRule
		if !decodeJSON(w, r, &req) {
			return
		}
		s.tvboxResult(w, r, s.TVBox.EditChannel(r.Context(), urlParam(r, "id"), req), "更新直播频道设置")
	})
}

func (s *Server) tvboxResult(w http.ResponseWriter, r *http.Request, err error, action string) {
	if err != nil {
		writeTVBoxError(w, err)
		return
	}
	s.audit(r, "settings", action)
	writeJSON(w, 200, s.TVBox.View())
}

func writeTVBoxError(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	switch {
	case errors.Is(err, tvbox.ErrMOVBatchChanged):
		writeError(w, http.StatusConflict, "mov_batch_changed", err.Error())
		return
	case errors.Is(err, tvbox.ErrConfirmMOVEmpty):
		writeError(w, http.StatusConflict, "mov_confirm_empty", err.Error())
		return
	case errors.Is(err, tvbox.ErrBusy):
		code = http.StatusConflict
	case errors.Is(err, tvbox.ErrNotFound):
		code = http.StatusNotFound
	case errors.Is(err, tvbox.ErrSave):
		code = http.StatusInternalServerError
	}
	writeError(w, code, "tvbox_error", err.Error())
}
