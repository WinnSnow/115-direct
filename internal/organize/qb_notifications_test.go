package organize

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type qbReceipt struct{ category, key, title, body string }

func captureQBReceipts(s *Service) *[]qbReceipt {
	var out []qbReceipt
	s.Alert = func(_ context.Context, category, key string, msg notice.Message) {
		out = append(out, qbReceipt{category, key, msg.Title, msg.Body})
	}
	return &out
}

func flushQB(t *testing.T, s *Service, now time.Time) {
	t.Helper()
	if err := s.flushQBIngestNotices(t.Context(), now); err != nil {
		t.Fatal(err)
	}
}

func TestQBIngestSevenFilesOneReceiptAfterArchival(t *testing.T) {
	ctx := t.Context()
	s, c, base := modernFixture(t)
	pan := &copyingPan{reconcilePan: base}
	s.Pan = pan
	notes := captureQBReceipts(s)
	var cms []string
	s.OnOrganized = func(_ context.Context, _ *store.TransferJob, _ *tmdb.Details, media []store.MediaEntry) {
		cms = append(cms, media[0].RemoteID)
	}
	d := &tmdb.Details{ID: 229192, Kind: "tv", Title: "小城良方", Year: 2026, OriginalLanguage: "zh",
		GenreIDs: []int{16}, Seasons: []tmdb.SeasonSummary{{Number: 1, EpisodeCount: 29}}}
	start := time.Now().Add(-2 * time.Minute)
	q := &store.QBTask{Hash: strings.Repeat("a", 40), Title: "Small Town Remedy S01 2026", CompletedAt: &start}
	if err := s.Store.PutQBTask(ctx, q); err != nil {
		t.Fatal(err)
	}
	var jobs []*store.TransferJob
	for i := 1; i <= 7; i++ {
		name := fmt.Sprintf("Small.Town.Remedy.S01E%02d.2160p.mkv", i)
		remote := fmt.Sprintf("original-%d", i)
		at := time.Now().UTC()
		u := &store.UploadTask{ID: fmt.Sprintf("up-%d", i), RemoteID: remote, Filename: name, Size: 1 << 30,
			Status: "uploading", FinishedAt: &at, TargetCID: "inbox", SHA1: fmt.Sprintf("%040X", i)}
		base.children["inbox"] = append(base.children["inbox"], pan115.Entry{
			ID: remote, Name: name, ParentID: "inbox", Size: u.Size, SHA1: u.SHA1, PickCode: "pick-" + remote,
		})
		if err := s.Store.CreateUploadTask(ctx, u); err != nil {
			t.Fatal(err)
		}
		if err := s.Store.TrackQBIngestUpload(ctx, q.Hash, u.ID); err != nil {
			t.Fatal(err)
		}
		q.UploadTaskIDs = append(q.UploadTaskIDs, u.ID)
		if err := s.IngestUploaded(ctx, &pan115.UploadResult{
			RemoteID: remote, PickCode: "pick-" + remote, SHA1: u.SHA1, Size: u.Size,
		}, name); err != nil {
			t.Fatal(err)
		}
		u.Status = "completed"
		if err := s.Store.UpdateUploadTask(ctx, u); err != nil {
			t.Fatal(err)
		}
		select {
		case id := <-s.queue:
			j, err := s.Store.GetJob(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			jobs = append(jobs, j)
		default:
			t.Fatal("missing local organization job")
		}
	}
	// Finish out of order, including a rapid upload before the manifest is durable.
	for n, i := range []int{4, 2, 1, 5, 7, 6, 3} {
		if n == 1 {
			q.Status, q.TotalFiles = "uploaded", 7
			if err := s.Store.PutQBTask(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		j := jobs[i-1]
		remote := fmt.Sprintf("original-%d", i)
		r := OrganizeRequest{IDs: []string{remote}, Kind: d.Kind, TMDBID: d.ID}
		if err := s.finishModern(ctx, c, j, r, d, func(err error) error { return err }); err != nil {
			t.Fatal(err)
		}
		if j.Status != "completed" || cms[n] != "copy-"+remote {
			t.Fatalf("episode %d not archived and synced individually", i)
		}
		flushQB(t, s, time.Now())
		if n < 6 && len(*notes) != 0 {
			t.Fatalf("premature receipt: %+v", *notes)
		}
	}
	if len(*notes) != 1 || len(cms) != 7 || pan.copies != 7 {
		t.Fatalf("receipts=%+v cms=%d copies=%d", *notes, len(cms), pan.copies)
	}
	got := (*notes)[0]
	if got.category != "ingest_done" || got.key != "done:qb:"+q.Hash || got.title != "qB 入库完成" {
		t.Fatalf("wrong event: %+v", got)
	}
	for _, want := range []string{"《小城良方》（2026） 第 1 季第 1–7 集 · 4K", "新增 7 集", "7.00 GiB", "耗时", "来源 qB"} {
		if !strings.Contains(got.body, want) {
			t.Fatalf("missing %s: %s", want, got.body)
		}
	}
	if strings.Contains(got.body, "全季") {
		t.Fatal("seven of 29 episodes is not a whole season")
	}
	// Replaying a callback and restarting the service cannot replay the message.
	s.notifyOrganized(ctx, jobs[0], d, []store.MediaEntry{{Name: "Original.S01E01.mkv"}})
	again := &Service{Store: s.Store, Alert: s.Alert}
	flushQB(t, again, time.Now().Add(24*time.Hour))
	if len(*notes) != 1 {
		t.Fatal("replayed batch receipt")
	}
}

func seedQBNoticeJobs(t *testing.T, s *Service, hash string, states ...string) []*store.TransferJob {
	t.Helper()
	ctx := t.Context()
	q := &store.QBTask{Hash: hash, Status: "uploading", Title: "小城良方 S01 2026", TotalFiles: len(states)}
	if err := s.Store.PutQBTask(ctx, q); err != nil {
		t.Fatal(err)
	}
	jobs := make([]*store.TransferJob, len(states))
	for i, state := range states {
		key := fmt.Sprintf("%s-%02d", hash, i+1)
		u := &store.UploadTask{ID: "up-" + key, RemoteID: "remote-" + key, Filename: fmt.Sprintf("Show.S01E%02d.1080p.mkv", i+1), Status: "completed", SHA1: key}
		if state == "upload_failed" {
			u.Status, u.RemoteID = "retry", ""
		}
		if err := s.Store.CreateUploadTask(ctx, u); err != nil {
			t.Fatal(err)
		}
		q.UploadTaskIDs = append(q.UploadTaskIDs, u.ID)
		if err := s.Store.TrackQBIngestUpload(ctx, q.Hash, u.ID); err != nil {
			t.Fatal(err)
		}
		if state == "reused" || state == "upload_failed" {
			continue
		}
		j := &store.TransferJob{ID: "job-" + key, Source: "local", Status: state, Title: u.Filename}
		if err := s.Store.CreateUploadedJob(ctx, j, u.RemoteID); err != nil {
			t.Fatal(err)
		}
		jobs[i] = j
	}
	if err := s.Store.PutQBTask(ctx, q); err != nil {
		t.Fatal(err)
	}
	return jobs
}

func saveQBPlan(t *testing.T, s *Service, j *store.TransferJob, ep, end, count, quality int, skip string) {
	t.Helper()
	d := &tmdb.Details{ID: 77, Title: "小城良方", Kind: "tv", Year: 2026, Seasons: []tmdb.SeasonSummary{{Number: 1, EpisodeCount: count}}}
	link := store.MediaLink{Kind: d.Kind, TMDBID: d.ID, Season: 1, Episode: ep, EpisodeEnd: end, Quality: store.Quality{Resolution: quality}}
	p := OrganizePlan{Details: d, Items: []PlanItem{{Link: link, Skip: skip}}}
	if err := s.Store.PutSetting(t.Context(), "organize_plan:"+j.ID, p); err != nil {
		t.Fatal(err)
	}
}

func TestQBIngestPartialFailureSkipAndRetryDelta(t *testing.T) {
	ctx := t.Context()
	s := NewService(reconcileStore(t), nil, nil, nil, DirectoryConfig{})
	notes := captureQBReceipts(s)
	jobs := seedQBNoticeJobs(t, s, "pack", "completed", "completed", "failed", "waiting_match", "completed", "reused", "upload_failed")
	saveQBPlan(t, s, jobs[4], 5, 5, 7, 1080, "已完成相同整理")
	jobs[2].Error = "timeout /private/path"
	s.notifyFailure(jobs[2])
	s.notifyWaitingMatch(ctx, jobs[3], nil)
	if len(*notes) != 0 {
		t.Fatal("per-episode failure leaked before batch")
	}
	flushQB(t, s, time.Now())
	flushQB(t, s, time.Now().Add(time.Hour))
	if len(*notes) != 1 || (*notes)[0].category != "organize_fail" {
		t.Fatalf("unexpected failure reports: %+v", *notes)
	}
	body := (*notes)[0].body
	for _, want := range []string{"第 1 季第 1–2 集", "新增 2 集", "整理失败：第 1 季第 3 集", "待匹配：第 1 季第 4 集", "已跳过：第 1 季第 5–6 集", "上传失败：第 1 季第 7 集", "手动匹配", "重试上传"} {
		if !strings.Contains(body, want) || strings.Contains(body, "private") {
			t.Fatalf("missing %q: %q", want, body)
		}
	}

	if err := s.Retry(ctx, jobs[2].ID); err != nil {
		t.Fatal(err)
	}
	flushQB(t, s, time.Now())
	jobs[2].Status = "completed"
	if err := s.Store.UpdateJob(ctx, jobs[2]); err != nil {
		t.Fatal(err)
	}
	flushQB(t, s, time.Now())
	flushQB(t, s, time.Now().Add(time.Hour))
	if len(*notes) != 2 {
		t.Fatalf("repeated progress or missing recovery: %+v", *notes)
	}
	got := (*notes)[1]
	if got.title != "qB 补充入库" || got.category != "ingest_done" || !strings.Contains(got.body, "第 1 季第 3 集") ||
		!strings.Contains(got.body, "新增 1 集") || strings.Contains(got.body, "1–2") || strings.Contains(got.body, "待匹配") {
		t.Fatalf("recovery must be a delta: %+v", got)
	}
}

func TestQBIngestIdleReportAndFinalDelta(t *testing.T) {
	s := &Service{Store: reconcileStore(t)}
	notes := captureQBReceipts(s)
	jobs := seedQBNoticeJobs(t, s, "slow", "completed", "queued", "organizing")
	last := jobs[2].UpdatedAt
	flushQB(t, s, last.Add(15*time.Minute-time.Second))
	if len(*notes) != 0 {
		t.Fatal("premature progress report")
	}
	flushQB(t, s, last.Add(15*time.Minute))
	again := &Service{Store: s.Store, Alert: s.Alert}
	flushQB(t, again, last.Add(24*time.Hour))
	if len(*notes) != 1 || (*notes)[0].title != "qB 入库进度" || !strings.Contains((*notes)[0].body, "仍在处理：第 1 季第 2–3 集") {
		t.Fatalf("expected exactly one idle update: %+v", *notes)
	}
	for _, j := range jobs[1:] {
		j.Status = "completed"
		if err := s.Store.UpdateJob(t.Context(), j); err != nil {
			t.Fatal(err)
		}
		flushQB(t, again, time.Now())
	}
	if len(*notes) != 2 || !strings.Contains((*notes)[1].body, "第 1 季第 2–3 集") || !strings.Contains((*notes)[1].body, "新增 2 集") {
		t.Fatalf("wrong final progress delta: %+v", *notes)
	}
}

func TestQBIngestKeepsHashesAndActualEpisodesSeparate(t *testing.T) {
	s := &Service{Store: reconcileStore(t)}
	notes := captureQBReceipts(s)
	for _, hash := range []string{"a", "b", "c"} {
		jobs := seedQBNoticeJobs(t, s, hash, "completed", "completed", "completed")
		end := map[string]int{"a": 4, "b": 5, "c": 3}[hash]
		saveQBPlan(t, s, jobs[0], 1, 2, 4, 2160, "")
		saveQBPlan(t, s, jobs[1], 3, 3, 4, 1080, "")
		saveQBPlan(t, s, jobs[2], end, end, 4, 1080, "")
	}
	flushQB(t, s, time.Now())
	if len(*notes) != 3 {
		t.Fatalf("different torrents with the same name merged: %+v", *notes)
	}
	for i, note := range *notes {
		if note.key != "done:qb:"+[]string{"a", "b", "c"}[i] || !strings.Contains(note.body, "第 1 季第 1–2 集 · 4K") ||
			!strings.Contains(note.body, []string{"第 3–4 集 · 1080P", "第 3、5 集 · 1080P", "第 3 集 · 1080P"}[i]) ||
			strings.Contains(note.body, "全季齐全") != (i == 0) || !strings.Contains(note.body, []string{"新增 4 集", "新增 4 集", "新增 3 集"}[i]) {
			t.Fatalf("wrong season coverage, dedup or quality: %+v", note)
		}
	}
}

func TestQBIngestUnnumberedAndPersonalNotice(t *testing.T) {
	ctx := t.Context()
	s := &Service{Store: reconcileStore(t)}
	jobs := seedQBNoticeJobs(t, s, "pack", "queued", "queued")
	notes := captureQBReceipts(s)
	var personal string
	s.Notify = func(_ context.Context, recipient string, msg notice.Message) { personal = recipient + ":" + msg.Text() }
	jobs[0].Sender = "user1"
	d := &tmdb.Details{Kind: "tv", Title: "小城良方"}
	media := []store.MediaEntry{{Name: "Show.S01E03.mkv"}}
	s.notifyOrganized(ctx, jobs[0], d, media)
	s.notifyOrganized(ctx, &store.TransferJob{Source: "local", ID: "local"}, d, media)
	if !strings.HasPrefix(personal, "user1:") || !strings.Contains(personal, "第 3 集") || len(*notes) != 1 || (*notes)[0].key != "done:local" {
		t.Fatalf("non-batch notices changed: %q %+v", personal, *notes)
	}
	_, msg := s.qbIngestNotice(ctx, store.QBIngestReport{
		Title: "小城良方 S01 jackett_apikey=private", Files: []store.QBIngestFile{
			{Status: "completed", Filename: "Show.1080p.mkv"}, {Status: "completed", Filename: "Show.1080p.mp4"},
		},
	})
	body := msg.Body
	if !strings.Contains(body, "新增 2 个视频") || strings.Contains(body, "private") || strings.Contains(body, "第 1") || strings.Contains(body, "全季") {
		t.Fatalf("invented episode range or leaked credentials: %q", body)
	}
}

func TestQBIngestLoopRecoversAndWakesOnCompletion(t *testing.T) {
	s := NewService(reconcileStore(t), nil, nil, nil, DirectoryConfig{})
	seedQBNoticeJobs(t, s, "ready", "completed", "completed")
	pending := seedQBNoticeJobs(t, s, "pending", "completed", "queued")
	ctx, cancel := context.WithCancel(t.Context())
	received := make(chan string, 3)
	s.Alert = func(ctx context.Context, _, key string, _ notice.Message) {
		// Delivery must not hold a transaction on the single SQLite connection.
		if _, err := s.Store.GetQBTask(ctx, strings.TrimPrefix(key, "done:qb:")); err != nil {
			t.Errorf("notification before commit: %v", err)
		}
		received <- key
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.qbIngestNoticeLoop(ctx)
	}()
	defer func() { cancel(); <-done }()
	check := func(want string) {
		t.Helper()
		select {
		case key := <-received:
			if key != "done:qb:"+want {
				t.Fatalf("unexpected notification key %s", key)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("missing batch %s", want)
		}
	}
	check("ready")
	j := pending[1]
	j.Status = "completed"
	if err := s.Store.UpdateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	s.notifyOrganized(ctx, j, &tmdb.Details{Kind: "tv"}, []store.MediaEntry{{Name: j.Title}})
	check("pending")
}

func TestQBIngestPartialScanFailureAndManifestRetry(t *testing.T) {
	ctx := t.Context()
	s := &Service{Store: reconcileStore(t)}
	notes := captureQBReceipts(s)
	seedQBNoticeJobs(t, s, "scan", "completed")
	q, err := s.Store.GetQBTask(ctx, "scan")
	if err != nil {
		t.Fatal(err)
	}
	// The next file failed to hash. No final manifest was committed.
	ids := q.UploadTaskIDs
	q.Status, q.UploadTaskIDs = "failed", nil
	if err := s.Store.PutQBTask(ctx, q); err != nil {
		t.Fatal(err)
	}
	flushQB(t, s, time.Now())
	if len(*notes) != 1 || !strings.Contains((*notes)[0].body, "第 1 季第 1 集") ||
		!strings.Contains((*notes)[0].body, "重试上传") || (*notes)[0].title == "qB 入库完成" {
		t.Fatalf("lost partial scan or announced success: %+v", *notes)
	}
	q.Status = "downloading"
	if err := s.Store.PutQBTask(ctx, q); err != nil {
		t.Fatal(err)
	}
	u := &store.UploadTask{ID: "retry", RemoteID: "remote", Filename: "Show.S01E02.mkv", SHA1: "retry", Status: "completed"}
	if err := s.Store.CreateUploadTask(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.TrackQBIngestUpload(ctx, q.Hash, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.CreateUploadedJob(ctx, &store.TransferJob{ID: "j", Source: "local", Status: "completed"}, u.RemoteID); err != nil {
		t.Fatal(err)
	}
	q.Status, q.UploadTaskIDs = "uploaded", append(ids, u.ID)
	if err := s.Store.PutQBTask(ctx, q); err != nil {
		t.Fatal(err)
	}
	flushQB(t, s, time.Now())
	if len(*notes) != 2 || (*notes)[1].title != "qB 补充入库" || !strings.Contains((*notes)[1].body, "第 1 季第 2 集") {
		t.Fatalf("wrong scan retry receipt: %+v", *notes)
	}
}

func TestQBIngestPosterOnlyForOneCompletedWork(t *testing.T) {
	ctx := t.Context()
	s := &Service{Store: reconcileStore(t)}
	var r store.QBIngestReport
	for i, id := range []int64{77, 77, 88} {
		jobID := fmt.Sprintf("job%d", i)
		d := &tmdb.Details{Kind: "tv", ID: id, Title: "小城良方", Year: 2026, BackdropPath: "/back.jpg"}
		if i == 1 {
			d.PosterPath = "/poster.jpg"
		}
		p := OrganizePlan{Details: d, Items: []PlanItem{{}}}
		if err := s.Store.PutSetting(ctx, "organize_plan:"+jobID, p); err != nil {
			t.Fatal(err)
		}
		r.Files = append(r.Files, store.QBIngestFile{JobID: jobID, Status: "completed", Filename: fmt.Sprintf("Show.S01E%02d.mkv", i+1)})
	}
	if _, mixed := s.qbIngestNotice(ctx, r); mixed.Artwork != (notice.Artwork{}) {
		t.Fatal("mixed batch picked a single poster")
	}
	r.Files = r.Files[:2]
	if _, single := s.qbIngestNotice(ctx, r); single.Artwork.PosterPath != "/poster.jpg" || single.Artwork.TMDBID != 77 || !strings.Contains(single.Body, "新增 2 集") {
		t.Fatalf("missing grouped receipt: %+v", single)
	}
	r.Files[0].Status = "failed"
	if _, failed := s.qbIngestNotice(ctx, r); failed.Artwork != (notice.Artwork{}) {
		t.Fatal("issue report should stay text-only")
	}
}
