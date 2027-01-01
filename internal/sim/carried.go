package sim

import (
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/world"
)

// chargeOf is the charge that a carrier keeps of a coupon that another
// carrier flies, in hundredths of a per cent, by the carrier that flies.
func (s *Sim) chargeOf(issued string) func(flown string) int {
	return func(flown string) int {
		if s.commerce == nil {
			return partners.InterlineCharge
		}
		return s.commerce.charge(issued, flown)
	}
}

// carried is what each carrier billed the other carriers of this machine
// for the passengers that it flies after they had moved them to it, in
// cents. It is the other side of the cost "seats on other carriers": each
// amount that a scorecard has in that cost is revenue of the carrier that
// is paid, at the same moment. So the fares of a passenger who is moved
// to another carrier are in the world 1 time: the first carrier keeps
// the charge, and the carrier that flies has the rest.
//
// It reads the flights as the scorecard of each first carrier reads them
// now: a cancelled flight by its list, a flight that was put back by what
// its cancellation had moved, and a long delay by its answers. It is
// worked out again every 10 seconds at most.
func (s *Sim) carried() map[string]int64 {
	if c := s.commerce; c != nil {
		c.carriedMu.Lock()
		defer c.carriedMu.Unlock()
		if c.carried != nil && c.carriedAt.After(time.Now().Add(-10*time.Second)) {
			return c.carried
		}
		c.carried, c.carriedAt = s.billsOfTheDay(), time.Now()
		return c.carried
	}
	return s.billsOfTheDay()
}

func (s *Sim) billsOfTheDay() map[string]int64 {
	out := map[string]int64{}
	w := seatWorld{s}
	for code, t := range s.Tenants {
		if t == nil || s.External(code) {
			continue
		}
		pos := w.at(code)
		for _, f := range s.flying(code) {
			for flown, due := range s.billsOf(w, f, pos) {
				if flown != "" {
					out[flown] += due
				}
			}
		}
	}
	return out
}

// billsOf is what the other carriers bill the carrier of a flight for
// its passengers that they fly, as the carrier's scorecard counts the
// cost at a position of its clock (scoreAt).
func (s *Sim) billsOf(w seatWorld, f world.Flight, pos float64) map[string]int64 {
	out := map[string]int64{}
	add := func(bills map[string]int64) {
		for flown, due := range bills {
			out[flown] += due
		}
	}
	t := s.Tenants[f.Carrier]
	cancelled := w.flightStatus(f, s.fateOf(f), pos) == "cancelled"
	if cancelled && t != nil {
		if r, ok := t.ReaccommodationOf(f); ok && r.Seats+r.Elsewhere > 0 {
			add(billsByList(s.legRevenue(f), r, s.chargeOf(f.Carrier)))
		}
	}
	if re := s.reinstatedOf(f); re != nil && !cancelled {
		add(re.bills)
	}
	if t != nil {
		if d, ok := t.DelayOf(f); ok {
			fares := s.legRevenue(f)
			if v, ok := s.delayFares.Load(dayplan.Key(f)); ok {
				fares = v.(int64)
			}
			add(billsOfDelay(fares, d, s.chargeOf(f.Carrier)))
		}
	}
	return out
}
