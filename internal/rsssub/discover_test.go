package rsssub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type fakeDiscoverTMDB struct {
	searchCands []tmdb.Candidate
	discoverMap map[string][]tmdb.Candidate
	detailsMap  map[string]*tmdb.Details
	detailCalls int
}

func (f *fakeDiscoverTMDB) Search(ctx context.Context, query string) ([]tmdb.Candidate, error) {
	return f.searchCands, nil
}
func (f *fakeDiscoverTMDB) Details(ctx context.Context, kind string, id int64) (*tmdb.Details, error) {
	f.detailCalls++
	return f.detailsMap[kind+":"+itoa64(id)], nil
}
func (f *fakeDiscoverTMDB) Season(ctx context.Context, id int64, number int) (*tmdb.SeasonDetails, error) {
	return nil, nil
}
func (f *fakeDiscoverTMDB) DiscoverList(ctx context.Context, category string, page int) ([]tmdb.Candidate, error) {
	return f.discoverMap[category], nil
}

func TestExtractDoubanID(t *testing.T) {
	cases := map[string]string{
		"https://movie.douban.com/subject/36675942/":            "36675942",
		"https://m.douban.com/movie/subject/36675942/?from=hot": "36675942",
		"douban:36675942":                      "36675942",
		"小城良方":                                 "",
		"https://movie.douban.com/subject/12/": "",
	}
	for in, want := range cases {
		if got := extractDoubanID(in); got != want {
			t.Fatalf("extractDoubanID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDiscoverMediaAndDetailEnrichment(t *testing.T) {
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

	// Seed an existing subscription and local library episodes for tv:285625
	if err := st.PutRSSSubscription(ctx, &store.RSSSubscription{
		ID: "rss-existing", Name: "小城良方", Query: "小城良方",
		TMDBKind: "tv", TMDBID: 285625, Season: 1, Enabled: true, LastStatus: "up_to_date",
	}); err != nil {
		t.Fatal(err)
	}
	for ep := 1; ep <= 12; ep++ {
		if err := st.PutLink(ctx, store.MediaLink{
			RemoteID: "r-" + itoa64(int64(ep)), Kind: "tv", TMDBID: 285625, Season: 1, Episode: ep,
		}); err != nil {
			t.Fatal(err)
		}
	}

	fake := &fakeDiscoverTMDB{
		discoverMap: map[string][]tmdb.Candidate{
			"cn_tv": {
				{Kind: "tv", ID: 285625, Title: "小城良方", Year: 2026, Rating: 8.2, PosterPath: "/p1.jpg"},
				{Kind: "tv", ID: 999999, Title: "未订阅新剧", Year: 2026, Rating: 7.9, PosterPath: "/p2.jpg"},
			},
		},
		searchCands: []tmdb.Candidate{
			{Kind: "tv", ID: 285625, Title: "小城良方", Year: 2026, Rating: 8.2, PosterPath: "/p1.jpg"},
		},
		detailsMap: map[string]*tmdb.Details{
			"tv:285625": {
				Kind: "tv", ID: 285625, Title: "小城良方", Year: 2026, Rating: 8.2,
				IMDbID: "tt1234567", Status: "Returning Series", InProduction: true, EpisodeCount: 29,
				PosterPath:   "/p1.jpg",
				BackdropPath: "/b1.jpg",
				LastEpisode:  &tmdb.EpisodeBrief{Season: 1, Episode: 18, AirDate: "2026-11-15"},
				NextEpisode:  &tmdb.EpisodeBrief{Season: 1, Episode: 19, AirDate: "2026-11-16"},
				Seasons: []tmdb.SeasonSummary{
					{Number: 0, EpisodeCount: 3, Title: "特别篇"},
					{Number: 1, EpisodeCount: 29, Title: "第 1 季"},
				},
			},
		},
	}

	svc := NewService(st, nil, nil, nil)
	svc.TMDB = fake

	// 1. Discovery wall enriches subscribed + local library counts
	wall, err := svc.DiscoverMedia(ctx, DiscoverRequest{Source: "tmdb_cn_tv"})
	if err != nil {
		t.Fatalf("DiscoverMedia failed: %v", err)
	}
	if len(wall.Items) != 2 {
		t.Fatalf("expected 2 discover items, got %d", len(wall.Items))
	}
	if !wall.Items[0].Subscribed || wall.Items[0].SubscriptionID != "rss-existing" || wall.Items[0].LibraryEpisodes != 12 {
		t.Fatalf("expected subscribed + 12 library episodes on item[0], got %+v", wall.Items[0])
	}
	if wall.Items[1].Subscribed || wall.Items[1].LibraryEpisodes != 0 {
		t.Fatalf("expected item[1] unsubscribed and 0 lib eps, got %+v", wall.Items[1])
	}

	// 2. Detail view resolves seasons (excluding specials), library_by_season, and existing_subscriptions
	det, err := svc.GetDiscoverDetail(ctx, DiscoverDetailRequest{Kind: "tv", TMDBID: 285625})
	if err != nil {
		t.Fatalf("GetDiscoverDetail failed: %v", err)
	}
	if !det.TMDBResolved || det.Title != "小城良方" || det.SuggestedSeason != 1 || det.LibraryBySeason[1] != 12 {
		t.Fatalf("unexpected discover detail: %+v", det)
	}
	if len(det.Seasons) != 1 || det.Seasons[0].Number != 1 {
		t.Fatalf("expected Season 0 specials filtered out, got %+v", det.Seasons)
	}
	if len(det.ExistingSubscriptions) != 1 || det.ExistingSubscriptions[0].ID != "rss-existing" {
		t.Fatalf("expected existing subscription attached, got %+v", det.ExistingSubscriptions)
	}

	// 3. Resolve Douban title+year -> TMDB ID
	cand := svc.resolveDoubanToTMDB(ctx, "小城良方", "", nil, 2026, "tv")
	if cand == nil || cand.ID != 285625 {
		t.Fatalf("expected Douban -> TMDB resolution to hit 285625, got %+v", cand)
	}

	// 4. Second GetDiscoverDetail call hits metadata cache (zero extra TMDB.Details calls)
	// while still reflecting newly added local library episodes in real time via ListLinksByTMDB!
	callsBefore := fake.detailCalls
	if err := st.PutLink(ctx, store.MediaLink{
		RemoteID: "r-13", Kind: "tv", TMDBID: 285625, Season: 1, Episode: 13,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutLink(ctx, store.MediaLink{
		RemoteID: "r-other", Kind: "tv", TMDBID: 777777, Season: 1, Episode: 1,
	}); err != nil {
		t.Fatal(err)
	}
	det2, err := svc.GetDiscoverDetail(ctx, DiscoverDetailRequest{Kind: "tv", TMDBID: 285625})
	if err != nil {
		t.Fatalf("cached GetDiscoverDetail failed: %v", err)
	}
	if fake.detailCalls != callsBefore {
		t.Fatalf("expected cached detail to skip TMDB.Details, calls went %d -> %d", callsBefore, fake.detailCalls)
	}
	if det2.IMDbID != "tt1234567" || det2.LibraryBySeason[1] != 13 || det2.LibraryTotalEpisodes != 13 {
		t.Fatalf("expected live local library count 13 on cached detail, got %+v", det2)
	}

	// 5. AsyncSeed CreateSubscription returns immediately with checking status
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<rss><channel></channel></rss>"))
	}))
	defer feed.Close()
	sub, _, err := svc.CreateSubscription(ctx, CreateSubscriptionRequest{
		Name:            "未订阅新剧 · 4K",
		Query:           "未订阅新剧",
		TMDBKind:        "tv",
		TMDBID:          999999,
		TMDBTitle:       "未订阅新剧",
		Season:          1,
		MinResolution:   2160,
		IntervalMinutes: 60,
		SeedMode:        "download_all",
		AsyncSeed:       true,
		CustomURL:       feed.URL,
	})
	if err != nil {
		t.Fatalf("CreateSubscription(AsyncSeed) failed: %v", err)
	}
	if sub.LastStatus != "checking" {
		t.Fatalf("expected initial status checking for AsyncSeed, got %q", sub.LastStatus)
	}
	// Join the background seed before closing its temporary store and HTTP server.
	for deadline := time.Now().Add(5 * time.Second); ; {
		saved, err := st.GetRSSSubscription(ctx, sub.ID)
		if err != nil {
			t.Fatal(err)
		}
		if saved.LastStatus != "checking" {
			if saved.LastStatus == "error" {
				t.Fatal("mock seed failed")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for mock seed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSplitMediaYear(t *testing.T) {
	for _, tc := range []struct {
		query, base string
		year        int
	}{
		{"怒火救援 2026", "怒火救援", 2026},
		{"怒火救援(2004)", "怒火救援", 2004},
		{"怒火救援 （1987）", "怒火救援", 1987},
		{"Man on Fire [2004]", "Man on Fire", 2004},
		{"1917", "1917", 0},
		{" 2012 ", "2012", 0},
		{"1917 (2019)", "1917", 2019},
		{"2012 2009", "2012", 2009},
		{"电影1900", "电影", 1900},
		{"电影.2039", "电影", 2039},
		{"电影 1899", "电影 1899", 0},
		{"电影 2040", "电影 2040", 0},
		{"电影 20260315", "电影 20260315", 0},
		{"(2026)", "(2026)", 0},
	} {
		base, year := splitMediaYear(tc.query)
		if base != tc.base || year != tc.year {
			t.Errorf("splitMediaYear(%q) = %q, %d; want %q, %d", tc.query, base, year, tc.base, tc.year)
		}
	}
}

func TestMergeDiscoverRemakes(t *testing.T) {
	cands := remakeCandidates()
	db := DiscoverItem{Source: "douban", Kind: "movie", DoubanID: "100226", Year: 2026, Title: "《怒火救援》", PosterURL: "poster"}
	// A new Douban-only movie must neither disappear nor be attached to an older TMDB result.
	items := mergeDiscoverItems(cands[:2], []DiscoverItem{db}, "")
	if len(items) != 3 || items[0].DoubanID != "" || items[1].DoubanID != "" || items[2].TMDBID != 0 || items[2].Year != 2026 {
		t.Fatalf("new remake was merged into an older movie: %+v", items)
	}
	items = mergeDiscoverItems(cands, []DiscoverItem{db, db}, "")
	if len(items) != 3 || items[2].DoubanID != db.DoubanID || items[2].PosterURL != db.PosterURL {
		t.Fatalf("missing exact-year enrichment or duplicate suggestion: %+v", items)
	}
	db.Kind = "tv"
	if items := mergeDiscoverItems(cands, []DiscoverItem{db}, ""); len(items) != 4 || items[3].Kind != "tv" {
		t.Fatalf("combined TV and movie: %+v", items)
	}
	db.Kind, db.Year = "movie", 0
	if items := mergeDiscoverItems(cands, []DiscoverItem{db}, ""); len(items) != 4 || items[3].TMDBID != 0 {
		t.Fatalf("ambiguous yearless suggestion attached to a random version: %+v", items)
	}
	if items := mergeDiscoverItems(cands[:1], []DiscoverItem{db}, ""); len(items) != 1 || items[0].Year != 2004 || items[0].DoubanID != db.DoubanID {
		t.Fatalf("unique weak match: %+v", items)
	}
	db.Year, cands[0].Year = 2004, 0
	if items := mergeDiscoverItems(cands[:1], []DiscoverItem{db}, ""); len(items) != 1 || items[0].Year != 2004 || items[0].DoubanID != db.DoubanID {
		t.Fatalf("missing TMDB year not filled: %+v", items)
	}
	other := db
	other.Year, other.DoubanID = 2026, "100227"
	if items := mergeDiscoverItems(cands[:1], []DiscoverItem{db, other}, ""); len(items) != 3 || items[0].Year != 0 || items[0].DoubanID != "" {
		t.Fatalf("undated TMDB entry bound to an arbitrary remake: %+v", items)
	}
	cands[0].Year = 2004
	other.Year = 0
	if items := mergeDiscoverItems(cands[:1], []DiscoverItem{other, db}, ""); len(items) != 2 || items[0].DoubanID != db.DoubanID {
		t.Fatalf("weak match stole exact year match: %+v", items)
	}
}

func TestDiscoverOrdering(t *testing.T) {
	items := []DiscoverItem{
		{Title: "怒火救援外传", Year: 2026, TMDBID: 1, Rating: 9, PosterPath: "/1"},
		{Title: "怒火救援", Year: 2004, TMDBID: 2, Rating: 8, PosterPath: "/2"},
		{Title: "怒火救援", Year: 2026, TMDBID: 3},
		{Title: "怒火救援", Year: 1987, TMDBID: 4},
		{Title: "怒火救援", Year: 2004, TMDBID: 5, Rating: 7, PosterPath: "/5"},
	}
	sortMediaResults(items, "怒火救援", 0)
	for i, id := range []int64{2, 5, 3, 4, 1} {
		if items[i].TMDBID != id {
			t.Fatalf("default order: %+v", items)
		}
	}
	sortMediaResults(items, "怒火救援", 2026)
	for i, id := range []int64{3, 2, 5, 4, 1} {
		if items[i].TMDBID != id {
			t.Fatalf("explicit year order: %+v", items)
		}
	}
}

func TestDiscoverDoubanOnlyRemakeDoesNotResolveOldTMDB(t *testing.T) {
	ctx := t.Context()
	st := newTestStore(t)
	if err := st.PutRSSSubscription(ctx, &store.RSSSubscription{
		ID: "old", TMDBID: 204, TMDBKind: "movie", Name: "怒火救援", Query: "怒火救援", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, nil, nil, nil)
	svc.TMDB = &fakeTMDBClient{
		search: map[string][]tmdb.Candidate{"怒火救援": remakeCandidates()[:2]},
		details: map[int64]*tmdb.Details{
			204: {Kind: "movie", ID: 204, Title: "怒火救援", Year: 2004, IMDbID: "tt0328107"},
		},
	}
	const dbID = "99100226"
	svc.doubanSubjectCache = map[string]doubanSubjectCacheEntry{
		dbID: {
			subject:   &doubanSubject{ID: dbID, Title: "怒火救援", Year: "2026", Type: "movie"},
			fetchedAt: time.Now(),
		},
	}
	res, err := svc.SearchMedia(ctx, DiscoverRequest{Query: "douban:" + dbID})
	if err != nil || len(res.Items) != 1 || res.Items[0].Year != 2026 || res.Items[0].TMDBID != 0 || res.Items[0].Subscribed {
		t.Fatalf("Douban-only movie: %+v, err=%v", res, err)
	}
	// The detail's initial parallel lookup knows the title but not the year yet.
	det, err := svc.GetDiscoverDetail(ctx, DiscoverDetailRequest{Kind: "movie", Title: "怒火救援", DoubanID: dbID})
	if err != nil || det.Year != 2026 || det.TMDBID != 0 || det.IMDbID != "" || det.TMDBResolved || len(det.ExistingSubscriptions) != 0 {
		t.Fatalf("unexpected mapping to older movie: %+v, err=%v", det, err)
	}
	// An old tab can still send a stale pair of IDs. Trust the explicit TMDB
	// identity, but don't display or cache the unrelated Douban association.
	det, err = svc.GetDiscoverDetail(ctx, DiscoverDetailRequest{Kind: "movie", TMDBID: 204, DoubanID: dbID})
	if err != nil || det.Year != 2004 || det.DoubanID != "" || det.IMDbID != "tt0328107" {
		t.Fatalf("stale pair of IDs: %+v, err=%v", det, err)
	}
	if _, _, ok := svc.getCachedDoubanTMDB(dbID); ok {
		t.Fatal("cached a disproven mapping")
	}
}

func TestUndatedCandidateCannotOverrideKnownRemakeYear(t *testing.T) {
	svc := NewService(nil, nil, nil, nil)
	svc.TMDB = &fakeTMDBClient{
		search: map[string][]tmdb.Candidate{
			"怒火救援": {{Kind: "movie", ID: 204, Title: "怒火救援"}},
		},
		details: map[int64]*tmdb.Details{
			204: {Kind: "movie", ID: 204, Year: 2004, Title: "怒火救援", IMDbID: "tt0328107"},
		},
	}
	detail, err := svc.GetDiscoverDetail(t.Context(), DiscoverDetailRequest{Kind: "movie", Title: "怒火救援", Year: 2026})
	if err != nil || detail.Year != 2026 || detail.TMDBResolved || detail.TMDBID != 0 || detail.IMDbID != "" {
		t.Fatalf("details attached the wrong version: %+v, err=%v", detail, err)
	}
	var spec FilterSpec
	meta := svc.resolveSearchTMDB(t.Context(), SearchRequest{Query: "怒火救援 (2026)", AutoMatchTMDB: true}, &spec)
	if meta.matched != nil || meta.imdbID != "" || spec.TMDBID != 0 || !spec.yearMismatch(2004) {
		t.Fatalf("unrelated identity retained in feed request: %+v, %+v", meta, spec)
	}
}
