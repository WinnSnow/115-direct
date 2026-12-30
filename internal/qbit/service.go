package qbit

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/uploader"
)

var (
	btihRE = regexp.MustCompile(`(?i)xt=urn:btih:([A-Za-z0-9]{32,40})`)

	mediaVideoExt = map[string]bool{
		".mkv":  true,
		".mp4":  true,
		".avi":  true,
		".ts":   true,
		".m2ts": true,
		".mov":  true,
		".wmv":  true,
		".webm": true,
		".m4v":  true,
		".iso":  true,
	}

	incompleteQBStates = map[string]bool{
		"downloading":        true,
		"metadl":             true,
		"forceddl":           true,
		"queueddl":           true,
		"stalleddl":          true,
		"checkingdl":         true,
		"checkingresumedata": true,
		"moving":             true,
		"allocating":         true,
		"missingfiles":       true,
		"error":              true,
		"unknown":            true,
	}
)

type UploadEnqueuer interface {
	EnqueueCompletedFile(ctx context.Context, path, filename string, size int64, digest, preDigest, targetCID, channel string) (*store.UploadTask, error)
	Enqueue(id string)
}

type SyncSummary struct {
	Checked  int `json:"checked"`
	Adopted  int `json:"adopted"`
	Enqueued int `json:"enqueued"`
	Uploaded int `json:"uploaded"`
	Cleaned  int `json:"cleaned"`
	Failed   int `json:"failed"`
}

type HealthResult struct {
	OK              bool   `json:"ok"`
	Version         string `json:"version,omitempty"`
	Tag             string `json:"tag,omitempty"`
	Category        string `json:"category,omitempty"`
	LocalDir        string `json:"local_dir,omitempty"`
	LocalDirOK      bool   `json:"local_dir_ok"`
	LocalDirMessage string `json:"local_dir_message,omitempty"`
	ActiveTorrents  int    `json:"active_torrents"`
	Error           string `json:"error,omitempty"`
}

type TaskCounts struct {
	All         int `json:"all"`
	Downloading int `json:"downloading"`
	Uploading   int `json:"uploading"`
	Uploaded    int `json:"uploaded"`
	Cleaned     int `json:"cleaned"`
	Failed      int `json:"failed"`
}

type Service struct {
	Store     *store.Store
	Upload    UploadEnqueuer
	Jobs      *organize.Service
	Transport http.RoundTripper
	Now       func() time.Time
	Alert     func(ctx context.Context, category, dedupKey, title, body string)

	clientMu  sync.Mutex
	client    *Client
	clientKey string

	syncMu sync.Mutex
}

