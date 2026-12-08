package coop

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestDueDates(t *testing.T) {
	cal := FiscalYearEnding(2025, 12)
	capr := Obligation{ID: "capr", Title: "CAPR", Kind: Annual, OffsetDays: 120}
	// 120 days after 31 December 2025 is 30 April 2026.
	if got := DueDate(capr, cal).String(); got != "2026-04-30" {
		t.Errorf("CAPR due %s", got)
	}
	// In a leap year it is 29 April.
	if got := DueDate(capr, FiscalYearEnding(2023, 12)).String(); got != "2024-04-29" {
		t.Errorf("CAPR due after a leap February: %s", got)
	}
	// A June fiscal year.
	if got := DueDate(capr, FiscalYearEnding(2025, 6)).String(); got != "2025-10-28" {
		t.Errorf("June FY CAPR due %s", got)
	}
	coc := Obligation{ID: "coc", Title: "COC", Kind: Dated, DueOn: d("2026-06-30")}
	if got := DueDate(coc, cal).String(); got != "2026-06-30" {
		t.Errorf("dated obligation due %s", got)
	}
}

func TestStatusBoundaries(t *testing.T) {
	due := d("2026-04-30")
	tiers := DefaultTiers()
	cases := []struct {
		asOf   string
		status Status
		left   int
		tier   int
	}{
		{"2026-02-28", StatusUpcoming, 61, 0},
		{"2026-03-01", StatusDueSoon, 60, 60},
		{"2026-03-31", StatusDueSoon, 30, 30},
		{"2026-04-22", StatusDueSoon, 8, 30},
		{"2026-04-23", StatusUrgent, 7, 7},
		{"2026-04-30", StatusUrgent, 0, 7}, // the due date itself is not yet late
		{"2026-05-01", StatusOverdue, -1, 0},
	}
	for _, c := range cases {
		status, left, tier := rowStatus(due, false, d(c.asOf), tiers)
		if status != c.status || left != c.left || tier != c.tier {
			t.Errorf("as of %s: %s %d %d, want %s %d %d", c.asOf, status, left, tier, c.status, c.left, c.tier)
		}
	}
	if s, _, _ := rowStatus(due, true, d("2026-05-09"), tiers); s != StatusFiled {
		t.Errorf("filed late still shows %s", s)
	}
	if s, _, _ := rowStatus(Date{}, false, d("2026-05-09"), tiers); s != StatusNoDate {
		t.Errorf("no date shows %s", s)
	}
}

func TestCalendarForAYear(t *testing.T) {
	r := New()
	if len(r.Obligations) != len(DefaultObligations()) {
		t.Fatal("new register has no starting calendar")
	}
	if err := r.SetFiling(Filing{ObligationID: "audited-fs", FiscalYear: 2025, FiledOn: d("2026-04-10"), Ref: "CDA-RX-112"}); err != nil {
		t.Fatal(err)
	}
	if err := r.SetFiling(Filing{ObligationID: "nope", FiscalYear: 2025, FiledOn: d("2026-04-10")}); err == nil {
		t.Error("filing for an unknown obligation accepted")
	}
	if err := r.SetFiling(Filing{ObligationID: "capr", FiscalYear: 2025}); err == nil {
		t.Error("filing without a date accepted")
	}

	asOf := d("2026-04-25")
	rows := Calendar(r.Obligations, r.Filings, r.FiscalYear(2025), asOf, r.Tiers)
	c := Count(rows)
	// GA (31 Mar) overdue; four CDA reports urgent; payout due-soon (30 May);
	// two certificates have no date yet; audited statements filed.
	if c.Overdue != 1 || c.Urgent != 4 || c.DueSoon != 1 || c.NoDate != 2 || c.Filed != 1 {
		t.Errorf("counts = %+v", c)
	}
	if rows[0].Obligation.ID != "general-assembly" || rows[len(rows)-1].Status != StatusFiled {
		t.Errorf("not worst first: first %s, last %s", rows[0].Obligation.ID, rows[len(rows)-1].Status)
	}
	if rows[len(rows)-1].Filing.Ref != "CDA-RX-112" {
		t.Error("filing reference lost")
	}

	// Re-filing replaces; clearing reopens.
	_ = r.SetFiling(Filing{ObligationID: "audited-fs", FiscalYear: 2025, FiledOn: d("2026-04-11")})
	if len(r.Filings) != 1 {
		t.Errorf("filings = %d", len(r.Filings))
	}
	if !r.ClearFiling("audited-fs", 2025) || r.ClearFiling("audited-fs", 2025) {
		t.Error("ClearFiling")
	}
	// A filing for one year does not mark the next year.
	_ = r.SetFiling(Filing{ObligationID: "capr", FiscalYear: 2024, FiledOn: d("2025-04-01")})
	for _, row := range Calendar(r.Obligations, r.Filings, r.FiscalYear(2025), asOf, r.Tiers) {
		if row.Obligation.ID == "capr" && row.Status == StatusFiled {
			t.Error("last year's filing marked this year as filed")
		}
	}
}

