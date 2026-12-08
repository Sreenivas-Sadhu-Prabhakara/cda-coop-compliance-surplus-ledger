package coop

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Member is one member of the cooperative, keyed by the member number the
// cooperative itself issues.
type Member struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	JoinedOn Date   `json:"joinedOn"`
	LeftOn   Date   `json:"leftOn"`
	Note     string `json:"note"`
}

// TxnKind is what a line in the share capital ledger does.
type TxnKind string

const (
	// Subscription is a member committing to take up shares; it raises the
	// subscribed capital and nothing else.
	Subscription TxnKind = "subscription"
	// Payment is money paid against a subscription, including a patronage
	// refund or interest on share capital that the member left in as capital.
	// It raises paid-up capital and may not take it past what is subscribed.
	Payment TxnKind = "payment"
	// Withdrawal is paid-up capital returned to a member. It lowers paid-up
	// and subscribed capital by the same amount.
	Withdrawal TxnKind = "withdrawal"
)

// ParseTxnKind accepts the three kinds by name.
func ParseTxnKind(raw string) (TxnKind, error) {
	switch TxnKind(strings.ToLower(strings.TrimSpace(raw))) {
	case Subscription:
		return Subscription, nil
	case Payment:
		return Payment, nil
	case Withdrawal:
		return Withdrawal, nil
	}
	return "", fmt.Errorf("%q is not a ledger entry kind: use subscription, payment or withdrawal", raw)
}

// ShareTxn is one line in a member's share capital ledger.
type ShareTxn struct {
	ID       int      `json:"id"`
	MemberID string   `json:"memberId"`
	Date     Date     `json:"date"`
	Kind     TxnKind  `json:"kind"`
	Amount   Centavos `json:"amount"`
	Ref      string   `json:"ref"`
}

// Balance is a member's capital position at a point in time.
type Balance struct {
	Subscribed Centavos `json:"subscribed"`
	PaidUp     Centavos `json:"paidUp"`
}

// Unpaid is the subscription still owing.
func (b Balance) Unpaid() Centavos { return b.Subscribed - b.PaidUp }

func (b Balance) apply(t ShareTxn) (Balance, error) {
	switch t.Kind {
	case Subscription:
		b.Subscribed += t.Amount
	case Payment:
		b.PaidUp += t.Amount
		if b.PaidUp > b.Subscribed {
			return b, fmt.Errorf("on %s member %s would have %s paid up against %s subscribed: record a subscription first",
				t.Date, t.MemberID, b.PaidUp, b.Subscribed)
		}
	case Withdrawal:
		b.PaidUp -= t.Amount
		b.Subscribed -= t.Amount
		if b.PaidUp < 0 {
			return b, fmt.Errorf("on %s member %s would withdraw %s with only %s paid up",
				t.Date, t.MemberID, t.Amount, b.PaidUp+t.Amount)
		}
	default:
		return b, fmt.Errorf("ledger entry %d has no kind", t.ID)
	}
	return b, nil
}

// sortTxns orders a ledger by date and then by entry number, which is the
// order the entries were made in on the same day.
func sortTxns(txns []ShareTxn) {
	sort.SliceStable(txns, func(i, j int) bool {
		if txns[i].Date != txns[j].Date {
			return txns[i].Date.Before(txns[j].Date)
		}
		return txns[i].ID < txns[j].ID
	})
}

// memberTxns returns one member's entries in ledger order, as a copy.
func memberTxns(all []ShareTxn, memberID string) []ShareTxn {
	var out []ShareTxn
	for _, t := range all {
		if t.MemberID == memberID {
			out = append(out, t)
		}
	}
	sortTxns(out)
	return out
}

// ValidateTxn checks one entry on its own.
func ValidateTxn(t ShareTxn) error {
	if strings.TrimSpace(t.MemberID) == "" {
		return errors.New("a ledger entry needs a member")
	}
	if t.Date.Zero() {
		return errors.New("a ledger entry needs a date")
	}
	if _, err := ParseTxnKind(string(t.Kind)); err != nil {
		return err
	}
	if t.Amount <= 0 {
		return errors.New("a ledger entry needs an amount above zero")
	}
	return nil
}

