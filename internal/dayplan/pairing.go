package dayplan

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/world"
)

// The crews and the aircraft. An airline plans its aircraft and its crews
// apart. A duty is cut first for each line, as consecutive legs of one
// aircraft (cut, in dayplan.go). The plan then lets 2 crews change
// aircraft with each other at a station where both aircraft are on the
// ground together. This file has that rule. Its numbers and their sources
// are in docs/noc.md.
//
// The rule. Crew X comes in on aircraft A, and A stands. Crew Y comes in
// later on aircraft B, and B leaves before A does. Each crew then takes
// the aircraft of the other: X, which came in first, leaves first on B,
// and Y leaves on A. The crew that came in first does not wait for the
// aircraft that leaves last. Each crew needs CrewConnect minutes from its
// arrival to the departure that it takes. The 2 aircraft are of 1 type and
// of 1 carrier, and 1 carrier flies both. Each of the 2 duties that result
// is within the limits as scheduled, without the extension. A duty changes
// aircraft no more than MaxChanges times.
//
// No crew waits longer for the change. Crew X waits less than it did. Crew
// Y waits from its arrival to the departure of A, and that is less than X
// waited for A, because Y came in after X. The rule therefore needs no
// limit on the time that a crew sits.
//
// The 2 crews keep the legs that they flew before the station. From the
// station, each has the legs that the other was to fly. The count of the
// duties does not change, and neither does the station where a duty
// begins. The roster is sized from these duties (Duties).
//
// A duty keeps the name that it was cut with: the carrier, the aircraft of
// its first leg, and its number on that aircraft's line.
//
// The day. A leg whose crew comes off another aircraft waits for it, takes
// a reserve, or has no crew (workLeg, in lines.go). The plan works a line
// alone, and a crew that changes aircraft joins 2 lines. The line of the
// first aircraft writes the crew as it leaves it (Handoff), and the plan
// works the line of the other aircraft again when that changes (follow).
// A change passes only from a leg to later legs, so the lines come to an
// end with 1 answer.
const (
	// CrewConnect is the least time from the arrival of a crew to the
	// departure that it takes on another aircraft, in minutes. An
	// agreement of the pilots of Virgin Blue has 30 minutes between 2
	// sectors when a pairing is built, and 40 minutes where the aircraft
	// changes (https://www.lawinsider.com/clause/turnarounds/_7). It is
	// the one such number that was read from a public page.
	CrewConnect = 40
	// MaxChanges is the most times that a duty changes aircraft. It is the
	// world's number.
	MaxChanges = 1
	// MaxCrewWait is the longest that the operations desk holds a leg at
	// its gate for a crew that comes off a late flight of another
	// aircraft, in minutes, before it cancels the leg. It is the world's
	// number, and the same as MaxCurfewHold and MaxSlotDelay.
	MaxCrewWait = 180
)

// crewDuty is one duty of a crew: its legs in order, on 1 line or on
// more.
type crewDuty struct {
	// line and n are the duty's name: the line on which it begins, and its
	// number on that line, from 1.
	line string
	n    int
	legs []world.Flight
	// on is the line of each leg, and idx the places of the legs: 0, 1 and
	// so on.
	on   []string
	idx  []int
	long bool
	// stints is the parts of the duty, each on 1 line.
	stints []stint
}

// stint is the legs of a duty that a crew flies on 1 line without a
// change: the legs lo to hi-1 of the duty.
type stint struct {
	line   string
	lo, hi int
}

// stintRef is one stint of a duty.
type stintRef struct {
	d    *crewDuty
	part int
}

// crewing is the duties of a schedule.
type crewing struct {
	// byLine is the stints on each line, in the order of their first legs.
	byLine map[string][]stintRef
	// of is the duty of each leg and the place of the leg in it, by the
	// plan's key.
	of map[string]legRef
	// changes is the count of connections in which a crew changes
	// aircraft, and connections the count of all connections of the
	// duties: 2 consecutive legs of 1 duty.
	changes, connections int
}

// legRef is a leg's duty and its place in the duty's legs.
type legRef struct {
	d *crewDuty
	k int
}

