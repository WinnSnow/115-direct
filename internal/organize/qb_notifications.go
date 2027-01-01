package organize

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

const qbIngestIdle = 15 * time.Minute

// Only the proactive receipt is grouped. A personal reply, CMS sync and the
// per-file organization/retry lifecycle are independent of this check.
func (s *Service) groupQBIngestNotice(j *store.TransferJob) bool {
	if s.Alert == nil || s.Store == nil || j.Source != "local" || j.Sender != "" || j.ID == "" {
		return false
	}
	grouped, err := s.Store.IsQBIngestJob(context.Background(), j.ID)
	if err != nil {
		slog.Warn("query qB ingest batch", "error", err)
		return false
	}
	if grouped {
		s.WakeQBIngestNotices()
	}
	return grouped
}

// WakeQBIngestNotices coalesces wakeups, not torrents. Membership and progress
// come from SQLite, so a missed wakeup or a restart cannot split a batch.
func (s *Service) WakeQBIngestNotices() {
	select {
	case s.qbNoticeWake <- struct{}{}:
	default:
	}
}

func (s *Service) qbIngestNoticeLoop(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := s.flushQBIngestNotices(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("check qB ingest notices", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.qbNoticeWake:
		}
	}
}

func (s *Service) flushQBIngestNotices(ctx context.Context, now time.Time) error {
	if s.Alert == nil {
		return nil
	}
	reports, err := s.Store.ClaimQBIngestReports(ctx, now.Add(-qbIngestIdle))
	if err != nil {
		return err
	}
	for _, r := range reports {
		key := "done:qb:" + r.Hash
		if r.Partial {
			key += ":progress"
		} else if r.Update {
			key += fmt.Sprintf(":update:%d", r.LastProgress.UnixNano())
		}
		category, msg := s.qbIngestNotice(ctx, r)
		s.Alert(ctx, category, key, msg)
	}
	return nil
}

type qbWork struct {
	kind, title string
	id          int64
	year        int
}

type qbWorkSummary struct {
	artwork     notice.Artwork
	byQuality   qualityGroups
	all         summaryGroup
	seasonTotal int
}

func (g *qbWorkSummary) fullSeason() bool {
	if g.seasonTotal < 1 || len(g.all.seasons) != 1 || g.all.unknown != 0 {
		return false
	}
	for season, eps := range g.all.seasons {
		if season <= 0 || len(eps) != g.seasonTotal {
			return false
		}
		for n := 1; n <= g.seasonTotal; n++ {
			if !eps[n] {
				return false
			}
		}
	}
	return true
}

type qbNoticeFile struct {
	work                    qbWork
	artwork                 notice.Artwork
	status                  string
	episode                 Episode
	resolution, seasonTotal int
}

// The persisted plan survives inbox cleanup and includes manual episode
// corrections. Never infer an episode range from the number of uploads.
func (s *Service) qbFileMedia(ctx context.Context, f store.QBIngestFile, fallback qbWork) qbNoticeFile {
	ep, _ := parseEpisode(f.Filename)
	file := qbNoticeFile{work: fallback, status: f.Status, episode: ep, resolution: resolution(f.Filename)}
	var p OrganizePlan
	if f.JobID == "" || s.Store.GetSetting(ctx, "organize_plan:"+f.JobID, &p) != nil {
		return file
	}
	if len(p.Items) == 1 {
		item := p.Items[0]
		if f.Status == "completed" && item.Skip != "" {
			file.status = "skipped"
		}
		if l := item.Link; l.Kind == "tv" && l.Episode > 0 {
			file.episode = Episode{l.Season, l.Episode, l.EpisodeEnd}
		}
		if item.Link.Quality.Resolution > 0 {
			file.resolution = item.Link.Quality.Resolution
		}
	} else if f.Status == "completed" && len(p.Items) == 0 {
		file.status = "skipped"
	}
	if d := p.Details; d != nil {
		file.artwork = ingestArtwork(d, notice.Name(d.Title, d.Year))
		file.work = qbWork{kind: d.Kind, title: d.Title, year: d.Year, id: d.ID}
		if d.Kind == "movie" {
			file.episode = Episode{}
		} else if d.Kind == "tv" {
			for _, season := range d.Seasons {
				if season.Number == file.episode.Season {
					file.seasonTotal = season.EpisodeCount
					break
				}
			}
		}
	}
	return file
}

