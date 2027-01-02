package sim

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/world"
)

// earlyWorld is a world by the local clock of 1 carrier, BB, whose day
// begins at 09:00 UTC (minute 540). The times are by the carrier's clock:
//
//	first   hub-other 0030-0130, other-hub 0300-0400, hub-other 1200-1300, other-hub 1500-1600
//	second  other-hub 0600-0740, hub-other 2300-0040
//
// Flight 0001 leaves 30 minutes after the day start, at minute 570: its
// name list is due 150 minutes before the day begins. Flight 0006 leaves
// at minute 1,920 and lands at minute 2,020, which is 40 minutes after the
// end of the day: it is in the air when the day of the carrier turns.
func earlyWorld() *world.Manifest {
	const code, start = "BB", 540
	m := &world.Manifest{Clock: world.ClockLocal}
	hub, other := "XBH", "XBS"
	for j, iata := range []string{hub, other} {
		m.Airports = append(m.Airports, world.Airport{IATA: iata, ICAO: "X" + iata, Name: iata, City: iata, Country: "Testland",
			Lat: 40, Lon: float64(j) * 5, TZ: "Etc/GMT+9"})
	}
	m.Carriers = append(m.Carriers, world.Carrier{Designator: code, Name: code + " Airways", Country: "Testland", ICAO: code + "X", Hub: hub,
		TTYAddress: hub + "RM" + code, Format: "typeb", Transport: "tcp", Routes: 2, DayStart: start})
	local := func(hhmm int) int { return hhmm/100*60 + hhmm%100 + start }
	n := 0
	leg := func(from, to string, dep, arr int, tail string) {
		n++
		m.Flights = append(m.Flights, world.Flight{Carrier: code, Number: fmt.Sprintf("%04d", n), From: from, To: to, DepMin: local(dep), ArrMin: local(arr),
			BlockMin: local(arr) - local(dep), Equipment: "320", Seats: 100, KM: 500, Tail: "N" + code + tail})
	}
	leg(hub, other, 30, 130, "1")
	leg(other, hub, 300, 400, "1")
	leg(hub, other, 1200, 1300, "1")
	leg(other, hub, 1500, 1600, "1")
	leg(other, hub, 600, 740, "2")
	leg(hub, other, 2300, 2440, "2")
	return m
}

// bootEarly boots earlyWorld at 05:00 UTC of its day 0 (minute 300). The
// carrier is in the day before, day -1, at minute 1,740 of that day, which
// is 20:00 by its clock.
func bootEarly(ctx context.Context, t *testing.T) *Sim {
	t.Helper()
	return bootEarlyWith(ctx, t, earlyWorld(), false)
}

// bootEarlyWith is bootEarly for a manifest, with or without the days of
// the week.
func bootEarlyWith(ctx context.Context, t *testing.T, m *world.Manifest, calendar bool) *Sim {
	t.Helper()
	s, err := Boot(ctx, m, Options{GDSCount: 1, Still: true, Fill: 0.8, Warp: 600, Calendar: calendar, Log: slog.New(&errorLines{})})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	if !s.localClock() {
		t.Fatal("the world is not by the local clock")
	}
	atMinute(s, 300)
	if !s.isBack("BB") || s.dayOf("BB") != -1 {
		t.Fatalf("at 05:00 UTC the carrier is in day %d, in the day before: %v; want day -1", s.dayOf("BB"), s.isBack("BB"))
	}
	return s
}

