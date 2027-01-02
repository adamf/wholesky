package dayplan

import (
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// The desk keeps the way that leaves the fewest flights cancelled, and of
// 2 that leave as many, the one with the fewer steps.
//
// At 0600 UA1 from Chicago is cancelled, N1 stays there, and UA2 from
// Boston has no aircraft: 2 flights are cancelled. N2 of the same type
// lands at Boston at 0700 and is due out at 1500.
//
// A ferry takes N1 to Boston with the crew of UA1, off at 0700 and in at
// 0900, and UA2 leaves on time: 1 flight cancelled. A swap with N2 leaves
// 6 cancelled: UA2 has N2 and no crew, UA3 to UA5 wait for N2 at Chicago,
// and UA22 waits for N1 at Boston. A swap and a ferry leave 1 cancelled,
// with 2 steps. The desk ferries.
func TestTheDeskKeepsTheWayThatCancelsTheFewest(t *testing.T) {
	m := twoLines()
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	p.Replan(m, "UA", "N1", 6*60)
	two := m.Flights[1]
	rec, changed := p.Recover(m, two, 6*60, RecoverOptions{Spares: []string{"N2"}, Block: func(from, to string) int { return 120 }})
	if rec.WasCancelled != 2 || rec.Cancelled != 1 || rec.DelayMin != 0 {
		t.Errorf("before and after: %+v, want 2 cancelled before and 1 after", rec)
	}
	if len(rec.Steps) != 1 || rec.Steps[0] != "ferry N1 ORD-BOS" {
		t.Errorf("the desk's steps are %q, want the ferry alone", rec.Steps)
	}
	if a := p.Of(two); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA2 after the desk's recovery: %+v", a)
	}
	if len(changed) != 1 || changed[0].Number != "0002" {
		t.Errorf("the legs that changed: %v, want UA2", changed)
	}
	if p.Aircraft(two) != "N1" || len(p.Ferries("UA")) != 1 {
		t.Errorf("UA2 is flown by %s with %d ferries in the day, want N1 and 1", p.Aircraft(two), len(p.Ferries("UA")))
	}
	if p.Summary.Cancelled != 1 {
		t.Errorf("the day has %d flights cancelled, want UA1", p.Summary.Cancelled)
	}
}

// Where no ferry can fly, a swap with an aircraft that has no more legs
// does it. UA1 is cancelled at Chicago. UA2 is a flight of 10 hours from
// Boston with a crew of its own, which is at Boston. N2 landed at Boston
// at 0700 and has no more legs. The airport is closed to the ferry, and
// the swap gives UA2 the aircraft N2: it leaves on time.
func TestTheDeskSwapsWhereNoFerryCanFly(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 7 * 60, ArrMin: 9 * 60, Tail: "N1", Equipment: "789"},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "HNL", DepMin: 10 * 60, ArrMin: 20 * 60, Tail: "N1", Equipment: "789"},
		{Carrier: "UA", Number: "0021", From: "ORD", To: "BOS", DepMin: 5 * 60, ArrMin: 7 * 60, Tail: "N2", Equipment: "789"},
	}}
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	if a := p.Of(m.Flights[1]); a.Duty != 2 {
		t.Fatalf("the flight of 10 hours is a duty of its own: %+v", a)
	}
	p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	p.Replan(m, "UA", "N1", 6*60)
	two := m.Flights[1]
	if a := p.Of(two); !a.NoAircraft() {
		t.Fatalf("UA2 after UA1 was cancelled: %+v", a)
	}
	closed := func(from, to string) int { return 0 }
	rec, _ := p.Recover(m, two, 7*60+30, RecoverOptions{Spares: []string{"N2"}, Block: closed})
	if len(rec.Steps) != 1 || rec.Steps[0] != "swap N1 with N2" || rec.Cancelled != 1 {
		t.Errorf("the desk's recovery: %+v, want the swap alone and UA1 cancelled", rec)
	}
	if a := p.Of(two); a.Cancelled || a.DepDelay != 0 || p.Aircraft(two) != "N2" {
		t.Errorf("UA2 after the swap: %+v with %s", a, p.Aircraft(two))
	}
	// With no spare and no ferry the desk does nothing, and the day is as
	// it was.
	q := BuildWith(m, testDay, onTime, Options{Calm: true})
	q.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	q.Replan(m, "UA", "N1", 6*60)
	was := q.Of(two)
	rec, changed := q.Recover(m, two, 7*60+30, RecoverOptions{Block: closed})
	if len(rec.Steps) != 0 || rec.Cancelled != rec.WasCancelled || len(changed) != 0 || q.Of(two) != was {
		t.Errorf("with nothing to try the desk did %+v and changed %v", rec, changed)
	}
	if !strings.HasPrefix(q.Of(two).Reason, "no aircraft") {
		t.Errorf("UA2 is still without an aircraft: %+v", q.Of(two))
	}
}

