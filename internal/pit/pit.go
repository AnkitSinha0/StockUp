// Package pit is stockUp's time model ("point in time").
//
// Every fact has three times:
//   - period: what the fact describes, e.g. the quarter ending 2026-09-30 (a Date).
//   - available_at: when the public could first know it, e.g. the exchange broadcast
//     time (an instant).
//   - ingested_at: when stockUp saved it (an instant).
//
// A backtest "as of T" may only read facts with available_at <= T. Reading anything
// later is look-ahead bias: using news before it existed (Market/Lesson12-why-backtests-lie.md).
//
// Storage rule: an instant is stored as INTEGER Unix seconds in UTC; a Date as TEXT
// 'YYYY-MM-DD'. Integers compare correctly in SQL; text timestamps in mixed formats or
// zones do not.
package pit

import (
	"errors"
	"fmt"
	"time"
)

// IST is India Standard Time, UTC+05:30. India has no daylight saving, so a fixed zone
// is exact and does not depend on the OS time-zone database (often missing on Windows).
var IST = time.FixedZone("IST", 5*60*60+30*60)

// Date is a calendar day with no time and no zone, e.g. a quarter end or a trading day.
type Date struct{ t time.Time } // always midnight UTC internally; never exposed

// NewDate builds a Date and rejects impossible days (time.Date would silently normalise
// 31 Feb to 3 Mar).
func NewDate(y int, m time.Month, d int) (Date, error) {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	if t.Year() != y || t.Month() != m || t.Day() != d {
		return Date{}, fmt.Errorf("invalid date %04d-%02d-%02d", y, int(m), d)
	}
	return Date{t}, nil
}

// ParseDate reads 'YYYY-MM-DD'.
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Date{}, fmt.Errorf("date %q: want YYYY-MM-DD", s)
	}
	return Date{t}, nil
}

// MustDate is for tests and constants.
func MustDate(s string) Date {
	d, err := ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}

func (d Date) String() string        { return d.t.Format(time.DateOnly) }
func (d Date) IsZero() bool          { return d.t.IsZero() }
func (d Date) AddDays(n int) Date    { return Date{d.t.AddDate(0, 0, n)} }
func (d Date) Before(o Date) bool    { return d.t.Before(o.t) }
func (d Date) Equal(o Date) bool     { return d.t.Equal(o.t) }
func (d Date) Weekday() time.Weekday { return d.t.Weekday() }

// DaysSince returns the number of calendar days from o to d (negative if d is earlier).
func (d Date) DaysSince(o Date) int { return int(d.t.Sub(o.t).Hours() / 24) }

// At returns the instant at the given minute after midnight, India time, on this date.
func (d Date) At(minuteOfDay int) time.Time {
	return time.Date(d.t.Year(), d.t.Month(), d.t.Day(), 0, minuteOfDay, 0, 0, IST)
}

// DateOf returns the India-time calendar day an instant falls on. 23:00 UTC on 27 Nov
// is already 28 Nov in India.
func DateOf(t time.Time) Date {
	l := t.In(IST)
	return Date{time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)}
}

// nseLayout is the broadcast-time format on NSE pages, e.g. "27-Nov-2026 18:42:10".
// Phase 3 will add the other layouts NSE uses once seen in real files.
const nseLayout = "02-Jan-2006 15:04:05"

// ParseNSETime reads an NSE timestamp. NSE prints India time without saying so, so the
// zone must be supplied: time.Parse alone would assume UTC and put every fact 5.5 hours
// late, which is exactly the kind of error that hides as "a slightly better backtest".
func ParseNSETime(s string) (time.Time, error) {
	t, err := time.ParseInLocation(nseLayout, s, IST)
	if err != nil {
		return time.Time{}, fmt.Errorf("NSE time %q: want like 27-Nov-2026 18:42:10", s)
	}
	return t, nil
}

// ToUnix and FromUnix are the only conversions to and from the database.
func ToUnix(t time.Time) int64     { return t.Unix() }
func FromUnix(s int64) time.Time   { return time.Unix(s, 0).UTC() }
func FormatIST(t time.Time) string { return t.In(IST).Format("2006-01-02 15:04:05 IST") }

// PeriodKind says which legal deadline applies to a filing.
type PeriodKind int

const (
	Quarterly PeriodKind = iota + 1
	Annual
)

// Deadlines are the legal publication limits (config disclosure_deadlines).
type Deadlines struct{ QuarterlyDays, AnnualDays int }

// Available is when a fact became public, and whether that time is known or assumed.
type Available struct {
	At        time.Time
	Estimated bool // true: the real publish time is unknown and At is the worst case
}

// ErrNoTime is returned for a zero instant: "we don't know" must be said explicitly
// with EstimateAvailable, never by leaving the field empty.
var ErrNoTime = errors.New("available_at is zero: give a real publish time or an estimate")

// Known wraps a real publish time.
func Known(t time.Time) (Available, error) {
	if t.IsZero() {
		return Available{}, ErrNoTime
	}
	return Available{At: t}, nil
}

// EstimateAvailable is the conservative stand-in when a filing's publish time is
// unknown: the last second of the legal deadline day, India time. A backtest therefore
// never sees the number before the latest day it could legally have appeared. Being
// late only costs a little freshness; being early invents skill.
func EstimateAvailable(periodEnd Date, kind PeriodKind, dl Deadlines) (Available, error) {
	var days int
	switch kind {
	case Quarterly:
		days = dl.QuarterlyDays
	case Annual:
		days = dl.AnnualDays
	default:
		return Available{}, fmt.Errorf("unknown period kind %d", kind)
	}
	if days <= 0 {
		return Available{}, fmt.Errorf("deadline for kind %d is %d days", kind, days)
	}
	last := periodEnd.AddDays(days).At(24*60 - 1) // 23:59 IST
	return Available{At: last.Add(59 * time.Second), Estimated: true}, nil
}

// Visible is the single as-of rule: a fact may be used at asOf only if it was public at
// or before asOf.
func Visible(availableAt, asOf time.Time) bool { return !availableAt.After(asOf) }
