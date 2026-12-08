package coop

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// WriteICS writes the calendar rows that are still open as an iCalendar file
// (RFC 5545): one all-day event per due date, with an alarm at each reminder
// point. Imported into any phone or desktop calendar it gives reminders that
// fire without this tool running and without any account or server.
//
// Filed rows and rows with no date are left out: there is nothing to remind
// anybody of. stamp is the DTSTAMP every event carries; pass a fixed time in
// tests.
func WriteICS(w io.Writer, coopName string, rows []CalendarRow, tiers Tiers, stamp time.Time) error {
	var b strings.Builder
	line := func(s string) { b.WriteString(foldICS(s)); b.WriteString("\r\n") }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//Open MSME//CDA Coop Compliance & Surplus Ledger//EN")
	line("CALSCALE:GREGORIAN")
	line("X-WR-CALNAME:" + escapeICS("CDA compliance — "+coopName))
	for _, r := range rows {
		if r.Status == StatusFiled || r.DueOn.Zero() {
			continue
		}
		line("BEGIN:VEVENT")
		line(fmt.Sprintf("UID:%s-fy%d@cda-coop-compliance-surplus-ledger", r.Obligation.ID, r.FiscalYear))
		line("DTSTAMP:" + stamp.UTC().Format("20060102T150405Z"))
		line("DTSTART;VALUE=DATE:" + r.DueOn.Compact())
		line("DTEND;VALUE=DATE:" + r.DueOn.AddDays(1).Compact())
		line("SUMMARY:" + escapeICS(fmt.Sprintf("Due: %s (FY %d)", r.Obligation.Title, r.FiscalYear)))
		desc := r.Obligation.Authority
		if r.Obligation.Basis != "" {
			desc += "\n" + r.Obligation.Basis
		}
		if !r.Obligation.Checked {
			desc += "\nCheck current rules: this date is a placeholder or one you typed in."
		}
		line("DESCRIPTION:" + escapeICS(desc))
		for _, t := range tiers.Normalise() {
			line("BEGIN:VALARM")
			line("ACTION:DISPLAY")
			line(fmt.Sprintf("TRIGGER:-P%dD", t))
			line("DESCRIPTION:" + escapeICS(fmt.Sprintf("%s due in %d days", r.Obligation.Title, t)))
			line("END:VALARM")
		}
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	_, err := io.WriteString(w, b.String())
	return err
}

// escapeICS escapes TEXT values per RFC 5545 section 3.3.11.
func escapeICS(s string) string {
	r := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)
	return r.Replace(s)
}

// foldICS folds a content line at 75 octets, never inside a UTF-8 sequence.
func foldICS(s string) string {
	if len(s) <= 75 {
		return s
	}
	var b strings.Builder
	limit := 75
	for len(s) > limit {
		cut := limit
		for cut > 0 && s[cut]&0xC0 == 0x80 { // step back off a continuation byte
			cut--
		}
		b.WriteString(s[:cut])
		b.WriteString("\r\n ")
		s = s[cut:]
		limit = 74 // continuation lines start with a space
	}
	b.WriteString(s)
	return b.String()
}
