package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

type Quality struct {
	Resolution int    `json:"resolution"`
	FPS        string `json:"fps,omitempty"`
	HDR        string `json:"hdr,omitempty"`
	Codec      string `json:"codec,omitempty"`
	Audio      string `json:"audio,omitempty"`
}

// WatchedState summarizes Jellyfin playback completion status for one TMDB movie or TV series
// so subscription wash/upgrade policies can skip already-watched items.
type WatchedState struct {
	Configured  bool
	Reachable   bool
	MoviePlayed bool
	Episodes    map[int]map[int]bool // season -> episode -> played
}

func (w WatchedState) IsEpisodePlayed(season, ep int) bool {
	return w.Episodes != nil && w.Episodes[season] != nil && w.Episodes[season][ep]
}

// Links survive missing sources and explicit deletion. STRM IDs never change on rematch.
type MediaLink struct {
	RemoteID       string    `json:"remote_id"`
	InboxID        string    `json:"inbox_id,omitempty"`
	SourcePath     string    `json:"source_path"`
	OutputPath     string    `json:"output_path"`
	TitlePath      string    `json:"title_path,omitempty"`
	Copies         []string  `json:"copies,omitempty"`
	Mode           string    `json:"mode"`
	Kind           string    `json:"kind"`
	TMDBID         int64     `json:"tmdb_id"`
	Season         int       `json:"season"`
	Episode        int       `json:"episode"`
	EpisodeEnd     int       `json:"episode_end"`
	Part           string    `json:"part,omitempty"`
	VersionGroup   string    `json:"version_group"`
	Quality        Quality   `json:"quality"`
	IngestedAt     time.Time `json:"ingested_at"`
	Manual         bool      `json:"manual"`
	Unavailable    bool      `json:"unavailable"`
	Deleted        string    `json:"deleted,omitempty"`
	Suppressed     string    `json:"suppressed,omitempty"`
	PreviousOutput string    `json:"previous_output,omitempty"`
}

type Execution struct {
	ID        string          `json:"id"`
	Kind      string          `json:"kind"`
	Status    string          `json:"status"`
	Body      json.RawMessage `json:"body"`
	Error     string          `json:"error,omitempty"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type DeletionReview struct {
	ID        string    `json:"id"`
	RemoteID  string    `json:"remote_id"`
	Reason    string    `json:"reason"`
	Status    string    `json:"status"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Store) MediaLink(ctx context.Context, id string) (*MediaLink, error) {
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT body FROM media_links WHERE remote_id=?`, id).Scan(&raw); err != nil {
		return nil, err
	}
	var link MediaLink
	err := json.Unmarshal(raw, &link)
	return &link, err
}

func (s *Store) PutLink(ctx context.Context, link MediaLink) error {
	raw, err := json.Marshal(link)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO media_links(remote_id,body) VALUES(?,?) ON CONFLICT(remote_id) DO UPDATE SET body=excluded.body`, link.RemoteID, raw)
	return err
}

func (s *Store) DeleteLink(ctx context.Context, remoteID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM media_links WHERE remote_id=?`, remoteID)
	return err
}

func (s *Store) ListLinks(ctx context.Context) ([]MediaLink, error) {
	return s.listLinks(ctx, `SELECT body FROM media_links ORDER BY remote_id`)
}

// ListRSSLinks excludes unrelated titles and retired versions before decoding
// the full link bodies. A title may have several subscriptions.
func (s *Store) ListRSSLinks(ctx context.Context) ([]MediaLink, error) {
	return s.listLinks(ctx, `SELECT body FROM media_links
		WHERE COALESCE(json_extract(CAST(body AS TEXT),'$.deleted'),'')=''
		  AND COALESCE(json_extract(CAST(body AS TEXT),'$.suppressed'),'')=''
		  AND COALESCE(json_extract(CAST(body AS TEXT),'$.unavailable'),0)=0
		  AND (json_extract(CAST(body AS TEXT),'$.kind'), json_extract(CAST(body AS TEXT),'$.tmdb_id'))
		      IN (SELECT tmdb_kind,tmdb_id FROM rss_subscriptions WHERE tmdb_id>0)
		ORDER BY remote_id`)
}

func (s *Store) listLinks(ctx context.Context, query string) ([]MediaLink, error) {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []MediaLink{}
	for rows.Next() {
		var raw []byte
		var l MediaLink
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &l); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

// ListLinksByTMDB narrows media_links scanning in SQLite before JSON unmarshaling,
// avoiding full-table JSON decoding on hot single-work lookups (e.g. Discover detail).
func (s *Store) ListLinksByTMDB(ctx context.Context, kind string, tmdbID int64) ([]MediaLink, error) {
	if tmdbID <= 0 {
		return nil, nil
	}
	pattern := `%"tmdb_id":` + strconv.FormatInt(tmdbID, 10) + `%`
	rows, err := s.db.QueryContext(ctx, `SELECT body FROM media_links WHERE CAST(body AS TEXT) LIKE ? ORDER BY remote_id`, pattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []MediaLink{}
	for rows.Next() {
		var raw []byte
		var l MediaLink
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &l); err != nil {
			return nil, err
		}
		if l.TMDBID != tmdbID || (kind != "" && l.Kind != kind) {
			continue
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

func (s *Store) PutExecution(ctx context.Context, e Execution) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO execution_steps(id,kind,status,body,error,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET status=excluded.status,body=excluded.body,error=excluded.error,updated_at=excluded.updated_at`, e.ID, e.Kind, e.Status, []byte(e.Body), e.Error, time.Now().UTC())
	return err
}

