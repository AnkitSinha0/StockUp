package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/actions"
	"github.com/AnkitSinha0/stockup/internal/bundlesync"
	"github.com/AnkitSinha0/stockup/internal/config"
	"github.com/AnkitSinha0/stockup/internal/fetch"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/prices"
	"github.com/AnkitSinha0/stockup/internal/pricesync"
	"github.com/AnkitSinha0/stockup/internal/raw"
	"github.com/AnkitSinha0/stockup/internal/security"
	"github.com/AnkitSinha0/stockup/internal/store"
)

// openDB loads config, opens the database and applies pending migrations, so every
// command sees the schema it expects.
func openDB(ctx context.Context, fs *flag.FlagSet, args []string) (*config.Config, *sql.DB, error) {
	path := fs.String("config", "config/config.yaml", "path to config.yaml")
	if err := fs.Parse(args); err != nil {
		return nil, nil, err
	}
	c, err := config.Load(*path)
	if err != nil {
		return nil, nil, err
	}
	db, err := store.Open(ctx, c.Paths.DBFile)
	if err != nil {
		return nil, nil, err
	}
	done, err := store.Migrate(ctx, db)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	for _, m := range done {
		fmt.Printf("applied migration %04d_%s\n", m.Version, m.Name)
	}
	hash, canonical := c.RulesHash()
	if err := store.RecordRules(ctx, db, hash, canonical, time.Now()); err != nil {
		db.Close()
		return nil, nil, err
	}
	return c, db, nil
}

func fetchPrices(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fs := flag.NewFlagSet("fetch prices", flag.ContinueOnError)
	toFlag := fs.String("to", "", "last day to fetch, YYYY-MM-DD (default: today)")
	limit := fs.Int("limit", 0, "download at most N files this run (0 = no limit)")
	c, db, err := openDB(ctx, fs, args)
	if err != nil {
		return err
	}
	defer db.Close()
	lock, err := acquireLock(c.Paths.DataDir, "fetch")
	if err != nil {
		return err
	}
	defer lock.release()
	to := pit.DateOf(time.Now())
	if *toFlag != "" {
		if to, err = pit.ParseDate(*toFlag); err != nil {
			return err
		}
	}

	series := map[string]bool{}
	for _, s := range c.Prices.Series {
		series[s] = true
	}
	renames, err := prices.LoadRenames(ctx, db)
	if err != nil {
		return err
	}
	if len(renames) == 0 {
		fmt.Println("note: NSE's symbol-change list isn't imported (stockup fetch lists); pre-2011 renames won't be joined")
	}
	s := &pricesync.Syncer{
		Cfg: c, DB: db,
		Client: &fetch.Client{HTTP: &http.Client{Timeout: c.Fetch.Timeout}, UserAgent: c.Fetch.UserAgent,
			Referer: c.Fetch.Referer, MinGap: c.Fetch.MinGap, MaxRetries: c.Fetch.MaxRetries},
		Raw: &raw.Store{Dir: c.Paths.RawDir(), DB: db},
		Ing: &prices.Ingester{DB: db, Series: series, Renames: renames, RenameWindowDays: c.Prices.RenameWindowDays},
		Log: func(format string, a ...any) { fmt.Printf(format+"\n", a...) },
	}
	started := time.Now()
	sum, err := s.Run(ctx, to, *limit)
	fmt.Printf("\n%d trading day(s) stored (%d from the raw store), %d holiday(s), %d request(s), %s\n",
		sum.Days, sum.FromCache, sum.Holidays, sum.Requests, time.Since(started).Round(time.Second))
	if sum.StoppedFor != "" {
		fmt.Println("stopped:", sum.StoppedFor)
	}
	return err
}

