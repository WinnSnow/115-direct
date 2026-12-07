package rsssub

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type fakeDiscoverTMDB struct {
	searchCands []tmdb.Candidate
	discoverMap map[string][]tmdb.Candidate
	detailsMap  map[string]*tmdb.Details
}

func (f *fakeDiscoverTMDB) Search(ctx context.Context, query string) ([]tmdb.Candidate, error) {
	return f.searchCands, nil
}
func (f *fakeDiscoverTMDB) Details(ctx context.Context, kind string, id int64) (*tmdb.Details, error) {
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
		"https://movie.douban.com/subject/36675942/":               "36675942",
		"https://m.douban.com/movie/subject/36675942/?from=hot":    "36675942",
		"douban:36675942":                                          "36675942",
		"小城良方":                                                     "",
		"https://movie.douban.com/subject/12/":                     "",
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
				Status: "Returning Series", InProduction: true, EpisodeCount: 29,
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

	// 4. AsyncSeed CreateSubscription returns immediately with checking status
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
	})
	if err != nil {
		t.Fatalf("CreateSubscription(AsyncSeed) failed: %v", err)
	}
	if sub.LastStatus != "checking" {
		t.Fatalf("expected initial status checking for AsyncSeed, got %q", sub.LastStatus)
	}
}
