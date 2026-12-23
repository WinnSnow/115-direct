package rsssub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestInspectKnownHashAfterSearch(t *testing.T) {
	data, hash := inspectionTorrent([]string{"S01E01.1080p.mkv", "S01E02.2160p.mkv", "note.nfo"})
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rss":
			fmt.Fprintf(w, `<rss xmlns:torznab="urn:torznab"><channel><item>
			<title>Small Town Remedy S01 2160p</title><guid>%s</guid>
			<jackettindexer id="pttime">PTTime</jackettindexer>
			<enclosure url="http://%s/dl/pttime/?jackett_apikey=api-fixture&amp;path=opaque-fixture" type="application/x-bittorrent"/>
			</item></channel></rss>`, hash, r.Host)
		case "/dl/pttime/":
			requests.Add(1)
			_, _ = w.Write(data)
		default:
			t.Error("unexpected request")
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	for _, persisted := range []bool{false, true} {
		t.Run(fmt.Sprintf("sqlite=%t", persisted), func(t *testing.T) {
			svc := NewService(nil, nil, nil, upstream.Client())
			if persisted {
				svc.Store = newTestStore(t)
			}
			req := SearchRequest{CustomURL: upstream.URL + "/rss"}
			before := requests.Load()
			got, err := svc.Search(t.Context(), req)
			if err != nil || len(got.Items) != 1 || got.Items[0].InfoHash != hash || !got.Items[0].CanInspectFiles ||
				got.Items[0].DeferredTorrent || !got.Items[0].IsPrivateTorrent || requests.Load() != before {
				t.Fatalf("expected known-hash PT metadata without a download: %v", err)
			}
			if ref, ok := svc.lookupTorrentURL(hash); !ok || ref.URL == "" || svc.lookupResolvedTorrentURL(t.Context(), hash) != ref.URL {
				t.Fatal("resolved URL not in memory")
			}
			if persisted {
				svc = NewService(svc.Store, nil, nil, upstream.Client())
			}
			ins, err := svc.InspectResource(t.Context(), InspectRequest{InfoHash: strings.ToUpper(hash)})
			if err != nil || ins.EpisodeSummary != "S01E01-E02" || ins.DetectedResolution != 2160 || ins.TotalFiles != 3 {
				t.Fatalf("inspection failed: %+v, %v", ins, err)
			}
			qb := &mockQBSubmitter{}
			svc.QB = qb
			_, err = svc.SubmitDirectQB(t.Context(), DirectOfflineRequest{Items: []DirectOfflineItem{{InfoHash: hash}}})
			if err != nil || qb.torrentCalls != 1 || qb.magnetCalls != 0 || requests.Load() != before+1 {
				t.Fatalf("preview -> qB should reuse the private torrent exactly once: %v", err)
			}
		})
	}
}

func TestInspectConcurrentCacheAliasesSeasonHintAndExpiry(t *testing.T) {
	data, hash := inspectionTorrent([]string{"Show.EP01.mkv", "Show.EP02.mkv"})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write(data)
	}))
	defer srv.Close()
	svc := NewService(nil, nil, nil, srv.Client())
	const key = "torrent:123456789abcdef"
	svc.rememberTorrentURL(key, srv.URL+"/file.torrent?passkey=secret-fixture", true)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			season := 1 + i%2
			res, err := svc.InspectResource(t.Context(), InspectRequest{InfoHash: key, SeasonHint: season})
			if err != nil || res.InfoHash != hash || res.EpisodeSummary != fmt.Sprintf("S%02dE01-E02", season) ||
				len(res.Files) != 2 || len(res.ProbedEpisodes) != 2 || res.Files[0].Name != "Show.EP01.mkv" || res.ProbedEpisodes[0].Episode != 1 {
				t.Errorf("lost per-request season mapping or cached data: %v", err)
				return
			}
			res.Files[0].Name = "changed"
			res.ProbedEpisodes[0].Episode = 11
		}()
	}
	wg.Wait()
	for _, k := range []string{key, hash} {
		res, err := svc.InspectResource(t.Context(), InspectRequest{InfoHash: k, SeasonHint: 2})
		if err != nil || res.Files[0].Name != "Show.EP01.mkv" || res.ProbedEpisodes[0].Episode != 1 || calls.Load() != 1 {
			t.Fatalf("uncached alias, mutated result or excess downloads: requests=%d err=%v", calls.Load(), err)
		}
	}
	if svc.lookupResolvedTorrentHash(t.Context(), key) != hash || svc.lookupResolvedTorrentURL(t.Context(), hash) == "" {
		t.Fatal("preview did not save the hash and download URL")
	}
	qb := &mockQBSubmitter{}
	svc.QB = qb
	_, err := svc.SubmitDirectQB(t.Context(), DirectOfflineRequest{Items: []DirectOfflineItem{{InfoHash: key}}})
	if err != nil || qb.torrentCalls != 1 || qb.magnetCalls != 0 || calls.Load() != 1 {
		t.Fatalf("preview -> deferred qB task downloaded the torrent again: %v", err)
	}
	svc.inspections.mu.Lock()
	svc.inspections.entries[key].at = time.Now().Add(-inspectTTL)
	svc.inspections.mu.Unlock()
	if _, err := svc.InspectResource(t.Context(), InspectRequest{InfoHash: key}); err != nil || calls.Load() != 2 {
		t.Fatalf("expired cache did not refresh: requests=%d err=%v", calls.Load(), err)
	}
}

