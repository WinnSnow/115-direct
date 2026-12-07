package organize

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
	_ "modernc.org/sqlite"
)

type copyingPan struct {
	*reconcilePan
	copies    int
	copyError bool
}

func (p *copyingPan) Copy(_ context.Context, target string, ids ...string) error {
	p.copies++
	for _, id := range ids {
		var source pan115.Entry
		for _, entries := range p.children {
			for _, entry := range entries {
				if entry.ID == id {
					source = entry
				}
			}
		}
		if source.ID == "" {
			return fmt.Errorf("source not found")
		}
		copy := source
		copy.ID = "copy-" + source.ID
		copy.ParentID = target
		p.children[target] = append(p.children[target], copy)
		p.copyChildren(source.ID, copy.ID)
	}
	if p.copyError {
		return fmt.Errorf("response interrupted after copy")
	}
	return nil
}

func (p *copyingPan) copyChildren(source, target string) {
	for _, entry := range p.children[source] {
		child := entry
		child.ID = "copy-" + entry.ID
		child.ParentID = target
		p.children[target] = append(p.children[target], child)
		if entry.Directory {
			p.copyChildren(entry.ID, child.ID)
		}
	}
}

func TestPlacementCopiesWholeDirectoryOnceWithoutRenamingOrDeleting(t *testing.T) {
	for _, interrupted := range []bool{false, true} {
		t.Run(fmt.Sprint(interrupted), func(t *testing.T) {
			ctx := context.Background()
			st := reconcileStore(t)
			pan := &copyingPan{reconcilePan: &reconcilePan{children: map[string][]pan115.Entry{
				"inbox":  {{ID: "stage", Name: "Original release [接收中-job]", Directory: true}},
				"stage":  {{ID: "source", Name: "Original release", Directory: true}},
				"source": {{ID: "file", Name: "Original.1999.mkv", PickCode: "pick", SHA1: "sha", Size: 123}},
			}}, copyError: interrupted}
			s := NewService(st, pan, nil, nil, DirectoryConfig{})
			cfg := DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"}
			job := &store.TransferJob{ID: "job", StageCID: "stage"}
			details := &tmdb.Details{Kind: "movie", ID: 603, Title: "Matrix", OriginalLanguage: "en"}
			files, err := s.placeReceived(ctx, cfg, job, details)
			if interrupted {
				if err == nil {
					t.Fatal("missing copy error")
				}
				files, err = s.placeReceived(ctx, cfg, job, details)
			}
			if err != nil || len(files) != 1 || files[0].Entry.Name != "Original.1999.mkv" {
				t.Fatalf("placement failed: %#v %v", files, err)
			}
			if _, err := s.placeReceived(ctx, cfg, job, details); err != nil {
				t.Fatal(err)
			}
			if pan.copies != 1 || len(pan.renames) != 0 || len(pan.moves) != 0 || len(pan.deletes) != 0 {
				t.Fatalf("unexpected writes %#v", pan)
			}
			if len(pan.children["source"]) != 1 || pan.children["source"][0].Name != "Original.1999.mkv" {
				t.Fatal("source changed")
			}
		})
	}
}

