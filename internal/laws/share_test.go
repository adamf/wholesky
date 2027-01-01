package laws

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// The coupon of the hand-worked figures: a fare of 400.00 with a fee of
// 25.00 of the carrier and 61.50 of taxes, sold by an agency that has a
// commission of 4.00, an incentive of 1.50 of a booking fee of 5.50, and
// a fee of 35.00 from the traveller. The payment costs 10.22. UA issued
// the ticket, and the charge between UA and LH is 9 %.
func handCoupon(id, flies, flight string) Money {
	return Money{ID: id, Issued: "UA", Flies: flies, Flight: flight, Board: "FRA", Kind: KindAdult,
		Value: 40000, Fee: 2500, Taxes: 6150, Charge: 900,
		Agency: "A1", Commission: 400, System: 550, Incentive: 150, Payment: 1022, AgencyFee: 3500}
}

func sold(t *testing.T, b *Book, c Money) {
	t.Helper()
	if err := b.Add(c); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Move(c.ID, MoneySell, MoneyFacts{Fare: c.Value, Seat: true}); err != nil {
		t.Fatal(err)
	}
}

func sums(t *testing.T, b *Book, want map[string]int64) {
	t.Helper()
	for key, amount := range want {
		party, account, _ := strings.Cut(key, " / ")
		if got := b.Sum(party, Account(account)); got != amount {
			t.Errorf("%s has %d in %q, want %d", party, got, account, amount)
		}
	}
	for _, v := range b.Violations() {
		t.Errorf("an invariant does not hold: %s", v)
	}
}

