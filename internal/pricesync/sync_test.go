package pricesync

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AnkitSinha0/stockup/internal/bhav"
	"github.com/AnkitSinha0/stockup/internal/config"
	"github.com/AnkitSinha0/stockup/internal/fetch"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/prices"
	"github.com/AnkitSinha0/stockup/internal/raw"
	"github.com/AnkitSinha0/stockup/internal/store"
)

// fakeNSE serves legacy-format bhavcopies for the days given, 404 for everything else.
type fakeNSE struct {
	mu       sync.Mutex
	files    map[string][]byte // path → body
	status   map[string]int    // path → forced status
	requests []string
}

func (f *fakeNSE) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.URL.Path)
	if st, ok := f.status[r.URL.Path]; ok {
		w.WriteHeader(st)
		if st == 200 {
			w.Write([]byte("<html>please enable javascript</html>"))
		}
		return
	}
	body, ok := f.files[r.URL.Path]
	if !ok {
		w.WriteHeader(404)
		w.Write([]byte("<html>404</html>"))
		return
	}
	w.Write(body)
}

func path(d pit.Date) string { return bhav.URL("/{YYYY}/{MON}/cm{DD}{MON}{YYYY}bhav.csv.zip", d) }

// legacyZip builds a legacy bhavcopy. Each stock line is "SYMBOL close prevclose".
func legacyZip(t *testing.T, d pit.Date, stocks []string) []byte {
	t.Helper()
	var csv strings.Builder
	csv.WriteString("SYMBOL,SERIES,OPEN,HIGH,LOW,CLOSE,LAST,PREVCLOSE,TOTTRDQTY,TOTTRDVAL,TIMESTAMP,TOTALTRADES,ISIN,\n")
	stamp := strings.ToUpper(bhav.URL("{DD}-{MON}-{YYYY}", d))
	for _, s := range stocks {
		var sym string
		var c, p float64
		fmt.Sscan(s, &sym, &c, &p)
		fmt.Fprintf(&csv, "%s,EQ,%v,%v,%v,%v,%v,%v,100,1000,%s,5,,\n", sym, c, c+1, c-1, c, c, p, stamp)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: bhav.URL("cm{DD}{MON}{YYYY}bhav.csv", d), Method: zip.Deflate, Modified: d.At(18 * 60)})
	w.Write([]byte(csv.String()))
	zw.Close()
	return buf.Bytes()
}

// stocks makes n symbols S00..S(n-1) with the same close and previous close.
func stocks(n int, close, prev float64) []string {
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, fmt.Sprintf("S%02d %v %v", i, close, prev))
	}
	return out
}

type world struct {
	t   *testing.T
	nse *fakeNSE
	s   *Syncer
	db  interface{ Close() error }
	now time.Time
}

func newWorld(t *testing.T, start, now string) *world {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(ctx, filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	nse := &fakeNSE{files: map[string][]byte{}, status: map[string]int{}}
	srv := httptest.NewTLSServer(nse)
	t.Cleanup(srv.Close)

	cfg := &config.Config{}
	cfg.Market.CloseMinute = 15*60 + 30
	cfg.Fetch.LegacyBhavURL = srv.URL + "/{YYYY}/{MON}/cm{DD}{MON}{YYYY}bhav.csv.zip"
	cfg.Fetch.UDiFFBhavURL = srv.URL + "/u/{YYYYMMDD}.zip"
	cfg.Prices = config.Prices{StartDate: pit.MustDate(start), UDiFFFrom: pit.MustDate("2099-01-01"), Series: []string{"EQ"},
		PublishAfterMinute: 19*60 + 30, PendingDays: 3, MissedSessionShare: 0.5}

	w := &world{t: t, nse: nse, now: mustIST(now)}
	nowFn := func() time.Time { return w.now }
	rawDir := filepath.Join(dir, "raw")
	t.Cleanup(func() { // saved raw files are read-only
		filepath.WalkDir(rawDir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				os.Chmod(p, 0o644)
			}
			return nil
		})
	})
	w.s = &Syncer{
		Cfg: cfg, DB: db, Now: nowFn,
		Client: &fetch.Client{HTTP: srv.Client(), UserAgent: "ua", Referer: "ref", MinGap: 3 * time.Second,
			Sleep: func(context.Context, time.Duration) error { return nil }},
		Raw: &raw.Store{Dir: rawDir, DB: db, Now: nowFn},
		Ing: &prices.Ingester{DB: db, Series: map[string]bool{"EQ": true}, Now: nowFn},
	}
	return w
}

func mustIST(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, pit.IST)
	if err != nil {
		panic(err)
	}
	return t
}

func (w *world) publish(date string, rows []string) {
	d := pit.MustDate(date)
	w.nse.files[path(d)] = legacyZip(w.t, d, rows)
}

func (w *world) run() Summary {
	w.t.Helper()
	sum, err := w.s.Run(context.Background(), pit.MustDate("2099-01-01"), 0)
	if err != nil {
		w.t.Fatal(err)
	}
	return sum
}

func (w *world) status(date string) string {
	var st string
	w.s.DB.QueryRow(`SELECT status FROM bhavcopy_days WHERE trade_date = ?`, date).Scan(&st)
	return st
}

