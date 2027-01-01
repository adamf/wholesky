package sim

import (
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// A part of the simulator's world has the clock, the layouts and the
// seed of the world, and the flights that it was given. A simulator with
// no world gives a part with those flights and nothing more.
func TestAPartOfTheSimulatorsWorldHasItsClockAndItsLayouts(t *testing.T) {
	m := &world.Manifest{Clock: world.ClockLocal, Layouts: world.LayoutsByCarrier, Seed: 7,
		Carriers: []world.Carrier{{Designator: "XX"}}, Flights: make([]world.Flight, 3)}
	p := (&Sim{Manifest: m}).part(m.Flights[:1])
	if p.Clock != world.ClockLocal || p.Layouts != world.LayoutsByCarrier || p.Seed != 7 {
		t.Errorf("the part has the clock %q, the layouts %q and the seed %d", p.Clock, p.Layouts, p.Seed)
	}
	if len(p.Flights) != 1 || len(p.Carriers) != 0 || len(m.Flights) != 3 || len(m.Carriers) != 1 {
		t.Errorf("the part has %d flights and %d carriers, and the world %d and %d", len(p.Flights), len(p.Carriers), len(m.Flights), len(m.Carriers))
	}
	if q := (&Sim{}).part(m.Flights[:2]); q == nil || q.Clock != "" || len(q.Flights) != 2 {
		t.Errorf("the part of a simulator with no world is %+v", q)
	}
}
