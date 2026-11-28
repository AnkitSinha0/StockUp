// Package returns turns raw prices plus corporate actions into what a holder really
// earned each day (Market/Lesson13):
//
//	total return = (close × share factor + dividend) ÷ previous close − 1
//
// where share factor is how the number of shares held changed on an ex-date (2 after a
// 1:1 bonus) and the dividend is cash per share held before it.
//
// Build has two steps, both rebuilt from scratch on every run:
//
//  1. adjustments: one row per security and ex-date, from the corporate-action notices.
//     If NSE reworded a notice, the most recent wording of each kind of action wins.
//     A share-count action is checked against the price: on a 1:1 bonus the stock
//     must open near half its previous close. If it moved as if nothing happened, the
//     action is marked "mismatch" and not applied. A dividend larger than half the
//     price is treated as unknown (usually a percentage typed as rupees).
//  2. returns_daily: one row per security per trading day after its first, with flags
//     for what couldn't be handled (unknown dividend, rights or scheme, long gap, a big
//     move nothing explains).
package returns

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/AnkitSinha0/stockup/internal/pit"
)

// Flag bits on returns_daily.flags.
const (
	FlagDividendUnknown = 1 << iota // a dividend of unknown amount went ex in this period
	FlagUnadjusted                  // rights, scheme, or a share-count action that failed its price check
	FlagGap                         // the stock hadn't traded for more than Rules.GapDays
	FlagJump                        // a big move that no applied action explains
)

// Rules are the thresholds (config returns:).
type Rules struct {
	CheckTolerance     float64 // confirmed if open ÷ prev close is within this (e.g. 0.25 = ±25%) of what the action implies
	MinCheckableFactor float64 // share factors closer to 1 than this (e.g. 1.1) can't be told from a normal day
	GapDays            int     // calendar days without trading before a return is flagged
	JumpRatio          float64 // a day's (1 + return) above this or below its inverse, unexplained, is flagged
	MaxDividendShare   float64 // a dividend above this share of the previous close is treated as unknown, unless the open confirms it

	// Inferring splits and bonuses where no notices exist (before NSE's bundle archive).
	InferBefore     string    // YYYY-MM-DD: days before this are inferred (pr_bundle.start_date)
	InferAfter      bool      // also infer later, on days no share-count/scheme/rights notice covers (NSE's bc file misses some splits)
	InferFactors    []float64 // share factors to look for, e.g. 2 (1:1 bonus, ₹10 → ₹5 split), 5, 10
	InferMaxOpen    float64   // the open must be below this share of the previous close (e.g. 0.75)
	InferTolerance  float64   // open × factor must be within this of the previous close (e.g. 0.08 = ±8%)
	InferCloseRange float64   // and the day's close too, more loosely (e.g. 0.25)
	InferMinPrice   float64   // previous close at least this (₹): below, one 5-paise tick is too coarse (₹0.10 → ₹0.05 looks like a 1:1 bonus)
	OpenMinute      int       // market open (IST minute of day): when an inferred action became known
}

// Summary of a build.
type Summary struct {
	Securities, Returns                 int
	Adjustments, ShareFactor, Dividends int
	DividendUnknown, DividendTooBig     int
	DividendBigConfirmed                int // dividends above max_dividend_share kept because the ex-date open shows them
	Confirmed, ExchangeFlag, Mismatch   int
	Ambiguous, NoPrice, Unadjusted      int
	Superseded                          int // actions dropped because NSE moved their ex-date
	Inferred                            int // splits/bonuses found from prices alone (before the bundle archive)
	InferredAfter                       int // of those, on or after the archive's start (no notice covered the day)
	SchemeValue                         int // demerger-style schemes treated as value-neutral on the ex-date
	Gaps, Jumps                         int
}

type priceRow struct {
	date        string
	open, close float64
}

type action struct {
	exDate, kind            string
	amount                  sql.NullInt64
	newShares, heldShares   sql.NullInt64
	fromFV, toFV            sql.NullInt64
	firstSeen               string
	noticeLastSeen          string
	purpose                 string
	noticeAvailable, notice int64
}

