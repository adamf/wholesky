package fill

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/fare"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// fenced is the fares of the tests of the round trip, for 1 direction
// between AAA and BBB: Y at 720.00, K at 300.00 from 14 days, L at 250.00
// from 14 days and V at 200.00 from 21 days. V is a fare of a round trip.
// L wants a Saturday night away. A ticket has a tax of 10.00.
func fenced() *fare.Filing {
	usd := func(c int64) fare.Money { return fare.Money{Amount: c, Currency: "USD"} }
	mk := func(class, basis string, cents int64, r fare.Rule, round bool) fare.Fare {
		return fare.Fare{Carrier: "UA", Origin: "AAA", Destination: "BBB", Class: class, Basis: basis, OneWay: usd(cents), Rule: r, RoundTrip: round}
	}
	return &fare.Filing{Filed: []fare.Fare{
		mk("Y", "YOW", 72000, fare.Rule{Refundable: true}, false),
		mk("K", "KA14", 30000, fare.Rule{AdvancePurchaseDays: 14}, false),
		mk("L", "LSX14", 25000, fare.Rule{AdvancePurchaseDays: 14, SaturdayNight: true}, false),
		mk("V", "VLX21", 20000, fare.Rule{AdvancePurchaseDays: 21}, true),
	}, Levies: []fare.Tax{{Code: "XT", Kind: fare.PerTicket, Amount: usd(1000)}}}
}

// goer is a traveller alone who books some days out and pays a most in
// cents. back says that the traveller comes back, and night that the stay
// has a Saturday night.
func goer(lead int, most int64, back, night bool) drawn {
	d := someone(lead, 0.9)
	d.t.Most, d.t.RoundTrip, d.t.SaturdayNight = most, back, night
	return d
}

// booked sells a day to the travellers that a test gives each flight, on
// main cabins of 100 seats, and writes the records.
func booked(t *testing.T, m *world.Manifest, tf fare.Tariff, pool map[string][]drawn) (Plan, []*pnr.PNR) {
	t.Helper()
	var mu sync.Mutex
	var recs []*pnr.PNR
	o := Options{LoadFactor: 0.82, Seed: 1, Day: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), Tariff: tf, RM: rm.New(),
		Cabins: func(world.Flight) map[string]int { return map[string]int{"Y": 100} },
		pool:   func(f world.Flight) []drawn { return pool[f.Number] }}
	plan, err := Day(context.Background(), m, o, func(_ context.Context, _ string, got []*pnr.PNR) error {
		mu.Lock()
		recs = append(recs, got...)
		mu.Unlock()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return plan, recs
}

// repriced reports whether the pricing did not sell a record the fare
// that its traveller chose.
func repriced(r *pnr.PNR) bool {
	for _, rm := range r.Remarks {
		if strings.HasPrefix(rm.Text, "FARE AS CHOSEN") {
			return true
		}
	}
	return false
}

// A traveller who comes back, with a Saturday night away, buys a fare of
// a round trip for this direction. A traveller who does not come back
// buys none.
//
// One flight from AAA to BBB has the fares of fenced. Each traveller is
// alone and books 30 days out, but for the second.
//
//  1. Comes back with a Saturday night, and pays 220.00 at most: V at
//     200.00.
//  2. The same, 15 days out, and pays 260.00: V wants 21 days. L at
//     250.00.
//  3. Has a Saturday night and does not come back, and pays 260.00: no
//     fare.
//  4. Does not come back, and pays 320.00: K at 300.00.
//  5. Comes back with a Saturday night, and pays 150.00: no fare.
//
// So 3 seats are sold, 1 each in V, L and K, for 750.00. Each record has
// the fare that its traveller paid, the fare basis of that fare, and the
// tax of 10.00.
func TestATravellerWhoComesBackBuysAFareOfARoundTrip(t *testing.T) {
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 11*60, 100)}}
	pool := map[string][]drawn{"0001": {
		goer(30, 22000, true, true), goer(15, 26000, true, true),
		goer(30, 26000, false, true), goer(30, 32000, false, false), goer(30, 15000, true, true),
	}}
	plan, recs := booked(t, m, fenced(), pool)
	if plan.Sold != 3 || plan.Classes["V"] != 1 || plan.Classes["L"] != 1 || plan.Classes["K"] != 1 || plan.Fares != 75000 {
		t.Errorf("%d seats sold, V %d, L %d, K %d, fares %d; want 3, 1, 1, 1 and 75000", plan.Sold, plan.Classes["V"], plan.Classes["L"], plan.Classes["K"], plan.Fares)
	}
	want := map[string][2]any{"V": {"VLX21", int64(20000)}, "L": {"LSX14", int64(25000)}, "K": {"KA14", int64(30000)}}
	if len(recs) != 3 {
		t.Fatalf("%d records, want 3", len(recs))
	}
	for _, r := range recs {
		sg := r.Segments[0]
		w, ok := want[sg.Class]
		if !ok {
			t.Errorf("a record in class %s", sg.Class)
			continue
		}
		delete(want, sg.Class)
		// The price of the adult who booked: a party of 1 can have an
		// infant, who pays a tenth more.
		if repriced(r) || r.Pricing == nil || sg.FareBasis != w[0] || r.Pricing.Passengers[0].Base != w[1] || r.Pricing.Passengers[0].Segments[0] != w[1] || r.Pricing.Passengers[0].Taxes != 1000 {
			t.Errorf("the record in class %s: basis %s, pricing %+v, remarks %v; want the basis %s, %d cents as the traveller chose and 1000 cents of tax", sg.Class, sg.FareBasis, r.Pricing, r.Remarks, w[0], w[1])
		}
	}
	// The carrier's revenue management has the fare of each class: V is in
	// the fares of a trip with the fare of this direction.
	if got := TripFares(fenced(), "UA", m.Flights[0]); got["V"] != 20000 || got["L"] != 25000 || got["K"] != 30000 || got["Y"] != 72000 {
		t.Errorf("the fares of the trip are %v; want V 20000, L 25000, K 30000 and Y 72000", got)
	}
}

