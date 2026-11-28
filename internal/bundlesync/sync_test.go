package bundlesync

import (
	"archive/zip"
	"bytes"
	"context"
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
	"github.com/AnkitSinha0/stockup/internal/raw"
	"github.com/AnkitSinha0/stockup/internal/store"
)

type fakeNSE struct {
	mu       sync.Mutex
	files    map[string][]byte
	html     map[string]bool
	requests []string
}

func (f *fakeNSE) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.URL.Path)
	if f.html[r.URL.Path] {
		w.Write([]byte("<html>please enable javascript</html>"))
		return
	}
	if body, ok := f.files[r.URL.Path]; ok {
		w.Write(body)
		return
	}
	w.WriteHeader(404)
}

func bundlePath(d pit.Date) string { return bhav.URL("/PR{DD}{MM}{YY}.zip", d) }

func bundleZip(t *testing.T, d pit.Date) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range []string{"Bc", "Pd"} {
		w, _ := zw.Create(n + bhav.URL("{DD}{MM}{YY}", d) + ".csv")
		w.Write([]byte("x"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type world struct {
	nse *fakeNSE
	s   *Syncer
	now time.Time
}

// newWorld sets up a database whose price calendar says: the given days traded ("ok")
// or were holidays ("no_file").
func newWorld(t *testing.T, now string, calendar map[string]string) *world {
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
	nse := &fakeNSE{files: map[string][]byte{}, html: map[string]bool{}}
	srv := httptest.NewTLSServer(nse)
	t.Cleanup(srv.Close)

	n, err := time.ParseInLocation("2006-01-02 15:04", now, pit.IST)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{nse: nse, now: n}
	nowFn := func() time.Time { return w.now }
	rawDir := filepath.Join(dir, "raw")
	t.Cleanup(func() {
		filepath.WalkDir(rawDir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				os.Chmod(p, 0o644)
			}
			return nil
		})
	})
	rs := &raw.Store{Dir: rawDir, DB: db, Now: nowFn}
	// One stand-in price file for every "ok" calendar day.
	price, err := rs.Save(ctx, "nse_bhavcopy", "stand-in", "https://x/", ".zip", []byte("p"))
	if err != nil {
		t.Fatal(err)
	}
	for d, st := range calendar {
		var id any
		if st == "ok" {
			id = price.ID
		}
		if _, err := db.Exec(`INSERT INTO bhavcopy_days VALUES (?, ?, ?, 1)`, d, st, id); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &config.Config{}
	cfg.Fetch.BundleURL = srv.URL + "/PR{DD}{MM}{YY}.zip"
	cfg.Prices.PendingDays = 3
	cfg.Bundle.StartDate = pit.MustDate("2010-01-04")
	w.s = &Syncer{Cfg: cfg, DB: db, Raw: rs, Now: nowFn,
		Client: &fetch.Client{HTTP: srv.Client(), UserAgent: "ua", Referer: "ref", MinGap: 3 * time.Second,
			Sleep: func(context.Context, time.Duration) error { return nil }}}
	return w
}

func (w *world) publish(t *testing.T, days ...string) {
	for _, d := range days {
		w.nse.files[bundlePath(pit.MustDate(d))] = bundleZip(t, pit.MustDate(d))
	}
}

func (w *world) status(date string) string {
	var st string
	w.s.DB.QueryRow(`SELECT status FROM bundle_days WHERE trade_date = ?`, date).Scan(&st)
	return st
}

// The price calendar decides what is requested: never a holiday, never before the
// archive's start date. A trading day with no bundle is a recorded gap.
func TestFollowsPriceCalendar(t *testing.T) {
	w := newWorld(t, "2010-01-20 21:00", map[string]string{
		"2009-12-31": "ok", // before pr_bundle.start_date
		"2010-01-04": "ok", "2010-01-05": "ok", "2010-01-06": "no_file", "2010-01-07": "ok",
	})
	w.publish(t, "2010-01-04", "2010-01-07")
	sum, err := w.s.Run(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Days != 2 || sum.Missing != 1 || sum.Requests != 3 || sum.StoppedFor != "" {
		t.Fatalf("summary = %+v, requests %v", sum, w.nse.requests)
	}
	for _, r := range w.nse.requests {
		if strings.Contains(r, "060110") || strings.Contains(r, "311209") {
			t.Errorf("requested %s (holiday or before start)", r)
		}
	}
	if w.status("2010-01-05") != "no_file" || w.status("2010-01-07") != "ok" {
		t.Errorf("statuses: %s %s", w.status("2010-01-05"), w.status("2010-01-07"))
	}
	again, err := w.s.Run(context.Background(), 0)
	if err != nil || again.Requests != 0 {
		t.Fatalf("re-run: %+v %v", again, err)
	}
}

// NSE's PR020118.zip holds 2 Jan 2019's files. The day gets no bundle, the file is
// kept as evidence, and the run goes on.
func TestWrongDayBundleIsRecordedAndSkipped(t *testing.T) {
	w := newWorld(t, "2018-01-20 21:00", map[string]string{"2018-01-01": "ok", "2018-01-02": "ok", "2018-01-03": "ok"})
	w.publish(t, "2018-01-01", "2018-01-03")
	w.nse.files[bundlePath(pit.MustDate("2018-01-02"))] = bundleZip(t, pit.MustDate("2019-01-02"))
	sum, err := w.s.Run(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Days != 2 || sum.WrongDay != 1 || w.status("2018-01-02") != "no_file" || w.status("2018-01-03") != "ok" {
		t.Fatalf("summary %+v, status %q", sum, w.status("2018-01-02"))
	}
	var n int
	w.s.DB.QueryRow(`SELECT count(*) FROM raw_files WHERE source = ? AND logical_key = '2018-01-02'`, Source).Scan(&n)
	if n != 1 {
		t.Errorf("wrong-day file kept %d times, want 1 (as evidence)", n)
	}
}

func TestRecentGapWaits(t *testing.T) {
	w := newWorld(t, "2010-01-05 21:00", map[string]string{"2010-01-04": "ok", "2010-01-05": "ok"})
	w.publish(t, "2010-01-04")
	sum, err := w.s.Run(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Days != 1 || !strings.Contains(sum.StoppedFor, "may still publish") || w.status("2010-01-05") != "" {
		t.Fatalf("summary = %+v, status %q", sum, w.status("2010-01-05"))
	}
}

func TestWebPageStopsAndStoresNothing(t *testing.T) {
	w := newWorld(t, "2010-01-20 21:00", map[string]string{"2010-01-04": "ok", "2010-01-05": "ok"})
	w.nse.html[bundlePath(pit.MustDate("2010-01-04"))] = true
	w.publish(t, "2010-01-05")
	sum, err := w.s.Run(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Days != 0 || !strings.Contains(sum.StoppedFor, "web page") || w.status("2010-01-04") != "" {
		t.Fatalf("summary = %+v", sum)
	}
	var n int
	w.s.DB.QueryRow(`SELECT count(*) FROM raw_files WHERE source = ?`, Source).Scan(&n)
	if n != 0 {
		t.Errorf("%d bundle files stored", n)
	}
}
