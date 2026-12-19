package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestHealthAlertGuidance(t *testing.T) {
	for _, tc := range []struct{ err, title string }{
		{"115 cookie is not configured", "请登录 115"},
		{"user not login", "115 登录已失效"},
		{"timeout connecting to https://host.invalid/secret", "115 登录检查超时"},
		{"bad cookie", "115 登录检查异常"},
	} {
		title, body := panLoginAlert(errors.New(tc.err))
		if title != tc.title || strings.Contains(body, "secret") || (strings.Contains(tc.err, "timeout") && strings.Contains(body, "扫码")) {
			t.Error(title, body)
		}
	}
	title, body := panRiskAlert("429 https://host.invalid/secret", time.Date(2026, 12, 18, 18, 30, 0, 0, time.Local))
	if title != "115 已限流" || !strings.Contains(body, "18:30") || strings.Contains(body, "secret") {
		t.Fatal(title, body)
	}
}
