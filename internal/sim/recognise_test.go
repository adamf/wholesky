package sim

import (
	"context"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/revenue"
)

// A fare is revenue when its flight leaves. BA has 4,000,000 cents of
// fares for the day: 1,000,000 on BA0098, which leaves at 0800, 800,000 on
// BA0100 at 1000, 1,200,000 on BA0102 at 1200 and 1,000,000 on BA0304 at
// 1820. Its sales cost 80,000 cents in distribution and 100,000 in card
// fees. It kept 200,000 on coupons that partners flew, and a joint venture
// paid it 400,000 from its pool.
//
// At 0640 nothing has left: no revenue, and 4,000,000 sold for flights
// still to leave. At 0820 BA0098 has left: 1,000,000, a quarter of the
// day's fares, and so a quarter of each cost of selling, of what was kept
// and of the pool: 20,000, 25,000, 50,000 and 100,000. BA0100 is then
// cancelled, and its fares are counted when it is cancelled: 1,800,000 of
// 4,000,000 is 0.45, which is 36,000, 45,000, 90,000 and 180,000. At 1210
// BA0102 has left: 3,000,000, three quarters. At the end of the day all
// 4,000,000 is revenue with the 200,000 and the 400,000, as it was before
// fares were counted by the flight.
func TestAFareIsRevenueWhenItsFlightLeaves(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	w := seatWorld{s}
	fares := map[string]int64{"BA0098": 1_000_000, "BA0100": 800_000, "BA0102": 1_200_000, "BA0304": 1_000_000}
	s.revenueMu.Lock()
	if s.revenueFeed == nil {
		s.revenueFeed = map[string]int64{}
	}
	if s.accountFeed == nil {
		s.accountFeed = map[string]revenue.Account{}
	}
	for _, f := range s.Flights["BA"] {
		s.revenueFeed[revenue.Key(f.Carrier, f.Number, f.From)] = fares[f.Carrier+f.Number]
	}
	s.accountFeed["BA"] = revenue.Account{System: 40_000, Commission: 20_000, Own: 20_000, Payment: 100_000, Kept: 200_000}
	s.revenueMu.Unlock()
	check := func(when string, pos float64, revenue, unflown, distribution, card int64) {
		t.Helper()
		// The pool is worked out once in 10 seconds, and this is its
		// last result.
		s.commerce.poolMu.Lock()
		s.commerce.pool, s.commerce.poolAt = map[string]int64{"BA": 400_000}, time.Now()
		s.commerce.poolMu.Unlock()
		sc := w.scoreAt("BA", pos)
		if sc.Sales.Pooled != 400_000 || sc.Sales.Kept != 200_000 {
			t.Errorf("%s: the sales show %d from the pool and %d kept, want all of each: 400000 and 200000", when, sc.Sales.Pooled, sc.Sales.Kept)
		}
		if sc.Revenue != revenue || sc.Unflown != unflown || sc.Costs["distribution"] != distribution || sc.Costs["card fees"] != card {
			t.Errorf("%s: revenue %d, sold for flights still to leave %d, distribution %d, card fees %d; want %d, %d, %d, %d",
				when, sc.Revenue, sc.Unflown, sc.Costs["distribution"], sc.Costs["card fees"], revenue, unflown, distribution, card)
		}
	}
	check("at 0640", 400, 0, 4_000_000, 0, 0)
	check("at 0820", 500, 1_000_000+50_000+100_000, 3_000_000, 20_000, 25_000)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	passOver(t, s.Tenants["BA"], by["BA0100"], 1)
	check("at 0820 with BA0100 cancelled", 500, 1_800_000+90_000+180_000, 2_200_000, 36_000, 45_000)
	check("at 1210", 730, 3_000_000+150_000+300_000, 1_000_000, 60_000, 75_000)
	check("at the end of the day", dayEnd, 4_000_000+200_000+400_000, 0, 80_000, 100_000)
}
