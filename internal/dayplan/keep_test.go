package dayplan

import (
	"bytes"
	"encoding/gob"
	"reflect"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// The tests of the crew that keeps its aircraft use the world of the
// crews (crewWorld):
//
//	N1: UA11 BOS-ORD 0800-1000, UA12 ORD-DEN 1300-1500
//	N2: UA21 LGA-ORD 0900-1100, UA22 ORD-MSP 1145-1300
//
// The 2 crews change aircraft at Chicago. The crew of N1 comes in on UA11
// and takes UA22, the next leg of N2. The crew of N2 comes in on UA21 and
// takes UA12, the next leg of N1. UA22 and UA12 are the pair: UA22 leaves
// first.

// pairOf is the 2 legs of the pair, UA22 and UA12, and says the 2 lines
// agree: each crew kept its aircraft or neither did, and each leg has the
// duty that goes with that. A crew that keeps its aircraft flies the leg
// in the duty of that aircraft. A crew that changes flies it in the duty
// of the other.
func pairOf(t *testing.T, p *Plan, m *world.Manifest) (first, last Flight) {
	t.Helper()
	got := fates(p, m)
	first, last = got["22"], got["12"]
	switch {
	case (first.Kept != "") != (last.Kept != ""):
		t.Errorf("the 2 lines do not agree: UA22 has %q and UA12 has %q", first.Kept, last.Kept)
	case first.Kept != "" && (first.DutyTail != "" || last.DutyTail != "" || first.Duty != 1 || last.Duty != 1):
		t.Errorf("each crew kept its aircraft, and UA22 is in duty %d of %q and UA12 in duty %d of %q", first.Duty, first.DutyTail, last.Duty, last.DutyTail)
	case first.Kept == "" && (first.DutyTail != "N1" || last.DutyTail != "N2"):
		t.Errorf("the crews changed aircraft, and UA22 is in the duty of %q and UA12 in the duty of %q", first.DutyTail, last.DutyTail)
	}
	return first, last
}

// keysOfLast is the legs of the last check that a roster was asked for a
// duty.
func keysOfLast(s *crewStaff, id string) string {
	for i := len(s.checked) - 1; i >= 0; i-- {
		if s.checked[i].ID() == id {
			return strings.Join(s.checked[i].Keys, " ")
		}
	}
	return ""
}

// A crew that does not come: the crew that is at the station keeps its
// aircraft.
//
// Operations cancel UA11. Its crew is at Boston, and so is N1. UA12 has no
// aircraft. The crew of N2 came in on UA21 at 1100 and was to take UA12.
// It keeps N2, and UA22 leaves on time with it, in duty 1 of N2. No
// reserve is called: the hub is Denver, and none would answer at Chicago.
// Until 24 December 2026 the plan cancelled UA22 for crew.
func TestTheCrewAtTheStationKeepsItsAircraft(t *testing.T) {
	m := crewWorld("DEN")
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Cancel: map[string]string{Key(m.Flights[0]): "cancelled by operations"}})
	first, last := pairOf(t, p, m)
	if first.Kept != KeptAbsent || first.Cancelled || first.DepDelay != 0 || first.Reserve || first.LateCrew != 0 {
		t.Errorf("UA22 leaves on time with the crew that came in on N2: %+v", first)
	}
	if last.Reason != "no aircraft: N1 is at BOS" || last.Kept != KeptOther {
		t.Errorf("UA12 has no aircraft: %+v", last)
	}
	if _, _, sum := p.Picture(); sum.Kept != 1 || sum.Cancelled != 2 || sum.TimedOut != 0 || sum.Reserves != 0 || sum.Duties != 2 {
		t.Errorf("1 leg flies with a crew that kept its aircraft, and 2 are cancelled: %+v", sum)
	}
	// The roster has the crew of N2 with UA21 and UA22: the record first,
	// with the legs that the crew has flown, and then the check of UA22.
	s := &crewStaff{}
	p = BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Staff: s, Cancel: map[string]string{Key(m.Flights[0]): "cancelled by operations"}})
	if first, _ = pairOf(t, p, m); first.Kept != KeptAbsent || first.Cancelled {
		t.Fatalf("UA22 leaves with the crew that came in on N2: %+v", first)
	}
	if got := keysOfLast(s, "UA/N2/1"); got != "UA21/LGA UA22/ORD" {
		t.Errorf("the roster last checked duty 1 of N2 with the legs %q, want UA21 and UA22", got)
	}
	record, legs := map[string]string{}, map[string]int{}
	for _, d := range s.flown {
		record[d.ID()], legs[d.ID()] = strings.Join(d.Keys, " "), len(d.Duty.Legs)
	}
	if record["UA/N2/1"] != "UA21/LGA" || legs["UA/N2/1"] != 1 {
		t.Errorf("the roster's record of duty 1 of N2 was given as %q with %d legs, want UA21 alone before UA22 is checked", record["UA/N2/1"], legs["UA/N2/1"])
	}
	// A duty that the roster has no crew for is a crew that does not come.
	// UA12 is then a leg of that duty again. N1 is at Boston, and UA12 has
	// no aircraft: that is its reason, before the crew.
	p = BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Staff: &crewStaff{unstaffed: "UA/N1/1"}})
	if first, last = pairOf(t, p, m); first.Kept != KeptAbsent || first.Cancelled || first.DepDelay != 0 {
		t.Errorf("duty 1 of N1 has no crew, and UA22 leaves with the crew that came in on N2: %+v", first)
	}
	if last.Reason != "no aircraft: N1 is at BOS" || last.Kept != KeptOther {
		t.Errorf("duty 1 of N1 has no crew, and UA12 has no aircraft: %+v", last)
	}
}

