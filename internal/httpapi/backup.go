package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/local/115-direct/internal/backup"
)

// Non-secret rule keys safe for plain JSON export/import across NAS installs.
var exportableRuleKeys = []string{"organization", "classification", "playback", "logging", "recognition", "scheduler", "sync"}

func (s *Server) backupManager() *backup.Manager {
	if s.Backup != nil {
		return s.Backup
	}
	return backup.New(s.Store, s.DataDir)
}

func (s *Server) listSnapshots(w http.ResponseWriter, _ *http.Request) {
	items, err := s.backupManager().List()
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "keep_max": s.backupManager().KeepMax})
}

func (s *Server) createSnapshot(w http.ResponseWriter, r *http.Request) {
	snap, err := s.backupManager().CreateSnapshot(r.Context(), "manual")
	if err != nil {
		writeInternal(w, err)
		return
	}
	s.audit(r, "backup", "手动创建完整数据库与密钥快照："+snap.Name)
	writeJSON(w, 201, map[string]any{"item": snap})
}

func (s *Server) downloadSnapshot(w http.ResponseWriter, r *http.Request) {
	name := urlParam(r, "name")
	p, err := s.backupManager().ResolvePath(name)
	if err != nil {
		writeError(w, 404, "not_found", "备份快照不存在")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeError(w, 404, "not_found", "备份快照不存在")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeInternal(w, err)
		return
	}
	s.audit(r, "backup", "下载完整快照备份："+name)
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, info.ModTime(), f)
}

func (s *Server) deleteSnapshot(w http.ResponseWriter, r *http.Request) {
	name := urlParam(r, "name")
	if err := s.backupManager().Delete(name); err != nil {
		writeError(w, 404, "not_found", "备份快照不存在")
		return
	}
	s.audit(r, "backup", "删除备份快照："+name)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) exportRuleConfig(w http.ResponseWriter, r *http.Request) {
	bundle := map[string]any{
		"format":      "115-direct-rules-v1",
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"settings":    map[string]any{},
	}
	settingsMap := bundle["settings"].(map[string]any)
	for _, key := range exportableRuleKeys {
		var val map[string]any
		if err := s.Store.GetSetting(r.Context(), key, &val); err == nil && val != nil {
			settingsMap[key] = val
		}
	}
	raw, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		writeInternal(w, err)
		return
	}
	s.audit(r, "backup", "导出策略与规则配置 JSON")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="115-direct-rules-%s.json"`, time.Now().Format("20060102")))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write(raw)
}

func (s *Server) importRuleConfig(w http.ResponseWriter, r *http.Request) {
	var bundle struct {
		Format   string                    `json:"format"`
		Settings map[string]map[string]any `json:"settings"`
	}
	if !decodeJSON(w, r, &bundle) {
		return
	}
	if bundle.Format != "115-direct-rules-v1" || len(bundle.Settings) == 0 {
		writeError(w, 400, "invalid_bundle", "无效的规则配置文件格式（需为 115-direct-rules-v1）")
		return
	}
	allowed := map[string]bool{}
	for _, k := range exportableRuleKeys {
		allowed[k] = true
	}
	applied := []string{}
	for key, val := range bundle.Settings {
		if !allowed[key] || val == nil {
			continue
		}
		if err := s.Store.PutSetting(r.Context(), key, val); err != nil {
			writeInternal(w, err)
			return
		}
		applied = append(applied, key)
	}
	if len(applied) == 0 {
		writeError(w, 400, "empty_import", "配置包中不包含可导入的策略项")
		return
	}
	s.audit(r, "backup", fmt.Sprintf("导入策略规则配置：%v", applied))
	writeJSON(w, 200, map[string]any{"ok": true, "applied": applied})
}
