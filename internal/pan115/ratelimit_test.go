package pan115

import (
	"errors"
	"testing"
	"time"
)

func TestRateLimitAndRiskControlCooldown(t *testing.T) {
	p := New()
	p.SetRateLimit(RateLimitConfig{MutationIntervalMs: 400, DownloadIntervalMs: 100, CooldownSeconds: 30})
	st := p.RateLimitStatus()
	if st.InCooldown || st.Config.MutationIntervalMs != 400 || st.Config.CooldownSeconds != 30 {
		t.Fatalf("unexpected initial rate limit status: %+v", st)
	}

	alerted := make(chan string, 1)
	p.OnRiskControl = func(reason string, _ time.Time) {
		alerted <- reason
	}
	p.observeError(errors.New("HTTP 429 too many requests"))
	if err := p.checkCooldown(); err == nil {
		t.Fatal("expected cooldown error after 429 risk control")
	}
	select {
	case r := <-alerted:
		if r == "" {
			t.Fatal("empty risk alert reason")
		}
	case <-time.After(time.Second):
		t.Fatal("OnRiskControl callback not triggered")
	}
	p.ClearCooldown()
	if err := p.checkCooldown(); err != nil {
		t.Fatalf("expected cleared cooldown, got %v", err)
	}
}
