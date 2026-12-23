package rsssub

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

const maxBencodeDepth = 64

type TorrentFileEntry struct {
	Path      string
	Name      string
	SizeBytes int64
}

// ParseTorrentInfoHash hashes the exact bencoded "info" dictionary. The fast
// path doesn't materialize filenames and keeps the original size semantics.
func ParseTorrentInfoHash(data []byte) (infoHash string, totalSize int64, isPrivate bool, err error) {
	infoHash, _, _, totalSize, isPrivate, err = parseTorrent(data, false)
	return
}

// ParseTorrentFiles returns content paths relative to the torrent root. Padding
// is excluded from both the preview and its byte total, never from the hash.
func ParseTorrentFiles(data []byte) (infoHash string, rootName string, files []TorrentFileEntry, totalSize int64, isPrivate bool, err error) {
	return parseTorrent(data, true)
}

func parseTorrent(data []byte, withFiles bool) (infoHash string, rootName string, files []TorrentFileEntry, totalSize int64, isPrivate bool, err error) {
	top, _, err := readBencodeDict(data, 0, "info")
	if err != nil {
		return "", "", nil, 0, false, fmt.Errorf("无效的种子文件: %w", err)
	}
	rawInfo := top["info"]
	info, _, err := readBencodeDict(rawInfo, 0, "length", "files", "private", "name", "name.utf-8")
	if err != nil {
		return "", "", nil, 0, false, fmt.Errorf("种子文件缺少有效的 info 字典")
	}
	sum := sha1.Sum(rawInfo)
	infoHash = hex.EncodeToString(sum[:])
	flag, _, _ := readBencodeInt(info["private"], 0)
	isPrivate = flag == 1
	if withFiles {
		rootName = nonEmpty(bencodeText(info["name.utf-8"]), bencodeText(info["name"]))
	}
	list := info["files"]
	if list == nil {
		if info["length"] == nil && !withFiles {
			return infoHash, "", nil, 0, isPrivate, nil
		}
		totalSize, _, err = readBencodeInt(info["length"], 0)
		if err != nil || totalSize < 0 || (withFiles && rootName == "") {
			return "", "", nil, 0, false, fmt.Errorf("种子文件缺少有效的文件名或长度")
		}
		if withFiles {
			files = []TorrentFileEntry{{Path: rootName, Name: rootName, SizeBytes: totalSize}}
		}
		return
	}
	if len(list) < 2 || list[0] != 'l' {
		return "", "", nil, 0, false, fmt.Errorf("无效的种子文件列表")
	}
	for pos := 1; pos < len(list)-1; {
		file, next, e := readBencodeDict(list, pos, "length", "path", "path.utf-8", "attr")
		if e != nil {
			return "", "", nil, 0, false, fmt.Errorf("种子文件条目无效: %w", e)
		}
		pos = next
		size, _, e := readBencodeInt(file["length"], 0)
		if e != nil || size < 0 {
			return "", "", nil, 0, false, fmt.Errorf("种子文件长度无效")
		}
		if withFiles {
			parts := bencodePath(file["path.utf-8"])
			if len(parts) == 0 {
				parts = bencodePath(file["path"])
			}
			if len(parts) == 0 {
				return "", "", nil, 0, false, fmt.Errorf("种子文件路径无效")
			}
			path, name := strings.Join(parts, "/"), parts[len(parts)-1]
			if strings.HasPrefix(name, "_____padding_file_") || strings.Contains("/"+path, "/.pad/") ||
				strings.Contains(bencodeText(file["attr"]), "p") {
				continue
			}
			files = append(files, TorrentFileEntry{Path: path, Name: name, SizeBytes: size})
		}
		if size > math.MaxInt64-totalSize {
			return "", "", nil, 0, false, fmt.Errorf("种子文件总大小超出范围")
		}
		totalSize += size
	}
	return
}

