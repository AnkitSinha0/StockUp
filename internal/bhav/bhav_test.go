package bhav

import (
	"archive/zip"
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AnkitSinha0/stockup/internal/pit"
)

// The fixtures copy NSE's real layouts (headers, trailing commas, date styles) with
// made-up symbols and numbers. No NSE data is committed.

const legacy2005 = "SYMBOL,SERIES,OPEN,HIGH,LOW,CLOSE,LAST,PREVCLOSE,TOTTRDQTY,TOTTRDVAL,TIMESTAMP,\n" +
	"ALPHA,EQ,584,585,580,581.1,581,575.55,1387,808306.35,3-JAN-2005,\n" +
	"BETA,BE,170.9,172.8,168.5,170,171,169.25,90471,15478550,3-JAN-2005,\n"

const legacy2024 = "SYMBOL,SERIES,OPEN,HIGH,LOW,CLOSE,LAST,PREVCLOSE,TOTTRDQTY,TOTTRDVAL,TIMESTAMP,TOTALTRADES,ISIN,\n" +
	"ALPHA,EQ,4010,4026.75,3988,4011.8,4010,4020.95,1668616,6686808295.4,05-JUL-2024,120737,INE467B01029,\n" +
	"BOND1,N3,990,990,990,990,990,980,50,49500,05-JUL-2024,1,INE338I07099,\n" +
	"BROKEN,EQ,abc,10,9,9.5,9.5,9,100,950,05-JUL-2024,3,INE000A01010,\n"

const udiffHeader = "TradDt,BizDt,Sgmt,Src,FinInstrmTp,FinInstrmId,ISIN,TckrSymb,SctySrs,XpryDt,FininstrmActlXpryDt,StrkPric,OptnTp,FinInstrmNm,OpnPric,HghPric,LwPric,ClsPric,LastPric,PrvsClsgPric,UndrlygPric,SttlmPric,OpnIntrst,ChngInOpnIntrst,TtlTradgVol,TtlTrfVal,TtlNbOfTxsExctd,SsnId,NewBrdLotQty,Rmks,Rsvd1,Rsvd2,Rsvd3,Rsvd4\n"

const udiff2026 = udiffHeader +
	"2026-11-26,2026-11-26,CM,NSE,STK,11536,INE467B01029,ALPHA,EQ,,,,,ALPHA  INDUSTRIES LTD,2523.60,2640.30,2523.60,2640.30,2640.30,2517.30,,2640.28,,,5534593,14292013188.10,157321,F1,1,,,,,\n" +
	"2026-11-26,2026-11-26,CM,NSE,STK,19078,IN0020200104,GOLD28,GB,,,,,2.5%GOLDBONDS2028,12397.98,12440.00,12300.00,12305.59,12305.00,12167.24,,12305.59,,,791,9790211.16,69,F1,1,,,,,\n"

func zipOf(t *testing.T, name, body string, modified time.Time, dosOnly bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	h := &zip.FileHeader{Name: name, Method: zip.Deflate}
	if dosOnly {
		// Old-style entry: only the MS-DOS date/time fields, no time zone (like NSE's
		// legacy 2024 files). SetModTime can't be used: it also writes an extended
		// timestamp. The DOS fields hold the wall-clock values as given.
		h.ModifiedDate = uint16((modified.Year()-1980)<<9 | int(modified.Month())<<5 | modified.Day())
		h.ModifiedTime = uint16(modified.Hour()<<11 | modified.Minute()<<5 | modified.Second()/2)
	} else {
		h.Modified = modified // writes the extended timestamp, a real instant
	}
	w, err := zw.CreateHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(body))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestURLTemplates(t *testing.T) {
	d := pit.MustDate("2005-01-03")
	if got := URL("https://x/{YYYY}/{MON}/cm{DD}{MON}{YYYY}bhav.csv.zip", d); got != "https://x/2005/JAN/cm03JAN2005bhav.csv.zip" {
		t.Errorf("legacy URL = %s", got)
	}
	if got := URL("https://x/BhavCopy_NSE_CM_0_0_0_{YYYYMMDD}_F_0000.csv.zip", pit.MustDate("2026-11-26")); got != "https://x/BhavCopy_NSE_CM_0_0_0_20261126_F_0000.csv.zip" {
		t.Errorf("udiff URL = %s", got)
	}
	if FormatFor(pit.MustDate("2024-07-05"), pit.MustDate("2024-07-08")) != Legacy || FormatFor(pit.MustDate("2024-07-08"), pit.MustDate("2024-07-08")) != UDiFF {
		t.Error("format switch date wrong")
	}
}

