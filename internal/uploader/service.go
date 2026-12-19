package uploader

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

type Config struct {
	Enabled       bool   `json:"enabled"`
	LocalDir      string `json:"local_dir"`
	TargetCID     string `json:"target_cid"`
	Channel       string `json:"channel"` // auto, open_oauth, cookie
	ScanInterval  int    `json:"scan_interval_seconds"`
	StableSeconds int    `json:"stable_seconds"`
}

type Service struct {
	Store         *store.Store
	Pan           pan115.Provider
	Cfg           Config
	queue         chan string
	queueOverflow bool
	reloadScan    chan struct{}
	reloadWatch   chan struct{}
	once          sync.Once
	mu            sync.Mutex
	cfgMu         sync.RWMutex
	oauthMu       sync.Mutex
	transfers     sync.Map // upload ID -> *transferMeter, only while the provider is running
	seen          map[string]fileState
	OnUploaded    func(context.Context, *pan115.UploadResult, string) error
	OnFailure     func(context.Context, store.UploadTask)
	OpenHTTP      *http.Client
}

func (s *Service) Config() Config { s.cfgMu.RLock(); defer s.cfgMu.RUnlock(); return s.Cfg }
func (s *Service) Configure(cfg Config) {
	if cfg.ScanInterval < 1 {
		cfg.ScanInterval = 30
	}
	if cfg.StableSeconds < 1 {
		cfg.StableSeconds = 30
	}
	s.cfgMu.Lock()
	s.Cfg = cfg
	s.cfgMu.Unlock()
	if s.reloadScan != nil {
		select {
		case s.reloadScan <- struct{}{}:
		default:
		}
	}
	if s.reloadWatch != nil {
		select {
		case s.reloadWatch <- struct{}{}:
		default:
		}
	}
}

type fileState struct {
	size      int64
	mod       time.Time
	stable    int
	prepared  bool
	targetCID string
}

func New(st *store.Store, pan pan115.Provider, cfg Config) *Service {
	if cfg.ScanInterval < 1 {
		cfg.ScanInterval = 30
	}
	if cfg.StableSeconds < 1 {
		cfg.StableSeconds = 30
	}
	return &Service{
		Store:       st,
		Pan:         pan,
		Cfg:         cfg,
		queue:       make(chan string, 256),
		reloadScan:  make(chan struct{}, 1),
		reloadWatch: make(chan struct{}, 1),
		seen:        map[string]fileState{},
	}
}

func (s *Service) Start(ctx context.Context) {
	s.once.Do(func() {
		if tasks, err := s.Store.QueuedUploadTasks(ctx); err == nil {
			for _, task := range tasks {
				s.enqueue(task.ID)
			}
		}
		go s.worker(ctx)
		go s.scanLoop(ctx)
		go s.watchLoop(ctx)
	})
}

func (s *Service) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-s.queue:
			if err := s.run(ctx, id); err != nil {
				slog.Error("upload task failed", "task", id, "error", err)
			}
		}
	}
}

func (s *Service) enqueue(id string) {
	select {
	case s.queue <- id:
	default:
		s.mu.Lock()
		s.queueOverflow = true
		s.mu.Unlock()
		slog.Warn("upload queue is full; will refill on next scan", "task", id)
	}
}
func (s *Service) Enqueue(id string) { s.enqueue(id) }

func (s *Service) refillOverflow(ctx context.Context) {
	s.mu.Lock()
	overflow := s.queueOverflow
	s.queueOverflow = false
	s.mu.Unlock()
	if !overflow {
		return
	}
	tasks, err := s.Store.QueuedUploadTasks(ctx)
	if err != nil {
		s.mu.Lock()
		s.queueOverflow = true
		s.mu.Unlock()
		return
	}
	for _, task := range tasks {
		if task.Status == "queued" {
			s.enqueue(task.ID)
		}
	}
}

func (s *Service) scanLoop(ctx context.Context) {
	interval := time.Duration(s.Config().ScanInterval) * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	_ = s.scan(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.reloadScan:
			next := time.Duration(s.Config().ScanInterval) * time.Second
			if next != interval {
				ticker.Reset(next)
				interval = next
			}
			_ = s.scan(ctx)
		case <-ticker.C:
			s.refillOverflow(ctx)
			_ = s.scan(ctx)
		}
	}
}

