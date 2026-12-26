package dayplan

import (
	"testing"

	"github.com/adamf/wholesky/internal/airport"
	"github.com/adamf/wholesky/internal/world"
)

// nightWorld is Santa Ana with its neighbours and Denver. Santa Ana is 8
// hours behind UTC on the day of the tests, a Thursday, so its 2200 is
// 0600 of the plan's day and its 0700 is 1500. Its night rule lets no
// flight take off from 2200 to 0700 or land from 2300 to 0700, and a late
// flight has 30 minutes more. Long Beach has a rule of its own, and
// Ontario has none. The tests have taxi times of their own (nightTaxi),
// so that their figures do not move with the record's table: a flight is
// 11 minutes from the gate to the take-off at Santa Ana and 5 minutes
// from the landing to the gate.
//
//	UA1  SNA-DEN  leaves 2100 local, N1
//	UA3  DEN-SNA  at its gate at 2240 local, lands 2235, N3
//	UA4  SNA-DEN  leaves 0730 local the next morning, N3
//	UA5  SNA-DEN  leaves 2300 local: the schedule has it in the night, N5
//	UA11 DEN-SNA  lands 2345 local: the schedule has it in the night, N11
//
// The crews are legal at all times: the tests are of the night rule.
func nightWorld() *world.Manifest {
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "738"}
	}
	return &world.Manifest{
		Airports: []world.Airport{
			{IATA: "SNA", Lat: 33.68, Lon: -117.87, TZ: "America/Los_Angeles"},
			{IATA: "LGB", Lat: 33.82, Lon: -118.15, TZ: "America/Los_Angeles"},
			{IATA: "ONT", Lat: 34.06, Lon: -117.60, TZ: "America/Los_Angeles"},
			{IATA: "DEN", Lat: 39.86, Lon: -104.67, TZ: "America/Denver"},
		},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "DEN"}},
		Flights: []world.Flight{
			leg("0001", "SNA", "DEN", 300, 420, "N1"),
			leg("0003", "DEN", "SNA", 240, 400, "N3"),
			leg("0004", "SNA", "DEN", 930, 1050, "N3"),
			leg("0005", "SNA", "DEN", 420, 540, "N5"),
			leg("0011", "DEN", "SNA", 310, 470, "N11"),
			// Flights that make Long Beach and Ontario airports of the
			// schedule.
			leg("0007", "DEN", "LGB", 600, 760, "N7"),
			leg("0009", "DEN", "ONT", 600, 760, "N9"),
		},
	}
}

func nightPlan(m *world.Manifest, by map[string][2]int) *Plan {
	return BuildWith(m, testDay, delays(by), Options{Calm: true, Staff: &stubStaff{}, Taxi: nightTaxi})
}

// nightTaxi is the taxi times of the tests of the night: 21 minutes out
// and 9 in at Denver, and 11 out and 5 in at Santa Ana, Long Beach and
// Ontario. An airport that a test adds has its published times.
func nightTaxi(iata string, perDay int) (out, in int) {
	switch iata {
	case "DEN":
		return 21, 9
	case "SNA", "LGB", "ONT":
		return 11, 5
	}
	return airport.Taxi(iata, perDay)
}

