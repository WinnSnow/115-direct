package rsssub

import (
	"context"
	"sync"
	"time"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

// The page may use a still-valid local catalog while a full request refreshes
// its air dates. A snapshot must never fetch, reconcile jobs or auto-archive.
type scheduleCache interface {
	CachedScheduleDetails(context.Context, string, int64, time.Duration) (*tmdb.Details, bool)
	CachedScheduleSeason(context.Context, int64, int, time.Duration) (*tmdb.SeasonDetails, bool)
}

type catalogKey struct {
	kind string
	id   int64
}

type listCatalog struct {
	details *tmdb.Details
	fresh   bool
	seasons map[int]*tmdb.SeasonDetails
}

// One lookup per distinct title. Do not repeat a failed details request
// inside ScheduleFor or re-fetch the same season for overlapping rules.
func (s *Service) listCatalogs(ctx context.Context, subs []store.RSSSubscription, local bool) map[catalogKey]*listCatalog {
	out := map[catalogKey]*listCatalog{}
	if s.TMDB == nil {
		return out
	}
	cache, _ := s.TMDB.(scheduleCache)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, sub := range subs {
		k := catalogKey{sub.TMDBKind, sub.TMDBID}
		if k.id <= 0 || (k.kind != "tv" && k.kind != "movie") || out[k] != nil {
			continue
		}
		m := &listCatalog{seasons: make(map[int]*tmdb.SeasonDetails)}
		out[k] = m
		if cache != nil {
			m.details, m.fresh = cache.CachedScheduleDetails(ctx, k.kind, k.id, tmdbScheduleCacheMaxAge)
		}
		if local || m.fresh {
			continue
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return out
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			tCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			if det, err := s.tmdbDetailsFresh(tCtx, k.kind, k.id, tmdbScheduleCacheMaxAge); err == nil && det != nil {
				m.details, m.fresh = det, true
			}
		}()
	}
	wg.Wait()
	return out
}

func (s *Service) listSchedule(ctx context.Context, sub *store.RSSSubscription, items []store.RSSItem, links []store.MediaLink, m *listCatalog, local bool, now time.Time) (*ScheduleState, bool) {
	var det *tmdb.Details
	if m != nil {
		det = m.details
	}
	refresh := m != nil && !m.fresh
	var seasons map[int]*tmdb.SeasonDetails
	smart := sub.Enabled && sub.LastStatus != "completed" && sub.SmartSchedule && sub.LastCheckedAt != nil && m != nil
	if smart && (det == nil || (sub.TMDBKind == "tv" && !hasRegularSeason(det, sub.Season))) {
		return &ScheduleState{Mode: "smart_tba", Reason: "等待 TMDB 排期信息"}, refresh
	}
	if smart && det.Kind == "tv" {
		cache, _ := s.TMDB.(scheduleCache)
		seasons = make(map[int]*tmdb.SeasonDetails)
		needed := relevantTMDBSeasons(sub, det, buildCoveredEpisodes(sub, items, links))
		for _, n := range needed {
			sd, seen := m.seasons[n]
			if !seen {
				var fresh bool
				if cache != nil {
					sd, fresh = cache.CachedScheduleSeason(ctx, sub.TMDBID, n, tmdbScheduleCacheMaxAge)
				}
				if !fresh && !local && ctx.Err() == nil {
					tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
					updated, err := s.tmdbSeasonFresh(tCtx, sub.TMDBID, n, tmdbScheduleCacheMaxAge)
					cancel()
					if err == nil && updated != nil {
						sd, fresh = updated, true
					}
				}
				refresh = refresh || !fresh
				m.seasons[n] = sd
			}
			if sd != nil {
				seasons[n] = sd
			}
		}
		// A partial schedule is not evidence that an ended series is complete.
		if len(seasons) != len(needed) {
			return &ScheduleState{Mode: "smart_tba", Reason: "等待 TMDB 分集排期"}, refresh
		}
	}
	return EvaluateSchedule(sub, items, links, det, seasons, now), refresh
}
