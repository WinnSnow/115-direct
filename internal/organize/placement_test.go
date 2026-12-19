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

func TestPerSubscriptionUpgradeAndWatchedProtection(t *testing.T) {
	ctx := context.Background()
	st := reconcileStore(t)

	// Default options: Movie=coexist, TV=keep
	opts := DefaultOptions()
	if opts.MovieVersionPolicy != "coexist" || opts.TVVersionPolicy != "keep" {
		t.Fatalf("expected defaults movie=coexist tv=keep, got %+v", opts)
	}
	if err := st.PutSetting(ctx, "organization", opts); err != nil {
		t.Fatal(err)
	}

	// Seed existing TV episodes: S04E06 (0P mtcang, unwatched), S04E07 (1080P, WATCHED), S04E08 (2160P, unwatched)
	oldTime := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, seed := range []struct {
		id   string
		ep   int
		name string
	}{
		{"old-e06", 6, "mtcang.mp4"},
		{"old-e07", 7, "Tulsa.King.S04E07.1080p.mkv"},
		{"old-e08", 8, "Tulsa.King.S04E08.2160p.WEB-DL.H.265.mkv"},
	} {
		_ = st.PutMedia(ctx, store.MediaEntry{ID: "m-" + seed.id, RemoteID: seed.id, Name: seed.name, SHA1: "SHA-" + seed.id})
		_ = st.PutLink(ctx, store.MediaLink{
			RemoteID: seed.id, OutputPath: "/strm/tv/S04E0" + string(rune('0'+seed.ep)) + ".strm",
			Kind: "tv", TMDBID: 153312, Season: 4, Episode: seed.ep, EpisodeEnd: seed.ep,
			VersionGroup: "tv:153312:4:" + string(rune('0'+seed.ep)) + "-" + string(rune('0'+seed.ep)) + ":",
			Quality:      ParseQuality(seed.name), IngestedAt: oldTime,
		})
	}
	// Seed existing Movie: 1080p
	_ = st.PutMedia(ctx, store.MediaEntry{ID: "m-mov", RemoteID: "old-mov", Name: "Dune.2021.1080p.mkv", SHA1: "SHA-MOV"})
	_ = st.PutLink(ctx, store.MediaLink{
		RemoteID: "old-mov", OutputPath: "/strm/movie/Dune.strm",
		Kind: "movie", TMDBID: 438631, VersionGroup: "movie:438631:0:0-0:",
		Quality: ParseQuality("Dune.2021.1080p.mkv"), IngestedAt: oldTime,
	})

	s := NewService(st, nil, nil, nil, DirectoryConfig{})
	s.Watched = func(_ context.Context, kind string, tmdbID int64) store.WatchedState {
		if kind == "tv" && tmdbID == 153312 {
			return store.WatchedState{
				Configured: true, Reachable: true,
				Episodes: map[int]map[int]bool{4: {7: true}}, // E07 watched, E06 & E08 unwatched
			}
		}
		if kind == "movie" && tmdbID == 438631 {
			return store.WatchedState{Configured: true, Reachable: true, MoviePlayed: true}
		}
		return store.WatchedState{Configured: true, Reachable: true}
	}

	tvDetails := &tmdb.Details{Kind: "tv", ID: 153312, Title: "塔尔萨之王"}
	tvIncoming := []sourceFile{
		{Entry: pan115.Entry{ID: "new-e06", Name: "Tulsa.King.S04E06.2160p.Atmos.H.265.mkv", SHA1: "SHA-NEW-6"}},
		{Entry: pan115.Entry{ID: "new-e07", Name: "Tulsa.King.S04E07.2160p.Atmos.H.265.mkv", SHA1: "SHA-NEW-7"}},
		{Entry: pan115.Entry{ID: "new-e08", Name: "Tulsa.King.S04E08.2160p.WEB-DL.H.265.mkv", SHA1: "SHA-NEW-8"}},
	}

	// 1. Default (AllowUpgrade=false): TV policy is "keep" -> ALL 3 skipped!
	sel0, skip0, err := s.filterReceivedForPlacementWithUpgrade(ctx, tvDetails, tvIncoming, jobUpgradeHint{})
	if err != nil || len(sel0) != 0 || len(skip0) != 3 {
		t.Fatalf("expected default keep to skip all 3, got sel=%d skip=%d err=%v", len(sel0), len(skip0), err)
	}

	// 2. Per-subscription AllowUpgrade=true, SkipWatchedUpgrade=true:
	//    - E06 (0P -> 2160P Atmos, unwatched) -> SELECTED!
	//    - E07 (1080P -> 2160P Atmos, WATCHED) -> SKIPPED!
	//    - E08 (2160P -> equal 2160P, unwatched) -> SKIPPED (strictly higher only)!
	sel1, skip1, err := s.filterReceivedForPlacementWithUpgrade(ctx, tvDetails, tvIncoming, jobUpgradeHint{AllowUpgrade: true, SkipWatchedUpgrade: true})
	if err != nil || len(sel1) != 1 || sel1[0].Entry.ID != "new-e06" || len(skip1) != 2 {
		t.Fatalf("expected ONLY unwatched strictly-higher E06 selected, got sel=%+v skip=%+v err=%v", sel1, skip1, err)
	}

	// 3. Per-subscription AllowUpgrade=true, SkipWatchedUpgrade=false:
	//    - E06 & E07 selected; equal-quality E08 STILL skipped!
	sel2, skip2, err := s.filterReceivedForPlacementWithUpgrade(ctx, tvDetails, tvIncoming, jobUpgradeHint{AllowUpgrade: true, SkipWatchedUpgrade: false})
	if err != nil || len(sel2) != 2 || len(skip2) != 1 || skip2[0].Entry.ID != "new-e08" {
		t.Fatalf("expected E06 & E07 selected and equal E08 skipped, got sel=%+v skip=%+v err=%v", sel2, skip2, err)
	}

	// 4. Movie: watched movie with SkipWatchedUpgrade=true -> SKIPPED; with SkipWatchedUpgrade=false -> SELECTED!
	movDetails := &tmdb.Details{Kind: "movie", ID: 438631, Title: "Dune"}
	movIncoming := []sourceFile{{Entry: pan115.Entry{ID: "new-mov", Name: "Dune.2021.2160p.HDR.mkv", SHA1: "SHA-NEW-MOV"}}}
	msel1, _, _ := s.filterReceivedForPlacementWithUpgrade(ctx, movDetails, movIncoming, jobUpgradeHint{AllowUpgrade: true, SkipWatchedUpgrade: true})
	if len(msel1) != 0 {
		t.Fatalf("expected watched movie upgrade skipped, got %+v", msel1)
	}
	msel2, _, _ := s.filterReceivedForPlacementWithUpgrade(ctx, movDetails, movIncoming, jobUpgradeHint{AllowUpgrade: true, SkipWatchedUpgrade: false})
	if len(msel2) != 1 {
		t.Fatalf("expected unwatched-ignore movie upgrade selected, got %+v", msel2)
	}
}

