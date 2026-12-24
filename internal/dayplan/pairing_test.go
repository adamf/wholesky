package dayplan

import (
	"bytes"
	"encoding/gob"
	"reflect"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// The world of the crews: United, with its hub at one airport, and 2
// aircraft of 1 type that are at Chicago together.
//
//	N1: UA11 BOS-ORD 0800-1000, UA12 ORD-DEN 1300-1500
//	N2: UA21 LGA-ORD 0900-1100, UA22 ORD-MSP 1145-1300
//
// The schedule cuts 1 duty for each aircraft. The crew of N1 comes in at
// 1000 and N1 stands for 3 hours. The crew of N2 comes in later, at 1100,
// and N2 leaves first, at 1145. The crew of N1 has 105 minutes to that
// departure, and the crew of N2 has 120 minutes to the departure of N1.
// The 2 crews change aircraft: duty 1 of N1 is UA11 and UA22, and duty 1
// of N2 is UA21 and UA12.
func crewWorld(hub string) *world.Manifest {
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: hub}}, Flights: []world.Flight{
		leg738("0011", "BOS", "ORD", 8*60, 10*60, "N1"),
		leg738("0012", "ORD", "DEN", 13*60, 15*60, "N1"),
		leg738("0021", "LGA", "ORD", 9*60, 11*60, "N2"),
		leg738("0022", "ORD", "MSP", 11*60+45, 13*60, "N2"),
	}}
}

// retime gives a flight of a manifest other times.
func retime(m *world.Manifest, number string, dep, arr int) {
	for i := range m.Flights {
		if m.Flights[i].Number == number {
			m.Flights[i].DepMin, m.Flights[i].ArrMin, m.Flights[i].BlockMin = dep, arr, arr-dep
		}
	}
}

// numbers is the flight numbers of some legs, in order.
func numbers(legs []world.Flight) string {
	var out []string
	for _, f := range legs {
		out = append(out, strings.TrimLeft(f.Number, "0"))
	}
	return strings.Join(out, " ")
}

func crewPlan(m *world.Manifest, own Own) *Plan {
	return BuildWith(m, testDay, own, Options{Calm: true, NoAirports: true})
}

// The crew that came in first takes the aircraft that leaves first.
func TestTheCrewThatCameInFirstLeavesFirst(t *testing.T) {
	m := crewWorld("ORD")
	p := crewPlan(m, onTime)
	fl := func(n string) world.Flight { return flightOf(t, m, "UA"+n) }
	if got := numbers(p.CrewDuty(m, fl("0022"))); got != "11 22" {
		t.Errorf("the crew of UA22 flies %q, want UA11 and UA22", got)
	}
	if got := numbers(p.CrewDuty(m, fl("0012"))); got != "21 12" {
		t.Errorf("the crew of UA12 flies %q, want UA21 and UA12", got)
	}
	if from, ok := p.CrewChange(m, fl("0022")); !ok || from.Number != "0011" {
		t.Errorf("the crew of UA22 comes off UA11: %v %+v", ok, from)
	}
	if from, ok := p.CrewChange(m, fl("0012")); !ok || from.Number != "0021" {
		t.Errorf("the crew of UA12 comes off UA21: %v %+v", ok, from)
	}
	for _, n := range []string{"0011", "0021"} {
		if _, ok := p.CrewChange(m, fl(n)); ok {
			t.Errorf("UA%s is the first leg of its crew, and no crew comes off another aircraft for it", n)
		}
	}
	got := fates(p, m)
	// A duty keeps the name that it was cut with: the aircraft of its
	// first leg.
	for n, tail := range map[string]string{"11": "", "22": "N1", "21": "", "12": "N2"} {
		if a := got[n]; a.Duty != 1 || a.DutyTail != tail || a.Cancelled || a.DepDelay != 0 {
			t.Errorf("UA%s is in duty 1 of %q and on time: %+v", n, tail, a)
		}
	}
	if changes, all := p.CrewChanges(m); changes != 2 || all != 2 {
		t.Errorf("%d of %d connections change aircraft, want 2 of 2", changes, all)
	}
	// The count of the duties is the count that the schedule cuts.
	if _, _, sum := p.Picture(); sum.Duties != 2 || sum.LateCrew != 0 {
		t.Errorf("the day has 2 duties and no leg that waits for a crew: %+v", sum)
	}
}

