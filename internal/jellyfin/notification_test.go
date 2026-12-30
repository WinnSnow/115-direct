package jellyfin

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestPlaybackNoticeConsecutiveFailures(t *testing.T) {
	got := make(chan string, 3)
	g := &Gateway{OnAlert: func(_ context.Context, cat, key, title, body string) { got <- cat + " " + title + "\n" + body }}
	for _, mode := range []string{"link_failed", "link_failed", "cdn_redirect", "link_failed", "link_failed", "link_failed"} {
		g.trackDeliveryAlert("file", "ua", mode, "Infuse", linkResult{Stage: "link_resolve"}, time.Now())
	}
	select {
	case msg := <-got:
		if !strings.HasPrefix(msg, "playback_fail 播放直链连续失败 3 次\n最近一次 · Infuse 获取直链失败") || strings.Contains(msg, "link_resolve") {
			t.Fatal(msg)
		}
	case <-time.After(time.Second):
		t.Fatal("missing playback alert")
	}
}
