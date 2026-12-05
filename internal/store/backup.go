package store

import (
	"context"
	"fmt"
	"os"
)

// VacuumInto writes a consistent, hot SQLite snapshot of the database (safe in
// WAL mode) to dstPath. dstPath must not already exist.
func (s *Store) VacuumInto(ctx context.Context, dstPath string) error {
	_ = os.Remove(dstPath)
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, dstPath); err != nil {
		return fmt.Errorf("sqlite snapshot: %w", err)
	}
	return os.Chmod(dstPath, 0o600)
}
