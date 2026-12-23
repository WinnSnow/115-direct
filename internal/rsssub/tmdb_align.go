package rsssub

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/local/115-direct/internal/tmdb"
)

type TMDBClient interface {
	Search(ctx context.Context, query string) ([]tmdb.Candidate, error)
	Details(ctx context.Context, kind string, id int64) (*tmdb.Details, error)
	Season(ctx context.Context, id int64, number int) (*tmdb.SeasonDetails, error)
}

// Break ties in upstream popularity order without sorting the client's slice.
func pickBestTMDBCandidate(cands []tmdb.Candidate, query, preferredKind, inferredKind string, expectedYear int) *tmdb.Candidate {
	base, year := splitMediaYear(query)
	if expectedYear > 0 {
		year = expectedYear
	}
	q := normalizeMediaKey(base)
	if q == "" {
		return nil
	}
	best, bestScore := -1, -1
	for i, c := range cands {
		if preferredKind != "" && c.Kind != preferredKind {
			continue
		}
		score := 0
		for _, title := range []string{c.Title, c.OriginalTitle} {
			t := normalizeMediaKey(title)
			if t == q {
				score = 200
				break
			}
			if t != "" && (strings.Contains(t, q) || strings.Contains(q, t)) {
				score = 100
			}
		}
		if year > 0 && c.Year > 0 {
			if c.Year == year {
				score += 50
			} else {
				score -= 40
			}
		}
		if c.Kind == inferredKind {
			score += 5
		}
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return nil
	}
	hit := cands[best]
	// Do not turn an explicit request for a missing remake into an IMDb
	// lookup for the older film. Keyword-only feeds can still be searched.
	if hit.Kind == "movie" && year > 0 && hit.Year > 0 && hit.Year != year {
		return nil
	}
	return &hit
}