func TestInspectCacheBoundAndCancellation(t *testing.T) {
	var cache torrentInspectCache
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := cache.load(t.Context(), "same", func() (*torrentPreview, error) {
		_, err := cache.load(ctx, "same", func() (*torrentPreview, error) {
			t.Fatal("waiter started another fetch")
			return nil, nil
		})
		return nil, err
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled waiter: %v", err)
	}
	for i := range inspectMaxKeys + 5 {
		hash := fmt.Sprintf("%040x", i)
		_, err := cache.load(t.Context(), hash, func() (*torrentPreview, error) {
			return &torrentPreview{at: time.Now(), result: &InspectResult{InfoHash: hash}}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(cache.entries) > inspectMaxKeys || len(cache.pending) != 0 {
		t.Fatalf("cache capacity exceeded: %d entries %d pending", len(cache.entries), len(cache.pending))
	}
}

func TestInspectNaturalOrderTruncationAndEpisodeCoverage(t *testing.T) {
	files := []string{"extras10.nfo", "extras2.srt", "S02E01.mkv", "S01E10.mkv", "S01E03-E05.mkv", "S01E02-E03.1080p.mp4", "S01E02-E03.2160p.mkv"}
	data, _ := inspectionTorrent(files)
	ins, err := inspectTorrent(data, 0)
	if err != nil || !ins.ProbedEpisodesComplete || ins.EpisodeCount != 6 || ins.EpisodeSummary != "S01E02-E05, E10 · S02E01" ||
		ins.DetectedResolution != 2160 || ins.TotalFiles != 7 || ins.VideoFiles != 5 || ins.Files[0].Episode != 2 || ins.Files[4].Season != 2 ||
		ins.Files[5].Name != "extras2.srt" || ins.Files[6].Name != "extras10.nfo" {
		t.Fatalf("unexpected ranges or file order: %+v, err=%v", ins, err)
	}
	files = []string{"meta.nfo"}
	for i := 305; i > 0; i-- {
		files = append(files, fmt.Sprintf("S01E%03d.mkv", i))
	}
	data, _ = inspectionTorrent(files)
	ins, err = inspectTorrent(data, 0)
	if err != nil || !ins.Truncated || ins.TotalFiles != 306 || ins.VideoFiles != 305 || len(ins.Files) != 300 || ins.Files[0].Episode != 1 ||
		ins.Files[299].Episode != 300 || ins.EpisodeSummary != "S01E01-E305" || ins.EpisodeCount != 305 || !ins.ProbedEpisodesComplete {
		t.Errorf("totals or episode summary were truncated: %v", err)
	}
	data, _ = inspectionTorrent([]string{"S01E01.mkv", "Movie 2160p.ISO", "unknown.nfo"})
	ins, err = inspectTorrent(data, 0)
	if err != nil || ins.ProbedEpisodesComplete || ins.VideoFiles != 2 || ins.EpisodeCount != 1 {
		t.Errorf("unknown episode should not claim complete coverage: %v", err)
	}
	multiDirInfo := "d5:filesl" +
		"d6:lengthi1000e4:pathl" + bstr("Season 1") + bstr("EP01.mkv") + "ee" +
		"d6:lengthi1000e4:pathl" + bstr("Season 2") + bstr("EP01.mkv") + "ee" +
		"e4:name" + bstr("Tulsa.King.S01-S02.2160p") + "12:piece lengthi16384e6:pieces20:abcdefghijklmnopqrste"
	multiDirData, _ := buildTestTorrent("https://tracker.invalid", multiDirInfo)
	ins, err = inspectTorrent(multiDirData, 0)
	if err != nil || !ins.ProbedEpisodesComplete || ins.EpisodeCount != 2 || ins.EpisodeSummary != "S01E01 · S02E01" {
		t.Errorf("multi-season directory inference failed: %+v, err=%v", ins, err)
	}
}

func TestInspectSanitizesTorrentFileMetadata(t *testing.T) {
	data, _ := inspectionTorrent([]string{
		"Show.S01E01.mkv https://proxy.invalid/dl/?jackett_apikey=api-fixture&path=opaque-fixture",
		"tracker.txt?uid=user-fixture&passkey=secret-fixture",
	})
	out, err := inspectTorrent(data, 0)
	if err != nil || out.EpisodeCount != 1 || out.Files[0].Name != "Show.S01E01.mkv" {
		t.Fatalf("preview lost the valid video: %v", err)
	}
	raw, err := json.Marshal(out)
	if err != nil || strings.Contains(string(raw), "fixture") || strings.Contains(string(raw), "passkey") {
		t.Fatal("file metadata disclosed private query parameters")
	}
}

func TestInspectShareSnapshotAndDeadLink(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Query().Get("share_code") == "expired" {
			_, _ = io.WriteString(w, `{"state":false,"error":"已过期 https://proxy.invalid/dl/?path=opaque-fixture"}`)
			return
		}
		if r.URL.Query().Get("receive_code") != "ABCD" {
			t.Error("share code not forwarded to snapshot service")
		}
		if r.URL.Query().Get("cid") == "0" {
			_, _ = io.WriteString(w, `{"state":true,"data":{"shareinfo":{"share_title":"Small Town Remedy S01","share_state":1},"list":[{"cid":123,"n":"S01"}]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"state":true,"data":{"list":[{"n":"readme.nfo","fid":"x"},{"n":"S01E02.2160p.mkv","fid":"y"},{"n":"S01E01.1080p.mkv","fid":"z"}]}}`)
	}))
	defer srv.Close()
	prev := shareSnapCheckEndpoint
	shareSnapCheckEndpoint = srv.URL
	defer func() { shareSnapCheckEndpoint = prev }()
	svc := NewService(nil, nil, nil, srv.Client())
	for range 2 {
		out, err := svc.InspectResource(t.Context(), InspectRequest{ShareURL: "https://115.com/s/example", ShareCode: "ABCD", SeasonHint: 1})
		if err != nil || out.Kind != "share115" || out.InfoHash != "115:example" || out.Alive == nil || !*out.Alive ||
			out.RootName != "Small Town Remedy S01" || out.DetectedResolution != 2160 || !out.ProbedEpisodesComplete ||
			out.EpisodeSummary != "S01E01-E02" || out.EpisodeCount != 2 || out.TotalFiles != 3 || out.VideoFiles != 2 ||
			out.Files[0].Episode != 1 || out.Files[2].IsVideo {
			t.Fatalf("wrong child file listing: %+v, %v", out, err)
		}
	}
	if requests.Load() != 2 {
		t.Fatalf("expected only root and child requests; got %d", requests.Load())
	}
	out, err := svc.InspectResource(t.Context(), InspectRequest{Kind: "share115", ShareURL: "https://115cdn.com/s/expired"})
	if err != nil || out.Alive == nil || *out.Alive || out.Files == nil || out.Reason != "已过期" {
		t.Fatalf("wrong dead-share state: %v", err)
	}
	encoded, _ := json.Marshal(out)
	if strings.Contains(string(encoded), "fixture") || !strings.Contains(string(encoded), `"alive":false`) || !strings.Contains(string(encoded), `"files":[]`) {
		t.Error("unsafe or incomplete dead-share response")
	}
	svc.shareCache.put(ShareCheckStatus{InfoHash: "115:flat", Alive: true, TopNames: []string{"S02E01.mkv", "note.nfo"}, ProbedEpisodes: []ProbedEpisode{{Season: 2, Episode: 1}}, ProbedEpisodesComplete: true})
	out, err = svc.InspectResource(t.Context(), InspectRequest{Kind: "share115", ShareURL: "https://115.com/s/flat", SeasonHint: 1})
	if err != nil || out.EpisodeSummary != "S02E01" || out.TotalFiles != 2 || out.VideoFiles != 1 ||
		out.Files[0].Season != 2 || requests.Load() != 3 {
		t.Fatalf("top-level listing not used: %v", err)
	}
}

func TestInspectErrorRedactionAndRetry(t *testing.T) {
	data, _ := inspectionTorrent([]string{"S01E01.mkv"})
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch attempts.Add(1) {
		case 1:
			w.Header().Set("Retry-After", "path=opaque-fixture")
			http.Error(w, "passkey=secret-fixture", http.StatusTooManyRequests)
		case 2:
			_, _ = io.WriteString(w, "d4:infod6:lengthisecret-fixtureeee")
		case 3:
			_, _ = w.Write(data)
			_, _ = io.WriteString(w, strings.Repeat("0", 4<<20))
		default:
			_, _ = w.Write(data)
		}
	}))
	defer srv.Close()
	svc := NewService(nil, nil, nil, srv.Client())
	for _, req := range []InspectRequest{{}, {Kind: "share115", ShareURL: srv.URL}, {InfoHash: strings.Repeat("c", 40)}, {InfoHash: "torrent:unknown"}} {
		if _, err := svc.InspectResource(t.Context(), req); err == nil {
			t.Error("unregistered download accepted")
		}
	}
	if attempts.Load() != 0 {
		t.Fatal("unregistered input caused a network request")
	}
	key := "torrent:retry"
	svc.rememberTorrentURL(key, srv.URL+"/dl/?jackett_apikey=secret-fixture&path=opaque-fixture", true)
	for i, message := range []string{"HTTP 429", "读取种子文件列表失败", "4 MiB"} {
		if _, err := svc.InspectResource(t.Context(), InspectRequest{InfoHash: key}); err == nil ||
			strings.Contains(err.Error(), "fixture") || !strings.Contains(err.Error(), message) {
			t.Errorf("error %d missing or not redacted", i)
		}
	}
	if res, err := svc.InspectResource(t.Context(), InspectRequest{InfoHash: key}); err != nil || res.VideoFiles != 1 || attempts.Load() != 4 {
		t.Errorf("error response cached, retry failed: %v", err)
	}
}

