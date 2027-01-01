package workforce

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// crewWorld is the world of the crews that change aircraft: United, with
// its hub and its one crew base at Chicago, and 2 aircraft of 1 type.
//
//	N1: UA11 BOS-ORD 0800-1000, UA12 ORD-DEN 1300-1500
//	N2: UA21 LGA-ORD 0900-1100, UA22 ORD-MSP 1145-1300
//
// The crew of N1 comes in first and N2 leaves first: the 2 crews change
// aircraft at Chicago (internal/dayplan/pairing.go). Duty 1 of N1 is UA11
// and UA22, and duty 1 of N2 is UA21 and UA12.
func crewWorld() *world.Manifest {
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: 180, Equipment: "320", Tail: tail}
	}
	return &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "BOS"}, {IATA: "LGA"}, {IATA: "DEN"}, {IATA: "MSP"}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}},
		Flights: []world.Flight{
			leg("0011", "BOS", "ORD", 8*60, 10*60, "N1"),
			leg("0012", "ORD", "DEN", 13*60, 15*60, "N1"),
			leg("0021", "LGA", "ORD", 9*60, 11*60, "N2"),
			leg("0022", "ORD", "MSP", 11*60+45, 13*60, "N2"),
		},
	}
}

// A duty whose crew changes aircraft has 1 crew, under the name of the
// aircraft of its first leg. The member's record takes the day with the
// legs of both aircraft: the captain of duty 1 of N1 reports at 0700,
// flies UA11 and UA22, which is 3 hours 15 minutes from the blocks to the
// blocks, and is released at 1315, 6 hours 15 minutes after the report.
func TestADutyOnTwoAircraftHasOneCrew(t *testing.T) {
	m := crewWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, Staff: w})
	if p.Summary.Cancelled != 0 || p.Summary.Duties != 2 {
		t.Fatalf("the day has 2 duties and no cancellation: %+v", p.Summary)
	}
	if len(r.duties) != 2 {
		t.Fatalf("the roster staffed %d duties, want 2", len(r.duties))
	}
	want := map[string][2][]string{
		"UA/N1/1": {{"UA11/BOS", "UA22/ORD"}, {"N1", "N2"}},
		"UA/N2/1": {{"UA21/LGA", "UA12/ORD"}, {"N2", "N1"}},
	}
	for id, legs := range want {
		ds := r.duties[id]
		if ds == nil || !reflect.DeepEqual(ds.sched.Keys, legs[0]) || !reflect.DeepEqual(ds.sched.Tails, legs[1]) {
			t.Fatalf("duty %s has the legs %v on %v", id, legs[0], legs[1])
		}
	}
	// 2 pilots and the 4 cabin crew of 180 seats, each on the duty.
	names := w.CrewOf("UA", "N1", 1)
	if len(names) != 6 || !strings.HasPrefix(names[0], "CA ") {
		t.Fatalf("duty 1 of N1 has the crew %v, want a captain, a first officer and 4 cabin crew", names)
	}
	// The flight that the crew flies on the other aircraft has that crew.
	fate := p.Of(m.Flights[3])
	if fate.Duty != 1 || fate.DutyOn("N2") != "N1" {
		t.Errorf("UA22 is in duty 1 of N1: %+v", fate)
	}
	captain := strings.Fields(names[0])[1]
	mv, ok := w.Member("UA", captain)
	if !ok || mv.Duty != "UA/N1/1" || !reflect.DeepEqual(mv.Legs, []string{"UA11/BOS on N1", "UA22/ORD on N2"}) {
		t.Errorf("the captain's page has the duty %q with the legs %v", mv.Duty, mv.Legs)
	}
	// The state of the roster keeps the aircraft of each leg.
	w2 := New(m, day, nil)
	well(w2.Roster("UA"))
	dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, Staff: w2})
	if err := w2.Restore(throughAFile(t, w.Snapshot(true))); err != nil {
		t.Fatal(err)
	}
	if back, _ := w2.Member("UA", captain); !reflect.DeepEqual(back.Legs, mv.Legs) {
		t.Errorf("the captain's page has the legs %v after a restart, want %v", back.Legs, mv.Legs)
	}
	// The record has the legs of both aircraft whichever line the plan
	// worked last. The plan works a line alone, and the roster keeps a
	// duty as the last check described it: the line of N1 worked again
	// checks UA11 only.
	i := r.byID[captain]
	for _, tail := range []string{"N2", "N1"} {
		if changed := p.Replan(m, "UA", tail, -1); len(changed) != 0 {
			t.Errorf("the line of %s worked again changed %v", tail, changed)
		}
		block, length := dutySpan(r.duties["UA/N1/1"].actual)
		if block != 195*time.Minute || length != 375*time.Minute {
			t.Errorf("after the line of %s, the roster has the duty as %s of flight and %s of duty, want 3h15m and 6h15m", tail, block, length)
		}
	}
	w.NextDay()
	if got := r.Members[i].hist.days[0]; got.kind != kindFlight || got.report != 7*60 || got.flight != 195 || got.length != 375 {
		t.Errorf("the captain's record of the day is %+v, want a report at 0700, 195 minutes of flight and a duty of 375", got)
	}
}

