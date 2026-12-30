package tvbox

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type testDB struct {
	data []byte
	fail bool
}

func (db *testDB) GetSetting(_ context.Context, _ string, dest any) error {
	if db.data == nil {
		return sql.ErrNoRows
	}
	return json.Unmarshal(db.data, dest)
}

func (db *testDB) PutSetting(_ context.Context, _ string, source any) error {
	if db.fail {
		return errors.New("write failed")
	}
	b, err := json.Marshal(source)
	db.data = b
	return err
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func installResponses(t *testing.T, s *Service, fixtures map[string]string) *atomic.Int32 {
	t.Helper()
	count := new(atomic.Int32)
	s.client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		count.Add(1)
		raw, ok := fixtures[r.URL.String()]
		if !ok {
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
		if r.Method != "GET" || r.Header.Get("Cookie")+r.Header.Get("Authorization") != "" {
			t.Error("non-metadata request or sensitive headers")
		}
		status := 200
		if raw == "fail" {
			status = 503
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})}
	return count
}

func testService(t *testing.T) (*Service, *testDB) {
	t.Helper()
	db := &testDB{}
	s, err := New(db, "http://local.test:9096")
	if err != nil {
		t.Fatal(err)
	}
	if s.View().Settings.Enabled || len(s.Links()) != 0 {
		t.Fatal("new service should be disabled")
	}
	must(t, s.Configure(t.Context(), Settings{Enabled: true, BaseURL: "https://media.test", RefreshHours: 12}, ""))
	return s, db
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func request(t *testing.T, svc *Service, method, target string, code int) string {
	t.Helper()
	if target == "" {
		t.Fatal("missing link")
	}
	w := httptest.NewRecorder()
	svc.Gateway(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("TVBox request forwarded to Jellyfin")
	})).ServeHTTP(w, httptest.NewRequest(method, target, nil))
	if w.Code != code || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("%s %s: got %d, want %d", method, strings.Split(target, "?")[0], w.Code, code)
	}
	return w.Body.String()
}

func TestSingleWarehouseAndClientOnlyPlayback(t *testing.T) {
	s, db := testService(t)
	const main = "https://example.org/sub/main.json"
	const raw = `{"spider":"http://static.example.org/loader.jpg;md5;123","sites":[
	{"key":"test","name":"测试","type":3,"api":"csp_Demo","ext":{"region":"CN","id":9876543210123456789}},
	{"key":"other","name":"第二站","type":1,"api":"https://vod.example.org/search"}],
	"lives":[{"type":0,"name":"直播","url":"https://channels.example.org/live.php"}],
	"headers":[{"host":"foo","header":{"User-Agent":"test"}}],
	"parses":[{"type":1,"url":"https://parse.example.org/?a=1&url="}],"unknown":{"key":"extra"}}`
	fixtures := map[string]string{
		main:                                    raw,
		"https://channels.example.org/live.php": "#EXTM3U\n#EXTINF:-1,空记录\n#EXTINF:-1 group-title=\"新闻\",测试台\nhttps://cdn.example.org/live.m3u8?s=a&b=2\n",
	}
	count := installResponses(t, s, fixtures)
	must(t, s.SaveSource(t.Context(), "", Subscription{URL: main}))
	v := s.View()
	if v.Sites != 2 || v.Lines != 1 || len(v.Sources) != 1 || v.Sources[0].Skipped != 1 || v.Sources[0].Name != "main" {
		t.Fatalf("import: %+v", v)
	}
	if strings.Contains(string(marshal(v)), s.current.Load().state.Token) {
		t.Fatal("token in default admin overview")
	}
	for _, key := range []string{"live.json", "live.m3u", "jellyfin.m3u", "live.txt"} {
		body := request(t, s, "GET", s.Links()[key], 200)
		if !strings.Contains(body, "https://cdn.example.org/live.m3u8?s=a&b=2") || strings.Contains(body, "/tvbox/play") {
			t.Fatalf("%s changed playback URL", key)
		}
	}
	original, _ := parseJSON([]byte(raw))
	for _, restarted := range []bool{false, true} {
		if restarted {
			var err error
			s, err = New(db, "")
			must(t, err)
			s.client.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
				t.Fatal("network access while serving a client")
				return nil, nil
			})
		}
		actual, err := parseJSON([]byte(request(t, s, "GET", s.Links()["config.json"], 200)))
		must(t, err)
		if !bytes.Equal(marshal(original), marshal(actual)) {
			t.Fatal("lost a plugin parameter or unknown field")
		}
	}
	if count.Load() != 2 {
		t.Fatalf("requests = %d, want subscription + playlist only", count.Load())
	}
	must(t, s.SaveSource(t.Context(), v.Sources[0].ID, Subscription{DisabledSites: []string{v.Sources[0].Sites[0].ID}}))
	rawOut := request(t, s, "GET", s.Links()["config.json"], 200)
	if strings.Contains(rawOut, "csp_Demo") || !strings.Contains(rawOut, "第二站") || !strings.Contains(rawOut, "spider") {
		t.Fatalf("filtering failed: %s", rawOut)
	}
	must(t, s.SaveSource(t.Context(), v.Sources[0].ID, Subscription{DisabledSites: []string{}}))
	if s.View().Sites != 2 {
		t.Fatal("re-enabling a site must not require refresh")
	}
}

