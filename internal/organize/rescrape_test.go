package organize

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type rescrapeFixture struct {
	s       *Service
	links   map[string]store.MediaLink
	calls   []string
	picture []byte
	body    string
}

func newRescrapeFixture(t *testing.T) *rescrapeFixture {
	t.Helper()
	ctx, st := t.Context(), reconcileStore(t)
	cfg := DirectoryConfig{STRMPath: t.TempDir(), PendingPath: t.TempDir()}
	client := tmdb.New(func(context.Context) (string, error) { return "fixture", nil })
	client.Cache = st
	f := &rescrapeFixture{s: NewService(st, nil, client, nil, cfg), links: map[string]store.MediaLink{}}
	f.s.Refresh = func(context.Context) error { t.Fatal("unexpected full library refresh"); return nil }
	f.s.OnPublished = func(...string) { t.Fatal("unexpected publication") }
	f.s.OnOrganized = func(context.Context, *store.TransferJob, *tmdb.Details, []store.MediaEntry) {
		t.Fatal("unexpected ingestion hook")
	}
	f.body = `{"id":42,"season_number":1,"name":"第一季","poster_path":"/poster.jpg","episodes":[
		{"episode_number":2,"id":102,"name":"新第二集","still_path":"/two.jpg"},
		{"episode_number":1,"id":101,"name":"新第一集","still_path":"/one.jpg"}]}`
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.White)
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	f.picture = b.Bytes()
	client.HTTP = &http.Client{Transport: imageTransport(func(r *http.Request) (*http.Response, error) {
		var body, mime string
		mime = "application/json"
		f.calls = append(f.calls, r.URL.Path)
		switch r.URL.Path {
		case "/3/tv/77":
			body = `{"id":77,"name":"示例剧","poster_path":"/title.jpg","backdrop_path":"/fanart.jpg","seasons":[{"id":42,"season_number":1},{"id":43,"season_number":2}]}`
		case "/3/movie/88":
			body = `{"id":88,"title":"示例电影","poster_path":"/film.jpg"}`
		case "/3/tv/77/season/1":
			body = f.body
		case "/3/tv/77/season/2":
			body = `{"id":43,"season_number":2,"name":"第二季","episodes":[{"episode_number":1,"id":201,"name":"新的一季"}]}`
		default:
			if r.URL.Host != "image.tmdb.org" {
				t.Fatalf("unexpected request %s", r.URL)
			}
			body, mime = string(f.picture), "image/jpeg"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {mime}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	for _, tc := range []struct {
		id              string
		season, episode int
	}{{"a", 1, 1}, {"b", 1, 2}, {"c", 2, 1}, {"movie", 0, 0}} {
		title := filepath.Join(cfg.STRMPath, "电视剧", "国产剧", "示例剧")
		path := filepath.Join(title, fmt.Sprintf("Season %02d", tc.season), tc.id+".strm")
		kind, tmdbID := "tv", int64(77)
		if tc.id == "movie" {
			title = filepath.Join(cfg.STRMPath, "电影", "华语电影", "示例电影")
			path = filepath.Join(title, "片名.strm")
			kind, tmdbID = "movie", 88
		}
		if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("preserve:"+tc.id), 0640); err != nil {
			t.Fatal(err)
		}
		l := store.MediaLink{RemoteID: tc.id, OutputPath: path, TitlePath: title, Kind: kind, TMDBID: tmdbID, Season: tc.season, Episode: tc.episode, EpisodeEnd: tc.episode}
		if err := st.PutLink(ctx, l); err != nil {
			t.Fatal(err)
		}
		f.links[tc.id] = l
	}
	return f
}

func (f *rescrapeFixture) run(t *testing.T, req RescrapeRequest) RescrapeResult {
	t.Helper()
	ctx := t.Context()
	preview, err := f.s.PreviewRescrape(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Digest = preview.Digest
	j, err := f.s.SubmitRescrape(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.process(ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	saved, err := f.s.Store.GetJob(ctx, j.ID)
	if err != nil || saved.Status != "completed" || saved.Source != "rescrape" {
		t.Fatalf("%+v %v", saved, err)
	}
	var result RescrapeResult
	if err := json.Unmarshal(saved.Actual, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestRescrapeSelectionAndJobGuards(t *testing.T) {
	ctx, f := t.Context(), newRescrapeFixture(t)
	const title = "电视剧/国产剧/示例剧"
	const season = title + "/Season 01"
	for _, tc := range []struct {
		r                      RescrapeRequest
		files, titles, seasons int
		title, season          bool
	}{
		{RescrapeRequest{RemoteIDs: []string{"a"}}, 1, 1, 1, false, false},
		{RescrapeRequest{Paths: []string{season + "/a.strm"}, Scope: "season"}, 2, 1, 1, false, true},
		{RescrapeRequest{RemoteIDs: []string{"a"}, Scope: "title"}, 3, 1, 2, true, true},
		{RescrapeRequest{Paths: []string{title, season}}, 3, 1, 2, true, true},
		{RescrapeRequest{Paths: []string{season}}, 2, 1, 1, false, true},
		{RescrapeRequest{RemoteIDs: []string{"movie", "a", "a"}}, 2, 2, 1, true, false},
	} {
		p, err := f.s.PreviewRescrape(ctx, tc.r)
		if err != nil || p.Files != tc.files || p.Titles != tc.titles || p.Seasons != tc.seasons || p.TitleFiles != tc.title || p.SeasonFiles != tc.season {
			t.Fatalf("bad scope %+v: %+v %v", tc.r, p, err)
		}
	}
	for _, r := range []RescrapeRequest{
		{}, {Paths: []string{"."}}, {Paths: []string{"电视剧/国产剧"}}, {Paths: []string{season + "/a.nfo"}},
		{Paths: []string{f.links["a"].OutputPath}}, {Paths: []string{"../" + season}},
		{RemoteIDs: []string{"a", "unknown"}}, {RemoteIDs: []string{"a", "b"}, Scope: "season"},
		{RemoteIDs: []string{"a"}, Paths: []string{season}}, {RemoteIDs: []string{"movie"}, Scope: "title"},
	} {
		if _, err := f.s.PreviewRescrape(ctx, r); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	req := RescrapeRequest{Paths: []string{season}, Mode: "refresh"}
	p, err := f.s.PreviewRescrape(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	for _, digest := range []string{"", "stale"} {
		req.Digest = digest
		if _, err := f.s.SubmitRescrape(ctx, req); err == nil {
			t.Fatal("accepted invalid preview")
		}
	}
	req.Digest = p.Digest
	j, err := f.s.SubmitRescrape(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SubmitRescrape(ctx, req); err == nil {
		t.Fatal("queued duplicate")
	}
	l := f.links["b"]
	l.Unavailable = true
	if err := f.s.Store.PutLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	if err := f.s.process(ctx, j.ID); err == nil {
		t.Fatal("changed selection processed")
	}
	saved, err := f.s.Store.GetJob(ctx, j.ID)
	if err != nil || saved.Status != "failed" || len(f.calls) != 0 {
		t.Fatalf("unwanted side effect %+v, %v, %v", saved, err, f.calls)
	}
	if err := os.Rename(f.links["a"].OutputPath, f.links["a"].OutputPath+".test"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f.links["movie"].OutputPath, f.links["a"].OutputPath); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.PreviewRescrape(ctx, RescrapeRequest{RemoteIDs: []string{"a"}}); err == nil {
		t.Fatal("unmanaged symlink accepted")
	}
}

func TestRescrapeOnlySelectedEpisodeAndOwnedFiles(t *testing.T) {
	ctx, f := t.Context(), newRescrapeFixture(t)
	links, _ := f.s.Store.ListLinks(ctx)
	stem := sidecarStem(f.links["a"].OutputPath)
	thumb, nfo := stem+"-thumb.jpg", stem+".nfo"
	dir := filepath.Dir(stem)
	for _, p := range []string{thumb, nfo} {
		if err := f.s.writeAsset(ctx, f.s.Defaults.STRMPath, p, []byte("old"), []string{"a"}); err != nil {
			t.Fatal(err)
		}
	}
	req := RescrapeRequest{RemoteIDs: []string{"a"}, Mode: "refresh"}
	result := f.run(t, req)
	if result.Files != 1 || result.NFOs != 1 || result.Images != 1 || !reflect.DeepEqual(f.calls, []string{"/3/tv/77", "/3/tv/77/season/1", "/t/p/w780/one.jpg"}) {
		t.Fatalf("%+v %v", result, f.calls)
	}
	read := func(p string) []byte {
		v, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	if !bytes.Equal(read(thumb), f.picture) || !strings.Contains(string(read(nfo)), "新第一集") {
		t.Fatal("stale sidecars")
	}
	for _, path := range []string{filepath.Join(dir, "poster.jpg"), filepath.Join(dir, "season.nfo"), filepath.Join(f.links["a"].TitlePath, "tvshow.nfo"), sidecarStem(f.links["b"].OutputPath) + ".nfo"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("out-of-scope write %s", path)
		}
	}
	f.picture = []byte("not a valid JPEG")
	result = f.run(t, req)
	if result.FailedImages != 1 || result.Images != 0 || result.NFOs != 0 || len(read(thumb)) < 50 {
		t.Fatalf("bad image published: %+v", result)
	}
	for _, p := range []string{thumb, nfo} {
		if err := os.WriteFile(p, []byte("mine"), 0640); err != nil {
			t.Fatal(err)
		}
	}
	result = f.run(t, req)
	if result.Protected != 2 || string(read(nfo)) != "mine" || string(read(thumb)) != "mine" {
		t.Fatalf("manual changes overwritten %+v", result)
	}
	after, _ := f.s.Store.ListLinks(ctx)
	if !reflect.DeepEqual(links, after) {
		t.Fatal("links changed")
	}
	for id, l := range f.links {
		if string(read(l.OutputPath)) != "preserve:"+id {
			t.Fatalf("STRM %s changed", id)
		}
	}
}

func TestRescrapeMissingPicturesAndWholeTitle(t *testing.T) {
	f := newRescrapeFixture(t)
	stem := sidecarStem(f.links["a"].OutputPath)
	for _, p := range []string{stem + ".nfo", stem + "-thumb.jpg"} {
		if err := os.WriteFile(p, []byte("mine"), 0640); err != nil {
			t.Fatal(err)
		}
	}
	req := RescrapeRequest{RemoteIDs: []string{"a"}, Scope: "season", Mode: "missing_images"}
	result := f.run(t, req)
	if result.Files != 2 || result.Images != 2 || result.NFOs != 0 || result.Unchanged != 1 || len(f.calls) != 4 {
		t.Fatalf("%+v %v", result, f.calls)
	}
	other := sidecarStem(f.links["b"].OutputPath)
	if _, err := os.Stat(other + ".nfo"); !os.IsNotExist(err) {
		t.Fatal("wrote NFO in missing-only mode")
	}
	for _, p := range []string{stem + ".nfo", stem + "-thumb.jpg"} {
		if got, _ := os.ReadFile(p); string(got) != "mine" {
			t.Fatal("replaced existing file")
		}
	}
	req.Mode, req.Scope = "refresh", "title"
	result = f.run(t, req)
	if result.Files != 3 || result.Images != 2 || result.Protected != 2 || result.MissingImages != 2 || result.NFOs != 5 {
		t.Fatalf("bad whole-show result %+v", result)
	}
	poster, err := f.s.Store.Asset(t.Context(), filepath.Join(filepath.Dir(stem), "poster.jpg"))
	if err != nil || !reflect.DeepEqual(poster.Owners, []string{"a", "b"}) {
		t.Fatalf("season ownership %+v %v", poster, err)
	}
	result = f.run(t, RescrapeRequest{RemoteIDs: []string{"movie"}, Mode: "refresh"})
	if result.Files != 1 || result.NFOs != 2 || result.Images != 1 || result.MissingImages != 1 {
		t.Fatalf("movie %+v", result)
	}
}

func TestRescrapeRefreshesOnlyChangedItems(t *testing.T) {
	f := newRescrapeFixture(t)
	const title = "电视剧/国产剧/示例剧"
	const season = title + "/Season 01"
	const movie = "电影/华语电影/示例电影/片名.strm"
	var calls [][]string
	f.s.RefreshRescraped = func(ctx context.Context, paths []string) (int, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded notification")
		}
		calls = append(calls, paths)
		return len(paths), nil
	}
	req := RescrapeRequest{Paths: []string{season, movie}, Mode: "missing_images"}
	got := f.run(t, req)
	want := []string{movie, season, season + "/a.strm", season + "/b.strm"}
	if len(calls) != 1 || !reflect.DeepEqual(calls[0], want) || !strings.Contains(got.Jellyfin, "4 个条目") {
		t.Fatalf("image-only batch: %v %+v", calls, got)
	}
	got = f.run(t, req)
	if len(calls) != 1 || !strings.Contains(got.Jellyfin, "未通知") {
		t.Fatalf("unchanged batch: %v %+v", calls, got)
	}
	req.Mode = "refresh"
	got = f.run(t, req)
	if got.Images != 0 || got.NFOs == 0 || len(calls) != 2 || !reflect.DeepEqual(calls[1], want) {
		t.Fatalf("NFO-only batch: %v %+v", calls, got)
	}
	got = f.run(t, RescrapeRequest{Paths: []string{title}, Mode: "refresh"})
	want = []string{title, title + "/Season 02", title + "/Season 02/c.strm"}
	if len(calls) != 3 || !reflect.DeepEqual(calls[2], want) {
		t.Fatalf("whole series: %v %+v", calls, got)
	}
}

func TestRescrapeNotificationFailureKeepsResult(t *testing.T) {
	f := newRescrapeFixture(t)
	f.s.RefreshRescraped = func(ctx context.Context, paths []string) (int, error) {
		if !reflect.DeepEqual(paths, []string{"电视剧/国产剧/示例剧/Season 01/a.strm"}) {
			t.Fatalf("wrong episode: %v", paths)
		}
		return 0, fmt.Errorf("offline")
	}
	got := f.run(t, RescrapeRequest{RemoteIDs: []string{"a"}, Mode: "refresh"})
	if got.Images != 1 || got.NFOs != 1 || !strings.Contains(got.Jellyfin, "0/1") {
		t.Fatalf("lost local results: %+v", got)
	}
}

func TestRescrapeMismatchBeforeWritingAndAssetReplay(t *testing.T) {
	f, ctx := newRescrapeFixture(t), t.Context()
	f.s.RefreshRescraped = func(context.Context, []string) (int, error) {
		t.Fatal("failed validation must not notify Jellyfin")
		return 0, nil
	}
	nfo := sidecarStem(f.links["b"].OutputPath) + ".nfo"
	if err := os.WriteFile(nfo, []byte(`<episodedetails><uniqueid type="tmdb">9999</uniqueid></episodedetails>`), 0640); err != nil {
		t.Fatal(err)
	}
	req := RescrapeRequest{RemoteIDs: []string{"a"}, Scope: "season", Mode: "refresh"}
	p, err := f.s.PreviewRescrape(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Digest = p.Digest
	j, err := f.s.SubmitRescrape(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.process(ctx, j.ID); err == nil || !strings.Contains(err.Error(), "TMDB ID") {
		t.Fatalf("expected mismatch: %v", err)
	}
	if items, _ := f.s.Store.Assets(ctx); len(items) != 0 {
		t.Fatalf("partial writes: %d", len(items))
	}
	if got, _ := f.s.TMDB.CachedScheduleSeason(ctx, 77, 1, 0); got != nil {
		t.Fatal("invalid season cached")
	}
	path := sidecarStem(f.links["a"].OutputPath) + ".nfo"
	for _, v := range []string{"A", "B", "A", "B"} {
		if err := f.s.writeAsset(ctx, f.s.Defaults.STRMPath, path, []byte(v), []string{"a"}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		asset, e := f.s.Store.Asset(ctx, path)
		if err != nil || e != nil || string(data) != v || asset.Hash != store.ContentHash(data) {
			t.Fatal("completed step reported wrong content")
		}
	}
}

func TestRescrapeRejectsConflictingFileAssociations(t *testing.T) {
	ctx, f := t.Context(), newRescrapeFixture(t)
	l := f.links["a"]
	l.RemoteID, l.Episode = "duplicate", 2
	if err := f.s.Store.PutLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.PreviewRescrape(ctx, RescrapeRequest{RemoteIDs: []string{"a"}}); err == nil {
		t.Fatal("accepted duplicate STRM association from records")
	}
	if _, err := f.s.PreviewRescrape(ctx, RescrapeRequest{RemoteIDs: []string{"movie"}}); err != nil {
		t.Fatalf("unrelated association blocked: %v", err)
	}
	nfo := sidecarStem(f.links["movie"].OutputPath) + ".nfo"
	if err := os.WriteFile(nfo, []byte(`<movie><tmdbid>123</tmdbid></movie>`), 0640); err != nil {
		t.Fatal(err)
	}
	req := RescrapeRequest{RemoteIDs: []string{"movie"}, Mode: "refresh"}
	p, err := f.s.PreviewRescrape(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Digest = p.Digest
	raw, _ := json.Marshal(req)
	if err := f.s.runRescrape(ctx, raw, &ScrapeProgress{}); err == nil || !strings.Contains(err.Error(), "TMDB ID") {
		t.Fatalf("wrong movie NFO was ignored: %v", err)
	}
	if assets, err := f.s.Store.Assets(ctx); err != nil || len(assets) != 0 {
		t.Fatalf("unexpected assets: %d %v", len(assets), err)
	}
}

func TestRescrapeRetainsEditsDuringDownload(t *testing.T) {
	for _, mode := range []string{"missing_images", "refresh"} {
		t.Run(mode, func(t *testing.T) {
			f := newRescrapeFixture(t)
			path := sidecarStem(f.links["a"].OutputPath) + "-thumb.jpg"
			if mode == "refresh" {
				if err := f.s.writeAsset(t.Context(), f.s.Defaults.STRMPath, path, []byte("old"), []string{"a"}); err != nil {
					t.Fatal(err)
				}
			}
			tr := f.s.TMDB.HTTP.Transport
			f.s.TMDB.ImageHTTP = &http.Client{Transport: imageTransport(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Cache-Control") != "no-cache" {
					t.Error("manual image request did not request revalidation")
				}
				if err := os.WriteFile(path, []byte("my artwork"), 0640); err != nil {
					t.Fatal(err)
				}
				return tr.RoundTrip(r)
			})}
			result := f.run(t, RescrapeRequest{RemoteIDs: []string{"a"}, Mode: mode})
			if b, err := os.ReadFile(path); err != nil || string(b) != "my artwork" || result.Protected != 1 || result.Images != 0 {
				t.Fatalf("edited image was not protected or counted correctly: %+v %v", result, err)
			}
		})
	}
}
