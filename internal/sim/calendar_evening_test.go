package sim

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// A flight that leaves in the first hours of a day has its first steps on
// the evening before: its name list goes to the airport 180 minutes
// before it leaves. Those steps are of the flight of the next day, and
// they run when the schedule has the flight on the next day.
//
// The world starts on Monday 25 January 2027. The test gives the days
// 13457 to an aircraft whose first flight leaves before 0230: the early
// flight. It flies on the Monday and the Wednesday, and is off on the
// Tuesday.
//
//   - On the Monday the early flight leaves. On the Monday evening the name
//     list of another early flight, which flies each day, goes out, and
//     the name list of the early flight does not: the Tuesday's flight
//     does not fly. Before, the list went out, check-in opened, and
//     nothing closed the airport's record of the flight.
//   - On the Tuesday the early flight does not leave. On the Tuesday
//     evening its name list goes out, for the Wednesday's flight. Before,
//     the day's loop passed over a flight that was off today: the
//     Wednesday's flight had no name list and no counter, and it left with
//     its booked passengers not checked in.
//
// A flight that is in the air when a world starts in the first hours of a
// day left on the evening before, and is a flight of that day. The late
// flight has the days 13457 and lands after midnight. A world that starts
// on the Tuesday, in the minute before the flight lands, has the Monday's
// flight in the air, though the flight is off on the Tuesday. A world
// that starts in that minute of the Wednesday does not: no flight left on
// the Tuesday.
func TestTheEveningIsOfTomorrowsFlightAndTheMorningOfYesterdays(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := testContext(t)
	defer cancel()
	monday := time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC)
	m := smallWorld(t)
	// The early flight, and the control: 2 flights of 2 aircraft that
	// leave before 0230 and fly each day in the compiled schedule.
	var early, control, late world.Flight
	for _, f := range m.Flights {
		own := f.Marketing == "" && f.Operator == "" && f.Tail != ""
		switch {
		case own && f.DepMin < 150 && f.Days == "" && early.Number == "":
			early = f
		case own && f.DepMin < 150 && f.Days == "" && control.Number == "" && f.Tail != early.Tail:
			control = f
		case own && f.Days == "13457" && f.ArrMin > 24*60+5 && f.DepMin > 12*60 && late.Number == "":
			late = f
		}
	}
	if early.Number == "" || control.Number == "" || late.Number == "" {
		t.Fatalf("the small world has no 2 early flights and a late one: %+v %+v %+v", early, control, late)
	}
	for i, f := range m.Flights {
		if f.Carrier == early.Carrier && f.Tail == early.Tail {
			m.Flights[i].Days = "13457"
		}
	}
	early.Days = "13457"
	s, err := Boot(ctx, m, Options{GDSCount: 1, Calendar: true, EconomyStart: monday, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	day := s.BookingDate
	open := func(f world.Flight) bool {
		_, err := s.Tenants[f.Carrier].DCS.Flight(dcs.Key{Flight: f.Carrier + f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: f.From})
		return err == nil
	}
	// fly turns the day's loop over some minutes of the day.
	fly := func(from, to int) *skyState {
		s.clock.Sync(time.Now(), float64(to), 0)
		sky := s.aloftAt(day, from)
		s.flyFlights(ctx, day, from, to, sky)
		return sky
	}
	// evening flies the minutes of the evening in which the name lists of
	// the 2 early flights go out, and waits for the airport to have the
	// control's.
	evening := func() {
		t.Helper()
		for _, f := range []world.Flight{early, control} {
			at := f.DepMin - 180 + 24*60
			fly(at-2, at+2)
		}
		for wait := time.Now().Add(worldWait); !open(control); time.Sleep(25 * time.Millisecond) {
			if time.Now().After(wait) {
				t.Fatalf("the name list of %s%s, which flies each day, did not open its flight at the airport", control.Carrier, control.Number)
			}
		}
	}
	// left says a flight left at its minute, and gone says the loop has
	// it as a cancelled flight to let go at the hour of its landing.
	left := func(f world.Flight) (left, gone bool) {
		dep, _ := s.flightDelays(f, day)
		sky := fly(f.DepMin+dep-1, f.DepMin+dep)
		return sky.air[dayplan.Key(f)] != nil, sky.gone[dayplan.Key(f)] != nil
	}

	// beforeLanding is the minute of the morning before a flight of the
	// evening before lands, with the delay that the day's plan has for it.
	beforeLanding := func(f world.Flight) int {
		_, arr := s.flightDelays(f, day)
		return f.ArrMin + arr - 24*60 - 1
	}

	// The Monday.
	if got := s.calendarDay().Weekday(); got != time.Monday || !s.fliesOn(early, day) || s.fliesOn(early, s.tomorrow()) {
		t.Fatalf("the world is on a %s, and the early flight flies today %v and tomorrow %v", got, s.fliesOn(early, day), s.fliesOn(early, s.tomorrow()))
	}
	if fate := s.fate.Of(early); !fate.Cancelled {
		if went, _ := left(early); !went {
			t.Errorf("%s%s did not leave on the Monday", early.Carrier, early.Number)
		}
	}
	evening()
	// A window for a thing that must not come: the name list of a flight that is off.
	time.Sleep(300 * time.Millisecond)
	if open(early) {
		t.Errorf("on the Monday evening the airport got the name list of %s%s, which is off on the Tuesday", early.Carrier, early.Number)
	}

	// The Tuesday.
	s.newDay()
	if fate := s.fate.Of(early); s.calendarDay().Weekday() != time.Tuesday || !fate.Off {
		t.Fatalf("after the midnight the world is on a %s and the early flight has the fate %+v", s.calendarDay().Weekday(), fate)
	}
	if went, gone := left(early); went || gone {
		t.Errorf("on the Tuesday, when %s%s is off, it left (%v) or the loop has it as a cancelled flight (%v)", early.Carrier, early.Number, went, gone)
	}
	// The late flight left on the Monday evening and lands on the Tuesday.
	if sky := s.aloftAt(day, beforeLanding(late)); sky.air[dayplan.Key(late)] == nil {
		t.Errorf("a world that starts in the first hours of the Tuesday does not have %s%s in the air: it left at %s on the Monday and lands at %s", late.Carrier, late.Number, hhmm(late.DepMin), hhmm(late.ArrMin))
	}
	evening()
	for wait := time.Now().Add(worldWait); !open(early); time.Sleep(25 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("on the Tuesday evening the airport did not get the name list of %s%s, which flies on the Wednesday at %s", early.Carrier, early.Number, hhmm(early.DepMin))
		}
	}

	// The Wednesday.
	s.newDay()
	if s.calendarDay().Weekday() != time.Wednesday || s.fate.Of(late).Off {
		t.Fatalf("after 2 midnights the world is on a %s", s.calendarDay().Weekday())
	}
	if sky := s.aloftAt(day, beforeLanding(late)); sky.air[dayplan.Key(late)] != nil {
		t.Errorf("a world that starts in the first hours of the Wednesday has %s%s in the air, and no such flight left on the Tuesday", late.Carrier, late.Number)
	}
}
