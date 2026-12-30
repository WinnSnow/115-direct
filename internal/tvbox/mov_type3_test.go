package tvbox

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestMOVType3DeclarationsOnly(t *testing.T) {
	s, _ := testService(t)
	ctx := t.Context()
	calls := installResponses(t, s, nil)
	const raw = `{"spider":"./secret-plugin.jar","sites":[
		{"key":"a","type":3,"api":"csp_Secret","searchable":0},
		{"key":"b","type":"3","api":"./secret-script.JS?key=secret","changeable":false,"quickSearch":0},
		{"key":"c","type":3,"api":"csp_Secret","ext":{"json":"./secret-input.json"},"searchable":"1","changeable":"1","quickSearch":"1"},
		{"key":"d","type":3,"api":"csp_Secret","ext":{"siteUrl":"https://secret.test","Cloud-drive":"secret"},"searchable":"true","changeable":2},
		{"key":"e","type":3,"api":"csp_Secret","ext":{"embynumber":0}},
		{"key":"f","type":3,"api":"csp_Secret","ext":{"config":"secret"}},
		{"key":"g","type":3,"api":"csp_Secret","ext":{"Cloud-drive":"secret"}},
		{"key":"h","type":3,"api":"csp_Secret","ext":{"name":"secret"}},
		{"key":"i","type":3,"api":"csp_Secret","ext":"https://secret.test/"},
		{"key":"j","type":3,"api":"csp_Secret","ext":"secret"},
		{"key":"k","type":3,"api":"csp_Secret","ext":true,"searchable":null,"changeable":[],"quickSearch":42},
		{"key":"l","type":3,"api":"unknown","ext":"secret"},
		{"key":"m","type":3,"api":"csp_AListGuard","adapter":"alist.fs.v3.v1","params":{"apiOrigin":"https://secret.test"}}
	]}`
	// Use absolute references so the test needs no public endpoint.
	doc := strings.ReplaceAll(raw, `"./`, `"https://secret.test/`)
	must(t, s.SaveSource(ctx, "", Subscription{Content: doc, Name: "测试"}))
	src := s.View().Sources[0].ID
	link := enableMOV(t, s)
	before := getMOV(t, s, link)
	rows, err := s.Inspect(src)
	must(t, err)
	want := []string{"class_only", "script", "json_ref", "site_url", "library", "profile",
		"cloud", "parameters", "url", "text", "unknown", "unknown", "class_only"}
	if len(rows) != len(want) || s.View().MOV.Unsupported != len(want) {
		t.Fatal("unexpected Type 3 count")
	}
	reviews := make(map[string]string)
	contexts := make(map[string]string)
	for i, item := range rows {
		r := item.MOVVOD
		if r == nil || r.Type3 == nil || item.Checkable || r.ReviewID != "" || r.Adapter != "" || r.Host != "" {
			t.Fatalf("row %d: proposed a probe or an approval", i)
		}
		info := r.Type3
		if info.Kind != want[i] || len(info.ContextID) != 24 || info.Searchable != (i != 0 && i != 3 && i != 10) ||
			info.Changeable != (i != 1 && i != 3 && i != 10) {
			t.Fatalf("row %d: unexpected declaration %s", i, info.Kind)
		}
		if (info.QuickSearch != nil) != (i == 1 || i == 2) || info.QuickSearch != nil && *info.QuickSearch != (i == 2) {
			t.Fatalf("row %d: lost or inferred a quick search flag", i)
		}
		reviews[item.ID], contexts[item.ID] = "pass", info.ContextID
		if bytes.Contains(s.current.Load().manifest, []byte(info.ContextID)) ||
			bytes.Contains(marshal(item), []byte(info.feedStamp)) {
			t.Fatal("private review state escaped")
		}
	}
	for _, b := range [][]byte{marshal(rows), s.current.Load().manifest} {
		if bytes.Contains(bytes.ToLower(b), []byte("secret")) || bytes.Contains(b, []byte("alist.fs.v3.v1")) {
			t.Fatal("exposed raw declarations or accepted injected adapter")
		}
	}
	if _, err := s.Check(ctx, src, []string{rows[0].ID}); err == nil {
		t.Fatal("server attempted to probe a client-only site")
	}
	must(t, s.SaveSource(ctx, src, Subscription{SiteReviews: reviews, SiteReviewContexts: contexts}))
	if calls.Load() != 0 || !reflect.DeepEqual(before, getMOV(t, s, link)) {
		t.Fatal("manual evidence enabled publication or triggered network access")
	}
	if bytes.Contains(s.current.Load().manifest, []byte("quick")) || !before.Warehouses[0].Sites[1].Searchable {
		t.Fatal("quick search flag escaped into RC1 or disabled ordinary search")
	}
	for _, site := range before.Warehouses[0].Sites {
		if site.Adapter != "unsupported" || len(site.Params) != 0 {
			t.Fatal("unknown Type 3 enabled")
		}
	}
}

