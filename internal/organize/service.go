package organize

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type DirectoryConfig struct {
	InboxCID    string `json:"inbox_cid"`
	LibraryCID  string `json:"library_cid"`
	STRMPath    string `json:"strm_path"`
	PendingPath string `json:"pending_path"`
	GatewayURL  string `json:"gateway_url"`
}

type LibraryReconcileResult struct {
	Created int `json:"created"`
	Moved   int `json:"moved"`
	Skipped int `json:"skipped"`
}

type Service struct {
	Store            *store.Store
	Pan              pan115.Provider
	TMDB             *tmdb.Client
	Secret           []byte
	Defaults         DirectoryConfig
	Refresh          func(context.Context) error
	RefreshRescraped func(context.Context, []string) (int, error)
	OnPublished      func(...string)
	OnOrganized      func(ctx context.Context, job *store.TransferJob, details *tmdb.Details, media []store.MediaEntry)
	Watched          func(ctx context.Context, kind string, tmdbID int64) store.WatchedState
	Notify           func(context.Context, string, string)
	Alert            func(ctx context.Context, category, dedupKey, title, body string)
	queue            chan string
	qbNoticeWake     chan struct{}
	queueOverflow    atomic.Bool
	activeScrape     atomic.Pointer[ScrapeProgress]
	once             sync.Once
	operationMu      sync.Mutex
	shareMu          sync.Mutex
	uploadQueueMu    sync.Mutex
}

func NewService(st *store.Store, pan pan115.Provider, tmdbClient *tmdb.Client, secret []byte, defaults DirectoryConfig) *Service {
	return &Service{
		Store: st, Pan: pan, TMDB: tmdbClient, Secret: secret, Defaults: defaults,
		queue: make(chan string, 128), qbNoticeWake: make(chan struct{}, 1),
	}
}

func (s *Service) LibraryMutex() *sync.Mutex { return &s.operationMu }

func (s *Service) Start(ctx context.Context) {
	s.once.Do(func() {
		if err := s.migrateClassification(ctx); err != nil {
			slog.Error("classification migration", "error", err)
		}
		if err := s.MigrateLinks(ctx); err != nil {
			slog.Error("association migration", "error", err)
		}
		if err := s.Recover(ctx); err != nil {
			slog.Error("execution recovery", "error", err)
		}
		go s.worker(ctx)
		go s.receivedCleanupLoop(ctx)
		if s.Alert != nil {
			go s.qbIngestNoticeLoop(ctx)
		}
		if jobs, err := s.Store.QueuedJobs(ctx); err == nil {
			for _, job := range jobs {
				s.Enqueue(job.ID)
			}
		}
	})
}

func (s *Service) Enqueue(id string) {
	select {
	case s.queue <- id:
	default:
		s.queueOverflow.Store(true)
		slog.Warn("organize queue is full; will refill from database", "job", id)
	}
}

func (s *Service) Submit(ctx context.Context, source, sender, shareURL, shareCode, kind string, tmdbID int64) (*store.TransferJob, error) {
	id, err := randomID(12)
	if err != nil {
		return nil, err
	}
	job := &store.TransferJob{ID: id, Source: source, Sender: sender, ShareURL: shareURL, ShareCode: shareCode,
		Status: "queued", TMDBKind: kind, TMDBID: tmdbID}
	job, err = s.Store.CreateShareJob(ctx, job)
	if err != nil {
		return nil, err
	}
	if job.Duplicate {
		s.Store.Audit(ctx, "transfer", "分享已保存，复用任务 "+job.ID)
		return job, nil
	}
	s.Store.Audit(ctx, "transfer", "created job "+id)
	s.Enqueue(id)
	return job, nil
}

type ConfirmMatchOptions struct {
	Kind         string `json:"kind"`
	ID           int64  `json:"id"`
	Season       *int   `json:"season,omitempty"`
	Episode      *int   `json:"episode,omitempty"`
	EpisodeEnd   *int   `json:"episode_end,omitempty"`
	AllowSpecial bool   `json:"allow_special,omitempty"`
	AllowMulti   bool   `json:"allow_multi,omitempty"`
}

func (s *Service) Confirm(ctx context.Context, id, kind string, tmdbID int64) error {
	_, err := s.ConfirmMatch(ctx, id, kind, tmdbID)
	return err
}

func (s *Service) ConfirmMatch(ctx context.Context, id, kind string, tmdbID int64) (*store.TransferJob, error) {
	return s.ConfirmMatchWithOptions(ctx, id, ConfirmMatchOptions{Kind: kind, ID: tmdbID})
}

func (s *Service) ConfirmMatchWithOptions(ctx context.Context, id string, opts ConfirmMatchOptions) (*store.TransferJob, error) {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	kind, tmdbID := opts.Kind, opts.ID
	if (kind != "movie" && kind != "tv") || tmdbID <= 0 {
		return nil, fmt.Errorf("请输入有效的媒体类型和 TMDB ID")
	}
	r := CorrectionRequest{
		JobID:          id,
		Kind:           kind,
		TMDBID:         tmdbID,
		Scope:          "work",
		OverrideSeason: opts.Season,
		Episode:        opts.Episode,
		EpisodeEnd:     opts.EpisodeEnd,
		AllowSpecial:   opts.AllowSpecial,
		AllowMulti:     opts.AllowMulti,
	}
	ids, job, _, err := s.correctionSelection(ctx, r)
	if err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		p, _, err := s.correctionPlan(ctx, r)
		if err != nil {
			return nil, err
		}
		return s.queueCorrection(ctx, p)
	}
	d, err := s.TMDB.Details(ctx, kind, tmdbID)
	if err != nil {
		return nil, err
	}
	hint := tmdb.ExtractHint(job.Title)
	_ = s.Store.GetSetting(ctx, "recognition-hint:"+job.ID, &hint)
	if kind == "tv" && (opts.Season != nil || opts.Episode != nil || opts.AllowMulti) {
		jobHint := struct {
			Season     int  `json:"season"`
			Episode    int  `json:"episode"`
			EpisodeEnd int  `json:"episode_end"`
			AllowMulti bool `json:"allow_multi"`
			Force      bool `json:"force"`
		}{AllowMulti: opts.AllowMulti, Force: true}
		if opts.Season != nil {
			jobHint.Season = *opts.Season
		}
		if opts.Episode != nil {
			jobHint.Episode = *opts.Episode
			jobHint.EpisodeEnd = *opts.Episode
		}
		if opts.EpisodeEnd != nil && *opts.EpisodeEnd >= jobHint.Episode {
			jobHint.EpisodeEnd = *opts.EpisodeEnd
		}
		_ = s.Store.PutSetting(ctx, "rss_job_hint:"+job.ID, jobHint)
	}
	job.TMDBKind, job.TMDBID, job.Status, job.Error = kind, tmdbID, "received", ""
	if err := s.Store.UpdateJob(ctx, job); err != nil {
		return nil, err
	}
	s.cacheConfirmedMatch(ctx, hint, d)
	s.Enqueue(id)
	return job, nil
}

