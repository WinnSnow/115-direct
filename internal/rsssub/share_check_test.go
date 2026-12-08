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

func TestCheckShareContentMatchesSubscription(t *testing.T) {
	// 1. Poisoned link: TV sub "塔尔萨之王" (Tulsa King, 2022) receives unrelated 1995 REMUX movie
	msg := CheckShareContentMatchesSubscription(
		ShareCheckStatus{Alive: true, Title: "通往遥远过去的阶梯 (1995)", TopNames: []string{"通往遥远过去的阶梯 (1995)"}},
		"塔尔萨之王", "Tulsa King", "tv", 2022,
	)
	if msg == "" || !strings.Contains(msg, "疑似错链") {
		t.Fatalf("expected mismatch guard to block poisoned 1995 movie, got %q", msg)
	}

	// 2. Valid TV shares: Chinese title, English title, or generic Season folder -> MUST pass
	for _, tc := range []ShareCheckStatus{
		{Alive: true, Title: "塔尔萨之王 第3季 4K", TopNames: []string{"Season 03"}},
		{Alive: true, Title: "Tulsa.King.S03E06.2160p.WEB-DL.mkv", TopNames: []string{"Tulsa.King.S03E06.2160p.WEB-DL.mkv"}},
		{Alive: true, Title: "Season 03", TopNames: []string{"01.mkv", "02.mkv"}},
		{Alive: true, Title: "【mtcang.com】视频.mp4", TopNames: []string{"【mtcang.com】视频.mp4"}},
	} {
		if got := CheckShareContentMatchesSubscription(tc, "塔尔萨之王", "Tulsa King", "tv", 2022); got != "" {
			t.Fatalf("expected valid share %q to pass, got %q", tc.Title, got)
		}
	}

	// 3. Movie sub receives unrelated TV series -> MUST block
	msg2 := CheckShareContentMatchesSubscription(
		ShareCheckStatus{Alive: true, Title: "某古装剧 全40集 S01 4K", TopNames: []string{"某古装剧.S01E01.mkv"}},
		"星际穿越", "Interstellar", "movie", 2014,
	)
	if msg2 == "" || !strings.Contains(msg2, "疑似错链") {
		t.Fatalf("expected movie mismatch guard to block unrelated TV series, got %q", msg2)
	}
}

func TestParseReleaseSeasonPacks(t *testing.T) {
	cases := []struct {
		title          string
		wantSeason     int
		wantSeasonEnd  int
		wantSeasonPack bool
		wantNonVideo   bool
		wantHasEp      bool
		wantLabel      string
		wantRes        int
	}{
		{
			title:          "塔尔萨之王 第一季和第二季",
			wantSeason:     1,
			wantSeasonEnd:  2,
			wantSeasonPack: true,
			wantLabel:      "S01-S02 全季",
		},
		{
			title:          "权力的游戏 1-8季",
			wantSeason:     1,
			wantSeasonEnd:  8,
			wantSeasonPack: true,
			wantLabel:      "S01-S08 全季",
		},
		{
			title:          "Tulsa King S01-S02 4K",
			wantSeason:     1,
			wantSeasonEnd:  2,
			wantSeasonPack: true,
			wantLabel:      "S01-S02 全季",
			wantRes:        2160,
		},
		{
			title:          "Tulsa King Season 1-2 2160p",
			wantSeason:     1,
			wantSeasonEnd:  2,
			wantSeasonPack: true,
			wantHasEp:      false,
			wantLabel:      "S01-S02 全季",
			wantRes:        2160,
		},
		{
			title:          "塔尔萨之王 全两季",
			wantSeason:     1,
			wantSeasonEnd:  2,
			wantSeasonPack: true,
			wantLabel:      "S01-S02 全季",
		},
		{
			title:          "某剧 第二十三季",
			wantSeason:     23,
			wantSeasonEnd:  23,
			wantSeasonPack: true,
			wantLabel:      "S23 全季",
		},
		{
			title:          "The Demon Hunter (沧元图) Season 2 OST [FLAC]",
			wantSeason:     2,
			wantSeasonEnd:  2,
			wantSeasonPack: false,
			wantNonVideo:   true,
		},
		{
			title:          "塔尔萨之王 第二季 更新至第六集",
			wantSeason:     2,
			wantSeasonEnd:  0,
			wantSeasonPack: false,
			wantHasEp:      true,
			wantLabel:      "S02E01-E06",
		},
		{
			title:          "塔尔萨之王三季全 (2022-11-13)",
			wantSeason:     1,
			wantSeasonEnd:  3,
			wantSeasonPack: true,
			wantLabel:      "S01-S03 全季",
		},
		{
			title:          "电视剧｜塔尔萨之王 (2022) 第3季 更新6/10集 4K SDR",
			wantSeason:     3,
			wantSeasonEnd:  0,
			wantSeasonPack: false,
			wantHasEp:      true,
			wantLabel:      "S03E01-E06",
			wantRes:        2160,
		},
	}

	for _, tc := range cases {
		got := ParseRelease(tc.title, 0, 0)
		if got.Season != tc.wantSeason || got.SeasonEnd != tc.wantSeasonEnd ||
			got.IsSeasonPack != tc.wantSeasonPack || got.IsNonVideo != tc.wantNonVideo ||
			got.HasEpisode != tc.wantHasEp || got.EpisodeLabel != tc.wantLabel ||
			got.Quality.Resolution != tc.wantRes {
			t.Fatalf("ParseRelease(%q) = %+v, want S%02d-S%02d pack=%v nonVideo=%v hasEp=%v label=%q res=%d",
				tc.title, got, tc.wantSeason, tc.wantSeasonEnd, tc.wantSeasonPack, tc.wantNonVideo, tc.wantHasEp, tc.wantLabel, tc.wantRes)
		}
	}
}

