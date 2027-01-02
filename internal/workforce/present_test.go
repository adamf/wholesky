package workforce

import (
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// well makes every member of a roster well, so that a test decides who is
// sick.
func well(r *Roster) {
	for i := range r.Members {
		r.Members[i].sick, r.Members[i].short = false, false
	}
}

// crews is who flies each duty of a roster.
func crews(r *Roster) map[string]string {
	out := map[string]string{}
	for id, ds := range r.duties {
		var names []string
		for _, i := range ds.crew {
			names = append(names, r.Members[i].ID)
		}
		sort.Strings(names)
		out[id] = strings.Join(names, " ")
	}
	return out
}

// tails is each tail of a manifest, once.
func tails(m *world.Manifest) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range m.Flights {
		if !seen[f.Tail] {
			seen[f.Tail] = true
			out = append(out, f.Tail)
		}
	}
	return out
}

// Standby crews that come in change no other crew. Until 23 December 2026
// the plan gave back every crew of a line that it worked again and asked
// for crews afresh. The roster gives each position to the next member in
// turn, so the second asking named other people: for the duties still to
// come, and for the duties that had flown.
func TestStandbyCrewsChangeNoOtherCrew(t *testing.T) {
	m := testWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w})
	before := crews(r)
	if len(before) != 24 {
		t.Fatalf("%d duties staffed, want 2 for each of the 12 tails", len(before))
	}
	if got := w.AddStandby("UA", "ORD", 2); got != 2 {
		t.Fatalf("%d standby crews came, want 2", got)
	}
	// 1000: every first duty has begun, and no second duty has.
	for _, tail := range tails(m) {
		if changed := p.Replan(m, "UA", tail, 10*60); len(changed) != 0 {
			t.Errorf("standby crews changed the flights of %s: %v", tail, changed)
		}
	}
	after := crews(r)
	for id, names := range before {
		if after[id] != names {
			t.Errorf("the crew of %s was %s and is now %s", id, names, after[id])
		}
	}
}

// A sick call at noon is a call from somebody who has not reported.
//
// Each of the 12 tails flies ORD-BOS, BOS-ORD and ORD-LAX with a crew that
// reports before 0700, and LAX-ORD with a second crew that reports at 1600
// or later. At 1200 every member who can call in sick does. The crews of
// the first duties are at work, and their 36 flights stand: the ones that
// have landed, and the ORD-LAX legs still to leave. The second crews call
// in sick at Los Angeles, which is no crew base, and their 12 flights are
// cancelled for crew.
//
// Until 23 December 2026 a sick-out drew every member again, and the plan
// then staffed each line again from its first leg: flights that had landed
// became cancelled.
func TestASickCallAtNoonLeavesTheMorningAlone(t *testing.T) {
	m := testWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w})
	if p.Summary.Cancelled != 0 {
		t.Fatalf("a calm day to start: %+v", p.Summary)
	}
	before := crews(r)
	noon := day.Add(12 * time.Hour)
	if n := w.SickCalls("UA", 1, "noon", noon); n == 0 {
		t.Fatal("nobody called in sick")
	}
	for id, ds := range r.duties {
		for _, i := range ds.crew {
			if at := ds.sched.Duty.Report; !at.After(noon) && r.Members[i].sick {
				t.Errorf("%s reported at %s for %s and called in sick at noon", r.Members[i].ID, at.Format("1504"), id)
			}
		}
	}
	for _, tail := range tails(m) {
		p.Replan(m, "UA", tail, 12*60)
	}
	stood, cancelled := 0, 0
	for _, f := range m.Flights {
		a := p.Of(f)
		switch {
		case f.From == "LAX":
			if !a.ForCrew() || !strings.Contains(a.Reason, "called in sick") {
				t.Errorf("%s%s from LAX has a sick crew and no reserve: %+v", f.Carrier, f.Number, a)
			}
			cancelled++
		case a.Cancelled || a.DepDelay != 0 || a.Reserve:
			t.Errorf("%s%s %s-%s is flown by a crew that was at work at noon, and the sick calls changed it: %+v", f.Carrier, f.Number, f.From, f.To, a)
		default:
			stood++
		}
	}
	if stood != 36 || cancelled != 12 {
		t.Errorf("%d flights stood and %d were cancelled, want 36 and 12", stood, cancelled)
	}
	after := crews(r)
	for id, names := range before {
		if after[id] != names {
			t.Errorf("the crew of %s was %s and is now %s", id, names, after[id])
		}
	}
}

