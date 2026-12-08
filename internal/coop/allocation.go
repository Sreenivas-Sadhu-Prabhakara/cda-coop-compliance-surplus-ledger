package coop

import (
	"errors"
	"fmt"
	"time"
)

func monthOf(i int) time.Month { return time.Month(i) }

// AllocationRules are the percentages the general assembly sets each year and
// the statutory bounds they are checked against.
//
// RA 9520 (Article 86, order of distribution of net surplus) sets the bounds
// shipped as defaults: a reserve fund of at least 10% of net surplus (at least
// 50% in the first five years after registration), an education and training
// fund of not more than 10%, a community development fund of not less than
// 3%, and an optional fund of not more than 7%. What is left goes to members
// as interest on share capital and patronage refunds. Every bound is editable
// so a later CDA rule, or the cooperative's own by-laws, can be followed
// without changing the code.
type AllocationRules struct {
	ReserveBps  Bps `json:"reserveBps"`
	ETFBps      Bps `json:"etfBps"`
	CDFBps      Bps `json:"cdfBps"`
	OptionalBps Bps `json:"optionalBps"`

	ReserveMinBps       Bps `json:"reserveMinBps"`
	ReserveMinFirst5Bps Bps `json:"reserveMinFirst5Bps"`
	ETFMaxBps           Bps `json:"etfMaxBps"`
	CDFMinBps           Bps `json:"cdfMinBps"`
	OptionalMaxBps      Bps `json:"optionalMaxBps"`

	// ETFFederationBps is the part of the education and training fund that
	// may be remitted to a union or federation (half, by default). It is
	// shown, not deducted: it is still part of the fund.
	ETFFederationBps Bps `json:"etfFederationBps"`

	// ISCShareBps is the part of the amount left after the statutory funds
	// that goes to interest on share capital; the rest is patronage refund.
	ISCShareBps Bps `json:"iscShareBps"`
	// ISCRateCapBps, if above zero, caps interest on share capital at this
	// annual rate on average paid-up capital. RA 9520 says the interest shall
	// not exceed the normal rate of return on investments; the figure is the
	// general assembly's to set. Anything the cap holds back is added to the
	// patronage refund.
	ISCRateCapBps Bps `json:"iscRateCapBps"`

	// NonMemberToReserve sends the patronage refund earned on business with
	// non-members to the reserve fund instead of to members. Check your
	// by-laws and the current CDA rules.
	NonMemberToReserve bool `json:"nonMemberToReserve"`
}

// DefaultAllocationRules start at the statutory bounds, with the remainder
// split 30/70 between interest on share capital and patronage refund — a
// placeholder for the general assembly's own decision, not a rule.
func DefaultAllocationRules() AllocationRules {
	return AllocationRules{
		ReserveBps: 1000, ETFBps: 1000, CDFBps: 300, OptionalBps: 700,
		ReserveMinBps: 1000, ReserveMinFirst5Bps: 5000, ETFMaxBps: 1000, CDFMinBps: 300, OptionalMaxBps: 700,
		ETFFederationBps:   5000,
		ISCShareBps:        3000,
		NonMemberToReserve: true,
	}
}

