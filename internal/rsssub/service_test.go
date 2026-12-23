package rsssub

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func TestSearchResolvesIMDbBeforeFirstFeed(t *testing.T) {
	st := newTestStore(t)
	var stage atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3/search/multi":
			if !stage.CompareAndSwap(0, 1) || r.URL.Query().Get("query") != "怒火救援" {
				t.Error("expected a single search with the base title first")
			}
			_, _ = io.WriteString(w, `{"results":[
				{"id":204,"media_type":"movie","title":"怒火救援","release_date":"2004-04-23"},
				{"id":226,"media_type":"movie","title":"怒火救援","release_date":"2026-05-01"}
			]}`)
		case "/3/movie/226":
			if !stage.CompareAndSwap(1, 2) {
				t.Error("expected details lookup after title search")
			}
			_, _ = io.WriteString(w, `{"id":226,"title":"怒火救援","original_title":"Man on Fire","release_date":"2026-05-01","imdb_id":"tt1234567"}`)
		case "/feed":
			if !stage.CompareAndSwap(2, 3) || r.URL.Query().Get("imdbid") != "tt1234567" || r.URL.Query().Get("q") != "Man on Fire" {
				t.Error("first feed request was not enriched with the correct IMDb ID and original title")
			}
			_, _ = io.WriteString(w, `<rss xmlns:torznab="urn:torznab"><channel><item>
				<title>Man.on.Fire.2026.2160p</title>
				<link>https://feed.invalid/film.torrent?passkey=fixture</link>
				<torznab:attr name="size" value="15032385536"/>
			</item></channel></rss>`)
		default:
			t.Error("unexpected upstream request")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := tmdb.New(func(context.Context) (string, error) { return "test", nil })
	client.HTTP, client.BaseURL = server.Client(), server.URL+"/3"
	svc := NewService(st, nil, nil, server.Client())
	svc.TMDB = client
	if err := st.PutSetting(t.Context(), "rss_external_sources", ExternalSourcesConfig{
		CustomFeeds: []CustomRSSFeed{{ID: "pt", URL: server.URL + "/feed?imdbid={imdbid}&q={query}", Enabled: true}},
	}); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Search(t.Context(), SearchRequest{Query: "怒火救援 (2026)", AutoMatchTMDB: true, Sources: []string{"rss:pt"}})
	if err != nil {
		t.Fatal(err)
	}
	if stage.Load() != 3 || res.MatchedTMDB == nil || res.MatchedTMDB.ID != 226 || len(res.TMDBCandidates) != 0 || len(res.Items) != 1 {
		t.Fatalf("stage=%d matched=%+v alternatives=%d items=%d", stage.Load(), res.MatchedTMDB, len(res.TMDBCandidates), len(res.Items))
	}
	it := res.Items[0]
	if !it.IsPrivateTorrent || !it.DeferredTorrent || it.SizeBytes != 15032385536 || it.YearMismatch || it.Parsed.DetectedYear != 2026 {
		t.Fatal("incorrect private torrent, size or year metadata")
	}
	body, err := json.Marshal(res)
	if err != nil || strings.Contains(string(body), "fixture") || !strings.Contains(string(body), `"is_private_torrent":true`) {
		t.Fatal("search response exposed private download data or omitted private flag")
	}
	// After on-demand resolution, the synthetic hash disappears but the PT
	// marker must remain available to the frontend.
	hash := strings.Repeat("4", 40)
	svc.saveResolvedTorrentHash(t.Context(), it.InfoHash, hash)
	cached, err := svc.Search(t.Context(), SearchRequest{
		Query: "怒火救援", Sources: []string{"rss:pt"}, TMDBID: 226, TMDBKind: "movie",
		ExpectedYear: 2026, IMDbID: "tt1234567", OriginalTitle: "Man on Fire",
	})
	if err != nil || len(cached.Items) != 1 || cached.Items[0].InfoHash != hash ||
		!cached.Items[0].IsPrivateTorrent || cached.Items[0].DeferredTorrent || stage.Load() != 3 {
		t.Fatalf("cached private torrent not preserved: %v", err)
	}
}

