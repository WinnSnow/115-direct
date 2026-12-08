package jellyfin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestWatchedByTMDBMovieAndTV(t *testing.T) {
	var reqCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		if r.Header.Get("X-Emby-Token") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/Users":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"Id": "u1"}})
		case "/Users/u1/Items":
			typ := r.URL.Query().Get("IncludeItemTypes")
			switch typ {
			case "Series":
				// Simulate Jellyfin returning multiple series; client MUST filter by ProviderIds["Tmdb"]!
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Items": []map[string]any{
						{"Id": "other-show", "Name": "Other", "ProviderIds": map[string]string{"Tmdb": "999999"}},
						{"Id": "tulsa-id", "Name": "塔尔萨之王", "ProviderIds": map[string]string{"Tmdb": "153312"}},
					},
				})
			case "Episode":
				if r.URL.Query().Get("ParentId") != "tulsa-id" {
					t.Errorf("expected ParentId=tulsa-id, got %q", r.URL.Query().Get("ParentId"))
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Items": []map[string]any{
						{"ParentIndexNumber": 4, "IndexNumber": 1, "UserData": map[string]any{"Played": true}},
						{"ParentIndexNumber": 4, "IndexNumber": 2, "UserData": map[string]any{"Played": false}},
					},
				})
			case "Movie":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Items": []map[string]any{
						{"Id": "m1", "ProviderIds": map[string]string{"tmdb": "555"}, "UserData": map[string]any{"Played": true}},
						{"Id": "m2", "ProviderIds": map[string]string{"Tmdb": "556"}, "UserData": map[string]any{"Played": false}},
					},
				})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClient(func(context.Context) (Config, error) {
		return Config{URL: srv.URL, APIKey: "test-key"}, nil
	})
	client.HTTP = srv.Client()

	ctx := context.Background()
	tvState := client.WatchedByTMDB(ctx, "tv", 153312)
	if !tvState.Configured || !tvState.Reachable {
		t.Fatalf("expected configured & reachable TV watched state, got %+v", tvState)
	}
	if !tvState.IsEpisodePlayed(4, 1) || tvState.IsEpisodePlayed(4, 2) {
		t.Fatalf("expected S04E01 played and S04E02 unplayed, got %+v", tvState.Episodes)
	}
	beforeCache := reqCount.Load()
	_ = client.WatchedByTMDB(ctx, "tv", 153312)
	if reqCount.Load() != beforeCache {
		t.Fatalf("expected 2nd WatchedByTMDB call to hit 30s cache, count %d -> %d", beforeCache, reqCount.Load())
	}

	mPlayed := client.WatchedByTMDB(ctx, "movie", 555)
	if !mPlayed.MoviePlayed {
		t.Fatalf("expected movie 555 played, got %+v", mPlayed)
	}
	mUnplayed := client.WatchedByTMDB(ctx, "movie", 556)
	if mUnplayed.MoviePlayed || !mUnplayed.Reachable {
		t.Fatalf("expected movie 556 unplayed & reachable, got %+v", mUnplayed)
	}
}
