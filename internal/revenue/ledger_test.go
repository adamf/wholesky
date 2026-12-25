package revenue

import (
	"testing"

	"github.com/adamf/jetway/pkg/pnr"
)

// The coupons that a carrier flies are counted by the brand of their
// fare. A record of 2 passengers has 2 segments: Delta flies the first in
// Flex, and SkyWest flies the second for Delta in Basic. The fares of the
// first segment are 400.00 and 300.00. Those of the second are 100.00
// and 80.00, and Delta keeps 7 per cent of them. A record with no brand
// is in no brand. A cancellation takes the record's coupons out again.
func TestLedgerCountsCouponsByBrand(t *testing.T) {
	l := New()
	l.Charge = func(ticketed, flown string) int { return 700 }
	r := &pnr.PNR{
		RecordLocator: "BRAND1",
		Segments: []pnr.Segment{
			{Type: pnr.SegmentAir, Carrier: "DL", FlightNum: "0100", Board: "SEA", Off: "ATL", Brand: "FLEX"},
			{Type: pnr.SegmentAir, Carrier: "DL", OperatingCarrier: "OO", FlightNum: "3991", Board: "ATL", Off: "CHA", Brand: "BASIC"},
		},
		Pricing: &pnr.Pricing{Currency: "USD", Base: 88000, Total: 88000, Passengers: []pnr.PassengerPricing{
			{Ref: 1, Segments: []int64{40000, 10000}, Total: 50000},
			{Ref: 2, Segments: []int64{30000, 8000}, Total: 38000},
		}},
	}
	l.Record(r)
	l.Record(&pnr.PNR{RecordLocator: "PLAIN1",
		Segments: []pnr.Segment{{Type: pnr.SegmentAir, Carrier: "DL", FlightNum: "0100", Board: "SEA", Off: "ATL"}},
		Pricing:  &pnr.Pricing{Currency: "USD", Base: 20000, Total: 20000, Passengers: []pnr.PassengerPricing{{Ref: 1, Segments: []int64{20000}, Total: 20000}}}})
	dl, oo := l.AccountOf("DL"), l.AccountOf("OO")
	if got := dl.Brands; len(got) != 1 || got["FLEX"] != (Brand{Passengers: 2, Fares: 70000}) {
		t.Errorf("Delta's coupons by brand: %+v, want 2 passengers and 70000 cents in FLEX", got)
	}
	if got := oo.Brands; len(got) != 1 || got["BASIC"] != (Brand{Passengers: 2, Fares: 18000 - 1260}) {
		t.Errorf("SkyWest's coupons by brand: %+v, want 2 passengers and 16740 cents in BASIC", got)
	}
	// The account that is read is a copy, and the gathered accounts have
	// the brands too.
	dl.Brands["FLEX"] = Brand{}
	if got := l.AccountOf("DL").Brands["FLEX"].Passengers; got != 2 {
		t.Errorf("a change to an account that was read changed the ledger: %d passengers", got)
	}
	all := l.Accounts()
	if got := all["OO"].Brands["BASIC"].Passengers; got != 2 {
		t.Errorf("the gathered accounts have %d passengers of SkyWest in BASIC", got)
	}
	all["OO"].Brands["BASIC"] = Brand{}
	if got := l.AccountOf("OO").Brands["BASIC"].Passengers; got != 2 {
		t.Errorf("a change to the gathered accounts changed the ledger: %d passengers", got)
	}
	var sum Account
	sum.Merge(l.AccountOf("DL"))
	sum.Merge(l.AccountOf("DL"))
	if got := sum.Brands["FLEX"]; got != (Brand{Passengers: 4, Fares: 140000}) {
		t.Errorf("2 machines' accounts add up to %+v in FLEX", got)
	}
	if !l.Reverse("BRAND1") {
		t.Fatal("the record was not in the ledger")
	}
	if dl, oo = l.AccountOf("DL"), l.AccountOf("OO"); dl.Brands["FLEX"] != (Brand{}) || oo.Brands["BASIC"] != (Brand{}) {
		t.Errorf("after the cancellation the brands hold %+v and %+v", dl.Brands, oo.Brands)
	}
}