// The roster is sized from the duties that the plan cuts, with the crews
// that change aircraft: a duty of UA11 and UA22, 195 minutes from the
// blocks to the blocks, and a duty of UA21 and UA12, 240 minutes. Until 24
// December 2026 the roster cut each aircraft's day itself: 2 duties of
// 240 and 195 minutes, of which neither is a duty that the plan asks for.
func TestTheRosterIsSizedFromThePlansDuties(t *testing.T) {
	got := map[int][2]int{}
	for _, d := range scheduledDuties(crewWorld().Flights, day) {
		block, _ := dutySpan(d.duty)
		first := d.duty.Legs[0].Depart.Sub(day)
		last := d.duty.Legs[len(d.duty.Legs)-1].Depart.Sub(day)
		got[int(first.Minutes())] = [2]int{int(last.Minutes()), int(block.Minutes())}
		if d.from != "BOS" && d.from != "LGA" || d.seats != 180 || d.long {
			t.Errorf("a duty begins at %s with %d seats, long %v", d.from, d.seats, d.long)
		}
	}
	want := map[int][2]int{8 * 60: {11*60 + 45, 195}, 9 * 60: {13 * 60, 240}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the duties are %v, want %v: the first departure, then the last departure and the block minutes", got, want)
	}
}

// longWorld is the world of the crews with a long second leg for N2: UA22
// ORD-SEA 1145-1745, 6 hours. The crew of N2 flies UA21 and UA12 as
// scheduled, 4 hours from the blocks to the blocks. If it kept N2 it
// would fly UA21 and UA22, 8 hours.
func longWorld() *world.Manifest {
	m := crewWorld()
	m.Flights[3].To, m.Flights[3].ArrMin, m.Flights[3].BlockMin = "SEA", 17*60+45, 360
	return m
}

// tired gives the captain of a duty 94 hours of flight in the last 28
// days: 20 days of 282 minutes, each in a duty of 8 hours. A pilot may fly
// 100 hours in 672 consecutive hours (14 CFR 117.23(b)). The captain of
// the crew of N2 can then fly its 4 hours as scheduled, and cannot keep
// N2 for 8.
func tired(t *testing.T, r *Roster, duty string) {
	t.Helper()
	for _, i := range r.duties[duty].crew {
		if mb := &r.Members[i]; mb.Group == Captain {
			mb.hist = history{}
			for d := 2; d < 22; d++ {
				mb.hist.days[d] = dayRec{report: 360, length: 480, flight: 282, kind: kindFlight}
			}
			return
		}
	}
	t.Fatalf("duty %s has no captain", duty)
}

