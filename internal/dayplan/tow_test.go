package dayplan

import (
	"sort"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// flightNumbers is the numbers of some flights, in order.
func flightNumbers(fs []world.Flight) string {
	var out []string
	for _, f := range fs {
		out = append(out, strings.TrimLeft(f.Number, "0"))
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// A tug takes an aircraft off its gate for an arrival, and the departure
// of that aircraft leaves from a remote stand 15 minutes later.
//
// The day is that of the remote stand: UA12 leaves 130 minutes late, at
// 1250, and UA22 leaves 85 minutes late, at 1255. N1 and N2 hold the 2
// gates when UA31 comes in at 1140. By the desk's rule UA31 waits 60
// minutes and goes to a remote stand, and UA41 waits 20 minutes.
//
// The seat has a tug take N2 off its gate, so that the gate is free at
// 1140. UA31 has that gate at once, and UA32 leaves on time. UA22 leaves
// from the stand at 1310, 100 minutes late. UA41 has the gate that N3
// left, with no wait. When the gate is free at 1150, UA31 waits 10
// minutes, and UA32 leaves 10 minutes late for its aircraft.
func TestATugTakesAnAircraftOffItsGateForAnArrival(t *testing.T) {
	m := gateWorld()
	late := delays(map[string][2]int{"0012": {130, 130}, "0022": {85, 85}})
	p := BuildWith(m, testDay, late, Options{Calm: true})
	out1, out2, out4 := m.Flights[1], m.Flights[3], m.Flights[7]
	// The aircraft at the gates at 1140: N1 to 1250 and N2 to 1255.
	hs := p.GateHolders(m, "UA", "HUB", 700)
	if len(hs) != 2 || hs[0].Next.Number != "0012" || hs[0].Leaves != 770 || hs[1].Next.Number != "0022" || hs[1].Leaves != 775 || hs[0].Size != GateNarrow || hs[0].NoLeg || hs[1].NoLeg {
		t.Fatalf("N1 and N2 hold the gates at 1140: %+v", hs)
	}
	// N1 is at its gate from 1000 to 1250, and N2 from 1050 to 1255. UA41
	// has the gate of N1 at 1250, and N4 leaves it at 1320.
	for at, want := range map[int]int{599: 0, 600: 1, 649: 1, 650: 2, 769: 2, 770: 2, 774: 2, 775: 1, 799: 1, 800: 0} {
		if n := len(p.GateHolders(m, "UA", "HUB", at)); n != want {
			t.Errorf("at minute %d %d aircraft hold a gate, want %d", at, n, want)
		}
	}
	if n := len(p.GateHolders(m, "UA", "AAA", 700)) + len(p.GateHolders(m, "ZZ", "HUB", 700)); n != 0 {
		t.Errorf("%d aircraft hold a gate of another carrier or at another airport", n)
	}
	// The plan refuses a tow that frees no gate.
	for _, c := range []struct {
		f       world.Flight
		at, now int
		why     string
	}{
		{out1, 770, -1, "the flight leaves its gate before the tug has the aircraft off"},
		{m.Flights[6], 600, -1, "the aircraft of the flight holds no gate"},
		{out4, 700, -1, "the aircraft of the flight is not at a gate at that minute"},
		{out2, 649, -1, "the aircraft of the flight is not at a gate at that minute"},
		// N3 is at a remote stand from 1240, and UA32 leaves at 1315.
		{m.Flights[5], 780, -1, "the aircraft of the flight is not at a gate at that minute"},
		{out2, 700, 701, "the minute of the tow is before the present"},
		{world.Flight{Carrier: "ZZ", Number: "0001", From: "HUB"}, 700, -1, "the plan does not have the flight"},
	} {
		if _, err := p.Tow(m, c.f, c.at, c.now); err == nil || err.Error() != c.why {
			t.Errorf("a tow of UA%s at minute %d: %v, want %q", strings.TrimLeft(c.f.Number, "0"), c.at, err, c.why)
		}
	}
	if a := fates(p, m)["31"]; a.GateWait != 60 || !a.Remote {
		t.Fatalf("a tow that the plan refuses changes no flight: %+v", a)
	}
	changed, err := p.Tow(m, out2, 700, -1)
	if err != nil {
		t.Fatal(err)
	}
	if got := flightNumbers(changed); got != "22 31 32 41 42" {
		t.Errorf("the tow changed the flights %s, want 22 31 32 41 42", got)
	}
	got := fates(p, m)
	if a := got["22"]; a.TowAt != 700 || a.Stand != 15 || a.Own != 85 || a.DepDelay != 100 || a.ArrDelay != 100 {
		t.Errorf("UA22 leaves from the stand at 1310, 100 minutes late: %+v", a)
	}
	if a := got["31"]; a.GateWait != 0 || a.Remote || a.Bus != 0 || a.ArrDelay != 0 || a.GateSize != GateNarrow {
		t.Errorf("UA31 has the gate of N2 at once: %+v", a)
	}
	if a, b, c := got["32"], got["41"], got["42"]; a.DepDelay != 0 || b.GateWait != 0 || c.DepDelay != 0 {
		t.Errorf("UA32 leaves on time, UA41 does not wait and UA42 leaves on time: %+v, %+v, %+v", a, b, c)
	}
	if a := got["12"]; a.DepDelay != 130 || a.Stand != 0 || a.TowAt != 0 {
		t.Errorf("UA12 is as it was: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.GateWaits != 0 {
		t.Errorf("no flight waits for a gate: %+v", sum)
	}
	// N2 is at the stand: N1 and N3 hold the gates at 1140.
	if hs := p.GateHolders(m, "UA", "HUB", 700); len(hs) != 2 || hs[0].Next.Number != "0012" || hs[1].Next.Number != "0032" || hs[1].Leaves != 720 {
		t.Errorf("N1 and N3 hold the gates at 1140 after the tow: %+v", hs)
	}
	if _, err := p.Tow(m, out2, 705, -1); err == nil || err.Error() != "a tug has the aircraft off its gate at minute 700 already" {
		t.Errorf("a second tow of N2: %v", err)
	}
	// Worked again, before the tow, when N2 is at the stand and when UA22
	// has left, the day does not change.
	unchanged(t, p, m, -1)
	unchanged(t, p, m, 660)
	unchanged(t, p, m, 705)
	unchanged(t, p, m, 795)
	// A plan that is saved and put back has the tow.
	fresh := BuildWith(m, testDay, onTime, Options{Calm: true})
	if err := fresh.Restore(m, p.Snapshot(m)); err != nil {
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
	// A flight that is put back has no tow: a seat cancels UA22 and puts it
	// back at 0900. N2 holds its gate again, and UA31 waits as by the
	// desk's rule.
	p.Update(out2, cancelByOperations)
	p.Replan(m, "UA", "N2", 500)
	p.Surface(m, 500)
	if _, err := p.Reinstate(m, out2, 0, 540, 30); err != nil {
		t.Fatal(err)
	}
	if a, b := fates(p, m)["22"], fates(p, m)["31"]; a.TowAt != 0 || a.Stand != 0 || a.DepDelay != 85 || b.GateWait != 60 || !b.Remote {
		t.Errorf("UA22 is put back with no tow, and UA31 waits 60 minutes: %+v, %+v", a, b)
	}

	// The gate is free at 1150: UA31 waits 10 minutes. N2 has 1 leg more
	// here, UA23 from BBB at 1350, 20 minutes after UA22 is to come in. It
	// left 85 minutes late for its aircraft, and leaves 100 minutes late.
	m = gateWorld(gateLeg("0023", "BBB", "HUB", 830, 950, "N2"))
	q := BuildWith(m, testDay, late, Options{Calm: true})
	if a := fates(q, m)["23"]; a.LateAircraft != 85 || a.DepDelay != 85 {
		t.Fatalf("UA23 leaves 85 minutes late for its aircraft: %+v", a)
	}
	changed, err = q.Tow(m, out2, 710, 695)
	if err != nil {
		t.Fatal(err)
	}
	if got := flightNumbers(changed); got != "22 23 31 32 41 42" {
		t.Errorf("the tow changed the flights %s, want 22 23 31 32 41 42", got)
	}
	got = fates(q, m)
	if a := got["23"]; a.LateAircraft != 100 || a.DepDelay != 100 {
		t.Errorf("UA23 leaves 100 minutes late for its aircraft: %+v", a)
	}
	if a, b, c := got["31"], got["32"], got["22"]; a.GateWait != 10 || a.ArrDelay != 10 || b.LateAircraft != 10 || b.DepDelay != 10 || c.DepDelay != 100 || c.TowAt != 710 {
		t.Errorf("UA31 waits 10 minutes, UA32 leaves 10 minutes late and UA22 100: %+v, %+v, %+v", a, b, c)
	}
	unchanged(t, q, m, 695)

	// An aircraft whose next leg does not fly holds its gate until the tug
	// of 180 minutes. UA22 is cancelled, and N2 stands from 1050 to 1350:
	// UA31 waits 60 minutes for a gate and goes to a remote stand. A tow of
	// N2 for 1140 frees its gate, and no departure is later for it.
	r := BuildWith(m, testDay, late, Options{Calm: true, Cancel: map[string]string{Key(out2): "cancelled by operations"}})
	hs = r.GateHolders(m, "UA", "HUB", 700)
	if len(hs) != 2 || hs[1].Next.Number != "0022" || !hs[1].NoLeg || hs[1].Leaves != 830 {
		t.Fatalf("N2 holds its gate to 1350, with no leg to fly: %+v", hs)
	}
	if a := fates(r, m)["31"]; a.GateWait != 60 || !a.Remote {
		t.Fatalf("UA31 waits 60 minutes behind N1 and N2: %+v", a)
	}
	if _, err := r.Tow(m, out2, 831, -1); err == nil {
		t.Errorf("a tow of N2 at 1351, when the tug of 180 minutes has it off")
	}
	// The time of the leg that does not fly is no limit: a tug can take N2
	// at 1300, after the time that UA22 had.
	r2 := BuildWith(m, testDay, late, Options{Calm: true, Cancel: map[string]string{Key(out2): "cancelled by operations"}})
	if _, err := r2.Tow(m, out2, 780, -1); err != nil {
		t.Errorf("a tow of N2 at 1300: %v", err)
	}
	if _, err := r.Tow(m, out2, 700, -1); err != nil {
		t.Fatal(err)
	}
	got = fates(r, m)
	if a, b := got["31"], got["22"]; a.GateWait != 0 || a.Remote || !b.Cancelled || b.TowAt != 700 {
		t.Errorf("UA31 has the gate of N2 at once, and UA22 stays cancelled: %+v, %+v", a, b)
	}
	for _, n := range []string{"12", "32", "42"} {
		if a := got[n]; a.Stand != 0 || (n != "12" && a.DepDelay != 0) {
			t.Errorf("UA%s is not later for the tow: %+v", n, a)
		}
	}
	unchanged(t, r, m, -1)
	// An aircraft that did not come holds no gate. A seat cancels UA21, and
	// N2 is not at the hub: no tug takes it.
	c := BuildWith(m, testDay, late, Options{Calm: true})
	c.Update(m.Flights[2], cancelByOperations)
	c.Replan(m, "UA", "N2", -1)
	c.Surface(m, -1)
	if _, err := c.Tow(m, out2, 700, -1); err == nil || err.Error() != "the aircraft of the flight is not at a gate at that minute" {
		t.Errorf("a tow of N2, which did not come to the hub: %v", err)
	}
	// With no airports the plan has no gate and no tow.
	off := BuildWith(m, testDay, late, Options{Calm: true, NoAirports: true})
	if _, err := off.Tow(m, out2, 700, -1); err == nil || len(off.GateHolders(m, "UA", "HUB", 700)) != 0 {
		t.Errorf("a plan with no airports has a tow: %v", err)
	}
}