func NewService(st *store.Store, up *uploader.Service, jobs *organize.Service) *Service {
	var enq UploadEnqueuer
	if up != nil {
		enq = up
	}
	return &Service{
		Store:  st,
		Upload: enq,
		Jobs:   jobs,
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) GetConfig(ctx context.Context) Config {
	cfg := DefaultConfig()
	if s.Store == nil {
		return cfg
	}
	var stored Config
	if err := s.Store.GetSetting(ctx, SettingKey, &stored); err == nil {
		cfg = stored.Normalized()
	} else if !errors.Is(err, sql.ErrNoRows) {
		slog.Warn("load qbittorrent config failed", "error", err)
	}
	return cfg
}

func (s *Service) IsEnabled(ctx context.Context) bool {
	cfg := s.GetConfig(ctx)
	return cfg.Enabled && cfg.URL != ""
}

func (s *Service) FallbackPolicy(ctx context.Context) (bool, int) {
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled || cfg.URL == "" || !cfg.FallbackFrom115 {
		return false, 0
	}
	return true, cfg.FallbackAfterMinutes
}

func (s *Service) SaveConfig(ctx context.Context, in Config) (Config, error) {
	prev := s.GetConfig(ctx)
	next := in.Normalized()
	if strings.TrimSpace(next.Password) == "" {
		next.Password = prev.Password
	}
	next.HasPassword = false
	if err := next.Validate(); err != nil {
		return Config{}, err
	}
	if s.Store != nil {
		if err := s.Store.PutSetting(ctx, SettingKey, next); err != nil {
			return Config{}, err
		}
	}
	s.clientMu.Lock()
	s.client = nil
	s.clientKey = ""
	s.clientMu.Unlock()
	return next.Masked(), nil
}

func (s *Service) clientFor(cfg Config) (*Client, error) {
	cfg = cfg.Normalized()
	if cfg.URL == "" {
		return nil, fmt.Errorf("尚未配置 qBittorrent WebUI 地址")
	}
	key := cfg.URL + "\x00" + cfg.Username + "\x00" + cfg.Password
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	if s.client != nil && s.clientKey == key {
		return s.client, nil
	}
	c := NewClient(cfg.URL, cfg.Username, cfg.Password, s.Transport)
	s.client = c
	s.clientKey = key
	return c, nil
}

func (s *Service) TestConnection(ctx context.Context, override *Config) HealthResult {
	cfg := s.GetConfig(ctx)
	if override != nil {
		merged := override.Normalized()
		if strings.TrimSpace(merged.Password) == "" {
			merged.Password = cfg.Password
		}
		cfg = merged
	}
	res := HealthResult{
		Tag:      cfg.Tag,
		Category: cfg.Category,
		LocalDir: cfg.LocalDownloadDir,
	}
	if info, err := os.Stat(cfg.LocalDownloadDir); err != nil {
		res.LocalDirOK = false
		res.LocalDirMessage = "本机挂载目录不可访问：" + err.Error()
	} else if !info.IsDir() {
		res.LocalDirOK = false
		res.LocalDirMessage = "本机挂载路径不是目录"
	} else {
		res.LocalDirOK = true
		res.LocalDirMessage = "本机只读挂载目录可访问"
	}
	if err := cfg.Validate(); err != nil {
		res.Error = err.Error()
		return res
	}
	if cfg.URL == "" {
		res.Error = "请填写 qBittorrent WebUI 地址"
		return res
	}
	c := NewClient(cfg.URL, cfg.Username, cfg.Password, s.Transport)
	ver, err := c.Version(ctx)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	_ = c.EnsureTagAndCategory(ctx, cfg.Tag, cfg.Category)
	torrents, _ := c.ListTorrents(ctx, cfg.Tag)
	res.OK = true
	res.Version = ver
	res.ActiveTorrents = len(torrents)
	return res
}

func (s *Service) defaultTargetCID(ctx context.Context, targetCID string) string {
	targetCID = strings.TrimSpace(targetCID)
	if targetCID != "" {
		return targetCID
	}
	if s.Jobs != nil {
		return strings.TrimSpace(s.Jobs.Directories(ctx).InboxCID)
	}
	return ""
}

func ExtractMagnetHash(raw string) string {
	m := btihRE.FindStringSubmatch(raw)
	if len(m) < 2 {
		return ""
	}
	tok := strings.TrimSpace(m[1])
	if len(tok) == 40 {
		if _, err := hex.DecodeString(tok); err == nil {
			return strings.ToLower(tok)
		}
	}
	if len(tok) == 32 {
		b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(tok))
		if err == nil && len(b) == 20 {
			return strings.ToLower(hex.EncodeToString(b))
		}
	}
	return ""
}

func (s *Service) SubmitMagnet(ctx context.Context, title, magnet, infoHash, source, subID, targetCID string) (*store.QBTask, error) {
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled {
		return nil, fmt.Errorf("qBittorrent 协作下载尚未启用，请先在 qB 下载页启用并保存配置")
	}
	magnet = strings.TrimSpace(magnet)
	if magnet == "" {
		return nil, fmt.Errorf("磁力或下载链接不能为空")
	}
	hash := strings.ToLower(strings.TrimSpace(infoHash))
	if len(hash) != 40 {
		hash = ExtractMagnetHash(magnet)
	}
	if hash == "" {
		sum := sha1.Sum([]byte(magnet))
		hash = hex.EncodeToString(sum[:])
	}
	c, err := s.clientFor(cfg)
	if err != nil {
		return nil, err
	}
	_ = c.EnsureTagAndCategory(ctx, cfg.Tag, cfg.Category)
	if err := c.AddTorrentURL(ctx, magnet, cfg.Tag, cfg.Category, ""); err != nil {
		return nil, err
	}
	if len(hash) == 40 {
		_ = c.AddTags(ctx, []string{hash}, cfg.Tag)
	}
	return s.recordSubmittedTask(ctx, cfg, hash, title, source, subID, targetCID, 0)
}

