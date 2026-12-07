package rsssub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestAdFilterAndTitleCleaning(t *testing.T) {
	if !IsAdSpam("#频道互推 #相似推荐\n📢 毒蛇电影\n🤝 加入互推 · 获得曝光", nil) {
		t.Fatal("expected channel cross-promo ad to be blocked")
	}
	if !IsAdSpam("TG必备的搜索引擎，快搜kuai机器人：@kuai", nil) {
		t.Fatal("expected @kuai bot ad to be blocked")
	}
	if !IsAdSpam("自定义拦截测试词", []string{"拦截测试"}) {
		t.Fatal("expected custom block word to match")
	}

	lspPost := `🎥 海洋奇缘：启航 (2026)
简英 内封 4K BluRay REMUX HDR10 Atmos

⭐️ 评分：7.4
🏷 类型：家庭 / 奇幻
🔖 标签: #海洋奇缘启航 #电影
🤖 投稿：@tpbox_bot
🔍 搜索：@sougou115
✈️ 机场：红杏云 | 糖果云 | 乌龟云`

	if IsAdSpam(lspPost, nil) {
		t.Fatal("valid movie post with airport footer should NOT be dropped completely")
	}
	cleaned := CleanMediaTitle(lspPost)
	if !strings.Contains(cleaned, "海洋奇缘：启航 (2026)") || !strings.Contains(cleaned, "4K BluRay REMUX") {
		t.Fatalf("expected title & quality preserved, got %q", cleaned)
	}
	if strings.Contains(cleaned, "红杏云") || strings.Contains(cleaned, "机场") || strings.Contains(cleaned, "tpbox") {
		t.Fatalf("expected airport/bot footers stripped, got %q", cleaned)
	}

	qkPost := `📺 此刻的生活 (2026) S01E10 ✨4K WEB-DL DDP 5 1

🌟 评分： 9.0
💾 大小： 1.19 GB
🔗 链接： 点击跳转
🙋 投稿人： 热心好友`
	cleanedQK := CleanMediaTitle(qkPost)
	if !strings.Contains(cleanedQK, "此刻的生活 (2026) S01E10") || !strings.Contains(cleanedQK, "1.19 GB") || strings.Contains(cleanedQK, "投稿人") {
		t.Fatalf("unexpected cleaned QukanMovie title: %q", cleanedQK)
	}
}

func TestNormalize115ShareAndPanSouFetch(t *testing.T) {
	su, key, code := Normalize115Share("https://115cdn.com/s/sws9zp63h88?password=LGNB&amp;#", "", "")
	if key != "115:sws9zp63h88" || code != "LGNB" || su != "https://115cdn.com/s/sws9zp63h88?password=LGNB" {
		t.Fatalf("unexpected normalize result: url=%q key=%q code=%q", su, key, code)
	}

	psSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			_, _ = w.Write([]byte(`{"channels":["QukanMovie","Lsp115"],"plugins":["clxiong"]}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"code": 0,
			"data": {
				"total": 3,
				"merged_by_type": {
					"115": [
						{"url": "https://115cdn.com/s/swlsevz3zrk?password=t58d", "password": "t58d", "note": "📺 此刻的生活 (2026) S01E10 4K WEB-DL", "datetime": "2026-12-06T11:17:36Z", "source": "tg:QukanMovie"},
						{"url": "https://115cdn.com/s/swspam00001?password=abcd", "password": "abcd", "note": "#频道互推 成人极速版", "datetime": "2026-12-06T12:00:00Z", "source": "tg:spam"}
					],
					"magnet": [
						{"url": "magnet:?xt=urn:btih:4C53DCAA06557FE85D53C1FB94D8E5CBFA8A8D53", "note": "哪吒之魔童闹海 2025 2160p WEB-DL", "datetime": "2025-12-29T00:00:00Z", "source": "plugin:clxiong"}
					]
				}
			}
		}`))
	}))
	defer psSrv.Close()

	h := CheckPanSouHealth(context.Background(), psSrv.Client(), psSrv.URL, "")
	if !h.OK || h.ChannelsCount != 2 || h.PluginCount != 1 {
		t.Fatalf("unexpected health: %+v", h)
	}

	cfg := ExternalSourcesConfig{PanSouEnabled: true, PanSouURL: psSrv.URL}
	items, err := fetchPanSou(context.Background(), psSrv.Client(), cfg, "此刻的生活")
	if err != nil {
		t.Fatalf("fetchPanSou failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 clean items (1 share115 + 1 magnet, 1 spam dropped), got %d: %+v", len(items), items)
	}
	foundShare, foundMag := false, false
	for _, it := range items {
		if it.Kind == "share115" && it.InfoHash == "115:swlsevz3zrk" && it.ShareCode == "t58d" {
			foundShare = true
		}
		if it.Kind == "magnet" && it.InfoHash == "4c53dcaa06557fe85d53c1fb94d8e5cbfa8a8d53" {
			foundMag = true
		}
	}
	if !foundShare || !foundMag {
		t.Fatalf("missing expected dual-channel items: %+v", items)
	}
}