// A traveller who comes back, and whose stay has no Saturday night, can
// stay one at a cost. The fare is then shown with that cost: the
// traveller buys a fare with no such rule where the traveller will pay
// it, and the fare of the round trip where not. Until 31 December 2026
// the fill showed such a traveller no fare of a round trip.
//
// One flight from AAA to BBB has the fares of fenced: K at 300.00, L at
// 250.00 with a Saturday night, and V at 200.00 for a round trip. Each
// traveller is alone, books 30 days out, and comes back.
//
//  1. No Saturday night, which costs the traveller 150.00, and pays
//     260.00 at most. K is over that. V costs 350.00 in all and L 400.00:
//     V at 200.00.
//  2. No Saturday night at 150.00, and pays 320.00. K costs 300.00 in all
//     and V 350.00: K at 300.00. The rule keeps this traveller out of
//     the low fare.
//  3. No Saturday night at 60.00, and pays 320.00. V costs 260.00 in all,
//     under the 300.00 of K: V at 200.00.
//  4. No Saturday night at 150.00, and pays 190.00: no fare.
//  5. A Saturday night, and pays 320.00. No fare has a cost of the night:
//     V at 200.00.
//
// So 4 seats are sold, 3 in V and 1 in K, for 900.00, and each record has
// the fare that its traveller chose.
func TestATravellerWithNoSaturdayNightStaysOneAtACost(t *testing.T) {
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 11*60, 100)}}
	stays := func(most, night int64, has bool) drawn {
		d := goer(30, most, true, has)
		d.t.SaturdayCost = night
		return d
	}
	pool := map[string][]drawn{"0001": {
		stays(26000, 15000, false), stays(32000, 15000, false), stays(32000, 6000, false), stays(19000, 15000, false), stays(32000, 15000, true),
	}}
	plan, recs := booked(t, m, fenced(), pool)
	if plan.Sold != 4 || plan.Classes["V"] != 3 || plan.Classes["K"] != 1 || plan.Classes["L"] != 0 || plan.Fares != 90000 {
		t.Errorf("%d seats sold, V %d, K %d, L %d, fares %d; want 4, 3, 1, 0 and 90000", plan.Sold, plan.Classes["V"], plan.Classes["K"], plan.Classes["L"], plan.Fares)
	}
	if len(recs) != 4 {
		t.Fatalf("%d records, want 4", len(recs))
	}
	want := map[string][2]any{"V": {"VLX21", int64(20000)}, "K": {"KA14", int64(30000)}}
	for _, r := range recs {
		sg := r.Segments[0]
		w, ok := want[sg.Class]
		if !ok {
			t.Errorf("a record in class %s", sg.Class)
			continue
		}
		if repriced(r) || r.Pricing == nil || sg.FareBasis != w[0] || r.Pricing.Passengers[0].Base != w[1] || r.Pricing.Passengers[0].Taxes != 1000 {
			t.Errorf("the record in class %s: basis %s, pricing %+v, remarks %v; want the basis %s, %d cents as the traveller chose and 1000 cents of tax", sg.Class, sg.FareBasis, r.Pricing, r.Remarks, w[0], w[1])
		}
	}
}