func TestSearchKeepsAllKnownTorrentURLsWithOneSnapshot(t *testing.T) {
	const count = 405 // More than the persisted URL map; every row must still work in memory.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rss" {
			t.Error("search prefetched a torrent")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, "<rss><channel>")
		for n := 1; n <= count; n++ {
			fmt.Fprintf(w, `<item><title>Show S01E%02d</title><guid>%040x</guid>
			<link>http://%s/dl/site/?path=opaque-fixture-%d</link></item>`, n, n, r.Host, n)
		}
		_, _ = io.WriteString(w, "</channel></rss>")
	}))
	defer srv.Close()
	st := newTestStore(t)
	svc := NewService(st, nil, nil, srv.Client())
	before := st.SettingVersion("rss_qb_torrent_urls")
	for range 2 {
		res, err := svc.Search(t.Context(), SearchRequest{CustomURL: srv.URL + "/rss"})
		if err != nil || len(res.Items) != count {
			t.Fatalf("search failed: %v", err)
		}
		for _, it := range res.Items {
			if ref, ok := svc.lookupTorrentURL(it.InfoHash); !ok || !it.CanInspectFiles || ref.URL == "" {
				t.Fatal("missing raw torrent URL in preview cache")
			}
		}
	}
	if writes := st.SettingVersion("rss_qb_torrent_urls") - before; writes != 1 {
		t.Errorf("got %d writes for two identical searches; want 1", writes)
	}
	var saved map[string]string
	if err := st.GetSetting(t.Context(), "rss_qb_torrent_urls", &saved); err != nil || len(saved) != 400 {
		t.Errorf("persisted URL count = %d; err=%v", len(saved), err)
	}
}

