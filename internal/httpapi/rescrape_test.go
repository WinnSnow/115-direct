package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type rescrapeImages []byte

type pausedScrapeImage struct {
	http.RoundTripper
	started, resume chan struct{}
}

func (p *pausedScrapeImage) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, "/still2.jpg") {
		select {
		case p.started <- struct{}{}:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		select {
		case <-p.resume:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	return p.RoundTripper.RoundTrip(r)
}

func (img rescrapeImages) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "image.tmdb.org" {
		return nil, fmt.Errorf("unexpected image host")
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/jpeg"}}, Body: io.NopCloser(bytes.NewReader(img))}, nil
}

const rescrapeDir = "电视剧/国产剧/明日乐园 (2026)/Season 01"

func rescrapeTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	ctx, st := t.Context(), newFileTestStore(t)
	pass := rand.Text()
	auth, err := NewAuth("admin", pass, []byte(rand.Text()+rand.Text()), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	hash := auth.PasswordHash()
	auth.SetUserLookup(func(name string) (AuthUser, error) {
		return AuthUser{Username: name, Role: name, Enabled: name == "admin" || name == "viewer" || name == "operator", PasswordHash: hash}, nil
	})
	cfg := organize.DirectoryConfig{STRMPath: t.TempDir(), PendingPath: t.TempDir()}
	dir := filepath.Join(cfg.STRMPath, rescrapeDir)
	if err := os.MkdirAll(dir, 0750); err != nil {
		t.Fatal(err)
	}
	var episodes []tmdb.EpisodeDetails
	for n := 1; n <= 5; n++ {
		id := fmt.Sprintf("local-episode-%d", n)
		file := fmt.Sprintf("明日乐园 - S01E%02d - 第 %d 集.strm", n, n)
		path := filepath.Join(dir, file)
		if err := os.WriteFile(path, []byte("test"), 0640); err != nil {
			t.Fatal(err)
		}
		if err := st.PutMedia(ctx, store.MediaEntry{ID: "fixture-" + id, RemoteID: id, Name: strings.TrimSuffix(file, ".strm") + ".mkv", STRMPath: path}); err != nil {
			t.Fatal(err)
		}
		if err := st.PutLink(ctx, store.MediaLink{RemoteID: id, OutputPath: path, Mode: "copy", TitlePath: filepath.Dir(dir), Kind: "tv", TMDBID: 294484, Season: 1, Episode: n, EpisodeEnd: n, IngestedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
		episodes = append(episodes, tmdb.EpisodeDetails{Number: n, ID: int64(100 + n), Title: fmt.Sprintf("第 %d 集", n), Overview: "离线测试简介", StillPath: fmt.Sprintf("/still%d.jpg", n)})
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/294484":
			fmt.Fprint(w, `{"id":294484,"name":"明日乐园","seasons":[{"id":462276,"season_number":1}]}`)
		case "/tv/294484/season/1":
			writeJSON(w, 200, tmdb.SeasonDetails{ID: 462276, Number: 1, Title: "第一季", Episodes: episodes, PosterPath: "/season.jpg"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	var img bytes.Buffer
	if err := jpeg.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 2)), nil); err != nil {
		t.Fatal(err)
	}
	c := tmdb.New(func(context.Context) (string, error) { return "fixture", nil })
	c.Cache, c.BaseURL, c.ImageHTTP = st, upstream.URL, &http.Client{Transport: rescrapeImages(img.Bytes())}
	jobs := organize.NewService(st, nil, c, nil, cfg)
	return &Server{Store: st, Jobs: jobs, Auth: auth, TMDB: c, STRMRoot: cfg.STRMPath}, pass
}

func TestRescrapeRoutesAndRecovery(t *testing.T) {
	s, pw := rescrapeTestServer(t)
	h := s.Handler()
	var cookie *http.Cookie
	var csrf string
	login := func(name string) {
		r := httptest.NewRecorder()
		var err error
		csrf, err = s.Auth.Login(r, name, pw)
		if err != nil {
			t.Fatal(err)
		}
		cookie = r.Result().Cookies()[0]
	}
	call := func(method, path string, req any, token string, want int) []byte {
		t.Helper()
		raw, _ := json.Marshal(req)
		target := "/api/v1/organize/rescrape/" + path
		if path == "scrapes" {
			target = "/api/v1/organize/scrapes"
		}
		r := httptest.NewRequest(method, target, bytes.NewReader(raw))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		r.Header.Set("X-CSRF-Token", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s expected %d got %d: %s", path, want, w.Code, w.Body.String())
		}
		if method == "GET" && want == 200 && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("task status was cacheable")
		}
		return w.Body.Bytes()
	}
	req := organize.RescrapeRequest{Paths: []string{rescrapeDir}, Mode: "missing_images"}
	call("POST", "execute", req, "", 401)
	call("GET", "missing", nil, "", 401)
	call("GET", "scrapes", nil, "", 401)
	login("viewer")
	call("POST", "execute", req, csrf, 403)
	login("operator")
	call("POST", "preview", req, "", 403)
	call("POST", "preview", map[string]any{"all": true}, csrf, 400)
	call("POST", "execute", req, csrf, 400)
	var preview organize.RescrapePreview
	if err := json.Unmarshal(call("POST", "preview", req, csrf, 200), &preview); err != nil || preview.Files != 5 || !preview.SeasonFiles || preview.TitleFiles {
		t.Fatalf("%+v %v", preview, err)
	}
	req.Digest = preview.Digest
	call("POST", "execute", req, "", 403)
	s.MigrationReadOnly = true
	call("POST", "execute", req, csrf, 409)
	s.MigrationReadOnly = false
	queued := call("POST", "execute", req, csrf, 202)
	var job struct {
		ID     string                  `json:"id"`
		Status string                  `json:"status"`
		Result organize.RescrapeResult `json:"result"`
	}
	if json.Unmarshal(queued, &job) != nil || job.ID == "" || job.Status != "queued" || bytes.Contains(queued, []byte("expected")) {
		t.Fatalf("queue response %s", queued)
	}
	call("POST", "execute", req, csrf, 400)
	stored, err := s.Store.QueuedJobs(t.Context())
	if err != nil || len(stored) != 1 || stored[0].Source != "rescrape" || len(stored[0].Expected) == 0 {
		t.Fatalf("persisted scope: %d %v", len(stored), err)
	}
	if err := s.Store.CreateJob(t.Context(), &store.TransferJob{ID: "unrelated", Source: "local", Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	call("GET", "unrelated", nil, "", 404)
	// Simulate a service restart after submission. Only the saved job survives.
	fresh := organize.NewService(s.Store, nil, s.TMDB, nil, s.Jobs.Defaults)
	s.Jobs = fresh
	pause := &pausedScrapeImage{s.TMDB.ImageHTTP.Transport, make(chan struct{}), make(chan struct{})}
	s.TMDB.ImageHTTP.Transport = pause
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fresh.Start(ctx)
	select {
	case <-pause.started:
	case <-time.After(5 * time.Second):
		t.Fatal("second image never started")
	}
	for _, endpoint := range []string{job.ID, "scrapes"} {
		data := call("GET", endpoint, nil, "", 200)
		for _, marker := range []string{`"files":1`, `"total":5`, "S01E02", "下载图片"} {
			if !bytes.Contains(data, []byte(marker)) || bytes.Contains(data, []byte(rescrapeDir)) || bytes.Contains(data, []byte("unrelated")) {
				t.Fatalf("bad live progress: %s", data)
			}
		}
	}
	close(pause.resume)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		data := call("GET", job.ID, nil, "", 200)
		if json.Unmarshal(data, &job) != nil || bytes.Contains(data, []byte("remote_ids")) || bytes.Contains(data, []byte("paths")) {
			t.Fatalf("status projection: %s", data)
		}
		if job.Status == "completed" || job.Status == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if job.Status != "completed" || job.Result.Images != 6 || job.Result.NFOs != 0 || job.Result.Files != 5 || job.Result.Total != 5 {
		t.Fatalf("worker: %+v", job)
	}
	if data := call("GET", "scrapes", nil, "", 200); !bytes.Contains(data, []byte(`"files":5`)) || !bytes.Contains(data, []byte(`"status":"completed"`)) {
		t.Fatalf("missing final result: %s", data)
	}
}

func TestRescrapeBrowserIsolated(t *testing.T) {
	if os.Getenv("RESCRAPE_BROWSER_TEST") != "1" {
		t.Skip("set RESCRAPE_BROWSER_TEST=1 after building web")
	}
	s, pw := rescrapeTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	s.Jobs.RefreshRescraped = func(_ context.Context, paths []string) (int, error) {
		return len(paths), nil
	}
	s.Jobs.Start(ctx)
	h, key := s.Handler(), rand.Text()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Local-Test") != key {
			w.WriteHeader(403)
			return
		}
		p := r.URL.Path
		switch {
		case !strings.HasPrefix(p, "/api/"), strings.HasPrefix(p, "/api/v1/session"), strings.HasPrefix(p, "/api/v1/organize/rescrape/"), p == "/api/v1/organize/scrapes", strings.HasPrefix(p, "/api/v1/files/strm"), p == "/api/v1/records/organization":
			h.ServeHTTP(w, r)
		case p == "/api/v1/dashboard":
			writeJSON(w, 200, map[string]any{"stats": map[string]any{}, "cookie_ok": true})
		case p == "/api/v1/settings/directories":
			writeJSON(w, 200, map[string]any{"strm_path": "/local", "pending_path": "/pending"})
		default:
			writeJSON(w, 200, map[string]any{"items": []string{}})
		}
	}))
	defer ts.Close()
	payload, _ := json.Marshal(map[string]string{"key": key, "password": pw, "base": ts.URL})
	cmd := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "web", "tests", "rescrape-smoke.mjs"))
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
