// Package endings decides how each security that stopped trading ended, and what a
// holder is assumed to have received (Market/Lesson15). The evidence, tried in order:
//
//  1. NSE's delisted list (delisted.csv, up to Nov 2020): voluntary, compulsory or
//     liquidation, if its date falls in a window around the last trade.
//  2. A scheme notice (merger, amalgamation, arrangement) near the last trade: merged.
//  3. NSE's symbol-change list renames the last symbol after the last trade, and the
//     new symbol trades later (after a gap too long to be a plain rename): relisted.
//  4. The company is still on NSE's list of listed equities (same ISIN, or the same
//     symbol it still holds) but no longer trades: suspended.
//  5. Otherwise: unexplained.
//
// The value a holder got is a share of the last close per kind (config endings.values):
// a voluntary delisting or merger pays about the last price; the rest are assumed to
// pay nothing, because the shares can't be sold. "Unexplained" is counted, never
// quietly given a price.
package endings

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"github.com/AnkitSinha0/stockup/internal/pit"
)

// Kinds, as stored.
const (
	DelistedVoluntary  = "delisted_voluntary"
	DelistedCompulsory = "delisted_compulsory"
	Liquidated         = "liquidated"
	Merged             = "merged"
	Relisted           = "relisted"
	Suspended          = "suspended"
	Unexplained        = "unexplained"
)

// AllKinds lists every kind (config must give each a value).
var AllKinds = []string{DelistedVoluntary, DelistedCompulsory, Liquidated, Merged, Relisted, Suspended, Unexplained}

// Rules are the thresholds (config endings:).
type Rules struct {
	ActiveDays          int                // traded within this many days of the newest price file: still trading
	DelistingBeforeDays int                // a delisting dated up to this many days before the last trade still matches
	DelistingAfterDays  int                // ... or up to this many days after it (suspensions often come first)
	SchemeWindowDays    int                // a scheme notice within this many days of the last trade
	Values              map[string]float64 // kind → share of the last close a holder got
}

// Summary of a build.
type Summary struct {
	Securities int            // with prices
	Ended      int            // stopped trading
	ByKind     map[string]int // endings per kind
}

type held struct {
	id        int64
	lastDate  string
	lastClose float64
	lastSym   string
	symbols   []string
	isin      string // newest ISIN, if any
	symOpen   bool   // still holds lastSym (no later security took it)
}

// Build rebuilds security_endings in one transaction.
func Build(ctx context.Context, db *sql.DB, r Rules) (Summary, error) {
	sum := Summary{ByKind: map[string]int{}}
	var newest sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT MAX(trade_date) FROM price_files`).Scan(&newest); err != nil || !newest.Valid {
		return sum, fmt.Errorf("no prices stored: %v", err)
	}
	secs, err := load(ctx, db)
	if err != nil {
		return sum, err
	}
	sum.Securities = len(secs)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return sum, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM security_endings`); err != nil {
		return sum, err
	}
	end := pit.MustDate(newest.String)
	for _, s := range secs {
		if end.DaysSince(pit.MustDate(s.lastDate)) <= r.ActiveDays {
			continue
		}
		kind, event, successor, evidence, err := decide(ctx, tx, s, r)
		if err != nil {
			return sum, err
		}
		value, ok := r.Values[kind]
		if !ok {
			return sum, fmt.Errorf("endings.values has no value for %q", kind)
		}
		var ev, succ any
		if event != "" {
			ev = event
		}
		if successor != 0 {
			succ = successor
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO security_endings(security_id, last_trade_date, last_close, last_symbol, kind,
			terminal_ratio, event_date, successor_id, evidence) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.id, s.lastDate, s.lastClose, s.lastSym, kind, value, ev, succ, evidence); err != nil {
			return sum, err
		}
		sum.Ended++
		sum.ByKind[kind]++
	}
	return sum, tx.Commit()
}

