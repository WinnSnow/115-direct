package rsssub

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type fakeTMDBLifecycleClient struct {
	details map[string]*tmdb.Details
}

func (f *fakeTMDBLifecycleClient) Search(ctx context.Context, query string) ([]tmdb.Candidate, error) {
	return nil, nil
}
func (f *fakeTMDBLifecycleClient) Details(ctx context.Context, kind string, id int64) (*tmdb.Details, error) {
	if f == nil || f.details == nil {
		return nil, nil
	}
	return f.details[kind+":"+itoa64(id)], nil
}
func (f *fakeTMDBLifecycleClient) Season(ctx context.Context, id int64, number int) (*tmdb.SeasonDetails, error) {
	return nil, nil
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	buf := [20]byte{}
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

type fakeLiveOfflinePan struct {
	pan115.Provider
	tasks []pan115.OfflineTask
}

func (f *fakeLiveOfflinePan) ListOfflineTasks(ctx context.Context, page int64) (*pan115.OfflineListResult, error) {
	return &pan115.OfflineListResult{Tasks: f.tasks, Page: 1, PageCount: 1, Total: int64(len(f.tasks))}, nil
}
func (f *fakeLiveOfflinePan) AddOfflineTasks(ctx context.Context, uris []string, targetCID string) ([]string, error) {
	return nil, nil
}
func (f *fakeLiveOfflinePan) DeleteOfflineTasks(ctx context.Context, hashes []string, deleteFiles bool) error {
	return nil
}
func (f *fakeLiveOfflinePan) ClearOfflineTasks(ctx context.Context, flag int64) error { return nil }
func (f *fakeLiveOfflinePan) CreateShare(ctx context.Context, fileIDs []string, opts pan115.CreateShareOptions) (*pan115.CreatedShare, error) {
	return &pan115.CreatedShare{
		ShareCode:     "swsub123",
		ReceiveCode:   "2026",
		ShareURL:      "https://115cdn.com/s/swsub123?password=2026",
		ShareDuration: opts.Duration,
		FileCount:     len(fileIDs),
	}, nil
}

func TestBuildSubscriptionProgressAndLiveReconcile(t *testing.T) {
	vault, err := secure.LoadOrCreate(filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	sub := &store.RSSSubscription{
		ID:       "rss-prog-1",
		Name:     "小城良方",
		Query:    "小城良方",
		TMDBKind: "tv",
		TMDBID:   285625,
		Enabled:  true,
	}
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	// Completed transfer_job whose rss_item is still marked "organizing" -> MUST reconcile live!
	job := &store.TransferJob{ID: "rss-job-done", Source: "rss", Status: "completed", Title: "小城良方 S01E23"}
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	job.Status = "completed"
	if err := st.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}

	items := []*store.RSSItem{
		{ID: "ri-19", SubscriptionID: sub.ID, InfoHash: "115:ok1920", Title: "19-20", Season: 1, Episode: 19, EpisodeEnd: 20, Status: "organized"},
		{ID: "ri-23", SubscriptionID: sub.ID, InfoHash: "ed2k:00000000000000000000000000000023", Title: "E23", Season: 1, Episode: 23, EpisodeEnd: 23, Status: "organizing", JobID: job.ID},
		{ID: "ri-24", SubscriptionID: sub.ID, InfoHash: "ed2k:00000000000000000000000000000024", Title: "E24", Season: 1, Episode: 24, EpisodeEnd: 24, Status: "downloading"},
		{ID: "ri-14", SubscriptionID: sub.ID, InfoHash: "115:skip14", Title: "E14", Season: 1, Episode: 14, EpisodeEnd: 14, Status: "skipped"},
		{ID: "ri-25", SubscriptionID: sub.ID, InfoHash: "115:fail25", Title: "E25", Season: 1, Episode: 25, EpisodeEnd: 25, Status: "failed", Error: "链接已过期"},
	}
	for _, it := range items {
		if err := st.PutRSSItem(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	// Also simulate E08..E10 already in local media library
	for ep := 8; ep <= 10; ep++ {
		if err := st.PutLink(ctx, store.MediaLink{
			RemoteID: "rem-" + string(rune('0'+ep)),
			Kind:     "tv",
			TMDBID:   285625,
			Season:   1,
			Episode:  ep,
		}); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(st, nil, nil, nil)
	list, err := svc.ListSubscriptionsWithProgress(ctx)
	if err != nil {
		t.Fatalf("ListSubscriptionsWithProgress failed: %v", err)
	}
	if len(list) != 1 || list[0].Progress == nil {
		t.Fatalf("expected 1 subscription with progress, got %+v", list)
	}
	p := list[0].Progress
	// Organized: E08,E09,E10 (library) + E19,E20 (rss_item) + E23 (reconciled live!) = 6 episodes!
	if p.TotalEpisodes != 25 || p.OrganizedEpisodes != 6 || p.DownloadingEpisodes != 1 || p.OrganizingEpisodes != 0 || p.FailedEpisodes != 1 || p.MissingEpisodes != 18 {
		t.Fatalf("unexpected progress counts: %+v", p)
	}
	if p.LatestEpisodeLabel != "S01E25" || p.LatestOrganizedLabel != "S01E23" {
		t.Fatalf("unexpected latest labels: %+v", p)
	}
	if p.Seasons[0].OrganizedRanges != "E08-E10, E19-E20, E23" {
		t.Fatalf("unexpected organized ranges: %q", p.Seasons[0].OrganizedRanges)
	}
	if p.Seasons[0].MissingRanges != "E01-E07, E11-E18, E21-E22, E25" {
		t.Fatalf("unexpected missing ranges: %q", p.Seasons[0].MissingRanges)
	}

	// Verify live offline progress (ed2k matched by URL) + 1-click subscription share!
	ed2kURL := "ed2k://|file|Small.Town.Remedy.S01E24.2160p.mkv|2810392149|430C7A451BB2A7A02B31B2F502429B2B|/"
	if err := st.PutRSSItem(ctx, &store.RSSItem{
		ID: "ri-24", SubscriptionID: sub.ID, InfoHash: "ed2k:00000000000000000000000000000024",
		Title: "E24", Magnet: ed2kURL, Season: 1, Episode: 24, EpisodeEnd: 24, Status: "downloading",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSetting(ctx, "placement:"+job.ID, map[string]any{"cid": "3578654710590080051"}); err != nil {
		t.Fatal(err)
	}
	svcLive := NewService(st, &fakeLiveOfflinePan{
		tasks: []pan115.OfflineTask{{
			InfoHash:     "9999999999999999999999999999999999999999",
			URL:          ed2kURL,
			Status:       1,
			StatusText:   "下载中",
			Percent:      64.5,
			RateDownload: 12582912,
			Peers:        8,
		}},
	}, nil, nil)
	liveList, err := svcLive.ListSubscriptionsWithProgress(ctx)
	if err != nil {
		t.Fatalf("live ListSubscriptionsWithProgress failed: %v", err)
	}
	if liveList[0].Progress.OfflineAvgPercent != 64.5 || !strings.Contains(liveList[0].Progress.ActiveSummary, "64.5%") {
		t.Fatalf("expected live ed2k percent 64.5%%, got %+v", liveList[0].Progress)
	}
	liveItems, err := svcLive.ListItemsWithProgress(ctx, sub.ID, 50)
	if err != nil {
		t.Fatalf("ListItemsWithProgress failed: %v", err)
	}
	foundLivePct := false
	for _, it := range liveItems {
		if it.ID == "ri-24" && it.OfflinePercent == 64.5 && it.OfflineSpeed == 12582912 {
			foundLivePct = true
		}
	}
	if !foundLivePct {
		t.Fatalf("expected live offline progress on ri-24, got %+v", liveItems)
	}

	created, err := svcLive.CreateSubscriptionShare(ctx, sub.ID, pan115.CreateShareOptions{Duration: 7, ReceiveCode: "2026"})
	if err != nil {
		t.Fatalf("CreateSubscriptionShare failed: %v", err)
	}
	if created.ShareURL != "https://115cdn.com/s/swsub123?password=2026" || created.ShareTitle != "小城良方" {
		t.Fatalf("unexpected subscription share: %+v", created)
	}
}

func TestTMDBLifecycleClassificationAndAutoArchive(t *testing.T) {
	vault, err := secure.LoadOrCreate(filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	// 1. Ended TV show (29/29 organized) -> auto-archived to "completed" + auto-paused
	subEnded := &store.RSSSubscription{
		ID: "sub-ended", Name: "小城良方", Query: "小城良方",
		TMDBKind: "tv", TMDBID: 285625, Enabled: true,
	}
	// 2. Ongoing TV show (Returning Series, 36 planned, 20 aired, 20/20 organized) -> "subscribing" with 16 unaired
	subOngoingOK := &store.RSSSubscription{
		ID: "sub-ongoing-ok", Name: "连载追更中", Query: "连载追更中",
		TMDBKind: "tv", TMDBID: 100001, Enabled: true,
	}
	// 3. Ongoing TV show (20 aired, only 15 organized) -> "incomplete" with 5 missing
	subOngoingMiss := &store.RSSSubscription{
		ID: "sub-ongoing-miss", Name: "缺集剧", Query: "缺集剧",
		TMDBKind: "tv", TMDBID: 100002, Enabled: true,
	}
	// 4. Ended TV show manually reopened (LastStatus="reopened") -> stays "subscribing"
	subReopened := &store.RSSSubscription{
		ID: "sub-reopened", Name: "手动恢复完结剧", Query: "手动恢复完结剧",
		TMDBKind: "tv", TMDBID: 285625, Enabled: true, LastStatus: "reopened",
	}
	for _, s := range []*store.RSSSubscription{subEnded, subOngoingOK, subOngoingMiss, subReopened} {
		if err := st.PutRSSSubscription(ctx, s); err != nil {
			t.Fatal(err)
		}
	}

	// Populate media_links for each show
	for ep := 1; ep <= 29; ep++ {
		if err := st.PutLink(ctx, store.MediaLink{
			RemoteID: "end-" + itoa64(int64(ep)), Kind: "tv", TMDBID: 285625, Season: 1, Episode: ep,
			OutputPath: "电视剧/国产剧/小城良方 (2026)/Season 01/小城良方 - S01E01.strm",
		}); err != nil {
			t.Fatal(err)
		}
	}
	for ep := 1; ep <= 20; ep++ {
		if err := st.PutLink(ctx, store.MediaLink{
			RemoteID: "ok-" + itoa64(int64(ep)), Kind: "tv", TMDBID: 100001, Season: 1, Episode: ep,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for ep := 1; ep <= 15; ep++ {
		if err := st.PutLink(ctx, store.MediaLink{
			RemoteID: "miss-" + itoa64(int64(ep)), Kind: "tv", TMDBID: 100002, Season: 1, Episode: ep,
		}); err != nil {
			t.Fatal(err)
		}
	}

	fakeTMDB := &fakeTMDBLifecycleClient{
		details: map[string]*tmdb.Details{
			"tv:285625": {
				Kind: "tv", ID: 285625, Title: "小城良方", Status: "Ended", InProduction: false,
				EpisodeCount: 29,
				LastEpisode:  &tmdb.EpisodeBrief{Season: 1, Episode: 29, Type: "finale", AirDate: "2026-11-01"},
				Seasons:      []tmdb.SeasonSummary{{Number: 1, EpisodeCount: 29}},
			},
			"tv:100001": {
				Kind: "tv", ID: 100001, Title: "连载追更中", Status: "Returning Series", InProduction: true,
				EpisodeCount: 36,
				LastEpisode:  &tmdb.EpisodeBrief{Season: 1, Episode: 20, AirDate: "2026-12-01"},
				NextEpisode:  &tmdb.EpisodeBrief{Season: 1, Episode: 21, AirDate: "2026-12-08"},
				Seasons:      []tmdb.SeasonSummary{{Number: 1, EpisodeCount: 36}},
			},
			"tv:100002": {
				Kind: "tv", ID: 100002, Title: "缺集剧", Status: "Returning Series", InProduction: true,
				EpisodeCount: 36,
				LastEpisode:  &tmdb.EpisodeBrief{Season: 1, Episode: 20, AirDate: "2026-12-01"},
				NextEpisode:  &tmdb.EpisodeBrief{Season: 1, Episode: 21, AirDate: "2026-12-08"},
				Seasons:      []tmdb.SeasonSummary{{Number: 1, EpisodeCount: 36}},
			},
		},
	}

	svc := NewService(st, nil, nil, nil)
	svc.TMDB = fakeTMDB

	list, err := svc.ListSubscriptionsWithProgress(ctx)
	if err != nil {
		t.Fatalf("ListSubscriptionsWithProgress failed: %v", err)
	}
	byID := map[string]SubscriptionWithProgress{}
	for _, it := range list {
		byID[it.ID] = it
	}

	// 1. Ended 29/29 -> completed + auto-paused & persisted
	e := byID["sub-ended"]
	if e.Progress.Lifecycle != "completed" || !e.Progress.TMDBEnded || e.Progress.TMDBTotalEpisodes != 29 || e.Enabled || e.LastStatus != "completed" {
		t.Fatalf("expected ended 29/29 auto-completed, got enabled=%v status=%q prog=%+v", e.Enabled, e.LastStatus, e.Progress)
	}
	if !strings.Contains(e.Progress.PosterURL, "tmdb_id=285625") {
		t.Fatalf("expected PosterURL with tmdb_id=285625, got %q", e.Progress.PosterURL)
	}
	persisted, err := st.GetRSSSubscription(ctx, "sub-ended")
	if err != nil || persisted.Enabled || persisted.LastStatus != "completed" {
		t.Fatalf("expected auto-archived state persisted in store, got %+v err=%v", persisted, err)
	}

	// 2. Ongoing 20/36 (all 20 aired organized) -> subscribing, 0 missing, 16 unaired
	okSub := byID["sub-ongoing-ok"]
	if okSub.Progress.Lifecycle != "subscribing" || okSub.Progress.MissingEpisodes != 0 || okSub.Progress.TMDBTotalEpisodes != 36 || okSub.Progress.TMDBAiredEpisodes != 20 {
		t.Fatalf("expected ongoing 20/20 to be subscribing, got %+v", okSub.Progress)
	}
	if okSub.Progress.NextEpisodeText != "S01E21 · 2026-12-08" {
		t.Fatalf("expected next episode text, got %q", okSub.Progress.NextEpisodeText)
	}
	if len(okSub.Progress.Seasons) != 1 || okSub.Progress.Seasons[0].UnairedCount != 16 || len(okSub.Progress.Seasons[0].Episodes) != 36 {
		t.Fatalf("expected 16 unaired & 36 cells, got %+v", okSub.Progress.Seasons)
	}
	if okSub.Progress.Seasons[0].Episodes[20].Status != "unaired" {
		t.Fatalf("expected E21 cell to be unaired, got %+v", okSub.Progress.Seasons[0].Episodes[20])
	}

	// 3. Ongoing 15/20 aired -> incomplete, 5 missing
	missSub := byID["sub-ongoing-miss"]
	if missSub.Progress.Lifecycle != "incomplete" || missSub.Progress.MissingEpisodes != 5 {
		t.Fatalf("expected ongoing 15/20 to be incomplete with 5 missing, got %+v", missSub.Progress)
	}

	// 4. Reopened ended show -> stays subscribing, NOT re-auto-archived
	re := byID["sub-reopened"]
	if re.Progress.Lifecycle != "subscribing" || !re.Enabled || re.LastStatus != "reopened" {
		t.Fatalf("expected manually reopened ended show to stay subscribing, got enabled=%v status=%q prog=%+v", re.Enabled, re.LastStatus, re.Progress)
	}
}
