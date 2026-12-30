package rsssub

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func signalSearch() SearchRequest {
	return SearchRequest{
		Query: "信号", MediaTitle: "信号", OriginalTitle: "시그널", MediaAliases: []string{"Signal", "信號"},
		TMDBKind: "tv", TMDBID: 64840, IMDbID: "tt5332206", ExpectedYear: 2016,
	}
}

// Make the normal TG parser process the same two-line post format as QukanMovie.
// A search hit on the second line does not identify the work on the first.
type tgSearchFixture struct{ t *testing.T }

func (f tgSearchFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	if !strings.EqualFold(r.URL.Path, "/s/QukanMovie") || r.URL.Query().Get("q") != "信号" {
		f.t.Errorf("unexpected TG search: %s", r.URL.Path)
	}
	var page strings.Builder
	for i, text := range []string{
		"谷雨 (2026) 第5-6集杜比视界<br/>鹏州市一著名集团公司的财务人员，在电梯井“意外”坠亡了。刑警凭借直觉和经验，认定这场意外是对其二人展开灭口的信号……",
		"心动的信号 第2季 第5集",
		"识骨寻踪 S02E05<br/>信号中断后展开调查",
		"信号2 (2026) 第5-6集杜比视界<br/>朴海英收到来自过去的无线电信号",
		"信号 (2016) S01E01",
		"信号 (2026) S02E02 " + `<a href="https://www.themoviedb.org/tv/103147">TMDB</a>`,
		"外语发布名 S02E03 " + `<a href="https://www.themoviedb.org/tv/64840">TMDB</a>`,
		"信号 S02E04 " + `<a href="https://www.themoviedb.org/movie/64840">TMDB</a>`,
	} {
		fmt.Fprintf(&page, `<div class="tgme_widget_message_wrap"><div class="tgme_widget_message_text">📺 %s<br/><a href="https://115cdn.com/s/fixture%d">链接</a></div></div>`, text, i)
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(page.String()))}, nil
}

func TestSelectedWorkFromTG(t *testing.T) {
	svc := NewService(nil, nil, nil, &http.Client{Transport: tgSearchFixture{t}})
	req := signalSearch()
	req.Sources = []string{"tg:QukanMovie"}
	res, err := svc.Search(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 8 || len(res.SourceResults) != 1 || res.SourceResults[0].Count != 8 {
		t.Fatalf("lost raw posts: %d, sources=%+v", len(res.Items), res.SourceResults)
	}
	for _, item := range res.Items {
		keep := item.InfoHash == "115:fixture3" || item.InfoHash == "115:fixture4" || item.InfoHash == "115:fixture6"
		if item.Matched != keep || item.Actionable != keep || (item.FilterReason == "") != keep || item.YearMismatch {
			t.Errorf("%s: matched=%t actionable=%t yearMismatch=%t reason=%q", item.Title, item.Matched, item.Actionable, item.YearMismatch, item.FilterReason)
		}
		if item.InfoHash == "115:fixture0" && !strings.Contains(item.Title, "展开灭口的信号") {
			t.Error("test must cover a real synopsis hit")
		}
	}
	if res.Stats.Matched != 3 || res.Stats.Filtered != 5 || res.Stats.Actionable != 3 {
		t.Errorf("wrong selected-work statistics: %+v", res.Stats)
	}

	// The raw feed workbench must still be able to find mentions and posts.
	req.MediaTitle, req.MediaAliases = "", nil
	res, err = svc.Search(t.Context(), req)
	if err != nil || res.Stats.Matched != 8 {
		t.Fatalf("raw search changed: %v", err)
	}
}

func TestSelectedWorkRSSAndIdentity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `<rss xmlns:torznab="urn:torznab"><channel>
			<item><title>谷雨.2026.S01E05</title><description>剧情简介：这是一个危险的信号</description><guid>1111111111111111111111111111111111111111</guid></item>
			<item><title>Signal.2026.S02E01.1080p</title><guid>2222222222222222222222222222222222222222</guid></item>
			<item><title>信号.S02E02</title><torznab:attr name="tmdbid" value="103147"/><guid>3333333333333333333333333333333333333333</guid></item>
			<item><title>外语发布名.S02E03</title><torznab:attr name="imdbid" value="5332206"/><guid>4444444444444444444444444444444444444444</guid></item>
			<item><title>信号.S02E04</title><torznab:attr name="imdbid" value="tt26915338"/><guid>5555555555555555555555555555555555555555</guid></item>
			<item><title>心动的信号.第二季</title><guid>6666666666666666666666666666666666666666</guid></item>
			<item><title>시그널.S02E05.2026</title><guid>7777777777777777777777777777777777777777</guid></item>
		</channel></rss>`)
	}))
	defer srv.Close()
	req := signalSearch()
	req.CustomURL = srv.URL
	svc := NewService(nil, nil, nil, srv.Client())
	res, err := svc.Search(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 7 || res.Stats.Matched != 3 || res.Stats.Actionable != 3 {
		t.Errorf("unexpected counts: %+v", res.Stats)
	}
	for _, it := range res.Items {
		want := strings.ContainsRune("247", rune(it.InfoHash[0]))
		if it.Matched != want || it.Actionable != want || (it.FilterReason == "") != want {
			t.Errorf("%s: matched=%t actionable=%t reason=%q", it.Title, it.Matched, it.Actionable, it.FilterReason)
		}
	}
}

