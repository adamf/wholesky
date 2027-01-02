package sim

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/refdata"
)

// The staff and the overheads that the world does not model are the
// table's figure for a carrier of the kind at its haul, less what the
// events of a day cost, less what the world's models cost. The table is
// Form 41 for 2019: 11.24 cents for an equivalent seat-mile of a network
// carrier, 8.03 of a hybrid carrier and 5.34 of an ultra-low-cost
// carrier, at a haul of 1,152 miles. The carriers' reports bring it to
// 2025: 1.262, 1.293 and 1.270 times. The figures here are worked by
// hand from it.
func TestTheRateForWhatTheWorldDoesNotModel(t *testing.T) {
	// 11.24 times 1.262 is 14.185, 8.03 times 1.293 is 10.383, and 5.34
	// times 1.270 is 6.782.
	for model, want := range map[equipment.Model]float64{equipment.Network: 14.185, equipment.LowCost: 10.383, equipment.UltraLowCost: 6.782} {
		if got := tableAt(model); math.Abs(got-want) > 0.0005 {
			t.Errorf("the table's figure for a %s carrier in %d is %.4f cents, want %.3f", model, costYear, got, want)
		}
	}
	// The events of a day are the world's own measured figures. The test
	// gives them figures of its own: 0.30, 0.20 and 0.10 cents.
	measured := eventsPerESM
	eventsPerESM = map[equipment.Model]float64{equipment.Network: 0.30, equipment.LowCost: 0.20, equipment.UltraLowCost: 0.10}
	defer func() { eventsPerESM = measured }()
	for _, c := range []struct {
		what           string
		model          equipment.Model
		region         string
		haul, modelled float64
		want           float64
	}{
		// At the table's own haul the figure is the table's: 14.185 less
		// 0.30 less 8.48.
		{"a network carrier at 1,152 miles", equipment.Network, refdata.NorthAmerica, 1152, 8.48, 5.405},
		// A quarter of the haul is twice the cost for a seat-mile: 13.885
		// times 2 is 27.770, less 8.48.
		{"a network carrier at 288 miles", equipment.Network, refdata.NorthAmerica, 288, 8.48, 19.290},
		// 4 times the haul is half: 10.183 over 2 is 5.091, and the models
		// cost more.
		{"a hybrid carrier at 4,608 miles", equipment.LowCost, refdata.NorthAmerica, 4608, 6.00, 0},
		// 10.383 less 0.20 less 6.03.
		{"a hybrid carrier at 1,152 miles", equipment.LowCost, refdata.NorthAmerica, 1152, 6.03, 4.153},
		// 6.782 less 0.10 less 3.00.
		{"an ultra-low-cost carrier at 1,152 miles", equipment.UltraLowCost, refdata.NorthAmerica, 1152, 3.00, 3.682},
		{"a carrier with no flights", equipment.Network, refdata.NorthAmerica, 0, 0, 0},
		// A hybrid carrier of Europe has 0.76 of the table: 7.891, less
		// 0.20 less 6.03.
		{"a hybrid carrier of Europe at 1,152 miles", equipment.LowCost, refdata.Europe, 1152, 6.03, 1.661},
		// An ultra-low-cost carrier of Europe has 0.61 of it: 4.137, less
		// 0.10 is 4.037, times 2 is 8.074, less 3.00.
		{"an ultra-low-cost carrier of Europe at 288 miles", equipment.UltraLowCost, refdata.Europe, 288, 3.00, 5.074},
		// A network carrier of Europe has 0.97 of it: 13.759, less 0.30
		// less 8.48.
		{"a network carrier of Europe at 1,152 miles", equipment.Network, refdata.Europe, 1152, 8.48, 4.979},
		// A network carrier of Latin America has 0.47 of it: 6.667, less
		// 0.30 is 6.367, and the models cost more.
		{"a network carrier of Latin America at 1,152 miles", equipment.Network, refdata.LatinAmerica, 1152, 8.48, 0},
		// A carrier of Asia has 0.55 of it, the share of the region's
		// fares: 7.802 less 0.30 less 5.00.
		{"a network carrier of Asia at 1,152 miles", equipment.Network, refdata.Asia, 1152, 5.00, 2.502},
		// A carrier with no region, and a region that has no share, have
		// the table of the United States.
		{"a network carrier with no region", equipment.Network, "", 1152, 8.48, 5.405},
		{"a network carrier of a region with no share", equipment.Network, "Atlantis", 1152, 8.48, 5.405},
	} {
		if got := overheadRate(c.model, c.region, c.haul, c.modelled); math.Abs(got-c.want) > 0.005 {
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
// Each kind of carrier has the events of a day taken out of its rate,
// at the figures of the measured week: 0.36 cents for an equivalent
// seat-mile of a network carrier, 0.42 of a hybrid carrier and 0.52 of
// an ultra-low-cost carrier. Until 27 December 2026 an ultra-low-cost
// carrier had none taken out, and paid for its events 2 times.
func TestTheEventsOfADayComeOutOfTheRateOfEachKind(t *testing.T) {
	for _, c := range []struct {
		what           string
		model          equipment.Model
		haul, modelled float64
		want           float64
	}{
		// 14.185 less 0.36 less 8.48.
		{"a network carrier at 1,152 miles", equipment.Network, 1152, 8.48, 5.345},
		// 10.383 less 0.42 less 6.03.
		{"a hybrid carrier at 1,152 miles", equipment.LowCost, 1152, 6.03, 3.933},
		// 6.782 less 0.52 less 3.00.
		{"an ultra-low-cost carrier at 1,152 miles", equipment.UltraLowCost, 1152, 3.00, 3.262},
		// At a quarter of the haul the table and the events are 2 times
		// as much: 6.262 times 2 is 12.524, less 5.70.
		{"an ultra-low-cost carrier at 288 miles", equipment.UltraLowCost, 288, 5.70, 6.824},
	} {
		if got := overheadRate(c.model, refdata.NorthAmerica, c.haul, c.modelled); math.Abs(got-c.want) > 0.005 {
			t.Errorf("%s, with %.2f cents modelled: %.3f cents a seat-mile, want %.3f", c.what, c.modelled, got, c.want)
		}
	}
	// The basis of a rate has the events at the carrier's haul.
	p := costPlan{seatMiles: 288 * 180 * 10, seats: 180 * 10, flights: 10, nonFuel: int64(5.70 * 288 * 180 * 10)}
	if b := basisOf(equipment.UltraLowCost, refdata.NorthAmerica, p, 0); math.Abs(b.Events-1.04) > 0.0005 || math.Abs(b.Rate-6.824) > 0.005 || b.Models != overheadModels {
		t.Errorf("the basis of an ultra-low-cost carrier at 288 miles: events %.3f, rate %.3f, models %d; want 1.040, 6.824 and %d", b.Events, b.Rate, b.Models, overheadModels)
	}
}

func TestTheShareOfTheTableByRegion(t *testing.T) {
	// Each share of the fares of a region is the share of its costs where
	// no report was read. A test of package tariff holds the fares.
	for _, c := range []struct {
		region string
		model  equipment.Model
		share  float64
		source string
	}{
		{refdata.NorthAmerica, equipment.Network, 1, "the table is of the carriers of the United States"},
		{"", equipment.LowCost, 1, "the table is of the carriers of the United States"},
		{refdata.Europe, equipment.Network, 0.97, "the reports of Lufthansa Group and Air France-KLM for 2025"},
		{refdata.Europe, equipment.LowCost, 0.76, "easyJet's report for the year to September 2025"},
		{refdata.Europe, equipment.UltraLowCost, 0.61, "Ryanair's report for the year to March 2026"},
		{refdata.LatinAmerica, equipment.Network, 0.47, "the reports of Copa and LATAM for 2025"},
		{refdata.LatinAmerica, equipment.LowCost, 0.57, "Azul's report for 2025"},
		{refdata.LatinAmerica, equipment.UltraLowCost, 0.70, "an estimate: the share of the region's fares"},
		{refdata.Asia, equipment.LowCost, 0.55, "an estimate: the share of the region's fares"},
		{refdata.MiddleEast, equipment.Network, 0.75, "an estimate: the share of the region's fares"},
		{refdata.Africa, equipment.UltraLowCost, 0.90, "an estimate: the share of the region's fares"},
		{refdata.Oceania, equipment.Network, 0.80, "an estimate: the share of the region's fares"},
		{"Atlantis", equipment.Network, 1, "no share for this region: the table of the United States"},
	} {
		if share, source := regionShare(c.region, c.model); share != c.share || source != c.source {
			t.Errorf("a %s carrier of %s has %.2f of the table, from %q; want %.2f, from %q", c.model, c.region, share, source, c.share, c.source)
		}
	}
	// The shares that are from reports, worked again from the figures of
	// the reports: US cents for a seat-mile at the carrier's haul, brought
	// to 1,152 miles, over the table's figure for the kind.
	const usdPerEUR, usdPerGBP, kmPerMile = 1.13, 1.3188, 1.609344
	at := func(centsASM, haulMiles float64, model equipment.Model) float64 {
		return centsASM * math.Sqrt(haulMiles/baseHaul) / tableAt(model)
	}
	lufthansa := at((30688.0-6922)/338552*100*usdPerEUR*kmPerMile, 281765.0/135.035/kmPerMile, equipment.Network)
	airFrance := at((8.10-6406.0/336521*100)*usdPerEUR*kmPerMile, 293485.0/102.844/kmPerMile, equipment.Network)
	easyJet := at(4.46*usdPerGBP*kmPerMile, 1293/kmPerMile, equipment.LowCost)
	ryanair := at(7751.5/(208.4/0.94*790*kmPerMile)*100*usdPerEUR*kmPerMile, 790, equipment.UltraLowCost)
	copa := at(5.8, 1242, equipment.Network)
	latam := at(4.9*kmPerMile, 1649/kmPerMile, equipment.Network)
	azul := at(24.60/5.59*kmPerMile, 1288/kmPerMile, equipment.LowCost)
	for _, c := range []struct {
		what      string
		got, want float64
	}{
		{"Lufthansa Group", lufthansa, 0.955}, {"Air France-KLM", airFrance, 0.986}, {"the 2 network groups of Europe", (lufthansa + airFrance) / 2, regionCost[refdata.Europe][equipment.Network]},
		{"easyJet", easyJet, regionCost[refdata.Europe][equipment.LowCost]}, {"Ryanair", ryanair, regionCost[refdata.Europe][equipment.UltraLowCost]},
		{"Copa", copa, 0.42}, {"LATAM", latam, 0.52}, {"the 2 network carriers of Latin America", (copa + latam) / 2, regionCost[refdata.LatinAmerica][equipment.Network]},
		{"Azul", azul, regionCost[refdata.LatinAmerica][equipment.LowCost]},
	} {
		if math.Abs(c.got-c.want) > 0.006 {
			t.Errorf("%s has %.3f of the table, and the share is %.2f", c.what, c.got, c.want)
		}
	}
}

func TestADayIsChargedForWhatTheWorldDoesNotModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s := bootWorld(t, Options{EconomyStart: time.Date(2019, 6, 3, 0, 0, 0, 0, time.UTC), StateFile: path})
	// A network carrier, so that the rate is over nothing by a wide
	// margin: a hybrid carrier of Europe has 0.76 of the table, and the
	// world's models cost easyJet nearly that.
	code := s.Manifest.Carriers[0].Designator
	for _, c := range s.Manifest.Carriers {
		if equipment.ModelOf(c.Designator) == equipment.Network && len(s.flying(c.Designator)) > 0 {
			code = c.Designator
			break
		}
	}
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
	want := overheadRate(equipment.ModelOf(code), s.regionOf(code), haul, modelled)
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
	// The same world, so that the package boots it 1 time: the rate
	// follows the version of the models, and the bridge.
	aRateOfOtherModelsIsWorkedOutAgain(t, s, path, code, rate)
	theBridgeOfAHandWorkedDay(t, s)
}