// Each move of the table, with the lines that a hand gives.
func TestTheMoneyOfACouponByEachMoveOfTheTable(t *testing.T) {
	t.Run("sell", func(t *testing.T) {
		b := NewBook()
		sold(t, b, handCoupon("016-1/1", "UA", "0907"))
		// 400.00 + 25.00 + 61.50 + 35.00 = 521.50 from the passenger. The
		// system has 5.50 less the 1.50 that it gives the agency.
		sums(t, b, map[string]int64{
			"the passenger / paid": 52150, "UA / debt": 42500, "UA / taxes held": 6150, "UA / revenue": 0,
			"UA / cost of sale: commission": 400, "UA / cost of sale: booking fee": 550, "UA / cost of sale: payment": 1022,
			"A1 / commission": 400, "A1 / incentive": 150, "A1 / fee": 3500, "the distribution system / booking fee": 400,
		})
	})
	t.Run("earn, 1 carrier", func(t *testing.T) {
		b := NewBook()
		sold(t, b, handCoupon("016-1/1", "UA", "0907"))
		made, err := b.Move("016-1/1", MoneyEarn, MoneyFacts{Left: true, Lifted: true, Flew: "UA", Number: "0907"})
		if err != nil {
			t.Fatal(err)
		}
		if made.Was != MoneyHeld || made.Is != MoneyEarned {
			t.Errorf("the move was %s", made)
		}
		sums(t, b, map[string]int64{"UA / debt": 0, "UA / revenue": 42500, "UA / bill": 0})
		if got := b.LegRevenue("UA907/FRA"); got != 42500 {
			t.Errorf("the leg UA907/FRA earned %d, want 42500", got)
		}
	})
	t.Run("earn, another carrier flew", func(t *testing.T) {
		b := NewBook()
		sold(t, b, handCoupon("016-1/1", "LH", "0400"))
		if _, err := b.Move("016-1/1", MoneyEarn, MoneyFacts{Left: true, Lifted: true, Flew: "LH", Number: "0400"}); err != nil {
			t.Fatal(err)
		}
		// 9 % of 400.00 is 36.00. UA keeps it and its fee of 25.00. LH has
		// 364.00, and bills UA that amount.
		sums(t, b, map[string]int64{"UA / debt": 0, "UA / revenue": 6100, "UA / owed to the carrier that flew": 36400,
			"LH / revenue": 36400, "LH / bill": 36400})
		if got := b.LegRevenue("LH400/FRA"); got != 36400 {
			t.Errorf("the leg LH400/FRA earned %d, want 36400", got)
		}
	})
	t.Run("earn, a partner of a joint venture flew", func(t *testing.T) {
		b := NewBook()
		c := handCoupon("016-1/1", "LH", "0400")
		c.Charge = 0
		sold(t, b, c)
		if _, err := b.Move(c.ID, MoneyEarn, MoneyFacts{Left: true, Lifted: true, Flew: "LH", Number: "0400"}); err != nil {
			t.Fatal(err)
		}
		sums(t, b, map[string]int64{"UA / revenue": 2500, "LH / revenue": 40000, "LH / bill": 40000})
	})
	t.Run("earn, a carrier flew that was not to fly", func(t *testing.T) {
		// The passenger was to fly LH400 and flew on AC873: the carrier
		// that flew has the money, and LH has none.
		b := NewBook()
		sold(t, b, handCoupon("016-1/1", "LH", "0400"))
		if _, err := b.Move("016-1/1", MoneyEarn, MoneyFacts{Left: true, Lifted: true, Flew: "AC", Number: "0873"}); err != nil {
			t.Fatal(err)
		}
		sums(t, b, map[string]int64{"LH / revenue": 0, "AC / revenue": 36400, "UA / revenue": 6100})
		if b.LegRevenue("LH400/FRA") != 0 || b.LegRevenue("AC873/FRA") != 36400 {
			t.Errorf("the legs earned %d and %d, want 0 and 36400", b.LegRevenue("LH400/FRA"), b.LegRevenue("AC873/FRA"))
		}
	})
	t.Run("no show, then keep", func(t *testing.T) {
		b := NewBook()
		c := handCoupon("016-1/1", "LH", "0400")
		sold(t, b, c)
		if _, err := b.Move(c.ID, MoneyNoShow, MoneyFacts{Left: true}); err != nil {
			t.Fatal(err)
		}
		// The debt stays, and no carrier has revenue.
		sums(t, b, map[string]int64{"UA / debt": 42500, "UA / revenue": 0, "LH / revenue": 0})
		if then := NoShow(c, false, false); then != MoneyKeep {
			t.Fatalf("a fare with no refund and no exchange gives %q, want keep", then)
		}
		if _, err := b.Move(c.ID, MoneyKeep, MoneyFacts{}); err != nil {
			t.Fatal(err)
		}
		// The carrier that issued the ticket keeps 425.00. The carrier
		// that was to fly has nothing, and bills nothing.
		sums(t, b, map[string]int64{"UA / debt": 0, "UA / revenue": 42500, "LH / revenue": 0, "LH / bill": 0, "A1 / commission": 400})
	})
	t.Run("no show, then refund", func(t *testing.T) {
		b := NewBook()
		c := handCoupon("016-1/1", "LH", "0400")
		sold(t, b, c)
		if _, err := b.Move(c.ID, MoneyNoShow, MoneyFacts{Left: true}); err != nil {
			t.Fatal(err)
		}
		if then := NoShow(c, true, true); then != MoneyRefund {
			t.Fatalf("a fare with a refund gives %q, want refund", then)
		}
		if _, err := b.Move(c.ID, MoneyRefund, MoneyFacts{By: "UA", Gives: true, Penalty: 20000}); err != nil {
			t.Fatal(err)
		}
		// 425.00 less the fee of 200.00, with the taxes and the agency's
		// fee: 225.00 + 61.50 + 35.00 = 321.50 goes back. The passenger
		// has paid 200.00 net, which UA has as revenue.
		sums(t, b, map[string]int64{"the passenger / paid": 20000, "UA / debt": 0, "UA / revenue": 20000, "UA / taxes held": 0,
			"LH / revenue": 0, "A1 / commission": 0, "A1 / fee": 0, "A1 / incentive": 150, "UA / cost of sale: booking fee": 550})
	})
	t.Run("refund", func(t *testing.T) {
		b := NewBook()
		sold(t, b, handCoupon("016-1/1", "UA", "0907"))
		if _, err := b.Move("016-1/1", MoneyRefund, MoneyFacts{Open: true, By: "UA", Gives: true, Penalty: 15000}); err != nil {
			t.Fatal(err)
		}
		// The commission of 4.00 and the cost of the payment go back. The
		// booking fee of 5.50 and the incentive of 1.50 stay.
		sums(t, b, map[string]int64{"the passenger / paid": 15000, "UA / revenue": 15000, "UA / debt": 0, "UA / taxes held": 0,
			"UA / cost of sale: commission": 0, "UA / cost of sale: payment": 0, "UA / cost of sale: booking fee": 550,
			"A1 / commission": 0, "A1 / incentive": 150, "the distribution system / booking fee": 400})
	})
	t.Run("refund for the carrier's own cause", func(t *testing.T) {
		b := NewBook()
		sold(t, b, handCoupon("016-1/1", "UA", "0907"))
		// A fare with no refund, and a fee that is not taken: the flight
		// was cancelled.
		if _, err := b.Move("016-1/1", MoneyRefund, MoneyFacts{Open: true, By: "UA", OwnCause: true, Penalty: 15000}); err != nil {
			t.Fatal(err)
		}
		sums(t, b, map[string]int64{"the passenger / paid": 0, "UA / revenue": 0, "UA / debt": 0, "A1 / commission": 400, "UA / cost of sale: commission": 400})
	})
	t.Run("exchange", func(t *testing.T) {
		b := NewBook()
		sold(t, b, handCoupon("016-1/1", "UA", "0907"))
		if _, err := b.Move("016-1/1", MoneyExchange, MoneyFacts{Open: true, Gives: true, Penalty: 7500}); err != nil {
			t.Fatal(err)
		}
		// 425.00 less the fee of 75.00, with the taxes, pays for the new
		// coupon: 411.50. The passenger has paid the fee and the agency's
		// fee net: 75.00 + 35.00.
		sums(t, b, map[string]int64{"the passenger / paid": 11000, "UA / revenue": 7500, "UA / debt": 0, "A1 / commission": 400, "A1 / fee": 3500})
	})
}

