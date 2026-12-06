package xbrl

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const header = `<?xml version="1.0" encoding="UTF-8"?>
<xbrli:xbrl xmlns:xbrli="http://www.xbrl.org/2003/instance" xmlns:xbrldi="http://xbrl.org/2006/xbrldi"
 xmlns:iso4217="http://www.xbrl.org/2003/iso4217" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
 xmlns:in-bse-fin="http://www.bseindia.com/xbrl/fin/2020-03-31/in-bse-fin" xmlns:in-bse-fin-ent="http://www.bseindia.com/xbrl/fin/2020-03-31/in-bse-fin/ent">
<xbrli:unit id="INR"><xbrli:measure>iso4217:INR</xbrli:measure></xbrli:unit>
<xbrli:unit id="perShare"><xbrli:divide><xbrli:unitNumerator><xbrli:measure>iso4217:INR</xbrli:measure></xbrli:unitNumerator><xbrli:unitDenominator><xbrli:measure>xbrli:shares</xbrli:measure></xbrli:unitDenominator></xbrli:divide></xbrli:unit>
`

func cx(id, period, extra string) string {
	return `<xbrli:context id="` + id + `"><xbrli:entity><xbrli:identifier scheme="http://www.nseindia.com/NSESymbol">ACME</xbrli:identifier></xbrli:entity><xbrli:period>` +
		period + `</xbrli:period>` + extra + `</xbrli:context>` + "\n"
}
func span(s, e string) string {
	return "<xbrli:startDate>" + s + "</xbrli:startDate><xbrli:endDate>" + e + "</xbrli:endDate>"
}
func at(d string) string      { return "<xbrli:instant>" + d + "</xbrli:instant>" }
func xdoc(body string) []byte { return []byte(header + body + "</xbrli:xbrl>") }

func one(t *testing.T, d *Doc, element string) Fact {
	t.Helper()
	fs := d.Headline(element)
	if len(fs) != 1 {
		t.Fatalf("%s: %d headline facts, want 1: %+v", element, len(fs), fs)
	}
	return fs[0]
}

func TestParseResolvesFacts(t *testing.T) {
	seg := `<xbrli:scenario><xbrldi:explicitMember dimension="in-bse-fin:SegmentsAxis">in-bse-fin:Segment1Member</xbrldi:explicitMember></xbrli:scenario>`
	d, err := Parse(xdoc(cx("OneD", span("2024-04-01", "2024-06-30"), "") + cx("OneI", at("2024-06-30"), "") +
		cx("Seg", span("2024-04-01", "2024-06-30"), seg) + `
<in-bse-fin:RevenueFromOperations contextRef="OneD" unitRef="INR" decimals="-5">6250000000</in-bse-fin:RevenueFromOperations>
<in-bse-fin:RevenueFromOperations contextRef="Seg" unitRef="INR" decimals="-5">100</in-bse-fin:RevenueFromOperations>
<in-bse-fin:BasicEarningsLossPerShareFromContinuingOperations contextRef="OneD" unitRef="perShare" decimals="2">12.5</in-bse-fin:BasicEarningsLossPerShareFromContinuingOperations>
<in-bse-fin:BorrowingsCurrent contextRef="OneI" unitRef="INR" decimals="-5"> 1500000 </in-bse-fin:BorrowingsCurrent>
<in-bse-fin:NatureOfReportStandaloneConsolidated contextRef="OneD">Consolidated</in-bse-fin:NatureOfReportStandaloneConsolidated>
<in-bse-fin:OtherIncome contextRef="OneD" unitRef="INR" xsi:nil="true"/>`))
	if err != nil {
		t.Fatal(err)
	}
	if d.Taxonomy != "http://www.bseindia.com/xbrl/fin/2020-03-31/in-bse-fin" {
		t.Errorf("taxonomy = %q, want the shortest matching namespace", d.Taxonomy)
	}
	if d.EntityScheme != "NSESymbol" || d.Entity != "ACME" {
		t.Errorf("entity = %s %s", d.EntityScheme, d.Entity)
	}
	rev := one(t, d, "RevenueFromOperations")
	if *rev.Num != 6250000000 || rev.Start != "2024-04-01" || rev.End != "2024-06-30" || rev.Unit != "INR" || rev.Decimals != "-5" {
		t.Errorf("revenue = %+v", rev)
	}
	if b := one(t, d, "BorrowingsCurrent"); b.Instant != "2024-06-30" || b.Start != "" || *b.Num != 1500000 {
		t.Errorf("borrowings (an instant, padded with spaces) = %+v", b)
	}
	if e := one(t, d, "BasicEarningsLossPerShareFromContinuingOperations"); e.Unit != "INR/shares" {
		t.Errorf("eps unit = %q", e.Unit)
	}
	if len(d.Headline("OtherIncome")) != 0 {
		t.Error("a nil fact means 'not reported' and must not appear (it is not zero)")
	}
	var segs int
	for _, f := range d.Facts {
		if f.Dims == "SegmentsAxis=Segment1Member" {
			segs++
		}
	}
	if segs != 1 {
		t.Errorf("segment facts = %d, want 1", segs)
	}
	if d.Text("NatureOfReportStandaloneConsolidated") != "Consolidated" {
		t.Error("text fact")
	}
	if len(d.Repairs)+len(d.Skipped) != 0 {
		t.Errorf("repairs %q skipped %q, want none", d.Repairs, d.Skipped)
	}
}

