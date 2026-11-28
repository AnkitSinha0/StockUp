// Package prices stores daily prices from parsed bhavcopies and keeps the security
// master in step with what each day's file says.
//
// Identity rules, applied row by row in date order:
//
//  1. A row with an ISIN already known on that date belongs to that security. If its
//     symbol differs from the security's current one, the company was renamed: the
//     old symbol is closed on this day and the new one opened.
//  2. A new ISIN under a symbol that a security already holds:
//     - that security has no ISIN yet (its history comes from pre-2011 files without
//     ISINs): attach the ISIN to it;
//     - its ISIN has the same issuer code and isn't trading today: same company,
//     new ISIN (e.g. after a face-value split);
//     - otherwise a different company has taken over the ticker: the old holder's
//     symbol is closed the day after its last trade, and a new security is created.
//  3. A new ISIN under a new symbol is a new security.
//  4. A row without an ISIN (legacy files before ~2011) is matched by symbol only.
//  5. A symbol nobody holds that NSE's symbol-change list says replaced an old symbol
//     which just stopped trading is a rename of that security (see listedRename).
//     This joins pre-2011 renames, which rules 1–4 would split into a "death" and a
//     "birth". It also means the old symbol is closed, so a later reuse of it before
//     2011 becomes a new security instead of continuing the old one.
//
// Days must be ingested in date order, because labels are opened and closed as of
// each day. A corrected file for a day already ingested may only use existing
// securities.
package prices

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/AnkitSinha0/stockup/internal/bhav"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/security"
)

// ErrOutOfOrder means a day older than the newest ingested day was offered as new.
var ErrOutOfOrder = errors.New("day is older than the newest ingested day")

// Ingester writes parsed files into the database.
type Ingester struct {
	DB     *sql.DB
	Series map[string]bool // trading series to keep
	Now    func() time.Time

	// Renames is NSE's symbol-change list keyed by the NEW symbol (see LoadRenames).
	// It joins a rename's two histories when the price files alone can't (rule 5).
	Renames map[string][]Rename
	// RenameWindowDays is how far apart (calendar days) the list's effective date, the
	// old symbol's last trade and the new symbol's first trade may be.
	RenameWindowDays int
}

// Rename is one row of NSE's symbol-change list.
type Rename struct {
	Old       string
	Effective pit.Date
}

