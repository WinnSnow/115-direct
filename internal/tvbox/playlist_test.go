package tvbox

import (
	"bytes"
	"strings"
	"testing"
)

func TestPlaylistVariants(t *testing.T) {
	for _, tc := range []struct {
		name     string
		src      string
		firstURL string
		ua       string
		count    int
	}{
		{"m3u", "\ufeff#EXTM3U\r\n#EXTINF:-1 group-title=\"新闻\",一台\r\n#EXTVLCOPT:http-user-agent=Example\r\n../s.ts?sig=ok$stay\r\n", "https://upstream.test/s.ts?sig=ok$stay", "Example", 1},
		{"txt", "新闻,#genre#\nua=TV\n一台,https://media.test/1$线路一#https://media.test/2$线路二", "https://media.test/1", "TV", 2},
		{"groups", `[{"name":"新闻","channel":[{"name":"一台","ua":"client","urls":["https://media.test/1","https://media.test/2"]}]}]`, "https://media.test/1", "client", 2},
		{"legacy", `{"lives":[{"group":"新闻","channels":[{"name":"一台","urls":["https://media.test/1$主线"]}]}]}`, "https://media.test/1", "", 1},
		{"liveconfig", `{"lives":[{"name":"直播","ua":"A","groups":[{"name":"新闻","channel":[{"name":"一台","urls":["./one.ts"]}]}]}]}`, "https://upstream.test/sub/one.ts", "A", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, _, err := parsePlaylist([]byte(tc.src), "https://upstream.test/sub/list.php", line{})
			must(t, err)
			if len(p.Rows) != tc.count || p.Rows[0].Group != "新闻" || p.Rows[0].URL != tc.firstURL || p.Rows[0].UA != tc.ua || p.Rows[0].Name != "一台" {
				t.Fatalf("unexpected playlist %+v", p)
			}
		})
	}
}

func TestRejectHLSMediaAndEmptyLists(t *testing.T) {
	for _, raw := range []string{
		"#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:5.9,segment\nhttps://media.test/1.ts",
		"#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=10000\nhttps://media.test/v1.m3u8",
		"[]", "#EXTM3U\n#EXTINF:-1,empty", "频道,javascript:alert(1)", "not a playlist", "<html>Access denied</html>",
	} {
		if _, _, err := parsePlaylist([]byte(raw), "https://example.org/list", line{}); err == nil {
			t.Errorf("accepted non-list %s", raw)
		}
	}
}

func TestMergedExportsAndJellyfinRestrictions(t *testing.T) {
	s, _ := testService(t)
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: `一组,#genre#
一台,https://media.test/a.m3u8#https://media.test/b
二台,https://media.test/a.m3u8
三台,rtmp://media.test/live`}))
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: `#EXTM3U
#EXTINF:-1 group-title="一组",一台
https://media.test/a.m3u8
#EXTINF:-1,二台
https://media.test/c
#EXTINF:-1,四台
https://media.test/c`}))
	v := s.View()
	if len(v.Channels) != 4 || v.Lines != 6 || v.Jellyfin != 2 || v.Channels[0].Lines != 2 {
		t.Fatalf("unexpected summary: %+v", v)
	}
	for _, file := range []string{"live.json", "live.txt", "live.m3u", "config.json"} {
		body := request(t, s, "GET", s.Links()[file], 200)
		p, _, err := parsePlaylist([]byte(body), "", line{})
		must(t, err)
		if len(p.Rows) != 6 {
			t.Errorf("%s: round trip lost entries (%d)", file, len(p.Rows))
		}
	}
	j := request(t, s, "GET", s.Links()["jellyfin.m3u"], 200)
	if strings.Contains(j, "rtmp:") || strings.Count(j, "https://media.test/a.m3u8") != 1 || !strings.Contains(j, "https://media.test/c") {
		t.Fatal("Jellyfin should get one distinct HTTP URL per channel")
	}
}

func TestDefaultPrefersAvailableVodAndTracksOrder(t *testing.T) {
	s, _ := testService(t)
	for _, input := range []string{
		`{"lives":[{"group":"新闻","channels":[{"name":"一台","urls":["https://media.test/1"]}]}]}`,
		`{"sites":[{"name":"first","key":"1","type":3,"api":"csp_A"}]}`,
		`{"sites":[{"name":"last","key":"2","type":3,"api":"csp_B"}]}`,
	} {
		must(t, s.SaveSource(t.Context(), "", Subscription{Content: input}))
	}
	top := s.Links()["config.json"]
	if !strings.Contains(request(t, s, "GET", top, 200), "csp_A") {
		t.Fatal("live-only subscription replaced VOD home")
	}
	items := s.View().Sources
	must(t, s.Move(t.Context(), items[2].ID, -1))
	if !strings.Contains(request(t, s, "GET", top, 200), "csp_B") {
		t.Fatal("order didn't change")
	}
	must(t, s.SaveSource(t.Context(), items[2].ID, Subscription{DisabledSites: []string{items[2].Sites[0].ID}}))
	if !strings.Contains(request(t, s, "GET", top, 200), "csp_A") {
		t.Fatal("all-disabled source replaced VOD home")
	}
}

func TestRelativePathsDoNotChangeRules(t *testing.T) {
	v, err := parseJSON([]byte(`{"sites":[{"api":"./a.py"}],"rules":[{"regex":["/foo","/bar"]}],"unknown":["/something"]}`))
	must(t, err)
	must(t, rebase(v, "https://example.org/vod.json", 0, ""))
	b := marshal(v)
	if !bytes.Contains(b, []byte(`"api":"https://example.org/a.py"`)) || !bytes.Contains(b, []byte(`"regex":["/foo","/bar"]`)) || !bytes.Contains(b, []byte(`["/something"]`)) {
		t.Fatalf("unexpected rewrite: %s", b)
	}
}
