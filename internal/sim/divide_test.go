package sim

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"

	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/rescode"
)

// A booking that a distribution system divides keeps its seats in the
// carrier's book.
//
// The small world has 4 carriers, and AF has an EDIFACT link. A party of 3
// buys seats on the first flight of AF that leaves after noon: the count
// of the flight has 3 seats and AF's book holds 3, in 1 record. The
// distribution system then divides the third traveller off, as the demand
// does for 12 parties in 100 ("somebody's plans changed"), and advises AF.
// AF's book then has 2 records, with 2 seats and 1 seat: 3 seats, as the
// count has. Law L13 has no flight short and law L14 no breach.
//
// Until jetway v0.1.147 a carrier took the advisory as a request. Its 1
// record got the seats of the half that moved, 1 seat, and the count kept
// 3: law L13 had the flight as short until it left ("AF0013 from CDG: the
// inventory has 3 seats sold and the books have 1" in 2 live worlds).
func TestADividedBookingKeepsItsSeatsInTheBook(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s := bootWorld(t, Options{GDSCount: 1, Still: true})
	s.clock.Sync(time.Now(), 6*60, 0)
	var fs []world.Flight
	for _, f := range s.flying("AF") {
		if f.Marketing == "" && f.DepMin > 12*60 {
			fs = append(fs, f)
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].Number+fs[i].From < fs[j].Number+fs[j].From })
	if len(fs) == 0 {
		t.Fatal("AF has no flight of its own after noon")
	}
	f, w, tn := fs[0], s.BookingDate, s.Tenants["AF"]
	names := []gateway.BookingPassenger{{Surname: "PARTY", Given: "A", Title: "MR"}, {Surname: "PARTY", Given: "B", Title: "MS"}, {Surname: "PARTY", Given: "C", Title: "MR"}}
	res, err := s.GDS.Book(ctx, &gateway.BookingRequest{Passengers: names,
		Segments: []gateway.BookingSegment{{Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Date: strings.ToUpper(w.Format("02Jan")), Board: f.From, Off: f.To, Seats: 3}},
		Agent:    "wholesky", Channel: "sim"})
	if err != nil {
		t.Fatal(err)
	}
	settleAll(t, s, []string{res.PNR.RecordLocator})
	rec, err := s.GDSes[0].Store.GetPNR(ctx, res.PNR.RecordLocator)
	if err != nil || len(rec.Segments) != 1 || !rescode.ActionCode(rec.Segments[0].Status).Confirmed() {
		t.Fatalf("the party of 3 on %s%s is not confirmed: %+v, %v", f.Carrier, f.Number, rec, err)
	}
	seats := seatsOn(tn, f, w)
	if got, want := cabinAt(ctx, t, tn, f, w, cabinOf{seats, 3, 3}), (cabinOf{seats, 3, 3}); got != want || recordsIn(ctx, t, tn.Store) != 1 {
		t.Fatalf("with the party booked, %s%s has %+v in %d records; want %+v in 1", f.Carrier, f.Number, got, recordsIn(ctx, t, tn.Store), want)
	}

	split, err := s.GDS.Split(ctx, gateway.SplitRequest{Locator: res.PNR.RecordLocator, Passengers: []int{3}, By: "test", Reason: "traveller separated"})
	if err != nil {
		t.Fatalf("the division: %v", err)
	}
	if len(split.Advised) != 1 || split.Advised[0] != "AF" {
		t.Fatalf("the system advised %v of the division and not %v, want AF advised", split.Advised, split.Unadvised)
	}
	// The advisory is a message: AF has worked it when its book has the
	// second record, or when its 1 record has other seats.
	for until := time.Now().Add(bookWait); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		if recordsIn(ctx, t, tn.Store) == 2 || placesOn(ctx, t, tn, f, w) != 3 {
			break
		}
	}
	if got, want := cabinAt(ctx, t, tn, f, w, cabinOf{seats, 3, 3}), (cabinOf{seats, 3, 3}); got != want || recordsIn(ctx, t, tn.Store) != 2 {
		t.Errorf("after the division, %s%s has %d seats in the count and %d in the book, in %d records; want 3 and 3, in 2 records", f.Carrier, f.Number, got.counted, got.inBook, recordsIn(ctx, t, tn.Store))
	}
	for i := 0; i < 5; i++ {
		v := s.Invariants()
		if _, breaches, _, first := cabinLawOf(s, 1); v.L13.Short != 0 || breaches != 0 {
			t.Fatalf("after the division, reading %d: law L13 has %d flights short (%s) and law L14 %d breaches (%s); want none", i+1, v.L13.Short, v.L13.First, breaches, first)
		}
	}
}
