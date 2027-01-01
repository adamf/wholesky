package sim

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// A booking is in the book until its flight has left, by the delay that
// the flight has, and while its flight is cancelled.
//
// The world is by the UTC clock. LATE01 is on a flight that the plan
// gives a delay of 240 minutes, and GONE01 is on a flight that the plan
// cancels. Each booking has the time of the schedule, as the fill writes
// it.
//
//   - 200 minutes after the time of the schedule of the late flight, the
//     flight has not left: the retention takes no record.
//   - 340 minutes after it, the flight left 100 minutes ago: the record
//     stays.
//   - 421 minutes after it, the flight left 181 minutes ago, 1 minute more
//     than the 180 that a record stays: the retention takes LATE01. It
//     does not take GONE01: that flight is cancelled, and the passenger
//     has no other flight and no money back.
//   - The passenger of GONE01 gets the money back: the segment is no
//     place on the flight any more, and the retention takes the record.
//
// Until 31 December 2026 the retention read the time that the booking
// has. LATE01 went 181 minutes after the time of the schedule, 59 minutes
// before the flight left, and GONE01 went at the same age: a flight that
// was cancelled then had nobody to give another flight to.
func TestALateFlightKeepsItsBookingsUntilItHasLeft(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{GDSCount: 1, Still: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if s.localClock() || !s.planned() {
		t.Fatalf("the world is by the local clock: %v, and has a plan: %v; want a world by the UTC clock with a plan", s.localClock(), s.planned())
	}
	// 2 flights of 1 carrier that leave at the same minute or later, early
	// enough for 421 minutes of the same day.
	var late, gone world.Flight
	for _, c := range m.Carriers {
		for _, g := range s.Flights[c.Designator] {
			if g.Marketing != "" || g.DepMin < 6*60 || g.DepMin > 14*60 {
				continue
			}
			switch {
			case late.Number == "":
				late = g
			case gone.Number == "" && g.Carrier == late.Carrier && g.DepMin >= late.DepMin && g.DepMin <= late.DepMin+20:
				gone = g
			}
		}
		if gone.Number == "" {
			late = world.Flight{}
		}
	}
	if gone.Number == "" {
		t.Fatal("no 2 flights of 1 carrier that leave within 20 minutes of each other between 06:00 and 14:00")
	}
	tn, day := s.Tenants[late.Carrier], s.BookingDate
	wire := strings.ToUpper(day.Format("02Jan"))
	book := func(locator string, f world.Flight) {
		rec := &pnr.PNR{RecordLocator: locator, Status: pnr.StatusTicketed,
			Passengers: []pnr.Passenger{{Ref: 1, Surname: "WAITER", Given: "PAT", Title: "MR", Type: pnr.PaxAdult}},
			Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Depart: day, WireDate: wire,
				DepartTime: hhmmDigits(f.DepMin), Board: f.From, Off: f.To, Status: "HK", Seats: 1}},
		}
		if err := tn.Store.CreatePNR(ctx, rec, nil); err != nil {
			t.Fatal(err)
		}
	}
	book("LATE01", late)
	book("GONE01", gone)
	s.flightPlan(late).Update(late, func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay = 240, 240 })
	s.flightPlan(gone).Update(gone, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	has := func(locator string) bool {
		_, err := tn.Store.GetPNR(ctx, locator)
		return err == nil
	}
	// pass runs the retention at a minute after the time of the schedule
	// of the late flight, and says which of the 2 records the book has.
	pass := func(after int) (lateThere, goneThere bool) {
		s.clock.Sync(time.Now(), float64(late.DepMin+after), 0)
		s.retire(ctx)
		return has("LATE01"), has("GONE01")
	}
	for _, c := range []struct {
		after      int
		late, gone bool
		why        string
	}{
		{200, true, true, "the late flight has not left"},
		{340, true, true, "the late flight left 100 minutes ago"},
		{421, false, true, "the late flight left 181 minutes ago, and the other flight is cancelled"},
	} {
		if l, g := pass(c.after); l != c.late || g != c.gone {
			t.Errorf("%d minutes after the time of the schedule the book has LATE01: %v and GONE01: %v; want %v and %v: %s", c.after, l, g, c.late, c.gone, c.why)
		}
	}
	rec, err := tn.Store.GetPNR(ctx, "GONE01")
	if err != nil {
		t.Fatal(err)
	}
	rec.Segments[0].Status = "XX"
	if err := tn.Store.UpdatePNR(ctx, rec, rec.Version, nil); err != nil {
		t.Fatal(err)
	}
	if _, g := pass(421); g {
		t.Error("the book has GONE01 after the passenger got the money back; want that the retention takes it")
	}
}
