package dayplan

import (
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// The flown block of a leg is the plan's draw, and a leg can land before
// its time.
//
// 1 aircraft flies 3 legs: 07:00 to 09:00, 09:50 to 12:00 and 13:00 to
// 17:00. Its turn is 30 minutes. The first leg flies 7 minutes less than
// its block, the second 12 more and the third 9 less.
//
// The first leg leaves 20 minutes late by its own delay, and the own
// delay says that it lands 14 late. The plan does not read the 14: the
// leg lands 20 - 7 = 13 late, at 09:13, and makes up nothing more. The
// aircraft has had its turn at 09:43, before 09:50: the second leg
// leaves on time and lands 12 late, at 12:12. The aircraft has had its
// turn at 12:42: the third leg leaves on time and lands 9 minutes before
// its time.
//
// With the first leg 60 minutes late at its gate, it lands 53 late, at
// 09:53. The second leg leaves after the turn, at 10:23: 33 late for its
// aircraft, and it lands 45 late, at 12:45. The third leaves at 13:15,
// 15 late, and lands 6 late. A plan without the draw has 40 and 0, and
// each leg after a late one lands as late as it left.
//
// A slot of 25 minutes on the first leg: it leaves 25 late, and lands 25
// - 7 = 18 late. The draw is on the time that the leg leaves.
//
// A wait for the runway of 5 minutes under the reference wait makes up
// nothing of the 13 minutes: the draw has the waits of an ordinary day
// in it. A wait of 5 minutes over the reference wait is 5 minutes more,
// 18. In a plan without the draw the leg lands 14 late, and the short
// wait makes up 5 of them: 9.
//
// A plan that is on time has no draw: each leg flies its block. The plan
// keeps the draw for the day that it builds next and when it is worked
// again.
func TestTheFlownBlockOfALegIsThePlansDraw(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}}
	legs := []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 7 * 60, ArrMin: 9 * 60, BlockMin: 120, Tail: "N1"},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "ORD", DepMin: 9*60 + 50, ArrMin: 12 * 60, BlockMin: 130, Tail: "N1"},
		{Carrier: "UA", Number: "0003", From: "ORD", To: "LAX", DepMin: 13 * 60, ArrMin: 17 * 60, BlockMin: 240, Tail: "N1"},
	}
	m.Flights = legs
	late := 20
	own := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0001" {
			return late, late - 6
		}
		return 0, 0
	}
	flown := func(f world.Flight, _ time.Time) int {
		return map[string]int{"0001": -7, "0002": 12, "0003": -9}[f.Number]
	}
	check := func(name string, p *Plan, want [3][3]int) {
		t.Helper()
		for i, w := range want {
			if pf := p.Of(legs[i]); pf.DepDelay != w[0] || pf.ArrDelay != w[1] || pf.LateAircraft != w[2] || pf.Cancelled {
				t.Errorf("%s, leg %d: leaves %d late and lands %d late, %d for its aircraft (cancelled %v): want %d, %d and %d", name, i+1, pf.DepDelay, pf.ArrDelay, pf.LateAircraft, pf.Cancelled, w[0], w[1], w[2])
			}
		}
	}
	p := BuildWith(m, day, own, Options{Flown: flown})
	check("20 late", p, [3][3]int{{20, 13, 0}, {0, 12, 0}, {0, -9, 0}})
	if one := p.Of(legs[0]); one.BlockOver != -7 || one.Recover != 0 {
		t.Errorf("the first leg flies %d minutes over its block and makes up %d, want -7 and 0", one.BlockOver, one.Recover)
	}
	p.Rebuild(m, own)
	check("worked again", p, [3][3]int{{20, 13, 0}, {0, 12, 0}, {0, -9, 0}})
	check("the next day", p.Next(m, own, day.AddDate(0, 0, 1), nil), [3][3]int{{20, 13, 0}, {0, 12, 0}, {0, -9, 0}})

	pf := p.Flights[Key(legs[0])]
	pf.ATFM = 25
	if dep, arr := p.unqueued(legs[0], pf); dep != 25 || arr != 18 {
		t.Errorf("with a slot of 25 minutes the first leg leaves %d late and lands %d late, want 25 and 18", dep, arr)
	}

	pf.ATFM, pf.Queue = 0, -5
	if _, arr := p.standing(legs[0], pf); arr != 13 {
		t.Errorf("with a wait for the runway 5 minutes under the reference wait the first leg lands %d late, want 13", arr)
	}
	pf.Queue = 5
	if _, arr := p.standing(legs[0], pf); arr != 18 {
		t.Errorf("with a wait for the runway 5 minutes over the reference wait the first leg lands %d late, want 18", arr)
	}
	plain := BuildWith(m, day, own, Options{})
	pq := plain.Flights[Key(legs[0])]
	pq.Queue = -5
	if _, arr := plain.standing(legs[0], pq); arr != 9 {
		t.Errorf("in a plan with no draw a short wait for the runway lands the first leg %d late, want 9", arr)
	}
	pq.Queue = 0
	// The same when the line of the aircraft is worked again with the
	// short wait on its first leg: the leg lands 13 late, and the second
	// leg leaves on time.
	pf.Queue = -5
	p.Replan(m, "UA", "N1", 0)
	if one, two := p.Of(legs[0]), p.Of(legs[1]); one.Queue != -5 || one.ArrDelay != 13 || two.DepDelay != 0 {
		t.Errorf("worked again with a short wait for the runway: the first leg has a wait of %d and lands %d late, and the second leaves %d late: want -5, 13 and 0", one.Queue, one.ArrDelay, two.DepDelay)
	}

	check("no draw", BuildWith(m, day, own, Options{}), [3][3]int{{20, 14, 0}, {0, 0, 0}, {0, 0, 0}})
	check("on time", BuildWith(m, day, own, Options{Flown: flown, OnTime: true}), [3][3]int{{0, 0, 0}, {0, 0, 0}, {0, 0, 0}})

	late = 60
	check("60 late", BuildWith(m, day, own, Options{Flown: flown}), [3][3]int{{60, 53, 0}, {33, 45, 33}, {15, 6, 15}})
	check("60 late, no draw", BuildWith(m, day, own, Options{}), [3][3]int{{60, 54, 0}, {34, 34, 34}, {4, 4, 4}})
}