// Distinct rows can be expanded concurrently. Both the alias and the URL
// must survive service recreation, not just the last finisher's snapshot.
func TestConcurrentInspectPersistence(t *testing.T) {
	const rows = 8
	data := make([][]byte, rows)
	hashes := make([]string, rows)
	for i := range rows {
		data[i], hashes[i] = inspectionTorrent([]string{fmt.Sprintf("Show.S01E%02d.mkv", i+1)})
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n int
		if _, err := fmt.Sscanf(r.URL.Path, "/dl/site/%d", &n); err != nil || n < 0 || n >= rows {
			t.Error("unexpected preview request")
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		_, _ = w.Write(data[n])
	}))
	defer srv.Close()
	st := newTestStore(t)
	svc := NewService(st, nil, nil, srv.Client())
	keys := make([]string, rows)
	urls := make([]string, rows)
	var wg sync.WaitGroup
	for i := range rows {
		keys[i] = fmt.Sprintf("torrent:%024x", i)
		urls[i] = fmt.Sprintf("%s/dl/site/%d?path=opaque-fixture", srv.URL, i)
		svc.rememberTorrentURL(keys[i], urls[i], true)
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := svc.InspectResource(t.Context(), InspectRequest{InfoHash: keys[i]})
			if err != nil || res.InfoHash != hashes[i] || res.EpisodeCount != 1 || res.ProbedEpisodes[0].Episode != i+1 {
				t.Errorf("wrong preview for row %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
	reloaded := NewService(st, nil, nil, srv.Client())
	for i := range rows {
		h := reloaded.lookupResolvedTorrentHash(t.Context(), keys[i])
		if h != hashes[i] || reloaded.lookupResolvedTorrentURL(t.Context(), h) != urls[i] {
			t.Errorf("lost or crossed cached mappings for row %d", i)
		}
	}
	if calls.Load() != rows {
		t.Errorf("%d preview downloads for %d rows", calls.Load(), rows)
	}
}
