package qbit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
)

// Finish an upload and its local job synchronously inside Enqueue to exercise
// the fastest possible receipt, before qB has published any upload IDs.
type rapidEnqueuer struct {
	*fakeEnqueuer
	finish func(string)
}

func (u *rapidEnqueuer) Enqueue(id string) {
	u.fakeEnqueuer.Enqueue(id)
	u.finish(id)
}

func TestQBSyncBindsBatchBeforeFirstRapidUpload(t *testing.T) {
	for _, count := range []int{1, 7} {
		t.Run(fmt.Sprintf("%d videos", count), func(t *testing.T) {
			ctx, st, local := t.Context(), testStore(t), t.TempDir()
			for i := 1; i <= count; i++ {
				name := fmt.Sprintf("Show.S01E%02d.mkv", i)
				if err := os.WriteFile(filepath.Join(local, name), []byte(name), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(local, "show.nfo"), []byte("nfo"), 0600); err != nil {
				t.Fatal(err)
			}
			hash := strings.Repeat("a", 40)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v2/auth/login" {
					http.SetCookie(w, &http.Cookie{Name: "SID", Value: "test", Path: "/"})
					w.WriteHeader(204)
					return
				}
				_ = json.NewEncoder(w).Encode([]TorrentInfo{
					{Hash: hash, Name: "Show", Tags: "115-direct", State: "uploading", Progress: 1, ContentPath: "/downloads"},
				})
			}))
			defer server.Close()
			jobs := organize.NewService(st, nil, nil, nil, organize.DirectoryConfig{InboxCID: "inbox", PendingPath: t.TempDir()})
			s := NewService(st, nil, jobs)
			cfg := DefaultConfig()
			cfg.Enabled, cfg.URL, cfg.LocalDownloadDir = true, server.URL, local
			if _, err := s.SaveConfig(ctx, cfg); err != nil {
				t.Fatal(err)
			}
			uploads := &rapidEnqueuer{fakeEnqueuer: &fakeEnqueuer{st: st}}
			uploads.finish = func(id string) {
				u, err := st.GetUploadTask(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				now := time.Now().UTC()
				u.Status, u.RemoteID, u.FinishedAt = "uploading", "remote-"+id, &now
				if err := st.UpdateUploadTask(ctx, u); err != nil {
					t.Fatal(err)
				}
				if err := jobs.IngestUploaded(ctx, &pan115.UploadResult{RemoteID: u.RemoteID, SHA1: u.SHA1}, u.Filename); err != nil {
					t.Fatal(err)
				}
				current, err := st.QueuedJobs(ctx)
				if err != nil || len(current) != 1 {
					t.Fatalf("queued jobs=%d err=%v", len(current), err)
				}
				j := &current[0]
				if source, err := st.CMSSyncQBSource(ctx, j.ID); err != nil || source.Hash != hash {
					t.Fatalf("missing exact qB source before manifest: %+v err=%v", source, err)
				}
				if grouped, err := st.IsQBIngestJob(ctx, j.ID); err != nil || grouped != (count > 1) {
					t.Fatalf("expected batch=%v got=%v err=%v", count > 1, grouped, err)
				}
				u.Status, j.Status = "completed", "completed"
				if err := st.UpdateUploadTask(ctx, u); err != nil {
					t.Fatal(err)
				}
				if err := st.UpdateJob(ctx, j); err != nil {
					t.Fatal(err)
				}
				if notes, err := st.ClaimQBIngestReports(ctx, time.Now()); err != nil || len(notes) != 0 {
					t.Fatalf("premature report count=%d err=%v", len(notes), err)
				}
			}
			s.Upload = uploads
			var events []string
			s.Alert = func(_ context.Context, cat, _ string, _ notice.Message) { events = append(events, cat) }
			if _, err := s.Sync(ctx); err != nil {
				t.Fatal(err)
			}
			if len(uploads.enqueued) != count || strings.Join(events, ",") != "qb_download_done,qb_upload_done" {
				t.Fatalf("uploads=%d events=%v", len(uploads.enqueued), events)
			}
			reports, err := st.ClaimQBIngestReports(ctx, time.Now().Add(-15*time.Minute))
			if err != nil || (count == 1 && len(reports) != 0) || (count > 1 && (len(reports) != 1 || reports[0].Hash != hash || len(reports[0].Files) != count)) {
				t.Fatalf("wrong reports: %+v err=%v", reports, err)
			}
		})
	}
}
