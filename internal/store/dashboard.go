package store

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DashboardLibrarySummary holds accurate counts of active published media links
// (excluding deleted, suppressed, unpublished, and cloud-unavailable rows).
type DashboardLibrarySummary struct {
	ActiveTotal int `json:"active_total"`
	MovieTitles int `json:"movie_titles"`
	MovieFiles  int `json:"movie_files"`
	TVShows     int `json:"tv_shows"`
	TVEpisodes  int `json:"tv_episodes"`
	OtherFiles  int `json:"other_files"`
	Unavailable int `json:"unavailable"`
}

// DashboardWork represents one deduplicated movie or TV show on the Dashboard Media Wall.
type DashboardWork struct {
	Key           string    `json:"key"`
	Kind          string    `json:"kind"`
	TMDBID        int64     `json:"tmdb_id,omitempty"`
	Title         string    `json:"title"`
	Year          string    `json:"year,omitempty"`
	Category      string    `json:"category,omitempty"`
	OutputPath    string    `json:"output_path"`
	TitlePath     string    `json:"title_path,omitempty"`
	ItemCount     int       `json:"item_count"`
	LatestSeason  int       `json:"latest_season,omitempty"`
	LatestEpisode int       `json:"latest_episode,omitempty"`
	Quality       Quality   `json:"quality"`
	UpdatedAt     time.Time `json:"updated_at"`
}

var (
	reSeasonFolder = regexp.MustCompile(`(?i)^(season\s*\d+|s\d+|specials)$`)
	reTMDBTag      = regexp.MustCompile(`\s*[\[\{]tmdb(?:id)?[-=]\d+[\]\}]`)
	reTrailingYear = regexp.MustCompile(`\s*[\(（]((?:19|20)\d{2})[\)）]\s*$`)
)

// DashboardLibrary aggregates active published library breakdown and up to recentLimit
// distinct works sorted by most recently ingested.
func (s *Store) DashboardLibrary(ctx context.Context, recentLimit int) (DashboardLibrarySummary, []DashboardWork, error) {
	if recentLimit <= 0 {
		recentLimit = 8
	}
	links, err := s.ListLinks(ctx)
	if err != nil {
		return DashboardLibrarySummary{}, nil, err
	}

	var summary DashboardLibrarySummary
	type workAgg struct {
		work          DashboardWork
		bestQScore    int
		bestRepSeason int
		bestRepEp     int
		bestRepAt     time.Time
	}
	groups := make(map[string]*workAgg)
	movieKeys := make(map[string]struct{})
	tvKeys := make(map[string]struct{})

	for _, l := range links {
		if strings.TrimSpace(l.Deleted) != "" || strings.TrimSpace(l.Suppressed) != "" {
			continue
		}
		if strings.TrimSpace(l.OutputPath) == "" {
			continue
		}
		if l.Unavailable {
			summary.Unavailable++
			continue
		}

		kind := strings.ToLower(strings.TrimSpace(l.Kind))
		if kind != "movie" && kind != "tv" {
			kind = "other"
		}

		summary.ActiveTotal++
		switch kind {
		case "movie":
			summary.MovieFiles++
		case "tv":
			summary.TVEpisodes++
		default:
			summary.OtherFiles++
		}

		title, year, category := extractWorkMeta(l.TitlePath, l.OutputPath)
		key := workGroupKey(kind, l.TMDBID, l.TitlePath, title)
		switch kind {
		case "movie":
			movieKeys[key] = struct{}{}
		case "tv":
			tvKeys[key] = struct{}{}
		}

		qScore := qualityRankScore(l.Quality)
		agg, ok := groups[key]
		if !ok {
			agg = &workAgg{
				work: DashboardWork{
					Key:           key,
					Kind:          kind,
					TMDBID:        l.TMDBID,
					Title:         title,
					Year:          year,
					Category:      category,
					OutputPath:    l.OutputPath,
					TitlePath:     l.TitlePath,
					ItemCount:     1,
					LatestSeason:  l.Season,
					LatestEpisode: maxEpisode(l.Episode, l.EpisodeEnd),
					Quality:       l.Quality,
					UpdatedAt:     l.IngestedAt,
				},
				bestQScore:    qScore,
				bestRepSeason: l.Season,
				bestRepEp:     maxEpisode(l.Episode, l.EpisodeEnd),
				bestRepAt:     l.IngestedAt,
			}
			groups[key] = agg
			continue
		}

		agg.work.ItemCount++
		if l.IngestedAt.After(agg.work.UpdatedAt) {
			agg.work.UpdatedAt = l.IngestedAt
		}
		if agg.work.Year == "" && year != "" {
			agg.work.Year = year
		}
		if agg.work.Category == "" && category != "" {
			agg.work.Category = category
		}
		if agg.work.TitlePath == "" && l.TitlePath != "" {
			agg.work.TitlePath = l.TitlePath
		}
		prevBestQ := agg.bestQScore
		if qScore > agg.bestQScore {
			agg.bestQScore = qScore
			agg.work.Quality = l.Quality
		}

		ep := maxEpisode(l.Episode, l.EpisodeEnd)
		if kind == "tv" {
			if l.Season > agg.work.LatestSeason || (l.Season == agg.work.LatestSeason && ep > agg.work.LatestEpisode) {
				agg.work.LatestSeason = l.Season
				agg.work.LatestEpisode = ep
			}
			if l.Season > agg.bestRepSeason ||
				(l.Season == agg.bestRepSeason && ep > agg.bestRepEp) ||
				(l.Season == agg.bestRepSeason && ep == agg.bestRepEp && l.IngestedAt.After(agg.bestRepAt)) {
				agg.bestRepSeason = l.Season
				agg.bestRepEp = ep
				agg.bestRepAt = l.IngestedAt
				agg.work.OutputPath = l.OutputPath
			}
		} else {
			if qScore > prevBestQ || (qScore == prevBestQ && l.IngestedAt.After(agg.bestRepAt)) {
				agg.bestRepAt = l.IngestedAt
				agg.work.OutputPath = l.OutputPath
			}
		}
	}

	summary.MovieTitles = len(movieKeys)
	summary.TVShows = len(tvKeys)

	works := make([]DashboardWork, 0, len(groups))
	for _, agg := range groups {
		works = append(works, agg.work)
	}
	sort.Slice(works, func(i, j int) bool {
		if !works[i].UpdatedAt.Equal(works[j].UpdatedAt) {
			return works[i].UpdatedAt.After(works[j].UpdatedAt)
		}
		if works[i].Title != works[j].Title {
			return works[i].Title < works[j].Title
		}
		return works[i].Key < works[j].Key
	})
	if len(works) > recentLimit {
		works = works[:recentLimit]
	}
	return summary, works, nil
}

