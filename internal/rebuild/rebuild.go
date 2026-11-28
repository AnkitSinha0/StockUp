// Package rebuild recreates the price tables in a new database from the raw store
// alone, without downloading anything. It proves the project rule "everything except
// data/raw can be rebuilt", and it is how a change to the identity rules (such as NSE's
// symbol-change list, Phase 2) reaches the past: the old database is left untouched,
// the new one is checked, and then the files are swapped by hand.
//
// What is copied from the old database: the raw-file registry (same ids, so every file
// is found again), days already known to have no price file (holidays and checked
// weekends, which have nothing in the raw store), the downloaded-bundle calendar, the
// imported reference lists and the rules snapshots. Everything else (securities,
// labels, prices) is rebuilt by replaying the saved price files in date order.
package rebuild

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/AnkitSinha0/stockup/internal/config"
	"github.com/AnkitSinha0/stockup/internal/fetch"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/prices"
	"github.com/AnkitSinha0/stockup/internal/pricesync"
	"github.com/AnkitSinha0/stockup/internal/raw"
	"github.com/AnkitSinha0/stockup/internal/store"
)

// ErrOffline is returned by the rebuild's HTTP client: a rebuild never downloads.
var ErrOffline = errors.New("rebuild is offline: a file it needed is not in the raw store")

// Tables copied as they are, in an order that satisfies foreign keys.
var copied = []string{"rules_snapshots", "raw_files", "bundle_days", "symbol_changes", "name_changes", "delistings", "listed_equities"}

// Prices builds a new database at newPath (which must not exist) from oldPath's raw
// store, through day `to`.
func Prices(ctx context.Context, cfg *config.Config, oldPath, newPath string, to pit.Date, log func(string, ...any)) (pricesync.Summary, error) {
	var sum pricesync.Summary
	if _, err := os.Stat(newPath); err == nil {
		return sum, fmt.Errorf("%s already exists; pick a new path", newPath)
	}
	db, err := store.Open(ctx, newPath)
	if err != nil {
		return sum, err
	}
	defer db.Close()
	if _, err := store.Migrate(ctx, db); err != nil {
		return sum, err
	}
	if err := copyFrom(ctx, db, oldPath); err != nil {
		return sum, err
	}

	series := map[string]bool{}
	for _, s := range cfg.Prices.Series {
		series[s] = true
	}
	renames, err := prices.LoadRenames(ctx, db)
	if err != nil {
		return sum, err
	}
	offline := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return nil, ErrOffline })}
	s := &pricesync.Syncer{
		Cfg: cfg, DB: db,
		Client: &fetch.Client{HTTP: offline, MinGap: 0, MaxRetries: 0},
		Raw:    &raw.Store{Dir: cfg.Paths.RawDir(), DB: db},
		Ing:    &prices.Ingester{DB: db, Series: series, Renames: renames, RenameWindowDays: cfg.Prices.RenameWindowDays},
		Log:    log,
	}
	return s.Run(ctx, to, 0)
}

func copyFrom(ctx context.Context, db *sql.DB, oldPath string) error {
	if strings.ContainsAny(oldPath, "'") {
		return fmt.Errorf("old database path %q contains a quote", oldPath)
	}
	// One connection (store.Open sets MaxOpenConns 1), so ATTACH stays in effect.
	// The old database is only read.
	if _, err := db.ExecContext(ctx, `ATTACH DATABASE '`+oldPath+`' AS old`); err != nil {
		return fmt.Errorf("open old database: %w", err)
	}
	defer db.ExecContext(ctx, `DETACH DATABASE old`)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range copied {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO main.%s SELECT * FROM old.%s`, t, t)); err != nil {
			return fmt.Errorf("copy %s: %w", t, err)
		}
	}
	// Days with no price file: nothing in the raw store to replay, so keep the answer.
	if _, err := tx.ExecContext(ctx, `INSERT INTO main.bhavcopy_days SELECT * FROM old.bhavcopy_days WHERE status = 'no_file'`); err != nil {
		return fmt.Errorf("copy holidays: %w", err)
	}
	return tx.Commit()
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
