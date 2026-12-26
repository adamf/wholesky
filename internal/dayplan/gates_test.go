package dayplan

import (
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// gateLeg is a flight of United on an aircraft of 180 seats.
func gateLeg(n, from, to string, dep, arr int, tail string) world.Flight {
	return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "738", Seats: 180}
}

// gateWorld is the world of the gates. United has its hub at HUB, and 4
// aircraft that each come in from an airport of their own and go back:
//
//	N1: UA11 AAA-HUB 0800-1000, UA12 HUB-AAA 1040-1240
//	N2: UA21 BBB-HUB 0850-1050, UA22 HUB-BBB 1130-1330
//	N3: UA31 CCC-HUB 0940-1140, UA32 HUB-CCC 1200-1400
//	N4: UA41 DDD-HUB 1030-1230, UA42 HUB-DDD 1310-1510
//
// The schedule has 1 aircraft at a gate of the hub at a time, so United
// has 2 gates there. No airport has taxi times of its own: an aircraft is
// 11 minutes from its gate to its take-off and 5 from its landing to its
// gate. The departures of the hub are 30 minutes apart or more, and none
// waits for the runway. N3 has 20 minutes on the ground, and the 3 others
// have 40.
func gateWorld(more ...world.Flight) *world.Manifest {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "HUB", ICAO: "XHUB", Lat: 50, Lon: 8}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "HUB"}},
		Flights: []world.Flight{
			gateLeg("0011", "AAA", "HUB", 480, 600, "N1"), gateLeg("0012", "HUB", "AAA", 640, 760, "N1"),
			gateLeg("0021", "BBB", "HUB", 530, 650, "N2"), gateLeg("0022", "HUB", "BBB", 690, 810, "N2"),
			gateLeg("0031", "CCC", "HUB", 580, 700, "N3"), gateLeg("0032", "HUB", "CCC", 720, 840, "N3"),
			gateLeg("0041", "DDD", "HUB", 630, 750, "N4"), gateLeg("0042", "HUB", "DDD", 790, 910, "N4"),
		},
	}
	m.Flights = append(m.Flights, more...)
	return m
}

// noRestart fails a test when the surface pass began again: each event of
// the day was then not worked 1 time in its order.
func noRestart(t *testing.T, p *Plan) {
	t.Helper()
	if again, gaveUp := p.SurfacePasses(); again != 0 || gaveUp != 0 {
		t.Errorf("the airports began again %d times and gave up %d times", again, gaveUp)
	}
}

// unchanged fails a test when the airports worked again change a flight.
func unchanged(t *testing.T, p *Plan, m *world.Manifest, now int) {
	t.Helper()
	was := fates(p, m)
	p.Update(m.Flights[0], func(*Flight) {})
	if changed := p.Surface(m, now); len(changed) != 0 {
		t.Errorf("the airports worked again changed %v", changed)
	}
	for n, a := range fates(p, m) {
		if a != was[n] {
			t.Errorf("UA%s was %+v and is %+v", n, was[n], a)
		}
	}
}

// The count of a carrier's gates is the most aircraft that its schedule
// has at a gate at 1 time, and 1 more for each 10 of those or part of 10.
func TestTheScheduleGivesACarrierItsGates(t *testing.T) {
	for peak, want := range map[int]int{0: 0, 1: 2, 2: 3, 9: 10, 10: 11, 11: 13, 20: 22, 21: 24, 100: 110} {
		if got := gatesFor(peak); got != want {
			t.Errorf("%d aircraft at a gate at 1 time: %d gates, want %d", peak, got, want)
		}
	}
	m := gateWorld()
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	if n := p.Gates("UA", "HUB"); n != 2 {
		t.Errorf("United has 1 aircraft at a gate of the hub at a time: %d gates, want 2", n)
	}
	// Each aircraft ends its day at its own airport, and holds no gate
	// there. No other carrier has a gate at the hub.
	if n := p.Gates("UA", "AAA"); n != 0 {
		t.Errorf("the last leg of N1 lands at AAA, and the aircraft holds no gate: %d gates", n)
	}
	if n := p.Gates("DL", "HUB"); n != 0 {
		t.Errorf("Delta has no flight at the hub: %d gates", n)
	}
	// An aircraft that leaves at a minute frees its gate for one that comes
	// at that minute. N2 now comes in at 1040, when N1 leaves: 1 aircraft
	// at a time. When it comes in at 1039, there are 2.
	m = gateWorld()
	retime(m, "0021", 520, 640)
	if n := BuildWith(m, testDay, onTime, Options{Calm: true}).Gates("UA", "HUB"); n != 2 {
		t.Errorf("N2 comes in at the minute that N1 leaves: %d gates, want 2", n)
	}
	retime(m, "0021", 519, 639)
	if n := BuildWith(m, testDay, onTime, Options{Calm: true}).Gates("UA", "HUB"); n != 3 {
		t.Errorf("N2 comes in 1 minute before N1 leaves: %d gates, want 3", n)
	}
	// A line whose next leg leaves another airport holds no gate. N6 comes
	// in at 1000 and its next leg leaves GGG at 1050.
	m = gateWorld(gateLeg("0061", "FFF", "HUB", 480, 600, "N6"), gateLeg("0062", "GGG", "FFF", 650, 770, "N6"))
	p = BuildWith(m, testDay, onTime, Options{Calm: true})
	if hub, other := p.Gates("UA", "HUB"), p.Gates("UA", "GGG"); hub != 2 || other != 0 {
		t.Errorf("N6 holds no gate: %d gates at the hub and %d at GGG, want 2 and 0", hub, other)
	}
	// 11 aircraft at a time have 13 gates.
	m = &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "HUB"}}}
	for i := 1; i <= 11; i++ {
		out := "A" + pad(i)
		m.Flights = append(m.Flights, gateLeg(pad(10*i+1), out, "HUB", 480, 600, "N"+itoa(i)), gateLeg(pad(10*i+2), "HUB", out, 660+3*i, 780+3*i, "N"+itoa(i)))
	}
	if n := BuildWith(m, testDay, onTime, Options{Calm: true}).Gates("UA", "HUB"); n != 13 {
		t.Errorf("11 aircraft at a gate at 1 time: %d gates, want 13", n)
	}
}

