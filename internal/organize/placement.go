package organize

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type placementFileCopy struct {
	TargetCID    string          `json:"target_cid"`
	RelativePath string          `json:"relative_path"`
	Before       []string        `json:"before,omitempty"`
	Files        []placementFile `json:"files"`
	SourceIDs    []string        `json:"source_ids,omitempty"`
	Submitted    bool            `json:"submitted,omitempty"`
}

type placement struct {
	CID              string              `json:"cid"`
	Path             string              `json:"path"`
	TargetCID        string              `json:"target_cid,omitempty"`
	Name             string              `json:"name,omitempty"`
	Before           []string            `json:"before,omitempty"`
	Pending          bool                `json:"pending,omitempty"`
	Inventory        []placementFile     `json:"inventory,omitempty"`
	FileCopies       []placementFileCopy `json:"file_copies,omitempty"`
	AlreadyInLibrary bool                `json:"already_in_library,omitempty"`
	SkippedCount     int                 `json:"skipped_count,omitempty"`
}

type placementFile struct {
	Relative string `json:"relative"`
	Size     int64  `json:"size"`
	SHA1     string `json:"sha1"`
}

var (
	seasonFolderRE  = regexp.MustCompile(`(?i)^(?:season[\s._-]*|s)(\d{1,2})$`)
	chineseSeasonRE = regexp.MustCompile(`第\s*(\d{1,2})\s*季`)
)

func parseSeasonFolderNumber(name string) (int, bool) {
	trimmed := strings.TrimSpace(name)
	if strings.EqualFold(trimmed, "specials") {
		return 0, true
	}
	m := seasonFolderRE.FindStringSubmatch(trimmed)
	if len(m) != 2 {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, false
	}
	return n, true
}

func canonicalSeasonFolderName(season int) string {
	if season == 0 {
		return "Specials"
	}
	return fmt.Sprintf("Season %02d", season)
}

func seasonFolderPriority(name string, season int) int {
	trimmed := strings.TrimSpace(name)
	if strings.EqualFold(trimmed, canonicalSeasonFolderName(season)) {
		return 3
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "season") {
		return 2
	}
	return 1
}

// inferTVSeason determines the canonical season number for a TV file so every
// episode is always archived under a unified Season XX (or Specials) subfolder
// inside the show's single directory, never left loose at the show root.
func inferTVSeason(file sourceFile, sourceName string, epRe *regexp.Regexp, overrideSeason int) int {
	if overrideSeason > 0 {
		return overrideSeason
	}
	if epRe != nil {
		if matches := epRe.FindStringSubmatch(file.Entry.Name); len(matches) >= 3 {
			var s int
			if _, err := fmt.Sscanf(matches[1], "%d", &s); err == nil && s >= 0 && s <= 99 {
				return s
			}
		}
	}
	if ep, ok := parseEpisode(file.Entry.Name); ok && ep.Season >= 0 && ep.Season <= 99 {
		return ep.Season
	}
	relDir := filepath.ToSlash(filepath.Dir(file.Relative))
	if relDir != "." && relDir != "" {
		parts := strings.Split(relDir, "/")
		for i := len(parts) - 1; i >= 0; i-- {
			if n, ok := parseSeasonFolderNumber(parts[i]); ok && n >= 0 && n <= 99 {
				return n
			}
			if m := chineseSeasonRE.FindStringSubmatch(parts[i]); len(m) == 2 {
				if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 && n <= 99 {
					return n
				}
			}
		}
	}
	if n, ok := parseSeasonFolderNumber(sourceName); ok && n >= 0 && n <= 99 {
		return n
	}
	if m := chineseSeasonRE.FindStringSubmatch(file.Entry.Name); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 && n <= 99 {
			return n
		}
	}
	if m := chineseSeasonRE.FindStringSubmatch(sourceName); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 && n <= 99 {
			return n
		}
	}
	return 1
}

func subtitleEpisodeKey(name string, epRe *regexp.Regexp) string {
	if epRe != nil {
		if m := epRe.FindStringSubmatch(name); len(m) >= 3 {
			var s, e int
			if _, err1 := fmt.Sscanf(m[1], "%d", &s); err1 == nil {
				if _, err2 := fmt.Sscanf(m[2], "%d", &e); err2 == nil {
					return fmt.Sprintf("%d:%d", s, e)
				}
			}
		}
	}
	if ep, ok := parseEpisode(name); ok {
		return fmt.Sprintf("%d:%d", ep.Season, ep.Start)
	}
	return ""
}

