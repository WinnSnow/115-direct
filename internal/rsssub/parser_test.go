package rsssub

import "testing"

func TestParseReleaseDetectedYear(t *testing.T) {
	for _, tc := range []struct {
		title string
		year  int
	}{
		{"Man.on.Fire.2004.2160p.UHD.BluRay.x265-GRP", 2004},
		{"[GM-Team][国漫][沧元图][2026][108][2160p][2004A8F1]", 2026},
		{"News.Show.20260315.1080p.WEB-DL", 0},
		{"1917.2019.2160p.BluRay", 2019},
		{"2012.2009.1080p.BluRay.2026.REMASTER", 2009},
		{"[4K] 2012.2009.1080p.BluRay.2026.REMASTER", 2009},
		{"WALL.E.2008.1080p", 2008},
		{"[GM-Team] 沧元图 [108] (2004A8F1) [abcdef12]", 0},
		{"News.EP1988.1080p", 0},
		{"News.S01E1988.2160p", 0},
		{"News.EP.1988.1080p", 0},
		{"News.EP1988-1992.1080p", 0},
		{"News.S04E.1988.1080p", 0},
		{"综艺 更新至2004 [1080p]", 0},
		{"综艺 1988-2004集 [1080p]", 0},
		{"综艺.2026.EP 1988-1992.1080p", 2026},
		{"综艺 第2004集 [20260315]", 0},
		{"综艺 第 2004 集 [2004A8F1]", 0},
		{"剧名_2026_S03E05_2160p", 2026},
		{"老片（1950）[2160P]", 1950},
		{"新片.2039.WEB-DL", 2039},
		{"老片.1949.1080p", 0},
		{"新片.2040.1080p", 0},
	} {
		t.Run(tc.title, func(t *testing.T) {
			if got := ParseRelease(tc.title, 0, 0).DetectedYear; got != tc.year {
				t.Fatalf("DetectedYear = %d; want %d", got, tc.year)
			}
		})
	}
}

func TestEnrichParsedFromSubtitle(t *testing.T) {
	const pack = "Small Town Remedy S01 2026 2160p"
	for _, tc := range []struct {
		subtitle    string
		first, last int
		label       string
	}{
		{"小城良方 第一季 第1-7集", 1, 7, "S01E01-E07"},
		{"小城良方 第一季 1-7集", 1, 7, "S01E01-E07"},
		{"小城良方 第一季 EP01-07", 1, 7, "S01E01-E07"},
		{"小城良方 第一季 EP06-EP09", 6, 9, "S01E06-E09"},
		{"小城良方 更至07集", 1, 7, "S01E01-E07"},
		{"小城良方 更新至第1-7集", 1, 7, "S01E01-E07"},
		{"小城良方 共29集 更新至第7集", 1, 7, "S01E01-E07"},
		{"小城良方 更新至第1集", 1, 1, "S01E01"},
		{"小城良方 第 8 至 12 話", 8, 12, "S01E08-E12"},
	} {
		t.Run(tc.subtitle, func(t *testing.T) {
			p := ParseRelease(pack, 0, 0)
			enrichParsedFromSubtitle(&p, tc.subtitle, 0, 0)
			if p.IsSeasonPack || !p.HasEpisode || p.IsBatch != (tc.last-tc.first >= 4) ||
				p.Episode != tc.first || p.EpisodeEnd != tc.last || p.RawSeason != 1 || p.Season != 1 ||
				p.RawEpisode != tc.first || p.RawEpisodeEnd != tc.last || p.EpisodeCount != 0 || p.SeasonEnd != 0 ||
				p.EpisodeLabel != tc.label || p.RawEpisodeLabel != tc.label || p.Mapped ||
				p.DetectedYear != 2026 || p.Quality.Resolution != 2160 {
				t.Fatalf("unexpected partial release: %+v", p)
			}
		})
	}
	for _, subtitle := range []string{"小城良方 第一季 全29集", "共 29 期", "全29话"} {
		p := ParseRelease(pack, 0, 0)
		enrichParsedFromSubtitle(&p, subtitle, 0, 0)
		if !p.IsSeasonPack || !p.IsBatch || p.HasEpisode || p.EpisodeCount != 29 || p.EpisodeLabel != "S01 全季" {
			t.Errorf("%s: unexpected full season: %+v", subtitle, p)
		}
	}
	for _, subtitle := range []string{"小城良方 第一季 全29集", "1-7集", "更新至第7集"} {
		p := ParseRelease("Small.Town.Remedy.S01E05.2026.2160p", 0, 0)
		enrichParsedFromSubtitle(&p, subtitle, 0, 0)
		if !p.HasEpisode || p.IsSeasonPack || p.EpisodeCount != 0 || p.EpisodeLabel != "S01E05" {
			t.Errorf("single episode overwritten: %+v", p)
		}
	}
	p := ParseRelease("Small Town Remedy S03 2160p", 1, 22)
	enrichParsedFromSubtitle(&p, "第三季 第1-7集", 1, 22)
	if !p.Mapped || p.RawEpisodeLabel != "S03E01-E07" || p.EpisodeLabel != "S01E23-E29" {
		t.Errorf("incorrect mapping: %+v", p)
	}
	for _, subtitle := range []string{"2026 年 主演 12 人", "更新至 2026 年", "第1-2026集", "共29集 更新至待定", "第7-1集", ""} {
		p := ParseRelease(pack, 0, 0)
		enrichParsedFromSubtitle(&p, subtitle, 0, 0)
		if !p.IsSeasonPack || p.HasEpisode || p.EpisodeCount != 0 {
			t.Errorf("unrelated numbers or invalid range parsed: %+v", p)
		}
	}
}