// A carrier that is in the day before is shown at its own minute.
//
// At 05:00 UTC the carrier is at minute 1,740 of its day. 5 of its 6
// flights have landed by then: the last of them at minute 1,500. Flight
// 0006 leaves at minute 1,920, and its check-in is open from minute
// 1,740. The scorecard of the export has the minute 1,740, 5 flights
// that are flown or cancelled, and 1 that is left.
//
// Until 30 December 2026 each answer to a seat was at the minute of the
// UTC day, 300: each flight was "scheduled", and the export had no flight
// flown.
func TestACarrierInTheDayBeforeIsShownAtItsOwnMinute(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s := bootEarly(ctx, t)
	w := seatWorld{s}
	if pos := w.at("BB"); pos < 1740 || pos >= 1741 {
		t.Errorf("the carrier's position is %.2f; want 1740", pos)
	}
	if pos, _ := w.Clock(); pos < 300 || pos >= 301 {
		t.Errorf("the world's position is %.2f; want 300", pos)
	}
	day := w.OperatingDay("bb")
	if day.Pos < 1740 || day.Pos >= 1741 || day.UTCPos < 300 || day.UTCPos >= 301 || day.Day != -1 || day.DayStart != 540 || day.Clock != "local" ||
		day.Date != s.dateOf("BB").Format("2006-01-02") {
		t.Errorf("the operating day of the carrier is %+v; want position 1740, UTC position 300, day -1 from minute 540 by the local clock, on %s", day, s.dateOf("BB").Format("2006-01-02"))
	}
	// The time of a flight that a traveller sees is by the clock of its
	// airport: flight 0001 leaves at minute 570 of the UTC day, which is
	// 00:30 there, and flight 0006 at minute 1,920, which is 23:00.
	for _, f := range s.timetable("BB") {
		if want := map[string]int{"0001": 30, "0006": 23 * 60}[f.Number]; want != 0 && s.clockMinute(f) != want {
			t.Errorf("flight %s, at minute %d of the UTC day, leaves at minute %d by the clock of its airport; want %d", f.Number, f.DepMin, s.clockMinute(f), want)
		}
	}
	status := map[string]string{}
	for _, f := range w.Flights("BB") {
		status[f.Flight[len(f.Flight)-1:]] = f.Status
	}
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		if st := status[n]; st != "landed" && st != "cancelled" {
			t.Errorf("flight %s is %q at minute 1,740; want landed or cancelled", n, st)
		}
	}
	if st := status["6"]; st != "open" && st != "cancelled" {
		t.Errorf("flight 6, which leaves at minute 1,920, is %q at minute 1,740; want open", st)
	}
	tab, err := w.Export("BB", "scorecard", -1)
	if err != nil || len(tab.Rows) != 1 {
		t.Fatalf("the scorecard of the export: %v, %+v", err, tab)
	}
	col := map[string]string{}
	for i, name := range tab.Columns {
		col[name] = fmt.Sprint(tab.Rows[0][i])
	}
	flown, cancelled := 0, 0
	fmt.Sscan(col["flown"], &flown)
	fmt.Sscan(col["cancelled"], &cancelled)
	if col["minute"] != "1740" || col["day"] != "-1" || flown+cancelled != 5 || flown < 3 || col["remaining"] != "1" {
		t.Errorf("the export has minute %s of day %s, %s flown, %s cancelled and %s left; want minute 1740 of day -1, 5 flown or cancelled, and 1 left",
			col["minute"], col["day"], col["flown"], col["cancelled"], col["remaining"])
	}
	if sc := w.Score("BB"); sc.Flown != flown {
		t.Errorf("the scorecard of the seat has %d flown, and the export %d", sc.Flown, flown)
	}
}

