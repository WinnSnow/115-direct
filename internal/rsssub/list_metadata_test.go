package rsssub

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func TestSubscriptionSnapshotUsesLocalCatalog(t *testing.T) {
	ctx, st := t.Context(), newTestStore(t)
	var details, seasons, other atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/tv/42?language=zh-CN":
			details.Add(1)
			fmt.Fprint(w, `{"id":42,"name":"测试剧","status":"Returning Series","in_production":true,
				"seasons":[{"season_number":1,"episode_count":3}],
				"last_episode_to_air":{"season_number":1,"episode_number":1,"air_date":"2020-01-01"},
				"next_episode_to_air":{"season_number":1,"episode_number":2,"air_date":"2020-01-08"}}`)
		case "/tv/42/season/1?language=zh-CN":
			seasons.Add(1)
			fmt.Fprint(w, `{"season_number":1,"episodes":[{"episode_number":1,"air_date":"2020-01-01"},
				{"episode_number":2,"air_date":"2020-01-08"},{"episode_number":3,"air_date":"2099-01-01"}]}`)
		default:
			other.Add(1)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client := tmdb.New(func(context.Context) (string, error) { return "test", nil })
	client.BaseURL, client.Cache = srv.URL, st
	svc := NewService(st, nil, nil, nil)
	svc.TMDB = client
	now := time.Now()
	// Two rules for the same work must share both requests.
	for _, id := range []string{"a", "b"} {
		s := &store.RSSSubscription{ID: id, TMDBKind: "tv", TMDBID: 42, Enabled: true, SmartSchedule: true, LastCheckedAt: &now}
		if err := st.PutRSSSubscription(ctx, s); err != nil {
			t.Fatal(err)
		}
		if err := st.PutRSSItem(ctx, &store.RSSItem{ID: id, SubscriptionID: id, InfoHash: id, Season: 3, Episode: 94, Status: "failed"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, link := range []store.MediaLink{
		{RemoteID: "ok", Kind: "tv", TMDBID: 42, Season: 1, Episode: 1, EpisodeEnd: 2},
		{RemoteID: "offline", Kind: "tv", TMDBID: 42, Season: 1, Episode: 3, Unavailable: true},
		{RemoteID: "deleted", Kind: "tv", TMDBID: 42, Season: 1, Episode: 3, Deleted: "removed"},
		{RemoteID: "suppressed", Kind: "tv", TMDBID: 42, Season: 1, Episode: 3, Suppressed: "retired"},
		{RemoteID: "other", Kind: "tv", TMDBID: 43, Season: 1, Episode: 3},
		{RemoteID: "movie", Kind: "movie", TMDBID: 42},
	} {
		if err := st.PutLink(ctx, link); err != nil {
			t.Fatal(err)
		}
	}
	if links, err := st.ListRSSLinks(ctx); err != nil || len(links) != 1 || links[0].RemoteID != "ok" {
		t.Fatalf("unrelated links or duplicate joins: %v, %v", links, err)
	}
	checkPending := func() {
		t.Helper()
		rows, refresh, err := svc.ListSubscriptionsSnapshot(ctx)
		if err != nil || len(rows) != 2 || !refresh {
			t.Fatalf("cold snapshot: %d rows refresh=%t err=%v", len(rows), refresh, err)
		}
		for _, row := range rows {
			p := row.Progress
			if !p.CatalogPending || p.Lifecycle != "subscribing" || p.MissingEpisodes != 0 || p.FailedLinkCount != 1 || row.Schedule.Mode != "smart_tba" {
				t.Fatalf("cold snapshot inferred a missing season: %+v", row)
			}
		}
	}
	checkPending()
	if details.Load()+seasons.Load()+other.Load() != 0 {
		t.Fatal("snapshot attempted network access")
	}
	live, err := svc.ListSubscriptionsWithProgress(ctx)
	if err != nil || len(live) != 2 || details.Load() != 1 || seasons.Load() != 1 || other.Load() != 0 {
		t.Fatalf("unexpected live fetch counts: %d/%d/%d, err=%v", details.Load(), seasons.Load(), other.Load(), err)
	}
	before, total, err := st.CacheEntries(ctx, store.RecordFilter{})
	if err != nil || total != 2 {
		t.Fatalf("expected two cached responses, got %d, %v", total, err)
	}
	rows, refresh, err := svc.ListSubscriptionsSnapshot(ctx)
	if err != nil || refresh || len(rows) != 2 {
		t.Fatalf("warm snapshot: %d rows refresh=%t err=%v", len(rows), refresh, err)
	}
	for i, row := range rows {
		p := row.Progress
		if !reflect.DeepEqual(p, live[i].Progress) || p.CatalogPending || p.OrganizedEpisodes != 2 || p.TMDBTotalEpisodes != 3 ||
			p.MissingEpisodes != 0 || p.FailedLinkCount != 1 || p.NextEpisodeText != "S01E03 · 2099-01-01" || row.Schedule.Mode != "smart_waiting" {
			t.Fatalf("warm data differs from live data: %+v", row)
		}
	}
	if _, err = svc.ListSubscriptionsWithProgress(ctx); err != nil {
		t.Fatal(err)
	}
	after, _, err := st.CacheEntries(ctx, store.RecordFilter{})
	if err != nil || !reflect.DeepEqual(before, after) || details.Load() != 1 || seasons.Load() != 1 || other.Load() != 0 {
		t.Fatalf("warm views should neither fetch nor change hit counters/LRU: %v", err)
	}
	if _, fresh := client.CachedScheduleDetails(ctx, "tv", 42, time.Nanosecond); fresh {
		t.Fatal("max age was ignored")
	}
	// A rule scoped to a release group's nonexistent season should neither
	// create gaps nor repeatedly fetch that season from the upstream.
	scoped, err := st.GetRSSSubscription(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	scoped.Season = 3
	if err := st.PutRSSSubscription(ctx, scoped); err != nil {
		t.Fatal(err)
	}
	rows, err = svc.ListSubscriptionsWithProgress(ctx)
	if err != nil || len(rows) != 2 || other.Load() != 0 {
		t.Fatalf("looked up a non-catalog season: %v", err)
	}
	for _, row := range rows {
		if row.Progress.CatalogPending != (row.ID == "b") || row.Progress.MissingEpisodes != 0 {
			t.Fatalf("season scope not respected: %+v", row)
		}
	}
	cfg := store.DefaultCacheConfig()
	cfg.Enabled = false
	if err := st.PutSetting(ctx, "recognition", cfg); err != nil {
		t.Fatal(err)
	}
	checkPending()
}

// Return an older, still usable cached series while the live lookup fails.
type snapshotCatalog struct {
	fakeAlignTMDB
	cache *tmdb.Details
	fresh bool
}

func (c *snapshotCatalog) CachedScheduleDetails(context.Context, string, int64, time.Duration) (*tmdb.Details, bool) {
	return c.cache, c.fresh
}

func (c *snapshotCatalog) CachedScheduleSeason(context.Context, int64, int, time.Duration) (*tmdb.SeasonDetails, bool) {
	return nil, false
}

func TestSubscriptionSnapshotDoesNotArchive(t *testing.T) {
	ctx, st := t.Context(), newTestStore(t)
	s := &store.RSSSubscription{ID: "series", TMDBKind: "tv", TMDBID: 17, Enabled: true}
	if err := st.PutRSSSubscription(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := st.PutLink(ctx, schedLinks(17, 1, 1, 1)[0]); err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, nil, nil, nil)
	client := &snapshotCatalog{cache: &tmdb.Details{Kind: "tv", ID: 17, Status: "Ended",
		Seasons: []tmdb.SeasonSummary{{Number: 1, EpisodeCount: 1}}}}
	svc.TMDB = client
	for _, fresh := range []bool{false, true} {
		client.fresh = fresh
		rows, refresh, err := svc.ListSubscriptionsSnapshot(ctx)
		if err != nil || !refresh || len(rows) != 1 || rows[0].Progress.OrganizedEpisodes != 1 {
			t.Fatalf("snapshot refresh=%t err=%v", refresh, err)
		}
		if (rows[0].Progress.Lifecycle == "completed") != fresh {
			t.Fatalf("snapshot applied a stale completion: fresh=%t", fresh)
		}
		if stored, err := st.GetRSSSubscription(ctx, s.ID); err != nil || !stored.Enabled {
			t.Fatalf("read-only snapshot archived a subscription: %v", err)
		}
		full, err := svc.ListSubscriptionsWithProgress(ctx)
		if err != nil || len(full) != 1 || full[0].Progress.OrganizedEpisodes != 1 || full[0].Progress.CatalogPending {
			t.Fatalf("failed refresh lost cached details: %v", err)
		}
		if stored, err := st.GetRSSSubscription(ctx, s.ID); err != nil || stored.Enabled == fresh {
			t.Fatalf("only a fresh full result may archive a series (fresh=%t, err=%v)", fresh, err)
		}
	}
}

func TestSubscriptionSnapshotSkipsLiveJobs(t *testing.T) {
	ctx, st := t.Context(), newTestStore(t)
	sub := &store.RSSSubscription{ID: "live", Enabled: true}
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	job := &store.TransferJob{ID: "job", Source: "rss", Status: "completed"}
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	job.Status = "completed"
	if err := st.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	for _, item := range []store.RSSItem{
		{ID: "a", SubscriptionID: sub.ID, InfoHash: "job", JobID: job.ID, Season: 1, Episode: 1, Status: "organizing"},
		{ID: "b", SubscriptionID: sub.ID, InfoHash: "next", Season: 1, Episode: 2, Status: "downloading"},
	} {
		if err := st.PutRSSItem(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	pan := &fakeLiveOfflinePan{tasks: []pan115.OfflineTask{{InfoHash: "next", Percent: 80}}}
	svc := NewService(st, pan, nil, nil)
	svc.offlineSnapAt = time.Now().Add(-time.Minute)
	svc.offlineByHash = map[string]pan115.OfflineTask{"next": {Percent: 22}}
	rows, refresh, err := svc.ListSubscriptionsSnapshot(ctx)
	if err != nil || !refresh || len(rows) != 1 || rows[0].Progress.OrganizingEpisodes != 1 || rows[0].Progress.OfflineAvgPercent != 0 {
		t.Fatalf("snapshot reconciled jobs, fetched 115 or displayed stale data: %v", err)
	}
	live, err := svc.ListSubscriptionsWithProgress(ctx)
	if err != nil || len(live) != 1 || live[0].Progress.OrganizedEpisodes != 1 || live[0].Progress.OfflineAvgPercent != 80 {
		t.Fatalf("live view did not reconcile: %v", err)
	}
}