func (s *Service) SubmitTorrentBytes(ctx context.Context, title, filename string, data []byte, infoHash string, sizeBytes int64, source, subID, targetCID string) (*store.QBTask, error) {
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled {
		return nil, fmt.Errorf("qBittorrent 协作下载尚未启用，请先在 qB 下载页启用并保存配置")
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("种子文件内容为空")
	}
	hash := strings.ToLower(strings.TrimSpace(infoHash))
	if len(hash) != 40 {
		sum := sha1.Sum(data)
		hash = hex.EncodeToString(sum[:])
	}
	c, err := s.clientFor(cfg)
	if err != nil {
		return nil, err
	}
	_ = c.EnsureTagAndCategory(ctx, cfg.Tag, cfg.Category)
	if err := c.AddTorrentFile(ctx, filename, data, cfg.Tag, cfg.Category, ""); err != nil {
		return nil, err
	}
	_ = c.AddTags(ctx, []string{hash}, cfg.Tag)
	return s.recordSubmittedTask(ctx, cfg, hash, title, source, subID, targetCID, sizeBytes)
}

func (s *Service) recordSubmittedTask(ctx context.Context, cfg Config, hash, title, source, subID, targetCID string, sizeBytes int64) (*store.QBTask, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = hash
	}
	if strings.TrimSpace(source) == "" {
		source = "manual"
	}
	t := &store.QBTask{
		Hash:           strings.ToLower(strings.TrimSpace(hash)),
		Title:          title,
		Source:         source,
		SubscriptionID: strings.TrimSpace(subID),
		Tag:            cfg.Tag,
		Category:       cfg.Category,
		TargetCID:      s.defaultTargetCID(ctx, targetCID),
		SizeBytes:      sizeBytes,
		QBState:        "queuedDL",
		Status:         "downloading",
	}
	if s.Store != nil {
		if existing, err := s.Store.GetQBTask(ctx, t.Hash); err == nil && existing != nil {
			t.CreatedAt = existing.CreatedAt
			if existing.Status == "uploading" || existing.Status == "uploaded" {
				// Preserve already-progressed upload state if re-submitted.
				t.Status = existing.Status
				t.UploadTaskIDs = existing.UploadTaskIDs
				t.UploadedFiles = existing.UploadedFiles
				t.TotalFiles = existing.TotalFiles
				t.CompletedAt = existing.CompletedAt
				t.UploadedAt = existing.UploadedAt
				t.CleanupAt = existing.CleanupAt
			}
		}
		if err := s.Store.PutQBTask(ctx, t); err != nil {
			return nil, err
		}
		s.Store.Audit(ctx, "qbittorrent", fmt.Sprintf("已提交至 qBittorrent（标签 %s）：%s", cfg.Tag, title))
	}
	return t, nil
}

func (s *Service) ListTasks(ctx context.Context, status string, limit int) ([]store.QBTask, TaskCounts, error) {
	var counts TaskCounts
	if s.Store == nil {
		return []store.QBTask{}, counts, nil
	}
	all, err := s.Store.ListQBTasks(ctx, "all", 500)
	if err != nil {
		return nil, counts, err
	}
	counts.All = len(all)
	status = strings.ToLower(strings.TrimSpace(status))
	if status == "" {
		status = "all"
	}
	filtered := make([]store.QBTask, 0, len(all))
	for _, t := range all {
		switch t.Status {
		case "downloading":
			counts.Downloading++
		case "uploading":
			counts.Uploading++
		case "uploaded":
			counts.Uploaded++
		case "cleaned":
			counts.Cleaned++
		case "failed":
			counts.Failed++
		}
		if status == "all" || t.Status == status {
			filtered = append(filtered, t)
		}
	}
	if limit > 0 && len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, counts, nil
}

