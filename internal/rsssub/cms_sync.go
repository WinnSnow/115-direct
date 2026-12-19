package rsssub

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/local/115-direct/internal/jellyfin"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

const (
	// CMSShareDurationDays fixes auto-generated 115 share links sent to CMS at 1 day.
	CMSShareDurationDays = 1
	// CMSSyncDedupTTL prevents re-sending the same movie/episode while CMS ingests into Jellyfin.
	CMSSyncDedupTTL = 24 * time.Hour
)

type CMSJellyfinHealth struct {
	OK           bool   `json:"ok"`
	URL          string `json:"url"`
	ServerName   string `json:"server_name,omitempty"`
	Version      string `json:"version,omitempty"`
	MovieCount   int    `json:"movie_count,omitempty"`
	SeriesCount  int    `json:"series_count,omitempty"`
	EpisodeCount int    `json:"episode_count,omitempty"`
	LatencyMs    int64  `json:"latency_ms,omitempty"`
	Message      string `json:"message,omitempty"`
	Error        string `json:"error,omitempty"`
}

// CMSSyncResult summarizes one post-organize CMS auto-sync evaluation.
type CMSSyncResult struct {
	Action    string `json:"action"` // skipped | forwarded | shared | failed
	Reason    string `json:"reason,omitempty"`
	ShareURL  string `json:"share_url,omitempty"`
	ShareCode string `json:"share_code,omitempty"`
	Title     string `json:"title,omitempty"`
	ItemCount int    `json:"item_count,omitempty"`
}

func (s *Service) cmsJellyfinClient(rawURL, apiKey string) *jellyfin.Client {
	hc := s.CMSJellyfinHTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	jf := jellyfin.NewClient(func(context.Context) (jellyfin.Config, error) {
		return jellyfin.Config{
			URL:    strings.TrimRight(strings.TrimSpace(rawURL), "/"),
			APIKey: strings.TrimSpace(apiKey),
		}, nil
	})
	jf.HTTP = hc
	return jf
}

// CheckCMSJellyfin validates connectivity, API key, and optional library counts for the target CMS Jellyfin server.
func (s *Service) CheckCMSJellyfin(ctx context.Context, rawURL, apiKey string) CMSJellyfinHealth {
	saved := s.ExternalConfig(ctx)
	targetURL := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	if targetURL == "" {
		targetURL = saved.CMSJellyfinURL
	}
	targetKey := strings.TrimSpace(apiKey)
	if targetKey == "" || targetKey == "********" {
		targetKey = saved.CMSJellyfinAPIKey
	}
	if targetURL == "" {
		return CMSJellyfinHealth{OK: false, Error: "未配置 CMS Jellyfin 地址"}
	}
	if _, err := validateCustomRSSURL(targetURL); err != nil {
		return CMSJellyfinHealth{OK: false, URL: targetURL, Error: "CMS Jellyfin 地址须为有效的 http:// 或 https:// 地址"}
	}
	if targetKey == "" {
		return CMSJellyfinHealth{OK: false, URL: targetURL, Error: "未配置 CMS Jellyfin API Key"}
	}

	start := time.Now()
	jf := s.cmsJellyfinClient(targetURL, targetKey)
	info, err := jf.Test(ctx)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return CMSJellyfinHealth{OK: false, URL: targetURL, LatencyMs: elapsed, Error: err.Error()}
	}
	res := CMSJellyfinHealth{
		OK:        true,
		URL:       targetURL,
		LatencyMs: elapsed,
	}
	if name, ok := info["ServerName"].(string); ok {
		res.ServerName = name
	}
	if ver, ok := info["Version"].(string); ok {
		res.Version = ver
	}
	if counts, cErr := jf.ItemCounts(ctx); cErr == nil {
		res.MovieCount = counts.MovieCount
		res.SeriesCount = counts.SeriesCount
		res.EpisodeCount = counts.EpisodeCount
		res.Message = fmt.Sprintf("已连通 · %s · 电影 %d / 剧集 %d / 单集 %d", nonEmpty(res.ServerName, "Jellyfin"), counts.MovieCount, counts.SeriesCount, counts.EpisodeCount)
	} else {
		res.Message = fmt.Sprintf("已连通 · %s（%s）", nonEmpty(res.ServerName, "Jellyfin"), nonEmpty(res.Version, "ok"))
	}
	return res
}

