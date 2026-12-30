package store

import (
	"context"
	"fmt"
	"time"
)

// SplitCollection commits the receipt and *all* its independent work items
// together. Only the receipt owns the share URL, revision and receive attempts.
func (s *Store) SplitCollection(ctx context.Context, parent *TransferJob, children []TransferJob) error {
	if len(children) == 0 {
		return fmt.Errorf("合集没有影片")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	res, err := tx.ExecContext(ctx, `UPDATE transfer_jobs SET status='split', error='', candidates=NULL, updated_at=?
		WHERE id=? AND stage_cid=? AND tmdb_id=0 AND status<>'split'`, now, parent.ID, parent.StageCID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("合集任务已变化，请刷新")
	}
	for _, child := range children {
		if _, err := tx.ExecContext(ctx, `INSERT INTO transfer_jobs
			(id,source,sender,share_url,status,stage_cid,tmdb_kind,title,expected,actual,created_at,updated_at)
			VALUES(?,'collection',?,'','received',?,'movie',?,?,?,?,?)`, child.ID, parent.Sender, child.StageCID,
			child.Title, []byte(child.Expected), []byte(child.Actual), now, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO collection_members(parent_id,job_id) VALUES(?,?)`, parent.ID, child.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at)
			SELECT ?,value,? FROM settings WHERE key=?`, "rss_job_hint:"+child.ID, now, "rss_job_hint:"+parent.ID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key=?", "recognition-hint:"+parent.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// CompletedCollection returns a positive count only after every child succeeds.
func (s *Store) CompletedCollection(ctx context.Context, id string) (string, int, error) {
	var title string
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT p.title, COUNT(*) FROM collection_members m
		JOIN transfer_jobs p ON p.id=m.parent_id JOIN transfer_jobs j ON j.id=m.job_id
		WHERE m.parent_id=? GROUP BY p.id HAVING MIN(j.status='completed')=1`, id).Scan(&title, &count)
	return title, count, err
}