// A flight that the day pushes into the night cannot take off. UA1 leaves
// 78 minutes late and takes off at 2229: the airport gives a late flight
// to 2230, and it flies. 79 minutes late it would take off at 2230, and
// the airport is closed to it for the 510 minutes to 0700. That is more
// than 3 hours, and the desk cancels it. When a seat chooses to hold it,
// it leaves 510 minutes later and takes off at 0700. A flight that is
// 570 minutes late would take off at 0641: the airport opens in 19
// minutes, and the desk holds it.
func TestAFlightThatTheDayPushesIntoTheNightCannotTakeOff(t *testing.T) {
	m := nightWorld()
	p := nightPlan(m, map[string][2]int{"0001": {78, 78}})
	if a := fates(p, m)["1"]; a.Cancelled || a.Curfew != 0 || a.DepDelay != 78 {
		t.Errorf("UA1 takes off at 2229 and flies: %+v", a)
	}
	if len(p.Nights()) != 0 {
		t.Errorf("no night rule stops a flight: %v", p.Nights())
	}
	p = nightPlan(m, map[string][2]int{"0001": {79, 79}})
	a := fates(p, m)["1"]
	if !a.ForCurfew() || a.Code != "A" || a.Reason != "curfew at SNA: the flight cannot take off there for 510 minutes" || a.Curfew != 0 {
		t.Errorf("UA1 would take off at 2230 and is cancelled: %+v", a)
	}
	if n := p.Nights(); len(n) != 1 || n[0].Number != "0001" {
		t.Errorf("the night rule stops UA1: %v", n)
	}
	if _, _, sum := p.Picture(); sum.Night != 1 || sum.Cancelled != 1 {
		t.Errorf("1 flight is stopped and cancelled: %+v", sum)
	}
	// The airports cancelled the flight that they worked, and do not begin
	// again for it.
	if again, gaveUp := p.SurfacePasses(); again != 0 || gaveUp != 0 {
		t.Errorf("the airports began again %d times and gave up %d times, want 0 and 0", again, gaveUp)
	}
	// The seat holds it.
	p.Update(m.Flights[0], func(pf *Flight) { pf.CurfewChoice = CurfewHold })
	changed := p.Surface(m, -1)
	a = fates(p, m)["1"]
	if a.Cancelled || a.Curfew != 510 || a.CurfewAt != "SNA" || a.DepDelay != 589 || a.ArrDelay != 589 || a.Own != 79 {
		t.Errorf("UA1 is held 510 minutes and leaves 589 late: %+v", a)
	}
	if len(changed) != 1 || changed[0].Number != "0001" {
		t.Errorf("the choice changed UA1: %v", changed)
	}
	if _, _, sum := p.Picture(); sum.Night != 1 || sum.Cancelled != 0 {
		t.Errorf("1 flight is stopped and none is cancelled: %+v", sum)
	}
	// Worked again with nothing changed, the day is the same.
	p.Update(m.Flights[1], func(*Flight) {})
	if changed := p.Surface(m, -1); len(changed) != 0 {
		t.Errorf("the airports worked again changed %v", changed)
	}
	if b := fates(p, m)["1"]; b != a {
		t.Errorf("UA1 was %+v and is %+v", a, b)
	}
	// The desk's own hold, near the morning.
	p = nightPlan(m, map[string][2]int{"0001": {570, 570}})
	if a := fates(p, m)["1"]; a.Cancelled || a.Curfew != 19 || a.CurfewAt != "SNA" || a.DepDelay != 589 || a.ArrDelay != 589 {
		t.Errorf("UA1 would take off at 0641, and is held 19 minutes: %+v", a)
	}
	// A flight that has left keeps its hold: at 1455 UA1 left 6 minutes
	// ago.
	p.Update(m.Flights[2], func(*Flight) {})
	p.Surface(m, 895)
	if a := fates(p, m)["1"]; a.Curfew != 19 || a.CurfewAt != "SNA" || a.DepDelay != 589 {
		t.Errorf("UA1 has left and keeps its hold of 19 minutes: %+v", a)
	}
	// A flight that the desk holds asks for the runway again when the
	// airport opens. UA21 leaves Santa Ana at 0650 by the schedule and
	// has leave: it asks at 0701, 1 minute after UA1, and waits 2 minutes
	// for the runway that UA1 takes for 3.
	more := nightWorld()
	more.Flights = append(more.Flights, world.Flight{Carrier: "UA", Number: "0021", From: "SNA", To: "DEN", DepMin: 890, ArrMin: 1010, BlockMin: 120, Tail: "N21", Equipment: "738"})
	p = nightPlan(more, map[string][2]int{"0001": {570, 570}})
	if a := fates(p, more)["21"]; a.Cancelled || a.Queue != 2 || a.ArrDelay != 2 {
		t.Errorf("UA21 waits 2 minutes behind UA1: %+v", a)
	}
	p = nightPlan(m, map[string][2]int{"0001": {570, 570}})
	// A flight with no aircraft named is held in the same way.
	bare := nightWorld()
	bare.Flights[0].Tail = ""
	if a := fates(nightPlan(bare, map[string][2]int{"0001": {570, 570}}), bare)["1"]; a.Curfew != 19 || a.DepDelay != 589 || a.ArrDelay != 589 {
		t.Errorf("UA1 with no aircraft named is held 19 minutes: %+v", a)
	}
	// A seat can cancel a flight that the desk holds.
	p.Update(m.Flights[0], func(pf *Flight) { pf.CurfewChoice = CurfewCancel })
	p.Surface(m, -1)
	if a := fates(p, m)["1"]; !a.ForCurfew() || a.Curfew != 0 {
		t.Errorf("the seat cancelled UA1: %+v", a)
	}
	// The desk holds for 180 minutes and no more. 409 minutes late UA1
	// would take off at 0400, 180 minutes before the airport opens. 408
	// minutes late it would take off at 0359.
	p = nightPlan(m, map[string][2]int{"0001": {409, 409}})
	if a := fates(p, m)["1"]; a.Cancelled || a.Curfew != 180 || a.DepDelay != 589 {
		t.Errorf("UA1 is held 180 minutes: %+v", a)
	}
	p = nightPlan(m, map[string][2]int{"0001": {408, 408}})
	if a := fates(p, m)["1"]; !a.ForCurfew() {
		t.Errorf("UA1 would be held 181 minutes, and is cancelled: %+v", a)
	}
}

