// Package resultlist reads NSE's lists of company results filings. Each list row says who
// filed, for which period, consolidated or standalone, when NSE broadcast it, and where the
// machine-readable XBRL file is. The XBRL file holds the numbers; the list holds the time
// they became public, which is what makes them usable without look-ahead (Market/Lesson09).
//
// Two APIs, found in the 2026-12-06 spike (DECISIONS.md):
//   - "results" (corporates-financial-results): periods up to Dec 2024, with XBRL from about
//     Sep 2018. Queried per month and per list (Quarterly, Annual, Half-Yearly); the March
//     filing appears in both Quarterly and Annual lists pointing at the same XBRL file.
//   - "integrated" (integrated-filing-results): SEBI's combined filing from 2025. Queried per
//     month; it ignores the period filter and returns a page object {data, totalCount}. It
//     has no ISIN, and it also lists governance filings, which carry no results.
package resultlist

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/security"
)

// API names.
const (
	Results    = "results"
	Integrated = "integrated"
)

// IntegratedList is the list_period recorded for the integrated API, which has only one list.
const IntegratedList = "All"

// ErrNotList means the response isn't the expected JSON (often a block or login page).
var ErrNotList = errors.New("not a results list (NSE sent something else, often a block page)")

// Row is one filing in a list.
type Row struct {
	API        string
	ListPeriod string // Quarterly, Annual, Half-Yearly; IntegratedList for the integrated API
	Seq        string // NSE's id for the filing
	Symbol     string
	ISIN       string // "" if missing or invalid (integrated rows never have one)
	Company    string
	From, To   string // the period the results cover, YYYY-MM-DD; From is "" for integrated rows
	View       string // consolidated, standalone, unknown
	Audited    string // as printed ("Audited", "Un-Audited"), "" if missing
	Cumulative string // results API: "Cumulative" (year to date) or "Non-cumulative"
	Kind       string // integrated: Original, Revision, New; results: "" (re-filings get a new seq)
	Bank       bool   // results API: NSE marks bank-format results
	// Broadcast is when NSE disseminated the filing. Zero if NSE gives none (some rows, and
	// every integrated revision); Filed is then the best time on record.
	Broadcast time.Time
	Filed     time.Time
	XBRL      string // the XBRL file's URL, "" if the row has none
	HasResult bool   // false for integrated governance filings: no numbers to fetch
}

