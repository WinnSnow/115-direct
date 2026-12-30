package store

import (
	"context"
	"fmt"
	"time"
)

// Keep active jobs ahead of recent results. Never load paths/selections,
// credentials or unrelated transfer payloads for the progress panel.
func (s *Store) RecentScrapes(ctx context.Context) ([]TransferJob, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, source, status, title, actual, error, updated_at
		FROM transfer_jobs WHERE source IN ('rescrape','scrape')
		ORDER BY CASE status WHEN 'organizing' THEN 0 WHEN 'queued' THEN 1 WHEN 'retry' THEN 1 ELSE 2 END,
		updated_at DESC LIMIT 8`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []TransferJob
	for rows.Next() {
		var j TransferJob
		var raw []byte
		if err := rows.Scan(&j.ID, &j.Source, &j.Status, &j.Title, &raw, &j.Error, &j.UpdatedAt); err != nil {
			return nil, err
		}
		j.Actual = raw
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

// Insert the selection with the queue entry, not in a later UPDATE. The
// recovery worker must never see a scoped job without its approved selection.
func (s *Store) QueueRescrape(ctx context.Context, j *TransferJob) error {
	if j.Source != "rescrape" || j.Status != "queued" || len(j.Expected) == 0 {
		return fmt.Errorf("重新刮削任务无效")
	}
	now := time.Now().UTC()
	j.CreatedAt, j.UpdatedAt = now, now
	res, err := s.db.ExecContext(ctx, `INSERT INTO transfer_jobs
		(id, source, share_url, status, title, expected, created_at, updated_at)
		SELECT ?, 'rescrape', '', 'queued', ?, ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM transfer_jobs
			WHERE source='rescrape' AND status IN ('queued','organizing','retry') AND expected=?)`,
		j.ID, j.Title, []byte(j.Expected), now, now, []byte(j.Expected))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fmt.Errorf("所选内容已在重新刮削，请稍后查看刮削日志")
	}
	return nil
}
