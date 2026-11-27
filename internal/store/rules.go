package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// RecordRules stores a rules snapshot if it is new. Re-recording the same hash is a
// no-op; the same hash with different canonical text means the hash function or the
// canonical form changed without bumping rules_format, which must never pass silently.
func RecordRules(ctx context.Context, db *sql.DB, hash string, canonical []byte, now time.Time) error {
	var existing string
	err := db.QueryRowContext(ctx, `SELECT canonical FROM rules_snapshots WHERE hash = ?`, hash).Scan(&existing)
	switch {
	case err == sql.ErrNoRows:
		_, err = db.ExecContext(ctx,
			`INSERT INTO rules_snapshots(hash, canonical, first_seen_at) VALUES (?, ?, ?)`,
			hash, string(canonical), now.Unix())
		return err
	case err != nil:
		return err
	case existing != string(canonical):
		return fmt.Errorf("rules hash %s… already stored with different canonical text", hash[:12])
	}
	return nil
}
