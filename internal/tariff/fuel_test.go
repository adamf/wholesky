package tariff

import (
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/fare"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/world"
)

// fuelWorld is 3 airports of the United States and London. United flies
// Denver to Chicago and Chicago to Miami, so it sells Denver to Miami
// over Chicago. Spirit flies Chicago to Denver, and British Airways
// London to New York.
func fuelWorld() *world.Manifest {
	return &world.Manifest{
		Airports: []world.Airport{usAirport("ORD", 41.98, -87.90), usAirport("DEN", 39.86, -104.67), usAirport("MIA", 25.79, -80.29), usAirport("JFK", 40.64, -73.78),
			{IATA: "LHR", Country: "United Kingdom", TZ: "Europe/London", Lat: 51.47, Lon: -0.45}},
		Flights: []world.Flight{{Carrier: "UA", From: "DEN", To: "ORD", KM: 1430}, {Carrier: "UA", From: "ORD", To: "MIA", KM: 1930},
			{Carrier: "NK", From: "ORD", To: "DEN", KM: 1430}, {Carrier: "BA", From: "LHR", To: "JFK", KM: 5540}},
	}
}

// byBasis is the fares of a market by fare basis code.
func byBasis(fs []fare.Fare) map[string]int64 {
	out := map[string]int64{}
	for _, f := range fs {
		out[f.Basis+"/"+f.Brand] = f.OneWay.Amount
	}
	return out
}

// Each fare of a market has the fuel part of its carrier, the same amount
// for each class. The world here says 3 dollars for a flight and 1 cent
// for each kilometre.
//
// Denver to Chicago is 1,430 km: 300 + 1,430 = 1,730 cents on each fare,
// and on the fare of a contract after its discount. Denver to Miami is
// sold over Chicago, and the great circle is 2,748 km: 300 + 2,748 for
// the market's length and 300 more for the second take-off, 3,348 cents.
// A carrier whose fuel part is 0 files the fares that a tariff with no
// fuel files, to the cent.
func TestEachFareHasItsFuelPart(t *testing.T) {
	plain, tf := FromManifest(fuelWorld()), FromManifest(fuelWorld())
	type ask struct {
		carrier string
		km      int
	}
	var asked []ask
	tf.Fuel = func(carrier string, km int) int64 {
		asked = append(asked, ask{carrier, km})
		if carrier == "NK" {
			return 0
		}
		return 300 + int64(km)
	}
	was, now := byBasis(plain.Filed("UA", "DEN", "ORD")), byBasis(tf.Filed("UA", "DEN", "ORD"))
	// The ladder has 17 classes, and United has 2 fares of a contract.
	if len(was) != 19 || len(now) != len(was) {
		t.Fatalf("United files %d fares from Denver to Chicago, and %d with a fuel part; want 19", len(was), len(now))
	}
	for basis, amount := range was {
		if now[basis] != amount+1730 {
			t.Errorf("%s is %d cents with the fuel part and %d without: want 1,730 more", basis, now[basis], amount)
		}
	}
	if len(asked) != 1 || asked[0] != (ask{"UA", 1430}) {
		t.Errorf("the tariff asked for the fuel part as %+v, want 1 time for UA over 1,430 km", asked)
	}
	// The fare over a connection.
	if km := tf.Distance("DEN", "MIA"); km != 2748 {
		t.Fatalf("Denver to Miami is %d km in this world, want 2,748", km)
	}
	asked = nil
	was, now = byBasis(plain.Filed("UA", "DEN", "MIA")), byBasis(tf.Filed("UA", "DEN", "MIA"))
	for basis, amount := range was {
		if now[basis] != amount+3348 {
			t.Errorf("over Chicago, %s is %d cents with the fuel part and %d without: want 3,348 more", basis, now[basis], amount)
		}
	}
	if len(was) == 0 || len(asked) != 2 || asked[0] != (ask{"UA", 2748}) || asked[1] != (ask{"UA", 0}) {
		t.Errorf("%d fares over Chicago, and the tariff asked %+v: want the market's length and then a flight of no length", len(was), asked)
	}
	// A flight between 2 countries has the part in its fares too: 300 +
	// 5,540 cents from London to New York, and no fee of the carrier.
	was, now = byBasis(plain.Filed("BA", "LHR", "JFK")), byBasis(tf.Filed("BA", "LHR", "JFK"))
	for basis, amount := range was {
		if now[basis] != amount+5840 {
			t.Errorf("London to New York, %s is %d cents with the fuel part and %d without: want 5,840 more", basis, now[basis], amount)
		}
	}
	for _, x := range tf.TaxesOn([]fare.Segment{{Carrier: "BA", Origin: "LHR", Destination: "JFK"}}) {
		if x.CarrierImposed {
			t.Errorf("London to New York has the fee %+v of the carrier: the fuel part is in the fare", x)
		}
	}
	if len(was) == 0 {
		t.Error("British Airways files no fare from London to New York")
	}
	// No fuel part: the fares of a tariff that knows no fuel.
	was, now = byBasis(plain.Fares("NK", "ORD", "DEN")), byBasis(tf.Fares("NK", "ORD", "DEN"))
	for basis, amount := range was {
		if now[basis] != amount {
			t.Errorf("Spirit's %s is %d cents with a fuel part of 0 and %d with none", basis, now[basis], amount)
		}
	}
	if len(was) == 0 || len(now) != len(was) {
		t.Errorf("Spirit files %d fares, and %d with a fuel part of 0", len(was), len(now))
	}
	// The fuel part is in the fare, and the taxes have no fee of the
	// carrier for it.
	dep := time.Date(2026, 6, 10, 11, 0, 0, 0, time.UTC)
	req := fare.Request{Segments: []fare.Segment{{Carrier: "UA", Origin: "DEN", Destination: "ORD", Class: "Y", Depart: dep}}, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.AddDate(0, 0, -5)}
	q0, err0 := fare.Price(plain, req)
	q, err := fare.Price(tf, req)
	if err0 != nil || err != nil {
		t.Fatal(err0, err)
	}
	// The excise of 7.5 % is on the base fare: 1,730 cents more of fare is
	// 129 cents more of tax, and the fare engine rounds each to a cent.
	if q.Base.Amount != q0.Base.Amount+1730 || q.CarrierFees.Amount != 0 || q.Taxes.Amount-q0.Taxes.Amount < 129 || q.Taxes.Amount-q0.Taxes.Amount > 130 {
		t.Errorf("full fare from Denver to Chicago: base %d and taxes %d with the fuel part, %d and %d without, and %d of the carrier's own fees", q.Base.Amount, q.Taxes.Amount, q0.Base.Amount, q0.Taxes.Amount, q.CarrierFees.Amount)
	}
}

