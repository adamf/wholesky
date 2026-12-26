package dayplan

import (
	"reflect"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// A departure of a carrier with the tower's rule is de-iced at once, and
// the departures that are held take their pads when their holds end.
//
// The day is that of the hold, and ZZ7 is ready at 1002. Its carrier has
// the tower's rule. The schedule has it wait 16 minutes for the runway.
//
//	1002  ZZ7 waits 10 minutes for a pad behind UA1 and UA2, and is off it
//	      at 1027. It asks for 1038, and the runway is free at 1126: 48
//	      minutes. It waits 45 and goes back to the pads at 1112.
//	1112  It is off the pad at 1127 and asks for 1138. UA3 and UA4 have
//	      1126 and 1156, and the runway is free at 1226: 48 minutes again.
//	      Back at 1212.
//	1212  It is off the pad for the third time at 1227 and asks for 1238.
//	      UA5 and UA6 have 1226 and 1256. It takes off at 1326, after a
//	      wait of 48 minutes.
//
// ZZ7 is de-iced 3 times in 145 minutes. The 6 flights of United are as in
// the test of the hold: each is de-iced 1 time.
//
// At 1001 the 6 were ready and ZZ7 was not. UA3 took its pad at 1021, when
// its hold ended, and ZZ7 still waits 10 minutes for its pad: the airports
// worked again at 1001 change no flight.
func TestAHeldDepartureTakesItsPadWhenItsHoldEnds(t *testing.T) {
	m := iceWorld(600, 600, 600, 600, 600, 600, 602)
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "ZZ", Hub: "RWY"})
	m.Flights[6].Carrier = "ZZ"
	p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.1), DeIceHold: map[string]bool{"UA": true}})
	got := fates(p, m)
	for n, w := range map[string][6]int{
		"1": {15, 1, 0, 0, 15, 15}, "2": {21, 1, 0, 21, 21, 42}, "3": {36, 1, 21, 33, 36, 69},
		"4": {66, 1, 51, 30, 66, 96}, "5": {96, 1, 81, 27, 96, 123}, "6": {126, 1, 111, 24, 126, 150},
		"7": {145, 3, 0, 32, 145, 177},
	} {
		if a := got[n]; a.DeIce != w[0] || a.DeIced != w[1] || a.DeIceHold != w[2] || a.Queue != w[3] || a.DepDelay != w[4] || a.ArrDelay != w[5] || a.Hold != 0 {
			t.Errorf("flight %s: de-icing %d minutes %d times, held %d, queue %d, delay %d out and %d in: %+v", n, w[0], w[1], w[2], w[3], w[4], w[5], a)
		}
	}
	unchanged(t, p, m, -1)
	unchanged(t, p, m, 601)
	unchanged(t, p, m, 610)
}

// A de-icing costs $10 for each gallon of diluted fluid: 250 gallons for
// an aircraft of fewer than 100 seats, 500 for one of fewer than 250, and
// 1,000 for a larger one.
func TestTheSizeOfAnAircraftGivesTheCostOfItsDeIcing(t *testing.T) {
	for seats, want := range map[int][2]int64{0: {250, 250000}, 70: {250, 250000}, 99: {250, 250000}, 100: {500, 500000}, 180: {500, 500000},
		249: {500, 500000}, 250: {1000, 1000000}, 360: {1000, 1000000}} {
		if g, c := DeIceGallons(seats), DeIceCost(seats); int64(g) != want[0] || c != want[1] {
			t.Errorf("an aircraft of %d seats: %d gallons and %d cents, want %d and %d", seats, g, c, want[0], want[1])
		}
	}
}

