package dayplan

import (
	"testing"

	"github.com/adamf/jetway/pkg/recovery"

	"github.com/adamf/wholesky/internal/world"
)

// ridesTo gives flights as the rides of the pilots of each aircraft to a
// station, from the crew base base, in the order in which they are given.
func ridesTo(base string, on ...world.Flight) func(tail, station string) []Ride {
	return func(_, station string) []Ride {
		var out []Ride
		for _, f := range on {
			if f.To == station {
				out = append(out, Ride{Base: base, On: f})
			}
		}
		return out
	}
}

// ferryOf is what an aircraft of a problem says of a ferry from where it
// stands: the minute, and the flight that its pilots ride.
func ferryOf(pr recovery.Problem, tail string) [2]any {
	for _, ac := range pr.Aircraft {
		if ac.Tail == tail {
			return [2]any{ac.FerryFrom, ac.FerryRide}
		}
	}
	return [2]any{"no aircraft", tail}
}

// The problem of the desk that solves the day says for each aircraft when
// it can leave as a ferry from where it stands, by the plan's own rule for
// the pilots of a ferry. The day is threeLines at 0500, with N1 at Denver.
// Chicago is the crew base of UA. XX900 is a flight of another carrier
// from Chicago to Denver that lands at 0950.
//
// By hand, with a notice of 45 minutes, a callout of 90 and 30 minutes
// after a ride. N2 and N3 are at Chicago with no crew: reserves are called
// at 0500 and are there at 0630, minute 390. N1 is at Denver, which is no
// crew base: with no ride no pilots come, -1. With UA21 as the ride the
// aircraft names the flight, and the solver has the minute from its own
// plan. With XX900, which is no flight of the problem, the aircraft has
// the minute alone: 590 + 30 = 620. At 0710 the report for UA21, 0700,
// has passed: no pilots come. N3 is in the air then and says nothing, and
// N2 has reserves at 430 + 90 = 520.
//
// A seat cancels UA21. It is no ride, and no pilots come to N1. N2 stays
// at Chicago with the crew of UA21, which is at the aircraft from 0800:
// minute 480, and not the 390 of the reserves. The plan of the day flies
// a ferry of N2 that is asked for at 0500 at that minute, with that crew.
func TestTheProblemSaysWhenAnAircraftCanLeaveAsAFerry(t *testing.T) {
	m := threeLines()
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "XX", Hub: "ORD"})
	m.Flights = append(m.Flights, world.Flight{Carrier: "XX", Number: "0900", From: "ORD", To: "DEN", DepMin: 470, ArrMin: 590, Tail: "X1", Equipment: "738", Seats: 160})
	ride, other := m.Flights[2], m.Flights[5]
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "DEN"}})
	block := func(from, to string) int { return 120 }
	check := func(what string, pr recovery.Problem, want map[string][2]any) {
		t.Helper()
		for tail, w := range want {
			if got := ferryOf(pr, tail); got != w {
				t.Errorf("%s: %s can leave as a ferry from %v, want %v", what, tail, got, w)
			}
		}
	}
	pr := p.Problem(m, "UA", 300, SolveOptions{Block: block})
	check("with no ride", pr, map[string][2]any{"N1": {-1, ""}, "N2": {390, ""}, "N3": {390, ""}})
	if pr.Sit != PositionConnect {
		t.Errorf("the solver has a crew ready %d minutes after a flight that it rides, and the plan of the day %d", pr.Sit, PositionConnect)
	}
	check("with no ferry in the problem", p.Problem(m, "UA", 300, SolveOptions{}), map[string][2]any{"N1": {0, ""}, "N2": {0, ""}})
	check("with UA21 as the ride", p.Problem(m, "UA", 300, SolveOptions{Block: block, Rides: ridesTo("ORD", ride)}), map[string][2]any{"N1": {0, Key(ride)}, "N2": {390, ""}})
	check("with a ride of another carrier", p.Problem(m, "UA", 300, SolveOptions{Block: block, Rides: ridesTo("ORD", other, ride)}), map[string][2]any{"N1": {620, ""}})
	check("with a ride from a station that is no crew base", p.Problem(m, "UA", 300, SolveOptions{Block: block, Rides: ridesTo("BOS", ride)}), map[string][2]any{"N1": {-1, ""}})
	check("after the report for the ride", p.Problem(m, "UA", 430, SolveOptions{Block: block, Rides: ridesTo("ORD", ride)}), map[string][2]any{"N1": {-1, ""}, "N2": {520, ""}, "N3": {0, ""}})
	// The solver's plan with the ride: N1 has no flight that a ferry at
	// 1030 is in time for, and the plan has no ferry.
	if pl := recovery.Solve(p.Problem(m, "UA", 300, SolveOptions{Block: block, Rides: ridesTo("ORD", ride), Costs: recovery.Costs{DelayMinute: 100, Grace: 15, Cancel: 5000, Swap: 10, FerryMinute: 1}}), recovery.Options{}); pl.Count.Ferries != 0 {
		t.Errorf("the plan has %d ferries: want none", pl.Count.Ferries)
	}
	p.Update(ride, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N2", 300)
	pr = p.Problem(m, "UA", 300, SolveOptions{Block: block, Rides: ridesTo("ORD", ride)})
	check("with UA21 cancelled", pr, map[string][2]any{"N1": {-1, ""}, "N2": {480, ""}, "N3": {390, ""}})
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "ORD", To: "DEN", Dep: 300 + FerryNotice, Block: 120, Before: Key(m.Flights[3])}, 300)
	if fe.Failed != "" || fe.Out != 480 || fe.In != 600 || fe.Reserve {
		t.Errorf("the ferry of N2 in the day: %+v, want it out at 480 with the crew of UA21", fe)
	}
}

