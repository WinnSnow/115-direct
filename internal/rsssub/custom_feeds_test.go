package rsssub

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func buildTestTorrent(announce string, infoDict string) ([]byte, string) {
	sum := sha1.Sum([]byte(infoDict))
	hash := hex.EncodeToString(sum[:])
	payload := fmt.Sprintf("d8:announce%d:%s4:info%se", len(announce), announce, infoDict)
	return []byte(payload), hash
}

func TestParseTorrentInfoHashSingleAndMultiFile(t *testing.T) {
	// Single-file private PT torrent
	singleInfo := "d6:lengthi19610710673e4:name10:Mutiny.mkv12:piece lengthi4194304e6:pieces20:012345678901234567897:privatei1ee"
	rawSingle, wantSingle := buildTestTorrent("https://www.pttime.org/announce.php?passkey=TOPSECRET123456", singleInfo)
	gotHash, gotSize, isPriv, err := ParseTorrentInfoHash(rawSingle)
	if err != nil {
		t.Fatalf("ParseTorrentInfoHash single failed: %v", err)
	}
	if gotHash != wantSingle || gotSize != 19610710673 || !isPriv {
		t.Fatalf("unexpected single result: hash=%s want=%s size=%d priv=%v", gotHash, wantSingle, gotSize, isPriv)
	}

	// Multi-file private PT torrent
	multiInfo := "d5:filesld6:lengthi1000e4:pathl5:a.mkveed6:lengthi2500e4:pathl5:b.srteee4:name6:Mutiny12:piece lengthi262144e6:pieces20:abcdefghijklmnopqrst7:privatei1ee"
	rawMulti, wantMulti := buildTestTorrent("https://www.pttime.org/announce.php?passkey=TOPSECRET123456", multiInfo)
	gotHash2, gotSize2, isPriv2, err := ParseTorrentInfoHash(rawMulti)
	if err != nil {
		t.Fatalf("ParseTorrentInfoHash multi failed: %v", err)
	}
	if gotHash2 != wantMulti || gotSize2 != 3500 || !isPriv2 {
		t.Fatalf("unexpected multi result: hash=%s want=%s size=%d priv=%v", gotHash2, wantMulti, gotSize2, isPriv2)
	}

	if _, _, _, err := ParseTorrentInfoHash([]byte("not a torrent")); err == nil {
		t.Fatalf("expected error on invalid torrent payload")
	}
}

func TestMaskRSSURLPreservesNonSecretParamsAndMasksPasskey(t *testing.T) {
	raw := "https://www.pttime.org/torrentrss.php?rows=50&cat401=1&linktype=dl&passkey=abcdef1234567890abcdef1234567890"
	masked, hasSecret := MaskRSSURL(raw)
	if !hasSecret {
		t.Fatalf("expected hasSecret=true")
	}
	if strings.Contains(masked, "abcdef1234567890") {
		t.Fatalf("passkey leaked in masked URL: %s", masked)
	}
	if !strings.Contains(masked, "rows=50") || !strings.Contains(masked, "cat401=1") || !strings.Contains(masked, "passkey=********") {
		t.Fatalf("unexpected masked URL: %s", masked)
	}
}

type captureOfflinePan struct {
	fakeRSSPan
	submittedURLs []string
}

func (c *captureOfflinePan) AddOfflineTasks(ctx context.Context, urls []string, saveCID string) ([]string, error) {
	c.submittedURLs = append(c.submittedURLs, urls...)
	return c.fakeRSSPan.AddOfflineTasks(ctx, urls, saveCID)
}