// delayUA11 gives UA11 a delay of 156 minutes in a day that is built, and
// works its line again: its crew is then 91 minutes late for UA22.
func delayUA11(p *dayplan.Plan, m *world.Manifest) {
	p.Update(m.Flights[0], func(pf *dayplan.Flight) { pf.Own = 156 })
	p.Replan(m, "UA", "N1", -1)
}

// A reserve that takes the leg of a late crew takes the whole crew's
// place, because nobody of the crew is at the station. UA11 lands 156
// minutes late: UA22 would wait 91 minutes, and Chicago is a crew base.
// The captain of the crew that came in on N2 cannot fly UA22 (tired), so
// that crew does not keep its aircraft.
//
// The roster of 2 duties has 1 reserve captain, 1 reserve first officer
// and fewer than 4 reserve cabin crew. The reserves take every position
// or none: nobody answers, and UA22 waits 91 minutes for its own crew.
//
// Then 2 standby crews are asked for at Chicago. A standby crew is members
// on a day off, and the base has 1 captain, 1 first officer and 6 cabin
// crew on a day off: 1 crew comes, with 2 cabin crew. With the reserves of
// the roster that is 2 captains, 2 first officers and 5 cabin crew on
// call. Reserves take UA22: 2 pilots and 4 cabin crew. Until 31 December
// 2026 a standby crew was new members, and 2 came.
func TestAReserveForALateCrewTakesEveryPosition(t *testing.T) {
	m := longWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, Staff: w})
	tired(t, r, "UA/N2/1")
	delayUA11(p, m)
	if a := p.Of(m.Flights[3]); a.Reserve || a.LateCrew != 91 || a.DepDelay != 91 || a.Cancelled || a.Kept != "" {
		t.Fatalf("no whole crew of reserves answers, and UA22 waits 91 minutes: %+v", a)
	}
	if got := called(r); len(got) != 0 {
		t.Errorf("the reserves called are %v, want none", got)
	}

	w = New(m, day, nil)
	r = w.Roster("UA")
	well(r)
	if n := w.AddStandby("UA", "ORD", 2); n != 1 {
		t.Fatalf("%d standby crews came, want 1", n)
	}
	p = dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, Staff: w})
	tired(t, r, "UA/N2/1")
	delayUA11(p, m)
	if a := p.Of(m.Flights[3]); !a.Reserve || a.DepDelay != 90 || a.LateCrew != 0 || a.Cancelled || a.Kept != "" {
		t.Fatalf("reserves take UA22, and it leaves 90 minutes late: %+v", a)
	}
	got := called(r)
	if got[Captain] != 1 || got[FirstOfficer] != 1 || got[FlightAttendant] != 4 {
		t.Errorf("the reserves called are %v, want 1 captain, 1 first officer and 4 cabin crew", got)
	}
	if ds := r.duties["UA/N1/1"]; len(ds.off) != 6 || len(ds.crew) != 6 {
		t.Errorf("duty 1 of N1 has %d members relieved and %d on it, want 6 and 6", len(ds.off), len(ds.crew))
	}
}

