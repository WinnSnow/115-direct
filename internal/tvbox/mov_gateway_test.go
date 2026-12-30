package tvbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func enableMOV(t *testing.T, s *Service) string {
	t.Helper()
	opts := s.View().Settings
	opts.MOV.Enabled = true
	must(t, s.Configure(t.Context(), opts, ""))
	link := s.Links()[manifestFile]
	if !strings.HasPrefix(link, "https://") || !strings.Contains(link, "/tvbox/manifest.json?token=") {
		t.Fatal("missing MOV link")
	}
	return link
}

func fetchMOV(t *testing.T, s *Service, method, target, condition string, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, target, nil)
	if condition != "" {
		r.Header.Set("If-None-Match", condition)
	}
	w := httptest.NewRecorder()
	s.Gateway(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("subscription forwarded to Jellyfin") })).ServeHTTP(w, r)
	if w.Code != status || w.Header().Get("Referrer-Policy") != "no-referrer" || !strings.Contains(w.Header().Get("Cache-Control"), "private") {
		t.Fatalf("%s %s status %d, want %d", method, r.URL.Path, w.Code, status)
	}
	if (method == http.MethodHead || status == 304) && w.Body.Len() != 0 {
		t.Fatal("unexpected response body")
	}
	if status >= 400 && (w.Header().Get("ETag") != "" || !strings.Contains(w.Header().Get("Cache-Control"), "no-store")) {
		t.Fatal("version or cache permission leaked on error")
	}
	return w
}

func getMOV(t *testing.T, s *Service, link string) movManifest {
	t.Helper()
	w := fetchMOV(t, s, "GET", link, "", 200)
	var m movManifest
	must(t, json.Unmarshal(w.Body.Bytes(), &m))
	if m.Schema != "mov.resource/1" || !m.Complete || m.Revision == "" || m.Revision != s.View().MOV.Revision || m.HubID == "" || m.Name == "" ||
		m.Warehouses == nil || m.Channels == nil || w.Header().Get("ETag") != `W/"`+m.Revision+`"` ||
		w.Header().Get("Cache-Control") != "private, no-cache" || w.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
		t.Fatal("invalid MOV manifest or headers")
	}
	for _, secret := range []string{s.current.Load().state.Token, s.current.Load().state.MOVToken} {
		if bytes.Contains(w.Body.Bytes(), []byte(secret)) || bytes.Contains(marshal(s.View()), []byte(secret)) || bytes.Contains(marshal(s.LastRequest()), []byte(secret)) {
			t.Fatal("credential leak")
		}
	}
	return m
}

func TestMOVDefaultsAndSettingsIsolation(t *testing.T) {
	s, db := testService(t)
	v := s.View()
	cfg := v.Settings
	if cfg.MOV == nil || cfg.MOV.Enabled || cfg.MOV.Name != "家庭资源站" || cfg.MOV.Policy != (MOVPolicy{true, 4, 3}) || v.MOV != nil || s.current.Load().state.MOVToken != "" {
		t.Fatal("unsafe upgrade defaults")
	}
	cfg.MOV.Enabled = true
	if s.View().Settings.MOV.Enabled {
		t.Fatal("editing draft changed published settings")
	}
	fetchMOV(t, s, "GET", "/tvbox/manifest.json?token=anything", "*", 404)
	if s.RotateMOV(t.Context()) == nil {
		t.Fatal("rotated a not-yet-created credential")
	}
	cfg.BaseURL = "http://legacy.test:9096"
	for _, raw := range []string{"", "http://insecure.test", "https://", "https://u:p@gw.test", "https://gw.test/?p=a", "https://gw.test/#x", "https://gw.test/tvbox/",
		"https://gw.test:0", "https://gw.test:65536", "https://gw.test:", "https://gw.test/a", "https://gw.test\\bad"} {
		cfg.MOV.BaseURL = raw
		if s.Configure(t.Context(), cfg, "") == nil {
			t.Errorf("accepted invalid MOV gateway %q", raw)
		}
	}
	cfg.MOV.BaseURL = "https://gw.test:8443/"
	for _, policy := range []MOVPolicy{{true, 0, 3}, {true, 5, 3}, {false, 1, 0}, {false, 1, 4}, {false, -1, 2}} {
		cfg.MOV.Policy = policy
		if s.Configure(t.Context(), cfg, "") == nil {
			t.Error("invalid policy accepted")
		}
	}
	cfg.MOV.Policy = MOVPolicy{false, 1, 2}
	cfg.MOV.Name = strings.Repeat("名", 65)
	if s.Configure(t.Context(), cfg, "") == nil {
		t.Fatal("unbounded name")
	}
	cfg.MOV.Name = "测试入口"
	must(t, s.Configure(t.Context(), cfg, ""))
	link := s.Links()[manifestFile]
	m := getMOV(t, s, link)
	if !strings.HasPrefix(link, "https://gw.test:8443/tvbox/") || m.Name != "测试入口" || m.Policy != cfg.MOV.Policy || len(m.Warehouses)+len(m.Channels) != 0 || m.HasEPG {
		t.Fatal("invalid first empty publication")
	}
	stats := s.View().MOV
	stats.Revision = "edited"
	if s.View().MOV.Revision != m.Revision {
		t.Fatal("modifying a returned view changed the ETag")
	}
	cfg.MOV = nil // older admin only sends original settings
	cfg.RefreshHours = 42
	must(t, s.Configure(t.Context(), cfg, ""))
	if s.Links()[manifestFile] != link || getMOV(t, s, link).Revision != m.Revision {
		t.Fatal("old form changed MOV options")
	}
	if s.Configure(t.Context(), cfg, s.current.Load().state.MOVToken) == nil {
		t.Fatal("shared credentials")
	}
	re, err := New(db, "http://ignored.test")
	must(t, err)
	if re.Links()[manifestFile] != link || getMOV(t, re, link).Revision != m.Revision {
		t.Fatal("restart changed empty publication")
	}
	newService, _ := testService(t)
	if other := getMOV(t, newService, enableMOV(t, newService)); other.HubID == m.HubID || other.Revision == m.Revision {
		t.Fatal("two servers share a binding")
	}
}

