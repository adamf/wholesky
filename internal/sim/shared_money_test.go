package sim

import (
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/refdata"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/world"
)

// A partner of a joint venture that cancels a flight flew no seat on it.
// United flies Chicago to Frankfurt and back with 300 seats and earns
// 150,000 dollars on each flight. Lufthansa flies 1 such flight, which
// earns 120,000, and cancels the other, whose passengers had paid
// 130,000.
//
// The pool is the 420,000 of the 3 flights that fly. United flew 2 parts
// in 3 of the seats: its part is 280,000, it earned 300,000, and it pays
// Lufthansa 20,000.
//
// Until 31 December 2026 the pool had the seats and the fares of the
// flight that was cancelled: 550,000, half for each, and United paid
// 25,000.
func TestAPartnerThatCancelsAFlightHasNoPartOfThePoolForIt(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	fl := func(c, n, from, to string) world.Flight {
		return world.Flight{Carrier: c, Number: n, From: from, To: to, Seats: 300, KM: 6970}
	}
	cancelled := fl("LH", "0430", "FRA", "ORD")
	plan := dayplan.BuildWith(&world.Manifest{}, tuesday, nil, dayplan.Options{Calm: true, Calendar: tuesday})
	if plan.Flights == nil {
		plan.Flights = map[string]*dayplan.Flight{}
	}
	plan.Flights[dayplan.Key(cancelled)] = &dayplan.Flight{Cancelled: true}
	s := &Sim{Flights: map[string][]world.Flight{
		"UA": {fl("UA", "0906", "ORD", "FRA"), fl("UA", "0907", "FRA", "ORD")},
		"LH": {fl("LH", "0431", "ORD", "FRA"), cancelled},
	}, Ledger: revenue.New(), BookingDate: tuesday, fate: plan}
	s.airports = map[string]world.Airport{"ORD": {Country: "United States"}, "FRA": {Country: "Germany"}}
	s.econ = &economy{region: map[string]string{"ORD": refdata.NorthAmerica, "FRA": refdata.Europe}}
	s.commerce = &commerce{partners: partners.New([]string{"UA", "LH"}, nil)}
	for key, cents := range map[string]int64{
		revenue.Key("UA", "0906", "ORD"): 150_000_00, revenue.Key("UA", "0907", "FRA"): 150_000_00,
		revenue.Key("LH", "0431", "ORD"): 120_000_00, revenue.Key("LH", "0430", "FRA"): 130_000_00,
	} {
		s.Ledger.Add(key, cents)
	}
	pool, views := s.pooled()
	if pool["UA"] != -20_000_00 || pool["LH"] != 20_000_00 {
		t.Errorf("United receives %d and Lufthansa %d, want -2000000 and 2000000", pool["UA"], pool["LH"])
	}
	if len(views) != 1 || views[0].Pool != 420_000_00 || views[0].Agreement != "by the capacity that was flown" {
		t.Errorf("the ventures: %+v, want 1 pool of 42000000 by the capacity that was flown", views)
	}
	// Lufthansa cancels its other flight also: 1 partner flies, and the
	// venture has no pool today.
	plan.Flights[dayplan.Key(fl("LH", "0431", "ORD", "FRA"))] = &dayplan.Flight{Cancelled: true}
	s.commerce.pool = nil
	if pool, views := s.pooled(); len(pool) != 0 || len(views) != 0 {
		t.Errorf("with 1 partner that flies the pool is %v, %+v", pool, views)
	}
}