// A crew that is more than 90 minutes late: each crew keeps its aircraft.
// A crew that is 90 minutes late is waited for.
//
// UA11 lands 155 minutes late, at 1235. Its crew is at N2 at 1315, 90
// minutes after UA22 was to leave. UA22 waits 90 minutes: that delay
// passes from one aircraft to the other, and stays. N1 turns in 30
// minutes, and UA12 leaves 5 minutes late with the crew of N2.
//
// UA11 lands 156 minutes late, at 1236, and its crew would be 91 minutes
// late. The crew of N2 is at Chicago and keeps N2: UA22 leaves on time.
// The crew of N1 stays with N1, and UA12 leaves at 1306, 6 minutes late
// for its aircraft. Chicago is the hub, and a reserve would answer there:
// the desk has each crew keep its aircraft first.
func TestACrewKeepsItsAircraftForACrewThatIsVeryLate(t *testing.T) {
	m := crewWorld("ORD")
	p := crewPlan(m, delays(map[string][2]int{"0011": {155, 155}}))
	first, last := pairOf(t, p, m)
	if first.Kept != "" || first.LateCrew != 90 || first.DepDelay != 90 || first.Reserve {
		t.Errorf("UA22 waits 90 minutes for the crew of N1: %+v", first)
	}
	if last.Kept != "" || last.LateAircraft != 5 || last.DepDelay != 5 || last.LateCrew != 0 {
		t.Errorf("UA12 leaves 5 minutes late with the crew of N2: %+v", last)
	}
	if _, _, sum := p.Picture(); sum.Kept != 0 || sum.LateCrew != 1 {
		t.Errorf("no crew keeps its aircraft and 1 leg waits: %+v", sum)
	}
	p = crewPlan(m, delays(map[string][2]int{"0011": {156, 156}}))
	first, last = pairOf(t, p, m)
	if first.Kept != KeptLate || first.DepDelay != 0 || first.LateCrew != 0 || first.Reserve || first.Cancelled {
		t.Errorf("UA22 leaves on time with the crew that came in on N2: %+v", first)
	}
	if last.Kept != KeptOther || last.LateAircraft != 6 || last.DepDelay != 6 || last.LateCrew != 0 || last.Reserve || last.Cancelled {
		t.Errorf("UA12 leaves 6 minutes late with the crew that came in on N1: %+v", last)
	}
	if _, _, sum := p.Picture(); sum.Kept != 2 || sum.LateCrew != 0 || sum.Reserves != 0 || sum.Duties != 2 {
		t.Errorf("2 legs fly with a crew that kept its aircraft: %+v", sum)
	}
}