func decide(ctx context.Context, tx *sql.Tx, s held, r Rules) (kind, event string, successor int64, evidence string, err error) {
	last := pit.MustDate(s.lastDate)
	from, to := last.AddDays(-r.DelistingBeforeDays).String(), last.AddDays(r.DelistingAfterDays).String()

	// 1. NSE's delisted list, under any symbol the security held.
	for _, sym := range s.symbols {
		var d, k, text string
		err = tx.QueryRowContext(ctx, `SELECT delisted_date, kind, kind_text FROM delistings
			WHERE symbol = ? AND delisted_date BETWEEN ? AND ? ORDER BY delisted_date LIMIT 1`, sym, from, to).Scan(&d, &k, &text)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return
		}
		ev := fmt.Sprintf("NSE delisted list: %s %q on %s", sym, text, d)
		switch k {
		case "voluntary":
			return DelistedVoluntary, d, 0, ev, nil
		case "compulsory":
			return DelistedCompulsory, d, 0, ev, nil
		case "liquidation":
			return Liquidated, d, 0, ev, nil
		}
		return Unexplained, d, 0, ev + " (type not recognised)", nil
	}

	// 2. A scheme notice near the last trade.
	var ex, purpose string
	err = tx.QueryRowContext(ctx, `SELECT n.ex_date, n.purpose FROM corp_notices n JOIN corp_actions a USING (notice_id)
		WHERE n.security_id = ? AND a.kind = 'scheme' AND n.ex_date BETWEEN ? AND ? ORDER BY n.ex_date DESC LIMIT 1`,
		s.id, last.AddDays(-r.SchemeWindowDays).String(), last.AddDays(r.SchemeWindowDays).String()).Scan(&ex, &purpose)
	switch {
	case err == nil:
		return Merged, ex, 0, fmt.Sprintf("scheme notice %q, ex-date %s", purpose, ex), nil
	case err != sql.ErrNoRows:
		return
	}

	// 3. Renamed later and trading again under the new symbol.
	var newSym, eff string
	var succ sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT c.new_symbol, c.effective_date,
		(SELECT i.security_id FROM security_identifiers i WHERE i.kind = 'nse_symbol' AND i.value = c.new_symbol
		   AND i.valid_from >= c.effective_date ORDER BY i.valid_from LIMIT 1)
		FROM symbol_changes c WHERE c.old_symbol = ? AND c.effective_date > ? ORDER BY c.effective_date LIMIT 1`,
		s.lastSym, s.lastDate).Scan(&newSym, &eff, &succ)
	switch {
	case err == nil && succ.Valid && succ.Int64 != s.id:
		return Relisted, eff, succ.Int64, fmt.Sprintf("NSE symbol-change list: %s → %s on %s, trading again", s.lastSym, newSym, eff), nil
	case err != nil && err != sql.ErrNoRows:
		return
	}

	// 4. Still listed but not trading.
	var listedISIN string
	err = tx.QueryRowContext(ctx, `SELECT isin FROM listed_equities WHERE symbol = ?`, s.lastSym).Scan(&listedISIN)
	switch {
	case err == nil && s.symOpen && (s.isin == "" || s.isin == listedISIN):
		return Suspended, "", 0, fmt.Sprintf("still on NSE's listed-equities list as %s, no trade since %s", s.lastSym, s.lastDate), nil
	case err != nil && err != sql.ErrNoRows:
		return
	}
	return Unexplained, "", 0, "no delisting, scheme, rename or listing record found", nil
}

func load(ctx context.Context, db *sql.DB) ([]held, error) {
	rows, err := db.QueryContext(ctx, `SELECT p.security_id, p.trade_date, p.close FROM prices_daily p
		JOIN (SELECT security_id, MAX(trade_date) d FROM prices_daily GROUP BY security_id) m
		  ON m.security_id = p.security_id AND m.d = p.trade_date
		ORDER BY p.security_id, p.raw_file_id`)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*held{}
	for rows.Next() {
		s := &held{}
		if err := rows.Scan(&s.id, &s.lastDate, &s.lastClose); err != nil {
			rows.Close()
			return nil, err
		}
		byID[s.id] = s // a corrected file's row (higher raw_file_id) wins
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	labels, err := db.QueryContext(ctx, `SELECT security_id, kind, value, valid_from, valid_to FROM security_identifiers
		WHERE kind IN ('nse_symbol', 'isin') ORDER BY security_id, valid_from`)
	if err != nil {
		return nil, err
	}
	defer labels.Close()
	for labels.Next() {
		var id int64
		var kind, value, from string
		var to sql.NullString
		if err := labels.Scan(&id, &kind, &value, &from, &to); err != nil {
			return nil, err
		}
		s := byID[id]
		if s == nil {
			continue
		}
		switch kind {
		case "isin":
			s.isin = value
		case "nse_symbol":
			s.symbols = append(s.symbols, value)
			if from <= s.lastDate && (!to.Valid || to.String > s.lastDate) {
				s.lastSym, s.symOpen = value, !to.Valid
			}
		}
	}
	if err := labels.Err(); err != nil {
		return nil, err
	}
	out := make([]held, 0, len(byID))
	for _, s := range byID {
		if s.lastSym == "" && len(s.symbols) > 0 {
			s.lastSym = s.symbols[len(s.symbols)-1]
		}
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out, nil
}
