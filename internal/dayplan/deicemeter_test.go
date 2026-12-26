package dayplan

import (
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// iceFates fails a test when a flight is not as given: its minutes of
// de-icing, the times that it is de-iced, the minutes of its carrier's
// hold, its wait for the runway beyond its schedule's, and its delay out
// and in.
func iceFates(t *testing.T, p *Plan, m *world.Manifest, want map[string][6]int) {
	t.Helper()
	got := fates(p, m)
	for n, w := range want {
		if a := got[n]; a.DeIce != w[0] || a.DeIced != w[1] || a.DeIceHold != w[2] || a.Queue != w[3] || a.DepDelay != w[4] || a.ArrDelay != w[5] || a.Hold != 0 {
			t.Errorf("flight %s: de-icing %d minutes %d times, held %d, queue %d, delay %d out and %d in: %+v", n, w[0], w[1], w[2], w[3], w[4], w[5], a)
		}
	}
}

// A departure is held when it would take off 46 minutes after its
// de-icing, and is not held when it would take off 45 minutes after it.
//
// UA1 and UA2 are ready at 1000, and the snow leaves the runway 1 take-off
// each 30 minutes: they take off at 1026 and 1056, and the planned time of
// a third departure is 1126. The schedule has the 3 wait 0, 3 and 0
// minutes for the runway, a mean of 1: RWY is 10 minutes from the gate to
// the runway with no wait. A departure takes off inside its holdover time
// when it waits no more than 35 minutes for the runway.
//
// UA3 is ready at 1025. It would be off the pad at 1040 and ask for the
// runway for 1051: a wait of 35 minutes. It goes to the pads. Ready at
// 1026, it would wait 34. Ready at 1024, it would ask for 1050 and wait
// 36: it is held to 1126 less 11, less 35, less 15, which is 1025, for 1
// minute. It is then off the pad at 1040, as when it is ready at 1025.
func TestADepartureIsHeldFromAWaitOf46Minutes(t *testing.T) {
	for ready, want := range map[int][6]int{624: {16, 1, 1, 35, 16, 51}, 625: {15, 1, 0, 35, 15, 50}, 626: {15, 1, 0, 34, 15, 49}} {
		m := iceWorld(600, 600, ready)
		p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.1), DeIceHold: map[string]bool{"UA": true}})
		iceFates(t, p, m, map[string][6]int{"1": {15, 1, 0, 0, 15, 15}, "2": {21, 1, 0, 21, 21, 42}, "3": want})
		noRestart(t, p)
		unchanged(t, p, m, -1)
	}
}

// A departure that is ready behind departures that are held has its
// planned time behind theirs, also when the airports are worked again in
// the day.
//
// The day is that of the hold: 6 flights of United are ready at 1000, with
// the planned times 1026 to 1256. UA7 is ready at 1002. It would wait 10
// minutes for a pad and ask for 1038, and its planned time is 1326: it is
// held to 1326 less 65, which is 1221. It is off the pad at 1236, asks
// for 1247 and waits 39 minutes. The schedule has it wait 16 minutes.
//
// At 1001 the 6 were ready and UA7 was not. The 6 keep their planned
// times, and UA7 has its own behind them: the airports worked again at
// 1001 change no flight.
func TestTheTowerPlansADepartureBehindTheOnesThatAreHeld(t *testing.T) {
	m := iceWorld(600, 600, 600, 600, 600, 600, 602)
	p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.1), DeIceHold: map[string]bool{"UA": true}})
	iceFates(t, p, m, map[string][6]int{
		"1": {15, 1, 0, 0, 15, 15}, "2": {21, 1, 0, 21, 21, 42}, "3": {36, 1, 21, 33, 36, 69},
		"4": {66, 1, 51, 30, 66, 96}, "5": {96, 1, 81, 27, 96, 123}, "6": {126, 1, 111, 24, 126, 150},
		"7": {154, 1, 139, 23, 154, 177},
	})
	noRestart(t, p)
	unchanged(t, p, m, -1)
	unchanged(t, p, m, 601)
}

// A departure that was ready keeps its hold and its de-icing when its wait
// for the runway changes.
//
// The day is that of the hold. At 1030 a seat cancels UA4, which was held
// to 1051. UA5 and UA6 were ready at 1000, and keep their holds to 1121
// and 1151 and their pads. UA3 has 1126, and the time of UA4 is free: UA5
// asks for 1147 and takes off at 1156, after 9 minutes, and UA6 takes off
// at 1226, after 9 minutes. The schedule has them wait 12 and 15 minutes.
func TestAHeldDepartureKeepsItsHoldWhenItsWaitForTheRunwayChanges(t *testing.T) {
	m := iceWorld(600, 600, 600, 600, 600, 600)
	p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.1), DeIceHold: map[string]bool{"UA": true}})
	p.Update(m.Flights[3], cancelByOperations)
	p.Replan(m, "UA", "N4", 630)
	p.Surface(m, 630)
	iceFates(t, p, m, map[string][6]int{
		"1": {15, 1, 0, 0, 15, 15}, "2": {21, 1, 0, 21, 21, 42}, "3": {36, 1, 21, 33, 36, 69},
		"5": {96, 1, 81, -3, 96, 93}, "6": {126, 1, 111, -6, 126, 120},
	})
	unchanged(t, p, m, 630)
}

