package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestOrganizationRecordsOmitsSupersededPlanAndExecution(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	media := MediaEntry{ID: "stable", RemoteID: "episode", Name: "Dream.S01E02.mkv", RemotePath: "电视剧/国产剧/醉梦/Dream.S01E02.mkv"}
	old := MediaLink{RemoteID: media.RemoteID, Kind: "movie", TMDBID: 279923, OutputPath: "/library/电影/Che.strm"}
	current := MediaLink{RemoteID: media.RemoteID, Kind: "tv", TMDBID: 279923, Season: 1, Episode: 2, OutputPath: "/library/电视剧/醉梦/S01E02.strm"}
	if err := st.PutMedia(ctx, media); err != nil {
		t.Fatal(err)
	}
	if err := st.PutLink(ctx, current); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []struct {
		id   string
		link MediaLink
	}{{"old", old}, {"corrected", current}} {
		item := organizationItem{Media: media, Link: entry.link}
		raw, _ := json.Marshal(organizationPlan{Items: []organizationItem{item}})
		job := &TransferJob{ID: entry.id, Status: "completed", Source: "manual", Actual: raw}
		if err := st.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
		if err := st.UpdateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]organizationItem{"item": item})
		if err := st.PutExecution(ctx, Execution{ID: "organize:" + entry.id + ":" + media.RemoteID, Kind: "organize", Status: "completed", Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	rows, total, err := st.OrganizationRecords(ctx, RecordFilter{})
	if err != nil || total != 1 || rows[0].Kind != "tv" || rows[0].Episode != 2 {
		t.Fatalf("superseded result visible: %+v %d %v", rows, total, err)
	}
}

func TestOrganizationRecordsHistoryPaginationAndSecretProjection(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	for i := 0; i < 510; i++ {
		id := fmt.Sprint(i)
		raw, _ := json.Marshal(map[string]any{"content": "https://gateway/direct?sig=TOPSECRET", "config": map[string]string{"token": "TOPSECRET"}, "item": organizationItem{Media: MediaEntry{ID: "play-" + id, RemoteID: id, Name: "Film" + id}, Link: MediaLink{RemoteID: id, SourcePath: "/pending/" + id, OutputPath: "/output/" + id, Mode: "hardlink", VersionGroup: "movie:603:0:0-0:"}}})
		if err := st.PutExecution(ctx, Execution{ID: "organize:job:" + id, Kind: "organize", Status: "completed", Body: raw}); err != nil {
			t.Fatal(err)
		}
	}
	records, total, err := st.OrganizationRecords(ctx, RecordFilter{Status: "success", Limit: 25, Offset: 500})
	if err != nil || total != 510 || len(records) != 10 {
		t.Fatalf("%d %d %v", len(records), total, err)
	}
	raw, _ := json.Marshal(records)
	if strings.Contains(string(raw), "TOPSECRET") || records[0].Mode != "hardlink" || !strings.HasPrefix(records[0].FileID, "play-") {
		t.Fatalf("unsafe or incomplete records: %s", raw)
	}
	records, total, err = st.OrganizationRecords(ctx, RecordFilter{Search: "/output/509"})
	if err != nil || total != 1 || records[0].RemoteID != "509" {
		t.Fatalf("search %v %d %v", records, total, err)
	}
}

func TestOrganizationRecordsCollapsesRepeatedAttemptsButKeepsVersions(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	put := func(id, output, version string) {
		raw, _ := json.Marshal(map[string]any{"item": organizationItem{
			Media: MediaEntry{ID: "play-" + id, RemoteID: id, Name: "Show.S01E98.mkv"},
			Link:  MediaLink{RemoteID: id, OutputPath: output, VersionGroup: version, Kind: "tv", TMDBID: 1, Season: 1, Episode: 98, EpisodeEnd: 98, Quality: Quality{Resolution: 1080}},
		}})
		if err := st.PutExecution(ctx, Execution{ID: "organize:job-" + id + ":" + id, Kind: "organize", Status: "completed", Body: raw}); err != nil {
			t.Fatal(err)
		}
	}
	put("retry-1", "/library/Show/S01E98-1080.strm", "tv:1:1:98-98:1080")
	put("retry-2", "/library/Show/S01E98-1080-duplicate.strm", "tv:1:1:98-98:1080")
	put("quality-4k", "/library/Show/S01E98-2160.strm", "tv:1:1:98-98:2160")
	rows, total, err := st.OrganizationRecords(ctx, RecordFilter{Limit: 100})
	if err != nil || total != 2 || len(rows) != 2 {
		t.Fatalf("repeated attempts were not collapsed while versions were retained: rows=%+v total=%d err=%v", rows, total, err)
	}
}

func TestOrganizationRecordsHidesUnpublishedSHA1Duplicate(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	existing := MediaEntry{ID: "play-existing", RemoteID: "existing", Name: "Show.S01E98.mkv", SHA1: "same-content", STRMPath: "/pending/existing.strm"}
	duplicate := MediaEntry{ID: "play-duplicate", RemoteID: "duplicate", Name: "Show.S01E98.mkv", SHA1: "SAME-CONTENT", STRMPath: "/pending/duplicate.strm"}
	for _, m := range []MediaEntry{existing, duplicate} {
		if err := st.PutMedia(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.PutLink(ctx, MediaLink{RemoteID: existing.RemoteID, OutputPath: "/library/Show/S01E98.strm", VersionGroup: "tv:1:1:98-98:", Kind: "tv", TMDBID: 1, Season: 1, Episode: 98}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutLink(ctx, MediaLink{RemoteID: duplicate.RemoteID, SourcePath: duplicate.STRMPath, Kind: "tv", TMDBID: 1, Season: 1, Episode: 98}); err != nil {
		t.Fatal(err)
	}
	rows, total, err := st.OrganizationRecords(ctx, RecordFilter{Limit: 100})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].RemoteID != existing.RemoteID {
		t.Fatalf("unpublished duplicate leaked into organization records: rows=%+v total=%d err=%v", rows, total, err)
	}
}

func TestOrganizationRecordsUnrecognizedFailuresAndSkippedFiles(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	for _, status := range []string{"waiting_match", "failed", "queued", "completed"} {
		id := status
		m := MediaEntry{ID: "play-" + id, RemoteID: id, Name: "Film", STRMPath: "/pending/" + id}
		l := MediaLink{RemoteID: id, SourcePath: m.STRMPath, IngestedAt: time.Now()}
		if err := st.PutMedia(ctx, m); err != nil {
			t.Fatal(err)
		}
		if err := st.PutLink(ctx, l); err != nil {
			t.Fatal(err)
		}
		ids, _ := json.Marshal([]string{id})
		j := TransferJob{ID: "job-" + id, Source: "local", Status: status, Expected: ids}
		if status == "failed" {
			j.Error = "Jellyfin 更新通知失败"
		}
		if err := st.CreateJob(ctx, &j); err != nil {
			t.Fatal(err)
		}
		if err := st.UpdateJob(ctx, &j); err != nil {
			t.Fatal(err)
		}
		if status == "completed" {
			p := organizationPlan{Items: []organizationItem{{Media: m, Link: l, Skip: "保留已有版本"}}}
			if err := st.PutSetting(ctx, "organize_plan:"+j.ID, p); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, state := range []string{"unrecognized", "failed", "queued", "skipped"} {
		rs, n, err := st.OrganizationRecords(ctx, RecordFilter{Status: state})
		if err != nil || n != 1 || len(rs) != 1 {
			t.Fatalf("%s %v %d %v", state, rs, n, err)
		}
		if state == "failed" && rs[0].Error == "" {
			t.Fatal("failure reason missing")
		}
	}
}

func TestOrganizationRecordRetainsInboxIDForLocalJobMapping(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	m := MediaEntry{ID: "play-child", RemoteID: "child", Name: "feature.strm", STRMPath: "/pending/feature.strm"}
	l := MediaLink{RemoteID: "child", InboxID: "parent-directory", SourcePath: "/pending/feature.strm", OutputPath: "/library/feature.strm", IngestedAt: time.Now()}
	if err := st.PutMedia(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := st.PutLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	ids, _ := json.Marshal([]string{"parent-directory"})
	j := TransferJob{ID: "job-parent", Source: "local", Status: "completed", Expected: ids}
	if err := st.CreateJob(ctx, &j); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateJob(ctx, &j); err != nil {
		t.Fatal(err)
	}
	records, total, err := st.OrganizationRecords(ctx, RecordFilter{Limit: 100})
	if err != nil || total != 1 || len(records) != 1 {
		t.Fatalf("records=%+v total=%d err=%v", records, total, err)
	}
	if records[0].RemoteID != "child" || records[0].InboxID != "parent-directory" || records[0].SourcePath != l.SourcePath || records[0].OutputPath != l.OutputPath {
		t.Fatalf("record mapping lost: %+v", records[0])
	}
}

func TestOrganizationRecordProjectsCompletedCloudJobFromInboxID(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	m := MediaEntry{ID: "play-cloud", RemoteID: "cloud-file", Name: "Film.mkv", RemotePath: "电影/Film.mkv", STRMPath: "/library/Film.strm"}
	l := MediaLink{RemoteID: m.RemoteID, InboxID: "cloud-stage", SourcePath: "/pending/Film.strm", OutputPath: m.STRMPath, Kind: "movie", TMDBID: 603, IngestedAt: time.Now()}
	if err := st.PutMedia(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := st.PutLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	j := TransferJob{ID: "cloud-job", Source: "web", Status: "completed", StageCID: "cloud-stage", Title: "Film"}
	if err := st.CreateJob(ctx, &j); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateJob(ctx, &j); err != nil {
		t.Fatal(err)
	}
	records, total, err := st.OrganizationRecords(ctx, RecordFilter{Search: j.ID})
	if err != nil || total != 1 || len(records) != 1 {
		t.Fatalf("records=%+v total=%d err=%v", records, total, err)
	}
	if records[0].TaskID != j.ID || records[0].ID != "job:"+j.ID+":"+m.RemoteID || records[0].Status != "success" {
		t.Fatalf("cloud task projection lost: %+v", records[0])
	}
}
