// Package store opens stockUp's SQLite database and applies schema migrations.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // pure-Go SQLite driver (no gcc on this machine); registers "sqlite"
)

// Open opens (creating if needed) the database file and proves its settings took effect.
//
// SQLite settings are per connection, so they go in the DSN; a PRAGMA run once would
// only reach one pooled connection.
//   - foreign_keys(1): SQLite ignores REFERENCES unless this is on.
//   - busy_timeout(5000): wait up to 5 s for a lock instead of failing at once.
//   - journal_mode(WAL): readers and the writer don't block each other.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create db folder: %w", err)
	}
	dsn := path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// One writer at a time is SQLite's model; a single-user CLI loses nothing with one
	// connection and never sees "database is locked".
	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect sqlite %s: %w", path, err)
	}
	var fk int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite foreign keys not enabled (got %d, err %v)", fk, err)
	}
	return db, nil
}
