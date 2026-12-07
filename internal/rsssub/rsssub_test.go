package rsssub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func TestCanonicalInfoHashAndMagnetNormalization(t *testing.T) {
	// DMHY base32 and Mikan/Nyaa hex represent the exact same 20-byte SHA1 hash.
	base32Hash := "PMB47FXHVRGVWLZ5ZVZLWNDKTQK4YZ2W"
	hexHash := "7b03cf96e7ac4d5b2f3dcd72bb346a9c15cc6756"

	if got := CanonicalInfoHash(base32Hash); got != hexHash {
		t.Fatalf("base32 decode mismatch: got %q want %q", got, hexHash)
	}
	if got := CanonicalInfoHash("7B03CF96E7AC4D5B2F3DCD72BB346A9C15CC6756"); got != hexHash {
		t.Fatalf("hex normalize mismatch: got %q want %q", got, hexHash)
	}

	mag, h := ExtractMagnetAndHash("沧元图 37", "", "magnet:?xt=urn:btih:"+base32Hash+"&tr=http://tracker")
	if h != hexHash {
		t.Fatalf("expected canonical hex %q, got %q", hexHash, h)
	}
	if mag != "magnet:?xt=urn:btih:"+hexHash+"&tr=http://tracker" {
		t.Fatalf("expected normalized hex magnet, got %q", mag)
	}

	mag2, h2 := ExtractMagnetAndHash("沧元图 37", "", "https://mikanani.me/Download/20261204/"+hexHash+".torrent")
	if h2 != hexHash || mag2 == "" {
		t.Fatalf("expected Mikan torrent hash extraction, got hash=%q mag=%q", h2, mag2)
	}
}

