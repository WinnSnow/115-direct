package tvbox

import (
	"bytes"
	"encoding/base64"
	"errors"
	"unicode/utf8"
)

var (
	errMedia = errors.New("地址返回媒体或扩展文件，并非订阅")
	errHTML  = errors.New("这是网页而非订阅，请从导航页的安卓分组复制具体接口地址")
	errJSON  = errors.New("订阅不是有效的 JSON")
)

// Recognize only the observed JFIF + EOI + eight alphanumerics + ** + base64
// envelope. Do not decode images, guess alternate encodings, run scripts or
// recursively unwrap anything. Both the transport and plaintext are bounded.
func unwrapConfig(b []byte) ([]byte, error) {
	const signature = "\xff\xd8\xff\xe0\x00\x10JFIF\x00"
	if len(b) > maxDocument || !bytes.HasPrefix(b, []byte(signature)) {
		return nil, errMedia
	}
	_, tail, found := bytes.Cut(b, []byte{0xff, 0xd9})
	if !found || len(tail) <= 10 || string(tail[8:10]) != "**" {
		return nil, errMedia
	}
	for _, ch := range tail[:8] {
		if !('a' <= ch && ch <= 'z' || 'A' <= ch && ch <= 'Z' || '0' <= ch && ch <= '9') {
			return nil, errMedia
		}
	}
	payload := tail[10:]
	enc := base64.StdEncoding.Strict()
	if enc.DecodedLen(len(payload)) > maxDocument || bytes.ContainsAny(payload, "\r\n") {
		return nil, errMedia
	}
	data := make([]byte, enc.DecodedLen(len(payload)))
	n, err := enc.Decode(data, payload)
	if err != nil || n == 0 || !utf8.Valid(data[:n]) {
		return nil, errMedia
	}
	raw := playlistDocument(data[:n])
	if len(raw) == 0 || raw[0] != '{' {
		return nil, errMedia
	}
	value, err := parseJSON(raw)
	doc := object(value)
	if err != nil || (len(array(siteContainer(doc)["sites"])) == 0 && len(array(doc["lives"])) == 0 &&
		len(array(doc["urls"])) == 0 && len(array(doc["groups"])) == 0) {
		return nil, errMedia
	}
	return raw, nil
}

// A leading JSONC comment otherwise makes a configuration look like TXT.
// Leave ordinary playlists alone (in particular, URL text isn't a comment).
func playlistDocument(raw []byte) []byte {
	b := document(raw)
	if bytes.HasPrefix(b, []byte("//")) || bytes.HasPrefix(b, []byte("/*")) {
		clean := bytes.TrimSpace(withoutJSONComments(b))
		if len(clean) != 0 && (clean[0] == '{' || clean[0] == '[') {
			return clean
		}
	}
	return b
}

// Replace comments by whitespace, never by concatenation of adjacent tokens.
// Quoted URLs, regexes and escapes are copied byte-for-byte. The result still
// has to pass the standard strict JSON validator.
func withoutJSONComments(b []byte) []byte {
	out := make([]byte, 0, len(b))
	quoted := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if quoted {
			out = append(out, c)
			if c == '\\' && i+1 < len(b) {
				i++
				out = append(out, b[i])
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		if c == '/' && i+1 < len(b) {
			switch b[i+1] {
			case '/':
				out = append(out, ' ')
				i++
				for i+1 < len(b) && b[i+1] != '\n' && b[i+1] != '\r' {
					i++
				}
				continue
			case '*':
				end := bytes.Index(b[i+2:], []byte("*/"))
				if end < 0 {
					return nil
				}
				out = append(out, ' ')
				i += end + 3
				continue
			}
		}
		quoted = c == '"'
		out = append(out, c)
	}
	return out
}
