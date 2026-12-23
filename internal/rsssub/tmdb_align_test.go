package rsssub

import (
	"testing"

	"github.com/local/115-direct/internal/tmdb"
)

func remakeCandidates() []tmdb.Candidate {
	return []tmdb.Candidate{
		{Kind: "movie", Title: "怒火救援", OriginalTitle: "Man on Fire", ID: 204, Year: 2004, Rating: 9.9, Score: 100},
		{Kind: "movie", Title: "怒火救援", OriginalTitle: "Man on Fire", ID: 187, Year: 1987},
		{Kind: "movie", Title: "怒火救援", OriginalTitle: "Man on Fire", ID: 226, Year: 2026},
	}
}

func TestPickBestTMDBCandidateRemakes(t *testing.T) {
	cands := append(remakeCandidates(),
		tmdb.Candidate{Kind: "tv", Title: "怒火救援", ID: 301, Year: 2026},
		tmdb.Candidate{Kind: "movie", Title: "怒火救援外传", ID: 401, Year: 2026},
	)
	for _, tc := range []struct {
		query, kind, inferred string
		year                  int
		wantID                int64
	}{
		{"怒火救援", "movie", "", 2026, 226},
		{"怒火救援 2026", "", "", 0, 226},
		{"怒火救援（1987）", "movie", "", 0, 187},
		{"怒火救援 (2004)", "movie", "", 2026, 226},
		{"Man on Fire 2026", "movie", "", 0, 226},
		{"怒火救援", "", "tv", 0, 301},
		{"怒火救援", "movie", "tv", 0, 204},
		{"怒火救援", "tv", "", 2026, 301},
	} {
		got := pickBestTMDBCandidate(cands, tc.query, tc.kind, tc.inferred, tc.year)
		if got == nil || got.ID != tc.wantID {
			t.Fatalf("query=%q year=%d kind=%q got %+v; want id %d", tc.query, tc.year, tc.kind, got, tc.wantID)
		}
	}
	if cands[0].ID != 204 {
		t.Fatal("selection mutated the upstream candidate slice")
	}
	if got := pickBestTMDBCandidate(cands[:2], "怒火救援 2026", "movie", "", 0); got != nil {
		t.Fatalf("an absent remake must not bind an older IMDb identity: %+v", got)
	}
}

func TestTMDBAlternativesOnlySameNameAndKind(t *testing.T) {
	cands := remakeCandidates()
	cands = append(cands, cands[1],
		tmdb.Candidate{ID: 12, Kind: "tv", Title: "怒火救援"},
		tmdb.Candidate{ID: 13, Kind: "movie", Title: "怒火救援外传"},
	)
	if got := tmdbAlternatives(cands, &cands[0], "怒火救援"); len(got) != 3 {
		t.Fatalf("unrelated or duplicate candidates: %+v", got)
	}
	if got := tmdbAlternatives(cands, &cands[0], "怒火"); len(got) != 3 {
		t.Fatalf("partial title lost same-name candidates: %+v", got)
	}
	for i := int64(1); i <= 8; i++ {
		cands = append(cands, tmdb.Candidate{ID: i, Kind: "movie", Title: "怒火救援"})
	}
	if got := tmdbAlternatives(cands, &cands[0], "怒火救援"); len(got) != 6 || got[5].ID != 3 {
		t.Fatalf("want first six in popularity order, got %+v", got)
	}
	if got := tmdbAlternatives(cands[:1], &cands[0], "怒火救援"); got != nil {
		t.Fatal("unambiguous search should omit alternatives")
	}
}
