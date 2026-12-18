package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/local/115-direct/internal/jellyfin"
)

func (s *Server) playbackPluginStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	values := r.URL.Query()
	page, size := 1, 20
	if values.Has("page") {
		page, _ = strconv.Atoi(values.Get("page"))
	}
	if values.Has("size") {
		size, _ = strconv.Atoi(values.Get("size"))
	}
	filter, query := values.Get("filter"), strings.TrimSpace(values.Get("q"))
	if filter == "" {
		filter = "all"
	}
	if page < 1 || page > 1000000 || size < 1 || size > 100 || utf8.RuneCountInString(query) > 128 ||
		(filter != "all" && filter != "cached" && filter != "failed" && filter != "cooling") {
		writeError(w, 400, "invalid_filter", "筛选或分页参数无效")
		return
	}
	status := s.Jellyfin.PlaybackPlugin(r.Context(), filter, query, page, size)
	if s.Gateway != nil && status.Media != nil {
		s.Gateway.AnnotateProbeFailures(status.Media.Items)
	}
	writeJSON(w, 200, status)
}

func (s *Server) playbackPluginConnectivity(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.Jellyfin.PlaybackConnectivity(r.Context()))
}

func (s *Server) updateProbeSettings(w http.ResponseWriter, r *http.Request) {
	var config jellyfin.ProbeSettings
	if !decodeJSON(w, r, &config) {
		return
	}
	updated, reason := s.Jellyfin.UpdateProbeSettings(r.Context(), config)
	if reason != "" {
		writeProbeError(w, reason)
		return
	}
	s.audit(r, "jellyfin", fmt.Sprintf("更新播放探测参数，采样 %d / %d 字节，有效期 %d 小时，失败冷却 %d 秒", updated.InitialProbeBytes, updated.ExtendedProbeBytes, updated.MetadataMaxAgeHours, *updated.ProbeFailureCooldownSeconds))
	writeJSON(w, 200, updated)
}

func (s *Server) manageProbe(clearCache bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := urlParam(r, "id")
		result, reason := s.Jellyfin.ManageProbe(r.Context(), id, clearCache)
		if reason != "" {
			writeProbeError(w, reason)
			return
		}
		action := "重新探测"
		if clearCache {
			action = "清除播放探测缓存"
		}
		s.audit(r, "jellyfin", fmt.Sprintf("%s item=%s success=%t", action, id, result.OK))
		writeJSON(w, 200, result)
	}
}

func writeProbeError(w http.ResponseWriter, reason string) {
	status, msg := http.StatusBadGateway, "Jellyfin 播放插件请求失败，请检查插件状态和双向连接"
	switch reason {
	case "invalid_settings", "invalid_request":
		status, msg = 400, "探测参数无效，请检查采样范围、时长及超时限制"
	case "invalid_id":
		status, msg = 400, "请填写 32 位 Jellyfin 媒体 ID"
	case "not_found":
		status, msg = 404, "未找到对应的 115 STRM 条目或插件接口"
	case "busy_or_disabled":
		status, msg = 409, "该条目正在处理，或插件优化已关闭，请刷新后重试"
	case "not_configured":
		status, msg = 409, "请先保存 Jellyfin 地址与 API Key"
	case "access_denied":
		msg = "Jellyfin 拒绝访问，请检查 API Key 和管理权限"
	case "save_failed":
		msg = "插件写入失败，请检查 Jellyfin 配置和数据目录权限及剩余空间"
	case "timeout":
		status, msg = 504, "请求 Jellyfin 超时，请刷新查看最新状态"
	}
	writeError(w, status, "playback_plugin_"+reason, msg)
}
