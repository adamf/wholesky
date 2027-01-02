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
// airport: 140,000. The day costs 150,000. N3 is at Chicago for UA31 at
// 0600, which has no passenger and costs 5,000 to lose, where UA1 costs
// 105,000. The plan has N3 fly UA1 and UA2, with the crew of those legs:
// 20. UA31 has N1, which is at Denver, and does not fly: 5,000. The day
// costs 5,020. The plan of the day then has UA31 with N1 and cancelled
// for its aircraft, and each other flight on time. Until 1 January 2027
// the search did not take an aircraft from an earlier flight: N2 flew UA1
// and UA2, its own 2 flights were lost, and the plan cost 50,020.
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
	if pl.Before.Total() != 150000 || pl.Cost.Total() != 5020 || pl.Count.Cancelled != 1 || pl.Count.NoSeat != 0 {
		t.Fatalf("the day costs %d with no move and %d under the plan, with %d cancelled and %d passengers with no seat: want 150000, 5020, 1 and 0", pl.Before.Total(), pl.Cost.Total(), pl.Count.Cancelled, pl.Count.NoSeat)
	}
	done, changed := p.CarryOut(m, "UA", pl, 5*60, opt)
	if done.Swapped != 2 || done.Cancelled != 0 || done.Refused != 0 || len(done.Gone) != 0 || len(done.Steps) != 3 || done.Steps[2] != "N1 has UA31/ORD in place of N3, and the plan does not fly it" {
		t.Fatalf("the desk did %+v: want 2 legs with another aircraft, UA31 with N1, and no flight that it cancels", done)
	}
	if a := p.Of(one); a.Cancelled || a.DepDelay != 0 || p.Aircraft(one) != "N3" {
		t.Errorf("UA1 after the plan: %+v with %s, want N3 and on time", a, p.Aircraft(one))
	}
	if a := p.Of(two); a.Cancelled || p.Aircraft(two) != "N3" {
		t.Errorf("UA2 after the plan: %+v with %s", a, p.Aircraft(two))
	}
	if a, b := p.Of(out), p.Of(back); a.Cancelled || b.Cancelled || p.Aircraft(out) != "N2" {
		t.Errorf("UA21 and UA22 after the plan: %+v and %+v with %s, want each on time with N2", a, b, p.Aircraft(out))
	}
	if a := p.Of(m.Flights[4]); !a.NoAircraft() || p.Aircraft(m.Flights[4]) != "N1" || len(changed) != 3 {
		t.Errorf("UA31 after the plan: %+v with %s, and %d legs changed: want no aircraft with N1, which is at Denver, and 3", a, p.Aircraft(m.Flights[4]), len(changed))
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
	if then.Count.Cancelled != pl.Count.Cancelled || then.Count.NoSeat != pl.Count.NoSeat || then.Cost.Total() != 5000 || p.Summary.Cancelled != 1 {
		t.Errorf("the day then has %d cancelled and %d passengers with no seat, at %d, and the plan of the day has %d cancelled: want the plan's 1 and 0, 5000, and 1", then.Count.Cancelled, then.Count.NoSeat, then.Cost.Total(), p.Summary.Cancelled)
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

// A flight that a plan of the solver holds is worked at the place of its
// hold, as the solver flew it. N1 is at Denver. The plan gives N2 the 2
// legs of N1 and holds UA21, the first leg of N2's own line, to 1230: N2
// is at Chicago again at 1200.
//
// By hand. N2 flies UA1 at 0700 and UA2 at 1000, in at 1200. UA22 leaves
// Denver at 1100: N2 is at Chicago then, and the crew of UA22 has not
// flown UA21 and is at Chicago too. UA22 does not fly. UA21 is worked
// after it: N2 has had its 30 minutes at 1230, its crew is at Chicago, and
// UA21 leaves 270 minutes late with no reserve. Until 1 January 2027 the
// plan of the day worked UA21 at the place of 0800, when N2 was at Boston,
// and cancelled it for its aircraft.
//
// The solver's day of the next problem is the plan's day: UA21 is held to
// 750 there, and 1 flight does not fly with no move. When the flight's own
// delay no longer reaches the hold, the hold is gone: UA21 is worked at
// the place of 0800 again and has no aircraft.
func TestAHeldFlightIsWorkedAtThePlaceOfItsHold(t *testing.T) {
	m := threeLines()
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "DEN"}})
	one, two, out, back := m.Flights[0], m.Flights[1], m.Flights[2], m.Flights[3]
	pl := &recovery.Plan{
		Flights: []recovery.FlightPlan{{ID: Key(one), Aircraft: "N2"}, {ID: Key(two), Aircraft: "N2"}, {ID: Key(out), Aircraft: "N2", Dep: 750, Held: 750}},
		Moves:   []recovery.Move{{Kind: recovery.MoveDelay, Flight: Key(out), Minutes: 270}}}
	opt := SolveOptions{Costs: recovery.Costs{DelayMinute: 100, Grace: 15, Cancel: 50000}}
	done, _ := p.CarryOut(m, "UA", pl, 300, opt)
	if done.Swapped != 2 || done.Held != 1 || done.Refused != 0 {
		t.Fatalf("the desk did %+v: want 2 legs with another aircraft and 1 flight held", done)
	}
	if a := p.Of(out); a.Cancelled || a.DepDelay != 270 || a.Reserve || a.HeldTo != 750 || p.Aircraft(out) != "N2" {
		t.Fatalf("UA21 after the plan: %+v with %s, want it 270 minutes late with N2 and its own crew", a, p.Aircraft(out))
	}
	if a := p.Of(back); !a.Cancelled {
		t.Errorf("UA22 after the plan: %+v, want it cancelled", a)
	}
	for _, tl := range p.Fleet(m, "UA", 300) {
		if tl.Tail == "N2" && (len(tl.Next) != 3 || tl.Next[1].Number != "0002" || tl.Next[2].Number != "0021") {
			t.Errorf("N2 is still to fly %v: want UA1, UA2 and then UA21", tl.Next)
		}
	}
	pr := p.Problem(m, "UA", 300, opt)
	for _, fl := range pr.Flights {
		if want := map[string]int{Key(out): 750}[fl.ID]; fl.Held != want {
			t.Errorf("%s is held to %d in the problem, want %d", fl.ID, fl.Held, want)
		}
	}
	if day := recovery.Evaluate(pr); day.Count.Cancelled != 1 || day.Cost.Delay != 25500 {
		t.Errorf("the solver's day with no move has %d flights that do not fly and %d for delay: want 1, and 255 x 100 for UA21", day.Count.Cancelled, day.Cost.Delay)
	}
	p.Update(out, func(pf *Flight) { pf.Own = 0 })
	p.Replan(m, "UA", "N2", 300)
	if a := p.Of(out); !a.NoAircraft() {
		t.Errorf("UA21 with no delay of its own: %+v, want no aircraft: its hold is gone", a)
	}
	// A held leg that is the last of its duty changes no order. On a day
	// with each aircraft in place, a plan holds UA22 for 40 minutes. UA21,
	// the leg before it in the duty, has its crew at Chicago and leaves on
	// time with no reserve.
	q := BuildWith(m, testDay, onTime, Options{Calm: true})
	late := &recovery.Plan{Flights: []recovery.FlightPlan{{ID: Key(back), Aircraft: "N2", Dep: 700, Held: 700}}, Moves: []recovery.Move{{Kind: recovery.MoveDelay, Flight: Key(back), Minutes: 40}}}
	if done, _ := q.CarryOut(m, "UA", late, 300, opt); done.Held != 1 {
		t.Fatalf("the desk did %+v: want 1 flight held", done)
	}
	if a, b := q.Of(out), q.Of(back); a.Cancelled || a.DepDelay != 0 || a.Reserve || b.Cancelled || b.DepDelay != 40 || b.HeldTo != 700 {
		t.Errorf("with UA22 held for 40 minutes UA21 is %+v and UA22 %+v: want UA21 on time with its own crew and UA22 40 minutes late", a, b)
	}
}

