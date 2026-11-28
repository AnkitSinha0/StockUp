// Package bundle opens NSE's daily "PR" bundle (PRddmmyy.zip): one zip per trading day
// holding many small files. stockUp reads three of them:
//
//   - bc: corporate actions (splits, bonuses, dividends, rights) with their ex-dates.
//     Each action is listed for days before and after its ex-date, so the first file
//     that lists it is when the market knew about it.
//   - pd: every security's day plus index closes (Nifty 50 and others) and a CORP_IND
//     flag on the ex-date itself (e.g. "XD" ex-dividend, "XB" ex-bonus).
//   - mcap: market capitalisation per company (from about 2012).
//
// Member names change case and date style over the years (Bc040110.csv in 2010,
// bc27112026.csv in 2026), so members are found by kind and date, not by exact name.
// The package only opens and checks the zip; parsing the members is separate.
package bundle

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/bhav"
	"github.com/AnkitSinha0/stockup/internal/pit"
)

// ErrNotZip means the body isn't a zip at all (usually a block or error page).
var ErrNotZip = errors.New("not a zip file")

// ErrWrongDay means the zip is a bundle, but not for the day asked. NSE's archive has
// at least one: PR020118.zip (2 Jan 2018) holds 2 Jan 2019's files.
var ErrWrongDay = errors.New("bundle is for another day")

// Kind names a member file of the bundle.
type Kind string

const (
	CorporateActions Kind = "bc"
	PriceData        Kind = "pd"
	MarketCap        Kind = "mcap"
)

// Required members: a bundle without these is rejected rather than stored.
var required = []Kind{CorporateActions, PriceData}

// Bundle is one day's opened zip.
type Bundle struct {
	Date    pit.Date
	members map[Kind]*zip.File
}

// Open checks that body is the bundle for day d and indexes its members.
func Open(body []byte, d pit.Date) (*Bundle, error) {
	if !bytes.HasPrefix(body, []byte("PK\x03\x04")) {
		return nil, ErrNotZip
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}
	b := &Bundle{Date: d, members: map[Kind]*zip.File{}}
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		k, ok := kindOf(path.Base(zf.Name), d)
		if !ok {
			continue
		}
		if prev, dup := b.members[k]; dup {
			return nil, fmt.Errorf("bundle %s has two %s files (%s, %s)", d, k, prev.Name, zf.Name)
		}
		b.members[k] = zf
	}
	for _, k := range required {
		if b.members[k] == nil {
			return nil, fmt.Errorf("bundle %s has no %s file for that day: %w", d, k, ErrWrongDay)
		}
	}
	return b, nil
}

// kindOf matches names like Bc040110.csv, bc27112026.csv, mcap27112026.csv: a known
// prefix, then the day as DDMMYY or DDMMYYYY, then .csv, in any letter case.
func kindOf(name string, d pit.Date) (Kind, bool) {
	n := strings.ToLower(name)
	s := d.String() // YYYY-MM-DD
	short := s[8:10] + s[5:7] + s[2:4]
	long := s[8:10] + s[5:7] + s[0:4]
	for _, k := range []Kind{MarketCap, CorporateActions, PriceData} {
		p := string(k)
		if n == p+short+".csv" || n == p+long+".csv" {
			return k, true
		}
	}
	return "", false
}

// Has reports whether the bundle has a member of this kind.
func (b *Bundle) Has(k Kind) bool { return b.members[k] != nil }

// Modified is a member's zip time as a real instant (see bhav.ZipTime), or zero.
func (b *Bundle) Modified(k Kind) time.Time {
	if zf := b.members[k]; zf != nil {
		return bhav.ZipTime(zf.Modified)
	}
	return time.Time{}
}

// Read returns a member's bytes.
func (b *Bundle) Read(k Kind) ([]byte, error) {
	zf := b.members[k]
	if zf == nil {
		return nil, fmt.Errorf("bundle %s has no %s file", b.Date, k)
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 64<<20))
}
