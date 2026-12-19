package wecom

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func TestWeComCommandsAndAlertCooldown(t *testing.T) {
	st := callbackStore(t)
	_ = st.PutSubscription(context.Background(), &store.ShareSubscription{
		ID:              "sub1",
		Name:            "沧元图",
		ShareURL:        "https://115.com/s/subabc",
		IntervalMinutes: 180,
		Enabled:         true,
		LastStatus:      "up_to_date",
	})
	cfg := Config{Enabled: true, CorpID: "corp", AgentID: "1001", Secret: "sec", AllowUsers: []string{"alice"}}
	h := NewHandler(st, organize.NewService(st, &messagePan{}, nil, nil, organize.DirectoryConfig{}), func(context.Context) (Config, error) { return cfg, nil })

	var mu sync.Mutex
	var sent []struct{ To, Content string }
	h.HTTP = &http.Client{Transport: messageTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"access_token":"tok","expires_in":7200}`
		if r.URL.Path == "/cgi-bin/message/send" {
			var payload struct {
				ToUser string `json:"touser"`
				Text   struct {
					Content string `json:"content"`
				} `json:"text"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			mu.Lock()
			sent = append(sent, struct{ To, Content string }{payload.ToUser, payload.Text.Content})
			mu.Unlock()
			body = `{"errcode":0}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}

	// 1. /状态 and /追更 commands.
	if !h.handleCommand(context.Background(), "alice", "/状态") {
		t.Fatal("/状态 should be handled")
	}
	if !h.handleCommand(context.Background(), "alice", "/追更") {
		t.Fatal("/追更 should be handled")
	}

	// 2. Alert cooldown deduplication for pan_auth.
	h.NotifyAlert(context.Background(), "pan_auth", "pan:auth", "凭证异常", "Cookie 已过期")
	h.NotifyAlert(context.Background(), "pan_auth", "pan:auth", "凭证异常", "Cookie 已过期")

	// 3. Interactive candidate confirmation out-of-range check.
	cands, _ := json.Marshal([]tmdb.Candidate{{Kind: "tv", ID: 229524, Title: "沧元图", Year: 2023}})
	job, err := st.CreateShareJob(context.Background(), &store.TransferJob{
		ID:       "jobwait1",
		Source:   "wecom",
		Sender:   "alice",
		ShareURL: "https://115.com/s/wait1",
		Status:   "queued",
		Title:    "沧元图",
	})
	if err != nil {
		t.Fatal(err)
	}
	job.Status = "waiting_match"
	job.Candidates = cands
	if err := st.UpdateJob(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if !h.handleCommand(context.Background(), "alice", "5") {
		t.Fatal("numeric reply should be handled")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 4 {
		t.Fatalf("expected 4 WeCom messages (status, subs, 1 deduped alert, out-of-range reply), got %d: %+v", len(sent), sent)
	}
	if !strings.Contains(sent[0].Content, "系统状态") {
		t.Fatalf("unexpected status reply: %s", sent[0].Content)
	}
	if !strings.Contains(sent[1].Content, "沧元图") {
		t.Fatalf("unexpected subs reply: %s", sent[1].Content)
	}
	if sent[2].To != "alice" || !strings.Contains(sent[2].Content, "凭证异常") {
		t.Fatalf("unexpected alert message: %+v", sent[2])
	}
	if !strings.Contains(sent[3].Content, "编号超出范围") {
		t.Fatalf("unexpected range reply: %s", sent[3].Content)
	}

	// Verify cooldown timestamp is present.
	h.mu.Lock()
	ts := h.alertCooldowns["pan:auth"]
	h.mu.Unlock()
	if time.Since(ts) > time.Minute {
		t.Fatalf("expected fresh alert cooldown timestamp, got %v", ts)
	}
}

func TestTransferAlertPreferences(t *testing.T) {
	cfg := Config{Enabled: true}
	extra := ExtraApp{Enabled: true}
	for _, cat := range []string{"qb_download_done", "qb_upload_done", "download_fail"} {
		if AlertEnabled(cfg, cat) != (cat == "download_fail") || AlertEnabled(extra.AsConfig(""), cat) {
			t.Fatalf("unexpected default for %s", cat)
		}
	}
	cfg.AlertOrganizeFail = boolPtr(false)
	if AlertEnabled(cfg, "download_fail") {
		t.Fatal("ignored previous failure opt-out")
	}
	cfg.NotifyQBDownloadDone = true
	extra.NotifyQBUploadDone = true
	extra.AlertDownloadFail = boolPtr(true)
	cfg.ExtraApps = []ExtraApp{extra}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var restored Config
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	child := restored.ExtraApps[0].AsConfig("")
	if !AlertEnabled(restored, "qb_download_done") || AlertEnabled(restored, "qb_upload_done") || !AlertEnabled(child, "qb_upload_done") || AlertEnabled(child, "qb_download_done") || !AlertEnabled(child, "download_fail") {
		t.Fatal("independent preferences lost")
	}
}

func TestNoticeRoutingAndAmbiguousReply(t *testing.T) {
	ctx := t.Context()
	st := callbackStore(t)
	cfg := Config{Enabled: true, CorpID: "primary", AgentID: "100", Secret: "stub", NotifyQBDownloadDone: true, ExtraApps: []ExtraApp{{ID: "backup", Name: "推送", Enabled: true, CorpID: "backup", AgentID: "101", Secret: "stub", NotifyQBUploadDone: true}}}
	h := NewHandler(st, organize.NewService(st, nil, nil, nil, organize.DirectoryConfig{}), func(context.Context) (Config, error) { return cfg, nil })
	var messages []string
	h.HTTP = &http.Client{Transport: messageTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"access_token":"stub","expires_in":7200}`
		if r.URL.Path == "/cgi-bin/message/send" {
			var payload struct {
				AgentID string `json:"agentid"`
				Text    struct{ Content string }
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			messages = append(messages, payload.AgentID+" "+payload.Text.Content)
			body = `{"errcode":0}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	h.NotifyAlert(ctx, "qb_download_done", "download", "qB 下载完成", "《塔尔萨之王》")
	h.NotifyAlert(ctx, "qb_upload_done", "upload", "已上传至 115", "《塔尔萨之王》")
	if len(messages) != 2 || messages[0] != "100 【115 Direct · qB 下载完成】\n《塔尔萨之王》" || messages[1] != "101 【115 Direct · 已上传至 115】\n《塔尔萨之王》" {
		t.Fatal(messages)
	}
	for _, id := range []string{"job111", "job222", "job333"} {
		job := &store.TransferJob{ID: id, Title: "沙丘", Source: "wecom", Sender: "alice", Status: "waiting_match", Candidates: json.RawMessage(`[{"id":841,"kind":"movie","title":"沙丘"}]`)}
		if id == "job333" {
			job.Sender = "bob"
		}
		if err := st.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
		if err := st.UpdateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	h.handleCommand(ctx, "alice", "1")
	h.handleCommand(ctx, "alice", "确认 job333 1")
	if len(messages) != 4 || !strings.Contains(messages[2], "确认 job111 1") || !strings.Contains(messages[2], "确认 job222 1") || strings.Contains(messages[2], "job333") || !strings.Contains(messages[3], "未找到匹配任务") {
		t.Fatal(messages)
	}
	if err := h.SendTestAlert(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(messages[4], "【115 Direct · 推送测试成功】\n主应用 · 全部成员") {
		t.Fatal(messages[4])
	}
}

func TestNamedSubscriptionsAndStatus(t *testing.T) {
	ctx := t.Context()
	st := callbackStore(t)
	checked := time.Date(2026, 12, 18, 17, 40, 0, 0, time.Local)
	sub := &store.ShareSubscription{ID: "s1", Name: "塔尔萨之王 · 4K", ShareURL: "https://example.invalid/secret", LastCheckedAt: &checked, LastStatus: "updated", IntervalMinutes: 60, Enabled: true}
	if err := st.PutSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	h := &Handler{Store: st}
	list := h.subscriptionsSnapshot(ctx)
	if !strings.Contains(list, "《塔尔萨之王》 · 4K · 已启用") || !strings.Contains(list, "17:40 · 有更新") || strings.Contains(list, "secret") {
		t.Fatal(list)
	}
	status := h.SystemStatus(ctx, "115 正常", 36)
	if !strings.Contains(status, "分享追更已启用 1/1 项") || !strings.Contains(status, "近期直链跳转 36 次") {
		t.Fatal(status)
	}
}

func TestUploadNoticeAudit(t *testing.T) {
	ctx := t.Context()
	st := callbackStore(t)
	cfg := Config{Enabled: true, AgentID: "100", Secret: "fixture-secret", AlertUsers: []string{"private-user"}}
	h := NewHandler(st, nil, func(context.Context) (Config, error) { return cfg, nil })
	sends := 0
	reply := ""
	h.HTTP = &http.Client{Transport: messageTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"access_token":"fixture-token","expires_in":7200}`
		if r.URL.Path == "/cgi-bin/message/send" {
			sends++
			body = reply
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	for _, tc := range []struct {
		response, expected string
	}{
		{"", "已跳过推送"},
		{`{"errcode":0}`, "接口已接受推送"},
		{`{"errcode":60020,"errmsg":"restricted"}`, "推送失败"},
		{`{"errcode":0,"invaliduser":"private-user"}`, "接收人无效"},
		{`{}`, "未确认接收消息"},
	} {
		reply = tc.response
		cfg.NotifyQBUploadDone = reply != ""
		h.NotifyAlert(ctx, "qb_upload_done", "upload:abcd", "已上传至 115", "《测试剧》第 1 季第 3 集 · 4K\nprivate-detail")
		entries, err := st.ListAudit(ctx, "wecom", 1)
		if err != nil || len(entries) != 1 {
			t.Fatal(entries, err)
		}
		got := entries[0].Message
		if !strings.Contains(got, tc.expected) || !strings.Contains(got, "测试剧") || strings.Contains(got, "private-") || strings.Contains(got, "fixture-") {
			t.Fatalf("audit=%q, expected %q", got, tc.expected)
		}
	}
	if sends != 4 {
		t.Fatalf("unexpected sends: %d", sends)
	}
}
