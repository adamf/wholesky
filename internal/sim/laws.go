package sim

// The picture of a carrier's day for the laws of a day of flying
// (internal/laws). The picture is made from the plan, the roster and the
// clock, and the laws know none of the 3. Each limit in it is a constant
// of the model: the turn that the plan gives a leg, the speed of the type
// and the taxi times of an airport, the connection of a crew, and the
// limits of a duty.

import (
	"context"
	"fmt"
	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/host"
	"sort"
	"strings"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// lawBlock is the least minutes of a leg of a type over a distance. It is
// the 1 function of the time of a leg (internal/equipment, LeastBlock):
// the route at the speed of the type, and the least minutes on the ground
// at the 2 ends. The world has no wind.
func lawBlock(code string, seats, km int) int {
	return equipment.LeastBlock(code, seats, km)
}

// lawID names a leg in a picture.
func lawID(f world.Flight) string { return flightName(f) }

// lawsPicture is the picture of a carrier's day at the present.
func (s *Sim) lawsPicture(code string) laws.Picture {
	return s.lawsPictureAt(code, s.minuteOf(code))
}

// lawsPictureAt is the picture of a carrier's day at a minute.
func (s *Sim) lawsPictureAt(code string, now int) laws.Picture {
	p := s.dayPlan(code)
	pic := laws.Picture{Carrier: code, Now: now, Limits: laws.Limits{CrewConnect: dayplan.CrewConnect, PositionConnect: dayplan.PositionConnect}}
	if p == nil {
		return pic
	}
	if p.Replay {
		// The record is trusted: a crew that the plan has change aircraft
		// did so in the time that the record has (crewConnect).
		pic.Limits.CrewConnect = 0
	}
	legs := p.LawLegs(s.Manifest, code)
	starts := p.Starts()
	seen := map[string]bool{}
	byDuty := map[string][]dutyLeg{}
	for i := range legs {
		v := &legs[i]
		f, fate := v.Flight, v.Fate
		if f.Tail != "" && !seen[f.Tail] {
			seen[f.Tail] = true
			a := laws.Aircraft{Tail: f.Tail, Start: f.From}
			if at, ok := starts[code+"/"+f.Tail]; ok {
				a.Start = at
			}
			pic.Aircraft = append(pic.Aircraft, a)
		}
		l := laws.Leg{ID: lawID(f), Aircraft: v.Aircraft, From: f.From, To: f.To,
			SchedDep: f.DepMin, SchedArr: f.ArrMin, Dep: f.DepMin + fate.DepDelay, Arr: f.ArrMin + fate.ArrDelay,
			Cancelled: fate.Cancelled, Final: v.Final || (fate.Cancelled && s.cancellationHeard(f)), Left: fate.Left, Turn: v.Turn, Earliest: f.DepMin}
		if fate.Divert != "" {
			l.To, l.Diverted = fate.Divert, true
		}
		if v.GapAfter != "" && p.Replay {
			// The record of a recorded day has legs of 1 tail that do not
			// join, and no positioning flight between them. The plan trusts
			// the record. On each other day a gap is a violation: no
			// aircraft is at a place without a leg that brought it.
			for j := range legs {
				if dayplan.Key(legs[j].Flight) == v.GapAfter {
					l.GapAfter = lawID(legs[j].Flight)
				}
			}
		}
		if !p.Replay {
			// The least block is no more than the block of the schedule,
			// less the minutes that the leg makes up in the air, and less
			// those that it makes up on the ground. The block of a schedule
			// has a reference wait for the runway in it, and a leg that
			// waits less than that makes up delay: its Queue is under 0
			// (dayplan, landed). Until 1 January 2027 the least had the
			// minutes of the air and not those of the ground, and 73 legs
			// of a world of 4,752 were 1 to 3 minutes under it.
			l.MinBlock = min(lawBlock(f.Equipment, f.Seats, f.KM), f.ArrMin-f.DepMin-fate.Recover+min(fate.Queue, 0))
		} else {
			// A recorded leg leaves and lands as the record has it.
			l.Earliest = min(l.Earliest, f.DepMin+v.Standing)
		}
		if fate.ATFM > 0 {
			l.Slot = f.DepMin + fate.ATFM
		}
		if l.SlotAt = fate.CTA; l.SlotAt == 0 {
			l.SlotAt = fate.CTOT
		}
		// What the desk had when it decided on the crew at the gate: the
		// leg before the tower's hold and the de-icing, and its arrival
		// before those, the wait for the runway, a hold in the air and the
		// wait for a gate.
		l.GateDep = l.Dep - fate.Hold - fate.DeIce
		l.GateArr = l.Arr - fate.Hold - fate.DeIce - max(fate.Queue, 0) - fate.AirHold - fate.GateWait - fate.Bus
		l.Waits = []laws.Wait{{Cause: "its own delay or its slot", Min: v.Standing}, {Cause: "late aircraft", Min: fate.LateAircraft},
			{Cause: "late crew", Min: fate.LateCrew}, {Cause: "night rule", Min: fate.Curfew}, {Cause: "remote stand", Min: fate.Stand},
			{Cause: "tower", Min: fate.Hold}, {Cause: "de-icing", Min: fate.DeIce}, {Cause: "defect", Min: fate.Fix}}
		if fate.Reserve && !fate.ByHand {
			// The callout of a reserve, or the ride of a crew that was
			// positioned for the leg.
			call := dayplan.ReserveCall
			if pos, ok := p.Positioned(f); ok && pos.Used {
				call = max(pos.Arrives+dayplan.PositionConnect-f.DepMin, 0)
			}
			l.Waits = append(l.Waits, laws.Wait{Cause: "reserve crew", Min: call})
		}
		if s.Workforce != nil {
			l.Fleet = string(workforce.FleetOf(f.Equipment, f.Seats, f.ArrMin-f.DepMin >= dayplan.LongHaulMin))
		}
		pic.Legs = append(pic.Legs, l)
		tail := f.Tail
		if fate.DutyTail != "" {
			tail = fate.DutyTail
		}
		if fate.Duty > 0 && tail != "" {
			id := fmt.Sprintf("%s/%s/%d", code, tail, fate.Duty)
			// The legs and the ferries of a duty are in the order of their
			// departures as the plan has them: a ferry is flown at its own
			// minute, which can be hours after the minute for which it was
			// asked.
			byDuty[id] = append(byDuty[id], dutyLeg{id: l.ID, at: l.Dep, rank: 1, reserve: fate.Reserve, flies: !fate.Cancelled, f: &v.Flight})
		}
	}
	sort.Slice(pic.Aircraft, func(i, j int) bool { return pic.Aircraft[i].Tail < pic.Aircraft[j].Tail })
	// The ferries. A ferry has no time of a schedule: its time is the
	// minute from which it was asked to leave.
	ferryDuty := map[string]string{} // the ferry's own duty, by its leg
	for _, fe := range p.Ferries(code) {
		if !fe.Flew() {
			continue
		}
		l := laws.Leg{ID: code + fe.Number, Ferry: true, Aircraft: fe.Aircraft, From: fe.From, To: fe.To,
			SchedDep: fe.Out, SchedArr: fe.In, Dep: fe.Out, Arr: fe.In, Left: fe.Gone(now), Turn: dayplan.FerryTurn, Earliest: fe.Dep}
		if s.Workforce != nil && s.Workforce.Roster(code) != nil {
			// A ferry is a leg with a crew on it: 2 pilots, and no cabin
			// crew on an empty aircraft. A ferry that the picture gives no
			// pilot breaks L5.
			l.Needs = map[string]int{string(workforce.Captain): 1, string(workforce.FirstOfficer): 1}
		}
		if a, okA := s.airports[fe.From]; okA {
			if b, okB := s.airports[fe.To]; okB {
				typ, seats := "", 0
				for i := range legs {
					if legs[i].Flight.Tail == fe.Aircraft {
						typ, seats = legs[i].Flight.Equipment, legs[i].Flight.Seats
						break
					}
				}
				l.MinBlock = min(lawBlock(typ, seats, int(kmBetween(a.Lat, a.Lon, b.Lat, b.Lon))), s.ferryBlock(fe.From, fe.To))
			}
		}
		pic.Legs = append(pic.Legs, l)
		line, n, own := fe.CrewDuty()
		switch {
		case own:
			num := 9000
			fmt.Sscanf(fe.Number, "%d", &num) //nolint:errcheck
			ferryDuty[l.ID] = fmt.Sprintf("%s/%s/%d", code, fe.Aircraft, num)
			if fe.Ride != nil {
				ferryDuty[l.ID+" ride"] = lawID(*fe.Ride)
			}
		case line != "":
			id := fmt.Sprintf("%s/%d", line, n)
			byDuty[id] = append(byDuty[id], dutyLeg{id: l.ID, at: fe.Out, reserve: fe.Reserve, flies: true})
		}
	}
	if s.Workforce == nil || s.Workforce.Roster(code) == nil {
		return pic
	}
	// The crews, by name. Each leg of a duty has the members of the stage
	// that the duty is in at the leg: a leg with a reserve begins a stage.
	pic.Crewed = true
	byLeg := map[string]*laws.Leg{}
	for i := range pic.Legs {
		byLeg[pic.Legs[i].ID] = &pic.Legs[i]
	}
	members := map[string]*laws.Member{}
	var order []string
	release := int(dayplan.Release / time.Minute)
	member := func(sm workforce.StageMember, st workforce.Stage, start string) *laws.Member {
		m := members[sm.ID]
		if m == nil {
			m = &laws.Member{ID: sm.ID, Position: string(sm.Group), Fleet: string(sm.Fleet), Base: sm.Base, Start: start, Sick: sm.Sick, Release: release}
			if sm.At != "" {
				// The roster has the member's place: the day before ended
				// there. It is the 1 source of where a member begins a day.
				m.Start, m.Night = sm.At, true
			}
			if !p.Replay && sm.Group != workforce.FlightAttendant {
				// The limits of a pilot. A cabin crew is not over its limit
				// when the day runs late (14 CFR 121.467(b)(14)), and the
				// record of a recorded day is not held to the limits.
				m.Report, m.FDP, m.Block = int(st.Report.Sub(p.Day)/time.Minute), st.FDP, st.Block
			}
			members[sm.ID] = m
			order = append(order, sm.ID)
		}
		return m
	}
	needOf := func(dc workforce.DutyCrew) map[string]int {
		out := map[string]int{}
		for g, n := range dc.Need {
			if n > 0 {
				out[string(g)] = n
			}
		}
		return out
	}
	for _, dc := range s.Workforce.DutyCrews(code) {
		list := byDuty[dc.ID]
		if len(list) == 0 {
			// A ferry's own duty has the name of the ferry.
			for leg, id := range ferryDuty {
				if id != dc.ID || strings.HasSuffix(leg, " ride") {
					continue
				}
				byLeg[leg].Needs = needOf(dc)
				for _, sm := range dc.Stages[0].Members {
					m := member(sm, dc.Stages[0], sm.Base)
					if ride, ok := ferryDuty[leg+" ride"]; ok {
						m.Tasks = append(m.Tasks, laws.Task{Leg: ride, Ride: true})
					}
					m.Tasks = append(m.Tasks, laws.Task{Leg: leg})
				}
			}
			continue
		}
		list = inDutyOrder(list)
		stage := 0
		for _, dl := range list {
			if !dl.flies {
				continue
			}
			came := false
			if dl.reserve && stage < len(dc.Stages)-1 {
				stage, came = stage+1, true
			}
			st := dc.Stages[stage]
			l := byLeg[dl.id]
			if !l.Ferry {
				l.Needs = needOf(dc)
			}
			for _, sm := range st.Members {
				start := dc.From
				if sm.Called {
					start = sm.Base
				}
				// A member of the crew that the roster first gave the duty
				// reported when the duty began, also when the first leg
				// that the member flies is after a callout: the members who
				// were at the station wait for the member who is sent.
				own := st
				if stage > 0 && !sm.Called {
					own = dc.Stages[0]
				}
				m := member(sm, own, start)
				if came && sm.Called && len(m.Tasks) == 0 && dl.f != nil {
					// A reserve from another crew base rides a flight to
					// the station of the leg. A member of the duty's own
					// base is at the station, and rides nothing.
					if pos, ok := p.Positioned(*dl.f); ok && pos.Used && sm.Base == pos.Base {
						m.Tasks = append(m.Tasks, laws.Task{Leg: lawID(pos.On), Ride: true})
					}
				}
				m.Tasks = append(m.Tasks, laws.Task{Leg: dl.id})
			}
		}
	}
	// A member whose first leg that flies leaves the member's own base
	// began the day at that base. The crew of a duty that begins at another
	// station reports at its base when the night left the aircraft of the
	// duty there (dayplan, reportAtAircraft). Until 1 January 2027 the
	// picture had such a member at the first station of the duty, and the
	// leg from the base broke L4.
	// The tasks of a member are the legs that fly, in the order of their
	// departures.
	for _, m := range members {
		if len(m.Tasks) == 0 || m.Night {
			continue
		}
		if l := byLeg[m.Tasks[0].Leg]; l != nil && l.From == m.Base {
			m.Start = m.Base
		}
	}
	// The rides of the day: a member who rides home at the end of a
	// pairing, or to the station of a duty of the next day. Each flight of
	// a ride is a task. A flight of another carrier is not a leg of this
	// picture, and the laws do not hold the member against it.
	first := s.Workforce.FirstDay(code)
	for _, rd := range s.Workforce.Rides(code) {
		m := members[rd.Member]
		if m == nil {
			m = &laws.Member{ID: rd.Member, Position: string(rd.Group), Fleet: string(rd.Fleet), Base: rd.Base, Start: rd.From, Night: !first, Release: release}
			members[rd.Member] = m
			order = append(order, rd.Member)
		}
		// The member goes as far as the flights of the ride carry the
		// member, at the times of the day as it is now: a flight that does
		// not fly, or that leaves before the member can be off the flight
		// before it, is no task, and no flight after it is. The roster
		// puts the member by the same rule when the day ends (workforce,
		// Carried and turn).
		for _, f := range rd.Legs[:workforce.Carried(rd.Legs, s.rideFlew)] {
			l := byLeg[lawID(f)]
			if l != nil && l.Cancelled {
				// The picture has the leg cancelled, and the plan of its
				// day does not yet: the member goes no further.
				break
			}
			if l == nil {
				// A flight of another carrier is no leg of this picture.
				// When it is the first of the ride, the member is where it
				// lands. Until 1 January 2027 the picture left the member
				// at the first airport, and the next flight of the ride,
				// from the airport of the connection, broke L4.
				if len(m.Tasks) == 0 {
					m.Start, m.Night = f.To, false
				}
				continue
			}
			m.Tasks = append(m.Tasks, laws.Task{Leg: lawID(f), Ride: true})
		}
	}
	sort.Strings(order)
	for _, id := range order {
		pic.Members = append(pic.Members, *members[id])
	}
	return pic
}

// dutyLeg is a leg or a ferry of a duty in the picture of the laws: its
// name, the minute at which the plan has it leave, and for a leg the
// flight. A ferry has rank 0 and no flight.
type dutyLeg struct {
	id      string
	at      int
	rank    int
	reserve bool
	flies   bool
	f       *world.Flight
}

// inDutyOrder puts the legs and the ferries of a duty in the order in
// which their crews are: the legs in the order of the schedule, and a
// ferry at the minute at which it leaves. The roster has the crews of a
// duty as stages, 1 for each callout, in the order in which the plan
// asked for them, and the plan asks in the order of the schedule. A leg
// that a swap gave to another aircraft can leave before an earlier leg of
// its duty, with a reserve crew: it is still after that leg in the duty.
// Such a leg has the minute of the leg before it for the order.
//
// Until 1 January 2027 the order was that of the departures as flown. On
// a calm day of the default world US135 from Washington, the fifth leg of
// a duty, left at 1947 with a reserve crew, before the second leg of the
// duty left Charlotte at 2008. The picture then had the reserve crew on
// the second leg and the first crew on no leg after it: 18 breaches of
// the law of a crew member's place, and each was a fault of the picture.
func inDutyOrder(list []dutyLeg) []dutyLeg {
	var legs, out []dutyLeg
	for _, dl := range list {
		if dl.f == nil {
			out = append(out, dl)
			continue
		}
		legs = append(legs, dl)
	}
	sort.SliceStable(legs, func(i, j int) bool {
		if legs[i].f.DepMin != legs[j].f.DepMin {
			return legs[i].f.DepMin < legs[j].f.DepMin
		}
		return legs[i].id < legs[j].id
	})
	for i := range legs {
		if i > 0 && legs[i].at < legs[i-1].at {
			legs[i].at = legs[i-1].at
		}
	}
	out = append(out, legs...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].at != out[j].at {
			return out[i].at < out[j].at
		}
		return out[i].rank < out[j].rank
	})
	return out
}

