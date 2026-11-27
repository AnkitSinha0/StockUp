package money

import (
	"errors"
	"math"
	"testing"
)

func TestParseRupees(t *testing.T) {
	good := map[string]Paise{
		"1234.5":      123450,
		"1,23,456.78": 12345678,
		"-12.05":      -1205,
		"₹500":        50000,
		".5":          50,
		"0":           0,
	}
	for in, want := range good {
		got, err := ParseRupees(in)
		if err != nil || got != want {
			t.Errorf("ParseRupees(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "1.234", "12.", "1e3", "abc", "1.2x", "-", "99999999999999999999"} {
		if _, err := ParseRupees(in); err == nil {
			t.Errorf("ParseRupees(%q) accepted", in)
		}
	}
}

// The reason Paise exists: ten trades of ₹0.10 must sum to exactly ₹1.00.
func TestNoFloatDrift(t *testing.T) {
	var f float64
	var p Paise
	tenPaise, _ := ParseRupees("0.10")
	for i := 0; i < 10; i++ {
		f += 0.1
		p += tenPaise
	}
	if f == 1.0 {
		t.Log("float happened to be exact; drift shows on other values")
	}
	if p != Rupees(1, 0) {
		t.Fatalf("paise sum = %v, want ₹1.00", p)
	}
}

func TestIndianGrouping(t *testing.T) {
	cases := map[Paise]string{
		0:             "₹0.00",
		5:             "₹0.05",
		99999:         "₹999.99",
		100000:        "₹1,000.00",
		12345678:      "₹1,23,456.78",
		1234567890:    "₹1,23,45,678.90",
		-12345678:     "-₹1,23,456.78",
		Rupees(-5, 5): "-₹5.05",
	}
	for p, want := range cases {
		if got := p.String(); got != want {
			t.Errorf("%d.String() = %s, want %s", int64(p), got, want)
		}
	}
}

func TestAddOverflow(t *testing.T) {
	if _, err := Add(Paise(math.MaxInt64), 1); !errors.Is(err, ErrOverflow) {
		t.Fatalf("overflow not detected: %v", err)
	}
	if s, err := Add(Rupees(1, 50), Rupees(2, 75)); err != nil || s != Rupees(4, 25) {
		t.Fatalf("1.50 + 2.75 = %v, %v", s, err)
	}
}