func TestMovieVersionsUnifyIntoSingleMovieDirWithNamedVersionSubfolders(t *testing.T) {
	ctx := context.Background()
	st := reconcileStore(t)
	pan := &copyingPan{reconcilePan: &reconcilePan{children: map[string][]pan115.Entry{
		"inbox": {
			{ID: "stage-web", Name: "[怒之杀 2026][外挂中字].Mutiny.2026.2160p.AMZN.WEB-DL [接收中-m1]", Directory: true},
			{ID: "stage-remux", Name: "Mutiny.2026.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.7.1.Atmos原盘中字老K [接收中-m2]", Directory: true},
		},
		"stage-web": {
			{ID: "m1-vid", Name: "Mutiny.2026.2160p.AMZN.WEB-DL.DDP5.1.H.265-TRB.mkv", Size: 1800, SHA1: "SHA-WEB"},
			{ID: "m1-sub1", Name: "Mutiny.2026.2160p.AMZN.WEB-DL.DDP5.1.H.265-TRB.srt", Size: 10, SHA1: "SHA-S1"},
			{ID: "m1-sub2", Name: "Mutiny.2026.2160p.AMZN.WEB-DL.DDP5.1.H.265-TRB TWENG.srt", Size: 11, SHA1: "SHA-S2"},
		},
		"stage-remux": {
			{ID: "m2-vid", Name: "Mutiny.2026.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.7.1.Atmos-老K.mkv", Size: 5000, SHA1: "SHA-REMUX"},
		},
	}}}

	s := NewService(st, pan, nil, nil, DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"})
	cfg := DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"}
	det := &tmdb.Details{Kind: "movie", ID: 1288445, Title: "怒之杀", Year: 2026, OriginalLanguage: "en"}

	// Transfer 1: WEB-DL + 2 subtitles
	p1, err := s.placeReceived(ctx, cfg, &store.TransferJob{ID: "m1", Source: "wecom", StageCID: "stage-web"}, det)
	if err != nil {
		t.Fatalf("WEB-DL placement failed: %v", err)
	}
	if len(p1) != 3 {
		t.Fatalf("expected 1 video + 2 sidecar subtitles placed, got %+v", p1)
	}
	wantWebRel := "电影/欧美电影/怒之杀 (2026)/怒之杀 (2026) - 2160P WEB-DL H265/Mutiny.2026.2160p.AMZN.WEB-DL.DDP5.1.H.265-TRB.mkv"
	foundWeb := false
	for _, f := range p1 {
		if filepath.ToSlash(f.Relative) == wantWebRel {
			foundWeb = true
		}
	}
	if !foundWeb {
		t.Fatalf("expected WEB-DL under %q, got %+v", wantWebRel, p1)
	}

	// Transfer 2: UHD BluRay REMUX TrueHD Atmos -> MUST go under the SAME "怒之杀 (2026)" folder in its own version subfolder!
	p2, err := s.placeReceived(ctx, cfg, &store.TransferJob{ID: "m2", Source: "wecom", StageCID: "stage-remux"}, det)
	if err != nil {
		t.Fatalf("REMUX placement failed: %v", err)
	}
	wantRemuxRel := "电影/欧美电影/怒之杀 (2026)/怒之杀 (2026) - UHD BLURAY REMUX HDR HEVC TRUEHD ATMOS/Mutiny.2026.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.7.1.Atmos-老K.mkv"
	if len(p2) != 1 || filepath.ToSlash(p2[0].Relative) != wantRemuxRel {
		t.Fatalf("expected REMUX under %q, got %+v", wantRemuxRel, p2)
	}

	// Verify 欧美电影 has ONLY ONE movie folder "怒之杀 (2026)" containing TWO cleanly named version subfolders!
	var movieCatCID, euCID, workCID string
	for _, e := range pan.children["library"] {
		if e.Name == "电影" {
			movieCatCID = e.ID
		}
	}
	for _, e := range pan.children[movieCatCID] {
		if e.Name == "欧美电影" {
			euCID = e.ID
		}
	}
	if len(pan.children[euCID]) != 1 || pan.children[euCID][0].Name != "怒之杀 (2026)" {
		t.Fatalf("expected single unified folder '怒之杀 (2026)' under 欧美电影, got %+v", pan.children[euCID])
	}
	workCID = pan.children[euCID][0].ID
	if len(pan.children[workCID]) != 2 {
		t.Fatalf("expected 2 version subfolders inside 怒之杀 (2026), got %+v", pan.children[workCID])
	}
}

func TestCleanupReceivedRSSPrefixDismissedFailedAndOrphanStages(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	vault, err := secure.LoadOrCreate(filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dbPath, vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Now()
	pan := &copyingPan{reconcilePan: &reconcilePan{children: map[string][]pan115.Entry{
		"inbox": {
			{ID: "stage-rss-done", Name: "[接收中-rss-abc123def456] 小城良方 S01E01", Directory: true, CreatedAt: now.Add(-8 * 24 * time.Hour)},
			{ID: "stage-dismissed", Name: "通往遥远过去的阶梯 (1995) [接收中-badjob01]", Directory: true, CreatedAt: now.Add(-10 * time.Minute)},
			{ID: "stage-fail-empty", Name: "小城良方 E29 [接收中-fail0001]", Directory: true, CreatedAt: now.Add(-10 * time.Minute)},
			{ID: "stage-fail-fresh", Name: "刚失败任务 [接收中-fail0002]", Directory: true, CreatedAt: now.Add(-10 * time.Minute)},
			{ID: "stage-rss-orphan", Name: "[接收中-rss-deadbeef0001] 已取消离线", Directory: true, CreatedAt: now.Add(-2 * time.Hour)},
			{ID: "stage-rss-active", Name: "[接收中-rss-livefeed0002] 下载中离线", Directory: true, CreatedAt: now.Add(-2 * time.Hour)},
		},
		"stage-rss-done":   {{ID: "rss-f1", Name: "Show.S01E01.mkv", Size: 100}},
		"stage-dismissed":  {{ID: "bad-f1", Name: "Wrong.Movie.mkv", Size: 100}},
		"stage-fail-empty": {},
		"stage-fail-fresh": {{ID: "retry-f1", Name: "Keep.For.Retry.mkv", Size: 100}},
		"stage-rss-orphan": {},
		"stage-rss-active": {},
		"lib-show":         {{ID: "lib-f1", Name: "Show.S01E01.mkv", Size: 100}},
	}}}

	cfg := DirectoryConfig{InboxCID: "inbox", LibraryCID: "library"}
	if err := st.PutSetting(ctx, "directories", cfg); err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.ReceiveCleanupMode = "after_days"
	opts.ReceiveCleanupDays = 7
	if err := st.PutSetting(ctx, "organization", opts); err != nil {
		t.Fatal(err)
	}

	// Create transfer jobs
	jobs := []*store.TransferJob{
		{ID: "rss-1122334455667788", Source: "rss", Status: "completed", StageCID: "stage-rss-done", Title: "小城良方"},
		{ID: "badjob01xxxx", Source: "wecom", Status: "dismissed", StageCID: "stage-dismissed", Title: "塔尔萨之王"},
		{ID: "fail0001xxxx", Source: "wecom", Status: "failed", StageCID: "stage-fail-empty", Title: "小城良方"},
		{ID: "fail0002xxxx", Source: "wecom", Status: "failed", StageCID: "stage-fail-fresh", Title: "刚失败任务"},
	}
	for _, j := range jobs {
		if err := st.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
		if err := st.UpdateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.PutSetting(ctx, "placement:rss-1122334455667788", placement{CID: "lib-show"}); err != nil {
		t.Fatal(err)
	}
	// Backdate completed RSS job beyond 7 days
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rawDB.Close()
	if _, err := rawDB.ExecContext(ctx, `UPDATE transfer_jobs SET created_at=? WHERE id=?`, now.Add(-8*24*time.Hour), "rss-1122334455667788"); err != nil {
		t.Fatal(err)
	}

	// Mark stage-rss-active as an active downloading RSS item
	if err := st.PutRSSItem(ctx, &store.RSSItem{
		ID:             "ri-livefeed0002",
		SubscriptionID: "manual",
		InfoHash:       "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Title:          "下载中离线",
		Status:         "downloading",
		StageCID:       "stage-rss-active",
		CreatedAt:      now.Add(-2 * time.Hour),
		UpdatedAt:      now.Add(-2 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	s := NewService(st, pan, nil, nil, cfg)
	res, err := s.CleanupReceived(ctx)
	if err != nil {
		t.Fatalf("CleanupReceived failed: %v", err)
	}
	deleted := map[string]bool{}
	for _, id := range pan.deletes {
		deleted[id] = true
	}
	for _, want := range []string{"stage-rss-done", "stage-dismissed", "stage-fail-empty", "stage-rss-orphan"} {
		if !deleted[want] {
			t.Fatalf("expected %s to be deleted; deletes=%v res=%+v", want, pan.deletes, res)
		}
	}
	for _, keep := range []string{"stage-fail-fresh", "stage-rss-active"} {
		if deleted[keep] {
			t.Fatalf("expected %s to be preserved; deletes=%v res=%+v", keep, pan.deletes, res)
		}
	}
	if res.Removed != 4 {
		t.Fatalf("expected Removed=4, got %+v", res)
	}
}
