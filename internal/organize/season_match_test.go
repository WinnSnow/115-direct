package organize

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func seasonFixture(t *testing.T) (*Service, DirectoryConfig, *copyingPan, *atomic.Int32) {
	t.Helper()
	s, c, base := modernFixture(t)
	pan := &copyingPan{reconcilePan: base}
	s.Pan = pan
	var searches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/multi":
			searches.Add(1)
			if q := r.URL.Query().Get("query"); q != "人生一串" {
				t.Errorf("query %q", q)
			}
			fmt.Fprint(w, `{"results":[{"media_type":"tv","id":81139,"name":"人生一串","original_name":"人生一串","first_air_date":"2018-06-20"}]}`)
		case "/tv/81139":
			fmt.Fprint(w, `{"id":81139,"name":"人生一串","first_air_date":"2018-06-20","original_language":"zh","origin_country":["CN"],"genres":[{"id":99,"name":"纪录片"}],"seasons":[{"season_number":1,"air_date":"2018-06-20","episode_count":6},{"season_number":3,"air_date":"2021-11-17","episode_count":6},{"season_number":4,"air_date":"2026-11-05","episode_count":8}]}`)
		case "/tv/81139/season/4":
			eps := []tmdb.EpisodeDetails{}
			for i := 1; i <= 8; i++ {
				eps = append(eps, tmdb.EpisodeDetails{ID: int64(40 + i), Number: i, Title: fmt.Sprintf("烧烤 %d", i)})
			}
			_ = json.NewEncoder(w).Encode(tmdb.SeasonDetails{ID: 40, Number: 4, Title: "第 4 季", Date: "2026-11-05", Episodes: eps})
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	s.TMDB = tmdb.New(func(context.Context) (string, error) { return "test", nil })
	s.TMDB.BaseURL = server.URL
	s.TMDB.Cache = s.Store
	return s, c, pan, &searches
}

