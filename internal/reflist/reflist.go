// Package reflist reads NSE's reference lists:
//
//   - symbolchange.csv: OLD symbol → NEW symbol from a date (renames).
//   - namechange.csv:   a symbol's company changed its name.
//   - delisted.csv:     delisted companies and how (voluntary, compulsory, liquidation).
//     NSE stopped updating it in Nov 2020.
//   - EQUITY_L.csv:     companies listed today, with face value and listing date.
//
// Surveyed 28 Nov 2026: dates are DD-MON-YYYY, except delisted.csv (DD-Mon-YY, Latin-1
// text, extra empty columns, a blank line). A row that can't be read is returned in
// Bad, never silently dropped.
package reflist

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AnkitSinha0/stockup/internal/money"
	"github.com/AnkitSinha0/stockup/internal/pit"
)

// Name is a list's file name, also its key in the raw store.
type Name string

const (
	SymbolChanges Name = "symbolchange.csv"
	NameChanges   Name = "namechange.csv"
	Delisted      Name = "delisted.csv"
	Listed        Name = "EQUITY_L.csv"
)

// All lists, in import order.
var All = []Name{SymbolChanges, NameChanges, Delisted, Listed}

// Bad is a row that couldn't be read.
type Bad struct {
	Line   int
	Reason string
}

type SymbolChange struct {
	Company, Old, New string
	Effective         pit.Date
}

type NameChange struct {
	Symbol, OldName, NewName string
	Effective                pit.Date
}

type Delisting struct {
	Symbol, Company string
	Date            pit.Date
	Kind            string // voluntary, compulsory, liquidation, other
	KindText        string // NSE's words
}

type Listing struct {
	Symbol, Company, Series, ISIN string
	ListedOn                      pit.Date
	FaceValue, PaidUp             money.Paise
	MarketLot                     int64
}

// table reads a CSV, checks its header and hands each data row to fn. Rows that are
// entirely empty are skipped.
func table(body []byte, header []string, fn func(rec []string) error) ([]Bad, error) {
	if !utf8.Valid(body) {
		body = latin1(body)
	}
	body = bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(body))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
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
		if err := fn(rec); err != nil {
			bad = append(bad, Bad{line, err.Error()})
		}
	}
}

// day reads 30-OCT-2019 or 15-Apr-02 (two-digit years are 20YY: NSE's lists start in
// the 1990s only for four-digit files).
func day(s string) (pit.Date, error) {
	for _, layout := range []string{"2-Jan-2006", "2-Jan-06"} {
		if t, err := time.Parse(layout, s); err == nil {
			return pit.DateOf(time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, pit.IST)), nil
		}
	}
	return pit.Date{}, fmt.Errorf("date %q not understood", s)
}

func ParseSymbolChanges(body []byte) ([]SymbolChange, []Bad, error) {
	var out []SymbolChange
	bad, err := table(body, []string{"NAME OF THE COMPANY", "OLD SYMBOL", "NEW SYMBOL", "EFFECTIVE DATE"}, func(r []string) error {
		d, err := day(r[3])
		if err != nil {
			return err
		}
		if r[1] == "" || r[2] == "" {
			return fmt.Errorf("symbols %q → %q", r[1], r[2])
		}
		if strings.EqualFold(r[1], r[2]) {
			return nil // NSE's list has a few X → X rows (11 on 28 Nov 2026); they change nothing
		}
		out = append(out, SymbolChange{Company: r[0], Old: strings.ToUpper(r[1]), New: strings.ToUpper(r[2]), Effective: d})
		return nil
	})
	return out, bad, err
}

func ParseNameChanges(body []byte) ([]NameChange, []Bad, error) {
	var out []NameChange
	bad, err := table(body, []string{"SYMBOL", "OLD NAME OF THE COMPANY", "NEW NAME OF THE COMPANY", "EFFECTIVE DATE"}, func(r []string) error {
		d, err := day(r[3])
		if err != nil {
			return err
		}
		if r[0] == "" {
			return errors.New("no symbol")
		}
		out = append(out, NameChange{Symbol: strings.ToUpper(r[0]), OldName: r[1], NewName: r[2], Effective: d})
		return nil
	})
	return out, bad, err
}

func ParseDelisted(body []byte) ([]Delisting, []Bad, error) {
	var out []Delisting
	bad, err := table(body, []string{"Symbol", "Company", "Delisted Date", "Type of Delisting"}, func(r []string) error {
		d, err := day(r[2])
		if err != nil {
			return err
		}
		if r[0] == "" {
			return errors.New("no symbol")
		}
		t := strings.ToLower(r[3])
		kind := "other"
		switch {
		case strings.Contains(t, "voluntary"):
			kind = "voluntary"
		case strings.Contains(t, "compulsory"):
			kind = "compulsory"
		case strings.Contains(t, "liquidation"):
			kind = "liquidation"
		}
		out = append(out, Delisting{Symbol: strings.ToUpper(r[0]), Company: r[1], Date: d, Kind: kind, KindText: r[3]})
		return nil
	})
	return out, bad, err
}

func ParseListed(body []byte) ([]Listing, []Bad, error) {
	var out []Listing
	bad, err := table(body, []string{"SYMBOL", "NAME OF COMPANY", "SERIES", "DATE OF LISTING", "PAID UP VALUE", "MARKET LOT", "ISIN NUMBER", "FACE VALUE"}, func(r []string) error {
		d, err := day(r[3])
		if err != nil {
			return err
		}
		paid, err := money.ParseRupees(r[4])
		if err != nil {
			return fmt.Errorf("paid up value: %w", err)
		}
		face, err := money.ParseRupees(r[7])
		if err != nil {
			return fmt.Errorf("face value: %w", err)
		}
		var lot int64
		if _, err := fmt.Sscan(r[5], &lot); err != nil || lot <= 0 {
			return fmt.Errorf("market lot %q", r[5])
		}
		if face <= 0 || paid <= 0 {
			return fmt.Errorf("face value %s, paid up %s", face, paid)
		}
		out = append(out, Listing{Symbol: strings.ToUpper(r[0]), Company: r[1], Series: r[2], ListedOn: d,
			PaidUp: paid, MarketLot: lot, ISIN: strings.ToUpper(r[6]), FaceValue: face})
		return nil
	})
	return out, bad, err
}

// latin1 turns Latin-1 bytes into UTF-8: each byte is the code point of the same value.
func latin1(b []byte) []byte {
	var buf bytes.Buffer
	for _, c := range b {
		buf.WriteRune(rune(c))
	}
	return buf.Bytes()
}
