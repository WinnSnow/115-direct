package tmdb

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
)

func TestMetadataRefreshIsScopedAndBypassesBothCaches(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	v, err := secure.LoadOrCreate(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "db"), v)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cache-Control") != "no-cache" || r.URL.Query().Get("language") != "zh-CN" {
			t.Errorf("not an explicit refresh: %s", r.URL)
		}
		calls.Add(1)
		switch r.URL.Path + "?" + r.URL.Query().Get("append_to_response") {
		case "/tv/77?":
			fmt.Fprint(w, `{"id":77,"name":"最新作品","seasons":[{"id":42,"season_number":1}]}`)
		case "/tv/77?credits,external_ids,content_ratings":
			fmt.Fprint(w, `{"id":77,"credits":{"cast":[{"name":"新演员"}]}}`)
		case "/tv/77/season/1?images":
			fmt.Fprint(w, `{"id":42,"season_number":1,"name":"第一季","episodes":[{"episode_number":1,"id":101,"name":"新集名","still_path":"/new.jpg"}],"images":{"posters":[{"file_path":"/p.jpg"}]}}`)
		default:
			t.Errorf("unexpected lookup %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := New(func(context.Context) (string, error) { return "fixture", nil })
	c.BaseURL, c.Cache = server.URL, st
	plain := url.Values{"language": {"zh-CN"}}
	credits := url.Values{"language": {"zh-CN"}, "append_to_response": {"credits,external_ids,content_ratings"}}
	const old = `{"id":42,"season_number":1,"episodes":[{"episode_number":1,"id":101,"name":"旧集名"}]}`
	otherKey := c.cacheKey("/tv/77/season/2", plain)
	for key, data := range map[string]string{
		c.cacheKey("/tv/77", plain):                          `{"id":77,"name":"旧作品"}`,
		c.cacheKey("/tv/77", credits):                        `{"id":77,"credits":{"cast":[{"name":"旧演员"}]}}`,
		c.cacheKey("/tv/77/season/1", plain):                 old,
		c.cacheKey("/tv/77/season/1", seasonArtworkParams()): old,
		otherKey: `{"id":43,"season_number":2}`,
	} {
		if err := st.PutCached(ctx, key, "details", "fixture", []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	before, at, _ := st.PeekCached(ctx, otherKey)
	for i := 1; i <= 2; i++ {
		r := c.NewMetadataRefresh()
		d, err := r.Details(ctx, "tv", 77, true)
		if err != nil || d.Title != "最新作品" || len(d.Actors) != 1 || d.Actors[0].Name != "新演员" {
			t.Fatalf("details: %+v %v", d, err)
		}
		season, err := r.Season(ctx, d, 1)
		if err != nil || season.PosterPath != "/p.jpg" || season.Episodes[0].Title != "新集名" {
			t.Fatalf("season: %+v %v", season, err)
		}
		if i == 1 {
			previous, err := c.Season(ctx, 77, 1)
			if err != nil || previous.Episodes[0].Title != "旧集名" {
				t.Fatal("unconfirmed data reached other clients")
			}
		}
		r.Commit(ctx)
		d, err = c.Details(ctx, "tv", 77)
		if err != nil || d.Title != "最新作品" || c.EnrichMetadata(ctx, d) != nil || len(d.Actors) != 1 || d.Actors[0].Name != "新演员" {
			t.Fatalf("details cache not refreshed: %+v, %v", d, err)
		}
		season, err = c.Season(ctx, 77, 1)
		if err != nil || season.Episodes[0].Title != "新集名" {
			t.Fatalf("normal season still stale %+v %v", season, err)
		}
		season.Episodes[0].StillPath = ""
		if err := c.FillSeasonArtwork(ctx, 77, season); err != nil || season.Episodes[0].StillPath != "/new.jpg" {
			t.Fatal("expanded cache not refreshed")
		}
		if calls.Load() != int32(3*i) {
			t.Fatalf("%d calls", calls.Load())
		}
	}
	after, now, _ := st.PeekCached(ctx, otherKey)
	if string(before) != string(after) || !at.Equal(now) {
		t.Fatal("unrelated season cache changed")
	}
}

func TestMetadataRefreshRejectsWrongSeasonAndFallsBackWhenOffline(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		fallback   bool
	}{
		{"wrong ID", `{"id":999,"season_number":1,"episodes":[{"id":1,"episode_number":1}]}`, false},
		{"wrong season", `{"id":42,"season_number":2,"episodes":[{"id":1,"episode_number":1}]}`, false},
		{"wrong show on episode", `{"id":42,"season_number":1,"episodes":[{"id":1,"episode_number":1,"show_id":78}]}`, false},
		{"wrong season on episode", `{"id":42,"season_number":1,"episodes":[{"id":1,"episode_number":1,"season_number":0}]}`, false},
		{"duplicate episode ID", `{"id":42,"season_number":1,"episodes":[{"id":1,"episode_number":1},{"id":1,"episode_number":2}]}`, false},
		{"empty season", `{"id":42,"season_number":1,"episodes":[]}`, false},
		{"duplicate number", `{"id":42,"season_number":1,"episodes":[{"id":1,"episode_number":1},{"id":2,"episode_number":1}]}`, false},
		{"expanded endpoint unavailable", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("append_to_response") == "images" {
					if tc.fallback {
						http.Error(w, "offline", 503)
						return
					}
					fmt.Fprint(w, tc.body)
					return
				}
				if !tc.fallback {
					t.Error("unexpected fallback after an identity mismatch")
				}
				fmt.Fprint(w, `{"id":42,"season_number":1,"episodes":[{"id":101,"episode_number":1}]}`)
			}))
			defer server.Close()
			c := New(func(context.Context) (string, error) { return "fixture", nil })
			c.BaseURL = server.URL
			r := c.NewMetadataRefresh()
			s, err := r.Season(t.Context(), &Details{Kind: "tv", ID: 77, Seasons: []SeasonSummary{{ID: 42, Number: 1}}}, 1)
			if tc.fallback && (err != nil || s.ID != 42 || len(r.writes) != 1) {
				t.Fatalf("bad fallback: %+v %v", s, err)
			}
			if !tc.fallback && (err == nil || len(r.writes) != 0) {
				t.Fatal("mismatched response staged")
			}
		})
	}
}