// The crew that the pass left with an aircraft is of 1 stand of the
// aircraft. N1 flies Chicago to Boston at 0700 and back, in at 1200.
//
// A seat cancels UA3, which leaves Chicago at 1300: its crew is at N1 from
// 1300. At 0500 N1 is at Chicago before UA1, and that crew is not there
// yet: the reserves, 390. At 1230 N1 is at Chicago again, and the crew of
// UA3 flies a ferry from 1300: 780, and the notice gives 750 + 45 = 795.
//
// A seat cancels UA0, which leaves Chicago at 0530: its crew is at N1 from
// 0530, and a ferry at 0500 has the notice, 345. At 1230 N1 has flown to
// Boston and back with that crew, and no crew is with it: the reserves,
// 750 + 90 = 840.
func TestTheCrewWithAnAircraftIsOfOneStand(t *testing.T) {
	block := func(from, to string) int { return 120 }
	opt := SolveOptions{Block: block}
	p, m := chainPlan(nil, chainLeg("0001", "N1", "ORD", "BOS", 420, 540), chainLeg("0002", "N1", "BOS", "ORD", 600, 720), chainLeg("0003", "N1", "ORD", "BOS", 780, 900))
	p.Update(m.Flights[2], func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N1", 300)
	if got := ferryOf(p.Problem(m, "UA", 300, opt), "N1"); got != [2]any{390, ""} {
		t.Errorf("before UA1, with UA3 cancelled, N1 can leave as a ferry from %v: want 390", got)
	}
	if got := ferryOf(p.Problem(m, "UA", 750, opt), "N1"); got != [2]any{795, ""} {
		t.Errorf("after UA2, with UA3 cancelled, N1 can leave as a ferry from %v: want 795", got)
	}
	p, m = chainPlan(nil, chainLeg("0000", "N1", "ORD", "DEN", 330, 400), chainLeg("0001", "N1", "ORD", "BOS", 420, 540), chainLeg("0002", "N1", "BOS", "ORD", 600, 720))
	p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N1", 300)
	if a := p.Of(m.Flights[1]); a.Cancelled {
		t.Fatalf("UA1 after UA0 was cancelled: %+v", a)
	}
	if got := ferryOf(p.Problem(m, "UA", 300, opt), "N1"); got != [2]any{345, ""} {
		t.Errorf("with UA0 cancelled N1 can leave as a ferry from %v: want 345", got)
	}
	if got := ferryOf(p.Problem(m, "UA", 750, opt), "N1"); got != [2]any{840, ""} {
		t.Errorf("after UA2, with UA0 cancelled, N1 can leave as a ferry from %v: want 840", got)
	}
	// The plan worked again forgets the crew of the pass before. UA0 flies
	// again, and N1 at 0500 has the reserves of Chicago: 390.
	p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = false, "", "" })
	p.Replan(m, "UA", "N1", 300)
	if a := p.Of(m.Flights[0]); a.Cancelled {
		t.Fatalf("UA0 put back: %+v", a)
	}
	if got := ferryOf(p.Problem(m, "UA", 300, opt), "N1"); got != [2]any{390, ""} {
		t.Errorf("with UA0 put back N1 can leave as a ferry from %v: want 390", got)
	}
	// The crew of another airport is not with the aircraft. The pass has
	// the crew of a leg that did not fly at Boston from 0640, and N1 is at
	// Denver, where no pilots come. With that crew at Denver, N1 leaves
	// when the crew is there.
	hubs := map[string]string{"UA": "ORD"}
	p.with = map[string][]crewWith{"UA/N1": {{at: "BOS", from: 400}}}
	if from, _, ok := p.ferryFrom("UA", Tail{Tail: "N1", At: "DEN", Since: -1}, hubs, 300, nil); ok {
		t.Errorf("with a crew at Boston, N1 at Denver can leave as a ferry from %d: want no pilots", from)
	}
	p.with["UA/N1"][0].at = "DEN"
	if from, _, ok := p.ferryFrom("UA", Tail{Tail: "N1", At: "DEN", Since: -1}, hubs, 300, nil); !ok || from != 400 {
		t.Errorf("with a crew at Denver from 400, N1 can leave as a ferry from %d, %v: want 400", from, ok)
	}
	// A duty that the roster gave no crew leaves no crew with the aircraft.
	// The duty of N1 has none: UA1 does not fly, and a ferry of N1 has the
	// reserves of Chicago, 390, and not the crew of UA1 from 0700.
	m = threeLines()
	q := BuildWith(m, testDay, nil, Options{NoAirports: true, Staff: &crewStaff{stubStaff: stubStaff{home: "ORD"}, unstaffed: "UA/N1/1"}})
	if a := q.Of(m.Flights[0]); !a.ForCrew() {
		t.Fatalf("UA1 with no crew in the roster: %+v", a)
	}
	if got := ferryOf(q.Problem(m, "UA", 300, opt), "N1"); got != [2]any{390, ""} {
		t.Errorf("with no crew for the duty of N1, N1 can leave as a ferry from %v: want 390", got)
	}
}