// An aircraft that the schedule has on the ground for more than 180
// minutes holds no gate. N5 comes in at 0800. When it leaves at 1101 it
// stands 181 minutes: the hub still has 1 aircraft at a gate at a time,
// and 2 gates. When it leaves at 1100 it stands 180 minutes and holds a
// gate: N1 and then N2 are at a gate with it, and the hub has 3 gates.
func TestAnAircraftThatStandsLongHoldsNoGate(t *testing.T) {
	m := gateWorld(gateLeg("0051", "EEE", "HUB", 360, 480, "N5"), gateLeg("0052", "HUB", "EEE", 661, 781, "N5"))
	if n := BuildWith(m, testDay, onTime, Options{Calm: true}).Gates("UA", "HUB"); n != 2 {
		t.Errorf("N5 stands 181 minutes and holds no gate: %d gates, want 2", n)
	}
	// The day with 2 late departures, as in the test of the wait: N5 takes
	// no gate, and UA31 waits its 10 minutes for 1 of the 2.
	p := BuildWith(m, testDay, delays(map[string][2]int{"0012": {70, 70}, "0022": {45, 45}}), Options{Calm: true})
	if a := fates(p, m)["31"]; a.GateWait != 10 {
		t.Errorf("UA31 waits 10 minutes: %+v", a)
	}
	if a := fates(p, m)["51"]; a.GateWait != 0 || a.ArrDelay != 0 {
		t.Errorf("UA51 takes no gate and does not wait: %+v", a)
	}
	retime(m, "0052", 660, 780)
	if n := BuildWith(m, testDay, onTime, Options{Calm: true}).Gates("UA", "HUB"); n != 3 {
		t.Errorf("N5 stands 180 minutes and holds a gate: %d gates, want 3", n)
	}
}

