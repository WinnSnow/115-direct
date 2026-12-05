package store

import (
	"context"
	"time"
)

type PlaybackRecord struct {
	ID        int64     `json:"id"`
	MediaID   string    `json:"media_id"`
	MediaName string    `json:"media_name,omitempty"`
	Client    string    `json:"client"`
	Mode      string    `json:"mode"`
	Status    int       `json:"status,omitempty"`
	CDNHost   string    `json:"cdn_host,omitempty"`
	Cache     string    `json:"cache,omitempty"`
	ElapsedMs int64     `json:"elapsed_ms,omitempty"`
	Stage     string    `json:"stage,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type ClientPlayStat struct {
	Client string `json:"client"`
	Count  int    `json:"count"`
}

type MediaPlayStat struct {
	MediaID   string `json:"media_id"`
	MediaName string `json:"media_name"`
	Count     int    `json:"count"`
}

type PlaybackStatsReport struct {
	Days           int              `json:"days"`
	TotalRedirects int              `json:"total_redirects"`
	TotalStarts    int              `json:"total_starts"`
	FailedLinks    int              `json:"failed_links"`
	SuccessRate    float64          `json:"success_rate"`
	CacheHitRate   float64          `json:"cache_hit_rate"`
	AvgElapsedMs   int64            `json:"avg_elapsed_ms"`
	Clients        []ClientPlayStat `json:"clients"`
	TopMedia       []MediaPlayStat  `json:"top_media"`
	Recent         []PlaybackRecord `json:"recent"`
}

func (s *Store) RecordPlayback(ctx context.Context, rec PlaybackRecord) error {
	if rec.Mode == "" || rec.Mode == "client_progress" {
		return nil
	}
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now().UTC()
	}
	if rec.MediaName == "" && rec.MediaID != "" {
		if m, err := s.GetMedia(ctx, rec.MediaID); err == nil && m != nil {
			rec.MediaName = m.Name
		}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO playback_history(
		media_id, media_name, client, mode, status, cdn_host, cache, elapsed_ms, stage, created_at
	) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		rec.MediaID, rec.MediaName, rec.Client, rec.Mode, rec.Status, rec.CDNHost, rec.Cache, rec.ElapsedMs, rec.Stage, rec.CreatedAt,
	)
	if err != nil {
		return err
	}
	// Prune records older than 90 days opportunistically.
	cutoff := time.Now().UTC().AddDate(0, 0, -90)
	_, _ = s.db.ExecContext(ctx, `DELETE FROM playback_history WHERE created_at < ?`, cutoff)
	return nil
}

func (s *Store) PlaybackStats(ctx context.Context, days, recentLimit int) (*PlaybackStatsReport, error) {
	if days < 1 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	if recentLimit <= 0 || recentLimit > 200 {
		recentLimit = 50
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	rep := &PlaybackStatsReport{
		Days:     days,
		Clients:  []ClientPlayStat{},
		TopMedia: []MediaPlayStat{},
		Recent:   []PlaybackRecord{},
	}

	var cacheHits int
	var elapsedSum, elapsedCount int64
	_ = s.db.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(CASE WHEN mode='cdn_redirect' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN mode='client_started' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN mode IN ('link_failed','authorization_failed') THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN mode='cdn_redirect' AND cache='hit' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN mode='cdn_redirect' AND elapsed_ms > 0 THEN elapsed_ms ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN mode='cdn_redirect' AND elapsed_ms > 0 THEN 1 ELSE 0 END), 0)
		FROM playback_history WHERE created_at >= ?`, since).Scan(
		&rep.TotalRedirects, &rep.TotalStarts, &rep.FailedLinks, &cacheHits, &elapsedSum, &elapsedCount,
	)
	if denom := rep.TotalRedirects + rep.FailedLinks; denom > 0 {
		rep.SuccessRate = float64(rep.TotalRedirects*1000/denom) / 10.0
	}
	if rep.TotalRedirects > 0 {
		rep.CacheHitRate = float64(cacheHits*1000/rep.TotalRedirects) / 10.0
	}
	if elapsedCount > 0 {
		rep.AvgElapsedMs = elapsedSum / elapsedCount
	}

	if rows, err := s.db.QueryContext(ctx, `SELECT COALESCE(NULLIF(client,''),'unknown') AS c, COUNT(*) AS cnt
		FROM playback_history WHERE created_at >= ? AND mode='cdn_redirect'
		GROUP BY c ORDER BY cnt DESC LIMIT 10`, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var cs ClientPlayStat
			if rows.Scan(&cs.Client, &cs.Count) == nil {
				rep.Clients = append(rep.Clients, cs)
			}
		}
	}

	if rows, err := s.db.QueryContext(ctx, `SELECT media_id, MAX(media_name), COUNT(*) AS cnt
		FROM playback_history WHERE created_at >= ? AND mode='cdn_redirect' AND media_id != ''
		GROUP BY media_id ORDER BY cnt DESC LIMIT 8`, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var ms MediaPlayStat
			if rows.Scan(&ms.MediaID, &ms.MediaName, &ms.Count) == nil {
				rep.TopMedia = append(rep.TopMedia, ms)
			}
		}
	}

	if rows, err := s.db.QueryContext(ctx, `SELECT id, media_id, media_name, client, mode, status, cdn_host, cache, elapsed_ms, stage, created_at
		FROM playback_history WHERE created_at >= ? ORDER BY id DESC LIMIT ?`, since, recentLimit); err == nil {
		defer rows.Close()
		for rows.Next() {
			var r PlaybackRecord
			if rows.Scan(&r.ID, &r.MediaID, &r.MediaName, &r.Client, &r.Mode, &r.Status, &r.CDNHost, &r.Cache, &r.ElapsedMs, &r.Stage, &r.CreatedAt) == nil {
				rep.Recent = append(rep.Recent, r)
			}
		}
	}

	return rep, nil
}
