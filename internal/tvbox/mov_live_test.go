package tvbox

import (
	"bytes"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

const pairedMOVFixture = `{"lives":[
 {"name":"Entry","ua":"entry-agent","groups":[{"name":"Main","channels":[
  {"name":"One","tvgId":"station.1","url":"http://a.invalid/live.php?q=One"},
  {"name":"Only here","url":"http://a.invalid/solo"}]}]},
 {"name":"Backup","groups":[{"name":"General","channels":[
  {"name":"One","ua":"good","url":"http://b.invalid/playlist.m3u8?sig=abc%2Bxyz&part=1"},
  {"name":"One","ua":"different","url":"http://b.invalid/playlist.m3u8?sig=abc%2Bxyz&part=1"},
  {"name":"One","ua":"good","url":"http://b.invalid/playlist.m3u8?sig=abc%2Bxyz&part=1"}]}]},
 {"name":"Outside","groups":[{"name":"Elsewhere","channels":[
  {"name":"One","url":"https://outside.invalid/one"}]}]}
]}`

func pairForTest(t *testing.T, s *Service, id string) (MOVLivePair, map[string]string) {
	t.Helper()
	rows, err := s.Inspect(id)
	must(t, err)
	pair := MOVLivePair{LeftGroup: "Main", RightGroup: "General"}
	ids := make(map[string]string)
	for _, item := range rows {
		switch item.Group {
		case pair.LeftGroup:
			pair.LeftListID = item.ListID
		case pair.RightGroup:
			pair.RightListID = item.ListID
		}
		if item.Kind == "line" && item.Name == "One" {
			ids[item.request.UA] = item.ID
		}
	}
	return pair, ids
}

func TestMOVLivePairsPreserveCardsAndRecover(t *testing.T) {
	s, db := testService(t)
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: pairedMOVFixture}))
	link := enableMOV(t, s)
	original := getMOV(t, s, link)
	old := s.current.Load()
	id := s.View().Sources[0].ID
	pair, ids := pairForTest(t, s, id)
	pairs := []MOVLivePair{pair}
	must(t, s.SaveSource(t.Context(), id, Subscription{MOVLivePairs: pairs}))
	pairs[0].LeftGroup = "edited outside"
	s.View().Sources[0].MOVLivePairs[0].RightGroup = "edited in draft"
	if s.View().Sources[0].MOVLivePairs[0] != pair {
		t.Fatal("pair settings alias caller data")
	}
	first := getMOV(t, s, link)
	if first.Revision == original.Revision || len(first.Channels) != 4 || s.View().MOV.Lines != 8 {
		t.Fatal("unexpected pair counts")
	}
	for i, ch := range first.Channels {
		prior := original.Channels[i]
		if ch.ID != prior.ID || ch.Name != prior.Name || ch.Group != prior.Group || ch.TVGID != prior.TVGID {
			t.Fatal("changed original channel or programme identity")
		}
		if i == 1 || i == 3 {
			if !reflect.DeepEqual(ch, prior) {
				t.Fatal("unmapped card altered")
			}
		} else if len(ch.Lines) != 3 || !reflect.DeepEqual(ch.Lines[:len(prior.Lines)], prior.Lines) {
			t.Fatal("lost stable native lines, ordering or headers")
		}
	}
	// Only the explicit check may contact our controlled origins. Simulate
	// a redirect returning 660 and two same-URL variants with different UAs.
	var calls atomic.Int32
	var recovered atomic.Bool
	s.client = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		h := http.Header{}
		status, body := 200, ""
		switch req.URL.Host {
		case "a.invalid":
			if req.URL.Path != "/live.php" || req.URL.RawQuery != "q=One" || req.Header.Get("User-Agent") != "entry-agent" {
				t.Error("probe did not use the selected original entry")
			}
			status = 302
			h.Set("Location", "http://redirect.invalid/live")
		case "redirect.invalid":
			status = 660
			if recovered.Load() {
				status, body = 200, strings.Repeat("G"+strings.Repeat("0", 187), 4)
			}
		case "b.invalid":
			if req.Header.Get("User-Agent") == "good" {
				body = "#EXTM3U\n#EXTINF:6,\nsegment.ts\n"
				if req.URL.Path == "/segment.ts" {
					body = strings.Repeat("G"+strings.Repeat("0", 187), 4)
				}
			} else {
				status = 404
			}
		default:
			t.Error("unexpected request outside selected lines")
		}
		return &http.Response{StatusCode: status, Request: req, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	results, err := s.Check(t.Context(), id, []string{ids["entry-agent"], ids["good"], ids["different"]})
	must(t, err)
	if results[ids["entry-agent"]].Code != 660 || results[ids["good"]].Status != "pass" || results[ids["different"]].Code != 404 {
		t.Fatal("incorrect check results")
	}
	tag := `W/"` + first.Revision + `"`
	fetchMOV(t, s, "GET", link, tag, 200)
	after := getMOV(t, s, link)
	unique := make(map[string]bool)
	for _, i := range []int{0, 2} {
		ch := after.Channels[i]
		best := ch.Lines[0]
		if best.Label != "Backup" || best.Headers["User-Agent"] != "good" ||
			best.URL != "http://b.invalid/playlist.m3u8?sig=abc%2Bxyz&part=1" {
			t.Fatal("top ranked usable variant missing")
		}
		for _, l := range ch.Lines {
			if unique[l.ID] || l.ID != movLineID(ch.ID, l) {
				t.Fatal("line identity reused across channel scopes")
			}
			unique[l.ID] = true
		}
	}
	if !bytes.Equal(old.manifest, marshal(original)) || !reflect.DeepEqual(old.files, s.current.Load().files) ||
		!reflect.DeepEqual(old.configs, s.current.Load().configs) || s.Links()[manifestFile] != link {
		t.Fatal("changed legacy files, old readers or shared link")
	}
	restored, err := New(db, "")
	must(t, err)
	if !reflect.DeepEqual(getMOV(t, restored, link), after) {
		t.Fatal("restart changed published order")
	}
	// Rechecking the same winner changes only the observation timestamp.
	_, err = s.Check(t.Context(), id, []string{ids["good"]})
	must(t, err)
	fetchMOV(t, s, "GET", link, `W/"`+after.Revision+`"`, 304)
	// A new successful check rehabilitates the original 660 line. Both
	// entries now have equally strong evidence: use each card's native first.
	recovered.Store(true)
	results, err = s.Check(t.Context(), id, []string{ids["entry-agent"]})
	must(t, err)
	if res := results[ids["entry-agent"]]; res.Status != "pass" || res.Failures != 0 {
		t.Fatal("recovered line kept its old 660 verdict")
	}
	n := getMOV(t, s, link)
	if n.Revision == after.Revision || n.Channels[0].Lines[0].Label != "Entry" ||
		n.Channels[2].Lines[0].Headers["User-Agent"] != "good" {
		t.Fatal("did not recover native priority on equal evidence")
	}
	must(t, s.SaveSource(t.Context(), id, Subscription{DisabledLines: []string{ids["good"]}}))
	for _, c := range getMOV(t, s, link).Channels {
		for _, l := range c.Lines {
			if l.Headers["User-Agent"] == "good" {
				t.Fatal("excluded line reappeared via paired group")
			}
		}
	}
	must(t, s.SaveSource(t.Context(), id, Subscription{DisabledLines: []string{}, MOVLivePairs: []MOVLivePair{}}))
	if !reflect.DeepEqual(getMOV(t, s, link), original) || calls.Load() != 9 {
		t.Fatal("unpair failed, or publication made unexpected external requests")
	}
}