// A seat that United sells as UA8840 on Lufthansa's LH400 is a passenger
// and a fare of LH400. The fare is 400.00, and United keeps the charge
// that the 2 carriers have for a codeshare.
func TestACodeshareUnderAnotherNumberIsOnTheFlightThatFlies(t *testing.T) {
	lh400 := world.Flight{Carrier: "LH", Number: "0400", From: "FRA", To: "ORD", Seats: 300, KM: 6970, Marketing: "UA", MarketingNumber: "8840"}
	m := &world.Manifest{Flights: []world.Flight{lh400}}
	s := &Sim{Flights: map[string][]world.Flight{"LH": {lh400}}, Ledger: revenue.New()}
	s.Ledger.Charge = func(ticketed, flown string) int { return partners.CodeshareCharge }
	s.Ledger.Flight = operatingFlights(m)
	s.Ledger.Record(&pnr.PNR{
		RecordLocator: "UAUAUA",
		Passengers:    []pnr.Passenger{{Ref: 1, Type: pnr.PaxAdult}},
		Segments:      []pnr.Segment{{Type: pnr.SegmentAir, Carrier: "UA", OperatingCarrier: "LH", FlightNum: "8840", Board: "FRA", Off: "ORD"}},
		Pricing:       &pnr.Pricing{Currency: "USD", Base: 40000, Total: 40000, Passengers: []pnr.PassengerPricing{{Ref: 1, Segments: []int64{40000}}}},
	})
	want := int64(40000) - 40000*int64(partners.CodeshareCharge)/10000
	if got := s.legRevenue(lh400); got != want {
		t.Errorf("LH400 has %d of the seat that United sold, want %d", got, want)
	}
	if got := s.legSeats(lh400); got != 1 {
		t.Errorf("LH400 has %d passengers, want 1", got)
	}
	if op, n, ok := operatingFlights(m)("LH", "0400", "FRA"); ok {
		t.Errorf("LH400 under its own number is given as %s%s", op, n)
	}
}

// A carrier that flies passengers whom another carrier moved to it has
// their fares, less the charge that the first carrier keeps. The book is
// the one of bookCancelledDay: BA0100 has 13 passengers at 150.00 each.
//
// BA cancels BA0100. After the first pass 5 of BA's own are left with no
// seat, and BA gives their 750.00 back. Then the seat allows any carrier,
// and LH takes the 5 on LH0902. LH is no partner of BA: BA keeps the
// interline charge of 9 per cent, 67.50, and LH bills BA 682.50.
//
// So the second pass changes the day of BA by 750.00 of refunds that it
// does not pay, less the 682.50 that it pays LH: 67.50 more. LH has
// 682.50 more. The 2 carriers together have the 750.00 of the 5
// passengers, who now fly.
//
// Until 31 December 2026 BA had the cost and LH had nothing: the 2
// together had 67.50 more, and 682.50 left the world.
func TestTheCarrierThatFliesAMovedPassengerHasTheFare(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, dead := s.Tenants["BA"], by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	w := seatWorld{s}
	day := func() (baNet, lhNet, lhRevenue, lhCarried int64) {
		// The bills of the day are worked out again every 10 seconds.
		s.commerce.carriedMu.Lock()
		s.commerce.carriedAt = time.Time{}
		s.commerce.carriedMu.Unlock()
		b, l := w.scoreAt("BA", 540), w.scoreAt("LH", 540)
		return b.Revenue - b.Cost, l.Revenue - l.Cost, l.Revenue, l.Sales.Carried
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	passOver(t, ba, dead, 1)
	ba1, lh1, rev1, carried1 := day()
	if carried1 != 0 {
		t.Fatalf("before LH flies a passenger of BA it has billed %d", carried1)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Flight: "BA0100", Board: "XAA", Policy: "any"}); err != nil {
		t.Fatal(err)
	}
	if r := passOver(t, ba, dead, 2); r.ByKind[kindOther] != 5 || r.Left != 0 {
		t.Fatalf("after any carrier was allowed: %+v, want 5 on another airline and none left", r)
	}
	ba2, lh2, rev2, carried2 := day()
	if got := w.scoreAt("BA", 540).Costs[costOtherCarriers]; got != 68250 || carried2 != 68250 {
		t.Errorf("BA pays %d for seats on other carriers and LH has billed %d, want 68250 and 68250", got, carried2)
	}
	if rev2-rev1 != 68250 || lh2-lh1 != 68250 {
		t.Errorf("the day of LH changed by %d of revenue and %d in all, want 68250 and 68250", rev2-rev1, lh2-lh1)
	}
	if ba2-ba1 != 6750 {
		t.Errorf("the day of BA changed by %d, want 6750: 75000 of refunds less, and 68250 to LH", ba2-ba1)
	}
	if sum := (ba2 + lh2) - (ba1 + lh1); sum != 75000 {
		t.Errorf("the 2 carriers together have %d more, want the 75000 of the 5 passengers who now fly", sum)
	}
	// BA puts the flight back. The 5 stay on LH0902: BA still pays for
	// their seats, and LH still has the money.
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reinstate", Flight: "BA0100", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	_, _, _, carried3 := day()
	if got := w.scoreAt("BA", 540).Costs[costOtherCarriers]; got != 68250 || carried3 != 68250 {
		t.Errorf("after BA0100 came back BA pays %d and LH has billed %d, want 68250 and 68250", got, carried3)
	}
}

