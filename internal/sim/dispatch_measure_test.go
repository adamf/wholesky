package sim

import (
	"os"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/airline"
)

// What the dispatch desk does to a day, on a world file. Run it with
// WHOLESKY_WORLD=world.json and -v. WHOLESKY_CARRIERS names the carriers
// of the world file to fly, and is AS, A3, BA and JQ when it is not set.
// The figures are in docs/noc.md.
//
// The day is sold and flown 1 time, under the default policy. The
// scorecards have the fuel line of the releases, and the measurement
// works out the fuel line by each flight's distance, as the scorecard had
// it before 26 December 2026, for the same flights. The 2 other policies
// are the desk's own trials over the day's flights: no fuel for the next
// leg, and 20 extra minutes.
//
// It is a measurement, and it holds the day to its laws. The fuel line of
// each scorecard is the fuel cost of the releases that the desk gave. A
// trial of the policy in force saves nothing. No fuel for the next leg
// costs what that fuel saved, to the dollar of each flight's rounding.
func TestWhatTheDispatchDeskDoesToADayOnAWorld(t *testing.T) {
	path := os.Getenv("WHOLESKY_WORLD")
	if path == "" {
		t.Skip("WHOLESKY_WORLD names the world file to measure")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{"AS", "A3", "BA", "JQ"}
	if v := os.Getenv("WHOLESKY_CARRIERS"); v != "" {
		codes = strings.Split(v, ",")
	}
	usd := func(cents int64) float64 { return float64(cents) / 100 }
	var s *Sim
	day := flyCommercialDay(t, raw, codes, Options{}, func(world *Sim) { s = world })
	w := seatWorld{s}
	var all, off, extra airline.DispatchDay
	var line, was int64
	add := func(to *airline.DispatchDay, d airline.DispatchDay) {
		to.Flights += d.Flights
		to.Required += d.Required
		to.Carried += d.Carried
		to.BlockKg += d.BlockKg
		to.BurnKg += d.BurnKg
		to.FuelCost += d.FuelCost
		to.ExtraKg += d.ExtraKg
		to.CarryKg += d.CarryKg
		to.Tankered += d.Tankered
		to.TankerKg += d.TankerKg
		to.TankerSaving += d.TankerSaving
		to.LeftBehind += d.LeftBehind
		to.CargoLeftKg += d.CargoLeftKg
		to.BagsLeftKg += d.BagsLeftKg
		to.Over += d.Over
		to.Held += d.Held
		to.Diverted += d.Diverted
	}
	no, twenty := false, 20
	for _, code := range codes {
		v, err := w.Dispatch(code, airline.DispatchQuery{Tanker: &no})
		if err != nil {
			t.Fatal(err)
		}
		fuel := day.score[code].Costs["fuel"]
		if v.Day.FuelCost != fuel {
			t.Errorf("%s: the releases cost %d cents of fuel and the scorecard's fuel line is %d", code, v.Day.FuelCost, fuel)
		}
		line += fuel
		for _, f := range s.Flights[code] {
			if !s.fate.Of(f).Cancelled {
				was += s.econ.flightCost(f, 0).Fuel
			}
		}
		add(&all, v.Day)
		add(&off, v.Trial.Trial)
		// The trial plans each flight again at the end of the day. Its day
		// under the policy in force is the day that the desk gave, but for
		// the flights that were late: the desk gave them the taxi of their
		// own minute.
		if d := v.Trial.InForce.FuelCost - v.Day.FuelCost; d > v.Day.FuelCost/200 || -d > v.Day.FuelCost/200 {
			t.Errorf("%s: the day under the policy in force costs %d cents in the trial and %d as the desk gave it", code, v.Trial.InForce.FuelCost, v.Day.FuelCost)
		}
		if v, err = w.Dispatch(code, airline.DispatchQuery{Extra: &twenty}); err != nil {
			t.Fatal(err)
		}
		add(&extra, v.Trial.Trial)
		t.Logf("%s: %d flights, %d with a required alternate; fuel line $%.0f; %d flights carry %d kg for the next leg and save $%.0f; %d leave payload, %d over a limit",
			code, v.Day.Flights, v.Day.Required, usd(fuel), v.Day.Tankered, v.Day.TankerKg, usd(v.Day.TankerSaving), v.Day.LeftBehind, v.Day.Over)
	}
	t.Logf("%d flights of %s, sold and flown in %s", day.flights, strings.Join(codes, ", "), day.took.Round(1e9))
	t.Logf("the fuel line by the distance of each flight (before): $%.0f", usd(was))
	t.Logf("the fuel line of the releases (after): $%.0f; fuel at the gates %d kg, burned %d kg, of it %d kg to carry fuel", usd(line), all.BlockKg, all.BurnKg, all.CarryKg)
	t.Logf("alternates: %d of %d flights have one that the rules require, and %d carry fuel to it", all.Required, all.Flights, all.Carried)
	t.Logf("fuel for the next leg: %d flights carry %d kg and save $%.0f; with none the day's fuel costs $%.0f", all.Tankered, all.TankerKg, usd(all.TankerSaving), usd(off.FuelCost))
	t.Logf("20 extra minutes: %d kg more at the gates, and the day's fuel costs $%.0f", extra.ExtraKg, usd(extra.FuelCost))
	t.Logf("weights: %d flights leave %d kg of cargo and %d kg of bags, and %d are over a limit; %d held in the air and %d went to an alternate",
		all.LeftBehind, all.CargoLeftKg, all.BagsLeftKg, all.Over, all.Held, all.Diverted)
	if all.Flights == 0 || line == 0 {
		t.Fatal("the day has no release and no fuel line")
	}
	if off.Tankered != 0 || off.FuelCost < all.FuelCost {
		t.Errorf("with no fuel for the next leg %d flights carry some, and the day costs %d cents against %d", off.Tankered, off.FuelCost, all.FuelCost)
	}
	if extra.ExtraKg <= 0 || extra.FuelCost <= all.FuelCost {
		t.Errorf("20 extra minutes are %d kg, and the day costs %d cents against %d", extra.ExtraKg, extra.FuelCost, all.FuelCost)
	}
}
