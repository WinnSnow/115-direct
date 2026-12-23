package httpapi

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/115-direct/internal/rsssub"
)

func inspectTestTorrent() ([]byte, string) {
	var info strings.Builder
	info.WriteString("d5:filesld6:lengthi99e4:pathl10:readme.nfoee")
	for i := 7; i >= 1; i-- {
		name := fmt.Sprintf("Small.Town.Remedy.S01E%02d.2160p.mkv", i)
		fmt.Fprintf(&info, "d6:lengthi%de4:pathl%d:%see", 10000+i, len(name), name)
	}
	info.WriteString("d6:lengthi777e4:pathl4:.pad3:777eee4:name6:Remedy12:piece lengthi131072e6:pieces20:123456789012345678907:privatei1ee")
	sum := sha1.Sum([]byte(info.String()))
	const announce = "https://tracker.invalid/announce?passkey=tracker-fixture"
	return []byte(fmt.Sprintf("d8:announce%d:%s4:info%se", len(announce), announce, info.String())), hex.EncodeToString(sum[:])
}

func TestRSSInspectAfterSearch(t *testing.T) {
	data, hash := inspectTestTorrent()
	var downloads atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			_, _ = fmt.Fprintf(w, `<rss xmlns:torznab="urn:torznab"><channel><item>
				<title>Small Town Remedy S01 2026 2160p</title>
				<guid>https://audiences.me/download.php?id=740284</guid>
				<jackettindexer id="audiences">Audiences</jackettindexer>
				<comments>https://audiences.me/details.php?id=740284&amp;hit=1</comments>
				<description>小城良方 第一季 第1-7集 https://test.invalid/dl/?path=opaque-fixture</description>
				<link>http://%s/dl/audiences/?jackett_apikey=api-fixture&amp;path=opaque-fixture</link>
				<torznab:attr name="seeders" value="0"/><torznab:attr name="peers" value="5"/>
				<torznab:attr name="grabs" value="19"/><torznab:attr name="downloadvolumefactor" value="0"/>
				<torznab:attr name="uploadvolumefactor" value="2"/>
			</item>
			<item><title>Small Town Remedy S01 1080p</title>
				<description>小城良方 第一季 全29集</description>
				<guid>1111111111111111111111111111111111111111</guid>
			</item></channel></rss>`, r.Host)
		case "/dl/audiences/":
			downloads.Add(1)
			if r.URL.Query().Get("jackett_apikey") != "api-fixture" || r.URL.Query().Get("path") != "opaque-fixture" {
				t.Error("download credentials missing upstream")
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/x-bittorrent")
			_, _ = w.Write(data)
		default:
			t.Error("unregistered upstream request")
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	st := subTestStore(t)
	svc := rsssub.NewService(st, nil, nil, upstream.Client())
	auth, err := NewAuth("admin", "test", []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	login := httptest.NewRecorder()
	csrf, err := auth.Login(login, "admin", "test")
	if err != nil {
		t.Fatal(err)
	}
	h := (&Server{RSS: svc, Store: st, Auth: auth}).Handler()
	const inspect = "/api/v1/rss/inspect"
	call := func(path string, body any, authorized, withCSRF bool, want int, target any) {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
		if authorized {
			r.AddCookie(login.Result().Cookies()[0])
		}
		if withCSRF {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("POST %s returned HTTP %d; want %d", path, w.Code, want)
		}
		for _, word := range []string{"fixture", "passkey", "apikey", "path=", "/dl/", "announce"} {
			if bytes.Contains(w.Body.Bytes(), []byte(word)) {
				t.Fatalf("sensitive metadata present in %s", path)
			}
		}
		if target != nil {
			if err := json.Unmarshal(w.Body.Bytes(), target); err != nil {
				t.Fatal(err)
			}
		}
	}
	call(inspect, struct{}{}, false, false, http.StatusUnauthorized, nil)
	call(inspect, struct{}{}, true, false, http.StatusForbidden, nil)
	call(inspect, map[string]string{"passkey=secret-fixture": "bad field"}, true, true, 400, nil)
	call(inspect, map[string]string{"torrent_url": upstream.URL + "/dl/audiences/?path=opaque-fixture"}, true, true, 400, nil)
	var search struct {
		Items []struct {
			Hash       string   `json:"info_hash"`
			Indexer    string   `json:"indexer"`
			Subtitle   string   `json:"subtitle"`
			DetailURL  string   `json:"detail_url"`
			CanInspect bool     `json:"can_inspect_files"`
			Private    bool     `json:"is_private_torrent"`
			Seeders    *int     `json:"seeders"`
			Peers      *int     `json:"peers"`
			Leechers   *int     `json:"leechers"`
			Grabs      *int     `json:"grabs"`
			Download   *float64 `json:"download_volume_factor"`
			Upload     *float64 `json:"upload_volume_factor"`
			Parsed     struct {
				Count int    `json:"episode_count"`
				Label string `json:"episode_label"`
				Pack  bool   `json:"is_season_pack"`
			} `json:"parsed"`
		} `json:"items"`
	}
	call("/api/v1/rss/search", map[string]any{"query": "小城良方", "custom_url": upstream.URL + "/feed?apikey=api-fixture"}, true, true, 200, &search)
	if len(search.Items) != 2 || downloads.Load() != 0 {
		t.Fatalf("search: got %d items, %d torrent downloads", len(search.Items), downloads.Load())
	}
	pt, public := search.Items[0], search.Items[1]
	if !strings.HasPrefix(pt.Hash, "torrent:") || !pt.Private || !pt.CanInspect || pt.Indexer != "Audiences" ||
		pt.DetailURL != "https://audiences.me/details.php?id=740284&hit=1" || pt.Subtitle != "小城良方 第一季 第1-7集" ||
		pt.Seeders == nil || *pt.Seeders != 0 || pt.Peers == nil || *pt.Peers != 5 || pt.Leechers == nil || *pt.Leechers != 5 ||
		pt.Grabs == nil || *pt.Grabs != 19 || pt.Download == nil || *pt.Download != 0 || pt.Upload == nil || *pt.Upload != 2 ||
		pt.Parsed.Pack || pt.Parsed.Label != "S01E01-E07" || public.Seeders != nil || public.Download != nil ||
		public.CanInspect || !public.Parsed.Pack || public.Parsed.Count != 29 {
		t.Fatal("incorrect search fields or missing zero-valued metadata")
	}
	call(inspect, map[string]any{"info_hash": public.Hash}, true, true, 400, nil)
	for _, key := range []string{pt.Hash, pt.Hash, hash} {
		var result struct {
			Hash       string                 `json:"info_hash"`
			Kind       string                 `json:"kind"`
			Root       string                 `json:"root_name"`
			Total      int                    `json:"total_files"`
			Videos     int                    `json:"video_files"`
			Bytes      int64                  `json:"total_size_bytes"`
			Count      int                    `json:"episode_count"`
			Summary    string                 `json:"episode_summary"`
			Resolution int                    `json:"detected_resolution"`
			Episodes   []rsssub.ProbedEpisode `json:"probed_episodes"`
			Complete   bool                   `json:"probed_episodes_complete"`
			Files      []rsssub.InspectFile   `json:"files"`
		}
		call(inspect, map[string]any{"kind": "magnet", "info_hash": key, "season_hint": 1}, true, true, 200, &result)
		if result.Hash != hash || result.Kind != "magnet" || result.Root != "Remedy" || result.Total != 8 ||
			result.Videos != 7 || result.Bytes != 70127 || result.Count != 7 || result.Summary != "S01E01-E07" ||
			!result.Complete || result.Resolution != 2160 || len(result.Episodes) != 7 || len(result.Files) != 8 {
			t.Fatalf("incorrect inspection result: %+v", result)
		}
		for i, f := range result.Files[:7] {
			if !f.IsVideo || f.Season != 1 || f.Episode != i+1 || f.EpisodeEnd != i+1 || f.SizeBytes != int64(10001+i) ||
				f.Name != f.Path || result.Episodes[i].Episode != i+1 {
				t.Fatalf("bad file metadata or order at %d: %+v", i, f)
			}
		}
		if f := result.Files[7]; f.IsVideo || f.Name != "readme.nfo" || f.SizeBytes != 99 {
			t.Error("attachment missing or sorted ahead of a video")
		}
	}
	if downloads.Load() != 1 {
		t.Errorf("got %d downloads for repeated inspections, want one", downloads.Load())
	}
}
