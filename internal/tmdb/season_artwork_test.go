package tmdb

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
)

func TestSeasonArtworkIdentityAndCache(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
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
		q := r.URL.Query()
		if r.URL.Path != "/tv/77/season/1" || q.Get("language") != "zh-CN" ||
			q.Get("append_to_response") != "images" || q.Get("include_image_language") != "zh,en,null" {
			t.Errorf("unexpected artwork request: %s", r.URL)
		}
		switch calls.Add(1) {
		case 1:
			fmt.Fprint(w, `{"id":99,"season_number":1,"poster_path":"/other.jpg"}`)
		case 2:
			fmt.Fprint(w, `{"id":42,"season_number":2,"poster_path":"/other.jpg"}`)
		case 4:
			fmt.Fprint(w, `{"id":42,"season_number":1,"episodes":[{"id":101,"episode_number":1,"still_path":"/new.jpg"}]}`)
		default:
			fmt.Fprint(w, `{"id":42,"season_number":1,"poster_path":null,
				"images":{"posters":[{"file_path":"//other.host/image.jpg"},{"file_path":"/poster.jpg"}]},
				"episodes":[
					{"id":103,"episode_number":3,"still_path":"/three.jpg","name":"Changed"},
					{"id":999,"episode_number":1,"still_path":"/wrong-id.jpg"},
					{"id":102,"episode_number":4,"still_path":"/renumbered.jpg"},
					{"id":104,"episode_number":4,"still_path":"https://other.host/unsafe.jpg"},
					{"id":105,"episode_number":5,"still_path":"/../../unsafe.jpg"},
					{"id":106,"episode_number":6,"still_path":"/replaced.jpg"},
					{"episode_number":7,"still_path":"/no-id.jpg"}
				]}`)
		}
	}))
	defer server.Close()
	c := New(func(context.Context) (string, error) { return "test", nil })
	c.BaseURL, c.Cache = server.URL, st
	season := SeasonDetails{ID: 42, Number: 1, Title: "第一季", Episodes: []EpisodeDetails{
		{ID: 101, Number: 1}, {ID: 102, Number: 2}, {ID: 103, Number: 3, Title: "第三集"},
		{ID: 104, Number: 4}, {ID: 105, Number: 5}, {ID: 106, Number: 6, StillPath: "/original.jpg"}, {Number: 7},
	}}
	for i := 0; i < 2; i++ {
		if err := c.FillSeasonArtwork(ctx, 77, &season); err == nil || season.PosterPath != "" {
			t.Fatal("unrelated season accepted")
		}
	}
	if err := c.FillSeasonArtwork(ctx, 77, &season); err != nil {
		t.Fatal(err)
	}
	if season.Title != "第一季" || season.PosterPath != "/poster.jpg" || season.Episodes[2].Title != "第三集" {
		t.Fatalf("bad season metadata: %+v", season)
	}
	for i, want := range []string{"", "", "/three.jpg", "", "", "/original.jpg", ""} {
		if got := season.Episodes[i].StillPath; got != want {
			t.Errorf("episode %d: %q, want %q", i+1, got, want)
		}
	}
	season.PosterPath = "/existing.jpg"
	season.Episodes[2].StillPath = ""
	if err := c.FillSeasonArtwork(ctx, 77, &season); err != nil || season.PosterPath != "/existing.jpg" || season.Episodes[2].StillPath != "/three.jpg" || calls.Load() != 3 {
		t.Fatalf("expected valid cache reuse without replacing the poster: %v, %d calls", err, calls.Load())
	}
	if got, _ := c.CachedScheduleSeason(ctx, 77, 1, 0); got != nil {
		t.Fatal("artwork polluted schedule cache")
	}
	// Simulate a later scrape with a missing still. Leave the store's
	// ordinary expiration untouched: only the artwork age limit should apply.
	db, err := sql.Open("sqlite", filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, age := range []time.Duration{55 * time.Minute, 65 * time.Minute} {
		if _, err := db.ExecContext(ctx, "UPDATE recognition_cache SET created_at=?", time.Now().UTC().Add(-age)); err != nil {
			t.Fatal(err)
		}
		if err := c.FillSeasonArtwork(ctx, 77, &season); err != nil {
			t.Fatal(err)
		}
		if age < time.Hour && (calls.Load() != 3 || season.Episodes[0].StillPath != "") {
			t.Fatal("refetched artwork too soon")
		}
	}
	if calls.Load() != 4 || season.Episodes[0].StillPath != "/new.jpg" || season.Episodes[2].StillPath != "/three.jpg" {
		t.Fatal("did not refresh the missing still independently of the long-lived season cache")
	}
}
