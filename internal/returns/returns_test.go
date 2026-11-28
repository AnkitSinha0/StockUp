package returns

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnkitSinha0/stockup/internal/security"
	"github.com/AnkitSinha0/stockup/internal/store"
)

var rules = Rules{CheckTolerance: 0.25, MinCheckableFactor: 1.1, GapDays: 30, JumpRatio: 1.5, MaxDividendShare: 0.5}

type env struct {
	t   *testing.T
	ctx context.Context
	db  *sql.DB
	raw int64
	nid int64
}

func setup(t *testing.T) *env {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, ctx: ctx, db: db}
	e.exec(`INSERT INTO raw_files(id, source, logical_key, version, rel_path, sha256, size_bytes, fetched_at)
		VALUES (1, 'x', 'k', 1, 'x/k', ?, 1, 1)`, strings.Repeat("a", 64))
	e.exec(`INSERT INTO price_files(raw_file_id, trade_date, format, parser_version, available_at, available_estimated,
		rows_total, rows_kept, rows_bad_kept, ingested_at) VALUES (1, '2020-01-02', 'legacy', 1, 1, 0, 1, 1, 0, 1)`)
	return e
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

// stock creates a security with "date open close" price rows.
func (e *env) stock(rows ...string) int64 {
	e.t.Helper()
	id, err := security.Create(e.ctx, e.db, "test", time.Unix(1, 0))
	if err != nil {
		e.t.Fatal(err)
	}
	for _, r := range rows {
		var d string
		var o, c float64
		fmt.Sscan(r, &d, &o, &c)
		hi, lo := math.Max(o, c), math.Min(o, c)
		e.exec(`INSERT INTO prices_daily(security_id, trade_date, raw_file_id, series, open, high, low, close, volume, turnover, available_at)
			VALUES (?, ?, 1, 'EQ', ?, ?, ?, ?, 1, 1, 1)`, int64(id), d, o, hi, lo, c)
	}
	return int64(id)
}

// notice adds a notice and its parsed action: kind with ints (new, held), (from, to) or amount.
func (e *env) notice(sec int64, ex, firstSeen, lastSeen, kind string, a, b int64) {
	e.t.Helper()
	e.nid++
	e.exec(`INSERT INTO corp_notices(notice_id, symbol, ex_date, purpose, security_id, first_seen, first_raw_file_id, available_at, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, 1, 1, ?)`, e.nid, fmt.Sprint("S", sec), ex, fmt.Sprint(kind, e.nid), sec, firstSeen, lastSeen)
	switch kind {
	case "bonus":
		e.exec(`INSERT INTO corp_actions(notice_id, seq, kind, new_shares, held_shares, part, parser_version) VALUES (?, 1, 'bonus', ?, ?, '', 1)`, e.nid, a, b)
	case "split":
		e.exec(`INSERT INTO corp_actions(notice_id, seq, kind, from_fv_paise, to_fv_paise, part, parser_version) VALUES (?, 1, 'split', ?, ?, '', 1)`, e.nid, a, b)
	case "dividend":
		var amt any
		if a > 0 {
			amt = a
		}
		e.exec(`INSERT INTO corp_actions(notice_id, seq, kind, amount_paise, part, parser_version) VALUES (?, 1, 'dividend', ?, '', 1)`, e.nid, amt)
	}
}

func (e *env) ret(sec int64, day string) (total float64, flags int) {
	e.t.Helper()
	if err := e.db.QueryRow(`SELECT total_return, flags FROM returns_daily WHERE security_id = ? AND trade_date = ?`, sec, day).Scan(&total, &flags); err != nil {
		e.t.Fatalf("return %d %s: %v", sec, day, err)
	}
	return
}

