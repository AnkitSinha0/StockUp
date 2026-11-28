// Package actions stores what's inside each daily PR bundle: corporate-action notices
// (and the actions parsed from them), the exchange's ex-date flags, and index closes.
//
// Bundles are ingested in date order, after that day's prices, because notices and
// flags are linked to securities by symbol as of the bundle's day. Everything here is
// derived from the raw store and can be re-ingested.
package actions

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/bundle"
	"github.com/AnkitSinha0/stockup/internal/corpact"
	"github.com/AnkitSinha0/stockup/internal/money"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/security"
)

// ErrOutOfOrder means a bundle older than the newest ingested one was offered.
var ErrOutOfOrder = errors.New("bundle is older than the newest ingested bundle")

// Ingester writes bundles into the database.
type Ingester struct {
	DB          *sql.DB
	Series      map[string]bool // equity series kept (EQ, BE, BZ)
	CloseMinute int             // market close, IST minute of day: a bundle can't be public before it
	Now         func() time.Time
}

// Result says what one bundle did.
type Result struct {
	Already     bool
	Notices     int // kept-series notices with an ex-date in this bundle
	NewNotices  int // of those, seen for the first time
	Unresolved  int // new notices whose symbol isn't in the price data that day
	IndexRows   int
	Flags       int
	Bad         int
	Unparsed    int      // new notices with a part no rule understood
	Empty       []string // members that were 0-byte files (bc, pd)
	Estimated   bool
	AvailableAt time.Time
}

// Ingest stores one opened bundle saved as rawFileID, in one transaction.
func (in *Ingester) Ingest(ctx context.Context, rawFileID int64, b *bundle.Bundle) (res Result, err error) {
	tx, err := in.DB.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	var n int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM bundle_files WHERE raw_file_id = ?`, rawFileID).Scan(&n); err != nil {
		return res, err
	}
	if n > 0 {
		res.Already = true
		return res, tx.Rollback()
	}
	var newest sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT MAX(trade_date) FROM bundle_files`).Scan(&newest); err != nil {
		return res, err
	}
	if newest.Valid && newest.String > b.Date.String() {
		return res, fmt.Errorf("%s: %w (%s)", b.Date, ErrOutOfOrder, newest.String)
	}

	avail := in.availability(b)
	res.AvailableAt, res.Estimated = avail.At, avail.Estimated
	at := pit.ToUnix(avail.At)
	day := b.Date.String()

	// Corporate-action notices.
	bc, err := b.Read(bundle.CorporateActions)
	if err != nil {
		return res, err
	}
	notices, bad, err := bundle.ParseBC(bc)
	if errors.Is(err, bundle.ErrEmpty) {
		// No notices this day. Each notice is repeated on the days around its ex-date,
		// so at worst one is first seen a day later.
		res.Empty = append(res.Empty, string(bundle.CorporateActions))
	} else if err != nil {
		return res, fmt.Errorf("%s bc: %w", day, err)
	}
	res.Bad += len(bad)
	done := map[string]bool{}
	for _, nt := range notices {
		if !in.Series[nt.Series] || nt.ExOn.IsZero() {
			continue
		}
		purpose := strings.ToUpper(strings.Join(strings.Fields(nt.Purpose), " "))
		key := nt.Symbol + "|" + nt.ExOn.String() + "|" + purpose
		if done[key] { // the same notice under EQ and BE
			continue
		}
		done[key] = true
		res.Notices++
		var id int64
		err = tx.QueryRowContext(ctx, `SELECT notice_id FROM corp_notices WHERE symbol = ? AND ex_date = ? AND purpose = ?`,
			nt.Symbol, nt.ExOn.String(), purpose).Scan(&id)
		switch {
		case err == nil:
			if _, err = tx.ExecContext(ctx, `UPDATE corp_notices SET last_seen = ? WHERE notice_id = ?`, day, id); err != nil {
				return res, err
			}
			continue
		case !errors.Is(err, sql.ErrNoRows):
			return res, err
		}
		if id, err = in.addNotice(ctx, tx, nt, purpose, day, rawFileID, at, &res); err != nil {
			return res, fmt.Errorf("%s bc line %d %s: %w", day, nt.Line, nt.Symbol, err)
		}
	}

	// Index closes and ex-date flags.
	pd, err := b.Read(bundle.PriceData)
	if err != nil {
		return res, err
	}
	idx, flags, bad, err := bundle.ParsePD(pd)
	if errors.Is(err, bundle.ErrEmpty) {
		res.Empty = append(res.Empty, string(bundle.PriceData))
	} else if err != nil {
		return res, fmt.Errorf("%s pd: %w", day, err)
	}
	res.Bad += len(bad)
	for _, r := range idx {
		x, err := tx.ExecContext(ctx, `INSERT INTO index_daily(name, trade_date, prev_close, open, high, low, close, raw_file_id, available_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			r.Name, day, positive(r.Prev), positive(r.Open), positive(r.High), positive(r.Low), r.Close, rawFileID, at)
		if err != nil {
			return res, fmt.Errorf("%s index %q: %w", day, r.Name, err)
		}
		if k, _ := x.RowsAffected(); k > 0 {
			res.IndexRows++
		}
	}
	for _, f := range flags {
		if !in.Series[f.Series] {
			continue
		}
		sec, err := security.Resolve(ctx, tx, security.NSESymbol, f.Symbol, b.Date)
		if errors.Is(err, security.ErrNotFound) {
			continue
		}
		if err != nil {
			return res, err
		}
		x, err := tx.ExecContext(ctx, `INSERT INTO ex_flags(security_id, trade_date, flag, raw_file_id) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			int64(sec), day, f.Flag, rawFileID)
		if err != nil {
			return res, err
		}
		if k, _ := x.RowsAffected(); k > 0 {
			res.Flags++
		}
	}

	est := 0
	if avail.Estimated {
		est = 1
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO bundle_files(raw_file_id, trade_date, parser_version, available_at, available_estimated,
		notices, index_rows, flags, bad_rows, ingested_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rawFileID, day, bundle.ParserVersion, at, est, res.Notices, res.IndexRows, res.Flags, res.Bad, in.now().Unix()); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

func (in *Ingester) addNotice(ctx context.Context, tx *sql.Tx, nt bundle.Notice, purpose, day string, rawFileID, at int64, res *Result) (int64, error) {
	var sec any
	id, err := security.Resolve(ctx, tx, security.NSESymbol, nt.Symbol, pit.MustDate(day))
	switch {
	case err == nil:
		sec = int64(id)
	case errors.Is(err, security.ErrNotFound):
		res.Unresolved++
	default:
		return 0, err
	}
	var record any
	if !nt.Record.IsZero() {
		record = nt.Record.String()
	}
	r, err := tx.ExecContext(ctx, `INSERT INTO corp_notices(symbol, ex_date, purpose, security_id, record_date, first_seen, first_raw_file_id, available_at, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, nt.Symbol, nt.ExOn.String(), purpose, sec, record, day, rawFileID, at, day)
	if err != nil {
		return 0, err
	}
	nid, err := r.LastInsertId()
	if err != nil {
		return 0, err
	}
	res.NewNotices++
	unparsed, err := writeActions(ctx, tx, nid, purpose)
	if err != nil {
		return 0, err
	}
	if unparsed {
		res.Unparsed++
	}
	return nid, nil
}

// writeActions parses a notice's purpose text into corp_actions rows. unparsed is true
// when some part of it matched no rule (kept as an 'unparsed' row).
func writeActions(ctx context.Context, tx *sql.Tx, nid int64, purpose string) (unparsed bool, err error) {
	p := corpact.Parse(purpose)
	seq := 0
	for _, a := range p.Actions {
		seq++
		if _, err := tx.ExecContext(ctx, `INSERT INTO corp_actions(notice_id, seq, kind, amount_paise, new_shares, held_shares,
			from_fv_paise, to_fv_paise, premium_paise, part, parser_version) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			nid, seq, string(a.Kind), paise(a.Amount), count(a.New), count(a.Held), fv(int64(a.FromFV)), fv(int64(a.ToFV)),
			paise(a.Premium), a.Part, corpact.ParserVersion); err != nil {
			return false, err
		}
	}
	for _, u := range p.Unparsed {
		seq++
		if _, err := tx.ExecContext(ctx, `INSERT INTO corp_actions(notice_id, seq, kind, part, parser_version) VALUES (?, ?, 'unparsed', ?, ?)`,
			nid, seq, u, corpact.ParserVersion); err != nil {
			return false, err
		}
	}
	return len(p.Unparsed) > 0, nil
}

