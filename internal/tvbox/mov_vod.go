package tvbox

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

const movCMSAdapter = "cms.vod.json.v1"

// Only the admin inspector can see a review ID. It identifies the exact
// effective contract, not a playback result, access token or a user-set URL.
type MOVVODInspection struct {
	Status   string         `json:"status"`
	Adapter  string         `json:"adapter,omitempty"`
	Host     string         `json:"host,omitempty"`
	ReviewID string         `json:"review_id,omitempty"`
	Type3    *MOVType3Input `json:"type3,omitempty"`
}

type MOVVODDecision struct {
	ReviewID string `json:"review_id"`
	Approved *bool  `json:"approved"`
}

// Compare the original spelling, not a cleaned path or a URL after decoding.
// This is a syntax check only. Publication must never perform DNS or I/O;
// the phone must also validate the actual peer before making each request.
var movCMSURL = regexp.MustCompile(`^https://([A-Za-z0-9.-]{1,253})(:443)?/api\.php/provide/vod/?$`)

func movCMSHost(raw string) string {
	parts := movCMSURL.FindStringSubmatch(raw)
	if parts == nil {
		return ""
	}
	return movPublicDNSName(parts[1])
}

// The caller first restricts the original host to a bare ASCII DNS name.
// This check never resolves it and cannot authorize a network connection.
func movPublicDNSName(raw string) string {
	host := strings.ToLower(raw)
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil || host != ascii || strings.HasSuffix(host, ".arpa") {
		return ""
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
	}
	suffix, icann := publicsuffix.PublicSuffix(host)
	if !icann || suffix == host {
		return ""
	}
	return host
}

// Only structural and presentation fields may accompany the independent
// JSON API. A warehouse-wide spider, header, parser or unknown dependency
// cannot silently become a direct client request.
type movVODScope struct {
	standalone bool
	keyCount   map[string]int
}

func newMOVVODScope(doc map[string]any) movVODScope {
	scope := movVODScope{standalone: true, keyCount: make(map[string]int)}
	for k, v := range doc {
		switch k {
		case "sites", "lives", "groups":
		case "name", "logo", "wallpaper":
			if _, ok := v.(string); !ok {
				scope.standalone = false
			}
		case "video":
			_, other := doc["sites"]
			if other || len(object(v)) != 1 || array(object(v)["sites"]) == nil {
				scope.standalone = false
			}
		default:
			scope.standalone = false
		}
	}
	for _, raw := range array(siteContainer(doc)["sites"]) {
		scope.keyCount[siteKey(object(raw))]++
	}
	return scope
}

func movVODFlag(v any) bool {
	switch x := v.(type) {
	case bool:
		return true
	case json.Number:
		return x == "0" || x == "1"
	case string:
		return x == "0" || x == "1"
	}
	return false
}

func (s movVODScope) classify(m map[string]any, id string) MOVVODInspection {
	if s.keyCount[siteKey(m)] != 1 {
		return MOVVODInspection{Status: "ambiguous"}
	}
	api, _ := m["api"].(string)
	if field(m, "type") == "3" {
		switch {
		case strings.HasPrefix(api, "csp_"):
			return MOVVODInspection{Status: "csp"}
		case strings.HasSuffix(strings.ToLower(strings.SplitN(api, "?", 2)[0]), ".js"):
			return MOVVODInspection{Status: "script"}
		}
	}
	if m["type"] != json.Number("1") && m["type"] != "1" {
		return MOVVODInspection{Status: "unsupported"}
	}
	if !movVODFlag(m["searchable"]) || !movCapability(m, "searchable") {
		return MOVVODInspection{Status: "search_off"}
	}
	key, _ := m["key"].(string)
	if key == "" || movText(key, "") != key {
		return MOVVODInspection{Status: "ambiguous"}
	}
	if !s.standalone {
		return MOVVODInspection{Status: "dependency"}
	}
	for k, v := range m {
		switch k {
		case "type", "api", "key", "searchable":
		case "name":
			if name, ok := v.(string); !ok || movText(name, "") == "" {
				return MOVVODInspection{Status: "ambiguous"}
			}
		case "changeable", "quickSearch", "filterable":
			if !movVODFlag(v) {
				return MOVVODInspection{Status: "dependency"}
			}
		default:
			return MOVVODInspection{Status: "dependency"}
		}
	}
	host := movCMSHost(api)
	if host == "" {
		return MOVVODInspection{Status: "endpoint"}
	}
	return MOVVODInspection{
		Status: "pending", Host: host, Adapter: movCMSAdapter,
		ReviewID: stableID(movCMSAdapter, id, string(marshal(m))),
	}
}

