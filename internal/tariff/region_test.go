package tariff

import (
	"math"
	"testing"

	"github.com/adamf/wholesky/internal/refdata"
)

// A seat reads what the fare factor of a region is: the line itself, an
// estimate that a measure held against reports, or an estimate.
func TestWhatTheFareFactorOfARegionIs(t *testing.T) {
	for region, want := range map[string]struct {
		factor float64
		source string
	}{
		refdata.NorthAmerica: {1, "the line is of the fare report of the United States"},
		refdata.Europe:       {0.60, "an estimate, held against the reports of easyJet and of Lufthansa Group in a measure"},
		refdata.Asia:         {0.55, "an estimate"},
		refdata.MiddleEast:   {0.75, "an estimate"},
		refdata.LatinAmerica: {0.70, "an estimate"},
		refdata.Africa:       {0.90, "an estimate"},
		refdata.Oceania:      {0.80, "an estimate"},
		"Atlantis":           {0.8, "an estimate: no factor for this region"},
	} {
		if factor, source := RegionFare(region); factor != want.factor || source != want.source {
			t.Errorf("the factor of %s is %.2f, %q; want %.2f, %q", region, factor, source, want.factor, want.source)
		}
	}
}

// Lufthansa Group's report for 2025 against the line of the United
// States, by hand. The flights of Europe of its passenger airlines have a
// traffic revenue of 13,007 million euros, 109,422 million revenue
// seat-kilometres and 109,323 thousand passengers.
//
//   - 13,007 / 109,422 is 11.887 euro cents for a passenger-kilometre. At
//     1.13 dollars for a euro and 1.609344 kilometres for a mile that is
//     21.62 US cents for a passenger-mile.
//   - 109,422 million / 109,323 thousand is 1,000.9 kilometres for a
//     passenger: 621.9 miles.
//   - The line at 1,001 kilometres: 153 + 0.0774 × 622.0 is 201.14 dollars
//     with the taxes. Less 15.40 and over 1.075 it is 172.78 dollars,
//     which is 27.78 cents for a mile.
//   - 21.62 / 27.78 is 0.78.
//
// The factor of Europe is 0.60 and not 0.78: the line is the mean fare of
// a market, and a network carrier earns more than the mean. The test
// holds the working that the comment of regionFare gives.
func TestLufthansasFlightsOfEuropeAgainstTheLine(t *testing.T) {
	yield := 13007.0 / 109422 * 100 * 1.13 * kmPerMile
	trip := 109422.0 * 1e6 / (109323 * 1e3)
	line := NetFare(int(trip+0.5)) * 100 / (trip / kmPerMile)
	if math.Abs(yield-21.62) > 0.005 || math.Abs(trip/kmPerMile-621.9) > 0.05 || math.Abs(line-27.78) > 0.005 || math.Abs(yield/line-0.778) > 0.0005 {
		t.Errorf("the report has %.2f cents for a passenger-mile on %.1f miles, and the line has %.2f: %.3f of the line; want 21.62, 621.9, 27.78 and 0.778", yield, trip/kmPerMile, line, yield/line)
	}
}
