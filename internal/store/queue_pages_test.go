package store

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestQueuePagesBeyondLegacyLimits(t *testing.T) {
	st, ctx := testStore(t), t.Context()
	at := time.Now()
	for i := 0; i < 505; i++ {
		id := fmt.Sprintf("task-%03d", i)
		if err := st.PutQBTask(ctx, &QBTask{Hash: id, Status: "uploaded", CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := st.PutExecution(ctx, Execution{ID: id, Status: "completed", Body: json.RawMessage("{}")}); err != nil {
			t.Fatal(err)
		}
		if err := st.QueueReview(ctx, id, id, "test"); err != nil {
			t.Fatal(err)
		}
	}
	counts, err := st.QBTaskCounts(ctx)
	if err != nil || counts["uploaded"] != 505 {
		t.Fatalf("counts %v, err %v", counts, err)
	}
	qb, err := st.QBTasksPage(ctx, "uploaded", 25, 500)
	if err != nil || len(qb) != 5 || qb[4].Hash != "task-000" {
		t.Fatalf("tail %+v, err %v", qb, err)
	}
	if err := st.PutExecution(ctx, Execution{ID: "bad", Status: "failed", Error: "failed", Body: json.RawMessage("{}")}); err != nil {
		t.Fatal(err)
	}
	items, stats, err := st.ExecutionPage(ctx, RecordFilter{Limit: 25}, "task-000")
	if err != nil || stats.Offset != 500 || stats.All != 506 || stats.Failed != 1 || len(items) != 6 || items[5].ID != "task-000" {
		t.Fatalf("focus %+v, count=%d err=%v", stats, len(items), err)
	}
	reviews, stats, err := st.ReviewPage(ctx, RecordFilter{Status: "pending", Limit: 25, Offset: 500})
	if err != nil || stats.Attention != 505 || len(reviews) != 5 {
		t.Fatalf("reviews %+v, err %v", stats, err)
	}
}

func TestUploadPagesScopeBeforeCounting(t *testing.T) {
	st, ctx := testStore(t), t.Context()
	for i, status := range []string{"queued", "completed", "failed", "completed"} {
		id := fmt.Sprintf("up%d", i)
		owner := "alice"
		if i == 3 {
			owner = "bob"
		}
		if err := st.CreateUploadTask(ctx, &UploadTask{ID: id, Filename: id, LocalPath: "/private/" + id, SHA1: id, Status: status}); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateUploadSession(ctx, &UploadSession{ID: id, OwnerUsername: owner, UploadTaskID: id}); err != nil {
			t.Fatal(err)
		}
	}
	items, counts, err := st.UploadPage(ctx, "alice", false, "unfinished", 1, 1)
	if err != nil || counts.All != 3 || counts.Completed != 1 || counts.Failed != 1 || counts.Active != 1 || len(items) != 1 || items[0].ID != "up0" || items[0].LocalPath != "" {
		t.Fatalf("items=%+v counts=%+v err=%v", items, counts, err)
	}
	if ok, err := st.OwnsUpload(ctx, "alice", "up3"); err != nil || ok {
		t.Fatalf("cross-owner task %v: %v", ok, err)
	}
}

func TestJobRecordsNotLimitedToFirstUIPage(t *testing.T) {
	st, ctx := testStore(t), t.Context()
	job := &TransferJob{ID: "pack", Source: "web", Status: "completed"}
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	for ep := 1; ep <= 121; ep++ {
		name := fmt.Sprintf("沧元图.S01E%02d", ep)
		item := organizationItem{Link: MediaLink{Kind: "tv", TMDBID: 77, Season: 1, Episode: ep, RemoteID: name, OutputPath: name + ".strm"}}
		body, _ := json.Marshal(map[string]any{"item": item})
		if err := st.PutExecution(ctx, Execution{ID: "organize:pack:" + name, Kind: "organize", Status: "completed", Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := st.JobOrganizationRecords(ctx, job)
	if err != nil || len(all) != 121 {
		t.Fatalf("preview got %d: %v", len(all), err)
	}
	last, total, err := st.OrganizationRecords(ctx, RecordFilter{Limit: 50, Offset: 100})
	if err != nil || total != 121 || len(last) != 21 {
		t.Fatalf("page got %d/%d: %v", len(last), total, err)
	}
}

func TestRSSHistoryFiltersBeforePaging(t *testing.T) {
	st, ctx := testStore(t), t.Context()
	const sub = "sample"
	if err := st.PutRSSSubscription(ctx, &RSSSubscription{ID: sub, Name: "沧元图"}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	for n := 0; n < 215; n++ {
		status := "organized"
		if n%2 == 0 {
			status = "completed"
		}
		if n == 0 {
			status = "failed"
		}
		id := fmt.Sprintf("e%03d", n)
		if err := st.PutRSSItem(ctx, &RSSItem{ID: id, SubscriptionID: sub, InfoHash: id, Status: status, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	items, stats, err := st.RSSHistoryPage(ctx, sub, RecordFilter{Status: "organized", Limit: 25, Offset: 200})
	if err != nil || len(items) != 14 || stats.All != 215 || stats.Failed != 1 || stats.Total != 214 || items[13].ID != "e001" {
		t.Fatalf("history %+v, len=%d err=%v", stats, len(items), err)
	}
	items, stats, err = st.RSSHistoryPage(ctx, sub, RecordFilter{Status: "failed", Limit: 25})
	if err != nil || len(items) != 1 || stats.Total != 1 || items[0].ID != "e000" {
		t.Fatalf("failed %+v, len=%d err=%v", stats, len(items), err)
	}
}
