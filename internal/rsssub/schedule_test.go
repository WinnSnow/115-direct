package rsssub

import (
	"testing"
	"time"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func schedSeason(num int, dates ...string) *tmdb.SeasonDetails {
	sd := &tmdb.SeasonDetails{Number: num}
	for i, d := range dates {
		sd.Episodes = append(sd.Episodes, tmdb.EpisodeDetails{Number: i + 1, Date: d})
	}
	return sd
}

func schedLinks(tmdbID int64, season, from, to int) []store.MediaLink {
	var out []store.MediaLink
	for ep := from; ep <= to; ep++ {
		out = append(out, store.MediaLink{RemoteID: "r", Kind: "tv", TMDBID: tmdbID, Season: season, Episode: ep, EpisodeEnd: ep, OutputPath: "/x.strm"})
	}
	return out
}

func TestEvaluateScheduleTV(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, loc)
	checked := now.Add(-30 * time.Minute)
	base := func() *store.RSSSubscription {
		return &store.RSSSubscription{ID: "s", TMDBKind: "tv", TMDBID: 153312, IntervalMinutes: 60, SmartSchedule: true, Enabled: true, LastCheckedAt: &checked, LastStatus: "up_to_date"}
	}
	returning := &tmdb.Details{Kind: "tv", ID: 153312, Status: "Returning Series", InProduction: true}
	s4 := map[int]*tmdb.SeasonDetails{4: schedSeason(4,
		"2026-10-23", "2026-10-30", "2026-11-06", "2026-11-13", "2026-11-20",
		"2026-11-27", "2026-12-04", "2026-12-11", "2026-12-18", "2026-12-25")}

	t.Run("all aired covered sleeps until next air date", func(t *testing.T) {
		st := EvaluateSchedule(base(), nil, schedLinks(153312, 4, 1, 8), returning, s4, now)
		if st.Mode != "smart_waiting" || st.Due || st.NextAirLabel != "S04E09" {
			t.Fatalf("got %+v", st)
		}
		want := time.Date(2026, 12, 18, 0, 0, 0, 0, loc)
		if st.NextCheckAt == nil || !st.NextCheckAt.Equal(want) {
			t.Fatalf("next check = %v want %v", st.NextCheckAt, want)
		}
	})

	t.Run("wakes on air date", func(t *testing.T) {
		onAir := time.Date(2026, 12, 18, 0, 5, 0, 0, loc)
		st := EvaluateSchedule(base(), nil, schedLinks(153312, 4, 1, 8), returning, s4, onAir)
		if st.Mode != "smart_window" || !st.Due {
			t.Fatalf("expected active window on air day, got %+v", st)
		}
	})

	t.Run("fresh aired missing uses subscription interval", func(t *testing.T) {
		st := EvaluateSchedule(base(), nil, schedLinks(153312, 4, 1, 7), returning, s4, now) // E08 aired 12-11 -> >48h? 12-11 00:00 to 12-14 10:00 = 82h -> older
		if st.Mode != "smart_backoff" {
			t.Fatalf("E08 aired 3+ days ago should back off, got %+v", st)
		}
		if st.NextCheckAt == nil || !st.NextCheckAt.Equal(checked.Add(6*time.Hour)) {
			t.Fatalf("expected 6h backoff, got %v", st.NextCheckAt)
		}
		yesterday := time.Date(2026, 12, 12, 9, 0, 0, 0, loc)
		c2 := yesterday.Add(-61 * time.Minute)
		sub := base()
		sub.LastCheckedAt = &c2
		st2 := EvaluateSchedule(sub, nil, schedLinks(153312, 4, 1, 7), returning, s4, yesterday)
		if st2.Mode != "smart_window" || !st2.Due {
			t.Fatalf("E08 aired yesterday should be active window and due, got %+v", st2)
		}
	})

	t.Run("in-flight download counts as covered", func(t *testing.T) {
		items := []store.RSSItem{{Season: 4, Episode: 8, Status: "downloading"}}
		st := EvaluateSchedule(base(), items, schedLinks(153312, 4, 1, 7), returning, s4, now)
		if st.Mode != "smart_waiting" || st.Due {
			t.Fatalf("got %+v", st)
		}
	})

	t.Run("ended and complete stops searching", func(t *testing.T) {
		ended := &tmdb.Details{Kind: "tv", ID: 153312, Status: "Ended"}
		s1 := map[int]*tmdb.SeasonDetails{1: schedSeason(1, "2026-11-01", "2026-11-01")}
		sub := base()
		st := EvaluateSchedule(sub, nil, schedLinks(153312, 1, 1, 2), ended, s1, now)
		if st.Mode != "completed" || st.Due {
			t.Fatalf("got %+v", st)
		}
	})

	t.Run("between seasons does not search", func(t *testing.T) {
		s1 := map[int]*tmdb.SeasonDetails{1: schedSeason(1, "2026-11-01", "2026-11-08")}
		st := EvaluateSchedule(base(), nil, schedLinks(153312, 1, 1, 2), returning, s1, now)
		if st.Mode != "smart_tba" || st.Due {
			t.Fatalf("got %+v", st)
		}
	})

	t.Run("smart off falls back to fixed interval", func(t *testing.T) {
		sub := base()
		sub.SmartSchedule = false
		old := now.Add(-2 * time.Hour)
		sub.LastCheckedAt = &old
		st := EvaluateSchedule(sub, nil, nil, returning, s4, now)
		if st.Mode != "fixed" || !st.Due {
			t.Fatalf("got %+v", st)
		}
	})

	t.Run("never checked runs immediately", func(t *testing.T) {
		sub := base()
		sub.LastCheckedAt = nil
		if st := EvaluateSchedule(sub, nil, nil, returning, s4, now); !st.Due {
			t.Fatalf("got %+v", st)
		}
	})

	t.Run("upgrade wakes no later than next air date", func(t *testing.T) {
		sub := base()
		sub.AllowUpgrade = true
		st := EvaluateSchedule(sub, nil, schedLinks(153312, 4, 1, 8), returning, s4, now)
		if st.Mode != "smart_upgrade" || st.Due {
			t.Fatalf("got %+v", st)
		}
	})
}

func TestEvaluateScheduleMovie(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, loc)
	checked := now.Add(-2 * time.Hour)
	sub := &store.RSSSubscription{ID: "m", TMDBKind: "movie", TMDBID: 1, IntervalMinutes: 60, SmartSchedule: true, Enabled: true, LastCheckedAt: &checked}

	future := &tmdb.Details{Kind: "movie", ID: 1, Date: "2026-12-20"}
	if st := EvaluateSchedule(sub, nil, nil, future, nil, now); st.Mode != "smart_waiting" || st.Due {
		t.Fatalf("unreleased movie should wait, got %+v", st)
	}
	recent := &tmdb.Details{Kind: "movie", ID: 1, Date: "2026-12-10"}
	if st := EvaluateSchedule(sub, nil, nil, recent, nil, now); st.Mode != "smart_window" || !st.Due {
		t.Fatalf("recent release should search, got %+v", st)
	}
	links := []store.MediaLink{{Kind: "movie", TMDBID: 1, OutputPath: "/m.strm"}}
	if st := EvaluateSchedule(sub, nil, links, recent, nil, now); st.Mode != "completed" || st.Due {
		t.Fatalf("movie in library should stop, got %+v", st)
	}
}
