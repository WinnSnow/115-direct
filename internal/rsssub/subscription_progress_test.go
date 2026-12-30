package rsssub

import (
	"testing"
	"time"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

// A feed's split season numbers, failed links, and a historical qB hand-off
// must not turn 109 contiguous episodes into 272 aired / 161 missing.
func TestSubscriptionProgressMergedSeason(t *testing.T) {
	sub := &store.RSSSubscription{TMDBKind: "tv", TMDBID: 229192, Enabled: true, LastStatus: "updated"}
	det := &tmdb.Details{
		Kind: "tv", ID: sub.TMDBID, Status: "Returning Series", InProduction: true,
		Seasons:     []tmdb.SeasonSummary{{Number: 0, EpisodeCount: 3}, {Number: 1, EpisodeCount: 121}},
		LastEpisode: &tmdb.EpisodeBrief{Season: 1, Episode: 108, AirDate: "2026-12-18"},
		NextEpisode: &tmdb.EpisodeBrief{Season: 1, Episode: 109, AirDate: "2026-12-25"},
	}
	items := []store.RSSItem{
		{Season: 2, Episode: 0, Status: "failed"},
		{Season: 2, Episode: 54, Status: "failed"},
		{Season: 2, Episode: 56, Status: "failed"},
		{Season: 2, Episode: 57, Status: "failed"},
		{Season: 3, Episode: 94, Status: "failed"},
		{Season: 1, Episode: 163, Status: "qb_handed_off"},
		{Season: 1, Episode: 108, Status: "organized"},
		{Season: 1, Episode: 109, Status: "qb_handed_off"},
		{Season: 1, Episode: 120, Status: "skipped"},
	}
	links := append(schedLinks(229192, 1, 1, 109), schedLinks(229192, 2, 1, 2)...)
	got := buildSubscriptionProgressFull(sub, items, links, nil, det)
	if got.Lifecycle != "subscribing" || got.MissingEpisodes != 0 || got.FailedEpisodes != 0 || got.FailedLinkCount != 5 ||
		got.TotalEpisodes != 109 || got.TMDBTotalEpisodes != 121 || got.OrganizedEpisodes != 109 ||
		len(got.Seasons) != 1 || got.Seasons[0].UnairedCount != 12 || got.OrganizedSummary != "S01 E01-E109" ||
		got.LatestOrganizedLabel != "S01E109" || got.NextEpisodeText != "" {
		t.Fatalf("status=%s known=%d planned=%d organized=%s missing=%s failed=%d next=%s", got.Lifecycle, got.TotalEpisodes, got.TMDBTotalEpisodes, got.OrganizedSummary, got.MissingSummary, got.FailedEpisodes, got.NextEpisodeText)
	}
	// The same title with an actual hole still needs attention.
	links[55].Unavailable = true
	got = buildSubscriptionProgressFull(sub, items, links, nil, det)
	if got.Lifecycle != "incomplete" || got.MissingEpisodes != 1 || got.MissingSummary != "S01 E56" {
		t.Fatalf("legitimate hole hidden: %s %s", got.Lifecycle, got.MissingSummary)
	}
	// If TMDB recognizes a second season, account for its aired episodes.
	links[55].Unavailable = false
	det.Seasons = append(det.Seasons, tmdb.SeasonSummary{Number: 2, EpisodeCount: 10})
	got = buildSubscriptionProgressFull(sub, items, links[:109], nil, det)
	if got.MissingEpisodes != 0 || got.LatestEpisodeLabel != "S01E109" || got.TMDBTotalEpisodes != 131 ||
		len(got.Seasons) != 2 || got.Seasons[1].UnairedCount != 10 {
		t.Fatalf("upcoming season became a gap or changed latest: %s %s", got.MissingSummary, got.LatestEpisodeLabel)
	}
	det.LastEpisode = &tmdb.EpisodeBrief{Season: 2, Episode: 4, AirDate: "2024-01-01"}
	det.NextEpisode = nil
	det.Seasons[1].EpisodeCount = 109
	got = buildSubscriptionProgressFull(sub, items, links, nil, det)
	if got.Lifecycle != "incomplete" || got.MissingEpisodes != 2 || got.MissingSummary != "S02 E03-E04" || got.OrganizedEpisodes != 111 {
		t.Fatalf("legitimate second season lost: %s %s", got.Lifecycle, got.MissingSummary)
	}
}

func TestProgressRealGapsAndFreshWindow(t *testing.T) {
	sub := &store.RSSSubscription{TMDBKind: "tv", TMDBID: 123, Season: 1, Enabled: true}
	today := time.Now().Format("2006-01-02")
	d := &tmdb.Details{Kind: "tv", ID: 123, Status: "Returning Series", InProduction: true,
		Seasons:     []tmdb.SeasonSummary{{Number: 1, EpisodeCount: 4}, {Number: 2, EpisodeCount: 8}},
		LastEpisode: &tmdb.EpisodeBrief{Season: 2, Episode: 1, AirDate: today},
		NextEpisode: &tmdb.EpisodeBrief{Season: 2, Episode: 2, AirDate: today},
	}
	links := schedLinks(123, 1, 1, 3)
	p := buildSubscriptionProgressFull(sub, nil, links, nil, d)
	if p.Lifecycle != "incomplete" || p.MissingSummary != "S01 E04" || p.NextEpisodeText != "" {
		t.Fatalf("fresh episode in S02 masked a hole in S01: %s %s %s", p.Lifecycle, p.MissingSummary, p.NextEpisodeText)
	}
	d.LastEpisode = &tmdb.EpisodeBrief{Season: 1, Episode: 4, AirDate: today}
	for _, tc := range []struct {
		enabled               bool
		status, episode, want string
	}{
		{true, "updated", "", "subscribing"},
		{true, "updated", "failed", "incomplete"},
		{true, "error", "", "incomplete"},
		{false, "paused", "", "incomplete"},
		{false, "completed", "", "completed"},
		{true, "updated", "downloading", "subscribing"},
		{true, "updated", "organizing", "subscribing"},
	} {
		sub.Enabled, sub.LastStatus = tc.enabled, tc.status
		items := []store.RSSItem{{Season: 1, Episode: 4, Status: tc.episode}}
		p = buildSubscriptionProgressFull(sub, items, links, nil, d)
		if p.Lifecycle != tc.want {
			t.Errorf("%+v: %s", tc, p.Lifecycle)
		}
	}
}

func TestProgressOnlyKnownSeasonAndMissingMetadata(t *testing.T) {
	sub := &store.RSSSubscription{TMDBKind: "tv", TMDBID: 234, Enabled: true}
	links := schedLinks(234, 1, 1, 2)
	items := []store.RSSItem{{Season: 1, Episode: 3, Status: "failed"}, {Season: 1, Episode: 163, Status: "qb_handed_off"}}
	for _, d := range []*tmdb.Details{nil, {Kind: "tv", ID: 234, Seasons: []tmdb.SeasonSummary{{Number: 0, EpisodeCount: 1}}}} {
		p := buildSubscriptionProgressFull(sub, items, links, nil, d)
		if p.MissingSummary != "S01 E03" || p.Lifecycle != "incomplete" || p.TotalEpisodes != 3 || p.FailedEpisodes != 1 {
			t.Fatalf("no usable catalog: %s missing=%s total=%d", p.Lifecycle, p.MissingSummary, p.TotalEpisodes)
		}
	}
	sub.Season = 2
	d := &tmdb.Details{Kind: "tv", ID: 234, Status: "Ended", Seasons: []tmdb.SeasonSummary{{Number: 1, EpisodeCount: 2}}}
	p := buildSubscriptionProgressFull(sub, items, links, nil, d)
	if p.OrganizedEpisodes != 0 || p.FailedEpisodes != 0 || p.MissingEpisodes != 0 || p.Lifecycle == "completed" {
		t.Fatalf("wrong season leaked into scoped subscription: %+v", p)
	}
}