// An arrival waits for a gate that a late departure still holds.
//
// UA12 leaves 70 minutes late, at 1150, and UA22 leaves 45 minutes late,
// at 1215. N1 and N2 hold the 2 gates. UA31 comes in at 1140 and waits for
// the gate of N1, which is free at 1150: 10 minutes. It is at its gate 10
// minutes late. Its aircraft has 20 minutes on the ground, so UA32 leaves
// at 1210, 10 minutes late for its aircraft. UA41 comes in at 1230, when
// the 3 others have left, and does not wait.
func TestAnArrivalWaitsForAGate(t *testing.T) {
	m := gateWorld()
	p := BuildWith(m, testDay, delays(map[string][2]int{"0012": {70, 70}, "0022": {45, 45}}), Options{Calm: true})
	got := fates(p, m)
	if a := got["31"]; a.GateWait != 10 || a.Remote || a.ArrDelay != 10 || a.DepDelay != 0 {
		t.Errorf("UA31 waits 10 minutes for a gate and is at it 10 minutes late: %+v", a)
	}
	if a := got["32"]; a.LateAircraft != 10 || a.DepDelay != 10 || a.ArrDelay != 10 || a.GateWait != 0 {
		t.Errorf("UA32 leaves 10 minutes late for its aircraft: %+v", a)
	}
	for _, n := range []string{"11", "21", "41"} {
		if a := got[n]; a.GateWait != 0 || a.ArrDelay != 0 {
			t.Errorf("UA%s finds a gate free: %+v", n, a)
		}
	}
	if a := got["42"]; a.DepDelay != 0 {
		t.Errorf("UA42 leaves on time: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.GateWaits != 1 || sum.GateWaitMin != 10 {
		t.Errorf("1 flight waits 10 minutes for a gate: %+v", sum)
	}
	// UA31 is 5 + 10 minutes from its landing to its gate, and UA41 is 5.
	if in := p.TaxiIn(m.Flights[4]); in != 15 {
		t.Errorf("UA31 is 15 minutes from its landing to its gate: %d", in)
	}
	if in := p.TaxiIn(m.Flights[6]); in != 5 {
		t.Errorf("UA41 is 5 minutes from its landing to its gate: %d", in)
	}
	// The pass worked each event 1 time, and worked again it changes
	// nothing.
	noRestart(t, p)
	unchanged(t, p, m, -1)
	// An aircraft that leaves at the minute that it comes in needs a gate
	// too. UA31 now comes in at 1200, when UA32 leaves. UA12 is 90 minutes
	// late and leaves at 1210: UA31 waits 10 minutes for its gate, and
	// UA32 leaves 10 minutes late.
	zero := gateWorld()
	retime(zero, "0031", 600, 720)
	q := BuildWith(zero, testDay, delays(map[string][2]int{"0012": {90, 90}, "0022": {45, 45}}), Options{Calm: true})
	if a, b := fates(q, zero)["31"], fates(q, zero)["32"]; a.GateWait != 10 || b.LateAircraft != 10 || b.DepDelay != 10 {
		t.Errorf("UA31 waits 10 minutes for a gate, and UA32 leaves 10 minutes late: %+v, %+v", a, b)
	}
	// A flight that is cancelled has no wait in the day's count.
	p.Update(m.Flights[4], cancelByOperations)
	if _, _, sum := p.Picture(); sum.GateWaits != 0 || sum.GateWaitMin != 0 {
		t.Errorf("UA31 is cancelled, and no flight waits for a gate: %+v", sum)
	}
	// With no airports, no flight waits.
	off := BuildWith(m, testDay, delays(map[string][2]int{"0012": {70, 70}, "0022": {45, 45}}), Options{Calm: true, NoAirports: true})
	if a := fates(off, m)["31"]; a.GateWait != 0 || a.ArrDelay != 0 {
		t.Errorf("with no airports UA31 does not wait: %+v", a)
	}
	if a := fates(off, m)["32"]; a.DepDelay != 0 {
		t.Errorf("with no airports UA32 leaves on time: %+v", a)
	}
}

// The desk sends an arrival to a remote stand when it has waited 60
// minutes, and the arrivals take the gates in the order that they asked.
//
// UA12 leaves 130 minutes late, at 1250, and UA22 leaves 85 minutes late,
// at 1255. UA31 comes in at 1140 and UA41 at 1230, and both wait. At 1240
// UA31 has waited 60 minutes: it goes to a remote stand, and its aircraft
// holds no gate. A bus takes 15 minutes from the stand, and its passengers
// are at the terminal at 1255, 75 minutes late. UA32 leaves 20 minutes
// after that, at 1315, 75 minutes late. UA41 takes the gate of N1 at 1250,
// after 20 minutes. Its aircraft needs 30 minutes on the ground, and UA42
// leaves at 1320, 10 minutes late.
//
// The pass does not work UA32 at 1200, when its aircraft waits for a gate:
// it works it 1 time, at 1315, and does not begin again. Until 26 December
// 2026 a remote stand had no minutes of its own, and UA32 left at 1300.
func TestTheDeskSendsAnArrivalToARemoteStand(t *testing.T) {
	m := gateWorld()
	p := BuildWith(m, testDay, delays(map[string][2]int{"0012": {130, 130}, "0022": {85, 85}}), Options{Calm: true})
	got := fates(p, m)
	if a := got["31"]; a.GateWait != 60 || !a.Remote || a.Bus != 15 || a.ArrDelay != 75 || a.GateSize != 0 {
		t.Errorf("UA31 waits 60 minutes, goes to a remote stand and is 15 minutes on the bus: %+v", a)
	}
	if a := got["32"]; a.LateAircraft != 75 || a.DepDelay != 75 || a.ArrDelay != 75 {
		t.Errorf("UA32 leaves 75 minutes late for its aircraft: %+v", a)
	}
	if a := got["41"]; a.GateWait != 20 || a.Remote || a.Bus != 0 || a.ArrDelay != 20 || a.GateSize != GateNarrow {
		t.Errorf("UA41 waits 20 minutes for the gate of N1: %+v", a)
	}
	if a := got["42"]; a.LateAircraft != 10 || a.DepDelay != 10 {
		t.Errorf("UA42 leaves 10 minutes late for its aircraft: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.GateWaits != 2 || sum.GateWaitMin != 80 {
		t.Errorf("2 flights wait 80 minutes for a gate: %+v", sum)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)

	// A gate that is free at the minute that the desk would send the
	// arrival away is taken. UA12 leaves 120 minutes late, at 1240, when
	// UA31 has waited 60 minutes: UA31 takes that gate, and UA41 waits on
	// for the gate of N2 at 1255, 25 minutes. 1 gate is 1 arrival's.
	p = BuildWith(m, testDay, delays(map[string][2]int{"0012": {120, 120}, "0022": {85, 85}}), Options{Calm: true})
	got = fates(p, m)
	if a := got["31"]; a.GateWait != 60 || a.Remote {
		t.Errorf("UA31 takes the gate of N1 after 60 minutes: %+v", a)
	}
	if a := got["41"]; a.GateWait != 25 || a.Remote {
		t.Errorf("UA41 waits 25 minutes for the gate of N2: %+v", a)
	}
	// 1 minute later the gate is not free at that minute. UA31 goes to a
	// remote stand after the same 60 minutes, and UA41 has the gate of N1
	// at 1241, after 11.
	p.Update(m.Flights[1], func(pf *Flight) { pf.Own = 121 })
	p.Replan(m, "UA", "N1", -1)
	p.Surface(m, -1)
	got = fates(p, m)
	if a := got["31"]; a.GateWait != 60 || !a.Remote {
		t.Errorf("UA31 goes to a remote stand after 60 minutes: %+v", a)
	}
	if a := got["41"]; a.GateWait != 11 || a.Remote {
		t.Errorf("UA41 waits 11 minutes for the gate of N1: %+v", a)
	}

	// An aircraft at a remote stand holds no gate, also when its flight has
	// landed. N6 comes in at 1312, and its next leg leaves at 1320. UA12
	// leaves at 1250, UA22 at 1325 and UA32 at 1335. UA31 goes to a remote
	// stand at 1240, and UA41 has the gate of N1 at 1250: UA42 leaves at
	// 1320. UA61 finds N2 and N4 at the 2 gates, and has the gate of N4 at
	// 1320, after 8 minutes. At 1245 UA31 and UA41 have landed. The
	// airports worked again then change nothing: if N3 held a gate from
	// 1240, UA61 would wait for the gate of N2, to 1325.
	m = gateWorld(gateLeg("0061", "FFF", "HUB", 672, 792, "N6"), gateLeg("0062", "HUB", "FFF", 800, 920, "N6"))
	p = BuildWith(m, testDay, delays(map[string][2]int{"0012": {130, 130}, "0022": {115, 115}, "0032": {95, 95}}), Options{Calm: true})
	got = fates(p, m)
	if a := got["31"]; a.GateWait != 60 || !a.Remote {
		t.Errorf("UA31 goes to a remote stand: %+v", a)
	}
	if a := got["61"]; a.GateWait != 8 || a.Remote {
		t.Errorf("UA61 waits 8 minutes for the gate of N4: %+v", a)
	}
	unchanged(t, p, m, 765)
}

// A tug takes an aircraft off its gate when it has stood there 180
// minutes. UA12 is cancelled, and N1 stays at the gate that it took at
// 1000. UA22 leaves 100 minutes late, at 1310. UA31 waits from 1140 and
// goes to a remote stand at 1240. UA41 waits from 1230. At 1300 the tug
// takes N1 off, and UA41 has the gate after 30 minutes. UA42 leaves at
// 1330, 20 minutes late.
func TestATugTakesAnAircraftOffItsGate(t *testing.T) {
	m := gateWorld()
	p := BuildWith(m, testDay, delays(map[string][2]int{"0022": {100, 100}}), Options{Calm: true, Cancel: map[string]string{Key(m.Flights[1]): "cancelled by operations"}})
	got := fates(p, m)
	if a := got["31"]; a.GateWait != 60 || !a.Remote {
		t.Errorf("UA31 goes to a remote stand after 60 minutes: %+v", a)
	}
	if a := got["41"]; a.GateWait != 30 || a.Remote || a.ArrDelay != 30 {
		t.Errorf("UA41 has the gate of N1 when the tug takes it off, after 30 minutes: %+v", a)
	}
	if a := got["42"]; a.LateAircraft != 20 || a.DepDelay != 20 {
		t.Errorf("UA42 leaves 20 minutes late for its aircraft: %+v", a)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)

	// The tug comes for an aircraft that is still at its gate, and for no
	// other. On a day with each flight on time, 3 more aircraft come in at
	// 1315, 1325 and 1335. The next legs of the first 2 are cancelled, and
	// they hold the 2 gates. UA81 waits from 1335. N2 took its gate at 1050
	// and left at 1130: at 1350, 180 minutes after it came, no tug frees a
	// gate. UA81 goes to a remote stand at 1435.
	m = gateWorld(gateLeg("0061", "FFF", "HUB", 675, 795, "N6"), gateLeg("0062", "HUB", "FFF", 800, 920, "N6"),
		gateLeg("0071", "GGG", "HUB", 685, 805, "N7"), gateLeg("0072", "HUB", "GGG", 810, 930, "N7"),
		gateLeg("0081", "HHH", "HUB", 695, 815, "N8"), gateLeg("0082", "HUB", "HHH", 825, 945, "N8"))
	p = BuildWith(m, testDay, onTime, Options{Calm: true, Cancel: map[string]string{Key(m.Flights[9]): "cancelled by operations", Key(m.Flights[11]): "cancelled by operations"}})
	if n := p.Gates("UA", "HUB"); n != 2 {
		t.Fatalf("United has 1 aircraft at a gate at a time: %d gates, want 2", n)
	}
	if a := fates(p, m)["81"]; a.GateWait != 60 || !a.Remote {
		t.Errorf("UA81 waits 60 minutes and goes to a remote stand: %+v", a)
	}

	// A flight that has landed takes the gate that it had before the tug
	// frees a gate for another. UA42 is cancelled, and N4 holds its gate
	// from 1230 to 1530. UA62 leaves 150 minutes late, at 1550, and N6
	// holds the other gate from 1312. UA71 waits from 1322 and goes to a
	// remote stand. UA81 waits from 1440 and UA91 from 1455. The tug takes
	// N4 off at 1530: UA81 has that gate after 50 minutes. UA82 leaves 10
	// minutes later, and UA91 has that gate at 1540, after 45. At 1450 UA81
	// has landed, and UA91 has not. The airports worked again then change
	// nothing: the gate that the tug frees at 1530 is the gate of UA81, and
	// not of UA91.
	m = gateWorld(gateLeg("0061", "FFF", "HUB", 672, 792, "N6"), gateLeg("0062", "HUB", "FFF", 800, 920, "N6"),
		gateLeg("0071", "GGG", "HUB", 682, 802, "N7"), gateLeg("0072", "HUB", "GGG", 810, 930, "N7"),
		gateLeg("0081", "HHH", "HUB", 760, 880, "N8"), gateLeg("0082", "HUB", "HHH", 890, 1010, "N8"),
		gateLeg("0091", "III", "HUB", 775, 895, "N9"), gateLeg("0092", "HUB", "III", 900, 1020, "N9"))
	p = BuildWith(m, testDay, delays(map[string][2]int{"0062": {150, 150}}), Options{Calm: true, Cancel: map[string]string{Key(m.Flights[7]): "cancelled by operations"}})
	got = fates(p, m)
	if a := got["71"]; a.GateWait != 60 || !a.Remote {
		t.Errorf("UA71 goes to a remote stand: %+v", a)
	}
	if a, b := got["81"], got["91"]; a.GateWait != 50 || a.Remote || b.GateWait != 45 || b.Remote {
		t.Errorf("UA81 waits 50 minutes for the gate of N4, and UA91 waits 45 for the gate of N8: %+v, %+v", a, b)
	}
	unchanged(t, p, m, 890)
}

// A flight that has landed keeps its wait for a gate, and takes its gate
// at the minute that it had.
//
// The day is the day of the wait: UA31 comes in at 1140 and has the gate
// of N1 at 1150. At 1140 UA12 is delayed 10 minutes more, to 1200. UA31
// has asked, and keeps its 10 minutes. When UA12 is delayed at 1139,
// before UA31 comes in, UA31 waits 20 minutes, and UA32 leaves 20 minutes
// late.
func TestAFlightThatHasLandedKeepsItsWaitForAGate(t *testing.T) {
	late := delays(map[string][2]int{"0012": {70, 70}, "0022": {45, 45}})
	for now, want := range map[int]int{700: 10, 699: 20} {
		m := gateWorld()
		p := BuildWith(m, testDay, late, Options{Calm: true})
		// The flights that have left by the present have left.
		for _, f := range m.Flights {
			if f.DepMin+p.Of(f).DepDelay <= now {
				p.Depart(f, now)
			}
		}
		p.Update(m.Flights[1], func(pf *Flight) { pf.Own = 80 })
		p.Replan(m, "UA", "N1", now)
		p.Surface(m, now)
		got := fates(p, m)
		if a := got["12"]; a.DepDelay != 80 {
			t.Fatalf("at %d UA12 leaves 80 minutes late: %+v", now, a)
		}
		if a := got["31"]; a.GateWait != want || a.ArrDelay != want {
			t.Errorf("UA12 is delayed at %d: UA31 waits %d minutes: %+v", now, want, a)
		}
		if a := got["32"]; a.LateAircraft != want || a.DepDelay != want {
			t.Errorf("UA12 is delayed at %d: UA32 leaves %d minutes late: %+v", now, want, a)
		}
		unchanged(t, p, m, now)
	}
	// The flight takes its gate at the minute that it had, and not at the
	// minute that it asked. N5 is at a gate from 1100 to 1140 with N2, so
	// United has 3 gates. UA12 leaves at 1150, UA22 at 1230 and UA52 at
	// 1320: UA31 comes in at 1140 and waits 10 minutes for the gate of N1.
	// UA41 now comes in at 1145, behind it. At 1140 UA52 is put back to
	// 1142. UA31 has asked and keeps its wait to 1150. The gate of N5 is
	// free at 1142, and UA41 takes it at 1145 with no wait.
	m := gateWorld(gateLeg("0051", "EEE", "HUB", 540, 660, "N5"), gateLeg("0052", "HUB", "EEE", 700, 820, "N5"))
	retime(m, "0041", 585, 705)
	p := BuildWith(m, testDay, delays(map[string][2]int{"0012": {70, 70}, "0022": {60, 60}, "0052": {100, 100}}), Options{Calm: true})
	if n := p.Gates("UA", "HUB"); n != 3 {
		t.Fatalf("United has 2 aircraft at a gate at 1 time: %d gates, want 3", n)
	}
	if a, b := fates(p, m)["31"], fates(p, m)["41"]; a.GateWait != 10 || b.GateWait != 25 {
		t.Fatalf("UA31 waits 10 minutes and UA41 waits 25: %+v, %+v", a, b)
	}
	p.Update(m.Flights[9], func(pf *Flight) { pf.Own = 2 })
	p.Replan(m, "UA", "N5", 700)
	p.Surface(m, 700)
	if a := fates(p, m)["52"]; a.DepDelay != 2 {
		t.Fatalf("UA52 leaves at 1142: %+v", a)
	}
	if a, b := fates(p, m)["31"], fates(p, m)["41"]; a.GateWait != 10 || b.GateWait != 0 {
		t.Errorf("UA31 keeps its 10 minutes, and UA41 has a gate at once: %+v, %+v", a, b)
	}
}

// The waits for a gate stay through a restart: a plan that is saved and
// put back has them, and its airports worked again change nothing.
func TestTheWaitsForAGateStayThroughARestart(t *testing.T) {
	m := gateWorld()
	p := BuildWith(m, testDay, delays(map[string][2]int{"0012": {130, 130}, "0022": {85, 85}}), Options{Calm: true})
	was := fates(p, m)
	st := p.Snapshot(m)
	fresh := BuildWith(m, testDay, onTime, Options{Calm: true})
	if a := fates(fresh, m)["31"]; a.GateWait != 0 {
		t.Fatalf("a day with no delay has no wait: %+v", a)
	}
	if err := fresh.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	if a := fates(fresh, m)["31"]; a.GateWait != 60 || !a.Remote || a.Bus != 15 || a.ArrDelay != 75 {
		t.Errorf("the plan put back has UA31 at a remote stand after 60 minutes, and 15 on the bus: %+v", a)
	}
	if changed := fresh.Surface(m, 0); len(changed) != 0 {
		t.Errorf("the airports of the plan put back changed %v", changed)
	}
	for n, a := range fates(fresh, m) {
		if a != was[n] {
			t.Errorf("UA%s is %+v after the restart, and was %+v", n, a, was[n])
		}
	}
	if _, _, sum := fresh.Picture(); sum.GateWaits != 2 || sum.GateWaitMin != 80 {
		t.Errorf("the plan put back has 2 flights that wait 80 minutes: %+v", sum)
	}
}

// A flight that is put back and is cancelled again goes back as it was,
// with its wait for a gate. UA31 waits 10 minutes. A seat cancels it, and
// then asks for it back with less notice than the plan takes: the flight
// stays cancelled, and has the wait that it had.
func TestAFlightThatIsNotPutBackKeepsItsWaitForAGate(t *testing.T) {
	m := gateWorld()
	p := BuildWith(m, testDay, delays(map[string][2]int{"0012": {70, 70}, "0022": {45, 45}}), Options{Calm: true})
	p.Update(m.Flights[4], cancelByOperations)
	was := p.Of(m.Flights[4])
	if was.GateWait != 10 {
		t.Fatalf("UA31 had its wait when it was cancelled: %+v", was)
	}
	if _, err := p.Reinstate(m, m.Flights[4], 0, 570, 60); err == nil {
		t.Fatal("UA31 leaves at 0940, and is put back at 0930 with 60 minutes of notice")
	}
	if a := p.Of(m.Flights[4]); a != was {
		t.Errorf("UA31 was %+v and is %+v", was, a)
	}
	// Put back in time, it flies and waits its 10 minutes again.
	if _, err := p.Reinstate(m, m.Flights[4], 0, 500, 60); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(m.Flights[4]); a.Cancelled || a.GateWait != 10 || a.ArrDelay != 10 {
		t.Errorf("UA31 flies again and waits 10 minutes: %+v", a)
	}
}

// The record of a recorded day has its waits in its times, and the plan
// adds none. The count of the gates is no less than the most aircraft
// that the record has at a gate at 1 time.
//
// In the record UA12 left at 1150 and UA22 at 1215, and UA31 was at its
// gate at 1140: 3 aircraft were at a gate, where the schedule has 1. The
// record gives United 4 gates. The day as built is the record, and UA31
// does not wait. With the 2 gates of the schedule it would wait 10
// minutes, as in the test of the wait.
//
// A second record has each flight on time: 1 aircraft at a time, and 2
// gates. A seat delays UA12 by 70 minutes and UA22 by 45. UA31 then waits
// 10 minutes and is at its gate 10 minutes later than the record has it,
// and UA32 leaves 10 minutes later.
func TestARecordedDayHasItsGates(t *testing.T) {
	m := gateWorld()
	m.Replay = &world.Replay{Date: testDay}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
	}
	m.Flights[1].Actual = &world.Actual{DepDelay: 70, ArrDelay: 70}
	m.Flights[3].Actual = &world.Actual{DepDelay: 45, ArrDelay: 45}
	p := BuildWith(m, testDay, nil, Options{})
	if n := p.Gates("UA", "HUB"); n != 4 {
		t.Errorf("the record has 3 aircraft at a gate at 1 time: %d gates, want 4", n)
	}
	for n, a := range fates(p, m) {
		if a.GateWait != 0 || a.LateAircraft != 0 {
			t.Errorf("UA%s is as recorded: %+v", n, a)
		}
	}
	if a := fates(p, m)["31"]; a.ArrDelay != 0 {
		t.Errorf("UA31 is at its gate at 1140, as recorded: %+v", a)
	}
	unchanged(t, p, m, -1)
	delay := func(i, minutes int, tail string) {
		p.Update(m.Flights[i], func(pf *Flight) { pf.Own += minutes })
		p.Replan(m, "UA", tail, -1)
	}

	m = gateWorld()
	m.Replay = &world.Replay{Date: testDay}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
	}
	p = BuildWith(m, testDay, nil, Options{})
	if n := p.Gates("UA", "HUB"); n != 2 {
		t.Errorf("the record has 1 aircraft at a gate at 1 time: %d gates, want 2", n)
	}
	delay(1, 70, "N1")
	delay(3, 45, "N2")
	p.Surface(m, -1)
	got := fates(p, m)
	if a := got["31"]; a.GateWait != 10 || a.ArrDelay != 10 {
		t.Errorf("UA31 waits 10 minutes and is 10 minutes later than the record: %+v", a)
	}
	if a := got["32"]; a.LateAircraft != 10 || a.DepDelay != 10 {
		t.Errorf("UA32 leaves 10 minutes later than the record: %+v", a)
	}
	unchanged(t, p, m, -1)

	// An aircraft that the record has leave before it comes in holds no
	// gate. In a third record N1 is at a gate from 1155 to 1205 and N2 from
	// 1158 to 1208: 2 at a time, and 3 gates. UA32 left at 1150, and UA31
	// was at its gate at 1220: the airline flew UA32 with another aircraft.
	// If N3 held a gate from 1220 to 1150, the count of the aircraft at a
	// gate would be 1 less from 1150, and the record would give 2 gates.
	m = gateWorld()
	m.Replay = &world.Replay{Date: testDay}
	for i, d := range [][2]int{{0, 115}, {85, 85}, {0, 68}, {38, 38}, {0, 40}, {-10, -10}, {0, 0}, {0, 0}} {
		m.Flights[i].Actual = &world.Actual{DepDelay: d[0], ArrDelay: d[1]}
	}
	p = BuildWith(m, testDay, nil, Options{})
	if n := p.Gates("UA", "HUB"); n != 3 {
		t.Errorf("the record has N1 and N2 at a gate together: %d gates, want 3", n)
	}
	for n, a := range fates(p, m) {
		if a.GateWait != 0 || a.LateAircraft != 0 {
			t.Errorf("UA%s is as recorded: %+v", n, a)
		}
	}
	// A leg that the record cancels holds no gate, and no aircraft holds a
	// gate for it. In a fourth record UA12 and UA31 are cancelled. UA21 is
	// at its gate at 1030, 10 minutes before UA12 was to leave, and UA41 at
	// 1155, 5 minutes before UA32 leaves. N2 and N4 are the aircraft at a
	// gate, 1 at a time: 2 gates.
	m = gateWorld()
	m.Replay = &world.Replay{Date: testDay}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
	}
	m.Flights[1].Actual = &world.Actual{Cancelled: true, CancelCode: "A"}
	m.Flights[4].Actual = &world.Actual{Cancelled: true, CancelCode: "A"}
	m.Flights[2].Actual = &world.Actual{ArrDelay: -20}
	m.Flights[6].Actual = &world.Actual{ArrDelay: -35}
	if n := BuildWith(m, testDay, nil, Options{}).Gates("UA", "HUB"); n != 2 {
		t.Errorf("the record cancels UA12 and UA31, and N1 and N3 hold no gate: %d gates, want 2", n)
	}
	// The count is no less than the schedule's own. UA21 is now to come in
	// at 1020, when N1 is at its gate: the schedule has 2 aircraft at a
	// time, and 3 gates. In the record UA12 left at 1015, and 1 aircraft
	// was at a gate at a time.
	m = gateWorld()
	retime(m, "0021", 500, 620)
	m.Replay = &world.Replay{Date: testDay}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
	}
	m.Flights[1].Actual = &world.Actual{DepDelay: -25, ArrDelay: -25}
	if n := BuildWith(m, testDay, nil, Options{}).Gates("UA", "HUB"); n != 3 {
		t.Errorf("the schedule has 2 aircraft at a gate at 1 time: %d gates, want 3", n)
	}
}