func maxEpisode(ep, epEnd int) int {
	if epEnd > ep {
		return epEnd
	}
	return ep
}

func workGroupKey(kind string, tmdbID int64, titlePath, title string) string {
	if tmdbID > 0 {
		return fmt.Sprintf("%s:%d", kind, tmdbID)
	}
	if tp := strings.TrimSpace(titlePath); tp != "" {
		return fmt.Sprintf("%s:p:%s", kind, strings.ToLower(tp))
	}
	return fmt.Sprintf("%s:t:%s", kind, strings.ToLower(strings.TrimSpace(title)))
}

func extractWorkMeta(titlePath, outputPath string) (title, year, category string) {
	var rawTitleSeg, rawCatSeg string

	if tp := strings.TrimSpace(filepath.ToSlash(titlePath)); tp != "" {
		segs := splitCleanSegments(tp)
		if len(segs) >= 1 {
			rawTitleSeg = segs[len(segs)-1]
		}
		if len(segs) >= 2 {
			rawCatSeg = segs[len(segs)-2]
		}
	} else if op := strings.TrimSpace(filepath.ToSlash(outputPath)); op != "" {
		segs := splitCleanSegments(op)
		idx := -1
		for i := len(segs) - 2; i >= 0; i-- {
			if !reSeasonFolder.MatchString(segs[i]) {
				idx = i
				break
			}
		}
		if idx >= 0 {
			rawTitleSeg = segs[idx]
			if idx >= 1 {
				rawCatSeg = segs[idx-1]
			}
		} else if len(segs) > 0 {
			base := segs[len(segs)-1]
			rawTitleSeg = strings.TrimSuffix(base, filepath.Ext(base))
		}
	}

	cleaned := strings.TrimSpace(reTMDBTag.ReplaceAllString(rawTitleSeg, ""))
	if m := reTrailingYear.FindStringSubmatch(cleaned); len(m) == 2 {
		year = m[1]
		cleaned = strings.TrimSpace(reTrailingYear.ReplaceAllString(cleaned, ""))
	}
	title = cleaned
	if title == "" {
		title = "未命名媒体"
	}

	cat := strings.TrimSpace(rawCatSeg)
	lowerCat := strings.ToLower(cat)
	switch lowerCat {
	case "", "电影", "电视剧", "movie", "movies", "tv", "shows", "series", "115-strm", "strm", "mnt", "data", "zspace":
		category = ""
	default:
		category = cat
	}
	return title, year, category
}

func splitCleanSegments(p string) []string {
	parts := strings.Split(p, "/")
	out := make([]string, 0, len(parts))
	for _, s := range parts {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func qualityRankScore(q Quality) int {
	score := q.Resolution * 100
	switch strings.ToUpper(strings.TrimSpace(q.HDR)) {
	case "DV", "DOLBY VISION", "DOVI":
		score += 500
	case "HDR10+", "HDR10PLUS":
		score += 400
	case "HDR10":
		score += 300
	case "HDR", "HLG":
		score += 200
	}
	fpsDigits := strings.TrimRight(strings.ToLower(strings.TrimSpace(q.FPS)), "fps")
	if fps, err := strconv.Atoi(strings.TrimSpace(fpsDigits)); err == nil && fps > 0 {
		score += fps * 3
	}
	if q.Audio != "" {
		score += 20
	}
	if q.Codec != "" {
		score += 10
	}
	return score
}
