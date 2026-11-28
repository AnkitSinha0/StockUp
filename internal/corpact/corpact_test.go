package corpact

import (
	"fmt"
	"strings"
	"testing"
)

// describe renders a Parsed compactly: "div 29.00 | bonus 1:1 | ?UNPARSED".
func describe(p Parsed) string {
	var out []string
	for _, a := range p.Actions {
		switch a.Kind {
		case Dividend:
			if a.Amount == nil {
				out = append(out, "div ?")
			} else {
				out = append(out, fmt.Sprintf("div %.2f", a.Amount.Float()))
			}
		case Bonus:
			out = append(out, fmt.Sprintf("bonus %d:%d", a.New, a.Held))
		case Split, Consolidation:
			out = append(out, fmt.Sprintf("%s %.2f>%.2f", a.Kind, a.FromFV.Float(), a.ToFV.Float()))
		case Rights:
			prem := "?"
			if a.Premium != nil {
				prem = fmt.Sprintf("%.2f", a.Premium.Float())
			}
			out = append(out, fmt.Sprintf("rights %d:%d@%s", a.New, a.Held, prem))
		case Scheme:
			out = append(out, "scheme")
		}
	}
	for _, u := range p.Unparsed {
		out = append(out, "?"+u)
	}
	return strings.Join(out, " | ")
}

