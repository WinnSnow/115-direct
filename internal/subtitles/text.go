// Package subtitles synchronizes text sidecars beside published STRM files.
package subtitles

import (
	"bytes"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	unicodeenc "golang.org/x/text/encoding/unicode"
)

const maxBytes = 8 << 20

var (
	cueRE      = regexp.MustCompile(`(?m)^\s*(?:\d{1,3}:)?\d{2}:\d{2}[.,]\d{1,3}\s*-->\s*(?:\d{1,3}:)?\d{2}:\d{2}[.,]\d{1,3}`)
	dialogueRE = regexp.MustCompile(`(?im)^dialogue:\s*[^,]*,\s*\d+:\d\d:\d\d[.]\d+`)
	stylingRE  = regexp.MustCompile(`\{[^}]*\}|<[^>]*>`)
	wordRE     = regexp.MustCompile(`[A-Za-z]{2,}`)
)

// Never publish a lossy conversion, a login page or a mislabeled binary.
func decode(raw []byte, name string) (string, string, error) {
	if len(raw) == 0 || len(raw) > maxBytes {
		return "", "", errors.New("字幕内容为空或超过 8 MiB")
	}
	var text, enc string
	switch {
	case bytes.HasPrefix(raw, []byte{0xff, 0xfe}) || bytes.HasPrefix(raw, []byte{0xfe, 0xff}):
		enc = "UTF-16LE"
		if raw[0] == 0xfe {
			enc = "UTF-16BE"
		}
		v, err := unicodeenc.UTF16(unicodeenc.LittleEndian, unicodeenc.ExpectBOM).NewDecoder().Bytes(raw)
		if err == nil {
			text = string(v)
		}
	case utf8.Valid(raw):
		text, enc = strings.TrimPrefix(string(raw), "\ufeff"), "UTF-8"
	default:
		type codec struct {
			name string
			enc  encoding.Encoding
		}
		choices := []codec{{"GB18030", simplifiedchinese.GB18030}, {"Big5", traditionalchinese.Big5}}
		if traditionalHint(name) {
			choices[0], choices[1] = choices[1], choices[0]
		}
		for _, choice := range choices {
			v, err := choice.enc.NewDecoder().Bytes(raw)
			if err != nil || bytes.Contains(v, []byte("\ufffd")) {
				continue
			}
			round, err := choice.enc.NewEncoder().Bytes(v)
			if err == nil && bytes.Equal(round, raw) {
				text, enc = string(v), choice.name
				break
			}
		}
	}
	if text == "" || strings.ContainsAny(text, "\x00\ufffd") {
		return "", "", errors.New("字幕编码无法可靠识别，已跳过")
	}
	head := strings.ToLower(strings.TrimSpace(text[:min(len(text), 512)]))
	valid := false
	switch strings.ToLower(filepath.Ext(name)) {
	case ".srt":
		valid = cueRE.MatchString(text)
	case ".vtt":
		valid = strings.HasPrefix(head, "webvtt") && cueRE.MatchString(text)
	case ".ssa", ".ass":
		valid = dialogueRE.MatchString(text)
	}
	if !valid || strings.HasPrefix(head, "<html") || strings.HasPrefix(head, "<!doctype") {
		return "", "", errors.New("未找到有效的字幕时间轴")
	}
	return text, enc, nil
}

func traditionalHint(s string) bool {
	s = strings.ToLower(s)
	for _, v := range []string{"繁", "cht", "hant", "big5", "zh-tw", "zh_tw", "tweng"} {
		if strings.Contains(s, v) {
			return true
		}
	}
	return false
}

