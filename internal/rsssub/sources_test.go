package rsssub

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestFeedSizeFallbacks(t *testing.T) {
	const prefix = `<rss xmlns:torznab="urn:torznab" xmlns:newznab="urn:newznab"><channel><item>
		<infoHash>1234567890123456789012345678901234567890</infoHash>`
	const suffix = `</item></channel></rss>`
	for _, tc := range []struct {
		name, fields string
		want         int64
	}{
		{"enclosure priority", `<title>Test</title><enclosure length="111"/><torznab:attr name="size" value="222"/><size>333</size>`, 111},
		{"torznab", `<title>Test</title><enclosure length="0"/><torznab:attr name="size" value="15032385536"/><size>333</size>`, 15032385536},
		{"newznab", `<title>Test</title><newznab:attr name="size" value="15032385536"/>`, 15032385536},
		{"bytes", `<title>Test</title><size> 15032385536 </size>`, 15032385536},
		{"binary size", `<title>Test 18.45 GB</title><size>4.2 GiB</size>`, 4509715660},
		{"title", `<title>Test [18.45 GB]</title><description>size 10 GB</description>`, 19810536652},
		{"description", `<title>Test</title><description><![CDATA[<b>[14.0 GB]</b>]]></description>`, 15032385536},
		{"description html", `<title>Test</title><description><![CDATA[Size: <strong>850.5</strong>&nbsp;MB]]></description>`, 891813888},
		{"description nested", `<title>Test</title><description>Size: <strong>850.5</strong> MB</description>`, 891813888},
		{"legacy", `<title>Test</title><torrent><contentLength>12345</contentLength></torrent>`, 12345},
		{"invalid fields", `<title>Test.2004.1080p</title><size>unknown</size><enclosure length="n/a"/><description>20260315</description>`, 0},
		{"overflow", `<title>Test</title><size>9223372036854775808 TB</size>`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := parseFeedXML("feed", "feed", []byte(prefix+tc.fields+suffix))
			if err != nil || len(out) != 1 {
				t.Fatalf("parse: %d items, err=%v", len(out), err)
			}
			if got := out[0].SizeBytes; got != tc.want {
				t.Fatalf("size=%d, want %d", got, tc.want)
			}
		})
	}
}

func TestFeedPrivateTorrentMarkers(t *testing.T) {
	const magnet = `<magnetURI>magnet:?xt=urn:btih:1234567890123456789012345678901234567890</magnetURI>`
	for _, tc := range []struct {
		name, fields      string
		private, deferred bool
	}{
		{"private marker", magnet + `<torznab:attr name="type" value="private"/>`, true, false},
		{"private flag", magnet + `<torznab:attr name="private" value="1"/>`, true, false},
		{"public flag", magnet + `<torznab:attr name="private" value="0"/>`, false, false},
		{"public download", `<link>https://feed.invalid/test.torrent?id=1</link>`, false, true},
		{"public magnet", magnet + `<link>https://feed.invalid/test.torrent?sign=fixture</link>`, false, false},
		{"passkey enclosure", `<enclosure url="https://feed.invalid/test.torrent?passkey=fixture"/>`, true, true},
		{"40 hex credential", `<link>https://feed.invalid/test.torrent?passkey=ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12</link>`, true, true},
		{"uid", `<link>https://feed.invalid/download.php?id=2&amp;uid=fixture</link>`, true, true},
		{"case insensitive", `<link>https://feed.invalid/test.torrent?RSSKEY=fixture</link>`, true, true},
		{"signed URL", `<link>https://feed.invalid/test.torrent?sign=fixture</link>`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `<rss xmlns:torznab="urn:torznab"><channel><item><title>Test</title>` + tc.fields + `</item></channel></rss>`
			out, err := parseFeedXML("feed", "feed", []byte(body))
			if err != nil || len(out) != 1 {
				t.Fatalf("parse: %d items, err=%v", len(out), err)
			}
			it := out[0]
			if it.IsPrivateTorrent != tc.private || (it.TorrentURL != "" && it.Magnet == "") != tc.deferred || strings.HasPrefix(it.InfoHash, "torrent:") != tc.deferred {
				t.Errorf("private=%t, deferred=%t", it.IsPrivateTorrent, it.Magnet == "")
			}
			if strings.Contains(it.Link+it.Magnet+it.InfoHash, "fixture") || strings.Contains(it.Link+it.Magnet+it.InfoHash, "ab12ab12") {
				t.Error("private query value leaked into public fields")
			}
		})
	}
}

