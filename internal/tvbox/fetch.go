// Package tvbox publishes subscription metadata. Neither client requests nor the
// updater open channel streams, execute spiders, or call VOD/playback APIs.
package tvbox

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

const (
	maxDocument = 4 << 20
	maxGuide    = 20 << 20
	maxRequests = 48
)

var errAddress = errors.New("只支持可公开访问的 HTTP(S) 订阅地址，不接受本机、内网或带用户名密码的地址")

func validateRemote(u *url.URL) error {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		len(u.String()) > 8192 || strings.ContainsAny(u.Host, "%\\") {
		return errAddress
	}
	name := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if name == "localhost" || strings.HasSuffix(name, ".localhost") || strings.HasSuffix(name, ".local") {
		return errAddress
	}
	if ip, err := netip.ParseAddr(name); err == nil && !publicIP(ip) {
		return errAddress
	}
	return nil
}

// Check the actual address selected by net.Dialer, not a separate DNS lookup.
// This also covers redirects, IPv4-mapped addresses and DNS rebinding.
var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && ip.As16()[0]&0xe0 != 0x20 { // only global IPv6 unicast (2000::/3)
		return false
	}
	for _, block := range reserved {
		if block.Contains(ip) {
			return false
		}
	}
	return true
}

func metadataClient() *http.Client {
	dialer := &net.Dialer{Timeout: 6 * time.Second}
	dialer.ControlContext = func(_ context.Context, _, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !publicIP(ap.Addr()) {
			return errAddress
		}
		return nil
	}
	// No environment proxy, browser credentials or service cookies for untrusted URLs.
	return &http.Client{
		Timeout: 14 * time.Second,
		Transport: &http.Transport{
			DialContext: dialer.DialContext, TLSHandshakeTimeout: 6 * time.Second,
			ResponseHeaderTimeout: 9 * time.Second, IdleConnTimeout: 30 * time.Second,
			MaxResponseHeaderBytes: 64 << 10, MaxIdleConns: 8, ForceAttemptHTTP2: true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 4 {
				return errors.New("跳转次数过多")
			}
			req.Header.Del("Referer")
			return validateRemote(req.URL)
		},
	}
}

type importer struct {
	ctx      context.Context
	http     *http.Client
	requests int
	bytes    int
	seen     map[string]bool
	warnings []string
}

func limitRead(r io.Reader, limit int) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, errors.New("订阅内容读取失败")
	}
	if len(b) > limit {
		return nil, errors.New("订阅超过大小限制")
	}
	return b, nil
}

// Only the admin import/refresh path calls fetch. Errors must not echo a
// subscription URL: query strings and even path segments can contain secrets.
func (im *importer) fetch(rawURL, ua string, guide bool) ([]byte, string, error) {
	if im.requests >= maxRequests || im.bytes >= 32<<20 {
		return nil, "", errors.New("本次更新达到抓取上限")
	}
	req, err := http.NewRequestWithContext(im.ctx, http.MethodGet, rawURL, nil)
	if err != nil || validateRemote(req.URL) != nil {
		return nil, "", errAddress
	}
	if ua = strings.TrimSpace(ua); ua == "" || len(ua) > 512 || strings.ContainsAny(ua, "\r\n\x00") {
		ua = "115-Direct/1.0 (TVBox subscription)"
	}
	req.Header.Set("User-Agent", ua)
	im.requests++
	resp, err := im.http.Do(req)
	if err != nil {
		if errors.Is(err, errAddress) {
			return nil, "", errAddress
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, "", errors.New("订阅请求超时")
		}
		return nil, "", errors.New("订阅请求失败，请检查地址及网络")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("订阅返回 HTTP %d", resp.StatusCode)
	}
	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	image := strings.HasPrefix(ct, "image/")
	if strings.HasPrefix(ct, "video/") || (guide && image) || strings.Contains(ct, "java-archive") {
		return nil, "", errMedia
	}
	limit := maxDocument
	if guide {
		limit = maxGuide
	}
	b, err := limitRead(resp.Body, limit)
	if err != nil {
		return nil, "", err
	}
	if bytes.HasPrefix(b, []byte{0x1f, 0x8b}) {
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, "", errors.New("无效的 gzip 文件")
		}
		defer z.Close()
		b, err = limitRead(z, limit)
		if err != nil {
			return nil, "", err
		}
	}
	im.bytes += len(b)
	if im.bytes > 32<<20 {
		return nil, "", errors.New("本次更新达到抓取上限")
	}
	if !guide && (image || bytes.HasPrefix(b, []byte{0xff, 0xd8})) {
		b, err = unwrapConfig(b)
		if err != nil {
			return nil, "", err
		}
	}
	return b, resp.Request.URL.String(), nil
}

func resolve(base, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || base == "" {
		return raw
	}
	ref, err := url.Parse(raw)
	if err != nil || ref.IsAbs() {
		return raw
	}
	u, err := url.Parse(base)
	if err != nil {
		return raw
	}
	return u.ResolveReference(ref).String()
}
