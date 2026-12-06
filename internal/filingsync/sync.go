// Package filingsync downloads company results filings from NSE and stores what is in them.
//
// It works in three steps, each restartable and each rebuildable from the raw store:
//
//  1. Lists: for every month since filings.results_from, NSE's list of results filed that
//     month (both APIs). A list fixes when each filing became public. A month keeps being
//     fetched again until filings.relist_days after it ends, because late rows appear.
//  2. Documents: every XBRL file the lists point at, downloaded once into the raw store.
//     The preferred view of each company and period comes first (consolidated if the company
//     files one, else standalone), newest period first, so a usable dataset exists long
//     before the multi-day backfill ends.
//  3. Parse: each stored file's headline numbers into xbrl_facts.
//
// Nothing here decides which number means "sales": that's Phase 4's job, reading the facts as
// of a date.
package filingsync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/config"
	"github.com/AnkitSinha0/stockup/internal/fetch"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/raw"
	"github.com/AnkitSinha0/stockup/internal/resultlist"
	"github.com/AnkitSinha0/stockup/internal/security"
)

// Raw-store sources.
const (
	ListSource = "nse_results_list"
	DocSource  = "nse_xbrl"
)

// Syncer runs the steps.
type Syncer struct {
	Cfg    *config.Config
	DB     *sql.DB
	Client *fetch.Client // nil for offline work (Ingest)
	Raw    *raw.Store
	Now    func() time.Time
	Log    func(format string, args ...any)
	// Symbols, if set, limits document downloads to these companies (e.g. for spot checks).
	Symbols []string

	warmed   bool
	elements map[string]int64 // xbrl_elements name → id
}

// Summary describes a run.
type Summary struct {
	ListsFetched, ListRows     int
	Docs, DocsNotFound, BadDoc int
	Parsed, ParseFailed        int
	Requests                   int
	StoppedFor                 string
}

// ListJob is one list request.
type ListJob struct {
	API, ListPeriod, Month string // Month is YYYY-MM
}

// Key is the raw-store key of the job's list file.
func (j ListJob) Key() string {
	if j.API == resultlist.Integrated {
		return "integrated_" + j.Month
	}
	return "results_" + j.ListPeriod + "_" + j.Month
}

// jobs lists every list request from the configured start months to the current month.
func (s *Syncer) jobs() []ListJob {
	today := pit.DateOf(s.now()).String()[:7]
	var out []ListJob
	for _, m := range months(s.Cfg.Filings.ResultsFrom, today) {
		for _, p := range s.Cfg.Filings.ResultsPeriods {
			out = append(out, ListJob{resultlist.Results, p, m})
		}
	}
	for _, m := range months(s.Cfg.Filings.IntegratedFrom, today) {
		out = append(out, ListJob{resultlist.Integrated, resultlist.IntegratedList, m})
	}
	return out
}

