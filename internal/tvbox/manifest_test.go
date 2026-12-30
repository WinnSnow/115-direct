package tvbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// Synthetic RC1 semantics, not live adapters. One list carries two different
// header sets on the same signed URL plus a duplicate with shuffled casing.
const movDepotA = `{
"spider":"https://plugin.test/not-installed.jar",
"sites":[{"key":"movie","name":"甲站","type":3,"api":"csp_A","adapter":"demo.a.v1","params":{"password":"no"},"ext":"./secret.js","searchable":1}],
"lives":[{"name":"原始","ua":"A","groups":[{"name":"央视","channel":[
{"name":"CCTV1","tvgId":"one","urls":["https://live.test/t?v=3&sig=raw%2Bv$甲线"],"header":{"Referer":"https://ref.test/","Cookie":"secret-x","Authorization":"secret-y"}},
{"name":"CCTV1","tvgId":"one","url":"https://live.test/t?v=3&sig=raw%2Bv$乙线","header":{"uSeR-AgEnT":"B","ORigin":"https://origin.test"}},
{"name":"CCTV1","tvgId":"one","url":"https://live.test/t?v=3&sig=raw%2Bv$重复","header":{"origin":"https://origin.test","USER-Agent":"B"}}
]}]},
{"name":"新闻","channel":[{"name":"示例新闻","tvgId":"news","url":"https://media.test/news"}]}]
}`