const remakeFeed = `<rss><channel>
	<item><title>Man.on.Fire.2004.2160p</title><guid>1111111111111111111111111111111111111111</guid><pubDate>2026-06-01T00:00:00Z</pubDate></item>
	<item><title>怒火救援 (1987) 1080p</title><guid>2222222222222222222222222222222222222222</guid></item>
	<item><title>Man.on.Fire.2026.1080p</title><guid>3333333333333333333333333333333333333333</guid><pubDate>2026-05-01T00:00:00Z</pubDate></item>
</channel></rss>`

func newRemakeService(t *testing.T, pan *fakeRSSPan) (*Service, string) {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, remakeFeed)
	}))
	t.Cleanup(upstream.Close)
	svc := NewService(newTestStore(t), pan, nil, upstream.Client())
	svc.TMDB = &fakeTMDBClient{
		search: map[string][]tmdb.Candidate{"怒火救援": remakeCandidates()},
		details: map[int64]*tmdb.Details{
			226: {Kind: "movie", ID: 226, Year: 2026, Title: "怒火救援", OriginalTitle: "Man on Fire"},
			204: {Kind: "movie", ID: 204, Year: 2004, Title: "怒火救援", OriginalTitle: "Man on Fire"},
		},
	}
	return svc, upstream.URL
}

func TestSearchRemakeYearPriorityAndOrdering(t *testing.T) {
	svc, feedURL := newRemakeService(t, &fakeRSSPan{})
	for _, tc := range []struct {
		name      string
		req       SearchRequest
		wantFirst int
		wantAlts  int
	}{
		{"bound details without persistent source", SearchRequest{TMDBID: 226}, 2026, 0},
		{"request year overrides details", SearchRequest{TMDBID: 204, ExpectedYear: 2026}, 2026, 0},
		{"auto-match with explicit year", SearchRequest{AutoMatchTMDB: true, ExpectedYear: 2026}, 2026, 0},
		{"interactive ambiguity", SearchRequest{AutoMatchTMDB: true}, 2004, 3},
		{"strict", SearchRequest{TMDBID: 226, StrictYear: true}, 2026, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.req
			req.CustomURL, req.Query, req.TMDBKind = feedURL, "怒火救援", "movie"
			res, err := svc.Search(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Items) != 3 || res.Items[0].Parsed.DetectedYear != tc.wantFirst || len(res.TMDBCandidates) != tc.wantAlts {
				t.Fatalf("wrong first item / candidates: %+v / %+v", res.Items, res.TMDBCandidates)
			}
			if req.AutoMatchTMDB && (res.MatchedTMDB == nil || res.MatchedTMDB.Year != tc.wantFirst) {
				t.Fatalf("unexpected matched_tmdb: %+v", res.MatchedTMDB)
			}
			for i, it := range res.Items {
				wantMatch := !req.StrictYear || i == 0
				if it.YearMismatch != (i != 0) || it.Matched != wantMatch || it.Actionable != wantMatch {
					t.Errorf("items[%d]: %+v", i, it)
				}
			}
			matched := 3
			if req.StrictYear {
				matched = 1
			}
			if res.Stats.Matched != matched || res.Stats.Actionable != matched || res.Stats.Filtered != 3-matched {
				t.Errorf("incorrect stats: %+v", res.Stats)
			}
		})
	}
}