func TestSelectedWorkTitleBoundaries(t *testing.T) {
	req := signalSearch()
	req.Query = "谷雨" // Editing the upstream query does not change the selected work.
	m := newWorkMatcher(req, &FilterSpec{TMDBKind: "tv", TMDBID: req.TMDBID}, searchTMDBMeta{originalTitle: req.OriginalTitle})
	for _, title := range []string{
		"信号", "《信号》第二季 (2026) 全集", "信号2 (2026) 第5-6集杜比视界",
		"[信号][全1季][韩版原盘 DIY国语][Signal S01 2016 1080p]",
		"【韩剧】信号S02E01", "信號.第二季", "韓劇 信號 (2016)", "시그널2 (2026)",
		"[Team] Signal.2026.S02E01", "ＳＩＧＮＡＬ．Ｓ０２", "信号 Signal S02E02",
		"信号 (2016) 【第二个信号 (2026)】", "信号 S02E01 · 发现新的线索",
	} {
		if m.match(&RawFeedItem{Title: title}) != workByTitle {
			t.Errorf("missed %q", title)
		}
	}
	for _, title := range []string{
		"谷雨", "求救信号 (2026)", "心动的信号s01-s08（部分缺失）", "心动的 信号.2026",
		"信号塔 (2026)", "信号100 (2020)", "识骨寻踪(1-12季) · 信号 (2016)",
		"Heart.Signal.S02E01", "The.Signal.2014", "Signal.One.2026", "Signals.S01E01",
		"하트시그널.2017", "谷雨.2026.S02E01 · 简介：本集出现《信号》", "无关\n信号 (2016)",
	} {
		if m.match(&RawFeedItem{Title: title, SearchText: "信号", Subtitle: "剧情简介：信号丢失"}) != workUnconfirmed {
			t.Errorf("unrelated title accepted: %q", title)
		}
	}
	if m.match(&RawFeedItem{Title: "Unknown.Name.S02E01", Subtitle: "信号 第二季 全8集"}) != workByTitle {
		t.Error("lost PT localized title")
	}
	if m.match(&RawFeedItem{Title: "信号", noTitle: true}) != workUnconfirmed {
		t.Error("a missing PanSou title must not count as a verified hit")
	}
}

func TestSelectedWorkDuplicateEvidence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<rss><channel>")
		switch r.URL.Path {
		case "/ok":
			fmt.Fprint(w, `<item><title>信号 S02E01</title><guid>1111111111111111111111111111111111111111</guid></item>
				<item><title>信号 S02E02</title><guid>2222222222222222222222222222222222222222</guid></item>`)
		case "/alias":
			fmt.Fprint(w, `<item><title>信号 S02E01</title><attr name="tmdbid" value="103147"/><guid>1111111111111111111111111111111111111111</guid></item>
				<item><title>外语标题</title><description>简介中的信号</description><guid>2222222222222222222222222222222222222222</guid></item>`)
		}
		fmt.Fprint(w, "</channel></rss>")
	}))
	defer srv.Close()
	svc := NewService(newTestStore(t), nil, nil, srv.Client())
	if err := svc.Store.PutSetting(t.Context(), "rss_external_sources", ExternalSourcesConfig{CustomFeeds: []CustomRSSFeed{
		{ID: "ok", URL: srv.URL + "/ok", Enabled: true}, {ID: "alias", URL: srv.URL + "/alias", Enabled: true},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, order := range [][]string{{"rss:ok", "rss:alias"}, {"rss:alias", "rss:ok"}} {
		req := signalSearch()
		req.Sources = order
		res, err := svc.Search(t.Context(), req)
		if err != nil || len(res.Items) != 2 || res.Stats.Matched != 1 {
			t.Fatalf("dedup error: %v %+v", err, res)
		}
		for _, it := range res.Items {
			if it.Matched != (it.InfoHash[0] == '2') || !strings.HasPrefix(it.Title, "信号") || len(it.Sources) != 2 {
				t.Fatalf("evidence depends on source order: %+v", it)
			}
		}
	}
}
