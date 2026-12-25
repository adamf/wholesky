package world

import (
	"fmt"
	"testing"
)

// A fleet has 1 spare for each 40 lines, and its aircraft in a heavy
// check are its lines x 21 / 730, to the nearest whole aircraft. 17 lines
// have 0.49 aircraft in a check and 18 have 0.52. 100 lines have 2.88,
// and US Airways' 340 lines of 2012 have 9.78.
func TestTheSparesAndTheHeavyChecksOfAFleet(t *testing.T) {
	for lines, want := range map[int][2]int{0: {0, 0}, 17: {0, 0}, 18: {0, 1}, 39: {0, 1}, 40: {1, 1}, 79: {1, 2}, 80: {2, 2}, 100: {2, 3}, 340: {8, 10}} {
		if spares, checks := SparesFor(lines); spares != want[0] || checks != want[1] {
			t.Errorf("%d lines: %d spares and %d in a heavy check, want %d and %d", lines, spares, checks, want[0], want[1])
		}
	}
}

// ZZ has 40 aircraft of the type 320 and 18 of the type AT7. YY has 5.
// The 320 fleet has 1 spare and 1 aircraft in a heavy check: 2 aircraft
// out of the lines. The AT7 fleet has 1, for its heavy check. YY has
// none. Each stands at the hub of its carrier.
func TestTheCompilerGivesAFleetItsAircraftOutOfTheLines(t *testing.T) {
	var flights []Flight
	add := func(carrier, eq string, seats, n int) {
		for i := 0; i < n; i++ {
			tail := fmt.Sprintf("W%s%s%03d", carrier, eq, i)
			flights = append(flights, Flight{Carrier: carrier, Equipment: eq, Seats: seats, Tail: tail}, Flight{Carrier: carrier, Equipment: eq, Seats: seats - 10, Tail: tail})
		}
	}
	add("ZZ", "320", 180, 40)
	add("ZZ", "AT7", 70, 18)
	add("YY", "320", 180, 5)
	got := planSpares(flights, map[string]string{"ZZ": "HUB", "YY": "OTH"})
	want := []Spare{
		{Carrier: "ZZ", Tail: "SZZ001", Equipment: "320", Seats: 180, At: "HUB", Checks: 1},
		{Carrier: "ZZ", Tail: "SZZ002", Equipment: "320", Seats: 180, At: "HUB", Checks: 1},
		{Carrier: "ZZ", Tail: "SZZ003", Equipment: "AT7", Seats: 70, At: "HUB", Checks: 1},
	}
	if len(got) != len(want) {
		t.Fatalf("%d aircraft out of the lines, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("aircraft %d is %+v, want %+v", i, got[i], want[i])
		}
	}
}

// A compiled world has the aircraft out of the lines of each fleet, each
// at its carrier's hub, and a mirror world has them under the mirror's
// carriers.
func TestACompiledWorldHasItsAircraftOutOfTheLines(t *testing.T) {
	m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Countries: []string{"United Kingdom", "France", "Germany"}, MaxCarriers: 6})
	if err != nil {
		t.Fatal(err)
	}
	lines := map[string]map[string]bool{}
	for _, f := range m.Flights {
		k := f.Carrier + "/" + f.Equipment
		if lines[k] == nil {
			lines[k] = map[string]bool{}
		}
		lines[k][f.Tail] = true
	}
	want := 0
	for _, tails := range lines {
		spares, checks := SparesFor(len(tails))
		want += spares + checks
	}
	if len(m.Spares) != want || want == 0 {
		t.Fatalf("the world has %d aircraft out of the lines, and its fleets give %d", len(m.Spares), want)
	}
	hubs := m.CarrierByCode()
	seen := map[string]bool{}
	for _, s := range m.Spares {
		if s.At != hubs[s.Carrier].Hub || seen[s.Tail] || lines[s.Carrier+"/"+s.Equipment][s.Tail] || s.Seats <= 0 {
			t.Errorf("the aircraft %+v: its carrier's hub is %s", s, hubs[s.Carrier].Hub)
		}
		seen[s.Tail] = true
	}
	first := m.Spares[0].Carrier
	Mirror(m, "Q", nil)
	if m.Spares[0].Carrier == first || m.CarrierByCode()[m.Spares[0].Carrier] == nil {
		t.Errorf("after the mirror the first aircraft out of the lines is of %s", m.Spares[0].Carrier)
	}
}
