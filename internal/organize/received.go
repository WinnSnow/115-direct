package organize

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

type ReceivedOrganizeResult struct {
	Mode              string `json:"mode"`
	Queued            int    `json:"queued"`
	Requeued          int    `json:"requeued"`
	Skipped           int    `json:"skipped"`
	NeedsConfirmation int    `json:"needs_confirmation"`
}

type ReceivedCleanupResult struct {
	Enabled bool `json:"enabled"`
	Days    int  `json:"days"`
	Removed int  `json:"removed"`
	Skipped int  `json:"skipped"`
}

// QueueReceived puts unclassified receive folders through the durable organizer.
func (s *Service) QueueReceived(ctx context.Context) (*ReceivedOrganizeResult, error) {
	return s.QueueReceivedMode(ctx, false)
}

// QueueReceivedFull performs a complete receive-directory pass. Completed
// cloud jobs are re-queued for reconciliation; the worker's durable-link check
// prevents a second receive/copy when the existing organization is intact.
func (s *Service) QueueReceivedFull(ctx context.Context) (*ReceivedOrganizeResult, error) {
	return s.QueueReceivedMode(ctx, true)
}

func (s *Service) QueueReceivedMode(ctx context.Context, full bool) (*ReceivedOrganizeResult, error) {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	cfg := s.Directories(ctx)
	if cfg.InboxCID == "" || cfg.LibraryCID == "" {
		return nil, fmt.Errorf("接收目录和整理目录尚未配置")
	}
	entries, err := s.Pan.List(ctx, cfg.InboxCID)
	if err != nil {
		return nil, err
	}
	jobs, err := s.Store.StageJobs(ctx)
	if err != nil {
		return nil, err
	}
	active := map[string]bool{}
	completed := map[string]store.TransferJob{}
	for _, job := range jobs {
		if job.Status == "completed" && job.StageCID != "" {
			completed[job.StageCID] = job
		}
		if job.StageCID != "" && job.Status != "completed" && job.Status != "failed" && job.Status != "waiting_match" {
			active[job.StageCID] = true
		}
	}
	links, err := s.Store.ListLinks(ctx)
	if err != nil {
		return nil, err
	}
	linked := map[string]bool{}
	for _, link := range links {
		linked[link.RemoteID] = true
	}
	result := &ReceivedOrganizeResult{Mode: "incremental"}
	if full {
		result.Mode = "full"
	}
	for _, entry := range entries {
		if !entry.Directory {
			continue
		}
		if active[entry.ID] || strings.Contains(entry.Name, "[接收中-") {
			result.Skipped++
			continue
		}
		if completedJob, ok := completed[entry.ID]; ok {
			if full && completedJob.Source != "local" && completedJob.Source != "manual" && completedJob.Source != "scrape" {
				completedJob.Status = "retry"
				completedJob.Error = ""
				if err := s.Store.UpdateJob(ctx, &completedJob); err != nil {
					return nil, err
				}
				s.Enqueue(completedJob.ID)
				result.Requeued++
			} else {
				result.Skipped++
			}
			continue
		}
		files, err := s.walk(ctx, entry.ID, "")
		if err != nil {
			return nil, err
		}
		hint := recognitionHint(entry.Name, files)
		if hint.TMDBID == 0 && hint.Title == "" {
			result.Skipped++
			continue
		}
		videoCount, mappedCount := 0, 0
		for _, file := range files {
			if classify(file.Entry.Name) != Video {
				continue
			}
			videoCount++
			if linked[file.Entry.ID] {
				mappedCount++
			}
		}
		if videoCount == 0 || mappedCount == videoCount {
			result.Skipped++
			continue
		}
		if mappedCount > 0 {
			result.NeedsConfirmation++
			continue
		}
		id, err := randomID(12)
		if err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(files)
		job := &store.TransferJob{ID: id, Source: "inbox", Sender: "", Status: "queued", StageCID: entry.ID, Title: entry.Name, Expected: raw, Actual: raw}
		if err := s.Store.CreateJob(ctx, job); err != nil {
			return nil, err
		}
		if err := s.Store.UpdateJob(ctx, job); err != nil {
			return nil, err
		}
		s.Store.Audit(ctx, "receive", "手动整理接收目录："+entry.Name)
		s.Enqueue(id)
		result.Queued++
	}
	return result, nil
}

// CleanupReceived removes only completed, mapped folders still directly under inbox.
func (s *Service) CleanupReceived(ctx context.Context) (*ReceivedCleanupResult, error) {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	return s.cleanupReceivedLocked(ctx)
}

