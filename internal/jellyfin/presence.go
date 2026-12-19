package jellyfin

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// PresenceState reports whether a movie or specific TV episodes exist in a Jellyfin library.
// It intentionally ignores watched state and media quality/edition.
type PresenceState struct {
	Configured bool                 `json:"configured"`
	Reachable  bool                 `json:"reachable"`
	HasMovie   bool                 `json:"has_movie,omitempty"`
	Episodes   map[int]map[int]bool `json:"episodes,omitempty"`
	Error      string               `json:"error,omitempty"`
}

func (p PresenceState) HasEpisode(season, episode int) bool {
	if p.Episodes == nil || season <= 0 || episode <= 0 {
		return false
	}
	return p.Episodes[season][episode]
}

type presenceCacheEntry struct {
	state PresenceState
	at    time.Time
}

// CountsSummary captures high-level library counts from Jellyfin /Items/Counts.
type CountsSummary struct {
	MovieCount   int `json:"MovieCount"`
	SeriesCount  int `json:"SeriesCount"`
	EpisodeCount int `json:"EpisodeCount"`
}

// ItemCounts reads aggregate media counts from Jellyfin (best-effort alongside Test).
func (c *Client) ItemCounts(ctx context.Context) (CountsSummary, error) {
	cfg, err := c.Config(ctx)
	if err == nil {
		err = cfg.Resolve()
	}
	if err != nil {
		return CountsSummary{}, err
	}
	if strings.TrimSpace(cfg.URL) == "" || strings.TrimSpace(cfg.APIKey) == "" {
		return CountsSummary{}, fmt.Errorf("Jellyfin 地址或 API Key 尚未配置")
	}
	var out CountsSummary
	if err := c.fetchJSON(ctx, cfg, "/Items/Counts", &out); err != nil {
		return CountsSummary{}, err
	}
	return out, nil
}

// PresenceByTMDB checks whether the given TMDB movie or TV episodes already exist
// in the target Jellyfin library. Results are cached briefly (10s) per server+TMDB item.
func (c *Client) PresenceByTMDB(ctx context.Context, kind string, tmdbID int64) PresenceState {
	if c == nil || c.Config == nil || tmdbID <= 0 || (kind != "tv" && kind != "movie") {
		return PresenceState{}
	}
	cfg, err := c.Config(ctx)
	if err == nil {
		err = cfg.Resolve()
	}
	if err != nil || strings.TrimSpace(cfg.URL) == "" || strings.TrimSpace(cfg.APIKey) == "" {
		return PresenceState{Configured: false}
	}

	cacheKey := fmt.Sprintf("%s|%s|%d", strings.TrimRight(cfg.URL, "/"), kind, tmdbID)
	c.watchedMu.Lock()
	if c.presenceCache != nil {
		if ent, ok := c.presenceCache[cacheKey]; ok && time.Since(ent.at) < 10*time.Second {
			c.watchedMu.Unlock()
			return ent.state
		}
	}
	c.watchedMu.Unlock()

	qCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Prefer querying across visible users (matches watched.go and works when libraries differ per user).
	// Fall back to /Items if /Users returns empty or is restricted.
	userIDs, uErr := c.listUserIDs(qCtx, cfg)
	prefixes := make([]string, 0, len(userIDs)+1)
	if uErr == nil && len(userIDs) > 0 {
		for _, uid := range userIDs {
			prefixes = append(prefixes, "/Users/"+uid+"/Items")
		}
	} else {
		prefixes = append(prefixes, "/Items")
	}

	state := PresenceState{
		Configured: true,
		Reachable:  true,
		Episodes:   map[int]map[int]bool{},
	}
	targetTMDB := strconv.FormatInt(tmdbID, 10)

	for _, prefix := range prefixes {
		if kind == "movie" {
			var doc struct {
				Items []struct {
					ProviderIds map[string]string `json:"ProviderIds"`
				} `json:"Items"`
			}
			path := prefix + "?IncludeItemTypes=Movie&Recursive=true&Fields=ProviderIds"
			if err := c.fetchJSON(qCtx, cfg, path, &doc); err != nil {
				return PresenceState{Configured: true, Reachable: false, Error: err.Error()}
			}
			for _, it := range doc.Items {
				if providerIDMatchesTMDB(it.ProviderIds, targetTMDB) {
					state.HasMovie = true
					break
				}
			}
			if state.HasMovie {
				break
			}
			continue
		}

		// TV: locate matching Series by explicit ProviderIds["Tmdb"].
		var seriesDoc struct {
			Items []struct {
				ID          string            `json:"Id"`
				ProviderIds map[string]string `json:"ProviderIds"`
			} `json:"Items"`
		}
		sPath := prefix + "?IncludeItemTypes=Series&Recursive=true&Fields=ProviderIds"
		if err := c.fetchJSON(qCtx, cfg, sPath, &seriesDoc); err != nil {
			return PresenceState{Configured: true, Reachable: false, Error: err.Error()}
		}
		for _, s := range seriesDoc.Items {
			sid := strings.TrimSpace(s.ID)
			if sid == "" || !providerIDMatchesTMDB(s.ProviderIds, targetTMDB) {
				continue
			}
			var epDoc struct {
				Items []struct {
					ParentIndexNumber int `json:"ParentIndexNumber"`
					IndexNumber       int `json:"IndexNumber"`
					IndexNumberEnd    int `json:"IndexNumberEnd"`
				} `json:"Items"`
			}
			ePath := prefix + "?ParentId=" + sid + "&IncludeItemTypes=Episode&Recursive=true"
			if err := c.fetchJSON(qCtx, cfg, ePath, &epDoc); err != nil {
				return PresenceState{Configured: true, Reachable: false, Error: err.Error()}
			}
			for _, ep := range epDoc.Items {
				if ep.ParentIndexNumber <= 0 || ep.IndexNumber <= 0 {
					continue
				}
				end := ep.IndexNumberEnd
				if end < ep.IndexNumber {
					end = ep.IndexNumber
				}
				if end-ep.IndexNumber > 200 {
					end = ep.IndexNumber
				}
				if state.Episodes[ep.ParentIndexNumber] == nil {
					state.Episodes[ep.ParentIndexNumber] = map[int]bool{}
				}
				for n := ep.IndexNumber; n <= end; n++ {
					state.Episodes[ep.ParentIndexNumber][n] = true
				}
			}
		}
	}

	c.watchedMu.Lock()
	if c.presenceCache == nil || len(c.presenceCache) > 256 {
		c.presenceCache = map[string]presenceCacheEntry{}
	}
	c.presenceCache[cacheKey] = presenceCacheEntry{state: state, at: time.Now()}
	c.watchedMu.Unlock()
	return state
}
