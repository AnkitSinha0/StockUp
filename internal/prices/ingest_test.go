package prices

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnkitSinha0/stockup/internal/bhav"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/security"
	"github.com/AnkitSinha0/stockup/internal/store"
)

type env struct {
	t   *testing.T
	ctx context.Context
	db  *sql.DB
	in  *Ingester
	raw int64
}

func setup(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, ctx: ctx, db: db, in: &Ingester{DB: db, Series: map[string]bool{"EQ": true, "BE": true, "BZ": true},
		Now: func() time.Time { return time.Unix(1_800_000_000, 0) }}}
}

// day ingests a synthetic file. Each row is "SYMBOL ISIN [close]"; ISIN may be "-".
func (e *env) day(date string, rows ...string) Result {
	e.t.Helper()
	res, err := e.dayErr(date, rows...)
	if err != nil {
		e.t.Fatalf("%s: %v", date, err)
	}
	return res
}

func (e *env) dayErr(date string, rows ...string) (Result, error) {
	e.t.Helper()
	d := pit.MustDate(date)
	f := &bhav.File{Date: d, Format: bhav.Legacy}
	for i, spec := range rows {
		p := strings.Fields(spec)
		r := bhav.Row{Line: i + 2, Symbol: p[0], Series: "EQ", Open: 10, High: 11, Low: 9, Close: 10, Volume: 100, Turnover: 1000}
		if len(p) > 1 && p[1] != "-" {
			r.ISIN = p[1]
		}
		if len(p) > 2 {
			r.Series = p[2]
		}
		f.Rows = append(f.Rows, r)
	}
	e.raw++
	if _, err := e.db.Exec(`INSERT INTO raw_files(id, source, logical_key, version, rel_path, sha256, size_bytes, fetched_at)
		VALUES (?, 'nse_bhavcopy', ?, (SELECT COALESCE(MAX(version),0)+1 FROM raw_files WHERE logical_key = ?), ?, ?, 1, 1)`,
		e.raw, date, date, fmt.Sprintf("x/%d", e.raw), strings.Repeat("a", 63)+fmt.Sprint(e.raw%10)); err != nil {
		e.t.Fatal(err)
	}
	avail, _ := pit.Known(d.At(18 * 60))
	return e.in.Ingest(e.ctx, e.raw, f, avail)
}

func (e *env) resolve(kind security.Kind, v, on string) security.ID {
	e.t.Helper()
	id, err := security.Resolve(e.ctx, e.db, kind, v, pit.MustDate(on))
	if err != nil {
		e.t.Fatalf("resolve %s %s on %s: %v", kind, v, on, err)
	}
	return id
}

const (
	tcs     = "INE467B01029"
	tcsNew  = "INE467B01037" // same issuer code (467B), new serial: e.g. after a split
	otherCo = "INE002A01018" // a different issuer
)

func TestPreISINHistoryGetsItsFirstISIN(t *testing.T) {
	e := setup(t)
	e.day("2010-01-04", "ALPHA -")
	e.day("2010-01-05", "ALPHA -")
	r := e.day("2011-06-01", "ALPHA "+tcs)
	if r.FirstISINs != 1 || r.NewSecurities != 0 {
		t.Fatalf("result = %+v", r)
	}
	if e.resolve(security.NSESymbol, "ALPHA", "2010-01-04") != e.resolve(security.ISIN, tcs, "2011-06-01") {
		t.Fatal("2010 history and the 2011 ISIN are different securities")
	}
}

func TestRenameKeepsOneSecurity(t *testing.T) {
	e := setup(t)
	e.day("2020-01-01", "OLDNAME "+tcs)
	r := e.day("2020-01-02", "NEWNAME "+tcs)
	if r.Renames != 1 || r.NewSecurities != 0 {
		t.Fatalf("result = %+v", r)
	}
	if e.resolve(security.NSESymbol, "OLDNAME", "2020-01-01") != e.resolve(security.NSESymbol, "NEWNAME", "2020-01-02") {
		t.Fatal("rename created a second security")
	}
}

func TestSameIssuerNewISINIsSameCompany(t *testing.T) {
	e := setup(t)
	e.day("2020-01-01", "ALPHA "+tcs)
	r := e.day("2020-01-02", "ALPHA "+tcsNew)
	if r.ISINChanges != 1 || r.NewSecurities != 0 {
		t.Fatalf("result = %+v", r)
	}
	if e.resolve(security.ISIN, tcs, "2020-01-01") != e.resolve(security.ISIN, tcsNew, "2020-01-02") {
		t.Fatal("ISIN change created a second security")
	}
}

// Rule 5, the ZEETELE → ZEEL shape (28 Feb 2007): before 2011 there's no ISIN, and only
// NSE's symbol-change list says the two symbols are one company.
func TestListedRenameJoinsPreISINHistory(t *testing.T) {
	e := setup(t)
	e.in.RenameWindowDays = 7
	e.in.Renames = map[string][]Rename{"ZEEL": {{Old: "ZEETELE", Effective: pit.MustDate("2007-02-28")}}}
	e.day("2007-02-26", "ZEETELE -")
	e.day("2007-02-27", "ZEETELE -")
	r := e.day("2007-02-28", "ZEEL -")
	if r.ListedRenames != 1 || r.Renames != 1 || r.NewSecurities != 0 {
		t.Fatalf("result = %+v", r)
	}
	if e.resolve(security.NSESymbol, "ZEETELE", "2007-02-27") != e.resolve(security.NSESymbol, "ZEEL", "2007-02-28") {
		t.Fatal("listed rename created a second security")
	}
	// The old symbol is closed: if someone reuses it later, that's a new company.
	r = e.day("2008-05-05", "ZEEL -", "ZEETELE -")
	if r.NewSecurities != 1 {
		t.Fatalf("reuse of the old symbol: %+v", r)
	}
	// Its first ISIN in 2011 still attaches to the joined history.
	r = e.day("2011-06-01", "ZEEL "+tcs)
	if r.FirstISINs != 1 || e.resolve(security.ISIN, tcs, "2011-06-01") != e.resolve(security.NSESymbol, "ZEETELE", "2007-02-27") {
		t.Fatalf("first ISIN: %+v", r)
	}
}