// A carrier can hold its departures at the gate before a de-icing, so that
// each takes off inside its holdover time.
//
// The day is that of the aircraft that is de-iced again: 6 flights of 180
// seats are ready at 1000, and the snow leaves the runway 1 take-off each
// 30 minutes. A de-icing is 15 minutes, RWY is 11 minutes from the gate to
// the runway as a mean and 6 with no wait, and the pads take 1 aircraft
// each 6 minutes. A departure takes off inside its holdover time when it
// waits no more than 39 minutes for the runway.
//
// With the tower's rule the 6 are de-iced 10 times. United now holds:
//
//	1000  UA1 would have a pad at once and ask for the runway for 1026.
//	      Its planned time is 1026, and it goes to the pads.
//	1000  UA2 would wait 6 minutes for a pad and ask for 1032. Its planned
//	      time is 1056, behind UA1: a wait of 24. It goes to the pads.
//	1000  UA3 would wait 12 minutes for a pad and ask for 1038. Its planned
//	      time is 1126: a wait of 48. It is held, to the minute at which a
//	      de-icing ends 45 minutes before 1126 less the 6 of the taxi:
//	      1126 less 11, less 39, less 15, which is 1021.
//	1000  UA4, UA5 and UA6 have the planned times 1156, 1226 and 1256, and
//	      are held to 1051, 1121 and 1151.
//	1021  UA3 has a pad at once, is off it at 1036, asks for 1047 and
//	      waits 39 minutes for 1126.
//	1051  UA4 is off the pad at 1106 and waits 39 minutes for 1156.
//	1121  UA5 is off the pad at 1136 and takes off at 1226.
//	1151  UA6 is off the pad at 1206 and takes off at 1256.
//
// Each is de-iced 1 time: 6 de-icings. Each takes off at the minute that
// the tower's rule gives the 6, in another order, and the 6 land 495
// minutes late in all under both rules. The schedule has the 6 wait 0, 3,
// 6, 9, 12 and 15 minutes for the runway.
func TestACarrierHoldsItsDeparturesAtTheGateBeforeADeIcing(t *testing.T) {
	m := iceWorld(600, 600, 600, 600, 600, 600)
	p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.1), DeIceHold: map[string]bool{"UA": true}})
	if !p.DeIceHold("UA") || p.DeIceHold("ZZ") {
		t.Errorf("United holds, and ZZ does not: %v, %v", p.DeIceHold("UA"), p.DeIceHold("ZZ"))
	}
	held := map[string][6]int{
		"1": {15, 1, 0, 0, 15, 15}, "2": {21, 1, 0, 21, 21, 42}, "3": {36, 1, 21, 33, 36, 69},
		"4": {66, 1, 51, 30, 66, 96}, "5": {96, 1, 81, 27, 96, 123}, "6": {126, 1, 111, 24, 126, 150},
	}
	check := func(p *Plan, want map[string][6]int, rule string) {
		t.Helper()
		got := fates(p, m)
		for n, w := range want {
			if a := got[n]; a.DeIce != w[0] || a.DeIced != w[1] || a.DeIceHold != w[2] || a.Queue != w[3] || a.DepDelay != w[4] || a.ArrDelay != w[5] || a.Hold != 0 {
				t.Errorf("%s, UA%s: de-icing %d minutes %d times, held %d, queue %d, delay %d out and %d in: %+v", rule, n, w[0], w[1], w[2], w[3], w[4], w[5], a)
			}
		}
	}
	check(p, held, "with the hold")
	if _, _, sum := p.Picture(); sum.DeIced != 6 || sum.DeIceMin != 360 || sum.Queued != 5 || sum.QueueMin != 135 {
		t.Errorf("6 flights are de-iced in 360 minutes, and 5 wait 135 minutes for the runway: %+v", sum)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)
	// At 1030 each of the 6 was ready, and keeps the de-icing that it has.
	unchanged(t, p, m, 630)

	// A plan that is saved and put back has the policy and the holds.
	st := p.Snapshot(m)
	if !reflect.DeepEqual(st.DeIceHold, []string{"UA"}) {
		t.Errorf("the state has the policy of %v, want UA", st.DeIceHold)
	}
	fresh := BuildWith(m, testDay, calm, Options{Calm: true})
	if fresh.DeIceHold("UA") {
		t.Fatalf("a new plan has no policy")
	}
	if err := fresh.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	if changed := fresh.Surface(m, 0); len(changed) != 0 || !fresh.DeIceHold("UA") {
		t.Errorf("the plan put back has the policy, and its airports change nothing: %v", changed)
	}
	check(fresh, held, "after the restart")

	// The tower's rule again, and then the hold again: each is the day of
	// that rule.
	tower := map[string][6]int{
		"1": {15, 1, 0, 0, 15, 15}, "2": {21, 1, 0, 21, 21, 42}, "3": {87, 2, 0, 12, 87, 99},
		"4": {153, 3, 0, 3, 153, 156}, "5": {39, 1, 0, 24, 39, 63}, "6": {105, 2, 0, 15, 105, 120},
	}
	p.SetDeIceHold("UA", false)
	if changed := p.Surface(m, -1); len(changed) != 4 || p.DeIceHold("UA") {
		t.Errorf("with the tower's rule again 4 flights change: %v", changed)
	}
	check(p, tower, "with the tower's rule")
	p.SetDeIceHold("UA", true)
	p.Surface(m, -1)
	check(p, held, "with the hold again")
	// A policy that is set to what it is changes no flight.
	p.SetDeIceHold("UA", true)
	if changed := p.Surface(m, -1); len(changed) != 0 {
		t.Errorf("the same policy changed %v", changed)
	}
	if off := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.1), DeIceHold: map[string]bool{"UA": false}}); off.DeIceHold("UA") {
		t.Errorf("a carrier that the options say does not hold has the policy")
	}
	// With no airports the policy holds no departure, and none is de-iced.
	bare := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.1), DeIceHold: map[string]bool{"UA": true}, NoAirports: true})
	bare.Surface(m, -1)
	for n, a := range fates(bare, m) {
		if a.DeIce != 0 || a.DeIced != 0 || a.DeIceHold != 0 || a.DepDelay != 0 {
			t.Errorf("with no airports UA%s is held or de-iced: %+v", n, a)
		}
	}
	// A new day of the plan has the policy.
	p.Rebuild(m, calm)
	if !p.DeIceHold("UA") {
		t.Errorf("the new day has no policy")
	}
	// The policy of another carrier holds no departure of United.
	other := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.1), DeIceHold: map[string]bool{"ZZ": true}})
	check(other, tower, "with the policy of ZZ")
}

