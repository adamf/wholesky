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
