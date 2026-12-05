package organize

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type MissingEpisodeGroup struct {
	Title       string `json:"title"`
	TMDBID      int64  `json:"tmdb_id"`
	Season      int    `json:"season"`
	HaveCount   int    `json:"have_count"`
	MaxEpisode  int    `json:"max_episode"`
	Missing     []int  `json:"missing"`
	FolderPath  string `json:"folder_path,omitempty"`
}

type DeadSTRMEntry struct {
	MediaID    string `json:"media_id"`
	RemoteID   string `json:"remote_id"`
	Name       string `json:"name"`
	STRMPath   string `json:"strm_path"`
	OutputPath string `json:"output_path,omitempty"`
	Reason     string `json:"reason"`       // cloud_missing | local_missing | invalid_signature
	ReasonText string `json:"reason_text"`
}

type DuplicateItem struct {
	RemoteID   string        `json:"remote_id"`
	OutputPath string        `json:"output_path"`
	Quality    store.Quality `json:"quality"`
	IngestedAt time.Time     `json:"ingested_at"`
}

type DuplicateGroup struct {
	Key    string          `json:"key"`
	Kind   string          `json:"kind"`
	TMDBID int64           `json:"tmdb_id"`
	Title  string          `json:"title"`
	Season int             `json:"season,omitempty"`
	Episode int            `json:"episode,omitempty"`
	Items  []DuplicateItem `json:"items"`
}

type LibraryHealthReport struct {
	CheckedAt            time.Time             `json:"checked_at"`
	TotalMedia           int                   `json:"total_media"`
	TotalLinks           int                   `json:"total_links"`
	TotalShows           int                   `json:"total_shows"`
	MissingEpisodeGroups int                   `json:"missing_episode_groups"`
	DeadCount            int                   `json:"dead_count"`
	DuplicateGroups      int                   `json:"duplicate_groups"`
	MissingEpisodes      []MissingEpisodeGroup `json:"missing_episodes"`
	DeadEntries          []DeadSTRMEntry       `json:"dead_entries"`
	Duplicates           []DuplicateGroup      `json:"duplicates"`
}

