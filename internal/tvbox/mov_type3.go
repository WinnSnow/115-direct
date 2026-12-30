package tvbox

import (
	"maps"
	"strings"
)

// MOVType3Input is an admin-only description of declarations, not a supported
// adapter or a test result. Never expose a class, script, URL, header or ext.
type MOVType3Input struct {
	Kind        string `json:"kind"`
	Searchable  bool   `json:"searchable"`
	Changeable  bool   `json:"changeable"`
	QuickSearch *bool  `json:"quick_search,omitempty"`
	ContextID   string `json:"context_id,omitempty"`
	feedStamp   string
}

// Preserve the legacy manual-check key when comparing a local inventory with
// the same site in the inspector.
func siteCheckKey(id string, doc, site map[string]any) string {
	return stableID(id, field(doc, "spider"), string(marshal(site)))
}

// Hash warehouse-wide dependencies once per feed, not once per site. Retain
// unknown options: a new parser, host rule, header or nested spider may change
// how the same class works. Unrelated live edits, site order and logos must not
// invalidate the rest of the warehouse's manual tests.
func type3FeedStamp(doc map[string]any) string {
	if doc == nil {
		return ""
	}
	dependencies := func(m map[string]any) map[string]any {
		out := maps.Clone(m)
		for _, k := range []string{"sites", "lives", "groups", "name", "logo", "wallpaper"} {
			delete(out, k)
		}
		return out
	}
	root := dependencies(doc)
	if video := object(doc["video"]); video != nil {
		root["video"] = dependencies(video)
	}
	return stableID("mov-type3-input-v1", string(marshal(root)))
}

func type3InputKind(site map[string]any, status string) string {
	if status == "ambiguous" || siteKey(site) == "" {
		return "ambiguous"
	}
	if status == "script" {
		return "script"
	}
	if status != "csp" {
		return "unknown"
	}
	switch ext := site["ext"].(type) {
	case nil:
		return "class_only"
	case string:
		if isHTTP(ext) {
			return "url"
		}
		if strings.TrimSpace(ext) != "" {
			return "text"
		}
	case map[string]any:
		// Presence of a home page or a JSON reference says nothing about
		// search support. Do not follow, decode or promote any of these values.
		switch {
		case isHTTP(field(ext, "siteUrl")):
			return "site_url"
		case isHTTP(field(ext, "json")):
			return "json_ref"
		case ext["Cloud-drive"] != nil:
			return "cloud"
		case ext["embynumber"] != nil:
			return "library"
		case ext["config"] != nil:
			return "profile"
		default:
			return "parameters"
		}
	}
	return "unknown"
}

func type3Input(site map[string]any, status, siteStamp, feedStamp string) *MOVType3Input {
	info := &MOVType3Input{
		Kind: type3InputKind(site, status), Searchable: movCapability(site, "searchable"),
		Changeable: movCapability(site, "changeable"), feedStamp: feedStamp,
	}
	// A missing quickSearch declaration is distinct from an explicit 0.
	// Neither can disable ordinary searches or grant a new wire capability.
	if flag, ok := site["quickSearch"]; ok && movVODFlag(flag) {
		quick := movCapability(site, "quickSearch")
		info.QuickSearch = &quick
	}
	if info.Kind != "ambiguous" && feedStamp != "" {
		info.ContextID = stableID(feedStamp, siteStamp)
	}
	return info
}

// Existing databases use a site-local cache key. Compare the old and new
// global scope during refresh so unchanged manual results survive upgrades.
func (in *MOVType3Input) unchanged(previous feed, stamps map[string]string) bool {
	if in.ContextID == "" || len(previous.Config) == 0 {
		return false
	}
	stamp, seen := stamps[previous.ID]
	if !seen {
		v, _ := parseJSON(previous.Config)
		stamp = type3FeedStamp(object(v))
		stamps[previous.ID] = stamp
	}
	return stamp == in.feedStamp
}
