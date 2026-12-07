package pan115

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtractOfflineLinks(t *testing.T) {
	text := `
magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567&dn=Sample
ed2k://|file|Movie.mkv|12345|0123456789ABCDEF0123456789ABCDEF|/
https://115.com/s/swabc?password=1234
https://example.com/file.mkv
`
	strict := ExtractOfflineLinks(text, false)
	if len(strict) != 2 {
		t.Fatalf("expected 2 strict offline links (magnet+ed2k), got %d: %+v", len(strict), strict)
	}
	full := ExtractOfflineLinks(text, true)
	if len(full) != 3 {
		t.Fatalf("expected 3 offline links (excluding 115 share URL), got %d: %+v", len(full), full)
	}
}

func TestAddOfflineTasksSSPAndWebFallback(t *testing.T) {
	var sspHits, spaceHits, webHits int
	sspShouldFailDecode := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lixianssp/":
			sspHits++
			if !strings.Contains(r.Header.Get("User-Agent"), "115disk/36.2.28") {
				t.Errorf("expected modern 115disk UA, got %q", r.Header.Get("User-Agent"))
			}
			if sspShouldFailDecode {
				_, _ = w.Write([]byte("decode fail!"))
				return
			}
			if err := r.ParseForm(); err != nil || r.FormValue("data") == "" {
				t.Errorf("expected encrypted data form field")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"state": true,
				"result": []map[string]any{
					{"state": true, "info_hash": "23ba1079e6055edbc70c96975328bf82501cf626"},
				},
			})
		case "/space":
			spaceHits++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"state": true,
				"sign":  "test_sign_xyz",
				"time":  1796626000,
			})
		case "/web/":
			webHits++
			_ = r.ParseForm()
			if r.FormValue("sign") != "test_sign_xyz" || r.FormValue("wp_path_id") != "123456" || r.FormValue("url[0]") == "" {
				t.Errorf("unexpected web form params: %v", r.Form)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"state": true,
				"result": []map[string]any{
					{"state": true, "info_hash": "839062cff3cd166f701c0dff9068ac6d026830be"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	origSSP, origSpace, origWeb := offlineAddSSPEndpoint, offlineSpaceEndpoint, offlineAddWebEndpoint
	offlineAddSSPEndpoint = srv.URL + "/lixianssp/"
	offlineSpaceEndpoint = srv.URL + "/space"
	offlineAddWebEndpoint = srv.URL + "/web/"
	defer func() {
		offlineAddSSPEndpoint = origSSP
		offlineSpaceEndpoint = origSpace
		offlineAddWebEndpoint = origWeb
	}()

	p := New()
	p.ConfigureHTTP(srv.Client())
	if err := p.SetCookie("UID=123456_A1_1796626000; CID=abcdef1234567890abcdef1234567890; SEID=0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatal(err)
	}

	// 1. Primary SSP path succeeds cleanly
	hashes, err := p.AddOfflineTasks(context.Background(), []string{"magnet:?xt=urn:btih:23ba1079e6055edbc70c96975328bf82501cf626"}, "123456")
	if err != nil {
		t.Fatalf("SSP AddOfflineTasks failed: %v", err)
	}
	if len(hashes) != 1 || hashes[0] != "23ba1079e6055edbc70c96975328bf82501cf626" || sspHits != 1 || webHits != 0 {
		t.Fatalf("unexpected SSP result: hashes=%v sspHits=%d webHits=%d", hashes, sspHits, webHits)
	}

	// 2. When SSP returns "decode fail!", automatically falls back to Web API with sign+time!
	sspShouldFailDecode = true
	hashes2, err := p.AddOfflineTasks(context.Background(), []string{"ed2k://|file|Small.Town.Remedy.S01E29.mkv|3652563230|1ECF9F3C0A63A4D925E649A5C67604DF|/"}, "123456")
	if err != nil {
		t.Fatalf("Web fallback AddOfflineTasks failed: %v", err)
	}
	if len(hashes2) != 1 || hashes2[0] != "839062cff3cd166f701c0dff9068ac6d026830be" || spaceHits != 1 || webHits != 1 {
		t.Fatalf("unexpected Web fallback result: hashes=%v spaceHits=%d webHits=%d", hashes2, spaceHits, webHits)
	}
}
