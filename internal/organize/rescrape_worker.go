package organize

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type RescrapeResult struct {
	Total         int    `json:"total"`
	Stage         string `json:"stage,omitempty"`
	Current       string `json:"current,omitempty"`
	Files         int    `json:"files"`
	NFOs          int    `json:"nfos"`
	Images        int    `json:"images"`
	Unchanged     int    `json:"unchanged"`
	Protected     int    `json:"protected"`
	MissingImages int    `json:"missing_images"`
	FailedImages  int    `json:"failed_images"`
	Jellyfin      string `json:"jellyfin,omitempty"`
}

// The library worker is serial. Publish immutable snapshots so polling never
// blocks on the library lock or writes to SQLite for every file.
type ScrapeProgress struct {
	ID, Source string
	RescrapeResult
}

func (s *Service) ActiveScrape() *ScrapeProgress {
	return s.activeScrape.Load()
}

func (s *Service) reportScrape(p *ScrapeProgress, stage, path string) {
	p.Stage, p.Current = stage, ""
	if path != "" {
		p.Current = filepath.Base(path)
	}
	snapshot := *p
	s.activeScrape.Store(&snapshot)
}

func (r RescrapeResult) Summary() string {
	return fmt.Sprintf("已处理 %d 个文件，更新 NFO %d 份、图片 %d 张，未变 %d，保护 %d，缺图 %d，下载失败 %d",
		r.Files, r.NFOs, r.Images, r.Unchanged, r.Protected, r.MissingImages, r.FailedImages)
}

// Called by the existing serial worker with the library lock held. No
// organize/publish hooks: this is not another transfer, upload or CMS event.
func (s *Service) processRescrape(ctx context.Context, j *store.TransferJob) error {
	switch j.Status {
	case "queued", "retry", "organizing":
	default:
		return nil
	}
	j.Status, j.Error, j.Actual = "organizing", "", nil
	if err := s.Store.UpdateJob(ctx, j); err != nil {
		return err
	}
	run, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	p := &ScrapeProgress{ID: j.ID, Source: j.Source}
	defer s.activeScrape.Store(nil)
	s.reportScrape(p, "核对刮削范围", "")
	err := s.runRescrape(run, j.Expected, p)
	result := &p.RescrapeResult
	if err == nil {
		result.Stage = ""
	}
	if ctx.Err() != nil {
		// Leave "organizing" recoverable during service shutdown.
		return ctx.Err()
	}
	j.Actual, _ = json.Marshal(result)
	j.Title = "重新刮削：" + result.Summary()
	if err != nil {
		j.Status, j.Error = "failed", store.Redact(err.Error())
		s.Store.Log(ctx, "scrape", "error", fmt.Sprintf("重新刮削失败 [%s]：%s；%s", j.ID, j.Error, result.Summary()))
	} else {
		j.Status = "completed"
		s.Store.Audit(ctx, "scrape", fmt.Sprintf("重新刮削完成 [%s]：%s", j.ID, result.Summary()))
	}
	if saveErr := s.Store.UpdateJob(ctx, j); saveErr != nil {
		return saveErr
	}
	return err
}