func TestListedRenameRefusals(t *testing.T) {
	cases := map[string]func(e *env) Result{
		// Old symbol stopped trading long before: a relisting after suspension, not a rename.
		"long gap": func(e *env) Result {
			e.day("2010-01-04", "OLDX -")
			return e.day("2010-03-01", "NEWX -")
		},
		// Old symbol still trading today: two companies.
		"both trade": func(e *env) Result {
			e.day("2010-02-26", "OLDX -")
			return e.day("2010-03-01", "NEWX -", "OLDX -")
		},
		// Effective date far from today.
		"wrong date": func(e *env) Result {
			e.day("2012-02-28", "OLDX "+tcs)
			return e.day("2012-03-01", "NEWX "+tcsNew) // same issuer, so only the date refuses it
		},
		// Different issuer codes: the list can't join two different companies.
		"other issuer": func(e *env) Result {
			e.day("2010-02-26", "OLDX "+tcs)
			return e.day("2010-03-01", "NEWX "+otherCo)
		},
	}
	for name, run := range cases {
		e := setup(t)
		e.in.RenameWindowDays = 7
		eff := "2010-03-01"
		if name == "wrong date" {
			eff = "2011-03-01"
		}
		e.in.Renames = map[string][]Rename{"NEWX": {{Old: "OLDX", Effective: pit.MustDate(eff)}}}
		r := run(e)
		if r.ListedRenames != 0 || r.NewSecurities != 1 {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestTickerReuseCreatesNewCompany(t *testing.T) {
	e := setup(t)
	e.day("2015-01-01", "ABC "+tcs)
	e.day("2015-01-02", "ABC "+tcs) // last trade of the old company
	r := e.day("2025-03-10", "ABC "+otherCo)
	if r.TickerReuses != 1 || r.NewSecurities != 1 {
		t.Fatalf("result = %+v", r)
	}
	old := e.resolve(security.NSESymbol, "ABC", "2015-01-02")
	neu := e.resolve(security.NSESymbol, "ABC", "2025-03-10")
	if old == neu {
		t.Fatal("reused ticker merged two companies")
	}
	// The old company's symbol ends the day after its last trade.
	if _, err := security.Resolve(e.ctx, e.db, security.NSESymbol, "ABC", pit.MustDate("2015-01-03")); !errors.Is(err, security.ErrNotFound) {
		t.Fatalf("ABC on 2015-01-03: %v, want not found", err)
	}
}

func TestSeriesFilterAndKinds(t *testing.T) {
	e := setup(t)
	r := e.day("2026-11-26", "ALPHA "+tcs+" EQ", "NIFTYBEES INF204KB14I2 EQ", "SEPC-RE2 INE964H20030 EQ", "GOLD28 IN0020200104 GB", "SMECO INE000A01010 SM")
	if r.Kept != 3 || r.SkippedSeries != 2 {
		t.Fatalf("result = %+v", r)
	}
	var kinds []string
	rows, _ := e.db.Query(`SELECT kind FROM securities ORDER BY security_id`)
	for rows.Next() {
		var k string
		rows.Scan(&k)
		kinds = append(kinds, k)
	}
	rows.Close()
	if strings.Join(kinds, ",") != "equity,fund,rights" {
		t.Fatalf("kinds = %v, want equity,fund,rights (ETFs and rights entitlements trade in series EQ too)", kinds)
	}
}

func TestOrderAndIdempotency(t *testing.T) {
	e := setup(t)
	e.day("2020-01-02", "ALPHA "+tcs)
	if _, err := e.dayErr("2020-01-01", "ALPHA "+tcs); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("older day accepted: %v", err)
	}
	// Same raw file twice: nothing happens.
	again, err := e.in.Ingest(e.ctx, 1, &bhav.File{Date: pit.MustDate("2020-01-02")}, pit.Available{At: time.Unix(1, 0)})
	if err != nil || !again.Already {
		t.Fatalf("re-ingest = %+v, %v", again, err)
	}
	// A corrected file for an ingested day may use existing securities only.
	if r, err := e.dayErr("2020-01-02", "ALPHA "+tcs); err != nil || !r.Correction {
		t.Fatalf("correction = %+v, %v", r, err)
	}
	if _, err := e.dayErr("2020-01-02", "BRANDNEW "+otherCo); err == nil || !strings.Contains(err.Error(), "correction") {
		t.Fatalf("correction created a security: %v", err)
	}
	var n int
	e.db.QueryRow(`SELECT count(*) FROM prices_daily WHERE trade_date = '2020-01-02'`).Scan(&n)
	if n != 2 { // original + corrected version, both kept
		t.Fatalf("price rows for the day = %d, want 2 (original and correction)", n)
	}
}

func TestFailedFileLeavesNothing(t *testing.T) {
	e := setup(t)
	// Two ISINs under one symbol on one day is impossible; the whole file is refused.
	_, err := e.dayErr("2020-01-01", "ALPHA "+tcs, "ALPHA "+otherCo)
	if err == nil {
		t.Fatal("conflicting file accepted")
	}
	var n int
	e.db.QueryRow(`SELECT (SELECT count(*) FROM prices_daily) + (SELECT count(*) FROM securities) + (SELECT count(*) FROM price_files)`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d rows left behind by a failed file", n)
	}
}