// A flight that leaves 30 minutes after the day start of its carrier has
// the book of its own day at the airport.
//
// The world starts at 05:00 UTC, and the loop flies it in steps of 10
// minutes to 10:00 UTC. The day of the carrier turns at 09:00 UTC (minute
// 540): its book is written again there. Flight 0001 leaves at minute
// 570. Its name list is due at minute 390, before the book of its day is
// written, so the airport has the list and the passengers who came before
// 09:00 when the day begins, and no step of the flight before that.
//
// At 10:00 UTC the flight is in the air. Each passenger that the airport
// had on its list is in the book of the day. The door was closed on the
// whole list, no passenger was denied boarding, and the names of the
// list have the seats that the fill sold.
//
// In the code of round 2 the name list went at minute 390, from the book
// of the day that ended: the airport had the names of the passengers of
// yesterday's flight.
func TestAFlightJustAfterADayStartHasTheBookOfItsDay(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	s := bootEarly(ctx, t)
	day := s.BookingDate
	s.purgeTenants(ctx, time.Now())
	for _, in := range s.daysNow() {
		s.fillDayOf(ctx, in)
	}
	s.rebuildInventories(ctx)
	tn := s.Tenants["BB"]
	var first, third world.Flight
	for _, f := range s.timetable("BB") {
		switch f.Number {
		case "0001":
			first = f
		case "0003":
			third = f
		}
	}
	// The name list of flight 0003 of the day that ends: the carrier keeps
	// what it said, for the amendment lists of that flight.
	if err := tn.SendPNL(ctx, third, s.dateOf("BB")); err != nil || !tn.ListSent(third, s.dateOf("BB")) {
		t.Fatalf("the name list of flight 0003 of day -1: %v, kept: %v", err, tn.ListSent(third, s.dateOf("BB")))
	}
	key := func() dcs.Key {
		return dcs.Key{Flight: "BB0001", Date: strings.ToUpper(s.dateOf("BB").Format("02Jan")), Board: first.From}
	}
	sky := s.aloftAt(day, 300)
	prev := 300
	for cur := 310; cur <= 600; cur += 10 {
		s.clock.Sync(time.Now(), float64(cur), 0)
		var ended bool
		if prev, ended = s.loopTurn(ctx, day, prev, cur, sky); ended {
			t.Fatal("the world ended its day")
		}
		atRest(t, s)
		if cur == 530 {
			// Before the day begins the airport has no record of the
			// flight of the new day.
			if fl, err := tn.DCS.Flight(key()); err == nil {
				t.Errorf("10 minutes before the day begins the airport has flight 0001 of the new day with %d names", len(fl.Passengers))
			}
		}
		if cur == 550 {
			// 10 minutes after the day begins the airport has the list,
			// the counter is closed and the gate boards. The door closes
			// at minute 560.
			fl, err := tn.DCS.Flight(key())
			if err != nil {
				t.Fatalf("10 minutes after the day begins the airport does not have flight 0001: %v", err)
			}
			if c := fl.Counts(); fl.State == dcs.StateClosed || c.Boarded == 0 || c.Accepted == 0 {
				t.Errorf("10 minutes after the day begins flight 0001 is %s with %+v; want the gate open, with passengers on board and passengers still to board", fl.State, c)
			}
		}
	}
	if s.dayOf("BB") != 0 || s.isBack("BB") {
		t.Fatalf("at 10:00 UTC the carrier is in day %d; want day 0", s.dayOf("BB"))
	}
	// The carrier has let go the name lists of the day that ended. Flight
	// 0003 of the new day has its list at minute 1,080: until then no
	// amendment list goes for it. Flight 0001 has its list of the new day.
	if tn.ListSent(third, s.dateOf("BB")) || !tn.ListSent(first, s.dateOf("BB")) {
		t.Errorf("at 10:00 UTC the carrier keeps a name list of flight 0003: %v, and of flight 0001: %v; want only that of flight 0001",
			tn.ListSent(third, s.dateOf("BB")), tn.ListSent(first, s.dateOf("BB")))
	}
	fl, err := tn.DCS.Flight(key())
	if err != nil {
		t.Fatalf("the airport does not have flight 0001 at 10:00 UTC: %v", err)
	}
	// seats is the passengers of the list who have a seat: an infant on
	// a lap is a name of the list and has none.
	// A passenger who came to the airport with no booking is a name of
	// the list with no locator: the fill did not sell that seat, and no
	// book has a record. Until 31 December 2026 the test counted such a
	// passenger, and failed on a date on which flight 0001 had 1.
	gone, seats := 0, 0
	for _, p := range fl.Passengers {
		if p.Locator == "" {
			continue
		}
		if _, err := tn.Store.GetPNR(ctx, p.Locator); err != nil {
			gone++
		}
		if p.Type != dcs.PaxInfant {
			seats++
		}
	}
	if gone != 0 {
		t.Errorf("%d of the %d passengers that the airport has on flight 0001 are not in the book of the day", gone, len(fl.Passengers))
	}
	s.rev.mu.RLock()
	sold := s.rev.window[legName("BB", "0001", first.From)].Booked
	s.rev.mu.RUnlock()
	c := fl.Counts()
	carried, whole := tn.Carried(first, s.dateOf("BB"))
	if !whole || carried == 0 || c.Denied != 0 || c.Listed != 0 || c.Accepted != 0 {
		t.Errorf("the door of flight 0001: %d carried with the whole list: %v; %+v; want the whole list, nobody denied and nobody left at the counter", carried, whole, c)
	}
	if sold == 0 || seats != sold || c.Boarded+c.NoShow+c.Offload != len(fl.Passengers) || c.Boarded < sold/2 {
		t.Errorf("the airport has %d names with %d seats on flight 0001: %d on board, %d who did not come and %d taken off; want the %d seats that the fill sold, and most of them on board",
			len(fl.Passengers), seats, c.Boarded, c.NoShow, c.Offload, sold)
	}
	t.Logf("flight 0001: the fill sold %d seats; %d on board, %d did not come", sold, c.Boarded, c.NoShow)
}

