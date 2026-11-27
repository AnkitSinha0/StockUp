package pit

import (
	"testing"
	"time"
)

const open = 9*60 + 15 // 09:15 IST

func TestNSETimeIsIndiaTime(t *testing.T) {
	got, err := ParseNSETime("27-Nov-2026 18:42:10")
	if err != nil {
		t.Fatal(err)
	}
	// 18:42:10 IST is 13:12:10 UTC.
	want := time.Date(2026, 11, 27, 13, 12, 10, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("got %v, want %v (parsed as UTC instead of IST?)", got.UTC(), want)
	}
	// Round trip through the database representation.
	if back := FromUnix(ToUnix(got)); !back.Equal(got) {
		t.Fatalf("unix round trip: %v != %v", back, got)
	}
	if s := FormatIST(got); s != "2026-11-27 18:42:10 IST" {
		t.Fatalf("FormatIST = %s", s)
	}
}

// The Phase 0 question 1 case: a result broadcast on the evening of 27 Nov may be used at
// the 28 Nov open; one broadcast at 10:00 on 28 Nov may not be used at that open.
func TestVisibleAtMarketOpen(t *testing.T) {
	rebalance := MustDate("2026-11-28").At(open)

	evening, _ := ParseNSETime("27-Nov-2026 18:42:10")
	if !Visible(evening, rebalance) {
		t.Error("evening-before result should be visible at next open")
	}
	morning, _ := ParseNSETime("28-Nov-2026 10:00:00")
	if Visible(morning, rebalance) {
		t.Error("result published after the open must not be visible at the open")
	}
	exact, _ := ParseNSETime("28-Nov-2026 09:15:00")
	if !Visible(exact, rebalance) {
		t.Error("published exactly at the open counts as public at the open")
	}
}

func TestEstimateIsTheDeadlineAndNeverEarlier(t *testing.T) {
	dl := Deadlines{QuarterlyDays: 45, AnnualDays: 60}

	q, err := EstimateAvailable(MustDate("2026-09-30"), Quarterly, dl)
	if err != nil {
		t.Fatal(err)
	}
	if !q.Estimated {
		t.Error("estimate must be flagged")
	}
	// 30 Sep + 45 days = 14 Nov, last second India time.
	if s := FormatIST(q.At); s != "2026-11-14 23:59:59 IST" {
		t.Errorf("quarterly estimate = %s", s)
	}
	if Visible(q.At, MustDate("2026-11-14").At(open)) {
		t.Error("estimated filing must not be visible on the deadline-day open")
	}
	if !Visible(q.At, MustDate("2026-11-15").At(open)) {
		t.Error("estimated filing must be visible the day after the deadline")
	}

	a, _ := EstimateAvailable(MustDate("2026-03-31"), Annual, dl)
	if s := FormatIST(a.At); s != "2026-05-30 23:59:59 IST" {
		t.Errorf("annual estimate = %s", s)
	}
}

func TestUnknownTimeMustBeExplicit(t *testing.T) {
	if _, err := Known(time.Time{}); err != ErrNoTime {
		t.Fatalf("zero time accepted: err = %v", err)
	}
	if _, err := EstimateAvailable(MustDate("2026-03-31"), PeriodKind(9), Deadlines{45, 60}); err == nil {
		t.Fatal("unknown period kind accepted")
	}
}

func TestDates(t *testing.T) {
	if _, err := NewDate(2026, time.February, 31); err == nil {
		t.Error("31 Feb accepted")
	}
	if _, err := ParseDate("2026-13-01"); err == nil {
		t.Error("month 13 accepted")
	}
	// 20:00 UTC on 27 Nov is 01:30 on 28 Nov in India.
	if d := DateOf(time.Date(2026, 11, 27, 20, 0, 0, 0, time.UTC)); d.String() != "2026-11-28" {
		t.Errorf("DateOf = %s, want India-time day 2026-11-28", d)
	}
}
