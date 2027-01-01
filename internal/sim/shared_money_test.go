package sim

import (
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/dayplan"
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
