package tmdb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestDetailsIncludesClassificationMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/movie/603" || r.URL.Query().Get("language") != "zh-CN" {
			t.Fatalf("unexpected request: %s", r.URL.String())
		}
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Fatalf("unexpected authorization header: %q", r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 603, "title": "黑客帝国", "original_title": "The Matrix",
			"original_language": "en", "release_date": "1999-03-30",
			"origin_country":       []string{"US"},
			"production_countries": []map[string]string{{"iso_3166_1": "US"}, {"iso_3166_1": "AU"}},
			"genres":               []map[string]any{{"id": 28, "name": "动作"}, {"id": 878, "name": "科幻"}},
		})
	}))
	defer server.Close()

	client := New(func(context.Context) (string, error) { return "token", nil })
	client.BaseURL = server.URL
	details, err := client.Details(context.Background(), "movie", 603)
	if err != nil {
		t.Fatal(err)
	}
	if details.Title != "黑客帝国" || details.OriginalLanguage != "en" || details.Year != 1999 {
		t.Fatalf("unexpected details: %#v", details)
	}
	if !reflect.DeepEqual(details.OriginCountries, []string{"US", "AU"}) {
		t.Fatalf("unexpected countries: %#v", details.OriginCountries)
	}
	if !reflect.DeepEqual(details.GenreIDs, []int{28, 878}) {
		t.Fatalf("unexpected genre IDs: %#v", details.GenreIDs)
	}
}

func TestEnrichMetadataPopulatesMovieAndTVCreditsAndExternalIDs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/1288445":
			if got := r.URL.Query().Get("append_to_response"); got != "credits,external_ids,release_dates" {
				t.Fatalf("unexpected movie append_to_response: %q", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 1288445, "tagline": "复仇号角", "vote_count": 321,
				"imdb_id":               "tt32338669",
				"belongs_to_collection": map[string]any{"name": "怒之杀系列"},
				"production_companies":  []map[string]any{{"name": "MadRiver Pictures"}, {"name": "Punch Palace Productions"}},
				"external_ids":          map[string]any{"imdb_id": "tt32338669"},
				"credits": map[string]any{
					"cast": []map[string]any{
						{"id": 2, "name": "安娜贝拉·沃丽丝", "character": "Angie Ellis", "profile_path": "/b.jpg", "order": 1},
						{"id": 976, "name": "杰森·斯坦森", "character": "Cole Reed", "profile_path": "/a.jpg", "order": 0},
					},
					"crew": []map[string]any{
						{"id": 10, "name": "让-弗朗索瓦·里歇", "job": "Director", "department": "Directing"},
						{"id": 11, "name": "Lindsay Michel", "job": "Writer", "department": "Writing"},
						{"id": 12, "name": "J.P.戴维斯", "job": "Screenplay", "department": "Writing"},
					},
				},
				"release_dates": map[string]any{
					"results": []map[string]any{
						{"iso_3166_1": "US", "release_dates": []map[string]any{{"certification": "R"}}},
					},
				},
			})
		case "/tv/153312":
			if got := r.URL.Query().Get("append_to_response"); got != "credits,external_ids,content_ratings" {
				t.Fatalf("unexpected tv append_to_response: %q", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 153312, "vote_count": 999,
				"networks":             []map[string]any{{"name": "Paramount+"}},
				"production_companies": []map[string]any{{"name": "MTV Entertainment Studios"}},
				"created_by":           []map[string]any{{"id": 77, "name": "Taylor Sheridan"}},
				"external_ids":         map[string]any{"imdb_id": "tt16358384", "tvdb_id": 413577},
				"credits": map[string]any{
					"cast": []map[string]any{{"id": 16483, "name": "西尔维斯特·史泰龙", "character": "Dwight Manfredi", "profile_path": "/s.jpg", "order": 0}},
				},
				"content_ratings": map[string]any{
					"results": []map[string]any{{"iso_3166_1": "US", "rating": "TV-MA"}},
				},
			})
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := New(func(context.Context) (string, error) { return "token", nil })
	client.BaseURL = server.URL

	movie := &Details{Kind: "movie", ID: 1288445, Title: "怒之杀"}
	if err := client.EnrichMetadata(context.Background(), movie); err != nil {
		t.Fatal(err)
	}
	if movie.IMDbID != "tt32338669" || movie.Certification != "R" || movie.Tagline != "复仇号角" || movie.CollectionName != "怒之杀系列" {
		t.Fatalf("unexpected movie extras: %#v", movie)
	}
	if len(movie.Actors) != 2 || movie.Actors[0].Name != "杰森·斯坦森" || movie.Actors[0].Role != "Cole Reed" || ImageURL(movie.Actors[0].ProfilePath) != "https://image.tmdb.org/t/p/original/a.jpg" {
		t.Fatalf("unexpected movie actors: %#v", movie.Actors)
	}
	if len(movie.Directors) != 1 || movie.Directors[0].Name != "让-弗朗索瓦·里歇" || len(movie.Writers) != 2 {
		t.Fatalf("unexpected movie crew: dir=%#v writers=%#v", movie.Directors, movie.Writers)
	}
	if !reflect.DeepEqual(movie.Studios, []string{"MadRiver Pictures", "Punch Palace Productions"}) {
		t.Fatalf("unexpected studios: %#v", movie.Studios)
	}

	tv := &Details{Kind: "tv", ID: 153312, Title: "塔尔萨之王"}
	if err := client.EnrichMetadata(context.Background(), tv); err != nil {
		t.Fatal(err)
	}
	if tv.IMDbID != "tt16358384" || tv.TVDBID != 413577 || tv.Certification != "TV-MA" {
		t.Fatalf("unexpected tv extras: %#v", tv)
	}
	if len(tv.Actors) != 1 || tv.Actors[0].Name != "西尔维斯特·史泰龙" || len(tv.Writers) != 1 || tv.Writers[0].Name != "Taylor Sheridan" {
		t.Fatalf("unexpected tv people: actors=%#v writers=%#v", tv.Actors, tv.Writers)
	}
	if !reflect.DeepEqual(tv.Studios, []string{"Paramount+", "MTV Entertainment Studios"}) {
		t.Fatalf("unexpected tv studios: %#v", tv.Studios)
	}
}

