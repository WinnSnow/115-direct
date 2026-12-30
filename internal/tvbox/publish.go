package tvbox

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

type LiveOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type LiveMenu struct {
	FeedID   string       `json:"feed_id"`
	Feed     string       `json:"feed"`
	Selected string       `json:"selected"`
	Lists    []LiveOption `json:"lists"`
}

type SiteView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Feed    string `json:"feed"`
	Enabled bool   `json:"enabled"`
}

type SourceView struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	URL          string        `json:"url"`
	Enabled      bool          `json:"enabled"`
	Kind         string        `json:"kind"`
	Feeds        int           `json:"feeds"`
	Sites        []SiteView    `json:"sites"`
	LiveMenus    []LiveMenu    `json:"live_menus,omitempty"`
	MOVLivePairs []MOVLivePair `json:"mov_live_pairs,omitempty"`
	LiveCount    int           `json:"live_count"`
	Lines        int           `json:"lines"`
	Excluded     int           `json:"excluded_lines"`
	Skipped      int           `json:"skipped"`
	UpdatedAt    time.Time     `json:"updated_at"`
	CheckedAt    time.Time     `json:"checked_at"`
	LastError    string        `json:"last_error"`
	Warnings     []string      `json:"warnings"`
}

type ChannelView struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Group    string      `json:"group"`
	Logo     string      `json:"logo"`
	TVGID    string      `json:"tvg_id"`
	Lines    int         `json:"lines"`
	Web      bool        `json:"web"`
	Headers  bool        `json:"headers"`
	Override ChannelRule `json:"override"`
}

type Overview struct {
	Settings   Settings      `json:"settings"`
	MOV        *MOVStats     `json:"mov,omitempty"`
	Sources    []SourceView  `json:"sources"`
	Channels   []ChannelView `json:"channels"`
	Feeds      int           `json:"feeds"`
	Sites      int           `json:"sites"`
	Lines      int           `json:"lines"`
	Jellyfin   int           `json:"jellyfin_channels"`
	Programmes int           `json:"programmes"`
	GuideUntil *time.Time    `json:"guide_until,omitempty"`
}

type channel struct {
	ChannelView
	lines []line
	seen  map[string]bool
}

type warehouse struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type catalog struct {
	// Private to the admin UI. Even writes with identical public bytes
	// invalidate open edit snapshots. No revision or grant goes into RC1.
	editID string
	// Only installed by the opt-in, isolated MOV lab. A pure projection
	// validates surviving reviews before the database and gateway change.
	recheck  func(*catalog) (*catalog, error)
	state    state
	overview Overview
	// Deliberately separate: files and all legacy selectors use the TVBox token.
	manifest []byte
	files    map[string][]byte
	configs  map[string][]byte
	lines    map[string]lineRef
	lists    map[string][]byte
	sites    map[string]string
}

func (st state) link(file string) string {
	return st.Settings.BaseURL + "/tvbox/" + file + "?token=" + url.QueryEscape(st.Token)
}

