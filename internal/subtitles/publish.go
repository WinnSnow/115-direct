package subtitles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

func localFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("本地文件类型或大小异常")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if now, err := f.Stat(); err != nil || !os.SameFile(info, now) {
		return nil, errors.New("文件正在变更")
	}
	body, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(body)) > limit {
		return nil, errors.New("无法校验本地文件")
	}
	return body, nil
}

func intact(t target) bool {
	if len(t.previous.Tracks) == 0 {
		return false
	}
	for _, v := range t.previous.Tracks {
		if v.File == "" || filepath.Base(v.File) != v.File || v.Hash == "" {
			return false
		}
		b, err := localFile(filepath.Join(filepath.Dir(t.l.OutputPath), v.File), 2*maxBytes)
		if err != nil || store.ContentHash(b) != v.Hash {
			return false
		}
	}
	return true
}

// Called under the organizer's lock. The video may have been moved or
// replaced during network I/O, even when the target basename is unchanged.
func (s *Manager) check(ctx context.Context, cfg organize.DirectoryConfig, t target) error {
	if s.jobs.Directories(ctx) != cfg {
		return errors.New("目录配置已变化，请重新同步")
	}
	if cfg.PendingPath != "" {
		if err := organize.CheckRoots(ctx, s.jobs.Store, cfg); err != nil {
			return errors.New("目录挂载校验失败")
		}
	}
	l, err := s.jobs.Store.MediaLink(ctx, t.m.RemoteID)
	if err != nil || !active(*l) || l.OutputPath != t.l.OutputPath || l.SourcePath != t.l.SourcePath {
		return errors.New("媒体整理记录已变化")
	}
	m, err := s.jobs.Store.GetMediaByRemoteID(ctx, t.m.RemoteID)
	if err != nil || m.ID != t.m.ID || m.SHA1 != t.m.SHA1 || m.RemotePath != t.m.RemotePath || m.STRMPath != l.OutputPath || m.Missing > 0 {
		return errors.New("媒体已移动或换版")
	}
	root := filepath.Clean(cfg.STRMPath)
	rel, err := filepath.Rel(root, l.OutputPath)
	if err != nil || !filepath.IsLocal(rel) || !filepath.IsAbs(root) {
		return errors.New("STRM 不在成品目录内")
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return errors.New("STRM 根目录不存在")
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(l.OutputPath))
	if err != nil || dir != filepath.Join(realRoot, filepath.Dir(rel)) {
		return errors.New("STRM 目录包含未授权的链接")
	}
	path := l.OutputPath
	if l.Mode == "symlink" {
		path, err = filepath.EvalSymlinks(path)
		rel, e := filepath.Rel(cfg.PendingPath, path)
		if err != nil || e != nil || !filepath.IsLocal(rel) || path != l.SourcePath {
			return errors.New("软链接指向异常")
		}
	}
	data, err := localFile(path, 16384)
	if err != nil || !s.jobs.MatchesSTRM(cfg, *m, data) {
		return errors.New("STRM 缺失或播放标识已变化")
	}
	return nil
}

func prior(t target, f pan115.Entry) store.SubtitleTrack {
	for _, old := range t.previous.Tracks {
		if old.SourceID == f.ID || old.Source == f.Name {
			return old
		}
	}
	return store.SubtitleTrack{}
}

func (s *Manager) syncVideo(ctx context.Context, cfg organize.DirectoryConfig, t target, files []pan115.Entry, o Settings) store.SubtitleRecord {
	r := t.previous
	r.Tracks = []store.SubtitleTrack{}
	r.Reason = ""
	r.Status = "synced"
	used := map[string]bool{}
	// Keep previously assigned numbers stable when another same-language
	// track is added ahead of an existing one in alphabetical order.
	sort.SliceStable(files, func(i, j int) bool {
		return prior(t, files[i]).File != "" && prior(t, files[j]).File == ""
	})
	for _, f := range files {
		if ctx.Err() != nil {
			break
		}
		old := prior(t, f)
		tr := store.SubtitleTrack{SourceID: f.ID, Source: f.Name, SHA1: f.SHA1}
		err := s.syncTrack(ctx, cfg, t, f, o, old, &tr, used)
		if err != nil {
			tr.State = "failed"
			if old.File != "" {
				used[old.File] = true
			}
			tr.Reason = err.Error()
			r.Status = "failed"
			if r.Reason == "" {
				r.Reason = tr.Reason
			}
		} else if tr.State == "protected" && r.Status != "failed" {
			r.Status = "protected"
			r.Reason = "保留已有或手动修改的字幕"
		}
		r.Tracks = append(r.Tracks, tr)
	}
	if len(files) == 0 {
		r.Status = "empty"
		r.Reason = "没有与当前版本同名的所选格式字幕"
	}
	// Disabling a format or a remote file disappearing must not delete or
	// lose track of local files. Only retain a verified, previously owned copy.
	for _, old := range t.previous.Tracks {
		if old.File == "" || used[old.File] || old.State == "protected" || old.State == "failed" || filepath.Base(old.File) != old.File {
			continue
		}
		if b, err := localFile(filepath.Join(filepath.Dir(t.l.OutputPath), old.File), 2*maxBytes); err == nil && store.ContentHash(b) == old.Hash {
			old.State = "retained"
			old.Reason = "本次未匹配或未选用此格式，保留已下载文件"
			r.Tracks = append(r.Tracks, old)
		}
	}
	return r
}

