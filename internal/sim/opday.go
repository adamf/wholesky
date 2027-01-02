package sim

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/adamf/wholesky/internal/airline"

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
// The world keeps which carriers are in the day before (opDays). The loop
// of the day sets it: each carrier at 00:00 UTC, and a carrier leaves it
// when the loop turns the carrier's day (roll.go). The plan of the day
// before stays alive for those carriers, so the world has 2 plans for
// some hours of each UTC day. A world by the UTC clock has no carrier in
// the day before, and 1 plan.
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

// opDays is the state of the carriers' operating days in a world by the
// local clock.
type opDays struct {
	// any says 1 carrier or more is in the day before the UTC day. The
	// questions about a carrier's day read it first: a world by the UTC
	// clock pays no lock for them. swaps says the world has a new plan at
	// each 00:00 UTC, as a world by the local clock has: the plan of the
	// UTC day is then read under mu. A world by the UTC clock has 1 plan
	// from its start, and builds each day in it.
	any   atomic.Bool
	swaps atomic.Bool
	mu    sync.RWMutex
	// back is the carriers that are in the operating day before the UTC
	// day of the world, and was the plan of that day.
	back map[string]bool
	was  *dayplan.Plan
	// ending is the plan of the day that ends, while the rosters of the
	// carriers whose day turns close that day (turnRosters). It is nil at
	// each other moment.
	ending atomic.Pointer[dayplan.Plan]
	// from is the minute before the first minute that the loop has not
	// flown for a carrier whose day just turned. started is when each
	// carrier's day began, by the wall clock. closed is the scorecard
	// with which each carrier's last day closed. Only the loop of the day
	// reads and writes the 3.
	from    map[string]int
	started map[string]time.Time
	closed  map[string]airline.Scorecard
	// settle says the UTC day has turned and the world has not yet settled
	// the day that ended. settling counts the settlements at work.
	settle   bool
	settling sync.WaitGroup
	// opts is the options with which the world's first plans were built.
	opts dayplan.Options
	// fresh is the carriers that were in the day before when the world
	// started and have not begun a day since: the first day that each
	// begins is built from the schedule (bootPlans).
	fresh map[string]bool
	// rolledDown is the carriers whose day began while the world was down
	// (daystate.go). The books that a world keeps over a restart have the
	// day that ended for them: the loop writes their books when it starts.
	rolledDown map[string]bool
	// local is the answer of localClock.
	local     bool
	localOnce sync.Once
}

// localClock reports whether the world's schedule is by the local clock
// of each airport: the manifest says so (world.Manifest.Clock).
func (s *Sim) localClock() bool {
	s.od.localOnce.Do(func() {
		s.od.local = s.Manifest != nil && s.Manifest.Clock == world.ClockLocal
	})
	return s.od.local
}

// isBack reports whether a carrier is in the operating day before the UTC
// day of the world.
func (s *Sim) isBack(code string) bool {
	if !s.od.any.Load() {
		return false
	}
	s.od.mu.RLock()
	defer s.od.mu.RUnlock()
	return s.od.back[code] || s.od.back[strings.ToUpper(code)]
}

// setBack says which carriers are in the day before the UTC day, with the
// plan of that day. No carrier and no plan is the state of a world in
// which each carrier is in the UTC day.
func (s *Sim) setBack(back map[string]bool, was *dayplan.Plan) {
	s.od.mu.Lock()
	s.od.back, s.od.was = back, was
	if len(back) == 0 {
		s.od.back, s.od.was = nil, nil
	}
	s.od.any.Store(len(back) > 0)
	s.od.mu.Unlock()
}

// daysFromClock puts each carrier in its operating day by the world's
// clock: in the day before when the clock is before its DayStart. A world
// does this 1 time, when it starts, and the loop of the day moves each
// carrier on from there. was is the plan of the day before.
func (s *Sim) daysFromClock(was *dayplan.Plan) {
	back := map[string]bool{}
	if m := s.utcMinute(); m >= 0 {
		for code, c := range s.carriers {
			if m < c.DayStart {
				back[code] = true
			}
		}
	}
	s.setBack(back, was)
}