// A trip over 2 legs with a fare for each leg is a round trip's when the
// fare of 1 of the legs is.
//
// The carrier files no fare from AAA to CCC. Between AAA and BBB class V
// is 100.00 and Y is 400.00. Between BBB and CCC class V is 150.00 as a
// fare of a round trip, and Y is 600.00. So a trip over the 2 legs is
// 250.00 in V and 1,000.00 in Y, in each direction. Each traveller wants
// the trip over 2 legs and books 30 days out.
//
// From AAA:
//  1. Comes back with a Saturday night, and pays 300.00: V at 250.00.
//  2. Does not come back, and pays 300.00: V is not for this traveller.
//     No fare, and nobody buys the half of a trip.
//  3. Does not come back, and pays 1,100.00: Y at 1,000.00.
//
// From CCC, where the fare of the round trip is of the first leg:
//  4. Does not come back, and pays 300.00: no fare.
//
// So 2 trips are sold, on 4 seats, for 1,250.00. The record of the first
// is priced at 100.00 and 150.00.
func TestATripOverTwoLegsIsARoundTripsWhenOneLegIs(t *testing.T) {
	usd := func(c int64) fare.Money { return fare.Money{Amount: c, Currency: "USD"} }
	mk := func(a, b, class, basis string, cents int64, r fare.Rule, round bool) fare.Fare {
		return fare.Fare{Carrier: "UA", Origin: a, Destination: b, Class: class, Basis: basis, OneWay: usd(cents), Rule: r, RoundTrip: round}
	}
	tf := &fare.Filing{Filed: []fare.Fare{
		mk("AAA", "BBB", "Y", "YOW", 40000, fare.Rule{Refundable: true}, false),
		mk("AAA", "BBB", "V", "VA21", 10000, fare.Rule{AdvancePurchaseDays: 21}, false),
		mk("BBB", "CCC", "Y", "YOW", 60000, fare.Rule{Refundable: true}, false),
		mk("BBB", "CCC", "V", "VLX21", 15000, fare.Rule{AdvancePurchaseDays: 21, SaturdayNight: true}, true),
	}}
	m := &world.Manifest{Flights: []world.Flight{
		flight("0001", "AAA", "BBB", 8*60, 10*60, 100), flight("0002", "BBB", "CCC", 11*60, 15*60, 100),
		flight("0003", "CCC", "BBB", 16*60, 18*60, 100), flight("0004", "BBB", "AAA", 19*60, 21*60, 100),
	}}
	onward := func(d drawn) drawn { d.connect = 0; return d }
	pool := map[string][]drawn{
		"0001": {onward(goer(30, 30000, true, true)), onward(goer(30, 30000, false, false)), onward(goer(30, 110000, false, false))},
		"0003": {onward(goer(30, 30000, false, false))},
	}
	plan, recs := booked(t, m, tf, pool)
	if plan.Sold != 4 || plan.Connecting != 2 || plan.Classes["V"] != 2 || plan.Classes["Y"] != 2 || plan.Fares != 125000 {
		t.Errorf("%d seats sold on %d trips over 2 legs, V %d, Y %d, fares %d; want 4, 2, 2, 2 and 125000", plan.Sold, plan.Connecting, plan.Classes["V"], plan.Classes["Y"], plan.Fares)
	}
	found := false
	for _, r := range recs {
		if len(r.Segments) != 2 || r.Segments[0].Class != "V" {
			continue
		}
		found = true
		pp := r.Pricing.Passengers[0]
		if repriced(r) || len(pp.Segments) != 2 || pp.Segments[0] != 10000 || pp.Segments[1] != 15000 || r.Segments[1].FareBasis != "VLX21" {
			t.Errorf("the trip in V is priced %+v with the bases %v and the remarks %v; want 10000 and 15000 cents, and VLX21 on the second leg", pp, pp.Bases, r.Remarks)
		}
	}
	if !found {
		t.Error("no record of a trip over 2 legs in V")
	}
}

