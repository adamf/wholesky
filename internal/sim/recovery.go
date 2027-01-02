package sim

// Recovery by hand. A cancelled flight's aircraft stays where it is, and
// the plan cancels the legs that it cannot reach (internal/dayplan,
// lines.go). A seat has 3 levers to get them back: a swap gives 2
// aircraft each other's remaining legs, a ferry flies an aircraft empty to
// where a leg needs it, and a positioning puts a reserve crew from a crew
// base on a flight to the station of a leg. This file is those levers,
// the questions that the world asks a seat when a leg has no aircraft,
// and what a ferry says on the wire and costs.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/adamf/jetway/pkg/mvt"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// reg is the registration that a flight's aircraft reports under: the
// schedule's, or another aircraft's after a swap.
func (s *Sim) reg(f world.Flight) string {
	if s.planned() {
		if a := s.flightPlan(f).Aircraft(f); a != "" {
			return a
		}
	}
	return regOf(f)
}

func flightName(f world.Flight) string {
	return f.Carrier + strings.TrimLeft(f.Number, "0") + " " + f.From + "-" + f.To
}

// tailNow is one aircraft of a carrier at the present.
func (s *Sim) tailNow(code, tail string, pos int) (dayplan.Tail, bool) {
	for _, t := range s.dayPlan(code).Fleet(s.Manifest, code, pos) {
		if t.Tail == tail {
			return t, true
		}
	}
	return dayplan.Tail{}, false
}

// ferryBlock is the minutes that a ferry takes between 2 airports: the
// shortest block that the schedule has over the pair, or 800 km in an
// hour with 25 minutes on the ground at the 2 ends.
func (s *Sim) ferryBlock(from, to string) int {
	best := 0
	for _, f := range s.everyFlight() {
		if f.From != from || f.To != to {
			continue
		}
		block := f.BlockMin
		if block <= 0 {
			block = f.ArrMin - f.DepMin
		}
		if block > 0 && (best == 0 || block < best) {
			best = block
		}
	}
	if best > 0 {
		return best
	}
	a, okA := s.airports[from]
	b, okB := s.airports[to]
	if !okA || !okB {
		return 120
	}
	return int(kmBetween(a.Lat, a.Lon, b.Lat, b.Lon)/800*60) + 25
}

// tell puts on a carrier's tape what a recovery changed, and returns it in
// a few words for the seat that asked.
func (s *Sim) tell(changed []world.Flight) string {
	var later, back, lost []string
	for _, g := range changed {
		fate := s.fateOf(g)
		text := ""
		switch {
		case fate.Cancelled:
			text = flightName(g) + ": " + fate.Reason
			lost = append(lost, text)
		case fate.DepDelay > 0:
			text = fmt.Sprintf("%s leaves %s (+%d) with %s", flightName(g), hhmm(g.DepMin+fate.DepDelay), fate.DepDelay, s.reg(g))
			later = append(later, text)
		default:
			text = fmt.Sprintf("%s leaves on time with %s", flightName(g), s.reg(g))
			back = append(back, text)
		}
		if s.Airline != nil {
			s.Airline.Emit(g.Carrier, "incident", text, map[string]any{"flight": g.Carrier + g.Number, "board": g.From, "delay": fate.DepDelay, "cancelled": fate.Cancelled})
		}
	}
	var parts []string
	for _, list := range [][]string{back, later, lost} {
		if len(list) > 4 {
			list = append(list[:4:4], fmt.Sprintf("and %d more", len(list)-4))
		}
		parts = append(parts, list...)
	}
	if len(parts) == 0 {
		return "no flight changed"
	}
	return strings.Join(parts, "; ")
}

// tapeWords is an error in the words of the desk's tape. The tape has the
// need of a refusal, after the words of the lever. The state of the thing
// and what can be asked of it are the answer of a command, and the tape
// does not have them.
func tapeWords(err error) string {
	var no *laws.Refusal
	if errors.As(err, &no) && no.Why != "" {
		return strings.Replace(err.Error(), no.Error(), no.Why, 1)
	}
	return err.Error()
}

// heard says the world has heard a flight's cancellation: it is final.
func (s *Sim) heard(f world.Flight) bool {
	_, done := s.announced.Load(dayplan.Key(f))
	return done
}

// swapTails is the swap lever for a desk, which hears no moves.
func (s *Sim) swapTails(code, one, two string) (string, error) {
	return s.swapTailsFor(context.Background(), code, one, two)
}

// swapTailsFor is the swap lever. It tells the command each move that it
// made: each flight that has another aircraft, and each flight that lost
// its crew by it. A swap that gives no flight another aircraft is
// refused: the 2 aircraft have no leg that has not left.
func (s *Sim) swapTailsFor(ctx context.Context, code, one, two string) (string, error) {
	pos := s.minuteOf(code)
	type before struct {
		f        world.Flight
		aircraft string
		was      laws.State
	}
	var legs []before
	for _, f := range s.flying(code) {
		if ac := s.flightPlan(f).Aircraft(f); ac == one || ac == two {
			legs = append(legs, before{f, ac, s.flightState(f, pos)})
		}
	}
	// The swap is a move of each flight that takes another aircraft, and
	// the move needs an aircraft at the airport of the flight. A swap that
	// leaves a leg with no aircraft is not made, and the answer is the
	// refusal of the flight's machine (dayplan.SwapCovered). The lever once
	// made each swap and said which legs had lost their aircraft.
	// A swap of 2 aircraft that have no leg still to leave gives no flight
	// another aircraft: it is refused by the machine of the aircraft. Until
	// 1 January 2027 the plan's own error came first, in plain words and
	// with no refusal of a machine.
	left := 0
	for _, l := range legs {
		if fate := s.fateOf(l.f); !fate.Cancelled && pos < l.f.DepMin+fate.DepDelay {
			left++
		}
	}
	if len(legs) > 0 && left == 0 {
		return "", laws.Airframe.Refuse(one, laws.AircraftReady, laws.AircraftTake, fmt.Sprintf("%s and %s have no leg that has not left: a swap of the 2 changes nothing", one, two))
	}
	changed, err := s.dayPlan(code).SwapCovered(s.Manifest, code, one, two, pos)
	if err != nil {
		return "", err
	}
	moved := 0
	for _, l := range legs {
		now := s.flightPlan(l.f).Aircraft(l.f)
		if now == l.aircraft {
			continue
		}
		moved++
		what := "it has " + now + ", and had " + l.aircraft
		if fate := s.fateOf(l.f); fate.Cancelled {
			what += ": " + fate.Reason
		}
		s.flightMoved(ctx, l.f, l.was, what, laws.FlightReassign, laws.FlightUncover, laws.FlightCover)
	}
	if moved == 0 {
		return "", laws.Airframe.Refuse(one, laws.AircraftReady, laws.AircraftTake, fmt.Sprintf("%s and %s have no leg that has not left: a swap of the 2 changes nothing", one, two))
	}
	return fmt.Sprintf("%s and %s have each other's legs from now. %s", one, two, s.tell(changed)), nil
}

