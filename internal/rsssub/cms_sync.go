package rsssub

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/local/115-direct/internal/jellyfin"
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
	Action    string `json:"action"` // skipped | pending | forwarded | shared | failed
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

// The explicit qB or RSS owner wins. Do not let some other subscription
// for the same work opt a manual download/upload into (or out of) sharing.
func (s *Service) cmsOwner(ctx context.Context, job *store.TransferJob, d *tmdb.Details) (store.QBTask, string, error) {
	var q store.QBTask
	var err error
	if job.Source == "local" {
		q, err = s.Store.CMSSyncQBSource(ctx, job.ID)
		if err != nil || q.Hash != "" {
			return q, q.SubscriptionID, err
		}
	}
	subID, err := s.Store.RSSSubscriptionIDByJobID(ctx, job.ID)
	if err != nil || subID != "" || job.Source != "rss" || d == nil {
		return q, subID, err
	}
	// Older RSS jobs may have no rss_items.job_id. Only use an unambiguous
	// match for those legacy jobs, never for manual qB/web/local jobs.
	subs, err := s.Store.ListRSSSubscriptions(ctx)
	if err != nil {
		return q, "", err
	}
	for _, sub := range subs {
		if sub.TMDBKind == d.Kind && sub.TMDBID == d.ID {
			if subID != "" {
				return q, "", errors.New("存在多个同作品订阅，未确定投递目标")
			}
			subID = sub.ID
		}
	}
	return q, subID, nil
}

func (s *Service) cmsPolicy(ctx context.Context, cfg ExternalSourcesConfig, subID string) (string, error) {
	if !cfg.CMSEnabled {
		return "disabled", nil
	}
	if subID == "" || subID == "manual" {
		if !cfg.CMSAutoSyncEnabled {
			return "disabled", nil
		}
		return "", nil
	}
	sub, err := s.Store.GetRSSSubscription(ctx, subID)
	if errors.Is(err, sql.ErrNoRows) {
		return "subscription_removed", nil
	}
	if err != nil {
		return "", err
	}
	switch sub.DeliveryTarget {
	case "both":
		return "", nil
	case "cms":
		return "sub_cms_only", nil // already sent directly
	default:
		return "sub_115_only", nil
	}
}

func cmsID(parts ...string) string {
	hash := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return fmt.Sprintf("%x", hash[:16])
}

// A queued link must never follow a configuration edit to another recipient.
func cmsTarget(c ExternalSourcesConfig) string {
	if c.EffectiveCMSMode() == "wecom_forward" {
		return cmsID("wecom_forward", c.CMSForwardURL, c.CMSWeComCorpID, c.CMSWeComToken, c.CMSWeComAESKey, c.CMSJellyfinURL)
	}
	return cmsID("open_api", c.CMSURL, c.CMSToken, c.CMSJellyfinURL)
}

