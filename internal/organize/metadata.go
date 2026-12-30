package organize

import (
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type uniqueID struct {
	Type    string `xml:"type,attr"`
	Default string `xml:"default,attr,omitempty"`
	Value   string `xml:",chardata"`
}

type nfoRating struct {
	Name    string  `xml:"name,attr"`
	Max     int     `xml:"max,attr,omitempty"`
	Default string  `xml:"default,attr,omitempty"`
	Value   float64 `xml:"value"`
	Votes   int     `xml:"votes,omitempty"`
}

type nfoRatings struct {
	Items []nfoRating `xml:"rating"`
}

type nfoSet struct {
	Name string `xml:"name"`
}

type nfoPerson struct {
	TMDBID int64  `xml:"tmdbid,attr,omitempty"`
	Name   string `xml:",chardata"`
}

type nfoActor struct {
	Name   string `xml:"name"`
	Role   string `xml:"role,omitempty"`
	Type   string `xml:"type,omitempty"`
	TMDBID int64  `xml:"tmdbid,omitempty"`
	Thumb  string `xml:"thumb,omitempty"`
	Order  int    `xml:"order"`
}

type metadataNFO struct {
	XMLName       xml.Name
	Generator     string      `xml:"generator,omitempty"`
	Title         string      `xml:"title"`
	OriginalTitle string      `xml:"originaltitle,omitempty"`
	ShowTitle     string      `xml:"showtitle,omitempty"`
	Tagline       string      `xml:"tagline,omitempty"`
	Plot          string      `xml:"plot,omitempty"`
	Year          int         `xml:"year,omitempty"`
	Premiered     string      `xml:"premiered,omitempty"`
	Aired         string      `xml:"aired,omitempty"`
	MPAA          string      `xml:"mpaa,omitempty"`
	Rating        float64     `xml:"rating,omitempty"`
	Votes         int         `xml:"votes,omitempty"`
	Ratings       *nfoRatings `xml:"ratings,omitempty"`
	Runtime       int         `xml:"runtime,omitempty"`
	TMDBID        int64       `xml:"tmdbid,omitempty"`
	IMDbID        string      `xml:"imdbid,omitempty"`
	TVDBID        int64       `xml:"tvdbid,omitempty"`
	IDs           []uniqueID  `xml:"uniqueid"`
	Genres        []string    `xml:"genre,omitempty"`
	Countries     []string    `xml:"country,omitempty"`
	Studios       []string    `xml:"studio,omitempty"`
	Set           *nfoSet     `xml:"set,omitempty"`
	Directors     []nfoPerson `xml:"director,omitempty"`
	Writers       []nfoPerson `xml:"credits,omitempty"`
	Actors        []nfoActor  `xml:"actor,omitempty"`
	Season        *int        `xml:"season,omitempty"`
	Episode       *int        `xml:"episode,omitempty"`
	Thumb         string      `xml:"thumb,omitempty"`
}

func writeAtomic(path string, data []byte) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == string(data) {
		return nil
	}
	return writeAtomicReplacement(path, data)
}
func writeAtomicReplacement(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".metadata-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err = file.Chmod(0o640); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func EnsureLocalDirectory(root, dir string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil || (rel != "." && !filepath.IsLocal(rel)) {
		return fmt.Errorf("本地路径超出 STRM 根目录")
	}
	if err := os.MkdirAll(root, 0o750); err != nil {
		return err
	}
	current, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	if rel == "." {
		return nil
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			if err := os.Mkdir(current, 0o750); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("本地目录包含符号链接或非目录项")
		}
	}
	return nil
}

func writeNFO(path string, value metadataNFO) error {
	if existing, err := os.ReadFile(path); err == nil {
		var nfo metadataNFO
		if xml.Unmarshal(existing, &nfo) != nil || nfo.Generator != "115 Direct" {
			return nil
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	value.Generator = "115 Direct"
	raw, err := xml.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append([]byte(xml.Header), append(raw, '\n')...))
}

func removeGeneratedNFO(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var nfo metadataNFO
	if xml.Unmarshal(data, &nfo) == nil && nfo.Generator == "115 Direct" {
		_ = os.Remove(path)
	}
}

func removeEmptyLocalParents(path, root string) {
	root = filepath.Clean(root)
	for path = filepath.Clean(path); path != root; path = filepath.Dir(path) {
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) {
			return
		}
		if err := os.Remove(path); err != nil {
			return
		}
	}
}

