package sim

// The cabin in a running world: the view that a carrier has of the count
// of a partner, and the moves that a seat of revenue management asks of
// the cabins of a flight (internal/laws/cabin.go, docs/laws-cabin.md).

import (
	"fmt"
	"strings"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// cabinMove asks the machine of the cabin for a move that a seat of
// revenue management asks of the cabins of a flight: the capacity of a
// cabin, the limit of a class, the status of a class, or the lift of the
// holds. The cabins of a flight are on sale while the flight is not
// cancelled and has not left, and the book of its carrier is not being
// written. In each other state the move is refused, with the state of the
// flight in the reason, and the cabins stay as they were.
//
// Until 31 December 2026 each of the 4 levers answered "done" for a
// flight that was cancelled.
func (s *Sim) cabinMove(t *host.Tenant, f world.Flight, on laws.Event, what string) (laws.Made, error) {
	subject := flightSubject(f)
	state, why := laws.CabinOnSale, ""
	switch of := s.flightState(f, s.minuteOf(f.Carrier)); {
	case s.fateOf(f).Cancelled:
		state, why = laws.CabinCancelled, fmt.Sprintf("the flight is %s: its cabins sell nothing, and they are as they were when it is reinstated", of)
	case s.flightHasLeft(f):
		state, why = laws.CabinClosed, fmt.Sprintf("the flight is %s: it has left", of)
	case t.Loading():
		state, why = laws.CabinLoading, "the book of the carrier's day is being written"
	}
	if state != laws.CabinOnSale {
		return laws.Made{}, laws.CabinSeats.Refuse(subject, state, on, why)
	}
	return laws.CabinSeats.Make(subject, state, on, what)
}

// partnerRoom is the seats that a class of a flight can still sell, as
// the inventory of the carrier that flies the flight shows it. A carrier
// that sells the flight under its own number asks it before it confirms
// a sale: the count of the cabin is at the flight that flies, and this is
// the view that a partner has of it. known is false when that carrier's
// inventory is not on this machine.
func (s *Sim) partnerRoom(op world.Flight, wireDate, class string) (room int, known bool) {
	t := s.Tenants[op.Carrier]
	if t == nil || t.Inventory == nil || s.External(op.Carrier) {
		return 0, false
	}
	if t.Loading() {
		// The book of that carrier is being written: its cabins are not
		// on sale.
		return 0, true
	}
	cabins, ok := t.Inventory.Departure(op.Carrier, op.Number, wireDate, op.From)
	if !ok {
		return 0, false
	}
	class = strings.ToUpper(class)
	for _, c := range cabins {
		for _, cl := range c.Classes {
			if cl.Class == class {
				return cl.Open, true
			}
		}
	}
	// The ladder of the flight does not have the class: the carrier that
	// flies decides.
	return 0, false
}