// resolveSubscriptionDeliveryTarget finds the delivery_target ("115" | "both" | "cms") of the
// subscription associated with this job (first by exact rss_items.job_id, then by TMDB ID).
func (s *Service) resolveSubscriptionDeliveryTarget(ctx context.Context, job *store.TransferJob, details *tmdb.Details) string {
	if s.Store == nil {
		return ""
	}
	if job != nil && strings.TrimSpace(job.ID) != "" {
		if subID, err := s.Store.RSSSubscriptionIDByJobID(ctx, job.ID); err == nil && subID != "" {
			if sub, err := s.Store.GetRSSSubscription(ctx, subID); err == nil && sub != nil {
				return strings.ToLower(strings.TrimSpace(sub.DeliveryTarget))
			}
		}
	}
	if details != nil && details.ID > 0 {
		if subs, err := s.Store.ListRSSSubscriptions(ctx); err == nil {
			for _, sub := range subs {
				if sub.TMDBKind == details.Kind && sub.TMDBID == details.ID {
					return strings.ToLower(strings.TrimSpace(sub.DeliveryTarget))
				}
			}
		}
	}
	return ""
}

// shouldAutoSyncToCMS honors per-subscription delivery_target first:
//   - "both": always sync to CMS (even if global cms_auto_sync_enabled is off)
//   - "115" / "cms": skip CMS post-organize sync (respect subscription choice / avoid double push)
//   - no matching subscription (manual transfer / qB / local): follow global cms_auto_sync_enabled
func (s *Service) shouldAutoSyncToCMS(ctx context.Context, cfg ExternalSourcesConfig, job *store.TransferJob, details *tmdb.Details) (bool, string) {
	if !cfg.CMSEnabled {
		return false, "disabled"
	}
	subTarget := s.resolveSubscriptionDeliveryTarget(ctx, job, details)
	switch subTarget {
	case "both":
		return true, ""
	case "115":
		return false, "sub_115_only"
	case "cms":
		return false, "sub_cms_only"
	default:
		if !cfg.CMSAutoSyncEnabled {
			return false, "disabled"
		}
		return true, ""
	}
}

// QueueCMSSync schedules an asynchronous post-organize check & sync to CMS without blocking organize jobs.
func (s *Service) QueueCMSSync(ctx context.Context, job *store.TransferJob, details *tmdb.Details, media []store.MediaEntry) {
	if s == nil || s.Store == nil || job == nil || details == nil || len(media) == 0 {
		return
	}
	cfg := s.ExternalConfig(ctx)
	if ok, _ := s.shouldAutoSyncToCMS(ctx, cfg, job, details); !ok {
		return
	}
	// Copy inputs before leaving caller goroutine.
	jobCopy := *job
	detailsCopy := *details
	mediaCopy := append([]store.MediaEntry(nil), media...)

	go func() {
		runCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if _, err := s.SyncJobToCMS(runCtx, &jobCopy, &detailsCopy, mediaCopy); err != nil {
			s.Store.Log(runCtx, "cms_sync", "warning", fmt.Sprintf("自动同步 CMS 失败：%s（%v）", nonEmpty(detailsCopy.Title, jobCopy.Title), err))
		}
	}()
}

type epCoord struct {
	season int
	ep     int
}