func TestFilter115SeasonPackAndResolutionDeferral(t *testing.T) {
	baseSpec := FilterSpec{
		ExcludeBatch:  true,
		MinResolution: 2160,
		TMDBKind:      "tv",
		TMDBID:        153312,
		SkipInLibrary: true,
	}
	cf, err := compileFilter(baseSpec)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 115 share unlabeled multi-season pack -> ALLOWED with deferred resolution probe!
	sharePack := SearchItem{
		Kind:     "share115",
		InfoHash: "115:swhrict3ndk",
		Title:    "塔尔萨之王 第一季和第二季",
		Parsed:   ParseRelease("塔尔萨之王 第一季和第二季", 0, 0),
	}
	cf.evaluate(&sharePack, nil, nil, nil, nil, nil)
	if !sharePack.Matched || !sharePack.Actionable || !strings.Contains(sharePack.LibraryNote, "提交前自动探测") {
		t.Fatalf("expected 115 season pack to pass with deferred probe note, got %+v", sharePack)
	}

	// 2. Magnet with exact same title -> STILL BLOCKED (BT stays strict!)
	magPack := SearchItem{
		Kind:     "magnet",
		InfoHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Title:    "塔尔萨之王 第一季和第二季",
		Parsed:   ParseRelease("塔尔萨之王 第一季和第二季", 0, 0),
	}
	cf.evaluate(&magPack, nil, nil, nil, nil, nil)
	if magPack.Matched {
		t.Fatalf("expected magnet season pack to remain blocked by ExcludeBatch, got %+v", magPack)
	}

	// 3. 115 share explicitly labeled 1080P when 4K required -> STILL BLOCKED immediately!
	share1080 := SearchItem{
		Kind:     "share115",
		InfoHash: "115:swlowres",
		Title:    "塔尔萨之王 第一季 1080P",
		Parsed:   ParseRelease("塔尔萨之王 第一季 1080P", 0, 0),
	}
	cf.evaluate(&share1080, nil, nil, nil, nil, nil)
	if share1080.Matched || !strings.Contains(share1080.FilterReason, "1080P") {
		t.Fatalf("expected explicit 1080P 115 pack to be blocked when 2160P required, got %+v", share1080)
	}

	// 4. 115 share OST FLAC -> STILL BLOCKED as non-video!
	shareOST := SearchItem{
		Kind:     "share115",
		InfoHash: "115:swost",
		Title:    "塔尔萨之王 Season 2 OST [FLAC]",
		Parsed:   ParseRelease("塔尔萨之王 Season 2 OST [FLAC]", 0, 0),
	}
	cf.evaluate(&shareOST, nil, nil, nil, nil, nil)
	if shareOST.Matched {
		t.Fatalf("expected 115 OST pack to be blocked, got %+v", shareOST)
	}

	// 5. Season filter: target Season=4 blocks S01-S02, target Season=2 allows S01-S02!
	cfS4, _ := compileFilter(FilterSpec{ExcludeBatch: true, MinResolution: 2160, TMDBKind: "tv", TMDBID: 153312, Season: 4})
	s4Check := sharePack
	cfS4.evaluate(&s4Check, nil, nil, nil, nil, nil)
	if s4Check.Matched || !strings.Contains(s4Check.FilterReason, "S04") {
		t.Fatalf("expected S01-S02 pack to be rejected for Season=4, got %+v", s4Check)
	}
	cfS2, _ := compileFilter(FilterSpec{ExcludeBatch: true, MinResolution: 2160, TMDBKind: "tv", TMDBID: 153312, Season: 2})
	s2Check := sharePack
	cfS2.evaluate(&s2Check, nil, nil, nil, nil, nil)
	if !s2Check.Matched {
		t.Fatalf("expected S01-S02 pack to be allowed for Season=2, got %+v", s2Check)
	}

	// 6. Full library coverage for S01 & S02 -> marks S01-S02 pack as in_library (not actionable)
	fullLib := &LibraryIndex{
		Kind:   "tv",
		TMDBID: 153312,
		Episodes: map[int]map[int]store.Quality{
			1: {1: {}, 2: {}},
			2: {1: {}, 2: {}},
		},
		SeasonTotals: map[int]int{1: 2, 2: 2},
	}
	inLibCheck := sharePack
	cf.evaluate(&inLibCheck, fullLib, nil, nil, nil, nil)
	if !inLibCheck.Matched || inLibCheck.LibraryStatus != "in_library" || inLibCheck.Actionable {
		t.Fatalf("expected fully covered S01-S02 pack to be in_library, got %+v", inLibCheck)
	}
}

