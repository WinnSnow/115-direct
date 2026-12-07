package pan115

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateShareAndUpdateDurationPassword(t *testing.T) {
	var sendFormFileIDs, updateDuration, updateRecvCode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/share/send":
			sendFormFileIDs = r.FormValue("file_ids")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"state": true,
				"errno": 0,
				"data": map[string]any{
					"share_code":     "swcreated999",
					"receive_code":   "rand",
					"share_url":      "https://115.com/s/swcreated999",
					"share_title":    "小城良方 (2026)",
					"share_duration": 1,
					"file_count":     29,
					"total_size":     85000000000,
				},
			})
		case "/share/updateshare":
			updateDuration = r.FormValue("share_duration")
			updateRecvCode = r.FormValue("receive_code")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"state": true,
				"errno": 0,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	origSend, origUpdate := shareSendEndpoint, shareUpdateEndpoint
	shareSendEndpoint = srv.URL + "/share/send"
	shareUpdateEndpoint = srv.URL + "/share/updateshare"
	defer func() {
		shareSendEndpoint = origSend
		shareUpdateEndpoint = origUpdate
	}()

	p := New()
	p.ConfigureHTTP(srv.Client())
	if err := p.SetCookie("UID=123456_A1_1796626000; CID=abcdef1234567890abcdef1234567890; SEID=0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatal(err)
	}

	// Reject invalid custom password cleanly
	if _, err := p.CreateShare(context.Background(), []string{"3578654710590080051"}, CreateShareOptions{ReceiveCode: "bad!"}); err == nil {
		t.Fatal("expected invalid receive_code error")
	}

	created, err := p.CreateShare(context.Background(), []string{"3578654710590080051", "3578654710590080051"}, CreateShareOptions{
		Duration:    -1,
		ReceiveCode: "2026",
	})
	if err != nil {
		t.Fatalf("CreateShare failed: %v", err)
	}
	if sendFormFileIDs != "3578654710590080051" {
		t.Fatalf("expected deduplicated file_ids, got %q", sendFormFileIDs)
	}
	if updateDuration != "-1" || updateRecvCode != "2026" {
		t.Fatalf("expected updateshare duration=-1 code=2026, got duration=%q code=%q", updateDuration, updateRecvCode)
	}
	if created.ShareURL != "https://115cdn.com/s/swcreated999?password=2026" || created.ShareDuration != -1 || created.FileCount != 29 {
		t.Fatalf("unexpected CreatedShare: %+v", created)
	}
	if !strings.Contains(created.ShareTitle, "小城良方") {
		t.Fatalf("unexpected ShareTitle: %+v", created)
	}
}

func TestAcceptShareProtocol(t *testing.T) {
	var gotAction string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotAction = r.FormValue("action")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"state":true,"errno":0,"error":""}`))
	}))
	defer ts.Close()

	orig := shareAllowProtocolEndpoint
	shareAllowProtocolEndpoint = ts.URL
	defer func() { shareAllowProtocolEndpoint = orig }()

	p := New()
	p.ConfigureHTTP(ts.Client())
	if err := p.SetCookie("UID=123456_A1_1796626000; CID=abcdef1234567890abcdef1234567890; SEID=0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatal(err)
	}

	if err := p.AcceptShareProtocol(context.Background()); err != nil {
		t.Fatalf("AcceptShareProtocol failed: %v", err)
	}
	if gotAction != "pubshare" {
		t.Fatalf("expected action=pubshare, got %q", gotAction)
	}
}
