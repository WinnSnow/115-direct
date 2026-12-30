package jellyfin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSubtitleItemRefresh(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	count := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Emby-Token") != "fixture" {
			t.Error("missing authorization")
		}
		switch r.URL.Path {
		case "/Items":
			fmt.Fprintf(w, `{"TotalRecordCount":3,"Items":[{"Id":"%s","Path":"/media/115-strm/TV/Demo/Season 01/E01.strm"},{"Id":"other","Path":"/media/other/TV/Another/Season 01/E01.strm"},{"Id":"other","Path":"/media/115-strm/TV/Demo/Season 01/E02.strm"}]}`, id)
		case "/Items/" + id + "/Refresh":
			if r.Method != "POST" || r.URL.Query().Get("ReplaceAllMetadata") != "false" || r.URL.Query().Get("Recursive") != "false" {
				t.Error("wrong refresh mode")
			}
			count++
			w.WriteHeader(204)
		default:
			t.Error("unexpected endpoint", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	c := NewClient(func(context.Context) (Config, error) { return Config{URL: api.URL, APIKey: "fixture"}, nil })
	path := "TV/Demo/Season 01/E01.strm"
	if err := c.RefreshSubtitles(context.Background(), []string{path, path}); err != nil || count != 1 {
		t.Fatal(err, count)
	}
	if err := c.RefreshSubtitles(context.Background(), []string{"Season 01/E01.strm"}); err == nil || count != 1 {
		t.Fatal("ambiguous suffix refreshed")
	}
}

func TestRescrapeItemRefresh(t *testing.T) {
	const series = "11111111111111111111111111111111"
	const season = "22222222222222222222222222222222"
	const episode = "33333333333333333333333333333333"
	const movie = "44444444444444444444444444444444"
	posts := make(map[string]int)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Header.Get("X-Emby-Token") != "fixture" {
			t.Error("missing authorization")
		}
		if r.URL.Path == "/jf/Items" && r.Method == "GET" {
			if !strings.Contains(q.Get("IncludeItemTypes"), "Series,Season") {
				t.Error("missing parent types")
			}
			switch q.Get("StartIndex") {
			case "0":
				fmt.Fprintf(w, `{"TotalRecordCount":5,"Items":[{"Id":"%s","Path":"/mnt/TV/Demo"},{"Id":"%s","Path":"/mnt/TV/Demo/S1/"},{"Id":"%s","Path":"/mnt/TV/Demo/S1/E1.strm"}]}`, series, season, episode)
			case "3":
				fmt.Fprintf(w, `{"TotalRecordCount":5,"Items":[{"Id":"%s","Path":"/mnt/M/Film.strm"},{"Id":"other","Path":"/other/M/Film.strm"}]}`, movie)
			default:
				t.Error("unexpected page")
				w.WriteHeader(400)
			}
			return
		}
		if r.Method != "POST" || q.Get("ImageRefreshMode") != "Default" || q.Get("MetadataRefreshMode") != "Default" ||
			q.Get("ReplaceAllImages") != "false" || q.Get("ReplaceAllMetadata") != "false" || q.Get("Recursive") != "false" {
			t.Error("unexpected refresh", r.URL)
		}
		posts[r.URL.Path]++
		if r.URL.Path == "/jf/Items/"+season+"/Refresh" {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer api.Close()
	c := NewClient(func(context.Context) (Config, error) { return Config{URL: api.URL + "/jf/", APIKey: "fixture"}, nil })
	n, err := c.RefreshRescraped(t.Context(), []string{"TV/Demo", "TV/Demo/S1", "TV/Demo/S1/E1.strm", "TV/Demo/S1/E1.strm", "M/Film.strm"})
	if n != 2 || err == nil || len(posts) != 3 {
		t.Fatalf("accepted=%d err=%v posts=%v", n, err, posts)
	}
	for _, id := range []string{series, season, episode} {
		if posts["/jf/Items/"+id+"/Refresh"] != 1 {
			t.Errorf("wrong refresh count: %v", posts)
		}
	}
}
