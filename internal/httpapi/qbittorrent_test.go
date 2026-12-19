package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/qbit"
	"github.com/local/115-direct/internal/rsssub"
)

func TestQBEndpointsAndRSSDirectSubmit(t *testing.T) {
	st := subTestStore(t)
	auth, err := NewAuth("admin", "secret-pass", []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}

	var gotTags []string
	var gotTorrents int
	qbMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "QBT_SID_8070", Value: "ok", Path: "/"})
			w.WriteHeader(http.StatusNoContent)
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v5.3.1"))
		case "/api/v2/torrents/createTags", "/api/v2/torrents/createCategory":
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/add":
			_ = r.ParseMultipartForm(4 << 20)
			gotTags = append(gotTags, r.FormValue("tags"))
			gotTorrents++
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/addTags":
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/info":
			_, _ = w.Write([]byte("[]"))
		case "/api/v2/torrents/delete":
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qbMock.Close()

	jobs := organize.NewService(st, nil, nil, []byte("01234567890123456789012345678901"), organize.DirectoryConfig{InboxCID: "inbox-1"})
	qbSvc := qbit.NewService(st, nil, jobs)
	rssSvc := rsssub.NewService(st, nil, jobs, qbMock.Client())
	rssSvc.QB = qbSvc
	srv := &Server{Store: st, Jobs: jobs, RSS: rssSvc, QB: qbSvc, Auth: auth}
	h := srv.Handler()

	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/session/login", bytes.NewBufferString(`{"username":"admin","password":"secret-pass"}`))
	loginRes := httptest.NewRecorder()
	h.ServeHTTP(loginRes, loginReq)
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

	// 1. Save qB config -> password encrypted & masked in response
	cfgBody, _ := json.Marshal(map[string]any{
		"enabled":                true,
		"url":                    qbMock.URL,
		"username":               "admin",
		"password":               "super-secret-pw",
		"tag":                    "115-direct",
		"category":               "115-direct",
		"remote_download_dir":    "/downloads",
		"local_download_dir":     t.TempDir(),
		"auto_upload":            true,
		"cleanup_after_hours":    72,
		"fallback_from_115":      true,
		"fallback_after_minutes": 3,
	})
	w := doReq(http.MethodPut, "/api/v1/qb/config", string(cfgBody))
	if w.Code != 200 || bytes.Contains(w.Body.Bytes(), []byte("super-secret-pw")) || !bytes.Contains(w.Body.Bytes(), []byte(`"has_password":true`)) {
		t.Fatalf("save qb config failed or leaked secret: %d %s", w.Code, w.Body.String())
	}

	// 2. Test connection
	w = doReq(http.MethodPost, "/api/v1/qb/test", `{}`)
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"ok":true`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"v5.3.1"`)) {
		t.Fatalf("qb test failed: %d %s", w.Code, w.Body.String())
	}

	// 3a. Guardrail: custom PT source (rss:*) without cached .torrent URL MUST refuse trackerless magnet (prevents metaDL hang).
	w = doReq(http.MethodPost, "/api/v1/rss/qb", `{
		"items":[{
			"title":"Tulsa King S04E09 2160p",
			"info_hash":"1cde9bd50fcdb11646149bef9a326b5cde5866fc",
			"magnet":"magnet:?xt=urn:btih:1cde9bd50fcdb11646149bef9a326b5cde5866fc",
			"source":"rss:feed-914a1809"
		}]
	}`)
	if w.Code != 400 {
		t.Fatalf("expected 400 refusal for trackerless PT magnet, got %d %s", w.Code, w.Body.String())
	}

	// 3b. Submit via /api/v1/rss/qb with public magnet -> tagged 115-direct
	w = doReq(http.MethodPost, "/api/v1/rss/qb", `{
		"items":[{
			"title":"Tulsa King S04E09 2160p",
			"info_hash":"1cde9bd50fcdb11646149bef9a326b5cde5866fc",
			"magnet":"magnet:?xt=urn:btih:1cde9bd50fcdb11646149bef9a326b5cde5866fc",
			"source":"bt4g"
		}]
	}`)
	if w.Code != 200 || gotTorrents != 1 || len(gotTags) != 1 || gotTags[0] != "115-direct" {
		t.Fatalf("rss qb submit failed: %d %s gotTorrents=%d gotTags=%v", w.Code, w.Body.String(), gotTorrents, gotTags)
	}

	// 4. List qB tasks shows 1 downloading task with tag 115-direct
	w = doReq(http.MethodGet, "/api/v1/qb/tasks?status=downloading", "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("1cde9bd50fcdb11646149bef9a326b5cde5866fc")) || !bytes.Contains(w.Body.Bytes(), []byte(`"tag":"115-direct"`)) {
		t.Fatalf("list qb tasks failed: %d %s", w.Code, w.Body.String())
	}
}
