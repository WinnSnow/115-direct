package tvbox

import (
	"cmp"
	"errors"
	"slices"
	"strings"
)

// MOVLivePair allows exact programme matches between two original groups
// in different lists of one warehouse. Unmatched entries are left alone.
// List IDs are the opaque Inspection.ListID values, never URLs or ordinals.
// This setting is not part of the MOV wire contract.
type MOVLivePair struct {
	LeftListID  string `json:"left_list_id"`
	LeftGroup   string `json:"left_group"`
	RightListID string `json:"right_list_id"`
	RightGroup  string `json:"right_group"`
}

type movLiveScope struct{ list, group string }

func (p MOVLivePair) sides() [2]movLiveScope {
	return [2]movLiveScope{{p.LeftListID, p.LeftGroup}, {p.RightListID, p.RightGroup}}
}

func validateMOVLivePairs(src source, pairs []MOVLivePair) error {
	if len(pairs) == 0 {
		return nil
	}
	if len(pairs) > 32 {
		return errors.New("每份订阅最多关联 32 对 MOV 直播分组")
	}
	feeds := make(map[movLiveScope]string)
	for _, f := range src.Feeds {
		for _, p := range f.Lists {
			list := stableID(f.ID, p.Key)
			for _, row := range p.Rows {
				feeds[movLiveScope{list, row.Group}] = f.ID
			}
		}
	}
	used := make(map[movLiveScope]bool)
	for _, pair := range pairs {
		sides := pair.sides()
		for _, side := range sides {
			if feeds[side] == "" || movText(side.group, "") == "" || used[side] {
				return errors.New("MOV 关联分组已变更、无效或重复，请重新检查订阅")
			}
			used[side] = true
		}
		if sides[0].list == sides[1].list || feeds[sides[0]] != feeds[sides[1]] {
			return errors.New("MOV 关联分组必须来自同一仓的两份不同直播列表")
		}
	}
	return nil
}

type movLiveCandidate struct {
	line movLine
	rank int
}

type movLiveMember struct {
	channel string
	tvg     string
	rows    []movLiveCandidate
}

type movLiveMatch struct {
	members [2]movLiveMember
	invalid bool
}

type movLiveSide struct {
	names map[string]*movLiveMatch
	side  int
}

// Matches are local to a pair in one subscription. Keep their discovery
// order so map iteration can never change the published revision.
type movLiveMatches []*movLiveMatch

func movLiveScopes(pairs []MOVLivePair) map[movLiveScope]movLiveSide {
	if len(pairs) == 0 {
		return nil
	}
	scopes := make(map[movLiveScope]movLiveSide, 2*len(pairs))
	for _, pair := range pairs {
		names := make(map[string]*movLiveMatch)
		for i, scope := range pair.sides() {
			scopes[scope] = movLiveSide{names, i}
		}
	}
	return scopes
}

// Use only results already saved for this exact source line, never probe
// during publication. A failure moves a line back but never deletes it.
func movLiveRank(result CheckResult, preferred bool) int {
	rank := 0
	switch result.Status {
	case "pass":
		rank = -2
	case "uncertain", "limited":
		rank = 2
	case "failed":
		rank = 4
	}
	if preferred {
		rank--
	}
	return rank
}

func (m *movLiveMatches) add(side movLiveSide, raw line, id string, entry movLine, rank int, duplicate bool) {
	// A display rename, fuzzy title match or common URL is not evidence that
	// two programmes are equal. Names must match including regional suffixes.
	name := strings.TrimSpace(raw.Name)
	x := side.names[name]
	if x == nil {
		x = &movLiveMatch{}
		side.names[name] = x
		*m = append(*m, x)
	}
	member := &x.members[side.side]
	tvg := movText(raw.TVGID, "")
	if movText(name, "") == "" || (raw.TVGID != "" && tvg == "") ||
		(member.channel != "" && member.channel != id) {
		x.invalid = true
		return
	}
	member.channel, member.tvg = id, tvg
	// Check ambiguous identities even for duplicates, but only claim rows
	// actually published by this group, never an earlier warehouse's line.
	if !duplicate {
		member.rows = append(member.rows, movLiveCandidate{entry, rank})
	}
}

// Keep native line order on ties. An identical URL with a different set of
// effective headers is a separate candidate, not a duplicate.
func supplementMOVLines(ch *movChannel, native, other []movLiveCandidate) int {
	ranks := make(map[string]int, len(native)+len(other))
	for _, item := range native {
		ranks[item.line.ID] = item.rank
	}
	before := len(ch.Lines)
	for _, item := range other {
		line := item.line
		line.ID = movLineID(ch.ID, line)
		if _, exists := ranks[line.ID]; exists {
			continue
		}
		ranks[line.ID] = item.rank
		ch.Lines = append(ch.Lines, line)
	}
	slices.SortStableFunc(ch.Lines, func(a, b movLine) int {
		return cmp.Compare(ranks[a.ID], ranks[b.ID])
	})
	return len(ch.Lines) - before
}

func (m movLiveMatches) apply(channels []movChannel, positions map[string]int) int {
	added := 0
	for _, x := range m {
		a, b := &x.members[0], &x.members[1]
		if x.invalid || len(a.rows) == 0 || len(b.rows) == 0 {
			continue
		}
		if a.tvg == "" && b.tvg == "" {
			continue // two unnumbered regional editions are not a match
		}
		if a.tvg != "" && b.tvg != "" && a.tvg != b.tvg {
			continue // never override conflicting guide IDs
		}
		left, right := &channels[positions[a.channel]], &channels[positions[b.channel]]
		// A global channel ID may also occur in a third group or warehouse.
		// Only touch a card if the pair accounts for ALL its native lines.
		// Thus no additions can transitively leak into a second association.
		if left == right {
			// Same guide ID: already a single card. Rank, never duplicate.
			if len(left.Lines) == len(a.rows)+len(b.rows) {
				supplementMOVLines(left, append(a.rows, b.rows...), nil)
			}
			continue
		}
		if len(left.Lines) != len(a.rows) || len(right.Lines) != len(b.rows) {
			continue
		}
		added += supplementMOVLines(left, a.rows, b.rows)
		added += supplementMOVLines(right, b.rows, a.rows)
	}
	return added
}
