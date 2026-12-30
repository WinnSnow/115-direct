package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/scheduler"
	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
)

func subTestStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	v, err := secure.LoadOrCreate(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "db"), v)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestSubscriptionsSchedulerAndWebhookEndpoints(t *testing.T) {
	st := subTestStore(t)
	auth, err := NewAuth("admin", "secret-pass", []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	sched := scheduler.New(st)
	sched.Register(scheduler.JobSpec{
		ID: "tmdb_recent_metadata", DefaultLookbackDays: 30, DefaultInterval: 360,
		RunWithLookback: func(context.Context, int) (string, error) { return "ok", nil },
	})
	sched.Register(scheduler.JobSpec{
		ID:              "pan_health_check",
		Name:            "115 凭证健康巡检",
		Category:        "health",
		DefaultEnabled:  true,
		DefaultInterval: 30,
		MinInterval:     5,
		MaxInterval:     1440,
		Run:             func(ctx context.Context) (string, error) { return "ok", nil },
	})
	jobs := organize.NewService(st, nil, nil, []byte("01234567890123456789012345678901"), organize.DirectoryConfig{})
	srv := &Server{Store: st, Jobs: jobs, Auth: auth, Scheduler: sched}
	h := srv.Handler()

	// Login as admin.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/session/login", bytes.NewBufferString(`{"username":"admin","password":"secret-pass"}`))
	loginRes := httptest.NewRecorder()
	h.ServeHTTP(loginRes, loginReq)
	if loginRes.Code != 200 {
		t.Fatalf("login failed: %d %s", loginRes.Code, loginRes.Body.String())
	}
	var session struct {
		CSRF string `json:"csrf"`
	}
	_ = json.Unmarshal(loginRes.Body.Bytes(), &session)
	cookies := loginRes.Result().Cookies()

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		for _, c := range cookies {
			req.AddCookie(c)
		}
		if session.CSRF != "" {
			req.Header.Set("X-CSRF-Token", session.CSRF)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	// 1. Create, list, update, delete subscription.
	w := doReq(http.MethodPost, "/api/v1/subscriptions", `{"name":"沧元图","share_url":"https://115.com/s/swsubtest?password=abcd","interval_minutes":180,"check_now":false}`)
	if w.Code != 201 {
		t.Fatalf("create sub failed: %d %s", w.Code, w.Body.String())
	}
	var created struct {
		Item struct {
			ID string `json:"id"`
		} `json:"item"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	if created.Item.ID == "" {
		t.Fatalf("missing subscription id: %s", w.Body.String())
	}

	w = doReq(http.MethodPut, "/api/v1/subscriptions/"+created.Item.ID, `{"enabled":false,"interval_minutes":360}`)
	if w.Code != 200 {
		t.Fatalf("update sub failed: %d %s", w.Code, w.Body.String())
	}

	w = doReq(http.MethodGet, "/api/v1/subscriptions", "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(created.Item.ID)) {
		t.Fatalf("list subs failed: %d %s", w.Code, w.Body.String())
	}

	w = doReq(http.MethodDelete, "/api/v1/subscriptions/"+created.Item.ID, `{}`)
	if w.Code != 200 {
		t.Fatalf("delete sub failed: %d %s", w.Code, w.Body.String())
	}

	// 2. Scheduler list, configure, trigger.
	w = doReq(http.MethodPut, "/api/v1/scheduler/jobs/tmdb_recent_metadata", `{"lookback_days":0}`)
	if w.Code != 400 {
		t.Fatalf("invalid window: %d", w.Code)
	}
	w = doReq(http.MethodPut, "/api/v1/scheduler/jobs/tmdb_recent_metadata", `{"lookback_days":7,"interval_minutes":120}`)
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"lookback_days":7`)) {
		t.Fatalf("configure metadata job: %d %s", w.Code, w.Body.String())
	}
	w = doReq(http.MethodGet, "/api/v1/scheduler/jobs", "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("pan_health_check")) {
		t.Fatalf("list scheduler jobs failed: %d %s", w.Code, w.Body.String())
	}
	w = doReq(http.MethodPut, "/api/v1/scheduler/jobs/pan_health_check", `{"enabled":false,"interval_minutes":15}`)
	if w.Code != 200 {
		t.Fatalf("configure scheduler job failed: %d %s", w.Code, w.Body.String())
	}
	w = doReq(http.MethodPost, "/api/v1/scheduler/jobs/pan_health_check/run", `{}`)
	if w.Code != 202 {
		t.Fatalf("run scheduler job failed: %d %s", w.Code, w.Body.String())
	}

	// 3. External webhook rejects when disabled and when token invalid.
	whReq := httptest.NewRequest(http.MethodPost, "/api/v1/ingest/webhook", bytes.NewBufferString(`{"url":"https://115.com/s/test"}`))
	whRes := httptest.NewRecorder()
	h.ServeHTTP(whRes, whReq)
	if whRes.Code != 503 {
		t.Fatalf("expected 503 when webhook disabled, got %d", whRes.Code)
	}
	_ = st.PutSetting(context.Background(), "ingest_webhook", ingestWebhookConfig{Enabled: true, Token: "0123456789abcdef0123456789abcdef"})
	whReq2 := httptest.NewRequest(http.MethodPost, "/api/v1/ingest/webhook", bytes.NewBufferString(`{"url":"https://115.com/s/test"}`))
	whReq2.Header.Set("X-Webhook-Token", "wrong-token")
	whRes2 := httptest.NewRecorder()
	h.ServeHTTP(whRes2, whReq2)
	if whRes2.Code != 401 {
		t.Fatalf("expected 401 on wrong webhook token, got %d", whRes2.Code)
	}
}

func TestMediaPosterLocalLookup(t *testing.T) {
	st := subTestStore(t)
	root := t.TempDir()
	showDir := filepath.Join(root, "电视剧", "国漫", "沧元图 (2023)")
	seasonDir := filepath.Join(showDir, "Season 01")
	if err := os.MkdirAll(seasonDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Minimal valid JPEG SOI/EOI + JFIF header so http.DetectContentType returns image/jpeg.
	jpegStub := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xFF, 0xD9}
	if err := os.WriteFile(filepath.Join(showDir, "poster.jpg"), jpegStub, 0o644); err != nil {
		t.Fatal(err)
	}
	epSTRM := filepath.Join(seasonDir, "沧元图 - S01E01.strm")
	if err := os.WriteFile(epSTRM, []byte("http://direct:9096/direct/demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	auth, err := NewAuth("admin", "secret-pass", []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{Store: st, Auth: auth, STRMRoot: root}
	h := srv.Handler()

	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/session/login", bytes.NewBufferString(`{"username":"admin","password":"secret-pass"}`))
	loginRes := httptest.NewRecorder()
	h.ServeHTTP(loginRes, loginReq)
	cookies := loginRes.Result().Cookies()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/media/poster?output_path="+url.QueryEscape(filepath.Join("电视剧", "国漫", "沧元图 (2023)", "Season 01", "沧元图 - S01E01.strm")), nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("expected 200 image/jpeg for show-level poster.jpg, got %d %q", w.Code, w.Header().Get("Content-Type"))
	}

	// Path traversal attempt must return 404.
	badReq := httptest.NewRequest(http.MethodGet, "/api/v1/media/poster?output_path=../../etc/passwd", nil)
	for _, c := range cookies {
		badReq.AddCookie(c)
	}
	badW := httptest.NewRecorder()
	h.ServeHTTP(badW, badReq)
	if badW.Code != 404 {
		t.Fatalf("expected 404 for traversal attempt, got %d", badW.Code)
	}
}
