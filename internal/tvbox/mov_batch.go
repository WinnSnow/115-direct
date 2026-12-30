package tvbox

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
)

// An edit belongs to one complete *admin* snapshot. The public RC1 revision
// alone isn't enough: changing a filtered-out row may leave it unchanged.
var ErrMOVBatchChanged = errors.New("订阅或频道已变化，请重新打开联动调整")

var errMOVBatch = errors.New("请核对站点、原线路和要置顶的频道后再保存")

type MOVCardChoice struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`
	TVGID string `json:"tvg_id,omitempty"`
}

type MOVBatchOptions struct {
	Snapshot string          `json:"snapshot"`
	Revision string          `json:"revision"`
	First    string          `json:"first"`
	Cards    []MOVCardChoice `json:"cards"`
}

type MOVFilterChange struct {
	SourceID string `json:"source_id"`
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Enabled  *bool  `json:"enabled"`
}

type MOVBatch struct {
	Snapshot string            `json:"snapshot"`
	Changes  []MOVFilterChange `json:"changes"`
	// nil: leave alone; empty: reset. A card is not a legacy name-wide rule.
	First *string `json:"first"`
}

func movCardKey(c movChannel) string {
	return stableID(c.ID, c.Name, c.Group, c.TVGID)
}

// Only expose published card identities. Never expose line URLs, parameters,
// headers, the private review records, or either distribution credential.
func (s *Service) MOVBatchOptions() (MOVBatchOptions, error) {
	c := s.current.Load()
	var opts MOVBatchOptions
	if !c.movEnabled() {
		return opts, ErrNotFound
	}
	var d movManifest
	if json.Unmarshal(c.manifest, &d) != nil || !d.Complete || c.editID == "" {
		return opts, errMOVBatch
	}
	opts.Snapshot, opts.Revision = c.editID, d.Revision
	opts.Cards = make([]MOVCardChoice, 0, len(d.Channels))
	for _, ch := range d.Channels {
		key := movCardKey(ch)
		if c.state.MOVFirst == key {
			opts.First = key
		}
		opts.Cards = append(opts.Cards, MOVCardChoice{key, ch.Name, ch.Group, ch.TVGID})
	}
	return opts, nil
}

// Apply deltas to the current filters rather than replacing the complete
// exclusion lists from a potentially stale browser tab. Resolve against raw
// physical rows (inspection de-duplicates some display rows).
func applyMOVFilters(sub *source, view SourceView, edits []MOVFilterChange) error {
	type item struct{ kind, id string }
	requested := make(map[item]bool, len(edits))
	for _, e := range edits {
		k := item{e.Kind, e.ID}
		if _, seen := requested[k]; seen || e.Enabled == nil || e.ID == "" || (e.Kind != "site" && e.Kind != "line") {
			return errMOVBatch
		}
		requested[k] = *e.Enabled
	}
	found := make(map[item]int, len(requested))
	for _, site := range view.Sites {
		k := item{"site", site.ID}
		if _, ok := requested[k]; ok {
			found[k]++
		}
	}
	for _, f := range sub.Feeds {
		for _, p := range f.Lists {
			list := stableID(f.ID, p.Key)
			for _, row := range p.Rows {
				k := item{"line", lineKey(list, row)}
				if _, ok := requested[k]; ok {
					found[k]++
				}
			}
		}
	}

	sub.DisabledSites = slices.Clone(sub.DisabledSites)
	sub.DisabledLines = maps.Clone(sub.DisabledLines)
	for _, e := range edits {
		k := item{e.Kind, e.ID}
		if found[k] != 1 {
			return errMOVBatch
		}
		if e.Kind == "site" {
			if slices.Contains(sub.DisabledSites, e.ID) != *e.Enabled {
				return ErrMOVBatchChanged
			}
			if *e.Enabled {
				sub.DisabledSites = slices.DeleteFunc(sub.DisabledSites, func(id string) bool { return id == e.ID })
			} else {
				sub.DisabledSites = append(sub.DisabledSites, e.ID)
			}
			continue
		}
		if sub.DisabledLines[e.ID] != *e.Enabled {
			return ErrMOVBatchChanged
		}
		if *e.Enabled {
			delete(sub.DisabledLines, e.ID)
		} else {
			if sub.DisabledLines == nil {
				sub.DisabledLines = make(map[string]bool)
			}
			sub.DisabledLines[e.ID] = true
		}
	}
	return nil
}

func (s *Service) ApplyMOVBatch(ctx context.Context, req MOVBatch) error {
	if len(req.Changes) > 256 || len(req.Changes) == 0 && req.First == nil {
		return errMOVBatch
	}
	return s.updateChecked(ctx, func(next *state) error {
		prev := s.current.Load()
		if !prev.movEnabled() || req.Snapshot == "" || prev.editID != req.Snapshot {
			return ErrMOVBatchChanged
		}
		if req.First != nil {
			if *req.First == next.MOVFirst {
				return errMOVBatch
			}
			if *req.First != "" {
				options, err := s.MOVBatchOptions()
				if err != nil || !slices.ContainsFunc(options.Cards, func(c MOVCardChoice) bool { return c.ID == *req.First }) {
					return errMOVBatch
				}
			}
			next.MOVFirst = *req.First
		}
		changes := make(map[string][]MOVFilterChange)
		for _, edit := range req.Changes {
			changes[edit.SourceID] = append(changes[edit.SourceID], edit)
		}
		for id, edits := range changes {
			pos := findSource(next, id)
			if id == "" || pos < 0 || !next.Sources[pos].Enabled {
				return errMOVBatch
			}
			if err := applyMOVFilters(&next.Sources[pos], prev.overview.Sources[pos], edits); err != nil {
				return err
			}
		}
		return nil
	}, func(c *catalog) error {
		// Filtering out the proposed first card in the same batch cancels
		// the entire operation; never silently promote another same-name card.
		if req.First != nil && c.state.MOVFirst != *req.First {
			return errMOVBatch
		}
		return nil
	})
}