// A passenger whom a carrier moves has the first coupon exchanged with
// no fee, and a new coupon. The carrier that flies the new coupon earns
// it and bills the carrier that issued it. The carrier that was to fly
// the first coupon earns nothing.
func TestAPassengerWhomACarrierMovesIsEarnedByTheCarrierThatFlies(t *testing.T) {
	b := NewBook()
	first := handCoupon("220-1/1", "LH", "0400")
	first.Issued, first.Agency, first.Commission, first.System, first.Incentive, first.AgencyFee = "LH", "", 0, 0, 0, 0
	sold(t, b, first)
	if _, err := b.Move(first.ID, MoneyExchange, MoneyFacts{Open: true, OwnCause: true, Penalty: 9900}); err != nil {
		t.Fatal(err)
	}
	// The new coupon has the value of the first, on UA961, and LH issued
	// it. The charge between LH and UA is 9 %.
	next := first
	next.ID, next.Flies, next.Flight, next.Payment = "220-2/1", "UA", "0961", 0
	sold(t, b, next)
	if _, err := b.Move(next.ID, MoneyEarn, MoneyFacts{Left: true, Lifted: true, Flew: "UA", Number: "0961"}); err != nil {
		t.Fatal(err)
	}
	// The passenger paid 425.00 and 61.50 of taxes 1 time: 486.50. UA
	// has 364.00 and LH keeps 36.00 and its fee of 25.00. No money left
	// the world: 364.00 + 61.00 + 61.50 = 486.50.
	sums(t, b, map[string]int64{"the passenger / paid": 48650, "UA / revenue": 36400, "UA / bill": 36400,
		"LH / revenue": 6100, "LH / owed to the carrier that flew": 36400, "LH / debt": 0, "LH / taxes held": 6150})
	if b.LegRevenue("LH400/FRA") != 0 || b.LegRevenue("UA961/FRA") != 36400 {
		t.Errorf("the legs earned %d and %d, want 0 and 36400", b.LegRevenue("LH400/FRA"), b.LegRevenue("UA961/FRA"))
	}
}

// A seat that is sold under a marketing number is a coupon of the flight
// that flies: the 2 sales are on 1 leg.
func TestACouponSoldUnderAnotherNumberIsOfTheFlightThatFlies(t *testing.T) {
	b := NewBook()
	// LH400 from FRA. UA sells it as UA8840, and LH as LH400. The leg
	// of each coupon is named by the carrier and the number that fly.
	sold(t, b, handCoupon("016-1/1", "LH", "0400"))
	own := handCoupon("220-1/1", "LH", "0400")
	own.Issued = "LH"
	sold(t, b, own)
	for _, id := range []string{"016-1/1", "220-1/1"} {
		if _, err := b.Move(id, MoneyEarn, MoneyFacts{Left: true, Lifted: true, Flew: "LH", Number: "0400"}); err != nil {
			t.Fatal(err)
		}
	}
	// 364.00 of the coupon that UA sold, and 425.00 of its own.
	if got := b.LegRevenue("LH400/FRA"); got != 36400+42500 {
		t.Errorf("the leg LH400/FRA earned %d, want %d", got, 36400+42500)
	}
	if got := b.LegRevenue("LH8840/FRA"); got != 0 {
		t.Errorf("a leg that no flight has earned %d", got)
	}
	sums(t, b, map[string]int64{"LH / revenue": 36400 + 42500, "UA / revenue": 6100})
}