func TestMOVLivePairsSameGuideAndIdenticalVariants(t *testing.T) {
	for _, sameGuide := range []bool{false, true} {
		s, _ := testService(t)
		// A native and a peer with identical transport. Two other rows
		// share their URL and UA but need different effective headers.
		raw := `{"lives":[
		 {"name":"Primary","groups":[{"name":"Main","channels":[
		  {"name":"One","tvgId":"station.1","url":"https://a.invalid/1"}]}]},
		 {"name":"Secondary","groups":[{"name":"General","channels":[
		  {"name":"One","url":"https://a.invalid/1"},
		  {"name":"One","url":"https://a.invalid/1","referer":"https://ref.invalid"},
		  {"name":"One","url":"https://a.invalid/1","origin":"https://origin.invalid"}]}]}
		]}`
		if sameGuide {
			raw = strings.ReplaceAll(raw, `"name":"One","url":"https://a.invalid/1"`, `"name":"One","tvgId":"station.1","url":"https://a.invalid/1"`)
		}
		must(t, s.SaveSource(t.Context(), "", Subscription{Content: raw}))
		link := enableMOV(t, s)
		src := s.View().Sources[0]
		pair, _ := pairForTest(t, s, src.ID)
		must(t, s.SaveSource(t.Context(), src.ID, Subscription{MOVLivePairs: []MOVLivePair{pair}}))
		// The already-merged guide case must still sort native lines
		// without republishing them or inventing a second card.
		rows, err := s.Inspect(src.ID)
		must(t, err)
		installResponses(t, s, map[string]string{"https://a.invalid/1": strings.Repeat("G"+strings.Repeat("0", 187), 4)})
		_, err = s.Check(t.Context(), src.ID, []string{rows[3].ID})
		must(t, err)
		m := getMOV(t, s, link)
		want := 2
		if sameGuide {
			want = 1
		}
		if len(m.Channels) != want || s.View().MOV.Lines != 3*want {
			t.Fatalf("same guide %v: duplicated a card or identical line", sameGuide)
		}
		for _, ch := range m.Channels {
			if len(ch.Lines) != 3 || ch.Lines[0].Headers["Origin"] == "" || ch.Lines[2].Headers["Referer"] == "" {
				t.Fatal("missing ranked Origin or Referer variant")
			}
		}
	}
}

