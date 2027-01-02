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

// stintOf is the number of the stint that has the leg k of a duty.
func (d *crewDuty) stintOf(k int) int {
	part := 0
	for part < len(d.stints)-1 && d.stints[part].hi <= k {
		part++
	}
	return part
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
	// The pairs. 2 crews change aircraft with each other, so a leg that a
	// crew changes aircraft for has a mate: the leg that the other crew
	// changes for, on the other aircraft. By the key of such a leg, home
	// is the stint of the crew that came in on the leg's aircraft, mate is
	// the key of the mate, and own is the duty that the crew of home
	// flies when it keeps its aircraft: the legs of home, and then the
	// legs of the leg's stint.
	home map[string]stintRef
	mate map[string]string
	own  map[string]*crewDuty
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
	cr.pairs(all)
	return cr
}

// pairs finds the mate of each leg that a crew changes aircraft for, and
// the crew that came in on the leg's aircraft.
func (cr *crewing) pairs(all map[string][]world.Flight) {
	cr.home, cr.mate, cr.own = map[string]stintRef{}, map[string]string{}, map[string]*crewDuty{}
	for lk, list := range cr.byLine {
		before := map[string]world.Flight{}
		for i, f := range all[lk] {
			if i > 0 {
				before[Key(f)] = all[lk][i-1]
			}
		}
		for _, sr := range list {
			if sr.part == 0 {
				continue
			}
			st := sr.d.stints[sr.part]
			leg := sr.d.legs[st.lo]
			// The crew that came in on the aircraft flew the leg before
			// this one on the line, as the last leg of a stint, and goes to
			// the other aircraft after it: cross gives 2 duties each
			// other's later legs, and gives no duty the legs of a third.
			h := cr.of[Key(before[Key(leg)])]
			part := h.d.stintOf(h.k)
			hs := h.d.stints[part]
			key := Key(leg)
			cr.home[key] = stintRef{d: h.d, part: part}
			cr.mate[key] = Key(h.d.legs[hs.hi])
			own := &crewDuty{line: h.d.line, n: h.d.n}
			own.legs = append(append(own.legs, h.d.legs[:hs.hi]...), sr.d.legs[st.lo:st.hi]...)
			own.on = append(append(own.on, h.d.on[:hs.hi]...), sr.d.on[st.lo:st.hi]...)
			for k := range own.legs {
				own.idx = append(own.idx, k)
			}
			own.stints = append(own.stints, h.d.stints[:part+1]...)
			own.stints[part].hi = len(own.legs)
			cr.own[key] = own
		}
	}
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
	d := crew.Duty{Rules: crew.Part117, Report: p.report(legs[0].Carrier, legs[0].DepMin), Release: Release}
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
	return DutiesOf(flights, &Days{day: day})
}

// DutiesOf is Duties for the operating days of a schedule's carriers: a
// crew reports by the clock that the plan of those days gives it.
func DutiesOf(flights []world.Flight, od *Days) [][]world.Flight {
	var out [][]world.Flight
	for _, c := range CutsOf(flights, od) {
		out = append(out, c.Legs)
	}
	return out
}

// Cut is 1 duty as the plan of a day cuts it from a schedule: the name
// that the plan gives it, and its legs in order. Long says it is a
// long-haul leg, which is a duty of its own.
type Cut struct {
	Carrier, Tail string
	N             int
	Long          bool
	Legs          []world.Flight
}

// ID is the name of the duty, as DutyRef.ID has it.
func (c Cut) ID() string { return fmt.Sprintf("%s/%s/%d", c.Carrier, c.Tail, c.N) }

