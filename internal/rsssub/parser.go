package rsssub

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/store"
)

type ParsedRelease struct {
	Group           string        `json:"group,omitempty"`
	EpisodeCount    int           `json:"episode_count,omitempty"`
	DetectedYear    int           `json:"detected_year,omitempty"`
	RawSeason       int           `json:"raw_season,omitempty"`
	RawEpisode      int           `json:"raw_episode,omitempty"`
	RawEpisodeEnd   int           `json:"raw_episode_end,omitempty"`
	RawEpisodeLabel string        `json:"raw_episode_label,omitempty"`
	Season          int           `json:"season,omitempty"`
	SeasonEnd       int           `json:"season_end,omitempty"`
	Episode         int           `json:"episode,omitempty"`
	EpisodeEnd      int           `json:"episode_end,omitempty"`
	Mapped          bool          `json:"mapped,omitempty"`
	HasEpisode      bool          `json:"has_episode"`
	IsBatch         bool          `json:"is_batch"`
	IsSeasonPack    bool          `json:"is_season_pack,omitempty"`
	IsNonVideo      bool          `json:"is_non_video,omitempty"`
	EpisodeLabel    string        `json:"episode_label,omitempty"`
	Quality         store.Quality `json:"quality"`
	QualityLabel    string        `json:"quality_label,omitempty"`
}