func (s *Service) Sync(ctx context.Context) (SyncSummary, error) {
	var sum SyncSummary
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled || cfg.URL == "" {
		return sum, nil
	}
	if !s.syncMu.TryLock() {
		return sum, nil
	}
	var events []taskNotice
	defer func() {
		s.syncMu.Unlock()
		s.sendNotices(ctx, events)
		// Some uploads (including deduplicated ones) may already have
		// finished before the complete manifest was published.
		if s.Jobs != nil && (sum.Enqueued > 0 || sum.Uploaded > 0) {
			s.Jobs.WakeQBIngestNotices()
		}
	}()

	c, err := s.clientFor(cfg)
	if err != nil {
		return sum, err
	}
	torrents, err := c.ListTorrents(ctx, cfg.Tag)
	if err != nil {
		return sum, err
	}
	liveByHash := make(map[string]TorrentInfo, len(torrents))
	for _, qt := range torrents {
		if qt.Hash != "" {
			liveByHash[qt.Hash] = qt
		}
	}

	// 1. Auto-adopt any torrent in qB carrying our tag that is not tracked yet.
	if s.Store != nil {
		for h, qt := range liveByHash {
			if _, err := s.Store.GetQBTask(ctx, h); err == nil {
				continue
			}
			adopted := &store.QBTask{
				Hash:       h,
				Title:      strings.TrimSpace(qt.Name),
				Source:     "qb_tag",
				Tag:        cfg.Tag,
				Category:   qt.Category,
				RemotePath: torrentRemotePath(qt),
				TargetCID:  s.defaultTargetCID(ctx, ""),
				SizeBytes:  torrentSize(qt),
				Progress:   qt.Progress * 100,
				QBState:    qt.State,
				DlSpeed:    qt.DlSpeed,
				UpSpeed:    qt.UpSpeed,
				Ratio:      qt.Ratio,
				Status:     "downloading",
			}
			if adopted.Title == "" {
				adopted.Title = h
			}
			if err := s.Store.PutQBTask(ctx, adopted); err == nil {
				sum.Adopted++
			}
		}
	}

	if s.Store == nil {
		return sum, nil
	}
	tasks, err := s.Store.ListQBTasks(ctx, "all", 500)
	if err != nil {
		return sum, err
	}
	now := s.now()

	for i := range tasks {
		if ctx.Err() != nil {
			break
		}
		t := &tasks[i]
		if t.Status == "cleaned" {
			continue
		}
		sum.Checked++
		prev := *t
		qt, live := liveByHash[t.Hash]
		changed := false

		if live {
			if strings.TrimSpace(qt.Name) != "" && (t.Title == "" || t.Title == t.Hash) {
				t.Title = strings.TrimSpace(qt.Name)
				changed = true
			}
			if sz := torrentSize(qt); sz > 0 && sz != t.SizeBytes {
				t.SizeBytes = sz
				changed = true
			}
			if rp := torrentRemotePath(qt); rp != "" && rp != t.RemotePath {
				t.RemotePath = rp
				changed = true
			}
			newProg := qt.Progress * 100
			if newProg < 0 {
				newProg = 0
			}
			if newProg > 100 {
				newProg = 100
			}
			if newProg != t.Progress || qt.State != t.QBState || qt.DlSpeed != t.DlSpeed || qt.UpSpeed != t.UpSpeed || qt.Ratio != t.Ratio {
				t.Progress = newProg
				t.QBState = qt.State
				t.DlSpeed = qt.DlSpeed
				t.UpSpeed = qt.UpSpeed
				t.Ratio = qt.Ratio
				changed = true
			}
		}

		// 2. If qB finished downloading -> map SMB path, hash media files, enqueue 115 upload.
		if live && isTorrentCompleted(qt) {
			if t.CompletedAt == nil {
				doneAt := now
				if qt.CompletionOn > 0 {
					doneAt = time.Unix(qt.CompletionOn, 0).UTC()
				}
				t.CompletedAt = &doneAt
				changed = true
			}
			if t.Status == "downloading" && cfg.AutoUpload {
				if err := s.enqueueTorrentUpload(ctx, cfg, t, qt); err != nil {
					t.Status = "failed"
					t.Error = err.Error()
					sum.Failed++
					changed = true
				} else {
					sum.Enqueued++
					changed = true
				}
			}
		}

		// 3. Reconcile upload_tasks progress for tasks currently uploading to 115.
		if t.Status == "uploading" {
			completedCnt, failedErr, totalCnt := s.inspectUploadTasks(ctx, t.UploadTaskIDs)
			if completedCnt != t.UploadedFiles || totalCnt != t.TotalFiles {
				t.UploadedFiles = completedCnt
				t.TotalFiles = totalCnt
				changed = true
			}
			if failedErr != "" && failedErr != t.Error {
				t.Error = failedErr
				changed = true
			}
			if totalCnt > 0 && completedCnt == totalCnt {
				t.Status = "uploaded"
				t.Error = ""
				uAt := now
				t.UploadedAt = &uAt
				if cfg.CleanupAfterHours > 0 {
					base := now
					if t.CompletedAt != nil {
						base = *t.CompletedAt
					}
					cAt := base.Add(time.Duration(cfg.CleanupAfterHours) * time.Hour)
					t.CleanupAt = &cAt
				}
				sum.Uploaded++
				changed = true
				s.Store.Audit(ctx, "qbittorrent", fmt.Sprintf("qB 资源已全部上传 115（共 %d 个视频，已进入自动整理）：%s", totalCnt, t.Title))
			}
		}

		// 4. Auto-cleanup ONLY after ALL uploads succeeded AND cleanup_after_hours elapsed (default 72h = 3 days).
		if t.Status == "uploaded" {
			if cfg.CleanupAfterHours > 0 && t.CleanupAt == nil {
				base := now
				if t.CompletedAt != nil {
					base = *t.CompletedAt
				} else if t.UploadedAt != nil {
					base = *t.UploadedAt
				}
				cAt := base.Add(time.Duration(cfg.CleanupAfterHours) * time.Hour)
				t.CleanupAt = &cAt
				changed = true
			}
			if !live {
				// Already removed from qB manually by user.
				t.Status = "cleaned"
				t.QBState = "deleted"
				cNow := now
				t.CleanedAt = &cNow
				changed = true
			} else if cfg.CleanupAfterHours > 0 && t.CleanupAt != nil && !now.Before(*t.CleanupAt) {
				// Final safety check: only delete if the torrent still carries our tag.
				if qt.HasTag(cfg.Tag) {
					if delErr := c.DeleteTorrents(ctx, []string{t.Hash}, true); delErr != nil {
						t.Error = "到期自动清理失败：" + delErr.Error()
						sum.Failed++
						changed = true
					} else {
						t.Status = "cleaned"
						t.QBState = "deleted"
						t.Error = ""
						cNow := now
						t.CleanedAt = &cNow
						sum.Cleaned++
						changed = true
						s.Store.Audit(ctx, "qbittorrent", fmt.Sprintf("qB 任务保种满 %d 小时，已自动删除种子及目录文件：%s", cfg.CleanupAfterHours, t.Title))
					}
				}
			}
		}

		if changed {
			if err := s.Store.PutQBTask(ctx, t); err != nil {
				return sum, err
			}
			if s.Alert != nil {
				events = append(events, taskNotices(prev, *t)...)
			}
		}
	}
	return sum, nil
}