// ferryTail is the ferry lever for a desk, which hears no moves.
func (s *Sim) ferryTail(code, tail, to string, f *world.Flight, inMinutes int) (string, error) {
	return s.ferryTailFor(context.Background(), code, tail, to, f, inMinutes)
}

// ferryTailFor is the ferry lever: an aircraft flies empty to an airport.
// f, when it is a flight, is the leg that the aircraft is positioned for.
// It tells the command the move of the aircraft, which takes the ferry as
// a leg, and the move of the flight that the ferry is for, when that
// flight has an aircraft by it.
func (s *Sim) ferryTailFor(ctx context.Context, code, tail, to string, f *world.Flight, inMinutes int) (string, error) {
	pos := s.minuteOf(code)
	tl, ok := s.tailNow(code, tail, pos)
	if !ok {
		return "", fmt.Errorf("%s has no aircraft %s today", code, tail)
	}
	// An aircraft in the air is ferried from where it lands, when it has
	// turned there.
	if tl.At == to {
		return "", fmt.Errorf("%s is at %s already", tail, to)
	}
	// The refusals of the lever are of the machines: of the flight, for a
	// ferry that is for a flight that has left or that the world has heard
	// cancelled, and of the aircraft, for a ferry that the plan does not
	// fly.
	is := laws.AircraftReady
	if tl.Airborne {
		is = laws.AircraftOnLeg
	}
	if f != nil {
		if at := s.flightState(*f, pos); at != laws.FlightScheduled && at != laws.FlightUncovered {
			return "", laws.FlightDay.Refuse(flightSubject(*f), at, laws.FlightCover, "a ferry is for a flight that is still to leave")
		}
	}
	// The state of each flight from the airport of the ferry, before it:
	// the ferry is for 1 of them.
	wasBefore := map[string]laws.State{}
	for _, g := range s.flying(code) {
		if g.From == to {
			wasBefore[dayplan.Key(g)] = s.flightState(g, pos)
		}
	}
	fe := dayplan.Ferry{Carrier: code, Aircraft: tail, From: tl.At, To: to, Dep: pos + max(inMinutes, dayplan.FerryNotice), Block: s.ferryBlock(tl.At, to)}
	// A ferry does not land at an airport that a night rule closes. It
	// leaves so that it lands when the airport opens: an aircraft that
	// landed at another airport for that rule goes home in the morning.
	fe.Dep += s.opensIn(to, fe.Dep+fe.Block)
	if f != nil {
		fe.Before = dayplan.Key(*f)
	}
	// The ferry is held to the rule of a swap: it is not made when it
	// leaves a leg that had an aircraft with none (dayplan.AddFerryCovered).
	// The refusal is that of the aircraft's machine.
	got, changed, err := s.dayPlan(fe.Carrier).AddFerryCovered(s.Manifest, fe, pos)
	if err != nil {
		return "", fmt.Errorf("the ferry does not fly: %w", err)
	}
	crew := "the crew that is with it"
	if got.Reserve {
		crew = "a reserve crew"
	}
	if got.Failed != "" {
		// No crew is with the aircraft and none is on call where it is:
		// pilots from a crew base ride a flight to it. The refusal has the
		// need of the first try, and what the rides gave: that no flight
		// goes there from a crew base, or why the pilots of the last ride
		// that was tried do not fly the ferry.
		why, got0 := got.Failed, got.Failed
		list := s.rides(code, s.flies(code, tail), tl.At, "", pos)
		if len(list) == 0 {
			why += fmt.Sprintf(". No flight of %s goes from a crew base to %s that a crew can still report for", code, tl.At)
		}
		for _, r := range list[:min(dayplan.RideTries, len(list))] {
			on := r.on
			fe.Base, fe.Ride = r.base, &on
			if got, changed, err = s.dayPlan(fe.Carrier).AddFerryCovered(s.Manifest, fe, pos); err != nil {
				return "", fmt.Errorf("the ferry does not fly: %w", err)
			}
			if got.Failed == "" {
				crew = fmt.Sprintf("reserve pilots from %s, who ride %s", r.base, flightName(r.on))
				break
			}
			if got.Failed != got0 {
				why = fmt.Sprintf("%s. With a ride on %s from %s: %s", got0, flightName(r.on), r.base, got.Failed)
			}
		}
		if got.Failed != "" {
			return "", fmt.Errorf("the ferry does not fly: %w", laws.Airframe.Refuse(tail, is, laws.AircraftTake, why))
		}
	}
	from := laws.AircraftReady
	if _, ok := laws.Airframe.Move(is, laws.AircraftTake); ok {
		from = is
	}
	if made, err := laws.Airframe.Make(tail, from, laws.AircraftTake, fmt.Sprintf("the ferry %s%s %s-%s with %s: off %s, in %s", code, got.Number, got.From, got.To, crew, hhmm(got.Out), hhmm(got.In))); err == nil {
		airline.Made(ctx, made)
	}
	for _, g := range s.flying(code) {
		if dayplan.Key(g) != got.Before {
			continue
		}
		if was, ok := wasBefore[got.Before]; ok {
			s.flightMoved(ctx, g, was, "it has "+tail+", which the ferry "+code+got.Number+" brings to "+got.To+" at "+hhmm(got.In), laws.FlightCover)
		}
	}
	return fmt.Sprintf("%s flies %s-%s empty as %s%s with %s: off %s, in %s. %s", tail, got.From, got.To, code, got.Number, crew, hhmm(got.Out), hhmm(got.In), s.tell(changed)), nil
}

// ride is a flight that a reserve crew can take from a crew base to a
// station.
type ride struct {
	base string
	on   world.Flight
	in   int
}

// flies is the carrier that flies an aircraft of a carrier: the carrier
// itself, or the regional carrier that flies the aircraft for it.
func (s *Sim) flies(code, tail string) string {
	for _, g := range s.timetable(code) {
		if g.Tail == tail {
			return g.FlownBy()
		}
	}
	return code
}