func (s *Service) Retry(ctx context.Context, id string) error {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	return s.retryLocked(ctx, id)
}
func (s *Service) retryLocked(ctx context.Context, id string) error {
	var correctionID string
	if err := s.Store.GetSetting(ctx, "correction-job:"+id, &correctionID); err == nil && correctionID != "" {
		id = correctionID
	}
	job, err := s.Store.GetJob(ctx, id)
	if err != nil {
		return err
	}
	if job.Status == "split" {
		return fmt.Errorf("合集已拆分，请选择具体影片重试")
	}
	job.Status, job.Error = "retry", ""
	if err := s.Store.UpdateJob(ctx, job); err != nil {
		return err
	}
	s.Enqueue(id)
	return nil
}

func (s *Service) ReconcileLibrary(ctx context.Context) (*LibraryReconcileResult, error) {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	var cfg DirectoryConfig
	if err := s.Store.GetSetting(ctx, "directories", &cfg); err != nil {
		cfg = s.Defaults
	}
	if cfg.LibraryCID == "" {
		return nil, fmt.Errorf("整理目录尚未配置")
	}
	result := &LibraryReconcileResult{}
	taxonomy := s.taxonomy(ctx)
	categoryNames := make([]string, 0, len(taxonomy))
	for _, category := range taxonomy {
		categoryNames = append(categoryNames, category.Name)
	}
	categoryIDs, _, created, err := s.ensureNamedDirs(ctx, cfg.LibraryCID, categoryNames)
	if err != nil {
		return nil, err
	}
	result.Created += created
	type categoryState struct {
		name     string
		kind     string
		children []pan115.Entry
	}
	states := make([]categoryState, 0, len(taxonomy))
	subcategoryIDs := make(map[string]map[string]string, len(taxonomy))
	for index, category := range taxonomy {
		ids, children, count, err := s.ensureNamedDirs(ctx, categoryIDs[category.Name], category.Subcategories)
		if err != nil {
			return nil, err
		}
		result.Created += count
		subcategoryIDs[category.Name] = ids
		kind := "movie"
		if index == 1 {
			kind = "tv"
		}
		states = append(states, categoryState{name: category.Name, kind: kind, children: children})
	}

	for _, state := range states {
		known := subcategoryIDs[state.name]
		for _, entry := range state.children {
			if !entry.Directory {
				continue
			}
			if _, ok := known[entry.Name]; ok {
				continue
			}
			hint := tmdb.ExtractHint(entry.Name)
			if hint.TMDBID == 0 {
				result.Skipped++
				continue
			}
			details, err := s.TMDB.Details(ctx, state.kind, hint.TMDBID)
			if err != nil {
				result.Skipped++
				continue
			}
			category, subcategory := s.mediaDirectories(ctx, details)
			targetCID := subcategoryIDs[category][subcategory]
			if targetCID == "" {
				result.Skipped++
				continue
			}
			if err := s.Pan.Move(ctx, targetCID, entry.ID); err != nil {
				return nil, fmt.Errorf("移动 115 目录 %s: %w", entry.Name, err)
			}
			result.Moved++
		}
	}
	s.Store.Audit(ctx, "library", fmt.Sprintf("reconciled taxonomy: created=%d moved=%d skipped=%d", result.Created, result.Moved, result.Skipped))
	return result, nil
}

func (s *Service) ensureNamedDirs(ctx context.Context, parent string, names []string) (map[string]string, []pan115.Entry, int, error) {
	entries, err := s.Pan.List(ctx, parent)
	if err != nil {
		return nil, nil, 0, err
	}
	ids := make(map[string]string, len(names))
	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		wanted[name] = true
	}
	for _, entry := range entries {
		if entry.Directory && wanted[entry.Name] {
			ids[entry.Name] = entry.ID
		}
	}
	created := 0
	for _, name := range names {
		if ids[name] != "" {
			continue
		}
		id, err := s.Pan.Mkdir(ctx, parent, name)
		if err != nil {
			return nil, nil, created, fmt.Errorf("创建 115 目录 %s: %w", name, err)
		}
		ids[name] = id
		created++
	}
	return ids, entries, created, nil
}

func (s *Service) refillOverflowQueue(ctx context.Context) {
	if !s.queueOverflow.Swap(false) {
		return
	}
	jobs, err := s.Store.QueuedJobs(ctx)
	if err != nil {
		s.queueOverflow.Store(true)
		return
	}
	for _, job := range jobs {
		select {
		case s.queue <- job.ID:
		default:
			s.queueOverflow.Store(true)
			return
		}
	}
}

func (s *Service) worker(ctx context.Context) {
	refill := time.NewTicker(2 * time.Second)
	defer refill.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-s.queue:
			if err := s.process(ctx, id); err != nil {
				slog.Error("job failed", "job", id, "error", err)
			}
			if len(s.queue) == 0 && s.queueOverflow.Load() {
				s.refillOverflowQueue(ctx)
			}
		case <-refill.C:
			if s.queueOverflow.Load() {
				s.refillOverflowQueue(ctx)
			}
		}
	}
}