// pair cuts the lines of a schedule into duties and lets the crews change
// aircraft. cut is the cut of 1 line and legal says a duty of some legs is
// within the limits as scheduled, without the extension.
func pair(all map[string][]world.Flight, cut func(legs []world.Flight) []cutDuty, legal func(legs []world.Flight) bool) *crewing {
	lines := make([]string, 0, len(all))
	for lk := range all {
		lines = append(lines, lk)
	}
	sort.Strings(lines)
	var duties []*crewDuty
	groups := map[string][]*crewDuty{}
	for _, lk := range lines {
		legs := all[lk]
		if len(legs) == 0 {
			continue
		}
		group := legs[0].Carrier + "/" + legs[0].FlownBy() + "/" + legs[0].Equipment
		for n, c := range cut(legs) {
			d := &crewDuty{line: lk, n: n + 1, long: c.long}
			for _, i := range c.idx {
				d.legs = append(d.legs, legs[i])
				d.on = append(d.on, lk)
			}
			duties = append(duties, d)
			// A long-haul duty is 1 leg and has no connection: it is in the
			// list and changes nothing.
			groups[group] = append(groups[group], d)
		}
	}
	cr := &crewing{byLine: map[string][]stintRef{}, of: map[string]legRef{}}
	for _, list := range groups {
		cr.changes += cross(list, legal)
	}
	for _, d := range duties {
		cr.connections += len(d.legs) - 1
		for k := range d.legs {
			d.idx = append(d.idx, k)
			cr.of[Key(d.legs[k])] = legRef{d: d, k: k}
			if k == 0 || d.on[k] != d.on[k-1] {
				d.stints = append(d.stints, stint{line: d.on[k], lo: k})
			}
			d.stints[len(d.stints)-1].hi = k + 1
		}
		for part, st := range d.stints {
			cr.byLine[st.line] = append(cr.byLine[st.line], stintRef{d: d, part: part})
		}
	}
	for _, list := range cr.byLine {
		sort.SliceStable(list, func(i, j int) bool {
			a, b := list[i], list[j]
			return a.d.legs[a.d.stints[a.part].lo].DepMin < b.d.legs[b.d.stints[b.part].lo].DepMin
		})
	}
	return cr
}

// connection is 2 consecutive legs of a duty on 1 aircraft: the crew comes
// in on the leg in and leaves on the leg out.
type connection struct {
	in, out world.Flight
}

// cross lets the crews of some duties change aircraft with each other: the
// duties of 1 carrier on aircraft of 1 type. It returns the count of
// connections in which a crew then changes aircraft.
func cross(duties []*crewDuty, legal func(legs []world.Flight) bool) int {
	// where is the duty of each leg and the leg's place in it, as the
	// duties stand.
	where := map[string]legRef{}
	changed := map[*crewDuty]int{}
	byStation := map[string][]connection{}
	var conns []connection
	for _, d := range duties {
		for k, f := range d.legs {
			where[Key(f)] = legRef{d: d, k: k}
			if k > 0 && d.legs[k-1].To == f.From {
				c := connection{in: d.legs[k-1], out: f}
				conns = append(conns, c)
				byStation[f.From] = append(byStation[f.From], c)
			}
		}
	}
	// The crew that comes in first is asked first.
	first := func(a, b connection) bool {
		if a.in.ArrMin != b.in.ArrMin {
			return a.in.ArrMin < b.in.ArrMin
		}
		return Key(a.in) < Key(b.in)
	}
	sort.Slice(conns, func(i, j int) bool { return first(conns[i], conns[j]) })
	for _, list := range byStation {
		// The departure that leaves first is offered first.
		sort.Slice(list, func(i, j int) bool {
			if list[i].out.DepMin != list[j].out.DepMin {
				return list[i].out.DepMin < list[j].out.DepMin
			}
			return Key(list[i].out) < Key(list[j].out)
		})
	}
	// intact says the crew of a connection still stays with its aircraft.
	intact := func(c connection) (legRef, bool) {
		a, b := where[Key(c.in)], where[Key(c.out)]
		return a, a.d == b.d && b.k == a.k+1
	}
	n := 0
	for _, x := range conns {
		xr, ok := intact(x)
		if !ok || changed[xr.d] >= MaxChanges {
			continue
		}
		for _, y := range byStation[x.out.From] {
			if y.out.DepMin >= x.out.DepMin {
				break
			}
			// y is of another duty than x. The legs of a line are in the
			// order of their departures, so a later connection of x's own
			// duty leaves later than x does, and an earlier one came in
			// earlier.
			yr, ok := intact(y)
			switch {
			case !ok || changed[yr.d] >= MaxChanges:
				continue
			case y.in.ArrMin <= x.in.ArrMin:
				// The crew of the other aircraft came in first, and leaves
				// first as it is.
				continue
			case y.out.DepMin-x.in.ArrMin < CrewConnect || x.out.DepMin-y.in.ArrMin < CrewConnect:
				continue
			}
			xd, yd := xr.d, yr.d
			xl := append(append([]world.Flight(nil), xd.legs[:xr.k+1]...), yd.legs[yr.k+1:]...)
			yl := append(append([]world.Flight(nil), yd.legs[:yr.k+1]...), xd.legs[xr.k+1:]...)
			if !legal(xl) || !legal(yl) {
				continue
			}
			xo := append(append([]string(nil), xd.on[:xr.k+1]...), yd.on[yr.k+1:]...)
			yo := append(append([]string(nil), yd.on[:yr.k+1]...), xd.on[xr.k+1:]...)
			xd.legs, xd.on, yd.legs, yd.on = xl, xo, yl, yo
			for _, d := range []*crewDuty{xd, yd} {
				changed[d]++
				for k, f := range d.legs {
					where[Key(f)] = legRef{d: d, k: k}
				}
			}
			n += 2
			break
		}
	}
	return n
}