// Week of 2 Jan 2006 (Mon–Fri), with Wednesday a holiday. "Now" is the following
// Monday evening, before that day's file is due.
func TestCatchUpWeekWithHoliday(t *testing.T) {
	w := newWorld(t, "2006-01-02", "2006-01-09 18:00")
	for _, d := range []string{"2006-01-02", "2006-01-03", "2006-01-05", "2006-01-06"} {
		w.publish(d, stocks(25, 100, 100))
	}
	sum := w.run()
	if sum.Days != 4 || sum.Holidays != 1 || sum.Requests != 5 {
		t.Fatalf("summary = %+v, want 4 days, 1 holiday, 5 requests", sum)
	}
	if !strings.Contains(sum.StoppedFor, "isn't due") {
		t.Fatalf("stopped for %q, want today's file not due yet", sum.StoppedFor)
	}
	if w.status("2006-01-04") != "no_file" || w.status("2006-01-05") != "ok" {
		t.Fatalf("statuses: 4th %q, 5th %q", w.status("2006-01-04"), w.status("2006-01-05"))
	}
	for _, p := range w.nse.requests {
		if strings.Contains(p, "07JAN") || strings.Contains(p, "08JAN") {
			t.Fatalf("weekend requested: %s", p)
		}
	}

	// A second run asks NSE for nothing it already has.
	before := len(w.nse.requests)
	w.run()
	if len(w.nse.requests) != before {
		t.Fatalf("second run sent %d requests", len(w.nse.requests)-before)
	}
}

// A 404 for a recent day may just mean "not published yet": no holiday is recorded.
func TestRecentMissingDayIsPendingNotHoliday(t *testing.T) {
	w := newWorld(t, "2006-01-02", "2006-01-03 21:00")
	w.publish("2006-01-02", stocks(25, 100, 100))
	sum := w.run()
	if sum.Days != 1 || sum.Holidays != 0 || !strings.Contains(sum.StoppedFor, "may still publish") {
		t.Fatalf("summary = %+v", sum)
	}
	if w.status("2006-01-03") != "" {
		t.Fatalf("pending day recorded as %q", w.status("2006-01-03"))
	}
}

// A file saved earlier but never ingested (a crash between the two) is read from the
// raw store, not downloaded again.
func TestResumeFromRawStore(t *testing.T) {
	w := newWorld(t, "2006-01-02", "2006-01-02 21:00")
	d := pit.MustDate("2006-01-02")
	if _, err := w.s.Raw.Save(context.Background(), Source, d.String(), "", ".csv.zip", legacyZip(t, d, stocks(25, 100, 100))); err != nil {
		t.Fatal(err)
	}
	sum := w.run()
	if sum.Days != 1 || sum.FromCache != 1 || len(w.nse.requests) != 0 {
		t.Fatalf("summary = %+v, requests %v", sum, w.nse.requests)
	}
}

// Budget day 2020: NSE traded on Saturday 1 Feb. Monday's previous closes match
// Saturday, not Friday, so the Saturday file must be found and ingested first.
func TestMissedWeekendSessionIsFetched(t *testing.T) {
	w := newWorld(t, "2020-01-31", "2020-02-03 21:00")
	w.publish("2020-01-31", stocks(25, 100, 99)) // Friday
	w.publish("2020-02-01", stocks(25, 95, 100)) // Saturday session
	w.publish("2020-02-03", stocks(25, 96, 95))  // Monday: prev close = Saturday's 95
	sum := w.run()
	if sum.Days != 3 {
		t.Fatalf("summary = %+v; Saturday session not found", sum)
	}
	if w.status("2020-02-01") != "ok" || w.status("2020-02-02") != "no_file" {
		t.Fatalf("Sat %q Sun %q", w.status("2020-02-01"), w.status("2020-02-02"))
	}
}

// Normal weekends are never requested when previous closes match.
func TestNormalWeekendNotRequested(t *testing.T) {
	w := newWorld(t, "2020-01-31", "2020-02-03 21:00")
	w.publish("2020-01-31", stocks(25, 100, 99))
	w.publish("2020-02-03", stocks(25, 101, 100))
	w.run()
	for _, p := range w.nse.requests {
		if strings.Contains(p, "01FEB") || strings.Contains(p, "02FEB") {
			t.Fatalf("weekend requested: %s", p)
		}
	}
}

func TestBlockStopsAndStoresNothing(t *testing.T) {
	cases := []struct {
		name   string
		status int
		want   string
	}{
		{"403", 403, "403"},
		{"html with 200", 200, "web page instead"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t, "2006-01-02", "2006-01-09 21:00")
			w.publish("2006-01-02", stocks(25, 100, 100))
			w.nse.status[path(pit.MustDate("2006-01-03"))] = tc.status
			sum := w.run()
			if sum.Days != 1 || !strings.Contains(sum.StoppedFor, tc.want) {
				t.Fatalf("summary = %+v, want stop reason containing %q", sum, tc.want)
			}
			var n int
			w.s.DB.QueryRow(`SELECT count(*) FROM raw_files`).Scan(&n)
			if n != 1 {
				t.Fatalf("raw files = %d, want 1 (the block page must not be stored)", n)
			}
		})
	}
}