// rideFlew says a flight that a crew member rode as a passenger has flown
// to its destination: the plan of the flight's day does not have it
// cancelled or diverted. out and in are the minutes at which the plan has
// it leave and land. The roster asks it when the day ends
// (workforce.SetFlew), and the picture of the laws for each ride of the
// day.
func (s *Sim) rideFlew(f world.Flight) (ok bool, out, in int) {
	return rideIn(s.flightPlan(f), f)
}

// rideIn is rideFlew by a plan.
func rideIn(p *dayplan.Plan, f world.Flight) (ok bool, out, in int) {
	fate := p.Of(f)
	return !fate.Cancelled && fate.Divert == "", f.DepMin + fate.DepDelay, f.ArrMin + fate.ArrDelay
}

// endPlan is the plan of the day of a carrier that ends, for a roster
// that closes the day: the plan that turnRosters names, and else the plan
// of the carrier's day.
func (s *Sim) endPlan(code string) *dayplan.Plan {
	if p := s.od.ending.Load(); p != nil {
		return p
	}
	return s.dayPlan(code)
}

// turnRosters closes the day of the rosters of some carriers whose own
// day turns, in a world by the local clock. old is the plan of the day
// that ends. The roster asks the world how that day was flown (SetFlew,
// SetFlown), and the answer is from old.
//
// Until 1 January 2027 the world answered from the plan of the carrier's
// day at that moment. The carriers were in the new day by then: the plan
// of the new day has no leg cancelled and none late, and each crew was
// where the schedule ends its duty. A crew whose last leg operations had
// cancelled was at the end of that leg, and its aircraft was not.
func (s *Sim) turnRosters(old *dayplan.Plan, codes []string) {
	if s.Workforce == nil {
		return
	}
	s.od.ending.Store(old)
	defer s.od.ending.Store(nil)
	for _, code := range codes {
		s.Workforce.NextDayOf(code)
	}
}