// A callout for a leg on the other aircraft is made again when the line
// of the first aircraft is worked again. N2 flies UA22 to Seattle and a
// third leg, UA23 SEA-PDX 1830-1915, and the crew of N1 flies UA11, UA22
// and UA23. The captain of the crew that came in on N2 cannot fly UA22
// (tired), so that crew does not keep its aircraft. UA11 lands 156
// minutes late, and reserves take UA22 at 1315. They land at 1915, N2
// turns in 30 minutes, and they fly UA23 at 1945, 75 minutes late. The
// roster has the duty as the reserves fly it: a report at 1215, 405
// minutes of flight, and a release at 2045, 510 minutes after the report.
//
// The line of N1 is then worked again alone. The plan takes back each
// callout for a leg that is still to come, and the callout for UA22 is
// one. The plan works the line of N2 again and makes it: the roster has
// the reserves called and the duty as before.
func TestACalloutOnTheOtherAircraftIsMadeAgain(t *testing.T) {
	m := longWorld()
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0023", From: "SEA", To: "PDX", DepMin: 18*60 + 30, ArrMin: 19*60 + 15, BlockMin: 45, Seats: 180, Equipment: "320", Tail: "N2"})
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	w.AddStandby("UA", "ORD", 2)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, Staff: w})
	tired(t, r, "UA/N2/1")
	delayUA11(p, m)
	if a := p.Of(m.Flights[3]); !a.Reserve || a.DepDelay != 90 || a.Kept != "" {
		t.Fatalf("reserves take UA22: %+v", a)
	}
	if a := p.Of(m.Flights[4]); a.Duty != 1 || a.DutyOn("N2") != "N1" || a.LateAircraft != 75 || a.Cancelled {
		t.Fatalf("UA23 is in duty 1 of N1 and waits 75 minutes for its aircraft: %+v", a)
	}
	check := func(when string) {
		t.Helper()
		if got := called(r); got[Captain] != 1 || got[FirstOfficer] != 1 || got[FlightAttendant] != 4 {
			t.Errorf("%s: the reserves called are %v, want 1 captain, 1 first officer and 4 cabin crew", when, got)
		}
		ds := r.duties["UA/N1/1"]
		block, length := dutySpan(ds.actual)
		if block != 405*time.Minute || length != 510*time.Minute || !ds.actual.Report.Equal(day.Add(12*time.Hour+15*time.Minute)) {
			t.Errorf("%s: the roster has the duty as %s of flight and %s of duty from %s, want 6h45m and 8h30m from 1215", when, block, length, ds.actual.Report.Format("1504"))
		}
	}
	check("as built")
	for _, tail := range []string{"N1", "N2", "N1"} {
		if changed := p.Replan(m, "UA", tail, -1); len(changed) != 0 {
			t.Errorf("the line of %s worked again changed %v", tail, changed)
		}
		check("after the line of " + tail)
	}
}

// The roster's record of a duty has a ferry that the crew flew on its
// second aircraft, whichever line the plan worked last. Operations cancel
// UA22 before the day. The crew of N1 comes off UA11 and is with N2 at
// Chicago, and it flies N2 empty to Minneapolis at 1200, 60 minutes. The
// roster has UA11 and the ferry: 180 minutes of flight. The line of N1
// worked again checks UA11 only, and the record stands.
func TestTheRecordKeepsAFerryOnTheSecondAircraft(t *testing.T) {
	m := crewWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, Staff: w})
	p.Update(m.Flights[3], cancelByOperations)
	p.Replan(m, "UA", "N2", -1)
	fe, _ := p.AddFerry(m, dayplan.Ferry{Carrier: "UA", Aircraft: "N2", From: "ORD", To: "MSP", Dep: 12 * 60, Block: 60}, -1)
	if fe.Failed != "" || fe.Reserve || fe.Out != 12*60 {
		t.Fatalf("the crew of UA11 flies the ferry at 1200: %+v", fe)
	}
	for _, tail := range []string{"", "N1"} {
		if tail != "" {
			p.Replan(m, "UA", tail, -1)
		}
		if block, _ := dutySpan(r.duties["UA/N1/1"].actual); block != 180*time.Minute {
			t.Errorf("after the line of %q, the roster has the duty as %s of flight, want 3h with the ferry", tail, block)
		}
	}
}

