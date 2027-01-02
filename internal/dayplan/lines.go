package dayplan

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/laws"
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
	// FerryWait is the longest that a ferry at a crew base waits, after
	// the callout, for reserve pilots who have had their rest.
	FerryWait = 8 * 60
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
	// Callout says reserve pilots were called for it, and CalledAt is the
	// minute of the call. The minute stands when the plan is made again.
	Callout  bool `json:"callout,omitempty"`
	CalledAt int  `json:"called_at,omitempty"`
	// Base and Ride are for an aircraft that has no crew with it and is
	// at no crew base: a crew from the crew base Base rides the flight
	// Ride to the aircraft, and the ferry leaves when that crew is there.
	Base string        `json:"base,omitempty"`
	Ride *world.Flight `json:"ride,omitempty"`
	// The duty whose crew flies it, and the stint of that duty: 0 while the
	// crew has not changed aircraft. own says the ferry has a crew of its
	// own, which the roster named for it.
	crewLine string
	crewDuty int
	crewPart int
	own      bool
	// rideIn is the minute at which the flight that the ferry's pilots
	// ride lands, as the ferry was last worked with it (rideAgain).
	rideIn int
}

// ferryDuty is the ferry as a duty of its own, for the reserve pilots
// that the roster names for it. It begins where the aircraft is. equipment
// and seats are the aircraft's, by which the roster knows the fleet that
// the pilots must fly.
func (p *Plan) ferryDuty(fe *Ferry, report time.Time, equipment string, seats int) DutyRef {
	n := 9000
	fmt.Sscanf(fe.Number, "%d", &n) //nolint:errcheck
	// A long ferry is flown as a long-haul leg is: with relief pilots.
	return DutyRef{Carrier: fe.Carrier, Tail: fe.Aircraft, N: n, From: fe.From, To: fe.To, Ends: fe.To, Equipment: equipment, Seats: seats, LongHaul: fe.Block >= LongHaulMin,
		Duty: crew.Duty{Rules: crew.Part117, Report: report, Release: Release,
			Legs: []crew.Leg{{Flight: fe.Carrier + fe.Number, Depart: p.at(fe.Out), Arrive: p.at(fe.In)}}}}
}

// ferryCrew names the pilots of a ferry's own in a refusal of the crew
// member's machine.
const ferryCrew = "the reserve crew"

// ownCrew gives a ferry a crew of its own, when no crew is with the
// aircraft: reserves at the crew base where the aircraft is, after their
// callout, or a crew that rides a flight from a crew base to the
// aircraft. It sets when the ferry leaves. It returns nil when a crew
// flies the ferry, and else the refusal of the crew member's machine.
//
// A crew is at an aircraft because a leg brought it there, or because the
// aircraft is at the crew's base. Until 1 January 2027 the plan had pilots
// of the crew base at an aircraft that stood the night at a station that
// is no crew base, from 0600, with the words "the airline sent pilots when
// the day before ended". No leg carried them: 2 live worlds showed it
// after their first midnight as breaches of L4. Those pilots ride a flight
// to the aircraft, as the pilots of each other ferry from such a station
// do, and with no such flight the ferry has no crew.
func (p *Plan) ownCrew(fe *Ferry, a *acRun, hubs map[string]string, now int) error {
	staff := p.Staff
	out := max(fe.Dep, now, a.hold)
	if a.in >= 0 {
		out = max(out, a.in+FerryTurn)
	}
	// try asks the roster for the pilots of a ferry that leaves at a
	// minute.
	try := func(out int, base string, report time.Time) bool {
		fe.Out, fe.In = out, out+fe.Block
		if staff != nil && !staff.Ferry(p.ferryDuty(fe, report, a.equipment, a.seats), base) {
			fe.Out, fe.In = 0, 0
			return false
		}
		return true
	}
	// The rule says from which minute the pilots can be with the aircraft,
	// or that none can come. The roster then names them.
	ready, refused := p.ownPilots(fe, hubs, now)
	if refused != nil {
		return refused
	}
	out = max(out, ready)
	if fe.Ride != nil && fe.Base != "" {
		pg := p.Flights[Key(*fe.Ride)]
		ride := fe.Ride.Carrier + shortNumber(fe.Ride.Number)
		fe.rideIn = ready - PositionConnect
		if !try(out, fe.Base, p.report(fe.Carrier, fe.Ride.DepMin+pg.DepDelay)) {
			return laws.CrewDay.Refuse(ferryCrew, laws.CrewReserve, laws.CrewCall, fmt.Sprintf("no reserve pilots at %s can ride %s and fly %s from %s at %s", fe.Base, ride, fe.Aircraft, fe.From, p.hhmm(fe.Carrier, out)))
		}
		// Pilots who were named before their report are on their way: the
		// plan made again after that hour keeps them. Until 31 December
		// 2026 a pass after the report found the hour passed, and the
		// pilots of the ferry were gone with no word.
		if !fe.Callout {
			fe.Callout, fe.CalledAt = true, max(now, 0)
		}
	} else {
		// Reserves on call at the base: the ferry waits for the callout,
		// and for pilots who have had their rest. At night the reserves
		// of the day before are in their rest, and those of the new day
		// are not yet on call. The roster is asked for each half hour.
		called := fe.called(now)
		ok := false
		for wait := 0; wait <= FerryWait && !ok; wait += 30 {
			ok = try(out+wait, fe.From, p.report(fe.Carrier, out+wait))
		}
		if !ok {
			return laws.CrewDay.Refuse(ferryCrew, laws.CrewReserve, laws.CrewCall, fmt.Sprintf("no reserve pilots at %s can fly %s from %s to %s", fe.From, fe.Aircraft, p.hhmm(fe.Carrier, out), p.hhmm(fe.Carrier, out+FerryWait)))
		}
		fe.Callout, fe.CalledAt = true, called
	}
	fe.own, fe.Reserve = true, true
	return nil
}

// called is the minute at which the reserve pilots of a ferry are called.
// The reserves are called 1 time, at the minute of the pass that first
// asks for them, and that minute stands. Each pass once counted the
// callout from its own present, and a ferry with reserve pilots left
// later each time the plan was made again.
func (fe *Ferry) called(now int) int {
	if fe.Callout {
		return fe.CalledAt
	}
	return max(now, 0)
}

// ownPilots is the rule for the pilots of a ferry's own: the first minute
// at which they can be with the aircraft, or the refusal of the crew
// member's machine when none can come. It has 3 cases. Pilots of a crew
// base ride a flight that the ferry names to the aircraft, and are there
// PositionConnect minutes after that flight lands, when the flight flies
// and its report has not passed. At a crew base the reserves are there
// ReserveCall minutes after their callout. At another station, with no
// flight named, no pilots come.
//
// It asks the roster for nobody and changes nothing. ownCrew asks it and
// then has the roster name the pilots. The problem of the desk that
// solves the day asks it too (ferryFrom): a plan that is only asked for
// names nobody.
func (p *Plan) ownPilots(fe *Ferry, hubs map[string]string, now int) (int, error) {
	staff := p.Staff
	isBase := func(station string) bool {
		if staff != nil {
			return staff.Base(fe.Carrier, fe.Aircraft, station)
		}
		return hubs[fe.Carrier] == station
	}
	switch {
	case fe.Ride != nil && fe.Base != "":
		pg := p.Flights[Key(*fe.Ride)]
		ride := fe.Ride.Carrier + shortNumber(fe.Ride.Number)
		send := laws.Sending{Who: ferryCrew, Aircraft: fe.Aircraft, At: fe.From, Base: fe.Base, NoBase: !isBase(fe.Base),
			Ride: ride, From: fe.Ride.From, To: fe.Ride.To, Cancelled: pg == nil || pg.Cancelled}
		if pg != nil {
			// The pilots report an hour before the flight that they ride.
			report := fe.Ride.DepMin + pg.DepDelay - int(ReportLead/time.Minute)
			send.Report, send.Now, send.Passed = p.hhmm(fe.Carrier, report), p.hhmm(fe.Carrier, max(now, 0)), !fe.Callout && report < now
		}
		if refused := send.Check(); refused != nil {
			return 0, refused
		}
		return p.landsAt(*fe.Ride, pg, fe.rideIn) + PositionConnect, nil
	case isBase(fe.From):
		return fe.called(now) + ReserveCall, nil
	}
	// The aircraft is at a station that is no crew base, and the ferry
	// names no flight that brings pilots to it.
	base := hubs[fe.Carrier]
	if staff != nil {
		base = staff.BaseFor(fe.Carrier, fe.Aircraft, fe.From)
	}
	return 0, laws.Sending{Who: ferryCrew, Aircraft: fe.Aircraft, At: fe.From, Base: base}.Check()
}

// crewWith is a crew that the pass left with an aircraft: the crew of a
// leg that did not fly, at the airport where the leg began, from the
// minute at which the leg was to leave. That crew flies a ferry of the
// aircraft (workFerry).
type crewWith struct {
	at   string
	from int
}

// noteCrew keeps the crew that the pass has with an aircraft, for the
// problem of the desk that solves the day. A duty that the roster gave no
// crew is not kept: no crew of it is there.
func (p *Plan) noteCrew(k string, a *acRun) {
	if a.crew == nil || !a.crew.staffed {
		return
	}
	w := crewWith{at: a.at, from: a.crewAt}
	list := p.with[k]
	if n := len(list); n > 0 && list[n-1] == w {
		return
	}
	if p.with == nil {
		p.with = map[string][]crewWith{}
	}
	p.with[k] = append(list, w)
}

// ferryFrom is the first minute at which an aircraft can leave the airport
// where it stands as a ferry, for the solver (recovery.Aircraft.FerryFrom).
// ok is false when no pilots can come to it. It is the rule by which the plan
// works a ferry, with nobody named. A crew that the pass left with the
// aircraft flies it, from the minute at which that crew's leg was to
// leave. With no such crew the pilots are of the ferry's own (ownPilots):
// reserves at a crew base after a callout at the present, or pilots who
// ride the first flight of rides that flies and whose report has not
// passed. ride is then that flight, and the minute is PositionConnect
// after it lands as the day has it. The caller holds the minute to the
// notice of a ferry.
//
// The roster is not asked. A ferry that the desk then asks for can leave
// later than this minute, when the reserves of the base are in their rest,
// or not fly, when the base has no reserve pilots for the type.
func (p *Plan) ferryFrom(carrier string, t Tail, hubs map[string]string, now int, rides func(tail, station string) []Ride) (from int, ride *world.Flight, ok bool) {
	for _, w := range p.with[lineKey(carrier, t.Tail)] {
		// The crew of this stand of the aircraft: of no stand at the
		// airport before it, and of none after its next leg.
		if w.at == t.At && (t.Since < 0 || w.from >= t.Since) && (len(t.Next) == 0 || w.from <= t.Next[0].DepMin) {
			return w.from, nil, true
		}
	}
	ask := Ferry{Carrier: carrier, Aircraft: t.Tail, From: t.At}
	if ready, refused := p.ownPilots(&ask, hubs, now); refused == nil {
		return ready, nil, true
	}
	if rides == nil {
		return 0, nil, false
	}
	for _, r := range rides(t.Tail, t.At) {
		on := r.On
		ask.Base, ask.Ride = r.Base, &on
		if ready, refused := p.ownPilots(&ask, hubs, now); refused == nil {
			return ready, &on, true
		}
	}
	return 0, nil, false
}

// askFerry asks for a ferry as a desk does. It asks first with no flight
// named: the crew that is with the aircraft flies it, or reserves of the
// crew base where it is. When that ferry does not fly, pilots from a crew
// base ride a flight to the aircraft. The desk tries the first RideTries
// flights of rides that fly. A flight that the plan holds cancelled is no
// ride, and is not 1 of the tries: the flights of the aircraft's own line
// to the station are the first in the list, and they have no aircraft.
// It returns the ferry as the plan has it, and the crew base of the pilots
// who ride, or "". The desk that mends a line and the desk that carries a
// plan of the solver out ask here. The caller holds the lock.
func (p *Plan) askFerry(m *world.Manifest, ask Ferry, now int, rides func() []Ride) (Ferry, string) {
	fe, _ := p.addFerry(m, ask, now)
	if fe.Failed == "" || rides == nil {
		return fe, ""
	}
	tried := 0
	for _, r := range rides() {
		if pg := p.Flights[Key(r.On)]; pg == nil || pg.Cancelled {
			continue
		}
		if tried++; tried > RideTries {
			break
		}
		on := r.On
		ask.Base, ask.Ride = r.Base, &on
		if fe, _ = p.addFerry(m, ask, now); fe.Failed == "" {
			return fe, r.Base
		}
	}
	return fe, ""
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
	// Lost says why a crew that the plan had given the leg does not come.
	// It is empty for a positioning that the plan never used, and when the
	// crew comes again.
	Lost string `json:"lost,omitempty"`
	// Reported says the crew had reported for the flight that it rides
	// when the plan last gave it the leg: the hour before that flight had
	// begun. Such a crew is on its way. The plan made again keeps it for
	// the leg, and no other leg of the pass has its members (riding, in
	// work). stands says so for the pass that is at work.
	Reported bool `json:"reported,omitempty"`
	stands   bool
	// Auto says the plan sent the crew by itself, for a leg at a station
	// that is no crew base whose duty has a position open (send). A seat
	// did not ask for it.
	Auto bool `json:"auto,omitempty"`
}

