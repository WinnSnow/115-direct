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

// The reserved example domains are data, never network targets.
const (
	vodEndpoint = "https://vod.example.org/api.php/provide/vod/"
	vodJSONSite = `{"key":"vod-test","name":"样例","type":1,"api":"` + vodEndpoint + `","searchable":1,"changeable":0}`
	vodConfig   = `{"sites":[` + vodJSONSite + `]}`
)

func vodReview(t *testing.T, s *Service, source string, index int, want string) Inspection {
	t.Helper()
	rows, err := s.Inspect(source)
	must(t, err)
	if len(rows) <= index || rows[index].MOVVOD == nil || rows[index].MOVVOD.Status != want {
		t.Fatalf("unexpected MOV site inspection %d (want %s)", index, want)
	}
	item := rows[index]
	r := item.MOVVOD
	if want == "pending" || want == "approved" {
		if r.Adapter != "cms.vod.json.v1" || r.Host == "" || len(r.ReviewID) != 24 {
			t.Fatal("missing review context")
		}
	} else if r.Adapter != "" || r.Host != "" || r.ReviewID != "" {
		t.Fatal("unsupported site advertised a target or approval")
	}
	return item
}

func vodDecision(item Inspection, value bool) Subscription {
	return Subscription{MOVVODReviews: map[string]MOVVODDecision{
		item.ID: {ReviewID: item.MOVVOD.ReviewID, Approved: &value},
	}}
}

func TestMOVVODReviewedPublication(t *testing.T) {
	s, db := testService(t)
	ctx := t.Context()
	// A directory probe and the existing "verified in player" flag must not
	// allow an app to send user searches to an unapproved upstream.
	hits := installResponses(t, s, map[string]string{vodEndpoint: `{"class":[{}]}`})
	must(t, s.SaveSource(ctx, "", Subscription{Content: vodConfig, Name: "独立测试"}))
	site := s.View().Sources[0]
	link := enableMOV(t, s)
	before := getMOV(t, s, link)
	legacy := s.Links()["config.json"]
	original := request(t, s, http.MethodGet, legacy, 200)
	item := vodReview(t, s, site.ID, 0, "pending")
	if hits.Load() != 0 || !item.Checkable || item.MOVVOD.Host != "vod.example.org" ||
		s.View().MOV.Unsupported != 1 || bytes.Contains(s.current.Load().manifest, []byte("example.org")) {
		t.Fatal("eager publication or network call")
	}
	results, err := s.Check(ctx, site.ID, []string{item.ID})
	must(t, err)
	if hits.Load() != 1 || results[item.ID].Status != "pass" {
		t.Fatal("expected one explicit catalog check")
	}
	must(t, s.SaveSource(ctx, site.ID, Subscription{SiteReviews: map[string]string{item.ID: "pass"}}))
	if !reflect.DeepEqual(before, getMOV(t, s, link)) {
		t.Fatal("existing site result enabled an adapter")
	}
	old := s.current.Load()
	etag := `W/"` + before.Revision + `"`
	approve := vodDecision(item, true)
	must(t, s.SaveSource(ctx, site.ID, approve))
	delete(approve.MOVVODReviews, item.ID)
	fetchMOV(t, s, http.MethodGet, link, etag, 200)
	m := getMOV(t, s, link)
	pub := m.Warehouses[0].Sites[0]
	if pub.Key != "vod-test" || pub.Type != 1 || !pub.Searchable || pub.Changeable || pub.ID != item.ID ||
		pub.Adapter != "cms.vod.json.v1" || !reflect.DeepEqual(pub.Params, map[string]string{"apiUrl": vodEndpoint}) ||
		m.Revision == before.Revision || m.HubID != before.HubID || s.View().MOV.Unsupported != 0 ||
		bytes.Contains(s.current.Load().manifest, []byte(item.MOVVOD.ReviewID)) ||
		len(old.state.Sources[0].MOVVODReviews) != 0 || request(t, s, "GET", legacy, 200) != original {
		t.Fatal("wrong reviewed params, site binding, version or legacy export")
	}
	must(t, s.SaveSource(ctx, site.ID, Subscription{SiteReviews: map[string]string{item.ID: ""}}))
	must(t, s.Refresh(ctx, site.ID))
	vodReview(t, s, site.ID, 0, "approved")
	fetchMOV(t, s, "GET", link, `W/"`+m.Revision+`"`, 304)
	if hits.Load() != 1 || !reflect.DeepEqual(m, getMOV(t, s, link)) {
		t.Fatal("ordinary save, publication or refresh triggered a request/change")
	}
	s, err = New(db, "")
	must(t, err)
	if s.Links()[manifestFile] != link || !reflect.DeepEqual(m, getMOV(t, s, link)) {
		t.Fatal("approval lost on restart")
	}
	old = s.current.Load()
	saved := bytes.Clone(db.data)
	db.fail = true
	if !errors.Is(s.SaveSource(ctx, site.ID, vodDecision(item, false)), ErrSave) {
		t.Fatal("expected a persistence error")
	}
	db.fail = false
	if s.current.Load() != old || len(old.state.Sources[0].MOVVODReviews) != 1 || !bytes.Equal(saved, db.data) {
		t.Fatal("failed revocation touched committed state")
	}
	must(t, s.SaveSource(ctx, site.ID, vodDecision(item, false)))
	vodReview(t, s, site.ID, 0, "pending")
	if len(old.state.Sources[0].MOVVODReviews) != 1 || !reflect.DeepEqual(getMOV(t, s, link), before) {
		t.Fatal("revocation failed to restore the exact original wire response")
	}
}

