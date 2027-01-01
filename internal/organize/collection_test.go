package organize

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func TestMovieFolders(t *testing.T) {
	files := func(paths ...string) []sourceFile {
		var out []sourceFile
		for _, p := range paths {
			out = append(out, sourceFile{Entry: pan115.Entry{Name: filepath.Base(p)}, Relative: p})
		}
		return out
	}
	movies := movieFolders(files(
		"X战警系列/死侍.Deadpool.2016.BluRay/Deadpool.2016.2160p.mkv",
		"X战警系列/死侍.Deadpool.2016.BluRay/cover.jpg",
		"X战警系列/X战警：天启.X-Men.Apocalypse.2016/X-Men.Apocalypse.2016.mkv",
	))
	if len(movies) != 2 || movies["X战警系列/死侍.Deadpool.2016.BluRay"].Title != "死侍" {
		t.Fatalf("same year movies: %+v", movies)
	}
	for _, input := range [][]sourceFile{
		files("Show/Season 01/Show.2020.S01E01.mkv", "Show/Season 02/Show.2021.S02E01.mkv"),
		files("合集/剧名.2022/E01.mp4", "合集/剧名.2023/E02.mp4"),
		files("A.2000.1080p/A.2000.mkv", "A.2000.2160p/A.2000.mkv"),
		files("Film.1999/Film.1999.mkv", "Extras/Trailer.mkv"),
		files("电影/Film.1999.mkv", "电影/Film.2000.mkv"),
		files("Movie.2020/Film.2020.mkv", "Movie.2021/Film.2010.mkv"),
	} {
		if got := movieFolders(input); got != nil {
			t.Errorf("unexpected split: %+v", got)
		}
	}
}