func TestParseReleaseAcrossRealWorldTitles(t *testing.T) {
	cases := []struct {
		name         string
		title        string
		defSeason    int
		offset       int
		wantGroup    string
		wantSeason   int
		wantEp       int
		wantEpEnd    int
		wantHasEp    bool
		wantBatch    bool
		wantRes      int
	}{
		{
			name:       "GM-Team 4K single episode",
			title:      "[GM-Team][国漫][沧元图 第3季][The Demon Hunter Ⅲ][2026][37][GB][4K HEVC 10Bit]",
			wantGroup:  "GM-Team",
			wantSeason: 3,
			wantEp:     37,
			wantEpEnd:  37,
			wantHasEp:  true,
			wantBatch:  false,
			wantRes:    2160,
		},
		{
			name:       "GM-Team double episode drop",
			title:      "[GM-Team][国漫][沧元图 第3季][The Demon Hunter Ⅲ][2026][35-36][GB][4K HEVC 10Bit]",
			wantGroup:  "GM-Team",
			wantSeason: 3,
			wantEp:     35,
			wantEpEnd:  36,
			wantHasEp:  true,
			wantBatch:  false,
			wantRes:    2160,
		},
		{
			name:       "Full season batch pack",
			title:      "[GM-Team][国漫][沧元图 第3季][2026][01-26][GB][4K HEVC 10Bit]",
			wantGroup:  "GM-Team",
			wantSeason: 3,
			wantEp:     1,
			wantEpEnd:  26,
			wantHasEp:  true,
			wantBatch:  true,
			wantRes:    2160,
		},
		{
			name:       "Chinese bracket fansub + Chinese season",
			title:      "【今晚月色真美】[青之箱 第二季 / Ao no Hako Season 2][09][WebRip][1080P]",
			wantGroup:  "今晚月色真美",
			wantSeason: 2,
			wantEp:     9,
			wantEpEnd:  9,
			wantHasEp:  true,
			wantBatch:  false,
			wantRes:    1080,
		},
		{
			name:       "SubsPlease anime with CRC32",
			title:      "[SubsPlease] Kanata kara - 10 (1080p) [07E28776].mkv",
			wantGroup:  "SubsPlease",
			wantSeason: 1,
			wantEp:     10,
			wantEpEnd:  10,
			wantHasEp:  true,
			wantBatch:  false,
			wantRes:    1080,
		},
		{
			name:       "Western TV SxxExx",
			title:      "Tulsa.King.S04E02.2160p.WEB-DL.HDR.H.265-Master5",
			wantGroup:  "Master5",
			wantSeason: 4,
			wantEp:     2,
			wantEpEnd:  2,
			wantHasEp:  true,
			wantBatch:  false,
			wantRes:    2160,
		},
		{
			name:       "Chinese explicit 第182集",
			title:      "【更多高清影视请访问 www.9BT0.com】斗罗大陆Ⅱ绝世唐门.年番1[第182集][国语音轨+中文字幕].Dou.Luo.Da.Lu.S02.2023.2160p.WEB-DL",
			wantGroup:  "",
			wantSeason: 2,
			wantEp:     182,
			wantEpEnd:  182,
			wantHasEp:  true,
			wantBatch:  false,
			wantRes:    2160,
		},
		{
			name:       "Movie should not misparse year or resolution as episode",
			title:      "Spa Weekend (2026) [2160p] [WEBRip] [x265] [10bit] [5.1]",
			wantGroup:  "",
			wantSeason: 0,
			wantEp:     0,
			wantEpEnd:  0,
			wantHasEp:  false,
			wantBatch:  false,
			wantRes:    2160,
		},
		{
			name:       "CJK title directly attached to episode number",
			title:      "沧元图105.2160p",
			wantGroup:  "",
			wantSeason: 1,
			wantEp:     105,
			wantEpEnd:  105,
			wantHasEp:  true,
			wantBatch:  false,
			wantRes:    2160,
		},
		{
			name:       "CJK title directly attached to episode range",
			title:      "沧元图101-102.2160p",
			wantGroup:  "",
			wantSeason: 1,
			wantEp:     101,
			wantEpEnd:  102,
			wantHasEp:  true,
			wantBatch:  false,
			wantRes:    2160,
		},
		{
			name:       "Bare Chinese 101集 without 第 prefix",
			title:      "❣️【91成人极速版 638922.xyz】❣️ 沧元图  101集1080p",
			wantGroup:  "",
			wantSeason: 1,
			wantEp:     101,
			wantEpEnd:  101,
			wantHasEp:  true,
			wantBatch:  false,
			wantRes:    1080,
		},
		{
			name:       "Unicode en-dash S01E67–S01E69",
			title:      "[Shridhuu][4K] Prelude of The Demon Hunter - S01E67–S01E69",
			wantGroup:  "Shridhuu",
			wantSeason: 1,
			wantEp:     67,
			wantEpEnd:  69,
			wantHasEp:  true,
			wantBatch:  false,
			wantRes:    2160,
		},
		{
			name:       "Ongoing batch 更至23集",
			title:      "沧元图 1080P 更至23集 持续更新",
			wantGroup:  "",
			wantSeason: 1,
			wantEp:     1,
			wantEpEnd:  23,
			wantHasEp:  true,
			wantBatch:  true,
			wantRes:    1080,
		},
		{
			name:       "OST FLAC audio pack excluded as non-video",
			title:      "The Demon Hunter (沧元图) Season 2 OST [FLAC]",
			wantGroup:  "",
			wantSeason: 2,
			wantEp:     0,
			wantEpEnd:  0,
			wantHasEp:  false,
			wantBatch:  true,
			wantRes:    0,
		},
		{
			name:       "Bracket 01-03 Fin pack",
			title:      "[GM-Team][国漫][沧元图 东宁府的夏天][The Demon Hunter SP2][2026][01-03 Fin][GB][4K HEVC 10Bit]",
			wantGroup:  "GM-Team",
			wantSeason: 1,
			wantEp:     1,
			wantEpEnd:  3,
			wantHasEp:  true,
			wantBatch:  true,
			wantRes:    2160,
		},
		{
			name:       "Default season fallback and episode offset",
			title:      "[GM-Team][国漫][凡人修仙传][2026][27][AVC][GB][1080P]",
			defSeason:  4,
			offset:     100,
			wantGroup:  "GM-Team",
			wantSeason: 4,
			wantEp:     127,
			wantEpEnd:  127,
			wantHasEp:  true,
			wantBatch:  false,
			wantRes:    1080,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseRelease(tc.title, tc.defSeason, tc.offset)
			if got.Group != tc.wantGroup || got.Season != tc.wantSeason || got.Episode != tc.wantEp ||
				got.EpisodeEnd != tc.wantEpEnd || got.HasEpisode != tc.wantHasEp || got.IsBatch != tc.wantBatch ||
				got.Quality.Resolution != tc.wantRes {
				t.Fatalf("ParseRelease(%q) = %+v, want group=%q S%02dE%02d-%02d hasEp=%v batch=%v res=%d",
					tc.title, got, tc.wantGroup, tc.wantSeason, tc.wantEp, tc.wantEpEnd, tc.wantHasEp, tc.wantBatch, tc.wantRes)
			}
		})
	}
}

