package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const probeTestID = "0123456789abcdef0123456789abcdef"

func probeTestSettings() ProbeSettings {
	zero := 0
	return ProbeSettings{InitialProbeBytes: 5000000, InitialAnalyzeSeconds: 5, InitialTimeoutSeconds: 12,
		ExtendedProbeBytes: 20000000, ExtendedAnalyzeSeconds: 10, ExtendedTimeoutSeconds: 20,
		MetadataMaxAgeHours: 24, ProbeFailureCooldownSeconds: &zero}
}

func pluginTestServer(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Emby-Token") != "private-key" || !strings.Contains(r.Header.Get("Authorization"), "private-key") ||
			!strings.HasPrefix(r.URL.Path, "/jf/") || strings.Contains(r.RequestURI, "private-key") {
			t.Error("unexpected authentication or base path")
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return NewClient(func(context.Context) (Config, error) {
		return Config{URL: server.URL + "/jf/", APIKey: "private-key"}, nil
	})
}

func TestPlaybackPluginClient(t *testing.T) {
	ctx := context.Background()
	settings := probeTestSettings()
	const search = "电影 1 &filter=all / ?"
	client := pluginTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /jf/DirectPlayback/Status":
			q := r.URL.Query()
			if q.Get("q") != search || q.Get("page") != "2" || q.Get("size") != "15" || q.Get("filter") != "failed" || len(q["filter"]) != 1 {
				t.Error("unexpected status query")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"version": "0.2.0.0", "enabled": true, "today": ProbeToday{Probes: 2, Reuses: 4},
				"settings": settings, "media": ProbeMediaPage{Total: 1, Failed: 1, Items: []ProbeMedia{{ID: probeTestID, Reason: "no_streams_or_format", GatewayDNS: "TryAgain", RetryAfterSeconds: 35}}}, "unknown_field": "private-key"})
		case "PUT /jf/DirectPlayback/Settings":
			var received ProbeSettings
			if err := json.NewDecoder(r.Body).Decode(&received); err != nil || !received.Valid() || *received.ProbeFailureCooldownSeconds != 0 {
				t.Error("lost explicit zero cooldown")
			}
			_ = json.NewEncoder(w).Encode(received)
		case "POST /jf/DirectPlayback/Items/" + probeTestID + "/Clear":
			fmt.Fprint(w, `{"ok":true,"state":"cleared"}`)
		case "POST /jf/DirectPlayback/Items/" + probeTestID + "/Probe":
			fmt.Fprint(w, `{"ok":false,"state":"failed","reason":"timeout","retry_after_seconds":60}`)
		case "GET /jf/System/Info":
			fmt.Fprint(w, `{"Id":"test-system"}`)
		case "POST /jf/DirectPlayback/Connectivity":
			fmt.Fprint(w, `{"gateways":[{"ok":true,"http_status":200,"reason":"ok"},{"ok":false,"reason":"dns_failure"}]}`)
		default:
			t.Error("request outside the expected contract")
			w.WriteHeader(500)
		}
	})
	s := client.PlaybackPlugin(ctx, "failed", search, 2, 15)
	if !s.Online || !s.Enabled || s.Version != "0.2.0.0" || s.Today.Probes != 2 || s.Media.Items[0].GatewayDNS != "TryAgain" {
		t.Fatalf("status: %+v", s)
	}
	out, _ := json.Marshal(s)
	if strings.Contains(string(out), "private-key") {
		t.Fatal("unknown plugin field leaked")
	}
	if _, reason := client.UpdateProbeSettings(ctx, settings); reason != "" {
		t.Fatal(reason)
	}
	if result, reason := client.ManageProbe(ctx, probeTestID, false); reason != "" || result.OK || result.Reason != "timeout" || result.RetryAfterSeconds != 60 {
		t.Fatal(result, reason)
	}
	if result, reason := client.ManageProbe(ctx, probeTestID, true); reason != "" || !result.OK || result.State != "cleared" {
		t.Fatal(result, reason)
	}
	for _, id := range []string{"", "../System/Info", probeTestID + "/Clear", strings.Repeat("g", 32)} {
		if _, reason := client.ManageProbe(ctx, id, true); reason != "invalid_id" {
			t.Fatal(id, reason)
		}
	}
	check := client.PlaybackConnectivity(ctx)
	if !check.Jellyfin.OK || len(check.Gateways) != 2 || !check.Gateways[0].OK || check.Gateways[1].Reason != "dns_failure" {
		t.Fatal(check)
	}
}

