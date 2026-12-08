package coop

import (
	"strings"
	"testing"
)

func TestLedgerKeepsPaidUpWithinSubscribed(t *testing.T) {
	r := sample(t)

	// Ben has 80,000 subscribed and 50,000 paid: 30,001 more is too much.
	if _, err := r.AddTxn(ShareTxn{MemberID: "M-002", Date: d("2025-03-01"), Kind: Payment, Amount: pesos("30000.01")}); err == nil {
		t.Error("payment past the subscription was accepted")
	}
	if _, err := r.AddTxn(ShareTxn{MemberID: "M-002", Date: d("2025-03-01"), Kind: Payment, Amount: pesos("30000")}); err != nil {
		t.Errorf("payment up to the subscription refused: %v", err)
	}
	if b := BalanceAt(r.Ledger, "M-002", d("2025-12-31")); b.PaidUp != pesos("80000") || b.Unpaid() != 0 {
		t.Errorf("Ben after payment = %+v", b)
	}

	// A back-dated withdrawal that would have left nothing to withdraw is refused.
	if _, err := r.AddTxn(ShareTxn{MemberID: "M-003", Date: d("2025-07-05"), Kind: Withdrawal, Amount: pesos("1")}); err == nil {
		t.Error("withdrawal before any payment was accepted")
	}
	tx, err := r.AddTxn(ShareTxn{MemberID: "M-003", Date: d("2025-11-20"), Kind: Withdrawal, Amount: pesos("20000"), Ref: "CV-0091"})
	if err != nil {
		t.Fatal(err)
	}
	if b := BalanceAt(r.Ledger, "M-003", d("2025-12-31")); b.PaidUp != pesos("40000") || b.Subscribed != pesos("40000") {
		t.Errorf("Carla after withdrawal = %+v", b)
	}
	// Withdrawal in November: Jul–Oct at 60,000, Nov–Dec at 40,000.
	if got, want := ShareMonths(r.Ledger, "M-003", r.FiscalYear(2025)), int64(pesos("60000"))*4+int64(pesos("40000"))*2; got != want {
		t.Errorf("share-months = %d, want %d", got, want)
	}

	// Removing the July payment now would leave the withdrawal unbacked.
	var payID int
	for _, l := range r.MemberLedger("M-003") {
		if l.Kind == Payment {
			payID = l.ID
		}
	}
	if err := r.RemoveTxn(payID); err == nil || !strings.Contains(err.Error(), "would leave the ledger wrong") {
		t.Errorf("RemoveTxn of a backing payment: %v", err)
	}
	if err := r.RemoveTxn(tx.ID); err != nil {
		t.Errorf("RemoveTxn of the withdrawal: %v", err)
	}
	if err := r.RemoveTxn(9999); err == nil {
		t.Error("removing a missing entry succeeded")
	}

	lines := r.MemberLedger("M-001")
	if len(lines) != 2 || lines[1].After.PaidUp != pesos("100000") {
		t.Errorf("statement = %+v", lines)
	}
}

func TestLedgerValidation(t *testing.T) {
	r := sample(t)
	bad := []ShareTxn{
		{MemberID: "", Date: d("2025-01-01"), Kind: Payment, Amount: 1},
		{MemberID: "M-001", Kind: Payment, Amount: 1},
		{MemberID: "M-001", Date: d("2025-01-01"), Kind: "gift", Amount: 1},
		{MemberID: "M-001", Date: d("2025-01-01"), Kind: Subscription, Amount: 0},
		{MemberID: "M-999", Date: d("2025-01-01"), Kind: Subscription, Amount: 1},
	}
	for _, tx := range bad {
		if _, err := r.AddTxn(tx); err == nil {
			t.Errorf("accepted %+v", tx)
		}
	}
	if _, err := ParseTxnKind("Payment "); err != nil {
		t.Error(err)
	}
}

