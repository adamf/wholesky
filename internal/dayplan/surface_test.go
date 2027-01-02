package dayplan

import (
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// runwayWorld is one airport, RWY, with a departure at each of the minutes
// given, each by an aircraft of its own to OUT and 2 hours long. The
// busiest hour has fewer than 20 departures, so the runway gives 20 an
// hour: 1 each 3 minutes. The flights are numbered from 1 in the order
// given.
func runwayWorld(at ...int) *world.Manifest {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "RWY", ICAO: "XRWY", Lat: 50, Lon: 8}, {IATA: "OUT", ICAO: "XOUT", Lat: 48, Lon: 11}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "RWY"}},
	}
	for i, dep := range at {
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: pad(i + 1), From: "RWY", To: "OUT", DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Tail: "N" + itoa(i+1), Equipment: "738"})
	}
	return m
}

func runwayWeather(factor float64) []Cell {
	return []Cell{{Name: "RWYA", Lat: 50, Lon: 8, RadiusKM: 50, Start: 600, End: 720, Factor: factor, Airports: []string{"RWY"}}}
}

// delays gives the flights with these numbers a delay of their own, out
// and in.
func delays(by map[string][2]int) Own {
	return func(f world.Flight, _ time.Time) (int, int) {
		d := by[f.Number]
		return d[0], d[1]
	}
}

// A departure waits for the runway behind the departures that asked
// before it, and only the wait beyond the schedule's own is a delay.
//
// 4 flights leave RWY at 1000. On the schedule they ask for the runway in
// 1 minute and take off 3 minutes apart: they wait 0, 3, 6 and 9 minutes.
// Those waits are in their block times. On the day UA1 leaves 2 minutes
// late. The others take off 3 minutes apart from their time, and UA1
// asks 2 minutes after them: the runway is free 9 minutes after the first
// take-off, so UA1 waits 7 minutes. Its schedule has no wait. It lands 7
// minutes later than its own delay of 2, and leaves its gate when it did.
// Each of the others waits 3 minutes less than its schedule has: they
// were on time, and they do not land early. RWY has no taxi time of its
// own, so an aircraft is 11 minutes from the gate to the take-off as the
// mean of the day, and the schedule's waits have a mean of 5 minutes: 6
// minutes with no wait. UA1 is 6 + 7 minutes from its gate to its
// take-off, and UA2 is 6.
func TestADepartureWaitsForTheRunwayBehindTheOnesThatAskedFirst(t *testing.T) {
	m := runwayWorld(600, 600, 600, 600)
	p := BuildWith(m, testDay, delays(map[string][2]int{"01": {2, 2}}), Options{Calm: true})
	got := fates(p, m)
	if a := got["1"]; a.Queue != 7 || a.Hold != 0 || a.DepDelay != 2 || a.ArrDelay != 9 {
		t.Errorf("UA1 waits 7 minutes more than its schedule has and lands 9 late: %+v", a)
	}
	for _, n := range []string{"2", "3", "4"} {
		if a := got[n]; a.Queue != -3 || a.DepDelay != 0 || a.ArrDelay != 0 {
			t.Errorf("UA%s waits 3 minutes less and is on time: %+v", n, a)
		}
	}
	if _, _, sum := p.Picture(); sum.Queued != 1 || sum.QueueMin != 7 {
		t.Errorf("1 flight waits 7 minutes: %+v", sum)
	}
	if out, in := p.TaxiTimes("RWY"); out != 11 || in != 5 {
		t.Errorf("RWY has the taxi times of a small airport, 11 and 5: %d and %d", out, in)
	}
	if one, two := p.TaxiOut(m.Flights[0]), p.TaxiOut(m.Flights[1]); one != 13 || two != 6 {
		t.Errorf("UA1 is 13 minutes from its gate to its take-off and UA2 is 6: %d and %d", one, two)
	}
	if in := p.TaxiIn(m.Flights[0]); in != 5 {
		t.Errorf("UA1 is 5 minutes from its landing to its gate at OUT: %d", in)
	}
}

