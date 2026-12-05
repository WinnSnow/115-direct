package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/local/115-direct/internal/store"
)

type SnapshotInfo struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	Trigger   string    `json:"trigger"`
}

type Manager struct {
	Store   *store.Store
	DataDir string
	KeepMax int
	mu      sync.Mutex
}

func New(st *store.Store, dataDir string) *Manager {
	return &Manager{
		Store:   st,
		DataDir: dataDir,
		KeepMax: 7,
	}
}

func (m *Manager) backupDir() string {
	return filepath.Join(m.DataDir, "backups")
}

func (m *Manager) CreateSnapshot(ctx context.Context, trigger string) (*SnapshotInfo, error) {
	if m.Store == nil || strings.TrimSpace(m.DataDir) == "" {
		return nil, fmt.Errorf("备份目录或存储未初始化")
	}
	if trigger != "scheduled" {
		trigger = "manual"
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	dir := m.backupDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	name := fmt.Sprintf("backup-%s-%s.tar.gz", now.Format("20060102-150405"), trigger)
	tmpDB := filepath.Join(dir, ".tmp-snapshot-"+now.Format("150405")+".db")
	tmpTar := filepath.Join(dir, ".tmp-"+name)
	finalPath := filepath.Join(dir, name)
	defer os.Remove(tmpDB)
	defer os.Remove(tmpTar)

	if err := m.Store.VacuumInto(ctx, tmpDB); err != nil {
		return nil, err
	}

	out, err := os.OpenFile(tmpTar, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)

	addFile := func(srcPath, archiveName string) error {
		info, err := os.Stat(srcPath)
		if err != nil {
			return err
		}
		hdr := &tar.Header{
			Name:    archiveName,
			Mode:    0o600,
			Size:    info.Size(),
			ModTime: now,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		f, err := os.Open(srcPath)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	}

	if err := addFile(tmpDB, "115-direct.db"); err != nil {
		_ = tw.Close()
		_ = gz.Close()
		_ = out.Close()
		return nil, err
	}
	keyPath := filepath.Join(m.DataDir, "master.key")
	includesKey := false
	if _, err := os.Stat(keyPath); err == nil {
		if err := addFile(keyPath, "master.key"); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			_ = out.Close()
			return nil, err
		}
		includesKey = true
	}

	manifest, _ := json.MarshalIndent(map[string]any{
		"format":       "115-direct-backup-v1",
		"created_at":   now.Format(time.RFC3339),
		"trigger":      trigger,
		"includes_key": includesKey,
	}, "", "  ")
	if err := tw.WriteHeader(&tar.Header{
		Name:    "manifest.json",
		Mode:    0o600,
		Size:    int64(len(manifest)),
		ModTime: now,
	}); err != nil {
		_ = tw.Close()
		_ = gz.Close()
		_ = out.Close()
		return nil, err
	}
	if _, err := tw.Write(manifest); err != nil {
		_ = tw.Close()
		_ = gz.Close()
		_ = out.Close()
		return nil, err
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		_ = out.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		_ = out.Close()
		return nil, err
	}
	if err := out.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmpTar, finalPath); err != nil {
		return nil, err
	}

	info, err := os.Stat(finalPath)
	if err != nil {
		return nil, err
	}
	m.pruneLocked()
	return &SnapshotInfo{
		Name:      name,
		Size:      info.Size(),
		CreatedAt: now,
		Trigger:   trigger,
	}, nil
}

func (m *Manager) List() ([]SnapshotInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listLocked()
}

func (m *Manager) listLocked() ([]SnapshotInfo, error) {
	dir := m.backupDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []SnapshotInfo{}, nil
		}
		return nil, err
	}
	items := []SnapshotInfo{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, "backup-") || !strings.HasSuffix(name, ".tar.gz") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		trigger := "manual"
		if strings.Contains(name, "-scheduled.tar.gz") {
			trigger = "scheduled"
		}
		items = append(items, SnapshotInfo{
			Name:      name,
			Size:      info.Size(),
			CreatedAt: info.ModTime().UTC(),
			Trigger:   trigger,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})
	return items, nil
}

func (m *Manager) ResolvePath(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") ||
		!strings.HasPrefix(name, "backup-") || !strings.HasSuffix(name, ".tar.gz") {
		return "", fmt.Errorf("无效的快照文件名")
	}
	p := filepath.Join(m.backupDir(), name)
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() {
		return "", os.ErrNotExist
	}
	return p, nil
}

func (m *Manager) Delete(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, err := m.ResolvePath(name)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

func (m *Manager) pruneLocked() {
	keep := m.KeepMax
	if keep < 1 {
		keep = 7
	}
	items, err := m.listLocked()
	if err != nil || len(items) <= keep {
		return
	}
	for _, old := range items[keep:] {
		_ = os.Remove(filepath.Join(m.backupDir(), old.Name))
	}
}