// livePlan is a plan that a carrier reads now, with the minutes from
// 00:00 UTC of the plan's day to 00:00 UTC of the world's day: 0 for the
// plan of the UTC day and 1,440 for the plan of the day before.
type livePlan struct {
	*dayplan.Plan
	shift int
}

// livePlans is each plan that a carrier reads now: the plan of the UTC
// day, and the plan of the day before while a carrier is in it. A thing
// that happens at a UTC moment is given to each of them, at its own
// minute.
func (s *Sim) livePlans() []livePlan {
	out := []livePlan{{s.utcPlan(), 0}}
	if s.od.any.Load() {
		s.od.mu.RLock()
		if s.od.was != nil {
			out = append(out, livePlan{s.od.was, dayMinutes})
		}
		s.od.mu.RUnlock()
	}
	return out
}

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
func (s *Sim) utcPlan() *dayplan.Plan {
	if !s.od.swaps.Load() {
		return s.fate
	}
	// A world by the local clock has a new plan at each 00:00 UTC, and
	// the desks read the plan beside the loop.
	s.od.mu.RLock()
	defer s.od.mu.RUnlock()
	return s.fate
}

// setUTCPlan gives the world the plan of its UTC day.
func (s *Sim) setUTCPlan(p *dayplan.Plan) {
	s.od.mu.Lock()
	s.fate = p
	s.od.mu.Unlock()
}

// planned reports whether the world has a plan of the day.
func (s *Sim) planned() bool { return s.utcPlan() != nil }

// readersOf is the flights of a list whose carriers read a plan now. Each
// plan has each flight, and a thing that a plan says of a flight is for
// the carrier only when the carrier is in the day of that plan.
func (s *Sim) readersOf(p livePlan, flights []world.Flight) []world.Flight {
	if !s.od.any.Load() {
		return flights
	}
	var out []world.Flight
	for _, f := range flights {
		if s.flightPlan(f) == p.Plan {
			out = append(out, f)
		}
	}
	return out
}

