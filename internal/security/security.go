// Package security is the security master: one internal id per real security, with the
// names people use for it (NSE symbol, ISIN, BSE code, company name) stored as dated
// labels.
//
// Why dated: symbols get renamed, an ISIN changes after a stock split, companies
// demerge, and a dead ticker can be reused by an unrelated company years later. A lookup
// by label alone can return the wrong company; a lookup by label *and date* cannot.
package security

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/pit"
)

// Kind is the type of label.
type Kind string

const (
	NSESymbol Kind = "nse_symbol"
	ISIN      Kind = "isin"
	BSECode   Kind = "bse_code"
	Name      Kind = "name"
)

var (
	ErrNotFound = errors.New("no security has that label on that date")
	ErrOverlap  = errors.New("label overlaps an existing one (same label on another security, or two labels of this kind at once)")
)

// ID is an internal security id. It means nothing outside this database.
type ID int64

// Label is one dated name for a security. ValidTo is exclusive; zero means "still valid".
type Label struct {
	Security     ID
	Kind         Kind
	Value        string
	ValidFrom    pit.Date
	ValidTo      pit.Date
	SourceFileID int64 // raw_files.id the label was read from; 0 if entered by hand
}

// DB is satisfied by *sql.DB and *sql.Tx, so callers choose the transaction.
type DB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Create makes a new security with no labels yet.
func Create(ctx context.Context, db DB, note string, now time.Time) (ID, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO securities(created_at, note) VALUES (?, ?)`, now.Unix(), nullable(note))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return ID(id), err
}

// Normalize puts a label into its canonical form, or rejects it.
func Normalize(kind Kind, value string) (string, error) {
	v := strings.TrimSpace(value)
	switch kind {
	case NSESymbol:
		v = strings.ToUpper(v)
		if v == "" || strings.ContainsAny(v, " \t") {
			return "", fmt.Errorf("NSE symbol %q: empty or contains spaces", value)
		}
	case ISIN:
		v = strings.ToUpper(v)
		if err := ValidateISIN(v); err != nil {
			return "", err
		}
	case BSECode:
		if len(v) != 6 || strings.Trim(v, "0123456789") != "" {
			return "", fmt.Errorf("BSE code %q: want 6 digits", value)
		}
	case Name:
		v = strings.Join(strings.Fields(v), " ")
		if v == "" {
			return "", errors.New("company name is empty")
		}
	default:
		return "", fmt.Errorf("unknown label kind %q", kind)
	}
	return v, nil
}

// AddLabel attaches a dated label. The database rejects overlaps (see migration 0001).
func AddLabel(ctx context.Context, db DB, l Label, now time.Time) error {
	v, err := Normalize(l.Kind, l.Value)
	if err != nil {
		return err
	}
	if l.ValidFrom.IsZero() {
		return errors.New("label needs a valid_from date")
	}
	var to any
	if !l.ValidTo.IsZero() {
		to = l.ValidTo.String()
	}
	var src any
	if l.SourceFileID != 0 {
		src = l.SourceFileID
	}
	_, err = db.ExecContext(ctx, `INSERT INTO security_identifiers
		(security_id, kind, value, valid_from, valid_to, source_file_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		int64(l.Security), string(l.Kind), v, l.ValidFrom.String(), to, src, now.Unix())
	if err != nil && strings.Contains(err.Error(), "identifier_overlap") {
		return fmt.Errorf("%s %s from %s: %w", l.Kind, v, l.ValidFrom, ErrOverlap)
	}
	return err
}

// CloseLabel ends the currently open label of this kind for a security, e.g. on the
// day a symbol is renamed. The old label stays in history with valid_to = on.
func CloseLabel(ctx context.Context, db DB, sec ID, kind Kind, on pit.Date) error {
	res, err := db.ExecContext(ctx, `UPDATE security_identifiers SET valid_to = ?
		WHERE security_id = ? AND kind = ? AND valid_to IS NULL AND valid_from < ?`,
		on.String(), int64(sec), string(kind), on.String())
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("security %d has no open %s label starting before %s", sec, kind, on)
	}
	return nil
}

// Resolve finds the security that carried a label on a given date. There is no way to
// resolve a label without a date: that is the point of this package.
func Resolve(ctx context.Context, db DB, kind Kind, value string, on pit.Date) (ID, error) {
	v, err := Normalize(kind, value)
	if err != nil {
		return 0, err
	}
	rows, err := db.QueryContext(ctx, `SELECT security_id FROM security_identifiers
		WHERE kind = ? AND value = ? AND valid_from <= ? AND (valid_to IS NULL OR valid_to > ?)`,
		string(kind), v, on.String(), on.String())
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []ID
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, ID(id))
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	switch len(ids) {
	case 0:
		return 0, fmt.Errorf("%s %s on %s: %w", kind, v, on, ErrNotFound)
	case 1:
		return ids[0], nil
	default:
		// The overlap trigger makes this impossible; if it happens the database is corrupt.
		return 0, fmt.Errorf("%s %s on %s matches %d securities: overlap rule broken", kind, v, on, len(ids))
	}
}