// A leg that a swap gives an aircraft can still have no crew, and the
// desk positions one. UA1 is cancelled at Chicago, the hub, and its crew
// is there. No ferry can fly. N2 is at Boston with no more legs. The swap
// gives UA2 and UA3 the aircraft N2, and UA2 has no crew at Boston: a swap
// alone leaves UA1, UA2 and UA3 cancelled, 1 more than before. A reserve
// crew from Chicago rides UA30, which lands at Boston at 0920. UA2 leaves
// on time at 0950 with that crew, and UA3 after it: only UA1 is cancelled.
func TestTheDeskPositionsACrewForALegThatASwapGaveAnAircraft(t *testing.T) {
	m := lineOfFive()
	m.Flights = append(m.Flights[:3],
		world.Flight{Carrier: "UA", Number: "0021", From: "ORD", To: "BOS", DepMin: 5 * 60, ArrMin: 7 * 60, Tail: "N2", Equipment: "738"},
		world.Flight{Carrier: "UA", Number: "0030", From: "ORD", To: "BOS", DepMin: 7*60 + 30, ArrMin: 9*60 + 20, Tail: "N3", Equipment: "738"})
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	p.Replan(m, "UA", "N1", 6*60)
	two, ride := m.Flights[1], m.Flights[4]
	rides := func(station string) []Ride {
		if station == "BOS" {
			return []Ride{{Base: "ORD", On: ride}}
		}
		return nil
	}
	rec, _ := p.Recover(m, two, 6*60, RecoverOptions{Spares: []string{"N2"}, Block: func(string, string) int { return 0 }, Rides: rides})
	if strings.Join(rec.Steps, "; ") != "swap N1 with N2; position a crew from ORD for UA2" || rec.WasCancelled != 2 || rec.Cancelled != 1 {
		t.Errorf("the desk's recovery: %+v", rec)
	}
	if a := p.Of(two); a.Cancelled || !a.Reserve || a.DepDelay != 0 {
		t.Errorf("UA2 with the positioned crew: %+v", a)
	}
	if a := p.Of(m.Flights[2]); a.Cancelled || a.DepDelay != 0 || p.Aircraft(m.Flights[2]) != "N2" {
		t.Errorf("UA3 after it: %+v with %s", a, p.Aircraft(m.Flights[2]))
	}
}

// longFromBoston is 2 aircraft of 1 type. N1 flies UA1 ORD-BOS at 0700 and
// UA2 BOS-HNL at 1000, a flight of 10 hours with a crew of its own at
// Boston. N2 flew UA21 to Boston at 0500, and flies UA22 BOS-JFK at 1100
// when the world has that leg.
func longFromBoston(withUA22 bool) *world.Manifest {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 7 * 60, ArrMin: 9 * 60, Tail: "N1", Equipment: "789"},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "HNL", DepMin: 10 * 60, ArrMin: 20 * 60, Tail: "N1", Equipment: "789"},
		{Carrier: "UA", Number: "0021", From: "ORD", To: "BOS", DepMin: 5 * 60, ArrMin: 7 * 60, Tail: "N2", Equipment: "789"},
	}}
	if withUA22 {
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0022", From: "BOS", To: "JFK", DepMin: 11 * 60, ArrMin: 12 * 60, Tail: "N2", Equipment: "789"})
	}
	return m
}

