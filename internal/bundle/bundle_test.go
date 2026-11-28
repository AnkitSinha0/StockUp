package bundle

import (
	"archive/zip"
	"bytes"
	"errors"
	"testing"

	"github.com/AnkitSinha0/stockup/internal/pit"
)

func zipWith(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// The member names copy real bundles: 2010 (capitalised, DDMMYY) and 2026 (lower case,
// DDMMYYYY, with mcap).
func TestFindsMembersAcrossNamingStyles(t *testing.T) {
	b, err := Open(zipWith(t, map[string]string{"Bc040110.csv": "bc", "Pd040110.csv": "pd", "Readme.txt": "x", "fo04012010.csv": "fo"}), pit.MustDate("2010-01-04"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := b.Read(CorporateActions); string(got) != "bc" || b.Has(MarketCap) {
		t.Errorf("2010: bc=%q mcap=%v", got, b.Has(MarketCap))
	}
	b, err = Open(zipWith(t, map[string]string{"bc27112026.csv": "bc", "pd27112026.csv": "pd", "mcap27112026.csv": "m"}), pit.MustDate("2026-11-27"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := b.Read(MarketCap); string(got) != "m" {
		t.Errorf("2026 mcap = %q", got)
	}
}

// Row shapes from real bc files: 2018 dd/mm/yyyy dates with blanks, 2026 ISO dates, and
// a 2010 bond row with an unquoted comma in its name.
func TestParseBC(t *testing.T) {
	body := "SERIES,SYMBOL,SECURITY,RECORD_DT,BC_STRT_DT,BC_END_DT,EX_DT,ND_STRT_DT,ND_END_DT,PURPOSE\n" +
		"EQ,TCS,Tata Consultancy Serv Ltd,02/06/2018, , ,31/05/2018, , ,BONUS 1:1/DIV-RS 29      \n" +
		"N0,1050ASPL27,ASPL 10.50% 2027,2026-11-27,,,2026-11-27,,,INTEREST PAYMENT\n" +
		"N1,ICIBK1107,Regular Income Bond, Opti,27/09/2010, , ,24/09/2010, , ,INTEREST PAYMENT\n" +
		"EQ,BADCO,Bad Co,31/02/2018, , ,01/03/2018, , ,DIVIDEND\n"
	ns, bad, err := ParseBC([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(ns) != 3 || len(bad) != 1 || bad[0].Line != 5 {
		t.Fatalf("notices %d, bad %+v", len(ns), bad)
	}
	tcs := ns[0]
	if tcs.Symbol != "TCS" || tcs.ExOn.String() != "2018-05-31" || tcs.Record.String() != "2018-06-02" || !tcs.BCStart.IsZero() || tcs.Purpose != "BONUS 1:1/DIV-RS 29" {
		t.Errorf("TCS = %+v", tcs)
	}
	if ns[1].ExOn.String() != "2026-11-27" {
		t.Errorf("ISO date: %+v", ns[1])
	}
	if ns[2].Security != "Regular Income Bond, Opti" || ns[2].ExOn.String() != "2010-09-24" {
		t.Errorf("comma in name: %+v", ns[2])
	}
}

func TestParsePD(t *testing.T) {
	body := "MKT,SERIES,SYMBOL,SECURITY,PREV_CL_PR,OPEN_PRICE,HIGH_PRICE,LOW_PRICE,CLOSE_PRICE,NET_TRDVAL,NET_TRDQTY,IND_SEC,CORP_IND,TRADES,HI_52_WK,LO_52_WK\n" +
		"Y, , ,S&P CNX Nifty,5201.05,5200.9,5238.45,5167.1,5232.2,149785471057.22,903330835.00,Y, ,6399108.00,5238.45,2539.45\n" +
		"N,EQ,TCS,TATA CONSULTANCY SERV LT,      3514.10,      1734.00,      1759.05,      1726.10,      1741.05,               8798250473.70,5049371,Y,XDB,207998,      3674.80,      1726.10\n" +
		"N,EQ,ALPHA,ALPHA LTD,10,10,11,9,10,1000,100,N, ,5,12,8\n" +
		" , , , , , , , , , , , , , , , \n"
	idx, flags, bad, err := ParsePD([]byte(body))
	if err != nil || len(bad) != 0 {
		t.Fatal(err, bad)
	}
	if len(idx) != 1 || idx[0].Name != "S&P CNX Nifty" || idx[0].Close != 5232.2 || idx[0].Prev != 5201.05 {
		t.Errorf("index = %+v", idx)
	}
	if len(flags) != 1 || flags[0].Symbol != "TCS" || flags[0].Flag != "XDB" {
		t.Errorf("flags = %+v", flags)
	}
}

func TestRejectsWrongBundles(t *testing.T) {
	d := pit.MustDate("2026-11-27")
	if _, err := Open([]byte("<html>"), d); !errors.Is(err, ErrNotZip) {
		t.Errorf("html: %v", err)
	}
	if _, err := Open(zipWith(t, map[string]string{"bc26112026.csv": "", "pd26112026.csv": ""}), d); err == nil {
		t.Error("another day's bundle accepted")
	}
	if _, err := Open(zipWith(t, map[string]string{"bc27112026.csv": ""}), d); err == nil {
		t.Error("bundle without pd accepted")
	}
}