// Current returns the label of this kind a security carries on a date, if any.
func Current(ctx context.Context, db DB, sec ID, kind Kind, on pit.Date) (string, bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT value FROM security_identifiers
		WHERE security_id = ? AND kind = ? AND valid_from <= ? AND (valid_to IS NULL OR valid_to > ?)`,
		int64(sec), string(kind), on.String(), on.String())
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	var vals []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return "", false, err
		}
		vals = append(vals, v)
	}
	if err := rows.Err(); err != nil {
		return "", false, err
	}
	switch len(vals) {
	case 0:
		return "", false, nil
	case 1:
		return vals[0], true, nil
	}
	return "", false, fmt.Errorf("security %d has %d %s labels on %s: overlap rule broken", sec, len(vals), kind, on)
}

// SecurityKind is what kind of instrument a security is, read from its ISIN.
type SecurityKind string

const (
	Equity      SecurityKind = "equity"      // INE…01…: company shares
	Rights      SecurityKind = "rights"      // INE…20…: rights entitlements, traded briefly in series EQ
	Fund        SecurityKind = "fund"        // INF…: ETFs and mutual-fund units (they trade in series EQ too)
	PartlyPaid  SecurityKind = "partly_paid" // IN9…: partly paid-up shares
	OtherKind   SecurityKind = "other"
	UnknownKind SecurityKind = "unknown" // no ISIN seen yet (legacy files before ~2011)
)

// KindFromISIN classifies an Indian ISIN. Characters 3 and 8–9 matter: INE467B01029 is
// issuer type E (a company), issuer 467B, security type 01 (equity shares), serial 02.
// In real files (27 Nov 2026 survey) every share in series EQ/BE/BZ had type 01; type 20
// appeared only on rights entitlements.
func KindFromISIN(isin string) SecurityKind {
	switch {
	case strings.HasPrefix(isin, "INE") && len(isin) == 12 && isin[7:9] == "01":
		return Equity
	case strings.HasPrefix(isin, "INE") && len(isin) == 12 && isin[7:9] == "20":
		return Rights
	case strings.HasPrefix(isin, "INF"):
		return Fund
	case strings.HasPrefix(isin, "IN9"):
		return PartlyPaid
	case isin == "":
		return UnknownKind
	}
	return OtherKind
}

// Issuer returns the issuer part of an Indian ISIN: country (IN), issuer type (E, F, 9)
// and the 4-character issuer code, e.g. "INE467B" for TCS. A company keeps its issuer
// code when a split gives its shares a new ISIN (INE467B01029 → INE467B01037), so the
// same issuer under the same symbol means the same company.
func Issuer(isin string) string {
	if len(isin) < 7 {
		return isin
	}
	return isin[:7]
}

// SetKind records what a security is.
func SetKind(ctx context.Context, db DB, sec ID, k SecurityKind) error {
	_, err := db.ExecContext(ctx, `UPDATE securities SET kind = ? WHERE security_id = ?`, string(k), int64(sec))
	return err
}

// ValidateISIN checks the shape and the check digit of an ISIN, e.g. INE467B01029 (TCS).
// The 12th character is a Luhn check digit over the first 11 with letters expanded to
// numbers (A=10 … Z=35), so a single mistyped character is caught.
func ValidateISIN(s string) error {
	if len(s) != 12 {
		return fmt.Errorf("ISIN %q: want 12 characters", s)
	}
	for i := 0; i < 2; i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return fmt.Errorf("ISIN %q: must start with a 2-letter country code", s)
		}
	}
	var digits []int
	for i := 0; i < 11; i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			digits = append(digits, int(c-'0'))
		case c >= 'A' && c <= 'Z':
			n := int(c-'A') + 10
			digits = append(digits, n/10, n%10)
		default:
			return fmt.Errorf("ISIN %q: invalid character %q", s, c)
		}
	}
	if s[11] < '0' || s[11] > '9' {
		return fmt.Errorf("ISIN %q: check digit must be a digit", s)
	}
	// Luhn: double every second digit counting from the rightmost one.
	sum := 0
	for i := len(digits) - 1; i >= 0; i-- {
		d := digits[i]
		if (len(digits)-1-i)%2 == 0 {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	if want := (10 - sum%10) % 10; int(s[11]-'0') != want {
		return fmt.Errorf("ISIN %q: check digit %c is wrong (want %d) — mistyped?", s, s[11], want)
	}
	return nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