var (
	// Word boundaries exclude contiguous dates, CRC32s and tokens such as EP1988.
	releaseYearRE = regexp.MustCompile(`\b(?:19[5-9]\d|20[0-3]\d)\b`)
	// Spaced episode numbers and range endpoints can still look like years.
	yearEpisodeRE  = regexp.MustCompile(`(?i)(?:\b(?:S\d{1,2}E[.\s-]*|EP(?:ISODE)?[.\s-]*|E)|(?:第|更(?:新)?至)\s*)\d{1,4}(?:\s*[-~～–—至到]\s*\d{1,4})?|\d{1,4}(?:\s*[-~～–—至到]\s*\d{1,4})?\s*[集话話回期]`)
	releaseMediaRE = regexp.MustCompile(`(?i)\b(?:\d{3,4}[pi]|[48]k|uhd|blu[. -]?ray|web[. -]?(?:dl|rip)|remux|[xh]\.?26[45]|hevc)\b`)

	// Group extraction: leading [Group] or 【Group】, or trailing -Group
	leadingGroupRE  = regexp.MustCompile(`^\s*(?:\[([^\[\]]{2,40})\]|【([^【】]{2,40})】)`)
	trailingGroupRE = regexp.MustCompile(`-([A-Za-z0-9][A-Za-z0-9._]{1,24})(?:\.[a-z0-9]{2,4})?$`)

	// Standard S03E37 / S03E35-E36 / S03E35-36 / S01E67–S01E69
	stdSeasonEpRE = regexp.MustCompile(`(?i)\bS(\d{1,2})\s*E(\d{1,4})(?:\s*[-~–—]\s*(?:S\d{1,2}\s*)?E?(\d{1,4}))?\b`)
	// Season markers (explicit)
	cnSeasonNumRE = regexp.MustCompile(`第\s*(\d{1,2})\s*季`)
	cnSeasonZhRE  = regexp.MustCompile(`第\s*([一二两兩三四五六七八九十]+)\s*季`)
	enSeasonRE    = regexp.MustCompile(`(?i)\b(?:Season\s*|S)(\d{1,2})(?:\b|[^0-9E])`)
	romanSeasonRE = regexp.MustCompile(`(?:^|[\s\[\(._])(Ⅱ|Ⅲ|Ⅳ|Ⅴ|Ⅵ|Ⅶ|Ⅷ|Ⅸ|Ⅹ)(?:$|[\s\]\)._])`)

	// Multi-season pack ranges (explicitly reference 季 / Season / Sxx-Syy, never episode ranges)
	cnSeasonPairRE       = regexp.MustCompile(`第\s*(\d{1,2}|[一二两兩三四五六七八九十]+)\s*季\s*(?:和|与|及|、|&|\+|到|至|-|~|～|–|—)\s*第\s*(\d{1,2}|[一二两兩三四五六七八九十]+)\s*季`)
	cnSeasonRangeNumRE   = regexp.MustCompile(`(?:第\s*)?(\d{1,2})\s*[-~～–—至到、&+]\s*(\d{1,2})\s*季`)
	cnSeasonRangeZhSepRE = regexp.MustCompile(`第\s*([一二两兩三四五六七八九十]+)\s*(?:[-~～–—至到、和与及&+])\s*([一二两兩三四五六七八九十]+)\s*季`)
	cnSeasonAdjacentZhRE = regexp.MustCompile(`第\s*([一二三四五六七八九])\s*([二三四五六七八九])\s*季`)
	cnAllSeasonsRE       = regexp.MustCompile(`全\s*(\d{1,2}|[一二两兩三四五六七八九十]+)\s*季`)
	cnSeasonsAllSuffixRE = regexp.MustCompile(`(\d{1,2}|[一二两兩三四五六七八九十]+)\s*季\s*全`)
	enSeasonRangeSRE     = regexp.MustCompile(`(?i)\bS(\d{1,2})\s*[-~–—&+]\s*S(\d{1,2})(?:\b|[^0-9E])`)
	enSeasonRangeWordRE  = regexp.MustCompile(`(?i)\bSeasons?\s*(\d{1,2})\s*(?:[-~–—&+]|to|and)\s*(?:Season\s*)?(\d{1,2})\b`)

	// Subtitles often describe a rolling release whose scene title only says S01.
	subtitleFullRE     = regexp.MustCompile(`(?:全|共)\s*(\d{1,4})\s*[集话話期]`)
	subtitleRangeRE    = regexp.MustCompile(`(?:^|[^\d])(?:第\s*)?(\d{1,4})\s*[-~～–—至到]\s*(?:第\s*)?(\d{1,4})\s*[集话話期]`)
	subtitleEPRangeRE  = regexp.MustCompile(`(?i)\bEP?\s*(\d{1,4})\s*[-~～–—至到]\s*(?:EP?\s*)?(\d{1,4})\b`)
	subtitleProgressRE = regexp.MustCompile(`更(?:新)?至\s*(?:第\s*)?(\d{1,4})\s*([集话話回期])?\b`)

	// Episode markers
	epFractionRE   = regexp.MustCompile(`更(?:新)?(?:至)?\s*(\d{1,4})\s*/\s*(\d{1,4})\s*[集话話回]`)
	upToEpRE       = regexp.MustCompile(`更(?:新)?至\s*(?:第\s*)?(\d{1,4}|[一二两兩三四五六七八九十]+)\s*[集话話回]?`)
	cnEpisodeRE    = regexp.MustCompile(`(?:第\s*)?(\d{1,4})(?:\s*[-~–—至到]\s*(\d{1,4}))?\s*[集话話回]`)
	epPrefixRE     = regexp.MustCompile(`(?i)(?:^|[\s\[\(\._-])(?:EP|E)(\d{1,4})(?:\s*[-~–—]\s*(?:EP|E)?(\d{1,4}))?(?:$|[\s\]\)\._-])`)
	bracketEpRE    = regexp.MustCompile(`(?i)[\[\(【]\s*(\d{1,4})(?:v\d)?(?:\s*[-~–—]\s*(\d{1,4})(?:v\d)?)?(?:\s+(?:fin|end))?\s*[\]\)】]`)
	dashEpRE       = regexp.MustCompile(`(?:\s-\s|\s)(\d{2,4})(?:v\d)?(?:\s*[-~–—]\s*(\d{2,4}))?(?:\s*[\[\(\.]|\s*$)`)
	spaceEpRangeRE = regexp.MustCompile(`(?:\s|\)|\]|】)(\d{1,3})\s*[-~～–—至到]\s*(\d{1,3})(?:\s*$|\s+[\[(【\p{Han}A-Za-z])`)
	cjkAttachedRE  = regexp.MustCompile(`(?i)\p{Han}(\d{1,4})(?:\s*[-~–—]\s*(\d{1,4}))?\.(?:2160p|1080p|720p|4k|web|hevc|h\.?26[45]|mp4|mkv)\b`)

	// Batch / Complete pack / Non-video (OST) signals
	batchWordRE = regexp.MustCompile(`(?i)(?:合集|全集|全\s*\d+\s*[集话話]|更(?:新)?至\s*\d+|持续更新|完结|batch|complete|season\s*pack|special\s*arc|\b\d{2}\s*[-~–—]\s*\d{2}\s+fin\b|\bS\d{1,2}\s*[-~–—]\s*S\d{1,2}\b)`)
	nonVideoRE  = regexp.MustCompile(`(?i)(?:\bOST\b|\[FLAC\]|\[MP3\]|\[AAC\]|\[ALAC\]|\[Hi-Res\]|原声带|原声集|Soundtrack)`)
	// Noise tags inside brackets that are NOT release groups
	nonGroupWords = map[string]bool{
		"国漫": true, "日漫": true, "新番": true, "剧场版": true, "电影": true, "电视剧": true,
		"国语": true, "粤语": true, "中字": true, "简中": true, "繁中": true, "双语": true,
		"4k": true, "2160p": true, "1080p": true, "720p": true, "hevc": true, "avc": true,
		"hdr": true, "hdr10": true, "dv": true, "gb": true, "big5": true, "chs": true, "cht": true,
	}
	nonGroupTrailing = map[string]bool{
		"dl": true, "rip": true, "hd": true, "10bit": true, "8bit": true, "265": true, "264": true,
		"hevc": true, "avc": true, "aac": true, "ac3": true, "dts": true, "hdr": true, "hdr10": true,
		"web": true, "bluray": true, "remux": true, "x265": true, "x264": true,
	}
	// Strip known noise before fallback dash-number scanning
	stripBeforeDashRE = regexp.MustCompile(`(?i)(?:2160p|1080p|1080i|720p|480p|4k|x26[45]|h\.?26[45]|10bit|8bit|\d{2,3}fps|5\.1|7\.1|2\.0|\[[0-9a-f]{8}\]|\([0-9a-f]{8}\))`)
)