func pendingLocal(t *testing.T, s *Service, id, name string, ids ...string) *store.TransferJob {
	t.Helper()
	raw, _ := json.Marshal(ids)
	j := &store.TransferJob{ID: id, Title: name, StageCID: "上传", Source: "local", Status: "waiting_match", Expected: raw, Error: "TMDB 匹配置信度不足，需要手工指定", Candidates: json.RawMessage(`[{"id":81139,"kind":"tv","score":75}]`)}
	if err := s.Store.CreateJob(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.UpdateJob(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	return j
}

func pendingSeasonUpload(t *testing.T, s *Service, pan *copyingPan, i int) (string, string, *store.TransferJob) {
	t.Helper()
	ctx := t.Context()
	name := fmt.Sprintf("人生一串.The.Story.Of.Chuaner.S04E%02d.2026.2160p.Bilibili.WEB-DL.HDR.H265.AAC-ADWeb.mkv", i)
	id := fmt.Sprintf("file%d", i)
	sha := "sha-" + id
	pan.children["inbox"] = append(pan.children["inbox"], pan115.Entry{ID: id, Name: name, ParentID: "inbox", Size: 123, SHA1: sha, PickCode: "pick-" + id})
	if err := s.Store.CreateUploadTask(ctx, &store.UploadTask{ID: "upload-" + id, Filename: name, LocalPath: name, RemoteID: id, TargetCID: "inbox", Status: "completed", Size: 123, SHA1: sha}); err != nil {
		t.Fatal(err)
	}
	if err := s.IngestUploaded(ctx, &pan115.UploadResult{RemoteID: id, PickCode: "pick-" + id, Size: 123, SHA1: sha}, name); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.Store.QueuedJobs(ctx)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs: %v %v", len(jobs), err)
	}
	job := jobs[0]
	job.Status, job.Error, job.Candidates = "waiting_match", "置信度不足", json.RawMessage(`[{"id":81139,"score":75}]`)
	if err := s.Store.UpdateJob(ctx, &job); err != nil {
		t.Fatal(err)
	}
	return id, name, &job
}

func TestSeasonYearRetryOriginalUploadAndCloseOnlyExactDuplicates(t *testing.T) {
	s, c, pan, searches := seasonFixture(t)
	ctx := t.Context()
	opt := DefaultOptions()
	opt.Mode = "hardlink"
	if err := s.Store.PutSetting(ctx, "organization", opt); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 8; i++ {
		id, name, job := pendingSeasonUpload(t, s, pan, i)
		old, _ := s.Store.GetMediaByRemoteID(ctx, id)
		dup := pendingLocal(t, s, "retry-"+id, strings.TrimSuffix(name, ".mkv")+".strm", id)
		jobCtx, err := s.GetJobContext(ctx, job.ID)
		if err != nil || len(jobCtx.Files) != 1 || jobCtx.Files[0].Name != name || jobCtx.Diagnosis.SuggestedKind != "tv" || jobCtx.Diagnosis.SuggestedQuery != "人生一串" {
			t.Fatalf("context %+v: %v", jobCtx, err)
		}
		j, err := s.ReorganizeRecord(ctx, "job:"+dup.ID+":"+id)
		if err != nil || j.ID != job.ID {
			t.Fatalf("expected original job, got %+v: %v", j, err)
		}
		if _, err := s.ReorganizeRecord(ctx, "job:"+dup.ID+":"+id); err == nil {
			t.Fatal("a second click enqueued a duplicate during retry")
		}
		if err := s.process(ctx, j.ID); err != nil {
			t.Fatal(err)
		}
		complete, _ := s.Store.GetJob(ctx, job.ID)
		var ranked []tmdb.Candidate
		if complete.Status != "completed" || complete.TMDBID != 81139 || complete.Error != "" || json.Unmarshal(complete.Candidates, &ranked) != nil || len(ranked) != 1 || ranked[0].Score != 100 || ranked[0].Year != 2018 {
			t.Fatalf("unresolved upload: %+v", complete)
		}
		duplicate, _ := s.Store.GetJob(ctx, dup.ID)
		if duplicate.Status != "completed" || duplicate.Error != "" || string(duplicate.Expected) != string(complete.Expected) {
			t.Fatalf("stale duplicate: %+v", duplicate)
		}
		link, err := s.Store.MediaLink(ctx, "copy-"+id)
		if err != nil || link.Season != 4 || link.Episode != i || link.Manual || !strings.Contains(link.OutputPath, fmt.Sprintf("人生一串 (2018)/Season 04/人生一串 - S04E%02d", i)) {
			t.Fatalf("wrong link %+v %v", link, err)
		}
		out, err := os.Stat(link.OutputPath)
		src, _ := os.Stat(link.SourcePath)
		current, _ := s.Store.GetMediaByRemoteID(ctx, "copy-"+id)
		if err != nil || src == nil || !os.SameFile(out, src) || old.ID != current.ID {
			t.Fatal("lost hardlink or playback identity", err)
		}
		nfo, err := os.ReadFile(strings.TrimSuffix(link.OutputPath, ".strm") + ".nfo")
		if err != nil || !strings.Contains(string(nfo), "<season>4</season>") || !strings.Contains(string(nfo), fmt.Sprintf("<episode>%d</episode>", i)) {
			t.Fatalf("wrong episode NFO %s: %v", nfo, err)
		}
	}
	if pan.copies != 8 || len(pan.deletes) != 0 || searches.Load() != 1 {
		t.Fatalf("copies=%d deletes=%d searches=%d", pan.copies, len(pan.deletes), searches.Load())
	}
	if rs, n, err := s.Store.OrganizationRecords(ctx, store.RecordFilter{Search: "人生一串"}); err != nil || n != 8 || len(rs) != 8 {
		t.Fatalf("records: %v %v", n, err)
	}
	if _, n, err := s.Store.OrganizationRecords(ctx, store.RecordFilter{Status: "unrecognized"}); err != nil || n != 0 {
		t.Fatalf("stale records: %v %v", n, err)
	}
	var h tmdb.Hint
	h = tmdb.ExtractHint("人生一串.S04E01.2026")
	key := matchCacheKey(h)
	h.Season = 3
	if matchCacheKey(h) == key {
		t.Fatal("season-specific match cached across seasons")
	}
	h = recognitionHint("人生一串 第四季 2026 {tmdb-81139}", []sourceFile{{Entry: pan115.Entry{Name: "S04E01.mkv"}}})
	if d, _, err := s.recognizeID(ctx, h); err != nil || d == nil || d.ID != 81139 || d.Year != 2018 {
		t.Fatalf("ID match: %+v %+v %v", h, d, err)
	}
	if _, err := os.Stat(filepath.Join(c.STRMPath, "电视剧", "纪录片", "人生一串 (2018)", "Season 04", "season.nfo")); err != nil {
		t.Fatal(err)
	}
}

type countingUploadPan struct {
	*copyingPan
	inboxLists int
}

func (p *countingUploadPan) List(ctx context.Context, id string) ([]pan115.Entry, error) {
	if id == "inbox" {
		p.inboxLists++
	}
	return p.copyingPan.List(ctx, id)
}

func TestBatchCorrectionArchivedUploadsRevalidateAndPublishOnlySelection(t *testing.T) {
	s, _, pan, _ := seasonFixture(t)
	ctx := t.Context()
	season := 4
	r := CorrectionRequest{Scope: "records", Kind: "tv", TMDBID: 81139, OverrideSeason: &season}
	var jobs []string
	for i := 1; i <= 3; i++ {
		id, _, job := pendingSeasonUpload(t, s, pan, i)
		jobs = append(jobs, job.ID)
		if i < 3 {
			r.RecordIDs = append(r.RecordIDs, "job:"+job.ID+":"+id)
		}
	}
	counter := &countingUploadPan{copyingPan: pan}
	s.Pan = counter
	preview, err := s.PreviewCorrection(ctx, r)
	if err != nil || counter.inboxLists != 1 || preview.Total != 2 || !strings.Contains(preview.Items[1].Archive, "Season 04/人生一串 - S04E02") {
		t.Fatalf("archive preview: %+v lists=%d err=%v", preview, counter.inboxLists, err)
	}
	r.Digest = preview.Digest
	pan.children["inbox"][1].Size++
	if _, err := s.SubmitCorrection(ctx, r); err == nil || counter.inboxLists != 2 || pan.copies != 0 {
		t.Fatalf("stale upload accepted: %v", err)
	}
	pan.children["inbox"][1].Size--
	j, err := s.SubmitCorrection(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.process(ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	batch, err := s.Store.GetJob(ctx, j.ID)
	if err != nil || batch.Status != "completed" || string(batch.Expected) != `["copy-file1","copy-file2"]` || pan.copies != 2 {
		t.Fatalf("wrong archive results: %+v, %v", batch, err)
	}
	for i, id := range jobs {
		orig, err := s.Store.GetJob(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			if orig.Status != "completed" || string(orig.Expected) != fmt.Sprintf(`["copy-file%d"]`, i+1) {
				t.Fatalf("stale original: %+v", orig)
			}
		} else if orig.Status != "waiting_match" || string(orig.Expected) != `["file3"]` {
			t.Fatalf("unselected original changed: %+v", orig)
		}
	}
}

func TestBatchCorrectionOnePlanPreservesEachEpisodeAndValidatesDigest(t *testing.T) {
	s, c, _, _ := seasonFixture(t)
	ctx := t.Context()
	seedModern(t, s, c, "a", "人生一串.S01E01.mkv")
	seedModern(t, s, c, "b", "人生一串.EP02.mkv")
	seedModern(t, s, c, "c", "人生一串第四季第03集.mkv")
	seedModern(t, s, c, "d", "unknown.mkv")
	seedModern(t, s, c, "other", "人生一串.S01E05.mkv")
	l, _ := s.Store.MediaLink(ctx, "d")
	l.Kind, l.Season, l.Episode, l.EpisodeEnd = "tv", 2, 4, 4
	if err := s.Store.PutLink(ctx, *l); err != nil {
		t.Fatal(err)
	}
	pendingLocal(t, s, "old", "a", "a")
	pendingLocal(t, s, "multi", "many", "a", "other")
	pendingLocal(t, s, "unselected", "other", "other")
	season := 4
	r := CorrectionRequest{Scope: "records", RecordIDs: []string{"job:old:a", "media:b", "media:c", "media:d"}, Kind: "tv", TMDBID: 81139, OverrideSeason: &season}
	p, err := s.PreviewCorrection(ctx, r)
	if err != nil || p.Total != 4 || p.Digest == "" {
		t.Fatalf("preview: %+v %v", p, err)
	}
	for i, item := range p.Items {
		if item.Episode != i+1 || item.Season != 4 || !strings.Contains(item.Output, fmt.Sprintf("Season 04/人生一串 - S04E%02d", i+1)) {
			t.Fatalf("incorrect assignment %+v", item)
		}
	}
	r.Digest = p.Digest
	season = 3
	if _, err = s.SubmitCorrection(ctx, r); err == nil || !strings.Contains(err.Error(), "重新预览") {
		t.Fatalf("stale preview accepted: %v", err)
	}
	season = 4
	j, err := s.SubmitCorrection(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SubmitCorrection(ctx, r); err == nil {
		t.Fatal("second batch submission accepted")
	}
	if err := s.process(ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"a", "b", "c", "d"} {
		got, err := s.Store.MediaLink(ctx, id)
		if err != nil || got.Kind != "tv" || got.TMDBID != 81139 || got.Season != 4 || got.Episode != i+1 || !got.Manual {
			t.Fatalf("published %+v %v", got, err)
		}
	}
	for id, expect := range map[string]string{"old": "completed", "multi": "waiting_match", "unselected": "waiting_match"} {
		stored, err := s.Store.GetJob(ctx, id)
		if err != nil || stored.Status != expect {
			t.Fatalf("wrongly settled %s: %+v %v", id, stored, err)
		}
	}
	if other, _ := s.Store.MediaLink(ctx, "other"); other.OutputPath != "" {
		t.Fatal("batch expanded to unselected file")
	}
}

func TestBatchCorrectionMixedSeasonsAndGuards(t *testing.T) {
	s, c, _, _ := seasonFixture(t)
	ctx := t.Context()
	seedModern(t, s, c, "a", "人生一串.S03E01.mkv")
	seedModern(t, s, c, "b", "人生一串.S04E02.mkv")
	seedModern(t, s, c, "range", "人生一串.S03E03-E04.mkv")
	seedModern(t, s, c, "unknown", "人生一串第四季.全8集.mkv")
	r := CorrectionRequest{Scope: "records", RecordIDs: []string{"media:a", "media:b"}, Kind: "tv", TMDBID: 81139}
	p, err := s.PreviewCorrection(ctx, r)
	if err != nil || p.Items[0].Season != 3 || p.Items[1].Season != 4 {
		t.Fatalf("mixed batch flattened: %+v %v", p, err)
	}
	n := 4
	r.Episode = &n
	if _, err := s.PreviewCorrection(ctx, r); err == nil {
		t.Fatal("global episode override accepted")
	}
	r.Episode = nil
	r.OverrideSeason = &n
	for _, id := range []string{"media:a", "media:range", "media:unknown", "invalid", "media:missing"} {
		r.RecordIDs[1] = id
		if _, err := s.PreviewCorrection(ctx, r); err == nil {
			t.Errorf("invalid/ambiguous batch accepted: %s", id)
		}
	}
	r.RecordIDs[1] = "media:range"
	r.AllowMulti = true
	p, err = s.PreviewCorrection(ctx, r)
	if err != nil || p.Items[1].Episode != 3 || p.Items[1].EpisodeEnd != 4 {
		t.Fatalf("multi-episode range lost: %+v %v", p, err)
	}
	n = 0
	if _, err := s.PreviewCorrection(ctx, r); err == nil || !strings.Contains(err.Error(), "特别篇") {
		t.Fatalf("implicit special accepted: %v", err)
	}
}