// Lists fetches every list that isn't complete yet. limit caps requests (0 = none).
func (s *Syncer) Lists(ctx context.Context, limit int, sum *Summary) error {
	start := s.Client.Requests
	defer func() { sum.Requests += s.Client.Requests - start }()
	for _, j := range s.jobs() {
		var complete int
		err := s.DB.QueryRowContext(ctx, `SELECT complete FROM result_lists WHERE api = ? AND list_period = ? AND month = ?`,
			j.API, j.ListPeriod, j.Month).Scan(&complete)
		if err == nil && complete == 1 {
			continue
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if ctx.Err() != nil {
			sum.StoppedFor = "interrupted"
			return nil
		}
		if limit > 0 && s.Client.Requests-start >= limit {
			sum.StoppedFor = fmt.Sprintf("request limit of %d reached", limit)
			return nil
		}
		if err := s.warm(ctx); err != nil {
			return err
		}
		u := s.listURL(j)
		body, err := s.Client.Get(ctx, u)
		if err != nil {
			return s.stop(sum, err, j.Key())
		}
		if _, err := s.parseList(j, body, false); err != nil {
			if errors.Is(err, resultlist.ErrNotList) {
				sum.StoppedFor = fmt.Sprintf("NSE sent something other than a list for %s (usually a block); nothing stored, try again later", j.Key())
				return nil
			}
			return fmt.Errorf("%s: %w", j.Key(), err)
		}
		f, err := s.Raw.Save(ctx, ListSource, j.Key(), u, ".json", body)
		if err != nil {
			return err
		}
		n, err := s.ingestList(ctx, j, f, body)
		if err != nil {
			return err
		}
		sum.ListsFetched++
		sum.ListRows += n
		s.log("%-28s %5d rows%s", j.Key(), n, map[bool]string{true: " (same as stored)", false: ""}[f.Duplicate])
	}
	return nil
}

func (s *Syncer) listURL(j ListJob) string {
	first, _ := time.Parse("2006-01", j.Month)
	last := first.AddDate(0, 1, -1)
	if today, _ := time.Parse(time.DateOnly, pit.DateOf(s.now()).String()); last.After(today) {
		last = today // the current month: up to today (India date)
	}
	from, to := first.Format("02-01-2006"), last.Format("02-01-2006")
	if j.API == resultlist.Integrated {
		r := strings.NewReplacer("{FROM}", from, "{TO}", to, "{SIZE}", fmt.Sprint(s.Cfg.Filings.IntegratedPageSize))
		return r.Replace(s.Cfg.Filings.IntegratedListURL)
	}
	return strings.NewReplacer("{PERIOD}", j.ListPeriod, "{FROM}", from, "{TO}", to).Replace(s.Cfg.Filings.ResultsListURL)
}

// parseList reads a list; logNotes prints its notes (only when storing, so once per list).
func (s *Syncer) parseList(j ListJob, body []byte, logNotes bool) ([]resultlist.Row, error) {
	var rows []resultlist.Row
	var notes []string
	var err error
	if j.API == resultlist.Integrated {
		rows, notes, err = resultlist.ParseIntegrated(body)
	} else {
		rows, notes, err = resultlist.ParseResults(body, j.ListPeriod)
	}
	for _, n := range notes {
		if logNotes {
			s.log("%s: %s", j.Key(), n)
		}
	}
	return rows, err
}

// ingestList stores a list's rows and marks the month. A month is complete once the file
// was fetched filings.relist_days after the month ended.
func (s *Syncer) ingestList(ctx context.Context, j ListJob, f raw.File, body []byte) (int, error) {
	rows, err := s.parseList(j, body, true)
	if err != nil {
		return 0, fmt.Errorf("%s (%s): %w", j.Key(), f.RelPath, err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := s.now().Unix()
	for _, r := range rows {
		var avail any
		est := 0
		if at, e, ok := r.Available(); ok {
			avail = at.Unix()
			if e {
				est = 1
			}
		}
		var from, isin, name, link any
		if r.From != "" {
			from = r.From
		}
		if r.ISIN != "" {
			isin = r.ISIN
		}
		if n := resultlist.XBRLName(r.XBRL); n != "" {
			name, link = n, r.XBRL
		}
		secID, by, err := resolve(ctx, tx, r)
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO result_filings
			(api, list_period, seq, view, symbol, isin, company, period_from, period_to, audited, cumulative,
			 kind, bank, has_result, available_at, available_est, xbrl_name, xbrl_url, list_file_id,
			 security_id, resolved_by, ingested_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.API, r.ListPeriod, r.Seq, r.View, r.Symbol, isin, nullable(r.Company), from, r.To,
			nullable(r.Audited), nullable(r.Cumulative), nullable(r.Kind), b(r.Bank), b(r.HasResult),
			avail, est, name, link, f.ID, secID, by, now); err != nil {
			return 0, fmt.Errorf("%s seq %s: %w", j.Key(), r.Seq, err)
		}
	}
	monthEnd, _ := time.ParseInLocation("2006-01", j.Month, pit.IST)
	monthEnd = monthEnd.AddDate(0, 1, 0)
	complete := b(!f.FetchedAt.Before(monthEnd.AddDate(0, 0, s.Cfg.Filings.RelistDays)))
	if _, err := tx.ExecContext(ctx, `INSERT INTO result_lists (api, list_period, month, raw_file_id, rows, complete, fetched_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (api, list_period, month) DO UPDATE SET raw_file_id = excluded.raw_file_id,
			rows = excluded.rows, complete = excluded.complete, fetched_at = excluded.fetched_at
		WHERE excluded.fetched_at >= result_lists.fetched_at`,
		j.API, j.ListPeriod, j.Month, f.ID, len(rows), complete, f.FetchedAt.Unix()); err != nil {
		return 0, err
	}
	return len(rows), tx.Commit()
}

// resolve finds the security a filing belongs to. ISIN first (it names one share class),
// then the symbol; each on the period end, then on the day the filing became public (a
// company renamed in between still matches). Nothing joins without a date.
func resolve(ctx context.Context, db security.DB, r resultlist.Row) (any, any, error) {
	var days []pit.Date
	if d, err := pit.ParseDate(r.To); err == nil {
		days = append(days, d)
	}
	if at, _, ok := r.Available(); ok {
		days = append(days, pit.DateOf(at))
	}
	try := []struct {
		kind  security.Kind
		value string
	}{{security.ISIN, r.ISIN}, {security.NSESymbol, r.Symbol}}
	for _, t := range try {
		if t.value == "" {
			continue
		}
		for i, d := range days {
			id, err := security.Resolve(ctx, db, t.kind, t.value, d)
			if errors.Is(err, security.ErrNotFound) {
				continue
			}
			if err != nil {
				if strings.Contains(err.Error(), "overlap rule broken") {
					return nil, nil, err
				}
				continue // a label that doesn't normalise can't match anything
			}
			when := "period_end"
			if i > 0 {
				when = "available"
			}
			return int64(id), string(t.kind) + "@" + when, nil
		}
	}
	return nil, nil, nil
}

// warm visits NSE's home page once per run, as a browser would, to receive the cookies its
// APIs expect. Its status is ignored: the home page often answers 403 while still setting
// the cookies (2026-12-06 spike). A real block shows up as a 403 on the next request, which
// stops the run.
func (s *Syncer) warm(ctx context.Context) error {
	if s.warmed {
		return nil
	}
	s.warmed = true
	_, _ = s.Client.Get(ctx, s.Cfg.Filings.HomeURL)
	return ctx.Err()
}

func (s *Syncer) stop(sum *Summary, err error, what string) error {
	switch {
	case errors.Is(err, fetch.ErrBlocked):
		sum.StoppedFor = "NSE answered 403 (blocked); try again later"
		return nil
	case errors.Is(err, context.Canceled):
		sum.StoppedFor = "interrupted"
		return nil
	}
	return fmt.Errorf("%s: %w", what, err)
}

// months lists YYYY-MM from from to to, inclusive.
func months(from, to string) []string {
	f, err1 := time.Parse("2006-01", from)
	t, err2 := time.Parse("2006-01", to)
	if err1 != nil || err2 != nil {
		return nil
	}
	var out []string
	for m := f; !m.After(t); m = m.AddDate(0, 1, 0) {
		out = append(out, m.Format("2006-01"))
	}
	return out
}

// allowedLink says whether an XBRL link may be requested: https, an allowed archive host,
// under /corporate/xbrl/, ending in .xml. A list is data from the internet; a link in it must
// not be able to send stockUp anywhere else.
func (s *Syncer) allowedLink(link string) bool {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" {
		return false
	}
	host := strings.ToLower(u.Host) // with the port, if any: a port the list doesn't name fails
	ok := false
	for _, h := range s.Cfg.Filings.XBRLHosts {
		ok = ok || host == h
	}
	return ok && strings.HasPrefix(u.Path, "/corporate/xbrl/") && strings.HasSuffix(strings.ToLower(u.Path), ".xml") &&
		!strings.Contains(u.Path, "..")
}

func (s *Syncer) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Syncer) log(format string, args ...any) {
	if s.Log != nil {
		s.Log(format, args...)
	}
}

func nullable(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func b(v bool) int {
	if v {
		return 1
	}
	return 0
}
