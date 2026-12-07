package wecom

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func testEncryptWeCom(rawKey []byte, corpID string, message []byte) string {
	plain := append(bytes.Repeat([]byte{1}, 16), make([]byte, 4)...)
	binary.BigEndian.PutUint32(plain[16:20], uint32(len(message)))
	plain = append(plain, message...)
	plain = append(plain, corpID...)
	pad := 32 - len(plain)%32
	plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)
	block, _ := aes.NewCipher(rawKey)
	encrypted := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, rawKey[:16]).CryptBlocks(encrypted, plain)
	return base64.StdEncoding.EncodeToString(encrypted)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMultiAppConfigValidateAndCallbackURL(t *testing.T) {
	validToken := strings.Repeat("a", 40)
	extraToken := strings.Repeat("b", 40)

	// Push-only extra app (different CorpID, no callback token required) should validate cleanly.
	cfg := Config{
		Enabled:             true,
		CorpID:              "ww_corp_primary",
		AgentID:             "1000001",
		Secret:              "sec_primary",
		CallbackBaseURL:     "https://media.example.com",
		CallbackAccessToken: validToken,
		ExtraApps: []ExtraApp{
			{
				ID:              "cms_push",
				Name:            "Cloud Media Sync",
				Enabled:         true,
				CorpID:          "ww_corp_cms",
				AgentID:         "1000009",
				Secret:          "sec_cms",
				CallbackEnabled: false,
			},
			{
				ID:                  "family_bot",
				Name:                "家人转存",
				Enabled:             true,
				CorpID:              "ww_corp_family",
				AgentID:             "1000012",
				Secret:              "sec_family",
				CallbackEnabled:     true,
				CallbackAccessToken: extraToken,
			},
		},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid multi-app config, got %v", err)
	}

	primaryURL, err := cfg.CallbackURLForApp("")
	if err != nil || !strings.HasPrefix(primaryURL, "https://media.example.com/callbacks/wecom?access_token="+validToken) {
		t.Fatalf("unexpected primary callback URL: %q err=%v", primaryURL, err)
	}
	extraURL, err := cfg.CallbackURLForApp("family_bot")
	if err != nil || !strings.HasPrefix(extraURL, "https://media.example.com/callbacks/wecom/family_bot?access_token="+extraToken) {
		t.Fatalf("unexpected extra callback URL: %q err=%v", extraURL, err)
	}

	// CallbackEnabled extra app missing CallbackAccessToken should fail validation.
	bad := cfg
	bad.ExtraApps = []ExtraApp{{ID: "bad_cb", Name: "Bad", Enabled: true, CallbackEnabled: true}}
	if err := bad.Validate(); err == nil {
		t.Fatalf("expected validation error when callback_enabled=true without callback_access_token")
	}

	// Duplicate IDs should fail validation.
	dup := cfg
	dup.ExtraApps = []ExtraApp{
		{ID: "cms_app", Name: "One", Enabled: true},
		{ID: "CMS_APP", Name: "Two", Enabled: true},
	}
	if err := dup.Validate(); err == nil {
		t.Fatalf("expected validation error for duplicate extra app IDs")
	}
}

func TestMultiCorpIndependentTokensAndPush(t *testing.T) {
	var mu sync.Mutex
	var sentPayloads []map[string]any
	tokenCalls := map[string]int{}

	cfg := Config{
		Enabled:             true,
		CorpID:              "ww_primary",
		AgentID:             "1000001",
		Secret:              "secret_primary",
		CallbackAccessToken: strings.Repeat("a", 40),
		AllowUsers:          []string{"AdminUser"},
		ExtraApps: []ExtraApp{
			{
				ID:               "cms_app",
				Name:             "Cloud Media Sync",
				Enabled:          true,
				CorpID:           "ww_cms_corp",
				AgentID:          "1000088",
				Secret:           "secret_cms",
				AlertUsers:       []string{"CMSUser"},
				NotifyIngestDone: boolPtr(true),
			},
		},
	}

	h := NewHandler(nil, nil, func(context.Context) (Config, error) { return cfg, nil })
	h.HTTP = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Path, "/cgi-bin/gettoken") {
				corp := r.URL.Query().Get("corpid")
				mu.Lock()
				tokenCalls[corp]++
				mu.Unlock()
				tok := "tok_" + corp
				body, _ := json.Marshal(map[string]any{"errcode": 0, "access_token": tok, "expires_in": 7200})
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}}, nil
			}
			if strings.Contains(r.URL.Path, "/cgi-bin/message/send") {
				raw, _ := io.ReadAll(r.Body)
				var p map[string]any
				_ = json.Unmarshal(raw, &p)
				p["_token"] = r.URL.Query().Get("access_token")
				mu.Lock()
				sentPayloads = append(sentPayloads, p)
				mu.Unlock()
				body := `{"errcode":0,"errmsg":"ok"}`
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
			}
			t.Fatalf("unexpected HTTP call: %s", r.URL.String())
			return nil, nil
		}),
	}

	// Push to extra app (CMS Corp)
	if err := h.PushMessage(context.Background(), "cms_app", "", "https://115cdn.com/s/test123?password=abcd"); err != nil {
		t.Fatalf("PushMessage to cms_app failed: %v", err)
	}
	// Operational pan_auth alert should ONLY hit primary (extra app defaults pan_auth to false)
	h.NotifyAlert(context.Background(), "pan_auth", "k1", "凭证告警", "测试")
	// Ingest done alert opted in on BOTH primary & cms_app
	h.NotifyAlert(context.Background(), "ingest_done", "k2", "新片入库", "沧元图")

	mu.Lock()
	defer mu.Unlock()
	if tokenCalls["ww_cms_corp"] != 1 || tokenCalls["ww_primary"] != 1 {
		t.Fatalf("expected 1 cached token per corp, got %+v", tokenCalls)
	}
	// Total sends: 1 push (cms) + 1 pan_auth (primary) + 2 ingest_done (primary + cms) = 4
	if len(sentPayloads) != 4 {
		t.Fatalf("expected 4 message sends, got %d: %+v", len(sentPayloads), sentPayloads)
	}
	if sentPayloads[0]["_token"] != "tok_ww_cms_corp" || sentPayloads[0]["agentid"] != "1000088" || sentPayloads[0]["touser"] != "CMSUser" {
		t.Fatalf("unexpected first push payload: %+v", sentPayloads[0])
	}
	if sentPayloads[1]["_token"] != "tok_ww_primary" || sentPayloads[1]["agentid"] != "1000001" {
		t.Fatalf("expected pan_auth only on primary, got %+v", sentPayloads[1])
	}
}