// The desk weighs the passengers. UA1 is cancelled at Chicago, and UA2
// from Boston has no aircraft. No ferry can fly. N2 is at Boston, and its
// next leg is UA22 at 1100. A swap gives UA2 the aircraft N2 and leaves
// UA22 with N1, which is at Chicago: 2 flights are cancelled with the
// swap, as with no swap.
//
// UA1 has 100 passengers, UA2 250 and UA22 40. With no swap 350
// passengers are on cancelled flights, and with it 140: the desk swaps.
// With 40 on UA2 and 250 on UA22 the swap would leave 350 where 140 are,
// and the desk does nothing. A desk that is not told the passengers
// counts 2 flights each way, and does nothing.
func TestTheDeskWeighsThePassengers(t *testing.T) {
	m := longFromBoston(true)
	two, last := m.Flights[1], m.Flights[3]
	closed := func(from, to string) int { return 0 }
	build := func() *Plan {
		p := BuildWith(m, testDay, onTime, Options{Calm: true})
		p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
		p.Replan(m, "UA", "N1", 6*60)
		return p
	}
	booked := func(onTwo, onLast int) func(world.Flight) int {
		return func(f world.Flight) int {
			return map[string]int{"0001": 100, "0002": onTwo, "0021": 80, "0022": onLast}[f.Number]
		}
	}
	p := build()
	rec, _ := p.Recover(m, two, 7*60+30, RecoverOptions{Spares: []string{"N2"}, Block: closed, Passengers: booked(250, 40)})
	if len(rec.Steps) != 1 || rec.Steps[0] != "swap N1 with N2" || rec.WasCancelled != 2 || rec.Cancelled != 2 || rec.WasLeft != 350 || rec.Left != 140 {
		t.Fatalf("the desk's recovery with 250 passengers on UA2: %+v", rec)
	}
	if a := p.Of(two); a.Cancelled || p.Aircraft(two) != "N2" {
		t.Errorf("UA2 after the swap: %+v with %s", a, p.Aircraft(two))
	}
	if a := p.Of(last); a.Reason != "no aircraft: N1 is at ORD" {
		t.Errorf("UA22 after the swap: %+v", a)
	}
	p = build()
	if rec, _ := p.Recover(m, two, 7*60+30, RecoverOptions{Spares: []string{"N2"}, Block: closed, Passengers: booked(40, 250)}); len(rec.Steps) != 0 || rec.WasLeft != 140 || rec.Left != 140 {
		t.Errorf("the desk's recovery with 40 passengers on UA2: %+v", rec)
	}
	p = build()
	if rec, _ := p.Recover(m, two, 7*60+30, RecoverOptions{Spares: []string{"N2"}, Block: closed}); len(rec.Steps) != 0 || rec.WasLeft != 2 {
		t.Errorf("the desk's recovery with no count of passengers: %+v", rec)
	}
}

// Of 2 ways that leave the same day, the desk keeps the one with the
// fewer minutes of ferry flight. N2 is at Boston with no more legs. A
// ferry of N1 to Boston, 2 hours, gives UA2 its aircraft on time. So does
// a swap with N2, with no flight at all: the desk swaps.
func TestTheDeskFliesNoFerryThatASwapSaves(t *testing.T) {
	m := longFromBoston(false)
	two := m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	p.Replan(m, "UA", "N1", 6*60)
	rec, _ := p.Recover(m, two, 6*60, RecoverOptions{Spares: []string{"N2"}, Block: func(from, to string) int { return 120 }})
	if len(rec.Steps) != 1 || rec.Steps[0] != "swap N1 with N2" || rec.Cancelled != 1 || len(p.Ferries("UA")) != 0 {
		t.Errorf("the desk's recovery: %+v with %d ferries, want the swap alone", rec, len(p.Ferries("UA")))
	}
	if a := p.Of(two); a.Cancelled || a.DepDelay != 0 || p.Aircraft(two) != "N2" {
		t.Errorf("UA2 after the swap: %+v with %s", a, p.Aircraft(two))
	}
}