func TestMOVVODWarehouseIsolationAndSelections(t *testing.T) {
	s, db := testService(t)
	ctx := t.Context()
	root := "https://input.test/root"
	docs := map[string]string{
		root:                   `{"urls":[{"name":"甲","url":"./a"},{"name":"乙","url":"./b"}]}`,
		"https://input.test/a": vodConfig,
		"https://input.test/b": `{"video":` + vodConfig + `}`,
	}
	count := installResponses(t, s, docs)
	must(t, s.SaveSource(ctx, "", Subscription{URL: root}))
	link := enableMOV(t, s)
	src := s.View().Sources[0].ID
	a := vodReview(t, s, src, 0, "pending")
	b := vodReview(t, s, src, 1, "pending")
	if a.ID == b.ID || a.MOVVOD.ReviewID == b.MOVVOD.ReviewID {
		t.Fatal("equal site keys were not scoped by warehouse")
	}
	old := bytes.Clone(db.data)
	bad := vodDecision(a, true)
	bad.MOVVODReviews[b.ID] = bad.MOVVODReviews[a.ID]
	if s.SaveSource(ctx, src, bad) == nil || !bytes.Equal(db.data, old) {
		t.Fatal("wrong warehouse review was accepted, or partial write")
	}
	must(t, s.SaveSource(ctx, src, vodDecision(a, true)))
	r := getMOV(t, s, link)
	if r.Warehouses[0].Sites[0].Adapter != movCMSAdapter || r.Warehouses[1].Sites[0].Adapter != "unsupported" {
		t.Fatal("cross-warehouse disclosure")
	}
	must(t, s.SaveSource(ctx, src, vodDecision(b, true)))
	if s.View().MOV.Unsupported != 0 {
		t.Fatal("changes replaced unrelated approvals")
	}
	must(t, s.SaveSource(ctx, src, Subscription{DisabledSites: []string{a.ID}}))
	only := getMOV(t, s, link)
	if len(only.Warehouses) != 1 || only.Warehouses[0].Sites[0].ID != b.ID || only.Warehouses[0].Sites[0].Adapter != movCMSAdapter {
		t.Fatal("review bypassed current station filters")
	}
	on, off := true, false
	must(t, s.SaveSource(ConfirmMOVEmpty(ctx, only.Revision), src, Subscription{Enabled: &off}))
	if len(getMOV(t, s, link).Warehouses) != 0 {
		t.Fatal("disabled source escaped")
	}
	must(t, s.SaveSource(ctx, src, Subscription{Enabled: &on, DisabledSites: []string{}}))
	must(t, s.SaveSource(ctx, src, vodDecision(b, false)))
	if !reflect.DeepEqual(r, getMOV(t, s, link)) || count.Load() != 3 {
		t.Fatal("selection changed link, hit network or cleared independent reviews")
	}
}