func (s *Store) Execution(ctx context.Context, id string) (*Execution, error) {
	var e Execution
	err := s.db.QueryRowContext(ctx, `SELECT id,kind,status,body,error,updated_at FROM execution_steps WHERE id=?`, id).Scan(&e.ID, &e.Kind, &e.Status, &e.Body, &e.Error, &e.UpdatedAt)
	return &e, err
}

func (s *Store) Executions(ctx context.Context) ([]Execution, error) {
	return s.listExecutions(ctx, `SELECT id,kind,status,body,error,updated_at FROM execution_steps ORDER BY CASE WHEN status='completed' THEN 1 ELSE 0 END, updated_at DESC LIMIT 500`)
}
func (s *Store) FailedExecutions(ctx context.Context, limit int) ([]Execution, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.listExecutions(ctx, `SELECT id,kind,status,body,error,updated_at FROM execution_steps WHERE status!='completed' AND error!='' ORDER BY updated_at DESC LIMIT ?`, limit)
}
func (s *Store) DeleteExecution(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM execution_steps WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ClearFailedExecutions removes failed/attention execution steps (either specific IDs or all failed steps).
func (s *Store) ClearFailedExecutions(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		res, err := s.db.ExecContext(ctx, `DELETE FROM execution_steps WHERE status!='completed' AND error!=''`)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		return n, nil
	}
	var total int64
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		res, err := s.db.ExecContext(ctx, `DELETE FROM execution_steps WHERE id=?`, id)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}
func (s *Store) RecoverableExecutions(ctx context.Context) ([]Execution, error) {
	return s.listExecutions(ctx, `SELECT id,kind,status,body,error,updated_at FROM execution_steps WHERE status!='completed' AND error='' ORDER BY updated_at`)
}
func (s *Store) listExecutions(ctx context.Context, query string, args ...any) ([]Execution, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Execution{}
	for rows.Next() {
		var e Execution
		if err := rows.Scan(&e.ID, &e.Kind, &e.Status, &e.Body, &e.Error, &e.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	return items, rows.Err()
}

func (s *Store) QueueReview(ctx context.Context, id, remoteID, reason string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO deletion_reviews(id,remote_id,reason,status,updated_at) VALUES(?,?,?,'pending',?) ON CONFLICT(id) DO UPDATE SET reason=excluded.reason,status=CASE WHEN deletion_reviews.status IN ('resolved','restored') THEN 'pending' ELSE deletion_reviews.status END,updated_at=excluded.updated_at`, id, remoteID, reason, time.Now().UTC())
	return err
}

func (s *Store) Reviews(ctx context.Context) ([]DeletionReview, error) {
	return s.reviewRows(ctx, false, 500, 0)
}

func (s *Store) reviewRows(ctx context.Context, pending bool, limit, offset int) ([]DeletionReview, error) {
	query := "SELECT id,remote_id,reason,status,updated_at FROM deletion_reviews"
	if pending {
		query += " WHERE status='pending'"
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY updated_at DESC, id DESC LIMIT ? OFFSET ?", limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []DeletionReview{}
	for rows.Next() {
		var i DeletionReview
		if err := rows.Scan(&i.ID, &i.RemoteID, &i.Reason, &i.Status, &i.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	return items, rows.Err()
}

func (s *Store) ResolveReview(ctx context.Context, id, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE deletion_reviews SET status=?,updated_at=? WHERE id=?`, status, time.Now().UTC(), id)
	return err
}

func (s *Store) ResolveReviewStrict(ctx context.Context, id, status string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE deletion_reviews SET status=?,updated_at=? WHERE id=?`, status, time.Now().UTC(), id)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

type Asset struct {
	Path   string   `json:"path"`
	Hash   string   `json:"hash"`
	Owners []string `json:"owners"`
}

func ContentHash(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }
func (s *Store) Asset(ctx context.Context, path string) (*Asset, error) {
	a := &Asset{Path: path}
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT hash,owners FROM generated_assets WHERE path=?`, path).Scan(&a.Hash, &raw); err != nil {
		return nil, err
	}
	err := json.Unmarshal(raw, &a.Owners)
	return a, err
}
func (s *Store) PutAsset(ctx context.Context, a Asset) error {
	raw, err := json.Marshal(a.Owners)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO generated_assets(path,hash,owners) VALUES(?,?,?) ON CONFLICT(path) DO UPDATE SET hash=excluded.hash,owners=excluded.owners`, a.Path, a.Hash, raw)
	return err
}
func (s *Store) Assets(ctx context.Context) ([]Asset, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path,hash,owners FROM generated_assets`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Asset{}
	for rows.Next() {
		var a Asset
		var raw []byte
		if err := rows.Scan(&a.Path, &a.Hash, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &a.Owners); err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}
func (s *Store) RemoveAsset(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM generated_assets WHERE path=?`, path)
	return err
}
