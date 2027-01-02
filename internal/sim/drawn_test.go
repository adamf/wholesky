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
// the record's. For the 2,100 flights that the day draws late it is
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

// The delay that the day draws for a flight has the sizes of the first
// leg of an aircraft's day in the on-time record of the United States for
// November 2025: 21.2 flights in 100 late by 1 minute or more, 10.9 by 15
// or more, 5.8 by 45 or more and 2.2 by 120 or more. The draw's table has
// 21, 11, 6 and 2. Over the 10,000 flights ZZ1 to ZZ10000 of 15 July 2027
// each share is within 1 point of the record's. By the table a late
// flight is (10 * 7.5 + 5 * 29.5 + 4 * 82 + 2 * 180) / 21 = 43.4 minutes
// late, and each flight 9.1: the record has 48.5 and 10.3, and the draw
// has no delay of more than 4 hours.
func TestTheDrawOfADelayIsTheFirstLegOfTheRecord(t *testing.T) {
	day := time.Date(2027, 7, 15, 0, 0, 0, 0, time.UTC)
	var late1, late15, late45, late120, sum float64
	for i := 1; i <= 10000; i++ {
		dep, arr := delayFor(world.Flight{Carrier: "ZZ", Number: fmt.Sprintf("%04d", i)}, day)
		if dep < 0 || dep > 240 || arr > dep || arr < 0 {
			t.Fatalf("ZZ%d is drawn %d minutes late at the gate and %d at the arrival", i, dep, arr)
		}
		sum += float64(dep)
		for _, c := range []struct {
			from int
			n    *float64
		}{{1, &late1}, {15, &late15}, {45, &late45}, {120, &late120}} {
			if dep >= c.from {
				*c.n++
			}
		}
	}
	for _, c := range []struct {
		what      string
		got, want float64
	}{{"1 minute", late1, 21.2}, {"15 minutes", late15, 10.9}, {"45 minutes", late45, 5.8}, {"120 minutes", late120, 2.2}} {
		if got := c.got / 100; math.Abs(got-c.want) > 1 {
			t.Errorf("%.1f flights in 100 are drawn late by %s or more, and the record's first legs have %.1f", got, c.what, c.want)
		}
	}
	if each, of := sum/10000, sum/late1; math.Abs(each-9.1) > 1 || math.Abs(of-43.4) > 3 {
		t.Errorf("a flight is drawn %.1f minutes late, and a late one %.1f; want 9.1 and 43.4 by the table", each, of)
	}
}
