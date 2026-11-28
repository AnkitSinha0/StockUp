package endings

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/security"
	"github.com/AnkitSinha0/stockup/internal/store"
)

var rules = Rules{ActiveDays: 30, DelistingBeforeDays: 30, DelistingAfterDays: 1100, SchemeWindowDays: 60,
	SecurityKinds: []string{"equity", "unknown"}, ReissueWindowDays: 90, ReissuePriceDays: 30,
	CheckTolerance: 0.25, Factors: []float64{2, 2.5, 3, 4, 5, 10, 20}, Tolerance: 0.08, CloseRange: 0.25,
	Values: map[string]float64{DelistedVoluntary: 1, Merged: 1, Relisted: 0, Reissued: 1, ReissuedUnvalued: 0,
		DelistedCompulsory: 0, Liquidated: 0, Suspended: 0, Unexplained: 0}}

type env struct {
	t   *testing.T
	ctx context.Context
	db  *sql.DB
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

// stock creates a security holding sym (and isin, if given) from first, trading on the given days.
func (e *env) stock(sym, isin, first string, days ...string) int64 {
	e.t.Helper()
	id, err := security.Create(e.ctx, e.db, "t", time.Unix(1, 0))
	if err != nil {
		e.t.Fatal(err)
	}
	add := func(k security.Kind, v string) {
		if err := security.AddLabel(e.ctx, e.db, security.Label{Security: id, Kind: k, Value: v, ValidFrom: pit.MustDate(first)}, time.Unix(1, 0)); err != nil {
			e.t.Fatal(err)
		}
	}
	add(security.NSESymbol, sym)
	if isin != "" {
		add(security.ISIN, isin)
	}
	for _, d := range days {
		e.exec(`INSERT INTO prices_daily(security_id, trade_date, raw_file_id, series, open, high, low, close, volume, turnover, available_at)
			VALUES (?, ?, 1, 'EQ', 10, 10, 10, 10, 1, 1, 1)`, int64(id), d)
	}
	return int64(id)
}

func TestEndings(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, ctx: ctx, db: db}
	e.exec(`INSERT INTO raw_files(id, source, logical_key, version, rel_path, sha256, size_bytes, fetched_at) VALUES (1, 'x', 'k', 1, 'x/k', ?, 1, 1)`, strings.Repeat("a", 64))
	e.exec(`INSERT INTO price_files(raw_file_id, trade_date, format, parser_version, available_at, available_estimated, rows_total, rows_kept, rows_bad_kept, ingested_at)
		VALUES (1, '2026-11-27', 'udiff', 1, 1, 0, 1, 1, 0, 1)`)

	alive := e.stock("ALIVE", "", "2010-01-04", "2010-01-04", "2026-11-20")
	vol := e.stock("VOLCO", "", "2010-01-04", "2010-01-04", "2015-03-02")
	e.exec(`INSERT INTO delistings VALUES ('VOLCO', 'Vol Co', '2015-06-01', 'voluntary', 'Voluntary Delisting', 1)`)
	comp := e.stock("BADCO", "", "2010-01-04", "2010-01-04", "2014-01-10")
	e.exec(`INSERT INTO delistings VALUES ('BADCO', 'Bad Co', '2016-09-01', 'compulsory', 'Compulsory Delisting', 1)`)
	// Delisted 5 years after its last trade: too late to be this security's ending.
	late := e.stock("LATECO", "", "2010-01-04", "2010-01-04", "2011-01-10")
	e.exec(`INSERT INTO delistings VALUES ('LATECO', 'Late Co', '2016-09-01', 'liquidation', 'Delisting - Liquidation', 1)`)
	merged := e.stock("HDFCX", "", "2010-01-04", "2010-01-04", "2023-07-12")
	e.exec(`INSERT INTO corp_notices(notice_id, symbol, ex_date, purpose, security_id, first_seen, first_raw_file_id, available_at, last_seen)
		VALUES (1, 'HDFCX', '2023-07-13', 'SCHEME OF AMALGAMATION', ?, '2023-07-01', 1, 1, '2023-07-12')`, merged)
	e.exec(`INSERT INTO corp_actions(notice_id, seq, kind, part, parser_version) VALUES (1, 1, 'scheme', 'SCHEME OF AMALGAMATION', 1)`)
	old := e.stock("INDOSOLAR", "", "2010-09-29", "2010-09-29", "2022-06-24")
	succ := e.stock("WAAREEINDO", "", "2025-06-19", "2025-06-19", "2026-11-27")
	e.exec(`INSERT INTO symbol_changes VALUES ('INDOSOLAR', 'WAAREEINDO', '2025-06-17', 'Waaree Indosol', 1)`)
	susp := e.stock("SLEEPY", "INE467B01029", "2010-01-04", "2010-01-04", "2020-01-10")
	e.exec(`INSERT INTO listed_equities VALUES ('SLEEPY', 'Sleepy Ltd', 'EQ', '2000-01-01', 'INE467B01029', 1000, 1000, 1, 1)`)
	// Same symbol listed today, but a different ISIN: a different company. Not "suspended".
	other := e.stock("REUSED", "INE002A01018", "2010-01-04", "2010-01-04", "2012-01-10")
	e.exec(`INSERT INTO listed_equities VALUES ('REUSED', 'New Co', 'EQ', '2020-01-01', 'INE467B01037', 100, 100, 1, 1)`)

	// Reissued under a new ISIN of the same issuer (shapes of real 2011–2020 cases).
	// Price rows are immutable, so a successor's first day is inserted with its prices
	// (the stock() rows give it a later last day).
	price := func(id int64, day string, open, close float64) {
		e.exec(`INSERT INTO prices_daily(security_id, trade_date, raw_file_id, series, open, high, low, close, volume, turnover, available_at)
			VALUES (?, ?, 1, 'EQ', ?, ?, ?, ?, 1, 1, 1)`, id, day, open, max(open, close), min(open, close), close)
	}
	// A ₹1 → ₹10 consolidation two weeks later, no notice: the price alone shows ×10.
	cons := e.stock("SEINVEST", "INE420C01034", "2010-01-04", "2010-01-04", "2011-10-03")
	consNew := e.stock("SEINV", "INE420C01042", "2011-10-17", "2026-11-27")
	price(consNew, "2011-10-17", 104, 96)
	// A 47-day pause: too long for the price alone, but a notice gives the factor.
	noticed := e.stock("CILNOVA", "INE672K01017", "2010-01-04", "2010-01-04", "2013-12-04")
	noticedNew := e.stock("CNOVAPETRO", "INE672K01025", "2014-01-20", "2026-11-27")
	price(noticedNew, "2014-01-20", 18, 18.5)
	e.exec(`INSERT INTO corp_notices(notice_id, symbol, ex_date, purpose, security_id, first_seen, first_raw_file_id, available_at, last_seen)
		VALUES (2, 'CILNOVA', '2013-12-05', 'CONSOLIDATION RS5 TO RS10', ?, '2013-11-20', 1, 1, '2013-12-04')`, noticed)
	e.exec(`INSERT INTO corp_actions(notice_id, seq, kind, from_fv_paise, to_fv_paise, part, parser_version) VALUES (2, 1, 'consolidation', 500, 1000, 'x', 2)`)
	// Back after 75 days at ×4.8: fits nothing (insolvency restructurings look like this).
	wiped := e.stock("RUCHISOYA", "INE619A01027", "2010-01-04", "2010-01-04", "2019-11-13")
	wipedNew := e.stock("RUCHI", "INE619A01035", "2020-01-27", "2026-11-27")
	price(wipedNew, "2020-01-27", 48.4, 50.8)
	// Back within 17 days, but at ×1.5: no plain share-count change.
	odd := e.stock("MONNETISPA", "INE743C01013", "2010-01-04", "2010-01-04", "2018-08-28")
	oddNew := e.stock("AIONJSW", "INE743C01021", "2018-09-14", "2026-11-27")
	price(oddNew, "2018-09-14", 15, 15.7)
	// Same issuer code but a different security type (a rights entitlement line, "20"):
	// not a successor.
	notOrdinary := e.stock("ONLYRE", "INE501A01019", "2010-01-04", "2010-01-04", "2020-10-07")
	e.stock("ONLYRE-RE", "INE501A20019", "2020-10-08", "2020-10-08", "2026-11-27")
	// A rights entitlement that ended: not judged at all.
	re := e.stock("DEEPAK-RE", "INE501A20027", "2020-09-20", "2020-09-20", "2020-10-07")
	e.exec(`UPDATE securities SET kind = 'rights' WHERE security_id = ?`, re)

	s, err := Build(ctx, db, rules)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]string{vol: DelistedVoluntary, comp: DelistedCompulsory, late: Unexplained, merged: Merged,
		old: Relisted, susp: Suspended, other: Unexplained,
		cons: Reissued, noticed: Reissued, wiped: ReissuedUnvalued, odd: ReissuedUnvalued, notOrdinary: Unexplained}
	successors := map[int64]int64{old: succ, cons: consNew, noticed: noticedNew, wiped: wipedNew, odd: oddNew}
	for id, k := range want {
		var got string
		var ratio float64
		var successor sql.NullInt64
		db.QueryRow(`SELECT kind, terminal_ratio, successor_id FROM security_endings WHERE security_id = ?`, id).Scan(&got, &ratio, &successor)
		if got != k || ratio != rules.Values[k] {
			t.Errorf("security %d: %s (%.0f), want %s", id, got, ratio, k)
		}
		if want, ok := successors[id]; ok && successor.Int64 != want {
			t.Errorf("security %d (%s): successor %v, want %d", id, got, successor, want)
		}
	}
	var n int
	db.QueryRow(`SELECT count(*) FROM security_endings WHERE security_id IN (?, ?, ?)`, alive, succ, re).Scan(&n)
	if n != 0 || s.Ended != len(want) || s.Skipped != 1 {
		t.Errorf("trading or skipped securities got endings (%d), ended %d, skipped %d", n, s.Ended, s.Skipped)
	}
	var ev string
	db.QueryRow(`SELECT evidence FROM security_endings WHERE security_id = ?`, noticed).Scan(&ev)
	if !strings.Contains(ev, "CONSOLIDATION RS5 TO RS10") {
		t.Errorf("notice-confirmed reissue evidence: %s", ev)
	}
}
