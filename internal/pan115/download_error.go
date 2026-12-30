package pan115

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"

	"github.com/SheltonZhu/115driver/pkg/driver"
	"github.com/go-resty/resty/v2"
)

// DownloadError deliberately does not wrap the SDK error: it can contain
// the entire response body, including credentials and signed URLs.
type DownloadError struct {
	Status, Code int
	reason       string
	Retryable    bool
}

func (e *DownloadError) Error() string {
	msg := e.reason
	if e.Status != 0 {
		msg += fmt.Sprintf(" · HTTP %d", e.Status)
	}
	if e.Code != 0 {
		msg += fmt.Sprintf(" · 115 错误码 %d", e.Code)
	}
	return msg
}

func DescribeDownloadError(err error) *DownloadError {
	var known *DownloadError
	if errors.As(err, &known) {
		return known
	}
	return downloadFailure(err, 0, 0, false)
}

func downloadFailure(err error, status, code int, risk bool) *DownloadError {
	e := &DownloadError{Status: status, Code: code}
	var dns *net.DNSError
	var network net.Error
	var cert *tls.CertificateVerificationError
	var syntax *json.SyntaxError
	switch {
	case errors.Is(err, context.Canceled):
		e.reason = "请求已取消"
	case risk:
		e.reason = "115 限流或风控"
	case status == 401 || errors.Is(err, driver.ErrNotLogin) || errors.Is(err, driver.ErrSessionExited) || errors.Is(err, driver.ErrDoesLoggedOut) || errors.Is(err, driver.ErrBadCookie) || errors.Is(err, driver.ErrCredentialInvalid):
		e.reason = "115 登录凭证无效"
	case status == 403:
		e.reason = "115 拒绝访问"
	case status == 408 || status == 500 || status == 502 || status == 503 || status == 504:
		e.reason, e.Retryable = "115 上游服务暂时异常", true
	case status >= 400:
		e.reason = "115 接口请求失败"
	case errors.Is(err, driver.ErrDownloadFileNotExistOrHasDeleted) || errors.Is(err, driver.ErrPickCodeIsNotExistOrHasDeleted) || errors.Is(err, driver.ErrPickCodeNotExist):
		e.reason = "115 文件不存在或已删除"
	case errors.As(err, &dns):
		e.reason, e.Retryable = "115 域名解析失败", !dns.IsNotFound
	case errors.As(err, &cert):
		e.reason = "115 TLS 证书校验失败"
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &network) && network.Timeout()):
		e.reason, e.Retryable = "115 请求超时", true
	case errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNREFUSED):
		e.reason, e.Retryable = "115 网络连接中断", true
	case errors.As(err, &syntax):
		e.reason = "115 返回数据格式异常"
	case code != 0:
		e.reason = "115 接口返回业务错误"
	case errors.Is(err, driver.ErrDownloadEmpty):
		e.reason = "115 未返回可用直链"
	default:
		e.reason = "115 直链请求异常"
	}
	return e
}

// Resty hooks are per lookup; do not mutate the shared driver's Request
// or mix status codes across concurrent calls. Reuse the HTTP connection pool.
func (p *DriverProvider) downloadInfo(ctx context.Context, pickCode, ua string) (*driver.DownloadInfo, error) {
	_, cookie, err := p.current()
	if err != nil {
		return nil, &DownloadError{reason: "115 未配置登录凭证"}
	}
	var credential driver.Credential
	if err = credential.FromCookie(cookie); err != nil {
		return nil, DescribeDownloadError(err)
	}
	c := p.newClient().ImportCredential(&credential)
	var status, code int
	var risk bool
	c.Client.OnBeforeRequest(func(_ *resty.Client, r *resty.Request) error { r.SetContext(ctx); return nil })
	c.Client.OnSuccess(func(_ *resty.Client, r *resty.Response) {
		status = r.StatusCode()
		v, _ := r.Result().(*driver.DownloadResp)
		if status >= 400 {
			// Resty only fills Result on successful HTTP responses.
			v = &driver.DownloadResp{}
			if json.Unmarshal(r.Body(), &v.BasicResp) != nil {
				return
			}
		}
		if v != nil && !v.State {
			code = int(v.Errno)
			if code == 0 {
				code = v.ErrNo
			}
			// Never infer rate limiting from an arbitrary URL, TLS error or SDK body.
			message := strings.ToLower(v.Error + " " + v.Msg + " " + v.Errtype)
			for _, marker := range []string{"too many requests", "频控", "风控", "操作过于频繁", "请求过于频繁", "验证码", "verify"} {
				if strings.Contains(message, marker) {
					risk = true
					break
				}
			}
		}
	})
	c.Client.OnError(func(_ *resty.Request, err error) {
		var re *resty.ResponseError
		if errors.As(err, &re) && re.Response != nil {
			status = re.Response.StatusCode()
		}
	})
	info, err := c.DownloadWithUA(pickCode, ua)
	if err == nil && (info == nil || strings.TrimSpace(info.Url.Url) == "") {
		err = driver.ErrDownloadEmpty
	}
	if err != nil || status >= 400 {
		risk = risk || status == 429 || code == 429
		failure := downloadFailure(err, status, code, risk)
		if risk {
			p.observeError(failure)
		}
		return nil, failure
	}
	return info, nil
}