func TestAtomEntrySizesAndPrivateMarker(t *testing.T) {
	const feed = `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:torznab="urn:torznab">
		<entry><title>Movie</title><link rel="enclosure" href="https://feed.invalid/movie.torrent?apikey=fixture" length="0"/>
			<torznab:attr name="size" value="15032385536"/><summary>[10 MB]</summary></entry>
		<entry><title>Series</title><link rel="enclosure" href="https://feed.invalid/show.torrent" length="128"/>
			<size>1 GB</size><torznab:attr name="type" value="private"/></entry>
		<entry><title>Public</title><link href="magnet:?xt=urn:btih:1234567890123456789012345678901234567890"/>
			<content>Size 14.0 GiB</content></entry>
	</feed>`
	items, err := parseFeedXML("atom", "atom", []byte(feed))
	if err != nil || len(items) != 3 {
		t.Fatalf("parse: %d items, err=%v", len(items), err)
	}
	for i, want := range []int64{15032385536, 128, 15032385536} {
		if items[i].SizeBytes != want || items[i].IsPrivateTorrent != (i < 2) {
			t.Errorf("item %d: size=%d private=%t", i, items[i].SizeBytes, items[i].IsPrivateTorrent)
		}
	}
}

const jackettMetadataFeed = `<rss xmlns:torznab="urn:torznab" xmlns:newznab="urn:newznab"><channel>
<item>
	<title>Small Town Remedy S01 2026 2160p iQIYI WEB-DL H265 DDP5.1-ADWeb</title>
	<guid>https://audiences.me/download.php?id=740284</guid>
	<jackettindexer id="audiences">Audiences</jackettindexer>
	<comments>https://audiences.me/details.php?id=740284&amp;hit=1</comments>
	<size>42815432190</size>
	<description><![CDATA[<b>小城良方 第一季 全29集</b> / 刘医生返乡记 / 飞刀 | 类型：剧情 <a href="https://site.invalid/dl/?path=secret-fixture"></a>]]></description>
	<link>https://proxy.invalid/dl/audiences/?jackett_apikey=secret-fixture&amp;path=opaque-fixture&amp;file=a</link>
	<enclosure url="https://proxy.invalid/dl/audiences/?jackett_apikey=secret-fixture&amp;path=opaque-fixture&amp;file=a" length="42815432190" type="application/x-bittorrent"/>
	<torznab:attr name="seeders" value="101"/><torznab:attr name="peers" value="106"/>
	<torznab:attr name="downloadvolumefactor" value="0.5"/><torznab:attr name="uploadvolumefactor" value="1"/>
	<grabs>300</grabs>
</item>
<item>
	<title>Small Town Remedy S01 1080p</title>
	<jackettindexer id="pttime">PTTime</jackettindexer>
	<comments>https://www.pttime.org/details.php?id=91831&amp;hit=1</comments>
	<guid>1111111111111111111111111111111111111111</guid>
	<description>小城良方 第一季 第1-7集</description>
	<link>https://proxy.invalid/dl/pttime/?jackett_apikey=secret-fixture&amp;path=opaque-fixture</link>
	<newznab:attr name="indexer" value="ignored"/>
	<newznab:attr name="seeders" value="0"/><newznab:attr name="peers" value="10"/>
	<newznab:attr name="leechers" value="0"/><newznab:attr name="grabs" value="0"/>
	<newznab:attr name="downloadvolumefactor" value="0"/><newznab:attr name="uploadvolumefactor" value="2"/>
</item>
<item>
	<title>Another release</title>
	<jackettindexer id="pttime"/>
	<description>https://proxy.invalid/dl/?jackett_apikey=secret-fixture&amp;path=opaque-fixture</description>
	<link>https://proxy.invalid/dl/pttime/?jackett_apikey=secret-fixture&amp;path=opaque-fixture</link>
</item>
<item>
	<title>Ordinary RSS</title>
	<description>ordinary.rss</description>
	<magnetURI>magnet:?xt=urn:btih:2222222222222222222222222222222222222222</magnetURI>
</item>
</channel></rss>`

