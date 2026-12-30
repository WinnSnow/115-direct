package tvbox

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
)

// A diagnostic link selects a cached line, never a caller-supplied URL.
// Changing a channel's order cannot silently switch the tested stream.
type lineRef struct {
	ch    *channel
	index int
}

type LineLinks struct {
	Number   int    `json:"number"`
	Provider string `json:"provider"`
	Config   string `json:"config"`
	M3U      string `json:"m3u"`
}

func (s *Service) LineLinks(channelID string) []LineLinks {
	c := s.current.Load()
	if !c.state.Settings.Enabled || c.state.Token == "" {
		return nil
	}
	var out []LineLinks
	for key, ref := range c.lines {
		if ref.ch.ID != channelID {
			continue
		}
		out = append(out, LineLinks{
			Number: ref.index + 1, Provider: ref.ch.lines[ref.index].provider,
			Config: c.state.link("config.json") + "&line=" + key,
			M3U:    c.state.link("live.m3u") + "&line=" + key,
		})
	}
	slices.SortFunc(out, func(a, b LineLinks) int { return cmp.Compare(a.Number, b.Number) })
	return out
}

func (c *catalog) singleLine(file, key string) []byte {
	ref, ok := c.lines[key]
	if !ok {
		return nil
	}
	l := ref.ch.lines[ref.index]
	switch file {
	case "live.m3u":
		ch := &channel{ChannelView: ref.ch.ChannelView, lines: []line{l}}
		body, _ := makeM3U([]*channel{ch}, "", false)
		return body
	case "config.json":
		var doc map[string]json.RawMessage
		if json.Unmarshal(c.files[file], &doc) != nil || doc == nil {
			return nil
		}
		live := map[string]any{
			"type": 0, "name": fmt.Sprintf("%s · %s · 线路 %d", ref.ch.Name, l.provider, ref.index+1),
			"url": c.state.link("live.m3u") + "&line=" + key,
		}
		for k, v := range map[string]string{"ua": l.UA, "referer": l.Referer, "origin": l.Origin} {
			if v != "" {
				live[k] = v
			}
		}
		doc["lives"] = marshal([]any{live})
		return marshal(doc)
	}
	return nil
}