func (s movVODScope) review(f feed, m map[string]any, id, approved string) MOVVODInspection {
	r := s.classify(m, id)
	if r.ReviewID == "" {
		return r
	}
	// Old snapshots and rebased relative addresses have no matching literal
	// input. Fail closed even if an old approval was left in the database.
	r.ReviewID = f.MOVVODInputs[r.ReviewID]
	if r.ReviewID == "" {
		return MOVVODInspection{Status: "unverified"}
	}
	if r.ReviewID == approved {
		r.Status = "approved"
	}
	return r
}

// encoding/json resolves duplicate object keys by retaining the last value.
// Keep legacy imports intact but never approve such an ambiguous document.
func uniqueMOVKeys(d *json.Decoder, depth int) bool {
	if depth > 64 {
		return false
	}
	delim, err := d.Token()
	if err != nil {
		return false
	}
	if delim != json.Delim('{') && delim != json.Delim('[') {
		return true
	}
	seen := make(map[string]bool)
	for d.More() {
		if delim == json.Delim('{') {
			key, err := d.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] {
				return false
			}
			seen[name] = true
		}
		if !uniqueMOVKeys(d, depth+1) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

func movVODInputs(feedID string, doc map[string]any, raw []byte) []string {
	sites := array(siteContainer(doc)["sites"])
	if len(sites) == 0 || len(sites) > 3000 {
		return nil
	}
	scope := newMOVVODScope(doc)
	if !scope.standalone {
		return nil
	}
	var stamps []string
	for _, v := range sites {
		m := object(v)
		if r := scope.classify(m, stableID(feedID, siteKey(m))); r.ReviewID != "" {
			stamps = append(stamps, r.ReviewID)
		}
	}
	if len(stamps) > 0 {
		d := json.NewDecoder(bytes.NewReader(withoutJSONComments(raw)))
		d.UseNumber()
		if !uniqueMOVKeys(d, 0) {
			return nil
		}
	}
	return stamps
}

// Match before rebase, while literal and relative APIs are distinguishable.
// Keep a review ID only across consecutive imports of the same input. An
// old admin form must not approve a replacement, even if it reuses both
// the site key and the original endpoint after a temporary withdrawal.
func (f *feed) prepareMOVVOD(previous feed, doc map[string]any, raw []byte) {
	stamps := movVODInputs(f.ID, doc, raw)
	if len(stamps) == 0 {
		return
	}
	f.MOVVODInputs = make(map[string]string, len(stamps))
	for _, stamp := range stamps {
		id := previous.MOVVODInputs[stamp]
		if id == "" {
			id = stableID(stamp, rand.Text())
		}
		f.MOVVODInputs[stamp] = id
	}
}

// Apply a delta, not a replacement. A stale decision, including a revocation,
// fails the whole edit without mutating the currently published snapshot.
func saveMOVVODReviews(src *source, changes map[string]MOVVODDecision) error {
	current := make(map[string]string)
	for _, item := range inspect(*src) {
		if item.MOVVOD != nil && item.MOVVOD.ReviewID != "" {
			current[item.ID] = item.MOVVOD.ReviewID
		}
	}
	next := maps.Clone(src.MOVVODReviews)
	if next == nil {
		next = make(map[string]string)
	}
	for id, change := range changes {
		if change.Approved == nil || change.ReviewID == "" || current[id] != change.ReviewID {
			return errors.New("MOV 点播站点不符合条件或已变化，请重新打开站点审核")
		}
		if *change.Approved {
			next[id] = change.ReviewID
		} else {
			delete(next, id)
		}
	}
	src.MOVVODReviews = next
	return nil
}