func TestJackettFeedMetadata(t *testing.T) {
	items, err := parseFeedXML("rss:test", "test", []byte(jackettMetadataFeed))
	if err != nil || len(items) != 4 {
		t.Fatalf("got %d items, err=%v", len(items), err)
	}
	a, pt, proxy, public := items[0], items[1], items[2], items[3]
	if a.Indexer != "Audiences" || a.Subtitle != "小城良方 第一季 全29集 / 刘医生返乡记 / 飞刀 | 类型：剧情" ||
		a.DetailURL != "https://audiences.me/details.php?id=740284&hit=1" ||
		a.Seeders == nil || *a.Seeders != 101 || a.Peers == nil || *a.Peers != 106 || a.Leechers == nil || *a.Leechers != 5 ||
		a.Grabs == nil || *a.Grabs != 300 || a.DownloadVolumeFactor == nil || *a.DownloadVolumeFactor != .5 ||
		a.UploadVolumeFactor == nil || *a.UploadVolumeFactor != 1 || !a.IsPrivateTorrent || !a.CanInspectFiles || a.Magnet != "" {
		t.Error("incomplete Audiences metadata")
	}
	if pt.Indexer != "PTTime" || pt.DetailURL != "https://www.pttime.org/details.php?id=91831&hit=1" ||
		!pt.IsPrivateTorrent || !pt.CanInspectFiles || pt.Magnet == "" || pt.Leechers == nil || *pt.Leechers != 0 ||
		pt.UploadVolumeFactor == nil || *pt.UploadVolumeFactor != 2 {
		t.Error("missing PTTime metadata for known hash")
	}
	if proxy.Indexer != "pttime" || proxy.Link != "" || proxy.DetailURL != "" || proxy.Subtitle != "" || !proxy.IsPrivateTorrent {
		t.Error("proxy URL used for original post or subtitle")
	}
	if public.Subtitle != "" || public.Indexer != "" || public.CanInspectFiles || public.IsPrivateTorrent {
		t.Error("ordinary feed should have no PT metadata")
	}
	encoded, err := json.Marshal(items)
	if err != nil || strings.Contains(string(encoded), "fixture") || strings.Contains(string(encoded), "/dl/") {
		t.Error("private URL exposed through raw feed serialization")
	}
	ptJSON, _ := json.Marshal(pt)
	publicJSON, _ := json.Marshal(public)
	for _, field := range []string{"seeders", "leechers", "grabs", "download_volume_factor"} {
		if !strings.Contains(string(ptJSON), `"`+field+`":0`) || strings.Contains(string(publicJSON), `"`+field+`"`) {
			t.Errorf("zero and absent %q were not distinguished", field)
		}
	}
}