func (s *Service) registerCMS(ctx context.Context, job *store.TransferJob, d *tmdb.Details, media []store.MediaEntry) (id, reason string, err error) {
	if s == nil || s.Store == nil || job == nil || job.ID == "" {
		return "", "empty_input", nil
	}
	q, subID, err := s.cmsOwner(ctx, job, d)
	if err != nil {
		return "", "", err
	}
	qbJob := ""
	if q.Hash != "" {
		qbJob = job.ID
	}
	cfg := s.ExternalConfig(ctx)
	reason, err = s.cmsPolicy(ctx, cfg, subID)
	if err != nil {
		return "", "", err
	}
	ids := make([]string, 0, len(media))
	seen := map[string]bool{}
	for _, item := range media {
		if rid := strings.TrimSpace(item.RemoteID); rid != "" && rid != "0" && !seen[rid] {
			ids = append(ids, rid)
			seen[rid] = true
		}
	}
	if d == nil || d.ID <= 0 || (d.Kind != "tv" && d.Kind != "movie") {
		reason = "missing_tmdb"
	}
	if len(ids) == 0 {
		reason = "empty_input"
	}
	if reason != "" {
		if qbJob != "" {
			err = s.Store.RegisterCMSSync(ctx, nil, qbJob, nil)
		}
		return "", reason, err
	}

	title := nonEmpty(publicRSSText(d.Title), fmt.Sprintf("%s:%d", d.Kind, d.ID))
	target := cmsTarget(cfg)
	batch := "job:" + job.ID
	t := &store.CMSSyncTask{
		Title: title, Source: job.Source, FileCount: len(ids), Status: "queued", Message: "等待核对目标 Jellyfin",
		Data: store.CMSSyncData{Kind: d.Kind, TMDBID: d.ID, Title: title, Year: d.Year, Target: target, SubscriptionID: subID},
	}
	if qbJob != "" {
		batch = "qb:" + q.Hash + ":" + q.CreatedAt.UTC().Format(time.RFC3339Nano)
		t.Source, t.Data.QBHash, t.FileCount = "qb", q.Hash, 0
		t.Status, t.Message = "collecting", "等待 qB 整批上传与整理完成"
	} else {
		t.Data.RemoteIDs = ids
		t.Data.OriginalURL, _, _ = Normalize115Share(job.ShareURL, job.ShareCode, "")
	}
	t.ID = cmsID(batch, d.Kind, fmt.Sprint(d.ID), target, subID)
	return t.ID, "", s.Store.RegisterCMSSync(ctx, t, qbJob, ids)
}

// QueueCMSSync runs only for a new organize callback. Persist the receipt
// before returning; never hold the library mutex during network calls.
func (s *Service) QueueCMSSync(ctx context.Context, job *store.TransferJob, d *tmdb.Details, media []store.MediaEntry) {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	id, _, err := s.registerCMS(saveCtx, job, d, media)
	if err != nil {
		s.Store.Log(saveCtx, "cms_sync", "error", "登记 CMS 同步任务失败，请检查数据库及订阅归属")
		return
	}
	if id != "" {
		s.wakeCMSSync()
	}
}

// SyncJobToCMS runs the first step inline. A pending snapshot or receipt
// stays in the same durable queue; this method never sleeps for a retry.
func (s *Service) SyncJobToCMS(ctx context.Context, job *store.TransferJob, d *tmdb.Details, media []store.MediaEntry) (CMSSyncResult, error) {
	id, reason, err := s.registerCMS(ctx, job, d, media)
	if err != nil {
		return CMSSyncResult{Action: "failed"}, err
	}
	if id == "" {
		return CMSSyncResult{Action: "skipped", Reason: reason}, nil
	}
	t, err := s.runCMSJob(ctx, id, time.Now().UTC())
	if err != nil {
		return CMSSyncResult{Action: "failed"}, err
	}
	res := CMSSyncResult{Title: t.Title, ItemCount: t.FileCount, ShareURL: t.Data.ShareURL}
	res.ShareCode, _ = extractShareID(res.ShareURL)
	switch t.Status {
	case "failed", "retrying":
		res.Action, res.Reason = "failed", t.Message
		return res, errors.New(t.Message)
	case "skipped", "stopped":
		res.Action, res.Reason = "skipped", t.Message
	case "submitted", "transferred", "indexed":
		res.Action = "shared"
		if len(t.Data.PackedIDs) == 0 {
			res.Action = "forwarded"
		}
	case "snapshot":
		res.Action, res.Reason = "pending", "share_snapshot_pending"
	default:
		res.Action, res.Reason = "pending", t.Status
	}
	return res, nil
}

func cmsWorkTitle(d *store.CMSSyncData, eps []store.CMSEpisode) string {
	if d.Kind == "movie" && d.Year > 0 {
		return fmt.Sprintf("%s (%d)", d.Title, d.Year)
	}
	if len(eps) == 0 {
		return d.Title
	}
	coords := make([]ProbedEpisode, len(eps))
	for i, ep := range eps {
		coords[i] = ProbedEpisode{Season: ep.Season, Episode: ep.Episode}
	}
	return d.Title + " " + formatProbedEpisodesSummary(coords)
}
