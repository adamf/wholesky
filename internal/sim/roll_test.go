package sim

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/growth"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// localCarrier is 1 carrier of a world by the local clock: its code, the
// minute of the UTC day at which its day begins, and the time zone in
// which that minute is 00:00.
type localCarrier struct {
	code  string
	start int
	zone  string
}

// localWorld is a world by the local clock. Each carrier has a hub, 1
// other airport and 2 aircraft, and its day begins at 00:00 by the clock
// of its airports. The times are by that clock.
//
//	first   hub-other 0700-0800, other-hub 0900-1000, hub-other 1700-1800, other-hub 1900-2000
//	second  other-hub 0630-0730, hub-other 2030-2130
//	third   hub-other 0300-0400, other-hub 2200-2300
//
// The name list of the flight of 03:00 is due 180 minutes before it, at
// the first minute of the carrier's day. The world has no flight that
// leaves earlier in the day: the first steps of such a flight are on the
// evening before, with the book of the day that ends, and the book of the
// new day then has not each seat that the fill sold. With a flight at 02:00
// a carrier's book had 873 of 881 seats after its day turned
// (docs/known-defects.md).
func localWorld(carriers ...localCarrier) *world.Manifest {
	m := &world.Manifest{Clock: world.ClockLocal}
	for i, c := range carriers {
		hub, other := "X"+c.code[:1]+"H", "X"+c.code[:1]+"S"
		for j, iata := range []string{hub, other} {
			m.Airports = append(m.Airports, world.Airport{IATA: iata, ICAO: "X" + iata, Name: iata, City: iata, Country: "Testland",
				Lat: 40 + float64(i)*3, Lon: float64(i)*10 + float64(j)*5, TZ: c.zone})
		}
		m.Carriers = append(m.Carriers, world.Carrier{Designator: c.code, Name: c.code + " Airways", Country: "Testland", ICAO: c.code + "X", Hub: hub,
			TTYAddress: hub + "RM" + c.code, Format: "typeb", Transport: "tcp", Routes: 2, DayStart: c.start})
		local := func(hhmm int) int { return hhmm/100*60 + hhmm%100 + c.start }
		n := 0
		leg := func(from, to string, dep, arr int, tail string) {
			n++
			m.Flights = append(m.Flights, world.Flight{Carrier: c.code, Number: fmt.Sprintf("%04d", n), From: from, To: to, DepMin: local(dep), ArrMin: local(arr),
				BlockMin: local(arr) - local(dep), Equipment: "320", Seats: 100, KM: 500, Tail: "N" + c.code + tail})
		}
		leg(hub, other, 700, 800, "1")
		leg(other, hub, 900, 1000, "1")
		leg(hub, other, 1700, 1800, "1")
		leg(other, hub, 1900, 2000, "1")
		leg(other, hub, 630, 730, "2")
		leg(hub, other, 2030, 2130, "2")
		leg(hub, other, 300, 400, "3")
		leg(other, hub, 2200, 2300, "3")
	}
	return m
}

// atMinute puts a world by the local clock at a minute of its first UTC
// day, as a world that starts at that minute: the clock stands there, the
// rosters are new, and the 2 plans are built again. The clock of a booted
// world starts from the wall clock, and which carriers are in the day
// before depends on it.
func atMinute(s *Sim, minute int) {
	s.clock.Sync(time.Now(), float64(minute), 0)
	if s.Workforce != nil {
		s.Workforce = workforce.New(s.Manifest, s.BookingDate, nil)
	}
	s.bootPlans(s.Manifest, s.BookingDate, s.od.opts)
}

// atRest waits until a step of the day's loop has done its work: the
// settlement of the UTC day, the steps of each flight on the ground, the
// desks of the hour, the questions that a desk has open, the passes of
// the reaccommodation, the answers of the parties of a delayed flight,
// and the messages of the carriers. A name list goes
// to the airport as messages. The next step of the loop opens the
// counter, and a counter that opens before the last part of the list has
// come accepts the passengers of the first parts only. On a machine with
// much other work the list came late in some runs, and a flight then had
// fewer passengers at its door in 1 run than in the next.
func atRest(t *testing.T, s *Sim) {
	t.Helper()
	s.od.settling.Wait()
	within(t, "the desks and the messages of the carriers did not come to rest", func() bool {
		if s.hourAtWork.Load() || s.desksBusy.Load() != 0 || s.messagesLate() != 0 || len(keysOfMap(&s.deciding)) != 0 {
			return false
		}
		// A pass of the reaccommodation waits in a queue and works beside
		// the loop. The flights that it can still give a passenger are
		// those that have not closed at the minute at which it works.
		for _, tn := range s.Tenants {
			for _, r := range tn.Reaccommodation(false) {
				if r.Working {
					return false
				}
			}
			// A party of a delayed flight answers at the minute at which
			// it comes to the airport, and its answer is taken beside the
			// loop: it stays on the flight, or it is moved to a later one.
			for _, d := range tn.Delays(false) {
				if d.Working {
					return false
				}
			}
		}
		return true
	})
}