// By design config.json remains one intact warehouse. Sites from different
// warehouses can use identical keys but incompatible global spiders and rules.
func (pub *catalog) filterConfig(f feed, name string, preferred string, disabled map[string]bool, view *SourceView, filters map[string]listFilter) []byte {
	if len(f.Config) == 0 {
		return nil
	}
	v, err := parseJSON(f.Config)
	if err != nil {
		return nil
	}
	doc := object(v)
	// Keep original URLs and player options unless a list has exclusions.
	if lives := array(doc["lives"]); len(lives) > 1 {
		menu := LiveMenu{FeedID: f.ID, Feed: name}
		selected := -1
		for i, entry := range lives {
			m := object(entry)
			key := liveKey(f.ID, m)
			menu.Lists = append(menu.Lists, LiveOption{ID: key, Name: first(field(m, "name"), field(m, "group"), fmt.Sprintf("列表 %d", i+1))})
			if key == preferred {
				selected, menu.Selected = i, key
			}
		}
		view.LiveMenus = append(view.LiveMenus, menu)
		if selected > 0 {
			moveFirst(lives, selected)
		}
	}
	if len(filters) != 0 {
		pub.applyLiveFilters(f, doc, filters)
	}
	sites := siteContainer(doc)
	original := array(sites["sites"])
	active := make([]any, 0, len(original))
	for _, entry := range original {
		m := object(entry)
		key := siteKey(m)
		id := stableID(f.ID, key)
		view.Sites = append(view.Sites, SiteView{
			ID: id, Name: first(field(m, "name"), key), Feed: name, Type: first(field(m, "type"), "0"), Enabled: !disabled[id],
		})
		if !disabled[id] {
			active = append(active, entry)
			if view.Enabled {
				pub.sites[id] = f.ID
			}
		}
	}
	if len(active) != len(original) {
		sites["sites"] = active
	}
	// Use the same encoding before and after a SQLite round trip. The storage
	// JSON encoder may escape '&' in upstream query strings.
	return marshal(v)
}

func moveFirst[T any](items []T, i int) {
	value := items[i]
	copy(items[1:i+1], items[:i])
	items[0] = value
}

func orderedLists(lists []playlist, preferred string) []playlist {
	if preferred != "" {
		if i := slices.IndexFunc(lists, func(p playlist) bool { return p.Key == preferred }); i > 0 {
			lists = slices.Clone(lists)
			moveFirst(lists, i)
		}
	}
	return lists
}

func (s *SourceView) providers(feedID string) map[string]string {
	for _, menu := range s.LiveMenus {
		if menu.FeedID == feedID {
			names := make(map[string]string, len(menu.Lists))
			for _, opt := range menu.Lists {
				names[opt.ID] = opt.Name
			}
			return names
		}
	}
	return nil
}

func (ch *channel) add(l line) {
	ch.TVGID = first(ch.TVGID, l.TVGID)
	ch.Logo = first(ch.Logo, l.Logo)
	if ch.seen[l.URL] {
		return
	}
	ch.seen[l.URL] = true
	ch.lines = append(ch.lines, l)
	ch.Lines++
	ch.Web = ch.Web || isHTTP(l.URL)
	ch.Headers = ch.Headers || l.UA != "" || l.Referer != "" || l.Origin != ""
}