// When the snow ends while a departure is held, the departure leaves with
// no de-icing.
//
// The 6 flights are ready at 1000. Snow falls from 1000 to 1040 and leaves
// the runway its rate, and a second system that says no kind leaves the
// runway 1 take-off each 30 minutes to 1500. United holds. UA1 and UA2 go
// to the pads at 1000, and UA3 at 1021, as in the test before. UA4, UA5
// and UA6 are held to 1051, 1121 and 1151, when no snow falls: each asks
// for the runway 11 minutes later with no de-icing. The runway is free at
// 1156, 1226 and 1256, and each waits 54 minutes.
func TestADepartureThatIsHeldLeavesWithNoDeIcingWhenTheSnowEnds(t *testing.T) {
	m := iceWorld(600, 600, 600, 600, 600, 600)
	cells := append(snow(600, 640, 1), Cell{Name: "RWYB", Start: 600, End: 900, Factor: 0.1, Airports: []string{"RWY"}})
	p := BuildWith(m, testDay, calm, Options{Weather: cells, DeIceHold: map[string]bool{"UA": true}})
	got := fates(p, m)
	for n, w := range map[string][6]int{
		"1": {15, 1, 0, 0, 15, 15}, "2": {21, 1, 0, 21, 21, 42}, "3": {36, 1, 21, 33, 36, 69},
		"4": {51, 0, 51, 45, 51, 96}, "5": {81, 0, 81, 42, 81, 123}, "6": {111, 0, 111, 39, 111, 150},
	} {
		if a := got[n]; a.DeIce != w[0] || a.DeIced != w[1] || a.DeIceHold != w[2] || a.Queue != w[3] || a.DepDelay != w[4] || a.ArrDelay != w[5] || a.Hold != 0 {
			t.Errorf("UA%s: de-icing %d minutes %d times, held %d, queue %d, delay %d out and %d in: %+v", n, w[0], w[1], w[2], w[3], w[4], w[5], a)
		}
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)
	// At 1100 UA4 was ready and held, with no de-icing: it keeps its
	// minutes, and takes no pad.
	unchanged(t, p, m, 660)
	// At 1100 a seat cancels UA5. UA6 was ready and is held to 1151: it
	// keeps its hold of 111 minutes. UA4 has 1156, and UA6 takes off at
	// 1226 in place of 1256, after 24 minutes.
	p.Update(m.Flights[4], cancelByOperations)
	p.Replan(m, "UA", "N5", 660)
	p.Surface(m, 660)
	if a := fates(p, m)["6"]; a.DeIce != 111 || a.DeIced != 0 || a.DeIceHold != 111 || a.Queue != 9 || a.DepDelay != 111 || a.ArrDelay != 120 {
		t.Errorf("UA6 keeps its hold and waits 24 minutes for the runway: %+v", a)
	}
}
