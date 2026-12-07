package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

type ingestWebhookConfig struct {
	Enabled bool   `json:"enabled"`
	Token   string `json:"token"`
}

func (s *Server) listSubscriptions(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListSubscriptions(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) createSubscription(w http.ResponseWriter, r *http.Request) {
	if s.Jobs == nil {
		writeError(w, 503, "jobs_unavailable", "转存服务未就绪")
		return
	}
	var input struct {
		Name            string `json:"name"`
		ShareURL        string `json:"share_url"`
		ShareCode       string `json:"share_code"`
		TMDBKind        string `json:"tmdb_kind"`
		TMDBID          int64  `json:"tmdb_id"`
		IntervalMinutes int    `json:"interval_minutes"`
		Enabled         *bool  `json:"enabled"`
		CheckNow        bool   `json:"check_now"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	if input.IntervalMinutes <= 0 {
		input.IntervalMinutes = 360
	}
	sub, err := s.Jobs.CreateSubscription(r.Context(), input.Name, input.ShareURL, input.ShareCode, input.TMDBKind, input.TMDBID, input.IntervalMinutes, enabled)
	if err != nil {
		writeError(w, 400, "invalid_subscription", err.Error())
		return
	}
	var job *store.TransferJob
	if input.CheckNow {
		if checked, createdJob, checkErr := s.Jobs.CheckSubscription(r.Context(), sub.ID); checkErr == nil && checked != nil {
			sub = checked
			job = createdJob
		} else if checked != nil {
			sub = checked
		}
	}
	writeJSON(w, 201, map[string]any{"item": sub, "job": job})
}

func (s *Server) updateSubscription(w http.ResponseWriter, r *http.Request) {
	id := urlParam(r, "id")
	sub, err := s.Store.GetSubscription(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "not_found", "追更订阅不存在")
			return
		}
		writeInternal(w, err)
		return
	}
	var input struct {
		Name            *string `json:"name"`
		ShareCode       *string `json:"share_code"`
		TMDBKind        *string `json:"tmdb_kind"`
		TMDBID          *int64  `json:"tmdb_id"`
		IntervalMinutes *int    `json:"interval_minutes"`
		Enabled         *bool   `json:"enabled"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Name != nil {
		sub.Name = strings.TrimSpace(*input.Name)
	}
	if input.ShareCode != nil {
		sub.ShareCode = strings.TrimSpace(*input.ShareCode)
	}
	if input.TMDBKind != nil {
		k := strings.TrimSpace(*input.TMDBKind)
		if k != "" && k != "movie" && k != "tv" {
			writeError(w, 400, "invalid_kind", "媒体类型仅支持 movie 或 tv")
			return
		}
		sub.TMDBKind = k
	}
	if input.TMDBID != nil {
		if *input.TMDBID < 0 {
			writeError(w, 400, "invalid_tmdb_id", "TMDB ID 无效")
			return
		}
		sub.TMDBID = *input.TMDBID
	}
	if input.IntervalMinutes != nil {
		m := *input.IntervalMinutes
		if m < 15 || m > 10080 {
			writeError(w, 400, "invalid_interval", "检查间隔须在 15 分钟至 7 天（10080 分钟）之间")
			return
		}
		sub.IntervalMinutes = m
	}
	if input.Enabled != nil {
		sub.Enabled = *input.Enabled
	}
	if err := s.Store.PutSubscription(r.Context(), sub); err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"item": sub})
}

func (s *Server) deleteSubscription(w http.ResponseWriter, r *http.Request) {
	id := urlParam(r, "id")
	if err := s.Store.DeleteSubscription(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "not_found", "追更订阅不存在")
			return
		}
		writeInternal(w, err)
		return
	}
	s.Store.Audit(r.Context(), "subscription", "删除 115 分享追更订阅："+id)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) checkSubscription(w http.ResponseWriter, r *http.Request) {
	if s.Jobs == nil {
		writeError(w, 503, "jobs_unavailable", "转存服务未就绪")
		return
	}
	id := urlParam(r, "id")
	sub, job, err := s.Jobs.CheckSubscription(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "not_found", "追更订阅不存在")
			return
		}
		writeJSON(w, 200, map[string]any{"item": sub, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"item": sub, "job": job})
}

