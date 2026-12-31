package sim

import (
	"context"
	"encoding/json"
	"math"
	"math/rand"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/fare"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/fuel"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// fuelEconomy is an economy with a price of fuel and no world: day 0 is
// the date, and the fleets are those of the flights.
func fuelEconomy(date string, flights []world.Flight) *economy {
	day, err := time.Parse("2006-01-02", date)
	if err != nil {
		panic(err)
	}
	e := &economy{fuel: fuel.New(day, 1), index: map[int]float64{}, hedges: map[string][]fuel.Hedge{}, burn: map[string]float64{},
		seatFuel: seatFuels(flights), paid: map[string]paidFuel{}}
	for _, f := range flights {
		e.burn[f.Carrier] += fuel.Gallons(fuel.Burn(f.Equipment, f.Seats, f.KM))
	}
	return e
}

// The level of the months of the fares is worked out from the record. The
// fares are fitted to April 2025 to March 2026. A carrier pays on the mean
// of 60 days, so the level is the mean of that index over the 365 days,
// and not the mean of the spot price, which is 2.23 dollars with the rise
// of March 2026 in it.
func TestTheFuelOfTheFareMonthsIsTheRecords(t *testing.T) {
	m := fuel.New(time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC), 1)
	var sum float64
	n := 0
	for ; m.Date(n).Before(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)); n++ {
		if !m.Recorded(n) {
			t.Fatalf("%s is after the end of the record", m.Date(n).Format("2006-01-02"))
		}
		sum += m.Index(n)
	}
	if mean := sum / float64(n); n != 365 || math.Abs(mean-fareFuel) > 0.005 {
		t.Errorf("the mean of the index over the %d days of the months of the fares is %.4f dollars a gallon, and the constant is %.2f", n, mean, fareFuel)
	}
	// 1,000 yen a barrel at 158.44 yen for a dollar is 6.3115 dollars a
	// barrel, and over 42 gallons it is 15.03 cents.
	if step := 1000 / 158.44 / 42; math.Abs(step-fuelStep) > 0.0005 {
		t.Errorf("1 step is %.4f dollars a gallon, and 1,000 yen a barrel is %.4f", fuelStep, step)
	}
}

// The steps of the price are whole, and count toward 0. On 26 January
// 2026 the index is 1.972 dollars: 0.148 under the 2.12 of the months of
// the fares, which is less than 1 step of 0.15, so there is no step. On
// 30 September 2026 it is 4.057: 1.937 over, 12.9 steps, so 12. On 1
// October 2026 it is 4.084: 1.964 over, 13.1 steps, so 13. On 15 May 2020
// it is 0.632: 1.488 under, 9.9 steps, so 9 down.
func TestTheStepsOfThePriceOfFuel(t *testing.T) {
	for _, c := range []struct {
		date  string
		index float64
		steps int
	}{{"2026-01-26", 1.972, 0}, {"2025-11-26", 2.196, 0}, {"2026-09-30", 4.057, 12}, {"2026-10-01", 4.084, 13}, {"2020-05-15", 0.632, -9}} {
		e := fuelEconomy(c.date, nil)
		if got := e.fuelIndex(0); math.Abs(got-c.index) > 0.0006 {
			t.Errorf("%s: the index is %.4f dollars a gallon, want %.3f", c.date, got, c.index)
		}
		if got := e.fuelSteps("UA", 0); got != c.steps {
			t.Errorf("%s: %d steps at an index of %.3f, want %d", c.date, got, c.index, c.steps)
		}
	}
	// The day before 1 October 2026 is 30 September: the steps of a
	// world move at midnight.
	e := fuelEconomy("2026-10-01", nil)
	if was, now := e.fuelSteps("UA", -1), e.fuelSteps("UA", 0); was != 12 || now != 13 {
		t.Errorf("30 September and 1 October 2026 have %d and %d steps, want 12 and 13", was, now)
	}
}

// The fuel of a seat is the carrier's own. An Airbus A320 of 180 seats
// burns 816 kg in the landing and take-off cycle, 274 kg more for a
// flight and 2.773 kg for a kilometre, over a route 5 % longer than the
// great circle. For a seat that is 1,090 / 180 = 6.0556 kg for a flight,
// which is 1.9920 gallons at 3.04 kg, and 2.773 x 1.05 / 180 = 0.016176
// kg for a kilometre, which is 0.0053210 gallons.
//
// A Boeing 777-300ER of 360 seats has 2,907 + 278 = 3,185 kg for a flight
// and 9.214 kg for a kilometre. A carrier with 1 flight of each, of 1,000
// km and of 8,000 km, has (1,090 + 3,185) / 540 = 7.9167 kg for a seat
// and a flight, 2.6042 gallons. For a kilometre it has (2.773 x 1.05 x
// 1,000 + 9.214 x 1.05 x 8,000) / (180 x 1,000 + 360 x 8,000) = 80,309.25
// / 3,060,000 = 0.026245 kg, 0.0086332 gallons.
//
// A passenger has the fuel of a seat over 0.82. On the A320 over 1,609 km
// that is (1.9920 + 0.0053210 x 1,609) / 0.82 = 12.870 gallons.
func TestTheFuelOfASeatIsTheCarriersOwn(t *testing.T) {
	a320 := world.Flight{Carrier: "NK", Equipment: "320", Seats: 180, KM: 1000}
	wide := world.Flight{Carrier: "UA", Equipment: "77W", Seats: 360, KM: 8000}
	sf := seatFuels([]world.Flight{a320, {Carrier: "UA", Equipment: "320", Seats: 180, KM: 1000}, wide,
		// A flight with no seats or no length is not in the sums.
		{Carrier: "NK", Equipment: "77W", Seats: 0, KM: 8000}, {Carrier: "NK", Equipment: "77W", Seats: 360, KM: 0}})
	near := func(got, want float64) bool { return math.Abs(got-want) < want*0.0001 }
	if nk := sf["NK"]; !near(nk.fixed, 1.9920) || !near(nk.perKM, 0.0053210) {
		t.Errorf("Spirit's A320: %.4f gallons for a seat and a flight and %.7f for a kilometre, want 1.9920 and 0.0053210", nk.fixed, nk.perKM)
	}
	if ua := sf["UA"]; !near(ua.fixed, 2.6042) || !near(ua.perKM, 0.0086332) {
		t.Errorf("United's 2 flights: %.4f gallons for a seat and a flight and %.7f for a kilometre, want 2.6042 and 0.0086332", ua.fixed, ua.perKM)
	}
	// The schedule as 1 fleet: 3 flights, (1,090 + 1,090 + 3,185) / 720 =
	// 7.4514 kg, 2.4511 gallons.
	if all := sf[""]; !near(all.fixed, 2.4511) {
		t.Errorf("the whole schedule: %.4f gallons for a seat and a flight, want 2.4511", all.fixed)
	}
	e := fuelEconomy("2026-10-01", []world.Flight{a320})
	if got := e.passengerGallons("NK", 1609); !near(got, 12.870) {
		t.Errorf("a passenger of Spirit over 1,609 km burns %.3f gallons, want 12.870", got)
	}
	// A carrier with no flight in the world has the figure of the world.
	if got := e.passengerGallons("ZZ", 1609); !near(got, 12.870) {
		t.Errorf("a carrier with no flight has %.3f gallons for a passenger over 1,609 km, want the world's 12.870", got)
	}
}

