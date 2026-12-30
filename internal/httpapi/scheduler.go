package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
)

func (s *Server) listScheduledJobs(w http.ResponseWriter, _ *http.Request) {
	if s.Scheduler == nil {
		writeJSON(w, 200, map[string]any{"items": []any{}})
		return
	}
	writeJSON(w, 200, map[string]any{"items": s.Scheduler.List()})
}

func (s *Server) updateScheduledJob(w http.ResponseWriter, r *http.Request) {
	if s.Scheduler == nil {
		writeError(w, 503, "scheduler_unavailable", "调度器未启动")
		return
	}
	id := urlParam(r, "id")
	var input struct {
		Enabled         *bool `json:"enabled"`
		IntervalMinutes *int  `json:"interval_minutes"`
		LookbackDays    *int  `json:"lookback_days"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	status, err := s.Scheduler.ConfigureWindow(r.Context(), id, input.Enabled, input.IntervalMinutes, input.LookbackDays)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "not_found", "定时任务不存在")
			return
		}
		writeError(w, 400, "invalid_schedule", err.Error())
		return
	}
	s.audit(r, "scheduler", "更新定时任务配置："+id)
	writeJSON(w, 200, map[string]any{"item": status})
}

func (s *Server) runScheduledJob(w http.ResponseWriter, r *http.Request) {
	if s.Scheduler == nil {
		writeError(w, 503, "scheduler_unavailable", "调度器未启动")
		return
	}
	id := urlParam(r, "id")
	status, err := s.Scheduler.Trigger(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "not_found", "定时任务不存在")
			return
		}
		writeError(w, 409, "job_running", err.Error())
		return
	}
	s.audit(r, "scheduler", "手动触发定时任务："+id)
	writeJSON(w, 202, map[string]any{"item": status})
}