// A wait that is shorter than the schedule's makes up delay, and no more
// than the delay. UA4 is the last of 4 on the schedule and waits 9
// minutes. On the day it leaves 10 minutes late: the 3 before it have
// gone and it does not wait. It lands 1 minute late. When it leaves 5
// minutes late and makes up 3 of them in the air, it waits 4 minutes, 5
// less than its schedule has: it would land 3 minutes early, and it lands
// on time.
func TestAShorterWaitForTheRunwayMakesUpDelayAndNoMore(t *testing.T) {
	m := runwayWorld(600, 600, 600, 600)
	p := BuildWith(m, testDay, delays(map[string][2]int{"04": {10, 10}}), Options{Calm: true})
	if a := fates(p, m)["4"]; a.Queue != -9 || a.DepDelay != 10 || a.ArrDelay != 1 {
		t.Errorf("UA4 leaves 10 late, waits 9 less and lands 1 late: %+v", a)
	}
	p = BuildWith(m, testDay, delays(map[string][2]int{"04": {5, 2}}), Options{Calm: true})
	if a := fates(p, m)["4"]; a.Queue != -5 || a.DepDelay != 5 || a.ArrDelay != 0 {
		t.Errorf("UA4 leaves 5 late, waits 5 less and lands on time: %+v", a)
	}
}

