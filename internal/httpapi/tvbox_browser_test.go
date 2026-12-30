package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/tvbox"
)

// TestMOVBrowserIsolated exercises the embedded UI against real session,
// CSRF, settings and TVBox handlers with a fresh, throwaway database.
// Run explicitly after an isolated web build; never take a live server URL.
func TestMOVBrowserIsolated(t *testing.T) {
	if os.Getenv("MOV_BROWSER_TEST") != "1" {
		t.Skip("set MOV_BROWSER_TEST=1 after building the web UI")
	}
	st := newFileTestStore(t)
	pass := rand.Text()
	auth, err := NewAuth("admin", pass, []byte(rand.Text()+rand.Text()), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := tvbox.New(st, "http://gateway.test:9096")
	if err != nil {
		t.Fatal(err)
	}
	server := (&Server{Auth: auth, Store: st, TVBox: svc}).Handler()
	key := rand.Text()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-MOV-Test") != key {
			w.WriteHeader(403)
			return
		}
		p := r.URL.Path
		switch {
		case p == "/api/v1/dashboard":
			writeJSON(w, 200, map[string]any{"cookie_ok": true, "stats": map[string]any{}})
		case strings.HasPrefix(p, "/api/v1/tvbox"), strings.HasPrefix(p, "/api/v1/session"), !strings.HasPrefix(p, "/api/"):
			server.ServeHTTP(w, r)
		default:
			writeJSON(w, 200, map[string]any{"items": []string{}})
		}
	})
	ts := httptest.NewServer(h)
	defer ts.Close()
	input, err := json.Marshal(map[string]string{"key": key, "base": ts.URL, "password": pass})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "web", "tests", "mov-source-smoke.mjs"))
	cmd.Stdin = strings.NewReader(string(input))
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