func fetchBundles(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fs := flag.NewFlagSet("fetch bundles", flag.ContinueOnError)
	limit := fs.Int("limit", 0, "download at most N files this run (0 = no limit)")
	c, db, err := openDB(ctx, fs, args)
	if err != nil {
		return err
	}
	defer db.Close()
	// Same lock as fetch prices: one process talking to NSE at a time.
	lock, err := acquireLock(c.Paths.DataDir, "fetch")
	if err != nil {
		return err
	}
	defer lock.release()
	s := &bundlesync.Syncer{
		Cfg: c, DB: db,
		Client: &fetch.Client{HTTP: &http.Client{Timeout: c.Fetch.Timeout}, UserAgent: c.Fetch.UserAgent,
			Referer: c.Fetch.Referer, MinGap: c.Fetch.MinGap, MaxRetries: c.Fetch.MaxRetries},
		Raw: &raw.Store{Dir: c.Paths.RawDir(), DB: db},
		Log: func(format string, a ...any) { fmt.Printf(format+"\n", a...) },
	}
	started := time.Now()
	sum, err := s.Run(ctx, *limit)
	fmt.Printf("\n%d bundle(s) stored (%d from the raw store), %d trading day(s) without one, %d holding another day's bundle, %d request(s), %s\n",
		sum.Days, sum.FromCache, sum.Missing, sum.WrongDay, sum.Requests, time.Since(started).Round(time.Second))
	if sum.StoppedFor != "" {
		fmt.Println("stopped:", sum.StoppedFor)
	}
	if err != nil {
		return err
	}
	return ingestBundles(ctx, c, db)
}

