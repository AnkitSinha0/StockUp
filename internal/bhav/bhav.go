// Package bhav reads NSE's daily price files ("bhavcopies") in both formats.
//
// Formats, from real files (27 Nov 2026 survey):
//   - legacy, up to 5 Jul 2024: cmDDMONYYYYbhav.csv inside a zip. Columns SYMBOL,
//     SERIES, OPEN, HIGH, LOW, CLOSE, LAST, PREVCLOSE, TOTTRDQTY, TOTTRDVAL,
//     TIMESTAMP, then TOTALTRADES and ISIN from about 2011. Every line ends with a
//     trailing comma. Dates look like 3-JAN-2005. Some days NSE rebuilt later
//     (e.g. 2020-07-13) differ: CSV inside a same-named folder, no trailing comma,
//     dates like 13-Jul-20, and a zip time weeks after the trading day.
//   - UDiFF, from 8 Jul 2024 (and also published for 5 Jul 2024):
//     BhavCopy_NSE_CM_0_0_0_YYYYMMDD_F_0000.csv inside a zip, 34 columns with ISO dates,
//     ISIN and the company name.
//
// The parser is pure: bytes in, rows out. It doesn't filter series or touch the
// database. A row it can't read is reported in File.Bad, never silently dropped.
package bhav

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/pit"
)

// ParserVersion changes whenever parsing changes what rows come out, so files can be
// re-ingested knowingly.
const ParserVersion = 1

// Format is the bhavcopy layout.
type Format string

const (
	Legacy Format = "legacy"
	UDiFF  Format = "udiff"
)

// FormatFor picks the format NSE publishes for a trading day.
func FormatFor(d, udiffFrom pit.Date) Format {
	if d.Before(udiffFrom) {
		return Legacy
	}
	return UDiFF
}

var months = [...]string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}

// URL fills a config URL template for a day.
func URL(template string, d pit.Date) string {
	s := d.String() // YYYY-MM-DD
	mm, _ := strconv.Atoi(s[5:7])
	r := strings.NewReplacer(
		"{YYYYMMDD}", s[0:4]+s[5:7]+s[8:10],
		"{YYYY}", s[0:4],
		"{MON}", months[mm-1],
		"{DD}", s[8:10],
		"{MM}", s[5:7],
		"{YY}", s[2:4],
	)
	return r.Replace(template)
}

// Row is one security's day as NSE published it. Prices are rupees per share.
type Row struct {
	Line      int // line number in the CSV, for error messages
	Symbol    string
	Series    string
	ISIN      string // empty in legacy files before ~2011
	Name      string // UDiFF only
	Open      float64
	High      float64
	Low       float64
	Close     float64
	Last      *float64
	PrevClose *float64
	Volume    int64   // shares traded
	Turnover  float64 // value traded, ₹
	Trades    *int64  // number of trades; missing in early legacy files
}

// BadRow is a line that couldn't be read.
type BadRow struct {
	Line   int
	Symbol string
	Series string
	Reason string
}

// File is one parsed bhavcopy.
type File struct {
	Date     pit.Date
	Format   Format
	Entry    string    // CSV file name inside the zip
	FileTime time.Time // when NSE wrote the CSV, as a real instant
	Rows     []Row
	Bad      []BadRow
}

// ErrNotZip means the body isn't a zip at all, e.g. an HTML error page sent with 200.
var ErrNotZip = errors.New("response is not a zip file")

// Parse reads a bhavcopy zip for the given trading day and format.
func Parse(body []byte, d pit.Date, f Format) (*File, error) {
	if !bytes.HasPrefix(body, []byte("PK\x03\x04")) {
		return nil, ErrNotZip
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}
	// Some files NSE rebuilt later put the CSV inside a folder of the same name
	// (2020-07-13: "cm13JUL2020bhav.csv/cm13JUL2020bhav.csv"). Folder entries are
	// skipped and only the file's own name has to match.
	var files []*zip.File
	for _, zf := range zr.File {
		if !zf.FileInfo().IsDir() {
			files = append(files, zf)
		}
	}
	if len(files) != 1 {
		return nil, fmt.Errorf("zip has %d files, want exactly 1", len(files))
	}
	entry := files[0]
	if want := entryName(d, f); !strings.EqualFold(path.Base(entry.Name), want) {
		return nil, fmt.Errorf("zip contains %q, want %q (wrong day or format?)", entry.Name, want)
	}
	rc, err := entry.Open()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(rc, 64<<20))
	rc.Close()
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", entry.Name, err)
	}

	out := &File{Date: d, Format: f, Entry: entry.Name, FileTime: ZipTime(entry.Modified)}
	switch f {
	case Legacy:
		err = parseLegacy(data, out)
	case UDiFF:
		err = parseUDiFF(data, out)
	default:
		err = fmt.Errorf("unknown format %q", f)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", entry.Name, err)
	}
	return out, nil
}

