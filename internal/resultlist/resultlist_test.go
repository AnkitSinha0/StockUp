package resultlist

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnkitSinha0/stockup/internal/pit"
)

// Shaped like the real responses of the 2026-12-06 spike (values made up).
const resultsBody = `[
{"audited":"Audited","bank":"N","broadCastDate":"09-Jan-2025 21:39:43","companyName":"Acme Limited","consolidated":"Consolidated","cumulative":"Non-cumulative","exchdisstime":"09-Jan-2025 21:40:06","filingDate":"09-Jan-2025 21:39","fromDate":"01-Oct-2024","toDate":"31-Dec-2024","isin":"INE467B01029","period":"Quarterly","seqNumber":"1189599","symbol":"acme","xbrl":"https://nsearchives.nseindia.in/corporate/xbrl/INDAS_117182_1341298_09012025093940.xml"},
{"audited":"Un-Audited","bank":"B","broadCastDate":null,"companyName":"Acme Bank","consolidated":"Non-Consolidated","cumulative":"Cumulative","exchdisstime":"05-Nov-2018 19:24:17","filingDate":"05-Nov-2018 19:20","fromDate":"01-Apr-2018","toDate":"30-Sep-2018","isin":"INE000000000","period":"Quarterly","seqNumber":"1050464","symbol":"ACMEBANK","xbrl":"https://nsearchives.nseindia.in/corporate/xbrl/-"}
]`

const integratedBody = `{"data":[
{"seq_Id":"124709","symbol":"UDS","cmName":"Updater","qe_Date":"30-SEP-2025","consolidated":"Consolidated","audited":"Un-Audited","broadcast_Date":null,"creation_Date":"05-Nov-2025 23:34:46","revised_Date":"05-NOV-2025 23:34:46","type":"Integrated Filing- Financials","type_Sub":"Revision","xbrl":"https://nsearchives.nseindia.in/corporate/xbrl/INTEGRATED_FILING_INDAS_1566303_05112025113446_WEB.xml"},
{"seq_Id":"124700","symbol":"GOV","cmName":"Gov Ltd","qe_Date":"30-SEP-2025","consolidated":null,"audited":null,"broadcast_Date":"05-Nov-2025 20:00:00","creation_Date":"05-Nov-2025 19:59:00","revised_Date":null,"type":"Integrated Filing- Governance","type_Sub":"Original","xbrl":"https://nsearchives.nseindia.in/corporate/xbrl/INTEGRATED_FILING_GOV_1.xml"}
],"size":500,"page":-1,"totalCount":2}`

func TestParseResults(t *testing.T) {
	rows, notes, err := ParseResults([]byte(resultsBody), "Quarterly")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	a := rows[0]
	if a.Symbol != "ACME" || a.ISIN != "INE467B01029" || a.From != "2024-10-01" || a.To != "2024-12-31" ||
		a.View != "consolidated" || a.Seq != "1189599" || a.Bank || !a.HasResult {
		t.Errorf("row 0 = %+v", a)
	}
	// NSE prints India time without saying so: 21:39:43 IST is 16:09:43 UTC.
	if want := time.Date(2025, 1, 9, 16, 9, 43, 0, time.UTC); !a.Broadcast.Equal(want) {
		t.Errorf("broadcast = %v, want %v", a.Broadcast.UTC(), want)
	}
	if XBRLName(a.XBRL) != "INDAS_117182_1341298_09012025093940" {
		t.Errorf("xbrl name = %q", XBRLName(a.XBRL))
	}
	b := rows[1]
	if b.View != "standalone" || !b.Bank || b.XBRL != "" || b.ISIN != "" || !b.Broadcast.IsZero() {
		t.Errorf("row 1 = %+v", b)
	}
	// No broadcast time: the later of filingDate and exchdisstime, marked estimated.
	at, est, ok := b.Available()
	if !ok || !est || pit.FormatIST(at) != "2018-11-05 19:24:17 IST" {
		t.Errorf("available = %v %v %v", pit.FormatIST(at), est, ok)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "INE000000000") {
		t.Errorf("notes = %q (a bad check digit must be reported, not stored)", notes)
	}
}

func TestParseIntegrated(t *testing.T) {
	rows, notes, err := ParseIntegrated([]byte(integratedBody))
	if err != nil || len(notes) != 0 {
		t.Fatal(err, notes)
	}
	r := rows[0]
	if r.To != "2025-09-30" || r.From != "" || r.Kind != "Revision" || r.View != "consolidated" || !r.HasResult || r.ListPeriod != IntegratedList {
		t.Errorf("row 0 = %+v", r)
	}
	if at, est, ok := r.Available(); !ok || !est || pit.FormatIST(at) != "2025-11-05 23:34:46 IST" {
		t.Errorf("revision available = %s %v %v (no broadcast: revised_Date, upper case month)", pit.FormatIST(at), est, ok)
	}
	if rows[1].HasResult || rows[1].View != "unknown" {
		t.Errorf("governance row = %+v", rows[1])
	}
}

func TestRejects(t *testing.T) {
	if _, _, err := ParseResults([]byte("<html>Access Denied</html>"), "Quarterly"); !errors.Is(err, ErrNotList) {
		t.Errorf("html: %v", err)
	}
	if _, _, err := ParseIntegrated([]byte(`{"data":[],"totalCount":3}`)); err == nil || !strings.Contains(err.Error(), "0 of 3") {
		t.Errorf("short page: %v", err)
	}
	if _, _, err := ParseIntegrated([]byte(`[]`)); err == nil {
		t.Error("a list where a page object belongs must fail")
	}
	// A stale totalCount below the rows sent (seen 2026-12-07: 3,222 rows, totalCount 7) is
	// not a cut-off: every row is kept, with a note.
	stale := strings.Replace(integratedBody, `"totalCount":2`, `"totalCount":1`, 1)
	if rows, notes, err := ParseIntegrated([]byte(stale)); err != nil || len(rows) != 2 || len(notes) != 1 {
		t.Errorf("stale total: %d rows, notes %q, err %v", len(rows), notes, err)
	}
	if _, _, err := ParseResults([]byte(resultsBody), "Annual"); err == nil || !strings.Contains(err.Error(), `period "Quarterly" in the Annual list`) {
		t.Errorf("wrong list: %v", err)
	}
	bad := strings.Replace(resultsBody, `"01-Oct-2024"`, `"2024-10-01"`, 1)
	if _, _, err := ParseResults([]byte(bad), "Quarterly"); err == nil || !strings.Contains(err.Error(), "fromDate") {
		t.Errorf("bad date: %v", err)
	}
}

// TestRealLists parses saved real responses in $STOCKUP_LIST_DIR: files named *results*.json
// or *integrated*.json are read with that API (results lists' period comes from their rows).
func TestRealLists(t *testing.T) {
	dir := os.Getenv("STOCKUP_LIST_DIR")
	if dir == "" {
		t.Skip("set STOCKUP_LIST_DIR to a folder of saved list responses")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, p := range files {
		body, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(strings.TrimSpace(string(body)), "{") {
			rows, _, err := ParseIntegrated(body)
			t.Logf("%s: integrated, %d rows, err %v", filepath.Base(p), len(rows), err)
			if err != nil {
				t.Error(err)
			}
			continue
		}
		period := "Quarterly"
		if strings.Contains(string(body[:min(len(body), 2000)]), `"period":"Annual"`) {
			period = "Annual"
		}
		rows, notes, err := ParseResults(body, period)
		t.Logf("%s: %s, %d rows, %d notes, err %v", filepath.Base(p), period, len(rows), len(notes), err)
		if err != nil {
			t.Error(err)
		}
	}
}
