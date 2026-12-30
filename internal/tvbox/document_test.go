package tvbox

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const envelopePrefix = "\xff\xd8\xff\xe0\x00\x10JFIF\x00fake\xff\xd9Ab34Cd67**"

func wrapFixture(data string) string {
	return envelopePrefix + base64.StdEncoding.EncodeToString([]byte(data))
}

func TestCommentedConfigPreservesLiterals(t *testing.T) {
	const raw = `// first
 {
   /* 123 "fake" */ "sites": [{
      "key": "a//b", "api":"https://origin.test/a/*keep*/?s=abc//def",
      "ext": "quoted \"// stays\" and trailing slash \\", // note
      "n": 12345678901234567890
   }],
   "rules":[{"regex":["/\\/\\//g","/*literal*/"]}]
 } // end`
	v, err := parseJSON([]byte(raw))
	must(t, err)
	expected := `{"sites":[{"key":"a//b","api":"https://origin.test/a/*keep*/?s=abc//def","ext":"quoted \"// stays\" and trailing slash \\","n":12345678901234567890}],"rules":[{"regex":["/\\/\\//g","/*literal*/"]}]}`
	want, err := parseJSON([]byte(expected))
	must(t, err)
	if !bytes.Equal(marshal(v), marshal(want)) {
		t.Fatal("comment stripping changed a JSON string or number")
	}
	s, _ := testService(t)
	must(t, s.SaveSource(t.Context(), "", Subscription{Content: raw}))
	if s.View().Sites != 1 || s.View().Sources[0].Kind != "config" {
		t.Fatal("leading comment misclassified")
	}
	list, kind, err := parsePlaylist([]byte("/*x*/"+`[{"name":"g","channel":[{"name":"a","url":"https://v.test/a"}]}]`), "", line{})
	must(t, err)
	if kind != "json" || len(list.Rows) != 1 {
		t.Fatal("leading comment before playlist array")
	}
	for _, bad := range []string{`{"a":1/*x*/2}`, `{"a":t/**/rue}`, `{"a":"x"/*unfinished}`, `{}/*`, `{}{}`, `{"a":1,}`, `["//"] trailing`, `{"x":1}//ok
 false`, `/*/ {}`} {
		if _, err := parseJSON([]byte(bad)); err == nil {
			t.Errorf("accepted invalid JSON: %q", bad)
		}
	}
}

func TestEnvelopeImportLimitsAndFailureRetention(t *testing.T) {
	const raw = `{
   // comment
   "spider":"./do-not-load.jar","sites":[{"key":"movie","api":"csp_Local","type":3,"ext":"./ext.js"}],
   "lives":[{"name":"列表","channels":[{"name":"频道","url":"https://video.test/station"}]}]
 }`
	const origin = "https://feed.test/path/source"
	s, _ := testService(t)
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	_, _ = io.WriteString(z, wrapFixture(raw))
	must(t, z.Close())
	payload, ct := gz.String(), "image/x-ms-bmp"
	calls := 0
	s.client = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != origin {
			t.Fatal("requested a plugin, media stream or script")
		}
		return &http.Response{Request: req, StatusCode: 200, Header: http.Header{"Content-Type": []string{ct}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})}
	must(t, s.SaveSource(t.Context(), "", Subscription{URL: origin}))
	v := s.View()
	if v.Sites != 1 || v.Lines != 1 || calls != 1 {
		t.Fatal("unexpected envelope result")
	}
	before := request(t, s, "GET", s.Links()["config.json"], 200)
	if !strings.Contains(before, "https://feed.test/path/ext.js") || strings.Contains(before, "// comment") {
		t.Fatal("lost relative reference or retained comment")
	}
	id := v.Sources[0].ID
	for _, bad := range []string{
		raw, "not an image", envelopePrefix, envelopePrefix + "!!!=", envelopePrefix + "AAAA\nAAAA",
		strings.Replace(wrapFixture(raw), "Ab34Cd67", "Ab34!d67", 1),
		strings.Replace(wrapFixture(raw), "**", "*?", 1),
		strings.Replace(wrapFixture(raw), "JFIF", "XXXX", 1), wrapFixture(wrapFixture(raw)),
		wrapFixture("not JSON"), wrapFixture(`{"ok":true}`), wrapFixture(`{"sites":[]}`),
		wrapFixture(`{"sites":[{"name":"` + "\xff" + `"}]}`), wrapFixture("<html>no</html>"),
		wrapFixture(`{"sites":[{"name":"x"}]}` + " MORE"), strings.Repeat("x", maxDocument+1),
	} {
		payload = bad
		if s.Refresh(t.Context(), id) == nil {
			t.Fatalf("accepted invalid image (%d bytes)", len(bad))
		}
		if s.View().Sources[0].LastError == "" || before != request(t, s, "GET", s.Links()["config.json"], 200) {
			t.Fatal("bad document replaced snapshot")
		}
	}
	payload = wrapFixture(raw)
	ct = "video/mp4"
	if err := s.Refresh(t.Context(), id); !errors.Is(err, errMedia) {
		t.Fatal("video allowed")
	}
	ct = "application/octet-stream"
	must(t, s.Refresh(t.Context(), id))
	ct = "text/html"
	payload = "<html><script>open('https://other.test')</script>\nFake,https://media.test/live\n</html>"
	if err := s.Refresh(t.Context(), id); !errors.Is(err, errHTML) {
		t.Fatal("HTML navigation page mistaken for a playlist")
	}
	if before != request(t, s, "GET", s.Links()["config.json"], 200) {
		t.Fatal("HTML replaced snapshot")
	}
	im := &importer{http: s.client, ctx: t.Context()}
	ct, payload = "image/jpeg", wrapFixture(raw)
	if _, _, err := im.fetch(origin, "", true); !errors.Is(err, errMedia) {
		t.Fatal("picture accepted as EPG")
	}
}