func TestMembers(t *testing.T) {
	r := sample(t)
	if _, err := r.PutMember(Member{ID: "bad id!", Name: "x"}); err == nil {
		t.Error("bad member number accepted")
	}
	if _, err := r.PutMember(Member{ID: "M-9"}); err == nil {
		t.Error("nameless member accepted")
	}
	if _, err := r.PutMember(Member{ID: "M-9", Name: "x", JoinedOn: d("2025-02-01"), LeftOn: d("2025-01-01")}); err == nil {
		t.Error("left before joining accepted")
	}
	if err := r.RemoveMember("M-001"); err == nil {
		t.Error("removed a member with ledger history")
	}
	if _, err := r.PutMember(Member{ID: "M-004", Name: "Dan"}); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveMember("M-004"); err != nil {
		t.Error(err)
	}
	if err := r.RemoveMember("M-004"); err == nil {
		t.Error("removed a missing member")
	}
	// Updating keeps one record per number.
	if _, err := r.PutMember(Member{ID: "M-001", Name: "Ana R. Reyes"}); err != nil {
		t.Fatal(err)
	}
	if m, _ := r.FindMember("M-001"); m.Name != "Ana R. Reyes" || len(r.Members) != 3 {
		t.Errorf("update gave %+v, %d members", m, len(r.Members))
	}
}

func TestCapitalSummary(t *testing.T) {
	r := sample(t)
	s := SummariseCapital(r.Members, r.Ledger, d("2025-12-31"), r.Limits)
	if s.TotalPaidUp != pesos("210000") || s.TotalSubscribed != pesos("240000") {
		t.Errorf("totals = %s / %s", s.TotalPaidUp, s.TotalSubscribed)
	}
	if s.PaidUpRatioBps != 8750 {
		t.Errorf("paid-up ratio = %s", s.PaidUpRatioBps.Percent())
	}
	// Three members: every one holds more than 10%. The tool says so.
	over := 0
	for _, h := range s.Holdings {
		if h.OverCap {
			over++
		}
	}
	if over != 3 || len(s.Findings) != 3 {
		t.Errorf("over cap = %d, findings = %v", over, s.Findings)
	}

	// A member who left with capital still on the ledger is flagged.
	if _, err := r.PutMember(Member{ID: "M-002", Name: "Ben Cruz", LeftOn: d("2025-06-30")}); err != nil {
		t.Fatal(err)
	}
	limits := r.Limits
	limits.MaxHoldingBps = 0
	limits.MinPaidUp = pesos("500000")
	limits.MinPaidUpOfSubscribedBps = 9000
	s = SummariseCapital(r.Members, r.Ledger, d("2025-12-31"), limits)
	joined := strings.Join(s.Findings, " | ")
	for _, want := range []string{"has left but still has ₱50,000.00", "below the ₱500,000.00 minimum", "87.5% of subscribed capital, below 90%"} {
		if !strings.Contains(joined, want) {
			t.Errorf("findings %q missing %q", joined, want)
		}
	}
}

func TestPutYear(t *testing.T) {
	r := sample(t)
	if err := r.PutYear(Year{FiscalYear: 2025, Patronage: map[string]Centavos{"M-404": 1}}); err == nil {
		t.Error("patronage for an unknown member accepted")
	}
	if err := r.PutYear(Year{FiscalYear: 2025, NetSurplus: -1}); err == nil {
		t.Error("negative surplus accepted")
	}
	if err := r.PutYear(Year{FiscalYear: 1800}); err == nil {
		t.Error("absurd year accepted")
	}
	// A new year starts from the previous year's percentages.
	y := r.GetYear(2026)
	if y.Rules.ISCRateCapBps != 1000 || y.NetSurplus != 0 {
		t.Errorf("2026 template = %+v", y)
	}
	// Zero patronage lines are dropped, not kept as clutter.
	if err := r.PutYear(Year{FiscalYear: 2026, Patronage: map[string]Centavos{"M-001": 0}, Rules: DefaultAllocationRules()}); err != nil {
		t.Fatal(err)
	}
	if len(r.GetYear(2026).Patronage) != 0 {
		t.Error("zero patronage kept")
	}
	if len(r.Years) != 2 || r.Years[0].FiscalYear != 2025 {
		t.Errorf("years = %+v", r.Years)
	}
}

func TestCSVIsSafeInASpreadsheet(t *testing.T) {
	if got := csvSafe("=HYPERLINK(\"x\")"); got != "'=HYPERLINK(\"x\")" {
		t.Errorf("formula not neutralised: %q", got)
	}
	if got := csvSafe("-12.50"); got != "-12.50" {
		t.Errorf("negative amount altered: %q", got)
	}
	if got := csvSafe("@sum"); got != "'@sum" {
		t.Errorf("@ not neutralised: %q", got)
	}
}
