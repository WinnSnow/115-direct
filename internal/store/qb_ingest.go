package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// TrackQBIngestUpload runs before Enqueue, not at the end of the torrent scan:
// a rapid upload may already be organized while the next file is being hashed.
func (s *Store) TrackQBIngestUpload(ctx context.Context, hash, uploadID string) error {
	return s.trackQBIngest(ctx, hash, uploadID, "")
}

// Single-file torrents use the normal per-file notification. Retain the
// upload -> job association for subscription routing, even on rapid uploads.
func (s *Store) TrackQBSingleUpload(ctx context.Context, hash, uploadID string) error {
	return s.trackQBIngest(ctx, hash, uploadID, "individual")
}

func (s *Store) trackQBIngest(ctx context.Context, hash, uploadID, reported string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO qb_ingest_files(hash,upload_id,reported,created_at)
		VALUES(?,?,?,?) ON CONFLICT(hash,upload_id) DO NOTHING`,
		strings.ToLower(strings.TrimSpace(hash)), uploadID, reported, time.Now().UTC())
	return err
}

const bindQBIngestSQL = `UPDATE qb_ingest_files SET job_id=?
	WHERE job_id='' AND reported NOT IN ('completed','skipped') AND upload_id IN (
		SELECT id FROM upload_tasks WHERE remote_id<>'' AND remote_id=?
	)`

// CreateUploadedJob binds the original upload receipt and the local job in
// one commit. Archival can subsequently replace both the remote ID and the
// job's expected IDs, but it does not change the job ID.
func (s *Store) CreateUploadedJob(ctx context.Context, j *TransferJob, remoteID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	j.CreatedAt = time.Now().UTC()
	j.UpdatedAt = j.CreatedAt
	_, err = tx.ExecContext(ctx, `INSERT INTO transfer_jobs
		(id,source,share_url,status,stage_cid,title,expected,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?)`, j.ID, j.Source, "", j.Status, j.StageCID, j.Title, []byte(j.Expected), j.CreatedAt, j.UpdatedAt)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, bindQBIngestSQL, j.ID, remoteID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) BindQBIngestJob(ctx context.Context, jobID, remoteID string) error {
	_, err := s.db.ExecContext(ctx, bindQBIngestSQL, jobID, remoteID)
	return err
}

func (s *Store) IsQBIngestJob(ctx context.Context, jobID string) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM qb_ingest_files WHERE job_id<>'' AND job_id=? AND reported<>'individual')`, jobID).Scan(&found)
	return found, err
}

type QBIngestFile struct {
	UploadID, JobID, Filename string
	Size                      int64
	Status                    string
}

// Files contains only the changes since the last report, not all files that
// have been ingested since the torrent was added.
type QBIngestReport struct {
	Hash, Title                 string
	StartedAt, LastProgress     time.Time
	Partial, Update, ScanFailed bool
	Files                       []QBIngestFile
}

func qbIngestStatus(upload, job string) string {
	switch job {
	case "completed", "cleaned":
		return "completed"
	case "failed", "waiting_match":
		return job
	case "dismissed":
		return "skipped"
	}
	switch upload {
	case "failed", "retry":
		return "upload_failed"
	case "completed":
		if job == "" {
			// Reused upload receipt or an existing media link. There will be
			// no new organization callback and this isn't a new episode.
			return "skipped"
		}
	}
	return "pending"
}

// Wait for the published manifest. If the scan itself failed partway through,
// the already enqueued files can still finish; report them as a partial batch.
// q.updated_at is deliberately ignored: seeding changes it on every poll.
func pendingQBIngest(ctx context.Context, tx *sql.Tx) ([]QBIngestReport, error) {
	rows, err := tx.QueryContext(ctx, `SELECT q.hash,q.title,q.completed_at,q.status='failed',
		f.upload_id,f.job_id,f.reported,f.created_at,u.filename,u.size,u.status,u.updated_at,j.status,j.updated_at
		FROM qb_tasks q CROSS JOIN json_each(CASE WHEN q.status='failed' THEN
			(SELECT json_group_array(upload_id) FROM qb_ingest_files WHERE hash=q.hash)
			ELSE q.upload_task_ids END) m
		JOIN qb_ingest_files f ON f.hash=q.hash AND f.upload_id=m.value
		JOIN upload_tasks u ON u.id=f.upload_id
		LEFT JOIN transfer_jobs j ON j.id=f.job_id
		WHERE q.status<>'downloading' AND f.reported<>'individual' AND q.hash IN (
			SELECT hash FROM qb_ingest_files WHERE reported NOT IN ('completed','skipped') AND reported<>'individual'
		) ORDER BY q.hash, m.key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var batches []QBIngestReport
	for rows.Next() {
		var hash, title, upload, reported string
		var scanFailed bool
		var job sql.NullString
		var started, organized sql.NullTime
		var created, uploaded time.Time
		var f QBIngestFile
		if err := rows.Scan(&hash, &title, &started, &scanFailed, &f.UploadID, &f.JobID, &reported, &created,
			&f.Filename, &f.Size, &upload, &uploaded, &job, &organized); err != nil {
			return nil, err
		}
		if len(batches) == 0 || batches[len(batches)-1].Hash != hash {
			batches = append(batches, QBIngestReport{Hash: hash, Title: title, StartedAt: started.Time, ScanFailed: scanFailed})
		}
		b := &batches[len(batches)-1]
		for _, at := range []time.Time{created, uploaded, organized.Time} {
			if at.After(b.LastProgress) {
				b.LastProgress = at
			}
		}
		b.Update = b.Update || reported != ""
		if reported == "completed" || reported == "skipped" {
			continue
		}
		f.Status = qbIngestStatus(upload, job.String)
		b.Partial = b.Partial || f.Status == "pending"
		if f.Status != reported {
			b.Files = append(b.Files, f)
		}
	}
	return batches, rows.Err()
}

// ClaimQBIngestReports atomically checkpoints each change before handing it to
// the notifier, as with qB's download/upload reminders. No DB lock is held
// during formatting or delivery. Failed/waiting files remain eligible for a
// later recovery; pending files can produce just one idle report.
func (s *Store) ClaimQBIngestReports(ctx context.Context, idleBefore time.Time) ([]QBIngestReport, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	batches, err := pendingQBIngest(ctx, tx)
	if err != nil {
		return nil, err
	}
	var ready []QBIngestReport
	for _, b := range batches {
		if len(b.Files) == 0 || (b.Partial && (b.Update || b.LastProgress.After(idleBefore))) {
			continue
		}
		for _, f := range b.Files {
			if _, err := tx.ExecContext(ctx, `UPDATE qb_ingest_files SET reported=? WHERE hash=? AND upload_id=?`,
				f.Status, b.Hash, f.UploadID); err != nil {
				return nil, err
			}
		}
		ready = append(ready, b)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ready, nil
}
