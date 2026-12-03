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
	"testing"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func dreamClient(t *testing.T, paths *[]string) *tmdb.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if paths != nil {
			*paths = append(*paths, r.URL.Path)
		}
		switch r.URL.Path {
		case "/movie/279923":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 279923, "title": "Che: Un Hombre Nuevo", "original_title": "Che: Un Hombre Nuevo", "release_date": "2010-01-01", "original_language": "en"})
		case "/tv/279923":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 279923, "name": "醉梦", "original_name": "Dream", "first_air_date": "2026-10-16", "original_language": "zh", "number_of_episodes": 18, "origin_country": []string{"CN"}})
		case "/tv/279923/season/1":
			eps := []map[string]any{}
			for n := 1; n <= 18; n++ {
				eps = append(eps, map[string]any{"id": 100 + n, "episode_number": n, "name": fmt.Sprintf("第 %d 集", n)})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"season_number": 1, "episodes": eps})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	c := tmdb.New(func(context.Context) (string, error) { return "fixture", nil })
	c.BaseURL = server.URL
	return c
}

func TestNumericTMDBIDUsesEpisodeEvidenceAndDisambiguatesTypes(t *testing.T) {
	var paths []string
	s := &Service{TMDB: dreamClient(t, &paths)}
	folder := "醉梦 (2026) {tmdb-279923}"
	h := recognitionHint(folder, []sourceFile{{Entry: pan115.Entry{Name: "Dream.2026.S01E02.第2集.2160p.TX.WEB-DL.HDR.H.265.60fps.mkv"}}})
	if h.Kind != "tv" || h.Title != "醉梦" {
		t.Fatalf("lost evidence: %+v", h)
	}
	d, _, err := s.recognizeID(context.Background(), h)
	if err != nil || d == nil || d.Kind != "tv" {
		t.Fatalf("%+v %v", d, err)
	}
	for _, path := range paths {
		if strings.HasPrefix(path, "/movie/") {
			t.Fatal("episode evidence queried a movie")
		}
	}
	h.Kind = ""
	d, _, err = s.recognizeID(context.Background(), h)
	if err != nil || d == nil || d.Title != "醉梦" {
		t.Fatalf("numeric collision unresolved: %+v %v", d, err)
	}
	h.Title = "不相关作品"
	d, _, err = s.recognizeID(context.Background(), h)
	if err != nil || d != nil {
		t.Fatalf("title mismatch accepted: %+v %v", d, err)
	}
	h = recognitionHint(folder, []sourceFile{{Entry: pan115.Entry{Name: "S01E01.mkv"}}})
	if h.Kind != "tv" {
		t.Fatalf("titleless episode evidence lost: %+v", h)
	}
}