func matchingSidecarSubtitles(sourceFiles, selectedVideos []sourceFile, epRe *regexp.Regexp, isMovie bool) []sourceFile {
	if len(selectedVideos) == 0 {
		return nil
	}
	selectedStems := map[string]bool{}
	selectedEps := map[string]bool{}
	for _, v := range selectedVideos {
		stem := strings.ToLower(strings.TrimSuffix(v.Entry.Name, filepath.Ext(v.Entry.Name)))
		if stem != "" {
			selectedStems[stem] = true
		}
		if key := subtitleEpisodeKey(v.Entry.Name, epRe); key != "" {
			selectedEps[key] = true
		}
	}
	var subs []sourceFile
	for _, f := range sourceFiles {
		if classify(f.Entry.Name) != Subtitle {
			continue
		}
		// For single-video movie releases, all sidecar subtitles in the share belong to that version.
		if isMovie && len(selectedVideos) == 1 {
			subs = append(subs, f)
			continue
		}
		subStem := strings.ToLower(strings.TrimSuffix(f.Entry.Name, filepath.Ext(f.Entry.Name)))
		matched := false
		for vStem := range selectedStems {
			if subStem == vStem || strings.HasPrefix(subStem, vStem+".") || strings.HasPrefix(subStem, vStem+"_") || strings.HasPrefix(subStem, vStem+"-") || strings.HasPrefix(subStem, vStem+" ") {
				matched = true
				break
			}
		}
		if !matched && !isMovie {
			if key := subtitleEpisodeKey(f.Entry.Name, epRe); key != "" && selectedEps[key] {
				matched = true
			}
		}
		if matched {
			subs = append(subs, f)
		}
	}
	return subs
}

// canonicalMovieVersionFolderName builds a clean per-version subfolder name inside a movie's
// unified directory (e.g. "怒之杀 (2026) - 2160P WEB-DL H265" or "怒之杀 (2026) - UHD BLURAY REMUX HDR HEVC TRUEHD ATMOS")
// so multi-version releases stay cleanly separated under one movie root folder.
func canonicalMovieVersionFolderName(details *tmdb.Details, videoName, sourceName string) string {
	base := canonicalWorkDirName(details, sourceName)
	label := technicalLabel(videoName)
	if label == "" {
		label = technicalLabel(sourceName)
	}
	if label == "" {
		return base
	}
	return safeName(base + " - " + label)
}

func placementInventory(files []sourceFile) []placementFile {
	result := []placementFile{}
	for _, f := range files {
		if classify(f.Entry.Name) == Video {
			result = append(result, placementFile{Relative: f.Relative, Size: f.Entry.Size, SHA1: f.Entry.SHA1})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Relative < result[j].Relative })
	return result
}