func (s *Service) process(ctx context.Context, id string) error {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	job, err := s.Store.GetJob(ctx, id)
	if err != nil {
		return err
	}
	if job.Status == "split" {
		return nil
	}
	if job.Source == "rescrape" {
		return s.processRescrape(ctx, job)
	}
	var originalParent *store.TransferJob
	var correctionID string
	if err := s.Store.GetSetting(ctx, "correction-job:"+job.ID, &correctionID); err == nil && correctionID != "" {
		originalParent = job
		job, err = s.Store.GetJob(ctx, correctionID)
		if err != nil {
			return err
		}
	}
	fail := func(err error) error {
		job.Status, job.Error = "failed", err.Error()
		if job.Source == "manual" {
			var p OrganizePlan
			if json.Unmarshal(job.Actual, &p) == nil && p.Correction != nil && p.Correction.Whole && p.Correction.ParentJobID != "" {
				if parent, e := s.Store.GetJob(context.Background(), p.Correction.ParentJobID); e == nil {
					parent.Status, parent.Error = "failed", "纠错任务 "+job.ID+"："+err.Error()
					_ = s.Store.UpdateJob(context.Background(), parent)
				}
			}
		}
		_ = s.Store.UpdateJob(context.Background(), job)
		s.notifyFailure(job)
		return err
	}
	var cfg DirectoryConfig
	if err := s.Store.GetSetting(ctx, "directories", &cfg); err != nil {
		cfg = s.Defaults
	}
	if job.Source == "local" {
		cfg = s.Directories(ctx)
		return s.processLocal(ctx, cfg, job, fail)
	}
	if job.Source == "manual" {
		if job.Status == "completed" {
			if originalParent != nil && originalParent.Status != "completed" {
				originalParent.Status, originalParent.Error = "completed", ""
				_ = s.Store.UpdateJob(ctx, originalParent)
			}
			return nil
		}
		return s.processManual(ctx, s.Directories(ctx), job, fail)
	}
	if job.Source == "scrape" {
		job.Status, job.Actual = "organizing", nil
		if err := s.Store.UpdateJob(ctx, job); err != nil {
			return err
		}
		p := &ScrapeProgress{ID: job.ID, Source: job.Source}
		defer s.activeScrape.Store(nil)
		result, err := s.scrapeLibrary(ctx, p)
		if err == nil {
			p.Stage = ""
		}
		job.Actual, _ = json.Marshal(p.RescrapeResult)
		if err != nil {
			return fail(err)
		}
		s.reportScrape(p, "正在通知媒体库", "")
		if err := s.refreshLibrary(ctx); err != nil {
			return fail(err)
		}
		job.Status, job.Error = "completed", ""
		job.Title = fmt.Sprintf("本地刮削：%d 个条目，%d 个文件", result.Titles, result.Files)
		return s.Store.UpdateJob(ctx, job)
	}
	if cfg.InboxCID == "" || cfg.LibraryCID == "" {
		return fail(fmt.Errorf("接收目录和整理目录尚未配置"))
	}
	var savedPlan OrganizePlan
	if err := s.Store.GetSetting(ctx, "organize_plan:"+job.ID, &savedPlan); err == nil {
		return s.finishModern(ctx, s.Directories(ctx), job, savedPlan.Request, savedPlan.Details, fail)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fail(err)
	}
	// Completed cloud jobs created by older versions may have already produced
	// STRM files and durable media links, but lack an organize plan/execution
	// row.  A retry must reconcile that existing result instead of attempting
	// to receive the share again (the temporary receive directory may already
	// have been cleaned up).  OrganizationRecords projects those links back to
	// the task through MediaLink.InboxID/StageCID.
	if job.Status == "retry" && job.Source != "local" && job.Source != "manual" {
		records, _, recordErr := s.Store.OrganizationRecords(ctx, store.RecordFilter{Search: job.ID, Limit: 500})
		if recordErr != nil {
			return fail(recordErr)
		}
		matchedCount := 0
		allReady := true
		for _, record := range records {
			if record.TaskID != job.ID && (record.TaskID != "" || job.StageCID == "" || record.InboxID != job.StageCID) {
				continue
			}
			matchedCount++
			if record.RemoteID == "" || record.OutputPath == "" || (record.Status != "success" && record.Status != "completed" && record.Status != "cleaned") {
				allReady = false
				break
			}
		}
		if matchedCount > 0 && allReady {
			if err := s.refreshLibrary(ctx); err != nil {
				return fail(err)
			}
			job.Status, job.Error, job.CleanupAt = "completed", "", nil
			if err := s.Store.UpdateJob(ctx, job); err != nil {
				return err
			}
			s.Store.Audit(ctx, "organize", "已复核已有 STRM 和 115 组织记录，任务无需重复接收："+job.ID)
			return nil
		}
	}

	var selection shareSelection
	if err := s.Store.GetSetting(ctx, "share_selection:"+job.ID, &selection); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fail(err)
	}
	if job.Source == "collection" {
		var folders []pan115.Entry
		if json.Unmarshal(job.Expected, &folders) != nil || len(folders) != 1 || folders[0].ID != job.StageCID || folders[0].ParentID == "" {
			return fail(fmt.Errorf("合集影片缺少接收目录"))
		}
		// Placement checks direct membership of this movie in the collection,
		// rather than looking for it at the root of the receive inbox.
		cfg.InboxCID = folders[0].ParentID
	} else if selection.Snapshot.Code != "" {
		if job.StageCID == "" {
			cid, err := s.ensureDir(ctx, cfg.InboxCID, temporaryStageName(&selection.Snapshot, job.ID))
			if err != nil {
				return fail(err)
			}
			job.StageCID = cid
		}
		job.Status = "transferring"
		if err := s.Store.UpdateJob(ctx, job); err != nil {
			return fail(err)
		}
		receiving := selection
		if !selection.Update {
			receiving.Selected = selection.Snapshot.Files
		}
		if err := s.receiveShareUpdate(ctx, job, receiving); err != nil {
			s.cleanupEmptyStage(ctx, job)
			return fail(err)
		}
		entries, err := s.Pan.List(ctx, job.StageCID)
		if err != nil {
			return fail(err)
		}
		actual, _ := json.Marshal(entries)
		job.Actual, job.Status = actual, "received"
		if err := s.Store.UpdateJob(ctx, job); err != nil {
			return fail(err)
		}
	} else if job.StageCID == "" {
		job.Status = "transferring"
		_ = s.Store.UpdateJob(ctx, job)
		snapshot := &selection.Snapshot
		if snapshot.Code == "" {
			snapshot, err = s.Pan.SnapshotShare(ctx, job.ShareURL, job.ShareCode)
			if err != nil {
				return fail(err)
			}
		}
		expected, _ := json.Marshal(snapshot.Entries)
		job.Expected, job.Title = expected, snapshot.Title
		stageName := temporaryStageName(snapshot, job.ID)
		stageCID, err := s.Pan.Mkdir(ctx, cfg.InboxCID, stageName)
		if err != nil {
			return fail(err)
		}
		job.StageCID = stageCID
		_ = s.Store.UpdateJob(ctx, job)
		if err := s.Pan.ReceiveShare(ctx, snapshot, job.ShareCode, stageCID); err != nil {
			s.cleanupEmptyStage(ctx, job)
			return fail(err)
		}
		entries, err := s.waitReceived(ctx, stageCID, len(snapshot.Entries))
		if err != nil {
			return fail(err)
		}
		actual, _ := json.Marshal(entries)
		job.Actual, job.Status = actual, "received"
		_ = s.Store.UpdateJob(ctx, job)
	} else {
		stageEntries, listErr := s.Pan.List(ctx, job.StageCID)
		if listErr != nil {
			return fail(listErr)
		}
		if len(stageEntries) == 0 {
			if job.Source == "rss" {
				return fail(fmt.Errorf("RSS 离线暂存目录暂无文件，请确认 115 离线任务已完成"))
			}
			job.Status = "transferring"
			_ = s.Store.UpdateJob(ctx, job)
			snapshot, err := s.Pan.SnapshotShare(ctx, job.ShareURL, job.ShareCode)
			if err != nil {
				return fail(err)
			}
			if err = s.Pan.ReceiveShare(ctx, snapshot, job.ShareCode, job.StageCID); err != nil {
				return fail(err)
			}
			stageEntries, err = s.waitReceived(ctx, job.StageCID, len(snapshot.Entries))
			if err != nil {
				return fail(err)
			}
			actual, _ := json.Marshal(stageEntries)
			job.Actual, job.Status = actual, "received"
			_ = s.Store.UpdateJob(ctx, job)
		}
	}
	dirs := map[string]pan115.Entry{}
	entries, err := s.walkDirs(ctx, job.StageCID, "", dirs)
	if err != nil {
		return fail(err)
	}
	if selection.Snapshot.Code != "" {
		expected := selection.Snapshot.Files
		if selection.Update {
			expected = selection.Selected
		}
		if err := verifyReceivedManifest(expected, entries); err != nil {
			return fail(err)
		}
	}
	if job.Source == "collection" {
		if err := verifyMovieFolder(job, entries); err != nil {
			return fail(err)
		}
	} else if split, err := s.splitMovieCollection(ctx, job, entries, dirs, selection); err != nil {
		return fail(err)
	} else if split {
		return nil
	}
	details, err := s.resolve(ctx, job, entries)
	if err != nil {
		return fail(err)
	}
	if details == nil {
		return nil
	}
	if details.Kind == "movie" {
		for _, file := range entries {
			if _, episodic := parseEpisode(file.Entry.Name); classify(file.Entry.Name) == Video && episodic {
				job.Status, job.Error = "waiting_match", "文件包含明确季集标记，与电影类型冲突，请选择电视剧"
				job.Candidates = nil
				if err := s.Store.UpdateJob(ctx, job); err != nil {
					return err
				}
				s.notifyWaitingMatch(ctx, job, nil)
				return nil
			}
		}
	}
	job.Status = "organizing"
	job.Title = details.Title
	_ = s.Store.UpdateJob(ctx, job)
	entries, err = s.placeReceived(ctx, cfg, job, details)
	if err != nil {
		return fail(err)
	}
	if len(entries) == 0 {
		job.Status, job.Error, job.CleanupAt = "completed", "", nil
		if err := s.Store.UpdateJob(ctx, job); err != nil {
			return err
		}
		if job.Source == "wecom" || job.Source == "web" || job.Source == "rss" || job.Source == "local" || job.Source == "collection" {
			s.notifyOrganized(ctx, job, details, nil)
		}
		return nil
	}
	if c := s.Directories(ctx); c.PendingPath != "" {
		ids, err := s.registerSources(ctx, c, entries, job.StageCID)
		if err != nil {
			return fail(err)
		}
		req := OrganizeRequest{IDs: ids, Kind: details.Kind, TMDBID: details.ID}
		var hint struct {
			Season             int  `json:"season"`
			Episode            int  `json:"episode"`
			EpisodeEnd         int  `json:"episode_end"`
			AllowMulti         bool `json:"allow_multi"`
			Force              bool `json:"force"`
			AllowUpgrade       bool `json:"allow_upgrade"`
			SkipWatchedUpgrade bool `json:"skip_watched_upgrade"`
		}
		if s.Store.GetSetting(ctx, "rss_job_hint:"+job.ID, &hint) == nil {
			if hint.AllowUpgrade {
				req.AllowUpgrade = true
				req.SkipWatchedUpgrade = hint.SkipWatchedUpgrade
			}
			if job.Source == "rss" {
				if hint.AllowMulti {
					req.AllowMulti = true
				}
				if details.Kind == "tv" && hint.Season > 0 {
					applyHint := hint.Force
					if !applyHint {
						re := regexp.MustCompile(s.Options(ctx).EpisodeRegex)
						for _, id := range ids {
							if m, mErr := s.Store.GetMediaByRemoteID(ctx, id); mErr == nil && len(re.FindStringSubmatch(m.Name)) < 3 {
								applyHint = true
								break
							}
						}
					}
					if applyHint {
						sec := hint.Season
						req.Season = &sec
						if len(ids) == 1 && hint.Episode > 0 {
							epStart := hint.Episode
							req.Episode = &epStart
							if hint.EpisodeEnd > hint.Episode {
								epEnd := hint.EpisodeEnd
								req.EpisodeEnd = &epEnd
							}
						}
					}
				}
			}
		}
		return s.finishModern(ctx, c, job, req, details, fail)
	}
	media, err := s.organize(ctx, cfg, details, entries)
	if err != nil {
		return fail(err)
	}
	job.Status = "verifying"
	_ = s.Store.UpdateJob(ctx, job)
	if len(media) == 0 {
		return fail(fmt.Errorf("没有可整理的媒体文件"))
	}
	for _, item := range media {
		if err := s.writeSTRM(ctx, cfg, item); err != nil {
			return fail(err)
		}
	}
	if job.Source == "rss" && len(media) > 0 {
		s.renameCloudLibraryEntries(ctx, media)
	}
	// The direct cloud path (used when no local pending directory is
	// configured) writes STRM files without going through executePlan. Persist
	// the same durable media link here so completed automatic jobs still have a
	// StageCID/InboxID bridge for the 115 transfer page.
	if err := s.persistDirectCloudLinks(ctx, job, details, media); err != nil {
		return fail(err)
	}
	if s.OnPublished != nil {
		for _, m := range media {
			s.OnPublished(m.RemoteID)
		}
	}
	if err := s.writeMetadata(ctx, cfg, details, media); err != nil {
		return fail(err)
	}
	if err := s.refreshLibrary(ctx); err != nil {
		return fail(err)
	}
	job.Status, job.Error, job.CleanupAt = "completed", "", nil
	if err := s.Store.UpdateJob(ctx, job); err != nil {
		return err
	}
	s.notifyOrganized(ctx, job, details, media)
	return nil
}

