package filingsync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AnkitSinha0/stockup/internal/config"
	"github.com/AnkitSinha0/stockup/internal/fetch"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/raw"
	"github.com/AnkitSinha0/stockup/internal/security"
	"github.com/AnkitSinha0/stockup/internal/store"
)

// fakeNSE serves list responses keyed by "p=<period>&f=<from>" or "i&f=<from>", and files
// by path. Everything else is a 404.
type fakeNSE struct {
	mu       sync.Mutex
	lists    map[string]string
	files    map[string]string
	requests []string
}

func (f *fakeNSE) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := r.URL.Query()
	key := r.URL.Path
	switch r.URL.Path {
	case "/r":
		key = "p=" + q.Get("p") + "&f=" + q.Get("f")
	case "/i":
		key = "i&f=" + q.Get("f")
	}
	f.requests = append(f.requests, key)
	if body, ok := f.lists[key]; ok {
		w.Write([]byte(body))
		return
	}
	if body, ok := f.files[r.URL.Path]; ok {
		w.Write([]byte(body))
		return
	}
	if r.URL.Path == "/" {
		w.WriteHeader(403) // NSE's home page often answers 403 but still sets cookies
		return
	}
	w.WriteHeader(404)
}

type world struct {
	nse  *fakeNSE
	s    *Syncer
	srv  *httptest.Server
	now  time.Time
	host string
}

func newWorld(t *testing.T, now string) *world {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	w := &world{nse: &fakeNSE{lists: map[string]string{}, files: map[string]string{}}}
	w.srv = httptest.NewTLSServer(w.nse)
	t.Cleanup(w.srv.Close)
	u, _ := url.Parse(w.srv.URL)
	w.host = u.Host
	n, err := time.ParseInLocation("2006-01-02 15:04", now, pit.IST)
	if err != nil {
		t.Fatal(err)
	}
	w.now = n
	w.s = w.syncer(t, ctx, dir, "a.db")
	return w
}

