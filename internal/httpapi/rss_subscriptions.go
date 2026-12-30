package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/rsssub"
	"github.com/local/115-direct/internal/store"
)

func (s *Server) listRSSSources(w http.ResponseWriter, r *http.Request) {
	var ext rsssub.ExternalSourcesConfig
	var sources []rsssub.SourceMeta
	if s.RSS != nil {
		ext = s.RSS.ExternalConfig(r.Context())
		sources = s.RSS.AllSources(r.Context())
	} else {
		ext = rsssub.DefaultExternalSourcesConfig()
		sources = rsssub.BuiltinSources()
	}
	writeJSON(w, 200, map[string]any{
		"sources":  sources,
		"external": ext.Masked(),
	})
}

func (s *Server) getRSSConfig(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	writeJSON(w, 200, s.RSS.ExternalConfig(r.Context()).Masked())
}

func (s *Server) saveRSSConfig(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var cfg rsssub.ExternalSourcesConfig
	if !decodeJSON(w, r, &cfg) {
		return
	}
	saved, err := s.RSS.SaveExternalConfig(r.Context(), cfg)
	if err != nil {
		writeError(w, 400, "invalid_rss_config", err.Error())
		return
	}
	s.audit(r, "settings", "更新聚合追更外部源与 CMS 推送配置")
	writeJSON(w, 200, saved.Masked())
}

func (s *Server) checkPanSou(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var input struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	_ = decodeJSON(w, r, &input)
	writeJSON(w, 200, s.RSS.CheckPanSou(r.Context(), input.URL, input.Token))
}

