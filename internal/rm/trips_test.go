package rm

import (
	"math"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/adamf/jetway/pkg/inventory"
)

// A trip's key names its carrier and its legs, and is read back.
func TestATripIsNamedByItsLegs(t *testing.T) {
	one := TripKey("UA", Hop{"0117", "ORD"})
	two := TripKey("UA", Hop{"0117", "ORD"}, Hop{"455", "DEN"})
	if one != "UA|117/ORD" || two != "UA|117/ORD>455/DEN" {
		t.Errorf("the keys are %q and %q", one, two)
	}
	carrier, hops, ok := TripHops(two)
	if !ok || carrier != "UA" || !reflect.DeepEqual(hops, []Hop{{"117", "ORD"}, {"455", "DEN"}}) {
		t.Errorf("%q reads back as %s %v, %v", two, carrier, hops, ok)
	}
	for _, bad := range []string{"", "UA", "UA|", "UA|117", "UA/117/ORD/Y"} {
		if _, _, ok := TripHops(bad); ok {
			t.Errorf("%q was read as a trip", bad)
		}
	}
	if carrierOf(two) != "UA" || carrierOf(Key("B6", "0117", "JFK", "Y")) != "B6" {
		t.Error("the carrier of a key is what leads it")
	}
	// A trip of the main cabin has the key that it had. A trip of
	// another cabin has the cabin after its legs.
	if got := TripKeyIn("UA", "Y", Hop{"0117", "ORD"}, Hop{"455", "DEN"}); got != two || TripKeyIn("UA", "", Hop{"0117", "ORD"}) != one {
		t.Errorf("the key of a trip of the main cabin is %q, want %q", got, two)
	}
	front := TripKeyIn("UA", "C", Hop{"0117", "ORD"}, Hop{"455", "DEN"})
	if front != "UA|117/ORD>455/DEN@C" || TripCabin(front) != "C" || TripCabin(two) != "Y" || TripCabin(one) != "Y" {
		t.Errorf("the key of a trip in business is %q, of cabin %q; the main cabin's trips are of %q and %q", front, TripCabin(front), TripCabin(two), TripCabin(one))
	}
	carrier, hops, ok = TripHops(front)
	if !ok || carrier != "UA" || !reflect.DeepEqual(hops, []Hop{{"117", "ORD"}, {"455", "DEN"}}) || carrierOf(front) != "UA" {
		t.Errorf("%q reads back as %s %v, %v", front, carrier, hops, ok)
	}
}