func TestSearchKeepsMetadataWhenTMDBIsUnavailable(t *testing.T) {
	var searches, details atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3/search/multi":
			searches.Add(1)
			if r.URL.Query().Get("query") == "怒火救援" {
				_, _ = io.WriteString(w, `{"results":[{"id":226,"media_type":"movie","title":"怒火救援","original_title":"Man on Fire","release_date":"2026-05-01"}]}`)
				return
			}
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/3/movie/226":
			details.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/feed":
			_, _ = io.WriteString(w, remakeFeed)
		case "/imdb":
			if r.URL.Query().Get("id") != "tt1234567" {
				t.Error("request IMDb ID was lost on TMDB failure")
			}
			_, _ = io.WriteString(w, `<rss><channel></channel></rss>`)
		default:
			t.Error("unexpected upstream request")
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	client := tmdb.New(func(context.Context) (string, error) { return "test", nil })
	client.HTTP, client.BaseURL = upstream.Client(), upstream.URL+"/3"
	svc := NewService(newTestStore(t), nil, nil, upstream.Client())
	svc.TMDB = client
	if err := svc.Store.PutSetting(t.Context(), "rss_external_sources", ExternalSourcesConfig{CustomFeeds: []CustomRSSFeed{
		{ID: "pt", URL: upstream.URL + "/imdb?id={imdbid}", Enabled: true},
	}}); err != nil {
		t.Fatal(err)
	}
	// On search failure the supplied IMDb ID and original title still work,
	// and the query year still protects strict requests.
	res, err := svc.Search(t.Context(), SearchRequest{
		Query: "别名 2026", AutoMatchTMDB: true, TMDBKind: "movie", StrictYear: true,
		IMDbID: "tt1234567", OriginalTitle: "Man on Fire", Sources: []string{"rss:pt"}, CustomURL: upstream.URL + "/feed",
	})
	if err != nil || res.MatchedTMDB != nil || len(res.SourceResults) != 2 || !res.SourceResults[0].OK ||
		len(res.Items) != 2 || res.Stats.Matched != 1 || !res.Items[1].YearMismatch || res.Items[1].Actionable {
		t.Fatalf("search failure broke supplied metadata: %+v, err=%v", res, err)
	}
	// If only Details is down, the chosen candidate still provides an English
	// title and year for non-IMDb feeds.
	res, err = svc.Search(t.Context(), SearchRequest{
		Query: "怒火救援", AutoMatchTMDB: true, CustomURL: upstream.URL + "/feed",
	})
	if err != nil || searches.Load() != 2 || details.Load() != 1 || res.MatchedTMDB == nil ||
		len(res.Items) != 3 || res.Items[0].Parsed.DetectedYear != 2026 || !res.Items[1].YearMismatch || !res.Items[2].YearMismatch {
		t.Fatalf("detail failure lost candidate metadata: %+v, err=%v", res, err)
	}
}

func TestMovieSubscriptionRejectsWrongYears(t *testing.T) {
	for _, mode := range []string{"seed", "check", "backfill"} {
		t.Run(mode, func(t *testing.T) {
			pan := &fakeRSSPan{}
			svc, feedURL := newRemakeService(t, pan)
			ctx := t.Context()
			sub := &store.RSSSubscription{
				ID: "movie", Query: "怒火救援", TMDBKind: "movie", TMDBID: 226,
				CustomURL: feedURL, TargetCID: "inbox", Enabled: true,
			}
			if err := svc.Store.PutRSSSubscription(ctx, sub); err != nil {
				t.Fatal(err)
			}
			var sum *CheckSummary
			var err error
			switch mode {
			case "seed":
				sum, err = svc.seedInitialSubscription(ctx, sub, "download_all", 0, nil)
			case "check":
				sum, err = svc.CheckSubscription(ctx, sub.ID)
			case "backfill":
				sum, err = svc.BackfillMissingEpisodes(ctx, sub.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if sum.Fetched != 3 || sum.Matched != 1 || sum.Submitted != 1 || sum.Failed != 0 || len(pan.addedMagnets) != 1 || !strings.Contains(pan.addedMagnets[0], strings.Repeat("3", 40)) {
				t.Fatalf("wrong film submitted: fetched=%d matched=%d submitted=%d failed=%d", sum.Fetched, sum.Matched, sum.Submitted, sum.Failed)
			}
		})
	}
}

func TestConcurrentRemakeSearchKeepsYearsIsolated(t *testing.T) {
	svc, feedURL := newRemakeService(t, &fakeRSSPan{})
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			year := []int{2004, 2026}[i%2]
			res, err := svc.Search(t.Context(), SearchRequest{
				Query: "怒火救援", AutoMatchTMDB: true, ExpectedYear: year,
				StrictYear: true, CustomURL: feedURL,
			})
			if err != nil || len(res.Items) != 3 || res.Stats.Matched != 1 || res.Items[0].Parsed.DetectedYear != year ||
				res.MatchedTMDB == nil || res.MatchedTMDB.Year != year {
				t.Errorf("concurrent search for %d lost version isolation (err=%v)", year, err)
			}
		}()
	}
	wg.Wait()
}

