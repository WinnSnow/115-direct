package organize

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/local/115-direct/internal/store"
)

// Paths are relative to the output library. The records page selects by
// remote ID instead; neither caller supplies the TMDB ID or a write path.
type RescrapeRequest struct {
	Paths     []string `json:"paths,omitempty"`
	RemoteIDs []string `json:"remote_ids,omitempty"`
	Scope     string   `json:"scope,omitempty"` // selection, season or title
	Mode      string   `json:"mode,omitempty"`  // refresh or missing_images
	Digest    string   `json:"digest,omitempty"`
}

type RescrapePreview struct {
	Digest      string   `json:"digest"`
	Files       int      `json:"files"`
	Titles      int      `json:"titles"`
	Seasons     int      `json:"seasons"`
	CanExpand   bool     `json:"can_expand"`
	TitleFiles  bool     `json:"title_files"`
	SeasonFiles bool     `json:"season_files"`
	Names       []string `json:"names"`
}

type rescrapeTarget struct {
	RemoteID, Output, Title, Kind string
	TMDBID                        int64
	Season, Episode, End          int
	IncludeTitle, IncludeSeason   bool
}

type rescrapePlan struct {
	RescrapePreview
	targets []rescrapeTarget
}

func activeOutput(l store.MediaLink) bool {
	return l.RemoteID != "" && l.Deleted == "" && l.Suppressed == "" && !l.Unavailable &&
		l.TMDBID > 0 && (l.Kind == "movie" || l.Kind == "tv") && strings.EqualFold(filepath.Ext(l.OutputPath), ".strm")
}

func outputTitle(l store.MediaLink) string {
	if l.TitlePath != "" {
		return l.TitlePath
	}
	dir := filepath.Dir(l.OutputPath)
	if l.Kind == "tv" {
		return filepath.Dir(dir)
	}
	return dir
}

func checkRescrapeOutput(cfg DirectoryConfig, l store.MediaLink, title string) error {
	root, out := filepath.Clean(cfg.STRMPath), l.OutputPath
	dir := filepath.Dir(out)
	if title == root || filepath.Clean(title) != title || filepath.Clean(out) != out ||
		!within(root, title) || !within(title, dir) || (l.Kind == "movie" && title != dir) ||
		(l.Kind == "tv" && (title == dir || l.Season < 0 || l.Season > 99 || l.Episode < 1)) {
		return fmt.Errorf("成品目录或季集关联无效：%s", filepath.Base(out))
	}
	if err := checkDestination(root, out); err != nil {
		return err
	}
	// A published STRM itself can be a managed soft link. Its parent
	// directories, where sidecars will be written, must not be links.
	for p := dir; p != root; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("成品目录不存在或含软链接：%s", filepath.Base(p))
		}
	}
	info, err := os.Lstat(out)
	if err == nil && info.Mode()&os.ModeSymlink != 0 && l.Mode == "symlink" && cfg.PendingPath != "" && within(cfg.PendingPath, l.SourcePath) {
		dst, de := filepath.EvalSymlinks(out)
		src, se := filepath.EvalSymlinks(l.SourcePath)
		if de == nil && se == nil && dst == src && validateMetadataDir(cfg.PendingPath, l.SourcePath) == nil {
			info, err = os.Stat(out)
		}
	}
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("成品 STRM 不存在或关联异常：%s", filepath.Base(out))
	}
	return nil
}

