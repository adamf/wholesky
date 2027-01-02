package sim

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// The causes that a day draws are in the shares of the record: of the
// minutes of delay of the on-time record of the United States for
// November 2025 that are not of a late aircraft, the carrier has 49.1 in
// 100, the air system 43.1, weather 7.5 and security 0.2. Over the 10,000
// flights ZZ1 to ZZ10000 of 15 July 2027 each share is within 1 point of
// the record's. For the 3,800 flights that the day draws late it is
// within 2.5 points, and for their minutes within 4: the draw does not
// follow the size of the delay. The same flight on the same day has the
// same cause.
func TestTheCausesOfTheDrawAreTheRecords(t *testing.T) {
	day := time.Date(2027, 7, 15, 0, 0, 0, 0, time.UTC)
	record := map[string]float64{dayplan.DrawnCarrier: 49.1, dayplan.DrawnAirSystem: 43.1, dayplan.DrawnWeather: 7.5, dayplan.DrawnSecurity: 0.2}
	all, late, minutes := map[string]float64{}, map[string]float64{}, map[string]float64{}
	n, lateN, sum, other := 0.0, 0.0, 0.0, 0
	for i := 1; i <= 10000; i++ {
		f := world.Flight{Carrier: "ZZ", Number: fmt.Sprintf("%04d", i)}
		c := drawCause(f, day)
		if again := drawCause(f, day); again != c {
			t.Fatalf("ZZ%d has the cause %q and then %q on the same day", i, c, again)
		}
		// The cause is of the day: on the next day about 57 flights in
		// 100 have another cause, by the shares.
		if drawCause(f, day.AddDate(0, 0, 1)) != c {
			other++
		}
		all[c]++
		n++
		if dep, _ := delayFor(f, day); dep > 0 {
			late[c]++
			lateN++
			minutes[c] += float64(dep)
			sum += float64(dep)
		}
	}
	if other < 5000 || other > 6400 {
		t.Errorf("%d of the 10,000 flights have another cause on the next day, want about 5,700", other)
	}
	if len(all) != 4 {
		t.Fatalf("the day draws %d causes, want the 4 of the record: %v", len(all), all)
	}
	for c, want := range record {
		if got := 100 * all[c] / n; math.Abs(got-want) > 1 {
			t.Errorf("%s: %.1f in 100 of the 10,000 flights, and the record has %.1f", c, got, want)
		}
		if got := 100 * late[c] / lateN; math.Abs(got-want) > 2.5 {
			t.Errorf("%s: %.1f in 100 of the %.0f flights that the day draws late, and the record has %.1f", c, got, lateN, want)
		}
		if got := 100 * minutes[c] / sum; math.Abs(got-want) > 4 {
			t.Errorf("%s: %.1f in 100 of the %.0f minutes that the day draws, and the record has %.1f", c, got, sum, want)
		}
	}
	t.Logf("of 10,000 flights: %v; of the %.0f late: %v", all, lateN, late)
}