// outstationWorld is testWorld with Los Angeles as a station that is no
// crew base: only the first 2 tails go there, and the other 10 fly to
// Boston twice.
func outstationWorld() *world.Manifest {
	m := testWorld()
	for i, f := range m.Flights {
		if i < 8 {
			continue
		}
		switch {
		case f.To == "LAX":
			f.To, f.ArrMin, f.BlockMin = "BOS", f.DepMin+120, 120
		case f.From == "LAX":
			f.From, f.DepMin = "BOS", m.Flights[i-1].ArrMin+45
			f.ArrMin, f.BlockMin = f.DepMin+135, 135
		}
		m.Flights[i] = f
	}
	return m
}

// A reserve is positioned from a crew base to a station that has none.
// The captain of N000UA's second duty calls in sick at Los Angeles, at
// report for the 1700 to Chicago. No reserve is at Los Angeles, and the
// flight is cancelled for crew. A reserve captain at Chicago rides the
// 1155 of N001UA, which lands at Los Angeles at 1625. The flight can leave
// 30 minutes after that, at 1655: it leaves on time at 1700, with the
// reserve captain and the first officer and cabin crew that it had.
func TestAReserveIsPositionedFromABase(t *testing.T) {
	m := outstationWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	if r.IsBase("LAX") || !r.IsBase("ORD") {
		t.Fatalf("the crew bases are %v, want ORD and not LAX", r.Bases)
	}
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w})
	back, ride := m.Flights[3], m.Flights[6]
	if back.From != "LAX" || back.DepMin != 17*60 || ride.To != "LAX" || ride.DepMin != 11*60+55 || ride.ArrMin != 16*60+25 {
		t.Fatalf("the flights of the test: %+v and %+v", back, ride)
	}
	ds := r.duties["UA/N000UA/2"]
	var sick int32 = -1
	for _, i := range ds.crew {
		if r.Members[i].Group == Captain {
			sick = i
		}
	}
	r.Members[sick].sick, r.Members[sick].short = true, true
	p.Replan(m, "UA", "N000UA", 12*60)
	if a := p.Of(back); !a.ForCrew() {
		t.Fatalf("the 1700 from LAX with a sick captain: %+v", a)
	}
	pos, _ := p.Position(m, back, "ORD", ride, 12*60)
	if !pos.Used || pos.Arrives != 16*60+25 {
		t.Fatalf("the positioning: %+v", pos)
	}
	if a := p.Of(back); a.Cancelled || !a.Reserve || a.DepDelay != 0 {
		t.Errorf("the 1700 from LAX with a positioned captain: %+v", a)
	}
	if len(ds.called) != 1 {
		t.Fatalf("%d reserves were called, want the captain", len(ds.called))
	}
	if got := r.Members[ds.called[0]]; got.Group != Captain || got.Base != "ORD" || !got.Reserve {
		t.Errorf("the member positioned is %+v, want a reserve captain of ORD", got)
	}
	if len(ds.off) != 1 || ds.off[0] != sick || len(ds.crew) != 6 {
		t.Errorf("the duty has %d members on and %d off, want 6 on and the sick captain off", len(ds.crew), len(ds.off))
	}
	// The plan works the line again, and the positioning stands: the
	// reserve goes back on call and is called again.
	p.Replan(m, "UA", "N000UA", 13*60)
	if a := p.Of(back); a.Cancelled || !a.Reserve {
		t.Errorf("the 1700 from LAX after the line was worked again: %+v", a)
	}
	if len(ds.called) != 1 || len(ds.reliefs) != 1 {
		t.Errorf("after the line was worked again the duty has %d reserves in %d callouts, want 1 and 1", len(ds.called), len(ds.reliefs))
	}
}

