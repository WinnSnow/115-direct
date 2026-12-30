package organize

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type JobContextStageItem struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Directory bool   `json:"directory"`
	Size      int64  `json:"size,omitempty"`
}

type JobContextFile struct {
	RemoteID   string `json:"remote_id,omitempty"`
	Name       string `json:"name"`
	Size       int64  `json:"size,omitempty"`
	RemotePath string `json:"remote_path,omitempty"`
	SourcePath string `json:"source_path,omitempty"`
	OutputPath string `json:"output_path,omitempty"`
	Season     int    `json:"season,omitempty"`
	Episode    int    `json:"episode,omitempty"`
	Published  bool   `json:"published"`
}

type JobContextRSS struct {
	SubscriptionID   string `json:"subscription_id,omitempty"`
	SubscriptionName string `json:"subscription_name,omitempty"`
	ItemID           string `json:"item_id,omitempty"`
	ItemTitle        string `json:"item_title,omitempty"`
	Season           int    `json:"season,omitempty"`
	Episode          int    `json:"episode,omitempty"`
}

type JobContextDiagnosis struct {
	Category              string `json:"category"` // possible_mismatch | missing_episode | pending_conflict | match_ambiguous | error
	Summary               string `json:"summary"`
	SuggestedQuery        string `json:"suggested_query,omitempty"`
	SuggestedKind         string `json:"suggested_kind,omitempty"`
	CanDeleteLibraryFiles bool   `json:"can_delete_library_files"`
	UnorganizedFileCount  int    `json:"unorganized_file_count"`
}

type JobContext struct {
	Job           store.TransferJob     `json:"job"`
	StageItems    []JobContextStageItem `json:"stage_items"`
	Files         []JobContextFile      `json:"files"`
	PlacementPath string                `json:"placement_path,omitempty"`
	RSS           *JobContextRSS        `json:"rss,omitempty"`
	Diagnosis     JobContextDiagnosis   `json:"diagnosis"`
}

type DismissJobOptions struct {
	DeleteLibraryFiles bool   `json:"delete_library_files"`
	DeleteInbox        bool   `json:"delete_inbox"`
	Reason             string `json:"reason,omitempty"`
}

type DismissJobResult struct {
	Job                *store.TransferJob `json:"job"`
	DeletedCloudFiles  int                `json:"deleted_cloud_files"`
	DeletedLocalSTRMs  int                `json:"deleted_local_strms"`
	DeletedEmptyDirs   int                `json:"deleted_empty_dirs"`
	DeletedInboxFolder bool               `json:"deleted_inbox_folder"`
	UpdatedRSSItem     bool               `json:"updated_rss_item"`
}

var (
	jobDiagMovieYearRE   = regexp.MustCompile(`(?:^|[\s.(\[【（_-])((?:19|20)\d{2})(?:$|[\s.)\]】）_-])`)
	jobDiagMovieSignalRE = regexp.MustCompile(`(?i)\b(?:REMUX|BluRay|Blu-?Ray|BDRip|UHD)\b|原盘`)
	jobDiagTVMarkerRE    = regexp.MustCompile(`(?i)\bS\d{1,2}(?:E\d{1,3})?\b|\bEP?\d{1,3}\b|第\s*\d{1,3}\s*[季集话話]|Season\s*\d{1,2}`)
)

func hasBasicTitleOverlap(actual, expected string) bool {
	a := strings.ToLower(strings.TrimSpace(actual))
	e := strings.ToLower(strings.TrimSpace(expected))
	if a == "" || e == "" {
		return false
	}
	var cjk []rune
	for _, r := range e {
		if unicode.Is(unicode.Han, r) {
			cjk = append(cjk, r)
		}
	}
	if len(cjk) >= 2 {
		if strings.Contains(a, string(cjk)) {
			return true
		}
		for i := 0; i+1 < len(cjk); i++ {
			if strings.Contains(a, string(cjk[i:i+2])) {
				return true
			}
		}
	}
	var tok strings.Builder
	for _, r := range e {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			tok.WriteRune(r)
		} else if tok.Len() >= 3 {
			if strings.Contains(a, tok.String()) {
				return true
			}
			tok.Reset()
		} else {
			tok.Reset()
		}
	}
	if tok.Len() >= 3 && strings.Contains(a, tok.String()) {
		return true
	}
	return false
}

