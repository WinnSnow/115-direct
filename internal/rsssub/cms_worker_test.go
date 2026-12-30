package rsssub

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type cmsRig struct {
	t                                           *testing.T
	svc                                         *Service
	pan                                         *fakeCMSSyncPan
	srv                                         *httptest.Server
	db                                          string
	vault                                       *secure.Vault
	cfg                                         ExternalSourcesConfig
	work                                        *tmdb.Details
	probes, pending                             int
	posts, checks, indexed, receipt, httpStatus atomic.Int32
	hasSeven                                    atomic.Bool
}

func newCMSRig(t *testing.T) *cmsRig {
	t.Helper()
	r := &cmsRig{t: t, pan: &fakeCMSSyncPan{}, work: &tmdb.Details{Kind: "tv", ID: 223386, Title: "怒火救援", Year: 2026}}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/Users":
			r.checks.Add(1)
			fmt.Fprint(w, `[{"Id":"u"}]`)
		case "/Users/u/Items":
			if req.URL.Query().Get("IncludeItemTypes") == "Series" {
				fmt.Fprint(w, `{"Items":[{"Id":"s","ProviderIds":{"Tmdb":"223386"}}]}`)
				return
			}
			if req.URL.Query().Get("IncludeItemTypes") == "Movie" {
				fmt.Fprint(w, `{"Items":[]}`)
				return
			}
			eps := []map[string]any{{"ParentIndexNumber": 1, "IndexNumber": 1, "IsVirtualItem": true}}
			if n := r.indexed.Load(); n > 0 {
				eps = append(eps, map[string]any{"ParentIndexNumber": 1, "IndexNumber": 1, "IndexNumberEnd": n})
			}
			if r.hasSeven.Load() {
				eps = append(eps, map[string]any{"ParentIndexNumber": 1, "IndexNumber": 7})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": eps})
		case "/api/wx/message", "/api/cloud/add_share_down_by_token":
			r.posts.Add(1)
			if code := r.httpStatus.Load(); code > 0 {
				http.Error(w, "private-error", int(code))
				return
			}
			fmt.Fprint(w, `{"code":0}`)
		case "/api/share_down/list":
			fmt.Fprintf(w, `{"data":[{"share_id":"swpack01","share_pwd":"wrong","status":1},{"share_id":"swpack01","share_pwd":"abcd","status":%d}]}`, r.receipt.Load())
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(r.srv.Close)
	dir := t.TempDir()
	r.db = filepath.Join(dir, "db")
	var err error
	r.vault, err = secure.LoadOrCreate(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	r.restart()
	t.Cleanup(func() { _ = r.svc.Store.Close() })
	r.cfg = ExternalSourcesConfig{CMSEnabled: true, CMSAutoSyncEnabled: true, CMSMode: "wecom_forward",
		CMSForwardURL: r.srv.URL + "/api/wx/message", CMSWeComCorpID: "corp", CMSWeComToken: "secret-token",
		CMSWeComAESKey: strings.Repeat("A", 43), CMSJellyfinAPIKey: "secret-jf", CMSJellyfinURL: r.srv.URL}
	r.save()
	return r
}

func (r *cmsRig) save() {
	r.t.Helper()
	if _, err := r.svc.SaveExternalConfig(r.t.Context(), r.cfg); err != nil {
		r.t.Fatal(err)
	}
}

func (r *cmsRig) restart() {
	r.t.Helper()
	if r.svc != nil {
		if err := r.svc.Store.Close(); err != nil {
			r.t.Fatal(err)
		}
	}
	st, err := store.Open(r.db, r.vault)
	if err != nil {
		r.t.Fatal(err)
	}
	r.svc = NewService(st, r.pan, nil, r.srv.Client())
	r.svc.CMSJellyfinHTTP = r.srv.Client()
	r.svc.shareProbe = func(_ context.Context, url, pwd string) (ShareCheckStatus, bool) {
		if pwd != "abcd" || !strings.Contains(url, "swpack01") {
			r.t.Error("probe used wrong share or password")
		}
		r.probes++
		if r.probes <= r.pending {
			return ShareCheckStatus{Reason: "正在生成文件快照"}, true
		}
		return ShareCheckStatus{Alive: true}, false
	}
}

func (r *cmsRig) list(n int) []store.CMSSyncTask {
	r.t.Helper()
	list, total, err := r.svc.Store.ListCMSSyncTasks(r.t.Context(), 100, 0)
	if err != nil || total != n || len(list) != n {
		r.t.Fatalf("tasks=%+v total=%d want=%d err=%v", list, total, n, err)
	}
	raw, _ := json.Marshal(list)
	for _, secret := range []string{"abcd", "swpack01", "secret-token", "secret-jf", "password=", "archive-", "http://", "https://"} {
		if strings.Contains(string(raw), secret) {
			r.t.Fatal("sensitive sync metadata in task list")
		}
	}
	return list
}

func (r *cmsRig) step(id, want string) *store.CMSSyncTask {
	r.t.Helper()
	ctx := r.t.Context()
	prev, err := r.svc.Store.CMSSyncTask(ctx, id)
	if err != nil || prev.NextAt == nil {
		r.t.Fatalf("no due task to advance: %v", err)
	}
	at := prev.NextAt.Add(time.Millisecond)
	due, err := r.svc.Store.DueCMSSync(ctx, at)
	if err != nil || !strings.Contains(strings.Join(due, ","), id) {
		r.t.Fatalf("missing due id: %v", err)
	}
	job, err := r.svc.runCMSJob(ctx, id, at)
	if err != nil {
		r.t.Fatal(err)
	}
	if job.Status != want {
		r.t.Fatalf("got=%s (%s) want=%s", job.Status, job.Message, want)
	}
	return job
}

func (r *cmsRig) link(n int) store.MediaEntry {
	r.t.Helper()
	id := fmt.Sprintf("archive-%03d", n)
	if err := r.svc.Store.PutLink(r.t.Context(), store.MediaLink{RemoteID: id, Kind: "tv", TMDBID: 223386, Season: 1, Episode: n}); err != nil {
		r.t.Fatal(err)
	}
	return store.MediaEntry{RemoteID: id}
}

func (r *cmsRig) queue(n int) string {
	r.t.Helper()
	var media []store.MediaEntry
	for i := 1; i <= n; i++ {
		media = append(media, r.link(i))
	}
	r.svc.QueueCMSSync(r.t.Context(), &store.TransferJob{ID: "single", Source: "web"}, r.work, media)
	return r.list(1)[0].ID
}

func (r *cmsRig) qb(n int, sub string) (*store.QBTask, []*store.TransferJob) {
	r.t.Helper()
	ctx, st := r.t.Context(), r.svc.Store
	q := &store.QBTask{Hash: strings.Repeat("b", 40), SubscriptionID: sub}
	if err := st.PutQBTask(ctx, q); err != nil {
		r.t.Fatal(err)
	}
	var jobs []*store.TransferJob
	for i := 1; i <= n; i++ {
		id := fmt.Sprint(i)
		u := &store.UploadTask{ID: "up-" + id, RemoteID: "original-" + id, LocalPath: "/test/" + id, Status: "completed", SHA1: "sha-" + id}
		if err := st.CreateUploadTask(ctx, u); err != nil {
			r.t.Fatal(err)
		}
		if err := st.TrackQBIngestUpload(ctx, q.Hash, u.ID); err != nil {
			r.t.Fatal(err)
		}
		j := &store.TransferJob{ID: "job-" + id, Source: "local", Status: "completed"}
		if err := st.CreateUploadedJob(ctx, j, u.RemoteID); err != nil {
			r.t.Fatal(err)
		}
		jobs = append(jobs, j)
		q.UploadTaskIDs = append(q.UploadTaskIDs, u.ID)
	}
	return q, jobs
}

func TestCMSSyncQBManifestSnapshotRestartAndReceipts(t *testing.T) {
	r := newCMSRig(t)
	ctx := t.Context()
	r.pending = 6
	q, jobs := r.qb(7, "manual")
	// Same order as a rapid upload: before the manifest and out of order.
	notify := func(i int) { r.svc.QueueCMSSync(ctx, jobs[i-1], r.work, []store.MediaEntry{r.link(i)}) }
	notify(4)
	id := r.list(1)[0].ID
	r.step(id, "collecting")
	q.Status, q.TotalFiles, q.UploadedFiles = "uploaded", 7, 7
	if err := r.svc.Store.PutQBTask(ctx, q); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{3, 2, 1, 7, 6} {
		notify(i)
	}
	// Even a completed job without the final callback must stop the batch.
	if reports, err := r.svc.Store.ClaimQBIngestReports(ctx, time.Now()); err != nil || len(reports) != 1 {
		t.Fatalf("notification changed: %v", err)
	}
	r.step(id, "collecting")
	if r.checks.Load() != 0 || len(r.pan.shareCalls) != 0 {
		t.Fatal("published before all callbacks")
	}
	r.restart()
	notify(5)
	notify(4)
	for i := 0; i < 6; i++ {
		if i == 2 {
			r.restart()
		}
		r.step(id, "snapshot")
		if r.posts.Load() != 0 || len(r.pan.shareCalls) != 1 {
			t.Fatal("premature POST or created more than one share")
		}
		if active, _ := r.svc.Store.IsDedupActiveTTL(ctx, "cmssync:tv:223386:S01E01", CMSSyncDedupTTL); active {
			t.Fatal("claimed an unsent episode")
		}
	}
	want := []string{"archive-001", "archive-002", "archive-003", "archive-004", "archive-005", "archive-006", "archive-007"}
	if !reflect.DeepEqual(r.pan.shareCalls[0], want) || r.pan.durations[0] != 1 {
		t.Fatal("wrong files or share duration")
	}
	out := r.step(id, "submitted")
	if r.posts.Load() != 1 || out.FileCount != 7 || !strings.Contains(out.Title, "S01E01-E07") {
		t.Fatal("wrong submission")
	}
	r.restart()
	r.step(id, "submitted") // nonmatching password is not a successful receipt
	r.receipt.Store(1)
	r.indexed.Store(6)
	r.step(id, "transferred")
	r.indexed.Store(7)
	out = r.step(id, "indexed")
	notify(7)
	if r.list(1)[0].NextAt != nil || out.Data.ShareURL != "" || len(r.pan.shareCalls) != 1 || r.posts.Load() != 1 {
		t.Fatal("replayed or retained completed share")
	}
}

func TestCMSSyncMissingOnlyNoOpAndPendingMatch(t *testing.T) {
	r := newCMSRig(t)
	ctx, st := t.Context(), r.svc.Store
	r.hasSeven.Store(true)
	q, jobs := r.qb(8, "manual")
	q.Status, q.TotalFiles = "uploaded", 8
	if err := st.PutQBTask(ctx, q); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 7; i++ {
		r.svc.QueueCMSSync(ctx, jobs[i-1], r.work, []store.MediaEntry{r.link(i)})
	}
	jobs[7].Status = "waiting_match"
	if err := st.UpdateJob(ctx, jobs[7]); err != nil {
		t.Fatal(err)
	}
	id := r.list(1)[0].ID
	r.step(id, "collecting")
	jobs[7].Status = "completed"
	if err := st.UpdateJob(ctx, jobs[7]); err != nil {
		t.Fatal(err)
	}
	r.svc.QueueCMSSync(ctx, jobs[7], r.work, nil)
	r.step(id, "submitted")
	if len(r.pan.shareCalls) != 1 || len(r.pan.shareCalls[0]) != 6 || r.pan.shareCalls[0][5] != "archive-006" {
		t.Fatal("already indexed or skipped episode included")
	}
}

func TestCMSSyncDefiniteFailureAndAdminRetry(t *testing.T) {
	r := newCMSRig(t)
	id := r.queue(3)
	r.receipt.Store(2)
	for i := 0; i < 3; i++ {
		r.step(id, "submitted")
		want := "retrying"
		if i == 2 {
			want = "failed"
		}
		r.step(id, want)
		if active, _ := r.svc.Store.IsDedupActiveTTL(t.Context(), "cmssync:tv:223386:S01E01", CMSSyncDedupTTL); active {
			t.Fatal("failed receipt kept a dedup key")
		}
	}
	if r.list(1)[0].NextAt != nil {
		t.Fatal("unbounded retry")
	}
	r.restart()
	r.indexed.Store(2)
	r.receipt.Store(1)
	if err := r.svc.RetryCMSSync(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.RetryCMSSync(t.Context(), id, false); err == nil {
		t.Fatal("accepted duplicate admin retry")
	}
	out := r.step(id, "submitted")
	if out.FileCount != 1 || !strings.Contains(out.Title, "S01E03") {
		t.Fatal("manual retry didn't recheck missing episodes")
	}
	r.step(id, "transferred")
	r.indexed.Store(3)
	r.step(id, "indexed")
}

func TestCMSSyncUncertainNeverBlindlyResends(t *testing.T) {
	r := newCMSRig(t)
	r.httpStatus.Store(502)
	id := r.queue(2)
	for i := 0; i < 12; i++ {
		r.step(id, "verifying")
	}
	r.step(id, "unconfirmed")
	if err := r.svc.RetryCMSSync(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	r.step(id, "verifying")
	r.indexed.Store(2)
	r.step(id, "indexed")
	if r.posts.Load() != 1 || len(r.pan.shareCalls) != 1 {
		t.Fatal("repeated POST on unknown delivery")
	}
}

func TestCMSSyncRespectPreferencesAfterEnqueue(t *testing.T) {
	for _, mode := range []string{"off", "target", "disabled", "subscription"} {
		t.Run(mode, func(t *testing.T) {
			r := newCMSRig(t)
			r.pending = 1
			var id string
			sub := &store.RSSSubscription{ID: "sub1", DeliveryTarget: "both", Enabled: true, TMDBKind: "tv", TMDBID: 223386}
			if mode == "subscription" {
				r.cfg.CMSAutoSyncEnabled = false
				r.save()
				if err := r.svc.Store.PutRSSSubscription(t.Context(), sub); err != nil {
					t.Fatal(err)
				}
				q, jobs := r.qb(1, "sub1")
				q.TotalFiles, q.Status = 1, "uploaded"
				if err := r.svc.Store.PutQBTask(t.Context(), q); err != nil {
					t.Fatal(err)
				}
				r.svc.QueueCMSSync(t.Context(), jobs[0], r.work, []store.MediaEntry{r.link(1)})
				id = r.list(1)[0].ID
			} else {
				id = r.queue(1)
			}
			r.step(id, "snapshot")
			switch mode {
			case "off":
				r.cfg.CMSAutoSyncEnabled = false
			case "target":
				r.cfg.CMSForwardURL += "/changed"
			case "disabled":
				r.cfg.CMSEnabled = false
			case "subscription":
				sub.DeliveryTarget = "115"
				if err := r.svc.Store.PutRSSSubscription(t.Context(), sub); err != nil {
					t.Fatal(err)
				}
			}
			r.save()
			r.step(id, "stopped")
			if r.posts.Load() != 0 {
				t.Fatal("ignored changed policy")
			}
		})
	}
}

func TestCMSSyncChunkDedupOnlyCoversSubmittedFiles(t *testing.T) {
	r := newCMSRig(t)
	id := r.queue(101)
	r.step(id, "submitted")
	if active, _ := r.svc.Store.IsDedupActiveTTL(t.Context(), "cmssync:tv:223386:S01E101", CMSSyncDedupTTL); active {
		t.Fatal("truncated episode marked sent")
	}
	for _, row := range r.list(2) {
		if row.ID != id {
			r.step(row.ID, "submitted")
		}
	}
	if r.posts.Load() != 2 || len(r.pan.shareCalls) != 2 || len(r.pan.shareCalls[0]) != 100 || !reflect.DeepEqual(r.pan.shareCalls[1], []string{"archive-101"}) {
		t.Fatal("wrong pack boundary")
	}
}

func TestCMSSyncTransientIsNotProofOfReadiness(t *testing.T) {
	r := newCMSRig(t)
	id := r.queue(1)
	r.svc.shareProbe = func(context.Context, string, string) (ShareCheckStatus, bool) {
		return ShareCheckStatus{Alive: true}, true
	}
	for range cmsBackoff {
		r.step(id, "snapshot")
	}
	r.step(id, "failed")
	if r.posts.Load() != 0 || len(r.pan.shareCalls) != 1 {
		t.Fatal("transient share was sent or recreated")
	}
	r.restart()
	if err := r.svc.RetryCMSSync(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	r.step(id, "submitted")
	if len(r.pan.shareCalls) != 1 {
		t.Fatal("manual retry did not reuse unexpired snapshot")
	}
}

func TestCMSSyncWorkerStartsAndStops(t *testing.T) {
	r := newCMSRig(t)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.svc.RunCMSSync(ctx)
	}()
	defer func() {
		stop()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("worker did not exit on cancellation")
		}
	}()
	id := r.queue(2)
	deadline := time.After(12 * time.Second)
	for {
		row, err := r.svc.Store.CMSSyncTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if row.Status == "submitted" {
			if row.FileCount != 2 || r.posts.Load() != 1 || row.NextAt == nil {
				t.Fatal("worker did not schedule receipt verification")
			}
			return
		}
		select {
		case <-deadline:
			t.Fatalf("worker stalled: %s", row.Status)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func TestCMSSyncInterruptedSendAndVerifyOnlyNeverRedeliver(t *testing.T) {
	r := newCMSRig(t)
	id := r.queue(1)
	ctx := t.Context()
	// Simulate a crash after the durable intent but before the HTTP outcome
	// was saved. Neither restart nor "verify only" authorizes another POST.
	task, err := r.svc.Store.CMSSyncTask(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	task.Data.ShareURL = "https://115cdn.com/s/swpack01?password=abcd"
	task.Data.SentAt = now
	task.Data.Episodes = []store.CMSEpisode{{Season: 1, Episode: 1}}
	task.Data.DedupKeys = []string{"cmssync:tv:223386:S01E01"}
	cmsState(task, "sending", "正在提交 CMS", now)
	if err := r.svc.Store.SaveCMSSyncTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	r.restart()
	for range 11 {
		r.step(id, "verifying")
	}
	r.step(id, "unconfirmed")
	if err := r.svc.RetryCMSSync(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	r.receipt.Store(2)
	out := r.step(id, "unconfirmed")
	if out.NextAt != nil || r.posts.Load() != 0 || len(r.pan.shareCalls) != 0 {
		t.Fatal("verification queued another delivery")
	}
	if active, err := r.svc.Store.IsDedupActiveTTL(ctx, task.Data.DedupKeys[0], CMSSyncDedupTTL); !active || err != nil {
		t.Fatal("released reservation without confirmation")
	}
	if err := r.svc.RetryCMSSync(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	r.step(id, "submitted")
	if r.posts.Load() != 1 || len(r.pan.shareCalls) != 1 {
		t.Fatal("confirmed repair must send once")
	}
}

func TestCMSSyncOnlyChecksReadOnlyReceiptEndpoint(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		ok     bool
	}{
		{403, `{"data":[]}`, false},
		{200, `<html>login</html>`, false},
		{200, `{"code":403,"data":[]}`, false},
		{200, `{}`, false},
		{200, `{"code":200,"data":[],"total":0}`, true},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/api/share_down/list" {
				t.Error("test connection submitted a transfer")
			}
			w.WriteHeader(tc.status)
			fmt.Fprint(w, tc.body)
		}))
		c := ExternalSourcesConfig{CMSMode: "wecom_forward", CMSForwardURL: srv.URL + "/api/wx/message", CMSWeComCorpID: "corp", CMSWeComToken: "secret", CMSWeComAESKey: strings.Repeat("A", 43)}
		got := CheckCMSPushConfig(t.Context(), srv.Client(), c)
		srv.Close()
		if got.OK != tc.ok {
			t.Errorf("unexpected health for %d %q: %+v", tc.status, tc.body, got)
		}
	}
}
