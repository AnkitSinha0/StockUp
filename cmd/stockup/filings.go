package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/config"
	"github.com/AnkitSinha0/stockup/internal/fetch"
	"github.com/AnkitSinha0/stockup/internal/filingsync"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/raw"
)

// fetchFilings downloads NSE's monthly results lists, then every XBRL file they point at.
func fetchFilings(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fs := flag.NewFlagSet("fetch filings", flag.ContinueOnError)
	limit := fs.Int("limit", 0, "send at most N requests for documents this run (0 = no limit)")
	listsOnly := fs.Bool("lists-only", false, "fetch the monthly lists only, no documents")
	budget := fs.Duration("for", 0, "stop after this long, e.g. 7h (0 = until done)")
	symbols := fs.String("symbols", "", "only download documents for these symbols, comma-separated")
	c, db, err := openDB(ctx, fs, args)
	if err != nil {
		return err
	}
	defer db.Close()
	lock, err := acquireLock(c.Paths.DataDir, "fetch") // one process talking to NSE at a time
	if err != nil {
		return err
	}
	defer lock.release()
	if *budget > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *budget)
		defer cancel()
	}
	s := filingSyncer(c, db, true)
	if *symbols != "" {
		s.Symbols = strings.Split(*symbols, ",")
	}
	started := time.Now()
	var sum filingsync.Summary
	// A list that can't be read is reported (and fails the run's exit code), but doesn't
	// hold up the documents the other lists already point at.
	listErr := s.Lists(ctx, 0, &sum)
	if listErr != nil {
		fmt.Println("list error (documents continue):", listErr)
	}
	if sum.StoppedFor == "" && !*listsOnly {
		err = s.Docs(ctx, *limit, &sum)
	}
	if err == nil {
		err = listErr
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) && sum.StoppedFor == "interrupted" {
		sum.StoppedFor = fmt.Sprintf("time budget of %s used up; run again to continue", *budget)
	}
	fmt.Printf("\n%d list(s) fetched (%d rows), %d XBRL file(s) stored, %d not in NSE's archive, %d refused, %d parsed (%d failed), %d request(s), %s\n",
		sum.ListsFetched, sum.ListRows, sum.Docs, sum.DocsNotFound, sum.BadDoc, sum.Parsed, sum.ParseFailed, sum.Requests,
		time.Since(started).Round(time.Second))
	if sum.StoppedFor != "" {
		fmt.Println("stopped:", sum.StoppedFor)
	}
	return err
}

