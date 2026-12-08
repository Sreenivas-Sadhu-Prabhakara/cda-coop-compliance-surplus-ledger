package coop

import (
	"errors"
	"math/rand"
	"testing"
	"time"
)

func TestParsePesos(t *testing.T) {
	good := map[string]Centavos{
		"15000":        15_000_00,
		"15,000.50":    15_000_50,
		"₱ 1,250.5":    1_250_50,
		"PHP 300":      300_00,
		".75":          75,
		"-12.30":       -12_30,
		"":             0,
		"0":            0,
		"1,000,000.01": 1_000_000_01,
	}
	for in, want := range good {
		got, err := ParsePesos(in)
		if err != nil || got != want {
			t.Errorf("ParsePesos(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"12.345", "abc", "1.2.3", "12.", "1e5", "--5", "99999999999999"} {
		if _, err := ParsePesos(bad); err == nil {
			t.Errorf("ParsePesos(%q) accepted a bad amount", bad)
		}
	}
}

func TestCentavosString(t *testing.T) {
	cases := map[Centavos]string{
		0: "₱0.00", 5: "₱0.05", 1_234_567_89: "₱1,234,567.89", -1_000_00: "-₱1,000.00", 100_00: "₱100.00",
	}
	for in, want := range cases {
		if got := in.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", in, got, want)
		}
	}
	if got := Centavos(-5).Plain(); got != "-0.05" {
		t.Errorf("Plain = %q", got)
	}
}

func TestPercent(t *testing.T) {
	for in, want := range map[Bps]string{1000: "10%", 1250: "12.5%", 5: "0.05%", 0: "0%", 10000: "100%"} {
		if got := in.Percent(); got != want {
			t.Errorf("%d.Percent() = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]Bps{"10": 1000, "12.5%": 1250, "0.25": 25, " 7 % ": 700, "": 0} {
		got, err := ParsePercent(in)
		if err != nil || got != want {
			t.Errorf("ParsePercent(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"1.234", "ten", "-5"} {
		if _, err := ParsePercent(bad); err == nil {
			t.Errorf("ParsePercent(%q) accepted", bad)
		}
	}
}

func TestShareRoundsHalfAwayFromZero(t *testing.T) {
	cases := []struct {
		amount Centavos
		rate   Bps
		want   Centavos
	}{
		{1_000_00, 1000, 100_00},
		{5, 1000, 1},       // 0.5 → 1
		{4, 1000, 0},       // 0.4 → 0
		{15, 1000, 2},      // 1.5 → 2
		{-15, 1000, -2},    // −1.5 → −2
		{33_33, 300, 1_00}, // 99.99 → 100
	}
	for _, c := range cases {
		if got := Share(c.amount, c.rate); got != c.want {
			t.Errorf("Share(%d, %d) = %d, want %d", c.amount, c.rate, got, c.want)
		}
	}
}

func TestApportionAddsUpExactly(t *testing.T) {
	got, err := Apportion(100, []int64{1, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != 34 || got[1] != 33 || got[2] != 33 {
		t.Errorf("Apportion(100, 1:1:1) = %v, want [34 33 33]", got)
	}

	// A zero weight never picks up a stray centavo.
	got, _ = Apportion(10, []int64{0, 3, 3, 0})
	if got[0] != 0 || got[3] != 0 || got[1]+got[2] != 10 {
		t.Errorf("zero weights got money: %v", got)
	}

	if _, err := Apportion(1, []int64{0, 0}); !errors.Is(err, ErrNoWeights) {
		t.Errorf("all-zero weights: err = %v", err)
	}
	if out, err := Apportion(0, []int64{0, 0}); err != nil || out[0] != 0 {
		t.Errorf("zero total should be zeros, got %v %v", out, err)
	}
	if _, err := Apportion(-1, []int64{1}); err == nil {
		t.Error("negative total accepted")
	}

	// Property: for random pools and weights, the parts always sum to the
	// pool and each part is within one centavo of its exact share.
	rng := rand.New(rand.NewSource(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Unix()))
	for trial := 0; trial < 500; trial++ {
		n := 1 + rng.Intn(40)
		weights := make([]int64, n)
		var sum int64
		for i := range weights {
			weights[i] = rng.Int63n(5_000_000_00 * 12)
			sum += weights[i]
		}
		if sum == 0 {
			continue
		}
		total := Centavos(rng.Int63n(50_000_000_00))
		parts, err := Apportion(total, weights)
		if err != nil {
			t.Fatal(err)
		}
		var got Centavos
		for i, p := range parts {
			got += p
			exact := float64(total) * float64(weights[i]) / float64(sum) // test oracle only
			if diff := float64(p) - exact; diff < -1.0001 || diff > 1.0001 {
				t.Fatalf("trial %d: part %d = %d, exact %.2f", trial, i, p, exact)
			}
		}
		if got != total {
			t.Fatalf("trial %d: parts sum to %d, want %d", trial, got, total)
		}
	}
}

func TestDates(t *testing.T) {
	d, err := ParseDate("2024-02-28")
	if err != nil {
		t.Fatal(err)
	}
	if got := d.AddDays(1).String(); got != "2024-02-29" {
		t.Errorf("leap day: %s", got)
	}
	if got := EndOfMonth(2025, time.February).String(); got != "2025-02-28" {
		t.Errorf("EndOfMonth Feb 2025 = %s", got)
	}
	if n := d.DaysUntil(NewDate(2024, time.March, 1)); n != 2 {
		t.Errorf("DaysUntil = %d", n)
	}
	if _, err := ParseDate("28/02/2024"); err == nil {
		t.Error("accepted a non-ISO date")
	}
	if z, _ := ParseDate(""); !z.Zero() || z.String() != "" {
		t.Error("empty date is not zero")
	}

	fy := FiscalYearEnding(2025, 6)
	if fy.Start.String() != "2024-07-01" || fy.End.String() != "2025-06-30" {
		t.Errorf("June fiscal year = %s..%s", fy.Start, fy.End)
	}
	ends := fy.monthEnds()
	if len(ends) != 12 || ends[0].String() != "2024-07-31" || ends[11].String() != "2025-06-30" {
		t.Errorf("month ends = %v", ends)
	}
	cal := FiscalYearEnding(2024, 12)
	if cal.Start.String() != "2024-01-01" || cal.End.String() != "2024-12-31" {
		t.Errorf("calendar fiscal year = %s..%s", cal.Start, cal.End)
	}
}
