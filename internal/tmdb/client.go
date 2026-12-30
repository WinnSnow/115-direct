package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/local/115-direct/internal/store"
)

type discoverCacheEntry struct {
	items     []Candidate
	fetchedAt time.Time
}

type Client struct {
	HTTP      *http.Client
	ImageHTTP *http.Client
	BaseURL   string
	Token     func(context.Context) (string, error)
	Cache     *store.Store
	// Set only on a short-lived manual scrape client, never on the shared client.
	refresh *MetadataRefresh

	discoverMu    sync.RWMutex
	discoverCache map[string]discoverCacheEntry
}

type Candidate struct {
	Kind          string   `json:"kind"`
	ID            int64    `json:"id"`
	Title         string   `json:"title"`
	OriginalTitle string   `json:"original_title"`
	Year          int      `json:"year,omitempty"`
	Date          string   `json:"date,omitempty"`
	Rating        float64  `json:"rating,omitempty"`
	Score         float64  `json:"score"`
	Reasons       []string `json:"reasons,omitempty"`
	Overview      string   `json:"overview,omitempty"`
	PosterPath    string   `json:"poster_path,omitempty"`
}

type Person struct {
	ID          int64  `json:"id,omitempty"`
	Name        string `json:"name"`
	Role        string `json:"role,omitempty"`
	Job         string `json:"job,omitempty"`
	ProfilePath string `json:"profile_path,omitempty"`
	Order       int    `json:"order,omitempty"`
}

type Details struct {
	Kind             string          `json:"kind"`
	ID               int64           `json:"id"`
	Title            string          `json:"title"`
	OriginalTitle    string          `json:"original_title"`
	Year             int             `json:"year"`
	OriginalLanguage string          `json:"original_language,omitempty"`
	SearchTitles     []string        `json:"-"` // Localized release names from this work's translations.
	OriginCountries  []string        `json:"origin_countries,omitempty"`
	GenreIDs         []int           `json:"genre_ids,omitempty"`
	Genres           []string        `json:"genres,omitempty"`
	Overview         string          `json:"overview,omitempty"`
	Tagline          string          `json:"tagline,omitempty"`
	Date             string          `json:"date,omitempty"`
	PosterPath       string          `json:"poster_path,omitempty"`
	BackdropPath     string          `json:"backdrop_path,omitempty"`
	Rating           float64         `json:"rating,omitempty"`
	VoteCount        int             `json:"vote_count,omitempty"`
	Runtime          int             `json:"runtime,omitempty"`
	IMDbID           string          `json:"imdb_id,omitempty"`
	TVDBID           int64           `json:"tvdb_id,omitempty"`
	Certification    string          `json:"certification,omitempty"`
	CollectionName   string          `json:"collection_name,omitempty"`
	Studios          []string        `json:"studios,omitempty"`
	Directors        []Person        `json:"directors,omitempty"`
	Writers          []Person        `json:"writers,omitempty"`
	Actors           []Person        `json:"actors,omitempty"`
	CreditsLoaded    bool            `json:"credits_loaded,omitempty"`
	Seasons          []SeasonSummary `json:"seasons,omitempty"`
	EpisodeCount     int             `json:"episode_count,omitempty"`
	Status           string          `json:"status,omitempty"`
	InProduction     bool            `json:"in_production,omitempty"`
	LastEpisode      *EpisodeBrief   `json:"last_episode_to_air,omitempty"`
	NextEpisode      *EpisodeBrief   `json:"next_episode_to_air,omitempty"`
}

type EpisodeBrief struct {
	Season  int    `json:"season_number"`
	Episode int    `json:"episode_number"`
	Name    string `json:"name,omitempty"`
	AirDate string `json:"air_date,omitempty"`
	Type    string `json:"episode_type,omitempty"`
}

type SeasonSummary struct {
	ID           int64  `json:"id"`
	Number       int    `json:"season_number"`
	Title        string `json:"name"`
	EpisodeCount int    `json:"episode_count"`
	Date         string `json:"air_date,omitempty"`
	PosterPath   string `json:"poster_path,omitempty"`
	Overview     string `json:"overview,omitempty"`
}

func New(token func(context.Context) (string, error)) *Client {
	return &Client{HTTP: &http.Client{Timeout: 15 * time.Second}, BaseURL: "https://api.themoviedb.org/3", Token: token}
}