// filingsIngest rebuilds the filings tables from the raw store (no downloads).
func filingsIngest(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	c, db, err := openDB(ctx, flag.NewFlagSet("filings ingest", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	defer db.Close()
	lock, err := acquireLock(c.Paths.DataDir, "fetch")
	if err != nil {
		return err
	}
	defer lock.release()
	return ingestFilings(ctx, c, db)
}

func ingestFilings(ctx context.Context, c *config.Config, db *sql.DB) error {
	s := filingSyncer(c, db, false)
	started := time.Now()
	var sum filingsync.Summary
	err := s.Ingest(ctx, &sum)
	fmt.Printf("filings: %d list row(s) read, %d file(s) parsed (%d failed), %s\n",
		sum.ListRows, sum.Parsed, sum.ParseFailed, time.Since(started).Round(time.Second))
	if sum.StoppedFor != "" {
		fmt.Println("stopped:", sum.StoppedFor)
	}
	return err
}

func filingSyncer(c *config.Config, db *sql.DB, online bool) *filingsync.Syncer {
	s := &filingsync.Syncer{Cfg: c, DB: db, Raw: &raw.Store{Dir: c.Paths.RawDir(), DB: db},
		Log: func(format string, a ...any) { fmt.Printf(format+"\n", a...) }}
	if online {
		jar, _ := cookiejar.New(nil) // NSE's APIs expect the cookies its home page sets
		s.Client = &fetch.Client{HTTP: &http.Client{Timeout: c.Fetch.Timeout, Jar: jar}, UserAgent: c.Fetch.UserAgent,
			Referer: c.Filings.Referer, MinGap: c.Fetch.MinGap, MaxRetries: c.Fetch.MaxRetries}
	}
	return s
}

// filingsStatus summarises what's stored.
func filingsStatus(args []string) error {
	ctx := context.Background()
	_, db, err := openDB(ctx, flag.NewFlagSet("filings status", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	defer db.Close()
	q := func(label, query string) {
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			fmt.Printf("%s: %v\n", label, err)
			return
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		fmt.Println(label)
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			rows.Scan(ptrs...)
			parts := make([]string, len(vals))
			for i, v := range vals {
				parts[i] = fmt.Sprintf("%s=%v", cols[i], v)
			}
			fmt.Println("  " + strings.Join(parts, "  "))
		}
	}
	q("lists:", `SELECT api, list_period, COUNT(*) AS months, SUM(complete) AS complete, MIN(month) AS first, MAX(month) AS last, SUM(rows) AS rows
		FROM result_lists GROUP BY api, list_period ORDER BY api, list_period`)
	q("filings:", `SELECT COUNT(*) AS rows, SUM(has_result) AS with_results, SUM(xbrl_name IS NOT NULL AND has_result = 1) AS with_xbrl,
		COUNT(DISTINCT CASE WHEN has_result = 1 THEN xbrl_name END) AS distinct_files, SUM(security_id IS NOT NULL) AS matched,
		SUM(available_at IS NULL) AS no_time, SUM(available_est) AS time_estimated FROM result_filings`)
	q("documents:", `SELECT status, COUNT(*) AS files FROM xbrl_docs GROUP BY status ORDER BY status`)
	q("parses:", `SELECT parser_version, status, COUNT(*) AS files, SUM(facts) AS facts, SUM(repairs IS NOT NULL) AS repaired,
		SUM(skipped IS NOT NULL) AS with_skipped FROM xbrl_parses GROUP BY parser_version, status`)
	return nil
}

// headline elements shown by `filings show`, in the filing's own words (rupees unless noted).
var headline = []string{
	"RevenueFromOperations", "Income", "ProfitBeforeTax", "ProfitLossForPeriod",
	"ProfitOrLossAttributableToOwnersOfParent", "BasicEarningsLossPerShareFromContinuingOperations",
	"Equity", "EquityAttributableToOwnersOfParent", "BorrowingsCurrent", "BorrowingsNoncurrent",
	"CashFlowsFromUsedInOperatingActivities",
}

// filingsShow prints a company's filings and their headline numbers, for spot checks
// against published results.
func filingsShow(args []string) error {
	ctx := context.Background()
	fs := flag.NewFlagSet("filings show", flag.ContinueOnError)
	periodTo := fs.String("period", "", "only filings for the period ending on this date (YYYY-MM-DD)")
	view := fs.String("view", "", "consolidated or standalone (default both)")
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return errors.New("usage: stockup filings show SYMBOL [-period YYYY-MM-DD] [-view consolidated|standalone]")
	}
	symbol := strings.ToUpper(args[0])
	_, db, err := openDB(ctx, fs, args[1:])
	if err != nil {
		return err
	}
	defer db.Close()
	// One line per file: the Quarterly and Annual lists often name the same file, seconds
	// apart; a file is public from the earliest of them.
	rows, err := db.QueryContext(ctx, `SELECT r.period_to, r.view, r.xbrl_name, MIN(r.available_at), MIN(r.available_est),
			COALESCE(d.status, 'not downloaded'), p.id
		FROM result_filings r
		LEFT JOIN xbrl_docs d ON d.name = r.xbrl_name
		LEFT JOIN xbrl_parses p ON p.raw_file_id = d.raw_file_id
		WHERE r.symbol = ? AND r.has_result = 1 AND r.xbrl_name IS NOT NULL
		  AND (? = '' OR r.period_to = ?) AND (? = '' OR r.view = ?)
		GROUP BY r.period_to, r.view, r.xbrl_name
		ORDER BY r.period_to DESC, r.view, MIN(r.available_at)`, symbol, *periodTo, *periodTo, *view, *view)
	if err != nil {
		return err
	}
	type filing struct {
		period, view, name, status string
		avail                      sql.NullInt64
		est                        int
		parse                      sql.NullInt64
	}
	var list []filing
	for rows.Next() {
		var f filing
		if err := rows.Scan(&f.period, &f.view, &f.name, &f.avail, &f.est, &f.status, &f.parse); err != nil {
			rows.Close()
			return err
		}
		list = append(list, f)
	}
	rows.Close()
	if len(list) == 0 {
		return fmt.Errorf("no filings with an XBRL file for %s", symbol)
	}
	for _, f := range list {
		when := "time unknown"
		if f.avail.Valid {
			when = "public " + pit.FormatIST(pit.FromUnix(f.avail.Int64))
			if f.est == 1 {
				when += " (filing time; no broadcast time)"
			}
		}
		fmt.Printf("\n%s %s  %s  [%s]  %s\n", f.period, f.view, f.name, f.status, when)
		if !f.parse.Valid || *periodTo == "" {
			continue
		}
		facts, err := db.QueryContext(ctx, `SELECT e.name, COALESCE(x.period_start, ''), x.period_end, x.unit, x.value
			FROM xbrl_facts x JOIN xbrl_elements e ON e.id = x.element_id
			WHERE x.parse_id = ? AND e.name IN (`+placeholders(len(headline))+`)
			ORDER BY e.name, x.period_end DESC, x.period_start DESC`, append([]any{f.parse.Int64}, toAny(headline)...)...)
		if err != nil {
			return err
		}
		for facts.Next() {
			var name, start, end, unit string
			var v float64
			if err := facts.Scan(&name, &start, &end, &unit, &v); err != nil {
				facts.Close()
				return err
			}
			span := end
			if start != "" {
				span = start + ".." + end
			}
			amount := fmt.Sprintf("%.2f %s", v, unit)
			if unit == "INR" {
				amount = fmt.Sprintf("₹%.2f crore", v/1e7) // 1 crore = 1,00,00,000 rupees
			}
			fmt.Printf("    %-50s %-22s %s\n", name, span, amount)
		}
		facts.Close()
	}
	return nil
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func toAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}
