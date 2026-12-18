package jellyfin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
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