func TestMOVAuthETagAndIndependentRotation(t *testing.T) {
	s, db := testService(t)
	const data = "新闻,https://media.test/main?sig=keep%2Fme&v=2"
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: data}))
	legacy := s.Links()
	was := maps.Clone(s.current.Load().files)
	link := enableMOV(t, s)
	m := getMOV(t, s, link)
	tag := `W/"` + m.Revision + `"`
	u, err := url.Parse(link)
	must(t, err)
	tok := u.Query().Get("token")
	old := s.current.Load().state.Token
	if tok == "" || tok == old {
		t.Fatal("MOV credential not independent")
	}
	for k, b := range was {
		if !bytes.Equal(s.current.Load().files[k], b) || s.Links()[k] != legacy[k] {
			t.Fatal("enabling MOV changed old export", k)
		}
		fetchMOV(t, s, "GET", "/tvbox/"+k+"?token="+tok, tag, 401)
		w := fetchMOV(t, s, "GET", legacy[k], "*", 200)
		if !bytes.Equal(b, w.Body.Bytes()) || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("ETag") != "" {
			t.Fatal("old download changed")
		}
	}
	h := fetchMOV(t, s, "HEAD", link, "", 200)
	if h.Header().Get("ETag") != tag || h.Header().Get("Content-Length") != strconv.Itoa(len(s.current.Load().manifest)) || !strings.HasPrefix(h.Header().Get("Content-Type"), "application/json") {
		t.Fatal("missing HEAD metadata")
	}
	for _, condition := range []string{tag, tag[2:], "*", `"another,tag", ` + tag, `W/"old", ` + tag[2:] + `, "last"`} {
		for _, method := range []string{"GET", "HEAD"} {
			r := fetchMOV(t, s, method, link, condition, 304)
			if r.Header().Get("ETag") != tag || r.Header().Get("Cache-Control") != "private, no-cache" || s.LastRequest().Status != 304 || s.LastRequest().File != manifestFile {
				t.Fatal("invalid 304 metadata")
			}
		}
	}
	for _, miss := range []string{`W/"other"`, m.Revision, `"x,*"`, tag + "bad", tag + `,"incomplete`} {
		fetchMOV(t, s, "GET", link, miss, 200)
	}
	for _, path := range []string{"/tvbox/manifest.json", link + "x", link + "&token=" + tok, link + "&bad=%ZZ", link + ";", strings.Replace(link, tok, old, 1)} {
		fetchMOV(t, s, "GET", path, tag, 401)
		fetchMOV(t, s, "HEAD", path, "*", 401)
	}
	for _, selector := range []string{"source", "site", "list", "line", "url", "omit", "other"} {
		fetchMOV(t, s, "GET", link+"&"+selector+"=v", tag, 400)
	}
	fetchMOV(t, s, "GET", "/tvbox/manifest.json/extra?token="+tok, tag, 404)
	for _, prefix := range []string{"/TvBox/", "//tvbox/", "/other/../tvbox/", "/tvbox/../"} {
		fetchMOV(t, s, "GET", prefix+"manifest.json?token="+tok, tag, 404)
	}
	fetchMOV(t, s, "POST", link, "*", 405)
	fetchMOV(t, s, "GET", "/tvbox/epg.xml?token="+tok, tag, 404)
	opts := s.View().Settings
	opts.MOV.Enabled = false
	must(t, s.Configure(t.Context(), opts, ""))
	if !maps.Equal(s.Links(), legacy) {
		t.Fatal("disabled MOV still offered")
	}
	fetchMOV(t, s, "GET", link, tag, 404)
	opts.MOV.Enabled = true
	must(t, s.Configure(t.Context(), opts, ""))
	fetchMOV(t, s, "GET", link, tag, 304)
	opts.Enabled = false
	must(t, s.Configure(t.Context(), opts, ""))
	if len(s.Links()) != 0 {
		t.Fatal("links survived master disable")
	}
	fetchMOV(t, s, "GET", link, "*", 404)
	opts.Enabled = true
	must(t, s.Configure(t.Context(), opts, ""))
	must(t, s.RotateMOV(t.Context()))
	fetchMOV(t, s, "GET", link, tag, 401)
	if !strings.Contains(legacy["live.txt"], old) || s.Links()["live.txt"] != legacy["live.txt"] {
		t.Fatal("MOV rotate changed legacy URL")
	}
	fresh := s.Links()[manifestFile]
	if fresh == link {
		t.Fatal("rotation did not replace credential")
	}
	must(t, s.Rotate(t.Context()))
	fetchMOV(t, s, "GET", legacy["live.txt"], tag, 401)
	if s.Links()[manifestFile] != fresh || getMOV(t, s, fresh).Revision != m.Revision {
		t.Fatal("legacy rotation changed MOV publication")
	}
	re, err := New(db, "")
	must(t, err)
	if re.Links()[manifestFile] != fresh || getMOV(t, re, fresh).HubID != m.HubID {
		t.Fatal("hub or rotated credential changed on restart")
	}
	fetchMOV(t, re, "GET", fresh, tag, 304)
}

