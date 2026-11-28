package bundle

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AnkitSinha0/stockup/internal/pit"
)

// ParserVersion changes whenever parsing changes what comes out of a bundle.
const ParserVersion = 1

// Bad is a row that couldn't be read. It is reported, never silently dropped.
type Bad struct {
	Line   int
	Reason string
}

// Notice is one row of the bc file: a corporate action and its dates as NSE listed
// them that day. Purpose is NSE's free text ("BONUS 1:1/DIV-RS 29"); package corpact
// turns it into actions. Dates NSE left blank are zero.
type Notice struct {
	Line                         int
	Series, Symbol, Security     string
	Record, BCStart, BCEnd, ExOn pit.Date
	Purpose                      string
}

// IndexRow is an index's day from the pd file (rows with MKT = Y).
type IndexRow struct {
	Line                         int
	Name                         string // as printed that day, e.g. "S&P CNX Nifty" (2010), "Nifty 50" (2018)
	Prev, Open, High, Low, Close float64
}

// Flag is a security's CORP_IND on that day in the pd file: the day is an ex-date.
// Seen values: XD ex-dividend, XB ex-bonus, XR ex-rights, XI ex-interest, XO other,
// and combinations such as XDB.
type Flag struct {
	Line           int
	Series, Symbol string
	Flag           string
}

// ParseBC reads a bc (corporate actions) file. Layout seen 2010–2026:
// SERIES,SYMBOL,SECURITY,RECORD_DT,BC_STRT_DT,BC_END_DT,EX_DT,ND_STRT_DT,ND_END_DT,PURPOSE
// with dates as 16/06/2018 (to ~2025) or 2026-11-27, and " " for none.
func ParseBC(body []byte) ([]Notice, []Bad, error) {
	var out []Notice
	bad, err := table(body, []string{"SERIES", "SYMBOL", "SECURITY", "RECORD_DT", "BC_STRT_DT", "BC_END_DT", "EX_DT", "ND_STRT_DT", "ND_END_DT", "PURPOSE"},
		func(line int, r []string) error {
			// An unquoted comma inside the security name ("Regular Income Bond, Opti",
			// 2010) adds columns; the name is the only free-text field before the
			// dates, so the extra fields belong to it.
			if extra := len(r) - 10; extra > 0 {
				r = append([]string{r[0], r[1], strings.Join(r[2:3+extra], ", ")}, r[3+extra:]...)
			}
			n := Notice{Line: line, Series: strings.ToUpper(r[0]), Symbol: strings.ToUpper(r[1]), Security: r[2], Purpose: r[9]}
			var err error
			for i, dst := range []*pit.Date{&n.Record, &n.BCStart, &n.BCEnd, &n.ExOn} {
				if *dst, err = bcDate(r[3+i]); err != nil {
					return err
				}
			}
			if n.Symbol == "" || n.Purpose == "" {
				return errors.New("no symbol or purpose")
			}
			out = append(out, n)
			return nil
		})
	return out, bad, err
}

func bcDate(s string) (pit.Date, error) {
	if s == "" {
		return pit.Date{}, nil
	}
	for _, layout := range []string{"02/01/2006", "2006-01-02", "2-Jan-2006", "2/1/2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return pit.NewDate(t.Year(), t.Month(), t.Day())
		}
	}
	return pit.Date{}, fmt.Errorf("date %q not understood", s)
}

// ParsePD reads a pd file: index rows (MKT = Y) and ex-date flags on security rows.
// Layout seen 2010–2026: MKT,SERIES,SYMBOL,SECURITY,PREV_CL_PR,OPEN_PRICE,HIGH_PRICE,
// LOW_PRICE,CLOSE_PRICE,NET_TRDVAL,NET_TRDQTY,IND_SEC,CORP_IND,TRADES,HI_52_WK,LO_52_WK.
func ParsePD(body []byte) ([]IndexRow, []Flag, []Bad, error) {
	var idx []IndexRow
	var flags []Flag
	bad, err := table(body, []string{"MKT", "SERIES", "SYMBOL", "SECURITY", "PREV_CL_PR", "OPEN_PRICE", "HIGH_PRICE", "LOW_PRICE", "CLOSE_PRICE", "NET_TRDVAL", "NET_TRDQTY", "IND_SEC", "CORP_IND"},
		func(line int, r []string) error {
			switch strings.ToUpper(r[0]) {
			case "Y":
				row := IndexRow{Line: line, Name: r[3]}
				for i, dst := range []*float64{&row.Prev, &row.Open, &row.High, &row.Low, &row.Close} {
					v, err := strconv.ParseFloat(r[4+i], 64)
					if err != nil {
						return fmt.Errorf("index %q column %d: %q is not a number", r[3], 5+i, r[4+i])
					}
					*dst = v
				}
				if row.Name == "" {
					return errors.New("index row without a name")
				}
				if row.Close <= 0 {
					return fmt.Errorf("index %q close %v", row.Name, row.Close)
				}
				idx = append(idx, row)
			default:
				if f := strings.ToUpper(r[12]); f != "" && r[2] != "" {
					flags = append(flags, Flag{Line: line, Series: strings.ToUpper(r[1]), Symbol: strings.ToUpper(r[2]), Flag: f})
				}
			}
			return nil
		})
	return idx, flags, bad, err
}

// ErrEmpty means a member file has no bytes at all, not even a header. NSE's archive
// has some (the bc file in PR100122.zip, 10 Jan 2022). It's a day without that file's
// rows, not a broken bundle.
var ErrEmpty = errors.New("member file is empty")

// table reads a CSV with the given leading header columns, trims every field and
// skips empty lines, handing each row and its line number to fn.
func table(body []byte, header []string, fn func(line int, rec []string) error) ([]Bad, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, ErrEmpty
	}
	if !utf8.Valid(body) {
		var buf bytes.Buffer
		for _, c := range body {
			buf.WriteRune(rune(c)) // Latin-1
		}
		body = buf.Bytes()
	}
	body = bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(body))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("header: %w", err)
	}
	if len(head) < len(header) {
		return nil, fmt.Errorf("header %q: want %q", head, header)
	}
	for i, h := range header {
		if !strings.EqualFold(strings.TrimSpace(head[i]), h) {
			return nil, fmt.Errorf("column %d is %q, want %q", i+1, head[i], h)
		}
	}
	var bad []Bad
	for line := 2; ; line++ {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return bad, nil
		}
		if err != nil {
			return bad, fmt.Errorf("line %d: %w", line, err)
		}
		empty := true
		for i := range rec {
			rec[i] = strings.Join(strings.Fields(rec[i]), " ")
			if rec[i] != "" {
				empty = false
			}
		}
		if empty {
			continue
		}
		if len(rec) < len(header) {
			bad = append(bad, Bad{line, fmt.Sprintf("%d columns, want %d", len(rec), len(header))})
			continue
		}
		if err := fn(line, rec); err != nil {
			bad = append(bad, Bad{line, err.Error()})
		}
	}
}
