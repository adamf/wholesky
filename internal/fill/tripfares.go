package fill

import (
	"sort"
	"strings"

	"github.com/adamf/jetway/pkg/fare"

	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// faresShown is the fares of a market as the fill's travellers are shown
// them, cheapest first. The fares are those of the classes as filed. Where
// the carrier has a ladder of brands, the fill makes a brand's fare from a
// class's fare and the brand's step, as the tariff does.
//
// A booking of the fill is 1 direction of a trip. A fare of a round trip,
// or one that wants a Saturday night away, is shown with the amount of 1
// of its 2 components, and is marked (rung.back). The fill sells it to a
// traveller who comes back (comesBack). The booking is the component of
// this direction, and the other direction is a booking of its own day.
// Until 30 December 2026 the fill showed no such fare to anyone. On a
// network carrier's market between 2 regions the lowest fare shown was
// then class K, at 1.25 times the lowest regular fare, and half of the
// seats of those flights left empty.
//
// A traveller whose stay has no Saturday night can stay one. The night
// has a cost to the traveller (market.Traveller.SaturdayCost), and the
// fill shows the fare with that cost, as the shop of the day does. So
// the traveller buys a fare with no such rule where the traveller will
// pay it, and the fare of the round trip where not. The choice model
// that the travellers are from has a restriction as a cost, and not as
// a fare that a traveller cannot buy (docs/research/rm-fares.md, 4.7).
// Until 31 December 2026 the fill showed such a traveller no fare of a
// round trip: 1 leisure traveller in 4 of those who come back.
func faresShown(t fare.Tariff, carrier, origin, destination string) []rung {
	var out []rung
	for _, f := range tariff.Filed(t, carrier, origin, destination) {
		if f.OneWay.Amount <= 0 {
			continue
		}
		out = append(out, rung{class: f.Class, amount: f.OneWay.Amount, ap: f.Rule.AdvancePurchaseDays, refundable: f.Rule.Refundable,
			fee: f.Rule.ChangeFee.Amount > 0 || f.Rule.NoChanges, channels: f.Rule.Sale.Channels, accts: f.Rule.Sale.Accounts,
			back: f.RoundTrip || f.Rule.SaturdayNight, via: f.Routing.Via, anyRoute: f.Routing.Any})
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].amount < out[b].amount })
	return out
}

// comesBack reports whether a traveller can buy a fare of a round trip,
// or one that wants a Saturday night away: the traveller comes back. It
// is the traveller's own (market.Draw). A traveller who does not come
// back has no stay.
func comesBack(t market.Traveller) bool { return t.RoundTrip }

// faresJoined is the fares for a trip over 2 legs where the carrier files no
// through fare: each class's 2 local fares end on end. A class that is a
// fare of a round trip on 1 of the legs is one for the trip.
func faresJoined(first, second []rung) []rung {
	var out []rung
	for _, x := range first {
		for _, y := range second {
			if x.class != y.class || len(x.accts) != len(y.accts) || len(x.channels) != len(y.channels) {
				continue
			}
			out = append(out, rung{class: x.class, amount: x.amount + y.amount, ap: max(x.ap, y.ap), refundable: x.refundable && y.refundable,
				fee: x.fee || y.fee, channels: x.channels, accts: x.accts, back: x.back || y.back})
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].amount < out[j].amount })
	return out
}

// permits reports whether the routing of a fare has a connection at a
// point. A fare with no routing is a fare of the nonstop flight.
func (r rung) permits(point string) bool {
	if r.anyRoute {
		return true
	}
	for _, v := range r.via {
		if strings.EqualFold(v, point) {
			return true
		}
	}
	return false
}