func TestMOVSingleLinkTransitionsAndFiltering(t *testing.T) {
	s, db := testService(t)
	const root = "https://feed.test/d/depot.json?key=hidden"
	res := map[string]string{
		root:                    `{"urls":[{"name":"甲仓","url":"./a"},{"name":"乙仓","url":"./b"}]}`,
		"https://feed.test/d/a": movDepotA,
		"https://feed.test/d/b": `{"video":{"sites":[{"key":"movie","name":"乙站","type":"3","api":"csp_B","changeable":0}]}}`,
	}
	count := installResponses(t, s, res)
	must(t, s.SaveSource(t.Context(), "", Subscription{URL: root}))
	link := enableMOV(t, s)
	m := getMOV(t, s, link)
	st := s.View().MOV
	if st.Warehouses != 2 || st.Sites != 2 || st.Channels != 2 || st.Lines != 3 || st.Unsupported != 2 || s.View().Lines != 2 {
		t.Fatalf("initial counts: %+v", st)
	}
	a, b := m.Warehouses[0], m.Warehouses[1]
	if a.ID == b.ID || a.Name != "甲仓" || b.Name != "乙仓" || a.Sites[0].Key != "movie" || a.Sites[0].ID == b.Sites[0].ID || !a.Sites[0].Changeable || b.Sites[0].Changeable || !a.Sites[0].Searchable || !b.Sites[0].Searchable {
		t.Fatal("site scope/flags")
	}
	for _, w := range m.Warehouses {
		p := w.Sites[0]
		if p.Adapter != "unsupported" || p.Params == nil || len(p.Params) != 0 || p.Type != 3 {
			t.Fatal("unreviewed adapter or unfiltered params")
		}
	}
	for _, text := range []string{"hidden", "demo.a", "spider", "secret", "password", "plugin.test", "csp_", "feed.test", "Authorization", "Cookie", "重复"} {
		if bytes.Contains(s.current.Load().manifest, []byte(text)) {
			t.Fatal("unapproved field in manifest")
		}
	}
	live, news := m.Channels[0], m.Channels[1]
	one, two := live.Lines[0], live.Lines[1]
	if one.ID == two.ID || one.URL != two.URL || one.URL != "https://live.test/t?v=3&sig=raw%2Bv" ||
		one.Label != "甲线" || two.Label != "乙线" || !reflect.DeepEqual(one.Headers, map[string]string{"User-Agent": "A", "Referer": "https://ref.test/"}) ||
		!reflect.DeepEqual(two.Headers, map[string]string{"User-Agent": "B", "Origin": "https://origin.test"}) || news.Lines[0].Headers == nil {
		t.Fatal("same-URL variants were conflated or headers/signature lost")
	}
	src := s.View().Sources[0]
	items, err := s.Inspect(src.ID)
	must(t, err)
	var drop string
	lineCount := 0
	for _, item := range items {
		if item.Kind == "line" {
			lineCount++
			if item.request.UA == "A" {
				drop = item.ID
			}
		}
	}
	if drop == "" || lineCount != 3 {
		t.Fatal("inspector did not separate variants")
	}
	// A manual verification and a fetch-time change aren't new content.
	must(t, s.SaveSource(t.Context(), src.ID, Subscription{SiteReviews: map[string]string{src.Sites[0].ID: "home"}}))
	if getMOV(t, s, link).Revision != m.Revision {
		t.Fatal("probe status changed revision")
	}
	must(t, s.Refresh(t.Context(), src.ID))
	if getMOV(t, s, link).Revision != m.Revision || count.Load() != 6 {
		t.Fatal("refresh changed identical content or contacted an unexpected origin")
	}
	must(t, s.SaveSource(t.Context(), src.ID, Subscription{DisabledSites: []string{b.Sites[0].ID}, DisabledLines: []string{drop}}))
	newsID := s.View().Channels[1].ID
	must(t, s.EditChannel(t.Context(), newsID, ChannelRule{Order: 1, Name: "新闻置顶", Group: "头条"}))
	n := getMOV(t, s, link)
	if n.Revision == m.Revision || n.HubID != m.HubID || s.Links()[manifestFile] != link || len(n.Warehouses) != 1 || n.Warehouses[0].ID != a.ID || n.Warehouses[0].Sites[0].ID != a.Sites[0].ID ||
		len(n.Channels) != 2 || n.Channels[0].ID != news.ID || n.Channels[0].Name != "新闻置顶" || n.Channels[0].Lines[0].ID != news.Lines[0].ID || n.Channels[1].ID != live.ID ||
		len(n.Channels[1].Lines) != 1 || !reflect.DeepEqual(n.Channels[1].Lines[0], two) {
		t.Fatal("inconsistent r18 transition")
	}
	cfg := request(t, s, http.MethodGet, s.Links()["config.json"], 200)
	if strings.Contains(cfg, "甲线") || !strings.Contains(cfg, "乙线") {
		t.Fatal("inline TVBox exclusions diverged")
	}
	re, err := New(db, "")
	must(t, err)
	s = re
	if getMOV(t, s, link).Revision != n.Revision || count.Load() != 6 {
		t.Fatal("restart changed filtering or triggered a fetch")
	}
	saved := bytes.Clone(db.data)
	if !errors.Is(s.Delete(t.Context(), src.ID), ErrConfirmMOVEmpty) || !errors.Is(s.Delete(ConfirmMOVEmpty(t.Context(), m.Revision), src.ID), ErrConfirmMOVEmpty) || !bytes.Equal(saved, db.data) {
		t.Fatal("missing/stale confirmation not blocked")
	}
	must(t, s.Delete(ConfirmMOVEmpty(t.Context(), n.Revision), src.ID))
	empty := getMOV(t, s, link)
	if empty.HubID != n.HubID || empty.Revision == n.Revision || len(empty.Warehouses)+len(empty.Channels) != 0 ||
		len(s.Links()) != 1 || s.Links()[manifestFile] != link {
		t.Fatal("r19 not a valid bound empty catalog")
	}
}