// Weather over an airport cuts the rate of its runway. At half the rate
// the 4 flights of 1000 take off 6 minutes apart and wait 0, 6, 12 and 18
// minutes. Their schedule has 0, 3, 6 and 9, so they land 0, 3, 6 and 9
// minutes late, and each leaves its gate on time. UA4's aircraft flies
// back from OUT at 1230, 30 minutes after it was to land, and 30 minutes
// is its least turn: that leg leaves 9 minutes late for the aircraft.
func TestWeatherCutsTheRateOfTheRunway(t *testing.T) {
	m := runwayWorld(600, 600, 600, 600)
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0044", From: "OUT", To: "RWY", DepMin: 750, ArrMin: 870, BlockMin: 120, Tail: "N4", Equipment: "738"})
	p := BuildWith(m, testDay, calm, Options{Weather: runwayWeather(0.5)})
	got := fates(p, m)
	for n, queue := range map[string]int{"1": 0, "2": 3, "3": 6, "4": 9} {
		if a := got[n]; a.Queue != queue || a.Hold != 0 || a.DepDelay != 0 || a.ArrDelay != queue {
			t.Errorf("UA%s waits %d minutes more and lands that late: %+v", n, queue, a)
		}
	}
	if a := got["44"]; a.LateAircraft != 9 || a.DepDelay != 9 || a.ArrDelay != 9 {
		t.Errorf("UA44 waits 9 minutes for its aircraft: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.Queued != 3 || sum.QueueMin != 18 {
		t.Errorf("3 flights wait 18 minutes: %+v", sum)
	}
	if normal, now := p.RunwayRate("RWY", 630); normal != 20 || now != 10 {
		t.Errorf("the runway gives 20 an hour, and 10 under the weather: %v, %v", normal, now)
	}
	if _, now := p.RunwayRate("RWY", 720); now != 20 {
		t.Errorf("the runway gives 20 an hour when the weather has gone: %v", now)
	}
	if _, now := p.RunwayRate("RWY", 599); now != 20 {
		t.Errorf("the runway gives 20 an hour before the weather: %v", now)
	}
	// A reserve crew that a seat called by hand, in a world with no
	// roster, has the wait too: UA4 leaves 90 minutes late, behind the 3
	// others, and does not wait. That is 9 minutes less than its schedule
	// has, and it lands 81 minutes late.
	hand := BuildWith(m, testDay, calm, Options{Weather: runwayWeather(0.5)})
	hand.Update(m.Flights[3], func(pf *Flight) { pf.ByHand = true })
	hand.Replan(m, "UA", "N4", -1)
	hand.Surface(m, -1)
	if a := fates(hand, m)["4"]; !a.Reserve || a.DepDelay != 90 || a.Queue != -9 || a.ArrDelay != 81 {
		t.Errorf("UA4 with a reserve called by hand leaves 90 late and lands 81 late: %+v", a)
	}
	// With no airports, the day has no wait.
	off := BuildWith(m, testDay, calm, Options{Weather: runwayWeather(0.5), NoAirports: true})
	if a := fates(off, m)["4"]; a.Queue != 0 || a.ArrDelay != 0 {
		t.Errorf("with no airports UA4 is on time: %+v", a)
	}
}

// The tower holds a departure at its gate when the queue for the runway
// is longer than 60 minutes. At a quarter of the rate, 8 flights of 1000
// take off 12 minutes apart: the sixth waits 60 minutes, the seventh 72
// and the eighth 84. The schedule has 15, 18 and 21 minutes for them. The
// sixth waits its 60 minutes in the queue and lands 45 late. The seventh
// is held 12 minutes at its gate and waits 60 in the queue: it leaves 12
// late and lands 12 + 60 - 18 = 54 late. The eighth is held 24 minutes
// and lands 24 + 60 - 21 = 63 late. The 7 flights that wait have 9, 18,
// 27, 36, 45, 54 and 63 minutes more than their schedule.
func TestTheTowerHoldsADepartureAtItsGate(t *testing.T) {
	m := runwayWorld(600, 600, 600, 600, 600, 600, 600, 600)
	p := BuildWith(m, testDay, calm, Options{Weather: runwayWeather(0.25)})
	got := fates(p, m)
	if a := got["6"]; a.Hold != 0 || a.Queue != 45 || a.DepDelay != 0 || a.ArrDelay != 45 {
		t.Errorf("UA6 waits 60 minutes in the queue, 45 more than its schedule: %+v", a)
	}
	if a := got["7"]; a.Hold != 12 || a.Queue != 42 || a.DepDelay != 12 || a.ArrDelay != 54 {
		t.Errorf("UA7 is held 12 minutes and waits 60: %+v", a)
	}
	if a := got["8"]; a.Hold != 24 || a.Queue != 39 || a.DepDelay != 24 || a.ArrDelay != 63 {
		t.Errorf("UA8 is held 24 minutes and waits 60: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.Queued != 7 || sum.QueueMin != 252 {
		t.Errorf("7 flights wait 252 minutes: %+v", sum)
	}
	// A flight with no aircraft named is held in the same way.
	bare := runwayWorld(600, 600, 600, 600, 600, 600, 600, 600)
	bare.Flights[7].Tail = ""
	if a := fates(BuildWith(bare, testDay, calm, Options{Weather: runwayWeather(0.25)}), bare)["8"]; a.Hold != 24 || a.Queue != 39 || a.DepDelay != 24 || a.ArrDelay != 63 {
		t.Errorf("UA8 with no aircraft named is held 24 minutes and waits 60: %+v", a)
	}
	// UA8 is 6 minutes from its gate to the runway and 60 in the queue.
	if out := p.TaxiOut(m.Flights[7]); out != 66 {
		t.Errorf("UA8 is 66 minutes from its gate to its take-off: %d", out)
	}
}

// Weather that comes when a flight has left its gate does not change that
// flight, and the flights behind it wait for the runway that it takes.
// The 4 flights of 1000 have left at 1001. Weather then halves the rate
// from 1000. They take the runway 6 minutes apart from 1011, and it is
// free at 1035. UA5 and UA6 leave at 1010 and ask at 1021: they wait 14
// and 20 minutes. Their schedule has the runway free at 1023, with waits
// of 2 and 5 minutes. They land 12 and 15 minutes late.
func TestWeatherThatComesInTheDayLeavesTheFlightsThatHaveLeft(t *testing.T) {
	m := runwayWorld(600, 600, 600, 600, 610, 610)
	p := BuildWith(m, testDay, calm, Options{Calm: true})
	changed := p.Inject(m, runwayWeather(0.5), nil, 601)
	got := fates(p, m)
	for _, n := range []string{"1", "2", "3", "4"} {
		if a := got[n]; a.Queue != 0 || a.ArrDelay != 0 {
			t.Errorf("UA%s had left: %+v", n, a)
		}
	}
	if a := got["5"]; a.Queue != 12 || a.ArrDelay != 12 || a.DepDelay != 0 {
		t.Errorf("UA5 waits 12 minutes more: %+v", a)
	}
	if a := got["6"]; a.Queue != 15 || a.ArrDelay != 15 {
		t.Errorf("UA6 waits 15 minutes more: %+v", a)
	}
	if len(changed) != 2 {
		t.Errorf("the weather changed 2 flights: %v", changed)
	}
	// The schedule's waits are 0, 3, 6, 9, 2 and 5 minutes, with a mean of
	// 4: RWY is 11 - 4 = 7 minutes from the gate to the runway with no
	// wait. UA5 is 7 + 14 minutes from its gate to its take-off.
	if out := p.TaxiOut(m.Flights[4]); out != 21 {
		t.Errorf("UA5 is 21 minutes from its gate to its take-off: %d", out)
	}
	// Of 2 cells over an airport, the one that leaves less of the rate
	// counts.
	p.Inject(m, []Cell{{Name: "RWYB", Start: 600, End: 720, Factor: 0.8, Airports: []string{"RWY"}}}, nil, 601)
	if _, now := p.RunwayRate("RWY", 630); now != 10 {
		t.Errorf("the runway gives 10 an hour under the 2 cells: %v", now)
	}
}

// The airports follow a change in the day. The 4 flights of 1000 are on
// time, and no flight waits more than its schedule has. A seat then makes
// UA1 leave 2 minutes late. The airports are worked again: UA1 asks for
// the runway behind the 3 others and waits 7 minutes, as in the first test
// of this file.
func TestTheAirportsFollowAChangeInTheDay(t *testing.T) {
	m := runwayWorld(600, 600, 600, 600)
	p := BuildWith(m, testDay, calm, Options{Calm: true})
	if changed := p.Surface(m, -1); changed != nil {
		t.Fatalf("the airports were worked with nothing changed: %v", changed)
	}
	p.Update(m.Flights[0], func(pf *Flight) { pf.Own, pf.DepDelay, pf.ArrDelay = 2, 2, 2 })
	changed := p.Surface(m, -1)
	if a := fates(p, m)["1"]; a.Queue != 7 || a.DepDelay != 2 || a.ArrDelay != 9 {
		t.Errorf("UA1 waits 7 minutes more than its schedule has and lands 9 late: %+v", a)
	}
	if len(changed) != 1 || changed[0].Number != "01" {
		t.Errorf("the airports changed UA1: %v", changed)
	}
	// A line that is worked again says that the day has changed, too. UA2
	// leaves 4 minutes late, behind the 3 others: the runway is free 9
	// minutes after the first take-off, and UA2 waits 5 minutes, 2 more
	// than its schedule has.
	m.Flights[0].Tail = ""
	q := BuildWith(m, testDay, calm, Options{Calm: true})
	q.Flights[Key(m.Flights[1])].Own = 4
	q.Replan(m, "UA", "N2", -1)
	q.Surface(m, -1)
	if a := fates(q, m)["2"]; a.DepDelay != 4 || a.Queue != 2 || a.ArrDelay != 6 {
		t.Errorf("UA2 leaves 4 minutes late, waits 2 minutes more and lands 6 late: %+v", a)
	}
	// UA1 has no aircraft named, and its fate follows its wait all the
	// same. It leaves 7 minutes late. UA3 and UA4 take off 3 minutes
	// apart and UA2 3 minutes after them: the runway is free 9 minutes
	// after the first take-off, and UA1 waits 2 minutes.
	q.Flights[Key(m.Flights[0])].Own = 7
	q.Update(m.Flights[0], func(pf *Flight) { pf.DepDelay, pf.ArrDelay = 7, 7 })
	q.Surface(m, -1)
	if a := fates(q, m)["1"]; a.DepDelay != 7 || a.Queue != 2 || a.ArrDelay != 9 {
		t.Errorf("UA1 leaves 7 minutes late, waits 2 minutes and lands 9 late: %+v", a)
	}
}

// A schedule's own rate and its own waits stand. 30 flights leave RWY 2
// minutes apart from 1000: the busiest hour has 30, so the runway gives
// 30 an hour and no flight waits.
//
// 12 flights leave at 1059 and 12 at 1100. Each of the 2 hours has 12, so
// the runway gives its least rate of 20 an hour, and the 24 take off 3
// minutes apart from 1110. UA24 asks at 1111 and takes off at 1219: its
// schedule has a wait of 68 minutes. That wait is in its block time: it
// is not a delay, and the tower holds nothing for it, though it is longer
// than 60 minutes.
//
// The weather is over RWY from 1000 to 1200, at half the rate: 6 minutes
// apart. The first 9 take off at 1110, 1116 and so on to 1158. The runway
// is free again at 1204, when the weather has gone: the tenth takes off
// then, and the others 3 minutes apart. UA24 takes off at 1246, 27 minutes
// after the 1219 of its schedule. The tower holds it at its gate for
// those 27 minutes, and it leaves and lands 27 minutes late. Until 1
// January 2027 the 24 took off 6 minutes apart to 1328, 88 minutes after
// the weather had gone, and UA24 was 69 minutes late: the owner reported
// that a runway kept the rate of the weather.
func TestTheSchedulesOwnRateAndWaitsStand(t *testing.T) {
	var apart []int
	for i := 0; i < 30; i++ {
		apart = append(apart, 600+2*i)
	}
	m := runwayWorld(apart...)
	p := BuildWith(m, testDay, calm, Options{Calm: true})
	if normal, _ := p.RunwayRate("RWY", 600); normal != 30 {
		t.Errorf("the runway gives the 30 an hour of its busiest hour: %v", normal)
	}
	if out := p.TaxiOut(m.Flights[29]); out != 11 {
		t.Errorf("no flight waits, and each is 11 minutes from its gate to its take-off: %d", out)
	}
	var together []int
	for i := 0; i < 24; i++ {
		together = append(together, 659+i/12)
	}
	m = runwayWorld(together...)
	p = BuildWith(m, testDay, calm, Options{Calm: true})
	if a := fates(p, m)["24"]; a.Queue != 0 || a.Hold != 0 || a.DepDelay != 0 || a.ArrDelay != 0 {
		t.Errorf("UA24 has its schedule's wait and is on time: %+v", a)
	}
	// The mean wait of the schedule is 34 minutes, and RWY is no less than
	// 6 minutes from the gate to the runway: UA24 is 6 + 68 minutes from
	// its gate to its take-off.
	if out := p.TaxiOut(m.Flights[23]); out != 74 {
		t.Errorf("UA24 is 74 minutes from its gate to its take-off: %d", out)
	}
	p = BuildWith(m, testDay, calm, Options{Weather: runwayWeather(0.5)})
	if a := fates(p, m)["24"]; a.Hold != 27 || a.Queue != 0 || a.DepDelay != 27 || a.ArrDelay != 27 {
		t.Errorf("UA24 waits 95 minutes: 27 at its gate, and its schedule's 68 in the queue: %+v", a)
	}
	// Each of the first 9 waits 3 minutes more than its schedule has for
	// each flight before it: 3 x (0 + 1 + ... + 8) = 108 minutes. Each of
	// the other 15 waits 27 minutes more: 405. Together 513 minutes.
	if _, _, sum := p.Picture(); sum.Queued != 23 || sum.QueueMin != 513 {
		t.Errorf("23 flights wait 513 minutes: %+v", sum)
	}
}

// When the weather has gone, the runway has its own rate again (the owner,
// 31 December 2026: "after a bad weather ends, we keep taking planes off
// at the bad weather rate").
//
// 6 flights leave RWY at 1130 and ask for the runway at 1136. Their
// schedule has them take off 3 minutes apart, with waits of 0, 3, 6, 9, 12
// and 15 minutes. The weather is over RWY to 1200 at a quarter of the
// rate: 12 minutes apart. UA1 takes off at 1136, UA2 at 1148 and UA3 at
// 1200. At 1200 the weather has gone, and the runway gives 20 an hour:
// UA4 takes off at 1203, UA5 at 1206 and UA6 at 1209. They wait 0, 12, 24,
// 27, 30 and 33 minutes, which is 0, 9, 18, 18, 18 and 18 minutes more
// than their schedule has. Until 1 January 2027 the interval was that of
// the minute at which a flight asked for the runway: UA4, UA5 and UA6
// took off at 1212, 1224 and 1236, and waited 27, 36 and 45 minutes more.
func TestTheRunwayHasItsOwnRateWhenTheWeatherHasGone(t *testing.T) {
	m := runwayWorld(690, 690, 690, 690, 690, 690)
	p := BuildWith(m, testDay, calm, Options{Weather: runwayWeather(0.25)})
	got := fates(p, m)
	for n, more := range map[string]int{"1": 0, "2": 9, "3": 18, "4": 18, "5": 18, "6": 18} {
		if a := got[n]; a.Queue+a.Hold != more || a.ArrDelay != more {
			t.Errorf("UA%s waits %d minutes more than its schedule has, and lands that late: %+v", n, more, a)
		}
	}
	if _, now := p.RunwayRate("RWY", 719); now != 5 {
		t.Errorf("the runway gives 5 an hour at 1159, under the weather: %v", now)
	}
	if _, now := p.RunwayRate("RWY", 720); now != 20 {
		t.Errorf("the runway gives 20 an hour at 1200: %v", now)
	}
}

// The crew of a leg is checked at the gate, without the leg's own wait
// for the runway, and the wait is in the duty when the crew's next leg is
// checked. Until 23 December 2026 the check had the wait: a crew at a
// limit got a reserve for its wait, the callout moved the leg to a time
// with no wait, and the airports worked again took the reserve back. On
// the whole sky 74 flights changed each time.
//
// These crews may fly no leg longer than 120 minutes, and a reserve
// answers at each station. At half the rate UA4 waits 9 minutes more than
// its schedule has and is 129 minutes from its gate to its gate. It
// leaves on time with its own crew. UA44 is the next leg of that crew.
// It waits 9 minutes for the aircraft, and its duty now has a leg of 129
// minutes: a reserve takes it, and it leaves 90 minutes later. The
// airports worked again change nothing.
func TestTheCrewOfALegIsCheckedWithoutItsWaitForTheRunway(t *testing.T) {
	m := runwayWorld(600, 600, 600, 600)
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0044", From: "OUT", To: "RWY", DepMin: 750, ArrMin: 870, BlockMin: 120, Tail: "N4", Equipment: "738"})
	p := BuildWith(m, testDay, calm, Options{Weather: runwayWeather(0.5), Staff: &stubStaff{longest: 120 * time.Minute, reserve: true}})
	got := fates(p, m)
	if a := got["4"]; a.Reserve || a.Queue != 9 || a.DepDelay != 0 || a.ArrDelay != 9 {
		t.Errorf("UA4 leaves on time with its own crew and lands 9 late: %+v", a)
	}
	if a := got["44"]; !a.Reserve || a.LateAircraft != 9 || a.DepDelay != 99 || a.ArrDelay != 99 {
		t.Errorf("UA44 waits 9 minutes for the aircraft and 90 for a reserve: %+v", a)
	}
	// The 4 duties of the schedule and the reserve's.
	if _, _, sum := p.Picture(); sum.Duties != 5 || sum.Reserves != 1 {
		t.Errorf("the day has 5 duties with the reserve's: %+v", sum)
	}
	p.Update(m.Flights[0], func(*Flight) {})
	if changed := p.Surface(m, -1); len(changed) != 0 {
		t.Errorf("the airports worked again changed %v", changed)
	}
	if again := fates(p, m); again["4"] != got["4"] || again["44"] != got["44"] {
		t.Errorf("UA4 and UA44 were %+v and %+v, and are %+v and %+v", got["4"], got["44"], again["4"], again["44"])
	}
}

// The tower's hold comes on a leg's delay with its late aircraft. At a
// quarter of the rate UA8 is held 24 minutes, as in the test of the hold.
// Its aircraft then comes in 20 minutes late for it: UA8 is ready at
// 1020, when the 7 others have asked. It takes the runway after them, 84
// minutes after the first, and waits 64 minutes: 4 at its gate and 60 in
// the queue. It leaves 24 minutes late, and not 20 or 44.
func TestTheTowersHoldComesAfterTheLateAircraft(t *testing.T) {
	m := runwayWorld(600, 600, 600, 600, 600, 600, 600, 600)
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0080", From: "OUT", To: "RWY", DepMin: 440, ArrMin: 560, BlockMin: 120, Tail: "N8", Equipment: "738"})
	p := BuildWith(m, testDay, delays(map[string][2]int{"0080": {30, 30}}), Options{Weather: runwayWeather(0.25)})
	if a := fates(p, m)["8"]; a.LateAircraft != 20 || a.Hold != 4 || a.Queue != 39 || a.DepDelay != 24 || a.ArrDelay != 63 {
		t.Errorf("UA8 waits 20 minutes for its aircraft and 4 at its gate for the runway: %+v", a)
	}
}

// A reserve's callout comes on a leg's delay before its wait for the
// runway. The captain of UA4 is sick and a reserve answers: UA4 leaves 90
// minutes late. The 3 others have gone, and UA4 does not wait for the
// runway: that is 9 minutes less than its schedule has, and it lands 81
// minutes late. With the 3 others 90 minutes late too, and weather that
// halves the rate, UA4 waits 9 minutes more than its schedule has: it
// lands 99 minutes late.
func TestAReservesCalloutAndTheWaitForTheRunwayAddUp(t *testing.T) {
	m := runwayWorld(600, 600, 600, 600)
	staff := &stubStaff{sickID: "UA/N4/1", reserve: true}
	p := BuildWith(m, testDay, calm, Options{Weather: runwayWeather(0.5), Staff: staff})
	if a := fates(p, m)["4"]; !a.Reserve || a.DepDelay != 90 || a.Queue != -9 || a.ArrDelay != 81 {
		t.Errorf("UA4 leaves 90 minutes late behind the 3 others, with no wait, and lands 81 late: %+v", a)
	}
	// With the 3 others 90 minutes late too, the 4 ask together again.
	late := delays(map[string][2]int{"01": {90, 90}, "02": {90, 90}, "03": {90, 90}})
	p = BuildWith(m, testDay, late, Options{Weather: runwayWeather(0.5), Staff: staff})
	if a := fates(p, m)["4"]; !a.Reserve || a.DepDelay != 90 || a.Queue != 9 || a.ArrDelay != 99 {
		t.Errorf("UA4 leaves 90 minutes late, waits 9 minutes more and lands 99 late: %+v", a)
	}
	// With no reserve UA4 is cancelled for crew, and has no delay of the
	// callout that nobody answered.
	p = BuildWith(m, testDay, calm, Options{Weather: runwayWeather(0.5), Staff: &stubStaff{sickID: "UA/N4/1"}})
	if a := fates(p, m)["4"]; !a.ForCrew() || a.DepDelay != 0 || a.ArrDelay != 0 {
		t.Errorf("UA4 is cancelled for crew with no delay: %+v", a)
	}
}

// The record of a recorded day has its own waits, and the plan adds none
// to it: a wait is counted from the record's times. In the record UA1
// left at 1002 and the 3 others at 1000, and they landed 5 late, on time,
// 3 early and on time. At those times UA1 asks for the runway behind the
// others and waits 7 minutes, and the others wait 0, 3 and 6: those waits
// are in the record. The day as built is the record. Weather that is
// added then halves the rate. The 3 take off 6 minutes apart and wait 0,
// 6 and 12 minutes, and UA1 waits 16: that is 9, 0, 3 and 6 minutes more
// than at the record's times, and each lands that much later than the
// record. UA3 was 3 minutes early, and lands on time.
func TestARecordedDayHasItsWaitsInTheRecord(t *testing.T) {
	m := runwayWorld(600, 600, 600, 600)
	m.Replay = &world.Replay{Date: testDay}
	for i, arr := range []int{5, 0, -3, 0} {
		m.Flights[i].Actual = &world.Actual{ArrDelay: arr}
	}
	m.Flights[0].Actual.DepDelay = 2
	p := BuildWith(m, testDay, nil, Options{})
	for n, want := range map[string][2]int{"1": {2, 5}, "2": {0, 0}, "3": {0, -3}, "4": {0, 0}} {
		if a := fates(p, m)[n]; a.Queue != 0 || a.Hold != 0 || a.DepDelay != want[0] || a.ArrDelay != want[1] {
			t.Errorf("UA%s is as recorded: %+v", n, a)
		}
	}
	p.Inject(m, runwayWeather(0.5), nil, -1)
	for n, want := range map[string][2]int{"1": {9, 14}, "2": {0, 0}, "3": {3, 0}, "4": {6, 6}} {
		if a := fates(p, m)[n]; a.Queue != want[0] || a.ArrDelay != want[1] {
			t.Errorf("UA%s waits %d more than the record and lands %d late: %+v", n, want[0], want[1], a)
		}
	}
}

// The airports that are worked again with nothing changed leave the day
// as it was, and a plan that is saved and put back has its waits.
func TestTheWaitsForTheRunwayStayThroughARestart(t *testing.T) {
	m := runwayWorld(600, 600, 600, 600, 600, 600, 600, 600)
	p := BuildWith(m, testDay, calm, Options{Weather: runwayWeather(0.25)})
	was := fates(p, m)
	p.Update(m.Flights[0], func(*Flight) {})
	if changed := p.Surface(m, -1); len(changed) != 0 {
		t.Errorf("the airports worked again changed %v", changed)
	}
	st := p.Snapshot(m)
	fresh := BuildWith(m, testDay, calm, Options{Calm: true})
	if a := fates(fresh, m)["8"]; a.Hold != 0 || a.Queue != 0 {
		t.Fatalf("a day with no weather has no wait: %+v", a)
	}
	if err := fresh.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	if a := fates(fresh, m)["8"]; a.Hold != 24 || a.Queue != 39 || a.DepDelay != 24 || a.ArrDelay != 63 {
		t.Errorf("the plan put back has UA8 held 24 minutes and 60 in the queue: %+v", a)
	}
	if changed := fresh.Surface(m, 0); len(changed) != 0 {
		t.Errorf("the airports of the plan put back changed %v", changed)
	}
	for n, a := range fates(fresh, m) {
		if b := was[n]; a.Queue != b.Queue || a.Hold != b.Hold || a.DepDelay != b.DepDelay || a.ArrDelay != b.ArrDelay {
			t.Errorf("UA%s is %+v after the restart, and was %+v", n, a, b)
		}
	}
	if _, _, sum := fresh.Picture(); sum.Queued != 7 {
		t.Errorf("the plan put back has 7 flights that wait: %+v", sum)
	}
}
