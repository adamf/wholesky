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

// A reserve that takes the leg of a late crew takes the whole crew's
// place, because nobody of the crew is at the station. UA11 lands 156
// minutes late: UA22 would wait 91 minutes, and Chicago is a crew base.
//
// The roster of 2 duties has 1 reserve captain, 1 reserve first officer
// and fewer than 4 reserve cabin crew. The reserves take every position
// or none: nobody answers, and UA22 waits 91 minutes for its own crew.
//
// Then 2 standby crews are at Chicago: 2 captains, 2 first officers and 4
// cabin crew. Reserves take UA22: 2 pilots and 4 cabin crew.
func TestAReserveForALateCrewTakesEveryPosition(t *testing.T) {
	m := crewWorld()
	late := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0011" {
			return 156, 156
		}
		return 0, 0
	}
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	p := dayplan.BuildWith(m, day, late, dayplan.Options{Calm: true, NoAirports: true, Staff: w})
	if a := p.Of(m.Flights[3]); a.Reserve || a.LateCrew != 91 || a.DepDelay != 91 || a.Cancelled {
		t.Fatalf("no whole crew of reserves answers, and UA22 waits 91 minutes: %+v", a)
	}
	if got := called(r); len(got) != 0 {
		t.Errorf("the reserves called are %v, want none", got)
	}

	w = New(m, day, nil)
	r = w.Roster("UA")
	well(r)
	if n := w.AddStandby("UA", "ORD", 2); n != 2 {
		t.Fatalf("%d standby crews came, want 2", n)
	}
	p = dayplan.BuildWith(m, day, late, dayplan.Options{Calm: true, NoAirports: true, Staff: w})
	if a := p.Of(m.Flights[3]); !a.Reserve || a.DepDelay != 90 || a.LateCrew != 0 || a.Cancelled {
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
