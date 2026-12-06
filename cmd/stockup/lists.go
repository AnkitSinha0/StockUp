package main

import (
	"bytes"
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

	"github.com/AnkitSinha0/stockup/internal/fetch"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/raw"
	"github.com/AnkitSinha0/stockup/internal/rebuild"
	"github.com/AnkitSinha0/stockup/internal/reflist"
	"github.com/AnkitSinha0/stockup/internal/store"
)

// rebuildPrices replays the raw store into a new database file (see package rebuild).
func rebuildPrices(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fs := flag.NewFlagSet("rebuild prices", flag.ContinueOnError)
	out := fs.String("out", "", "path of the new database file (must not exist)")
	c, db, err := openDB(ctx, fs, args)
	if err != nil {
		return err
	}
	if *out == "" {
		db.Close()
		return errors.New("usage: stockup rebuild prices -out NEW.db")
	}
	var last sql.NullString
	err = db.QueryRowContext(ctx, `SELECT MAX(trade_date) FROM price_files`).Scan(&last)
	db.Close()
	if err != nil || !last.Valid {
		return errors.New("nothing to rebuild: no price files ingested")
	}
	// Nothing may download or ingest into the old database meanwhile.
	lock, err := acquireLock(c.Paths.DataDir, "fetch")
	if err != nil {
		return err
	}
	defer lock.release()
	started := time.Now()
	sum, err := rebuild.Prices(ctx, c, c.Paths.DBFile, *out, pit.MustDate(last.String),
		func(format string, a ...any) { fmt.Printf(format+"\n", a...) })
	fmt.Printf("\nrebuilt %d trading day(s) from the raw store, %d request(s), %s → %s\n",
		sum.Days, sum.Requests, time.Since(started).Round(time.Second), *out)
	if sum.StoppedFor != "" {
		fmt.Println("stopped:", sum.StoppedFor)
	}
	if err != nil {
		return err
	}
	// Bundle contents link to securities, whose ids the rebuild changed: ingest again.
	ndb, err := store.Open(ctx, *out)
	if err != nil {
		return err
	}
	defer ndb.Close()
	if err := ingestBundles(ctx, c, ndb); err != nil {
		return err
	}
	// Results filings link to securities too.
	return ingestFilings(ctx, c, ndb)
}

// fetchLists downloads NSE's four reference lists, keeps each new version in the raw
// store, and imports the newest saved version of each. With -offline it only imports
// what is already saved.
func fetchLists(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fs := flag.NewFlagSet("fetch lists", flag.ContinueOnError)
	offline := fs.Bool("offline", false, "don't download; import the saved copies")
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
	rs := &raw.Store{Dir: c.Paths.RawDir(), DB: db}
	client := &fetch.Client{HTTP: &http.Client{Timeout: c.Fetch.Timeout}, UserAgent: c.Fetch.UserAgent,
		Referer: c.Fetch.Referer, MinGap: c.Fetch.MinGap, MaxRetries: c.Fetch.MaxRetries}

	for _, n := range reflist.All {
		if !*offline {
			url := strings.ReplaceAll(c.Fetch.ListURL, "{NAME}", string(n))
			body, err := client.Get(ctx, url)
			if errors.Is(err, fetch.ErrBlocked) {
				return fmt.Errorf("NSE answered 403 for %s (blocked); nothing more fetched", n)
			}
			if err != nil {
				return fmt.Errorf("%s: %w", n, err)
			}
			if bytes.HasPrefix(bytes.TrimSpace(body), []byte("<")) {
				return fmt.Errorf("NSE sent a web page instead of %s (usually a block); nothing stored", n)
			}
			if _, err := rs.Save(ctx, reflist.Source, string(n), url, ".csv", body); err != nil {
				return err
			}
		}
		f, body, ok, err := rs.Latest(ctx, reflist.Source, string(n))
		if err != nil {
			return err
		}
		if !ok {
			fmt.Printf("%-17s not saved yet (run without -offline)\n", n)
			continue
		}
		res, err := reflist.Import(ctx, db, n, f.ID, body)
		if err != nil {
			return fmt.Errorf("%s (%s): %w", n, f.RelPath, err)
		}
		fmt.Printf("%-17s v%d: %d rows, %d duplicate(s), %d unreadable\n", n, f.Version, res.Rows, res.Duplicates, len(res.Bad))
		for _, b := range res.Bad {
			fmt.Printf("  line %d: %s\n", b.Line, b.Reason)
		}
	}
	return nil
}
