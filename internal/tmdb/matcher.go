package tmdb

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const MinAutoMatchScore = 85

var (
	yearPattern    = regexp.MustCompile(`(?:^|[^0-9])((?:19|20)\d{2})(?:[^0-9]|$)`)
	episodePattern = regexp.MustCompile(`(?i)(?:S(\d{1,2})[ ._-]*E\d{1,3}(?:[-~]E?\d{1,3})?|Season[ ._-]*(\d{1,2})|第\s*(\d{1,2}|[一二两兩三四五六七八九十]{1,3})\s*季|第\s*\d+\s*集)`)
	// A bare season marker is common in complete season releases, e.g.
	// "HeXi.Corridor.S01.2015". It must be treated as structure rather than
	// part of the title, while the boundary prevents matching the S01 prefix
	// inside S01E01.
	seasonOnlyPattern = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9])S(\d{1,2})(?:[^A-Za-z0-9]|$)`)
	// Match release metadata by shape instead of enumerating every spelling.
	// For example, [hx][ ._-]*\d{3,4} covers H264, H.264, H-264,
	// H265, H.265, X264 and future H/X codec revisions without adding
	// one literal for each variant.
	releaseTokens   = regexp.MustCompile(`(?i)\b(?:\d{3,4}p|[1-8]k|uhd|bluray|blu[ ._-]?ray|web[ ._-]?dl|webrip|hdtv|remux|[hx][ ._-]*\d{3,4}|hevc|avc|av\d+|vp\d+|vvc|hdr\d*|dolby[ ._-]?vision|dv|dts|e?ac3|ddp|aac|atmos|truehd|flac|opus|mp3|proper|repack|10bit|8bit)\b`)
	audioChannels   = regexp.MustCompile(`(?i)\b\d+\.\d+\b`)
	mediaExtension  = regexp.MustCompile(`(?i)\.(?:mkv|mp4|avi|mov|wmv|ts|m2ts|webm|strm)$`)
	titleSeparators = regexp.MustCompile(`[\[\](){}._-]+`)
	tmdbIDPattern   = regexp.MustCompile(`(?i)(?:[\[{(]\s*)?tmdb(?:id)?\s*(?:=|:|-)\s*(\d+)(?:\s*[\]})])?`)
	bracketGroup    = regexp.MustCompile(`[\[【(（{][^\]】)）}]{1,120}[\]】)）}]`)
	// Go's regexp engine does not support look-around. The pattern consumes the
	// domain itself; punctuation is normalized after this pass.
	domainPattern    = regexp.MustCompile(`(?i)(?:https?://|www\.)[^\s\[\]【】()（）{}<>]+|(?:^|[\s._\-\[\]【】()（）{}])[a-z][a-z-]*(?:\.[a-z][a-z0-9-]*)*\.(?:com|net|org|cc|cn|tv|vip|top|me|io)(?:$|[\s\[\]【】()（）{}<>])`)
	adKeywordPattern = regexp.MustCompile(`(?i)(?:高码|低码|全\s*\d+\s*集|国语|国語|中字|中文字幕|配音|字幕|无水印|完整版|合集|收藏版|发布页|交流群|字幕组|压制组|免费|下载|影视|资源|网站|网盘|发布|官网|网)`)
	// Complete-series labels are structural metadata rather than title text.
	// Other release labels are identified by shape in isMetadataGroup and
	// looksLikeReleaseToken, so a new edition name does not require a code edit.
	seriesNoisePattern = regexp.MustCompile(`(?i)(?:全\s*\d+\s*集|全集|全剧|完结篇|完结)`)
	tvLabelPattern     = regexp.MustCompile(`(?:^|[\s._\-\[【(（])(?:电视剧|電視劇|国产剧|國產劇|美剧|美劇|韩剧|韓劇|日剧|日劇)(?:$|[\s._\-\]】)）])`)
)