func (s *Service) enqueueTorrentUpload(ctx context.Context, cfg Config, t *store.QBTask, qt TorrentInfo) error {
	if s.Upload == nil {
		return fmt.Errorf("115 上传服务未初始化")
	}
	remotePath := torrentRemotePath(qt)
	if remotePath == "" {
		return fmt.Errorf("qBittorrent 未返回种子保存路径")
	}
	localPath, err := MapRemotePath(remotePath, cfg.RemoteDownloadDir, cfg.LocalDownloadDir)
	if err != nil {
		return err
	}
	files, err := collectMediaFiles(localPath)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("在挂载目录 %s 未找到可上传的视频文件", localPath)
	}
	targetCID := s.defaultTargetCID(ctx, t.TargetCID)
	if targetCID == "" {
		return fmt.Errorf("115 接收目录（InboxCID）尚未配置，无法自动上传")
	}

	taskIDs := make([]string, 0, len(files))
	for _, fp := range files {
		info, statErr := os.Stat(fp)
		if statErr != nil {
			return fmt.Errorf("读取挂载文件失败 %s: %w", filepath.Base(fp), statErr)
		}
		sha1Hex, preHex, hashErr := hashLocalFile(ctx, fp)
		if hashErr != nil {
			return fmt.Errorf("计算文件 SHA1 失败 %s: %w", filepath.Base(fp), hashErr)
		}
		ut, enqErr := s.Upload.EnqueueCompletedFile(ctx, fp, info.Name(), info.Size(), sha1Hex, preHex, targetCID, "")
		if enqErr != nil {
			return fmt.Errorf("加入 115 上传队列失败 %s: %w", info.Name(), enqErr)
		}
		track := s.Store.TrackQBIngestUpload
		if len(files) == 1 {
			track = s.Store.TrackQBSingleUpload
		}
		if err := track(ctx, t.Hash, ut.ID); err != nil {
			return fmt.Errorf("登记 qB 入库批次失败: %w", err)
		}
		if ut.Status != "completed" {
			s.Upload.Enqueue(ut.ID)
		}
		taskIDs = append(taskIDs, ut.ID)
	}
	t.RemotePath = remotePath
	t.LocalPath = localPath
	t.TargetCID = targetCID
	t.UploadTaskIDs = taskIDs
	t.TotalFiles = len(taskIDs)
	t.Status = "uploading"
	t.Error = ""
	s.Store.Audit(ctx, "qbittorrent", fmt.Sprintf("qB 下载完成，已加入 115 自动上传队列（%d 个视频）：%s", len(taskIDs), t.Title))
	return nil
}

