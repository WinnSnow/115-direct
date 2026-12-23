// Package notice formats generated messages shared by proactive alerts and direct replies.
package notice

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Text leaves user-supplied push messages untouched. Generated WeCom text may be
// at most 2048 bytes, including the heading and multi-byte punctuation.
func Text(title, body string) string {
	s := "【115 Direct · " + Line(title) + "】"
	if body = strings.TrimSpace(body); body != "" {
		s += "\n" + body
	}
	const maxBytes = 2048
	if len(s) <= maxBytes {
		return s
	}
	end := maxBytes - len("…")
	for !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + "…"
}

var privateText = regexp.MustCompile(`(?i)(?:https?://|magnet:|ed2k:|(?:passkey|password|token|cookie|secret|authkey)\s*[:=]|\b(?:jackett_apikey|api_?key|rsskey|uid|sign|path)\s*=|提取码[：:]?)\S*.*|^[a-f0-9]{32,}$`)

// Line bounds external display fields and keeps links and credentials out of alerts.
func Line(value string) string {
	value = privateText.ReplaceAllString(strings.Join(strings.Fields(value), " "), "")
	r := []rune(strings.TrimSpace(value))
	if len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return string(r)
}

func Name(title string, year int) string {
	name := strings.Trim(Line(title), "《》 ")
	if name == "" {
		name = "未识别资源"
	}
	label := "《" + name + "》"
	if year > 0 {
		label += fmt.Sprintf("（%d）", year)
	}
	return label
}

func Candidate(title, kind string, year int) string {
	label := "电影"
	if kind == "tv" {
		label = "剧集"
	}
	return Name(title, year) + " · " + label
}

func WithResolution(label string, resolution int) string {
	sep := " · "
	if strings.HasSuffix(label, "）") {
		sep = "· "
	}
	switch resolution {
	case 2160:
		return label + sep + "4K"
	case 1080, 720, 480:
		return fmt.Sprintf("%s%s%dP", label, sep, resolution)
	}
	return label
}