// syncer opens a database in dir (sharing the raw folder) and wires a Syncer to the fake.
func (w *world) syncer(t *testing.T, ctx context.Context, dir, dbName string) *Syncer {
	t.Helper()
	db, err := store.Open(ctx, filepath.Join(dir, dbName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	rawDir := filepath.Join(dir, "raw")
	t.Cleanup(func() {
		filepath.WalkDir(rawDir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				os.Chmod(p, 0o644) // raw files are read-only; let TempDir clean up
			}
			return nil
		})
	})
	nowFn := func() time.Time { return w.now }
	// ACME: one security, ISIN INE467B01029 and symbol ACME since 2010.
	sec, err := security.Create(ctx, db, "test", w.now)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []security.Label{
		{Security: sec, Kind: security.ISIN, Value: "INE467B01029", ValidFrom: pit.MustDate("2010-01-01")},
		{Security: sec, Kind: security.NSESymbol, Value: "ACME", ValidFrom: pit.MustDate("2010-01-01")},
	} {
		if err := security.AddLabel(ctx, db, l, w.now); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &config.Config{}
	cfg.Filings = config.Filings{
		HomeURL:           w.srv.URL + "/",
		ResultsListURL:    w.srv.URL + "/r?p={PERIOD}&f={FROM}&t={TO}",
		IntegratedListURL: w.srv.URL + "/i?f={FROM}&t={TO}&s={SIZE}",
		XBRLHosts:         []string{w.host},
		ResultsFrom:       "2025-01", ResultsPeriods: []string{"Quarterly"},
		IntegratedFrom: "2025-02", IntegratedPageSize: 1000, RelistDays: 15,
	}
	return &Syncer{Cfg: cfg, DB: db, Raw: &raw.Store{Dir: rawDir, DB: db, Now: nowFn}, Now: nowFn,
		Client: &fetch.Client{HTTP: w.srv.Client(), UserAgent: "ua", Referer: "ref", MinGap: 3 * time.Second,
			Sleep: func(context.Context, time.Duration) error { return nil }}}
}

func resultsRow(seq, symbol, isin, consol, to, broadcast, xbrlURL string) string {
	return `{"seqNumber":"` + seq + `","symbol":"` + symbol + `","isin":"` + isin + `","companyName":"X","consolidated":"` + consol +
		`","audited":"Audited","cumulative":"Non-cumulative","fromDate":"01-Oct-2024","toDate":"` + to +
		`","broadCastDate":"` + broadcast + `","filingDate":"-","exchdisstime":null,"period":"Quarterly","bank":"N","xbrl":"` + xbrlURL + `"}`
}

const acmeXBRL = `<?xml version="1.0"?>
<xbrli:xbrl xmlns:xbrli="http://www.xbrl.org/2003/instance" xmlns:iso4217="http://www.xbrl.org/2003/iso4217" xmlns:in-bse-fin="http://www.bseindia.com/xbrl/fin/2020-03-31/in-bse-fin">
<xbrli:unit id="INR"><xbrli:measure>iso4217:INR</xbrli:measure></xbrli:unit>
<xbrli:context id="OneD"><xbrli:entity><xbrli:identifier scheme="http://www.nseindia.com/NSESymbol">ACME</xbrli:identifier></xbrli:entity><xbrli:period><xbrli:startDate>2024-10-01</xbrli:startDate><xbrli:endDate>2024-12-31</xbrli:endDate></xbrli:period></xbrli:context>
<xbrli:context id="FourD"><xbrli:entity><xbrli:identifier scheme="http://www.nseindia.com/NSESymbol">ACME</xbrli:identifier></xbrli:entity><xbrli:period><xbrli:startDate>2024-04-01</xbrli:startDate><xbrli:endDate>2024-12-31</xbrli:endDate></xbrli:period></xbrli:context>
<in-bse-fin:DateOfStartOfReportingPeriod contextRef="OneD">2024-10-01</in-bse-fin:DateOfStartOfReportingPeriod>
<in-bse-fin:DateOfEndOfReportingPeriod contextRef="OneD">2024-12-31</in-bse-fin:DateOfEndOfReportingPeriod>
<in-bse-fin:DateOfStartOfReportingPeriod contextRef="FourD">2024-04-01</in-bse-fin:DateOfStartOfReportingPeriod>
<in-bse-fin:DateOfEndOfReportingPeriod contextRef="FourD">2024-12-31</in-bse-fin:DateOfEndOfReportingPeriod>
<in-bse-fin:NatureOfReportStandaloneConsolidated contextRef="OneD">Consolidated</in-bse-fin:NatureOfReportStandaloneConsolidated>
<in-bse-fin:RevenueFromOperations contextRef="OneD" unitRef="INR" decimals="-5">640000000000</in-bse-fin:RevenueFromOperations>
<in-bse-fin:RevenueFromOperations contextRef="FourD" unitRef="INR" decimals="-5">1900000000000</in-bse-fin:RevenueFromOperations>
<in-bse-fin:BorrowingsCurrent contextRef="OneI" unitRef="INR" decimals="-5">5000000</in-bse-fin:BorrowingsCurrent>
</xbrli:xbrl>`

// setup publishes: January 2025 has ACME's consolidated and standalone filings plus a filing
// by an unknown company whose link points at another host; February's integrated list has
// one governance row.
func (w *world) setup() {
	base := w.srv.URL + "/corporate/xbrl/"
	w.nse.lists["p=Quarterly&f=01-01-2025"] = `[` +
		resultsRow("101", "ACME", "INE467B01029", "Non-Consolidated", "31-Dec-2024", "20-Jan-2025 18:00:00", base+"ACME_S.xml") + `,` +
		resultsRow("102", "ACME", "INE467B01029", "Consolidated", "31-Dec-2024", "20-Jan-2025 18:05:00", base+"ACME_C.xml") + `,` +
		resultsRow("103", "OTHER", "", "Non-Consolidated", "31-Dec-2024", "21-Jan-2025 10:00:00", "https://evil.example/corporate/xbrl/X.xml") + `]`
	w.nse.lists["p=Quarterly&f=01-02-2025"] = `[]`
	w.nse.lists["i&f=01-02-2025"] = `{"data":[{"seq_Id":"9","symbol":"ACME","cmName":"Acme","qe_Date":"31-DEC-2024","consolidated":null,"audited":null,"broadcast_Date":"03-Feb-2025 10:00:00","creation_Date":"03-Feb-2025 09:59:00","revised_Date":null,"type":"Integrated Filing- Governance","type_Sub":"Original","xbrl":"` + base + `GOV.xml"}],"totalCount":1}`
	w.nse.files["/corporate/xbrl/ACME_C.xml"] = acmeXBRL
	// ACME_S.xml is missing from the archive: 404.
}

func count(t *testing.T, s *Syncer, q string, args ...any) int {
	t.Helper()
	var n int
	if err := s.DB.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func TestListsDocsAndRebuild(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, "2025-02-20 21:00")
	w.setup()
	var sum Summary
	if err := w.s.Lists(ctx, 0, &sum); err != nil {
		t.Fatal(err)
	}
	if sum.StoppedFor != "" || sum.ListsFetched != 3 || sum.ListRows != 4 {
		t.Fatalf("lists: %+v", sum)
	}
	// January ended more than relist_days before "now": complete. February: fetched again.
	if c := count(t, w.s, `SELECT complete FROM result_lists WHERE month = '2025-01'`); c != 1 {
		t.Error("January should be complete")
	}
	if c := count(t, w.s, `SELECT COUNT(*) FROM result_lists WHERE month = '2025-02' AND complete = 0`); c != 2 {
		t.Errorf("February lists incomplete = %d, want 2", c)
	}
	if n := count(t, w.s, `SELECT COUNT(*) FROM result_filings WHERE security_id IS NOT NULL AND resolved_by = 'isin@period_end'`); n != 2 {
		t.Errorf("ACME rows matched by ISIN = %d, want 2", n)
	}
	if n := count(t, w.s, `SELECT COUNT(*) FROM result_filings WHERE symbol = 'ACME' AND api = 'integrated' AND resolved_by = 'nse_symbol@period_end'`); n != 1 {
		t.Errorf("integrated row (no ISIN) should match by symbol")
	}
	if n := count(t, w.s, `SELECT available_at FROM result_filings WHERE seq = '102'`); pit.FormatIST(pit.FromUnix(int64(n))) != "2025-01-20 18:05:00 IST" {
		t.Errorf("available_at = %s", pit.FormatIST(pit.FromUnix(int64(n))))
	}

	// Documents: consolidated first; the governance row has nothing to fetch; the foreign
	// link is never requested.
	w.nse.requests = nil
	if err := w.s.Docs(ctx, 0, &sum); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(w.nse.requests, " ")
	if got != "/corporate/xbrl/ACME_C.xml /corporate/xbrl/ACME_S.xml" {
		t.Errorf("requests = %q, want consolidated then standalone, nothing else", got)
	}
	for name, want := range map[string]string{"ACME_C": "ok", "ACME_S": "not_found", "X": "bad_link"} {
		var st string
		w.s.DB.QueryRow(`SELECT status FROM xbrl_docs WHERE name = ?`, name).Scan(&st)
		if st != want {
			t.Errorf("%s status = %q, want %q", name, st, want)
		}
	}
	if count(t, w.s, `SELECT COUNT(*) FROM xbrl_docs WHERE name = 'GOV'`) != 0 {
		t.Error("a governance filing has no results to download")
	}
	var view, start, end string
	var facts int
	w.s.DB.QueryRow(`SELECT view, period_start, period_end, facts FROM xbrl_parses WHERE doc_name = 'ACME_C'`).Scan(&view, &start, &end, &facts)
	if view != "consolidated" || start != "2024-10-01" || end != "2024-12-31" || facts != 3 {
		t.Errorf("parse = %s %s..%s %d facts, want consolidated, the quarter, 3 (quarter + YTD revenue + rebuilt OneI)", view, start, end, facts)
	}
	if n := count(t, w.s, `SELECT COUNT(*) FROM xbrl_facts f JOIN xbrl_elements e ON e.id = f.element_id
		WHERE e.name = 'BorrowingsCurrent' AND f.is_instant = 1 AND f.period_end = '2024-12-31' AND f.value = 5000000`); n != 1 {
		t.Error("the instant OneI should be rebuilt from OneD's end")
	}

	// A re-run: January is complete and every document was tried, so only February's two
	// lists (plus nothing else) are requested.
	w.nse.requests = nil
	sum = Summary{}
	if err := w.s.Lists(ctx, 0, &sum); err != nil {
		t.Fatal(err)
	}
	if err := w.s.Docs(ctx, 0, &sum); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(w.nse.requests, " "); got != "p=Quarterly&f=01-02-2025 i&f=01-02-2025" {
		t.Errorf("re-run requests = %q", got)
	}

	// Rebuild: a fresh database fed only from the raw store ends up with the same rows.
	// Like `stockup rebuild prices`, the new database starts with a copy of the raw-file
	// registry (internal/rebuild copies raw_files).
	dir := filepath.Dir(w.s.Raw.Dir)
	fresh := w.syncer(t, ctx, dir, "b.db")
	fresh.Client = nil
	if _, err := fresh.DB.Exec(`ATTACH DATABASE ? AS live`, filepath.Join(dir, "a.db")); err != nil {
		t.Fatal(err)
	}
	if _, err := fresh.DB.Exec(`INSERT INTO raw_files SELECT * FROM live.raw_files`); err != nil {
		t.Fatal(err)
	}
	if _, err := fresh.DB.Exec(`DETACH DATABASE live`); err != nil {
		t.Fatal(err)
	}
	var isum Summary
	if err := fresh.Ingest(ctx, &isum); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM result_filings`,
		`SELECT COUNT(*) FROM result_filings WHERE security_id IS NOT NULL`,
		`SELECT COUNT(*) FROM xbrl_parses WHERE status = 'ok'`,
		`SELECT COUNT(*) FROM xbrl_facts`,
	} {
		if a, b := count(t, w.s, q), count(t, fresh, q); a != b {
			t.Errorf("%s: %d live vs %d rebuilt", q, a, b)
		}
	}
	if n := count(t, fresh, `SELECT COUNT(*) FROM result_lists WHERE complete = 1`); n != 1 {
		t.Errorf("rebuilt complete lists = %d, want 1 (January)", n)
	}
}

func TestBlockPageStopsTheRun(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, "2025-02-20 21:00")
	w.setup()
	w.nse.lists["p=Quarterly&f=01-01-2025"] = "<!DOCTYPE html><html>Access Denied</html>"
	var sum Summary
	if err := w.s.Lists(ctx, 0, &sum); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sum.StoppedFor, "usually a block") || count(t, w.s, `SELECT COUNT(*) FROM raw_files`) != 0 {
		t.Errorf("stopped for %q; a block page must stop the run and store nothing", sum.StoppedFor)
	}

	w2 := newWorld(t, "2025-02-20 21:00")
	w2.setup()
	if err := w2.s.Lists(ctx, 0, &sum); err != nil {
		t.Fatal(err)
	}
	w2.nse.files["/corporate/xbrl/ACME_C.xml"] = "<html><body>maintenance</body></html>"
	sum = Summary{}
	if err := w2.s.Docs(ctx, 0, &sum); err != nil {
		t.Fatal(err)
	}
	// ACME_C is first in line, so the run stops before anything is recorded or stored.
	if !strings.Contains(sum.StoppedFor, "web page instead of ACME_C") || count(t, w2.s, `SELECT COUNT(*) FROM xbrl_docs`) != 0 ||
		count(t, w2.s, `SELECT COUNT(*) FROM raw_files WHERE source = ?`, DocSource) != 0 {
		t.Errorf("stopped for %q", sum.StoppedFor)
	}
}

func TestAllowedLink(t *testing.T) {
	s := &Syncer{Cfg: &config.Config{}}
	s.Cfg.Filings.XBRLHosts = []string{"nsearchives.nseindia.in", "nsearchives.nseindia.com"}
	for link, want := range map[string]bool{
		"https://nsearchives.nseindia.in/corporate/xbrl/INDAS_1_2.xml":      true,
		"https://NSEARCHIVES.nseindia.com/corporate/xbrl/A.XML":             true,
		"http://nsearchives.nseindia.in/corporate/xbrl/A.xml":               false,
		"https://nsearchives.nseindia.in:8443/corporate/xbrl/A.xml":         false,
		"https://nsearchives.nseindia.in.evil.example/corporate/xbrl/A.xml": false,
		"https://nsearchives.nseindia.in/corporate/xbrl/../../etc/A.xml":    false,
		"https://nsearchives.nseindia.in/content/A.xml":                     false,
		"https://nsearchives.nseindia.in/corporate/xbrl/A.xml?redirect=x":   false,
		"https://user@nsearchives.nseindia.in/corporate/xbrl/A.xml":         false,
		"https://nsearchives.nseindia.in/corporate/xbrl/INDAS_1_2.xml.exe":  false,
	} {
		if got := s.allowedLink(link); got != want {
			t.Errorf("%s: %v, want %v", link, got, want)
		}
	}
}

func TestJobKeysRoundTrip(t *testing.T) {
	for _, j := range []ListJob{{"results", "Half-Yearly", "2019-03"}, {"integrated", "All", "2025-11"}} {
		back, err := jobFromKey(j.Key())
		if err != nil || back != j {
			t.Errorf("%+v → %q → %+v %v", j, j.Key(), back, err)
		}
	}
	if _, err := jobFromKey("results_Quarterly_2019-3"); err == nil {
		t.Error("a bad month must fail")
	}
}
