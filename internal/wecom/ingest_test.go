package wecom

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

func TestIngestArticle(t *testing.T) {
	msg := notice.Message{
		Title: "剧集已入库", Body: "《小城良方》第 1 季第 2 集 · 4K\n《小城良方》第 1 季第 1 集 · 1080P",
		Artwork: notice.Artwork{Kind: "tv", TMDBID: 77, Label: "《小城良方》", PosterPath: "/p.jpg", BackdropPath: "/b.jpg"},
	}
	card := buildArticle(msg, "🎬")
	if card == nil || card.Title != "🎬 剧集已入库 · 《小城良方》" ||
		card.Description != "第 1 季第 2 集 · 4K\n第 1 季第 1 集 · 1080P" ||
		card.PicURL != "https://image.tmdb.org/t/p/w500/p.jpg" || card.URL != "https://www.themoviedb.org/tv/77" {
		t.Fatalf("unexpected card: %+v", card)
	}
	msg.Artwork.PosterPath = ""
	if card = buildArticle(msg, "🎬"); card == nil || card.PicURL != "https://image.tmdb.org/t/p/w780/b.jpg" {
		t.Fatalf("missing backdrop fallback: %+v", card)
	}
	msg.Artwork.BackdropPath = ""
	for _, path := range []string{"", "/../secret.jpg", "https://example.org/image.jpg", "//example.org/image.jpg", "/p.jpg?token=x"} {
		msg.Artwork.PosterPath = path
		if buildArticle(msg, "🎬") != nil {
			t.Fatalf("accepted invalid image %q", path)
		}
	}
	msg.Artwork.PosterPath = "/p.jpg"
	msg.Body = strings.Repeat("集", 171)
	if buildArticle(msg, "🎬") != nil {
		t.Fatal("long summary should use the text receipt")
	}
}

func TestIngestCardRoutingAndFallback(t *testing.T) {
	ctx := t.Context()
	cfg := Config{Enabled: true, AgentID: "100", AllowUsers: []string{"alice"}, ExtraApps: []ExtraApp{
		{ID: "extra", Enabled: true, AgentID: "101", Secret: "sec", NotifyIngestDone: boolPtr(false)},
	}}
	h := NewHandler(nil, nil, func(context.Context) (Config, error) { return cfg, nil })
	type payload struct {
		ToUser, AgentID, MsgType string
		News                     *struct{ Articles []newsArticle }
		Text                     *struct{ Content string }
	}
	var sent []payload
	reply := `{"errcode":0}`
	h.HTTP = &http.Client{Transport: messageTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"access_token":"tok","expires_in":7200}`
		if r.URL.Path == "/cgi-bin/message/send" {
			var p payload
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				t.Fatal(err)
			}
			sent = append(sent, p)
			body = reply
			if p.MsgType == "text" {
				body = `{"errcode":0}`
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	msg := notice.Message{
		Title: "电影已入库", Body: "《盗梦空间》（2010）· 4K",
		Artwork: notice.Artwork{Kind: "movie", TMDBID: 27205, Label: "《盗梦空间》（2010）", PosterPath: "/poster.jpg"},
	}
	h.Alert(ctx, "ingest_done", "done:1", msg)
	if len(sent) != 1 || sent[0].ToUser != "alice" || sent[0].AgentID != "100" || sent[0].MsgType != "news" ||
		sent[0].Text != nil || sent[0].News == nil || len(sent[0].News.Articles) != 1 {
		t.Fatalf("wrong proactive delivery: %+v", sent)
	}
	if a := sent[0].News.Articles[0]; a.URL != "https://www.themoviedb.org/movie/27205" || a.Description != "4K" {
		t.Fatalf("wrong movie card: %+v", a)
	}

	sent = nil
	reply = `{"errcode":40008,"errmsg":"invalid message type"}`
	if err := h.SendNotice(ctx, "extra::bob", msg); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || sent[0].MsgType != "news" || sent[1].MsgType != "text" || sent[1].News != nil ||
		sent[1].Text == nil || sent[1].Text.Content != msg.Text() {
		t.Fatalf("incorrect text fallback: %+v", sent)
	}
	for _, p := range sent {
		if p.AgentID != "101" || p.ToUser != "bob" {
			t.Fatalf("personal reply leaked: %+v", p)
		}
	}
	for _, response := range []string{`{}`, `{"errcode":0,"invaliduser":"unknown"}`} {
		sent = nil
		reply = response
		if err := h.SendNotice(ctx, "bob", msg); err == nil || len(sent) != 1 {
			t.Fatalf("ambiguous or partial delivery retried: %+v, err=%v", sent, err)
		}
	}
}

func TestTransferCardsUseBoundCachedWorkOnly(t *testing.T) {
	st, ctx := callbackStore(t), t.Context()
	client := tmdb.New(func(context.Context) (string, error) { t.Fatal("notification requested TMDB token"); return "", nil })
	client.Cache = st
	h := &Handler{Jobs: &organize.Service{TMDB: client}}
	msg := notice.Message{Title: "追更已转交 qB 下载", Body: "《沧元图》第 1 季第 101 集 · 4K", Artwork: notice.Artwork{Kind: "tv", TMDBID: 77}}
	if h.mediaArticle(ctx, msg, "🔎") != nil {
		t.Fatal("unexpected card without metadata")
	}
	key := store.ContentHash([]byte(client.BaseURL + "/tv/77?language=zh-CN"))
	if err := st.PutCached(ctx, key, "details", "沧元图", []byte(`{"id":77,"name":"沧元图","poster_path":"/cover.jpg"}`)); err != nil {
		t.Fatal(err)
	}
	card := h.mediaArticle(ctx, msg, "🔎")
	if card == nil || card.Title != "🔎 追更已转交 qB 下载 · 《沧元图》" || card.Description != "第 1 季第 101 集 · 4K" || card.PicURL != "https://image.tmdb.org/t/p/w500/cover.jpg" {
		t.Fatalf("card %+v", card)
	}
}
