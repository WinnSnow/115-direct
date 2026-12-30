package scheduler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/local/115-direct/internal/store"
)

type JobSpec struct {
	ID              string
	Name            string
	Description     string
	Category        string
	DefaultEnabled  bool
	DefaultInterval int // minutes
	MinInterval     int // minutes
	MaxInterval     int // minutes
	Run             func(ctx context.Context) (string, error)
	// Jobs with an adjustable date range use RunWithLookback instead of Run.
	RunWithLookback     func(ctx context.Context, days int) (string, error)
	DefaultLookbackDays int
	OnConfigChange      func(ctx context.Context, enabled bool, intervalMinutes int) error
}

type JobConfig struct {
	LookbackDays    int  `json:"lookback_days,omitempty"`
	Enabled         bool `json:"enabled"`
	IntervalMinutes int  `json:"interval_minutes"`
}

type JobStatus struct {
	LookbackDays    int        `json:"lookback_days,omitempty"`
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Description     string     `json:"description"`
	Category        string     `json:"category"`
	Enabled         bool       `json:"enabled"`
	IntervalMinutes int        `json:"interval_minutes"`
	MinInterval     int        `json:"min_interval"`
	MaxInterval     int        `json:"max_interval"`
	Running         bool       `json:"running"`
	LastRunAt       *time.Time `json:"last_run_at,omitempty"`
	LastDurationMs  int64      `json:"last_duration_ms"`
	LastStatus      string     `json:"last_status"`
	LastMessage     string     `json:"last_message,omitempty"`
	NextRunAt       *time.Time `json:"next_run_at,omitempty"`
}

type jobEntry struct {
	spec           JobSpec
	enabled        bool
	interval       int
	lookbackDays   int
	running        bool
	lastRunAt      *time.Time
	lastDurationMs int64
	lastStatus     string
	lastMessage    string
	nextRunAt      *time.Time
}

type Scheduler struct {
	Store   *store.Store
	mu      sync.Mutex
	order   []string
	jobs    map[string]*jobEntry
	baseCtx context.Context
	started bool
}

func New(st *store.Store) *Scheduler {
	return &Scheduler{
		Store: st,
		jobs:  map[string]*jobEntry{},
	}
}

func (s *Scheduler) Register(spec JobSpec) {
	if spec.MinInterval <= 0 {
		spec.MinInterval = 1
	}
	if spec.MaxInterval <= 0 {
		spec.MaxInterval = 10080
	}
	if spec.DefaultInterval < spec.MinInterval {
		spec.DefaultInterval = spec.MinInterval
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.jobs[spec.ID]; !exists {
		s.order = append(s.order, spec.ID)
	}
	entry := &jobEntry{
		spec:       spec,
		enabled:    spec.DefaultEnabled,
		interval:   spec.DefaultInterval,
		lastStatus: "idle",
	}
	if spec.RunWithLookback != nil {
		entry.lookbackDays = min(365, max(1, spec.DefaultLookbackDays))
	}
	if entry.enabled {
		next := time.Now().Add(time.Duration(entry.interval) * time.Minute)
		entry.nextRunAt = &next
	}
	s.jobs[spec.ID] = entry
}

func (s *Scheduler) loadSaved(ctx context.Context) {
	if s.Store == nil {
		return
	}
	var saved map[string]JobConfig
	if err := s.Store.GetSetting(ctx, "scheduler", &saved); err != nil && !errors.Is(err, sql.ErrNoRows) {
		slog.Warn("load scheduler settings failed", "error", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for id, cfg := range saved {
		entry, ok := s.jobs[id]
		if !ok {
			continue
		}
		entry.enabled = cfg.Enabled
		if entry.spec.RunWithLookback != nil && cfg.LookbackDays >= 1 && cfg.LookbackDays <= 365 {
			entry.lookbackDays = cfg.LookbackDays
		}
		if cfg.IntervalMinutes >= entry.spec.MinInterval && cfg.IntervalMinutes <= entry.spec.MaxInterval {
			entry.interval = cfg.IntervalMinutes
		}
		if entry.enabled {
			next := now.Add(time.Duration(entry.interval) * time.Minute)
			entry.nextRunAt = &next
		} else {
			entry.nextRunAt = nil
		}
	}
}

func (s *Scheduler) saveLocked(ctx context.Context) error {
	if s.Store == nil {
		return nil
	}
	saved := make(map[string]JobConfig, len(s.jobs))
	for id, entry := range s.jobs {
		saved[id] = JobConfig{Enabled: entry.enabled, IntervalMinutes: entry.interval, LookbackDays: entry.lookbackDays}
	}
	return s.Store.PutSetting(ctx, "scheduler", saved)
}

func (s *Scheduler) Start(ctx context.Context) {
	s.loadSaved(ctx)
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.baseCtx = ctx
	s.mu.Unlock()

	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				s.tick(now)
			}
		}
	}()
}

func (s *Scheduler) tick(now time.Time) {
	s.mu.Lock()
	due := []string{}
	for _, id := range s.order {
		entry := s.jobs[id]
		if entry == nil || !entry.enabled || entry.running {
			continue
		}
		if entry.nextRunAt == nil || !now.Before(*entry.nextRunAt) {
			entry.running = true
			entry.lastStatus = "running"
			due = append(due, id)
		}
	}
	s.mu.Unlock()
	for _, id := range due {
		go s.execute(id, "scheduled")
	}
}