// A departure of a carrier with the tower's rule can take the runway
// before a departure that was held, and the held departure is then
// de-iced again. It is held before its second de-icing too.
//
// The day is that of the hold, and ZZ1 is ready at 1021, when the hold of
// UA4 ends. The 6 flights of United are UA2 to UA7.
//
//	1021  ZZ1 has a pad at once, and is off it at 1036. UA4 waits 6
//	      minutes for a pad behind it, and is off it at 1042.
//	1036  ZZ1 asks for 1047 and waits 39 minutes for 1126: the time that
//	      the tower planned for UA4.
//	1042  UA4 asks for 1053. The runway is free at 1156: 63 minutes. It
//	      waits 45 and goes back to the pads at 1127.
//	1051  UA5 has its pad at its time, and takes off at 1156. UA6 and UA7
//	      take off at 1226 and 1256.
//	1127  UA4 would ask for 1153. The tower has planned a take-off to
//	      1356 behind the departures that asked for a pad, and the
//	      planned time of UA4 is 1356. It is held to 1356 less 65, which
//	      is 1251: 84 minutes more.
//	1251  UA4 is off the pad at 1306, asks for 1317 and takes off at 1326,
//	      after 9 minutes.
//
// UA4 is de-iced 2 times in 186 minutes, and its carrier held it 21 and 84
// minutes. ZZ1 is de-iced 1 time.
func TestAHeldDepartureThatLosesItsPlannedTimeIsHeldAgain(t *testing.T) {
	m := iceWorld(621, 600, 600, 600, 600, 600, 600)
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "ZZ", Hub: "RWY"})
	m.Flights[0].Carrier = "ZZ"
	p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.1), DeIceHold: map[string]bool{"UA": true}})
	iceFates(t, p, m, map[string][6]int{
		"1": {15, 1, 0, 39, 15, 54},
		"2": {15, 1, 0, 0, 15, 15}, "3": {21, 1, 0, 21, 21, 42}, "4": {186, 2, 105, 3, 186, 189},
		"5": {66, 1, 51, 30, 66, 96}, "6": {96, 1, 81, 27, 96, 123}, "7": {126, 1, 111, 24, 126, 150},
	})
	noRestart(t, p)
	unchanged(t, p, m, -1)
	unchanged(t, p, m, 610)
}

// A departure that was held and left with no de-icing takes no pad when
// the airports are worked again.
//
// The day is that of the snow that ends: snow from 1000 to 1040, and the
// runway at 1 take-off each 30 minutes to 1500. UA4, UA5 and UA6 are held
// to 1051, 1121 and 1151, and leave with no de-icing. ZZ7 is ready at
// 1030, in the snow, and its carrier has the tower's rule. UA3 took its
// pad at 1021, and ZZ7 has a pad at once: it is off it at 1045.
//
//	1045  ZZ7 asks for 1056. UA3 has 1126, and the runway is free at 1156:
//	      60 minutes. It waits 45 and goes back at 1130.
//	1130  No snow falls, and it is not de-iced again. It asks for 1141.
//	      UA4 and UA5 have 1156 and 1226, and the runway is free at 1256:
//	      75 minutes. It waits 45 more.
//	1215  It asks for 1226. UA6 has 1256, and the runway is free at 1326:
//	      60 minutes. It waits 45 more.
//	1300  It asks for 1311 and takes off at 1326, after 15 minutes.
//
// ZZ7 is de-iced 1 time, and keeps its gate 150 minutes. At 1010 the 6 of
// United were ready and ZZ7 was not. UA4, UA5 and UA6 take no pad, and
// ZZ7 still has its pad at once: the airports worked again change no
// flight.
func TestADepartureThatLeftWithNoDeIcingTakesNoPad(t *testing.T) {
	m := iceWorld(600, 600, 600, 600, 600, 600, 630)
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "ZZ", Hub: "RWY"})
	m.Flights[6].Carrier = "ZZ"
	cells := append(snow(600, 640, 1), Cell{Name: "RWYB", Start: 600, End: 900, Factor: 0.1, Airports: []string{"RWY"}})
	p := BuildWith(m, testDay, calm, Options{Weather: cells, DeIceHold: map[string]bool{"UA": true}})
	iceFates(t, p, m, map[string][6]int{
		"1": {15, 1, 0, 0, 15, 15}, "2": {21, 1, 0, 21, 21, 42}, "3": {36, 1, 21, 33, 36, 69},
		"4": {51, 0, 51, 45, 51, 96}, "5": {81, 0, 81, 42, 81, 123}, "6": {111, 0, 111, 39, 111, 150},
		"7": {150, 1, 0, 15, 150, 165},
	})
	unchanged(t, p, m, -1)
	unchanged(t, p, m, 610)
}

