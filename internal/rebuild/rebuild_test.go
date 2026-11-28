package rebuild

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AnkitSinha0/stockup/internal/bhav"
	"github.com/AnkitSinha0/stockup/internal/config"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/pricesync"
	"github.com/AnkitSinha0/stockup/internal/raw"
	"github.com/AnkitSinha0/stockup/internal/security"
	"github.com/AnkitSinha0/stockup/internal/store"
)

func legacyZip(t *testing.T, d pit.Date, symbols ...string) []byte {
	var csv strings.Builder
	csv.WriteString("SYMBOL,SERIES,OPEN,HIGH,LOW,CLOSE,LAST,PREVCLOSE,TOTTRDQTY,TOTTRDVAL,TIMESTAMP,\n")
	for _, s := range symbols {
		fmt.Fprintf(&csv, "%s,EQ,10,11,9,10,10,10,100,1000,%s,\n", s, strings.ToUpper(bhav.URL("{DD}-{MON}-{YYYY}", d)))
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: bhav.URL("cm{DD}{MON}{YYYY}bhav.csv", d), Modified: d.At(18 * 60)})
	w.Write([]byte(csv.String()))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// An "old" database holds a raw store with three trading days, one holiday and NSE's
// symbol-change list, but no prices (as if they had been ingested before the list
// existed). The rebuild must produce the prices with no network, keep the holiday, and
// join the listed rename.
func TestRebuildFromRawStoreOffline(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	rawDir := filepath.Join(dir, "raw")
	t.Cleanup(func() {
		filepath.WalkDir(rawDir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				os.Chmod(p, 0o644)
			}
			return nil
		})
	})
	oldPath := filepath.Join(dir, "old.db")
	old, err := store.Open(ctx, oldPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Migrate(ctx, old); err != nil {
		t.Fatal(err)
	}
	rs := &raw.Store{Dir: rawDir, DB: old}
	days := map[string][]string{"2007-02-26": {"ZEETELE", "ALPHA"}, "2007-02-27": {"ZEETELE", "ALPHA"}, "2007-03-01": {"ZEEL", "ALPHA"}}
	for d, syms := range days {
		if _, err := rs.Save(ctx, pricesync.Source, d, "https://x/", ".csv.zip", legacyZip(t, pit.MustDate(d), syms...)); err != nil {
			t.Fatal(err)
		}
	}
	listFile, err := rs.Save(ctx, "nse_lists", "symbolchange.csv", "https://x/", ".csv", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, old, `INSERT INTO bhavcopy_days VALUES ('2007-02-28', 'no_file', NULL, 1)`)
	mustExec(t, old, `INSERT INTO symbol_changes VALUES ('ZEETELE', 'ZEEL', '2007-03-01', 'Zee', ?)`, listFile.ID)
	old.Close()

	cfg := &config.Config{}
	cfg.Paths.DataDir = dir
	cfg.Market.CloseMinute = 15*60 + 30
	cfg.Fetch.LegacyBhavURL = "https://offline.test/{YYYY}/{MON}/cm{DD}{MON}{YYYY}bhav.csv.zip"
	cfg.Fetch.UDiFFBhavURL = "https://offline.test/{YYYYMMDD}.zip"
	cfg.Prices = config.Prices{StartDate: pit.MustDate("2007-02-26"), UDiFFFrom: pit.MustDate("2099-01-01"), Series: []string{"EQ"},
		PublishAfterMinute: 19*60 + 30, PendingDays: 3, MissedSessionShare: 0.5, RenameWindowDays: 7}
	// cfg.Paths.RawDir() is DataDir/raw = rawDir.

	newPath := filepath.Join(dir, "new.db")
	sum, err := Prices(ctx, cfg, oldPath, newPath, pit.MustDate("2007-03-01"), func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Days != 3 || sum.FromCache != 3 || sum.Requests != 0 {
		t.Fatalf("summary = %+v", sum)
	}
	db, err := store.Open(ctx, newPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var rows, secs int
	db.QueryRow(`SELECT (SELECT count(*) FROM prices_daily), (SELECT count(*) FROM securities)`).Scan(&rows, &secs)
	if rows != 6 || secs != 2 {
		t.Fatalf("rows %d, securities %d (want 6, 2: the rename joined)", rows, secs)
	}
	a, _ := security.Resolve(ctx, db, security.NSESymbol, "ZEETELE", pit.MustDate("2007-02-27"))
	b, _ := security.Resolve(ctx, db, security.NSESymbol, "ZEEL", pit.MustDate("2007-03-01"))
	if a == 0 || a != b {
		t.Fatalf("ZEETELE %d, ZEEL %d", a, b)
	}
	if _, err := Prices(ctx, cfg, oldPath, newPath, pit.MustDate("2007-03-01"), nil); err == nil {
		t.Error("rebuild over an existing file accepted")
	}
}

func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}
