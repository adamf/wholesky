package sim

import (
	"context"
	"fmt"
	"strings"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// What a carrier decides at an airport. The plan has the rules
// (internal/dayplan, deice.go and gates.go). This file has the cost of a
// de-icing on the scorecard, the lever that sets a carrier's policy for
// its de-icing, and the question to a seat about an arrival that waits
// for a gate.

// costDeIcing is the scorecard's line for the de-icing of the carrier's
// departures: the fluid and the service of each de-icing, by the size of
// the aircraft.
const costDeIcing = "de-icing"

// deIceCost is what the de-icings of a flight cost, in cents. An aircraft
// that is de-iced again costs that again.
func deIceCost(f world.Flight, fate dayplan.Flight) int64 {
	return int64(fate.DeIced) * dayplan.DeIceCost(f.Seats)
}

// The policies of the deice lever.
const (
	// deiceHold holds a departure at its gate before a de-icing when it
	// would take off after its holdover time.
	deiceHold = "hold"
	// deiceAgain is the tower's rule: the departure is de-iced at once, and
	// again when its holdover time passes in the queue for the runway.
	deiceAgain = "again"
)

// deicePolicy is a carrier's policy for its de-icing, in the words of the
// lever.
func (s *Sim) deicePolicy(code string) string {
	if s.fate.DeIceHold(code) {
		return deiceHold
	}
	return deiceAgain
}

// actAirports is the levers of the airports: deice.
func (w seatWorld) actAirports(code string, a airline.Action) (result string, done bool, err error) {
	if a.Kind != "deice" {
		return "", false, nil
	}
	s := w.s
	if s.fate == nil {
		return "", true, fmt.Errorf("the day has no plan")
	}
	var hold bool
	switch strings.ToLower(strings.TrimSpace(a.Policy)) {
	case deiceHold:
		hold = true
	case deiceAgain:
	default:
		return "", true, fmt.Errorf("no such policy %q: hold or again", a.Policy)
	}
	s.fate.SetDeIceHold(code, hold)
	changed := s.fate.Surface(s.Manifest, s.minute())
	mine := 0
	for _, f := range changed {
		if f.Carrier == code {
			mine++
		}
	}
	if hold {
		return fmt.Sprintf("the policy for de-icing is now hold: a departure that would take off more than %d minutes after its de-icing keeps its gate until it can take off inside that time. %d of your flights have another time today", dayplan.Holdover, mine), true, nil
	}
	return fmt.Sprintf("the policy for de-icing is now again: a departure is de-iced when it is ready, and again when it would take off more than %d minutes after its de-icing. %d of your flights have another time today", dayplan.Holdover, mine), true, nil
}

// workAirports works the airports of the day again when the day has
// changed, and has the desks tell the carriers what the airports do to
// their flights: a flight that a night rule stops, and an arrival that
// waits for a gate. The world's loop calls it in each of its turns. cur is
// the minute of the day.
func (s *Sim) workAirports(ctx context.Context, cur int) {
	s.fate.Surface(s.Manifest, cur)
	s.nightDesk(ctx)
	s.gateDesk(ctx, cur)
}

// gateAskAhead is the minutes before an arrival asks for a gate at which
// its carrier is told that it will wait, and a seat is asked. The plan can
// know of the wait hours before. A seat that was asked then would answer
// for a day that can still change. It is the world's number.
const gateAskAhead = 60

// gateDesk tells each carrier of its arrivals that wait longer than
// dayplan.GateAsk minutes for a gate or go to a remote stand, and asks the
// seats. cur is the minute of the day. An arrival is told of when it is
// gateAskAhead minutes or less from the minute at which it asks for a
// gate.
func (s *Sim) gateDesk(ctx context.Context, cur int) {
	for _, f := range s.fate.GateWaiters() {
		if at := s.fate.GateAt(f); at <= cur || at-cur > gateAskAhead {
			continue
		}
		if s.Tenants[f.Carrier] == nil || s.External(f.Carrier) {
			continue
		}
		if _, told := s.gateTold.LoadOrStore(dayplan.Key(f), true); told {
			continue
		}
		go s.askGate(ctx, f)
	}
}

// gateText is what the gates do to an arrival, in words: "" for a flight
// that has a gate with no wait.
func gateText(f world.Flight, fate dayplan.Flight) string {
	switch {
	case fate.Cancelled:
		return ""
	case fate.Remote && fate.GateWait > 0:
		return fmt.Sprintf("waits %d minutes for a gate at %s and goes to a remote stand: a bus has its passengers at the terminal %d minutes after that, at %s", fate.GateWait, f.To, fate.Bus, hhmm(f.ArrMin+fate.ArrDelay))
	case fate.Remote:
		return fmt.Sprintf("goes to a remote stand at %s with no wait: a bus has its passengers at the terminal %d minutes after that, at %s", f.To, fate.Bus, hhmm(f.ArrMin+fate.ArrDelay))
	case fate.GateWait > 0:
		return fmt.Sprintf("waits %d minutes for a gate at %s, to %s", fate.GateWait, f.To, hhmm(f.ArrMin+fate.ArrDelay))
	}
	return ""
}

// askGate tells a carrier of an arrival that waits for a gate, and asks
// the seat that runs operations: wait, as the desk has it, or go to a
// remote stand at once. The answer goes to the plan, and the airports are
// worked again with it. The question closes when the flight asks for a
// gate: a flight that has asked keeps its wait.
func (s *Sim) askGate(ctx context.Context, f world.Flight) {
	if s.Airline == nil {
		return
	}
	fate := s.fate.Of(f)
	text := gateText(f, fate)
	if text == "" {
		return
	}
	s.Airline.Emit(f.Carrier, "incident", flightName(f)+" "+text, map[string]any{"flight": f.Carrier + f.Number, "board": f.From, "gate_wait": fate.GateWait})
	if fate.GateChoice != "" {
		// The seat has chosen.
		return
	}
	narrow, wide := s.fate.GatesBySize(f.Carrier, f.To)
	size := "a narrow-body gate or a wide-body gate"
	if dayplan.GateSizeOf(f.Equipment, f.Seats) == dayplan.GateWide {
		size = "a wide-body gate"
	}
	detail := fmt.Sprintf("%s needs %s at %s, where you have %d narrow-body gates and %d wide-body gates, and none that it can take is free when it comes at %s. Wait: it waits on the taxiway for the first gate that an aircraft leaves, and the desk sends it to a remote stand when it has waited %d minutes. Remote: it goes to a remote stand at once when no gate is free, and a bus takes its passengers, its bags and its crew to the terminal in %d minutes. The minutes of each choice are in its arrival delay: its passengers have that much less time for a connection, and the next leg of its aircraft can leave that much later.",
		flightName(f), size, f.To, narrow, wide, hhmm(s.fate.GateAt(f)), dayplan.MaxGateWait, dayplan.RemoteStandMin)
	ask, done := s.untilMinute(ctx, s.fate.GateAt(f))
	defer done()
	choice := s.Airline.Ask(ask, airline.Decision{Carrier: f.Carrier, Department: "ops", Flight: f.Carrier + f.Number, Board: f.From,
		Title:  fmt.Sprintf("%s %s", flightName(f), text),
		Detail: detail,
		Options: []airline.Option{
			{Key: dayplan.GateWaits, Label: "wait for a gate"},
			{Key: dayplan.GateRemote, Label: fmt.Sprintf("go to a remote stand at once (%d minutes of bus)", dayplan.RemoteStandMin)},
		}, Default: dayplan.GateWaits})
	if choice != dayplan.GateRemote {
		return
	}
	// The plan has the choice. A flight that has asked for a gate keeps its
	// wait, and one that finds a gate free takes it.
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.GateChoice = choice })
	s.fate.Surface(s.Manifest, s.minute())
	now := gateText(f, s.fate.Of(f))
	if now == "" {
		now = "has a gate at " + f.To + " with no wait"
	}
	s.Airline.Emit(f.Carrier, "action", "the seat chose a remote stand for "+flightName(f)+": it "+now, nil)
}

// gateSizeName is the size of a gate in the board's words: "" for a
// flight whose aircraft has no gate.
func gateSizeName(size int) string {
	switch size {
	case dayplan.GateNarrow:
		return "narrow"
	case dayplan.GateWide:
		return "wide"
	}
	return ""
}