func TestMOVLivePairValidation(t *testing.T) {
	s, db := testService(t)
	const root = "https://feed.invalid/index"
	calls := installResponses(t, s, map[string]string{
		root: `{"urls":[{"url":"/first"},{"url":"/second"}]}`,
		"https://feed.invalid/first": `{"lives":[
		 {"name":"List1","groups":[
		  {"name":"Main","channels":[{"name":"One","tvgId":"tv1","url":"https://a.invalid/one"}]},
		  {"name":"Other","channels":[{"name":"One","url":"https://b.invalid/one"}]}]},
		 {"name":"List2","groups":[{"name":"General","channels":[{"name":"One","url":"https://c.invalid/one"}]}]}
		]}`,
		"https://feed.invalid/second": `{"groups":[{"name":"Elsewhere","channels":[{"name":"One","url":"https://d.invalid/one"}]}]}`,
	})
	must(t, s.SaveSource(t.Context(), "", Subscription{URL: root}))
	link := enableMOV(t, s)
	id := s.View().Sources[0].ID
	pair, _ := pairForTest(t, s, id)
	rows, err := s.Inspect(id)
	must(t, err)
	lists := make(map[string]string)
	for _, r := range rows {
		lists[r.Group] = r.ListID
	}
	left, right := pair.LeftListID, pair.RightListID
	original := bytes.Clone(db.data)
	for reason, pairs := range map[string][]MOVLivePair{
		"same list":       {{left, "Main", left, "Other"}},
		"other warehouse": {{left, "Main", lists["Elsewhere"], "Elsewhere"}},
		"missing group":   {{left, "Other", right, "Missing"}},
		"wrong list":      {{left, "General", right, "Main"}},
		"address":         {{left, "Main", "https://c.invalid/one", "General"}},
		"duplicate":       {pair, pair},
		"overlap":         {pair, {left, "Other", right, "General"}},
		"reversed":        {pair, {right, "General", left, "Main"}},
		"too many":        make([]MOVLivePair, 33),
	} {
		if s.SaveSource(t.Context(), id, Subscription{MOVLivePairs: pairs}) == nil || !bytes.Equal(original, db.data) {
			t.Errorf("invalid setting committed: %s", reason)
		}
	}
	must(t, s.SaveSource(t.Context(), id, Subscription{MOVLivePairs: []MOVLivePair{pair}}))
	paired := getMOV(t, s, link)
	if len(paired.Channels) != 4 || len(paired.Channels[0].Lines) != 2 ||
		len(paired.Channels[1].Lines) != 1 || len(paired.Channels[3].Lines) != 1 || calls.Load() != 3 {
		t.Fatal("pair crossed a warehouse, group or request boundary")
	}
	must(t, s.SaveSource(t.Context(), id, Subscription{Name: "Rename only"}))
	if s.View().Sources[0].MOVLivePairs[0] != pair {
		t.Fatal("metadata edit removed pair")
	}
	if s.SaveSource(t.Context(), id, Subscription{Content: pairedMOVFixture, MOVLivePairs: []MOVLivePair{pair}}) == nil {
		t.Fatal("accepted stale pair on subscription replacement")
	}
	must(t, s.SaveSource(t.Context(), id, Subscription{Content: pairedMOVFixture}))
	if len(s.View().Sources[0].MOVLivePairs) != 0 || s.View().MOV.Lines != 5 {
		t.Fatal("source replacement kept a stale association")
	}
}