// The network programme of a cabin in front. The 2 legs of the test
// below have a business cabin that may take 10 bookings on each. In
// business the trip over leg A alone draws 6 a departure at 2,000
// dollars, the trip over leg B alone 8 at 1,500, and the trip over both 5
// at 3,000. The best is 6 locals on A, 6 on B and 4 through, which earns
// 33,000 dollars, and a seat of business on either leg is worth 1,500
// dollars. The main cabin has the trips of the test below: its legs are
// priced at 150 dollars, with the business trips and with none. The
// programme of premium economy has no trip, and no price.
func TestTheNetworkProgrammeOfACabinInFront(t *testing.T) {
	m := New()
	m.Departures = 1e7
	a, b := Hop{"0001", "AAA"}, Hop{"0002", "HUB"}
	sold := func(c *Cabin, class string, n, seats int) {
		for i := 0; i < n; i++ {
			l := c.Begin()
			l.Expose(0, class, 1)
			l.Sale(0, class, class, seats, float64(seats))
			c.Record(l)
		}
	}
	sold(m.Trip(TripKey("XX", a), []string{"Y"}), "Y", Warm, 60)
	sold(m.Trip(TripKey("XX", b), []string{"Y"}), "Y", Warm, 80)
	sold(m.Trip(TripKey("XX", a, b), []string{"Y"}), "Y", Warm, 50)
	sold(m.Trip(TripKeyIn("XX", "C", a), []string{"J"}), "J", Warm, 6)
	sold(m.Trip(TripKeyIn("XX", "C", b), []string{"J"}), "J", Warm, 8)
	sold(m.Trip(TripKeyIn("XX", "C", a, b), []string{"J"}), "J", Warm, 5)
	legs := func(limit int) []NetLeg {
		return []NetLeg{{Number: "0001", Board: "AAA", Off: "HUB", Limit: limit}, {Number: "0002", Board: "HUB", Off: "BBB", Limit: limit}}
	}
	// The fares name the class of each cabin, as a tariff does: a
	// programme reads the trips of its own cabin, and not each trip that
	// has a fare.
	fares := func(_ string, both, first, second float64) Programme {
		return Programme{Fares: func(over []NetLeg) map[string]float64 {
			switch {
			case len(over) == 2:
				return map[string]float64{"Y": both, "J": both}
			case over[0].Number == "0001":
				return map[string]float64{"Y": first, "J": first}
			}
			return map[string]float64{"Y": second, "J": second}
		}}
	}
	near := func(got, want float64) bool { return math.Abs(got-want) <= 0.01+want*1e-6 }
	main := m.Prices("XX", legs(100), fares("Y", 30000, 20000, 15000))
	if main == nil || main.Trips != 3 || !near(main.Bid("0001", "AAA", 0), 15000) || !near(main.Bid("0002", "HUB", 0), 15000) || !near(main.Bound[0], 3300000) {
		t.Fatalf("the main cabin's programme: %+v", main)
	}
	front := m.PricesIn("XX", "C", legs(10), fares("J", 300000, 200000, 150000))
	if front == nil || front.Legs != 2 || front.Trips != 3 || front.Priced != 2 {
		t.Fatalf("the programme of business: %+v; want 2 legs, 3 trips and 2 legs with a price", front)
	}
	if x, y := front.Bid("0001", "AAA", 0), front.Bid("0002", "HUB", 0); !near(x, 150000) || !near(y, 150000) || !near(front.Bound[0], 3300000) {
		t.Errorf("a seat of business is priced at %.2f and %.2f cents, and the programme earns %.2f; want 150000, 150000 and 3300000", x, y, front.Bound[0])
	}
	if m.PricesIn("XX", "W", legs(10), fares("W", 1, 1, 1)) != nil {
		t.Error("the programme of premium economy has prices, and no trip of that cabin has a record")
	}
	// The prices of a carrier's legs with those of its cabins in front.
	all := main.With("C", front).With("W", nil).With("Y", front)
	if all != main || all.In("Y") != main || all.In("") != main || all.In("C") != front || all.In("W") != nil || !reflect.DeepEqual(all.Cabins(), []string{"C"}) {
		t.Errorf("the prices by cabin: main %v, business %v, premium economy %v, cabins %v", all.In("Y") == main, all.In("C") == front, all.In("W"), all.Cabins())
	}
	if got := all.In("C").Bid("0001", "AAA", 0); !near(got, 150000) {
		t.Errorf("the price of a seat of business on leg 1 is %.2f, want 150000", got)
	}
	if got := all.In("W").Bid("0001", "AAA", 0); got != 0 {
		t.Errorf("a cabin with no programme has a price of %.2f", got)
	}
	// With no programme of the main cabin, the prices of business stand
	// alone, and the main cabin's legs have no price.
	alone := (*Prices)(nil).With("C", front)
	if alone == nil || alone.Legs != 0 || alone.In("C") != front || alone.Bid("0001", "AAA", 0) != 0 {
		t.Errorf("the prices of business alone: %+v", alone)
	}
	if (*Prices)(nil).With("C", nil) != nil || len((*Prices)(nil).Cabins()) != 0 {
		t.Error("no prices with no prices are some prices")
	}
}

// departures adds n departures to a record of 1 class, each with seats
// booked at a fare in the first time frame while a shopper looked. The
// revenue is in shares of the fare, as a record keeps it.
func departures(c *Cabin, n, seats int) {
	for i := 0; i < n; i++ {
		l := c.Begin()
		l.Expose(0, "Y", 1)
		l.Sale(0, "Y", "Y", seats, float64(seats))
		c.Record(l)
	}
}