// The rule has limits. Each case changes the world of the crews so that
// the 2 crews stay with their aircraft, or changes it to the limit.
func TestWhereTheCrewsStayWithTheirAircraft(t *testing.T) {
	cases := []struct {
		name    string
		change  func(m *world.Manifest)
		changes int
	}{
		// N2 comes in at 1005 and leaves at 1039: the crew of N1, in at
		// 1000, has 39 minutes.
		{"39 minutes to the aircraft that leaves first", func(m *world.Manifest) {
			retime(m, "0021", 8*60+5, 10*60+5)
			retime(m, "0022", 10*60+39, 12*60)
		}, 0},
		{"40 minutes to the aircraft that leaves first", func(m *world.Manifest) {
			retime(m, "0021", 8*60+5, 10*60+5)
			retime(m, "0022", 10*60+40, 12*60)
		}, 2},
		// N2 comes in at 1221: its crew has 39 minutes to the departure of
		// N1 at 1300.
		{"39 minutes to the aircraft that leaves last", func(m *world.Manifest) {
			retime(m, "0021", 10*60+21, 12*60+21)
			retime(m, "0022", 12*60+55, 14*60+10)
		}, 0},
		{"40 minutes to the aircraft that leaves last", func(m *world.Manifest) {
			retime(m, "0021", 10*60+20, 12*60+20)
			retime(m, "0022", 12*60+55, 14*60+10)
		}, 2},
		// N2 comes in at 0950, before N1: its crew came in first and
		// leaves first on its own aircraft.
		{"the crew of the other aircraft came in first", func(m *world.Manifest) {
			retime(m, "0021", 7*60+50, 9*60+50)
		}, 0},
		{"the 2 crews came in at 1 time", func(m *world.Manifest) {
			retime(m, "0021", 8*60, 10*60)
		}, 0},
		// N2 leaves at 1300, as N1 does: no crew leaves sooner.
		{"the 2 aircraft leave at 1 time", func(m *world.Manifest) {
			retime(m, "0022", 13*60, 14*60+15)
		}, 0},
		{"the 2 aircraft are of 2 types", func(m *world.Manifest) {
			m.Flights[2].Equipment, m.Flights[3].Equipment = "320", "320"
		}, 0},
		{"another carrier flies 1 of the aircraft", func(m *world.Manifest) {
			m.Flights[2].Operator, m.Flights[3].Operator = "OO", "OO"
		}, 0},
		// UA21 is LGA-ORD 0700-1100, 4 hours, and UA12 lands at 1801, 5
		// hours 1 minute. The crew of N1 flies UA11 and UA12 in 7 hours 1
		// minute, and N1 has 1 duty. The crew of N2 with UA12 would fly 9
		// hours 1 minute, and a crew may fly 9 hours.
		{"the second duty that results is over the limits", func(m *world.Manifest) {
			retime(m, "0021", 7*60, 11*60)
			retime(m, "0012", 13*60, 18*60+1)
		}, 0},
		// UA12 lands at 1800: 9 hours.
		{"the second duty that results is at the limit", func(m *world.Manifest) {
			retime(m, "0021", 7*60, 11*60)
			retime(m, "0012", 13*60, 18*60)
		}, 2},
		// The 4 legs are earlier: UA11 0600-0730, UA12 1100-1300, UA21
		// 0730-0900 and UA22 0945-1645. The crew of N1 reports at 0500,
		// and a crew that reports then has 12 hours. With UA22 its duty
		// ends 15 minutes after 1645, at 1700: 12 hours.
		{"a duty that results is at the limit of its hours", func(m *world.Manifest) {
			retime(m, "0011", 6*60, 7*60+30)
			retime(m, "0012", 11*60, 13*60)
			retime(m, "0021", 7*60+30, 9*60)
			retime(m, "0022", 9*60+45, 16*60+45)
		}, 2},
		// UA22 lands at 1646: 12 hours and 1 minute. The crew could fly
		// it on the extension, and the extension is not for a schedule.
		{"a duty that results needs the extension", func(m *world.Manifest) {
			retime(m, "0011", 6*60, 7*60+30)
			retime(m, "0012", 11*60, 13*60)
			retime(m, "0021", 7*60+30, 9*60)
			retime(m, "0022", 9*60+45, 16*60+46)
		}, 0},
	}
	for _, c := range cases {
		m := crewWorld("ORD")
		c.change(m)
		p := crewPlan(m, onTime)
		if changes, _ := p.CrewChanges(m); changes != c.changes {
			t.Errorf("%s: %d connections change aircraft, want %d", c.name, changes, c.changes)
		}
	}
}