// A departure that was held and left with no de-icing takes no pad at the
// end of its hold either.
//
// The day is that of the test before with 5 flights of United, and snow
// falls again from 1052. UA4 leaves at 1051 with no de-icing. The hold of
// UA5 ends at 1121, in the second snow: it is de-iced then, and takes off
// at its planned time, 1226. ZZ6 is ready at 1053, in the second snow, and
// has a pad at once. Its carrier has the tower's rule.
//
//	1053  ZZ6 is off the pad at 1108 and asks for 1119. UA4 has 1156, and
//	      the runway is free at 1226: 67 minutes. Back at 1153.
//	1153  It is off the pad at 1208 and asks for 1219. UA5 has 1226, and
//	      the runway is free at 1256: 37 minutes. It takes off then.
//
// ZZ6 is de-iced 2 times in 75 minutes. At 1010 the 5 of United were
// ready. UA4 takes no pad at 1051, and ZZ6 still has its pad at once at
// 1053: with a wait of 4 minutes for a pad it would be de-iced in 79.
func TestADepartureThatLeftWithNoDeIcingTakesNoPadWhenItsHoldEnds(t *testing.T) {
	m := iceWorld(600, 600, 600, 600, 600, 653)
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "ZZ", Hub: "RWY"})
	m.Flights[5].Carrier = "ZZ"
	cells := append(snow(600, 640, 1), Cell{Name: "RWYB", Start: 600, End: 900, Factor: 0.1, Airports: []string{"RWY"}},
		Cell{Name: "RWYC", Start: 652, End: 900, Factor: 1, Airports: []string{"RWY"}, Kind: KindSnow})
	p := BuildWith(m, testDay, calm, Options{Weather: cells, DeIceHold: map[string]bool{"UA": true}})
	iceFates(t, p, m, map[string][6]int{
		"3": {36, 1, 21, 33, 36, 69},
		"4": {51, 0, 51, 45, 51, 96}, "5": {96, 1, 81, 27, 96, 123},
		"6": {75, 2, 0, 37, 75, 112},
	})
	unchanged(t, p, m, -1)
	unchanged(t, p, m, 610)
}

// The tower plans a departure behind the runway as it is, also when the
// departures before it were not de-iced.
//
// UA1, UA2 and UA3 are ready at 1000, when no snow falls, and a system
// that says no kind leaves the runway 1 take-off each 30 minutes: they
// take off at 1011, 1041 and 1111. Snow falls from 1001, and UA4 is ready
// then. The schedule has the 4 wait 0, 3, 6 and 8 minutes, a mean of 4:
// RWY is 7 minutes from the gate to the runway with no wait, and a
// departure takes off inside its holdover time when it waits no more than
// 38 minutes.
//
// UA4 would be off the pad at 1016 and ask for 1027. The runway is free at
// 1141: 74 minutes. It is held to 1141 less 11, less 38, less 15, which is
// 1037, for 36 minutes. It is off the pad at 1052, asks for 1103 and waits
// 38 minutes.
func TestTheTowerPlansADepartureBehindTheRunwayAsItIs(t *testing.T) {
	m := iceWorld(600, 600, 600, 601)
	cells := append(snow(601, 900, 1), Cell{Name: "RWYB", Start: 600, End: 900, Factor: 0.1, Airports: []string{"RWY"}})
	p := BuildWith(m, testDay, calm, Options{Weather: cells, DeIceHold: map[string]bool{"UA": true}})
	iceFates(t, p, m, map[string][6]int{
		"1": {0, 0, 0, 0, 0, 0}, "2": {0, 0, 0, 27, 0, 27}, "3": {0, 0, 0, 54, 0, 54},
		"4": {51, 1, 36, 30, 51, 81},
	})
	noRestart(t, p)
	unchanged(t, p, m, -1)
}

// The tower's planned time for a departure has the departure's wait for a
// pad.
//
// 3 flights are ready at 1000, and the snow leaves the runway 1 take-off
// each 20 minutes. The schedule has them wait 0, 3 and 6 minutes, a mean
// of 3: RWY is 8 minutes from the gate to the runway with no wait, and a
// departure takes off inside its holdover time when it waits no more than
// 37 minutes. The planned times are 1026, 1046 and 1106. UA3 waits 12
// minutes for a pad, is off it at 1027 and asks for 1038: a wait of 28
// minutes, and it is not held. With no wait for a pad in the plan it
// would ask for 1026, wait 40, and be held.
func TestTheTowersPlannedTimeHasTheWaitForAPad(t *testing.T) {
	m := iceWorld(600, 600, 600)
	p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.15), DeIceHold: map[string]bool{"UA": true}})
	iceFates(t, p, m, map[string][6]int{"1": {15, 1, 0, 0, 15, 15}, "2": {21, 1, 0, 11, 21, 32}, "3": {27, 1, 0, 22, 27, 49}})
	noRestart(t, p)
	unchanged(t, p, m, -1)
}
