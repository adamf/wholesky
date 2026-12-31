package sim

import (
	"strings"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// The operating day of a carrier.
//
// The world has 1 clock, in UTC. A carrier does not live by it: its day
// begins at its own quiet minute of the UTC day (world.Carrier.DayStart),
// near 04:00 by the clock of its hub, and is 24 hours long. A flight's
// minutes count from 00:00 UTC of the UTC day in which that operating day
// begins, so a departure after the UTC midnight has a minute over 1,440.
//
// At the UTC day D and the UTC minute m, a carrier is in its operating
// day D when m is at or after its DayStart, and in its day D-1 before
// that. Its minute of that day is m, or m + 1,440 before its DayStart.
// The minute of a carrier is thus a minute of its flights: a comparison
// with DepMin or ArrMin needs no more arithmetic.
//
// So the code of this package does not read the clock, the day number,
// the day's plan or the date of the wire itself. It asks 1 of 2 kinds of
// question, and the name says what the code means:
//
//   - A question about a carrier's day has the carrier's code: minuteOf,
//     minuteAt, posOf, dayOf, dayBegins, dayEnds, dayPlan, dateOf, and for a
//     flight flightPlan and fateOf. Each thing that a carrier does, and
//     each thing that is done to 1 flight, asks these.
//   - A question about the UTC day of the world has utc in its name:
//     utcMinute, utcPos, utcDay, utcPlan, utcDate. The loop of the day,
//     the weather, an airport that 2 carriers share and a page of the
//     whole world ask these.
//
// dayMinutes is the length of a day. A bound of a carrier's day is
// dayBegins or dayEnds, and not 0 or 1,440.
//
// With DayStart 0 for each carrier the 2 kinds have the same answer, and
// that is the schedule by the UTC clock. TestTheDayIsReadInOnePlace
// holds the rule: a raw read outside this file fails it, and so does a
// new question about the UTC day that nobody has looked at.

// dayMinutes is the minutes of a day.
const dayMinutes = 24 * 60

// utcPos is the position of the world's clock at a moment of the wall
// clock: the minutes after 00:00 UTC of the world's day, with their
// fraction.
func (s *Sim) utcPos(at time.Time) float64 { return s.clock.Pos(at) }

// utcMinute is the minute of the UTC day at the present, or -1 before the
// world has a clock.
func (s *Sim) utcMinute() int {
	if s.clock == nil {
		return -1
	}
	return int(s.clock.Pos(time.Now()))
}

// utcDay is the number of the world's UTC day, zero on its first day.
func (s *Sim) utcDay() int64 {
	if s.econ == nil {
		return 0
	}
	return s.econ.utcDay()
}

// utcDay is the number of the world's UTC day as the world's money has
// it: the day of the fuel market, of the hedges and of the ledgers.
func (e *economy) utcDay() int64 { return e.day.Load() }

// setUTCDay gives the world's money the number of a UTC day: that of a
// saved world, or of the core of a world on several machines.
func (e *economy) setUTCDay(day int64) { e.day.Store(day) }

// turnUTCDay moves the number of the world's UTC day on by 1.
func (s *Sim) turnUTCDay() { s.econ.day.Add(1) }

// setUTCDay gives the world the number of the UTC day that another
// machine has: the core of a world on several machines.
func (s *Sim) setUTCDay(day int64) { s.econ.setUTCDay(day) }

// utcDate is the date of the wire that the world sells and flies.
func (s *Sim) utcDate() time.Time { return s.BookingDate }

// utcPlan is the plan of the world's UTC day: each flight of each
// carrier at its own minutes.
func (s *Sim) utcPlan() *dayplan.Plan { return s.fate }

// setUTCPlan gives the world the plan of its UTC day.
func (s *Sim) setUTCPlan(p *dayplan.Plan) { s.fate = p }

// planned reports whether the world has a plan of the day.
func (s *Sim) planned() bool { return s.fate != nil }

// minute and today are the names of utcMinute and utcDay from before a
// carrier had a day of its own. The tests of that time read them.
func (s *Sim) minute() int  { return s.utcMinute() }
func (s *Sim) today() int64 { return s.utcDay() }

// dayBegins is the minute of the UTC day at which a carrier's operating
// day begins: 0 for a carrier of a schedule by the UTC clock, and 0 for
// a code that the world does not have.
func (s *Sim) dayBegins(code string) int {
	c, ok := s.carriers[code]
	if !ok {
		c = s.carriers[strings.ToUpper(code)]
	}
	return c.DayStart
}

// dayEnds is the minute at which a carrier's operating day ends: the
// first minute that is not of the day.
func (s *Sim) dayEnds(code string) int { return s.dayBegins(code) + dayMinutes }

// minuteAt is a carrier's minute of its operating day at a minute of the
// UTC day: the same minute at or after the carrier's DayStart, and that
// minute and 1,440 before it, when the carrier is still in the day
// before. A minute under 0 is no minute and stays as it is.
func (s *Sim) minuteAt(code string, utc int) int {
	if utc >= 0 && utc < s.dayBegins(code) {
		return utc + dayMinutes
	}
	return utc
}

// minuteOf is a carrier's minute of its operating day at the present, or
// -1 before the world has a clock.
func (s *Sim) minuteOf(code string) int { return s.minuteAt(code, s.utcMinute()) }

// posOf is a carrier's position in its operating day at a moment of the
// wall clock: its minute, with the fraction of the world's clock.
func (s *Sim) posOf(code string, at time.Time) float64 {
	pos := s.utcPos(at)
	if pos < float64(s.dayBegins(code)) {
		return pos + dayMinutes
	}
	return pos
}

// dayOf is the number of a carrier's operating day at the present: the
// number of the world's UTC day at or after the carrier's DayStart, and
// 1 less before it.
func (s *Sim) dayOf(code string) int64 {
	day := s.utcDay()
	if m := s.utcMinute(); m >= 0 && m < s.dayBegins(code) {
		return day - 1
	}
	return day
}

// dayPlan is the plan of a carrier's operating day. The world has 1 plan
// at a time now, the plan of its UTC day, and each carrier reads it.
func (s *Sim) dayPlan(code string) *dayplan.Plan { return s.fate }

// flightPlan is the plan that has a flight: the plan of the operating day
// of the carrier that sells it, in whose schedule the flight is.
func (s *Sim) flightPlan(f world.Flight) *dayplan.Plan { return s.dayPlan(f.Carrier) }

// fateOf is what the plan of its day has for a flight.
func (s *Sim) fateOf(f world.Flight) dayplan.Flight { return s.flightPlan(f).Of(f) }

// dateOf is the date of the wire of a carrier's operating day: the date
// of its bookings, of its messages and of what its pages show. The world
// sells and flies 1 date of the wire again and again, and each carrier
// has that date now.
func (s *Sim) dateOf(code string) time.Time { return s.BookingDate }

// Fate is the plan of the world's UTC day.
func (s *Sim) Fate() *dayplan.Plan { return s.utcPlan() }

// Pos is the minute of the UTC day at the present.
func (s *Sim) Pos() int { return int(s.utcPos(time.Now())) }