// partOpen says the roster has members on the duty of a leg who can fly
// it, and a position or more of the duty with no member who can: the
// position is open, or its member called in sick or is over a limit. A
// plan with no roster, and a roster that does not say, have no such duty.
func (p *Plan) partOpen(f world.Flight, dr *dutyRun) bool {
	roster, ok := p.Staff.(interface{ PartOpen(DutyRef) bool })
	return ok && roster.PartOpen(DutyRef{Carrier: f.Carrier, Tail: dr.tail, N: dr.n})
}

// send finds the flight that members of a crew base ride to the station
// of a leg whose duty has a position open, when the station is no crew
// base: no reserve is on call there. The flight is of the carrier and of
// the carrier that flies the leg, it leaves a crew base of the roster,
// its crew can still report for it, and it lands PositionConnect minutes
// or more before the leg leaves with a wait of MaxCrewWait at most. Of
// the flights for which the leg does not wait, the last that lands is
// taken: the members who ride have the shortest duty. With none, the
// first that lands after is taken, and the leg waits the least. It is
// nil when the day has no such flight. The caller holds the lock.
//
// Until 1 January 2027 a duty at such a station that lacked 1 member had
// no crew, and only a seat could position a whole crew for it.
func (p *Plan) send(f world.Flight, pf *Flight, dr *dutyRun, now int) *Positioning {
	p.rotMu.Lock()
	all := p.rotAll
	p.rotMu.Unlock()
	var best *world.Flight
	in, out := 0, f.DepMin+pf.DepDelay
	limit := out + MaxCrewWait
	for _, lk := range p.linesOf(all, f.Carrier) {
		legs := all[lk]
		// own is the place of the leg in the line, when the line is the
		// leg's own: the aircraft of the leg flies each later leg of the
		// line after the leg, and no crew for the leg comes on one.
		own := len(legs)
		for i := range legs {
			if Key(legs[i]) == Key(f) {
				own = i
			}
		}
		for i := range legs[:own] {
			g := &legs[i]
			if g.To != f.From || g.FlownBy() != f.FlownBy() {
				continue
			}
			pg := p.Flights[Key(*g)]
			if pg == nil || pg.Off || pg.Cancelled || g.DepMin+pg.DepDelay-int(ReportLead/time.Minute) < max(now, 0) {
				continue
			}
			at := g.ArrMin + pg.ArrDelay
			if at+PositionConnect > limit || !p.Staff.Base(f.Carrier, dr.tail, g.From) {
				continue
			}
			// early says the leg does not wait for the flight.
			early, was := at+PositionConnect <= out, best != nil && in+PositionConnect <= out
			switch {
			case best == nil, early && !was, early && was && at > in, !early && !was && at < in, early == was && at == in && Key(*g) < Key(*best):
				best, in = g, at
			}
		}
	}
	if best == nil {
		return nil
	}
	return &Positioning{Base: best.From, On: *best, Auto: true}
}

// flownAfter says the aircraft of a leg flies a flight after the leg: the
// flight is a later leg of the leg's line. Such a flight leaves when the
// leg has flown, and no crew for the leg comes on it. The caller holds the
// lock.
func (p *Plan) flownAfter(line string, f, g world.Flight) bool {
	p.rotMu.Lock()
	legs := p.rotAll[line]
	p.rotMu.Unlock()
	after := false
	for i := range legs {
		switch Key(legs[i]) {
		case Key(f):
			after = true
		case Key(g):
			return after
		}
	}
	return false
}

// landsAt is the minute at which a flight that a crew rides lands, as the
// pass at work knows it. A flight that the pass has put back to its own
// delay, and has not worked yet, has the minute that the pass before gave
// it (was) when that is later: the pass will give it that minute again, or
// another, and the leg of the crew is then worked again (rideAgain).
func (p *Plan) landsAt(g world.Flight, pg *Flight, was int) int {
	at := g.ArrMin + pg.ArrDelay
	if p.pend[Key(g)] && was > at {
		return was
	}
	return at
}

// rideAgain has the line of a leg worked again when the flight that the
// leg's crew rides does not land at the minute that the leg was worked
// with, or no longer flies. The plan works a leg when its own line is
// worked. The flight of the ride is on another line, which a later pass
// can change: a late crew, a late aircraft, a cancellation. The leg that
// waits for the crew is then worked again, as a leg whose crew comes off
// another aircraft is (follow). Until 1 January 2027 nothing looked at a
// positioning again when the line of its ride changed: the plan of a calm
// day of the gate's world had 2 members on a leg that left 6 hours before
// their ride did. cr is the duties of the schedule. The caller holds the
// lock.
func (p *Plan) rideAgain(cr *crewing, now int) {
	for key, pos := range p.posn {
		ref, ok := cr.of[key]
		if !ok || !pos.Used {
			continue
		}
		f := ref.d.legs[ref.k]
		if pf := p.Flights[key]; pf == nil || pf.Cancelled || away(f, pf, now) {
			continue
		}
		switch pg := p.Flights[Key(pos.On)]; {
		case pg == nil || pg.Cancelled:
			pos.Used, pos.Lost = false, "the flight that the crew was to ride is cancelled"
		case pos.On.ArrMin+pg.ArrDelay != pos.Arrives:
			pos.Arrives = pos.On.ArrMin + pg.ArrDelay
		default:
			continue
		}
		p.again(key)
	}
	// The pilots of a ferry who ride a flight to the aircraft: the same
	// look. The ferry is worked with its aircraft's line, and the flight
	// of the ride is on another line. Until 1 January 2027 a ferry kept
	// its time when that flight became late afterwards. On a calm day of
	// the default world a ferry left Bangkok at 1706 with 2 pilots who
	// were on a flight from Tokyo until 1806. The line is worked again by
	// a leg of it: a ferry on a line with no leg of the schedule is not
	// looked at again.
	for lk, list := range p.ferries {
		for _, fe := range list {
			if fe.Ride == nil || !fe.own || fe.Failed != "" || fe.left(now) {
				continue
			}
			if pg := p.Flights[Key(*fe.Ride)]; pg != nil && !pg.Cancelled && fe.Ride.ArrMin+pg.ArrDelay == fe.rideIn {
				continue
			}
			for _, g := range p.rotAll[lk] {
				if _, ok := cr.of[Key(g)]; ok {
					p.again(Key(g))
					break
				}
			}
		}
	}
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
		// A line is the legs that fly on the plan's day of the week. An
		// aircraft with no leg on the day has no line, and stands.
		day, od := p.rotDay, p.od
		p.rotOf, p.rotAll = m, rotations(m, func(f world.Flight) bool { return fliesOn(f, od.Date(f.Carrier, day)) })
		// The lines that had no leg on the day before: see checkOf.
		p.rested = map[string]bool{}
		if !day.IsZero() {
			before := rotations(m, func(f world.Flight) bool { return fliesOn(f, od.Date(f.Carrier, day.AddDate(0, 0, -1))) })
			for lk := range p.rotAll {
				if len(before[lk]) == 0 {
					p.rested[lk] = true
				}
			}
		}
		p.hubs = map[string]string{}
		for _, c := range m.Carriers {
			p.hubs[c.Designator] = c.Hub
		}
		p.mm = stationsOf(m, p.rotAll)
		p.cr = pair(p.rotAll, p.cut, p.scheduled)
	}
	return p.rotAll, p.hubs
}

// dutyRun is one stint of a duty as the pass works it: the legs that the
// duty's crew flies on 1 line. A duty whose crew does not change aircraft
// has 1 stint.
type dutyRun struct {
	// line and n are the duty's name: the line on which it begins and its
	// number on that line, from 1. tail is the aircraft of that line. legs
	// is all the legs of the duty, and d.idx their places.
	line, tail string
	duty       *crewDuty
	legs       []world.Flight
	d          cutDuty
	n          int
	// part is the stint's number in the duty, from 0, and lo and hi its
	// legs: the legs lo to hi-1 of the duty. joined says a stint that
	// begins with a change of aircraft has its crew from the handoff, and
	// in is the minute at which that crew is at the station; -1 when the
	// leg does not wait for it. land is that minute without the wait for a
	// gate of the flight that the crew comes off. why is the roster's
	// reason when the duty has no crew.
	//
	// The leg waits for its crew until in. The desk decides from land
	// whether the crew is too late: whether each crew keeps its aircraft,
	// whether a reserve is called, and whether the leg is cancelled. A
	// decision from in has no answer that stands where the aircraft of the
	// leg holds the gate that the crew's flight waits for. The leg that
	// waits holds the gate longer, the crew is later, and the desk has the
	// leg leave without it. The leg that leaves frees the gate, the crew is
	// then less late, and the desk has the leg wait.
	part, lo, hi int
	joined       bool
	in, land     int
	why          string
	// The pair, for a stint that begins with a change of aircraft (keep,
	// in pairing.go). home is the stint of the crew that came in on this
	// line's aircraft, mate the leg that that crew goes to on the other
	// aircraft, and ownDuty the duty that it flies when it keeps this one.
	// mateWants and mateFree are what the line of the mate says of that
	// leg. over is the stint that has the legs of this one when the crew
	// of home keeps its aircraft.
	home, over          *dutyRun
	mate                world.Flight
	ownDuty             *crewDuty
	mateWants, mateFree bool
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
	// offTail is the aircraft of the last leg or ferry that the present
	// crew flew, offAt the minute at which it came in, offName that leg in
	// words, and offLeg the leg when it is a leg of the schedule. offTail
	// is "" for a crew that has flown nothing.
	offTail, offName string
	offAt            int
	offLeg           world.Flight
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
	// where that line has it. last is the plan's key of that leg.
	line   string
	onLine bool
	last   string
	// crew is the duty whose crew is with the aircraft, where a leg of
	// that duty did not fly, and crewAt is the minute at which that leg
	// was to leave: the crew is at the aircraft from then.
	crew   *dutyRun
	crewAt int
	// equipment is the type of the aircraft and seats its seats, from the
	// first leg of its line.
	equipment string
	seats     int
	// night says the aircraft is where the day before left it, away from
	// where its line begins, and has not moved.
	night bool
	// The check (maint.go). days is the days that it has flown since its
	// last check, and done is the station where this day gave it the check.
	// since is the minute at which it came to where it is. was and waive
	// are of the night before, until it moves: see CheckState. hold is the
	// minute before which a ferry does not leave, because the check is not
	// done.
	carrier string
	days    int
	done    string
	since   int
	was     string
	waive   bool
	hold    int
	// mx is its defects (defects.go).
	mx mxRun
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
	// line; -1 for the line's first leg. prevKey is the plan's key of that
	// leg, and "" for the line's first leg.
	prevArr int
	prevKey string
	// passed is a leg or a ferry of the leg's aircraft that comes after the
	// leg in the order of the pass and has left: the aircraft has gone on
	// without the leg. crewGone is the same for the leg's crew: a later leg
	// of the leg's duty that has left. See gone-on, in work.
	passed, crewGone *wentOn
	// crewWas is the reason that the leg had before the pass, when the
	// plan could not crew it and the world has not heard.
	crewWas string
	// left says the leg's time of departure was before the present when
	// the pass began.
	left bool
	// crewAt is the airport where the crew of the leg is when an earlier
	// leg of its duty is worked after this one, because a recovery plan
	// holds that leg (heldTo): where the held leg begins. It is "" for a
	// leg that is worked in the order of its duty.
	crewAt string
}

// wentOn is a leg or a ferry that has left, for a leg that the pass works
// before it: its name, where it left and the minute at which it left.
type wentOn struct {
	// at is the time on the clock of the carrier's day, as 4 digits.
	name, from, at string
}

func (w *wentOn) String() string {
	return fmt.Sprintf("left %s at %s on %s", w.from, w.at, w.name)
}

// hhmm is a minute of the day on the clock of a carrier's day, as 4
// digits. A reason has this clock: a carrier whose day begins at another
// hour has the same words for the same day.
func (p *Plan) hhmm(carrier string, minute int) string {
	return p.clock(carrier, minute).Format("1504")
}