func TestMOVGuideScopeAndUpdates(t *testing.T) {
	s, _ := testService(t)
	const guide = "https://guide.test/tv.xml"
	const xml = `<tv><channel id="n"><display-name>新闻</display-name></channel><programme channel="n" stop="20990101120000 +0800"><title>报道</title></programme></tv>`
	res := map[string]string{guide: xml}
	count := installResponses(t, s, res)
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: "#EXTM3U url-tvg=\"" + guide + "\"\n#EXTINF:-1 tvg-id=\"n\",新闻\nhttps://media.test/main"}))
	link := enableMOV(t, s)
	m := getMOV(t, s, link)
	epg := strings.Replace(link, manifestFile, "epg.xml", 1)
	old := s.Links()["epg.xml"]
	if !m.HasEPG || m.Channels[0].TVGID != "n" || fetchMOV(t, s, "GET", epg, "*", 200).Body.String() != xml {
		t.Fatal("program guide unavailable")
	}
	fetchMOV(t, s, "HEAD", epg, "", 405)
	fetchMOV(t, s, "GET", epg+"&line=x", "", 400)
	fetchMOV(t, s, "HEAD", old, "", 200)
	res[guide] = strings.Replace(xml, "报道", "更新", 1)
	must(t, s.Refresh(t.Context(), s.View().Sources[0].ID))
	if getMOV(t, s, link).Revision != m.Revision || fetchMOV(t, s, "GET", epg, "", 200).Body.String() != res[guide] {
		t.Fatal("guide content churned catalog or did not refresh")
	}
	if count.Load() != 2 {
		t.Fatal("client triggered network I/O")
	}
	opts := s.View().Settings
	opts.MOV.Enabled = false
	must(t, s.Configure(t.Context(), opts, ""))
	fetchMOV(t, s, "GET", epg, "", 401)
	fetchMOV(t, s, "GET", old, "", 200)
}

func TestMOVPublicationFailureAndSnapshotIsolation(t *testing.T) {
	s, db := testService(t)
	const feedURL = "https://feed.test/source?secret=not-for-client"
	res := map[string]string{feedURL: `{"sites":[{"key":"s","api":"csp_Stub"}]}`}
	installResponses(t, s, res)
	must(t, s.SaveSource(t.Context(), "", Subscription{URL: feedURL}))
	id := s.View().Sources[0].ID
	link := enableMOV(t, s)
	m := getMOV(t, s, link)
	res[feedURL] = "fail"
	if s.Refresh(t.Context(), id) == nil || s.View().Sources[0].LastError == "" || getMOV(t, s, link).Revision != m.Revision {
		t.Fatal("upstream 5xx removed committed data")
	}
	saved := bytes.Clone(db.data)
	db.fail = true
	if !errors.Is(s.RotateMOV(t.Context()), ErrSave) || s.Links()[manifestFile] != link || !bytes.Equal(saved, db.data) {
		t.Fatal("storage error changed subscription")
	}
	db.fail = false
	opts := s.View().Settings
	opts.MOV.Name = s.current.Load().state.MOVToken
	if s.Configure(t.Context(), opts, "") == nil || !bytes.Equal(saved, db.data) {
		t.Fatal("credential included in published name")
	}
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	s.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-release
		return nil, context.DeadlineExceeded
	})
	go func() { done <- s.Refresh(t.Context(), id) }()
	<-started
	if !errors.Is(s.RotateMOV(t.Context()), ErrBusy) || getMOV(t, s, link).Revision != m.Revision {
		t.Error("reader blocked or observed partial write")
	}
	close(release)
	if <-done == nil || getMOV(t, s, link).Revision != m.Revision {
		t.Fatal("timeout overwrote snapshot")
	}
	opts = s.View().Settings
	opts.MOV.Policy.AutoSwitch = false
	must(t, s.Configure(t.Context(), opts, ""))
	if next := getMOV(t, s, link); next.Revision == m.Revision || next.Policy.AutoSwitch {
		t.Fatal("policy did not publish over old metadata")
	}
}
