package rsssub

import (
	"fmt"
	"testing"
)

func TestFilterYearMismatch(t *testing.T) {
	for _, tc := range []struct {
		kind     string
		expected int
		title    string
		mismatch bool
	}{
		{"movie", 2026, "怒火救援.2026.1080p", false},
		{"movie", 2026, "怒火救援.2004.2160p", true},
		{"movie", 2026, "怒火救援 (1987)", true},
		{"movie", 2026, "Man.on.Fire.2027.2160p", true},
		{"movie", 2026, "怒火救援.1080p", false},
		{"movie", 0, "怒火救援.2004", false},
		{"tv", 2023, "沧元图.2026.S03E05.WEB-DL", false},
		{"tv", 2023, "沧元图.2004.S01E01.WEB-DL", true},
		{"tv", 2023, "沧元图.2022.S01E01", false},
		{"tv", 2023, "沧元图.2021.S01E01", true},
		{"tv", 2023, "[GM-Team] 沧元图 [108]", false},
		{"tv", 2016, "Signal.2026.S02E01.1080p.WEB-DL", false},
		{"tv", 2016, "信号 第二季 (2026) 全集", false},
		{"tv", 2016, "信号.2014.S02E01.1080p", true},
	} {
		for _, strict := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/strict=%t", tc.title, strict), func(t *testing.T) {
				cf, err := compileFilter(FilterSpec{TMDBKind: tc.kind, ExpectedYear: tc.expected, StrictYear: strict})
				if err != nil {
					t.Fatal(err)
				}
				it := SearchItem{Title: tc.title, Parsed: ParseRelease(tc.title, 0, 0)}
				cf.evaluate(&it, nil, nil, nil, nil, nil)
				allowed := !strict || !tc.mismatch
				if it.YearMismatch != tc.mismatch || it.Matched != allowed || it.Actionable != allowed {
					t.Fatalf("mismatch=%v matched=%v actionable=%v", it.YearMismatch, it.Matched, it.Actionable)
				}
				wantReason := ""
				if !allowed {
					wantReason = fmt.Sprintf("年份不符（资源 %d ≠ 目标 %d）", it.Parsed.DetectedYear, tc.expected)
				}
				if it.FilterReason != wantReason {
					t.Fatalf("reason=%q; want %q", it.FilterReason, wantReason)
				}
			})
		}
	}
}

func TestYearMismatchPreservesOtherFilters(t *testing.T) {
	cf, err := compileFilter(FilterSpec{TMDBKind: "movie", ExpectedYear: 2026, MinResolution: 2160})
	if err != nil {
		t.Fatal(err)
	}
	it := SearchItem{Title: "怒火救援.2004.1080p"}
	it.Parsed = ParseRelease(it.Title, 0, 0)
	cf.evaluate(&it, nil, nil, nil, nil, nil)
	if !it.YearMismatch || it.Matched || it.Actionable || it.FilterReason != "清晰度 1080P 低于 2160P" {
		t.Fatalf("non-strict year overrode resolution filter: %+v", it)
	}
}