func (s *Service) inspectUploadTasks(ctx context.Context, ids []string) (completed int, failedErr string, total int) {
	total = len(ids)
	for _, id := range ids {
		ut, err := s.Store.GetUploadTask(ctx, id)
		if err != nil {
			continue
		}
		if ut.Status == "completed" {
			completed++
		} else if (ut.Status == "retry" || ut.Status == "failed") && ut.Error != "" && failedErr == "" {
			failedErr = ut.Error
		}
	}
	return completed, failedErr, total
}

func (s *Service) RetryUpload(ctx context.Context, hash string) (*store.QBTask, error) {
	if s.Store == nil {
		return nil, fmt.Errorf("数据库未就绪")
	}
	t, err := s.Store.GetQBTask(ctx, hash)
	if err != nil {
		return nil, fmt.Errorf("未找到对应的 qB 任务")
	}
	// If upload tasks already exist, re-enqueue any non-completed ones.
	if len(t.UploadTaskIDs) > 0 && s.Upload != nil {
		retried := 0
		for _, id := range t.UploadTaskIDs {
			ut, gErr := s.Store.GetUploadTask(ctx, id)
			if gErr != nil || ut.Status == "completed" {
				continue
			}
			ut.Status, ut.Error = "queued", ""
			if err := s.Store.UpdateUploadTask(ctx, ut); err == nil {
				s.Upload.Enqueue(ut.ID)
				retried++
			}
		}
		if retried > 0 {
			t.Status = "uploading"
			t.Error = ""
			_ = s.Store.PutQBTask(ctx, t)
			return t, nil
		}
	}
	// Otherwise reset to downloading so Sync re-scans SMB files & enqueues uploads.
	t.Status = "downloading"
	t.Error = ""
	if err := s.Store.PutQBTask(ctx, t); err != nil {
		return nil, err
	}
	_, _ = s.Sync(ctx)
	updated, err := s.Store.GetQBTask(ctx, hash)
	if err != nil {
		return t, nil
	}
	return updated, nil
}

func (s *Service) DeleteTask(ctx context.Context, hash string, deleteFiles bool, removeRecord bool) error {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if hash == "" {
		return fmt.Errorf("缺少种子 Hash")
	}
	cfg := s.GetConfig(ctx)
	if cfg.URL != "" {
		if c, err := s.clientFor(cfg); err == nil {
			if err := c.DeleteTorrents(ctx, []string{hash}, deleteFiles); err != nil {
				return err
			}
		}
	}
	if s.Store == nil {
		return nil
	}
	if removeRecord {
		return s.Store.DeleteQBTask(ctx, hash)
	}
	if t, err := s.Store.GetQBTask(ctx, hash); err == nil && t != nil {
		now := s.now()
		t.Status = "cleaned"
		t.QBState = "deleted"
		t.CleanedAt = &now
		t.Error = ""
		_ = s.Store.PutQBTask(ctx, t)
		s.Store.Audit(ctx, "qbittorrent", fmt.Sprintf("手动清理 qB 任务（delete_files=%v）：%s", deleteFiles, t.Title))
	}
	return nil
}

func torrentRemotePath(qt TorrentInfo) string {
	if p := strings.TrimSpace(qt.ContentPath); p != "" {
		return p
	}
	if strings.TrimSpace(qt.SavePath) != "" && strings.TrimSpace(qt.Name) != "" {
		return strings.TrimRight(qt.SavePath, "/") + "/" + strings.TrimLeft(qt.Name, "/")
	}
	return strings.TrimSpace(qt.SavePath)
}

