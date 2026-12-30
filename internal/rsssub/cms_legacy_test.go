package rsssub

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/local/115-direct/internal/store"
)

func seedLegacyCMS(t *testing.T, r *cmsRig) string {
	t.Helper()
	ctx, st := t.Context(), r.svc.Store
	q := &store.QBTask{Hash: strings.Repeat("c", 40), SubscriptionID: "manual", Status: "uploaded", Title: "Man on Fire S01", TotalFiles: 7, UploadedFiles: 7}
	for i := 1; i <= 7; i++ {
		id := fmt.Sprint(i)
		u := &store.UploadTask{ID: "up-" + id, RemoteID: "original-" + id, LocalPath: "/test/" + id, Status: "completed", SHA1: "sha-" + id}
		if err := st.CreateUploadTask(ctx, u); err != nil {
			t.Fatal(err)
		}
		j := &store.TransferJob{ID: "job-" + id, Source: "local", Status: "completed", TMDBID: 223386, TMDBKind: "tv", Title: "怒火救援"}
		if err := st.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
		if err := st.UpdateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
		m := r.link(i)
		m.ID, m.SHA1 = "media-"+id, u.SHA1
		if err := st.PutMedia(ctx, m); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"item": map[string]any{
			"media": m, "link": store.MediaLink{RemoteID: m.RemoteID}, "upload_archive": map[string]string{"original_id": u.RemoteID},
		}})
		if err := st.PutExecution(ctx, store.Execution{ID: "upload_archive:" + j.ID + ":" + u.RemoteID, Kind: "upload_archive", Status: "completed", Body: body}); err != nil {
			t.Fatal(err)
		}
		q.UploadTaskIDs = append(q.UploadTaskIDs, u.ID)
	}
	if err := st.PutQBTask(ctx, q); err != nil {
		t.Fatal(err)
	}
	return q.Hash
}

func TestCMSSyncLegacyRepairOnlyAfterConfirmedPreview(t *testing.T) {
	r := newCMSRig(t)
	hash := seedLegacyCMS(t, r)
	ctx := t.Context()
	r.hasSeven.Store(true)
	r.restart()
	r.list(0)
	opts, err := r.svc.LegacyCMSBatches(ctx)
	if err != nil || len(opts) != 1 || opts[0].Count != 7 || r.checks.Load() != 0 {
		t.Fatalf("legacy options: %v (%v)", opts, err)
	}
	preview, err := r.svc.RepairLegacyCMS(ctx, hash, "")
	if err != nil || preview.FileCount != 6 || preview.Confirm == "" || preview.Queued || !strings.Contains(preview.Title, "S01E01-E06") {
		t.Fatalf("bad preview: %+v err=%v", preview, err)
	}
	r.indexed.Store(1)
	if _, err := r.svc.RepairLegacyCMS(ctx, hash, preview.Confirm); err == nil {
		t.Fatal("accepted stale confirmation")
	}
	r.indexed.Store(0)
	if _, err := r.svc.RepairLegacyCMS(ctx, hash, "invalid"); err == nil {
		t.Fatal("accepted invalid confirmation")
	}
	r.list(0)
	if len(r.pan.shareCalls) != 0 || r.posts.Load() != 0 {
		t.Fatal("preview must not create or push shares")
	}
	accepted, err := r.svc.RepairLegacyCMS(ctx, hash, preview.Confirm)
	if err != nil || !accepted.Queued {
		t.Fatal("confirmation rejected", err)
	}
	duplicate, err := r.svc.RepairLegacyCMS(ctx, hash, preview.Confirm)
	if err != nil || duplicate.Queued {
		t.Fatal("duplicate confirmation accepted", err)
	}
	id := r.list(1)[0].ID
	r.step(id, "submitted")
	if len(r.pan.shareCalls) != 1 || len(r.pan.shareCalls[0]) != 6 || r.pan.shareCalls[0][5] != "archive-006" || r.posts.Load() != 1 {
		t.Fatal("unexpected historical files")
	}
}

func TestCMSSyncLegacyRejectsDriftOrOtherOwners(t *testing.T) {
	for _, mode := range []string{"changed", "subscription", "tracked", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			r := newCMSRig(t)
			ctx, st := t.Context(), r.svc.Store
			hash := seedLegacyCMS(t, r)
			switch mode {
			case "changed":
				if err := st.PutMedia(ctx, store.MediaEntry{ID: "media-3", RemoteID: "archive-003", SHA1: "changed"}); err != nil {
					t.Fatal(err)
				}
			case "subscription":
				q, err := st.GetQBTask(ctx, hash)
				if err != nil {
					t.Fatal(err)
				}
				q.SubscriptionID = "sub"
				if err := st.PutQBTask(ctx, q); err != nil {
					t.Fatal(err)
				}
			case "tracked":
				if err := st.TrackQBIngestUpload(ctx, hash, "up-1"); err != nil {
					t.Fatal(err)
				}
			case "disabled":
				r.cfg.CMSAutoSyncEnabled = false
				r.save()
			}
			if _, err := r.svc.RepairLegacyCMS(ctx, hash, ""); err == nil || r.checks.Load() != 0 {
				t.Fatal("unexpected preview or network access")
			}
			r.list(0)
		})
	}
}