// A record's fare goes to the legs that fly it and its taxes to nobody:
// they are the government's. A coupon one carrier flies on another's
// ticket is worth its share less the charge the two agreed, which the
// ticketing carrier keeps. A cancellation takes the money back out and
// leaves the booking fee paid.
func TestLedgerCreditsLegsWithTheirShare(t *testing.T) {
	l := New()
	l.Charge = func(ticketed, flown string) int { return 700 }
	l.Sale = func(r *pnr.PNR, ticketing string, segments int, fare, paid int64) Cost {
		return Cost{System: 230 * int64(segments), Payment: paid * 2 / 100, Own: 25, Commission: 600,
			Agent: "12345675", Incentive: 115 * int64(segments), Fee: 1500}
	}
	r := &pnr.PNR{
		RecordLocator: "ABC123",
		Origin:        pnr.Origin{Channel: "tmc"},
		Segments: []pnr.Segment{
			{Type: pnr.SegmentAir, Carrier: "DL", OperatingCarrier: "OO", FlightNum: "3991", Board: "SFO", Off: "SEA"},
			{Type: pnr.SegmentAir, Carrier: "DL", FlightNum: "0100", Board: "SEA", Off: "ATL"},
		},
		Pricing: &pnr.Pricing{Currency: "USD", Base: 55000, Taxes: 5000, CarrierFees: 1000, Total: 60000, Passengers: []pnr.PassengerPricing{
			{Ref: 1, Segments: []int64{20000, 30000}, Taxes: 4000, Total: 54000},
			{Ref: 2, Segments: []int64{2000, 3000}, Taxes: 1000, Total: 6000},
		}},
	}
	l.Record(r)
	// The marketed leg is credited to the operator that flies it, less
	// Delta's seven per cent.
	if got := l.Sum([]string{Key("OO", "3991", "SFO")}); got != 22000-1540 {
		t.Errorf("OO3991 share: %d", got)
	}
	// Delta's own leg: its fare and its half of the surcharge.
	if got := l.Sum([]string{Key("DL", "100", "SEA")}); got != 33000+500 {
		t.Errorf("DL100 share: %d", got)
	}
	if l.Sum([]string{Key("DL", "3991", "SFO")}) != 0 {
		t.Error("the marketed key should hold nothing")
	}
	dl, oo := l.AccountOf("DL"), l.AccountOf("OO")
	if dl.Flown != 33000 || dl.Kept != 1540+500 || dl.Fees != 1000 || dl.Taxes != 4000 || dl.Tickets != 2 || dl.Channels["tmc"] != 2 {
		t.Errorf("Delta's account: %+v", dl)
	}
	if dl.System != 230*4 || dl.Payment != 1200 || dl.Distribution() != 920+1200+25+600 {
		t.Errorf("what the sale cost Delta: %+v", dl)
	}
	// The agency that sold it: two tickets, the fare, half the booking
	// fee from its distribution system, Delta's commission, and its own
	// fee from each traveller.
	ag := l.Agents()["12345675"]
	if ag.Tickets != 2 || ag.Sales != 56000 || ag.Incentive != 460 || ag.Commission != 600 || ag.Fees != 3000 || ag.Income() != 4060 || ag.Carriers["DL"] != 2 {
		t.Errorf("the agency's account: %+v", ag)
	}
	if oo.Flown != 22000-1540 || oo.Paid != 1540 || oo.Tickets != 0 {
		t.Errorf("the operator's account: %+v", oo)
	}
	l.Record(r) // the same record again adds nothing
	l.Record(&pnr.PNR{Segments: r.Segments})
	if l.AccountOf("DL").Flown != 33000 {
		t.Error("a record counted twice, or an unpriced record counted")
	}
	// A return on another date is not today's revenue.
	l2 := New()
	l2.Wire = "26NOV"
	rt := *r
	rt.RecordLocator = "RT0001"
	rt.Segments = []pnr.Segment{
		{Type: pnr.SegmentAir, Carrier: "DL", FlightNum: "0100", Board: "SEA", Off: "ATL", WireDate: "26NOV"},
		{Type: pnr.SegmentAir, Carrier: "DL", FlightNum: "0101", Board: "ATL", Off: "SEA", WireDate: "03DEC"},
	}
	l2.Record(&rt)
	if l2.Sum([]string{Key("DL", "100", "SEA")}) != 22000+500 || l2.Sum([]string{Key("DL", "101", "ATL")}) != 0 {
		t.Errorf("flown today %d, the return %d", l2.Sum([]string{Key("DL", "100", "SEA")}), l2.Sum([]string{Key("DL", "101", "ATL")}))
	}
	// Cancelled: the fare goes back, the booking fee does not.
	if !l.Reverse("ABC123") || l.Reverse("ABC123") {
		t.Fatal("a record reverses once")
	}
	dl = l.AccountOf("DL")
	if l.Total() != 0 || dl.Flown != 0 || dl.Kept != 0 || dl.Tickets != 0 || dl.Payment != 0 || dl.System != 920 || dl.Own != 25 || l.Seats([]string{Key("DL", "100", "SEA")}) != 0 {
		t.Errorf("after the cancellation: total %d, Delta %+v", l.Total(), dl)
	}
	// The agency gives back the commission and its fee with the fare, and
	// keeps what the distribution system paid it for the booking.
	if ag := l.Agents()["12345675"]; ag.Tickets != 0 || ag.Sales != 0 || ag.Commission != 0 || ag.Fees != 0 || ag.Incentive != 460 {
		t.Errorf("the agency after the cancellation: %+v", ag)
	}
}