// watchRosters gives the roster the world's 2 answers for the end of a
// day: the flights of a ride that flew, and each duty as it was flown.
func (s *Sim) watchRosters() {
	if s.Workforce == nil {
		return
	}
	s.Workforce.SetFlew(func(f world.Flight) (bool, int, int) { return rideIn(s.endPlan(f.Carrier), f) })
	s.Workforce.SetFlown(func(code string) map[string]string { return s.endPlan(code).DutyEnds(s.Manifest, code) })
}

// lawsLive is the picture of a carrier's day at the present for a running
// world: a leg whose time of departure has come has left, as the plan
// takes it, also when the loop has not flown it yet.
func (s *Sim) lawsLive(code string) laws.Picture {
	pic := s.lawsPicture(code)
	for i := range pic.Legs {
		if l := &pic.Legs[i]; !l.Cancelled && l.Dep <= pic.Now {
			l.Left = true
		}
	}
	return pic
}

// lawsNow is the violations of the laws in a carrier's day at the present.
func (s *Sim) lawsNow(code string) []laws.Violation { return laws.Check(s.lawsPicture(code)) }

// flightSubject names a flight in a refusal and in a move.
func flightSubject(f world.Flight) string { return f.Carrier + f.Number + " from " + f.From }

// cancellationHeard says the world has heard the cancellation of a
// flight: the simulator announced it, the plan holds it as heard, or the
// carrier's departure control has the flight cancelled. It is the 1
// reader of that fact, for the machine of a flight and for the picture of
// the laws.
func (s *Sim) cancellationHeard(f world.Flight) bool {
	if s.heard(f) || s.flightPlan(f).Heard(f) {
		return true
	}
	t := s.Tenants[f.Carrier]
	return t != nil && !s.External(f.Carrier) && t.Cancelled(f, s.dateOf(f.Carrier))
}

