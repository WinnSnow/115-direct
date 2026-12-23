package store

import (
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/115-direct/internal/secure"
)

func TestQBIngestClaimConcurrentRestartAndDelete(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	v, err := secure.LoadOrCreate(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	open := func() *Store {
		t.Helper()
		st, err := Open(filepath.Join(dir, "store.db"), v)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		return st
	}
	st := open()
	q := &QBTask{Hash: strings.Repeat("C", 40), Status: "cleaned", UploadTaskIDs: []string{"first", "second"}, TotalFiles: 2}
	if err := st.PutQBTask(ctx, q); err != nil {
		t.Fatal(err)
	}
	for _, id := range q.UploadTaskIDs {
		if err := st.CreateUploadTask(ctx, &UploadTask{ID: id, RemoteID: id, SHA1: id, Status: "completed"}); err != nil {
			t.Fatal(err)
		}
	}
	if notes, err := st.ClaimQBIngestReports(ctx, time.Now()); err != nil || len(notes) != 0 {
		t.Fatal("old torrents should not be replayed")
	}
	for _, id := range q.UploadTaskIDs {
		for range 2 {
			if err := st.TrackQBIngestUpload(ctx, strings.ToUpper(q.Hash), id); err != nil {
				t.Fatal(err)
			}
		}
		j := &TransferJob{ID: "job-" + id, Source: "local", Status: "completed"}
		if err := st.CreateUploadedJob(ctx, j, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = open()
	var wg sync.WaitGroup
	var delivered atomic.Int32
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			notes, err := st.ClaimQBIngestReports(ctx, time.Now())
			if err != nil {
				t.Error(err)
				return
			}
			for _, n := range notes {
				if len(n.Files) != 2 || n.Hash != q.Hash || n.Update || n.Partial {
					t.Errorf("wrong report: %+v", n)
				}
				delivered.Add(1)
			}
		}()
	}
	wg.Wait()
	if delivered.Load() != 1 {
		t.Fatalf("concurrent claim count=%d", delivered.Load())
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = open()
	if notes, err := st.ClaimQBIngestReports(ctx, time.Now().Add(time.Hour)); err != nil || len(notes) != 0 {
		t.Fatalf("restart replayed a report: %+v %v", notes, err)
	}
	if err := st.DeleteQBTask(ctx, q.Hash); err != nil {
		t.Fatal(err)
	}
	if exists, err := st.IsQBIngestJob(ctx, "job-first"); err != nil || exists {
		t.Fatalf("batch not cleaned up: %v %v", exists, err)
	}
}
