package subtitles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

type Settings struct {
	Auto    bool     `json:"auto"`
	Detect  bool     `json:"detect"`
	UTF8    bool     `json:"utf8"`
	Refresh bool     `json:"refresh"`
	Formats []string `json:"formats"`
}

func Defaults() Settings {
	return Settings{Auto: true, Detect: true, UTF8: true, Formats: []string{"srt", "ass", "ssa", "vtt"}}
}
func (o Settings) Validate() error {
	if len(o.Formats) == 0 {
		return errors.New("请至少选择一种字幕格式")
	}
	for i, f := range o.Formats {
		if !slices.Contains(Defaults().Formats, f) || slices.Contains(o.Formats[:i], f) {
			return errors.New("字幕格式无效或重复")
		}
	}
	return nil
}

type Progress struct {
	Running    bool       `json:"running"`
	Scope      string     `json:"scope"`
	Total      int        `json:"total"`
	Done       int        `json:"done"`
	Written    int        `json:"written"`
	Reused     int        `json:"reused"`
	Failed     int        `json:"failed"`
	Protected  int        `json:"protected"`
	Empty      int        `json:"empty"`
	Message    string     `json:"message"`
	Current    string     `json:"current"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

type Manager struct {
	jobs     *organize.Service
	http     *http.Client
	notify   func(context.Context, []string) error
	mu       sync.Mutex
	pending  map[string]bool
	wake     chan struct{}
	ctx      context.Context
	progress Progress
	cancel   context.CancelFunc
}

func New(jobs *organize.Service, transport http.RoundTripper, notify func(context.Context, []string) error) *Manager {
	return &Manager{jobs: jobs, notify: notify, http: &http.Client{
		Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, pending: map[string]bool{}, wake: make(chan struct{}, 1)}
}

func (s *Manager) Settings(ctx context.Context) (Settings, error) {
	o := Defaults()
	if err := s.jobs.Store.GetSetting(ctx, "subtitles", &o); err != nil && !store.IsMissingSetting(err) {
		return o, err
	}
	return o, o.Validate()
}

func (s *Manager) Save(ctx context.Context, o Settings) error {
	if err := o.Validate(); err != nil {
		return err
	}
	return s.jobs.Store.PutSetting(ctx, "subtitles", o)
}

func (s *Manager) Progress() Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.progress
}

// Called while the organizer owns the library lock. Never block ingestion
// on a cloud download or wait for the worker here.
func (s *Manager) Queue(ids ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		if id != "" {
			s.pending[id] = true
		}
	}
	if len(s.pending) > 0 {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

func (s *Manager) Start(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx != nil {
		return
	}
	s.ctx = ctx
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
			}
			// Coalesce episodes published by the same job.
			select {
			case <-ctx.Done():
				return
			case <-time.After(750 * time.Millisecond):
			}
			s.mu.Lock()
			if len(s.pending) > 0 && !s.progress.Running {
				ids := s.pending
				s.pending = map[string]bool{}
				s.startLocked("auto", ids)
			}
			s.mu.Unlock()
		}
	}()
}

var ErrBusy = errors.New("已有字幕同步任务正在进行")

func (s *Manager) Sync(ctx context.Context, scope, id string) error {
	var ids map[string]bool
	switch scope {
	case "all", "failed", "missing":
		if id != "" {
			return errors.New("批量同步不接受单集参数")
		}
	case "item":
		link, err := s.jobs.Store.MediaLink(ctx, id)
		if err != nil || !active(*link) {
			return errors.New("未找到有效的 STRM 成品")
		}
		ids = map[string]bool{id: true}
	default:
		return errors.New("请选择全库、补缺、失败重试或单项同步")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil || s.ctx.Err() != nil {
		return errors.New("字幕服务未启动")
	}
	if s.progress.Running {
		return ErrBusy
	}
	s.startLocked(scope, ids)
	return nil
}

func (s *Manager) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *Manager) startLocked(scope string, ids map[string]bool) {
	ctx, cancel := context.WithCancel(s.ctx)
	s.cancel = cancel
	s.progress = Progress{Scope: scope, Running: true}
	go func() {
		defer cancel()
		err := s.batch(ctx, scope, ids)
		s.mu.Lock()
		last := &s.progress
		if ctx.Err() != nil {
			last.Message = "任务已停止，已写入的字幕保留"
		} else if err != nil {
			last.Message = err.Error()
		}
		t := time.Now().UTC()
		last.Running = false
		last.FinishedAt = &t
		last.Current = ""
		p := *last
		s.cancel = nil
		if len(s.pending) > 0 {
			select {
			case s.wake <- struct{}{}:
			default:
			}
		}
		s.mu.Unlock()
		if scope != "auto" || p.Total > 0 || err != nil {
			s.jobs.Store.Audit(context.Background(), "organize", fmt.Sprintf("字幕同步 %s，处理 %d，写入 %d，复用 %d，保留 %d，失败 %d。%s", scope, p.Done, p.Written, p.Reused, p.Protected, p.Failed, p.Message))
		}
	}()
}

func active(l store.MediaLink) bool {
	return !l.Unavailable && l.Deleted == "" && l.Suppressed == "" && l.OutputPath != "" && strings.EqualFold(filepath.Ext(l.OutputPath), ".strm")
}

type target struct {
	m        store.MediaEntry
	l        store.MediaLink
	previous store.SubtitleRecord
}

func (s *Manager) targets(ctx context.Context) ([]target, error) {
	st := s.jobs.Store
	links, err := st.ListLinks(ctx)
	if err != nil {
		return nil, err
	}
	videos, err := st.ListMedia(ctx)
	if err != nil {
		return nil, err
	}
	records, err := st.SubtitleRecords(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]store.MediaEntry{}
	for _, m := range videos {
		byID[m.RemoteID] = m
	}
	var out []target
	root := s.jobs.Directories(ctx).STRMPath
	for _, l := range links {
		m, ok := byID[l.RemoteID]
		if !active(l) || !ok || m.Missing > 0 {
			continue
		}
		rel, err := filepath.Rel(root, l.OutputPath)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		r := records[m.RemoteID]
		if r.Output != rel || r.VideoSHA1 != m.SHA1 {
			r = store.SubtitleRecord{RemoteID: m.RemoteID, Output: rel, VideoSHA1: m.SHA1, Status: "pending", Tracks: []store.SubtitleTrack{}}
		}
		out = append(out, target{m, l, r})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].previous.Output < out[j].previous.Output })
	return out, nil
}

func (s *Manager) batch(ctx context.Context, scope string, ids map[string]bool) error {
	opts, err := s.Settings(ctx)
	if err != nil {
		return errors.New("字幕策略读取失败")
	}
	if scope == "auto" && !opts.Auto {
		return nil
	}
	lock := s.jobs.LibraryMutex()
	lock.Lock()
	cfg := s.jobs.Directories(ctx)
	all, err := s.targets(ctx)
	lock.Unlock()
	if err != nil {
		return errors.New("无法读取媒体整理记录")
	}
	if cfg.LibraryCID == "" || cfg.STRMPath == "" {
		return errors.New("请先设置 115 分类目录和 STRM 成品目录")
	}
	targets := make([]target, 0, len(all))
	for _, t := range all {
		if ids != nil && !ids[t.m.RemoteID] {
			continue
		}
		if scope == "failed" && t.previous.Status != "failed" {
			continue
		}
		if scope == "missing" && t.previous.Status == "synced" && intact(t) {
			continue
		}
		targets = append(targets, t)
	}
	s.mu.Lock()
	s.progress.Total = len(targets)
	s.mu.Unlock()
	c := catalog{pan: s.jobs.Pan, cache: make(map[string]directory)}
	var changed []string
	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.mu.Lock()
		s.progress.Current = filepath.Base(t.l.OutputPath)
		s.mu.Unlock()
		entries, err := c.folder(ctx, cfg.LibraryCID, t.m.RemotePath)
		var files []pan115.Entry
		if err == nil {
			files, err = candidates(t.m, t.l, entries, opts)
		}
		if err == nil && (len(files) > 0 || len(t.previous.Tracks) > 0) {
			lock.Lock()
			err = s.check(ctx, cfg, t)
			lock.Unlock()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r := t.previous
		if err != nil {
			r.Status = "failed"
			r.Reason = err.Error()
		} else {
			r = s.syncVideo(ctx, cfg, t, files, opts)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.UpdatedAt = time.Now().UTC()
		if err := s.jobs.Store.SaveSubtitleRecord(ctx, r); err != nil {
			return errors.New("字幕记录保存失败")
		}
		s.mu.Lock()
		p := &s.progress
		p.Done++
		if r.Status == "failed" {
			p.Failed++
		}
		if r.Status == "empty" {
			p.Empty++
		}
		wrote := false
		if err == nil {
			for _, v := range r.Tracks {
				switch v.State {
				case "written":
					p.Written++
					wrote = true
				case "reused":
					p.Reused++
				case "protected":
					p.Protected++
				}
			}
		}
		if wrote {
			changed = append(changed, r.Output)
		}
		s.mu.Unlock()
	}
	if len(changed) > 0 && opts.Refresh && s.notify != nil {
		if s.notify(ctx, changed) != nil {
			return errors.New("字幕已保存，部分 Jellyfin 条目未刷新，请等待媒体库扫描")
		}
	}
	return nil
}
