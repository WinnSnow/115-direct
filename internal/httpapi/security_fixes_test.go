package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/uploader"
	"golang.org/x/crypto/bcrypt"
)

type rollbackPan struct {
	cookie     string
	rejectNext bool
}

func (p *rollbackPan) SetCookie(cookie string) error { p.cookie = cookie; return nil }
func (p *rollbackPan) Check(context.Context) error {
	if p.rejectNext {
		return errors.New("expired cookie")
	}
	return nil
}
func (p *rollbackPan) StartQR(context.Context) (*pan115.QRSession, error)       { return nil, nil }
func (p *rollbackPan) PollQR(context.Context, string) (*pan115.QRStatus, error) { return nil, nil }
func (p *rollbackPan) List(context.Context, string) ([]pan115.Entry, error)     { return nil, nil }
func (p *rollbackPan) Mkdir(context.Context, string, string) (string, error)    { return "", nil }
func (p *rollbackPan) Copy(context.Context, string, ...string) error            { return nil }
func (p *rollbackPan) Move(context.Context, string, ...string) error            { return nil }
func (p *rollbackPan) Rename(context.Context, string, string) error             { return nil }
func (p *rollbackPan) Delete(context.Context, ...string) error                  { return nil }
func (p *rollbackPan) SnapshotShare(context.Context, string, string) (*pan115.ShareSnapshot, error) {
	return nil, nil
}
func (p *rollbackPan) ReceiveShare(context.Context, *pan115.ShareSnapshot, string, string) error {
	return nil
}
func (p *rollbackPan) DownloadURL(context.Context, string, string) (string, map[string]string, error) {
	return "", nil, nil
}

func TestOperatorCannotModifyAdminRoutesAndUnknownAPIReturnsJSON404(t *testing.T) {
	st := newFileTestStore(t)
	dataDir := t.TempDir()
	uploadDir := t.TempDir()
	auth, err := NewAuth("admin", "admin-password", []byte("01234567890123456789012345678901"), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	adminHash := auth.PasswordHash()
	opHash, _ := bcrypt.GenerateFromPassword([]byte("operator-password"), bcrypt.DefaultCost)
	_ = st.EnsureUser(context.Background(), "admin", adminHash, "admin")
	_ = st.CreateUser(context.Background(), store.User{Username: "operator", PasswordHash: string(opHash), Role: "operator", Enabled: true})
	auth.SetUserLookup(func(username string) (AuthUser, error) {
		u, err := st.GetUser(context.Background(), username)
		if err != nil {
			return AuthUser{}, err
		}
		return AuthUser{Username: u.Username, PasswordHash: u.PasswordHash, Role: u.Role, Enabled: u.Enabled}, nil
	})
	pan := &rollbackPan{cookie: "UID=good;CID=1;SEID=2"}
	_ = st.PutSetting(context.Background(), "pan", map[string]string{"cookie": pan.cookie})
	s := &Server{
		Store:   st,
		Auth:    auth,
		Pan:     pan,
		DataDir: dataDir,
		Upload:  uploader.New(st, pan, uploader.Config{Enabled: false, LocalDir: uploadDir}),
	}
	h := s.Handler()

	// Operator session
	opLogin := httptest.NewRecorder()
	opCSRF, err := auth.Login(opLogin, "operator", "operator-password")
	if err != nil {
		t.Fatal(err)
	}
	opCookie := opLogin.Result().Cookies()[0]
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPut, "/api/v1/settings/proxy", `{"enabled":false}`},
		{http.MethodPost, "/api/v1/115/cookie", `{"cookie":"UID=bad"}`},
		{http.MethodGet, "/api/v1/115/qr/test-id", ``},
		{http.MethodPut, "/api/v1/upload/settings", `{"enabled":true,"local_dir":"` + uploadDir + `"}`},
		{http.MethodPost, "/api/v1/wecom/callback-url", `{}`},
		{http.MethodDelete, "/api/v1/115/open/oauth", `{}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.AddCookie(opCookie)
		if tc.method != http.MethodGet {
			req.Header.Set("X-CSRF-Token", opCSRF)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("operator allowed on %s %s: status=%d body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// Admin session: test upload dir rejects DataDir & saveCookie rollback & pipe username
	adLogin := httptest.NewRecorder()
	adCSRF, err := auth.Login(adLogin, "admin", "admin-password")
	if err != nil {
		t.Fatal(err)
	}
	adCookie := adLogin.Result().Cookies()[0]

	req := httptest.NewRequest(http.MethodPut, "/api/v1/upload/settings", strings.NewReader(`{"enabled":true,"local_dir":"`+dataDir+`"}`))
	req.AddCookie(adCookie)
	req.Header.Set("X-CSRF-Token", adCSRF)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("upload dir overlapping DataDir accepted: %d %s", w.Code, w.Body.String())
	}

	// Directory containing master.key should also be rejected
	keyDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(keyDir, "master.key"), []byte("k"), 0o600)
	req = httptest.NewRequest(http.MethodPut, "/api/v1/upload/settings", strings.NewReader(`{"enabled":true,"local_dir":"`+keyDir+`"}`))
	req.AddCookie(adCookie)
	req.Header.Set("X-CSRF-Token", adCSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("upload dir containing master.key accepted: %d %s", w.Code, w.Body.String())
	}

	// Failed cookie check rolls back active in-memory cookie
	pan.rejectNext = true
	req = httptest.NewRequest(http.MethodPost, "/api/v1/115/cookie", strings.NewReader(`{"cookie":"UID=broken"}`))
	req.AddCookie(adCookie)
	req.Header.Set("X-CSRF-Token", adCSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on rejected cookie: %d %s", w.Code, w.Body.String())
	}
	if pan.cookie != "UID=good;CID=1;SEID=2" {
		t.Fatalf("active cookie was not rolled back: got %q", pan.cookie)
	}

	// Username containing '|' must be rejected
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users", strings.NewReader(`{"username":"bad|name","password":"strong-password","role":"operator"}`))
	req.AddCookie(adCookie)
	req.Header.Set("X-CSRF-Token", adCSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("pipe username accepted: %d %s", w.Code, w.Body.String())
	}

	// Unknown /api/* path must return 404 JSON, not 200 HTML
	req = httptest.NewRequest(http.MethodGet, "/api/v1/does-not-exist", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("unknown API fallback: status=%d ct=%q body=%s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
}