// The network programme on the 2 legs of jetway's own example, read
// from the records of whole trips. Each leg may take 100 bookings. The
// trip over leg A alone draws 60 a departure at 200 dollars, the trip
// over leg B alone 80 at 150, and the trip over both 50 at 300. The
// best is 60 locals on A, 60 on B and 40 through, and a seat on either
// leg is worth 150 dollars. Every booking is in the first time frame,
// so from the second frame on nothing is to come and no leg has a
// price.
func TestTheNetworkProgrammeReadsTheTripsRecords(t *testing.T) {
	m := New()
	// A long memory, so each departure weighs the same.
	m.Departures = 1e7
	classes := []string{"Y"}
	a, b := Hop{"0001", "AAA"}, Hop{"0002", "HUB"}
	departures(m.Trip(TripKey("XX", a), classes), Warm, 60)
	departures(m.Trip(TripKey("XX", b), classes), Warm, 80)
	departures(m.Trip(TripKey("XX", a, b), classes), Warm, 50)
	// A trip with too few departures to forecast, and a trip over a leg
	// that is not flown today: the programme reads neither.
	departures(m.Trip(TripKey("XX", Hop{"0002", "HUB"}, Hop{"0009", "BBB"}), classes), Warm, 500)
	thin := m.Trip(TripKey("XX", Hop{"0003", "BBB"}), classes)
	departures(thin, Warm-1, 500)
	// Another carrier's trips are not this carrier's.
	departures(m.Trip(TripKey("ZZ", a), classes), Warm, 500)

	legs := []NetLeg{{Number: "0001", Board: "AAA", Off: "HUB", Limit: 100}, {Number: "0002", Board: "HUB", Off: "BBB", Limit: 100}, {Number: "0003", Board: "BBB", Off: "AAA", Limit: 100}}
	fares := func(over []NetLeg) map[string]float64 {
		switch {
		case len(over) == 2:
			return map[string]float64{"Y": 30000}
		case over[0].Number == "0001":
			return map[string]float64{"Y": 20000}
		}
		return map[string]float64{"Y": 15000}
	}
	p := m.Prices("xx", legs, Programme{Fares: fares})
	if p == nil {
		t.Fatal("the programme priced nothing")
	}
	if p.Legs != 3 || p.Trips != 3 || p.Products != 3 || p.Priced != 2 {
		t.Errorf("the programme had %d legs, %d trips and %d products, and priced %d legs; want 3, 3, 3 and 2", p.Legs, p.Trips, p.Products, p.Priced)
	}
	// A record keeps its sums in 32 bits: 1 part in a million.
	near := func(got, want float64) bool { return math.Abs(got-want) <= 0.01+want*1e-6 }
	if x, y, z := p.Bid("0001", "AAA", 0), p.Bid("2", "HUB", 0), p.Bid("0003", "BBB", 0); !near(x, 15000) || !near(y, 15000) || z != 0 {
		t.Errorf("in the first frame the legs are priced at %.2f, %.2f and %.2f cents; want 15000, 15000 and 0", x, y, z)
	}
	// 60 at 200 dollars, 60 at 150 and 40 at 300: 33,000 dollars.
	if !near(p.Bound[0], 3300000) {
		t.Errorf("the most the programme earns is %.2f cents, want 3300000", p.Bound[0])
	}
	for g := 1; g < Frames; g++ {
		if p.Bid("0001", "AAA", g) != 0 || p.Bid("0002", "HUB", g) != 0 || p.Bound[g] != 0 {
			t.Errorf("in frame %d, with nothing to come, leg 1 is priced at %.2f and leg 2 at %.2f", g, p.Bid("0001", "AAA", g), p.Bid("0002", "HUB", g))
		}
	}
	if _, ok := p.Of("0009", "BBB"); ok {
		t.Error("the programme has a price for a leg that is not flown")
	}
	if bids, ok := p.Of("0001", "AAA"); !ok || !near(bids[0], 15000) {
		t.Errorf("leg 1's prices by frame begin %.2f, %v", bids[0], ok)
	}
	var none *Prices
	if none.Bid("0001", "AAA", 0) != 0 {
		t.Error("no programme, and a leg has a price")
	}

	// An analyst halves the demand of the trips over leg 2. The trip
	// over leg 2 alone draws 40, and the trip over both legs takes the
	// mean of its 2 legs' multipliers, 0.75, and draws 37.5. Leg 1 then
	// has 97.5 for its 100 and leg 2 has 77.5: neither is filled, and
	// neither has a price.
	half := Programme{Fares: fares, Influence: func(leg NetLeg) inventory.Influence {
		if leg.Number != "0002" {
			return inventory.Influence{}
		}
		return inventory.Influence{Demand: func(int, string) float64 { return 0.5 }}
	}}
	q := m.Prices("XX", legs, half)
	if x, y := q.Bid("0001", "AAA", 0), q.Bid("0002", "HUB", 0); x != 0 || y != 0 {
		t.Errorf("with half the demand over leg 2 the legs are priced at %.2f and %.2f, want 0 and 0", x, y)
	}
	// 60 at 200, 40 at 150 and 37.5 at 300: 29,250 dollars.
	if !near(q.Bound[0], 2925000) {
		t.Errorf("with half the demand over leg 2 the programme earns %.2f cents, want 2925000", q.Bound[0])
	}

	// A leg's room in a frame is what it may take less what its own
	// record expects it to hold by then. Leg 1's record books 70 in the
	// first frame, so from the second frame it has 30 left. With the
	// same trips to come from the second frame, 60 locals at 200 and 50
	// through at 300 want its 30 seats, and the through passengers also
	// need leg 2.
	late := New()
	late.Departures = 1e7
	second := func(c *Cabin, seats int) {
		for i := 0; i < Warm; i++ {
			l := c.Begin()
			l.Expose(1, "Y", 1)
			l.Sale(1, "Y", "Y", seats, float64(seats))
			c.Record(l)
		}
	}
	second(late.Trip(TripKey("XX", a), classes), 60)
	second(late.Trip(TripKey("XX", a, b), classes), 50)
	leg := late.Cabin(Key("XX", "0001", "AAA", "Y"), classes)
	departures(leg, Warm, 70)
	r := late.Prices("XX", legs[:2], Programme{Fares: fares})
	// In the first frame leg 1 has 100 seats for 110: the 50 at 300 and
	// 50 of the 60 at 200, and its price is 200 dollars. From the second
	// frame it has 30 seats, the through passengers take them all, and
	// its price is 300 dollars.
	if x, y := r.Bid("0001", "AAA", 0), r.Bid("0001", "AAA", 1); !near(x, 20000) || !near(y, 30000) {
		t.Errorf("leg 1 is priced at %.2f in the first frame and %.2f in the second, want 20000 and 30000", x, y)
	}
	if y := r.Bid("0002", "HUB", 1); y != 0 {
		t.Errorf("leg 2, with 100 seats for 30 passengers, is priced at %.2f", y)
	}
	// The legs in another order are the same legs: each leg has its own
	// room, whatever its place in the list.
	turned := late.Prices("XX", []NetLeg{legs[1], legs[0]}, Programme{Fares: fares})
	if x, y, z := turned.Bid("0001", "AAA", 0), turned.Bid("0001", "AAA", 1), turned.Bid("0002", "HUB", 1); !near(x, 20000) || !near(y, 30000) || z != 0 {
		t.Errorf("with the legs in the other order leg 1 is priced at %.2f and %.2f and leg 2 at %.2f, want 20000, 30000 and 0", x, y, z)
	}
	// 1 leg of the 2 is short of seats, and it alone has a price.
	if turned.Priced != 1 || turned.Legs != 2 {
		t.Errorf("the programme found %d of %d legs short of seats, want 1 of 2", turned.Priced, turned.Legs)
	}

	// With no trip to forecast there is no programme.
	if New().Prices("XX", legs, Programme{Fares: fares}) != nil {
		t.Error("a carrier with no record of a trip has prices")
	}
}