// A crew that cannot fly the next leg of its aircraft does not keep it,
// and the leg has the answers of a leg with a late crew. UA11 lands 156
// minutes late, and its crew would be 91 minutes late for UA22.
//
// The crew of N2 is over a limit with UA22. A reserve takes UA22, which
// leaves 90 minutes late, and the crew of N2 flies UA12 as scheduled.
//
// Then the crew of N2 can fly UA22, and the crew of N1 is over a limit
// with UA12. UA12 is not free: with the crew of N2 on UA22 it would have
// no crew. The crews change as scheduled, and a reserve takes UA22.
func TestACrewThatCannotFlyTheLegDoesNotKeepItsAircraft(t *testing.T) {
	m := crewWorld("ORD")
	late := delays(map[string][2]int{"0011": {156, 156}})
	p := waitPlan(m, late, true)
	first, last := pairOf(t, p, m)
	if first.Kept != "" || !first.Reserve || first.DepDelay != 90 {
		t.Errorf("a reserve takes UA22: %+v", first)
	}
	if last.Reserve || last.LateAircraft != 6 || last.Cancelled {
		t.Errorf("UA12 leaves with the crew of N2: %+v", last)
	}
	s := &crewStaff{table: true, illegal: func(d DutyRef) bool { return d.ID() == "UA/N1/1" && d.Keys[len(d.Keys)-1] == "UA12/ORD" }}
	p = BuildWith(m, testDay, late, Options{Calm: true, NoAirports: true, Staff: s})
	first, last = pairOf(t, p, m)
	if first.Kept != "" || !first.Reserve || first.DepDelay != 90 {
		t.Errorf("a reserve takes UA22: %+v", first)
	}
	if last.Reserve || last.LateAircraft != 6 || last.Cancelled {
		t.Errorf("UA12 leaves with the crew of N2: %+v", last)
	}
	for _, ask := range s.asked {
		if ask.d.ID() != "UA/N1/1" {
			t.Errorf("a reserve was asked for %s, and only duty 1 of N1 has a crew that is late", ask.d.ID())
		}
	}
}

// The cause can be at the leg that leaves last. UA21 is late, and N2 with
// it: the crew of N2 is late for UA12, which leaves last.
//
// UA21 lands 170 minutes late, at 1350. Its crew is at N1 at 1430, 90
// minutes after 1300, and UA12 waits 90 minutes. N2 turns in 30 minutes,
// and UA22 leaves at 1420, 155 minutes late, with the crew of N1.
//
// UA21 lands 171 minutes late, and its crew would be 91 minutes late. The
// crew of N1 has been at Chicago from 1000 and keeps N1: UA12 leaves on
// time. The crew of N2 stays with N2, and UA22 leaves at 1421.
func TestTheLegThatLeavesLastHasTheLateCrew(t *testing.T) {
	m := crewWorld("DEN")
	p := crewPlan(m, delays(map[string][2]int{"0021": {170, 170}}))
	first, last := pairOf(t, p, m)
	if last.Kept != "" || last.LateCrew != 90 || last.DepDelay != 90 {
		t.Errorf("UA12 waits 90 minutes for the crew of N2: %+v", last)
	}
	if first.LateAircraft != 155 || first.DepDelay != 155 || first.LateCrew != 0 {
		t.Errorf("UA22 leaves 155 minutes late for its aircraft: %+v", first)
	}
	p = crewPlan(m, delays(map[string][2]int{"0021": {171, 171}}))
	first, last = pairOf(t, p, m)
	if last.Kept != KeptLate || last.DepDelay != 0 || last.LateCrew != 0 || last.Cancelled {
		t.Errorf("UA12 leaves on time with the crew that came in on N1: %+v", last)
	}
	if first.Kept != KeptOther || first.LateAircraft != 156 || first.DepDelay != 156 || first.LateCrew != 0 || first.Cancelled {
		t.Errorf("UA22 leaves 156 minutes late with the crew that came in on N2: %+v", first)
	}
	// A seat calls a reserve for UA22 by hand, in a world with no roster.
	// UA22 then needs no crew from N1, and is free: UA12 keeps the crew
	// that came in on N1, and leaves on time.
	p.Update(m.Flights[3], func(pf *Flight) { pf.ByHand = true })
	p.Replan(m, "UA", "N2", -1)
	first, last = pairOf(t, p, m)
	if !first.Reserve || first.Cancelled || first.Kept != KeptOther {
		t.Errorf("UA22 leaves with the reserve that the seat called: %+v", first)
	}
	if last.Kept != KeptLate || last.DepDelay != 0 || last.LateCrew != 0 {
		t.Errorf("UA12 leaves on time with the crew that came in on N1: %+v", last)
	}
}

