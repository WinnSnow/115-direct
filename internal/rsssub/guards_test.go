package rsssub

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type fakeAlignTMDB struct {
	det    *tmdb.Details
	season *tmdb.SeasonDetails
}

func (f *fakeAlignTMDB) Search(context.Context, string) ([]tmdb.Candidate, error) { return nil, nil }
func (f *fakeAlignTMDB) Details(context.Context, string, int64) (*tmdb.Details, error) {
	return f.det, nil
}
func (f *fakeAlignTMDB) Season(context.Context, int64, int) (*tmdb.SeasonDetails, error) {
	return f.season, nil
}

func TestAutoAlignSkipsOutlierSeasonEpisode(t *testing.T) {
	d107 := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	d108 := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	client := &fakeAlignTMDB{
		det: &tmdb.Details{
			Kind:        "tv",
			ID:          229192,
			Seasons:     []tmdb.SeasonSummary{{Number: 1, EpisodeCount: 108}},
			LastEpisode: &tmdb.EpisodeBrief{Season: 1, Episode: 108, AirDate: "2026-12-19"},
		},
		season: &tmdb.SeasonDetails{
			Episodes: []tmdb.EpisodeDetails{
				{Number: 107, Date: "2026-12-12"},
				{Number: 108, Date: "2026-12-19"},
			},
		},
	}
	it38 := &SearchItem{PubDate: &d107, Parsed: ParsedRelease{HasEpisode: true, RawSeason: 3, RawEpisode: 38, Season: 3, Episode: 38}}
	it39 := &SearchItem{PubDate: &d108, Parsed: ParsedRelease{HasEpisode: true, RawSeason: 3, RawEpisode: 39, Season: 3, Episode: 39}}
	itOutlier := &SearchItem{PubDate: &d108, Parsed: ParsedRelease{HasEpisode: true, RawSeason: 3, RawEpisode: 94, Season: 3, Episode: 94}}

	mappings, _ := autoAlignItemsWithTMDB(context.Background(), client, 229192, []*SearchItem{it38, it39, itOutlier})
	if len(mappings) != 1 || mappings[0].EpisodeOffset != 69 {
		t.Fatalf("expected +69 mapping for S03, got %+v", mappings)
	}
	if it38.Parsed.Season != 1 || it38.Parsed.Episode != 107 || it39.Parsed.Season != 1 || it39.Parsed.Episode != 108 {
		t.Fatalf("expected valid items mapped to 107/108, got %+v / %+v", it38.Parsed, it39.Parsed)
	}
	if itOutlier.Parsed.Mapped || itOutlier.Parsed.Episode == 163 {
		t.Fatalf("expected outlier S03E94 NOT shifted to S01E163, got %+v", itOutlier.Parsed)
	}
}

func TestProgressClampsPhantomOutlierAndFreshChaseWindow(t *testing.T) {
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

	// Seed 108 organized episodes
	for ep := 1; ep <= 108; ep++ {
		rid := "rid-" + itoa64(int64(ep))
		if err := st.PutLink(ctx, store.MediaLink{RemoteID: rid, Kind: "tv", TMDBID: 229192, Season: 1, Episode: ep}); err != nil {
			t.Fatal(err)
		}
	}
	sub := &store.RSSSubscription{ID: "sub-cang", TMDBKind: "tv", TMDBID: 229192, Enabled: true, LastStatus: "up_to_date"}
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	// Bogus outlier item at S01E163 must NOT fabricate missing E109..E162.
	if err := st.PutRSSItem(ctx, &store.RSSItem{
		ID: "ri-out", SubscriptionID: sub.ID, InfoHash: "h163", Title: "Azure S03E94",
		Season: 1, Episode: 163, Status: "qb_handed_off",
	}); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC().Format("2006-01-02")
	detFresh := &tmdb.Details{
		Kind:        "tv",
		ID:          229192,
		Seasons:     []tmdb.SeasonSummary{{Number: 1, EpisodeCount: 109}},
		LastEpisode: &tmdb.EpisodeBrief{Season: 1, Episode: 109, AirDate: today},
	}
	svc := NewService(st, nil, nil, nil)
	svc.TMDB = &fakeAlignTMDB{det: detFresh}
	list, err := svc.ListSubscriptionsWithProgress(ctx)
	if err != nil || len(list) != 1 || list[0].Progress == nil {
		t.Fatalf("unexpected list=%+v err=%v", list, err)
	}
	prog := list[0].Progress
	if prog.MissingEpisodes != 1 {
		t.Fatalf("expected only 1 missing episode (fresh E109, no phantom E110..E162), got %d summary=%q", prog.MissingEpisodes, prog.MissingSummary)
	}
	if prog.Lifecycle != "subscribing" {
		t.Fatalf("expected freshly aired E109 to remain in subscribing, got %q", prog.Lifecycle)
	}

	// Same missing episode aired 5 days ago -> moves to incomplete.
	old := time.Now().UTC().Add(-5 * 24 * time.Hour).Format("2006-01-02")
	svc.TMDB = &fakeAlignTMDB{det: &tmdb.Details{
		Kind:        "tv",
		ID:          229192,
		Seasons:     []tmdb.SeasonSummary{{Number: 1, EpisodeCount: 109}},
		LastEpisode: &tmdb.EpisodeBrief{Season: 1, Episode: 109, AirDate: old},
	}}
	listOld, err := svc.ListSubscriptionsWithProgress(ctx)
	if err != nil || len(listOld) != 1 || listOld[0].Progress == nil {
		t.Fatalf("unexpected listOld=%+v err=%v", listOld, err)
	}
	if listOld[0].Progress.Lifecycle != "incomplete" {
		t.Fatalf("expected 5-day-old missing E109 to be incomplete, got %q", listOld[0].Progress.Lifecycle)
	}
}

func TestValidateTMDBSeasonAndEpisode(t *testing.T) {
	det := &tmdb.Details{
		Kind: "tv",
		ID:   229192,
		Seasons: []tmdb.SeasonSummary{
			{Number: 1, EpisodeCount: 108},
		},
		LastEpisode: &tmdb.EpisodeBrief{Season: 1, Episode: 108},
		NextEpisode: &tmdb.EpisodeBrief{Season: 1, Episode: 109},
	}

	if msg := validateTMDBSeasonAndEpisode(det, ParsedRelease{Season: 2, HasEpisode: false}); msg == "" {
		t.Fatalf("expected missing TMDB season 2 to be rejected")
	}
	if msg := validateTMDBSeasonAndEpisode(det, ParsedRelease{Season: 1, Episode: 163, HasEpisode: true}); msg == "" {
		t.Fatalf("expected wildly misaligned S01E163 to be rejected")
	}
	if msg := validateTMDBSeasonAndEpisode(det, ParsedRelease{Season: 1, Episode: 109, HasEpisode: true}); msg != "" {
		t.Fatalf("expected valid next episode S01E109 allowed, got %q", msg)
	}
	if msg := validateTMDBSeasonAndEpisode(det, ParsedRelease{Season: 1, Episode: 112, HasEpisode: true}); msg != "" {
		t.Fatalf("expected near-future episode S01E112 allowed, got %q", msg)
	}
}
