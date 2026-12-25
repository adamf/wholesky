package sim

import (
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

// calendarDay is the date of the day that the world flies, and the zero
// time for a world whose calendar does not count.
func (s *Sim) calendarDay() time.Time {
	if !s.calendar || s.fate == nil {
		return time.Time{}
	}
	return s.fate.CalendarDay()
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

// syncCalendar gives the plan the date of the world's day, when the
// world learned its day after the plan was built: from its state file. A
// region of a world on several machines does not take the date from the
// core: it has the calendar of its own start.
func (s *Sim) syncCalendar() {
	if !s.calendar || s.fate == nil {
		return
	}
	_, date := s.Day()
	s.fate.SetCalendar(s.Manifest, delayFor, date)
}