// tally is what one flight adds to the day's summary.
func (p *Plan) tally(pf *Flight, sign int) {
	if pf.Off {
		// The schedule does not have the flight on this day.
		return
	}
	if pf.LateAircraft > 0 {
		p.Summary.LateAircraft += sign
	}
	if pf.LateCrew > 0 && !pf.Cancelled {
		p.Summary.LateCrew += sign
	}
	if pf.Kept != "" && !pf.Cancelled {
		p.Summary.Kept += sign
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
	} else if pf.Queue > 0 || pf.Hold > 0 {
		p.Summary.Queued += sign
		p.Summary.QueueMin += sign * (pf.Queue + pf.Hold)
	}
	if pf.GateWait > 0 && !pf.Cancelled {
		p.Summary.GateWaits += sign
		p.Summary.GateWaitMin += sign * pf.GateWait
	}
	if pf.DeIce > 0 && !pf.Cancelled {
		p.Summary.DeIced += sign
		p.Summary.DeIceMin += sign * pf.DeIce
	}
	if pf.night() {
		p.Summary.Night += sign
	}
}

// heldTo is the minute to which a recovery plan holds a leg, and 0 when
// no plan holds it. A plan of the solver holds a flight to a minute, and
// the solver flies that flight at the place of that minute among the
// others: its aircraft can fly other legs first (recovery.FlightPlan.Held).
// The hold stands while the leg's own delay reaches it. A seat that gives
// the leg an earlier time takes the hold away.
func heldTo(f world.Flight, pf *Flight) int {
	if pf != nil && pf.HeldTo > 0 && f.DepMin+pf.Own >= pf.HeldTo {
		return pf.HeldTo
	}
	return 0
}

// workedAt is the minute at whose place the pass works a leg among the
// legs and the ferries of the day: its scheduled time, or the minute to
// which a recovery plan holds it. The solver and the plan of the day have
// 1 rule for the place of a held flight. Until 1 January 2027 the pass
// worked a held leg at the place of its scheduled time, before the legs
// that its aircraft flew first, and cancelled it for its aircraft.
func workedAt(f world.Flight, pf *Flight) int {
	return max(f.DepMin, heldTo(f, pf))
}

// gone says a leg's time of departure is before the present.
func gone(f world.Flight, pf *Flight, now int) bool {
	return pf.Left || (now >= 0 && f.DepMin+pf.DepDelay <= now)
}

// away says a leg has left its airport: the world has flown its departure,
// or its time is before the present. A cancelled leg has not left,
// whatever its time. The pass of the lines and a swap ask away, and not
// gone. Until 31 December 2026 they asked gone. A leg that the plan
// cancelled for its aircraft went back to its own delay, and when that
// time had passed the leg was taken for one that had left: the pass kept
// its reason, which named an airport that the aircraft had left, and a
// swap did not move it, so a swap that was tried and taken back left the
// leg with the other aircraft.
func away(f world.Flight, pf *Flight, now int) bool {
	return pf.Left || (!pf.Cancelled && gone(f, pf, now))
}