// What the miles of an award are in a carrier's accounts is revenue of
// the leg that the award flies, under its own name. A member flies
// DL0100 from Seattle on an award of 18,300 miles, which are 151.89. The
// leg has 151.89, the ledger's total has it, and Delta's account has it
// as awards and not as a fare that it kept. An award of nothing changes
// nothing. 2 machines' accounts add up.
func TestWhatAnAwardsMilesAreIsRevenueOfTheLeg(t *testing.T) {
	l := New()
	l.Keep("DL", "0100", "SEA", 4000)
	l.Award("dl", "0100", "SEA", 15189)
	l.Award("DL", "200", "ATL", 0)
	leg := Key("DL", "0100", "SEA")
	if got := l.Total(); got != 19189 || l.Sum([]string{leg}) != 19189 {
		t.Errorf("the ledger has %d cents and the leg %d; want 19189 for each", got, l.Sum([]string{leg}))
	}
	if dl := l.AccountOf("DL"); dl.Awards != 15189 || dl.Forfeited != 4000 {
		t.Errorf("Delta's account has %d cents of awards and %d of kept fares; want 15189 and 4000", dl.Awards, dl.Forfeited)
	}
	var both Account
	both.Merge(l.AccountOf("DL"))
	both.Merge(l.AccountOf("DL"))
	if both.Awards != 30378 {
		t.Errorf("2 accounts with 15189 cents of awards each add up to %d", both.Awards)
	}
}

// The fare that a carrier kept of a booking that was cancelled before
// the day is revenue of the leg, and no passenger flies for it.
//
// A record of 1 passenger puts 20,000 cents on DL100 from SEA. The
// carrier kept 15,000 cents of a cancelled booking on the same leg, and
// 4,000 on DL200 from ATL. The first leg has 35,000 cents and 1
// passenger. The second has 4,000 and none. The ledger has 39,000 in
// all, and Delta's account has 19,000 of kept fares and 1 ticket.
func TestAFareKeptOfACancelledBookingIsRevenueOfTheLeg(t *testing.T) {
	l := New()
	l.Load(&pnr.PNR{
		RecordLocator: "ABC123",
		Passengers:    []pnr.Passenger{{Ref: 1, Surname: "ONE"}},
		Segments:      []pnr.Segment{{Type: pnr.SegmentAir, Carrier: "DL", FlightNum: "0100", Board: "SEA", Off: "ATL", Seats: 1}},
		Pricing:       &pnr.Pricing{Currency: "USD", Base: 20000, Total: 20000, Passengers: []pnr.PassengerPricing{{Ref: 1, Segments: []int64{20000}, Total: 20000}}},
	})
	l.Keep("dl", "0100", "SEA", 15000)
	l.Keep("DL", "200", "ATL", 4000)
	l.Keep("DL", "300", "ATL", 0)
	first, second := Key("DL", "100", "SEA"), Key("DL", "200", "ATL")
	if l.Sum([]string{first}) != 35000 || l.Sum([]string{second}) != 4000 || l.Total() != 39000 {
		t.Errorf("the legs have %d and %d cents and the ledger %d; want 35000, 4000 and 39000", l.Sum([]string{first}), l.Sum([]string{second}), l.Total())
	}
	if l.Seats([]string{first}) != 1 || l.Seats([]string{second}) != 0 {
		t.Errorf("the legs have %d and %d passengers; want 1 and 0", l.Seats([]string{first}), l.Seats([]string{second}))
	}
	if dl := l.AccountOf("DL"); dl.Forfeited != 19000 || dl.Tickets != 1 || dl.Flown != 20000 {
		t.Errorf("Delta's account has %d cents of kept fares, %d tickets and %d flown; want 19000, 1 and 20000", dl.Forfeited, dl.Tickets, dl.Flown)
	}
	// Another machine's account is added whole.
	var sum Account
	sum.Merge(l.AccountOf("DL"))
	sum.Merge(l.AccountOf("DL"))
	if sum.Forfeited != 38000 {
		t.Errorf("2 accounts with 19000 cents of kept fares each add up to %d", sum.Forfeited)
	}
}
