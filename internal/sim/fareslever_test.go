package sim

import (
	"math"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The fares lever as the world has it, for a caller that is not the
// seats' server: the desk of the autopilot, or a test. United flies 3
// markets from Chicago: Denver, Boston and Los Angeles. The fares of the
// 3 are 1, 1 and 1 over the filing.
//
// A lever with 1 end of a market is refused, and the 3 fares stay: until
// 31 December 2026 it moved the 3 to 0.9. A multiplier that is not 0 and
// not from 0.1 to 10 is refused: -1 restored the filing, and 1000 was
// taken as 10. A market that United does not fly is refused, and no
// multiplier is filed for it.
//
// 0.9 for Denver gives 0.9, 1, 1. Then 0.8 for each market gives 0.72,
// 0.8, 0.8: the multiplier of a market stands over the carrier's. Then 0
// for Denver gives 0.8, 0.8, 0.8, and 0 for each market 1, 1, 1.
func TestTheFaresLeverNeedsTheTwoEndsOfAMarket(t *testing.T) {
	leg := func(n, from, to string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: 600, ArrMin: 720, Equipment: "738", Seats: 160}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "ORD", "DEN"), leg("0002", "DEN", "ORD"), leg("0003", "ORD", "BOS"), leg("0005", "LAX", "ORD"),
	}}
	s := &Sim{Manifest: m, tariff: tariff.FromManifest(m), Flights: map[string][]world.Flight{"UA": m.Flights}}
	w := seatWorld{s}
	fares := func() [3]float64 {
		return [3]float64{s.tariff.EffectiveMultiplier("UA", "ORD", "DEN"), s.tariff.EffectiveMultiplier("UA", "BOS", "ORD"), s.tariff.EffectiveMultiplier("UA", "ORD", "LAX")}
	}
	steps := []struct {
		a       airline.Action
		refused string
		result  string
		want    [3]float64
	}{
		{airline.Action{Multiplier: 0.9, From: "ORD"}, "a market has 2 ends: from and to. The lever with neither moves the fares of each market of UA", "", [3]float64{1, 1, 1}},
		{airline.Action{Multiplier: 0.9, To: "DEN"}, "a market has 2 ends: from and to. The lever with neither moves the fares of each market of UA", "", [3]float64{1, 1, 1}},
		{airline.Action{Multiplier: -1}, "a multiplier of -1 is not allowed: it is 0, which restores the filing, or from 0.1 to 10", "", [3]float64{1, 1, 1}},
		{airline.Action{Multiplier: 0.09}, "a multiplier of 0.09 is not allowed: it is 0, which restores the filing, or from 0.1 to 10", "", [3]float64{1, 1, 1}},
		{airline.Action{Multiplier: 10.5, From: "ORD", To: "DEN"}, "a multiplier of 10.5 is not allowed: it is 0, which restores the filing, or from 0.1 to 10", "", [3]float64{1, 1, 1}},
		{airline.Action{Multiplier: math.NaN()}, "is not allowed", "", [3]float64{1, 1, 1}},
		{airline.Action{Multiplier: 0.9, From: "DEN", To: "BOS"}, "UA flies nothing between DEN and BOS: the fares lever moves a market that the carrier flies", "", [3]float64{1, 1, 1}},
		{airline.Action{Multiplier: 0.9, From: "ORD", To: "ORD"}, "UA flies nothing between ORD and ORD: the fares lever moves a market that the carrier flies", "", [3]float64{1, 1, 1}},
		{airline.Action{Multiplier: 0.9, From: " ord", To: "den "}, "", "ORD-DEN fares now ×0.90 over the filing, both ways", [3]float64{0.9, 1, 1}},
		{airline.Action{Multiplier: 0.8}, "", "fares now ×0.80 over the filing", [3]float64{0.72, 0.8, 0.8}},
		{airline.Action{Multiplier: 0.1, From: "ORD", To: "LAX"}, "", "ORD-LAX fares now ×0.08 over the filing, both ways", [3]float64{0.72, 0.8, 0.08}},
		{airline.Action{Multiplier: 10, From: "LAX", To: "ORD"}, "", "LAX-ORD fares now ×8.00 over the filing, both ways", [3]float64{0.72, 0.8, 8}},
		{airline.Action{Multiplier: 0, From: "LAX", To: "ORD"}, "", "LAX-ORD fares now ×0.80 over the filing, both ways", [3]float64{0.72, 0.8, 0.8}},
		{airline.Action{Multiplier: 0, From: "DEN", To: "ORD"}, "", "DEN-ORD fares now ×0.80 over the filing, both ways", [3]float64{0.8, 0.8, 0.8}},
		{airline.Action{Multiplier: 0}, "", "fares now ×1.00 over the filing", [3]float64{1, 1, 1}},
	}
	for i, st := range steps {
		st.a.Kind = "fares"
		result, err := w.actFares("UA", st.a)
		switch {
		case st.refused != "" && (err == nil || !strings.Contains(err.Error(), st.refused)):
			t.Errorf("step %d, %+v: the lever gave %q, %v, want a refusal with %q", i+1, st.a, result, err, st.refused)
		case st.refused == "" && (err != nil || result != st.result):
			t.Errorf("step %d, %+v: the lever gave %q, %v, want %q", i+1, st.a, result, err, st.result)
		}
		got := fares()
		for k := range got {
			if math.Abs(got[k]-st.want[k]) > 1e-9 {
				t.Errorf("step %d, %+v: the fares of the 3 markets are %v, want %v", i+1, st.a, got, st.want)
				break
			}
		}
	}
	if _, markets := s.tariff.Multipliers(); len(markets) != 0 {
		t.Errorf("multipliers of a market are left at the end: %v", markets)
	}
	// The limits of the lever are the limits of the tariff: a value that
	// the lever takes is the value that the tariff then has.
	probe := tariff.FromManifest(m)
	probe.SetMultiplier("UA", faresLeast/2)
	if got := probe.Multiplier("UA"); got != faresLeast {
		t.Errorf("the tariff takes %v as %v, and the lever's least is %v", faresLeast/2, got, faresLeast)
	}
	probe.SetMultiplier("UA", faresMost*2)
	if got := probe.Multiplier("UA"); got != faresMost {
		t.Errorf("the tariff takes %v as %v, and the lever's most is %v", faresMost*2, got, faresMost)
	}
	// A world that files no fares says so.
	if _, err := (seatWorld{&Sim{}}).actFares("UA", airline.Action{Kind: "fares", Multiplier: 0.9}); err == nil || err.Error() != "this world files no fares" {
		t.Errorf("a world with no tariff gave %v", err)
	}
}