// The fuel part of a flight, worked by hand. The world is 1 October 2026:
// the index is 4.084 dollars a gallon, 13 steps of 15 cents over the
// months of the fares, which is 1.95 dollars. Each carrier flies the
// A320 of the test before: 12.870 gallons for a passenger over 1,609 km,
// and 1.9920 / 0.82 = 2.4293 gallons over no distance.
//
//   - Over 1,609 km: 1.95 x 12.870 = 25.10 dollars, so 25 dollars.
//   - A flight of no length, the second take-off of a connection: 1.95 x
//     2.4293 = 4.74 dollars, so 5 dollars.
//   - At a share of 0.5: 12.55 dollars, so 13 dollars. At 0: nothing.
func TestTheFuelPartOfAFlight(t *testing.T) {
	flights := []world.Flight{{Carrier: "UA", Equipment: "320", Seats: 180, KM: 1000}, {Carrier: "NK", Equipment: "320", Seats: 180, KM: 1000}}
	s := &Sim{econ: fuelEconomy("2026-10-01", flights), commerce: &commerce{fuelShare: map[string]float64{}}}
	for _, c := range []struct {
		carrier string
		km      int
		cents   int64
	}{{"UA", 1609, 2500}, {"ua", 1609, 2500}, {"UA", 0, 500}, {"NK", 1609, 2500}} {
		if cents := s.fuelPart(c.carrier, c.km); cents != c.cents {
			t.Errorf("%s over %d km: %d cents, want %d", c.carrier, c.km, cents, c.cents)
		}
	}
	// The share is the carrier's own.
	if share, own := s.fuelShare("UA"); share != 1 || own {
		t.Errorf("with no lever United passes on %.2f, own %v: the rule of the autopilot is all of it", share, own)
	}
	s.setFuelShare("ua", 0.5, false)
	if cents := s.fuelPart("UA", 1609); cents != 1300 {
		t.Errorf("at a share of 0.5 the part is %d cents, want 1,300", cents)
	}
	if cents := s.fuelPart("NK", 1609); cents != 2500 {
		t.Errorf("United's share changed Spirit's part to %d cents", cents)
	}
	s.setFuelShare("UA", 0, false)
	if cents := s.fuelPart("UA", 1609); cents != 0 {
		t.Errorf("at a share of 0 the part is %d cents", cents)
	}
	if got := s.fuelPolicyText("UA"); got != "off" {
		t.Errorf("the policy of a share of 0 is %q", got)
	}
	// The lever takes no share over 2 and none under 0.
	s.setFuelShare("UA", 7, false)
	if share, own := s.fuelShare("UA"); share != 2 || !own {
		t.Errorf("a share of 7 is kept as %.2f, own %v; want 2", share, own)
	}
	s.setFuelShare("UA", -1, false)
	if share, _ := s.fuelShare("UA"); share != 0 {
		t.Errorf("a share of -1 is kept as %.2f, want 0", share)
	}
	s.setFuelShare("UA", 0, true)
	if share, own := s.fuelShare("UA"); share != 1 || own || s.fuelPolicyText("UA") != "100 % of the fuel, the rule of the autopilot" {
		t.Errorf("after clear United passes on %.2f, own %v, and the policy is %q", share, own, s.fuelPolicyText("UA"))
	}
	if got := s.fuelSharesNow(); got != nil {
		t.Errorf("no lever is set, and the state has the shares %v", got)
	}
	// Fuel under the level of the fares: 15 May 2020 is 9 steps down,
	// 1.35 dollars. 1.35 x 12.870 = 17.37, so the fare is 17 dollars
	// lower.
	s = &Sim{econ: fuelEconomy("2020-05-15", flights), commerce: &commerce{fuelShare: map[string]float64{}}}
	if cents := s.fuelPart("UA", 1609); cents != -1700 {
		t.Errorf("9 steps down: %d cents, want -1,700", cents)
	}
	// A world with no economy has no fuel part, its list of fares has
	// none, and its lever is refused.
	bare := &Sim{tariff: tariff.FromManifest(&world.Manifest{})}
	if cents := bare.fuelPart("UA", 1609); cents != 0 {
		t.Errorf("a world with no economy has a fuel part of %d cents", cents)
	}
	if _, has := bare.faresView()["fuel"]; has {
		t.Error("the list of fares of a world with no economy has a fuel part")
	}
	if _, err := bare.actFuelFares("UA", airline.Action{Kind: "fuelfares", Count: 50}); err == nil {
		t.Error("a world with no economy took the lever")
	}
	bare.loadFares(&savedFares{Fuel: map[string]float64{"UA": 0.5}})
	if got := bare.fuelSharesNow(); got != nil {
		t.Errorf("a world with no commerce has the shares %v", got)
	}
	// A share alone is in the fares of the state file, with no
	// multiplier, and a world with no seats says nothing at midnight.
	s = &Sim{econ: fuelEconomy("2026-10-01", flights), commerce: &commerce{fuelShare: map[string]float64{}}, tariff: tariff.FromManifest(&world.Manifest{}),
		Tenants: map[string]*host.Tenant{"UA": nil}}
	if now := s.faresNow(); now != nil {
		t.Errorf("with no multiplier and no share the state file has the fares %+v", now)
	}
	s.setFuelShare("UA", 0.5, false)
	if now := s.faresNow(); now == nil || now.Fuel["UA"] != 0.5 || len(now.Carriers) != 0 {
		t.Errorf("with a share alone the state file has the fares %+v", now)
	}
	// The steps went from 12 to 13 at midnight, and this world has no
	// registry of seats to tell.
	s.tapeFuelFares()
	// A world with an economy and no commerce has the rule of the
	// autopilot.
	if cents := (&Sim{econ: fuelEconomy("2026-10-01", flights)}).fuelPart("UA", 1609); cents != 2500 {
		t.Errorf("with no commerce the part is %d cents, want the 2,500 of the rule", cents)
	}
}