// crewBases is the crew bases of the carrier that flies for a carrier:
// the roster's, or the hub in a world with no roster.
func (s *Sim) crewBases(code, flown string) []string {
	if s.Workforce != nil {
		if r := s.Workforce.Roster(flown); r != nil {
			return r.Bases
		}
	}
	if c, ok := s.operators[flown]; ok {
		return []string{c.Hub}
	}
	if c, ok := s.carriers[flown]; ok {
		return []string{c.Hub}
	}
	return []string{s.carriers[code].Hub}
}

// rides are the carrier's flights to a station that a reserve can still
// report for, the first to land first. They leave from the crew bases of
// the carrier that flies the aircraft, flown: a regional carrier's crews
// ride the flights of the carrier that they fly for.
func (s *Sim) rides(code, flown, station, only string, pos int) []ride {
	bases := s.crewBases(code, flown)
	isBase := map[string]bool{}
	for _, b := range bases {
		if b != station && (only == "" || b == only) {
			isBase[b] = true
		}
	}
	var out []ride
	for _, g := range s.flying(code) {
		if !isBase[g.From] || g.To != station {
			continue
		}
		fate := s.fateOf(g)
		// The reserve reports an hour before the flight that it rides.
		if fate.Cancelled || g.DepMin+fate.DepDelay < pos+int(dayplan.ReportLead/time.Minute) {
			continue
		}
		out = append(out, ride{base: g.From, on: g, in: g.ArrMin + fate.ArrDelay})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].in != out[j].in {
			return out[i].in < out[j].in
		}
		return dayplan.Key(out[i].on) < dayplan.Key(out[j].on)
	})
	return out
}

// scheduleRides is the flights of a carrier from a crew base to a station
// that a reserve crew can still report for at a minute, the first to land
// first, for the plan of the day. The crew bases are those of the carrier
// that flies the aircraft, flown. The desk that mends a line and the desk
// that solves the day have these rides: the 2 ask here.
//
// The plan asks for rides with its lock held, so this answer is from the
// schedule alone: the plan itself passes over a ride that is cancelled,
// and counts a ride's delay. An answer that read the day's fates waited
// for the plan's lock, which its caller held, and the world stopped. The
// answer is each such flight, and the plan tries the first 3 that fly
// (dayplan.RideTries). Until 1 January 2027 the answer was the first 3 of
// the schedule, and the plan found no ride when those 3 were cancelled.
func (s *Sim) scheduleRides(code, flown, station string, pos int) []dayplan.Ride {
	isBase := map[string]bool{}
	for _, b := range s.crewBases(code, flown) {
		isBase[b] = true
	}
	var out []dayplan.Ride
	for _, g := range s.flying(code) {
		if isBase[g.From] && g.From != station && g.To == station && g.DepMin >= pos+int(dayplan.ReportLead/time.Minute) {
			out = append(out, dayplan.Ride{Base: g.From, On: g})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].On.ArrMin != out[j].On.ArrMin {
			return out[i].On.ArrMin < out[j].On.ArrMin
		}
		return dayplan.Key(out[i].On) < dayplan.Key(out[j].On)
	})
	return out
}

// positionCrew is the position lever for a desk, which hears no moves.
func (s *Sim) positionCrew(f world.Flight, base string) (string, error) {
	return s.positionCrewFor(context.Background(), f, base)
}

// positionCrewFor is the position lever: a reserve crew from a crew base
// rides a flight to the station of a leg that has no crew. It tells the
// command the move of the crew, which is called out, and the move of the
// flight, which has a crew.
func (s *Sim) positionCrewFor(ctx context.Context, f world.Flight, base string) (string, error) {
	pos := s.minuteOf(f.Carrier)
	was := s.flightState(f, pos)
	fate := s.fateOf(f)
	// A refusal is that of a machine. The flight's: a flight that is not
	// uncovered has no such move, a flight that is uncovered for another
	// cause than its crew does not meet the condition, and a cancellation
	// that the world has heard is final. The crew member's: no reserve of
	// a base can be at the aircraft in time, or none can fly the rest of
	// the duty. Until 1 January 2027 each was an error in plain words.
	if _, no := s.askFlight(f, laws.FlightCover); no != nil {
		return "", no
	}
	if !fate.ForCrew() {
		return "", laws.FlightDay.Refuse(flightSubject(f), was, laws.FlightCover, "it is not uncovered for its crew, and a reserve crew does not cover it: "+fate.Reason)
	}
	if s.heard(f) {
		return "", laws.FlightDay.Refuse(flightSubject(f), laws.FlightCancelled, laws.FlightCover, "the world has heard the cancellation, and it is final")
	}
	reserve := func(base string) string {
		if base == "" {
			return "a reserve crew of a base of " + f.FlownBy() + " for " + flightSubject(f)
		}
		return "a reserve crew of " + base + " for " + flightSubject(f)
	}
	list := s.rides(f.Carrier, f.FlownBy(), f.From, strings.ToUpper(base), pos)
	if len(list) == 0 {
		// The words say which of 2 things is so: the carrier flies no leg
		// from a crew base to the airport, or each such leg of the day is
		// cancelled or leaves too soon. Until 1 January 2027 the answer to
		// the 2 was "no flight goes from a crew base to the airport in
		// time", also where the carrier had no such flight at any time.
		bases, legs := s.crewBases(f.Carrier, f.FlownBy()), 0
		for _, g := range s.flying(f.Carrier) {
			for _, b := range bases {
				if g.From == b && g.To == f.From && b != f.From && (base == "" || b == strings.ToUpper(base)) {
					legs++
				}
			}
		}
		why := fmt.Sprintf("%s flies no leg from a crew base (%s) to %s, and a reserve crew rides a flight of the carrier", f.Carrier, strings.Join(bases, ", "), f.From)
		if legs > 0 {
			why = fmt.Sprintf("each of the %d legs of %s from a crew base to %s is cancelled or leaves before %s: a reserve crew reports %d minutes before its ride",
				legs, f.Carrier, f.From, hhmm(pos+int(dayplan.ReportLead/time.Minute)), int(dayplan.ReportLead/time.Minute))
		}
		return "", laws.CrewDay.Refuse(reserve(strings.ToUpper(base)), laws.CrewReserve, laws.CrewCall, why)
	}
	why, from := "", ""
	for _, r := range list[:min(3, len(list))] {
		got, changed := s.flightPlan(f).Position(s.Manifest, f, r.base, r.on, pos)
		if got.Used {
			now := s.fateOf(f)
			// The flight itself is said once, and then the legs after it.
			var after []world.Flight
			for _, g := range changed {
				if dayplan.Key(g) != dayplan.Key(f) {
					after = append(after, g)
				}
			}
			res := fmt.Sprintf("a reserve crew from %s rides %s, in at %s. %s leaves %s (+%d)", r.base, flightName(r.on), hhmm(got.Arrives),
				flightName(f), hhmm(f.DepMin+now.DepDelay), now.DepDelay)
			if len(after) > 0 {
				res += ". " + s.tell(after)
			}
			what := fmt.Sprintf("it rides %s from %s, and is at %s at %s", flightName(r.on), r.base, f.From, hhmm(got.Arrives))
			airline.Made(ctx, laws.Made{Class: laws.ClassCrew, Subject: "a reserve crew of " + r.base + " for " + flightSubject(f), Was: laws.CrewReserve, On: laws.CrewCall, Is: laws.CrewDuty, What: what})
			s.flightMoved(ctx, f, was, fmt.Sprintf("it has a reserve crew from %s and leaves at %s (+%d)", r.base, hhmm(f.DepMin+now.DepDelay), now.DepDelay), laws.FlightCover)
			return res, nil
		}
		why, from = got.Failed, r.base
	}
	return "", laws.CrewDay.Refuse(reserve(from), laws.CrewReserve, laws.CrewCall, why)
}