func (s *Server) checkAllSubscriptions(w http.ResponseWriter, r *http.Request) {
	if s.Jobs == nil {
		writeError(w, 503, "jobs_unavailable", "转存服务未就绪")
		return
	}
	summary, err := s.Jobs.CheckDueSubscriptions(r.Context(), true)
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, summary)
}

func (s *Server) wecomTestAlert(w http.ResponseWriter, r *http.Request) {
	if s.WeCom == nil {
		writeError(w, 503, "wecom_unavailable", "企业微信模块未启动")
		return
	}
	appID := decodeOptionalAppID(r)
	if err := s.WeCom.SendTestAlertForApp(r.Context(), appID); err != nil {
		writeError(w, 400, "wecom_test_failed", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ingestWebhook is a pluggable external-source endpoint (for RSS/TG forwarders)
// authenticated via X-Webhook-Token or Authorization: Bearer <token>.
func (s *Server) ingestWebhook(w http.ResponseWriter, r *http.Request) {
	if s.MigrationReadOnly {
		writeError(w, 409, "migration_read_only", "当前处于迁移只读模式")
		return
	}
	if s.Jobs == nil {
		writeError(w, 503, "jobs_unavailable", "转存服务未就绪")
		return
	}
	var cfg ingestWebhookConfig
	if err := s.Store.GetSetting(r.Context(), "ingest_webhook", &cfg); err != nil || !cfg.Enabled || len(strings.TrimSpace(cfg.Token)) < 16 {
		writeError(w, 503, "webhook_disabled", "外部源 Webhook 投递未启用")
		return
	}
	supplied := strings.TrimSpace(r.Header.Get("X-Webhook-Token"))
	if supplied == "" {
		if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			supplied = strings.TrimSpace(auth[7:])
		}
	}
	expectedHash := sha256.Sum256([]byte(cfg.Token))
	suppliedHash := sha256.Sum256([]byte(supplied))
	if supplied == "" || subtle.ConstantTimeCompare(expectedHash[:], suppliedHash[:]) != 1 {
		writeError(w, 401, "unauthorized", "Webhook Token 无效")
		return
	}
	var input struct {
		URL             string `json:"url"`
		Code            string `json:"code"`
		Name            string `json:"name"`
		TMDBKind        string `json:"tmdb_kind"`
		TMDBID          int64  `json:"tmdb_id"`
		Subscribe       bool   `json:"subscribe"`
		IntervalMinutes int    `json:"interval_minutes"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	parsed, err := pan115.ParseShareMessage(input.URL)
	if err != nil {
		writeError(w, 400, "invalid_share_url", err.Error())
		return
	}
	code := strings.TrimSpace(input.Code)
	if code == "" {
		code = parsed.Code
	}
	var sub *store.ShareSubscription
	if input.Subscribe {
		interval := input.IntervalMinutes
		if interval <= 0 {
			interval = 360
		}
		if created, createErr := s.Jobs.CreateSubscription(r.Context(), input.Name, parsed.URL, code, input.TMDBKind, input.TMDBID, interval, true); createErr == nil {
			sub = created
		}
	}
	job, err := s.Jobs.SubmitShareMessage(r.Context(), "", parsed.URL, code, input.TMDBKind, input.TMDBID, organize.ShareSubmissionOptions{
		CheckUpdates:  true,
		CheckInterval: 0,
		Force:         true,
	})
	if err != nil {
		writeError(w, 400, "ingest_failed", err.Error())
		return
	}
	s.Store.Audit(r.Context(), "transfer", "外部 Webhook 投递任务："+job.ID+" · "+parsed.URL)
	writeJSON(w, 200, map[string]any{"ok": true, "job": job, "subscription": sub})
}
