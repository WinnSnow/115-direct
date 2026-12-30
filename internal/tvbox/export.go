package tvbox

import (
	"fmt"
	"strings"
)

var (
	cleanText = strings.NewReplacer("\r", " ", "\n", " ", "\x00", "")
	cleanName = strings.NewReplacer("\r", " ", "\n", " ", "\x00", "", ",", "，", "\"", "＂")
)

func attr(w *strings.Builder, key, value string) {
	if value != "" {
		fmt.Fprintf(w, ` %s="%s"`, key, strings.ReplaceAll(cleanText.Replace(value), "\"", "%22"))
	}
}

func (ch *channel) jellyfinLine(used map[string]bool) []line {
	// One HTTP(S) line per name. Respect explicit preferences; otherwise
	// prefer a plain URL since M3U tuners often only know a global UA.
	var selected []line
	for _, l := range ch.lines {
		if !isHTTP(l.URL) || used[l.URL] {
			continue
		}
		if l.preferred || (l.UA == "" && l.Origin == "" && l.Referer == "") {
			return []line{l}
		}
		if selected == nil {
			selected = []line{l}
		}
	}
	return selected
}

func makeM3U(channels []*channel, epg string, jellyfin bool) ([]byte, int) {
	var b strings.Builder
	// Jellyfin keys a tuner channel by its URL, not its display name.
	used := make(map[string]bool)
	b.WriteString("#EXTM3U")
	attr(&b, "x-tvg-url", epg)
	b.WriteByte('\n')
	count := 0
	for _, ch := range channels {
		lines := ch.lines
		if jellyfin {
			lines = ch.jellyfinLine(used)
			if len(lines) > 0 {
				used[lines[0].URL] = true
			}
		}
		for _, l := range lines {
			name := cleanName.Replace(ch.Name)
			b.WriteString("#EXTINF:-1")
			attr(&b, "tvg-id", ch.TVGID)
			attr(&b, "tvg-name", name)
			attr(&b, "tvg-logo", ch.Logo)
			attr(&b, "group-title", cleanName.Replace(ch.Group))
			attr(&b, "http-user-agent", l.UA)
			attr(&b, "http-referer", l.Referer)
			attr(&b, "http-origin", l.Origin)
			fmt.Fprintf(&b, ",%s\n", name)
			if l.UA != "" {
				fmt.Fprintf(&b, "#EXTVLCOPT:http-user-agent=%s\n", cleanText.Replace(l.UA))
			}
			if l.Referer != "" {
				fmt.Fprintf(&b, "#EXTVLCOPT:http-referrer=%s\n", cleanText.Replace(l.Referer))
			}
			b.WriteString(l.URL)
			b.WriteByte('\n')
			count++
		}
	}
	if count == 0 {
		return nil, 0
	}
	return []byte(b.String()), count
}

func orderedGroups(channels []*channel) ([]string, map[string][]*channel) {
	var order []string
	groups := make(map[string][]*channel)
	for _, ch := range channels {
		if groups[ch.Group] == nil {
			order = append(order, ch.Group)
		}
		groups[ch.Group] = append(groups[ch.Group], ch)
	}
	return order, groups
}

func makeTXT(channels []*channel) []byte {
	var b strings.Builder
	order, groups := orderedGroups(channels)
	for _, group := range order {
		fmt.Fprintf(&b, "%s,#genre#\n", cleanName.Replace(group))
		for _, ch := range groups[group] {
			b.WriteString(cleanName.Replace(ch.Name))
			b.WriteByte(',')
			for i, l := range ch.lines {
				if i > 0 {
					b.WriteByte('#')
				}
				b.WriteString(strings.ReplaceAll(l.URL, "#", "%23"))
				if l.Label != "" {
					b.WriteString("$" + strings.ReplaceAll(cleanName.Replace(l.Label), "#", "＃"))
				}
			}
			b.WriteByte('\n')
		}
	}
	return []byte(b.String())
}

func makeLiveConfig(channels []*channel, m3u, epg string) (config, groupsJSON []byte) {
	// Newer clients use inline groups. Older type-0 clients read the M3U
	// reference instead; both forms point to upstream playback addresses.
	order, groups := orderedGroups(channels)
	var output []map[string]any
	for _, group := range order {
		var items []map[string]any
		for _, ch := range groups[group] {
			var urls []string
			for _, l := range ch.lines {
				raw := l.URL
				if l.Label != "" {
					raw += "$" + l.Label
				}
				urls = append(urls, raw)
			}
			item := map[string]any{"name": ch.Name, "urls": urls}
			l := ch.lines[0]
			for key, value := range map[string]string{"tvgId": ch.TVGID, "logo": ch.Logo, "ua": l.UA, "referer": l.Referer, "origin": l.Origin} {
				if value != "" {
					item[key] = value
				}
			}
			items = append(items, item)
		}
		output = append(output, map[string]any{"name": group, "channel": items})
	}
	live := map[string]any{"name": "电视直播", "type": 0, "url": m3u, "groups": output}
	if epg != "" {
		live["epg"] = epg
	}
	// Live.url expects an array of groups, unlike the complete LiveConfig.
	return marshal(map[string]any{"sites": []any{}, "lives": []any{live}}), marshal(output)
}
