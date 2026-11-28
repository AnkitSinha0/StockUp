// Package indexfile reads the index history files downloaded by hand from
// niftyindices.com (Reports → Historical Data), one year per file:
//
//	price index  "NIFTY 50_Historical_PR_01012005to31122005.csv"
//	             "Index Name","Date","Open","High","Low","Close"
//	TRI          "NIFTY 50_Historical_TR_01012005to31122005.csv"
//	             "IndexName","Date","Total Returns Index","Net Total Return Index"
//
// Dates look like "30 Dec 2005"; rows run newest first. The kind of file is decided by
// its header, not its name.
package indexfile

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/pit"
)

// Series names, as stored in index_history.
const (
	Price          = "price"
	TotalReturn    = "total_return"
	NetTotalReturn = "net_total_return"
)

// Row is one index value on one day.
type Row struct {
	Name, Series           string
	Date                   pit.Date
	Open, High, Low, Close float64 // only Close for the TRI series
}

// Bad is a row that couldn't be read.
type Bad struct {
	Line   int
	Reason string
}

// Parse reads one file of either kind.
func Parse(body []byte) ([]Row, []Bad, error) {
	body = bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(body))
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("header: %w", err)
	}
	for i := range head {
		head[i] = strings.ToLower(strings.Join(strings.Fields(head[i]), ""))
	}
	var tri bool
	switch strings.Join(head, ",") {
	case "indexname,date,open,high,low,close":
	case "indexname,date,totalreturnsindex,nettotalreturnindex":
		tri = true
	default:
		return nil, nil, fmt.Errorf("header %q is neither a price-index nor a TRI file", head)
	}
	var out []Row
	var bad []Bad
	for line := 2; ; line++ {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return out, bad, nil
		}
		if err != nil {
			return out, bad, fmt.Errorf("line %d: %w", line, err)
		}
		if len(rec) == 0 || (len(rec) == 1 && strings.TrimSpace(rec[0]) == "") {
			continue
		}
		if len(rec) != len(head) {
			bad = append(bad, Bad{line, fmt.Sprintf("%d columns, want %d", len(rec), len(head))})
			continue
		}
		name := strings.TrimSpace(rec[0])
		t, err := time.Parse("2 Jan 2006", strings.TrimSpace(rec[1]))
		if err != nil {
			bad = append(bad, Bad{line, fmt.Sprintf("date %q", rec[1])})
			continue
		}
		d, _ := pit.NewDate(t.Year(), t.Month(), t.Day())
		nums := make([]float64, len(rec)-2)
		ok := true
		for i, s := range rec[2:] {
			v, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", ""), 64)
			if err != nil || v <= 0 {
				bad = append(bad, Bad{line, fmt.Sprintf("value %q", s)})
				ok = false
				break
			}
			nums[i] = v
		}
		if !ok || name == "" {
			continue
		}
		if tri {
			out = append(out, Row{Name: name, Series: TotalReturn, Date: d, Close: nums[0]},
				Row{Name: name, Series: NetTotalReturn, Date: d, Close: nums[1]})
		} else {
			out = append(out, Row{Name: name, Series: Price, Date: d, Open: nums[0], High: nums[1], Low: nums[2], Close: nums[3]})
		}
	}
}
