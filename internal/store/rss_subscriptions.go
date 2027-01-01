package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

type RSSSubscription struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Query           string     `json:"query"`
	Sources         []string   `json:"sources"`
	CustomURL       string     `json:"custom_url,omitempty"`
	IncludeKeywords []string   `json:"include_keywords"`
	ExcludeKeywords []string   `json:"exclude_keywords"`
	Groups          []string   `json:"groups"`
	MinResolution   int        `json:"min_resolution"`
	ExcludeBatch    bool       `json:"exclude_batch"`
	IncludeRegex    string     `json:"include_regex,omitempty"`
	ExcludeRegex    string     `json:"exclude_regex,omitempty"`
	TMDBKind        string     `json:"tmdb_kind,omitempty"`
	TMDBID          int64      `json:"tmdb_id,omitempty"`
	TMDBTitle       string     `json:"tmdb_title,omitempty"`
	SourceSeason    int        `json:"source_season,omitempty"`
	Season          int        `json:"season,omitempty"`
	EpisodeOffset   int        `json:"episode_offset,omitempty"`
	SkipInLibrary      bool       `json:"skip_in_library"`
	AllowUpgrade       bool       `json:"allow_upgrade"`
	SkipWatchedUpgrade bool       `json:"skip_watched_upgrade"`
	AutoOrganize       bool       `json:"auto_organize"`
	TargetCID       string     `json:"target_cid,omitempty"`
	DeliveryTarget  string     `json:"delivery_target,omitempty"` // "115" (default) | "both" | "cms"
	IntervalMinutes int        `json:"interval_minutes"`
	SmartSchedule   bool       `json:"smart_schedule"`
	Enabled         bool       `json:"enabled"`
	LastCheckedAt   *time.Time `json:"last_checked_at,omitempty"`
	LastNewCount    int        `json:"last_new_count"`
	LastStatus      string     `json:"last_status"`
	LastMessage     string     `json:"last_message,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`

	// Runtime counts (not stored in rss_subscriptions columns)
	DownloadingCount int `json:"downloading_count,omitempty"`
	OrganizedCount   int `json:"organized_count,omitempty"`
	TrackedCount     int `json:"tracked_count,omitempty"`
}