func TestNormalizeTGChannelName(t *testing.T) {
	for in, want := range map[string]string{
		"t.me/QukanMovie":             "QukanMovie",
		"https://t.me/s/Lsp115?q=abc": "Lsp115",
		"@QukanMovie":                 "QukanMovie",
		"Lsp115":                      "Lsp115",
	} {
		if got := NormalizeTGChannelName(in); got != want {
			t.Fatalf("NormalizeTGChannelName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExtractMultiResourcesFromTGAndTelegraph(t *testing.T) {
	// 1. Direct post containing BOTH 115 share AND magnet fallback must keep BOTH!
	mixedText := `🎬 酒店有鬼 (2025) S01E01 4K
https://115cdn.com/s/swmix123456?password=abcd
🔗磁力链接:
magnet:?xt=urn:btih:baf2e6bed18dfc6b4810bf34c65e7efa3b2c7f38`
	res := extractAllResourcesFromText(nil, mixedText, "酒店有鬼 (2025)", 30)
	if len(res) != 2 {
		t.Fatalf("expected BOTH 115 share and magnet extracted from mixed post, got %d: %+v", len(res), res)
	}
	if res[0].kind != "share115" || res[1].kind != "magnet" || res[1].key != "baf2e6bed18dfc6b4810bf34c65e7efa3b2c7f38" {
		t.Fatalf("unexpected mixed extraction: %+v", res)
	}

	// 2. Real Lsp115 telegra.ph HTML with <br class="inline"> separated 4K HDR ed2k episodes!
	rawHTML := `<article><pre><code>ed2k://|file|Small.Town.Remedy.S01E28.2160p.IQ.WEB-DL.HDR.H.265.DDP.5.1.mkv|3170141626|BE4B576527ACC987012CEE4B777B73F7|/<br class="inline">ed2k://|file|Small.Town.Remedy.S01E29.2160p.IQ.WEB-DL.HDR.H.265.DDP.5.1.mkv|3652563230|1ECF9F3C0A63A4D925E649A5C67604DF|/</code></pre></article>`
	plain := htmlTagRE.ReplaceAllString(htmlBrRE.ReplaceAllString(rawHTML, "\n"), " ")
	edRes := extractAllResourcesFromText(nil, plain, "小城良方 (2026)", 60)
	if len(edRes) != 2 {
		t.Fatalf("expected 2 ed2k episodes extracted, got %d: %+v", len(edRes), edRes)
	}
	title29 := formatResourceTitle("小城良方 (2026)", edRes[1].fileName)
	p := ParseRelease(title29, 0, 0)
	if !p.HasEpisode || p.Season != 1 || p.Episode != 29 || p.Quality.Resolution != 2160 || edRes[1].sizeBytes != 3652563230 {
		t.Fatalf("unexpected parsed ed2k episode: title=%q parsed=%+v res=%+v", title29, p, edRes[1])
	}
}

func TestLivePanSouAndTGChannels(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	// Opt-in live check so offline CI never breaks
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("LIVE_EXTERNAL_TEST")), "1") {
		t.Skip("set LIVE_EXTERNAL_TEST=1 to probe live PanSou and TG channels")
	}
	svc := NewService(nil, nil, nil, nil)
	res, err := svc.Search(context.Background(), SearchRequest{
		Query:   "流浪地球2",
		Sources: []string{"pansou", "tg"},
	})
	if err != nil {
		t.Fatalf("live external search failed: %v", err)
	}
	for _, sr := range res.SourceResults {
		t.Logf("Source %-14s ok=%v count=%d elapsed=%dms err=%s", sr.ID, sr.OK, sr.Count, sr.ElapsedMs, sr.Error)
	}
	shareCnt, magCnt := 0, 0
	for i, it := range res.Items {
		if it.Kind == "share115" {
			shareCnt++
		} else {
			magCnt++
		}
		if i < 6 {
			t.Logf("[%d] kind=%-8s key=%-18s srcs=%v | %s", i+1, it.Kind, it.InfoHash[:min(18, len(it.InfoHash))], it.SourceNames, it.Title)
		}
		if strings.Contains(it.Title, "红杏云") || strings.Contains(it.Title, "频道互推") || strings.Contains(it.Title, "@kuai") {
			t.Fatalf("ad leaked into clean title: %q", it.Title)
		}
	}
	t.Logf("Total=%d share115=%d magnet=%d", len(res.Items), shareCnt, magCnt)
	if shareCnt == 0 {
		t.Fatalf("expected at least 1 live 115 share from PanSou/TG")
	}
}