func TestDepotKeepsSpidersSeparateAndHandlesRecursiveLinks(t *testing.T) {
	s, _ := testService(t)
	url := "https://example.org/a/depot.json"
	fixtures := map[string]string{
		url:                            `{"urls":[{"name":"甲","url":"./a.json"},{"name":"乙","url":"../b.json"},{"url":"./depot.json"}]}`,
		"https://example.org/a/a.json": `{"spider":"./a.jar;md5;a","sites":[{"key":"same","api":"csp_A","type":3,"ext":"../ext/a.json"}]}`,
		"https://example.org/b.json":   `{"spider":"./b.jar","sites":[{"key":"same","api":"csp_B","type":3}]}`,
	}
	count := installResponses(t, s, fixtures)
	must(t, s.SaveSource(t.Context(), "", Subscription{URL: url}))
	if count.Load() != 3 || len(s.View().Sources[0].Warnings) == 0 {
		t.Fatalf("cycle handling: requests=%d", count.Load())
	}
	var depot struct {
		URLs []warehouse `json:"urls"`
	}
	must(t, json.Unmarshal([]byte(request(t, s, "GET", s.Links()["depot.json"], 200)), &depot))
	if len(depot.URLs) != 2 || depot.URLs[0].Name != "甲" || depot.URLs[1].Name != "乙" {
		t.Fatalf("bad warehouse list: %+v", depot.URLs)
	}
	a := request(t, s, "GET", depot.URLs[0].URL, 200)
	b := request(t, s, "GET", depot.URLs[1].URL, 200)
	if !strings.Contains(a, "https://example.org/a/a.jar;md5;a") || !strings.Contains(a, "https://example.org/ext/a.json") ||
		strings.Contains(a, "csp_B") || !strings.Contains(b, "https://example.org/b.jar") || strings.Contains(b, "csp_A") {
		t.Fatalf("merged or lost dependencies: %s / %s", a, b)
	}
	id := s.View().Sources[0].ID
	fixtures["https://example.org/b.json"] = "fail"
	must(t, s.Refresh(t.Context(), id))
	if request(t, s, "GET", depot.URLs[1].URL, 200) != b {
		t.Fatal("unavailable child should keep its last good snapshot")
	}
	disabled := false
	must(t, s.SaveSource(t.Context(), id, Subscription{Enabled: &disabled}))
	request(t, s, "GET", depot.URLs[0].URL, 404)
	if len(s.Links()) != 0 {
		t.Fatal("disabled feed leaked into export")
	}
}

func TestRefreshCommitFailureAndConcurrentReads(t *testing.T) {
	s, db := testService(t)
	const root = "https://example.org/index?key=private-value"
	fixtures := map[string]string{root: `{"sites":[{"key":"abc","api":"csp_A"}],"lives":[{"name":"abc","url":"./live.m3u"}]}`,
		"https://example.org/live.m3u": "#EXTM3U\n#EXTINF:-1,台1\nhttps://stream.test/live.m3u8"}
	installResponses(t, s, fixtures)
	must(t, s.SaveSource(t.Context(), "", Subscription{URL: root}))
	id := s.View().Sources[0].ID
	link := s.Links()["live.m3u"]
	was := request(t, s, "GET", link, 200)
	fixtures["https://example.org/live.m3u"] = "fail"
	must(t, s.Refresh(t.Context(), id))
	if was != request(t, s, "GET", link, 200) || len(s.View().Sources[0].Warnings) == 0 {
		t.Fatal("lost live entries on partial outage")
	}
	fixtures[root] = "fail"
	if err := s.Refresh(t.Context(), id); err == nil || strings.Contains(err.Error(), "private-value") {
		t.Fatal("unexpected error response")
	}
	if was != request(t, s, "GET", link, 200) || s.View().Sources[0].LastError == "" {
		t.Fatal("last good refresh was not retained")
	}
	db.fail = true
	if !errors.Is(s.Delete(t.Context(), id), ErrSave) || len(s.View().Sources) != 1 {
		t.Fatal("failed writes may not update the published snapshot")
	}
	db.fail = false
	started := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan struct{})
	s.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-stop
		return nil, errors.New("failure")
	})
	go func() { defer close(done); _ = s.Refresh(t.Context(), id) }()
	<-started
	if !errors.Is(s.Delete(t.Context(), id), ErrBusy) || request(t, s, "GET", link, 200) != was {
		t.Error("read/write conflict during refresh")
	}
	close(stop)
	<-done
	must(t, s.Delete(t.Context(), id))
	request(t, s, "GET", link, 404)
}

