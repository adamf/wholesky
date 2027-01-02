package workforce

import (
	"fmt"
	"testing"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// positionWorld is 1 carrier with its hub at ORD. N1 and N2 are of the
// small type, with 76 seats. N3 to N6 are of the large type, and fly from
// DEN to MSP and back 2 times each: DEN has 10 of the 20 departures and
// MSP 8, and they are crew bases with ORD.
//
//	N1: UA1 DEN-BOS 1000-1330, UA2 BOS-DEN 1500-1830
//	N2: UA5 ORD-DEN 0700-0900, UA6 DEN-ORD 1000-1200
func positionWorld() *world.Manifest {
	leg := func(n, tail, typ string, seats int, from, to string, dep, arr int) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: typ, Seats: seats}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "N1", "E75", 76, "DEN", "BOS", 10*60, 13*60+30), leg("0002", "N1", "E75", 76, "BOS", "DEN", 15*60, 18*60+30),
		leg("0005", "N2", "E75", 76, "ORD", "DEN", 7*60, 9*60), leg("0006", "N2", "E75", 76, "DEN", "ORD", 10*60, 12*60)}}
	for a := 0; a < 4; a++ {
		for i := 0; i < 4; i++ {
			from, to := "DEN", "MSP"
			if i%2 == 1 {
				from, to = to, from
			}
			m.Flights = append(m.Flights, leg(fmt.Sprintf("%04d", 100+10*a+i), fmt.Sprintf("N%d", 3+a), "320", 150, from, to, 6*60+180*i+10*a, 6*60+180*i+10*a+110))
		}
	}
	return m
}

// A reserve of another base takes the position that the base of a duty
// cannot fill (item 11 of the list of 31 December 2026).
//
// Each captain of the small type at DEN has other work, and the roster
// gives the duty of N1 no crew: UA1 and UA2 do not fly. At 0500 a seat
// positions a crew from ORD on UA5, which is at DEN at 0900. The duty
// needs 1 captain, 1 first officer and 2 flight attendants for 76 seats.
// DEN has a first officer and 2 flight attendants of the line who are
// free: they fly the duty. The captain is the reserve captain who is on
// call at ORD. UA1 leaves on time. Until 31 December 2026 the roster
// replaced members of a crew only: a duty with no crew had no member to
// replace, and the answer was no.
//
// The plan made again names the same 4 members. When the ride is
// cancelled the 4 are free again, and the duty has no crew.
func TestAReserveOfAnotherBaseTakesThePositionThatABaseCannotFill(t *testing.T) {
	m := positionWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	small := FleetOf("E75", 76, false)
	if !r.IsBase("DEN") || !r.IsBase("ORD") {
		t.Fatalf("the bases of UA are %v, want ORD and DEN among them", r.Bases)
	}
	for i := range r.Members {
		if mb := &r.Members[i]; mb.Base == "DEN" && mb.Group == Captain && mb.Fleet == small {
			mb.duty, mb.called = "another day's work", mb.Reserve
		}
	}
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: w})
	one, two, five := m.Flights[0], m.Flights[1], m.Flights[2]
	if a := p.Of(one); !a.Cancelled || a.Reason != "crew: no legal captain at DEN for the 1000 duty" {
		t.Fatalf("UA1 with no captain at DEN: %+v", a)
	}
	before := called(r)
	pos, _ := p.Position(m, one, "ORD", five, 300)
	if !pos.Used || pos.Arrives != 540 {
		t.Fatalf("the positioning of a crew from ORD on UA5: %+v", pos)
	}
	if a, b := p.Of(one), p.Of(two); a.Cancelled || !a.Reserve || a.DepDelay != 0 || b.Cancelled {
		t.Errorf("UA1 and UA2 with the positioned crew: %+v, %+v", a, b)
	}
	ds := r.duties["UA/N1/1"]
	if ds == nil || len(ds.crew) != 4 {
		t.Fatalf("the duty of N1 in the roster: %+v, want a crew of 4", ds)
	}
	names := map[string]bool{}
	var crew []string
	for _, i := range ds.crew {
		mb := r.Members[i]
		if mb.duty != "UA/N1/1" || mb.Fleet != small {
			t.Errorf("%s of the crew is on %q and of the fleet %s", mb.ID, mb.duty, mb.Fleet)
		}
		names[mb.ID] = true
		crew = append(crew, fmt.Sprintf("%s of %s, reserve %v, called %v", mb.Group, mb.Base, mb.Reserve, mb.called))
	}
	want := []string{"captain of ORD, reserve true, called true", "first officer of DEN, reserve false, called false",
		"flight attendant of DEN, reserve false, called false", "flight attendant of DEN, reserve false, called false"}
	if fmt.Sprint(crew) != fmt.Sprint(want) {
		t.Errorf("the crew of the duty is %q\nwant %q", crew, want)
	}
	after := called(r)
	if got := [3]int{after[Captain] - before[Captain], after[FirstOfficer] - before[FirstOfficer], after[FlightAttendant] - before[FlightAttendant]}; got != [3]int{1, 0, 0} {
		t.Errorf("the reserves that were called are %v, want 1 captain", got)
	}
	if changed := p.Replan(m, "UA", "N1", 300); len(changed) != 0 {
		t.Errorf("the plan made again changes %d legs", len(changed))
	}
	if again := r.duties["UA/N1/1"]; again == nil || len(again.crew) != 4 {
		t.Fatalf("the duty of N1 after the plan was made again: %+v", again)
	}
	for _, i := range r.duties["UA/N1/1"].crew {
		if !names[r.Members[i].ID] {
			t.Errorf("the plan made again names %s, who was not of the crew", r.Members[i].ID)
		}
	}
	p.Update(five, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N1", 330)
	const lost = "crew: no legal captain at DEN for the 1000 duty, and the reserve crew from ORD does not come: the flight that the crew was to ride is cancelled"
	if a := p.Of(one); !a.Cancelled || a.Reason != lost {
		t.Errorf("UA1 after the ride of its crew was cancelled: %+v\nwant the reason %q", a, lost)
	}
	if got := called(r); got[Captain] != before[Captain] || got[FirstOfficer] != before[FirstOfficer] || got[FlightAttendant] != before[FlightAttendant] {
		t.Errorf("after the ride was cancelled the called reserves are %v, and they were %v", got, before)
	}
	for id := range names {
		for i := range r.Members {
			if mb := r.Members[i]; mb.ID == id && (mb.duty != "" || mb.called) {
				t.Errorf("%s is on %q, called %v, after the ride was cancelled", id, mb.duty, mb.called)
			}
		}
	}
}

