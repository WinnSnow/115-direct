package tvbox

import (
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"time"
)

type guide struct {
	Key        string
	Until      time.Time
	Programmes int
	Channels   map[string]string
	Gzip       []byte
}

func (g *guide) xml() []byte {
	r, err := gzip.NewReader(bytes.NewReader(g.Gzip))
	if err != nil {
		return nil
	}
	defer r.Close()
	raw, _ := limitRead(r, maxGuide)
	return raw
}

func xmlTime(raw string) time.Time {
	for _, layout := range []string{"20060102150405 -0700", "20060102150405", "200601021504 -0700"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func parseGuide(raw []byte) (*guide, error) {
	bad := errors.New("无效或空的 XMLTV 节目表")
	raw = bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}))
	d := xml.NewDecoder(bytes.NewReader(raw))
	g := &guide{Channels: make(map[string]string)}
	depth, roots := 0, 0
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, bad
		}
		switch v := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
				if roots != 1 || v.Name.Local != "tv" {
					return nil, bad
				}
			}
			if depth == 1 && v.Name.Local == "channel" {
				var ch struct {
					ID    string   `xml:"id,attr"`
					Names []string `xml:"display-name"`
				}
				if err := d.DecodeElement(&ch, &v); err != nil || len(ch.ID) > 256 {
					return nil, bad
				}
				for _, name := range append(ch.Names, ch.ID) {
					if name != "" && ch.ID != "" && len(name) <= 512 {
						g.Channels[name] = ch.ID
					}
				}
				continue
			}
			if depth == 1 && v.Name.Local == "programme" {
				g.Programmes++
				for _, a := range v.Attr {
					if a.Name.Local == "stop" {
						if t := xmlTime(a.Value); t.After(g.Until) {
							g.Until = t
						}
					}
				}
			}
			depth++
			if depth > 64 {
				return nil, bad
			}
		case xml.EndElement:
			depth--
		case xml.Directive:
			// Never advertise an XML document with external entity definitions.
			if !strings.EqualFold(strings.TrimSpace(string(v)), "DOCTYPE tv") {
				return nil, bad
			}
		case xml.ProcInst:
			if v.Target != "xml" {
				return nil, bad
			}
		}
	}
	if roots != 1 || g.Programmes == 0 {
		return nil, bad
	}
	var compressed bytes.Buffer
	z, _ := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
	_, _ = z.Write(raw)
	_ = z.Close()
	g.Gzip = compressed.Bytes()
	return g, nil
}

func (im *importer) selectGuide(locations []string, old *guide) *guide {
	if len(locations) == 0 {
		return nil
	}
	var selected *guide
	for _, loc := range locations {
		if old != nil && old.Key == stableID(loc) {
			selected = old
		}
	}
	for _, loc := range locations {
		raw, _, err := im.fetch(loc, "", true)
		if err != nil {
			continue
		}
		g, err := parseGuide(raw)
		if err != nil {
			continue
		}
		g.Key = stableID(loc)
		if selected == nil || !g.Until.Before(selected.Until) {
			selected = g
		}
		if g.Until.After(time.Now()) {
			break
		}
	}
	switch {
	case selected == nil:
		im.warn("节目表暂不可用，频道仍可导出")
	case selected == old:
		im.warn("节目表未更新，保留上次结果")
	case !selected.Until.IsZero() && selected.Until.Before(time.Now()):
		im.warn("上游节目表已过期，等待更新")
	}
	return selected
}