func TestMOVVODRefreshInvalidatesReview(t *testing.T) {
	for name, tc := range map[string]struct{ doc, status string }{
		"host":               {strings.Replace(vodConfig, "vod.example.org", "b.example.org", 1), "pending"},
		"path":               {strings.Replace(vodConfig, "vod/", "vod", 1), "pending"},
		"disabled search":    {strings.Replace(vodConfig, `"searchable":1`, `"searchable":0`, 1), "search_off"},
		"auto flag":          {strings.Replace(vodConfig, `"changeable":0`, `"changeable":1`, 1), "pending"},
		"duplicate site":     {`{"sites":[` + vodJSONSite + `,` + vodJSONSite + `]}`, "ambiguous"},
		"new spider":         {`{"spider":"a.jar",` + vodConfig[1:], "dependency"},
		"new site":           {strings.Replace(vodConfig, "vod-test", "other", 1), "pending"},
		"relative":           {strings.Replace(vodConfig, "https://vod.example.org", "", 1), "unverified"},
		"duplicate property": {strings.Replace(vodConfig, `"api":`, `"\u0061pi":"other","api":`, 1), "unverified"},
	} {
		t.Run(name, func(t *testing.T) {
			s, db := testService(t)
			ctx := t.Context()
			const addr = "https://vod.example.org/feeds/root"
			docs := map[string]string{addr: vodConfig}
			count := installResponses(t, s, docs)
			must(t, s.SaveSource(ctx, "", Subscription{URL: addr}))
			link := enableMOV(t, s)
			src := s.View().Sources[0].ID
			item := vodReview(t, s, src, 0, "pending")
			yes := vodDecision(item, true)
			must(t, s.SaveSource(ctx, src, yes))
			active := getMOV(t, s, link)
			docs[addr] = "fail"
			if s.Refresh(ctx, src) == nil || !reflect.DeepEqual(active, getMOV(t, s, link)) {
				t.Fatal("upstream failure discarded a good snapshot")
			}
			docs[addr] = tc.doc
			must(t, s.Refresh(ctx, src))
			vodReview(t, s, src, 0, tc.status)
			saved := bytes.Clone(db.data)
			for _, stale := range []Subscription{yes, vodDecision(item, false)} {
				if s.SaveSource(ctx, src, stale) == nil || !bytes.Equal(saved, db.data) {
					t.Fatal("accepted stale decision or changed stored snapshot")
				}
			}
			if len(s.current.Load().state.Sources[0].MOVVODReviews) != 0 || s.View().MOV.Unsupported != 1 ||
				bytes.Contains(s.current.Load().manifest, []byte("example.org")) {
				t.Fatal("published changed input under an old review")
			}
			docs[addr] = vodConfig
			must(t, s.Refresh(ctx, src))
			restored := vodReview(t, s, src, 0, "pending")
			if restored.MOVVOD.ReviewID == item.MOVVOD.ReviewID || s.SaveSource(ctx, src, yes) == nil {
				t.Fatal("an old admin form approved a withdrawn then restored input")
			}
			if count.Load() != 4 || s.View().MOV.Unsupported != 1 || s.Links()[manifestFile] != link {
				t.Fatal("removed approval was revived or non-subscription request")
			}
		})
	}
}

