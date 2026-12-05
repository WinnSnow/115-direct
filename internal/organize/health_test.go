package organize

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
)

func TestAuditLibraryHealthDetectsGapsDeadSTRMsAndDuplicates(t *testing.T) {
	dir := t.TempDir()
	vault, err := secure.LoadOrCreate(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	secret := []byte("01234567890123456789012345678901")
	svc := NewService(st, nil, nil, secret, DirectoryConfig{STRMPath: dir})

	// Create two valid STRMs on disk (ep1 & ep1b duplicate) and one missing STRM (ep3).
	ep1 := filepath.Join(dir, "Show (2024)", "Season 01", "Show - S01E01.strm")
	ep1b := filepath.Join(dir, "Show (2024)", "Season 01", "Show - S01E01 - 2160p.strm")
	ep3 := filepath.Join(dir, "Show (2024)", "Season 01", "Show - S01E03.strm")
	if err := os.MkdirAll(filepath.Dir(ep1), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(ep1, []byte("http://direct:9096/direct/m1?sig="+SignMedia(secret, "m1")+"\n"), 0o644)
	_ = os.WriteFile(ep1b, []byte("http://direct:9096/direct/mdup?sig="+SignMedia(secret, "mdup")+"\n"), 0o644)

	_ = st.PutMedia(context.Background(), store.MediaEntry{ID: "m1", RemoteID: "r1", PickCode: "p1", Name: "Show - S01E01.mkv", RemotePath: "/Show/S01E01.mkv", STRMPath: ep1})
	_ = st.PutMedia(context.Background(), store.MediaEntry{ID: "m3", RemoteID: "r3", PickCode: "p3", Name: "Show - S01E03.mkv", RemotePath: "/Show/S01E03.mkv", STRMPath: ep3})
	_ = st.PutMedia(context.Background(), store.MediaEntry{ID: "mdup", RemoteID: "rdup", PickCode: "pdup", Name: "Show - S01E01.2160p.mkv", RemotePath: "/Show/S01E01.4k.mkv", STRMPath: ep1b})

	_ = st.PutLink(context.Background(), store.MediaLink{RemoteID: "r1", OutputPath: ep1, Kind: "tv", TMDBID: 1001, Season: 1, Episode: 1})
	_ = st.PutLink(context.Background(), store.MediaLink{RemoteID: "r3", OutputPath: ep3, Kind: "tv", TMDBID: 1001, Season: 1, Episode: 3})
	_ = st.PutLink(context.Background(), store.MediaLink{RemoteID: "rdup", OutputPath: ep1b, Kind: "tv", TMDBID: 1001, Season: 1, Episode: 1})

	report, err := svc.AuditLibraryHealth(context.Background())
	if err != nil {
		t.Fatalf("AuditLibraryHealth failed: %v", err)
	}
	if report.MissingEpisodeGroups != 1 || len(report.MissingEpisodes[0].Missing) != 1 || report.MissingEpisodes[0].Missing[0] != 2 {
		t.Fatalf("expected missing episode 2, got %+v", report.MissingEpisodes)
	}
	if report.DeadCount != 1 || report.DeadEntries[0].Reason != "local_missing" {
		t.Fatalf("expected 1 local_missing STRM, got %+v", report.DeadEntries)
	}
	if report.DuplicateGroups != 1 || len(report.Duplicates[0].Items) != 2 {
		t.Fatalf("expected 1 duplicate group with 2 items, got %+v", report.Duplicates)
	}
}