// actRecovery is the levers swap, ferry and position. done says the kind
// was one of them.
func (w seatWorld) actRecovery(ctx context.Context, code string, a airline.Action) (result string, done bool, err error) {
	s := w.s
	if a.Kind != "swap" && a.Kind != "ferry" && a.Kind != "position" {
		return "", false, nil
	}
	if !s.planned() {
		return "", true, fmt.Errorf("the day has no plan")
	}
	// A lever names an aircraft by its tail, or by a flight that it is to
	// fly.
	aircraft := func(tail, flight, board string) (string, *world.Flight, error) {
		if tail = strings.ToUpper(strings.TrimSpace(tail)); tail != "" {
			return tail, nil, nil
		}
		f, err := w.flightToday(code, flight, board)
		if err != nil {
			return "", nil, err
		}
		return s.flightPlan(f).Aircraft(f), &f, nil
	}
	switch a.Kind {
	case "swap":
		one, _, err := aircraft(a.Tail, a.Flight, a.Board)
		if err != nil {
			return "", true, err
		}
		// The other aircraft: a tail, or a flight when the carrier has one
		// of that number.
		two := strings.ToUpper(strings.TrimSpace(a.With))
		if _, ok := w.findFlight(code, a.With, a.WithBoard); ok {
			g, err := w.flightToday(code, a.With, a.WithBoard)
			if err != nil {
				return "", true, err
			}
			two = s.flightPlan(g).Aircraft(g)
		}
		if two == "" {
			return "", true, fmt.Errorf("a swap needs the other aircraft: with, a tail or a flight")
		}
		res, err := s.swapTailsFor(ctx, code, one, two)
		return res, true, err
	case "ferry":
		tail, f, err := aircraft(a.Tail, a.Flight, a.Board)
		if err != nil {
			return "", true, err
		}
		to := strings.ToUpper(a.To)
		if f != nil {
			to = f.From
		}
		if to == "" {
			return "", true, fmt.Errorf("a ferry needs the flight that it is for, or a tail and the airport to")
		}
		res, err := s.ferryTailFor(ctx, code, tail, to, f, a.Minutes)
		return res, true, err
	}
	f, err := w.flightToday(code, a.Flight, a.Board)
	if err != nil {
		return "", true, err
	}
	res, err := s.positionCrewFor(ctx, f, a.From)
	return res, true, err
}

// spare is an aircraft that could take a leg in a swap: one of the leg's
// type that is at the leg's airport, or lands there in time to turn.
type spare struct {
	tail string
	note string
	idle bool
	next int
}

// spares are the aircraft that a swap could give a leg, the ones with no
// more legs today first, then the one whose next leg leaves last.
func (s *Sim) spares(f world.Flight, pos int) []spare {
	mine := s.flightPlan(f).Aircraft(f)
	var typ string
	fleet := s.dayPlan(f.Carrier).Fleet(s.Manifest, f.Carrier, pos)
	for _, t := range fleet {
		if t.Tail == mine {
			typ = t.Type
		}
	}
	var out []spare
	for _, t := range fleet {
		if t.Tail == mine || t.Type != typ || t.At != f.From {
			continue
		}
		if t.Airborne && t.Since+dayplan.MinTurnMin > f.DepMin {
			continue
		}
		sp := spare{tail: t.Tail, idle: len(t.Next) == 0, note: "at " + t.At + ", no more legs today"}
		if t.Airborne {
			sp.note = "lands at " + t.At + " at " + hhmm(t.Since)
		}
		if !sp.idle {
			sp.next = t.Next[0].DepMin
			if t.Next[0].From != f.From {
				// It is here by accident of the day and its own next leg
				// leaves from another airport: not a spare.
				continue
			}
			sp.note = fmt.Sprintf("at %s, its next leg %s leaves at %s", t.At, flightName(t.Next[0]), hhmm(sp.next))
		}
		out = append(out, sp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].idle != out[j].idle {
			return out[i].idle
		}
		if out[i].next != out[j].next {
			return out[i].next > out[j].next
		}
		return out[i].tail < out[j].tail
	})
	return out
}

