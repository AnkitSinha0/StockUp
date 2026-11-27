package security

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"database/sql"

	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/store"
)

var now = time.Unix(1_800_000_000, 0)

func setup(t *testing.T) (*sql.DB, context.Context) {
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
	return db, ctx
}

func mustCreate(t *testing.T, db *sql.DB, ctx context.Context, note string) ID {
	t.Helper()
	id, err := Create(ctx, db, note, now)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustAdd(t *testing.T, db *sql.DB, ctx context.Context, l Label) {
	t.Helper()
	if err := AddLabel(ctx, db, l, now); err != nil {
		t.Fatalf("add %+v: %v", l, err)
	}
}

// A ticker used by a company that died is reused by a new company. Lookups must return
// the right company for each date.
func TestTickerReuseResolvesByDate(t *testing.T) {
	db, ctx := setup(t)
	old := mustCreate(t, db, ctx, "old company, delisted 2019")
	neu := mustCreate(t, db, ctx, "new company, listed 2025")

	mustAdd(t, db, ctx, Label{Security: old, Kind: NSESymbol, Value: "abc", ValidFrom: pit.MustDate("2010-01-04"), ValidTo: pit.MustDate("2019-06-01")})
	mustAdd(t, db, ctx, Label{Security: neu, Kind: NSESymbol, Value: "ABC", ValidFrom: pit.MustDate("2025-03-10")})

	cases := []struct {
		on   string
		want ID
		err  error
	}{
		{"2015-05-05", old, nil},
		{"2019-05-31", old, nil},
		{"2019-06-01", 0, ErrNotFound}, // valid_to is exclusive: delisted that day
		{"2022-01-01", 0, ErrNotFound}, // nobody had the ticker
		{"2026-11-27", neu, nil},
	}
	for _, c := range cases {
		got, err := Resolve(ctx, db, NSESymbol, " abc ", pit.MustDate(c.on))
		if !errors.Is(err, c.err) || got != c.want {
			t.Errorf("ABC on %s = %d, %v; want %d, %v", c.on, got, err, c.want, c.err)
		}
	}
}

func TestOverlapsAreRejectedByTheDatabase(t *testing.T) {
	db, ctx := setup(t)
	a := mustCreate(t, db, ctx, "")
	b := mustCreate(t, db, ctx, "")
	mustAdd(t, db, ctx, Label{Security: a, Kind: NSESymbol, Value: "XYZ", ValidFrom: pit.MustDate("2020-01-01")})

	// Same ticker on another company while the first is still open.
	err := AddLabel(ctx, db, Label{Security: b, Kind: NSESymbol, Value: "XYZ", ValidFrom: pit.MustDate("2024-01-01")}, now)
	if !errors.Is(err, ErrOverlap) {
		t.Errorf("ticker overlap: err = %v", err)
	}
	// Second symbol on the same company at the same time.
	err = AddLabel(ctx, db, Label{Security: a, Kind: NSESymbol, Value: "XYZNEW", ValidFrom: pit.MustDate("2024-01-01")}, now)
	if !errors.Is(err, ErrOverlap) {
		t.Errorf("two symbols at once: err = %v", err)
	}
}

// A rename: close the old symbol and open the new one on the same day. History keeps
// both; old dates still resolve through the old symbol.
func TestRenameKeepsHistory(t *testing.T) {
	db, ctx := setup(t)
	s := mustCreate(t, db, ctx, "")
	mustAdd(t, db, ctx, Label{Security: s, Kind: NSESymbol, Value: "OLDNAME", ValidFrom: pit.MustDate("2015-01-01")})

	day := pit.MustDate("2023-07-01")
	if err := CloseLabel(ctx, db, s, NSESymbol, day); err != nil {
		t.Fatal(err)
	}
	mustAdd(t, db, ctx, Label{Security: s, Kind: NSESymbol, Value: "NEWNAME", ValidFrom: day})

	if got, err := Resolve(ctx, db, NSESymbol, "OLDNAME", pit.MustDate("2020-01-01")); err != nil || got != s {
		t.Errorf("old symbol in 2020: %d, %v", got, err)
	}
	if got, err := Resolve(ctx, db, NSESymbol, "NEWNAME", pit.MustDate("2024-01-01")); err != nil || got != s {
		t.Errorf("new symbol in 2024: %d, %v", got, err)
	}
	if _, err := Resolve(ctx, db, NSESymbol, "OLDNAME", pit.MustDate("2024-01-01")); !errors.Is(err, ErrNotFound) {
		t.Errorf("old symbol after rename should not resolve: %v", err)
	}
	// A closed label can't be edited or reopened.
	if _, err := db.Exec(`UPDATE security_identifiers SET valid_to = NULL WHERE value = 'OLDNAME'`); err == nil {
		t.Error("reopening a closed label was allowed")
	}
	if _, err := db.Exec(`DELETE FROM security_identifiers`); err == nil {
		t.Error("deleting history was allowed")
	}
}

// After a stock split NSE issues a new ISIN for the same company. Both ISINs map to one
// security, each for its own dates.
func TestISINChangeAfterSplit(t *testing.T) {
	db, ctx := setup(t)
	s := mustCreate(t, db, ctx, "")
	mustAdd(t, db, ctx, Label{Security: s, Kind: ISIN, Value: "INE467B01029", ValidFrom: pit.MustDate("2004-08-25"), ValidTo: pit.MustDate("2026-01-01")})
	// Second ISIN for the test only; its check digit is computed to be valid.
	mustAdd(t, db, ctx, Label{Security: s, Kind: ISIN, Value: "INE467B01037", ValidFrom: pit.MustDate("2026-01-01")})

	a, err1 := Resolve(ctx, db, ISIN, "INE467B01029", pit.MustDate("2025-06-01"))
	b, err2 := Resolve(ctx, db, ISIN, "INE467B01037", pit.MustDate("2026-06-01"))
	if err1 != nil || err2 != nil || a != s || b != s {
		t.Fatalf("got %d (%v), %d (%v), want both %d", a, err1, b, err2, s)
	}
}

func TestISINCheckDigit(t *testing.T) {
	valid := []string{
		"INE467B01029", // TCS
		"INE002A01018", // Reliance Industries
		"INE040A01034", // HDFC Bank
		"US0378331005", // Apple, the textbook example
	}
	for _, s := range valid {
		if err := ValidateISIN(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	invalid := []string{
		"INE467B01028", // TCS with the last digit off by one
		"INE467B0102",  // too short
		"1NE467B01029", // country code not letters
		"INE467B0102X", // check digit not a digit
	}
	for _, s := range invalid {
		if err := ValidateISIN(s); err == nil {
			t.Errorf("%s accepted", s)
		}
	}
}