// The fill prices a booking of a round trip with the tariff's own taxes.
//
// A network carrier flies from London to New York, 5,540 km. The tariff
// of the world files its classes L, V, S and N there as fares of a round
// trip with a Saturday night. A traveller who comes back with a Saturday
// night books 40 days out on the carrier's own site and pays any price:
// class N, the lowest, with the basis NLX30. A trip between the United
// States and another country pays the international tax of 23.40 and the
// security fee of 5.60: 29.00. A trip within the United States would pay
// 15.40 and 7.5 percent of the fare. A traveller who does not come back
// buys class K, the lowest fare of 1 direction.
func TestABookingOfARoundTripHasTheTaxesOfItsItinerary(t *testing.T) {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "LHR", Country: "United Kingdom", TZ: "Europe/London", Lat: 51.47, Lon: -0.45},
			{IATA: "JFK", Country: "United States", TZ: "America/New_York", Lat: 40.64, Lon: -73.78}},
		Flights: []world.Flight{{Carrier: "BA", Number: "0001", From: "LHR", To: "JFK", DepMin: 10 * 60, ArrMin: 18 * 60, BlockMin: 8 * 60, Seats: 100, Equipment: "789", KM: 5540}},
	}
	tf := tariff.FromManifest(m)
	filed := map[string]fare.Fare{}
	for _, f := range tf.Filed("BA", "LHR", "JFK") {
		filed[f.Basis] = f
	}
	n, k := filed["NLX30"], filed["KA14"]
	if !n.RoundTrip || !n.Rule.SaturdayNight || k.RoundTrip || n.OneWay.Amount <= 0 || n.OneWay.Amount >= k.OneWay.Amount {
		t.Fatalf("the tariff files N as %+v and K as %+v; want N as a fare of a round trip under K", n, k)
	}
	stays := goer(40, 1<<40, false, false)
	plan, recs := booked(t, m, tf, map[string][]drawn{"0001": {goer(40, 1<<40, true, true), stays}})
	if plan.Sold != 2 || plan.Classes["N"] != 1 || plan.Classes["K"] != 1 || plan.Fares != n.OneWay.Amount+k.OneWay.Amount {
		t.Fatalf("%d seats sold, N %d, K %d, fares %d; want 2, 1, 1 and %d", plan.Sold, plan.Classes["N"], plan.Classes["K"], plan.Fares, n.OneWay.Amount+k.OneWay.Amount)
	}
	for _, r := range recs {
		sg, w := r.Segments[0], k
		if sg.Class == "N" {
			w = n
		}
		adults := 0
		for _, p := range r.Passengers {
			if !p.Infant {
				adults++
			}
		}
		var taxes int64
		for _, pp := range r.Pricing.Passengers[:adults] {
			taxes += pp.Taxes
		}
		if repriced(r) || sg.FareBasis != w.Basis || r.Pricing.Passengers[0].Base != w.OneWay.Amount || taxes != 2900 {
			t.Errorf("the record in class %s: basis %s, base %d, taxes %d, remarks %v; want %s, %d and 2900", sg.Class, sg.FareBasis, r.Pricing.Passengers[0].Base, taxes, r.Remarks, w.Basis, w.OneWay.Amount)
		}
	}
}