// CutsOf is the duties that the plan of a day cuts from some flights, with
// their names, in the order of the names of their lines and then of their
// first legs. The flights are those that fly on the day. A roster joins
// the duties of a day to the members that the night left at each station
// from them (workforce, night.go).
func CutsOf(flights []world.Flight, od *Days) []Cut {
	p := &Plan{Day: od.day, od: od}
	cr := pair(rotations(&world.Manifest{Flights: flights}, nil), p.cut, p.scheduled)
	lines := make([]string, 0, len(cr.byLine))
	for lk := range cr.byLine {
		lines = append(lines, lk)
	}
	sort.Strings(lines)
	var out []Cut
	for _, lk := range lines {
		for _, sr := range cr.byLine[lk] {
			if sr.part == 0 {
				out = append(out, Cut{Carrier: sr.d.legs[0].Carrier, Tail: tailOf(sr.d.line), N: sr.d.n, Long: sr.d.long, Legs: sr.d.legs})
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

// keptPart is the number of the stint that a crew flies when it keeps its
// aircraft: the legs that another crew was to change to that aircraft for.
const keptPart = -1

// runKey names one stint of a duty in a pass.
func runKey(line string, n, part int) string {
	switch {
	case part == 0:
		return fmt.Sprintf("%s/%d", line, n)
	case part == keptPart:
		return fmt.Sprintf("%s/%d kept", line, n)
	}
	return fmt.Sprintf("%s/%d+%d", line, n, part)
}

// The causes for which 2 crews that were to change aircraft with each
// other each keep the aircraft that it came in on, in Flight.Kept.
const (
	// KeptAbsent says the crew that was to take the leg's aircraft does
	// not come: its flight did not fly, or landed at another airport, or
	// the roster has no crew for its duty.
	KeptAbsent = "absent"
	// KeptLate says that crew is more than ReserveCall minutes late for
	// the leg.
	KeptLate = "late"
	// KeptOther says the cause is at the other leg of the pair: the crew
	// of this leg's aircraft was to take that leg, and is absent or late
	// for it.
	KeptOther = "other"
)

// Handoff is a crew as it comes off its last leg on one aircraft to fly
// the next leg of its duty on another. The line of the aircraft that the
// crew comes off writes it when that line is worked, and the line of the
// other aircraft reads it. Each time is a minute of the plan's day.
type Handoff struct {
	// In is the minute at which the crew is at the station; -1 when it is
	// there with no wait, or does not come. Gate is the minutes of its
	// flight's wait for a gate, which are in that minute. The desk decides
	// what to do about a late crew without them: see land, in dutyRun.
	In, Gate int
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
	// Wants and Held are what the line that writes the handoff says of
	// its own leg of the pair: the next leg of the aircraft that this crew
	// came in on, which another crew was to take. Wants says that crew is
	// absent or more than ReserveCall minutes late for the leg, and this
	// crew can fly it. Held says the leg is not free. A leg is free when
	// it needs no crew from the other aircraft: this crew can fly it, or
	// it does not fly. Each is from the line's own state and from the
	// handoff that it reads, and not from what the other line says. See
	// keep. Before the line has worked the leg, neither is set: the leg is
	// as scheduled, nobody is late for it, and it is free.
	Wants, Held bool
}

// HandLeg is one ferry in a Handoff.
type HandLeg struct {
	Flight   string
	Dep, Arr int
}

// same says 2 handoffs are equal.
func (h Handoff) same(o Handoff) bool {
	if h.In != o.In || h.Gate != o.Gate || h.Stuck != o.Stuck || h.Unstaffed != o.Unstaffed || h.Start != o.Start || h.Relief != o.Relief ||
		h.Report != o.Report || h.Legs != o.Legs || h.Block != o.Block || len(h.Extra) != len(o.Extra) || !h.agrees(o) {
		return false
	}
	for i := range h.Extra {
		if h.Extra[i] != o.Extra[i] {
			return false
		}
	}
	return true
}

// agrees says 2 handoffs say the same of the line's own leg of the pair.
func (h Handoff) agrees(o Handoff) bool { return h.Wants == o.Wants && h.Held == o.Held }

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
		h.In, h.Gate = p.crewIn(h.In, next), pf.GateWait+pf.Bus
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
	// What the line says of its own leg of the pair comes when that leg
	// is worked, later in this pass (says). Until then it stands as the
	// line last said it. When 2 lines are worked together, the leg of the
	// other line can be worked between this leg and that one: it reads
	// what this line last said, and the 2 lines come to 1 answer. With
	// no word yet, the leg is as scheduled: nobody is late for it, and it
	// is free.
	if old, ok := p.hand[key]; ok {
		h.Wants, h.Held = old.Wants, old.Held
	}
	p.hand[key] = h
	if s, ok := p.seen[key]; !ok || !s.same(h) {
		p.stale[key] = true
	}
}

// says writes what a line says of its own leg of a pair, in the handoff
// that it wrote for the mate of that leg: see Handoff.Wants. The line of
// the mate is worked again when it was last worked with another answer.
// The line wrote that handoff in this pass, at the leg before this one.
func (p *Plan) says(mate string, wants, free bool) {
	h := p.hand[mate]
	h.Wants, h.Held = wants, !free
	p.hand[mate] = h
	if s, ok := p.seen[mate]; !ok || !s.same(h) {
		p.stale[mate] = true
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
	dr.start, dr.relief, dr.report, dr.stuck, dr.in, dr.land = h.Start, h.Relief, p.clock(dr.duty.legs[0].Carrier, h.Report), h.Stuck, h.In, h.In-h.Gate
	dr.mateWants, dr.mateFree = h.Wants, !h.Held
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
	if dr.hi >= len(dr.legs) {
		return
	}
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
			if r.Ends = g.To; pf.Divert != "" {
				r.Ends = pf.Divert
			}
		}
	}
}

// restale has the line of a leg worked again, whatever the handoff of the
// leg's crew is: the line of the crew's first aircraft took back a callout
// for a leg of that line. Follow works the 2 lines together.
func (p *Plan) restale(key string) {
	if p.hand == nil {
		p.hand, p.seen, p.stale = map[string]Handoff{}, map[string]Handoff{}, map[string]bool{}
	}
	if p.forced == nil {
		p.forced = map[string]bool{}
	}
	delete(p.seen, key)
	p.stale[key], p.forced[key] = true, true
}

// again has the line of a leg worked again by follow, alone: the leg is
// in the list, and the line of the leg before it in its duty is not
// worked with it. It is for a leg whose crew rides a flight to it
// (rideAgain). A leg of that kind can be the first of its duty.
func (p *Plan) again(key string) {
	if p.hand == nil {
		p.hand, p.seen, p.stale = map[string]Handoff{}, map[string]Handoff{}, map[string]bool{}
	}
	delete(p.seen, key)
	p.stale[key] = true
}

// The crew that is at the station keeps its aircraft.
//
// 2 crews change aircraft with each other at a station: crew X comes in on
// aircraft A and takes the next leg of B, and crew Y comes in on B and
// takes the next leg of A. The 2 legs are a pair. When the crew that was
// to take a leg does not come, or is more than ReserveCall minutes late
// for it, the operations desk first has each crew keep the aircraft that
// it came in on. That is before a reserve. A wait of ReserveCall minutes
// or less stays a wait: it is the delay that a crew takes from one
// aircraft to another.
//
// The desk takes the change back when one leg of the pair wants it and
// the other is free.
//
//   - A leg wants it when the crew that was to take the leg is absent or
//     more than ReserveCall minutes late, and the crew that came in on the
//     leg's aircraft can fly the leg. That crew is at the station, and its
//     duty with the leg passes the check that the next leg of any crew has,
//     with the extension.
//   - A leg is free when the crew that came in on its aircraft can fly it,
//     or when it does not fly for a cause that is not its crew.
//
// The second condition is not in the rule as it was asked for, which had
// each crew keep its aircraft whenever either leg had a cause. A leg
// whose own crew cannot fly it then lost the other crew, which could, and
// 1 leg flew where 2 did before.
//
// Both crews keep their aircraft or neither does. From the station the
// legs of each aircraft are of the duty that the cut gave them, with its
// name: a reserve that such a leg needs later is a reserve of that duty.
//
// One answer that stands. Each line works out what its own leg says
// (wish) from its own state and from the handoff of the crew that
// was to come, and writes that for the other line (says). Each line then
// decides from both. A line does not write what it decided, so nothing
// that one line concludes from the other comes back to it. The night
// rule's hold of a leg is not in what a leg says: the hold follows from
// the time of the leg, which follows from the decision.
//
// A leg that has left keeps the crew that it left with (Flight.Kept), and
// the other leg of the pair follows it.

// wish is what a line says of its own leg of a pair, f: whether it wants
// its own crew, and whether it is free. visit is the stint of the crew
// that was to take the leg, and a the aircraft. cause is why it wants its
// own crew.
func (p *Plan) wish(visit *dutyRun, f world.Flight, pf *Flight, a *acRun) (wants, free bool, cause string) {
	// The leg's time without the hold of a night rule.
	dep := f.DepMin + pf.DepDelay - pf.Curfew
	switch {
	case (!visit.staffed && !p.Replay) || (visit.stuck != "" && visit.stuck != f.From):
		cause = KeptAbsent
	case visit.land+p.crewConnect(visit, f, a)-dep > ReserveCall:
		// A crew that is at the station, or that the record has there, has
		// no minute at which it comes (-1), and is not late. The desk
		// decides from the minute at which the crew's flight lands, without
		// that flight's wait for a gate.
		cause = KeptLate
	}
	free = p.canStay(visit, f, pf, a, dep)
	return cause != "" && free, free, cause
}

// canStay says the crew that came in on the aircraft of a leg can fly the
// leg: it is at the station when the leg leaves, at the minute dep, and
// its duty with the leg passes the check.
func (p *Plan) canStay(visit *dutyRun, f world.Flight, pf *Flight, a *acRun, dep int) bool {
	hr := visit.home
	last := hr.legs[hr.hi-1]
	switch pl := p.Flights[Key(last)]; {
	case pl.Cancelled && p.rec[Key(last)].Cancelled:
		// The record has the crew at the station, as it has the aircraft.
	case pl.Cancelled || pl.Divert != "":
		return false
	default:
		in := last.ArrMin + pl.ArrDelay
		if p.aircraft(last) != a.name {
			// A swap gave the leg another aircraft than the crew came in
			// on.
			in += CrewConnect
		}
		if in > dep {
			return false
		}
	}
	if p.Replay {
		// The limits are not enforced on a recorded day.
		return true
	}
	kd := visit.ownDuty
	kr := &dutyRun{line: hr.line, tail: hr.tail, duty: kd, legs: kd.legs, d: cutDuty{idx: kd.idx}, n: hr.n, hi: len(kd.legs)}
	k := hr.hi
	// The check has the leg at its time without the hold of a night rule.
	pf.DepDelay -= pf.Curfew
	pf.ArrDelay -= pf.Curfew
	r := p.ref(kr, kd.idx[hr.start:k+1], hr.relief, asFlown, hr.report)
	pf.DepDelay += pf.Curfew
	pf.ArrDelay += pf.Curfew
	r.Duty.Legs = append(r.Duty.Legs, hr.extra...)
	if p.Staff != nil {
		return p.Staff.Could(r).Legal
	}
	return r.Duty.Check().Legal
}

// keep decides, at a leg of a pair, whether each crew keeps its aircraft,
// and returns the stint of the crew that came in on the leg's aircraft
// when it does: that crew then has the leg and the legs after it of the
// stint visit. It returns nil when the crews change as scheduled. wants,
// free and cause are what the line says of the leg (wish). left says the
// leg has left.
func (p *Plan) keep(visit *dutyRun, f world.Flight, pf *Flight, wants, free bool, cause string, left bool, now int, runs map[string]*dutyRun) *dutyRun {
	switch mate := p.Flights[Key(visit.mate)]; {
	case left || gone(visit.mate, mate, now):
		// The leg left with the crew that it left with. When the other leg
		// of the pair has left, this leg follows it: the 2 legs agreed when
		// that leg left, and this leg is as it then was.
	default:
		p.says(Key(visit.mate), wants, free)
		switch pf.Kept = ""; {
		case wants && visit.mateFree:
			pf.Kept = cause
		case visit.mateWants && free:
			pf.Kept = KeptOther
		}
	}
	if pf.Kept == "" {
		return nil
	}
	hr, kd := visit.home, visit.ownDuty
	kr := &dutyRun{line: hr.line, tail: hr.tail, duty: kd, legs: kd.legs, d: cutDuty{idx: kd.idx}, n: hr.n,
		part: keptPart, lo: hr.lo, hi: len(kd.legs), in: -1, k: hr.hi - 1,
		start: hr.start, relief: hr.relief, report: hr.report, stuck: hr.stuck, staffed: hr.staffed, why: hr.why,
		extra: append([]crew.Leg(nil), hr.extra...)}
	visit.over = kr
	runs[runKey(kr.line, kr.n, keptPart)] = kr
	if !left && p.Staff != nil && kr.staffed {
		// The legs that this crew was to fly on the other aircraft are no
		// longer its legs. The roster's record is the legs that it has
		// flown, and each leg that it flies from here comes with its check.
		p.Staff.Flown(p.flownRef(kr, kr.relief, kr.report, kr.extra))
	}
	return kr
}

// crewConnect is the time that the crew of a stint's first leg, f, needs
// from its arrival on the other aircraft to the departure of f on the
// aircraft a. On a recorded day it is no more than the record has between
// the 2 legs: the record is trusted, and a crew that the plan has change
// aircraft there did so in that time or did not change.
func (p *Plan) crewConnect(dr *dutyRun, f world.Flight, a *acRun) int {
	return p.connectAfter(dr.legs[dr.lo-1], f, a)
}

// connectAfter is crewConnect for a crew that comes off the leg from.
func (p *Plan) connectAfter(from, f world.Flight, a *acRun) int {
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
// 1 call of follow. A change passes from a line to the lines of later
// legs, and to the other line of a pair, which is then worked with it: the
// lines come to an end. The limit is there so that no fault in a rule can
// keep follow from its end. FollowDrops counts the times that it was
// reached. A test sets the limit.
var maxFollow = 32

// union is the lines of 2 lists, each once, in order.
func union(a, b []string) []string {
	out := append(append([]string(nil), a...), b...)
	sort.Strings(out)
	n := 0
	for i, s := range out {
		if i == 0 || s != out[i-1] {
			out[n] = s
			n++
		}
	}
	return out[:n]
}

// FollowDrops is the count of the times that follow did not work a line
// again because it had worked that line maxFollow times in 1 call. A plan
// with a count that is not 0 has a line that does not agree with the line
// of a crew that it shares.
func (p *Plan) FollowDrops() int {
	if p == nil {
		return 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.followDrops
}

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
	// together has, for each line that this call worked with another line,
	// the lines that it was worked with.
	together := map[string][]string{}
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
			forced := p.forced[key]
			delete(p.forced, key)
			s, read := p.seen[key]
			if read && s.same(p.hand[key]) {
				continue
			}
			ref := cr.of[key]
			line := ref.d.on[ref.k]
			if times[line]++; times[line] > maxFollow {
				p.followDrops++
				continue
			}
			group := p.group(line)
			// The line of the crew's first aircraft is worked with the
			// line of the leg when the 2 must come to 1 answer together.
			// That is so when what that line says of its own leg of the
			// pair has changed: the 2 crews then keep their aircraft, or no
			// longer do, and each line counts the callouts of a duty from
			// the other's answer. It is also so when that line took back a
			// callout for the leg: worked alone, each of the 2 lines would
			// take back the other's callout and have the other worked
			// again, with no end. A line that was worked before the other
			// line had said anything was worked with the crews as
			// scheduled, which is what a handoff with nothing said has. The
			// leg of the list is the first leg of a crew on its second
			// aircraft, so the duty has a leg before it.
			//
			// Lines that were worked together stay together in this call.
			// The answer of some lines can be another when they are worked
			// with a line more: a reserve goes to the leg that asks first,
			// and a line that is not there has its callout taken back.
			// Worked in 2 groups by turns, each group would take back the
			// answer of the other, with no end.
			if forced || !s.agrees(p.hand[key]) {
				group = union(group, p.group(ref.d.on[ref.k-1]))
				for _, l := range group {
					group = union(group, together[l])
				}
				for _, l := range group {
					together[l] = group
				}
			}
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