// The wait for a gate is not in the minute at which a flight lands. The
// world is the world of the night rules, with 2 gates of United at Santa
// Ana, as in the test of the flight that lands at another airport. UA3 is
// 54 minutes late and lands at 2329, in the airport's 30 minutes for a
// late flight. N21 and N23 hold the 2 gates, and UA24 leaves at 2344: UA3
// waits 10 minutes for its gate. It is at its gate at 2344, and it landed
// at 2329: the night rule does not stop it, before it leaves Denver or
// when it is in the air.
func TestTheWaitForAGateIsNotInTheMinuteOfTheLanding(t *testing.T) {
	m := nightWorld()
	retime(m, "0004", 500, 620)
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "738"}
	}
	m.Flights = append(m.Flights, leg("0021", "DEN", "SNA", 220, 380, "N21"), leg("0022", "SNA", "DEN", 390, 510, "N21"),
		leg("0023", "DEN", "SNA", 232, 392, "N23"), leg("0024", "SNA", "DEN", 398, 518, "N23"))
	p := BuildWith(m, testDay, delays(map[string][2]int{"0003": {54, 54}, "0024": {66, 66}}),
		Options{Calm: true, Staff: &stubStaff{}, Taxi: nightTaxi, Cancel: map[string]string{Key(m.Flights[8]): "cancelled by operations"}})
	if a := fates(p, m)["3"]; a.Cancelled || a.Divert != "" || a.GateWait != 10 || a.ArrDelay != 64 {
		t.Fatalf("UA3 lands at 2329 and waits 10 minutes for a gate: %+v", a)
	}
	unchanged(t, p, m, -1)
	unchanged(t, p, m, 300)
	if a := fates(p, m)["3"]; a.Cancelled || a.Divert != "" || a.GateWait != 10 {
		t.Errorf("the night rule does not stop UA3: %+v", a)
	}
}

