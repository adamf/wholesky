package dayplan

import (
	"math"
	"time"

	"github.com/adamf/wholesky/internal/airport"
)

// The snow of a system that the world draws. The world draws 2 to 4
// weather systems for a day, and each says no kind. Until 26 December 2026
// such a system brought no snow, because the world had no temperature: a
// day had de-icing only when somebody added snow to it. The world now has
// the mean temperature of each month at each airport
// (internal/airport/climate.go), and a drawn system brings snow by it.
//
// The rule is the world's own. A system has air of 1 temperature: the
// difference of the day from the mean of the month, the same at each
// airport under the system. The difference is a number from -SnowSpread to
// +SnowSpread degrees Celsius in steps of a tenth, each as probable as the
// next, drawn from the date and the name of the system. It is the same
// each time it is asked. The system brings snow to an airport under it
// when the airport's mean of the month and the difference are SnowAt
// degrees or less. An airport with no temperature in the table has no
// snow from a drawn system.
//
// SnowAt is 1.0 degrees Celsius: the air temperature at which rain and
// snow fall in equal frequency, as a mean of the Northern Hemisphere
// (Jennings, Winchell, Livneh and Molotch, "Spatial variation of the
// rain-snow temperature threshold across the Northern Hemisphere", Nature
// Communications, 2018, https://pmc.ncbi.nlm.nih.gov/articles/PMC5861046).
// SnowSpread is the world's number: no page was read for how far the
// temperature of a day is from the mean of its month.
//
// The rule is for a system that the world draws. A system that somebody
// adds to the day says its kind, or brings no snow: see deice.go. A
// recorded day has no drawn system, and its record has the de-icing of
// that day in its delays.
const (
	// SnowAt is the temperature of the day, in degrees Celsius, at which
	// and below which a drawn system brings snow to an airport.
	SnowAt = 1.0
	// SnowSpread is the most that the temperature of the day under a drawn
	// system is from the mean of the month, in degrees Celsius.
	SnowSpread = 8.0
)

// SystemAir is the difference of the temperature of the day under a drawn
// system from the mean of the month, in degrees Celsius: a whole number of
// tenths from -SnowSpread to +SnowSpread, drawn from the date and the name
// of the system.
func SystemAir(day time.Time, system string) float64 {
	steps := uint64(2*SnowSpread*10) + 1
	return float64(int(hash(day.Format("20060102"), "air", system)%steps)-int(SnowSpread*10)) / 10
}

// Snows says a drawn system with air of a difference from the mean brings
// snow to an airport with a mean temperature of the month, both in degrees
// Celsius. The 2 are added in whole tenths of a degree.
func Snows(mean, air float64) bool {
	return int(math.Round(mean*10))+int(math.Round(air*10)) <= int(math.Round(SnowAt*10))
}

// meanTemp is an airport's mean temperature of the plan's month: that of
// the plan's own table when it has one (Options.Climate), and that of the
// record when it has none.
func (p *Plan) meanTemp(iata string) (celsius float64, ok bool) {
	if p.climate != nil {
		return p.climate(iata, p.Day.Month())
	}
	return airport.MeanTemp(iata, p.Day.Month())
}

// snow is the air of a drawn system, and the airports under it to which
// it brings snow, in the order that they are given.
func (p *Plan) snow(system string, airports []string) (air float64, snow []string) {
	air = SystemAir(p.Day, system)
	for _, ap := range airports {
		if mean, ok := p.meanTemp(ap); ok && Snows(mean, air) {
			snow = append(snow, ap)
		}
	}
	return air, snow
}

// KindAt is the kind of weather that a system brings to an airport: the
// kind that the system says, and KindSnow for an airport to which a drawn
// system brings snow.
func (c *Cell) KindAt(iata string) string {
	if c.Kind != "" {
		return c.Kind
	}
	for _, ap := range c.Snow {
		if ap == iata {
			return KindSnow
		}
	}
	return ""
}
