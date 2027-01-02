package workforce

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// ferryWorld is UA with its hub at Chicago. N1 flies Boston to Chicago
// from 0600 to 0800, and the night left it at Chicago. 8 more aircraft fly
// Chicago to Boston and back: the roster has 2 reserve first officers or
// more at Chicago.
func ferryWorld() *world.Manifest {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "BOS"}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}},
	}
	n := 0
	add := func(tail, from, to string, dep int) {
		n++
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", n), From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Seats: 150, Equipment: "320", Tail: tail, KM: 1391})
	}
	add("N1", "BOS", "ORD", 360)
	for i := 0; i < 8; i++ {
		tail := fmt.Sprintf("N%d", i+2)
		add(tail, "ORD", "BOS", 420+10*i)
		add(tail, "BOS", "ORD", 600+10*i)
	}
	return m
}

// A reserve pilot who calls in sick after the callout for a ferry comes
// off the ferry. 2 live worlds of 1 January 2027 had a breach of L5 at the
// same minute: "LS9047 has first officer LS-FO-00312, who is sick".
//
// The desk asks at 0800 for a ferry of N1 from Chicago to Boston, to
// leave at 1000. Chicago is a crew base: the roster calls a reserve
// captain and a reserve first officer, who report at 0900. At 0830 crews
// of UA call in sick, and the first officer of the ferry is one of them:
// the report is 30 minutes away, so the member is asked. The plan checks
// the duty of a line at its report and finds such a call there. It checks
// no duty of a ferry, and the aircraft has no flight to come for which the
// world works its line again. The roster takes the first officer off the
// ferry at the call, and the next reserve first officer of Chicago who is
// on call has the position: called at 0830, with the 90 minutes of a
// callout before 1000.
func TestAPilotOfAFerryWhoCallsInSickComesOffTheFerry(t *testing.T) {
	m := ferryWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w, Starts: map[string]string{"UA/N1": "ORD"}})
	fe, _ := p.AddFerry(m, dayplan.Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: 600, Block: 120}, 480)
	if fe.Failed != "" || fe.Out != 600 || fe.In != 720 {
		t.Fatalf("the ferry: %+v\nwant off 1000, in 1200", fe)
	}
	id := "UA/N1/" + fe.Number
	ds := r.duties[id]
	if ds == nil || len(ds.crew) != 2 || ds.sched.Duty.Report.Sub(day) != 9*time.Hour {
		t.Fatalf("the ferry's duty is %+v, want 2 pilots who report at 0900", ds)
	}
	var captain, first *Member
	for _, i := range ds.crew {
		if mm := &r.Members[i]; mm.Group == Captain {
			captain = mm
		} else {
			first = mm
		}
	}
	if captain == nil || first == nil || !first.Reserve || first.Base != "ORD" {
		t.Fatalf("the pilots of the ferry: %+v and %+v", captain, first)
	}
	// A sick-out of 1 member in 20 in which the first officer of the ferry
	// calls, and the captain and the other reserve first officers do not.
	seed := ""
	for n := 0; n < 5000 && seed == ""; n++ {
		s := fmt.Sprint("call ", n)
		ok := draw(first.ID, s, "sickout") < 0.05 && draw(captain.ID, s, "sickout") >= 0.05
		for _, j := range r.pools[poolKey{"ORD", Narrowbody, FirstOfficer, true}] {
			if other := &r.Members[j]; other.ID != first.ID && draw(other.ID, s, "sickout") < 0.05 {
				ok = false
			}
		}
		if ok {
			seed = s
		}
	}
	if seed == "" || len(r.pools[poolKey{"ORD", Narrowbody, FirstOfficer, true}]) < 2 {
		t.Fatalf("no sick-out in which only the first officer of the ferry calls, or 1 reserve first officer: %d", len(r.pools[poolKey{"ORD", Narrowbody, FirstOfficer, true}]))
	}
	w.SickCalls("UA", 0.05, seed, day.Add(8*time.Hour+30*time.Minute))
	if !first.sick {
		t.Fatalf("%s did not call in sick", first.ID)
	}
	if first.duty != "" || first.called {
		t.Errorf("%s is sick and is on %q (called out: %v), want off the ferry and off the list of reserves", first.ID, first.duty, first.called)
	}
	pilots := map[Group]*Member{}
	for _, i := range ds.crew {
		mm := &r.Members[i]
		pilots[mm.Group] = mm
		if mm.sick {
			t.Errorf("the ferry has %s %s, who is sick", mm.Group, mm.ID)
		}
	}
	if next := pilots[FirstOfficer]; len(ds.crew) != 2 || pilots[Captain] != captain || next == nil || next == first || !next.Reserve || next.Base != "ORD" || !next.called || next.duty != id {
		t.Errorf("the ferry after the call has %v, want the captain and the next reserve first officer of Chicago", crewIDs(r, id))
	}
	for _, dc := range w.DutyCrews("UA") {
		if dc.ID != id {
			continue
		}
		for _, sm := range dc.Stages[0].Members {
			if sm.Sick {
				t.Errorf("the picture has %s on the ferry, who is sick", sm.ID)
			}
		}
	}

	// With no other reserve first officer the position is open. The line
	// of the aircraft is worked again, and the ferry has no crew and does
	// not fly.
	w = New(m, day, nil)
	r = w.Roster("UA")
	fresh(r)
	p = dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w, Starts: map[string]string{"UA/N1": "ORD"}})
	fe, _ = p.AddFerry(m, dayplan.Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: 600, Block: 120}, 480)
	ds = r.duties["UA/N1/"+fe.Number]
	if fe.Failed != "" || ds == nil || len(ds.crew) != 2 {
		t.Fatalf("the second ferry: %+v with the duty %+v", fe, ds)
	}
	var on int32 = -1
	for _, i := range ds.crew {
		if r.Members[i].Group == FirstOfficer {
			on = i
		}
	}
	for _, j := range r.pools[poolKey{"ORD", Narrowbody, FirstOfficer, true}] {
		if j != on {
			r.Members[j].sick = true
		}
	}
	w.mu.Lock()
	w.sickCall(r, on, true, day.Add(8*time.Hour+30*time.Minute))
	w.mu.Unlock()
	if len(ds.crew) != 1 || r.Members[ds.crew[0]].Group != Captain {
		t.Fatalf("the ferry with no other first officer has %v, want the captain alone", crewIDs(r, "UA/N1/"+fe.Number))
	}
	p.Replan(m, "UA", "N1", 510)
	fes := p.Ferries("UA")
	if len(fes) != 1 || fes[0].Failed == "" || !strings.Contains(fes[0].Failed, "reserve") || fes[0].Out != 0 {
		t.Errorf("the ferry with no first officer, after its line was worked again: %+v\nwant a ferry that does not fly, with the reason", fes)
	}
}