// 2 handoffs of a crew with another wait for a gate are not the same
// handoff: the line of the crew's next leg is worked again.
func TestAHandoffWithAnotherWaitForAGateIsAnotherHandoff(t *testing.T) {
	a, b := Handoff{In: 760, Gate: 10}, Handoff{In: 760, Gate: 4}
	if a.same(b) {
		t.Errorf("%+v and %+v are the same", a, b)
	}
	if !a.same(Handoff{In: 760, Gate: 10}) {
		t.Errorf("%+v is not the same as itself", a)
	}
}

// A flight that lands at another airport takes no gate at its own.
//
// The world is the world of the night rules, with UA4 out of Santa Ana 100
// minutes after UA3 comes in: N3 holds a gate there. 2 more aircraft come
// in before it, and their next legs are cancelled: they hold the 2 gates
// of United at Santa Ana. UA3 is 55 minutes late, the night rule closes
// Santa Ana to it, and a seat has it fly: it lands at Ontario. It does not
// wait for a gate at Santa Ana.
func TestAFlightThatLandsAtAnotherAirportTakesNoGate(t *testing.T) {
	m := nightWorld()
	retime(m, "0004", 500, 620)
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "738"}
	}
	m.Flights = append(m.Flights, leg("0021", "DEN", "SNA", 220, 380, "N21"), leg("0022", "SNA", "DEN", 390, 510, "N21"),
		leg("0023", "DEN", "SNA", 232, 392, "N23"), leg("0024", "SNA", "DEN", 398, 518, "N23"))
	cancel := map[string]string{Key(m.Flights[8]): "cancelled by operations", Key(m.Flights[10]): "cancelled by operations"}
	p := BuildWith(m, testDay, delays(map[string][2]int{"0003": {55, 55}}), Options{Calm: true, Staff: &stubStaff{}, Taxi: nightTaxi, Cancel: cancel})
	if n := p.Gates("UA", "SNA"); n != 2 {
		t.Fatalf("United has 1 aircraft at a gate of Santa Ana at a time: %d gates, want 2", n)
	}
	p.Update(m.Flights[1], func(pf *Flight) { pf.CurfewChoice = CurfewDivert })
	p.Surface(m, -1)
	if a := fates(p, m)["3"]; a.Divert != "ONT" || a.GateWait != 0 || a.Remote || a.ArrDelay != 55 {
		t.Errorf("UA3 lands at Ontario and waits for no gate: %+v", a)
	}
}

