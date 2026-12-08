package coop

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func d(s string) Date {
	out, err := ParseDate(s)
	if err != nil {
		panic(err)
	}
	return out
}

func pesos(s string) Centavos {
	out, err := ParsePesos(s)
	if err != nil {
		panic(err)
	}
	return out
}

// sample is the worked example in the README and on the explainer page: a
// calendar-year cooperative registered in 2018, three members, and the 2025
// year's figures.
func sample(t *testing.T) *Register {
	t.Helper()
	r := New()
	r.Coop = Coop{Name: "Sample Farmers MPC", RegisteredOn: d("2018-03-15"), FYEndMonth: 12}
	for _, m := range []Member{
		{ID: "M-001", Name: "Ana Reyes", JoinedOn: d("2018-03-15")},
		{ID: "M-002", Name: "Ben Cruz", JoinedOn: d("2019-01-10")},
		{ID: "M-003", Name: "Carla Santos", JoinedOn: d("2025-07-01")},
	} {
		if _, err := r.PutMember(m); err != nil {
			t.Fatal(err)
		}
	}
	for _, tx := range []ShareTxn{
		{MemberID: "M-001", Date: d("2018-03-15"), Kind: Subscription, Amount: pesos("100000")},
		{MemberID: "M-001", Date: d("2018-03-15"), Kind: Payment, Amount: pesos("100000")},
		{MemberID: "M-002", Date: d("2019-01-10"), Kind: Subscription, Amount: pesos("80000")},
		{MemberID: "M-002", Date: d("2019-01-10"), Kind: Payment, Amount: pesos("50000")},
		{MemberID: "M-003", Date: d("2025-07-01"), Kind: Subscription, Amount: pesos("60000")},
		{MemberID: "M-003", Date: d("2025-07-10"), Kind: Payment, Amount: pesos("60000")},
	} {
		if _, err := r.AddTxn(tx); err != nil {
			t.Fatal(err)
		}
	}
	rules := DefaultAllocationRules()
	rules.ISCRateCapBps = 1000
	if err := r.PutYear(Year{
		FiscalYear:         2025,
		NetSurplus:         pesos("120000"),
		NonMemberPatronage: pesos("250000"),
		Patronage:          map[string]Centavos{"M-001": pesos("400000"), "M-002": pesos("200000"), "M-003": pesos("150000")},
		Rules:              rules,
	}); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestWorkedExample(t *testing.T) {
	r := sample(t)
	in := r.AllocationInputFor(2025)
	if in.FirstFiveYears {
		t.Fatal("a 2018 registration is not in its first five years in 2025")
	}
	if len(in.Members) != 3 {
		t.Fatalf("members = %d", len(in.Members))
	}
	// Carla paid on 10 July: July to December, six month ends.
	if in.Members[2].ShareMonths != int64(pesos("60000"))*6 {
		t.Errorf("Carla share-months = %d", in.Members[2].ShareMonths)
	}

	a, err := Allocate(in)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Centavos{
		"Reserve fund":                pesos("28500"), // 12,000 + 16,500 non-member refund
		"Education and training fund": pesos("12000"),
		"Community development fund":  pesos("3600"),
		"Optional fund":               pesos("8400"),
	}
	for _, f := range a.Funds {
		if f.Amount != want[f.Fund] {
			t.Errorf("%s = %s, want %s", f.Fund, f.Amount, want[f.Fund])
		}
	}
	checks := []struct {
		name      string
		got, want Centavos
	}{
		{"remainder", a.Remainder, pesos("84000")},
		{"ISC held back by cap", a.ISCHeldBack, pesos("7200")},
		{"ISC pool", a.ISCPool, pesos("18000")},
		{"PR pool", a.PRPool, pesos("66000")},
		{"non-member refund", a.NonMemberRefund, pesos("16500")},
		{"member PR pool", a.MemberPRPool, pesos("49500")},
		{"ETF to federation", a.ETFFederation, pesos("6000")},
		{"average capital", a.TotalAverageCapital, pesos("180000")},
		{"refund per ₱100", a.RefundPerHundred, pesos("6.60")},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %s, want %s", c.name, c.got, c.want)
		}
	}
	if a.ImpliedISCRateBps != 1000 {
		t.Errorf("implied rate = %s", a.ImpliedISCRateBps.Percent())
	}
	members := map[string][2]Centavos{
		"M-001": {pesos("10000"), pesos("26400")},
		"M-002": {pesos("5000"), pesos("13200")},
		"M-003": {pesos("3000"), pesos("9900")},
	}
	var total Centavos
	for _, m := range a.Members {
		w := members[m.MemberID]
		if m.InterestOnCapital != w[0] || m.PatronageRefund != w[1] || m.Total != w[0]+w[1] {
			t.Errorf("%s: ISC %s PR %s", m.MemberID, m.InterestOnCapital, m.PatronageRefund)
		}
		total += m.Total
	}
	if total+a.TotalFunds != a.NetSurplus {
		t.Errorf("not every centavo is accounted for: %s + %s != %s", total, a.TotalFunds, a.NetSurplus)
	}
	if len(a.Notes) != 2 {
		t.Errorf("notes = %v", a.Notes)
	}

	var buf bytes.Buffer
	if err := WriteAllocationCSV(&buf, r.Coop.Name, 2025, a); err != nil {
		t.Fatal(err)
	}
	csvText := buf.String()
	for _, s := range []string{"Reserve fund,10%,28500.00", "M-003,Carla Santos,30000.00,150000.00,3000.00,9900.00,12900.00"} {
		if !strings.Contains(csvText, s) {
			t.Errorf("CSV is missing %q:\n%s", s, csvText)
		}
	}
}