func matchesJobStageName(entryName string, job store.TransferJob) bool {
	if !strings.Contains(entryName, "[接收中-") {
		return true
	}
	if strings.HasSuffix(entryName, " [接收中-"+shortJobID(job.ID)+"]") {
		return true
	}
	// RSS offline jobs create staging folders using prefix "[接收中-rss-<itemID>] <title>".
	if job.Source == "rss" && strings.HasPrefix(entryName, "[接收中-rss-") {
		return true
	}
	return false
}

func (s *Service) cleanupReceivedLocked(ctx context.Context) (*ReceivedCleanupResult, error) {
	o := s.Options(ctx)
	immediate := o.ReceiveCleanupMode == "immediate"
	result := &ReceivedCleanupResult{Enabled: o.ReceiveCleanupMode == "after_days" || immediate, Days: o.ReceiveCleanupDays}
	if immediate {
		result.Days = 0
	}
	if !result.Enabled {
		return result, nil
	}
	cfg := s.Directories(ctx)
	if cfg.InboxCID == "" {
		return nil, fmt.Errorf("接收目录尚未配置")
	}
	children, err := s.Pan.List(ctx, cfg.InboxCID)
	if err != nil {
		return nil, err
	}
	childByID := map[string]pan115.Entry{}
	for _, child := range children {
		childByID[child.ID] = child
	}
	jobs, err := s.Store.StageJobs(ctx)
	if err != nil {
		return nil, err
	}
	activeStages := map[string]bool{}
	collections := map[string][]store.TransferJob{}
	collectionStages := map[string]bool{}
	allJobStages := map[string]bool{}
	for _, job := range jobs {
		if job.StageCID == "" {
			continue
		}
		allJobStages[job.StageCID] = true
		if job.CollectionID != "" {
			collections[job.CollectionID] = append(collections[job.CollectionID], job)
		}
		if job.Status == "split" {
			collectionStages[job.StageCID] = true
			continue
		}
		if job.Status != "completed" && job.Status != "cleaned" && job.Status != "failed" && job.Status != "dismissed" {
			activeStages[job.StageCID] = true
		}
	}
	links, linksErr := s.Store.ListLinks(ctx)
	liveInboxLinks := map[string]bool{}
	if linksErr == nil {
		for _, link := range links {
			if link.Deleted == "" && link.OutputPath != "" && link.InboxID != "" {
				liveInboxLinks[link.InboxID] = true
			}
		}
	}
	deletedIDs := map[string]bool{}
	now := time.Now()
	cutoff := now.Add(-time.Duration(o.ReceiveCleanupDays) * 24 * time.Hour)
	if immediate {
		cutoff = now
	}
	failedNonEmptyCutoff := now.Add(-24 * time.Hour)
	for _, job := range jobs {
		if job.StageCID == "" || job.Source == "collection" || deletedIDs[job.StageCID] || job.Source == "local" || job.Source == "scrape" {
			continue
		}
		if collectionStages[job.StageCID] && job.Status != "split" {
			continue
		}
		switch job.Status {
		case "dismissed":
			entry, ok := childByID[job.StageCID]
			if !ok || !entry.Directory || activeStages[entry.ID] || liveInboxLinks[entry.ID] {
				continue
			}
			if !matchesJobStageName(entry.Name, job) {
				result.Skipped++
				continue
			}
			if err := s.Pan.Delete(ctx, entry.ID); err != nil {
				return nil, err
			}
			deletedIDs[entry.ID] = true
			result.Removed++
			s.Store.Audit(ctx, "receive", fmt.Sprintf("自动清理已废弃/错链接收目录：%s", entry.Name))
			continue

		case "failed":
			entry, ok := childByID[job.StageCID]
			if !ok || !entry.Directory || activeStages[entry.ID] || liveInboxLinks[entry.ID] {
				continue
			}
			if !matchesJobStageName(entry.Name, job) {
				result.Skipped++
				continue
			}
			stageFiles, listErr := s.Pan.List(ctx, entry.ID)
			if listErr != nil {
				result.Skipped++
				continue
			}
			// Empty failed staging dirs (e.g. expired share links) have nothing to retry;
			// non-empty failed dirs keep a 24h grace window for manual inspection/retry.
			if len(stageFiles) > 0 && job.CreatedAt.After(failedNonEmptyCutoff) {
				continue
			}
			if err := s.Pan.Delete(ctx, entry.ID); err != nil {
				return nil, err
			}
			deletedIDs[entry.ID] = true
			result.Removed++
			if len(stageFiles) == 0 {
				s.Store.Audit(ctx, "receive", fmt.Sprintf("自动清理空失败接收目录：%s", entry.Name))
			} else {
				s.Store.Audit(ctx, "receive", fmt.Sprintf("自动清理超期失败接收目录：%s", entry.Name))
			}
			continue

		case "completed", "split":
			if !immediate && job.CreatedAt.After(cutoff) {
				continue
			}
		default:
			continue
		}

		entry, ok := childByID[job.StageCID]
		if !ok || !entry.Directory || activeStages[entry.ID] {
			result.Skipped++
			continue
		}
		if !matchesJobStageName(entry.Name, job) {
			result.Skipped++
			continue
		}
		if !s.receivedCopiesReady(ctx, job, collections[job.ID]) {
			result.Skipped++
			continue
		}
		if err := s.Pan.Delete(ctx, entry.ID); err != nil {
			return nil, err
		}
		deletedIDs[entry.ID] = true
		result.Removed++
		s.Store.Audit(ctx, "receive", fmt.Sprintf("自动清理接收目录：%s；保留分类副本和本地关联", entry.Name))
	}
	// Clean orphaned empty RSS offline staging directories left behind after removing tasks.
	activeRSSStages := map[string]bool{}
	if pendingRSS, err := s.Store.ListRSSItemsByStatus(ctx, []string{"queued", "downloading"}, 500); err == nil {
		for _, item := range pendingRSS {
			if item.StageCID != "" {
				activeRSSStages[item.StageCID] = true
			}
		}
	}
	for _, entry := range children {
		if !entry.Directory || deletedIDs[entry.ID] || !strings.HasPrefix(entry.Name, "[接收中-rss-") {
			continue
		}
		if allJobStages[entry.ID] || activeRSSStages[entry.ID] || liveInboxLinks[entry.ID] {
			continue
		}
		if !entry.CreatedAt.IsZero() && now.Sub(entry.CreatedAt) < 10*time.Minute {
			continue
		}
		sub, listErr := s.Pan.List(ctx, entry.ID)
		if listErr != nil || len(sub) > 0 {
			continue
		}
		if err := s.Pan.Delete(ctx, entry.ID); err != nil {
			return nil, err
		}
		deletedIDs[entry.ID] = true
		result.Removed++
		s.Store.Audit(ctx, "receive", fmt.Sprintf("自动清理空离线临时目录：%s", entry.Name))
	}
	// Also clean expired loose uploaded originals in InboxCID whose archived library copy is verified.
	if linksErr == nil {
		cleanedInbox := map[string]bool{}
		for _, link := range links {
			if link.InboxID == "" || link.Deleted != "" || link.OutputPath == "" || link.RemoteID == "" || link.RemoteID == link.InboxID {
				continue
			}
			if cleanedInbox[link.InboxID] || deletedIDs[link.InboxID] {
				continue
			}
			if !immediate && !link.IngestedAt.IsZero() && link.IngestedAt.After(cutoff) {
				continue
			}
			entry, ok := childByID[link.InboxID]
			if !ok || entry.Directory {
				continue
			}
			if _, statErr := os.Stat(link.OutputPath); statErr != nil {
				result.Skipped++
				continue
			}
			if _, mErr := s.Store.GetMediaByRemoteID(ctx, link.RemoteID); mErr != nil {
				result.Skipped++
				continue
			}
			if err := s.Pan.Delete(ctx, entry.ID); err != nil {
				return nil, err
			}
			cleanedInbox[entry.ID] = true
			deletedIDs[entry.ID] = true
			result.Removed++
			s.Store.Audit(ctx, "receive", fmt.Sprintf("自动清理接收目录上传原件：%s；已保留整理目录成品副本", entry.Name))
		}
	}
	return result, nil
}