// The desk counts passengers before it counts flights. N1 has a third
// leg, UA3 from Honolulu at 2130, with a crew of its own. UA1 is
// cancelled at Chicago, and UA2 and UA3 have no aircraft: 3 flights with
// 100, 20 and 20 passengers. No ferry can fly.
//
// N2 is at Boston with UA22 to fly, which has 250 passengers. A swap with
// N2 flies UA2 and UA3 and leaves UA22: 2 flights cancelled where 3 were,
// and 350 passengers where 140 were. The desk does not swap.
//
// N3 is at Boston too, with UA32 and UA33 to fly, 5 passengers each. A
// swap with N3 leaves 3 flights cancelled and 110 passengers. With UA22 at
// 30 passengers a swap with N2 leaves 2 flights and 130 passengers. Both
// are better than the day as it is, and the desk takes the swap with N3:
// fewer passengers, and 1 flight more.
func TestTheDeskCountsPassengersBeforeFlights(t *testing.T) {
	m := longFromBoston(true)
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "789"}
	}
	m.Flights = append(m.Flights,
		leg("0003", "HNL", "SFO", 21*60+30, 26*60, "N1"),
		leg("0031", "ORD", "BOS", 4*60, 6*60, "N3"),
		leg("0032", "BOS", "JFK", 12*60, 13*60, "N3"),
		leg("0033", "JFK", "BOS", 14*60, 15*60, "N3"))
	two := m.Flights[1]
	closed := func(from, to string) int { return 0 }
	build := func() *Plan {
		p := BuildWith(m, testDay, onTime, Options{Calm: true})
		p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
		p.Replan(m, "UA", "N1", 6*60)
		return p
	}
	booked := func(on22 int) func(world.Flight) int {
		return func(f world.Flight) int {
			return map[string]int{"0001": 100, "0002": 20, "0003": 20, "0021": 80, "0022": on22, "0031": 60, "0032": 5, "0033": 5}[f.Number]
		}
	}
	p := build()
	rec, _ := p.Recover(m, two, 7*60+30, RecoverOptions{Spares: []string{"N2"}, Block: closed, Passengers: booked(250)})
	if len(rec.Steps) != 0 || rec.WasCancelled != 3 || rec.WasLeft != 140 || rec.Left != 140 {
		t.Errorf("a swap that cancels fewer flights and leaves more passengers: %+v", rec)
	}
	p = build()
	rec, _ = p.Recover(m, two, 7*60+30, RecoverOptions{Spares: []string{"N2", "N3"}, Block: closed, Passengers: booked(30)})
	if len(rec.Steps) != 1 || rec.Steps[0] != "swap N1 with N3" || rec.Cancelled != 3 || rec.Left != 110 {
		t.Errorf("of 2 swaps the desk took %+v, want the swap with N3: 3 flights and 110 passengers", rec)
	}
}