func entryName(d pit.Date, f Format) string {
	if f == Legacy {
		return URL("cm{DD}{MON}{YYYY}bhav.csv", d)
	}
	return URL("BhavCopy_NSE_CM_0_0_0_{YYYYMMDD}_F_0000.csv", d)
}

// ZipTime turns a zip entry's modification time into a real instant. Used for every
// NSE zip (price files and PR bundles).
//
// The trap (seen in real NSE files): a zip entry stores its time either as an
// "extended timestamp" (a real instant; Go reports it in a +05:30 zone for NSE files)
// or only as an old MS-DOS date and time, which has no time zone at all. For DOS-only
// entries Go labels the wall-clock time as UTC. NSE's clocks run on India time, so
// "17:33 UTC" really means 17:33 IST. Taking it literally would move the file 5.5
// hours later than it really was.
func ZipTime(t time.Time) time.Time {
	if t.Location() == time.UTC {
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, pit.IST)
	}
	return t
}

// utf8BOM is the byte-order mark some Windows tools put at the start of a CSV.
var utf8BOM = string([]byte{0xEF, 0xBB, 0xBF})

// columns maps header names to indexes and checks the required ones exist.
type columns map[string]int

func readHeader(rec []string, required []string) (columns, error) {
	cols := columns{}
	for i, h := range rec {
		h = strings.TrimSpace(strings.TrimPrefix(h, utf8BOM))
		if h == "" {
			continue // legacy trailing comma
		}
		if _, dup := cols[h]; dup {
			return nil, fmt.Errorf("header column %q appears twice", h)
		}
		cols[h] = i
	}
	var missing []string
	for _, r := range required {
		if _, ok := cols[r]; !ok {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("header is missing column(s) %s (format changed?)", strings.Join(missing, ", "))
	}
	return cols, nil
}

func (c columns) get(rec []string, name string) string {
	i, ok := c[name]
	if !ok || i >= len(rec) {
		return ""
	}
	return strings.TrimSpace(rec[i])
}

var legacyRequired = []string{"SYMBOL", "SERIES", "OPEN", "HIGH", "LOW", "CLOSE", "LAST", "PREVCLOSE", "TOTTRDQTY", "TOTTRDVAL", "TIMESTAMP"}

var udiffRequired = []string{"TradDt", "Sgmt", "ISIN", "TckrSymb", "SctySrs", "FinInstrmNm", "OpnPric", "HghPric", "LwPric", "ClsPric", "LastPric", "PrvsClsgPric", "TtlTradgVol", "TtlTrfVal", "TtlNbOfTxsExctd"}

func parseLegacy(data []byte, out *File) error {
	return parseCSV(data, legacyRequired, func(c columns, rec []string, line int) (Row, error) {
		// Usually 13-JUL-2020; rebuilt files write 13-Jul-20 (month names match in any case).
		day, err := time.Parse("2-Jan-2006", c.get(rec, "TIMESTAMP"))
		if err != nil {
			day, err = time.Parse("2-Jan-06", c.get(rec, "TIMESTAMP"))
		}
		if err != nil {
			return Row{}, fmt.Errorf("TIMESTAMP %q is not a date", c.get(rec, "TIMESTAMP"))
		}
		if day.Format(time.DateOnly) != out.Date.String() {
			return Row{}, fmt.Errorf("TIMESTAMP %s is not the file's day %s", day.Format(time.DateOnly), out.Date)
		}
		return rowFrom(c, rec, line, fieldNames{
			symbol: "SYMBOL", series: "SERIES", isin: "ISIN", open: "OPEN", high: "HIGH", low: "LOW",
			close: "CLOSE", last: "LAST", prev: "PREVCLOSE", volume: "TOTTRDQTY", turnover: "TOTTRDVAL", trades: "TOTALTRADES",
		})
	}, out)
}

func parseUDiFF(data []byte, out *File) error {
	return parseCSV(data, udiffRequired, func(c columns, rec []string, line int) (Row, error) {
		if got := c.get(rec, "TradDt"); got != out.Date.String() {
			return Row{}, fmt.Errorf("TradDt %s is not the file's day %s", got, out.Date)
		}
		if sg := c.get(rec, "Sgmt"); sg != "CM" {
			return Row{}, fmt.Errorf("segment %q, want CM (cash market)", sg)
		}
		r, err := rowFrom(c, rec, line, fieldNames{
			symbol: "TckrSymb", series: "SctySrs", isin: "ISIN", open: "OpnPric", high: "HghPric", low: "LwPric",
			close: "ClsPric", last: "LastPric", prev: "PrvsClsgPric", volume: "TtlTradgVol", turnover: "TtlTrfVal", trades: "TtlNbOfTxsExctd",
		})
		r.Name = strings.Join(strings.Fields(c.get(rec, "FinInstrmNm")), " ")
		return r, err
	}, out)
}

func parseCSV(data []byte, required []string, row func(columns, []string, int) (Row, error), out *File) error {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1 // legacy lines have a trailing empty field; checked via the header map
	header, err := r.Read()
	if err != nil {
		return fmt.Errorf("read header: %w", err)
	}
	cols, err := readHeader(header, required)
	if err != nil {
		return err
	}
	line := 1
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		line++
		if err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue // blank line
		}
		got, err := row(cols, rec, line)
		if err != nil {
			out.Bad = append(out.Bad, BadRow{Line: line, Symbol: got.Symbol, Series: got.Series, Reason: err.Error()})
			continue
		}
		out.Rows = append(out.Rows, got)
	}
	if len(out.Rows) == 0 {
		return errors.New("no readable rows")
	}
	return nil
}

