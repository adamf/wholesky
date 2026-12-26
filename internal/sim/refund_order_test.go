package sim

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// refundDay is the world of the routings at 07:00 with 1 booking on
// BA0100: 1 passenger who paid 150 dollars and holds a BA ticket. The
// booking's own number for its answer is under the share that asks for the
// money back, so the party asks for it. BA cancels BA0100 and moves the
// passenger to BA0102, with a new ticket. The party has no contact and is
// not told. It answers at the airport, and at 07:00 it is not there yet.
func refundDay(ctx context.Context, t *testing.T, mode string) (*Sim, *host.Tenant, map[string]world.Flight, string) {
	t.Helper()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	s.clock.Sync(time.Now(), 420, 0)
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	if mode != "" {
		ba.SetCoupons(mode)
	}
	n := 0
	for k := 1; k < 1000 && n == 0; k++ {
		if host.AnswerDraw(fmt.Sprintf("PAX%03d", k)) < 0.08 {
			n = k
		}
	}
	if n == 0 {
		t.Fatal("no booking of the first 999 asks for the money back")
	}
	rec := preDay(n, "REFUND", 1, day, "direct", dead)
	s.Ledger.Load(priced(ticketed(rec, s.accountingCode("BA"), 1), 15000))
	if err := ba.Store.LoadPNRs(ctx, []*pnr.PNR{rec}, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := (seatWorld{s}).Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	if r := passEnds(t, ba, dead, 1); r.Moved != 1 || r.ToAnswer != 1 {
		t.Fatalf("after the pass: %+v\nwant 1 passenger moved, who is still to answer", r)
	}
	loc := rec.RecordLocator
	if got := documents(t, ba, loc); got != "BA0100 E, new BA0102 O" {
		t.Fatalf("the passenger holds %q after the move, want BA0100 E, new BA0102 O", got)
	}
	return s, ba, by, loc
}

// placeOn is the place of a booking's 1 passenger on a flight's list.
func placeOn(t *testing.T, tn *host.Tenant, f world.Flight, day time.Time, locator string) dcs.Status {
	t.Helper()
	key := dcs.Key{Flight: f.Carrier + f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: f.From}
	places := listedOn(t, tn, key, locator)
	if len(places) != 1 {
		t.Fatalf("%s is on the list of %s as %v, want 1 passenger", locator, key.Flight, places)
	}
	for place := range places {
		return place
	}
	return ""
}

// A party that is checked in for its new flight and then asks for the
// money back is taken off the flight first. The book is that of refundDay.
// The counter of BA0102 accepts the passenger: the coupon is checked in
// (C). The party then comes to the counter of the cancelled flight and
// asks for the money back.
//
// The passenger is taken off BA0102, the coupon is open again, and the
// refund takes it: the ticket reads R. The seat of BA0102 is for sale
// again, and the scorecard has the fare of 15,000 cents as a refund.
//
// Until 25 December 2026 the refund came first and found the coupon
// checked in. The ticket kept C, the passenger stayed accepted on BA0102,
// and the scorecard counted the refund.
//
// A carrier that writes its coupons at the door has an open coupon for a
// passenger who is checked in. Its refund took the coupon, and the
// passenger stayed accepted on BA0102 with the money back. That passenger
// is taken off too.
func TestAPartyThatIsCheckedInIsTakenOffBeforeItsRefund(t *testing.T) {
	for _, mode := range []string{host.CouponsAtEachStep, host.CouponsAtTheDoor} {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		s, ba, by, loc := refundDay(ctx, t, mode)
		day, dead, next := s.BookingDate, by["BA0100"], by["BA0102"]
		if _, fl := atTheCounter(ctx, t, ba, next, day, 1); fl.Counts().Accepted != 1 {
			t.Fatalf("%s: check-in accepted %d of 1", mode, fl.Counts().Accepted)
		}
		want := "BA0100 E, new BA0102 C"
		if mode == host.CouponsAtTheDoor {
			want = "BA0100 E, new BA0102 O"
		}
		if got := documents(t, ba, loc); got != want {
			t.Fatalf("%s: the passenger holds %q after check-in, want %q", mode, got, want)
		}
		r := passOver(t, ba, dead, 1)
		if r.Refunded != 1 || r.Moved != 0 || r.Answers[host.AnswerRefund] != 1 {
			t.Errorf("%s: the list has %d refunded, %d moved and the answers %v; want 1 refunded with the answer refund", mode, r.Refunded, r.Moved, r.Answers)
		}
		if got := documents(t, ba, loc); got != "BA0100 E, new BA0102 R" {
			t.Errorf("%s: the passenger holds %q after the answer, want BA0100 E, new BA0102 R", mode, got)
		}
		if got := placeOn(t, ba, next, day, loc); got != dcs.StatusOffloaded {
			t.Errorf("%s: the airport of BA0102 has the passenger as %s, want offloaded", mode, got)
		}
		if got := soldOn(ba, next, day); got != 0 {
			t.Errorf("%s: BA0102 has %d seats sold, want 0", mode, got)
		}
		if got := (seatWorld{s}).scoreAt("BA", 660).Costs["refunds"]; got != 15000 {
			t.Errorf("%s: BA's refunds are %d cents, want 15000", mode, got)
		}
		cancel()
	}
}

// A party that has flown its new flight has no refund. The book is that of
// refundDay. BA0102 takes the passenger, who boards, and the door closes:
// the coupon is flown (F). The party's answer then comes due, and it is
// the answer of a passenger who asks for the money back.
//
// The ticket keeps the flown coupon, the list has no refund and the answer
// "refund: none, the passenger is on the flight", and the scorecard has no
// refund. Until 25 December 2026 the list had the passenger as refunded,
// and the scorecard counted 15,000 cents for a passenger who flew.
//
// A carrier that changes no coupon has the coupon open after the flight.
// Its airport says that the passenger left on the flight, and the party
// has no refund either.
func TestAPartyThatFlewHasNoRefund(t *testing.T) {
	for mode, coupon := range map[string]string{host.CouponsAtEachStep: "F", host.CouponsNever: "O"} {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		s, ba, by, loc := refundDay(ctx, t, mode)
		day, dead, next := s.BookingDate, by["BA0100"], by["BA0102"]
		all := func(*dcs.Passenger) bool { return true }
		flyWith(ctx, t, ba, next, day, 1, all, all)
		if got := documents(t, ba, loc); got != "BA0100 E, new BA0102 "+coupon {
			t.Fatalf("%s: the passenger holds %q after the flight, want BA0100 E, new BA0102 %s", mode, got, coupon)
		}
		r := passOver(t, ba, dead, 1)
		if r.Refunded != 0 || r.Moved != 1 || r.Answers[host.AnswerNoRefund] != 1 || r.Answers[host.AnswerRefund] != 0 {
			t.Errorf("%s: the list has %d refunded, %d moved and the answers %v; want 1 moved and the answer %q", mode, r.Refunded, r.Moved, r.Answers, host.AnswerNoRefund)
		}
		if got := documents(t, ba, loc); got != "BA0100 E, new BA0102 "+coupon {
			t.Errorf("%s: the passenger holds %q after the answer, want the coupon as it was", mode, got)
		}
		if got := placeOn(t, ba, next, day, loc); got != dcs.StatusBoarded {
			t.Errorf("%s: the airport of BA0102 has the passenger as %s, want boarded", mode, got)
		}
		if got := soldOn(ba, next, day); got != 1 {
			t.Errorf("%s: BA0102 has %d seats sold, want the 1 of the passenger who flew", mode, got)
		}
		if got := (seatWorld{s}).scoreAt("BA", 780).Costs["refunds"]; got != 0 {
			t.Errorf("%s: BA's refunds are %d cents, want 0: the passenger flew", mode, got)
		}
		cancel()
	}
}
