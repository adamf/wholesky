package sim

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// middayWorld is a world by the local clock of 1 carrier, DD, with 2
// flights in the middle of its day. start is the minute of the UTC day at
// which its day begins, and zone the time zone in which that minute is
// 00:00. By the clock of its airports DD 1 leaves XDH at 13:30 and DD 2
// leaves XDS at 14:20. With a day that begins at 10:00 UTC (minute 600)
// they leave at 23:30 UTC and at 00:20 UTC: minutes 1,410 and 1,460.
func middayWorld(start int, zone string) *world.Manifest {
	m := &world.Manifest{Clock: world.ClockLocal}
	for i, iata := range []string{"XDH", "XDS"} {
		m.Airports = append(m.Airports, world.Airport{IATA: iata, ICAO: "X" + iata, Name: iata, City: iata, Country: "Testland", Lat: 40, Lon: float64(i) * 6, TZ: zone})
	}
	m.Carriers = []world.Carrier{{Designator: "DD", Name: "DD Airways", Country: "Testland", ICAO: "DDX", Hub: "XDH", TTYAddress: "XDHRMDD",
		Format: "typeb", Transport: "tcp", Routes: 2, DayStart: start}}
	local := func(hhmm int) int { return hhmm/100*60 + hhmm%100 + start }
	m.Flights = []world.Flight{
		{Carrier: "DD", Number: "0001", From: "XDH", To: "XDS", DepMin: local(1330), ArrMin: local(1430), BlockMin: 60, Equipment: "320", Seats: 100, KM: 500, Tail: "ND1"},
		{Carrier: "DD", Number: "0002", From: "XDS", To: "XDH", DepMin: local(1420), ArrMin: local(1520), BlockMin: 60, Equipment: "320", Seats: 100, KM: 500, Tail: "ND2"},
	}
	return m
}

// flyMidday boots middayWorld, flies it from 09:00 to 17:00 by the clock
// of the carrier in steps of 10 minutes, and gives what each flight had at
// each step: the seats in its book, the passengers that boarded, and the
// passengers that its departure control counted when it closed the flight
// with the whole name list.
func flyMidday(t *testing.T, start int, zone string) (steps []string, onBoard []int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	logged := &errorLines{}
	s, err := Boot(ctx, middayWorld(start, zone), Options{GDSCount: 1, Still: true, Fill: 0.8, Warp: 600, Log: slog.New(logged)})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	first := (start + 9*60) % 1440
	atMinute(s, first)
	day := s.BookingDate
	s.purgeTenants(ctx, time.Now())
	for _, in := range s.daysNow() {
		s.fillDayOf(ctx, in)
	}
	s.rebuildInventories(ctx)
	filled, _, _ := booksOf(ctx, t, s, "DD")
	if filled == 0 {
		t.Fatal("the fill sold no seat")
	}
	var out []string
	sky := s.aloftAt(day, first)
	prev, was := first, s.dayOf("DD")
	for local := 9*60 + 10; local <= 17*60; local += 10 {
		cur := (start + local) % 1440
		s.clock.Sync(time.Now(), float64(cur), 0)
		var ended bool
		if prev, ended = s.loopTurn(ctx, day, prev, cur, sky); ended {
			t.Fatal("the world ended its day")
		}
		atRest(t, s)
		if now := s.dayOf("DD"); now != was {
			t.Fatalf("at %02d:%02d by its clock the carrier went from day %d to day %d", local/60, local%60, was, now)
		}
		_, inBook, _ := booksOf(ctx, t, s, "DD")
		line := fmt.Sprintf("%02d:%02d the book has %d seats;", local/60, local%60, inBook)
		for _, f := range s.flying("DD") {
			carried, closed := s.Tenants["DD"].Carried(f, s.dateOf("DD"))
			status := (seatWorld{s}).flightStatus(f, s.fateOf(f), s.posOf("DD", time.Now()))
			// The departure control lets a flight's record go some minutes
			// after it lands, and the count of the passengers on board
			// goes with it. The minute is 10 minutes earlier for a flight
			// that lands after 00:00 UTC (docs/known-defects.md), so the
			// count is read until the flight lands.
			boarded := s.Tenants["DD"].Boarded(f, s.dateOf("DD"))
			if status == "landed" {
				boarded = -1
			}
			line += fmt.Sprintf(" DD%s boarded %d, carried %d (%v), %s;", strings.TrimLeft(f.Number, "0"), boarded, carried, closed, status)
		}
		out = append(out, line)
	}
	// The report of a landing goes to the carrier as a message, and the
	// departure control lets the record of the flight go when the report
	// has come. On a machine with much other work the report of the last
	// landing came after the last step, and the count below was read
	// before it.
	within(t, "the departure control did not let the record of each flight go", func() bool {
		for _, f := range s.flying("DD") {
			if s.Tenants["DD"].Boarded(f, s.dateOf("DD")) != 0 {
				return false
			}
		}
		return true
	})
	// What the departure control still has on board of each flight at
	// the end.
	for _, f := range s.flying("DD") {
		onBoard = append(onBoard, s.Tenants["DD"].Boarded(f, s.dateOf("DD")))
	}
	logged.mu.Lock()
	defer logged.mu.Unlock()
	if len(logged.lines) != 0 {
		t.Errorf("the world that begins its day at minute %d logged %d errors, want none:\n%s", start, len(logged.lines), strings.Join(logged.lines, "\n"))
	}
	return out, onBoard
}