// Defect 1: the declared period contradicts the stated one. The values follow the stated
// dates (a half-year's sales under a context declared as one quarter), so stated wins.
func TestStatedPeriodWins(t *testing.T) {
	d, err := Parse(xdoc(cx("FourD", span("2024-07-01", "2024-09-30"), "") + `
<in-bse-fin:DateOfStartOfReportingPeriod contextRef="FourD">2024-04-01</in-bse-fin:DateOfStartOfReportingPeriod>
<in-bse-fin:DateOfEndOfReportingPeriod contextRef="FourD">2024-09-30</in-bse-fin:DateOfEndOfReportingPeriod>
<in-bse-fin:RevenueFromOperations contextRef="FourD" unitRef="INR">12000</in-bse-fin:RevenueFromOperations>`))
	if err != nil {
		t.Fatal(err)
	}
	if r := one(t, d, "RevenueFromOperations"); r.Start != "2024-04-01" {
		t.Errorf("start = %s, want the stated 2024-04-01", r.Start)
	}
	if len(d.Repairs) != 1 || !strings.Contains(d.Repairs[0], "declared 2024-07-01 to 2024-09-30, but the document states 2024-04-01 to 2024-09-30") {
		t.Errorf("repairs = %q", d.Repairs)
	}
}

// Defect 2: main contexts missing. OneD comes from its stated dates, OneI from OneD's end,
// and the company name from the one context that is defined.
func TestMissingContextsRebuilt(t *testing.T) {
	d, err := Parse(xdoc(cx("Other", at("2018-03-31"), "") + `
<in-bse-fin:DateOfStartOfReportingPeriod contextRef="OneD">2018-01-01</in-bse-fin:DateOfStartOfReportingPeriod>
<in-bse-fin:DateOfEndOfReportingPeriod contextRef="OneD">2018-03-31</in-bse-fin:DateOfEndOfReportingPeriod>
<in-bse-fin:RevenueFromOperations contextRef="OneD" unitRef="INR">100</in-bse-fin:RevenueFromOperations>
<in-bse-fin:Assets contextRef="OneI" unitRef="INR">500</in-bse-fin:Assets>
<in-bse-fin:Equity contextRef="TwoI" unitRef="INR">7</in-bse-fin:Equity>`))
	if err != nil {
		t.Fatal(err)
	}
	if r := one(t, d, "RevenueFromOperations"); r.Start != "2018-01-01" || r.End != "2018-03-31" {
		t.Errorf("revenue = %+v", r)
	}
	if a := one(t, d, "Assets"); a.Instant != "2018-03-31" {
		t.Errorf("assets = %+v", a)
	}
	if len(d.Repairs) != 2 {
		t.Errorf("repairs = %q, want 2", d.Repairs)
	}
	// TwoI has no TwoD to borrow from: skipped and counted, not fatal.
	if len(d.Skipped) != 1 || !strings.Contains(d.Skipped[0], `unknown context "TwoI"`) {
		t.Errorf("skipped = %q", d.Skipped)
	}
	if d.Entity != "ACME" {
		t.Errorf("entity = %q", d.Entity)
	}
}