func TestMOVIdentityAndRegionalChannels(t *testing.T) {
	s, _ := testService(t)
	const first = `{"groups":[{"name":"北","channels":[
 {"name":"同名","url":"https://live.test/a$标签1","ua":"X","tvgId":"id-a"},
 {"name":"同名","url":"https://live.test/a","tvgId":"id-b"},
 {"name":"同名","url":"https://live.test/a"},
 {"name":"同名","url":"https://live.test/b","header":{"Origin":"https://origin.test"}},
 {"name":"控制字符","url":"https://live.test/x","ua":"\r\nCookie: hide"},
 {"name":"无效","url":"https://u:p@live.test/secret"},
 {"name":"非 HTTP","url":"rtmp://live.test/stream"}
 ]},{"name":"南","channels":[{"name":"同名","url":"https://live.test/a"}]}]}`
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: first}))
	link := enableMOV(t, s)
	m := getMOV(t, s, link)
	if len(m.Channels) != 4 || len(m.Channels[2].Lines) != 2 || s.View().MOV.Lines != 5 {
		t.Fatal("conflicting guide, region or header data grouped")
	}
	ids := map[string]bool{}
	for _, ch := range m.Channels {
		if ids[ch.ID] || ch.Name != "同名" {
			t.Fatal("channel identity conflict")
		}
		ids[ch.ID] = true
	}
	src := s.View().Sources[0]
	change := func(old, new string) movManifest {
		t.Helper()
		must(t, s.SaveSource(t.Context(), src.ID, Subscription{Content: strings.Replace(first, old, new, 1)}))
		n := getMOV(t, s, link)
		if n.Revision == m.Revision || n.Channels[0].ID != m.Channels[0].ID {
			t.Fatal("view/identity mismatch")
		}
		return n
	}
	id := m.Channels[0].Lines[0].ID
	if change("标签1", "新标签").Channels[0].Lines[0].ID != id {
		t.Fatal("label changed health identity")
	}
	if change("https://live.test/a$", "https://live.test/a?sig=fresh$").Channels[0].Lines[0].ID == id {
		t.Fatal("new URL inherited health")
	}
	if change(`"X"`, `"Y"`).Channels[0].Lines[0].ID == id {
		t.Fatal("new header inherited health")
	}
}

func TestMOVOrderingPermissionsAndLegacyExclusions(t *testing.T) {
	s, db := testService(t)
	must(t, s.SaveSource(t.Context(), "", Subscription{Name: "1", Content: movDepotA}))
	must(t, s.SaveSource(t.Context(), "", Subscription{Name: "2", Content: `{"sites":[
 {"key":"movie","searchable":false,"changeable":"1"},{"key":"odd","searchable":null,"changeable":2},
 {"key":"str","searchable":"0","changeable":"unknown"},{"key":"https://site.test/hidden","name":"no url"}]}`}))
	link := enableMOV(t, s)
	m := getMOV(t, s, link)
	w := m.Warehouses[1].Sites
	if w[0].Searchable || !w[0].Changeable || w[1].Searchable || w[1].Changeable || w[2].Searchable || w[2].Changeable || strings.Contains(w[3].Key, "://") {
		t.Fatal("unsafe flags or key")
	}
	first, second := s.View().Sources[0], s.View().Sources[1]
	must(t, s.Move(t.Context(), second.ID, -1))
	n := getMOV(t, s, link)
	if n.Revision == m.Revision || n.Warehouses[0].ID != m.Warehouses[1].ID || n.Warehouses[1].Sites[0].ID != m.Warehouses[0].Sites[0].ID {
		t.Fatal("source order")
	}
	off := false
	must(t, s.SaveSource(t.Context(), second.ID, Subscription{Enabled: &off}))
	menu := first.LiveMenus[0]
	must(t, s.SaveSource(t.Context(), first.ID, Subscription{PreferredLive: &LivePreference{FeedID: menu.FeedID, ListID: menu.Lists[1].ID}}))
	n = getMOV(t, s, link)
	if len(n.Warehouses) != 1 || n.Channels[0].Name != "示例新闻" {
		t.Fatal("disabled source or live preference ignored")
	}
	var old state
	must(t, json.Unmarshal(db.data, &old))
	src := &old.Sources[1]
	f := src.Feeds[0]
	p := f.Lists[0]
	src.DisabledLines = map[string]bool{legacyLineKey(stableID(f.ID, p.Key), p.Rows[0]): true}
	must(t, db.PutSetting(t.Context(), settingKey, old))
	re, err := New(db, "")
	must(t, err)
	if len(getMOV(t, re, link).Channels) != 1 || re.View().Sources[1].Excluded != 3 {
		t.Fatal("old exclusion did not cover both variants")
	}
	ins, err := re.Inspect(src.ID)
	must(t, err)
	for _, row := range ins {
		if row.Kind == "line" && row.Name == "CCTV1" && row.Enabled {
			t.Fatal("a previously disabled row was restored")
		}
	}
}

