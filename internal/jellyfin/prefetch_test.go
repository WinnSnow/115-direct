package jellyfin

import (
	"context"
	"testing"
	"time"

	"github.com/local/115-direct/internal/store"
)

func TestNextEpisodePrefetchAndProbeThrottle(t *testing.T) {
	st := gatewayStore(t)
	_ = st.PutMedia(context.Background(), store.MediaEntry{ID: "ep1", RemoteID: "r1", PickCode: "pc1", Name: "Show - S01E01.mkv"})
	_ = st.PutMedia(context.Background(), store.MediaEntry{ID: "ep2", RemoteID: "r2", PickCode: "pc2", Name: "Show - S01E02.mkv"})
	_ = st.PutLink(context.Background(), store.MediaLink{RemoteID: "r1", Kind: "tv", TMDBID: 555, Season: 1, Episode: 1, OutputPath: "/S01E01.strm"})
	_ = st.PutLink(context.Background(), store.MediaLink{RemoteID: "r2", Kind: "tv", TMDBID: 555, Season: 1, Episode: 2, OutputPath: "/S01E02.strm"})

	prefetched := make(chan string, 2)
	g := NewGateway(st, &fakePan{}, nil, nil)
	g.linkLookup = func(_ context.Context, pickCode, ua string) (string, map[string]string, error) {
		prefetched <- pickCode + "|" + ua
		return "https://cdn.example.com/video.mkv?t=9999999999", map[string]string{"User-Agent": ua}, nil
	}

	g.maybePrefetchNext("ep1", "FramePort/1.0")
	select {
	case got := <-prefetched:
		if got != "pc2|FramePort/1.0" {
			t.Fatalf("unexpected prefetch key: %s", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("next episode prefetch did not run")
	}

	// Second call within 10m must be skipped (already cached).
	g.maybePrefetchNext("ep1", "FramePort/1.0")
	select {
	case extra := <-prefetched:
		t.Fatalf("expected cached prefetch skip, got extra lookup %s", extra)
	case <-time.After(50 * time.Millisecond):
	}

	// Probe throttle enforces minimum spacing.
	start := time.Now()
	if err := g.throttleBackendProbe(context.Background(), 60); err != nil {
		t.Fatal(err)
	}
	if err := g.throttleBackendProbe(context.Background(), 60); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 50*time.Millisecond {
		t.Fatalf("expected backend probe throttle >= 50ms, got %v", time.Since(start))
	}
}