func TestPersistentPTTimeFeedsStripPasskeyAndResolveDeferredTorrentOnce(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	infoDict := "d6:lengthi42000000000e4:name10:Mutiny.mkv12:piece lengthi4194304e6:pieces20:111122223333444455557:privatei1ee"
	torrentBytes, expectedDeferredHash := buildTestTorrent("https://www.pttime.org/announce.php?passkey=PT_SECRET_999999", infoDict)
	directGuidHash := "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2"

	var torrentFetches int32
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rss-movies":
			if r.URL.Query().Get("passkey") != "PT_SECRET_999999" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
			fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>PTTime Movies</title>
  <item>
    <title>Mutiny.2026.2160p.UHD.BluRay.REMUX.TrueHD.Atmos-PTGroup</title>
    <link>%s/details.php?id=999&amp;passkey=PT_SECRET_999999</link>
    <description><![CDATA[怒之杀 / 叛变 2026 4K原盘中字]]></description>
    <enclosure url="%s/download.php?id=999&amp;passkey=PT_SECRET_999999" length="42000000000" type="application/x-bittorrent" />
    <guid isPermaLink="false">999</guid>
  </item>
</channel></rss>`, srvURL, srvURL)
		case "/rss-tv":
			if r.URL.Query().Get("passkey") != "PT_SECRET_888888" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
			fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>PTTime TV</title>
  <item>
    <title>Tulsa.King.S04E08.2160p.WEB-DL.H265-PTGroup</title>
    <link>%s/details.php?id=888</link>
    <description>塔尔萨之王 第四季 第8集</description>
    <enclosure url="%s/download.php?id=888&amp;passkey=PT_SECRET_888888" length="4500000000" type="application/x-bittorrent" />
    <guid isPermaLink="false">%s</guid>
  </item>
</channel></rss>`, srvURL, srvURL, directGuidHash)
		case "/download.php":
			atomic.AddInt32(&torrentFetches, 1)
			if r.URL.Query().Get("passkey") != "PT_SECRET_999999" {
				http.Error(w, "bad passkey", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/x-bittorrent")
			_, _ = w.Write(torrentBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	pan := &captureOfflinePan{}
	svc := NewService(st, pan, nil, srv.Client())

	// 1. Save 2 persistent PTTime feeds
	saved, err := svc.SaveExternalConfig(ctx, ExternalSourcesConfig{
		PanSouEnabled: false,
		TGChannels:    []string{},
		CustomFeeds: []CustomRSSFeed{
			{Name: "PTTime 电影", URL: srvURL + "/rss-movies?rows=50&passkey=PT_SECRET_999999", Enabled: true, DefaultEnabled: true, StripTrackers: true},
			{Name: "PTTime 剧集", URL: srvURL + "/rss-tv?rows=50&passkey=PT_SECRET_888888", Enabled: true, DefaultEnabled: true, StripTrackers: true},
		},
	})
	if err != nil {
		t.Fatalf("SaveExternalConfig failed: %v", err)
	}
	if len(saved.CustomFeeds) != 2 || saved.CustomFeeds[0].ID == "" || saved.CustomFeeds[1].ID == "" {
		t.Fatalf("expected 2 saved feeds with IDs, got %+v", saved.CustomFeeds)
	}
	movieFeedID := saved.CustomFeeds[0].ID
	tvFeedID := saved.CustomFeeds[1].ID

	// 2. Verify Masked() hides passkeys and re-saving masked URLs preserves real passkeys!
	masked := saved.Masked()
	if strings.Contains(masked.CustomFeeds[0].URL, "PT_SECRET_999999") || !masked.CustomFeeds[0].HasSecretURL {
		t.Fatalf("expected masked passkey, got %+v", masked.CustomFeeds[0])
	}
	masked.CustomFeeds[0].Name = "PTTime 电影 4K"
	resaved, err := svc.SaveExternalConfig(ctx, masked)
	if err != nil {
		t.Fatalf("resave masked config failed: %v", err)
	}
	if !strings.Contains(resaved.CustomFeeds[0].URL, "PT_SECRET_999999") || resaved.CustomFeeds[0].Name != "PTTime 电影 4K" {
		t.Fatalf("expected real passkey preserved on edit, got %+v", resaved.CustomFeeds[0])
	}

	// 3. Verify AllSources exposes both persistent feeds as rss:<id>
	allSrc := svc.AllSources(ctx)
	foundMovieSrc, foundTVSrc := false, false
	for _, s := range allSrc {
		if s.ID == "rss:"+movieFeedID && s.DefaultEnabled && s.Name == "PTTime 电影 4K" {
			foundMovieSrc = true
		}
		if s.ID == "rss:"+tvFeedID && s.DefaultEnabled {
			foundTVSrc = true
		}
	}
	if !foundMovieSrc || !foundTVSrc {
		t.Fatalf("persistent custom feeds missing from AllSources: %+v", allSrc)
	}

	// 4. Verify CheckCustomFeed probes XML without fetching .torrent and masks passkey
	health := svc.CheckCustomFeed(ctx, movieFeedID, masked.CustomFeeds[0].URL, true)
	if !health.OK || health.Count != 1 || health.DeferredCount != 1 || strings.Contains(health.URL, "PT_SECRET_999999") {
		t.Fatalf("unexpected CheckCustomFeed result: %+v", health)
	}
	if atomic.LoadInt32(&torrentFetches) != 0 {
		t.Fatalf("CheckCustomFeed must NOT download .torrent files, got %d fetches", atomic.LoadInt32(&torrentFetches))
	}

	// 5. Search Chinese keyword "怒之杀" against persistent PTTime movie feed (Chinese title is in <description>)
	searchRes, err := svc.Search(ctx, SearchRequest{
		Query:   "怒之杀",
		Sources: []string{"rss:" + movieFeedID},
	})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(searchRes.Items) != 1 || !searchRes.Items[0].DeferredTorrent || !strings.HasPrefix(searchRes.Items[0].InfoHash, "torrent:") {
		t.Fatalf("expected 1 deferred torrent item, got %+v", searchRes.Items)
	}
	// Ensure SearchResult JSON NEVER leaks passkey!
	rawJSON, _ := json.Marshal(searchRes)
	if strings.Contains(string(rawJSON), "PT_SECRET_999999") {
		t.Fatalf("SearchResult JSON leaked passkey: %s", string(rawJSON))
	}
	if atomic.LoadInt32(&torrentFetches) != 0 {
		t.Fatalf("Search must NOT download .torrent files, got %d fetches", atomic.LoadInt32(&torrentFetches))
	}

	// 6. Verify NexusPHP bare 40-hex <guid> in TV feed resolves directly with 0 .torrent downloads
	tvSearch, err := svc.Search(ctx, SearchRequest{
		Query:   "塔尔萨之王",
		Sources: []string{"rss:" + tvFeedID},
	})
	if err != nil || len(tvSearch.Items) != 1 {
		t.Fatalf("TV search failed: %+v err=%v", tvSearch, err)
	}
	if tvSearch.Items[0].InfoHash != directGuidHash || tvSearch.Items[0].DeferredTorrent || strings.Contains(tvSearch.Items[0].Magnet, "tr=") {
		t.Fatalf("expected direct pure hash magnet from <guid>, got %+v", tvSearch.Items[0])
	}

	// 7. Create an empty-query full-feed persistent subscription for PTTime Movie feed and download_all!
	sub, sum, err := svc.CreateSubscription(ctx, CreateSubscriptionRequest{
		Query:     "",
		Sources:   []string{"rss:" + movieFeedID},
		TargetCID: "inbox",
		SeedMode:  "download_all",
	})
	if err != nil {
		t.Fatalf("CreateSubscription with empty query + persistent RSS failed: %v", err)
	}
	if sub.Name != "PTTime 电影 4K" || sum.Submitted != 1 {
		t.Fatalf("unexpected sub/sum: sub=%+v sum=%+v", sub, sum)
	}
	if atomic.LoadInt32(&torrentFetches) != 1 {
		t.Fatalf("expected exactly 1 on-demand .torrent fetch, got %d", atomic.LoadInt32(&torrentFetches))
	}
	if len(pan.submittedURLs) != 1 {
		t.Fatalf("expected 1 offline submission, got %+v", pan.submittedURLs)
	}
	submitted := pan.submittedURLs[0]
	if !strings.HasPrefix(submitted, "magnet:?xt=urn:btih:"+expectedDeferredHash) ||
		strings.Contains(submitted, "PT_SECRET") || strings.Contains(submitted, "tr=") || strings.Contains(submitted, "announce") {
		t.Fatalf("submitted magnet must be pure trackerless/passkey-free infoHash, got: %q", submitted)
	}

	// 8. Second CheckSubscription run MUST reuse cached deferred->infoHash mapping with 0 new .torrent fetches!
	check2, err := svc.CheckSubscription(ctx, sub.ID)
	if err != nil {
		t.Fatalf("second CheckSubscription failed: %v", err)
	}
	if check2.Submitted != 0 {
		t.Fatalf("expected duplicate skipped on second run, got %+v", check2)
	}
	if atomic.LoadInt32(&torrentFetches) != 1 {
		t.Fatalf("expected 0 extra .torrent fetches on repeat check, got total %d", atomic.LoadInt32(&torrentFetches))
	}

	// 9. Even AFTER a restart (new Service instance) when rss_torrent_hashes already cached the 40-hex hash,
	// searching again and submitting to qB MUST upload full .torrent bytes (with private tracker), NEVER a trackerless magnet!
	qbMock := &mockQBSubmitter{}
	svc2 := NewService(st, pan, nil, srv.Client())
	svc2.QB = qbMock
	searchAfterRestart, err := svc2.Search(ctx, SearchRequest{
		Query:   "怒之杀",
		Sources: []string{"rss:" + movieFeedID},
	})
	if err != nil || len(searchAfterRestart.Items) != 1 {
		t.Fatalf("searchAfterRestart failed: %+v %v", searchAfterRestart, err)
	}
	if searchAfterRestart.Items[0].InfoHash != expectedDeferredHash {
		t.Fatalf("expected cached 40-hex hash after restart, got %+v", searchAfterRestart.Items[0])
	}
	if _, err := svc2.SubmitDirectQB(ctx, DirectOfflineRequest{
		Items: []DirectOfflineItem{{
			Title:    searchAfterRestart.Items[0].Title,
			InfoHash: searchAfterRestart.Items[0].InfoHash,
			Magnet:   searchAfterRestart.Items[0].Magnet,
			Source:   "rss:" + movieFeedID,
		}},
	}); err != nil {
		t.Fatalf("SubmitDirectQB after cached hash failed: %v", err)
	}
	if qbMock.torrentCalls != 1 || qbMock.magnetCalls != 0 {
		t.Fatalf("expected 1 SubmitTorrentBytes and 0 SubmitMagnet, got torrent=%d magnet=%d", qbMock.torrentCalls, qbMock.magnetCalls)
	}
}

type mockQBSubmitter struct {
	magnetCalls  int
	torrentCalls int
}

func (m *mockQBSubmitter) IsEnabled(context.Context) bool           { return true }
func (m *mockQBSubmitter) FallbackPolicy(context.Context) (bool, int) { return true, 3 }
func (m *mockQBSubmitter) SubmitMagnet(_ context.Context, title, _, infoHash, _, _, _ string) (*store.QBTask, error) {
	m.magnetCalls++
	return &store.QBTask{Hash: infoHash, Title: title, Tag: "115-direct"}, nil
}
func (m *mockQBSubmitter) SubmitTorrentBytes(_ context.Context, title, _ string, _ []byte, infoHash string, _ int64, _, _, _ string) (*store.QBTask, error) {
	m.torrentCalls++
	return &store.QBTask{Hash: infoHash, Title: title, Tag: "115-direct"}, nil
}

func TestCustomFeedCachePrevents429AndFallsBackToStale(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&hits, 1)
		if r.URL.Path == "/always429" {
			w.Header().Set("Retry-After", "60")
			http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
			return
		}
		if n > 1 {
			http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Audiences</title>
<item><title>Mutiny.2026.2160p.WEB-DL-Test</title><guid isPermaLink="false">a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2</guid></item>
</channel></rss>`)
	}))
	defer srv.Close()

	svc := NewService(st, nil, nil, srv.Client())
	u := srv.URL + "/rss?rsskey=SECRET_KEY_123456"

	// 1. First test hits upstream once (200 OK).
	h1 := svc.CheckCustomFeed(ctx, "", u, true)
	if !h1.OK || h1.Count != 1 || atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("first check failed: %+v hits=%d", h1, atomic.LoadInt32(&hits))
	}
	// 2. Immediate second check MUST reuse 3m cache with 0 extra upstream hits!
	h2 := svc.CheckCustomFeed(ctx, "", u, true)
	if !h2.OK || h2.Count != 1 || atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("second check should use cache: %+v hits=%d", h2, atomic.LoadInt32(&hits))
	}
	// 3. Cold 429 returns friendly Chinese rate-limit message without leaking rsskey.
	h429 := svc.CheckCustomFeed(ctx, "", srv.URL+"/always429?rsskey=SECRET_KEY_123456", true)
	if h429.OK || !strings.Contains(h429.Error, "429") || !strings.Contains(h429.Error, "60") || strings.Contains(h429.URL, "SECRET_KEY_123456") {
		t.Fatalf("unexpected 429 error response: %+v", h429)
	}
}

type fakeBilingualTMDB struct{}

func (fakeBilingualTMDB) Search(context.Context, string) ([]tmdb.Candidate, error) { return nil, nil }
func (fakeBilingualTMDB) Details(_ context.Context, kind string, id int64) (*tmdb.Details, error) {
	return &tmdb.Details{Kind: kind, ID: id, Title: "塔尔萨之王", OriginalTitle: "Tulsa King", IMDbID: "tt16358384"}, nil
}
func (fakeBilingualTMDB) Season(context.Context, int64, int) (*tmdb.SeasonDetails, error) {
	return nil, nil
}
func (fakeBilingualTMDB) DiscoverList(context.Context, string, int) ([]tmdb.Candidate, error) {
	return nil, nil
}

func TestJackettTorznabAttributesAndTMDBBilingualSearch(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	epHash := "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
	var seenQueries []string
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		seenQueries = append(seenQueries, q)
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		if strings.EqualFold(q, "Tulsa King") {
			fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><title>AggregateSearch</title>
  <item>
    <title>Tulsa.King.S04E09.2160p.PMTP.WEB-DL.DDP5.1.Atmos.H.265-NTb</title>
    <size>4600000000</size>
    <enclosure url="%s/dl/audiences/?jackett_apikey=JACKETT_SECRET&amp;file=ep9" length="4600000000" type="application/x-bittorrent" />
    <torznab:attr name="infohash" value="%s" />
    <torznab:attr name="seeders" value="42" />
  </item>
</channel></rss>`, srvURL, epHash)
			return
		}
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>AggregateSearch</title></channel></rss>`)
	}))
	defer srv.Close()
	srvURL = srv.URL

	svc := NewService(st, nil, nil, srv.Client())
	svc.TMDB = fakeBilingualTMDB{}
	saved, err := svc.SaveExternalConfig(ctx, ExternalSourcesConfig{
		PanSouEnabled: false,
		TGChannels:    []string{},
		CustomFeeds: []CustomRSSFeed{{
			Name:           "Jackett 全站搜索",
			URL:            srvURL + "/api/v2.0/indexers/all/results/torznab/api?apikey=JACKETT_SECRET&t=search&q={query}",
			Enabled:        true,
			DefaultEnabled: true,
			StripTrackers:  true,
		}},
	})
	if err != nil {
		t.Fatalf("SaveExternalConfig failed: %v", err)
	}
	res, err := svc.Search(ctx, SearchRequest{
		Query:    "塔尔萨之王",
		Sources:  []string{"rss:" + saved.CustomFeeds[0].ID},
		TMDBKind: "tv",
		TMDBID:   153312,
	})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(res.Items) != 1 || res.Items[0].InfoHash != epHash || res.Items[0].SizeBytes != 4600000000 || res.Items[0].DeferredTorrent {
		t.Fatalf("expected Torznab infohash item matched via TMDB OriginalTitle, got %+v (queries=%v)", res.Items, seenQueries)
	}
	rawJSON, _ := json.Marshal(res)
	if strings.Contains(string(rawJSON), "JACKETT_SECRET") {
		t.Fatalf("Jackett apikey leaked in search response")
	}
}