func TestLegacy2005NoISINTrailingComma(t *testing.T) {
	d := pit.MustDate("2005-01-03")
	f, err := Parse(zipOf(t, "cm03JAN2005bhav.csv", legacy2005, time.Date(2005, 1, 4, 6, 14, 20, 0, pit.IST), false), d, Legacy)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rows) != 2 || len(f.Bad) != 0 {
		t.Fatalf("rows=%d bad=%v", len(f.Rows), f.Bad)
	}
	a := f.Rows[0]
	if a.Symbol != "ALPHA" || a.Series != "EQ" || a.ISIN != "" || a.Close != 581.1 || a.Volume != 1387 || a.Turnover != 808306.35 || a.Trades != nil {
		t.Errorf("row = %+v", a)
	}
	if *a.PrevClose != 575.55 {
		t.Errorf("prev close = %v", *a.PrevClose)
	}
}

func TestLegacy2024BadRowReportedNotDropped(t *testing.T) {
	d := pit.MustDate("2024-07-05")
	f, err := Parse(zipOf(t, "cm05JUL2024bhav.csv", legacy2024, time.Date(2024, 7, 5, 17, 33, 24, 0, time.UTC), true), d, Legacy)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rows) != 2 {
		t.Fatalf("rows = %d", len(f.Rows))
	}
	if f.Rows[0].ISIN != "INE467B01029" || *f.Rows[0].Trades != 120737 {
		t.Errorf("row = %+v", f.Rows[0])
	}
	if len(f.Bad) != 1 || f.Bad[0].Symbol != "BROKEN" || !strings.Contains(f.Bad[0].Reason, "OPEN") {
		t.Fatalf("bad = %+v", f.Bad)
	}
}

// The trap: a DOS-only zip time comes back from Go labelled UTC, but it's India
// wall-clock time.
func TestDOSZipTimeIsIndiaTime(t *testing.T) {
	d := pit.MustDate("2024-07-05")
	f, err := Parse(zipOf(t, "cm05JUL2024bhav.csv", legacy2024, time.Date(2024, 7, 5, 17, 33, 24, 0, time.UTC), true), d, Legacy)
	if err != nil {
		t.Fatal(err)
	}
	if got := pit.FormatIST(f.FileTime); got != "2024-07-05 17:33:24 IST" {
		t.Fatalf("file time = %s, want 17:33:24 IST (not 23:03 IST)", got)
	}
	// An extended timestamp is already a real instant and must be left alone.
	g, err := Parse(zipOf(t, "cm05JUL2024bhav.csv", legacy2024, time.Date(2024, 7, 5, 19, 8, 1, 0, pit.IST), false), d, Legacy)
	if err != nil {
		t.Fatal(err)
	}
	if got := pit.FormatIST(g.FileTime); got != "2024-07-05 19:08:01 IST" {
		t.Fatalf("extended file time = %s", got)
	}
}

// The 2020-07-13 shape: NSE rebuilt the file a month later. The CSV sits inside a
// same-named folder, lines have no trailing comma, dates are 13-Jul-20.
const legacyRebuilt = "SYMBOL,SERIES,OPEN,HIGH,LOW,CLOSE,LAST,PREVCLOSE,TOTTRDQTY,TOTTRDVAL,TIMESTAMP,TOTALTRADES,ISIN\n" +
	"ALPHA,EQ,32.85,33.85,31.85,33.45,33.85,32.3,187303,6187285.7,13-Jul-20,1382,INE467B01029\n"