func TestEveryCentavoAccountedFor(t *testing.T) {
	// Awkward figures: a surplus that does not divide, three equal members.
	in := AllocationInput{
		NetSurplus:         Centavos(1_000_001),
		NonMemberPatronage: Centavos(333),
		Rules:              DefaultAllocationRules(),
		Members: []MemberBasis{
			{MemberID: "a", ShareMonths: 7, Patronage: 1},
			{MemberID: "b", ShareMonths: 7, Patronage: 1},
			{MemberID: "c", ShareMonths: 7, Patronage: 1},
		},
	}
	a, err := Allocate(in)
	if err != nil {
		t.Fatal(err)
	}
	sum := a.TotalFunds
	for _, m := range a.Members {
		sum += m.Total
	}
	if sum != in.NetSurplus {
		t.Errorf("allocated %d of %d", sum, in.NetSurplus)
	}
}

func TestRulesAreEnforced(t *testing.T) {
	base := AllocationInput{NetSurplus: pesos("1000"), Members: []MemberBasis{{MemberID: "a", ShareMonths: 12, Patronage: 1}}}

	cases := []struct {
		name  string
		edit  func(*AllocationRules)
		first bool
		want  string
	}{
		{"reserve below floor", func(r *AllocationRules) { r.ReserveBps = 900 }, false, "reserve fund is 9%"},
		{"first five years floor", func(r *AllocationRules) {}, true, "at least 50% in the first five years"},
		{"training fund over cap", func(r *AllocationRules) { r.ETFBps = 1100 }, false, "not be more than 10%"},
		{"community fund below floor", func(r *AllocationRules) { r.CDFBps = 200 }, false, "community development fund is 2%"},
		{"optional fund over cap", func(r *AllocationRules) { r.OptionalBps = 800 }, false, "optional fund is 8%"},
		{"over 100%", func(r *AllocationRules) { r.ReserveBps = 9500 }, false, "more than all of it"},
	}
	for _, c := range cases {
		in := base
		in.Rules = DefaultAllocationRules()
		c.edit(&in.Rules)
		in.FirstFiveYears = c.first
		_, err := Allocate(in)
		var re *RulesError
		if !errors.As(err, &re) {
			t.Errorf("%s: err = %v", c.name, err)
			continue
		}
		if !strings.Contains(strings.Join(re.Problems, " "), c.want) {
			t.Errorf("%s: problems %v do not mention %q", c.name, re.Problems, c.want)
		}
	}

	// In the first five years a 50% reserve passes and leaves less for members.
	in := base
	in.Rules = DefaultAllocationRules()
	in.Rules.ReserveBps = 5000
	in.FirstFiveYears = true
	a, err := Allocate(in)
	if err != nil {
		t.Fatal(err)
	}
	if a.Remainder != pesos("300") {
		t.Errorf("first-five-years remainder = %s", a.Remainder)
	}

	// The bounds are editable: a by-law with a 15% reserve floor is followed.
	in = base
	in.Rules = DefaultAllocationRules()
	in.Rules.ReserveMinBps = 1500
	if _, err := Allocate(in); err == nil {
		t.Error("a raised reserve floor was not applied")
	}
}