// The desk counts what a way does to a leg of another line. 2 crews that
// change aircraft with each other join their 2 lines, and a way that gets
// one line back can take the crew from a leg of the other.
//
//	N894UA: UA1257 RDU-IAD in at 1154, UA1734 IAD-PIT at 1335
//	N16701: UA1787 ATL-IAD in at 1245, UA1257 IAD-BDL at 1315, UA1786 BDL-IAD at 1534
//	N17265: UA1999 ORD-IAD in at 0800, and no more legs
//
// The crew of N894UA was to take the leg to Hartford on N16701, and the
// crew of N16701 was to take UA1734 on N894UA. A seat cancels UA1257 from
// Raleigh. N894UA stays there, UA1734 has no aircraft, and the crew of
// N16701 keeps N16701: 2 flights are cancelled.
//
// A swap gives UA1734 the aircraft N17265, which is at Dulles. UA1734
// then flies and needs its crew, the crew of N16701. The leg to Hartford
// has no crew, Dulles has no reserve, and the leg from Hartford has no
// aircraft: 3 flights are cancelled where 2 were. The desk does not swap.
// Until 24 December 2026 it counted the lines of N894UA and N17265 alone,
// saw 1 flight cancelled where 2 were, and swapped.
//
// Then N894UA has 3 more legs, and all 4 have no aircraft: 5 flights are
// cancelled. The swap gets 4 back and leaves the 2 Hartford legs: 3 are
// cancelled where 5 were, and the desk swaps. Its count has the legs of
// N16701.
//
// Last, N894UA has 1 more leg, and a seat has cancelled the leg from
// Hartford too: 4 flights are cancelled, 3 of N894UA and that one. The
// swap gets 2 back and takes the crew from the leg to Hartford: 3 are
// cancelled where 4 were, and the desk swaps. The leg that the seat
// cancelled is in the count before and in the count after. A count that
// had it only after would have 3 where 3 were, and no swap.
func TestTheDeskCountsALegOfAnotherLineThatLosesItsCrew(t *testing.T) {
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "738"}
	}
	flights := []world.Flight{
		leg("1257", "RDU", "IAD", 10*60+54, 11*60+54, "N894UA"),
		leg("1734", "IAD", "PIT", 13*60+35, 14*60+35, "N894UA"),
		leg("1787", "ATL", "IAD", 11*60, 12*60+45, "N16701"),
		leg("1257", "IAD", "BDL", 13*60+15, 14*60+30, "N16701"),
		leg("1786", "BDL", "IAD", 15*60+34, 16*60+50, "N16701"),
		leg("1999", "ORD", "IAD", 6*60, 8*60, "N17265"),
	}
	more := []world.Flight{
		leg("1497", "PIT", "IAD", 15*60+35, 16*60+35, "N894UA"),
		leg("0773", "IAD", "CMH", 17*60+40, 18*60+50, "N894UA"),
		leg("1695", "CMH", "IAD", 20*60+5, 21*60+10, "N894UA"),
	}
	build := func(fs []world.Flight) (*world.Manifest, *Plan) {
		m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: fs}
		p := crewPlan(m, onTime)
		if from, ok := p.CrewChange(m, m.Flights[3]); !ok || from.From != "RDU" {
			t.Fatalf("the crew of the leg to Hartford comes off UA1257 from Raleigh: %v %+v", ok, from)
		}
		p.Update(m.Flights[0], cancelByOperations)
		p.Replan(m, "UA", "N894UA", 9*60)
		if a := p.Of(m.Flights[3]); a.Kept != KeptAbsent || a.Cancelled {
			t.Fatalf("the leg to Hartford leaves with the crew that came in on N16701: %+v", a)
		}
		return m, p
	}
	spare := RecoverOptions{Spares: []string{"N17265"}}

	m, p := build(flights)
	rec, changed := p.Recover(m, m.Flights[1], 9*60, spare)
	if len(rec.Steps) != 0 || len(changed) != 0 {
		t.Errorf("the desk's steps are %q and %d legs changed, want no step: the swap leaves 3 flights cancelled where 2 were", rec.Steps, len(changed))
	}
	if rec.WasCancelled != 2 || rec.Cancelled != 2 {
		t.Errorf("before and after: %+v, want 2 cancelled and 2", rec)
	}
	if a := p.Of(m.Flights[3]); a.Kept != KeptAbsent || a.Cancelled || a.DepDelay != 0 {
		t.Errorf("the leg to Hartford still leaves on time with the crew of N16701: %+v", a)
	}
	if a := p.Of(m.Flights[4]); a.Cancelled {
		t.Errorf("the leg from Hartford still flies: %+v", a)
	}
	if p.Aircraft(m.Flights[1]) != "N894UA" || !p.Of(m.Flights[1]).NoAircraft() {
		t.Errorf("UA1734 is still of N894UA and has no aircraft: %s %+v", p.Aircraft(m.Flights[1]), p.Of(m.Flights[1]))
	}

	m, p = build(append(append([]world.Flight(nil), flights...), more...))
	rec, changed = p.Recover(m, m.Flights[1], 9*60, spare)
	if len(rec.Steps) != 1 || rec.Steps[0] != "swap N894UA with N17265" {
		t.Errorf("the desk's steps are %q, want the swap: it leaves 3 flights cancelled where 5 were", rec.Steps)
	}
	if rec.WasCancelled != 5 || rec.Cancelled != 3 || rec.WasLeft != 5 || rec.Left != 3 {
		t.Errorf("before and after: %+v, want 5 cancelled and 3, the 2 Hartford legs with them", rec)
	}
	got := map[string]bool{}
	for _, g := range changed {
		got[g.Number+g.From] = true
	}
	for _, want := range []string{"1734IAD", "1497PIT", "0773IAD", "1695CMH", "1257IAD", "1786BDL"} {
		if !got[want] {
			t.Errorf("the legs that changed are %v, want UA%s with them", changed, want)
		}
	}
	if a := p.Of(m.Flights[3]); !a.Cancelled || a.Reason != "crew: the crew is at RDU" {
		t.Errorf("the leg to Hartford has no crew after the swap: %+v", a)
	}
	for _, i := range []int{1, 6, 7, 8} {
		if a := p.Of(m.Flights[i]); a.Cancelled || a.DepDelay != 0 || p.Aircraft(m.Flights[i]) != "N17265" {
			t.Errorf("UA%s leaves on time with N17265 after the swap: %s %+v", m.Flights[i].Number, p.Aircraft(m.Flights[i]), a)
		}
	}

	m, p = build(append(append([]world.Flight(nil), flights...), more[0]))
	p.Update(m.Flights[4], cancelByOperations)
	p.Replan(m, "UA", "N16701", 9*60)
	rec, _ = p.Recover(m, m.Flights[1], 9*60, spare)
	if len(rec.Steps) != 1 || rec.Steps[0] != "swap N894UA with N17265" {
		t.Errorf("the desk's steps are %q, want the swap: it leaves 3 flights cancelled where 4 were", rec.Steps)
	}
	if rec.WasCancelled != 4 || rec.Cancelled != 3 {
		t.Errorf("before and after: %+v, want 4 cancelled and 3, the leg from Hartford in both", rec)
	}
}

