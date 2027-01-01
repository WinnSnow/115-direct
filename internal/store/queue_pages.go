package store

import (
	"context"
	"database/sql"
	"errors"
)

type QueueStats struct {
	All       int `json:"all"`
	Attention int `json:"attention"`
	Failed    int `json:"failed"`
	Offset    int `json:"offset"`
}

func (s *Store) ReviewPage(ctx context.Context, filter RecordFilter) ([]DeletionReview, QueueStats, error) {
	f := recordPage(filter)
	stats := QueueStats{Offset: f.Offset}
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(CASE WHEN status='pending' THEN 1 END) FROM deletion_reviews`).Scan(&stats.All, &stats.Attention)
	if err != nil {
		return nil, stats, err
	}
	items, err := s.reviewRows(ctx, f.Status == "pending", f.Limit, f.Offset)
	return items, stats, err
}

func (s *Store) ExecutionPage(ctx context.Context, filter RecordFilter, focus string) ([]Execution, QueueStats, error) {
	var stats QueueStats
	f := recordPage(filter)
	const attention = "status!='completed' OR error!=''"
	const ordering = " ORDER BY CASE WHEN status='completed' THEN 1 ELSE 0 END, updated_at DESC, id DESC"
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(CASE WHEN `+attention+` THEN 1 END),
		COUNT(CASE WHEN status!='completed' AND error!='' THEN 1 END) FROM execution_steps`).Scan(&stats.All, &stats.Attention, &stats.Failed)
	if err != nil {
		return nil, stats, err
	}
	from := " FROM execution_steps"
	if f.Status == "attention" {
		from += " WHERE " + attention
	}
	stats.Offset = f.Offset
	// Notification links may refer to an execution outside the first page.
	if focus != "" {
		var idx int
		err := s.db.QueryRowContext(ctx, "SELECT idx FROM (SELECT id, ROW_NUMBER() OVER ("+ordering+") - 1 AS idx"+from+") WHERE id=?", focus).Scan(&idx)
		if err == nil {
			stats.Offset = idx / f.Limit * f.Limit
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, stats, err
		}
	}
	items, err := s.listExecutions(ctx, "SELECT id,kind,status,body,error,updated_at"+from+ordering+" LIMIT ? OFFSET ?", f.Limit, stats.Offset)
	return items, stats, err
}