// The case that a world on the recorded day of 26 November 2025 showed on
// 24 December 2026, with its flights and its 2 aircraft at Washington
// Dulles.
//
//	N894UA: UA1257 RDU-IAD in at 1154, UA1734 IAD-PIT at 1335
//	N16701: UA1787 ATL-IAD in at 1245, UA1257 IAD-BDL at 1315
//
// The crew of N894UA was to take UA1257 to Hartford on N16701, and the
// crew of N16701 was to take UA1734 on N894UA. A seat cancelled UA1257
// from Raleigh. N894UA and its crew stayed at Raleigh, and UA1734 had no
// aircraft. The crew of N16701 was at Dulles with no leg, and N16701 was
// there with no crew: the plan cancelled the leg to Hartford for crew.
// The desk then swapped and ferried aircraft to get the next legs back,
// and made 6 flights of 2 other lines 184 to 443 minutes late.
//
// The crew of N16701 now keeps N16701 and flies the leg to Hartford on
// time. Only the line of N894UA changes.
func TestTheCrewOfN16701KeepsItAtDulles(t *testing.T) {
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "738"}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("1257", "RDU", "IAD", 10*60+54, 11*60+54, "N894UA"),
		leg("1734", "IAD", "PIT", 13*60+35, 14*60+35, "N894UA"),
		leg("1787", "ATL", "IAD", 11*60, 12*60+45, "N16701"),
		leg("1257", "IAD", "BDL", 13*60+15, 14*60+30, "N16701"),
	}}
	p := crewPlan(m, onTime)
	if from, ok := p.CrewChange(m, m.Flights[3]); !ok || from.From != "RDU" {
		t.Fatalf("the crew of the leg to Hartford comes off UA1257 from Raleigh: %v %+v", ok, from)
	}
	p.Update(m.Flights[0], cancelByOperations)
	changed := p.Replan(m, "UA", "N894UA", 9*60)
	if len(changed) != 1 || changed[0].Number != "1734" {
		t.Errorf("the legs that changed are %v, want UA1734 alone", changed)
	}
	if a := p.Of(m.Flights[1]); a.Reason != "no aircraft: N894UA is at RDU" {
		t.Errorf("UA1734 has no aircraft: %+v", a)
	}
	if a := p.Of(m.Flights[3]); a.Kept != KeptAbsent || a.Cancelled || a.DepDelay != 0 || a.Reserve || a.DutyTail != "" || a.Duty != 1 {
		t.Errorf("the leg to Hartford leaves on time with the crew that came in on N16701: %+v", a)
	}
	if a := p.Of(m.Flights[2]); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA1787 flies as it did: %+v", a)
	}
}