// XBRLName is the file name of an XBRL link without ".xml", the key the file is stored
// under. NSE names are unique per file (they carry an id and a timestamp). "" for no link.
func XBRLName(link string) string {
	if !strings.HasSuffix(strings.ToLower(link), ".xml") {
		return ""
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(path.Base(u.Path), path.Ext(u.Path))
}

type resultsRow struct {
	Seq         *string `json:"seqNumber"`
	Symbol      *string `json:"symbol"`
	ISIN        *string `json:"isin"`
	Company     *string `json:"companyName"`
	From        *string `json:"fromDate"`
	To          *string `json:"toDate"`
	Consol      *string `json:"consolidated"`
	Audited     *string `json:"audited"`
	Cumulative  *string `json:"cumulative"`
	Broadcast   *string `json:"broadCastDate"`
	Filing      *string `json:"filingDate"`
	Disseminate *string `json:"exchdisstime"`
	Period      *string `json:"period"`
	Bank        *string `json:"bank"`
	XBRL        *string `json:"xbrl"`
}

// ParseResults reads one response of the results API.
func ParseResults(body []byte, listPeriod string) ([]Row, []string, error) {
	var raw []resultsRow
	if err := decode(body, &raw); err != nil {
		return nil, nil, err
	}
	var rows []Row
	var notes []string
	for i, r := range raw {
		row := Row{API: Results, ListPeriod: listPeriod, Seq: s(r.Seq), Symbol: strings.ToUpper(s(r.Symbol)),
			Company: s(r.Company), Audited: s(r.Audited), Cumulative: s(r.Cumulative), Bank: s(r.Bank) == "B",
			View: view(s(r.Consol)), HasResult: true}
		if p := s(r.Period); p != "" && p != listPeriod {
			return nil, nil, fmt.Errorf("row %d: period %q in the %s list", i, p, listPeriod)
		}
		var err error
		if row.From, err = nseDay(s(r.From)); err != nil {
			return nil, nil, fmt.Errorf("row %d (%s): fromDate: %w", i, row.Symbol, err)
		}
		if row.To, err = nseDay(s(r.To)); err != nil {
			return nil, nil, fmt.Errorf("row %d (%s): toDate: %w", i, row.Symbol, err)
		}
		if row.Broadcast, err = nseTime(s(r.Broadcast)); err != nil {
			return nil, nil, fmt.Errorf("row %d (%s): broadCastDate: %w", i, row.Symbol, err)
		}
		// filingDate has no seconds; exchdisstime is the dissemination time with seconds.
		// Either stands in when the broadcast time is missing, the later one to stay safe.
		filed, err := nseTime(s(r.Filing))
		if err != nil {
			return nil, nil, fmt.Errorf("row %d (%s): filingDate: %w", i, row.Symbol, err)
		}
		dis, err := nseTime(s(r.Disseminate))
		if err != nil {
			return nil, nil, fmt.Errorf("row %d (%s): exchdisstime: %w", i, row.Symbol, err)
		}
		row.Filed = later(filed, dis)
		if isin := strings.ToUpper(s(r.ISIN)); isin != "" {
			if security.ValidateISIN(isin) == nil {
				row.ISIN = isin
			} else {
				notes = append(notes, fmt.Sprintf("%s seq %s: ISIN %q is invalid; ignored", row.Symbol, row.Seq, isin))
			}
		}
		if XBRLName(s(r.XBRL)) != "" {
			row.XBRL = s(r.XBRL)
		}
		if err := row.check(); err != nil {
			return nil, nil, fmt.Errorf("row %d: %w", i, err)
		}
		rows = append(rows, row)
	}
	return rows, notes, nil
}

type integratedPage struct {
	Data  *[]integratedRow `json:"data"`
	Total *int             `json:"totalCount"`
}

type integratedRow struct {
	Seq       *string `json:"seq_Id"`
	Symbol    *string `json:"symbol"`
	Company   *string `json:"cmName"`
	QE        *string `json:"qe_Date"`
	Consol    *string `json:"consolidated"`
	Audited   *string `json:"audited"`
	Broadcast *string `json:"broadcast_Date"`
	Created   *string `json:"creation_Date"`
	Revised   *string `json:"revised_Date"`
	Type      *string `json:"type"`
	Sub       *string `json:"type_Sub"`
	XBRL      *string `json:"xbrl"`
}

// ParseIntegrated reads one response of the integrated API. It refuses a page holding fewer
// rows than the total NSE reports: a cut-off list would silently lose filings. More rows
// than the total is not a cut-off (NSE's totalCount is sometimes stale: 3,222 rows came with
// totalCount 7 on 2026-12-07), so the rows are kept and a note says so.
func ParseIntegrated(body []byte) ([]Row, []string, error) {
	var page integratedPage
	if err := decode(body, &page); err != nil {
		return nil, nil, err
	}
	if page.Data == nil || page.Total == nil {
		return nil, nil, fmt.Errorf("%w: no data/totalCount", ErrNotList)
	}
	var notes []string
	switch n := len(*page.Data); {
	case n < *page.Total:
		return nil, nil, fmt.Errorf("the page has %d of %d rows; raise filings.integrated_page_size", n, *page.Total)
	case n > *page.Total:
		notes = append(notes, fmt.Sprintf("NSE says %d rows but sent %d; all kept", *page.Total, n))
	}
	var rows []Row
	for i, r := range *page.Data {
		row := Row{API: Integrated, ListPeriod: IntegratedList, Seq: s(r.Seq), Symbol: strings.ToUpper(s(r.Symbol)),
			Company: s(r.Company), Audited: s(r.Audited), Kind: s(r.Sub), View: view(s(r.Consol)),
			HasResult: strings.Contains(strings.ToLower(s(r.Type)), "financial")}
		var err error
		if row.To, err = nseDay(s(r.QE)); err != nil {
			return nil, nil, fmt.Errorf("row %d (%s): qe_Date: %w", i, row.Symbol, err)
		}
		if row.Broadcast, err = nseTime(s(r.Broadcast)); err != nil {
			return nil, nil, fmt.Errorf("row %d (%s): broadcast_Date: %w", i, row.Symbol, err)
		}
		created, err := nseTime(s(r.Created))
		if err != nil {
			return nil, nil, fmt.Errorf("row %d (%s): creation_Date: %w", i, row.Symbol, err)
		}
		revised, err := nseTime(s(r.Revised))
		if err != nil {
			return nil, nil, fmt.Errorf("row %d (%s): revised_Date: %w", i, row.Symbol, err)
		}
		row.Filed = later(created, revised)
		if XBRLName(s(r.XBRL)) != "" {
			row.XBRL = s(r.XBRL)
		}
		if err := row.check(); err != nil {
			return nil, nil, fmt.Errorf("row %d: %w", i, err)
		}
		rows = append(rows, row)
	}
	return rows, notes, nil
}

func (r Row) check() error {
	if r.Seq == "" || strings.Trim(r.Seq, "0123456789") != "" {
		return fmt.Errorf("seq %q is not a number", r.Seq)
	}
	if _, err := security.Normalize(security.NSESymbol, r.Symbol); err != nil {
		return fmt.Errorf("seq %s: %w", r.Seq, err)
	}
	if r.To == "" {
		return fmt.Errorf("seq %s (%s): no period end", r.Seq, r.Symbol)
	}
	return nil
}

// decode refuses anything that isn't JSON, so a block page is never stored as a list.
func decode(body []byte, v any) error {
	b := bytes.TrimSpace(body)
	if len(b) == 0 || (b[0] != '[' && b[0] != '{') {
		return ErrNotList
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%w: %v", ErrNotList, err)
	}
	return nil
}

func view(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "consolidated":
		return "consolidated"
	case "non-consolidated", "standalone":
		return "standalone"
	}
	return "unknown"
}