// askAircraft asks the operations seat what to do about legs that have no
// aircraft: the first of them is f. The default is to let them be
// cancelled, which is what the plan has. While the question is open the
// cancellations are not announced.
func (s *Sim) askAircraft(ctx context.Context, f world.Flight) {
	if s.Airline == nil || !s.planned() {
		return
	}
	key := dayplan.Key(f)
	if s.fateOf(f).ForLimit() {
		// The aircraft is at the station, and a limit of a defect stops the
		// leg: the maintenance desk decides (defects.go).
		s.askLimit(ctx, f)
		return
	}
	if _, asked := s.askedAircraft.LoadOrStore(key, true); asked {
		return
	}
	fate := s.fateOf(f)
	if !fate.NoAircraft() || s.heard(f) {
		return
	}
	pos := s.minuteOf(f.Carrier)
	tail := s.flightPlan(f).Aircraft(f)
	tl, _ := s.tailNow(f.Carrier, tail, pos)
	held := []string{key}
	var names []string
	for _, g := range tl.Stranded {
		held = append(held, dayplan.Key(g))
		names = append(names, flightName(g)+" "+hhmm(g.DepMin))
	}
	for _, k := range held {
		s.deciding.Store(k, true)
	}
	// When the day's recovery is decided, an aircraft that it leaves with
	// no more legs can go to where it begins the next day.
	defer s.sendHome(ctx, f.Carrier)
	defer func() {
		for _, k := range held {
			s.deciding.Delete(k)
		}
	}()
	if len(names) == 0 {
		names = []string{flightName(f) + " " + hhmm(f.DepMin)}
	}
	block := s.ferryBlock(tl.At, f.From)
	opts := []airline.Option{{Key: "recover", Label: "let the desk recover the line"}, {Key: "cancel", Label: "cancel them"}}
	detail := fmt.Sprintf("%s is at %s. These legs have no aircraft: %s. Recover: the desk tries a ferry, a swap with an aircraft at the station, and a swap with a ferry. It positions a reserve crew for a leg that has an aircraft and no crew, and keeps the way that leaves the fewest passengers on cancelled flights. It cancels the legs when no way helps.", tail, tl.At, strings.Join(names, ", "))
	if tl.At != "" && tl.At != f.From {
		// The label has the time in the air and not the time of arrival:
		// the ferry leaves when its crew is at the aircraft, and the plan
		// works that out when the ferry is asked for.
		opts = append(opts, airline.Option{Key: "ferry", Label: fmt.Sprintf("ferry %s %s-%s, %d minutes in the air", tail, tl.At, f.From, block), Cost: s.ferryCost(f.Carrier, tail, tl.At, f.From, block)})
		detail += fmt.Sprintf(" Ferry: %s flies empty to %s with the crew that is with it, when that crew is at the aircraft, and %s waits for it. Reserve pilots from a crew base fly it when no crew is with it: they ride a flight of the carrier to it when it is at no crew base.", tail, f.From, flightName(f))
	}
	// The list is read 1 time. It was read 2 times, for its length and for
	// its entries, and a plan that changed between the 2 gave a length that
	// was not the list's: the world stopped.
	free := s.spares(f, pos)
	for _, sp := range free[:min(2, len(free))] {
		opts = append(opts, airline.Option{Key: "swap " + sp.tail, Label: fmt.Sprintf("swap with %s (%s)", sp.tail, sp.note)})
		detail += fmt.Sprintf(" Swap with %s: it takes these legs and %s takes its legs. The crews stay with their legs.", sp.tail, tail)
	}
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: f.Carrier, Department: "ops", Flight: f.Carrier + f.Number, Board: f.From,
		Title:  fmt.Sprintf("%s has no aircraft: %s is at %s", flightName(f), tail, tl.At),
		Detail: detail, Options: opts, Default: "recover"})
	var res string
	var err error
	switch {
	case choice == "recover":
		res = s.deskRecovers(f)
	case choice == "ferry":
		res, err = s.ferryTail(f.Carrier, tail, f.From, &f, 0)
	case strings.HasPrefix(choice, "swap "):
		res, err = s.swapTails(f.Carrier, tail, strings.TrimPrefix(choice, "swap "))
	default:
		return
	}
	if err != nil {
		res = "not done: " + err.Error()
	}
	s.Airline.Emit(f.Carrier, "action", res, nil)
}

// deskRecovers is what the operations desk does about a leg with no
// aircraft when nobody answers for it: the plan tries the ways that a
// seat has and keeps the best (dayplan.Recover). It says what was done.
// No ferry flies to or from an airport that is closed, and a leg at a
// closed airport is left alone.
func (s *Sim) deskRecovers(f world.Flight) string {
	if s.isClosed(f.From, f.To) {
		return fmt.Sprintf("the desk leaves %s: its airport is closed", flightName(f))
	}
	pos := s.minuteOf(f.Carrier)
	var tails []string
	for _, sp := range s.spares(f, pos) {
		if len(tails) < 4 {
			tails = append(tails, sp.tail)
		}
	}
	// The desk weighs the passengers where the world counts them. The
	// count is the carrier's inventory and the ledger: it does not read
	// the plan, which asks for it with its lock held.
	var booked func(world.Flight) int
	if s.Ledger != nil {
		booked = func(g world.Flight) int {
			n, _ := seatWorld{s}.booked(g)
			return n
		}
	}
	rec, changed := s.flightPlan(f).Recover(s.Manifest, f, pos, dayplan.RecoverOptions{
		Passengers: booked,
		Spares:     tails,
		Block: func(from, to string) int {
			if s.closedAt(from) || s.closedAt(to) {
				return 0
			}
			// The desk's ferry leaves 45 minutes from the present. The desk
			// flies none that would land while a night rule closes the
			// airport: the leg stays cancelled, and the aircraft goes home
			// when the airport opens (sendHome).
			block := s.ferryBlock(from, to)
			if s.opensIn(to, pos+dayplan.FerryNotice+block) > 0 {
				return 0
			}
			return block
		},
		Rides: func(station string) []dayplan.Ride { return s.scheduleRides(f.Carrier, f.FlownBy(), station, pos) },
	})
	if len(rec.Steps) == 0 {
		said := fmt.Sprintf("the desk found no way to give %s an aircraft: the legs stay cancelled", flightName(f))
		if rec.NoFerry != "" {
			// The aircraft stays where it is, and the desk says why in the
			// words of the machine that refused.
			said += ". " + rec.NoFerry
		}
		return said
	}
	with := ""
	if booked != nil {
		with = fmt.Sprintf(", with %d passengers where %d were", rec.Left, rec.WasLeft)
	}
	return fmt.Sprintf("the desk recovered the line of %s: %s. %d flights cancelled where %d were%s. %s", flightName(f), strings.Join(rec.Steps, ", "), rec.Cancelled, rec.WasCancelled, with, s.tell(changed))
}

// positionForTomorrow is the desk's care for the morning. The day leaves
// some aircraft where their lines do not begin: a leg was cancelled, and
// the aircraft flew no leg after it. Each has no aircraft for the first
// legs of its line on the next day. An aircraft that has no more legs to
// fly today, and whose legs with no aircraft the desk has been asked
// about, is flown empty to where that line begins. The seat that holds
// operations decides; the desk of a carrier that nobody runs sends it.
//
// The desk does this in the day, when the crew of the cancelled leg is
// with the aircraft and the reserves are on call. A world that left it to
// the night lost more flights each day: of 103,688 flights it cancelled
// 426 on the first day and 1,346 on the fourteenth.
//
// Each hour the desk looks at the checks first (maintenance.go): an
// aircraft that is due takes the legs of another, and the day then leaves
// the 2 at other airports.
func (s *Sim) positionForTomorrow(ctx context.Context, code string) {
	s.routeToChecks(ctx, code)
	s.sendHome(ctx, code)
}

