package jellyfin

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/store"
)

type flakyPan struct {
	fakePan
	failures []error
}

func (p *flakyPan) DownloadURL(ctx context.Context, pc, ua string) (string, map[string]string, error) {
	n := int(p.calls.Add(1))
	if n <= len(p.failures) {
		return "", nil, p.failures[n-1]
	}
	return "https://cdn.example/video", nil, nil
}

func TestTransientLinkFailureRecoversOnce(t *testing.T) {
	p := &flakyPan{failures: []error{io.ErrUnexpectedEOF}}
	g := NewGateway(nil, p, nil, nil)
	r, err := g.resolveLink(context.Background(), "pc", "player", false)
	if err != nil || r.Attempts != 2 || r.RetryReason == "" || r.Reason != "" || r.RetryAfter != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = g.resolveLink(context.Background(), "pc", "player", false)
	if err != nil || r.Cache != "hit" || p.calls.Load() != 2 {
		t.Fatalf("expected cached result: %+v", r)
	}
}

func TestLinkBackoffIsBoundedAndIsolated(t *testing.T) {
	p := &flakyPan{failures: []error{io.EOF, io.EOF, io.EOF, io.EOF, io.EOF, io.EOF, io.EOF, io.EOF}}
	g := NewGateway(nil, p, nil, nil)
	ctx := context.Background()
	for i, delay := range []int{1, 2, 4, 8, 16, 30, 30} {
		result, err := g.resolveLink(ctx, "pc", "player", false)
		if err == nil || result.RetryAfter != delay || p.calls.Load() != int64(i+2) {
			t.Fatalf("step %d calls %d: %+v %v", i, p.calls.Load(), result, err)
		}
		if i == 0 {
			w := httptest.NewRecorder()
			g.linkFailure(w, httptest.NewRequest("GET", "/direct/media", nil), "media", result, false)
			if w.Code != 502 || w.Header().Get("Retry-After") != "1" {
				t.Fatal(w)
			}
		}
		blocked, err := g.resolveLink(ctx, "pc", "player", false)
		if err == nil || blocked.Reason != result.Reason || blocked.Stage != "link_backoff" || blocked.Attempts != 0 || p.calls.Load() != int64(i+2) {
			t.Fatalf("not blocked: %+v %v", blocked, err)
		}
		w := httptest.NewRecorder()
		g.linkFailure(w, httptest.NewRequest("GET", "/direct/media", nil), "media", blocked, false)
		if w.Code != 503 || w.Header().Get("Retry-After") == "" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w)
		}
		if i == 6 {
			if _, err := g.resolveLink(ctx, "pc", "another", false); err != nil {
				t.Fatal(err)
			}
			if _, err := g.resolveLink(ctx, "another", "player", false); err != nil {
				t.Fatal(err)
			}
		}
		g.mu.Lock()
		b := g.linkBackoffs["pc|player"]
		b.until = time.Now().Add(-time.Second)
		g.linkBackoffs["pc|player"] = b
		g.mu.Unlock()
	}
	if _, err := g.resolveLink(ctx, "pc", "player", false); err != nil || len(g.linkBackoffs) != 0 {
		t.Fatal("success did not clear backoff", err)
	}
}

func TestLinkRejectionAndCanceledPlayer(t *testing.T) {
	p := &flakyPan{failures: []error{errors.New("private-token")}}
	g := NewGateway(nil, p, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := g.resolveLink(ctx, "pc", "player", false)
	if !errors.Is(err, context.Canceled) || r.Stage != "client_canceled" || p.calls.Load() != 0 {
		t.Fatal(r, err)
	}
	g.linkFailure(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), "media", r, false)
	if len(g.PlaybackEvents("")) != 0 {
		t.Fatal("canceled request counted")
	}
	r, err = g.resolveLink(context.Background(), "pc", "player", false)
	if err == nil || r.Attempts != 1 || r.Reason == "" || strings.Contains(err.Error()+r.Reason, "private-token") {
		t.Fatalf("unexpected rejection %+v %v", r, err)
	}
}

func TestAlertIsolationAndOrderedRecovery(t *testing.T) {
	st := gatewayStore(t)
	if err := st.PutMedia(context.Background(), store.MediaEntry{ID: "media", Name: "测试 S01E01.mkv", RemoteID: "remote", PickCode: "pc"}); err != nil {
		t.Fatal(err)
	}
	g := NewGateway(st, &fakePan{}, nil, nil)
	messages := make(chan string, 8)
	g.OnAlert = func(_ context.Context, category, key, title, body string) { messages <- key + " " + title + " " + body }
	now := time.Now()
	send := func(id, ua, mode string) {
		g.trackDeliveryAlert(id, ua, mode, "MOV Player", linkResult{Stage: "link_resolve", Reason: "上游 HTTP 503"}, now)
		now = now.Add(time.Second)
	}
	send("media", "ua", "link_failed")
	send("media", "ua", "link_failed")
	now = now.Add(6 * time.Minute)
	send("media", "ua", "link_failed")
	send("media", "ua", "link_backoff")
	send("media", "other", "link_failed")
	send("other", "ua", "link_failed")
	send("media", "ua", "link_failed")
	send("other", "ua", "cdn_redirect")
	send("media", "ua", "link_failed")
	send("media", "ua", "link_failed")
	send("media", "ua", "cdn_redirect")
	send("media", "ua", "cdn_redirect")
	for _, want := range [][]string{{"gateway:link_failed:", "播放直链连续失败 3 次", "测试 S01E01", "MOV Player", "上游 HTTP 503", "持续 · 6 秒"}, {"gateway:link_recovered:", "播放直链已恢复", "失败 4 次"}} {
		select {
		case msg := <-messages:
			for _, word := range want {
				if !strings.Contains(msg, word) {
					t.Fatalf("missing %q in %q", word, msg)
				}
			}
		case <-time.After(3 * time.Second):
			t.Fatal("missing notification")
		}
	}
	if len(messages) != 0 {
		t.Fatal("duplicate notification")
	}
}