// Persist the historical bad state directly: current code must reject creating it.
func dreamCorrectionFixture(t *testing.T) (*Service, DirectoryConfig, *reconcilePan, []string) {
	t.Helper()
	ctx := context.Background()
	s, c, pan := modernFixture(t)
	s.TMDB = dreamClient(t, nil)
	o := DefaultOptions()
	o.Mode = "hardlink"
	if err := s.Store.PutSetting(ctx, "organization", o); err != nil {
		t.Fatal(err)
	}
	oldPath := "电影/欧美电影/醉梦 (2026) {tmdb-279923}"
	pan.children = map[string][]pan115.Entry{
		"library": {{ID: "movies", ParentID: "library", Name: "电影", Directory: true}},
		"movies":  {{ID: "western", ParentID: "movies", Name: "欧美电影", Directory: true}},
		"western": {{ID: "copy", ParentID: "western", Name: filepath.Base(oldPath), Directory: true}},
		"copy":    {{ID: "season", ParentID: "copy", Name: "Season 01", Directory: true}},
		"inbox":   {{ID: "original", ParentID: "inbox", Name: "接收原件", Directory: true}},
	}
	ids := []string{}
	old := OrganizePlan{Details: &tmdb.Details{ID: 279923, Kind: "movie", Title: "Che: Un Hombre Nuevo", Year: 2010}}
	for n := 1; n <= 18; n++ {
		id := fmt.Sprintf("episode-%02d", n)
		name := fmt.Sprintf("Dream.2026.S01E%02d.第%d集.2160p.TX.WEB-DL.HDR.H.265.60fps.mkv", n, n)
		seedModern(t, s, c, id, name)
		ids = append(ids, id)
		m, _ := s.Store.GetMediaByRemoteID(ctx, id)
		l, _ := s.Store.MediaLink(ctx, id)
		m.RemotePath = filepath.Join(oldPath, "Season 01", name)
		path := filepath.Join(c.PendingPath, strings.TrimSuffix(m.RemotePath, ".mkv")+".strm")
		if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(l.SourcePath, path); err != nil {
			t.Fatal(err)
		}
		m.STRMPath = path
		l.SourcePath = path
		l.Kind = "movie"
		l.TMDBID = 279923
		l.VersionGroup = "movie:279923:0:0-0:"
		l.Suppressed = "同批其他版本优先"
		if err := s.Store.PutMedia(ctx, *m); err != nil {
			t.Fatal(err)
		}
		if err := s.Store.PutLink(ctx, *l); err != nil {
			t.Fatal(err)
		}
		old.Items = append(old.Items, PlanItem{Media: *m, Link: *l, Skip: l.Suppressed})
		pan.children["season"] = append(pan.children["season"], pan115.Entry{ID: id, ParentID: "season", Name: name, SHA1: m.SHA1, PickCode: m.PickCode, Size: 100})
	}
	old.Request = OrganizeRequest{IDs: ids, Kind: "movie", TMDBID: 279923}
	j := &store.TransferJob{ID: "original-job", Source: "wecom", StageCID: "original", Title: old.Details.Title, TMDBKind: "movie", TMDBID: 279923, Status: "completed"}
	if err := s.Store.CreateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.UpdateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]any{"organize_plan:" + j.ID: old, "placement:" + j.ID: placement{CID: "copy", Path: oldPath}, "recognition-hint:" + j.ID: tmdb.Hint{Title: "醉梦", Year: 2026, TMDBID: 279923}} {
		if err := s.Store.PutSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	// The user previously corrected only episode 2.
	p, err := s.Preview(ctx, OrganizeRequest{IDs: []string{ids[1]}, Kind: "tv", TMDBID: 279923})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.executePlan(ctx, c, "single-file", p); err != nil {
		t.Fatal(err)
	}
	return s, c, pan, ids
}