func (e *env) status(sec int64, ex string) string {
	var s string
	e.db.QueryRow(`SELECT check_status FROM adjustments WHERE security_id = ? AND ex_date = ?`, sec, ex).Scan(&s)
	return s
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestInferenceAndSchemes(t *testing.T) {
	e := setup(t)
	r := rules
	r.InferBefore, r.InferFactors, r.InferMaxOpen, r.InferTolerance, r.InferCloseRange, r.OpenMinute = "2010-01-04", []float64{2, 5, 10}, 0.75, 0.08, 0.25, 555
	// 2007, no notices: a ₹10 → ₹5 split shows as an open at half the previous close.
	split := e.stock("2007-03-01 200 200", "2007-03-02 101 102")
	// A real 40% crash (no standard ratio near 0.6): not a split, flagged as a jump.
	crash := e.stock("2007-03-01 100 100", "2007-03-02 60 58")
	// With InferAfter off, the price alone isn't used after 2010: the same split shape
	// without a notice stays unadjusted (and flagged).
	late := e.stock("2011-03-01 200 200", "2011-03-02 101 102")
	// A demerger: scheme notice, open at a third.
	demerger := e.stock("2010-09-23 300 300", "2010-09-24 101 104")
	e.nid++
	e.exec(`INSERT INTO corp_notices(notice_id, symbol, ex_date, purpose, security_id, first_seen, first_raw_file_id, available_at, last_seen)
		VALUES (?, 'DM', '2010-09-24', 'SCHEME OF ARRANGEMENT', ?, '2010-09-10', 1, 1, '2010-09-24')`, e.nid, demerger)
	e.exec(`INSERT INTO corp_actions(notice_id, seq, kind, part, parser_version) VALUES (?, 1, 'scheme', 'SCHEME OF ARRANGEMENT', 1)`, e.nid)

	s, err := Build(e.ctx, e.db, r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := e.ret(split, "2007-03-02"); !near(got, 0.02) {
		t.Errorf("inferred split: return %v, want 0.02", got)
	}
	var src string
	e.db.QueryRow(`SELECT source FROM adjustments WHERE security_id = ?`, split).Scan(&src)
	if src != "inferred" || s.Inferred != 1 {
		t.Errorf("source %q, inferred %d", src, s.Inferred)
	}
	if got, f := e.ret(crash, "2007-03-02"); !near(got, -0.42) || f&FlagJump == 0 {
		t.Errorf("crash: %v flags %d", got, f)
	}
	if got, f := e.ret(late, "2011-03-02"); !near(got, -0.49) || f&FlagJump == 0 {
		t.Errorf("post-2010 gap without notice: %v flags %d", got, f)
	}
	// Value-neutral at the open: return = close ÷ open − 1.
	if got, f := e.ret(demerger, "2010-09-24"); math.Abs(got-(104.0/101-1)) > 1e-9 || f&FlagUnadjusted == 0 || e.status(demerger, "2010-09-24") != "scheme_value" {
		t.Errorf("demerger: %v flags %d status %s", got, f, e.status(demerger, "2010-09-24"))
	}
}

// After the bundle archive starts, the price test fills in splits NSE's bc file missed,
// but never where a notice already explains the move. A huge dividend stands if the
// ex-date open shows it.
func TestInferAfterStartAndBigDividends(t *testing.T) {
	e := setup(t)
	r := rules
	r.InferBefore, r.InferAfter, r.InferFactors, r.InferMaxOpen, r.InferTolerance, r.InferCloseRange, r.OpenMinute = "2010-01-04", true, []float64{2, 2.5, 5, 10}, 0.75, 0.08, 0.25, 555
	r.InferMinPrice = 2
	// STAR (Strides), Dec 2013: a listed ₹500 special dividend, not a ×2.5 split.
	star := e.stock("2013-12-18 882.30 882.30", "2013-12-19 351 352")
	e.notice(star, "2013-12-19", "2013-12-05", "2013-12-18", "dividend", 50000, 0)
	// A 10-paise stock printing 5 paise: one tick, not a 1:1 bonus.
	tick := e.stock("2019-05-15 0.10 0.10", "2019-05-16 0.05 0.05")
	// SHRIRAMFIN-like: a ₹10 → ₹2 split with no notice at all.
	missed := e.stock("2025-01-09 3000 3000", "2025-01-10 600 610")
	// The split is missing but that day's dividend is listed: folded into one row.
	withDiv := e.stock("2024-07-04 200 200", "2024-07-05 99 101")
	e.notice(withDiv, "2024-07-05", "2024-06-20", "2024-07-04", "dividend", 300, 0)
	// A listed 1:1 bonus explains the halving: no second factor from the price.
	listed := e.stock("2018-05-30 3500 3500", "2018-05-31 1750 1740")
	e.notice(listed, "2018-05-31", "2018-05-10", "2018-05-30", "bonus", 1, 1)
	// MAJESCO, Dec 2020: ₹974 dividend on a ₹985.65 close, open ₹11.65.
	majesco := e.stock("2020-12-22 985.65 985.65", "2020-12-23 11.65 11.80")
	e.notice(majesco, "2020-12-23", "2020-12-10", "2020-12-22", "dividend", 97400, 0)
	// A ₹600 "dividend" on a ₹1000 stock that opens flat: a misread, not money.
	misread := e.stock("2020-12-22 1000 1000", "2020-12-23 1001 1002")
	e.notice(misread, "2020-12-23", "2020-12-10", "2020-12-22", "dividend", 60000, 0)

	s, err := Build(e.ctx, e.db, r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, f := e.ret(missed, "2025-01-10"); !near(got, 610.0*5/3000-1) || f&FlagJump != 0 {
		t.Errorf("missed split: %v flags %d", got, f)
	}
	var rows int
	var factor float64
	var div sql.NullInt64
	e.db.QueryRow(`SELECT count(*), MAX(share_factor), MAX(dividend_paise) FROM adjustments WHERE security_id = ?`, withDiv).Scan(&rows, &factor, &div)
	if rows != 1 || factor != 2 || div.Int64 != 300 {
		t.Errorf("split folded into the dividend row: %d rows, factor %v, dividend %v", rows, factor, div)
	}
	if got, _ := e.ret(withDiv, "2024-07-05"); !near(got, (101.0*2+3)/200-1) {
		t.Errorf("split + dividend return %v", got)
	}
	e.db.QueryRow(`SELECT count(*), MAX(share_factor) FROM adjustments WHERE security_id = ?`, listed).Scan(&rows, &factor)
	if rows != 1 || factor != 2 {
		t.Errorf("listed bonus: %d rows, factor %v (want 1 row, ×2)", rows, factor)
	}
	if s.InferredAfter != 2 || s.Inferred != 2 {
		t.Errorf("inferred %d, after the start %d; want 2, 2", s.Inferred, s.InferredAfter)
	}
	if got, f := e.ret(majesco, "2020-12-23"); !near(got, (11.80+974)/985.65-1) || f&(FlagJump|FlagDividendUnknown) != 0 {
		t.Errorf("MAJESCO: %v flags %d", got, f)
	}
	if got, f := e.ret(misread, "2020-12-23"); !near(got, 0.002) || f&FlagDividendUnknown == 0 {
		t.Errorf("misread dividend: %v flags %d", got, f)
	}
	e.db.QueryRow(`SELECT count(*), MAX(share_factor) FROM adjustments WHERE security_id = ?`, star).Scan(&rows, &factor)
	if got, _ := e.ret(star, "2013-12-19"); rows != 1 || factor != 1 || !near(got, (352.0+500)/882.30-1) {
		t.Errorf("STAR: %d rows, factor %v, return %v (want the dividend only)", rows, factor, got)
	}
	if got, f := e.ret(tick, "2019-05-16"); !near(got, -0.5) || f&FlagJump == 0 {
		t.Errorf("tick: %v flags %d (want an unexplained −50%%)", got, f)
	}
	if s.DividendBigConfirmed != 2 || s.DividendTooBig != 1 {
		t.Errorf("big dividends: confirmed %d, too big %d", s.DividendBigConfirmed, s.DividendTooBig)
	}
}

func TestReturns(t *testing.T) {
	e := setup(t)
	// 1:1 bonus on 3 Jan: price halves, holder's value up 1%.
	bonus := e.stock("2020-01-02 1000 1000", "2020-01-03 500 505")
	e.notice(bonus, "2020-01-03", "2019-12-20", "2020-01-03", "bonus", 1, 1)
	// ₹10 → ₹2 split that NSE moved from 10 Jan to 17 Jan: the first notice must not apply.
	split := e.stock("2020-01-09 100 100", "2020-01-10 100 101", "2020-01-16 101 100", "2020-01-17 20 20")
	e.notice(split, "2020-01-10", "2019-12-20", "2019-12-30", "split", 1000, 200)
	e.notice(split, "2020-01-17", "2020-01-02", "2020-01-17", "split", 1000, 200)
	// A withdrawn split (price never moved): mismatch, not applied.
	withdrawn := e.stock("2020-02-03 50 50", "2020-02-04 50 51")
	e.notice(withdrawn, "2020-02-04", "2020-01-20", "2020-01-25", "split", 1000, 500)
	// ₹5 dividend on a ₹200 stock: price falls to 197, total return +1%.
	div := e.stock("2020-03-02 200 200", "2020-03-03 197 197", "2020-03-04 197 198.97")
	e.notice(div, "2020-03-03", "2020-02-20", "2020-03-03", "dividend", 500, 0)
	// A dividend announced without an amount.
	unknown := e.stock("2020-03-02 10 10", "2020-03-03 10 10")
	e.notice(unknown, "2020-03-03", "2020-02-20", "2020-03-03", "dividend", 0, 0)
	// An illiquid stock whose bonus NSE flagged XB, though the open didn't move much.
	flagged := e.stock("2020-04-01 100 100", "2020-04-02 90 60")
	e.notice(flagged, "2020-04-02", "2020-03-20", "2020-04-02", "bonus", 1, 1)
	e.exec(`INSERT INTO ex_flags VALUES (?, '2020-04-02', 'XB', 1)`, flagged)
	// Two different dividends five weeks apart (an interim, then the AGM final); the
	// first notice left NSE's list a few days before its ex-date. Not a reschedule.
	two := e.stock("2011-06-01 100 100", "2011-06-02 99 99", "2011-07-31 99 99", "2011-08-01 95 95")
	e.notice(two, "2011-06-02", "2011-05-20", "2011-05-30", "dividend", 100, 0)
	e.notice(two, "2011-08-01", "2011-07-18", "2011-08-01", "dividend", 400, 0)
	// A suspension, and an unexplained 60% fall.
	gap := e.stock("2020-01-02 10 10", "2020-06-01 12 12", "2020-06-02 5 4.8")

	s, err := Build(e.ctx, e.db, rules, nil)
	if err != nil {
		t.Fatal(err)
	}

	if r, f := e.ret(bonus, "2020-01-03"); !near(r, 0.01) || f != 0 || e.status(bonus, "2020-01-03") != "confirmed" {
		t.Errorf("bonus: %v flags %d status %s", r, f, e.status(bonus, "2020-01-03"))
	}
	if r, _ := e.ret(split, "2020-01-10"); !near(r, 0.01) {
		t.Errorf("split's superseded first date was applied: %v", r)
	}
	if r, _ := e.ret(split, "2020-01-17"); !near(r, 0) || e.status(split, "2020-01-17") != "confirmed" {
		t.Errorf("split on its real date: %v %s", r, e.status(split, "2020-01-17"))
	}
	if r, f := e.ret(withdrawn, "2020-02-04"); !near(r, 0.02) || f&FlagUnadjusted == 0 || e.status(withdrawn, "2020-02-04") != "mismatch" {
		t.Errorf("withdrawn split: %v flags %d %s", r, f, e.status(withdrawn, "2020-02-04"))
	}
	// (197 + 5) ÷ 200 − 1 = +1%, while the price alone says −1.5%.
	if r, _ := e.ret(div, "2020-03-03"); !near(r, 0.01) {
		t.Errorf("dividend day total return = %v, want 0.01", r)
	}
	if r, f := e.ret(unknown, "2020-03-03"); !near(r, 0) || f&FlagDividendUnknown == 0 {
		t.Errorf("unknown dividend: %v flags %d", r, f)
	}
	if r, _ := e.ret(flagged, "2020-04-02"); !near(r, 0.2) || e.status(flagged, "2020-04-02") != "exchange_flag" {
		t.Errorf("flagged bonus: %v %s", r, e.status(flagged, "2020-04-02"))
	}
	if r1, _ := e.ret(two, "2011-06-02"); !near(r1, 0) {
		t.Errorf("first of two dividends dropped: %v", r1)
	}
	if r2, _ := e.ret(two, "2011-08-01"); !near(r2, (95.0+4)/99-1) {
		t.Errorf("second dividend: %v", r2)
	}
	if _, f := e.ret(gap, "2020-06-01"); f&FlagGap == 0 {
		t.Errorf("gap not flagged: %d", f)
	}
	if _, f := e.ret(gap, "2020-06-02"); f&FlagJump == 0 {
		t.Errorf("jump not flagged: %d", f)
	}
	if s.Superseded != 1 || s.Mismatch != 1 || s.ExchangeFlag != 1 {
		t.Errorf("summary %+v", s)
	}

	// Rebuilding gives the same rows (the tables are replaced, not appended to).
	if _, err := Build(e.ctx, e.db, rules, nil); err != nil {
		t.Fatal(err)
	}
	var n int
	e.db.QueryRow(`SELECT count(*) FROM returns_daily`).Scan(&n)
	if n != 1+3+1+2+1+1+3+2 {
		t.Errorf("%d returns after rebuild", n)
	}
}
