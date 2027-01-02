package dayplan

import (
	"fmt"
	"sort"

	"github.com/adamf/wholesky/internal/world"
)

// What the plan has for a reader that holds a carrier's day against the
// laws of a day of flying (internal/laws). The reader is the world
// (internal/sim, laws.go). Nothing here changes the plan.

// LawLeg is 1 leg of a carrier's day as the plan has it.
type LawLeg struct {
	Flight world.Flight
	Fate   Flight
	// Aircraft is the tail that flies the leg: the schedule's, or another
	// after a swap.
	Aircraft string
	// Turn is the least minutes that the aircraft needs on the ground
	// before the leg, as workLeg has it: the minimum of the type, and no
	// more than the schedule or the record gives the leg after the leg
	// before it on its line.
	Turn int
	// Standing is the minutes of the leg's delay that are its own and its
	// slot's, before the chain of the day.
	Standing int
	// GapAfter is the plan's key of the leg before this one on its line,
	// when the schedule does not have this leg leave from where that leg
	// lands: the plan takes the gap for a positioning flight that the
	// schedule does not have.
	GapAfter string
	// Final says the world has heard the cancellation of the leg.
	Final bool
}

// LawLegs is the legs of a carrier that fly on the plan's day, in the
// order of the lines and then of the departures.
func (p *Plan) LawLegs(m *world.Manifest, carrier string) []LawLeg {
	if p == nil {
		return nil
	}
	all, _ := p.lines(m)
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []LawLeg
	lines := append([]string(nil), p.linesOf(all, carrier)...)
	sort.Strings(lines)
	for _, lk := range lines {
		legs := all[lk]
		for i, f := range legs {
			pf := p.Flights[Key(f)]
			if pf == nil || pf.Off {
				continue
			}
			v := LawLeg{Flight: f, Fate: *pf, Aircraft: p.aircraft(f), Final: p.released[Key(f)]}
			v.Standing, _ = p.unqueued(f, pf)
			v.Turn = MinTurnMin
			if p.MinTurn != nil {
				v.Turn = p.MinTurn(f)
			}
			if i > 0 {
				prev := legs[i-1]
				if f.DepMin-prev.ArrMin < v.Turn {
					v.Turn = max(f.DepMin-prev.ArrMin, 0)
				}
				v.Turn = p.recordedTurn(prev, f, v.Turn)
				if prev.To != f.From {
					v.GapAfter = Key(prev)
				}
			}
			out = append(out, v)
		}
	}
	return out
}

// CrewDuty is the duty whose crew flies a ferry: the line on which the
// duty begins and its number on that line. own says the ferry has pilots
// of its own, whom the roster named for the ferry alone: the duty then
// has the ferry's aircraft and the ferry's number (ferryDuty).
func (fe Ferry) CrewDuty() (line string, n int, own bool) {
	return fe.crewLine, fe.crewDuty, fe.own
}

// Flew says the plan has the ferry fly: it has a time and no reason not
// to. Gone says its time of departure is before the minute now.
func (fe Ferry) Flew() bool        { return fe.Failed == "" && fe.Out > 0 }
func (fe Ferry) Gone(now int) bool { return fe.left(now) }

// Heard says the world has heard the cancellation of a flight: the plan
// holds it, and no pass takes it back.
func (p *Plan) Heard(f world.Flight) bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.released[Key(f)]
}

// DutyEnds is where each duty of a carrier's lines left its crew, as the
// plan has the day flown: the airport where the last leg of the duty that
// is not cancelled lands, by the duty's name (DutyRef.ID). A leg that was
// diverted lands at the airport of the diversion, and a ferry that flew is
// a leg of the duty whose crew flew it. A duty with no leg that flies is
// not in the map: its crew is where it began. When a day ends each leg
// that is not cancelled has flown, and the roster has each member's place
// from this (workforce, Roster.left). It is nil for no plan.
func (p *Plan) DutyEnds(m *world.Manifest, carrier string) map[string]string {
	if p == nil {
		return nil
	}
	all, _ := p.lines(m)
	p.mu.RLock()
	defer p.mu.RUnlock()
	out, last := map[string]string{}, map[string]int{}
	set := func(id string, at int, to string) {
		if t, ok := last[id]; !ok || at > t {
			last[id], out[id] = at, to
		}
	}
	for _, lk := range p.linesOf(all, carrier) {
		tail := tailOf(lk)
		for _, f := range all[lk] {
			pf := p.Flights[Key(f)]
			if pf == nil || pf.Off || pf.Cancelled || pf.Duty == 0 {
				continue
			}
			to := f.To
			if pf.Divert != "" {
				to = pf.Divert
			}
			set(fmt.Sprintf("%s/%s/%d", carrier, pf.DutyOn(tail), pf.Duty), f.ArrMin+pf.ArrDelay, to)
		}
		for _, fe := range p.ferries[lk] {
			if !fe.Flew() {
				continue
			}
			switch {
			case fe.own:
				set(p.ferryDuty(fe, p.at(fe.Out), "", 0).ID(), fe.In, fe.To)
			case fe.crewLine != "":
				set(fmt.Sprintf("%s/%d", fe.crewLine, fe.crewDuty), fe.In, fe.To)
			}
		}
	}
	return out
}