// /search/multi, /find and discovery lists use the same movie/TV fields.
// /find supplies the media type through the result bucket, not media_type.
type mediaResult struct {
	MediaType     string  `json:"media_type"`
	Title         string  `json:"title"`
	Name          string  `json:"name"`
	OriginalTitle string  `json:"original_title"`
	OriginalName  string  `json:"original_name"`
	ReleaseDate   string  `json:"release_date"`
	FirstAirDate  string  `json:"first_air_date"`
	Overview      string  `json:"overview"`
	PosterPath    string  `json:"poster_path"`
	VoteAverage   float64 `json:"vote_average"`
	ID            int64   `json:"id"`
}

func (r mediaResult) candidate(kind string) Candidate {
	title, original, date := r.Title, r.OriginalTitle, r.ReleaseDate
	if kind == "tv" {
		title, original, date = r.Name, r.OriginalName, r.FirstAirDate
	}
	if strings.TrimSpace(title) == "" {
		title = original
	}
	return Candidate{
		Kind: kind, ID: r.ID, Title: title, OriginalTitle: original,
		Year: parseYear(date), Date: date, Rating: r.VoteAverage,
		Overview: r.Overview, PosterPath: r.PosterPath,
	}
}

var imdbTitleID = regexp.MustCompile(`^tt[0-9]{6,10}$`)

// FindByIMDbID looks up titles only, excluding people, seasons and episodes.
func (c *Client) FindByIMDbID(ctx context.Context, imdbID string) ([]Candidate, error) {
	imdbID = strings.ToLower(strings.TrimSpace(imdbID))
	if !imdbTitleID.MatchString(imdbID) {
		return nil, fmt.Errorf("invalid IMDb title ID")
	}
	var response struct {
		Movies []mediaResult `json:"movie_results"`
		TV     []mediaResult `json:"tv_results"`
	}
	params := url.Values{"external_source": {"imdb_id"}, "language": {"zh-CN"}}
	if err := c.get(ctx, "/find/"+imdbID, params, &response); err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(response.Movies)+len(response.TV))
	for _, item := range response.Movies {
		out = append(out, item.candidate("movie"))
	}
	for _, item := range response.TV {
		out = append(out, item.candidate("tv"))
	}
	return out, nil
}

func (c *Client) Search(ctx context.Context, query string) ([]Candidate, error) {
	return c.SearchPage(ctx, query, 1)
}

func (c *Client) SearchPage(ctx context.Context, query string, page int) ([]Candidate, error) {
	if page <= 0 {
		page = 1
	}
	if page > 10 {
		page = 10
	}
	var response struct {
		Results []mediaResult `json:"results"`
	}
	params := url.Values{"query": {query}, "language": {"zh-CN"}, "include_adult": {"false"}, "page": {strconv.Itoa(page)}}
	if err := c.get(ctx, "/search/multi", params, &response); err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(response.Results))
	for _, item := range response.Results {
		if item.MediaType != "movie" && item.MediaType != "tv" {
			continue
		}
		out = append(out, item.candidate(item.MediaType))
	}
	return out, nil
}

// DiscoverList fetches curated TMDB discovery/trending lists with a 30-minute in-memory TTL cache.
func (c *Client) DiscoverList(ctx context.Context, category string, page int) ([]Candidate, error) {
	if page <= 0 {
		page = 1
	}
	if page > 20 {
		page = 20
	}
	var path, defaultKind string
	params := url.Values{"language": {"zh-CN"}, "page": {strconv.Itoa(page)}}
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "cn_tv":
		path = "/discover/tv"
		defaultKind = "tv"
		params.Set("with_origin_country", "CN")
		params.Set("sort_by", "popularity.desc")
	case "on_the_air":
		path = "/tv/on_the_air"
		defaultKind = "tv"
	case "trending_tv":
		path = "/trending/tv/week"
		defaultKind = "tv"
	case "us_tv":
		path = "/discover/tv"
		defaultKind = "tv"
		params.Set("with_origin_country", "US|GB")
		params.Set("sort_by", "popularity.desc")
	case "jpkr_tv":
		path = "/discover/tv"
		defaultKind = "tv"
		params.Set("with_origin_country", "JP|KR")
		params.Set("sort_by", "popularity.desc")
	case "anime":
		path = "/discover/tv"
		defaultKind = "tv"
		params.Set("with_genres", "16")
		params.Set("sort_by", "popularity.desc")
	case "trending_movie":
		path = "/trending/movie/week"
		defaultKind = "movie"
	case "now_playing":
		path = "/movie/now_playing"
		defaultKind = "movie"
	default:
		return nil, fmt.Errorf("unsupported TMDB discover category: %s", category)
	}

	cacheKey := fmt.Sprintf("%s:%d", strings.ToLower(strings.TrimSpace(category)), page)
	c.discoverMu.RLock()
	if c.discoverCache != nil {
		if entry, ok := c.discoverCache[cacheKey]; ok && time.Since(entry.fetchedAt) < 30*time.Minute {
			items := make([]Candidate, len(entry.items))
			copy(items, entry.items)
			c.discoverMu.RUnlock()
			return items, nil
		}
	}
	c.discoverMu.RUnlock()

	var response struct {
		Results []mediaResult `json:"results"`
	}
	if err := c.getUncached(ctx, path, params, &response); err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(response.Results))
	for _, item := range response.Results {
		kind := item.MediaType
		if kind == "" {
			kind = defaultKind
		}
		if kind != "movie" && kind != "tv" {
			continue
		}
		out = append(out, item.candidate(kind))
	}
	c.discoverMu.Lock()
	if c.discoverCache == nil {
		c.discoverCache = map[string]discoverCacheEntry{}
	}
	c.discoverCache[cacheKey] = discoverCacheEntry{items: out, fetchedAt: time.Now()}
	c.discoverMu.Unlock()
	return out, nil
}

