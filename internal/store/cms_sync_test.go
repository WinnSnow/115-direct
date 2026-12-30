package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCMSSyncCheckpointPrivateAndAtomic(t *testing.T) {
	ctx, st := t.Context(), testStore(t)
	const link = "https://115cdn.com/s/private-share?password=abcd"
	const key = "cmssync:tv:123:S01E01"
	const second = "cmssync:tv:123:S01E02"
	input := &CMSSyncTask{ID: "one", Status: "queued", Title: "剧集", Data: CMSSyncData{ShareURL: link, RemoteIDs: []string{"secret-id"}}}
	if err := st.RegisterCMSSync(ctx, input, "", nil); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := st.db.QueryRowContext(ctx, "SELECT payload FROM cms_sync_tasks WHERE id=?", input.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "private-share") || strings.Contains(raw, "abcd") || json.Valid([]byte(raw)) {
		t.Fatal("plaintext link persisted")
	}
	task, err := st.CMSSyncTask(ctx, input.ID)
	if err != nil || task.Data.ShareURL != link {
		t.Fatal("encrypted checkpoint unavailable", err)
	}
	public, _ := json.Marshal(task)
	if strings.Contains(string(public), "private") || strings.Contains(string(public), "secret-id") {
		t.Fatal("payload exposed")
	}
	stale := *task
	task.Status = "sending"
	task.Data.SentAt = time.Now().UTC()
	task.Data.DedupKeys = []string{key}
	if err := st.SaveCMSSyncTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	stale.Status, stale.Data.SentAt, stale.Data.DedupKeys = "sending", time.Now().UTC(), []string{second}
	if err := st.SaveCMSSyncTask(ctx, &stale); !errors.Is(err, ErrCMSSyncConflict) {
		t.Fatal("accepted stale worker", err)
	}
	if ok, err := st.IsDedupActiveTTL(ctx, key, time.Hour); !ok || err != nil {
		t.Fatal("missing claim")
	}
	if ok, err := st.IsDedupActiveTTL(ctx, second, time.Hour); ok || err != nil {
		t.Fatal("uncommitted claim survived")
	}
	if err := st.MarkDedupTTL(ctx, key); err != nil {
		t.Fatal(err)
	}
	task.Status = "failed"
	if err := st.SaveCMSSyncTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.IsDedupActiveTTL(ctx, key, time.Hour); !ok || err != nil {
		t.Fatal("failure removed another sender's claim")
	}
}