func TestFindByIMDbID(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Query().Get("external_source") != "imdb_id" || r.URL.Query().Get("language") != "zh-CN" {
			t.Error("incorrect IMDb lookup method or query parameters")
		}
		switch r.URL.Path {
		case "/3/find/tt0328107":
			_, _ = w.Write([]byte(`{
				"movie_results":[{"id":204,"title":"怒火救援","original_title":"Man on Fire","release_date":"2004-04-23","vote_average":7.5,"overview":"电影","poster_path":"/m.jpg"}],
				"tv_results":[{"id":226,"name":"怒火救援","original_name":"Man on Fire","first_air_date":"2026-01-01","vote_average":8.1,"overview":"电视剧","poster_path":"/t.jpg"}],
				"tv_episode_results":[{"id":101}],
				"person_results":[{"id":102}]
			}`))
		case "/3/find/tt123456":
			_, _ = w.Write([]byte(`{"movie_results":[],"tv_results":[]}`))
		case "/3/find/tt0123456789":
			w.WriteHeader(http.StatusBadGateway)
		default:
			t.Error("unexpected IMDb lookup path")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	c := New(func(context.Context) (string, error) { return "test", nil })
	c.BaseURL, c.HTTP = upstream.URL+"/3", upstream.Client()
	hits, err := c.FindByIMDbID(t.Context(), " TT0328107 ")
	want := []Candidate{
		{Kind: "movie", ID: 204, Title: "怒火救援", OriginalTitle: "Man on Fire", Year: 2004, Date: "2004-04-23", Rating: 7.5, Overview: "电影", PosterPath: "/m.jpg"},
		{Kind: "tv", ID: 226, Title: "怒火救援", OriginalTitle: "Man on Fire", Year: 2026, Date: "2026-01-01", Rating: 8.1, Overview: "电视剧", PosterPath: "/t.jpg"},
	}
	if err != nil || !reflect.DeepEqual(hits, want) {
		t.Fatalf("FindByIMDbID: %+v, err=%v", hits, err)
	}
	if hits, err := c.FindByIMDbID(t.Context(), "tt123456"); err != nil || len(hits) != 0 {
		t.Fatalf("no matches: %+v, err=%v", hits, err)
	}
	for _, id := range []string{"tt0123456789", "tt0328107/../movie", "tt12345", "tt12345678901", "nm1234567"} {
		if _, err := c.FindByIMDbID(t.Context(), id); err == nil {
			t.Errorf("expected error for %q", id)
		}
	}
}