// A flight that is held for one airport can come to the hours of the
// other, and its holds add up. UA31 leaves Frankfurt for Santa Ana at
// 1000 of the plan's day and lands at 2125. Frankfurt is 1 hour ahead of
// that clock and lets no flight take off from 2300 to 0500 of its own.
// 610 minutes late, UA31 would land at 2335 at Santa Ana, which is closed
// to it for the 445 minutes to 0700. The seat holds it. It would then
// take off from Frankfurt at 0449, and Frankfurt opens in 11 minutes: it
// is held 456 minutes in all, takes off at 0500 and lands at 0711.
func TestTheHoldsOfTwoNightRulesAddUp(t *testing.T) {
	m := nightWorld()
	m.Airports = append(m.Airports, world.Airport{IATA: "FRA", Lat: 50.03, Lon: 8.56, TZ: "Europe/Berlin"})
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0031", From: "FRA", To: "SNA", DepMin: 600, ArrMin: 1290, BlockMin: 690, Tail: "N31", Equipment: "77W"})
	p := nightPlan(m, map[string][2]int{"0031": {610, 610}})
	if a := fates(p, m)["31"]; !a.ForCurfew() || a.Reason != "curfew at SNA: the flight cannot land there for 445 minutes" {
		t.Fatalf("UA31 would land at 2335 and is cancelled: %+v", a)
	}
	p.Update(m.Flights[len(m.Flights)-1], func(pf *Flight) { pf.CurfewChoice = CurfewHold })
	p.Surface(m, -1)
	if a := fates(p, m)["31"]; a.Cancelled || a.Curfew != 456 || a.CurfewAt != "FRA" || a.DepDelay != 1066 || a.ArrDelay != 1066 {
		t.Errorf("UA31 is held 445 minutes for Santa Ana and 11 for Frankfurt: %+v", a)
	}
}

