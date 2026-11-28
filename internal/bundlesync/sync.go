// Package bundlesync downloads NSE's daily "PR" bundle for every trading day the price
// files say happened, from pr_bundle.start_date on. It only downloads and checks: each
// zip goes into the raw store untouched, and what's inside (corporate actions, index
// closes) is parsed from there by later steps, so fixing a parser never costs a
// re-download.
//
// Because the calendar comes from the bhavcopies, no request is spent on a holiday, and
// a 404 for a day that did trade is a real gap (recorded as no_file), not a holiday.
package bundlesync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/AnkitSinha0/stockup/internal/bhav"
	"github.com/AnkitSinha0/stockup/internal/bundle"
	"github.com/AnkitSinha0/stockup/internal/config"
	"github.com/AnkitSinha0/stockup/internal/fetch"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/raw"
)

// Source is the raw-store name for the bundles.
const Source = "nse_pr_bundle"

// Syncer runs one catch-up.
type Syncer struct {
	Cfg    *config.Config
	DB     *sql.DB
	Client *fetch.Client
	Raw    *raw.Store
	Now    func() time.Time
	Log    func(format string, args ...any)
}

// Summary describes a run.
type Summary struct {
	Days       int // bundles stored
	FromCache  int // of those, already in the raw store
	Missing    int // trading days NSE's archive has no bundle for
	WrongDay   int // trading days whose archive file holds another day's bundle
	Requests   int
	StoppedFor string
}

// Run downloads every missing bundle, at most `limit` downloads (0 = no limit).
func (s *Syncer) Run(ctx context.Context, limit int) (sum Summary, err error) {
	days, err := s.pending(ctx)
	if err != nil {
		return sum, err
	}
	startRequests := s.Client.Requests
	defer func() { sum.Requests = s.Client.Requests - startRequests }()

	for _, d := range days {
		if err := ctx.Err(); err != nil {
			sum.StoppedFor = "interrupted"
			return sum, nil
		}
		if limit > 0 && s.Client.Requests-startRequests >= limit {
			sum.StoppedFor = fmt.Sprintf("download limit of %d reached", limit)
			return sum, nil
		}
		wait, err := s.day(ctx, d, &sum)
		if err != nil {
			switch {
			case errors.Is(err, fetch.ErrBlocked):
				sum.StoppedFor = "NSE answered 403 (blocked); try again later"
				return sum, nil
			case errors.Is(err, bundle.ErrNotZip):
				sum.StoppedFor = fmt.Sprintf("NSE sent a web page instead of the %s bundle (usually a block); nothing stored, try again later", d)
				return sum, nil
			}
			return sum, err
		}
		if wait {
			sum.StoppedFor = fmt.Sprintf("no bundle for %s yet; NSE may still publish it", d)
			return sum, nil
		}
	}
	return sum, nil
}

// day handles one trading day. wait is true when the bundle may still be published.
func (s *Syncer) day(ctx context.Context, d pit.Date, sum *Summary) (wait bool, err error) {
	stored, body, ok, err := s.Raw.Latest(ctx, Source, d.String())
	if err != nil {
		return false, err
	}
	if ok {
		sum.FromCache++
	} else {
		url := bhav.URL(s.Cfg.Fetch.BundleURL, d)
		body, err = s.Client.Get(ctx, url)
		if errors.Is(err, fetch.ErrNotFound) {
			if pit.DateOf(s.now()).DaysSince(d) < s.Cfg.Prices.PendingDays {
				return true, nil
			}
			sum.Missing++
			s.log("%s  no bundle in NSE's archive (the day did trade)", d)
			return false, s.mark(ctx, d, "no_file", 0)
		}
		if err != nil {
			return false, err
		}
		if _, oerr := bundle.Open(body, d); errors.Is(oerr, bundle.ErrNotZip) {
			return false, fmt.Errorf("%s: %w", d, bundle.ErrNotZip)
		}
		if stored, err = s.Raw.Save(ctx, Source, d.String(), url, ".zip", body); err != nil {
			return false, err
		}
	}
	b, err := bundle.Open(body, d)
	if errors.Is(err, bundle.ErrWrongDay) {
		// NSE's archive holds another day's bundle under this day's name. The file stays
		// in the raw store as evidence; the day has no usable bundle.
		sum.WrongDay++
		s.log("%s  NSE's archive file for this day holds another day's bundle (%v); kept as evidence, day recorded without a bundle", d, err)
		return false, s.mark(ctx, d, "no_file", 0)
	}
	if err != nil {
		return false, fmt.Errorf("%s (%s): %w", d, stored.RelPath, err)
	}
	if err := s.mark(ctx, d, "ok", stored.ID); err != nil {
		return false, err
	}
	sum.Days++
	note := ""
	if !b.Has(bundle.MarketCap) {
		note = "  (no market-cap file)"
	}
	src := "downloaded"
	if ok {
		src = "from raw store"
	}
	s.log("%s  bundle %s, %d KB%s", d, src, len(body)/1024, note)
	return false, nil
}

// pending lists trading days from the start date that have no bundle row yet, oldest first.
func (s *Syncer) pending(ctx context.Context) ([]pit.Date, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT b.trade_date FROM bhavcopy_days b
		LEFT JOIN bundle_days u ON u.trade_date = b.trade_date
		WHERE b.status = 'ok' AND b.trade_date >= ? AND u.trade_date IS NULL
		ORDER BY b.trade_date`, s.Cfg.Bundle.StartDate.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pit.Date
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		d, err := pit.ParseDate(v)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Syncer) mark(ctx context.Context, d pit.Date, status string, rawID int64) error {
	var raw any
	if rawID != 0 {
		raw = rawID
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO bundle_days(trade_date, status, raw_file_id, checked_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(trade_date) DO UPDATE SET status = excluded.status, raw_file_id = excluded.raw_file_id, checked_at = excluded.checked_at`,
		d.String(), status, raw, s.now().Unix())
	return err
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