func TestMOVLivePairsDoNotGuess(t *testing.T) {
	const left = `"tvgId":"station.1",`
	const duplicateFirst = `{"groups":[{"name":"Region","channels":[{"name":"One","tvgId":"station.1",
	 "url":"http://a.invalid/live.php?q=One","ua":"entry-agent"}]}]}`
	const extraLast = `{"groups":[{"name":"Region","channels":[{"name":"One","tvgId":"station.1",
	 "url":"https://e.invalid/extra"}]}]}`
	for _, tt := range []struct{ name, change, to, before, after string }{
		{"both guides absent", left, "", "", ""},
		{"guide mismatch", `"url":"http://b.`, `"tvgId":"station.2","url":"http://b.`, "", ""},
		{"invalid guide", left, `"tvgId":"https://invalid.test/",`, "", ""},
		{"ambiguous guide on one side", `"name":"Only here"`, `"name":"One","tvgId":"station.2"`, "", ""},
		{"regional suffix", `"name":"One","ua":`, `"name":"One South","ua":`, "", ""},
		{"case only", `"name":"One","ua":`, `"name":"one","ua":`, "", ""},
		{"identical line first owned elsewhere", "", "", duplicateFirst, ""},
		{"third group on same global card", "", "", "", extraLast},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := testService(t)
			if tt.before != "" {
				must(t, s.SaveSource(t.Context(), "", Subscription{Content: tt.before}))
			}
			raw := strings.ReplaceAll(pairedMOVFixture, tt.change, tt.to)
			must(t, s.SaveSource(t.Context(), "", Subscription{Content: raw}))
			id := s.View().Sources[len(s.View().Sources)-1].ID
			if tt.after != "" {
				must(t, s.SaveSource(t.Context(), "", Subscription{Content: tt.after}))
			}
			link := enableMOV(t, s)
			for _, ch := range s.View().Channels {
				must(t, s.EditChannel(t.Context(), ch.ID, ChannelRule{Name: "Same title", Group: "Same group"}))
			}
			before := getMOV(t, s, link)
			pair, _ := pairForTest(t, s, id)
			must(t, s.SaveSource(t.Context(), id, Subscription{MOVLivePairs: []MOVLivePair{pair}}))
			if !reflect.DeepEqual(getMOV(t, s, link), before) {
				t.Fatal("inferred a match from an ambiguous identity or display override")
			}
		})
	}
}