// Each need of each move, with the refusal that names it.
func TestTheMoneyOfACouponRefuses(t *testing.T) {
	held := func() (*Book, Money) {
		b := NewBook()
		c := handCoupon("016-1/1", "LH", "0400")
		sold(t, b, c)
		return b, c
	}
	cases := []struct {
		name string
		do   func() error
		is   State
		why  string
	}{
		{"a child at the adult's fare", func() error {
			b := NewBook()
			c := handCoupon("016-1/1", "UA", "0907")
			c.Kind = KindChild
			b.Add(c)
			_, err := b.Move(c.ID, MoneySell, MoneyFacts{Fare: FareOf(KindChild, 40000, KindRuleOf(FareInternational)), Seat: true})
			return err
		}, MoneyPriced, "the value is 40000 and the fare of a child is 30000"},
		{"no seat", func() error {
			b := NewBook()
			c := handCoupon("016-1/1", "UA", "0907")
			b.Add(c)
			_, err := b.Move(c.ID, MoneySell, MoneyFacts{Fare: 40000})
			return err
		}, MoneyPriced, "the cabin's count gave no seat"},
		{"a leg with no number", func() error {
			b := NewBook()
			c := handCoupon("016-1/1", "UA", "")
			b.Add(c)
			_, err := b.Move(c.ID, MoneySell, MoneyFacts{Fare: 40000, Seat: true})
			return err
		}, MoneyPriced, "the leg has no carrier and number that fly it"},
		{"earn before the flight left", func() error {
			b, c := held()
			_, err := b.Move(c.ID, MoneyEarn, MoneyFacts{Lifted: true, Flew: "LH", Number: "0400"})
			return err
		}, MoneyHeld, "the flight has not left"},
		{"earn with the passenger not on board", func() error {
			b, c := held()
			_, err := b.Move(c.ID, MoneyEarn, MoneyFacts{Left: true, Flew: "LH", Number: "0400"})
			return err
		}, MoneyHeld, "the passenger was not on board"},
		{"no show of a passenger on board", func() error {
			b, c := held()
			_, err := b.Move(c.ID, MoneyNoShow, MoneyFacts{Left: true, Lifted: true})
			return err
		}, MoneyHeld, "the passenger was on board"},
		{"no show before the flight left", func() error {
			b, c := held()
			_, err := b.Move(c.ID, MoneyNoShow, MoneyFacts{})
			return err
		}, MoneyHeld, "the flight has not left"},
		{"a refund by the carrier that was to fly", func() error {
			b, c := held()
			_, err := b.Move(c.ID, MoneyRefund, MoneyFacts{Open: true, By: "LH", Gives: true})
			return err
		}, MoneyHeld, `UA issued the ticket, and "LH" cannot make its refund`},
		{"a refund of a passenger who is checked in", func() error {
			b, c := held()
			_, err := b.Move(c.ID, MoneyRefund, MoneyFacts{By: "UA", Gives: true})
			return err
		}, MoneyHeld, "the coupon is not open: the passenger is checked in or on board"},
		{"a refund that the fare does not give", func() error {
			b, c := held()
			_, err := b.Move(c.ID, MoneyRefund, MoneyFacts{Open: true, By: "UA"})
			return err
		}, MoneyHeld, "the fare's rule does not allow it, and the carrier's own cause is not the reason"},
		{"a fee over the coupon", func() error {
			b, c := held()
			_, err := b.Move(c.ID, MoneyRefund, MoneyFacts{Open: true, By: "UA", Gives: true, Penalty: 42501})
			return err
		}, MoneyHeld, "the fee of the rule is 42501, and the coupon has 42500"},
		{"keep of a fare that gives the money back", func() error {
			b, c := held()
			b.Move(c.ID, MoneyNoShow, MoneyFacts{Left: true})
			_, err := b.Move(c.ID, MoneyKeep, MoneyFacts{Gives: true})
			return err
		}, MoneyUnflown, "the fare's rule gives the money back"},
		{"keep of a coupon whose flight has not left", func() error {
			b, c := held()
			_, err := b.Move(c.ID, MoneyKeep, MoneyFacts{})
			return err
		}, MoneyHeld, ""},
		{"earn a second time", func() error {
			b, c := held()
			facts := MoneyFacts{Left: true, Lifted: true, Flew: "LH", Number: "0400"}
			b.Move(c.ID, MoneyEarn, facts)
			before := fmt.Sprint(b.Lines(c.ID))
			_, err := b.Move(c.ID, MoneyEarn, facts)
			if after := fmt.Sprint(b.Lines(c.ID)); after != before {
				t.Errorf("a second earn changed the lines:\n%s\n%s", before, after)
			}
			return err
		}, MoneyEarned, ""},
		{"a refund after the coupon was flown", func() error {
			b, c := held()
			b.Move(c.ID, MoneyEarn, MoneyFacts{Left: true, Lifted: true, Flew: "LH", Number: "0400"})
			_, err := b.Move(c.ID, MoneyRefund, MoneyFacts{Open: true, By: "UA", Gives: true})
			return err
		}, MoneyEarned, ""},
		{"a refund a second time", func() error {
			b, c := held()
			facts := MoneyFacts{Open: true, By: "UA", Gives: true}
			b.Move(c.ID, MoneyRefund, facts)
			_, err := b.Move(c.ID, MoneyRefund, facts)
			if got := b.Sum(PartyPassenger, AccountPaid); got != 0 {
				t.Errorf("after 2 refunds the passenger has paid %d net, want 0", got)
			}
			return err
		}, MoneyRefunded, ""},
	}
	for _, tc := range cases {
		err := tc.do()
		var r *Refusal
		if !errors.As(err, &r) {
			t.Errorf("%s: got %v, want a refusal", tc.name, err)
			continue
		}
		if r.Is != tc.is || r.Why != tc.why {
			t.Errorf("%s: the refusal is %q in the state %s, want %q in %s", tc.name, r.Why, r.Is, tc.why, tc.is)
		}
	}
}

