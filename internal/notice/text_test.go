package notice

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBoundedText(t *testing.T) {
	for _, body := range []string{strings.Repeat("新", 900), strings.Repeat("剧🎬", 600), strings.Repeat("a", 2200)} {
		got := Text("测试", body)
		if len(got) > 2048 || !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
			t.Fatalf("invalid message (%d bytes)", len(got))
		}
	}
	if got := Text("剧集已入库", "《塔尔萨之王》"); got != "【115 Direct · 剧集已入库】\n《塔尔萨之王》" {
		t.Fatal(got)
	}
	if got := Line("示例\n https://example.invalid/?passkey=hello 提取码 123"); got != "示例" {
		t.Fatal(got)
	}
}
