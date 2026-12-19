package wecom

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
)

func callbackStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	v, err := secure.LoadOrCreate(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "db"), v)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func callbackRequest(t *testing.T, cfg Config, key []byte, message string) *http.Request {
	t.Helper()
	encrypted := encryptCallback(t, key, message, cfg.CorpID)
	q := url.Values{"access_token": {cfg.CallbackAccessToken}, "timestamp": {"1"}, "nonce": {"2"}, "msg_signature": {Signature(cfg.Token, "1", "2", encrypted)}}
	return httptest.NewRequest(http.MethodPost, "/callbacks/wecom?"+q.Encode(), strings.NewReader("<xml><Encrypt>"+encrypted+"</Encrypt></xml>"))
}

func TestEncryptedTextAndLinkCallbacksSubmitSharesAndDeduplicate(t *testing.T) {
	for _, tc := range []struct{ name, message string }{
		{"text", `<MsgType>text</MsgType><Content><![CDATA[https://115.com/s/abc?password=fx1234]]></Content>`},
		{"link description password", `<MsgType>link</MsgType><Url>https://115.com/s/abc</Url><Title>Show</Title><Description>提取码：fx1234</Description>`},
		{"link URL password", `<MsgType>link</MsgType><Url><![CDATA[https://115.com/s/abc?password=fx1234]]></Url><Title>Show</Title>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := callbackStore(t)
			key := bytes.Repeat([]byte{7}, 32)
			cfg := Config{Enabled: true, CorpID: "corp", Token: "signature-token", EncodingAESKey: strings.TrimRight(base64.StdEncoding.EncodeToString(key), "="), CallbackAccessToken: strings.Repeat("a", 64)}
			p := &messagePan{files: []pan115.ShareFile{{Relative: "Show.mkv", Entry: pan115.Entry{ID: "one", Name: "Show.mkv", Size: 1}}}}
			jobs := organize.NewService(st, p, nil, nil, organize.DirectoryConfig{})
			h := NewHandler(st, jobs, func(context.Context) (Config, error) { return cfg, nil })
			replies := make(chan string, 2)
			h.HTTP = &http.Client{Transport: messageTransport(func(r *http.Request) (*http.Response, error) {
				body := `{"access_token":"fixture","expires_in":7200}`
				if r.URL.Path == "/cgi-bin/message/send" {
					var payload struct {
						Text struct{ Content string } `json:"text"`
					}
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
						return nil, err
					}
					replies <- payload.Text.Content
					body = `{"errcode":0}`
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			message := "<xml><FromUserName>user1</FromUserName><MsgId>share-message</MsgId>" + tc.message + "</xml>"
			for i := 0; i < 2; i++ {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, callbackRequest(t, cfg, key, message))
				if w.Code != 200 || w.Body.String() != "success" {
					t.Fatalf("callback: %d %s", w.Code, w.Body.String())
				}
				if i == 0 {
					select {
					case reply := <-replies:
						if reply != "【115 Direct · 已提交 115 分享转存】\n《Show》 · 1 个视频" {
							t.Fatalf("unexpected reply: %s", reply)
						}
					case <-time.After(3 * time.Second):
						t.Fatal("callback did not submit a share")
					}
				}
			}
			job, err := st.ShareJob(context.Background(), "https://115.com/s/abc")
			if err != nil || job.ShareCode != "fx1234" || job.Sender != "user1" || p.checks != 1 || len(replies) != 0 {
				t.Fatalf("share not submitted exactly once: job=%+v err=%v checks=%d", job, err, p.checks)
			}
		})
	}
}

func TestCallbackDiagnosticsDistinguishRejectionAndUnsupportedMessages(t *testing.T) {
	st := callbackStore(t)
	key := bytes.Repeat([]byte{7}, 32)
	cfg := Config{Enabled: true, CorpID: "corp", Token: "signature-token", EncodingAESKey: strings.TrimRight(base64.StdEncoding.EncodeToString(key), "="), CallbackAccessToken: strings.Repeat("a", 64)}
	h := NewHandler(st, nil, func(context.Context) (Config, error) { return cfg, nil })
	for _, tc := range []struct {
		message, queryKey, queryValue, wantLog string
		status                                 int
	}{
		{`<xml><MsgType>text</MsgType></xml>`, "access_token", "ENTRY_SECRET", "入口 Token 缺失或不匹配", 403},
		{`<xml><MsgType>text</MsgType></xml>`, "msg_signature", "SIGNATURE_SECRET", "签名校验失败", 403},
		{`<xml>`, "", "", "消息 XML 解析失败", 400},
		{`<xml><MsgType>image</MsgType></xml>`, "", "", "不支持的消息类型=image", 200},
	} {
		r := callbackRequest(t, cfg, key, tc.message)
		if tc.queryKey != "" {
			q := r.URL.Query()
			q.Set(tc.queryKey, tc.queryValue)
			r.URL.RawQuery = q.Encode()
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status=%d want=%d", w.Code, tc.status)
		}
		logs, _, err := st.QueryLogs(context.Background(), store.LogFilter{Category: "wecom", Limit: 1})
		if err != nil || len(logs) != 1 || !strings.Contains(logs[0].Message, tc.wantLog) {
			t.Fatalf("missing diagnostic %q: %+v %v", tc.wantLog, logs, err)
		}
		if strings.Contains(logs[0].Message, "ENTRY_SECRET") || strings.Contains(logs[0].Message, "SIGNATURE_SECRET") || strings.Contains(logs[0].Message, cfg.CallbackAccessToken) {
			t.Fatal("callback diagnostic leaked a secret")
		}
	}
}

func TestShareParseAndReplyFailuresAreLogged(t *testing.T) {
	st := callbackStore(t)
	h := NewHandler(st, nil, func(context.Context) (Config, error) { return Config{Enabled: true}, nil })
	h.HTTP = &http.Client{Transport: messageTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"errcode":60020,"errmsg":"IP not allowed"}`))}, nil
	})}
	h.handleText("user1", "hello")
	for _, want := range []string{"分享消息解析失败", "消息回复失败"} {
		logs, _, err := st.QueryLogs(context.Background(), store.LogFilter{Category: "wecom", Search: want})
		if err != nil || len(logs) != 1 {
			t.Fatalf("missing diagnostic %q: %+v %v", want, logs, err)
		}
	}
}