func TestPlacementPreservesWorkFolderWithSingleSeason(t *testing.T) {
	ctx := context.Background()
	pan := &copyingPan{reconcilePan: &reconcilePan{children: map[string][]pan115.Entry{
		"inbox":  {{ID: "work", Name: "Show (2023) {tmdbid-229192}", Directory: true}},
		"work":   {{ID: "season", Name: "Season 01", Directory: true}},
		"season": {{ID: "file", Name: "Show.S01E01.mp4", Size: 42, SHA1: "sha"}},
	}}}
	s := NewService(reconcileStore(t), pan, nil, nil, DirectoryConfig{})
	c := DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"}
	j := &store.TransferJob{ID: "existing-work", StageCID: "work"}
	d := &tmdb.Details{Kind: "tv", ID: 229192, OriginalLanguage: "zh", GenreIDs: []int{16}}
	if _, err := s.placeReceived(ctx, c, j, d); err != nil {
		t.Fatal(err)
	}
	var saved placement
	if err := s.Store.GetSetting(ctx, "placement:"+j.ID, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.CID != "copy-work" || saved.Path != "电视剧/国漫/Show (2023) {tmdbid-229192}" {
		t.Fatalf("work folder lost: %+v", saved)
	}
	if pan.copies != 1 || len(pan.children["copy-work"]) != 1 || pan.children["copy-work"][0].Name != "Season 01" {
		t.Fatal("season hierarchy not preserved")
	}
}

type delayedListingPan struct {
	*copyingPan
	reads int
}

func (p *delayedListingPan) List(ctx context.Context, cid string) ([]pan115.Entry, error) {
	if cid == "copy-source" {
		p.reads++
		if p.reads == 1 {
			return nil, nil
		}
	}
	return p.copyingPan.List(ctx, cid)
}

func TestPlacementWaitsForDirectoryContentsAndDoesNotRecopy(t *testing.T) {
	ctx := context.Background()
	pan := &delayedListingPan{copyingPan: &copyingPan{reconcilePan: &reconcilePan{children: map[string][]pan115.Entry{
		"inbox":  {{ID: "stage", Name: "Film [接收中-job]", Directory: true}},
		"stage":  {{ID: "source", Name: "Film", Directory: true}},
		"source": {{ID: "video", Name: "Film.mkv", Size: 123, SHA1: "sha"}},
	}}}}
	s := NewService(reconcileStore(t), pan, nil, nil, DirectoryConfig{})
	c := DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"}
	j := &store.TransferJob{ID: "job", StageCID: "stage"}
	d := &tmdb.Details{Kind: "movie", OriginalLanguage: "en"}
	files, err := s.placeReceived(ctx, c, j, d)
	if err != nil || len(files) != 1 || pan.reads < 2 {
		t.Fatalf("%+v reads=%d err=%v", files, pan.reads, err)
	}
	if _, err := s.placeReceived(ctx, c, j, d); err != nil {
		t.Fatal(err)
	}
	if pan.copies != 1 {
		t.Fatalf("copies=%d", pan.copies)
	}
}

func TestTVFollowUpCopiesOnlyNewEpisodeIntoExistingShowDir(t *testing.T) {
	ctx := context.Background()
	st := reconcileStore(t)
	o := DefaultOptions()
	o.TVVersionPolicy = "keep"
	o.ReceiveCleanupMode = "after_days"
	o.ReceiveCleanupDays = 3
	if err := st.PutSetting(ctx, "organization", o); err != nil {
		t.Fatal(err)
	}
	// Existing library has E01 and E02 published under canonical Season 01.
	for _, ep := range []struct {
		id, name, sha string
		num           int
	}{
		{"lib-e01", "沧元图.2023.S01E01.2160p.HEVC.mp4", "SHA-OLD-1", 1},
		{"lib-e02", "沧元图.2023.S01E02.2160p.HEVC.mp4", "SHA-OLD-2", 2},
	} {
		if err := st.PutMedia(ctx, store.MediaEntry{
			ID:         "m-" + ep.id,
			RemoteID:   ep.id,
			Name:       ep.name,
			SHA1:       ep.sha,
			RemotePath: "电视剧/国漫/沧元图 (2023) {tmdbid=229192}/Season 01/" + ep.name,
			STRMPath:   fmt.Sprintf("/strm/电视剧/国漫/沧元图 (2023)/Season 01/沧元图 - S01E%02d.strm", ep.num),
		}); err != nil {
			t.Fatal(err)
		}
		if err := st.PutLink(ctx, store.MediaLink{
			RemoteID:     ep.id,
			OutputPath:   fmt.Sprintf("/strm/电视剧/国漫/沧元图 (2023)/Season 01/沧元图 - S01E%02d.strm", ep.num),
			Kind:         "tv",
			TMDBID:       229192,
			Season:       1,
			Episode:      ep.num,
			EpisodeEnd:   ep.num,
			VersionGroup: fmt.Sprintf("tv:229192:1:%d-%d:", ep.num, ep.num),
			Quality:      store.Quality{Resolution: 2160},
			IngestedAt:   time.Now().Add(-24 * time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}

	pan := &copyingPan{reconcilePan: &reconcilePan{children: map[string][]pan115.Entry{
		"inbox":     {{ID: "stage-2", Name: "沧元图 (2023) {tmdbid=229192} [接收中-job2]", Directory: true}},
		"stage-2":   {{ID: "src-root", Name: "沧元图 (2023) {tmdbid=229192}", Directory: true}},
		"src-root":  {{ID: "src-s01", Name: "S01", Directory: true}},
		"src-s01":   {
			{ID: "in-e01", Name: "沧元图.2023.S01E01.2160p.60fps.mp4", Size: 100, SHA1: "SHA-NEW-1"},
			{ID: "in-e02", Name: "沧元图.2023.S01E02.2160p.60fps.mp4", Size: 200, SHA1: "SHA-OLD-2"},
			{ID: "in-e03", Name: "沧元图.2023.S01E03.2160p.60fps.mp4", Size: 300, SHA1: "SHA-NEW-3"},
		},
		"library":   {{ID: "tv", Name: "电视剧", Directory: true}},
		"tv":        {{ID: "guoman", Name: "国漫", Directory: true}},
		"guoman":    {{ID: "show-dir", Name: "沧元图 (2023) {tmdbid=229192}", Directory: true}},
		"show-dir":  {{ID: "season-01", Name: "Season 01", Directory: true}},
		"season-01": {
			{ID: "lib-e01", Name: "沧元图.2023.S01E01.2160p.HEVC.mp4", Size: 90, SHA1: "SHA-OLD-1"},
			{ID: "lib-e02", Name: "沧元图.2023.S01E02.2160p.HEVC.mp4", Size: 95, SHA1: "SHA-OLD-2"},
		},
	}}}

	s := NewService(st, pan, nil, nil, DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"})
	cfg := DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"}
	job := &store.TransferJob{ID: "job2", Source: "wecom", Status: "completed", StageCID: "stage-2"}
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	details := &tmdb.Details{Kind: "tv", ID: 229192, Title: "沧元图", OriginalLanguage: "zh", GenreIDs: []int{16}}

	files, err := s.placeReceived(ctx, cfg, job, details)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Entry.Name != "沧元图.2023.S01E03.2160p.60fps.mp4" {
		t.Fatalf("expected only E03 placed, got %+v", files)
	}
	if got := filepath.ToSlash(files[0].Relative); got != "电视剧/国漫/沧元图 (2023) {tmdbid=229192}/Season 01/沧元图.2023.S01E03.2160p.60fps.mp4" {
		t.Fatalf("unexpected merged path: %s", got)
	}
	// Verify no [v-...] folder created under 国漫 and Inbox still has all 3 original files.
	for _, e := range pan.children["guoman"] {
		if strings.Contains(e.Name, "[v-") {
			t.Fatalf("unexpected [v-] wrapper created: %s", e.Name)
		}
	}
	if len(pan.children["src-s01"]) != 3 {
		t.Fatalf("inbox files modified: %+v", pan.children["src-s01"])
	}
	if len(pan.children["season-01"]) != 3 {
		t.Fatalf("expected 3 files in library Season 01 (E01, E02, E03), got %+v", pan.children["season-01"])
	}
	// Idempotent retry must not copy again.
	files2, err := s.placeReceived(ctx, cfg, job, details)
	if err != nil || len(files2) != 1 || pan.copies != 1 {
		t.Fatalf("retry recopied: copies=%d files=%+v err=%v", pan.copies, files2, err)
	}
}

func TestTVFollowUpAllAlreadyInLibrarySkipsCopyAndAllowsInboxCleanup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	vault, err := secure.LoadOrCreate(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "db")
	st, err := store.Open(dbPath, vault)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	o := DefaultOptions()
	o.TVVersionPolicy = "keep"
	o.ReceiveCleanupMode = "after_days"
	o.ReceiveCleanupDays = 3
	if err := st.PutSetting(ctx, "organization", o); err != nil {
		t.Fatal(err)
	}
	if err := st.PutMedia(ctx, store.MediaEntry{
		ID: "m1", RemoteID: "lib-e01", Name: "Show.S01E01.mp4", SHA1: "SHA1",
		RemotePath: "电视剧/国漫/Show {tmdbid=229192}/Season 01/Show.S01E01.mp4",
		STRMPath:   "/strm/电视剧/国漫/Show/Season 01/Show - S01E01.strm",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutLink(ctx, store.MediaLink{
		RemoteID: "lib-e01", OutputPath: "/strm/电视剧/国漫/Show/Season 01/Show - S01E01.strm",
		Kind: "tv", TMDBID: 229192, Season: 1, Episode: 1, EpisodeEnd: 1,
		VersionGroup: "tv:229192:1:1-1:", IngestedAt: time.Now().Add(-48 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	pan := &copyingPan{reconcilePan: &reconcilePan{children: map[string][]pan115.Entry{
		"inbox":     {{ID: "stage-dup", Name: "Show [接收中-jobdup]", Directory: true}},
		"stage-dup": {{ID: "src", Name: "Show", Directory: true}},
		"src":       {{ID: "in-e01", Name: "Show.S01E01.mp4", Size: 100, SHA1: "SHA1"}},
		"library":   {{ID: "tv", Name: "电视剧", Directory: true}},
		"tv":        {{ID: "guoman", Name: "国漫", Directory: true}},
		"guoman":    {{ID: "show-dir", Name: "Show {tmdbid=229192}", Directory: true}},
		"show-dir":  {{ID: "season-01", Name: "Season 01", Directory: true}},
		"season-01": {{ID: "lib-e01", Name: "Show.S01E01.mp4", Size: 100, SHA1: "SHA1"}},
	}}}
	s := NewService(st, pan, nil, nil, DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"})
	cfg := DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"}
	job := &store.TransferJob{ID: "jobdup", Source: "wecom", Status: "completed", StageCID: "stage-dup"}
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	details := &tmdb.Details{Kind: "tv", ID: 229192, Title: "Show", OriginalLanguage: "zh", GenreIDs: []int{16}}
	files, err := s.placeReceived(ctx, cfg, job, details)
	if err != nil || len(files) != 0 || pan.copies != 0 {
		t.Fatalf("expected 0 copies, got files=%+v copies=%d err=%v", files, pan.copies, err)
	}
	// Backdate job creation and verify CleanupReceived removes the expired inbox folder.
	if err := st.PutSetting(ctx, "directories", cfg); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-5 * 24 * time.Hour)
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rawDB.Close()
	if _, err := rawDB.ExecContext(ctx, `UPDATE transfer_jobs SET created_at=?, status='completed' WHERE id=?`, oldTime, job.ID); err != nil {
		t.Fatal(err)
	}
	res, err := s.CleanupReceived(ctx)
	if err != nil || res.Removed != 1 || len(pan.deletes) != 1 || pan.deletes[0] != "stage-dup" {
		t.Fatalf("expected expired inbox cleaned, got res=%+v deletes=%v err=%v", res, pan.deletes, err)
	}
}

func TestQualityComparisonPrefersHigherFPSAndHDRAndPreservesMovieMultiVersion(t *testing.T) {
	ctx := context.Background()
	oldTime := time.Now().Add(-24 * time.Hour)
	now := time.Now()
	base2160 := store.MediaLink{Quality: ParseQuality("Show.2160p.HEVC.mp4"), IngestedAt: oldTime}
	fps60 := store.MediaLink{Quality: ParseQuality("Show.2160p.60fps.H.265.mp4"), IngestedAt: now}
	dv := store.MediaLink{Quality: ParseQuality("Film.2160p.DV.mkv"), IngestedAt: now}
	hdr10 := store.MediaLink{Quality: ParseQuality("Film.2160p.HDR10.mkv"), IngestedAt: oldTime}

	if !preferVersion("quality", fps60, base2160) {
		t.Fatal("60fps should upgrade non-60fps at same resolution")
	}
	if preferVersion("quality", store.MediaLink{Quality: base2160.Quality, IngestedAt: now.Add(time.Hour)}, fps60) {
		t.Fatal("non-60fps must not downgrade 60fps")
	}
	if !preferVersion("quality", dv, hdr10) {
		t.Fatal("DV should upgrade HDR10 at same resolution and FPS")
	}
	if preferVersion("quality", store.MediaLink{Quality: hdr10.Quality, IngestedAt: now.Add(time.Hour)}, dv) {
		t.Fatal("HDR10 must not downgrade DV")
	}

	// Verify movies keep full multi-version & wash support before library placement.
	for _, moviePolicy := range []string{"coexist", "quality"} {
		t.Run("movie-"+moviePolicy, func(t *testing.T) {
			st := reconcileStore(t)
			o := DefaultOptions()
			o.MovieVersionPolicy = moviePolicy
			if err := st.PutSetting(ctx, "organization", o); err != nil {
				t.Fatal(err)
			}
			if err := st.PutMedia(ctx, store.MediaEntry{
				ID: "m-old", RemoteID: "lib-m1", Name: "Matrix.1999.2160p.HDR10.mkv", SHA1: "SHA-HDR10",
				RemotePath: "电影/欧美电影/Matrix/Matrix.1999.2160p.HDR10.mkv",
				STRMPath:   "/strm/电影/欧美电影/Matrix/Matrix.strm",
			}); err != nil {
				t.Fatal(err)
			}
			if err := st.PutLink(ctx, store.MediaLink{
				RemoteID: "lib-m1", OutputPath: "/strm/电影/欧美电影/Matrix/Matrix.strm",
				Kind: "movie", TMDBID: 603, VersionGroup: "movie:603:0:0-0:",
				Quality: ParseQuality("Matrix.1999.2160p.HDR10.mkv"), IngestedAt: oldTime,
			}); err != nil {
				t.Fatal(err)
			}
			s := NewService(st, nil, nil, nil, DirectoryConfig{})
			details := &tmdb.Details{Kind: "movie", ID: 603, Title: "Matrix"}
			incoming := []sourceFile{
				{Entry: pan115.Entry{ID: "f-dv", Name: "Matrix.1999.2160p.DV.mkv", SHA1: "SHA-DV"}, Relative: "Matrix.1999.2160p.DV.mkv"},
				{Entry: pan115.Entry{ID: "f-60", Name: "Matrix.1999.2160p.60fps.mkv", SHA1: "SHA-60"}, Relative: "Matrix.1999.2160p.60fps.mkv"},
				{Entry: pan115.Entry{ID: "f-dup", Name: "Matrix.1999.2160p.HDR10.mkv", SHA1: "SHA-HDR10"}, Relative: "Matrix.1999.2160p.HDR10.mkv"},
			}
			selected, skipped, err := s.filterReceivedForPlacement(ctx, details, incoming)
			if err != nil {
				t.Fatal(err)
			}
			if len(selected) != 2 || len(skipped) != 1 || skipped[0].Entry.ID != "f-dup" {
				t.Fatalf("movie multi-version broken for policy=%s: selected=%+v skipped=%+v", moviePolicy, selected, skipped)
			}
		})
	}
}

func TestTVFirstTransferAndFollowUpsAlwaysUnifyIntoSingleShowAndSeasonFolders(t *testing.T) {
	ctx := context.Background()
	st := reconcileStore(t)
	pan := &copyingPan{reconcilePan: &reconcilePan{children: map[string][]pan115.Entry{
		"inbox": {
			{ID: "stage-loose", Name: "小城良方 - S01E20.mkv等2个文件 [接收中-job1]", Directory: true},
			{ID: "stage-messy", Name: "交锋[全40集][臻彩MAXPLUS] [接收中-job2]", Directory: true},
			{ID: "stage-s2", Name: "小城良方 S02 [接收中-job3]", Directory: true},
		},
		// Case 1: Loose videos at staging root, one missing S01 marker.
		"stage-loose": {
			{ID: "xc-e19", Name: "第19集.4K.mkv", Size: 100, SHA1: "SHA-XC-19"},
			{ID: "xc-e20", Name: "小城良方 - S01E20.mkv", Size: 200, SHA1: "SHA-XC-20"},
		},
		// Case 2: Messy release wrapper + junk nested subfolder + sidecar subtitle + spam txt.
		"stage-messy": {{ID: "messy-wrap", Name: "交锋[全40集][臻彩MAXPLUS]", Directory: true}},
		"messy-wrap":  {{ID: "messy-sub", Name: "臻彩MAXPLUS", Directory: true}},
		"messy-sub": {
			{ID: "jf-e01", Name: "交锋.2026.S01E01.2160p.mp4", Size: 300, SHA1: "SHA-JF-01"},
			{ID: "jf-sub", Name: "交锋.2026.S01E01.2160p.chs.srt", Size: 10, SHA1: "SHA-JF-SUB"},
			{ID: "jf-txt", Name: "更多资源请扫码.txt", Size: 5, SHA1: "SHA-JF-TXT"},
		},
		// Case 3: Follow-up Season 02 share where only child is Season 02 and episode lacks S02 prefix.
		"stage-s2": {{ID: "s2-dir", Name: "Season 02", Directory: true}},
		"s2-dir": {
			{ID: "xc-s2e01", Name: "01.4K.mkv", Size: 400, SHA1: "SHA-XC-S2E01"},
		},
	}}}

	s := NewService(st, pan, nil, nil, DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"})
	cfg := DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"}

	// Transfer 1: Loose 小城良方 files -> 电视剧/国产剧/小城良方 (2026)/Season 01/
	xcDetails := &tmdb.Details{Kind: "tv", ID: 285625, Title: "小城良方", Year: 2026, OriginalLanguage: "zh"}
	j1 := &store.TransferJob{ID: "job1", Source: "wecom", Status: "organizing", StageCID: "stage-loose"}
	placed1, err := s.placeReceived(ctx, cfg, j1, xcDetails)
	if err != nil {
		t.Fatalf("job1 failed: %v", err)
	}
	if len(placed1) != 2 {
		t.Fatalf("expected 2 placed files for job1, got %+v", placed1)
	}
	for _, f := range placed1 {
		got := filepath.ToSlash(f.Relative)
		if !strings.HasPrefix(got, "电视剧/国产剧/小城良方 (2026)/Season 01/") {
			t.Fatalf("loose TV file escaped unified Season 01 path: %s", got)
		}
	}

	// Transfer 2: Follow-up Season 02 for same show -> merges into SAME 小城良方 (2026) under Season 02/
	j3 := &store.TransferJob{ID: "job3", Source: "rss", Status: "organizing", StageCID: "stage-s2"}
	placed3, err := s.placeReceived(ctx, cfg, j3, xcDetails)
	if err != nil {
		t.Fatalf("job3 failed: %v", err)
	}
	if len(placed3) != 1 || filepath.ToSlash(placed3[0].Relative) != "电视剧/国产剧/小城良方 (2026)/Season 02/01.4K.mkv" {
		t.Fatalf("season 2 did not unify into same show folder: %+v", placed3)
	}

	// Transfer 3: Messy release wrapper with junk subfolder -> 电视剧/国产剧/交锋 (2026)/Season 01/
	jfDetails := &tmdb.Details{Kind: "tv", ID: 999001, Title: "交锋", Year: 2026, OriginalLanguage: "zh"}
	j2 := &store.TransferJob{ID: "job2", Source: "web", Status: "organizing", StageCID: "stage-messy"}
	placed2, err := s.placeReceived(ctx, cfg, j2, jfDetails)
	if err != nil {
		t.Fatalf("job2 failed: %v", err)
	}
	if len(placed2) != 2 {
		t.Fatalf("expected 1 video + 1 sidecar subtitle (excluding spam txt), got %+v", placed2)
	}
	for _, f := range placed2 {
		got := filepath.ToSlash(f.Relative)
		if !strings.HasPrefix(got, "电视剧/国产剧/交锋 (2026)/Season 01/") {
			t.Fatalf("messy release escaped canonical path: %s", got)
		}
	}

	// Verify 电视剧/国产剧 has ONLY two clean show folders and ZERO loose files or junk dirs.
	var tvCID, cnCID, xcCID, jfCID string
	for _, e := range pan.children["library"] {
		if e.Name == "电视剧" {
			tvCID = e.ID
		}
	}
	for _, e := range pan.children[tvCID] {
		if e.Name == "国产剧" {
			cnCID = e.ID
		}
	}
	cnChildren := pan.children[cnCID]
	if len(cnChildren) != 2 {
		t.Fatalf("expected exactly 2 clean show folders under 国产剧, got %+v", cnChildren)
	}
	for _, e := range cnChildren {
		if e.Name == "小城良方 (2026)" {
			xcCID = e.ID
		} else if e.Name == "交锋 (2026)" {
			jfCID = e.ID
		} else {
			t.Fatalf("unexpected non-canonical folder under 国产剧: %s", e.Name)
		}
	}
	// Verify 小城良方 (2026) has ONLY Season 01 and Season 02 (zero loose files at root).
	for _, e := range pan.children[xcCID] {
		if !e.Directory || (e.Name != "Season 01" && e.Name != "Season 02") {
			t.Fatalf("unexpected item at 小城良方 root: %+v", e)
		}
	}
	// Verify 交锋 (2026) has ONLY Season 01 (no 臻彩MAXPLUS junk subfolder, no loose files).
	if len(pan.children[jfCID]) != 1 || !pan.children[jfCID][0].Directory || pan.children[jfCID][0].Name != "Season 01" {
		t.Fatalf("unexpected structure at 交锋 root: %+v", pan.children[jfCID])
	}
}
