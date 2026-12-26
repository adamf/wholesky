package noc

import (
	"fmt"
	"testing"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// iceWorld is 6 flights of United, each of 180 seats on an aircraft of its
// own, that leave RWY at 1000.
func iceWorld() *world.Manifest {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "RWY", Lat: 50, Lon: 8}, {IATA: "OUT", Lat: 48, Lon: 11}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "RWY"}},
	}
	for i := 1; i <= 6; i++ {
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", i), From: "RWY", To: "OUT", DepMin: 600, ArrMin: 720, BlockMin: 120,
			Tail: fmt.Sprintf("N%d", i), Equipment: "738", Seats: 180})
	}
	return m
}

// A play of a day has the cost of its de-icings, in its total.
//
// The day is that of the plan's test of the aircraft that is de-iced
// again: 6 flights of 180 seats are ready at 1000, and snow leaves the
// runway a tenth of its rate to 1500. With the tower's rule the 6 are
// de-iced 1, 1, 2, 3, 1 and 2 times: 10 times $5,000 is $50,000. They
// leave 15, 21, 87, 153, 39 and 105 minutes late: 330 minutes past 15, and
// a delay cost of $16,500. When the carrier holds its departures at the
// gate, the 6 are de-iced 6 times, for $30,000. They leave 15, 21, 36, 66,
// 96 and 126 minutes late: 270 minutes past 15, and $13,500.
//
// A system that says no kind has no de-icing, and one that has the
// airports of a draw has it at those airports.
func TestAPlayHasTheCostOfItsDeIcings(t *testing.T) {
	event := func(wx string, snow ...string) Scenario {
		return Scenario{Events: []Event{{Kind: KindWeather, Name: "RWYS", Airport: "RWY", Onset: Fixed(600), Duration: Fixed(300), Factor: Fixed(0.1), Wx: wx, Snow: snow}}}
	}
	u := []float64{0.5, 0.5, 0.5, 0.5, 0.5}
	for _, c := range []struct {
		name          string
		sc            Scenario
		hold          bool
		deiced        int
		cost, delayed int64
	}{
		{"snow with the tower's rule", event(dayplan.KindSnow), false, 10, 5000000, 1650000},
		{"snow with the carrier's hold", event(dayplan.KindSnow), true, 6, 3000000, 1350000},
		{"the snow of a draw at RWY", event("", "RWY"), false, 10, 5000000, 1650000},
		{"the snow of a draw at OUT", event("", "OUT"), false, 0, 0, -1},
		{"no kind", event(""), false, 0, 0, -1},
	} {
		m := &Model{World: iceWorld(), Carrier: "UA", Day: day, Connecting: -1, DeIceHold: c.hold}
		if err := m.Prepare(); err != nil {
			t.Fatal(err)
		}
		r := m.Realise(c.sc, u, 1)
		if len(r.Cells) != 1 || r.Cells[0].Kind != c.sc.Events[0].Wx || len(r.Cells[0].Snow) != len(c.sc.Events[0].Snow) {
			t.Fatalf("%s: the play has the systems %+v", c.name, r.Cells)
		}
		im := m.Play(r, Decided{})
		if im.DeIced != c.deiced || im.DeIceCost != c.cost || (c.delayed >= 0 && im.DelayCost != c.delayed) {
			t.Errorf("%s: %d de-icings for %d cents and a delay cost of %d, want %d, %d and %d", c.name, im.DeIced, im.DeIceCost, im.DelayCost, c.deiced, c.cost, c.delayed)
		}
		if want := im.RevenueLost + im.Compensation + im.Care + im.Crew + im.CrewPremium + im.Ground + im.DelayCost + im.DeIceCost; im.Total != want {
			t.Errorf("%s: the total is %d, and its parts are %d", c.name, im.Total, want)
		}
		if got := im.Metrics(); got["deiced"] != float64(c.deiced) || got["deice_cost"] != float64(c.cost) {
			t.Errorf("%s: the statistics have %v de-icings for %v cents", c.name, got["deiced"], got["deice_cost"])
		}
	}
}
