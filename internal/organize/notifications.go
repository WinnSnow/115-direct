package organize

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func (s *Service) notifyOrganized(ctx context.Context, job *store.TransferJob, details *tmdb.Details, media []store.MediaEntry) {
	if s.Notify == nil || job.Sender == "" {
		return
	}
	body := fmt.Sprintf("《%s》这次整理了 %d 个视频，可以去媒体库看看了。", details.Title, len(media))
	if len(media) == 0 {
		body = fmt.Sprintf("《%s》媒体库里已经有了，这次没有需要添加的新视频。", details.Title)
	} else if details.Kind == "tv" {
		seasons := map[int]map[int]bool{}
		unknown := 0
		for _, item := range media {
			ep, ok := parseEpisode(filepath.Base(item.STRMPath))
			if !ok {
				ep, ok = parseEpisode(item.Name)
			}
			// Saved matching information includes manual season/episode corrections
			// and still works when a custom filename omits episode markers.
			if s.Store != nil && item.RemoteID != "" {
				if link, err := s.Store.MediaLink(ctx, item.RemoteID); err == nil && link.Kind == "tv" && link.TMDBID == details.ID && link.Episode > 0 {
					ep, ok = Episode{link.Season, link.Episode, link.EpisodeEnd}, true
				}
			}
			if ep.End == 0 {
				ep.End = ep.Start
			}
			if !ok || ep.Season < 0 || ep.Season > 99 || ep.Start < 1 || ep.End < ep.Start || ep.End > 999 {
				unknown++
				continue
			}
			if seasons[ep.Season] == nil {
				seasons[ep.Season] = map[int]bool{}
			}
			for number := ep.Start; number <= ep.End; number++ {
				seasons[ep.Season][number] = true
			}
		}
		if summary := organizedEpisodes(seasons); summary != "" {
			body = fmt.Sprintf("《%s》%s整理好了", details.Title, summary)
			if unknown > 0 {
				body += fmt.Sprintf("，另外还整理了 %d 个视频", unknown)
			}
			body += "，可以去媒体库看看了。"
		}
	}
	s.notify(job, "整理好了", body)
}

func organizedEpisodes(seasons map[int]map[int]bool) string {
	numbers := make([]int, 0, len(seasons))
	for number := range seasons {
		numbers = append(numbers, number)
	}
	sort.Ints(numbers)
	groups := make([]string, 0, len(numbers))
	for _, season := range numbers {
		episodes := make([]int, 0, len(seasons[season]))
		for episode := range seasons[season] {
			episodes = append(episodes, episode)
		}
		sort.Ints(episodes)
		ranges := []string{}
		for i := 0; i < len(episodes); i++ {
			start, end := episodes[i], episodes[i]
			for i+1 < len(episodes) && episodes[i+1] == end+1 {
				i++
				end = episodes[i]
			}
			label := strconv.Itoa(start)
			if end != start {
				label += "–" + strconv.Itoa(end)
			}
			ranges = append(ranges, label)
		}
		prefix := fmt.Sprintf("第 %d 季", season)
		if season == 0 {
			prefix = "特别篇"
		}
		groups = append(groups, prefix+"第 "+strings.Join(ranges, "、")+" 集")
	}
	return strings.Join(groups, "，")
}
