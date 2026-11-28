package reflist

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/AnkitSinha0/stockup/internal/raw"
	"github.com/AnkitSinha0/stockup/internal/store"
)

// Fixtures copy the real layouts (28 Nov 2026) with a few real, public rows.
func TestSymbolChanges(t *testing.T) {
	body := "NAME OF THE COMPANY,OLD SYMBOL,NEW SYMBOL,EFFECTIVE DATE\n" +
		"Infosys Limited,INFOSYSTCH,INFY,29-JUN-2011\n" +
		"Zee Entertainment Enterprises Limited,ZEETELE,ZEEL,28-FEB-2007\n" +
		"Broken Ltd,OLDX,NEWX,31-FEB-2007\n"
	got, bad, err := ParseSymbolChanges([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Old != "INFOSYSTCH" || got[0].New != "INFY" || got[0].Effective.String() != "2011-06-29" {
		t.Fatalf("got %+v", got)
	}
	if len(bad) != 1 || bad[0].Line != 4 {
		t.Fatalf("bad = %+v", bad)
	}
}

func TestDelistedLatin1TwoDigitYearsBlankLines(t *testing.T) {
	body := []byte("Symbol,Company,Delisted Date,Type of Delisting,,,,,\r\n" +
		"CABOTINDIA,Cabot India Ltd,15-Apr-02,Voluntary Delisting ,,,,,\r\n" +
		",,,,,,,,\r\n" +
		"NICCO,Nicco Corporation Limited,10-Jul-20,Delisting - Liquidation,,,,,\r\n" +
		"XYZ,Caf\xe9 Ltd,01-Jan-19,Compulsory Delisting ,,,,,\r\n")
	got, bad, err := ParseDelisted(body)
	if err != nil || len(bad) != 0 {
		t.Fatal(err, bad)
	}
	if len(got) != 3 || got[0].Date.String() != "2002-04-15" || got[0].Kind != "voluntary" || got[1].Kind != "liquidation" || got[2].Kind != "compulsory" {
		t.Fatalf("got %+v", got)
	}
	if got[2].Company != "Café Ltd" {
		t.Errorf("latin-1 name = %q", got[2].Company)
	}
}

func TestListed(t *testing.T) {
	body := "SYMBOL,NAME OF COMPANY, SERIES, DATE OF LISTING, PAID UP VALUE, MARKET LOT, ISIN NUMBER, FACE VALUE\n" +
		"20MICRONS,20 Microns Limited,EQ,06-OCT-2008,5,1,INE144J01027,5\n"
	got, bad, err := ParseListed([]byte(body))
	if err != nil || len(bad) != 0 || len(got) != 1 {
		t.Fatal(err, bad, got)
	}
	if got[0].FaceValue != 500 || got[0].ListedOn.String() != "2008-10-06" || got[0].ISIN != "INE144J01027" {
		t.Errorf("got %+v", got[0])
	}
}

func TestWrongHeaderRejected(t *testing.T) {
	if _, _, err := ParseNameChanges([]byte("SYMBOL,NAME,DATE\nX,Y,01-JAN-2020\n")); err == nil {
		t.Error("wrong header accepted")
	}
}

// Opt-in: STOCKUP_LIST_SAMPLES=dir with the four real files. Every row must parse.
func TestRealLists(t *testing.T) {
	dir := os.Getenv("STOCKUP_LIST_SAMPLES")
	if dir == "" {
		t.Skip("set STOCKUP_LIST_SAMPLES to a folder with the real NSE lists")
	}
	read := func(n Name) []byte {
		b, err := os.ReadFile(filepath.Join(dir, string(n)))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	report := func(n Name, rows int, bad []Bad, err error) {
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		t.Logf("%s: %d rows, %d bad", n, rows, len(bad))
		for _, b := range bad {
			t.Errorf("%s line %d: %s", n, b.Line, b.Reason)
		}
	}
	a, bad, err := ParseSymbolChanges(read(SymbolChanges))
	report(SymbolChanges, len(a), bad, err)
	b, bad, err := ParseNameChanges(read(NameChanges))
	report(NameChanges, len(b), bad, err)
	c, bad, err := ParseDelisted(read(Delisted))
	report(Delisted, len(c), bad, err)
	d, bad, err := ParseListed(read(Listed))
	report(Listed, len(d), bad, err)
}

func TestImportReplacesRows(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	rawDir := filepath.Join(t.TempDir(), "raw")
	t.Cleanup(func() { // saved raw files are read-only
		filepath.WalkDir(rawDir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				os.Chmod(p, 0o644)
			}
			return nil
		})
	})
	rs := &raw.Store{Dir: rawDir, DB: db}
	v1 := []byte("NAME OF THE COMPANY,OLD SYMBOL,NEW SYMBOL,EFFECTIVE DATE\nA Ltd,AOLD,ANEW,01-JAN-2008\nA Ltd,AOLD,ANEW,01-JAN-2008\n")
	v2 := []byte("NAME OF THE COMPANY,OLD SYMBOL,NEW SYMBOL,EFFECTIVE DATE\nB Ltd,BOLD,BNEW,01-JAN-2009\n")
	for i, body := range [][]byte{v1, v2} {
		f, err := rs.Save(ctx, Source, string(SymbolChanges), "https://x/", ".csv", body)
		if err != nil {
			t.Fatal(err)
		}
		res, err := Import(ctx, db, SymbolChanges, f.ID, body)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 && (res.Rows != 1 || res.Duplicates != 1) {
			t.Fatalf("v1: %+v", res)
		}
	}
	var n int
	var old string
	db.QueryRow(`SELECT count(*), max(old_symbol) FROM symbol_changes`).Scan(&n, &old)
	if n != 1 || old != "BOLD" {
		t.Fatalf("after v2: %d rows, %s", n, old)
	}
}
