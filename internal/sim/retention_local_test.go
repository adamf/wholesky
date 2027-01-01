package sim

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/world"
)

// The book of a carrier keeps the bookings of a flight until the flight
// has left, by the carrier's own day.
//
// The carrier's day begins at 09:00 UTC, and its date of the wire is the
// UTC date. Flight 0006 leaves at minute 1,920 of its day, which is 08:00
// UTC of the next UTC day: its segment has the carrier's date and the time
// 0800. Flight 0001 leaves at minute 570, with the time 0930.
//
// At 11:40 UTC (minute 700) flight 0001 left 130 minutes ago and flight
// 0006 leaves in 1,220 minutes: the retention takes no record. At 16:40
// UTC (minute 1,000) flight 0001 left 430 minutes ago, which is more than
// the 180 minutes that a record stays: the retention takes its record,
// and keeps that of flight 0006.
//
// Until 31 December 2026 the retention took the date and the time of a
// segment as an instant of the UTC day. At 11:40 UTC the time 0800 of the
// same date was 220 minutes ago, and the record of flight 0006 went 20
// hours before its flight.
func TestTheBookKeepsAFlightThatLeavesAfterTheUTCMidnight(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	at := 700.0
	s, err := Boot(ctx, earlyWorld(), Options{GDSCount: 1, Still: true, Warp: 600, clockAt: &at, Log: slog.New(&errorLines{})})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if !s.localClock() || s.isBack("BB") || !s.dateOf("BB").Equal(s.utcDate()) {
		t.Fatalf("the carrier is in the day before: %v, and its date is %s; want it in the UTC day, with the UTC date %s", s.isBack("BB"), s.dateOf("BB"), s.utcDate())
	}
	tn, date := s.Tenants["BB"], s.dateOf("BB")
	wire := strings.ToUpper(date.Format("02Jan"))
	book := func(locator string, f world.Flight) {
		rec := &pnr.PNR{RecordLocator: locator, Status: pnr.StatusTicketed,
			Passengers: []pnr.Passenger{{Ref: 1, Surname: "KEEPER", Given: "PAT", Title: "MR", Type: pnr.PaxAdult}},
			Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Depart: date, WireDate: wire,
				DepartTime: hhmm(f.DepMin), Board: f.From, Off: f.To, Status: "HK", Seats: 1}},
		}
		if err := tn.Store.CreatePNR(ctx, rec, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range s.timetable("BB") {
		switch f.Number {
		case "0001":
			book("EARLY1", f)
		case "0006":
			book("LATE06", f)
			if hhmm(f.DepMin) != "0800" || f.DepMin != 1920 {
				t.Fatalf("flight 0006 leaves at minute %d, with the time %s; want 1920 and 0800", f.DepMin, hhmm(f.DepMin))
			}
		}
	}
	has := func(locator string) bool {
		_, err := tn.Store.GetPNR(ctx, locator)
		return err == nil
	}
	if n, _ := s.retire(ctx); n != 0 || !has("EARLY1") || !has("LATE06") {
		t.Fatalf("at 11:40 UTC the retention took %d records; the book has the record of flight 0001: %v, and of flight 0006: %v; want none taken", n, has("EARLY1"), has("LATE06"))
	}
	s.clock.Sync(time.Now(), 1000, 0)
	if n, _ := s.retire(ctx); n != 1 || has("EARLY1") || !has("LATE06") {
		t.Errorf("at 16:40 UTC the retention took %d records; the book has the record of flight 0001: %v, and of flight 0006: %v; want only that of flight 0001 taken", n, has("EARLY1"), has("LATE06"))
	}
}