// work works a set of lines from the present: the aircraft, the crews and
// the legs still to come. now is the minute of the day, or -1 before the
// day. again says the lines were worked before: each leg still to come
// goes back to its own delay first, and the plan's own cancellations that
// the world has not heard are worked out again. The caller holds the
// lock, or is the only user of the plan.
func (p *Plan) work(m *world.Manifest, lineKeys []string, now int, again bool) {
	if again {
		p.dirty = true
	}
	all, hubs := p.lines(m)
	staff := p.Staff
	// The crews that the pass before left with the aircraft of these lines
	// are worked out again (noteCrew).
	for _, lk := range lineKeys {
		delete(p.with, lk)
	}
	var evs []event
	acs := map[string]*acRun{}
	ac := func(carrier, tail string) *acRun {
		k := lineKey(carrier, tail)
		a := acs[k]
		if a == nil {
			a = &acRun{name: tail, carrier: carrier, in: -1, sched: -1}
			if own := all[k]; len(own) > 0 {
				// An aircraft with no leg flown yet is where its own line
				// begins.
				a.at, a.equipment, a.seats = own[0].From, own[0].Equipment, own[0].Seats
			}
			if at, ok := p.starts[k]; ok {
				// The day before left it somewhere else.
				a.night = at != a.at
				a.at = at
			}
			c := p.checkOf(k, all[k])
			a.days, a.since, a.was, a.waive = c.Days, c.Since, c.Was, c.Waive
			p.beginDefects(a, c)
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
			if pf := p.Flights[Key(f)]; away(f, pf, now) {
				left[Key(f)] = true
			}
		}
	}
	// A leg of these lines has the reserve pilots of a base before a ferry
	// of these lines. The pilots that the roster named for a ferry that has
	// not left go back on call before the legs are worked, and the ferry
	// asks for them again at its turn: a ferry that waits for a crew is
	// worked after each leg. Until 31 December 2026 a ferry kept the pilots
	// that an earlier pass gave it. A pilot of a leg then called in sick,
	// no reserve was on call, and the leg was cancelled while a ferry of
	// its own aircraft, hours later, had the reserve.
	if again && staff != nil {
		for _, lk := range lineKeys {
			for _, fe := range p.ferries[lk] {
				if fe.own && !fe.left(now) {
					staff.Unassign(p.ferryDuty(fe, time.Time{}, "", 0))
					fe.own = false
				}
			}
		}
	}
	duties := map[string]*dutyRun{}
	legAt := map[string]int{}
	cr := p.crews(m)
	here := map[string]bool{}
	for _, lk := range lineKeys {
		here[lk] = true
	}
	// went says a leg of a duty has left: a leg of these lines as it was
	// settled above, and a leg of another line as that line has it.
	went := func(d *crewDuty, k int) bool {
		key := Key(d.legs[k])
		if here[d.on[k]] {
			return left[key]
		}
		return away(d.legs[k], p.Flights[key], now)
	}
	// ferried is the reserves that took a duty over at a ferry that has
	// left, in the stints of the duty from one of them: the ferries of
	// these lines, and of the lines of those stints.
	ferried := func(d *crewDuty, from int) int {
		if len(p.ferries) == 0 {
			return 0
		}
		n := 0
		count := func(lk string) {
			for _, fe := range p.ferries[lk] {
				if fe.Reserve && fe.left(now) && fe.crewLine == d.line && fe.crewDuty == d.n && (from == 0 || fe.crewPart >= from) {
					n++
				}
			}
		}
		for _, lk := range lineKeys {
			count(lk)
		}
		for _, st := range d.stints[from:] {
			if !here[st.line] {
				count(st.line)
			}
		}
		return n
	}
	// stand is the callouts in some legs of a duty that stand: the leg has
	// left with a reserve.
	stand := func(d *crewDuty, lo, hi int) (n int) {
		for k := lo; k < hi; k++ {
			if pf := p.Flights[Key(d.legs[k])]; went(d, k) && pf.Reserve && !pf.Cancelled {
				n++
			}
		}
		return n
	}
	// reserveWas says a leg of these lines that has not left had a reserve
	// crew, as the day stood before this pass.
	reserveWas := map[string]bool{}
	// riding is the callout in some legs of a duty that stands because a
	// positioned crew has reported for its ride: 1 or 0. The crew is on
	// its way to the station of the leg, and the roster holds its members
	// for the leg. Until 1 January 2027 each pass took the callout back
	// and asked the roster again at the turn of the leg: a leg that the
	// pass worked before it could have the members first, and the leg lost
	// a crew that was in the air to it.
	//
	// The roster keeps the first callouts of a duty (Rewind). The callout
	// of the positioned crew is the next after those that stand only when
	// no leg before it, still to leave, had a reserve crew: with such a
	// leg nothing stands here, and each callout is asked again.
	riding := func(d *crewDuty, lo, hi int) int {
		for k := lo; k < hi; k++ {
			key := Key(d.legs[k])
			if went(d, k) {
				continue
			}
			if pos := p.posn[key]; pos != nil && pos.Reported {
				pos.stands = true
				return 1
			}
			had := p.Flights[key].Reserve
			if here[d.on[k]] {
				had = reserveWas[key]
			}
			if had {
				return 0
			}
		}
		return 0
	}
	// keptWas says the 2 crews of a pair each kept its aircraft at a leg,
	// as the day stood before this pass.
	was := map[string]bool{}
	// crewWas is the reason of each leg that the plan could not crew, as
	// the day stood before this pass (see the leg that its aircraft has
	// passed, in workLeg).
	crewWas := map[string]string{}
	keptWas := func(key string) bool {
		if v, ok := was[key]; ok {
			return v
		}
		pf := p.Flights[key]
		return pf != nil && pf.Kept != ""
	}
	for _, lk := range lineKeys {
		legs := all[lk]
		if len(legs) == 0 {
			continue
		}
		place := make(map[string]int, len(legs))
		for i, f := range legs {
			place[Key(f)] = i
		}
		for _, f := range legs {
			pf := p.Flights[Key(f)]
			p.tally(pf, -1)
			was[Key(f)] = pf.Kept != ""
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
			reserveWas[Key(f)] = pf.Reserve
			if p.pend == nil {
				p.pend = map[string]bool{}
			}
			p.pend[Key(f)] = true
			pf.Reserve = pf.ByHand && staff == nil
			pf.LateAircraft, pf.LateCrew, pf.Extended, pf.Over = 0, 0, false, false
			pf.DepDelay, pf.ArrDelay = p.unqueued(f, pf)
			if pf.own() && !p.released[Key(f)] {
				if strings.HasPrefix(pf.Reason, reasonCrew) {
					crewWas[Key(f)] = pf.Reason
				}
				pf.Cancelled, pf.Reason, pf.Code = false, "", ""
			}
		}
		// The duties as scheduled, and a crew for each that has not begun.
		// A duty whose crew changes aircraft has a stint on each of its
		// lines. The line on which it begins staffs it.
		for _, sr := range cr.byLine[lk] {
			d, st := sr.d, sr.d.stints[sr.part]
			dr := &dutyRun{line: d.line, tail: tailOf(d.line), duty: d, legs: d.legs, d: cutDuty{idx: d.idx, long: d.long}, n: d.n,
				part: sr.part, lo: st.lo, hi: st.hi, in: -1, k: st.lo - 1, staffed: true,
				report: p.report(d.legs[0].Carrier, d.legs[0].DepMin)}
			duties[runKey(d.line, d.n, sr.part)] = dr
			for k := st.lo; k < st.hi; k++ {
				f := d.legs[k]
				pf := p.Flights[Key(f)]
				pf.Duty, pf.DutyTail = d.n, ""
				if d.line != lk {
					pf.DutyTail = dr.tail
				}
				at := workedAt(f, pf)
				legAt[Key(f)] = at
				prevArr, prevKey := -1, ""
				if i := place[Key(f)]; i > 0 {
					prevArr, prevKey = legs[i-1].ArrMin, Key(legs[i-1])
				}
				evs = append(evs, event{f: f, line: lk, duty: dr, k: k, at: at, rank: 1, key: Key(f), prevArr: prevArr, prevKey: prevKey, left: left[Key(f)], crewWas: crewWas[Key(f)]})
			}
			if !again && sr.part == 0 {
				p.dutiesCut++
			}
			if sr.part > 0 {
				// The pair: the crew that came in on this line's aircraft,
				// and the leg that it goes to.
				c := Key(d.legs[st.lo])
				h, m := cr.home[c], cr.of[cr.mate[c]]
				dr.home, dr.mate, dr.ownDuty = duties[runKey(h.d.line, h.d.n, h.part)], m.d.legs[m.k], cr.own[c]
			}
			if staff == nil {
				continue
			}
			// The callouts of the duty that stand, from this stint on: those
			// on its legs that have left. A stint that begins with a change
			// of aircraft has those before it too, which the handoff counts.
			// Where the 2 crews of a pair each kept its aircraft, the legs
			// after the station are of the duty of their own aircraft: the
			// callouts on them are that duty's, and not those of the duty
			// that was to change to the aircraft.
			begun := false
			for k := range d.legs {
				if begun = went(d, k); begun {
					break
				}
			}
			kept, rewind, owns := ferried(d, sr.part)+stand(d, st.lo, st.hi)+riding(d, st.lo, st.hi), again, false
			switch {
			case sr.part == 0 && len(d.stints) > 1:
				mate := Key(d.legs[d.stints[1].lo])
				if c, ok := cr.mate[mate]; ok && keptWas(c) {
					o := cr.of[c]
					os := o.d.stints[o.d.stintOf(o.k)]
					kept += stand(o.d, os.lo, os.hi)
				}
				if owns = !keptWas(mate); owns {
					for _, later := range d.stints[1:] {
						kept += stand(d, later.lo, later.hi)
					}
				}
			case sr.part > 0:
				h, ok := p.hand[Key(d.legs[st.lo])]
				if !ok {
					h = p.planned(d, st.lo)
				}
				kept += h.Relief
				// The line of the duty's first aircraft counts when it is
				// worked in this pass. The legs are not this duty's where
				// the crew of this line's aircraft kept it.
				rewind = again && !here[d.line] && !keptWas(Key(d.legs[st.lo]))
			}
			sched := p.ref(dr, d.idx, 0, asScheduled, dr.report)
			if rewind {
				// The reserves that the plan called for legs still to come
				// go back on call, and the crews they relieved go back on
				// the duty. A callout for a leg that the crew flies on a
				// later aircraft goes back with them, and the line of that
				// aircraft is worked again with this one to make it.
				staff.Rewind(sched, kept)
				for _, later := range d.stints[sr.part+1:] {
					if here[later.line] || !owns {
						continue
					}
					for k := later.lo; k < later.hi; k++ {
						if p.Flights[Key(d.legs[k])].Reserve && !went(d, k) {
							p.restale(Key(d.legs[later.lo]))
							break
						}
					}
				}
			}
			if begun || sr.part > 0 {
				continue
			}
			ok, reason := staff.Assign(sched)
			if at := p.starts[lk]; !ok && at != "" && at != sched.From && d.n == 1 {
				// The roster has no crew where the duty begins, and the night
				// left the aircraft of the line at another airport. The
				// airline knew that in the night: the roster is asked for a
				// crew at that airport, for the legs of the duty from the leg
				// that leaves it. The crew is there from the start of the day,
				// and does not fly a leg that leaves another airport.
				for j := st.lo + 1; j < st.hi; j++ {
					g := d.legs[j]
					if g.From != at {
						continue
					}
					if again, _ := staff.Assign(p.ref(dr, d.idx[j:], 0, asScheduled, p.report(g.Carrier, g.DepMin))); again {
						ok, reason = true, ""
					}
					break
				}
			}
			if at, knows := staff.(interface{ CrewAt(DutyRef) string }); ok && knows {
				// A crew that the roster has at another airport than the
				// first of the duty is there in each pass: it reports for
				// the first leg of the duty that leaves that airport, and
				// flies no leg before it.
				if where := at.CrewAt(sched); where != "" && where != sched.From {
					for j := st.lo + 1; j < st.hi; j++ {
						if g := d.legs[j]; g.From == where {
							dr.stuck, dr.report = where, p.report(g.Carrier, g.DepMin)
							break
						}
					}
				}
			}
			dr.staffed, dr.why = ok, reason
			if ok || p.Replay {
				continue
			}
			if p.partOpen(d.legs[st.lo], dr) {
				// The duty has members at its station and a position open.
				// Its legs are asked in their turn: the plan sends the
				// members who are missing from a crew base, or the leg has
				// no crew (workLeg).
				continue
			}
			// The legs of a duty that its base cannot crew do not fly. A leg
			// for which a seat positioned a crew, and the legs of the duty
			// after it, are not cancelled here: that crew flies the rest of
			// the duty when it comes, and the leg is asked in its turn
			// (workLeg). Until 31 December 2026 each leg of such a duty was
			// cancelled here, the leg never asked for the positioned crew,
			// and the position lever refused a flight that a reserve crew
			// of another base could fly.
			for k := st.lo; k < st.hi; k++ {
				if p.posn[Key(d.legs[k])] != nil {
					break
				}
				if pf := p.Flights[Key(d.legs[k])]; !pf.Cancelled {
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
	// A leg that a recovery plan holds is worked after the legs that its
	// aircraft flies first, and so after later legs of its own duty. The
	// crew of such a later leg has not flown the held leg: it is at the
	// airport where the held leg begins, and the leg does not have it. The
	// solver has the same crew at the same airport. heldLeg is the first
	// leg of each duty that is held and is still to come in the order.
	heldLeg := map[*dutyRun]*event{}
	for i := len(evs) - 1; i >= 0; i-- {
		ev := &evs[i]
		if ev.ferry != nil {
			continue
		}
		if h := heldLeg[ev.duty]; h != nil && h.k < ev.k {
			ev.crewAt = h.f.From
		}
		if heldTo(ev.f, p.Flights[ev.key]) > 0 {
			if h := heldLeg[ev.duty]; h == nil || ev.k < h.k {
				heldLeg[ev.duty] = ev
			}
		}
	}
	// Gone on. The pass works the legs in the order of the schedule, and has
	// each aircraft and each crew where the leg before left them. A leg that
	// is still to come can be before a leg that has left: a seat put it back
	// with a delay after the later leg left, or a ferry of its aircraft left
	// before it. The aircraft of the later leg has left the airport, and so
	// has its crew: the earlier leg does not have them. Until 31 December
	// 2026 the pass gave the earlier leg that aircraft and that crew, and 1
	// aircraft and 1 crew then flew 2 legs at 1 time.
	//
	// lastIdx is the place in the order of the last leg or ferry of each
	// aircraft that has left. A ferry that has not left leaves after the
	// present, and so after each leg of its aircraft that has left: it is
	// worked after the last of them, with the aircraft where that leg took
	// it. Until 31 December 2026 such a ferry was worked at its place in
	// the order, with the aircraft where it was before those legs, and the
	// plan flew a ferry from an airport that its aircraft had left.
	//
	// A ferry that has left is worked at the minute at which it left,
	// among the legs of its aircraft: after each leg that left before it,
	// and before each leg that left after it or is still to come. Its place
	// in the order is that of the minute for which it was asked, which can
	// be hours before. The pass once worked it there: a ferry that left at
	// 1229 was worked before a leg that left at 1009, the aircraft was back
	// where that leg took it, and the leg that the ferry was for had no
	// aircraft.
	lastIdx := map[string]int{}
	flown := map[string][]*Ferry{}
	for i := range evs {
		if fe := evs[i].ferry; fe != nil && fe.left(now) {
			k := lineKey(fe.Carrier, fe.Aircraft)
			flown[k] = append(flown[k], fe)
		}
	}
	for k := range flown {
		list := flown[k]
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Out != list[j].Out {
				return list[i].Out < list[j].Out
			}
			return list[i].Number < list[j].Number
		})
	}
	if now >= 0 {
		lastAc, lastCrew := map[string]*wentOn{}, map[*dutyRun]*wentOn{}
		for i := len(evs) - 1; i >= 0; i-- {
			ev := &evs[i]
			if ev.ferry != nil {
				continue
			}
			pf := p.Flights[ev.key]
			k := lineKey(ev.f.Carrier, p.aircraft(ev.f))
			if ev.left && !pf.Cancelled {
				w := &wentOn{name: ev.f.Carrier + shortNumber(ev.f.Number), from: ev.f.From, at: p.hhmm(ev.f.Carrier, ev.f.DepMin+pf.DepDelay)}
				if lastAc[k] == nil {
					lastAc[k] = w
					lastIdx[k] = i
				}
				if lastCrew[ev.duty] == nil {
					lastCrew[ev.duty] = w
				}
				continue
			}
			ev.passed, ev.crewGone = lastAc[k], lastCrew[ev.duty]
		}
	}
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
	// flushFor works the ferries of an aircraft that are for 1 leg, and
	// leaves the others to wait. It once worked each ferry of the aircraft
	// before a leg that 1 of them was for.
	flushFor := func(a *acRun, key string) {
		rest := waiting[a][:0]
		for _, fe := range waiting[a] {
			if fe.Before == key {
				p.workFerry(fe, a, duties, hubs, now)
			} else {
				rest = append(rest, fe)
			}
		}
		if len(rest) == 0 {
			delete(waiting, a)
		} else {
			waiting[a] = rest
		}
	}
	// leftBy works the ferries of an aircraft that left at a minute or
	// before it, in the order of their departures.
	leftBy := func(k string, minute int) {
		list := flown[k]
		n := 0
		for n < len(list) && list[n].Out <= minute {
			p.workFerry(list[n], ac(list[n].Carrier, list[n].Aircraft), duties, hubs, now)
			n++
		}
		flown[k] = list[n:]
	}
	ferry := func(fe *Ferry) {
		a := ac(fe.Carrier, fe.Aircraft)
		// A ferry that is still to leave leaves after each ferry of its
		// aircraft that has left.
		leftBy(lineKey(fe.Carrier, fe.Aircraft), never)
		if !fe.left(now) && fe.Before != "" && left[fe.Before] {
			// The leg that the ferry is for has left without it.
			p.failFerry(fe, a, strings.SplitN(fe.Before, "/", 2)[0]+" has left without the ferry")
			return
		}
		if !fe.left(now) && a.crew == nil {
			waiting[a] = append(waiting[a], fe)
			return
		}
		p.workFerry(fe, a, duties, hubs, now)
	}
	held := map[string][]*Ferry{}
	for i, ev := range evs {
		k := ""
		if fe := ev.ferry; fe != nil {
			k = lineKey(fe.Carrier, fe.Aircraft)
			if fe.left(now) {
				// It is worked at the minute at which it left (leftBy).
				continue
			}
			if last, ok := lastIdx[k]; ok && last > i {
				held[k] = append(held[k], fe)
				continue
			}
			ferry(fe)
		} else {
			a := ac(ev.f.Carrier, p.aircraft(ev.f))
			k = lineKey(ev.f.Carrier, a.name)
			// The ferries of the aircraft that left before the leg. A leg
			// that is still to leave leaves after each of them.
			switch pf := p.Flights[ev.key]; {
			case pf.Cancelled:
				leftBy(k, ev.f.DepMin)
			case ev.left:
				leftBy(k, ev.f.DepMin+pf.DepDelay)
			default:
				leftBy(k, never)
			}
			flushFor(a, ev.key)
			p.workLeg(ev, a, duties, hubs, now)
			p.noteCrew(k, a)
			delete(p.pend, ev.key)
			if a.crew != nil && len(waiting[a]) > 0 {
				flush(a)
			}
		}
		if last, ok := lastIdx[k]; ok && last == i {
			for _, fe := range held[k] {
				ferry(fe)
			}
			delete(held, k)
		}
	}
	// The ferries that still wait have no crew with their aircraft, and
	// reserve pilots fly them. The ferry that was asked for first has the
	// reserve pilots first: the order is that of the ferries' numbers. It
	// was the order of a Go map, and which of 2 ferries had the last
	// reserve pilots was by chance.
	p.pend = nil
	p.rideAgain(cr, now)
	// A positioned crew does not go without a word. A leg that has no crew,
	// and had a positioned crew that does not come, says so in its reason.
	for _, ev := range evs {
		if ev.ferry != nil {
			continue
		}
		pos := p.posn[ev.key]
		if pos == nil || pos.Lost == "" {
			continue
		}
		if pf := p.Flights[ev.key]; pf.Cancelled && !ev.left && strings.HasPrefix(pf.Reason, reasonCrew) && !p.released[ev.key] {
			pf.Reason += ", and the reserve crew from " + pos.Base + " does not come: " + pos.Lost
		}
	}
	rest := make([]string, 0, len(flown))
	for k := range flown {
		rest = append(rest, k)
	}
	sort.Strings(rest)
	for _, k := range rest {
		leftBy(k, never)
	}
	type waited struct {
		fe *Ferry
		a  *acRun
	}
	var last []waited
	for a, list := range waiting {
		for _, fe := range list {
			last = append(last, waited{fe, a})
		}
	}
	sort.SliceStable(last, func(i, j int) bool {
		x, y := last[i].fe, last[j].fe
		if len(x.Number) != len(y.Number) {
			return len(x.Number) < len(y.Number)
		}
		if x.Number != y.Number {
			return x.Number < y.Number
		}
		return x.Carrier+x.Aircraft < y.Carrier+y.Aircraft
	})
	for _, w := range last {
		p.workFerry(w.fe, w.a, duties, hubs, now)
	}
	for _, lk := range lineKeys {
		for _, f := range all[lk] {
			p.tally(p.Flights[Key(f)], +1)
		}
	}
	// The aircraft of a line that has no leg in the pass: a swap gave each
	// leg of its line to another aircraft, and that aircraft had no leg
	// for it. It stands the day where the day began with it. It has its
	// defects and its night as each other aircraft: with no state of the
	// pass, the list of its defects is that of the pass before, and its
	// night begins with the defects of the morning.
	for _, lk := range lineKeys {
		if own := all[lk]; len(own) > 0 {
			ac(own[0].Carrier, own[0].Tail)
		}
	}
	// An aircraft that has stood long enough at a station when the day
	// ends has had its check, also when it flew no leg after.
	if p.maint == nil {
		p.maint = map[string]MaintState{}
	}
	for k, a := range acs {
		p.maint[k] = p.dayEnds(a)
	}
	p.leave(all, lineKeys, acs)
}

// leave works out where the day leaves the aircraft of some lines that
// were worked together. Each line has an aircraft for the morning when an
// aircraft ends the day where the line's last leg was to land. The lines
// that a swap joined are of 1 type, and any of their aircraft that is
// there can be that aircraft. An aircraft that is left over is given to a
// line that is left over: first to one that leaves the airport where the
// aircraft is, because the aircraft can take that line up there on the
// next day. That line's aircraft begins the next day where this one is.
func (p *Plan) leave(all map[string][]world.Flight, lineKeys []string, acs map[string]*acRun) {
	if p.left == nil {
		p.left = map[string]leftAt{}
	}
	if p.night == nil {
		p.night = map[string]NightState{}
	}
	// Only the lines that a swap joined give each other their aircraft.
	// The whole day is worked as 1 list when it is built, and a line that
	// was given any aircraft of the list had an aircraft of another
	// carrier.
	done := map[string]bool{}
	for _, lk := range lineKeys {
		if done[lk] {
			continue
		}
		joined := p.group(lk)
		for _, o := range joined {
			done[o] = true
		}
		p.leaveJoined(all, joined, acs)
	}
}

// leaveJoined is leave for the lines that a swap joined, in their order.
func (p *Plan) leaveJoined(all map[string][]world.Flight, lines []string, acs map[string]*acRun) {
	at := map[string]string{} // where each aircraft ends the day
	free := map[string]bool{}
	for _, lk := range lines {
		delete(p.left, lk)
		legs := all[lk]
		if len(legs) == 0 {
			continue
		}
		where := legs[0].From
		if s, ok := p.starts[lk]; ok {
			where = s
		}
		if a := acs[lk]; a != nil && a.at != "" {
			where = a.at
		}
		at[lk], free[lk] = where, true
	}
	var open []string // the lines that have no aircraft yet
	for _, lk := range lines {
		if len(all[lk]) > 0 {
			open = append(open, lk)
		}
	}
	take := func(ok func(lk, ac string) bool) {
		rest := open[:0]
		for _, lk := range open {
			found := ""
			for _, ac := range lines {
				if free[ac] && ok(lk, ac) {
					found = ac
					break
				}
			}
			if found == "" {
				rest = append(rest, lk)
				continue
			}
			free[found] = false
			legs := all[lk]
			if at[found] != legs[len(legs)-1].To {
				p.left[lk] = leftAt{tail: found[strings.Index(found, "/")+1:], at: at[found]}
			}
			// The aircraft flies this line on the next day, and its days
			// since the check go with it.
			p.night[lk] = p.nightOf(all, lk, found, acs[found], at[found])
		}
		open = rest
	}
	// An aircraft that is where the line ends.
	take(func(lk, ac string) bool { legs := all[lk]; return at[ac] == legs[len(legs)-1].To })
	// An aircraft at an airport that the line leaves.
	take(func(lk, ac string) bool {
		for _, f := range all[lk] {
			if f.From == at[ac] {
				return true
			}
		}
		return false
	})
	take(func(lk, ac string) bool { return true })
}

// Stray is an aircraft that the day as it is planned leaves at an airport
// where the line that it was to end does not begin. That line has no
// aircraft for its first leg of the next day, unless the aircraft is
// flown there.
type Stray struct {
	Tail string `json:"tail"`
	// At is where the day leaves the aircraft.
	At string `json:"at"`
	// Line is the line that has no aircraft for the morning, by the tail
	// that the schedule gives it, and Begins is where it begins.
	Line   string `json:"line"`
	Begins string `json:"begins"`
}

// Strays is the aircraft of a carrier that the day leaves where their
// lines do not begin, in the order of their tails.
func (p *Plan) Strays(m *world.Manifest, carrier string) []Stray {
	if p == nil {
		return nil
	}
	all, _ := p.lines(m)
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []Stray
	// The lines of the carrier, and not each line that the day leaves out
	// of place: the desks ask for each carrier each hour.
	for _, lk := range p.linesOf(all, carrier) {
		l, ok := p.left[lk]
		legs := all[lk]
		if !ok || len(legs) == 0 || legs[0].From == l.at {
			continue
		}
		out = append(out, Stray{Tail: l.tail, At: l.at, Line: lk[len(carrier)+1:], Begins: legs[0].From})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tail < out[j].Tail })
	return out
}

// Starts is where the day before left the aircraft of each line that does
// not begin this day where the schedule has it, by carrier and line.
func (p *Plan) Starts() map[string]string {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make(map[string]string, len(p.starts))
	for k, v := range p.starts {
		out[k] = v
	}
	return out
}

// Left is where the day as it is planned leaves the aircraft of each line
// that does not end the day where the line's last leg was to land, by
// carrier and line: an aircraft whose leg was cancelled and that flew no
// leg after, or one that ended the day on a ferry. The line of an aircraft
// that is where the schedule has it for the morning is not in the list.
func (p *Plan) Left() map[string]string {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make(map[string]string, len(p.left))
	for k, v := range p.left {
		out[k] = v.at
	}
	return out
}

// reportAtAircraft has a crew report where the night left its aircraft,
// when that is the crew's own base. Leg k of the crew's duty has no
// aircraft: the aircraft began the day at another airport and has not
// moved. The airline knew in the night where it was. A crew whose duty
// comes to that airport, and whose base it is, reports there, and not
// where the duty was to begin, and flies the duty from the leg that leaves
// that airport. A cancellation in the day is not known in the night, and
// its crew is where its duty began.
//
// The crew of a duty is of the crew base that flies the duties from the
// station where the duty begins (Staff.BaseFor). Until 1 January 2027 the
// crew reported at each airport where the night had left its aircraft.
// Where that was no base of the crew, no leg had brought the crew there:
// the picture of the laws has each member where the duty begins, and the
// leg from the airport of the aircraft broke L4. Such a leg has no crew
// now, unless a reserve crew is positioned for it.
func (p *Plan) reportAtAircraft(a *acRun, dr *dutyRun, k int, hubs map[string]string) {
	if !a.night || dr.stuck != "" {
		return
	}
	first := dr.legs[dr.d.idx[0]]
	base := hubs[first.Carrier]
	if p.Staff != nil {
		base = p.Staff.BaseFor(first.Carrier, dr.tail, first.From)
	}
	if at, knows := p.Staff.(interface{ CrewAt(DutyRef) string }); knows {
		// A roster that has the place of each member: the crew is where
		// its day before ended, and reports at the airport of the aircraft
		// only when it is there. On the first day of a roster no member has
		// a place, and the crew is of the base.
		if where := at.CrewAt(DutyRef{Carrier: first.Carrier, Tail: dr.tail, N: dr.n}); where != "" {
			base = where
		}
	}
	if a.at != base {
		return
	}
	for j := k + 1; j < dr.hi; j++ {
		if g := dr.legs[dr.d.idx[j]]; g.From == a.at {
			dr.stuck = a.at
			dr.report = p.report(g.Carrier, g.DepMin)
			return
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
	a.line, a.onLine, a.crew, a.night, a.last = line, true, nil, false, Key(f)
	a.came(a.in)
	dr.stuck = ""
	dr.offTail, dr.offAt, dr.offName, dr.offLeg = a.name, a.in, f.Carrier+shortNumber(f.Number), f
	if pf.Divert != "" {
		// The leg landed at another airport, and the aircraft is there:
		// the next leg of the line has none.
		a.at, a.onLine = pf.Divert, false
	}
}

// workLeg works one leg of a line: the aircraft, then the crew.
func (p *Plan) workLeg(ev event, a *acRun, runs map[string]*dutyRun, hubs map[string]string, now int) {
	f, dr, k := ev.f, ev.duty, ev.k
	key := Key(f)
	pf := p.Flights[key]
	if ev.crewAt != "" && dr.stuck == "" {
		// The crew waits for a leg of its duty that is held: see crewAt.
		dr.stuck = ev.crewAt
	}
	if k == dr.lo && dr.part > 0 && !dr.joined {
		// The crew comes off another aircraft.
		p.join(dr)
	}
	// take gives the leg to the stint of the crew that came in on its
	// aircraft, where that crew keeps the aircraft: the duty of the leg is
	// then that crew's.
	take := func(kept *dutyRun) {
		k = dr.home.hi + k - dr.lo
		dr = kept
		ev.duty, ev.k = dr, k
		if pf.Duty, pf.DutyTail = dr.n, ""; dr.line != ev.line {
			pf.DutyTail = dr.tail
		}
	}
	// A leg that a crew changes aircraft for is 1 of a pair, and the 2
	// crews of the pair can each keep its aircraft: see keep. settle
	// decides it, with what this line says of the leg: whether the leg
	// wants the crew that came in on its aircraft, and whether it is free.
	// Each way through the leg settles it 1 time.
	pair := k == dr.lo && dr.part > 0
	settle := func(wants, free bool, cause string) {
		if !pair {
			return
		}
		if kept := p.keep(dr, f, pf, wants, free, cause, ev.left, now, runs); kept != nil {
			take(kept)
		}
	}
	if !pair && dr.over != nil {
		// A later leg of a stint whose first leg has the crew that kept the
		// aircraft.
		take(dr.over)
	}
	defer func() {
		dr.k = k
		if k == dr.hi-1 && dr.hi < len(dr.legs) {
			// The crew goes to another aircraft after this leg.
			p.handOff(dr, f, pf)
		}
	}()
	// The schedule's own gap: the aircraft that flew the leg before this
	// one on the line is where this leg begins, however the 2 legs join.
	// The leg that it flew last must be that leg. After 2 swaps an aircraft
	// can have 2 legs of 1 line and not the leg between them, which another
	// aircraft flew: it is where its last leg left it, and no gap of the
	// schedule moves it.
	if a.onLine && a.line == ev.line && a.last == ev.prevKey && a.at != f.From {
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
		settle(false, true, "")
		if a.at == f.From {
			a.at, a.in, a.sched, a.line, a.onLine, a.last = f.To, -1, -1, ev.line, true, key
			a.came(f.ArrMin)
		}
		return
	case pf.Cancelled:
		// The day cancelled it: a seat, the operations centre, an airport
		// that closed, or the plan with the world told.
		settle(false, true, "")
		if pf.NoAircraft() && a.at != f.From {
			p.reportAtAircraft(a, dr, k, hubs)
		}
		stay(a, dr, f)
		return
	case ev.left:
		settle(false, false, "")
		if pf.Reserve {
			dr.start, dr.relief, dr.extra = k, dr.relief+1, nil
			dr.report = p.report(f.Carrier, f.DepMin+pf.DepDelay)
		}
		p.stood(a, f.DepMin+pf.DepDelay)
		flew(a, dr, f, pf, ev.line)
		return
	}
	// nobody says the roster gave the duty of the leg no crew, and cancels
	// the leg for crew with the roster's reason. The line on which such a
	// duty begins cancelled its legs there. The legs here are those that
	// the duty has on another aircraft, where nobody comes to it, and those
	// that it has again on its own aircraft where the 2 crews of a pair
	// each kept its aircraft. A leg of a pair is asked after it is settled:
	// it can have the crew that came in on its aircraft.
	//
	// A leg on another aircraft is asked before its aircraft is. A leg on
	// the duty's own aircraft is asked after: that aircraft is most often
	// where the duty's first legs did not fly, and the leg has no aircraft.
	nobody := func() bool {
		if dr.staffed || p.Replay {
			return false
		}
		pf.Cancelled, pf.Code, pf.Reason = true, "A", reasonCrew+": "+dr.why
		stay(a, dr, f)
		return true
	}
	if !pair && dr.part > 0 && nobody() {
		return
	}
	// The leg has no aircraft when the aircraft is at another airport, or
	// is over the limit of its check. An aircraft that has stood long
	// enough at a station has had the check.
	//
	// The aircraft's machine is asked for the move that takes the leg
	// (laws.Taking). Its refusal is the reason of the leg: the aircraft is
	// at another airport, or it has gone on with a later leg.
	elsewhere, why := a.at != f.From, ""
	taking := laws.Taking{Tail: a.name, Leg: key, At: a.at, From: f.From}
	if ev.passed != nil {
		taking.Gone, taking.GoneOn = true, ev.passed.String()
	}
	refused := taking.Check()
	if ev.passed != nil {
		// The aircraft has gone on without the leg: see gone-on, in work.
		// It and its crew are where the later leg has them.
		//
		// A leg that the plan could not crew before its aircraft went on
		// keeps the crew as its reason. That cause came first and no news
		// has ended it: the leg does not fly in either case. Until 31
		// December 2026 the reason of such a leg became that of the
		// aircraft when the later leg left, and the count of the legs that
		// the crews cost the day went down with no news.
		settle(false, true, "")
		pf.Cancelled, pf.Code, pf.Reason = true, "A", reasonNoAircraft+": "+laws.Why(refused)
		if ev.crewWas != "" {
			pf.Reason = ev.crewWas
		}
		a.onLine = false
		return
	}
	switch {
	case refused != nil:
		why = reasonNoAircraft + ": " + laws.Why(refused)
		if due := p.dueWhy(a); due != "" {
			why += " and " + due
		}
	default:
		// The stand ends, and the aircraft is checked against the leg: its
		// routine check, and its open defects (defects.go).
		why = p.dispatch(a, f, pf)
	}
	if why != "" {
		// The leg does not fly, and is free for the other leg of its pair.
		if settle(false, true, ""); dr.part > 0 && nobody() {
			return
		}
		pf.Cancelled, pf.Code, pf.Reason = true, "A", why
		if elsewhere {
			p.reportAtAircraft(a, dr, k, hubs)
		}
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
	//
	// The flight's machine is asked for the move from scheduled to out
	// (laws.Departure): the leg leaves when the last thing that it needs is
	// there. The first need is the aircraft.
	out := laws.Departure{Leg: key, Now: -1, Standing: f.DepMin + pf.DepDelay}
	if a.in >= 0 {
		out.Needs = []laws.Ready{{What: "aircraft", At: a.in + turn}}
	}
	if at, _, _ := out.Leaves(); at > out.Standing {
		late := at - out.Standing
		pf.LateAircraft = late
		pf.DepDelay += late
		pf.ArrDelay += late
	}
	if ev.crewGone != nil && !(pf.ByHand && p.Staff == nil) {
		// The crew of the leg's duty has gone on with a later leg, on
		// another aircraft than this one: see gone-on, in work. The crew
		// member's machine refuses the move that flies the leg.
		settle(false, true, "")
		refused := laws.Boarding{Who: "the crew", Leg: key, From: f.From, Gone: true, GoneOn: ev.crewGone.String()}.Check()
		pf.Cancelled, pf.Code, pf.Reason = true, "A", reasonCrew+": "+laws.Why(refused)
		a.onLine = false
		return
	}
	// The desk's hold for a night rule comes on the leg's delay with the
	// late aircraft, and the crew is checked with it: a hold of hours can
	// take a crew past its limits.
	pf.DepDelay += pf.Curfew
	pf.ArrDelay += pf.Curfew
	// A leg whose aircraft a tug took to a remote stand leaves that much
	// later: its passengers go to the aircraft by bus (Plan.Tow).
	pf.DepDelay += pf.Stand
	pf.ArrDelay += pf.Stand
	// The tower's hold at the gate, the de-icing and the wait for the
	// runway come last, when the leg flies, and then the wait for a gate
	// where the leg lands. The crew of the leg is checked without them: the
	// decision on the crew is made at the gate, before the pads and the
	// runway are asked for. They are in the duty when the crew's next leg
	// is checked. A check with them would have no answer that stands: a
	// reserve's callout moves the leg to a time with another wait.
	//
	// The last need is the present (L6). Nothing leaves in the past: a leg
	// that has not left is at its gate at the present, and does not leave
	// before the present minute. A late leg that a swap gives an aircraft
	// at the station has no late aircraft now, and its own time is before
	// the present. The minutes to the present are those that it waited for
	// its first aircraft. Until 31 December 2026 the plan had such a leg
	// leave at its own time, and the world flew it with that time. The
	// need is asked when each other wait of the leg is known: a leg that is
	// worked again with nothing changed has its time after the present, and
	// keeps it.
	surface := func() {
		standing := f.DepMin + pf.DepDelay
		if at, _, _ := (laws.Departure{Leg: key, Now: now, Standing: standing, Held: pf.Hold + pf.DeIce}).Leaves(); at > standing {
			late := at - standing
			pf.LateAircraft += late
			pf.DepDelay += late
			pf.ArrDelay += late
		}
		pf.DepDelay += pf.Hold + pf.DeIce
		pf.ArrDelay = landed(pf.ArrDelay+pf.Hold+pf.DeIce, p.queued(pf)) + pf.GateWait + pf.Bus
	}
	// The crew: at the station, and within the limits at the day's times.
	// With a roster, the check uses the named crew's own history.
	staff := p.Staff
	if pf.ByHand && staff == nil {
		// A seat called a reserve crew for this leg by hand: that crew
		// flies it and the rest of the duty. The leg needs no crew from
		// the other aircraft.
		settle(false, true, "")
		pf.Reserve = true
		dr.start, dr.relief, dr.extra, dr.stuck = k, dr.relief+1, nil, ""
		dr.report = p.report(f.Carrier, f.DepMin+pf.DepDelay)
		surface()
		flew(a, dr, f, pf, ev.line)
		return
	}
	// A crew that comes off another aircraft is at this one CrewConnect
	// minutes after it lands, and the leg waits for it. A reserve needs
	// ReserveCall minutes from the callout. The desk therefore waits for a
	// crew that is no later than that, and takes a reserve for a crew that
	// is later, when one answers: the leg then leaves sooner. With no
	// reserve the leg waits for its crew, and no longer than MaxCrewWait:
	// the desk cancels a leg whose crew is later than that, as it cancels
	// a leg that a night rule would hold longer. The crew desk is then
	// asked about the leg, as about any leg with no crew.
	//
	// Before all of that, the desk has each crew of the pair keep its
	// aircraft when the crew that was to come is absent or more than
	// ReserveCall minutes late, and the crew that came in on this aircraft
	// can fly the leg: see keep.
	if pair {
		settle(p.wish(dr, f, pf, a))
	}
	if !dr.staffed && !p.Replay && (p.posn[key] != nil || p.partOpen(f, dr)) {
		// The roster gave the duty no whole crew. A seat positioned a crew
		// for this leg, or the station is no crew base and the plan sends
		// the members who are missing (relieve, send). The members of the
		// duty who are at the station fly with those who come: the crew
		// flies the leg and the rest of the duty, and the leg waits for
		// it.
		if p.relieve(ev, pf, hubs, true, 0, now) {
			dr.staffed = true
			surface()
			flew(a, dr, f, pf, ev.line)
			return
		}
	}
	if nobody() {
		return
	}
	// A positioned crew that has reported for its ride has the leg and the
	// rest of the duty: the pass kept its callout (riding, in work), and
	// the leg waits for it.
	if pos := p.posn[key]; pos != nil && pos.stands && p.relieve(ev, pf, hubs, true, 0, now) {
		surface()
		flew(a, dr, f, pf, ev.line)
		return
	}
	//
	// late is the minutes by which the crew is late for the leg when its
	// flight lands, without that flight's wait for a gate. The desk
	// decides from it, and the leg waits for the crew with that wait.
	late := 0
	// in and land are the minute at which the crew is off its last leg on
	// another aircraft, with that leg's wait for a gate and without it,
	// and from is that leg. A crew changes aircraft where the schedule has
	// it change (a stint that begins), and where a swap gave this leg to
	// another aircraft than the leg before it in the duty: the crews stay
	// with their legs. Until 31 December 2026 the plan knew only the first
	// change, and after a swap a leg left when its new aircraft had turned,
	// with a crew that was in the air on the old one.
	//
	// The crew's last leg can be a ferry too: a crew that flew its
	// aircraft empty to a station, and whose next leg a swap then gave to
	// another aircraft, comes off the ferry.
	in, land, connect, from := -1, -1, 0, ""
	switch {
	case k == dr.lo && dr.part > 0 && dr.start < dr.lo && dr.stuck == "" && dr.in >= 0:
		g := dr.legs[dr.lo-1]
		in, land, from = dr.in, dr.land, g.Carrier+shortNumber(g.Number)
		connect = p.crewConnect(dr, f, a)
	case dr.offTail != "" && dr.offTail != a.name && (dr.stuck == "" || dr.stuck == f.From):
		in, land, connect, from = dr.offAt, dr.offAt, CrewConnect, dr.offName
		if g := dr.offLeg; g.Number != "" {
			if pg := p.Flights[Key(g)]; pg != nil {
				land = in - pg.GateWait - pg.Bus
			}
			connect = p.connectAfter(g, f, a)
		}
	}
	if in >= 0 {
		// The leg leaves when its crew is at the aircraft: the same move of
		// the flight's machine, with the crew as the need.
		standing := f.DepMin + pf.DepDelay
		at, _, _ := laws.Departure{Leg: key, Now: -1, Standing: standing, Needs: []laws.Ready{{What: "crew", At: in + connect}}}.Leaves()
		if wait := at - standing; wait > 0 {
			// The desk holds the crew's lateness against the minute at which
			// the leg can leave without it: its own time, and the present
			// minute for a leg whose time has passed.
			late = land + connect - max(standing, now)
			if late > ReserveCall && p.relieve(ev, pf, hubs, true, 0, now) {
				surface()
				flew(a, dr, f, pf, ev.line)
				return
			}
			if late > MaxCrewWait {
				pf.Cancelled, pf.Code = true, "A"
				pf.Reason = fmt.Sprintf("%s: the crew is %d minutes late off %s", reasonCrew, late, from)
				stay(a, dr, f)
				return
			}
			pf.LateCrew = wait
			pf.DepDelay += wait
			pf.ArrDelay += wait
		}
	}
	check := func(times int) crew.Verdict {
		r := p.ref(dr, dr.d.idx[dr.start:k+1], dr.relief, times, dr.report)
		r.Duty.Legs = append(r.Duty.Legs, dr.extra...)
		if times == asFlown {
			p.rest(dr, &r)
		}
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
		// The crew member's machine refuses the move that flies the leg: the
		// crew is at another airport.
		v = crew.Verdict{Reason: laws.Why(laws.Boarding{Who: "the crew", Leg: key, At: dr.stuck, From: f.From}.Check())}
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
		// A reserve does not wait for the crew that is late: it leaves
		// ReserveCall minutes after the leg's time. A crew that is no later
		// than that is at the station then, and the reserve takes the
		// place of the members who cannot fly. A crew that is later is not
		// there, and the reserve takes every position.
		crewWait := pf.LateCrew
		pf.DepDelay -= pf.LateCrew
		pf.ArrDelay -= pf.LateCrew
		pf.LateCrew = 0
		if p.relieve(ev, pf, hubs, away || late > ReserveCall, crewWait, now) {
			break
		}
		pf.Cancelled, pf.Code = true, "A"
		switch {
		case away:
			pf.Reason = reasonCrew + ": " + v.Reason
		case strings.Contains(v.Reason, "called in sick"):
			// A sick member is no limit of the duty: the crew member's
			// machine refuses the move of a member who is sick.
			pf.Reason = reasonCrew + ": " + laws.Why(laws.Boarding{Who: "the crew", Leg: key, From: f.From, Sick: v.Reason}.Check())
		default:
			pf.Reason = reasonCrew + " duty limit: " + v.Reason
		}
		stay(a, dr, f)
		return
	case !v.Legal:
		// The record flew it over the limits, and the plan says so.
		pf.Extended, pf.Over = true, true
	}
	surface()
	flew(a, dr, f, pf, ev.line)
}

// relieve finds another crew for the rest of a duty from one leg: a crew
// that was positioned for the leg, or a reserve on call at the station.
// The leg waits for the crew. whole says nobody of the scheduled crew is
// at the station. crewWait is the minutes that the leg waits for the members
// of the scheduled crew who come off another aircraft: when a reserve
// takes the place of a part of the crew, the leg waits for the members who
// stay too. now is the minute of the pass.
//
// Until 1 January 2027 a leg with a reserve for a part of its crew left
// when the callout ended. A callout is 90 minutes from the time of the
// leg, and a crew that is later than that is not waited for, so the crew
// was at the aircraft by then. A call with a known minute has a shorter
// callout (SickSince). On that day a release gate had TO188 leave
// Stansted at 1703, when its callout ended, with 5 flight attendants who
// came in on another aircraft at 1626 and needed 40 minutes to it.
func (p *Plan) relieve(ev event, pf *Flight, hubs map[string]string, whole bool, crewWait, now int) bool {
	f, dr, k := ev.f, ev.duty, ev.k
	staff := p.Staff
	take := func(wait int, report time.Time, ask func(DutyRef) bool) bool {
		// after is the minutes that the leg waits for the members who stay
		// after the callout has ended.
		after := 0
		if !whole && crewWait > wait {
			// The members of the crew who stay on the duty are not at the
			// aircraft before their own wait ends: the leg leaves at the
			// later of the 2 minutes.
			after, wait = crewWait-wait, crewWait
		}
		pf.DepDelay += wait
		pf.ArrDelay += wait
		r := p.ref(dr, dr.d.idx[k:], dr.relief+1, asFlown, report)
		r.Whole = whole
		// A leg of the duty that did not fly left the crew where it began.
		r.CrewAt = dr.stuck
		if !ask(r) {
			pf.DepDelay -= wait
			pf.ArrDelay -= wait
			return false
		}
		pf.Reserve = true
		// The cause of those minutes is the late crew, and the cause of the
		// minutes before them is the callout.
		pf.LateCrew = after
		dr.start, dr.relief, dr.report, dr.extra, dr.stuck = k, dr.relief+1, report, nil, ""
		// The reserve is at the station, and comes off no leg.
		dr.offTail = ""
		return true
	}
	if pos := p.posn[Key(f)]; pos != nil && pos.Auto && !pos.stands {
		// A crew that the plan sent, and that has not reported for its
		// ride, rides the flight only while the flight still brings it in
		// time: the flight flies, the aircraft of the leg does not fly it
		// after the leg, and the leg waits MaxCrewWait minutes at most.
		// Else the plan chooses again, at the times of the day as it is
		// now (send). Until 1 January 2027 the first choice stood, whatever
		// the day did to the flight afterwards.
		pg := p.Flights[Key(pos.On)]
		if pg == nil || pg.Off || pg.Cancelled || p.flownAfter(ev.line, f, pos.On) || p.landsAt(pos.On, pg, pos.Arrives)+PositionConnect > f.DepMin+pf.DepDelay+MaxCrewWait {
			delete(p.posn, Key(f))
		}
	}
	if staff != nil && p.posn[Key(f)] == nil && !p.Replay && p.partOpen(f, dr) && !staff.Base(f.Carrier, dr.tail, f.From) {
		// The duty has members who can fly it and a position with none,
		// and the station is no crew base: no reserve is on call there.
		// The plan sends the members who are missing from a crew base, on
		// a flight of the carrier that lands in time (send). A crew that
		// does not take the leg is not held for it. A duty with no member
		// at all is as before: a seat positions a whole crew.
		if sent := p.send(f, pf, dr, now); sent != nil {
			if p.posn == nil {
				p.posn = map[string]*Positioning{}
			}
			p.posn[Key(f)] = sent
			defer func() {
				if !sent.Used {
					delete(p.posn, Key(f))
				}
			}()
		}
	}
	if pos := p.posn[Key(f)]; pos != nil {
		// had says the plan had given the leg to this crew, in the pass
		// before this one or in an earlier one that lost it.
		had := pos.Used || pos.Lost != ""
		pos.Used, pos.Failed, pos.Lost = false, "", ""
		// stands says the pass kept the callout of this crew in the roster:
		// the crew has reported for its ride (riding, in work).
		stands := pos.stands
		pos.stands = false
		pg := p.Flights[Key(pos.On)]
		defer func() {
			if had && !pos.Used {
				pos.Lost = pos.Failed
			}
			// The crew reports ReportLead before the flight that it rides.
			pos.Reported = pos.Used && now >= pos.On.DepMin+pg.DepDelay-int(ReportLead/time.Minute)
		}()
		switch {
		case pg == nil || pg.Cancelled || p.flownAfter(ev.line, f, pos.On):
			pos.Failed = "the flight that the crew was to ride is cancelled"
			if pg != nil && !pg.Cancelled {
				// The aircraft of the leg flies the flight after the leg: the
				// flight leaves when the leg has flown, and the leg would
				// wait for a crew that waits for the leg. On 1 January 2027
				// the plan of a calm day had U2764 from Fuerteventura wait
				// 600 minutes for a captain on U2761, the next leg of its own
				// aircraft, which then left at 1709.
				pos.Failed = fmt.Sprintf("the aircraft of %s%s flies %s%s to %s after it: a crew for the leg cannot come on that flight", f.Carrier, shortNumber(f.Number), pos.On.Carrier, shortNumber(pos.On.Number), pos.On.To)
			}
			if stands {
				// The crew does not come, and its members are on call again.
				staff.Rewind(p.ref(dr, dr.d.idx[k:], dr.relief+1, asFlown, dr.report), dr.relief)
			}
		case stands:
			// The roster holds the crew for the leg, and is not asked for it
			// again. It says whether the crew can still fly the rest of the
			// duty at the times of the day as it is now. A crew that cannot
			// does not take the leg, and its members are on call again.
			// The leg is then as a leg with no positioned crew that has
			// reported: the roster is asked as for each other leg.
			pos.Arrives = p.landsAt(pos.On, pg, pos.Arrives)
			wait := max(0, pos.Arrives+PositionConnect-(f.DepMin+pf.DepDelay))
			if take(wait, p.report(f.Carrier, pos.On.DepMin+pg.DepDelay), func(r DutyRef) bool {
				if staff.Check(r).Legal {
					return true
				}
				staff.Rewind(r, dr.relief)
				return false
			}) {
				pos.Used = true
				return true
			}
			pos.Failed = "the reserve crew that rode from " + pos.Base + " cannot fly the rest of the duty"
		default:
			pos.Arrives = p.landsAt(pos.On, pg, pos.Arrives)
			wait := max(0, pos.Arrives+PositionConnect-(f.DepMin+pf.DepDelay))
			report := p.report(f.Carrier, pos.On.DepMin+pg.DepDelay)
			var asked DutyRef
			ok := take(wait, report, func(r DutyRef) bool {
				asked = r
				if staff != nil {
					return staff.Position(r, pos.Base)
				}
				return hubs[f.Carrier] == pos.Base
			})
			if ok {
				pos.Used = true
				return true
			}
			// A roster that knows why says it: no reserve is free, or the
			// limits of the duty admit none. A day with no roster has the
			// sentence of the plan.
			pos.Failed = "no reserve at " + pos.Base + " can fly the rest of the duty"
			if w, knows := staff.(interface{ WhyNoRelief(DutyRef) string }); knows {
				if why := w.WhyNoRelief(asked); why != "" {
					pos.Failed = why
				}
			}
		}
	}
	// A reserve crew reports for the rest of the duty, and the flight
	// waits for the callout. The desk calls a reserve at the gate, at the
	// time of the leg: the leg leaves ReserveCall minutes later. A member
	// who called in sick is known from the minute of the call, and the
	// reserve is called then: the leg waits only for the minutes of the
	// callout that are left at its time, and leaves on time when the call
	// came ReserveCall minutes or more before. Until 31 December 2026 a
	// sick call hours ahead cost the leg the whole callout.
	call := ReserveCall
	if roster, ok := staff.(interface {
		SickSince(DutyRef) (time.Time, bool)
	}); ok && !whole {
		if since, ok := roster.SickSince(p.ref(dr, dr.d.idx[k:], dr.relief, asFlown, dr.report)); ok {
			call = min(max(p.minute(since)+ReserveCall-(f.DepMin+pf.DepDelay), 0), ReserveCall)
		}
	}
	report := p.report(f.Carrier, f.DepMin+pf.DepDelay+call)
	return take(call, report, func(r DutyRef) bool {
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
		r = p.ref(dr, dr.d.idx[dr.start:dr.k+1], relief, asFlown, report)
	} else {
		r = p.ref(dr, dr.d.idx[:1], relief, asFlown, report)
		r.Duty.Legs, r.Ends = nil, r.From
	}
	r.Duty.Legs = append(r.Duty.Legs, more...)
	if len(more) > 0 && dr.stuck != "" {
		// A ferry is the last leg of the list, and it left the crew where
		// the ferry landed (workFerry).
		r.Ends = dr.stuck
	}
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
	// move takes the aircraft to where the ferry lands. An aircraft that
	// has stood long enough at a station when it leaves has had its check.
	move := func(dr *dutyRun) {
		p.stood(a, fe.Out)
		a.at, a.in, a.sched, a.onLine, a.crew, a.night = fe.To, fe.In, -1, false, dr, false
		a.came(fe.In)
	}
	land := func(dr *dutyRun) {
		move(dr)
		dr.stuck = fe.To
		dr.offTail, dr.offAt, dr.offName, dr.offLeg = a.name, fe.In, fe.Carrier+fe.Number, world.Flight{}
	}
	if fe.left(now) {
		// It left.
		dr := duties[runKey(fe.crewLine, fe.crewDuty, fe.crewPart)]
		if dr == nil || fe.own {
			move(nil)
			return
		}
		if fe.Reserve {
			dr.start, dr.relief, dr.extra = dr.k+1, dr.relief+1, nil
			dr.report = p.report(fe.Carrier, fe.Out)
		}
		dr.extra = append(dr.extra, leg())
		land(dr)
		return
	}
	if fe.own && p.Staff != nil {
		// The pilots that the roster named for it go back on call, and
		// are asked for again below.
		p.Staff.Unassign(p.ferryDuty(fe, time.Time{}, a.equipment, a.seats))
	}
	fe.Out, fe.In, fe.Failed, fe.Reserve, fe.own = 0, 0, "", false, false
	// A ferry is a leg of its aircraft: the aircraft's machine is asked for
	// the move that takes it (laws.Taking). An aircraft that came to another
	// airport by a leg after the present is said with that leg: the reason
	// is true at the minute at which it is given.
	taking := laws.Taking{Tail: a.name, Leg: fe.Carrier + fe.Number, At: a.at, From: fe.From}
	if a.in > now && a.prev.Number != "" && a.at == a.prev.To {
		taking.After = fmt.Sprintf("after %s%s, in at %s", a.prev.Carrier, shortNumber(a.prev.Number), p.hhmm(fe.Carrier, a.in))
	}
	if refused := taking.Check(); refused != nil {
		fe.Failed = laws.Why(refused)
		return
	}
	// An aircraft that is over its limit carries nobody, and flies empty
	// only to a place where its check can be done. At a station the check
	// holds an aircraft that must have it in the night to come, or that
	// is over its limit: the ferry leaves when the check is done.
	a.hold = 0
	check := false
	switch {
	case p.Replay:
	case a.days >= CheckDays-1 && (p.station(a.carrier, a.at) || (a.was != "" && p.station(a.carrier, a.was))):
		// The check has the hours that the work on defects did not take.
		a.hold, check = a.since+a.mx.used+CheckHours*60, true
	case p.due(a) && !p.station(a.carrier, fe.To):
		fe.Failed = a.name + " " + p.dueWhy(a) + ": it flies only to a maintenance station"
		return
	}
	// The work that the carrier chose for a defect holds the aircraft too:
	// the ferry leaves when that work is done. A stand that has the check
	// as well has the hours of the 2.
	if done, work := p.fixHold(a, max(fe.Dep, now+1)); work > 0 {
		if check {
			done = max(done, a.hold+work)
		}
		a.hold = done
	}
	dr := a.crew
	if dr == nil || !dr.staffed {
		// No crew is with the aircraft: it was left here by the day
		// before, or the crew of its leg could not be found. A crew of the
		// ferry's own flies it, where one can be had.
		if refused := p.ownCrew(fe, a, hubs, now); refused != nil {
			fe.Failed = "no crew is with " + a.name + " at " + fe.From + ": " + laws.Why(refused)
			return
		}
		move(nil)
		return
	}
	// It leaves when it can, when the aircraft has turned, and when the
	// crew is at the aircraft: from the minute its own leg was to leave.
	// free is the minute from which it can leave without the present.
	free := max(fe.Dep, a.crewAt, a.hold)
	if a.in >= 0 {
		free = max(free, a.in+FerryTurn)
	}
	fe.Out = max(free, now, 1)
	fe.In = fe.Out + fe.Block
	fe.crewLine, fe.crewDuty, fe.crewPart = dr.line, dr.n, dr.part
	staff := p.Staff
	// The crew's duty as it stands, with the ferry in it.
	var v crew.Verdict
	r := p.flownRef(dr, dr.relief, dr.report, append(append([]crew.Leg(nil), dr.extra...), leg()))
	r.Ends = fe.To
	p.rest(dr, &r)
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
	// for the callout. The reserve is called 1 time, at the minute from
	// which the ferry could leave in the pass that first asked, and that
	// minute stands when the plan is made again (ownCrew).
	called := fe.Out
	if fe.Callout {
		called = fe.CalledAt
	}
	fe.Out = max(free, called+ReserveCall, now, 1)
	fe.In = fe.Out + fe.Block
	report := p.report(fe.Carrier, fe.Out)
	rr := p.flownRef(dr, dr.relief+1, report, []crew.Leg{leg()})
	rr.Ends = fe.To
	answered := false
	if staff != nil {
		answered = staff.Reserve(rr, fe.From)
	} else {
		answered = hubs[fe.Carrier] == fe.From
	}
	if !answered {
		fe.Out, fe.In = 0, 0
		// Pilots of the ferry's own, where they can be had: reserves at a
		// crew base who come on call later, or pilots who ride to it.
		if p.ownCrew(fe, a, hubs, now) == nil {
			move(nil)
			return
		}
		fe.Failed = "the crew at " + fe.From + " cannot fly it: " + v.Reason
		return
	}
	fe.Reserve = true
	fe.Callout, fe.CalledAt = true, called
	dr.start, dr.relief, dr.report, dr.extra = dr.k+1, dr.relief+1, report, []crew.Leg{leg()}
	land(dr)
}

// failFerry has a ferry that has not left not fly, with the reason. The
// pilots that the roster named for it go back on call.
func (p *Plan) failFerry(fe *Ferry, a *acRun, why string) {
	if fe.own && p.Staff != nil {
		p.Staff.Unassign(p.ferryDuty(fe, time.Time{}, a.equipment, a.seats))
	}
	fe.Out, fe.In, fe.Reserve, fe.own, fe.Failed = 0, 0, false, false, why
}

// rework works the lines that are joined with one line again, and returns
// the legs whose fate changed. The caller holds the lock.
func (p *Plan) rework(m *world.Manifest, line string, now int) []world.Flight {
	return p.reworkLines(m, p.group(line), now)
}

// reworkLines works some lines again, and then each line that has a crew
// from one of their aircraft in another state than it was worked with
// (follow). It returns the legs whose fate changed, on all of those lines.
// The caller holds the lock.
func (p *Plan) reworkLines(m *world.Manifest, group []string, now int) []world.Flight {
	changed, _ := p.reworkWas(m, group, now)
	return changed
}

// reworkWas is reworkLines, and returns also the fate that each leg of
// the lines that were worked had before.
func (p *Plan) reworkWas(m *world.Manifest, group []string, now int) ([]world.Flight, map[string]Flight) {
	all, _ := p.lines(m)
	before := map[string]Flight{}
	var worked []string
	note := func(lines []string) {
		for _, lk := range lines {
			fresh := false
			for _, f := range all[lk] {
				if _, ok := before[Key(f)]; ok {
					continue
				}
				if pf := p.Flights[Key(f)]; pf != nil {
					before[Key(f)] = *pf
					fresh = true
				}
			}
			if fresh {
				worked = append(worked, lk)
			}
		}
	}
	note(group)
	p.work(m, group, now, true)
	p.follow(m, now, note)
	p.Summary.Duties = p.dutiesCut + p.Summary.Reserves
	var changed []world.Flight
	for _, lk := range worked {
		for _, f := range all[lk] {
			pf := p.Flights[Key(f)]
			b, ok := before[Key(f)]
			if pf == nil || !ok {
				continue
			}
			if b.DepDelay != pf.DepDelay || p.landsLater(f, b, pf) || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve || b.Reason != pf.Reason {
				changed = append(changed, f)
			}
		}
	}
	return changed, before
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
	return p.SwapFrom(m, carrier, a, b, now, -1)
}

// SwapFrom is Swap from a later minute of the day: each of the 2 aircraft
// has the other's legs that the schedule has leave at that minute or
// after. A desk plans a swap with it before the 2 aircraft are together.
func (p *Plan) SwapFrom(m *world.Manifest, carrier, a, b string, now, from int) ([]world.Flight, error) {
	if p == nil {
		return nil, fmt.Errorf("the day has no plan")
	}
	p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.swap(m, carrier, a, b, now, from)
}

// swap is SwapFrom with the lock held.
func (p *Plan) swap(m *world.Manifest, carrier, a, b string, now, from int) ([]world.Flight, error) {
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
	// Every leg that is a's or b's now: their own lines, and the legs that
	// an earlier swap gave them. Such a leg is of a line that the swap
	// joined with the aircraft's own.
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
	for _, t := range []string{a, b} {
		for _, lk := range p.beside(lineKey(carrier, t)) {
			add(lk)
		}
	}
	moved := 0
	for _, f := range legs {
		key := Key(f)
		pf := p.Flights[key]
		if pf == nil || away(f, pf, now) || f.DepMin < from || (pf.Cancelled && !pf.own()) || (pf.Cancelled && p.released[key]) {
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
			p.ownLeg(key)
		} else {
			p.giveLeg(key, to, lineKey(f.Carrier, f.Tail))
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
	var keys []string
	for lk := range group {
		keys = append(keys, lk)
	}
	sort.Strings(keys)
	return p.reworkLines(m, keys, now), nil
}

// SwapCovered is Swap for the lever of a seat: the swap is made only when
// each leg that had an aircraft has one after it. A swap that leaves a
// leg with no aircraft is taken back with the same swap, and the day is
// as it was. The error is then the refusal of the flight's machine for the
// first such leg: the move that takes another aircraft needs an aircraft
// at the airport of the leg. The desk's own recovery tries a swap and a
// ferry together, and does not come here (Recover).
func (p *Plan) SwapCovered(m *world.Manifest, carrier, a, b string, now int) ([]world.Flight, error) {
	if p == nil {
		return nil, fmt.Errorf("the day has no plan")
	}
	all, _ := p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	none := func() map[string]bool {
		out := map[string]bool{}
		for _, lk := range p.linesOf(all, carrier) {
			for _, f := range all[lk] {
				if pf := p.Flights[Key(f)]; pf != nil && pf.NoAircraft() {
					out[Key(f)] = true
				}
			}
		}
		return out
	}
	had := none()
	changed, err := p.swap(m, carrier, a, b, now, -1)
	if err != nil {
		return nil, err
	}
	var lost []world.Flight
	for _, f := range changed {
		if pf := p.Flights[Key(f)]; pf.NoAircraft() && !had[Key(f)] {
			lost = append(lost, f)
		}
	}
	if len(lost) == 0 {
		return changed, nil
	}
	sort.Slice(lost, func(i, j int) bool {
		if lost[i].DepMin != lost[j].DepMin {
			return lost[i].DepMin < lost[j].DepMin
		}
		return Key(lost[i]) < Key(lost[j])
	})
	var parts []string
	for _, f := range lost[:min(3, len(lost))] {
		parts = append(parts, fmt.Sprintf("%s%s from %s (%s)", f.Carrier, shortNumber(f.Number), f.From, strings.TrimPrefix(p.Flights[Key(f)].Reason, reasonNoAircraft+": ")))
	}
	if len(lost) > 3 {
		parts = append(parts, fmt.Sprintf("and %d more", len(lost)-3))
	}
	why := fmt.Sprintf("with the swap of %s and %s, %d legs that have an aircraft have none: %s", a, b, len(lost), strings.Join(parts, ", "))
	p.swap(m, carrier, a, b, now, -1) //nolint:errcheck
	first := lost[0]
	return nil, laws.FlightDay.Refuse(first.Carrier+first.Number+" from "+first.From, laws.FlightScheduled, laws.FlightReassign, why)
}

// AddFerryCovered is AddFerry for a lever: the ferry is made only when
// each leg that had an aircraft has one after it, as a swap is
// (SwapCovered). A ferry that takes an aircraft away from legs that it
// was to fly is taken back, and the day is as it was. The error is then
// the refusal of the aircraft's machine, with the first legs that would
// have no aircraft. A ferry that the plan does not fly for another cause
// comes back with its Failed and no error, as AddFerry gives it. The
// desk's own recovery tries a swap and a ferry together, and does not
// come here (Recover).
func (p *Plan) AddFerryCovered(m *world.Manifest, fe Ferry, now int) (Ferry, []world.Flight, error) {
	if p == nil {
		return fe, nil, nil
	}
	all, _ := p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	none := func() map[string]bool {
		out := map[string]bool{}
		for _, lk := range p.linesOf(all, fe.Carrier) {
			for _, f := range all[lk] {
				if pf := p.Flights[Key(f)]; pf != nil && pf.NoAircraft() {
					out[Key(f)] = true
				}
			}
		}
		return out
	}
	had := none()
	seq := p.ferrySeq
	got, changed := p.addFerry(m, fe, now)
	if got.Failed != "" {
		return got, changed, nil
	}
	var lost []world.Flight
	for _, f := range changed {
		if pf := p.Flights[Key(f)]; pf.NoAircraft() && !had[Key(f)] {
			lost = append(lost, f)
		}
	}
	if len(lost) == 0 {
		return got, changed, nil
	}
	sort.Slice(lost, func(i, j int) bool {
		if lost[i].DepMin != lost[j].DepMin {
			return lost[i].DepMin < lost[j].DepMin
		}
		return Key(lost[i]) < Key(lost[j])
	})
	var parts []string
	for _, f := range lost[:min(3, len(lost))] {
		parts = append(parts, fmt.Sprintf("%s%s from %s", f.Carrier, shortNumber(f.Number), f.From))
	}
	if len(lost) > 3 {
		parts = append(parts, fmt.Sprintf("and %d more", len(lost)-3))
	}
	count := fmt.Sprintf("%d legs that have an aircraft have none", len(lost))
	if len(lost) == 1 {
		count = "1 leg that has an aircraft has none"
	}
	why := fmt.Sprintf("with the ferry of %s from %s to %s, %s: %s", got.Aircraft, got.From, got.To, count, strings.Join(parts, ", "))
	// The ferry is taken back with its number: the next ferry of the day
	// has the number that this one had.
	p.removeFerry(m, got.Carrier, got.Aircraft, got.Number, now)
	p.ferrySeq = seq
	return got, nil, laws.Airframe.Refuse(got.Aircraft, laws.AircraftReady, laws.AircraftTake, why)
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
	// A ferry is for the day's flights. The plan flies none for a flight
	// that is off, and none of an aircraft that has no leg on the day:
	// it works a ferry with the legs of the aircraft's line.
	if pf := p.Flights[fe.Before]; fe.Before != "" && pf != nil && pf.Off {
		fe.Failed = "the flight that it is for is " + pf.Reason
		return fe, nil
	}
	all, _ := p.lines(m)
	if len(all[lk]) == 0 {
		fe.Failed = "the aircraft has no flight on the day"
		return fe, nil
	}
	// A leg ends at an airport of the world.
	if !p.isAirport(m, fe.To) {
		fe.Failed = fe.To + " is no airport of the world"
		return fe, nil
	}
	// A ferry that names no flight is for the first leg of its aircraft
	// that has no aircraft and leaves from where the ferry lands: that leg
	// waits for it, as the leg of a ferry that names one. Until 31 December
	// 2026 such a leg was worked at its own time, before a ferry that could
	// leave only after it, and stayed cancelled for an aircraft that was on
	// its way.
	if fe.Before == "" {
		first := -1
		for _, l := range p.group(lk) {
			for _, g := range all[l] {
				pg := p.Flights[Key(g)]
				// A leg that a limit of a defect stops has its aircraft at
				// its airport, and waits for no ferry.
				if pg == nil || g.From != fe.To || p.aircraft(g) != fe.Aircraft || !pg.NoAircraft() || pg.ForLimit() || p.released[Key(g)] {
					continue
				}
				if first < 0 || g.DepMin < first {
					first, fe.Before = g.DepMin, Key(g)
				}
			}
		}
	}
	f := fe
	p.ferries[lk] = append(p.ferries[lk], &f)
	changed := p.rework(m, lk, now)
	if f.Failed == "" && f.Out >= p.od.Ends(fe.Carrier) {
		// The plan is of 1 day, and the next day does not have a ferry
		// that this day did not fly.
		f.Failed = "it cannot leave before midnight"
	}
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
			if fe.own && p.Staff != nil {
				p.Staff.Unassign(p.ferryDuty(fe, time.Time{}, "", 0))
			}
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
		// A ferry is of the line of its aircraft, and an aircraft with no
		// leg on the day has no line in the schedule: the ferries are
		// read as they are kept, and a day has few.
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
		if pf := p.Flights[Key(f)]; pos.Failed == "" && pf != nil && pf.Cancelled {
			// The plan cancelled the leg before it asked for a crew: for
			// its aircraft, or because the roster gave its duty no crew.
			// The answer once said that the leg's own crew can fly it.
			pos.Failed = "the plan asks no positioned crew for the leg: " + pf.Reason
		}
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
	return p.fleetOfType(m, carrier, now, "")
}

// fleetOfType is fleet for the aircraft of 1 type, and for each aircraft
// when the type is "". An aircraft flies the legs of its own type only: a
// swap is of 2 aircraft of 1 type. The lines of the other types have no
// leg of these aircraft, and the list has each aircraft as fleet has it.
func (p *Plan) fleetOfType(m *world.Manifest, carrier string, now int, typ string) []Tail {
	all, _ := p.lines(m)
	type item struct {
		f     world.Flight
		ferry *Ferry
		at    int
	}
	by := map[string][]item{}
	// before is the leg before each leg on its line, by their keys.
	before := map[string]string{}
	var tails []string
	for _, lk := range p.linesOf(all, carrier) {
		if typ != "" && typeOf(all, carrier, lk[len(carrier)+1:]) != typ {
			continue
		}
		tails = append(tails, lk[len(carrier)+1:])
		for i, f := range all[lk] {
			a := p.aircraft(f)
			by[a] = append(by[a], item{f: f, at: workedAt(f, p.Flights[Key(f)])})
			if i > 0 {
				before[Key(f)] = Key(all[lk][i-1])
			}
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
		if at, ok := p.starts[lineKey(carrier, name)]; ok {
			t.At = at
		}
		items := by[name]
		sort.SliceStable(items, func(i, j int) bool { return items[i].at < items[j].at })
		// The aircraft is followed as the pass follows it, up to the next
		// leg that it is to fly: a leg that left moves it, a leg that the
		// day cancelled leaves it, and a gap in its line's own legs is
		// taken for a positioning that the schedule does not have, when the
		// aircraft flew the leg before the gap (workLeg).
		onLine, last, lastKey := false, "", ""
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
			if onLine && last == line && lastKey == before[Key(f)] && t.At != f.From {
				t.At, t.Airborne = f.From, false
			}
			switch {
			case pf.Cancelled && p.rec[Key(f)].Cancelled:
				if t.At == f.From {
					t.At, onLine, last, lastKey = f.To, true, line, Key(f)
				}
			case pf.Cancelled:
				onLine = false
			default:
				t.At, t.Since = f.To, f.ArrMin+pf.ArrDelay
				t.Airborne = t.Since > now
				onLine, last, lastKey = true, line, Key(f)
				if pf.Divert != "" {
					// The leg lands at another airport, and the aircraft
					// is there, as the pass has it (flew).
					t.At, onLine = pf.Divert, false
				}
			}
		}
		if len(t.Next) == 0 {
			t.Idle = max(t.Since, 0)
		}
		out = append(out, t)
	}
	return out
}