// Each invariant has a state that breaks it.
func TestEachInvariantOfTheMoneyHasAStateThatBreaksIt(t *testing.T) {
	earned := func() (Money, []Line) {
		b := NewBook()
		c := handCoupon("016-1/1", "LH", "0400")
		sold(t, b, c)
		b.Move(c.ID, MoneyEarn, MoneyFacts{Left: true, Lifted: true, Flew: "LH", Number: "0400"})
		c, _ = b.Money(c.ID)
		return c, b.Lines(c.ID)
	}
	laws := func(c Money, lines []Line) string {
		seen := map[string]bool{}
		var out []string
		for _, v := range MoneyViolations(c, lines) {
			if !seen[string(v.Law)] {
				seen[string(v.Law)] = true
				out = append(out, string(v.Law))
			}
		}
		return strings.Join(out, " ")
	}
	if c, lines := earned(); laws(c, lines) != "" {
		t.Fatalf("the earned coupon breaks %s", laws(c, lines))
	}
	// S1: money that leaves the world. The carrier that issued the ticket
	// has the cost, and the carrier that flew has no line.
	c, lines := earned()
	var lost []Line
	for _, l := range lines {
		if !(l.Party == "LH" && l.Account == AccountRevenue) {
			lost = append(lost, l)
		}
	}
	if got := laws(c, lost); got != "S1 S2 S3" {
		t.Errorf("a carrier that flew with no revenue breaks %q, want S1 S2 S3", got)
	}
	// S2: revenue of a coupon that is held. The ledger wrote the part of
	// the carrier that was to fly at the sale.
	b := NewBook()
	h := handCoupon("016-1/1", "LH", "0400")
	sold(t, b, h)
	h, _ = b.Money(h.ID)
	early := append(b.Lines(h.ID), Line{Coupon: h.ID, Party: "LH", Account: AccountRevenue, Leg: "LH400/FRA", Amount: 36400})
	if got := laws(h, early); got != "S1 S2 S3" {
		t.Errorf("revenue at the sale breaks %q, want S1 S2 S3", got)
	}
	// S3: the carrier that was to fly has the money of a coupon that is
	// kept.
	b = NewBook()
	k := handCoupon("016-1/1", "LH", "0400")
	sold(t, b, k)
	b.Move(k.ID, MoneyNoShow, MoneyFacts{Left: true})
	b.Move(k.ID, MoneyKeep, MoneyFacts{})
	k, _ = b.Money(k.ID)
	var wrong []Line
	for _, l := range b.Lines(k.ID) {
		if l.Account == AccountRevenue {
			wrong = append(wrong, Line{Coupon: k.ID, Party: "UA", Account: AccountRevenue, Amount: 6100},
				Line{Coupon: k.ID, Party: "LH", Account: AccountRevenue, Amount: 36400})
			continue
		}
		wrong = append(wrong, l)
	}
	if got := laws(k, wrong); got != "S3" {
		t.Errorf("a carrier that did not fly with revenue breaks %q, want S3", got)
	}
	// S4: the revenue is on a leg that no flight has: the carrier that
	// flies with the marketing number.
	c, lines = earned()
	for i := range lines {
		if lines[i].Leg != "" {
			lines[i].Leg = "LH8840/FRA"
		}
	}
	if got := laws(c, lines); got != "S4" {
		t.Errorf("revenue on a leg with the marketing number breaks %q, want S4", got)
	}
	// S6: a bill for a coupon that was not flown.
	billed := append(b.Lines(k.ID), Line{Coupon: k.ID, Party: "LH", Account: AccountBill, Amount: 36400},
		Line{Coupon: k.ID, Party: "UA", Account: AccountOwed, Amount: 36400})
	if got := laws(k, billed); got != "S6" {
		t.Errorf("a bill for a coupon that was not flown breaks %q, want S6", got)
	}
	// S7: a refund for the passenger's own cause, and the agency keeps
	// the commission.
	b = NewBook()
	r := handCoupon("016-1/1", "UA", "0907")
	sold(t, b, r)
	b.Move(r.ID, MoneyRefund, MoneyFacts{Open: true, By: "UA", Gives: true})
	r, _ = b.Money(r.ID)
	var keeps []Line
	for _, l := range b.Lines(r.ID) {
		if !(l.Account == AccountCommission && l.Amount < 0) {
			keeps = append(keeps, l)
		}
	}
	if got := laws(r, keeps); got != "S1 S7" {
		t.Errorf("a commission that stays after a refund breaks %q, want S1 S7", got)
	}
}

