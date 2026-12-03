package organize

import (
	"context"
	"strings"
	"testing"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func TestOrganizedNotificationEpisodeSummary(t *testing.T) {
	for _, tc := range []struct {
		name, kind, want string
		files            []string
	}{
		{"single", "tv", "《沧元图》第 1 季第 102 集整理好了", []string{"Show.S01E102.mkv"}},
		{"ranges and duplicates", "tv", "第 1 季第 1–3、5 集整理好了", []string{"Show.S01E05.mkv", "Show.S01E02-E03.mkv", "Show.S01E01.mkv", "Show.S01E02.mkv"}},
		{"multiple seasons", "tv", "第 1 季第 9–10 集，第 2 季第 1 集整理好了", []string{"Show.S02E01.mkv", "Show.S01E10.mkv", "Show.S01E09.mkv"}},
		{"specials", "tv", "特别篇第 1 集整理好了", []string{"Show.S00E01.mkv"}},
		{"unrecognized", "tv", "这次整理了 1 个视频", []string{"Show.mkv"}},
		{"partly recognized", "tv", "第 1 季第 102 集整理好了，另外还整理了 1 个视频", []string{"Show.S01E102.mkv", "Show.mkv"}},
		{"movie", "movie", "这次整理了 1 个视频", []string{"Movie.S01E02.mkv"}},
		{"already in library", "tv", "这次没有需要添加的新视频", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			s := &Service{Notify: func(_ context.Context, user, text string) {
				if user != "user1" {
					t.Fatalf("incorrect recipient: %s", user)
				}
				got = text
			}}
			var media []store.MediaEntry
			for _, file := range tc.files {
				media = append(media, store.MediaEntry{Name: file})
			}
			s.notifyOrganized(context.Background(), &store.TransferJob{Sender: "user1"}, &tmdb.Details{Title: "沧元图", Kind: tc.kind}, media)
			if !strings.Contains(got, tc.want) {
				t.Fatalf("notification=%q want %q", got, tc.want)
			}
			if strings.Contains(got, "STRM") || strings.Contains(got, "核验") || strings.Contains(got, "接收原件") {
				t.Fatalf("notification contains implementation details: %s", got)
			}
		})
	}
}

func TestOrganizedNotificationUsesCorrectedEpisodes(t *testing.T) {
	st := reconcileStore(t)
	ctx := context.Background()
	if err := st.PutLink(ctx, store.MediaLink{RemoteID: "corrected", Kind: "tv", TMDBID: 123, Season: 2, Episode: 7, EpisodeEnd: 8}); err != nil {
		t.Fatal(err)
	}
	var got string
	s := &Service{Store: st, Notify: func(_ context.Context, _, text string) { got = text }}
	s.notifyOrganized(ctx, &store.TransferJob{Sender: "user1"}, &tmdb.Details{Title: "Show", Kind: "tv", ID: 123}, []store.MediaEntry{{RemoteID: "corrected", Name: "Original.S01E01.mkv", STRMPath: "/library/custom.strm"}})
	if !strings.Contains(got, "第 2 季第 7–8 集") || strings.Contains(got, "第 1 季") {
		t.Fatalf("notification ignored the corrected episodes: %s", got)
	}
}