func TestMOVType3ReviewScope(t *testing.T) {
	const (
		base = "https://input.test/"
		a    = `{"key":"same","type":3,"api":"csp_One","ext":{"name":"first"}}`
		b    = `{"key":"other","type":3,"api":"csp_Two"}`
	)
	const doc = `{"name":"old","logo":"badge","spider":"root","parses":["parser"],"hosts":["host"],
		"headers":{"name":"header"},"rules":["rule"],"unknown":{"option":1},
		"video":{"spider":"nested","headers":{"name":"child"},"sites":[` + a + `,` + b + `]},
		"lives":[{"name":"旧台","channels":[{"name":"频道","url":"https://live.test/video"}]}]}`
	for _, tc := range []struct {
		name, old, replacement string
		retain                 bool
	}{
		{"root-spider", "root", "changed", false},
		{"child-spider", "nested", "changed", false},
		{"root-header", "header\"", "changed\"", false},
		{"child-header", "child", "changed", false},
		{"parses", "parser", "changed", false},
		{"hosts", `"host"`, `"changed"`, false},
		{"rules", `"rule"`, `"changed"`, false},
		{"extra", `"option":1`, `"option":2`, false},
		{"station", "first", "changed", false},
		{"other-site", "csp_Two", "csp_Three", true},
		{"order", a + "," + b, b + "," + a, true},
		{"name", `"old"`, `"new"`, true},
		{"logo", "badge", "changed", true},
		{"live", "/video\"", "/changed\"", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db := testService(t)
			ctx := t.Context()
			docs := map[string]string{
				base:       `{"urls":[{"name":"甲","url":"./a"},{"name":"乙","url":"./b"}]}`,
				base + "a": doc,
				base + "b": `{"sites":[` + a + `]}`,
			}
			installResponses(t, s, docs)
			must(t, s.SaveSource(ctx, "", Subscription{URL: base}))
			link := enableMOV(t, s)
			id := s.View().Sources[0].ID
			one := vodReview(t, s, id, 0, "csp")
			two := vodReview(t, s, id, 3, "csp")
			c1, c2 := one.MOVVOD.Type3.ContextID, two.MOVVOD.Type3.ContextID
			if c1 == c2 || one.ID == two.ID {
				t.Fatal("same key collided across warehouses")
			}
			// No expected contexts: preserve manual records from older clients.
			must(t, s.SaveSource(ctx, id, Subscription{SiteReviews: map[string]string{one.ID: "pass", two.ID: "login"}}))
			before := getMOV(t, s, link)
			s, err := New(db, "")
			must(t, err)
			if vodReview(t, s, id, 0, "csp").Result.Manual != "pass" {
				t.Fatal("old manual record lost on restart")
			}
			docs[base+"a"] = strings.Replace(doc, tc.old, tc.replacement, 1)
			if docs[base+"a"] == doc {
				t.Fatal("test did not change a field")
			}
			installResponses(t, s, docs)
			must(t, s.Refresh(ctx, id))
			i := 0
			if tc.name == "order" {
				i = 1
			}
			updated, other := vodReview(t, s, id, i, "csp"), vodReview(t, s, id, 3, "csp")
			if updated.ID != one.ID || (updated.Result.Manual == "pass") != tc.retain ||
				(updated.MOVVOD.Type3.ContextID == c1) != tc.retain || other.Result.Manual != "login" ||
				other.MOVVOD.Type3.ContextID != c2 || s.Links()[manifestFile] != link {
				t.Fatal("wrong station or dependency invalidation")
			}
			if tc.name != "live" && tc.name != "order" && !reflect.DeepEqual(before, getMOV(t, s, link)) {
				t.Fatal("internal-only change mutated the published catalog")
			}
			both := map[string]string{one.ID: "search", two.ID: ""}
			old := s.current.Load()
			saved := bytes.Clone(db.data)
			invalid := []map[string]string{
				{one.ID: c2, two.ID: c1}, {one.ID: c1}, {two.ID: c2}, {}, {"unknown": c1},
			}
			if !tc.retain {
				invalid = append(invalid, map[string]string{one.ID: c1, two.ID: c2})
			}
			for _, bad := range invalid {
				if s.SaveSource(ctx, id, Subscription{SiteReviews: both, SiteReviewContexts: bad, DisabledSites: []string{one.ID}}) == nil ||
					s.current.Load() != old || !bytes.Equal(db.data, saved) {
					t.Fatal("stale review changed selection or saved a partial result")
				}
			}
			must(t, s.SaveSource(ctx, id, Subscription{SiteReviews: both, SiteReviewContexts: map[string]string{
				one.ID: updated.MOVVOD.Type3.ContextID, two.ID: c2,
			}}))
			if vodReview(t, s, id, i, "csp").Result.Manual != "search" || vodReview(t, s, id, 3, "csp").Result.Manual != "" {
				t.Fatal("current review was not saved")
			}
		})
	}
}