// Validate checks the year's percentages against the bounds. firstFiveYears
// applies the higher reserve floor.
func (r AllocationRules) Validate(firstFiveYears bool) []string {
	var problems []string
	for _, b := range []struct {
		name string
		v    Bps
	}{
		{"reserve fund", r.ReserveBps}, {"education and training fund", r.ETFBps},
		{"community development fund", r.CDFBps}, {"optional fund", r.OptionalBps},
		{"interest on share capital share", r.ISCShareBps}, {"federation share of the training fund", r.ETFFederationBps},
		{"interest rate cap", r.ISCRateCapBps},
	} {
		if b.v < 0 || b.v > 10000 {
			problems = append(problems, fmt.Sprintf("The %s must be between 0%% and 100%%.", b.name))
		}
	}
	floor, floorWhy := r.ReserveMinBps, ""
	if firstFiveYears && r.ReserveMinFirst5Bps > floor {
		floor, floorWhy = r.ReserveMinFirst5Bps, " in the first five years after registration"
	}
	if r.ReserveBps < floor {
		problems = append(problems, fmt.Sprintf("The reserve fund is %s; it must be at least %s%s.", r.ReserveBps.Percent(), floor.Percent(), floorWhy))
	}
	if r.ETFMaxBps > 0 && r.ETFBps > r.ETFMaxBps {
		problems = append(problems, fmt.Sprintf("The education and training fund is %s; it may not be more than %s.", r.ETFBps.Percent(), r.ETFMaxBps.Percent()))
	}
	if r.CDFBps < r.CDFMinBps {
		problems = append(problems, fmt.Sprintf("The community development fund is %s; it must be at least %s.", r.CDFBps.Percent(), r.CDFMinBps.Percent()))
	}
	if r.OptionalMaxBps > 0 && r.OptionalBps > r.OptionalMaxBps {
		problems = append(problems, fmt.Sprintf("The optional fund is %s; it may not be more than %s.", r.OptionalBps.Percent(), r.OptionalMaxBps.Percent()))
	}
	if sum := r.ReserveBps + r.ETFBps + r.CDFBps + r.OptionalBps; sum > 10000 {
		problems = append(problems, fmt.Sprintf("The statutory funds add up to %s of net surplus, more than all of it.", sum.Percent()))
	}
	return problems
}

// MemberBasis is what a member's share of the surplus is worked out from.
type MemberBasis struct {
	MemberID    string   `json:"memberId"`
	Name        string   `json:"name"`
	ShareMonths int64    `json:"shareMonths"` // centavo-months of paid-up capital
	Patronage   Centavos `json:"patronage"`   // business done with the cooperative in the year
}

// AllocationInput is one fiscal year's allocation problem.
type AllocationInput struct {
	NetSurplus         Centavos        `json:"netSurplus"`
	NonMemberPatronage Centavos        `json:"nonMemberPatronage"`
	FirstFiveYears     bool            `json:"firstFiveYears"`
	Rules              AllocationRules `json:"rules"`
	Members            []MemberBasis   `json:"members"`
}

// FundLine is one statutory fund on the allocation.
type FundLine struct {
	Fund   string   `json:"fund"`
	Rate   Bps      `json:"rate"`
	Amount Centavos `json:"amount"`
	Basis  string   `json:"basis"`
}

// MemberLine is one member's interest on share capital and patronage refund.
type MemberLine struct {
	MemberID          string   `json:"memberId"`
	Name              string   `json:"name"`
	AverageCapital    Centavos `json:"averageCapital"`
	Patronage         Centavos `json:"patronage"`
	InterestOnCapital Centavos `json:"interestOnCapital"`
	PatronageRefund   Centavos `json:"patronageRefund"`
	Total             Centavos `json:"total"`
}

// Allocation is the worked distribution of one year's net surplus. Every
// centavo of NetSurplus is in exactly one place: the funds, the non-member
// refund sent to reserve, or a member line.
type Allocation struct {
	NetSurplus          Centavos     `json:"netSurplus"`
	Funds               []FundLine   `json:"funds"`
	TotalFunds          Centavos     `json:"totalFunds"`
	ETFFederation       Centavos     `json:"etfFederation"`
	ETFRetained         Centavos     `json:"etfRetained"`
	Remainder           Centavos     `json:"remainder"`
	ISCPool             Centavos     `json:"iscPool"`
	ISCHeldBack         Centavos     `json:"iscHeldBack"`
	PRPool              Centavos     `json:"prPool"`
	NonMemberRefund     Centavos     `json:"nonMemberRefund"`
	MemberPRPool        Centavos     `json:"memberPrPool"`
	ImpliedISCRateBps   Bps          `json:"impliedIscRateBps"`
	RefundPerHundred    Centavos     `json:"refundPerHundred"` // centavos of refund per ₱100 of member patronage
	TotalAverageCapital Centavos     `json:"totalAverageCapital"`
	TotalPatronage      Centavos     `json:"totalPatronage"`
	Members             []MemberLine `json:"members"`
	Notes               []string     `json:"notes"`
}

