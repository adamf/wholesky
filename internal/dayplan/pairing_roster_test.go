package dayplan

import (
	"strings"
	"testing"

	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/world"
)

// crewStaff is a roster for the tests of the crews that change aircraft.
// It says what the plan asked it: each reserve, with the station, and each
// count of callouts that stand.
type crewStaff struct {
	stubStaff
	// illegal says a check finds the duty over a limit, and answer says a
	// reserve answers; with no answer, one answers at each station.
	// unstaffed is the duty that the roster has no crew for.
	illegal   func(d DutyRef) bool
	answer    func(d DutyRef) bool
	unstaffed string
	asked     []askedReserve
	kept      map[string][]int
	// table says each duty that illegal does not name has the limits of
	// Table A and Table B of 14 CFR Part 117.
	table bool
}

// noStay is a roster in which the crew that came in on N2 cannot fly
// UA22: it is over a limit with that leg. That crew does not keep its
// aircraft, and UA22 has what a late crew or an absent crew does to a leg
// with no such crew. Each other duty has the limits of Table A and Table
// B. reserves says a reserve answers at each station.
func noStay(reserves bool) *crewStaff {
	return &crewStaff{table: true, answer: func(DutyRef) bool { return reserves },
		illegal: func(d DutyRef) bool { return d.ID() == "UA/N2/1" && d.Keys[len(d.Keys)-1] == "UA22/ORD" }}
}

// waitPlan is a day of the world of the crews with the roster noStay.
func waitPlan(m *world.Manifest, own Own, reserves bool) *Plan {
	return BuildWith(m, testDay, own, Options{Calm: true, NoAirports: true, Staff: noStay(reserves)})
}

type askedReserve struct {
	d  DutyRef
	at string
}

func (s *crewStaff) Assign(d DutyRef) (bool, string) {
	if d.ID() == s.unstaffed {
		return false, "no legal captain at ORD for the 0800 duty"
	}
	return true, ""
}

func (s *crewStaff) Check(d DutyRef) crew.Verdict {
	s.checked = append(s.checked, d)
	return s.Could(d)
}

func (s *crewStaff) Could(d DutyRef) crew.Verdict {
	switch {
	case s.illegal != nil && s.illegal(d):
		return crew.Verdict{Reason: "over a limit"}
	case s.table:
		return d.Duty.Check()
	}
	return crew.Verdict{Legal: true}
}

func (s *crewStaff) Reserve(d DutyRef, station string) bool {
	s.asked = append(s.asked, askedReserve{d: d, at: station})
	return s.answer == nil || s.answer(d)
}

func (s *crewStaff) Rewind(d DutyRef, keep int) {
	if s.kept == nil {
		s.kept = map[string][]int{}
	}
	s.kept[d.ID()] = append(s.kept[d.ID()], keep)
}

func (s *crewStaff) last(t *testing.T) askedReserve {
	t.Helper()
	if len(s.asked) == 0 {
		t.Fatal("the plan asked for no reserve")
	}
	return s.asked[len(s.asked)-1]
}