func TestSearchDedupCannotHideWrongMovieYear(t *testing.T) {
	st := newTestStore(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var title, metadata string
		switch r.URL.Path {
		case "/alias":
			title = "怒火救援"
		case "/old":
			title = "怒火救援.2004.2160p"
			metadata = `<size>14 GiB</size><torznab:attr name="type" value="private"/>`
		case "/new":
			title = "怒火救援.2026.1080p"
		default:
			t.Error("unexpected feed request")
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `<rss xmlns:torznab="urn:torznab"><channel><item><title>`+title+
			`</title><guid>1111111111111111111111111111111111111111</guid>`+metadata+`</item></channel></rss>`)
	}))
	defer server.Close()
	svc := NewService(st, nil, nil, server.Client())
	if err := st.PutSetting(t.Context(), "rss_external_sources", ExternalSourcesConfig{CustomFeeds: []CustomRSSFeed{
		{ID: "alias", URL: server.URL + "/alias", Enabled: true},
		{ID: "old", URL: server.URL + "/old", Enabled: true},
		{ID: "new", URL: server.URL + "/new", Enabled: true},
		{ID: "imdb", URL: server.URL + "/imdb?id={imdbid}", Enabled: true},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, first := range []string{"rss:alias", "rss:new", "rss:old"} {
		res, err := svc.Search(t.Context(), SearchRequest{
			Query: "怒火救援", Sources: []string{first, "rss:alias", "rss:old", "rss:new", "rss:imdb"},
			TMDBKind: "movie", ExpectedYear: 2026, StrictYear: true,
		})
		if err != nil || len(res.Items) != 1 || len(res.SourceResults) != 4 || res.SourceResults[3].OK {
			t.Fatalf("unexpected merged feed result: %+v, err=%v", res, err)
		}
		it := res.Items[0]
		if !it.YearMismatch || it.Parsed.DetectedYear != 2004 || it.Matched || it.Actionable ||
			!it.IsPrivateTorrent || it.SizeBytes != 14<<30 || len(it.Sources) != 3 {
			t.Errorf("dedup lost metadata for first=%s: %+v", first, it)
		}
	}
}

func TestSearchMergesJackettMetadataBeforeFiltering(t *testing.T) {
	const hash = "6666666666666666666666666666666666666666"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var fields string
		switch r.URL.Path {
		case "/plain":
			fields = `<torznab:attr name="seeders" value="32"/>`
		case "/half":
			fields = `<jackettindexer id="half">Half</jackettindexer>
				<comments>https://site.invalid/post/half</comments>
				<torznab:attr name="peers" value="36"/>
				<torznab:attr name="seeders" value="22"/>
				<torznab:attr name="grabs" value="189"/>
				<torznab:attr name="downloadvolumefactor" value="0.5"/>
				<link>https://proxy.invalid/dl/half/?path=opaque-fixture</link>`
		case "/free":
			fields = `<prowlarrindexer id="free">Free</prowlarrindexer>
				<comments>https://site.invalid/post/free</comments>
				<description>小城良方 第一季 第1-7集</description>
				<torznab:attr name="peers" value="20"/>
				<torznab:attr name="seeders" value="0"/>
				<torznab:attr name="grabs" value="80"/>
				<torznab:attr name="downloadvolumefactor" value="0"/>
				<torznab:attr name="uploadvolumefactor" value="2"/>
				<link>https://proxy.invalid/dl/free/?path=opaque-fixture</link>`
		default:
			t.Error("unexpected request during search")
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `<rss xmlns:torznab="urn:torznab"><channel><item>
		<title>Small Town Remedy S01 2026 2160p</title><guid>`+hash+`</guid>`+fields+`</item></channel></rss>`)
	}))
	defer srv.Close()
	svc := NewService(newTestStore(t), nil, nil, srv.Client())
	cfg := ExternalSourcesConfig{}
	for _, id := range []string{"plain", "half", "free"} {
		cfg.CustomFeeds = append(cfg.CustomFeeds, CustomRSSFeed{ID: id, URL: srv.URL + "/" + id, Enabled: true})
	}
	if err := svc.Store.PutSetting(t.Context(), "rss_external_sources", cfg); err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][]string{{"rss:plain", "rss:half", "rss:free"}, {"rss:free", "rss:plain", "rss:half"}} {
		res, err := svc.Search(t.Context(), SearchRequest{Query: "Small Town Remedy", Sources: ids, ExcludeBatch: true, Season: 2, EpisodeOffset: 10})
		if err != nil || len(res.Items) != 1 {
			t.Fatalf("dedup failed: %v", err)
		}
		it := res.Items[0]
		if len(it.Sources) != 3 || it.Seeders == nil || *it.Seeders != 32 || it.Peers == nil || *it.Peers != 36 ||
			it.Leechers == nil || *it.Leechers != 4 ||
			it.Grabs == nil || *it.Grabs != 189 || it.DownloadVolumeFactor == nil || *it.DownloadVolumeFactor != 0 ||
			it.UploadVolumeFactor == nil || *it.UploadVolumeFactor != 2 || it.Indexer != "Free" ||
			it.DetailURL != "https://site.invalid/post/free" || !it.IsPrivateTorrent || !it.CanInspectFiles || it.DeferredTorrent ||
			it.Subtitle != "小城良方 第一季 第1-7集" || it.Parsed.RawEpisodeLabel != "S01E01-E07" ||
			it.Parsed.EpisodeLabel != "S02E11-E17" || it.Parsed.IsSeasonPack || it.Matched || it.Actionable {
			t.Error("lost metadata, filtered using wrong episode range or chose the wrong promotion")
		}
		if u := svc.lookupResolvedTorrentURL(t.Context(), hash); !strings.Contains(u, "/dl/free/") {
			t.Fatal("download does not match the advertised promotion")
		}
	}
	// Even if the new feed contains just a public hash, preview remains possible
	// when the original .torrent URL is cached for this service.
	res, err := svc.Search(t.Context(), SearchRequest{Sources: []string{"rss:plain"}})
	if err != nil || len(res.Items) != 1 || !res.Items[0].CanInspectFiles {
		t.Error("lost cached preview for bare hash")
	}
}

func TestShareAndBareMagnetInspectability(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"merged_by_type":{
			"115":[{"url":"https://115cdn.com/s/example","note":"Test 2026"}],
			"magnet":[{"url":"magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","note":"Test 2026"}]
		}}}`)
	}))
	defer srv.Close()
	svc := NewService(newTestStore(t), nil, nil, srv.Client())
	if err := svc.Store.PutSetting(t.Context(), "rss_external_sources", ExternalSourcesConfig{PanSouEnabled: true, PanSouURL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Search(t.Context(), SearchRequest{Query: "Test", Sources: []string{"pansou"}})
	if err != nil || len(res.Items) != 2 {
		t.Fatalf("unexpected mock PanSou search: %v", err)
	}
	for _, item := range res.Items {
		if item.CanInspectFiles != (item.Kind == "share115") || item.Seeders != nil || item.DownloadVolumeFactor != nil {
			t.Error("unreported swarm data or incorrect inspectability for " + item.Kind)
		}
	}
}
