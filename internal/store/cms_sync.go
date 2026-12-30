package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Only the summary is visible through the API. Payload includes the original
// or newly created link (and its password) and is always sealed at rest.
type CMSSyncTask struct {
	ID        string      `json:"id"`
	Title     string      `json:"title"`
	Source    string      `json:"source"`
	Status    string      `json:"status"`
	Message   string      `json:"message"`
	FileCount int         `json:"file_count"`
	Attempts  int         `json:"attempts"`
	NextAt    *time.Time  `json:"next_at,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
	Revision  int64       `json:"-"`
	Data      CMSSyncData `json:"-"`
}

type CMSEpisode struct {
	Season, Episode int
}

type CMSSyncData struct {
	Kind, Title, Target, SubscriptionID, QBHash string
	TMDBID                                      int64
	Year                                        int
	RemoteIDs                                   []string
	OriginalURL, ShareURL                       string
	ShareAt                                     time.Time
	PackedIDs                                   []string
	Episodes                                    []CMSEpisode
	SentAt                                      time.Time
	DedupKeys                                   []string
	Failures                                    int
	Transferred, Uncertain                      bool
}

var ErrCMSSyncConflict = errors.New("CMS 同步记录已更新，请刷新后重试")

func (s *Store) sealCMSSync(d CMSSyncData) (string, error) {
	raw, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	return s.vault.Seal(string(raw))
}

func (s *Store) insertCMSSync(ctx context.Context, tx *sql.Tx, t *CMSSyncTask) error {
	sealed, err := s.sealCMSSync(t.Data)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	_, err = tx.ExecContext(ctx, `INSERT INTO cms_sync_tasks
		(id,title,source,status,message,file_count,next_at,created_at,updated_at,payload)
		VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
		t.ID, t.Title, t.Source, t.Status, t.Message, t.FileCount, now, now, now, sealed)
	return err
}

