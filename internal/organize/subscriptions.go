package organize

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

type SubscriptionRunSummary struct {
	Checked int `json:"checked"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

func (s *Service) CreateSubscription(ctx context.Context, name, rawURL, code, kind string, tmdbID int64, intervalMinutes int, enabled bool) (*store.ShareSubscription, error) {
	text := strings.TrimSpace(rawURL)
	if text == "" {
		return nil, fmt.Errorf("请输入 115 分享链接")
	}
	parsed, err := pan115.ParseShareMessage(text)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(code) == "" {
		code = parsed.Code
	}
	if intervalMinutes < 15 {
		intervalMinutes = 60
	}
	if intervalMinutes > 10080 {
		intervalMinutes = 10080
	}
	if kind != "" && kind != "movie" && kind != "tv" {
		return nil, fmt.Errorf("媒体类型仅支持 movie 或 tv")
	}
	if tmdbID < 0 {
		tmdbID = 0
	}
	shareKey := store.ShareKey(parsed.URL)
	existing, err := s.Store.ListSubscriptions(ctx)
	if err == nil && shareKey != "" {
		for _, item := range existing {
			if store.ShareKey(item.ShareURL) == shareKey {
				return nil, fmt.Errorf("该 115 分享链接已在追更订阅列表中：%s", first(item.Name, item.ShareURL))
			}
		}
	}
	id, err := randomID(10)
	if err != nil {
		return nil, err
	}
	sub := &store.ShareSubscription{
		ID:              id,
		Name:            strings.TrimSpace(name),
		ShareURL:        parsed.URL,
		ShareCode:       strings.TrimSpace(code),
		TMDBKind:        kind,
		TMDBID:          tmdbID,
		IntervalMinutes: intervalMinutes,
		Enabled:         enabled,
		LastStatus:      "idle",
	}
	if err := s.Store.PutSubscription(ctx, sub); err != nil {
		return nil, err
	}
	s.Store.Audit(ctx, "subscription", fmt.Sprintf("新增 115 分享追更订阅：%s (%s)", first(sub.Name, sub.ShareURL), sub.ID))
	return sub, nil
}

func (s *Service) CheckSubscription(ctx context.Context, id string) (*store.ShareSubscription, *store.TransferJob, error) {
	sub, err := s.Store.GetSubscription(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	now := time.Now().UTC()
	sub.LastCheckedAt = &now
	job, err := s.SubmitShareMessage(ctx, "", sub.ShareURL, sub.ShareCode, sub.TMDBKind, sub.TMDBID, ShareSubmissionOptions{
		CheckUpdates:  true,
		CheckInterval: 0,
		Force:         true,
	})
	if err != nil {
		sub.LastStatus = "error"
		sub.LastMessage = err.Error()
		sub.LastNewCount = 0
		_ = s.Store.PutSubscription(ctx, sub)
		s.Store.Log(ctx, "subscription", "warning", fmt.Sprintf("分享追更巡检失败：%s · %s", first(sub.Name, sub.ShareURL), err.Error()))
		return sub, nil, err
	}
	sub.LastJobID = job.ID
	if sub.Name == "" && job.Title != "" {
		sub.Name = job.Title
	}
	if sub.TMDBKind == "" && job.TMDBKind != "" {
		sub.TMDBKind = job.TMDBKind
		sub.TMDBID = job.TMDBID
	}
	if job.Duplicate {
		sub.LastStatus = "up_to_date"
		sub.LastNewCount = 0
		sub.LastMessage = first(job.SubmissionMessage, "暂无新增视频")
	} else {
		count := 1
		var sel shareSelection
		if s.Store.GetSetting(ctx, "share_selection:"+job.ID, &sel) == nil {
			videos := 0
			files := sel.Selected
			if len(files) == 0 {
				files = sel.Snapshot.Files
			}
			for _, f := range files {
				if classify(f.Entry.Name) == Video {
					videos++
				}
			}
			if videos > 0 {
				count = videos
			}
		}
		sub.LastStatus = "updated"
		sub.LastNewCount = count
		sub.LastMessage = fmt.Sprintf("发现 %d 个新视频，已自动加入转存整理队列", count)
		s.Store.Audit(ctx, "subscription", fmt.Sprintf("分享追更发现更新：%s · 新增 %d 个视频 · 任务 %s", first(sub.Name, sub.ShareURL), count, job.ID))
		if s.Alert != nil {
			s.Alert(ctx, "ingest_done", "sub:"+sub.ID+":"+job.ID, notice.Message{
				Title: "追更已提交 115 分享转存", Body: s.shareSummary(ctx, job, sub.Name, sel),
				Artwork: notice.Artwork{Kind: sub.TMDBKind, TMDBID: sub.TMDBID},
			})
		}
	}
	if err := s.Store.PutSubscription(ctx, sub); err != nil {
		return sub, job, err
	}
	return sub, job, nil
}

func (s *Service) CheckDueSubscriptions(ctx context.Context, forceAll bool) (SubscriptionRunSummary, error) {
	subs, err := s.Store.ListSubscriptions(ctx)
	if err != nil {
		return SubscriptionRunSummary{}, err
	}
	var summary SubscriptionRunSummary
	now := time.Now()
	for _, sub := range subs {
		if ctx.Err() != nil {
			return summary, ctx.Err()
		}
		if !sub.Enabled {
			summary.Skipped++
			continue
		}
		if !forceAll && sub.LastCheckedAt != nil {
			interval := time.Duration(sub.IntervalMinutes) * time.Minute
			if interval < 15*time.Minute {
				interval = 15 * time.Minute
			}
			if now.Sub(*sub.LastCheckedAt) < interval {
				summary.Skipped++
				continue
			}
		}
		if summary.Checked > 0 {
			select {
			case <-ctx.Done():
				return summary, ctx.Err()
			case <-time.After(1500 * time.Millisecond):
			}
		}
		summary.Checked++
		updated, job, checkErr := s.CheckSubscription(ctx, sub.ID)
		if checkErr != nil {
			summary.Failed++
			continue
		}
		if updated != nil && job != nil && !job.Duplicate {
			summary.Updated++
		}
	}
	return summary, nil
}