type fakeRSSPan struct {
	pan115.Provider
	mkdirSeq     int
	dirs         map[string][]pan115.Entry
	addedMagnets []string
	addedCIDs    []string
	offlineTasks []pan115.OfflineTask
}

func (f *fakeRSSPan) Mkdir(_ context.Context, parentID, name string) (string, error) {
	f.mkdirSeq++
	id := "stage-" + name[:4] + "-" + string(rune('0'+f.mkdirSeq))
	if f.dirs == nil {
		f.dirs = map[string][]pan115.Entry{}
	}
	f.dirs[id] = []pan115.Entry{}
	return id, nil
}

func (f *fakeRSSPan) List(_ context.Context, cid string) ([]pan115.Entry, error) {
	return f.dirs[cid], nil
}

func (f *fakeRSSPan) Delete(_ context.Context, _ ...string) error { return nil }

func (f *fakeRSSPan) ListOfflineTasks(_ context.Context, _ int64) (*pan115.OfflineListResult, error) {
	return &pan115.OfflineListResult{Tasks: f.offlineTasks, Page: 1, PageCount: 1, Total: int64(len(f.offlineTasks))}, nil
}

func (f *fakeRSSPan) AddOfflineTasks(_ context.Context, uris []string, targetCID string) ([]string, error) {
	f.addedMagnets = append(f.addedMagnets, uris...)
	f.addedCIDs = append(f.addedCIDs, targetCID)
	return []string{"ok"}, nil
}

