package pan115

import "testing"

func TestExtractOfflineLinks(t *testing.T) {
	text := `
magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567&dn=Sample
ed2k://|file|Movie.mkv|12345|0123456789ABCDEF0123456789ABCDEF|/
https://115.com/s/swabc?password=1234
https://example.com/file.mkv
`
	strict := ExtractOfflineLinks(text, false)
	if len(strict) != 2 {
		t.Fatalf("expected 2 strict offline links (magnet+ed2k), got %d: %+v", len(strict), strict)
	}
	full := ExtractOfflineLinks(text, true)
	if len(full) != 3 {
		t.Fatalf("expected 3 offline links (excluding 115 share URL), got %d: %+v", len(full), full)
	}
}
