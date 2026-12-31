package sim

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"strings"
	"sync"

	"github.com/adamf/jetway/pkg/fare"

	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The pool of a flight, and the load that flies.
//
// The load of a fill is the share of the seats that fly full, as a
// report has it: the passengers who come and have a seat. The fill draws
// a pool of travellers for each seat of that load (fill.BrandedPool). The
// number is measured on the flights inside the United States: of 100
// travellers of a pool there, 73 fly. Some find each fare too dear, some
// are turned away by a limit, some cancel, and 1 booking in 12 does not
// come.
//
// On a market between 2 regions fewer of 100 travellers will pay a fare
// as it is filed. A network carrier files its lowest classes there for a
// round trip, and a traveller who does not come back cannot buy them.
// The market has 2 travellers in 10 on business, where a short market
// has 3. Until 31 December 2026 the pool was the same for each flight.
// On 26 January 2026 Air Canada's flights between 2 regions flew 0.73 of
// their seats where the fill was told 0.85, and its other flights 0.82.
// The table T-100 of July 2025 to June 2026 has the flights between the
// United States and another country 0.816 full by seats and the flights
// within the United States 0.793 (docs/business.md, "Travellers").
//
// So the pool of a flight is multiplied by 2 shares of travellers who
// will pay a fare as it is filed: the share on the same fares with the
// rules and the travellers of a market inside 1 region, over the share on
// the market as it is (poolOf). A market inside 1 region has 1. The
// fares are those of a multiplier of 1 with the fuel part of the market,
// so a carrier that moves its prices does not move its pool here. Its
// travellers answer the price itself.

// poolSample is the travellers that 1 share of buyers is counted on.
const poolSample = 4000

// poolShares keeps the factor of each carrier and kind of market.
type poolShares struct {
	mu sync.Mutex
	by map[string]float64
}

// buyersOf is the share of the travellers of a market who will pay 1 of
// its fares, with each class on sale: the rules sell the traveller the
// fare, and its amount is within what the traveller pays. The travellers
// are drawn from the lowest regular fare base and the mix, with a seed.
// asFiled false is the same fares with no rule of a round trip or of a
// Saturday night: the fares of a market inside 1 region.
func buyersOf(fares []fare.Fare, amount func(fare.Fare) int64, base int64, mix market.Mix, asFiled bool, seed int64) float64 {
	if len(fares) == 0 || base <= 0 {
		return 0
	}
	rng := rand.New(rand.NewSource(seed))
	buy := 0
	for n := 0; n < poolSample; n++ {
		t := market.Draw(rng, base, mix)
		for _, f := range fares {
			if f.Rule.AdvancePurchaseDays > t.Lead || amount(f) > t.Most {
				continue
			}
			if len(f.Rule.Sale.Accounts) > 0 && (t.Account == "" || !inList(f.Rule.Sale.Accounts, t.Account)) {
				continue
			}
			if len(f.Rule.Sale.Channels) > 0 && !inList(f.Rule.Sale.Channels, t.Channel) {
				continue
			}
			if asFiled && (f.RoundTrip || f.Rule.SaturdayNight) && !t.RoundTrip {
				continue
			}
			buy++
			break
		}
	}
	return float64(buy) / poolSample
}

// inList reports whether a list has a word.
func inList(list []string, word string) bool {
	for _, x := range list {
		if strings.EqualFold(x, word) {
			return true
		}
	}
	return false
}

// poolOf is what multiplies the pool of a flight, for the load of the
// fill to fly on a market between 2 regions as it does on a market
// inside 1: 1 for a flight inside 1 region, and over 1 where fewer
// travellers will pay a fare as filed. The factor is of the carrier and
// the kind of the market, counted 1 time on the first flight of the
// carrier's schedule of that kind.
func (s *Sim) poolOf(f world.Flight) float64 {
	if s.econ == nil || s.tariff == nil {
		return 1
	}
	long := s.mixFor(f.From, f.To, f.KM)
	short := market.MixFor(s.econ.region[f.From], false)
	key := s.poolKind(f.Carrier, f.From, f.To, long)
	pools := &s.econ.pools
	pools.mu.Lock()
	defer pools.mu.Unlock()
	if v, ok := pools.by[key]; ok {
		return v
	}
	// The first flight of the schedule of this kind: the factor does not
	// follow which flight asks first.
	first := f
	for _, g := range s.timetable(f.Carrier) {
		if s.poolKind(g.Carrier, g.From, g.To, s.mixFor(g.From, g.To, g.KM)) == key {
			first = g
			break
		}
	}
	v := s.poolFactor(first, long, short)
	if pools.by == nil {
		pools.by = map[string]float64{}
	}
	pools.by[key] = v
	return v
}

// poolKind names the kind of a market for a carrier's pool: whether the
// carrier files a fare there that wants a return, and the travellers of
// the market.
func (s *Sim) poolKind(carrier, o, d string, mix market.Mix) string {
	back := false
	for _, x := range tariff.Filed(s.tariff, carrier, o, d) {
		if x.RoundTrip || x.Rule.SaturdayNight {
			back = true
			break
		}
	}
	return fmt.Sprintf("%s|%v|%.3f|%.3f|%.3f", strings.ToUpper(carrier), back, mix.Business, mix.Leisure[0], mix.Corporate[2])
}

// poolFactor counts the factor of a flight's market: the buyers on its
// fares as the fares of a market inside 1 region, over the buyers on the
// market as it is. Each fare has the amount of a multiplier of 1, with
// the fuel part of the market in place of the carrier's own.
func (s *Sim) poolFactor(f world.Flight, long, short market.Mix) float64 {
	fares := tariff.Filed(s.tariff, f.Carrier, f.From, f.To)
	km := f.KM
	if direct := s.tariff.Distance(f.From, f.To); direct > 0 {
		km = direct
	}
	mult := s.tariff.EffectiveMultiplier(f.Carrier, f.From, f.To)
	if mult <= 0 {
		mult = 1
	}
	own, part := s.fuelPart(f.Carrier, km), s.marketFuel(f.From, f.To, km)
	amount := func(x fare.Fare) int64 {
		return int64(float64(x.OneWay.Amount-own)/mult) + part
	}
	base := s.travellerFare(f.From, f.To, km)
	h := fnv.New64a()
	h.Write([]byte(strings.ToUpper(f.Carrier)))
	seed := int64(h.Sum64() >> 1)
	as, in := buyersOf(fares, amount, base, long, true, seed), buyersOf(fares, amount, base, short, false, seed)
	if as <= 0 || in <= as {
		return 1
	}
	// A market where half of the buyers of a short market buy has 2 times
	// the pool. Under that the fares are the fault, and no pool mends
	// them.
	return math.Min(in/as, 2)
}