func (f *fakeRSSPan) DeleteOfflineTasks(_ context.Context, _ []string, _ bool) error { return nil }
func (f *fakeRSSPan) ClearOfflineTasks(_ context.Context, _ int64) error            { return nil }

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	v, err := secure.LoadOrCreate(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "test.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestSearchLibraryAwarenessFilterAndOfflineWatcher(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	// Seed existing library: S03E36 at 1080p, S03E35 at 4K.
	_ = st.PutLink(ctx, store.MediaLink{
		RemoteID: "r35", Kind: "tv", TMDBID: 229901, Season: 3, Episode: 35, EpisodeEnd: 35,
		Quality: store.Quality{Resolution: 2160, Codec: "HEVC"}, OutputPath: "/strm/ep35.strm",
	})
	_ = st.PutLink(ctx, store.MediaLink{
		RemoteID: "r36", Kind: "tv", TMDBID: 229901, Season: 3, Episode: 36, EpisodeEnd: 36,
		Quality: store.Quality{Resolution: 1080, Codec: "AVC"}, OutputPath: "/strm/ep36.strm",
	})

	const (
		h37 = "7b03cf96e7ac4d5b2f3dcd72bb346a9c15cc6756"
		h36 = "1111111111111111111111111111111111111111"
		h35 = "2222222222222222222222222222222222222222"
		hB  = "3333333333333333333333333333333333333333"
	)
	rssXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Test</title>
  <item>
    <title>[GM-Team][国漫][沧元图 第3季][2026][37][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:` + h37 + `" type="application/x-bittorrent" />
    <pubDate>Fri, 04 Dec 2026 15:17:00 +0000</pubDate>
  </item>
  <item>
    <title>[GM-Team][国漫][沧元图 第3季][2026][36][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:` + h36 + `" type="application/x-bittorrent" />
    <pubDate>Mon, 30 Nov 2026 15:17:00 +0000</pubDate>
  </item>
  <item>
    <title>[GM-Team][国漫][沧元图 第3季][2026][35][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:` + h35 + `" type="application/x-bittorrent" />
    <pubDate>Fri, 27 Nov 2026 15:17:00 +0000</pubDate>
  </item>
  <item>
    <title>[GM-Team][国漫][沧元图 第3季][2026][01-26][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:` + hB + `" type="application/x-bittorrent" />
    <pubDate>Fri, 01 Nov 2026 15:17:00 +0000</pubDate>
  </item>
</channel></rss>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(rssXML))
	}))
	defer srv.Close()

	pan := &fakeRSSPan{}
	jobs := organize.NewService(st, pan, nil, []byte("secret-key-32-bytes-long-testing"), organize.DirectoryConfig{InboxCID: "inbox-1", LibraryCID: "lib-1"})
	svc := NewService(st, pan, jobs, srv.Client())

	// 1. Search with AllowUpgrade=true, ExcludeBatch=true, SkipInLibrary=true
	res, err := svc.Search(ctx, SearchRequest{
		Query:         "沧元图",
		CustomURL:     srv.URL,
		Groups:        []string{"GM-Team"},
		MinResolution: 2160,
		ExcludeBatch:  true,
		TMDBKind:      "tv",
		TMDBID:        229901,
		Season:        3,
		SkipInLibrary: true,
		AllowUpgrade:  true,
	})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if res.Stats.Total != 4 || res.Stats.Matched != 3 || res.Stats.Filtered != 1 {
		t.Fatalf("unexpected search stats: %+v", res.Stats)
	}
	statusByHash := map[string]SearchItem{}
	for _, it := range res.Items {
		statusByHash[it.InfoHash] = it
	}
	if statusByHash[h37].LibraryStatus != "new" || !statusByHash[h37].Actionable {
		t.Fatalf("ep37 should be new & actionable: %+v", statusByHash[h37])
	}
	if statusByHash[h36].LibraryStatus != "upgrade" || !statusByHash[h36].Actionable {
		t.Fatalf("ep36 (1080p->4K) should be upgrade & actionable: %+v", statusByHash[h36])
	}
	if statusByHash[h35].LibraryStatus != "in_library" || statusByHash[h35].Actionable {
		t.Fatalf("ep35 (4K==4K) should be in_library & not actionable: %+v", statusByHash[h35])
	}
	if statusByHash[hB].Matched {
		t.Fatalf("batch 01-26 should be filtered out: %+v", statusByHash[hB])
	}

	// 2. Create subscription with seed_mode=download_latest (LatestCount=1 => only ep37 offline, rest skipped)
	sub, sum, err := svc.CreateSubscription(ctx, CreateSubscriptionRequest{
		Name:          "沧元图 S03 4K",
		Query:         "沧元图",
		CustomURL:     srv.URL,
		Groups:        []string{"GM-Team"},
		MinResolution: 2160,
		TMDBKind:      "tv",
		TMDBID:        229901,
		Season:        3,
		AllowUpgrade:  false,
		SeedMode:      "download_latest",
		LatestCount:   1,
	})
	if err != nil {
		t.Fatalf("CreateSubscription failed: %v", err)
	}
	if sum.Submitted != 1 || len(pan.addedMagnets) != 1 {
		t.Fatalf("expected 1 offline submitted, got sum=%+v added=%v", sum, pan.addedMagnets)
	}
	stageCID := pan.addedCIDs[0]

	// 3. Simulate 115 offline still downloading -> SyncOfflineTasks should NOT enqueue organize yet.
	pan.offlineTasks = []pan115.OfflineTask{{InfoHash: h37, Status: 1, Percent: 50}}
	sync1, err := svc.SyncOfflineTasks(ctx)
	if err != nil || sync1.QueuedJobs != 0 {
		t.Fatalf("should not queue job while downloading: sync=%+v err=%v", sync1, err)
	}

	// 4. Simulate 115 offline completed (status=2) and file present in stageCID -> queues TransferJob + hint!
	pan.offlineTasks = []pan115.OfflineTask{{InfoHash: h37, Status: 2, Percent: 100}}
	pan.dirs[stageCID] = []pan115.Entry{{ID: "vid-37", Name: "[GM-Team][国漫][沧元图 第3季][2026][37][GB][4K HEVC 10Bit].mp4", Size: 1024}}
	sync2, err := svc.SyncOfflineTasks(ctx)
	if err != nil || sync2.QueuedJobs != 1 {
		t.Fatalf("expected 1 queued organize job on offline completion: sync=%+v err=%v", sync2, err)
	}

	items, err := st.ListRSSItemsBySubscription(ctx, sub.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	var ep37Item *store.RSSItem
	for i := range items {
		if items[i].InfoHash == h37 {
			ep37Item = &items[i]
			break
		}
	}
	if ep37Item == nil || ep37Item.Status != "organizing" || ep37Item.JobID == "" {
		t.Fatalf("expected ep37 item to be organizing with JobID, got %+v", ep37Item)
	}
	job, err := st.GetJob(ctx, ep37Item.JobID)
	if err != nil || job.Source != "rss" || job.TMDBID != 229901 || job.StageCID != stageCID {
		t.Fatalf("unexpected transfer job: %+v err=%v", job, err)
	}
	var hint struct {
		Season  int `json:"season"`
		Episode int `json:"episode"`
	}
	if err := st.GetSetting(ctx, "rss_job_hint:"+job.ID, &hint); err != nil || hint.Season != 3 || hint.Episode != 37 {
		t.Fatalf("expected rss_job_hint S03E37, got %+v err=%v", hint, err)
	}

	// 5. Simulate job completion -> SyncOfflineTasks transitions rss_item to "organized".
	job.Status = "completed"
	job.UpdatedAt = time.Now().UTC()
	_ = st.UpdateJob(ctx, job)
	sync3, err := svc.SyncOfflineTasks(ctx)
	if err != nil || sync3.Organized != 1 {
		t.Fatalf("expected 1 organized transition, got %+v err=%v", sync3, err)
	}
}

func TestMultiSeasonToMergedTMDBSeasonMapping(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	// Simulate TMDB 229192 (沧元图): TMDB puts all episodes in Season 1 up to S01E106.
	_ = st.PutLink(ctx, store.MediaLink{
		RemoteID: "r106", Kind: "tv", TMDBID: 229192, Season: 1, Episode: 106, EpisodeEnd: 106,
		Quality: store.Quality{Resolution: 2160, Codec: "HEVC"}, OutputPath: "/strm/S01E106.strm",
	})

	const (
		hS3E38 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		hS3E37 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		hS2E26 = "cccccccccccccccccccccccccccccccccccccccc"
	)
	rssXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Donghua</title>
  <item>
    <title>[GM-Team][国漫][沧元图 第3季][The Demon Hunter Ⅲ][2026][38][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:` + hS3E38 + `" type="application/x-bittorrent" />
  </item>
  <item>
    <title>[GM-Team][国漫][沧元图 第3季][The Demon Hunter Ⅲ][2026][37][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:` + hS3E37 + `" type="application/x-bittorrent" />
  </item>
  <item>
    <title>[GM-Team][国漫][沧元图 第2季][2025][26][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:` + hS2E26 + `" type="application/x-bittorrent" />
  </item>
</channel></rss>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(rssXML))
	}))
	defer srv.Close()

	svc := NewService(st, nil, nil, srv.Client())
	res, err := svc.Search(ctx, SearchRequest{
		Query:         "沧元图",
		CustomURL:     srv.URL,
		Groups:        []string{"GM-Team"},
		MinResolution: 2160,
		ExcludeBatch:  true,
		TMDBKind:      "tv",
		TMDBID:        229192,
		SourceSeason:  3,  // only keep 第3季
		Season:        1,  // map to TMDB Season 1
		EpisodeOffset: 69, // 37 + 69 = 106, 38 + 69 = 107
		SkipInLibrary: true,
	})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	byHash := map[string]SearchItem{}
	for _, it := range res.Items {
		byHash[it.InfoHash] = it
	}
	if byHash[hS2E26].Matched {
		t.Fatalf("S2 should be filtered out by SourceSeason=3: %+v", byHash[hS2E26])
	}
	ep37 := byHash[hS3E37]
	if !ep37.Matched || !ep37.Parsed.Mapped || ep37.Parsed.RawSeason != 3 || ep37.Parsed.Season != 1 || ep37.Parsed.Episode != 106 || ep37.LibraryStatus != "in_library" {
		t.Fatalf("S3E37 should map to S01E106 and match in_library: %+v", ep37)
	}
	ep38 := byHash[hS3E38]
	if !ep38.Matched || !ep38.Parsed.Mapped || ep38.Parsed.Season != 1 || ep38.Parsed.Episode != 107 || ep38.LibraryStatus != "new" || !ep38.Actionable {
		t.Fatalf("S3E38 should map to S01E107 and be actionable new: %+v", ep38)
	}
}

