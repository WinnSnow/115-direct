package rsssub

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/local/115-direct/internal/jellyfin"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

const cmsPackLimit = 100

func cmsConfigured(c ExternalSourcesConfig) bool {
	if !c.CMSEnabled || c.CMSJellyfinURL == "" || c.CMSJellyfinAPIKey == "" {
		return false
	}
	if c.EffectiveCMSMode() == "wecom_forward" {
		return c.CMSForwardURL != "" && c.CMSWeComCorpID != "" && c.CMSWeComToken != "" && c.CMSWeComAESKey != ""
	}
	return c.CMSURL != "" && c.CMSToken != ""
}

type cmsFile struct {
	id       string
	episodes []store.CMSEpisode
	keys     []string
}

// Re-read the final links before each send. Neither a pre-archive ID nor a
// subsequently deleted/rematched file may appear in a newly generated pack.
func (s *Service) missingCMSFiles(ctx context.Context, d *store.CMSSyncData, p jellyfin.PresenceState) ([]cmsFile, string, error) {
	const present = "目标 Jellyfin 已收录本次内容"
	const recent = "缺失内容在 24 小时内已提交，未重复发送"
	if d.Kind == "movie" && p.HasMovie {
		return nil, present, nil
	}
	movieKey := fmt.Sprintf("cmssync:movie:%d", d.TMDBID)
	if d.Kind == "movie" {
		active, err := s.Store.IsDedupActiveTTL(ctx, movieKey, CMSSyncDedupTTL)
		if err != nil || active {
			return nil, recent, err
		}
	}
	reason := present
	var files []cmsFile
	seen, episodes := map[string]bool{}, map[string]bool{}
	for _, id := range d.RemoteIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		l, err := s.Store.MediaLink(ctx, id)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (l.Deleted != "" || l.Suppressed != "" || l.Unavailable || l.Kind != d.Kind || l.TMDBID != d.TMDBID)) {
			reason = "本地文件已变更或不可用，未发送"
			continue
		}
		if err != nil {
			return nil, "", err
		}
		f := cmsFile{id: id}
		if d.Kind == "movie" {
			if len(files) == 0 {
				f.keys = []string{movieKey}
			}
			files = append(files, f)
			continue
		}
		if l.Episode <= 0 || l.EpisodeEnd-l.Episode > 200 {
			reason = "本地季集信息不完整，未发送"
			continue
		}
		season := max(1, l.Season)
		for n := l.Episode; n <= max(l.Episode, l.EpisodeEnd); n++ {
			if p.HasEpisode(season, n) {
				continue
			}
			k := fmt.Sprintf("cmssync:tv:%d:S%02dE%02d", d.TMDBID, season, n)
			if episodes[k] {
				continue
			}
			episodes[k] = true
			active, err := s.Store.IsDedupActiveTTL(ctx, k, CMSSyncDedupTTL)
			if err != nil {
				return nil, "", err
			}
			if active {
				reason = recent
				continue
			}
			f.keys = append(f.keys, k)
			f.episodes = append(f.episodes, store.CMSEpisode{Season: season, Episode: n})
		}
		if len(f.keys) != 0 {
			files = append(files, f)
		}
	}
	return files, reason, nil
}

func cmsIDs(files []cmsFile) []string {
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = f.id
	}
	return ids
}

// Split only after filtering, atomically with the first chunk. Each child
// checks its own files and claims only the keys actually sent in its pack.
func (s *Service) splitCMSPacks(ctx context.Context, t *store.CMSSyncTask, files []cmsFile) error {
	var children []store.CMSSyncTask
	for i := cmsPackLimit; i < len(files); i += cmsPackLimit {
		d := t.Data
		d.RemoteIDs = cmsIDs(files[i:min(len(files), i+cmsPackLimit)])
		d.QBHash, d.OriginalURL, d.ShareURL, d.PackedIDs = "", "", "", nil
		children = append(children, store.CMSSyncTask{
			ID: cmsID(t.ID, fmt.Sprint(i)), Title: d.Title, Source: t.Source,
			FileCount: len(d.RemoteIDs), Status: "queued", Message: "等待分包核对", Data: d,
		})
	}
	t.Data.RemoteIDs = cmsIDs(files[:cmsPackLimit])
	t.FileCount = len(t.Data.RemoteIDs)
	return s.Store.SaveCMSSyncTask(ctx, t, children...)
}

func (s *Service) cmsProbe(ctx context.Context, raw string, original bool) (ShareCheckStatus, bool) {
	_, key, password := Normalize115Share(raw, "", "")
	if original {
		if cached, ok := s.shareCache.get(key); ok {
			return cached, false
		}
	}
	if s.shareProbe != nil {
		return s.shareProbe(ctx, raw, password)
	}
	return CheckPublic115Share(ctx, s.HTTP, raw, password)
}

