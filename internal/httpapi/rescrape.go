package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/store"
)

func (s *Server) previewRescrape(w http.ResponseWriter, r *http.Request) {
	var req organize.RescrapeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	preview, err := s.Jobs.PreviewRescrape(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "rescrape_preview", store.Redact(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) executeRescrape(w http.ResponseWriter, r *http.Request) {
	var req organize.RescrapeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	j, err := s.Jobs.SubmitRescrape(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "rescrape_failed", store.Redact(err.Error()))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusAccepted, scrapeStatus(j, nil))
}

func (s *Server) rescrapeStatus(w http.ResponseWriter, r *http.Request) {
	j, err := s.Store.GetJob(r.Context(), urlParam(r, "id"))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && j.Source != "rescrape") {
		writeError(w, http.StatusNotFound, "not_found", "未找到重新刮削任务")
		return
	}
	if err != nil {
		writeInternal(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, scrapeStatus(j, s.Jobs.ActiveScrape()))
}

func scrapeStatus(j *store.TransferJob, live *organize.ScrapeProgress) map[string]any {
	response := map[string]any{"id": j.ID, "source": j.Source, "status": j.Status, "error": store.Redact(j.Error)}
	if !j.UpdatedAt.IsZero() {
		response["updated_at"] = j.UpdatedAt
	}
	if live != nil && j.ID == live.ID && j.Status == "organizing" {
		response["result"] = live.RescrapeResult
	} else if j.Status == "completed" || j.Status == "failed" {
		var result organize.RescrapeResult
		if len(j.Actual) > 0 && json.Unmarshal(j.Actual, &result) == nil {
			response["result"] = result
		} else if j.Source == "scrape" {
			response["title"] = store.Redact(j.Title)
		}
	}
	return response
}

func (s *Server) scrapeProgress(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.Store.RecentScrapes(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	live := s.Jobs.ActiveScrape()
	items := make([]map[string]any, 0, len(jobs)+1)
	if live != nil && live.ID == "" {
		items = append(items, scrapeStatus(&store.TransferJob{Source: live.Source, Status: "organizing"}, live))
	}
	for i := range jobs {
		items = append(items, scrapeStatus(&jobs[i], live))
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