// A crew that keeps its aircraft has the legs that it flew in its record,
// under the name of its duty. UA11 lands 156 minutes late, at 1236, and
// its crew would be 91 minutes late for UA22. Each crew keeps its
// aircraft.
//
// The crew of N2 flies UA21 and UA22 in duty 1 of N2: a report at 0800,
// 195 minutes of flight, and a release at 1315, 315 minutes after the
// report. The crew of N1 flies UA11, 1036 to 1236, and UA12 at 1306, when
// N1 has turned: a report at 0700, 240 minutes of flight, and a release
// at 1521, 501 minutes after the report. The roster has both duties so
// whichever line the plan worked last, and each member's record of the
// day has them.
func TestACrewThatKeptItsAircraftHasTheLegsThatItFlew(t *testing.T) {
	m := crewWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, Staff: w})
	delayUA11(p, m)
	first, last := p.Of(m.Flights[3]), p.Of(m.Flights[1])
	if first.Kept != dayplan.KeptLate || first.DepDelay != 0 || first.Duty != 1 || first.DutyOn("N2") != "N2" || first.Reserve {
		t.Fatalf("UA22 leaves on time in duty 1 of N2: %+v", first)
	}
	if last.Kept != dayplan.KeptOther || last.DepDelay != 6 || last.DutyOn("N1") != "N1" || last.Reserve {
		t.Fatalf("UA12 leaves 6 minutes late in duty 1 of N1: %+v", last)
	}
	if got := called(r); len(got) != 0 {
		t.Errorf("the reserves called are %v, want none", got)
	}
	check := func(when string) {
		t.Helper()
		for id, want := range map[string][2]time.Duration{"UA/N2/1": {195 * time.Minute, 315 * time.Minute}, "UA/N1/1": {240 * time.Minute, 501 * time.Minute}} {
			if block, length := dutySpan(r.duties[id].actual); block != want[0] || length != want[1] {
				t.Errorf("%s: the roster has %s as %s of flight and %s of duty, want %s and %s", when, id, block, length, want[0], want[1])
			}
		}
	}
	check("as the line of N1 was worked")
	for _, tail := range []string{"N2", "N1", "N2"} {
		if changed := p.Replan(m, "UA", tail, -1); len(changed) != 0 {
			t.Errorf("the line of %s worked again changed %v", tail, changed)
		}
		check("after the line of " + tail)
	}
	// At 1600 UA22 and UA12 have left. A leg that has left keeps its crew,
	// and the roster is not told again what that crew had flown before the
	// leg: the record has the leg.
	for _, tail := range []string{"N2", "N1"} {
		if changed := p.Replan(m, "UA", tail, 16*60); len(changed) != 0 {
			t.Errorf("at 1600 the line of %s worked again changed %v", tail, changed)
		}
		check("at 1600, after the line of " + tail)
	}
	captain := func(id string) int32 {
		for _, i := range r.duties[id].crew {
			if r.Members[i].Group == Captain {
				return i
			}
		}
		t.Fatalf("duty %s has no captain", id)
		return -1
	}
	second, firstCrew := captain("UA/N2/1"), captain("UA/N1/1")
	w.NextDay()
	if got := r.Members[second].hist.days[0]; got.report != 8*60 || got.flight != 195 || got.length != 315 {
		t.Errorf("the record of the captain who kept N2 is %+v, want a report at 0800, 195 minutes of flight and a duty of 315", got)
	}
	if got := r.Members[firstCrew].hist.days[0]; got.report != 7*60 || got.flight != 240 || got.length != 501 {
		t.Errorf("the record of the captain who kept N1 is %+v, want a report at 0700, 240 minutes of flight and a duty of 501", got)
	}
}

