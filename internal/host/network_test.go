package host

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/inventory"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The programme over one connecting point: a wide-open feeder into a
// nearly-full trunk. The trunk's capacity binds, so its last seat carries
// a price; the feeder has room for everyone and prices at nothing.
func TestNetworkProgrammePricesTheBindingLeg(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{
		Carriers: []world.Carrier{{Designator: "BA", Hub: "LHR", TTYAddress: "LONRMBA"}},
		Flights: []world.Flight{
			{Carrier: "BA", Number: "1390", From: "MAN", To: "LHR", DepMin: 700, ArrMin: 760, KM: 250},
			{Carrier: "BA", Number: "0117", From: "LHR", To: "JFK", DepMin: 800, ArrMin: 1300, KM: 5550},
		},
	}
	cap := func(carrier, flightNum, wireDate, board string) (map[string]int, bool) {
		switch board {
		case "MAN":
			return map[string]int{"Y": 150}, true
		case "LHR":
			return map[string]int{"Y": 6}, true
		}
		return nil, false
	}
	st := store.NewMem()
	for i := 0; i < 30; i++ {
		rec := &pnr.PNR{RecordLocator: "CNX" + string(rune('A'+i%26)) + string(rune('A'+i/26)), Status: pnr.StatusTicketed,
			Passengers: []pnr.Passenger{{Ref: 1, Surname: "THRU", Given: "A"}},
			Segments: []pnr.Segment{
				{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "1390", WireDate: "26NOV", Board: "MAN", Off: "LHR", Class: "M", Status: "HK", Seats: 1},
				{Ref: 2, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0117", WireDate: "26NOV", Board: "LHR", Off: "JFK", Class: "M", Status: "HK", Seats: 1}},
			Pricing: &pnr.Pricing{Currency: "USD", Base: 20000, Total: 20000, Passengers: []pnr.PassengerPricing{{Ref: 1, Segments: []int64{5000, 15000}}}}}
		if err := st.CreatePNR(ctx, rec, nil); err != nil {
			t.Fatal(err)
		}
	}
	tn := &Tenant{Carrier: m.Carriers[0], Store: st, Inventory: inventory.New("BA", cap), flights: m.Flights, capacity: cap,
		tariff: tariff.FromManifest(m), dayPos: func() float64 { return 600 }, bookingDate: day, net: &networkRM{},
		log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := tn.solveNetwork(ctx); err != nil {
		t.Fatal(err)
	}
	ns := tn.Network()
	if ns.Hubs != 1 || ns.Legs != 2 || ns.Products < 3 {
		t.Fatalf("status %+v", ns)
	}
	trunk, ok := tn.BidPrice("BA", "0117", "26NOV", "LHR", "Y")
	if !ok || trunk <= 0 {
		t.Errorf("the six-seat trunk's last seat is worth something: %v %v", trunk, ok)
	}
	feeder, ok := tn.BidPrice("BA", "1390", "26NOV", "MAN", "Y")
	if !ok || feeder != 0 {
		t.Errorf("the empty feeder prices at nothing: %v %v", feeder, ok)
	}
	if _, ok := tn.BidPrice("BA", "0117", "26NOV", "LHR", "C"); ok {
		t.Error("a cabin the programme did not price falls back to the ladder")
	}
	// A leg outside the window is left to its ladder.
	tn.dayPos = func() float64 { return 100 }
	if err := tn.solveNetwork(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := tn.BidPrice("BA", "0117", "26NOV", "LHR", "Y"); ok {
		t.Error("a leg departing outside the window is not priced")
	}
}

// The programme of the day has each cabin apart. The feeder has 8 seats
// in business and 150 in the main cabin. The trunk has 2 in business and
// 6 in the main cabin. The clock is at 10:00, and the feeder leaves at
// 11:40: 100 of its 700 minutes are left.
//
//   - 30 passengers connect in class J. What is still to come is 30
//     times 100/700 divided by 600/700, which is 5 passengers. The trunk
//     has 2 seats in business, so its seat in business has a price. The
//     feeder has 8, and its seat in business has a price of nothing.
//     No trip is in the main cabin, so the main cabin has no programme.
//   - 30 more passengers connect in class M. The main cabin of the trunk
//     has a price, as in the test above. The prices of business are the
//     same to the cent: the cabins share no seat.
//   - The price of the main cabin is the same with the passengers of
//     class J and with none.
//   - A passenger in class J on the feeder and class M on the trunk sits
//     in 2 cabins. That trip is in no programme.
func TestNetworkProgrammeOfTheDayHasEachCabin(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{
		Carriers: []world.Carrier{{Designator: "BA", Hub: "LHR", TTYAddress: "LONRMBA"}},
		Flights: []world.Flight{
			{Carrier: "BA", Number: "1390", From: "MAN", To: "LHR", DepMin: 700, ArrMin: 760, KM: 250},
			{Carrier: "BA", Number: "0117", From: "LHR", To: "JFK", DepMin: 800, ArrMin: 1300, KM: 5550},
		},
	}
	trunkMain := 6
	cap := func(carrier, flightNum, wireDate, board string) (map[string]int, bool) {
		switch board {
		case "MAN":
			return map[string]int{"C": 8, "Y": 150}, true
		case "LHR":
			return map[string]int{"C": 2, "Y": trunkMain}, true
		}
		return nil, false
	}
	// solve books n passengers in each pair of classes on the 2 legs and
	// solves the programme.
	solve := func(n int, pairs ...[2]string) *Tenant {
		t.Helper()
		st := store.NewMem()
		for k, pair := range pairs {
			for i := 0; i < n; i++ {
				rec := &pnr.PNR{RecordLocator: "CN" + string(rune('A'+k)) + string(rune('A'+i%26)) + string(rune('A'+i/26)), Status: pnr.StatusTicketed,
					Passengers: []pnr.Passenger{{Ref: 1, Surname: "THRU", Given: "A"}},
					Segments: []pnr.Segment{
						{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "1390", WireDate: "26NOV", Board: "MAN", Off: "LHR", Class: pair[0], Status: "HK", Seats: 1},
						{Ref: 2, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0117", WireDate: "26NOV", Board: "LHR", Off: "JFK", Class: pair[1], Status: "HK", Seats: 1}},
					Pricing: &pnr.Pricing{Currency: "USD", Base: 20000, Total: 20000, Passengers: []pnr.PassengerPricing{{Ref: 1, Segments: []int64{5000, 15000}}}}}
				if err := st.CreatePNR(ctx, rec, nil); err != nil {
					t.Fatal(err)
				}
			}
		}
		tn := &Tenant{Carrier: m.Carriers[0], Store: st, Inventory: inventory.New("BA", cap), flights: m.Flights, capacity: cap,
			tariff: tariff.FromManifest(m), dayPos: func() float64 { return 600 }, bookingDate: day, net: &networkRM{},
			log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		if err := tn.solveNetwork(ctx); err != nil {
			t.Fatal(err)
		}
		return tn
	}
	bid := func(tn *Tenant, number, board, cab string) float64 {
		v, ok := tn.BidPrice("BA", number, "26NOV", board, cab)
		if !ok {
			return -1
		}
		return v
	}

	// Business alone.
	front := solve(30, [2]string{"J", "J"})
	trunkC, feederC := bid(front, "0117", "LHR", "C"), bid(front, "1390", "MAN", "C")
	if trunkC <= 0 || feederC != 0 {
		t.Errorf("business alone: the trunk's seat in business is %v and the feeder's %v; want a price and nothing", trunkC, feederC)
	}
	if y := bid(front, "0117", "LHR", "Y"); y != -1 {
		t.Errorf("business alone: the main cabin of the trunk has the price %v, and no trip is in it", y)
	}
	if ns := front.Network(); ns.Hubs != 1 || ns.Legs != 0 || ns.Priced != 0 || ns.Front.Legs != 2 || ns.Front.Priced != 1 || ns.Front.Products < 3 {
		t.Errorf("business alone: status %+v", ns)
	}

	// The room of business is the seats of business. With 60 seats in
	// the main cabin of the trunk, its 2 seats in business have the same
	// price.
	trunkMain = 60
	if got := bid(solve(30, [2]string{"J", "J"}), "0117", "LHR", "C"); got != trunkC {
		t.Errorf("with 60 seats in the main cabin of the trunk, its seat in business is %v, and it was %v with 6", got, trunkC)
	}
	trunkMain = 6

	// Business and the main cabin.
	both := solve(30, [2]string{"J", "J"}, [2]string{"M", "M"})
	trunkY := bid(both, "0117", "LHR", "Y")
	if trunkY <= 0 || bid(both, "1390", "MAN", "Y") != 0 {
		t.Errorf("both cabins: the trunk's seat in the main cabin is %v and the feeder's %v", trunkY, bid(both, "1390", "MAN", "Y"))
	}
	if got := bid(both, "0117", "LHR", "C"); got != trunkC || bid(both, "1390", "MAN", "C") != 0 {
		t.Errorf("both cabins: the trunk's seat in business is %v, and it was %v with no trip in the main cabin", got, trunkC)
	}
	if ns := both.Network(); ns.Legs != 2 || ns.Priced != 1 || ns.Front.Legs != 2 || ns.Front.Priced != 1 {
		t.Errorf("both cabins: status %+v", ns)
	}

	// The main cabin alone has the price that it has with business.
	main := solve(30, [2]string{"M", "M"})
	if got := bid(main, "0117", "LHR", "Y"); got != trunkY {
		t.Errorf("the main cabin alone: the trunk's seat is %v, and %v with the trips of business", got, trunkY)
	}
	if c := bid(main, "0117", "LHR", "C"); c != -1 {
		t.Errorf("the main cabin alone: business of the trunk has the price %v, and no trip is in it", c)
	}

	// A trip that sits in 2 cabins is in no programme.
	mixed := solve(30, [2]string{"J", "M"})
	if ns := mixed.Network(); ns.Legs != 0 || ns.Front.Legs != 0 || bid(mixed, "0117", "LHR", "Y") != -1 || bid(mixed, "0117", "LHR", "C") != -1 {
		t.Errorf("a trip in 2 cabins: status %+v", ns)
	}
}

// The programme counts the bookings a cabin may hold, and not its seats.
// A trunk of 6 seats has sold 6, and the carrier overbooks it to 8. It
// has room for 2 more bookings, so its last seat is worth what the
// second-best passenger still to come would pay. Counted by its seats
// the cabin was full: the programme then priced it at the dearest fare
// on the leg, and a connecting passenger had to beat that fare to get a
// seat the carrier wanted to sell. With all 8 sold, the cabin is full
// and the price is the dearest fare again.
func TestNetworkProgrammeCountsBookingsACabinMayHold(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{
		Carriers: []world.Carrier{{Designator: "BA", Hub: "LHR", TTYAddress: "LONRMBA"}},
		Flights: []world.Flight{
			{Carrier: "BA", Number: "1390", From: "MAN", To: "LHR", DepMin: 700, ArrMin: 760, KM: 250},
			{Carrier: "BA", Number: "0117", From: "LHR", To: "JFK", DepMin: 800, ArrMin: 1300, KM: 5550},
		},
	}
	cap := func(carrier, flightNum, wireDate, board string) (map[string]int, bool) {
		switch board {
		case "MAN":
			return map[string]int{"Y": 150}, true
		case "LHR":
			return map[string]int{"Y": 6}, true
		}
		return nil, false
	}
	// bid is the trunk's price with a booking limit and a number sold.
	bid := func(limit, sold int) float64 {
		t.Helper()
		st := store.NewMem()
		for i := 0; i < 30; i++ {
			rec := &pnr.PNR{RecordLocator: "CNX" + string(rune('A'+i%26)) + string(rune('A'+i/26)), Status: pnr.StatusTicketed,
				Passengers: []pnr.Passenger{{Ref: 1, Surname: "THRU", Given: "A"}},
				Segments: []pnr.Segment{
					{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "1390", WireDate: "26NOV", Board: "MAN", Off: "LHR", Class: "M", Status: "HK", Seats: 1},
					{Ref: 2, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0117", WireDate: "26NOV", Board: "LHR", Off: "JFK", Class: "M", Status: "HK", Seats: 1}},
				Pricing: &pnr.Pricing{Currency: "USD", Base: 20000, Total: 20000, Passengers: []pnr.PassengerPricing{{Ref: 1, Segments: []int64{5000, 15000}}}}}
			if err := st.CreatePNR(ctx, rec, nil); err != nil {
				t.Fatal(err)
			}
		}
		inv := inventory.New("BA", cap)
		if limit > 0 {
			inv.Authorized = func(carrier, flightNum, wireDate, board, compartment string, seats int) int {
				if board == "LHR" && compartment == "Y" {
					return limit
				}
				return seats
			}
		}
		inv.Seed(pnr.Segment{Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0117", WireDate: "26NOV", Board: "LHR", Class: "M", Status: "HK", Seats: sold})
		tn := &Tenant{Carrier: m.Carriers[0], Store: st, Inventory: inv, flights: m.Flights, capacity: cap,
			tariff: tariff.FromManifest(m), dayPos: func() float64 { return 600 }, bookingDate: day, net: &networkRM{},
			log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		if err := tn.solveNetwork(ctx); err != nil {
			t.Fatal(err)
		}
		b, ok := tn.BidPrice("BA", "0117", "26NOV", "LHR", "Y")
		if !ok {
			t.Fatalf("the trunk is not priced with a limit of %d and %d sold", limit, sold)
		}
		return b
	}
	dearest := float64(tariff.FullFare(tariff.FromManifest(m), "BA", "LHR", "JFK"))
	full := bid(0, 6)
	if full < dearest {
		t.Fatalf("a cabin of 6 seats with 6 sold is priced at %.0f; want the dearest fare on the leg, %.0f, or more", full, dearest)
	}
	room := bid(8, 6)
	if room >= dearest {
		t.Errorf("a cabin that may hold 8 bookings and has sold 6 is priced at %.0f, the dearest fare or more (%.0f): the programme counted its 6 seats", room, dearest)
	}
	if room <= 0 {
		t.Errorf("a cabin with room for 2 more bookings and more passengers to come is priced at %.0f; want something", room)
	}
	if sold := bid(8, 8); sold < dearest {
		t.Errorf("a cabin that may hold 8 bookings and has sold 8 is priced at %.0f; want the dearest fare, %.0f, or more", sold, dearest)
	}
	t.Logf("the dearest fare is %.0f; full by its seats %.0f; overbooked to 8 with 6 sold %.0f", dearest, full, room)
}
