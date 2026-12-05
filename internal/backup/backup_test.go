package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
)

func TestCreateListDownloadAndPruneSnapshots(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	vault, err := secure.LoadOrCreate(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "115-direct.db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.PutSetting(context.Background(), "sync", map[string]any{"enabled": true, "interval_minutes": 10})

	mgr := New(st, dir)
	mgr.KeepMax = 2
	snap, err := mgr.CreateSnapshot(context.Background(), "manual")
	if err != nil {
		t.Fatalf("CreateSnapshot failed: %v", err)
	}
	if snap.Size <= 0 {
		t.Fatalf("expected non-empty snapshot archive: %+v", snap)
	}

	p, err := mgr.ResolvePath(snap.Name)
	if err != nil {
		t.Fatalf("ResolvePath failed: %v", err)
	}
	if _, err := mgr.ResolvePath("../master.key"); err == nil {
		t.Fatal("expected traversal rejection")
	}

	// Verify archive contains 115-direct.db, master.key, and manifest.json.
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	found := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		found[hdr.Name] = true
	}
	for _, want := range []string{"115-direct.db", "master.key", "manifest.json"} {
		if !found[want] {
			t.Fatalf("missing %s in backup archive: %+v", want, found)
		}
	}

	if err := mgr.Delete(snap.Name); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	list, err := mgr.List()
	if err != nil || len(list) != 0 {
		t.Fatalf("expected empty list after delete, got %+v err=%v", list, err)
	}
}