// ErrNoSurplus is returned when there is nothing to distribute.
var ErrNoSurplus = errors.New("there is no net surplus to allocate: a net loss is not distributed, and this tool does not allocate one")

// Allocate distributes a year's net surplus.
//
// The order is the statute's: the statutory funds come off the top, each as
// its percentage of net surplus; what is left is split between interest on
// share capital and patronage refund at the general assembly's ratio; interest
// is shared in proportion to average paid-up capital and refund in proportion
// to patronage. Each pool is shared by largest remainder, so the member lines
// add up to the pool to the centavo.
func Allocate(in AllocationInput) (Allocation, error) {
	if in.NetSurplus <= 0 {
		return Allocation{}, ErrNoSurplus
	}
	if in.NonMemberPatronage < 0 {
		return Allocation{}, errors.New("non-member patronage cannot be negative")
	}
	if problems := in.Rules.Validate(in.FirstFiveYears); len(problems) > 0 {
		return Allocation{}, &RulesError{Problems: problems}
	}
	r := in.Rules
	out := Allocation{NetSurplus: in.NetSurplus, Members: []MemberLine{}, Notes: []string{}}

	reserveBasis := "at least " + r.ReserveMinBps.Percent()
	if in.FirstFiveYears && r.ReserveMinFirst5Bps > r.ReserveMinBps {
		reserveBasis = "at least " + r.ReserveMinFirst5Bps.Percent() + " in the first five years"
	}
	lines := []FundLine{
		{Fund: "Reserve fund", Rate: r.ReserveBps, Basis: reserveBasis},
		{Fund: "Education and training fund", Rate: r.ETFBps, Basis: "not more than " + r.ETFMaxBps.Percent()},
		{Fund: "Community development fund", Rate: r.CDFBps, Basis: "at least " + r.CDFMinBps.Percent()},
		{Fund: "Optional fund", Rate: r.OptionalBps, Basis: "not more than " + r.OptionalMaxBps.Percent()},
	}
	for i := range lines {
		lines[i].Amount = Share(in.NetSurplus, lines[i].Rate)
		out.TotalFunds += lines[i].Amount
	}
	out.ETFFederation = Share(lines[1].Amount, r.ETFFederationBps)
	out.ETFRetained = lines[1].Amount - out.ETFFederation
	out.Remainder = in.NetSurplus - out.TotalFunds

	// Members' weights. Average capital is shown to the centavo; the exact
	// share-months figure is what the pool is shared by.
	capWeights := make([]int64, len(in.Members))
	patWeights := make([]int64, len(in.Members))
	var totalShareMonths int64
	for i, m := range in.Members {
		if m.ShareMonths < 0 || m.Patronage < 0 {
			return Allocation{}, fmt.Errorf("member %s has a negative capital or patronage figure", m.MemberID)
		}
		capWeights[i] = m.ShareMonths
		patWeights[i] = int64(m.Patronage)
		totalShareMonths += m.ShareMonths
		out.TotalPatronage += m.Patronage
		out.Members = append(out.Members, MemberLine{
			MemberID: m.MemberID, Name: m.Name,
			AverageCapital: mulDivRound(Centavos(m.ShareMonths), 1, 12),
			Patronage:      m.Patronage,
		})
	}
	out.TotalAverageCapital = mulDivRound(Centavos(totalShareMonths), 1, 12)

	out.ISCPool = Share(out.Remainder, r.ISCShareBps)
	if r.ISCRateCapBps > 0 {
		// interest at the cap on the year's average capital
		capAmount := mulDivRound(Centavos(totalShareMonths), int64(r.ISCRateCapBps), 12*10000)
		if out.ISCPool > capAmount {
			out.ISCHeldBack = out.ISCPool - capAmount
			out.ISCPool = capAmount
			out.Notes = append(out.Notes, fmt.Sprintf("Interest on share capital was capped at %s a year on average capital; %s moved to patronage refund.",
				r.ISCRateCapBps.Percent(), out.ISCHeldBack))
		}
	}
	if out.ISCPool > 0 && totalShareMonths == 0 {
		return Allocation{}, errors.New("there is interest on share capital to pay but no member had paid-up capital during the year: record the share capital ledger, or set the interest share to 0%")
	}
	out.PRPool = out.Remainder - out.ISCPool

	allPatronage := out.TotalPatronage + in.NonMemberPatronage
	if out.PRPool > 0 && allPatronage == 0 {
		return Allocation{}, errors.New("there is a patronage refund to pay but no patronage is recorded for the year: enter each member's patronage, or set the interest share to 100%")
	}
	out.MemberPRPool = out.PRPool
	if in.NonMemberPatronage > 0 && r.NonMemberToReserve && out.PRPool > 0 {
		out.NonMemberRefund = mulDivRound(out.PRPool, int64(in.NonMemberPatronage), int64(allPatronage))
		out.MemberPRPool = out.PRPool - out.NonMemberRefund
		lines[0].Amount += out.NonMemberRefund
		out.TotalFunds += out.NonMemberRefund
		out.Notes = append(out.Notes, fmt.Sprintf("%s of patronage refund was earned on business with non-members and is added to the reserve fund.",
			out.NonMemberRefund))
	}
	if out.MemberPRPool > 0 && out.TotalPatronage == 0 {
		return Allocation{}, errors.New("there is a patronage refund for members but no member patronage is recorded for the year")
	}
	out.Funds = lines

	iscShares, err := Apportion(out.ISCPool, capWeights)
	if err != nil && out.ISCPool > 0 {
		return Allocation{}, err
	}
	prShares, err := Apportion(out.MemberPRPool, patWeights)
	if err != nil && out.MemberPRPool > 0 {
		return Allocation{}, err
	}
	for i := range out.Members {
		if iscShares != nil {
			out.Members[i].InterestOnCapital = iscShares[i]
		}
		if prShares != nil {
			out.Members[i].PatronageRefund = prShares[i]
		}
		out.Members[i].Total = out.Members[i].InterestOnCapital + out.Members[i].PatronageRefund
	}
	if totalShareMonths > 0 {
		out.ImpliedISCRateBps = Bps(mulDivRound(out.ISCPool, 12*10000, totalShareMonths))
	}
	if out.TotalPatronage > 0 {
		out.RefundPerHundred = mulDivRound(out.MemberPRPool, 100_00, int64(out.TotalPatronage))
	}
	return out, nil
}

// RulesError lists every way the year's percentages break the bounds, so the
// form can show them all at once.
type RulesError struct{ Problems []string }

func (e *RulesError) Error() string {
	if len(e.Problems) == 1 {
		return e.Problems[0]
	}
	return fmt.Sprintf("%s (and %d more)", e.Problems[0], len(e.Problems)-1)
}

// FirstFiveYears reports whether a fiscal year falls within the first five
// years of operation after registration. A year that straddles the fifth
// anniversary counts as inside it — the higher reserve floor is the safe side
// of an ambiguous year. A zero registration date is treated as outside, and
// the interface asks for the date.
func FirstFiveYears(registeredOn Date, fy FiscalYear) bool {
	if registeredOn.Zero() {
		return false
	}
	fifth := NewDate(registeredOn.Year+5, registeredOn.Month, registeredOn.Day)
	return fy.Start.Before(fifth)
}
