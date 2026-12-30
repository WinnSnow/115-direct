package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/tvbox"
)

func TestTVBoxAdminAPIAndGateway(t *testing.T) {
	st := newFileTestStore(t)
	auth, err := NewAuth("admin", "test-password", []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	auth.SetUserLookup(func(username string) (AuthUser, error) {
		return AuthUser{Username: username, PasswordHash: auth.PasswordHash(), Role: username, Enabled: true}, nil
	})
	svc, err := tvbox.New(st, "http://gateway.test")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st, Auth: auth, TVBox: svc}
	h := s.Handler()
	cookies := map[string]*http.Cookie{}
	tokens := map[string]string{}
	for _, role := range []string{"admin", "operator", "viewer"} {
		w := httptest.NewRecorder()
		token, err := auth.Login(w, role, "test-password")
		if err != nil {
			t.Fatal(err)
		}
		tokens[role] = token
		cookies[role] = w.Result().Cookies()[0]
	}
	api := func(role, method, path, body string, code int, confirm ...string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		if role != "" {
			r.AddCookie(cookies[role])
			r.Header.Set("X-CSRF-Token", tokens[role])
		}
		if len(confirm) == 1 {
			r.Header.Set("X-MOV-Confirm-Empty", confirm[0])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s %s as %s: got %d want %d: %s", method, path, role, w.Code, code, w.Body.String())
		}
		return w
	}
	for _, path := range []string{"tvbox", "tvbox/links", "tvbox/last-request", "tvbox/qr/config.json", "tvbox/qr/manifest.json", "tvbox/channels/demo/lines"} {
		api("", "GET", path, "", 401)
		api("viewer", "GET", path, "", 403)
		api("operator", "GET", path, "", 403)
	}
	api("admin", "GET", "settings/tvbox", "", 404)
	api("admin", "GET", "tvbox/qr/manifest.json", "", 404)
	api("", "POST", "tvbox/mov/token", "", 401)
	api("operator", "POST", "tvbox/mov/token", "", 403)
	api("viewer", "POST", "tvbox/mov/token", "", 403)
	api("admin", "POST", "tvbox/mov/token", "", 400)
	api("operator", "POST", "tvbox/sources", "{}", 403)
	old := tokens["admin"]
	tokens["admin"] = ""
	api("admin", "POST", "tvbox/token", "", 403)
	api("admin", "POST", "tvbox/mov/token", "", 403)
	tokens["admin"] = old
	s.MigrationReadOnly = true
	api("admin", "PUT", "tvbox/settings", "{}", 409)
	api("admin", "POST", "tvbox/mov/token", "", 409)
	api("admin", "GET", "tvbox", "", 200)
	s.MigrationReadOnly = false
	api("admin", "PUT", "tvbox/settings", `{"enabled":true,"base_url":"http://gateway.test:9096","refresh_hours":6,"token":"tiny"}`, 400)
	api("admin", "PUT", "tvbox/settings", `{"enabled":true,"base_url":"http://gateway.test:9096","refresh_hours":6}`, 200)
	api("admin", "POST", "tvbox/sources", `{"url":"file:///etc/hosts"}`, 400)
	api("admin", "POST", "tvbox/sources", `{"name":"测试","content":"新闻,#genre#\n一台,https://tv.test/live"}`, 200)
	links := api("admin", "GET", "tvbox/links", "", 200)
	var linkMap map[string]string
	if err = json.Unmarshal(links.Body.Bytes(), &linkMap); err != nil || linkMap["config.json"] == "" || !strings.Contains(links.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("invalid client links: %v", err)
	}
	token := strings.Split(linkMap["config.json"], "?token=")[1]
	summary := api("admin", "GET", "tvbox", "", 200)
	if strings.Contains(summary.Body.String(), token) || strings.Contains(summary.Body.String(), "https://tv.test/live") {
		t.Fatal("overview exposed token or video URL")
	}
	png := api("admin", "GET", "tvbox/qr/config.json", "", 200)
	if png.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(png.Body.String(), "\x89PNG") {
		t.Fatal("QR not a locally rendered PNG")
	}
	restored, err := tvbox.New(st, "")
	if err != nil || restored.Links()["live.txt"] != linkMap["live.txt"] {
		t.Fatalf("encrypted storage reload: %v", err)
	}
	api("admin", "POST", "tvbox/token", "", 200)
	if svc.Links()["live.txt"] == linkMap["live.txt"] {
		t.Fatal("token did not change")
	}
	api("admin", "DELETE", "tvbox/sources/"+svc.View().Sources[0].ID, "", 200)
	api("admin", "GET", "tvbox/qr/config.json", "", 404)

	api("admin", "PUT", "tvbox/settings", `{"enabled":true,"base_url":"http://gateway.test:9096","mov":{"enabled":true}}`, 400)
	api("admin", "PUT", "tvbox/settings", `{"enabled":true,"base_url":"https://gateway.test","mov":{"enabled":true,"policy":{"maxAttempts":0}}}`, 400)
	api("admin", "PUT", "tvbox/settings", `{"enabled":true,"base_url":"https://gateway.test","mov":{"enabled":true,"extra":false}}`, 400)
	api("admin", "PUT", "tvbox/settings", `{"enabled":true,"base_url":"https://gateway.test","mov":{"enabled":true,"policy":{"autoSwitch":false}}}`, 200)
	if p := svc.View().Settings.MOV.Policy; p.AutoSwitch || p.SearchParallelism != 4 || p.MaxAttempts != 3 {
		t.Fatal("omitted policy fields overrode explicit false")
	}
	api("admin", "PUT", "tvbox/settings", `{"enabled":true,"base_url":"http://gateway.test:9096","mov":{"enabled":true,"base_url":"https://mov.test","name":"测试"}}`, 200)
	api("admin", "POST", "tvbox/sources", `{"name":"示例","content":"频道,https://tv.test/live"}`, 200)
	links = api("admin", "GET", "tvbox/links", "", 200)
	var combined map[string]string
	if json.Unmarshal(links.Body.Bytes(), &combined) != nil || !strings.HasPrefix(combined["manifest.json"], "https://mov.test/tvbox/manifest.json?token=") || !strings.HasPrefix(combined["live.m3u"], "http://gateway.test:9096/") {
		t.Fatal("independent HTTPS origin missing or altered legacy HTTP link")
	}
	mov := strings.Split(combined["manifest.json"], "?token=")[1]
	summary = api("admin", "GET", "tvbox", "", 200)
	if mov == "" || strings.Contains(summary.Body.String(), mov) || strings.Contains(summary.Body.String(), "tv.test/live") || !strings.Contains(summary.Body.String(), svc.View().MOV.Revision) {
		t.Fatal("missing MOV stats or secret leak")
	}
	png = api("admin", "GET", "tvbox/qr/manifest.json", "", 200)
	if png.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(png.Body.String(), "\x89PNG") || !strings.Contains(png.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("MOV QR not a local private PNG")
	}
	restored, err = tvbox.New(st, "")
	if err != nil || restored.Links()["manifest.json"] != combined["manifest.json"] || restored.View().MOV.Revision != svc.View().MOV.Revision {
		t.Fatal("MOV encrypted storage round trip")
	}
	api("admin", "POST", "tvbox/mov/token", "", 200)
	if svc.Links()["manifest.json"] == combined["manifest.json"] || svc.Links()["live.m3u"] != combined["live.m3u"] {
		t.Fatal("incorrect token rotation scope")
	}
	path := "tvbox/sources/" + svc.View().Sources[0].ID
	blocked := api("admin", "DELETE", path, "", 409)
	if !strings.Contains(blocked.Body.String(), "mov_confirm_empty") || svc.View().MOV.Lines != 1 {
		t.Fatal("deletion was not conditional")
	}
	api("admin", "DELETE", path, "", 409, "stale")
	api("admin", "DELETE", path, "", 200, svc.View().MOV.Revision)
	if svc.View().MOV.Lines != 0 || len(svc.Links()) != 1 {
		t.Fatal("explicit empty catalog lost the binding")
	}
	api("admin", "GET", "tvbox/qr/manifest.json", "", 200)

	t.Run("MOV VOD review belongs to an authenticated admin", func(t *testing.T) {
		const config = `{"sites":[
			{"key":"vod-test","name":"直连","type":1,"api":"https://vod.example.org/api.php/provide/vod/","searchable":1,"changeable":0},
			{"key":"plugin","name":"插件","type":3,"api":"csp_Unknown","ext":"private-input"}
		]}`
		body, err := json.Marshal(map[string]string{"content": config})
		if err != nil {
			t.Fatal(err)
		}
		api("admin", "POST", "tvbox/sources", string(body), 200)
		path := "tvbox/sources/" + svc.View().Sources[0].ID
		inspect := path + "/inspection"
		api("", "GET", inspect, "", 401)
		api("viewer", "GET", inspect, "", 403)
		api("operator", "GET", inspect, "", 403)
		check := api("admin", "GET", inspect, "", 200)
		var rows []tvbox.Inspection
		if json.Unmarshal(check.Body.Bytes(), &rows) != nil || len(rows) != 2 ||
			rows[0].MOVVOD == nil || rows[0].MOVVOD.Status != "pending" || rows[0].MOVVOD.ReviewID == "" ||
			rows[0].MOVVOD.Host != "vod.example.org" || rows[1].MOVVOD == nil || rows[1].MOVVOD.Status != "csp" ||
			rows[1].MOVVOD.ReviewID != "" || !strings.Contains(check.Header().Get("Cache-Control"), "no-store") {
			t.Fatal("missing admin review or exposed an unverified site")
		}
		if strings.Contains(check.Body.String(), "/api.php/") || strings.Contains(check.Body.String(), "private-input") ||
			strings.Contains(check.Body.String(), "csp_Unknown") {
			t.Fatal("raw site data in inspection")
		}
		start, link := svc.View().MOV.Revision, svc.Links()["manifest.json"]
		plugin := rows[1].MOVVOD.Type3
		if rows[0].MOVVOD.Type3 != nil || plugin == nil || plugin.Kind != "text" ||
			!plugin.Searchable || !plugin.Changeable || len(plugin.ContextID) != 24 {
			t.Fatal("missing Type 3 declarations or context")
		}
		manual := `{"site_reviews":{"` + rows[1].ID + `":"pass"},"site_review_contexts":{"` + rows[1].ID + `":"` + plugin.ContextID + `"}}`
		api("", "PUT", path, manual, 401)
		api("viewer", "PUT", path, manual, 403)
		api("operator", "PUT", path, manual, 403)
		api("admin", "PUT", path, strings.Replace(manual, plugin.ContextID, "stale", 1), 400)
		if strings.Contains(api("admin", "GET", inspect, "", 200).Body.String(), `"manual":"pass"`) {
			t.Fatal("rejected Type 3 edit applied")
		}
		manualResult := api("admin", "PUT", path, manual, 200)
		if strings.Contains(manualResult.Body.String(), plugin.ContextID) ||
			!strings.Contains(api("admin", "GET", inspect, "", 200).Body.String(), `"manual":"pass"`) ||
			svc.View().MOV.Revision != start || svc.View().MOV.Unsupported != 2 {
			t.Fatal("manual Type 3 evidence changed publication or was not saved")
		}
		id, stamp := rows[0].ID, rows[0].MOVVOD.ReviewID
		edit := `{"mov_vod_reviews":{"` + id + `":{"review_id":"` + stamp + `","approved":true}}}`
		api("", "PUT", path, edit, 401)
		api("operator", "PUT", path, edit, 403)
		api("viewer", "PUT", path, edit, 403)
		csrf := tokens["admin"]
		tokens["admin"] = ""
		api("admin", "PUT", path, edit, 403)
		tokens["admin"] = csrf
		s.MigrationReadOnly = true
		api("admin", "PUT", path, edit, 409)
		s.MigrationReadOnly = false
		for _, invalid := range []string{
			strings.Replace(edit, stamp, "expired", 1),
			strings.Replace(edit, id, rows[1].ID, 1),
			strings.Replace(edit, "true", "null", 1),
			strings.Replace(edit, "true", `true,"apiUrl":"injected"`, 1),
			strings.Replace(edit, "true", `true,"adapter":"untrusted"`, 1),
		} {
			api("admin", "PUT", path, invalid, 400)
		}
		if svc.View().MOV.Revision != start || svc.View().MOV.Unsupported != 2 {
			t.Fatal("rejected change affected MOV")
		}
		saved := api("admin", "PUT", path, edit, 200)
		if strings.Contains(saved.Body.String(), stamp) || strings.Contains(saved.Body.String(), "example.org") ||
			svc.View().MOV.Unsupported != 1 || svc.View().MOV.Revision == start {
			t.Fatal("review was not isolated to the selected station")
		}
		reloaded, err := tvbox.New(st, "")
		if err != nil || reloaded.View().MOV.Revision != svc.View().MOV.Revision ||
			reloaded.View().MOV.Unsupported != 1 || reloaded.Links()["manifest.json"] != link {
			t.Fatal("review did not survive encrypted persistence")
		}
		api("admin", "PUT", path, strings.Replace(edit, "true", "false", 1), 200)
		if svc.View().MOV.Revision != start || svc.View().MOV.Unsupported != 2 {
			t.Fatal("revocation did not restore initial state")
		}
		api("admin", "DELETE", path, "", 200, start)
	})

	t.Run("MOV same-channel list association", func(t *testing.T) {
		const config = `{"lives":[
		 {"name":"A","groups":[{"name":"Main","channels":[{"name":"One","tvgId":"tv1","url":"https://live.invalid/signed?q=123"}]}]},
		 {"name":"B","groups":[{"name":"Extra","channels":[{"name":"One","url":"https://live.invalid/backup","ua":"private-agent"}]}]}
		]}`
		body, err := json.Marshal(map[string]string{"content": config})
		if err != nil {
			t.Fatal(err)
		}
		api("admin", "POST", "tvbox/sources", string(body), 200)
		source := "tvbox/sources/" + svc.View().Sources[0].ID
		check := api("admin", "GET", source+"/inspection", "", 200)
		var rows []tvbox.Inspection
		if json.Unmarshal(check.Body.Bytes(), &rows) != nil || len(rows) != 2 || svc.View().MOV.Lines != 2 {
			t.Fatal("expected two original entries")
		}
		baseline, links := svc.View().MOV.Revision, svc.Links()
		pair := tvbox.MOVLivePair{LeftListID: rows[0].ListID, LeftGroup: rows[0].Group,
			RightListID: rows[1].ListID, RightGroup: rows[1].Group}
		data, err := json.Marshal(map[string][]tvbox.MOVLivePair{"mov_live_pairs": {pair}})
		if err != nil {
			t.Fatal(err)
		}
		api("", "PUT", source, string(data), 401)
		api("operator", "PUT", source, string(data), 403)
		api("viewer", "PUT", source, string(data), 403)
		csrf := tokens["admin"]
		tokens["admin"] = ""
		api("admin", "PUT", source, string(data), 403)
		tokens["admin"] = csrf
		api("admin", "PUT", source, `{"mov_live_pairs":[{"url":"https://live.invalid/other"}]}`, 400)
		api("admin", "PUT", source, strings.Replace(string(data), pair.LeftListID, "stale", 1), 400)
		if svc.View().MOV.Revision != baseline {
			t.Fatal("rejected edit affected published state")
		}
		saved := api("admin", "PUT", source, string(data), 200)
		for _, r := range []*httptest.ResponseRecorder{check, saved} {
			if strings.Contains(r.Body.String(), "live.invalid") || strings.Contains(r.Body.String(), "private-agent") {
				t.Fatal("admin metadata exposed actual line or headers")
			}
		}
		if !strings.Contains(saved.Body.String(), "mov_live_pairs") || svc.View().MOV.Lines != 4 || svc.View().MOV.Revision == baseline {
			t.Fatal("association not applied")
		}
		reloaded, err := tvbox.New(st, "")
		if err != nil || reloaded.View().MOV.Revision != svc.View().MOV.Revision ||
			reloaded.Links()["manifest.json"] != links["manifest.json"] || reloaded.Links()["live.m3u"] != links["live.m3u"] {
			t.Fatal("association did not survive encrypted store roundtrip or changed link")
		}
		api("admin", "PUT", source, `{"enabled":true}`, 200)
		if svc.View().MOV.Lines != 4 {
			t.Fatal("legacy client cleared association")
		}
		api("admin", "PUT", source, `{"mov_live_pairs":[]}`, 200)
		if svc.View().MOV.Revision != baseline {
			t.Fatal("explicit clear failed to restore original response")
		}
	})
}