type RSSItem struct {
	ID             string     `json:"id"`
	SubscriptionID string     `json:"subscription_id"`
	InfoHash       string     `json:"info_hash"`
	Title          string     `json:"title"`
	Magnet         string     `json:"magnet"`
	Source         string     `json:"source,omitempty"`
	Season         int        `json:"season,omitempty"`
	Episode        int        `json:"episode,omitempty"`
	EpisodeEnd     int        `json:"episode_end,omitempty"`
	QualityLabel   string     `json:"quality_label,omitempty"`
	Status         string     `json:"status"` // skipped | queued | downloading | completed | organizing | organized | failed
	StageCID       string     `json:"stage_cid,omitempty"`
	JobID          string     `json:"job_id,omitempty"`
	Error          string     `json:"error,omitempty"`
	PubDate        *time.Time `json:"pub_date,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func marshalStringSlice(in []string) string {
	cleaned := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		cleaned = append(cleaned, s)
	}
	raw, err := json.Marshal(cleaned)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func unmarshalStringSlice(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

const rssSubColumns = `id, name, query, sources, custom_url,
	include_keywords, exclude_keywords, groups, min_resolution,
	exclude_batch, include_regex, exclude_regex, tmdb_kind,
	tmdb_id, tmdb_title, source_season, season, episode_offset,
	skip_in_library, allow_upgrade, skip_watched_upgrade, auto_organize, target_cid,
	delivery_target, interval_minutes, smart_schedule, enabled, last_checked_at, last_new_count,
	last_status, last_message, created_at, updated_at`

func (s *Store) migrateRSSColumns() error {
	rows, err := s.db.Query(`PRAGMA table_info(rss_subscriptions)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	hasSourceSeason := false
	hasDeliveryTarget := false
	hasSkipWatchedUpgrade := false
	hasSmartSchedule := false
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		switch name {
		case "source_season":
			hasSourceSeason = true
		case "delivery_target":
			hasDeliveryTarget = true
		case "skip_watched_upgrade":
			hasSkipWatchedUpgrade = true
		case "smart_schedule":
			hasSmartSchedule = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !hasSourceSeason {
		if _, err := s.db.Exec(`ALTER TABLE rss_subscriptions ADD COLUMN source_season INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	if !hasDeliveryTarget {
		if _, err := s.db.Exec(`ALTER TABLE rss_subscriptions ADD COLUMN delivery_target TEXT NOT NULL DEFAULT '115'`); err != nil {
			return err
		}
	}
	if !hasSkipWatchedUpgrade {
		if _, err := s.db.Exec(`ALTER TABLE rss_subscriptions ADD COLUMN skip_watched_upgrade BOOLEAN NOT NULL DEFAULT 1`); err != nil {
			return err
		}
	}
	if !hasSmartSchedule {
		if _, err := s.db.Exec(`ALTER TABLE rss_subscriptions ADD COLUMN smart_schedule BOOLEAN NOT NULL DEFAULT 1`); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) PutRSSSubscription(ctx context.Context, sub *RSSSubscription) error {
	now := time.Now().UTC()
	if sub.CreatedAt.IsZero() {
		sub.CreatedAt = now
	}
	sub.UpdatedAt = now
	if sub.IntervalMinutes <= 0 {
		sub.IntervalMinutes = 60
	}
	if sub.LastStatus == "" {
		sub.LastStatus = "idle"
	}
	if strings.TrimSpace(sub.DeliveryTarget) == "" {
		sub.DeliveryTarget = "115"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO rss_subscriptions(`+rssSubColumns+`)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name,
			query=excluded.query,
			sources=excluded.sources,
			custom_url=excluded.custom_url,
			include_keywords=excluded.include_keywords,
			exclude_keywords=excluded.exclude_keywords,
			groups=excluded.groups,
			min_resolution=excluded.min_resolution,
			exclude_batch=excluded.exclude_batch,
			include_regex=excluded.include_regex,
			exclude_regex=excluded.exclude_regex,
			tmdb_kind=excluded.tmdb_kind,
			tmdb_id=excluded.tmdb_id,
			tmdb_title=excluded.tmdb_title,
			source_season=excluded.source_season,
			season=excluded.season,
			episode_offset=excluded.episode_offset,
			skip_in_library=excluded.skip_in_library,
			allow_upgrade=excluded.allow_upgrade,
			skip_watched_upgrade=excluded.skip_watched_upgrade,
			auto_organize=excluded.auto_organize,
			target_cid=excluded.target_cid,
			delivery_target=excluded.delivery_target,
			interval_minutes=excluded.interval_minutes,
			smart_schedule=excluded.smart_schedule,
			enabled=excluded.enabled,
			last_checked_at=excluded.last_checked_at,
			last_new_count=excluded.last_new_count,
			last_status=excluded.last_status,
			last_message=excluded.last_message,
			updated_at=excluded.updated_at`,
		sub.ID, sub.Name, sub.Query, marshalStringSlice(sub.Sources), sub.CustomURL,
		marshalStringSlice(sub.IncludeKeywords), marshalStringSlice(sub.ExcludeKeywords), marshalStringSlice(sub.Groups), sub.MinResolution,
		sub.ExcludeBatch, sub.IncludeRegex, sub.ExcludeRegex, sub.TMDBKind,
		sub.TMDBID, sub.TMDBTitle, sub.SourceSeason, sub.Season, sub.EpisodeOffset,
		sub.SkipInLibrary, sub.AllowUpgrade, sub.SkipWatchedUpgrade, sub.AutoOrganize, sub.TargetCID,
		sub.DeliveryTarget, sub.IntervalMinutes, sub.SmartSchedule, sub.Enabled, sub.LastCheckedAt, sub.LastNewCount,
		sub.LastStatus, sub.LastMessage, sub.CreatedAt, sub.UpdatedAt,
	)
	return err
}

// UpdateRSSCheckResult keeps a slow search from restoring the source list and
// other rules it read before the user edited (or deleted) the subscription.
func (s *Store) UpdateRSSCheckResult(ctx context.Context, sub *RSSSubscription) error {
	sub.UpdatedAt = time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `UPDATE rss_subscriptions SET
		last_checked_at=?, last_new_count=?, last_status=?, last_message=?, updated_at=?
		WHERE id=? AND last_status != 'completed'`,
		sub.LastCheckedAt, sub.LastNewCount, sub.LastStatus, sub.LastMessage, sub.UpdatedAt, sub.ID)
	return err
}

// Progress is computed from a snapshot and may finish after a source edit.
func (s *Store) ArchiveRSSSubscription(ctx context.Context, id, message string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE rss_subscriptions SET
		enabled=0, last_status='completed', last_message=?, updated_at=?
		WHERE id=? AND enabled=1 AND last_status NOT IN ('completed', 'reopened')`,
		message, time.Now().UTC(), id)
	return err
}

func (s *Store) GetRSSSubscription(ctx context.Context, id string) (*RSSSubscription, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+rssSubColumns+` FROM rss_subscriptions WHERE id=?`, id)
	return scanRSSSubscription(row)
}

func (s *Store) ListRSSSubscriptions(ctx context.Context) ([]RSSSubscription, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+rssSubColumns+` FROM rss_subscriptions ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []RSSSubscription{}
	for rows.Next() {
		sub, err := scanRSSSubscription(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *sub)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return items, nil
	}
	// Populate lightweight per-subscription item stats in a single aggregate query.
	statRows, err := s.db.QueryContext(ctx, `SELECT subscription_id,
		SUM(CASE WHEN status IN ('queued','downloading','organizing') THEN 1 ELSE 0 END),
		SUM(CASE WHEN status IN ('completed','organized') THEN 1 ELSE 0 END),
		COUNT(*)
		FROM rss_items GROUP BY subscription_id`)
	if err == nil {
		defer statRows.Close()
		type counts struct{ dl, org, total int }
		bySub := map[string]counts{}
		for statRows.Next() {
			var subID string
			var c counts
			if statRows.Scan(&subID, &c.dl, &c.org, &c.total) == nil {
				bySub[subID] = c
			}
		}
		for i := range items {
			if c, ok := bySub[items[i].ID]; ok {
				items[i].DownloadingCount = c.dl
				items[i].OrganizedCount = c.org
				items[i].TrackedCount = c.total
			}
		}
	}
	return items, nil
}

func (s *Store) DeleteRSSSubscription(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM rss_subscriptions WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM rss_items WHERE subscription_id=?`, id)
	return nil
}

func (s *Store) DeleteFailedRSSItemsBySubscription(ctx context.Context, subID string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM rss_items WHERE subscription_id=? AND status='failed'`, subID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func scanRSSSubscription(sc subscriptionScanner) (*RSSSubscription, error) {
	var sub RSSSubscription
	var sourcesRaw, incRaw, excRaw, groupsRaw string
	var checked sql.NullTime
	if err := sc.Scan(
		&sub.ID, &sub.Name, &sub.Query, &sourcesRaw, &sub.CustomURL,
		&incRaw, &excRaw, &groupsRaw, &sub.MinResolution,
		&sub.ExcludeBatch, &sub.IncludeRegex, &sub.ExcludeRegex, &sub.TMDBKind,
		&sub.TMDBID, &sub.TMDBTitle, &sub.SourceSeason, &sub.Season, &sub.EpisodeOffset,
		&sub.SkipInLibrary, &sub.AllowUpgrade, &sub.SkipWatchedUpgrade, &sub.AutoOrganize, &sub.TargetCID,
		&sub.DeliveryTarget, &sub.IntervalMinutes, &sub.SmartSchedule, &sub.Enabled, &checked, &sub.LastNewCount,
		&sub.LastStatus, &sub.LastMessage, &sub.CreatedAt, &sub.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if strings.TrimSpace(sub.DeliveryTarget) == "" {
		sub.DeliveryTarget = "115"
	}
	sub.Sources = unmarshalStringSlice(sourcesRaw)
	sub.IncludeKeywords = unmarshalStringSlice(incRaw)
	sub.ExcludeKeywords = unmarshalStringSlice(excRaw)
	sub.Groups = unmarshalStringSlice(groupsRaw)
	if checked.Valid {
		t := checked.Time
		sub.LastCheckedAt = &t
	}
	return &sub, nil
}

const rssItemColumns = `id, subscription_id, info_hash, title, magnet, source,
	season, episode, episode_end, quality_label, status,
	stage_cid, job_id, error, pub_date, created_at, updated_at`

func (s *Store) PutRSSItem(ctx context.Context, item *RSSItem) error {
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	item.InfoHash = strings.ToLower(strings.TrimSpace(item.InfoHash))
	_, err := s.db.ExecContext(ctx, `INSERT INTO rss_items(`+rssItemColumns+`)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(subscription_id, info_hash) DO UPDATE SET
			title=excluded.title,
			magnet=excluded.magnet,
			source=excluded.source,
			season=excluded.season,
			episode=excluded.episode,
			episode_end=excluded.episode_end,
			quality_label=excluded.quality_label,
			status=excluded.status,
			stage_cid=CASE WHEN excluded.stage_cid!='' THEN excluded.stage_cid ELSE rss_items.stage_cid END,
			job_id=CASE WHEN excluded.job_id!='' THEN excluded.job_id ELSE rss_items.job_id END,
			error=excluded.error,
			pub_date=COALESCE(excluded.pub_date, rss_items.pub_date),
			updated_at=excluded.updated_at`,
		item.ID, item.SubscriptionID, item.InfoHash, item.Title, item.Magnet, item.Source,
		item.Season, item.Episode, item.EpisodeEnd, item.QualityLabel, item.Status,
		item.StageCID, item.JobID, item.Error, item.PubDate, item.CreatedAt, item.UpdatedAt,
	)
	return err
}

func (s *Store) ListRSSItemsBySubscription(ctx context.Context, subID string, limit int) ([]RSSItem, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	return s.rssItemRows(ctx, subID, "1=1", limit, 0)
}

type RSSHistoryStats struct {
	All int `json:"all"`
	Failed int `json:"failed"`
	Total int `json:"total"`
}

func (s *Store) RSSHistoryPage(ctx context.Context, subID string, f RecordFilter) ([]RSSItem, RSSHistoryStats, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 200
	}
	condition := "1=1"
	switch f.Status {
	case "active":
		condition = "status IN ('queued','downloading','organizing')"
	case "organized":
		condition = "status IN ('organized','completed')"
	case "failed":
		condition = "status='failed'"
	case "skipped":
		condition = "status='skipped'"
	}
	var stats RSSHistoryStats
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(CASE WHEN status='failed' THEN 1 END),
		COUNT(CASE WHEN `+condition+` THEN 1 END) FROM rss_items WHERE subscription_id=?`, subID).Scan(&stats.All, &stats.Failed, &stats.Total)
	if err != nil {
		return nil, stats, err
	}
	items, err := s.rssItemRows(ctx, subID, condition, f.Limit, max(0, f.Offset))
	return items, stats, err
}

func (s *Store) rssItemRows(ctx context.Context, subID, condition string, limit, offset int) ([]RSSItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+rssItemColumns+` FROM rss_items
		WHERE subscription_id=? AND `+condition+` ORDER BY COALESCE(pub_date, created_at) DESC, created_at DESC, id DESC LIMIT ? OFFSET ?`, subID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRSSItems(rows)
}

func (s *Store) ListRSSItemsByStatus(ctx context.Context, statuses []string, limit int) ([]RSSItem, error) {
	if len(statuses) == 0 {
		return []RSSItem{}, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	placeholders := make([]string, len(statuses))
	args := make([]any, 0, len(statuses)+1)
	for i, st := range statuses {
		placeholders[i] = "?"
		args = append(args, st)
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `SELECT `+rssItemColumns+` FROM rss_items
		WHERE status IN (`+strings.Join(placeholders, ",")+`) ORDER BY updated_at ASC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRSSItems(rows)
}

func (s *Store) RSSSeenHashes(ctx context.Context, subID string) (map[string]string, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if strings.TrimSpace(subID) != "" {
		rows, err = s.db.QueryContext(ctx, `SELECT info_hash, status FROM rss_items WHERE subscription_id=?`, subID)
	} else {
		rows, err = s.db.QueryContext(ctx, `SELECT info_hash, status FROM rss_items`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var h, st string
		if err := rows.Scan(&h, &st); err != nil {
			return nil, err
		}
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		// Prefer active/completed status over skipped when queried globally.
		if prev, exists := out[h]; !exists || prev == "skipped" {
			out[h] = st
		}
	}
	return out, rows.Err()
}

// RSSSeenEpisodes returns season -> episode -> status for all non-failed items
// already tracked under a subscription so different 115 share codes / magnets
// reposting the same episode are automatically deduplicated across checks.
func (s *Store) RSSSeenEpisodes(ctx context.Context, subID string) (map[int]map[int]string, error) {
	id := strings.TrimSpace(subID)
	if id == "" {
		return map[int]map[int]string{}, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT season, episode, episode_end, status FROM rss_items
		WHERE subscription_id=? AND status!='failed' AND season>0 AND episode>0`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]map[int]string{}
	for rows.Next() {
		var season, ep, epEnd int
		var st string
		if err := rows.Scan(&season, &ep, &epEnd, &st); err != nil {
			return nil, err
		}
		if epEnd < ep || epEnd-ep > 200 {
			epEnd = ep
		}
		if out[season] == nil {
			out[season] = map[int]string{}
		}
		for e := ep; e <= epEnd; e++ {
			if prev, exists := out[season][e]; !exists || prev == "skipped" {
				out[season][e] = st
			}
		}
	}
	return out, rows.Err()
}

// RSSFailedEpisodes returns season -> episode -> true for episodes that had at least one
// failed attempt under this subscription and NO active/completed/organized item yet,
// allowing previously skipped alternate candidates (e.g. magnets) to recover automatically.
func (s *Store) RSSFailedEpisodes(ctx context.Context, subID string) (map[int]map[int]bool, error) {
	id := strings.TrimSpace(subID)
	if id == "" {
		return map[int]map[int]bool{}, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT season, episode, episode_end, status FROM rss_items
		WHERE subscription_id=? AND season>0 AND episode>0`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	failed := map[int]map[int]bool{}
	healthy := map[int]map[int]bool{}
	for rows.Next() {
		var season, ep, epEnd int
		var st string
		if err := rows.Scan(&season, &ep, &epEnd, &st); err != nil {
			return nil, err
		}
		if epEnd < ep || epEnd-ep > 200 {
			epEnd = ep
		}
		for e := ep; e <= epEnd; e++ {
			switch st {
			case "failed":
				if failed[season] == nil {
					failed[season] = map[int]bool{}
				}
				failed[season][e] = true
			case "queued", "downloading", "completed", "organizing", "organized":
				if healthy[season] == nil {
					healthy[season] = map[int]bool{}
				}
				healthy[season][e] = true
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[int]map[int]bool{}
	for season, eps := range failed {
		for e := range eps {
			if healthy[season] != nil && healthy[season][e] {
				continue
			}
			if out[season] == nil {
				out[season] = map[int]bool{}
			}
			out[season][e] = true
		}
	}
	return out, nil
}

func (s *Store) DeleteRSSItem(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM rss_items WHERE id=?`, id)
	return err
}

// ListPendingRSSItemsByHashes returns queued/downloading rss_items rows matching the
// given info hashes so callers can inspect or clean up their staging directories.
func (s *Store) ListPendingRSSItemsByHashes(ctx context.Context, hashes []string) ([]RSSItem, error) {
	out := []RSSItem{}
	for _, h := range hashes {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		rows, err := s.db.QueryContext(ctx, `SELECT `+rssItemColumns+` FROM rss_items WHERE lower(info_hash)=? AND status IN ('queued','downloading')`, h)
		if err != nil {
			return out, err
		}
		items, scanErr := scanRSSItems(rows)
		_ = rows.Close()
		if scanErr != nil {
			return out, scanErr
		}
		out = append(out, items...)
	}
	return out, nil
}

// DeletePendingRSSItemsByHashes removes queued/downloading rss_items rows matching the
// given info hashes (e.g. when the user deletes stalled 115 offline tasks), so those
// releases immediately become actionable again in resource search.
func (s *Store) DeletePendingRSSItemsByHashes(ctx context.Context, hashes []string) (int64, error) {
	var total int64
	for _, h := range hashes {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		res, err := s.db.ExecContext(ctx, `DELETE FROM rss_items WHERE lower(info_hash)=? AND status IN ('queued','downloading')`, h)
		if err != nil {
			return total, err
		}
		if n, err := res.RowsAffected(); err == nil {
			total += n
		}
	}
	return total, nil
}

func (s *Store) GetRSSItemByHash(ctx context.Context, subID, hash string) (*RSSItem, error) {
	return s.getRSSItem(ctx, "subscription_id=? AND info_hash=?", subID, strings.ToLower(strings.TrimSpace(hash)))
}

func (s *Store) GetRSSItemByJobID(ctx context.Context, jobID string) (*RSSItem, error) {
	if strings.TrimSpace(jobID) == "" {
		return nil, sql.ErrNoRows
	}
	return s.getRSSItem(ctx, "job_id=?", jobID)
}

func (s *Store) getRSSItem(ctx context.Context, condition string, args ...any) (*RSSItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+rssItemColumns+` FROM rss_items WHERE `+condition+` ORDER BY updated_at DESC LIMIT 1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items, err := scanRSSItems(rows)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, sql.ErrNoRows
	}
	return &items[0], nil
}

func scanRSSItems(rows *sql.Rows) ([]RSSItem, error) {
	items := []RSSItem{}
	for rows.Next() {
		var it RSSItem
		var pub sql.NullTime
		if err := rows.Scan(
			&it.ID, &it.SubscriptionID, &it.InfoHash, &it.Title, &it.Magnet, &it.Source,
			&it.Season, &it.Episode, &it.EpisodeEnd, &it.QualityLabel, &it.Status,
			&it.StageCID, &it.JobID, &it.Error, &pub, &it.CreatedAt, &it.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if pub.Valid {
			t := pub.Time
			it.PubDate = &t
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// RSSSubscriptionIDByJobID returns the subscription ID owning the given organize job_id, if any.
func (s *Store) RSSSubscriptionIDByJobID(ctx context.Context, jobID string) (string, error) {
	if strings.TrimSpace(jobID) == "" {
		return "", nil
	}
	var subID string
	err := s.db.QueryRowContext(ctx, `SELECT subscription_id FROM rss_items WHERE job_id=? LIMIT 1`, jobID).Scan(&subID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return subID, err
}