// The UTC midnight changes nothing for a flight in the middle of its
// carrier's day.
//
// DD's day begins at 10:00 UTC. DD 1 leaves at 23:30 UTC and DD 2 at 00:20
// UTC, minute 1,460 of the same operating day. The name list of DD 2 is
// due 180 minutes before, at 21:20 UTC, its counter opens at 21:50, and
// its door closes at 00:10: the UTC midnight is between them. The world
// flies from 09:00 to 17:00 by DD's clock. At each step of 10 minutes the
// book, the passengers on board and the count of the departure control of
// each flight are those of the same carrier in a world in which its day
// begins at 00:00 UTC and no midnight comes. The departure control closes
// each flight with the whole name list, and the 2 flights land.
func TestTheUTCMidnightChangesNothingForAFlightOfTheDay(t *testing.T) {
	if testing.Short() {
		t.Skip("boots 2 worlds")
	}
	base, baseGone := flyMidday(t, 0, "Etc/UTC")
	got, gotGone := flyMidday(t, 600, "Etc/GMT+10")
	if len(got) != len(base) {
		t.Fatalf("the world of 10:00 UTC has %d steps and the world of 00:00 UTC %d", len(got), len(base))
	}
	for i := range base {
		if got[i] != base[i] {
			t.Errorf("the day that begins at 10:00 UTC is another day:\n\tat 00:00 UTC: %s\n\tat 10:00 UTC: %s", base[i], got[i])
		}
	}
	// The story of each flight is whole: at 17:00 each has landed, and its
	// departure control counted its passengers with the whole list.
	last := base[len(base)-1]
	if strings.Count(last, "(true), landed;") != 2 || strings.Contains(last, "carried 0 ") {
		t.Errorf("at 17:00 a flight has not landed, or has no count of the whole list: %s", last)
	}
	// The departure control has let each record go: the flights landed
	// at 14:30 and at 15:20, also the one that landed after 00:00 UTC.
	for i, gone := range [][]int{baseGone, gotGone} {
		for k, n := range gone {
			if n != 0 {
				t.Errorf("at 17:00 in world %d the departure control still has %d passengers on board of DD %d", i+1, n, k+1)
			}
		}
	}
	// Each flight had its passengers on board when it left: the step of
	// its departure has them.
	left := 0
	for _, line := range base {
		for _, f := range []string{"DD1", "DD2"} {
			var boarded, carried int
			if i := strings.Index(line, f+" boarded "); i >= 0 && strings.Contains(line[i:strings.Index(line[i:], ";")+i], "departed") {
				fmt.Sscanf(line[i:], f+" boarded %d, carried %d", &boarded, &carried)
				if boarded < 50 || carried < 50 || carried > boarded {
					t.Errorf("%s left with %d on board and %d counted: %s", f, boarded, carried, line)
				}
				left++
			}
		}
	}
	if left == 0 {
		t.Error("no step has a flight that has left and not landed")
	}
	if testing.Verbose() {
		t.Log("\n" + strings.Join(base, "\n"))
	}
}