// A whole trip as its record forecasts it, in cents.
func TestATripsForecast(t *testing.T) {
	m := New()
	m.Departures = 1e7
	key := TripKey("XX", Hop{"0001", "AAA"}, Hop{"0002", "HUB"})
	c := m.Trip(key, []string{"Y", "Q"})
	// Each departure: in the first frame Q is the lowest on sale for
	// half the shoppers, and books 6 in Q at 100 dollars and 2 in Y at
	// 300. For the other half Y alone is on sale and books 2. The top
	// fare is 300 dollars, and the record keeps revenue in shares of it.
	for i := 0; i < Warm; i++ {
		l := c.Begin()
		l.Expose(0, "Q", 1)
		l.Sale(0, "Q", "Q", 6, 6*100.0/300)
		l.Sale(0, "Q", "Y", 2, 2)
		l.Expose(0, "Y", 1)
		l.Sale(0, "Y", "Y", 2, 2)
		c.Record(l)
		c.Sold([Frames][]int{{4, 6}})
	}
	fares := func(class string) float64 { return map[string]float64{"Y": 30000, "Q": 10000}[class] }
	f := m.Forecast(key, inventory.Influence{}, fares)
	if f == nil || f.Departures != Warm || len(f.Hops) != 2 || !reflect.DeepEqual(f.Classes, []string{"Y", "Q"}) || !reflect.DeepEqual(f.Fares, []float64{30000, 10000}) {
		t.Fatalf("the forecast: %+v", f)
	}
	// A whole frame with Y alone draws 4 at 300 dollars, and Q on sale
	// adds 12 at 100: 16 in all, worth 2,400 dollars.
	near := func(got, want float64) bool { return math.Abs(got-want) < want*1e-5 }
	if !near(f.Demand[0][0], 4) || !near(f.Demand[0][1], 12) || !near(f.Value[0][0], 30000) || !near(f.Value[0][1], 10000) {
		t.Errorf("the first frame's demand is %v at %v cents, want 4 and 12 at 30000 and 10000", f.Demand[0], f.Value[0])
	}
	if d, r := f.ToCome(0); !near(d, 16) || !near(r, 240000) {
		t.Errorf("from the first frame %.3f are to come for %.0f cents, want 16 and 240000", d, r)
	}
	if d, _ := f.ToCome(1); d != 0 {
		t.Errorf("from the second frame %.3f are to come, want none", d)
	}
	// The record's bookings a departure: 4 in Y and 6 in Q.
	if !near(f.Curve[0][0], 4) || !near(f.Curve[0][1], 6) || f.Last[0][0] != 4 || f.Last[0][1] != 6 {
		t.Errorf("the record booked %v a departure and the last one %v", f.Curve[0], f.Last[0])
	}
	if m.Forecast(TripKey("XX", Hop{"7", "AAA"}), inventory.Influence{}, fares) != nil {
		t.Error("a trip with no record has a forecast")
	}
}