func detectReleaseYear(title string) int {
	// Treat underscores as scene separators rather than part of a word.
	title = strings.ReplaceAll(title, "_", ".")
	if !releaseYearRE.MatchString(title) {
		return 0
	}
	title = yearEpisodeRE.ReplaceAllString(title, " ")
	years := releaseYearRE.FindAllStringIndex(title, -1)
	if len(years) == 0 {
		return 0
	}
	// In "2012.2009.2160p" the first number is the title. Prefer the last
	// year before technical tags; still accept releases prefixed with quality.
	pick := years[0]
	if len(years) > 1 {
		afterFirst := pick[1]
		tag := releaseMediaRE.FindStringIndex(title[afterFirst:])
		for _, loc := range years[1:] {
			if tag != nil && loc[0] >= afterFirst+tag[0] {
				break
			}
			pick = loc
		}
	}
	year, _ := strconv.Atoi(title[pick[0]:pick[1]])
	return year
}

func chineseNumToInt(s string) int {
	digits := map[rune]int{'一': 1, '二': 2, '两': 2, '兩': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	runes := []rune(s)
	if len(runes) == 1 {
		if runes[0] == '十' {
			return 10
		}
		return digits[runes[0]]
	}
	if len(runes) == 2 && runes[0] == '十' {
		return 10 + digits[runes[1]]
	}
	if len(runes) == 2 && runes[1] == '十' {
		return digits[runes[0]] * 10
	}
	if len(runes) == 3 && runes[1] == '十' {
		return digits[runes[0]]*10 + digits[runes[2]]
	}
	return 0
}

func romanToInt(s string) int {
	switch s {
	case "Ⅱ":
		return 2
	case "Ⅲ":
		return 3
	case "Ⅳ":
		return 4
	case "Ⅴ":
		return 5
	case "Ⅵ":
		return 6
	case "Ⅶ":
		return 7
	case "Ⅷ":
		return 8
	case "Ⅸ":
		return 9
	case "Ⅹ":
		return 10
	default:
		return 0
	}
}

func isNoiseGroup(g string) bool {
	low := strings.ToLower(strings.TrimSpace(g))
	if low == "" || nonGroupWords[low] || nonGroupTrailing[low] {
		return true
	}
	for _, bad := range []string{"http", "www.", ".com", ".net", ".org", ".xyz", ".cc", ".tv", ".me", ".cn", "访问", "更多", "抖音", "成人", "2160p", "1080p", "720p", "480p", "webrip", "web-dl"} {
		if strings.Contains(low, bad) {
			return true
		}
	}
	if _, numErr := strconv.Atoi(low); numErr == nil {
		return true
	}
	return false
}

func extractGroup(title string) string {
	t := strings.TrimSpace(title)
	if m := leadingGroupRE.FindStringSubmatch(t); len(m) == 3 {
		g := strings.TrimSpace(m[1])
		if g == "" {
			g = strings.TrimSpace(m[2])
		}
		if !isNoiseGroup(g) {
			return g
		}
	}
	// Strip file extension if present before checking scene trailing -Group
	clean := t
	for _, ext := range []string{".mkv", ".mp4", ".avi", ".ts", ".mov"} {
		if strings.HasSuffix(strings.ToLower(clean), ext) {
			clean = clean[:len(clean)-len(ext)]
			break
		}
	}
	if m := trailingGroupRE.FindStringSubmatch(clean); len(m) == 2 {
		g := strings.TrimSpace(m[1])
		if !isNoiseGroup(g) {
			return g
		}
	}
	return ""
}

func parseSeasonToken(tok string) int {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return 0
	}
	if n, err := strconv.Atoi(tok); err == nil {
		if n > 0 && n <= 50 {
			return n
		}
		return 0
	}
	if n := chineseNumToInt(tok); n > 0 && n <= 50 {
		return n
	}
	return 0
}