// A reserve takes the place of the members of a late crew who cannot fly
// when the crew is at the station before the reserve leaves, and takes
// every position when it is not. In these tests the crew of N1 is over a
// limit with its second leg.
//
// UA11 lands 150 minutes late, and its crew is 85 minutes late for UA22.
// The reserve leaves 90 minutes after 1145: the crew is there, and the
// reserve is asked for the members who cannot fly.
//
// UA11 lands 200 minutes late, and its crew is 135 minutes late. The desk
// takes a reserve at once, for every position.
//
// The same with a roster that has reserves for some positions and for no
// whole crew. Nobody answers, and UA22 waits 135 minutes. Its crew then
// cannot fly it. A reserve for some positions would leave before the rest
// of the crew is there: the plan asks for a whole crew again, and cancels
// the leg.
func TestAReserveForALateCrewThatCannotFly(t *testing.T) {
	m := crewWorld("ORD")
	second := func(d DutyRef) bool { return d.ID() == "UA/N1/1" && d.Relief == 0 && len(d.Duty.Legs) == 2 }
	build := func(late int, s *crewStaff) Flight {
		p := BuildWith(m, testDay, delays(map[string][2]int{"0011": {late, late}}), Options{Calm: true, NoAirports: true, Staff: s})
		return fates(p, m)["22"]
	}
	s := &crewStaff{illegal: second}
	if a := build(150, s); !a.Reserve || a.DepDelay != 90 || a.LateCrew != 0 || a.Cancelled {
		t.Errorf("a reserve takes UA22, and it leaves 90 minutes late: %+v", a)
	}
	if got := s.last(t); got.d.Whole || got.at != "ORD" || got.d.ID() != "UA/N1/1" || got.d.Relief != 1 || len(got.d.Keys) != 1 || got.d.Keys[0] != "UA22/ORD" {
		t.Errorf("the reserve was asked for at %s for %s, whole %v, legs %v: want the members who cannot fly UA22", got.at, got.d.ID(), got.d.Whole, got.d.Keys)
	}
	s = &crewStaff{illegal: second}
	if a := build(200, s); !a.Reserve || a.DepDelay != 90 || a.LateCrew != 0 || a.Cancelled {
		t.Errorf("a reserve takes UA22, and it leaves 90 minutes late: %+v", a)
	}
	if got := s.last(t); !got.d.Whole || got.at != "ORD" {
		t.Errorf("the reserve was asked for at %s, whole %v: want every position", got.at, got.d.Whole)
	}
	s = &crewStaff{illegal: second, answer: func(d DutyRef) bool { return !d.Whole }}
	if a := build(200, s); !a.ForCrew() || a.Reason != "crew duty limit: over a limit" || a.LateCrew != 0 || a.DepDelay != 0 || a.Reserve {
		t.Errorf("UA22 is cancelled, its crew cannot fly it and no whole crew answers: %+v", a)
	}
	for _, got := range s.asked {
		if !got.d.Whole {
			t.Errorf("the plan asked for a reserve for some positions at %s, and the rest of the crew is not there", got.at)
		}
	}
}

// A duty that the roster has no crew for has no crew on either aircraft,
// where the crew that came in on the other aircraft cannot keep it. The
// roster names nobody for duty 1 of N1, and the crew of N2 cannot fly
// UA22. UA11 is cancelled for crew, and so is UA22 on the other aircraft,
// with the roster's reason. UA21 flies. N1 stays at Boston, and UA12 has
// no aircraft. Until 24 December 2026 this was so for each such duty:
// see TestTheCrewAtTheStationKeepsItsAircraft for the crew that can fly.
func TestADutyWithNoCrewHasNoneOnEitherAircraft(t *testing.T) {
	m := crewWorld("ORD")
	s := noStay(true)
	s.unstaffed = "UA/N1/1"
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Staff: s})
	got := fates(p, m)
	for _, n := range []string{"11", "22"} {
		if a := got[n]; !a.ForCrew() || a.Reason != "crew: no legal captain at ORD for the 0800 duty" || a.Code != "A" {
			t.Errorf("UA%s is cancelled for crew with the roster's reason: %+v", n, a)
		}
	}
	if a := got["21"]; a.Cancelled {
		t.Errorf("UA21 flies: %+v", a)
	}
	if a := got["12"]; !a.NoAircraft() {
		t.Errorf("UA12 has no aircraft: %+v", a)
	}
}

