package tvbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// Opt in to this memory-intensive test explicitly. All inputs and network
// responses are synthetic. Stream-validate a full playlist, then exercise a
// small stored source whose expanded output exceeds the independent wire cap.
func TestMOVCapacity(t *testing.T) {
	if os.Getenv("MOV_CAPACITY_TEST") != "1" {
		t.Skip("set MOV_CAPACITY_TEST=1 for the large catalog checks")
	}
	s, db := testService(t)
	link := enableMOV(t, s)

	var raw strings.Builder
	for i := 0; i < 25000; i++ {
		fmt.Fprintf(&raw, "台%d,https://pool.test/live/%d\n", i, i)
	}
	const dest = "https://input.test/list.txt"
	data := map[string]string{dest: raw.String()}
	count := installResponses(t, s, data)
	start := time.Now()
	must(t, s.SaveSource(t.Context(), "", Subscription{URL: dest, Name: "容量测试"}))
	first := s.current.Load()
	if first.overview.MOV.Lines != 25000 || first.overview.MOV.Channels != 25000 || count.Load() != 1 {
		t.Fatal("unexpected import count")
	}
	t.Log("25,000 channels and lines:", len(first.manifest), "bytes, initial publish:", time.Since(start).Round(time.Millisecond))
	d := json.NewDecoder(bytes.NewReader(first.manifest))
	countObjects := 0
	for {
		v, err := d.Token()
		if err == io.EOF {
			break
		}
		must(t, err)
		if v == json.Delim('{') {
			countObjects++
		}
	}
	if countObjects != 2+3*25000 {
		t.Fatal("incomplete JSON")
	}
	data[dest] = raw.String() + "额外,https://pool.test/extra\n"
	err := s.Refresh(t.Context(), first.state.Sources[0].ID)
	if err == nil || !strings.Contains(err.Error(), "25001") || !bytes.Equal(first.manifest, s.current.Load().manifest) || s.Links()[manifestFile] != link {
		t.Fatal("over-limit fetch replaced data")
	}
	t.Log("25,001 lines rejected without truncation")
	before := bytes.Clone(db.data)
	err = s.update(t.Context(), func(st *state) error {
		st.Sources = nil
		for n := 0; n < 3; n++ {
			f := feed{ID: fmt.Sprint("feed", n), Name: strings.Repeat("W", 510), LiveCount: 1}
			p := playlist{Key: "p", Rows: make([]line, 20000)}
			for i := range p.Rows {
				p.Rows[i] = line{Name: "台", Group: "容量", URL: fmt.Sprintf("https://pool.test/%d/%d", n, i)}
			}
			f.Lists = []playlist{p}
			st.Sources = append(st.Sources, source{ID: fmt.Sprint(n), Enabled: true, Name: "仓", Kind: "depot", Feeds: []feed{f}})
		}
		return nil
	})
	if !errors.Is(err, errManifestSize) || !bytes.Equal(before, db.data) || s.current.Load().overview.MOV.Revision != first.overview.MOV.Revision {
		t.Fatalf("oversize preflight %v", err)
	}
	t.Log("over 32 MiB output rejected before write, previous catalog preserved")
}
