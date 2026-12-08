package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/local/115-direct/internal/store"
)

type watchedCacheEntry struct {
	state store.WatchedState
	at    time.Time
}

func providerIDMatchesTMDB(ids map[string]string, target string) bool {
	if len(ids) == 0 || target == "" {
		return false
	}
	for k, v := range ids {
		if strings.EqualFold(strings.TrimSpace(k), "tmdb") && strings.TrimSpace(v) == target {
			return true
		}
	}
	return false
}

func (c *Client) fetchJSON(ctx context.Context, cfg Config, path string, out any) error {
	endpoint := strings.TrimRight(cfg.URL, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	setAuthHeaders(req, cfg.APIKey)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Jellyfin HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

func (c *Client) listUserIDs(ctx context.Context, cfg Config) ([]string, error) {
	c.watchedMu.Lock()
	if len(c.cachedUserIDs) > 0 && time.Since(c.cachedUsersAt) < 5*time.Minute {
		ids := append([]string(nil), c.cachedUserIDs...)
		c.watchedMu.Unlock()
		return ids, nil
	}
	c.watchedMu.Unlock()

	var users []struct {
		ID string `json:"Id"`
	}
	if err := c.fetchJSON(ctx, cfg, "/Users", &users); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(users))
	for _, u := range users {
		if id := strings.TrimSpace(u.ID); id != "" {
			ids = append(ids, id)
		}
	}
	c.watchedMu.Lock()
	c.cachedUserIDs = append([]string(nil), ids...)
	c.cachedUsersAt = time.Now()
	c.watchedMu.Unlock()
	return ids, nil
}

// WatchedByTMDB queries Jellyfin for whether any user has watched the given TMDB movie
// or which episodes of the given TMDB TV series have been watched. Results are cached
// for 30 seconds so multi-file placement and search passes stay fast.
func (c *Client) WatchedByTMDB(ctx context.Context, kind string, tmdbID int64) store.WatchedState {
	if c == nil || c.Config == nil || tmdbID <= 0 || (kind != "tv" && kind != "movie") {
		return store.WatchedState{}
	}
	cfg, err := c.Config(ctx)
	if err == nil {
		err = cfg.Resolve()
	}
	if err != nil || strings.TrimSpace(cfg.URL) == "" || strings.TrimSpace(cfg.APIKey) == "" {
		return store.WatchedState{Configured: false}
	}

	cacheKey := fmt.Sprintf("%s:%d", kind, tmdbID)
	c.watchedMu.Lock()
	if c.watchedCache != nil {
		if ent, ok := c.watchedCache[cacheKey]; ok && time.Since(ent.at) < 30*time.Second {
			c.watchedMu.Unlock()
			return ent.state
		}
	}
	c.watchedMu.Unlock()

	qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	userIDs, err := c.listUserIDs(qCtx, cfg)
	if err != nil {
		return store.WatchedState{Configured: true, Reachable: false}
	}

	state := store.WatchedState{
		Configured: true,
		Reachable:  true,
		Episodes:   map[int]map[int]bool{},
	}
	targetTMDB := strconv.FormatInt(tmdbID, 10)

	for _, uid := range userIDs {
		if kind == "movie" {
			var doc struct {
				Items []struct {
					ProviderIds map[string]string `json:"ProviderIds"`
					UserData    struct {
						Played bool `json:"Played"`
					} `json:"UserData"`
				} `json:"Items"`
			}
			path := fmt.Sprintf("/Users/%s/Items?IncludeItemTypes=Movie&Recursive=true&Fields=ProviderIds,UserData", uid)
			if err := c.fetchJSON(qCtx, cfg, path, &doc); err != nil {
				return store.WatchedState{Configured: true, Reachable: false}
			}
			for _, it := range doc.Items {
				if providerIDMatchesTMDB(it.ProviderIds, targetTMDB) && it.UserData.Played {
					state.MoviePlayed = true
					break
				}
			}
			if state.MoviePlayed {
				break
			}
			continue
		}

		// TV: locate matching Series by explicit ProviderIds["Tmdb"] (some Jellyfin versions ignore AnyProviderIdEquals)
		var seriesDoc struct {
			Items []struct {
				ID          string            `json:"Id"`
				ProviderIds map[string]string `json:"ProviderIds"`
			} `json:"Items"`
		}
		sPath := fmt.Sprintf("/Users/%s/Items?IncludeItemTypes=Series&Recursive=true&Fields=ProviderIds", uid)
		if err := c.fetchJSON(qCtx, cfg, sPath, &seriesDoc); err != nil {
			return store.WatchedState{Configured: true, Reachable: false}
		}
		var seriesIDs []string
		for _, s := range seriesDoc.Items {
			if providerIDMatchesTMDB(s.ProviderIds, targetTMDB) && strings.TrimSpace(s.ID) != "" {
				seriesIDs = append(seriesIDs, strings.TrimSpace(s.ID))
			}
		}
		for _, sid := range seriesIDs {
			var epDoc struct {
				Items []struct {
					ParentIndexNumber int `json:"ParentIndexNumber"`
					IndexNumber       int `json:"IndexNumber"`
					UserData          struct {
						Played bool `json:"Played"`
					} `json:"UserData"`
				} `json:"Items"`
			}
			ePath := fmt.Sprintf("/Users/%s/Items?ParentId=%s&IncludeItemTypes=Episode&Recursive=true&Fields=UserData", uid, sid)
			if err := c.fetchJSON(qCtx, cfg, ePath, &epDoc); err != nil {
				return store.WatchedState{Configured: true, Reachable: false}
			}
			for _, ep := range epDoc.Items {
				if ep.UserData.Played && ep.ParentIndexNumber > 0 && ep.IndexNumber > 0 {
					if state.Episodes[ep.ParentIndexNumber] == nil {
						state.Episodes[ep.ParentIndexNumber] = map[int]bool{}
					}
					state.Episodes[ep.ParentIndexNumber][ep.IndexNumber] = true
				}
			}
		}
	}

	c.watchedMu.Lock()
	if c.watchedCache == nil || len(c.watchedCache) > 256 {
		c.watchedCache = map[string]watchedCacheEntry{}
	}
	c.watchedCache[cacheKey] = watchedCacheEntry{state: state, at: time.Now()}
	c.watchedMu.Unlock()
	return state
}