// bundlesIngest reads downloaded bundles from the raw store into the database (no
// downloads).
func bundlesIngest(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	c, db, err := openDB(ctx, flag.NewFlagSet("bundles ingest", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	defer db.Close()
	return ingestBundles(ctx, c, db)
}

func ingestBundles(ctx context.Context, c *config.Config, db *sql.DB) error {
	series := map[string]bool{}
	for _, s := range c.Prices.Series {
		series[s] = true
	}
	in := &actions.Ingester{DB: db, Series: series, CloseMinute: c.Market.CloseMinute}
	started := time.Now()
	n, unparsed, err := in.Reparse(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		fmt.Printf("re-parsed %d stored notice(s) with the current parser: %d with unparsed text, %s\n", n, unparsed, time.Since(started).Round(time.Second))
	}
	sum, err := in.IngestPending(ctx, &raw.Store{Dir: c.Paths.RawDir(), DB: db},
		func(format string, a ...any) { fmt.Printf(format+"\n", a...) })
	fmt.Printf("ingested %d bundle(s): %d new notice(s) (%d not matched to a stock, %d with unparsed text), %d index row(s), %d ex-date flag(s), %d bad row(s), %d estimated publish time(s), %d empty member file(s), %s\n",
		sum.Bundles, sum.NewNotices, sum.Unresolved, sum.Unparsed, sum.IndexRows, sum.Flags, sum.Bad, sum.Estimated, sum.EmptyMembers, time.Since(started).Round(time.Second))
	return err
}

func pricesStatus(args []string) error {
	ctx := context.Background()
	c, db, err := openDB(ctx, flag.NewFlagSet("prices status", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	defer db.Close()
	var ok, holidays int
	var first, last sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM bhavcopy_days WHERE status = 'ok'),
		(SELECT count(*) FROM bhavcopy_days WHERE status = 'no_file'),
		(SELECT MIN(trade_date) FROM price_files), (SELECT MAX(trade_date) FROM price_files)`).Scan(&ok, &holidays, &first, &last); err != nil {
		return err
	}
	fmt.Printf("price files: %d trading days stored, %d days without a file (holidays/weekends checked)\n", ok, holidays)
	if first.Valid {
		fmt.Printf("  range: %s → %s (configured start %s)\n", first.String, last.String, c.Prices.StartDate)
	}
	var rows, bad, estimated int
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(rows_kept),0), COALESCE(SUM(rows_bad_kept),0), COALESCE(SUM(available_estimated),0) FROM price_files`).
		Scan(&rows, &bad, &estimated); err != nil {
		return err
	}
	fmt.Printf("  price rows: %d, unreadable rows in kept series: %d, files with an estimated publish time: %d\n", rows, bad, estimated)
	r, err := db.QueryContext(ctx, `SELECT kind, count(*) FROM securities GROUP BY kind ORDER BY count(*) DESC`)
	if err != nil {
		return err
	}
	defer r.Close()
	var parts []string
	for r.Next() {
		var k string
		var n int
		if err := r.Scan(&k, &n); err != nil {
			return err
		}
		parts = append(parts, fmt.Sprintf("%s %d", k, n))
	}
	fmt.Printf("securities: %s\n", strings.Join(parts, ", "))
	return r.Err()
}

func pricesShow(args []string) error {
	ctx := context.Background()
	fs := flag.NewFlagSet("prices show", flag.ContinueOnError)
	onFlag := fs.String("on", "", "date the symbol is looked up on (default: newest stored day)")
	n := fs.Int("days", 10, "number of trading days to show")
	// The symbol comes first; flags after it.
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return errors.New("usage: stockup prices show SYMBOL [-on DATE] [-days N]")
	}
	sym, rest := args[0], args[1:]
	_, db, err := openDB(ctx, fs, rest)
	if err != nil {
		return err
	}
	defer db.Close()

	var on pit.Date
	if *onFlag != "" {
		if on, err = pit.ParseDate(*onFlag); err != nil {
			return err
		}
	} else {
		var last sql.NullString
		if err := db.QueryRowContext(ctx, `SELECT MAX(trade_date) FROM price_files`).Scan(&last); err != nil || !last.Valid {
			return errors.New("no prices stored yet; run `stockup fetch prices`")
		}
		on = pit.MustDate(last.String)
	}
	id, err := security.Resolve(ctx, db, security.NSESymbol, sym, on)
	if err != nil {
		return err
	}
	var kind string
	db.QueryRowContext(ctx, `SELECT kind FROM securities WHERE security_id = ?`, int64(id)).Scan(&kind)
	fmt.Printf("%s on %s → security %d (%s)\n", strings.ToUpper(sym), on, id, kind)
	labels, err := db.QueryContext(ctx, `SELECT kind, value, valid_from, COALESCE(valid_to, '') FROM security_identifiers
		WHERE security_id = ? ORDER BY kind, valid_from`, int64(id))
	if err != nil {
		return err
	}
	for labels.Next() {
		var k, v, from, to string
		if err := labels.Scan(&k, &v, &from, &to); err != nil {
			labels.Close()
			return err
		}
		if to == "" {
			to = "now"
		}
		fmt.Printf("  %-10s %-40s %s → %s\n", k, v, from, to)
	}
	labels.Close()

	rows, err := db.QueryContext(ctx, `SELECT trade_date, series, open, high, low, close, volume, turnover, available_at
		FROM prices_daily WHERE security_id = ? AND trade_date <= ? ORDER BY trade_date DESC, raw_file_id DESC LIMIT ?`,
		int64(id), on.String(), *n)
	if err != nil {
		return err
	}
	defer rows.Close()
	fmt.Printf("\n%-10s %-3s %10s %10s %10s %10s %12s %14s  %s\n", "date", "ser", "open", "high", "low", "close", "volume", "turnover ₹cr", "public at")
	for rows.Next() {
		var d, ser string
		var o, h, l, cl, to float64
		var vol, at int64
		if err := rows.Scan(&d, &ser, &o, &h, &l, &cl, &vol, &to, &at); err != nil {
			return err
		}
		fmt.Printf("%-10s %-3s %10.2f %10.2f %10.2f %10.2f %12d %14.2f  %s\n", d, ser, o, h, l, cl, vol, to/1e7, pit.FormatIST(pit.FromUnix(at)))
	}
	return rows.Err()
}