// desksOfTheHour starts the pass of the hour: positionForTomorrow for
// each carrier, in the order of the carriers' codes, beside the day's
// loop. The carriers are worked one after another. The loop once started
// a goroutine for each carrier each hour, and on the compiled sky 518 of
// them asked for the plan's lock together while the loop asked for it for
// each flight. A pass that is at work when the next hour comes goes over
// the carriers once more when it ends, and no second pass starts. It
// reports whether it started the goroutine of the passes.
func (s *Sim) desksOfTheHour(ctx context.Context) bool {
	s.hourAsked.Store(true)
	if !s.hourAtWork.CompareAndSwap(false, true) {
		return false
	}
	go func() {
		for {
			s.hourAsked.Store(false)
			s.passOfTheHour(ctx)
			s.hourAtWork.Store(false)
			// An hour that came while the pass was at work has its pass
			// now, unless the loop has started the passes again.
			if !s.hourAsked.Load() || !s.hourAtWork.CompareAndSwap(false, true) {
				return
			}
		}
	}()
	return true
}

// passOfTheHour is 1 pass of the hour over the carriers.
func (s *Sim) passOfTheHour(ctx context.Context) {
	s.hourPasses.Add(1)
	codes := make([]string, 0, len(s.Tenants))
	for code := range s.Tenants {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		if ctx.Err() != nil {
			return
		}
		s.positionForTomorrow(ctx, code)
	}
}

// sendHome is the part of positionForTomorrow for the aircraft that the
// day leaves out of place. The desk comes here also when a seat has
// decided about a leg with no aircraft, and it does not look at the
// checks then: a seat that answered 1 question is not asked about each
// aircraft that is due.
func (s *Sim) sendHome(ctx context.Context, code string) {
	if !s.planned() || s.Airline == nil || s.External(code) {
		return
	}
	strays := s.dayPlan(code).Strays(s.Manifest, code)
	if len(strays) == 0 {
		return
	}
	pos := s.minuteOf(code)
	fleet := map[string]dayplan.Tail{}
	for _, tl := range s.dayPlan(code).Fleet(s.Manifest, code, pos) {
		fleet[tl.Tail] = tl
	}
	for _, st := range strays {
		tl, ok := fleet[st.Tail]
		if !ok || tl.Airborne || len(tl.Next) > 0 || tl.At != st.At || s.isClosed(st.At, st.Begins) {
			continue
		}
		// The day's own recovery comes first: the desk is asked about the
		// first leg that the aircraft cannot reach 150 minutes before it.
		if len(tl.Stranded) > 0 {
			k := dayplan.Key(tl.Stranded[0])
			_, asked := s.askedAircraft.Load(k)
			_, open := s.deciding.Load(k)
			if !asked || open {
				continue
			}
		}
		if _, done := s.askedTomorrow.LoadOrStore(code+"/"+st.Tail, true); done {
			continue
		}
		done := s.deskAtWork(code)
		go func(st dayplan.Stray) {
			defer done()
			// The question is open until it is answered: a world that
			// stops meanwhile does not keep it as asked (daystate.go).
			s.deciding.Store(tomorrowKey(code+"/"+st.Tail), true)
			defer s.deciding.Delete(tomorrowKey(code + "/" + st.Tail))
			s.askTomorrow(ctx, code, st)
		}(st)
	}
}

// askTomorrow asks about one aircraft that the day leaves out of place,
// and ferries it when the answer is to ferry.
func (s *Sim) askTomorrow(ctx context.Context, code string, st dayplan.Stray) {
	block := s.ferryBlock(st.At, st.Begins)
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: code, Department: "ops",
		Title: fmt.Sprintf("%s ends the day at %s, and its line begins at %s", st.Tail, st.At, st.Begins),
		Detail: fmt.Sprintf("%s has no more legs today. The line of %s begins at %s tomorrow, and its first legs have no aircraft unless one is there. Ferry: %s flies empty to %s now, %d minutes in the air, with the crew that is with it or with reserve pilots. Leave: it stays at %s, and the first legs of the line tomorrow are for the desk to recover.",
			st.Tail, st.Line, st.Begins, st.Tail, st.Begins, block, st.At),
		Options: []airline.Option{
			{Key: "ferry", Label: fmt.Sprintf("ferry %s %s-%s, %d minutes in the air", st.Tail, st.At, st.Begins, block), Cost: s.ferryCost(code, st.Tail, st.At, st.Begins, block)},
			{Key: "leave", Label: "leave it at " + st.At},
		}, Default: "ferry"})
	if choice != "ferry" {
		return
	}
	res, err := s.ferryTail(code, st.Tail, st.Begins, nil, 0)
	if err != nil {
		// The desk of a carrier that nobody runs tries again each hour: a
		// reserve comes on call, or a flight that pilots can ride comes
		// into reach. It says once that the aircraft stays.
		if !s.Airline.Manual(code, "ops") {
			s.askedTomorrow.Delete(code + "/" + st.Tail)
		}
		if _, said := s.saidStays.LoadOrStore(code+"/"+st.Tail, true); !said {
			s.Airline.Emit(code, "action", fmt.Sprintf("%s stays at %s, and its line begins at %s tomorrow: %s", st.Tail, st.At, st.Begins, tapeWords(err)), nil)
		}
		return
	}
	s.Airline.Emit(code, "action", fmt.Sprintf("%s goes to %s, where its line begins tomorrow. %s", st.Tail, st.Begins, res), nil)
}

// recoverOvernight is the operations desks' night. The day before left
// some aircraft where their lines do not begin. The desk of a carrier that
// decides by itself brings each to its line before the morning, in the
// order of the legs' departures: it has the night for a ferry that a desk
// asked 150 minutes before the leg does not have. A seat that holds
// operations is asked leg by leg, as in the day.
func (s *Sim) recoverOvernight() { s.recoverOvernightOf(nil) }

// recoverOvernightOf is recoverOvernight for some carriers, when their
// operating day begins: only has them, and nil is each carrier.
func (s *Sim) recoverOvernightOf(only map[string]bool) {
	if !s.planned() || s.Airline == nil {
		return
	}
	starts := s.utcPlan().Starts()
	if len(starts) == 0 {
		return
	}
	var first []world.Flight
	for code := range s.timetables() {
		if s.External(code) || s.Airline.Manual(code, "ops") || (only != nil && !only[code]) {
			continue
		}
		for _, tl := range s.dayPlan(code).Fleet(s.Manifest, code, s.minuteOf(code)) {
			if _, out := starts[code+"/"+tl.Tail]; out && len(tl.Stranded) > 0 {
				first = append(first, tl.Stranded[0])
			}
		}
	}
	sort.Slice(first, func(i, j int) bool {
		if first[i].DepMin != first[j].DepMin {
			return first[i].DepMin < first[j].DepMin
		}
		return dayplan.Key(first[i]) < dayplan.Key(first[j])
	})
	for _, f := range first {
		if s.fateOf(f).NoAircraft() {
			s.Airline.Emit(f.Carrier, "action", s.deskRecovers(f), nil)
		}
	}
}

