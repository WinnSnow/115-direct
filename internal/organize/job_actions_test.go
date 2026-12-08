package organize

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

func TestRegisterSourcesDisambiguatesGenericFilenameCollision(t *testing.T) {
	s, c, _ := modernFixture(t)
	ctx := context.Background()

	// Episode 7 arrives first with generic filename "【mtcang.com】视频.mp4"
	rel := "电视剧/欧美剧/塔尔萨之王 (2022)/Season 04/【mtcang.com】视频.mp4"
	ids1, err := s.registerSources(ctx, c, []sourceFile{
		{Entry: pan115.Entry{ID: "ep7-remote", PickCode: "pk7", Name: "【mtcang.com】视频.mp4", SHA1: "SHA7"}, Relative: rel},
	}, "stage-ep7")
	if err != nil || len(ids1) != 1 {
		t.Fatalf("ep7 registerSources failed: ids=%v err=%v", ids1, err)
	}
	link7, err := s.Store.MediaLink(ctx, "ep7-remote")
	if err != nil {
		t.Fatal(err)
	}

	// Episode 6 arrives later with the EXACT same generic filename in the same Season 04 path
	ids2, err := s.registerSources(ctx, c, []sourceFile{
		{Entry: pan115.Entry{ID: "ep6-remote", PickCode: "pk6", Name: "【mtcang.com】视频.mp4", SHA1: "SHA6"}, Relative: rel},
	}, "stage-ep6")
	if err != nil || len(ids2) != 1 {
		t.Fatalf("ep6 registerSources should disambiguate generic filename collision, got ids=%v err=%v", ids2, err)
	}
	link6, err := s.Store.MediaLink(ctx, "ep6-remote")
	if err != nil {
		t.Fatal(err)
	}
	if link6.SourcePath == link7.SourcePath {
		t.Fatalf("expected disambiguated SourcePath, both got %s", link6.SourcePath)
	}
	if !strings.Contains(filepath.Base(link6.SourcePath), " - ") || !strings.HasSuffix(link6.SourcePath, ".strm") {
		t.Fatalf("expected disambiguated suffix in SourcePath, got %s", link6.SourcePath)
	}

	// Tampering with an ALREADY-registered link's STRM must still fail safely
	if err := os.WriteFile(link7.SourcePath, []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.registerSources(ctx, c, []sourceFile{
		{Entry: pan115.Entry{ID: "ep7-remote", PickCode: "pk7", Name: "【mtcang.com】视频.mp4", SHA1: "SHA7"}, Relative: rel},
	}, "stage-ep7"); err == nil || !strings.Contains(err.Error(), "待整理文件冲突") {
		t.Fatalf("expected tamper conflict error for existing link, got %v", err)
	}
}

func TestJobContextDiagnosisAndDismissCleansOnlyUnorganizedFiles(t *testing.T) {
	s, c, pan := modernFixture(t)
	ctx := context.Background()

	// Seed cloud tree: show has a valid published Season 04 file AND a bogus unorganized Season 01 file
	pan.children["show-cid"] = []pan115.Entry{
		{ID: "s01-cid", Name: "Season 01", Directory: true},
		{ID: "s04-cid", Name: "Season 04", Directory: true},
	}
	pan.children["s01-cid"] = []pan115.Entry{
		{ID: "bogus-fid", Name: "The Stairway to the Distant Past.1995.1080p.REMUX.BluRay.AVC.FLAC.mkv", Size: 36210831675},
	}
	pan.children["s04-cid"] = []pan115.Entry{
		{ID: "good-fid", Name: "塔尔萨之王 - S04E07 - 第 7 集.mp4", Size: 596881352},
	}

	// Create local pending STRM for bogus file
	bogusPending := filepath.Join(c.PendingPath, "电视剧/欧美剧/塔尔萨之王 (2022)/Season 01/The Stairway to the Distant Past.1995.1080p.REMUX.BluRay.AVC.FLAC.strm")
	if err := EnsureLocalDirectory(c.PendingPath, filepath.Dir(bogusPending)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bogusPending, []byte("http://gw/direct/bogus\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Seed bogus unorganized media + good published media
	if err := s.Store.PutMedia(ctx, store.MediaEntry{
		ID: "m-bogus", RemoteID: "bogus-fid", Name: "The Stairway to the Distant Past.1995.1080p.REMUX.BluRay.AVC.FLAC.mkv",
		RemotePath: "电视剧/欧美剧/塔尔萨之王 (2022)/Season 01/The Stairway to the Distant Past.1995.1080p.REMUX.BluRay.AVC.FLAC.mkv",
		STRMPath:   bogusPending,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.PutLink(ctx, store.MediaLink{
		RemoteID: "bogus-fid", InboxID: "stage-bogus", SourcePath: bogusPending, OutputPath: "",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.PutMedia(ctx, store.MediaEntry{
		ID: "m-good", RemoteID: "good-fid", Name: "塔尔萨之王 - S04E07 - 第 7 集.mp4",
		RemotePath: "电视剧/欧美剧/塔尔萨之王 (2022)/Season 04/塔尔萨之王 - S04E07 - 第 7 集.mp4",
		STRMPath:   filepath.Join(c.STRMPath, "电视剧/欧美剧/塔尔萨之王 (2022)/Season 04/塔尔萨之王 - S04E07 - 第 7 集.strm"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.PutLink(ctx, store.MediaLink{
		RemoteID: "good-fid", InboxID: "stage-good",
		OutputPath: filepath.Join(c.STRMPath, "电视剧/欧美剧/塔尔萨之王 (2022)/Season 04/塔尔萨之王 - S04E07 - 第 7 集.strm"),
		Kind: "tv", TMDBID: 153312, Season: 4, Episode: 7,
	}); err != nil {
		t.Fatal(err)
	}

	actualJSON, _ := json.Marshal([]pan115.Entry{{ID: "dir-1", Name: "通往遥远过去的阶梯 (1995)", Directory: true, Size: 36210831675}})
	job := &store.TransferJob{
		ID:       "job-bogus",
		Source:   "wecom",
		ShareURL: "https://115cdn.com/s/swf2y923wrb?password=i762",
		Status:   "waiting_match",
		StageCID: "stage-bogus",
		TMDBKind: "tv",
		TMDBID:   153312,
		Title:    "塔尔萨之王",
		Actual:   actualJSON,
		Error:    "季集不明确或偏移后无效: The Stairway to the Distant Past.1995.1080p.REMUX.BluRay.AVC.FLAC.mkv",
	}
	if err := s.Store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.PutSetting(ctx, "placement:job-bogus", placement{
		CID:  "show-cid",
		Path: "电视剧/欧美剧/塔尔萨之王 (2022)",
		FileCopies: []placementFileCopy{{
			TargetCID:    "s01-cid",
			RelativePath: "电视剧/欧美剧/塔尔萨之王 (2022)/Season 01",
			Files:        []placementFile{{Relative: "The Stairway to the Distant Past.1995.1080p.REMUX.BluRay.AVC.FLAC.mkv", Size: 36210831675}},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.PutRSSSubscription(ctx, &store.RSSSubscription{ID: "sub-tulsa", Name: "塔尔萨之王 · 4K", Query: "塔尔萨之王", TMDBKind: "tv", TMDBID: 153312}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.PutRSSItem(ctx, &store.RSSItem{
		ID: "ri-bogus", SubscriptionID: "sub-tulsa", InfoHash: "115:swf2y923wrb",
		Title: "塔尔萨之王 第3季 4K", Status: "organizing", JobID: "job-bogus", Season: 3, Episode: 10,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Verify GetJobContext surfaces real files, RSS linkage, and possible_mismatch diagnosis
	jc, err := s.GetJobContext(ctx, "job-bogus")
	if err != nil {
		t.Fatalf("GetJobContext failed: %v", err)
	}
	if jc.Diagnosis.Category != "possible_mismatch" || jc.Diagnosis.SuggestedKind != "movie" {
		t.Fatalf("expected possible_mismatch/movie diagnosis, got %+v", jc.Diagnosis)
	}
	if !strings.Contains(jc.Diagnosis.SuggestedQuery, "通往遥远过去的阶梯") {
		t.Fatalf("expected suggested_query to contain real movie title, got %q", jc.Diagnosis.SuggestedQuery)
	}
	if jc.RSS == nil || jc.RSS.SubscriptionName != "塔尔萨之王 · 4K" {
		t.Fatalf("expected RSS subscription context, got %+v", jc.RSS)
	}
	if len(jc.Files) != 1 || jc.Files[0].RemoteID != "bogus-fid" {
		t.Fatalf("expected 1 unorganized file in context, got %+v", jc.Files)
	}

	// 2. Verify DismissJob deletes ONLY bogus-fid (and empty s01-cid), keeps good-fid intact!
	// Simulate Pan.Delete actually removing from pan.children so empty-dir check sees empty s01-cid
	res, err := s.DismissJob(ctx, "job-bogus", DismissJobOptions{DeleteLibraryFiles: true, DeleteInbox: false})
	if err != nil {
		t.Fatalf("DismissJob failed: %v", err)
	}
	if res.Job.Status != "dismissed" || res.DeletedCloudFiles != 1 || res.DeletedLocalSTRMs != 1 || !res.UpdatedRSSItem {
		t.Fatalf("unexpected DismissJob result: %+v", res)
	}
	if _, err := os.Stat(bogusPending); !os.IsNotExist(err) {
		t.Fatalf("expected local pending STRM removed, err=%v", err)
	}
	// Good episode link must remain completely untouched
	if goodLink, err := s.Store.MediaLink(ctx, "good-fid"); err != nil || goodLink.OutputPath == "" {
		t.Fatalf("published good episode was affected: %+v %v", goodLink, err)
	}
	// Linked RSS item should be marked skipped
	if ri, err := s.Store.GetRSSItemByJobID(ctx, "job-bogus"); err != nil || ri.Status != "skipped" {
		t.Fatalf("expected RSS item marked skipped, got %+v %v", ri, err)
	}
}
