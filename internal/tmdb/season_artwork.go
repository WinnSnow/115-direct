package tmdb

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

func seasonArtworkParams() url.Values {
	return url.Values{
		"language":               {"zh-CN"},
		"append_to_response":     {"images"},
		"include_image_language": {"zh,en,null"},
	}
}

type seasonWithImages struct {
	SeasonDetails
	Images struct {
		Posters []struct {
			File string `json:"file_path"`
		} `json:"posters"`
	} `json:"images"`
}

func (s *seasonWithImages) poster() string {
	if validArtworkPath(s.PosterPath) {
		return s.PosterPath
	}
	for _, p := range s.Images.Posters {
		if validArtworkPath(p.File) {
			return p.File
		}
	}
	return ""
}

// FillSeasonArtwork supplements only empty image fields. TMDB's ordinary
// and expanded season responses can have different cache ages. Keep the
// latter separate from matching, localized NFO fields and RSS scheduling.
func (c *Client) FillSeasonArtwork(ctx context.Context, id int64, season *SeasonDetails) error {
	if season == nil || id <= 0 || season.Number < 0 || season.Number > 99 || season.ID <= 0 {
		return fmt.Errorf("invalid TMDB season for artwork")
	}
	path := fmt.Sprintf("/tv/%d/season/%d", id, season.Number)
	params := seasonArtworkParams()
	var result seasonWithImages
	// One lookup per season. Recheck on a later scrape instead of holding
	// negative results for the full recognition cache lifetime.
	lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := c.getWithMaxAge(lookup, path, params, time.Hour, &result); err != nil {
		return err
	}
	if result.Number != season.Number || result.ID != season.ID {
		if c.Cache != nil {
			_ = c.Cache.DeleteCached(ctx, c.cacheKey(path, params))
		}
		return fmt.Errorf("TMDB season artwork identity mismatch")
	}
	if season.PosterPath == "" {
		season.PosterPath = result.poster()
	}
	// Never match by list position: a different edit of the season may
	// have inserted or renumbered an episode. Require both identifiers.
	type episodeKey struct {
		number int
		id     int64
	}
	stills := make(map[episodeKey]string, len(result.Episodes))
	for _, ep := range result.Episodes {
		if ep.ID > 0 && ep.Number > 0 && validArtworkPath(ep.StillPath) {
			stills[episodeKey{ep.Number, ep.ID}] = ep.StillPath
		}
	}
	for i := range season.Episodes {
		ep := &season.Episodes[i]
		if ep.StillPath == "" {
			ep.StillPath = stills[episodeKey{ep.Number, ep.ID}]
		}
	}
	return nil
}

func validArtworkPath(path string) bool {
	return len(path) > 1 && path == strings.TrimSpace(path) && strings.Count(path, "/") == 1 && ImageURL(path) != ""
}
