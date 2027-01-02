package sim

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/growth"
	"github.com/adamf/wholesky/internal/world"
)

// A world by the local clock that stops and starts again has each carrier
// in its own day.
//
// AA's day begins at 00:00 UTC, BB's at 09:00 UTC (minute 540) and CC's at
// 19:00 UTC (minute 1,140). The world stops at 05:00 UTC of its day 0,
// between the UTC midnight and the day start of BB: AA is in day 0, and
// BB and CC are in day -1. Before it stops, a flight of AA is cancelled
// in the plan of the UTC day, flight 0004 of CC is cancelled in the plan of
// the day before, and BB closes 1 day into its book of record.
//
// The world that starts at the same minute has the 2 plans as they were:
// each of the 2 flights is cancelled, each carrier is in its day, each
// roster is in the day of its carrier, and BB's book has its closed day.
//
// The world that starts at 10:00 UTC has BB in day 0: its day began while
// the world was down, its roster has turned, and the loop writes its book
// when it starts. CC is still in day -1, with its flight cancelled.
//
// The world that starts at 01:00 UTC is in the next UTC day. The saved
// plan of the UTC day is its plan of the day before, each carrier is in
// its day by the clock, and each roster is in the day of its carrier.
func TestAWorldByTheLocalClockThatStopsAndStartsAgain(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world 4 times")
	}
	path := filepath.Join(t.TempDir(), "state.json")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	carriers := []localCarrier{{"AA", 0, "Etc/UTC"}, {"BB", 540, "Etc/GMT+9"}, {"CC", 1140, "Etc/GMT-5"}}
	boot := func(at float64) *Sim {
		s, err := Boot(ctx, localWorld(carriers...), Options{Log: log, GDSCount: 1, Still: true, StateFile: path, clockAt: &at})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	flight := func(s *Sim, code, number string) world.Flight {
		for _, f := range s.timetable(code) {
			if f.Number == number {
				return f
			}
		}
		t.Fatalf("no flight %s%s", code, number)
		return world.Flight{}
	}
	type state struct {
		day     int64
		back    bool
		plan    int
		roster  int
		closed  int
		third   bool
		reason  string
		another bool
	}
	read := func(s *Sim, code string) state {
		st := state{day: s.dayOf(code), back: s.isBack(code), plan: s.dayPlan(code).DayN()}
		ov, ok := s.Workforce.Overview(code, 0)
		if !ok {
			t.Fatalf("%s has no roster", code)
		}
		st.roster = ov.DayN
		s.withBook(code, func(b *growth.Book) { st.closed = len(b.Days) })
		a := s.fateOf(flight(s, code, "0003"))
		st.third, st.reason = a.Cancelled, a.Reason
		st.another = s.fateOf(flight(s, code, "0001")).Cancelled
		return st
	}
	s := boot(300)
	if s.day == nil || s.day.did != "" || !s.localClock() {
		t.Fatalf("the first world: %+v, by the local clock: %v", s.day, s.localClock())
	}
	// Flight 0003 leaves at 17:00 by its carrier's clock: at minute 1,020
	// for AA.
	for _, code := range []string{"AA"} {
		f := flight(s, code, "0003")
		s.flightPlan(f).Update(f, func(pf *dayplan.Flight) {
			pf.Cancelled, pf.Reason, pf.Code = true, "the test cancelled it for "+code, "A"
		})
	}
	// Flight 0004 of CC, at 19:00 by its clock, was to bring its first
	// aircraft back to the hub: cancelled, it leaves the aircraft at the
	// other airport when CC's day -1 ends.
	last := flight(s, "CC", "0004")
	s.flightPlan(last).Update(last, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "the test cancelled it", "A" })
	s.replan(last)
	if at := s.dayPlan("CC").Left()["CC/"+last.Tail]; at != "XCS" {
		t.Fatalf("the plan of CC's day -1 leaves %s at %q: %v; want XCS", last.Tail, at, s.dayPlan("CC").Left())
	}
	s.closeDayOf(map[string]bool{"BB": true})
	before := map[string]state{}
	for _, c := range carriers {
		before[c.code] = read(s, c.code)
	}
	want := map[string]state{
		"AA": {day: 0, plan: 0, roster: 0, third: true, reason: "the test cancelled it for AA"},
		"BB": {day: -1, back: true, plan: -1, roster: -1, closed: 1},
		"CC": {day: -1, back: true, plan: -1, roster: -1},
	}
	for code, w := range want {
		if before[code] != w {
			t.Fatalf("before the stop %s is %+v, want %+v", code, before[code], w)
		}
	}
	if n := len(s.livePlans()); n != 2 {
		t.Fatalf("the first world has %d live plans, want 2", n)
	}
	s.saveState()
	if err := s.writeDay(); err != nil {
		t.Fatal(err)
	}
	s.Stop()

	// The second world, at the same minute.
	s2 := boot(300)
	if s2.day.did != "the saved day continues" {
		t.Fatalf("the second world: %s", s2.day.did)
	}
	for code, w := range want {
		if got := read(s2, code); got != w {
			t.Errorf("after the start at the same minute %s is %+v, want %+v", code, got, w)
		}
	}
	if a := s2.fateOf(flight(s2, "CC", "0004")); !a.Cancelled || s2.dayPlan("CC").Left()["CC/"+last.Tail] != "XCS" {
		t.Errorf("the second world has flight 0004 of CC as %+v, and the plan of CC's day leaves its aircraft at %v; want the flight cancelled and the aircraft at XCS", a, s2.dayPlan("CC").Left())
	}
	if n := len(s2.livePlans()); n != 2 || s2.utcPlan().DayN() != 0 {
		t.Errorf("the second world has %d live plans, and the plan of the UTC day is of day %d; want 2 plans and day 0", n, s2.utcPlan().DayN())
	}
	s2.Stop()

	// The third world, at 10:00 UTC: the day of BB began at 09:00 UTC.
	s3 := boot(600)
	if s3.day.did != "the saved day continues, and the day of BB began while the world was down" {
		t.Fatalf("the third world: %s", s3.day.did)
	}
	want["BB"] = state{day: 0, plan: 0, roster: 0, closed: 1}
	for code, w := range want {
		if got := read(s3, code); got != w {
			t.Errorf("after the start at 10:00 UTC %s is %+v, want %+v", code, got, w)
		}
	}
	if a := s3.fateOf(flight(s3, "CC", "0004")); !a.Cancelled {
		t.Errorf("the third world has flight 0004 of CC, of the day before, as %+v; want it cancelled", a)
	}
	s3.od.mu.RLock()
	rolled := len(s3.od.rolledDown) == 1 && s3.od.rolledDown["BB"]
	s3.od.mu.RUnlock()
	if !rolled {
		t.Errorf("the third world does not write the book of BB again when its loop starts")
	}
	s3.Stop()

	// The fourth world, at 01:00 UTC: the clock is before the minute of
	// the stop, so the world is in the next UTC day, day 1. The saved plan
	// of day 0 is the plan of the day before now. AA is in day 1. BB began
	// day 0 at 09:00 UTC and CC at 19:00 UTC, while the world was down, and
	// both are in the day before the UTC day again: each reads the plan of
	// day 0, and its roster is in day 0. The cancelled flight of AA was of
	// its day 0, and the cancelled flight of CC of its day -1: no carrier
	// has a cancelled flight in the day that it is in.
	s4 := boot(60)
	defer s4.Stop()
	if got := s4.day.did; got != "the clock passed 00:00 UTC while the world was down: the saved day is the day before, and each carrier is in its day" {
		t.Fatalf("the fourth world: %s", got)
	}
	if s4.utcDay() != 1 || len(s4.livePlans()) != 2 || s4.utcPlan().DayN() != 1 || !s4.refill {
		t.Errorf("the fourth world is in UTC day %d with %d live plans, the plan of the UTC day is of day %d, and it writes its books again: %v; want day 1, 2 plans, day 1, and the books written again",
			s4.utcDay(), len(s4.livePlans()), s4.utcPlan().DayN(), s4.refill)
	}
	next := map[string]state{
		"AA": {day: 1, plan: 1, roster: 1},
		"BB": {day: 0, back: true, plan: 0, roster: 0, closed: 1},
		// Flight 0001 of CC's day 0 leaves the hub with the first aircraft,
		// which is at the other airport: it has no aircraft. Flight 0002
		// was to bring the aircraft back. Its crew is at the hub, and the
		// 1 flight that could carry a crew to the other airport is 0001,
		// which does not fly: so 0002 has no crew, the aircraft stays, and
		// flight 0003 has no aircraft. Until 1 January 2027 the crew of
		// 0002 was at the aircraft with no leg that brought it, and 0003
		// flew.
		"CC": {day: 0, back: true, plan: 0, roster: 0, third: true, reason: "no aircraft: " + last.Tail + " is at XCS", another: true},
	}
	for code, w := range next {
		if got := read(s4, code); got != w {
			t.Errorf("after the start at 01:00 UTC of the next day %s is %+v, want %+v", code, got, w)
		}
	}
	if a := s4.fateOf(flight(s4, "CC", "0002")); !a.Cancelled || a.Reason != "crew: the crew is at XCH" {
		t.Errorf("flight 0002 of CC's day 0 is %+v; want it cancelled for its crew, which is at the hub XCH: no leg brings it to XCS", a)
	}
	if a := s4.fateOf(flight(s4, "CC", "0001")); a.Reason != "no aircraft: "+last.Tail+" is at XCS" {
		t.Errorf("flight 0001 of CC's day 0 is %+v; want it cancelled for no aircraft: the aircraft is at XCS", a)
	}
	// CC began its day 0 where its day -1 left its first aircraft.
	if at := s4.dayPlan("CC").Starts()["CC/"+last.Tail]; at != "XCS" {
		t.Errorf("in the plan of CC's day 0 the aircraft %s begins at %q: %v; want XCS, where its day -1 left it", last.Tail, at, s4.dayPlan("CC").Starts())
	}
}
