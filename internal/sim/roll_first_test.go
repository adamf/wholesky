package sim

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// On the first day of a world each aircraft is where its first flight
// leaves.
//
// The world starts at 05:00 UTC, with the carrier in the day before its
// first day, at 20:00 by its clock. The plan of that day is built from the
// schedule, and so is the plan of the first day: it does not begin where
// another plan left its aircraft.
//
// In the plan of the day before, flight 0004 of the afternoon is
// cancelled in its last minutes: it was to bring the first aircraft back
// to the hub, and the aircraft is at the other airport when that day
// ends. The loop flies the world to 09:20 UTC, through the turn of the
// carrier's day at 09:00 UTC.
// On the first day flight 0001 leaves the hub at 00:30 with that aircraft,
// and it is not cancelled.
//
// Until 30 December 2026 the first day began where the plan of the day
// before left each aircraft, and no desk had worked on the aircraft that
// the cancelled flights of that plan left out of place. A world of 6
// carriers cancelled 18 of the 306 flights of the first 3 hours of
// United's first day for want of an aircraft, and none of the 282 of its
// second day.
func TestTheFirstDayOfAWorldIsOfTheSchedule(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	s := bootEarly(ctx, t)
	if starts := s.utcPlan().Snapshot(s.Manifest).Starts; len(starts) != 0 {
		t.Errorf("the plan of the first day begins %d aircraft where another plan left them: %v; want each where its first flight leaves", len(starts), starts)
	}
	var first, fourth world.Flight
	for _, f := range s.timetable("BB") {
		switch f.Number {
		case "0001":
			first = f
		case "0004":
			fourth = f
		}
	}
	before := s.dayPlan("BB")
	day := s.BookingDate
	sky := s.aloftAt(day, 300)
	prev := 300
	for cur := 310; cur <= 560; cur += 10 {
		if cur == 540 {
			// The last minutes of the day before: the cancellation is in
			// its plan, and no desk has time to bring the aircraft back.
			before.Update(fourth, func(pf *dayplan.Flight) {
				pf.Cancelled, pf.Reason, pf.Code = true, "cancelled in the day before the first day", "A"
			})
			s.replan(fourth)
			at := ""
			for line, airport := range before.Left() {
				if strings.HasSuffix(line, first.Tail) {
					at = airport
				}
			}
			if at != "XBS" {
				t.Fatalf("after the cancellation of flight 0004 the plan of the day before leaves %s at %q: %v; want XBS", first.Tail, at, before.Left())
			}
		}
		s.clock.Sync(time.Now(), float64(cur), 0)
		var ended bool
		if prev, ended = s.loopTurn(ctx, day, prev, cur, sky); ended {
			t.Fatal("the world ended its day")
		}
		atRest(t, s)
	}
	if s.dayOf("BB") != 0 {
		t.Fatalf("at 09:20 UTC the carrier is in day %d; want its first day, day 0", s.dayOf("BB"))
	}
	if a := s.fateOf(first); a.Cancelled || a.LateAircraft != 0 {
		t.Errorf("flight 0001 of the first day: cancelled: %v (%s), and %d minutes late for its aircraft; want it to fly, with its aircraft at the hub", a.Cancelled, a.Reason, a.LateAircraft)
	}
	// No aircraft of the first day begins at another airport than its
	// first flight's, and none is flown to its place in the night.
	for line, airport := range s.utcPlan().Starts() {
		if strings.HasPrefix(line, "BB/") {
			t.Errorf("on the first day the aircraft of the line %s begins at %s, where the day before left it", line, airport)
		}
	}
	if ferries := s.utcPlan().Ferries("BB"); len(ferries) != 0 {
		t.Errorf("the first day has %d ferries: %+v; want none", len(ferries), ferries)
	}
	s.od.mu.RLock()
	fresh := s.od.fresh["BB"]
	s.od.mu.RUnlock()
	if fresh {
		t.Errorf("the carrier has begun its first day and is still marked for a day of the schedule")
	}
}

// A world that starts in a carrier's first day has each aircraft of that
// day where its first flight leaves, whatever the day before would have
// left.
//
// The record of the schedule has flight 0004 cancelled on each day. In
// the plan of the day before the first day, the first aircraft is then at
// the other airport when the day ends. The world starts at 10:00 UTC, 1
// hour into the carrier's first day. Flight 0001 of that day, which
// leaves the hub with the first aircraft, is not cancelled.
func TestAWorldThatStartsInAFirstDayHasItsAircraftInPlace(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	m := earlyWorld()
	for i := range m.Flights {
		if m.Flights[i].Number == "0004" {
			m.Flights[i].Actual = &world.Actual{Cancelled: true, CancelCode: "A"}
		}
	}
	at := 600.0
	s, err := Boot(ctx, m, Options{GDSCount: 1, Still: true, Warp: 600, clockAt: &at, Log: slog.New(&errorLines{})})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if !s.localClock() || s.isBack("BB") || s.dayOf("BB") != 0 {
		t.Fatalf("at 10:00 UTC the carrier is in day %d, in the day before: %v; want its first day, day 0", s.dayOf("BB"), s.isBack("BB"))
	}
	var first, fourth world.Flight
	for _, f := range s.timetable("BB") {
		switch f.Number {
		case "0001":
			first = f
		case "0004":
			fourth = f
		}
	}
	if a := s.fateOf(fourth); !a.Cancelled {
		t.Fatalf("flight 0004, which the record has as cancelled, is %+v", a)
	}
	if a := s.fateOf(first); a.Cancelled {
		t.Errorf("flight 0001 of the first day is cancelled: %s; want it to fly, with its aircraft at the hub", a.Reason)
	}
}
