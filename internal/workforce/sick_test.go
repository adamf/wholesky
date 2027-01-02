package workforce

import (
	"errors"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// sickWorld is 1 carrier with its hub and its crew base at ORD. N1 flies
// UA1 from ORD at 0700 and UA2 back from BOS at 1000. N2 came to ORD at
// 0300 and has no more legs.
func sickWorld() *world.Manifest {
	leg := func(n, tail, from, to string, dep, arr int) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "320", Seats: 150}
	}
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "N1", "ORD", "BOS", 7*60, 9*60), leg("0002", "N1", "BOS", "ORD", 10*60, 12*60), leg("0005", "N2", "BOS", "ORD", 60, 180)}}
}

// callsInSick has the captain of duty 1 of N1 call in sick at a minute of
// the day, and -1 is a call that the day began with.
func callsInSick(t *testing.T, w *Workforce, minute int) {
	t.Helper()
	r := w.Roster("UA")
	ds := r.duties["UA/N1/1"]
	if ds == nil {
		t.Fatal("the roster has no duty 1 of N1")
	}
	for _, i := range ds.crew {
		if m := &r.Members[i]; m.Group == Captain {
			m.sick, m.short, m.sickAt = true, true, time.Time{}
			if minute >= 0 {
				m.sickAt = day.Add(time.Duration(minute) * time.Minute)
			}
			return
		}
	}
	t.Fatal("duty 1 of N1 has no captain")
}

// A pilot who calls in sick hours ahead does not make the flight late.
// The owner reported on 31 December 2026 that such a call made the flight
// leave 90 minutes late.
//
// UA1 leaves ORD, a crew base, at 0700. A reserve is at the aircraft 90
// minutes after the call (dayplan.ReserveCall). The captain calls in sick
// at 0400: the reserve is there at 0530, and UA1 leaves at 0700. With a
// call at 0600 the reserve is there at 0730: UA1 leaves 30 minutes late.
// With a call at 0655 it leaves 85 minutes late. A call that the day
// began with has no minute: the desk finds it at the gate, and UA1 leaves
// 90 minutes late, as before.
func TestASickCallHoursAheadDoesNotMakeTheFlightLate(t *testing.T) {
	for _, c := range []struct{ call, late int }{{240, 0}, {330, 0}, {360, 30}, {415, 85}, {-1, 90}} {
		m := sickWorld()
		w := New(m, day, nil)
		well(w.Roster("UA"))
		p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: w})
		one := m.Flights[0]
		if a := p.Of(one); a.Cancelled || a.Reserve || a.DepDelay != 0 {
			t.Fatalf("UA1 before the call: %+v", a)
		}
		callsInSick(t, w, c.call)
		p.Replan(m, "UA", "N1", max(c.call, 0))
		if a := p.Of(one); a.Cancelled || !a.Reserve || a.DepDelay != c.late {
			t.Errorf("a call at minute %d: UA1 leaves %d minutes late with a reserve %v, want %d: %+v", c.call, a.DepDelay, a.Reserve, c.late, a)
		}
		// The plan made again has the same time.
		p.Replan(m, "UA", "N1", max(c.call, 0))
		if a := p.Of(one); a.Cancelled || !a.Reserve || a.DepDelay != c.late {
			t.Errorf("a call at minute %d, with the plan made again: %+v", c.call, a)
		}
	}
}

// A leg has the reserve pilots of a base before a ferry of its line. At
// 0320 a seat ferries N1 from ORD to BOS, from 1500, after its 2 legs: no
// crew is with N1 then, and the reserve captain and the reserve first
// officer of ORD have the ferry. At 0400 the captain of UA1 calls in sick.
// The plan works the line of N1 again: the pilots of the ferry go back on
// call first, UA1 has the reserve captain and leaves at 0700, and the
// ferry, which asks after each leg, has no captain. Until 31 December 2026
// the ferry kept the pilots: UA1 was cancelled for crew, and the ferry
// then flew with the crew of UA1 and the reserve.
func TestALegHasTheReservePilotsBeforeAFerryOfItsLine(t *testing.T) {
	m := sickWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: w})
	for _, f := range m.Flights {
		p.Depart(f, 200)
	}
	fe, _ := p.AddFerry(m, dayplan.Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: 900, Block: 120}, 200)
	if fe.Failed != "" || !fe.Reserve || fe.Out != 900 {
		t.Fatalf("the ferry of N1 with the reserve pilots of ORD: %+v", fe)
	}
	if got := called(r); got[Captain] != 1 || got[FirstOfficer] != 1 {
		t.Fatalf("the reserves that are called are %v, want the captain and the first officer of the ferry", got)
	}
	callsInSick(t, w, 240)
	// The ferry can leave from 1500, and waits 8 hours for reserve pilots.
	const noPilots = "no crew is with N1 at ORD: no reserve pilots at ORD can fly N1 from 1500 to 2300"
	p.Replan(m, "UA", "N1", 240)
	if a := p.Of(m.Flights[0]); a.Cancelled || !a.Reserve || a.DepDelay != 0 {
		t.Fatalf("UA1 with the reserve captain leaves at 0700: %+v", a)
	}
	if got := p.Ferries("UA"); len(got) != 1 || got[0].Failed != noPilots {
		t.Errorf("the ferry after UA1 took the reserve captain: %+v", got)
	}
	// The plan made again is the same plan.
	p.Replan(m, "UA", "N1", 240)
	if a := p.Of(m.Flights[0]); a.Cancelled || !a.Reserve || a.DepDelay != 0 {
		t.Errorf("UA1 after the plan was made again: %+v", a)
	}
	if got := p.Ferries("UA"); len(got) != 1 || got[0].Failed != noPilots {
		t.Errorf("the ferry after the plan was made again: %+v", got)
	}
}