type Hint struct {
	Title    string `json:"title"`
	Year     int    `json:"year,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Season   int    `json:"season,omitempty"`
	TMDBID   int64  `json:"tmdb_id,omitempty"`
	Original string `json:"original,omitempty"`
	Cleaned  string `json:"cleaned,omitempty"`
}

// SeasonNumber only accepts explicit season markers, never a numeric sequel
// suffix. The bool distinguishes a real S00 from an unspecified season.
func SeasonNumber(value string) (int, bool) {
	for _, match := range episodePattern.FindAllStringSubmatch(value, -1) {
		for _, number := range match[1:] {
			if number == "" {
				continue
			}
			if n, err := strconv.Atoi(number); err == nil {
				return n, true
			}
			// Chinese numerals for seasons 1–99 (四, 十, 十四, 二十三).
			digit := func(s string) int {
				if s == "两" || s == "兩" {
					return 2
				}
				for i, r := range []rune("一二三四五六七八九") {
					if s == string(r) {
						return i + 1
					}
				}
				return 0
			}
			left, right, tens := strings.Cut(number, "十")
			if !tens {
				n := digit(left)
				return n, n > 0
			}
			t, u := digit(left), digit(right)
			if left == "" {
				t = 1
			}
			return t*10 + u, t > 0 && (right == "" || u > 0)
		}
	}
	if m := seasonOnlyPattern.FindStringSubmatch(value); m != nil {
		n, _ := strconv.Atoi(m[2])
		return n, true
	}
	return 0, false
}

func ExtractHint(values ...string) Hint {
	joined := strings.Join(values, " ")
	hint := Hint{}
	if match := yearPattern.FindStringSubmatch(joined); len(match) == 2 {
		hint.Year, _ = strconv.Atoi(match[1])
	}
	if episodePattern.MatchString(joined) || seasonOnlyPattern.MatchString(joined) || seriesNoisePattern.MatchString(joined) || tvLabelPattern.MatchString(joined) {
		hint.Kind = "tv"
		hint.Season, _ = SeasonNumber(joined)
	}
	if match := tmdbIDPattern.FindStringSubmatch(joined); len(match) == 2 {
		hint.TMDBID, _ = strconv.ParseInt(match[1], 10, 64)
	}
	if len(values) == 0 {
		return hint
	}
	hint.Original = strings.TrimSpace(values[0])
	clean := mediaExtension.ReplaceAllString(values[0], " ")
	clean = tvLabelPattern.ReplaceAllString(clean, " ")
	clean = stripFilenameNoise(clean)
	clean = seriesNoisePattern.ReplaceAllString(clean, " ")
	clean = trimMetadataSuffix(clean)
	clean = releaseTokens.ReplaceAllString(clean, " ")
	clean = audioChannels.ReplaceAllString(clean, " ")
	clean = episodePattern.ReplaceAllString(clean, " ")
	clean = seasonOnlyPattern.ReplaceAllString(clean, "$1 ")
	clean = tmdbIDPattern.ReplaceAllString(clean, " ")
	clean = yearPattern.ReplaceAllString(clean, " ")
	clean = strings.TrimSpace(titleSeparators.ReplaceAllString(clean, " "))
	clean = strings.Join(strings.Fields(clean), " ")
	clean = stripGenericReleaseSuffix(clean)
	hint.Cleaned = clean
	hint.Title = simplifyBilingualTitle(clean)
	return hint
}

// stripFilenameNoise removes transport and release noise before matching. A
// bracketed segment is removed only when it contains a known metadata/ad
// marker, so title brackets such as "[一]" remain valid title text.
func stripFilenameNoise(value string) string {
	value = domainPattern.ReplaceAllString(value, " ")
	value = bracketGroup.ReplaceAllStringFunc(value, func(segment string) string {
		if isMetadataGroup(segment) {
			return " "
		}
		return segment
	})
	return value
}

// isMetadataGroup recognizes release metadata by structure. This is the
// fallback for previously unseen labels such as mixed Han/uppercase edition
// names; the cleaner does not need a growing list of vendor keywords.
func isMetadataGroup(segment string) bool {
	inner := strings.TrimSpace(strings.Trim(segment, "[]【】()（）{}"))
	if inner == "" {
		return true
	}
	if adKeywordPattern.MatchString(inner) || seriesNoisePattern.MatchString(inner) || releaseTokens.MatchString(inner) || yearPattern.MatchString(inner) || episodePattern.MatchString(inner) || seasonOnlyPattern.MatchString(inner) || tmdbIDPattern.MatchString(inner) {
		return true
	}
	if strings.ContainsAny(inner, "+=&|") && (containsLatin(inner) || containsDigit(inner)) {
		return true
	}
	if endsWithReleaseMarker(inner) {
		return true
	}
	latin, upper, digits := 0, 0, 0
	for _, r := range inner {
		switch {
		case r >= 'A' && r <= 'Z':
			latin++
			upper++
		case r >= 'a' && r <= 'z':
			latin++
		case r >= '0' && r <= '9':
			digits++
		}
	}
	// Mixed Han/uppercase labels and all-uppercase release labels are common
	// sources of false TMDB queries. Short title qualifiers such as [一] do not
	// meet these thresholds and remain part of the title.
	if latin >= 3 && upper+digits >= 3 && (containsHan(inner) || upper == latin) {
		return true
	}
	return digits >= 2 && (containsHan(inner) || latin >= 2)
}

func stripGenericReleaseSuffix(value string) string {
	fields := strings.Fields(value)
	if len(fields) < 2 || !containsHan(fields[0]) {
		return value
	}
	for i := 1; i < len(fields); i++ {
		if looksLikeReleaseToken(fields[i]) {
			start := i
			// Edition labels are sometimes split by spaces (for example
			// "臻彩 MAXPLUS"). Remove the short Han prefix together with the
			// release-shaped token while preserving a real multi-word title.
			if i > 1 && isShortHanToken(fields[i-1]) {
				start = i - 1
			}
			return strings.Join(fields[:start], " ")
		}
	}
	return value
}

func isShortHanToken(value string) bool {
	if containsLatin(value) || containsDigit(value) {
		return false
	}
	runes := []rune(strings.TrimSpace(value))
	return len(runes) > 0 && len(runes) <= 4 && containsHan(value)
}

func looksLikeReleaseToken(value string) bool {
	value = strings.Trim(value, "[]【】()（）{}.,_-+")
	if value == "" || adKeywordPattern.MatchString(value) || seriesNoisePattern.MatchString(value) || releaseTokens.MatchString(value) || domainPattern.MatchString(value) || endsWithReleaseMarker(value) {
		return true
	}
	latin, upper, digits := 0, 0, 0
	for _, r := range value {
		switch {
		case r >= 'A' && r <= 'Z':
			latin++
			upper++
		case r >= 'a' && r <= 'z':
			latin++
		case r >= '0' && r <= '9':
			digits++
		}
	}
	if strings.ContainsAny(value, "+=&|") {
		return true
	}
	return latin >= 3 && upper+digits >= 3 && (upper >= latin/2 || digits > 0)
}

func containsDigit(value string) bool {
	for _, r := range value {
		if r >= '0' && r <= '9' {
			return true
		}
	}
	return false
}

func endsWithReleaseMarker(value string) bool {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) < 2 || !containsHan(value) {
		return false
	}
	return strings.ContainsRune("版集季码源组清配字剧", runes[len(runes)-1])
}

// Many Chinese releases contain both the localized title and a transliterated
// alias before the season marker. When the title starts with Han characters and
// a later token contains Latin letters, the localized portion is the safer
// TMDB query (for example "河西走廊 HeXi Corridor" -> "河西走廊"). Numeric
// tokens between the localized title and alias belong to the title, so
// "流浪地球 2 The Wandering Earth" remains "流浪地球 2".
func simplifyBilingualTitle(value string) string {
	parts := strings.Fields(value)
	if len(parts) < 2 || !containsHan(parts[0]) {
		return value
	}
	firstLatin := -1
	for i, part := range parts[1:] {
		if !asciiTitleToken(part) {
			return value
		}
		if containsLatin(part) {
			firstLatin = i + 1
			break
		}
	}
	if firstLatin < 0 {
		return value
	}
	return strings.Join(parts[:firstLatin], " ")
}

func containsHan(value string) bool {
	for _, r := range value {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func asciiTitleToken(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func containsLatin(value string) bool {
	for _, r := range value {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
			return true
		}
	}
	return false
}

// trimMetadataSuffix keeps the title portion before the first structural
// release marker. This prevents an unknown future codec or release tag after
// the year/episode from affecting the TMDB query; known token patterns remain
// as a fallback for names without a year or episode marker.
func trimMetadataSuffix(value string) string {
	cut := len(value)
	for _, pattern := range []*regexp.Regexp{yearPattern, episodePattern, seasonOnlyPattern, tmdbIDPattern} {
		for _, index := range pattern.FindAllStringSubmatchIndex(value, -1) {
			start := index[0]
			if pattern == seasonOnlyPattern {
				// The left boundary can be the final Han character in 人生一串S04.
				start = index[3]
			}
			if start > 0 && start < cut {
				cut = start
			}
		}
	}
	if cut == len(value) {
		if index := releaseTokens.FindStringIndex(value); index != nil && index[0] > 0 {
			cut = index[0]
		}
	}
	return value[:cut]
}

// A multi-search result has the series premiere year, not the release year
// of S02+. Look up at most one series and only for an exact, unambiguous
// title. Missing metadata must leave the original candidates available.
func (c *Client) RankSearch(ctx context.Context, hint Hint, candidates []Candidate) ([]Candidate, *Details) {
	var details *Details
	if hint.Kind == "tv" && hint.Season > 1 && hint.Year > 0 {
		title := normalize(hint.Title)
		var exact *Candidate
		for i := range candidates {
			item := &candidates[i]
			if item.Kind != "tv" || title == "" || (normalize(item.Title) != title && normalize(item.OriginalTitle) != title) {
				continue
			}
			if exact != nil {
				return Rank(hint, candidates), nil
			}
			exact = item
		}
		if exact != nil && exact.Year < hint.Year {
			// Don't rely on a month-old series listing when a new season airs.
			details, _ = c.DetailsFresh(ctx, "tv", exact.ID, 6*time.Hour)
		}
	}
	return RankWithDetails(hint, candidates, details), details
}

func Rank(hint Hint, candidates []Candidate) []Candidate {
	return RankWithDetails(hint, candidates, nil)
}

// RankMovieRelease uses the localized directory and the independently named
// video in a single-movie folder. Only an exact original title, or matching
// bilingual subtitles with the same release year, can add title evidence.
func RankMovieRelease(hint, video Hint, candidates []Candidate) []Candidate {
	return rankCandidates(hint, candidates, nil, video)
}

func RankWithDetails(hint Hint, candidates []Candidate, details *Details) []Candidate {
	return rankCandidates(hint, candidates, details, Hint{})
}

func rankCandidates(hint Hint, candidates []Candidate, details *Details, video Hint) []Candidate {
	for i := range candidates {
		titleScore := math.Max(similarity(normalize(hint.Title), normalize(candidates[i].Title)), similarity(normalize(hint.Title), normalize(candidates[i].OriginalTitle))) * 55
		titleReason := "片名相似"
		c := candidates[i]
		if hint.Kind == "movie" && c.Kind == "movie" && hint.Year > 0 && hint.Year == video.Year && video.Year == c.Year &&
			titleScore < 55 && video.Title != "" && c.OriginalTitle != "" {
			switch {
			case normalize(video.Title) == normalize(c.OriginalTitle):
				titleScore, titleReason = 55, "文件名与原片名一致"
			case titleScore < 50 && containsHan(hint.Title) && containsLatin(c.OriginalTitle) &&
				strings.HasSuffix(strings.ReplaceAll(c.Title, "：", ":"), ":"+hint.Title) &&
				strings.HasSuffix(strings.ToLower(video.Title), " "+strings.ToLower(c.OriginalTitle)):
				// Either language may include a franchise prefix omitted by
				// the other. Do not accept a suffix in just one language.
				titleScore, titleReason = 50, "中英文副标题均一致"
			}
		}
		yearScore := 0.0
		if hint.Year != 0 && candidates[i].Year == hint.Year {
			yearScore = 25
		} else if hint.Year != 0 && abs(hint.Year-candidates[i].Year) == 1 {
			yearScore = 12
		}
		yearReason := fmt.Sprintf("年份 %d→%d %.0f/25", hint.Year, candidates[i].Year, yearScore)
		if hint.Kind == "tv" && hint.Season > 1 && titleScore == 55 && candidates[i].Kind == "tv" && hint.Year > candidates[i].Year &&
			details != nil && details.Kind == "tv" && details.ID == candidates[i].ID {
			for _, season := range details.Seasons {
				if season.Number == hint.Season && parseYear(season.Date) == hint.Year {
					yearScore = 25
					yearReason = fmt.Sprintf("第 %d 季首播 %s 与文件年份 %d 一致 25/25（全剧首播 %d）", hint.Season, season.Date, hint.Year, candidates[i].Year)
					break
				}
			}
		}
		kindScore := 0.0
		if hint.Kind != "" && candidates[i].Kind == hint.Kind {
			kindScore = 15
		} else if hint.Kind != "" && candidates[i].Kind != hint.Kind {
			kindScore = 0
		}
		consistency := 5.0
		available := 60.0
		if hint.Year != 0 {
			available += 25
		}
		if hint.Kind != "" {
			available += 15
		}
		candidates[i].Score = math.Round((titleScore+yearScore+kindScore+consistency)/available*1000) / 10
		// A known type conflict must never pass simply because title/year match.
		if hint.Kind != "" && candidates[i].Kind != hint.Kind {
			candidates[i].Score = 0
		}
		candidates[i].Reasons = []string{fmt.Sprintf("%s %.1f/55", titleReason, titleScore), yearReason, fmt.Sprintf("类型 %s→%s %.0f/15", hint.Kind, candidates[i].Kind, kindScore), "基础一致性 5/5"}
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].Score > candidates[j].Score })
	return candidates
}

func AutoMatch(candidates []Candidate) (Candidate, bool) {
	if len(candidates) == 0 || candidates[0].Score < MinAutoMatchScore {
		return Candidate{}, false
	}
	if len(candidates) > 1 && candidates[0].Score-candidates[1].Score < 10 {
		return Candidate{}, false
	}
	return candidates[0], true
}

func normalize(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func similarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	ar, br := []rune(a), []rune(b)
	row := make([]int, len(br)+1)
	for j := range row {
		row[j] = j
	}
	for i, ca := range ar {
		prev := row[0]
		row[0] = i + 1
		for j, cb := range br {
			old := row[j+1]
			cost := 1
			if ca == cb {
				cost = 0
			}
			row[j+1] = min(row[j+1]+1, row[j]+1, prev+cost)
			prev = old
		}
	}
	distance := row[len(br)]
	return 1 - float64(distance)/float64(max(len(ar), len(br)))
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