func (s *Service) GetJobContext(ctx context.Context, id string) (*JobContext, error) {
	job, err := s.Store.GetJob(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &JobContext{
		Job:        *job,
		StageItems: []JobContextStageItem{},
		Files:      []JobContextFile{},
	}

	// Extract actual received items (fallback to expected) for immediate human clarity
	var rawEntries []pan115.Entry
	if len(job.Actual) > 0 {
		_ = json.Unmarshal(job.Actual, &rawEntries)
	}
	var expEntries []pan115.Entry
	localIDs := map[string]bool{}
	if job.Source == "local" || job.Source == "manual" {
		// These jobs store selected remote IDs, not 115 directory entries.
		var ids []string
		if json.Unmarshal(job.Expected, &ids) == nil {
			for _, id := range ids {
				localIDs[id] = true
			}
		}
	} else if len(job.Expected) > 0 {
		_ = json.Unmarshal(job.Expected, &expEntries)
	}
	expSizeByName := map[string]int64{}
	for _, e := range expEntries {
		if e.Size > 0 {
			expSizeByName[e.Name] = e.Size
		}
	}
	sourceEntries := rawEntries
	if len(sourceEntries) == 0 {
		sourceEntries = expEntries
	}
	for _, e := range sourceEntries {
		sz := e.Size
		if sz == 0 {
			sz = expSizeByName[e.Name]
		}
		out.StageItems = append(out.StageItems, JobContextStageItem{
			ID:        e.ID,
			Name:      e.Name,
			Directory: e.Directory,
			Size:      sz,
		})
	}

	// Read placement metadata (tracks size + cloud target path even before media_entries is registered)
	var pl placement
	hasPlacement := s.Store.GetSetting(ctx, "placement:"+job.ID, &pl) == nil
	if hasPlacement {
		out.PlacementPath = pl.Path
	}
	sizeByName := map[string]int64{}
	if hasPlacement {
		for _, fc := range pl.FileCopies {
			for _, f := range fc.Files {
				if f.Size > 0 {
					sizeByName[filepath.Base(f.Relative)] = f.Size
				}
			}
		}
		for _, f := range pl.Inventory {
			if f.Size > 0 {
				sizeByName[filepath.Base(f.Relative)] = f.Size
			}
		}
	}

	// Collect all media_entries linked to this job via StageCID / organize_plan
	if job.StageCID != "" || len(localIDs) > 0 {
		if links, lErr := s.Store.ListLinks(ctx); lErr == nil {
			for _, l := range links {
				selected := job.StageCID != "" && l.InboxID == job.StageCID
				if job.Source == "local" || job.Source == "manual" {
					selected = localIDs[l.RemoteID]
				}
				if !selected || l.Deleted != "" {
					continue
				}
				f := JobContextFile{
					RemoteID:   l.RemoteID,
					SourcePath: l.SourcePath,
					OutputPath: l.OutputPath,
					Season:     l.Season,
					Episode:    l.Episode,
					Published:  l.OutputPath != "",
				}
				if m, mErr := s.Store.GetMediaByRemoteID(ctx, l.RemoteID); mErr == nil && m != nil {
					f.Name = m.Name
					f.RemotePath = m.RemotePath
					f.Size = sizeByName[m.Name]
				}
				out.Files = append(out.Files, f)
			}
		}
	}
	// If placement recorded files that failed before registerSources (e.g. pending STRM conflict),
	// still surface them so the user sees the exact filename & size!
	if hasPlacement && len(out.Files) == 0 {
		for _, fc := range pl.FileCopies {
			for _, pf := range fc.Files {
				name := filepath.Base(pf.Relative)
				out.Files = append(out.Files, JobContextFile{
					Name:       name,
					Size:       pf.Size,
					RemotePath: filepath.ToSlash(filepath.Join(fc.RelativePath, name)),
					Published:  false,
				})
			}
		}
	}
	sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].Name < out.Files[j].Name })

	// Attach linked RSS subscription/item context if this job came from a subscription
	if item, err := s.Store.GetRSSItemByJobID(ctx, job.ID); err == nil && item != nil {
		rssCtx := &JobContextRSS{
			SubscriptionID: item.SubscriptionID,
			ItemID:         item.ID,
			ItemTitle:      item.Title,
			Season:         item.Season,
			Episode:        item.Episode,
		}
		if sub, sErr := s.Store.GetRSSSubscription(ctx, item.SubscriptionID); sErr == nil && sub != nil {
			rssCtx.SubscriptionName = sub.Name
		}
		out.RSS = rssCtx
	}

	// Build actionable diagnosis
	unorgCount := 0
	for _, f := range out.Files {
		if !f.Published {
			unorgCount++
		}
	}
	diag := JobContextDiagnosis{
		Category:              "match_ambiguous",
		CanDeleteLibraryFiles: job.Source != "local" && job.Source != "manual" && (unorgCount > 0 || (hasPlacement && len(pl.FileCopies) > 0)),
		UnorganizedFileCount:  unorgCount,
	}

	// Pick the best real-world sample name for TMDB re-search suggestion
	sampleName := ""
	if len(out.StageItems) > 0 && strings.TrimSpace(out.StageItems[0].Name) != "" {
		sampleName = out.StageItems[0].Name
	} else if len(out.Files) > 0 {
		sampleName = out.Files[0].Name
	}
	if sampleName == "" {
		sampleName = job.Title
	}
	hint := tmdb.ExtractHint(sampleName)
	if sampleName != "" {
		if strings.TrimSpace(hint.Title) != "" {
			diag.SuggestedQuery = strings.TrimSpace(hint.Title)
		} else {
			diag.SuggestedQuery = strings.TrimSuffix(sampleName, filepath.Ext(sampleName))
		}
	}

	errText := strings.TrimSpace(job.Error)
	combinedNames := sampleName
	for _, f := range out.Files {
		combinedNames += " " + f.Name
	}
	switch {
	case strings.Contains(errText, "待整理文件冲突"):
		diag.Category = "pending_conflict"
		diag.Summary = "多个文件使用了相同的通用原名，导致本地待整理 .strm 路径重名；点击「重试」即可自动加后缀避让并完成入库。"
		diag.SuggestedKind = job.TMDBKind
	case strings.Contains(errText, "季集不明确"):
		// Distinguish "unrelated movie mislabeled as TV share" vs "real TV episode missing SxxExx"
		noTVMarker := !jobDiagTVMarkerRE.MatchString(combinedNames)
		noOverlap := job.Title != "" && !hasBasicTitleOverlap(combinedNames, job.Title)
		looksLikeMovie := jobDiagMovieSignalRE.MatchString(combinedNames) || (jobDiagMovieYearRE.MatchString(combinedNames) && len(out.Files) <= 1)
		if job.TMDBKind == "tv" && noTVMarker && noOverlap && looksLikeMovie {
			diag.Category = "possible_mismatch"
			diag.SuggestedKind = "movie"
			diag.Summary = fmt.Sprintf("疑似错链资源：实际接收到的文件为「%s」，既无剧集季/集编号，也与当前绑定的剧集「%s」不符。建议直接「废弃并清理」；若确实需要这部电影，可切换为「电影」并用实际文件名重新搜索入库。", sampleName, job.Title)
		} else {
			diag.Category = "missing_episode"
			diag.SuggestedKind = "tv"
			diag.Summary = "视频文件名中缺少标准 SxxExx 季集标记；请核对上方实际文件名后，在下方直接指定对应的「季号」和「集号」即可入库。"
		}
	case errText != "":
		diag.Category = "error"
		diag.Summary = errText
		diag.SuggestedKind = job.TMDBKind
	default:
		diag.Category = "match_ambiguous"
		diag.Summary = "系统未能自动锁定唯一 TMDB 条目，请核对上方实际接收文件后选择正确的影视作品，或直接废弃此任务。"
		diag.SuggestedKind = job.TMDBKind
	}
	if diag.SuggestedKind == "" || diag.SuggestedKind == "unknown" {
		diag.SuggestedKind = hint.Kind
	}
	out.Diagnosis = diag
	return out, nil
}

