package organize

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

// RSSMediaTitle is shared by submission, qB and organization errors. A feed
// with no query can contain several works, so don't use its name as a title.
func RSSMediaTitle(sub *store.RSSSubscription, it store.RSSItem) string {
	title := notice.Line(sub.TMDBTitle)
	query := notice.Line(sub.Query)
	name, _, _ := strings.Cut(notice.Line(sub.Name), " · ")
	if title == "" || (!hasHan(title) && hasHan(query)) {
		title = query
	}
	if !hasHan(title) {
		hint := tmdb.ExtractHint(notice.Line(it.Title)).Title
		switch {
		case hasHan(hint):
			title = hint
		case title == "":
			title = first(hint, name)
		case hasHan(name):
			title = name
		}
	}
	return first(strings.Trim(title, "《》 "), "订阅资源")
}

func resolution(labels ...string) int {
	for _, label := range labels {
		if label != "" {
			if res := ParseQuality(label).Resolution; res > 0 {
				return res
			}
		}
	}
	return 0
}

// RSSArtwork identifies only explicitly bound works, never a guess from a filename.
func RSSArtwork(sub *store.RSSSubscription, item store.RSSItem) notice.Artwork {
	if sub.TMDBID <= 0 {
		return notice.Artwork{}
	}
	return notice.Artwork{Kind: sub.TMDBKind, TMDBID: sub.TMDBID, Label: notice.Name(RSSMediaTitle(sub, item), 0)}
}

// RSSItemLabel uses the mapped season and episode, and the actual release
// resolution rather than the subscription's requested minimum.
func RSSItemLabel(sub *store.RSSSubscription, it store.RSSItem) string {
	label := notice.Name(RSSMediaTitle(sub, it), 0)
	if sub.TMDBKind != "movie" {
		if it.Season > 0 {
			label += fmt.Sprintf("第 %d 季", it.Season)
		}
		if it.Episode > 0 {
			if it.EpisodeEnd > it.Episode {
				label += fmt.Sprintf("第 %d–%d 集", it.Episode, it.EpisodeEnd)
			} else {
				label += fmt.Sprintf("第 %d 集", it.Episode)
			}
		}
	}
	return notice.WithResolution(label, resolution(it.QualityLabel, it.Title))
}

// ReleaseLabel is the local fallback when a transfer has no subscription.
func ReleaseLabel(raw string) string {
	clean := notice.Line(raw)
	hint := tmdb.ExtractHint(clean)
	if ep, ok := parseEpisode(clean); ok {
		return RSSItemLabel(&store.RSSSubscription{TMDBTitle: hint.Title}, store.RSSItem{
			Title: clean, Season: ep.Season, Episode: ep.Start, EpisodeEnd: ep.End,
		})
	}
	return notice.WithResolution(notice.Name(hint.Title, hint.Year), resolution(clean))
}

func (s *Service) jobLabel(ctx context.Context, job *store.TransferJob) string {
	if s.Store != nil && job.ID != "" {
		if item, err := s.Store.GetRSSItemByJobID(ctx, job.ID); err == nil {
			if sub, err := s.Store.GetRSSSubscription(ctx, item.SubscriptionID); err == nil {
				return RSSItemLabel(sub, *item)
			}
		}
	}
	return ReleaseLabel(job.Title)
}

type summaryGroup struct {
	seasons map[int]map[int]bool
	unknown int
}

func (g *summaryGroup) add(ep Episode) {
	if ep.End == 0 {
		ep.End = ep.Start
	}
	if ep.Season < 0 || ep.Season > 99 || ep.Start < 1 || ep.End < ep.Start || ep.End > 999 {
		g.unknown++
		return
	}
	if g.seasons == nil {
		g.seasons = map[int]map[int]bool{}
	}
	if g.seasons[ep.Season] == nil {
		g.seasons[ep.Season] = map[int]bool{}
	}
	for n := ep.Start; n <= ep.End; n++ {
		g.seasons[ep.Season][n] = true
	}
}

func (g *summaryGroup) description() string {
	label := organizedEpisodes(g.seasons)
	if g.unknown > 0 {
		if label != "" {
			label += "，另有 "
		}
		label += fmt.Sprintf("%d 个视频", g.unknown)
	}
	return label
}

type qualityGroups map[int]*summaryGroup

func (groups qualityGroups) add(res int, ep Episode) {
	if groups[res] == nil {
		groups[res] = &summaryGroup{}
	}
	groups[res].add(ep)
}

func (groups qualityGroups) lines(base string, movie bool) []string {
	var qualities []int
	for res := range groups {
		qualities = append(qualities, res)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(qualities)))
	var lines []string
	for _, res := range qualities {
		g := groups[res]
		label := base
		if !movie {
			if len(g.seasons) == 0 {
				label += " · "
			} else if strings.HasSuffix(label, "）") {
				label += " "
			}
			label += g.description()
		}
		lines = append(lines, notice.WithResolution(label, res))
	}
	return lines
}

// Group episodes by actual quality; never describe an entire mixed batch as 4K.
func (s *Service) mediaSummary(ctx context.Context, details *tmdb.Details, media []store.MediaEntry) string {
	groups := qualityGroups{}
	for _, item := range media {
		name := filepath.Base(item.STRMPath)
		ep, ok := parseEpisode(name)
		if !ok {
			ep, _ = parseEpisode(item.Name)
		}
		res := 0
		if item.RemoteID != "" && s.Store != nil {
			if link, err := s.Store.MediaLink(ctx, item.RemoteID); err == nil && link.TMDBID == details.ID && link.Kind == details.Kind {
				res = link.Quality.Resolution
				if link.Kind == "tv" && link.Episode > 0 {
					ep = Episode{link.Season, link.Episode, link.EpisodeEnd}
				}
			}
		}
		if res == 0 {
			res = resolution(item.Name, name)
		}
		groups.add(res, ep)
	}
	return strings.Join(groups.lines(mediaLabel(details), details.Kind == "movie"), "\n")
}

func mediaLabel(details *tmdb.Details) string {
	if details.Kind == "movie" {
		return notice.Name(details.Title, details.Year)
	}
	return notice.Name(details.Title, 0)
}

// shareSummary reads only the selected delta. Don't turn a file count into
// an episode range for packs without usable episode numbers.
func (s *Service) shareSummary(ctx context.Context, job *store.TransferJob, name string, sel shareSelection) string {
	files := sel.Selected
	if len(files) == 0 {
		files = sel.Snapshot.Files
	}
	var media []store.MediaEntry
	for _, f := range files {
		if classify(f.Entry.Name) == Video {
			media = append(media, store.MediaEntry{Name: f.Entry.Name})
		}
	}
	raw, _, _ := strings.Cut(notice.Line(first(name, job.Title)), " · ")
	hint := tmdb.ExtractHint(raw)
	title := first(hint.Title, raw)
	if title == "" && len(media) > 0 {
		title = tmdb.ExtractHint(media[0].Name).Title
	}
	if len(media) == 0 {
		return notice.Name(title, 0)
	}
	kind := job.TMDBKind
	if kind == "" && len(media) == 1 {
		if _, ok := parseEpisode(media[0].Name); !ok && hint.Year > 0 && hint.Kind != "tv" {
			kind = "movie"
		}
	}
	return s.mediaSummary(ctx, &tmdb.Details{Title: title, Kind: kind, Year: hint.Year}, media)
}