// askStranded asks about each aircraft that a change left legs without.
func (s *Sim) askStranded(ctx context.Context, changed []world.Flight) {
	first := map[string]world.Flight{}
	for _, g := range changed {
		if !s.fateOf(g).NoAircraft() {
			continue
		}
		a := g.Carrier + "/" + s.flightPlan(g).Aircraft(g)
		if cur, ok := first[a]; !ok || g.DepMin < cur.DepMin {
			first[a] = g
		}
	}
	for _, g := range first {
		done := s.deskAtWork(g.Carrier)
		go func(g world.Flight) {
			defer done()
			s.askAircraft(ctx, g)
		}(g)
	}
}

// lastCall is the day's last word on its cancellations. The desks decide
// beside the loop, and a desk that is still at work when the loop flies
// the day's last minutes can cancel a flight that the loop has passed.
// The day does not close with a flight that the plan holds cancelled and
// that nobody was told of: the loop waits a moment for the desks, and
// then announces each such flight. A question that a seat still has open
// is left to its answer.
func (s *Sim) lastCall(ctx context.Context, day time.Time) { s.lastCallOf(ctx, day, nil) }

// lastCallWait is the longest time that the last call waits for the desks.
const lastCallWait = 3 * time.Second

// deskAtWork counts a desk of a carrier that starts work beside the loop,
// a ground story or a decision, and gives the function that counts it out.
func (s *Sim) deskAtWork(code string) (done func()) {
	of := s.desksOf(code)
	s.desksBusy.Add(1)
	of.Add(1)
	return func() {
		of.Add(-1)
		s.desksBusy.Add(-1)
	}
}

// desksOf is the count of the desks of a carrier that are at work.
func (s *Sim) desksOf(code string) *atomic.Int64 {
	if n, ok := s.desksBusyOf.Load(code); ok {
		return n.(*atomic.Int64)
	}
	n, _ := s.desksBusyOf.LoadOrStore(code, new(atomic.Int64))
	return n.(*atomic.Int64)
}

// desksAtWork says that a desk is at work: a desk of a carrier of only, or
// of any carrier when only is nil.
func (s *Sim) desksAtWork(only map[string]bool) bool {
	if only == nil {
		return s.desksBusy.Load() > 0
	}
	for code := range only {
		if s.desksOf(code).Load() > 0 {
			return true
		}
	}
	return false
}

// awaitDesks waits until no desk of the carriers of only is at work, and
// for limit at the most. A desk cancels the flights of its own carrier, so
// the day of a carrier waits for the desks of that carrier. Before, the
// turn of 1 carrier's day waited for each desk of the world: in a world of
// 24 carriers some desk is at work at each hour, and each turn held the
// clock of each carrier for the 3 seconds of the limit.
func (s *Sim) awaitDesks(only map[string]bool, limit time.Duration) {
	for wait := time.Now().Add(limit); s.desksAtWork(only) && time.Now().Before(wait); {
		time.Sleep(10 * time.Millisecond)
	}
}

// lastCallOf is lastCall for some carriers: only has them, and nil is each
// carrier.
func (s *Sim) lastCallOf(ctx context.Context, day time.Time, only map[string]bool) {
	if !s.planned() {
		return
	}
	s.awaitDesks(only, lastCallWait)
	for code, t := range s.Tenants {
		if t == nil || s.External(code) || (only != nil && !only[code]) {
			continue
		}
		day := s.dayDate(code, day)
		for _, f := range s.flying(code) {
			key := dayplan.Key(f)
			fate := s.fateOf(f)
			if !fate.Cancelled || fate.Left {
				continue
			}
			if _, asking := s.deciding.Load(key); asking {
				continue
			}
			if _, told := s.announced.Load(key); !told {
				s.announceCancellation(ctx, t, f, day, fate.Reason)
			}
		}
	}
}

// ferryFlight is a ferry as a flight, for what it costs and what it says.
func (s *Sim) ferryFlight(fe dayplan.Ferry) world.Flight {
	f := world.Flight{Carrier: fe.Carrier, Number: fe.Number, From: fe.From, To: fe.To, DepMin: fe.Out, ArrMin: fe.In, BlockMin: fe.In - fe.Out, Tail: fe.Aircraft}
	for _, g := range s.timetable(fe.Carrier) {
		if g.Tail == fe.Aircraft {
			f.Equipment, f.Seats = g.Equipment, g.Seats
			break
		}
	}
	if a, ok := s.airports[fe.From]; ok {
		if b, ok := s.airports[fe.To]; ok {
			f.KM = int(kmBetween(a.Lat, a.Lon, b.Lat, b.Lon))
		}
	}
	return f
}

// ferryCost is what a ferry costs, in cents: the fuel, the maintenance,
// the airports and the airspace of a flight with nobody on it.
func (s *Sim) ferryCost(code, tail, from, to string, block int) int64 {
	if s.econ == nil {
		return int64(block) * (costPerBlockMinBase + costPerBlockMinCrew)
	}
	fc := s.econ.flightCost(s.ferryFlight(dayplan.Ferry{Carrier: code, Aircraft: tail, From: from, To: to, Out: 0, In: block}), 0)
	return fc.total()
}

// flyFerries sends what the day's ferries owe the minutes from prev to
// cur: a movement message when one leaves, and one when it lands. A ferry
// carries nobody: it has no name list, no check-in and no load.
func (s *Sim) flyFerries(ctx context.Context, t *host.Tenant, code string, day time.Time, prev, cur int) {
	for _, fe := range s.dayPlan(code).Ferries(code) {
		if fe.Failed != "" || fe.Out <= 0 {
			continue
		}
		var m *mvt.Message
		switch {
		case fe.Out > prev && fe.Out <= cur:
			m = ferryMovement(fe, day, true)
		case fe.In > prev && fe.In <= cur:
			m = ferryMovement(fe, day, false)
		default:
			continue
		}
		if err := t.SendOps(ctx, m); err != nil {
			s.log.Debug("ferry movement not sent", "flight", code+fe.Number, "err", err)
		}
	}
}