func TestAtomTorznabMetadataAndPublicMagnet(t *testing.T) {
	const feed = `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:torznab="urn:torznab">
		<entry><title>Public</title><id>https://site.invalid/post/2</id>
			<prowlarrindexer id="10">Public Index</prowlarrindexer>
			<comments>https://site.invalid/post/1</comments><grabs>13</grabs>
			<link rel="enclosure" href="https://proxy.invalid/dl/other/?jackett_apikey=secret-fixture&amp;path=opaque-fixture"/>
			<magnetURI>magnet:?dn=Public&amp;xt=urn:btih:3333333333333333333333333333333333333333</magnetURI>
			<torznab:attr name="seeders" value="21"/><torznab:attr name="peers" value="20"/>
			<summary>magnet:?xt=urn:btih:3333333333333333333333333333333333333333</summary>
		</entry>
		<entry><title>Private</title><link rel="alternate" href="https://site.invalid/detail/3"/>
			<link rel="enclosure" href="https://proxy.invalid/dl/sub/?path=opaque-fixture"/>
			<comments>https://site.invalid/post/2?uid=secret-fixture</comments>
			<torznab:attr name="infohash" value="4444444444444444444444444444444444444444"/>
			<torznab:attr name="indexer" value="Example"/>
			<torznab:attr name="seeders" value="-1"/><torznab:attr name="peers" value="bad"/>
			<torznab:attr name="uploadvolumefactor" value="NaN"/>
			<torznab:attr name="downloadvolumefactor" value="Inf"/>
			<content><b>第一季</b> 第 1-3 集 https://proxy.invalid/dl/sub/?path=opaque-fixture</content>
		</entry>
		<entry><title>Minimum ratio</title>
			<link rel="enclosure" href="https://site.invalid/test.torrent?sign=secret-fixture"/>
			<torznab:attr name="infohash" value="5555555555555555555555555555555555555555"/>
			<torznab:attr name="downloadvolumefactor" value="1"/><torznab:attr name="minimumratio" value="0"/>
		</entry>
	</feed>`
	items, err := parseFeedXML("rss:atom", "atom", []byte(feed))
	if err != nil || len(items) != 3 {
		t.Fatalf("got %d items, err=%v", len(items), err)
	}
	a, b := items[0], items[1]
	if a.IsPrivateTorrent || a.Indexer != "Public Index" || a.Subtitle != "" || a.DetailURL != "https://site.invalid/post/1" ||
		a.Leechers == nil || *a.Leechers != 0 || a.Grabs == nil || *a.Grabs != 13 {
		t.Error("public Atom magnet misclassified or counts missing")
	}
	if !b.IsPrivateTorrent || b.Indexer != "Example" || b.Subtitle != "第一季 第 1-3 集" || b.DetailURL != "https://site.invalid/detail/3" ||
		b.Seeders != nil || b.Peers != nil || b.Leechers != nil || b.UploadVolumeFactor != nil || b.DownloadVolumeFactor != nil ||
		!items[2].IsPrivateTorrent {
		t.Error("incorrect private Atom metadata")
	}
}

func TestFeedDetailURLAndRedaction(t *testing.T) {
	const page = "https://site.invalid/details.php?path=folder&id=1"
	if masked, auth := MaskRSSURL(page); auth || masked != page || feedDetailURL(page) != page {
		t.Error("public directory path was considered private")
	}
	for _, raw := range []string{
		"https://site.invalid/dl/test/?path=opaque-fixture",
		"https://site.invalid/dl/test/?JACKETT_APIKEY=secret-fixture&PATH=opaque-fixture",
		"https://site.invalid/%64l/test/?pa%74h=opaque-fixture",
		"https://site.invalid/get?%6Aackett_apikey=secret-fixture&path=opaque-fixture",
		"https://site.invalid/post?apikey%3Dsecret-fixture",
		"https://site.invalid/post?path=folder#uid=user-fixture",
		"https://user-fixture:password-fixture@site.invalid/post",
		"https://site.invalid/post?passkey=secret-fixture",
		"https://site.invalid/post?%61pikey=secret-fixture",
		"https://site.invalid/post?sign=secret-fixture",
		"https://site.invalid/post?uid=secret-fixture",
		"https://site.invalid/post?rsskey=secret-fixture",
		"https://site.invalid/post?next=https%3A%2F%2Fsite.invalid%2F%3Fpasskey%3Dsecret-fixture",
		"https://bad%zz.invalid/post?passkey=secret-fixture",
	} {
		masked, sensitive := MaskRSSURL(raw)
		if !sensitive || strings.Contains(masked, "fixture") || feedDetailURL(raw) != "" || feedDetailURL(raw, page) != page {
			t.Error("credential was not masked or unsuitable URL accepted as a post")
		}
		redacted := RedactURLInError(errors.New("upstream: "+raw+" opaque-fixture"), raw)
		if redacted == nil || strings.Contains(redacted.Error(), "fixture") {
			t.Error("transport error exposed credentials")
		}
	}
	for _, raw := range []string{"javascript:alert(1)", "http:///test", "https://site.invalid/not a link", "https://site.invalid/download/one", "https://site.invalid/download.php?id=1", "https://site.invalid/file.torrent"} {
		if feedDetailURL(raw, "", page) != page {
			t.Error("did not skip an invalid detail URL")
		}
	}
	if got := feedSubtitle("Test", strings.Repeat("影", 300)); len([]rune(got)) != 240 {
		t.Errorf("subtitle length %d, want 240", len([]rune(got)))
	}
}

