package sim

import (
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/fuel"
	"github.com/adamf/wholesky/internal/world"
)

// weekWorld is handWorld on a schedule with days: UA3 ORD-LAX and UA4
// LAX-ORD of the 5 legs of N1 fly on the days 13457, so that they are
// off on a Tuesday and on a Saturday. The economy starts on Monday 25
// January 2027, and the world is on the day with the number given: day
// 1 is the Tuesday. With calendar false the plan has no date.
func weekWorld(calendar bool, dayNumber int64) (*Sim, *world.Manifest) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := handLine()
	m.Flights[2].Days, m.Flights[3].Days = "13457", "13457"
	s := handWorld(m, day, nil)
	s.calendar, s.BookingDate = calendar, day
	s.econ = &economy{fuel: fuel.New(time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC), 1)}
	s.econ.day.Store(dayNumber)
	if calendar {
		s.fate = dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Staff: s.Workforce, Calendar: s.planDate()})
	}
	return s, m
}

// The world has 1 count of its days, and the plan has the date of that
// day. Monday 25 January 2027 is day 0, so day 1 is a Tuesday: UA3 and UA4
// are off, and 3 of the 5 flights fly.
//
// A world that stops on the Tuesday at 0500 and starts again after a
// midnight that is not in its books begins a new day with the number 1:
// the plan of the new day is of the Tuesday. Before, the plan counted the
// midnight by itself and flew the Wednesday, 1 day ahead of the date of
// each export and each fare from then on. When the books have the
// midnight, the day has the number 2 and the plan is of the Wednesday:
// 5 flights fly. At a midnight the world gives the plan the date too: a
// world on day 3 that turns to day 4 flies the Friday.
func TestThePlanHasTheDateOfTheWorldsDay(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	a, m := weekWorld(true, 1)
	if got := a.calendarDay(); !got.Equal(tuesday) || len(a.flying("UA")) != 3 || !a.fate.Of(m.Flights[2]).Off {
		t.Fatalf("day 1 is %s with %d flights", got.Format("Monday 2 January"), len(a.flying("UA")))
	}
	st, rec := a.dayNow(true)

	b, _ := weekWorld(true, 1)
	did := b.applyDay(dayStamp{Pos: 5 * 60, HasEcon: true, EconDay: 1}, &st, rec, 6*60+40, 1500)
	if !strings.HasPrefix(did, "the clock passed midnight while the world was down") {
		t.Fatalf("the world that starts after a midnight: %s", did)
	}
	if got := b.calendarDay(); !got.Equal(tuesday) || !got.Equal(b.planDate()) || len(b.flying("UA")) != 3 || !b.fate.Of(m.Flights[2]).Off {
		t.Errorf("the new day of a world on day 1 is %s with %d flights, want the Tuesday with 3", got.Format("Monday 2 January"), len(b.flying("UA")))
	}

	c, _ := weekWorld(true, 2)
	did = c.applyDay(dayStamp{Pos: 5 * 60, HasEcon: true, EconDay: 1}, &st, rec, 5*60+10, 10)
	if !strings.HasPrefix(did, "the clock passed midnight while the world was down") {
		t.Fatalf("the world whose books have the midnight: %s", did)
	}
	if got := c.calendarDay(); got.Weekday() != time.Wednesday || len(c.flying("UA")) != 5 || c.fate.Of(m.Flights[2]).Off {
		t.Errorf("the new day of a world on day 2 is %s with %d flights, want the Wednesday with 5", got.Format("Monday 2 January"), len(c.flying("UA")))
	}

	c.econ.day.Store(3)
	c.newDay()
	if got := c.calendarDay(); got.Weekday() != time.Friday || !got.Equal(c.planDate()) {
		t.Errorf("after the midnight of day 3 the plan is of %s, want Friday 29 January", got.Format("Monday 2 January"))
	}
}

