package dayplan

import (
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// wideLeg is a flight of United on a Boeing 787-9 of 290 seats.
func wideLeg(n, from, to string, dep, arr int, tail string) world.Flight {
	return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "789", Seats: 290}
}

// sizeWorld is the world of the gates with 2 wide-body aircraft more:
//
//	W5: UA51 EEE-HUB 0700-1010, UA52 HUB-EEE 1110-1420
//	W6: UA61 FFF-HUB 0905-1215, UA62 HUB-FFF 1315-1625
//
// The 4 narrow-body aircraft are at a gate 1 at a time, and so are the 2
// wide-body aircraft: United has 2 narrow-body gates and 2 wide-body gates
// at the hub.
func sizeWorld() *world.Manifest {
	return gateWorld(wideLeg("0051", "EEE", "HUB", 420, 610, "W5"), wideLeg("0052", "HUB", "EEE", 670, 860, "W5"),
		wideLeg("0061", "FFF", "HUB", 545, 735, "W6"), wideLeg("0062", "HUB", "FFF", 795, 985, "W6"))
}

// An aircraft with 2 aisles needs a wide-body gate, and each other
// aircraft a narrow-body gate. A type that the reference table does not
// have is a wide-body from 250 seats.
func TestTheTypeOfAnAircraftGivesTheSizeOfItsGate(t *testing.T) {
	for _, c := range []struct {
		equipment string
		seats     int
		want      int
	}{
		{"789", 290, GateWide}, {"77W", 360, GateWide}, {"320", 180, GateNarrow}, {"321", 220, GateNarrow},
		{"73H", 174, GateNarrow}, {"E75", 76, GateNarrow}, {"AT7", 70, GateNarrow},
		// The table has the type, and the seats do not decide.
		{"789", 100, GateWide}, {"320", 300, GateNarrow},
		// The table does not have the type.
		{"ZZZ", 249, GateNarrow}, {"ZZZ", 250, GateWide}, {"", 0, GateNarrow},
	} {
		if got := GateSizeOf(c.equipment, c.seats); got != c.want {
			t.Errorf("a %q of %d seats: size %d, want %d", c.equipment, c.seats, got, c.want)
		}
	}
}

// The gates of a carrier at an airport are counted for each size: the most
// aircraft of the size at a gate at 1 time, and 1 more for each 10 of
// those or part of 10.
//
// In the world of the sizes, N1 is at a gate from 1000 to 1040 and W5 from
// 1010 to 1110: 2 aircraft at 1 time, and 1 of each size. United has 2
// gates of each size. Until 26 December 2026 it had 3 gates of no size.
//
// 11 narrow-body aircraft at a time and 1 wide-body aircraft have 13 and 2
// gates. A carrier with no wide-body aircraft has no wide-body gate.
func TestTheScheduleGivesACarrierItsGatesOfEachSize(t *testing.T) {
	m := sizeWorld()
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	if narrow, wide := p.GatesBySize("UA", "HUB"); narrow != 2 || wide != 2 || p.Gates("UA", "HUB") != 4 {
		t.Errorf("United has %d narrow-body gates and %d wide-body gates at the hub, %d in all, want 2, 2 and 4", narrow, wide, p.Gates("UA", "HUB"))
	}
	// On time, each aircraft has a gate of its own size and none waits.
	for n, want := range map[string]int{"11": GateNarrow, "21": GateNarrow, "31": GateNarrow, "41": GateNarrow, "51": GateWide, "61": GateWide, "12": 0, "52": 0} {
		if a := fates(p, m)[n]; a.GateSize != want || a.GateWait != 0 {
			t.Errorf("UA%s has a gate of size %d and no wait: %+v", n, want, a)
		}
	}
	if narrow, wide := BuildWith(gateWorld(), testDay, onTime, Options{Calm: true}).GatesBySize("UA", "HUB"); narrow != 2 || wide != 0 {
		t.Errorf("with no wide-body aircraft United has %d and %d gates, want 2 and 0", narrow, wide)
	}
	big := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "HUB"}}}
	for i := 1; i <= 11; i++ {
		out := "A" + pad(i)
		big.Flights = append(big.Flights, gateLeg(pad(10*i+1), out, "HUB", 480, 600, "N"+itoa(i)), gateLeg(pad(10*i+2), "HUB", out, 660+3*i, 780+3*i, "N"+itoa(i)))
	}
	big.Flights = append(big.Flights, wideLeg("0901", "WWW", "HUB", 400, 590, "W9"), wideLeg("0902", "HUB", "WWW", 700, 890, "W9"))
	if narrow, wide := BuildWith(big, testDay, onTime, Options{Calm: true}).GatesBySize("UA", "HUB"); narrow != 13 || wide != 2 {
		t.Errorf("11 narrow-body aircraft and 1 wide-body aircraft at a time: %d and %d gates, want 13 and 2", narrow, wide)
	}
	if narrow, wide := (*Plan)(nil).GatesBySize("UA", "HUB"); narrow != 0 || wide != 0 {
		t.Errorf("no plan has no gates: %d, %d", narrow, wide)
	}
}