func TestMOVLivePairsRefreshAndPreference(t *testing.T) {
	s, _ := testService(t)
	const srcURL = "https://feed.invalid/multi"
	fixtures := map[string]string{
		srcURL: pairedMOVFixture,
		"http://b.invalid/playlist.m3u8?sig=abc%2Bxyz&part=1": strings.Repeat("G"+strings.Repeat("0", 187), 4),
	}
	requests := installResponses(t, s, fixtures)
	must(t, s.SaveSource(t.Context(), "", Subscription{URL: srcURL}))
	link := enableMOV(t, s)
	src := s.View().Sources[0]
	pair, ids := pairForTest(t, s, src.ID)
	menu := src.LiveMenus[0]
	prefer := LivePreference{FeedID: menu.FeedID, ListID: menu.Lists[0].ID}
	must(t, s.SaveSource(t.Context(), src.ID, Subscription{MOVLivePairs: []MOVLivePair{pair}, PreferredLive: &prefer}))
	assertFirst := func(want string) {
		t.Helper()
		covered := 0
		for _, ch := range getMOV(t, s, link).Channels {
			if ch.Name != "One" || ch.Group == "Elsewhere" {
				continue
			}
			covered++
			if len(ch.Lines) != 3 || ch.Lines[0].Headers["User-Agent"] != want {
				t.Errorf("wrong line order on %s, want %s first", ch.Group, want)
			}
		}
		if covered != 2 {
			t.Fatal("paired cards not found")
		}
	}
	assertFirst("entry-agent")
	_, err := s.Check(t.Context(), src.ID, []string{ids["good"]})
	must(t, err)
	assertFirst("good")
	v := getMOV(t, s, link)
	must(t, s.Refresh(t.Context(), src.ID))
	if !reflect.DeepEqual(getMOV(t, s, link), v) {
		t.Fatal("identical refresh lost ordering or changed the revision")
	}
	// The URL did not change. Replacing just this header must evict the
	// previous winner's record and both copies of the old line.
	fixtures[srcURL] = strings.ReplaceAll(pairedMOVFixture, `"good"`, `"new"`)
	must(t, s.Refresh(t.Context(), src.ID))
	assertFirst("entry-agent")
	if len(s.current.Load().state.Sources[0].Checks) != 0 || bytes.Contains(s.current.Load().manifest, []byte(`"good"`)) {
		t.Fatal("old header or health survived rotation")
	}
	prefer.ListID = menu.Lists[1].ID
	must(t, s.SaveSource(t.Context(), src.ID, Subscription{PreferredLive: &prefer}))
	assertFirst("new")
	off, on := false, true
	prior := getMOV(t, s, link)
	must(t, s.SaveSource(ConfirmMOVEmpty(t.Context(), prior.Revision), src.ID, Subscription{Enabled: &off}))
	if len(getMOV(t, s, link).Channels) != 0 {
		t.Fatal("disabled source still contributed candidates")
	}
	must(t, s.SaveSource(t.Context(), src.ID, Subscription{Enabled: &on}))
	if !reflect.DeepEqual(getMOV(t, s, link), prior) || requests.Load() != 4 {
		t.Fatal("re-enabling changed publication or probed a line")
	}
}

func TestMOVLivePairsRankUnknownLimitedAndDisconnected(t *testing.T) {
	const config = `{"lives":[
	 {"name":"Entry","groups":[{"name":"Main","channels":[
	  {"name":"One","tvgId":"one","url":"http://live.invalid/failed"}]}]},
	 {"name":"Backup","groups":[{"name":"General","channels":[
	  {"name":"One","urls":["http://live.invalid/disconnect","http://live.invalid/limited",
	    "http://live.invalid/untested","http://live.invalid/ok"]}]}]}
	]}`
	s, _ := testService(t)
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: config}))
	link := enableMOV(t, s)
	src := s.View().Sources[0]
	pair, _ := pairForTest(t, s, src.ID)
	must(t, s.SaveSource(t.Context(), src.ID, Subscription{MOVLivePairs: []MOVLivePair{pair}}))
	rows, err := s.Inspect(src.ID)
	must(t, err)
	var ids []string
	for _, r := range rows {
		if !strings.HasSuffix(r.request.URL, "/untested") {
			ids = append(ids, r.ID)
		}
	}
	s.client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		code, body := 200, ""
		switch r.URL.Path {
		case "/failed":
			code = 660
		case "/disconnect":
			return nil, io.ErrUnexpectedEOF
		case "/limited":
			code = 403
		case "/ok":
			body = strings.Repeat("G"+strings.Repeat("0", 187), 4)
		default:
			t.Error("contacted an unselected line")
		}
		return &http.Response{StatusCode: code, Request: r, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	_, err = s.Check(t.Context(), src.ID, ids)
	must(t, err)
	m := getMOV(t, s, link)
	if len(m.Channels) != 2 || m.Policy.MaxAttempts != 3 || s.View().MOV.Lines != 10 {
		t.Fatal("attempt limit truncated candidates or a failed line was removed")
	}
	for _, c := range m.Channels {
		var got []string
		for _, l := range c.Lines {
			got = append(got, strings.TrimPrefix(l.URL, "http://live.invalid/"))
		}
		if strings.Join(got, ",") != "ok,untested,disconnect,limited,failed" {
			t.Fatalf("unexpected same-channel failover order %v", got)
		}
	}
}
