package rsssub

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/local/115-direct/internal/tmdb"
)

// TMDBIMDbFinder is optional so existing discovery clients remain usable.
type TMDBIMDbFinder interface {
	FindByIMDbID(ctx context.Context, imdbID string) ([]tmdb.Candidate, error)
}

// Movie and TV IDs are separate namespaces. Try the movie first for a bare
// tmdb:<id>; never fall back to another kind when one is explicitly selected.
func (s *Service) mediaDetails(ctx context.Context, kind string, id int64) (*tmdb.Details, error) {
	if kind == "" {
		if det, err := s.TMDB.Details(ctx, "movie", id); err == nil && det != nil {
			return det, nil
		}
		kind = "tv"
	}
	if client, ok := s.TMDB.(interface {
		TVDetailsWithExternalIDs(context.Context, int64) (*tmdb.Details, error)
	}); ok && kind == "tv" {
		return client.TVDetailsWithExternalIDs(ctx, id)
	}
	return s.TMDB.Details(ctx, kind, id)
}

var (
	imdbQueryRE      = regexp.MustCompile(`(?i)\b(?:imdb\.com/title/)?(tt\d{6,10})\b`)
	tmdbQueryRE      = regexp.MustCompile(`(?i)^tmdb:(?:(movie|tv):)?(\d+)$`)
	mediaYearParenRE = regexp.MustCompile(`[(（\[【]\s*(19\d\d|20[0-3]\d)\s*[)）\]】]`)
	mediaYearEndRE   = regexp.MustCompile(`(?:^|[^0-9])(19\d\d|20[0-3]\d)$`)
)

// splitMediaYear is shared by catalog and release search. A numeric title on its
// own (1917, 2012) is a name, not a year filter.
func splitMediaYear(query string) (string, int) {
	q := strings.TrimSpace(query)
	var base, digits string
	if loc := mediaYearParenRE.FindStringSubmatchIndex(q); loc != nil {
		base = cleanSearchTitle(q[:loc[0]] + " " + q[loc[1]:])
		digits = q[loc[2]:loc[3]]
	} else if loc := mediaYearEndRE.FindStringSubmatchIndex(q); loc != nil {
		base = strings.TrimRight(q[:loc[2]], " ._-\t")
		digits = q[loc[2]:loc[3]]
	}
	if strings.TrimSpace(base) == "" {
		return q, 0
	}
	year, _ := strconv.Atoi(digits)
	return strings.TrimSpace(base), year
}

func mediaKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "movie":
		return "movie"
	case "tv":
		return "tv"
	}
	return ""
}

// SearchMedia resolves pasted identifiers without broadening them into keyword
// searches. Ordinary searches share discovery's parallel TMDB/Douban lookup.
func (s *Service) SearchMedia(ctx context.Context, req DiscoverRequest) (*DiscoverResponse, error) {
	q := strings.TrimSpace(req.Query)
	req.Source, req.Kind, req.Page = "search", mediaKind(req.Kind), max(req.Page, 1)
	out := &DiscoverResponse{Source: req.Source, Query: q, Page: req.Page, Items: []DiscoverItem{}}
	if q == "" {
		return out, nil
	}
	if extractDoubanID(q) != "" {
		return s.DiscoverMedia(ctx, req)
	}
	if m := imdbQueryRE.FindStringSubmatch(q); m != nil {
		finder, ok := s.TMDB.(TMDBIMDbFinder)
		if !ok {
			return nil, fmt.Errorf("当前 TMDB 客户端不支持 IMDb 查询")
		}
		id := strings.ToLower(m[1])
		tCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		cands, err := finder.FindByIMDbID(tCtx, id)
		if err != nil {
			return nil, fmt.Errorf("查询 IMDb 编号失败：%w", err)
		}
		for _, c := range cands {
			if req.Kind != "" && c.Kind != req.Kind {
				continue
			}
			item := discoverItemFromTMDBCandidate(c)
			item.IMDbID = id
			out.Items = append(out.Items, item)
		}
		s.enrichDiscoverItems(ctx, out.Items)
		return out, nil
	}
	if m := tmdbQueryRE.FindStringSubmatch(q); m != nil {
		if s.TMDB == nil {
			return nil, fmt.Errorf("未配置 TMDB API")
		}
		id, err := strconv.ParseInt(m[2], 10, 64)
		kind := mediaKind(m[1])
		if err != nil || id <= 0 || (kind != "" && req.Kind != "" && req.Kind != kind) {
			return out, nil
		}
		kind = nonEmpty(kind, req.Kind)
		tCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		det, err := s.mediaDetails(tCtx, kind, id)
		if err != nil {
			return nil, fmt.Errorf("查询 TMDB 详情失败：%w", err)
		}
		if det != nil {
			item := discoverItemFromTMDBCandidate(tmdb.Candidate{
				Kind: nonEmpty(det.Kind, kind), ID: id, Title: det.Title, OriginalTitle: det.OriginalTitle, Year: det.Year,
				Date: det.Date, Rating: det.Rating, Overview: det.Overview, PosterPath: det.PosterPath,
			})
			item.IMDbID = det.IMDbID
			out.Items = append(out.Items, item)
		}
		s.enrichDiscoverItems(ctx, out.Items)
		return out, nil
	}

	base, year := splitMediaYear(q)
	req.Query = base
	res, err := s.DiscoverMedia(ctx, req)
	if err != nil {
		return nil, err
	}
	res.Query = q
	sortMediaResults(res.Items, base, year)
	return res, nil
}

func sortMediaResults(items []DiscoverItem, title string, year int) {
	key := normalizeMediaKey(title)
	exact := func(it DiscoverItem) bool {
		return normalizeMediaKey(it.Title) == key || normalizeMediaKey(it.OriginalTitle) == key
	}
	metadata := func(it DiscoverItem) int {
		n := 0
		if it.PosterURL != "" || it.PosterPath != "" {
			n++
		}
		if it.Rating > 0 || it.DoubanRating > 0 {
			n++
		}
		return n
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if ea, eb := exact(a), exact(b); ea != eb {
			return ea
		}
		if year > 0 && (a.Year == year) != (b.Year == year) {
			return a.Year == year
		}
		if ma, mb := metadata(a), metadata(b); ma != mb {
			return ma > mb
		}
		return a.Year > b.Year // retain upstream popularity order for ties
	})
}