// SyncJobToCMS verifies missing movies/episodes against the configured CMS Jellyfin library
// (existence only, no quality/wash check), then either forwards the original 115 share URL
// or packs all newly organized missing files into a single 1-day 115 share link for CMS.
func (s *Service) SyncJobToCMS(ctx context.Context, job *store.TransferJob, details *tmdb.Details, media []store.MediaEntry) (CMSSyncResult, error) {
	if s == nil || s.Store == nil || job == nil || details == nil || len(media) == 0 {
		return CMSSyncResult{Action: "skipped", Reason: "empty_input"}, nil
	}
	cfg := s.ExternalConfig(ctx)
	if ok, reason := s.shouldAutoSyncToCMS(ctx, cfg, job, details); !ok {
		return CMSSyncResult{Action: "skipped", Reason: reason}, nil
	}
	if strings.TrimSpace(cfg.CMSJellyfinURL) == "" || strings.TrimSpace(cfg.CMSJellyfinAPIKey) == "" {
		return CMSSyncResult{Action: "skipped", Reason: "cms_jellyfin_unconfigured"}, fmt.Errorf("已开启自动同步 CMS，但尚未配置 CMS Jellyfin 地址或 API Key")
	}
	if details.ID <= 0 || (details.Kind != "tv" && details.Kind != "movie") {
		return CMSSyncResult{Action: "skipped", Reason: "missing_tmdb"}, nil
	}

	s.cmsSyncMu.Lock()
	defer s.cmsSyncMu.Unlock()

	jf := s.cmsJellyfinClient(cfg.CMSJellyfinURL, cfg.CMSJellyfinAPIKey)
	presence := jf.PresenceByTMDB(ctx, details.Kind, details.ID)
	if !presence.Configured || !presence.Reachable {
		reason := nonEmpty(presence.Error, "CMS Jellyfin 不可达")
		return CMSSyncResult{Action: "failed", Reason: "cms_jellyfin_unreachable"}, fmt.Errorf("无法校验 CMS Jellyfin 媒体库（已跳过推送避免重复）：%s", reason)
	}

	// Determine newly organized items missing from CMS Jellyfin and not pushed within 24h.
	remoteIDs := make([]string, 0, len(media))
	seenRemote := map[string]bool{}
	dedupKeys := make([]string, 0, len(media))
	seenDedup := map[string]bool{}
	missingCoords := make([]epCoord, 0, len(media))

	if details.Kind == "movie" {
		if presence.HasMovie {
			s.Store.Audit(ctx, "cms_sync", fmt.Sprintf("CMS Jellyfin 已收录电影，跳过同步：%s", details.Title))
			return CMSSyncResult{Action: "skipped", Reason: "already_in_cms_jellyfin"}, nil
		}
		dk := fmt.Sprintf("cmssync:movie:%d", details.ID)
		if active, err := s.Store.IsDedupActiveTTL(ctx, dk, CMSSyncDedupTTL); err == nil && active {
			return CMSSyncResult{Action: "skipped", Reason: "recently_pushed"}, nil
		}
		dedupKeys = append(dedupKeys, dk)
		for _, m := range media {
			rid := strings.TrimSpace(m.RemoteID)
			if rid != "" && !seenRemote[rid] {
				seenRemote[rid] = true
				remoteIDs = append(remoteIDs, rid)
			}
		}
	} else {
		for _, m := range media {
			rid := strings.TrimSpace(m.RemoteID)
			if rid == "" {
				continue
			}
			link, lErr := s.Store.MediaLink(ctx, rid)
			if lErr != nil || link == nil || link.Episode <= 0 {
				continue
			}
			season := link.Season
			if season <= 0 {
				season = 1
			}
			endEp := link.EpisodeEnd
			if endEp < link.Episode {
				endEp = link.Episode
			}
			if endEp-link.Episode > 100 {
				endEp = link.Episode
			}
			needFile := false
			for ep := link.Episode; ep <= endEp; ep++ {
				if presence.HasEpisode(season, ep) {
					continue
				}
				dk := fmt.Sprintf("cmssync:tv:%d:S%02dE%02d", details.ID, season, ep)
				if active, err := s.Store.IsDedupActiveTTL(ctx, dk, CMSSyncDedupTTL); err == nil && active {
					continue
				}
				needFile = true
				missingCoords = append(missingCoords, epCoord{season: season, ep: ep})
				if !seenDedup[dk] {
					seenDedup[dk] = true
					dedupKeys = append(dedupKeys, dk)
				}
			}
			if needFile && !seenRemote[rid] {
				seenRemote[rid] = true
				remoteIDs = append(remoteIDs, rid)
			}
		}
		if len(remoteIDs) == 0 {
			s.Store.Audit(ctx, "cms_sync", fmt.Sprintf("CMS Jellyfin 已收录全部本次入库集数（或 24h 内已推送），跳过同步：%s", details.Title))
			return CMSSyncResult{Action: "skipped", Reason: "already_in_cms_jellyfin"}, nil
		}
	}

	if len(remoteIDs) == 0 {
		return CMSSyncResult{Action: "skipped", Reason: "no_remote_ids"}, nil
	}

	title := buildCMSSyncTitle(details, missingCoords)

	// Branch 1: If the job originated from a 115 share link and it is still alive, forward the original link directly.
	shareURL := ""
	shareCode := ""
	action := "shared"
	if fullURL, key, code := Normalize115Share(job.ShareURL, job.ShareCode, ""); key != "" && strings.HasPrefix(key, "115:") {
		if err := s.verify115ShareBeforeSubmit(ctx, SearchItem{
			Kind:      "share115",
			InfoHash:  key,
			ShareURL:  fullURL,
			ShareCode: code,
		}); err == nil {
			shareURL = fullURL
			shareCode = strings.TrimPrefix(key, "115:")
			action = "forwarded"
		} else {
			s.Store.Log(ctx, "cms_sync", "warning", fmt.Sprintf("原 115 分享链接已失效，改用 1 天打包分享：%s（%v）", title, err))
		}
	}

	// Branch 2: No valid original 115 share URL (e.g. qB upload / GM-Team / magnet / PT offline) -> pack missing files into ONE 1-day share.
	if shareURL == "" {
		creator, ok := s.Pan.(pan115.ShareCreator)
		if !ok || creator == nil {
			return CMSSyncResult{Action: "failed", Reason: "share_creator_unavailable"}, fmt.Errorf("当前 115 客户端不支持生成分享链接")
		}
		packIDs := remoteIDs
		if len(packIDs) > 100 {
			packIDs = packIDs[:100]
		}
		created, err := creator.CreateShare(ctx, packIDs, pan115.CreateShareOptions{
			Duration: CMSShareDurationDays,
		})
		if err != nil {
			return CMSSyncResult{Action: "failed", Reason: "create_share_failed"}, fmt.Errorf("生成 1 天 115 分享链接失败：%w", err)
		}
		shareURL = created.ShareURL
		shareCode = created.ShareCode
		action = "shared"

		// Do NOT push to CMS if the newly created share is still generating its 115 file snapshot.
		probeFn := s.shareProbe
		if probeFn == nil {
			probeFn = func(pCtx context.Context, rawURL, code string) (ShareCheckStatus, bool) {
				return CheckPublic115Share(pCtx, s.HTTP, rawURL, code)
			}
		}
		st, _ := probeFn(ctx, shareURL, shareCode)
		if !st.Alive {
			reason := "share_not_ready"
			if strings.Contains(st.Reason, "快照") {
				reason = "share_snapshot_pending"
			}
			s.Store.Log(ctx, "cms_sync", "warning", fmt.Sprintf("115 分享尚未就绪（%s），本次不推送至 CMS：%s -> %s", nonEmpty(st.Reason, "不可用"), title, nonEmpty(shareCode, "share")))
			return CMSSyncResult{
				Action:    "skipped",
				Reason:    reason,
				ShareURL:  shareURL,
				ShareCode: shareCode,
				Title:     title,
				ItemCount: len(remoteIDs),
			}, nil
		}
	}

	summary, err := PushItemsToCMSConfig(ctx, s.HTTP, cfg, []CMSPushItem{{
		Title: title,
		URL:   shareURL,
		Kind:  details.Kind,
	}})
	if err != nil {
		return CMSSyncResult{Action: "failed", Reason: "cms_push_error", ShareURL: shareURL, ShareCode: shareCode, Title: title}, err
	}
	pushedOK := summary.Submitted > 0 || (len(summary.Results) > 0 && summary.Results[0].OK)
	if !pushedOK {
		errMsg := "CMS 推送失败"
		if len(summary.Results) > 0 && summary.Results[0].Error != "" {
			errMsg = summary.Results[0].Error
		}
		return CMSSyncResult{Action: "failed", Reason: "cms_rejected", ShareURL: shareURL, ShareCode: shareCode, Title: title}, fmt.Errorf("%s", errMsg)
	}

	for _, dk := range dedupKeys {
		_ = s.Store.MarkDedupTTL(ctx, dk)
	}

	modeLabel := "原链直转"
	if action == "shared" {
		modeLabel = fmt.Sprintf("1天打包分享（%d 个文件）", len(remoteIDs))
	}
	s.Store.Audit(ctx, "cms_sync", fmt.Sprintf("已同步至 CMS（%s）：%s -> %s", modeLabel, title, nonEmpty(shareCode, "share")))
	return CMSSyncResult{
		Action:    action,
		ShareURL:  shareURL,
		ShareCode: shareCode,
		Title:     title,
		ItemCount: len(remoteIDs),
	}, nil
}

