package dayplan

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/world"
)

// A line is the legs that the schedule gives one aircraft for the day. The
// plan works a line in one pass, leg by leg in the order of departure, and
// keeps 3 things as it goes: where the aircraft is, where the crew is, and
// what has already happened.
//
// The aircraft is where its last leg left it. A leg that the day cancels
// does not move it: the aircraft stays at the airport where the leg began.
// The next leg of the line leaves from another airport, in most cases, and
// that leg has no aircraft. It is cancelled for that reason, and so is each
// leg after it, until the line comes back to where the aircraft is. Before
// 23 December 2026 the plan flew those legs on time with an aircraft that
// was not there.
//
// The crew is where its last leg left it, too. A crew whose leg did not
// fly is not at the airport where its next leg begins. That leg needs a
// reserve crew at the station, or a crew that somebody positions there on
// another flight, or it is cancelled for crew.
//
// What has left has left. A leg whose time of departure is before the
// present keeps its fate and its crew. So does a cancellation that the
// world has heard. The plan works only the legs that are still to come.
// Before this, a change in the afternoon staffed the line again from its
// first leg, and a flight that had landed could become cancelled.
//
// The record of a recorded day is trusted. Where the record cancels a leg
// and flies the next one, the airline got the aircraft there, and the plan
// takes it that it did. Where the record's legs for one tail do not join
// (1 pair in 5 on the day of 26 November 2025), the plan takes the gap for
// a positioning flight that the record does not have. Only a cancellation
// that the day adds leaves an aircraft behind.
//
// There are 3 ways to change this by hand. A swap gives 2 aircraft each
// other's remaining legs: the crews stay with their legs. A ferry flies an
// aircraft empty to where a leg needs it. A positioning puts a reserve
// crew from a crew base on a flight to the station of a leg.

// The plan's numbers for a ferry and for a positioned crew. They are the
// world's.
const (
	// FerryTurn is the time on the ground that an aircraft needs before it
	// leaves empty.
	FerryTurn = 30
	// FerryNotice is the time from the decision to fly a ferry to its
	// departure: a flight plan, fuel and a crew that walks out to it.
	FerryNotice = 45
	// PositionConnect is the time from the arrival of the flight that a
	// positioned crew rides to the departure of the flight that it takes.
	PositionConnect = 30
)

// Ferry is a positioning flight: an aircraft flown empty to an airport.
type Ferry struct {
	Carrier  string `json:"carrier"`
	Number   string `json:"number"`
	Aircraft string `json:"aircraft"`
	From     string `json:"from"`
	To       string `json:"to"`
	// Dep is the earliest minute of the day at which it can leave, and
	// Block is its minutes from the blocks to the blocks.
	Dep   int `json:"dep"`
	Block int `json:"block"`
	// Before is the plan's key of the leg that the aircraft is positioned
	// for, when there is one. The ferry is worked just before that leg.
	Before string `json:"before,omitempty"`
	// Out and In are the minutes at which the plan has it leave and
	// arrive. Failed says why it does not fly.
	Out    int    `json:"out"`
	In     int    `json:"in"`
	Failed string `json:"failed,omitempty"`
	// Reserve says a reserve crew flies it.
	Reserve bool `json:"reserve,omitempty"`
	// The duty whose crew flies it.
	crewLine string
	crewDuty int
}

// Positioning is a reserve crew sent from a crew base to the station of a
// leg, on a flight that goes there.
type Positioning struct {
	// Base is the crew base that the reserve comes from, and On is the
	// flight that it rides.
	Base string       `json:"base"`
	On   world.Flight `json:"on"`
	// Arrives is the minute at which the crew is at the station. Failed
	// says why the crew does not take the leg.
	Arrives int    `json:"arrives"`
	Failed  string `json:"failed,omitempty"`
	// Used says the plan gave the leg to this crew.
	Used bool `json:"used"`
}

// Reasons that begin with these words are the plan's own cancellations.
// The plan works them out again each time it works the line, until the
// world has heard them.
const (
	reasonCrew       = "crew"
	reasonNoAircraft = "no aircraft"
)

// NoAircraft says a flight is cancelled because its aircraft is at another
// airport.
func (f Flight) NoAircraft() bool {
	return f.Cancelled && strings.HasPrefix(f.Reason, reasonNoAircraft)
}

// ForCrew says a flight is cancelled because no crew can fly it.
func (f Flight) ForCrew() bool { return f.Cancelled && strings.HasPrefix(f.Reason, reasonCrew) }

// own says the plan made the cancellation and may take it back.
func (f *Flight) own() bool {
	return f.Cancelled && (strings.HasPrefix(f.Reason, reasonCrew) || strings.HasPrefix(f.Reason, reasonNoAircraft))
}

func lineKey(carrier, tail string) string { return carrier + "/" + tail }

