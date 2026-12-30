package tvbox

import "strings"

func siteKey(m map[string]any) string {
	return first(field(m, "key"), field(m, "name"), field(m, "api"))
}

// Narrow the already published configuration, not the original upstream input.
// In particular, no preview can bring a disabled site back into a subscription.
func (c *catalog) siteConfig(ids string, omit bool) []byte {
	set := map[string]bool{}
	var feedID string
	for _, id := range strings.Split(ids, ",") {
		f := c.sites[id]
		if f == "" || (feedID != "" && f != feedID) || len(set) >= 128 {
			return nil
		}
		feedID = f
		set[id] = true
	}
	v, err := parseJSON(c.configs[feedID])
	if err != nil {
		return nil
	}
	container := siteContainer(object(v))
	all := array(container["sites"])
	if len(all) == 0 {
		return nil
	}
	kept := all[:0]
	for _, entry := range all {
		id := stableID(feedID, siteKey(object(entry)))
		if set[id] != omit {
			kept = append(kept, entry)
		}
	}
	if len(kept) == 0 || (omit && len(kept) == len(all)) {
		return nil
	}
	container["sites"] = kept
	return marshal(v)
}
