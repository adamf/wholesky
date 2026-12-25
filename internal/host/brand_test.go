package host

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/world"
)

// The airport knows the brand of each booking from the carrier's own
// record, by the locator that the name list has. The name list carries
// the party's seat request to check-in.
//
// The flight has 3 bookings. FLEX01 is 2 passengers in Flex with a seat
// request. BASE01 is 1 passenger in Basic. NONE01 has no brand. A
// booking on another flight of the carrier is in no table of this one.
func TestTheAirportKnowsABookingsBrand(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "UA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, Store: store.NewMem(), brands: brand.Default}
	rec := func(locator, flight, code string, names ...string) *pnr.PNR {
		r := &pnr.PNR{RecordLocator: locator, Status: pnr.StatusTicketed, CreatedAt: day, UpdatedAt: day,
			Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: "UA", FlightNum: flight, Class: "K", Brand: code, Depart: day, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: "HK", Seats: len(names)}}}
		for i, n := range names {
			r.Passengers = append(r.Passengers, pnr.Passenger{Ref: i + 1, Surname: "TEST" + locator[:4], Given: n, Title: "MR"})
		}
		return r
	}
	flex := rec("FLEX01", "0100", "FLEX", "ANN", "BOB")
	flex.SSRs = []pnr.SSR{{Code: brand.SeatRequest, Carrier: "UA", Status: "HK", Count: 2}}
	if err := tn.Store.LoadPNRs(ctx, []*pnr.PNR{flex, rec("BASE01", "0100", "BASIC", "CAL"), rec("NONE01", "0100", "", "DEE"), rec("ELSE01", "0200", "FLEX", "EVE")}, "fill"); err != nil {
		t.Fatal(err)
	}
	items, _, err := tn.nameItems(ctx, f, day)
	if err != nil || len(items) != 3 {
		t.Fatalf("%d items (%v), want 3", len(items), err)
	}
	if els := strings.Join(items["FLEX01/TESTFLEX"].name.Elements, " | "); !strings.Contains(els, ".R/RQST HK2") {
		t.Errorf("the name item of FLEX01 has %q, want the party's seat request", els)
	}
	for locator, want := range map[string]string{"FLEX01": "FLEX", "BASE01": "BASIC", "NONE01": "", "ELSE01": "", "": ""} {
		b, ok := tn.brandFor(f, &dcs.Passenger{Locator: locator})
		if ok != (want != "") || b.Code != want {
			t.Errorf("the brand of %q on the flight is %q (%v), want %q", locator, b.Code, ok, want)
		}
	}
	// A brand that the carrier's ladder does not have is no brand at the
	// airport, and neither is any brand for a carrier with no ladder.
	tn.brands = func(string) brand.Ladder { return brand.Ladder{"Y": {{Code: "MAIN"}}} }
	if _, ok := tn.brandFor(f, &dcs.Passenger{Locator: "FLEX01"}); ok {
		t.Error("a brand that is not on the ladder was found")
	}
	tn.brands = nil
	if _, ok := tn.brandFor(f, &dcs.Passenger{Locator: "FLEX01"}); ok {
		t.Error("a carrier with no ladder found a brand")
	}
}