// Aircraft is the tail that flies a leg: the schedule's, or another after
// a swap.
func (p *Plan) Aircraft(f world.Flight) string {
	if p == nil {
		return f.Tail
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.aircraft(f)
}

func (p *Plan) aircraft(f world.Flight) string {
	if a, ok := p.ac[Key(f)]; ok {
		return a
	}
	return f.Tail
}

// lines is the schedule's lines and the carriers' hubs, from the cache
// when the manifest is the one last asked about.
func (p *Plan) lines(m *world.Manifest) (map[string][]world.Flight, map[string]string) {
	p.rotMu.Lock()
	defer p.rotMu.Unlock()
	if p.rotOf != m || p.rotAll == nil {
		p.rotOf, p.rotAll = m, rotations(m)
		p.hubs = map[string]string{}
		for _, c := range m.Carriers {
			p.hubs[c.Designator] = c.Hub
		}
	}
	return p.rotAll, p.hubs
}

// group is the lines that must be worked together with one line: the
// lines whose legs and aircraft a swap has joined.
func (p *Plan) group(line string) []string {
	if len(p.acLine) == 0 {
		return []string{line}
	}
	next := map[string][]string{}
	for key, a := range p.ac {
		l := p.acLine[key]
		other := l[:strings.Index(l, "/")+1] + a
		next[l] = append(next[l], other)
		next[other] = append(next[other], l)
	}
	seen := map[string]bool{line: true}
	todo := []string{line}
	for len(todo) > 0 {
		l := todo[0]
		todo = todo[1:]
		for _, o := range next[l] {
			if !seen[o] {
				seen[o] = true
				todo = append(todo, o)
			}
		}
	}
	out := make([]string, 0, len(seen))
	for l := range seen {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

// dutyRun is one duty of a line as the pass works it.
type dutyRun struct {
	line string
	legs []world.Flight
	d    cutDuty
	n    int // the duty's number on the line, from 1
	// start is the place in d.idx from which the present crew flies,
	// relief counts the crews that have taken the duty over, and report is
	// when the present crew reported.
	start  int
	relief int
	report time.Time
	// k is the place in d.idx of the last leg that the pass looked at.
	k int
	// stuck is the airport where the crew is after the day cancelled a leg
	// under it; "" while the crew is where its next leg begins.
	stuck string
	// extra is the ferries that the present crew has flown.
	extra []crew.Leg
	// staffed says the roster gave the duty a crew, or the plan has no
	// roster.
	staffed bool
}

// acRun is one aircraft as the pass works it.
type acRun struct {
	name string
	// at is the airport where it is; "" before its first leg of the day.
	at string
	// in is the minute at which it came in, and sched is the scheduled
	// arrival of the leg that it flew last; -1 when there is none.
	in, sched int
	prev      world.Flight
	// line is the line of the leg that it flew last, and onLine says it is
	// where that line has it.
	line   string
	onLine bool
	// crew is the duty whose crew is with the aircraft, where a leg of
	// that duty did not fly, and crewAt is the minute at which that leg
	// was to leave: the crew is at the aircraft from then.
	crew   *dutyRun
	crewAt int
}

// event is one leg or one ferry in the order that the pass works them.
type event struct {
	f     world.Flight
	ferry *Ferry
	line  string
	duty  *dutyRun
	k     int
	at    int // the minute it is sorted by
	rank  int // a ferry before the leg that it is for
	key   string
	// prevArr is the scheduled arrival of the leg before this one on its
	// line; -1 for the line's first leg.
	prevArr int
	// left says the leg's time of departure was before the present when
	// the pass began.
	left bool
}

// tally is what one flight adds to the day's summary.
func (p *Plan) tally(pf *Flight, sign int) {
	if pf.LateAircraft > 0 {
		p.Summary.LateAircraft += sign
	}
	if pf.Extended && !pf.Over {
		p.Summary.Extended += sign
	}
	if pf.Reserve {
		p.Summary.Reserves += sign
	}
	if pf.Over || pf.ForCrew() {
		p.Summary.TimedOut += sign
	}
	if pf.Cancelled {
		p.Summary.Cancelled += sign
	}
}

// gone says a leg's time of departure is before the present.
func gone(f world.Flight, pf *Flight, now int) bool {
	return now >= 0 && f.DepMin+pf.DepDelay <= now
}

// work works a set of lines from the present: the aircraft, the crews and
// the legs still to come. now is the minute of the day, or -1 before the
// day. again says the lines were worked before: each leg still to come
// goes back to its own delay first, and the plan's own cancellations that
// the world has not heard are worked out again. The caller holds the
// lock, or is the only user of the plan.
func (p *Plan) work(m *world.Manifest, lineKeys []string, now int, again bool) {
	all, hubs := p.lines(m)
	staff := p.Staff
	var evs []event
	acs := map[string]*acRun{}
	ac := func(carrier, tail string) *acRun {
		k := lineKey(carrier, tail)
		a := acs[k]
		if a == nil {
			a = &acRun{name: tail, in: -1, sched: -1}
			if own := all[k]; len(own) > 0 {
				// An aircraft with no leg flown yet is where its own line
				// begins.
				a.at = own[0].From
			}
			acs[k] = a
		}
		return a
	}
	// What has left is settled once, from the day as it stands. A leg
	// that is late and still on the ground goes back to its own delay
	// below, and by that delay alone it would seem to have left.
	left := map[string]bool{}
	for _, lk := range lineKeys {
		for _, f := range all[lk] {
			if pf := p.Flights[Key(f)]; gone(f, pf, now) {
				left[Key(f)] = true
			}
		}
	}
	duties := map[string]*dutyRun{}
	legAt := map[string]int{}
	// The reserves that took a duty over at a ferry that has left.
	ferried := map[string]int{}
	for _, lk := range lineKeys {
		for _, fe := range p.ferries[lk] {
			if fe.Reserve && fe.left(now) {
				ferried[fmt.Sprintf("%s/%d", fe.crewLine, fe.crewDuty)]++
			}
		}
	}
	for _, lk := range lineKeys {
		legs := all[lk]
		if len(legs) == 0 {
			continue
		}
		for _, f := range legs {
			pf := p.Flights[Key(f)]
			p.tally(pf, -1)
			if !again || left[Key(f)] {
				continue
			}
			// Back to the leg's own fate: what the carrier, the slot and a
			// reserve called by hand did to it, without the chain. On a
			// recorded day that is the record, and what was added to it.
			// The plan calls the reserves again as the line is worked. A
			// reserve that a seat called by hand, in a world with no
			// roster, stands. Until 23 December 2026 every reserve of such
			// a world stood: one that the plan had called at the hub, or
			// had positioned, kept its 90 minutes when the plan worked the
			// line again and no longer needed it.
			pf.Reserve = pf.ByHand && staff == nil
			pf.LateAircraft, pf.Extended, pf.Over = 0, false, false
			pf.DepDelay, pf.ArrDelay = p.standing(f, pf)
			if pf.own() && !p.released[Key(f)] {
				pf.Cancelled, pf.Reason, pf.Code = false, "", ""
			}
		}
		// The duties as scheduled, and a crew for each that has not begun.
		for n, d := range p.cut(legs) {
			dr := &dutyRun{line: lk, legs: legs, d: d, n: n + 1, k: -1, staffed: true,
				report: p.at(legs[d.idx[0]].DepMin).Add(-ReportLead)}
			duties[fmt.Sprintf("%s/%d", lk, n+1)] = dr
			kept := ferried[fmt.Sprintf("%s/%d", lk, n+1)]
			begun := false
			for k, i := range d.idx {
				f := legs[i]
				pf := p.Flights[Key(f)]
				pf.Duty = n + 1
				if left[Key(f)] {
					begun = true
					if pf.Reserve && !pf.Cancelled {
						kept++
					}
				}
				at := f.DepMin
				legAt[Key(f)] = at
				prevArr := -1
				if i > 0 {
					prevArr = legs[i-1].ArrMin
				}
				evs = append(evs, event{f: f, line: lk, duty: dr, k: k, at: at, rank: 1, key: Key(f), prevArr: prevArr, left: left[Key(f)]})
			}
			if !again {
				p.dutiesCut++
			}
			if staff == nil {
				continue
			}
			sched := p.ref(legs, d.idx, n+1, 0, d.long, asScheduled, dr.report)
			if again {
				// The reserves that the plan called for legs still to come
				// go back on call, and the crews they relieved go back on
				// the duty.
				staff.Rewind(sched, kept)
			}
			if begun {
				continue
			}
			ok, reason := staff.Assign(sched)
			dr.staffed = ok
			if ok || p.Replay {
				continue
			}
			for _, i := range d.idx {
				if pf := p.Flights[Key(legs[i])]; !pf.Cancelled {
					pf.Cancelled, pf.Code, pf.Reason = true, "A", reasonCrew+": "+reason
				}
			}
		}
		for _, fe := range p.ferries[lk] {
			evs = append(evs, event{ferry: fe, line: lk, at: fe.Dep, key: fe.Before + "/" + fe.Number})
		}
	}
	// A ferry is worked at the minute from which it can leave, and no
	// later than just before the leg that it is for: that leg waits for
	// it.
	for i := range evs {
		if fe := evs[i].ferry; fe != nil && fe.Before != "" {
			if b, ok := legAt[fe.Before]; ok && b < evs[i].at {
				evs[i].at = b
			}
		}
	}
	sort.SliceStable(evs, func(i, j int) bool {
		a, b := evs[i], evs[j]
		if a.at != b.at {
			return a.at < b.at
		}
		if a.ferry != nil && b.ferry == nil && a.ferry.Before == b.key {
			return true
		}
		if b.ferry != nil && a.ferry == nil && b.ferry.Before == a.key {
			return false
		}
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		return a.key < b.key
	})
	// A ferry whose aircraft has no crew with it yet waits for one: a leg
	// that is cancelled is still to come in the order, and the crew of
	// that leg is at the aircraft from the minute the leg was to leave.
	// The ferry is worked when that leg has been, or fails just before
	// the leg that it is for.
	waiting := map[*acRun][]*Ferry{}
	flush := func(a *acRun) {
		for _, fe := range waiting[a] {
			p.workFerry(fe, a, duties, hubs, now)
		}
		delete(waiting, a)
	}
	for _, ev := range evs {
		if fe := ev.ferry; fe != nil {
			a := ac(fe.Carrier, fe.Aircraft)
			if !fe.left(now) && a.crew == nil {
				waiting[a] = append(waiting[a], fe)
				continue
			}
			p.workFerry(fe, a, duties, hubs, now)
			continue
		}
		a := ac(ev.f.Carrier, p.aircraft(ev.f))
		for _, fe := range waiting[a] {
			if fe.Before == ev.key {
				flush(a)
				break
			}
		}
		p.workLeg(ev, a, hubs, now)
		if a.crew != nil && len(waiting[a]) > 0 {
			flush(a)
		}
	}
	for a := range waiting {
		flush(a)
	}
	for _, lk := range lineKeys {
		for _, f := range all[lk] {
			p.tally(p.Flights[Key(f)], +1)
		}
	}
}

// stay leaves an aircraft and a crew where a leg that did not fly began.
func stay(a *acRun, dr *dutyRun, f world.Flight) {
	a.onLine = false
	if a.at != f.From {
		// The aircraft was not here either: the crew waits without it.
		if dr.stuck == "" {
			dr.stuck = f.From
		}
		return
	}
	if dr.stuck == "" {
		dr.stuck = f.From
	}
	if dr.stuck == f.From {
		a.crew, a.crewAt = dr, f.DepMin
	}
}

// flew moves an aircraft and a crew with a leg that left.
func flew(a *acRun, dr *dutyRun, f world.Flight, pf *Flight, line string) {
	a.at, a.in, a.sched, a.prev = f.To, f.ArrMin+pf.ArrDelay, f.ArrMin, f
	a.line, a.onLine, a.crew = line, true, nil
	dr.stuck = ""
}

// workLeg works one leg of a line: the aircraft, then the crew.
func (p *Plan) workLeg(ev event, a *acRun, hubs map[string]string, now int) {
	f, dr, k := ev.f, ev.duty, ev.k
	key := Key(f)
	pf := p.Flights[key]
	defer func() { dr.k = k }()
	// The schedule's own gap: the aircraft that flew the line's last leg
	// is where the line's next leg begins, however the 2 legs join.
	if a.onLine && a.line == ev.line && a.at != f.From {
		a.at = f.From
	}
	if a.at == "" {
		a.at = f.From
	}
	switch {
	case pf.Cancelled && p.rec[key].Cancelled:
		// The record cancelled it and has the aircraft at its next leg.
		// The chain of a late aircraft does not pass a leg that did not
		// fly.
		if a.at == f.From {
			a.at, a.in, a.sched, a.line, a.onLine = f.To, -1, -1, ev.line, true
		}
		return
	case pf.Cancelled:
		// The day cancelled it: a seat, the operations centre, an airport
		// that closed, or the plan with the world told.
		stay(a, dr, f)
		return
	case ev.left:
		if pf.Reserve {
			dr.start, dr.relief, dr.extra = k, dr.relief+1, nil
			dr.report = p.at(f.DepMin + pf.DepDelay).Add(-ReportLead)
		}
		flew(a, dr, f, pf, ev.line)
		return
	}
	if a.at != f.From {
		pf.Cancelled, pf.Code = true, "A"
		pf.Reason = fmt.Sprintf("%s: %s is at %s", reasonNoAircraft, a.name, a.at)
		stay(a, dr, f)
		return
	}
	// A departure cannot leave before the aircraft has arrived and turned.
	// The turn is the type's minimum for the carrier, and never more than
	// the time the schedule itself gave the departure after the leg before
	// it on its line: a schedule that plans a turn is taken to know its
	// own ground operation. What the schedule gave beyond the minimum is
	// the slack that absorbs a late arrival. The record's own turn counts
	// only for the aircraft that flew the leg before.
	turn := MinTurnMin
	if p.MinTurn != nil {
		turn = p.MinTurn(f)
	}
	if ev.prevArr >= 0 && f.DepMin-ev.prevArr < turn {
		turn = max(f.DepMin-ev.prevArr, 0)
	}
	if a.sched >= 0 && a.line == ev.line {
		turn = p.recordedTurn(a.prev, f, turn)
	}
	if dep := f.DepMin + pf.DepDelay; a.in >= 0 && a.in+turn > dep {
		late := a.in + turn - dep
		pf.LateAircraft = late
		pf.DepDelay += late
		pf.ArrDelay += late
	}
	// The crew: at the station, and within the limits at the day's times.
	// With a roster, the check uses the named crew's own history.
	staff := p.Staff
	if pf.ByHand && staff == nil {
		// A seat called a reserve crew for this leg by hand: that crew
		// flies it and the rest of the duty.
		pf.Reserve = true
		dr.start, dr.relief, dr.extra, dr.stuck = k, dr.relief+1, nil, ""
		dr.report = p.at(f.DepMin + pf.DepDelay).Add(-ReportLead)
		flew(a, dr, f, pf, ev.line)
		return
	}
	check := func(times int) crew.Verdict {
		r := p.ref(dr.legs, dr.d.idx[dr.start:k+1], dr.n, dr.relief, dr.d.long, times, dr.report)
		r.Duty.Legs = append(r.Duty.Legs, dr.extra...)
		switch {
		case staff != nil:
			return staff.Check(r)
		case !dr.d.long:
			return r.Duty.Check()
		}
		return crew.Verdict{Legal: true}
	}
	away := dr.stuck != "" && dr.stuck != f.From
	var v crew.Verdict
	enforce := !p.Replay
	if away {
		v = crew.Verdict{Reason: "the crew is at " + dr.stuck}
		enforce = true
	} else {
		v = check(asFlown)
		if !v.Legal && p.Replay && p.changed(dr.legs, dr.d.idx[dr.start:k+1]) {
			// A change to a recorded day made this duty later. It is held
			// to the limits when the record's own times kept them.
			enforce = check(asRecorded).Legal
			// The roster keeps the last check's verdict for the reserves.
			v = check(asFlown)
		}
	}
	switch {
	case v.Legal && v.Extended:
		pf.Extended = true
	case !v.Legal && enforce:
		if p.relieve(ev, pf, hubs, away) {
			break
		}
		pf.Cancelled, pf.Code = true, "A"
		if away {
			pf.Reason = reasonCrew + ": " + v.Reason
		} else {
			pf.Reason = reasonCrew + " duty limit: " + v.Reason
		}
		stay(a, dr, f)
		return
	case !v.Legal:
		// The record flew it over the limits, and the plan says so.
		pf.Extended, pf.Over = true, true
	}
	flew(a, dr, f, pf, ev.line)
}

// relieve finds another crew for the rest of a duty from one leg: a crew
// that was positioned for the leg, or a reserve on call at the station.
// The leg waits for the crew. whole says nobody of the scheduled crew is
// at the station.
func (p *Plan) relieve(ev event, pf *Flight, hubs map[string]string, whole bool) bool {
	f, dr, k := ev.f, ev.duty, ev.k
	staff := p.Staff
	take := func(wait int, report time.Time, ask func(DutyRef) bool) bool {
		pf.DepDelay += wait
		pf.ArrDelay += wait
		r := p.ref(dr.legs, dr.d.idx[k:], dr.n, dr.relief+1, dr.d.long, asFlown, report)
		r.Whole = whole
		if !ask(r) {
			pf.DepDelay -= wait
			pf.ArrDelay -= wait
			return false
		}
		pf.Reserve = true
		dr.start, dr.relief, dr.report, dr.extra, dr.stuck = k, dr.relief+1, report, nil, ""
		return true
	}
	if pos := p.posn[Key(f)]; pos != nil {
		pos.Used, pos.Failed = false, ""
		pg := p.Flights[Key(pos.On)]
		switch {
		case pg == nil || pg.Cancelled:
			pos.Failed = "the flight that the crew was to ride is cancelled"
		default:
			pos.Arrives = pos.On.ArrMin + pg.ArrDelay
			wait := max(0, pos.Arrives+PositionConnect-(f.DepMin+pf.DepDelay))
			report := p.at(pos.On.DepMin + pg.DepDelay).Add(-ReportLead)
			ok := take(wait, report, func(r DutyRef) bool {
				if staff != nil {
					return staff.Position(r, pos.Base)
				}
				return hubs[f.Carrier] == pos.Base
			})
			if ok {
				pos.Used = true
				return true
			}
			pos.Failed = "no reserve at " + pos.Base + " can fly the rest of the duty"
		}
	}
	// A reserve crew reports for the rest of the duty, and the flight
	// waits for the callout.
	report := p.at(f.DepMin + pf.DepDelay + ReserveCall).Add(-ReportLead)
	return take(ReserveCall, report, func(r DutyRef) bool {
		if staff != nil {
			return staff.Reserve(r, f.From)
		}
		return hubs[f.Carrier] == f.From
	})
}

// left says a ferry flew and its time of departure is before the present.
func (fe *Ferry) left(now int) bool {
	return now >= 0 && fe.Failed == "" && fe.Out > 0 && fe.Out <= now
}

// flownRef describes a duty to the roster as a crew has flown it up to
// the last leg that the pass worked, with other legs added: the ferries.
// A crew that is not the present one has flown none of the line's legs.
func (p *Plan) flownRef(dr *dutyRun, relief int, report time.Time, more []crew.Leg) DutyRef {
	var r DutyRef
	if relief == dr.relief && dr.start < len(dr.d.idx) && dr.k >= dr.start {
		r = p.ref(dr.legs, dr.d.idx[dr.start:dr.k+1], dr.n, relief, dr.d.long, asFlown, report)
	} else {
		r = p.ref(dr.legs, dr.d.idx[:1], dr.n, relief, dr.d.long, asFlown, report)
		r.Duty.Legs = nil
	}
	r.Duty.Legs = append(r.Duty.Legs, more...)
	return r
}

// workFerry works one ferry: the aircraft must be at its origin, and the
// crew that is with the aircraft flies it. That crew is the crew of the
// leg that did not fly. When that crew cannot fly it within the limits, a
// reserve at the station takes the duty over from the ferry.
func (p *Plan) workFerry(fe *Ferry, a *acRun, duties map[string]*dutyRun, hubs map[string]string, now int) {
	leg := func() crew.Leg {
		return crew.Leg{Flight: fe.Carrier + fe.Number, Depart: p.at(fe.Out), Arrive: p.at(fe.In)}
	}
	land := func(dr *dutyRun) {
		a.at, a.in, a.sched, a.onLine, a.crew = fe.To, fe.In, -1, false, dr
		dr.stuck = fe.To
	}
	if fe.left(now) {
		// It left.
		dr := duties[fmt.Sprintf("%s/%d", fe.crewLine, fe.crewDuty)]
		if dr == nil {
			a.at, a.in, a.sched, a.onLine, a.crew = fe.To, fe.In, -1, false, nil
			return
		}
		if fe.Reserve {
			dr.start, dr.relief, dr.extra = dr.k+1, dr.relief+1, nil
			dr.report = p.at(fe.Out).Add(-ReportLead)
		}
		dr.extra = append(dr.extra, leg())
		land(dr)
		return
	}
	fe.Out, fe.In, fe.Failed, fe.Reserve = 0, 0, "", false
	if a.at != fe.From {
		fe.Failed = fmt.Sprintf("%s is at %s", a.name, a.at)
		return
	}
	dr := a.crew
	if dr == nil || !dr.staffed {
		fe.Failed = "no crew is with " + a.name + " at " + fe.From
		return
	}
	// It leaves when it can, when the aircraft has turned, and when the
	// crew is at the aircraft: from the minute its own leg was to leave.
	fe.Out = max(fe.Dep, now+1, a.crewAt)
	if a.in >= 0 {
		fe.Out = max(fe.Out, a.in+FerryTurn)
	}
	fe.In = fe.Out + fe.Block
	fe.crewLine, fe.crewDuty = dr.line, dr.n
	staff := p.Staff
	// The crew's duty as it stands, with the ferry in it.
	var v crew.Verdict
	r := p.flownRef(dr, dr.relief, dr.report, append(append([]crew.Leg(nil), dr.extra...), leg()))
	switch {
	case staff != nil:
		v = staff.Check(r)
	case !dr.d.long:
		v = r.Duty.Check()
	default:
		v.Legal = true
	}
	if v.Legal {
		dr.extra = append(dr.extra, leg())
		land(dr)
		return
	}
	// A reserve at the station takes the duty over, and the ferry waits
	// for the callout.
	fe.Out += ReserveCall
	fe.In += ReserveCall
	report := p.at(fe.Out).Add(-ReportLead)
	rr := p.flownRef(dr, dr.relief+1, report, []crew.Leg{leg()})
	answered := false
	if staff != nil {
		answered = staff.Reserve(rr, fe.From)
	} else {
		answered = hubs[fe.Carrier] == fe.From
	}
	if !answered {
		fe.Out, fe.In = 0, 0
		fe.Failed = "the crew at " + fe.From + " cannot fly it: " + v.Reason
		return
	}
	fe.Reserve = true
	dr.start, dr.relief, dr.report, dr.extra = dr.k+1, dr.relief+1, report, []crew.Leg{leg()}
	land(dr)
}

// rework works the lines that are joined with one line again, and returns
// the legs whose fate changed. The caller holds the lock.
func (p *Plan) rework(m *world.Manifest, line string, now int) []world.Flight {
	all, _ := p.lines(m)
	group := p.group(line)
	before := map[string]Flight{}
	for _, lk := range group {
		for _, f := range all[lk] {
			if pf := p.Flights[Key(f)]; pf != nil {
				before[Key(f)] = *pf
			}
		}
	}
	p.work(m, group, now, true)
	p.Summary.Duties = p.dutiesCut + p.Summary.Reserves
	var changed []world.Flight
	for _, lk := range group {
		for _, f := range all[lk] {
			pf := p.Flights[Key(f)]
			if pf == nil {
				continue
			}
			b := before[Key(f)]
			if b.DepDelay != pf.DepDelay || p.landsLater(f, b, pf) || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve || b.Reason != pf.Reason {
				changed = append(changed, f)
			}
		}
	}
	return changed
}

// typeOf is the type of an aircraft: the equipment of the first leg that
// the schedule gives it.
func typeOf(all map[string][]world.Flight, carrier, tail string) string {
	if legs := all[lineKey(carrier, tail)]; len(legs) > 0 {
		return legs[0].Equipment
	}
	return ""
}

// Swap gives 2 aircraft of one carrier each other's legs from the present:
// each leg that a was to fly and that has not left is b's, and each of b's
// is a's. The crews stay with their legs. The 2 aircraft must be of one
// type: the crews are qualified on it, and the cabin that was sold is the
// cabin that flies. Swap does not ask where the aircraft are. An aircraft
// that is not where its new leg begins does not fly that leg, and the
// plan says so. It returns the legs whose fate changed.
func (p *Plan) Swap(m *world.Manifest, carrier, a, b string, now int) ([]world.Flight, error) {
	if p == nil {
		return nil, fmt.Errorf("the day has no plan")
	}
	p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.swap(m, carrier, a, b, now)
}

// swap is Swap with the lock held.
func (p *Plan) swap(m *world.Manifest, carrier, a, b string, now int) ([]world.Flight, error) {
	all, _ := p.lines(m)
	if a == b {
		return nil, fmt.Errorf("%s is 1 aircraft", a)
	}
	for _, t := range []string{a, b} {
		if len(all[lineKey(carrier, t)]) == 0 {
			return nil, fmt.Errorf("%s has no aircraft %s today", carrier, t)
		}
	}
	if ta, tb := typeOf(all, carrier, a), typeOf(all, carrier, b); ta != tb {
		return nil, fmt.Errorf("%s is a %s and %s is a %s: a swap needs 2 aircraft of 1 type", a, ta, b, tb)
	}
	if p.ac == nil {
		p.ac, p.acLine = map[string]string{}, map[string]string{}
	}
	// Every leg that is a's or b's now: their own lines, and the legs that
	// an earlier swap gave them.
	seen := map[string]bool{}
	var legs []world.Flight
	add := func(lk string) {
		for _, f := range all[lk] {
			if !seen[Key(f)] {
				seen[Key(f)] = true
				legs = append(legs, f)
			}
		}
	}
	add(lineKey(carrier, a))
	add(lineKey(carrier, b))
	for key := range p.ac {
		if lk := p.acLine[key]; strings.HasPrefix(lk, carrier+"/") {
			add(lk)
		}
	}
	moved := 0
	for _, f := range legs {
		key := Key(f)
		pf := p.Flights[key]
		if pf == nil || gone(f, pf, now) || (pf.Cancelled && !pf.own()) || (pf.Cancelled && p.released[key]) {
			continue
		}
		to := ""
		switch p.aircraft(f) {
		case a:
			to = b
		case b:
			to = a
		default:
			continue
		}
		moved++
		if to == f.Tail {
			delete(p.ac, key)
			delete(p.acLine, key)
		} else {
			p.ac[key], p.acLine[key] = to, lineKey(f.Carrier, f.Tail)
		}
	}
	if moved == 0 {
		return nil, fmt.Errorf("%s and %s have no legs still to fly", a, b)
	}
	// The 2 lines are worked together, and with whatever an earlier swap
	// joined them to. The group is taken after the change and must hold
	// both lines, also when the swap undid the only link between them.
	group := map[string]bool{}
	for _, lk := range append(p.group(lineKey(carrier, a)), p.group(lineKey(carrier, b))...) {
		group[lk] = true
	}
	before := map[string]Flight{}
	var keys []string
	for lk := range group {
		keys = append(keys, lk)
		for _, f := range all[lk] {
			if pf := p.Flights[Key(f)]; pf != nil {
				before[Key(f)] = *pf
			}
		}
	}
	sort.Strings(keys)
	p.work(m, keys, now, true)
	p.Summary.Duties = p.dutiesCut + p.Summary.Reserves
	var changed []world.Flight
	for _, lk := range keys {
		for _, f := range all[lk] {
			pf := p.Flights[Key(f)]
			b := before[Key(f)]
			if b.DepDelay != pf.DepDelay || p.landsLater(f, b, pf) || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve || b.Reason != pf.Reason {
				changed = append(changed, f)
			}
		}
	}
	return changed, nil
}

// AddFerry adds a positioning flight for an aircraft and works its lines
// again. The ferry leaves at dep or later, from where the aircraft is. It
// returns the ferry as the plan has it, with the reason when it does not
// fly, and the legs whose fate changed.
func (p *Plan) AddFerry(m *world.Manifest, fe Ferry, now int) (Ferry, []world.Flight) {
	if p == nil {
		return fe, nil
	}
	p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.addFerry(m, fe, now)
}

// addFerry is AddFerry with the lock held.
func (p *Plan) addFerry(m *world.Manifest, fe Ferry, now int) (Ferry, []world.Flight) {
	if p.ferries == nil {
		p.ferries = map[string][]*Ferry{}
	}
	lk := lineKey(fe.Carrier, fe.Aircraft)
	p.ferrySeq++
	if fe.Number == "" {
		fe.Number = fmt.Sprintf("%d", 9000+p.ferrySeq%1000)
	}
	f := fe
	p.ferries[lk] = append(p.ferries[lk], &f)
	changed := p.rework(m, lk, now)
	if f.Failed != "" {
		// A ferry that cannot fly is not kept: the next change to the day
		// would try it again.
		list := p.ferries[lk]
		p.ferries[lk] = list[:len(list)-1]
		changed = p.rework(m, lk, now)
	}
	return f, changed
}

// removeFerry takes a ferry that has not left out of the day, and works
// its lines again. The caller holds the lock.
func (p *Plan) removeFerry(m *world.Manifest, carrier, aircraft, number string, now int) {
	lk := lineKey(carrier, aircraft)
	list := p.ferries[lk]
	for i, fe := range list {
		if fe.Number == number && !fe.left(now) {
			p.ferries[lk] = append(list[:i:i], list[i+1:]...)
			p.rework(m, lk, now)
			return
		}
	}
}

// Ferries is the day's positioning flights for a carrier.
func (p *Plan) Ferries(carrier string) []Ferry {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []Ferry
	for lk, list := range p.ferries {
		if !strings.HasPrefix(lk, carrier+"/") {
			continue
		}
		for _, fe := range list {
			out = append(out, *fe)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Out != out[j].Out {
			return out[i].Out < out[j].Out
		}
		return out[i].Number < out[j].Number
	})
	return out
}

// Position sends a reserve crew from a crew base to the station of a leg,
// on a flight that goes there, and works the leg's line again. The crew
// takes the leg only when the leg's own crew cannot fly it. It returns
// the positioning as the plan has it and the legs whose fate changed.
func (p *Plan) Position(m *world.Manifest, f world.Flight, base string, on world.Flight, now int) (Positioning, []world.Flight) {
	if p == nil {
		return Positioning{}, nil
	}
	p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.position(m, f, base, on, now)
}

// position is Position with the lock held.
func (p *Plan) position(m *world.Manifest, f world.Flight, base string, on world.Flight, now int) (Positioning, []world.Flight) {
	if p.posn == nil {
		p.posn = map[string]*Positioning{}
	}
	pos := &Positioning{Base: base, On: on}
	p.posn[Key(f)] = pos
	changed := p.rework(m, lineKey(f.Carrier, f.Tail), now)
	if !pos.Used {
		delete(p.posn, Key(f))
		if pos.Failed == "" {
			pos.Failed = "the leg's own crew can fly it"
		}
	}
	return *pos, changed
}

// Positioned is the positioning of a crew for a leg, when the plan has
// one.
func (p *Plan) Positioned(f world.Flight) (Positioning, bool) {
	if p == nil {
		return Positioning{}, false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	pos, ok := p.posn[Key(f)]
	if !ok {
		return Positioning{}, false
	}
	return *pos, true
}

// Tail is one aircraft of a carrier as the day has it at the present.
type Tail struct {
	Tail string `json:"tail"`
	Type string `json:"type"`
	// At is the airport where it is, or where it lands when it is in the
	// air, and Since is the minute at which it came in or will.
	At    string `json:"at"`
	Since int    `json:"since"`
	// Airborne says it has left and not yet landed.
	Airborne bool `json:"airborne,omitempty"`
	// Next is the legs that it is still to fly, in order. Stranded is the
	// legs that it was to fly and cannot reach.
	Next     []world.Flight `json:"-"`
	Stranded []world.Flight `json:"-"`
	// Idle is the minute from which it has no more legs today; -1 when it
	// has legs to come.
	Idle int `json:"idle"`
}

// Fleet is where each aircraft of a carrier is at the present, and what
// it is still to fly.
func (p *Plan) Fleet(m *world.Manifest, carrier string, now int) []Tail {
	if p == nil {
		return nil
	}
	p.lines(m)
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.fleet(m, carrier, now)
}

// fleet is Fleet with the lock held.
func (p *Plan) fleet(m *world.Manifest, carrier string, now int) []Tail {
	all, _ := p.lines(m)
	type item struct {
		f     world.Flight
		ferry *Ferry
		at    int
	}
	by := map[string][]item{}
	var tails []string
	for lk, legs := range all {
		if !strings.HasPrefix(lk, carrier+"/") {
			continue
		}
		tails = append(tails, lk[len(carrier)+1:])
		for _, f := range legs {
			a := p.aircraft(f)
			by[a] = append(by[a], item{f: f, at: f.DepMin})
		}
		for _, fe := range p.ferries[lk] {
			by[fe.Aircraft] = append(by[fe.Aircraft], item{ferry: fe, at: fe.Out})
		}
	}
	sort.Strings(tails)
	out := make([]Tail, 0, len(tails))
	for _, name := range tails {
		t := Tail{Tail: name, Type: typeOf(all, carrier, name), Idle: -1, Since: -1}
		if own := all[lineKey(carrier, name)]; len(own) > 0 {
			t.At = own[0].From
		}
		items := by[name]
		sort.SliceStable(items, func(i, j int) bool { return items[i].at < items[j].at })
		// The aircraft is followed as the pass follows it, up to the next
		// leg that it is to fly: a leg that left moves it, a leg that the
		// day cancelled leaves it, and a gap in its line's own legs is
		// taken for a positioning that the schedule does not have.
		onLine, last := false, ""
		for _, it := range items {
			if fe := it.ferry; fe != nil {
				if fe.left(now) {
					t.At, t.Since, t.Airborne = fe.To, fe.In, fe.In > now
					onLine = false
				}
				continue
			}
			f := it.f
			pf := p.Flights[Key(f)]
			if pf == nil {
				continue
			}
			left := gone(f, pf, now)
			if !pf.Cancelled && !left {
				t.Next = append(t.Next, f)
				continue
			}
			if pf.NoAircraft() && !left {
				t.Stranded = append(t.Stranded, f)
			}
			if len(t.Next) > 0 {
				// After its next leg the aircraft is where that leg and
				// the ones after it take it.
				continue
			}
			line := lineKey(f.Carrier, f.Tail)
			if onLine && last == line && t.At != f.From {
				t.At, t.Airborne = f.From, false
			}
			switch {
			case pf.Cancelled && p.rec[Key(f)].Cancelled:
				if t.At == f.From {
					t.At, onLine, last = f.To, true, line
				}
			case pf.Cancelled:
				onLine = false
			default:
				t.At, t.Since = f.To, f.ArrMin+pf.ArrDelay
				t.Airborne = t.Since > now
				onLine, last = true, line
			}
		}
		if len(t.Next) == 0 {
			t.Idle = max(t.Since, 0)
		}
		out = append(out, t)
	}
	return out
}
