package tvbox

import "strings"

func legacyLineKey(list string, l line) string {
	return stableID(list, strings.ToLower(strings.TrimSpace(l.Name)), l.URL)
}

func probeLineKey(list string, l line) string {
	return stableID(legacyLineKey(list, l), l.UA, l.Referer, l.Origin)
}

// Never switch between conflicting guide IDs. Without an explicit guide ID,
// group by original region, not by a display override.
func channelScope(l line) string {
	if id := movText(l.TVGID, ""); id != "" {
		return "tvg:" + id
	}
	return "group:" + strings.ToLower(strings.TrimSpace(l.Group))
}

// Probe history and exclusions must be independent for each channel variant.
func lineKey(list string, l line) string {
	return stableID(probeLineKey(list, l), channelScope(l))
}

// Expand a pre-upgrade exclusion to all variants it used to cover. Read the
// old set throughout so a second variant is not silently re-enabled on restart.
func (src *source) migrateLineFilters() {
	if len(src.DisabledLines)+len(src.Checks) == 0 {
		return
	}
	next := make(map[string]bool)
	var migrated []string
	for _, f := range src.Feeds {
		for _, p := range f.Lists {
			list := stableID(f.ID, p.Key)
			for _, l := range p.Rows {
				id := lineKey(list, l)
				if src.DisabledLines[id] || src.DisabledLines[legacyLineKey(list, l)] {
					next[id] = true
				}
				old := probeLineKey(list, l)
				if result, exists := src.Checks[old]; exists {
					src.Checks[id] = result
					migrated = append(migrated, old)
				}
			}
		}
	}
	src.DisabledLines = next
	for _, old := range migrated {
		delete(src.Checks, old)
	}
}

type listFilter struct {
	id      string
	removed map[string]bool
	rows    []line
}

// A TVBox client normally fetches a provider's list itself. Once a rule applies,
// we need both a filtered aggregate and a scoped replacement for that list.
func (c *catalog) prepareLiveFilters(f feed, disabled map[string]bool) map[string]listFilter {
	if len(f.Config) == 0 || len(disabled)+len(c.state.Rules) == 0 {
		return nil
	}
	out := make(map[string]listFilter)
	for _, p := range f.Lists {
		filter := listFilter{id: stableID(f.ID, p.Key)}
		for i, l := range p.Rows {
			key := lineKey(filter.id, l)
			if disabled[key] || c.state.Rules[stableID(strings.ToLower(strings.TrimSpace(l.Name)))].Hidden {
				if filter.removed == nil {
					filter.removed = make(map[string]bool)
					filter.rows = append([]line(nil), p.Rows[:i]...)
				}
				filter.removed[key] = true
			} else if filter.removed != nil {
				filter.rows = append(filter.rows, l)
			}
		}
		if filter.removed != nil {
			out[p.Key] = filter
		}
	}
	return out
}

// Edit inline groups in place on the freshly decoded configuration, preserving
// fields not understood by the server (including group access and player flags).
func (filter listFilter) trimGroup(base string, group map[string]any, defaults line) bool {
	key := "channel"
	if len(array(group[key])) == 0 {
		key = "channels"
	}
	all := array(group[key])
	if len(all) == 0 {
		return true
	}
	keep := all[:0]
	for _, entry := range all {
		ch := object(entry)
		row := jsonLine(base, group, ch, defaults)
		drop := func(raw string) bool {
			var p playlist
			p.addLabelled(base, raw, row)
			return len(p.Rows) == 1 && filter.removed[lineKey(filter.id, p.Rows[0])]
		}
		if urls := array(ch["urls"]); len(urls) > 0 {
			next := urls[:0]
			for _, u := range urls {
				if raw, ok := u.(string); !ok || !drop(raw) {
					next = append(next, u)
				}
			}
			if len(next) == 0 {
				continue
			}
			ch["urls"] = next
			if drop(field(ch, "url")) {
				delete(ch, "url")
			}
		} else if drop(field(ch, "url")) {
			continue
		}
		keep = append(keep, entry)
	}
	group[key] = keep
	return len(keep) > 0
}

func (filter listFilter) trimGroups(base string, v map[string]any) {
	if groups := array(v["groups"]); len(groups) != 0 {
		defaults := line{Group: field(v, "name")}
		applyHeaders(&defaults, v)
		keep := groups[:0]
		for _, g := range groups {
			if filter.trimGroup(base, object(g), defaults) {
				keep = append(keep, g)
			}
		}
		v["groups"] = keep
	}
}

func (c *catalog) applyLiveFilters(f feed, doc map[string]any, filters map[string]listFilter) {
	if filter, ok := filters[liveKey(f.ID, doc)]; ok {
		filter.trimGroups(f.URL, doc)
	}
	lives := array(doc["lives"])
	if len(lives) == 0 {
		return
	}
	keep := lives[:0]
	for _, entry := range lives {
		v := object(entry)
		filter, changed := filters[liveKey(f.ID, v)]
		if changed {
			if len(filter.rows) == 0 {
				continue
			}
			filter.trimGroup(f.URL, v, line{})
			filter.trimGroups(f.URL, v)
			if field(v, "url") != "" && field(v, "api") == "" {
				channels := make([]*channel, 0, len(filter.rows))
				for _, l := range filter.rows {
					channels = append(channels, &channel{ChannelView: ChannelView{
						Name: l.Name, Group: l.Group, Logo: l.Logo, TVGID: l.TVGID,
					}, lines: []line{l}})
				}
				body, _ := makeM3U(channels, "", false)
				c.lists[filter.id] = body
				v["url"] = c.state.link("live.m3u") + "&list=" + filter.id
				v["name"] = first(field(v, "name"), "直播") + " · 已筛选"
			}
		}
		keep = append(keep, entry)
	}
	doc["lives"] = keep
}
