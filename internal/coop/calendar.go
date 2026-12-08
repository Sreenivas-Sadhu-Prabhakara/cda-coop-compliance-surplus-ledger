package coop

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// ObligationKind says how an obligation's due date is worked out.
type ObligationKind string

const (
	// Annual obligations fall due a number of days after each fiscal year end.
	Annual ObligationKind = "annual"
	// Dated obligations fall due on one date the cooperative types in, such
	// as the expiry printed on a certificate.
	Dated ObligationKind = "dated"
)

// Obligation is one thing the cooperative must file, hold or do.
type Obligation struct {
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	Authority  string         `json:"authority"`
	Kind       ObligationKind `json:"kind"`
	OffsetDays int            `json:"offsetDays"` // Annual: days after fiscal year end
	DueOn      Date           `json:"dueOn"`      // Dated: the due date
	Basis      string         `json:"basis"`      // where the requirement comes from
	Checked    bool           `json:"checked"`    // false = "check current rules" shown
	Note       string         `json:"note"`
}

// Filing records that an obligation was met for a fiscal year.
type Filing struct {
	ObligationID string `json:"obligationId"`
	FiscalYear   int    `json:"fiscalYear"`
	FiledOn      Date   `json:"filedOn"`
	Ref          string `json:"ref"`
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)

// Validate checks one obligation.
func (o Obligation) Validate() error {
	if !idPattern.MatchString(o.ID) {
		return fmt.Errorf("%q is not a usable id: lower-case letters, digits and hyphens, up to 48", o.ID)
	}
	if strings.TrimSpace(o.Title) == "" {
		return errors.New("an obligation needs a title")
	}
	switch o.Kind {
	case Annual:
		if o.OffsetDays < 0 || o.OffsetDays > 366 {
			return fmt.Errorf("%s: days after year end must be between 0 and 366", o.Title)
		}
	case Dated:
	default:
		return fmt.Errorf("%s: kind must be annual or dated", o.Title)
	}
	return nil
}

// Tiers are the reminder points, in days before a due date, largest first.
type Tiers []int

// DefaultTiers are this tool's own convention: early enough to book an
// auditor, the last comfortable moment, and an emergency.
func DefaultTiers() Tiers { return Tiers{60, 30, 7} }

// Normalise sorts largest first and drops duplicates.
func (t Tiers) Normalise() Tiers {
	seen := map[int]bool{}
	out := Tiers{}
	for _, d := range t {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(out)))
	return out
}

// Validate refuses tiers that cannot be reminders.
func (t Tiers) Validate() error {
	if len(t) == 0 || len(t) > 5 {
		return errors.New("give between one and five reminder points")
	}
	for _, d := range t {
		if d < 1 || d > 365 {
			return fmt.Errorf("%d days is not a usable reminder: use 1 to 365", d)
		}
	}
	return nil
}

// Status is a calendar row's traffic light.
type Status string

const (
	StatusFiled    Status = "filed"
	StatusOverdue  Status = "overdue"
	StatusUrgent   Status = "urgent"   // inside the last reminder
	StatusDueSoon  Status = "due-soon" // inside an earlier reminder
	StatusUpcoming Status = "upcoming"
	StatusNoDate   Status = "no-date"
)

// CalendarRow is one obligation for one fiscal year.
type CalendarRow struct {
	Obligation Obligation `json:"obligation"`
	FiscalYear int        `json:"fiscalYear"`
	DueOn      Date       `json:"dueOn"`
	DaysLeft   int        `json:"daysLeft"`
	Status     Status     `json:"status"`
	Tier       int        `json:"tier"` // the reminder point currently passed, 0 if none
	Filing     *Filing    `json:"filing,omitempty"`
}

// DueDate is when an obligation falls due for a fiscal year.
func DueDate(o Obligation, fy FiscalYear) Date {
	if o.Kind == Dated {
		return o.DueOn
	}
	return fy.End.AddDays(o.OffsetDays)
}

// rowStatus classifies a due date. An obligation is met on its due date, so
// the due date itself is not yet overdue.
func rowStatus(due Date, filed bool, asOf Date, tiers Tiers) (Status, int, int) {
	if filed {
		return StatusFiled, 0, 0
	}
	if due.Zero() {
		return StatusNoDate, 0, 0
	}
	left := asOf.DaysUntil(due)
	if left < 0 {
		return StatusOverdue, left, 0
	}
	tiers = tiers.Normalise()
	passed := 0
	for _, t := range tiers {
		if left <= t {
			passed = t
		}
	}
	switch {
	case passed == 0:
		return StatusUpcoming, left, 0
	case passed == tiers[len(tiers)-1]:
		return StatusUrgent, left, passed
	default:
		return StatusDueSoon, left, passed
	}
}