// crewGateWorld is a hub where 2 crews change aircraft, and 2 more
// aircraft that can hold its gates.
//
//	N1: UA11 AAA-HUB 0800-1000, UA12 HUB-CCC 1300-1500
//	N2: UA21 BBB-HUB 0900-1100, UA22 HUB-DDD 1145-1300
//	N8: UA81 EEE-HUB 0840-1040, UA82 HUB-EEE 1050-1250
//	N9: UA91 FFF-HUB 0852-1052, UA92 HUB-FFF 1058-1258
//
// The crew of N1 comes in first and N2 leaves first: the crew of UA11
// takes UA22, and the crew of UA21 takes UA12. N8 and N9 are of another
// type, and their crews stay with them. N1 is at a gate from 1000 to
// 1300, and no more than 1 of the others is at a gate with it: United has
// 3 gates at the hub.
func crewGateWorld() *world.Manifest {
	m := &world.Manifest{
		Carriers: []world.Carrier{{Designator: "UA", Hub: "HUB"}},
		Flights: []world.Flight{
			gateLeg("0011", "AAA", "HUB", 480, 600, "N1"), gateLeg("0012", "HUB", "CCC", 780, 900, "N1"),
			gateLeg("0021", "BBB", "HUB", 540, 660, "N2"), gateLeg("0022", "HUB", "DDD", 705, 780, "N2"),
			gateLeg("0081", "EEE", "HUB", 520, 640, "N8"), gateLeg("0082", "HUB", "EEE", 650, 770, "N8"),
			gateLeg("0091", "FFF", "HUB", 532, 652, "N9"), gateLeg("0092", "HUB", "FFF", 658, 778, "N9"),
		},
	}
	for i := 4; i < 8; i++ {
		m.Flights[i].Equipment = "320"
	}
	return m
}

