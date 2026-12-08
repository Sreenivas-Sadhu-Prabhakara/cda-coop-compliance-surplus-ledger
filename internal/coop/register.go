package coop

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Coop is the cooperative's own particulars.
type Coop struct {
	Name         string `json:"name"`
	CDARegNo     string `json:"cdaRegNo"`
	RegisteredOn Date   `json:"registeredOn"`
	FYEndMonth   int    `json:"fyEndMonth"` // 1–12; 12 = calendar year
}

// Year is one fiscal year's surplus figures and the general assembly's
// percentages for it.
type Year struct {
	FiscalYear         int                 `json:"fiscalYear"`
	NetSurplus         Centavos            `json:"netSurplus"`
	NonMemberPatronage Centavos            `json:"nonMemberPatronage"`
	Patronage          map[string]Centavos `json:"patronage"`
	Rules              AllocationRules     `json:"rules"`
}

// Register is everything the tool keeps, in one value that is saved as one
// JSON file.
type Register struct {
	Coop        Coop          `json:"coop"`
	Tiers       Tiers         `json:"tiers"`
	Limits      CapitalLimits `json:"limits"`
	Obligations []Obligation  `json:"obligations"`
	Filings     []Filing      `json:"filings"`
	Members     []Member      `json:"members"`
	Ledger      []ShareTxn    `json:"ledger"`
	Years       []Year        `json:"years"`
}

// New is an empty register with the starting calendar and the statutory
// defaults.
func New() *Register {
	r := &Register{}
	r.Normalise()
	return r
}

// Normalise fills in anything a fresh or older data file leaves empty.
func (r *Register) Normalise() {
	if r.Coop.FYEndMonth < 1 || r.Coop.FYEndMonth > 12 {
		r.Coop.FYEndMonth = 12
	}
	if len(r.Tiers) == 0 {
		r.Tiers = DefaultTiers()
	}
	r.Tiers = r.Tiers.Normalise()
	if r.Limits == (CapitalLimits{}) {
		r.Limits = DefaultCapitalLimits()
	}
	if r.Obligations == nil {
		r.Obligations = DefaultObligations()
	}
	if r.Filings == nil {
		r.Filings = []Filing{}
	}
	if r.Members == nil {
		r.Members = []Member{}
	}
	if r.Ledger == nil {
		r.Ledger = []ShareTxn{}
	}
	if r.Years == nil {
		r.Years = []Year{}
	}
	for i := range r.Years {
		if r.Years[i].Patronage == nil {
			r.Years[i].Patronage = map[string]Centavos{}
		}
	}
	sort.SliceStable(r.Members, func(i, j int) bool { return r.Members[i].ID < r.Members[j].ID })
	sortTxns(r.Ledger)
	sort.SliceStable(r.Years, func(i, j int) bool { return r.Years[i].FiscalYear < r.Years[j].FiscalYear })
}

// FiscalYear is the register's fiscal year ending in the given year.
func (r *Register) FiscalYear(label int) FiscalYear {
	return FiscalYearEnding(label, r.Coop.FYEndMonth)
}

// CurrentFiscalYear is the fiscal year whose reports are being worked on at
// asOf: the most recent one that has ended.
func (r *Register) CurrentFiscalYear(asOf Date) int {
	fy := r.FiscalYear(asOf.Year)
	if fy.End.After(asOf) {
		return asOf.Year - 1
	}
	return asOf.Year
}

// ---------- members ----------

var memberIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,31}$`)

// PutMember adds a member or updates one with the same member number.
func (r *Register) PutMember(m Member) (Member, error) {
	m.ID = strings.TrimSpace(m.ID)
	m.Name = strings.TrimSpace(m.Name)
	if !memberIDPattern.MatchString(m.ID) {
		return Member{}, fmt.Errorf("%q is not a usable member number: letters, digits and . _ / -, up to 32", m.ID)
	}
	if m.Name == "" {
		return Member{}, errors.New("a member needs a name")
	}
	if !m.LeftOn.Zero() && !m.JoinedOn.Zero() && m.LeftOn.Before(m.JoinedOn) {
		return Member{}, errors.New("a member cannot leave before joining")
	}
	for i := range r.Members {
		if r.Members[i].ID == m.ID {
			r.Members[i] = m
			return m, nil
		}
	}
	r.Members = append(r.Members, m)
	r.Normalise()
	return m, nil
}

// FindMember looks a member up by number.
func (r *Register) FindMember(id string) (Member, bool) {
	for _, m := range r.Members {
		if m.ID == id {
			return m, true
		}
	}
	return Member{}, false
}

// RemoveMember deletes a member with no ledger history. A member with capital
// history is marked as having left instead, because the ledger is the record.
func (r *Register) RemoveMember(id string) error {
	for _, t := range r.Ledger {
		if t.MemberID == id {
			return fmt.Errorf("member %s has share capital entries; record the date they left instead of deleting them", id)
		}
	}
	for i := range r.Members {
		if r.Members[i].ID == id {
			r.Members = append(r.Members[:i], r.Members[i+1:]...)
			for y := range r.Years {
				delete(r.Years[y].Patronage, id)
			}
			return nil
		}
	}
	return fmt.Errorf("no member %s", id)
}

// ---------- share capital ledger ----------

// AddTxn appends a ledger entry after checking it keeps the member's books
// right from that date on — a back-dated withdrawal that would have left a
// later payment unbacked is refused.
func (r *Register) AddTxn(t ShareTxn) (ShareTxn, error) {
	t.MemberID = strings.TrimSpace(t.MemberID)
	t.Ref = strings.TrimSpace(t.Ref)
	if err := ValidateTxn(t); err != nil {
		return ShareTxn{}, err
	}
	if _, ok := r.FindMember(t.MemberID); !ok {
		return ShareTxn{}, fmt.Errorf("no member %s: add the member first", t.MemberID)
	}
	t.ID = 1
	for _, existing := range r.Ledger {
		if existing.ID >= t.ID {
			t.ID = existing.ID + 1
		}
	}
	trial := append(append([]ShareTxn{}, r.Ledger...), t)
	if _, err := ReplayMember(trial, t.MemberID); err != nil {
		return ShareTxn{}, err
	}
	r.Ledger = trial
	sortTxns(r.Ledger)
	return t, nil
}

// RemoveTxn deletes a ledger entry if the books still balance without it.
func (r *Register) RemoveTxn(id int) error {
	for i, t := range r.Ledger {
		if t.ID != id {
			continue
		}
		trial := append(append([]ShareTxn{}, r.Ledger[:i]...), r.Ledger[i+1:]...)
		if _, err := ReplayMember(trial, t.MemberID); err != nil {
			return fmt.Errorf("removing entry %d would leave the ledger wrong: %w", id, err)
		}
		r.Ledger = trial
		return nil
	}
	return fmt.Errorf("no ledger entry %d", id)
}

// MemberLedger is one member's entries with the running balance after each.
type MemberLedgerLine struct {
	ShareTxn
	After Balance `json:"after"`
}

// MemberLedger returns a member's statement of account.
func (r *Register) MemberLedger(id string) []MemberLedgerLine {
	out := []MemberLedgerLine{}
	var b Balance
	for _, t := range memberTxns(r.Ledger, id) {
		b, _ = b.apply(t)
		out = append(out, MemberLedgerLine{ShareTxn: t, After: b})
	}
	return out
}

// ---------- surplus years ----------

// GetYear returns the figures for a fiscal year, or an empty year carrying
// the most recent year's percentages (or the defaults) if none is recorded.
func (r *Register) GetYear(fy int) Year {
	for _, y := range r.Years {
		if y.FiscalYear == fy {
			return y
		}
	}
	y := Year{FiscalYear: fy, Patronage: map[string]Centavos{}, Rules: DefaultAllocationRules()}
	for _, prev := range r.Years {
		if prev.FiscalYear < fy {
			y.Rules = prev.Rules
		}
	}
	return y
}

// PutYear stores a fiscal year's figures. Patronage for a member number that
// is not on the register is refused, so a typo cannot quietly drop someone's
// refund.
func (r *Register) PutYear(y Year) error {
	if y.FiscalYear < 1900 || y.FiscalYear > 2200 {
		return fmt.Errorf("%d is not a fiscal year this tool handles", y.FiscalYear)
	}
	if y.NetSurplus < 0 || y.NonMemberPatronage < 0 {
		return errors.New("enter net surplus and non-member patronage as amounts of zero or more; a net loss is not allocated")
	}
	if y.Patronage == nil {
		y.Patronage = map[string]Centavos{}
	}
	for id, amount := range y.Patronage {
		if _, ok := r.FindMember(id); !ok {
			return fmt.Errorf("patronage is entered for %s, who is not a member on the register", id)
		}
		if amount < 0 {
			return fmt.Errorf("patronage for %s cannot be negative", id)
		}
		if amount == 0 {
			delete(y.Patronage, id)
		}
	}
	for i := range r.Years {
		if r.Years[i].FiscalYear == y.FiscalYear {
			r.Years[i] = y
			return nil
		}
	}
	r.Years = append(r.Years, y)
	r.Normalise()
	return nil
}

// AllocationInputFor gathers a fiscal year's allocation problem from the
// register: every member who held capital during the year or has patronage
// recorded for it.
func (r *Register) AllocationInputFor(label int) AllocationInput {
	y := r.GetYear(label)
	fy := r.FiscalYear(label)
	in := AllocationInput{
		NetSurplus:         y.NetSurplus,
		NonMemberPatronage: y.NonMemberPatronage,
		FirstFiveYears:     FirstFiveYears(r.Coop.RegisteredOn, fy),
		Rules:              y.Rules,
		Members:            []MemberBasis{},
	}
	for _, m := range r.Members {
		sm := ShareMonths(r.Ledger, m.ID, fy)
		pat := y.Patronage[m.ID]
		if sm == 0 && pat == 0 {
			continue
		}
		in.Members = append(in.Members, MemberBasis{MemberID: m.ID, Name: m.Name, ShareMonths: sm, Patronage: pat})
	}
	return in
}

// ---------- filings and obligations ----------

// SetFiling records that an obligation was met for a fiscal year, replacing
// any earlier record for the same pair.
func (r *Register) SetFiling(f Filing) error {
	if _, ok := r.findObligation(f.ObligationID); !ok {
		return fmt.Errorf("no obligation %q", f.ObligationID)
	}
	if f.FiledOn.Zero() {
		return errors.New("give the date it was filed")
	}
	f.Ref = strings.TrimSpace(f.Ref)
	r.ClearFiling(f.ObligationID, f.FiscalYear)
	r.Filings = append(r.Filings, f)
	return nil
}

// ClearFiling removes a filing record, so the obligation shows as open again.
func (r *Register) ClearFiling(id string, fy int) bool {
	for i, f := range r.Filings {
		if f.ObligationID == id && f.FiscalYear == fy {
			r.Filings = append(r.Filings[:i], r.Filings[i+1:]...)
			return true
		}
	}
	return false
}

func (r *Register) findObligation(id string) (int, bool) {
	for i, o := range r.Obligations {
		if o.ID == id {
			return i, true
		}
	}
	return -1, false
}

// PutObligation adds or replaces an obligation by id.
func (r *Register) PutObligation(o Obligation) (Obligation, error) {
	o.ID = strings.TrimSpace(o.ID)
	o.Title = strings.TrimSpace(o.Title)
	if err := o.Validate(); err != nil {
		return Obligation{}, err
	}
	if i, ok := r.findObligation(o.ID); ok {
		r.Obligations[i] = o
		return o, nil
	}
	r.Obligations = append(r.Obligations, o)
	return o, nil
}

// RemoveObligation deletes an obligation and its filing records.
func (r *Register) RemoveObligation(id string) error {
	i, ok := r.findObligation(id)
	if !ok {
		return fmt.Errorf("no obligation %q", id)
	}
	r.Obligations = append(r.Obligations[:i], r.Obligations[i+1:]...)
	kept := r.Filings[:0]
	for _, f := range r.Filings {
		if f.ObligationID != id {
			kept = append(kept, f)
		}
	}
	r.Filings = kept
	return nil
}

// ---------- export ----------

// WriteAllocationCSV writes the allocation as a sheet the treasurer can hand
// to the board: the funds, then one line per member.
func WriteAllocationCSV(w io.Writer, coopName string, fy int, a Allocation) error {
	c := csv.NewWriter(w)
	rows := [][]string{
		{"Cooperative", coopName},
		{"Fiscal year", strconv.Itoa(fy)},
		{"Net surplus", a.NetSurplus.Plain()},
		{},
		{"Fund", "Rate", "Amount"},
	}
	for _, f := range a.Funds {
		rows = append(rows, []string{f.Fund, f.Rate.Percent(), f.Amount.Plain()})
	}
	rows = append(rows,
		[]string{"Interest on share capital", "", a.ISCPool.Plain()},
		[]string{"Patronage refund to members", "", a.MemberPRPool.Plain()},
		[]string{},
		[]string{"Member no.", "Name", "Average paid-up capital", "Patronage", "Interest on share capital", "Patronage refund", "Total"},
	)
	for _, m := range a.Members {
		rows = append(rows, []string{m.MemberID, m.Name, m.AverageCapital.Plain(), m.Patronage.Plain(),
			m.InterestOnCapital.Plain(), m.PatronageRefund.Plain(), m.Total.Plain()})
	}
	for _, row := range rows {
		for i := range row {
			row[i] = csvSafe(row[i])
		}
		if err := c.Write(row); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}

// csvSafe stops a name a member typed from being run as a formula when the
// sheet is opened in a spreadsheet. Plain negative amounts are left alone.
func csvSafe(s string) string {
	if s == "" {
		return s
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}
