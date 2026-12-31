package sim

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// The law of the bookings (L13) counts a flight whose books have fewer
// seats than its inventory has sold, until the flight has left.
//
// A world by the UTC clock writes the bookings of its day, and the clock
// stands at 05:00. The law reads each flight that has not left and finds
// none short. Then each record with a place on 1 flight goes from its
// carrier's book, as the retention took the records of a late flight. The
// law counts each flight that those records had a place on, with the
// seats of those places. A booking that the carrier could not confirm is
// in the book with no place, and its seats are not counted. The flight has a delay of 60 minutes: 10 minutes
// after its time of the schedule the law reads it still, and 70 minutes
// after, the flight has left and the law does not read it. A flight that
// is cancelled is read after its time: its passengers have no other
// flight yet.
func TestTheLawOfTheBookingsCountsAFlightWhoseBookIsShort(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Fill: 0.8, Warp: 600, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.clock.Sync(time.Now(), 5*60, 0)
	s.purgeTenants(ctx, time.Now())
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	law := s.invariants(ctx).L13
	if law.Flights == 0 || law.Short != 0 || law.Seats != 0 || law.Unread != 0 {
		t.Fatalf("with each booking in its book the law read %d flights and found %d short by %d seats (%s), with %d books not read; want flights, and none short", law.Flights, law.Short, law.Seats, law.First, law.Unread)
	}
	// take takes each record with a place on a flight out of its carrier's
	// book, and gives the seats of the places that the records had on each
	// flight of the day.
	wire := strings.ToUpper(s.BookingDate.Format("02Jan"))
	take := func(f world.Flight) map[string]int {
		lost := map[string]int{}
		on := func(p *pnr.PNR) bool {
			for _, sg := range p.Segments {
				if sg.Carrier == f.Carrier && sg.FlightNum == f.Number && sg.Board == f.From && liveSegment(sg.Status) {
					return true
				}
			}
			return false
		}
		if _, err := s.Tenants[f.Carrier].Store.(store.Pruner).PruneRecords(ctx, func(p *pnr.PNR) bool {
			if !on(p) {
				return true
			}
			for _, sg := range p.Segments {
				if sg.Type == pnr.SegmentAir && liveSegment(sg.Status) && sg.WireDate == wire {
					lost[sg.Carrier+sg.FlightNum+"/"+sg.Board] += sg.Seats
				}
			}
			return false
		}); err != nil {
			t.Fatal(err)
		}
		return lost
	}
	// 2 flights of 1 carrier with bookings, each after 08:00.
	var late, gone world.Flight
	for _, code := range tenantCodes(s) {
		for _, f := range s.flying(code) {
			if sold, _, ok := (seatWorld{s}).inInventory(f); !ok || sold == 0 || f.DepMin < 8*60 || f.DepMin > 20*60 {
				continue
			}
			if late.Number == "" {
				late = f
			} else if gone.Number == "" && f.Carrier == late.Carrier && f.DepMin >= late.DepMin {
				gone = f
			}
		}
		if gone.Number != "" {
			break
		}
		late = world.Flight{}
	}
	if gone.Number == "" {
		t.Fatal("no 2 flights of 1 carrier with bookings")
	}
	sold, _, _ := (seatWorld{s}).inInventory(late)
	lost := take(late)
	seats := 0
	for _, n := range lost {
		seats += n
	}
	if lost[late.Carrier+late.Number+"/"+late.From] != sold {
		t.Fatalf("the records that went had %d seats on the flight, and its inventory has %d sold", lost[late.Carrier+late.Number+"/"+late.From], sold)
	}
	// A booking that the carrier could not confirm (UN) is a record with
	// no place on the flight: its 2 seats are not seats of the books.
	unable := &pnr.PNR{RecordLocator: "UNABLE", Status: pnr.StatusOpen,
		Passengers: []pnr.Passenger{{Ref: 1, Surname: "ASKER", Given: "PAT", Title: "MR", Type: pnr.PaxAdult}, {Ref: 2, Surname: "ASKER", Given: "SAM", Title: "MR", Type: pnr.PaxAdult}},
		Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: late.Carrier, FlightNum: late.Number, Class: "Y", Depart: s.BookingDate, WireDate: wire,
			DepartTime: hhmmDigits(late.DepMin), Board: late.From, Off: late.To, Status: "UN", Seats: 2}}}
	if err := s.Tenants[late.Carrier].Store.CreatePNR(ctx, unable, nil); err != nil {
		t.Fatal(err)
	}
	law = s.invariants(ctx).L13
	if law.Short != len(lost) || law.Seats != seats || !strings.Contains(law.First, "the books have") {
		t.Errorf("with the records of %s%s gone the law found %d flights short by %d seats (%s); want the %d flights that those records had a place on, short by %d seats", late.Carrier, late.Number, law.Short, law.Seats, law.First, len(lost), seats)
	}
	// The flight has a delay of 60 minutes. 10 minutes after its time of
	// the schedule it has not left, and the law reads it still. 70 minutes
	// after, it has left, and the law does not read it. The other flights
	// that lost a seat and have not left are short still.
	s.flightPlan(late).Update(late, func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay = 60, 60 })
	for _, after := range []int{10, 70} {
		now := late.DepMin + after
		s.clock.Sync(time.Now(), float64(now), 0)
		want, wantSeats, own := 0, 0, 0
		for _, f := range s.flying(late.Carrier) {
			if n := lost[f.Carrier+f.Number+"/"+f.From]; n > 0 && now < f.DepMin+s.fateOf(f).DepDelay {
				want, wantSeats = want+1, wantSeats+n
				if f.Number == late.Number && f.From == late.From {
					own = n
				}
			}
		}
		if (after == 10) != (own == sold) {
			t.Fatalf("%d minutes after the time of the schedule the test has %d seats of the late flight in its count, and the flight sold %d", after, own, sold)
		}
		law = s.invariants(ctx).L13
		if law.Short != want || law.Seats != wantSeats {
			t.Errorf("%d minutes after the time of the schedule of %s%s, which leaves 60 minutes late, the law found %d flights short by %d seats (%s); want %d by %d", after, late.Carrier, late.Number, law.Short, law.Seats, law.First, want, wantSeats)
		}
	}
	// A flight that is cancelled is read after its time.
	s.flightPlan(gone).Update(gone, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	goneSold, _, _ := (seatWorld{s}).inInventory(gone)
	before := s.invariants(ctx).L13
	take(gone)
	s.clock.Sync(time.Now(), float64(max(gone.DepMin, late.DepMin+70)+10), 0)
	law = s.invariants(ctx).L13
	if goneSold == 0 || law.Short == 0 || !strings.Contains(before.First+law.First, "") {
		t.Fatalf("the cancelled flight has %d seats sold, and the law found %d flights short", goneSold, law.Short)
	}
	found := false
	for _, f := range s.flying(gone.Carrier) {
		if f.Number == gone.Number && f.From == gone.From {
			found = true
		}
	}
	if !found || law.Seats < goneSold {
		t.Errorf("10 minutes after the time of the cancelled flight %s%s, whose %d seats have no record, the law found %d flights short by %d seats (%s); want that flight in the count", gone.Carrier, gone.Number, goneSold, law.Short, law.Seats, law.First)
	}
}