func TestGatewayAccessAndIsolation(t *testing.T) {
	s, _ := testService(t)
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: "频道,https://example.org/video.ts"}))
	path := s.Links()["config.json"]
	if s.LastRequest() != nil {
		t.Fatal("no requests yet")
	}
	request(t, s, "GET", "/tvbox/config.json", 401)
	request(t, s, "GET", "/tvbox/config.json?token=bad", 401)
	request(t, s, "GET", path+"&token=extra", 401)
	if last := s.LastRequest(); last.Status != 401 || last.File != "config.json" || strings.Contains(string(marshal(last)), "token") {
		t.Fatalf("invalid request metadata: %+v", last)
	}
	request(t, s, "GET", path+"&source=unknown", 404)
	request(t, s, "POST", path, 405)
	request(t, s, "GET", "/tvbox/play/foo", 404)
	request(t, s, "GET", "/tvbox", 404)
	if request(t, s, "HEAD", path, 200) != "" {
		t.Fatal("HEAD has a body")
	}
	if last := s.LastRequest(); last.Status != 200 || last.At.IsZero() || last.Method != "HEAD" {
		t.Fatalf("incorrect request metadata: %+v", last)
	}
	w := httptest.NewRecorder()
	s.Gateway(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })).ServeHTTP(w, httptest.NewRequest("GET", "/Videos/item/stream", nil))
	if w.Code != 204 {
		t.Fatal("altered existing gateway route")
	}
	must(t, s.Rotate(t.Context()))
	request(t, s, "GET", path, 401)
	fresh := s.Links()["config.json"]
	request(t, s, "GET", fresh, 200)
	must(t, s.Configure(t.Context(), Settings{}, ""))
	request(t, s, "GET", fresh, 404)
	if len(s.Links()) != 0 {
		t.Fatal("links while disabled")
	}
}

func TestPreferLiveListKeepsVODAndDirectLinks(t *testing.T) {
	s, db := testService(t)
	const cfg = `{"sites":[{"key":"a","api":"csp_A"}],"spider":"https://static.test/player.jar","lives":[
{"name":"原始","type":0,"url":"https://feed.test/one"},
{"name":"次选","type":0,"url":"https://feed.test/two","ua":"TV","playerType":2}]}`
	requests := installResponses(t, s, map[string]string{
		"https://feed.test/one": "台一,https://media.test/a",
		"https://feed.test/two": "台一,https://media.test/b",
	})
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: cfg}))
	src := s.View().Sources[0]
	menu := src.LiveMenus[0]
	prefer := func(id string) error {
		return s.SaveSource(t.Context(), src.ID, Subscription{PreferredLive: &LivePreference{FeedID: menu.FeedID, ListID: id}})
	}
	original := request(t, s, "GET", s.Links()["config.json"], 200)
	if prefer("wrong") == nil {
		t.Fatal("accepted an unknown list")
	}
	must(t, prefer(menu.Lists[1].ID))
	if requests.Load() != 2 {
		t.Fatal("a preference change should only reorder cached metadata")
	}
	var err error
	s, err = New(db, "")
	must(t, err)
	want, err := parseJSON([]byte(cfg))
	must(t, err)
	lives := array(object(want)["lives"])
	lives[1], lives[0] = lives[0], lives[1]
	if out := request(t, s, "GET", s.Links()["config.json"], 200); out != string(marshal(want)) {
		t.Fatal("preferences must reorder the original lives without altering any plugin or player fields")
	}
	for _, file := range []string{"live.txt", "live.m3u", "jellyfin.m3u", "live.json", "channels.json"} {
		out := request(t, s, "GET", s.Links()[file], 200)
		list, _, err := parsePlaylist([]byte(out), "", line{})
		must(t, err)
		if list.Rows[0].URL != "https://media.test/b" {
			t.Fatalf("%s: preferred line not first", file)
		}
	}
	ch := s.View().Channels[0]
	links := s.LineLinks(ch.ID)
	if len(links) != 2 || links[0].Provider != "次选" || links[0].Number != 1 || links[1].Provider != "原始" {
		t.Fatalf("wrong line order: %+v", links)
	}
	test, err := parseJSON([]byte(request(t, s, "GET", links[0].Config, 200)))
	must(t, err)
	ls := array(object(test)["lives"])
	if len(ls) != 1 || field(object(ls[0]), "url") != links[0].M3U || field(object(ls[0]), "ua") != "TV" ||
		!bytes.Equal(marshal(object(test)["sites"]), marshal(object(want)["sites"])) || object(test)["spider"] != object(want)["spider"] {
		t.Fatal("single-line test lost VOD, UA or selected list")
	}
	checkLink := func() {
		m3u := request(t, s, "GET", links[0].M3U, 200)
		if strings.Count(m3u, "#EXTINF:") != 1 || strings.Contains(m3u, "/tvbox/") || !strings.HasSuffix(m3u, "https://media.test/b\n") {
			t.Fatal("single-line test must return one direct stream")
		}
	}
	checkLink()
	request(t, s, "GET", links[0].Config+"&source=x", 404)
	request(t, s, "GET", links[0].Config+"&line=x", 404)
	request(t, s, "GET", s.Links()["live.m3u"]+"&line=https://untrusted.test", 404)
	must(t, prefer(""))
	checkLink()
	if out := request(t, s, "GET", s.Links()["config.json"], 200); out != original {
		t.Fatal("restoring source order failed")
	}
	must(t, s.EditChannel(t.Context(), ch.ID, ChannelRule{Hidden: true}))
	request(t, s, "GET", links[0].M3U, 404)
	request(t, s, "GET", links[0].Config, 404)
	if len(s.LineLinks(ch.ID)) != 0 {
		t.Fatal("hidden channel has diagnostic links")
	}
}