// A crew that is left behind is replaced whole. N000UA has a fifth leg,
// ORD-BOS at 2145, that its second crew flies after LAX-ORD. Operations
// cancel the 1145 to Los Angeles. The aircraft stays at Chicago, and the
// 1700 from Los Angeles has none. The second crew is at Los Angeles. At
// 2145 the aircraft is at Chicago and that crew is not: reserves at
// Chicago, a crew base, take every position, the cabin's too. They are 1
// captain, 1 first officer and 4 flight attendants for 180 seats, and the
// flight leaves 90 minutes late.
func TestACrewLeftBehindIsReplacedWhole(t *testing.T) {
	m := testWorld()
	last := world.Flight{Carrier: "UA", Number: "0900", From: "ORD", To: "BOS", DepMin: 21*60 + 45, ArrMin: 23*60 + 45, BlockMin: 120, Seats: 180, Equipment: "320", Tail: "N000UA"}
	m.Flights = append(m.Flights, last)
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w})
	if a := p.Of(last); a.Duty != 2 || a.Cancelled {
		t.Fatalf("the fifth leg is the second duty's: %+v", a)
	}
	p.Update(m.Flights[2], func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	p.Replan(m, "UA", "N000UA", 11*60)
	if a := p.Of(m.Flights[3]); a.Reason != "no aircraft: N000UA is at ORD" {
		t.Errorf("the 1700 from LAX: %+v", a)
	}
	if a := p.Of(last); a.Cancelled || !a.Reserve || a.DepDelay != dayplan.ReserveCall {
		t.Fatalf("the 2145 from ORD with a crew of reserves: %+v", a)
	}
	ds := r.duties["UA/N000UA/2"]
	got := map[Group]int{}
	for _, i := range ds.called {
		got[r.Members[i].Group]++
	}
	if got[Captain] != 1 || got[FirstOfficer] != 1 || got[FlightAttendant] != 4 || len(ds.off) != 6 {
		t.Errorf("the reserves called were %v and %d members came off, want 1 captain, 1 first officer, 4 flight attendants and 6 off", got, len(ds.off))
	}
}

// called is the members of a roster who are called out, by group.
func called(r *Roster) map[Group]int {
	out := map[Group]int{}
	for i := range r.Members {
		if r.Members[i].called {
			out[r.Members[i].Group]++
		}
	}
	return out
}

// Reserve pilots at a crew base fly a ferry, and no cabin crew goes with
// an empty aircraft. N000UA has lost its first leg from Chicago, so that
// its line begins at Boston with the 0845 to Chicago. The night left the
// aircraft at Chicago, and the 0845 has no aircraft.
//
// At 0000 operations ask for a ferry to Boston, 2 hours. Every reserve is
// rested. The pilots are at the aircraft 90 minutes after the call: off at
// 0130, in at 0330. They are 1 captain and 1 first officer, reserves of
// Chicago, and nobody else is called out. The 0845 leaves on time with its
// own crew.
//
// Then every reserve pilot was on call until 1900 the day before. A pilot
// needs 10 hours of rest before a duty, so none can report before 0500.
// The ferry leaves 1 hour after that, at 0600, and is in at 0800. The
// 0845 still leaves on time.
func TestReservePilotsFlyAFerryAndNoCabinCrew(t *testing.T) {
	build := func(yesterday dayRec, starts map[string]string) (*world.Manifest, *Workforce, *Roster, *dayplan.Plan) {
		m := testWorld()
		m.Flights = m.Flights[1:]
		w := New(m, day, nil)
		r := w.Roster("UA")
		well(r)
		for i := range r.Members {
			if r.Members[i].Reserve {
				r.Members[i].hist = history{}
				r.Members[i].hist.days[0] = yesterday
			}
		}
		p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w, Starts: starts})
		return m, w, r, p
	}
	night := map[string]string{"UA/N000UA": "ORD"}
	_, _, plain, _ := build(dayRec{}, nil)
	if got := called(plain); len(got) != 0 {
		t.Fatalf("the schedule itself calls out %v, want nobody", got)
	}
	m, w, r, p := build(dayRec{}, night)
	first := m.Flights[0]
	if first.From != "BOS" || first.DepMin != 8*60+45 || first.Tail != "N000UA" {
		t.Fatalf("the first leg of the test: %+v", first)
	}
	if a := p.Of(first); a.Reason != "no aircraft: N000UA is at ORD" {
		t.Fatalf("the 0845 from Boston with the aircraft at Chicago: %+v", a)
	}
	ask := dayplan.Ferry{Carrier: "UA", Aircraft: "N000UA", From: "ORD", To: "BOS", Dep: dayplan.FerryNotice, Block: 120, Before: dayplan.Key(first)}
	fe, _ := p.AddFerry(m, ask, 0)
	if fe.Failed != "" || fe.Out != 90 || fe.In != 210 || !fe.Reserve {
		t.Fatalf("the ferry with rested reserves: %+v", fe)
	}
	id := "UA/N000UA/" + fe.Number
	ds := r.duties[id]
	if ds == nil || len(ds.crew) != 2 {
		t.Fatalf("the ferry's duty %s: %+v", id, ds)
	}
	groups := map[Group]int{}
	for _, i := range ds.crew {
		mb := r.Members[i]
		groups[mb.Group]++
		if !mb.Reserve || mb.Base != "ORD" || mb.Fleet != Narrowbody || !mb.called || mb.duty != id {
			t.Errorf("a pilot of the ferry: %+v", mb)
		}
	}
	if groups[Captain] != 1 || groups[FirstOfficer] != 1 {
		t.Errorf("the ferry's crew is %v, want 1 captain and 1 first officer", groups)
	}
	if got := called(r); got[Captain] != 1 || got[FirstOfficer] != 1 || got[FlightAttendant] != 0 {
		t.Errorf("the reserves called out are %v, want the 2 pilots of the ferry", got)
	}
	if a := p.Of(first); a.Cancelled || a.DepDelay != 0 || a.Reserve {
		t.Errorf("the 0845 after the ferry: %+v", a)
	}
	// The line worked again asks for the same 2 pilots, and no more.
	p.Replan(m, "UA", "N000UA", 30)
	if got := called(r); got[Captain] != 1 || got[FirstOfficer] != 1 || got[FlightAttendant] != 0 {
		t.Errorf("after the line was worked again the reserves called out are %v", got)
	}
	w.Unassign(dayplan.DutyRef{Carrier: "UA", Tail: "N000UA", N: 9001})
	if got := called(r); len(got) != 0 || r.duties[id] != nil {
		t.Errorf("after the ferry's duty was let go, %v are called out and the duty is %+v", got, r.duties[id])
	}

	m, _, _, p = build(dayRec{report: 300, length: 840, kind: kindReserve}, night)
	first = m.Flights[0]
	fe, _ = p.AddFerry(m, ask, 0)
	if fe.Failed != "" || fe.Out != 6*60 || fe.In != 8*60 {
		t.Fatalf("the ferry with reserves who were on call until 1900: %+v", fe)
	}
	if a := p.Of(first); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("the 0845 after the ferry at 0600: %+v", a)
	}
}

