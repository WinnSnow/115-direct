package rsssub

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// The catalog selection is stable even when the user edits the feed query.
// Raw searches and subscription checks do not supply MediaTitle.
type workMatcher struct {
	kind   string
	tmdbID int64
	imdbID int64
	names  []string
}

func newWorkMatcher(req SearchRequest, spec *FilterSpec, meta searchTMDBMeta) *workMatcher {
	if strings.TrimSpace(req.MediaTitle) == "" {
		return nil
	}
	m := &workMatcher{kind: spec.TMDBKind, tmdbID: spec.TMDBID, imdbID: imdbNumber(meta.imdbID)}
	add := func(title string) {
		if key := workTitleKey(title); key != "" && !containsStr(m.names, key) {
			m.names = append(m.names, key)
		}
	}
	add(req.MediaTitle)
	add(meta.originalTitle)
	if meta.details != nil {
		add(meta.details.Title)
		for _, title := range meta.details.SearchTitles {
			add(title)
		}
	}
	for _, title := range req.MediaAliases[:min(20, len(req.MediaAliases))] {
		add(title)
	}
	return m
}

func imdbNumber(s string) int64 {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "tt")
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// Higher values win when several sources describe the same hash. A conflicting
// identifier must not be hidden by a title-only repost.
type workMatch uint8

const (
	workUnchecked workMatch = iota
	workUnconfirmed
	workByTitle
	workByID
	workConflict
)

func (w workMatch) reason() string {
	switch w {
	case workConflict:
		return "作品编号或类型与所选作品不符"
	case workUnconfirmed:
		return "片名与所选作品不符"
	}
	return ""
}

func (m *workMatcher) match(raw *RawFeedItem) workMatch {
	if m == nil {
		return workUnchecked
	}
	verified := false
	if m.tmdbID > 0 {
		// Movie and TV numbers occupy different namespaces. A bare Torznab
		// number can disprove a match, but cannot identify a work on its own.
		if raw.torznabTMDBID > 0 && raw.torznabTMDBID != m.tmdbID {
			return workConflict
		}
		if raw.TMDBHintID > 0 {
			if raw.TMDBHintID != m.tmdbID || (raw.TMDBHintKind != "" && raw.TMDBHintKind != m.kind) {
				return workConflict
			}
			verified = raw.TMDBHintKind != ""
		}
	}
	if raw.imdbID > 0 && m.imdbID > 0 {
		if raw.imdbID != m.imdbID {
			return workConflict
		}
		verified = true
	}
	if verified {
		return workByID
	}
	if !raw.noTitle && m.matchesTitle(raw.Title) {
		return workByTitle
	}
	// A PT indexer may put the localized release name in the subtitle.
	// Do not search free text for a substring or let it override a local title.
	if raw.Subtitle != "" && !strings.ContainsFunc(raw.Title, isHan) &&
		strings.ContainsFunc(raw.Subtitle, isHan) && m.matchesTitle(raw.Subtitle) {
		return workByTitle
	}
	return workUnconfirmed
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }

func workTitleKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, norm.NFKC.String(s))
}

var (
	// Only skip labels at the beginning, never arbitrary words before the title.
	workLabelRE = regexp.MustCompile(`^(?:\[[^\]]{1,60}\]|【[^】]{1,60}】|(?:19|20)\d{2}年?|(?:国产|韩|韓|日|美|英|港|台|泰|网|网络)(?:剧|劇)|电视剧|电影|剧集|译名[:：])\s*`)
	// What may immediately follow the full title after folding punctuation.
	workSuffixRE = regexp.MustCompile(`^(?:(?:19|20)\d{2}|(?:s(?:eason)?|e(?:p(?:isode)?)?)\d+|第[一二两三四五六七八九十百零〇\d]+[季集话話部期]|全\d+[集季话話期]|全集|全季|合集|完结|更新至?|更至|连载|(?:国|粤|韩|日|英)语|中字|中文字幕|简繁|双语|杜比|高清|蓝光|\d{3,4}[pi]|[48]k|uhd|bluray|webdl|webrip|hdtv|remux|hdr|hevc|[hx]26[45])`)
)

func (m *workMatcher) releaseTail(tail string) bool {
	if tail == "" || workSuffixRE.MatchString(tail) {
		return true
	}
	// TV releases often attach a season number directly: 信号2 (2026).
	if m.kind == "tv" {
		for n := 0; n < min(2, len(tail)) && tail[n] >= '0' && tail[n] <= '9'; n++ {
			if rest := tail[n+1:]; rest == "" || workSuffixRE.MatchString(rest) {
				return true
			}
		}
	}
	return false
}

func (m *workMatcher) matchesTitle(text string) bool {
	// CleanMediaTitle joins the heading and a second line (often the plot)
	// with this separator. Keep the full display text, match only the heading.
	head, _, _ := strings.Cut(text, " · ")
	head, _, _ = strings.Cut(head, "\n")
	head = noteNamePrefixRE.ReplaceAllString(strings.TrimSpace(head), "")
	for labels := 0; labels <= 5 && head != ""; labels++ {
		key := workTitleKey(head)
		for _, name := range m.names {
			tail, ok := strings.CutPrefix(key, name)
			if !ok {
				continue
			}
			if m.releaseTail(tail) {
				return true
			}
			// Bilingual releases, e.g. 信号.Signal.S02E01.
			for _, alias := range m.names {
				if rest, ok := strings.CutPrefix(tail, alias); ok && m.releaseTail(rest) {
					return true
				}
			}
		}
		prefix := workLabelRE.FindString(head)
		if prefix == "" {
			break
		}
		head = strings.TrimSpace(head[len(prefix):])
	}
	return false
}
