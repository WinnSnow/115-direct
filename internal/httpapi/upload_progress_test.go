package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/qbit"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/uploader"
)

type uploadFixtureTransport func(*http.Request) (*http.Response, error)

func (f uploadFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// The OSS SDK reads the request body in the real worker. Hold the second
// part open and query both authenticated views before completing the request.
func TestUploadProgressBothViews(t *testing.T) {
	const size = 65 << 20
	st := subTestStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "sample.mkv")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSetting(ctx, "115_open_oauth", pan115.OpenCredentials{AccessToken: "fixture"}); err != nil {
		t.Fatal(err)
	}
	up := uploader.New(st, nil, uploader.Config{})
	task, err := up.EnqueueCompletedFile(ctx, path, "sample.mkv", size, strings.Repeat("A", 40), strings.Repeat("B", 40), "42", "auto")
	if err != nil {
		t.Fatal(err)
	}
	qb := qbit.NewService(st, up, nil)
	torrent := &store.QBTask{Hash: "fixture", Status: "uploading", Progress: 100, UpSpeed: 12345, SizeBytes: size + 111, UploadTaskIDs: []string{task.ID}, TotalFiles: 1}
	if err := st.PutQBTask(ctx, torrent); err != nil {
		t.Fatal(err)
	}
	auth, err := NewAuth("admin", "test-password", []byte("test-key"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	login := httptest.NewRecorder()
	if _, err := auth.Login(login, "admin", "test-password"); err != nil {
		t.Fatal(err)
	}
	handler := (&Server{Store: st, Auth: auth, Upload: up, QB: qb}).Handler()
	type view struct {
		Progress uploader.Progress `json:"upload_progress"`
		Download float64           `json:"progress"`
		UpSpeed  int64             `json:"upspeed"`
	}
	load := func(endpoint string) view {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, endpoint, nil)
		req.AddCookie(login.Result().Cookies()[0])
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		var body struct{ Items, Tasks []view }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body.Items)+len(body.Tasks) != 1 {
			t.Fatalf("%s: %d %s", endpoint, w.Code, w.Body.String())
		}
		return append(body.Items, body.Tasks...)[0]
	}
	partial, resume := make(chan struct{}), make(chan struct{})
	up.OpenHTTP = &http.Client{Transport: uploadFixtureTransport(func(req *http.Request) (*http.Response, error) {
		var body string
		switch {
		case req.URL.Path == "/open/upload/init":
			body = `{"state":true,"data":{"status":1,"file_id":"remote","pick_code":"pick","bucket":"fixture-bucket","object":"fixture-object"}}`
		case req.URL.Path == "/open/upload/get_token":
			body = `{"state":true,"data":{"AccessKeyId":"id","AccessKeySecret":"key","SecurityToken":"stub","Endpoint":"https://oss.fixture.invalid"}}`
		case req.Method == "POST" && req.URL.Query().Has("uploads"):
			body = `<InitiateMultipartUploadResult><Bucket>fixture-bucket</Bucket><Key>fixture-object</Key><UploadId>fixture-id</UploadId></InitiateMultipartUploadResult>`
		case req.Method == "PUT":
			if req.URL.Query().Get("partNumber") == "2" {
				// Allow a sampling interval to pass before exposing progress.
				time.Sleep(300 * time.Millisecond)
				if _, err := io.CopyN(io.Discard, req.Body, 4<<20); err != nil {
					return nil, err
				}
				close(partial)
				select {
				case <-resume:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			if _, err := io.Copy(io.Discard, req.Body); err != nil {
				return nil, err
			}
		case req.Method == "POST":
			body = `<CompleteMultipartUploadResult><ETag>done</ETag></CompleteMultipartUploadResult>`
		default:
			return nil, fmt.Errorf("unexpected upload request %s", req.Method)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Etag": []string{"etag"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	up.Start(ctx)
	select {
	case <-partial:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	local := load("/api/v1/uploads")
	parent := load("/api/v1/qb/tasks?status=uploading")
	for _, p := range []uploader.Progress{local.Progress, parent.Progress} {
		if p.Method != "multipart" || p.Stage != "transferring" || p.UploadedBytes != 20<<20 || p.TotalBytes != size || p.Channel != "open_oauth" || p.CompletedFiles != 0 || p.BytesPerSecond <= 0 || p.BytesPerSecond == torrent.UpSpeed {
			t.Fatalf("live progress: %+v", p)
		}
	}
	if parent.Download != 100 || parent.UpSpeed != 12345 {
		t.Fatal(parent)
	}
	close(resume)
	for {
		stored, err := st.GetUploadTask(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.Status == "retry" {
			t.Fatal(stored.Error)
		}
		if stored.Status == "completed" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	for _, p := range []uploader.Progress{load("/api/v1/uploads").Progress, load("/api/v1/qb/tasks").Progress} {
		if p.Stage != "completed" || p.Method != "multipart" || p.UploadedBytes != size || p.BytesPerSecond != 0 || p.CompletedFiles != 1 {
			t.Fatalf("finished progress: %+v", p)
		}
	}
}