func (s *Service) artwork(ctx context.Context, root, dir, name, remote string, owners []string) {
	if remote == "" {
		return
	}
	body, _ := json.Marshal(imageStep{root, dir, name, remote, owners})
	id := "image:" + store.ContentHash(body)
	e, err := s.Store.Execution(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		e = &store.Execution{ID: id, Kind: "image", Status: "planned", Body: body}
		err = s.Store.PutExecution(ctx, *e)
	}
	if err == nil {
		err = s.resumeImage(ctx, e)
	}
	if err != nil {
		s.Store.Audit(ctx, "scrape", fmt.Sprintf("图片下载失败 %s/%s: %v", filepath.Base(dir), name, err))
	}
}

func buildTitleNFO(details *tmdb.Details) metadataNFO {
	ids := []uniqueID{{Type: "tmdb", Default: "true", Value: strconv.FormatInt(details.ID, 10)}}
	if imdb := strings.TrimSpace(details.IMDbID); imdb != "" {
		ids = append(ids, uniqueID{Type: "imdb", Value: imdb})
	}
	if details.TVDBID > 0 {
		ids = append(ids, uniqueID{Type: "tvdb", Value: strconv.FormatInt(details.TVDBID, 10)})
	}
	nfo := metadataNFO{
		XMLName:       xml.Name{Local: "movie"},
		Title:         details.Title,
		OriginalTitle: details.OriginalTitle,
		Tagline:       details.Tagline,
		Plot:          details.Overview,
		Year:          details.Year,
		Premiered:     details.Date,
		MPAA:          details.Certification,
		Rating:        details.Rating,
		Votes:         details.VoteCount,
		Runtime:       details.Runtime,
		TMDBID:        details.ID,
		IMDbID:        details.IMDbID,
		TVDBID:        details.TVDBID,
		IDs:           ids,
		Genres:        details.Genres,
		Countries:     details.OriginCountries,
		Studios:       details.Studios,
	}
	if details.Rating > 0 {
		nfo.Ratings = &nfoRatings{Items: []nfoRating{{Name: "themoviedb", Max: 10, Default: "true", Value: details.Rating, Votes: details.VoteCount}}}
	}
	if details.Kind == "movie" && strings.TrimSpace(details.CollectionName) != "" {
		nfo.Set = &nfoSet{Name: strings.TrimSpace(details.CollectionName)}
	}
	if details.Kind == "tv" {
		nfo.XMLName.Local = "tvshow"
	}
	for _, d := range details.Directors {
		nfo.Directors = append(nfo.Directors, nfoPerson{TMDBID: d.ID, Name: d.Name})
	}
	for _, w := range details.Writers {
		nfo.Writers = append(nfo.Writers, nfoPerson{TMDBID: w.ID, Name: w.Name})
	}
	for i, a := range details.Actors {
		order := a.Order
		if order == 0 && i > 0 {
			order = i
		}
		nfo.Actors = append(nfo.Actors, nfoActor{
			Name:   a.Name,
			Role:   a.Role,
			Type:   "Actor",
			TMDBID: a.ID,
			Thumb:  tmdb.ImageURL(a.ProfilePath),
			Order:  order,
		})
	}
	return nfo
}

func buildSeasonNFO(season *tmdb.SeasonDetails) metadataNFO {
	nfo := metadataNFO{XMLName: xml.Name{Local: "season"}, Title: season.Title, Plot: season.Overview, Premiered: season.Date, Season: &season.Number}
	if season.ID > 0 {
		nfo.IDs = []uniqueID{{Type: "tmdb", Default: "true", Value: strconv.FormatInt(season.ID, 10)}}
	}
	return nfo
}

