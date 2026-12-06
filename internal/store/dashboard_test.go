package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestDashboardLibraryExcludesDeletedAndDeduplicatesWorks(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"), nil)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	base := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)

	// 1. Deleted and unpublished links must be excluded.
	_ = st.PutLink(ctx, MediaLink{
		RemoteID:   "del1",
		Kind:       "tv",
		TMDBID:     229192,
		OutputPath: "/strm/电视剧/国漫/沧元图 (2023)/Season 01/old.strm",
		Deleted:    "2026-12-06T00:00:00Z",
		IngestedAt: base.Add(10 * time.Minute),
	})
	_ = st.PutLink(ctx, MediaLink{
		RemoteID:   "unpub1",
		Kind:       "tv",
		TMDBID:     229192,
		OutputPath: "",
		IngestedAt: base.Add(9 * time.Minute),
	})
	_ = st.PutLink(ctx, MediaLink{
		RemoteID:    "unavail1",
		Kind:        "movie",
		TMDBID:      999,
		OutputPath:  "/strm/电影/华语电影/失效电影 (2020)/失效电影.strm",
		Unavailable: true,
		IngestedAt:  base.Add(8 * time.Minute),
	})

	// 2. Active TV show with 3 episodes ingested out of episode order.
	_ = st.PutLink(ctx, MediaLink{
		RemoteID:   "tv1",
		Kind:       "tv",
		TMDBID:     229192,
		TitlePath:  "/strm/电视剧/国漫/沧元图 (2023)",
		OutputPath: "/strm/电视剧/国漫/沧元图 (2023)/Season 01/沧元图 - S01E01.strm",
		Season:     1,
		Episode:    1,
		Quality:    Quality{Resolution: 1080},
		IngestedAt: base.Add(5 * time.Minute),
	})
	_ = st.PutLink(ctx, MediaLink{
		RemoteID:   "tv2",
		Kind:       "tv",
		TMDBID:     229192,
		TitlePath:  "/strm/电视剧/国漫/沧元图 (2023)",
		OutputPath: "/strm/电视剧/国漫/沧元图 (2023)/Season 01/沧元图 - S01E106.strm",
		Season:     1,
		Episode:    106,
		Quality:    Quality{Resolution: 2160, FPS: "60", Codec: "H.265"},
		IngestedAt: base.Add(4 * time.Minute),
	})

	// 3. Active Movie with 2 versions (multi-version wash preservation).
	_ = st.PutLink(ctx, MediaLink{
		RemoteID:   "mov1",
		Kind:       "movie",
		TMDBID:     1137888,
		TitlePath:  "/strm/电影/欧美电影/丢失的圣诞礼物 (2026)",
		OutputPath: "/strm/电影/欧美电影/丢失的圣诞礼物 (2026)/丢失的圣诞礼物 - 1080P.strm",
		Quality:    Quality{Resolution: 1080},
		IngestedAt: base.Add(2 * time.Minute),
	})
	_ = st.PutLink(ctx, MediaLink{
		RemoteID:   "mov2",
		Kind:       "movie",
		TMDBID:     1137888,
		TitlePath:  "/strm/电影/欧美电影/丢失的圣诞礼物 (2026)",
		OutputPath: "/strm/电影/欧美电影/丢失的圣诞礼物 (2026)/丢失的圣诞礼物 - 2160P DV.strm",
		Quality:    Quality{Resolution: 2160, HDR: "DV", Codec: "H.265", Audio: "ATMOS"},
		IngestedAt: base.Add(1 * time.Minute),
	})

	summary, works, err := st.DashboardLibrary(ctx, 8)
	if err != nil {
		t.Fatalf("DashboardLibrary: %v", err)
	}

	if summary.ActiveTotal != 4 || summary.MovieTitles != 1 || summary.MovieFiles != 2 || summary.TVShows != 1 || summary.TVEpisodes != 2 || summary.Unavailable != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if len(works) != 2 {
		t.Fatalf("expected 2 deduplicated works, got %d: %+v", len(works), works)
	}

	tv := works[0]
	if tv.Title != "沧元图" || tv.Year != "2023" || tv.Category != "国漫" {
		t.Fatalf("unexpected tv meta: %+v", tv)
	}
	if tv.ItemCount != 2 || tv.LatestSeason != 1 || tv.LatestEpisode != 106 {
		t.Fatalf("unexpected tv counts: %+v", tv)
	}
	if tv.Quality.Resolution != 2160 || tv.Quality.FPS != "60" {
		t.Fatalf("expected best quality 2160p 60fps, got %+v", tv.Quality)
	}
	if tv.OutputPath != "/strm/电视剧/国漫/沧元图 (2023)/Season 01/沧元图 - S01E106.strm" {
		t.Fatalf("expected latest episode output_path, got %s", tv.OutputPath)
	}

	mov := works[1]
	if mov.Title != "丢失的圣诞礼物" || mov.Year != "2026" || mov.Category != "欧美电影" || mov.ItemCount != 2 {
		t.Fatalf("unexpected movie meta: %+v", mov)
	}
	if mov.Quality.HDR != "DV" {
		t.Fatalf("expected DV quality for movie, got %+v", mov.Quality)
	}
	if mov.OutputPath != "/strm/电影/欧美电影/丢失的圣诞礼物 (2026)/丢失的圣诞礼物 - 2160P DV.strm" {
		t.Fatalf("expected best quality movie output_path, got %s", mov.OutputPath)
	}
}