func (s *Service) DismissJob(ctx context.Context, id string, opts DismissJobOptions) (*DismissJobResult, error) {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()

	job, err := s.Store.GetJob(ctx, id)
	if err != nil {
		return nil, err
	}
	if job.Status == "split" {
		return nil, fmt.Errorf("合集已拆分，请选择具体影片处理")
	}
	if job.Status == "organizing" || job.Status == "transferring" {
		return nil, fmt.Errorf("任务正在执行中，请稍候完成后再操作")
	}

	res := &DismissJobResult{}
	cfg := s.Directories(ctx)

	if opts.DeleteLibraryFiles {
		cloudIDs := []string{}
		seenCloud := map[string]bool{}
		touchedDirs := map[string]bool{}
		deleteLocalSTRMs := []string{}
		deleteMediaIDs := []string{}

		var pl placement
		hasPl := s.Store.GetSetting(ctx, "placement:"+job.ID, &pl) == nil
		if hasPl {
			for _, fc := range pl.FileCopies {
				if fc.TargetCID != "" {
					touchedDirs[fc.TargetCID] = true
				}
			}
		}

		// 1. Collect ONLY unorganized media entries belonging to this job's StageCID
		// (NEVER delete already-published OutputPath episodes!)
		if job.StageCID != "" {
			if links, lErr := s.Store.ListLinks(ctx); lErr == nil {
				for _, l := range links {
					if l.InboxID != job.StageCID || l.OutputPath != "" {
						continue
					}
					if l.RemoteID != "" && !seenCloud[l.RemoteID] {
						seenCloud[l.RemoteID] = true
						cloudIDs = append(cloudIDs, l.RemoteID)
					}
					if l.SourcePath != "" && cfg.PendingPath != "" && within(cfg.PendingPath, l.SourcePath) {
						deleteLocalSTRMs = append(deleteLocalSTRMs, l.SourcePath)
					}
					deleteMediaIDs = append(deleteMediaIDs, l.RemoteID)
				}
			}
		}

		// 2. Also check placement FileCopies for any newly copied files that failed before registerSources
		if hasPl && s.Pan != nil && len(pl.FileCopies) > 0 {
			for _, fc := range pl.FileCopies {
				if fc.TargetCID == "" || len(fc.Files) == 0 {
					continue
				}
				beforeSet := map[string]bool{}
				for _, bid := range fc.Before {
					beforeSet[bid] = true
				}
				entries, lErr := s.Pan.List(ctx, fc.TargetCID)
				if lErr != nil {
					continue
				}
				for _, want := range fc.Files {
					wantName := filepath.Base(want.Relative)
					for _, e := range entries {
						if e.Directory || beforeSet[e.ID] || seenCloud[e.ID] {
							continue
						}
						if e.Name == wantName && e.Size == want.Size {
							// Guard: make sure this cloud file is NOT published in media_links
							if l, err := s.Store.MediaLink(ctx, e.ID); err == nil && l != nil && l.OutputPath != "" {
								continue
							}
							seenCloud[e.ID] = true
							cloudIDs = append(cloudIDs, e.ID)
						}
					}
				}
			}
		}

		if len(cloudIDs) > 0 && s.Pan != nil {
			if err := s.Pan.Delete(ctx, cloudIDs...); err != nil {
				return nil, fmt.Errorf("删除 115 误归档文件失败: %w", err)
			}
			res.DeletedCloudFiles = len(cloudIDs)
		}

		// Clean up now-empty Season XX subfolder created solely for this bogus job
		if s.Pan != nil {
			for dirCID := range touchedDirs {
				if children, lErr := s.Pan.List(ctx, dirCID); lErr == nil && len(children) == 0 {
					if err := s.Pan.Delete(ctx, dirCID); err == nil {
						res.DeletedEmptyDirs++
					}
				}
			}
		}

		for _, sp := range deleteLocalSTRMs {
			if err := os.Remove(sp); err == nil {
				res.DeletedLocalSTRMs++
			}
		}
		for _, rid := range deleteMediaIDs {
			_ = s.Store.DeleteLink(ctx, rid)
			_ = s.Store.DeleteMedia(ctx, rid)
		}
		_ = s.Store.DeleteSetting(ctx, "placement:"+job.ID)
	}

	if opts.DeleteInbox && job.StageCID != "" && s.Pan != nil {
		if err := s.Pan.Delete(ctx, job.StageCID); err == nil {
			res.DeletedInboxFolder = true
		}
	}

	// Clean stale organize plan and any failed execution steps belonging to this job
	_ = s.Store.DeleteSetting(ctx, "organize_plan:"+job.ID)
	if steps, sErr := s.Store.Executions(ctx); sErr == nil {
		for _, st := range steps {
			if st.Status != "completed" && strings.Contains(st.ID, job.ID) {
				_ = s.Store.DeleteExecution(ctx, st.ID)
			}
		}
	}

	reason := strings.TrimSpace(opts.Reason)
	if reason == "" {
		reason = "已人工废弃"
	}
	job.Status = "dismissed"
	job.Error = reason
	if err := s.Store.UpdateJob(ctx, job); err != nil {
		return nil, err
	}
	res.Job = job

	// Update linked RSS item so subscription history & retry logic know this item was discarded
	if item, err := s.Store.GetRSSItemByJobID(ctx, job.ID); err == nil && item != nil {
		item.Status = "skipped"
		item.Error = reason
		if s.Store.PutRSSItem(ctx, item) == nil {
			res.UpdatedRSSItem = true
		}
	}

	s.Store.Audit(ctx, "transfer", fmt.Sprintf("已人工废弃任务 %s（%s）；清理云端误归档 %d 个文件、空目录 %d 个、待整理 STRM %d 个",
		job.ID, reason, res.DeletedCloudFiles, res.DeletedEmptyDirs, res.DeletedLocalSTRMs))
	return res, nil
}
