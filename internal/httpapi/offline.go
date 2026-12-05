package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/local/115-direct/internal/pan115"
)

func (s *Server) listOfflineTasks(w http.ResponseWriter, r *http.Request) {
	provider, ok := s.Pan.(pan115.OfflineProvider)
	if !ok {
		writeError(w, 501, "offline_unsupported", "当前 115 接口不支持离线下载查询")
		return
	}
	page, _ := strconv.ParseInt(r.URL.Query().Get("page"), 10, 64)
	if page < 1 {
		page = 1
	}
	res, err := provider.ListOfflineTasks(r.Context(), page)
	if err != nil {
		writeError(w, 502, "offline_list_failed", "获取 115 离线任务失败："+err.Error())
		return
	}
	defaultCID := ""
	if s.Jobs != nil {
		defaultCID = s.Jobs.Directories(r.Context()).InboxCID
	}
	writeJSON(w, 200, map[string]any{
		"tasks":       res.Tasks,
		"total":       res.Total,
		"count":       res.Count,
		"page":        res.Page,
		"page_count":  res.PageCount,
		"quota":       res.Quota,
		"default_cid": defaultCID,
	})
}

func (s *Server) addOfflineTasks(w http.ResponseWriter, r *http.Request) {
	provider, ok := s.Pan.(pan115.OfflineProvider)
	if !ok {
		writeError(w, 501, "offline_unsupported", "当前 115 接口不支持离线下载")
		return
	}
	var input struct {
		Text      string   `json:"text"`
		URLs      []string `json:"urls"`
		TargetCID string   `json:"target_cid"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	combined := strings.TrimSpace(input.Text)
	if len(input.URLs) > 0 {
		combined = strings.TrimSpace(combined + "\n" + strings.Join(input.URLs, "\n"))
	}
	links := pan115.ExtractOfflineLinks(combined, true)
	if len(links) == 0 {
		writeError(w, 400, "invalid_links", "未识别到有效的磁力（magnet:）、ED2K 或直链下载地址")
		return
	}
	if len(links) > 30 {
		writeError(w, 400, "too_many_links", "单次最多提交 30 条离线下载任务")
		return
	}
	targetCID := strings.TrimSpace(input.TargetCID)
	if targetCID == "" && s.Jobs != nil {
		targetCID = s.Jobs.Directories(r.Context()).InboxCID
	}
	hashes, err := provider.AddOfflineTasks(r.Context(), links, targetCID)
	if err != nil {
		writeError(w, 502, "offline_add_failed", "提交 115 离线任务失败："+err.Error())
		return
	}
	s.audit(r, "offline", fmt.Sprintf("提交 %d 条 115 离线下载任务 -> CID=%s", len(links), targetCID))
	writeJSON(w, 200, map[string]any{"ok": true, "submitted": len(links), "hashes": hashes, "target_cid": targetCID})
}

func (s *Server) deleteOfflineTasks(w http.ResponseWriter, r *http.Request) {
	provider, ok := s.Pan.(pan115.OfflineProvider)
	if !ok {
		writeError(w, 501, "offline_unsupported", "当前 115 接口不支持删除离线任务")
		return
	}
	var input struct {
		Hashes      []string `json:"hashes"`
		DeleteFiles bool     `json:"delete_files"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	cleaned := make([]string, 0, len(input.Hashes))
	for _, h := range input.Hashes {
		if h = strings.TrimSpace(h); h != "" {
			cleaned = append(cleaned, h)
		}
	}
	if len(cleaned) == 0 {
		writeError(w, 400, "missing_hashes", "请选择要删除的离线任务")
		return
	}
	if err := provider.DeleteOfflineTasks(r.Context(), cleaned, input.DeleteFiles); err != nil {
		writeError(w, 502, "offline_delete_failed", "删除离线任务失败："+err.Error())
		return
	}
	s.audit(r, "offline", fmt.Sprintf("删除 %d 条 115 离线任务（delete_files=%v）", len(cleaned), input.DeleteFiles))
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) clearOfflineTasks(w http.ResponseWriter, r *http.Request) {
	provider, ok := s.Pan.(pan115.OfflineProvider)
	if !ok {
		writeError(w, 501, "offline_unsupported", "当前 115 接口不支持清理离线任务")
		return
	}
	var input struct {
		Scope string `json:"scope"` // completed | failed | all
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	// Safe flags only (never delete downloaded cloud files automatically).
	var flag int64
	switch input.Scope {
	case "", "completed":
		flag = 0
	case "failed":
		flag = 2
	case "all":
		flag = 1
	default:
		writeError(w, 400, "invalid_scope", "清理范围仅支持 completed、failed 或 all")
		return
	}
	if err := provider.ClearOfflineTasks(r.Context(), flag); err != nil {
		writeError(w, 502, "offline_clear_failed", "清理离线任务列表失败："+err.Error())
		return
	}
	s.audit(r, "offline", "清理 115 离线任务列表：scope="+input.Scope)
	writeJSON(w, 200, map[string]any{"ok": true})
}
