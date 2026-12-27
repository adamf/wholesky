package dayplan

import (
	"fmt"
	"testing"

	"github.com/adamf/jetway/pkg/recovery"

	"github.com/adamf/wholesky/internal/world"
)

// threeLines is a day of 3 aircraft of 1 type. N1 flies Chicago to Boston
// and back, N2 Chicago to Denver and back, and N3 flies to Boston at 0600
// and stays.
func threeLines() *world.Manifest {
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 7 * 60, ArrMin: 9 * 60, Tail: "N1", Equipment: "738", Seats: 160},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "ORD", DepMin: 10 * 60, ArrMin: 12 * 60, Tail: "N1", Equipment: "738", Seats: 160},
		{Carrier: "UA", Number: "0021", From: "ORD", To: "DEN", DepMin: 8 * 60, ArrMin: 10 * 60, Tail: "N2", Equipment: "738", Seats: 160},
		{Carrier: "UA", Number: "0022", From: "DEN", To: "ORD", DepMin: 11 * 60, ArrMin: 13 * 60, Tail: "N2", Equipment: "738", Seats: 160},
		{Carrier: "UA", Number: "0031", From: "ORD", To: "BOS", DepMin: 6 * 60, ArrMin: 8 * 60, Tail: "N3", Equipment: "738", Seats: 160},
	}}
}

// partiesOf is n parties of 4 passengers on a flight.
func partiesOf(f world.Flight, n int) []recovery.Party {
	var out []recovery.Party
	for i := 0; i < n; i++ {
		out = append(out, recovery.Party{ID: fmt.Sprintf("%s#%d", Key(f), i), Count: 4, Fare: 40000, Legs: []string{Key(f)}})
	}
	return out
}

