package rsssub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

func TestRSSAlertLabels(t *testing.T) {
	sub := &store.RSSSubscription{TMDBTitle: "塔尔萨之王", Name: "塔尔萨之王 · 4K", MinResolution: 2160}
	for _, tc := range []struct {
		item store.RSSItem
		want string
	}{
		{store.RSSItem{Season: 4, Episode: 10, QualityLabel: "4K H.265"}, "《塔尔萨之王》第 4 季第 10 集 · 4K"},
		{store.RSSItem{Season: 4, Episode: 8, EpisodeEnd: 10, QualityLabel: "1080P HEVC"}, "《塔尔萨之王》第 4 季第 8–10 集 · 1080P"},
		{store.RSSItem{Season: 4, Title: "Tulsa King 2160p WEB-DL"}, "《塔尔萨之王》第 4 季 · 4K"},
		{store.RSSItem{Episode: 9}, "《塔尔萨之王》第 9 集"},
		{store.RSSItem{}, "《塔尔萨之王》"},
	} {
		if got := organize.RSSItemLabel(sub, tc.item); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
	movie := &store.RSSSubscription{TMDBKind: "movie", TMDBTitle: "Inception", Query: "盗梦空间"}
	if got := organize.RSSItemLabel(movie, store.RSSItem{Season: 1, QualityLabel: "1080P"}); got != "《盗梦空间》 · 1080P" {
		t.Fatalf("movie label %q", got)
	}
	english := &store.RSSSubscription{Query: "Tulsa King", Name: "塔尔萨之王 · S04 4K"}
	if got := organize.RSSMediaTitle(english, store.RSSItem{Title: "Tulsa King S04E10 2160p"}); got != "塔尔萨之王" {
		t.Fatalf("Chinese subscription name %q", got)
	}
	feed := &store.RSSSubscription{Name: "多剧合集"}
	if got := organize.RSSMediaTitle(feed, store.RSSItem{Title: "塔尔萨之王 Tulsa King S04E10 2160p WEB-DL H.265-CAKES"}); got != "塔尔萨之王" {
		t.Fatalf("release title for an unfiltered feed %q", got)
	}
}

func TestRSSAlertSubmittedOnce(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	sub := &store.RSSSubscription{
		ID: "rss-show", Name: "塔尔萨之王 · 4K", Query: "Tulsa King", TMDBTitle: "塔尔萨之王",
		TMDBKind: "tv", TargetCID: "inbox", Enabled: true,
	}
	const hash = "7b03cf96e7ac4d5b2f3dcd72bb346a9c15cc6756"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<rss version="2.0"><channel><title>Test</title><item>
			<title>Tulsa King S04E10 2160p WEB-DL DDP 5.1 H.265-CAKES</title>
			<enclosure url="magnet:?xt=urn:btih:%s" type="application/x-bittorrent" />
		</item></channel></rss>`, hash)
	}))
	defer srv.Close()
	sub.CustomURL = srv.URL
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, &fakeRSSPan{}, nil, srv.Client())
	var alerts int
	svc.Alert = func(_ context.Context, category, key string, msg notice.Message) {
		title, body := msg.Title, msg.Body
		alerts++
		if category != "ingest_done" || key != "rss:rss-show:"+hash ||
			title != "追更已提交 115 离线下载" || body != "《塔尔萨之王》第 4 季第 10 集 · 4K" {
			t.Fatalf("unexpected alert %s %s %s %s", category, key, title, body)
		}
	}
	for range 2 {
		if _, err := svc.CheckSubscription(ctx, sub.ID); err != nil {
			t.Fatal(err)
		}
	}
	if alerts != 1 {
		t.Fatalf("got %d alerts, want one", alerts)
	}
}

type alertTestQB struct {
	QBSubmitter
	reject bool
}

func (q *alertTestQB) FallbackPolicy(context.Context) (bool, int) { return true, 3 }
func (q *alertTestQB) SubmitTorrentBytes(context.Context, string, string, []byte, string, int64, string, string, string) (*store.QBTask, error) {
	if q.reject {
		return nil, errors.New("rejected")
	}
	return &store.QBTask{QBState: "queuedDL"}, nil
}

func TestRSSAlertAfterSuccessfulHandoffOnly(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	sub := &store.RSSSubscription{ID: "rss-show", TMDBTitle: "塔尔萨之王", Enabled: true}
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	torrent, hash := buildTestTorrent("https://example.invalid/announce", "d6:lengthi123e4:name4:Teste")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(torrent)
	}))
	defer srv.Close()
	item := store.RSSItem{
		ID: "ri-1", SubscriptionID: sub.ID, InfoHash: hash, Status: "downloading",
		QualityLabel: "4K H.265", Season: 4, Episode: 10, CreatedAt: time.Now().Add(-4 * time.Minute),
	}
	if err := st.PutRSSItem(ctx, &item); err != nil {
		t.Fatal(err)
	}
	pan := &fakeRSSPan{offlineTasks: []pan115.OfflineTask{{InfoHash: hash, Status: 1}}}
	qb := &alertTestQB{reject: true}
	svc := NewService(st, pan, nil, srv.Client())
	svc.QB = qb
	svc.rememberResolvedTorrentURL(ctx, hash, srv.URL+"/test.torrent")
	var alerts int
	svc.Alert = func(_ context.Context, category, key string, msg notice.Message) {
		title, body := msg.Title, msg.Body
		alerts++
		if category != "ingest_done" || key != "rss:qb:rss-show:"+hash ||
			title != "追更已转交 qB 下载" || body != "《塔尔萨之王》第 4 季第 10 集 · 4K" {
			t.Fatalf("unexpected handoff alert %s %s %s %s", category, key, title, body)
		}
		saved, err := st.ListRSSItemsBySubscription(ctx, sub.ID, 10)
		if err != nil || len(saved) != 1 || saved[0].Status != "qb_handed_off" {
			t.Fatal("handoff alert sent before recording success")
		}
	}
	for i, want := range []int{0, 1, 1} {
		if _, err := svc.SyncOfflineTasks(ctx); err != nil {
			t.Fatal(err)
		}
		if alerts != want {
			t.Fatalf("sync %d: got %d alerts, want %d", i, alerts, want)
		}
		qb.reject = false
	}
}

func TestRSSAlertBatchesHandoffsBySubscription(t *testing.T) {
	ctx := t.Context()
	st := newTestStore(t)
	sub := &store.RSSSubscription{ID: "rss-show", TMDBTitle: "塔尔萨之王", Enabled: true}
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(files[r.URL.Path])
	}))
	defer srv.Close()
	pan := &fakeRSSPan{}
	svc := NewService(st, pan, nil, srv.Client())
	svc.QB = &alertTestQB{}
	for i, subID := range []string{sub.ID, sub.ID, "manual", sub.ID} {
		torrent, hash := buildTestTorrent("https://example.invalid/announce", fmt.Sprintf("d6:lengthi123e4:name4:ep%02de", i))
		path := fmt.Sprintf("/%d.torrent", i)
		files[path] = torrent
		svc.rememberResolvedTorrentURL(ctx, hash, srv.URL+path)
		pan.offlineTasks = append(pan.offlineTasks, pan115.OfflineTask{InfoHash: hash, Status: 1})
		item := store.RSSItem{
			ID: fmt.Sprintf("ri-%d", i), SubscriptionID: subID, InfoHash: hash, Status: "downloading",
			QualityLabel: "4K", Season: 4, Episode: 9 + i, CreatedAt: time.Now().Add(-4 * time.Minute),
		}
		if i == 3 {
			item.CreatedAt = time.Now() // Still within the 115 timeout.
		}
		if err := st.PutRSSItem(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	var messages []string
	svc.Alert = func(_ context.Context, _, _ string, msg notice.Message) {
		messages = append(messages, msg.Body)
	}
	if _, err := svc.SyncOfflineTasks(ctx); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0] != "《塔尔萨之王》第 4 季第 9 集 · 4K\n《塔尔萨之王》第 4 季第 10 集 · 4K" {
		t.Fatalf("unexpected batch, manual or pending task included: %q", messages)
	}
}

func TestRSSAlertTargetsAndBatchSize(t *testing.T) {
	sub := &store.RSSSubscription{TMDBTitle: strings.Repeat("剧", 80)}
	share := store.RSSItem{InfoHash: "115:share"}
	if submissionTarget(sub, []store.RSSItem{share}) != "115 分享转存" ||
		submissionTarget(sub, []store.RSSItem{share, {InfoHash: "magnet"}}) != "115 离线下载和分享转存" {
		t.Fatal("115 submission target mismatch")
	}
	sub.DeliveryTarget = "cms"
	if submissionTarget(sub, []store.RSSItem{share}) != "CMS 转存" {
		t.Fatal("CMS submission target mismatch")
	}
	svc := &Service{}
	var content string
	svc.Alert = func(_ context.Context, _, _ string, msg notice.Message) {
		content = msg.Text()
	}
	svc.notifyRSSItems(t.Context(), sub, make([]store.RSSItem, 30), "追更已提交 CMS 转存", "rss:")
	if len(content) > 2048 || !strings.Contains(content, "另有") {
		t.Fatalf("invalid WeCom batch message, size=%d", len(content))
	}
}

func TestRSSMixedTargetsAndFailedOfflineReplacement(t *testing.T) {
	st := newTestStore(t)
	sub := &store.RSSSubscription{ID: "mix", TMDBTitle: "塔尔萨之王"}
	ctx := t.Context()
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	items := []store.RSSItem{
		{InfoHash: "a", Season: 4, Episode: 9, QualityLabel: "2160p"},
		{InfoHash: "115:share", Season: 4, Episode: 10, QualityLabel: "4K"},
	}
	var sent []string
	svc := &Service{Store: st, Alert: func(_ context.Context, category, key string, msg notice.Message) {
		title, body := msg.Title, msg.Body
		sent = append(sent, category+" "+title+"\n"+body)
	}}
	svc.notifyRSSItems(ctx, sub, items, "追更已提交 "+submissionTarget(sub, items), "rss:")
	if len(sent) != 1 || !strings.Contains(sent[0], "追更已提交 2 条任务") || !strings.Contains(sent[0], "第 9 集 · 4K · 115 离线下载") || !strings.Contains(sent[0], "第 10 集 · 4K · 115 分享转存") {
		t.Fatal(sent)
	}
	replacement := &CheckSummary{Items: []store.RSSItem{{Season: 4, Episode: 8, EpisodeEnd: 9}}}
	svc.notifyOfflineFailures(ctx, sub.ID, items[:1], replacement)
	if len(sent) != 1 {
		t.Fatal("alerted despite replacement", sent)
	}
	svc.notifyOfflineFailures(ctx, sub.ID, items, replacement)
	if len(sent) != 2 || !strings.Contains(sent[1], "download_fail 115 离线下载失败") || !strings.Contains(sent[1], "第 10 集") || strings.Contains(sent[1], "第 9 集") {
		t.Fatal(sent)
	}
}
