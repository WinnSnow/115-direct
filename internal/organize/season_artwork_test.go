package organize

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func TestScrapeSeasonArtwork(t *testing.T) {
	const bare = `{"id":42,"season_number":1,"episodes":[
		{"id":101,"episode_number":1,"name":"第一集","still_path":"/original.jpg"},
		{"id":102,"episode_number":2,"name":"第二集","still_path":null},
		{"id":103,"episode_number":3,"name":"第三集"}
	]}`
	const images = `{"id":42,"season_number":1,"poster_path":"/season.jpg","episodes":[
		{"id":103,"episode_number":3,"still_path":"/three.jpg"},
		{"id":101,"episode_number":1,"still_path":"/changed.jpg"},
		{"id":102,"episode_number":2,"name":"Different","still_path":"/two.jpg"}
	]}`
	for _, tc := range []struct {
		name           string
		poster, failed bool
		episodes       []int
		wantLookup     int
		wantThumbs     []string
	}{
		{"missing poster and stills", false, false, []int{1, 2, 3}, 1, []string{"original", "two", "three"}},
		{"later file needs still", true, false, []int{1, 2, 3}, 1, []string{"original", "two", "three"}},
		{"only imported file has art", true, false, []int{1}, 0, []string{"original"}},
		{"supplement unavailable", false, true, []int{1, 2, 3}, 1, []string{"original", "", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := reconcileStore(t)
			dir := t.TempDir()
			seasonDir := filepath.Join(dir, "title", "Season 01")
			if err := os.MkdirAll(seasonDir, 0750); err != nil {
				t.Fatal(err)
			}
			cfg := DirectoryConfig{STRMPath: dir}
			ctx := t.Context()
			c := tmdb.New(func(context.Context) (string, error) { return "test", nil })
			c.Cache = st
			raw := bare
			if tc.poster {
				raw = strings.Replace(raw, `"id":42`, `"id":42,"poster_path":"/existing.jpg"`, 1)
			}
			// Reproduce an already cached standard season with empty image fields.
			key := store.ContentHash([]byte(c.BaseURL + "/tv/77/season/1?language=zh-CN"))
			if err := st.PutCached(ctx, key, "season", "/tv/77/season/1", []byte(raw)); err != nil {
				t.Fatal(err)
			}
			calls, downloads := 0, 0
			c.HTTP = &http.Client{Transport: imageTransport(func(r *http.Request) (*http.Response, error) {
				mime, body, status := "application/json", images, 200
				switch {
				case r.URL.Host == "api.themoviedb.org" && r.URL.Path == "/3/tv/77/season/1" && r.URL.Query().Get("append_to_response") == "images":
					calls++
					if tc.failed {
						status = 503
					}
				case r.URL.Host == "image.tmdb.org" && strings.HasPrefix(r.URL.Path, "/t/p/w780/"):
					downloads++
					body, mime = filepath.Base(r.URL.Path), "image/jpeg"
				default:
					t.Fatalf("unexpected request %s", r.URL)
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {mime}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			s := NewService(st, nil, c, nil, cfg)
			d := &tmdb.Details{Kind: "tv", ID: 77, Title: "剧集", CreditsLoaded: true}
			var media []store.MediaEntry
			for _, n := range tc.episodes {
				id := fmt.Sprintf("S01E%02d", n)
				media = append(media, store.MediaEntry{RemoteID: id, STRMPath: filepath.Join(seasonDir, "剧集 - "+id+".strm")})
			}
			if err := s.writeMetadata(ctx, cfg, d, media); err != nil {
				t.Fatal(err)
			}
			if calls != tc.wantLookup {
				t.Fatalf("lookups: %d", calls)
			}
			events, err := st.ListAudit(ctx, "scrape", 1)
			if err != nil || len(events) != 1 || strings.Contains(events[0].Message, "2 个文件未取得单集剧照地址") != tc.failed {
				t.Fatalf("incorrect missing artwork summary: %v, %v", events, err)
			}
			if !tc.failed {
				// A new job for the same episode must reuse the expanded cache and local images.
				n := downloads
				if err := s.writeMetadata(ctx, cfg, d, media[len(media)-1:]); err != nil {
					t.Fatal(err)
				}
				if calls != tc.wantLookup || downloads != n {
					t.Fatal("repeat scrape contacted TMDB")
				}
			}
			checkImage := func(path, want, owner string) {
				t.Helper()
				got, err := os.ReadFile(path)
				if want == "" {
					if !os.IsNotExist(err) {
						t.Fatalf("unexpected image: %s", path)
					}
					return
				}
				if err != nil || string(got) != want+".jpg" {
					t.Fatalf("%s: got %q %v, want %s", path, got, err, want)
				}
				a, err := st.Asset(ctx, path)
				if err != nil || a.Hash != store.ContentHash(got) || (owner != "" && (len(a.Owners) != 1 || a.Owners[0] != owner)) {
					t.Fatalf("wrong image owners: %v %v", a, err)
				}
			}
			poster := "season"
			if tc.poster {
				poster = "existing"
			} else if tc.failed {
				poster = ""
			}
			checkImage(filepath.Join(seasonDir, "poster.jpg"), poster, "")
			for i, entry := range media {
				base := strings.TrimSuffix(entry.STRMPath, ".strm")
				checkImage(base+"-thumb.jpg", tc.wantThumbs[i], entry.RemoteID)
				nfo, err := os.ReadFile(base + ".nfo")
				if err != nil || !strings.Contains(string(nfo), "<title>第") || strings.Contains(string(nfo), "Different") {
					t.Fatalf("NFO modified or lost: %s", nfo)
				}
			}
			if b, _, err := st.PeekCached(ctx, key); err != nil || string(b) != raw {
				t.Fatal("regular season cache changed")
			}
		})
	}
}