func (s *Scheduler) execute(id, trigger string) {
	s.mu.Lock()
	entry := s.jobs[id]
	ctx := s.baseCtx
	if entry == nil {
		s.mu.Unlock()
		return
	}
	run, runWindow, days := entry.spec.Run, entry.spec.RunWithLookback, entry.lookbackDays
	s.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()

	started := time.Now()
	var msg string
	var err error
	switch {
	case runWindow != nil:
		msg, err = runWindow(runCtx, days)
	case run != nil:
		msg, err = run(runCtx)
	default:
		err = errors.New("定时任务未绑定执行函数")
	}
	finished := time.Now()
	dur := finished.Sub(started).Milliseconds()

	s.mu.Lock()
	entry.running = false
	entry.lastRunAt = &finished
	entry.lastDurationMs = dur
	if err != nil {
		entry.lastStatus = "error"
		entry.lastMessage = err.Error()
		slog.Warn("scheduled job failed", "job", id, "trigger", trigger, "error", err)
	} else {
		entry.lastStatus = "ok"
		entry.lastMessage = msg
		if entry.lastMessage == "" {
			entry.lastMessage = "执行完成"
		}
	}
	if entry.enabled {
		next := finished.Add(time.Duration(entry.interval) * time.Minute)
		entry.nextRunAt = &next
	} else {
		entry.nextRunAt = nil
	}
	s.mu.Unlock()
}

func (s *Scheduler) List() []JobStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]JobStatus, 0, len(s.order))
	for _, id := range s.order {
		items = append(items, s.snapshotLocked(s.jobs[id]))
	}
	return items
}

func (s *Scheduler) Configure(ctx context.Context, id string, enabled *bool, intervalMinutes *int) (JobStatus, error) {
	return s.ConfigureWindow(ctx, id, enabled, intervalMinutes, nil)
}

func (s *Scheduler) ConfigureWindow(ctx context.Context, id string, enabled *bool, intervalMinutes, lookbackDays *int) (JobStatus, error) {
	s.mu.Lock()
	entry, ok := s.jobs[id]
	if !ok {
		s.mu.Unlock()
		return JobStatus{}, sql.ErrNoRows
	}
	newEnabled := entry.enabled
	if enabled != nil {
		newEnabled = *enabled
	}
	newInterval := entry.interval
	if intervalMinutes != nil {
		if *intervalMinutes < entry.spec.MinInterval || *intervalMinutes > entry.spec.MaxInterval {
			s.mu.Unlock()
			return JobStatus{}, fmt.Errorf("调度间隔须在 %d 至 %d 分钟之间", entry.spec.MinInterval, entry.spec.MaxInterval)
		}
		newInterval = *intervalMinutes
	}
	previous := *entry
	if lookbackDays != nil {
		if entry.spec.RunWithLookback == nil || *lookbackDays < 1 || *lookbackDays > 365 {
			s.mu.Unlock()
			return JobStatus{}, fmt.Errorf("仅支持按日期检查的任务可设置范围，须为 1 至 365 天")
		}
		entry.lookbackDays = *lookbackDays
	}
	entry.enabled = newEnabled
	entry.interval = newInterval
	if entry.enabled {
		next := time.Now().Add(time.Duration(entry.interval) * time.Minute)
		entry.nextRunAt = &next
	} else {
		entry.nextRunAt = nil
	}
	err := s.saveLocked(ctx)
	if err != nil {
		*entry = previous
		s.mu.Unlock()
		return JobStatus{}, err
	}
	onChange := entry.spec.OnConfigChange
	status := s.snapshotLocked(entry)
	s.mu.Unlock()
	if onChange != nil {
		_ = onChange(ctx, newEnabled, newInterval)
	}
	return status, nil
}

func (s *Scheduler) Trigger(id string) (JobStatus, error) {
	s.mu.Lock()
	entry, ok := s.jobs[id]
	if !ok {
		s.mu.Unlock()
		return JobStatus{}, sql.ErrNoRows
	}
	if entry.running {
		status := s.snapshotLocked(entry)
		s.mu.Unlock()
		return status, fmt.Errorf("该定时任务正在运行中，请稍候")
	}
	entry.running = true
	entry.lastStatus = "running"
	status := s.snapshotLocked(entry)
	s.mu.Unlock()

	go s.execute(id, "manual")
	return status, nil
}

func (s *Scheduler) snapshotLocked(e *jobEntry) JobStatus {
	st := JobStatus{
		ID:              e.spec.ID,
		Name:            e.spec.Name,
		Description:     e.spec.Description,
		Category:        e.spec.Category,
		Enabled:         e.enabled,
		IntervalMinutes: e.interval,
		LookbackDays:    e.lookbackDays,
		MinInterval:     e.spec.MinInterval,
		MaxInterval:     e.spec.MaxInterval,
		Running:         e.running,
		LastDurationMs:  e.lastDurationMs,
		LastStatus:      e.lastStatus,
		LastMessage:     e.lastMessage,
	}
	if e.lastRunAt != nil {
		t := *e.lastRunAt
		st.LastRunAt = &t
	}
	if e.nextRunAt != nil {
		t := *e.nextRunAt
		st.NextRunAt = &t
	}
	return st
}