func TestLazyPreSubmit115ShareResolutionProbe(t *testing.T) {
	vault, err := secure.LoadOrCreate(filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	rawKey := bytes.Repeat([]byte{0x5a}, 32)
	aesKey := strings.TrimRight(base64.StdEncoding.EncodeToString(rawKey), "=")
	corpID := "ww_cms_probe"
	sigToken := "cms_tok_probe"

	var mu sync.Mutex
	snapCalls := 0
	forwardedURLs := []string{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/share/snap":
			mu.Lock()
			snapCalls++
			mu.Unlock()
			sc := r.URL.Query().Get("share_code")
			cid := r.URL.Query().Get("cid")
			switch sc {
			case "sw4kpack":
				if cid == "0" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"state": true,
						"errno": 0,
						"data": map[string]any{
							"list": []map[string]any{
								{"n": "塔尔萨之王", "cid": "3083962152642412448", "fid": nil},
							},
							"shareinfo": map[string]any{
								"share_title": "塔尔萨之王",
								"share_state": 1,
								"expire_time": -1,
							},
						},
					})
				} else if cid == "3083962152642412448" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"state": true,
						"errno": 0,
						"data": map[string]any{
							"list": []map[string]any{
								{"n": "Tulsa.King.S02.COMPLETE.2160p.WEB-DL.H265", "cid": "3083962152642412449", "fid": nil},
								{"n": "Tulsa.King.S01.2160p.AMZN.WEB-DL.x265", "cid": "3083962152642412450", "fid": nil},
							},
						},
					})
				}
			case "sw1080pack":
				if cid == "0" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"state": true,
						"errno": 0,
						"data": map[string]any{
							"list": []map[string]any{
								{"n": "塔尔萨之王 S03", "cid": "999001", "fid": nil},
							},
							"shareinfo": map[string]any{
								"share_title": "塔尔萨之王 第3季",
								"share_state": 1,
								"expire_time": -1,
							},
						},
					})
				} else if cid == "999001" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"state": true,
						"errno": 0,
						"data": map[string]any{
							"list": []map[string]any{
								{"n": "Tulsa.King.S03E01.1080p.WEB-DL.mkv", "cid": "999001", "fid": "888001"},
							},
						},
					})
				}
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"state": true,
					"errno": 0,
					"data": map[string]any{
						"list": []map[string]any{{"n": "Tulsa.King.S01.2160p.mkv", "cid": "0", "fid": "777001"}},
						"shareinfo": map[string]any{
							"share_title": "塔尔萨之王 第一季",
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
							{"url": "https://115cdn.com/s/sw4kpack?password=z816", "note": "塔尔萨之王 第一季和第二季", "datetime": "2026-11-10T10:00:00Z", "source": "tg:pansou"},
							{"url": "https://115cdn.com/s/swdup1?password=abcd", "note": "塔尔萨之王 第一季", "datetime": "2026-11-09T10:00:00Z", "source": "tg:pansou"},
							{"url": "https://115cdn.com/s/sw1080pack?password=efgh", "note": "塔尔萨之王 第三季", "datetime": "2026-11-08T10:00:00Z", "source": "tg:pansou"},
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

	// 1. Search MUST make ZERO /share/snap calls (zero search latency overhead!)
	sres, err := svc.Search(ctx, SearchRequest{
		Query:         "塔尔萨之王",
		Sources:       []string{"pansou"},
		ExcludeBatch:  true,
		MinResolution: 2160,
		TMDBKind:      "tv",
		TMDBID:        153312,
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	callsDuringSearch := snapCalls
	mu.Unlock()
	if callsDuringSearch != 0 {
		t.Fatalf("Search MUST make 0 /share/snap calls, got %d", callsDuringSearch)
	}
	if sres.Stats.Matched != 3 || sres.Stats.Actionable != 3 {
		t.Fatalf("expected all 3 unlabeled 115 season packs to pass Search for lazy pre-submit check, got stats=%+v", sres.Stats)
	}

	// 2. CheckSubscription lazily probes ONLY the candidates about to be submitted:
	//    - sw4kpack (S01-S02) -> probes 1 level down -> detects 2160p -> SUBMITTED (claims S01 & S02)!
	//    - swdup1 (S01) -> already claimed by S01-S02 -> SKIPPED without probing!
	//    - sw1080pack (S03) -> probes 1 level down -> detects 1080p < 2160p -> REJECTED before transfer!
	sub := &store.RSSSubscription{
		ID:             "rss-tulsa-probe",
		Name:           "塔尔萨之王 · 4K",
		Query:          "塔尔萨之王",
		Sources:        []string{"pansou"},
		MinResolution:  2160,
		ExcludeBatch:   true,
		TMDBKind:       "tv",
		TMDBID:         153312,
		TMDBTitle:      "塔尔萨之王",
		DeliveryTarget: "cms",
		Enabled:        true,
	}
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	sum, err := svc.CheckSubscription(ctx, sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Submitted != 1 || sum.Failed != 1 {
		t.Fatalf("expected 1 submitted (sw4kpack 4K) and 1 rejected (sw1080pack 1080P), got %+v", sum)
	}
	if len(sum.Items) != 1 || sum.Items[0].QualityLabel != "4K" {
		t.Fatalf("expected submitted item to be enriched with QualityLabel=4K, got %+v", sum.Items)
	}
	mu.Lock()
	gotForwarded := append([]string(nil), forwardedURLs...)
	callsAfterCheck := snapCalls
	mu.Unlock()
	if len(gotForwarded) != 1 || !strings.Contains(gotForwarded[0], "sw4kpack") {
		t.Fatalf("expected ONLY sw4kpack forwarded to CMS, got %v", gotForwarded)
	}
	if callsAfterCheck != 4 {
		// 2 calls for sw4kpack (cid=0 + cid=dir) + 2 calls for sw1080pack (cid=0 + cid=dir); 0 calls for swdup1!
		t.Fatalf("expected exactly 4 lazy snap calls (sw4kpack + sw1080pack, skipping swdup1), got %d", callsAfterCheck)
	}

	// 3. Subsequent Search immediately filters cached sw1080pack with 0 extra HTTP requests!
	sres2, err := svc.Search(ctx, SearchRequest{
		Query:          "塔尔萨之王",
		Sources:        []string{"pansou"},
		ExcludeBatch:   true,
		MinResolution:  2160,
		TMDBKind:       "tv",
		TMDBID:         153312,
		SubscriptionID: sub.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	callsAfterSearch2 := snapCalls
	mu.Unlock()
	if callsAfterSearch2 != callsAfterCheck {
		t.Fatalf("second Search MUST make 0 extra snap calls, before=%d after=%d", callsAfterCheck, callsAfterSearch2)
	}
	for _, it := range sres2.Items {
		if it.InfoHash == "115:sw1080pack" {
			if it.Matched || !strings.Contains(it.FilterReason, "1080P") {
				t.Fatalf("expected cached sw1080pack to be filtered immediately as 1080P, got %+v", it)
			}
		}
		if it.InfoHash == "115:sw4kpack" {
			if !it.Matched || it.LibraryStatus != "seen_hash" || it.Actionable {
				t.Fatalf("expected submitted sw4kpack to be seen_hash and not actionable, got %+v", it)
			}
		}
	}
}

func TestTelegraphLsp115RollingSharesAndPreSubmitDedup(t *testing.T) {
	// 1. Verify extractTelegraphResources orders bottom (newest) <hr> block first
	//    and extractTGProgressSeason reads "📡 播出进度：🔄 更新至 S04E08" -> season 4.
	articleHTML := `<article id="_tl_editor"><h1>塔尔萨之王 (2022)<br></h1>` +
		`<p>🆔 TMDB ID：<a href="https://www.themoviedb.org/tv/153312">153312</a></p>` +
		`<p>📡 播出进度：🔄 更新至 S04E08</p>` +
		`<hr><p><strong>📂 塔尔萨之王  👤 <a href="https://t.me/juenyang">@juenyang</a></strong></p><p><a href="https://115cdn.com/s/sws04e13?password=yaf2#">🔗 查看链接</a></p>` +
		`<hr><p><strong>📂 塔尔萨之王  👤 <a href="https://t.me/juenyang">@juenyang</a></strong></p><p><a href="https://115cdn.com/s/sws04e07?password=g8d7#">🔗 查看链接</a></p>` +
		`<hr><p><strong>📂 塔尔萨之王  👤 <a href="https://t.me/juenyang">@juenyang</a></strong></p><p><a href="https://115cdn.com/s/sws04e18?password=rda1&#">🔗 查看链接</a></p></article>`
	plain := htmlTagRE.ReplaceAllString(htmlBrRE.ReplaceAllString(articleHTML, "\n"), " ")
	if got := extractTGProgressSeason(plain); got != 4 {
		t.Fatalf("expected progress season 4, got %d", got)
	}
	res := extractTelegraphResources(articleHTML, plain)
	if len(res) != 3 || res[0].key != "115:sws04e18" || res[1].key != "115:sws04e07" || res[2].key != "115:sws04e13" {
		t.Fatalf("expected newest (bottom) share first [sws04e18, sws04e07, sws04e13], got %+v", res)
	}

	// 2. End-to-end pre-submit dedup: sws04e18 (S04E01-E08 2160p) submits ONCE and claims E01-E08;
	//    older sws04e07 (S04E07) and sws04e13 (S04E01-E03) are probed as 100% covered and skipped cleanly
	//    with ZERO duplicate transfers and ZERO failed count!
	vault, err := secure.LoadOrCreate(filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	rawKey := bytes.Repeat([]byte{0x6b}, 32)
	aesKey := strings.TrimRight(base64.StdEncoding.EncodeToString(rawKey), "=")
	corpID := "ww_cms_lsp"
	sigToken := "cms_tok_lsp"

	var mu sync.Mutex
	forwarded := []string{}
	snapCalls := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/share/snap":
			mu.Lock()
			snapCalls++
			mu.Unlock()
			sc := r.URL.Query().Get("share_code")
			cid := r.URL.Query().Get("cid")
			switch sc {
			case "sws04e18":
				if cid == "0" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"state": true, "errno": 0,
						"data": map[string]any{
							"list":      []map[string]any{{"n": "Season 04", "cid": "dir18", "fid": nil}},
							"shareinfo": map[string]any{"share_title": "Season 04", "share_state": 1, "expire_time": -1},
						},
					})
				} else {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"state": true, "errno": 0,
						"data": map[string]any{
							"list": []map[string]any{
								{"n": "Tulsa.King.S04E01.2160p.WEB-DL.mkv", "cid": "dir18", "fid": "f1"},
								{"n": "Tulsa.King.S04E02.2160p.WEB-DL.mkv", "cid": "dir18", "fid": "f2"},
								{"n": "Tulsa.King.S04E03.2160p.WEB-DL.mkv", "cid": "dir18", "fid": "f3"},
								{"n": "Tulsa.King.S04E04.2160p.WEB-DL.mkv", "cid": "dir18", "fid": "f4"},
								{"n": "Tulsa.King.S04E05.2160p.WEB-DL.mkv", "cid": "dir18", "fid": "f5"},
								{"n": "Tulsa.King.S04E06.2160p.WEB-DL.mkv", "cid": "dir18", "fid": "f6"},
								{"n": "Tulsa.King.S04E07.2160p.WEB-DL.mkv", "cid": "dir18", "fid": "f7"},
								{"n": "Tulsa.King.S04E08.2160p.WEB-DL.mkv", "cid": "dir18", "fid": "f8"},
							},
						},
					})
				}
			case "sws04e07":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"state": true, "errno": 0,
					"data": map[string]any{
						"list":      []map[string]any{{"n": "Tulsa.King.S04E07.2160p.WEB-DL.mkv", "cid": "0", "fid": "f7only"}},
						"shareinfo": map[string]any{"share_title": "Tulsa.King.S04E07.2160p.WEB-DL.mkv", "share_state": 1, "expire_time": -1},
					},
				})
			case "sws04e13":
				if cid == "0" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"state": true, "errno": 0,
						"data": map[string]any{
							"list":      []map[string]any{{"n": "Season 04", "cid": "dir13", "fid": nil}},
							"shareinfo": map[string]any{"share_title": "Season 04", "share_state": 1, "expire_time": -1},
						},
					})
				} else {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"state": true, "errno": 0,
						"data": map[string]any{
							"list": []map[string]any{
								{"n": "Tulsa.King.S04E01.2160p.WEB-DL.mkv", "cid": "dir13", "fid": "g1"},
								{"n": "Tulsa.King.S04E02.2160p.WEB-DL.mkv", "cid": "dir13", "fid": "g2"},
								{"n": "Tulsa.King.S04E03.2160p.WEB-DL.mkv", "cid": "dir13", "fid": "g3"},
							},
						},
					})
				}
			}
		case "/api/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"merged_by_type": map[string]any{
						"115": []map[string]any{
							{"url": "https://115cdn.com/s/sws04e18?password=rda1", "note": "塔尔萨之王 (2022) 第4季", "datetime": "2026-12-06T09:46:35Z", "source": "tg:Lsp115"},
							{"url": "https://115cdn.com/s/sws04e07?password=g8d7", "note": "塔尔萨之王 (2022) 第4季", "datetime": "2026-12-06T09:46:35Z", "source": "tg:Lsp115"},
							{"url": "https://115cdn.com/s/sws04e13?password=yaf2", "note": "塔尔萨之王 (2022) 第4季", "datetime": "2026-12-06T09:46:35Z", "source": "tg:Lsp115"},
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
			plainMsg, err := wecom.Decrypt(aesKey, corpID, env.Encrypt)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var msg struct {
				Content string `xml:"Content"`
			}
			_ = xml.Unmarshal(plainMsg, &msg)
			mu.Lock()
			forwarded = append(forwarded, msg.Content)
			mu.Unlock()
			_, _ = w.Write([]byte("success"))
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

	sub := &store.RSSSubscription{
		ID:             "rss-tulsa-s4-dedup",
		Name:           "塔尔萨之王 · 4K",
		Query:          "塔尔萨之王",
		Sources:        []string{"pansou"},
		MinResolution:  2160,
		ExcludeBatch:   true,
		TMDBKind:       "tv",
		TMDBID:         153312,
		TMDBTitle:      "塔尔萨之王",
		DeliveryTarget: "cms",
		Enabled:        true,
	}
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}

	sum1, err := svc.CheckSubscription(ctx, sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sum1.Submitted != 1 || sum1.Failed != 0 || sum1.SkippedSeen != 2 {
		t.Fatalf("expected 1 submitted (sws04e18), 0 failed, 2 skipped as already covered, got %+v", sum1)
	}
	if len(sum1.Items) != 1 || sum1.Items[0].Season != 4 || sum1.Items[0].Episode != 1 || sum1.Items[0].EpisodeEnd != 8 || sum1.Items[0].QualityLabel != "4K" {
		t.Fatalf("expected enriched S04E01-E08 4K item, got %+v", sum1.Items)
	}
	mu.Lock()
	gotFwd := append([]string(nil), forwarded...)
	calls1 := snapCalls
	mu.Unlock()
	if len(gotFwd) != 1 || !strings.Contains(gotFwd[0], "sws04e18") {
		t.Fatalf("expected ONLY sws04e18 forwarded, got %v", gotFwd)
	}

	// Second check MUST make 0 extra snap calls because all 3 hashes are now recorded!
	sum2, err := svc.CheckSubscription(ctx, sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	calls2 := snapCalls
	mu.Unlock()
	if sum2.Submitted != 0 || sum2.Failed != 0 || calls2 != calls1 {
		t.Fatalf("expected 2nd check to be 0ms no-op (0 extra snap calls), got sum2=%+v calls %d->%d", sum2, calls1, calls2)
	}
}

func TestFilterSkipWatchedUpgradeMovieAndTV(t *testing.T) {
	cf, err := compileFilter(FilterSpec{
		SkipInLibrary:      true,
		AllowUpgrade:       true,
		SkipWatchedUpgrade: true,
		TMDBKind:           "tv",
		TMDBID:             153312,
	})
	if err != nil {
		t.Fatal(err)
	}
	libTV := &LibraryIndex{
		Kind:   "tv",
		TMDBID: 153312,
		Episodes: map[int]map[int]store.Quality{
			4: {
				6: {Resolution: 1080},
				7: {Resolution: 1080},
			},
		},
		Watched: &store.WatchedState{
			Configured: true,
			Reachable:  true,
			Episodes:   map[int]map[int]bool{4: {7: true}},
		},
	}

	// E07 watched -> must NOT upgrade!
	ep7 := SearchItem{Kind: "magnet", InfoHash: "1111111111111111111111111111111111111117", Title: "Tulsa.King.S04E07.2160p.WEB-DL", Parsed: ParseRelease("Tulsa.King.S04E07.2160p.WEB-DL", 0, 0)}
	cf.evaluate(&ep7, libTV, nil, nil, nil, nil)
	if ep7.LibraryStatus != "in_library" || ep7.Actionable || !strings.Contains(ep7.LibraryNote, "已观看") {
		t.Fatalf("expected watched S04E07 upgrade to be blocked, got %+v", ep7)
	}

	// E06 unwatched -> MUST mark upgrade!
	ep6 := SearchItem{Kind: "magnet", InfoHash: "1111111111111111111111111111111111111116", Title: "Tulsa.King.S04E06.2160p.WEB-DL", Parsed: ParseRelease("Tulsa.King.S04E06.2160p.WEB-DL", 0, 0)}
	cf.evaluate(&ep6, libTV, nil, nil, nil, nil)
	if ep6.LibraryStatus != "upgrade" || !ep6.Actionable {
		t.Fatalf("expected unwatched S04E06 upgrade to be actionable, got %+v", ep6)
	}

	// Movie watched -> must NOT upgrade!
	cfMov, _ := compileFilter(FilterSpec{SkipInLibrary: true, AllowUpgrade: true, SkipWatchedUpgrade: true, TMDBKind: "movie", TMDBID: 438631})
	libMov := &LibraryIndex{
		Kind: "movie", TMDBID: 438631, HasMovie: true, MovieBest: store.Quality{Resolution: 1080},
		Watched: &store.WatchedState{Configured: true, Reachable: true, MoviePlayed: true},
	}
	mov := SearchItem{Kind: "magnet", InfoHash: "2222222222222222222222222222222222222222", Title: "Dune.2021.2160p.REMUX", Parsed: ParseRelease("Dune.2021.2160p.REMUX", 0, 0)}
	cfMov.evaluate(&mov, libMov, nil, nil, nil, nil)
	if mov.LibraryStatus != "in_library" || mov.Actionable || !strings.Contains(mov.LibraryNote, "已观看") {
		t.Fatalf("expected watched movie upgrade to be blocked, got %+v", mov)
	}
}