// A duty changes aircraft 1 time, and the departure that leaves first is
// offered first.
//
// N1 flies a third leg, UA13 DEN-SLC 1800-1930: its duty has 3 legs. N3
// flies UA31 PHX-DEN 1400-1600 and UA32 DEN-SEA 1700-1900. At Chicago the
// crews of N1 and N2 change aircraft. The crew of N2 then flies UA21,
// UA12 and UA13, and stands at Denver from 1500 to 1800. The crew of N3
// comes in at 1600 and leaves at 1700. The crew from N2 has changed
// aircraft 1 time and does not change again: it flies UA13.
//
// N4 flies UA41 STL-ORD 0830-1030 and UA42 ORD-CLE 1230-1400. It leaves
// Chicago after N2, so the crew of N1 takes N2 and not N4. The crew of N4
// came in before the crew of N2 and leaves before N1: it could take N1,
// but the crew of N1 has gone on N2, and no crew then has N4 to take.
func TestADutyChangesAircraftOnce(t *testing.T) {
	m := crewWorld("ORD")
	m.Flights = append(m.Flights,
		leg738("0013", "DEN", "SLC", 18*60, 19*60+30, "N1"),
		leg738("0031", "PHX", "DEN", 14*60, 16*60, "N3"),
		leg738("0032", "DEN", "SEA", 17*60, 19*60, "N3"),
		leg738("0041", "STL", "ORD", 8*60+30, 10*60+30, "N4"),
		leg738("0042", "ORD", "CLE", 12*60+30, 14*60, "N4"))
	p := crewPlan(m, onTime)
	fl := func(n string) world.Flight { return flightOf(t, m, "UA"+n) }
	for n, want := range map[string]string{"0022": "11 22", "0013": "21 12 13", "0032": "31 32", "0042": "41 42"} {
		if got := numbers(p.CrewDuty(m, fl(n))); got != want {
			t.Errorf("the crew of UA%s flies %q, want %q", n, got, want)
		}
	}
	if changes, all := p.CrewChanges(m); changes != 2 || all != 5 {
		t.Errorf("%d of %d connections change aircraft, want 2 of 5", changes, all)
	}
	// A crew that has changed aircraft is not given to a crew that comes
	// in before it, either. N5 flies UA51 PHX-DEN 1200-1400 and UA52
	// DEN-SEA 1830-2030. Its crew comes in at Denver before the crew from
	// N2, at 1500, and leaves after it, at 1830: it could take UA13 at
	// 1800. The crew from N2 has changed aircraft 1 time, and keeps UA13.
	m = crewWorld("ORD")
	m.Flights = append(m.Flights,
		leg738("0013", "DEN", "SLC", 18*60, 19*60+30, "N1"),
		leg738("0051", "PHX", "DEN", 12*60, 14*60, "N5"),
		leg738("0052", "DEN", "SEA", 18*60+30, 20*60+30, "N5"))
	p = crewPlan(m, onTime)
	for n, want := range map[string]string{"0013": "21 12 13", "0052": "51 52"} {
		if got := numbers(p.CrewDuty(m, flightOf(t, m, "UA"+n))); got != want {
			t.Errorf("the crew of UA%s flies %q, want %q", n, got, want)
		}
	}
	if changes, all := p.CrewChanges(m); changes != 2 || all != 4 {
		t.Errorf("%d of %d connections change aircraft, want 2 of 4", changes, all)
	}
}