// scheduled says a duty of some legs is within the limits at its
// scheduled times, without the extension.
func (p *Plan) scheduled(legs []world.Flight) bool {
	d := crew.Duty{Rules: crew.Part117, Report: p.at(legs[0].DepMin).Add(-ReportLead), Release: Release}
	for _, f := range legs {
		d.Legs = append(d.Legs, crew.Leg{Flight: f.Carrier + f.Number, Depart: p.at(f.DepMin), Arrive: p.at(f.ArrMin)})
	}
	v := d.Check()
	return v.Legal && !v.Extended
}

// Duties is the duties that the plan of a day cuts from some flights: each
// is the legs of 1 crew, in order, on 1 aircraft or on 2. The flights are
// those of whole aircraft. The duties are in the order of their names. A
// roster is sized from them.
func Duties(flights []world.Flight, day time.Time) [][]world.Flight {
	p := &Plan{Day: day}
	cr := pair(rotations(&world.Manifest{Flights: flights}), p.cut, p.scheduled)
	lines := make([]string, 0, len(cr.byLine))
	for lk := range cr.byLine {
		lines = append(lines, lk)
	}
	sort.Strings(lines)
	var out [][]world.Flight
	for _, lk := range lines {
		for _, sr := range cr.byLine[lk] {
			if sr.part == 0 {
				out = append(out, sr.d.legs)
			}
		}
	}
	return out
}

// DutyOn is the aircraft in the name of the duty that flies a leg, where
// tail is the aircraft that the schedule gives the leg.
func (f Flight) DutyOn(tail string) string {
	if f.DutyTail != "" {
		return f.DutyTail
	}
	return tail
}

// crews is the duties of the schedule, from the cache when the schedule is
// the one last asked about.
func (p *Plan) crews(m *world.Manifest) *crewing {
	p.lines(m)
	p.rotMu.Lock()
	defer p.rotMu.Unlock()
	return p.cr
}

// tailOf is the aircraft of a line.
func tailOf(line string) string { return line[strings.Index(line, "/")+1:] }

// runKey names one stint of a duty in a pass.
func runKey(line string, n, part int) string {
	if part == 0 {
		return fmt.Sprintf("%s/%d", line, n)
	}
	return fmt.Sprintf("%s/%d+%d", line, n, part)
}

// Handoff is a crew as it comes off its last leg on one aircraft to fly
// the next leg of its duty on another. The line of the aircraft that the
// crew comes off writes it when that line is worked, and the line of the
// other aircraft reads it. Each time is a minute of the plan's day.
type Handoff struct {
	// In is the minute at which the crew is at the station; -1 when it is
	// there with no wait, or does not come.
	In int
	// Stuck is the airport where the crew is when it does not come: its
	// leg did not fly, or landed at another airport.
	Stuck string
	// Unstaffed is the roster's reason when it gave the duty no crew.
	Unstaffed string
	// Start is the place in the duty of the leg from which the present
	// crew flies, Relief the count of the crews that have taken the duty
	// over, and Report the minute at which the present crew reported.
	Start, Relief, Report int
	// Legs and Block are the legs that the present crew has flown and
	// their minutes from the blocks to the blocks, as the day has them.
	Legs, Block int
	// Extra is the ferries that the present crew has flown.
	Extra []HandLeg
}

