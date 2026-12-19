package qbit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
)

type fakeEnqueuer struct {
	st       *store.Store
	enqueued []string
}

func (f *fakeEnqueuer) EnqueueCompletedFile(ctx context.Context, path, filename string, size int64, digest, preDigest, targetCID, channel string) (*store.UploadTask, error) {
	t := &store.UploadTask{
		ID:        "up-" + filename,
		LocalPath: path,
		TargetCID: targetCID,
		Filename:  filename,
		Size:      size,
		SHA1:      digest,
		PreSHA1:   preDigest,
		Channel:   "auto",
		Status:    "queued",
	}
	if err := f.st.CreateUploadTask(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

func (f *fakeEnqueuer) Enqueue(id string) {
	f.enqueued = append(f.enqueued, id)
}

func testStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	v, err := secure.LoadOrCreate(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "test.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestMapRemotePathAndCollectMediaFiles(t *testing.T) {
	got, err := MapRemotePath("/downloads/Tulsa.King.S04E09", "/downloads", "/mnt/qb-downloads")
	if err != nil || got != "/mnt/qb-downloads/Tulsa.King.S04E09" {
		t.Fatalf("unexpected mapping: %q %v", got, err)
	}
	if _, err := MapRemotePath("/other/dir", "/downloads", "/mnt/qb-downloads"); err == nil {
		t.Fatal("expected out-of-root path rejection")
	}

	root := t.TempDir()
	// Normal movie + incomplete .!qB + incomplete subdir + nfo
	mustWrite := func(rel string, data []byte) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("Show.S04E09.2160p.mkv", []byte("video-payload"))
	mustWrite("Show.S04E10.2160p.mkv.!qB", []byte("incomplete-payload"))
	mustWrite("incomplete/Temp.mkv", []byte("temp-payload"))
	mustWrite("Show.nfo", []byte("<xml/>"))

	files, err := collectMediaFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Base(files[0]) != "Show.S04E09.2160p.mkv" {
		t.Fatalf("unexpected collected files: %#v", files)
	}
}

func TestQB531LifecycleTagUploadAnd3DayCleanup(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	localRoot := t.TempDir()
	epDir := filepath.Join(localRoot, "Tulsa.King.S04E09")
	if err := os.MkdirAll(epDir, 0o755); err != nil {
		t.Fatal(err)
	}
	epFile := filepath.Join(epDir, "Tulsa.King.S04E09.2160p.mkv")
	if err := os.WriteFile(epFile, []byte("real-mkv-bytes-for-sha1"), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var (
		addedTags      []string
		addedFileTags  []string
		deletedHashes  []string
		deletedFiles   bool
		torrents       []TorrentInfo
		failFirstAuth  = true
		hash           = "1cde9bd50fcdb11646149bef9a326b5cde5866fc"
		baseNow        = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	)

	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/auth/login":
			// Simulate qBittorrent 5.3.1 returning 204 No Content + QBT_SID cookie.
			http.SetCookie(w, &http.Cookie{Name: "QBT_SID_8070", Value: "sid-ok", Path: "/"})
			w.WriteHeader(http.StatusNoContent)
			return
		case "/api/v2/app/version":
			if failFirstAuth {
				failFirstAuth = false
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("v5.3.1"))
			return
		case "/api/v2/torrents/createTags", "/api/v2/torrents/createCategory":
			w.WriteHeader(http.StatusOK)
			return
		case "/api/v2/torrents/add":
			_ = r.ParseMultipartForm(4 << 20)
			addedFileTags = append(addedFileTags, r.FormValue("tags"))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
			return
		case "/api/v2/torrents/addTags":
			_ = r.ParseForm()
			addedTags = append(addedTags, r.FormValue("tags"))
			w.WriteHeader(http.StatusOK)
			return
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode(torrents)
			return
		case "/api/v2/torrents/delete":
			_ = r.ParseForm()
			deletedHashes = append(deletedHashes, r.FormValue("hashes"))
			deletedFiles = r.FormValue("deleteFiles") == "true"
			torrents = nil
			w.WriteHeader(http.StatusOK)
			return
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qbSrv.Close()

	jobs := organize.NewService(st, nil, nil, []byte("01234567890123456789012345678901"), organize.DirectoryConfig{InboxCID: "inbox-cid-1"})
	enq := &fakeEnqueuer{st: st}
	curNow := baseNow
	svc := &Service{
		Store:  st,
		Upload: enq,
		Jobs:   jobs,
		Now:    func() time.Time { return curNow },
	}

	// 1. Save config & check password masking
	saved, err := svc.SaveConfig(ctx, Config{
		Enabled:           true,
		URL:               qbSrv.URL,
		Username:          "admin",
		Password:          "qb-secret",
		Tag:               "115-direct",
		Category:          "115-direct",
		RemoteDownloadDir: "/downloads",
		LocalDownloadDir:  localRoot,
		AutoUpload:        true,
		CleanupAfterHours: 72,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.HasPassword || saved.Password != "" {
		t.Fatalf("expected password masked, got %+v", saved)
	}

	// 2. TestConnection verifies 5.3.1 login + 403 auto re-login retry
	health := svc.TestConnection(ctx, nil)
	if !health.OK || health.Version != "v5.3.1" || !health.LocalDirOK {
		t.Fatalf("unexpected health: %+v", health)
	}

	// 3. Submit torrent bytes -> must apply tag "115-direct"
	task, err := svc.SubmitTorrentBytes(ctx, "Tulsa King S04E09", "tk.torrent", []byte("d4:infod4:name4:testee"), hash, 1024, "rss:jackett", "", "inbox-cid-1")
	if err != nil {
		t.Fatal(err)
	}
	if task.Tag != "115-direct" || len(addedFileTags) != 1 || addedFileTags[0] != "115-direct" {
		t.Fatalf("expected tag 115-direct on add, got task=%+v addedFileTags=%v addedTags=%v", task, addedFileTags, addedTags)
	}

	// 4. Simulate completed torrent in qB -> Sync hashes SMB file & enqueues 115 upload
	mu.Lock()
	torrents = []TorrentInfo{{
		Hash:         hash,
		Name:         "Tulsa.King.S04E09",
		State:        "stalledUP",
		Progress:     1.0,
		TotalSize:    23,
		AmountLeft:   0,
		SavePath:     "/downloads",
		ContentPath:  "/downloads/Tulsa.King.S04E09",
		Category:     "115-direct",
		Tags:         "115-direct",
		CompletionOn: baseNow.Unix(),
	}}
	mu.Unlock()

	sum, err := svc.Sync(ctx)
	if err != nil || sum.Enqueued != 1 {
		t.Fatalf("expected 1 enqueued upload, got %+v err=%v", sum, err)
	}
	if len(enq.enqueued) != 1 || !strings.Contains(enq.enqueued[0], "Tulsa.King.S04E09.2160p.mkv") {
		t.Fatalf("unexpected enqueued upload tasks: %v", enq.enqueued)
	}

	// 5. Before upload completes, even after 4 days, MUST NOT delete torrent!
	curNow = baseNow.Add(96 * time.Hour)
	sum, err = svc.Sync(ctx)
	if err != nil || sum.Cleaned != 0 || len(deletedHashes) != 0 {
		t.Fatalf("must not clean before upload finishes: sum=%+v deleted=%v", sum, deletedHashes)
	}

	// 6. Mark upload completed -> task moves to uploaded with cleanup_at = completed_at + 72h
	curNow = baseNow.Add(1 * time.Hour)
	ut, err := st.GetUploadTask(ctx, enq.enqueued[0])
	if err != nil {
		t.Fatal(err)
	}
	ut.Status = "completed"
	if err := st.UpdateUploadTask(ctx, ut); err != nil {
		t.Fatal(err)
	}
	sum, err = svc.Sync(ctx)
	if err != nil || sum.Uploaded != 1 || sum.Cleaned != 0 {
		t.Fatalf("expected uploaded (not yet cleaned at +1h), got %+v", sum)
	}
	gotTask, err := st.GetQBTask(ctx, hash)
	if err != nil || gotTask.Status != "uploaded" || gotTask.CleanupAt == nil || !gotTask.CleanupAt.Equal(baseNow.Add(72*time.Hour)) {
		t.Fatalf("expected cleanup_at=+72h, got %+v", gotTask)
	}

	// 7. At +71h59m still seeding, NOT deleted
	curNow = baseNow.Add(71*time.Hour + 59*time.Minute)
	sum, err = svc.Sync(ctx)
	if err != nil || sum.Cleaned != 0 || len(deletedHashes) != 0 {
		t.Fatalf("should not clean before 72h: sum=%+v", sum)
	}

	// 8. At +72h -> auto-deletes torrent AND directory files via qB API!
	curNow = baseNow.Add(72 * time.Hour)
	sum, err = svc.Sync(ctx)
	if err != nil || sum.Cleaned != 1 || len(deletedHashes) != 1 || deletedHashes[0] != hash || !deletedFiles {
		t.Fatalf("expected auto-clean with deleteFiles=true at +72h, got sum=%+v deleted=%v deleteFiles=%v", sum, deletedHashes, deletedFiles)
	}
	gotTask, _ = st.GetQBTask(ctx, hash)
	if gotTask.Status != "cleaned" || gotTask.CleanedAt == nil {
		t.Fatalf("expected cleaned state, got %+v", gotTask)
	}
}