// Count dialogue only. ASS styles, font declarations and timestamps are not English subtitles.
func identify(text, name string, detect bool) (string, string) {
	lower := strings.ToLower(name)
	label, lang := fromName(lower)
	var hans, hant, han, latin, kana, hangul int
	if detect {
		ass := strings.HasSuffix(lower, ".ass") || strings.HasSuffix(lower, ".ssa")
		for _, line := range strings.Split(text[:min(len(text), 512<<10)], "\n") {
			if ass {
				if len(line) < 9 || !strings.EqualFold(line[:9], "Dialogue:") {
					continue
				}
				f := strings.SplitN(line, ",", 10)
				if len(f) != 10 {
					continue
				}
				line = f[9]
			} else if strings.Contains(line, "-->") || strings.HasPrefix(line, "WEBVTT") {
				continue
			}
			line = stylingRE.ReplaceAllString(line, " ")
			line = strings.ReplaceAll(line, "\\N", " ")
			latin += len(wordRE.FindAllStringIndex(line, -1))
			for _, ch := range line {
				switch {
				case unicode.Is(unicode.Hiragana, ch) || unicode.Is(unicode.Katakana, ch):
					kana++
				case unicode.Is(unicode.Hangul, ch):
					hangul++
				case unicode.Is(unicode.Han, ch):
					han++
					if strings.ContainsRune("这会还为们见来对说爱从车让开没给样过点应该个时听谢问东西体门里后国发头带边简书话认气好么万别", ch) {
						hans++
					}
					if strings.ContainsRune("這會還為們見來對說愛從車讓開沒給樣過點應該個時聽謝問東體門裡後國發頭帶邊簡書話認氣麼萬別", ch) {
						hant++
					}
				}
			}
		}
	}
	switch {
	case kana > 0 && (han == 0 || kana*3 >= han):
		return "日语", "ja"
	case hangul > 0 && (han == 0 || hangul*3 >= han):
		return "韩语", "ko"
	case han > 0:
		trad := hant > hans || (hans == hant && traditionalHint(lower))
		bi := latin >= 2 && latin*12 >= han
		if trad && bi {
			return "繁英", "zh"
		}
		if bi {
			return "简英", "zh"
		}
		if trad {
			return "繁体", "zh"
		}
		return "简体", "zh"
	case lang != "und":
		return label, lang
	case latin > 0:
		return "英语", "en"
	}
	return "字幕", "und"
}

func fromName(lower string) (string, string) {
	tokens := strings.FieldsFunc(stem(lower), func(r rune) bool { return !unicode.IsLetter(r) })
	for i := len(tokens) - 1; i >= 0; i-- {
		switch tokens[i] {
		case "tweng", "chteng", "繁英", "繁体双语":
			return "繁英", "zh"
		case "cneng", "zheng", "chseng", "简英", "簡英", "中英", "英中", "简体双语", "双语", "雙語":
			return "简英", "zh"
		case "cht", "hant", "hk", "tw", "繁体", "繁體", "繁中", "繁體中文":
			return "繁体", "zh"
		case "chs", "zh", "hans", "cn", "chi", "zho", "chinese", "简体", "簡體", "简中", "簡中", "简体中文", "中文":
			return "简体", "zh"
		case "eng", "en", "english", "英文":
			return "英语", "en"
		case "ja", "jpn", "jp":
			return "日语", "ja"
		case "ko", "kor":
			return "韩语", "ko"
		case "fr", "fre", "fra":
			return "法语", "fr"
		case "es", "spa":
			return "西班牙语", "es"
		case "de", "ger", "deu":
			return "德语", "de"
		case "it", "ita":
			return "意大利语", "it"
		case "pt", "por":
			return "葡萄牙语", "pt"
		case "ru", "rus":
			return "俄语", "ru"
		case "ar", "ara":
			return "阿拉伯语", "ar"
		case "th", "tha":
			return "泰语", "th"
		case "vi", "vie":
			return "越南语", "vi"
		case "id", "ind":
			return "印尼语", "id"
		case "sdh", "forced", "default", "cc", "sub":
			continue
		default:
			return "字幕", "und"
		}
	}
	return "字幕", "und"
}
