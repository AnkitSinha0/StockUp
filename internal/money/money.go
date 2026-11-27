// Package money is exact rupee arithmetic for the paper ledger: cash, costs and tax.
//
// The boundary: analytics (returns, ratios, scores) use float64, because nothing there
// has to balance. Anything that must reconcile to the paisa (cash balance, brokerage,
// STT, tax owed) is Paise, an int64 count of paise (₹1 = 100 paise).
//
// There is deliberately no function that turns a float64 into Paise. A float rupee
// value like 0.1 + 0.2 is 0.30000000000000004; if one ever reached the cash balance the
// ledger would stop matching the broker contract note, and the error would grow with
// every trade. Money enters only as text (ParseRupees) or as an exact integer.
package money

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// Paise is an exact amount of Indian money, in paise.
type Paise int64

// ErrOverflow means an amount doesn't fit in int64 paise (about ₹92 lakh crore crore).
var ErrOverflow = errors.New("amount out of range")

// ParseRupees reads text like "1234.5", "1,23,456.78", "-12.05" or "₹500".
// More than 2 decimal places is an error, not a rounding: paise are the smallest unit.
func ParseRupees(s string) (Paise, error) {
	t := strings.TrimSpace(s)
	t = strings.TrimPrefix(t, "₹")
	t = strings.ReplaceAll(t, ",", "")
	neg := false
	if strings.HasPrefix(t, "-") {
		neg, t = true, t[1:]
	}
	if t == "" {
		return 0, fmt.Errorf("rupees %q: empty", s)
	}
	whole, frac, hasDot := strings.Cut(t, ".")
	if hasDot && (len(frac) == 0 || len(frac) > 2) {
		return 0, fmt.Errorf("rupees %q: want at most 2 decimal places", s)
	}
	if whole == "" {
		whole = "0"
	}
	var r int64
	for _, c := range whole {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("rupees %q: invalid character %q", s, c)
		}
		if r > (math.MaxInt64-9)/10 {
			return 0, fmt.Errorf("rupees %q: %w", s, ErrOverflow)
		}
		r = r*10 + int64(c-'0')
	}
	if r > math.MaxInt64/100-1 {
		return 0, fmt.Errorf("rupees %q: %w", s, ErrOverflow)
	}
	p := r * 100
	for len(frac) < 2 {
		frac += "0"
	}
	for i, c := range frac {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("rupees %q: invalid character %q", s, c)
		}
		if i == 0 {
			p += int64(c-'0') * 10
		} else {
			p += int64(c - '0')
		}
	}
	if neg {
		p = -p
	}
	return Paise(p), nil
}

// Rupees builds an exact amount from whole rupees and paise, e.g. Rupees(1500, 25) is
// ₹1,500.25. For negative amounts make rupees negative and paise non-negative.
func Rupees(rupees int64, paise int64) Paise {
	if paise < 0 || paise > 99 {
		panic(fmt.Sprintf("money.Rupees: paise %d out of 0..99", paise))
	}
	if rupees < 0 {
		return Paise(rupees*100 - paise)
	}
	return Paise(rupees*100 + paise)
}

// Add returns a+b, or an error on overflow.
func Add(a, b Paise) (Paise, error) {
	s := a + b
	if (b > 0 && s < a) || (b < 0 && s > a) {
		return 0, ErrOverflow
	}
	return s, nil
}

// String formats with Indian digit grouping: ₹12,34,567.89 (lakh and crore commas: the
// last 3 digits, then groups of 2).
func (p Paise) String() string {
	neg := p < 0
	u := uint64(p)
	if neg {
		u = uint64(-p) // math.MinInt64 negates to itself; uint64 conversion still prints right
	}
	rupees, paise := u/100, u%100
	digits := fmt.Sprintf("%d", rupees)
	var b strings.Builder
	if len(digits) > 3 {
		head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
		first := len(head) % 2
		if first > 0 {
			b.WriteString(head[:first])
		}
		for i := first; i < len(head); i += 2 {
			if b.Len() > 0 {
				b.WriteByte(',')
			}
			b.WriteString(head[i : i+2])
		}
		b.WriteByte(',')
		b.WriteString(tail)
	} else {
		b.WriteString(digits)
	}
	sign := ""
	if neg {
		sign = "-"
	}
	return fmt.Sprintf("%s₹%s.%02d", sign, b.String(), paise)
}

// Float returns the amount in rupees as float64, for analytics only (one-way door).
func (p Paise) Float() float64 { return float64(p) / 100 }
