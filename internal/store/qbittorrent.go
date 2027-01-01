package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

type QBTask struct {
	Hash           string     `json:"hash"`
	Title          string     `json:"title"`
	Source         string     `json:"source,omitempty"`
	SubscriptionID string     `json:"subscription_id,omitempty"`
	Tag            string     `json:"tag"`
	Category       string     `json:"category,omitempty"`
	RemotePath     string     `json:"remote_path,omitempty"`
	LocalPath      string     `json:"local_path,omitempty"`
	TargetCID      string     `json:"target_cid,omitempty"`
	SizeBytes      int64      `json:"size_bytes"`
	Progress       float64    `json:"progress"`
	QBState        string     `json:"qb_state,omitempty"`
	DlSpeed        int64      `json:"dlspeed"`
	UpSpeed        int64      `json:"upspeed"`
	Ratio          float64    `json:"ratio"`
	Status         string     `json:"status"` // downloading | uploading | uploaded | cleaned | failed
	UploadTaskIDs  []string   `json:"upload_task_ids,omitempty"`
	UploadedFiles  int        `json:"uploaded_files"`
	TotalFiles     int        `json:"total_files"`
	Error          string     `json:"error,omitempty"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
	UploadedAt     *time.Time `json:"uploaded_at,omitempty"`
	CleanupAt      *time.Time `json:"cleanup_at,omitempty"`
	CleanedAt      *time.Time `json:"cleaned_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

const qbTaskColumns = `hash, title, source, subscription_id, tag, category, remote_path, local_path, target_cid,
	size_bytes, progress, qb_state, dlspeed, upspeed, ratio, status, upload_task_ids, uploaded_files, total_files,
	error, completed_at, uploaded_at, cleanup_at, cleaned_at, created_at, updated_at`

func scanQBTask(scanner interface{ Scan(dest ...any) error }) (*QBTask, error) {
	var t QBTask
	var uploadIDsRaw string
	var completedAt, uploadedAt, cleanupAt, cleanedAt sql.NullTime
	if err := scanner.Scan(
		&t.Hash, &t.Title, &t.Source, &t.SubscriptionID, &t.Tag, &t.Category,
		&t.RemotePath, &t.LocalPath, &t.TargetCID,
		&t.SizeBytes, &t.Progress, &t.QBState, &t.DlSpeed, &t.UpSpeed, &t.Ratio,
		&t.Status, &uploadIDsRaw, &t.UploadedFiles, &t.TotalFiles, &t.Error,
		&completedAt, &uploadedAt, &cleanupAt, &cleanedAt, &t.CreatedAt, &t.UpdatedAt,
	); err != nil {
		return nil, err
	}
	t.UploadTaskIDs = unmarshalStringSlice(uploadIDsRaw)
	if completedAt.Valid {
		v := completedAt.Time.UTC()
		t.CompletedAt = &v
	}
	if uploadedAt.Valid {
		v := uploadedAt.Time.UTC()
		t.UploadedAt = &v
	}
	if cleanupAt.Valid {
		v := cleanupAt.Time.UTC()
		t.CleanupAt = &v
	}
	if cleanedAt.Valid {
		v := cleanedAt.Time.UTC()
		t.CleanedAt = &v
	}
	return &t, nil
}

func (s *Store) PutQBTask(ctx context.Context, t *QBTask) error {
	now := time.Now().UTC()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	t.UpdatedAt = now
	t.Hash = strings.ToLower(strings.TrimSpace(t.Hash))
	if t.Status == "" {
		t.Status = "downloading"
	}
	if t.Tag == "" {
		t.Tag = "115-direct"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO qb_tasks(`+qbTaskColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(hash) DO UPDATE SET
			title=excluded.title, source=excluded.source, subscription_id=excluded.subscription_id,
			tag=excluded.tag, category=excluded.category, remote_path=excluded.remote_path,
			local_path=excluded.local_path, target_cid=excluded.target_cid,
			size_bytes=excluded.size_bytes, progress=excluded.progress, qb_state=excluded.qb_state,
			dlspeed=excluded.dlspeed, upspeed=excluded.upspeed, ratio=excluded.ratio,
			status=excluded.status, upload_task_ids=excluded.upload_task_ids,
			uploaded_files=excluded.uploaded_files, total_files=excluded.total_files,
			error=excluded.error, completed_at=excluded.completed_at, uploaded_at=excluded.uploaded_at,
			cleanup_at=excluded.cleanup_at, cleaned_at=excluded.cleaned_at, updated_at=excluded.updated_at`,
		t.Hash, t.Title, t.Source, t.SubscriptionID, t.Tag, t.Category,
		t.RemotePath, t.LocalPath, t.TargetCID,
		t.SizeBytes, t.Progress, t.QBState, t.DlSpeed, t.UpSpeed, t.Ratio,
		t.Status, marshalStringSlice(t.UploadTaskIDs), t.UploadedFiles, t.TotalFiles, t.Error,
		t.CompletedAt, t.UploadedAt, t.CleanupAt, t.CleanedAt, t.CreatedAt, t.UpdatedAt,
	)
	return err
}

func (s *Store) GetQBTask(ctx context.Context, hash string) (*QBTask, error) {
	hash = strings.ToLower(strings.TrimSpace(hash))
	row := s.db.QueryRowContext(ctx, `SELECT `+qbTaskColumns+` FROM qb_tasks WHERE hash=?`, hash)
	return scanQBTask(row)
}

func (s *Store) QBTaskCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT status, COUNT(*) FROM qb_tasks GROUP BY status")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, err
		}
		counts[status] = count
	}
	return counts, rows.Err()
}

func (s *Store) ListQBTasks(ctx context.Context, status string, limit int) ([]QBTask, error) {
	return s.QBTasksPage(ctx, status, limit, 0)
}

func (s *Store) QBTasksPage(ctx context.Context, status string, limit, offset int) ([]QBTask, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	status = strings.ToLower(strings.TrimSpace(status))
	var (
		rows *sql.Rows
		err  error
	)
	if status == "" || status == "all" {
		rows, err = s.db.QueryContext(ctx, `SELECT `+qbTaskColumns+` FROM qb_tasks ORDER BY created_at DESC, hash DESC LIMIT ? OFFSET ?`, limit, max(offset, 0))
	} else {
		rows, err = s.db.QueryContext(ctx, `SELECT `+qbTaskColumns+` FROM qb_tasks WHERE status=? ORDER BY created_at DESC, hash DESC LIMIT ? OFFSET ?`, status, limit, max(offset, 0))
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QBTask{}
	for rows.Next() {
		t, err := scanQBTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) DeleteQBTask(ctx context.Context, hash string) error {
	hash = strings.ToLower(strings.TrimSpace(hash))
	_, err := s.db.ExecContext(ctx, `DELETE FROM qb_tasks WHERE hash=?`, hash)
	return err
}

// IsQBUpload reports whether a task is already monitored as a qB transfer.
func (s *Store) IsQBUpload(ctx context.Context, id string) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM qb_tasks AS q, json_each(q.upload_task_ids) AS f
		WHERE q.status IN ('uploading','failed') AND f.value=?)`, id).Scan(&found)
	return found, err
}