// A leg that has left keeps the crew that it left with, and the other leg
// of the pair follows it.
//
// UA11 lands 156 minutes late, and each crew keeps its aircraft. UA22
// leaves at 1145 with the crew of N2. At 1200 the roster finds the crew
// of N1 over a limit with UA12. By what the 2 legs say, the crews would
// change as scheduled: UA12 is no longer free. The crew of N2 has left,
// and UA12 stays with duty 1 of N1: a reserve of that duty takes it, 90
// minutes after 1306.
//
// Then UA12 is at 1400, the crew of N1 is over that limit from the start,
// and no reserve answers. The crews change as scheduled, and UA22 waits
// 91 minutes for the crew of N1: it leaves at 1316. At 1320 the roster
// finds the crew of N1 within its limits. By what the 2 legs say, each
// crew would keep its aircraft. The crew of N1 has left on UA22, and UA12
// stays with the crew of N2.
func TestALegThatHasLeftKeepsItsCrew(t *testing.T) {
	m := crewWorld("ORD")
	late := delays(map[string][2]int{"0011": {156, 156}})
	overWith12 := func(d DutyRef) bool { return d.ID() == "UA/N1/1" && d.Keys[len(d.Keys)-1] == "UA12/ORD" }
	s := &crewStaff{table: true}
	p := BuildWith(m, testDay, late, Options{Calm: true, NoAirports: true, Staff: s})
	if first, _ := pairOf(t, p, m); first.Kept != KeptLate {
		t.Fatalf("each crew keeps its aircraft: %+v", first)
	}
	if !p.Depart(m.Flights[3], 11*60+45) {
		t.Fatal("the plan did not let UA22 leave at 1145")
	}
	s.illegal, s.asked = overWith12, nil
	p.Replan(m, "UA", "N1", 12*60)
	first, last := pairOf(t, p, m)
	if first.Kept != KeptLate || !first.Left {
		t.Errorf("UA22 left with the crew that came in on N2: %+v", first)
	}
	if last.Kept != KeptOther || !last.Reserve || last.DepDelay != 96 || last.Cancelled {
		t.Errorf("a reserve of duty 1 of N1 takes UA12, 96 minutes late: %+v", last)
	}
	if got := s.last(t); got.d.ID() != "UA/N1/1" || got.at != "ORD" || strings.Join(got.d.Keys, " ") != "UA12/ORD" {
		t.Errorf("the reserve was asked for %s at %s for %v, want duty 1 of N1 for UA12", got.d.ID(), got.at, got.d.Keys)
	}

	retime(m, "0012", 14*60, 16*60)
	s = &crewStaff{table: true, illegal: overWith12, answer: func(DutyRef) bool { return false }}
	p = BuildWith(m, testDay, late, Options{Calm: true, NoAirports: true, Staff: s})
	if first, _ = pairOf(t, p, m); first.Kept != "" || first.LateCrew != 91 {
		t.Fatalf("UA22 waits 91 minutes for the crew of N1: %+v", first)
	}
	if !p.Depart(m.Flights[3], 13*60+16) {
		t.Fatal("the plan did not let UA22 leave at 1316")
	}
	s.illegal = nil
	if changed := p.Replan(m, "UA", "N1", 13*60+20); len(changed) != 0 {
		t.Errorf("the line of N1 worked again changed %v", changed)
	}
	if first, last = pairOf(t, p, m); first.Kept != "" || last.Kept != "" || last.Cancelled || last.DepDelay != 0 {
		t.Errorf("UA12 leaves with the crew of N2: %+v, and UA22 left as %+v", last, first)
	}
}