// extractSeasonRange parses explicit multi-season pack indicators such as
// "第一季和第二季", "第1-2季", "1-3季", "全二季", "S01-S02", "Season 1-2".
func extractSeasonRange(title string) (int, int) {
	if m := cnSeasonPairRE.FindStringSubmatch(title); len(m) == 3 {
		s1, s2 := parseSeasonToken(m[1]), parseSeasonToken(m[2])
		if s1 > 0 && s2 > s1 && s2 <= 30 {
			return s1, s2
		}
	}
	if m := cnSeasonRangeNumRE.FindStringSubmatch(title); len(m) == 3 {
		s1, s2 := parseSeasonToken(m[1]), parseSeasonToken(m[2])
		if s1 > 0 && s2 > s1 && s2 <= 30 {
			return s1, s2
		}
	}
	if m := cnSeasonRangeZhSepRE.FindStringSubmatch(title); len(m) == 3 {
		s1, s2 := parseSeasonToken(m[1]), parseSeasonToken(m[2])
		if s1 > 0 && s2 > s1 && s2 <= 30 {
			return s1, s2
		}
	}
	if m := cnSeasonAdjacentZhRE.FindStringSubmatch(title); len(m) == 3 {
		s1, s2 := parseSeasonToken(m[1]), parseSeasonToken(m[2])
		if s1 > 0 && s2 == s1+1 {
			return s1, s2
		}
	}
	if m := cnAllSeasonsRE.FindStringSubmatch(title); len(m) == 2 {
		n := parseSeasonToken(m[1])
		if n >= 1 && n <= 30 {
			return 1, n
		}
	}
	if m := cnSeasonsAllSuffixRE.FindStringSubmatch(title); len(m) == 2 {
		n := parseSeasonToken(m[1])
		if n >= 1 && n <= 30 {
			return 1, n
		}
	}
	if m := enSeasonRangeSRE.FindStringSubmatch(title); len(m) == 3 {
		s1, s2 := parseSeasonToken(m[1]), parseSeasonToken(m[2])
		if s1 > 0 && s2 > s1 && s2 <= 30 {
			return s1, s2
		}
	}
	if m := enSeasonRangeWordRE.FindStringSubmatch(title); len(m) == 3 {
		s1, s2 := parseSeasonToken(m[1]), parseSeasonToken(m[2])
		if s1 > 0 && s2 > s1 && s2 <= 30 {
			return s1, s2
		}
	}
	return 0, 0
}

func extractExplicitSeason(title string) int {
	if m := cnSeasonNumRE.FindStringSubmatch(title); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 50 {
			return n
		}
	}
	if m := cnSeasonZhRE.FindStringSubmatch(title); len(m) == 2 {
		if n := chineseNumToInt(m[1]); n > 0 && n <= 50 {
			return n
		}
	}
	if m := enSeasonRE.FindStringSubmatch(title); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 50 {
			return n
		}
	}
	return 0
}

func extractSeason(title string) int {
	if s := extractExplicitSeason(title); s > 0 {
		return s
	}
	if m := romanSeasonRE.FindStringSubmatch(title); len(m) == 2 {
		if n := romanToInt(m[1]); n > 0 {
			return n
		}
	}
	return 0
}

