package sim

// The picture of a carrier's day for the laws of a day of flying
// (internal/laws). The picture is made from the plan, the roster and the
// clock, and the laws know none of the 3. Each limit in it is a constant
// of the model: the turn that the plan gives a leg, the speed of the type
// and the taxi times of an airport, the connection of a crew, and the
// limits of a duty.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/dispatch"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// lawTaxi is the least minutes that a leg has on the ground at its 2 ends:
// the taxi out and the taxi in of an airport of fewer than 206 departures
// a day (internal/airport, Taxi).
const lawTaxi = 11 + 5

// lawBlock is the least minutes of a leg of a type over a distance: the
// great circle at the speed of the type, and the taxi at the 2 ends. The
// world has no wind.
func lawBlock(equipment string, seats, km int) int {
	speed := dispatch.Of(equipment, seats, nil).SpeedKMH
	if speed <= 0 || km <= 0 {
		return 0
	}
	return int(float64(km)/speed*60) + lawTaxi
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
	type dutyLeg struct {
		id      string
		at      int
		rank    int
		reserve bool
		flies   bool
		f       *world.Flight
	}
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
			Cancelled: fate.Cancelled, Final: v.Final, Left: fate.Left, Turn: v.Turn, Earliest: f.DepMin}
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
			// less the minutes that the leg makes up in the air.
			l.MinBlock = min(lawBlock(f.Equipment, f.Seats, f.KM), f.ArrMin-f.DepMin-fate.Recover)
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
		l.GateArr = l.Arr - fate.Hold - fate.DeIce - max(fate.Queue, 0) - fate.GateWait - fate.Bus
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
			byDuty[id] = append(byDuty[id], dutyLeg{id: l.ID, at: f.DepMin, rank: 1, reserve: fate.Reserve, flies: !fate.Cancelled, f: &v.Flight})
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
			at := fe.Dep
			for i := range legs {
				if dayplan.Key(legs[i].Flight) == fe.Before && legs[i].Flight.DepMin < at {
					at = legs[i].Flight.DepMin
				}
			}
			byDuty[id] = append(byDuty[id], dutyLeg{id: l.ID, at: at, reserve: fe.Reserve, flies: true})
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
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].at != list[j].at {
				return list[i].at < list[j].at
			}
			return list[i].rank < list[j].rank
		})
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
				m := member(sm, st, start)
				if came && sm.Called && len(m.Tasks) == 0 && dl.f != nil {
					// A reserve from another crew base rides a flight to
					// the station of the leg.
					if pos, ok := p.Positioned(*dl.f); ok && pos.Used {
						m.Tasks = append(m.Tasks, laws.Task{Leg: lawID(pos.On), Ride: true})
					}
				}
				m.Tasks = append(m.Tasks, laws.Task{Leg: dl.id})
			}
		}
	}
	sort.Strings(order)
	for _, id := range order {
		pic.Members = append(pic.Members, *members[id])
	}
	return pic
}

// lawsNow is the violations of the laws in a carrier's day at the present.
func (s *Sim) lawsNow(code string) []laws.Violation { return laws.Check(s.lawsPicture(code)) }

// flightState is the state of a flight of today in the machine of the day
// of a flight (laws.FlightDay), at a minute of its carrier's day. A flight
// whose time of departure has passed is out, also when the loop has not
// flown it yet.
func (s *Sim) flightState(f world.Flight, now int) laws.State {
	fate := s.fateOf(f)
	l := laws.Leg{Cancelled: fate.Cancelled, Final: fate.Cancelled && s.heard(f), Dep: f.DepMin + fate.DepDelay, Arr: f.ArrMin + fate.ArrDelay, Diverted: fate.Divert != ""}
	l.Left = fate.Left || (!fate.Cancelled && l.Dep <= now)
	return laws.FlightStateOf(l, now)
}