// faresOver is the fares of a market for a trip over 2 legs that
// connects at a point, where the carrier files fares for the market.
// first and second are the local fares of the 2 legs. A fare whose
// routing has the point is the trip's fare. Each other fare is a fare of
// another route, and the pricing sells the trip its class with a fare
// for each leg. The traveller is shown the amount of the market's fare.
// The advance purchase is that of the 2 local fares of the class, and
// the fare is one of a round trip where 1 of them is. A class with no
// local fare on a leg is not shown. Until 30 December 2026 such a class
// had the rules of the market's fare. The pricing then sold a traveller
// whom the rule of a leg refuses full fare on each leg, and the ledger
// counted that.
func faresOver(market []rung, point string, first, second []rung) []rung {
	joined := faresJoined(first, second)
	out := make([]rung, 0, len(market))
	for _, x := range market {
		if !x.permits(point) {
			local := false
			for _, j := range joined {
				if j.class == x.class {
					x.ap, x.back, local = j.ap, j.back, true
					break
				}
			}
			if !local {
				continue
			}
		}
		out = append(out, x)
	}
	return out
}

// oneDirection is a tariff as the pricing reads it for a booking of the
// fill by a traveller who comes back, with a Saturday night away
// (comesBack). The booking has 1 direction of the trip, and the pricing
// sells no fare of a round trip to an itinerary of 1 direction. Here each
// such fare is sold for 1 direction, with the same amount, basis and
// rules. The booking is priced at the component of this direction, and
// the traveller's own return is the other component. The pricing holds a
// Saturday night against the return of an itinerary, and this itinerary
// has none. The simulator alone reads a tariff this way. The pricing of a
// sale on the day has the flights of the return in the itinerary, and
// reads the tariff as filed.
type oneDirection struct{ fare.Tariff }

// Fares implements fare.Tariff.
func (o oneDirection) Fares(carrier, origin, destination string) []fare.Fare {
	filed := o.Tariff.Fares(carrier, origin, destination)
	out := make([]fare.Fare, len(filed))
	for i, f := range filed {
		f.RoundTrip = false
		out[i] = f
	}
	return out
}

// TaxesOn implements fare.Taxer: the taxes of the tariff as filed. The
// pricing asks for the taxes of an itinerary that has a flight.
func (o oneDirection) TaxesOn(segs []fare.Segment) []fare.Tax {
	if tx, ok := o.Tariff.(fare.Taxer); ok {
		return tx.TaxesOn(segs)
	}
	return o.Tariff.TaxesFor(segs[0].Carrier)
}

// faresAcross is the fares for a trip over 2 legs that connects at a
// point: the fares of the trip's market where the carrier files them
// (faresOver), and otherwise each class's 2 local fares end on end.
func faresAcross(market []rung, point string, first, second []rung) []rung {
	if len(market) == 0 {
		return faresJoined(first, second)
	}
	return faresOver(market, point, first, second)
}

// TripFares is each class's fare for a trip over 1 leg or 2 as the
// fill sells it, in cents: the fare of the class that is no contract's.
// A class that is sold as a round trip has the fare of 1 direction. A
// trip over 2 legs has the carrier's through fare where it files one,
// and otherwise the 2 local fares end on end. A class with no fare is
// not in the answer. It is what a whole trip's record keeps its revenue
// in shares of, and what the network programme prices the trip at.
func TripFares(t fare.Tariff, carrier string, legs ...world.Flight) map[string]int64 {
	out := map[string]int64{}
	if t == nil || len(legs) == 0 || len(legs) > 2 {
		return out
	}
	rungs := faresShown(t, carrier, legs[0].From, legs[len(legs)-1].To)
	if len(legs) == 2 {
		rungs = faresAcross(rungs, legs[0].To, faresShown(t, carrier, legs[0].From, legs[0].To), faresShown(t, carrier, legs[1].From, legs[1].To))
	}
	seen := map[string]bool{}
	for _, r := range rungs {
		// As classFares has it: the first fare of a class, and then any
		// dearer one that is not a contract's.
		if !seen[r.class] || (len(r.accts) == 0 && r.amount > out[r.class]) {
			out[r.class], seen[r.class] = r.amount, true
		}
	}
	return out
}