func s(p *string) string {
	if p == nil {
		return ""
	}
	v := strings.TrimSpace(*p)
	if v == "-" {
		return ""
	}
	return v
}

// nseDay reads "01-Oct-2024" or "30-SEP-2025" into YYYY-MM-DD; "" stays "".
func nseDay(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	t, err := time.Parse("02-Jan-2006", titleMonth(v))
	if err != nil {
		return "", fmt.Errorf("%q is not like 01-Oct-2024", v)
	}
	return t.Format(time.DateOnly), nil
}

// nseTime reads "09-Jan-2025 21:39:43" or "09-Jan-2025 21:39" as India time; "" is zero.
func nseTime(v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	v = titleMonth(v)
	for _, layout := range []string{"02-Jan-2006 15:04:05", "02-Jan-2006 15:04"} {
		if t, err := time.ParseInLocation(layout, v, pit.IST); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not like 09-Jan-2025 21:39:43", v)
}

// titleMonth turns "30-SEP-2025" into "30-Sep-2025" (Go's month names are title case).
func titleMonth(v string) string {
	if len(v) >= 7 && v[2] == '-' && v[6] == '-' {
		return v[:4] + strings.ToLower(v[4:6]) + v[6:]
	}
	return v
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// Available is when a row's filing became public: the broadcast time, else the filing
// time. ok is false when the row has neither.
func (r Row) Available() (t time.Time, estimated bool, ok bool) {
	switch {
	case !r.Broadcast.IsZero():
		return r.Broadcast, false, true
	case !r.Filed.IsZero():
		return r.Filed, true, true
	}
	return time.Time{}, false, false
}
