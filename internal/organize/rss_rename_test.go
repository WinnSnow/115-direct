package organize

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
)

type renameTrackPan struct {
	pan115.Provider
	renamed map[string]string
}

func (p *renameTrackPan) Rename(_ context.Context, id, name string) error {
	if p.renamed == nil {
		p.renamed = map[string]string{}
	}
	p.renamed[id] = name
	return nil
}

func TestRenameCloudLibraryEntries(t *testing.T) {
	dir := t.TempDir()
	v, err := secure.LoadOrCreate(filepath.Join(dir, "k"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "db"), v)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx := context.Background()
	pan := &renameTrackPan{}
	svc := NewService(st, pan, nil, []byte("01234567890123456789012345678901"), DirectoryConfig{})

	entry := store.MediaEntry{
		ID:         "m-107",
		RemoteID:   "fid-107",
		PickCode:   "pk-107",
		Name:       "[GM-Team][国漫][沧元图 第3季][2026][38][GB][4K HEVC 10Bit].mp4",
		RemotePath: "电视剧/国漫/沧元图 (2023) [tmdbid-229192]/Season 01/[GM-Team][国漫][沧元图 第3季][2026][38][GB][4K HEVC 10Bit].mp4",
		STRMPath:   "/media/115-strm/电视剧/国漫/沧元图 (2023) [tmdbid-229192]/Season 01/沧元图 - S01E107 - 第 107 集.strm",
	}
	if err := st.PutMedia(ctx, entry); err != nil {
		t.Fatal(err)
	}

	items := []store.MediaEntry{entry}
	svc.renameCloudLibraryEntries(ctx, items)

	wantName := "沧元图 - S01E107 - 第 107 集.mp4"
	if pan.renamed["fid-107"] != wantName {
		t.Fatalf("expected Pan.Rename to %q, got %q", wantName, pan.renamed["fid-107"])
	}
	got, err := st.GetMediaByRemoteID(ctx, "fid-107")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != wantName {
		t.Fatalf("expected stored media name %q, got %q", wantName, got.Name)
	}
	wantPath := "电视剧/国漫/沧元图 (2023) [tmdbid-229192]/Season 01/" + wantName
	if got.RemotePath != wantPath {
		t.Fatalf("expected stored remote path %q, got %q", wantPath, got.RemotePath)
	}
}