// A standby crew is members on a day off. In the world of 2 long duties
// the base ORD has 1 captain, 1 first officer and 6 flight attendants of
// the narrow-body fleet on a day off. A crew is 1 captain, 1 first officer
// and 2 flight attendants: of 10 crews that are asked for, 1 comes. A
// second call finds no captain, and is refused with the counts. A station
// that is no crew base has no standby crew.
func TestAStandbyCrewIsMembersOnADayOff(t *testing.T) {
	w := New(longWorld(), day, nil)
	well(w.Roster("UA"))
	if came, err := w.Standby("UA", "ORD", 10); err != nil || came != 1 {
		t.Fatalf("%d standby crews came (%v), want 1", came, err)
	}
	came, err := w.Standby("UA", "ORD", 1)
	const want = "no more members of ORD are on a day off: 1 of 1 captains on a day off came in, 1 of 1 first officers on a day off came in, 2 of 6 flight attendants on a day off came in"
	var no *laws.Refusal
	if !errors.As(err, &no) || came != 0 || no.Class != laws.ClassCrew || no.Is != laws.CrewRest || no.Asked != laws.CrewStandby || no.Why != want {
		t.Errorf("the second call: %d crews, %v", came, err)
	}
	if _, err := w.Standby("UA", "LAX", 1); laws.Why(err) != "LAX is no crew base of UA" {
		t.Errorf("standby at a station that is no crew base: %v", err)
	}
	if n := w.AddStandby("UA", "ORD", 1); n != 0 {
		t.Errorf("AddStandby brought %d crews when none is left", n)
	}
}

// The roster keeps the minute of a sick call that comes while the day
// runs, and a leg that no reserve can fly says that its captain is sick.
//
// At 0400 each member who has not reported calls in sick (SickCalls with
// a rate of 1). Each member but the captain of UA1 is then well again:
// the call of the captain has its minute, 0400, the reserve captain is at
// the aircraft at 0530, and UA1 leaves at 0700. With the reserve captains
// of ORD sick too, no reserve answers: UA1 is cancelled for crew, and the
// reason is the sick call, which is no limit of a duty.
func TestTheRosterKeepsTheMinuteOfASickCall(t *testing.T) {
	for _, reserves := range []bool{true, false} {
		m := sickWorld()
		w := New(m, day, nil)
		r := w.Roster("UA")
		well(r)
		p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: w})
		if n := w.SickCalls("UA", 1, "a test", day.Add(4*time.Hour)); n == 0 {
			t.Fatal("nobody called in sick")
		}
		captain := ""
		for _, i := range r.duties["UA/N1/1"].crew {
			if r.Members[i].Group == Captain {
				captain = r.Members[i].ID
			}
		}
		for i := range r.Members {
			mm := &r.Members[i]
			if mm.ID != captain && !(mm.Reserve && mm.Group == Captain && !reserves) {
				mm.sick, mm.short = false, false
			}
		}
		p.Replan(m, "UA", "N1", 240)
		a := p.Of(m.Flights[0])
		switch {
		case reserves && (a.Cancelled || !a.Reserve || a.DepDelay != 0):
			t.Errorf("UA1 with a reserve captain who was called at 0400: %+v", a)
		case !reserves && a.Reason != "crew: captain "+captain+" called in sick":
			t.Errorf("UA1 with no reserve captain: %+v", a)
		}
	}
}
