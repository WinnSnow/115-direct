package uploader

import (
	"testing"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

func TestMeterSpeedStallRetryAndConfirmation(t *testing.T) {
	now := time.Unix(100, 0)
	m := &transferMeter{channel: "cookie"}
	const mib = 1 << 20
	update := func(second, n int64) Progress {
		at := now.Add(time.Duration(second) * time.Second)
		m.update(pan115.UploadProgress{Bytes: n * mib, Total: 32 * mib, Multipart: true}, at)
		return m.snapshot(Progress{}, at)
	}
	update(0, 0)
	p := update(2, 10)
	if p.Method != "multipart" || p.Channel != "cookie" || p.Stage != "transferring" || p.BytesPerSecond != 5*mib || p.UploadedBytes != 10*mib {
		t.Fatal(p)
	}
	if stale := m.snapshot(Progress{}, now.Add(8*time.Second)); stale.BytesPerSecond != 0 || stale.UploadedBytes != 10*mib {
		t.Fatal(stale)
	}
	update(9, 16)
	update(10, 24)
	if reset := update(11, 16); reset.UploadedBytes != 16*mib || reset.BytesPerSecond != 0 {
		t.Fatal(reset)
	}
	if retry := update(13, 24); retry.UploadedBytes != 24*mib || retry.BytesPerSecond != 4*mib {
		t.Fatal(retry)
	}
	if final := update(15, 32); final.Stage != "confirming" || final.BytesPerSecond != 0 || final.UploadedBytes != final.TotalBytes {
		t.Fatal(final)
	}
}

func TestProgressForRapidAndReceiptRetry(t *testing.T) {
	s := New(nil, nil, Config{})
	now := time.Now()
	file := store.UploadTask{ID: "one", Size: 500, Channel: "cookie", Status: "uploading"}
	if p := s.Progress(file); p.Stage != "checking" || p.Method != "" || p.UploadedBytes != 0 {
		t.Fatal(p)
	}
	file.Status, file.RemoteID, file.FinishedAt = "retry", "record", &now
	if p := s.Progress(file); p.Stage != "registration_failed" || p.Method != "multipart" || p.UploadedBytes != file.Size || p.CompletedFiles != 0 {
		t.Fatal(p)
	}
	file.Status = "uploading"
	if p := s.Progress(file); p.Stage != "registering" || p.BytesPerSecond != 0 {
		t.Fatal(p)
	}
	file.Status, file.Rapid = "completed", true
	if p := s.Progress(file); p.Stage != "completed" || p.Method != "rapid" || p.CompletedFiles != 1 || p.BytesPerSecond != 0 {
		t.Fatal(p)
	}
	file.Channel, file.Rapid = "open_oauth", false
	if p := s.Progress(file); p.Method != "direct" {
		t.Fatal(p)
	}
	file.Size = pan115.OpenSingleUploadLimit + 1
	if p := s.Progress(file); p.Method != "multipart" {
		t.Fatal(p)
	}
}

func TestGroupProgressIsByteWeighted(t *testing.T) {
	files := map[string]Progress{
		"finished": {TotalBytes: 10, UploadedBytes: 10, CompletedFiles: 1, Stage: "completed", Method: "rapid"},
		"active":   {TotalBytes: 80, UploadedBytes: 20, BytesPerSecond: 7, Stage: "transferring", Method: "multipart"},
		"queued":   {TotalBytes: 10, Stage: "queued"},
	}
	ids := []string{"finished", "active", "queued"}
	p := GroupProgress(ids, files)
	if p == nil || p.Stage != "transferring" || p.TotalBytes != 100 || p.UploadedBytes != 30 || p.BytesPerSecond != 7 || p.CompletedFiles != 1 || p.Method != "multipart" {
		t.Fatal(p)
	}
	if GroupProgress(nil, files) != nil || GroupProgress([]string{"finished", "missing"}, files) != nil {
		t.Fatal("incomplete denominator")
	}
	files["active"] = Progress{TotalBytes: 80, UploadedBytes: 80, CompletedFiles: 1, Stage: "completed", Method: "multipart"}
	if p := GroupProgress(ids[:2], files); p.Stage != "completed" || p.Method != "mixed" || p.CompletedFiles != 2 || p.UploadedBytes != 90 {
		t.Fatal(p)
	}
}