// The records of whole trips are saved with the flights' records and
// read back, and a carrier's forecaster is theirs too.
func TestTheTripsRecordsAreSavedAndRead(t *testing.T) {
	m := New()
	classes := []string{"Y", "Q"}
	key := TripKey("UA", Hop{"0117", "ORD"}, Hop{"0455", "DEN"})
	departures(m.Trip(key, classes), 3, 5)
	departures(m.Trip(TripKey("DL", Hop{"9", "ATL"}), classes), 2, 1)
	departures(m.Cabin(Key("UA", "0117", "ORD", "Y"), classes), 4, 9)
	m.SetDay(12)
	m.SetMethod("ua", inventory.Unconstrained)
	path := filepath.Join(t.TempDir(), "rm")
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}
	back := New()
	back.SetMethod("UA", inventory.Unconstrained)
	if err := back.Load(path); err != nil {
		t.Fatal(err)
	}
	if back.Len() != 1 || back.Trips() != 2 || !reflect.DeepEqual(back.TripKeys("ua"), []string{key}) {
		t.Fatalf("read back: %d cabins, %d trips, UA's trips %v", back.Len(), back.Trips(), back.TripKeys("ua"))
	}
	got := back.PeekTrip(key)
	if got == nil || got.Departures() != 3 || !reflect.DeepEqual(got.Classes(), classes) {
		t.Fatalf("the trip read back: %+v", got)
	}
	if got.h.Method != inventory.Unconstrained || !got.h.Complete || back.PeekTrip(TripKey("DL", Hop{"9", "ATL"})).h.Method != inventory.FareAdjusted {
		t.Errorf("a trip's record is read as its carrier reads its records, and as a complete log: method %v, complete %v", got.h.Method, got.h.Complete)
	}
	if day, ok := back.Day(); !ok || day != 12 {
		t.Errorf("the day read back is %d, %v", day, ok)
	}
	// A carrier that changes its forecaster changes it for its trips.
	back.SetMethod("UA", inventory.SalesAsDemand)
	if got.h.Method != inventory.SalesAsDemand {
		t.Errorf("after the carrier chose another forecaster its trip is read by %v", got.h.Method)
	}
	// A memory with no trips writes a file that reads back with none.
	bare := New()
	departures(bare.Cabin(Key("UA", "0117", "ORD", "Y"), classes), 1, 1)
	if err := bare.Save(path); err != nil {
		t.Fatal(err)
	}
	if err := back.Load(path); err != nil || back.Trips() != 0 || back.Len() != 1 {
		t.Errorf("a file with no trips: %v, %d trips, %d cabins", err, back.Trips(), back.Len())
	}
}