func (s *Service) waitPlacedFiles(ctx context.Context, saved placement) ([]sourceFile, error) {
	deadline := time.NewTimer(90 * time.Second)
	defer deadline.Stop()
	for {
		files, err := s.walk(ctx, saved.CID, "")
		if err == nil {
			got := placementInventory(files)
			matches := len(got) == len(saved.Inventory)
			if matches {
				for i := range got {
					if got[i] != saved.Inventory[i] {
						matches = false
						break
					}
				}
			}
			if matches {
				for i := range files {
					files[i].Relative = filepath.Join(saved.Path, files[i].Relative)
				}
				return files, nil
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, fmt.Errorf("115 分类副本内容尚未完整，请核对后续跑；不会重复复制")
		case <-time.After(time.Second):
		}
	}
}

func (s *Service) waitSelectivePlacedFiles(ctx context.Context, saved placement) ([]sourceFile, error) {
	deadline := time.NewTimer(90 * time.Second)
	defer deadline.Stop()
	for {
		matchedAll := true
		out := make([]sourceFile, 0)
		for _, group := range saved.FileCopies {
			entries, err := s.Pan.List(ctx, group.TargetCID)
			if err != nil {
				matchedAll = false
				break
			}
			beforeSet := make(map[string]bool, len(group.Before))
			for _, id := range group.Before {
				beforeSet[id] = true
			}
			used := make(map[string]bool, len(group.Files))
			for _, want := range group.Files {
				var found *pan115.Entry
				for i := range entries {
					e := &entries[i]
					if e.Directory || beforeSet[e.ID] || used[e.ID] {
						continue
					}
					if e.Name == want.Relative && e.Size == want.Size && (want.SHA1 == "" || strings.EqualFold(e.SHA1, want.SHA1)) {
						found = e
						break
					}
				}
				if found == nil {
					matchedAll = false
					break
				}
				used[found.ID] = true
				out = append(out, sourceFile{Entry: *found, Relative: filepath.Join(group.RelativePath, found.Name)})
			}
			if !matchedAll {
				break
			}
		}
		if matchedAll {
			return out, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, fmt.Errorf("115 分类增量副本尚未完整，请核对后续跑；不会重复复制")
		case <-time.After(time.Second):
		}
	}
}

// filterReceivedForPlacement determines which received videos should actually
// be copied into the 115 Library. Unselected files stay untouched in the 115
// Inbox until automatic receive-directory cleanup removes them.
//
// Movies keep full multi-version / quality-wash support: only exact same-SHA1
// duplicates already published for the same TMDB movie are skipped before
// library placement.
//
// TV series skip episodes that are already published in the library and would
// lose under TVVersionPolicy (e.g. "keep" or lower/equal quality under
// "quality"), so follow-up packs only copy genuinely new or higher-quality
// episodes into the library.
type jobUpgradeHint struct {
	AllowUpgrade       bool `json:"allow_upgrade"`
	SkipWatchedUpgrade bool `json:"skip_watched_upgrade"`
}

func (s *Service) readJobUpgradeHint(ctx context.Context, job *store.TransferJob) jobUpgradeHint {
	if s == nil || s.Store == nil || job == nil || strings.TrimSpace(job.ID) == "" {
		return jobUpgradeHint{}
	}
	var h jobUpgradeHint
	_ = s.Store.GetSetting(ctx, "rss_job_hint:"+job.ID, &h)
	return h
}

func (s *Service) filterReceivedForPlacement(ctx context.Context, details *tmdb.Details, sourceFiles []sourceFile) (selected []sourceFile, skipped []sourceFile, err error) {
	return s.filterReceivedForPlacementWithUpgrade(ctx, details, sourceFiles, jobUpgradeHint{})
}

func (s *Service) filterReceivedForPlacementWithUpgrade(ctx context.Context, details *tmdb.Details, sourceFiles []sourceFile, upgrade jobUpgradeHint) (selected []sourceFile, skipped []sourceFile, err error) {
	videos := make([]sourceFile, 0, len(sourceFiles))
	for _, f := range sourceFiles {
		if classify(f.Entry.Name) == Video {
			videos = append(videos, f)
		}
	}
	if details == nil || details.ID <= 0 || len(videos) == 0 {
		return videos, nil, nil
	}
	o := s.Options(ctx)
	versionPolicy := o.Policy(details.Kind)
	links, err := s.Store.ListLinks(ctx)
	if err != nil {
		return nil, nil, err
	}
	mediaList, err := s.Store.ListMedia(ctx)
	if err != nil {
		return nil, nil, err
	}
	byMedia := make(map[string]store.MediaEntry, len(mediaList))
	for _, m := range mediaList {
		byMedia[m.RemoteID] = m
	}
	publishedSHA1 := map[string]bool{}
	activeByGroup := map[string][]store.MediaLink{}
	activeTVLinks := []store.MediaLink{}
	activeMovieLinks := []store.MediaLink{}
	for _, l := range links {
		if l.Deleted != "" || l.OutputPath == "" || l.Kind != details.Kind || l.TMDBID != details.ID {
			continue
		}
		if m, ok := byMedia[l.RemoteID]; ok {
			if sha := strings.ToUpper(strings.TrimSpace(m.SHA1)); sha != "" {
				publishedSHA1[sha] = true
			}
		}
		if l.VersionGroup != "" {
			activeByGroup[l.VersionGroup] = append(activeByGroup[l.VersionGroup], l)
		}
		if details.Kind == "tv" {
			activeTVLinks = append(activeTVLinks, l)
		} else if details.Kind == "movie" {
			activeMovieLinks = append(activeMovieLinks, l)
		}
	}
	if len(publishedSHA1) == 0 && len(activeByGroup) == 0 && len(activeMovieLinks) == 0 {
		return videos, nil, nil
	}

	var watched store.WatchedState
	if upgrade.AllowUpgrade && upgrade.SkipWatchedUpgrade && s.Watched != nil {
		watched = s.Watched(ctx, details.Kind, details.ID)
	}

	// Movies: when per-subscription upgrade wash is enabled, only copy strictly higher-quality
	// unwatched upgrades; otherwise preserve global multi-version / quality-wash behavior (only skip SHA1 dups).
	if details.Kind == "movie" {
		now := time.Now().UTC()
		for _, f := range videos {
			if sha := strings.ToUpper(strings.TrimSpace(f.Entry.SHA1)); sha != "" && publishedSHA1[sha] {
				skipped = append(skipped, f)
				continue
			}
			if upgrade.AllowUpgrade && len(activeMovieLinks) > 0 {
				if upgrade.SkipWatchedUpgrade && watched.Configured && (!watched.Reachable || watched.MoviePlayed) {
					skipped = append(skipped, f)
					continue
				}
				incoming := store.MediaLink{Quality: ParseQuality(f.Entry.Name), IngestedAt: now}
				beatsAll := true
				for _, old := range activeMovieLinks {
					if !preferStrictUpgrade(incoming, old) {
						beatsAll = false
						break
					}
				}
				if !beatsAll {
					skipped = append(skipped, f)
					continue
				}
			}
			selected = append(selected, f)
		}
		return selected, skipped, nil
	}

	// TV series with coexist policy (and no explicit per-subscription wash): only skip exact SHA1 duplicates.
	if versionPolicy == "coexist" && !upgrade.AllowUpgrade {
		for _, f := range videos {
			if sha := strings.ToUpper(strings.TrimSpace(f.Entry.SHA1)); sha != "" && publishedSHA1[sha] {
				skipped = append(skipped, f)
				continue
			}
			selected = append(selected, f)
		}
		return selected, skipped, nil
	}

	epRe, err := regexp.Compile(o.EpisodeRegex)
	if err != nil {
		return videos, nil, nil
	}
	now := time.Now().UTC()
	for _, f := range videos {
		if sha := strings.ToUpper(strings.TrimSpace(f.Entry.SHA1)); sha != "" && publishedSHA1[sha] {
			skipped = append(skipped, f)
			continue
		}
		if len(epRe.FindAllStringSubmatch(f.Entry.Name, -1)) != 1 {
			selected = append(selected, f)
			continue
		}
		matches := epRe.FindStringSubmatch(f.Entry.Name)
		if len(matches) < 3 {
			selected = append(selected, f)
			continue
		}
		ep := Episode{}
		fmt.Sscanf(matches[1], "%d", &ep.Season)
		fmt.Sscanf(matches[2], "%d", &ep.Start)
		ep.End = ep.Start
		if len(matches) > 3 && matches[3] != "" {
			fmt.Sscanf(matches[3], "%d", &ep.End)
		}
		if ep.Season < 0 || ep.Start < 1 || ep.End < ep.Start || ep.End > 999 || ep.Season > 99 {
			selected = append(selected, f)
			continue
		}
		part := templateValues(details, f.Entry.Name, ep)["part"]
		vg := fmt.Sprintf("tv:%d:%d:%d-%d:%s", details.ID, ep.Season, ep.Start, ep.End, part)
		overlapsOtherGroup := false
		for _, old := range activeTVLinks {
			if old.Season == ep.Season && old.Episode <= ep.End && old.EpisodeEnd >= ep.Start && old.VersionGroup != vg {
				overlapsOtherGroup = true
				break
			}
		}
		if overlapsOtherGroup {
			selected = append(selected, f)
			continue
		}
		existing := activeByGroup[vg]
		if len(existing) == 0 {
			selected = append(selected, f)
			continue
		}
		incoming := store.MediaLink{Quality: ParseQuality(f.Entry.Name), IngestedAt: now}
		if upgrade.AllowUpgrade {
			if upgrade.SkipWatchedUpgrade && watched.Configured {
				if !watched.Reachable {
					skipped = append(skipped, f)
					continue
				}
				played := false
				for e := ep.Start; e <= ep.End; e++ {
					if watched.IsEpisodePlayed(ep.Season, e) {
						played = true
						break
					}
				}
				if played {
					skipped = append(skipped, f)
					continue
				}
			}
			beatsAll := true
			for _, old := range existing {
				if !preferStrictUpgrade(incoming, old) {
					beatsAll = false
					break
				}
			}
			if !beatsAll {
				skipped = append(skipped, f)
				continue
			}
			selected = append(selected, f)
			continue
		}
		beatsAll := true
		for _, old := range existing {
			if !preferVersion(versionPolicy, incoming, old) {
				beatsAll = false
				break
			}
		}
		if !beatsAll {
			skipped = append(skipped, f)
			continue
		}
		selected = append(selected, f)
	}
	return selected, skipped, nil
}

// canonicalWorkDirName returns a clean library folder name ("Title (Year)" or "Title")
// instead of leaking temporary staging names like "[接收中-xxxx]" into the 115 library.
func canonicalWorkDirName(details *tmdb.Details, fallback string) string {
	if details != nil {
		title := safeName(strings.TrimSpace(details.Title))
		if title != "" {
			if details.Year > 0 {
				return fmt.Sprintf("%s (%d)", title, details.Year)
			}
			return title
		}
	}
	return fallback
}

// findExistingLibraryWorkDir looks for an existing canonical directory for the
// given work under category/subcategory (preferring clean folders without [v-]
// or [接收中-] suffixes).
func (s *Service) findExistingLibraryWorkDir(ctx context.Context, subcategoryCID, category, subcategory, sourceName string, details *tmdb.Details) (cid string, relPath string) {
	entries, err := s.Pan.List(ctx, subcategoryCID)
	if err != nil {
		return "", ""
	}
	canonicalName := canonicalWorkDirName(details, "")
	knownNames := map[string]bool{}
	if canonicalName != "" {
		knownNames[canonicalName] = true
	}
	if details != nil && details.ID > 0 {
		prefix := filepath.ToSlash(filepath.Join(category, subcategory)) + "/"
		if links, err := s.Store.ListLinks(ctx); err == nil {
			if mediaList, err := s.Store.ListMedia(ctx); err == nil {
				byMedia := make(map[string]store.MediaEntry, len(mediaList))
				for _, m := range mediaList {
					byMedia[m.RemoteID] = m
				}
				for _, l := range links {
					if l.Deleted != "" || l.OutputPath == "" || l.Kind != details.Kind || l.TMDBID != details.ID {
						continue
					}
					if m, ok := byMedia[l.RemoteID]; ok {
						rp := strings.TrimPrefix(filepath.ToSlash(m.RemotePath), "/")
						if strings.HasPrefix(rp, prefix) {
							rest := strings.TrimPrefix(rp, prefix)
							if top := strings.SplitN(rest, "/", 2)[0]; top != "" {
								knownNames[top] = true
							}
						}
					}
				}
			}
		}
	}
	isClean := func(name string) bool {
		if strings.Contains(name, "[v-") || strings.Contains(name, "[接收中-") {
			return false
		}
		// For movies, never treat an old single-release scene folder (e.g. "[怒之杀 2026]...2160p.WEB-DL")
		// as the parent work directory; prefer or create the clean canonical "Title (Year)" folder.
		if details != nil && details.Kind == "movie" && canonicalName != "" && name != canonicalName && technicalLabel(name) != "" {
			return false
		}
		return true
	}
	_, sourceIsSeasonOnly := parseSeasonFolderNumber(sourceName)
	var fallback *pan115.Entry
	for i := range entries {
		e := &entries[i]
		if !e.Directory {
			continue
		}
		if canonicalName != "" && e.Name == canonicalName {
			return e.ID, filepath.Join(category, subcategory, e.Name)
		}
		matches := (!sourceIsSeasonOnly && e.Name == sourceName) || knownNames[e.Name]
		if !matches && details != nil && details.ID > 0 {
			if hint := tmdb.ExtractHint(e.Name); hint.TMDBID == details.ID {
				matches = true
			}
		}
		if !matches {
			continue
		}
		if isClean(e.Name) {
			return e.ID, filepath.Join(category, subcategory, e.Name)
		}
		if details != nil && details.Kind == "movie" && canonicalName != "" {
			continue
		}
		if fallback == nil {
			fallback = e
		}
	}
	if fallback != nil {
		return fallback.ID, filepath.Join(category, subcategory, fallback.Name)
	}
	return "", ""
}

type seasonDirTarget struct {
	cid      string
	relPath  string
	priority int
}

func (s *Service) resolveSelectiveDestDir(ctx context.Context, showCID, showPath, sourceName string, file sourceFile, details *tmdb.Details, epRe *regexp.Regexp, overrideSeason int, seasonCache map[int]seasonDirTarget) (string, string, error) {
	// For TV shows, ALWAYS place episodes (and sidecar subtitles) into a
	// unified Season XX (or Specials) folder inside the single show directory.
	// Never drop loose videos at the show root or recreate messy release subfolders.
	if details != nil && details.Kind == "tv" {
		season := inferTVSeason(file, sourceName, epRe, overrideSeason)
		if cached, ok := seasonCache[season]; ok {
			return cached.cid, cached.relPath, nil
		}
		seasonName := canonicalSeasonFolderName(season)
		cid, err := s.ensureDir(ctx, showCID, seasonName)
		if err != nil {
			return "", "", err
		}
		relPath := filepath.Join(showPath, seasonName)
		seasonCache[season] = seasonDirTarget{cid: cid, relPath: relPath, priority: 3}
		return cid, relPath, nil
	}
	relDir := filepath.ToSlash(filepath.Dir(file.Relative))
	if relDir == "." {
		relDir = ""
	}
	if relDir == "" {
		return showCID, showPath, nil
	}
	curCID := showCID
	curPath := showPath
	for _, part := range strings.Split(relDir, "/") {
		if part == "" || part == "." {
			continue
		}
		var err error
		curCID, err = s.ensureDir(ctx, curCID, part)
		if err != nil {
			return "", "", err
		}
		curPath = filepath.Join(curPath, part)
	}
	return curCID, curPath, nil
}

func (s *Service) placeSelectedFiles(ctx context.Context, key string, job *store.TransferJob, subcategoryCID, category, subcategory, sourceName string, details *tmdb.Details, selected []sourceFile, skippedCount int) ([]sourceFile, error) {
	dirName := sourceName
	if details != nil && (details.Kind == "tv" || details.Kind == "movie") && strings.TrimSpace(details.Title) != "" {
		dirName = canonicalWorkDirName(details, sourceName)
	} else if job != nil && (isTemporaryStageName(sourceName, job.ID) || strings.Contains(sourceName, "[接收中-")) {
		dirName = canonicalWorkDirName(details, sourceName)
	}
	showCID, showPath := s.findExistingLibraryWorkDir(ctx, subcategoryCID, category, subcategory, sourceName, details)
	if showCID == "" {
		var err error
		showCID, err = s.ensureDir(ctx, subcategoryCID, dirName)
		if err != nil {
			return nil, err
		}
		showPath = filepath.Join(category, subcategory, dirName)
	}
	o := s.Options(ctx)
	epRe, _ := regexp.Compile(o.EpisodeRegex)
	overrideSeason := 0
	if job != nil && job.Source == "rss" {
		var hint struct {
			Season int `json:"season"`
		}
		if s.Store.GetSetting(ctx, "rss_job_hint:"+job.ID, &hint) == nil && hint.Season > 0 {
			overrideSeason = hint.Season
		}
	}

	seasonCache := map[int]seasonDirTarget{}
	if details != nil && details.Kind == "tv" {
		if children, err := s.Pan.List(ctx, showCID); err == nil {
			for _, child := range children {
				if !child.Directory {
					continue
				}
				if n, ok := parseSeasonFolderNumber(child.Name); ok {
					prio := seasonFolderPriority(child.Name, n)
					if prev, exists := seasonCache[n]; !exists || prio > prev.priority {
						seasonCache[n] = seasonDirTarget{
							cid:      child.ID,
							relPath:  filepath.Join(showPath, child.Name),
							priority: prio,
						}
					}
				}
			}
		}
	}

	// For movies: give each version its own cleanly named subfolder inside the single canonical
	// movie directory (e.g. "怒之杀 (2026)/怒之杀 (2026) - 2160P WEB-DL H265/" and
	// "怒之杀 (2026)/怒之杀 (2026) - UHD BLURAY REMUX HDR HEVC TRUEHD ATMOS/") and co-locate
	// sidecar subtitles with their matching video version.
	movieVideoDest := map[string]seasonDirTarget{}
	var soleMovieDest *seasonDirTarget
	if details != nil && details.Kind == "movie" && strings.TrimSpace(details.Title) != "" {
		existingSubdirs := map[string]string{}
		if children, err := s.Pan.List(ctx, showCID); err == nil {
			for _, child := range children {
				if child.Directory {
					existingSubdirs[child.Name] = child.ID
				}
			}
		}
		videoFiles := []sourceFile{}
		for _, f := range selected {
			if classify(f.Entry.Name) == Video {
				videoFiles = append(videoFiles, f)
			}
		}
		usedFolderNames := map[string]bool{}
		for _, vf := range videoFiles {
			folderName := canonicalMovieVersionFolderName(details, vf.Entry.Name, sourceName)
			// Avoid mixing two distinct releases that share identical tech labels into the same subfolder.
			if existingCID, exists := existingSubdirs[folderName]; exists {
				if subEntries, err := s.Pan.List(ctx, existingCID); err == nil && len(subEntries) > 0 {
					sameFile := false
					for _, se := range subEntries {
						if !se.Directory && (se.Name == vf.Entry.Name || (vf.Entry.SHA1 != "" && strings.EqualFold(se.SHA1, vf.Entry.SHA1))) {
							sameFile = true
							break
						}
					}
					if !sameFile {
						suffix := stableSuffix(vf.Entry.ID)
						if job != nil && job.ID != "" {
							suffix = stableSuffix(job.ID + ":" + vf.Entry.ID)
						}
						folderName = safeName(folderName + " [" + suffix + "]")
					}
				}
			}
			if usedFolderNames[folderName] {
				folderName = safeName(folderName + " [" + stableSuffix(vf.Entry.ID) + "]")
			}
			usedFolderNames[folderName] = true
			verCID, err := s.ensureDir(ctx, showCID, folderName)
			if err != nil {
				return nil, err
			}
			target := seasonDirTarget{cid: verCID, relPath: filepath.Join(showPath, folderName), priority: 3}
			vStem := strings.ToLower(strings.TrimSuffix(vf.Entry.Name, filepath.Ext(vf.Entry.Name)))
			movieVideoDest[vf.Entry.ID] = target
			if vStem != "" {
				movieVideoDest["stem:"+vStem] = target
			}
			if len(videoFiles) == 1 {
				cp := target
				soleMovieDest = &cp
			}
		}
	}

	type destBucket struct {
		cid     string
		relPath string
		files   []sourceFile
	}
	buckets := map[string]*destBucket{}
	order := []string{}
	for _, f := range selected {
		var destCID, destPath string
		var err error
		if details != nil && details.Kind == "movie" && len(movieVideoDest) > 0 {
			if t, ok := movieVideoDest[f.Entry.ID]; ok {
				destCID, destPath = t.cid, t.relPath
			} else if soleMovieDest != nil {
				destCID, destPath = soleMovieDest.cid, soleMovieDest.relPath
			} else {
				subStem := strings.ToLower(strings.TrimSuffix(f.Entry.Name, filepath.Ext(f.Entry.Name)))
				for k, t := range movieVideoDest {
					if !strings.HasPrefix(k, "stem:") {
						continue
					}
					vStem := strings.TrimPrefix(k, "stem:")
					if subStem == vStem || strings.HasPrefix(subStem, vStem+".") || strings.HasPrefix(subStem, vStem+"_") || strings.HasPrefix(subStem, vStem+"-") || strings.HasPrefix(subStem, vStem+" ") {
						destCID, destPath = t.cid, t.relPath
						break
					}
				}
			}
		}
		if destCID == "" {
			destCID, destPath, err = s.resolveSelectiveDestDir(ctx, showCID, showPath, sourceName, f, details, epRe, overrideSeason, seasonCache)
			if err != nil {
				return nil, err
			}
		}
		b, ok := buckets[destCID]
		if !ok {
			b = &destBucket{cid: destCID, relPath: destPath}
			buckets[destCID] = b
			order = append(order, destCID)
		}
		b.files = append(b.files, f)
	}
	sort.Strings(order)

	fileCopies := make([]placementFileCopy, 0, len(order))
	for _, destCID := range order {
		b := buckets[destCID]
		beforeEntries, err := s.Pan.List(ctx, destCID)
		if err != nil {
			return nil, err
		}
		existingNames := map[string]bool{}
		beforeIDs := make([]string, 0, len(beforeEntries))
		for _, e := range beforeEntries {
			beforeIDs = append(beforeIDs, e.ID)
			existingNames[e.Name] = true
		}
		direct := []sourceFile{}
		colliding := []sourceFile{}
		for _, f := range b.files {
			if existingNames[f.Entry.Name] {
				colliding = append(colliding, f)
			} else {
				direct = append(direct, f)
			}
		}
		if len(direct) > 0 {
			copySpec := placementFileCopy{TargetCID: destCID, RelativePath: b.relPath, Before: beforeIDs}
			for _, f := range direct {
				copySpec.Files = append(copySpec.Files, placementFile{Relative: f.Entry.Name, Size: f.Entry.Size, SHA1: f.Entry.SHA1})
				copySpec.SourceIDs = append(copySpec.SourceIDs, f.Entry.ID)
			}
			fileCopies = append(fileCopies, copySpec)
		}
		if len(colliding) > 0 {
			subName := "v-" + stableSuffix(job.ID)
			subCID, err := s.ensureDir(ctx, destCID, subName)
			if err != nil {
				return nil, err
			}
			subBeforeEntries, err := s.Pan.List(ctx, subCID)
			if err != nil {
				return nil, err
			}
			subBeforeIDs := make([]string, 0, len(subBeforeEntries))
			for _, e := range subBeforeEntries {
				subBeforeIDs = append(subBeforeIDs, e.ID)
			}
			copySpec := placementFileCopy{TargetCID: subCID, RelativePath: filepath.Join(b.relPath, subName), Before: subBeforeIDs}
			for _, f := range colliding {
				copySpec.Files = append(copySpec.Files, placementFile{Relative: f.Entry.Name, Size: f.Entry.Size, SHA1: f.Entry.SHA1})
				copySpec.SourceIDs = append(copySpec.SourceIDs, f.Entry.ID)
			}
			fileCopies = append(fileCopies, copySpec)
		}
	}

	saved := placement{
		CID:          showCID,
		Path:         showPath,
		Pending:      true,
		FileCopies:   fileCopies,
		SkippedCount: skippedCount,
	}
	// Persist each group's submission before calling 115 so retries never repeat an uncertain copy.
	if err := s.Store.PutSetting(ctx, key, saved); err != nil {
		return nil, err
	}
	for i := range saved.FileCopies {
		saved.FileCopies[i].Submitted = true
		if err := s.Store.PutSetting(ctx, key, saved); err != nil {
			return nil, err
		}
		if err := s.Pan.Copy(ctx, saved.FileCopies[i].TargetCID, saved.FileCopies[i].SourceIDs...); err != nil {
			return nil, err
		}
	}
	placed, err := s.waitSelectivePlacedFiles(ctx, saved)
	if err != nil {
		return nil, err
	}
	saved.Pending = false
	if err := s.Store.PutSetting(ctx, key, saved); err != nil {
		return nil, err
	}
	videoCount := 0
	for _, p := range placed {
		if classify(p.Entry.Name) == Video {
			videoCount++
		}
	}
	s.Store.Audit(ctx, "library", fmt.Sprintf("115 分类增量归档 %s；新增/升级 %d 个视频，跳过已有 %d 个（接收原件保留待到期清理）", showPath, videoCount, skippedCount))
	return placed, nil
}

// Only one directory copy is needed for new works; TV follow-ups and partial
// upgrades selectively copy only the files needed by the library.
func (s *Service) placeReceived(ctx context.Context, cfg DirectoryConfig, job *store.TransferJob, details *tmdb.Details) ([]sourceFile, error) {
	key := "placement:" + job.ID
	var saved placement
	err := s.Store.GetSetting(ctx, key, &saved)
	if err == nil {
		if saved.AlreadyInLibrary {
			return nil, nil
		}
		if len(saved.FileCopies) > 0 {
			for i := range saved.FileCopies {
				if !saved.FileCopies[i].Submitted {
					saved.FileCopies[i].Submitted = true
					if err := s.Store.PutSetting(ctx, key, saved); err != nil {
						return nil, err
					}
					if err := s.Pan.Copy(ctx, saved.FileCopies[i].TargetCID, saved.FileCopies[i].SourceIDs...); err != nil {
						return nil, err
					}
				}
			}
			placed, err := s.waitSelectivePlacedFiles(ctx, saved)
			if err != nil {
				return nil, err
			}
			if saved.Pending {
				saved.Pending = false
				if err := s.Store.PutSetting(ctx, key, saved); err != nil {
					return nil, err
				}
			}
			return placed, nil
		}
		if saved.CID != "" && len(saved.Inventory) > 0 {
			return s.waitPlacedFiles(ctx, saved)
		}
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	category, subcategory := s.mediaDirectories(ctx, details)
	if subcategory == "" {
		return nil, fmt.Errorf("分类不明确，需要人工指定")
	}
	catCID, err := s.ensureDir(ctx, cfg.LibraryCID, category)
	if err != nil {
		return nil, err
	}
	targetCID, err := s.ensureDir(ctx, catCID, subcategory)
	if err != nil {
		return nil, err
	}
	children, err := s.Pan.List(ctx, job.StageCID)
	if err != nil {
		return nil, err
	}
	parents, err := s.Pan.List(ctx, cfg.InboxCID)
	if err != nil {
		return nil, err
	}
	var source pan115.Entry
	for _, entry := range parents {
		if entry.ID == job.StageCID && entry.Directory {
			source = entry
			break
		}
	}
	if source.ID == "" {
		return nil, fmt.Errorf("接收目录不在配置的接收位置")
	}
	// Unwrap only our receive staging folder, never a work's sole season folder.
	if isTemporaryStageName(source.Name, job.ID) && len(children) == 1 && children[0].Directory {
		source = children[0]
	}
	sourceFiles, err := s.walk(ctx, source.ID, "")
	if err != nil {
		return nil, err
	}
	inventory := placementInventory(sourceFiles)
	if len(inventory) == 0 {
		return nil, fmt.Errorf("接收目录没有可归档的视频")
	}
	if saved.CID != "" {
		saved.Inventory = inventory
		if err := s.Store.PutSetting(ctx, key, saved); err != nil {
			return nil, err
		}
		return s.waitPlacedFiles(ctx, saved)
	}

	if !saved.Pending {
		selected, skipped, filterErr := s.filterReceivedForPlacementWithUpgrade(ctx, details, sourceFiles, s.readJobUpgradeHint(ctx, job))
		if filterErr != nil {
			return nil, filterErr
		}
		if len(selected) == 0 && len(skipped) > 0 {
			existingCID, existingPath := s.findExistingLibraryWorkDir(ctx, targetCID, category, subcategory, source.Name, details)
			saved = placement{
				CID:              existingCID,
				Path:             existingPath,
				AlreadyInLibrary: true,
				SkippedCount:     len(skipped),
			}
			if err := s.Store.PutSetting(ctx, key, saved); err != nil {
				return nil, err
			}
			s.Store.Audit(ctx, "library", fmt.Sprintf("115 整理目录已存在全部 %d 个视频，本次跳过归档；接收目录原件保留待到期清理", len(skipped)))
			return nil, nil
		}
		o := s.Options(ctx)
		existingTVDir := ""
		if details != nil && details.Kind == "tv" && details.ID > 0 {
			existingTVDir, _ = s.findExistingLibraryWorkDir(ctx, targetCID, category, subcategory, source.Name, details)
		}
		unifiedWork := details != nil && (details.Kind == "tv" || details.Kind == "movie") && strings.TrimSpace(details.Title) != ""
		if len(skipped) > 0 || existingTVDir != "" || unifiedWork || (isTemporaryStageName(source.Name, job.ID) && details != nil && strings.TrimSpace(details.Title) != "") {
			epRe, _ := regexp.Compile(o.EpisodeRegex)
			toPlace := append([]sourceFile(nil), selected...)
			toPlace = append(toPlace, matchingSidecarSubtitles(sourceFiles, selected, epRe, details != nil && details.Kind == "movie")...)
			return s.placeSelectedFiles(ctx, key, job, targetCID, category, subcategory, source.Name, details, toPlace, len(skipped))
		}
	}

	seen := map[string]bool{}
	placementPath := filepath.Join(category, subcategory, source.Name)
	if saved.Pending {
		targetCID, source.Name = saved.TargetCID, saved.Name
		if saved.Path != "" {
			placementPath = saved.Path
		}
		for _, id := range saved.Before {
			seen[id] = true
		}
	} else {
		before, err := s.Pan.List(ctx, targetCID)
		if err != nil {
			return nil, err
		}
		for _, entry := range before {
			if entry.Name == source.Name {
				wrapper := source.Name + " [v-" + stableSuffix(job.ID) + "]"
				targetCID, err = s.ensureDir(ctx, targetCID, wrapper)
				if err != nil {
					return nil, err
				}
				placementPath = filepath.Join(category, subcategory, wrapper, source.Name)
				before, err = s.Pan.List(ctx, targetCID)
				if err != nil {
					return nil, err
				}
				break
			}
		}
		saved = placement{TargetCID: targetCID, Name: source.Name, Path: placementPath, Pending: true, Inventory: inventory}
		for _, entry := range before {
			seen[entry.ID] = true
			saved.Before = append(saved.Before, entry.ID)
			if entry.Directory && entry.Name == source.Name {
				return nil, fmt.Errorf("115 本次版本目录已存在副本 %s，请核对后重试", source.Name)
			}
		}
		// Persist the attempt before calling 115 so retries never repeat an uncertain copy.
		if err := s.Store.PutSetting(ctx, key, saved); err != nil {
			return nil, err
		}
		if err := s.Pan.Copy(ctx, targetCID, source.ID); err != nil {
			return nil, err
		}
	}
	deadline := time.NewTimer(90 * time.Second)
	defer deadline.Stop()
	for {
		entries, err := s.Pan.List(ctx, targetCID)
		if err == nil {
			for _, entry := range entries {
				if seen[entry.ID] || !entry.Directory || entry.Name != source.Name {
					continue
				}
				saved = placement{CID: entry.ID, Path: placementPath, Inventory: inventory}
				if err := s.Store.PutSetting(ctx, key, saved); err != nil {
					return nil, err
				}
				s.Store.Audit(ctx, "library", fmt.Sprintf("115 分类归档 %s/%s/%s；接收原件保留，未上传刮削信息", category, subcategory, entry.Name))
				return s.waitPlacedFiles(ctx, saved)
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, fmt.Errorf("115 分类副本尚未出现，请先检查目标目录再重试")
		case <-time.After(3 * time.Second):
		}
	}
}
