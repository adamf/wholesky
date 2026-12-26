package sim

import (
	"context"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/host"
)

// Each of the passengers of a booking who have 1 name has a ticket at the
// airport. BA0100 has 2 bookings: PAX001 is 2 passengers who are both SAM
// TWIN, and PAX002 is 3 passengers who are all KIM TRIPLET. Each of the 5
// has a BA ticket with a coupon for BA0100.
//
// The airport's list has the 5 passengers, each with a ticket number, and
// the 5 numbers are 5 different ones. The 5 check in and board, and the
// door closes: each of the 5 coupons is flown, and departure control had
// no passenger without a ticket.
//
// Until 25 December 2026 the airport gave each ticket of a name to the
// first passenger of the name. The second SAM and the second and third KIM
// had no ticket number, and their coupons stayed open when they flew.
func TestEachOfThePassengersWithOneNameHasATicketAtTheAirport(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day, f := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	twins, triplets := preDay(1, "TWIN", 2, day, "direct", f), preDay(2, "TRIPLET", 3, day, "direct", f)
	for i := range twins.Passengers {
		twins.Passengers[i].Given = "SAM"
	}
	for i := range triplets.Passengers {
		triplets.Passengers[i].Given = "KIM"
	}
	recs := []*pnr.PNR{twins, triplets}
	for i, rec := range recs {
		s.Ledger.Load(priced(ticketed(rec, s.accountingCode("BA"), i+1), 15000))
	}
	if err := ba.Store.LoadPNRs(ctx, recs, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	all := func(*dcs.Passenger) bool { return true }
	key := flyWith(ctx, t, ba, f, day, 5, all, all)
	fl, err := ba.DCS.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	numbers := map[string]int{}
	for _, p := range fl.Passengers {
		if p.Ticket == "" || p.Status != dcs.StatusBoarded {
			t.Errorf("%s/%s of %s is %s with the ticket %q, want on board with a ticket", p.Surname, p.Given, p.Locator, p.Status, p.Ticket)
		}
		numbers[p.Ticket]++
	}
	if len(fl.Passengers) != 5 || len(numbers) != 5 {
		t.Errorf("the airport has %d passengers with the tickets %v, want 5 passengers with 5 numbers", len(fl.Passengers), numbers)
	}
	for loc, want := range map[string]string{"PAX001": "BA0100 F, BA0100 F", "PAX002": "BA0100 F, BA0100 F, BA0100 F"} {
		if got := documents(t, ba, loc); got != want {
			t.Errorf("%s holds the tickets %q, want %q", loc, got, want)
		}
	}
	if got := ba.Coupons(); got.Unticketed != 0 || got.Changed != 10 {
		t.Errorf("departure control's counts are %+v, want 10 coupons changed and no passenger without a ticket", got)
	}
	if got := ba.CouponsAt(); got != host.CouponsAtEachStep {
		t.Fatalf("the carrier changes the coupons at %q", got)
	}
}
