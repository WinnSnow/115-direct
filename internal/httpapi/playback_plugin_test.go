package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/jellyfin"
)

func TestPlaybackPluginAdminAPI(t *testing.T) {
	const base = "/api/v1/jellyfin/playback-plugin"
	const item = "/items/0123456789abcdef0123456789abcdef"
	const password = "fixture-password"
	auth, err := NewAuth("admin", password, []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	hash := auth.PasswordHash()
	auth.SetUserLookup(func(name string) (AuthUser, error) {
		return AuthUser{Username: name, Role: name, PasswordHash: hash, Enabled: true}, nil
	})
	login := func(user string) (*http.Cookie, string) {
		w := httptest.NewRecorder()
		csrf, err := auth.Login(w, user, password)
		if err != nil {
			t.Fatal(err)
		}
		return w.Result().Cookies()[0], csrf
	}
	admin, csrf := login("admin")
	viewer, viewToken := login("viewer")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/DirectPlayback/Status":
			w.WriteHeader(401)
			fmt.Fprint(w, "upstream-private-data")
		case "/DirectPlayback/Items/0123456789abcdef0123456789abcdef/Probe":
			fmt.Fprint(w, `{"ok":true,"state":"refreshed"}`)
		case "/DirectPlayback/Items/0123456789abcdef0123456789abcdef/Clear":
			w.WriteHeader(http.StatusNotFound)
		case "/System/Info":
			fmt.Fprint(w, `{"Id":"abc"}`)
		case "/DirectPlayback/Connectivity":
			fmt.Fprint(w, `{"gateways":[{"ok":true}]}`)
		default:
			t.Error("unexpected call to Jellyfin")
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	client := jellyfin.NewClient(func(context.Context) (jellyfin.Config, error) {
		return jellyfin.Config{URL: upstream.URL, APIKey: "upstream-private-data"}, nil
	})
	server := &Server{Auth: auth, Store: subTestStore(t), Jellyfin: client}
	handler := server.Handler()
	request := func(method, path, body string, cookie *http.Cookie, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, base+path, strings.NewReader(body))
		if cookie != nil {
			req.AddCookie(cookie)
		}
		req.Header.Set("X-CSRF-Token", token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want || strings.Contains(w.Body.String(), "upstream-private-data") {
			t.Fatalf("%s %s got %d want %d, response size %d", method, path, w.Code, want, w.Body.Len())
		}
		return w
	}
	request("GET", "", "", nil, "", 401)
	request("GET", "", "", viewer, viewToken, 403)
	request("POST", item+"/probe", "", admin, "", 403)
	request("POST", item+"/clear", "", viewer, viewToken, 403)
	request("PUT", "/settings", "{}", admin, "", 403)
	request("POST", "/connectivity", "", admin, "", 403)
	for _, q := range []string{"?filter=unknown", "?page=0", "?size=101", "?page=invalid", "?q=" + strings.Repeat("a", 129)} {
		request("GET", q, "", admin, csrf, 400)
	}
	w := request("GET", "?filter=cooling&page=1&size=100", "", admin, csrf, 200)
	if !strings.Contains(w.Body.String(), "access_denied") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("status not sanitized or cacheable")
	}
	request("PUT", "/settings", `{"gateway_origins":["http://other.test"]}`, admin, csrf, 400)
	request("PUT", "/settings", `{}`, admin, csrf, 400)
	request("POST", "/items/invalid/probe", "", admin, csrf, 400)
	request("POST", item+"/probe", "", admin, csrf, 200)
	request("POST", item+"/clear", "", admin, csrf, 404)
	server.MigrationReadOnly = true
	request("POST", item+"/probe", "", admin, csrf, 409)
	request("POST", item+"/clear", "", admin, csrf, 409)
	request("PUT", "/settings", "{}", admin, csrf, 409)
	request("GET", "", "", admin, csrf, 200)
	request("POST", "/connectivity", "", admin, csrf, 200)
}
