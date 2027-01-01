package sim

// The day of a flight, as the commands of a seat ask it.
//
// The machine of a flight is the work of the stream "laws"
// (internal/laws/flight.go, docs/laws.md). Until that file is on main,
// this file has the states and the events that the commands cancel,
// retime, substitute and the wait for connections need, in a table that
// is not registered, and 1 function, askFlight, that those commands call.
// When the machine of the flight is on main, askFlight asks it, and this
// table goes.

import (
	"fmt"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// The 8 states of a flight, as the stream "laws" has them. A flight is
// uncovered when the plan has no aircraft or no crew for it, or expects to
// cancel it for another cause, and the world has heard no cancellation: it
// can be saved or cancelled.
const (
	flightScheduled laws.State = "scheduled"
	flightUncovered laws.State = "uncovered"
	flightCancelled laws.State = "cancelled"
	flightOut       laws.State = "out"
	flightOff       laws.State = "off"
	flightOn        laws.State = "on"
	flightIn        laws.State = "in"
	flightDiverted  laws.State = "diverted"
)

// The events of a flight that the commands of this file's callers ask.
const (
	doCancel     laws.Event = "cancel"
	doRetime     laws.Event = "retime"
	doWait       laws.Event = "wait for connections"
	doSubstitute laws.Event = "substitute"
	doReinstate  laws.Event = "reinstate"
)

// flightDay is the part of the machine of a flight that those commands
// need. It is not registered: the machine of the class is the stream
// "laws"'s.
var flightDay = &laws.Machine{Class: laws.ClassFlight, Name: "the day of a flight, for the commands of a seat", Start: flightScheduled, Moves: []laws.Move{
	{From: flightScheduled, On: doCancel, To: flightCancelled, Needs: []string{"the flight has not left"}, Source: "the model"},
	{From: flightUncovered, On: doCancel, To: flightCancelled, Needs: []string{"the flight has not left"}, Source: "the model"},
	{From: flightScheduled, On: doRetime, To: flightScheduled, Needs: []string{"the time is not before the schedule, the present, the record, the slot, the aircraft and the crew"}, Source: "the model"},
	{From: flightUncovered, On: doRetime, To: flightScheduled, Needs: []string{"the plan flies the flight at the time asked"}, Source: "the model"},
	{From: flightScheduled, On: doWait, To: flightScheduled, Needs: []string{"20 minutes at the most", "before the counter's last wave", "the flight holds no slot"}, Source: "the model"},
	{From: flightScheduled, On: doSubstitute, To: flightScheduled, Needs: []string{"departure control has the flight open", "the carrier has a smaller type"}, Source: "the model"},
	{From: flightCancelled, On: doReinstate, To: flightScheduled, Needs: []string{"the aircraft and a crew are there", "45 minutes or more from the present"}, Source: "the model"},
}}

// flightSubject names a flight in a refusal and in a move.
func flightSubject(f world.Flight) string { return f.Carrier + f.Number + " from " + f.From }

// flightStateAsked is the state of a flight of today, as this file's
// stand-in reads it. The join with laws.FlightDay and Sim.flightState
// (laws.go) is not made yet: 1 class has 2 tables in this tree.
func (s *Sim) flightStateAsked(f world.Flight) laws.State {
	fate := s.fateOf(f)
	pos := s.minuteOf(f.Carrier)
	t := s.Tenants[f.Carrier]
	switch {
	case s.heard(f), t != nil && !s.External(f.Carrier) && t.Cancelled(f, s.dateOf(f.Carrier)):
		return flightCancelled
	case fate.Cancelled:
		return flightUncovered
	case pos >= f.ArrMin+fate.ArrDelay && (fate.Left || pos >= f.DepMin+fate.DepDelay):
		if fate.Divert != "" {
			return flightDiverted
		}
		return flightIn
	case fate.Left || pos >= f.DepMin+fate.DepDelay:
		return flightOff
	}
	return flightScheduled
}

// askFlight asks the machine of a flight for an event. It gives the state
// of the flight, and the *laws.Refusal when a flight in that state has no
// such move.
func (s *Sim) askFlight(f world.Flight, on laws.Event) (laws.State, error) {
	is := s.flightStateAsked(f)
	if _, ok := flightDay.Move(is, on); !ok {
		return is, flightDay.Refuse(flightSubject(f), is, on, "")
	}
	return is, nil
}

// refuseFlight is the refusal of an event whose needs do not hold. why is
// the need, with its figures.
func (s *Sim) refuseFlight(f world.Flight, on laws.Event, why string) *laws.Refusal {
	return flightDay.Refuse(flightSubject(f), s.flightStateAsked(f), on, why)
}

// madeFlight is a move of a flight that was made.
func madeFlight(f world.Flight, was laws.State, on laws.Event, what string) laws.Made {
	mv, _ := flightDay.Move(was, on)
	return laws.Made{Class: laws.ClassFlight, Subject: flightSubject(f), Was: was, On: on, Is: mv.To, What: what}
}

// whyNoSubstitute is the need of a substitution that did not hold, when
// the carrier's systems gave the flight no other aircraft.
func (s *Sim) whyNoSubstitute(t *host.Tenant, f world.Flight, day time.Time) string {
	fl, err := t.DCS.Flight(dcs.Key{Flight: f.Carrier + f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: f.From})
	switch {
	case err != nil:
		return "departure control does not have the flight yet: its name list goes to the airport 180 minutes before the departure, and an aircraft is substituted after that"
	case fl.State == dcs.StateClosed:
		return "departure control has closed the flight"
	case host.SmallerType(f.Carrier, fl.Equipment) == "":
		return fmt.Sprintf("%s has no smaller type than the %s that flies it. No aircraft was substituted", f.Carrier, fl.Equipment)
	}
	return "no aircraft was substituted"
}