func TestCurrentFiscalYear(t *testing.T) {
	r := New()
	if got := r.CurrentFiscalYear(d("2026-04-25")); got != 2025 {
		t.Errorf("calendar year coop in April 2026 reports on %d", got)
	}
	if got := r.CurrentFiscalYear(d("2025-12-31")); got != 2025 {
		t.Errorf("on the last day of the year: %d", got)
	}
	r.Coop.FYEndMonth = 6
	if got := r.CurrentFiscalYear(d("2026-04-25")); got != 2025 {
		t.Errorf("June coop in April 2026: %d", got)
	}
	if got := r.CurrentFiscalYear(d("2026-07-01")); got != 2026 {
		t.Errorf("June coop in July 2026: %d", got)
	}
}

func TestObligations(t *testing.T) {
	r := New()
	if _, err := r.PutObligation(Obligation{ID: "Bad ID", Title: "x", Kind: Annual}); err == nil {
		t.Error("bad id accepted")
	}
	if _, err := r.PutObligation(Obligation{ID: "x", Title: "", Kind: Annual}); err == nil {
		t.Error("untitled accepted")
	}
	if _, err := r.PutObligation(Obligation{ID: "x", Title: "x", Kind: Annual, OffsetDays: 400}); err == nil {
		t.Error("400 days accepted")
	}
	if _, err := r.PutObligation(Obligation{ID: "x", Title: "x", Kind: "weekly"}); err == nil {
		t.Error("bad kind accepted")
	}
	if _, err := r.PutObligation(Obligation{ID: "lgu-permit", Title: "Mayor's permit", Kind: Dated, DueOn: d("2027-01-20")}); err != nil {
		t.Fatal(err)
	}
	_ = r.SetFiling(Filing{ObligationID: "lgu-permit", FiscalYear: 2026, FiledOn: d("2027-01-05")})
	if err := r.RemoveObligation("lgu-permit"); err != nil {
		t.Fatal(err)
	}
	if len(r.Filings) != 0 {
		t.Error("removing an obligation left its filings behind")
	}
	if err := r.RemoveObligation("lgu-permit"); err == nil {
		t.Error("removed twice")
	}
}

func TestTiers(t *testing.T) {
	if got := (Tiers{7, 60, 30, 7}).Normalise(); len(got) != 3 || got[0] != 60 || got[2] != 7 {
		t.Errorf("Normalise = %v", got)
	}
	for _, bad := range []Tiers{{}, {0}, {400}, {1, 2, 3, 4, 5, 6}} {
		if bad.Validate() == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestICS(t *testing.T) {
	r := New()
	r.Coop.Name = "Sample, Farmers; MPC"
	_ = r.SetFiling(Filing{ObligationID: "capr", FiscalYear: 2025, FiledOn: d("2026-04-01")})
	rows := Calendar(r.Obligations, r.Filings, r.FiscalYear(2025), d("2026-01-15"), r.Tiers)
	var buf bytes.Buffer
	stamp := time.Date(2026, 1, 15, 8, 0, 0, 0, time.UTC)
	if err := WriteICS(&buf, r.Coop.Name, rows, r.Tiers, stamp); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	// Filed and undated rows are left out: 9 obligations − 1 filed − 2 undated.
	if n := strings.Count(out, "BEGIN:VEVENT"); n != 6 {
		t.Errorf("events = %d", n)
	}
	if n := strings.Count(out, "BEGIN:VALARM"); n != 18 {
		t.Errorf("alarms = %d", n)
	}
	for _, want := range []string{
		"DTSTART;VALUE=DATE:20260430", "DTEND;VALUE=DATE:20260501", "TRIGGER:-P60D", "TRIGGER:-P7D",
		"UID:audited-fs-fy2025@cda-coop-compliance-surplus-ledger", "Sample\\, Farmers\\; MPC", "DTSTAMP:20260115T080000Z",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("ICS missing %q", want)
		}
	}
	if strings.Contains(out, "UID:capr-") {
		t.Error("filed obligation still exported")
	}
	for _, line := range strings.Split(out, "\r\n") {
		if len(line) > 75 {
			t.Errorf("unfolded line of %d octets: %q", len(line), line)
		}
	}
}

func TestFoldNeverSplitsARune(t *testing.T) {
	long := "SUMMARY:" + strings.Repeat("₱", 60)
	for _, part := range strings.Split(foldICS(long), "\r\n ") {
		if !strings.HasPrefix(part, "SUMMARY") && !strings.HasPrefix(part, "₱") {
			t.Fatalf("fold split a rune: %q", part)
		}
	}
	if got := escapeICS("a\\b;c,d\ne"); got != `a\\b\;c\,d\ne` {
		t.Errorf("escape = %q", got)
	}
}