type adjustment struct {
	exDate          string
	shareFactor     float64
	dividend        sql.NullInt64
	dividendUnknown bool
	unadjusted      []string
	status          string
	observed        sql.NullFloat64
	applied         bool
	availableAt     int64
	source          string // "notice" or "inferred"
}

// Build rebuilds adjustments and returns_daily in one transaction.
func Build(ctx context.Context, db *sql.DB, r Rules, log func(string, ...any)) (Summary, error) {
	var sum Summary
	acts, err := loadActions(ctx, db)
	if err != nil {
		return sum, err
	}
	flags, err := loadFlags(ctx, db)
	if err != nil {
		return sum, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return sum, err
	}
	defer tx.Rollback()
	// The date index is dropped for the bulk insert and rebuilt in one sorted pass at
	// the end (same definition as migration 0006), which is much faster than updating
	// it 8 million times.
	for _, q := range []string{"DROP INDEX IF EXISTS returns_daily_date", "DELETE FROM returns_daily", "DELETE FROM adjustments"} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return sum, err
		}
	}
	insAdj, err := tx.PrepareContext(ctx, `INSERT INTO adjustments(security_id, ex_date, share_factor, dividend_paise, dividend_unknown,
		unadjusted, source, check_status, observed_ratio, applied, available_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return sum, err
	}
	defer insAdj.Close()
	insRet := &batch{ctx: ctx, tx: tx, head: `INSERT INTO returns_daily(security_id, trade_date, prev_date, price_return, total_return, flags) VALUES `, cols: 6}

	// Prices stream in security order; each security is handled when its rows end, so
	// only one security's history is in memory at a time.
	process := func(id int64, prices []priceRow) error {
		adjs := adjustmentsFor(prices, acts[id], flags[id], r, &sum)
		if r.InferBefore != "" {
			var added []adjustment
			before := len(adjs)
			divs := map[string]float64{} // rupees per share by ex-date, from notices
			for _, a := range adjs {
				if a.dividend.Valid {
					divs[a.exDate] = float64(a.dividend.Int64) / 100
				}
			}
			adjs, added = merge(adjs, inferred(prices, divs, r))
			sum.Adjustments += len(adjs) - before // a folded one isn't a new row
			for _, a := range added {
				sum.Inferred++
				if a.exDate >= r.InferBefore {
					sum.InferredAfter++
				}
			}
		}
		for _, a := range adjs {
			var unadj any
			if len(a.unadjusted) > 0 {
				unadj = strings.Join(a.unadjusted, ",")
			}
			var div any
			if a.dividend.Valid {
				div = a.dividend.Int64
			}
			var obs any
			if a.observed.Valid {
				obs = a.observed.Float64
			}
			if _, err := insAdj.ExecContext(ctx, id, a.exDate, a.shareFactor, div, b2i(a.dividendUnknown), unadj, a.source, a.status, obs, b2i(a.applied), a.availableAt); err != nil {
				return fmt.Errorf("security %d ex %s: %w", id, a.exDate, err)
			}
		}
		if err := writeReturns(ctx, insRet, id, prices, adjs, r, &sum); err != nil {
			return err
		}
		sum.Securities++
		return nil
	}

	rows, err := tx.QueryContext(ctx, `SELECT security_id, trade_date, open, close FROM prices_daily ORDER BY security_id, trade_date, raw_file_id`)
	if err != nil {
		return sum, err
	}
	defer rows.Close()
	var (
		cur    int64 = -1
		series []priceRow
	)
	for rows.Next() {
		var id int64
		var p priceRow
		if err := rows.Scan(&id, &p.date, &p.open, &p.close); err != nil {
			return sum, err
		}
		if id != cur {
			if cur >= 0 {
				if err := process(cur, series); err != nil {
					return sum, err
				}
			}
			cur, series = id, series[:0]
		}
		// A corrected file for a day adds a second row; the later raw file wins.
		if n := len(series); n > 0 && series[n-1].date == p.date {
			series[n-1] = p
			continue
		}
		series = append(series, p)
	}
	if err := rows.Err(); err != nil {
		return sum, err
	}
	if cur >= 0 {
		if err := process(cur, series); err != nil {
			return sum, err
		}
	}
	rows.Close()
	if err := insRet.flush(); err != nil {
		return sum, err
	}
	if _, err := tx.ExecContext(ctx, `CREATE INDEX returns_daily_date ON returns_daily(trade_date)`); err != nil {
		return sum, err
	}
	if log != nil {
		log("%d securities, %d daily returns", sum.Securities, sum.Returns)
	}
	if err := tx.Commit(); err != nil {
		return sum, err
	}
	return sum, nil
}

// superseded drops actions whose ex-date NSE moved: a later notice for the same kind of
// action, first listed after this one stopped being listed, names a different ex-date
// within RescheduleDays (MURLIIND 2010: split notice for 11 Mar, replaced by one for
// 18 Mar, the day the price really fell to a fifth).
func superseded(acts []action, sum *Summary) []action {
	var out []action
	for _, a := range acts {
		gone := false
		if a.noticeLastSeen < a.exDate {
			for _, b := range acts {
				if sameAction(a, b) && b.exDate != a.exDate && b.firstSeen > a.noticeLastSeen &&
					abs(pit.MustDate(b.exDate).DaysSince(pit.MustDate(a.exDate))) <= rescheduleDays {
					gone = true
					break
				}
			}
		}
		if gone {
			sum.Superseded++
			continue
		}
		out = append(out, a)
	}
	return out
}

// rescheduleDays: how far a replacement notice's ex-date may be from the original.
const rescheduleDays = 60

// sameAction: b describes the same action as a (only the ex-date may differ). Without
// this, a company's 2nd and 3rd interim dividends a few weeks apart would look like one
// rescheduled dividend (seen in 2011). Dividends without amounts must have identical text.
func sameAction(a, b action) bool {
	if a.kind != b.kind || a.newShares != b.newShares || a.heldShares != b.heldShares ||
		a.fromFV != b.fromFV || a.toFV != b.toFV || a.amount != b.amount {
		return false
	}
	return a.kind != "dividend" || a.amount.Valid || a.purpose == b.purpose
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// adjustmentsFor merges a security's actions per ex-date and checks them against prices
// and NSE's ex-date flags (flags: trade date → flag such as "XB").
func adjustmentsFor(prices []priceRow, acts []action, flags map[string]string, r Rules, sum *Summary) []adjustment {
	byDate := map[string][]action{}
	for _, a := range superseded(acts, sum) {
		byDate[a.exDate] = append(byDate[a.exDate], a)
	}
	dates := make([]string, 0, len(byDate))
	for d := range byDate {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	var out []adjustment
	for _, d := range dates {
		// Per kind, keep the actions of the most recently seen notice that has that kind.
		latest := map[string]action{}
		for _, a := range byDate[d] {
			if l, ok := latest[a.kind]; !ok || a.noticeLastSeen > l.noticeLastSeen || (a.noticeLastSeen == l.noticeLastSeen && a.notice > l.notice) {
				latest[a.kind] = a
			}
		}
		adj := adjustment{exDate: d, shareFactor: 1, source: "notice"}
		var chosen []action
		for _, a := range byDate[d] {
			if l := latest[a.kind]; l.notice == a.notice {
				chosen = append(chosen, a)
			}
		}
		for _, a := range chosen {
			if a.noticeAvailable > adj.availableAt {
				adj.availableAt = a.noticeAvailable
			}
			switch a.kind {
			case "bonus":
				adj.shareFactor *= float64(a.heldShares.Int64+a.newShares.Int64) / float64(a.heldShares.Int64)
			case "split", "consolidation":
				adj.shareFactor *= float64(a.fromFV.Int64) / float64(a.toFV.Int64)
			case "dividend":
				if a.amount.Valid {
					adj.dividend.Int64 += a.amount.Int64
					adj.dividend.Valid = true
				} else {
					adj.dividendUnknown = true
				}
			case "rights", "scheme", "unparsed":
				adj.unadjusted = appendOnce(adj.unadjusted, a.kind)
			}
		}
		if adj.shareFactor == 1 && !adj.dividend.Valid && !adj.dividendUnknown && len(adj.unadjusted) == 0 {
			continue
		}
		t, p := priceAround(prices, d)
		adj.status, adj.applied = "not_checked", true
		hasBonus := false
		for _, a := range chosen {
			hasBonus = hasBonus || a.kind == "bonus"
		}
		// A demerger-style scheme: the price falls because holders receive shares of a
		// spun-off company. Treat the drop as value passed to the holder (the usual
		// approximation; the new shares list weeks later). Seen in 2010–11: DALMIACEM,
		// WEIZMANIND, MID-DAY opened at ⅓, ⅖, ⅕ of the previous close.
		schemeValued := false
		if adj.shareFactor == 1 && contains(adj.unadjusted, "scheme") && t >= 0 && p >= 0 {
			if obs := prices[t].open / prices[p].close; obs < r.InferMaxOpen {
				adj.shareFactor, adj.status, schemeValued = 1/obs, "scheme_value", true
				adj.observed = sql.NullFloat64{Float64: obs, Valid: true}
				adj.unadjusted = remove(adj.unadjusted, "scheme")
				sum.SchemeValue++
			}
		}
		if adj.shareFactor != 1 && !schemeValued {
			sum.ShareFactor++
			switch {
			case t < 0 || p < 0:
				adj.status = "no_price"
			case hasBonus && strings.Contains(flags[prices[t].date], "B"):
				// NSE flagged the first trading day on/after the ex-date as ex-bonus.
				adj.status = "exchange_flag"
				adj.observed = sql.NullFloat64{Float64: prices[t].open / prices[p].close, Valid: true}
			default:
				obs := prices[t].open / prices[p].close
				adj.observed = sql.NullFloat64{Float64: obs, Valid: true}
				d1 := math.Abs(math.Log(obs * adj.shareFactor))
				d0 := math.Abs(math.Log(obs))
				switch {
				case math.Abs(math.Log(adj.shareFactor)) < math.Log(r.MinCheckableFactor):
					adj.status = "ambiguous"
				case d1 <= math.Log(1+r.CheckTolerance) && d1 < d0:
					adj.status = "confirmed"
				case d0 < d1:
					adj.status, adj.applied = "mismatch", false
				default:
					adj.status = "ambiguous"
				}
			}
			switch adj.status {
			case "confirmed":
				sum.Confirmed++
			case "exchange_flag":
				sum.ExchangeFlag++
			case "mismatch":
				sum.Mismatch++
			case "ambiguous":
				sum.Ambiguous++
			case "no_price":
				sum.NoPrice++
			}
		}
		if div := float64(adj.dividend.Int64) / 100; adj.dividend.Valid && p >= 0 && div > r.MaxDividendShare*prices[p].close {
			// Usually a misread (paise, or a percentage of face value). But a company
			// can pay out most of its value: MAJESCO paid ₹974 on a ₹985.65 close in Dec
			// 2020 after selling its US business. If the ex-date open is the previous
			// close minus the dividend (within check_tolerance), the price confirms it.
			left := (prices[p].close - div) / prices[p].close
			if t >= 0 && left > 0 && math.Abs(math.Log(prices[t].open/prices[p].close/left)) <= math.Log(1+r.CheckTolerance) {
				sum.DividendBigConfirmed++
			} else {
				adj.dividend = sql.NullInt64{}
				adj.dividendUnknown = true
				sum.DividendTooBig++
			}
		}
		if adj.dividend.Valid {
			sum.Dividends++
		}
		if adj.dividendUnknown {
			sum.DividendUnknown++
		}
		if len(adj.unadjusted) > 0 {
			sum.Unadjusted++
		}
		sum.Adjustments++
		out = append(out, adj)
	}
	return out
}

// inferred finds splits and bonuses from prices alone, for days before r.InferBefore
// and, with r.InferAfter, for later days too (merge then drops any a notice covers).
//
// Why it is safe: NSE's daily price bands (at most 20% for most stocks) mean a stock
// can't normally open more than 25% below its previous close. When it does, lands
// near a standard ratio of it (½ for a 1:1 bonus or a ₹10 → ₹5 split, ⅕, 1/10, ...)
// and closes near that level too, a corporate action is the explanation. Dividends
// can't be inferred this way (too small), so those years carry price-only returns
// for dividends. Validated against the real notices of 2010 onwards (DECISIONS.md).
//
// A dividend listed for the same day comes off the previous close first: STAR (Strides)
// paid ₹500 on an ₹882.30 close in Dec 2013 and opened at ₹351, which is the dividend,
// not a split.
func inferred(prices []priceRow, divs map[string]float64, r Rules) []adjustment {
	var out []adjustment
	for i := 1; i < len(prices) && (r.InferAfter || prices[i].date < r.InferBefore); i++ {
		prev, cur := prices[i-1].close, prices[i]
		if prev < r.InferMinPrice {
			continue
		}
		if d := divs[cur.date]; d > 0 && d < prev {
			prev -= d
		}
		obs := cur.open / prev
		if obs >= r.InferMaxOpen {
			continue
		}
		// The nearest standard factor to the open or the close (the first trade of the
		// day is sometimes far off: CAMLIN 2008 opened 15% away, closed within 3%).
		closeObs := cur.close / prev
		best, bestDist := 0.0, math.Inf(1)
		for _, f := range r.InferFactors {
			d := math.Min(math.Abs(math.Log(obs*f)), math.Abs(math.Log(closeObs*f)))
			if d < bestDist {
				best, bestDist = f, d
			}
		}
		wide := math.Log(1 + r.InferCloseRange)
		if bestDist > math.Log(1+r.InferTolerance) || math.Abs(math.Log(obs*best)) > wide || math.Abs(math.Log(closeObs*best)) > wide {
			continue
		}
		at, _ := pit.ParseDate(cur.date)
		// Known from the ex-date's open: the opening price itself shows it.
		out = append(out, adjustment{exDate: cur.date, shareFactor: best, status: "confirmed", applied: true,
			observed: sql.NullFloat64{Float64: obs, Valid: true}, availableAt: pit.ToUnix(at.At(r.OpenMinute)), source: "inferred"})
	}
	return out
}

// merge adds inferred adjustments that aren't within inferGuardDays of a notice that
// already explains a price change: a share-count action (applied or not), a scheme or
// a rights issue. (The first 2010 bundles list late-2009 ex-dates; a split NSE did list
// must not be counted twice.) A dividend-only notice doesn't block: NSE's bc file can
// list a stock's dividend and miss its split (SHRIRAMFIN, Jan 2025). An inferred split
// on the very day of a dividend notice is folded into it, one row per ex-date. added
// lists the inferred adjustments kept; out stays in date order.
func merge(notices, inf []adjustment) (out, added []adjustment) {
	out = append([]adjustment(nil), notices...)
	for _, a := range inf {
		clash, same := false, -1
		for i, n := range notices {
			if n.exDate == a.exDate {
				same = i
			}
			explains := n.shareFactor != 1 || len(n.unadjusted) > 0 || n.status == "mismatch"
			if explains && abs(pit.MustDate(n.exDate).DaysSince(pit.MustDate(a.exDate))) <= inferGuardDays {
				clash = true
				break
			}
		}
		switch {
		case clash:
		case same >= 0:
			n := &out[same]
			n.shareFactor, n.status, n.applied, n.observed, n.source = a.shareFactor, a.status, a.applied, a.observed, a.source
			n.availableAt = max(n.availableAt, a.availableAt) // the factor is known only from the open
			added = append(added, *n)
		default:
			out = append(out, a)
			added = append(added, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].exDate < out[j].exDate })
	return out, added
}

const inferGuardDays = 10

// priceAround returns the index of the first trading day on or after d, and of the
// trading day before it (-1 when missing).
func priceAround(prices []priceRow, d string) (t, p int) {
	t = sort.Search(len(prices), func(i int) bool { return prices[i].date >= d })
	if t == len(prices) {
		return -1, -1
	}
	return t, t - 1
}

// batch inserts rows many at a time (one statement per batchRows rows), which is much
// faster in SQLite than one statement per row.
type batch struct {
	ctx  context.Context
	tx   *sql.Tx
	head string
	cols int
	args []any
}

const batchRows = 400

func (b *batch) add(vals ...any) error {
	b.args = append(b.args, vals...)
	if len(b.args) >= batchRows*b.cols {
		return b.flush()
	}
	return nil
}

func (b *batch) flush() error {
	if len(b.args) == 0 {
		return nil
	}
	n := len(b.args) / b.cols
	row := "(" + strings.Repeat("?, ", b.cols-1) + "?)"
	q := b.head + strings.Repeat(row+", ", n-1) + row
	_, err := b.tx.ExecContext(b.ctx, q, b.args...)
	b.args = b.args[:0]
	return err
}

func writeReturns(ctx context.Context, ins *batch, id int64, prices []priceRow, adjs []adjustment, r Rules, sum *Summary) error {
	k := 0
	for i := 1; i < len(prices); i++ {
		prev, cur := prices[i-1], prices[i]
		factor, div, flags := 1.0, 0.0, 0
		explained := false
		for k < len(adjs) && adjs[k].exDate <= cur.date {
			a := adjs[k]
			k++
			if a.exDate <= prev.date {
				continue // before this security's first day (or a stale notice)
			}
			if a.applied {
				factor *= a.shareFactor
				if a.shareFactor != 1 {
					explained = true
				}
				if a.status == "scheme_value" {
					flags |= FlagUnadjusted // an approximation: the spun-off shares' real value isn't known yet
				}
			} else {
				flags |= FlagUnadjusted
			}
			if a.dividend.Valid {
				div += float64(a.dividend.Int64) / 100
			}
			if a.dividendUnknown {
				flags |= FlagDividendUnknown
			}
			if len(a.unadjusted) > 0 {
				flags |= FlagUnadjusted
				explained = true // a scheme or rights issue can move the price a lot
			}
		}
		price := cur.close*factor/prev.close - 1
		total := (cur.close*factor+div)/prev.close - 1
		if days := pit.MustDate(cur.date).DaysSince(pit.MustDate(prev.date)); days > r.GapDays {
			flags |= FlagGap
			sum.Gaps++
		}
		if !explained && flags&FlagGap == 0 && (1+total > r.JumpRatio || 1+total < 1/r.JumpRatio) {
			flags |= FlagJump
			sum.Jumps++
		}
		if err := ins.add(id, cur.date, prev.date, price, total, flags); err != nil {
			return fmt.Errorf("return %d %s: %w", id, cur.date, err)
		}
		sum.Returns++
	}
	return nil
}

func loadActions(ctx context.Context, db *sql.DB) (map[int64][]action, error) {
	// A notice whose text says it was cancelled carries no action.
	rows, err := db.QueryContext(ctx, `SELECT n.security_id, n.notice_id, n.ex_date, n.first_seen, n.last_seen, n.available_at, n.purpose,
		a.kind, a.amount_paise, a.new_shares, a.held_shares, a.from_fv_paise, a.to_fv_paise
		FROM corp_actions a JOIN corp_notices n USING (notice_id)
		WHERE n.security_id IS NOT NULL AND n.purpose NOT LIKE '%CANCEL%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[int64][]action{}
	for rows.Next() {
		var id int64
		var a action
		if err := rows.Scan(&id, &a.notice, &a.exDate, &a.firstSeen, &a.noticeLastSeen, &a.noticeAvailable, &a.purpose,
			&a.kind, &a.amount, &a.newShares, &a.heldShares, &a.fromFV, &a.toFV); err != nil {
			return nil, err
		}
		m[id] = append(m[id], a)
	}
	return m, rows.Err()
}

// loadFlags reads NSE's ex-date flags: security → trade date → flag.
func loadFlags(ctx context.Context, db *sql.DB) (map[int64]map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT security_id, trade_date, flag FROM ex_flags`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[int64]map[string]string{}
	for rows.Next() {
		var id int64
		var d, f string
		if err := rows.Scan(&id, &d, &f); err != nil {
			return nil, err
		}
		if m[id] == nil {
			m[id] = map[string]string{}
		}
		m[id][d] = f
	}
	return m, rows.Err()
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func remove(s []string, v string) []string {
	var out []string
	for _, x := range s {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

func appendOnce(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