// What a passenger's brand includes is not sold at the airport. 200
// passengers board a flight of United, each alone, each with 2 bags.
//
//   - In Basic, with a seat request on the booking of each second
//     passenger: the 100 who asked pay 22.00 for the seat, less those
//     who take a seat with more legroom, which 8.5 in 100 do. The 100 who
//     did not ask pay for no seat.
//   - In Flex: the first bag is in the price, so a passenger pays for 1
//     bag, at 55.00 in advance or 60.00 at the airport. 52 in 100 have
//     their bags free by standing, so about 96 bags pay. Boarding first
//     is in the price: none is sold.
//   - With no brand: the 96 passengers who pay for bags pay for 2 each.
func TestABrandsServicesAreNotSoldAtTheAirport(t *testing.T) {
	leg := world.Flight{Carrier: "UA", Number: "0100", From: "ORD", To: "DEN", KM: 1430, DepMin: 600, ArrMin: 760}
	flight := func(asks func(i int) bool) *dcs.Flight {
		fl := &dcs.Flight{Key: dcs.Key{Flight: "UA0100", Date: "26NOV", Board: "ORD"}}
		for i := 0; i < 200; i++ {
			p := &dcs.Passenger{ID: i + 1, Surname: fmt.Sprintf("PAX%03d", i), Given: "AMR", Party: fmt.Sprintf("P%03d", i), Locator: fmt.Sprintf("LOC%03d", i),
				Class: "K", Compartment: "Y", Status: dcs.StatusBoarded, Bags: []dcs.Bag{{Tag: "1", Weight: 20}, {Tag: "2", Weight: 20}}}
			// Each passenger has a request for a meal. It is not a request
			// for a seat.
			p.SSRs = []dcs.SSR{{Code: "VGML"}}
			if asks(i) {
				p.SSRs = append(p.SSRs, dcs.SSR{Code: brand.SeatRequest})
			}
			fl.Passengers = append(fl.Passengers, p)
		}
		return fl
	}
	l := brand.Default("UA")
	of := func(code string) func(*dcs.Passenger) (brand.Brand, bool) {
		return func(*dcs.Passenger) (brand.Brand, bool) { return l.Find(code) }
	}
	even := func(i int) bool { return i%2 == 0 }
	none := func(int) bool { return false }

	sold, units := extrasWith(leg, flight(even), false, of("BASIC"))
	if units[extras.Seat] < 84 || units[extras.Seat] > 98 || sold[extras.Seat] != int64(units[extras.Seat])*2200 {
		t.Errorf("in Basic, %d of the 100 passengers who asked paid for a seat, %d cents; want 84 to 98 at 2200", units[extras.Seat], sold[extras.Seat])
	}
	if _, u := extrasWith(leg, flight(none), false, of("BASIC")); u[extras.Seat] != 0 {
		t.Errorf("in Basic, %d passengers who did not ask paid for a seat", u[extras.Seat])
	}
	if _, u := extrasWith(leg, flight(even), false, of("MAIN")); u[extras.Seat] != 0 {
		t.Errorf("in Main, %d passengers paid for a seat that the brand has", u[extras.Seat])
	}
	plain, plainUnits := extrasOf(leg, flight(even), false)
	if plainUnits[extras.Seat] != 0 || plainUnits[extras.Bag] < 160 || plainUnits[extras.Bag] > 230 || plainUnits[extras.Bag]%2 != 0 {
		t.Errorf("with no brand, %d seats and %d bags were sold; want no seat and about 192 bags, 2 for each passenger who pays", plainUnits[extras.Seat], plainUnits[extras.Bag])
	}
	flexSold, flexUnits := extrasWith(leg, flight(even), false, of("FLEX"))
	if flexUnits[extras.Bag]*2 != plainUnits[extras.Bag] || flexSold[extras.Bag] < int64(flexUnits[extras.Bag])*5500 || flexSold[extras.Bag] > int64(flexUnits[extras.Bag])*6000 {
		t.Errorf("in Flex, %d bags were sold for %d cents, and %d with no brand; want half as many, at 5500 to 6000 each", flexUnits[extras.Bag], flexSold[extras.Bag], plainUnits[extras.Bag])
	}
	if flexUnits[extras.Priority] != 0 || flexUnits[extras.Seat] != 0 {
		t.Errorf("in Flex, %d passengers paid for boarding first and %d for a seat", flexUnits[extras.Priority], flexUnits[extras.Seat])
	}
	if plain[extras.Bag] <= flexSold[extras.Bag] {
		t.Errorf("the bags earned %d cents with no brand and %d in Flex", plain[extras.Bag], flexSold[extras.Bag])
	}
}