// A copy of one carrier's records is that carrier's records and no
// other's, and shares nothing with them.
//
// UA has a cabin with 4 departures of 9 bookings and a trip with 3
// departures of 5. The cabin's record of who came holds 8 departures of
// 100 bookings with 10 who did not come, and its limit is 108 for 100
// seats. DL has a cabin and a trip. The memory is long, so each
// departure weighs the same.
//
// The copy holds UA's cabin and trip with the same numbers. A fifth
// departure of 29 bookings is then added to the copy's cabin: its
// record books (4 x 9 + 29) / 5 = 13 a departure, and the carrier's own
// still books 9. A departure of 100 bookings with 50 who did not come
// is added to the copy's record of who came: 9 departures there, and 8
// in the carrier's own. The copy's limit is set to 100, and the
// carrier's own is 108.
func TestACopyOfACarriersRecords(t *testing.T) {
	m := New()
	m.Departures = 1e7
	classes := []string{"Y", "Q"}
	cabinKey := Key("UA", "0117", "ORD", "Y")
	tripKey := TripKey("UA", Hop{"0117", "ORD"}, Hop{"0455", "DEN"})
	cab := m.Cabin(cabinKey, classes)
	departures(cab, 4, 9)
	for i := 0; i < 8; i++ {
		cab.Show(100, 10)
	}
	cab.SetLimit(100, 108)
	cab.Sold([Frames][]int{{9, 0}})
	departures(m.Trip(tripKey, classes), 3, 5)
	departures(m.Cabin(Key("DL", "0009", "ATL", "Y"), classes), 2, 1)
	departures(m.Trip(TripKey("DL", Hop{"9", "ATL"}), classes), 2, 1)
	m.SetDay(12)
	m.SetMethod("ua", inventory.Unconstrained)

	c, err := m.CopyOf("ua")
	if err != nil {
		t.Fatal(err)
	}
	if c.Len() != 1 || c.Trips() != 1 || !reflect.DeepEqual(c.TripKeys("UA"), []string{tripKey}) || c.Peek(Key("DL", "0009", "ATL", "Y")) != nil {
		t.Fatalf("the copy holds %d cabins and %d trips, want UA's 1 and 1", c.Len(), c.Trips())
	}
	if day, ok := c.Day(); !ok || day != 12 || c.MethodOf("UA") != inventory.Unconstrained || c.Departures != 1e7 {
		t.Errorf("the copy is of day %d, %v, read by %v, with a memory of %v departures", day, ok, c.MethodOf("UA"), c.Departures)
	}
	twin, trip := c.Peek(cabinKey), c.PeekTrip(tripKey)
	if twin == nil || trip == nil || twin == cab || twin.h == cab.h {
		t.Fatalf("the copy's cabin %p and trip %p; the carrier's own cabin is %p", twin, trip, cab)
	}
	was, _ := cab.h.MarshalBinary()
	if got, _ := twin.h.MarshalBinary(); string(got) != string(was) || twin.h.Method != inventory.Unconstrained || !twin.h.Complete || twin.h.Salt != cab.h.Salt {
		t.Errorf("the copy's record is not the carrier's own, number for number, or is not read as it is")
	}
	rate, _, _ := twin.ShowRate(100)
	if twin.Departures() != 4 || twin.Shown() != 8 || math.Abs(rate-0.9) > 1e-9 || twin.Limit(100) != 108 || !reflect.DeepEqual(twin.Last(), cab.Last()) || trip.Departures() != 3 || trip.h.Method != inventory.Unconstrained {
		t.Errorf("the copy's cabin: %d departures, %d of who came at %.3f, a limit of %d, last %v; its trip: %d departures", twin.Departures(), twin.Shown(), rate, twin.Limit(100), twin.Last(), trip.Departures())
	}

	// What is added to the copy is not added to the carrier's own.
	departures(twin, 1, 29)
	twin.Show(100, 50)
	twin.SetLimit(100, 100)
	twin.Sold([Frames][]int{{29, 0}})
	departures(trip, 1, 5)
	near := func(got, want float64) bool { return math.Abs(got-want) < want*1e-5 }
	if got := twin.Curve()[0][0]; twin.Departures() != 5 || !near(got, 13) || twin.Shown() != 9 || twin.Limit(100) != 100 || trip.Departures() != 4 {
		t.Errorf("after a fifth departure the copy books %.3f a departure over %d, want 13 over 5", got, twin.Departures())
	}
	if got := cab.Curve()[0][0]; cab.Departures() != 4 || !near(got, 9) || cab.Shown() != 8 || cab.Limit(100) != 108 || cab.Last()[0][0] != 9 || m.PeekTrip(tripKey).Departures() != 3 {
		t.Errorf("the carrier's own cabin now books %.3f a departure over %d, with %d of who came and a limit of %d; want 9 over 4, 8 and 108", got, cab.Departures(), cab.Shown(), cab.Limit(100))
	}
	if now, _ := cab.h.MarshalBinary(); string(now) != string(was) {
		t.Error("the carrier's own record changed when the copy learned")
	}
	// A carrier with no record has an empty copy.
	if none, err := m.CopyOf("ZZ"); err != nil || none.Len() != 0 || none.Trips() != 0 {
		t.Errorf("the copy of a carrier with no record: %v", err)
	}
}