// The desk decides about a late crew from the minute at which its flight
// lands, without that flight's wait for a gate, and the leg waits for the
// crew with that wait.
//
// UA11 is 150 minutes late and comes in at 1230. Its crew is to take UA22
// of 1145, and needs 40 minutes: it is 85 minutes late for it, which is
// no more than the 90 for which the desk waits. UA82 and UA92 are late
// too, and N8, N9 and N2 hold the 3 gates. UA82 leaves at 1240. UA11 has
// its gate then, after 10 minutes, and its crew is at N2 at 1320: UA22
// waits 95 minutes for it. The desk does not have each crew keep its
// aircraft, and calls no reserve, though the wait is longer than 90
// minutes. A decision from the wait would have UA22 leave at 1145 and
// free a gate, and UA11 would then not have waited.
//
// When UA82 and UA92 leave at 1335 and 1345, UA11 waits 60 minutes and
// goes to a remote stand at 1330. The bus has its crew at the terminal at
// 1345. The crew is at N2 at 1425, and UA22 waits 160 minutes. N1 needs
// 30 minutes on the ground, and UA12 leaves at 1415, 75 minutes late. The
// desk decides from the landing at 1230, without the wait and the bus: the
// crew is 85 minutes late. The pass does not work UA22 or UA12 while UA11
// waits for a gate: it does not begin again.
func TestTheDeskDecidesAboutALateCrewWithoutItsWaitForAGate(t *testing.T) {
	m := crewGateWorld()
	p := BuildWith(m, testDay, delays(map[string][2]int{"0011": {150, 150}, "0082": {110, 110}, "0092": {117, 117}}), Options{Calm: true})
	if n := p.Gates("UA", "HUB"); n != 3 {
		t.Fatalf("United has 2 aircraft at a gate of the hub at 1 time: %d gates, want 3", n)
	}
	if from, ok := p.CrewChange(m, m.Flights[3]); !ok || from.Number != "0011" {
		t.Fatalf("the crew of UA22 comes off UA11: %v %+v", ok, from)
	}
	got := fates(p, m)
	if a := got["11"]; a.GateWait != 10 || a.ArrDelay != 160 || a.DepDelay != 150 {
		t.Errorf("UA11 waits 10 minutes for a gate: %+v", a)
	}
	if a := got["22"]; a.LateCrew != 95 || a.DepDelay != 95 || a.Kept != "" || a.Reserve || a.Cancelled {
		t.Errorf("UA22 waits 95 minutes for its crew: %+v", a)
	}
	if a := got["12"]; a.LateAircraft != 10 || a.DepDelay != 10 || a.Kept != "" {
		t.Errorf("UA12 leaves 10 minutes late for its aircraft: %+v", a)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)

	p = BuildWith(m, testDay, delays(map[string][2]int{"0011": {150, 150}, "0082": {165, 165}, "0092": {167, 167}}), Options{Calm: true})
	got = fates(p, m)
	if a := got["11"]; a.GateWait != 60 || !a.Remote || a.Bus != 15 || a.ArrDelay != 225 {
		t.Errorf("UA11 goes to a remote stand after 60 minutes: %+v", a)
	}
	if a := got["22"]; a.LateCrew != 160 || a.DepDelay != 160 || a.Kept != "" || a.Reserve || a.Cancelled {
		t.Errorf("UA22 waits 160 minutes for its crew: %+v", a)
	}
	if a := got["12"]; a.LateAircraft != 75 || a.DepDelay != 75 {
		t.Errorf("UA12 leaves 75 minutes late for its aircraft: %+v", a)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)

	// A leg that a reserve flies does not wait for the crew that was to
	// come. UA11 is 180 minutes late and comes in at 1300, and a seat calls
	// a reserve for UA22: it leaves at 1315. UA82 and UA92 leave at 1320
	// and 1330, and N8, N9 and N2 hold the 3 gates at 1300. The pass works
	// UA22 at 1315, though the crew that was to take it waits for a gate.
	// UA11 has the gate of N2 then, after 15 minutes, and UA12 leaves 30
	// minutes after that, at 1345.
	p = BuildWith(m, testDay, delays(map[string][2]int{"0011": {180, 180}, "0082": {150, 150}, "0092": {152, 152}}), Options{Calm: true})
	p.Update(m.Flights[3], func(pf *Flight) { pf.ByHand = true })
	p.Replan(m, "UA", "N2", -1)
	p.Surface(m, -1)
	got = fates(p, m)
	if a := got["22"]; !a.Reserve || a.DepDelay != 90 || a.LateCrew != 0 || a.Kept != "" {
		t.Errorf("UA22 leaves 90 minutes late with a reserve: %+v", a)
	}
	if a := got["11"]; a.GateWait != 15 || a.Remote || a.ArrDelay != 195 {
		t.Errorf("UA11 has the gate of N2 after 15 minutes: %+v", a)
	}
	if a := got["12"]; a.LateAircraft != 45 || a.DepDelay != 45 {
		t.Errorf("UA12 leaves 45 minutes late for its aircraft: %+v", a)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)
}

