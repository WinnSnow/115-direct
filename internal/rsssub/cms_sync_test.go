package rsssub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type fakeCMSSyncPan struct {
	pan115.Provider
	shareCalls [][]string
	durations  []int
	aliveErr   error
}

func (f *fakeCMSSyncPan) CreateShare(ctx context.Context, fileIDs []string, opts pan115.CreateShareOptions) (*pan115.CreatedShare, error) {
	cp := append([]string(nil), fileIDs...)
	f.shareCalls = append(f.shareCalls, cp)
	f.durations = append(f.durations, opts.Duration)
	return &pan115.CreatedShare{
		ShareCode:     "swpack01",
		ReceiveCode:   "abcd",
		ShareURL:      "https://115cdn.com/s/swpack01?password=abcd",
		ShareDuration: opts.Duration,
		FileCount:     len(fileIDs),
	}, nil
}

func (f *fakeCMSSyncPan) SnapshotShare(ctx context.Context, rawURL, code string) (*pan115.ShareSnapshot, error) {
	if f.aliveErr != nil {
		return nil, f.aliveErr
	}
	return &pan115.ShareSnapshot{
		Title: "沧元图",
		Files: []pan115.ShareFile{{Relative: "ep109.mp4", Entry: pan115.Entry{ID: "sf1", Name: "ep109.mp4", Size: 1000}}},
	}, nil
}