func torrentSize(qt TorrentInfo) int64 {
	if qt.TotalSize > 0 {
		return qt.TotalSize
	}
	return qt.Size
}

func isTorrentCompleted(qt TorrentInfo) bool {
	st := strings.ToLower(strings.TrimSpace(qt.State))
	if incompleteQBStates[st] {
		return false
	}
	if qt.Progress >= 0.9999 {
		return true
	}
	return qt.AmountLeft == 0 && torrentSize(qt) > 0
}

func MapRemotePath(remotePath, remoteRoot, localRoot string) (string, error) {
	rp := strings.TrimRight(filepath.ToSlash(strings.TrimSpace(remotePath)), "/")
	rr := strings.TrimRight(filepath.ToSlash(strings.TrimSpace(remoteRoot)), "/")
	lr := filepath.Clean(strings.TrimSpace(localRoot))
	if rp == "" || rr == "" || lr == "" {
		return "", fmt.Errorf("qB 目录映射配置不完整")
	}
	if rp != rr && !strings.HasPrefix(rp, rr+"/") {
		return "", fmt.Errorf("种子保存路径 %s 不在配置的远程下载目录 %s 下", rp, rr)
	}
	rel := strings.TrimPrefix(rp, rr)
	rel = strings.TrimLeft(rel, "/")
	joined := filepath.Clean(filepath.Join(lr, filepath.FromSlash(rel)))
	if joined != lr && !strings.HasPrefix(joined, lr+string(filepath.Separator)) {
		return "", fmt.Errorf("映射后的路径越界：%s", joined)
	}
	return joined, nil
}

func collectMediaFiles(localPath string) ([]string, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return nil, fmt.Errorf("挂载目录中未找到文件 %s: %w", localPath, err)
	}
	type candidate struct {
		path string
		size int64
	}
	cands := []candidate{}
	addIfVideo := func(p string, fi os.FileInfo) {
		if fi == nil || fi.IsDir() || fi.Size() <= 0 {
			return
		}
		base := fi.Name()
		lower := strings.ToLower(base)
		if strings.HasPrefix(base, ".") || strings.HasSuffix(lower, ".!qb") || strings.HasSuffix(lower, ".part") || strings.HasSuffix(lower, ".tmp") {
			return
		}
		ext := strings.ToLower(filepath.Ext(base))
		if !mediaVideoExt[ext] {
			return
		}
		cands = append(cands, candidate{path: p, size: fi.Size()})
	}

	if !info.IsDir() {
		addIfVideo(localPath, info)
	} else {
		err = filepath.Walk(localPath, func(p string, fi os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if fi.IsDir() {
				name := strings.ToLower(fi.Name())
				if p != localPath && (strings.HasPrefix(fi.Name(), ".") || name == "incomplete" || name == "@eadir" || name == "sample" || name == "samples") {
					return filepath.SkipDir
				}
				return nil
			}
			addIfVideo(p, fi)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	hasMainVideo := false
	for _, c := range cands {
		if c.size >= 150<<20 {
			hasMainVideo = true
			break
		}
	}
	out := make([]string, 0, len(cands))
	for _, c := range cands {
		if hasMainVideo && c.size < 100<<20 {
			lower := strings.ToLower(filepath.Base(c.path))
			if strings.Contains(lower, "sample") || strings.Contains(lower, "trailer") {
				continue
			}
		}
		out = append(out, c.path)
	}
	sort.Strings(out)
	return out, nil
}

func hashLocalFile(ctx context.Context, path string) (sha1Hex, preHex string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()

	full := sha1.New()
	pre := sha1.New()
	const preLimit = 128 * 1024
	var preWritten int64
	buf := make([]byte, 256*1024)
	for {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		n, rErr := f.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			_, _ = full.Write(chunk)
			if preWritten < preLimit {
				need := preLimit - preWritten
				if int64(len(chunk)) < need {
					need = int64(len(chunk))
				}
				_, _ = pre.Write(chunk[:need])
				preWritten += need
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return "", "", rErr
		}
	}
	return strings.ToUpper(hex.EncodeToString(full.Sum(nil))), strings.ToUpper(hex.EncodeToString(pre.Sum(nil))), nil
}