// The travellers of a market follow the fuel part of the market, worked
// by hand. The world is 1 October 2026: 13 steps, 1.95 dollars. The
// schedule is A320s of 180 seats over 1,000 km, as in the test before:
// 12.870 gallons for a passenger over 1,609 km and 2.4293 over no
// distance.
//
//   - The fuel part of a flight of 1,609 km for a carrier with no hedge
//     is 1.95 x 12.870 = 25.10, so 25 dollars, and of no length 4.74, so 5
//     dollars. No lever of a carrier moves it.
//   - Spirit has a swap and pays 9 steps: 1.35 x 12.870 = 17.37 dollars at
//     the rule. United has its lever at 0 and no hedge: 25.10 at the
//     rule. A market that United flies with 300 seats and Spirit with 100
//     has (25.10 x 300 + 17.37 x 100) / 400 = 23.17, so 23 dollars. A
//     market that Spirit flies alone has 17 dollars. A market that no
//     carrier flies nonstop has the part of the home carrier of its
//     origin, and 25 dollars where the origin has none.
//   - A lowest regular fare of 165 dollars is 190 dollars with the part.
//     9 steps down the part of a carrier is -17 dollars and the fare is
//     148. A part of -99 dollars takes 82, half of the fare in whole
//     dollars, and leaves 83.
//   - The mean fare of that market is 165 x 1.21 = 199.65 dollars. With
//     25 dollars more it is 1.12522 times that, and the travellers are
//     1.12522 to the power of -0.8: 0.9099. With 17 dollars less they are
//     0.91485 to the power of -0.8: 1.0738.
//   - The tariff has 0.8 of the line for 2 airports that it does not
//     know. The line of 1,609 km is 199.98 dollars, so the lowest regular
//     fare is 199.98 x 0.8 / 1.21 = 132.22: 132 dollars, and 157 with the
//     part. The travellers are (1 + 25 / 159.72) to the power of -0.8:
//     0.8902.
func TestTheTravellersOfAMarketFollowItsFuel(t *testing.T) {
	flights := []world.Flight{{Carrier: "UA", Equipment: "320", Seats: 180, KM: 1000}, {Carrier: "NK", Equipment: "320", Seats: 180, KM: 1000}}
	s := &Sim{econ: fuelEconomy("2026-10-01", flights), tariff: tariff.FromManifest(&world.Manifest{}),
		commerce: &commerce{fuelShare: map[string]float64{}, home: map[string]string{"SSS": "NK"},
			seats: map[string]map[string]int{"CCC/DDD": {"UA": 300, "NK": 100}, "EEE/FFF": {"NK": 100}}}}
	if got := s.marketFuel("AAA", "BBB", 1609); got != 2500 {
		t.Errorf("the fuel part of a market of 1,609 km is %d cents, want 2,500", got)
	}
	if got := s.marketFuel("", "", 0); got != 500 {
		t.Errorf("the fuel part of a flight of no length is %d cents, want 500", got)
	}
	s.setFuelShare("UA", 0, false)
	s.econ.burn["NK"] = 1000
	s.econ.hedges["NK"] = []fuel.Hedge{{Kind: fuel.Swap, Strike: 3.00, Gallons: 500, From: 0, To: 100}}
	if ua, nk := s.fuelPart("UA", 1609), s.fuelPart("NK", 1609); ua != 0 || nk != 1700 {
		t.Fatalf("with a lever at 0 United carries %d cents, and with a swap Spirit carries %d; want 0 and 1,700 (9 steps: 1.35 x 12.870 = 17.37)", ua, nk)
	}
	for _, c := range []struct {
		o, d string
		want int64
	}{{"AAA", "BBB", 2500}, {"CCC", "DDD", 2300}, {"DDD", "CCC", 2300}, {"EEE", "FFF", 1700}, {"SSS", "BBB", 1700}, {"BBB", "SSS", 2500}} {
		if got := s.marketFuel(c.o, c.d, 1609); got != c.want {
			t.Errorf("%s-%s: the fuel part of the market is %d cents, want %d", c.o, c.d, got, c.want)
		}
	}
	// United's lever at 2 does not move the part of its market.
	s.setFuelShare("UA", 2, false)
	if got, ua := s.marketFuel("CCC", "DDD", 1609), s.fuelPart("UA", 1609); got != 2300 || ua != 5000 {
		t.Errorf("with United's lever at 2 the market has %d cents and United carries %d; want 2,300 and 5,000", got, ua)
	}
	s.setFuelShare("UA", 0, false)
	// The view of a carrier has the part of the market beside its own: at
	// 1,000 miles, which is 1,609 km, 25 dollars for the market and 17
	// for Spirit with its swap.
	if v := s.fuelFareOf("NK"); v.Parts[2].Miles != 1000 || v.Parts[2].Cents != 1700 || v.Parts[2].Market != 2500 ||
		!strings.HasSuffix(v.Text, "A fare of 1,000 miles has $17 of fuel in it, and the part of a carrier with no hedge is $25.") {
		t.Errorf("the view of Spirit has %+v at 1,000 miles and the text %q; want 1,700 cents, 2,500 for a carrier with no hedge, and both in the text", v.Parts[2], v.Text)
	}
	for _, c := range []struct{ base, part, want int64 }{{16500, 2500, 19000}, {16500, 0, 16500}, {16500, -1700, 14800}, {16500, -9900, 8300}} {
		if got := fareWithFuel(c.base, c.part); got != c.want {
			t.Errorf("a fare of %d cents with a part of %d is %d, want %d", c.base, c.part, got, c.want)
		}
	}
	for _, c := range []struct {
		base, part int64
		want       float64
	}{{16500, 2500, 0.9099}, {16500, 0, 1}, {16500, -1700, 1.0738}, {0, 2500, 1}} {
		if got := fuelCount(c.base, c.part); math.Abs(got-c.want) > 0.00006 {
			t.Errorf("a fare of %d cents with a part of %d has %.4f of its travellers, want %.4f", c.base, c.part, got, c.want)
		}
	}
	if got := s.travellerFare("AAA", "BBB", 1609); got != 15700 {
		t.Errorf("a traveller's money is measured from %d cents, want 15,700", got)
	}
	if got := s.baseFare("AAA", "BBB", 1609); got != 13200 {
		t.Errorf("the lowest regular fare of the months of the fares is %d cents, want 13,200", got)
	}
	if got := s.fuelDemand("AAA", "BBB", 1609); math.Abs(got-0.8902) > 0.00006 {
		t.Errorf("the market has %.4f of its travellers, want 0.8902", got)
	}
	// A world with no economy has no fuel part of a market.
	bare := &Sim{tariff: tariff.FromManifest(&world.Manifest{})}
	if part, count, fare := bare.marketFuel("AAA", "BBB", 1609), bare.fuelDemand("AAA", "BBB", 1609), bare.travellerFare("AAA", "BBB", 1609); part != 0 || count != 1 || fare != 13200 {
		t.Errorf("a world with no economy has a part of %d cents, %.4f of the travellers and a fare of %d; want 0, 1 and 13,200", part, count, fare)
	}
}