func TestSyncJobToCMS(t *testing.T) {
	ctx := context.Background()
	vault, err := secure.LoadOrCreate(filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Mock CMS Jellyfin: TV 229192 already has S01E107, missing S01E108 & S01E109.
	jfDown := false
	jfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if jfDown {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		if r.Header.Get("X-Emby-Token") != "jf-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/System/Info":
			_ = json.NewEncoder(w).Encode(map[string]any{"ServerName": "CMS-JF", "Version": "10.10.0"})
		case r.URL.Path == "/Items/Counts":
			_ = json.NewEncoder(w).Encode(map[string]int{"MovieCount": 5, "SeriesCount": 2, "EpisodeCount": 40})
		case r.URL.Path == "/Users":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"Id": "u1"}})
		case r.URL.Path == "/Users/u1/Items" && r.URL.Query().Get("IncludeItemTypes") == "Series":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{{"Id": "s1", "ProviderIds": map[string]string{"Tmdb": "229192"}}},
			})
		case r.URL.Path == "/Users/u1/Items" && r.URL.Query().Get("ParentId") == "s1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{{"ParentIndexNumber": 1, "IndexNumber": 107}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer jfSrv.Close()

	// Mock CMS Open API endpoint capturing pushed URLs.
	var pushedURLs []string
	cmsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/cloud/add_share_down_by_token" {
			var body struct {
				URL string `json:"url"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			pushedURLs = append(pushedURLs, body.URL)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok"})
			return
		}
		http.NotFound(w, r)
	}))
	defer cmsSrv.Close()

	pan := &fakeCMSSyncPan{}
	svc := NewService(st, pan, nil, cmsSrv.Client())
	svc.CMSJellyfinHTTP = jfSrv.Client()
	svc.shareProbe = func(ctx context.Context, rawURL, code string) (ShareCheckStatus, bool) {
		return ShareCheckStatus{InfoHash: "115:" + code, Alive: true}, false
	}

	saved, err := svc.SaveExternalConfig(ctx, ExternalSourcesConfig{
		CMSEnabled:         true,
		CMSMode:            "open_api",
		CMSURL:             cmsSrv.URL,
		CMSToken:           "cms-tok",
		CMSAutoSyncEnabled: true,
		CMSJellyfinURL:     jfSrv.URL,
		CMSJellyfinAPIKey:  "jf-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if masked := saved.Masked(); masked.CMSJellyfinAPIKey != "********" {
		t.Fatalf("expected masked jellyfin key, got %q", masked.CMSJellyfinAPIKey)
	}
	// Preserve masked key on re-save
	saved2, err := svc.SaveExternalConfig(ctx, saved.Masked())
	if err != nil || saved2.CMSJellyfinAPIKey != "jf-secret" {
		t.Fatalf("expected masked key preserved, got %q err=%v", saved2.CMSJellyfinAPIKey, err)
	}

	// Test CheckCMSJellyfin health check
	h := svc.CheckCMSJellyfin(ctx, jfSrv.URL, "********")
	if !h.OK || h.MovieCount != 5 || h.EpisodeCount != 40 {
		t.Fatalf("unexpected health: %+v", h)
	}

	// Seed media links for E107 (already in CMS JF), E108, E109 (both missing)
	for _, ep := range []struct {
		rid string
		num int
	}{{"rid-107", 107}, {"rid-108", 108}, {"rid-109", 109}} {
		if err := st.PutLink(ctx, store.MediaLink{RemoteID: ep.rid, Kind: "tv", TMDBID: 229192, Season: 1, Episode: ep.num}); err != nil {
			t.Fatal(err)
		}
	}
	details := &tmdb.Details{Kind: "tv", ID: 229192, Title: "沧元图"}
	media := []store.MediaEntry{{RemoteID: "rid-107"}, {RemoteID: "rid-108"}, {RemoteID: "rid-109"}}

	// 1. Unreachable CMS Jellyfin skips safely
	jfDown = true
	res, err := svc.SyncJobToCMS(ctx, &store.TransferJob{ID: "j0", Source: "local"}, details, media)
	if err == nil || res.Action != "failed" || len(pan.shareCalls) != 0 || len(pushedURLs) != 0 {
		t.Fatalf("expected skip on unreachable jf, got res=%+v err=%v", res, err)
	}
	jfDown = false

	// 2. qB/GM-Team (no ShareURL): packs ONLY missing E108 & E109 into ONE 1-day share!
	res, err = svc.SyncJobToCMS(ctx, &store.TransferJob{ID: "j1", Source: "local"}, details, media)
	if err != nil || res.Action != "shared" || res.ItemCount != 2 {
		t.Fatalf("expected packed share of 2 missing eps, got res=%+v err=%v", res, err)
	}
	if len(pan.shareCalls) != 1 || !reflect.DeepEqual(pan.shareCalls[0], []string{"rid-108", "rid-109"}) {
		t.Fatalf("unexpected share fileIDs: %+v", pan.shareCalls)
	}
	if len(pan.durations) != 1 || pan.durations[0] != 1 {
		t.Fatalf("expected 1-day share duration, got %+v", pan.durations)
	}
	if !strings.Contains(res.Title, "S01E108-E109") || len(pushedURLs) != 1 || pushedURLs[0] != "https://115cdn.com/s/swpack01?password=abcd" {
		t.Fatalf("unexpected push: title=%q urls=%+v", res.Title, pushedURLs)
	}

	// 3. Re-running same episodes within 24h is deduped (no extra share/push)
	res, err = svc.SyncJobToCMS(ctx, &store.TransferJob{ID: "j2", Source: "rss"}, details, media)
	if err != nil || res.Action != "skipped" || len(pan.shareCalls) != 1 || len(pushedURLs) != 1 {
		t.Fatalf("expected dedup skip, got res=%+v err=%v shares=%d pushes=%d", res, err, len(pan.shareCalls), len(pushedURLs))
	}

	// 4. Job from original ALIVE 115 share link forwards original URL directly without calling CreateShare
	svc.shareCache.put(ShareCheckStatus{InfoHash: "115:sworig99", Alive: true})
	if err := st.PutLink(ctx, store.MediaLink{RemoteID: "rid-110", Kind: "tv", TMDBID: 229192, Season: 1, Episode: 110}); err != nil {
		t.Fatal(err)
	}
	res, err = svc.SyncJobToCMS(ctx, &store.TransferJob{
		ID:        "j3",
		Source:    "wecom",
		ShareURL:  "https://115.com/s/sworig99?password=wxyz",
		ShareCode: "wxyz",
	}, details, []store.MediaEntry{{RemoteID: "rid-110"}})
	if err != nil || res.Action != "forwarded" {
		t.Fatalf("expected forward of original share, got res=%+v err=%v", res, err)
	}
	if len(pan.shareCalls) != 1 {
		t.Fatalf("should NOT call CreateShare when original 115 share is alive, calls=%d", len(pan.shareCalls))
	}
	if len(pushedURLs) != 2 || !strings.Contains(pushedURLs[1], "sworig99") || !strings.Contains(pushedURLs[1], "password=wxyz") {
		t.Fatalf("expected original share forwarded, got %+v", pushedURLs)
	}

	// 5. Job from EXPIRED original 115 share link falls back cleanly to 1-day packed share
	svc.shareCache.put(ShareCheckStatus{InfoHash: "115:swdead01", Alive: false, Reason: "已过期"})
	if err := st.PutLink(ctx, store.MediaLink{RemoteID: "rid-111", Kind: "tv", TMDBID: 229192, Season: 1, Episode: 111}); err != nil {
		t.Fatal(err)
	}
	res, err = svc.SyncJobToCMS(ctx, &store.TransferJob{
		ID:        "j4",
		Source:    "wecom",
		ShareURL:  "https://115.com/s/swdead01?password=zzzz",
		ShareCode: "zzzz",
	}, details, []store.MediaEntry{{RemoteID: "rid-111"}})
	if err != nil || res.Action != "shared" || len(pan.shareCalls) != 2 || pan.durations[1] != 1 {
		t.Fatalf("expected fallback 1-day share on expired original link, got res=%+v err=%v calls=%+v durs=%+v", res, err, pan.shareCalls, pan.durations)
	}

	// 6. Newly created share still generating 115 file snapshot -> DO NOT push to CMS and do NOT mark dedup!
	svc.shareProbe = func(ctx context.Context, rawURL, code string) (ShareCheckStatus, bool) {
		return ShareCheckStatus{InfoHash: "115:" + code, Alive: false, Reason: "正在生成文件快照"}, true
	}
	if err := st.PutLink(ctx, store.MediaLink{RemoteID: "rid-112", Kind: "tv", TMDBID: 229192, Season: 1, Episode: 112}); err != nil {
		t.Fatal(err)
	}
	pushesBefore := len(pushedURLs)
	res, err = svc.SyncJobToCMS(ctx, &store.TransferJob{ID: "j5", Source: "local"}, details, []store.MediaEntry{{RemoteID: "rid-112"}})
	if err != nil || res.Action != "pending" || res.Reason != "share_snapshot_pending" {
		t.Fatalf("expected retry of the same snapshot, got res=%+v err=%v", res, err)
	}
	if len(pushedURLs) != pushesBefore {
		t.Fatalf("must NOT push to CMS while snapshot is generating, pushed=%d before=%d", len(pushedURLs), pushesBefore)
	}
	if active, _ := st.IsDedupActiveTTL(ctx, "cmssync:tv:229192:S01E112", CMSSyncDedupTTL); active {
		t.Fatalf("must NOT record dedup key when skipped due to pending snapshot")
	}

	// 7. Per-subscription delivery_target override:
	//    - "115" skips even when global cms_auto_sync_enabled=true
	//    - "both" syncs even when global cms_auto_sync_enabled=false
	//    - "cms" skips post-organize sync (already pushed directly)
	svc.shareProbe = func(ctx context.Context, rawURL, code string) (ShareCheckStatus, bool) {
		return ShareCheckStatus{InfoHash: "115:" + code, Alive: true}, false
	}
	if err := st.PutRSSSubscription(ctx, &store.RSSSubscription{
		ID: "sub-229192", Name: "沧元图", TMDBKind: "tv", TMDBID: 229192, DeliveryTarget: "115", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	res, err = svc.SyncJobToCMS(ctx, &store.TransferJob{ID: "j6", Source: "rss"}, details, []store.MediaEntry{{RemoteID: "rid-112"}})
	if err != nil || res.Action != "skipped" || res.Reason != "sub_115_only" {
		t.Fatalf("expected sub delivery_target=115 to skip even with global auto-sync on, got res=%+v err=%v", res, err)
	}
	// Turn global auto-sync OFF and set subscription to "both" -> MUST still sync!
	if _, err := svc.SaveExternalConfig(ctx, ExternalSourcesConfig{
		CMSEnabled:         true,
		CMSMode:            "open_api",
		CMSURL:             cmsSrv.URL,
		CMSToken:           "cms-tok",
		CMSAutoSyncEnabled: false,
		CMSJellyfinURL:     jfSrv.URL,
		CMSJellyfinAPIKey:  "jf-secret",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutRSSSubscription(ctx, &store.RSSSubscription{
		ID: "sub-229192", Name: "沧元图", TMDBKind: "tv", TMDBID: 229192, DeliveryTarget: "both", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	res, err = svc.SyncJobToCMS(ctx, &store.TransferJob{ID: "j7", Source: "rss"}, details, []store.MediaEntry{{RemoteID: "rid-112"}})
	if err != nil || res.Action != "shared" {
		t.Fatalf("expected sub delivery_target=both to sync even with global auto-sync off, got res=%+v err=%v", res, err)
	}
	if err := st.PutRSSSubscription(ctx, &store.RSSSubscription{
		ID: "sub-229192", Name: "沧元图", TMDBKind: "tv", TMDBID: 229192, DeliveryTarget: "cms", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	res, err = svc.SyncJobToCMS(ctx, &store.TransferJob{ID: "j8", Source: "rss"}, details, []store.MediaEntry{{RemoteID: "rid-112"}})
	if err != nil || res.Action != "skipped" || res.Reason != "sub_cms_only" {
		t.Fatalf("expected sub delivery_target=cms to skip post-organize sync, got res=%+v err=%v", res, err)
	}

	// Also verify CheckPublic115Share marks "正在生成文件快照" as alive=false, transient=true (never cached as dead).
	snapSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"state": false, "error": "正在生成文件快照"})
	}))
	defer snapSrv.Close()
	origEndpoint := shareSnapCheckEndpoint
	shareSnapCheckEndpoint = snapSrv.URL
	defer func() { shareSnapCheckEndpoint = origEndpoint }()
	probeSt, transient := CheckPublic115Share(ctx, snapSrv.Client(), "https://115cdn.com/s/swsnap01?password=abcd", "abcd")
	if probeSt.Alive || !transient {
		t.Fatalf("expected alive=false transient=true for snapshot pending, got st=%+v transient=%v", probeSt, transient)
	}
}

func TestCMSManualDoesNotInheritUnrelatedSubscription(t *testing.T) {
	ctx := t.Context()
	st := newTestStore(t)
	svc := NewService(st, nil, nil, nil)
	if err := st.PutRSSSubscription(ctx, &store.RSSSubscription{
		ID: "sub", TMDBID: 223386, TMDBKind: "tv", DeliveryTarget: "both", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveExternalConfig(ctx, ExternalSourcesConfig{CMSEnabled: true}); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"web", "local", "wecom"} {
		id, reason, err := svc.registerCMS(ctx, &store.TransferJob{ID: source, Source: source},
			&tmdb.Details{ID: 223386, Kind: "tv"}, []store.MediaEntry{{RemoteID: "f"}})
		if err != nil || id != "" || reason != "disabled" {
			t.Errorf("manual %s inherited another subscription: id=%s reason=%s err=%v", source, id, reason, err)
		}
	}
}
