package scheduler

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	v, err := secure.LoadOrCreate(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "db"), v)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestSchedulerConfigurePersistAndTrigger(t *testing.T) {
	st := testStore(t)
	s := New(st)
	var runs atomic.Int32
	done := make(chan struct{}, 2)
	s.Register(JobSpec{
		ID:              "demo_ok",
		Name:            "Demo Job",
		Category:        "health",
		DefaultEnabled:  true,
		DefaultInterval: 30,
		MinInterval:     5,
		MaxInterval:     1440,
		Run: func(ctx context.Context) (string, error) {
			runs.Add(1)
			done <- struct{}{}
			return "all good", nil
		},
	})
	s.Register(JobSpec{
		ID:              "demo_err",
		Name:            "Failing Job",
		Category:        "health",
		DefaultEnabled:  false,
		DefaultInterval: 60,
		MinInterval:     5,
		MaxInterval:     1440,
		Run: func(ctx context.Context) (string, error) {
			done <- struct{}{}
			return "", errors.New("boom")
		},
	})

	en, iv := false, 15
	updated, err := s.Configure(context.Background(), "demo_ok", &en, &iv)
	if err != nil || updated.Enabled || updated.IntervalMinutes != 15 {
		t.Fatalf("unexpected configure result: %+v err=%v", updated, err)
	}

	// Verify persistence across reload.
	s2 := New(st)
	s2.Register(JobSpec{ID: "demo_ok", Name: "Demo Job", DefaultEnabled: true, DefaultInterval: 30, MinInterval: 5, MaxInterval: 1440})
	s2.loadSaved(context.Background())
	list := s2.List()
	if len(list) != 1 || list[0].Enabled || list[0].IntervalMinutes != 15 {
		t.Fatalf("expected persisted config, got %+v", list)
	}

	if _, err := s.Trigger("demo_ok"); err != nil {
		t.Fatalf("trigger ok failed: %v", err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("demo_ok did not execute")
	}

	if _, err := s.Trigger("demo_err"); err != nil {
		t.Fatalf("trigger err failed: %v", err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("demo_err did not execute")
	}

	// Allow state update to flush under lock.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		items := s.List()
		if items[0].LastStatus == "ok" && items[1].LastStatus == "error" {
			if items[0].LastMessage != "all good" || items[1].LastMessage != "boom" {
				t.Fatalf("unexpected job messages: %+v", items)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("jobs did not reach final status: %+v", s.List())
}

func TestLookbackSchedule(t *testing.T) {
	st := testStore(t)
	ran := make(chan int, 1)
	spec := JobSpec{
		ID: "recent", DefaultEnabled: true, DefaultInterval: 360, DefaultLookbackDays: 30,
		RunWithLookback: func(_ context.Context, days int) (string, error) { ran <- days; return "done", nil },
	}
	s := New(st)
	s.Register(spec)
	s.Register(JobSpec{ID: "other"})
	ctx := t.Context()
	if status := s.List()[0]; status.LookbackDays != 30 || status.IntervalMinutes != 360 || status.NextRunAt == nil {
		t.Fatal(status)
	}
	off, iv, days := false, 720, 14
	for _, bad := range []int{0, 366, -1} {
		if _, err := s.ConfigureWindow(ctx, "recent", &off, &iv, &bad); err == nil || !s.List()[0].Enabled {
			t.Fatal("invalid range changed schedule")
		}
	}
	if _, err := s.ConfigureWindow(ctx, "other", nil, nil, &days); err == nil {
		t.Fatal("accepted unsupported window")
	}
	if _, err := s.ConfigureWindow(ctx, "recent", &off, &iv, &days); err != nil {
		t.Fatal(err)
	}
	again := New(st)
	again.Register(spec)
	again.loadSaved(ctx)
	if status := again.List()[0]; status.Enabled || status.NextRunAt != nil || status.IntervalMinutes != iv || status.LookbackDays != days {
		t.Fatal(status)
	}
	again.tick(time.Now().Add(24 * time.Hour))
	select {
	case <-ran:
		t.Fatal("paused job ran")
	default:
	}
	on := true
	if _, err := again.Configure(ctx, "recent", &on, nil); err != nil {
		t.Fatal(err)
	}
	again.tick(time.Now().Add(24 * time.Hour))
	select {
	case got := <-ran:
		if got != days {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("not triggered")
	}
}