// The pass works a leg that waited for an arrival, also when the day has
// not changed. UA11 now comes in at 1020, and UA31 at 1200, when UA32
// leaves: N3 has no time on the ground. UA12 leaves 142 minutes late, at
// 1302, and UA22 leaves 100 minutes late, at 1310. UA31 waits from 1200,
// and the desk sends it to a remote stand at 1300. The bus takes 15
// minutes, and UA32 leaves at 1315, 75 minutes late. UA12 asks for the
// runway for 1313, before UA32, and does not wait.
//
// The pass works the departures of a minute before the desk sends an
// arrival away at that minute. It does not work UA32 at 1300 while UA31
// waits, and works it when UA31 is at its stand, at the time that UA32
// then has. Until 26 December 2026 a remote stand had no minutes of its
// own: UA32 then left at 1300, a time before the event that the pass
// worked, and the pass began again. Worked again, the day does not
// change.
func TestTheAirportsWorkALegThatWaitedForAnArrival(t *testing.T) {
	m := gateWorld()
	retime(m, "0011", 500, 620)
	retime(m, "0031", 600, 720)
	p := BuildWith(m, testDay, delays(map[string][2]int{"0012": {142, 142}, "0022": {100, 100}}), Options{Calm: true})
	got := fates(p, m)
	if a := got["31"]; a.GateWait != 60 || !a.Remote {
		t.Errorf("UA31 goes to a remote stand after 60 minutes: %+v", a)
	}
	if a := got["32"]; a.LateAircraft != 75 || a.DepDelay != 75 || a.Queue != 0 {
		t.Errorf("UA32 leaves 75 minutes late: %+v", a)
	}
	if a := got["12"]; a.DepDelay != 142 || a.Queue != 0 || a.ArrDelay != 142 {
		t.Errorf("UA12 does not wait for the runway: %+v", a)
	}
	if a := got["41"]; a.GateWait != 32 {
		t.Errorf("UA41 has the gate of N1 at 1302, after 32 minutes: %+v", a)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)
}