// A reserve that takes a duty over on the first aircraft is described the
// rest of the duty at its scheduled times on the other aircraft, and the
// line of that aircraft is worked again with the reserve.
//
// The captain of duty 1 of N2 is sick. UA11 lands 200 minutes late, at
// 1320, and N1 is 50 minutes late for UA12. The line of N1 is worked
// first: UA12 has the crew of N2 as scheduled, the captain is sick, and a
// reserve is called at Chicago. Then the line of N2 is worked: a reserve
// takes the duty at New York for UA21 and UA12. It is told UA12 at 1300,
// its scheduled time, and not at the time that the line of N1 then had.
// The line of N1 is worked again: UA12 has the reserve from New York,
// and the reserve at Chicago is not called. UA12 leaves 50 minutes late.
func TestAReserveOnTheFirstAircraftFliesTheRestOfTheDuty(t *testing.T) {
	m := crewWorld("ORD")
	s := &crewStaff{illegal: func(d DutyRef) bool { return d.ID() == "UA/N2/1" && d.Relief == 0 }}
	p := BuildWith(m, testDay, delays(map[string][2]int{"0011": {200, 200}}), Options{Calm: true, NoAirports: true, Staff: s})
	got := fates(p, m)
	if a := got["21"]; !a.Reserve || a.DepDelay != 90 {
		t.Errorf("a reserve takes UA21 at New York: %+v", a)
	}
	if a := got["12"]; a.Reserve || a.LateAircraft != 50 || a.DepDelay != 50 || a.LateCrew != 0 || a.Cancelled {
		t.Errorf("UA12 leaves 50 minutes late for its aircraft, with the reserve from New York: %+v", a)
	}
	var at []string
	for _, ask := range s.asked {
		at = append(at, ask.at)
		if ask.at != "LGA" {
			continue
		}
		legs := ask.d.Duty.Legs
		if len(legs) != 2 || !legs[1].Depart.Equal(p.at(13*60)) || !legs[1].Arrive.Equal(p.at(15*60)) || !legs[0].Depart.Equal(p.at(10*60+30)) {
			t.Errorf("the reserve at New York was told the legs %+v, want UA21 at 1030 and UA12 at 1300", legs)
		}
	}
	if strings.Join(at, " ") != "ORD LGA" {
		t.Errorf("reserves were asked for at %v, want Chicago and then New York", at)
	}
	if _, _, sum := p.Picture(); sum.Reserves != 1 {
		t.Errorf("the day has 1 reserve: %+v", sum)
	}
}

// The callouts of a duty on its first aircraft stand when the line of its
// other aircraft is worked again alone. The captain of duty 1 of N1 is
// sick, and a reserve takes UA11 at Boston: UA11 leaves 90 minutes late
// and lands at 1130. The reserve is at N2 at 1210, and UA22 waits 25
// minutes. The line of N2 is worked again: the roster is told that 1
// callout of duty 1 of N1 stands.
func TestACalloutOnTheFirstAircraftStands(t *testing.T) {
	m := crewWorld("ORD")
	s := &crewStaff{illegal: func(d DutyRef) bool { return d.ID() == "UA/N1/1" && d.Relief == 0 }}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Staff: s})
	if a := fates(p, m)["22"]; a.LateCrew != 25 || a.DepDelay != 25 || a.Reserve {
		t.Fatalf("UA22 waits 25 minutes for the reserve that took UA11: %+v", a)
	}
	s.kept = nil
	if changed := p.Replan(m, "UA", "N2", -1); len(changed) != 0 {
		t.Errorf("the line of N2 worked again changed %v", changed)
	}
	if got := s.kept["UA/N1/1"]; len(got) != 1 || got[0] != 1 {
		t.Errorf("the roster was told that %v callouts of duty 1 of N1 stand, want 1", got)
	}
	if got := s.kept["UA/N2/1"]; len(got) != 1 || got[0] != 0 {
		t.Errorf("the roster was told that %v callouts of duty 1 of N2 stand, want none", got)
	}
}

// A crew whose flight lands at another airport does not come. A night
// rule sends UA11 to Milwaukee. N1 is there, and so is its crew: UA12 has
// no aircraft and UA22 has no crew. The crew that came in on N2 cannot
// fly UA22 in this test (noStay), and no reserve answers.
func TestACrewThatLandsAtAnotherAirportDoesNotCome(t *testing.T) {
	m := crewWorld("DEN")
	p := waitPlan(m, onTime, false)
	p.Update(m.Flights[0], func(pf *Flight) { pf.Divert, pf.CurfewAt = "MKE", "ORD" })
	changed := p.Replan(m, "UA", "N1", -1)
	if got := numbers(changed); got != "12 22" {
		t.Errorf("UA12 and UA22 changed: %q", got)
	}
	got := fates(p, m)
	if a := got["22"]; !a.ForCrew() || a.Reason != "crew: the crew is at MKE" {
		t.Errorf("UA22 has no crew: %+v", a)
	}
	if a := got["12"]; a.Reason != "no aircraft: N1 is at MKE" {
		t.Errorf("UA12 has no aircraft: %+v", a)
	}
}