func isPlausibleEpisode(n int) bool {
	if n <= 0 || n > 2000 {
		return false
	}
	// Exclude common release years and video resolutions when scanning bare bracket numbers
	if n >= 1950 && n <= 2099 {
		return false
	}
	if n == 2160 || n == 1080 || n == 720 || n == 480 || n == 265 || n == 264 {
		return false
	}
	return true
}

func formatQualitySummary(q store.Quality) string {
	parts := []string{}
	switch q.Resolution {
	case 2160:
		parts = append(parts, "4K")
	case 1080:
		parts = append(parts, "1080P")
	case 720:
		parts = append(parts, "720P")
	case 480:
		parts = append(parts, "480P")
	}
	if q.HDR != "" {
		parts = append(parts, q.HDR)
	}
	if q.FPS != "" {
		parts = append(parts, q.FPS+"fps")
	}
	if q.Codec != "" {
		parts = append(parts, q.Codec)
	}
	return strings.Join(parts, " ")
}

// ParseRelease parses release group, quality, season/episode numbers, and batch flags from an RSS title.
// When targetSeason > 0, mapped Season is forced to targetSeason (supporting multi-season donghua/anime
// merged into TMDB Season 1) while RawSeason preserves the literal season parsed from the title.
func ParseRelease(title string, targetSeason int, episodeOffset int) ParsedRelease {
	rel := ParsedRelease{
		Group:        extractGroup(title),
		DetectedYear: detectReleaseYear(title),
		Quality:      organize.ParseQuality(title),
	}
	rel.QualityLabel = formatQualitySummary(rel.Quality)
	rel.IsNonVideo = nonVideoRE.MatchString(title)
	rel.IsBatch = batchWordRE.MatchString(title) || rel.IsNonVideo
	seasonRangeStart, seasonRangeEnd := extractSeasonRange(title)

	// 1. Standard SxxExx(-Eyy)
	if m := stdSeasonEpRE.FindStringSubmatch(title); len(m) >= 3 {
		s, _ := strconv.Atoi(m[1])
		e1, _ := strconv.Atoi(m[2])
		e2 := e1
		if len(m) >= 4 && m[3] != "" {
			if parsed, err := strconv.Atoi(m[3]); err == nil && parsed >= e1 {
				e2 = parsed
			}
		}
		rel.Season = s
		rel.Episode = e1
		rel.EpisodeEnd = e2
		rel.HasEpisode = e1 > 0
	}

	// 1b. Rolling folder share: "更新6/10集" / "更至24集" / "更新至第18集" / "更新至第六集" -> range 1..N (batch)
	if !rel.HasEpisode {
		if m := epFractionRE.FindStringSubmatch(title); len(m) >= 2 {
			if e2, err := strconv.Atoi(m[1]); err == nil && e2 > 0 && e2 <= 2000 {
				rel.Episode = 1
				rel.EpisodeEnd = e2
				rel.HasEpisode = true
				rel.IsBatch = true
			}
		}
	}
	if !rel.HasEpisode {
		if m := upToEpRE.FindStringSubmatch(title); len(m) >= 2 {
			e2, err := strconv.Atoi(m[1])
			if err != nil {
				e2 = chineseNumToInt(m[1])
			}
			if e2 > 0 && e2 <= 2000 {
				rel.Episode = 1
				rel.EpisodeEnd = e2
				rel.HasEpisode = true
				rel.IsBatch = true
			}
		}
	}

	// 2. Chinese explicit episode: 第37集 / 第35-36话
	if !rel.HasEpisode {
		if m := cnEpisodeRE.FindStringSubmatch(title); len(m) >= 2 {
			e1, _ := strconv.Atoi(m[1])
			e2 := e1
			if len(m) >= 3 && m[2] != "" {
				if parsed, err := strconv.Atoi(m[2]); err == nil && parsed >= e1 {
					e2 = parsed
				}
			}
			if e1 > 0 && e1 <= 2000 {
				rel.Episode = e1
				rel.EpisodeEnd = e2
				rel.HasEpisode = true
			}
		}
	}

	// 3. EP37 / E37
	if !rel.HasEpisode {
		if m := epPrefixRE.FindStringSubmatch(title); len(m) >= 2 {
			e1, _ := strconv.Atoi(m[1])
			e2 := e1
			if len(m) >= 3 && m[2] != "" {
				if parsed, err := strconv.Atoi(m[2]); err == nil && parsed >= e1 {
					e2 = parsed
				}
			}
			if isPlausibleEpisode(e1) {
				rel.Episode = e1
				rel.EpisodeEnd = e2
				rel.HasEpisode = true
			}
		}
	}

	// 4. Anime/Donghua bracket numbers: [37], [35-36], [09]
	if !rel.HasEpisode {
		all := bracketEpRE.FindAllStringSubmatch(title, -1)
		for _, m := range all {
			e1, _ := strconv.Atoi(m[1])
			if !isPlausibleEpisode(e1) {
				continue
			}
			e2 := e1
			if len(m) >= 3 && m[2] != "" {
				if parsed, err := strconv.Atoi(m[2]); err == nil && parsed >= e1 && isPlausibleEpisode(parsed) {
					e2 = parsed
				}
			}
			rel.Episode = e1
			rel.EpisodeEnd = e2
			rel.HasEpisode = true
			break
		}
	}

	// 5. Anime dash notation: "Show - 10 (1080p)"
	// Skip fallback bare-number heuristics when an explicit multi-season range was detected
	// (e.g. "Tulsa King Season 01-02" or "塔尔萨之王 1-2 季") so season numbers aren't misread as episodes.
	if !rel.HasEpisode && seasonRangeStart == 0 {
		cleaned := stripBeforeDashRE.ReplaceAllString(title, " ")
		if m := dashEpRE.FindStringSubmatch(cleaned); len(m) >= 2 {
			e1, _ := strconv.Atoi(m[1])
			if isPlausibleEpisode(e1) {
				e2 := e1
				if len(m) >= 3 && m[2] != "" {
					if parsed, err := strconv.Atoi(m[2]); err == nil && parsed >= e1 && isPlausibleEpisode(parsed) {
						e2 = parsed
					}
				}
				rel.Episode = e1
				rel.EpisodeEnd = e2
				rel.HasEpisode = true
			}
		}
	}

	// 6. CJK title directly attached to episode number before resolution/ext (e.g. "沧元图105.2160p", "沧元图101-102.2160p")
	if !rel.HasEpisode {
		if m := cjkAttachedRE.FindStringSubmatch(title); len(m) >= 2 {
			e1, _ := strconv.Atoi(m[1])
			if isPlausibleEpisode(e1) {
				e2 := e1
				if len(m) >= 3 && m[2] != "" {
					if parsed, err := strconv.Atoi(m[2]); err == nil && parsed >= e1 && isPlausibleEpisode(parsed) {
						e2 = parsed
					}
				}
				rel.Episode = e1
				rel.EpisodeEnd = e2
				rel.HasEpisode = true
			}
		}
	}

	// 7. Trailing/spaced range (e.g. "小城良方 (2026) 1-18", "小城良方 (2026) 19-20")
	if !rel.HasEpisode && seasonRangeStart == 0 {
		cleaned := stripBeforeDashRE.ReplaceAllString(title, " ")
		if m := spaceEpRangeRE.FindStringSubmatch(cleaned); len(m) >= 3 {
			e1, _ := strconv.Atoi(m[1])
			e2, _ := strconv.Atoi(m[2])
			if isPlausibleEpisode(e1) && isPlausibleEpisode(e2) && e2 > e1 && e2 <= 500 {
				rel.Episode = e1
				rel.EpisodeEnd = e2
				rel.HasEpisode = true
			}
		}
	}

	if rel.HasEpisode {
		if rel.Season == 0 {
			rel.Season = extractSeason(title)
		}
		rel.mapEpisodes(targetSeason, episodeOffset)
	} else {
		// Whole-season / multi-season pack without individual episode numbers
		// (e.g. "塔尔萨之王 第一季和第二季", "权力的游戏 1-8季", "Tulsa.King.S01-S02.2160p", "塔尔萨之王 第4季")
		sStart, sEnd := seasonRangeStart, seasonRangeEnd
		explicitSeason := sStart > 0
		if !explicitSeason {
			if s := extractExplicitSeason(title); s > 0 {
				sStart, sEnd = s, s
				explicitSeason = true
			}
		}
		if explicitSeason {
			rel.RawSeason = sStart
			rel.Season = sStart
			rel.SeasonEnd = sEnd
			if !rel.IsNonVideo {
				rel.IsSeasonPack = true
				rel.IsBatch = true
				if rel.SeasonEnd > rel.Season {
					rel.EpisodeLabel = fmt.Sprintf("S%02d-S%02d 全季", rel.Season, rel.SeasonEnd)
				} else {
					rel.EpisodeLabel = fmt.Sprintf("S%02d 全季", rel.Season)
				}
			} else if targetSeason > 0 {
				rel.Season = targetSeason
			}
		} else if s := extractSeason(title); s > 0 {
			// Fallback for Roman numeral sequels without explicit 季/Season/Sxx
			rel.RawSeason = s
			rel.Season = s
			if targetSeason > 0 {
				rel.Season = targetSeason
			}
		}
	}

	return rel
}

