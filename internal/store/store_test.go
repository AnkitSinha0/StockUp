package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func openTest(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestMigrateIsIdempotent(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	first, err := Migrate(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) == 0 {
		t.Fatal("no migrations applied on a fresh db")
	}
	second, err := Migrate(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 0 {
		t.Fatalf("second run applied %d migrations, want 0", len(second))
	}
}

func fakeMigrations(t *testing.T, files map[string]string) []Migration {
	t.Helper()
	fsys := fstest.MapFS{}
	for name, body := range files {
		fsys["m/"+name] = &fstest.MapFile{Data: []byte(body)}
	}
	ms, err := loadMigrations(fsys, "m")
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

func TestEditedMigrationIsRefused(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	if _, err := migrate(ctx, db, fakeMigrations(t, map[string]string{"0001_a.sql": "CREATE TABLE a(x INTEGER) STRICT;"})); err != nil {
		t.Fatal(err)
	}
	_, err := migrate(ctx, db, fakeMigrations(t, map[string]string{"0001_a.sql": "CREATE TABLE a(x INTEGER, y TEXT) STRICT;"}))
	if err == nil || !strings.Contains(err.Error(), "edited after being applied") {
		t.Fatalf("err = %v", err)
	}
}

func TestNewerDatabaseIsRefused(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	two := fakeMigrations(t, map[string]string{"0001_a.sql": "CREATE TABLE a(x INTEGER) STRICT;", "0002_b.sql": "CREATE TABLE b(x INTEGER) STRICT;"})
	if _, err := migrate(ctx, db, two); err != nil {
		t.Fatal(err)
	}
	_, err := migrate(ctx, db, two[:1])
	if err == nil || !strings.Contains(err.Error(), "newer stockup") {
		t.Fatalf("err = %v", err)
	}
}

func TestBrokenMigrationLeavesNothing(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	bad := fakeMigrations(t, map[string]string{"0001_a.sql": "CREATE TABLE a(x INTEGER) STRICT; CREATE TABLE oops(;"})
	if _, err := migrate(ctx, db, bad); err == nil {
		t.Fatal("broken migration applied")
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'a'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("table a exists after failed migration (n=%d, err=%v)", n, err)
	}
}

func TestVersionGapRefused(t *testing.T) {
	fsys := fstest.MapFS{"m/0002_b.sql": &fstest.MapFile{Data: []byte("SELECT 1;")}}
	if _, err := loadMigrations(fsys, "m"); err == nil || !strings.Contains(err.Error(), "no gaps") {
		t.Fatalf("err = %v", err)
	}
}

func TestRawFilesAreImmutable(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	if _, err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	_, err := db.Exec(`INSERT INTO raw_files(source, logical_key, version, rel_path, sha256, size_bytes, fetched_at)
		VALUES ('nse_bhavcopy', '2026-11-27', 1, 'x', ?, 10, 1)`, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`UPDATE raw_files SET size_bytes = 11`, `DELETE FROM raw_files`} {
		if _, err := db.Exec(q); err == nil || !strings.Contains(err.Error(), "immutable") {
			t.Errorf("%s: err = %v", q, err)
		}
	}
}

func TestStrictAndDateChecks(t *testing.T) {
	db := openTest(t)
	if _, err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO securities(security_id, created_at) VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}
	bad := []string{
		`INSERT INTO security_identifiers(security_id, kind, value, valid_from, created_at) VALUES (1, 'nse_symbol', 'X', '27-11-2026', 1)`, // not YYYY-MM-DD
		`INSERT INTO security_identifiers(security_id, kind, value, valid_from, created_at) VALUES (1, 'nse_symbol', 'X', '2026-02-30', 1)`, // impossible day
		`INSERT INTO security_identifiers(security_id, kind, value, valid_from, created_at) VALUES (1, 'ticker', 'X', '2026-01-01', 1)`,     // unknown kind
		`INSERT INTO security_identifiers(security_id, kind, value, valid_from, valid_to, created_at) VALUES (1, 'nse_symbol', 'X', '2026-01-01', '2025-01-01', 1)`,
		`INSERT INTO security_identifiers(security_id, kind, value, valid_from, created_at) VALUES (99, 'nse_symbol', 'X', '2026-01-01', 1)`, // no such security
		`INSERT INTO securities(security_id, created_at) VALUES (2, 'yesterday')`,                                                            // STRICT
	}
	for _, q := range bad {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("accepted: %s", q)
		}
	}
}

func TestRecordRules(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	if _, err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	h := strings.Repeat("b", 64)
	now := time.Unix(1_700_000_000, 0)
	if err := RecordRules(ctx, db, h, []byte(`{"a":1}`), now); err != nil {
		t.Fatal(err)
	}
	if err := RecordRules(ctx, db, h, []byte(`{"a":1}`), now); err != nil {
		t.Fatalf("re-recording same rules: %v", err)
	}
	if err := RecordRules(ctx, db, h, []byte(`{"a":2}`), now); err == nil {
		t.Fatal("same hash with different text accepted")
	}
}