// LoadRenames reads the imported symbol-change list, keyed by new symbol.
func LoadRenames(ctx context.Context, db *sql.DB) (map[string][]Rename, error) {
	rows, err := db.QueryContext(ctx, `SELECT old_symbol, new_symbol, effective_date FROM symbol_changes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string][]Rename{}
	for rows.Next() {
		var old, nw, eff string
		if err := rows.Scan(&old, &nw, &eff); err != nil {
			return nil, err
		}
		d, err := pit.ParseDate(eff)
		if err != nil {
			return nil, err
		}
		m[nw] = append(m[nw], Rename{Old: old, Effective: d})
	}
	return m, rows.Err()
}

// Result says what one file did.
type Result struct {
	Already       bool // this raw file was ingested before; nothing changed
	Correction    bool // another file for the same day was ingested before
	Total         int  // rows in the file
	Kept          int  // rows stored
	SkippedSeries int  // rows in series we don't keep (bonds, SME, ...)
	BadKept       int  // unreadable rows in a series we keep (reported, not stored)
	NewSecurities int
	FirstISINs    int // pre-2011 securities that got their first ISIN
	ISINChanges   int // same company, new ISIN
	Renames       int // same security, new symbol
	TickerReuses  int // a new company under an old company's symbol
	ListedRenames int // of Renames, those found through NSE's symbol-change list (rule 5)
}

// Ingest stores one parsed bhavcopy, in one transaction.
func (in *Ingester) Ingest(ctx context.Context, rawFileID int64, f *bhav.File, avail pit.Available) (res Result, err error) {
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
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM price_files WHERE raw_file_id = ?`, rawFileID).Scan(&n); err != nil {
		return res, err
	}
	if n > 0 {
		res.Already = true
		return res, tx.Rollback()
	}
	var newest sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT MAX(trade_date) FROM price_files`).Scan(&newest); err != nil {
		return res, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM price_files WHERE trade_date = ?`, f.Date.String()).Scan(&n); err != nil {
		return res, err
	}
	res.Correction = n > 0
	if newest.Valid && newest.String > f.Date.String() && !res.Correction {
		return res, fmt.Errorf("%s: %w (%s)", f.Date, ErrOutOfOrder, newest.String)
	}

	now := in.now()
	res.Total = len(f.Rows) + len(f.Bad)
	for _, b := range f.Bad {
		if in.Series[b.Series] {
			res.BadKept++
		}
	}
	r := &resolver{ctx: ctx, tx: tx, date: f.Date, now: now, correction: res.Correction, res: &res,
		today: map[string]bool{}, todaySymbols: map[string]bool{}, renames: in.Renames, window: in.RenameWindowDays}
	var kept []bhav.Row
	for _, row := range f.Rows {
		if !in.Series[row.Series] {
			res.SkippedSeries++
			continue
		}
		kept = append(kept, row)
		r.todaySymbols[row.Symbol] = true
		if row.ISIN != "" {
			r.today[row.ISIN] = true
		}
	}
	res.Kept = len(kept)

	estimated := 0
	if avail.Estimated {
		estimated = 1
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO price_files
		(raw_file_id, trade_date, format, parser_version, available_at, available_estimated, rows_total, rows_kept, rows_bad_kept, ingested_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rawFileID, f.Date.String(), string(f.Format), bhav.ParserVersion, pit.ToUnix(avail.At), estimated,
		res.Total, res.Kept, res.BadKept, now.Unix()); err != nil {
		return res, err
	}

	ins, err := tx.PrepareContext(ctx, `INSERT INTO prices_daily
		(security_id, trade_date, raw_file_id, series, open, high, low, close, last, prev_close, volume, turnover, trades, available_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return res, err
	}
	defer ins.Close()
	for _, row := range kept {
		id, rerr := r.resolve(row)
		if rerr != nil {
			return res, fmt.Errorf("%s line %d %s/%s: %w", f.Date, row.Line, row.Symbol, row.Series, rerr)
		}
		if _, err = ins.ExecContext(ctx, int64(id), f.Date.String(), rawFileID, row.Series,
			row.Open, row.High, row.Low, row.Close, row.Last, row.PrevClose, row.Volume, row.Turnover, row.Trades,
			pit.ToUnix(avail.At)); err != nil {
			return res, fmt.Errorf("%s line %d %s/%s: %w", f.Date, row.Line, row.Symbol, row.Series, err)
		}
	}
	return res, tx.Commit()
}

func (in *Ingester) now() time.Time {
	if in.Now != nil {
		return in.Now()
	}
	return time.Now()
}

type resolver struct {
	ctx        context.Context
	tx         *sql.Tx
	date       pit.Date
	now        time.Time
	correction bool
	res        *Result
	today      map[string]bool // ISINs present in today's file
	// todaySymbols: symbols present in today's kept rows; renames: NSE's list by new
	// symbol; window: the rename window in days.
	todaySymbols map[string]bool
	renames      map[string][]Rename
	window       int
}

var errNoCreate = errors.New("not in the security master, and a correction file may not create securities")

func (r *resolver) resolve(row bhav.Row) (security.ID, error) {
	if row.ISIN == "" {
		id, err := security.Resolve(r.ctx, r.tx, security.NSESymbol, row.Symbol, r.date)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, security.ErrNotFound) {
			return 0, err
		}
		if id, ok, err := r.listedRename(row); err != nil || ok {
			return id, err
		}
		return r.create(row)
	}

	// Rule 1: known ISIN.
	id, err := security.Resolve(r.ctx, r.tx, security.ISIN, row.ISIN, r.date)
	if err == nil {
		if err := r.ensureSymbol(id, row.Symbol); err != nil {
			return 0, err
		}
		return id, r.ensureName(id, row.Name)
	}
	if !errors.Is(err, security.ErrNotFound) {
		return 0, err
	}

	// Rule 2: new ISIN under a symbol someone holds.
	holder, err := security.Resolve(r.ctx, r.tx, security.NSESymbol, row.Symbol, r.date)
	switch {
	case err == nil:
		if r.correction {
			return 0, errNoCreate
		}
		cur, hasISIN, err := security.Current(r.ctx, r.tx, holder, security.ISIN, r.date)
		if err != nil {
			return 0, err
		}
		switch {
		case !hasISIN:
			if err := r.addLabel(holder, security.ISIN, row.ISIN); err != nil {
				return 0, err
			}
			if err := security.SetKind(r.ctx, r.tx, holder, security.KindFromISIN(row.ISIN)); err != nil {
				return 0, err
			}
			r.res.FirstISINs++
			return holder, r.ensureName(holder, row.Name)
		case r.today[cur]:
			return 0, fmt.Errorf("symbol %s carries two ISINs today (%s and %s)", row.Symbol, cur, row.ISIN)
		case security.Issuer(cur) == security.Issuer(row.ISIN):
			if err := security.CloseLabel(r.ctx, r.tx, holder, security.ISIN, r.date); err != nil {
				return 0, err
			}
			if err := r.addLabel(holder, security.ISIN, row.ISIN); err != nil {
				return 0, err
			}
			r.res.ISINChanges++
			return holder, r.ensureName(holder, row.Name)
		default:
			if err := r.release(holder); err != nil {
				return 0, err
			}
			r.res.TickerReuses++
		}
	case !errors.Is(err, security.ErrNotFound):
		return 0, err
	}

	// Rule 5 before rule 3: a listed rename of a security that just stopped trading.
	if id, ok, err := r.listedRename(row); err != nil || ok {
		return id, err
	}
	// Rule 3: new security.
	return r.create(row)
}

// listedRename (rule 5) handles a symbol nobody holds today that NSE's symbol-change
// list says replaced an old symbol. It is the same security when all of these hold:
//   - the list's effective date is within the window of today;
//   - the old symbol's security still holds it, isn't trading today, and last traded
//     within the window;
//   - if both sides have ISINs, they share the issuer code (so the list can never join
//     two different companies).
//
// Before 2011 the price files have no ISIN, so this is the only way such a rename is
// seen; afterwards rule 1 usually catches it first. A rename after a long suspension
// (e.g. a company relisted after insolvency) falls outside the window and stays two
// securities.
func (r *resolver) listedRename(row bhav.Row) (security.ID, bool, error) {
	if r.correction {
		return 0, false, nil
	}
	for _, ch := range r.renames[row.Symbol] {
		gap := r.date.DaysSince(ch.Effective)
		if gap < -r.window || gap > r.window || r.todaySymbols[ch.Old] {
			continue
		}
		old, err := security.Resolve(r.ctx, r.tx, security.NSESymbol, ch.Old, r.date)
		if errors.Is(err, security.ErrNotFound) {
			continue
		}
		if err != nil {
			return 0, false, err
		}
		var last sql.NullString
		if err := r.tx.QueryRowContext(r.ctx, `SELECT MAX(trade_date) FROM prices_daily WHERE security_id = ?`, int64(old)).Scan(&last); err != nil {
			return 0, false, err
		}
		if !last.Valid || r.date.DaysSince(pit.MustDate(last.String)) > r.window {
			continue
		}
		cur, hasISIN, err := security.Current(r.ctx, r.tx, old, security.ISIN, r.date)
		if err != nil {
			return 0, false, err
		}
		if row.ISIN != "" && hasISIN && security.Issuer(cur) != security.Issuer(row.ISIN) {
			continue
		}
		if err := r.ensureSymbol(old, row.Symbol); err != nil {
			return 0, false, err
		}
		r.res.ListedRenames++
		if row.ISIN != "" && cur != row.ISIN {
			if hasISIN {
				if err := security.CloseLabel(r.ctx, r.tx, old, security.ISIN, r.date); err != nil {
					return 0, false, err
				}
				r.res.ISINChanges++
			} else {
				r.res.FirstISINs++
				if err := security.SetKind(r.ctx, r.tx, old, security.KindFromISIN(row.ISIN)); err != nil {
					return 0, false, err
				}
			}
			if err := r.addLabel(old, security.ISIN, row.ISIN); err != nil {
				return 0, false, err
			}
		}
		return old, true, r.ensureName(old, row.Name)
	}
	return 0, false, nil
}

func (r *resolver) create(row bhav.Row) (security.ID, error) {
	if r.correction {
		return 0, errNoCreate
	}
	id, err := security.Create(r.ctx, r.tx, "first seen in bhavcopy "+r.date.String(), r.now)
	if err != nil {
		return 0, err
	}
	if err := r.addLabel(id, security.NSESymbol, row.Symbol); err != nil {
		return 0, err
	}
	if row.ISIN != "" {
		if err := r.addLabel(id, security.ISIN, row.ISIN); err != nil {
			return 0, err
		}
		if err := security.SetKind(r.ctx, r.tx, id, security.KindFromISIN(row.ISIN)); err != nil {
			return 0, err
		}
	}
	if err := r.ensureName(id, row.Name); err != nil {
		return 0, err
	}
	r.res.NewSecurities++
	return id, nil
}

// ensureSymbol makes sym the security's symbol from today, closing the old one (a
// rename) and taking it from a former holder that no longer trades.
func (r *resolver) ensureSymbol(id security.ID, sym string) error {
	cur, ok, err := security.Current(r.ctx, r.tx, id, security.NSESymbol, r.date)
	if err != nil {
		return err
	}
	if ok && cur == sym {
		return nil
	}
	if r.correction {
		return fmt.Errorf("symbol change %q → %q in a correction file: %w", cur, sym, errNoCreate)
	}
	other, err := security.Resolve(r.ctx, r.tx, security.NSESymbol, sym, r.date)
	switch {
	case err == nil && other != id:
		if err := r.release(other); err != nil {
			return err
		}
		r.res.TickerReuses++
	case err != nil && !errors.Is(err, security.ErrNotFound):
		return err
	}
	if ok {
		if err := security.CloseLabel(r.ctx, r.tx, id, security.NSESymbol, r.date); err != nil {
			return err
		}
		r.res.Renames++
	}
	return r.addLabel(id, security.NSESymbol, sym)
}

// release closes a former holder's symbol the day after its last trade, so the symbol
// can go to someone else. It refuses if the holder traded today.
func (r *resolver) release(holder security.ID) error {
	var last sql.NullString
	if err := r.tx.QueryRowContext(r.ctx, `SELECT MAX(trade_date) FROM prices_daily WHERE security_id = ? AND trade_date <= ?`,
		int64(holder), r.date.String()).Scan(&last); err != nil {
		return err
	}
	closeOn := r.date
	if last.Valid {
		if last.String == r.date.String() {
			return fmt.Errorf("security %d still trades today under this symbol", holder)
		}
		d, err := pit.ParseDate(last.String)
		if err != nil {
			return err
		}
		closeOn = d.AddDays(1)
	}
	return security.CloseLabel(r.ctx, r.tx, holder, security.NSESymbol, closeOn)
}

func (r *resolver) ensureName(id security.ID, name string) error {
	if name == "" {
		return nil
	}
	norm, err := security.Normalize(security.Name, name)
	if err != nil {
		return err
	}
	cur, ok, err := security.Current(r.ctx, r.tx, id, security.Name, r.date)
	if err != nil || (ok && cur == norm) {
		return err
	}
	if r.correction {
		return nil // names are descriptive; a correction file never changes them
	}
	if ok {
		if err := security.CloseLabel(r.ctx, r.tx, id, security.Name, r.date); err != nil {
			return err
		}
	}
	return r.addLabel(id, security.Name, norm)
}

func (r *resolver) addLabel(id security.ID, kind security.Kind, value string) error {
	return security.AddLabel(r.ctx, r.tx, security.Label{Security: id, Kind: kind, Value: value, ValidFrom: r.date}, r.now)
}
