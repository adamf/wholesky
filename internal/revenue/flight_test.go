package revenue

import (
	"testing"

	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"
)

// A flight has 1 name in the ledger, whatever number a seat of it was
// sold under. Lufthansa flies LH400 from Frankfurt, and United sells it
// as UA8840. An adult and a child buy UA8840 and then United's own UA907.
// The fares of the first segment are 400.00 and 300.00, and United keeps
// 9 per cent of them: 63.00. Lufthansa has 637.00 on LH400. A passenger
// who bought LH400 from Lufthansa for 425.00 is on the same leg.
//
// Until 31 December 2026 the 637.00 was on a leg LH8840 from Frankfurt,
// which no flight has: the scorecard of Lufthansa, the load of LH400 and
// the pool of the joint venture did not have it.
func TestACouponSoldUnderAMarketingNumberIsOnTheLegThatFlies(t *testing.T) {
	l := New()
	l.Charge = func(ticketed, flown string) int { return 900 }
	// The world gives the ledger the carrier that flies, as before, and
	// now the flight.
	l.Resolve = func(carrier, number, board string) (string, bool) {
		return "LH", carrier == "UA" && number == "8840"
	}
	l.Flight = func(carrier, number, board string) (string, string, bool) {
		return "LH", "0400", carrier == "UA" && number == "8840" && board == "FRA"
	}
	l.Record(&pnr.PNR{
		RecordLocator: "UAUAUA",
		Passengers:    []pnr.Passenger{{Ref: 1, Type: pnr.PaxAdult}, {Ref: 2, Type: pnr.PaxChild}},
		Segments: []pnr.Segment{
			{Type: pnr.SegmentAir, Carrier: "UA", OperatingCarrier: "LH", FlightNum: "8840", Board: "FRA", Off: "ORD"},
			{Type: pnr.SegmentAir, Carrier: "UA", FlightNum: "0907", Board: "ORD", Off: "DEN"},
		},
		Pricing: &pnr.Pricing{Currency: "USD", Base: 122500, Taxes: 9000, CarrierFees: 1000, Total: 131500, Passengers: []pnr.PassengerPricing{
			{Ref: 1, Segments: []int64{40000, 30000}}, {Ref: 2, Segments: []int64{30000, 22500}},
		}},
	})
	l.Record(&pnr.PNR{
		RecordLocator: "LHLHLH",
		Passengers:    []pnr.Passenger{{Ref: 1, Type: pnr.PaxAdult}},
		Segments:      []pnr.Segment{{Type: pnr.SegmentAir, Carrier: "LH", FlightNum: "0400", Board: "FRA", Off: "ORD"}},
		Pricing:       &pnr.Pricing{Currency: "USD", Base: 42500, Total: 42500, Passengers: []pnr.PassengerPricing{{Ref: 1, Segments: []int64{42500}}}},
	})
	flies, sold := Key("LH", "0400", "FRA"), Key("LH", "8840", "FRA")
	if got := l.Sum([]string{flies}); got != 63700+42500 {
		t.Errorf("LH400 from FRA has %d, want %d: 637.00 of the 2 passengers whom United sold, and 425.00 of its own", got, 63700+42500)
	}
	if got := l.Seats([]string{flies}); got != 3 {
		t.Errorf("LH400 from FRA has %d passengers, want 3", got)
	}
	if money, seats := l.Sum([]string{sold, Key("UA", "8840", "FRA")}), l.Seats([]string{sold, Key("UA", "8840", "FRA")}); money != 0 || seats != 0 {
		t.Errorf("a leg that no flight has holds %d and %d passengers", money, seats)
	}
	// United's own leg has its fares and its half of the fee.
	if got := l.Sum([]string{Key("UA", "0907", "ORD")}); got != 52500+500 {
		t.Errorf("UA907 from ORD has %d, want %d", got, 52500+500)
	}
	if lh, ua := l.AccountOf("LH"), l.AccountOf("UA"); lh.Flown != 63700+42500 || ua.Kept != 6300+500 || ua.Flown != 52500 {
		t.Errorf("the accounts: Lufthansa flew %d, United kept %d and flew %d", lh.Flown, ua.Kept, ua.Flown)
	}
	// A total that a store gives by the number that was sold is on the
	// same leg.
	l.Fill([]store.LegRevenue{{Carrier: "UA", FlightNum: "8840", Board: "FRA", Cents: 100}})
	if got := l.Sum([]string{flies}); got != 63700+42500+100 {
		t.Errorf("after a store's total LH400 from FRA has %d, want %d", got, 63700+42500+100)
	}
	// A world that knows the carrier that flies and not its number gives
	// no flight: the leg then has the number that was sold, as before.
	half := New()
	half.Flight = func(carrier, number, board string) (string, string, bool) { return "LH", "", true }
	half.Add(half.key("UA", "8840", "FRA"), 100)
	if got := half.Sum([]string{Key("UA", "8840", "FRA")}); got != 100 {
		t.Errorf("a flight with no number moved the money: the leg that was sold has %d, want 100", got)
	}
	// The record comes out again from the leg that flies.
	if !l.Reverse("UAUAUA") || l.Sum([]string{flies}) != 42500+100 || l.Seats([]string{flies}) != 1 {
		t.Errorf("after the cancellation LH400 from FRA has %d and %d passengers", l.Sum([]string{flies}), l.Seats([]string{flies}))
	}
}
