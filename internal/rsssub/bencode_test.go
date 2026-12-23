package rsssub

import (
	"fmt"
	"strings"
	"testing"
)

func bstr(value string) string {
	return fmt.Sprintf("%d:%s", len(value), value)
}

func inspectionTorrent(names []string) ([]byte, string) {
	var info strings.Builder
	info.WriteString("d5:filesl")
	for i, name := range names {
		fmt.Fprintf(&info, "d6:lengthi%de4:pathl%s%see", 1000+i, bstr("episodes"), bstr(name))
	}
	info.WriteString("d6:lengthi789e4:pathl4:.pad3:789ee")
	info.WriteString("d6:lengthi456e4:pathl" + bstr("_____padding_file_0_if_you_see_this_file") + "ee")
	info.WriteString("d4:attr1:p6:lengthi123e4:pathl3:padeee")
	info.WriteString("4:name5:Title10:name.utf-8" + bstr("小城良方") + "12:piece lengthi16384e6:pieces20:abcdefghijklmnopqrst7:privatei1ee")
	return buildTestTorrent("https://tracker.invalid/announce?passkey=tracker-fixture", info.String())
}

func TestParseTorrentFilesMulti(t *testing.T) {
	names := []string{"readme.nfo"}
	for i := 1; i <= 7; i++ {
		names = append(names, fmt.Sprintf("Small.Town.Remedy.S01E%02d.2160p.mkv", i))
	}
	data, expected := inspectionTorrent(names)
	hash, root, files, total, private, err := ParseTorrentFiles(data)
	if err != nil || hash != expected || root != "小城良方" || len(files) != 8 || total != 8028 || !private {
		t.Fatalf("unexpected metainfo: hashOK=%t, root=%q, count=%d, size=%d, private=%t, err=%v", hash == expected, root, len(files), total, private, err)
	}
	for i, f := range files {
		if f.Path != "episodes/"+names[i] || f.Name != names[i] || f.SizeBytes != int64(1000+i) {
			t.Errorf("entry %d: %+v", i, f)
		}
	}
	legacyHash, size, private, err := ParseTorrentInfoHash(data)
	if err != nil || legacyHash != hash || size != total+789+456+123 || !private {
		t.Errorf("legacy hash/size changed: %v", err)
	}
}

func TestParseTorrentFilesUTF8AndSingle(t *testing.T) {
	const filename = "小城良方.S01E05.mkv"
	for _, tc := range []struct {
		info, root, path string
	}{
		{"d6:lengthi800e4:name" + bstr(filename) + "e", filename, filename},
		{"d6:lengthi800e4:name4:test10:name.utf-8" + bstr(filename) + "e", filename, filename},
		{"d5:filesld6:lengthi800e4:pathl4:teste10:path.utf-8l" + bstr("第一季") + bstr(filename) + "eee4:name4:Roote", "Root", "第一季/" + filename},
	} {
		data, expected := buildTestTorrent("https://tracker.invalid", tc.info)
		hash, root, files, total, private, err := ParseTorrentFiles(data)
		if err != nil || hash != expected || root != tc.root || len(files) != 1 || total != 800 || private ||
			files[0].Path != tc.path || files[0].Name != filename || files[0].SizeBytes != 800 {
			t.Fatalf("unexpected file: root=%q files=%+v total=%d err=%v", root, files, total, err)
		}
	}
}

func TestParseTorrentFilesMalformed(t *testing.T) {
	for _, raw := range []string{
		"", "html", "de", "d4:info1:xe", "d4:infodee", "d4:infod6:lengthi-1e4:name1:xee",
		"d4:infod6:lengthi1e4:name1:xe",
		"d4:infod5:filesld6:lengthi1e4:pathleeee4:name1:xee",
		"d4:infod5:filesld6:lengthi9223372036854775807e4:pathl1:aeed6:lengthi1e4:pathl1:beee4:name1:xee",
		"d4:infod6:lengthiopaque-fixturee4:name1:xee",
		"d4:infod4:name9223372036854775807:xe",
		"d4:info" + strings.Repeat("l", maxBencodeDepth+2) + strings.Repeat("e", maxBencodeDepth+3),
	} {
		_, _, _, _, _, err := ParseTorrentFiles([]byte(raw))
		if err == nil || strings.Contains(err.Error(), "fixture") {
			t.Error("invalid torrent accepted or private parse input exposed")
		}
	}
}
