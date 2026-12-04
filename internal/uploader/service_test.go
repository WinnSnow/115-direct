package uploader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
)

type stubPanUploader struct {
	calls int
}

func (p *stubPanUploader) SetCookie(string) error                              { return nil }
func (p *stubPanUploader) Check(context.Context) error                         { return nil }
func (p *stubPanUploader) StartQR(context.Context) (*pan115.QRSession, error)  { return nil, nil }
func (p *stubPanUploader) PollQR(context.Context, string) (*pan115.QRStatus, error) {
	return nil, nil
}
func (p *stubPanUploader) List(context.Context, string) ([]pan115.Entry, error) { return nil, nil }
func (p *stubPanUploader) Mkdir(context.Context, string, string) (string, error) {
	return "", nil
}
func (p *stubPanUploader) Copy(context.Context, string, ...string) error     { return nil }
func (p *stubPanUploader) Move(context.Context, string, ...string) error     { return nil }
func (p *stubPanUploader) Rename(context.Context, string, string) error      { return nil }
func (p *stubPanUploader) Delete(context.Context, ...string) error           { return nil }
func (p *stubPanUploader) SnapshotShare(context.Context, string, string) (*pan115.ShareSnapshot, error) {
	return nil, nil
}
func (p *stubPanUploader) ReceiveShare(context.Context, *pan115.ShareSnapshot, string, string) error {
	return nil
}
func (p *stubPanUploader) DownloadURL(context.Context, string, string) (string, map[string]string, error) {
	return "", nil, nil
}
func (p *stubPanUploader) Upload(ctx context.Context, localPath, parentID, filename string) (*pan115.UploadResult, error) {
	p.calls++
	return &pan115.UploadResult{RemoteID: "remote-1", PickCode: "pick-1", SHA1: "ABC", Size: 5, Rapid: true}, nil
}

func TestAutoChannelFallsBackToCookieWhenOpenOAuthFails(t *testing.T) {
	root := t.TempDir()
	vault, err := secure.LoadOrCreate(filepath.Join(root, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(root, "db"), vault)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.PutSetting(context.Background(), "115_open_oauth", pan115.OpenCredentials{
		ClientID:    "cid",
		AccessToken: "expired-token",
		ExpiresAt:   time.Now().Add(-time.Hour).Unix(),
	})
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"state":false,"error":"unauthorized"}`))
	}))
	defer badServer.Close()

	sample := filepath.Join(root, "movie.mkv")
	if err := os.WriteFile(sample, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	pan := &stubPanUploader{}
	svc := New(st, pan, Config{Enabled: true, LocalDir: root, TargetCID: "42", Channel: "auto"})
	svc.OpenHTTP = badServer.Client()
	task := &store.UploadTask{ID: "t1", LocalPath: sample, TargetCID: "42", Filename: "movie.mkv", Channel: "auto"}
	res, ch, err := svc.upload(context.Background(), task)
	if err != nil {
		t.Fatalf("expected cookie fallback, got err: %v", err)
	}
	if ch != "cookie" || res.RemoteID != "remote-1" || pan.calls != 1 {
		t.Fatalf("unexpected fallback result: ch=%s res=%+v calls=%d", ch, res, pan.calls)
	}
}
