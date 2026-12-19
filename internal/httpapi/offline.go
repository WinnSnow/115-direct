package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/local/115-direct/internal/pan115"
)

const (
	offlineSnapshotTTL    = 10 * time.Second
	offlineMaxScanPages   = 10
	offlineFilterPageSize = 30
)

type offlineListCounts struct {
	All       int `json:"all"`
	Active    int `json:"active"`
	Completed int `json:"completed"`
	Failed    int `json:"failed"`
}

type offlineListSnapshot struct {
	fetchedAt time.Time
	tasks     []pan115.OfflineTask
	total     int64
	quota     int64
	counts    offlineListCounts
	truncated bool
}

func classifyOfflineStatus(status int) string {
	switch status {
	case 2:
		return "completed"
	case -1:
		return "failed"
	default:
		return "active"
	}
}

func (s *Server) invalidateOfflineCache() {
	s.offlineCacheMu.Lock()
	s.offlineCache = nil
	s.offlineCacheMu.Unlock()
}

func (s *Server) loadOfflineSnapshot(ctx context.Context, provider pan115.OfflineProvider, forceRefresh bool) (*offlineListSnapshot, error) {
	if !forceRefresh {
		s.offlineCacheMu.Lock()
		cached := s.offlineCache
		s.offlineCacheMu.Unlock()
		if cached != nil && time.Since(cached.fetchedAt) < offlineSnapshotTTL {
			return cached, nil
		}
	}

	first, err := provider.ListOfflineTasks(ctx, 1)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(first.Tasks))
	all := make([]pan115.OfflineTask, 0, len(first.Tasks))
	appendTasks := func(items []pan115.OfflineTask) {
		for _, t := range items {
			key := strings.TrimSpace(t.InfoHash)
			if key != "" {
				if _, dup := seen[key]; dup {
					continue
				}
				seen[key] = struct{}{}
			}
			all = append(all, t)
		}
	}
	appendTasks(first.Tasks)

	truncated := false
	pagesToFetch := first.PageCount
	if pagesToFetch > offlineMaxScanPages {
		pagesToFetch = offlineMaxScanPages
		truncated = true
	}
	for p := int64(2); p <= pagesToFetch; p++ {
		if ctx.Err() != nil {
			truncated = true
			break
		}
		next, nextErr := provider.ListOfflineTasks(ctx, p)
		if nextErr != nil {
			truncated = true
			break
		}
		appendTasks(next.Tasks)
	}

	var counts offlineListCounts
	counts.All = len(all)
	for _, t := range all {
		switch classifyOfflineStatus(t.Status) {
		case "completed":
			counts.Completed++
		case "failed":
			counts.Failed++
		default:
			counts.Active++
		}
	}
	total := first.Total
	if total < int64(len(all)) {
		total = int64(len(all))
	}

	snap := &offlineListSnapshot{
		fetchedAt: time.Now(),
		tasks:     all,
		total:     total,
		quota:     first.Quota,
		counts:    counts,
		truncated: truncated,
	}
	s.offlineCacheMu.Lock()
	s.offlineCache = snap
	s.offlineCacheMu.Unlock()
	return snap, nil
}

func (s *Server) listOfflineTasks(w http.ResponseWriter, r *http.Request) {
	provider, ok := s.Pan.(pan115.OfflineProvider)
	if !ok {
		writeError(w, 501, "offline_unsupported", "当前 115 接口不支持离线下载查询")
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	if status == "" {
		status = "all"
	}
	switch status {
	case "all", "active", "completed", "failed":
	default:
		writeError(w, 400, "invalid_status", "任务分类仅支持 all、active、completed 或 failed")
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")

	snap, err := s.loadOfflineSnapshot(r.Context(), provider, refresh)
	if err != nil {
		writeError(w, 502, "offline_list_failed", "获取 115 离线任务失败："+err.Error())
		return
	}

	filtered := snap.tasks
	if status != "all" {
		filtered = make([]pan115.OfflineTask, 0, len(snap.tasks))
		for _, t := range snap.tasks {
			if classifyOfflineStatus(t.Status) == status {
				filtered = append(filtered, t)
			}
		}
	}

	filteredTotal := len(filtered)
	pageCount := (filteredTotal + offlineFilterPageSize - 1) / offlineFilterPageSize
	if pageCount < 1 {
		pageCount = 1
	}
	if page > pageCount {
		page = pageCount
	}
	start := (page - 1) * offlineFilterPageSize
	end := start + offlineFilterPageSize
	if start > filteredTotal {
		start = filteredTotal
	}
	if end > filteredTotal {
		end = filteredTotal
	}
	pageTasks := make([]pan115.OfflineTask, end-start)
	copy(pageTasks, filtered[start:end])

	defaultCID := ""
	if s.Jobs != nil {
		defaultCID = s.Jobs.Directories(r.Context()).InboxCID
	}
	writeJSON(w, 200, map[string]any{
		"tasks":          pageTasks,
		"total":          snap.total,
		"filtered_total": filteredTotal,
		"count":          len(pageTasks),
		"page":           page,
		"page_count":     pageCount,
		"quota":          snap.quota,
		"default_cid":    defaultCID,
		"status":         status,
		"counts":         snap.counts,
		"truncated":      snap.truncated,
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
	s.invalidateOfflineCache()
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
	var pendingStageCIDs []string
	if s.Store != nil {
		if items, err := s.Store.ListPendingRSSItemsByHashes(r.Context(), cleaned); err == nil {
			seen := map[string]bool{}
			for _, it := range items {
				if it.StageCID != "" && !seen[it.StageCID] {
					seen[it.StageCID] = true
					pendingStageCIDs = append(pendingStageCIDs, it.StageCID)
				}
			}
		}
		_, _ = s.Store.DeletePendingRSSItemsByHashes(r.Context(), cleaned)
	}
	if s.Pan != nil {
		for _, cid := range pendingStageCIDs {
			if entries, err := s.Pan.List(r.Context(), cid); err == nil && len(entries) == 0 {
				_ = s.Pan.Delete(r.Context(), cid)
			}
		}
	}
	if s.RSS != nil {
		s.RSS.InvalidateOfflineSnap()
	}
	s.invalidateOfflineCache()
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
	s.invalidateOfflineCache()
	s.audit(r, "offline", "清理 115 离线任务列表：scope="+input.Scope)
	writeJSON(w, 200, map[string]any{"ok": true})
}
