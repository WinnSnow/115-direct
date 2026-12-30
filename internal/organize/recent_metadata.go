package organize

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/local/115-direct/internal/store"
)

// TMDB air dates are calendar dates, not timestamps. Include today and the
// preceding days in the service's local timezone, never unaired episodes.
type airWindow struct {
	start, end string
}

func (w airWindow) includes(date string) bool {
	_, err := time.Parse(time.DateOnly, date)
	return err == nil && date >= w.start && date <= w.end
}

// Filter locally before contacting TMDB. For missing/undated NFOs, recent
// ingestion permits a lookup, but only a confirmed air date permits a write.
func (w airWindow) candidate(l store.MediaLink) (bool, error) {
	path := sidecarStem(l.OutputPath) + ".nfo"
	fi, err := os.Lstat(path)
	if err == nil {
		if !fi.Mode().IsRegular() || fi.Size() > 2<<20 {
			return false, nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return false, err
		}
		var nfo struct {
			Aired string `xml:"aired"`
		}
		if err := xml.Unmarshal(data, &nfo); err != nil {
			return false, err
		}
		if nfo.Aired != "" {
			return w.includes(nfo.Aired), nil
		}
	} else if !os.IsNotExist(err) {
		return false, err
	}
	return w.includes(l.IngestedAt.Local().Format(time.DateOnly)), nil
}

// RefreshRecentMetadata shares the manual worker's identity, ownership and
// atomic write checks. Yield the library lock between titles for other jobs.
func (s *Service) RefreshRecentMetadata(ctx context.Context, days int) (string, error) {
	if days < 1 || days > 365 {
		return "", fmt.Errorf("检查范围须为 1 至 365 天")
	}
	if s.TMDB == nil || s.TMDB.Token == nil {
		return "", fmt.Errorf("请先配置 TMDB")
	}
	if token, err := s.TMDB.Token(ctx); err != nil || strings.TrimSpace(token) == "" {
		return "", fmt.Errorf("请先配置 TMDB")
	}
	cfg := s.Directories(ctx)
	if !filepath.IsAbs(cfg.STRMPath) {
		return "", fmt.Errorf("请先配置本地成品目录")
	}
	links, err := s.Store.ListLinks(ctx)
	if err != nil {
		return "", err
	}
	now := time.Now()
	window := airWindow{now.AddDate(0, 0, 1-days).Format(time.DateOnly), now.Format(time.DateOnly)}
	p := &ScrapeProgress{Source: "auto"}
	w := rescrapeWriter{service: s, root: cfg.STRMPath, result: p, changed: make(map[string]bool), recent: &window}
	groups := map[string][]string{}
	var titles []string
	failed := 0
	failure := func(name string, err error) {
		failed++
		s.Store.Log(ctx, "scrape", "warning", fmt.Sprintf("TMDB 定时补全 %s：%s", filepath.Base(name), store.Redact(err.Error())))
	}
	for _, l := range links {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if !activeOutput(l) || l.Kind != "tv" {
			continue
		}
		title := outputTitle(l)
		if err := checkRescrapeOutput(cfg, l, title); err != nil {
			failure(l.OutputPath, err)
			continue
		}
		ok, err := window.candidate(l)
		if err != nil {
			failure(l.OutputPath, err)
			continue
		}
		if !ok {
			continue
		}
		if groups[title] == nil {
			titles = append(titles, title)
		}
		groups[title] = append(groups[title], l.RemoteID)
		p.Total++
	}
	slices.Sort(titles)
	for _, title := range titles {
		for ids := range slices.Chunk(groups[title], 500) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if err := w.refreshRecentTitle(ctx, cfg, title, ids); err != nil {
				failure(title, err)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	w.notifyJellyfin(ctx)
	summary := fmt.Sprintf("近 %d 天 · 检查 %d 集 · 更新 NFO %d · 补图 %d · 保护 %d · TMDB 未收录 %d · 异常 %d · 下载失败 %d",
		days, p.Files, p.NFOs, p.Images, p.Protected, w.unlisted, failed, p.FailedImages)
	if p.Jellyfin != "" {
		summary += " · " + p.Jellyfin
	}
	if failed+p.FailedImages > 0 {
		s.Store.Log(ctx, "scrape", "warning", "TMDB 定时补全："+summary)
		return "", fmt.Errorf("%s；详见刮削日志", summary)
	}
	s.Store.Audit(ctx, "scrape", "TMDB 定时补全："+summary)
	return summary, nil
}

func (w *rescrapeWriter) skipUnlisted(ctx context.Context, t rescrapeTarget) {
	w.unlisted++
	w.service.Store.Audit(ctx, "scrape", fmt.Sprintf("TMDB 定时补全：%s 暂未收录 S%02dE%02d，跳过并保留本地文件", filepath.Base(t.Title), t.Season, t.Episode))
}

func (w *rescrapeWriter) refreshRecentTitle(ctx context.Context, cfg DirectoryConfig, title string, ids []string) error {
	s := w.service
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	defer s.activeScrape.Store(nil)
	if err := ctx.Err(); err != nil {
		return err
	}
	current := s.Directories(ctx)
	if current.STRMPath != cfg.STRMPath || current.PendingPath != cfg.PendingPath {
		return fmt.Errorf("本地目录配置已变化")
	}
	if cfg.PendingPath != "" {
		if err := CheckRoots(ctx, s.Store, cfg); err != nil {
			return err
		}
	}
	plan, err := s.rescrapePlan(ctx, cfg, RescrapeRequest{RemoteIDs: ids})
	if err != nil {
		return err
	}
	for i, t := range plan.targets {
		if t.Title != title || t.Kind != "tv" {
			return fmt.Errorf("作品关联已变化")
		}
		plan.targets[i].IncludeTitle = true
		plan.targets[i].IncludeSeason = true
	}
	return w.work(ctx, plan.targets)
}

// Only update the advertised fields. Do not erase existing plot, credits or
// runtime when TMDB returns less information, or rewrite unrecognized XML.
func mergeRecentEpisode(current, fresh []byte) ([]byte, error) {
	var old, next metadataNFO
	if err := xml.Unmarshal(current, &old); err != nil {
		return nil, err
	}
	if err := xml.Unmarshal(fresh, &next); err != nil {
		return nil, err
	}
	encoded, err := encodeNFO(old)
	if err != nil || !bytes.Equal(encoded, current) || old.XMLName.Local != "episodedetails" {
		return nil, errAssetChanged
	}
	if strings.TrimSpace(old.Plot) == "" && strings.TrimSpace(next.Plot) != "" {
		old.Plot = next.Plot
	}
	if old.Aired == "" {
		old.Aired = next.Aired
	}
	if next.Rating > 0 {
		old.Rating, old.Votes, old.Ratings = next.Rating, next.Votes, next.Ratings
	}
	if next.Runtime > 0 {
		old.Runtime = next.Runtime
	}
	return encodeNFO(old)
}