// A leg waits for a crew that comes off a late flight of another aircraft.
//
// UA11 leaves Boston 150 minutes late and lands at 1230. Its crew is at
// N2 40 minutes later, at 1310, and UA22 was to leave at 1145: UA22 waits
// 85 minutes for its crew. Its aircraft was on time. N1 lands at 1230 and
// turns in 30 minutes: UA12 leaves at 1300, on time, with the crew that
// came off UA21.
func TestALegWaitsForACrewFromALateFlight(t *testing.T) {
	m := crewWorld("ORD")
	p := crewPlan(m, delays(map[string][2]int{"0011": {150, 150}}))
	got := fates(p, m)
	if a := got["22"]; a.LateCrew != 85 || a.DepDelay != 85 || a.ArrDelay != 85 || a.LateAircraft != 0 || a.Reserve || a.Cancelled {
		t.Errorf("UA22 waits 85 minutes for its crew: %+v", a)
	}
	if a := got["12"]; a.DepDelay != 0 || a.LateCrew != 0 || a.LateAircraft != 0 || a.Cancelled {
		t.Errorf("UA12 leaves on time with the crew of UA21: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.LateCrew != 1 || sum.Reserves != 0 || sum.Cancelled != 0 {
		t.Errorf("1 leg waits for a crew: %+v", sum)
	}
	// A leg that a seat then cancels does not wait.
	p.Update(m.Flights[3], cancelByOperations)
	if _, _, sum := p.Picture(); sum.LateCrew != 0 || sum.Cancelled != 1 {
		t.Errorf("UA22 is cancelled, and no leg waits for a crew: %+v", sum)
	}
	// A crew that is in time for the departure is not waited for: UA11
	// lands 65 minutes late, at 1105, and its crew is at N2 at 1145.
	p = crewPlan(m, delays(map[string][2]int{"0011": {65, 65}}))
	if a := fates(p, m)["22"]; a.LateCrew != 0 || a.DepDelay != 0 {
		t.Errorf("UA22 leaves on time, its crew is there at 1145: %+v", a)
	}
	p = crewPlan(m, delays(map[string][2]int{"0011": {66, 66}}))
	if a := fates(p, m)["22"]; a.LateCrew != 1 || a.DepDelay != 1 {
		t.Errorf("UA22 waits 1 minute for its crew: %+v", a)
	}
}

// The desk waits for a late crew while the wait is no longer than the
// callout of a reserve, and then takes a reserve where one answers.
//
// The crew that came in on N2 cannot fly UA22 in this test (noStay), so
// it does not keep its aircraft: see keep_test.go for the crew that does.
//
// UA11 lands 155 minutes late, at 1235: UA22 would wait 90 minutes, and
// waits. At 156 minutes the wait is 91: a reserve answers at Chicago, and
// UA22 leaves 90 minutes late with it. With a roster in which no reserve
// answers, UA22 waits 91 minutes for its own crew.
func TestTheDeskTakesAReserveForACrewThatIsVeryLate(t *testing.T) {
	m := crewWorld("ORD")
	p := waitPlan(m, delays(map[string][2]int{"0011": {155, 155}}), true)
	if a := fates(p, m)["22"]; a.LateCrew != 90 || a.DepDelay != 90 || a.Reserve {
		t.Errorf("UA22 waits 90 minutes for its crew: %+v", a)
	}
	p = waitPlan(m, delays(map[string][2]int{"0011": {156, 156}}), true)
	if a := fates(p, m)["22"]; !a.Reserve || a.LateCrew != 0 || a.DepDelay != 90 || a.ArrDelay != 90 {
		t.Errorf("a reserve takes UA22, and it leaves 90 minutes late: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.Reserves != 1 || sum.LateCrew != 0 || sum.Duties != 3 {
		t.Errorf("the day has 1 reserve and 3 duties: %+v", sum)
	}
	p = waitPlan(m, delays(map[string][2]int{"0011": {156, 156}}), false)
	if a := fates(p, m)["22"]; a.Reserve || a.LateCrew != 91 || a.DepDelay != 91 {
		t.Errorf("no reserve answers at Chicago, and UA22 waits 91 minutes: %+v", a)
	}
	// The desk holds a leg 180 minutes for its crew, and no longer. UA11
	// lands 245 minutes late, at 1405, and its crew is at N2 at 1445: 180
	// minutes after 1145. At 246 minutes the desk cancels UA22 for crew.
	p = waitPlan(m, delays(map[string][2]int{"0011": {245, 245}}), false)
	if a := fates(p, m)["22"]; a.LateCrew != 180 || a.DepDelay != 180 || a.Cancelled {
		t.Errorf("UA22 waits 180 minutes for its crew: %+v", a)
	}
	p = waitPlan(m, delays(map[string][2]int{"0011": {246, 246}}), false)
	if a := fates(p, m)["22"]; !a.ForCrew() || a.Reason != "crew: the crew is 181 minutes late off UA11" || a.Code != "A" || a.LateCrew != 0 || a.DepDelay != 0 {
		t.Errorf("the desk cancels UA22, whose crew is 181 minutes late: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.LateCrew != 0 || sum.TimedOut != 1 || sum.Cancelled != 1 {
		t.Errorf("1 leg is cancelled for crew and none waits: %+v", sum)
	}
}

// A leg whose crew was on a flight that did not fly has no crew.
//
// The crew that came in on N2 cannot fly UA22 in this test (noStay), so
// it does not keep its aircraft.
//
// Operations cancel UA11. Its crew is at Boston, and so is N1: UA12 has no
// aircraft. UA22 has its aircraft and no crew. A reserve answers at
// Chicago, and UA22 leaves 90 minutes late. With a roster in which nobody
// answers, UA22 is cancelled for crew.
func TestALegWhoseCrewDidNotComeHasNoCrew(t *testing.T) {
	m := crewWorld("ORD")
	cancel := Options{Calm: true, NoAirports: true, Cancel: map[string]string{Key(m.Flights[0]): "cancelled by operations"}, Staff: noStay(true)}
	p := BuildWith(m, testDay, onTime, cancel)
	got := fates(p, m)
	if a := got["22"]; !a.Reserve || a.DepDelay != 90 || a.Cancelled {
		t.Errorf("a reserve takes UA22: %+v", a)
	}
	if a := got["12"]; !a.NoAircraft() || a.Reason != "no aircraft: N1 is at BOS" {
		t.Errorf("UA12 has no aircraft: %+v", a)
	}
	if a := got["21"]; a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA21 flies on time: %+v", a)
	}
	m = crewWorld("DEN")
	nobody := noStay(false)
	nobody.onBase = true
	cancel.Staff = nobody
	p = BuildWith(m, testDay, onTime, cancel)
	if a := fates(p, m)["22"]; !a.ForCrew() || a.Reason != "crew: the crew is at BOS" || a.Code != "A" {
		t.Errorf("UA22 is cancelled for crew, which is at BOS: %+v", a)
	}
	// A crew positioned from the crew base takes the leg, as for any leg
	// with no crew. UA91 DEN-ORD lands at 1100: the crew that rides it
	// reports at 0700 and is at UA22 at 1130.
	m.Flights = append(m.Flights, leg738("0091", "DEN", "ORD", 9*60, 11*60, "N9"))
	p = BuildWith(m, testDay, onTime, cancel)
	pos, changed := p.Position(m, m.Flights[3], "DEN", m.Flights[4], 6*60)
	if !pos.Used || len(changed) != 1 || changed[0].Number != "0022" {
		t.Fatalf("the positioned crew takes UA22: %+v %v", pos, changed)
	}
	if a := fates(p, m)["22"]; a.Cancelled || !a.Reserve || a.DepDelay != 0 {
		t.Errorf("UA22 leaves on time with the positioned crew: %+v", a)
	}
}

// A crew whose duty is made longer by a late leg of the other aircraft can
// pass a limit.
//
// The world of the crews, 6 hours later, with a long second leg for N2:
//
//	N1: UA11 BOS-ORD 1400-1600, UA12 ORD-DEN 1900-2100
//	N2: UA21 LGA-ORD 1500-1700, UA22 ORD-SFO 1745-0030
//
// The crew of N1 reports at 1300 and flies UA11 and UA22: 8 hours 45
// minutes in the air, and a duty of 11 hours 45 minutes to 0045. A crew
// that reports at 1300 has 12 hours, and 14 with the extension.
//
// UA11 lands 150 minutes late. UA22 waits 85 minutes, and the duty is 13
// hours 10 minutes: the crew flies it on the extension.
//
// UA11 lands 240 minutes late, at 2000. UA22 would wait 175 minutes, and
// the duty would be 14 hours 40 minutes. Where a reserve answers, it
// takes UA22 at once, 90 minutes late. Where none answers, the crew
// cannot fly the leg when it comes, and UA22 is cancelled.
//
// The crew that came in on N2 cannot fly UA22 in this test (noStay), so
// it does not keep its aircraft. Each other duty has the limits of Table
// A and Table B.
func TestALateLegOfTheOtherAircraftTakesACrewPastItsLimit(t *testing.T) {
	world := func(hub string) *world.Manifest {
		m := crewWorld(hub)
		retime(m, "0011", 14*60, 16*60)
		retime(m, "0012", 19*60, 21*60)
		retime(m, "0021", 15*60, 17*60)
		retime(m, "0022", 17*60+45, 24*60+30)
		return m
	}
	m := world("DEN")
	p := waitPlan(m, onTime, false)
	if got := numbers(p.CrewDuty(m, m.Flights[3])); got != "11 22" {
		t.Fatalf("the crew of UA22 flies %q, want UA11 and UA22", got)
	}
	if a := fates(p, m)["22"]; a.Extended || a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA22 is on time and within the limits: %+v", a)
	}
	p = waitPlan(m, delays(map[string][2]int{"0011": {150, 150}}), false)
	if a := fates(p, m)["22"]; a.LateCrew != 85 || !a.Extended || a.Cancelled {
		t.Errorf("UA22 waits 85 minutes and its crew flies on the extension: %+v", a)
	}
	p = waitPlan(m, delays(map[string][2]int{"0011": {240, 240}}), false)
	got := fates(p, m)
	if a := got["22"]; !a.ForCrew() || !strings.HasPrefix(a.Reason, "crew duty limit: duty 14h40m") || a.LateCrew != 0 || a.DepDelay != 0 {
		t.Errorf("UA22 is cancelled for the limit of its crew: %+v", a)
	}
	// N1 lands at 2000 and turns in 30 minutes: UA12 leaves 90 minutes
	// late, with the crew of UA21.
	if a := got["12"]; a.LateAircraft != 90 || a.DepDelay != 90 || a.LateCrew != 0 || a.Cancelled {
		t.Errorf("UA12 waits 90 minutes for its aircraft: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.LateCrew != 0 || sum.TimedOut != 1 {
		t.Errorf("no leg waits for a crew and 1 is timed out: %+v", sum)
	}
	p = waitPlan(m, delays(map[string][2]int{"0011": {240, 240}}), true)
	if a := fates(p, m)["22"]; !a.Reserve || a.DepDelay != 90 || a.LateCrew != 0 || a.Cancelled {
		t.Errorf("a reserve takes UA22: %+v", a)
	}
}

// A change to one line reaches the line that has its crew. At 0700 UA11
// has a delay of 150 minutes, and its line is worked again. UA22 is on
// the line of another aircraft and waits 85 minutes for the crew: the plan
// says that both legs changed. The airports worked again change nothing,
// and neither does each line worked again.
func TestAChangeReachesTheLineThatHasTheCrew(t *testing.T) {
	m := crewWorld("ORD")
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	p.Update(m.Flights[0], func(pf *Flight) { pf.Own = 150 })
	changed := p.Replan(m, "UA", "N1", 7*60)
	if got := numbers(changed); got != "11 22" {
		t.Errorf("UA11 and UA22 changed: %q", got)
	}
	got := fates(p, m)
	if a := got["22"]; a.LateCrew != 85 || a.DepDelay != 85 {
		t.Errorf("UA22 waits 85 minutes for its crew: %+v", a)
	}
	if again := p.Surface(m, 7*60); len(again) != 0 {
		t.Errorf("the airports worked again changed %v", again)
	}
	for _, tail := range []string{"N1", "N2"} {
		if again := p.Replan(m, "UA", tail, 7*60); len(again) != 0 {
			t.Errorf("the line of %s worked again changed %v", tail, again)
		}
	}
	if again := p.Surface(m, 7*60); len(again) != 0 {
		t.Errorf("the airports worked again changed %v", again)
	}
	if now := fates(p, m); !reflect.DeepEqual(now, got) {
		t.Errorf("the day was %+v and is %+v", got, now)
	}
	// The delay is taken back, and UA22 leaves on time again.
	p.Update(m.Flights[0], func(pf *Flight) { pf.Own = 0 })
	if got := numbers(p.Replan(m, "UA", "N1", 7*60)); got != "11 22" {
		t.Errorf("UA11 and UA22 changed back: %q", got)
	}
	if a := fates(p, m)["22"]; a.LateCrew != 0 || a.DepDelay != 0 {
		t.Errorf("UA22 leaves on time: %+v", a)
	}
}

// A world that stops and starts again has the crews as they were. UA11 is
// 150 minutes late and UA22 waits 85 minutes for its crew. The state goes
// to a file and back, on a plan that is built from the schedule with no
// delay. The line of N2 is then worked again alone: UA22 still waits 85
// minutes, because the plan has the crew as the line of N1 left it.
func TestARestartKeepsTheCrewsThatChangeAircraft(t *testing.T) {
	m := crewWorld("ORD")
	p := crewPlan(m, delays(map[string][2]int{"0011": {150, 150}}))
	want := fates(p, m)
	st := p.Snapshot(m)
	if h := st.Crews[Key(m.Flights[3])]; h.In != 12*60+30 || h.Start != 0 || h.Relief != 0 || h.Report != 7*60 || h.Legs != 1 || h.Block != 120 || h.Stuck != "" {
		t.Errorf("the crew of UA22 is at Chicago at 1230, after 1 leg of 120 minutes: %+v", h)
	}
	// The crew of UA12 lands at 1100 and is in time for 1300. Each crew
	// that is in time has the minute 1220, 40 minutes before the leg.
	if h := st.Crews[Key(m.Flights[1])]; h.In != 12*60+20 || h.Legs != 1 || h.Block != 120 {
		t.Errorf("the crew of UA12 is in time, at the minute 1220: %+v", h)
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(st); err != nil {
		t.Fatal(err)
	}
	var back PlanState
	if err := gob.NewDecoder(&buf).Decode(&back); err != nil {
		t.Fatal(err)
	}
	q := crewPlan(m, onTime)
	if err := q.Restore(m, back); err != nil {
		t.Fatal(err)
	}
	if got := q.Snapshot(m); !reflect.DeepEqual(got, st) {
		t.Errorf("the state went back as %+v, want %+v", got, st)
	}
	if len(q.stale) != 0 {
		t.Errorf("the plan that went back has lines to work again: %v", q.stale)
	}
	if changed := q.Replan(m, "UA", "N2", 7*60); len(changed) != 0 {
		t.Errorf("the line of N2 worked again changed %v", changed)
	}
	if got := fates(q, m); !reflect.DeepEqual(got, want) {
		t.Errorf("the day is %+v, want %+v", got, want)
	}
}

// The record of a recorded day is trusted. The record has UA11 land 150
// minutes late, at 1230, and UA22 leave on time, at 1145: the crew that
// the plan gives UA22 was not there. UA22 left all the same, and the plan
// has it leave as the record does. A cancellation that the day adds
// leaves the crew behind, on a recorded day as on any other.
func TestTheRecordIsTrustedForACrewThatChangesAircraft(t *testing.T) {
	m := crewWorld("DEN")
	m.Replay = &world.Replay{Source: "bts"}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
	}
	m.Flights[0].Actual = &world.Actual{DepDelay: 150, ArrDelay: 150}
	p := BuildWith(m, testDay, nil, Options{NoAirports: true})
	if got := numbers(p.CrewDuty(m, m.Flights[3])); got != "11 22" {
		t.Fatalf("the crew of UA22 flies %q, want UA11 and UA22", got)
	}
	if a := fates(p, m)["22"]; a.DepDelay != 0 || a.LateCrew != 0 || a.Cancelled {
		t.Errorf("UA22 leaves as the record has it: %+v", a)
	}
	p.Update(m.Flights[0], cancelByOperations)
	changed := p.Replan(m, "UA", "N1", 6*60)
	// UA12 has no aircraft. UA22 is on the line of the other aircraft, and
	// its crew is at Boston. The crew that came in on N2 is at Chicago and
	// keeps its aircraft: UA22 leaves as the record has it, and its fate
	// does not change.
	if got := numbers(changed); got != "12" {
		t.Errorf("UA12 changed: %q", got)
	}
	if a := fates(p, m)["22"]; a.Cancelled || a.DepDelay != 0 || a.Kept != KeptAbsent || a.DutyTail != "" {
		t.Errorf("UA22 has the crew that came in on N2: %+v", a)
	}
}