func (s *Service) AuditLibraryHealth(ctx context.Context) (*LibraryHealthReport, error) {
	mediaList, err := s.Store.ListMedia(ctx)
	if err != nil {
		return nil, err
	}
	links, err := s.Store.ListLinks(ctx)
	if err != nil {
		return nil, err
	}

	linkByRemote := make(map[string]store.MediaLink, len(links))
	for _, l := range links {
		linkByRemote[l.RemoteID] = l
	}

	report := &LibraryHealthReport{
		CheckedAt:       time.Now().UTC(),
		TotalMedia:      len(mediaList),
		TotalLinks:      len(links),
		MissingEpisodes: []MissingEpisodeGroup{},
		DeadEntries:     []DeadSTRMEntry{},
		Duplicates:      []DuplicateGroup{},
	}

	// Helper to derive friendly title from cached TMDB or path.
	titleCache := map[string]string{}
	resolveTitle := func(kind string, tmdbID int64, fallbackPath string) string {
		if tmdbID > 0 && kind != "" {
			key := fmt.Sprintf("details:%s:%d", kind, tmdbID)
			if t, ok := titleCache[key]; ok && t != "" {
				return t
			}
			if raw, hit, err := s.Store.Cached(ctx, key); err == nil && hit {
				var d tmdb.Details
				if json.Unmarshal(raw, &d) == nil && d.Title != "" {
					titleCache[key] = d.Title
					return d.Title
				}
			}
		}
		return deriveTitleFromPath(fallbackPath)
	}

	// 1. Missing episode gap detection + 3. Duplicate version detection.
	type seasonKey struct {
		tmdbID int64
		season int
	}
	seasonEps := map[seasonKey]map[int]bool{}
	seasonPath := map[seasonKey]string{}
	shows := map[int64]bool{}
	dupBuckets := map[string]*DuplicateGroup{}

	for _, l := range links {
		if l.Deleted != "" || l.Unavailable || l.Suppressed != "" {
			continue
		}
		if l.Kind == "tv" && l.TMDBID > 0 {
			shows[l.TMDBID] = true
			if l.Season > 0 && l.Episode > 0 {
				sk := seasonKey{tmdbID: l.TMDBID, season: l.Season}
				if seasonEps[sk] == nil {
					seasonEps[sk] = map[int]bool{}
				}
				end := l.EpisodeEnd
				if end < l.Episode {
					end = l.Episode
				}
				if end-l.Episode > 50 {
					end = l.Episode
				}
				for ep := l.Episode; ep <= end; ep++ {
					seasonEps[sk][ep] = true
				}
				if seasonPath[sk] == "" {
					seasonPath[sk] = first(l.TitlePath, filepath.Dir(l.OutputPath))
				}

				dk := fmt.Sprintf("tv:%d:S%02dE%02d", l.TMDBID, l.Season, l.Episode)
				g := dupBuckets[dk]
				if g == nil {
					g = &DuplicateGroup{
						Key:     dk,
						Kind:    "tv",
						TMDBID:  l.TMDBID,
						Title:   resolveTitle("tv", l.TMDBID, l.OutputPath),
						Season:  l.Season,
						Episode: l.Episode,
					}
					dupBuckets[dk] = g
				}
				g.Items = append(g.Items, DuplicateItem{RemoteID: l.RemoteID, OutputPath: l.OutputPath, Quality: l.Quality, IngestedAt: l.IngestedAt})
			}
		} else if l.Kind == "movie" && l.TMDBID > 0 && l.Part == "" {
			dk := fmt.Sprintf("movie:%d", l.TMDBID)
			g := dupBuckets[dk]
			if g == nil {
				g = &DuplicateGroup{
					Key:    dk,
					Kind:   "movie",
					TMDBID: l.TMDBID,
					Title:  resolveTitle("movie", l.TMDBID, l.OutputPath),
				}
				dupBuckets[dk] = g
			}
			g.Items = append(g.Items, DuplicateItem{RemoteID: l.RemoteID, OutputPath: l.OutputPath, Quality: l.Quality, IngestedAt: l.IngestedAt})
		}
	}
	report.TotalShows = len(shows)

	for sk, eps := range seasonEps {
		maxEp := 0
		for ep := range eps {
			if ep > maxEp {
				maxEp = ep
			}
		}
		if maxEp <= 1 || maxEp > 2000 {
			continue
		}
		missing := []int{}
		for ep := 1; ep <= maxEp; ep++ {
			if !eps[ep] {
				missing = append(missing, ep)
			}
		}
		if len(missing) > 0 {
			report.MissingEpisodes = append(report.MissingEpisodes, MissingEpisodeGroup{
				Title:      resolveTitle("tv", sk.tmdbID, seasonPath[sk]),
				TMDBID:     sk.tmdbID,
				Season:     sk.season,
				HaveCount:  len(eps),
				MaxEpisode: maxEp,
				Missing:    missing,
				FolderPath: seasonPath[sk],
			})
		}
	}
	sort.Slice(report.MissingEpisodes, func(i, j int) bool {
		if report.MissingEpisodes[i].Title != report.MissingEpisodes[j].Title {
			return report.MissingEpisodes[i].Title < report.MissingEpisodes[j].Title
		}
		return report.MissingEpisodes[i].Season < report.MissingEpisodes[j].Season
	})

	for _, g := range dupBuckets {
		if len(g.Items) > 1 {
			report.Duplicates = append(report.Duplicates, *g)
		}
	}
	sort.Slice(report.Duplicates, func(i, j int) bool {
		return report.Duplicates[i].Key < report.Duplicates[j].Key
	})

	// 2. Dead / missing / broken STRM verification.
	for _, m := range mediaList {
		link, hasLink := linkByRemote[m.RemoteID]
		if hasLink && link.Deleted != "" {
			continue
		}
		if m.Missing > 0 || (hasLink && link.Unavailable) {
			report.DeadEntries = append(report.DeadEntries, DeadSTRMEntry{
				MediaID:    m.ID,
				RemoteID:   m.RemoteID,
				Name:       m.Name,
				STRMPath:   m.STRMPath,
				OutputPath: link.OutputPath,
				Reason:     "cloud_missing",
				ReasonText: "云端 115 源文件已失联或被删除",
			})
			continue
		}
		targetPath := first(link.OutputPath, m.STRMPath)
		if targetPath == "" {
			continue
		}
		info, statErr := os.Stat(targetPath)
		if statErr != nil || !info.Mode().IsRegular() {
			report.DeadEntries = append(report.DeadEntries, DeadSTRMEntry{
				MediaID:    m.ID,
				RemoteID:   m.RemoteID,
				Name:       m.Name,
				STRMPath:   m.STRMPath,
				OutputPath: link.OutputPath,
				Reason:     "local_missing",
				ReasonText: "本地 STRM 文件缺失，可一键重建修复",
			})
			continue
		}
		if len(s.Secret) > 0 && strings.EqualFold(filepath.Ext(targetPath), ".strm") {
			raw, readErr := os.ReadFile(targetPath)
			if readErr != nil || !validSTRMSignature(s.Secret, m.ID, strings.TrimSpace(string(raw))) {
				report.DeadEntries = append(report.DeadEntries, DeadSTRMEntry{
					MediaID:    m.ID,
					RemoteID:   m.RemoteID,
					Name:       m.Name,
					STRMPath:   m.STRMPath,
					OutputPath: link.OutputPath,
					Reason:     "invalid_signature",
					ReasonText: "STRM 内容损坏或签名与当前密钥不匹配",
				})
			}
		}
	}

	report.MissingEpisodeGroups = len(report.MissingEpisodes)
	report.DeadCount = len(report.DeadEntries)
	report.DuplicateGroups = len(report.Duplicates)
	return report, nil
}

func validSTRMSignature(secret []byte, expectedID, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	idx := strings.Index(u.Path, "/direct/")
	if idx < 0 {
		return false
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(u.Path[idx:], "/direct/"), "/"), "/")
	if len(parts) == 0 || parts[0] != expectedID {
		return false
	}
	sig := u.Query().Get("sig")
	return sig != "" && VerifyMedia(secret, expectedID, sig)
}

func deriveTitleFromPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "未命名作品"
	}
	segs := strings.Split(filepath.ToSlash(p), "/")
	for i := len(segs) - 2; i >= 0; i-- {
		seg := strings.TrimSpace(segs[i])
		if seg == "" || strings.HasPrefix(strings.ToLower(seg), "season ") {
			continue
		}
		return seg
	}
	return filepath.Base(p)
}
