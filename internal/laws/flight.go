package laws

import "fmt"

// The flight: 1 leg of 1 day, with passengers or as a ferry.
//
// An airline records 4 times of each leg: out of the gate, off the ground,
// on the ground and into the gate (OOOI). The states of the day of a
// flight are those 4, the state before them, and the 3 ways in which a leg
// does not end at its gate: it has no aircraft or no crew, it is
// cancelled, or it lands at another airport. docs/laws.md has the table,
// the sources and what the model does not do.

// The states of the day of a flight.
const (
	// FlightScheduled: the flight is to leave, and has not left.
	FlightScheduled State = "scheduled"
	// FlightUncovered: the plan has no aircraft or no crew for the flight.
	// The world has not heard a cancellation, and the flight can be saved
	// or cancelled.
	FlightUncovered State = "uncovered"
	// FlightOut: off the blocks. FlightOff: in the air. FlightOn: on the
	// ground at the destination. FlightIn: on the blocks there.
	FlightOut State = "out"
	FlightOff State = "off"
	FlightOn  State = "on"
	FlightIn  State = "in"
	// FlightDiverted: on the ground at another airport than the
	// destination. The leg ends there.
	FlightDiverted State = "diverted"
	// FlightCancelled: the world has heard that the flight does not fly.
	FlightCancelled State = "cancelled"
)

// The events of the day of a flight.
const (
	FlightRetime   Event = "retime"
	FlightReassign Event = "take another aircraft"
	// FlightSubstitute: an aircraft of another type takes the flight.
	// FlightWait: the flight is held for passengers who connect to it.
	FlightSubstitute Event = "substitute"
	FlightWait       Event = "wait for connections"
	FlightUncover    Event = "lose its aircraft or its crew"
	FlightCover      Event = "get an aircraft and a crew"
	FlightCancel     Event = "cancel"
	FlightReinstate  Event = "reinstate"
	FlightLeave      Event = "leave the gate"
	FlightReturn     Event = "return to the gate"
	FlightTakeOff    Event = "take off"
	FlightLand       Event = "land"
	FlightDivert     Event = "land at another airport"
	FlightArrive     Event = "arrive at the gate"
)

// The needs of the moves, in the words of the table.
const (
	needNotPast   = "the time is after the present (L6)"
	needSchedule  = "the time is not before the time of the schedule (L7)"
	needAircraft  = "an aircraft is at the airport, fit to fly and turned (the aircraft's machine)"
	needCrew      = "each crew member that the type needs is at the aircraft, not sick and inside the limits (the crew member's machine)"
	needSlot      = "the time is not before the slot, when a programme has the flight (the slot's machine)"
	needSameType  = "the other aircraft is of the type of the flight"
	needNotice    = "the time is the notice or more after the present"
	needNotHeard  = "the world has heard no cancellation"
	needNoCover   = "no aircraft or no crew can be there"
	sourceOOOI    = "the OOOI times of ACARS: out, off, on, in (en.wikipedia.org/wiki/OOOI). The movement message of IATA's Airport Handling Manual 780: not read"
	sourceModel   = "the model"
	sourceCarrier = "the carrier's own rule: not read. The model has the lever of a seat"
)