// HandLeg is one ferry in a Handoff.
type HandLeg struct {
	Flight   string
	Dep, Arr int
}

// same says 2 handoffs are equal.
func (h Handoff) same(o Handoff) bool {
	if h.In != o.In || h.Stuck != o.Stuck || h.Unstaffed != o.Unstaffed || h.Start != o.Start || h.Relief != o.Relief ||
		h.Report != o.Report || h.Legs != o.Legs || h.Block != o.Block || len(h.Extra) != len(o.Extra) {
		return false
	}
	for i := range h.Extra {
		if h.Extra[i] != o.Extra[i] {
			return false
		}
	}
	return true
}

func (p *Plan) minute(t time.Time) int { return int(t.Sub(p.Day) / time.Minute) }

// planned is the handoff of a duty at one of its changes of aircraft when
// each leg before the change flies at its scheduled time. hi is the place
// in the duty of the first leg on the other aircraft.
func (p *Plan) planned(d *crewDuty, hi int) Handoff {
	h := Handoff{In: p.crewIn(d.legs[hi-1].ArrMin, d.legs[hi]), Report: d.legs[0].DepMin - int(ReportLead/time.Minute), Legs: hi}
	for _, f := range d.legs[:hi] {
		h.Block += f.ArrMin - f.DepMin
	}
	return h
}

// crewIn is the minute of a handoff at which a crew is at the station for
// the leg next, when it lands at the minute in. A crew that is in time for
// the scheduled departure is in time, and each such crew has the same
// minute: the leg does not leave before its scheduled time, and the plan
// need not work its line again for a crew that lands some minutes earlier
// or later. A leg of a recorded day can leave before its scheduled time,
// and the minute of such a day is the minute that the crew lands.
func (p *Plan) crewIn(in int, next world.Flight) int {
	if p.Replay {
		return in
	}
	return max(in, next.DepMin-CrewConnect)
}

// handOff writes the handoff of a crew that has come to the last leg of a
// stint, f, and goes to another aircraft after it. The line of that
// aircraft must be worked again when it was last worked with another
// handoff.
func (p *Plan) handOff(dr *dutyRun, f world.Flight, pf *Flight) {
	next := dr.legs[dr.hi]
	h := Handoff{In: f.ArrMin + pf.ArrDelay, Stuck: dr.stuck, Start: dr.start, Relief: dr.relief, Report: p.minute(dr.report)}
	switch {
	case !dr.staffed:
		h.Unstaffed = dr.why
		if h.Unstaffed == "" {
			h.Unstaffed = "the duty has no crew"
		}
	case pf.Cancelled && p.rec[Key(f)].Cancelled:
		// The record cancelled the leg and has the crew at its next leg,
		// as it has the aircraft.
		h.In = -1
	case !pf.Cancelled && pf.Divert != "":
		h.Stuck = pf.Divert
	}
	switch {
	case h.Stuck != "" || h.Unstaffed != "":
		h.In = -1
	case h.In >= 0:
		h.In = p.crewIn(h.In, next)
	}
	for k := dr.start; k < dr.hi; k++ {
		g := dr.legs[k]
		if pg := p.Flights[Key(g)]; pg != nil && !pg.Cancelled {
			h.Legs++
			h.Block += g.ArrMin + pg.ArrDelay - g.DepMin - pg.DepDelay
		}
	}
	for _, l := range dr.extra {
		h.Extra = append(h.Extra, HandLeg{Flight: l.Flight, Dep: p.minute(l.Depart), Arr: p.minute(l.Arrive)})
	}
	key := Key(next)
	if p.hand == nil {
		p.hand, p.seen, p.stale = map[string]Handoff{}, map[string]Handoff{}, map[string]bool{}
	}
	p.hand[key] = h
	if s, ok := p.seen[key]; !ok || !s.same(h) {
		p.stale[key] = true
	}
}

