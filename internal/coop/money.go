// Package coop holds the rules of a Philippine primary cooperative's books
// that this tool works out: the CDA reporting calendar, the member share
// capital ledger, and the allocation of net surplus into statutory funds,
// interest on share capital and patronage refunds under the Philippine
// Cooperative Code of 2008 (Republic Act No. 9520).
//
// Every amount is held in whole centavos (int64). No binary float ever touches
// money: percentages are basis points (1% = 100 bps) and every division rounds
// explicitly, half away from zero, in one place.
package coop

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

// Centavos is an amount of Philippine pesos in whole centavos.
type Centavos int64

// maxPesos keeps every amount far enough from the int64 limit that a sum of a
// few thousand members' capital cannot overflow.
const maxCentavos Centavos = 1_000_000_000_000_00 // one trillion pesos

// ParsePesos reads an amount as a person types it: "15000", "15,000.50",
// "₱ 1,250.5", "PHP 300". At most two decimal places; anything else is refused
// rather than rounded, because a centavo that silently vanishes is a centavo
// the treasurer has to find later.
func ParsePesos(raw string) (Centavos, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₱")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "PHP"), "Php")
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, nil
	}
	negative := false
	if strings.HasPrefix(s, "-") {
		negative = true
		s = s[1:]
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" && hasDot {
		whole = "0"
	}
	if !allDigits(whole) || (hasDot && !allDigits(frac)) || (hasDot && frac == "") {
		return 0, fmt.Errorf("%q is not an amount in pesos", raw)
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("%q has more than two decimal places; pesos stop at the centavo", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if len(whole) > 13 {
		return 0, fmt.Errorf("%q is too large to be an amount this tool handles", raw)
	}
	pesos, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount in pesos", raw)
	}
	cents, _ := strconv.ParseInt(frac, 10, 64)
	total := Centavos(pesos*100 + cents)
	if total > maxCentavos {
		return 0, fmt.Errorf("%q is too large to be an amount this tool handles", raw)
	}
	if negative {
		total = -total
	}
	return total, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Plain is the amount with two decimals and no separators, for CSV and for
// putting back into a form field.
func (c Centavos) Plain() string {
	sign := ""
	v := int64(c)
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// String is the amount as a treasurer writes it: ₱1,234,567.89.
func (c Centavos) String() string {
	plain := c.Plain()
	sign := ""
	if strings.HasPrefix(plain, "-") {
		sign = "-"
		plain = plain[1:]
	}
	whole, frac, _ := strings.Cut(plain, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return sign + "₱" + b.String() + "." + frac
}

// Bps is a rate in basis points: 10000 is one hundred per cent.
type Bps int

// Percent renders the rate as a person reads it: 1000 → "10%", 1250 → "12.5%".
func (b Bps) Percent() string {
	v := int(b)
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	s := fmt.Sprintf("%d.%02d", v/100, v%100)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return sign + s + "%"
}

// ParsePercent reads "10", "10%", "12.5" or "0.25" as a percentage and returns
// basis points. Two decimal places at most.
func ParsePercent(raw string) (Bps, error) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if s == "" {
		return 0, nil
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" && hasDot {
		whole = "0"
	}
	if !allDigits(whole) || (hasDot && !allDigits(frac)) || len(frac) > 2 || len(whole) > 5 {
		return 0, fmt.Errorf("%q is not a percentage with at most two decimals", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, _ := strconv.Atoi(whole)
	f, _ := strconv.Atoi(frac)
	return Bps(w*100 + f), nil
}

// Share is amount × bps / 10000, rounded half away from zero.
func Share(amount Centavos, rate Bps) Centavos {
	return mulDivRound(amount, int64(rate), 10000)
}

// mulDivRound computes a × num / den rounded half away from zero, through
// math/big so the intermediate product cannot overflow.
func mulDivRound(a Centavos, num, den int64) Centavos {
	if den == 0 {
		return 0
	}
	p := new(big.Int).Mul(big.NewInt(int64(a)), big.NewInt(num))
	d := big.NewInt(den)
	q, r := new(big.Int).QuoRem(p, d, new(big.Int))
	// |2r| >= |d| means round away from zero.
	twiceR := new(big.Int).Abs(new(big.Int).Lsh(r, 1))
	if twiceR.Cmp(new(big.Int).Abs(d)) >= 0 {
		if (p.Sign() < 0) != (d.Sign() < 0) {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return Centavos(q.Int64())
}

// ErrNoWeights is returned when a pool has to be shared but nobody has any
// claim on it.
var ErrNoWeights = errors.New("nothing to share the amount by: every weight is zero")

// Apportion splits total across weights in proportion, in whole centavos, so
// that the parts add up to total exactly. It uses the largest-remainder
// method: everyone first gets the floor of their exact share, then the
// centavos left over go one each to the largest fractional remainders, ties
// broken by position so the answer never depends on map order.
//
// Weights must be non-negative. A zero total returns zeros; a positive total
// with all-zero weights is ErrNoWeights.
func Apportion(total Centavos, weights []int64) ([]Centavos, error) {
	out := make([]Centavos, len(weights))
	if total == 0 {
		return out, nil
	}
	if total < 0 {
		return nil, errors.New("cannot apportion a negative amount")
	}
	sum := new(big.Int)
	for _, w := range weights {
		if w < 0 {
			return nil, errors.New("cannot apportion by a negative weight")
		}
		sum.Add(sum, big.NewInt(w))
	}
	if sum.Sign() == 0 {
		return nil, ErrNoWeights
	}
	type rem struct {
		idx int
		r   *big.Int
	}
	rems := make([]rem, 0, len(weights))
	allotted := Centavos(0)
	bigTotal := big.NewInt(int64(total))
	for i, w := range weights {
		p := new(big.Int).Mul(bigTotal, big.NewInt(w))
		q, r := new(big.Int).QuoRem(p, sum, new(big.Int))
		out[i] = Centavos(q.Int64())
		allotted += out[i]
		rems = append(rems, rem{i, r})
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].r.Cmp(rems[b].r) > 0 })
	for i := 0; allotted < total; i++ {
		out[rems[i%len(rems)].idx]++
		allotted++
	}
	return out, nil
}