func TestShareMovieCollectionIsolatedJobsAndRetry(t *testing.T) {
	ctx := context.Background()
	s, pan := shareUpdatesFixture(t)
	pan.snapshot.Title = "X战警系列"
	pan.snapshot.Entries[0].Name = pan.snapshot.Title
	item := func(dir, name string) pan115.ShareFile {
		return pan115.ShareFile{Relative: "X战警系列/" + dir + "/" + name, Entry: pan115.Entry{ID: name, Name: name, SHA1: "sha-" + name, PickCode: "pick", Size: 100}}
	}
	pan.snapshot.Files = []pan115.ShareFile{
		item("黑凤凰.X-Men.Dark.Phoenix.2019.BluRay", "X-Men.Dark.Phoenix.2019.2160p.mkv"),
		item("黑凤凰.X-Men.Dark.Phoenix.2019.BluRay", "movie.srt"),
		item("死侍.Deadpool.2016.BluRay", "Deadpool.2016.mkv"),
		item("死侍.Deadpool.2016.BluRay", "cover.jpg"),
	}
	const phoenix = `{"id":320288,"title":"X战警：黑凤凰","original_title":"Dark Phoenix","media_type":"movie","release_date":"2019-06-01","original_language":"en"}`
	const deadpool = `{"id":293660,"title":"死侍","media_type":"movie","release_date":"2016-02-01","original_language":"en"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/multi":
			switch r.URL.Query().Get("query") {
			case "黑凤凰":
				fmt.Fprintf(w, `{"results":[%s]}`, phoenix)
			case "死侍":
				fmt.Fprint(w, `{"results":[]}`)
			default:
				t.Errorf("unexpected query %s", r.URL.Query().Get("query"))
			}
		case "/movie/320288":
			fmt.Fprint(w, phoenix)
		case "/movie/293660":
			fmt.Fprint(w, deadpool)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	s.TMDB.BaseURL = server.URL
	var receipts, published int
	s.Notify = func(_ context.Context, _ string, msg notice.Message) {
		if strings.Contains(msg.Text(), "电影合集整理完成") {
			receipts++
		}
	}
	s.OnOrganized = func(_ context.Context, job *store.TransferJob, _ *tmdb.Details, files []store.MediaEntry) {
		if job.CollectionID == "" || len(files) != 1 {
			t.Fatal("publication not scoped to one movie")
		}
		published++
	}
	opts := DefaultOptions()
	opts.ReceiveCleanupMode = "immediate"
	if err := s.Store.PutSetting(ctx, "organization", opts); err != nil {
		t.Fatal(err)
	}
	submit := func() *store.TransferJob {
		j, err := s.SubmitShareMessage(ctx, "user1", "https://115.com/s/share-code", "fx1234", "", 0, ShareSubmissionOptions{CheckUpdates: true})
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	parent := submit()
	process := func(id string) *store.TransferJob {
		if err := s.process(ctx, id); err != nil {
			t.Fatal(err)
		}
		j, err := s.Store.GetJob(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	// Simulate a pre-upgrade waiting_match receipt: the receive executions
	// already exist, so a retry must not submit another receive.
	var sel shareSelection
	if err := s.Store.GetSetting(ctx, "share_selection:"+parent.ID, &sel); err != nil {
		t.Fatal(err)
	}
	parent.StageCID, _ = pan.Mkdir(ctx, "inbox", temporaryStageName(&sel.Snapshot, parent.ID))
	sel.Selected = sel.Snapshot.Files
	if err := s.receiveShareUpdate(ctx, parent, sel); err != nil {
		t.Fatal(err)
	}
	parent.Status, parent.Error = "waiting_match", "wrong wrapper"
	if err := s.Store.UpdateJob(ctx, parent); err != nil {
		t.Fatal(err)
	}
	if err := s.Retry(ctx, parent.ID); err != nil {
		t.Fatal(err)
	}
	parent = process(parent.ID)
	if parent.Status != "split" || parent.TMDBID != 0 || parent.Error != "" || len(pan.received) != 4 {
		t.Fatalf("parent: %+v received %v", parent, pan.received)
	}
	process(parent.ID)
	if s.Retry(ctx, parent.ID) == nil || s.Confirm(ctx, parent.ID, "movie", 293660) == nil {
		t.Fatal("whole-collection override allowed")
	}
	jobs, err := s.Store.QueuedJobs(ctx)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("queued %+v %v", jobs, err)
	}
	var wait, done *store.TransferJob
	for _, j := range jobs {
		if j.CollectionID != parent.ID || j.ShareURL != "" || j.Sender != "user1" {
			t.Fatalf("bad child: %+v", j)
		}
		got := process(j.ID)
		switch got.Status {
		case "waiting_match":
			wait = got
		case "completed":
			done = got
		default:
			t.Fatalf("status %s: %s", got.Status, got.Error)
		}
	}
	if done == nil || done.TMDBID != 320288 || wait == nil || wait.TMDBID != 0 || wait.StageCID == done.StageCID || len(pan.deletes) != 0 {
		t.Fatalf("partial result: %+v %+v deletes=%v", wait, done, pan.deletes)
	}
	if err := s.Confirm(ctx, wait.ID, "movie", 293660); err != nil {
		t.Fatal(err)
	}
	completeSubmitted(t, s, wait)
	if receipts != 1 || published != 2 {
		t.Fatalf("got %d receipts and %d publications", receipts, published)
	}
	if len(pan.received) != 4 || pan.copies != 2 || len(pan.deletes) != 1 || pan.deletes[0] != parent.StageCID {
		t.Fatalf("receives %v copies %d deletes %v", pan.received, pan.copies, pan.deletes)
	}
	links, err := s.Store.ListLinks(ctx)
	if err != nil || len(links) != 2 {
		t.Fatalf("links: %+v %v", links, err)
	}
	for _, l := range links {
		if _, err := os.Stat(l.OutputPath); err != nil {
			t.Fatal(err)
		}
		if (l.TMDBID == 320288) != (l.InboxID == done.StageCID) || (l.TMDBID == 293660) != (l.InboxID == wait.StageCID) {
			t.Fatalf("crossed links: %+v", l)
		}
	}
	if old := submit(); !old.Duplicate || old.ID != parent.ID {
		t.Fatal("receipt lost")
	}
	pan.snapshot.Files = append(pan.snapshot.Files, item("金刚狼2.The.Wolverine.2013", "The.Wolverine.2013.mkv"))
	update := submit()
	if process(update.ID).Status != "split" || len(pan.received) != 5 {
		t.Fatal("incremental update not isolated")
	}
	jobs, err = s.Store.QueuedJobs(ctx)
	if err != nil || len(jobs) != 1 || !strings.HasPrefix(jobs[0].Title, "金刚狼2") || jobs[0].CollectionID != update.ID {
		t.Fatalf("new movie: %+v %v", jobs, err)
	}
	pan.children[jobs[0].StageCID] = nil
	if s.process(ctx, jobs[0].ID) == nil || len(pan.received) != 5 {
		t.Fatal("missing source must not trigger another receive")
	}
}

func TestMovieReleaseRequiresCorroboration(t *testing.T) {
	h := tmdb.Hint{Kind: "movie", Title: "X战警前传金刚狼", Year: 2009}
	video := tmdb.ExtractHint("X-Men.Origins.Wolverine.2009.mkv")
	c := tmdb.Candidate{Kind: "movie", ID: 2080, Title: "金刚狼", OriginalTitle: "X-Men Origins: Wolverine", Year: 2009}
	if _, ok := tmdb.AutoMatch(tmdb.RankMovieRelease(h, video, []tmdb.Candidate{c})); !ok {
		t.Fatal("exact original title ignored")
	}
	if _, ok := tmdb.AutoMatch(tmdb.RankMovieRelease(h, video, []tmdb.Candidate{c, c})); ok {
		t.Fatal("tied results accepted")
	}
	c.Year++
	if _, ok := tmdb.AutoMatch(tmdb.RankMovieRelease(h, video, []tmdb.Candidate{c})); ok {
		t.Fatal("wrong year accepted")
	}
	h.Title, h.Year = "黑凤凰", 2019
	c.Title, c.OriginalTitle, c.Year = "X战警：黑凤凰", "Dark Phoenix", 2019
	video = tmdb.ExtractHint("Another.Movie.2019.mkv")
	if _, ok := tmdb.AutoMatch(tmdb.RankMovieRelease(h, video, []tmdb.Candidate{c})); ok {
		t.Fatal("one-sided suffix accepted")
	}
}