// A change in the day reaches both lines, and the day then stands. At
// 0700 UA11 has a delay of 156 minutes, and its line is worked again.
// Each crew keeps its aircraft: UA12 leaves 6 minutes late, and UA22 is
// on time as before, so its fate does not change. The airports and each
// line worked again change nothing, and the plan gave up on no line. The
// delay is then taken back, and the crews change aircraft again.
func TestAChangeHasEachCrewKeepItsAircraft(t *testing.T) {
	m := crewWorld("ORD")
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	p.Update(m.Flights[0], func(pf *Flight) { pf.Own = 156 })
	if got := numbers(p.Replan(m, "UA", "N1", 7*60)); got != "11 12" {
		t.Errorf("UA11 and UA12 changed: %q", got)
	}
	first, last := pairOf(t, p, m)
	if first.Kept != KeptLate || first.DepDelay != 0 || last.Kept != KeptOther || last.DepDelay != 6 {
		t.Errorf("each crew keeps its aircraft: UA22 %+v, UA12 %+v", first, last)
	}
	got := fates(p, m)
	if again := p.Surface(m, 7*60); len(again) != 0 {
		t.Errorf("the airports worked again changed %v", again)
	}
	for _, tail := range []string{"N2", "N1", "N2"} {
		if again := p.Replan(m, "UA", tail, 7*60); len(again) != 0 {
			t.Errorf("the line of %s worked again changed %v", tail, again)
		}
	}
	if now := fates(p, m); !reflect.DeepEqual(now, got) {
		t.Errorf("the day was %+v and is %+v", got, now)
	}
	if n := p.FollowDrops(); n != 0 {
		t.Errorf("the plan gave up on a line %d times", n)
	}
	p.Update(m.Flights[0], func(pf *Flight) { pf.Own = 0 })
	p.Replan(m, "UA", "N1", 7*60)
	if first, last = pairOf(t, p, m); first.Kept != "" || last.Kept != "" || first.DepDelay != 0 || last.DepDelay != 0 {
		t.Errorf("the crews change aircraft again: UA22 %+v, UA12 %+v", first, last)
	}
}

// A world that stops and starts again has the crew that kept its
// aircraft. UA11 lands 156 minutes late, each crew keeps its aircraft,
// and UA22 leaves at 1145. The state goes to a file and back, on a plan
// that is built from the schedule with no delay, in which the crews change
// as scheduled. UA22 has the crew that it left with, and UA12 follows it.
// Each line worked again at 1200 changes nothing.
func TestARestartKeepsTheCrewThatKeptItsAircraft(t *testing.T) {
	m := crewWorld("ORD")
	p := crewPlan(m, delays(map[string][2]int{"0011": {156, 156}}))
	if !p.Depart(m.Flights[3], 11*60+45) {
		t.Fatal("the plan did not let UA22 leave at 1145")
	}
	want := fates(p, m)
	st := p.Snapshot(m)
	if f := st.Flights[Key(m.Flights[3])]; f.Kept != KeptLate || !f.Left {
		t.Errorf("the state has UA22 as %+v, want a leg that left with the crew that kept N2", f)
	}
	// What each line says of its own leg is in the state: the line of N2
	// says that UA22 wants the crew of N2, and the line of N1 says that
	// UA12 is free.
	if h := st.Crews[Key(m.Flights[1])]; !h.Wants || h.Held {
		t.Errorf("the line of N2 says of UA22: %+v, want a leg that wants its own crew", h)
	}
	if h := st.Crews[Key(m.Flights[3])]; h.Wants || h.Held {
		t.Errorf("the line of N1 says of UA12: %+v, want a leg that is free", h)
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
	if first, _ := pairOf(t, q, m); first.Kept != "" {
		t.Fatalf("the plan with no delay has a crew that kept its aircraft: %+v", first)
	}
	if err := q.Restore(m, back); err != nil {
		t.Fatal(err)
	}
	if got := q.Snapshot(m); !reflect.DeepEqual(got, st) {
		t.Errorf("the state went back as %+v, want %+v", got, st)
	}
	for _, tail := range []string{"N1", "N2"} {
		if changed := q.Replan(m, "UA", tail, 12*60); len(changed) != 0 {
			t.Errorf("the line of %s worked again changed %v", tail, changed)
		}
	}
	if got := fates(q, m); !reflect.DeepEqual(got, want) {
		t.Errorf("the day is %+v, want %+v", got, want)
	}
	pairOf(t, q, m)
}
