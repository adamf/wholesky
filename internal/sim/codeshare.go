package sim

import (
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/world"
)

// operatingFlights gives, for a segment that was sold under a marketing
// code and number, the carrier and the number that fly it. A flight has
// 1 name in each count, whatever number a seat of it was sold under
// (internal/laws, share.go, the invariant S4).
func operatingFlights(m *world.Manifest) func(carrier, number, board string) (string, string, bool) {
	flies := map[string][2]string{}
	if m != nil {
		for _, f := range m.Flights {
			if f.Marketing != "" && f.Marketing != f.Carrier && f.MarketingNumber != "" {
				flies[revenue.Key(f.Marketing, f.MarketingNumber, f.From)] = [2]string{f.Carrier, f.Number}
			}
		}
	}
	return func(carrier, number, board string) (string, string, bool) {
		op, ok := flies[revenue.Key(carrier, number, board)]
		return op[0], op[1], ok
	}
}
