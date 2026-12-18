package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/subtitles"
)

func TestSubtitleAdminAPI(t *testing.T) {
	const password = "fixture-password"
	a, err := NewAuth("admin", password, []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	hash := a.PasswordHash()
	a.SetUserLookup(func(user string) (AuthUser, error) {
		return AuthUser{Username: user, Role: user, PasswordHash: hash, Enabled: true}, nil
	})
	login := func(user string) (*http.Cookie, string) {
		w := httptest.NewRecorder()
		tok, err := a.Login(w, user, password)
		if err != nil {
			t.Fatal(err)
		}
		return w.Result().Cookies()[0], tok
	}
	admin, csrf := login("admin")
	viewer, vtoken := login("viewer")
	st := subTestStore(t)
	jobs := organize.NewService(st, nil, nil, nil, organize.DirectoryConfig{LibraryCID: "root", STRMPath: t.TempDir()})
	m := subtitles.New(jobs, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)
	api := &Server{Store: st, Auth: a, Jobs: jobs, Subtitles: m}
	h := api.Handler()
	req := func(method, path, body string, cookie *http.Cookie, token string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/subtitles"+path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		r.Header.Set("X-CSRF-Token", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s => %d: %s", method, path, w.Code, w.Body.String())
		}
		if method == "GET" && want == 200 && (w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), "summary")) {
			t.Error("invalid view")
		}
	}
	req("GET", "", "", nil, "", 401)
	req("GET", "", "", viewer, vtoken, 403)
	req("GET", "?q=title&status=empty&page=1&size=15", "", admin, csrf, 200)
	for _, q := range []string{"?status=bad", "?size=invalid", "?page=0", "?size=101"} {
		req("GET", q, "", admin, csrf, 400)
	}
	req("PUT", "/settings", "{}", admin, "", 403)
	req("PUT", "/settings", "{}", admin, csrf, 400)
	req("PUT", "/settings", `{"formats":["exe"]}`, admin, csrf, 400)
	req("PUT", "/settings", `{"formats":["srt"],"auto":true,"detect":true,"utf8":true,"refresh":false}`, admin, csrf, 200)
	req("POST", "/sync", `{"scope":"all"}`, viewer, vtoken, 403)
	req("POST", "/sync", `{"scope":"all"}`, admin, "", 403)
	req("POST", "/sync", `{"scope":"item","remote_id":"missing"}`, admin, csrf, 400)
	req("POST", "/sync", `{"scope":"all"}`, admin, csrf, 202)
	req("POST", "/stop", "{}", admin, csrf, 200)
	api.MigrationReadOnly = true
	req("POST", "/sync", `{"scope":"all"}`, admin, csrf, 409)
	req("GET", "", "", admin, csrf, 200)
}