// Reparse rewrites every notice's actions from its stored purpose text when the
// stored rows come from an older corpact parser. A parser fix then reaches all past
// notices without re-reading a single bundle. It returns the number of notices
// re-parsed (0 when everything is current).
func (in *Ingester) Reparse(ctx context.Context) (notices, unparsed int, err error) {
	var oldest sql.NullInt64
	if err := in.DB.QueryRowContext(ctx, `SELECT MIN(parser_version) FROM corp_actions`).Scan(&oldest); err != nil {
		return 0, 0, err
	}
	if !oldest.Valid || oldest.Int64 >= corpact.ParserVersion {
		return 0, 0, nil
	}
	tx, err := in.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err = tx.ExecContext(ctx, `DELETE FROM corp_actions`); err != nil {
		return 0, 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT notice_id, purpose FROM corp_notices ORDER BY notice_id`)
	if err != nil {
		return 0, 0, err
	}
	type notice struct {
		id      int64
		purpose string
	}
	var all []notice
	for rows.Next() {
		var n notice
		if err = rows.Scan(&n.id, &n.purpose); err != nil {
			rows.Close()
			return 0, 0, err
		}
		all = append(all, n)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, 0, err
	}
	for _, n := range all {
		u, werr := writeActions(ctx, tx, n.id, n.purpose)
		if werr != nil {
			err = werr
			return 0, 0, err
		}
		if u {
			unparsed++
		}
	}
	return len(all), unparsed, tx.Commit()
}

// availability: the bc file's zip time when believable (from the close to 5 days
// later), otherwise the end of the next day, flagged as estimated. Same rule as the
// price files.
func (in *Ingester) availability(b *bundle.Bundle) pit.Available {
	t := b.Modified(bundle.CorporateActions)
	closeAt := b.Date.At(in.CloseMinute)
	if !t.IsZero() && !t.Before(closeAt) && t.Before(closeAt.Add(5*24*time.Hour)) {
		return pit.Available{At: t}
	}
	return pit.Available{At: b.Date.AddDays(1).At(24*60 - 1).Add(59 * time.Second), Estimated: true}
}

func (in *Ingester) now() time.Time {
	if in.Now != nil {
		return in.Now()
	}
	return time.Now()
}

func positive(v float64) any {
	if v > 0 {
		return v
	}
	return nil
}

// paise, count and fv turn "not stated" (nil or 0) into NULL.
func paise(p *money.Paise) any {
	if p == nil {
		return nil
	}
	return int64(*p)
}

func count(n int64) any {
	if n <= 0 {
		return nil
	}
	return n
}

func fv(p int64) any { return count(p) }