func buildCMSSyncTitle(details *tmdb.Details, coords []epCoord) string {
	base := strings.TrimSpace(details.Title)
	if base == "" {
		base = fmt.Sprintf("%s:%d", details.Kind, details.ID)
	}
	if details.Kind == "movie" {
		if details.Year > 0 {
			return fmt.Sprintf("%s (%d)", base, details.Year)
		}
		return base
	}
	if len(coords) == 0 {
		return base
	}
	seen := map[epCoord]bool{}
	uniq := make([]epCoord, 0, len(coords))
	for _, c := range coords {
		if !seen[c] {
			seen[c] = true
			uniq = append(uniq, c)
		}
	}
	sort.Slice(uniq, func(i, j int) bool {
		if uniq[i].season != uniq[j].season {
			return uniq[i].season < uniq[j].season
		}
		return uniq[i].ep < uniq[j].ep
	})
	first, last := uniq[0], uniq[len(uniq)-1]
	if len(uniq) == 1 {
		return fmt.Sprintf("%s S%02dE%02d", base, first.season, first.ep)
	}
	if first.season == last.season {
		return fmt.Sprintf("%s S%02dE%02d-E%02d（共%d集）", base, first.season, first.ep, last.ep, len(uniq))
	}
	return fmt.Sprintf("%s S%02dE%02d-S%02dE%02d（共%d集）", base, first.season, first.ep, last.season, last.ep, len(uniq))
}