// join gives a stint that begins with a change of aircraft the crew that
// comes off the other aircraft, as the handoff has it.
func (p *Plan) join(dr *dutyRun) {
	key := Key(dr.legs[dr.lo])
	h, ok := p.hand[key]
	if p.hand == nil {
		p.hand, p.seen, p.stale = map[string]Handoff{}, map[string]Handoff{}, map[string]bool{}
	}
	if ok {
		p.seen[key] = h
		delete(p.stale, key)
	} else {
		// The line of the other aircraft is not yet worked, and the duty
		// has no crew by name. This line is worked again when it is.
		h = p.planned(dr.duty, dr.lo)
		delete(p.seen, key)
	}
	dr.start, dr.relief, dr.report, dr.stuck, dr.in = h.Start, h.Relief, p.at(h.Report), h.Stuck, h.In
	dr.extra = nil
	for _, l := range h.Extra {
		dr.extra = append(dr.extra, crew.Leg{Flight: l.Flight, Depart: p.at(l.Dep), Arrive: p.at(l.Arr)})
	}
	if h.Unstaffed != "" {
		dr.staffed, dr.why = false, h.Unstaffed
	}
	dr.joined = true
}

// rest gives a duty, as a check describes it to the roster, what the
// roster's record needs of the stints after the one that is worked: see
// DutyRef.Later. The roster keeps a duty as the last check described it.
// Until a crew could change aircraft, the last check of a duty was that
// of its last leg. The line of a crew's first aircraft can now be worked
// again alone, and its check has only the legs on that aircraft: without
// this, the member's record of the day, the pay and the limits of the
// next days had the first legs and no others.
func (p *Plan) rest(dr *dutyRun, r *DutyRef) {
	for _, st := range dr.duty.stints[dr.part+1:] {
		for _, fe := range p.ferries[st.line] {
			if fe.crewLine == dr.line && fe.crewDuty == dr.n && fe.crewPart > dr.part && fe.Failed == "" && fe.Out > 0 {
				r.Kept, r.Later = true, nil
				return
			}
		}
	}
	// A later leg that a reserve is to fly is in the list too. The plan
	// takes that callout back when it works this line, and works the line
	// of the other aircraft again to make it: that line then gives the
	// roster the reserve's legs.
	for k := dr.hi; k < len(dr.legs); k++ {
		g := dr.legs[k]
		if pf := p.Flights[Key(g)]; !pf.Cancelled {
			r.Later = append(r.Later, crew.Leg{Flight: g.Carrier + g.Number, Depart: p.at(g.DepMin + pf.DepDelay), Arrive: p.at(g.ArrMin + pf.ArrDelay)})
		}
	}
}

// restale has the line of a leg worked again, whatever the handoff of the
// leg's crew is.
func (p *Plan) restale(key string) {
	if p.hand == nil {
		p.hand, p.seen, p.stale = map[string]Handoff{}, map[string]Handoff{}, map[string]bool{}
	}
	delete(p.seen, key)
	p.stale[key] = true
}

// crewConnect is the time that the crew of a stint's first leg, f, needs
// from its arrival on the other aircraft to the departure of f on the
// aircraft a. On a recorded day it is no more than the record has between
// the 2 legs: the record is trusted, and a crew that the plan has change
// aircraft there did so in that time or did not change.
func (p *Plan) crewConnect(dr *dutyRun, f world.Flight, a *acRun) int {
	from := dr.legs[dr.lo-1]
	c := CrewConnect
	if p.aircraft(from) == a.name {
		// A swap gave the 2 legs to 1 aircraft, and the crew is on it.
		c = 0
	}
	if r, ok := p.rec[Key(f)]; ok {
		if rp, okp := p.rec[Key(from)]; okp && !rp.Cancelled {
			c = min(c, (f.DepMin+r.DepDelay)-(from.ArrMin+rp.ArrDelay))
		}
	}
	return c
}

// maxFollow is the most times that 1 line is worked again for its crews in
// 1 call of follow. A change passes from a line to the lines of later legs
// only, so the lines come to an end. The limit is there so that no fault
// in a rule can keep follow from its end.
const maxFollow = 8

