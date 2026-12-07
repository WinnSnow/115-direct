package rsssub

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/wecom"
)

func TestCheckPublic115Share(t *testing.T) {
	past := time.Now().Add(-48 * time.Hour).Unix()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc := r.URL.Query().Get("share_code")
		switch sc {
		case "swexpired7":
			// Real 115 payload for expired share: state=true, list non-empty, share_state=7, past expire_time
			_ = json.NewEncoder(w).Encode(map[string]any{
				"state": true,
				"errno": 0,
				"data": map[string]any{
					"list": []map[string]any{{"n": "S01E29.mkv"}},
					"shareinfo": map[string]any{
						"share_title": "小城良方 (2026) S01E29",
						"share_state": 7,
						"expire_time": past,
					},
				},
			})
		case "swcancelled":
			// Real 115 payload for cancelled share: state=false, errno=4100010
			_ = json.NewEncoder(w).Encode(map[string]any{
				"state": false,
				"errno": 4100010,
				"error": "分享已取消",
			})
		case "swempty":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"state": true,
				"errno": 0,
				"data": map[string]any{
					"list": []map[string]any{},
					"shareinfo": map[string]any{
						"share_title": "空目录",
						"share_state": 1,
						"expire_time": -1,
					},
				},
			})
		case "swalive1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"state": true,
				"errno": 0,
				"data": map[string]any{
					"list": []map[string]any{{"n": "S01E19.mkv"}, {"n": "S01E20.mkv"}},
					"shareinfo": map[string]any{
						"share_title": "小城良方 (2026) 19-20",
						"share_state": 1,
						"expire_time": -1,
					},
				},
			})
		case "sw500":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	orig := shareSnapCheckEndpoint
	shareSnapCheckEndpoint = srv.URL
	defer func() { shareSnapCheckEndpoint = orig }()

	ctx := context.Background()
	st1, tr1 := CheckPublic115Share(ctx, srv.Client(), "https://115cdn.com/s/swexpired7?password=t58d", "")
	if st1.Alive || tr1 || !strings.Contains(st1.Reason, "过期") {
		t.Fatalf("expected share_state=7 to be dead (expired), got st=%+v transient=%v", st1, tr1)
	}

	st2, tr2 := CheckPublic115Share(ctx, srv.Client(), "https://115cdn.com/s/swcancelled?password=qs14", "")
	if st2.Alive || tr2 || !strings.Contains(st2.Reason, "取消") {
		t.Fatalf("expected errno=4100010 to be dead (cancelled), got st=%+v transient=%v", st2, tr2)
	}

	st3, tr3 := CheckPublic115Share(ctx, srv.Client(), "https://115cdn.com/s/swempty?password=aaaa", "")
	if st3.Alive || tr3 || !strings.Contains(st3.Reason, "空") {
		t.Fatalf("expected empty list to be dead, got st=%+v transient=%v", st3, tr3)
	}

	st4, tr4 := CheckPublic115Share(ctx, srv.Client(), "https://115cdn.com/s/swalive1?password=uff2", "")
	if !st4.Alive || tr4 || st4.InfoHash != "115:swalive1" {
		t.Fatalf("expected share_state=1 expire=-1 to be alive, got st=%+v transient=%v", st4, tr4)
	}

	st5, tr5 := CheckPublic115Share(ctx, srv.Client(), "https://115cdn.com/s/sw500?password=zzzz", "")
	if !st5.Alive || !tr5 {
		t.Fatalf("expected HTTP 500 to return transient=true (do not falsely blacklist), got st=%+v transient=%v", st5, tr5)
	}
}

