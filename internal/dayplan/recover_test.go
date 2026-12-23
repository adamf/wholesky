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