func TestWholeWorkCorrectionRestores18EpisodesAndRetryKeepsIDs(t *testing.T) {
	s, c, pan, ids := dreamCorrectionFixture(t)
	ctx := context.Background()
	r := CorrectionRequest{JobID: "original-job", Kind: "tv", TMDBID: 279923, Scope: "work"}
	preview, err := s.PreviewCorrection(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Total != 18 || preview.AlreadyCorrect != 1 || !preview.Cloud {
		t.Fatalf("bad scope: %+v", preview)
	}
	r.Digest = preview.Digest
	j, err := s.SubmitCorrection(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SubmitCorrection(ctx, r); err == nil {
		t.Fatal("concurrent correction accepted")
	}
	if err := s.process(ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	assertDreamCorrected(t, s, c, ids)
	if len(pan.moves) != 1 {
		t.Fatalf("cloud moves=%v", pan.moves)
	}
	if err := s.Retry(ctx, "original-job"); err != nil {
		t.Fatal(err)
	}
	if err := s.process(ctx, "original-job"); err != nil {
		t.Fatal(err)
	}
	assertDreamCorrected(t, s, c, ids)
	if len(pan.moves) != 1 {
		t.Fatalf("retry moved again: %v", pan.moves)
	}
	preview, err = s.PreviewCorrection(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Total != 18 || preview.AlreadyCorrect != 18 {
		t.Fatalf("repeat selection=%+v", preview)
	}
}

func assertDreamCorrected(t *testing.T, s *Service, c DirectoryConfig, ids []string) {
	t.Helper()
	ctx := context.Background()
	for n, id := range ids {
		m, err := s.Store.GetMediaByRemoteID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		l, err := s.Store.MediaLink(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if m.ID != "play-"+id || l.Kind != "tv" || l.TMDBID != 279923 || l.Episode != n+1 || l.Suppressed != "" {
			t.Fatalf("wrong identity: %+v %+v", m, l)
		}
		if !strings.HasPrefix(m.RemotePath, "电视剧/国产剧/") || !strings.Contains(l.SourcePath, "/电视剧/国产剧/") {
			t.Fatalf("old paths: %+v %+v", m, l)
		}
		a, err := os.Stat(l.SourcePath)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.Stat(l.OutputPath)
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(a, b) {
			t.Fatal("hardlink identity changed")
		}
		if _, err := os.Stat(strings.TrimSuffix(l.OutputPath, ".strm") + ".nfo"); err != nil {
			t.Fatal(err)
		}
	}
	j, err := s.Store.GetJob(ctx, "original-job")
	if err != nil || j.Title != "醉梦" || j.Status != "completed" || j.TMDBKind != "tv" {
		t.Fatalf("parent: %+v %v", j, err)
	}
	records, total, err := s.Store.OrganizationRecords(ctx, store.RecordFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if total != 18 {
		t.Fatalf("records=%d %+v", total, records)
	}
	for _, r := range records {
		if r.Kind != "tv" || !strings.HasPrefix(r.CloudTargetPath, "电视剧/国产剧/") {
			t.Fatalf("stale record: %+v", r)
		}
	}
}

func TestCorrectionScopeDigestAndMovieGuard(t *testing.T) {
	s, _, _, ids := dreamCorrectionFixture(t)
	ctx := context.Background()
	r := CorrectionRequest{RecordID: "organize:single-file:" + ids[1], Kind: "tv", TMDBID: 279923, Scope: "work"}
	p, err := s.PreviewCorrection(ctx, r)
	if err != nil || p.Total != 18 {
		t.Fatalf("work from single record: %+v %v", p, err)
	}
	r.Scope = "file"
	p, err = s.PreviewCorrection(ctx, r)
	if err != nil || p.Total != 1 {
		t.Fatalf("file scope: %+v %v", p, err)
	}
	r.Digest = "stale"
	if _, err := s.SubmitCorrection(ctx, r); err == nil {
		t.Fatal("stale preview accepted")
	}
	r.Scope = "season"
	season := 1
	r.Season = &season
	p, err = s.PreviewCorrection(ctx, r)
	if err != nil || p.Total != 18 {
		t.Fatalf("season: %+v %v", p, err)
	}
	r.Kind = "movie"
	if _, err := s.PreviewCorrection(ctx, r); err == nil || !strings.Contains(err.Error(), "季集标记") {
		t.Fatalf("movie dedup guard: %v", err)
	}
}

type lostCorrectionMove struct {
	*reconcilePan
	fail bool
}

func (p *lostCorrectionMove) Move(ctx context.Context, target string, ids ...string) error {
	if err := p.reconcilePan.Move(ctx, target, ids...); err != nil {
		return err
	}
	if p.fail {
		p.fail = false
		return fmt.Errorf("lost response")
	}
	return nil
}
func TestCorrectionResumesAfterLostCloudMoveResponse(t *testing.T) {
	s, c, pan, ids := dreamCorrectionFixture(t)
	s.Pan = &lostCorrectionMove{pan, true}
	ctx := context.Background()
	j, err := s.ConfirmMatch(ctx, "original-job", "tv", 279923)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.process(ctx, j.ID); err == nil {
		t.Fatal("expected interrupted move")
	}
	if err := s.Retry(ctx, "original-job"); err != nil {
		t.Fatal(err)
	}
	if err := s.process(ctx, "original-job"); err != nil {
		t.Fatal(err)
	}
	assertDreamCorrected(t, s, c, ids)
	if len(pan.moves) != 1 {
		t.Fatalf("repeated uncertain move: %v", pan.moves)
	}
}
