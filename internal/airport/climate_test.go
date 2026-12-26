package airport

import (
	"testing"
	"time"
)

// The mean temperature of a month at an airport is the mean of the record
// over 1991 to 2020 at the nearest station, to a tenth of a degree.
//
// The station of Chicago O'Hare, 3 km from the airport, has 26 of the 30
// Januaries. Their sum is -91.34 degrees Celsius: a mean of -3.51, which
// is -3.5 to a tenth. Its 26 Julys have a sum of 629.58: a mean of 24.21.
// Heathrow has the 30 Januaries with a sum of 170.02: 5.67, and so 5.7.
// Singapore Changi has 26 Decembers with a sum of 707.93: 27.23.
func TestAnAirportsMeanTemperatureOfAMonth(t *testing.T) {
	for _, c := range []struct {
		airport string
		month   time.Month
		want    float64
	}{
		{"ORD", time.January, -3.5}, {"ORD", time.July, 24.2},
		{"LHR", time.January, 5.7}, {"SIN", time.December, 27.2},
	} {
		if got, ok := MeanTemp(c.airport, c.month); !ok || got != c.want {
			t.Errorf("%s in %s: %v degrees, %v, want %v", c.airport, c.month, got, ok, c.want)
		}
	}
	if km, ok := ClimateStationKM("ORD"); !ok || km != 3 {
		t.Errorf("the station of Chicago O'Hare is %d km away, %v, want 3", km, ok)
	}
	// An airport that the table does not have has no temperature: no code
	// of an airport, and Leh, whose nearest station is 250 km away.
	for _, ap := range []string{"XXX", "IXL"} {
		if got, ok := MeanTemp(ap, time.January); ok || got != 0 {
			t.Errorf("%s has no temperature: %v, %v", ap, got, ok)
		}
		if km, ok := ClimateStationKM(ap); ok || km != 0 {
			t.Errorf("%s has no station: %d, %v", ap, km, ok)
		}
	}
	// A month that is not a month of the year has no temperature.
	for _, m := range []time.Month{0, 13} {
		if _, ok := MeanTemp("ORD", m); ok {
			t.Errorf("month %d has a temperature", m)
		}
	}
}

// The table is of the years and of the limit that the script has, and
// each of its rows is a temperature that the surface of the earth has.
//
// The script found a station within 150 km for each month at 2,475 of the
// 2,949 airports of the 2 compiled worlds. The station of Yakutsk has the
// 30 Januaries with a sum of -1,104.60 degrees: a mean of -36.82.
func TestTheClimateOfTheRecord(t *testing.T) {
	if climateYears != "1991-2020" || climateLimitKM != 150 || ClimateAirports() != 2475 {
		t.Errorf("the table is of %s within %d km with %d airports, want 1991-2020, 150 and 2475", climateYears, climateLimitKM, ClimateAirports())
	}
	for ap, row := range climateRecord {
		if row.km < 0 || row.km > climateLimitKM {
			t.Errorf("%s: the station is %d km away", ap, row.km)
		}
		for m, v := range row.t {
			if v < -450 || v > 420 {
				t.Errorf("%s: month %d has %d tenths of a degree", ap, m+1, v)
			}
		}
	}
	if got, _ := MeanTemp("YKS", time.January); got != -36.8 {
		t.Errorf("Yakutsk in January: %v degrees, want -36.8", got)
	}
}
