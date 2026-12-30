package tvbox

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestMOVUpstreamPreconditionIsNotADeadLine(t *testing.T) {
	// This is the upstream's response, not a manifest authentication failure.
	// A rejected request cannot be evidence for bulk dead-line exclusion.
	for _, stage := range []string{"站点目录", "直播入口", "分片"} {
		result := checkHTTP(stage, 412)
		if result.Code != 412 || result.Status != "limited" || result.Failures != 0 ||
			result.Detail != stage+" HTTP 412" || movLiveRank(result, false) != movLiveRank(checkHTTP(stage, 403), false) {
			t.Fatal("lost the request stage or treated a 412 as unavailable media")
		}
	}
}

// The player may block cleartext. MaxAttempts limits actual attempts, not
// the rows published to the player: the first usable URL might be line 4.
func TestMOVTransportMatrix(t *testing.T) {
	const fixture = `{"lives":[{"name":"primary","groups":[
  {"name":"north","channels":[
    {"name":"A","urls":["http://lan.invalid:8080/1","http://lan.invalid:8080/2","http://lan.invalid:8080/3",
                        "https://edge.invalid/a?x=v%2BF&ts=1","https://edge.invalid/b"]},
    {"name":"H","url":"http://lan.invalid:8080/1"},
    {"name":"S","url":"https://edge.invalid/b"}]},
  {"name":"south","channels":[{"name":"A","url":"https://edge.invalid/a?x=v%2BF&ts=1"}]}
]}]}`
	s, db := testService(t)
	requests := installResponses(t, s, nil)
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: fixture}))
	link := enableMOV(t, s)
	original := getMOV(t, s, link)
	if len(original.Channels) != 4 || s.View().MOV.Lines != 8 {
		t.Fatal("unexpected groups or line count")
	}
	first, other := original.Channels[0], original.Channels[3]
	if len(first.Lines) != 5 || len(other.Lines) != 1 || first.ID == other.ID ||
		first.Lines[3].URL != "https://edge.invalid/a?x=v%2BF&ts=1" || first.Lines[3].ID == other.Lines[0].ID ||
		original.Channels[1].Lines[0].URL != "http://lan.invalid:8080/1" {
		t.Fatal("region, original protocol, order or query lost")
	}
	for _, limit := range []int{1, 2, 3} {
		opts := s.View().Settings
		opts.MOV.Policy.MaxAttempts = limit
		must(t, s.Configure(t.Context(), opts, ""))
		m := getMOV(t, s, link)
		if m.Policy.MaxAttempts != limit || !reflect.DeepEqual(original.Channels, m.Channels) ||
			m.HubID != original.HubID || s.Links()[manifestFile] != link {
			t.Fatalf("attempt limit %d changed candidates or binding", limit)
		}
	}

	// Exclude the first HTTPS line in just one region. A stale reader must
	// keep its old snapshot, while a new GET sees the remaining HTTPS line.
	old := s.current.Load()
	tag := `W/"` + original.Revision + `"`
	fetchMOV(t, s, "GET", link, tag, 304)
	id := s.View().Sources[0].ID
	items, err := s.Inspect(id)
	must(t, err)
	var drop string
	for _, item := range items {
		if item.Kind == "line" && item.Group == "north" && item.Name == "A" && item.request.URL == first.Lines[3].URL {
			drop = item.ID
		}
	}
	if drop == "" {
		t.Fatal("missing management row")
	}
	must(t, s.SaveSource(t.Context(), id, Subscription{DisabledLines: []string{drop}}))
	data := fetchMOV(t, s, "GET", link, tag, 200)
	var next movManifest
	must(t, json.Unmarshal(data.Body.Bytes(), &next))
	want := append([]movLine(nil), first.Lines[:3]...)
	want = append(want, first.Lines[4])
	if next.Revision == original.Revision || len(next.Channels) != len(original.Channels) ||
		next.Channels[0].ID != first.ID || !reflect.DeepEqual(next.Channels[0].Lines, want) ||
		!reflect.DeepEqual(next.Channels[1:], original.Channels[1:]) {
		t.Fatal("removal ignored or unrelated rows changed")
	}
	if !bytes.Equal(old.manifest, marshal(original)) {
		t.Fatal("previous snapshot mutated")
	}
	restarted, err := New(db, "")
	must(t, err)
	if !reflect.DeepEqual(getMOV(t, restarted, link), next) {
		t.Fatal("restart lost exclusion")
	}
	restarted.client = s.client
	must(t, restarted.SaveSource(t.Context(), id, Subscription{DisabledLines: []string{}}))
	if !reflect.DeepEqual(getMOV(t, restarted, link), original) || requests.Load() != 0 {
		t.Fatal("restoring local rules changed catalog or contacted upstream")
	}
}
