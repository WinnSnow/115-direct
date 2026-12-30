package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/rsssub"
)

func TestRSSSearchAndSubscriptionEndpoints(t *testing.T) {
	st := subTestStore(t)
	auth, err := NewAuth("admin", "secret-pass", []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	feedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		if r.URL.Path == "/protected" {
			if r.URL.Query().Get("jackett_apikey") != "dedicated-fixture" {
				t.Error("masked address was sent upstream")
			}
			_, _ = w.Write([]byte("<rss><channel/></rss>"))
			return
		}
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Mock</title>
  <item>
    <title>[GM-Team][国漫][沧元图 第3季][2026][37][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:7b03cf96e7ac4d5b2f3dcd72bb346a9c15cc6756" type="application/x-bittorrent" />
    <pubDate>Fri, 04 Dec 2026 15:17:00 +0000</pubDate>
  </item>
</channel></rss>`))
	}))
	defer feedSrv.Close()

	jobs := organize.NewService(st, nil, nil, []byte("01234567890123456789012345678901"), organize.DirectoryConfig{})
	rssSvc := rsssub.NewService(st, nil, jobs, feedSrv.Client())
	srv := &Server{Store: st, Jobs: jobs, RSS: rssSvc, Auth: auth}
	h := srv.Handler()

	// Login as admin.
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

	// 1. Built-in sources
	w := doReq(http.MethodGet, "/api/v1/rss/sources", "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("mikan")) || !bytes.Contains(w.Body.Bytes(), []byte("bt4g")) {
		t.Fatalf("sources failed: %d %s", w.Code, w.Body.String())
	}

	// 2. Aggregated search with custom feed
	searchPayload, _ := json.Marshal(map[string]any{
		"query":          "沧元图",
		"sources":        []string{},
		"custom_url":     feedSrv.URL,
		"min_resolution": 2160,
		"groups":         []string{"GM-Team"},
		"exclude_batch":  true,
	})
	w = doReq(http.MethodPost, "/api/v1/rss/search", string(searchPayload))
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("S03E37")) {
		t.Fatalf("search failed: %d %s", w.Code, w.Body.String())
	}

	// 3. Create RSS subscription (skip_existing)
	createPayload, _ := json.Marshal(map[string]any{
		"name":             "沧元图 S03 4K",
		"query":            "沧元图",
		"sources":          []string{},
		"custom_url":       feedSrv.URL,
		"min_resolution":   2160,
		"groups":           []string{"GM-Team"},
		"interval_minutes": 60,
		"seed_mode":        "skip_existing",
	})
	w = doReq(http.MethodPost, "/api/v1/rss/subscriptions", string(createPayload))
	if w.Code != 201 {
		t.Fatalf("create rss sub failed: %d %s", w.Code, w.Body.String())
	}
	var created struct {
		Item struct {
			ID string `json:"id"`
		} `json:"item"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	if created.Item.ID == "" {
		t.Fatalf("missing rss sub id: %s", w.Body.String())
	}

	// 4. List subscriptions & tracked history items
	w = doReq(http.MethodGet, "/api/v1/rss/subscriptions", "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(created.Item.ID)) {
		t.Fatalf("list rss subs failed: %d %s", w.Code, w.Body.String())
	}
	w = doReq(http.MethodGet, "/api/v1/rss/subscriptions/"+created.Item.ID+"/items", "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("7b03cf96e7ac4d5b2f3dcd72bb346a9c15cc6756")) {
		t.Fatalf("list rss items failed: %d %s", w.Code, w.Body.String())
	}

	// 5. Update & Delete
	w = doReq(http.MethodPut, "/api/v1/rss/subscriptions/"+created.Item.ID, `{"enabled":false,"interval_minutes":120}`)
	if w.Code != 200 {
		t.Fatalf("update rss sub failed: %d %s", w.Code, w.Body.String())
	}
	// The source picker sends only the source fields, never a reconstructed subscription.
	before, err := st.GetRSSSubscription(t.Context(), created.Item.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, sources := range [][]string{{"tg", "rss:jackett"}, {}} {
		body, _ := json.Marshal(map[string]any{"sources_set": true, "sources": sources})
		w = doReq(http.MethodPut, "/api/v1/rss/subscriptions/"+created.Item.ID, string(body))
		if w.Code != 200 {
			t.Fatalf("update sources: %d %s", w.Code, w.Body.String())
		}
		after, err := st.GetRSSSubscription(t.Context(), created.Item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(after.Sources, sources) || after.Enabled || after.IntervalMinutes != 120 ||
			after.MinResolution != 2160 || after.CustomURL != feedSrv.URL || !slices.Equal(after.Groups, before.Groups) ||
			after.LastStatus != before.LastStatus || after.LastCheckedAt == nil || !after.LastCheckedAt.Equal(*before.LastCheckedAt) {
			t.Fatalf("source-only update changed other settings or progress: %+v", after)
		}
	}
	w = doReq(http.MethodDelete, "/api/v1/rss/subscriptions/"+created.Item.ID, `{}`)
	if w.Code != 200 {
		t.Fatalf("delete rss sub failed: %d %s", w.Code, w.Body.String())
	}

	// 6. Save persistent custom RSS feed with passkey, verify masking + AllSources + check endpoint
	cfgPayload, _ := json.Marshal(map[string]any{
		"pansou_enabled": false,
		"tg_channels":    []string{},
		"custom_feeds": []map[string]any{{
			"name":            "PTTime 4K",
			"url":             feedSrv.URL + "/torrentrss.php?rows=50&passkey=SUPER_SECRET_123456",
			"enabled":         true,
			"default_enabled": true,
			"strip_trackers":  true,
		}},
	})
	w = doReq(http.MethodPut, "/api/v1/rss/config", string(cfgPayload))
	if w.Code != 200 || bytes.Contains(w.Body.Bytes(), []byte("SUPER_SECRET_123456")) || !bytes.Contains(w.Body.Bytes(), []byte("passkey=********")) {
		t.Fatalf("save custom feed config failed or leaked secret: %d %s", w.Code, w.Body.String())
	}
	var savedCfg struct {
		CustomFeeds []struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		} `json:"custom_feeds"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &savedCfg)
	if len(savedCfg.CustomFeeds) != 1 || savedCfg.CustomFeeds[0].ID == "" {
		t.Fatalf("expected 1 saved custom feed, got %s", w.Body.String())
	}

	w = doReq(http.MethodGet, "/api/v1/rss/sources", "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("rss:"+savedCfg.CustomFeeds[0].ID)) || bytes.Contains(w.Body.Bytes(), []byte("SUPER_SECRET_123456")) {
		t.Fatalf("sources did not include persistent feed or leaked secret: %d %s", w.Code, w.Body.String())
	}

	chkPayload, _ := json.Marshal(map[string]any{
		"id":             savedCfg.CustomFeeds[0].ID,
		"url":            savedCfg.CustomFeeds[0].URL,
		"strip_trackers": true,
	})
	w = doReq(http.MethodPost, "/api/v1/rss/custom-feed/check", string(chkPayload))
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"ok":true`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"count":1`)) || bytes.Contains(w.Body.Bytes(), []byte("SUPER_SECRET_123456")) {
		t.Fatalf("check custom feed failed: %d %s", w.Code, w.Body.String())
	}

	// 7. Dedicated subscription URLs must also stay private across nested
	// summaries, edit/test searches and subsequent background checks.
	const subs = "/api/v1/rss/subscriptions"
	rawURL := feedSrv.URL + "/protected?jackett_apikey=dedicated-fixture&path=opaque-fixture"
	masked, _ := rsssub.MaskRSSURL(rawURL)
	checkResponse := func(method, path string, body any, want int) []byte {
		t.Helper()
		payload, _ := json.Marshal(body)
		w := doReq(method, path, string(payload))
		if w.Code != want || bytes.Contains(w.Body.Bytes(), []byte("fixture")) {
			t.Fatalf("%s %s: unexpected status %d or exposed a private parameter", method, path, w.Code)
		}
		if method == http.MethodGet && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: progress must not be cached by a shared proxy", path)
		}
		return w.Body.Bytes()
	}
	body := checkResponse(http.MethodPost, subs, map[string]string{"custom_url": rawURL}, 201)
	var protected struct {
		Item struct {
			ID        string `json:"id"`
			CustomURL string `json:"custom_url"`
		} `json:"item"`
	}
	if json.Unmarshal(body, &protected) != nil || protected.Item.ID == "" || protected.Item.CustomURL != masked {
		t.Fatal("expected a masked dedicated RSS URL")
	}
	itemPath := subs + "/" + protected.Item.ID
	checkResponse(http.MethodGet, subs, nil, 200)
	snapshot := checkResponse(http.MethodGet, subs+"?view=local", nil, 200)
	if !bytes.Contains(snapshot, []byte(`"refresh_needed":false`)) {
		t.Fatal("idle local subscriptions should not trigger a live refresh")
	}
	checkResponse(http.MethodPut, itemPath, map[string]string{"custom_url": masked}, 200)
	checkResponse(http.MethodPost, "/api/v1/rss/search", map[string]string{"subscription_id": protected.Item.ID, "custom_url": masked}, 200)
	checkResponse(http.MethodPost, "/api/v1/rss/search", map[string]string{"subscription_id": protected.Item.ID, "custom_url": masked + "&changed=1"}, 400)
	checkResponse(http.MethodPost, itemPath+"/check", nil, 200)
	checkResponse(http.MethodPost, itemPath+"/backfill", nil, 200)
	if saved, err := st.GetRSSSubscription(t.Context(), protected.Item.ID); err != nil || saved.CustomURL != rawURL {
		t.Fatal("round-tripping the masked subscription changed the real upstream URL")
	}
}
