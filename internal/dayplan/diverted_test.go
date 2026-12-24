package dayplan

import (
	"testing"
)

// The aircraft of a flight that lands at another airport is at that
// airport, in the list of aircraft and for the morning. UA3 is 55 minutes
// late, and the seat has it fly and land at Ontario. It leaves Denver at
// minute 295 and is at its gate at Ontario at minute 455.
//
// At minute 300 the list has N3 in the air to Ontario. At minute 500 it
// has N3 at Ontario since 455, and UA4 from Santa Ana as a leg that it
// cannot reach. The line of N3 begins at Denver: the day leaves N3 at
// Ontario, where that line does not begin, and the desk has it to send
// home. Until 24 December 2026 the list had N3 at Santa Ana, and the desk
// passed over an aircraft that the list and the morning had at 2 airports.
func TestTheAircraftOfADivertedFlightIsWhereItLanded(t *testing.T) {
	m := nightWorld()
	p := nightPlan(m, map[string][2]int{"0003": {55, 55}})
	p.Update(m.Flights[1], func(pf *Flight) { pf.CurfewChoice = CurfewDivert })
	p.Surface(m, -1)
	if a := p.Of(m.Flights[1]); a.Divert != "ONT" {
		t.Fatalf("UA3 lands at %q, want ONT: %+v", a.Divert, a)
	}
	tail := func(now int) Tail {
		t.Helper()
		for _, tl := range p.Fleet(m, "UA", now) {
			if tl.Tail == "N3" {
				return tl
			}
		}
		t.Fatal("the list has no N3")
		return Tail{}
	}
	if tl := tail(300); tl.At != "ONT" || !tl.Airborne || tl.Since != 455 {
		t.Errorf("at minute 300 the list has N3 as %+v, want in the air to ONT, in at 455", tl)
	}
	tl := tail(500)
	if tl.At != "ONT" || tl.Airborne || tl.Since != 455 || len(tl.Next) != 0 || len(tl.Stranded) != 1 || tl.Stranded[0].Number != "0004" {
		t.Errorf("at minute 500 the list has N3 as %+v, want at ONT since 455 with UA4 as a leg that it cannot reach", tl)
	}
	strays := p.Strays(m, "UA")
	if len(strays) != 1 || strays[0] != (Stray{Tail: "N3", At: "ONT", Line: "N3", Begins: "DEN"}) {
		t.Errorf("the day leaves %+v out of place, want N3 at ONT with its line beginning at DEN", strays)
	}
}