// FlightDay is the machine of the day of a flight.
var FlightDay = Register(&Machine{Class: ClassFlight, Name: "the day of a flight", Start: FlightScheduled, Moves: []Move{
	{FlightScheduled, FlightRetime, FlightScheduled, []string{needNotPast, needSchedule, needAircraft, needCrew, needSlot}, sourceModel + ": the estimate of a flight is data of the state scheduled"},
	{FlightScheduled, FlightReassign, FlightScheduled, []string{needSameType, needAircraft}, sourceCarrier + " (swap)"},
	{FlightScheduled, FlightSubstitute, FlightScheduled, []string{"the other aircraft is at the airport, fit to fly and turned", "the crew can fly the other type: the model's crews are qualified for 1 of 3 fleets (regional, narrow-body, wide-body)", "the cabin crew is enough for the seats of the other type (14 CFR 121.391(a))", "the other type can fly the distance of the leg", "each passenger has a seat, or is moved or denied by the rules (the cabin's machine and the coupon's)", "departure control has the flight open (stream irops)"},
		sourceCarrier + " (substitute). A pilot flies the types of the pilot's rating (14 CFR 61.31(a), not read)"},
	{FlightScheduled, FlightWait, FlightScheduled, []string{"the wait is 20 minutes at the most", "the counter's last wave has not passed", "the flight holds no slot", needCrew, "each leg after it leaves no later than those minutes less its buffers (L7)"}, sourceModel + ": the desk of the connections (stream irops)"},
	{FlightScheduled, FlightUncover, FlightUncovered, []string{needNoCover}, sourceModel + ": the plan finds that the aircraft or the crew cannot be there"},
	{FlightUncovered, FlightCover, FlightScheduled, []string{needNotHeard, needAircraft, needCrew, needNotPast}, sourceModel + ": a swap, a ferry, a reserve or a positioned crew"},
	{FlightScheduled, FlightCancel, FlightCancelled, nil, sourceCarrier + " (cancel)"},
	{FlightUncovered, FlightCancel, FlightCancelled, nil, sourceCarrier + " (cancel), and the desk 2 hours before the time of the flight"},
	{FlightCancelled, FlightReinstate, FlightScheduled, []string{needNotice, needSchedule, needAircraft, needCrew, needSlot}, sourceCarrier + " (reinstate)"},
	{FlightScheduled, FlightLeave, FlightOut, []string{needNotPast, needSchedule, needAircraft, needCrew, needSlot}, sourceOOOI},
	{FlightOut, FlightReturn, FlightScheduled, nil, sourceOOOI + ". The model does not make this move"},
	{FlightOut, FlightTakeOff, FlightOff, nil, sourceOOOI},
	{FlightOff, FlightLand, FlightOn, []string{"the leg is no shorter than its distance at the speed of its type (L3)"}, sourceOOOI},
	{FlightOff, FlightDivert, FlightDiverted, []string{"the destination takes no landing, or a night rule closes it"}, sourceModel + ": a diversion ends the leg, and an air return is a diversion to the origin"},
	{FlightOn, FlightArrive, FlightIn, nil, sourceOOOI},
}})

// FlightAsked is the events of the day of a flight that a carrier asks
// with a command. The other events of the table are the world's: nobody
// asks a flight to take off, to land or to lose its crew.
var FlightAsked = []Event{FlightCancel, FlightCover, FlightReassign, FlightReinstate, FlightRetime, FlightSubstitute, FlightWait}

// RefuseFlight is the refusal of a command for a flight in a state. It is
// the refusal of the machine, and its list of what the flight can do has
// only the events that a command asks (FlightAsked): the answer of a
// command says what the carrier can ask next. A flight that has left has
// an empty list.
func RefuseFlight(subject string, is State, asked Event, why string) *Refusal {
	r := FlightDay.Refuse(subject, is, asked, why)
	var can []Event
	for _, e := range r.Can {
		for _, a := range FlightAsked {
			if e == a {
				can = append(can, e)
			}
		}
	}
	r.Can = can
	return r
}

// FlightStateOf is the state of a leg of a picture at the minute of the
// picture. The model has 1 time for out and off and 1 for on and in: a leg
// that has left and has not arrived is out, and a leg that has arrived is
// in.
func FlightStateOf(l Leg, now int) State {
	switch {
	case l.Cancelled && l.Final:
		return FlightCancelled
	case l.Cancelled:
		return FlightUncovered
	case !l.Left:
		return FlightScheduled
	case now < l.Arr:
		return FlightOut
	case l.Diverted:
		return FlightDiverted
	}
	return FlightIn
}