// The desk that carries a plan of the solver out asks for a ferry as the
// desk that mends a line does: with pilots who ride a flight, when no crew
// is with the aircraft and none is on call where it is. N1 is at Denver,
// and the plan has a ferry of it to Chicago for UA1.
//
// By hand. With no ride the ferry is refused with the words of the crew
// member's machine. With UA21 as the ride, which lands at 1000, the ferry
// leaves at 1030 and lands at 1230. The first flight of the rides is
// cancelled: it is no ride and no try.
func TestTheDeskThatCarriesAPlanOutAsksForARide(t *testing.T) {
	block := func(from, to string) int { return 120 }
	pl := func(m *world.Manifest) *recovery.Plan {
		return &recovery.Plan{Moves: []recovery.Move{{Kind: recovery.MoveFerry, Aircraft: "N1", From: "DEN", To: "ORD", Flight: Key(m.Flights[0])}}}
	}
	m := threeLines()
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "DEN"}})
	done, _ := p.CarryOut(m, "UA", pl(m), 300, SolveOptions{Block: block})
	const refused = "no ferry N1 DEN-ORD: no crew is with N1 at DEN: the reserve crew is at ORD, and N1 is at DEN: a crew comes to an aircraft only on a leg that flies there"
	if done.Ferried != 0 || done.Refused != 1 || len(done.Steps) != 1 || done.Steps[0] != refused || len(p.Ferries("UA")) != 0 {
		t.Errorf("with no ride the desk did %+v: want the ferry refused with %q", done, refused)
	}
	m = threeLines()
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0019", From: "ORD", To: "DEN", DepMin: 450, ArrMin: 570, Tail: "N9", Equipment: "738", Seats: 160})
	p = BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "DEN"}, Cancel: map[string]string{Key(m.Flights[5]): "cancelled by operations"}})
	done, _ = p.CarryOut(m, "UA", pl(m), 300, SolveOptions{Block: block, Rides: ridesTo("ORD", m.Flights[5], m.Flights[2])})
	if done.Ferried != 1 || done.Refused != 0 || len(done.Steps) != 1 || done.Steps[0] != "ferry N1 DEN-ORD with a crew from ORD" {
		t.Fatalf("with a ride the desk did %+v: want 1 ferry with a crew from ORD", done)
	}
	if fe := p.Ferries("UA"); len(fe) != 1 || fe[0].Out != 630 || fe[0].In != 750 || fe[0].Ride == nil || fe[0].Ride.Number != "0021" || fe[0].Base != "ORD" {
		t.Errorf("the ferries of the day: %+v, want 1 of N1 out at 630 and in at 750, with a crew that rides UA21", fe)
	}
}