func TestDead115LinkExclusionAndAutoFallback(t *testing.T) {
	vault, err := secure.LoadOrCreate(filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	rawKey := bytes.Repeat([]byte{0x4b}, 32)
	aesKey := strings.TrimRight(base64.StdEncoding.EncodeToString(rawKey), "=")
	corpID := "ww_cms_fallback"
	sigToken := "cms_tok_fallback"

	var mu sync.Mutex
	forwardedURLs := []string{}
	past := time.Now().Add(-72 * time.Hour).Unix()

	const magnetE29Hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const magnetE28Hash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const magnetE29 = "magnet:?xt=urn:btih:" + magnetE29Hash
	const magnetE28 = "magnet:?xt=urn:btih:" + magnetE28Hash

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/share/snap":
			sc := r.URL.Query().Get("share_code")
			switch sc {
			case "swdead118":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"state": false,
					"errno": 4100010,
					"error": "分享已取消",
				})
			case "swdead29", "swdead28":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"state": true,
					"errno": 0,
					"data": map[string]any{
						"list": []map[string]any{{"n": "ep.mkv"}},
						"shareinfo": map[string]any{
							"share_title": "expired",
							"share_state": 7,
							"expire_time": past,
						},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"state": true,
					"errno": 0,
					"data": map[string]any{
						"list": []map[string]any{{"n": "alive.mkv"}},
						"shareinfo": map[string]any{
							"share_title": "alive",
							"share_state": 1,
							"expire_time": -1,
						},
					},
				})
			}
		case "/api/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"merged_by_type": map[string]any{
						"115": []map[string]any{
							{"url": "https://115cdn.com/s/swdead118?password=qs14", "note": "🎬 小城良方 (2026) 1-18", "datetime": "2026-10-29T17:14:57Z", "source": "tg:QukanMovie"},
							{"url": "https://115cdn.com/s/swlive114?password=n4f7", "note": "🎬 小城良方 (2026) 1-14", "datetime": "2026-10-27T05:19:43Z", "source": "tg:QukanMovie"},
							{"url": "https://115cdn.com/s/swdead29?password=t58d", "note": "小城良方 (2026) S01E29 4K", "datetime": "2026-11-10T12:00:00Z", "source": "tg:QukanMovie"},
							{"url": "https://115cdn.com/s/swlive20?password=uff2", "note": "小城良方 (2026) 19-20", "datetime": "2026-11-01T12:00:00Z", "source": "tg:QukanMovie"},
						},
						"magnet": []map[string]any{
							{"url": magnetE29, "note": "小城良方 (2026) S01E29 4K WEB-DL", "datetime": "2026-11-10T11:30:00Z", "source": "plugin:bt"},
							{"url": magnetE28, "note": "小城良方 (2026) S01E28 4K WEB-DL", "datetime": "2026-11-09T11:30:00Z", "source": "plugin:bt"},
						},
					},
				},
			})
		case "/api/wx/message":
			body, _ := io.ReadAll(r.Body)
			var env struct {
				Encrypt string `xml:"Encrypt"`
			}
			_ = xml.Unmarshal(body, &env)
			plain, err := wecom.Decrypt(aesKey, corpID, env.Encrypt)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var msg struct {
				Content string `xml:"Content"`
			}
			_ = xml.Unmarshal(plain, &msg)
			mu.Lock()
			forwardedURLs = append(forwardedURLs, msg.Content)
			mu.Unlock()
			_, _ = w.Write([]byte("success"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	origSnap := shareSnapCheckEndpoint
	shareSnapCheckEndpoint = srv.URL + "/share/snap"
	defer func() { shareSnapCheckEndpoint = origSnap }()

	svc := NewService(st, nil, nil, srv.Client())
	ctx := context.Background()
	if _, err := svc.SaveExternalConfig(ctx, ExternalSourcesConfig{
		PanSouEnabled:  true,
		PanSouURL:      srv.URL,
		TGChannels:     []string{},
		CMSEnabled:     true,
		CMSMode:        "wecom_forward",
		CMSForwardURL:  srv.URL + "/api/wx/message?source=wx",
		CMSWeComCorpID: corpID,
		CMSWeComToken:  sigToken,
		CMSWeComAESKey: aesKey,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Fresh 1-click subscription with dead 1-18 pack + dead E29 115 share:
	//    MUST exclude swdead118 (fallback to swlive114) AND exclude swdead29 (fallback to E29 magnet!),
	//    while also submitting swlive20 (19-20) and E28 magnet.
	_, sum1, err := svc.CreateSubscription(ctx, CreateSubscriptionRequest{
		Name:           "小城良方",
		Query:          "小城良方",
		Sources:        []string{"pansou"},
		MinResolution:  0,
		TMDBKind:       "tv",
		TMDBID:         999124,
		DeliveryTarget: "cms",
		SeedMode:       "download_all",
	})
	if err != nil {
		t.Fatalf("CreateSubscription failed: %v", err)
	}
	if sum1.Submitted != 4 || sum1.Failed != 2 {
		t.Fatalf("expected 4 submitted (1-14 pack + 19-20 + E29 magnet fallback + E28 magnet) and 2 dead shares excluded, got %+v", sum1)
	}

	mu.Lock()
	gotForwarded := append([]string(nil), forwardedURLs...)
	mu.Unlock()
	for _, u := range gotForwarded {
		if strings.Contains(u, "swdead118") || strings.Contains(u, "swdead29") {
			t.Fatalf("dead 115 link MUST NEVER be forwarded to CMS, got %v", gotForwarded)
		}
	}
	hasFallback114 := false
	hasFallbackE29Mag := false
	for _, u := range gotForwarded {
		if strings.Contains(u, "swlive114") {
			hasFallback114 = true
		}
		if strings.Contains(u, magnetE29Hash) {
			hasFallbackE29Mag = true
		}
	}
	if !hasFallback114 || !hasFallbackE29Mag {
		t.Fatalf("expected automatic fallback to swlive114 and E29 magnet, got forwarded=%v", gotForwarded)
	}

	// 2. Subsequent Search() MUST automatically exclude cached dead shares (Matched=false)!
	sres, err := svc.Search(ctx, SearchRequest{Query: "小城良方", Sources: []string{"pansou"}})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	for _, it := range sres.Items {
		if it.InfoHash == "115:swdead29" && (it.Matched || !strings.Contains(it.FilterReason, "失效")) {
			t.Fatalf("expected cached dead share swdead29 to be excluded in Search, got %+v", it)
		}
	}

	// 3. Existing subscription recovery (simulates live rss-094f632b8d74):
	//    E28 had a failed 115 share + a previously 'skipped' 4K magnet; CheckSubscription MUST unlock E28 magnet!
	legacySub := &store.RSSSubscription{
		ID:             "rss-legacy-test",
		Name:           "小城良方-旧订阅恢复",
		Query:          "小城良方",
		Sources:        []string{"pansou"},
		ExcludeBatch:   true,
		TMDBKind:       "tv",
		TMDBID:         999124,
		DeliveryTarget: "cms",
		Enabled:        true,
	}
	if err := st.PutRSSSubscription(ctx, legacySub); err != nil {
		t.Fatal(err)
	}
	// Mark 19-20 organized, E29 organized, E28 115 share FAILED, and E28 magnet previously SKIPPED!
	for _, ri := range []*store.RSSItem{
		{ID: "ri-1", SubscriptionID: legacySub.ID, InfoHash: "115:swlive20", Title: "19-20", Season: 1, Episode: 19, EpisodeEnd: 20, Status: "organized"},
		{ID: "ri-2", SubscriptionID: legacySub.ID, InfoHash: magnetE29Hash, Title: "E29", Season: 1, Episode: 29, EpisodeEnd: 29, Status: "organized"},
		{ID: "ri-3", SubscriptionID: legacySub.ID, InfoHash: "115:swdead28", Title: "E28 115", Season: 1, Episode: 28, EpisodeEnd: 28, Status: "failed", Error: "share receive: 链接已过期"},
		{ID: "ri-4", SubscriptionID: legacySub.ID, InfoHash: magnetE28Hash, Title: "E28 4K", Season: 1, Episode: 28, EpisodeEnd: 28, Status: "skipped"},
	} {
		if err := st.PutRSSItem(ctx, ri); err != nil {
			t.Fatal(err)
		}
	}

	mu.Lock()
	forwardedURLs = nil
	mu.Unlock()

	sumRec, err := svc.CheckSubscription(ctx, legacySub.ID)
	if err != nil {
		t.Fatalf("CheckSubscription recovery failed: %v", err)
	}
	if sumRec.Submitted != 1 {
		t.Fatalf("expected legacy subscription to recover and submit previously-skipped E28 magnet (1 item), got %+v", sumRec)
	}
	mu.Lock()
	recForwarded := append([]string(nil), forwardedURLs...)
	mu.Unlock()
	if len(recForwarded) != 1 || !strings.Contains(recForwarded[0], magnetE28Hash) {
		t.Fatalf("expected E28 magnet forwarded on recovery, got %v", recForwarded)
	}

	// 4. Manual PushToCMS must also exclude expired 115 links before hitting CMS!
	mu.Lock()
	forwardedURLs = nil
	mu.Unlock()
	cmsRes, err := svc.PushToCMS(ctx, []CMSPushItem{
		{Title: "Dead E29", URL: "https://115cdn.com/s/swdead29?password=t58d", Kind: "share115"},
		{Title: "Live E20", URL: "https://115cdn.com/s/swlive20?password=uff2", Kind: "share115"},
	})
	if err != nil {
		t.Fatalf("PushToCMS returned unexpected error: %v", err)
	}
	if cmsRes.Submitted != 1 || cmsRes.Failed != 1 || cmsRes.Results[0].OK || !cmsRes.Results[1].OK {
		t.Fatalf("expected PushToCMS to pre-filter dead share and only forward alive share, got %+v", cmsRes)
	}
}