// follow works again each line that has a crew from another aircraft in a
// state that the line was not worked with, and then the lines that those
// lines change, in the order of the legs that the crews go to. note is
// given the lines of each step before they are worked. The caller holds
// the lock.
func (p *Plan) follow(m *world.Manifest, now int, note func(lines []string)) {
	if len(p.stale) == 0 {
		return
	}
	cr := p.crews(m)
	times := map[string]int{}
	for len(p.stale) > 0 {
		// The legs of the list, the earliest first. A line that is worked
		// can put a later leg in the list: it is worked in its turn, or in
		// the next pass over the list.
		keys := make([]string, 0, len(p.stale))
		for k := range p.stale {
			if _, ok := cr.of[k]; !ok {
				delete(p.stale, k)
				continue
			}
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			a, b := cr.of[keys[i]], cr.of[keys[j]]
			if ta, tb := a.d.legs[a.k].DepMin, b.d.legs[b.k].DepMin; ta != tb {
				return ta < tb
			}
			return keys[i] < keys[j]
		})
		for _, key := range keys {
			if !p.stale[key] {
				continue
			}
			// The line reads the handoff when it is worked, and the leg is
			// then no longer in the list.
			delete(p.stale, key)
			if s, read := p.seen[key]; read && s.same(p.hand[key]) {
				continue
			}
			ref := cr.of[key]
			line := ref.d.on[ref.k]
			if times[line]++; times[line] > maxFollow {
				continue
			}
			group := p.group(line)
			if note != nil {
				note(group)
			}
			if p.ripple != nil {
				for _, lk := range group {
					for _, f := range p.rotAll[lk] {
						if _, ok := p.ripple[Key(f)]; !ok {
							p.ripple[Key(f)] = rippled{f: f, was: *p.Flights[Key(f)]}
						}
					}
				}
			}
			p.work(m, group, now, true)
		}
	}
}

// rippled is a leg as it was before follow worked its line again.
type rippled struct {
	f   world.Flight
	was Flight
}

// ripples begins a record of the legs on the lines that follow works
// again. A change that tries some ways and keeps 1 (Recover, Route) works
// lines again many times, and a crew that changes aircraft takes a change
// to a line that the change did not name. The function that it returns
// ends the record, and gives the legs outside known whose fate is not as
// it was, in the order of their keys.
func (p *Plan) ripples() func(known map[string]Flight) []world.Flight {
	p.ripple = map[string]rippled{}
	return func(known map[string]Flight) []world.Flight {
		var keys []string
		for k := range p.ripple {
			if _, ok := known[k]; !ok {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		var out []world.Flight
		for _, k := range keys {
			r := p.ripple[k]
			b, pf := r.was, p.Flights[k]
			if b.DepDelay != pf.DepDelay || p.landsLater(r.f, b, pf) || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve || b.Reason != pf.Reason {
				out = append(out, r.f)
			}
		}
		p.ripple = nil
		return out
	}
}

// CrewChange is the leg on another aircraft that the crew of a flight
// comes off, when the flight is the first that its crew flies after a
// change of aircraft.
func (p *Plan) CrewChange(m *world.Manifest, f world.Flight) (from world.Flight, ok bool) {
	if p == nil {
		return world.Flight{}, false
	}
	ref, found := p.crews(m).of[Key(f)]
	if !found || ref.k == 0 || ref.d.on[ref.k] == ref.d.on[ref.k-1] {
		return world.Flight{}, false
	}
	return ref.d.legs[ref.k-1], true
}

// CrewDuty is the legs of the duty that a flight is in, in order: the legs
// of 1 crew, on 1 aircraft or on more.
func (p *Plan) CrewDuty(m *world.Manifest, f world.Flight) []world.Flight {
	if p == nil {
		return nil
	}
	ref, found := p.crews(m).of[Key(f)]
	if !found {
		return nil
	}
	return append([]world.Flight(nil), ref.d.legs...)
}

// CrewChanges is the count of the connections of the schedule's duties in
// which the crew changes aircraft, and the count of all the connections: a
// connection is 2 consecutive legs of 1 duty.
func (p *Plan) CrewChanges(m *world.Manifest) (changes, connections int) {
	if p == nil {
		return 0, 0
	}
	cr := p.crews(m)
	return cr.changes, cr.connections
}