// A trip over 2 legs in a market whose fares have another route has the
// rules of the fares of its legs.
//
// The carrier files 7 fares from AAA to CCC. Y at 500.00, K at 200.00
// from 7 days, Q at 180.00 and V at 150.00 from 21 days are fares of the
// nonstop flight. M at 300.00 from 3 days has a routing over BBB, and H
// at 320.00 has a free route. B at 170.00 has a routing over DDD. From
// AAA to BBB it files Y at 300.00, K at 120.00 from 14 days and V at
// 100.00 from 21 days. From BBB to CCC it files Y at 400.00, K at 150.00
// from 7 days, Q at 90.00, and V at 150.00 from 21 days as a fare of a
// round trip.
//
// A trip from AAA to CCC over BBB is shown the amounts of the market. M
// and H are its fares as filed. The pricing sells it each other class
// with a fare for each leg. So K is from 14 days and V is a fare of a
// round trip. Q has no fare from AAA to BBB, and B has none on each leg:
// they are not shown. Each traveller wants the trip over BBB.
//
//  1. Comes back with a Saturday night, 30 days out, and pays 160.00: V
//     at 150.00.
//  2. Does not come back, 30 days out, and pays 190.00: V is a round
//     trip's and K is 200.00. No fare.
//  3. Does not come back, 10 days out, and pays 250.00: K wants 14 days
//     and M is 300.00. No fare.
//  4. Does not come back, 30 days out, and pays 250.00: K at 200.00.
//  5. Does not come back, 10 days out, and pays 310.00: M at 300.00.
//  6. Does not come back, 2 days out, and pays 330.00: M wants 3 days. H
//     at 320.00.
//
// So 4 trips are sold, on 8 seats, for 970.00. The pricing sells each
// record the class that its traveller chose. Before, travellers 2 and 3
// bought V, B or Q, and their records had full fare on each leg: 700.00
// for a traveller who pays 190.00 at most.
func TestAConnectionOutsideTheRoutingHasTheRulesOfItsLegs(t *testing.T) {
	usd := func(c int64) fare.Money { return fare.Money{Amount: c, Currency: "USD"} }
	mk := func(a, b, class, basis string, cents int64, ap int, change func(*fare.Fare)) fare.Fare {
		f := fare.Fare{Carrier: "UA", Origin: a, Destination: b, Class: class, Basis: basis, OneWay: usd(cents), Rule: fare.Rule{AdvancePurchaseDays: ap}, Directional: true}
		if change != nil {
			change(&f)
		}
		return f
	}
	tf := &fare.Filing{Filed: []fare.Fare{
		mk("AAA", "CCC", "Y", "YOW", 50000, 0, nil),
		mk("AAA", "CCC", "H", "HANY", 32000, 0, func(f *fare.Fare) { f.Routing.Any = true }),
		mk("AAA", "CCC", "M", "MVIA3", 30000, 3, func(f *fare.Fare) { f.Routing.Via = []string{"BBB"} }),
		mk("AAA", "CCC", "K", "KA7", 20000, 7, nil),
		mk("AAA", "CCC", "B", "BVIA", 17000, 0, func(f *fare.Fare) { f.Routing.Via = []string{"DDD"} }),
		mk("AAA", "CCC", "Q", "QOW", 18000, 0, nil),
		mk("AAA", "CCC", "V", "VA21", 15000, 21, nil),
		mk("AAA", "BBB", "Y", "YOW", 30000, 0, nil),
		mk("AAA", "BBB", "K", "KA14", 12000, 14, nil),
		mk("AAA", "BBB", "V", "VA21", 10000, 21, nil),
		mk("BBB", "CCC", "Y", "YOW", 40000, 0, nil),
		mk("BBB", "CCC", "K", "KA7", 15000, 7, nil),
		mk("BBB", "CCC", "Q", "QOW", 9000, 0, nil),
		mk("BBB", "CCC", "V", "VLX21", 15000, 21, func(f *fare.Fare) { f.RoundTrip, f.Rule.SaturdayNight = true, true }),
	}}
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 10*60, 100), flight("0002", "BBB", "CCC", 11*60, 15*60, 100)}}
	onward := func(d drawn) drawn { d.connect = 0; return d }
	pool := map[string][]drawn{"0001": {
		onward(goer(30, 16000, true, true)), onward(goer(30, 19000, false, false)), onward(goer(10, 25000, false, false)),
		onward(goer(30, 25000, false, false)), onward(goer(10, 31000, false, false)), onward(goer(2, 33000, false, false)),
	}}
	plan, recs := booked(t, m, tf, pool)
	if plan.Sold != 8 || plan.Connecting != 4 || plan.Classes["V"] != 2 || plan.Classes["K"] != 2 || plan.Classes["M"] != 2 || plan.Classes["H"] != 2 || plan.Fares != 97000 {
		t.Errorf("%d seats sold on %d trips, by class %v, fares %d; want 8 seats on 4 trips, 2 seats each in V, K, M and H, and 97000", plan.Sold, plan.Connecting, plan.Classes, plan.Fares)
	}
	whole := map[string]int64{"M": 30000, "H": 32000}
	for _, r := range recs {
		class := r.Segments[0].Class
		if repriced(r) || r.Segments[1].Class != class {
			t.Errorf("a record in classes %s and %s with the remarks %v; want the class that the traveller chose on each leg", class, r.Segments[1].Class, r.Remarks)
		}
		// A fare of the trip's own route is the price of the record.
		if w, ok := whole[class]; ok && r.Pricing.Passengers[0].Base != w {
			t.Errorf("the record in class %s is priced at %d cents; want the fare of the market, %d", class, r.Pricing.Passengers[0].Base, w)
		}
	}
	if got := TripFares(tf, "UA", m.Flights[0], m.Flights[1]); len(got) != 5 || got["V"] != 15000 || got["K"] != 20000 || got["M"] != 30000 || got["H"] != 32000 || got["Y"] != 50000 {
		t.Errorf("the fares of the trip are %v; want V 15000, K 20000, M 30000, H 32000 and Y 50000, and no Q or B", got)
	}
}
