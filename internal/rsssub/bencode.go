package rsssub

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"strconv"
)

const maxBencodeDepth = 64

// ParseTorrentInfoHash parses a BitTorrent (.torrent) bencoded payload and computes
// the canonical lowercase 40-char hex v1 infoHash strictly from the raw bytes of the
// top-level "info" dictionary, while ignoring/discarding any private announce/passkey URLs.
// It also returns the total content byte size (if present) and whether info.private == 1.
func ParseTorrentInfoHash(data []byte) (infoHash string, totalSize int64, isPrivate bool, err error) {
	if len(data) < 2 || data[0] != 'd' {
		return "", 0, false, fmt.Errorf("无效的种子文件（非 Bencode 字典）")
	}
	pos := 1
	foundInfo := false
	var infoStart, infoEnd int

	for pos < len(data) && data[pos] != 'e' {
		key, next, kErr := readBencodeBytes(data, pos)
		if kErr != nil {
			return "", 0, false, fmt.Errorf("解析种子字典键失败: %w", kErr)
		}
		valStart := next
		valEnd, vErr := skipBencodeValue(data, valStart, 0)
		if vErr != nil {
			return "", 0, false, fmt.Errorf("解析种子字典值失败: %w", vErr)
		}
		if string(key) == "info" {
			foundInfo = true
			infoStart = valStart
			infoEnd = valEnd
			totalSize, isPrivate = inspectInfoDict(data[infoStart:infoEnd])
			break
		}
		pos = valEnd
	}
	if !foundInfo || infoEnd <= infoStart {
		return "", 0, false, fmt.Errorf("种子文件缺少 info 字典")
	}
	sum := sha1.Sum(data[infoStart:infoEnd])
	return hex.EncodeToString(sum[:]), totalSize, isPrivate, nil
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
		return 0, pos, fmt.Errorf("invalid integer at %d: %w", pos, err)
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
		return pos, fmt.Errorf("unexpected bencode token %q at %d", data[pos], pos)
	}
}

func inspectInfoDict(info []byte) (totalSize int64, isPrivate bool) {
	if len(info) < 2 || info[0] != 'd' {
		return 0, false
	}
	pos := 1
	for pos < len(info) && info[pos] != 'e' {
		key, next, err := readBencodeBytes(info, pos)
		if err != nil {
			return totalSize, isPrivate
		}
		switch string(key) {
		case "length":
			if v, n, iErr := readBencodeInt(info, next); iErr == nil {
				if v > 0 {
					totalSize = v
				}
				pos = n
				continue
			}
		case "private":
			if v, n, iErr := readBencodeInt(info, next); iErr == nil {
				isPrivate = v == 1
				pos = n
				continue
			}
		case "files":
			if next < len(info) && info[next] == 'l' {
				p := next + 1
				var sum int64
				for p < len(info) && info[p] != 'e' {
					if info[p] != 'd' {
						var sErr error
						p, sErr = skipBencodeValue(info, p, 1)
						if sErr != nil {
							return totalSize, isPrivate
						}
						continue
					}
					fp := p + 1
					for fp < len(info) && info[fp] != 'e' {
						fk, fnext, fErr := readBencodeBytes(info, fp)
						if fErr != nil {
							return totalSize, isPrivate
						}
						if string(fk) == "length" {
							if fv, fn, fiErr := readBencodeInt(info, fnext); fiErr == nil {
								if fv > 0 {
									sum += fv
								}
								fp = fn
								continue
							}
						}
						var sErr error
						fp, sErr = skipBencodeValue(info, fnext, 2)
						if sErr != nil {
							return totalSize, isPrivate
						}
					}
					if fp < len(info) && info[fp] == 'e' {
						p = fp + 1
					} else {
						break
					}
				}
				if sum > 0 && totalSize == 0 {
					totalSize = sum
				}
				if p < len(info) && info[p] == 'e' {
					pos = p + 1
					continue
				}
			}
		}
		var sErr error
		pos, sErr = skipBencodeValue(info, next, 1)
		if sErr != nil {
			return totalSize, isPrivate
		}
	}
	return totalSize, isPrivate
}