// What the desk did for a night rule is worked out again when the day
// changes. UA1 is 79 minutes late and cancelled. Its delay then goes, and
// it flies on time. A cancellation that the world has heard stands.
func TestTheDeskWorksTheNightOutAgain(t *testing.T) {
	m := nightWorld()
	ontime := func(pf *Flight) { pf.Own, pf.Recover = 0, 0 }
	p := nightPlan(m, map[string][2]int{"0001": {79, 79}})
	p.Update(m.Flights[0], ontime)
	p.Surface(m, -1)
	if a := fates(p, m)["1"]; a.Cancelled || a.Reason != "" || a.Code != "" || a.DepDelay != 0 || a.ArrDelay != 0 {
		t.Errorf("UA1 has no delay and flies: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.Night != 0 || sum.Cancelled != 0 || len(p.Nights()) != 0 {
		t.Errorf("no flight is stopped: %+v, %v", sum, p.Nights())
	}
	p = nightPlan(m, map[string][2]int{"0001": {79, 79}})
	p.Release(m, m.Flights[0], -1)
	p.Update(m.Flights[0], ontime)
	p.Surface(m, -1)
	if a := fates(p, m)["1"]; !a.ForCurfew() {
		t.Errorf("the world heard that UA1 is cancelled, and it stays cancelled: %+v", a)
	}
	// A hold is worked out again, too: UA1 is held 19 minutes, and then
	// has a delay of 60 minutes only.
	p = nightPlan(m, map[string][2]int{"0001": {570, 570}})
	p.Update(m.Flights[0], func(pf *Flight) { pf.Own = 60 })
	p.Surface(m, -1)
	if a := fates(p, m)["1"]; a.Curfew != 0 || a.CurfewAt != "" || a.DepDelay != 60 || a.ArrDelay != 60 {
		t.Errorf("UA1 leaves 60 minutes late with no hold: %+v", a)
	}
}

// A flight that the day pushes into the night cannot land. UA3 lands at
// 2235. 54 minutes late it lands at 2329, in the airport's 30 minutes for
// a late flight. 55 minutes late it would land at 2330: the airport is
// closed for 450 minutes, and the desk cancels it. UA4 is the next leg of
// its aircraft, and has no aircraft. A seat can have UA3 fly: it lands at
// Ontario, the nearest airport that is open. Long Beach is nearer, and
// its own night rule closes it. The aircraft is at Ontario, and UA4 from
// Santa Ana has none.
func TestAFlightThatTheDayPushesIntoTheNightCannotLand(t *testing.T) {
	m := nightWorld()
	p := nightPlan(m, map[string][2]int{"0003": {54, 54}})
	if a := fates(p, m)["3"]; a.Cancelled || a.Divert != "" || a.ArrDelay != 54 {
		t.Errorf("UA3 lands at 2329: %+v", a)
	}
	p = nightPlan(m, map[string][2]int{"0003": {55, 55}})
	got := fates(p, m)
	if a := got["3"]; !a.ForCurfew() || a.Reason != "curfew at SNA: the flight cannot land there for 450 minutes" {
		t.Errorf("UA3 would land at 2330 and is cancelled: %+v", a)
	}
	if a := got["4"]; !a.NoAircraft() || a.Reason != "no aircraft: N3 is at DEN" {
		t.Errorf("UA4 has no aircraft: %+v", a)
	}
	// A flight that the desk stops gives the runway back. 70 minutes late,
	// UA3 asks for Denver's runway at 0531 with UA11, and is cancelled:
	// UA11 does not wait behind it.
	q := nightPlan(m, map[string][2]int{"0003": {70, 70}})
	if a, b := fates(q, m)["3"], fates(q, m)["11"]; !a.ForCurfew() || b.Queue != 0 || b.ArrDelay != 0 {
		t.Errorf("UA3 is cancelled, and UA11 does not wait for the runway behind it: %+v, %+v", a, b)
	}
	p.Update(m.Flights[1], func(pf *Flight) { pf.CurfewChoice = CurfewDivert })
	p.Surface(m, -1)
	got = fates(p, m)
	if a := got["3"]; a.Cancelled || a.Divert != "ONT" || a.CurfewAt != "SNA" || a.DepDelay != 55 || a.Curfew != 0 {
		t.Errorf("UA3 flies 55 minutes late and lands at Ontario: %+v", a)
	}
	if a := got["4"]; !a.NoAircraft() || a.Reason != "no aircraft: N3 is at ONT" {
		t.Errorf("UA4 has no aircraft, which is at Ontario: %+v", a)
	}
	if n := p.Nights(); len(n) != 1 || n[0].Number != "0003" {
		t.Errorf("the night rule stops UA3: %v", n)
	}
	// A seat that holds it has it leave 450 minutes later, to land at
	// 0700.
	p.Update(m.Flights[1], func(pf *Flight) { pf.CurfewChoice = CurfewHold })
	p.Surface(m, -1)
	if a := fates(p, m)["3"]; a.Cancelled || a.Divert != "" || a.Curfew != 450 || a.DepDelay != 505 || a.ArrDelay != 505 {
		t.Errorf("UA3 is held 450 minutes at Denver: %+v", a)
	}
}

// A flight that the schedule has in the night has the airport's leave,
// on time and late. UA5 leaves at 2300 by the schedule.
func TestAFlightThatTheScheduleHasInTheNightHasLeave(t *testing.T) {
	m := nightWorld()
	p := nightPlan(m, map[string][2]int{"0005": {30, 30}})
	if a := fates(p, m)["5"]; a.Cancelled || a.Curfew != 0 || a.DepDelay != 30 {
		t.Errorf("UA5 has leave: %+v", a)
	}
	p = nightPlan(m, map[string][2]int{"0011": {30, 30}})
	if a := fates(p, m)["11"]; a.Cancelled || a.Curfew != 0 || a.Divert != "" || a.ArrDelay != 30 {
		t.Errorf("UA11 has leave to land: %+v", a)
	}
	// In the air and late, it lands at its own airport.
	p.Update(m.Flights[4], func(pf *Flight) { pf.ArrDelay = 40 })
	p.Surface(m, 350)
	if a := fates(p, m)["11"]; a.Divert != "" {
		t.Errorf("UA11 has leave to land, also in the air: %+v", a)
	}
	// The record of a recorded day is the leave: UA1 took off at 2241 in
	// the record, and the day as built is the record.
	m.Replay = &world.Replay{Date: testDay}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
	}
	m.Flights[0].Actual = &world.Actual{DepDelay: 90, ArrDelay: 90}
	// UA3 landed at 2335 in the record.
	m.Flights[1].Actual = &world.Actual{DepDelay: 60, ArrDelay: 60}
	p = BuildWith(m, testDay, nil, Options{Staff: &stubStaff{}, Taxi: nightTaxi})
	if a := fates(p, m)["1"]; a.Cancelled || a.Curfew != 0 || a.DepDelay != 90 || a.ArrDelay != 90 {
		t.Errorf("UA1 is as recorded: %+v", a)
	}
	if a := fates(p, m)["3"]; a.Cancelled || a.Curfew != 0 || a.Divert != "" || a.ArrDelay != 60 {
		t.Errorf("UA3 is as recorded: %+v", a)
	}
}