// watchLoop is an event accelerator; the periodic scan remains the recovery
// mechanism for missed events and for files created while the service is down.
func (s *Service) watchLoop(ctx context.Context) {
	for {
		cfg := s.Config()
		if !cfg.Enabled || strings.TrimSpace(cfg.LocalDir) == "" {
			select {
			case <-ctx.Done():
				return
			case <-s.reloadWatch:
				continue
			}
		}
		if stop := s.watchDir(ctx, cfg.LocalDir); stop {
			return
		}
	}
}

func (s *Service) watchDir(ctx context.Context, dir string) bool {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		slog.Warn("upload watcher unavailable", "error", err)
		select {
		case <-ctx.Done():
			return true
		case <-s.reloadWatch:
			return false
		case <-time.After(30 * time.Second):
			return false
		}
	}
	defer w.Close()
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info.IsDir() {
			_ = w.Add(path)
		}
		return nil
	})
	for {
		select {
		case <-ctx.Done():
			return true
		case <-s.reloadWatch:
			return false
		case event, ok := <-w.Events:
			if !ok {
				return false
			}
			if event.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename) != 0 {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					_ = w.Add(event.Name)
				}
				_ = s.scan(ctx)
			}
		case err, ok := <-w.Errors:
			if ok && err != nil {
				slog.Warn("upload watcher error", "error", err)
			}
		}
	}
}

func (s *Service) scan(ctx context.Context) error {
	cfg := s.Config()
	if !cfg.Enabled || strings.TrimSpace(cfg.LocalDir) == "" || strings.TrimSpace(cfg.TargetCID) == "" {
		return nil
	}
	present := map[string]bool{}
	walkErr := filepath.Walk(cfg.LocalDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if info.IsDir() || ignored(path) {
			return nil
		}
		present[path] = true
		s.mu.Lock()
		prev, ok := s.seen[path]
		state := fileState{size: info.Size(), mod: info.ModTime(), targetCID: cfg.TargetCID}
		if ok && prev.size == state.size && prev.mod.Equal(state.mod) {
			state.stable = prev.stable + 1
			if prev.prepared && prev.targetCID == cfg.TargetCID {
				state.prepared = true
			}
		}
		s.seen[path] = state
		s.mu.Unlock()
		if state.prepared {
			return nil
		}
		if state.stable == 0 || time.Since(info.ModTime()) < time.Duration(cfg.StableSeconds)*time.Second {
			return nil
		}
		task, err := s.prepare(ctx, path, info, cfg)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				slog.Warn("upload scan failed", "path", path, "error", err)
			}
			return nil
		}
		s.mu.Lock()
		if cur, exists := s.seen[path]; exists && cur.size == state.size && cur.mod.Equal(state.mod) && cur.targetCID == cfg.TargetCID {
			cur.prepared = true
			s.seen[path] = cur
		}
		s.mu.Unlock()
		if task != nil && task.Status == "queued" {
			s.enqueue(task.ID)
		}
		return nil
	})
	s.mu.Lock()
	for path := range s.seen {
		if !present[path] {
			delete(s.seen, path)
		}
	}
	s.mu.Unlock()
	return walkErr
}

func ignored(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".part" || ext == ".tmp" || ext == ".crdownload" || ext == ".download" || ext == ".!qb" || strings.HasPrefix(filepath.Base(path), ".")
}

func (s *Service) prepare(ctx context.Context, path string, info os.FileInfo, cfg Config) (*store.UploadTask, error) {
	h, err := hashFile(path)
	if err != nil {
		return nil, err
	}
	return s.EnqueueCompletedFile(ctx, path, info.Name(), info.Size(), h.sha1, h.pre, cfg.TargetCID, cfg.Channel)
}

