package world

import (
	"strings"
	"testing"
)

// A manifest with a day start and no clock is refused, with a message
// that says what to do. A manifest by the local clock has each flight in
// the day of its carrier: BB's day is from minute 540 to minute 1,980.
func TestAManifestSaysWhichClockItsDaysAreBy(t *testing.T) {
	utc := &Manifest{Carriers: []Carrier{{Designator: "AA"}}, Flights: []Flight{{Carrier: "AA", Number: "0001", From: "XAA", DepMin: 30, ArrMin: 90}}}
	if err := utc.CheckClock(); err != nil {
		t.Errorf("a manifest by the UTC clock: %v", err)
	}
	utc.Carriers[0].DayStart = 540
	err := utc.CheckClock()
	if err == nil || !strings.Contains(err.Error(), "carrier AA has day_start 540") || !strings.Contains(err.Error(), "worldc -clock local") {
		t.Errorf("a manifest with a day start and no clock: %v; want it refused, with the carrier, the day start and the command", err)
	}
	local := func(dep int) *Manifest {
		return &Manifest{Clock: ClockLocal, Carriers: []Carrier{{Designator: "BB", DayStart: 540}},
			Flights: []Flight{{Carrier: "BB", Number: "0001", From: "XBH", DepMin: dep, ArrMin: dep + 60}}}
	}
	for _, c := range []struct {
		dep int
		ok  bool
	}{{539, false}, {540, true}, {1979, true}, {1980, false}} {
		if err := local(c.dep).CheckClock(); (err == nil) != c.ok {
			t.Errorf("a flight of BB at minute %d, with the day from 540 to 1980: %v; want accepted: %v", c.dep, err, c.ok)
		}
	}
	m := local(600)
	m.Carriers[0].DayStart = 1440
	if err := m.CheckClock(); err == nil {
		t.Errorf("a day start of 1440 is accepted: it is not a minute of the UTC day")
	}
	m = local(600)
	m.Clock = "solar"
	if err := m.CheckClock(); err == nil || !strings.Contains(err.Error(), "solar") {
		t.Errorf("a clock that the simulator does not know: %v", err)
	}
}

// A flight that is moved to another carrier gets the minutes of that
// carrier's day. BB's day begins at minute 540. A flight at minute 300
// with its arrival at minute 420 is at minutes 1,740 and 1,860 of BB's
// day, and a flight at minute 2,000 is at minute 560. A flight at minute
// 540 and a flight at minute 1,979 stay.
func TestAFlightHasTheMinutesOfItsCarriersDay(t *testing.T) {
	m := &Manifest{Clock: ClockLocal, Carriers: []Carrier{{Designator: "BB", DayStart: 540}}, Flights: []Flight{
		{Carrier: "BB", Number: "0001", DepMin: 300, ArrMin: 420},
		{Carrier: "BB", Number: "0002", DepMin: 2000, ArrMin: 2100},
		{Carrier: "BB", Number: "0003", DepMin: 540, ArrMin: 600},
		{Carrier: "BB", Number: "0004", DepMin: 1979, ArrMin: 2050},
	}}
	if n := m.IntoCarrierDays(); n != 2 {
		t.Errorf("%d flights moved; want 2", n)
	}
	want := [][2]int{{1740, 1860}, {560, 660}, {540, 600}, {1979, 2050}}
	for i, f := range m.Flights {
		if f.DepMin != want[i][0] || f.ArrMin != want[i][1] {
			t.Errorf("flight %s is at minutes %d and %d; want %d and %d", f.Number, f.DepMin, f.ArrMin, want[i][0], want[i][1])
		}
	}
	if err := m.CheckClock(); err != nil {
		t.Errorf("after the move: %v", err)
	}
	// A manifest by the UTC clock is left as it is.
	u := &Manifest{Carriers: []Carrier{{Designator: "AA"}}, Flights: []Flight{{Carrier: "AA", DepMin: 1500, ArrMin: 1560}}}
	if n := u.IntoCarrierDays(); n != 0 || u.Flights[0].DepMin != 1500 {
		t.Errorf("a manifest by the UTC clock: %d flights moved, and the flight is at minute %d", n, u.Flights[0].DepMin)
	}
}