func TestAllocationRefusesWhatItCannotShare(t *testing.T) {
	rules := DefaultAllocationRules()
	if _, err := Allocate(AllocationInput{NetSurplus: 0, Rules: rules}); !errors.Is(err, ErrNoSurplus) {
		t.Errorf("zero surplus: %v", err)
	}
	if _, err := Allocate(AllocationInput{NetSurplus: -5, Rules: rules}); !errors.Is(err, ErrNoSurplus) {
		t.Errorf("net loss: %v", err)
	}
	// Interest to pay, but nobody held capital.
	_, err := Allocate(AllocationInput{NetSurplus: pesos("100"), Rules: rules, Members: []MemberBasis{{MemberID: "a", Patronage: 5}}})
	if err == nil || !strings.Contains(err.Error(), "no member had paid-up capital") {
		t.Errorf("no capital: %v", err)
	}
	// Refund to pay, but no patronage recorded.
	_, err = Allocate(AllocationInput{NetSurplus: pesos("100"), Rules: rules, Members: []MemberBasis{{MemberID: "a", ShareMonths: 12}}})
	if err == nil || !strings.Contains(err.Error(), "no patronage is recorded") {
		t.Errorf("no patronage: %v", err)
	}
	// Only non-member patronage: the members' refund pool is not zero unless it all goes to reserve.
	rules.NonMemberToReserve = false
	_, err = Allocate(AllocationInput{NetSurplus: pesos("100"), NonMemberPatronage: 10, Rules: rules, Members: []MemberBasis{{MemberID: "a", ShareMonths: 12}}})
	if err == nil {
		t.Error("refund with no member patronage was accepted")
	}
	// All to interest: no patronage needed.
	rules = DefaultAllocationRules()
	rules.ISCShareBps = 10000
	a, err := Allocate(AllocationInput{NetSurplus: pesos("100"), Rules: rules, Members: []MemberBasis{{MemberID: "a", ShareMonths: 12}}})
	if err != nil || a.Members[0].InterestOnCapital != pesos("70") {
		t.Errorf("all-interest allocation: %+v %v", a, err)
	}
}

func TestNonMemberRefundCanStayWithMembers(t *testing.T) {
	rules := DefaultAllocationRules()
	rules.ISCShareBps = 0
	rules.NonMemberToReserve = false
	a, err := Allocate(AllocationInput{NetSurplus: pesos("100"), NonMemberPatronage: pesos("1000"), Rules: rules,
		Members: []MemberBasis{{MemberID: "a", Patronage: pesos("1")}}})
	if err != nil {
		t.Fatal(err)
	}
	if a.NonMemberRefund != 0 || a.Members[0].PatronageRefund != pesos("70") {
		t.Errorf("refund = %s, non-member = %s", a.Members[0].PatronageRefund, a.NonMemberRefund)
	}
}

func TestFirstFiveYears(t *testing.T) {
	reg := d("2021-03-15")
	cases := map[int]bool{2021: true, 2025: true, 2026: true, 2027: false}
	for year, want := range cases {
		if got := FirstFiveYears(reg, FiscalYearEnding(year, 12)); got != want {
			t.Errorf("FY %d: %v, want %v", year, got, want)
		}
	}
	if FirstFiveYears(Date{}, FiscalYearEnding(2025, 12)) {
		t.Error("no registration date should not apply the higher floor")
	}
}
