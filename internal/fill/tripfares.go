package fill

import (
	"sort"

	"github.com/adamf/jetway/pkg/fare"

	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// faresShown is the fares of a market as the fill's travellers are shown
// them, cheapest first. The fill's bookings are one way: a fare that
// wants a return or a Saturday night away is not for them. The fares are
// those of the classes as filed. Where the carrier has a ladder of
// brands, the fill makes a brand's fare from a class's fare and the
// brand's step, as the tariff does.
func faresShown(t fare.Tariff, carrier, origin, destination string) []rung {
	var out []rung
	for _, f := range tariff.Filed(t, carrier, origin, destination) {
		if f.RoundTrip || f.Rule.SaturdayNight || f.OneWay.Amount <= 0 {
			continue
		}
		out = append(out, rung{class: f.Class, amount: f.OneWay.Amount, ap: f.Rule.AdvancePurchaseDays, refundable: f.Rule.Refundable,
			fee: f.Rule.ChangeFee.Amount > 0 || f.Rule.NoChanges, channels: f.Rule.Sale.Channels, accts: f.Rule.Sale.Accounts})
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].amount < out[b].amount })
	return out
}

// faresJoined is the fares for a trip over 2 legs where the carrier files no
// through fare: each class's 2 local fares end on end.
func faresJoined(first, second []rung) []rung {
	var out []rung
	for _, x := range first {
		for _, y := range second {
			if x.class != y.class || len(x.accts) != len(y.accts) || len(x.channels) != len(y.channels) {
				continue
			}
			out = append(out, rung{class: x.class, amount: x.amount + y.amount, ap: max(x.ap, y.ap), refundable: x.refundable && y.refundable,
				fee: x.fee || y.fee, channels: x.channels, accts: x.accts})
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].amount < out[j].amount })
	return out
}

// TripFares is each class's fare for a trip over 1 leg or 2 as the
// fill sells it, in cents: the fare of the class that anyone may buy.
// A trip over 2 legs has the carrier's through fare where it files one,
// and otherwise the 2 local fares end on end. A class with no fare is
// not in the answer. It is what a whole trip's record keeps its revenue
// in shares of, and what the network programme prices the trip at.
func TripFares(t fare.Tariff, carrier string, legs ...world.Flight) map[string]int64 {
	out := map[string]int64{}
	if t == nil || len(legs) == 0 || len(legs) > 2 {
		return out
	}
	rungs := faresShown(t, carrier, legs[0].From, legs[len(legs)-1].To)
	if len(legs) == 2 && len(rungs) == 0 {
		rungs = faresJoined(faresShown(t, carrier, legs[0].From, legs[0].To), faresShown(t, carrier, legs[1].From, legs[1].To))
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
