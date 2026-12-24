package fill

import (
	"context"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// A regional flight that is under the carrier that sells it is filled
// once, in that carrier's book. As a codeshare it was filled in the book
// of the carrier that flew it, and most of those bookings had a copy in
// the book of the carrier that sold it.
//
// By hand: RR flies RR4001 from XAA to XCC with 76 seats, sold as AA5001.
// At a load factor of 0.85 that is about 65 seats, and the fill keeps a
// flight between 0.55 and 0.98 of its seats: 42 to 74. As a codeshare
// RR's book has those seats and AA's book has copies. After the fold
// AA's book has them as AA5001, RR's book has no record of the flight
// under either name, and no record is a copy.
func TestARegionalFlightOfItsSellerIsFilledOnce(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2025, 11, 26, 0, 0, 0, 0, time.UTC)
	record := func() *world.Manifest {
		fl := func(c, n, tail, from, to string, dep, seats int, sells, as string) world.Flight {
			return world.Flight{Carrier: c, Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 60, BlockMin: 60, Seats: seats, Equipment: "E75", KM: 500, Tail: tail, Marketing: sells, MarketingNumber: as}
		}
		return &world.Manifest{
			Carriers: []world.Carrier{{Designator: "RR", Routes: 3}, {Designator: "AA", Routes: 1}},
			Flights: []world.Flight{
				fl("AA", "0001", "NA1", "XAA", "XBB", 8*60, 180, "", ""),
				fl("RR", "4001", "NR1", "XAA", "XCC", 9*60, 76, "AA", "5001"),
				fl("RR", "4002", "NR1", "XCC", "XAA", 11*60, 76, "AA", "5002"),
				fl("RR", "4011", "NR2", "XAA", "XEE", 10*60, 76, "", ""),
			}}
	}
	fillDay := func(m *world.Manifest) (Plan, map[string]*store.Mem) {
		stores := map[string]*store.Mem{}
		sink := func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
			st, ok := stores[carrier]
			if !ok {
				st = store.NewMem()
				stores[carrier] = st
			}
			return st.LoadPNRs(ctx, recs, "fill")
		}
		plan, err := Day(ctx, m, Options{LoadFactor: 0.85, Seed: 7, Day: day, Tariff: tariff.FromManifest(m)}, sink)
		if err != nil {
			t.Fatal(err)
		}
		return plan, stores
	}
	// seats is the seats that a book holds on a flight from XAA, and how
	// many of them name another carrier as the one that flies it.
	seats := func(st *store.Mem, carrier, number string) (held, copies int) {
		if st == nil {
			return 0, 0
		}
		recs, err := st.FindPNRsByFlight(ctx, carrier+number, "26NOV", 10000)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			for _, sg := range r.Segments {
				if sg.Carrier == carrier && sg.FlightNum == number && sg.Board == "XAA" {
					held += sg.Seats
					if sg.OperatingCarrier != "" && sg.OperatingCarrier != carrier {
						copies += sg.Seats
					}
				}
			}
		}
		return held, copies
	}

	// As the record has it: a codeshare, in 2 books.
	plan, stores := fillDay(record())
	flown, _ := seats(stores["RR"], "RR", "4001")
	sold, copies := seats(stores["AA"], "AA", "5001")
	if flown < 42 || flown > 74 || sold == 0 || copies != sold || plan.Marketed == 0 {
		t.Fatalf("as a codeshare RR's book has %d seats and AA's has %d, %d of them copies, with %d records sold under AA's code; want 42 to 74 in RR's book and copies in AA's",
			flown, sold, copies, plan.Marketed)
	}

	// With the flight under AA: one book.
	m := record()
	if moved := world.FoldRegionals(m, 0); moved != 2 {
		t.Fatalf("%d flights moved to AA, want 2", moved)
	}
	plan, stores = fillDay(m)
	if plan.Marketed != 0 || plan.Carriers != 2 || plan.Flights != 4 {
		t.Errorf("the fill sold %d records under a marketing carrier's code, for %d carriers and %d flights; want 0, 2 and 4", plan.Marketed, plan.Carriers, plan.Flights)
	}
	sold, copies = seats(stores["AA"], "AA", "5001")
	if sold < 42 || sold > 74 || copies != 0 {
		t.Errorf("AA's book has %d seats on AA5001, %d of them copies; want 42 to 74 and no copy", sold, copies)
	}
	for _, name := range [][2]string{{"RR", "4001"}, {"AA", "5001"}} {
		if n, _ := seats(stores["RR"], name[0], name[1]); n != 0 {
			t.Errorf("RR's book has %d seats on %s%s, want none", n, name[0], name[1])
		}
	}
	// RR's own flight is in RR's book as before.
	if own, _ := seats(stores["RR"], "RR", "4011"); own < 42 || own > 74 {
		t.Errorf("RR's book has %d seats on its own RR4011, want 42 to 74", own)
	}
}