// A crew that does not come has no leg of the other aircraft in its
// record. A seat cancels UA11 in a day that is built. Its crew is at
// Boston and flies nothing. The crew of N2 keeps N2 and flies UA21 and
// UA22. Until the plan gave the roster the legs that a crew has flown,
// the roster kept duty 1 of N1 as the last check described it: UA11 and
// UA22, 195 minutes that its crew did not fly.
func TestACrewThatDidNotComeHasNoLegInItsRecord(t *testing.T) {
	m := crewWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, Staff: w})
	if block, _ := dutySpan(r.duties["UA/N1/1"].actual); block != 195*time.Minute {
		t.Fatalf("as scheduled the roster has duty 1 of N1 as %s of flight, want 3h15m", block)
	}
	p.Update(m.Flights[0], cancelByOperations)
	p.Replan(m, "UA", "N1", -1)
	if a := p.Of(m.Flights[3]); a.Kept != dayplan.KeptAbsent || a.Cancelled || a.DutyOn("N2") != "N2" {
		t.Fatalf("UA22 leaves with the crew that came in on N2: %+v", a)
	}
	if legs := r.duties["UA/N1/1"].actual.Legs; len(legs) != 0 {
		t.Errorf("the roster has duty 1 of N1 with the legs %v, want none", legs)
	}
	if block, length := dutySpan(r.duties["UA/N2/1"].actual); block != 195*time.Minute || length != 315*time.Minute {
		t.Errorf("the roster has duty 1 of N2 as %s of flight and %s of duty, want 3h15m and 5h15m", block, length)
	}
	var captain int32
	for _, i := range r.duties["UA/N1/1"].crew {
		if r.Members[i].Group == Captain {
			captain = i
		}
	}
	w.NextDay()
	if got := r.Members[captain].hist.days[0]; got.kind == kindFlight || got.flight != 0 {
		t.Errorf("the record of the captain who stayed at Boston is %+v, want a day with no flight", got)
	}
}

// The roster answers whether a crew could fly a duty and keeps nothing of
// the question. The members are those who fly the duty after the callouts
// that the question names, whatever callouts came after.
//
// The captain of duty 1 of N1 calls in sick at report. The check says so,
// and a standby captain at Chicago takes the duty: the roster then has 1
// callout for it. Asked about the crew before that callout, the roster
// says that the captain is sick. Asked about the crew after it, the
// roster says that the crew can fly. The roster is as it was after each
// question.
func TestTheRosterAnswersWithoutKeepingAnything(t *testing.T) {
	m := crewWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	w.AddStandby("UA", "ORD", 1)
	dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, Staff: w})
	ds := r.duties["UA/N1/1"]
	for _, i := range ds.crew {
		if mb := &r.Members[i]; mb.Group == Captain {
			mb.sick, mb.short = true, true
		}
	}
	d := ds.sched
	if v := w.Check(d); v.Legal || !strings.Contains(v.Reason, "called in sick") {
		t.Fatalf("the check of duty 1 of N1 says %+v, want a captain who called in sick", v)
	}
	after := d
	after.Relief = 1
	if !w.Reserve(after, "ORD") {
		t.Fatal("no standby captain took duty 1 of N1")
	}
	was := w.Snapshot(true)
	if v := w.Could(d); v.Legal || !strings.Contains(v.Reason, "called in sick") {
		t.Errorf("before the callout the crew has a sick captain, and the roster says %+v", v)
	}
	if v := w.Could(after); !v.Legal {
		t.Errorf("after the callout the crew can fly, and the roster says %+v", v)
	}
	if now := w.Snapshot(true); !reflect.DeepEqual(now, was) {
		t.Error("the roster is not as it was before the 2 questions")
	}
	// A cabin with each member sick at report cannot fly, and a cabin with
	// 1 member well can: the flight goes with seats blocked.
	other := r.duties["UA/N2/1"]
	var cabin []int32
	for _, i := range other.crew {
		if r.Members[i].Group == FlightAttendant {
			cabin = append(cabin, i)
			r.Members[i].sick, r.Members[i].short = true, true
		}
	}
	if v := w.Could(other.sched); len(cabin) != 4 || v.Legal || !strings.Contains(v.Reason, "each flight attendant called in sick") {
		t.Errorf("a cabin of %d with each member sick: the roster says %+v", len(cabin), v)
	}
	r.Members[cabin[0]].sick = false
	if v := w.Could(other.sched); !v.Legal {
		t.Errorf("a cabin with 1 member well can fly, and the roster says %+v", v)
	}
	// The record of a duty is the legs that the plan says its crew flew.
	flown := d
	flown.Duty.Legs = flown.Duty.Legs[:1]
	w.Flown(flown)
	if block, _ := dutySpan(ds.actual); block != 120*time.Minute {
		t.Errorf("the roster has duty 1 of N1 as %s of flight, want UA11 alone: 2h", block)
	}
}