// ReplayMember runs a member's whole ledger in order and returns the balance
// after the last entry, or the first entry that would leave the books wrong.
func ReplayMember(all []ShareTxn, memberID string) (Balance, error) {
	var b Balance
	var err error
	for _, t := range memberTxns(all, memberID) {
		if b, err = b.apply(t); err != nil {
			return b, err
		}
	}
	return b, nil
}

// BalanceAt is a member's balance at the end of the given day.
func BalanceAt(all []ShareTxn, memberID string, asOf Date) Balance {
	var b Balance
	for _, t := range memberTxns(all, memberID) {
		if t.Date.After(asOf) {
			break
		}
		// The ledger was validated when every entry went in, so apply cannot
		// fail here; a failure would only repeat what the validator said.
		b, _ = b.apply(t)
	}
	return b
}

// FiscalYear is the twelve months the cooperative's books run over, named by
// the calendar year it ends in.
type FiscalYear struct {
	Label int  `json:"label"`
	Start Date `json:"start"`
	End   Date `json:"end"`
}

// FiscalYearEnding gives the fiscal year that ends in the given calendar year
// on the last day of endMonth.
func FiscalYearEnding(year int, endMonth int) FiscalYear {
	if endMonth < 1 || endMonth > 12 {
		endMonth = 12
	}
	end := EndOfMonth(year, monthOf(endMonth))
	start := EndOfMonth(year-1, monthOf(endMonth)).AddDays(1)
	return FiscalYear{Label: year, Start: start, End: end}
}

// monthEnds lists the twelve month-end dates of the fiscal year.
func (fy FiscalYear) monthEnds() []Date {
	out := make([]Date, 0, 12)
	for i := 0; i < 12; i++ {
		out = append(out, EndOfMonth(fy.Start.Year, fy.Start.Month+monthOf(i)))
	}
	return out
}

// ShareMonths is the sum, over the twelve months of the fiscal year, of the
// member's paid-up capital at each month end, in centavo-months. Divided by
// twelve it is the average paid-up capital for the year (the "average share
// months" figure interest on share capital is commonly paid on). Capital paid
// in during a month counts for that whole month; capital withdrawn during a
// month does not.
//
// shortcut: month-end balances are one common convention; a by-law that uses
// a cut-off day (paid by the 15th counts) or daily balances would need its own
// weighting here.
func ShareMonths(all []ShareTxn, memberID string, fy FiscalYear) int64 {
	var total int64
	for _, end := range fy.monthEnds() {
		total += int64(BalanceAt(all, memberID, end).PaidUp)
	}
	return total
}

// Holding is a member's line on the capital summary.
type Holding struct {
	MemberID   string   `json:"memberId"`
	Name       string   `json:"name"`
	Active     bool     `json:"active"`
	Subscribed Centavos `json:"subscribed"`
	PaidUp     Centavos `json:"paidUp"`
	Unpaid     Centavos `json:"unpaid"`
	ShareBps   Bps      `json:"shareBps"`
	OverCap    bool     `json:"overCap"`
}

// CapitalLimits are the thresholds the capital summary checks against. Every
// one of them is editable, because the tool cannot know which issuance of the
// CDA's rules applies to a given cooperative.
type CapitalLimits struct {
	// MaxHoldingBps is the most of the total paid-up share capital one member
	// may hold. RA 9520 caps a single member's holding in a primary
	// cooperative at ten per cent.
	MaxHoldingBps Bps `json:"maxHoldingBps"`
	// MinPaidUpOfSubscribedBps is how much of the subscribed capital should be
	// paid up (25% in RA 9520's registration requirements).
	MinPaidUpOfSubscribedBps Bps `json:"minPaidUpOfSubscribedBps"`
	// MinPaidUp is the minimum paid-up share capital for the cooperative as a
	// whole (₱15,000 in RA 9520's registration requirements; check whether a
	// later CDA rule sets a higher figure for your type of cooperative).
	MinPaidUp Centavos `json:"minPaidUp"`
}