func TestBadFactsAreSkippedNotFatal(t *testing.T) {
	d, err := Parse(xdoc(cx("Q", span("2026-01-01", "2026-03-31"), "") + `
<in-bse-fin:Assets contextRef="Q" unitRef="USD">1</in-bse-fin:Assets>
<in-bse-fin:Equity contextRef="Q" unitRef="INR">1,000</in-bse-fin:Equity>
<in-bse-fin:RevenueFromOperations contextRef="Q" unitRef="INR">5</in-bse-fin:RevenueFromOperations>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Facts) != 1 || len(d.Skipped) != 2 {
		t.Fatalf("facts %d, skipped %q", len(d.Facts), d.Skipped)
	}
	if !strings.Contains(d.Skipped[0], `unknown unit "USD"`) || !strings.Contains(d.Skipped[1], `"1,000" is not a number`) {
		t.Errorf("skipped = %q", d.Skipped)
	}
}

func TestParseRejects(t *testing.T) {
	for name, tc := range map[string]struct {
		data   []byte
		want   string
		notXML bool
	}{
		"html block page":  {[]byte(`<html><body>Access Denied</body></html>`), "root element is <html>", true},
		"empty":            {nil, "empty document", true},
		"json":             {[]byte(`{"error":"x"}`), "", true},
		"no usable facts":  {xdoc(cx("Q", span("2026-01-01", "2026-03-31"), "")), "no usable facts", false},
		"bad date":         {xdoc(cx("Q", span("2026-13-01", "2026-03-31"), "") + `<in-bse-fin:Assets contextRef="Q" unitRef="INR">1</in-bse-fin:Assets>`), `bad startDate "2026-13-01"`, false},
		"backwards":        {xdoc(cx("Q", span("2026-03-31", "2026-01-01"), "") + `<in-bse-fin:Assets contextRef="Q" unitRef="INR">1</in-bse-fin:Assets>`), "ends before it starts", false},
		"defined twice":    {xdoc(cx("Q", at("2026-03-31"), "") + cx("Q", at("2026-03-31"), "") + `<in-bse-fin:Assets contextRef="Q" unitRef="INR">1</in-bse-fin:Assets>`), "defined twice", false},
		"bad stated range": {xdoc(`<in-bse-fin:DateOfStartOfReportingPeriod contextRef="OneD">2018-04-01</in-bse-fin:DateOfStartOfReportingPeriod><in-bse-fin:DateOfEndOfReportingPeriod contextRef="OneD">2018-03-31</in-bse-fin:DateOfEndOfReportingPeriod>`), "not a valid date range", false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(tc.data)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if errors.Is(err, ErrNotXBRL) != tc.notXML {
				t.Errorf("errors.Is(ErrNotXBRL) = %v, want %v", !tc.notXML, tc.notXML)
			}
		})
	}
}

// Contexts naming different companies are an error, whatever order the map yields them in.
func TestEntityMustAgree(t *testing.T) {
	body := cx("A", at("2026-03-31"), "") +
		`<xbrli:context id="B"><xbrli:entity><xbrli:identifier scheme="http://www.bseindia.com/ScripCode">ACME</xbrli:identifier></xbrli:entity><xbrli:period>` + at("2026-03-31") + `</xbrli:period></xbrli:context>` +
		`<in-bse-fin:Assets contextRef="A" unitRef="INR">1</in-bse-fin:Assets>`
	for i := 0; i < 20; i++ {
		if _, err := Parse(xdoc(body)); err == nil || !strings.Contains(err.Error(), "different companies") {
			t.Fatalf("run %d: err = %v", i, err)
		}
	}
}

// TestRealFiles parses every .xml under $STOCKUP_XBRL_DIR (recursively). Opt-in, because
// real NSE files are exchange data and aren't committed (SPEC §2.4):
//
//	STOCKUP_XBRL_DIR="d:/das Projekt/stockUp/data/raw/nse_xbrl" go test ./internal/xbrl -run RealFiles -v
func TestRealFiles(t *testing.T) {
	dir := os.Getenv("STOCKUP_XBRL_DIR")
	if dir == "" {
		t.Skip("set STOCKUP_XBRL_DIR to a folder of real XBRL files")
	}
	var files, failed, repaired, skipped, facts int
	err := filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".xml") {
			return err
		}
		files++
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		d, err := Parse(data)
		if err != nil {
			failed++
			t.Errorf("%s: %v", p, err)
			return nil
		}
		facts += len(d.Facts)
		if len(d.Repairs) > 0 {
			repaired++
		}
		if len(d.Skipped) > 0 {
			skipped++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d files, %d failed, %d facts, %d repaired, %d with skipped facts", files, failed, facts, repaired, skipped)
}
