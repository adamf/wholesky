package sim

import (
	"math"
	"testing"

	"github.com/adamf/jetway/pkg/fare"

	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The share of the travellers of a market who will pay a fare, worked by
// hand from the travellers' model (internal/market). Each share is of
// 4,000 travellers, so it is within 0.025 of its figure.
//
//   - Each leisure traveller pays the lowest regular fare: a fare at
//     that amount has each of them. Half of them pay 1.2 times it.
//   - 70 % of the leisure travellers come back: a fare of a round trip at
//     the lowest regular fare has 0.70 of them, and all of them with no
//     such rule. So has a fare that wants a Saturday night.
//   - 68 % of the leisure travellers book 21 days out or more.
//   - 60 % of the leisure travellers of the United States shop at the
//     carrier itself: a fare of the carrier's own channels has 0.60.
//   - A fare of an account is for no leisure traveller.
//   - Each business traveller pays 2.5 times the lowest regular fare,
//     and half of them 7.5 times.
func TestTheBuyersOfAMarket(t *testing.T) {
	const base = 20000
	leisure, business := market.MixFor("", false), market.MixFor("", false)
	leisure.Business, business.Business = 0, 1
	usd := func(c int64) fare.Money { return fare.Money{Amount: c, Currency: "USD"} }
	at := func(f fare.Fare) int64 { return f.OneWay.Amount }
	for _, c := range []struct {
		name  string
		f     fare.Fare
		mix   market.Mix
		filed bool
		want  float64
	}{
		{"the lowest regular fare", fare.Fare{OneWay: usd(base)}, leisure, true, 1},
		{"1.2 times it", fare.Fare{OneWay: usd(base * 12 / 10)}, leisure, true, 0.5},
		{"a round trip", fare.Fare{OneWay: usd(base), RoundTrip: true}, leisure, true, 0.70},
		{"a Saturday night", fare.Fare{OneWay: usd(base), Rule: fare.Rule{SaturdayNight: true}}, leisure, true, 0.70},
		{"a round trip, as a market inside 1 region", fare.Fare{OneWay: usd(base), RoundTrip: true}, leisure, false, 1},
		{"21 days of advance purchase", fare.Fare{OneWay: usd(base), Rule: fare.Rule{AdvancePurchaseDays: 21}}, leisure, true, 0.68},
		{"the carrier's own channels", fare.Fare{OneWay: usd(base), Rule: fare.Rule{Sale: fare.SaleRule{Channels: []string{"direct", "ndc"}}}}, leisure, true, 0.60},
		{"a fare of an account", fare.Fare{OneWay: usd(base), Rule: fare.Rule{Sale: fare.SaleRule{Accounts: []string{"CORP"}}}}, leisure, true, 0},
		{"2.5 times, on business", fare.Fare{OneWay: usd(base * 25 / 10)}, business, true, 1},
		{"7.5 times, on business", fare.Fare{OneWay: usd(base * 75 / 10)}, business, true, 0.5},
	} {
		if got := buyersOf([]fare.Fare{c.f}, at, base, c.mix, c.filed, 7); math.Abs(got-c.want) > 0.025 {
			t.Errorf("%s: %.3f of the travellers buy, want %.2f", c.name, got, c.want)
		}
	}
	// A market with no fare and a market with no lowest fare have no
	// buyer.
	if got := buyersOf(nil, at, base, leisure, true, 7); got != 0 {
		t.Errorf("with no fare %.3f of the travellers buy", got)
	}
}

// poolWorld is a world of 2 regions with no price of fuel over the months
// of the fares: New York, Chicago and London, and United and Southwest
// with a flight on each market.
func poolWorld() *Sim {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "JFK", Lat: 40.64, Lon: -73.78, Country: "United States", TZ: "America/New_York"},
			{IATA: "ORD", Lat: 41.98, Lon: -87.90, Country: "United States", TZ: "America/Chicago"},
			{IATA: "LHR", Lat: 51.47, Lon: -0.45, Country: "United Kingdom", TZ: "Europe/London"}},
		Flights: []world.Flight{
			{Carrier: "UA", Number: "0001", From: "JFK", To: "ORD", KM: 1190, Equipment: "320", Seats: 150},
			{Carrier: "UA", Number: "0002", From: "JFK", To: "LHR", KM: 5540, Equipment: "77W", Seats: 304},
			{Carrier: "UA", Number: "0003", From: "LHR", To: "JFK", KM: 5540, Equipment: "77W", Seats: 304},
			{Carrier: "WN", Number: "0004", From: "JFK", To: "ORD", KM: 1190, Equipment: "73H", Seats: 175},
			{Carrier: "WN", Number: "0005", From: "JFK", To: "LHR", KM: 5540, Equipment: "73H", Seats: 175},
		}}
	e := fuelEconomy("2025-11-26", m.Flights)
	e.region = map[string]string{"JFK": "North America", "ORD": "North America", "LHR": "Europe"}
	s := &Sim{Manifest: m, econ: e, tariff: tariff.FromManifest(m), commerce: &commerce{fuelShare: map[string]float64{}},
		Flights: map[string][]world.Flight{"UA": m.Flights[:3], "WN": m.Flights[3:]}}
	return s
}

