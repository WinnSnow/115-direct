package jellyfin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPresenceByTMDBAndCounts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Emby-Token") != "secret-jf-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/Items/Counts":
			_ = json.NewEncoder(w).Encode(CountsSummary{MovieCount: 12, SeriesCount: 3, EpisodeCount: 88})
		case r.URL.Path == "/Users":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"Id": "u1"}})
		case r.URL.Path == "/Users/u1/Items" && r.URL.Query().Get("IncludeItemTypes") == "Movie":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{
					{"ProviderIds": map[string]string{"Tmdb": "1001"}},
					{"ProviderIds": map[string]string{"Tmdb": "9999"}, "LocationType": "Virtual"},
				},
			})
		case r.URL.Path == "/Users/u1/Items" && r.URL.Query().Get("IncludeItemTypes") == "Series":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{
					{"Id": "ser-1", "ProviderIds": map[string]string{"Tmdb": "229192"}},
				},
			})
		case r.URL.Path == "/Users/u1/Items" && r.URL.Query().Get("ParentId") == "ser-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{
					{"ParentIndexNumber": 1, "IndexNumber": 1},
					{"ParentIndexNumber": 1, "IndexNumber": 5, "IndexNumberEnd": 7},
					{"ParentIndexNumber": 1, "IndexNumber": 8, "IsVirtualItem": true},
					{"ParentIndexNumber": 2, "IndexNumber": 1, "LocationType": "Virtual"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(func(context.Context) (Config, error) {
		return Config{URL: srv.URL, APIKey: "secret-jf-key"}, nil
	})
	ctx := context.Background()

	counts, err := client.ItemCounts(ctx)
	if err != nil || counts.MovieCount != 12 || counts.SeriesCount != 3 || counts.EpisodeCount != 88 {
		t.Fatalf("unexpected counts=%+v err=%v", counts, err)
	}

	mov := client.PresenceByTMDB(ctx, "movie", 1001)
	if !mov.Configured || !mov.Reachable || !mov.HasMovie {
		t.Fatalf("expected movie 1001 present, got %+v", mov)
	}
	movMiss := client.PresenceByTMDB(ctx, "movie", 9999)
	if !movMiss.Reachable || movMiss.HasMovie {
		t.Fatalf("expected movie 9999 absent, got %+v", movMiss)
	}

	tv := client.PresenceByTMDB(ctx, "tv", 229192)
	if !tv.Reachable || !tv.HasEpisode(1, 1) || !tv.HasEpisode(1, 5) || !tv.HasEpisode(1, 6) || !tv.HasEpisode(1, 7) {
		t.Fatalf("expected episodes 1,5-7 present, got %+v", tv)
	}
	if tv.HasEpisode(1, 8) || tv.HasEpisode(2, 1) {
		t.Fatalf("unexpected missing episode reported present: %+v", tv)
	}

	// Fallback to /Items when /Users fails or returns empty.
	fallbackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/Users":
			http.Error(w, "forbidden", http.StatusForbidden)
		case r.URL.Path == "/Items" && strings.Contains(r.URL.RawQuery, "IncludeItemTypes=Movie"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{{"ProviderIds": map[string]string{"Tmdb": "42"}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer fallbackSrv.Close()
	fbClient := NewClient(func(context.Context) (Config, error) {
		return Config{URL: fallbackSrv.URL, APIKey: "k"}, nil
	})
	fb := fbClient.PresenceByTMDB(ctx, "movie", 42)
	if !fb.Reachable || !fb.HasMovie {
		t.Fatalf("expected fallback movie 42 present, got %+v", fb)
	}
}

func TestPresenceByTMDBRejectsPartialOrInvalidLibrary(t *testing.T) {
	for _, body := range []string{`{"message":"Login required"}`, `{"Items":null}`, `{"Items":[],"TotalRecordCount":7}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/Users" {
				w.Write([]byte("[]"))
				return
			}
			w.Write([]byte(body))
		}))
		client := NewClient(func(context.Context) (Config, error) {
			return Config{URL: srv.URL, APIKey: "k"}, nil
		})
		for _, kind := range []string{"movie", "tv"} {
			if got := client.PresenceByTMDB(t.Context(), kind, 42); got.Reachable || got.Error == "" {
				t.Errorf("treated invalid %s response as proof of absence: %+v", kind, got)
			}
		}
		srv.Close()
	}
}