func TestMOVFilterAndProbeHistoryScope(t *testing.T) {
	s, db := testService(t)
	const raw = `{"sites":[{"key":"site"}],"lives":[{"name":"体测","ua":"X","groups":[
 {"name":"北","channels":[{"name":"同名","url":"https://media.test/one$北区"}]},
 {"name":"南","channels":[{"name":"同名","url":"https://media.test/one$南区"}]}]}]}`
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: raw}))
	id := s.View().Sources[0].ID
	link := enableMOV(t, s)
	m := getMOV(t, s, link)
	if len(m.Channels) != 2 {
		t.Fatal("regions collapsed")
	}
	var upgraded state
	must(t, json.Unmarshal(db.data, &upgraded))
	src := &upgraded.Sources[0]
	f := src.Feeds[0]
	p := f.Lists[0]
	oldKey := probeLineKey(stableID(f.ID, p.Key), p.Rows[0])
	src.Checks = map[string]CheckResult{oldKey: {Status: "limited", Code: 403}}
	must(t, db.PutSetting(t.Context(), settingKey, upgraded))
	svc, err := New(db, "")
	must(t, err)
	items, err := svc.Inspect(id)
	must(t, err)
	if len(items) != 3 || items[1].ID == items[2].ID || items[1].Result.Code != 403 || items[2].Result.Code != 403 || items[1].Variant == items[2].Variant {
		t.Fatal("upgrade lost cache or scoped exclusions")
	}
	if bytes.Contains(marshal(items), []byte("media.test")) {
		t.Fatal("inspection exposed an upstream URL")
	}
	must(t, svc.SaveSource(t.Context(), id, Subscription{DisabledLines: []string{items[1].ID}}))
	n := getMOV(t, svc, link)
	if len(n.Channels) != 1 || n.Channels[0].ID != m.Channels[1].ID {
		t.Fatal("filter leaked across regions")
	}
	cfg := request(t, svc, "GET", svc.Links()["config.json"], 200)
	if strings.Contains(cfg, "北区") || !strings.Contains(cfg, "南区") {
		t.Fatal("inline filtering lost group identity")
	}
}

func TestMOVUnconfirmedRefreshKeepsLastGoodMetadata(t *testing.T) {
	s, _ := testService(t)
	const url = "https://feed.test/current"
	fixtures := map[string]string{url: `{"sites":[{"key":"movie"}]}`}
	installResponses(t, s, fixtures)
	must(t, s.SaveSource(t.Context(), "", Subscription{URL: url}))
	link := enableMOV(t, s)
	m := getMOV(t, s, link)
	src := s.View().Sources[0]
	for _, bad := range []string{`{"sites":[null,{}]}`, `{"sites":[]}`, `{"sites":[`, "<html>upstream error</html>"} {
		fixtures[url] = bad
		if s.Refresh(t.Context(), src.ID) == nil || getMOV(t, s, link).Revision != m.Revision {
			t.Fatal("invalid upstream cleared catalog")
		}
	}
	// Valid legacy-only playlist; its publication would leave MOV empty.
	fixtures[url] = "其他,rtmp://media.test/stream"
	if err := s.Refresh(t.Context(), src.ID); !errors.Is(err, ErrConfirmMOVEmpty) {
		t.Fatal("empty guard not applied to background update")
	}
	saved := s.View().Sources[0]
	if saved.LastError == "" || !saved.UpdatedAt.Equal(src.UpdatedAt) || !saved.CheckedAt.After(src.CheckedAt) || getMOV(t, s, link).Revision != m.Revision {
		t.Fatal("refused refresh changed data or lost diagnostic")
	}
	must(t, s.Refresh(ConfirmMOVEmpty(t.Context(), m.Revision), src.ID))
	n := getMOV(t, s, link)
	if len(n.Channels)+len(n.Warehouses) != 0 || s.View().Sources[0].LastError != "" || s.Links()["live.m3u"] == "" {
		t.Fatal("confirmed legacy-only refresh")
	}
}

func TestMOVUnicodeAndExactWireAddress(t *testing.T) {
	s, _ := testService(t)
	const addr = "https://示例.test/直播?频道=一台&sig=ok%2f%2B&v=a+b&v=a%20b"
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: "#EXTM3U\n#EXTINF:-1,台一\n" + addr}))
	m := getMOV(t, s, enableMOV(t, s))
	if len(m.Channels) != 1 || m.Channels[0].Lines[0].URL != addr || m.Channels[0].Group == "" || m.Channels[0].Lines[0].Label == "" {
		t.Fatal("modified a signed or internationalized URL")
	}
}
