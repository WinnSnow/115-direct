package tmdb

import (
	"context"
	"regexp"
	"strconv"
	"strings"
)

// Lookup is the interactive picker. Search itself is also used by discovery
// and the automatic matcher and must not silently strip numeric sequels.
type Lookup struct {
	Query  string      `json:"query"`
	Season int         `json:"season,omitempty"`
	Items  []Candidate `json:"items"`
}

var numberedTitle = regexp.MustCompile(`^(.+\p{Han})\s*([1-9]\d?)$`)

func (c *Client) Lookup(ctx context.Context, query, kind string) (Lookup, error) {
	result := Lookup{Query: query, Items: []Candidate{}}
	h := ExtractHint(query)
	// TMDB indexes the series, not "剧名 第四季" or an episode filename.
	if h.Title != "" && (h.Kind == "tv" || mediaExtension.MatchString(query)) {
		result.Query, result.Season = h.Title, h.Season
		if kind == "" {
			kind = h.Kind
		}
	}
	items, err := c.Search(ctx, result.Query)
	if err != nil {
		return result, err
	}
	for _, item := range items {
		if kind == "" || item.Kind == kind {
			result.Items = append(result.Items, item)
		}
	}
	// "人生一串4" can be shorthand for S04. Only retry an empty manual
	// search, and only offer exact series titles, never a movie sequel.
	if len(result.Items) == 0 && kind != "movie" && result.Query == query {
		if m := numberedTitle.FindStringSubmatch(query); m != nil {
			items, err = c.Search(ctx, m[1])
			if err != nil {
				return result, err
			}
			for _, item := range items {
				if item.Kind == "tv" && (strings.EqualFold(m[1], item.Title) || strings.EqualFold(m[1], item.OriginalTitle)) {
					result.Items = append(result.Items, item)
				}
			}
			if len(result.Items) > 0 {
				result.Query = m[1]
				result.Season, _ = strconv.Atoi(m[2])
			}
		}
	}
	return result, nil
}
