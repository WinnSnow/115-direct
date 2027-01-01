package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Schedule views need only the air dates and the episode catalog, never
// translations, title lookups or a network request. Use the exact keys of
// DetailsFresh/SeasonFresh, not labels shared with other TMDB responses.
// The boolean distinguishes fresh from still usable but due for a refresh.
func (c *Client) peekSchedule(ctx context.Context, path string, maxAge time.Duration, dst any) (found, fresh bool) {
	if c == nil || c.Cache == nil {
		return false, false
	}
	key := c.cacheKey(path, url.Values{"language": {"zh-CN"}})
	raw, at, err := c.Cache.PeekCached(ctx, key)
	if err != nil || len(raw) == 0 || json.Unmarshal(raw, dst) != nil {
		return false, false
	}
	return true, maxAge <= 0 || time.Since(at) <= maxAge
}

func (c *Client) CachedScheduleDetails(ctx context.Context, kind string, id int64, maxAge time.Duration) (*Details, bool) {
	if (kind != "tv" && kind != "movie") || id <= 0 {
		return nil, false
	}
	var data struct {
		mediaResult
		BackdropPath string          `json:"backdrop_path"`
		Seasons      []SeasonSummary `json:"seasons"`
		EpisodeCount int             `json:"number_of_episodes"`
		Status       string          `json:"status"`
		InProduction bool            `json:"in_production"`
		LastEpisode  *EpisodeBrief   `json:"last_episode_to_air"`
		NextEpisode  *EpisodeBrief   `json:"next_episode_to_air"`
	}
	ok, fresh := c.peekSchedule(ctx, fmt.Sprintf("/%s/%d", kind, id), maxAge, &data)
	if !ok || data.ID != id {
		return nil, false
	}
	candidate := data.candidate(kind)
	if strings.TrimSpace(candidate.Title) == "" {
		return nil, false
	}
	return &Details{
		ID: id, Kind: kind, Title: candidate.Title, Year: candidate.Year, Date: candidate.Date,
		PosterPath: candidate.PosterPath, BackdropPath: data.BackdropPath,
		Status: strings.TrimSpace(data.Status), InProduction: data.InProduction,
		Seasons: data.Seasons, EpisodeCount: data.EpisodeCount,
		LastEpisode: data.LastEpisode, NextEpisode: data.NextEpisode,
	}, fresh
}

func (c *Client) CachedScheduleSeason(ctx context.Context, id int64, number int, maxAge time.Duration) (*SeasonDetails, bool) {
	if id <= 0 || number < 1 || number > 99 {
		return nil, false
	}
	var data SeasonDetails
	ok, fresh := c.peekSchedule(ctx, fmt.Sprintf("/tv/%d/season/%d", id, number), maxAge, &data)
	if !ok || data.Number != number {
		return nil, false
	}
	return &data, fresh
}
