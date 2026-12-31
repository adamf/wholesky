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
// in the plan of the UTC day, a flight of CC is cancelled in the plan of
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
// The world that starts at 01:00 UTC, which is of a later UTC day, does
// not continue the saved day.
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
		s, err := Boot(ctx, localWorld(carriers...), Options{Log: log, GDSCount: 1, StateFile: path, clockAt: &at})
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
	// for AA, and at minute 2,160 of the day before for CC, which is at
	// minute 1,740 of that day.
	for _, code := range []string{"AA", "CC"} {
		f := flight(s, code, "0003")
		s.flightPlan(f).Update(f, func(pf *dayplan.Flight) {
			pf.Cancelled, pf.Reason, pf.Code = true, "the test cancelled it for "+code, "A"
		})
	}
	s.closeDayOf(map[string]bool{"BB": true})
	before := map[string]state{}
	for _, c := range carriers {
		before[c.code] = read(s, c.code)
	}
	want := map[string]state{
		"AA": {day: 0, plan: 0, roster: 0, third: true, reason: "the test cancelled it for AA"},
		"BB": {day: -1, back: true, plan: -1, roster: -1, closed: 1},
		"CC": {day: -1, back: true, plan: -1, roster: -1, third: true, reason: "the test cancelled it for CC"},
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
	s3.od.mu.RLock()
	rolled := len(s3.od.rolledDown) == 1 && s3.od.rolledDown["BB"]
	s3.od.mu.RUnlock()
	if !rolled {
		t.Errorf("the third world does not write the book of BB again when its loop starts")
	}
	s3.Stop()

	// The fourth world, at 01:00 UTC: the clock is before the minute of
	// the stop, so the world is in a later UTC day.
	s4 := boot(60)
	defer s4.Stop()
	if got := s4.day.did; got != "the clock passed 00:00 UTC while the world was down: a world by the local clock builds the days of its carriers from the schedule then" {
		t.Errorf("the fourth world: %s", got)
	}
	if a := s4.fateOf(flight(s4, "AA", "0003")); a.Cancelled && a.Reason == "the test cancelled it for AA" {
		t.Errorf("the fourth world has the cancellation of the saved day")
	}
}