// The fuel part of a market is of the UTC day of the world, also when 2
// of its carriers are in 2 operating days: a traveller compares them at 1
// moment. A carrier's own fares have the part of its own day.
//
// The economy begins on 30 September 2026, 12 steps over the months of
// the fares, and the UTC day of the world is the day after: 1 October,
// 13 steps. United is in that day. Spirit is still in the operating day
// before. Each flies the A320 of the tests before: 12.870 gallons for a
// passenger over 1,609 km.
//
//   - United's own fares carry 13 steps: 1.95 x 12.870 = 25.10, so 25
//     dollars. Spirit's carry the 12 steps of its day: 1.80 x 12.870 =
//     23.17, so 23 dollars.
//   - The market that United flies with 100 seats and Spirit with 300
//     has 25 dollars: each carrier at the 13 steps of the UTC day. With
//     each carrier's own day it would have (25.10 x 100 + 23.17 x 300) /
//     400 = 23.65, so 24 dollars.
//   - The market that Spirit flies alone has 25 dollars and not 23, and
//     so has the market of its home airport that no carrier flies.
func TestAMarketHasTheFuelPartOfTheUTCDay(t *testing.T) {
	flights := []world.Flight{{Carrier: "UA", Equipment: "320", Seats: 180, KM: 1000}, {Carrier: "NK", Equipment: "320", Seats: 180, KM: 1000}}
	s := &Sim{econ: fuelEconomy("2026-09-30", flights), tariff: tariff.FromManifest(&world.Manifest{}),
		commerce: &commerce{fuelShare: map[string]float64{}, home: map[string]string{"SSS": "NK"},
			seats: map[string]map[string]int{"CCC/DDD": {"UA": 100, "NK": 300}, "EEE/FFF": {"NK": 100}, "GGG/HHH": {"UA": 100}}}}
	s.econ.setUTCDay(1)
	s.setBack(map[string]bool{"NK": true}, nil)
	if ua, nk := s.dayOf("UA"), s.dayOf("NK"); ua != 1 || nk != 0 {
		t.Fatalf("United is in day %d and Spirit in day %d; want 1 and 0", ua, nk)
	}
	if ua, nk := s.fuelPart("UA", 1609), s.fuelPart("NK", 1609); ua != 2500 || nk != 2300 {
		t.Errorf("United's own fares carry %d cents and Spirit's %d; want 2,500 and 2,300", ua, nk)
	}
	for _, c := range []struct {
		o, d string
		want int64
	}{{"CCC", "DDD", 2500}, {"DDD", "CCC", 2500}, {"EEE", "FFF", 2500}, {"GGG", "HHH", 2500}, {"SSS", "BBB", 2500}, {"AAA", "BBB", 2500}} {
		if got := s.marketFuel(c.o, c.d, 1609); got != c.want {
			t.Errorf("%s-%s: the fuel part of the market is %d cents, want %d", c.o, c.d, got, c.want)
		}
	}
	// The day after, each carrier is in the UTC day, and nothing differs.
	s.setBack(nil, nil)
	if nk, m := s.fuelPart("NK", 1609), s.marketFuel("EEE", "FFF", 1609); nk != 2500 || m != 2500 {
		t.Errorf("with each carrier in the UTC day Spirit carries %d cents and its market has %d; want 2,500 and 2,500", nk, m)
	}
}