func (s *Service) runRescrape(ctx context.Context, raw []byte, p *ScrapeProgress) error {
	var req RescrapeRequest
	if json.Unmarshal(raw, &req) != nil || req.Digest == "" || (req.Mode != "refresh" && req.Mode != "missing_images") {
		return fmt.Errorf("重新刮削任务缺少已确认的范围")
	}
	if s.TMDB == nil || s.TMDB.Token == nil {
		return fmt.Errorf("请先配置 TMDB")
	}
	cfg := s.Directories(ctx)
	plan, err := s.rescrapePlan(ctx, cfg, req)
	if err != nil {
		return err
	}
	if plan.Digest != req.Digest {
		return fmt.Errorf("成品或关联已变化，请重新选择并预览")
	}
	if cfg.PendingPath != "" {
		if err := CheckRoots(ctx, s.Store, cfg); err != nil {
			return err
		}
	}
	p.Total = plan.Files
	w := rescrapeWriter{service: s, root: cfg.STRMPath, missingOnly: req.Mode == "missing_images", result: p, changed: make(map[string]bool)}
	groups := map[string][]rescrapeTarget{}
	var order []string
	for _, t := range plan.targets {
		if groups[t.Title] == nil {
			order = append(order, t.Title)
		}
		groups[t.Title] = append(groups[t.Title], t)
	}
	for _, title := range order {
		if err := w.work(ctx, groups[title]); err != nil {
			return fmt.Errorf("%s：%w", filepath.Base(title), err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	w.notifyJellyfin(ctx)
	return nil
}

type rescrapeWriter struct {
	service     *Service
	fresh       *tmdb.MetadataRefresh
	root        string
	missingOnly bool
	recent      *airWindow // scheduled: fill missing artwork and merge episode fields
	unlisted    int        // season or episode not yet listed by TMDB
	result      *ScrapeProgress
	changed     map[string]bool // Jellyfin item paths, not NFO or image paths
}

func (w *rescrapeWriter) written() int { return w.result.NFOs + w.result.Images }

func (w *rescrapeWriter) notifyJellyfin(ctx context.Context) {
	s, p := w.service, w.result
	if len(w.changed) == 0 {
		p.Jellyfin = "文件无变化，未通知 Jellyfin"
		return
	}
	if s.RefreshRescraped == nil {
		return
	}
	var paths []string
	for item := range w.changed {
		rel, err := filepath.Rel(w.root, item)
		if err == nil && filepath.IsLocal(rel) && rel != "." {
			paths = append(paths, filepath.ToSlash(rel))
		}
	}
	slices.Sort(paths)
	label := fmt.Sprintf("重新刮削 [%s]", p.ID)
	if w.recent == nil {
		s.reportScrape(p, "通知 Jellyfin 刷新", "")
	} else {
		label = "TMDB 定时补全"
	}
	// Bound the whole batch, not just each HTTP request, on the serial worker.
	notifyCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	n, err := s.RefreshRescraped(notifyCtx, paths)
	p.Jellyfin = fmt.Sprintf("已通知 Jellyfin 刷新 %d 个条目", n)
	if err != nil || n != len(w.changed) {
		p.Jellyfin = fmt.Sprintf("Jellyfin 刷新通知成功 %d/%d，详情见 Jellyfin 日志", n, len(w.changed))
		s.Store.Log(ctx, "jellyfin", "warning", fmt.Sprintf("%s：%s；%v", label, p.Jellyfin, err))
		return
	}
	s.Store.Audit(ctx, "jellyfin", label+"："+p.Jellyfin)
}

// Check local TMDB identities before replacing any files in this work. A
// renumbered episode needs explicit correction, not an unrelated new still.
func checkNFOIdentity(path string, want int64) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var nfo struct {
		TMDBID int64      `xml:"tmdbid"`
		IDs    []uniqueID `xml:"uniqueid"`
	}
	if xml.Unmarshal(data, &nfo) != nil {
		return nil
	}
	if nfo.TMDBID > 0 && nfo.TMDBID != want {
		return fmt.Errorf("%s 的 TMDB ID 已变化，请先纠错", filepath.Base(path))
	}
	for _, id := range nfo.IDs {
		value := strings.TrimSpace(id.Value)
		if strings.EqualFold(id.Type, "tmdb") && value != "" && value != strconv.FormatInt(want, 10) {
			return fmt.Errorf("%s 的 TMDB ID 已变化，请先纠错", filepath.Base(path))
		}
	}
	return nil
}

func (w *rescrapeWriter) work(ctx context.Context, targets []rescrapeTarget) error {
	first := targets[0]
	w.service.reportScrape(w.result, "获取 TMDB 作品资料", first.Output)
	w.fresh = w.service.TMDB.NewMetadataRefresh()
	d, err := w.fresh.Details(ctx, first.Kind, first.TMDBID, first.IncludeTitle && !w.missingOnly && w.recent == nil)
	if err != nil {
		return fmt.Errorf("刷新 TMDB 作品资料失败：%w", err)
	}
	titleNFO := "movie.nfo"
	if d.Kind == "tv" {
		titleNFO = "tvshow.nfo"
	}
	titlePath := filepath.Join(first.Title, titleNFO)
	if err := checkNFOIdentity(titlePath, d.ID); err != nil {
		return err
	}
	// A local extra season need not exist in TMDB's episode order. Never
	// guess a different numbering or block updates to the listed seasons.
	if w.recent != nil && len(d.Seasons) > 0 {
		listed := make(map[int]bool, len(d.Seasons))
		for _, ref := range d.Seasons {
			listed[ref.Number] = true
		}
		targets = slices.DeleteFunc(targets, func(t rescrapeTarget) bool {
			if listed[t.Season] {
				return false
			}
			w.skipUnlisted(ctx, t)
			return true
		})
		if len(targets) == 0 {
			return nil
		}
	}
	var owners []string
	seasonOwners := map[string][]string{}
	seasons := map[int]*tmdb.SeasonDetails{}
	episodes := map[[2]int]tmdb.EpisodeDetails{}
	for _, t := range targets {
		owners = append(owners, t.RemoteID)
		if d.Kind != "tv" {
			if path := sidecarStem(t.Output) + ".nfo"; path != titlePath {
				if err := checkNFOIdentity(path, d.ID); err != nil {
					return err
				}
			}
			continue
		}
		dir := filepath.Dir(t.Output)
		season := seasons[t.Season]
		if season == nil {
			w.service.reportScrape(w.result, fmt.Sprintf("获取第 %d 季资料", t.Season), t.Output)
			season, err = w.fresh.Season(ctx, d, t.Season)
			if err != nil {
				return fmt.Errorf("刷新第 %d 季失败：%w", t.Season, err)
			}
			seasons[t.Season] = season
			for _, ep := range season.Episodes {
				episodes[[2]int{t.Season, ep.Number}] = ep
			}
		}
		if len(seasonOwners[dir]) == 0 {
			if err := checkNFOIdentity(filepath.Join(dir, "season.nfo"), season.ID); err != nil {
				return err
			}
		}
		seasonOwners[dir] = append(seasonOwners[dir], t.RemoteID)
		info, ok := episodes[[2]int{t.Season, t.Episode}]
		if !ok {
			if w.recent != nil {
				w.skipUnlisted(ctx, t)
				continue
			}
			return fmt.Errorf("TMDB 暂无 S%02dE%02d，保留原有资料", t.Season, t.Episode)
		}
		if err := checkNFOIdentity(sidecarStem(t.Output)+".nfo", info.ID); err != nil {
			return err
		}
	}
	// All selected season and episode IDs are known before the first write.
	w.fresh.Commit(ctx)
	if w.recent != nil {
		targets = slices.DeleteFunc(targets, func(t rescrapeTarget) bool {
			return !w.recent.includes(episodes[[2]int{t.Season, t.Episode}].Date)
		})
		if len(targets) == 0 {
			return nil
		}
		first = targets[0]
	}
	if first.IncludeTitle {
		before := w.written()
		if err := w.nfo(ctx, titlePath, buildTitleNFO(d), owners); err != nil {
			return err
		}
		if err := w.picture(ctx, filepath.Join(first.Title, "poster.jpg"), d.PosterPath, owners); err != nil {
			return err
		}
		if err := w.picture(ctx, filepath.Join(first.Title, "fanart.jpg"), d.BackdropPath, owners); err != nil {
			return err
		}
		if w.written() > before {
			if d.Kind == "movie" {
				// Movie items point at files, not their shared directory.
				for _, t := range targets {
					w.changed[t.Output] = true
				}
			} else {
				w.changed[first.Title] = true
			}
		}
	}
	written := map[string]bool{}
	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		w.service.reportScrape(w.result, "处理文件", t.Output)
		stem := sidecarStem(t.Output)
		one := []string{t.RemoteID}
		before := w.written()
		if d.Kind == "movie" {
			if stem+".nfo" != titlePath {
				if err := w.nfo(ctx, stem+".nfo", buildTitleNFO(d), one); err != nil {
					return err
				}
			}
		} else {
			dir := filepath.Dir(t.Output)
			season := seasons[t.Season]
			if t.IncludeSeason && !written[dir] {
				if err := w.nfo(ctx, filepath.Join(dir, "season.nfo"), buildSeasonNFO(season), seasonOwners[dir]); err != nil {
					return err
				}
				if err := w.picture(ctx, filepath.Join(dir, "poster.jpg"), season.PosterPath, seasonOwners[dir]); err != nil {
					return err
				}
				if w.written() > before {
					w.changed[dir] = true
					before = w.written()
				}
				written[dir] = true
			}
			info := episodes[[2]int{t.Season, t.Episode}]
			runtime := info.Runtime
			if runtime <= 0 && w.recent == nil {
				runtime = seasonRuntime(season.Episodes)
			}
			if runtime <= 0 && w.recent == nil {
				runtime = d.Runtime
			}
			nfo := buildEpisodeNFO(d, Episode{t.Season, t.Episode, t.End}, info, runtime)
			if err := w.nfo(ctx, stem+".nfo", nfo, one); err != nil {
				return err
			}
			if err := w.picture(ctx, stem+"-thumb.jpg", info.StillPath, one); err != nil {
				return err
			}
		}
		if w.written() > before {
			w.changed[t.Output] = true
		}
		w.result.Files++
		w.result.Current = filepath.Base(t.Output)
	}
	return nil
}

func sidecarStem(path string) string { return strings.TrimSuffix(path, filepath.Ext(path)) }

func (w *rescrapeWriter) nfo(ctx context.Context, path string, nfo metadataNFO, owners []string) error {
	if w.missingOnly || (w.recent != nil && nfo.XMLName.Local != "episodedetails") {
		return nil
	}
	data, err := encodeNFO(nfo)
	if err != nil {
		return err
	}
	return w.write(ctx, path, data, "", owners)
}

func (w *rescrapeWriter) picture(ctx context.Context, path, remote string, owners []string) error {
	return w.write(ctx, path, nil, remote, owners)
}

func (w *rescrapeWriter) write(ctx context.Context, path string, data []byte, remote string, owners []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkDestination(w.root, path); err != nil {
		return err
	}
	isImage := data == nil
	existing, err := os.Lstat(path)
	oldHash := ""
	if err == nil {
		if !existing.Mode().IsRegular() || existing.Size() > 12<<20 {
			w.result.Protected++
			return nil
		}
		if w.missingOnly || (isImage && w.recent != nil) {
			w.result.Unchanged++
			return nil
		}
		asset, err := w.service.Store.Asset(ctx, path)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if asset == nil {
			w.result.Protected++
			return nil
		}
		current, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		oldHash = store.ContentHash(current)
		if asset.Hash != oldHash {
			w.result.Protected++
			return nil
		}
		if w.recent != nil {
			data, err = mergeRecentEpisode(current, data)
			if errors.Is(err, errAssetChanged) {
				w.result.Protected++
				return nil
			}
			if err != nil {
				return err
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if isImage {
		if tmdb.ImageURL(remote) == "" {
			if existing == nil {
				w.result.MissingImages++
			} else {
				w.result.Unchanged++
			}
			return nil
		}
		w.service.reportScrape(w.result, "下载图片", path)
		data, err = w.fresh.Image(ctx, remote)
		if err == nil {
			// An upstream error page with an image Content-Type must never
			// replace a working poster or still.
			cfg, _, e := image.DecodeConfig(bytes.NewReader(data))
			if e != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 16_000_000 {
				err = fmt.Errorf("图片无效")
			} else {
				_, _, err = image.Decode(bytes.NewReader(data))
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			w.result.FailedImages++
			w.service.Store.Log(ctx, "scrape", "warning", "重新刮削图片下载失败，保留原文件："+filepath.Base(path))
			return nil
		}
	}
	if store.ContentHash(data) == oldHash {
		w.result.Unchanged++
		return nil
	}
	if err := w.service.writeAssetIfUnchanged(ctx, w.root, path, data, owners, &oldHash); err != nil {
		if errors.Is(err, errAssetChanged) {
			w.result.Protected++
			return nil
		}
		return err
	}
	if isImage {
		w.result.Images++
	} else {
		w.result.NFOs++
	}
	return nil
}