func TestLegacyRebuiltFileInFolder(t *testing.T) {
	d := pit.MustDate("2020-07-13")
	f, err := Parse(zipOf(t, "cm13JUL2020bhav.csv/cm13JUL2020bhav.csv", legacyRebuilt, time.Date(2020, 8, 12, 13, 2, 0, 0, time.UTC), true), d, Legacy)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rows) != 1 || len(f.Bad) != 0 || f.Rows[0].Close != 33.45 || *f.Rows[0].Trades != 1382 {
		t.Fatalf("rows=%+v bad=%v", f.Rows, f.Bad)
	}
	// The folder is allowed; another day's file inside it is not.
	if _, err := Parse(zipOf(t, "cm13JUL2020bhav.csv/cm14JUL2020bhav.csv", legacyRebuilt, time.Now(), false), d, Legacy); err == nil {
		t.Error("wrong file inside the folder accepted")
	}
}

func TestUDiFF(t *testing.T) {
	d := pit.MustDate("2026-11-26")
	f, err := Parse(zipOf(t, "BhavCopy_NSE_CM_0_0_0_20261126_F_0000.csv", udiff2026, time.Date(2026, 11, 26, 16, 30, 51, 0, pit.IST), false), d, UDiFF)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rows) != 2 || len(f.Bad) != 0 {
		t.Fatalf("rows=%d bad=%v", len(f.Rows), f.Bad)
	}
	a := f.Rows[0]
	if a.Symbol != "ALPHA" || a.ISIN != "INE467B01029" || a.Name != "ALPHA INDUSTRIES LTD" || a.Close != 2640.30 || a.Volume != 5534593 || *a.Trades != 157321 {
		t.Errorf("row = %+v", a)
	}
}

func TestWrongFilesAreRejected(t *testing.T) {
	d := pit.MustDate("2026-11-26")
	cases := map[string][]byte{
		"html page":       []byte("<!DOCTYPE html><html>404</html>"),
		"wrong day entry": zipOf(t, "BhavCopy_NSE_CM_0_0_0_20261125_F_0000.csv", udiff2026, time.Now(), false),
		"wrong format":    zipOf(t, "cm26NOV2026bhav.csv", legacy2024, time.Now(), false),
		"date inside":     zipOf(t, "BhavCopy_NSE_CM_0_0_0_20261126_F_0000.csv", strings.ReplaceAll(udiff2026, "2026-11-26,2026-11-26", "2026-11-25,2026-11-25"), time.Now(), false),
		"missing column":  zipOf(t, "BhavCopy_NSE_CM_0_0_0_20261126_F_0000.csv", strings.Replace(udiff2026, "ClsPric", "ClosePrice", 1), time.Now(), false),
	}
	for name, body := range cases {
		f, err := Parse(body, d, UDiFF)
		// "date inside" parses but every row is bad, which is "no readable rows".
		if err == nil {
			t.Errorf("%s: accepted (%d rows)", name, len(f.Rows))
		}
	}
	if _, err := Parse([]byte("<html>"), d, UDiFF); !errors.Is(err, ErrNotZip) {
		t.Errorf("html: err = %v, want ErrNotZip", err)
	}
}

func TestPriceSanity(t *testing.T) {
	body := udiffHeader +
		"2026-11-26,2026-11-26,CM,NSE,STK,1,INE467B01029,ZERO,EQ,,,,,Z,0,0,0,0,0,10,,0,,,0,0,0,F1,1,,,,,\n" +
		"2026-11-26,2026-11-26,CM,NSE,STK,2,INE467B01029,RANGE,EQ,,,,,R,10,9,8,9.5,9.5,10,,9.5,,,10,95,1,F1,1,,,,,\n" +
		"2026-11-26,2026-11-26,CM,NSE,STK,3,INE467B01029,GOOD,EQ,,,,,G,10,11,9,10.5,10.5,10,,10.5,,,10,105,1,F1,1,,,,,\n"
	f, err := Parse(zipOf(t, "BhavCopy_NSE_CM_0_0_0_20261126_F_0000.csv", body, time.Now(), false), pit.MustDate("2026-11-26"), UDiFF)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rows) != 1 || f.Rows[0].Symbol != "GOOD" || len(f.Bad) != 2 {
		t.Fatalf("rows=%+v bad=%+v", f.Rows, f.Bad)
	}
}
