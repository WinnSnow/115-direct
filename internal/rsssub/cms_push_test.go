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

	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/wecom"
)

func TestCMSPushWeComForwardAndReceipt(t *testing.T) {
	rawKey := bytes.Repeat([]byte{0x2b}, 32)
	aesKey := strings.TrimRight(base64.StdEncoding.EncodeToString(rawKey), "=")
	corpID := "ww_cms_corp_test"
	sigToken := "cms_wecom_sig_token"

	var decryptedContent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/wx/message" && r.Method == http.MethodPost {
			if r.URL.Query().Get("source") != "wx" {
				t.Errorf("expected preserved query param source=wx, got %q", r.URL.RawQuery)
			}
			body, _ := io.ReadAll(r.Body)
			var env struct {
				Encrypt string `xml:"Encrypt"`
			}
			if err := xml.Unmarshal(body, &env); err != nil || env.Encrypt == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			gotSig := r.URL.Query().Get("msg_signature")
			wantSig := wecom.Signature(sigToken, r.URL.Query().Get("timestamp"), r.URL.Query().Get("nonce"), env.Encrypt)
			if gotSig != wantSig {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			plain, err := wecom.Decrypt(aesKey, corpID, env.Encrypt)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var msg struct {
				Content string `xml:"Content"`
			}
			_ = xml.Unmarshal(plain, &msg)
			decryptedContent = msg.Content
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("success"))
			return
		}
		if r.URL.Path == "/api/share_down/list" && r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":  200,
				"total": 1076,
				"data": []map[string]any{
					{
						"share_id":   "swlsevz3zrk",
						"share_pwd":  "t58d",
						"share_name": "流浪地球2 2023 4K",
						"status":     1,
						"remark":     "",
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	cfg := ExternalSourcesConfig{
		CMSEnabled:     true,
		CMSMode:        "wecom_forward",
		CMSForwardURL:  srv.URL + "/api/wx/message?source=wx",
		CMSWeComCorpID: corpID,
		CMSWeComToken:  sigToken,
		CMSWeComAESKey: aesKey,
	}

	health := CheckCMSPushConfig(context.Background(), srv.Client(), cfg)
	if !health.OK || health.TotalRecords != 1076 {
		t.Fatalf("expected healthy wecom_forward CMS with 1076 records, got %+v", health)
	}

	target := "https://115cdn.com/s/swlsevz3zrk?password=t58d"
	res, err := PushItemsToCMSConfig(context.Background(), srv.Client(), cfg, []CMSPushItem{
		{Title: "流浪地球2", URL: target, Kind: "share115"},
	})
	if err != nil {
		t.Fatalf("PushItemsToCMSConfig failed: %v", err)
	}
	if decryptedContent != target {
		t.Fatalf("expected CMS to decrypt %q, got %q", target, decryptedContent)
	}
	if !res.OK || res.Submitted != 1 || res.Results[0].Status != "success" || !strings.Contains(res.Results[0].Message, "流浪地球2") {
		t.Fatalf("expected enriched success receipt from CMS, got %+v", res)
	}
}

func TestCMSPushAndHealth(t *testing.T) {
	var received []map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && r.Method == http.MethodGet {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
			return
		}
		if r.URL.Path == "/api/cloud/add_share_down_by_token" && r.Method == http.MethodPost {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			received = append(received, body)
			if body["token"] != "cloud_media_sync" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "msg": "token 无效"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "msg": "添加转存下载任务成功"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	health := CheckCMSPush(context.Background(), srv.Client(), srv.URL, "cloud_media_sync")
	if !health.OK {
		t.Fatalf("expected CMS health OK, got %+v", health)
	}

	items := []CMSPushItem{
		{Title: "流浪地球2 4K", URL: "https://115cdn.com/s/swlsevz3zrk?password=t58d", Kind: "share115"},
		{Title: "沧元图 107", URL: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567", Kind: "magnet"},
	}
	res, err := PushItemsToCMS(context.Background(), srv.Client(), srv.URL, "cloud_media_sync", items)
	if err != nil {
		t.Fatalf("PushItemsToCMS failed: %v", err)
	}
	if !res.OK || res.Submitted != 2 || res.Failed != 0 {
		t.Fatalf("unexpected push summary: %+v", res)
	}
	if len(received) != 2 || received[0]["url"] != items[0].URL || received[1]["url"] != items[1].URL {
		t.Fatalf("unexpected payloads received by CMS: %+v", received)
	}

	// Bad token should report failure cleanly
	bad, err := PushItemsToCMS(context.Background(), srv.Client(), srv.URL, "wrong_tok", items[:1])
	if err != nil {
		t.Fatalf("unexpected transport err: %v", err)
	}
	if bad.OK || bad.Failed != 1 || bad.Results[0].Error == "" {
		t.Fatalf("expected clean error result on bad token, got %+v", bad)
	}
}

func TestRotatingShareCodesDedupeAndCMSChase(t *testing.T) {
	// 1. Verify parser on real 小城良方 titles
	p1 := ParseRelease("小城良方 (2026) S01E29 ✨4K WEB-DL DDP 5 1", 0, 0)
	if !p1.HasEpisode || p1.Season != 1 || p1.Episode != 29 || p1.IsBatch || p1.Quality.Resolution != 2160 {
		t.Fatalf("unexpected parse for S01E29: %+v", p1)
	}
	p2 := ParseRelease("小城良方 (2026) 1-18", 0, 0)
	if !p2.HasEpisode || p2.Season != 1 || p2.Episode != 1 || p2.EpisodeEnd != 18 || !p2.IsBatch {
		t.Fatalf("unexpected parse for 1-18 pack: %+v", p2)
	}
	p3 := ParseRelease("小城良方 (2026) 19-20", 0, 0)
	if !p3.HasEpisode || p3.Season != 1 || p3.Episode != 19 || p3.EpisodeEnd != 20 || p3.IsBatch {
		t.Fatalf("unexpected parse for 19-20 drop: %+v", p3)
	}
	p4 := ParseRelease("小城良方 更至24集 4K", 0, 0)
	if !p4.HasEpisode || p4.Season != 1 || p4.Episode != 1 || p4.EpisodeEnd != 24 || !p4.IsBatch {
		t.Fatalf("unexpected parse for 更至24集: %+v", p4)
	}

	// 2. End-to-end subscription chasing to CMS with DIFFERENT 115 share codes every time!
	vault, err := secure.LoadOrCreate(filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	rawKey := bytes.Repeat([]byte{0x3a}, 32)
	aesKey := strings.TrimRight(base64.StdEncoding.EncodeToString(rawKey), "=")
	corpID := "ww_cms_chase"
	sigToken := "cms_tok_chase"

	var mu sync.Mutex
	round := 1
	forwardedURLs := []string{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search":
			mu.Lock()
			curRound := round
			mu.Unlock()
			var items []map[string]any
			if curRound == 1 {
				// Round 1: Real 小城良方 pattern — early E01-E13 only exist inside batch pack "1-18",
				// while singles start at E18/E19/E20 (and E20 is reposted by 2 different share codes!)
				items = []map[string]any{
					{"url": "https://115cdn.com/s/swpack118?password=qs14", "note": "🎬 小城良方 (2026) 1-18", "datetime": "2026-10-29T17:14:57Z", "source": "tg:QukanMovie"},
					{"url": "https://115cdn.com/s/swpack114?password=n4f7", "note": "🎬 小城良方 (2026) 1-14", "datetime": "2026-10-27T05:19:43Z", "source": "tg:QukanMovie"},
					{"url": "https://115cdn.com/s/swep20aaa?password=1111", "note": "小城良方 (2026) S01E20 4K", "datetime": "2026-11-01T12:39:01Z", "source": "tg:QukanMovie"},
					{"url": "https://115cdn.com/s/swep20bbb?password=2222", "note": "小城良方 (2026) S01E20 4K", "datetime": "2026-11-01T12:35:00Z", "source": "tg:Lsp115"},
					{"url": "https://115cdn.com/s/swep19aaa?password=3333", "note": "小城良方 (2026) S01E19 4K", "datetime": "2026-11-01T12:20:00Z", "source": "tg:QukanMovie"},
					{"url": "https://115cdn.com/s/swep18aaa?password=4444", "note": "小城良方 (2026) S01E18 4K", "datetime": "2026-10-28T12:24:10Z", "source": "tg:QukanMovie"},
				}
			} else {
				// Round 2: Yet ANOTHER new share code for E20 & E15 (must BOTH skip!) + brand-new E21 with new share code (must forward!)
				items = []map[string]any{
					{"url": "https://115cdn.com/s/swep21new?password=9999", "note": "小城良方 (2026) S01E21 4K", "datetime": "2026-11-02T12:00:00Z", "source": "tg:QukanMovie"},
					{"url": "https://115cdn.com/s/swep20ccc?password=8888", "note": "小城良方 (2026) S01E20 4K", "datetime": "2026-11-02T11:00:00Z", "source": "tg:OtherCh"},
					{"url": "https://115cdn.com/s/swep15ccc?password=7777", "note": "小城良方 (2026) S01E15 4K", "datetime": "2026-11-02T10:00:00Z", "source": "tg:OtherCh"},
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"merged_by_type": map[string]any{"115": items}},
			})
		case "/share/snap":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"state": true,
				"errno": 0,
				"data": map[string]any{
					"list": []map[string]any{{"n": "episode.mkv"}},
					"shareinfo": map[string]any{
						"share_title": "小城良方",
						"share_state": 1,
						"expire_time": -1,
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

	// Create subscription with download_all + delivery_target=cms + MinResolution=0 (empty local library, ZERO manual checkboxes!)
	sub, sum1, err := svc.CreateSubscription(ctx, CreateSubscriptionRequest{
		Name:           "小城良方",
		Query:          "小城良方",
		Sources:        []string{"pansou"},
		MinResolution:  0,
		TMDBKind:       "tv",
		TMDBID:         999123,
		DeliveryTarget: "cms",
		SeedMode:       "download_all",
	})
	if err != nil {
		t.Fatalf("CreateSubscription failed: %v", err)
	}
	// Smart 1-click catch-up MUST auto-pick pack 1-18 (covering E01-E18) + E19 + E20 once = 3 transfers total!
	// Duplicate E20 (swep20bbb) AND overlapping E18 (swep18aaa) are auto-skipped!
	if sum1.Submitted != 3 || sum1.SkippedSeen != 2 {
		t.Fatalf("expected 3 smart catch-up items (1-18 pack + E19 + E20) & 2 dup/overlap skipped, got %+v", sum1)
	}

	// Round 2: CheckSubscription sees E20 & E15 reposted with brand-new share codes AND new E21!
	mu.Lock()
	round = 2
	mu.Unlock()
	sum2, err := svc.CheckSubscription(ctx, sub.ID)
	if err != nil {
		t.Fatalf("CheckSubscription failed: %v", err)
	}
	// BOTH E20 (from single) AND E15 (from 1-18 pack!) MUST be skipped despite new share codes; ONLY E21 fires!
	if sum2.Submitted != 1 || sum2.SkippedSeen != 2 {
		t.Fatalf("expected ONLY E21 forwarded & reposted E20/E15 skipped despite new share codes, got %+v", sum2)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(forwardedURLs) != 4 || !strings.Contains(forwardedURLs[0], "swpack118") || !strings.Contains(forwardedURLs[3], "swep21new") {
		t.Fatalf("unexpected CMS forwarded URLs: %+v", forwardedURLs)
	}
}
