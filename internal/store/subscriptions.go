package store

import (
	"context"
	"database/sql"
	"time"
)

type ShareSubscription struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	ShareURL        string     `json:"share_url"`
	ShareCode       string     `json:"share_code,omitempty"`
	TMDBKind        string     `json:"tmdb_kind,omitempty"`
	TMDBID          int64      `json:"tmdb_id,omitempty"`
	IntervalMinutes int        `json:"interval_minutes"`
	Enabled         bool       `json:"enabled"`
	LastCheckedAt   *time.Time `json:"last_checked_at,omitempty"`
	LastNewCount    int        `json:"last_new_count"`
	LastStatus      string     `json:"last_status"`
	LastMessage     string     `json:"last_message,omitempty"`
	LastJobID       string     `json:"last_job_id,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (s *Store) PutSubscription(ctx context.Context, sub *ShareSubscription) error {
	now := time.Now().UTC()
	if sub.CreatedAt.IsZero() {
		sub.CreatedAt = now
	}
	sub.UpdatedAt = now
	if sub.IntervalMinutes <= 0 {
		sub.IntervalMinutes = 360
	}
	if sub.LastStatus == "" {
		sub.LastStatus = "idle"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO share_subscriptions(
		id, name, share_url, share_code, tmdb_kind, tmdb_id, interval_minutes, enabled,
		last_checked_at, last_new_count, last_status, last_message, last_job_id, created_at, updated_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		name=excluded.name,
		share_url=excluded.share_url,
		share_code=excluded.share_code,
		tmdb_kind=excluded.tmdb_kind,
		tmdb_id=excluded.tmdb_id,
		interval_minutes=excluded.interval_minutes,
		enabled=excluded.enabled,
		last_checked_at=excluded.last_checked_at,
		last_new_count=excluded.last_new_count,
		last_status=excluded.last_status,
		last_message=excluded.last_message,
		last_job_id=excluded.last_job_id,
		updated_at=excluded.updated_at`,
		sub.ID, sub.Name, sub.ShareURL, sub.ShareCode, sub.TMDBKind, sub.TMDBID, sub.IntervalMinutes, sub.Enabled,
		sub.LastCheckedAt, sub.LastNewCount, sub.LastStatus, sub.LastMessage, sub.LastJobID, sub.CreatedAt, sub.UpdatedAt,
	)
	return err
}

func (s *Store) GetSubscription(ctx context.Context, id string) (*ShareSubscription, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, name, share_url, share_code, tmdb_kind, tmdb_id, interval_minutes, enabled,
		last_checked_at, last_new_count, last_status, last_message, last_job_id, created_at, updated_at
		FROM share_subscriptions WHERE id=?`, id)
	return scanSubscription(row)
}

func (s *Store) ListSubscriptions(ctx context.Context) ([]ShareSubscription, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, share_url, share_code, tmdb_kind, tmdb_id, interval_minutes, enabled,
		last_checked_at, last_new_count, last_status, last_message, last_job_id, created_at, updated_at
		FROM share_subscriptions ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ShareSubscription{}
	for rows.Next() {
		sub, err := scanSubscription(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *sub)
	}
	return items, rows.Err()
}

func (s *Store) DeleteSubscription(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM share_subscriptions WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) ListWaitingMatchJobs(ctx context.Context, sender string, limit int) ([]TransferJob, error) {
	if limit <= 0 {
		limit = 20
	}
	var (
		rows *sql.Rows
		err  error
	)
	if sender != "" {
		rows, err = s.db.QueryContext(ctx, `SELECT id, source, sender, share_url, share_code, status, stage_cid,
			tmdb_kind, tmdb_id, title, expected, actual, candidates, error, cleanup_at, created_at, updated_at
			FROM transfer_jobs WHERE status='waiting_match' AND (sender=? OR sender='') ORDER BY CASE WHEN sender=? THEN 0 ELSE 1 END, updated_at DESC LIMIT ?`, sender, sender, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `SELECT id, source, sender, share_url, share_code, status, stage_cid,
			tmdb_kind, tmdb_id, title, expected, actual, candidates, error, cleanup_at, created_at, updated_at
			FROM transfer_jobs WHERE status='waiting_match' ORDER BY updated_at DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []TransferJob{}
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *job)
	}
	return items, rows.Err()
}

type subscriptionScanner interface {
	Scan(dest ...any) error
}

func scanSubscription(s subscriptionScanner) (*ShareSubscription, error) {
	var sub ShareSubscription
	var checked sql.NullTime
	if err := s.Scan(
		&sub.ID, &sub.Name, &sub.ShareURL, &sub.ShareCode, &sub.TMDBKind, &sub.TMDBID, &sub.IntervalMinutes, &sub.Enabled,
		&checked, &sub.LastNewCount, &sub.LastStatus, &sub.LastMessage, &sub.LastJobID, &sub.CreatedAt, &sub.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if checked.Valid {
		t := checked.Time
		sub.LastCheckedAt = &t
	}
	return &sub, nil
}