// On a recorded day the count of the gates of a size is no less than the
// most aircraft of that size that the record has at a gate at 1 time.
//
// In the record UA52 left 70 minutes late, at 1220: W5 was at its gate to
// 1220, and W6 came to its gate at 1215. The record has 2 wide-body
// aircraft at a gate at 1 time, where the schedule has 1: United has 3
// wide-body gates, and the 2 narrow-body gates of its schedule. The day as
// built is the record, and no flight waits.
func TestARecordedDayHasItsGatesOfEachSize(t *testing.T) {
	m := sizeWorld()
	m.Replay = &world.Replay{Date: testDay}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
	}
	m.Flights[9].Actual = &world.Actual{DepDelay: 70, ArrDelay: 70}
	p := BuildWith(m, testDay, nil, Options{})
	if narrow, wide := p.GatesBySize("UA", "HUB"); narrow != 2 || wide != 3 {
		t.Errorf("the record gives United %d narrow-body gates and %d wide-body gates, want 2 and 3", narrow, wide)
	}
	for n, a := range fates(p, m) {
		if a.GateWait != 0 || a.Remote {
			t.Errorf("UA%s is as recorded: %+v", n, a)
		}
	}
	unchanged(t, p, m, -1)
}

// A wide-body aircraft takes a wide-body gate only. A smaller aircraft
// takes a narrow-body gate when one is free, and a wide-body gate when
// none is. A gate that an aircraft leaves goes to the first arrival that
// can take it, in the order that the arrivals asked.
//
// UA12 leaves 120 minutes late, at 1240, and UA22 leaves 85 minutes late,
// at 1255: N1 and N2 hold the 2 narrow-body gates. UA52 leaves 100 minutes
// late, at 1250: W5 holds a wide-body gate. UA32 has a delay of its own of
// 110 minutes, and leaves at 1350.
//
//	1140  UA31 comes in. No narrow-body gate is free, and it takes the
//	      second wide-body gate. N3 holds it to 1350.
//	1215  UA61 comes in with a wide-body aircraft. W5 and N3 hold the 2
//	      wide-body gates, and it waits.
//	1230  UA41 comes in, and waits behind UA61.
//	1240  UA12 leaves a narrow-body gate. UA61 asked first and cannot take
//	      it. UA41 takes it, after 10 minutes.
//	1250  UA52 leaves a wide-body gate, and UA61 takes it, after 35
//	      minutes.
//
// N4 needs 30 minutes on the ground and UA42 leaves on time, at 1310. W6
// is at its gate at 1250 and UA62 leaves at 1320, 5 minutes late. With
// gates of no size UA61 had the gate of 1240, after 25 minutes, and UA41
// the gate of 1250, after 20.
func TestAWideBodyAircraftWaitsForAWideBodyGate(t *testing.T) {
	m := sizeWorld()
	late := delays(map[string][2]int{"0012": {120, 120}, "0022": {85, 85}, "0052": {100, 100}, "0032": {110, 110}})
	p := BuildWith(m, testDay, late, Options{Calm: true})
	got := fates(p, m)
	if a := got["31"]; a.GateWait != 0 || a.GateSize != GateWide || a.ArrDelay != 0 {
		t.Errorf("UA31 takes a wide-body gate at once: %+v", a)
	}
	if a := got["61"]; a.GateWait != 35 || a.GateSize != GateWide || a.Remote || a.ArrDelay != 35 {
		t.Errorf("UA61 waits 35 minutes for a wide-body gate: %+v", a)
	}
	if a := got["41"]; a.GateWait != 10 || a.GateSize != GateNarrow || a.ArrDelay != 10 {
		t.Errorf("UA41 waits 10 minutes for a narrow-body gate: %+v", a)
	}
	if a := got["42"]; a.DepDelay != 0 {
		t.Errorf("UA42 leaves on time: %+v", a)
	}
	if a := got["62"]; a.LateAircraft != 5 || a.DepDelay != 5 {
		t.Errorf("UA62 leaves 5 minutes late for its aircraft: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.GateWaits != 2 || sum.GateWaitMin != 45 {
		t.Errorf("2 flights wait 45 minutes for a gate: %+v", sum)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)
	// At 1245 UA31, UA61 and UA41 have asked: each keeps its wait and the
	// gate that it had, and the airports worked again change nothing.
	unchanged(t, p, m, 765)

	// A smaller aircraft takes the narrow-body gate when both sizes are
	// free. UA22 leaves on time, at 1130: UA31 has a narrow-body gate at
	// 1140, and UA61 the second wide-body gate at 1215 with no wait.
	p = BuildWith(m, testDay, delays(map[string][2]int{"0012": {120, 120}, "0052": {100, 100}, "0032": {110, 110}}), Options{Calm: true})
	got = fates(p, m)
	if a := got["31"]; a.GateSize != GateNarrow || a.GateWait != 0 {
		t.Errorf("UA31 takes a narrow-body gate: %+v", a)
	}
	if a := got["61"]; a.GateSize != GateWide || a.GateWait != 0 {
		t.Errorf("UA61 takes a wide-body gate at once: %+v", a)
	}
}

// A state that was saved before a gate had a size has no size for the
// gate of a flight that has landed. The aircraft of such a flight holds a
// gate of its own size.
//
// The day is that of the aircraft at a remote stand, in the test of the
// remote stand: N6 comes in at 1312, finds N2 and N4 at the 2 gates, and
// has the gate of N4 at 1320, after 8 minutes. The state is taken at 1245,
// and each size in it is taken away. In the plan put back UA61 still waits
// its 8 minutes: N2 and N4 hold their gates.
func TestAStateWithNoSizesHasEachAircraftAtAGateOfItsSize(t *testing.T) {
	m := gateWorld(gateLeg("0061", "FFF", "HUB", 672, 792, "N6"), gateLeg("0062", "HUB", "FFF", 800, 920, "N6"))
	late := delays(map[string][2]int{"0012": {130, 130}, "0022": {115, 115}, "0032": {95, 95}})
	p := BuildWith(m, testDay, late, Options{Calm: true})
	if a := fates(p, m)["61"]; a.GateWait != 8 || a.GateSize != GateNarrow {
		t.Fatalf("UA61 waits 8 minutes for the gate of N4: %+v", a)
	}
	st := p.Snapshot(m)
	for k, f := range st.Flights {
		f.GateSize = 0
		st.Flights[k] = f
	}
	fresh := BuildWith(m, testDay, onTime, Options{Calm: true})
	if err := fresh.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	if changed := fresh.Surface(m, 765); len(changed) != 0 {
		t.Errorf("the airports of the plan put back changed %v", changed)
	}
	got := fates(fresh, m)
	if a := got["61"]; a.GateWait != 8 || a.GateSize != GateNarrow {
		t.Errorf("UA61 waits 8 minutes in the plan put back: %+v", a)
	}
	if a, b := got["21"], got["41"]; a.GateSize != GateNarrow || b.GateSize != GateNarrow {
		t.Errorf("N2 and N4 are at narrow-body gates in the plan put back: %+v, %+v", a, b)
	}
	if a := got["31"]; a.GateSize != 0 || !a.Remote {
		t.Errorf("N3 is at a remote stand and holds no gate: %+v", a)
	}
}

// A seat can have an arrival go to a remote stand at once when no gate is
// free, in place of the wait.
//
// The day is that of the remote stand: UA12 leaves at 1250 and UA22 at
// 1255. By the desk's rule UA31 waits from 1140 to 1240, goes to a remote
// stand, and its passengers are at the terminal at 1255, 75 minutes late.
// UA41 waits 20 minutes. The plan lists both for the seat: UA31 goes to a
// remote stand, and UA41 waits more than 15 minutes.
//
// With the seat's choice UA31 goes to a remote stand at 1140. The bus
// takes 15 minutes: it is 15 minutes late, and UA32 leaves 20 minutes
// after it, at 1215, 15 minutes late. UA41 waits its 20 minutes for the
// gate of N1. The choice to wait is the desk's rule.
func TestASeatSendsAnArrivalToARemoteStandAtOnce(t *testing.T) {
	m := gateWorld()
	late := delays(map[string][2]int{"0012": {130, 130}, "0022": {85, 85}})
	p := BuildWith(m, testDay, late, Options{Calm: true})
	if at := p.GateAt(m.Flights[4]); at != 700 {
		t.Errorf("UA31 asks for a gate at 1140: minute %d", at)
	}
	if w := p.GateWaiters(); len(w) != 2 || w[0].Number != "0031" || w[1].Number != "0041" {
		t.Errorf("the plan lists UA31 and UA41 for the seat: %v", w)
	}
	p.Update(m.Flights[4], func(pf *Flight) { pf.GateChoice = GateRemote })
	p.Surface(m, -1)
	got := fates(p, m)
	if a := got["31"]; a.GateWait != 0 || !a.Remote || a.Bus != 15 || a.ArrDelay != 15 || a.GateSize != 0 {
		t.Errorf("UA31 goes to a remote stand at once and is 15 minutes late: %+v", a)
	}
	if a := got["32"]; a.LateAircraft != 15 || a.DepDelay != 15 {
		t.Errorf("UA32 leaves 15 minutes late for its aircraft: %+v", a)
	}
	if a := got["41"]; a.GateWait != 20 || a.Remote || a.Bus != 0 {
		t.Errorf("UA41 waits 20 minutes for the gate of N1: %+v", a)
	}
	if at := p.GateAt(m.Flights[4]); at != 700 {
		t.Errorf("UA31 still asks for a gate at 1140: minute %d", at)
	}
	// UA31 is 5 + 15 minutes from its landing to the terminal.
	if in := p.TaxiIn(m.Flights[4]); in != 20 {
		t.Errorf("UA31 is 20 minutes from its landing to the terminal: %d", in)
	}
	if _, _, sum := p.Picture(); sum.GateWaits != 1 || sum.GateWaitMin != 20 {
		t.Errorf("1 flight waits 20 minutes for a gate: %+v", sum)
	}
	// The plan still lists both: UA31 is at a remote stand.
	if w := p.GateWaiters(); len(w) != 2 || w[0].Number != "0031" || w[1].Number != "0041" {
		t.Errorf("the plan lists UA31 and UA41 after the choice: %v", w)
	}
	unchanged(t, p, m, -1)
	// The line of N3 worked again has the bus in the delay of UA31.
	p.Replan(m, "UA", "N3", -1)
	p.Surface(m, -1)
	if a, b := fates(p, m)["31"], fates(p, m)["32"]; a.ArrDelay != 15 || a.Bus != 15 || b.DepDelay != 15 {
		t.Errorf("after the line is worked again UA31 is 15 minutes late and UA32 leaves 15 minutes late: %+v, %+v", a, b)
	}
	// At 1145 UA31 is at its stand, and keeps it.
	unchanged(t, p, m, 705)
	// A plan that is saved and put back has the choice and the stand.
	st := p.Snapshot(m)
	fresh := BuildWith(m, testDay, onTime, Options{Calm: true})
	if err := fresh.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	if changed := fresh.Surface(m, 0); len(changed) != 0 {
		t.Errorf("the airports of the plan put back changed %v", changed)
	}
	for n, a := range fates(fresh, m) {
		if a != got[n] {
			t.Errorf("UA%s is %+v after the restart, and was %+v", n, a, got[n])
		}
	}
	// The choice to wait is the desk's rule.
	p.Update(m.Flights[4], func(pf *Flight) { pf.GateChoice = GateWaits })
	p.Surface(m, -1)
	if a := fates(p, m)["31"]; a.GateWait != 60 || !a.Remote || a.Bus != 15 || a.ArrDelay != 75 {
		t.Errorf("UA31 waits 60 minutes with the choice to wait: %+v", a)
	}
	// A choice that comes when the flight has asked changes nothing: at
	// 1145 UA31 waits, and keeps its wait.
	p.Update(m.Flights[4], func(pf *Flight) { pf.GateChoice = GateRemote })
	if changed := p.Surface(m, 705); len(changed) != 0 {
		t.Errorf("a choice at 1145 changed %v", changed)
	}
	if a := fates(p, m)["31"]; a.GateWait != 60 || a.ArrDelay != 75 {
		t.Errorf("UA31 keeps its wait of 60 minutes: %+v", a)
	}

	// With no airports no aircraft takes a gate. The seat's choice sends no
	// flight to a remote stand, and the plan lists none.
	off := BuildWith(m, testDay, late, Options{Calm: true, NoAirports: true})
	off.Update(m.Flights[4], func(pf *Flight) { pf.GateChoice = GateRemote })
	off.Surface(m, -1)
	if a := fates(off, m)["31"]; a.Remote || a.Bus != 0 || a.GateSize != 0 || a.ArrDelay != 0 || len(off.GateWaiters()) != 0 {
		t.Errorf("with no airports UA31 goes to no remote stand: %+v, and the plan lists %v", a, off.GateWaiters())
	}

	// An arrival that finds a gate free takes it, whatever the choice.
	q := BuildWith(m, testDay, onTime, Options{Calm: true})
	q.Update(m.Flights[4], func(pf *Flight) { pf.GateChoice = GateRemote })
	q.Surface(m, -1)
	if a := fates(q, m)["31"]; a.Remote || a.Bus != 0 || a.GateSize != GateNarrow || a.ArrDelay != 0 {
		t.Errorf("UA31 finds a gate free and takes it: %+v", a)
	}
	if w := q.GateWaiters(); len(w) != 0 {
		t.Errorf("a day with no wait lists no flight: %v", w)
	}
	// The gates are then held: UA12 and UA22 get the delays of the test,
	// and UA31 has no wait that it keeps. It goes to a remote stand at
	// 1140, as the seat chose, and is 15 minutes late for the bus.
	for _, d := range []struct {
		leg, minutes int
		tail         string
	}{{1, 130, "N1"}, {3, 85, "N2"}} {
		q.Update(m.Flights[d.leg], func(pf *Flight) { pf.Own = d.minutes })
		q.Replan(m, "UA", d.tail, -1)
	}
	q.Surface(m, -1)
	if a, b := fates(q, m)["31"], fates(q, m)["32"]; a.GateWait != 0 || !a.Remote || a.Bus != 15 || a.ArrDelay != 15 || b.LateAircraft != 15 || b.DepDelay != 15 {
		t.Errorf("UA31 goes to a remote stand at once and is 15 minutes late, and UA32 leaves 15 minutes late: %+v, %+v", a, b)
	}
	// A wait of 15 minutes is not listed, and one of 16 is. UA12 leaves at
	// 1155 and then at 1156, and UA31 waits for its gate from 1140.
	for _, c := range [][2]int{{75, 0}, {76, 1}} {
		own, want := c[0], c[1]
		q = BuildWith(m, testDay, delays(map[string][2]int{"0012": {own, own}, "0022": {85, 85}}), Options{Calm: true})
		if a, w := fates(q, m)["31"], q.GateWaiters(); a.GateWait != own-60 || len(w) != want {
			t.Errorf("UA31 waits %d minutes: %+v, and the plan lists %d flights, want %d", own-60, a, len(w), want)
		}
	}
	// A flight that is cancelled is not listed: UA31, with its wait of 16
	// minutes.
	q.Update(m.Flights[4], cancelByOperations)
	q.Surface(m, -1)
	if w := q.GateWaiters(); len(w) != 0 {
		t.Errorf("a cancelled flight is listed: %v", w)
	}
}

// A flight that is put back has what the rules give it: no choice of a
// seat for its gate, and no stand.
//
// UA31 has the seat's choice of a remote stand, as in the test before, and
// a seat cancels it. Put back at 0900, it has the desk's rule: it waits 60
// minutes from 1140, goes to a remote stand, and is 75 minutes late.
func TestAFlightThatIsPutBackHasTheDesksRuleForItsGate(t *testing.T) {
	m := gateWorld()
	p := BuildWith(m, testDay, delays(map[string][2]int{"0012": {130, 130}, "0022": {85, 85}}), Options{Calm: true})
	p.Update(m.Flights[4], func(pf *Flight) { pf.GateChoice = GateRemote })
	p.Surface(m, -1)
	if a := fates(p, m)["31"]; a.Bus != 15 || a.GateWait != 0 {
		t.Fatalf("UA31 goes to a remote stand at once: %+v", a)
	}
	p.Update(m.Flights[4], cancelByOperations)
	p.Replan(m, "UA", "N3", 480)
	p.Surface(m, 480)
	if _, err := p.Reinstate(m, m.Flights[4], 0, 540, 30); err != nil {
		t.Fatal(err)
	}
	if a := fates(p, m)["31"]; a.Cancelled || a.GateChoice != "" || a.GateWait != 60 || !a.Remote || a.Bus != 15 || a.ArrDelay != 75 {
		t.Errorf("UA31 is put back with the desk's rule: %+v", a)
	}
	unchanged(t, p, m, 540)
}