func episodeRangeLabel(season, start, end int) string {
	if end > start {
		return fmt.Sprintf("S%02dE%02d-E%02d", season, start, end)
	}
	return fmt.Sprintf("S%02dE%02d", season, start)
}

// Apply identical raw/target numbering to title and subtitle episode ranges.
func (rel *ParsedRelease) mapEpisodes(targetSeason, episodeOffset int) {
	rel.RawSeason = max(1, rel.Season)
	rel.RawEpisode, rel.RawEpisodeEnd = rel.Episode, rel.EpisodeEnd
	rel.RawEpisodeLabel = episodeRangeLabel(rel.RawSeason, rel.RawEpisode, rel.RawEpisodeEnd)
	rel.Season = rel.RawSeason
	if targetSeason > 0 {
		rel.Season = targetSeason
	}
	if episodeOffset != 0 && rel.Episode+episodeOffset > 0 {
		rel.Episode += episodeOffset
		rel.EpisodeEnd += episodeOffset
	}
	rel.Mapped = rel.Season != rel.RawSeason || rel.Episode != rel.RawEpisode
	// Keep weekly drops of two to four episodes distinct from batch packs.
	rel.IsBatch = rel.IsBatch || rel.EpisodeEnd-rel.Episode >= 4
	rel.EpisodeLabel = episodeRangeLabel(rel.Season, rel.Episode, rel.EpisodeEnd)
}

