package sim

// The laws of the coupon and of the time of a flight, asked of a running
// world (docs/laws.md). /invariants.json has them beside the laws of the
// inventory: for each law the things that were held against it, the count
// of the breaches, and the first breach.
//
//   - C1. The passengers of each cancelled flight of the day, in the
//     carrier's own book, are the passengers on the flight, moved, left
//     and refunded.
//   - N1. For each flight of which a carrier told a time today, and that
//     has not left, the carrier's departure control, distribution and the
//     partner that sells the flight hold the time that the day's plan has.
//     The bookings are not read here: a test reads them
//     (host.TimeBreaches).
//
// The plan can move a time between 2 minutes of the world, and the
// carrier tells the parties in the next minute. A breach of N1 that
// stands for longer than that is a fault.

import (
	"context"
	"sort"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
)

// LawCheck is 1 law of a class of things as a running world holds it.
type LawCheck struct {
	// Law is the name of the invariant in docs/laws.md, and About says it
	// in a few words.
	Law   string `json:"law"`
	About string `json:"about"`
	// Checked is the things that were held against the law, Breaches the
	// count of those that break it, and First the first of them.
	Checked  int          `json:"checked"`
	Breaches int          `json:"breaches"`
	First    *laws.Breach `json:"first,omitempty"`
}

func (c *LawCheck) add(breaches []laws.Breach) {
	for i := range breaches {
		if c.Breaches == 0 {
			c.First = &breaches[i]
		}
		c.Breaches++
	}
}

// mergeLaws folds another shard's checks of the laws into a list.
func mergeLaws(into, other []LawCheck) []LawCheck {
	for _, o := range other {
		found := false
		for i := range into {
			if into[i].Law != o.Law {
				continue
			}
			found = true
			into[i].Checked += o.Checked
			if into[i].Breaches == 0 {
				into[i].First = o.First
			}
			into[i].Breaches += o.Breaches
		}
		if !found {
			into = append(into, o)
		}
	}
	return into
}

// lawChecks holds this process's carriers against C1 and N1.
func (s *Sim) lawChecks(tenants map[string]*host.Tenant) []LawCheck {
	c1 := LawCheck{Law: "C1", About: "the passengers of a cancelled flight are on the flight, moved, left or refunded, and the counts add up"}
	n1 := LawCheck{Law: "N1", About: "each party that was told a time of a flight holds the time that the day's plan has"}
	codes := make([]string, 0, len(tenants))
	for code := range tenants {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	ctx := context.Background()
	for _, code := range codes {
		t := tenants[code]
		if t == nil || s.External(code) {
			continue
		}
		for _, r := range t.Reaccommodation(false) {
			c1.Checked++
			c1.add(r.Counted().Breaches())
		}
		flights, breaches := t.TimeBreaches(ctx, s.minuteOf(code), false)
		n1.Checked += flights
		n1.add(breaches)
	}
	return []LawCheck{c1, n1}
}
