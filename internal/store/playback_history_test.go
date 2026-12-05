package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/local/115-direct/internal/secure"
)

func TestPlaybackHistoryPersistenceAndStats(t *testing.T) {
	dir := t.TempDir()
	vault, err := secure.LoadOrCreate(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := Open(filepath.Join(dir, "db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx := context.Background()
	_ = st.PutMedia(ctx, MediaEntry{ID: "m1", RemoteID: "r1", PickCode: "p1", Name: "沧元图 - S01E01.mkv"})
	// Progress heartbeats must be ignored.
	_ = st.RecordPlayback(ctx, PlaybackRecord{MediaID: "m1", Client: "FramePort", Mode: "client_progress"})
	_ = st.RecordPlayback(ctx, PlaybackRecord{MediaID: "m1", Client: "FramePort", Mode: "cdn_redirect", Status: 302, CDNHost: "cdn.115.net", Cache: "miss", ElapsedMs: 240})
	_ = st.RecordPlayback(ctx, PlaybackRecord{MediaID: "m1", Client: "FramePort", Mode: "cdn_redirect", Status: 302, CDNHost: "cdn.115.net", Cache: "hit", ElapsedMs: 10})
	_ = st.RecordPlayback(ctx, PlaybackRecord{MediaID: "m1", Client: "FramePort", Mode: "client_started"})

	rep, err := st.PlaybackStats(ctx, 7, 20)
	if err != nil {
		t.Fatalf("PlaybackStats failed: %v", err)
	}
	if rep.TotalRedirects != 2 || rep.TotalStarts != 1 || rep.CacheHitRate != 50 || rep.AvgElapsedMs != 125 {
		t.Fatalf("unexpected stats: %+v", rep)
	}
	if len(rep.Clients) != 1 || rep.Clients[0].Client != "FramePort" || rep.Clients[0].Count != 2 {
		t.Fatalf("unexpected client stats: %+v", rep.Clients)
	}
	if len(rep.Recent) != 3 || rep.Recent[0].MediaName != "沧元图 - S01E01.mkv" {
		t.Fatalf("unexpected recent history: %+v", rep.Recent)
	}
}