func TestMOVVODReplacementAndPreUpgrade(t *testing.T) {
	s, db := testService(t)
	ctx := t.Context()
	must(t, s.SaveSource(ctx, "", Subscription{Content: vodConfig}))
	link := enableMOV(t, s)
	id := s.View().Sources[0].ID
	item := vodReview(t, s, id, 0, "pending")
	must(t, s.SaveSource(ctx, id, vodDecision(item, true)))
	// Simulate an old cached feed with no pre-rebase evidence.
	var snapshot state
	must(t, json.Unmarshal(db.data, &snapshot))
	snapshot.Sources[0].Feeds[0].MOVVODInputs = nil
	legacy, err := New(&testDB{data: marshal(snapshot)}, "")
	must(t, err)
	vodReview(t, legacy, id, 0, "unverified")
	if getMOV(t, legacy, link).Warehouses[0].Sites[0].Adapter != "unsupported" {
		t.Fatal("old feed trusted without original input")
	}
	s, err = New(db, "")
	must(t, err)
	change := vodDecision(item, true)
	change.Content = `{"name":"已替换",` + vodConfig[1:]
	if s.SaveSource(ctx, id, change) == nil || s.SaveSource(ctx, "", change) == nil {
		t.Fatal("replacement allowed a combined approval")
	}
	must(t, s.SaveSource(ctx, id, Subscription{Content: change.Content}))
	replacement := vodReview(t, s, id, 0, "pending")
	if replacement.ID != item.ID || replacement.MOVVOD.ReviewID == item.MOVVOD.ReviewID ||
		s.SaveSource(ctx, id, vodDecision(item, true)) == nil {
		t.Fatal("same-site replacement accepted an old decision")
	}
	if s.View().MOV.Unsupported != 1 || len(s.current.Load().state.Sources[0].MOVVODReviews) != 0 {
		t.Fatal("replacement retained a reviewed endpoint")
	}
}

func TestMOVVODReviewsFollowOnlyUnchangedSites(t *testing.T) {
	s, _ := testService(t)
	ctx := t.Context()
	const root = "https://feed.test/mixed"
	const other = `{"api":"https://vod.example.org:443/api.php/provide/vod","key":"next","type":"1",
		"searchable":true,"changeable":"1","filterable":false,"quickSearch":"0"}`
	const plugin = `{"key":"unknown","type":3,"api":"csp_Fixture","searchable":1,"ext":"./unused.js"}`
	docs := map[string]string{root: `{"sites":[` + vodJSONSite + `, /* literal, not this comment */ ` + other + "," + plugin + `]}`}
	n := installResponses(t, s, docs)
	must(t, s.SaveSource(ctx, "", Subscription{URL: root}))
	link := enableMOV(t, s)
	src := s.View().Sources[0].ID
	a := vodReview(t, s, src, 0, "pending")
	b := vodReview(t, s, src, 1, "pending")
	vodReview(t, s, src, 2, "csp")
	must(t, s.SaveSource(ctx, src, vodDecision(a, true)))
	must(t, s.SaveSource(ctx, src, vodDecision(b, true)))
	before := s.current.Load()
	docs[root] = `{"sites":[` + plugin + "," + other + "," + strings.Replace(vodJSONSite, "vod.example.org", "changed.example.org", 1) + `]}`
	must(t, s.Refresh(ctx, src))
	current := vodReview(t, s, src, 1, "approved")
	changed := vodReview(t, s, src, 2, "pending")
	if current.MOVVOD.ReviewID != b.MOVVOD.ReviewID || changed.MOVVOD.ReviewID == a.MOVVOD.ReviewID ||
		len(before.state.Sources[0].MOVVODReviews) != 2 || len(s.current.Load().state.Sources[0].MOVVODReviews) != 1 {
		t.Fatal("refresh did not scope the decision to the changed site")
	}
	sites := getMOV(t, s, link).Warehouses[0].Sites
	if sites[1].ID != b.ID || !sites[1].Searchable || !sites[1].Changeable ||
		sites[1].Params["apiUrl"] != "https://vod.example.org:443/api.php/provide/vod" ||
		sites[2].ID != a.ID || sites[2].Adapter != "unsupported" || len(sites[2].Params) != 0 || n.Load() != 2 {
		t.Fatal("reorder, changed host or original URL spelling")
	}
}