// The walk: coupons of 3 carriers and an agency, with adults, children
// and infants, are moved by events in a random order with random facts.
// After each event each invariant holds, a refusal changes no line, and
// the money of the world adds up.
func TestTheWalkOfTheMoneyOfCoupons(t *testing.T) {
	carriers := []string{"UA", "LH", "AC"}
	numbers := map[string]string{"UA": "0907", "LH": "0400", "AC": "0873"}
	events := []Event{MoneySell, MoneyEarn, MoneyNoShow, MoneyRefund, MoneyExchange, MoneyKeep}
	kinds := []Kind{KindAdult, KindAdult, KindChild, KindLapInfant}
	rule := KindRuleOf(FareInternational)
	for seed := int64(1); seed <= 40; seed++ {
		rng := rand.New(rand.NewSource(seed))
		b := NewBook()
		var ids []string
		for i := 0; i < 30; i++ {
			flies := carriers[rng.Intn(3)]
			kind := kinds[rng.Intn(len(kinds))]
			c := Money{ID: fmt.Sprintf("%d-%d", seed, i), Issued: carriers[rng.Intn(3)], Flies: flies, Flight: numbers[flies], Board: "FRA",
				Kind: kind, Value: FareOf(kind, int64(10000+rng.Intn(90000)), rule), Fee: int64(rng.Intn(5000)), Taxes: int64(rng.Intn(9000)),
				Charge: []int{0, 500, 700, 900}[rng.Intn(4)], Payment: int64(rng.Intn(1500))}
			if rng.Intn(2) == 0 {
				c.Agency, c.Commission, c.System, c.AgencyFee = "A1", int64(rng.Intn(900)), int64(300+rng.Intn(500)), int64(rng.Intn(4000))
				c.Incentive = c.System / 3
			}
			if err := b.Add(c); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, c.ID)
		}
		moves, refusals := 0, 0
		for step := 0; step < 600; step++ {
			id := ids[rng.Intn(len(ids))]
			c, _ := b.Money(id)
			on := events[rng.Intn(len(events))]
			flew := carriers[rng.Intn(3)]
			f := MoneyFacts{Fare: c.Value, Seat: rng.Intn(8) > 0, Left: rng.Intn(3) > 0, Lifted: rng.Intn(2) == 0, Flew: flew, Number: numbers[flew],
				Open: rng.Intn(4) > 0, By: carriers[rng.Intn(3)], Gives: rng.Intn(2) == 0, Penalty: int64(rng.Intn(20000)), OwnCause: rng.Intn(4) == 0}
			before := fmt.Sprint(b.Lines(id))
			made, err := b.Move(id, on, f)
			now, _ := b.Money(id)
			switch {
			case err != nil:
				refusals++
				var r *Refusal
				if !errors.As(err, &r) {
					t.Fatalf("seed %d step %d: %v is not a refusal", seed, step, err)
				}
				if now.State != c.State || fmt.Sprint(b.Lines(id)) != before {
					t.Fatalf("seed %d step %d: the refusal of %s changed the coupon %s", seed, step, on, id)
				}
			default:
				moves++
				if mv, ok := CouponMoney.Move(c.State, on); !ok || mv.To != now.State || made.Is != now.State {
					t.Fatalf("seed %d step %d: %s went from %s to %s on %s, which is no move of the table", seed, step, id, c.State, now.State, on)
				}
			}
			if v := b.Violations(); len(v) > 0 {
				t.Fatalf("seed %d step %d, after %s on %s (%v): %s", seed, step, on, id, err, v[0])
			}
		}
		if moves < 35 || refusals < 40 {
			t.Fatalf("seed %d: the walk made %d moves and had %d refusals, and it needs many of each", seed, moves, refusals)
		}
		// The money of the world: what the passengers paid net is the
		// debts, the revenue, the taxes that are held and the agency's
		// fees, over each party.
		var revenue, debt, taxes int64
		for _, c := range carriers {
			revenue += b.Sum(c, AccountRevenue)
			debt += b.Sum(c, AccountDebt)
			taxes += b.Sum(c, AccountTaxes)
		}
		if paid, have := b.Sum(PartyPassenger, AccountPaid), revenue+debt+taxes+b.Sum("A1", AccountAgencyFee); paid != have {
			t.Errorf("seed %d: the passengers paid %d net, and the parties have %d", seed, paid, have)
		}
	}
}

// The pool of a venture of UA and LH on 1 day. UA flew 2 flights of 300
// seats over 6,000 km and earned 300,000.00 on them. LH flew 1 such
// flight and earned 120,000.00, and cancelled a second flight, whose
// passengers had paid 130,000.00.
func TestThePoolOfAVentureIsDividedByWhatEachPartnerFlew(t *testing.T) {
	p := NewPool("Atlantic", ByCapacityFlown)
	p.Flight("UA", true, 300, 6000, 15000000)
	p.Flight("UA", true, 300, 6000, 15000000)
	p.Flight("LH", true, 300, 6000, 12000000)
	p.Flight("LH", false, 300, 6000, 13000000)
	made, err := p.Divide()
	if err != nil {
		t.Fatal(err)
	}
	if made.Is != PoolDivided {
		t.Errorf("the move was %s", made)
	}
	// The pool is 420,000.00. UA flew 3,600,000 of the 5,400,000 seat
	// kilometres: 2 parts in 3 are 280,000.00, and LH has 140,000.00. UA
	// earned 300,000.00 itself and pays 20,000.00, which LH receives.
	if p.Total() != 42000000 || p.Parts["UA"] != 28000000 || p.Parts["LH"] != 14000000 {
		t.Errorf("the pool is %d with the parts %v, want 42000000 with 28000000 and 14000000", p.Total(), p.Parts)
	}
	if p.Payments["UA"] != -2000000 || p.Payments["LH"] != 2000000 {
		t.Errorf("the payments are %v, want UA -2000000 and LH 2000000", p.Payments)
	}
	for _, v := range p.Violations() {
		t.Errorf("an invariant does not hold: %s", v)
	}
	if _, err := p.Settle(); err != nil || p.State != PoolSettled {
		t.Errorf("the pool did not settle: %v, %s", err, p.State)
	}
	// With the flight that was cancelled counted as flown, as the pool
	// was until 31 December 2026, each partner has half of 550,000.00 and
	// LH receives 25,000.00.
	old := NewPool("Atlantic", ByCapacityFlown)
	old.Flight("UA", true, 600, 6000, 30000000)
	old.Flight("LH", true, 600, 6000, 25000000)
	old.Divide()
	if old.Payments["LH"] != 2500000 {
		t.Errorf("the old pool pays LH %d, want 2500000", old.Payments["LH"])
	}
}

