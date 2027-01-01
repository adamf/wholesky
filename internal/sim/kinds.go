package sim

import (
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// kindRuleOf is the fares of children and infants on the flights of a
// trip, by the kind of market (laws.KindRuleOf): a trip with each airport
// in the United States has the fares that carriers file there, and each
// other trip the international fares. The advance sales ask it for the
// count of a sale and for the price of its record.
//
// The world gives it to the fill. The fill's own rule reads the airports
// of the manifest that it is given, and the world gives the fill the
// flights of a day with no airports: on 31 December 2026 each trip of a
// measured day then had the international fares.
func (s *Sim) kindRuleOf(legs []world.Flight) laws.KindRule {
	if len(legs) == 0 {
		return laws.KindRuleOf(laws.FareInternational)
	}
	for _, f := range legs {
		if s.airports[f.From].Country != "United States" || s.airports[f.To].Country != "United States" {
			return laws.KindRuleOf(laws.FareInternational)
		}
	}
	return laws.KindRuleOf(laws.FareUnitedStates)
}