func TestJackettDownloadFieldsStayServerSide(t *testing.T) {
	const sensitiveHash = "ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12"
	const publicHash = "abcdabcdabcdabcdabcdabcdabcdabcdabcdabcd"
	const feed = `<rss><channel>
		<item><title>Private Show</title>
			<enclosure type="application/x-bittorrent" url="https://site.invalid/get?id=9"/>
			<comments>https://site.invalid/get?id=9</comments>
			<guid>https://site.invalid/details.php?id=9</guid>
			<link>https://site.invalid/get?id=9</link>
		</item>
		<item><title>Proxy</title>
			<description>https://site.invalid/a | https://site.invalid/b</description>
			<link>https://site.invalid/dl/site/?path=` + sensitiveHash + `.torrent&amp;jackett_apikey=api-fixture</link>
		</item>
		<item><title>Show S01 https://site.invalid/dl/?path=opaque-fixture</title>
			<description>第一季 全29集 https://site.invalid/?uid=user-fixture</description>
			<magnetURI>magnet:?xt=urn:btih:` + publicHash + `&amp;tr=https%253A%252F%252Fsite.invalid%253Fpasskey%253Dprivate-fixture</magnetURI>
		</item>
	</channel></rss>`
	items, err := parseFeedXML("test", "test", []byte(feed))
	if err != nil || len(items) != 3 {
		t.Fatalf("parse: %d items err=%v", len(items), err)
	}
	if items[0].DetailURL != "https://site.invalid/details.php?id=9" || items[0].Link != "" || !items[0].CanInspectFiles {
		t.Error("enclosure MIME type was ignored when selecting the detail URL")
	}
	if items[1].Subtitle != "" || items[1].Magnet != "" || !strings.HasPrefix(items[1].InfoHash, "torrent:") || !items[1].IsPrivateTorrent {
		t.Error("opaque download parameter treated as an info hash or a post")
	}
	if items[2].Magnet != buildMagnet(publicHash, "Show S01") || items[2].Subtitle != "第一季 全29集" {
		t.Error("failed to strip sensitive tracker while keeping the useful title and subtitle")
	}
	public, err := json.Marshal(items)
	if err != nil || strings.Contains(string(public), "fixture") || strings.Contains(string(public), sensitiveHash) {
		t.Error("proxy or tracker credentials appeared in the feed response")
	}
	for _, raw := range []string{
		"https://site.invalid/dl/other/?path=/Download/current/" + sensitiveHash,
		"https://site.invalid/dl/other/?path=magnet:?xt=urn:btih:" + sensitiveHash,
	} {
		if _, hash := ExtractMagnetAndHash("Show", "", raw); hash != "" {
			t.Error("hash derived from an opaque download parameter")
		}
	}
	if _, h := ExtractMagnetAndHash("Show", "", "https://site.invalid/?id=1&infohash="+publicHash+"&sign=private-fixture"); h != publicHash {
		t.Error("explicit infohash query field was ignored")
	}
}