func TestThePartsOfAPoolAddUpToTheCent(t *testing.T) {
	p := NewPool("3 partners", ByCapacityFlown)
	p.Flight("AA", true, 100, 1000, 100001)
	p.Flight("BA", true, 100, 1000, 0)
	p.Flight("IB", true, 100, 1000, 0)
	if _, err := p.Divide(); err != nil {
		t.Fatal(err)
	}
	// 1,000.01 in 3 parts: 333.33, 333.33, and the last has 333.35.
	if p.Parts["AA"] != 33333 || p.Parts["BA"] != 33333 || p.Parts["IB"] != 33335 {
		t.Errorf("the parts are %v, want 33333, 33333 and 33335", p.Parts)
	}
	if v := p.Violations(); len(v) > 0 {
		t.Errorf("an invariant does not hold: %s", v[0])
	}
}

func TestAPoolRefusesAndItsInvariantsBreak(t *testing.T) {
	// 1 partner flew: the other cancelled each flight.
	p := NewPool("Atlantic", ByCapacityFlown)
	p.Flight("UA", true, 300, 6000, 15000000)
	p.Flight("LH", false, 300, 6000, 13000000)
	_, err := p.Divide()
	var r *Refusal
	if !errors.As(err, &r) || r.Why != "1 of the partners flew seats on its routes (UA), and a pool has 2 or more" {
		t.Errorf("a pool of 1 partner: %v", err)
	}
	if _, err := p.Settle(); !errors.As(err, &r) || r.Is != PoolOpen {
		t.Errorf("an open pool settled: %v", err)
	}
	if len(p.Flown) != 1 || p.Earned["LH"] != 0 {
		t.Errorf("the flight that was cancelled is in the pool: %v, %v", p.Flown, p.Earned)
	}
	p.Flight("LH", true, 300, 6000, 12000000)
	if _, err := p.Divide(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Divide(); !errors.As(err, &r) || r.Is != PoolDivided {
		t.Errorf("a pool was divided 2 times: %v", err)
	}
	// P1 and P2: a part that is not of the pool.
	p.Parts["LH"] += 100
	p.Payments["LH"] += 100
	if v := p.Violations(); len(v) != 2 || v[0].Law != "P1" || v[1].Law != "P2" {
		t.Errorf("a part that is 1.00 too large gives %v, want P1 and P2", v)
	}
	if _, err := p.Settle(); !errors.As(err, &r) || r.Why != "the payments add up to 100" {
		t.Errorf("a pool whose payments do not add up settled: %v", err)
	}
	p.Parts["LH"] -= 100
	p.Payments["LH"] -= 100
	// P3: a partner that flew no seat has a part.
	p.Parts["AC"], p.Parts["UA"] = 500, p.Parts["UA"]-500
	if v := p.Violations(); len(v) != 1 || v[0].Law != "P3" {
		t.Errorf("a partner with a part and no seat gives %v, want P3", v)
	}
}

func TestTheTablesOfTheShareAreSound(t *testing.T) {
	for _, m := range []*Machine{CouponMoney, VenturePool} {
		if err := m.Sound(); err != nil {
			t.Error(err)
		}
	}
	if got := fmt.Sprint(CouponMoney.Ends()); got != "[earned refunded exchanged kept]" {
		t.Errorf("the ends of the money of a coupon are %s", got)
	}
	if got := fmt.Sprint(CouponMoney.Can(MoneyUnflown)); got != "[exchange keep refund]" {
		t.Errorf("unflown money can %s", got)
	}
}

// A flight that is cancelled, brought back and cancelled again. LH400
// from Frankfurt has 12 passengers. The first cancellation moves 7 and
// leaves 5 with no flight. The flight comes back and sells 3 seats. The
// second cancellation finds 8 coupons on the flight: it moves 3 and
// leaves 5. In all the flight had 15 passengers: 10 were moved and 5
// were left, and no passenger is counted 2 times.
//
// Each passenger paid 400.00, a fee of 25.00 and 61.50 of taxes to
// Lufthansa: 486.50. 6 of those who were moved fly on LH402 and 4 on
// UA961, where the charge is 9 %. The 5 who were left have the money
// back. Lufthansa has 6 × 425.00 and 4 × 61.00, which is 2,794.00.
// United has 4 × 364.00, which is 1,456.00. The passengers paid
// 10 × 486.50 net, which is 4,865.00: the 2 revenues and 615.00 of
// taxes. LH400 did not fly, and its leg earned nothing.
func TestAFlightThatIsCancelledBroughtBackAndCancelledAgain(t *testing.T) {
	b := NewBook()
	coupon := func(id, flies, flight string) Money {
		return Money{ID: id, Issued: "LH", Flies: flies, Flight: flight, Board: "FRA", Kind: KindAdult, Value: 40000, Fee: 2500, Taxes: 6150, Charge: 900}
	}
	var on400 []string
	sell := func(n int) {
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("220-%02d/1", len(b.order)+1)
			sold(t, b, coupon(id, "LH", "0400"))
			on400 = append(on400, id)
		}
	}
	held := func() (out []string) {
		for _, id := range on400 {
			if c, _ := b.Money(id); c.State == MoneyHeld {
				out = append(out, id)
			}
		}
		return out
	}
	var moved []string
	// cancel moves the first passengers of the flight to the flights
	// given, and leaves the others. It gives how many it moved and left.
	cancel := func(to ...string) (int, int) {
		now := held()
		for i, flight := range to {
			old := now[i]
			if _, err := b.Move(old, MoneyExchange, MoneyFacts{Open: true, OwnCause: true}); err != nil {
				t.Fatal(err)
			}
			flies := "LH"
			if flight == "0961" {
				flies = "UA"
			}
			id := strings.Replace(old, "/1", "/2", 1)
			sold(t, b, coupon(id, flies, flight))
			moved = append(moved, id)
		}
		return len(to), len(now) - len(to)
	}
	check := func(when string) {
		t.Helper()
		for _, v := range b.Violations() {
			t.Errorf("%s: %s", when, v)
		}
	}
	sell(12)
	check("after the sale")
	if m, l := cancel("0402", "0402", "0402", "0402", "0961", "0961", "0961"); m != 7 || l != 5 {
		t.Fatalf("the first cancellation moved %d and left %d, want 7 and 5", m, l)
	}
	check("after the first cancellation")
	// The flight comes back: no money moves. 3 seats are sold.
	sell(3)
	if got := len(held()); got != 8 {
		t.Fatalf("the flight that came back has %d coupons, want 8: the 5 who were left and the 3 new", got)
	}
	// A passenger who was moved the first time is not moved again: the
	// first coupon is exchanged, and a second exchange is refused.
	if _, err := b.Move(on400[0], MoneyExchange, MoneyFacts{Open: true, OwnCause: true}); err == nil {
		t.Fatalf("a coupon that was exchanged was exchanged again")
	}
	if m, l := cancel("0402", "0402", "0961"); m != 3 || l != 5 {
		t.Fatalf("the second cancellation moved %d and left %d, want 3 and 5", m, l)
	}
	check("after the second cancellation")
	states := map[State]int{}
	for _, id := range on400 {
		c, _ := b.Money(id)
		states[c.State]++
	}
	if len(on400) != 15 || states[MoneyExchanged] != 10 || states[MoneyHeld] != 5 {
		t.Fatalf("the flight had %d passengers: %d moved and %d left, want 15, 10 and 5", len(on400), states[MoneyExchanged], states[MoneyHeld])
	}
	// The 5 who were left have the money back, 1 time each.
	for _, id := range held() {
		if _, err := b.Move(id, MoneyRefund, MoneyFacts{Open: true, By: "LH", OwnCause: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Move(id, MoneyRefund, MoneyFacts{Open: true, By: "LH", OwnCause: true}); err == nil {
			t.Fatalf("the coupon %s was refunded 2 times", id)
		}
	}
	// The new flights leave with the passengers.
	for _, id := range moved {
		c, _ := b.Money(id)
		if _, err := b.Move(id, MoneyEarn, MoneyFacts{Left: true, Lifted: true, Flew: c.Flies, Number: c.Flight}); err != nil {
			t.Fatal(err)
		}
	}
	check("at the end of the day")
	sums(t, b, map[string]int64{"the passenger / paid": 486500, "LH / revenue": 279400, "UA / revenue": 145600,
		"LH / taxes held": 61500, "LH / debt": 0, "UA / bill": 145600})
	if b.LegRevenue("LH400/FRA") != 0 || b.LegRevenue("LH402/FRA") != 6*42500 || b.LegRevenue("UA961/FRA") != 4*36400 {
		t.Errorf("the legs earned %d, %d and %d, want 0, %d and %d", b.LegRevenue("LH400/FRA"), b.LegRevenue("LH402/FRA"), b.LegRevenue("UA961/FRA"), 6*42500, 4*36400)
	}
}
