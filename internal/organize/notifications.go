package organize

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func (s *Service) notifyOrganized(ctx context.Context, job *store.TransferJob, details *tmdb.Details, media []store.MediaEntry) {
	// A skipped qB file must still close its slot in the batch. The callback
	// sees an empty slice in that case, never a guessed list of files.
	if s.OnOrganized != nil && (len(media) > 0 || job.Source == "local") {
		s.OnOrganized(ctx, job, details, media)
	}
	if (s.Notify == nil && s.Alert == nil) || s.groupQBIngestNotice(job) {
		return
	}
	// Keep publication callbacks per movie, but send one receipt rather
	// than a burst of success messages. Problems still identify the child.
	if job.CollectionID != "" {
		if job.Sender != "" && s.Notify != nil {
			title, count, err := s.Store.CompletedCollection(ctx, job.CollectionID)
			if err == nil && count > 0 {
				s.notify(job, notice.Message{Title: "电影合集整理完成", Body: fmt.Sprintf("%s：%d 部影片已全部处理。", title, count)})
			}
		}
		return
	}
	if len(media) == 0 {
		// Only the original sender needs a receipt for a no-op.
		s.notify(job, notice.Message{Title: "媒体库已有", Body: mediaLabel(details) + "\n本次未新增视频。"})
		return
	}
	title := "剧集已入库"
	if details.Kind == "movie" {
		title = "电影已入库"
	}
	msg := notice.Message{Title: title, Body: s.mediaSummary(ctx, details, media), Artwork: ingestArtwork(details, mediaLabel(details))}
	if job.Sender != "" {
		s.notify(job, msg)
	} else if s.Alert != nil {
		s.Alert(context.Background(), "ingest_done", "done:"+job.ID, msg)
	}
}

func ingestArtwork(d *tmdb.Details, label string) notice.Artwork {
	return notice.Artwork{
		Kind: d.Kind, TMDBID: d.ID, Label: label,
		PosterPath: d.PosterPath, BackdropPath: d.BackdropPath,
	}
}

func (s *Service) notifyProblem(job *store.TransferJob, prefix, title, body string) {
	if job.Sender != "" && job.Source != "inbox" {
		s.notify(job, notice.Message{Title: title, Body: body})
	} else if s.Alert != nil {
		s.Alert(context.Background(), "organize_fail", prefix+job.ID, notice.Message{Title: title, Body: body})
	}
}

func (s *Service) notifyFailure(job *store.TransferJob) {
	if (s.Alert == nil && s.Notify == nil) || s.groupQBIngestNotice(job) {
		return
	}
	text := "请到「入库与追更 → 分享转存」查看任务详情并重试。"
	switch {
	case strings.Contains(job.Error, "暂存目录暂无文件"):
		text = "暂存目录为空。请确认 115 下载完成后重试整理。"
	case strings.Contains(job.Error, "尚未配置"):
		text = "请检查接收目录和整理目录的设置后重试。"
	case strings.Contains(job.Error, "没有可整理的媒体文件"):
		text = "未找到视频，请检查源文件后重试。"
	case isTerminalShareExpiredErr(job.Error):
		text = "分享已失效，请更换分享链接。"
	case strings.Contains(job.Error, "限流") || strings.Contains(job.Error, "冷静期"):
		text = "115 已限流，请在限制解除后重试。"
	case strings.Contains(job.Error, "超时") || strings.Contains(job.Error, "timeout") || strings.Contains(job.Error, "deadline exceeded"):
		text = "连接超时，请检查网络后重试。"
	}
	s.notifyProblem(job, "fail:", "整理失败", s.jobLabel(context.Background(), job)+"\n"+text)
}

func (s *Service) notifyWaitingMatch(ctx context.Context, job *store.TransferJob, candidates []tmdb.Candidate) {
	if (s.Notify == nil && s.Alert == nil) || s.groupQBIngestNotice(job) {
		return
	}
	if len(candidates) == 0 {
		reason := "未找到匹配结果。"
		switch {
		case strings.Contains(job.Error, "电影类型冲突"):
			reason = "包含季集信息，请选择剧集。"
		case !strings.Contains(job.Error, "置信度") && job.Error != "":
			reason = "请核对作品和季集信息。"
		}
		s.notifyProblem(job, "match:", "请手动匹配", s.jobLabel(ctx, job)+"\n"+reason+"\n打开「入库与追更 → 分享转存」，选择「人工选 TMDB」。")
		return
	}
	limit := min(5, len(candidates))
	var lines []string
	options := make([]string, limit)
	for i, c := range candidates[:limit] {
		options[i] = strconv.Itoa(i + 1)
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, notice.Candidate(c.Title, c.Kind, c.Year)))
	}
	reply := strings.Join(options, " 或 ")
	if limit > 2 {
		reply = fmt.Sprintf("1–%d 中的一个编号", limit)
	}
	if s.Store != nil {
		pending, err := s.Store.ListWaitingMatchJobs(ctx, job.Sender, 2)
		if err == nil && len(pending) > 1 {
			lines = append([]string{"待匹配 " + s.jobLabel(ctx, job)}, lines...)
			reply = fmt.Sprintf("「确认 %s 1」选择第 1 项，末位可换为其他候选编号", job.ID)
		}
	}
	lines = append(lines, "回复 "+reply+"，确认后继续整理。")
	s.notifyProblem(job, "match:", "请确认影片", strings.Join(lines, "\n"))
}

// ShareReceipt formats a direct reply without changing the submission result
// returned to the web UI or echoing the original share link.
func (s *Service) ShareReceipt(ctx context.Context, job *store.TransferJob) string {
	if job.Duplicate {
		switch job.Status {
		case "completed", "cleaned":
			if strings.Contains(job.SubmissionMessage, "没有新增") {
				return notice.Text("分享暂无更新", ReleaseLabel(job.Title)+"\n未发现新增或变更的视频。")
			}
			if strings.Contains(job.SubmissionMessage, "检查间隔") {
				return notice.Text("分享已转存", "仍在检查间隔内。发送「检查更新 分享链接」可立即核对。")
			}
			return notice.Text("分享已转存", "无需重复发送。")
		case "failed":
			return notice.Text("分享转存失败", "请到「入库与追更 → 分享转存」重试原任务。")
		case "waiting_match":
			return notice.Text("分享待匹配", "请先确认影片，无需重复转存。")
		default:
			return notice.Text("分享正在处理", "无需重复提交。")
		}
	}
	title := "已提交 115 分享转存"
	if job.ShareUpdate {
		title = "已提交 115 增量转存"
	}
	var sel shareSelection
	if s.Store != nil {
		_ = s.Store.GetSetting(ctx, "share_selection:"+job.ID, &sel)
	}
	return notice.Text(title, s.shareSummary(ctx, job, "", sel))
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