// A brand's step is a share of the lowest regular fare as it is filed,
// with its fuel part. The fare of class V from Denver to Chicago is
// 166.00 dollars, and 183.30 with 1,730 cents of fuel. A step of -0.20
// is rounded to a whole dollar: 33 dollars, and 37 with the fuel part.
func TestABrandsStepIsOfTheFareWithItsFuelPart(t *testing.T) {
	tf := FromManifest(fuelWorld())
	tf.Fuel = func(string, int) int64 { return 0 }
	l := brand.Default("UA")
	if !l.SetStep("Y", "BASIC", -0.20) {
		t.Fatal("United's default ladder has no basic brand")
	}
	tf.SetLadder("UA", l)
	find := func(class, code string) int64 {
		for _, f := range tf.Fares("UA", "DEN", "ORD") {
			if f.Class == class && f.Brand == code && len(f.Rule.Sale.Accounts) == 0 {
				return f.OneWay.Amount
			}
		}
		t.Fatalf("no fare of class %s as %s", class, code)
		return 0
	}
	low0 := LowestFare(tf, "UA", "DEN", "ORD")
	main0, basic0 := find("K", "MAIN"), find("K", "BASIC")
	b, _ := l.Find("BASIC")
	if basic0 != main0+b.StepCents(low0) || b.StepCents(low0) >= 0 {
		t.Fatalf("with no fuel part, basic is %d and main %d with a lowest fare of %d", basic0, main0, low0)
	}
	tf.Fuel = func(string, int) int64 { return 1730 }
	low := LowestFare(tf, "UA", "DEN", "ORD")
	main, basic := find("K", "MAIN"), find("K", "BASIC")
	if low != low0+1730 || main != main0+1730 {
		t.Errorf("the lowest fare is %d and main is %d with the fuel part; want %d and %d", low, main, low0+1730, main0+1730)
	}
	// 0.20 of 166.00 dollars is 33.20, which is 33 dollars. 0.20 of 183.30
	// is 36.66, which is 37 dollars.
	if low0 != 16600 || b.StepCents(low0) != -3300 {
		t.Errorf("the lowest fare with no fuel part is %d cents and the step %d; want 16600 and -3300", low0, b.StepCents(low0))
	}
	if basic != main+b.StepCents(low) || b.StepCents(low) != -3700 {
		t.Errorf("basic is %d under main with the fuel part and %d without: the step of -0.20 on 183.30 dollars is 37 dollars", main-basic, main0-basic0)
	}
}

// When fuel costs less than in the months of the fares, the fuel part is
// under 0. It takes no more than half of the lowest fare of the ladder,
// in whole dollars, so no fare is given away.
func TestTheFuelPartTakesNoMoreThanHalfOfTheLowestFare(t *testing.T) {
	plain, tf := FromManifest(fuelWorld()), FromManifest(fuelWorld())
	cheapest := func(t *Synthetic) int64 {
		low := int64(0)
		for _, f := range t.Filed("NK", "ORD", "DEN") {
			if low == 0 || f.OneWay.Amount < low {
				low = f.OneWay.Amount
			}
		}
		return low
	}
	n := cheapest(plain)
	if n < 4000 || n%100 != 0 {
		t.Fatalf("Spirit's lowest fare from Chicago to Denver is %d cents", n)
	}
	tf.Fuel = func(string, int) int64 { return -700 }
	if got := cheapest(tf); got != n-700 {
		t.Errorf("with 7 dollars less of fuel the lowest fare is %d cents, want %d", got, n-700)
	}
	tf.Fuel = func(string, int) int64 { return -1000000 }
	if got, want := cheapest(tf), n-(n/200)*100; got != want || got <= 0 {
		t.Errorf("with a fuel part far under 0 the lowest fare is %d cents, want %d: half of %d in whole dollars", got, want, n)
	}
}

// The fuel part is the world's to say, as the surcharge is, and the
// world's answer can need the tariff's lock (lock_test.go). The tariff
// asks with its lock free.
func TestTheFuelPartIsAskedWithTheTariffsLockFree(t *testing.T) {
	tf := FromManifest(fuelWorld())
	tf.Fuel = func(carrier string, km int) int64 {
		tf.SetMarketMultiplier(carrier, "ORD", "MIA", 1.0)
		return 500
	}
	done := make(chan int, 1)
	go func() { done <- len(tf.Fares("UA", "DEN", "MIA")) }()
	select {
	case n := <-done:
		if n == 0 {
			t.Fatal("no fare from Denver to Miami")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the tariff asked for the fuel part with its lock held: a writer inside the answer never got in")
	}
}
