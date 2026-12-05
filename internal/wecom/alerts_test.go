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
