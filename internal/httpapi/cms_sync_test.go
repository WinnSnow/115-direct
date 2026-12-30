package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/rsssub"
	"github.com/local/115-direct/internal/store"
)

func TestCMSSyncAdminAPI(t *testing.T) {
	auth, err := NewAuth("admin", "fixture-password", []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	hash := auth.PasswordHash()
	auth.SetUserLookup(func(name string) (AuthUser, error) {
		return AuthUser{Username: name, Role: name, PasswordHash: hash, Enabled: true}, nil
	})
	login := func(role string) (*http.Cookie, string) {
		w := httptest.NewRecorder()
		csrf, err := auth.Login(w, role, "fixture-password")
		if err != nil {
			t.Fatal(err)
		}
		return w.Result().Cookies()[0], csrf
	}
	admin, token := login("admin")
	operator, opToken := login("operator")
	st := subTestStore(t)
	svc := rsssub.NewService(st, nil, nil, nil)
	server := &Server{Store: st, RSS: svc, Auth: auth}
	h := server.Handler()
	ctx := t.Context()
	start := svc.ExternalConfig(ctx)
	if start.CMSEnabled || start.CMSAutoSyncEnabled {
		t.Fatal("CMS must be opt-in")
	}
	start.PanSouToken = "private-pan"
	start.CustomFeeds = []rsssub.CustomRSSFeed{{ID: "first", Name: "feed", URL: "https://rss.example.test/?passkey=private-feed", Enabled: true}}
	start.CMSEnabled = true
	start.CMSMode, start.CMSURL, start.CMSToken = "open_api", "https://cms.example.test", "private-cms"
	start.CMSJellyfinURL, start.CMSJellyfinAPIKey = "https://jf.example.test", "private-jf"
	if _, err = svc.SaveExternalConfig(ctx, start); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, cookie *http.Cookie, csrf string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/rss/cms/"+path, strings.NewReader(body))
		if cookie != nil {
			req.AddCookie(cookie)
		}
		req.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want || strings.Contains(w.Body.String(), "private-") {
			t.Fatalf("%s %s: got=%d want=%d, response size %d", method, path, w.Code, want, w.Body.Len())
		}
		if w.Code == 200 && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("sensitive state is cacheable")
		}
		return w.Body.String()
	}
	call("GET", "sync", "", nil, "", 401)
	call("GET", "sync", "", operator, opToken, 403)
	call("GET", "sync/legacy-qb", "", operator, opToken, 403)
	call("POST", "sync/legacy-qb", "{}", admin, "", 403)
	call("GET", "sync/legacy-qb", "", admin, token, 200)
	call("POST", "sync/legacy-qb", "{}", admin, token, 400)
	call("PUT", "config", "{}", operator, opToken, 403)
	call("PUT", "config", "{}", admin, "", 403)
	call("PUT", "config", "{}", admin, token, 400)
	const cfg = `{"cms_enabled":true,"cms_auto_sync_enabled":true,"cms_mode":"open_api","cms_url":"https://cms.example.test","cms_token":"********","cms_jellyfin_url":"https://jf.example.test","cms_jellyfin_api_key":"********","tg_channels":["unrelated"]}`
	result := call("PUT", "config", cfg, admin, token, 200)
	now := svc.ExternalConfig(ctx)
	if !strings.Contains(result, `"cms_auto_sync_enabled":true`) || !now.CMSEnabled || !now.CMSAutoSyncEnabled ||
		now.PanSouToken != start.PanSouToken || now.CMSToken != start.CMSToken || now.CMSJellyfinAPIKey != start.CMSJellyfinAPIKey ||
		len(now.CustomFeeds) != 1 || now.CustomFeeds[0].URL != start.CustomFeeds[0].URL || strings.Join(now.TGChannels, ",") != strings.Join(start.TGChannels, ",") {
		t.Fatal("CMS-only save affected other settings or masked credentials")
	}
	if !strings.Contains(call("GET", "sync", "", admin, token, 200), `"items":[]`) {
		t.Fatal("saving config created a task")
	}
	item := &store.CMSSyncTask{ID: "fixture", Title: "剧集 S01E01", Status: "submitted", Data: store.CMSSyncData{
		OriginalURL: "https://115cdn.com/s/private-link", ShareURL: "https://115cdn.com/s/private-link?password=private-code", RemoteIDs: []string{"private-id"},
	}}
	if err := st.RegisterCMSSync(ctx, item, "", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(call("GET", "sync", "", admin, token, 200), "剧集 S01E01") {
		t.Fatal("missing sync task")
	}
	call("POST", "sync/fixture/retry", "{}", admin, "", 403)
	call("POST", "sync/fixture/retry", "{}", operator, opToken, 403)
	call("POST", "sync/fixture/retry", "{}", admin, token, 409)
	call("POST", "sync/missing/retry", "{}", admin, token, 404)
	server.MigrationReadOnly = true
	call("POST", "sync/legacy-qb", "{}", admin, token, 409)
	call("POST", "sync/fixture/retry", "{}", admin, token, 409)
	call("PUT", "config", cfg, admin, token, 409)
	call("GET", "sync", "", admin, token, 200)
}