func isHTTP(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

func publish(st state) *catalog {
	pub := &catalog{state: st, files: make(map[string][]byte), configs: make(map[string][]byte)}
	pub.lines = make(map[string]lineRef)
	pub.lists = make(map[string][]byte)
	pub.sites = make(map[string]string)
	ov := &pub.overview
	ov.Settings, ov.Sources, ov.Channels = st.Settings, []SourceView{}, []ChannelView{}
	var depots []warehouse
	var fallback []byte
	var channels []*channel
	byName := map[string]*channel{}
	var chosen *guide
	for _, sub := range st.Sources {
		summary := SourceView{
			ID: sub.ID, Name: sub.Name, URL: sub.URL, Enabled: sub.Enabled, Kind: sub.Kind, Feeds: len(sub.Feeds),
			MOVLivePairs: sub.MOVLivePairs,
			UpdatedAt:    sub.UpdatedAt, CheckedAt: sub.CheckedAt, LastError: sub.LastError,
			Sites: []SiteView{}, Warnings: sub.Warnings,
		}
		excluded := map[string]bool{}
		for _, id := range sub.DisabledSites {
			excluded[id] = true
		}
		if sub.Enabled && sub.Guide != nil && (chosen == nil || sub.Guide.Until.After(chosen.Until)) {
			chosen = sub.Guide
		}
		for _, f := range sub.Feeds {
			name := sub.Name
			if sub.Kind == "depot" {
				name = f.Name
			}
			start := len(summary.Sites)
			preferred := sub.PreferredLives[f.ID]
			var filters map[string]listFilter
			if sub.Enabled {
				filters = pub.prepareLiveFilters(f, sub.DisabledLines)
			}
			b := pub.filterConfig(f, name, preferred, excluded, &summary, filters)
			if sub.Enabled && len(b) > 0 {
				pub.configs[f.ID] = b
				depots = append(depots, warehouse{name, st.link("config.json") + "&source=" + f.ID})
				if fallback == nil {
					fallback = b
				}
				if pub.files["config.json"] == nil && slices.ContainsFunc(summary.Sites[start:], func(site SiteView) bool { return site.Enabled }) {
					pub.files["config.json"] = b
				}
			}
			summary.LiveCount += f.LiveCount
			providers := summary.providers(f.ID)
			for _, p := range orderedLists(f.Lists, preferred) {
				summary.Skipped += p.Skipped
				summary.Lines += len(p.Rows)
				if !sub.Enabled {
					continue
				}
				list := stableID(f.ID, p.Key)
				for _, l := range p.Rows {
					if len(sub.DisabledLines) != 0 && sub.DisabledLines[lineKey(list, l)] {
						summary.Excluded++
						continue
					}
					l.provider = first(providers[p.Key], name)
					l.preferred = preferred != "" && p.Key == preferred
					key := strings.ToLower(strings.TrimSpace(l.Name))
					ch := byName[key]
					if ch == nil {
						id := stableID(key)
						ch = &channel{ChannelView: ChannelView{
							ID: id, Name: l.Name, Group: l.Group, Override: st.Rules[id],
						}, seen: make(map[string]bool)}
						byName[key] = ch
						channels = append(channels, ch)
					}
					ch.add(l)
				}
			}
		}
		if sub.Enabled {
			for _, site := range summary.Sites {
				if site.Enabled {
					ov.Sites++
				}
			}
		}
		ov.Sources = append(ov.Sources, summary)
	}

	epg := ""
	if chosen != nil {
		ov.Programmes = chosen.Programmes
		if !chosen.Until.IsZero() {
			ov.GuideUntil = &chosen.Until
		}
		epg = st.link("epg.xml")
		pub.files["epg.xml"] = chosen.xml()
	}
	slices.SortStableFunc(channels, func(a, b *channel) int {
		weight := func(ch *channel) int {
			if ch.Override.Order == 0 {
				return 100000
			}
			return ch.Override.Order
		}
		return cmp.Compare(weight(a), weight(b))
	})
	var visible []*channel
	for _, ch := range channels {
		if chosen != nil {
			ch.TVGID = first(ch.TVGID, chosen.Channels[ch.Name])
		}
		ch.Name = first(ch.Override.Name, ch.Name)
		ch.Group = first(ch.Override.Group, ch.Group)
		ch.Logo = first(ch.Override.Logo, ch.Logo)
		ov.Channels = append(ov.Channels, ch.ChannelView)
		if !ch.Override.Hidden {
			ch.seen = nil
			for i, l := range ch.lines {
				pub.lines[stableID(ch.ID, l.URL)] = lineRef{ch, i}
			}
			visible = append(visible, ch)
			ov.Lines += ch.Lines
		}
	}
	if len(visible) > 0 {
		pub.files["live.m3u"], _ = makeM3U(visible, epg, false)
		pub.files["jellyfin.m3u"], ov.Jellyfin = makeM3U(visible, epg, true)
		pub.files["live.txt"] = makeTXT(visible)
		pub.files["live.json"], pub.files["channels.json"] = makeLiveConfig(visible, st.link("live.m3u"), epg)
		if len(depots) == 0 {
			pub.files["config.json"] = pub.files["live.json"]
			depots = append(depots, warehouse{"电视直播", st.link("live.json")})
		}
	}
	if len(depots) > 0 {
		pub.files["depot.json"] = marshal(map[string]any{"urls": depots})
		if pub.files["config.json"] == nil {
			pub.files["config.json"] = fallback
		}
	}
	ov.Feeds = len(depots)
	return pub
}