// flightState is the state of a flight of today in the machine of the day
// of a flight (laws.FlightDay), at a minute of its carrier's day. It is the
// 1 reader of that state. A flight is cancelled when the world has heard
// its cancellation (cancellationHeard). It is uncovered when only the plan
// holds it cancelled. A flight whose time of departure has come is out,
// also when the loop has not flown it yet, and in at its time of arrival:
// the model has 1 time for out and off and 1 for on and in.
func (s *Sim) flightState(f world.Flight, now int) laws.State {
	fate := s.fateOf(f)
	heard := s.cancellationHeard(f)
	l := laws.Leg{Cancelled: fate.Cancelled || heard, Final: heard, Dep: f.DepMin + fate.DepDelay, Arr: f.ArrMin + fate.ArrDelay, Diverted: fate.Divert != ""}
	l.Left = fate.Left || (!l.Cancelled && l.Dep <= now)
	return laws.FlightStateOf(l, now)
}

// flightEvent is the move of the table that a command of a seat makes. A
// retime of a flight that is uncovered is the move that covers it: the
// flight gets an aircraft and a crew, and the new time is a fact of that
// move. The table has 1 way from uncovered to scheduled.
func flightEvent(is laws.State, on laws.Event) laws.Event {
	if is == laws.FlightUncovered && (on == laws.FlightRetime || on == laws.FlightReinstate) {
		return laws.FlightCover
	}
	return on
}