// Departure is the facts of a leg for the move from scheduled to out: the
// minute of the present, the time that the leg has by its schedule, its
// own delay and its slot, and each thing that it needs with the minute
// from which that thing is at the gate.
type Departure struct {
	Leg string
	// Now is the minute of the present, and -1 before the day.
	Now int
	// Standing is the time of the leg before the day's chain: its time of
	// the schedule with its own delay and its slot.
	Standing int
	// Needs is the things that the leg waits for, in the order in which
	// the delay is given to them.
	Needs []Ready
	// Held is the minutes for which the airports hold the leg after the
	// time of this move: a night rule, a remote stand, the tower and the
	// de-icing. The leg leaves that much later, and the present is held
	// against the time with them.
	Held int
}

// Ready is 1 thing that a leg needs and the minute from which it is at the
// gate. With Never, the thing cannot be there, and Why says why.
type Ready struct {
	What  string
	At    int
	Never bool
	Why   string
}

// ThePresent is the name of the need of L6 in the waits of Leaves: the leg
// is at its gate at the present, and does not leave before the present
// minute. The present minute is not the past: a leg can leave in the
// minute of the decision.
const ThePresent = "the present"

// Leaves is the minute at which the leg leaves: when the last thing that
// it needs is there, and not before the present minute (L6 and L7). The waits are the minutes that each need adds to the time,
// in the order of the needs. The need of the present comes after the first
// need: a leg whose first need is there and whose time has passed waited
// for that need until the present. A need that can never be there gives a
// refusal of the move, with its reason.
func (d Departure) Leaves() (minute int, waits []Wait, err error) {
	minute = d.Standing
	add := func(what string, at int) {
		w := Wait{Cause: what}
		if at > minute {
			w.Min, minute = at-minute, at
		}
		waits = append(waits, w)
	}
	present := func() {
		if d.Now >= 0 {
			add(ThePresent, d.Now-d.Held)
		}
	}
	for i, n := range d.Needs {
		if n.Never {
			return 0, nil, FlightDay.Refuse(d.Leg, FlightScheduled, FlightLeave, n.Why)
		}
		add(n.What, n.At)
		if i == 0 {
			present()
		}
	}
	if len(d.Needs) == 0 {
		present()
	}
	return minute, waits, nil
}

// reaches says a machine has a chain of moves from a state to another.
// skip is the events that the model does not make.
func reaches(m *Machine, from, to State, skip map[Event]bool) bool {
	if from == to {
		return true
	}
	seen := map[State]bool{from: true}
	for grew := true; grew; {
		grew = false
		for _, mv := range m.Moves {
			if seen[mv.From] && !seen[mv.To] && !skip[mv.On] {
				seen[mv.To], grew = true, true
			}
		}
	}
	return seen[to]
}

// Moved is the law of the machines for 2 pictures of 1 day, the second
// after the first: the change of each leg between them is a chain of moves
// of the table. A leg that has left is not scheduled again, and a leg that
// is out is not cancelled.
const Moved Law = "M1"

// Walked holds each leg of 2 pictures against the machine of the day of a
// flight: its state in the second picture is reached from its state in the
// first by moves that the model makes.
func Walked(before, after Picture) []Violation {
	var out []Violation
	was := make(map[string]*Leg, len(before.Legs))
	for i := range before.Legs {
		was[before.Legs[i].ID] = &before.Legs[i]
	}
	never := map[Event]bool{FlightReturn: true}
	for i := range after.Legs {
		l := &after.Legs[i]
		w := was[l.ID]
		if w == nil || l.Ferry {
			continue
		}
		a, b := FlightStateOf(*w, before.Now), FlightStateOf(*l, after.Now)
		if !reaches(FlightDay, a, b, never) {
			out = append(out, Violation{Law: Moved, Subject: l.ID, Text: fmt.Sprintf("%s was %s and is %s: the day of a flight has no moves from the one to the other", l.ID, a, b)})
			continue
		}
		// The times of a leg that has left do not change: out is a time
		// that was, and no command gives it again.
		if w.Left && l.Left && !l.Cancelled && w.Dep != l.Dep {
			out = append(out, Violation{Law: Moved, Subject: l.ID, Text: fmt.Sprintf("%s left at %s, and now it left at %s: the time of a leg that is out does not change", l.ID, Clock(w.Dep), Clock(l.Dep))})
		}
	}
	return sortViolations(out)
}
