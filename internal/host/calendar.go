package host

import (
	"strings"
	"sync"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// The schedule and the day.
//
// A carrier's schedule has the flights of each day of the week
// (world.Flight.Days). A flight that the schedule does not have on a day
// is not a flight of that day, and it is not a cancellation: it is not
// sold, it is not in the availability as open, and no passenger connects
// from it or to it.
//
// The world gives a carrier's systems the calendar: the day of the week
// of a date of the wire (Options.DayOfWeek). The code of this package
// does not read the carrier's list of flights. It asks for 1 of 2 lists,
// and the name says what the code means:
//
//   - flightsOn has the flights of a date. A loop about a day uses it:
//     a connection, the next flight for a bag, the availability.
//   - timetable has each flight of the week. An index and a lookup by
//     number use it.
//
// flies asks about 1 flight and a date. TestTheListOfFlightsIsReadInOnePlace
// holds the rule.

// flies reports whether the schedule has a flight on a date of the wire.
// A world whose calendar does not count flies each flight each day.
func (t *Tenant) flies(f world.Flight, day time.Time) bool {
	return fliesOn(t.dayOfWeek, f, day)
}

// Flies reports whether the carrier's schedule has a flight on a date of
// the wire.
func (t *Tenant) Flies(f world.Flight, day time.Time) bool { return t.flies(f, day) }

func fliesOn(dayOfWeek func(time.Time) (time.Weekday, bool), f world.Flight, day time.Time) bool {
	if dayOfWeek == nil {
		return true
	}
	wd, counts := dayOfWeek(day)
	return !counts || f.Flies(wd)
}

// weekdayOf is the day of the week of a date of the wire. It reports
// false when the calendar does not count.
func (t *Tenant) weekdayOf(day time.Time) (time.Weekday, bool) {
	if t.dayOfWeek == nil {
		return 0, false
	}
	return t.dayOfWeek(day)
}

// daysOn is the day of the week some days after another, or before it.
func daysOn(day time.Weekday, days int) time.Weekday {
	return time.Weekday(((int(day)+days)%7 + 7) % 7)
}

// flightsOn is the carrier's flights of a date of the wire.
func (t *Tenant) flightsOn(day time.Time) []world.Flight {
	wd, counts := t.weekdayOf(day)
	if !counts {
		return t.flights
	}
	// The schedule does not change while the carrier's systems run, so
	// the list of a day of the week is made 1 time.
	t.ofDay.mu.Lock()
	defer t.ofDay.mu.Unlock()
	if t.ofDay.made[wd] {
		return t.ofDay.by[wd]
	}
	var out []world.Flight
	for _, f := range t.flights {
		if f.Flies(wd) {
			out = append(out, f)
		}
	}
	t.ofDay.by[wd], t.ofDay.made[wd] = out, true
	return out
}

// timetable is each flight of the carrier's week.
func (t *Tenant) timetable() []world.Flight { return t.flights }

// marketedLegs is each leg of the week that the carrier markets and a
// partner flies.
func (t *Tenant) marketedLegs() map[string]world.Flight { return t.marketed }

// marketedLeg is the leg that the carrier markets under a number from a
// boarding point.
func (t *Tenant) marketedLeg(number, board string) (world.Flight, bool) {
	f, ok := t.marketed[strings.TrimLeft(number, "0")+"/"+board]
	return f, ok
}

// Markets reports the leg that the carrier sells under a number of its own
// from a boarding point and that a partner flies. The seats of such a leg
// are counted 1 time, in the inventory of the carrier that flies it.
func (t *Tenant) Markets(number, board string) (world.Flight, bool) {
	return t.marketedLeg(number, board)
}

// marketedBy is the legs that a carrier markets, by number and boarding
// point.
func marketedBy(legs []world.Flight) map[string]world.Flight {
	out := map[string]world.Flight{}
	for _, f := range legs {
		out[strings.TrimLeft(f.MarketingNumber, "0")+"/"+f.From] = f
	}
	return out
}

// rushFlight is the carrier's next flight of a date over the sector of a
// flight, for the bags that the flight left behind.
func (t *Tenant) rushFlight(f world.Flight, day time.Time) (world.Flight, bool) {
	return rushFlightFor(t.flightsOn(day), f)
}

// dayLists keeps the flights of each day of the week.
type dayLists struct {
	mu   sync.Mutex
	by   [7][]world.Flight
	made [7]bool
}

// dayOfWire is the date that a message writes as 26JAN: the date with
// that day and month that is nearest to a known date.
func dayOfWire(wire string, near time.Time) (time.Time, bool) {
	d, err := time.Parse("02Jan", strings.TrimSpace(wire))
	if err != nil {
		return time.Time{}, false
	}
	var best time.Time
	for year := near.Year() - 1; year <= near.Year()+1; year++ {
		c := time.Date(year, d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
		if best.IsZero() || c.Sub(near).Abs() < best.Sub(near).Abs() {
			best = c
		}
	}
	return best, true
}

// onItsDays has an inventory know the days of each flight. A flight has
// no cabins on a date that the schedule does not have it. The inventory
// then answers a request for a seat with UN, which says that the flight
// does not operate, and has no line for the flight in its availability.
func onItsDays(cabins func(carrier, flightNum, wireDate, board string) (map[string]int, bool), carrier string, flights []world.Flight, dayOfWeek func(time.Time) (time.Weekday, bool), near time.Time) func(carrier, flightNum, wireDate, board string) (map[string]int, bool) {
	if dayOfWeek == nil {
		return cabins
	}
	type leg struct{ num, board string }
	byLeg, first := map[leg]world.Flight{}, map[string]world.Flight{}
	for _, f := range flights {
		num := strings.TrimLeft(f.Number, "0")
		if f.Carrier != carrier && f.Marketing == carrier {
			num = strings.TrimLeft(f.MarketingNumber, "0")
		}
		byLeg[leg{num, f.From}] = f
		if _, ok := first[num]; !ok {
			first[num] = f
		}
	}
	return func(cr, flightNum, wireDate, board string) (map[string]int, bool) {
		num := strings.TrimLeft(flightNum, "0")
		f, known := byLeg[leg{num, board}]
		if board == "" {
			f, known = first[num]
		}
		if day, ok := dayOfWire(wireDate, near); known && ok && !fliesOn(dayOfWeek, f, day) {
			return nil, false
		}
		return cabins(cr, flightNum, wireDate, board)
	}
}