func (s *Manager) syncTrack(ctx context.Context, cfg organize.DirectoryConfig, t target, f pan115.Entry, o Settings, old store.SubtitleTrack, tr *store.SubtitleTrack, used map[string]bool) error {
	dir := filepath.Dir(t.l.OutputPath)
	base := stem(filepath.Base(t.l.OutputPath))
	ext := strings.ToLower(filepath.Ext(f.Name))
	keepName := filepath.Base(old.File) == old.File && strings.HasPrefix(old.File, base+".") && strings.HasSuffix(old.File, ext) && !used[old.File]
	if keepName && old.Hash != "" && old.SHA1 != "" && strings.EqualFold(f.SHA1, old.SHA1) && old.State != "failed" {
		if data, err := localFile(filepath.Join(dir, old.File), 2*maxBytes); err == nil && store.ContentHash(data) == old.Hash && (!o.UTF8 || utf8.Valid(data)) {
			*tr = old
			tr.SourceID = f.ID
			tr.Source = f.Name
			used[tr.File] = true
			if old.State != "protected" {
				tr.State = "reused"
				tr.Reason = ""
			}
			return nil
		}
	}
	data, err := s.fetch(ctx, f)
	if err != nil {
		return err
	}
	decoded, encoding, err := decode(data, f.Name)
	if err != nil {
		return err
	}
	tr.Label, tr.Language = identify(decoded, f.Name, o.Detect)
	tr.Encoding = encoding
	if o.UTF8 && encoding != "UTF-8" {
		data = []byte(decoded)
	}
	tr.Hash = store.ContentHash(data)
	tr.Bytes = int64(len(data))
	tr.File = base + "." + tr.Label + "." + tr.Language + ext
	if keepName && strings.TrimRight(old.Label, "0123456789") == tr.Label && old.Language == tr.Language {
		tr.File = old.File
	}
	for n := 2; used[tr.File]; n++ {
		tr.File = fmt.Sprintf("%s.%s%d.%s%s", base, tr.Label, n, tr.Language, ext)
	}
	used[tr.File] = true
	tr.Label = strings.TrimSuffix(strings.TrimPrefix(tr.File, base+"."), "."+tr.Language+ext)

	lock := s.jobs.LibraryMutex()
	lock.Lock()
	defer lock.Unlock()
	if err := s.check(ctx, cfg, t); err != nil {
		return err
	}
	path := filepath.Join(dir, tr.File)
	a, err := s.jobs.Store.Asset(ctx, path)
	if err != nil && !store.IsMissingSetting(err) {
		return errors.New("读取本地字幕归属失败")
	}
	existing, err := localFile(path, 2*maxBytes)
	missing := os.IsNotExist(err)
	owned := a != nil && len(a.Owners) == 1 && a.Owners[0] == t.m.RemoteID
	if !missing {
		if err != nil || !owned || store.ContentHash(existing) != a.Hash {
			tr.State = "protected"
			tr.Reason = "文件已存在或内容发生变化，已保留"
			return nil
		}
		if a.Hash == tr.Hash {
			tr.State = "reused"
			return nil
		}
	} else if a != nil && !owned {
		tr.State = "protected"
		tr.Reason = "字幕路径属于其他版本"
		return nil
	}
	if err := publish(path, data, missing, existing); err != nil {
		return errors.New("字幕写入失败，请检查权限、空间或文件冲突")
	}
	if err := s.jobs.Store.PutAsset(context.WithoutCancel(ctx), store.Asset{Path: path, Hash: tr.Hash, Owners: []string{t.m.RemoteID}}); err != nil {
		return errors.New("已写入字幕但归属记录失败，保留本地文件")
	}
	tr.State = "written"
	return nil
}

func publish(path string, data []byte, missing bool, previous []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".subtitle-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0640); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if missing {
		return os.Link(f.Name(), path)
	}
	now, err := localFile(path, 2*maxBytes)
	if err != nil || store.ContentHash(now) != store.ContentHash(previous) {
		return errors.New("本地文件同时发生修改")
	}
	return os.Rename(f.Name(), path)
}