// A flight in the air cannot be held. UA3 left Denver on time at 0400,
// and is then 55 minutes late in: it would land at 2330. It goes to
// Ontario. A plan that is saved and put back has it there.
func TestAFlightInTheAirGoesToTheNearestOpenAirport(t *testing.T) {
	m := nightWorld()
	p := nightPlan(m, nil)
	p.Update(m.Flights[1], func(pf *Flight) { pf.ArrDelay = 55 })
	changed := p.Surface(m, 250)
	got := fates(p, m)
	if a := got["3"]; a.Cancelled || a.Divert != "ONT" || a.CurfewAt != "SNA" || a.ArrDelay != 55 {
		t.Errorf("UA3 lands at Ontario: %+v", a)
	}
	if a := got["4"]; !a.NoAircraft() || a.Reason != "no aircraft: N3 is at ONT" {
		t.Errorf("UA4 has no aircraft, which is at Ontario: %+v", a)
	}
	if len(changed) != 1 || changed[0].Number != "0004" {
		t.Errorf("the diversion changed UA4: %v", changed)
	}
	// A flight that has landed is not sent away: at 0740 of the plan's
	// day UA3 has been on the ground for 10 minutes.
	q := nightPlan(m, nil)
	q.Update(m.Flights[1], func(pf *Flight) { pf.ArrDelay = 55 })
	q.Surface(m, 460)
	if a := fates(q, m)["3"]; a.Divert != "" {
		t.Errorf("UA3 landed at 2330 and is not sent away: %+v", a)
	}
	st := p.Snapshot(m)
	fresh := nightPlan(m, nil)
	if err := fresh.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	if a := fates(fresh, m)["3"]; a.Divert != "ONT" || a.CurfewAt != "SNA" {
		t.Errorf("the plan put back has UA3 at Ontario: %+v", a)
	}
	if changed := fresh.Surface(m, 250); len(changed) != 0 {
		t.Errorf("the airports of the plan put back changed %v", changed)
	}
	if n := fresh.Nights(); len(n) != 1 || n[0].Number != "0003" {
		t.Errorf("the plan put back has UA3 as the flight that the night stops: %v", n)
	}
	if a := fates(fresh, m)["4"]; !a.NoAircraft() {
		t.Errorf("the plan put back has UA4 with no aircraft: %+v", a)
	}
}