// A collection has no placement of its own. Never remove its shared
// staging tree while any movie is pending or an original has changed.
func (s *Service) receivedCopiesReady(ctx context.Context, job store.TransferJob, children []store.TransferJob) bool {
	if job.Status == "split" {
		if len(children) == 0 {
			return false
		}
		var originals []pan115.Entry
		for _, child := range children {
			var files []pan115.Entry
			if child.Status != "completed" || json.Unmarshal(child.Actual, &files) != nil || len(files) == 0 {
				return false
			}
			originals = append(originals, files...)
		}
		files, err := s.walk(ctx, job.StageCID, "")
		if err != nil || verifyMovieFiles(originals, files) != nil {
			return false
		}
	} else {
		children = []store.TransferJob{job}
	}
	for _, child := range children {
		var saved placement
		if err := s.Store.GetSetting(ctx, "placement:"+child.ID, &saved); err != nil || saved.Pending || (saved.CID == "" && !saved.AlreadyInLibrary) {
			return false
		}
		if saved.CID != "" {
			copied, err := s.walk(ctx, saved.CID, "")
			if err != nil || len(placementInventory(copied)) == 0 {
				return false
			}
		}
	}
	return true
}

func (s *Service) receivedCleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.CleanupReceived(ctx); err != nil {
				slog.Warn("received directory cleanup failed", "error", err)
			}
		}
	}
}
