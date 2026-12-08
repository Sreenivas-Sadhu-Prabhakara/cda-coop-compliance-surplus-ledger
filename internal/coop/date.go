package coop

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no time and no zone. A due date is a day in the
// cooperative's own calendar, not an instant, so it is kept as one: comparing
// two Dates can never be thrown off by a timezone or a daylight-saving rule.
// The zero Date means "not recorded".
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// NewDate builds a Date, normalising overflow the way time.Date does
// (31 April becomes 1 May).
func NewDate(year int, month time.Month, day int) Date {
	return FromTime(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
}

// FromTime takes the calendar day of t in t's own location.
func FromTime(t time.Time) Date {
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

// Today is the local calendar day on the machine running the tool.
func Today() Date { return FromTime(time.Now()) }

// ParseDate reads YYYY-MM-DD. An empty string is the zero Date.
func ParseDate(raw string) (Date, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Date{}, nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date in the form YYYY-MM-DD", raw)
	}
	return FromTime(t), nil
}

// Zero reports whether the date was never recorded.
func (d Date) Zero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

func (d Date) time() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

// String is YYYY-MM-DD, or "" for the zero Date.
func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return d.time().Format("2006-01-02")
}

// Compact is YYYYMMDD, the form an iCalendar all-day date takes.
func (d Date) Compact() string { return d.time().Format("20060102") }

// AddDays moves the date by n calendar days.
func (d Date) AddDays(n int) Date { return FromTime(d.time().AddDate(0, 0, n)) }

// DaysUntil is the number of calendar days from d to other; negative if other
// is earlier.
func (d Date) DaysUntil(other Date) int {
	return int(other.time().Sub(d.time()).Hours() / 24)
}

// Before reports whether d is strictly earlier than other.
func (d Date) Before(other Date) bool { return d.time().Before(other.time()) }

// After reports whether d is strictly later than other.
func (d Date) After(other Date) bool { return d.time().After(other.time()) }

// EndOfMonth is the last day of the given month.
func EndOfMonth(year int, month time.Month) Date {
	return NewDate(year, month+1, 0)
}

// MarshalJSON writes "YYYY-MM-DD", or "" for the zero Date.
func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON reads "YYYY-MM-DD" or "".
func (d *Date) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("a date must be a string in the form YYYY-MM-DD")
	}
	parsed, err := ParseDate(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}