func (s *Service) rescrapePlan(ctx context.Context, cfg DirectoryConfig, req RescrapeRequest) (*rescrapePlan, error) {
	count := len(req.Paths) + len(req.RemoteIDs)
	if cfg.STRMPath == "" || !filepath.IsAbs(cfg.STRMPath) || count == 0 || count > 500 || (len(req.Paths) > 0 && len(req.RemoteIDs) > 0) {
		return nil, fmt.Errorf("请选择 1 至 500 个已整理的成品文件或作品、季目录")
	}
	if req.Scope != "" && req.Scope != "selection" && (count != 1 || (req.Scope != "season" && req.Scope != "title")) {
		return nil, fmt.Errorf("请选择单集后再扩展到整季或整部剧")
	}
	paths, ids := map[string]bool{}, map[string]bool{}
	for _, path := range req.Paths {
		if !filepath.IsLocal(path) || path == "." || path != filepath.Clean(path) || strings.ContainsAny(path, "\\\x00") {
			return nil, fmt.Errorf("请选择有效的成品相对路径")
		}
		paths[filepath.Join(cfg.STRMPath, path)] = true
	}
	for _, id := range req.RemoteIDs {
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("所选记录缺少媒体关联")
		}
		ids[id] = true
	}
	links, err := s.Store.ListLinks(ctx)
	if err != nil {
		return nil, err
	}
	plan := &rescrapePlan{}
	if count == 1 {
		for _, l := range links {
			if activeOutput(l) && l.Kind == "tv" && (ids[l.RemoteID] || paths[l.OutputPath]) {
				plan.CanExpand = true
				if req.Scope == "season" || req.Scope == "title" {
					selected := filepath.Dir(l.OutputPath)
					if req.Scope == "title" {
						selected = outputTitle(l)
					}
					paths, ids = map[string]bool{selected: true}, nil
				}
				break
			}
		}
	}
	if (req.Scope == "season" || req.Scope == "title") && !plan.CanExpand {
		return nil, fmt.Errorf("所选单集已变化，请重新选择")
	}
	matched, outputs := map[string]bool{}, map[string]string{}
	titles, seasons := map[string]string{}, map[string]int{}
	for _, l := range links {
		if !activeOutput(l) {
			continue
		}
		title, dir := outputTitle(l), filepath.Dir(l.OutputPath)
		byTitle, bySeason := paths[title], l.Kind == "tv" && paths[dir]
		if !ids[l.RemoteID] && !paths[l.OutputPath] && !byTitle && !bySeason {
			continue
		}
		if err := checkRescrapeOutput(cfg, l, title); err != nil {
			return nil, err
		}
		if ids[l.RemoteID] {
			matched[l.RemoteID] = true
		}
		for _, p := range []string{l.OutputPath, title, dir} {
			if paths[p] {
				matched[p] = true
			}
		}
		identity := fmt.Sprintf("%s/%d", l.Kind, l.TMDBID)
		stem := sidecarStem(l.OutputPath)
		if outputs[stem] != "" || (titles[title] != "" && titles[title] != identity) {
			return nil, fmt.Errorf("成品有冲突的 TMDB 关联，请先纠错")
		}
		outputs[stem], titles[title] = l.RemoteID, identity
		if l.Kind == "tv" {
			if filepath.Base(stem) == "season" {
				return nil, fmt.Errorf("单集与季 NFO 文件名冲突，请先重新整理")
			}
			if n, exists := seasons[dir]; exists && n != l.Season {
				return nil, fmt.Errorf("同一目录关联多个季号，请先纠错")
			}
			seasons[dir] = l.Season
		}
		target := rescrapeTarget{
			RemoteID: l.RemoteID, Output: l.OutputPath, Title: title, Kind: l.Kind, TMDBID: l.TMDBID,
			Season: l.Season, Episode: l.Episode, End: max(l.Episode, l.EpisodeEnd),
			IncludeTitle: byTitle || l.Kind == "movie", IncludeSeason: l.Kind == "tv" && (byTitle || bySeason),
		}
		plan.TitleFiles = plan.TitleFiles || target.IncludeTitle
		plan.SeasonFiles = plan.SeasonFiles || target.IncludeSeason
		plan.targets = append(plan.targets, target)
		if len(plan.targets) > 500 {
			return nil, fmt.Errorf("单次最多重新刮削 500 个成品文件，请分季选择")
		}
	}
	if len(plan.targets) == 0 || len(matched) != len(paths)+len(ids) {
		return nil, fmt.Errorf("存在未关联或不可用的成品，请只选择已整理的作品、季目录或 STRM 文件")
	}
	// Selection by record ID can otherwise hide an unselected record sharing
	// the same sidecar, including different casing of the STRM extension.
	for _, l := range links {
		if !activeOutput(l) {
			continue
		}
		if owner := outputs[sidecarStem(l.OutputPath)]; owner != "" && owner != l.RemoteID {
			return nil, fmt.Errorf("同一成品关联多条整理记录，请先纠错")
		}
	}
	slices.SortFunc(plan.targets, func(a, b rescrapeTarget) int { return strings.Compare(a.Output, b.Output) })
	plan.Files, plan.Titles, plan.Seasons = len(plan.targets), len(titles), len(seasons)
	for _, t := range plan.targets[:min(plan.Files, 5)] {
		plan.Names = append(plan.Names, filepath.Base(t.Output))
	}
	raw, err := json.Marshal(plan.targets)
	if err != nil {
		return nil, err
	}
	plan.Digest = store.ContentHash(raw)
	return plan, nil
}

func (s *Service) PreviewRescrape(ctx context.Context, req RescrapeRequest) (*RescrapePreview, error) {
	plan, err := s.rescrapePlan(ctx, s.Directories(ctx), req)
	if err != nil {
		return nil, err
	}
	return &plan.RescrapePreview, nil
}

func (s *Service) SubmitRescrape(ctx context.Context, req RescrapeRequest) (*store.TransferJob, error) {
	if req.Digest == "" || (req.Mode != "refresh" && req.Mode != "missing_images") {
		return nil, fmt.Errorf("请先预览并确认重新刮削范围和方式")
	}
	preview, err := s.PreviewRescrape(ctx, req)
	if err != nil {
		return nil, err
	}
	if preview.Digest != req.Digest {
		return nil, fmt.Errorf("成品或关联已变化，请重新预览")
	}
	id, err := randomID(12)
	if err != nil {
		return nil, err
	}
	if req.Scope == "" {
		req.Scope = "selection"
	}
	slices.Sort(req.Paths)
	slices.Sort(req.RemoteIDs)
	req.Paths = slices.Compact(req.Paths)
	req.RemoteIDs = slices.Compact(req.RemoteIDs)
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	j := &store.TransferJob{ID: id, Source: "rescrape", Status: "queued", Expected: raw, Title: fmt.Sprintf("重新刮削：%d 部，%d 个文件", preview.Titles, preview.Files)}
	if err = s.Store.QueueRescrape(ctx, j); err != nil {
		return nil, err
	}
	s.Store.Audit(ctx, "scrape", fmt.Sprintf("%s 已排队，任务 %s", j.Title, j.ID))
	s.Enqueue(id)
	return j, nil
}