// inEachPlan gives a thing that happens at a UTC moment to each live plan,
// and returns the flights that it changed for the carriers that read the
// plan. do has the plan and the minutes from 00:00 UTC of the plan's day
// to 00:00 UTC of the world's day.
func (s *Sim) inEachPlan(do func(p livePlan) []world.Flight) []world.Flight {
	var changed []world.Flight
	for _, p := range s.livePlans() {
		changed = append(changed, s.readersOf(p, do(p))...)
	}
	return changed
}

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
// UTC day: the same minute, and that minute and 1,440 while the carrier
// is still in the day before. A minute under 0 is no minute and stays as it is.
func (s *Sim) minuteAt(code string, utc int) int {
	if utc >= 0 && s.isBack(code) {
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
	if s.isBack(code) {
		return pos + dayMinutes
	}
	return pos
}

// dayOf is the number of a carrier's operating day at the present: the
// number of the world's UTC day at or after the carrier's DayStart, and
// 1 less before it.
func (s *Sim) dayOf(code string) int64 {
	day := s.utcDay()
	if s.isBack(code) {
		return day - 1
	}
	return day
}

// dayPlan is the plan of a carrier's operating day: the plan of the UTC
// day, or the plan of the day before for a carrier that is still in it.
func (s *Sim) dayPlan(code string) *dayplan.Plan {
	if !s.od.any.Load() {
		return s.utcPlan()
	}
	s.od.mu.RLock()
	defer s.od.mu.RUnlock()
	if s.od.was != nil && (s.od.back[code] || s.od.back[strings.ToUpper(code)]) {
		return s.od.was
	}
	return s.fate
}

// flightPlan is the plan that has a flight: the plan of the operating day
// of the carrier that sells it, in whose schedule the flight is.
func (s *Sim) flightPlan(f world.Flight) *dayplan.Plan { return s.dayPlan(f.Carrier) }

// fateOf is what the plan of its day has for a flight.
func (s *Sim) fateOf(f world.Flight) dayplan.Flight { return s.flightPlan(f).Of(f) }

// dateOf is the date of the wire of a carrier's operating day: the date
// of its bookings, of its messages and of what its pages show. The world
// sells and flies 1 date of the wire again and again. In a world by the
// UTC clock each carrier has that date. In a world by the local clock a
// carrier has the date at its hub at the minute that its day begins,
// which is that date or the date after (dayplan.Days): each of its days
// has the same date of the wire.
func (s *Sim) dateOf(code string) time.Time {
	if !s.localClock() {
		return s.BookingDate
	}
	return s.utcPlan().Days().Date(code, s.BookingDate)
}

// clockMinute is the minute of the day at which a flight leaves by the
// clock of its airport: the time that a traveller sees, and the hour that
// a traveller wants is compared with it. In a world by the UTC clock it is
// the flight's minute of the UTC day.
func (s *Sim) clockMinute(f world.Flight) int {
	if !s.localClock() {
		return f.DepMin
	}
	c := s.utcPlan().Days().ClockAt(f.From, f.DepMin)
	return c.Hour()*60 + c.Minute()
}

// fuelDay is the day of the fuel market of a carrier's operating day. The
// fuel market has 1 price for each UTC date. A carrier pays, for each
// flight of an operating day, the price of the date of that day: the date
// at its hub when the day begins, which is the UTC date or the date after.
func (s *Sim) fuelDay(code string) int {
	// The days are counted from the date of day 0 of the economy, which
	// is the earliest date that a carrier of the world has. Until 1
	// January 2027 they were counted from the date of the wire, which no
	// carrier has in a world whose carriers are each in the date after.
	first := s.BookingDate
	if s.econ != nil && !s.econ.first.IsZero() {
		first = s.econ.first
	}
	ahead := int(s.dateOf(code).Sub(first).Hours()/24 + 0.5)
	return int(s.dayOf(code)) + ahead
}

// utcOf is a minute of a carrier's operating day as a minute of the UTC
// day of the world: 1,440 less for a carrier that is in the day before.
// The flights of 2 carriers are compared by it: they are at 1 moment when
// they have 1 minute of the UTC day.
func (s *Sim) utcOf(code string, minute int) int {
	if s.isBack(code) {
		return minute - dayMinutes
	}
	return minute
}

// nowOf is the present as a minute of a carrier's operating day, from the
// present as a minute of the UTC day that a caller has read.
func (s *Sim) nowOf(code string, utc int) int { return s.minuteAt(code, utc) }

// dayDate is the date of the wire of a carrier's day, for a step of the
// loop that has the date of the world: that date in a world by the UTC
// clock, where the loop and a test give the date that they fly.
func (s *Sim) dayDate(code string, world time.Time) time.Time {
	if !s.localClock() {
		return world
	}
	return s.dateOf(code)
}

// Fate is the plan of the world's UTC day.
func (s *Sim) Fate() *dayplan.Plan { return s.utcPlan() }

// Pos is the minute of the UTC day at the present.
func (s *Sim) Pos() int { return int(s.utcPos(time.Now())) }

// booksGo says the book of a day goes whole when the day ends. It is the
// 1 place that says so: the turn of the UTC day (wrapDay) and the turn of
// a carrier's own day (rollCarriers) ask it. It is here, with the date of
// a day: the question is what a date of the wire is after a turn. The
// calendar of the world counts for each carrier or for none, so the UTC
// day answers for a carrier too.
//
// The world flies 1 date of the wire again and again, so a record of the
// day that ended names the dates of the day that begins. 2 kinds of
// world cannot keep such a record:
//
//   - A world that writes its books again for each day (Options.Fill).
//     The new bookings have the locators of the day before.
//   - A world whose calendar counts (Options.Calendar). Each date of the
//     wire is the day after at the turn (weekdayOn). A place that was
//     sold on a Monday is a place on a Tuesday, on which the flight can
//     be off: the cabin then has bookings and no seat.
//
// Until 1 January 2027 only the first kind gave its books up. A world
// with the calendar and no fill kept each record for 1 day more. In 2
// live worlds of 12 carriers each, /invariants.json had 7 cabins and 5
// cabins sold over 0 seats after the first midnight.
//
// A world with no fill and no calendar keeps its records for 1 day more,
// as before: each flight flies each day there, and no cabin loses its
// seats at a turn (docs/known-defects.md).
func (s *Sim) booksGo() bool {
	return s.fill > 0 || !s.calendarDay().IsZero()
}