func (c *Client) Details(ctx context.Context, kind string, id int64) (*Details, error) {
	return c.DetailsFresh(ctx, kind, id, 0)
}

func (c *Client) DetailsFresh(ctx context.Context, kind string, id int64, maxAge time.Duration) (*Details, error) {
	return c.details(ctx, kind, id, maxAge, url.Values{"language": {"zh-CN"}})
}

// Include the IMDb ID and localized names in the same series lookup. A
// Korean show's display and original names may both differ from its
// English release name.
func (c *Client) TVDetailsWithExternalIDs(ctx context.Context, id int64) (*Details, error) {
	return c.details(ctx, "tv", id, 0, url.Values{"language": {"zh-CN"}, "append_to_response": {"external_ids,translations"}})
}

func (c *Client) details(ctx context.Context, kind string, id int64, maxAge time.Duration, params url.Values) (*Details, error) {
	if (kind != "movie" && kind != "tv") || id <= 0 {
		return nil, fmt.Errorf("invalid TMDB kind")
	}
	var response struct {
		ID               int64           `json:"id"`
		Title            string          `json:"title"`
		Name             string          `json:"name"`
		OriginalTitle    string          `json:"original_title"`
		OriginalName     string          `json:"original_name"`
		OriginalLanguage string          `json:"original_language"`
		OriginCountry    []string        `json:"origin_country"`
		ReleaseDate      string          `json:"release_date"`
		FirstAirDate     string          `json:"first_air_date"`
		Overview         string          `json:"overview"`
		Tagline          string          `json:"tagline"`
		PosterPath       string          `json:"poster_path"`
		BackdropPath     string          `json:"backdrop_path"`
		Rating           float64         `json:"vote_average"`
		VoteCount        int             `json:"vote_count"`
		Runtime          int             `json:"runtime"`
		IMDbID           string          `json:"imdb_id"`
		Collection       *struct {
			Name string `json:"name"`
		} `json:"belongs_to_collection"`
		Networks []struct {
			Name string `json:"name"`
		} `json:"networks"`
		ProductionCompanies []struct {
			Name string `json:"name"`
		} `json:"production_companies"`
		CreatedBy []struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			ProfilePath string `json:"profile_path"`
		} `json:"created_by"`
		Seasons          []SeasonSummary `json:"seasons"`
		EpisodeCount     int             `json:"number_of_episodes"`
		EpisodeRuntime   []int           `json:"episode_run_time"`
		Status           string          `json:"status"`
		InProduction     bool            `json:"in_production"`
		LastEpisode      *EpisodeBrief   `json:"last_episode_to_air"`
		NextEpisode      *EpisodeBrief   `json:"next_episode_to_air"`
		Production       []struct {
			Code string `json:"iso_3166_1"`
		} `json:"production_countries"`
		Genres []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"genres"`
		ExternalIDs struct {
			IMDbID string `json:"imdb_id"`
		} `json:"external_ids"`
		Translations struct {
			Items []translatedTitle `json:"translations"`
		} `json:"translations"`
	}
	path := "/" + kind + "/" + strconv.FormatInt(id, 10)
	if err := c.getWithMaxAge(ctx, path, params, maxAge, &response); err != nil {
		return nil, err
	}
	title, original, date := response.Title, response.OriginalTitle, response.ReleaseDate
	if kind == "tv" {
		title, original, date = response.Name, response.OriginalName, response.FirstAirDate
		if response.ExternalIDs.IMDbID != "" {
			response.IMDbID = response.ExternalIDs.IMDbID
		}
		if response.Runtime == 0 && len(response.EpisodeRuntime) > 0 {
			response.Runtime = response.EpisodeRuntime[0]
		}
	} else {
		response.Seasons = nil
		response.EpisodeCount = 0
	}
	if title == "" {
		title = original
	}
	if response.ID != id || strings.TrimSpace(title) == "" {
		if c.Cache != nil {
			_ = c.Cache.DeleteCached(ctx, c.cacheKey(path, params))
		}
		return nil, fmt.Errorf("invalid TMDB details for %s/%d", kind, id)
	}
	title = c.preferChineseTitle(ctx, kind, id, title)
	var searchTitles []string
	for _, tr := range response.Translations.Items {
		name := strings.TrimSpace(tr.Data.Name)
		if (tr.Language == "en" || tr.Language == "zh") && name != title && name != original {
			searchTitles = appendUnique(searchTitles, name)
		}
	}
	countries := uniqueUpper(response.OriginCountry)
	for _, country := range response.Production {
		countries = appendUnique(countries, strings.ToUpper(strings.TrimSpace(country.Code)))
	}
	genres := make([]int, 0, len(response.Genres))
	genreNames := make([]string, 0, len(response.Genres))
	for _, genre := range response.Genres {
		genres = append(genres, genre.ID)
		genreNames = append(genreNames, genre.Name)
	}
	studios := collectStudios(kind, response.Networks, response.ProductionCompanies)
	collectionName := ""
	if response.Collection != nil {
		collectionName = strings.TrimSpace(response.Collection.Name)
	}
	writers := []Person{}
	if kind == "tv" {
		for _, cr := range response.CreatedBy {
			if name := strings.TrimSpace(cr.Name); name != "" {
				writers = appendUniquePerson(writers, Person{ID: cr.ID, Name: name, Job: "Creator", ProfilePath: cr.ProfilePath})
			}
		}
	}
	return &Details{
		Kind: kind, ID: response.ID, Title: title, OriginalTitle: original, Year: parseYear(date),
		SearchTitles: searchTitles,
		OriginalLanguage: strings.ToLower(strings.TrimSpace(response.OriginalLanguage)),
		OriginCountries:  countries, GenreIDs: genres,
		Genres: genreNames, Overview: response.Overview, Tagline: strings.TrimSpace(response.Tagline),
		Date: date, PosterPath: response.PosterPath, BackdropPath: response.BackdropPath,
		Rating: response.Rating, VoteCount: response.VoteCount, Runtime: response.Runtime,
		IMDbID: strings.TrimSpace(response.IMDbID), CollectionName: collectionName,
		Studios: studios, Writers: writers,
		Seasons: response.Seasons, EpisodeCount: response.EpisodeCount,
		Status: strings.TrimSpace(response.Status), InProduction: response.InProduction,
		LastEpisode: response.LastEpisode, NextEpisode: response.NextEpisode,
	}, nil
}

// EnrichMetadata fetches cast, crew, studios, external IDs (IMDb/TVDB), and content certification
// via a single cached TMDB request so local NFO files are self-contained for offline media servers.
func (c *Client) EnrichMetadata(ctx context.Context, d *Details) error {
	if c == nil || d == nil || (d.Kind != "movie" && d.Kind != "tv") || d.ID <= 0 || d.CreditsLoaded {
		return nil
	}
	appendFields := "credits,external_ids,release_dates"
	if d.Kind == "tv" {
		appendFields = "credits,external_ids,content_ratings"
	}
	var resp struct {
		ID             int64  `json:"id"`
		Tagline        string `json:"tagline"`
		VoteCount      int    `json:"vote_count"`
		IMDbID         string `json:"imdb_id"`
		Collection     *struct {
			Name string `json:"name"`
		} `json:"belongs_to_collection"`
		Networks []struct {
			Name string `json:"name"`
		} `json:"networks"`
		ProductionCompanies []struct {
			Name string `json:"name"`
		} `json:"production_companies"`
		CreatedBy []struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			ProfilePath string `json:"profile_path"`
		} `json:"created_by"`
		ExternalIDs struct {
			IMDbID string `json:"imdb_id"`
			TVDBID int64  `json:"tvdb_id"`
		} `json:"external_ids"`
		Credits struct {
			Cast []struct {
				ID          int64  `json:"id"`
				Name        string `json:"name"`
				Character   string `json:"character"`
				ProfilePath string `json:"profile_path"`
				Order       *int   `json:"order"`
			} `json:"cast"`
			Crew []struct {
				ID          int64  `json:"id"`
				Name        string `json:"name"`
				Job         string `json:"job"`
				Department  string `json:"department"`
				ProfilePath string `json:"profile_path"`
			} `json:"crew"`
		} `json:"credits"`
		ReleaseDates struct {
			Results []struct {
				Country string `json:"iso_3166_1"`
				Items   []struct {
					Certification string `json:"certification"`
				} `json:"release_dates"`
			} `json:"results"`
		} `json:"release_dates"`
		ContentRatings struct {
			Results []struct {
				Country string `json:"iso_3166_1"`
				Rating  string `json:"rating"`
			} `json:"results"`
		} `json:"content_ratings"`
	}
	params := url.Values{"language": {"zh-CN"}, "append_to_response": {appendFields}}
	if err := c.get(ctx, "/"+d.Kind+"/"+strconv.FormatInt(d.ID, 10), params, &resp); err != nil {
		return err
	}
	if resp.ID != 0 && resp.ID != d.ID {
		return fmt.Errorf("mismatched TMDB credits response for %s/%d", d.Kind, d.ID)
	}
	if d.Tagline == "" {
		d.Tagline = strings.TrimSpace(resp.Tagline)
	}
	if d.VoteCount == 0 && resp.VoteCount > 0 {
		d.VoteCount = resp.VoteCount
	}
	if id := strings.TrimSpace(resp.ExternalIDs.IMDbID); id != "" {
		d.IMDbID = id
	} else if d.IMDbID == "" {
		d.IMDbID = strings.TrimSpace(resp.IMDbID)
	}
	if resp.ExternalIDs.TVDBID > 0 {
		d.TVDBID = resp.ExternalIDs.TVDBID
	}
	if d.CollectionName == "" && resp.Collection != nil {
		d.CollectionName = strings.TrimSpace(resp.Collection.Name)
	}
	if studios := collectStudios(d.Kind, resp.Networks, resp.ProductionCompanies); len(studios) > 0 {
		d.Studios = studios
	}
	if cert := pickCertification(d.Kind, resp.ReleaseDates.Results, resp.ContentRatings.Results); cert != "" {
		d.Certification = cert
	}

	directors := []Person{}
	writers := []Person{}
	for _, cr := range resp.Credits.Crew {
		name := strings.TrimSpace(cr.Name)
		if name == "" {
			continue
		}
		job := strings.TrimSpace(cr.Job)
		switch {
		case strings.EqualFold(job, "Director"):
			directors = appendUniquePerson(directors, Person{ID: cr.ID, Name: name, Job: job, ProfilePath: cr.ProfilePath})
		case isWriterRole(job, cr.Department):
			writers = appendUniquePerson(writers, Person{ID: cr.ID, Name: name, Job: job, ProfilePath: cr.ProfilePath})
		}
	}
	if d.Kind == "tv" {
		for _, cr := range resp.CreatedBy {
			if name := strings.TrimSpace(cr.Name); name != "" {
				writers = appendUniquePerson(writers, Person{ID: cr.ID, Name: name, Job: "Creator", ProfilePath: cr.ProfilePath})
			}
		}
	}
	if len(directors) > 0 {
		d.Directors = directors
	}
	if len(writers) > 0 {
		d.Writers = writers
	}

	cast := make([]Person, 0, len(resp.Credits.Cast))
	for idx, item := range resp.Credits.Cast {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		order := idx
		if item.Order != nil {
			order = *item.Order
		}
		cast = append(cast, Person{
			ID:          item.ID,
			Name:        name,
			Role:        strings.TrimSpace(item.Character),
			ProfilePath: strings.TrimSpace(item.ProfilePath),
			Order:       order,
		})
	}
	sort.SliceStable(cast, func(i, j int) bool { return cast[i].Order < cast[j].Order })
	actors := make([]Person, 0, min(len(cast), 30))
	for _, p := range cast {
		if len(actors) >= 30 {
			break
		}
		actors = appendUniquePerson(actors, p)
	}
	for i := range actors {
		actors[i].Order = i
	}
	if len(actors) > 0 {
		d.Actors = actors
	}
	d.CreditsLoaded = true
	return nil
}

// ImageURL returns a safe full TMDB image URL for NFO <thumb> references.
func ImageURL(path string) string {
	path = strings.TrimSpace(path)
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "..") || strings.ContainsAny(path, "?#\\") {
		return ""
	}
	return "https://image.tmdb.org/t/p/original" + path
}

func collectStudios(kind string, networks, companies []struct {
	Name string `json:"name"`
}) []string {
	out := []string{}
	if kind == "tv" {
		for _, n := range networks {
			out = appendUnique(out, strings.TrimSpace(n.Name))
		}
	}
	for _, c := range companies {
		out = appendUnique(out, strings.TrimSpace(c.Name))
	}
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

func isWriterRole(job, department string) bool {
	switch strings.ToLower(strings.TrimSpace(job)) {
	case "writer", "screenplay", "story", "teleplay", "creator", "novel", "characters":
		return true
	}
	return strings.EqualFold(strings.TrimSpace(department), "Writing")
}

func appendUniquePerson(list []Person, p Person) []Person {
	for _, existing := range list {
		if (p.ID > 0 && existing.ID == p.ID) || strings.EqualFold(existing.Name, p.Name) {
			return list
		}
	}
	return append(list, p)
}

func pickCertification(kind string, releases []struct {
	Country string `json:"iso_3166_1"`
	Items   []struct {
		Certification string `json:"certification"`
	} `json:"release_dates"`
}, tvRatings []struct {
	Country string `json:"iso_3166_1"`
	Rating  string `json:"rating"`
}) string {
	byCountry := map[string]string{}
	firstNonEmpty := ""
	if kind == "tv" {
		for _, r := range tvRatings {
			val := strings.TrimSpace(r.Rating)
			if val == "" {
				continue
			}
			cc := strings.ToUpper(strings.TrimSpace(r.Country))
			if _, ok := byCountry[cc]; !ok {
				byCountry[cc] = val
			}
			if firstNonEmpty == "" {
				firstNonEmpty = val
			}
		}
	} else {
		for _, r := range releases {
			cc := strings.ToUpper(strings.TrimSpace(r.Country))
			for _, item := range r.Items {
				val := strings.TrimSpace(item.Certification)
				if val == "" {
					continue
				}
				if _, ok := byCountry[cc]; !ok {
					byCountry[cc] = val
				}
				if firstNonEmpty == "" {
					firstNonEmpty = val
				}
			}
		}
	}
	for _, cc := range []string{"US", "CN", "HK", "TW", "GB"} {
		if val := byCountry[cc]; val != "" {
			return val
		}
	}
	return firstNonEmpty
}

type EpisodeDetails struct {
	ID         int64          `json:"id"`
	ShowID     int64          `json:"show_id,omitempty"`
	Season     *int           `json:"season_number,omitempty"`
	Number     int            `json:"episode_number"`
	Title      string         `json:"name"`
	Overview   string         `json:"overview"`
	Date       string         `json:"air_date"`
	Rating     float64        `json:"vote_average"`
	VoteCount  int            `json:"vote_count,omitempty"`
	Runtime    int            `json:"runtime"`
	StillPath  string         `json:"still_path"`
	Crew       []EpisodeCrew  `json:"crew,omitempty"`
	GuestStars []EpisodeGuest `json:"guest_stars,omitempty"`
}

type EpisodeCrew struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Job         string `json:"job"`
	Department  string `json:"department"`
	ProfilePath string `json:"profile_path"`
}

type EpisodeGuest struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	ProfilePath string `json:"profile_path"`
	Order       int    `json:"order"`
}

type SeasonDetails struct {
	ID         int64            `json:"id"`
	Number     int              `json:"season_number"`
	Title      string           `json:"name"`
	Overview   string           `json:"overview"`
	Date       string           `json:"air_date"`
	PosterPath string           `json:"poster_path"`
	Episodes   []EpisodeDetails `json:"episodes"`
}

func (c *Client) Season(ctx context.Context, id int64, number int) (*SeasonDetails, error) {
	return c.SeasonFresh(ctx, id, number, 0)
}

func (c *Client) SeasonFresh(ctx context.Context, id int64, number int, maxAge time.Duration) (*SeasonDetails, error) {
	if id <= 0 || number < 0 || number > 99 {
		return nil, fmt.Errorf("invalid TMDB season")
	}
	var result SeasonDetails
	err := c.getWithMaxAge(ctx, fmt.Sprintf("/tv/%d/season/%d", id, number), url.Values{"language": {"zh-CN"}}, maxAge, &result)
	if err == nil && result.Number != number {
		return nil, fmt.Errorf("invalid TMDB season response")
	}
	return &result, err
}

// Images are fetched only from TMDB, never from arbitrary metadata URLs.
func (c *Client) Image(ctx context.Context, path string) ([]byte, error) {
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "..") || strings.ContainsAny(path, "?#\\") {
		return nil, fmt.Errorf("invalid TMDB image path")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://image.tmdb.org/t/p/w780"+path, nil)
	if err != nil {
		return nil, err
	}
	if c.refresh != nil {
		req.Header.Set("Cache-Control", "no-cache")
	}
	client := c.ImageHTTP
	if client == nil {
		client = c.HTTP
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("TMDB image HTTP %d", resp.StatusCode)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		return nil, fmt.Errorf("invalid TMDB image content")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (12<<20)+1))
	if len(data) > 12<<20 {
		return nil, fmt.Errorf("TMDB image exceeds size limit")
	}
	return data, err
}

func uniqueUpper(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		result = appendUnique(result, strings.ToUpper(strings.TrimSpace(value)))
	}
	return result
}

func appendUnique(values []string, value string) []string {
	if value == "" {
		return values
	}
	for _, current := range values {
		if current == value {
			return values
		}
	}
	return append(values, value)
}

func (c *Client) cacheKey(path string, params url.Values) string {
	return store.ContentHash([]byte(c.BaseURL + path + "?" + params.Encode()))
}
func (c *Client) getUncached(ctx context.Context, path string, params url.Values, out any) error {
	token, err := c.Token(ctx)
	if err != nil || strings.TrimSpace(token) == "" {
		return fmt.Errorf("TMDB token is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path+"?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if c.refresh != nil {
		req.Header.Set("Cache-Control", "no-cache")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("TMDB HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 4<<20 {
		return fmt.Errorf("TMDB response exceeds size limit")
	}
	var envelope struct {
		Success *bool `json:"success"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	if envelope.Success != nil && !*envelope.Success {
		return fmt.Errorf("TMDB returned an unsuccessful response")
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	return c.getWithMaxAge(ctx, path, params, 0, out)
}

func (c *Client) getWithMaxAge(ctx context.Context, path string, params url.Values, maxAge time.Duration, out any) error {
	if c.refresh != nil {
		return c.refresh.fetch(ctx, path, params, out)
	}
	token, err := c.Token(ctx)
	if err != nil || strings.TrimSpace(token) == "" {
		return fmt.Errorf("TMDB token is not configured")
	}
	key := c.cacheKey(path, params)
	if c.Cache != nil {
		if raw, hit, err := c.Cache.CachedMaxAge(ctx, key, maxAge); err == nil && hit {
			if err := json.Unmarshal(raw, out); err == nil {
				c.Cache.Log(ctx, "recognition", "debug", "TMDB缓存命中 "+path+" · "+params.Get("query"))
				return nil
			}
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path+"?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("TMDB HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 4<<20 {
		return fmt.Errorf("TMDB response exceeds size limit")
	}
	var envelope struct {
		Success *bool `json:"success"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	if envelope.Success != nil && !*envelope.Success {
		return fmt.Errorf("TMDB returned an unsuccessful response")
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return err
	}
	if c.Cache != nil {
		kind := "details"
		label := path
		if strings.HasPrefix(path, "/search/") {
			kind = "search"
			label = params.Get("query")
		} else if strings.HasPrefix(path, "/find/") {
			kind = "search"
			label = strings.TrimPrefix(path, "/find/")
		} else if strings.Contains(path, "/season/") {
			kind = "season"
		}
		if err := c.Cache.PutCached(ctx, key, kind, label, raw); err != nil {
			c.Cache.Log(ctx, "recognition", "warning", "缓存写入失败："+err.Error())
		}
	}
	return nil
}

func parseYear(value string) int {
	if len(value) < 4 {
		return 0
	}
	year, _ := strconv.Atoi(value[:4])
	return year
}