func TestPlaybackPluginOfflineAndLegacy(t *testing.T) {
	for _, tc := range []struct {
		status              int
		body, plugins, want string
	}{
		{404, "", `[{"Id":"2bfd1b9e45e44ec99ecfdc1115ee0096","Version":"0.1.1.0","Status":"Active"}]`, "upgrade_required"},
		{404, "", `[{"Name":"115 Direct Playback","Status":"Disabled","Version":"0.1.1.0"}]`, "plugin_inactive"},
		{404, "", "[]", "plugin_missing"}, {401, "private-key", "", "access_denied"},
		{200, "{}", "", "invalid_response"}, {200, "<html>private-key", "", "invalid_response"},
		{503, "private-key", "", "http_error"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			client := pluginTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/jf/Plugins" {
					fmt.Fprint(w, tc.plugins)
					return
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			})
			s := client.PlaybackPlugin(context.Background(), "all", "", 1, 20)
			if s.Online || s.Reason != tc.want || s.Media != nil || s.Today != nil || (tc.want == "upgrade_required" && s.Version != "0.1.1.0") {
				t.Fatalf("%+v", s)
			}
		})
	}
	var requests atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer other.Close()
	client := pluginTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/jf/System/Info" {
			fmt.Fprint(w, `{"Id":"system"}`)
			return
		}
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	})
	check := client.PlaybackConnectivity(context.Background())
	if !check.Jellyfin.OK || len(check.Gateways) != 1 || check.Gateways[0].HTTPStatus != 307 || check.Gateways[0].OK || requests.Load() != 0 {
		t.Fatal(check)
	}
	if s := (*Client)(nil).PlaybackConnectivity(context.Background()); s.Jellyfin.Reason != "not_configured" || len(s.Gateways) != 0 {
		t.Fatal(s)
	}
}

func TestPlaybackSettingsValidation(t *testing.T) {
	for _, bad := range []func(*ProbeSettings){
		func(s *ProbeSettings) { s.ProbeFailureCooldownSeconds = nil }, func(s *ProbeSettings) { *s.ProbeFailureCooldownSeconds = 3601 },
		func(s *ProbeSettings) { s.InitialProbeBytes = 32767 }, func(s *ProbeSettings) { s.ExtendedProbeBytes = 100000001 },
		func(s *ProbeSettings) { s.ExtendedProbeBytes = s.InitialProbeBytes - 1 }, func(s *ProbeSettings) { s.ExtendedAnalyzeSeconds = 4 },
		func(s *ProbeSettings) { s.InitialTimeoutSeconds = 71 }, func(s *ProbeSettings) { s.MetadataMaxAgeHours = 169 },
	} {
		s := probeTestSettings()
		bad(&s)
		if _, reason := (*Client)(nil).UpdateProbeSettings(context.Background(), s); reason != "invalid_settings" {
			t.Fatalf("accepted invalid settings: %+v", s)
		}
	}
}

func TestPlaybackGatewayTrace(t *testing.T) {
	const raw = "http://direct:9096/direct/movie?sig=unusable&jellyfin_sig=probe"
	g := &Gateway{}
	r := httptest.NewRequest("GET", raw, nil)
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	now := time.Now().UTC()
	row := ProbeMedia{Source: strings.ToUpper(tokenHash(raw)[:12]), FailedUTC: now.Format(time.RFC3339Nano), ElapsedMS: 91}
	rows := []ProbeMedia{row, {Source: "another", FailedUTC: row.FailedUTC}}
	g.AnnotateProbeFailures(rows)
	if rows[0].GatewayStage != "invalid_media_signature" || rows[0].GatewayStatus != 403 || rows[1].GatewayStatus != 0 {
		t.Fatal(rows)
	}
	row.FailedUTC = now.Add(2 * time.Minute).Format(time.RFC3339Nano)
	rows = []ProbeMedia{row}
	g.AnnotateProbeFailures(rows)
	if rows[0].GatewayStatus != 0 {
		t.Fatal("matched a different round")
	}
	if strings.Contains(fmt.Sprint(g.probeTraces), "unusable") {
		t.Fatal("raw signed URL stored")
	}
}