// The pool of a flight between 2 regions is larger by the travellers who
// will not pay a fare there.
//
// United is a network carrier. Between New York and London it files its 4
// lowest classes for a round trip with a Saturday night, and the market
// has 2 travellers in 10 on business. Between New York and Chicago it
// files no such fare, and 3 in 10 are on business. Southwest files no
// fare of a round trip on either market.
//
//   - A flight inside 1 region has a factor of 1, for each carrier.
//   - United's flight to London has the buyers of its fares as the fares
//     of a short market over the buyers as filed. 3 leisure travellers
//     in 10 do not come back, and the lowest fare for them is class K at
//     1.33 times the lowest regular fare, which 1 in 3 will pay. So about
//     a sixth of the travellers of the market are lost to the rule, and
//     the factor is between 1.1 and 1.35.
//   - Southwest's flight to London has fewer travellers on business
//     alone: a factor under United's.
//   - A carrier that puts its prices up by half has the same factor: the
//     fares are counted at a multiplier of 1.
func TestThePoolOfAFlightBetweenTwoRegions(t *testing.T) {
	s := poolWorld()
	ua, wn := s.Flights["UA"], s.Flights["WN"]
	if got := s.poolOf(ua[0]); got != 1 {
		t.Errorf("United's flight inside 1 region has a factor of %.4f, want 1", got)
	}
	if got := s.poolOf(wn[0]); got != 1 {
		t.Errorf("Southwest's flight inside 1 region has a factor of %.4f, want 1", got)
	}
	long := s.poolOf(ua[1])
	if long < 1.10 || long > 1.35 {
		t.Errorf("United's flight between 2 regions has a factor of %.4f, want 1.10 to 1.35", long)
	}
	if back := s.poolOf(ua[2]); back != long {
		t.Errorf("the flight back has a factor of %.4f, and the flight out %.4f: a carrier has 1 factor for a kind of market", back, long)
	}
	if low := s.poolOf(wn[1]); low < 1.003 || low >= long || low > 1.08 {
		t.Errorf("Southwest's flight between 2 regions has a factor of %.4f, want over 1, to 1.08, and under United's %.4f", low, long)
	}
	t.Logf("the factor of United's flight between 2 regions is %.4f, and of Southwest's %.4f", long, s.poolOf(wn[1]))
	// The advance sales have the factor in the pool of the flight.
	opts := s.fillOptions(0)
	if got, want := opts.Share(ua[1]), s.shareOf(ua[1])*s.fuelDemand("JFK", "LHR", 5540)*long; math.Abs(got-want) > 1e-12 {
		t.Errorf("the pool of United's flight to London is %.6f, want %.6f", got, want)
	}
	// United at 1.5 times its filing: the same factor, within the whole
	// dollars of a fare.
	dear := poolWorld()
	dear.tariff.SetMultiplier("UA", 1.5)
	if got := dear.poolOf(dear.Flights["UA"][1]); math.Abs(got-long) > 0.02 {
		t.Errorf("at 1.5 times its filing United has a factor of %.4f, and %.4f at its filing", got, long)
	}
}
