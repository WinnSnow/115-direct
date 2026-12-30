package tmdb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestExplicitTVSeasonHints(t *testing.T) {
	for _, tt := range []struct {
		name   string
		season int
	}{
		{"人生一串.The.Story.Of.Chuaner.S04E08.2026.2160p.Bilibili.WEB-DL.HDR.H265.AAC-ADWeb.mkv", 4},
		{"人生一串S04E01.strm", 4}, {"人生一串S04", 4}, {"人生一串.S04.2026", 4},
		{"人生一串 Season 04", 4}, {"人生一串.第 4 季", 4}, {"人生一串第四季", 4},
		{"人生一串 第四季 第08集", 4}, {"人生一串第十四季", 14}, {"人生一串 第  二十三 季", 23},
		{"人生一串.S00E02.mkv", 0},
	} {
		h := ExtractHint(tt.name)
		if h.Title != "人生一串" || h.Kind != "tv" || h.Season != tt.season {
			t.Errorf("hint for %q: %+v", tt.name, h)
		}
		if n, ok := SeasonNumber(tt.name); !ok || n != tt.season {
			t.Errorf("season for %q: %d, %v", tt.name, n, ok)
		}
	}
	for _, name := range []string{"流浪地球2", "人生一串 第4集", "The.Last.Of.Us.2023", "FAST.S040", "Cars04"} {
		if _, ok := SeasonNumber(name); ok {
			t.Errorf("misread season in %q", name)
		}
	}
}

func TestRankSearchVerifiesLaterSeasonWithoutChangingPremiere(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/tv/81139":
			_, _ = w.Write([]byte(`{"id":81139,"name":"人生一串","first_air_date":"2018-06-20","seasons":[{"season_number":3,"air_date":"2021-11-17"},{"season_number":4,"air_date":"2026-11-05","episode_count":8}]}`))
		case "/tv/999":
			http.Error(w, "unavailable", 502)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	client := New(func(context.Context) (string, error) { return "test", nil })
	client.BaseURL = upstream.URL
	h := ExtractHint("人生一串.S04E03.2026.2160p.mkv")
	show := Candidate{Kind: "tv", ID: 81139, Title: "人生一串", Year: 2018}
	if got := Rank(h, []Candidate{show})[0].Score; got != 75 {
		t.Fatalf("year changed without season evidence: %v", got)
	}
	got, detail := client.RankSearch(t.Context(), h, []Candidate{{Kind: "movie", ID: 81139, Title: "人生一串", Year: 2026}, show})
	m, ok := AutoMatch(got)
	if !ok || detail == nil || detail.Year != 2018 || m.Kind != "tv" || m.Year != 2018 || m.Score != 100 || !strings.Contains(strings.Join(m.Reasons, " "), "第 4 季首播 2026-11-05") || got[1].Score != 0 {
		t.Fatalf("unexpected season-aware match: %+v %+v", got, detail)
	}
	for _, name := range []string{"人生一串.S03E01.2026.mkv", "人生一串.S04E01.2022.mkv", "人生一串.S05.2026"} {
		ranked, _ := client.RankSearch(t.Context(), ExtractHint(name), []Candidate{show})
		if _, ok := AutoMatch(ranked); ok {
			t.Errorf("wrong/missing season accepted: %s: %+v", name, ranked)
		}
	}
	unavailable := show
	unavailable.ID = 999
	if got, d := client.RankSearch(t.Context(), h, []Candidate{unavailable}); d != nil || len(got) != 1 || got[0].Score != 75 {
		t.Errorf("lost unverified candidate: %+v %+v", got, d)
	}
	before := requests.Load()
	for _, list := range [][]Candidate{{show, {Kind: "tv", ID: 999, Title: "人生一串", Year: 2019}}, {{Kind: "tv", ID: 999, Title: "人生一串外传", Year: 2018}}, {{Kind: "movie", ID: 81139, Title: "人生一串", Year: 2026}}} {
		if got, _ := client.RankSearch(t.Context(), h, list); len(got) == 0 || got[0].Score >= 85 {
			t.Errorf("unsafe promotion: %+v", got)
		}
	}
	for _, name := range []string{"人生一串.S01E03.2026", "人生一串.S04E03.2018", "人生一串.S04E03", "人生一串.2026"} {
		client.RankSearch(t.Context(), ExtractHint(name), []Candidate{show})
	}
	if requests.Load() != before {
		t.Errorf("unnecessary details lookup: %d", requests.Load()-before)
	}
}

func TestInteractiveLookupUsesSeriesNotSeasonOrMovieSequel(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/multi" {
			t.Errorf("unexpected %s", r.URL.Path)
		}
		var results []map[string]any
		switch q := r.URL.Query().Get("query"); q {
		case "人生一串":
			results = []map[string]any{{"id": 81139, "media_type": "tv", "name": q}, {"id": 8, "media_type": "movie", "title": q}}
		case "人生一串4":
		case "流浪地球2":
			results = []map[string]any{{"id": 44, "media_type": "movie", "title": q}}
		default:
			t.Errorf("unexpected search %q", q)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	defer upstream.Close()
	client := New(func(context.Context) (string, error) { return "test", nil })
	client.BaseURL = upstream.URL
	for _, q := range []string{"人生一串第四季", "人生一串 第四季", "人生一串4", "人生一串.S04.2026", "人生一串.The.Story.Of.Chuaner.S04E06.2026.2160p.Bilibili.WEB-DL.HDR.H265.AAC-ADWeb.strm"} {
		if got, err := client.Lookup(t.Context(), q, ""); err != nil || got.Query != "人生一串" || got.Season != 4 || len(got.Items) != 1 || got.Items[0].ID != 81139 {
			t.Errorf("%s: %+v %v", q, got, err)
		}
	}
	if got, err := client.Lookup(t.Context(), "流浪地球2", "movie"); err != nil || got.Season != 0 || len(got.Items) != 1 || got.Items[0].ID != 44 {
		t.Errorf("sequel lost: %+v %v", got, err)
	}
	if got, err := client.Lookup(t.Context(), "人生一串4", "movie"); err != nil || len(got.Items) != 0 {
		t.Errorf("filter overridden: %+v %v", got, err)
	}
}
