package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/115-direct/internal/rsssub"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func TestSearchMediaAndResourceRoutes(t *testing.T) {
	var detailCalls, suggestCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3/search/multi":
			if r.URL.Query().Get("query") != "怒火救援" {
				t.Error("TMDB did not receive the clean title")
			}
			if r.URL.Query().Get("page") == "2" {
				_, _ = io.WriteString(w, `{"results":[{"media_type":"tv","id":9,"name":"怒火救援"}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"results":[
				{"media_type":"movie","id":204,"title":"怒火救援","original_title":"Man on Fire","release_date":"2004-04-23","vote_average":8,"poster_path":"/2004.jpg"},
				{"media_type":"movie","id":226,"title":"怒火救援","original_title":"Man on Fire","release_date":"2026-05-01"},
				{"media_type":"movie","id":187,"title":"怒火救援","original_title":"Man on Fire","release_date":"1987-09-04"}
			]}`)
		case "/j/subject_suggest":
			suggestCalls.Add(1)
			if r.URL.Query().Get("q") != "怒火救援" {
				t.Error("Douban did not receive the clean title")
			}
			_, _ = io.WriteString(w, `[
				{"id":"100226","title":"怒火救援","year":"2026","type":"movie","img":"https://img1.doubanio.com/2026.jpg"},
				{"id":"100204","title":"怒火救援","year":"2004","type":"movie"}
			]`)
		case "/rexxar/api/v2/movie/100226":
			_, _ = io.WriteString(w, `{"id":"100226","title":"怒火救援","original_title":"Man on Fire","year":"2026","type":"movie"}`)
		case "/3/find/tt0328107":
			if r.URL.Query().Get("external_source") != "imdb_id" {
				t.Error("missing external_source")
			}
			_, _ = io.WriteString(w, `{"movie_results":[{"id":204,"title":"怒火救援","release_date":"2004-04-23"}]}`)
		case "/3/movie/226":
			detailCalls.Add(1)
			_, _ = io.WriteString(w, `{"id":226,"title":"怒火救援","original_title":"Man on Fire","release_date":"2026-05-01","imdb_id":"tt1234567"}`)
		case "/3/movie/204":
			_, _ = io.WriteString(w, `{"id":204,"title":"怒火救援","original_title":"Man on Fire","release_date":"2004-04-23","imdb_id":"tt0328107"}`)
		case "/3/movie/9":
			http.NotFound(w, r)
		case "/3/tv/9":
			if r.URL.Query().Get("append_to_response") != "external_ids,translations" {
				t.Error("TV lookup omitted external IDs or localized names")
			}
			_, _ = io.WriteString(w, `{"id":9,"name":"怒火救援","first_air_date":"2023-07-01","external_ids":{"imdb_id":"tt1000009"},
				"translations":{"translations":[{"iso_639_1":"en","data":{"name":"Man on Fire"}},{"iso_639_1":"zh","data":{"name":"怒火救援"}}]}}`)
		case "/feed":
			id := r.URL.Query().Get("imdb")
			if (id != "tt1234567" && id != "tt0328107") || r.URL.Query().Get("q") != "Man on Fire" {
				t.Error("IMDb or original title from POST body was ignored")
			}
			_, _ = io.WriteString(w, `<rss><channel>
				<item><title>Man.on.Fire.2004.2160p</title><link>https://feed.invalid/test.torrent?passkey=fixture</link><description>[14.0 GB]</description></item>
				<item><title>Man.on.Fire.2026.1080p</title><guid>1111111111111111111111111111111111111111</guid></item>
			</channel></rss>`)
		default:
			t.Errorf("unexpected upstream path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	st := subTestStore(t)
	if err := st.PutRSSSubscription(t.Context(), &store.RSSSubscription{
		ID: "old", Name: "怒火救援", Query: "怒火救援", TMDBID: 204, TMDBKind: "movie", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutLink(t.Context(), store.MediaLink{RemoteID: "film", TMDBID: 204, Kind: "movie"}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSetting(t.Context(), "rss_external_sources", rsssub.ExternalSourcesConfig{
		CustomFeeds: []rsssub.CustomRSSFeed{{ID: "pt", URL: upstream.URL + "/feed?imdb={imdbid}&q={query}", Enabled: true}},
	}); err != nil {
		t.Fatal(err)
	}
	client := tmdb.New(func(context.Context) (string, error) { return "test", nil })
	client.BaseURL, client.HTTP = upstream.URL+"/3", upstream.Client()
	svc := rsssub.NewService(st, nil, nil, upstream.Client())
	svc.TMDB = client
	// Keep the real Douban request/decoder, routing only this service to our server.
	target := upstream.Listener.Addr().String()
	svc.DoubanHTTP = &http.Client{Transport: artworkTransport(func(r *http.Request) (*http.Response, error) {
		local := r.Clone(r.Context())
		local.URL.Scheme, local.URL.Host = "http", target
		return upstream.Client().Transport.RoundTrip(local)
	})}
	auth, err := NewAuth("admin", "test", []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	login := httptest.NewRecorder()
	csrf, err := auth.Login(login, "admin", "test")
	if err != nil {
		t.Fatal(err)
	}
	h := (&Server{Store: st, RSS: svc, TMDB: client, Auth: auth}).Handler()
	const endpoint = "/api/v1/search/media"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, endpoint, nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous search: %d", w.Code)
	}
	call := func(method, path, body string, dst any) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.AddCookie(login.Result().Cookies()[0])
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: HTTP %d", method, path, w.Code)
		}
		if strings.Contains(w.Body.String(), "fixture") {
			t.Fatal("private URL value leaked")
		}
		if err := json.NewDecoder(w.Body).Decode(dst); err != nil {
			t.Fatal(err)
		}
	}
	search := func(q, suffix string) rsssub.DiscoverResponse {
		t.Helper()
		var res rsssub.DiscoverResponse
		call(http.MethodGet, endpoint+"?q="+url.QueryEscape(q)+suffix, "", &res)
		if res.Items == nil || res.Query != strings.TrimSpace(q) {
			t.Fatalf("unexpected query/items: %+v", res)
		}
		return res
	}

	if res := search("   ", ""); len(res.Items) != 0 || res.Page != 1 || res.HasMore {
		t.Errorf("empty search: %+v", res)
	}
	res := search("怒火救援", "")
	if len(res.Items) != 3 || res.Page != 1 {
		t.Fatalf("expected three films: %+v", res)
	}
	wantIDs := map[int]int64{1987: 187, 2004: 204, 2026: 226}
	for _, it := range res.Items {
		if it.TMDBID != wantIDs[it.Year] || it.Kind != "movie" || it.DoubanID != (map[int]string{2026: "100226", 2004: "100204"})[it.Year] ||
			it.Subscribed != (it.Year == 2004) || it.LibraryInLib != (it.Year == 2004) {
			t.Errorf("cross-version association: %+v", it)
		}
		delete(wantIDs, it.Year)
	}
	if len(wantIDs) != 0 {
		t.Errorf("missing films: %v", wantIDs)
	}
	for q, year := range map[string]int{"怒火救援 2026": 2026, "怒火救援 (2004)": 2004, "怒火救援（1987）": 1987} {
		got := search(q, "&kind=movie")
		if len(got.Items) != 3 || got.Items[0].Year != year {
			t.Fatalf("%q: expected all versions with %d first: %+v", q, year, got.Items)
		}
	}
	page2 := search("怒火救援", "&kind=tv&page=2")
	if page2.Page != 2 || len(page2.Items) != 1 || page2.Items[0].Kind != "tv" || suggestCalls.Load() != 4 {
		t.Fatalf("unexpected page or Douban request count: %+v calls=%d", page2, suggestCalls.Load())
	}
	for _, q := range []string{"tt0328107", "https://www.imdb.com/title/TT0328107/?ref_=test"} {
		got := search(q, "")
		if len(got.Items) != 1 || got.Items[0].IMDbID != "tt0328107" || got.Items[0].TMDBID != 204 ||
			!got.Items[0].Subscribed || !got.Items[0].LibraryInLib {
			t.Fatalf("IMDb lookup: %+v", got)
		}
	}
	if got := search("tt0328107", "&kind=tv"); len(got.Items) != 0 {
		t.Fatalf("IMDb kind filter: %+v", got)
	}
	for _, q := range []string{"douban:100226", "https://movie.douban.com/subject/100226/"} {
		got := search(q, "&kind=movie")
		if len(got.Items) != 1 || got.Items[0].TMDBID != 226 || got.Items[0].DoubanID != "100226" {
			t.Fatalf("Douban resolution: %+v", got)
		}
	}
	for _, q := range []string{"tmdb:226", "tmdb:movie:226"} {
		got := search(q, "")
		if len(got.Items) != 1 || got.Items[0].IMDbID != "tt1234567" || got.Items[0].Year != 2026 {
			t.Fatalf("TMDB movie lookup: %+v", got)
		}
	}
	for _, q := range []string{"tmdb:tv:9", "tmdb:9"} {
		if got := search(q, ""); len(got.Items) != 1 || got.Items[0].Kind != "tv" || got.Items[0].Year != 2023 || got.Items[0].IMDbID != "tt1000009" {
			t.Fatalf("TMDB TV lookup: %+v", got)
		}
	}
	if got := search("tmdb:movie:226", "&kind=tv"); len(got.Items) != 0 {
		t.Errorf("conflicting kinds must not return a film: %+v", got.Items)
	}
	var tv rsssub.DiscoverDetailResponse
	call(http.MethodGet, "/api/v1/rss/discover/detail?kind=tv&id=9", "", &tv)
	if tv.IMDbID != "tt1000009" || len(tv.Aka) != 1 || tv.Aka[0] != "Man on Fire" {
		t.Errorf("series identity and release aliases lost: %v, %v", tv.IMDbID, tv.Aka)
	}
	var paired rsssub.DiscoverDetailResponse
	call(http.MethodGet, "/api/v1/rss/discover/detail?kind=movie&id=226&douban_id=100226&year=2026&title="+url.QueryEscape("怒火救援"), "", &paired)
	if paired.Year != 2026 || paired.DoubanID != "100226" || paired.TMDBID != 226 || paired.IMDbID != "tt1234567" ||
		paired.LibraryInLib || len(paired.ExistingSubscriptions) != 0 {
		t.Errorf("combined detail attached another version: %+v", paired)
	}
	before := detailCalls.Load()
	for range 2 {
		var detail struct {
			IMDbID string `json:"imdb_id"`
		}
		call(http.MethodGet, "/api/v1/rss/discover/detail?kind=movie&id=226", "", &detail)
		if detail.IMDbID != "tt1234567" {
			t.Fatalf("discover detail missing imdb_id: %+v", detail)
		}
	}
	var releases struct {
		Items []struct {
			Parsed struct {
				Year int `json:"detected_year"`
			} `json:"parsed"`
			Matched    bool  `json:"matched"`
			Actionable bool  `json:"actionable"`
			Mismatch   *bool `json:"year_mismatch"`
			Private    bool  `json:"is_private_torrent"`
			Deferred   bool  `json:"deferred_torrent"`
			Bytes      int64 `json:"size_bytes"`
		} `json:"items"`
	}
	call(http.MethodPost, "/api/v1/rss/search", `{
		"query":"怒火救援","sources":["rss:pt"],"tmdb_kind":"movie","tmdb_id":226,
		"expected_year":2026,"imdb_id":"tt1234567","media_title":"怒火救援","media_aliases":["Man on Fire"],"original_title":"Man on Fire","strict_year":true
	}`, &releases)
	if len(releases.Items) != 2 || releases.Items[0].Parsed.Year != 2026 || !releases.Items[0].Matched {
		t.Fatalf("unexpected resources: %+v", releases.Items)
	}
	if mismatch := releases.Items[0].Mismatch; mismatch == nil || *mismatch {
		t.Error("matched year must explicitly return year_mismatch: false")
	}
	old := releases.Items[1]
	if old.Mismatch == nil || !*old.Mismatch || !old.Private || !old.Deferred || old.Bytes != 15032385536 || old.Parsed.Year != 2004 || old.Matched || old.Actionable {
		t.Errorf("wrong metadata for old version: %+v", old)
	}
	if detailCalls.Load() != before+1 {
		t.Error("cached detail or complete search metadata caused a redundant TMDB request")
	}
	var ambiguous struct {
		Matched    tmdb.Candidate   `json:"matched_tmdb"`
		Candidates []tmdb.Candidate `json:"tmdb_candidates"`
	}
	call(http.MethodPost, "/api/v1/rss/search", `{"query":"怒火救援","sources":["rss:pt"],"auto_match_tmdb":true}`, &ambiguous)
	if ambiguous.Matched.ID != 204 || len(ambiguous.Candidates) != 3 {
		t.Fatalf("unexpected disambiguation payload: %+v", ambiguous)
	}
}