func buildEpisodeNFO(details *tmdb.Details, ep Episode, info tmdb.EpisodeDetails, runtime int) metadataNFO {
	nfo := metadataNFO{
		XMLName:   xml.Name{Local: "episodedetails"},
		Title:     info.Title,
		ShowTitle: details.Title,
		Plot:      info.Overview,
		Aired:     info.Date,
		Rating:    info.Rating,
		Votes:     info.VoteCount,
		Runtime:   runtime,
		Season:    &ep.Season,
		Episode:   &ep.Start,
		IDs:       []uniqueID{{Type: "tmdb", Default: "true", Value: strconv.FormatInt(info.ID, 10)}},
	}
	if info.Rating > 0 {
		nfo.Ratings = &nfoRatings{Items: []nfoRating{{Name: "themoviedb", Max: 10, Default: "true", Value: info.Rating, Votes: info.VoteCount}}}
	}
	seenDir := map[string]bool{}
	seenWriter := map[string]bool{}
	for _, cr := range info.Crew {
		name := strings.TrimSpace(cr.Name)
		if name == "" {
			continue
		}
		job := strings.ToLower(strings.TrimSpace(cr.Job))
		switch {
		case job == "director":
			if !seenDir[strings.ToLower(name)] {
				seenDir[strings.ToLower(name)] = true
				nfo.Directors = append(nfo.Directors, nfoPerson{TMDBID: cr.ID, Name: name})
			}
		case job == "writer" || job == "screenplay" || job == "story" || job == "teleplay" || strings.EqualFold(strings.TrimSpace(cr.Department), "Writing"):
			if !seenWriter[strings.ToLower(name)] {
				seenWriter[strings.ToLower(name)] = true
				nfo.Writers = append(nfo.Writers, nfoPerson{TMDBID: cr.ID, Name: name})
			}
		}
	}
	seenGuest := map[string]bool{}
	for idx, g := range info.GuestStars {
		name := strings.TrimSpace(g.Name)
		if name == "" || seenGuest[strings.ToLower(name)] {
			continue
		}
		seenGuest[strings.ToLower(name)] = true
		if len(nfo.Actors) >= 20 {
			break
		}
		nfo.Actors = append(nfo.Actors, nfoActor{
			Name:   name,
			Role:   strings.TrimSpace(g.Character),
			Type:   "GuestStar",
			TMDBID: g.ID,
			Thumb:  tmdb.ImageURL(g.ProfilePath),
			Order:  idx,
		})
	}
	return nfo
}

func (s *Service) writeMetadata(ctx context.Context, cfg DirectoryConfig, details *tmdb.Details, media []store.MediaEntry) error {
	p := &ScrapeProgress{Source: "auto"}
	p.Total = len(media)
	defer s.activeScrape.Store(nil)
	return s.writeMetadataProgress(ctx, cfg, details, media, p)
}

