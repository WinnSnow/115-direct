package tvbox

import (
	"cmp"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Dedicated wire types: no raw feed, admin metadata, plugin or client-provided
// adapter/params are serialised into a MOV response.
type movManifest struct {
	Schema     string         `json:"schema"`
	HubID      string         `json:"hubId"`
	Name       string         `json:"name"`
	Revision   string         `json:"revision,omitempty"`
	Complete   bool           `json:"complete"`
	Policy     MOVPolicy      `json:"policy"`
	Warehouses []movWarehouse `json:"warehouses"`
	Channels   []movChannel   `json:"channels"`
	HasEPG     bool           `json:"hasEpg"`
}

type movWarehouse struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Sites []movSite `json:"sites"`
}

type movSite struct {
	ID         string            `json:"id"`
	Key        string            `json:"key"`
	Name       string            `json:"name"`
	Type       int               `json:"type"`
	Adapter    string            `json:"adapter"`
	Params     map[string]string `json:"params"`
	Searchable bool              `json:"searchable"`
	Changeable bool              `json:"changeable"`
}

type movChannel struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Group string    `json:"group"`
	TVGID string    `json:"tvgId,omitempty"`
	Logo  string    `json:"logo,omitempty"`
	Lines []movLine `json:"lines"`
}

type movLine struct {
	ID      string            `json:"id"`
	Label   string            `json:"label"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

func movCapability(site map[string]any, key string) bool {
	v, exists := site[key]
	if !exists {
		return true
	}
	switch n := v.(type) {
	case json.Number:
		return n.String() == "1"
	case string:
		return strings.TrimSpace(n) == "1"
	case bool:
		return n
	default:
		return false
	}
}

func movText(s, fallback string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 512 || strings.IndexFunc(s, unicode.IsControl) >= 0 || strings.Contains(s, "://") {
		return fallback
	}
	return s
}

// Use the already filtered warehouse, never config.json (only the first depot)
// or the original site list. The same key in two warehouses is not an identity.
func movSites(config []byte, f feed, approvals map[string]string) []movSite {
	v, err := parseJSON(config)
	if err != nil {
		return nil
	}
	doc := object(v)
	sites := array(siteContainer(doc)["sites"])
	var vod movVODScope
	if len(approvals) != 0 {
		vod = newMOVVODScope(doc)
	}
	var out []movSite
	seen := make(map[string]bool)
	for _, entry := range sites {
		site := object(entry)
		key := siteKey(site)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		siteID := stableID(f.ID, key)
		publicKey := movText(field(site, "key"), "site-"+siteID)
		typ, err := strconv.Atoi(first(field(site, "type"), "0"))
		if err != nil || typ < 0 || typ > 2147483647 {
			typ = -1
		}
		published := movSite{
			ID: siteID, Key: publicKey, Name: movText(field(site, "name"), publicKey),
			Type: typ, Adapter: "unsupported", Params: map[string]string{},
			Searchable: movCapability(site, "searchable"), Changeable: movCapability(site, "changeable"),
		}
		// Match the reviewed input against the filtered config on every publish.
		if stamp := approvals[siteID]; stamp != "" {
			if r := vod.review(f, site, siteID, stamp); r.Status == "approved" {
				published.Adapter = r.Adapter
				published.Params["apiUrl"] = field(site, "api")
			}
		}
		out = append(out, published)
	}
	return out
}

func movURL(raw string) string {
	if !isHTTP(raw) || strings.ContainsAny(raw, " \\") || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || !validPort(u) {
		return ""
	}
	return raw // Do not re-encode signed query strings.
}

func movHeaders(l line) (map[string]string, bool) {
	h := make(map[string]string, 3)
	for k, v := range map[string]string{"User-Agent": l.UA, "Referer": l.Referer, "Origin": l.Origin} {
		if v == "" {
			continue
		}
		if strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return nil, false
		}
		if k != "User-Agent" && movURL(v) == "" {
			return nil, false
		}
		h[k] = v
	}
	return h, true
}

func movLineID(channelID string, l movLine) string {
	return "ln-" + stableID(channelID, l.URL, l.Headers["User-Agent"], l.Headers["Referer"], l.Headers["Origin"])
}

func buildManifest(c *catalog) (movManifest, MOVStats) {
	st := c.state
	opts := st.Settings.MOV
	m := movManifest{
		Schema: "mov.resource/1", HubID: st.HubID, Name: opts.Name, Complete: true, Policy: opts.Policy,
		Warehouses: []movWarehouse{}, Channels: []movChannel{}, HasEPG: len(c.files["epg.xml"]) != 0,
	}
	stats := MOVStats{HasEPG: m.HasEPG}
	positions := make(map[string]int)
	orders := make(map[string]int)
	seenLines := make(map[string]bool)
	var linked movLiveMatches
	for i, sub := range st.Sources {
		if !sub.Enabled {
			continue
		}
		scopes := movLiveScopes(sub.MOVLivePairs)
		for _, f := range sub.Feeds {
			name := sub.Name
			if sub.Kind == "depot" {
				name = f.Name
			}
			if config := c.configs[f.ID]; len(config) > 0 {
				sites := movSites(config, f, sub.MOVVODReviews)
				if len(sites) > 0 {
					m.Warehouses = append(m.Warehouses, movWarehouse{ID: f.ID, Name: movText(name, "影视仓"), Sites: sites})
					stats.Sites += len(sites)
					for _, s := range sites {
						if s.Adapter == "unsupported" {
							stats.Unsupported++
						}
					}
				}
			}
			// Read filtered raw rows BEFORE legacy name/URL aggregation. The
			// legacy live.json representation carries only the first line's headers.
			providers := c.overview.Sources[i].providers(f.ID)
			for _, p := range orderedLists(f.Lists, sub.PreferredLives[f.ID]) {
				list := stableID(f.ID, p.Key)
				label := movText(providers[p.Key], movText(name, "线路"))
				preferred := p.Key != "" && p.Key == sub.PreferredLives[f.ID]
				for _, l := range p.Rows {
					key := strings.ToLower(strings.TrimSpace(l.Name))
					rule := st.Rules[stableID(key)]
					ref := lineKey(list, l)
					if rule.Hidden || sub.DisabledLines[ref] || movURL(l.URL) == "" {
						continue
					}
					headers, ok := movHeaders(l)
					if !ok {
						continue
					}
					id := "ch-" + stableID(key, channelScope(l))
					entry := movLine{Label: movText(l.Label, label), URL: l.URL, Headers: headers}
					entry.ID = movLineID(id, entry)
					duplicate := seenLines[entry.ID]
					if side, ok := scopes[movLiveScope{list, l.Group}]; ok {
						linked.add(side, l, id, entry, movLiveRank(sub.Checks[ref], preferred), duplicate)
					}
					if duplicate {
						continue
					}
					seenLines[entry.ID] = true
					idx, exists := positions[id]
					if !exists {
						idx = len(m.Channels)
						positions[id] = idx
						orders[id] = rule.Order
						m.Channels = append(m.Channels, movChannel{
							ID: id, Name: movText(first(rule.Name, l.Name), "未命名频道"),
							Group: movText(first(rule.Group, l.Group), "其他"), TVGID: movText(l.TVGID, ""),
							Logo: movURL(first(rule.Logo, l.Logo)),
						})
					}
					ch := &m.Channels[idx]
					if ch.Logo == "" {
						ch.Logo = movURL(l.Logo)
					}
					ch.Lines = append(ch.Lines, entry)
					stats.Lines++
				}
			}
		}
	}
	stats.Lines += linked.apply(m.Channels, positions)
	weight := func(id string) int {
		if n := orders[id]; n != 0 {
			return n
		}
		return 100000
	}
	slices.SortStableFunc(m.Channels, func(a, b movChannel) int { return cmp.Compare(weight(a.ID), weight(b.ID)) })
	if st.MOVFirst != "" {
		pos := slices.IndexFunc(m.Channels, func(ch movChannel) bool { return movCardKey(ch) == st.MOVFirst })
		if pos > 0 {
			moveFirst(m.Channels, pos)
		}
	}
	stats.Warehouses = len(m.Warehouses)
	stats.Channels = len(m.Channels)
	return m, stats
}
