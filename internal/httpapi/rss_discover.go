package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/local/115-direct/internal/rsssub"
)

func (s *Server) discoverRSSMedia(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "追更服务未就绪")
		return
	}
	page, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("page")))
	req := rsssub.DiscoverRequest{
		Source: strings.TrimSpace(r.URL.Query().Get("source")),
		Query:  strings.TrimSpace(r.URL.Query().Get("q")),
		Kind:   strings.TrimSpace(r.URL.Query().Get("kind")),
		Page:   page,
	}
	res, err := s.RSS.DiscoverMedia(r.Context(), req)
	if err != nil {
		writeError(w, 502, "discover_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) discoverRSSMediaDetail(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "追更服务未就绪")
		return
	}
	tmdbID, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("id")), 10, 64)
	year, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("year")))
	req := rsssub.DiscoverDetailRequest{
		Kind:     strings.TrimSpace(r.URL.Query().Get("kind")),
		TMDBID:   tmdbID,
		DoubanID: strings.TrimSpace(r.URL.Query().Get("douban_id")),
		Title:    strings.TrimSpace(r.URL.Query().Get("title")),
		Year:     year,
	}
	res, err := s.RSS.GetDiscoverDetail(r.Context(), req)
	if err != nil {
		writeError(w, 400, "discover_detail_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) discoverDoubanPoster(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" {
		writeError(w, 400, "invalid_request", "缺少海报地址")
		return
	}
	data, ct, err := rsssub.FetchDoubanPoster(r.Context(), rawURL)
	if err != nil {
		writeError(w, 502, "douban_image_failed", err.Error())
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