func enrichParsedFromSubtitle(rel *ParsedRelease, subtitle string, targetSeason, episodeOffset int) {
	if rel == nil || rel.HasEpisode || rel.IsNonVideo || subtitle == "" {
		return
	}
	// Only explicit episode markers count. Never run the general release
	// parser over a synopsis, which may contain dates and unrelated numbers.
	season := rel.RawSeason
	if season <= 0 {
		season = extractExplicitSeason(subtitle)
	}
	var start, end int
	if m := subtitleRangeRE.FindStringSubmatch(subtitle); m != nil {
		start, _ = strconv.Atoi(m[1])
		end, _ = strconv.Atoi(m[2])
	} else if m := subtitleEPRangeRE.FindStringSubmatch(subtitle); m != nil {
		start, _ = strconv.Atoi(m[1])
		end, _ = strconv.Atoi(m[2])
	} else if m := subtitleProgressRE.FindStringSubmatch(subtitle); m != nil {
		n, _ := strconv.Atoi(m[1])
		if m[2] != "" || isPlausibleEpisode(n) {
			start, end = 1, n
		}
	} else if m := subtitleFullRE.FindStringSubmatch(subtitle); m != nil &&
		!strings.Contains(subtitle, "更至") && !strings.Contains(subtitle, "更新至") {
		n, _ := strconv.Atoi(m[1])
		if n > 0 && n <= 2000 {
			rel.EpisodeCount = n
			if !rel.IsSeasonPack {
				if season == 0 {
					season = max(1, targetSeason)
				}
				rel.RawSeason, rel.Season, rel.SeasonEnd = season, season, season
				rel.IsSeasonPack, rel.IsBatch = true, true
				rel.EpisodeLabel = fmt.Sprintf("S%02d 全季", season)
			}
		}
		return
	}
	if start <= 0 || end < start || end > 2000 {
		return
	}
	rel.IsSeasonPack, rel.IsBatch, rel.HasEpisode = false, false, true
	rel.SeasonEnd, rel.EpisodeCount = 0, 0
	rel.Season, rel.Episode, rel.EpisodeEnd = season, start, end
	rel.mapEpisodes(targetSeason, episodeOffset)
}