// Keep only the requested raw value slices. In particular, tracker URLs and
// pieces are never decoded into response data or included in parse errors.
func readBencodeDict(data []byte, pos int, keys ...string) (map[string][]byte, int, error) {
	if pos >= len(data) || data[pos] != 'd' {
		return nil, pos, fmt.Errorf("expected dictionary at %d", pos)
	}
	fields := make(map[string][]byte, len(keys))
	pos++
	for pos < len(data) && data[pos] != 'e' {
		key, start, err := readBencodeBytes(data, pos)
		if err != nil {
			return nil, pos, err
		}
		end, err := skipBencodeValue(data, start, 0)
		if err != nil {
			return nil, pos, err
		}
		if slices.Contains(keys, string(key)) {
			if fields[string(key)] != nil {
				return nil, pos, fmt.Errorf("duplicate dictionary key at %d", pos)
			}
			fields[string(key)] = data[start:end]
		}
		pos = end
	}
	if pos >= len(data) {
		return nil, pos, fmt.Errorf("unterminated dictionary")
	}
	return fields, pos + 1, nil
}

func bencodeText(data []byte) string {
	value, _, err := readBencodeBytes(data, 0)
	if err != nil {
		return ""
	}
	return strings.ToValidUTF8(string(value), "�")
}

func bencodePath(data []byte) []string {
	if len(data) < 2 || data[0] != 'l' {
		return nil
	}
	var parts []string
	for pos := 1; pos < len(data)-1; {
		value, next, err := readBencodeBytes(data, pos)
		if err != nil || len(value) == 0 {
			return nil
		}
		parts = append(parts, strings.ToValidUTF8(string(value), "�"))
		pos = next
	}
	return parts
}

func readBencodeBytes(data []byte, pos int) ([]byte, int, error) {
	if pos >= len(data) {
		return nil, pos, fmt.Errorf("unexpected EOF")
	}
	colon := pos
	for colon < len(data) && data[colon] >= '0' && data[colon] <= '9' {
		colon++
	}
	if colon == pos || colon >= len(data) || data[colon] != ':' {
		return nil, pos, fmt.Errorf("invalid byte string header at %d", pos)
	}
	n, err := strconv.Atoi(string(data[pos:colon]))
	if err != nil || n < 0 {
		return nil, pos, fmt.Errorf("invalid byte string length at %d", pos)
	}
	start := colon + 1
	end := start + n
	if end < start || end > len(data) {
		return nil, pos, fmt.Errorf("byte string exceeds payload at %d", pos)
	}
	return data[start:end], end, nil
}

func readBencodeInt(data []byte, pos int) (int64, int, error) {
	if pos >= len(data) || data[pos] != 'i' {
		return 0, pos, fmt.Errorf("expected integer at %d", pos)
	}
	end := pos + 1
	for end < len(data) && data[end] != 'e' {
		end++
	}
	if end >= len(data) || end == pos+1 {
		return 0, pos, fmt.Errorf("unterminated integer at %d", pos)
	}
	v, err := strconv.ParseInt(string(data[pos+1:end]), 10, 64)
	if err != nil {
		return 0, pos, fmt.Errorf("invalid integer at %d", pos)
	}
	return v, end + 1, nil
}

func skipBencodeValue(data []byte, pos, depth int) (int, error) {
	if depth > maxBencodeDepth {
		return pos, fmt.Errorf("bencode nesting too deep")
	}
	if pos >= len(data) {
		return pos, fmt.Errorf("unexpected EOF")
	}
	switch data[pos] {
	case 'i':
		_, next, err := readBencodeInt(data, pos)
		return next, err
	case 'l':
		p := pos + 1
		for p < len(data) && data[p] != 'e' {
			var err error
			p, err = skipBencodeValue(data, p, depth+1)
			if err != nil {
				return p, err
			}
		}
		if p >= len(data) {
			return p, fmt.Errorf("unterminated list")
		}
		return p + 1, nil
	case 'd':
		p := pos + 1
		for p < len(data) && data[p] != 'e' {
			_, next, err := readBencodeBytes(data, p)
			if err != nil {
				return next, err
			}
			p, err = skipBencodeValue(data, next, depth+1)
			if err != nil {
				return p, err
			}
		}
		if p >= len(data) {
			return p, fmt.Errorf("unterminated dict")
		}
		return p + 1, nil
	default:
		if data[pos] >= '0' && data[pos] <= '9' {
			_, next, err := readBencodeBytes(data, pos)
			return next, err
		}
		return pos, fmt.Errorf("unexpected bencode token at %d", pos)
	}
}
