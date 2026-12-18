package subtitles

import (
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	unicodeenc "golang.org/x/text/encoding/unicode"
)

const srt = "1\n00:00:02,000 --> 00:00:03,000\n这是一个例子\n"
const ass = "[Script Info]\n[Events]\nDialogue: 0,0:00:01.00,0:00:04.00,Default,,0,0,0,,{\\fnArial}這是一個例子\\NThis is a test.\n"

type fakePan struct {
	pan115.Provider
	children []pan115.Entry
	data     map[string][]byte
	gets     int
	lists    int
	before   func()
}

func (p *fakePan) List(ctx context.Context, id string) ([]pan115.Entry, error) {
	p.lists++
	if id != "root" {
		return nil, errors.New("wrong directory")
	}
	return p.children, nil
}
func (p *fakePan) DownloadURL(_ context.Context, pc, ua string) (string, map[string]string, error) {
	p.gets++
	if p.before != nil {
		p.before()
	}
	return "https://cdn.115cdn.com/" + pc + "?sig=fixture", map[string]string{"Cookie": "secret"}, nil
}
func (p *fakePan) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("Cookie") != "" || r.Header.Get("Range") == "" || r.Header.Get("User-Agent") != agent {
		return nil, errors.New("invalid headers")
	}
	body := p.data[strings.TrimPrefix(r.URL.Path, "/")]
	return &http.Response{StatusCode: 206, Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}, nil
}
func (p *fakePan) add(id, name string, b []byte) {
	p.children = append(p.children, pan115.Entry{ID: id, Name: name, PickCode: id, SHA1: fmt.Sprintf("%x", sha1.Sum(b)), Size: int64(len(b))})
	p.data[id] = b
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func setup(t *testing.T) (*Manager, *fakePan, string) {
	t.Helper()
	root := t.TempDir()
	vault, err := secure.LoadOrCreate(filepath.Join(root, "master"))
	must(t, err)
	st, err := store.Open(filepath.Join(root, "test.db"), vault)
	must(t, err)
	t.Cleanup(func() { st.Close() })
	cfg := organize.DirectoryConfig{LibraryCID: "root", InboxCID: "inbox", STRMPath: t.TempDir(), PendingPath: t.TempDir(), GatewayURL: "http://direct:9096"}
	pan := &fakePan{data: map[string][]byte{}}
	jobs := organize.NewService(st, pan, nil, []byte("test"), cfg)
	out := filepath.Join(cfg.STRMPath, "Title - S03E04.strm")
	m := store.MediaEntry{ID: "mid", RemoteID: "vid", Name: "Release.S03E04.mkv", RemotePath: "Release.S03E04.mkv", SHA1: "abc", STRMPath: out}
	ctx := context.Background()
	l := store.MediaLink{RemoteID: m.RemoteID, OutputPath: out, SourcePath: filepath.Join(cfg.PendingPath, "Release.S03E04.strm"), Kind: "tv", Season: 3, Episode: 4, Mode: "hardlink"}
	must(t, st.PutMedia(ctx, m))
	must(t, st.PutLink(ctx, l))
	b := []byte(cfg.GatewayURL + "/direct/mid?sig=" + organize.SignMedia(jobs.Secret, m.ID) + "&jellyfin_sig=" + organize.SignJellyfinRequest(jobs.Secret, m.ID) + "\n")
	must(t, os.WriteFile(l.SourcePath, b, 0640))
	must(t, os.Link(l.SourcePath, out))
	pan.children = []pan115.Entry{{ID: "vid", Name: m.Name, SHA1: m.SHA1}}
	return New(jobs, pan, nil), pan, out
}
func check(t *testing.T, m *Manager, scope string) store.SubtitleRecord {
	t.Helper()
	ctx := context.Background()
	m.progress = Progress{}
	must(t, m.batch(ctx, scope, nil))
	v, err := m.View(ctx, "", "", 1, 10)
	must(t, err)
	if len(v.Items) != 1 {
		t.Fatalf("view: %+v", v)
	}
	return v.Items[0]
}
func TestSyncReuseReplaceAndDelete(t *testing.T) {
	m, p, out := setup(t)
	p.add("a", "Release.S03E04.chs.srt", []byte(srt))
	p.add("b", "Release.S03E04.srt", []byte(srt+"\n"))
	p.add("c", "Release.S03E04.CHT.ass", []byte(ass))
	p.add("d", "Release.S03E04.chi.srt", []byte(srt))
	p.add("e", "Other.S03E04.srt", []byte(srt+"wrong"))
	p.add("f", "Release.S03E05.srt", []byte(srt+"next"))
	p.add("g", "Release.S03E04.1080p.srt", []byte(srt+"old"))
	r := check(t, m, "all")
	if len(r.Tracks) != 3 || m.Progress().Written != 3 || p.gets != 3 {
		t.Fatalf("%+v", r)
	}
	for _, name := range []string{".简体.zh.srt", ".简体2.zh.srt", ".繁英.zh.ass"} {
		if _, err := os.Stat(stem(out) + name); err != nil {
			t.Fatal(err)
		}
	}
	check(t, m, "missing")
	if p.lists != 1 || p.gets != 3 {
		t.Fatal("complete file rescanned")
	}
	check(t, m, "all")
	if p.gets != 3 || m.Progress().Reused != 3 {
		t.Fatalf("cache: %+v", m.Progress())
	}
	target := stem(out) + ".简体.zh.srt"
	must(t, os.Remove(target))
	check(t, m, "missing")
	if p.gets != 4 || m.Progress().Written != 1 {
		t.Fatal("missing sidecar not restored")
	}
	must(t, os.WriteFile(target, []byte("custom"), 0640))
	if check(t, m, "all").Status != "protected" {
		t.Fatal("user edits not protected")
	}
	ctx := context.Background()
	preview, err := m.jobs.PreviewDelete(ctx, "vid")
	must(t, err)
	must(t, m.jobs.Delete(ctx, "vid", preview.Digest))
	b, err := os.ReadFile(target)
	if err != nil || string(b) != "custom" {
		t.Fatal("manual edits lost")
	}
	if _, err := os.Stat(stem(out) + ".繁英.zh.ass"); !os.IsNotExist(err) {
		t.Fatal("managed track survived retirement")
	}
	view, err := m.View(ctx, "all", "", 1, 10)
	must(t, err)
	if view.Total != 0 {
		t.Fatal("retired video still active")
	}
}

func TestModifiedSHAAndManualConflict(t *testing.T) {
	m, p, out := setup(t)
	p.add("a", "Release.S03E04.srt", []byte(srt))
	target := stem(out) + ".简体.zh.srt"
	must(t, os.WriteFile(target, []byte(srt), 0640))
	if check(t, m, "all").Status != "protected" {
		t.Fatal("adopted a manual file")
	}
	if _, err := m.jobs.Store.Asset(context.Background(), target); !store.IsMissingSetting(err) {
		t.Fatal("claimed user asset")
	}
	must(t, os.Remove(target))
	if check(t, m, "missing").Status != "synced" {
		t.Fatal("failed after manual conflict cleared")
	}
	revised := []byte(srt + "新字幕\n")
	p.data["a"] = revised
	p.children[1].SHA1 = fmt.Sprintf("%x", sha1.Sum(revised))
	p.children[1].Size = int64(len(revised))
	if check(t, m, "all").Status != "synced" || m.Progress().Written != 1 {
		t.Fatal("update not published")
	}
	body, err := os.ReadFile(target)
	must(t, err)
	if !bytes.Equal(body, revised) {
		t.Fatal("stale content")
	}
}
func TestSignatureAndVersionGuard(t *testing.T) {
	for _, test := range []string{"signature", "swap", "hash", "symlink", "stale"} {
		t.Run(test, func(t *testing.T) {
			m, p, out := setup(t)
			p.add("a", "Release.S03E04.srt", []byte(srt))
			switch test {
			case "signature":
				must(t, os.WriteFile(out, []byte("manually-edited"), 0640))
			case "hash":
				p.data["a"] = []byte("wrong")
			case "swap":
				p.before = func() {
					ctx := context.Background()
					mm, err := m.jobs.Store.GetMediaByRemoteID(ctx, "vid")
					must(t, err)
					mm.SHA1 = "changed"
					must(t, m.jobs.Store.PutMedia(ctx, *mm))
				}
			case "symlink":
				must(t, os.Symlink(out, stem(out)+".简体.zh.srt"))
			case "stale":
				p.children[0].SHA1 = "other"
			}
			m.progress = Progress{}
			must(t, m.batch(context.Background(), "all", nil))
			if m.Progress().Written != 0 || m.Progress().Failed+m.Progress().Protected != 1 {
				t.Fatalf("guard failure: %+v", m.Progress())
			}
		})
	}
}

func TestAutoAndNotify(t *testing.T) {
	m, p, _ := setup(t)
	p.add("a", "Release.S03E04.srt", []byte(srt))
	o := Defaults()
	o.Auto = false
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	must(t, m.Save(ctx, o))
	must(t, m.batch(ctx, "auto", map[string]bool{"vid": true}))
	if p.lists != 0 {
		t.Fatal("disabled still listed cloud")
	}
	o.Auto = true
	o.Refresh = true
	must(t, m.Save(ctx, o))
	got := make(chan []string, 1)
	m.notify = func(_ context.Context, paths []string) error { got <- paths; return nil }
	m.Start(ctx)
	m.Queue("vid", "vid")
	select {
	case paths := <-got:
		if len(paths) != 1 || paths[0] != "Title - S03E04.strm" {
			t.Fatal(paths)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("queue timed out")
	}
	for m.Progress().Running {
		time.Sleep(time.Millisecond)
	}
}

func TestTextFormatsAndNames(t *testing.T) {
	gb, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(srt))
	must(t, err)
	big, err := traditionalchinese.Big5.NewEncoder().Bytes([]byte(ass))
	must(t, err)
	u16, err := unicodeenc.UTF16(unicodeenc.LittleEndian, unicodeenc.UseBOM).NewEncoder().Bytes([]byte(ass))
	must(t, err)
	for _, c := range []struct {
		raw                   []byte
		name, label, encoding string
	}{
		{gb, "file.srt", "简体", "GB18030"},
		{big, "file.cht.ass", "繁英", "Big5"},
		{u16, "file.ass", "繁英", "UTF-16LE"},
		{[]byte("WEBVTT\n\n00:02.000 --> 00:04.000\nHello world"), "file.vtt", "英语", "UTF-8"},
		{[]byte(ass), "file.ssa", "繁英", "UTF-8"},
	} {
		txt, enc, err := decode(c.raw, c.name)
		must(t, err)
		label, _ := identify(txt, c.name, true)
		if label != c.label || enc != c.encoding {
			t.Errorf("%s got %s %s", c.name, label, enc)
		}
	}
	if _, _, err := decode([]byte("<html>invalid"), "f.srt"); err == nil {
		t.Fatal("accepted html")
	}
	for _, u := range []string{"http://127.0.0.1/file", "http://evil115cdn.com", "https://user:xx@a.115.com/file", "file:///test", "https://download.115.com.attacker.invalid"} {
		if allowedCDN(u) {
			t.Fatal(u)
		}
	}
}

func TestSubtitleVersionMatching(t *testing.T) {
	m, p, _ := setup(t)
	p.add("a", "Release.S03E04 TWENG.srt", []byte(srt))
	p.add("b", "Release.S03E04.AD.srt", []byte(srt+"other cut"))
	p.add("c", "Release.S03E04.hd.srt", []byte(srt+"other"))
	p.add("d", "Release.S03E04.web.srt", []byte(srt+"web"))
	p.add("e", "Release.S03E04.zh-Hans.srt", []byte(srt+"zh"))
	if r := check(t, m, "all"); len(r.Tracks) != 2 || p.gets != 2 {
		t.Fatalf("language/edition matching: %+v", r)
	}
	p.children = append(p.children, pan115.Entry{ID: "second", Name: "Release.S03E04.mp4", SHA1: "def"})
	if r := check(t, m, "all"); r.Status != "empty" || p.gets != 2 || len(r.Tracks) != 2 || r.Tracks[0].State != "retained" {
		t.Fatalf("ambiguous same-stem versions: %+v", r)
	}
	if l, lang := identify("", "Example TWENG.srt", false); l != "繁英" || lang != "zh" {
		t.Fatal("traditional bilingual label from file", l, lang)
	}
}

func TestSubtitleStableOrderingAndDisabledFormat(t *testing.T) {
	m, p, out := setup(t)
	p.add("first", "Release.S03E04.srt", []byte(srt))
	check(t, m, "all")
	p.add("next", "Release.S03E04.chs.srt", []byte(srt+"another"))
	r := check(t, m, "all")
	if len(r.Tracks) != 2 || r.Tracks[0].SourceID != "first" || r.Tracks[1].Label != "简体2" || p.gets != 2 {
		t.Fatalf("unstable order: %+v", r)
	}
	b, err := os.ReadFile(stem(out) + ".简体.zh.srt")
	must(t, err)
	if string(b) != srt {
		t.Fatal("first subtitle changed")
	}
	o := Defaults()
	o.Formats = []string{"ass"}
	must(t, m.Save(context.Background(), o))
	r = check(t, m, "all")
	if r.Status != "empty" || len(r.Tracks) != 2 || r.Tracks[0].State != "retained" || p.gets != 2 {
		t.Fatal("disabled subtitle lost", r)
	}
	must(t, m.Save(context.Background(), Defaults()))
	r = check(t, m, "all")
	if r.Status != "synced" || p.gets != 2 || m.Progress().Reused != 2 {
		t.Fatal("cache lost on re-enable", r)
	}
	b, err = os.ReadFile(out)
	must(t, err)
	must(t, os.WriteFile(out, append([]byte("unexpected\n"), b...), 0640))
	if r = check(t, m, "all"); r.Status != "failed" || m.Progress().Written != 0 || m.Progress().Reused != 0 {
		t.Fatal("accepted modified STRM", r)
	}
}

func TestSubtitleBusyAndStop(t *testing.T) {
	m, p, out := setup(t)
	p.add("one", "Release.S03E04.srt", []byte(srt))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	p.before = func() { close(started); <-release }
	m.Start(ctx)
	must(t, m.Sync(ctx, "item", "vid"))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("did not start")
	}
	if !errors.Is(m.Sync(ctx, "all", ""), ErrBusy) {
		t.Fatal("second job should be rejected")
	}
	m.Cancel()
	close(release)
	deadline := time.Now().Add(4 * time.Second)
	for m.Progress().Running && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if m.Progress().Running || !strings.Contains(m.Progress().Message, "已停止") {
		t.Fatal("stop not acknowledged")
	}
	if _, err := os.Stat(stem(out) + ".简体.zh.srt"); !os.IsNotExist(err) {
		t.Fatal("published after cancellation")
	}
}
