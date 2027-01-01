package sim

// The money of the passengers who answer a long delay, and what a seat
// reads of them. The carrier's own system takes the answers
// (host/delays.go).

import (
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/rights"
	"github.com/adamf/wholesky/internal/world"
)

// mayRefund says a passenger of a flight that is this late may have the
// money back, by the law that covers the flight (rights.Owed.RefundRight).
// The carrier's system asks when it announces the delay, and the world
// then keeps the fares that the flight had: the refunds are a share of
// them, and a seat that is sold again adds a fare.
func (s *Sim) mayRefund(f world.Flight, depDelay, arrDelay int) bool {
	if !rights.For(s.disrupted(f, dayplan.Flight{DepDelay: depDelay, ArrDelay: arrDelay}, false)).RefundRight {
		return false
	}
	s.delayFares.LoadOrStore(dayplan.Key(f), s.legRevenue(f))
	return true
}

// delayedFlight is what the scorecard counts for the passengers who
// answered a long delay of a flight: the fares that they have back, and
// what the carrier pays the other carriers that now fly them.
func (s *Sim) delayedFlight(f world.Flight) (refunds, others int64) {
	t := s.Tenants[f.Carrier]
	if t == nil || s.External(f.Carrier) {
		return 0, 0
	}
	d, ok := t.DelayOf(f)
	if !ok {
		return 0, 0
	}
	fares := s.legRevenue(f)
	if v, ok := s.delayFares.Load(dayplan.Key(f)); ok {
		fares = v.(int64)
	}
	refunds, others = faresOfDelay(fares, d, func(flown string) int {
		if s.commerce == nil {
			return partners.InterlineCharge
		}
		return s.commerce.charge(f.Carrier, flown)
	})
	// A passenger of a booking that a distribution system holds, with the
	// money back through the agency (agencies.go).
	if back, _, _ := s.heldSeats(f, heldRetimed); back > 0 && d.Seats+d.Elsewhere > 0 {
		refunds += fares * int64(back) / int64(d.Seats+d.Elsewhere)
	}
	return refunds, others
}

// faresOfDelay divides the fares that a delayed flight had when its delay
// was announced by what its passengers answered. A seat's share is the
// fares divided by the seats that the flight had then: the carrier's own
// and those held elsewhere, as for a cancelled flight (faresByList).
//
//   - A party that asked for the money back has its share back.
//   - A party that has another flight of the carrier's own keeps the
//     ticket, and the carrier keeps the fare.
//   - A party on another carrier's flight costs its share less the service
//     charge between the 2 carriers.
//   - A party that accepted flies, and so does a party that has not
//     answered yet.
//
// charge is the service charge for a carrier that flies, in hundredths of
// a percent.
func faresOfDelay(fares int64, d host.Delayed, charge func(flown string) int) (refunds, others int64) {
	total := d.Seats + d.Elsewhere
	if total <= 0 {
		return 0, 0
	}
	share := func(seats int) int64 { return fares * int64(seats) / int64(total) }
	refunds = share(d.Refunded)
	for _, due := range billsOfMoved(movedByDelay(d), share, charge) {
		others += due
	}
	return refunds, others
}

// movedByDelay is the seats of a delayed flight's passengers on each
// other carrier that now flies them.
func movedByDelay(d host.Delayed) map[string]int {
	seats := map[string]int{}
	for _, m := range d.List {
		if !m.Refunded && onAnotherCarrier(m.Kind) {
			seats[m.Carrier] += m.Seats
		}
	}
	return seats
}

// billsOfDelay is what each other carrier bills the carrier of a delayed
// flight for the passengers that it now flies, in cents.
func billsOfDelay(fares int64, d host.Delayed, charge func(flown string) int) map[string]int64 {
	total := d.Seats + d.Elsewhere
	if total <= 0 {
		return nil
	}
	return billsOfMoved(movedByDelay(d), func(seats int) int64 { return fares * int64(seats) / int64(total) }, charge)
}

// delaysView is the day's long delays as a seat reads them: the sums, and
// each flight.
type delaysView struct {
	// Flights is the flights whose announced delay let the passengers ask
	// for the money back, and Passengers the seats of the carrier's own
	// book on them. Connecting is the passengers whose connection the delay
	// breaks: they do not answer.
	Flights    int `json:"flights"`
	Passengers int `json:"passengers"`
	Connecting int `json:"connecting"`
	// Told is the passengers whom a notice of the new times reached.
	// Answers is the bookings by what they answered. ToAnswer is the
	// passengers who were not told and have not been to the airport yet.
	// Refunded is the passengers who have the money back, and RefundAsked
	// their fares in cents. Moved is the passengers who have another
	// flight, by the kind of way in ByKind.
	Told        int            `json:"told"`
	Answers     map[string]int `json:"answers"`
	ToAnswer    int            `json:"to_answer"`
	Refunded    int            `json:"refunded"`
	RefundAsked int64          `json:"refund_asked"`
	Moved       int            `json:"moved"`
	ByKind      map[string]int `json:"by_kind"`
	Working     int            `json:"working"`
	List        []host.Delayed `json:"list"`
}

// delaysOf is the day's long delays of a carrier.
func (w seatWorld) delaysOf(code string, t *host.Tenant) delaysView {
	v := delaysView{Answers: map[string]int{}, ByKind: map[string]int{}, List: t.Delays(false)}
	for _, d := range v.List {
		v.Flights++
		v.Passengers += d.Seats
		v.Connecting += d.Connecting
		v.Told += d.Told
		v.ToAnswer += d.ToAnswer
		v.Refunded += d.Refunded
		v.Moved += d.Moved
		for k, n := range d.Answers {
			v.Answers[k] += n
		}
		for k, n := range d.ByKind {
			v.ByKind[k] += n
		}
		if d.Working {
			v.Working++
		}
		if f, ok := w.findFlight(code, d.Flight, d.Board); ok {
			refunds, _ := w.s.delayedFlight(f)
			v.RefundAsked += refunds
		}
	}
	return v
}
