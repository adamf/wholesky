package sim

import (
	"math"
	"sync"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// The calendar of a world.
//
// A world sells and flies 1 date of the wire, again and again
// (Sim.BookingDate). Its days still have a calendar: the world's day
// number counts from 0, and the date of day 0 is the date of the start
// of the economy (Sim.Day). With Options.Calendar that date has a day of
// the week and a month that count.
//
//   - A flight flies on its days (world.Flight.Days). The day's plan has
//     the date, and moves it on by 1 day at each midnight
//     (dayplan.Plan.Calendar). A flight that is off is not flown, is not
//     sold and is not in the day's fill.
//   - The travellers of a day follow its day of the week and its month
//     (internal/market, DayDemand).
//   - A carrier's record of a flight is of the days of 1 kind: busy days
//     or quiet days (internal/rm, Kind).
//
// The date of the weather, of each flight's own delay and of each
// message stays the date of the wire.

// The schedule and the day.
//
// The schedule of a carrier has the flights of each day of the week.
// The flights of 1 day are fewer: a flight that is off that day is not a
// flight of the day, and it is not a cancellation. Nothing flies it,
// counts it, sells it or sends a message about it.
//
// So the code of this package does not read Sim.Flights. It asks for 1 of
// 2 lists, and the name says what the code means:
//
//   - flying has the carrier's flights of today. A loop about the day
//     uses it: what leaves, what is late, what a passenger can take, what
//     the day costs and earns.
//   - timetable has each flight of the carrier's week. An index, a lookup
//     by number and a view of the schedule use it.
//
// flyingOn has the flights of another date of the wire, for tomorrow.
// fliesOn asks about 1 flight. A carrier's own systems (internal/host)
// get the same calendar from weekdayOn, as host.Options.DayOfWeek.
// TestTheScheduleIsReadInOnePlace holds the rule.

// calendarDay is the date of the day that the world flies, and the zero
// time for a world whose calendar does not count.
func (s *Sim) calendarDay() time.Time {
	return s.utcPlan().CalendarDay()
}

// weekdayOn is the day of the week of a date of the wire. The world
// flies 1 date of the wire again and again, and the calendar says which
// day that date is now: the date after it is tomorrow. It reports false
// for a world whose calendar does not count: each flight then flies each
// day.
func (s *Sim) weekdayOn(date time.Time) (time.Weekday, bool) {
	day := s.calendarDay()
	if day.IsZero() {
		return 0, false
	}
	days := int(math.Round(date.Sub(s.utcDate()).Hours() / 24))
	return day.AddDate(0, 0, days).Weekday(), true
}

// calendarDayOf is the date of the operating day that a carrier flies: the
// date of the plan of its day, and in a world by the local clock the date
// at its hub when that day begins (dayplan.Days).
func (s *Sim) calendarDayOf(code string) time.Time {
	if !s.localClock() {
		return s.calendarDay()
	}
	p := s.dayPlan(code)
	return p.Days().Date(code, p.CalendarDay())
}

// weekdayOf is weekdayOn for a carrier: the day of the week of a date of
// the wire in the carrier's own calendar.
func (s *Sim) weekdayOf(code string, date time.Time) (time.Weekday, bool) {
	if !s.localClock() {
		return s.weekdayOn(date)
	}
	day := s.calendarDayOf(code)
	if day.IsZero() {
		return 0, false
	}
	days := int(math.Round(date.Sub(s.dateOf(code)).Hours() / 24))
	return day.AddDate(0, 0, days).Weekday(), true
}

// fliesOn reports whether the schedule has a flight on a date of the
// wire.
func (s *Sim) fliesOn(f world.Flight, date time.Time) bool {
	day, counts := s.weekdayOf(f.Carrier, date)
	return !counts || f.Flies(day)
}

// tomorrow is the date of the wire after the date that the world flies.
func (s *Sim) tomorrow() time.Time { return s.utcDate().AddDate(0, 0, 1) }

// flying is the carrier's flights of today: those that the schedule has
// on today's day of the week.
func (s *Sim) flying(code string) []world.Flight {
	return s.flyingOn(code, s.dateOf(code))
}

// flyingOn is the carrier's flights of a date of the wire.
func (s *Sim) flyingOn(code string, date time.Time) []world.Flight {
	all := s.Flights[code]
	day, counts := s.weekdayOf(code, date)
	if !counts || len(all) == 0 {
		return all
	}
	// The schedule does not change while a world runs, so the list of a
	// day of the week is made 1 time. A list of another schedule is
	// made again.
	s.ofDay.mu.Lock()
	defer s.ofDay.mu.Unlock()
	if s.ofDay.by[day] == nil {
		s.ofDay.by[day] = map[string]dayList{}
	}
	if l, ok := s.ofDay.by[day][code]; ok && l.n == len(all) && l.first == &all[0] {
		return l.flights
	}
	var out []world.Flight
	for _, f := range all {
		if f.Flies(day) {
			out = append(out, f)
		}
	}
	s.ofDay.by[day][code] = dayList{n: len(all), first: &all[0], flights: out}
	return out
}

// perDay is the share of the days of a week on which a flight flies: 1
// for a flight that flies each day, and 1 in a world whose calendar does
// not count. A figure for a day of the schedule that is of no 1 day uses
// it: the plan of a carrier's costs, a year's revenue, the flights a day
// in a market. The flights of the week, counted as the flights of a day,
// have each flight on each day.
func (s *Sim) perDay(f world.Flight) float64 {
	if s.calendarDay().IsZero() {
		return 1
	}
	return float64(f.DaysAWeek()) / 7
}

// timetable is each flight of the carrier's week.
func (s *Sim) timetable(code string) []world.Flight { return s.Flights[code] }

// timetables is the week of each carrier, by its code.
func (s *Sim) timetables() map[string][]world.Flight { return s.Flights }

// everyFlight is each flight of the week of each carrier, in 1 list.
func (s *Sim) everyFlight() []world.Flight { return s.Manifest.Flights }

// dayLists keeps the flights of each day of the week, by carrier.
type dayLists struct {
	mu sync.Mutex
	by [7]map[string]dayList
}

// dayList is the flights of 1 carrier on 1 day of the week, with the
// schedule's list that it was made from.
type dayList struct {
	n       int
	first   *world.Flight
	flights []world.Flight
}

// flightsOn is the flights of the carriers that this machine runs that
// fly on a date of the calendar. The zero time has each flight.
func (s *Sim) flightsOn(day time.Time) []world.Flight {
	var out []world.Flight
	for code, fs := range s.Flights {
		if _, ok := s.Tenants[code]; !ok {
			continue
		}
		for _, f := range fs {
			if day.IsZero() || f.Flies(day.Weekday()) {
				out = append(out, f)
			}
		}
	}
	return out
}

// planDate is the date that the plan of the world's day has: the date of
// the world's day number, and the zero time for a world whose calendar
// does not count. The world has 1 count of its days, the number of the
// day (Sim.Day), and the plan takes its date from it: at the start, at
// each midnight and when a saved day goes back.
func (s *Sim) planDate() time.Time {
	if !s.calendar {
		return time.Time{}
	}
	if s.econ == nil {
		// A world with no day number: the plan counts the days.
		return s.calendarDay()
	}
	_, date := s.Day()
	return date
}

// planNewDay works the plan out for a new day, on the date of the
// world's day number.
func (s *Sim) planNewDay() {
	if s.calendar && s.econ != nil {
		s.utcPlan().RebuildOn(s.Manifest, s.drawOf(), s.planDate())
		return
	}
	// With no day number the plan moves its own date on by 1 day, when
	// it has one.
	s.utcPlan().Rebuild(s.Manifest, s.drawOf())
}

// syncCalendar gives the plan the date of the world's day, when the
// world learned its day after the plan was built: from its state file. A
// region of a world on several machines does not take the date from the
// core: it has the calendar of its own start.
func (s *Sim) syncCalendar() {
	if !s.calendar || !s.planned() {
		return
	}
	s.utcPlan().SetCalendar(s.Manifest, s.drawOf(), s.planDate())
	// The plan of the day before, of a world by the local clock, has the
	// date before it.
	s.od.mu.RLock()
	was := s.od.was
	s.od.mu.RUnlock()
	if was != nil {
		was.SetCalendar(s.Manifest, s.drawOf(), s.planDate().AddDate(0, 0, -1))
	}
}