// booksOf counts the bookings of 1 carrier's flights of its day: what the
// fill sold, what its book has and what its inventory has.
func booksOf(ctx context.Context, t *testing.T, s *Sim, code string) (filled, inBook, inInventory int) {
	t.Helper()
	wire := strings.ToUpper(s.dateOf(code).Format("02Jan"))
	for _, f := range s.flying(code) {
		s.rev.mu.RLock()
		res := s.rev.window[legName(f.Carrier, f.Number, f.From)]
		s.rev.mu.RUnlock()
		filled += res.Booked
		recs, err := s.Tenants[code].Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wire, 100000)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range recs {
			for _, sg := range p.Segments {
				if sg.Carrier == f.Carrier && sg.FlightNum == f.Number && sg.Board == f.From && sg.WireDate == wire && sg.Status != "XX" {
					inBook += sg.Seats
				}
			}
		}
		sold, _, _ := (seatWorld{s}).inInventory(f)
		inInventory += sold
	}
	return filled, inBook, inInventory
}

// Each carrier turns its own day at its own minute.
//
// AA's day begins at 00:00 UTC, BB's at 09:00 UTC (minute 540) and CC's at
// 19:00 UTC (minute 1,140). The world starts at 00:30 UTC of its day 0: AA
// is in day 0, and BB and CC are in the day before, day -1. The loop flies
// 48 hours in steps of 30 minutes, through 2 UTC midnights.
//
// At each step each carrier is in the day that the rule gives: the UTC
// day of the world at or after its DayStart, and the day before it before
// that. Its roster is in that day, it reads the plan of that day, and its
// book of record has 1 closed day for each time that its day has turned:
// at 00:00 UTC for AA, at 09:00 for BB and at 19:00 for CC, and at no
// other step. In the step in which a carrier's day turns, its book is
// written again: each of its flights has in the book and in the inventory
// what the fill sold.
func TestEachCarrierTurnsItsOwnDay(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	logged := &errorLines{}
	carriers := []localCarrier{{"AA", 0, "Etc/UTC"}, {"BB", 540, "Etc/GMT+9"}, {"CC", 1140, "Etc/GMT-5"}}
	s, err := Boot(ctx, localWorld(carriers...), Options{GDSCount: 1, Still: true, Fill: 0.8, Warp: 600, Log: slog.New(logged)})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if !s.localClock() {
		t.Fatal("the world is not by the local clock")
	}
	atMinute(s, 30)
	day := s.BookingDate
	// The books of the start, as FlyDay writes them: 1 fill for the
	// carriers of each day.
	s.purgeTenants(ctx, time.Now())
	for _, in := range s.daysNow() {
		s.fillDayOf(ctx, in)
	}
	s.rebuildInventories(ctx)
	type state struct {
		day    int64
		plan   int
		roster int
		closed int
	}
	read := func(code string) state {
		st := state{day: s.dayOf(code), plan: s.dayPlan(code).DayN()}
		if ov, ok := s.Workforce.Overview(code, 0); ok {
			st.roster = ov.DayN
		} else {
			t.Fatalf("%s has no roster", code)
		}
		s.withBook(code, func(b *growth.Book) { st.closed = len(b.Days) })
		return st
	}
	// want is the state of a carrier at a minute of a UTC day of the
	// world, by the rule.
	want := func(c localCarrier, utcDay, minute int) state {
		k := utcDay
		turned := utcDay
		if minute < c.start {
			k--
		} else if c.start > 30 {
			// The carrier was in the day before when the world started:
			// its day has turned 1 time more than the UTC day has.
			turned++
		}
		return state{day: int64(k), plan: k, roster: k, closed: turned}
	}
	for _, c := range carriers {
		if got, w := read(c.code), want(c, 0, 30); got != w {
			t.Fatalf("at the start %s is %+v, want %+v", c.code, got, w)
		}
		if filled, inBook, inInv := booksOf(ctx, t, s, c.code); filled == 0 || inBook != filled || inInv != filled {
			t.Fatalf("at the start the fill sold %d seats of %s, its book has %d and its inventory %d", filled, c.code, inBook, inInv)
		}
	}
	sky := s.aloftAt(day, 30)
	prev, utcDay := 30, 0
	turns := map[string][]string{}
	for step := 1; step <= 96; step++ {
		cur := (30 + step*30) % 1440
		if cur < prev {
			utcDay++
		}
		before := map[string]state{}
		for _, c := range carriers {
			before[c.code] = read(c.code)
		}
		s.clock.Sync(time.Now(), float64(cur), 0)
		var ended bool
		if prev, ended = s.loopTurn(ctx, day, prev, cur, sky); ended {
			t.Fatal("the world ended its day")
		}
		// The settlement of the UTC day and the steps of each flight on
		// the ground work beside the loop: the next step waits for them.
		atRest(t, s)
		if got := int(s.utcDay()); got != utcDay {
			t.Fatalf("at %02d:%02d the world is in UTC day %d, want %d", cur/60, cur%60, got, utcDay)
		}
		for _, c := range carriers {
			got, w := read(c.code), want(c, utcDay, cur)
			if got != w {
				t.Fatalf("at %02d:%02d of UTC day %d %s is %+v, want %+v", cur/60, cur%60, utcDay, c.code, got, w)
			}
			if got.day == before[c.code].day {
				continue
			}
			turns[c.code] = append(turns[c.code], fmt.Sprintf("%d %02d:%02d", utcDay, cur/60, cur%60))
			// The carrier's day has turned in this step: its book is of
			// the new day. The book of each other carrier has the day
			// that the carrier is in: the turn of 1 carrier's day takes
			// no record of another.
			for _, o := range carriers {
				if filled, inBook, inInv := booksOf(ctx, t, s, o.code); filled == 0 || inBook != filled || inInv != filled {
					t.Fatalf("at %02d:%02d of UTC day %d, when the day of %s turned, the fill had sold %d seats of %s, its book has %d and its inventory %d",
						cur/60, cur%60, utcDay, c.code, filled, o.code, inBook, inInv)
				}
			}
		}
		// The flight of 03:00 by a carrier's clock has its name list at
		// the first minute of the carrier's day, in the book of that day:
		// at 04:00 its departure control has closed it with the whole
		// list, and has counted its passengers.
		for _, c := range carriers {
			// The day in which the world started began before the start:
			// its first minute was not flown.
			if local := (cur - c.start + 1440) % 1440; local != 4*60 || read(c.code).closed == 0 {
				continue
			}
			for _, f := range s.flying(c.code) {
				if f.Number != "0007" {
					continue
				}
				if n, whole := s.Tenants[c.code].Carried(f, s.dateOf(c.code)); !whole || n < 40 {
					t.Fatalf("at 04:00 by the clock of %s, on its day %d, the flight of 03:00 has %d passengers counted, with the whole list: %v", c.code, s.dayOf(c.code), n, whole)
				}
			}

		}
		// The world has the plan of the day before while a carrier is in
		// that day, and no longer. The rosters' world is in the UTC day.
		plans := 1
		for _, c := range carriers {
			if cur < c.start {
				plans = 2
			}
		}
		if got := len(s.livePlans()); got != plans {
			t.Fatalf("at %02d:%02d of UTC day %d the world has %d live plans, want %d", cur/60, cur%60, utcDay, got, plans)
		}
		if _, n := s.Workforce.Day(); n != utcDay {
			t.Fatalf("at %02d:%02d of UTC day %d the workforce is in day %d", cur/60, cur%60, utcDay, n)
		}
	}
	for _, c := range carriers {
		filled, _, _ := booksOf(ctx, t, s, c.code)
		t.Logf("%s: its day turned at %v; the fill of its day sold %d seats; it is %+v", c.code, turns[c.code], filled, read(c.code))
	}
	// Each carrier's day turned at its own minute, and at no other.
	for code, w := range map[string]string{"AA": "1 00:00, 2 00:00", "BB": "0 09:00, 1 09:00", "CC": "0 19:00, 1 19:00"} {
		if got := strings.Join(turns[code], ", "); got != w {
			t.Errorf("the day of %s turned at %s (UTC day and time), want %s", code, got, w)
		}
	}
	// The world has 1 plan when each carrier is in the UTC day, and 2
	// when a carrier is in the day before: at 00:30 of UTC day 2 BB and
	// CC are.
	if n := len(s.livePlans()); n != 2 {
		t.Errorf("at 00:30 the world has %d live plans, want 2", n)
	}
	logged.mu.Lock()
	defer logged.mu.Unlock()
	if len(logged.lines) != 0 {
		t.Errorf("the world logged %d errors, want none:\n%s", len(logged.lines), strings.Join(logged.lines, "\n"))
	}
}