// The desk tries the first 3 flights that fly as the ride of a ferry's
// pilots, and a flight that is cancelled is not 1 of the 3. N1 stood the
// night at Boston, which is no crew base, and UA1 from Chicago at 0700 has
// no aircraft. 4 flights go from Chicago to Boston: UA31 is in at 0700,
// UA32 at 0730, UA33 at 0800 and UA34 at 0900.
//
// Operations have cancelled UA31, UA32 and UA33. The pilots ride UA34: the
// ferry leaves Boston at 0930 and is at Chicago at 1130. Until 1 January
// 2027 the world gave the desk the first 3 flights of the schedule, and
// the desk found no ride.
//
// The desk tries 3 rides and no more. UA35 leaves Chicago at 2150 and is
// at Boston at 2350: a ferry whose pilots ride it leaves at 0020 of the
// next day, and the plan is of 1 day. A list that has UA35 3 times and
// then UA34 gives no ferry: UA34 is the 4th, and the desk does not try it.
// The recovery says why the last ferry that it tried does not fly.
func TestTheDeskTriesTheFirst3RidesThatFly(t *testing.T) {
	flight := func(n, tail, from, to string, dep, arr int) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "738"}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		flight("0001", "N1", "ORD", "BOS", 7*60, 9*60),
		flight("0002", "N1", "BOS", "ORD", 10*60, 12*60),
		flight("0031", "N31", "ORD", "BOS", 5*60, 7*60),
		flight("0032", "N32", "ORD", "BOS", 5*60+30, 7*60+30),
		flight("0033", "N33", "ORD", "BOS", 6*60, 8*60),
		flight("0034", "N34", "ORD", "BOS", 7*60, 9*60),
		flight("0035", "N35", "ORD", "BOS", 21*60+50, 23*60+50),
	}}
	one := m.Flights[0]
	build := func(cancel ...int) *Plan {
		p := BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "BOS"}})
		for _, i := range cancel {
			p.Update(m.Flights[i], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
		}
		return p
	}
	rides := func(order ...int) func(string) []Ride {
		return func(station string) []Ride {
			var out []Ride
			for _, i := range order {
				out = append(out, Ride{Base: "ORD", On: m.Flights[i]})
			}
			return out
		}
	}
	block := func(string, string) int { return 120 }
	p := build(2, 3, 4)
	rec, _ := p.Recover(m, one, 0, RecoverOptions{Block: block, Rides: rides(2, 3, 4, 5)})
	fes := p.Ferries("UA")
	if strings.Join(rec.Steps, "; ") != "ferry N1 BOS-ORD with a crew from ORD" || len(fes) != 1 || fes[0].Ride == nil || fes[0].Ride.Number != "0034" || fes[0].Out != 9*60+30 || fes[0].In != 11*60+30 || rec.NoFerry != "" {
		t.Errorf("with UA31, UA32 and UA33 cancelled: %+v, and the ferries %+v\nwant a ferry whose pilots ride UA34: off 0930, in 1130", rec, fes)
	}
	// UA35 3 times, and then UA34: the desk tries 3.
	p = build()
	rec, _ = p.Recover(m, one, 0, RecoverOptions{Block: block, Rides: rides(6, 6, 6, 5)})
	if want := "The ferry of N1 from BOS to ORD does not fly: it cannot leave before midnight"; len(rec.Steps) != 0 || len(p.Ferries("UA")) != 0 || rec.NoFerry != want {
		t.Errorf("with 3 rides that land at 2350 before UA34 in the list: %+v, and the ferries %+v\nwant no step, and: %s", rec, p.Ferries("UA"), want)
	}
}