// The crew of a duty with a held leg is where the duty has it. N1 flies
// X0 from Chicago to Denver at 0800, X1 back at 1100 and X2 from Chicago
// to Boston at 1320, with 1 crew.
//
// A plan holds X0 to 1500 and X1 to 1720. X2 is worked first. Its crew has
// flown no leg and is at Chicago, where X0, the first held leg, begins,
// and not at Denver, where X1 begins. X2 leaves on time with its own crew.
//
// A seat cancels X0, and a plan holds X1 to 1500. The crew stays at
// Chicago with N1, where the cancelled leg left it. X2 is worked before
// X1 and leaves on time with that crew: the crew is not moved to Denver,
// where the held leg begins.
func TestTheCrewOfAHeldLegIsWhereItsDutyHasIt(t *testing.T) {
	legs := func() []world.Flight {
		return []world.Flight{chainLeg("0000", "N1", "ORD", "DEN", 480, 600), chainLeg("0001", "N1", "DEN", "ORD", 660, 780), chainLeg("0002", "N1", "ORD", "BOS", 800, 920)}
	}
	hold := func(f world.Flight, to int) (recovery.FlightPlan, recovery.Move) {
		return recovery.FlightPlan{ID: Key(f), Aircraft: "N1", Dep: to, Held: to}, recovery.Move{Kind: recovery.MoveDelay, Flight: Key(f), Minutes: to - f.DepMin}
	}
	opt := SolveOptions{}
	p, m := chainPlan(nil, legs()...)
	f0, m0 := hold(m.Flights[0], 900)
	f1, m1 := hold(m.Flights[1], 1040)
	if done, _ := p.CarryOut(m, "UA", &recovery.Plan{Flights: []recovery.FlightPlan{f0, f1}, Moves: []recovery.Move{m0, m1}}, 300, opt); done.Held != 2 {
		t.Fatalf("the desk did %+v: want 2 flights held", done)
	}
	if a := p.Of(m.Flights[2]); a.Cancelled || a.DepDelay != 0 || a.Reserve {
		t.Errorf("with X0 and X1 held, X2 is %+v: want it on time with its own crew, which is at Chicago", a)
	}
	p, m = chainPlan(nil, legs()...)
	p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N1", 300)
	f1, m1 = hold(m.Flights[1], 900)
	if done, _ := p.CarryOut(m, "UA", &recovery.Plan{Flights: []recovery.FlightPlan{f1}, Moves: []recovery.Move{m1}}, 300, opt); done.Held != 1 {
		t.Fatalf("the desk did %+v: want 1 flight held", done)
	}
	if a := p.Of(m.Flights[2]); a.Cancelled || a.DepDelay != 0 || a.Reserve {
		t.Errorf("with X0 cancelled and X1 held, X2 is %+v: want it on time with its own crew, which stayed at Chicago", a)
	}
}
