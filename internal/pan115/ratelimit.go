package pan115

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type RateLimitConfig struct {
	MutationIntervalMs int `json:"mutation_interval_ms"`
	DownloadIntervalMs int `json:"download_interval_ms"`
	CooldownSeconds    int `json:"cooldown_seconds"`
}

type RateLimitStatus struct {
	Config        RateLimitConfig `json:"config"`
	InCooldown    bool            `json:"in_cooldown"`
	CooldownUntil *time.Time      `json:"cooldown_until,omitempty"`
	TriggerCount  int             `json:"trigger_count"`
	LastReason    string          `json:"last_reason,omitempty"`
}

func DefaultRateLimitConfig() RateLimitConfig {
	return RateLimitConfig{
		MutationIntervalMs: 1000,
		DownloadIntervalMs: 250,
		CooldownSeconds:    120,
	}
}

func (c *RateLimitConfig) Normalize() {
	if c.MutationIntervalMs <= 0 {
		c.MutationIntervalMs = 1000
	}
	if c.MutationIntervalMs < 200 {
		c.MutationIntervalMs = 200
	}
	if c.MutationIntervalMs > 10000 {
		c.MutationIntervalMs = 10000
	}
	if c.DownloadIntervalMs < 0 {
		c.DownloadIntervalMs = 0
	}
	if c.DownloadIntervalMs > 5000 {
		c.DownloadIntervalMs = 5000
	}
	if c.CooldownSeconds <= 0 {
		c.CooldownSeconds = 120
	}
	if c.CooldownSeconds < 15 {
		c.CooldownSeconds = 15
	}
	if c.CooldownSeconds > 900 {
		c.CooldownSeconds = 900
	}
}

func (p *DriverProvider) SetRateLimit(cfg RateLimitConfig) {
	cfg.Normalize()
	p.rateMu.Lock()
	p.rateCfg = cfg
	p.rateMu.Unlock()
}

func (p *DriverProvider) getRateLimit() RateLimitConfig {
	p.rateMu.Lock()
	defer p.rateMu.Unlock()
	cfg := p.rateCfg
	if cfg.MutationIntervalMs <= 0 {
		cfg = DefaultRateLimitConfig()
	}
	return cfg
}

func (p *DriverProvider) RateLimitStatus() RateLimitStatus {
	p.rateMu.Lock()
	defer p.rateMu.Unlock()
	cfg := p.rateCfg
	if cfg.MutationIntervalMs <= 0 {
		cfg = DefaultRateLimitConfig()
	}
	now := time.Now()
	st := RateLimitStatus{
		Config:       cfg,
		TriggerCount: p.riskTriggers,
		LastReason:   p.riskReason,
	}
	if now.Before(p.cooldownUntil) {
		st.InCooldown = true
		until := p.cooldownUntil.UTC()
		st.CooldownUntil = &until
	}
	return st
}

func (p *DriverProvider) ClearCooldown() {
	p.rateMu.Lock()
	p.cooldownUntil = time.Time{}
	p.rateMu.Unlock()
}

func (p *DriverProvider) checkCooldown() error {
	p.rateMu.Lock()
	until := p.cooldownUntil
	reason := p.riskReason
	p.rateMu.Unlock()
	if rem := time.Until(until); rem > 0 {
		return fmt.Errorf("115 防风控冷静期中（剩余 %d 秒，原因：%s）", int(rem.Seconds())+1, reason)
	}
	return nil
}

func (p *DriverProvider) waitDownloadGate(ctx context.Context) error {
	cfg := p.getRateLimit()
	if cfg.DownloadIntervalMs <= 0 {
		return nil
	}
	p.downloadMu.Lock()
	defer p.downloadMu.Unlock()
	delay := time.Until(p.lastDownload.Add(time.Duration(cfg.DownloadIntervalMs) * time.Millisecond))
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	p.lastDownload = time.Now()
	return nil
}

func isRiskControlError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{"429", "too many requests", "频控", "风控", "操作过于频繁", "请求过于频繁", "验证码", "verify"} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func (p *DriverProvider) observeError(err error) {
	if !isRiskControlError(err) {
		return
	}
	cfg := p.getRateLimit()
	until := time.Now().Add(time.Duration(cfg.CooldownSeconds) * time.Second)
	p.rateMu.Lock()
	p.cooldownUntil = until
	p.riskTriggers++
	p.riskReason = err.Error()
	cb := p.OnRiskControl
	p.rateMu.Unlock()
	if cb != nil {
		go cb(err.Error(), until)
	}
}