func (s *Service) writeMetadataProgress(ctx context.Context, cfg DirectoryConfig, details *tmdb.Details, media []store.MediaEntry, p *ScrapeProgress) error {
	if len(media) == 0 {
		return nil
	}
	start := p.Files
	s.reportScrape(p, "获取作品资料", details.Title)
	enriched := *details
	if s.TMDB != nil {
		if err := s.TMDB.EnrichMetadata(ctx, &enriched); err != nil {
			s.Store.Audit(ctx, "scrape", fmt.Sprintf("补充演职员元数据失败 %s (%s/%d): %v", enriched.Title, enriched.Kind, enriched.ID, err))
		}
	}
	details = &enriched
	root := first(cfg.STRMPath, s.Defaults.STRMPath)
	owners := []string{}
	for _, m := range media {
		if m.RemoteID != "" {
			owners = append(owners, m.RemoteID)
		}
	}
	writeNFO := func(path string, nfo metadataNFO) error {
		assigned := owners
		for _, m := range media {
			if path == strings.TrimSuffix(m.STRMPath, filepath.Ext(m.STRMPath))+".nfo" && m.RemoteID != "" {
				assigned = []string{m.RemoteID}
				break
			}
		}
		return s.writeOwnedNFO(ctx, root, path, nfo, assigned)
	}
	if root == "" {
		return fmt.Errorf("STRM 目录尚未配置")
	}
	category, subcategory := s.mediaDirectories(ctx, details)
	dir := filepath.Join(root, category, subcategory, titleFolder(details))
	if len(media) > 0 {
		// Backfills use the actual existing title directory, not a newly guessed name.
		path := media[0].STRMPath
		if path == "" {
			path = filepath.Join(root, strings.TrimSuffix(media[0].RemotePath, filepath.Ext(media[0].RemotePath))+".strm")
		}
		dir = filepath.Dir(path)
		if details.Kind == "tv" {
			dir = filepath.Dir(dir)
		}
		if media[0].RemoteID != "" {
			link, err := s.Store.MediaLink(ctx, media[0].RemoteID)
			if err == nil && link.TitlePath != "" {
				dir = link.TitlePath
			} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
	}
	if err := validateMetadataDir(root, dir); err != nil {
		return err
	}
	nfo := buildTitleNFO(details)
	name := "movie.nfo"
	if details.Kind == "tv" {
		name = "tvshow.nfo"
	}
	if err := writeNFO(filepath.Join(dir, name), nfo); err != nil {
		return err
	}
	s.artwork(ctx, root, dir, "poster.jpg", details.PosterPath, owners)
	s.artwork(ctx, root, dir, "fanart.jpg", details.BackdropPath, owners)
	seasons := map[int]*tmdb.SeasonDetails{}
	artChecked := make(map[int]bool)
	missingStills := 0
	for i, item := range media {
		path := item.STRMPath
		if path == "" {
			path = filepath.Join(root, strings.TrimSuffix(item.RemotePath, filepath.Ext(item.RemotePath))+".strm")
		}
		p.Files = start + i
		s.reportScrape(p, "刮削元数据和图片", path)
		if err := validateMetadataDir(root, filepath.Dir(path)); err != nil {
			return err
		}
		if details.Kind == "movie" {
			if err := writeNFO(strings.TrimSuffix(path, filepath.Ext(path))+".nfo", nfo); err != nil {
				return err
			}
			continue
		}
		ep, ok := parseEpisode(filepath.Base(path))
		if item.RemoteID != "" {
			link, err := s.Store.MediaLink(ctx, item.RemoteID)
			if err == nil && link.Kind == "tv" && link.TMDBID == details.ID {
				ep = Episode{link.Season, link.Episode, link.EpisodeEnd}
				ok = link.Episode > 0
			} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if !ok {
			continue
		}
		season, exists := seasons[ep.Season]
		if !exists {
			var err error
			season, err = s.TMDB.Season(ctx, details.ID, ep.Season)
			if err != nil {
				return fmt.Errorf("刮削第 %d 季: %w", ep.Season, err)
			}
			seasons[ep.Season] = season
		}
		var info *tmdb.EpisodeDetails
		for i := range season.Episodes {
			if season.Episodes[i].Number == ep.Start {
				info = &season.Episodes[i]
				break
			}
		}
		// Only probe for files in this scrape. A future episode without
		// artwork should not force another request for a complete import.
		needStill := info != nil && info.ID > 0 && info.StillPath == ""
		if season.ID > 0 && !artChecked[ep.Season] && (season.PosterPath == "" || needStill) {
			artChecked[ep.Season] = true
			if err := s.TMDB.FillSeasonArtwork(ctx, details.ID, season); err != nil {
				s.Store.Log(ctx, "scrape", "warning", fmt.Sprintf("补充季海报和单集剧照失败 (tv/%d S%02d)，保留原有元数据", details.ID, ep.Season))
			}
		}
		if !exists {
			if err := writeNFO(filepath.Join(filepath.Dir(path), "season.nfo"), buildSeasonNFO(season)); err != nil {
				return err
			}
			s.artwork(ctx, root, filepath.Dir(path), "poster.jpg", season.PosterPath, owners)
		}
		if info != nil {
			runtime := info.Runtime
			if runtime <= 0 {
				runtime = seasonRuntime(season.Episodes)
			}
			if runtime <= 0 {
				runtime = details.Runtime
			}
			episodeNFO := buildEpisodeNFO(details, ep, *info, runtime)
			if err := writeNFO(strings.TrimSuffix(path, filepath.Ext(path))+".nfo", episodeNFO); err != nil {
				return err
			}
			if info.StillPath != "" {
				epOwners := owners
				if item.RemoteID != "" {
					epOwners = []string{item.RemoteID}
				}
				thumbName := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + "-thumb.jpg"
				s.artwork(ctx, root, filepath.Dir(path), thumbName, info.StillPath, epOwners)
			} else {
				missingStills++
			}
		} else {
			// Unreleased episodes must not inherit metadata from a different episode.
			fallback := metadataNFO{XMLName: xml.Name{Local: "episodedetails"}, Title: fmt.Sprintf("第 %d 集", ep.Start), ShowTitle: details.Title, Runtime: details.Runtime, Season: &ep.Season, Episode: &ep.Start}
			if err := writeNFO(strings.TrimSuffix(path, filepath.Ext(path))+".nfo", fallback); err != nil {
				return err
			}
			s.Store.Audit(ctx, "scrape", fmt.Sprintf("TMDB 尚无剧集信息 %s S%02dE%02d", details.Title, ep.Season, ep.Start))
		}
	}
	p.Files = start + len(media)
	p.MissingImages += missingStills
	summary := fmt.Sprintf("刮削完成 %s (%s/%d)，%d 个文件", details.Title, details.Kind, details.ID, len(media))
	if missingStills > 0 {
		summary += fmt.Sprintf("；%d 个文件未取得单集剧照地址", missingStills)
	}
	s.Store.Audit(ctx, "scrape", summary)
	return nil
}

func seasonRuntime(episodes []tmdb.EpisodeDetails) int {
	counts := map[int]int{}
	for _, episode := range episodes {
		if episode.Runtime > 0 {
			counts[episode.Runtime]++
		}
	}
	best, bestCount := 0, 0
	for runtime, count := range counts {
		if count > bestCount || (count == bestCount && (best == 0 || runtime < best)) {
			best, bestCount = runtime, count
		}
	}
	return best
}

func validateMetadataDir(root, dir string) error {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(realRoot, realDir)
	if err != nil || (rel != "." && !filepath.IsLocal(rel)) {
		return fmt.Errorf("刮削路径超出 STRM 根目录")
	}
	return nil
}

type ScrapeResult struct {
	Titles  int `json:"titles"`
	Files   int `json:"files"`
	Skipped int `json:"skipped"`
}

// ScrapeLibrary backfills local metadata serially without accessing 115 or obtaining CDN links.
func (s *Service) ScrapeLibrary(ctx context.Context) (*ScrapeResult, error) {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	defer s.activeScrape.Store(nil)
	return s.scrapeLibrary(ctx, &ScrapeProgress{Source: "scrape"})
}

func (s *Service) scrapeLibrary(ctx context.Context, p *ScrapeProgress) (*ScrapeResult, error) {
	s.reportScrape(p, "扫描本地成品", "")
	if s.Directories(ctx).PendingPath != "" {
		cfg := s.Directories(ctx)
		if err := CheckRoots(ctx, s.Store, cfg); err != nil {
			return nil, err
		}
		links, err := s.Store.ListLinks(ctx)
		if err != nil {
			return nil, err
		}
		groups := map[string][]store.MediaEntry{}
		identities := map[string]store.MediaLink{}
		result := &ScrapeResult{}
		for _, l := range links {
			if l.Deleted != "" || l.OutputPath == "" || l.TMDBID == 0 {
				continue
			}
			if !within(cfg.STRMPath, l.OutputPath) {
				result.Skipped++
				continue
			}
			if _, err := os.Stat(l.OutputPath); err != nil {
				continue
			}
			m, err := s.Store.GetMediaByRemoteID(ctx, l.RemoteID)
			if err != nil {
				return nil, err
			}
			entry := *m
			entry.STRMPath = l.OutputPath
			key := fmt.Sprintf("%s:%d:%s", l.Kind, l.TMDBID, filepath.Dir(l.OutputPath))
			groups[key] = append(groups[key], entry)
			p.Total++
			identities[key] = l
		}
		keys := make([]string, 0, len(groups))
		for key := range groups {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			items := groups[key]
			l := identities[key]
			s.reportScrape(p, "获取 TMDB 资料", items[0].STRMPath)
			details, err := s.TMDB.Details(ctx, l.Kind, l.TMDBID)
			if err != nil {
				return nil, err
			}
			if err := s.writeMetadataProgress(ctx, cfg, details, items, p); err != nil {
				return nil, err
			}
			result.Titles++
			result.Files += len(items)
		}
		return result, nil
	}
	var cfg DirectoryConfig
	if err := s.Store.GetSetting(ctx, "directories", &cfg); err != nil {
		cfg = s.Defaults
	}
	root := first(cfg.STRMPath, s.Defaults.STRMPath)
	groups := map[string][]store.MediaEntry{}
	result := &ScrapeResult{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !strings.EqualFold(filepath.Ext(path), ".strm") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) < 4 || (parts[0] != "电影" && parts[0] != "电视剧") || tmdb.ExtractHint(parts[2]).TMDBID == 0 {
			result.Skipped++
			return nil
		}
		key := filepath.Join(parts[0], parts[1], parts[2])
		groups[key] = append(groups[key], store.MediaEntry{Name: entry.Name(), STRMPath: path})
		p.Total++
		return nil
	})
	if err != nil {
		return result, err
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		kind := "movie"
		if strings.Split(filepath.ToSlash(key), "/")[0] == "电视剧" {
			kind = "tv"
		}
		id := tmdb.ExtractHint(filepath.Base(key)).TMDBID
		s.reportScrape(p, "获取 TMDB 资料", key)
		details, err := s.TMDB.Details(ctx, kind, id)
		if err != nil {
			return result, fmt.Errorf("刮削 %s: %w", key, err)
		}
		if details.ID != id {
			return result, fmt.Errorf("TMDB 返回条目不匹配 %s", strconv.FormatInt(id, 10))
		}
		if err := s.writeMetadataProgress(ctx, cfg, details, groups[key], p); err != nil {
			return result, err
		}
		result.Titles++
		result.Files += len(groups[key])
	}
	return result, nil
}
