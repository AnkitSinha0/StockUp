// Package pricesync brings the price database up to date: for every calendar day from
// the configured start that hasn't been checked yet, it gets NSE's bhavcopy (from the
// raw store if already downloaded, else from NSE), saves it untouched, and ingests it.
//
// It is a catch-up job, not a strict daily job: run it whenever, and it fills every
// missing day in date order. A run stopped halfway (Ctrl-C, a 403, the PC switched off)
// loses nothing, because each day is committed on its own.
package pricesync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/AnkitSinha0/stockup/internal/bhav"
	"github.com/AnkitSinha0/stockup/internal/config"
	"github.com/AnkitSinha0/stockup/internal/fetch"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/prices"
	"github.com/AnkitSinha0/stockup/internal/raw"
)

// Source is the raw-store name for NSE daily price files.
const Source = "nse_bhavcopy"

// Syncer runs one catch-up.
type Syncer struct {
	Cfg    *config.Config
	DB     *sql.DB
	Client *fetch.Client
	Raw    *raw.Store
	Ing    *prices.Ingester
	Now    func() time.Time
	Log    func(format string, args ...any)

	lastDate   pit.Date           // newest ingested trading day
	lastCloses map[string]float64 // symbol → close on lastDate, for the missed-session check
}

// Summary describes a run.
type Summary struct {
	Days       int // trading days ingested
	FromCache  int // of those, read from the raw store without downloading
	Holidays   int // days NSE has no file for
	Requests   int
	StoppedFor string // why the run ended early, if it did
}

// Run catches up through `to` (inclusive), downloading at most `limit` files
// (0 = no limit).
func (s *Syncer) Run(ctx context.Context, to pit.Date, limit int) (sum Summary, err error) {
	// Named results: the deferred request count below must reach the caller.
	if err := s.loadLast(ctx); err != nil {
		return sum, err
	}
	checked, err := s.checkedDays(ctx)
	if err != nil {
		return sum, err
	}
	today := pit.DateOf(s.now())
	if today.Before(to) {
		to = today
	}
	startRequests := s.Client.Requests
	defer func() { sum.Requests = s.Client.Requests - startRequests }()

	for d := s.Cfg.Prices.StartDate; !to.Before(d); d = d.AddDays(1) {
		if err := ctx.Err(); err != nil {
			sum.StoppedFor = "interrupted"
			return sum, nil
		}
		if checked[d.String()] || isWeekend(d) {
			continue
		}
		if d.Equal(today) && s.now().Before(d.At(s.Cfg.Prices.PublishAfterMinute)) {
			sum.StoppedFor = fmt.Sprintf("today's file isn't due before %s", pit.FormatIST(d.At(s.Cfg.Prices.PublishAfterMinute)))
			return sum, nil
		}
		if limit > 0 && s.Client.Requests-startRequests >= limit {
			sum.StoppedFor = fmt.Sprintf("download limit of %d reached", limit)
			return sum, nil
		}
		outcome, err := s.day(ctx, d, false, checked, &sum)
		if err != nil {
			switch {
			case errors.Is(err, fetch.ErrBlocked):
				sum.StoppedFor = "NSE answered 403 (blocked); try again later"
				return sum, nil
			case errors.Is(err, bhav.ErrNotZip):
				sum.StoppedFor = fmt.Sprintf("NSE sent a web page instead of the %s file (usually a block); nothing stored, try again later", d)
				return sum, nil
			}
			return sum, err
		}
		if outcome == pending {
			sum.StoppedFor = fmt.Sprintf("no file for %s yet; NSE may still publish it", d)
			return sum, nil
		}
	}
	return sum, nil
}

type outcome int

const (
	ingested outcome = iota
	holiday
	pending
)

