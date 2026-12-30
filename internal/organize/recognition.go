package organize

import (
	"context"
	"strings"

	"github.com/local/115-direct/internal/tmdb"
)

// Numeric TMDB IDs are scoped by media type. HTTP success alone is not a match.
func (s *Service) recognizeID(ctx context.Context, h tmdb.Hint) (*tmdb.Details, []tmdb.Candidate, error) {
	kinds := []string{"movie", "tv"}
	if h.Kind != "" {
		kinds = []string{h.Kind}
	}
	details := map[string]*tmdb.Details{}
	var candidates []tmdb.Candidate
	for _, kind := range kinds {
		d, err := s.TMDB.Details(ctx, kind, h.TMDBID)
		if err != nil {
			if strings.Contains(err.Error(), "TMDB HTTP 404:") {
				continue
			}
			return nil, nil, err
		}
		details[kind] = d
		candidates = append(candidates, tmdb.Candidate{ID: d.ID, Kind: d.Kind, Title: d.Title, OriginalTitle: d.OriginalTitle, Year: d.Year})
	}
	candidates = tmdb.RankWithDetails(h, candidates, details["tv"])
	if h.Title == "" && h.Kind != "" && len(candidates) == 1 {
		return details[h.Kind], candidates, nil
	}
	if match, ok := tmdb.AutoMatch(candidates); ok {
		return details[match.Kind], candidates, nil
	}
	return nil, candidates, nil
}
