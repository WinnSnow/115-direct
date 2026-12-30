package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// The records, CSRF, preview and submission routes are real. Only TMDB is
// simulated; neither these tests nor the optional browser need a live account.
func correctionTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	ctx, st := t.Context(), newFileTestStore(t)
	password := rand.Text()
	auth, err := NewAuth("admin", password, []byte(rand.Text()+rand.Text()), time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	client := tmdb.New(func(context.Context) (string, error) { return "test", nil })
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/multi":
			switch q := r.URL.Query().Get("query"); q {
			case "人生一串":
				fmt.Fprint(w, `{"results":[{"id":81139,"name":"人生一串","media_type":"tv","first_air_date":"2018-06-20"}]}`)
			default:
				fmt.Fprint(w, `{"results":[]}`)
			}
		case "/tv/81139":
			fmt.Fprint(w, `{"id":81139,"name":"人生一串","first_air_date":"2018-06-20","original_language":"zh","genres":[{"id":99,"name":"纪录片"}],"seasons":[{"season_number":1,"air_date":"2018-06-20","episode_count":6},{"season_number":2,"air_date":"2019-07-10","episode_count":6},{"season_number":3,"air_date":"2021-11-17","episode_count":6},{"season_number":4,"name":"第 4 季","air_date":"2026-11-05","episode_count":8}]}`)
		case "/tv/81139/season/4":
			var episodes []tmdb.EpisodeDetails
			for i := 1; i <= 8; i++ {
				episodes = append(episodes, tmdb.EpisodeDetails{Number: i, Title: fmt.Sprintf("第四季测试集 %d", i)})
			}
			writeJSON(w, 200, tmdb.SeasonDetails{Number: 4, Episodes: episodes})
		case "/tv/81139/season/3":
			fmt.Fprint(w, `{"season_number":3,"episodes":[{"episode_number":1,"name":"第三季测试集 1"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	client.BaseURL = upstream.URL
	c := organize.DirectoryConfig{PendingPath: t.TempDir(), STRMPath: t.TempDir(), GatewayURL: "http://gateway.test"}
	secret := []byte(rand.Text())
	jobs := organize.NewService(st, nil, client, secret, c)
	for n := 1; n <= 8; n++ {
		id := fmt.Sprintf("episode%d", n)
		name := fmt.Sprintf("人生一串.The.Story.Of.Chuaner.S04E%02d.2026.2160p.Bilibili.WEB-DL.HDR.H265.AAC-ADWeb.mkv", n)
		path := filepath.Join(c.PendingPath, id+".strm")
		m := store.MediaEntry{ID: "play-" + id, RemoteID: id, Name: name, STRMPath: path, SHA1: "sha-" + id}
		content := fmt.Sprintf("%s/direct/%s?sig=%s&jellyfin_sig=%s\n", c.GatewayURL, m.ID, organize.SignMedia(secret, m.ID), organize.SignJellyfinRequest(secret, m.ID))
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if err := st.PutMedia(ctx, m); err != nil {
			t.Fatal(err)
		}
		if err := st.PutLink(ctx, store.MediaLink{RemoteID: id, SourcePath: path, Kind: "unknown", IngestedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
		ids, _ := json.Marshal([]string{id})
		j := &store.TransferJob{ID: "task-" + id, Source: "local", Status: "waiting_match", Expected: ids, StageCID: "上传", Title: name, Error: "TMDB 匹配置信度不足", Candidates: json.RawMessage(`[{"id":81139,"kind":"tv","title":"人生一串","year":2018,"score":75,"reasons":["片名相似 55/55","年份 2026→2018 0/25"],"unrelated":"not-for-projection"}]`)}
		if err := st.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
		if err := st.UpdateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	return &Server{Store: st, Auth: auth, Jobs: jobs, TMDB: client}, password
}

func TestSeasonSelectionRoutes(t *testing.T) {
	s, pass := correctionTestServer(t)
	login := httptest.NewRecorder()
	csrf, err := s.Auth.Login(login, "admin", pass)
	if err != nil {
		t.Fatal(err)
	}
	api := s.Handler()
	call := func(method, path string, data any, status int) []byte {
		t.Helper()
		body, _ := json.Marshal(data)
		req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(string(body)))
		req.AddCookie(login.Result().Cookies()[0])
		req.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	var records struct {
		Items []struct {
			ID         string           `json:"id"`
			Hint       tmdb.Hint        `json:"match_hint"`
			Candidates []tmdb.Candidate `json:"candidates"`
		}
	}
	raw := call("GET", "records/organization?status=unrecognized", nil, 200)
	if json.Unmarshal(raw, &records) != nil || len(records.Items) != 8 || strings.Contains(string(raw), "not-for-projection") {
		t.Fatal("invalid record projection")
	}
	var ids []string
	for _, r := range records.Items {
		if r.Hint.Title != "人生一串" || r.Hint.Kind != "tv" || r.Hint.Season != 4 || len(r.Candidates) != 1 || r.Candidates[0].ID != 81139 {
			t.Fatalf("missing candidate: %+v", r)
		}
		ids = append(ids, r.ID)
	}
	var lookup tmdb.Lookup
	data := call("GET", "tmdb/search?kind=tv&q="+url.QueryEscape("人生一串 第四季"), nil, 200)
	if json.Unmarshal(data, &lookup) != nil || lookup.Query != "人生一串" || lookup.Season != 4 || len(lookup.Items) != 1 {
		t.Fatalf("bad search %s", data)
	}
	req := map[string]any{"scope": "records", "kind": "tv", "tmdb_id": 81139, "record_ids": ids, "override_season": 4}
	var preview organize.CorrectionPreview
	data = call("POST", "organize/correction/preview", req, 200)
	if json.Unmarshal(data, &preview) != nil || preview.Total != 8 || preview.Digest == "" {
		t.Fatalf("bad preview: %s", data)
	}
	for _, i := range preview.Items {
		if i.Season != 4 || i.RemoteID != fmt.Sprintf("episode%d", i.Episode) || i.Skip != "" {
			t.Fatalf("wrong episode: %+v", i)
		}
	}
	req["digest"] = preview.Digest
	req["record_ids"] = ids[:7]
	call("POST", "organize/correction/execute", req, 400)
	req["record_ids"] = ids
	call("POST", "organize/correction/execute", req, 202)
}

func TestTMDBCorrectionBrowserIsolated(t *testing.T) {
	if os.Getenv("TMDB_BROWSER_TEST") != "1" {
		t.Skip("set TMDB_BROWSER_TEST=1 after building the web UI")
	}
	s, pass := correctionTestServer(t)
	api := s.Handler()
	key := rand.Text()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Season-Test") != key {
			w.WriteHeader(403)
			return
		}
		p := r.URL.Path
		switch {
		case p == "/api/v1/dashboard":
			writeJSON(w, 200, map[string]any{"stats": map[string]any{}, "cookie_ok": true})
		case !strings.HasPrefix(p, "/api/"), strings.HasPrefix(p, "/api/v1/session"), strings.HasPrefix(p, "/api/v1/records/organization"), strings.HasPrefix(p, "/api/v1/organize/"), strings.HasPrefix(p, "/api/v1/tmdb/"):
			api.ServeHTTP(w, r)
		default:
			writeJSON(w, 200, map[string]any{"items": []string{}})
		}
	}))
	defer ts.Close()
	payload, _ := json.Marshal(map[string]string{"key": key, "base": ts.URL, "password": pass})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "web", "tests", "tmdb-correction-smoke.mjs"))
	cmd.Stdin = strings.NewReader(string(payload))
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
