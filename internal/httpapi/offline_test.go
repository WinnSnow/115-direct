package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

type stubOfflinePan struct {
	pan115.Provider
	pages     map[int64][]pan115.OfflineTask
	total     int64
	quota     int64
	listCalls int
}

func (p *stubOfflinePan) ListOfflineTasks(_ context.Context, page int64) (*pan115.OfflineListResult, error) {
	p.listCalls++
	tasks := p.pages[page]
	return &pan115.OfflineListResult{
		Tasks:     tasks,
		Total:     p.total,
		Count:     int64(len(tasks)),
		Page:      page,
		PageCount: int64(len(p.pages)),
		Quota:     p.quota,
	}, nil
}

func (p *stubOfflinePan) AddOfflineTasks(_ context.Context, uris []string, _ string) ([]string, error) {
	return []string{"added-hash"}, nil
}

func (p *stubOfflinePan) DeleteOfflineTasks(_ context.Context, _ []string, _ bool) error {
	return nil
}

func (p *stubOfflinePan) ClearOfflineTasks(_ context.Context, _ int64) error {
	return nil
}

func TestOfflineTasksStatusFilteringAndCache(t *testing.T) {
	st := subTestStore(t)
	auth, err := NewAuth("admin", "secret-pass", []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	pan := &stubOfflinePan{
		total: 5,
		quota: 1500,
		pages: map[int64][]pan115.OfflineTask{
			1: {
				{InfoHash: "h1", Name: "Active Download", Status: 1, StatusText: "下载中", Percent: 42.5},
				{InfoHash: "h2", Name: "Completed Movie A", Status: 2, StatusText: "已完成", Percent: 100},
				{InfoHash: "h3", Name: "Failed Task", Status: -1, StatusText: "下载失败"},
			},
			2: {
				{InfoHash: "h4", Name: "Queued Task", Status: 0, StatusText: "等待开始"},
				{InfoHash: "h5", Name: "Completed Movie B", Status: 2, StatusText: "已完成", Percent: 100},
				// Duplicate across pages should be deduplicated cleanly.
				{InfoHash: "h2", Name: "Completed Movie A", Status: 2, StatusText: "已完成", Percent: 100},
			},
		},
	}
	srv := &Server{Store: st, Pan: pan, Auth: auth}
	h := srv.Handler()

	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/session/login", bytes.NewBufferString(`{"username":"admin","password":"secret-pass"}`))
	loginRes := httptest.NewRecorder()
	h.ServeHTTP(loginRes, loginReq)
	if loginRes.Code != 200 {
		t.Fatalf("login failed: %d", loginRes.Code)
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

	type respDoc struct {
		Tasks         []pan115.OfflineTask `json:"tasks"`
		Total         int64                `json:"total"`
		FilteredTotal int                  `json:"filtered_total"`
		Status        string               `json:"status"`
		Counts        offlineListCounts    `json:"counts"`
	}

	// 1. Completed tab filters across pages and computes exact cross-page counts.
	w := doReq(http.MethodGet, "/api/v1/offline/tasks?status=completed", "")
	if w.Code != 200 {
		t.Fatalf("completed list failed: %d %s", w.Code, w.Body.String())
	}
	var completed respDoc
	if err := json.Unmarshal(w.Body.Bytes(), &completed); err != nil {
		t.Fatal(err)
	}
	if completed.Status != "completed" || completed.FilteredTotal != 2 || len(completed.Tasks) != 2 {
		t.Fatalf("expected 2 completed tasks, got %+v", completed)
	}
	if completed.Counts.All != 5 || completed.Counts.Active != 2 || completed.Counts.Completed != 2 || completed.Counts.Failed != 1 {
		t.Fatalf("unexpected counts: %+v", completed.Counts)
	}
	if pan.listCalls != 2 {
		t.Fatalf("expected 2 provider page calls, got %d", pan.listCalls)
	}

	// 2. Switching to active tab hits the 10s snapshot cache (0 extra provider calls).
	w = doReq(http.MethodGet, "/api/v1/offline/tasks?status=active", "")
	if w.Code != 200 {
		t.Fatalf("active list failed: %d", w.Code)
	}
	var active respDoc
	_ = json.Unmarshal(w.Body.Bytes(), &active)
	if len(active.Tasks) != 2 || active.Tasks[0].InfoHash != "h1" || active.Tasks[1].InfoHash != "h4" {
		t.Fatalf("unexpected active tasks: %+v", active.Tasks)
	}
	if pan.listCalls != 2 {
		t.Fatalf("expected cached tab switch with 0 extra calls, got %d", pan.listCalls)
	}

	// 3. Failed tab returns only status -1 tasks.
	w = doReq(http.MethodGet, "/api/v1/offline/tasks?status=failed", "")
	var failed respDoc
	_ = json.Unmarshal(w.Body.Bytes(), &failed)
	if len(failed.Tasks) != 1 || failed.Tasks[0].InfoHash != "h3" {
		t.Fatalf("unexpected failed tasks: %+v", failed.Tasks)
	}

	// 4. Refresh bypasses cache.
	w = doReq(http.MethodGet, "/api/v1/offline/tasks?status=all&refresh=1", "")
	if w.Code != 200 || pan.listCalls != 4 {
		t.Fatalf("expected refresh to reload 2 pages (total 4 calls), got status=%d calls=%d", w.Code, pan.listCalls)
	}

	// 5. Mutation (delete) invalidates cache AND removes pending rss_items so removed tasks reappear in search.
	_ = st.PutRSSItem(context.Background(), &store.RSSItem{
		ID: "ri-del-1", SubscriptionID: "manual", InfoHash: "h3", Title: "Failed/Stalled", Status: "downloading",
	})
	_ = st.PutRSSItem(context.Background(), &store.RSSItem{
		ID: "ri-org-1", SubscriptionID: "manual", InfoHash: "h2", Title: "Organized Movie", Status: "organized",
	})
	w = doReq(http.MethodDelete, "/api/v1/offline/tasks", `{"hashes":["h3","h2"]}`)
	if w.Code != 200 {
		t.Fatalf("delete failed: %d %s", w.Code, w.Body.String())
	}
	seenAfter, _ := st.RSSSeenHashes(context.Background(), "")
	if _, stillPending := seenAfter["h3"]; stillPending {
		t.Fatalf("expected deleted downloading hash h3 removed from RSSSeenHashes, got %v", seenAfter)
	}
	if seenAfter["h2"] != "organized" {
		t.Fatalf("expected organized hash h2 preserved in RSSSeenHashes, got %v", seenAfter)
	}
	w = doReq(http.MethodGet, "/api/v1/offline/tasks?status=all", "")
	if w.Code != 200 || pan.listCalls != 6 {
		t.Fatalf("expected delete to invalidate cache (total 6 calls), got status=%d calls=%d", w.Code, pan.listCalls)
	}

	// 6. Invalid status rejected with 400.
	w = doReq(http.MethodGet, "/api/v1/offline/tasks?status=bogus", "")
	if w.Code != 400 {
		t.Fatalf("expected 400 for invalid status, got %d", w.Code)
	}
}