// Pilots of the hub fly an aircraft that stood for the night away from a
// crew base, and a leg brings them to it. N000UA is at Los Angeles, which
// is no crew base, and its line begins at Chicago with the 0600. No pilot
// is at Los Angeles: a ferry that names no flight for the pilots does not
// fly. 2 reserve pilots of Chicago ride the 1155 of N001UA, which is at
// Los Angeles at 1625. The ferry leaves 30 minutes later, at 1655, and the
// ferry of 4 hours is in at 2055. The duty is a layover for them. Until 1
// January 2027 the pilots were at the aircraft at 0600 with no leg that
// carried them.
func TestPilotsOfTheHubFlyAnAircraftThatStoodForTheNight(t *testing.T) {
	m := outstationWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	for i := range r.Members {
		if r.Members[i].Reserve {
			r.Members[i].hist = history{}
		}
	}
	if w.BaseFor("UA", "N000UA", "LAX") != "ORD" || w.BaseFor("UA", "N000UA", "ORD") != "ORD" {
		t.Fatalf("the base for LAX is %q and for ORD %q, want ORD for both", w.BaseFor("UA", "N000UA", "LAX"), w.BaseFor("UA", "N000UA", "ORD"))
	}
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w, Starts: map[string]string{"UA/N000UA": "LAX"}})
	first := m.Flights[0]
	if a := p.Of(first); a.Reason != "no aircraft: N000UA is at LAX" {
		t.Fatalf("the 0600 from Chicago with the aircraft at Los Angeles: %+v", a)
	}
	ask := dayplan.Ferry{Carrier: "UA", Aircraft: "N000UA", From: "LAX", To: "ORD", Dep: dayplan.FerryNotice, Block: 240, Before: dayplan.Key(first)}
	fe, _ := p.AddFerry(m, ask, 0)
	if want := "no crew is with N000UA at LAX: the reserve crew is at ORD, and N000UA is at LAX: a crew comes to an aircraft only on a leg that flies there"; fe.Failed != want {
		t.Fatalf("the ferry with no flight for the pilots: %+v\nwant it not to fly: %s", fe, want)
	}
	if got := called(r); len(got) != 0 {
		t.Fatalf("the reserves that are called for a ferry that does not fly: %v", got)
	}
	ride := m.Flights[6]
	if ride.From != "ORD" || ride.To != "LAX" || ride.Tail != "N001UA" || ride.DepMin != 11*60+55 || ride.ArrMin != 16*60+25 {
		t.Fatalf("the flight that the pilots ride: %+v", ride)
	}
	ask.Base, ask.Ride = "ORD", &ride
	fe, _ = p.AddFerry(m, ask, 0)
	if fe.Failed != "" || fe.Out != 16*60+55 || fe.In != 20*60+55 || !fe.Reserve {
		t.Fatalf("the ferry: %+v\nwant off 1655, in 2055", fe)
	}
	ds := r.duties["UA/N000UA/"+fe.Number]
	if ds == nil || len(ds.crew) != 2 || !ds.layover || ds.base != "ORD" {
		t.Fatalf("the ferry's duty: %+v", ds)
	}
	for _, i := range ds.crew {
		if mb := r.Members[i]; !mb.Reserve || mb.Base != "ORD" || mb.Group == FlightAttendant {
			t.Errorf("a pilot of the ferry: %+v", mb)
		}
	}
}

