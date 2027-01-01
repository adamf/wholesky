package sim

import (
	"fmt"
	"strings"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// The aircraft out of the lines in a running world.
//
// A compiled schedule keeps some aircraft of each fleet out of its lines
// (world.Spare). On a day, some of them are in a heavy check and do not
// fly, and the others stand at the carrier's hub as spares
// (dayplan.Standings). The carrier pays the rent of each.
//
// The operations desk gives a spare to a flight whose aircraft goes
// technical after check-in opens, when a spare of the flight's type
// stands at the airport that the flight leaves. The flight then keeps its
// cabin: no smaller aircraft takes it and nobody is denied boarding. A
// spare has 1 flight in a day. The names stay with the lines: the spare
// flies the rest of the line under the line's name, and the aircraft that
// went technical is the spare of the next day.
//
// The desk does not take a spare for an aircraft that is out of place, or
// for one that is over the limit of its routine check. The plan swaps 2
// aircraft that each have a line (dayplan.Plan.Swap), and a spare has
// none.

// spareSignal is an aircraft out of the lines on the day, for a seat.
type spareSignal struct {
	Tail  string `json:"tail"`
	Type  string `json:"type"`
	Seats int    `json:"seats"`
	// Cabins is the seats of each cabin from the front, as C12Y138.
	Cabins string `json:"cabins,omitempty"`
	At     string `json:"at"`
	// State is "spare" for an aircraft that the desk can give to a flight,
	// "heavy check" for one that does not fly, and "in use" for a spare
	// that has a flight today. Flight is that flight.
	State  string `json:"state"`
	Flight string `json:"flight,omitempty"`
	// DaysLeft is the days of a heavy check that are left, with today, and
	// BackOnDay the day of the world on which the aircraft is a spare
	// again.
	DaysLeft  int `json:"days_left,omitempty"`
	BackOnDay int `json:"back_on_day,omitempty"`
}

// The states of an aircraft out of the lines.
const (
	spareFree  = "spare"
	spareHeavy = "heavy check"
	spareInUse = "in use"
)

// spareSignals is a carrier's aircraft out of the lines on the day, in
// the order of the schedule's list, with the count of each state.
func (s *Sim) spareSignals(code string) (list []spareSignal, free, heavy int) {
	list = []spareSignal{}
	for _, st := range dayplan.Standings(s.Manifest.Spares, int(s.dayOf(code))) {
		if st.Carrier != code {
			continue
		}
		sig := spareSignal{Tail: st.Tail, Type: st.Equipment, Seats: st.Seats, Cabins: cabins.Version(s.Manifest.CabinsOf(code, st.Equipment, st.Seats)), At: st.At, State: spareFree}
		switch took, used := s.spareUsed.Load(st.Tail); {
		case st.Heavy:
			sig.State, sig.DaysLeft, sig.BackOnDay = spareHeavy, st.Left, st.Back
			heavy++
		case used:
			sig.State, sig.Flight = spareInUse, took.(string)
		default:
			free++
		}
		list = append(list, sig)
	}
	return list, free, heavy
}

// spareAt is a spare that the desk can give to a flight: of the flight's
// carrier and type, at the airport that the flight leaves, not in a heavy
// check and with no flight today. It is "" when there is none.
func (s *Sim) spareAt(f world.Flight) string {
	for _, st := range dayplan.Standings(s.Manifest.Spares, int(s.dayOf(f.Carrier))) {
		if st.Carrier != f.Carrier || st.Equipment != f.Equipment || st.At != f.From || st.Heavy {
			continue
		}
		if _, used := s.spareUsed.Load(st.Tail); !used {
			return st.Tail
		}
	}
	return ""
}

// takeSpare gives a spare to a flight for the day. It reports false when
// another flight took the spare first.
func (s *Sim) takeSpare(tail string, f world.Flight) bool {
	name := f.Carrier + strings.TrimLeft(f.Number, "0")
	if _, taken := s.spareUsed.LoadOrStore(tail, name); taken {
		return false
	}
	if s.Airline != nil {
		s.Airline.Emit(f.Carrier, "action", fmt.Sprintf("the spare %s takes %s %s-%s: its aircraft went technical, and the flight keeps its cabin", tail, name, f.From, f.To), nil)
	}
	return true
}