func (s *Service) prepareCMSDelivery(ctx context.Context, cfg ExternalSourcesConfig, t *store.CMSSyncTask, now time.Time) error {
	d := &t.Data
	if !cmsConfigured(cfg) {
		cmsState(t, "failed", "请补全 CMS 与目标 Jellyfin 的连接配置", time.Time{})
		return nil
	}
	jf := s.cmsJellyfinClient(cfg.CMSJellyfinURL, cfg.CMSJellyfinAPIKey)
	presence := jf.PresenceByTMDB(ctx, d.Kind, d.TMDBID)
	if !presence.Configured || !presence.Reachable {
		cmsRetry(t, now, "retrying", "目标 Jellyfin 不可达，暂不推送")
		return nil
	}
	files, reason, err := s.missingCMSFiles(ctx, d, presence)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		cmsState(t, "skipped", reason, time.Time{})
		return nil
	}

	if d.OriginalURL != "" {
		st, transient := s.cmsProbe(ctx, d.OriginalURL, true)
		switch {
		case transient:
			cmsRetry(t, now, "snapshot", "等待原 115 分享就绪")
			return nil
		case st.Alive:
			d.ShareURL = d.OriginalURL
		default:
			d.OriginalURL, d.ShareURL = "", ""
		}
	}
	if d.OriginalURL == "" && len(files) > cmsPackLimit {
		if d.Kind == "movie" {
			cmsState(t, "failed", "电影分卷超过 100 个文件，请手动核对", time.Time{})
			return nil
		}
		if err := s.splitCMSPacks(ctx, t, files); err != nil {
			return err
		}
		files = files[:cmsPackLimit]
	}
	d.Episodes, d.DedupKeys = nil, nil
	for _, f := range files {
		d.Episodes = append(d.Episodes, f.episodes...)
		d.DedupKeys = append(d.DedupKeys, f.keys...)
	}
	t.FileCount, t.Title = len(files), cmsWorkTitle(d, d.Episodes)

	if d.OriginalURL == "" {
		ids := cmsIDs(files)
		// Reuse this exact link on every snapshot retry, including after a
		// restart. Repack only if the set of missing files changed or expired.
		if d.ShareURL == "" || !slices.Equal(d.PackedIDs, ids) || now.Sub(d.ShareAt) >= 24*time.Hour {
			if _, err := s.cmsCurrent(ctx, t); err != nil || t.Status == "stopped" {
				return err
			}
			creator, ok := s.Pan.(pan115.ShareCreator)
			if !ok || creator == nil {
				cmsState(t, "failed", "当前 115 客户端不支持分享", time.Time{})
				return nil
			}
			share, err := creator.CreateShare(ctx, ids, pan115.CreateShareOptions{Duration: CMSShareDurationDays})
			if err != nil || share == nil {
				cmsRetry(t, now, "retrying", "创建 115 分享失败")
				return nil
			}
			raw, _, _ := Normalize115Share(share.ShareURL, share.ReceiveCode, "")
			if raw == "" || (share.FileCount > 0 && share.FileCount != len(ids)) || share.ShareDuration != CMSShareDurationDays {
				cmsState(t, "failed", "115 分享链接、文件数或 1 天有效期未确认，未发送", time.Time{})
				return nil
			}
			d.PackedIDs, d.ShareURL, d.ShareAt = ids, raw, now
			t.Attempts = 0
			cmsState(t, "snapshot", "等待 115 生成文件快照", now.Add(cmsBackoff[0]))
			// Even on a graceful shutdown, checkpoint the new link before
			// cancellation can interrupt the first snapshot request.
			saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			err = s.Store.SaveCMSSyncTask(saveCtx, t)
			cancel()
			if err != nil {
				return err
			}
		}
		st, transient := s.cmsProbe(ctx, d.ShareURL, false)
		// The public search probe is deliberately fail-open on network
		// errors (Alive=true, transient=true). Auto-delivery must fail closed.
		if transient || !st.Alive {
			if !transient && deadShareErrRE.MatchString(st.Reason) && !strings.Contains(st.Reason, "为空") {
				d.ShareURL = ""
				cmsState(t, "failed", "115 分享已失效，未发送", time.Time{})
				return nil
			}
			cmsRetry(t, now, "snapshot", "等待 115 文件快照，稍后复查同一分享")
			return nil
		}
	}
	return s.sendCMSDelivery(ctx, t, now)
}

func (s *Service) sendCMSDelivery(ctx context.Context, t *store.CMSSyncTask, now time.Time) error {
	cfg, err := s.cmsCurrent(ctx, t)
	if err != nil || t.Status == "stopped" {
		return err
	}
	if !cmsConfigured(cfg) {
		cmsState(t, "failed", "CMS 或 Jellyfin 配置不完整，未发送", time.Time{})
		return nil
	}
	d := &t.Data
	d.SentAt, d.Transferred, d.Uncertain = now, false, false
	t.Attempts = 0
	cmsState(t, "sending", "正在提交 CMS", now.Add(30*time.Second))
	if err := s.Store.SaveCMSSyncTask(ctx, t); err != nil {
		return err
	}

	// Receipt polling belongs to the worker; do not sleep inside the send.
	summary, err := pushItemsToCMSConfig(ctx, s.HTTP, cfg, []CMSPushItem{{Title: t.Title, URL: d.ShareURL, Kind: d.Kind}}, false)
	if err != nil || len(summary.Results) != 1 {
		cmsRejected(t, now, "CMS 投递配置或请求异常")
		return nil
	}
	res := summary.Results[0]
	next := now.Add(cmsBackoff[0])
	switch {
	case res.uncertain:
		d.Uncertain = true
		cmsState(t, "verifying", "发送结果待确认，仅核验，不重复推送", next)
	case !res.OK:
		cmsRejected(t, now, "CMS 拒绝接收")
	case res.Status == "skipped" || res.Status == "success":
		d.Transferred = true
		cmsState(t, "transferred", "CMS 已转存或已存在，等待 Jellyfin 入库", next)
	case cfg.EffectiveCMSMode() == "wecom_forward":
		cmsState(t, "submitted", "已发送，等待 CMS 转存回执", next)
	default:
		cmsState(t, "submitted", "已发送，等待目标 Jellyfin 入库", next)
	}
	return nil
}