// Only offer genuine same-name alternatives, not unrelated search results.
func tmdbAlternatives(cands []tmdb.Candidate, hit *tmdb.Candidate, title string) []tmdb.Candidate {
	q := normalizeMediaKey(title)
	if name := normalizeMediaKey(hit.Title); name != "" && q != normalizeMediaKey(hit.OriginalTitle) {
		q = name
	}
	var out []tmdb.Candidate
	seen := make(map[int64]bool)
	for _, c := range cands {
		if c.Kind != hit.Kind || seen[c.ID] || (normalizeMediaKey(c.Title) != q && normalizeMediaKey(c.OriginalTitle) != q) {
			continue
		}
		seen[c.ID] = true
		out = append(out, c)
		if len(out) == 6 {
			break
		}
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

type AutoAlignMapping struct {
	SourceSeason  int    `json:"source_season"`
	TargetSeason  int    `json:"target_season"`
	EpisodeOffset int    `json:"episode_offset"`
	MatchedCount  int    `json:"matched_count"`
	TotalDated    int    `json:"total_dated"`
	Sample        string `json:"sample,omitempty"`
	Method        string `json:"method"` // tmdb_air_date
}

// autoAlignItemsWithTMDB automatically resolves multi-season RSS releases against
// merged-season TMDB shows (e.g. Chinese donghua where TMDB puts all episodes in Season 1)
// by matching RSS publish dates against TMDB official episode air_dates.
func autoAlignItemsWithTMDB(ctx context.Context, client TMDBClient, tmdbID int64, items []*SearchItem) ([]AutoAlignMapping, []int) {
	if client == nil || tmdbID <= 0 || len(items) == 0 {
		return nil, nil
	}
	details, err := client.Details(ctx, "tv", tmdbID)
	if err != nil || details == nil {
		return nil, nil
	}
	return alignWithTMDBDetails(ctx, client, tmdbID, details, items)
}

func alignWithTMDBDetails(ctx context.Context, client TMDBClient, tmdbID int64, details *tmdb.Details, items []*SearchItem) ([]AutoAlignMapping, []int) {
	if len(items) == 0 {
		return nil, nil
	}
	hasSeason := map[int]bool{}
	tmdbSeasons := []int{}
	maxTMDBSeason := 0
	for _, s := range details.Seasons {
		if s.Number <= 0 {
			continue
		}
		hasSeason[s.Number] = true
		tmdbSeasons = append(tmdbSeasons, s.Number)
		if s.Number > maxTMDBSeason {
			maxTMDBSeason = s.Number
		}
	}
	sort.Ints(tmdbSeasons)
	if maxTMDBSeason == 0 {
		return nil, nil
	}

	// Find source seasons present in RSS items that do not exist on TMDB.
	missingSet := map[int]bool{}
	for _, it := range items {
		if !it.Parsed.HasEpisode || it.Parsed.IsBatch || it.Parsed.RawSeason <= 0 {
			continue
		}
		if !hasSeason[it.Parsed.RawSeason] {
			missingSet[it.Parsed.RawSeason] = true
		}
	}
	if len(missingSet) == 0 {
		return nil, tmdbSeasons
	}

	targetSeason := maxTMDBSeason
	seasonDetail, err := client.Season(ctx, tmdbID, targetSeason)
	if err != nil || seasonDetail == nil || len(seasonDetail.Episodes) == 0 {
		return nil, tmdbSeasons
	}

	type tmdbEp struct {
		num     int
		airDate time.Time
		dateStr string
	}
	tmdbEps := make([]tmdbEp, 0, len(seasonDetail.Episodes))
	for _, ep := range seasonDetail.Episodes {
		if ep.Number <= 0 || strings.TrimSpace(ep.Date) == "" {
			continue
		}
		t, parseErr := time.Parse("2006-01-02", strings.TrimSpace(ep.Date))
		if parseErr != nil {
			continue
		}
		tmdbEps = append(tmdbEps, tmdbEp{num: ep.Number, airDate: t.UTC(), dateStr: ep.Date})
	}
	if len(tmdbEps) == 0 {
		return nil, tmdbSeasons
	}

	missingSeasons := make([]int, 0, len(missingSet))
	for s := range missingSet {
		missingSeasons = append(missingSeasons, s)
	}
	sort.Ints(missingSeasons)

	mappings := []AutoAlignMapping{}
	for _, rawS := range missingSeasons {
		// Collect earliest pubDate per distinct anchor episode in this source season.
		byAnchor := map[int]time.Time{}
		for _, it := range items {
			if !it.Parsed.HasEpisode || it.Parsed.IsBatch || it.Parsed.RawSeason != rawS || it.PubDate == nil {
				continue
			}
			anchor := it.Parsed.RawEpisodeEnd
			if anchor <= 0 {
				anchor = it.Parsed.RawEpisode
			}
			if anchor <= 0 {
				continue
			}
			if prev, exists := byAnchor[anchor]; !exists || it.PubDate.Before(prev) {
				byAnchor[anchor] = it.PubDate.UTC()
			}
		}
		if len(byAnchor) == 0 {
			continue
		}

		type voteBucket struct {
			votes       int
			sumAbsDays  float64
			sampleEp    int
			sampleTMDB  int
			sampleDate  string
			sampleDiff  float64
		}
		buckets := map[int]*voteBucket{}

		anchors := make([]int, 0, len(byAnchor))
		for a := range byAnchor {
			anchors = append(anchors, a)
		}
		sort.Ints(anchors)

		for _, anchor := range anchors {
			pub := byAnchor[anchor]
			// Each anchor episode votes at most once per delta (using its closest air_date).
			seenDeltaForAnchor := map[int]float64{}
			seenTMDBForAnchor := map[int]tmdbEp{}
			for _, te := range tmdbEps {
				delta := te.num - anchor
				if delta < 0 {
					continue
				}
				// diffDays > 0: RSS published after TMDB air_date (typical 0..7d)
				// diffDays < 0: SVIP/early rip published slightly before official air_date (-5..0d)
				diffDays := pub.Sub(te.airDate).Hours() / 24.0
				if diffDays < -5.0 || diffDays > 12.0 {
					continue
				}
				absD := math.Abs(diffDays)
				if prev, ok := seenDeltaForAnchor[delta]; !ok || absD < prev {
					seenDeltaForAnchor[delta] = absD
					seenTMDBForAnchor[delta] = te
				}
			}
			for delta, absD := range seenDeltaForAnchor {
				b := buckets[delta]
				if b == nil {
					b = &voteBucket{sampleDiff: 999}
					buckets[delta] = b
				}
				b.votes++
				b.sumAbsDays += absD
				te := seenTMDBForAnchor[delta]
				// Prefer newest matched episode as the human-readable sample
				if anchor >= b.sampleEp {
					b.sampleEp = anchor
					b.sampleTMDB = te.num
					b.sampleDate = te.dateStr
					b.sampleDiff = absD
				}
			}
		}

		bestDelta := -1
		var best *voteBucket
		for delta, b := range buckets {
			if best == nil {
				bestDelta, best = delta, b
				continue
			}
			if b.votes > best.votes {
				bestDelta, best = delta, b
			} else if b.votes == best.votes {
				avgB := b.sumAbsDays / float64(b.votes)
				avgBest := best.sumAbsDays / float64(best.votes)
				if avgB < avgBest-0.01 || (math.Abs(avgB-avgBest) <= 0.01 && delta < bestDelta) {
					bestDelta, best = delta, b
				}
			}
		}
		if best == nil {
			continue
		}
		avgDiff := best.sumAbsDays / float64(best.votes)
		confident := best.votes >= 2 || (best.votes == 1 && len(anchors) == 1 && avgDiff <= 3.5)
		if !confident {
			continue
		}

		// Build per-episode air dates and upper bound so outlier items mixing season + absolute
		// numbering (e.g. "S03E94" alongside "S03E38") are NOT blindly shifted to impossible episodes (S01E163).
		tmdbAirByNum := make(map[int]time.Time, len(tmdbEps))
		maxKnownEp := 0
		for _, te := range tmdbEps {
			tmdbAirByNum[te.num] = te.airDate
			if te.num > maxKnownEp {
				maxKnownEp = te.num
			}
		}
		for _, sd := range details.Seasons {
			if sd.Number == targetSeason && sd.EpisodeCount > maxKnownEp {
				maxKnownEp = sd.EpisodeCount
			}
		}
		if details.LastEpisode != nil && details.LastEpisode.Season == targetSeason && details.LastEpisode.Episode > maxKnownEp {
			maxKnownEp = details.LastEpisode.Episode
		}
		if details.NextEpisode != nil && details.NextEpisode.Season == targetSeason && details.NextEpisode.Episode > maxKnownEp {
			maxKnownEp = details.NextEpisode.Episode
		}

		// Apply the resolved mapping to valid items belonging to rawS.
		applied := 0
		for _, it := range items {
			if !it.Parsed.HasEpisode || it.Parsed.RawSeason != rawS {
				continue
			}
			mappedEp := it.Parsed.RawEpisode + bestDelta
			mappedEnd := it.Parsed.RawEpisodeEnd + bestDelta
			if maxKnownEp > 0 && mappedEp > maxKnownEp+10 {
				continue
			}
			if it.PubDate != nil {
				checkEp := mappedEnd
				if checkEp <= 0 {
					checkEp = mappedEp
				}
				if airDate, ok := tmdbAirByNum[checkEp]; ok {
					diffDays := math.Abs(it.PubDate.UTC().Sub(airDate).Hours() / 24.0)
					if diffDays > 30 {
						continue
					}
				}
			}
			it.Parsed.Season = targetSeason
			it.Parsed.Episode = mappedEp
			it.Parsed.EpisodeEnd = mappedEnd
			it.Parsed.Mapped = it.Parsed.Season != it.Parsed.RawSeason || it.Parsed.Episode != it.Parsed.RawEpisode
			if it.Parsed.EpisodeEnd > it.Parsed.Episode {
				it.Parsed.EpisodeLabel = fmt.Sprintf("S%02dE%02d-E%02d", it.Parsed.Season, it.Parsed.Episode, it.Parsed.EpisodeEnd)
			} else {
				it.Parsed.EpisodeLabel = fmt.Sprintf("S%02dE%02d", it.Parsed.Season, it.Parsed.Episode)
			}
			applied++
		}
		if applied == 0 {
			continue
		}

		mappings = append(mappings, AutoAlignMapping{
			SourceSeason:  rawS,
			TargetSeason:  targetSeason,
			EpisodeOffset: bestDelta,
			MatchedCount:  best.votes,
			TotalDated:    len(anchors),
			Sample:        fmt.Sprintf("%s 源S%02dE%02d → TMDB S%02dE%02d", best.sampleDate, rawS, best.sampleEp, targetSeason, best.sampleTMDB),
			Method:        "tmdb_air_date",
		})
	}
	return mappings, tmdbSeasons
}