func (s *Service) persistDirectCloudLinks(ctx context.Context, job *store.TransferJob, details *tmdb.Details, media []store.MediaEntry) error {
	if job == nil || details == nil {
		return nil
	}
	for _, entry := range media {
		link, err := s.Store.MediaLink(ctx, entry.RemoteID)
		if errors.Is(err, sql.ErrNoRows) {
			link = &store.MediaLink{RemoteID: entry.RemoteID, IngestedAt: time.Now().UTC()}
		} else if err != nil {
			return err
		}
		if link.InboxID == "" {
			link.InboxID = job.StageCID
		}
		if link.OutputPath == "" {
			link.OutputPath = entry.STRMPath
		}
		if link.Mode == "" {
			link.Mode = "copy"
		}
		link.Kind = details.Kind
		link.TMDBID = details.ID
		if details.Kind == "tv" {
			if episode, ok := parseEpisode(entry.Name); ok {
				link.Season = episode.Season
				link.Episode = episode.Start
				link.EpisodeEnd = episode.End
			}
		}
		if link.IngestedAt.IsZero() {
			link.IngestedAt = time.Now().UTC()
		}
		if err := s.Store.PutLink(ctx, *link); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) cleanupEmptyStage(ctx context.Context, job *store.TransferJob) {
	if job == nil || job.StageCID == "" || s.Pan == nil {
		return
	}
	if entries, err := s.Pan.List(ctx, job.StageCID); err == nil && len(entries) == 0 {
		if err := s.Pan.Delete(ctx, job.StageCID); err == nil {
			job.StageCID = ""
		}
	}
}

func temporaryStageName(snapshot *pan115.ShareSnapshot, jobID string) string {
	name := "接收内容"
	if len(snapshot.Entries) == 1 && snapshot.Entries[0].Directory && strings.TrimSpace(snapshot.Entries[0].Name) != "" {
		name = snapshot.Entries[0].Name
	} else if strings.TrimSpace(snapshot.Title) != "" {
		name = snapshot.Title
	}
	return safeName(name) + " [接收中-" + shortJobID(jobID) + "]"
}

func shortJobID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func isTemporaryStageName(name, jobID string) bool {
	if strings.HasSuffix(name, " [接收中-"+shortJobID(jobID)+"]") {
		return true
	}
	suffix := "-" + jobID
	if !strings.HasSuffix(name, suffix) {
		return false
	}
	prefix := strings.TrimSuffix(name, suffix)
	_, err := time.Parse("20060102-150405", prefix)
	return err == nil
}

func (s *Service) normalizeStage(ctx context.Context, cfg DirectoryConfig, job *store.TransferJob) error {
	if job.StageCID == "" {
		return nil
	}
	inboxEntries, err := s.Pan.List(ctx, cfg.InboxCID)
	if err != nil {
		return err
	}
	var wrapper *pan115.Entry
	for i := range inboxEntries {
		if inboxEntries[i].ID == job.StageCID && isTemporaryStageName(inboxEntries[i].Name, job.ID) {
			wrapper = &inboxEntries[i]
			break
		}
	}
	if wrapper == nil {
		return nil
	}
	entries, err := s.Pan.List(ctx, wrapper.ID)
	if err != nil {
		return err
	}
	if len(entries) == 1 && entries[0].Directory {
		child := entries[0]
		if err := s.Pan.Move(ctx, cfg.InboxCID, child.ID); err != nil {
			return fmt.Errorf("提升接收目录 %s: %w", child.Name, err)
		}
		job.StageCID = child.ID
		if err := s.Store.UpdateJob(ctx, job); err != nil {
			return err
		}
		if err := s.Pan.Delete(ctx, wrapper.ID); err != nil {
			s.Store.Audit(ctx, "receive", fmt.Sprintf("orphan staging directory %s: %v", wrapper.ID, err))
		}
		return nil
	}
	name := safeName(job.Title)
	if name == "" {
		name = "接收内容-" + shortJobID(job.ID)
	}
	if wrapper.Name != name {
		if err := s.Pan.Rename(ctx, wrapper.ID, name); err != nil {
			return fmt.Errorf("命名接收目录 %s: %w", name, err)
		}
	}
	return nil
}

func (s *Service) normalizeCompletedStages(ctx context.Context) {
	var cfg DirectoryConfig
	if err := s.Store.GetSetting(ctx, "directories", &cfg); err != nil {
		cfg = s.Defaults
	}
	if cfg.InboxCID == "" {
		return
	}
	jobs, err := s.Store.ListJobs(ctx, 200)
	if err != nil {
		return
	}
	for i := range jobs {
		job := &jobs[i]
		if job.Status != "completed" || job.StageCID == "" {
			continue
		}
		if err := s.normalizeStage(ctx, cfg, job); err != nil {
			slog.Warn("normalize completed receive directory failed", "job", job.ID, "error", err)
		}
	}
}

func (s *Service) waitReceived(ctx context.Context, cid string, expected int) ([]pan115.Entry, error) {
	delay := time.Second
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		entries, err := s.Pan.List(ctx, cid)
		if err == nil && len(entries) >= expected {
			return entries, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		if delay < 10*time.Second {
			delay *= 2
		}
	}
	return nil, fmt.Errorf("115 已接受转存，但暂存目录在 2 分钟内未出现预期内容")
}

type sourceFile struct {
	Entry    pan115.Entry
	Relative string
}

func (s *Service) walk(ctx context.Context, cid, prefix string) ([]sourceFile, error) {
	return s.walkDirs(ctx, cid, prefix, nil)
}

func (s *Service) walkDirs(ctx context.Context, cid, prefix string, dirs map[string]pan115.Entry) ([]sourceFile, error) {
	entries, err := s.Pan.List(ctx, cid)
	if err != nil {
		return nil, err
	}
	var out []sourceFile
	for _, entry := range entries {
		rel := filepath.Join(prefix, entry.Name)
		if entry.Directory {
			if dirs != nil {
				entry.ParentID = cid
				dirs[rel] = entry
			}
			nested, err := s.walkDirs(ctx, entry.ID, rel, dirs)
			if err != nil {
				return nil, err
			}
			out = append(out, nested...)
		} else {
			out = append(out, sourceFile{Entry: entry, Relative: rel})
		}
	}
	return out, nil
}

func (s *Service) resolve(ctx context.Context, job *store.TransferJob, files []sourceFile) (*tmdb.Details, error) {
	hint := recognitionHint(job.Title, files)
	if job.TMDBID > 0 && (job.TMDBKind == "movie" || job.TMDBKind == "tv") {
		return s.TMDB.Details(ctx, job.TMDBKind, job.TMDBID)
	}
	if job.TMDBID > 0 {
		hint.TMDBID = job.TMDBID
	}
	job.Status = "matching"
	_ = s.Store.UpdateJob(ctx, job)
	s.Store.Audit(ctx, "recognition", "开始识别任务 "+job.ID+" · "+job.Title)
	if job.TMDBKind == "tv" || job.TMDBKind == "movie" {
		hint.Kind = job.TMDBKind
	}
	s.Store.Audit(ctx, "recognition", fmt.Sprintf("名称清洗：%s → %s", hint.Original, hint.Title))
	if err := s.Store.PutSetting(ctx, "recognition-hint:"+job.ID, hint); err != nil {
		return nil, err
	}
	if hint.TMDBID > 0 {
		details, candidates, err := s.recognizeID(ctx, hint)
		if err != nil {
			return nil, err
		}
		if details == nil {
			job.Candidates, _ = json.Marshal(candidates)
			job.Status, job.Error = "waiting_match", "TMDB 编号的类型或作品信息存在冲突，请确认匹配"
			if err := s.Store.UpdateJob(ctx, job); err != nil {
				return nil, err
			}
			s.notifyWaitingMatch(ctx, job, candidates)
			return nil, nil
		}
		job.TMDBKind, job.TMDBID, job.Error, job.Candidates = details.Kind, details.ID, "", nil
		if err := s.Store.UpdateJob(ctx, job); err != nil {
			return nil, err
		}
		s.Store.Audit(ctx, "recognition", fmt.Sprintf("编号识别 %s → %s/%d；已核对类型、片名和年份；任务 %s", hint.Title, details.Kind, details.ID, job.ID))
		return details, nil
	}
	if raw, hit, err := s.Store.Cached(ctx, matchCacheKey(hint)); err == nil && hit {
		var match tmdb.Candidate
		if json.Unmarshal(raw, &match) == nil && match.ID > 0 && (match.Kind == "movie" || match.Kind == "tv") && (hint.Kind == "" || hint.Kind == match.Kind) {
			details, err := s.TMDB.Details(ctx, match.Kind, match.ID)
			if err == nil {
				job.TMDBKind, job.TMDBID, job.Error = match.Kind, match.ID, ""
				job.Candidates, _ = json.Marshal([]tmdb.Candidate{match})
				_ = s.Store.UpdateJob(ctx, job)
				s.Store.Audit(ctx, "recognition", fmt.Sprintf("识别缓存命中 %s → %s/%d；任务 %s", hint.Title, match.Kind, match.ID, job.ID))
				return details, nil
			}
		}
	}
	candidates, err := s.TMDB.Search(ctx, hint.Title)
	if err != nil {
		return nil, err
	}
	var verified *tmdb.Details
	if job.Source == "collection" && hint.Kind == "movie" {
		for _, f := range files {
			if classify(f.Entry.Name) == Video {
				video := tmdb.ExtractHint(f.Entry.Name)
				candidates = tmdb.RankMovieRelease(hint, video, candidates)
				break
			}
		}
	} else {
		candidates, verified = s.TMDB.RankSearch(ctx, hint, candidates)
	}
	match, ok := tmdb.AutoMatch(candidates)
	if !ok {
		// If an unknown Chinese release suffix survived the structural parser,
		// retry with the stable localized prefix. This is a bounded fallback,
		// not a growing keyword dictionary; the full query is always attempted
		// first and the UI still requires confirmation when confidence is low.
		for _, fallback := range recognitionFallbackHints(hint) {
			alternative, searchErr := s.TMDB.Search(ctx, fallback.Title)
			if searchErr != nil {
				continue
			}
			alternative, details := s.TMDB.RankSearch(ctx, fallback, alternative)
			if candidate, matched := tmdb.AutoMatch(alternative); matched || (len(candidates) == 0 && len(alternative) > 0) {
				hint = fallback
				candidates, match, ok, verified = alternative, candidate, matched, details
				_ = s.Store.PutSetting(ctx, "recognition-hint:"+job.ID, hint)
				break
			}
		}
	}
	raw, _ := json.Marshal(candidates)
	job.Candidates = raw
	if !ok {
		job.Status = "waiting_match"
		switch {
		case len(candidates) == 0:
			job.Error = "TMDB 未找到候选，请核对片名和媒体类型"
		case candidates[0].Score < tmdb.MinAutoMatchScore:
			job.Error = fmt.Sprintf("TMDB 匹配置信度不足（%.1f 分，需 %d 分），请确认匹配", candidates[0].Score, tmdb.MinAutoMatchScore)
		default:
			job.Error = "TMDB 多个候选评分接近，请确认匹配"
		}
		if err := s.Store.UpdateJob(ctx, job); err != nil {
			return nil, err
		}
		s.notifyWaitingMatch(ctx, job, candidates)
		return nil, nil
	}
	job.TMDBKind, job.TMDBID, job.Error = match.Kind, match.ID, ""
	_ = s.Store.UpdateJob(ctx, job)
	raw, _ = json.Marshal(match)
	_ = s.Store.PutCached(ctx, matchCacheKey(hint), "match", hint.Title, raw)
	s.Store.Audit(ctx, "recognition", fmt.Sprintf("识别成功 %s → %s/%d；评分 %.1f；依据 %s；任务 %s", hint.Title, match.Kind, match.ID, match.Score, strings.Join(match.Reasons, "；"), job.ID))
	if verified != nil && verified.Kind == match.Kind && verified.ID == match.ID {
		return verified, nil
	}
	return s.TMDB.Details(ctx, match.Kind, match.ID)
}

func recognitionFallbackHints(h tmdb.Hint) []tmdb.Hint {
	if h.Title == "" || !hasHan(h.Title) {
		return nil
	}
	fields := strings.Fields(h.Cleaned)
	if len(fields) < 2 {
		return nil
	}
	// The first localized token is the stable fallback for names such as
	// "交锋 发布商 2026". Keep the primary full title query ahead of it so
	// legitimate multi-token titles retain their normal matching behavior.
	prefix := strings.TrimSpace(fields[0])
	if prefix == "" || prefix == h.Title {
		return nil
	}
	h.Title, h.Cleaned = prefix, prefix
	return []tmdb.Hint{h}
}

func hasHan(value string) bool {
	for _, r := range value {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// recognitionHint gives the innermost video names priority because receive
// folder names often contain uploader, edition, or advertising labels. The
// wrapper folder is retained as a second source for localized titles and
// explicit TMDB IDs, which is needed for files such as HeXi.Corridor.*.
func recognitionHint(folder string, files []sourceFile) tmdb.Hint {
	folderHint := tmdb.ExtractHint(folder)
	best := folderHint
	kind := folderHint.Kind
	season := folderHint.Season
	mixedSeasons := false
	bestScore := hintSignal(folderHint, false)
	for _, file := range files {
		if classify(file.Entry.Name) != Video {
			continue
		}
		candidate := tmdb.ExtractHint(file.Entry.Name)
		pathHint := tmdb.ExtractHint(file.Relative)
		if candidate.Kind == "tv" || pathHint.Kind == "tv" {
			kind = "tv"
		}
		if candidate.Season == 0 {
			candidate.Season = pathHint.Season
		}
		if candidate.Season > 0 {
			if season != 0 && season != candidate.Season {
				mixedSeasons = true
			}
			season = candidate.Season
		}
		if candidate.Title == "" {
			continue
		}
		candidate = mergeRecognitionHints(candidate, folderHint)
		score := hintSignal(candidate, true)
		if score > bestScore {
			best, bestScore = candidate, score
		}
	}
	if best.Title == "" {
		best = folderHint
	}
	// Title selection must not discard structural evidence from another file.
	if kind != "" {
		best.Kind = kind
	}
	if !mixedSeasons {
		best.Season = season
	} else {
		best.Season = 0
	}
	return best
}

func mergeRecognitionHints(file, folder tmdb.Hint) tmdb.Hint {
	if file.Year == 0 {
		file.Year = folder.Year
	}
	if file.Kind == "" {
		file.Kind = folder.Kind
	}
	if file.TMDBID == 0 {
		file.TMDBID = folder.TMDBID
	}
	if file.Title == "" {
		file.Title = folder.Title
	}
	if file.Cleaned == "" {
		file.Cleaned = folder.Cleaned
	}
	return file
}

func hintSignal(h tmdb.Hint, fromFile bool) int {
	if h.Title == "" {
		return 0
	}
	score := 10
	if fromFile {
		score += 4
	}
	if h.Year > 0 {
		score += 2
	}
	if h.Kind != "" {
		score += 2
	}
	if h.TMDBID > 0 {
		score += 4
	}
	for _, r := range h.Title {
		if unicode.Is(unicode.Han, r) {
			score += 6
			break
		}
	}
	return score
}

func matchCacheKey(h tmdb.Hint) string {
	key := fmt.Sprintf("match:v2:%s:%s:%d", strings.ToLower(strings.TrimSpace(h.Title)), h.Kind, h.Year)
	if h.Season > 1 {
		// A verified season air date says nothing about a remake or another season.
		key += fmt.Sprintf(":s%d", h.Season)
	}
	return store.ContentHash([]byte(key))
}

func (s *Service) detailsByID(ctx context.Context, id int64, preferredKind string) (*tmdb.Details, error) {
	if preferredKind == "movie" || preferredKind == "tv" {
		return s.TMDB.Details(ctx, preferredKind, id)
	}
	kinds := []string{"movie", "tv"}
	var firstErr error
	var found *tmdb.Details
	for _, kind := range kinds {
		details, err := s.TMDB.Details(ctx, kind, id)
		if err == nil {
			if found != nil {
				return nil, fmt.Errorf("TMDB ID %d 同时存在电影和电视剧，请指定类型", id)
			}
			found = details
			continue
		}
		if !strings.Contains(err.Error(), "TMDB HTTP 404:") {
			return nil, err
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if found != nil {
		return found, nil
	}
	return nil, fmt.Errorf("TMDB ID %d 既不是电影也不是电视剧: %w", id, firstErr)
}

func (s *Service) organize(ctx context.Context, cfg DirectoryConfig, details *tmdb.Details, files []sourceFile) ([]store.MediaEntry, error) {
	category, subcategory := s.mediaDirectories(ctx, details)
	var output []store.MediaEntry
	ledger, err := s.Store.ListMedia(ctx)
	if err != nil {
		return nil, err
	}
	occupied := map[string]string{}
	for _, item := range ledger {
		occupied[item.STRMPath] = item.RemoteID
	}
	for _, source := range files {
		kind := classify(source.Entry.Name)
		if kind != Video {
			continue
		}
		targetName, relative := "", filepath.Join(category, subcategory, titleFolder(details))
		if details.Kind == "movie" {
			targetName = movieName(details, source.Entry.Name)
		} else {
			ep, ok := parseEpisode(source.Entry.Name)
			if !ok {
				continue
			}
			season := fmt.Sprintf("Season %02d", ep.Season)
			targetName, relative = episodeName(details, ep, source.Entry.Name), filepath.Join(relative, season)
		}
		media, err := s.Store.GetMediaByRemoteID(ctx, source.Entry.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if errors.Is(err, sql.ErrNoRows) {
			mediaID, err := randomID(16)
			if err != nil {
				return nil, err
			}
			media = &store.MediaEntry{ID: mediaID, RemoteID: source.Entry.ID}
		}
		localName := strings.TrimSuffix(targetName, filepath.Ext(targetName)) + ".strm"
		path := filepath.Join(first(cfg.STRMPath, s.Defaults.STRMPath), relative, localName)
		if owner := occupied[path]; owner != "" && owner != source.Entry.ID {
			path = filepath.Join(filepath.Dir(path), versionedName(localName, fmt.Sprintf("%x", sha256.Sum256([]byte(source.Entry.ID)))))
		}
		occupied[path] = source.Entry.ID
		media.PickCode, media.SHA1, media.Name = source.Entry.PickCode, source.Entry.SHA1, source.Entry.Name
		media.RemotePath, media.STRMPath = source.Relative, path
		output = append(output, *media)
	}
	return output, nil
}

func (s *Service) ensureDir(ctx context.Context, parent, name string) (string, error) {
	entries, err := s.Pan.List(ctx, parent)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.Directory && entry.Name == name {
			return entry.ID, nil
		}
	}
	return s.Pan.Mkdir(ctx, parent, name)
}

func (s *Service) copyOne(ctx context.Context, targetCID, targetName string, source pan115.Entry) (pan115.Entry, error) {
	before, err := s.Pan.List(ctx, targetCID)
	if err != nil {
		return pan115.Entry{}, err
	}
	for _, entry := range before {
		if !entry.Directory && source.SHA1 != "" && entry.SHA1 == source.SHA1 {
			return entry, nil
		}
	}
	for _, entry := range before {
		if !entry.Directory && strings.EqualFold(entry.Name, targetName) && entry.SHA1 != source.SHA1 {
			targetName = versionedName(targetName, source.SHA1)
			break
		}
	}
	seen := map[string]bool{}
	for _, entry := range before {
		seen[entry.ID] = true
	}
	if err := s.Pan.Copy(ctx, targetCID, source.ID); err != nil {
		return pan115.Entry{}, err
	}
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		entries, err := s.Pan.List(ctx, targetCID)
		if err == nil {
			for _, entry := range entries {
				if !seen[entry.ID] && !entry.Directory && ((source.SHA1 != "" && entry.SHA1 == source.SHA1) || entry.Name == source.Name) {
					if entry.Name != targetName {
						if err := s.Pan.Rename(ctx, entry.ID, targetName); err != nil {
							return pan115.Entry{}, err
						}
						entry.Name = targetName
					}
					return entry, nil
				}
			}
		}
		time.Sleep(2 * time.Second)
	}
	return pan115.Entry{}, fmt.Errorf("复制后未在目标目录找到 %s", source.Name)
}

func (s *Service) writeSTRM(ctx context.Context, cfg DirectoryConfig, media store.MediaEntry) error {
	root := cfg.STRMPath
	if root == "" {
		root = s.Defaults.STRMPath
	}
	gateway := strings.TrimRight(cfg.GatewayURL, "/")
	if gateway == "" {
		gateway = strings.TrimRight(s.Defaults.GatewayURL, "/")
	}
	relative := strings.TrimSuffix(media.RemotePath, filepath.Ext(media.RemotePath)) + ".strm"
	path := media.STRMPath
	if path == "" {
		path = filepath.Join(root, relative)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("STRM 路径超出根目录")
	}
	if err := EnsureLocalDirectory(root, filepath.Dir(path)); err != nil {
		return err
	}
	sig := SignMedia(s.Secret, media.ID)
	jellyfinSig := SignJellyfinRequest(s.Secret, media.ID)
	content := fmt.Sprintf("%s/direct/%s?sig=%s&jellyfin_sig=%s\n", gateway, media.ID, sig, jellyfinSig)
	if err := writeAtomic(path, []byte(content)); err != nil {
		return err
	}
	media.STRMPath = path
	previous, previousErr := s.Store.GetMediaByRemoteID(ctx, media.RemoteID)
	if err := s.Store.SetLocalOrganization(ctx, media.RemoteID, rel); err != nil {
		return err
	}
	if err := s.Store.PutMedia(ctx, media); err != nil {
		return err
	}
	if previousErr == nil && previous.STRMPath != "" && previous.STRMPath != path {
		oldRel, err := filepath.Rel(root, previous.STRMPath)
		if err == nil && filepath.IsLocal(oldRel) && validateMetadataDir(root, filepath.Dir(previous.STRMPath)) == nil {
			_ = os.Remove(previous.STRMPath)
			removeGeneratedNFO(strings.TrimSuffix(previous.STRMPath, filepath.Ext(previous.STRMPath)) + ".nfo")
			removeEmptyLocalParents(filepath.Dir(previous.STRMPath), root)
		}
	}
	return nil
}

func (s *Service) notify(job *store.TransferJob, title, body string) {
	if s.Notify != nil && job.Source != "inbox" && job.Sender != "" {
		s.Notify(context.Background(), job.Sender, notice.Text(title, body))
	}
}

func randomID(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}
func first(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
func subtitleSuffix(name string) string {
	lang := languageRE.FindString(name)
	if lang != "" {
		return "." + strings.ToLower(lang) + strings.ToLower(filepath.Ext(name))
	}
	return strings.ToLower(filepath.Ext(name))
}

func versionedName(name, sha1 string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	suffix := strings.ToLower(sha1)
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	if suffix == "" {
		suffix = "alternate"
	}
	return base + " - " + suffix + ext
}