// A carrier that flies a party of a delayed flight of another carrier has
// its fares, less the charge. The book and the delay are those of
// TestAPartyOfADelayedFlightGoesToAnotherCarrier: J takes 4 seats of
// LH0902, their share of the fares is 600.00, BA keeps 9 per cent and
// pays LH 546.00.
func TestTheCarrierThatFliesAPartyOfADelayedFlightHasTheFare(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	b := bookDelayed(ctx, t)
	s, ba, late := b.s, b.ba, b.by["BA0100"]
	w := seatWorld{s}
	before := w.scoreAt("LH", 360)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Policy: host.ReaccomAny}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0100", Board: "XAA", Minutes: 200}); err != nil {
		t.Fatal(err)
	}
	if d := delayEnds(t, ba, late); d.ByKind[kindOther] != 4 {
		t.Fatalf("at 06:00 under the policy any: %+v, want 4 on another airline", d)
	}
	until(func() bool {
		s.commerce.carriedMu.Lock()
		s.commerce.carriedAt = time.Time{}
		s.commerce.carriedMu.Unlock()
		return w.scoreAt("BA", 360).Costs[costOtherCarriers] == 54600 && w.scoreAt("LH", 360).Sales.Carried == 54600
	})
	s.commerce.carriedMu.Lock()
	s.commerce.carriedAt = time.Time{}
	s.commerce.carriedMu.Unlock()
	paid, after := w.scoreAt("BA", 360).Costs[costOtherCarriers], w.scoreAt("LH", 360)
	if paid != 54600 || after.Sales.Carried != 54600 || after.Revenue-before.Revenue != 54600 {
		t.Errorf("BA pays %d, LH has billed %d and has %d more revenue, want 54600 each", paid, after.Sales.Carried, after.Revenue-before.Revenue)
	}
}

// The world gives the advance sales the fares of children by the kind of
// market: Chicago to Denver has the fares of the United States, and a
// trip with 1 airport in another country the international fares.
func TestTheWorldGivesTheFillTheFaresOfChildrenByTheMarket(t *testing.T) {
	s := &Sim{}
	s.airports = map[string]world.Airport{"ORD": {Country: "United States"}, "DEN": {Country: "United States"}, "YYZ": {Country: "Canada"}}
	rule := s.fillOptions(0).KindRule
	if rule == nil {
		t.Fatal("the options of the fill have no rule for the fares of children")
	}
	home := []world.Flight{{From: "ORD", To: "DEN"}}
	abroad := []world.Flight{{From: "ORD", To: "DEN"}, {From: "DEN", To: "YYZ"}}
	if got := rule(home); got.Child != 1 || got.LapInfant != 0 {
		t.Errorf("Chicago to Denver: a child pays %.2f and an infant on a lap %.2f of the adult's fare, want 1 and 0", got.Child, got.LapInfant)
	}
	if got := rule(abroad); got.Child != 0.75 || got.LapInfant != 0.10 {
		t.Errorf("Chicago to Toronto over Denver: a child pays %.2f and an infant on a lap %.2f, want 0.75 and 0.10", got.Child, got.LapInfant)
	}
	if got := rule(nil); got.Child != 0.75 {
		t.Errorf("a trip with no flight has the child at %.2f, want the 0.75 of an international trip", got.Child)
	}
}