// The roster says why no reserve takes a duty, with the count of the
// reserves and what each one is. The world is positionWorld. Each captain
// of the small type at DEN has other work, so the duty of N1 has no crew,
// and a crew from ORD is asked for UA1 on the ride UA5.
//
// ORD has 1 reserve captain of the small type. He is sick: the plan says
// "of 1, 1 sick, 0 called out, 0 on a day off". Then he is well and is
// called out for another duty: "of 1, 0 sick, 1 called out, 0 on a day
// off". In the 2 cases no reserve is over a limit of the duty: none is
// free to be asked. Until 1 January 2027 the plan said "no reserve at ORD
// can fly the rest of the duty", which names a limit that no member was
// over.
func TestTheRosterSaysWhyNoReserveTakesADuty(t *testing.T) {
	m := positionWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	small := FleetOf("E75", 76, false)
	var reserve *Member
	n := 0
	for i := range r.Members {
		mb := &r.Members[i]
		if mb.Group != Captain || mb.Fleet != small {
			continue
		}
		switch {
		case mb.Base == "DEN":
			mb.duty, mb.called = "another day's work", mb.Reserve
		case mb.Base == "ORD" && mb.Reserve:
			reserve = mb
			n++
		}
	}
	if n != 1 {
		t.Fatalf("ORD has %d reserve captains of the small type, and the test was written for 1", n)
	}
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: w})
	one, five := m.Flights[0], m.Flights[2]
	if a := p.Of(one); !a.Cancelled {
		t.Fatalf("UA1 with no captain at DEN: %+v", a)
	}
	reserve.sick = true
	want := "no reserve captain of ORD is free for the duty: of 1, 1 sick, 0 called out, 0 on a day off"
	if pos, _ := p.Position(m, one, "ORD", five, 300); pos.Used || pos.Failed != want {
		t.Errorf("with the reserve sick the positioning of a crew from ORD is %+v\nwant the refusal %q", pos, want)
	}
	reserve.sick, reserve.duty, reserve.called = false, "another duty", true
	want = "no reserve captain of ORD is free for the duty: of 1, 0 sick, 1 called out, 0 on a day off"
	if pos, _ := p.Position(m, one, "ORD", five, 300); pos.Used || pos.Failed != want {
		t.Errorf("with the reserve called out the positioning of a crew from ORD is %+v\nwant the refusal %q", pos, want)
	}
	// The reserve is free: the crew is positioned, as the test above has it.
	reserve.duty, reserve.called = "", false
	if pos, _ := p.Position(m, one, "ORD", five, 300); !pos.Used {
		t.Errorf("with the reserve free the positioning of a crew from ORD is %+v, want a crew", pos)
	}
}