// A swap that gives the 2 legs of a change to 1 aircraft leaves the crew
// on that aircraft. UA11 lands 150 minutes late, at 1230. From 1100, N1
// and N2 have each other's legs: N1 flies UA22, and its crew is the crew
// that it came in with. N1 turns in 30 minutes, and UA22 leaves at 1300,
// 75 minutes late for its aircraft. The crew needs no 40 minutes.
func TestASwapLeavesACrewOnItsAircraft(t *testing.T) {
	m := crewWorld("ORD")
	p := crewPlan(m, delays(map[string][2]int{"0011": {150, 150}}))
	if _, err := p.SwapFrom(m, "UA", "N1", "N2", -1, 11*60); err != nil {
		t.Fatal(err)
	}
	if got := p.Aircraft(m.Flights[3]); got != "N1" {
		t.Fatalf("UA22 has the aircraft %s, want N1", got)
	}
	got := fates(p, m)
	if a := got["22"]; a.LateAircraft != 75 || a.LateCrew != 0 || a.DepDelay != 75 || a.Cancelled {
		t.Errorf("UA22 leaves 75 minutes late for its aircraft: %+v", a)
	}
	if a := got["12"]; a.DepDelay != 0 || a.LateCrew != 0 || a.Cancelled {
		t.Errorf("UA12 leaves on time on N2, with the crew that N2 came in with: %+v", a)
	}
}

// A recorded day has legs that leave before their scheduled time, and a
// leg that the record cancels has its crew at the next leg.
//
// N2 comes in at 1005 and UA22 leaves at 1040: the crew of N1, in at
// 1000, has 40 minutes. The record has UA22 leave 5 minutes early, and
// UA11 on time. The crew had 35 minutes in the record, and UA22 leaves as
// the record has it. Then the record cancels UA11: the record is trusted
// to have a crew at UA22, which leaves 5 minutes early.
func TestARecordedLegLeavesEarlyWithItsCrew(t *testing.T) {
	build := func(first *world.Actual) Flight {
		m := crewWorld("DEN")
		retime(m, "0021", 8*60+5, 10*60+5)
		retime(m, "0022", 10*60+40, 12*60)
		m.Replay = &world.Replay{Source: "bts"}
		for i := range m.Flights {
			m.Flights[i].Actual = &world.Actual{}
		}
		m.Flights[0].Actual = first
		m.Flights[3].Actual = &world.Actual{DepDelay: -5, ArrDelay: -5}
		p := BuildWith(m, testDay, nil, Options{NoAirports: true})
		if got := numbers(p.CrewDuty(m, m.Flights[3])); got != "11 22" {
			t.Fatalf("the crew of UA22 flies %q, want UA11 and UA22", got)
		}
		return fates(p, m)["22"]
	}
	if a := build(&world.Actual{}); a.DepDelay != -5 || a.LateCrew != 0 || a.Cancelled {
		t.Errorf("UA22 leaves 5 minutes early, as the record has it: %+v", a)
	}
	if a := build(&world.Actual{Cancelled: true, CancelCode: "A"}); a.DepDelay != -5 || a.LateCrew != 0 || a.Cancelled {
		t.Errorf("the record cancels UA11, and UA22 leaves 5 minutes early: %+v", a)
	}
	// The world of the crews as it is: the crew of N1 is in at 1000 and
	// UA22 is due at 1145. The record has UA22 leave at 1135. The crew was
	// there 95 minutes before, and UA22 leaves as the record has it.
	m := crewWorld("DEN")
	m.Replay = &world.Replay{Source: "bts"}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
	}
	m.Flights[3].Actual = &world.Actual{DepDelay: -10, ArrDelay: -10}
	p := BuildWith(m, testDay, nil, Options{NoAirports: true})
	if a := fates(p, m)["22"]; a.DepDelay != -10 || a.LateCrew != 0 || a.Cancelled {
		t.Errorf("UA22 leaves 10 minutes early, as the record has it: %+v", a)
	}
}