// travellersFollowTheFuel holds the 2 systems that draw a traveller to
// the fuel part of the market, on a booted world of 1 October 2026: the
// advance sales and the shop of the day measure a traveller's money from
// the lowest regular fare with the part, and the pool of a flight in the
// advance sales has the count of the part.
func travellersFollowTheFuel(t *testing.T, s *Sim) {
	t.Helper()
	opts := s.fillOptions(0)
	var codes []string
	for code := range s.Flights {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	n := 0
	for _, code := range codes {
		for _, f := range s.Flights[code] {
			if n++; n > 40 {
				return
			}
			km := s.tariff.Distance(f.From, f.To)
			base, part := s.tariff.BaseFare(f.From, f.To, km), s.marketFuel(f.From, f.To, km)
			if part < 100 {
				t.Fatalf("%s-%s: the fuel part of the market is %d cents at 13 steps", f.From, f.To, part)
			}
			// The fare and the part are of the great circle between the 2
			// airports, whatever length the caller has.
			if got := opts.Base(f.From, f.To, f.KM+500); got != base+part {
				t.Errorf("%s-%s: the advance sales measure a traveller's money from %d cents, want %d and the part of %d", f.From, f.To, got, base, part)
			}
			if _, got := s.travellerFor(rand.New(rand.NewSource(1)), f.From, f.To, f.KM+500); got != base+part {
				t.Errorf("%s-%s: the shop of the day measures a traveller's money from %d cents, want %d and the part of %d", f.From, f.To, got, base, part)
			}
			count := math.Pow(1+float64(part)/(float64(base)*tariff.MixRatio()), -0.8)
			if got := s.fuelDemand(f.From, f.To, f.KM+500); math.Abs(got-count) > 1e-9 {
				t.Errorf("%s-%s: the market has %.6f of its travellers, want %.6f", f.From, f.To, got, count)
			}
			want := s.shareOf(f) * count * s.poolOf(f)
			if got := opts.Share(f); math.Abs(got-want) > 1e-9 || got >= s.shareOf(f)*s.poolOf(f) {
				t.Errorf("%s%s: the pool of the flight is %.6f, want %.6f, which is under the %.6f of a world with no part", f.Carrier, f.Number, got, want, s.shareOf(f))
			}
		}
	}
	if n == 0 {
		t.Fatal("the small world has no flight")
	}
}

// A carrier follows the fuel that it pays, and a hedge changes that. On
// 1 October 2026 the index is 4.084 dollars. A carrier that burns 1,000
// gallons a day has a swap on 500 of them at 3.00 dollars: the swap pays
// (4.084 - 3.00) x 500 = 542 dollars, which is 0.542 for each gallon
// burned, so the carrier pays 3.542. That is 1.422 over the months of
// the fares: 9.5 steps, so 9, where a carrier with no hedge has 13. A cap
// at 3.40 dollars on all the fuel leaves the carrier 3.40: 8.5 steps, so
// 8. A hedge whose days are over, or have not begun, pays nothing.
func TestAHedgeChangesTheFuelThatAFareFollows(t *testing.T) {
	e := fuelEconomy("2026-10-01", nil)
	e.burn["UA"], e.burn["DL"], e.burn["AA"] = 1000, 1000, 1000
	e.hedges["UA"] = []fuel.Hedge{{Kind: fuel.Swap, Strike: 3.00, Gallons: 500, From: 0, To: 100}}
	e.hedges["DL"] = []fuel.Hedge{{Kind: fuel.Cap, Strike: 3.40, Gallons: 1000, From: -10, To: 0}}
	e.hedges["AA"] = []fuel.Hedge{{Kind: fuel.Swap, Strike: 1.00, Gallons: 1000, From: 1, To: 100}, {Kind: fuel.Swap, Strike: 1.00, Gallons: 1000, From: -100, To: -1}}
	for _, c := range []struct {
		carrier string
		paid    float64
		steps   int
	}{{"UA", 3.542, 9}, {"DL", 3.40, 8}, {"AA", 4.084, 13}, {"NK", 4.084, 13}} {
		if got := e.fuelPaid(c.carrier, 0); math.Abs(got-c.paid) > 0.0006 {
			t.Errorf("%s pays %.4f dollars a gallon, want %.3f", c.carrier, got, c.paid)
		}
		if got := e.fuelSteps(c.carrier, 0); got != c.steps {
			t.Errorf("%s has %d steps, want %d", c.carrier, got, c.steps)
		}
	}
	// The answer of a day is kept, and a new hedge is seen: a second swap
	// on the other 500 gallons at 3.00 leaves United 3.00 dollars, 5.9
	// steps, so 5.
	e.hedges["UA"] = append(e.hedges["UA"], fuel.Hedge{Kind: fuel.Swap, Strike: 3.00, Gallons: 500, From: 0, To: 100})
	if paid, steps := e.fuelPaid("UA", 0), e.fuelSteps("UA", 0); math.Abs(paid-3.00) > 0.0006 || steps != 5 {
		t.Errorf("with all its fuel in swaps at 3.00 United pays %.4f, %d steps; want 3.00 and 5", paid, steps)
	}
	// The day before has its own answer.
	if got := e.fuelPaid("NK", -1); math.Abs(got-4.057) > 0.0006 {
		t.Errorf("on 30 September Spirit pays %.4f, want 4.057", got)
	}
}

// fuelFaresThroughTheServer pulls the lever of the fuel part through the
// world's own server, and reads what the economy of the carrier and the
// world's list of fares say of it. The carrier comes with a share of 0.5,
// which the test of the audit set. Each figure of the answer is the
// world's own figure: the tests above work the figures by hand.
func fuelFaresThroughTheServer(t *testing.T, s *Sim, cc, token string, call func(method, path, token string, body any) (int, map[string]any)) {
	t.Helper()
	day := int(s.econ.day.Load())
	read := func() map[string]any {
		t.Helper()
		code, out := call("GET", "/carrier/"+cc+"/economy", "", nil)
		fuel, _ := out["fuel"].(map[string]any)
		fares, _ := fuel["fares"].(map[string]any)
		if code != 200 || fares == nil {
			t.Fatalf("GET /carrier/%s/economy: %d, and the fuel part is %v", cc, code, fuel["fares"])
		}
		return fares
	}
	pull := func(a airline.Action) (int, string) {
		t.Helper()
		code, out := call("POST", "/carrier/"+cc+"/act", token, a)
		text, _ := out["result"].(string)
		return code, text
	}
	check := func(share float64, byDefault bool, policy string) {
		t.Helper()
		f := read()
		if f["share"] != share || f["default"] != byDefault || f["policy"] != policy {
			t.Errorf("the economy has a share of %v, default %v, policy %q; want %v, %v, %q", f["share"], f["default"], f["policy"], share, byDefault, policy)
		}
		if f["fare_months"] != 2.12 || f["step"] != 0.15 || f["index"] != round2(s.econ.fuelIndex(day)) || f["paid"] != round2(s.econ.fuelPaid(cc, day)) || f["steps"] != float64(s.econ.fuelSteps(cc, day)) {
			t.Errorf("the economy has the months of the fares at %v, a step of %v, an index of %v, %v paid and %v steps; the world has 2.12, 0.15, %.2f, %.2f and %d",
				f["fare_months"], f["step"], f["index"], f["paid"], f["steps"], s.econ.fuelIndex(day), s.econ.fuelPaid(cc, day), s.econ.fuelSteps(cc, day))
		}
		parts, _ := f["parts"].([]any)
		if len(parts) != len(fuelFareLengths) {
			t.Fatalf("the economy has %d parts, want %d", len(parts), len(fuelFareLengths))
		}
		for i, x := range parts {
			p, _ := x.(map[string]any)
			km := int(math.Round(float64(fuelFareLengths[i]) / milesPerKM))
			in := s.fuelPart(cc, km)
			// A part has 4 fields: the amount of a carrier with no hedge is
			// beside the carrier's own since 30 December 2026.
			if p["miles"] != float64(fuelFareLengths[i]) || p["cents"] != float64(in) || p["market_cents"] != float64(s.marketFuel("", "", km)) || len(p) != 4 || p["gallons"] != math.Round(s.econ.passengerGallons(cc, km)*10)/10 {
				t.Errorf("the part of %d miles is %v; the world has %d cents", fuelFareLengths[i], p, in)
			}
			if in != int64(math.Round(share*float64(s.econ.fuelSteps(cc, day))*fuelStep*s.econ.passengerGallons(cc, km)))*100 {
				t.Errorf("the part of %d miles is %d cents at a share of %v", fuelFareLengths[i], in, share)
			}
		}
		if text, _ := f["text"].(string); !strings.HasPrefix(text, policy+". You pay $") || !strings.Contains(text, "$2.12 in the months of the fares") {
			t.Errorf("the economy says %q", text)
		}
	}
	check(0.5, false, "50 % of the fuel")
	if code, text := pull(airline.Action{Kind: "fuelfares", Status: "off"}); code != 200 || !strings.HasPrefix(text, "the fuel part of your prices is now: off. ") {
		t.Fatalf("the lever with status off: %d %q", code, text)
	}
	check(0, false, "off")
	if code, text := pull(airline.Action{Kind: "fuelfares", Count: 150}); code != 200 || !strings.Contains(text, "150 % of the fuel. ") {
		t.Fatalf("the lever with 150: %d %q", code, text)
	}
	check(1.5, false, "150 % of the fuel")
	// What the world refuses leaves the share as it is.
	for _, bad := range []airline.Action{{Kind: "fuelfares"}, {Kind: "fuelfares", Count: 201}, {Kind: "fuelfares", Count: -5}, {Kind: "fuelfares", Status: "maybe"}, {Kind: "fuelfares", Count: 50, Status: "maybe"}} {
		if code, _ := pull(bad); code != 400 {
			t.Errorf("the lever %+v answered %d, want 400", bad, code)
		}
	}
	if code, text := pull(airline.Action{Kind: "fuelfares", Count: 200}); code != 200 || !strings.Contains(text, "200 % of the fuel. ") {
		t.Errorf("the lever with 200, which is the most: %d %q", code, text)
	}
	if code, _ := pull(airline.Action{Kind: "fuelfares", Count: 150}); code != 200 {
		t.Fatal("the lever with 150 a second time")
	}
	check(1.5, false, "150 % of the fuel")
	// The world's list of fares has each carrier's part.
	other := ""
	for code := range s.Tenants {
		if code != cc && (other == "" || code < other) {
			other = code
		}
	}
	list := func() (map[string]any, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		s.serveFares(rec, httptest.NewRequest("GET", "/fares.json", nil))
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		fuel, _ := out["fuel"].(map[string]any)
		carriers, _ := fuel["carriers"].(map[string]any)
		if carriers == nil {
			t.Fatalf("GET /fares.json has the fuel part %v", out["fuel"])
		}
		return fuel, carriers
	}
	fuel, carriers := list()
	mine, _ := carriers[cc].(map[string]any)
	theirs, _ := carriers[other].(map[string]any)
	km := int(math.Round(1000 / milesPerKM))
	at := s.fuelPart(cc, km)
	if noHedge := s.marketFuel("", "", km); fuel["market_cents_at_1000_miles"] != float64(noHedge) || noHedge < 100 {
		t.Errorf("GET /fares.json has %v cents for the fuel part of a carrier with no hedge over 1,000 miles, want %d", fuel["market_cents_at_1000_miles"], noHedge)
	}
	if fuel["fare_months"] != 2.12 || fuel["step"] != 0.15 || fuel["index"] != round2(s.econ.fuelIndex(day)) ||
		mine["share"] != 1.5 || mine["default"] != false || mine["steps"] != float64(s.econ.fuelSteps(cc, day)) || mine["paid"] != round2(s.econ.fuelPaid(cc, day)) || mine["cents_at_1000_miles"] != float64(at) ||
		theirs["share"] != 1.0 || theirs["default"] != true {
		t.Errorf("GET /fares.json: fuel %v, %s %v, %s %v", fuel, cc, mine, other, theirs)
	}
	// The state file and a machine that joins late have the share.
	if now := s.faresNow(); now == nil || len(now.Fuel) != 1 || now.Fuel[cc] != 1.5 {
		t.Errorf("the fares of the state file have the shares %+v, want 1.5 for %s alone", now, cc)
	}
	if code, text := pull(airline.Action{Kind: "fuelfares", Status: " Clear "}); code != 200 || !strings.Contains(text, "100 % of the fuel, the rule of the autopilot. ") {
		t.Fatalf("the lever with status clear: %d %q", code, text)
	}
	check(1, true, "100 % of the fuel, the rule of the autopilot")
	if now := s.faresNow(); now != nil && len(now.Fuel) != 0 {
		t.Errorf("after clear the state file has the shares %v", now.Fuel)
	}
	// A share that another machine set comes as an event, and the fares
	// of the core's beat have it.
	ctx := context.Background()
	s.applyEvent(ctx, worldEvent{Kind: evFuelFare, Carrier: other, Body: json.RawMessage(`{"share":0.25}`)})
	if share, own := s.fuelShare(other); share != 0.25 || !own {
		t.Errorf("after the event %s passes on %.2f, own %v; want 0.25", other, share, own)
	}
	s.applyEvent(ctx, worldEvent{Kind: evFuelFare, Carrier: other, Body: json.RawMessage(`{"share":0,"clear":true}`)})
	if share, own := s.fuelShare(other); share != 1 || own {
		t.Errorf("after the event that clears %s passes on %.2f, own %v", other, share, own)
	}
	// An event with no carrier, or with a body that is no JSON, sets
	// nothing.
	s.applyEvent(ctx, worldEvent{Kind: evFuelFare, Carrier: "", Body: json.RawMessage(`{"share":0.25}`)})
	s.applyEvent(ctx, worldEvent{Kind: evFuelFare, Carrier: other, Body: json.RawMessage(`{"share":`)})
	if now := s.fuelSharesNow(); now != nil {
		t.Errorf("after 2 events that say nothing the shares are %v", now)
	}
	s.loadFares(&savedFares{Fuel: map[string]float64{other: 0.4}})
	if share, own := s.fuelShare(other); share != 0.4 || !own {
		t.Errorf("after the fares of the beat %s passes on %.2f, own %v; want 0.4", other, share, own)
	}
	s.setFuelShare(other, 0, true)
}

// fuelWorldAt boots the small world with the economy of a date, and takes
// the hedges off its carriers: each then pays the index, and has the
// steps of the record's date.
func fuelWorldAt(t *testing.T, date string) *Sim {
	t.Helper()
	day, err := time.Parse("2006-01-02", date)
	if err != nil {
		t.Fatal(err)
	}
	s := bootManifest(t, smallWorld(t), Options{GDSCount: 1, EconomyStart: day})
	s.econ.mu.Lock()
	s.econ.hedges, s.econ.paid = map[string][]fuel.Hedge{}, map[string]paidFuel{}
	s.econ.mu.Unlock()
	return s
}

// The prices of a booted world follow its fuel, in each system that
// prices a ticket, and a ticket that is sold keeps its price.
//
// The world's economy begins on 30 September 2026: 12 steps over the
// months of the fares. The fuel part of a flight is 12 x 0.15 dollars
// times the gallons that its carrier burns for a passenger, in whole
// dollars. Each filed fare of the flight has it: of a flight within a
// country and of a flight between 2 countries, and no ticket has a fee of
// the carrier.
//
// A ticket in full fare is sold on each flight and issued. At midnight
// the world has 13 steps. The filed fares have the part of 13 steps, and
// a ticket that is sold then has the new price. The 2 tickets of the day
// before have the price at which they were sold: on the record, on the
// coupon, and on the document that a reissue makes.
func TestTheWorldsPricesFollowItsFuel(t *testing.T) {
	s := fuelWorldAt(t, "2026-09-30")
	ctx := context.Background()
	plain := tariff.FromManifest(s.Manifest)
	abroad := func(f world.Flight) bool { return s.airports[f.From].Country != s.airports[f.To].Country }
	var codes []string
	for code := range s.Tenants {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	// 1 flight within a country and 1 between 2 countries, each of 800 km
	// or more: a step is then a dollar or more.
	var in, out *world.Flight
	for _, code := range codes {
		for i, f := range s.Flights[code] {
			if f.KM < 800 || f.Marketing != "" || s.fate.Of(f).Cancelled || s.fate.Of(f).Off {
				continue
			}
			if abroad(f) && out == nil {
				out = &s.Flights[code][i]
			} else if !abroad(f) && in == nil {
				in = &s.Flights[code][i]
			}
		}
	}
	if in == nil || out == nil {
		t.Fatal("the small world has no flight of 800 km within a country, or none between 2 countries")
	}
	part := func(f world.Flight, steps int) int64 {
		return int64(math.Round(float64(steps)*fuelStep*s.econ.passengerGallons(f.Carrier, f.KM))) * 100
	}
	full := func(tf *tariff.Synthetic, f world.Flight) int64 { return tariff.FullFare(tf, f.Carrier, f.From, f.To) }
	check := func(steps int) {
		t.Helper()
		for _, f := range []world.Flight{*in, *out} {
			if got := s.econ.fuelSteps(f.Carrier, int(s.econ.day.Load())); got != steps {
				t.Fatalf("%s has %d steps, want %d", f.Carrier, got, steps)
			}
			was, now := plain.Filed(f.Carrier, f.From, f.To), s.tariff.Filed(f.Carrier, f.From, f.To)
			if len(was) == 0 || len(now) != len(was) {
				t.Fatalf("%s files %d fares from %s to %s, and %d with no fuel", f.Carrier, len(now), f.From, f.To, len(was))
			}
			for i := range was {
				if now[i].Basis != was[i].Basis || now[i].OneWay.Amount != was[i].OneWay.Amount+part(f, steps) {
					t.Errorf("at %d steps %s's %s from %s to %s is %d cents, and %d with no fuel: want %d more", steps, f.Carrier, now[i].Basis, f.From, f.To, now[i].OneWay.Amount, was[i].OneWay.Amount, part(f, steps))
				}
			}
			for _, x := range s.tariff.TaxesOn([]fare.Segment{{Carrier: f.Carrier, Origin: f.From, Destination: f.To}}) {
				if x.CarrierImposed {
					t.Errorf("the ticket of %s from %s to %s has the carrier's own fee %+v: the fuel part is in the fare", f.Carrier, f.From, f.To, x)
				}
			}
		}
	}
	check(12)
	if part(*in, 12) < 1200 || part(*out, 12) < 1200 || part(*in, 13)-part(*in, 12) < 100 || part(*out, 13)-part(*out, 12) < 100 {
		t.Fatalf("the parts of 12 steps are %d and %d cents, and of 13 steps %d and %d: the flights are too short for the test", part(*in, 12), part(*out, 12), part(*in, 13), part(*out, 13))
	}
	book := func(f world.Flight, name string) *pnr.PNR {
		t.Helper()
		res, err := s.Book(ctx, f, "Y", 0, name)
		if err != nil {
			t.Fatalf("%s on %s: %v", name, flightName(f), err)
		}
		settleAll(t, s, []string{res.PNR.RecordLocator})
		rec, err := s.GDS.IssueTickets(ctx, res.PNR.RecordLocator, gateway.IssueOptions{AirlineCode: s.accountingCode(f.Carrier), IssuedBy: "1G"})
		if err != nil || rec.Pricing == nil || len(rec.Tickets) != 1 || len(rec.Tickets[0].Coupons) != 1 {
			t.Fatalf("the ticket of %s: %v, %+v", name, err, rec)
		}
		return rec
	}
	priced := func(rec *pnr.PNR, f world.Flight, steps int) {
		t.Helper()
		if p := rec.Pricing; p.Base != full(plain, f)+part(f, steps) || p.CarrierFees != 0 {
			t.Errorf("the ticket of %s on %s has a base fare of %d cents and %d of the carrier's own fees; want %d and 0 at %d steps", rec.Passengers[0].Surname, flightName(f), p.Base, p.CarrierFees, full(plain, f)+part(f, steps), steps)
		}
	}
	before, beforeOut := book(*in, "BEFORE"), book(*out, "ABROAD")
	priced(before, *in, 12)
	priced(beforeOut, *out, 12)
	// The carrier of the first flight has a seat, and its tape has the
	// change of midnight.
	if _, _, err := s.Airline.Take(in.Carrier, "Avery"); err != nil {
		t.Fatal(err)
	}
	s.econ.day.Add(1)
	s.tapeFuelFares()
	check(13)
	told := 0
	for _, ev := range s.Airline.Tape(in.Carrier) {
		if ev.Kind == "pricing" && strings.HasPrefix(ev.Text, "What you pay for fuel went from 12 steps to 13 over the months of the fares") {
			told++
		}
	}
	other := 0
	for _, code := range codes {
		for _, ev := range s.Airline.Tape(code) {
			if code != in.Carrier && ev.Kind == "pricing" && strings.Contains(ev.Text, "steps") {
				other++
			}
		}
	}
	if told != 1 || other != 0 {
		t.Errorf("the tape of %s has the change of midnight %d times, and the tapes of the carriers that nobody holds %d times; want 1 and 0", in.Carrier, told, other)
	}
	// A day with the same steps says nothing.
	s.econ.day.Add(1)
	s.tapeFuelFares()
	if got := s.econ.fuelSteps(in.Carrier, int(s.econ.day.Load())); got != 13 {
		t.Fatalf("2 October 2026 has %d steps, want 13", got)
	}
	n := 0
	for _, ev := range s.Airline.Tape(in.Carrier) {
		if ev.Kind == "pricing" && strings.Contains(ev.Text, "steps") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the tape of %s has %d notes of a change of the steps after a day with no change, want 1", in.Carrier, n)
	}
	s.econ.day.Add(-1)
	// The tickets of the day before keep their price, and a new ticket
	// has the price of today.
	for _, c := range []struct {
		was *pnr.PNR
		f   world.Flight
	}{{before, *in}, {beforeOut, *out}} {
		rec, err := s.GDSStore.GetPNR(ctx, c.was.RecordLocator)
		if err != nil {
			t.Fatal(err)
		}
		priced(rec, c.f, 12)
		if rec.Pricing.Total != c.was.Pricing.Total || rec.Tickets[0].Coupons[0].Amount != c.was.Tickets[0].Coupons[0].Amount {
			t.Errorf("after midnight the ticket on %s is %d cents in all with a coupon of %s; it was sold at %d with a coupon of %s",
				flightName(c.f), rec.Pricing.Total, rec.Tickets[0].Coupons[0].Amount, c.was.Pricing.Total, c.was.Tickets[0].Coupons[0].Amount)
		}
		// A reissue makes a new document at the price of the old one.
		again, err := s.GDS.Exchange(ctx, c.was.RecordLocator, gateway.ExchangeOptions{By: "test", Reason: "a reissue after midnight"})
		if err != nil || len(again.Tickets) != 2 || again.Tickets[1].ExchangedFrom == nil {
			t.Fatalf("the reissue of the ticket on %s: %v, %d documents", flightName(c.f), err, len(again.Tickets))
		}
		priced(again, c.f, 12)
		if got, want := again.Tickets[1].Coupons[0].Amount, c.was.Tickets[0].Coupons[0].Amount; got != want || again.Pricing.Total != c.was.Pricing.Total {
			t.Errorf("the reissued document on %s has a coupon of %s, and the ticket was sold with %s", flightName(c.f), got, want)
		}
	}
	after, afterOut := book(*in, "AFTER"), book(*out, "ABROADTWO")
	priced(after, *in, 13)
	priced(afterOut, *out, 13)
	if after.Pricing.Base <= before.Pricing.Base || afterOut.Pricing.Base <= beforeOut.Pricing.Base {
		t.Errorf("a ticket of today is %d cents of fare, and %d on the other flight; the day before they were %d and %d",
			after.Pricing.Base, afterOut.Pricing.Base, before.Pricing.Base, beforeOut.Pricing.Base)
	}
	// What a group offers for a seat does not follow the carrier's fuel
	// part: the groups of a day offer the same with the part at the rule
	// and with it off.
	offers := func() map[string]int64 {
		out := map[string]int64{}
		for _, r := range s.groupRequests(in.Carrier, s.today()+1) {
			out[r.ID] = r.Quote
		}
		return out
	}
	atRule := offers()
	w := seatWorld{s}
	if _, err := w.Act(ctx, in.Carrier, airline.Action{Kind: "fuelfares", Status: "off"}); err != nil {
		t.Fatal(err)
	}
	if off := offers(); len(atRule) == 0 || !reflect.DeepEqual(off, atRule) {
		t.Errorf("%d groups ask %s, and they offer %v with the fuel part at the rule and %v with it off", len(atRule), in.Carrier, atRule, off)
	}
	if _, err := w.Act(ctx, in.Carrier, airline.Action{Kind: "fuelfares", Status: "clear"}); err != nil {
		t.Fatal(err)
	}
	// A shock to the market moves what a carrier pays on the same day:
	// the index has the day's price as 1 of its 20 days. A rise of a half
	// in the logarithm is 1.65 times the price of the day, so the index
	// rises by about 3 %.
	day := int(s.econ.day.Load())
	paid := s.econ.fuelPaid(in.Carrier, day)
	if _, err := s.applyInject(ctx, nocEvent{Kind: "fuel", Factor: 0.5, Duration: 400, Source: "test"}); err != nil {
		t.Fatal(err)
	}
	if now := s.econ.fuelPaid(in.Carrier, day); now < paid*1.02 || now > paid*1.05 {
		t.Errorf("%s paid %.3f dollars a gallon before the shock and %.3f after it; want about 3 %% more", in.Carrier, paid, now)
	}
}

// A carrier that carries less of the fuel than its rivals takes
// travellers from them, in the advance sales and in the shop of the day.
//
// The world is 1 October 2026: 13 steps, and no carrier has a hedge. In a
// market that 2 carriers or more fly, each carrier's level against its
// rivals is its multiplier and its fuel part less the mean fuel part of
// the market's seats, over its lowest regular fare (fuelLevel). The pool
// of travellers of a flight is scaled by the carrier's level over the
// mean level of its rivals, to the power of -0.8 (shareOf).
//
// With each carrier at the rule, the parts differ by the fleets alone,
// and no pool moves by more than a twentieth. A carrier that takes its
// part off has a level under 1 and a larger pool, and each rival a
// smaller one. A carrier at 200 % has a smaller pool. A carrier alone in
// its market keeps its pool: nobody is there to take its travellers.
func TestACarrierThatCarriesLessFuelTakesTravellers(t *testing.T) {
	s := fuelWorldAt(t, "2026-10-01")
	morning(s)
	travellersFollowTheFuel(t, s)
	var codes []string
	for code := range s.Flights {
		if len(s.Flights[code]) > 0 {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	var contested, alone *world.Flight
	for _, code := range codes {
		for i := range s.Flights[code] {
			f := &s.Flights[code][i]
			switch n := len(s.rivalsIn(f.From, f.To)); {
			case n >= 2 && contested == nil && f.KM >= 500:
				contested = f
			case n == 1 && alone == nil:
				alone = f
			}
		}
	}
	if contested == nil || alone == nil {
		t.Skip("the small world has no market of each kind")
	}
	a, b := contested.From, contested.To
	if a > b {
		a, b = b, a
	}
	by := s.commerce.seats[a+"/"+b]
	c := contested.Carrier
	var rival world.Flight
	for _, code := range codes {
		for _, f := range s.Flights[code] {
			if code != c && by[code] > 0 && ((f.From == a && f.To == b) || (f.From == b && f.To == a)) && rival.Carrier == "" {
				rival = f
			}
		}
	}
	if rival.Carrier == "" {
		t.Fatal("the market has no flight of a rival")
	}
	// want is the pool of a carrier's flight in the market, worked here
	// from the parts and the seats.
	want := func(code string) float64 {
		km := s.tariff.Distance(a, b)
		part := func(x string) float64 { return float64(s.fuelPart(x, km)) }
		var sum, seats float64
		for x, n := range by {
			sum += part(x) * float64(n)
			seats += float64(n)
		}
		level := func(x string) float64 {
			return 1 + (part(x)-sum/seats)/(float64(s.tariff.BaseFare(a, b, km))*tariff.Level(x))
		}
		var others, n float64
		for x, k := range by {
			if x != code {
				others += level(x) * float64(k)
				n += float64(k)
			}
		}
		return math.Pow(level(code)/(others/n), -0.8)
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }
	rule, rivalRule := s.shareOf(*contested), s.shareOf(rival)
	if !near(rule, want(c)) || math.Abs(rule-1) > 0.05 || !near(rivalRule, want(rival.Carrier)) {
		t.Errorf("at the rule the pool of %s is %.4f and of %s %.4f; want %.4f and %.4f, each within a twentieth of 1", c, rule, rival.Carrier, rivalRule, want(c), want(rival.Carrier))
	}
	if part := s.fuelPart(c, s.tariff.Distance(a, b)); part < 1000 {
		t.Fatalf("the fuel part of %s in the market is %d cents: the test needs a part of 10 dollars or more", c, part)
	}
	w := seatWorld{s}
	if _, err := w.Act(context.Background(), c, airline.Action{Kind: "fuelfares", Status: "off"}); err != nil {
		t.Fatal(err)
	}
	off, rivalOff := s.shareOf(*contested), s.shareOf(rival)
	if !near(off, want(c)) || !near(rivalOff, want(rival.Carrier)) || off < rule+0.03 || rivalOff > rivalRule-0.01 {
		t.Errorf("with the part of %s off its pool is %.4f (it was %.4f) and the pool of %s is %.4f (it was %.4f); want %.4f and %.4f", c, off, rule, rival.Carrier, rivalOff, rivalRule, want(c), want(rival.Carrier))
	}
	if _, err := w.Act(context.Background(), c, airline.Action{Kind: "fuelfares", Count: 200}); err != nil {
		t.Fatal(err)
	}
	if twice := s.shareOf(*contested); !near(twice, want(c)) || twice > rule-0.03 {
		t.Errorf("with the part of %s at 200 %% its pool is %.4f (it was %.4f at the rule); want %.4f", c, twice, rule, want(c))
	}
	// A level has a floor. The carrier files a tenth of its fares in the
	// market and has no fuel part, and its rival carries 200 %: its level
	// would be under 0. Its pool is the largest that a pool can be, and
	// the rival's the smallest.
	if _, err := w.Act(context.Background(), c, airline.Action{Kind: "fuelfares", Status: "off"}); err != nil {
		t.Fatal(err)
	}
	for code := range by {
		if code != c {
			if _, err := w.Act(context.Background(), code, airline.Action{Kind: "fuelfares", Count: 200}); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.setFare(c, a, b, 0.1)
	if raw := s.tariff.EffectiveMultiplier(c, a, b) + s.fuelLevel(c, a, b, by); raw >= 0.05 {
		t.Fatalf("the level of %s is %.3f before its floor: the test needs a level under a twentieth", c, raw)
	}
	if low, high := s.shareOf(*contested), s.shareOf(rival); low != 1.5 || high != 0.6 {
		t.Errorf("a carrier at a tenth of its fares with no fuel part has a pool of %.3f, and its rival %.3f; want 1.5 and 0.6", low, high)
	}
	s.setFare(c, a, b, 0)
	// A carrier alone in its market.
	if _, err := w.Act(context.Background(), alone.Carrier, airline.Action{Kind: "fuelfares", Count: 200}); err != nil {
		t.Fatal(err)
	}
	if got := s.shareOf(*alone); got != 1 {
		t.Errorf("alone in its market at 200 %%: a pool of %.4f", got)
	}
	for _, code := range codes {
		if _, err := w.Act(context.Background(), code, airline.Action{Kind: "fuelfares", Status: "clear"}); err != nil {
			t.Fatal(err)
		}
	}
	if raceEnabled {
		t.Log("the shop of the day is 1,200 travellers priced on 1 goroutine: CI runs that part without the race detector")
		return
	}
	// The shop of the day: the same travellers before and after. The
	// carrier with the second most sales takes its part off and sells
	// more, and the others sell less. At 200 % it sells less than at the
	// rule.
	const n, seed = 400, 11
	base := sample(s, n, seed, codes)
	sellers := append([]string(nil), codes...)
	sort.SliceStable(sellers, func(i, j int) bool { return base.carrier[sellers[i]] > base.carrier[sellers[j]] })
	c = sellers[1]
	sold := func(m marketSample) (own, others int) {
		for _, code := range codes {
			if code == c {
				own += m.carrier[code]
			} else {
				others += m.carrier[code]
			}
		}
		return own, others
	}
	was, othersWas := sold(base)
	w.Act(context.Background(), c, airline.Action{Kind: "fuelfares", Status: "off"}) //nolint:errcheck
	less, othersLess := sold(sample(s, n, seed, codes))
	w.Act(context.Background(), c, airline.Action{Kind: "fuelfares", Count: 200}) //nolint:errcheck
	more, _ := sold(sample(s, n, seed, codes))
	t.Logf("%s sold %d at the rule, %d with its part off and %d at 200 %%; the others sold %d and %d", c, was, less, more, othersWas, othersLess)
	if was < 30 || less <= was || othersLess >= othersWas || more >= was {
		t.Errorf("%s sold %d at the rule, %d with its fuel part off and %d at 200 %%; the others sold %d at the rule and %d against the part that is off", c, was, less, more, othersWas, othersLess)
	}
}