func TestMOVVODPolicy(t *testing.T) {
	// No credential-bearing endpoint, hidden dependency, duplicate or
	// externally supplied adapter can even enter the admin approval flow.
	bad := map[string]string{
		"no type":                strings.Replace(vodJSONSite, `"type":1,`, "", 1),
		"string with whitespace": strings.Replace(vodJSONSite, `"type":1`, `"type":" 1 "`, 1),
		"numeric exponent":       strings.Replace(vodJSONSite, `"type":1`, `"type":1e0`, 1),
		"type3":                  strings.Replace(vodJSONSite, `"type":1`, `"type":3`, 1),
		"missing key":            strings.Replace(vodJSONSite, `"key":"vod-test",`, "", 1),
		"no search flag":         strings.Replace(vodJSONSite, `,"searchable":1`, "", 1),
		"unknown search":         strings.Replace(vodJSONSite, `"searchable":1`, `"searchable":"yes"`, 1),
		"invalid flag":           strings.Replace(vodJSONSite, `"changeable":0`, `"changeable":{}`, 1),
	}
	for _, key := range []string{"adapter", "params", "ext", "playUrl", "jar", "header", "headers", "url", "apiUrl", "token", "password", "unknown"} {
		bad[key] = `{"` + key + `":"must-not-escape",` + vodJSONSite[1:]
	}
	s, _ := testService(t)
	link := enableMOV(t, s)
	for name, site := range bad {
		t.Run(name, func(t *testing.T) {
			doc := `{"sites":[` + site + `]}`
			must(t, s.SaveSource(t.Context(), "", Subscription{Name: name, Content: doc}))
			src := s.View().Sources[len(s.View().Sources)-1]
			items, err := s.Inspect(src.ID)
			must(t, err)
			if len(items) != 1 || items[0].MOVVOD == nil || items[0].MOVVOD.ReviewID != "" ||
				bytes.Contains(marshal(items), []byte("must-not-escape")) {
				t.Fatal("unsafe candidate")
			}
			fake := vodDecision(items[0], true)
			if s.SaveSource(t.Context(), src.ID, fake) == nil {
				t.Fatal("approved unsupported")
			}
		})
	}
	for _, w := range getMOV(t, s, link).Warehouses {
		if w.Sites[0].Adapter != "unsupported" || len(w.Sites[0].Params) != 0 {
			t.Fatal("unsafe station in published manifest")
		}
	}
	for _, extra := range []string{`"spider":""`, `"headers":[]`, `"parses":[]`, `"flags":null`, `"video":{"sites":[]}`, `"unrecognized":true`} {
		doc := `{` + extra + "," + vodConfig[1:]
		v, err := parseJSON([]byte(doc))
		must(t, err)
		if len(movVODInputs("a", object(v), []byte(doc))) != 0 {
			t.Fatal("ambient dependencies accepted")
		}
	}
}

func TestMOVVODLiteralDomains(t *testing.T) {
	for _, raw := range []string{vodEndpoint, strings.TrimSuffix(vodEndpoint, "/"), "https://VoD.example.org:443/api.php/provide/vod/"} {
		if movCMSHost(raw) != "vod.example.org" {
			t.Fatal("public DNS syntax")
		}
	}
	for _, host := range []string{
		"localhost", "local", "x.localhost", "foo.home.arpa", "example.test", "site.invalid", "sample.internal", "co.uk",
		"127.0.0.1", "127.1", "0x7f000001", "192.168.1.1", "[::1]", "2130706433", "example.org:", "example.org:80",
		"example.org:0443", "a.example.org:8443", "a..example.org", "-x.example.org", "a_.example.org",
		"account:pass@example.org", "another.example.org@vod.example.org", "x.example.org.", "%78.example.org",
		strings.Repeat("a", 64) + ".example.org",
	} {
		if movCMSHost("https://"+host+"/api.php/provide/vod") != "" {
			t.Error("accepted invalid host syntax")
		}
	}
	for _, raw := range []string{
		" https://vod.example.org/api.php/provide/vod", strings.Replace(vodEndpoint, "https", "http", 1),
		vodEndpoint + "?key=private", vodEndpoint + "?", vodEndpoint + "#", vodEndpoint + "\n", vodEndpoint + "/",
		vodEndpoint + "index", vodEndpoint + "./", strings.Replace(vodEndpoint, "api", "%61pi", 1),
		strings.Replace(vodEndpoint, "provide", "a/../provide", 1), strings.Replace(vodEndpoint, "provide", "Provide", 1),
	} {
		if movCMSHost(raw) != "" {
			t.Error("accepted non-literal endpoint")
		}
	}
}
