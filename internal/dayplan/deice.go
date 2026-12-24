package dayplan

import (
	"math"
	"time"
)

// De-icing. In freezing weather with precipitation an aircraft is de-iced
// before it leaves, and an airport de-ices a limited count of aircraft an
// hour. The surface pass has that as a queue for the pads, before the
// queue for the runway. docs/noc.md has the numbers and what is read from
// a public page.
//
// When it is in force. A weather system says its kind (Cell.Kind). Snow
// and freezing rain put de-icing in force at each airport under the
// system for the hours of the system. A system of another kind does not.
// A system that says no kind, which is each system that the world draws,
// brings snow to an airport that is WinterLat degrees or more from the
// equator, in the 3 months of that airport's winter (Freezing). The
// world has no temperature.
//
// The pads. A departure that is ready asks for a pad. The pads take 1
// aircraft each 60/rate minutes, in the order that the departures ask, as
// the runway does. The rate is PadShare of the runway's normal rate. The
// de-icing itself then takes DeIceTime minutes for the size of the
// aircraft.
//
// Where the minutes are. The world has 1 rule for an airport that de-ices
// at the gate and one that de-ices on a pad away from it: the aircraft
// keeps its gate until the de-icing is done. The wait for a pad and the
// de-icing are a delay of the departure (Flight.DeIce), and the gate is
// not free for an arrival in that time. At an airport with pads away from
// the gates, an airline's record has those minutes in the taxi time.
//
// The holdover time. The fluid protects the aircraft for a time. The
// tower says the wait for the runway when the aircraft asks. When the
// aircraft would take off more than Holdover minutes after its de-icing,
// it waits those minutes, gives its place in the queue back, and is
// de-iced again. An aircraft is de-iced no more than MaxDeIce times: it
// then takes off after the wait that it has. That limit is there so that
// no fault in a rule can keep the pass from its end.
//
// A flight that is ready keeps the de-icing that it has, as a flight that
// has left its gate keeps its wait for the runway.
const (
	// KindSnow and KindFreezingRain are the kinds of a weather system that
	// put de-icing in force.
	KindSnow         = "snow"
	KindFreezingRain = "freezing rain"
	// WinterLat is the least latitude, in degrees north or south, at which
	// a system with no kind brings snow in the winter.
	WinterLat = 35
	// PadShare is the rate of an airport's pads as a share of the normal
	// rate of its runway. A runway gives no less than RunwayFloor, so the
	// pads of an airport de-ice no fewer than 10 aircraft an hour.
	PadShare = 0.5
	// Holdover is the longest time from the end of a de-icing to the
	// take-off, in minutes.
	Holdover = 45
	// MaxDeIce is the most times that 1 departure is de-iced.
	MaxDeIce = 3
)

// DeIceTime is the minutes that the de-icing of an aircraft takes, by its
// seats: an aircraft of fewer than 100 seats, of fewer than 250, and a
// larger one.
func DeIceTime(seats int) int {
	switch {
	case seats < 100:
		return 10
	case seats < 250:
		return 15
	}
	return 25
}

// Freezing says a weather system of a kind brings precipitation that
// freezes to an airport at a latitude, on a day.
func Freezing(kind string, day time.Time, lat float64) bool {
	switch kind {
	case KindSnow, KindFreezingRain:
		return true
	case "":
	default:
		return false
	}
	if math.Abs(lat) < WinterLat {
		return false
	}
	switch day.Month() {
	case time.December, time.January, time.February:
		return lat > 0
	case time.June, time.July, time.August:
		return lat < 0
	}
	return false
}

// padRate is the rate of an airport's pads, in aircraft an hour.
func (g *ground) padRate(ap string) float64 {
	return PadShare * g.rate[ap]
}

// icing is the hours in which de-icing is in force at each airport of the
// day: the hours of the weather systems that bring snow or freezing rain
// to it.
func (p *Plan) icing(g *ground) map[string][][2]int {
	var out map[string][][2]int
	for i := range p.Weather {
		c := &p.Weather[i]
		for _, ap := range c.Airports {
			// An airport that the schedule does not have is at no latitude:
			// only a system that says its kind brings snow to it.
			if !Freezing(c.Kind, p.Day, g.where[ap][0]) {
				continue
			}
			if out == nil {
				out = map[string][][2]int{}
			}
			out[ap] = append(out[ap], [2]int{c.Start, c.End})
		}
	}
	return out
}

// iced says a minute is in 1 of some hours.
func iced(hours [][2]int, at int) bool {
	for _, h := range hours {
		if at >= h[0] && at < h[1] {
			return true
		}
	}
	return false
}

// DeIcing says de-icing is in force at an airport at a minute of the day,
// and gives the rate of the airport's pads in aircraft an hour.
func (p *Plan) DeIcing(iata string, at int) (inForce bool, rate float64) {
	if p == nil {
		return false, 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.gr == nil || p.noAirports {
		return false, 0
	}
	return iced(p.icing(p.gr)[iata], at), p.gr.padRate(iata)
}

// iceRun is the de-icing of 1 departure as the surface pass works it.
type iceRun struct {
	// from is the minute at which the flight was ready and asked for a
	// pad; -1 when it has not asked.
	from int
	// at is the minute of the flight's next event: it is off the pad and
	// asks for the runway, or it is back at the pads when again is set.
	at    int
	again bool
	// n is the count of the times that it is de-iced.
	n int
}