// day handles one calendar day. weekend is true when the missed-session check asked
// for a Saturday or Sunday.
func (s *Syncer) day(ctx context.Context, d pit.Date, weekend bool, checked map[string]bool, sum *Summary) (outcome, error) {
	format := bhav.FormatFor(d, s.Cfg.Prices.UDiFFFrom)
	stored, body, ok, err := s.Raw.Latest(ctx, Source, d.String())
	if err != nil {
		return 0, err
	}
	if ok {
		sum.FromCache++
	} else {
		url := bhav.URL(s.urlTemplate(format), d)
		body, err = s.Client.Get(ctx, url)
		if errors.Is(err, fetch.ErrNotFound) {
			if !weekend && pit.DateOf(s.now()).DaysSince(d) < s.Cfg.Prices.PendingDays {
				return pending, nil
			}
			if err := s.mark(ctx, d, "no_file", 0); err != nil {
				return 0, err
			}
			checked[d.String()] = true
			sum.Holidays++
			if !weekend {
				s.log("%s  no file (holiday)", d)
			}
			return holiday, nil
		}
		if err != nil {
			return 0, err
		}
		if _, perr := bhav.Parse(body, d, format); errors.Is(perr, bhav.ErrNotZip) {
			// A 200 that isn't a zip is usually a block or error page. Don't store it.
			return 0, fmt.Errorf("%s: %w", d, bhav.ErrNotZip)
		}
		stored, err = s.Raw.Save(ctx, Source, d.String(), url, ".csv.zip", body)
		if err != nil {
			return 0, err
		}
	}

	f, err := bhav.Parse(body, d, format)
	if err != nil {
		return 0, fmt.Errorf("%s (%s): %w", d, stored.RelPath, err)
	}

	// A missed session (Budget Saturday, Diwali muhurat on a weekend) shows up as most
	// "previous close" values not matching our last stored closes. Fetch the skipped
	// weekend days between, in order, before this day.
	if !weekend && !s.lastDate.IsZero() && s.missedSession(f) {
		for w := s.lastDate.AddDays(1); w.Before(d); w = w.AddDays(1) {
			if isWeekend(w) && !checked[w.String()] {
				s.log("%s  previous closes don't match %s: checking weekend day %s for a special session", d, s.lastDate, w)
				if _, err := s.day(ctx, w, true, checked, sum); err != nil {
					return 0, err
				}
			}
		}
	}

	avail := s.availability(f)
	res, err := s.Ing.Ingest(ctx, stored.ID, f, avail)
	if err != nil {
		return 0, err
	}
	if err := s.mark(ctx, d, "ok", stored.ID); err != nil {
		return 0, err
	}
	checked[d.String()] = true
	sum.Days++
	s.remember(f)

	extra := ""
	if res.NewSecurities+res.FirstISINs+res.ISINChanges+res.Renames+res.TickerReuses > 0 {
		extra = fmt.Sprintf("  new %d, first ISIN %d, ISIN change %d, rename %d, ticker reuse %d",
			res.NewSecurities, res.FirstISINs, res.ISINChanges, res.Renames, res.TickerReuses)
	}
	if res.BadKept > 0 {
		extra += fmt.Sprintf("  BAD ROWS %d", res.BadKept)
	}
	if avail.Estimated {
		extra += "  (publish time estimated)"
	}
	src := "downloaded"
	if ok {
		src = "from raw store"
	}
	s.log("%s  %s %s: %d kept of %d, public %s%s", d, f.Format, src, res.Kept, res.Total, pit.FormatIST(avail.At), extra)
	return ingested, nil
}

// availability is when the file became public: the zip's own time when it's believable
// (between the close and 5 days later), otherwise a conservative estimate flagged as such.
func (s *Syncer) availability(f *bhav.File) pit.Available {
	closeAt := f.Date.At(s.Cfg.Market.CloseMinute)
	if !f.FileTime.Before(closeAt) && f.FileTime.Before(closeAt.Add(5*24*time.Hour)) {
		return pit.Available{At: f.FileTime}
	}
	// Unknown: assume it appeared at the end of the next calendar day, so a backtest can
	// use it two days later at the earliest.
	return pit.Available{At: f.Date.AddDays(1).At(24*60 - 1).Add(59 * time.Second), Estimated: true}
}

func (s *Syncer) missedSession(f *bhav.File) bool {
	compared, differ := 0, 0
	for _, r := range f.Rows {
		prev, ok := s.lastCloses[r.Symbol]
		if !ok || r.PrevClose == nil {
			continue
		}
		compared++
		if math.Abs(*r.PrevClose-prev) > 0.005 {
			differ++
		}
	}
	return compared >= 20 && float64(differ)/float64(compared) > s.Cfg.Prices.MissedSessionShare
}

func (s *Syncer) remember(f *bhav.File) {
	s.lastDate = f.Date
	s.lastCloses = make(map[string]float64, len(f.Rows))
	for _, r := range f.Rows {
		if s.Ing.Series[r.Series] {
			s.lastCloses[r.Symbol] = r.Close
		}
	}
}

// loadLast reads the newest ingested day's closes by symbol from the database.
func (s *Syncer) loadLast(ctx context.Context) error {
	var last sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT MAX(trade_date) FROM price_files`).Scan(&last); err != nil {
		return err
	}
	if !last.Valid {
		return nil
	}
	d, err := pit.ParseDate(last.String)
	if err != nil {
		return err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT i.value, p.close FROM prices_daily p
		JOIN security_identifiers i ON i.security_id = p.security_id AND i.kind = 'nse_symbol'
		  AND i.valid_from <= p.trade_date AND (i.valid_to IS NULL OR i.valid_to > p.trade_date)
		WHERE p.trade_date = ?`, d.String())
	if err != nil {
		return err
	}
	defer rows.Close()
	s.lastDate, s.lastCloses = d, map[string]float64{}
	for rows.Next() {
		var sym string
		var c float64
		if err := rows.Scan(&sym, &c); err != nil {
			return err
		}
		s.lastCloses[sym] = c
	}
	return rows.Err()
}

func (s *Syncer) checkedDays(ctx context.Context) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT trade_date FROM bhavcopy_days`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]bool{}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		m[d] = true
	}
	return m, rows.Err()
}

func (s *Syncer) mark(ctx context.Context, d pit.Date, status string, rawID int64) error {
	var raw any
	if rawID != 0 {
		raw = rawID
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO bhavcopy_days(trade_date, status, raw_file_id, checked_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(trade_date) DO UPDATE SET status = excluded.status, raw_file_id = excluded.raw_file_id, checked_at = excluded.checked_at`,
		d.String(), status, raw, s.now().Unix())
	return err
}

func (s *Syncer) urlTemplate(f bhav.Format) string {
	if f == bhav.Legacy {
		return s.Cfg.Fetch.LegacyBhavURL
	}
	return s.Cfg.Fetch.UDiFFBhavURL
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

func isWeekend(d pit.Date) bool {
	wd := d.Weekday()
	return wd == time.Saturday || wd == time.Sunday
}