// ferryMovement is the movement message of a ferry: its departure, with
// the times off the blocks and off the ground, the time it is expected and
// nobody on board, or its arrival, with the times on the ground and on the
// blocks. The form is the one of every movement message that the world
// sends (jetway's pkg/mvt).
func ferryMovement(fe dayplan.Ferry, day time.Time, leaving bool) *mvt.Message {
	at := func(min int) string { return day.Add(time.Duration(min) * time.Minute).Format("1504") }
	m := &mvt.Message{Kind: mvt.KindMVT, Flight: fe.Carrier + fe.Number, Day: fmt.Sprintf("%02d", day.Day()), Registration: fe.Aircraft, SI: "FERRY FLIGHT NO PASSENGERS"}
	if leaving {
		m.Station = fe.From
		m.AD = &mvt.TimePair{First: at(fe.Out), Second: at(fe.Out + 12)}
		m.EA = &mvt.ETA{Time: at(fe.In), Airport: fe.To}
		m.Pax = []int{0}
		return m
	}
	m.Station = fe.To
	m.AA = &mvt.TimePair{First: at(fe.In - 8), Second: at(fe.In)}
	m.FLD = fmt.Sprintf("%02d", day.Day())
	return m
}

// tailSignal is one aircraft on the operations centre's list: where it
// is, and the legs that it cannot reach.
type tailSignal struct {
	Tail string `json:"tail"`
	Type string `json:"type"`
	// Cabins is the seats of each cabin from the front, as C12Y138.
	Cabins   string   `json:"cabins,omitempty"`
	At       string   `json:"at"`
	Since    string   `json:"since,omitempty"`
	Airborne bool     `json:"airborne,omitempty"`
	Next     []string `json:"next,omitempty"`
	Stranded []string `json:"stranded,omitempty"`
	// Free says it has no more legs today: a swap can give it another
	// aircraft's.
	Free bool `json:"free,omitempty"`
	// The check. DaysSince is the days that it has flown since its last
	// check, and DaysLeft the days after this one that it can fly with no
	// check: with 0 it must have its check in the night to come. Checked
	// is the station where this day gave it its check, and CheckTonight
	// the station where the day as planned gives it one in the night to
	// come. Overdue says it is over its limit and does not fly.
	DaysSince    int    `json:"days_since_check"`
	DaysLeft     int    `json:"days_left"`
	Checked      string `json:"checked,omitempty"`
	CheckTonight string `json:"check_tonight,omitempty"`
	Overdue      bool   `json:"overdue,omitempty"`
}

// aircraftView is a carrier's aircraft for the page and the agents.
type aircraftView struct {
	Carrier string `json:"carrier"`
	Clock   string `json:"clock"`
	// OutOfPlace are the aircraft with legs that they cannot reach, and
	// Stranded counts those legs.
	OutOfPlace []tailSignal    `json:"out_of_place"`
	Stranded   int             `json:"stranded"`
	Ferries    []dayplan.Ferry `json:"ferries"`
	// Morning are the aircraft that the day leaves where their lines do
	// not begin: the line has no aircraft for its first legs of the next
	// day unless the aircraft is ferried there.
	Morning []dayplan.Stray `json:"morning"`
	// Checks are the aircraft that must have a check in the next 2 nights
	// and that the day as planned gives none. Stations are the carrier's
	// maintenance stations, CheckDays the days that an aircraft flies
	// between 2 checks and CheckHours the hours that a check takes.
	Checks     []checkSignal `json:"checks"`
	Stations   []string      `json:"stations"`
	CheckDays  int           `json:"check_days"`
	CheckHours int           `json:"check_hours"`
	Fleet      []tailSignal  `json:"fleet,omitempty"`
	// Spares is the aircraft that the schedule keeps out of the lines: the
	// spares at the hub and the aircraft in a heavy check (spares.go).
	// SparesFree counts those that the desk can give to a flight today,
	// and HeavyChecks those in a heavy check. HeavyDays is the days that a
	// heavy check takes.
	Spares      []spareSignal `json:"spares"`
	SparesFree  int           `json:"spares_free"`
	HeavyChecks int           `json:"heavy_checks"`
	HeavyDays   int           `json:"heavy_days"`
	// Defects is the defects that the aircraft found in service and that
	// the carrier deferred under its equipment list (defects.go).
	Defects defectView `json:"defects"`
}

func (s *Sim) tailSignals(code string, pos int) (all, out []tailSignal, stranded int, due []checkSignal) {
	legs := func(list []world.Flight) []string {
		var names []string
		for _, g := range list {
			names = append(names, flightName(g)+" "+hhmm(g.DepMin))
		}
		return names
	}
	fleet := s.dayPlan(code).Fleet(s.Manifest, code, pos)
	checks, due := s.checkSignals(code, fleet)
	if due == nil {
		due = []checkSignal{}
	}
	for _, t := range fleet {
		sig := tailSignal{Tail: t.Tail, Type: t.Type, Cabins: cabins.Version(s.Manifest.CabinsOf(code, t.Type, 0)), At: t.At, Airborne: t.Airborne, Next: legs(t.Next), Stranded: legs(t.Stranded), Free: len(t.Next) == 0 && len(t.Stranded) == 0}
		if t.Since >= 0 {
			sig.Since = hhmm(t.Since)
		}
		c := checks[t.Tail]
		sig.DaysSince, sig.DaysLeft, sig.Checked, sig.CheckTonight, sig.Overdue = c.Days, c.Left, c.Done, c.Tonight, c.Overdue
		all = append(all, sig)
		if len(t.Stranded) > 0 {
			out = append(out, sig)
			stranded += len(t.Stranded)
		}
	}
	return all, out, stranded, due
}

// Aircraft implements airline.Operations: where each aircraft of a
// carrier is, what it is still to fly, and the legs that it cannot reach.
func (w seatWorld) Aircraft(code string) (any, bool) {
	s := w.s
	if _, ok := s.Tenants[code]; !ok || !s.planned() {
		return nil, false
	}
	pos := s.minuteOf(code)
	v := aircraftView{Carrier: code, Clock: hhmm(pos), Ferries: s.dayPlan(code).Ferries(code), CheckDays: dayplan.CheckDays, CheckHours: dayplan.CheckHours, HeavyDays: world.HeavyDays}
	v.Spares, v.SparesFree, v.HeavyChecks = s.spareSignals(code)
	v.Fleet, v.OutOfPlace, v.Stranded, v.Checks = s.tailSignals(code, pos)
	v.Stations = s.dayPlan(code).Stations(s.Manifest, code)
	v.Defects = s.defectsOf(code, pos)
	if v.Morning = s.dayPlan(code).Strays(s.Manifest, code); v.Morning == nil {
		v.Morning = []dayplan.Stray{}
	}
	if v.Ferries == nil {
		v.Ferries = []dayplan.Ferry{}
	}
	if v.OutOfPlace == nil {
		v.OutOfPlace = []tailSignal{}
	}
	return v, true
}
