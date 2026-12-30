package store

import (
	"context"
	"errors"
	"time"
)

// This is an opt-in repair path for old manual torrents with no callback
// ledger. The background worker never calls either of these queries.
const legacyCMSWhere = `q.status IN ('uploaded','cleaned') AND q.subscription_id IN ('manual','')
	AND q.total_files>0 AND q.total_files=q.uploaded_files AND q.total_files=json_array_length(q.upload_task_ids)
	AND NOT EXISTS (SELECT 1 FROM qb_ingest_files f WHERE f.hash=q.hash)`

type LegacyCMSBatch struct {
	Hash      string    `json:"hash"`
	Title     string    `json:"title"`
	Count     int       `json:"file_count"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Store) LegacyCMSBatches(ctx context.Context) ([]LegacyCMSBatch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT q.hash,q.title,q.total_files,q.created_at FROM qb_tasks q WHERE `+legacyCMSWhere+` ORDER BY q.created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LegacyCMSBatch{}
	for rows.Next() {
		var b LegacyCMSBatch
		if err := rows.Scan(&b.Hash, &b.Title, &b.Count, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

var ErrLegacyCMSBatch = errors.New("旧任务的原件、归档文件或作品归属不完整，未发送")

// Match each original receipt to its exact completed archive step, final ID
// and digest. No fuzzy title match, directory walk or cross-work sharing.
func (s *Store) LegacyCMSFiles(ctx context.Context, hash string) (CMSSyncData, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT q.total_files, f.key, j.tmdb_kind, j.tmdb_id, j.title, m.remote_id
		FROM qb_tasks q CROSS JOIN json_each(q.upload_task_ids) f
		JOIN upload_tasks u ON u.id=f.value AND u.status='completed' AND u.remote_id<>'' AND u.sha1<>''
		JOIN execution_steps x ON x.kind='upload_archive' AND x.status='completed'
			AND substr(x.id,-(length(u.remote_id)+1))=':'||u.remote_id
		JOIN transfer_jobs j ON j.id=substr(x.id,length('upload_archive:')+1,length(x.id)-length('upload_archive::')-length(u.remote_id))
			AND x.id='upload_archive:'||j.id||':'||u.remote_id AND j.source='local' AND j.status IN ('completed','cleaned')
		JOIN media_entries m ON m.remote_id=json_extract(cast(x.body AS text),'$.item.media.remote_id')
			AND m.missing_count=0 AND upper(m.sha1)=upper(u.sha1)
		JOIN media_links l ON l.remote_id=m.remote_id
			AND json_extract(cast(l.body AS text),'$.kind')=j.tmdb_kind
			AND json_extract(cast(l.body AS text),'$.tmdb_id')=j.tmdb_id
		WHERE q.hash=? AND `+legacyCMSWhere+`
			AND json_extract(cast(x.body AS text),'$.item.upload_archive.original_id')=u.remote_id
			AND json_extract(cast(x.body AS text),'$.item.link.remote_id')=m.remote_id
			AND coalesce(json_extract(cast(x.body AS text),'$.item.skip'),'')=''
		ORDER BY f.key`, hash)
	var data CMSSyncData
	if err != nil {
		return data, err
	}
	defer rows.Close()
	var total int
	seen := map[string]bool{}
	for rows.Next() {
		var pos int
		var kind, title, id string
		var tmdbID int64
		if err := rows.Scan(&total, &pos, &kind, &tmdbID, &title, &id); err != nil {
			return data, err
		}
		if len(data.RemoteIDs) == 0 {
			data.Kind, data.TMDBID, data.Title = kind, tmdbID, title
		}
		if pos != len(data.RemoteIDs) || seen[id] || (kind != "tv" && kind != "movie") || tmdbID <= 0 || data.Kind != kind || data.TMDBID != tmdbID {
			return data, ErrLegacyCMSBatch
		}
		seen[id] = true
		data.RemoteIDs = append(data.RemoteIDs, id)
	}
	if err := rows.Err(); err != nil {
		return data, err
	}
	if total == 0 || total != len(data.RemoteIDs) {
		return data, ErrLegacyCMSBatch
	}
	return data, nil
}