// askFlight asks the machine of a flight for an event of a command. It
// gives the state of the flight, and the *laws.Refusal when a flight in
// that state has no such move. The refusal lists the commands that a
// party can give for the flight in that state (Machine.Asked).
func (s *Sim) askFlight(f world.Flight, on laws.Event) (laws.State, error) {
	is := s.flightState(f, s.minuteOf(f.Carrier))
	if _, ok := laws.FlightDay.Move(is, flightEvent(is, on)); !ok {
		return is, laws.FlightDay.Refuse(flightSubject(f), is, on, "")
	}
	return is, nil
}

// refuseFlight is the refusal of an event whose needs do not hold. why is
// the need, with its figures.
func (s *Sim) refuseFlight(f world.Flight, on laws.Event, why string) *laws.Refusal {
	is := s.flightState(f, s.minuteOf(f.Carrier))
	return laws.FlightDay.Refuse(flightSubject(f), is, flightEvent(is, on), why)
}

// madeFlight is a move of a flight that was made.
func madeFlight(f world.Flight, was laws.State, on laws.Event, what string) laws.Made {
	on = flightEvent(was, on)
	mv, _ := laws.FlightDay.Move(was, on)
	return laws.Made{Class: laws.ClassFlight, Subject: flightSubject(f), Was: was, On: on, Is: mv.To, What: what}
}

// flightMoved tells a command the move of a flight that a lever made. The
// move is the one of the table that goes from the state that the flight
// was in to the state that it is in, by the first of the events that has
// such a move. It says no, and tells nothing, when the table has none:
// for its machine the flight is as it was.
func (s *Sim) flightMoved(ctx context.Context, f world.Flight, was laws.State, what string, events ...laws.Event) bool {
	is := s.flightState(f, s.minuteOf(f.Carrier))
	for _, on := range events {
		if mv, ok := laws.FlightDay.Move(was, on); ok && mv.To == is {
			airline.Made(ctx, laws.Made{Class: laws.ClassFlight, Subject: flightSubject(f), Was: was, On: on, Is: is, What: what})
			return true
		}
	}
	return false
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