func (s *Service) qbIngestNotice(ctx context.Context, r store.QBIngestReport) (string, notice.Message) {
	name := notice.Line(r.Title)
	if strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	}
	hint := tmdb.ExtractHint(name)
	fallback := qbWork{kind: hint.Kind, title: hint.Title, year: hint.Year}
	works := map[qbWork]*qbWorkSummary{}
	var order []qbWork
	issues := map[string]*summaryGroup{}
	var size int64
	for _, f := range r.Files {
		file := s.qbFileMedia(ctx, f, fallback)
		if status := file.status; status != "completed" {
			if issues[status] == nil {
				issues[status] = &summaryGroup{}
			}
			issues[status].add(file.episode)
			continue
		}
		g := works[file.work]
		if g == nil {
			g = &qbWorkSummary{byQuality: qualityGroups{}, seasonTotal: file.seasonTotal}
			works[file.work] = g
			order = append(order, file.work)
		}
		if g.artwork.PosterPath == "" && (file.artwork.PosterPath != "" || file.artwork.BackdropPath != "") {
			g.artwork = file.artwork
		}
		if g.seasonTotal != file.seasonTotal {
			g.seasonTotal = 0
		}
		g.byQuality.add(file.resolution, file.episode)
		g.all.add(file.episode)
		size += f.Size
	}

	category, title := "ingest_done", "qB 入库完成"
	var lines []string
	var episodes, unknown int
	for _, w := range order {
		g := works[w]
		lines = append(lines, g.byQuality.lines(notice.Name(w.title, w.year), w.kind == "movie")...)
		for _, eps := range g.all.seasons {
			episodes += len(eps)
		}
		unknown += g.all.unknown
	}
	if len(works) == 0 {
		lines = append(lines, notice.Name(hint.Title, hint.Year))
	}
	var stats []string
	if len(works) == 0 && !r.Partial {
		stats = append(stats, "本次未新增视频")
	}
	if episodes > 0 {
		stats = append(stats, fmt.Sprintf("新增 %d 集", episodes))
	}
	if unknown > 0 {
		stats = append(stats, fmt.Sprintf("新增 %d 个视频", unknown))
	}
	if len(works) == 1 && len(issues) == 0 && !r.ScanFailed && !r.Update && works[order[0]].fullSeason() {
		stats = append(stats, "全季齐全")
	}
	if size >= 1<<30 {
		stats = append(stats, fmt.Sprintf("%.2f GiB", float64(size)/(1<<30)))
	} else if size >= 1<<20 {
		stats = append(stats, fmt.Sprintf("%.1f MiB", float64(size)/(1<<20)))
	}
	if elapsed := r.LastProgress.Sub(r.StartedAt); !r.StartedAt.IsZero() && elapsed >= time.Second && !r.Update && !r.Partial {
		stats = append(stats, "耗时 "+elapsed.Round(time.Second).String())
	}
	lines = append(lines, strings.Join(append(stats, "来源 qB"), " · "))
	for _, v := range []struct{ status, label string }{
		{"failed", "整理失败"}, {"upload_failed", "上传失败"}, {"waiting_match", "待匹配"},
		{"skipped", "已跳过"}, {"pending", "仍在处理"},
	} {
		if g := issues[v.status]; g != nil {
			lines = append(lines, v.label+"："+g.description())
		}
	}
	if issues["failed"] != nil || issues["waiting_match"] != nil {
		category = "organize_fail"
		lines = append(lines, "请在「入库与追更 → 分享转存」手动匹配或重试整理。")
	}
	if r.ScanFailed {
		lines = append(lines, "部分视频未能加入队列，请在「qB 下载」重试上传。")
	} else if issues["upload_failed"] != nil {
		lines = append(lines, "请在「qB 下载」重试上传。")
	}
	switch {
	case r.Partial:
		title = "qB 入库进度"
		lines = append(lines, "已有 15 分钟无新进展，后续仅推送变化。")
	case r.Update && len(issues) == 0 && !r.ScanFailed:
		title = "qB 补充入库"
	case len(issues) != 0 || r.ScanFailed:
		title = "qB 入库汇总"
	}
	msg := notice.Message{Title: title, Body: strings.Join(lines, "\n")}
	// A mixed batch has no representative poster. Keep progress and
	// problem reports as text so their instructions stay visible.
	if len(works) == 1 && len(issues) == 0 && !r.ScanFailed && !r.Partial {
		msg.Artwork = works[order[0]].artwork
	}
	return category, msg
}
