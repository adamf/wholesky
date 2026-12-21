package sim

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/equipment"
)

// The staff and the overheads that the world does not model are the
// table's figure for a carrier of the kind at its haul, less what the
// world's models cost. The table is Form 41 for 2019: 11.24 cents for an
// equivalent seat-mile of a network carrier, 8.03 of a hybrid carrier and
// 5.34 of an ultra-low-cost carrier, at a haul of 1,152 miles. The
// figures here are worked by hand from it.
func TestTheRateForWhatTheWorldDoesNotModel(t *testing.T) {
	for _, c := range []struct {
		what           string
		model          equipment.Model
		haul, modelled float64
		want           float64
	}{
		// At the table's own haul the figure is the table's.
		{"a network carrier at 1,152 miles", equipment.Network, 1152, 8.48, 2.76},
		// A quarter of the haul is twice the cost for a seat-mile.
		{"a network carrier at 288 miles", equipment.Network, 288, 8.48, 14.00},
		// 4 times the haul is half: 4.015, and the models cost more.
		{"a hybrid carrier at 4,608 miles", equipment.LowCost, 4608, 5.00, 0},
		{"a hybrid carrier at 1,152 miles", equipment.LowCost, 1152, 6.03, 2.00},
		{"an ultra-low-cost carrier at 1,152 miles", equipment.UltraLowCost, 1152, 3.00, 2.34},
		{"a carrier with no flights", equipment.Network, 0, 0, 0},
	} {
		if got := overheadRate(c.model, c.haul, c.modelled); math.Abs(got-c.want) > 0.005 {
			t.Errorf("%s, with %.2f cents modelled: %.3f cents a seat-mile, want %.2f", c.what, c.modelled, got, c.want)
		}
	}
}

// A carrier's rate is set once, from its first day's plan. Its day is
// charged the rate for each seat-mile that it schedules, by the hour,
// and its scorecard has the line. The rate does not move when the
// carrier's other costs do, and a restart does not work it out again.
// Without the line a day of 4 large carriers ended with margins of 43 to
// 48 %: they paid for no staff but crews and handlers, and for no
// overheads.
func TestADayIsChargedForWhatTheWorldDoesNotModel(t *testing.T) {
	s := bootWorld(t, Options{EconomyStart: time.Date(2019, 6, 3, 0, 0, 0, 0, time.UTC), StateFile: filepath.Join(t.TempDir(), "state.json")})
	code := s.Manifest.Carriers[0].Designator
	w := seatWorld{s}
	before := w.scoreAt(code, dayEnd)
	if _, has := before.Costs["staff and overheads"]; has {
		t.Fatalf("the line is charged before the rate is set: %v", before.Costs)
	}
	s.setOverheads()
	s.econ.mu.Lock()
	rate, set := s.econ.overhead[code]
	s.econ.mu.Unlock()
	if !set {
		t.Fatalf("no rate was set for %s", code)
	}
	// The rate is the table's figure at the carrier's haul, less the
	// plan's cost: the test works both out again from the plan.
	p := s.costPlanOf(code)
	haul := p.seatMiles / float64(p.seats)
	modelled := float64(p.nonFuel) / p.seatMiles
	want := overheadRate(equipment.ModelOf(code), haul, modelled)
	if p.seats/p.flights < regionalSeats {
		want = 0
	}
	if math.Abs(rate-want) > 1e-9 {
		t.Fatalf("%s's rate is %.4f cents a seat-mile, want %.4f: a haul of %.0f miles and %.2f cents modelled", code, rate, want, haul, modelled)
	}
	t.Logf("%s (%s): haul %.0f miles, %.2f cents a seat-mile modelled without fuel, %.2f not modelled", code, equipment.ModelOf(code), haul, modelled, rate)
	if rate <= 0 {
		t.Skipf("the world's models cost %s as much as the table has: no line to check", code)
	}
	// A whole day is charged the rate for each seat-mile scheduled, and
	// half a day half of it.
	whole := w.scoreAt(code, dayEnd).Costs["staff and overheads"]
	if want := int64(math.Round(rate * p.seatMiles)); whole != want {
		t.Errorf("a day of %.0f seat-miles at %.4f cents is charged %d cents, want %d", p.seatMiles, rate, whole, want)
	}
	if half := w.scoreAt(code, 12*60).Costs["staff and overheads"]; math.Abs(float64(half)-float64(whole)/2) > 1 {
		t.Errorf("half a day is charged %d cents, and the day %d", half, whole)
	}
	// The carrier's costs other than fuel now come to the table's figure.
	after := w.scoreAt(code, dayEnd)
	if after.Cost-before.Cost != whole {
		t.Errorf("the day's cost rose by %d cents, and the line is %d", after.Cost-before.Cost, whole)
	}
	// The rate is set once: a second call leaves it, whatever the plan
	// now costs.
	s.econ.mu.Lock()
	s.econ.overhead[code] = rate + 1
	s.econ.mu.Unlock()
	s.setOverheads()
	s.econ.mu.Lock()
	again := s.econ.overhead[code]
	s.econ.mu.Unlock()
	if again != rate+1 {
		t.Errorf("a rate that was set was worked out again: %.4f, want %.4f", again, rate+1)
	}
	// It is in the world's state, and comes back from the state file.
	if st := s.snapshot(); st.Economy == nil || st.Economy.Overheads[code] != rate+1 {
		t.Fatalf("the state has no rate for %s: %+v", code, st.Economy)
	}
	if err := s.writeState(); err != nil {
		t.Fatal(err)
	}
	s.econ.mu.Lock()
	s.econ.overhead = nil
	s.econ.mu.Unlock()
	s.restoreState(context.Background())
	s.econ.mu.Lock()
	back := s.econ.overhead[code]
	s.econ.mu.Unlock()
	if back != rate+1 {
		t.Errorf("after a restore %s's rate is %.4f, want %.4f", code, back, rate+1)
	}
}