// The day of a carrier as the solver takes it, and the solver's plan
// carried out. N1 begins the day at Denver, and its 2 legs have no
// aircraft. UA1 has 100 passengers and UA21 has 20.
//
// By hand, with 5,000 for a cancelled flight, 1,000 for a passenger with
// no seat today and 10 for a leg with another aircraft. With no move UA1
// and UA2 do not fly: 10,000, and their 140 passengers have no seat,
// because the flight to Boston at 0600 has left when they are at the
// airport: 140,000. The day costs 150,000. The plan has N2 fly UA1 and
// UA2, with the crew of those legs. UA21 then has no aircraft. Its crew
// stays at Chicago, so UA22 has no crew at Denver, with N1 or with no
// aircraft: 2 flights at 5,000, and their 40 passengers 40,000. 2 legs
// have another aircraft: 20. The day costs 50,020. The plan of the day
// then has the same 2 flights cancelled.
func TestTheDayOfACarrierForTheSolverAndItsPlanCarriedOut(t *testing.T) {
	m := threeLines()
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "DEN"}})
	one, two, out, back := m.Flights[0], m.Flights[1], m.Flights[2], m.Flights[3]
	if !p.Of(one).NoAircraft() || !p.Of(two).NoAircraft() || p.Summary.Cancelled != 2 {
		t.Fatalf("the day before the plan: UA1 %+v, UA2 %+v, %d cancelled", p.Of(one), p.Of(two), p.Summary.Cancelled)
	}
	if n := p.Trouble(m, "UA", 5*60, 60); n != 1 {
		t.Fatalf("%d lines are in trouble, want the line of N1", n)
	}
	opt := SolveOptions{Costs: recovery.Costs{DelayMinute: 100, Grace: 15, Cancel: 5000, NoSeat: 1000, Swap: 10}}
	opt.Parties = append(append(append(partiesOf(one, 25), partiesOf(two, 10)...), partiesOf(out, 5)...), partiesOf(back, 5)...)
	pr := p.Problem(m, "UA", 5*60, opt)
	if len(pr.Flights) != 5 || len(pr.Aircraft) != 3 || pr.Now != 300 || pr.End != SolveEnd {
		t.Fatalf("the problem has %d flights and %d aircraft at %d: %+v", len(pr.Flights), len(pr.Aircraft), pr.Now, pr)
	}
	for _, ac := range pr.Aircraft {
		want := map[string][2]string{"N1": {"DEN", "ORD"}, "N2": {"ORD", "ORD"}, "N3": {"ORD", "BOS"}}[ac.Tail]
		if ac.At != want[0] || ac.Must != want[1] || ac.Type != "738" || len(ac.Cabins) != 1 || ac.Cabins[0] != 160 {
			t.Errorf("the aircraft %s is at %s and must end at %s, with the cabins %v: want %s and %s, and 1 cabin of 160", ac.Tail, ac.At, ac.Must, ac.Cabins, want[0], want[1])
		}
	}
	for _, fl := range pr.Flights {
		if fl.ID == Key(one) && (fl.Aircraft != "N1" || fl.Dep != 420 || fl.Arr != 540 || fl.Earliest != 420 || fl.Left || fl.Turn != MinTurnMin) {
			t.Errorf("UA1 in the problem: %+v", fl)
		}
	}
	pl := recovery.Solve(pr, recovery.Options{})
	if len(pr.Crews) != 3 || !pr.FixedCrews || pr.Crews[0].ID != "N1/1" || pr.Crews[0].At != "ORD" || pr.Crews[1].ID != "N2/1" || pr.Crews[2].At != "ORD" {
		t.Fatalf("the crews of the problem: %+v, fixed %v", pr.Crews, pr.FixedCrews)
	}
	if pl.Before.Total() != 150000 || pl.Cost.Total() != 50020 || pl.Count.Cancelled != 2 || pl.Count.NoSeat != 40 {
		t.Fatalf("the day costs %d with no move and %d under the plan, with %d cancelled and %d passengers with no seat: want 150000, 50020, 2 and 40", pl.Before.Total(), pl.Cost.Total(), pl.Count.Cancelled, pl.Count.NoSeat)
	}
	done, changed := p.CarryOut(m, "UA", pl, 5*60, opt)
	if done.Swapped != 2 || done.Cancelled != 0 || done.Refused != 0 || len(done.Gone) != 0 {
		t.Fatalf("the desk did %+v: want 2 legs with another aircraft and no flight that it cancels", done)
	}
	if a := p.Of(one); a.Cancelled || a.DepDelay != 0 || p.Aircraft(one) != "N2" {
		t.Errorf("UA1 after the plan: %+v with %s, want N2 and on time", a, p.Aircraft(one))
	}
	if a := p.Of(two); a.Cancelled || p.Aircraft(two) != "N2" {
		t.Errorf("UA2 after the plan: %+v with %s", a, p.Aircraft(two))
	}
	if a := p.Of(out); !a.NoAircraft() || p.Aircraft(out) != "N2" {
		t.Errorf("UA21 after the plan: %+v with %s, want no aircraft: N2 is at Boston", a, p.Aircraft(out))
	}
	if a := p.Of(back); !a.Cancelled || len(changed) != 4 {
		t.Errorf("UA22 after the plan: %+v, and %d legs changed: want it cancelled, and 4", a, len(changed))
	}
	// A leg that the plan has cancelled for its crew has no crew in the
	// problem: the solver has no reserve to give it.
	timed := BuildWith(m, testDay, onTime, Options{Calm: true})
	timed.Update(back, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "crew: over the limits", "A" })
	for _, fl := range timed.Problem(m, "UA", 5*60, opt).Flights {
		if fl.ID == Key(back) && fl.Crew != "" || fl.ID == Key(out) && fl.Crew != "N2/1" {
			t.Errorf("%s has the crew %q in the problem", fl.ID, fl.Crew)
		}
	}
	// An aircraft of another type takes no leg.
	wide := threeLines()
	wide.Flights = append(wide.Flights, world.Flight{Carrier: "UA", Number: "0041", From: "ORD", To: "BOS", DepMin: 15 * 60, ArrMin: 17 * 60, Tail: "N4", Equipment: "789", Seats: 250})
	w := BuildWith(wide, testDay, onTime, Options{Calm: true})
	if done, _ := w.CarryOut(wide, "UA", &recovery.Plan{Flights: []recovery.FlightPlan{{ID: Key(one), Aircraft: "N4"}}}, 5*60, opt); done.Refused != 1 || done.Swapped != 0 || w.Aircraft(one) != "N1" {
		t.Errorf("the desk gave UA1 to a 789: %+v, and UA1 has %s", done, w.Aircraft(one))
	}
	// The day as the plan of the day then has it, in the solver's
	// numbers.
	opt.AsFlown = true
	then := recovery.Evaluate(p.Problem(m, "UA", 5*60, opt))
	if then.Count.Cancelled != pl.Count.Cancelled || then.Count.NoSeat != pl.Count.NoSeat || then.Cost.Total() != 50000 || p.Summary.Cancelled != 2 {
		t.Errorf("the day then has %d cancelled and %d passengers with no seat, at %d, and the plan of the day has %d cancelled: want the plan's 2 and 40, 50000, and 2", then.Count.Cancelled, then.Count.NoSeat, then.Cost.Total(), p.Summary.Cancelled)
	}
	// A plan for a flight that has left changes nothing.
	q := BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "DEN"}})
	if done, _ := q.CarryOut(m, "UA", pl, 14*60, opt); done.Swapped != 0 {
		t.Errorf("at 1400 the desk gave %d legs another aircraft: each leg has left", done.Swapped)
	}
	// A cancelled flight and a flight that the plan holds.
	r := BuildWith(m, testDay, onTime, Options{Calm: true})
	moves := &recovery.Plan{Moves: []recovery.Move{{Kind: recovery.MoveCancel, Flight: Key(out)}, {Kind: recovery.MoveDelay, Flight: Key(one), Minutes: 40},
		{Kind: recovery.MoveCancel, Flight: Key(two), Forced: true}}}
	done, _ = r.CarryOut(m, "UA", moves, 5*60, opt)
	if done.Cancelled != 1 || done.Held != 1 || len(done.Gone) != 1 || Key(done.Gone[0]) != Key(out) {
		t.Fatalf("the desk did %+v: want UA21 cancelled and UA1 held", done)
	}
	if a := r.Of(out); !a.Cancelled || a.Reason != ReasonPlan || a.Code != "A" {
		t.Errorf("UA21 after the plan: %+v", a)
	}
	if a := r.Of(one); a.DepDelay != 40 || a.Cancelled {
		t.Errorf("UA1 after the plan: %+v, want 40 minutes late", a)
	}
	if a := r.Of(two); a.Cancelled {
		t.Errorf("UA2 is cancelled: the plan did not choose that move, and the day does not force it")
	}
	if a := r.Of(back); !a.NoAircraft() {
		t.Errorf("UA22 after UA21 was cancelled: %+v, want no aircraft", a)
	}
	// The cancelled flight is not in the next problem, and it is in the
	// day as flown, with no aircraft.
	opt.AsFlown = false
	if next := r.Problem(m, "UA", 5*60, opt); len(next.Flights) != 4 {
		t.Errorf("the next problem has %d flights, want 4: UA21 is cancelled for good", len(next.Flights))
	}
	opt.AsFlown = true
	flown := r.Problem(m, "UA", 5*60, opt)
	if len(flown.Flights) != 5 || len(flown.Aircraft) != 3 {
		t.Errorf("the day as flown has %d flights and %d aircraft, want 5 and 3: 2 flights do not fly", len(flown.Flights), len(flown.Aircraft))
	}
}