// The cabins of a carrier are not sold over their seats while its day
// turns.
//
// Flights 0003 and 0004 fly on 1 day of the week only: the day of the
// week of the carrier's day -1, in which the world starts. They have
// bookings on that day, and on day 0 they do not fly and have no seat.
// The loop flies the world through the turn of the carrier's day at 09:00
// UTC, and beside it the check of /invariants.json is read again and
// again: it never has a cabin with more bookings than its carrier
// authorised. After the turn the 2 flights have no booking.
//
// In the code of round 2 the carrier was in the new day before the book
// of the day that ended was purged, and the cabins of the 2 flights had
// the bookings of that day and no seat until the new book was written.
func TestTheInventoryOfADayGoesBeforeTheDayTurns(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	// The day of the week of the carrier's day -1, from a world that is
	// booted for that question alone.
	first := bootEarlyWith(ctx, t, earlyWorld(), true)
	weekday, counts := first.weekdayOf("BB", first.dayDate("BB", first.BookingDate))
	first.Stop()
	if !counts {
		t.Fatal("the world has no days of the week")
	}
	wd := int(weekday)
	if wd == 0 {
		wd = 7
	}
	m := earlyWorld()
	for i := range m.Flights {
		if n := m.Flights[i].Number; n == "0003" || n == "0004" {
			m.Flights[i].Days = fmt.Sprint(wd)
		}
	}
	s := bootEarlyWith(ctx, t, m, true)
	day := s.BookingDate
	s.purgeTenants(ctx, time.Now())
	for _, in := range s.daysNow() {
		s.fillDayOf(ctx, in)
	}
	s.rebuildInventories(ctx)
	var one []world.Flight
	for _, f := range s.timetable("BB") {
		if f.Number == "0003" || f.Number == "0004" {
			one = append(one, f)
		}
	}
	sold := func() int {
		n := 0
		for _, f := range one {
			k, _, _ := (seatWorld{s}).inInventory(f)
			n += k
		}
		return n
	}
	if len(one) != 2 || !s.fliesOn(one[0], s.dayDate("BB", day)) || sold() == 0 {
		t.Fatalf("on day -1 the 2 flights of 1 day of the week: %d flights, flying: %v, with %d seats sold; want 2 that fly and have bookings", len(one), len(one) > 0 && s.fliesOn(one[0], s.dayDate("BB", day)), sold())
	}
	stop, done := make(chan struct{}), make(chan struct{})
	var seen []Oversold
	when, reads := "", 0
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if v := s.Invariants(); len(v.Oversold) > 0 && seen == nil {
				seen, when = v.Oversold, fmt.Sprintf("at minute %d of the UTC day, with the carrier in day %d, during %q", s.utcMinute(), s.dayOf("BB"), fmt.Sprint(s.loop.stage.Load()))
			}
			reads++
			time.Sleep(200 * time.Microsecond)
		}
	}()
	sky := s.aloftAt(day, 300)
	prev := 300
	for cur := 310; cur <= 600; cur += 10 {
		s.clock.Sync(time.Now(), float64(cur), 0)
		var ended bool
		if prev, ended = s.loopTurn(ctx, day, prev, cur, sky); ended {
			t.Fatal("the world ended its day")
		}
		atRest(t, s)
	}
	close(stop)
	<-done
	if s.dayOf("BB") != 0 || s.fliesOn(one[0], s.dayDate("BB", day)) {
		t.Fatalf("at 10:00 UTC the carrier is in day %d and flight 0003 flies: %v; want day 0, on which it does not fly", s.dayOf("BB"), s.fliesOn(one[0], s.dayDate("BB", day)))
	}
	if len(seen) > 0 {
		t.Errorf("%s, %d cabins were sold over what the carrier authorised: the first is %+v", when, len(seen), seen[0])
	}
	if n := sold(); n != 0 || reads < 100 {
		t.Errorf("on day 0 the 2 flights that do not fly have %d seats sold, after %d reads of the check; want none sold, and 100 reads or more", n, reads)
	}
}