func TestMOVType3DuplicateAndReplacement(t *testing.T) {
	s, db := testService(t)
	ctx := t.Context()
	const entry = `{"key":"same","type":3,"api":"csp_First"}`
	const single = `{"sites":[` + entry + `]}`
	const twins = `{"sites":[` + entry + `,{"key":"same","type":3,"api":"csp_Changed"}]}`
	const input = "https://input.test/feed"
	docs := map[string]string{input: single}
	installResponses(t, s, docs)
	must(t, s.SaveSource(ctx, "", Subscription{URL: input}))
	src := s.View().Sources[0].ID
	row := vodReview(t, s, src, 0, "csp")
	update := Subscription{SiteReviews: map[string]string{row.ID: "pass"}, SiteReviewContexts: map[string]string{row.ID: row.MOVVOD.Type3.ContextID}}
	must(t, s.SaveSource(ctx, src, update))
	old := bytes.Clone(db.data)
	update.Content = twins
	if s.SaveSource(ctx, src, update) == nil || !bytes.Equal(old, db.data) {
		t.Fatal("stamped review accepted alongside source replacement")
	}
	docs[input] = twins
	must(t, s.Refresh(ctx, src))
	r := vodReview(t, s, src, 0, "ambiguous")
	if r.MOVVOD.Type3.Kind != "ambiguous" || r.MOVVOD.Type3.ContextID != "" || r.Result.Manual != "" ||
		s.SaveSource(ctx, src, Subscription{SiteReviews: update.SiteReviews}) == nil {
		t.Fatal("ambiguous identity retained a result")
	}
	docs[input] = single
	must(t, s.Refresh(ctx, src))
	if vodReview(t, s, src, 0, "csp").Result.Manual != "" {
		t.Fatal("duplicate resolution revived an old record")
	}
}
