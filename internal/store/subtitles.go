package store

import (
	"context"
	"encoding/json"
	"time"
)

// A row is the last scan of one 115 video. File ownership is recorded separately
// in generated_assets, so scanning an existing subtitle never takes ownership.
type SubtitleTrack struct {
	SourceID string `json:"source_id"`
	Source   string `json:"source"`
	SHA1     string `json:"sha1,omitempty"`
	File     string `json:"file,omitempty"`
	Hash     string `json:"hash,omitempty"`
	Bytes    int64  `json:"bytes,omitempty"`
	Label    string `json:"label,omitempty"`
	Language string `json:"language,omitempty"`
	Encoding string `json:"encoding,omitempty"`
	State    string `json:"state"`
	Reason   string `json:"reason,omitempty"`
}

type SubtitleRecord struct {
	RemoteID  string          `json:"remote_id"`
	VideoSHA1 string          `json:"video_sha1,omitempty"`
	Output    string          `json:"output"`
	Status    string          `json:"status"`
	Reason    string          `json:"reason,omitempty"`
	Tracks    []SubtitleTrack `json:"tracks"`
	UpdatedAt time.Time       `json:"updated_at"`
}

func (s *Store) SaveSubtitleRecord(ctx context.Context, r SubtitleRecord) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO subtitle_sync(remote_id,body) VALUES(?,?) ON CONFLICT(remote_id) DO UPDATE SET body=excluded.body`, r.RemoteID, data)
	return err
}

func (s *Store) SubtitleRecords(ctx context.Context) (map[string]SubtitleRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.body FROM subtitle_sync s JOIN media_links l ON l.remote_id=s.remote_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := map[string]SubtitleRecord{}
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var record SubtitleRecord
		if err := json.Unmarshal(data, &record); err != nil {
			return nil, err
		}
		records[record.RemoteID] = record
	}
	return records, rows.Err()
}