func (s *Server) checkCustomRSSFeed(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var input struct {
		ID            string `json:"id"`
		URL           string `json:"url"`
		StripTrackers *bool  `json:"strip_trackers"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	strip := true
	if input.StripTrackers != nil {
		strip = *input.StripTrackers
	}
	writeJSON(w, 200, s.RSS.CheckCustomFeed(r.Context(), input.ID, input.URL, strip))
}

func (s *Server) checkCMSPush(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var input struct {
		Mode          string `json:"mode"`
		URL           string `json:"url"`
		Token         string `json:"token"`
		ForwardURL    string `json:"forward_url"`
		WeComCorpID   string `json:"wecom_corp_id"`
		WeComToken    string `json:"wecom_token"`
		WeComAESKey   string `json:"wecom_aes_key"`
	}
	_ = decodeJSON(w, r, &input)
	probe := rsssub.ExternalSourcesConfig{
		CMSMode:        input.Mode,
		CMSURL:         input.URL,
		CMSToken:       input.Token,
		CMSForwardURL:  input.ForwardURL,
		CMSWeComCorpID: input.WeComCorpID,
		CMSWeComToken:  input.WeComToken,
		CMSWeComAESKey: input.WeComAESKey,
	}
	writeJSON(w, 200, s.RSS.CheckCMS(r.Context(), probe))
}

func (s *Server) checkCMSJellyfin(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var input struct {
		URL    string `json:"url"`
		APIKey string `json:"api_key"`
	}
	_ = decodeJSON(w, r, &input)
	writeJSON(w, 200, s.RSS.CheckCMSJellyfin(r.Context(), input.URL, input.APIKey))
}

func (s *Server) pushToCMS(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var req struct {
		Items []rsssub.CMSPushItem `json:"items"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	res, err := s.RSS.PushToCMS(r.Context(), req.Items)
	if err != nil {
		writeError(w, 400, "cms_push_failed", err.Error())
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) searchMedia(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	params := r.URL.Query()
	page, _ := strconv.Atoi(strings.TrimSpace(params.Get("page")))
	res, err := s.RSS.SearchMedia(r.Context(), rsssub.DiscoverRequest{
		Query: params.Get("q"), Kind: params.Get("kind"), Page: max(page, 1),
	})
	if err != nil {
		writeError(w, 502, "media_search_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) searchRSS(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var req rsssub.SearchRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	res, err := s.RSS.Search(r.Context(), req)
	if err != nil {
		writeError(w, 400, "rss_search_failed", err.Error())
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) checkRSSShares(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var req struct {
		Items []rsssub.ShareCheckInput `json:"items"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	results := s.RSS.CheckSharesBatch(r.Context(), req.Items)
	writeJSON(w, 200, map[string]any{"results": results})
}

func (s *Server) inspectRSSResource(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, http.StatusServiceUnavailable, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var req rsssub.InspectRequest
	// Do not echo unknown fields: a client may have pasted a signed URL.
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "文件预览请求格式不正确")
		return
	}
	res, err := s.RSS.InspectResource(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "rss_inspect_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) submitRSSOffline(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var req rsssub.DirectOfflineRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	items, err := s.RSS.SubmitDirectOffline(r.Context(), req)
	if err != nil {
		writeError(w, 400, "rss_offline_failed", err.Error())
		return
	}
	s.invalidateOfflineCache()
	s.audit(r, "offline", "RSS 聚合搜索提交 115 离线任务："+strconv.Itoa(len(items))+" 条")
	writeJSON(w, 200, map[string]any{"ok": true, "submitted": len(items), "items": items})
}

// A subscription's dedicated feed can contain the same credentials as a
// persistent source. Mask response copies, never the URL used for polling.
func publicRSSSubscription(sub *store.RSSSubscription) *store.RSSSubscription {
	if sub == nil {
		return nil
	}
	out := *sub
	out.CustomURL, _ = rsssub.MaskRSSURL(sub.CustomURL)
	return &out
}

func publicRSSCheck(summary *rsssub.CheckSummary) *rsssub.CheckSummary {
	if summary == nil {
		return nil
	}
	out := *summary
	out.Subscription = publicRSSSubscription(summary.Subscription)
	return &out
}

func (s *Server) listRSSSubscriptions(w http.ResponseWriter, r *http.Request) {
	// Revalidate on every visit; the UI's short-lived copy is session scoped.
	w.Header().Set("Cache-Control", "no-store")
	if s.RSS != nil {
		var items []rsssub.SubscriptionWithProgress
		var refresh bool
		var err error
		if r.URL.Query().Get("view") == "local" {
			items, refresh, err = s.RSS.ListSubscriptionsSnapshot(r.Context())
		} else {
			items, err = s.RSS.ListSubscriptionsWithProgress(r.Context())
		}
		if err != nil {
			writeInternal(w, err)
			return
		}
		for i := range items {
			items[i].CustomURL, _ = rsssub.MaskRSSURL(items[i].CustomURL)
		}
		writeJSON(w, 200, map[string]any{"items": items, "refresh_needed": refresh})
		return
	}
	items, err := s.Store.ListRSSSubscriptions(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	for i := range items {
		items[i].CustomURL, _ = rsssub.MaskRSSURL(items[i].CustomURL)
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) createRSSSubscription(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	var req rsssub.CreateSubscriptionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	sub, summary, err := s.RSS.CreateSubscription(r.Context(), req)
	if err != nil {
		writeError(w, 400, "invalid_rss_subscription", err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{"item": publicRSSSubscription(sub), "summary": publicRSSCheck(summary)})
}

func (s *Server) updateRSSSubscription(w http.ResponseWriter, r *http.Request) {
	id := urlParam(r, "id")
	sub, err := s.Store.GetRSSSubscription(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "not_found", "RSS 追更订阅不存在")
			return
		}
		writeInternal(w, err)
		return
	}
	var input struct {
		Name            *string  `json:"name"`
		Query           *string  `json:"query"`
		Sources         []string `json:"sources"`
		SourcesSet      bool     `json:"sources_set"`
		CustomURL       *string  `json:"custom_url"`
		IncludeKeywords []string `json:"include_keywords"`
		IncludeSet      bool     `json:"include_set"`
		ExcludeKeywords []string `json:"exclude_keywords"`
		ExcludeSet      bool     `json:"exclude_set"`
		Groups          []string `json:"groups"`
		GroupsSet       bool     `json:"groups_set"`
		MinResolution   *int     `json:"min_resolution"`
		ExcludeBatch    *bool    `json:"exclude_batch"`
		IncludeRegex    *string  `json:"include_regex"`
		ExcludeRegex    *string  `json:"exclude_regex"`
		TMDBKind        *string  `json:"tmdb_kind"`
		TMDBID          *int64   `json:"tmdb_id"`
		TMDBTitle       *string  `json:"tmdb_title"`
		SourceSeason    *int     `json:"source_season"`
		Season          *int     `json:"season"`
		EpisodeOffset   *int     `json:"episode_offset"`
		SkipInLibrary      *bool    `json:"skip_in_library"`
		AllowUpgrade       *bool    `json:"allow_upgrade"`
		SkipWatchedUpgrade *bool    `json:"skip_watched_upgrade"`
		AutoOrganize       *bool    `json:"auto_organize"`
		TargetCID       *string  `json:"target_cid"`
		DeliveryTarget  *string  `json:"delivery_target"`
		IntervalMinutes *int     `json:"interval_minutes"`
		SmartSchedule   *bool    `json:"smart_schedule"`
		Enabled         *bool    `json:"enabled"`
		Completed       *bool    `json:"completed"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Name != nil {
		sub.Name = strings.TrimSpace(*input.Name)
	}
	if input.Query != nil {
		sub.Query = strings.TrimSpace(*input.Query)
	}
	if input.SourcesSet || input.Sources != nil {
		sub.Sources = input.Sources
	}
	if input.CustomURL != nil {
		raw := strings.TrimSpace(*input.CustomURL)
		masked, _ := rsssub.MaskRSSURL(sub.CustomURL)
		if raw != masked {
			if strings.Contains(raw, "********") {
				writeError(w, 400, "invalid_custom_url", "修改专用 RSS 地址时请重新填写完整链接")
				return
			}
			sub.CustomURL = raw
		}
	}
	if input.IncludeSet || input.IncludeKeywords != nil {
		sub.IncludeKeywords = input.IncludeKeywords
	}
	if input.ExcludeSet || input.ExcludeKeywords != nil {
		sub.ExcludeKeywords = input.ExcludeKeywords
	}
	if input.GroupsSet || input.Groups != nil {
		sub.Groups = input.Groups
	}
	if input.MinResolution != nil {
		sub.MinResolution = *input.MinResolution
	}
	if input.ExcludeBatch != nil {
		sub.ExcludeBatch = *input.ExcludeBatch
	}
	if input.IncludeRegex != nil {
		sub.IncludeRegex = strings.TrimSpace(*input.IncludeRegex)
	}
	if input.ExcludeRegex != nil {
		sub.ExcludeRegex = strings.TrimSpace(*input.ExcludeRegex)
	}
	if input.TMDBKind != nil {
		k := strings.TrimSpace(*input.TMDBKind)
		if k != "" && k != "movie" && k != "tv" {
			writeError(w, 400, "invalid_kind", "媒体类型仅支持 movie 或 tv")
			return
		}
		sub.TMDBKind = k
	}
	if input.TMDBID != nil {
		if *input.TMDBID < 0 {
			writeError(w, 400, "invalid_tmdb_id", "TMDB ID 无效")
			return
		}
		sub.TMDBID = *input.TMDBID
	}
	if input.TMDBTitle != nil {
		sub.TMDBTitle = strings.TrimSpace(*input.TMDBTitle)
	}
	if input.SourceSeason != nil {
		sub.SourceSeason = *input.SourceSeason
	}
	if input.Season != nil {
		sub.Season = *input.Season
	}
	if input.EpisodeOffset != nil {
		sub.EpisodeOffset = *input.EpisodeOffset
	}
	if input.SkipInLibrary != nil {
		sub.SkipInLibrary = *input.SkipInLibrary
	}
	if input.AllowUpgrade != nil {
		sub.AllowUpgrade = *input.AllowUpgrade
	}
	if input.SkipWatchedUpgrade != nil {
		sub.SkipWatchedUpgrade = *input.SkipWatchedUpgrade
	}
	if input.AutoOrganize != nil {
		sub.AutoOrganize = *input.AutoOrganize
	}
	if input.TargetCID != nil {
		sub.TargetCID = strings.TrimSpace(*input.TargetCID)
	}
	if input.DeliveryTarget != nil {
		dt := strings.ToLower(strings.TrimSpace(*input.DeliveryTarget))
		if dt == "" {
			dt = "115"
		}
		if dt != "115" && dt != "both" && dt != "cms" {
			writeError(w, 400, "invalid_delivery_target", "入库目标仅支持 115、both 或 cms")
			return
		}
		sub.DeliveryTarget = dt
	}
	if input.IntervalMinutes != nil {
		m := *input.IntervalMinutes
		if m < 10 || m > 10080 {
			writeError(w, 400, "invalid_interval", "检查间隔须在 10 分钟至 7 天（10080 分钟）之间")
			return
		}
		sub.IntervalMinutes = m
	}
	if input.SmartSchedule != nil {
		sub.SmartSchedule = *input.SmartSchedule
	}
	if input.Enabled != nil {
		sub.Enabled = *input.Enabled
	}
	if input.Completed != nil {
		if *input.Completed {
			sub.Enabled = false
			sub.LastStatus = "completed"
			sub.LastMessage = "已手动归入已完成订阅"
		} else {
			sub.Enabled = true
			sub.LastStatus = "reopened"
			sub.LastMessage = "已移回订阅中"
		}
	}
	if err := s.Store.PutRSSSubscription(r.Context(), sub); err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"item": publicRSSSubscription(sub)})
}

func (s *Server) deleteRSSSubscription(w http.ResponseWriter, r *http.Request) {
	id := urlParam(r, "id")
	if err := s.Store.DeleteRSSSubscription(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "not_found", "RSS 追更订阅不存在")
			return
		}
		writeInternal(w, err)
		return
	}
	s.audit(r, "subscription", "删除 RSS 磁力追更订阅："+id)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) checkRSSSubscription(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	id := urlParam(r, "id")
	res, err := s.RSS.CheckSubscription(r.Context(), id)
	if rsssub.IsNotFound(err) {
		writeError(w, 404, "not_found", "RSS 追更订阅不存在")
		return
	}
	writeJSON(w, 200, publicRSSCheck(res))
}

func (s *Server) backfillRSSSubscription(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	id := urlParam(r, "id")
	res, err := s.RSS.BackfillMissingEpisodes(r.Context(), id)
	if rsssub.IsNotFound(err) {
		writeError(w, 404, "not_found", "RSS 追更订阅不存在")
		return
	}
	writeJSON(w, 200, publicRSSCheck(res))
}

func (s *Server) checkAllRSSSubscriptions(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	sum, err := s.RSS.CheckDueSubscriptions(r.Context(), true)
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, sum)
}

func (s *Server) listRSSSubscriptionItems(w http.ResponseWriter, r *http.Request) {
	id := urlParam(r, "id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 300 {
		limit = 200
	}
	if s.RSS != nil {
		items, err := s.RSS.ListItemsWithProgress(r.Context(), id, limit)
		if err != nil {
			writeInternal(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": items})
		return
	}
	items, err := s.Store.ListRSSItemsBySubscription(r.Context(), id, limit)
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) clearFailedRSSSubscriptionItems(w http.ResponseWriter, r *http.Request) {
	id := urlParam(r, "id")
	n, err := s.Store.DeleteFailedRSSItemsBySubscription(r.Context(), id)
	if err != nil {
		writeInternal(w, err)
		return
	}
	s.audit(r, "subscription", "清理订阅失效链接记录："+id+"（"+strconv.FormatInt(n, 10)+" 条）")
	writeJSON(w, 200, map[string]any{"ok": true, "cleared": n})
}

func (s *Server) shareRSSSubscription(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	id := urlParam(r, "id")
	var opts pan115.CreateShareOptions
	_ = decodeJSON(w, r, &opts)
	created, err := s.RSS.CreateSubscriptionShare(r.Context(), id, opts)
	if err != nil {
		if rsssub.IsNotFound(err) {
			writeError(w, 404, "not_found", "RSS 追更订阅不存在")
			return
		}
		writeError(w, 400, "share_create_failed", err.Error())
		return
	}
	writeJSON(w, 200, created)
}

func (s *Server) createPan115Share(w http.ResponseWriter, r *http.Request) {
	creator, ok := s.Pan.(pan115.ShareCreator)
	if !ok {
		writeError(w, 503, "share_unavailable", "当前 115 接口不支持创建分享链接")
		return
	}
	var req struct {
		FileIDs     []string `json:"file_ids"`
		Duration    int      `json:"duration"`
		ReceiveCode string   `json:"receive_code"`
		Title       string   `json:"title"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	created, err := creator.CreateShare(r.Context(), req.FileIDs, pan115.CreateShareOptions{
		Duration:    req.Duration,
		ReceiveCode: req.ReceiveCode,
	})
	if err != nil {
		writeError(w, 400, "share_create_failed", err.Error())
		return
	}
	if created.ShareTitle == "" && strings.TrimSpace(req.Title) != "" {
		created.ShareTitle = strings.TrimSpace(req.Title)
	}
	s.audit(r, "share", "一键生成 115 分享链接："+created.ShareCode)
	writeJSON(w, 200, created)
}

func (s *Server) acceptPan115ShareProtocol(w http.ResponseWriter, r *http.Request) {
	accepter, ok := s.Pan.(pan115.ShareProtocolAccepter)
	if !ok {
		writeError(w, 503, "share_unavailable", "当前 115 接口不支持在线确认分享协议")
		return
	}
	if err := accepter.AcceptShareProtocol(r.Context()); err != nil {
		writeError(w, 400, "share_protocol_failed", err.Error())
		return
	}
	s.audit(r, "share", "已在线确认并同意《115生活用户分享服务协议》")
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) syncRSSOffline(w http.ResponseWriter, r *http.Request) {
	if s.RSS == nil {
		writeError(w, 503, "rss_unavailable", "RSS 追更服务未就绪")
		return
	}
	sum, err := s.RSS.SyncOfflineTasks(r.Context())
	if err != nil {
		writeError(w, 502, "rss_sync_failed", "同步离线状态失败："+err.Error())
		return
	}
	writeJSON(w, 200, sum)
}
