package organize

import (
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/local/115-direct/internal/tmdb"
)

func TestRecentMetadataIncremental(t *testing.T) {
	f, ctx := newRescrapeFixture(t), t.Context()
	today := time.Now().Format(time.DateOnly)
	oldDate := time.Now().AddDate(0, 0, -60).Format(time.DateOnly)
	d := &tmdb.Details{Title: "示例剧"}
	for _, id := range []string{"a", "b", "c"} {
		l := f.links[id]
		date := today
		if id != "a" {
			date = oldDate
		}
		nfo := buildEpisodeNFO(d, Episode{l.Season, l.Episode, l.Episode}, tmdb.EpisodeDetails{ID: int64(100*l.Season + l.Episode), Title: "原标题", Date: date}, 25)
		if err := f.s.writeOwnedNFO(ctx, f.s.Defaults.STRMPath, sidecarStem(l.OutputPath)+".nfo", nfo, []string{id}); err != nil {
			t.Fatal(err)
		}
	}
	const title = "电视剧/国产剧/示例剧"
	const season = title + "/Season 01"
	root := f.s.Defaults.STRMPath
	poster := filepath.Join(root, title, "poster.jpg")
	if err := os.WriteFile(poster, []byte("custom"), 0640); err != nil {
		t.Fatal(err)
	}
	f.body = fmt.Sprintf(`{"id":42,"season_number":1,"poster_path":"/poster.jpg","episodes":[
		{"episode_number":1,"id":101,"name":"新标题","air_date":"%s","overview":"新简介","runtime":45,"vote_average":8.1,"vote_count":60,"still_path":"/one.jpg"}]}`, today)
	calls := [][]string{}
	f.s.RefreshRescraped = func(_ context.Context, paths []string) (int, error) {
		calls = append(calls, paths)
		return len(paths), nil
	}
	run := func() string {
		t.Helper()
		msg, err := f.s.RefreshRecentMetadata(ctx, 30)
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	msg := run()
	if !strings.Contains(msg, "更新 NFO 1") || !strings.Contains(msg, "补图 3") || !reflect.DeepEqual(calls, [][]string{{title, season, season + "/a.strm"}}) {
		t.Fatal(msg, calls)
	}
	if got, _ := os.ReadFile(poster); string(got) != "custom" {
		t.Fatal("existing poster replaced")
	}
	path := sidecarStem(f.links["a"].OutputPath) + ".nfo"
	raw, _ := os.ReadFile(path)
	var nfo metadataNFO
	if xml.Unmarshal(raw, &nfo) != nil || nfo.Plot != "新简介" || nfo.Title != "原标题" || nfo.Runtime != 45 || nfo.Rating != 8.1 || nfo.Votes != 60 {
		t.Fatalf("%s", raw)
	}
	for _, p := range []string{title + "/tvshow.nfo", season + "/season.nfo", season + "/b-thumb.jpg", title + "/Season 02/poster.jpg"} {
		if _, err := os.Stat(filepath.Join(root, p)); !os.IsNotExist(err) {
			t.Fatal("unexpected write", p)
		}
	}
	f.calls = nil
	msg = run()
	if len(calls) != 1 || !strings.Contains(msg, "更新 NFO 0") || !reflect.DeepEqual(f.calls, []string{"/3/tv/77", "/3/tv/77/season/1"}) {
		t.Fatal(msg, calls, f.calls)
	}
	f.body = fmt.Sprintf(`{"id":42,"season_number":1,"episodes":[{"episode_number":1,"id":101,"air_date":"%s","overview":"替换内容"}]}`, today)
	run()
	if got, _ := os.ReadFile(path); string(got) != string(raw) || len(calls) != 1 {
		t.Fatal("existing fields lost")
	}
	edited := strings.Replace(string(raw), "新简介", "手工简介", 1)
	if err := os.WriteFile(path, []byte(edited), 0640); err != nil {
		t.Fatal(err)
	}
	msg = run()
	if got, _ := os.ReadFile(path); string(got) != edited || len(calls) != 1 || !strings.Contains(msg, "保护 1") {
		t.Fatal(msg, string(got))
	}
}

func TestRecentMetadataRequiresConfirmedAirDate(t *testing.T) {
	f, ctx := newRescrapeFixture(t), t.Context()
	l := f.links["a"]
	l.IngestedAt = time.Now()
	if err := f.s.Store.PutLink(ctx, l); err != nil {
		t.Fatal(err)
	}
	for _, day := range []int{-30, 1, 0} {
		date := time.Now().AddDate(0, 0, day).Format(time.DateOnly)
		f.body = fmt.Sprintf(`{"id":42,"season_number":1,"episodes":[{"episode_number":1,"id":101,"air_date":"%s","overview":"剧情"}]}`, date)
		msg, err := f.s.RefreshRecentMetadata(ctx, 30)
		if err != nil {
			t.Fatal(err)
		}
		_, err = os.Stat(sidecarStem(l.OutputPath) + ".nfo")
		if (err == nil) != (day == 0) {
			t.Fatal(day, msg, err)
		}
	}
	if _, err := f.s.RefreshRecentMetadata(ctx, 0); err == nil {
		t.Fatal("accepted zero days")
	}
}

func TestRecentMetadataUnlistedSeasonDoesNotBlockListedEpisodes(t *testing.T) {
	f, ctx := newRescrapeFixture(t), t.Context()
	now := time.Now()
	for _, id := range []string{"a", "b", "c"} {
		l := f.links[id]
		l.IngestedAt = now
		if id == "c" {
			l.Season = 3
		} // absent from the series season list
		if err := f.s.Store.PutLink(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	f.body = fmt.Sprintf(`{"id":42,"season_number":1,"episodes":[{"episode_number":1,"id":101,"air_date":"%s","overview":"剧情"}]}`, now.Format(time.DateOnly))
	msg, err := f.s.RefreshRecentMetadata(ctx, 30)
	if err != nil || !strings.Contains(msg, "TMDB 未收录 2") || !strings.Contains(msg, "检查 1 集") || !strings.Contains(msg, "更新 NFO 1") {
		t.Fatal(msg, err)
	}
	for _, id := range []string{"b", "c"} {
		if _, err := os.Stat(sidecarStem(f.links[id].OutputPath) + ".nfo"); !os.IsNotExist(err) {
			t.Fatal("wrote unlisted episode", id)
		}
	}
}
