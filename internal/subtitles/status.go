package subtitles

import (
	"context"
	"sort"
	"strings"

	"github.com/local/115-direct/internal/store"
)

type Summary struct {
	Total     int   `json:"total"`
	Synced    int   `json:"synced"`
	Tracks    int   `json:"tracks"`
	Bytes     int64 `json:"bytes"`
	Protected int   `json:"protected"`
	Failed    int   `json:"failed"`
	Pending   int   `json:"pending"`
	Empty     int   `json:"empty"`
}
type View struct {
	Settings Settings               `json:"settings"`
	Summary  Summary                `json:"summary"`
	Progress Progress               `json:"progress"`
	Total    int                    `json:"total"`
	Items    []store.SubtitleRecord `json:"items"`
}

func (s *Manager) View(ctx context.Context, filter, query string, page, size int) (View, error) {
	var v View
	o, err := s.Settings(ctx)
	if err != nil {
		return v, err
	}
	v.Settings = o
	v.Progress = s.Progress()
	items, err := s.targets(ctx)
	if err != nil {
		return v, err
	}
	v.Summary.Total = len(items)
	q := strings.ToLower(strings.TrimSpace(query))
	records := []store.SubtitleRecord{}
	for _, t := range items {
		r := t.previous
		switch r.Status {
		case "pending":
			v.Summary.Pending++
		case "synced":
			v.Summary.Synced++
		case "protected":
			v.Summary.Protected++
		case "empty":
			v.Summary.Empty++
		case "failed":
			v.Summary.Failed++
		}
		match := strings.Contains(strings.ToLower(r.Output), q)
		for _, track := range r.Tracks {
			if track.State == "written" || track.State == "reused" || track.State == "retained" {
				v.Summary.Tracks++
				v.Summary.Bytes += track.Bytes
			}
			match = match || strings.Contains(strings.ToLower(track.Source+" "+track.File+" "+track.Label), q)
		}
		if match && (filter == "all" || filter == "" || r.Status == filter) {
			records = append(records, r)
		}
	}
	sort.SliceStable(records, func(i, j int) bool { return records[i].UpdatedAt.After(records[j].UpdatedAt) })
	v.Total = len(records)
	start := min((page-1)*size, v.Total)
	v.Items = records[start:min(start+size, v.Total)]
	return v, nil
}