// EnqueueCompletedFile registers a file that is already complete on disk. It
// is used by the browser upload finalizer and by the directory scanner. The
// supplied digests avoid another full read for resumable browser uploads.
func (s *Service) EnqueueCompletedFile(ctx context.Context, path, filename string, size int64, digest, preDigest, targetCID, channel string) (*store.UploadTask, error) {
	if targetCID == "" {
		return nil, errors.New("upload target directory is not configured")
	}
	if channel == "" {
		channel = "auto"
	}
	if existing, err := s.Store.FindUploadTaskByDigest(ctx, targetCID, digest, size); err == nil {
		if _, statErr := os.Stat(existing.LocalPath); errors.Is(statErr, os.ErrNotExist) {
			if err := s.Store.RebindUploadTask(ctx, existing.ID, path, filename, preDigest); err != nil {
				return nil, err
			}
			existing.LocalPath = path
			existing.Filename = filename
			existing.PreSHA1 = preDigest
		}
		return existing, nil
	} else if !store.IsMissingSetting(err) && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if existing, err := s.Store.FindUploadTask(ctx, path, targetCID, digest, size); err == nil {
		if existing.Status == "completed" || existing.Status == "uploading" {
			return existing, nil
		}
		return existing, nil
	} else if !store.IsMissingSetting(err) && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	idBytes := sha256.Sum256([]byte(path + "\x00" + targetCID + "\x00" + digest))
	task := &store.UploadTask{ID: hex.EncodeToString(idBytes[:12]), LocalPath: path, TargetCID: targetCID, Filename: filename, Size: size, SHA1: digest, PreSHA1: preDigest, Channel: channel, Status: "queued"}
	if err := s.Store.CreateUploadTask(ctx, task); err != nil {
		return nil, err
	}
	s.Store.Audit(ctx, "upload", "本地文件已加入上传队列："+filepath.Base(path))
	return task, nil
}

type fileHash struct{ sha1, pre string }

func hashFile(path string) (fileHash, error) {
	f, err := os.Open(path)
	if err != nil {
		return fileHash{}, err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return fileHash{}, err
	}
	if _, err := f.Seek(0, 0); err != nil {
		return fileHash{}, err
	}
	buf := make([]byte, 128*1024)
	n, readErr := io.ReadFull(f, buf)
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return fileHash{}, readErr
	}
	p := sha1.Sum(buf[:n])
	return fileHash{sha1: strings.ToUpper(hex.EncodeToString(h.Sum(nil))), pre: strings.ToUpper(hex.EncodeToString(p[:]))}, nil
}

func (s *Service) run(ctx context.Context, id string) error {
	task, err := s.Store.GetUploadTask(ctx, id)
	if err != nil {
		return err
	}
	if task.Status == "completed" {
		return nil
	}
	wasRetry := task.Status == "retry"
	recordFailure := func(message string) {
		task.Status, task.Error = "retry", message
		if err := s.Store.UpdateUploadTask(ctx, task); err == nil && !wasRetry && ctx.Err() == nil && s.OnFailure != nil {
			s.OnFailure(ctx, *task)
		}
	}
	// An earlier attempt can have a valid 115 receipt even when the local STRM
	// write failed. Resume only the registration step on restart or manual retry.
	resume := task.RemoteID != "" && task.FinishedAt != nil
	task.Status, task.Error = "uploading", ""
	if !resume {
		task.Attempts++
	}
	if err := s.Store.UpdateUploadTask(ctx, task); err != nil {
		return err
	}
	result := &pan115.UploadResult{RemoteID: task.RemoteID, PickCode: task.PickCode, SHA1: task.SHA1, Size: task.Size, Rapid: task.Rapid}
	if !resume {
		result, task.Channel, err = s.upload(ctx, task)
		if err != nil {
			recordFailure(err.Error())
			return err
		}
		now := time.Now().UTC()
		task.RemoteID, task.PickCode, task.Rapid, task.FinishedAt = result.RemoteID, result.PickCode, result.Rapid, &now
		// Persist the receipt before invoking the callback. Other workers should
		// see "completed" only after local registration has succeeded.
		if err := s.Store.UpdateUploadTask(ctx, task); err != nil {
			return err
		}
	}
	if s.OnUploaded != nil {
		if err := s.OnUploaded(ctx, result, task.Filename); err != nil {
			recordFailure("上传已完成但本地映射失败: " + err.Error())
			return err
		}
	}
	task.Status = "completed"
	if err := s.Store.UpdateUploadTask(ctx, task); err != nil {
		return err
	}
	if resume {
		s.Store.Audit(ctx, "upload", "已复用 115 上传记录，完成本地登记："+task.Filename)
	} else {
		s.Store.Audit(ctx, "upload", fmt.Sprintf("上传完成：%s（通道 %s，%s）", task.Filename, task.Channel, rapidLabel(result.Rapid)))
	}
	return nil
}