// The book of a carrier goes when its own day ends, in a world with the
// calendar and no fill.
//
// The world is earlyWorld with no fill. Flight 0003 flies on 1 day of
// the week only: the day of the week of the carrier's day -1, in which
// the world starts. A record with 2 seats on it is in the carrier's
// book, and the count has the 2 seats. The loop flies the world through
// the turn of the carrier's day at 09:00 UTC. On day 0 the flight does
// not fly and has no seat. The book has no record then and the count no
// seat, and no reading of /invariants.json beside the loop has a cabin
// sold over its seats.
//
// Until 1 January 2027 the turn of a carrier's day took the book only
// in a world that writes its books again. The record stayed, and the
// cabin had 2 seats sold of 0.
func TestTheBookOfACarrierGoesAtItsOwnTurn(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	unfilled := func(m *world.Manifest) *Sim {
		s, err := Boot(ctx, m, Options{GDSCount: 1, Still: true, Warp: 600, Calendar: true, Log: slog.New(&errorLines{})})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Stop)
		atMinute(s, 300)
		if !s.localClock() || !s.isBack("BB") || s.dayOf("BB") != -1 {
			t.Fatalf("at 05:00 UTC the world is by the local clock: %v, and the carrier is in day %d; want day -1", s.localClock(), s.dayOf("BB"))
		}
		return s
	}
	// The day of the week of the carrier's day -1, from a world that is
	// booted for that question alone.
	first := unfilled(earlyWorld())
	weekday, counts := first.weekdayOf("BB", first.dayDate("BB", first.BookingDate))
	first.Stop()
	if !counts {
		t.Fatal("the world has no days of the week")
	}
	wd := int(weekday)
	if wd == 0 {
		wd = 7
	}
	m := earlyWorld()
	for i := range m.Flights {
		if m.Flights[i].Number == "0003" {
			m.Flights[i].Days = fmt.Sprint(wd)
		}
	}
	s := unfilled(m)
	day, tn := s.BookingDate, s.Tenants["BB"]
	var f world.Flight
	for _, g := range s.timetable("BB") {
		if g.Number == "0003" {
			f = g
		}
	}
	rec := preDay(1, "STAYS", 2, s.dateOf("BB"), "ota", f)
	rec.CreatedAt, rec.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	if err := tn.Store.CreatePNR(ctx, rec, []store.Event{{Type: "created"}}); err != nil {
		t.Fatal(err)
	}
	s.rebuildInventories(ctx)
	sold := func() int {
		n, _, _ := (seatWorld{s}).inInventory(f)
		return n
	}
	if !s.fliesOn(f, s.dayDate("BB", day)) || sold() != 2 || recordsIn(ctx, t, tn.Store) != 1 {
		t.Fatalf("on day -1 flight 0003 flies: %v, the count has %d seats and the book %d records; want a flight with 2 seats in 1 record", s.fliesOn(f, s.dayDate("BB", day)), sold(), recordsIn(ctx, t, tn.Store))
	}
	stop, done := make(chan struct{}), make(chan struct{})
	var seen []Oversold
	reads := 0
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if v := s.Invariants(); len(v.Oversold) > 0 && seen == nil {
				seen = v.Oversold
			}
			reads++
			time.Sleep(200 * time.Microsecond)
		}
	}()
	sky := s.aloftAt(day, 300)
	prev := 300
	for cur := 310; cur <= 600; cur += 10 {
		s.clock.Sync(time.Now(), float64(cur), 0)
		var ended bool
		if prev, ended = s.loopTurn(ctx, day, prev, cur, sky); ended {
			t.Fatal("the world ended its day")
		}
		atRest(t, s)
	}
	close(stop)
	<-done
	if s.dayOf("BB") != 0 || s.fliesOn(f, s.dayDate("BB", day)) {
		t.Fatalf("at 10:00 UTC the carrier is in day %d and flight 0003 flies: %v; want day 0, on which it does not fly", s.dayOf("BB"), s.fliesOn(f, s.dayDate("BB", day)))
	}
	if len(seen) > 0 {
		t.Errorf("%d cabins were sold over their seats while the day turned: the first is %+v", len(seen), seen[0])
	}
	// On 1 starved processor the check was read 54 times.
	if n, recs := sold(), recordsIn(ctx, t, tn.Store); n != 0 || recs != 0 || reads < 10 {
		t.Errorf("on day 0 the count has %d seats on flight 0003 and the book has %d records, after %d reads of the check; want none, and 10 reads or more", n, recs, reads)
	}
}
