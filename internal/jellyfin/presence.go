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

type presenceItem struct {
	ID                string            `json:"Id"`
	ProviderIds       map[string]string `json:"ProviderIds"`
	IsVirtualItem     bool              `json:"IsVirtualItem"`
	LocationType      string            `json:"LocationType"`
	ParentIndexNumber int               `json:"ParentIndexNumber"`
	IndexNumber       int               `json:"IndexNumber"`
	IndexNumberEnd    int               `json:"IndexNumberEnd"`
}

// A login/error document returned with HTTP 200, or a partial library, is
// not proof of absence. Never authorize a new share on that basis.
func (c *Client) presenceItems(ctx context.Context, cfg Config, path string) ([]presenceItem, error) {
	var doc struct {
		Items            []presenceItem `json:"Items"`
		TotalRecordCount int            `json:"TotalRecordCount"`
	}
	if err := c.fetchJSON(ctx, cfg, path, &doc); err != nil {
		return nil, err
	}
	if doc.Items == nil || doc.TotalRecordCount > len(doc.Items) {
		return nil, fmt.Errorf("Jellyfin 返回的媒体清单不完整")
	}
	return doc.Items, nil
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
			path := prefix + "?IncludeItemTypes=Movie&Recursive=true&Fields=ProviderIds&IsVirtualItem=false"
			movies, err := c.presenceItems(qCtx, cfg, path)
			if err != nil {
				return PresenceState{Configured: true, Reachable: false, Error: err.Error()}
			}
			for _, it := range movies {
				if !it.IsVirtualItem && !strings.EqualFold(it.LocationType, "Virtual") && providerIDMatchesTMDB(it.ProviderIds, targetTMDB) {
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
		sPath := prefix + "?IncludeItemTypes=Series&Recursive=true&Fields=ProviderIds"
		series, err := c.presenceItems(qCtx, cfg, sPath)
		if err != nil {
			return PresenceState{Configured: true, Reachable: false, Error: err.Error()}
		}
		for _, s := range series {
			sid := strings.TrimSpace(s.ID)
			if sid == "" || !providerIDMatchesTMDB(s.ProviderIds, targetTMDB) {
				continue
			}
			ePath := prefix + "?ParentId=" + sid + "&IncludeItemTypes=Episode&Recursive=true&IsVirtualItem=false"
			episodes, err := c.presenceItems(qCtx, cfg, ePath)
			if err != nil {
				return PresenceState{Configured: true, Reachable: false, Error: err.Error()}
			}
			for _, ep := range episodes {
				if ep.IsVirtualItem || strings.EqualFold(ep.LocationType, "Virtual") || ep.ParentIndexNumber <= 0 || ep.IndexNumber <= 0 {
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