// A long ferry has relief pilots, as a long-haul leg has. The world has 2
// long-haul aircraft of 300 seats, each with a 1000 from Chicago of 13
// hours. N900UA stood for the night at Los Angeles, which is no crew base.
// A ferry of 10 hours to Chicago is flown by 1 captain and 2 first
// officers, reserves of the long-haul fleet at Chicago. They ride the 1145
// of N000UA, which is at Los Angeles at 1615: off at 1645, in 10 hours
// later. A ferry of 13 hours is over 12 and has 2 captains and 2 first
// officers. 2 pilots may not fly either: the limit of flight time without
// relief is 9 hours.
func TestALongFerryHasReliefPilots(t *testing.T) {
	for _, tc := range []struct{ block, captains, firsts int }{{600, 1, 2}, {780, 2, 2}} {
		m := outstationWorld()
		for _, tail := range []string{"N900UA", "N901UA"} {
			m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "09" + tail[2:4], From: "ORD", To: "NRT", DepMin: 10 * 60, ArrMin: 23 * 60, BlockMin: 780, Seats: 300, Equipment: "777", Tail: tail})
		}
		w := New(m, day, nil)
		r := w.Roster("UA")
		well(r)
		for i := range r.Members {
			if r.Members[i].Reserve {
				r.Members[i].hist = history{}
			}
		}
		p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w, Starts: map[string]string{"UA/N900UA": "LAX"}})
		long := m.Flights[len(m.Flights)-2]
		if a := p.Of(long); a.Reason != "no aircraft: N900UA is at LAX" {
			t.Fatalf("the 1000 of N900UA: %+v", a)
		}
		ride := m.Flights[2]
		if ride.From != "ORD" || ride.To != "LAX" || ride.DepMin != 11*60+45 || ride.ArrMin != 16*60+15 {
			t.Fatalf("the flight that the pilots ride: %+v", ride)
		}
		fe, _ := p.AddFerry(m, dayplan.Ferry{Carrier: "UA", Aircraft: "N900UA", From: "LAX", To: "ORD", Dep: dayplan.FerryNotice, Block: tc.block, Before: dayplan.Key(long), Base: "ORD", Ride: &ride}, 0)
		if fe.Failed != "" || fe.Out != 16*60+45 || fe.In != 16*60+45+tc.block {
			t.Fatalf("the ferry of %d minutes: %+v", tc.block, fe)
		}
		ds := r.duties["UA/N900UA/"+fe.Number]
		if ds == nil {
			t.Fatalf("the ferry of %d minutes has no duty", tc.block)
		}
		got := map[Group]int{}
		for _, i := range ds.crew {
			mb := r.Members[i]
			got[mb.Group]++
			if !mb.Reserve || mb.Base != "ORD" || mb.Fleet != Widebody {
				t.Errorf("a pilot of the ferry of %d minutes: %+v", tc.block, mb)
			}
		}
		if got[Captain] != tc.captains || got[FirstOfficer] != tc.firsts || got[FlightAttendant] != 0 {
			t.Errorf("the ferry of %d minutes is flown by %v, want %d captains and %d first officers", tc.block, got, tc.captains, tc.firsts)
		}
	}
}