func TestExtraAppCallbackVerification(t *testing.T) {
	rawKey := bytes.Repeat([]byte{0x42}, 32)
	aesKey := strings.TrimRight(base64.StdEncoding.EncodeToString(rawKey), "=")
	extraAccess := strings.Repeat("z", 40)

	cfg := Config{
		Enabled:             false,
		CallbackAccessToken: strings.Repeat("a", 40),
		ExtraApps: []ExtraApp{
			{
				ID:                  "corp2",
				Name:                "第二企业",
				Enabled:             true,
				CorpID:              "ww_second_corp",
				AgentID:             "1000099",
				Secret:              "sec2",
				CallbackEnabled:     true,
				Token:               "cb_sig_tok_2",
				EncodingAESKey:      aesKey,
				CallbackAccessToken: extraAccess,
			},
		},
	}

	h := NewHandler(nil, nil, func(context.Context) (Config, error) { return cfg, nil })
	enc := testEncryptWeCom(rawKey, "ww_second_corp", []byte("hello-corp2"))
	ts, nonce := "1700000001", "nonce2"
	sig := Signature("cb_sig_tok_2", ts, nonce, enc)

	q := url.Values{
		"access_token":  {extraAccess},
		"timestamp":     {ts},
		"nonce":         {nonce},
		"msg_signature": {sig},
		"echostr":       {enc},
	}
	req := httptest.NewRequest(http.MethodGet, "/callbacks/wecom/corp2?"+q.Encode(), nil)
	rec := httptest.NewRecorder()
	h.ServeAppHTTP(rec, req, "corp2")

	if rec.Code != http.StatusOK || rec.Body.String() != "hello-corp2" {
		t.Fatalf("expected 200 hello-corp2, got %d %q", rec.Code, rec.Body.String())
	}
}

func TestCMSForwardAppBlocksMenuSync(t *testing.T) {
	calledHTTP := false
	cfg := Config{
		Enabled:             true,
		CallbackAccessToken: strings.Repeat("a", 40),
		ExtraApps: []ExtraApp{
			{
				ID:              "cms_wecom",
				Name:            "Cloud Media Sync",
				Mode:            "cms_forward",
				Enabled:         true,
				CorpID:          "ww_cms_corp",
				AgentID:         "1000099",
				Secret:          "sec_cms",
				ForwardURL:      "http://qise.vip:9527/api/wx/message?source=wx",
				DisableMenuSync: true,
				MenuEnabled:     true, // Even if maliciously/accidentally set, SyncMenuForApp MUST refuse!
				MenuOrganize:    true,
			},
		},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("cms_forward config should validate cleanly: %v", err)
	}
	h := NewHandler(nil, nil, func(context.Context) (Config, error) { return cfg, nil })
	h.HTTP = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calledHTTP = true
			t.Fatalf("SyncMenuForApp MUST NOT call WeCom menu API on CMS app: %s", r.URL.String())
			return nil, nil
		}),
	}
	if err := h.SyncMenuForApp(context.Background(), "cms_wecom"); err == nil {
		t.Fatalf("expected SyncMenuForApp to reject cms_forward app")
	}
	if calledHTTP {
		t.Fatalf("expected zero HTTP calls when menu sync is blocked")
	}
}