type fakeTMDBClient struct {
	search  map[string][]tmdb.Candidate
	details map[int64]*tmdb.Details
	seasons map[string]*tmdb.SeasonDetails
}

func (f *fakeTMDBClient) Search(_ context.Context, query string) ([]tmdb.Candidate, error) {
	return f.search[query], nil
}

func (f *fakeTMDBClient) Details(_ context.Context, _ string, id int64) (*tmdb.Details, error) {
	return f.details[id], nil
}

func (f *fakeTMDBClient) Season(_ context.Context, id int64, number int) (*tmdb.SeasonDetails, error) {
	return f.seasons[string(rune('0'+number))], nil
}

func TestAutoAlignTMDBAirDateConsensus(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	// Existing local library already has S01E106.
	_ = st.PutLink(ctx, store.MediaLink{
		RemoteID: "r106", Kind: "tv", TMDBID: 229192, Season: 1, Episode: 106, EpisodeEnd: 106,
		Quality: store.Quality{Resolution: 2160, Codec: "HEVC"}, OutputPath: "/strm/S01E106.strm",
	})

	const (
		h38 = "1000000000000000000000000000000000000001"
		h37 = "1000000000000000000000000000000000000002"
		h36 = "1000000000000000000000000000000000000003"
		h34 = "1000000000000000000000000000000000000004"
	)
	// Note: ep38 is brand new (air_date not even in TMDB yet!), while ep37/35-36/31-34 establish unanimous offset +69.
	rssXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>AutoAlign</title>
  <item>
    <title>[GM-Team][国漫][沧元图 第3季][2026][38][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:` + h38 + `" type="application/x-bittorrent" />
    <pubDate>Fri, 11 Dec 2026 15:17:00 +0000</pubDate>
  </item>
  <item>
    <title>[GM-Team][国漫][沧元图 第3季][2026][37][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:` + h37 + `" type="application/x-bittorrent" />
    <pubDate>Fri, 04 Dec 2026 15:17:00 +0000</pubDate>
  </item>
  <item>
    <title>[GM-Team][国漫][沧元图 第3季][2026][35-36][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:` + h36 + `" type="application/x-bittorrent" />
    <pubDate>Mon, 30 Nov 2026 15:17:00 +0000</pubDate>
  </item>
  <item>
    <title>[GM-Team][国漫][沧元图 第3季][2026][31-34][GB][4K HEVC 10Bit]</title>
    <enclosure url="magnet:?xt=urn:btih:` + h34 + `" type="application/x-bittorrent" />
    <pubDate>Mon, 16 Nov 2026 15:17:00 +0000</pubDate>
  </item>
</channel></rss>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(rssXML))
	}))
	defer srv.Close()

	fakeTMDB := &fakeTMDBClient{
		search: map[string][]tmdb.Candidate{
			"沧元图": {{Kind: "tv", ID: 229192, Title: "沧元图", Year: 2023}},
		},
		details: map[int64]*tmdb.Details{
			229192: {
				Kind: "tv", ID: 229192, Title: "沧元图",
				Seasons: []tmdb.SeasonSummary{{Number: 1, EpisodeCount: 106}},
			},
			999999: {
				Kind: "tv", ID: 999999, Title: "正常三季剧",
				Seasons: []tmdb.SeasonSummary{{Number: 1}, {Number: 2}, {Number: 3}},
			},
		},
		seasons: map[string]*tmdb.SeasonDetails{
			"1": {
				Number: 1,
				Episodes: []tmdb.EpisodeDetails{
					{Number: 103, Date: "2026-11-15"},
					{Number: 104, Date: "2026-11-22"},
					{Number: 105, Date: "2026-11-29"},
					{Number: 106, Date: "2026-12-05"}, // SVIP rip dropped 1 day early on Dec 4!
				},
			},
		},
	}

	svc := NewService(st, nil, nil, srv.Client())
	svc.TMDB = fakeTMDB

	// Zero manual Season/Offset configured -> should auto-align S03 -> TMDB S01 (+69)!
	res, err := svc.Search(ctx, SearchRequest{
		Query:         "沧元图",
		CustomURL:     srv.URL,
		TMDBKind:      "tv",
		TMDBID:        229192,
		SkipInLibrary: true,
	})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(res.AutoAlign) != 1 || res.AutoAlign[0].SourceSeason != 3 || res.AutoAlign[0].TargetSeason != 1 || res.AutoAlign[0].EpisodeOffset != 69 {
		t.Fatalf("expected auto-align S03->S01 (+69), got %+v", res.AutoAlign)
	}
	byHash := map[string]SearchItem{}
	for _, it := range res.Items {
		byHash[it.InfoHash] = it
	}
	if byHash[h37].Parsed.EpisodeLabel != "S01E106" || byHash[h37].LibraryStatus != "in_library" {
		t.Fatalf("ep37 should auto-map to S01E106 and hit in_library: %+v", byHash[h37])
	}
	if byHash[h38].Parsed.EpisodeLabel != "S01E107" || byHash[h38].LibraryStatus != "new" || !byHash[h38].Actionable {
		t.Fatalf("ep38 should auto-map to S01E107 even before TMDB lists ep107 air_date: %+v", byHash[h38])
	}

	// AutoMatchTMDB=true with TMDBID=0 should auto-bind 229192 and run air-date alignment in 1 call!
	resAuto, err := svc.Search(ctx, SearchRequest{
		Query:         "沧元图",
		CustomURL:     srv.URL,
		TMDBKind:      "",
		AutoMatchTMDB: true,
		SkipInLibrary: true,
	})
	if err != nil {
		t.Fatalf("auto-match search failed: %v", err)
	}
	if resAuto.MatchedTMDB == nil || resAuto.MatchedTMDB.ID != 229192 || len(resAuto.AutoAlign) != 1 || resAuto.AutoAlign[0].EpisodeOffset != 69 {
		t.Fatalf("expected auto-match 229192 + auto-align +69, got matched=%+v align=%+v", resAuto.MatchedTMDB, resAuto.AutoAlign)
	}

	// Movie auto-match + movie library dedupe & upgrade detection
	_ = st.PutLink(ctx, store.MediaLink{
		RemoteID: "m-nezha", Kind: "movie", TMDBID: 980477,
		Quality: store.Quality{Resolution: 1080, Codec: "AVC"}, OutputPath: "/strm/nezha.strm",
	})
	movieFeed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Movies</title>
  <item>
    <title>哪吒之魔童闹海.Ne.Zha.2.2025.2160p.WEB-DL.DV.H.265</title>
    <link>magnet:?xt=urn:btih:cd2e9130c9d608717904bfa9a15e1b22b3134e00</link>
  </item>
  <item>
    <title>哪吒之魔童闹海.Ne.Zha.2.2025.1080p.WEB-DL.H.264</title>
    <link>magnet:?xt=urn:btih:cd2e9130c9d608717904bfa9a15e1b22b3134e01</link>
  </item>