func rapidLabel(v bool) string {
	if v {
		return "秒传"
	}
	return "普通上传"
}

func (s *Service) upload(ctx context.Context, task *store.UploadTask) (*pan115.UploadResult, string, error) {
	defer s.transfers.Delete(task.ID)
	channel := strings.TrimSpace(task.Channel)
	if channel == "" {
		channel = strings.TrimSpace(s.Config().Channel)
	}
	if channel == "" {
		channel = "auto"
	}
	var open pan115.OpenCredentials
	openUsable := false
	if channel == "auto" || channel == "open_oauth" {
		s.oauthMu.Lock()
		_ = s.Store.GetSetting(ctx, "115_open_oauth", &open)
		openUsable = strings.TrimSpace(open.AccessToken) != ""
		if openUsable && open.RefreshToken != "" && open.ExpiresAt > 0 && time.Until(time.Unix(open.ExpiresAt, 0)) < 2*time.Minute {
			if token, err := (&pan115.OpenAuthClient{HTTP: s.OpenHTTP}).Refresh(ctx, open.ClientID, open.RefreshToken); err == nil {
				open.AccessToken = token.AccessToken
				if strings.TrimSpace(token.RefreshToken) != "" {
					open.RefreshToken = token.RefreshToken
				}
				if token.ExpiresIn > 0 {
					open.ExpiresAt = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second).Unix()
				}
				if putErr := s.Store.PutSetting(ctx, "115_open_oauth", open); putErr != nil {
					slog.Warn("Open OAuth token save failed", "error", putErr)
				}
			} else {
				slog.Warn("Open OAuth refresh failed; Cookie channel may be used", "error", err)
				if channel == "auto" && time.Now().Unix() >= open.ExpiresAt {
					openUsable = false
				}
			}
		}
		s.oauthMu.Unlock()
	}
	// Reuse precomputed SHA1/PreSHA1 if file size hasn't changed since enqueue.
	reuseSHA1, reusePreSHA1 := "", ""
	if info, statErr := os.Stat(task.LocalPath); statErr == nil && info.Size() == task.Size {
		reuseSHA1 = task.SHA1
		reusePreSHA1 = task.PreSHA1
	}

	if (channel == "auto" || channel == "open_oauth") && openUsable {
		u := &pan115.OpenUploader{Creds: open, HTTP: s.OpenHTTP}
		if s.Pan != nil {
			u.List = s.Pan.List
		}
		openCtx := s.trackTransfer(ctx, task.ID, "open_oauth")
		result, err := u.UploadWithDigest(openCtx, task.LocalPath, task.TargetCID, task.Filename, reuseSHA1, reusePreSHA1)
		if err == nil {
			return result, "open_oauth", nil
		}
		if channel == "open_oauth" || ctx.Err() != nil {
			return nil, "open_oauth", err
		}
		slog.Warn("Open OAuth upload failed in auto mode; falling back to Cookie channel", "task", task.ID, "error", err)
	}
	ctx = s.trackTransfer(ctx, task.ID, "cookie")
	if du, ok := s.Pan.(pan115.DigestUploader); ok {
		result, err := du.UploadWithDigest(ctx, task.LocalPath, task.TargetCID, task.Filename, reuseSHA1, reusePreSHA1)
		return result, "cookie", err
	}
	u, ok := s.Pan.(pan115.Uploader)
	if !ok {
		return nil, "cookie", fmt.Errorf("当前 115 驱动不支持 Cookie 上传")
	}
	result, err := u.Upload(ctx, task.LocalPath, task.TargetCID, task.Filename)
	return result, "cookie", err
}
