package rsssub

import (
	"context"
	"fmt"
	"strings"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/store"
)

func submissionTarget(sub *store.RSSSubscription, items []store.RSSItem) string {
	if sub.DeliveryTarget == "cms" {
		return "CMS 转存"
	}
	var share, offline bool
	for _, it := range items {
		if strings.HasPrefix(it.InfoHash, "115:") || it.JobID != "" {
			share = true
		} else {
			offline = true
		}
	}
	switch {
	case share && offline:
		return "115 离线下载和分享转存"
	case share:
		return "115 分享转存"
	default:
		return "115 离线下载"
	}
}

func (s *Service) notifyRSSItems(ctx context.Context, sub *store.RSSSubscription, items []store.RSSItem, title, keyPrefix string) {
	if s.Alert == nil || sub == nil || len(items) == 0 {
		return
	}
	mixed := keyPrefix == "rss:" && submissionTarget(sub, items) == "115 离线下载和分享转存"
	if mixed {
		title = fmt.Sprintf("追更已提交 %d 条任务", len(items))
	}
	var body strings.Builder
	for i, it := range items {
		line := organize.RSSItemLabel(sub, it)
		if mixed {
			line += " · " + submissionTarget(sub, []store.RSSItem{it})
		}
		// Leave room for the WeCom header and a count within its 2048-byte limit.
		if body.Len()+len(line) > 1900 {
			fmt.Fprintf(&body, "\n另有 %d 条资源", len(items)-i)
			break
		}
		if i > 0 {
			body.WriteByte('\n')
		}
		body.WriteString(line)
	}
	s.Alert(ctx, "ingest_done", keyPrefix+sub.ID+":"+items[0].InfoHash, notice.Message{
		Title: title, Body: body.String(), Artwork: organize.RSSArtwork(sub, items[0]),
	})
}

type offlineNotices struct {
	handedOff map[*store.RSSSubscription][]store.RSSItem
	failed    map[string][]store.RSSItem
}

func replaced(item store.RSSItem, next *CheckSummary) bool {
	if next == nil {
		return false
	}
	for _, it := range next.Items {
		if it.InfoHash != "" && it.InfoHash == item.InfoHash {
			return true
		}
		if item.Episode > 0 && it.Episode > 0 && it.Season == item.Season && it.Episode <= item.Episode && max(it.Episode, it.EpisodeEnd) >= max(item.Episode, item.EpisodeEnd) {
			return true
		}
	}
	return false
}

func (s *Service) notifyOfflineFailures(ctx context.Context, id string, failed []store.RSSItem, next *CheckSummary) {
	if len(failed) == 0 || s.Alert == nil {
		return
	}
	sub, err := s.Store.GetRSSSubscription(ctx, id)
	if err != nil {
		return
	}
	var lines []string
	for _, it := range failed {
		if !replaced(it, next) {
			lines = append(lines, organize.RSSItemLabel(sub, it))
		}
	}
	if len(lines) > 0 {
		lines = append(lines, "请到「追更订阅」检查资源和离线任务。")
		s.Alert(ctx, "download_fail", "rss:failed:"+id+":"+failed[0].InfoHash, notice.Message{Title: "115 离线下载失败", Body: strings.Join(lines, "\n")})
	}
}