// Calendar lays every obligation out for one fiscal year, worst first.
func Calendar(obligations []Obligation, filings []Filing, fy FiscalYear, asOf Date, tiers Tiers) []CalendarRow {
	rows := make([]CalendarRow, 0, len(obligations))
	for _, o := range obligations {
		row := CalendarRow{Obligation: o, FiscalYear: fy.Label, DueOn: DueDate(o, fy)}
		if f, ok := findFiling(filings, o.ID, fy.Label); ok {
			copied := f
			row.Filing = &copied
		}
		row.Status, row.DaysLeft, row.Tier = rowStatus(row.DueOn, row.Filing != nil, asOf, tiers)
		rows = append(rows, row)
	}
	rank := map[Status]int{StatusOverdue: 0, StatusUrgent: 1, StatusDueSoon: 2, StatusNoDate: 3, StatusUpcoming: 4, StatusFiled: 5}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if rank[a.Status] != rank[b.Status] {
			return rank[a.Status] < rank[b.Status]
		}
		if a.DueOn != b.DueOn {
			if a.DueOn.Zero() || b.DueOn.Zero() {
				return !a.DueOn.Zero()
			}
			return a.DueOn.Before(b.DueOn)
		}
		return a.Obligation.Title < b.Obligation.Title
	})
	return rows
}

func findFiling(filings []Filing, id string, fy int) (Filing, bool) {
	for _, f := range filings {
		if f.ObligationID == id && f.FiscalYear == fy {
			return f, true
		}
	}
	return Filing{}, false
}

// Counts summarises a calendar for the strip above it.
type Counts struct {
	Overdue  int `json:"overdue"`
	Urgent   int `json:"urgent"`
	DueSoon  int `json:"dueSoon"`
	Upcoming int `json:"upcoming"`
	Filed    int `json:"filed"`
	NoDate   int `json:"noDate"`
}

// Count tallies rows by status.
func Count(rows []CalendarRow) Counts {
	var c Counts
	for _, r := range rows {
		switch r.Status {
		case StatusOverdue:
			c.Overdue++
		case StatusUrgent:
			c.Urgent++
		case StatusDueSoon:
			c.DueSoon++
		case StatusUpcoming:
			c.Upcoming++
		case StatusFiled:
			c.Filed++
		case StatusNoDate:
			c.NoDate++
		}
	}
	return c
}

// DefaultObligations is the starting calendar for a primary cooperative with
// the CDA. Only what RA 9520 itself says is marked Checked; every other
// period is the tool's convention or a slot for a date the cooperative types
// in, and is shown with "check current rules". The CDA changes its reporting
// forms and portals by memorandum circular, so every row is editable.
func DefaultObligations() []Obligation {
	const cda = "Cooperative Development Authority (CDA) extension office"
	const annual = "RA 9520, annual reports to the CDA within 120 days of the end of each calendar year"
	return []Obligation{
		{ID: "general-assembly", Title: "Regular general assembly meeting", Authority: "The cooperative (board of directors calls it)", Kind: Annual, OffsetDays: 90,
			Basis: "Date fixed in your by-laws; 90 days after year end is a placeholder", Note: "The assembly approves the audited statements and the allocation of net surplus."},
		{ID: "capr", Title: "Cooperative Annual Progress Report (CAPR)", Authority: cda, Kind: Annual, OffsetDays: 120, Basis: annual, Checked: true},
		{ID: "audited-fs", Title: "Audited financial statements", Authority: cda, Kind: Annual, OffsetDays: 120, Basis: annual, Checked: true,
			Note: "Audited by a CDA-accredited external auditor."},
		{ID: "social-audit", Title: "Social audit report", Authority: cda, Kind: Annual, OffsetDays: 120, Basis: annual, Checked: true,
			Note: "Prepared by a CDA-accredited social auditor."},
		{ID: "performance-audit", Title: "Performance audit report", Authority: cda, Kind: Annual, OffsetDays: 120, Basis: annual, Checked: true},
		{ID: "officers-list", Title: "List of officers and trainings undertaken", Authority: cda, Kind: Annual, OffsetDays: 120, Basis: annual, Checked: true},
		{ID: "surplus-payout", Title: "Pay out interest on share capital and patronage refunds", Authority: "The cooperative (treasurer)", Kind: Annual, OffsetDays: 150,
			Basis: "As the general assembly resolves; 150 days after year end is a placeholder"},
		{ID: "cda-coc", Title: "CDA Certificate of Compliance", Authority: cda, Kind: Dated,
			Basis: "Type in the validity date on your own certificate", Note: "Issued once the annual reports are accepted."},
		{ID: "bir-cte", Title: "BIR Certificate of Tax Exemption", Authority: "Bureau of Internal Revenue", Kind: Dated,
			Basis: "Type in the expiry date printed on your certificate"},
	}
}
