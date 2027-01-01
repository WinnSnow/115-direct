package organize

import (
	"context"
	"strings"
	"testing"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func TestOrganizedNotificationEpisodeSummary(t *testing.T) {
	for _, tc := range []struct {
		name, kind, want string
		files            []string
	}{
		{"single", "tv", "《沧元图》第 1 季第 102 集", []string{"Show.S01E102.mkv"}},
		{"ranges and duplicates", "tv", "第 1 季第 1–3、5 集", []string{"Show.S01E05.mkv", "Show.S01E02-E03.mkv", "Show.S01E01.mkv", "Show.S01E02.mkv"}},
		{"multiple seasons", "tv", "第 1 季第 9–10 集，第 2 季第 1 集", []string{"Show.S02E01.mkv", "Show.S01E10.mkv", "Show.S01E09.mkv"}},
		{"specials", "tv", "特别篇第 1 集", []string{"Show.S00E01.mkv"}},
		{"unrecognized", "tv", "《沧元图》 · 1 个视频", []string{"Show.mkv"}},
		{"partly recognized", "tv", "第 1 季第 102 集，另有 1 个视频", []string{"Show.S01E102.mkv", "Show.mkv"}},
		{"movie", "movie", "【115 Direct · 电影已入库】\n《沧元图》", []string{"Movie.S01E02.mkv"}},
		{"already in library", "tv", "本次未新增视频", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			s := &Service{Notify: func(_ context.Context, user string, msg notice.Message) {
				if user != "user1" {
					t.Fatalf("incorrect recipient: %s", user)
				}
				got = msg.Text()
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
	s := &Service{Store: st, Notify: func(_ context.Context, _ string, msg notice.Message) { got = msg.Text() }}
	s.notifyOrganized(ctx, &store.TransferJob{Sender: "user1"}, &tmdb.Details{Title: "Show", Kind: "tv", ID: 123}, []store.MediaEntry{{RemoteID: "corrected", Name: "Original.S01E01.mkv", STRMPath: "/library/custom.strm"}})
	if !strings.Contains(got, "第 2 季第 7–8 集") || strings.Contains(got, "第 1 季") {
		t.Fatalf("notification ignored the corrected episodes: %s", got)
	}
}

func TestIngestNoticeQualityGroups(t *testing.T) {
	st := reconcileStore(t)
	s := &Service{Store: st}
	ctx := t.Context()
	if err := st.PutLink(ctx, store.MediaLink{RemoteID: "real", Kind: "tv", TMDBID: 7, Season: 4, Episode: 10, Quality: store.Quality{Resolution: 2160}}); err != nil {
		t.Fatal(err)
	}
	body := s.mediaSummary(ctx, &tmdb.Details{ID: 7, Title: "塔尔萨之王", Kind: "tv"}, []store.MediaEntry{
		{RemoteID: "real", Name: "renamed.S01E11.1080p.mkv"},
		{Name: "Tulsa.King.S04E09.2160p.HEVC.mkv"},
		{Name: "Tulsa.King.S04E08.1080p.mkv"},
	})
	if body != "《塔尔萨之王》第 4 季第 9–10 集 · 4K\n《塔尔萨之王》第 4 季第 8 集 · 1080P" {
		t.Fatal(body)
	}
	var notes []string
	s.Alert = func(_ context.Context, cat, key string, msg notice.Message) {
		notes = append(notes, msg.Title+"\n"+msg.Body)
	}
	job := &store.TransferJob{ID: "movie-1"}
	d := &tmdb.Details{Kind: "movie", Title: "盗梦空间", Year: 2010}
	s.notifyOrganized(ctx, job, d, []store.MediaEntry{{Name: "Inception.2010.2160p.mkv"}})
	s.notifyOrganized(ctx, job, d, nil)
	if len(notes) != 1 || notes[0] != "电影已入库\n《盗梦空间》（2010）· 4K" {
		t.Fatal(notes)
	}
}

func TestMatchAndFailureNotices(t *testing.T) {
	ctx := t.Context()
	st := reconcileStore(t)
	s := &Service{Store: st}
	var title, body string
	s.Alert = func(_ context.Context, category, key string, msg notice.Message) {
		if category != "organize_fail" {
			t.Fatal(category)
		}
		title, body = msg.Title, msg.Body
	}
	candidates := []tmdb.Candidate{{Title: "沙丘", Kind: "movie", Year: 2021}, {Title: "沙丘", Kind: "movie", Year: 1984}}
	job := &store.TransferJob{ID: "job111", Title: "沙丘", Status: "waiting_match"}
	s.notifyWaitingMatch(ctx, job, candidates)
	if title != "请确认影片" || body != "1. 《沙丘》（2021） · 电影\n2. 《沙丘》（1984） · 电影\n回复 1 或 2，确认后继续整理。" {
		t.Fatal(title, body)
	}
	s.notifyWaitingMatch(ctx, job, nil)
	if !strings.Contains(body, "人工选 TMDB") || strings.Contains(body, "回复") {
		t.Fatal(body)
	}
	for _, id := range []string{job.ID, "job222"} {
		j := &store.TransferJob{ID: id, Title: "沙丘", Status: "waiting_match"}
		if err := st.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
		if err := st.UpdateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s.notifyWaitingMatch(ctx, job, candidates)
	if !strings.Contains(body, "确认 job111 1") {
		t.Fatal(body)
	}
	sub := &store.RSSSubscription{ID: "tvsub", TMDBTitle: "塔尔萨之王"}
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	if err := st.PutRSSItem(ctx, &store.RSSItem{ID: "item111", JobID: job.ID, InfoHash: "test", SubscriptionID: sub.ID, Season: 4, Episode: 10, QualityLabel: "2160p"}); err != nil {
		t.Fatal(err)
	}
	job.Title = "https://example.invalid/?password=private"
	job.Error = "RSS 离线暂存目录暂无文件 /private/dir"
	s.notifyFailure(job)
	if title != "整理失败" || !strings.HasPrefix(body, "《塔尔萨之王》第 4 季第 10 集 · 4K\n暂存目录为空") || strings.Contains(body, "private") {
		t.Fatal(title, body)
	}
}

func TestShareUpdateAlertContainsOnlyDelta(t *testing.T) {
	s, p := shareUpdatesFixture(t)
	ctx := t.Context()
	j := submitMessage(t, s, ShareSubmissionOptions{CheckUpdates: true})
	completeSubmitted(t, s, j)
	p.snapshot.Files = append(p.snapshot.Files, shareEpisode(2), shareEpisode(3))
	sub := &store.ShareSubscription{ID: "share-test", Name: "沧元图 · 4K", ShareURL: j.ShareURL, ShareCode: "fx1234", TMDBKind: "tv", TMDBID: 229192}
	if err := s.Store.PutSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	var texts []string
	s.Alert = func(_ context.Context, cat, key string, msg notice.Message) {
		texts = append(texts, msg.Title+"\n"+msg.Body)
	}
	if _, _, err := s.CheckSubscription(ctx, sub.ID); err != nil {
		t.Fatal(err)
	}
	if len(texts) != 1 || texts[0] != "追更已提交 115 分享转存\n《沧元图》第 1 季第 2–3 集 · 1080P" {
		t.Fatal(texts)
	}
}

func TestIngestArtworkOnlyForNewMedia(t *testing.T) {
	var replies, alerts []notice.Message
	s := &Service{
		Notify: func(_ context.Context, _ string, msg notice.Message) { replies = append(replies, msg) },
		Alert:  func(_ context.Context, _, _ string, msg notice.Message) { alerts = append(alerts, msg) },
	}
	d := &tmdb.Details{Kind: "tv", ID: 77, Title: "小城良方", Year: 2026, PosterPath: "/poster.jpg", BackdropPath: "/back.jpg"}
	media := []store.MediaEntry{{Name: "Show.S01E01.1080p.mkv"}}
	job := &store.TransferJob{ID: "one", Sender: "bob"}
	s.notifyOrganized(t.Context(), job, d, media)
	s.notifyOrganized(t.Context(), job, d, nil)
	job.Sender = ""
	s.notifyOrganized(t.Context(), job, d, media)
	want := notice.Artwork{Kind: "tv", TMDBID: 77, Label: "《小城良方》", PosterPath: "/poster.jpg", BackdropPath: "/back.jpg"}
	if len(replies) != 2 || len(alerts) != 1 || replies[0].Artwork != want || alerts[0].Artwork != want || replies[1].Artwork != (notice.Artwork{}) {
		t.Fatalf("replies=%+v alerts=%+v", replies, alerts)
	}
}