func TestMetadataFetchBoundaries(t *testing.T) {
	for _, raw := range []string{"http://127.0.0.1:1", "http://10.0.0.3", "http://[::1]", "http://[::ffff:127.0.0.1]", "http://169.254.169.254", "http://localhost", "file:///a", "https://name:pw@host.test", "http://192.168.1.2", "https://100.64.1.1"} {
		u, err := url.Parse(raw)
		must(t, err)
		if validateRemote(u) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	if !publicIP(netip.MustParseAddr("8.8.8.8")) || !publicIP(netip.MustParseAddr("2001:4860:4860::8888")) {
		t.Fatal("bad public IP filter")
	}
	client := metadataClient()
	req := httptest.NewRequest("GET", "http://127.0.0.1/test", nil)
	if client.CheckRedirect(req, nil) == nil {
		t.Fatal("private redirect")
	}
	trans := client.Transport.(*http.Transport)
	if c, err := trans.DialContext(t.Context(), "tcp", "127.0.0.1:80"); !errors.Is(err, errAddress) {
		if c != nil {
			c.Close()
		}
		t.Fatalf("did not block resolved address: %v", err)
	}
	if _, err := limitRead(strings.NewReader("abcd"), 3); err == nil {
		t.Fatal("input limit")
	}
	if _, err := parseGuide([]byte(`<!DOCTYPE tv [<!ENTITY x "external">]><tv><programme/></tv>`)); err == nil {
		t.Fatal("unsafe guide")
	}
}

func TestCompressedXMLGuideAndChannelEdits(t *testing.T) {
	s, _ := testService(t)
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	const xml = `<tv><channel id="one"><display-name>一台</display-name></channel><programme channel="one" stop="20990101120000 +0800"><title>节目</title></programme></tv>`
	_, _ = z.Write([]byte(xml))
	must(t, z.Close())
	installResponses(t, s, map[string]string{
		"https://example.org/epg.gz": buf.String(),
		"https://example.org/stale":  "fail",
	})
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: `#EXTM3U x-tvg-url="https://example.org/stale,https://example.org/epg.gz"
#EXTINF:-1 group-title="央视",一台
https://video.test/main
#EXTINF:-1,二台
https://video.test/two`}))
	ov := s.View()
	if ov.Programmes != 1 || ov.Channels[0].TVGID != "one" || ov.GuideUntil == nil || ov.GuideUntil.Before(time.Now()) {
		t.Fatalf("guide: %+v", ov)
	}
	if request(t, s, "GET", s.Links()["epg.xml"], 200) != xml {
		t.Fatal("guide not served")
	}
	must(t, s.EditChannel(t.Context(), ov.Channels[0].ID, ChannelRule{Hidden: true}))
	must(t, s.EditChannel(t.Context(), ov.Channels[1].ID, ChannelRule{Name: "新名", Group: "地方", Logo: "https://video.test/logo.png"}))
	out := request(t, s, "GET", s.Links()["live.m3u"], 200)
	if strings.Contains(out, "video.test/main") || !strings.Contains(out, "新名") || !strings.Contains(out, "地方") || !strings.Contains(out, "logo.png") {
		t.Fatal("missing channel overrides")
	}
}
