package sim

import (
	"math"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/refdata"
)

// A carrier whose own report was read has its own share of the cost
// table, and each other carrier of the region the share of the carriers
// that were read.
//
// Lufthansa Group's report for 2025 gives its passenger airlines 0.955 of
// the table, and Air France-KLM's gives 0.986 (the working is in
// TestTheCostTableByRegion). The mean, 0.97, is the share of a network
// carrier of Europe whose report was not read: British Airways.
//
// The rate of Lufthansa on a haul of 1,999 miles with 8.00 cents of
// modelled cost, by hand: the table is 11.24 × 1.262 = 14.185 cents. With
// 0.955 it is 13.547. Less 0.36 for the events of a day, 13.187. At the
// haul, times the square root of 1,152 / 1,999, which is 0.7591: 10.011.
// Less 8.00: 2.011 cents for a seat-mile. With the share of the region it
// was 2.172.
func TestACarrierWhoseReportWasReadHasItsOwnShare(t *testing.T) {
	for _, c := range []struct {
		code, region string
		model        equipment.Model
		share        float64
		source       string
	}{
		{"LH", refdata.Europe, equipment.Network, 0.955, "Lufthansa Group's own report for 2025"},
		{"LX", refdata.Europe, equipment.Network, 0.955, "Lufthansa Group's own report for 2025"},
		{"OS", refdata.Europe, equipment.Network, 0.955, "Lufthansa Group's own report for 2025"},
		{"SN", refdata.Europe, equipment.Network, 0.955, "Lufthansa Group's own report for 2025"},
		{"AF", refdata.Europe, equipment.Network, 0.986, "Air France-KLM's own report for 2025"},
		{"kl", refdata.Europe, equipment.Network, 0.986, "Air France-KLM's own report for 2025"},
		{"BA", refdata.Europe, equipment.Network, 0.97, "the reports of Lufthansa Group and Air France-KLM for 2025"},
		// The group's report is of its network airlines: its low-cost
		// airline has the share of its kind.
		{"EW", refdata.Europe, equipment.LowCost, 0.76, "easyJet's report for the year to September 2025"},
		{"LH", refdata.Europe, equipment.LowCost, 0.76, "easyJet's report for the year to September 2025"},
		{"EK", refdata.MiddleEast, equipment.Network, 0.75, "an estimate: the share of the region's fares"},
		{"QF", refdata.Oceania, equipment.Network, 0.80, "an estimate: the share of the region's fares"},
		{"UA", refdata.NorthAmerica, equipment.Network, 1, "the table is of the carriers of the United States"},
	} {
		if share, source := shareOf(c.code, c.region, c.model); share != c.share || source != c.source {
			t.Errorf("%s, a %s carrier of %s, has %.3f of the table, from %q; want %.3f, from %q", c.code, c.model, c.region, share, source, c.share, c.source)
		}
	}
	// 300 seats on each of 10 flights of 1,999 miles, and 8.00 cents of
	// modelled cost for a seat-mile.
	p := costPlan{flights: 10, seats: 3000, seatMiles: 3000 * 1999, nonFuel: int64(8.00 * 3000 * 1999)}
	own, region := basisFor("LH", equipment.Network, refdata.Europe, p, 0), basisFor("BA", equipment.Network, refdata.Europe, p, 0)
	if math.Abs(own.Rate-2.011) > 0.0015 || math.Abs(own.AtHaul-10.284) > 0.0015 || own.Share != 0.955 || own.Source != "Lufthansa Group's own report for 2025" {
		t.Errorf("Lufthansa's rate is %.3f from %.3f at the haul, with %.3f of the table from %q; want 2.011, 10.284 and 0.955 of its own report", own.Rate, own.AtHaul, own.Share, own.Source)
	}
	if math.Abs(region.Rate-2.172) > 0.0015 || region.Share != 0.97 {
		t.Errorf("British Airways' rate is %.3f with %.2f of the table; want 2.172 with the 0.97 of the region", region.Rate, region.Share)
	}
}

// The scorecard says where a carrier's cost share is from.
func TestTheScorecardSaysWhereTheCostShareIsFrom(t *testing.T) {
	s := &Sim{econ: &economy{overheadBasis: map[string]overheadBasis{
		"LH": {Share: 0.955, Source: "Lufthansa Group's own report for 2025"},
		"EK": {Share: 0.75, Source: "an estimate: the share of the region's fares"},
	}}}
	for code, want := range map[string]string{"LH": "Lufthansa Group's own report for 2025", "EK": "an estimate: the share of the region's fares"} {
		b, ok := s.econ.basisOfCarrier(code)
		if !ok || b.Source != want {
			t.Errorf("the basis of %s is from %q (%v), want %q", code, b.Source, ok, want)
		}
	}
	if _, ok := s.econ.basisOfCarrier("ZZ"); ok {
		t.Errorf("a carrier with no rate has a basis")
	}
	var none *economy
	if _, ok := none.basisOfCarrier("LH"); ok {
		t.Errorf("a world with no economy has a basis")
	}
}

// On a world that runs, each carrier's scorecard has the share of the
// cost table that its rate was worked out with, and where the share is
// from.
func TestACarriersScorecardHasItsCostShare(t *testing.T) {
	s := bootWorld(t, Options{EconomyStart: time.Date(2019, 6, 3, 0, 0, 0, 0, time.UTC)})
	s.setOverheads()
	n := 0
	for code := range s.Tenants {
		b, ok := s.econ.basisOfCarrier(code)
		if !ok {
			continue
		}
		n++
		sc := seatWorld{s}.scoreAt(code, 600)
		if sc.CostShare != b.Share || sc.CostShareFrom != b.Source || sc.CostShareFrom == "" || sc.CostShare <= 0 {
			t.Errorf("the scorecard of %s has the cost share %.2f from %q, and its rate was worked out with %.2f from %q", code, sc.CostShare, sc.CostShareFrom, b.Share, b.Source)
		}
	}
	if n == 0 {
		t.Fatal("no carrier of the world has a rate")
	}
}