// A saved day continues in a world whose day is of the same date. The
// fates of a saved day are of its day of the week: which flights fly, and
// the lines of the aircraft.
//
// A day that was saved on the Tuesday does not continue in a world with
// no calendar: the day is built from the schedule, the plan has no date,
// no flight is off and each of the 5 flights flies. Before, the plan took
// the date of the saved day, and the world flew by the calendar with the
// option not set. A day that was saved with no calendar does not continue
// in a world that is on the Tuesday: the plan has UA3 and UA4 off, as the
// list of the day's flights has. Before, the fates were of the saved day,
// with each flight to fly, and the day's loop passed over 2 of them. The
// day that was saved on the Tuesday continues in a world on the Tuesday.
func TestASavedDayOfAnotherDateDoesNotContinue(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	dated, m := weekWorld(true, 1)
	withDate, recDate := dated.dayNow(true)
	plain, _ := weekWorld(false, 1)
	noDate, recNone := plain.dayNow(true)
	if !withDate.Plan.Calendar.Equal(tuesday) || !noDate.Plan.Calendar.IsZero() {
		t.Fatalf("the saved days have the dates %s and %s", withDate.Plan.Calendar, noDate.Plan.Calendar)
	}

	b, _ := weekWorld(false, 1)
	did := b.applyDay(dayStamp{Pos: 5 * 60}, &withDate, recDate, 5*60+10, 10)
	if !strings.HasPrefix(did, "the saved day is of Tuesday 26 January 2027 in the calendar, and the world's day is of no date: the day is built from the schedule") {
		t.Errorf("a world with no calendar took the saved Tuesday: %s", did)
	}
	if got := b.calendarDay(); !got.IsZero() || b.fate.Of(m.Flights[2]).Off || len(b.flying("UA")) != 5 {
		t.Errorf("the world with no calendar has the date %s, UA3 off %v and %d flights", got, b.fate.Of(m.Flights[2]).Off, len(b.flying("UA")))
	}

	c, _ := weekWorld(true, 1)
	did = c.applyDay(dayStamp{Pos: 5 * 60}, &noDate, recNone, 5*60+10, 10)
	if !strings.HasPrefix(did, "the saved day is of no date in the calendar, and the world's day is of Tuesday 26 January 2027: the day is built from the schedule") {
		t.Errorf("a world on the Tuesday took the day that was saved with no calendar: %s", did)
	}
	if got := c.calendarDay(); !got.Equal(tuesday) || !c.fate.Of(m.Flights[2]).Off || !c.fate.Of(m.Flights[3]).Off || len(c.flying("UA")) != 3 {
		t.Errorf("the world on the Tuesday has the date %s, UA3 off %v and %d flights", got, c.fate.Of(m.Flights[2]).Off, len(c.flying("UA")))
	}

	d, _ := weekWorld(true, 1)
	if did = d.applyDay(dayStamp{Pos: 5 * 60}, &withDate, recDate, 5*60+10, 10); strings.Contains(did, "built from the schedule") || strings.Contains(did, "midnight") {
		t.Errorf("a world on the Tuesday did not continue the saved Tuesday: %s", did)
	}
	if !d.calendarDay().Equal(tuesday) || len(d.flying("UA")) != 3 {
		t.Errorf("the world that continues the Tuesday is on %s", d.calendarDay())
	}
	// Only the world that continues a saved day has the books of that
	// day.
	if !d.dayContinues || b.dayContinues || c.dayContinues {
		t.Errorf("the worlds say that they continue a saved day: %v, %v and %v; want true for the last only", b.dayContinues, c.dayContinues, d.dayContinues)
	}
}

// A world that starts and finds the books of its date keeps them when the
// day is not new. With the calendar it keeps them when it continues a
// saved day: the books of the wire's date are of 1 day of the week. A
// world with no calendar keeps them whether it continues a day or not.
func TestAWorldKeepsTheBooksOfADayThatItContinues(t *testing.T) {
	for _, c := range []struct {
		refill, calendar, continues, want bool
	}{
		{false, true, false, false}, {false, true, true, true},
		{false, false, false, true}, {false, false, true, true},
		{true, true, true, false}, {true, false, false, false},
	} {
		if got := booksKept(c.refill, c.calendar, c.continues); got != c.want {
			t.Errorf("a new day %v, the calendar %v, a saved day that continues %v: the books are kept %v, want %v", c.refill, c.calendar, c.continues, got, c.want)
		}
	}
}
