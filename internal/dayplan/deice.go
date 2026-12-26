package dayplan

// De-icing. In freezing weather with precipitation an aircraft is de-iced
// before it leaves, and an airport de-ices a limited count of aircraft an
// hour. The surface pass has that as a queue for the pads, before the
// queue for the runway. docs/noc.md has the numbers and what is read from
// a public page.
//
// When it is in force. A weather system can say its kind (Cell.Kind).
// Snow and freezing rain put de-icing in force at each airport under the
// system for the hours of the system. A system of another kind does not.
// A system that says no kind does not, when somebody added it to the day.
// Each system that the world draws says no kind, and brings snow to the
// airports under it that are cold enough on the day (Cell.Snow, in
// climate.go): de-icing is in force at those airports. Until 26 December
// 2026 a drawn system brought no snow.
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
//
// The cost. A de-icing costs money: the fluid and the service, by the size
// of the aircraft (DeIceCost). An aircraft that is de-iced again costs
// that again.
//
// What a carrier can do. A carrier can hold its departures at the gate
// before a de-icing (SetDeIceHold). The tower has a planned take-off time
// for each departure that asks for a pad: the first time that the runway
// is free after the departure's de-icing and its taxi, behind the
// departures that asked for a pad before it. When that time is more than
// Holdover minutes after the de-icing, a departure of such a carrier does
// not go to the pads. It keeps that planned time, and keeps its gate until
// the minute at which a de-icing with no wait for a pad ends Holdover
// minutes before it. It then goes to the pads. The minutes of the hold are
// part of its minutes of de-icing (Flight.DeIceHold). It is held 1 time
// before each de-icing.
//
// A carrier with no such policy has the tower's rule: the departure is
// de-iced at once, and again when its holdover time passes in the queue.
// The planned time is not a place in the queue for the runway. A departure
// that another carrier has de-iced at once can ask for the runway before a
// departure that was held, and the held departure can then be de-iced
// again. When the snow ends while a departure is held, the departure
// leaves with no de-icing.
const (
	// KindSnow and KindFreezingRain are the kinds of a weather system that
	// put de-icing in force.
	KindSnow         = "snow"
	KindFreezingRain = "freezing rain"
	// PadShare is the rate of an airport's pads as a share of the normal
	// rate of its runway. A runway gives no less than RunwayFloor, so the
	// pads of an airport de-ice no fewer than 10 aircraft an hour.
	PadShare = 0.5
	// Holdover is the longest time from the end of a de-icing to the
	// take-off, in minutes. It is the world's number. The tables of the
	// Federal Aviation Administration have 9 to 160 minutes for a fluid of
	// type IV (https://en.wikipedia.org/wiki/Aircraft_deicing_fluid).
	Holdover = 45
	// MaxDeIce is the most times that 1 departure is de-iced.
	MaxDeIce = 3
	// DeIceGallonCents is the charge for 1 US gallon of diluted fluid on
	// an aircraft, in cents: see DeIceCost.
	DeIceGallonCents = 1000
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

// DeIceGallons is the US gallons of diluted fluid that 1 de-icing of an
// aircraft takes, by its seats.
func DeIceGallons(seats int) int {
	switch {
	case seats < 100:
		return 250
	case seats < 250:
		return 500
	}
	return 1000
}

// DeIceCost is what 1 de-icing of an aircraft costs, in cents, by its
// seats: the fluid and the service.
//
// A de-icing service charges by the gallon of diluted fluid: "generally in
// the range of US$8 to US$12 per diluted gallon". "Deicing a large
// commercial aircraft typically consumes between 500 and 1,000 US gallons"
// (https://en.wikipedia.org/wiki/Aircraft_deicing_fluid, read on 26
// December 2026). The world has the middle of that price, 500 gallons for
// an aircraft of 100 to 249 seats, and 1,000 gallons for a larger one. No
// figure was read for an aircraft of fewer than 100 seats, and 250 gallons
// is the world's number. One magazine has "over $13,000" for a large
// aircraft (https://www.afar.com/magazine/how-does-airplane-de-icing-work).
func DeIceCost(seats int) int64 {
	return int64(DeIceGallons(seats)) * DeIceGallonCents
}

// Freezing says a weather system of a kind brings precipitation that
// freezes on an aircraft: snow or freezing rain. A system of another kind
// does not. A system that says no kind does where the world drew snow for
// it: see Cell.KindAt.
func Freezing(kind string) bool { return kind == KindSnow || kind == KindFreezingRain }

// padRate is the rate of an airport's pads, in aircraft an hour.
func (g *ground) padRate(ap string) float64 {
	return PadShare * g.rate[ap]
}

// icing is the hours in which de-icing is in force at each airport of the
// day: the hours of the weather systems that bring snow or freezing rain
// to it. A system that says such a kind brings it to each airport under
// it. A system that says no kind brings snow to the airports that the
// world drew for it.
func (p *Plan) icing() map[string][][2]int {
	var out map[string][][2]int
	for i := range p.Weather {
		c := &p.Weather[i]
		under := c.Airports
		switch {
		case Freezing(c.Kind):
		case c.Kind == "":
			under = c.Snow
		default:
			continue
		}
		for _, ap := range under {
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
	return iced(p.icing()[iata], at), p.gr.padRate(iata)
}

// SetDeIceHold sets a carrier's policy for a departure that would take off
// after its holdover time: true holds it at its gate before the de-icing,
// and false has the tower's rule. See the head of this file. The airports
// are worked again with the policy when they are next worked.
func (p *Plan) SetDeIceHold(carrier string, hold bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.iceHold[carrier] == hold {
		return
	}
	if !hold {
		delete(p.iceHold, carrier)
	} else {
		if p.iceHold == nil {
			p.iceHold = map[string]bool{}
		}
		p.iceHold[carrier] = true
	}
	p.dirty = true
}

// DeIceHold says a carrier's policy holds a departure at its gate before a
// de-icing.
func (p *Plan) DeIceHold(carrier string) bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.iceHold[carrier]
}

// deIceHolds is a copy of the carriers that have the policy.
func (p *Plan) deIceHolds() map[string]bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return copySet(p.iceHold)
}

// copySet copies a set. A set with nothing in it is no set.
func copySet(set map[string]bool) map[string]bool {
	var out map[string]bool
	for k, v := range set {
		if !v {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		out[k] = true
	}
	return out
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
	// held is the minutes for which its carrier's policy held it at its
	// gate before a de-icing, and metered says that it was held for the
	// de-icing that it now asks for. kept says that it keeps the de-icing
	// that it has, and takes its pad at the event of the end of its hold.
	held          int
	metered, kept bool
}
