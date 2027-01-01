package organize

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

// Require independent releases, not just a wrapper named "合集". A season,
// multiple encodes of one movie, and a movie with extras are not collections.
func movieFolders(files []sourceFile) map[string]tmdb.Hint {
	folders := map[string]tmdb.Hint{}
	works := map[string]bool{}
	var root string
	for _, f := range files {
		if classify(f.Entry.Name) != Video {
			continue
		}
		dir := filepath.Dir(f.Relative)
		if dir == "." || (root != "" && root != filepath.Dir(dir)) {
			return nil
		}
		root = filepath.Dir(dir)
		if _, exists := folders[dir]; exists || tmdb.ExtractHint(f.Relative).Kind == "tv" || episodeOnlyRE.MatchString(f.Entry.Name) {
			return nil
		}
		folder := tmdb.ExtractHint(filepath.Base(dir))
		video := tmdb.ExtractHint(f.Entry.Name)
		if folder.Year != 0 && video.Year != 0 && folder.Year != video.Year {
			return nil
		}
		h := recognitionHint(filepath.Base(dir), []sourceFile{f})
		if h.Year == 0 {
			h.Year = video.Year
		}
		if h.Title == "" || h.Year == 0 {
			return nil
		}
		folders[dir] = h
		works[fmt.Sprintf("%s:%d", strings.ToLower(h.Title), h.Year)] = true
	}
	if len(works) < 2 {
		return nil
	}
	return folders
}

func (s *Service) splitMovieCollection(ctx context.Context, job *store.TransferJob, files []sourceFile, dirs map[string]pan115.Entry, selection shareSelection) (bool, error) {
	if (job.Source != "web" && job.Source != "wecom" && job.Source != "inbox") || job.TMDBID > 0 || job.TMDBKind == "tv" {
		return false, nil
	}
	// For an incremental receive, inspect the full share for evidence but
	// schedule only the new videos actually present in this staging directory.
	inventory := files
	if selection.Update {
		inventory = make([]sourceFile, 0, len(selection.Snapshot.Files))
		for _, f := range selection.Snapshot.Files {
			inventory = append(inventory, sourceFile{Entry: f.Entry, Relative: f.Relative})
		}
	}
	folders := movieFolders(inventory)
	if len(folders) == 0 {
		return false, nil
	}
	var paths []string
	byDir := map[string][]pan115.Entry{}
	for _, file := range files {
		dir := filepath.Dir(file.Relative)
		if classify(file.Entry.Name) == Video {
			paths = append(paths, dir)
		}
		for dir != "." && dir != "/" {
			if _, ok := folders[dir]; ok {
				byDir[dir] = append(byDir[dir], file.Entry)
				break
			}
			dir = filepath.Dir(dir)
		}
	}
	sort.Strings(paths)
	var children []store.TransferJob
	for _, path := range paths {
		dir := dirs[path]
		h, ok := folders[path]
		if !ok || dir.ID == "" || dir.ParentID == "" || !dir.Directory {
			return false, fmt.Errorf("合集影片目录不完整：%s", path)
		}
		id, err := randomID(12)
		if err != nil {
			return false, err
		}
		expected, _ := json.Marshal([]pan115.Entry{dir})
		actual, _ := json.Marshal(byDir[path])
		title := fmt.Sprintf("%s (%d)", h.Title, h.Year)
		if h.TMDBID > 0 {
			title += fmt.Sprintf(" [tmdbid-%d]", h.TMDBID)
		}
		children = append(children, store.TransferJob{
			ID: id, StageCID: dir.ID, Title: title,
			Expected: expected, Actual: actual,
		})
	}
	if err := s.Store.SplitCollection(ctx, job, children); err != nil {
		return false, err
	}
	for _, child := range children {
		s.Store.Audit(ctx, "recognition", fmt.Sprintf("合集 %s · %s → %s · %s", job.ID, job.Title, child.ID, child.Title))
		s.Enqueue(child.ID)
	}
	s.notify(job, notice.Message{Title: "电影合集已拆分", Body: fmt.Sprintf("%s：%d 部影片分别识别，待确认项请逐部处理。", job.Title, len(children))})
	return true, nil
}

// Never re-receive a child or expand its scope to new files on retry.
func verifyMovieFolder(job *store.TransferJob, files []sourceFile) error {
	var expected []pan115.Entry
	if err := json.Unmarshal(job.Actual, &expected); err != nil {
		return err
	}
	return verifyMovieFiles(expected, files)
}

func verifyMovieFiles(expected []pan115.Entry, files []sourceFile) error {
	if len(expected) == 0 || len(expected) != len(files) {
		return fmt.Errorf("合集影片接收清单已变化，请核对影片目录")
	}
	byID := make(map[string]pan115.Entry, len(expected))
	for _, e := range expected {
		byID[e.ID] = e
	}
	for _, file := range files {
		e := file.Entry
		old, ok := byID[e.ID]
		if !ok || e.Name != old.Name || e.Size != old.Size || !strings.EqualFold(e.SHA1, old.SHA1) {
			return fmt.Errorf("合集影片接收文件已变化：%s", e.Name)
		}
		delete(byID, e.ID)
	}
	return nil
}
