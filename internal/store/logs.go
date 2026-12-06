package store

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var secretLogRE = regexp.MustCompile(`(?i)(cookie|authorization|callback_access_token|access_token|access_key|token|secret|password|api[_-]?key|sig|jellyfin_sig|sign|receive_code|share_code)\s*[:=]\s*(?:Bearer\s+)?[^\r\n&,;]+`)
var queryLogRE = regexp.MustCompile(`https?://[^\s?]+\?[^\s]+`)
var credentialLogRE = regexp.MustCompile(`(?i)(https?|socks5h?)://[^/@\s]+:[^/@\s]+@`)

func Redact(message string) string {
	message = credentialLogRE.ReplaceAllString(message, "$1://[redacted]@")
	message = queryLogRE.ReplaceAllString(message, "[signed-url]")
	message = secretLogRE.ReplaceAllString(message, "$1=[redacted]")
	if len(message) > 8192 {
		cut := 8192
		for cut > 0 && !utf8.RuneStart(message[cut]) {
			cut--
		}
		message = message[:cut]
	}
	return message
}

func escapeLike(value string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(value)
}

type LogFilter struct {
	Category  string
	Level     string
	Search    string
	HideNoise bool
	Limit     int
	Offset    int
}

func (s *Store) QueryLogs(ctx context.Context, f LogFilter) ([]AuditEvent, int, error) {
	if f.Limit < 1 {
		f.Limit = 100
	} else if f.Limit > 500 {
		f.Limit = 500
	}
	return s.queryLogsWithCap(ctx, f)
}

func (s *Store) ExportLogs(ctx context.Context, f LogFilter) ([]AuditEvent, int, error) {
	if f.Limit < 1 {
		f.Limit = 5000
	} else if f.Limit > 5000 {
		f.Limit = 5000
	}
	return s.queryLogsWithCap(ctx, f)
}

func (s *Store) queryLogsWithCap(ctx context.Context, f LogFilter) ([]AuditEvent, int, error) {
	if f.Offset < 0 {
		f.Offset = 0
	}
	where := " WHERE 1=1"
	args := []any{}
	if f.Category != "" {
		where += " AND category=?"
		args = append(args, f.Category)
	}
	if f.Level != "" {
		where += " AND level=?"
		args = append(args, f.Level)
	}
	if f.Search != "" {
		where += ` AND message LIKE ? ESCAPE '\'`
		args = append(args, "%"+escapeLike(f.Search)+"%")
	}
	if f.HideNoise {
		where += ` AND NOT (category='runtime' AND level IN ('info','debug') AND (message LIKE 'gateway request %' OR message LIKE 'media delivery %'))`
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_events`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := s.db.QueryContext(ctx, `SELECT id,category,level,message,created_at FROM audit_events`+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []AuditEvent{}
	for rows.Next() {
		var e AuditEvent
		if err := rows.Scan(&e.ID, &e.Category, &e.Level, &e.Message, &e.CreatedAt); err != nil {
			return nil, 0, err
		}
		e.Message = Redact(e.Message)
		items = append(items, e)
	}
	return items, total, rows.Err()
}

// RecentLogs returns the latest N audit events without running a full-table COUNT(*).
func (s *Store) RecentLogs(ctx context.Context, hideNoise bool, limit int) ([]AuditEvent, error) {
	if limit <= 0 || limit > 50 {
		limit = 6
	}
	where := ""
	if hideNoise {
		where = ` WHERE NOT (category='runtime' AND level IN ('info','debug') AND (message LIKE 'gateway request %' OR message LIKE 'media delivery %'))`
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,category,level,message,created_at FROM audit_events`+where+` ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []AuditEvent{}
	for rows.Next() {
		var e AuditEvent
		if err := rows.Scan(&e.ID, &e.Category, &e.Level, &e.Message, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Message = Redact(e.Message)
		items = append(items, e)
	}
	return items, rows.Err()
}

type LogConfig struct {
	Days       int    `json:"days"`
	MaxEntries int    `json:"max_entries"`
	Level      string `json:"level"`
	MaxBytes   int    `json:"max_bytes"`
}

func DefaultLogConfig() LogConfig { return LogConfig{30, 50000, "info", 50 << 20} }
func (c LogConfig) Validate() error {
	if c.MaxBytes != 0 && (c.MaxBytes < 1<<20 || c.MaxBytes > 1<<30) {
		return fmt.Errorf("日志字节上限须为1MB至1GB")
	}
	if c.Days < 1 || c.Days > 365 || c.MaxEntries < 100 || c.MaxEntries > 500000 {
		return fmt.Errorf("日志保留天数须为1至365，总条数须为100至500000")
	}
	if !strings.Contains("|debug|info|warning|error|", "|"+c.Level+"|") {
		return fmt.Errorf("日志级别无效")
	}
	return nil
}
func (s *Store) cachedLogConfig(ctx context.Context) LogConfig {
	s.logCfgMu.RLock()
	if s.logCfgValid {
		c := s.logCfg
		s.logCfgMu.RUnlock()
		return c
	}
	s.logCfgMu.RUnlock()

	c := DefaultLogConfig()
	_ = s.GetSetting(ctx, "logging", &c)
	if c.Validate() != nil {
		c = DefaultLogConfig()
	}
	if c.MaxBytes == 0 {
		c.MaxBytes = 50 << 20
	}
	s.logCfgMu.Lock()
	s.logCfg = c
	s.logCfgValid = true
	s.logCfgMu.Unlock()
	return c
}

func (s *Store) Log(ctx context.Context, category, level, message string) {
	c := s.cachedLogConfig(ctx)
	levels := map[string]int{"debug": 0, "info": 1, "warning": 2, "error": 3}
	if category == "runtime" && levels[level] < levels[c.Level] {
		return
	}
	now := time.Now().UTC()
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_events(category,level,message,created_at) VALUES(?,?,?,?)`, category, level, Redact(message), now)
	cutoff := now.Add(-time.Duration(c.Days) * 24 * time.Hour)
	_, _ = s.db.ExecContext(ctx, `DELETE FROM audit_events WHERE created_at<?`, cutoff)
	var minKeepID int64
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM audit_events ORDER BY id DESC LIMIT 1 OFFSET ?`, c.MaxEntries-1).Scan(&minKeepID); err == nil {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM audit_events WHERE id<?`, minKeepID)
	}
	var totalBytes int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(length(CAST(message AS BLOB))+128),0) FROM audit_events`).Scan(&totalBytes); err == nil && totalBytes > int64(c.MaxBytes) {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM audit_events WHERE id IN (SELECT id FROM (SELECT id,SUM(length(CAST(message AS BLOB))+128) OVER (ORDER BY id DESC) AS bytes FROM audit_events) WHERE bytes>?)`, c.MaxBytes)
	}
}
func (s *Store) migrateLogs() error {
	rows, err := s.db.Query(`PRAGMA table_info(audit_events)`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var def sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &def, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == "level" {
			found = true
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if !found {
		if _, err = s.db.Exec(`ALTER TABLE audit_events ADD COLUMN level TEXT NOT NULL DEFAULT 'info'`); err != nil {
			return err
		}
	}
	_, err = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_audit_events_created_at ON audit_events(created_at)`)
	return err
}
