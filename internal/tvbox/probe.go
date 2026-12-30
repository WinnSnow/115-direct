package tvbox

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Checks are evidence from this network, not a verdict on another network.
// Authorization, geo restrictions and rate limits never count as a dead line.
func checkHTTP(stage string, code int) CheckResult {
	status := "uncertain"
	switch code {
	case 404, 410, 660:
		status = "failed"
	case 401, 403, 407, 412, 429, 451:
		status = "limited"
	}
	return CheckResult{Status: status, Code: code, Detail: fmt.Sprintf("%s HTTP %d", stage, code)}
}

func uncertain(detail string) CheckResult {
	return CheckResult{Status: "uncertain", Detail: detail}
}

func readSample(ctx context.Context, client *http.Client, l line, raw, stage string, size int) ([]byte, string, CheckResult) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil || validateRemote(req.URL) != nil {
		return nil, "", uncertain("仅检测公开的 HTTP(S) 地址")
	}
	for key, value := range map[string]string{"User-Agent": first(l.UA, "115-Direct/1.0 (source check)"), "Referer": l.Referer, "Origin": l.Origin} {
		if value != "" && !strings.ContainsAny(value, "\r\n\x00") && len(value) <= 1024 {
			req.Header.Set(key, value)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, "", uncertain(stage + "超时")
		}
		return nil, "", uncertain(stage + "连接失败或跳转受限")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 206 {
		return nil, "", checkHTTP(stage, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, int64(size)))
	if err != nil || len(b) == 0 {
		return nil, "", uncertain(stage + "内容读取失败")
	}
	return b, resp.Request.URL.String(), CheckResult{}
}

func hasMediaHeader(b []byte) bool {
	if len(b) < 188*3 {
		return false
	}
	for _, start := range []int{0, 4} {
		if b[start] == 0x47 && b[start+188] == 0x47 && b[start+376] == 0x47 {
			return true
		}
	}
	switch string(b[4:8]) {
	case "ftyp", "styp", "moof", "mdat", "sidx":
		return true
	}
	return bytes.HasPrefix(b, []byte("FLV\x01"))
}

// Probe only a public HTTP CMS index. A plugin class, its ext document or
// spider download says nothing about the availability of a film or episode.
func probeSite(ctx context.Context, client *http.Client, l line) CheckResult {
	b, _, issue := readSample(ctx, client, l, l.URL, "站点目录", 256<<10)
	if issue.Status != "" {
		return issue
	}
	b = document(b)
	valid := false
	if root, err := parseJSON(b); err == nil {
		m := object(root)
		valid = len(array(m["list"])) > 0 || len(array(m["class"])) > 0
	} else {
		d := xml.NewDecoder(bytes.NewReader(b))
		for {
			tok, err := d.Token()
			if err != nil {
				break
			}
			if e, ok := tok.(xml.StartElement); ok && (e.Name.Local == "video" || e.Name.Local == "ty") {
				valid = true
				break
			}
		}
	}
	if valid {
		return CheckResult{Status: "pass", Detail: "目录返回条目，未测试播放"}
	}
	return uncertain("未识别到目录，需客户端复核")
}

func probe(ctx context.Context, client *http.Client, item Inspection) CheckResult {
	if !item.Checkable {
		return CheckResult{Status: "client", Detail: "需客户端验证"}
	}
	l := item.request
	if item.Kind == "site" {
		return probeSite(ctx, client, l)
	}
	// Bounded manifest walk. Do not fetch keys, scripts, licenses, or relay
	// content. A media prefix is a transport check, not a decode test.
	loc := l.URL
	for depth := 0; depth < 3; depth++ {
		b, base, issue := readSample(ctx, client, l, loc, "直播入口", 64<<10)
		if issue.Status != "" {
			return issue
		}
		if hasMediaHeader(b) {
			return CheckResult{Status: "pass", Detail: "已读到媒体头"}
		}
		b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}))
		if !bytes.HasPrefix(b, []byte("#EXTM3U")) {
			return uncertain("未识别到播放清单或媒体头")
		}
		var variant string
		var segments []string
		var nextVariant, nextSegment bool
		for _, row := range strings.Split(string(b), "\n") {
			row = strings.TrimSpace(row)
			switch {
			case strings.HasPrefix(row, "#EXT-X-KEY:") && !strings.Contains(row, "METHOD=NONE"):
				return CheckResult{Status: "client", Detail: "加密直播需客户端验证"}
			case strings.HasPrefix(row, "#EXT-X-STREAM-INF:"):
				nextVariant = true
			case strings.HasPrefix(row, "#EXTINF:"):
				nextSegment = true
			case row == "" || strings.HasPrefix(row, "#"):
			case nextVariant:
				variant = first(variant, row)
				nextVariant = false
			case nextSegment:
				segments = append(segments, row)
				nextSegment = false
			}
		}
		if variant != "" {
			loc = resolve(base, variant)
			continue
		}
		if len(segments) == 0 {
			return uncertain("播放清单没有可检查的分片")
		}
		seg := resolve(base, segments[max(0, len(segments)-2)])
		part, _, problem := readSample(ctx, client, l, seg, "分片", 4096)
		if problem.Status != "" {
			// A single expired live segment does not condemn an entire line.
			if problem.Status == "failed" {
				problem.Status = "uncertain"
			}
			return problem
		}
		if hasMediaHeader(part) {
			return CheckResult{Status: "pass", Detail: "已读到 HLS 分片媒体头"}
		}
		return uncertain("分片格式需客户端复核")
	}
	return uncertain("清单嵌套过深")
}