// RegisterCMSSync commits the qB callback marker and work in one transaction.
// A nil task means this callback was a no-op or opted out. No scan of past
// uploads or existing media is used to create work.
func (s *Store) RegisterCMSSync(ctx context.Context, t *CMSSyncTask, qbJobID string, ids []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if qbJobID != "" {
		taskID := ""
		if t != nil {
			taskID = t.ID
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO cms_sync_inputs(job_id,task_id,remote_ids)
			VALUES(?,?,?) ON CONFLICT(job_id) DO NOTHING`, qbJobID, taskID, marshalStringSlice(ids))
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return nil
		}
	}
	if t != nil {
		if err := s.insertCMSSync(ctx, tx, t); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const cmsSyncColumns = `id,title,source,status,message,file_count,attempts,next_at,created_at,updated_at,revision`

func (t *CMSSyncTask) scanFields() []any {
	return []any{&t.ID, &t.Title, &t.Source, &t.Status, &t.Message, &t.FileCount, &t.Attempts,
		&t.NextAt, &t.CreatedAt, &t.UpdatedAt, &t.Revision}
}

func (s *Store) CMSSyncTask(ctx context.Context, id string) (*CMSSyncTask, error) {
	var t CMSSyncTask
	var sealed string
	row := s.db.QueryRowContext(ctx, "SELECT "+cmsSyncColumns+",payload FROM cms_sync_tasks WHERE id=?", id)
	if err := row.Scan(append(t.scanFields(), &sealed)...); err != nil {
		return nil, err
	}
	raw, err := s.vault.Open(sealed)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &t.Data); err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) ListCMSSyncTasks(ctx context.Context, limit, offset int) ([]CMSSyncTask, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM cms_sync_tasks").Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+cmsSyncColumns+` FROM cms_sync_tasks
		ORDER BY updated_at DESC, id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []CMSSyncTask{}
	for rows.Next() {
		var t CMSSyncTask
		if err := rows.Scan(t.scanFields()...); err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, rows.Err()
}

func (s *Store) DueCMSSync(ctx context.Context, now time.Time) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM cms_sync_tasks WHERE next_at<=?
		ORDER BY next_at, id LIMIT 16`, now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SaveCMSSyncTask checkpoints the send intent and its exact episode keys
// BEFORE the POST. An interrupted send resumes with read-only verification.
// Only the owner of a failed send may remove its own reservations.
func (s *Store) SaveCMSSyncTask(ctx context.Context, t *CMSSyncTask, extra ...CMSSyncTask) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	d := &t.Data
	switch t.Status {
	case "sending":
		for _, k := range d.DedupKeys {
			if _, err := tx.ExecContext(ctx, `INSERT INTO message_dedup(dedup_key,created_at) VALUES(?,?)
				ON CONFLICT(dedup_key) DO UPDATE SET created_at=excluded.created_at`, k, d.SentAt.UTC()); err != nil {
				return err
			}
		}
	case "retrying", "failed", "queued":
		if !d.SentAt.IsZero() {
			for _, k := range d.DedupKeys {
				if _, err := tx.ExecContext(ctx, `DELETE FROM message_dedup WHERE dedup_key=? AND created_at=?`, k, d.SentAt.UTC()); err != nil {
					return err
				}
			}
			d.SentAt, d.DedupKeys = time.Time{}, nil
		}
	case "indexed", "skipped", "stopped":
		d.OriginalURL, d.ShareURL = "", ""
	}
	sealed, err := s.sealCMSSync(*d)
	if err != nil {
		return err
	}
	t.UpdatedAt = time.Now().UTC()
	r, err := tx.ExecContext(ctx, `UPDATE cms_sync_tasks SET title=?,status=?,message=?,file_count=?,attempts=?,
		next_at=?,updated_at=?,payload=?,revision=revision+1 WHERE id=? AND revision=?`,
		t.Title, t.Status, t.Message, t.FileCount, t.Attempts, t.NextAt, t.UpdatedAt, sealed, t.ID, t.Revision)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return ErrCMSSyncConflict
	}
	for i := range extra {
		if err := s.insertCMSSync(ctx, tx, &extra[i]); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	t.Revision++
	return nil
}

// CMSSyncQBSource works before the downloader has finished hashing the
// remaining files. Always bind by job_id, not the pre-archive 115 file ID.
func (s *Store) CMSSyncQBSource(ctx context.Context, jobID string) (QBTask, error) {
	var q QBTask
	err := s.db.QueryRowContext(ctx, `SELECT q.hash,q.subscription_id,q.created_at
		FROM qb_ingest_files f JOIN qb_tasks q ON q.hash=f.hash
		WHERE f.job_id<>'' AND f.job_id=? ORDER BY f.created_at LIMIT 1`, jobID).
		Scan(&q.Hash, &q.SubscriptionID, &q.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return QBTask{}, nil
	}
	return q, err
}

// CMSSyncBatch waits for the *published* manifest, every upload and each
// final organize callback (including no-ops). The notification checkpoint
// qb_ingest_files.reported is intentionally not used. A torrent can contain
// several works: only return the final IDs registered for this exact task.
func (s *Store) CMSSyncBatch(ctx context.Context, hash, taskID string) ([]string, string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT q.status,q.total_files,json_array_length(q.upload_task_ids),
		coalesce(u.status,''),f.job_id,coalesce(j.status,''),i.task_id,coalesce(i.remote_ids,'[]')
		FROM qb_tasks q LEFT JOIN json_each(q.upload_task_ids) m
		LEFT JOIN qb_ingest_files f ON f.hash=q.hash AND f.upload_id=m.value
		LEFT JOIN upload_tasks u ON u.id=m.value
		LEFT JOIN transfer_jobs j ON j.id=f.job_id
		LEFT JOIN cms_sync_inputs i ON i.job_id=f.job_id
		WHERE q.hash=? ORDER BY m.key`, hash)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var ids []string
	var total, got int
	for rows.Next() {
		var status, upload, job, raw string
		var jobID, owner sql.NullString
		var count int
		if err := rows.Scan(&status, &total, &count, &upload, &jobID, &job, &owner, &raw); err != nil {
			return nil, "", err
		}
		got++
		if status == "failed" || upload == "failed" || upload == "retry" {
			return nil, "qB 上传异常，等待重试上传", nil
		}
		if total == 0 || count != total || status == "downloading" || !jobID.Valid {
			return nil, "等待 qB 确认完整文件清单", nil
		}
		if upload != "completed" || (status != "uploaded" && status != "cleaned") {
			return nil, "等待 qB 全部上传完成", nil
		}
		if jobID.String == "" || job == "dismissed" {
			continue // reused receipt, or dismissed without new media
		}
		if job == "failed" || job == "waiting_match" {
			return nil, "等待处理整批中的整理失败或待匹配文件", nil
		}
		if (job != "completed" && job != "cleaned") || !owner.Valid {
			return nil, "等待全部文件整理完成", nil
		}
		if owner.String == taskID {
			ids = append(ids, unmarshalStringSlice(raw)...)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	if got == 0 {
		return nil, "", sql.ErrNoRows
	}
	if got != total {
		return nil, "等待 qB 确认完整文件清单", nil
	}
	return ids, "", nil
}