type fieldNames struct {
	symbol, series, isin, open, high, low, close, last, prev, volume, turnover, trades string
}

// rowFrom reads and sanity-checks one line. On error the returned Row still carries
// Symbol and Series so the caller can say which line was bad.
func rowFrom(c columns, rec []string, line int, n fieldNames) (Row, error) {
	r := Row{Line: line, Symbol: strings.ToUpper(c.get(rec, n.symbol)), Series: strings.ToUpper(c.get(rec, n.series)), ISIN: strings.ToUpper(c.get(rec, n.isin))}
	if r.Symbol == "" || r.Series == "" {
		return r, errors.New("empty symbol or series")
	}
	var errs []string
	num := func(col string) float64 {
		v, err := strconv.ParseFloat(c.get(rec, col), 64)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s=%q", col, c.get(rec, col)))
		}
		return v
	}
	optNum := func(col string) *float64 {
		s := c.get(rec, col)
		if s == "" {
			return nil
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s=%q", col, s))
			return nil
		}
		return &v
	}
	r.Open, r.High, r.Low, r.Close = num(n.open), num(n.high), num(n.low), num(n.close)
	r.Last, r.PrevClose = optNum(n.last), optNum(n.prev)
	r.Turnover = num(n.turnover)
	vol, err := strconv.ParseInt(c.get(rec, n.volume), 10, 64)
	if err != nil {
		errs = append(errs, fmt.Sprintf("%s=%q", n.volume, c.get(rec, n.volume)))
	}
	r.Volume = vol
	if s := c.get(rec, n.trades); s != "" {
		t, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s=%q", n.trades, s))
		} else {
			r.Trades = &t
		}
	}
	if len(errs) > 0 {
		return r, fmt.Errorf("not a number: %s", strings.Join(errs, ", "))
	}
	switch {
	case r.Open <= 0 || r.High <= 0 || r.Low <= 0 || r.Close <= 0:
		return r, fmt.Errorf("non-positive price (O %v H %v L %v C %v)", r.Open, r.High, r.Low, r.Close)
	case r.High < r.Low || r.Open > r.High || r.Open < r.Low || r.Close > r.High || r.Close < r.Low:
		return r, fmt.Errorf("prices out of the day's range (O %v H %v L %v C %v)", r.Open, r.High, r.Low, r.Close)
	case r.Volume < 0 || r.Turnover < 0:
		return r, errors.New("negative volume or turnover")
	}
	return r, nil
}
