package pan115

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDownloadFailureBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name            string
		status, code    int
		body, want      string
		retry, cooldown bool
	}{
		{"busy", 503, 0, "private-429", "暂时异常", true, false},
		{"denied", 403, 0, "private", "拒绝访问", false, false},
		{"limit", 429, 0, "private", "限流", false, true},
		{"account", 200, 99, `{"state":false,"errno":99,"error":"private","url":"https://private/verify?token=429"}`, "登录", false, false},
		{"missing", 200, 50015, `{"state":false,"errNo":50015,"msg":"private"}`, "已删除", false, false},
		{"challenge", 200, 123, `{"state":false,"errno":"123","error":"验证码 private"}`, "风控", false, true},
		{"other", 200, 123, `{"state":false,"errno":"123","error":"private"}`, "业务错误", false, false},
		{"bad json", 200, 0, "<html>private</html>", "格式异常", false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := New()
			p.ConfigureHTTP(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if _, ok := r.Context().Deadline(); !ok || r.UserAgent() != "test-player" || !strings.Contains(r.Header.Get("Cookie"), "UID=fixture") {
					t.Fatal("request context or credentials lost")
				}
				res := jsonResponse(tt.body)
				res.StatusCode = tt.status
				return res, nil
			})})
			if err := p.SetCookie("UID=fixture;CID=fixture;SEID=private;KID=test"); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, _, err := p.DownloadURL(ctx, "private", "test-player")
			var e *DownloadError
			if !errors.As(err, &e) || e.Status != tt.status || e.Code != tt.code || e.Retryable != tt.retry || !strings.Contains(e.Error(), tt.want) {
				t.Fatalf("got %+v", err)
			}
			st := p.RateLimitStatus()
			if st.InCooldown != tt.cooldown || strings.Contains(e.Error()+st.LastReason, "private") {
				t.Fatalf("cooldown or redaction: %v %+v", err, st)
			}
		})
	}
}

func TestDownloadNetworkErrors(t *testing.T) {
	for _, tt := range []struct {
		err   error
		want  string
		retry bool
	}{
		{context.Canceled, "取消", false},
		{context.DeadlineExceeded, "超时", true},
		{&net.DNSError{Name: "private", Err: "private", IsNotFound: true}, "域名", false},
		{&tls.CertificateVerificationError{Err: errors.New("failed to verify private")}, "证书", false},
		{errors.New("private response verify 429"), "异常", false},
	} {
		e := DescribeDownloadError(tt.err)
		if !strings.Contains(e.Error(), tt.want) || strings.Contains(e.Error(), "private") || e.Retryable != tt.retry {
			t.Fatal(e)
		}
	}
}
