package qbit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/store"
)

func TestQBNoticeTransitions(t *testing.T) {
	now := time.Now()
	down := store.QBTask{Hash: "abc", Status: "downloading"}
	upload := store.QBTask{Hash: down.Hash, CompletedAt: &now, Status: "uploading", UploadTaskIDs: []string{"a", "b"}}
	uploaded := upload
	uploaded.Status, uploaded.UploadedAt = "uploaded", &now
	wait := down
	wait.QBState = "stalledDL"
	lost := down
	lost.QBState = "missingFiles"
	retry := upload
	retry.Error = "failure /mnt/private/server"
	missing := store.QBTask{Hash: "abc", Status: "failed", CompletedAt: &now, Error: "在挂载目录 /private 未找到可上传的视频文件"}
	for _, tc := range []struct {
		from, to  store.QBTask
		cat, part string
	}{
		{down, wait, "", ""},
		{down, lost, "download_fail", "文件缺失"},
		{lost, lost, "", ""},
		{down, upload, "qb_download_done", "已加入 115 上传队列"},
		{upload, upload, "", ""},
		{upload, retry, "download_fail", "重试上传"},
		{retry, retry, "", ""},
		{retry, upload, "", ""},
		{down, missing, "download_fail", "未找到可上传的视频"},
		{missing, missing, "", ""},
		{missing, upload, "", ""},
		{upload, uploaded, "qb_upload_done", "已上传至 115"},
		{uploaded, uploaded, "", ""},
	} {
		got := taskNotices(tc.from, tc.to)
		if tc.cat == "" {
			if len(got) != 0 {
				t.Fatalf("unexpected notice %v", got)
			}
			continue
		}
		if len(got) != 1 || got[0].category != tc.cat || !strings.Contains(got[0].title+got[0].detail, tc.part) || strings.Contains(got[0].detail, "private") {
			t.Fatalf("expected %s %s got %+v", tc.cat, tc.part, got)
		}
	}
}

func TestQBSyncNoticesPersistAndRecover(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	const hash = "7b03cf96e7ac4d5b2f3dcd72bb346a9c15cc6756"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/auth/login") {
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "test", Path: "/"})
			w.WriteHeader(204)
			return
		}
		_ = json.NewEncoder(w).Encode([]TorrentInfo{{Name: "Tulsa King", Hash: hash, State: "uploading", Progress: 1.0, Tags: "115-direct", TotalSize: 5}})
	}))
	defer server.Close()
	s := NewService(st, nil, nil)
	if _, err := s.SaveConfig(ctx, Config{Enabled: true, URL: server.URL, Tag: "115-direct", RemoteDownloadDir: "/downloads", LocalDownloadDir: t.TempDir(), Username: "user", Password: "test"}); err != nil {
		t.Fatal(err)
	}
	sub := &store.RSSSubscription{ID: "show", TMDBKind: "tv", TMDBID: 123, TMDBTitle: "塔尔萨之王"}
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	if err := st.PutRSSItem(ctx, &store.RSSItem{ID: "ri-1", InfoHash: hash, SubscriptionID: sub.ID, Season: 4, Episode: 10, QualityLabel: "2160p H.265"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"up-1", "up-2"} {
		if err := st.CreateUploadTask(ctx, &store.UploadTask{ID: id, Filename: id + ".mkv", LocalPath: "/test/" + id, SHA1: id, Status: "queued"}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	if err := st.PutQBTask(ctx, &store.QBTask{Hash: hash, Title: "Tulsa King", Status: "uploading", SubscriptionID: sub.ID, CompletedAt: &now, UploadTaskIDs: []string{"up-1", "up-2"}}); err != nil {
		t.Fatal(err)
	}
	if !s.IsManagedUpload(ctx, "up-1") || s.IsManagedUpload(ctx, "up-3") {
		t.Fatal("wrong upload owner")
	}
	var messages []string
	capture := func(_ context.Context, cat, key string, msg notice.Message) {
		body := msg.Body
		if !s.syncMu.TryLock() {
			t.Fatal("qB sync lock held during delivery")
		}
		s.syncMu.Unlock()
		if !strings.HasPrefix(body, "《塔尔萨之王》第 4 季第 10 集 · 4K") || strings.Contains(body, "secret") {
			t.Fatal(body)
		}
		job, err := st.GetQBTask(ctx, hash)
		if err != nil || (cat == "qb_upload_done" && job.UploadedAt == nil) || (cat == "download_fail" && job.Error == "") {
			t.Fatal("not persisted")
		}
		if (msg.Artwork.TMDBID == 123) != (cat == "qb_upload_done") {
			t.Fatalf("unexpected artwork for %s: %+v", cat, msg.Artwork)
		}
		messages = append(messages, cat)
	}
	s.Alert = capture
	update := func(id, status, msg string) {
		ut, err := st.GetUploadTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		ut.Status, ut.Error = status, msg
		if err := st.UpdateUploadTask(ctx, ut); err != nil {
			t.Fatal(err)
		}
	}
	syncTasks := func(want int) {
		t.Helper()
		if _, err := s.Sync(ctx); err != nil {
			t.Fatal(err)
		}
		if len(messages) != want {
			t.Fatalf("wanted %d, got %v", want, messages)
		}
	}
	update("up-1", "completed", "")
	syncTasks(0)
	update("up-2", "retry", "upload failed /secret/path")
	syncTasks(1)
	s = NewService(st, nil, nil)
	s.Alert = capture
	syncTasks(1)
	update("up-2", "completed", "")
	syncTasks(2)
	syncTasks(2)
	if strings.Join(messages, ",") != "download_fail,qb_upload_done" {
		t.Fatal(messages)
	}
}