// Every input is a real purpose text from NSE's 2010–2026 bc files.
func TestParseRealPurposes(t *testing.T) {
	cases := map[string]string{
		"BONUS 1:1/DIV-RS 29      ":  "bonus 1:1 | div 29.00",
		"DIV - RS 6.05 PER SHARE  ":  "div 6.05",
		"AGM/DIV-RS.3.30 PER SHARE":  "div 3.30",
		"DIVIDEND-RE.1/- PER SHARE":  "div 1.00",
		"INTERIM DIVIDEND":           "div ?",
		"2ND INTERIM DIVIDEND":       "div ?",
		"3RD INT DIV-RS.2/- PR SHR":  "div 2.00",
		"ANNUAL GENERAL MEETING":     "",
		"Annual General Meeting":     "",
		"ANNUAL BOOK CLOSURE":        "",
		"AGM/DIV-RS5.50/ELECT- DIR":  "div 5.50",
		"FV SPLIT RS.10 TO RS.2":     "split 10.00>2.00",
		"FV SPLIT RS.2/- TO RE.1/-":  "split 2.00>1.00",
		"FV SPLIT RS.10/- TO RS.5/":  "split 10.00>5.00",
		"FV SPLT FRM RS 10 TO RS 2":  "split 10.00>2.00",
		"FVSPLT FRM RS 10 TO RS 2":   "split 10.00>2.00",
		"FV SPL-RS10TORE1/DIV-1.50":  "split 10.00>1.00 | div 1.50",
		"BON 1:1/FV SPL RS.5TORE.1":  "bonus 1:1 | split 5.00>1.00",
		"FV SPL-RS10TORS5/BON-2:1":   "split 10.00>5.00 | bonus 2:1",
		"BONUS 1: 2":                 "bonus 1:2",
		"BON1:1/FV SPL RS.10TORE.1":  "bonus 1:1 | split 10.00>1.00",
		"CONSOLIDATION RE1 TO RS10":  "consolidation 1.00>10.00",
		"DIV- FIN RS.3.50+SPL RS.2":  "div 5.50",
		"DIV-INT RE 2.5+SPL RE 2.5":  "div 5.00",
		"AGM/DIV-FIN 8.75+SPL 0.75":  "div 9.50",
		"AGM/DIV-FIN RS0.6+SPRS1.4":  "div 2.00",
		"SPL DIV-RS.80/- PER SHARE":  "div 80.00",
		"SPL INT DIV-RS.63/- PR SH":  "div 63.00",
		"DIVIDEND-RE.0.70 PER UNIT":  "div 0.70",
		"DIV-RS.6/FV SPL RS2TORE1":   "div 6.00 | split 2.00>1.00",
		"RIGHTS 7:13 @PREM RS.40/-":  "rights 7:13@40.00",
		"RIGHTS 3:10 @PREM RS.91.5":  "rights 3:10@91.50",
		"RHTS 2:5 @PREM RS.50/-":     "rights 2:5@50.00",
		"AGM/DIV-RS.2/RH2:9@PRM215":  "div 2.00 | rights 2:9@215.00",
		"RHT EQ1:20@PRM 715&3W:1EQ":  "rights 1:20@715.00",
		"RIGHTS-EQ3:11 & 1WRNT:1EQ":  "rights 3:11@?",
		"SCHEME OF ARRANGEMENT":      "scheme",
		"SCH OF AGMT- BONUS DEB1:1":  "scheme",
		"CAPITAL REDUCTION":          "scheme",
		"BONUS 1 DVR : 10 EQ SHARE":  "scheme",
		"AGM/DIVIDEND - 5%":          "div ?",
		"4CCPS:9E@PRM 540/-PR CCPS":  "?4CCPS:9E@PRM 540PR CCPS",
		"INT DIV/FV SPL RS10TORE1":   "div ? | split 10.00>1.00",
		"BOOK CLOSURE CANCELLED":     "",
		"DIV-RS.5.50 PR SH/BON-1:1":  "div 5.50 | bonus 1:1",
		"AGM/DIV RE.0.80 PER SHARE":  "div 0.80",
		"DIVIDEND RS 2.50 PER SHARE": "div 2.50",
		"AGM/DIV.RS.2/- PER SHARE":   "div 2.00",
		"INTERIM DIV RS 1.5 PER SH":  "div 1.50",
		"DIVIDEND RS2PER SHARE":      "div 2.00",
		"FIN DIVIDEND RS 8 PR SHR":   "div 8.00",
		"DIV-FIN RS.12.5+INT RS.9":   "div 21.50",
		"SPECIAL INTERIM DIVIDEND":   "div ?",
		"DIVIDEND":                   "div ?",
		"INTEREST PAYMENT":           "?INTEREST PAYMENT",
		"DIV-RS1.8/RHTS1:3@PRM30/-":  "div 1.80 | rights 1:3@30.00",
		"AGM/2ND INT DIV-RS.2":       "div 2.00",
		"FV SPL RS.5TORE.1/BON1:1":   "split 5.00>1.00 | bonus 1:1",
		"BON 2:3/DIV-RS.6 PR SHR":    "bonus 2:3 | div 6.00",
		"BONS1:1":                    "bonus 1:1",
		"2DINTDIV RE 0.36 PERSHARE":  "div 0.36",
		"AGM/DIVRS.2.50- PER SHARE":  "div 2.50",
		"SPL INTDIV RS 30 PERSHARE":  "div 30.00",
		"AGM/DIV-RS.2.5/ELCTN-DIRS":  "div 2.50",
		"BONUS @ 1:1":                "bonus 1:1",
		"BONUS: 1:4":                 "bonus 1:4",
		"RIGHTS@3:2 AT PAR":          "rights 3:2@0.00",
		"ELECTION OF DIRECTORS":      "",
		"DV-FIN 7.5+SPL 7.5/BON1:1":  "div 15.00 | bonus 1:1",
		"EXTR-ORDNRY GNRL MEETING":   "",
		"FV-SPTLRS10TORS2":           "split 10.00>2.00",
		"RIGHTS- 1NCD&2WRNTS:8EQSH":  "?RIGHTS- 1NCD&2WRNTS:8EQSH",
	}
	for in, want := range cases {
		if got := describe(Parse(in)); got != want {
			t.Errorf("%-28q → %q, want %q", in, got, want)
		}
	}
}

func TestPriceFactor(t *testing.T) {
	cases := []struct {
		purpose string
		want    float64
	}{
		{"BONUS 1:1", 0.5},
		{"BONUS 1:2", 2.0 / 3},
		{"BONUS 4:1", 0.2},
		{"FV SPLIT RS.10 TO RS.2", 0.2},
		{"CONSOLIDATION RE1 TO RS10", 10},
	}
	for _, c := range cases {
		a := Parse(c.purpose).Actions[0]
		if got, ok := a.PriceFactor(); !ok || fmt.Sprintf("%.6f", got) != fmt.Sprintf("%.6f", c.want) {
			t.Errorf("%s: factor %v %v, want %v", c.purpose, got, ok, c.want)
		}
	}
	if _, ok := Parse("DIV-RS.5").Actions[0].PriceFactor(); ok {
		t.Error("a dividend has no share-count factor")
	}
}