// With no taxi times of its own a plan has the published ones. The
// on-time record of November 2025 has Santa Ana at 17 minutes from the
// gate to the take-off (16.61 as a mean) and 7 from the landing to the
// gate (6.74). UA1 leaves at 2100: 72 minutes late it takes off at 2229
// and flies, and 73 minutes late it would take off at 2230, when the
// airport is closed to it for the 510 minutes to 0700. A plan that is
// built again keeps the taxi times that it was given.
func TestAPlanHasThePublishedTaxiTimes(t *testing.T) {
	m := nightWorld()
	build := func(late int) *Plan {
		return BuildWith(m, testDay, delays(map[string][2]int{"0001": {late, late}}), Options{Calm: true, Staff: &stubStaff{}})
	}
	p := build(72)
	if out, in := p.TaxiTimes("SNA"); out != 17 || in != 7 {
		t.Errorf("Santa Ana has %d minutes out and %d in, want 17 and 7", out, in)
	}
	if a := fates(p, m)["1"]; a.Cancelled || a.Curfew != 0 || a.DepDelay != 72 {
		t.Errorf("UA1 takes off at 2229 and flies: %+v", a)
	}
	if got := p.TaxiOut(m.Flights[0]); got != 17 {
		t.Errorf("UA1 is %d minutes from its gate to its take-off, want 17", got)
	}
	if a := fates(build(73), m)["1"]; !a.ForCurfew() || a.Reason != "curfew at SNA: the flight cannot take off there for 510 minutes" {
		t.Errorf("UA1 would take off at 2230 and is cancelled: %+v", a)
	}
	// An airport that is not in the schedule has its published times too.
	if out, in := p.TaxiTimes("STL"); out != 13 || in != 6 {
		t.Errorf("St. Louis has %d minutes out and %d in, want 13 and 6", out, in)
	}
	// The plan of the tests of the night, built again.
	q := nightPlan(m, map[string][2]int{"0001": {78, 78}})
	q.Rebuild(m, delays(map[string][2]int{"0001": {78, 78}}))
	if out, in := q.TaxiTimes("SNA"); out != 11 || in != 5 {
		t.Errorf("the plan built again has %d minutes out and %d in at Santa Ana, want the 11 and 5 that it was given", out, in)
	}
	if out, in := q.TaxiTimes("STL"); out != 13 || in != 6 {
		t.Errorf("the plan's own table gives St. Louis %d and %d, want the published 13 and 6", out, in)
	}
	// Long Beach has arrivals and no departure in the schedule. The record
	// has it at 13 and 4.
	if out, in := q.TaxiTimes("LGB"); out != 11 || in != 5 {
		t.Errorf("the plan has %d minutes out and %d in at Long Beach, want the 11 and 5 that it was given", out, in)
	}
	if out, in := p.TaxiTimes("LGB"); out != 13 || in != 4 {
		t.Errorf("Long Beach has %d minutes out and %d in, want the published 13 and 4", out, in)
	}
	if a := fates(q, m)["1"]; a.Cancelled || a.DepDelay != 78 {
		t.Errorf("UA1 of the plan built again takes off at 2229 and flies: %+v", a)
	}
	// A plan with no airports worked yet asks its own table too.
	bare := &Plan{taxi: nightTaxi}
	if out, in := bare.TaxiTimes("SNA"); out != 11 || in != 5 {
		t.Errorf("a plan with no airports worked has %d and %d at Santa Ana, want its own 11 and 5", out, in)
	}
	if got := bare.TaxiOut(world.Flight{From: "SNA"}); got != 11 {
		t.Errorf("a plan with no airports worked has a flight %d minutes from the gate at Santa Ana, want its own 11", got)
	}
}