</channel></rss>`))
	}))
	defer movieFeed.Close()
	fakeTMDB.search["哪吒之魔童闹海"] = []tmdb.Candidate{
		{Kind: "movie", ID: 980477, Title: "哪吒之魔童闹海", Year: 2025},
	}
	resMovie, err := svc.Search(ctx, SearchRequest{
		Query:         "哪吒之魔童闹海",
		CustomURL:     movieFeed.URL,
		TMDBKind:      "",
		AutoMatchTMDB: true,
		SkipInLibrary: true,
		AllowUpgrade:  true,
		ExcludeBatch:  true,
	})
	if err != nil {
		t.Fatalf("movie search failed: %v", err)
	}
	if resMovie.MatchedTMDB == nil || resMovie.MatchedTMDB.Kind != "movie" || resMovie.MatchedTMDB.ID != 980477 {
		t.Fatalf("expected movie auto-match 980477, got %+v", resMovie.MatchedTMDB)
	}
	if resMovie.LibrarySummary == nil || !resMovie.LibrarySummary.HasMovie || resMovie.LibrarySummary.MovieBestQuality == "" {
		t.Fatalf("expected movie library summary, got %+v", resMovie.LibrarySummary)
	}
	if resMovie.Stats.Upgrade != 1 || resMovie.Stats.InLibrary != 1 || resMovie.Stats.Actionable != 1 {
		t.Fatalf("expected 1 upgrade (4K) + 1 in_library (1080p), got stats=%+v", resMovie.Stats)
	}

	// Normal 3-season show should NOT be remapped.
	resNormal, err := svc.Search(ctx, SearchRequest{
		Query:         "沧元图",
		CustomURL:     srv.URL,
		TMDBKind:      "tv",
		TMDBID:        999999,
		SkipInLibrary: true,
	})
	if err != nil {
		t.Fatalf("normal search failed: %v", err)
	}
	if len(resNormal.AutoAlign) != 0 {
		t.Fatalf("expected no auto-align when TMDB already has Season 3, got %+v", resNormal.AutoAlign)
	}
}

func TestLiveRSSSearch(t *testing.T) {
	if os.Getenv("LIVE_RSS_TEST") != "1" {
		t.Skip("set LIVE_RSS_TEST=1 to run live network RSS probe")
	}
	svc := NewService(nil, nil, nil, &http.Client{Timeout: 15 * time.Second})
	res, err := svc.Search(context.Background(), SearchRequest{
		Query:         "沧元图",
		Sources:       []string{"mikan", "acgnx", "nyaa", "bt4g"},
		MinResolution: 2160,
		Groups:        []string{"GM-Team"},
		ExcludeBatch:  true,
	})
	if err != nil {
		t.Fatalf("live search failed: %v", err)
	}
	t.Logf("Stats: %+v", res.Stats)
	for _, sr := range res.SourceResults {
		t.Logf("Source %-8s ok=%v count=%d elapsed=%dms err=%s", sr.ID, sr.OK, sr.Count, sr.ElapsedMs, sr.Error)
	}
	t.Logf("Top Groups: %+v", res.Groups)
	shown := 0
	for _, it := range res.Items {
		if !it.Matched {
			continue
		}
		t.Logf("Hit: %s | %s | %s | srcs=%v | %s", it.Parsed.EpisodeLabel, it.Parsed.QualityLabel, it.Parsed.Group, it.Sources, it.Title)
		shown++
		if shown >= 5 {
			break
		}
	}
	if res.Stats.Matched == 0 {
		t.Fatalf("expected at least 1 live matched 4K GM-Team item")
	}
}