// DefaultCapitalLimits are the figures written in RA 9520.
func DefaultCapitalLimits() CapitalLimits {
	return CapitalLimits{MaxHoldingBps: 1000, MinPaidUpOfSubscribedBps: 2500, MinPaidUp: 15_000_00}
}

// CapitalSummary is the cooperative's whole share capital at a date.
type CapitalSummary struct {
	AsOf            Date      `json:"asOf"`
	Holdings        []Holding `json:"holdings"`
	TotalSubscribed Centavos  `json:"totalSubscribed"`
	TotalPaidUp     Centavos  `json:"totalPaidUp"`
	PaidUpRatioBps  Bps       `json:"paidUpRatioBps"`
	Findings        []string  `json:"findings"`
}

// SummariseCapital builds the capital summary at asOf and checks it against
// the limits. A finding is a prompt to look, not a ruling.
func SummariseCapital(members []Member, txns []ShareTxn, asOf Date, limits CapitalLimits) CapitalSummary {
	out := CapitalSummary{AsOf: asOf, Holdings: []Holding{}, Findings: []string{}}
	for _, m := range members {
		b := BalanceAt(txns, m.ID, asOf)
		active := m.LeftOn.Zero() || m.LeftOn.After(asOf)
		out.Holdings = append(out.Holdings, Holding{
			MemberID: m.ID, Name: m.Name, Active: active,
			Subscribed: b.Subscribed, PaidUp: b.PaidUp, Unpaid: b.Unpaid(),
		})
		out.TotalSubscribed += b.Subscribed
		out.TotalPaidUp += b.PaidUp
	}
	if out.TotalSubscribed > 0 {
		out.PaidUpRatioBps = Bps(mulDivRound(out.TotalPaidUp, 10000, int64(out.TotalSubscribed)))
	}
	for i := range out.Holdings {
		h := &out.Holdings[i]
		if out.TotalPaidUp > 0 {
			h.ShareBps = Bps(mulDivRound(h.PaidUp, 10000, int64(out.TotalPaidUp)))
			// Compared exactly, not on the rounded figure, so 10.004% is over.
			h.OverCap = limits.MaxHoldingBps > 0 && int64(h.PaidUp)*10000 > int64(out.TotalPaidUp)*int64(limits.MaxHoldingBps)
		}
		if h.OverCap {
			out.Findings = append(out.Findings, fmt.Sprintf("%s (%s) holds %s of paid-up share capital, above the %s limit for one member.",
				h.Name, h.MemberID, h.ShareBps.Percent(), limits.MaxHoldingBps.Percent()))
		}
		if !h.Active && h.PaidUp > 0 {
			out.Findings = append(out.Findings, fmt.Sprintf("%s (%s) has left but still has %s paid-up capital on the ledger: record the withdrawal or transfer.",
				h.Name, h.MemberID, h.PaidUp))
		}
	}
	if out.TotalSubscribed > 0 && limits.MinPaidUpOfSubscribedBps > 0 &&
		int64(out.TotalPaidUp)*10000 < int64(out.TotalSubscribed)*int64(limits.MinPaidUpOfSubscribedBps) {
		out.Findings = append(out.Findings, fmt.Sprintf("Paid-up capital is %s of subscribed capital, below %s.",
			out.PaidUpRatioBps.Percent(), limits.MinPaidUpOfSubscribedBps.Percent()))
	}
	if limits.MinPaidUp > 0 && out.TotalPaidUp < limits.MinPaidUp {
		out.Findings = append(out.Findings, fmt.Sprintf("Total paid-up share capital is %s, below the %s minimum.",
			out.TotalPaidUp, limits.MinPaidUp))
	}
	return out
}
