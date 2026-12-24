package sim

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/interline"
	"github.com/adamf/wholesky/internal/world"
)

// within waits for a thing that the world's messages bring about. A
// message crosses 2 sockets and a switch, and a machine under load takes
// its time: the wait is 5 minutes at the most.
func within(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for until := time.Now().Add(5 * time.Minute); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("after 5 minutes: %s", what)
}

// atTheCounter has a carrier's airport open a flight from its name list
// and check each party of the list in. listed is the passengers that the
// list must have, each with a ticket. It gives the flight as departure
// control has it then.
func atTheCounter(ctx context.Context, t *testing.T, tn *host.Tenant, f world.Flight, day time.Time, listed int) (dcs.Key, *dcs.Flight) {
	t.Helper()
	key := dcs.Key{Flight: f.Carrier + f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: f.From}
	if err := tn.SendPNL(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	within(t, "the airport does not have the name list of "+key.Flight, func() bool {
		fl, err := tn.DCS.Flight(key)
		if err != nil {
			return false
		}
		ticketed := 0
		for _, p := range fl.Passengers {
			if p.Ticket != "" {
				ticketed++
			}
		}
		return fl.Complete && ticketed == listed
	})
	fl, _ := tn.DCS.Flight(key)
	seen := map[string]bool{}
	for _, p := range fl.Passengers {
		if seen[p.Party] {
			continue
		}
		seen[p.Party] = true
		acc, err := tn.DCS.Accept(ctx, key, dcs.AcceptRequest{Locator: p.Locator, Surname: p.Surname})
		if err != nil {
			t.Fatalf("check-in of %s: %v", p.Locator, err)
		}
		tn.OnAccept(ctx, acc)
	}
	fl, _ = tn.DCS.Flight(key)
	return key, fl
}

// The life of a coupon at the airport, on the book of bookCancelledDay.
// BA0100 flies, with its 13 passengers: the 2 of PAX001, the 4 of PAX002,
// the 5 of PAX003, the 1 of PAX004 and the 1 of PAX005. Each has a BA
// ticket with 1 coupon for BA0100, open (O) from the sale.
//
//   - Check-in accepts the 13: each coupon is checked in (C).
//   - An agent takes the passenger of PAX004 off: that coupon is open
//     again.
//   - The 12 are through the gate: lifted (L).
//   - The door closes: the 12 coupons are flown (F), and the 1 is open.
//
// That is 13 + 1 + 12 + 12 = 38 coupons changed. Check-in writes 5
// records and the agent 1. The gate has 1 wave and writes the 4 records
// of the 12. The door reads the 5 records of the 13 who came and writes
// those 4: 14 writes in 4 steps.
//
// After the flight a refund that names no segment finds nothing in the
// booking of the 4, and an exchange finds nothing. The booking of the
// passenger who was taken off has an open coupon, and the refund takes
// it.
//
// The money is as it was. The ledger has the 15 fares of 150 dollars
// before the first step and after the last, 225,000 cents, and BA's
// revenue of the day is the same 225,000 after the flight has left: the
// 13 fares of BA0100, and the 2 of BA0104, which the day's plan has
// cancelled. The settlement's gross does not change.
func TestTheCouponsOfAFlightThatFlies(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day, f := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	w := seatWorld{s}
	s.Settle(ctx)
	gross := s.Settlement().Gross
	revenue := w.scoreAt("BA", 660).Revenue
	if revenue != 225000 {
		t.Fatalf("before the airport BA's revenue at 11:00 is %d cents, want 225000", revenue)
	}
	docs := func(want map[string]string) {
		t.Helper()
		for loc, d := range want {
			if got := documents(t, ba, loc); got != d {
				t.Errorf("%s holds %q, want %q", loc, got, d)
			}
		}
	}
	repeat := func(n int, doc string) string { return strings.TrimSuffix(strings.Repeat(doc+", ", n), ", ") }
	all := func(status string) map[string]string {
		return map[string]string{"PAX001": repeat(2, "BA0100 "+status), "PAX002": repeat(4, "BA0100 "+status), "PAX003": repeat(5, "BA0100 "+status),
			"PAX004": "BA0100 " + status, "PAX005": "BA0100 " + status}
	}
	docs(all("O"))

	key, fl := atTheCounter(ctx, t, ba, f, day, 13)
	if c := fl.Counts(); c.Accepted != 13 {
		t.Fatalf("check-in accepted %d of 13: %+v", c.Accepted, c)
	}
	docs(all("C"))
	if got, want := ba.Coupons(), (host.CouponCounts{Steps: 5, Records: 5, Written: 5, Changed: 13}); got != want {
		t.Errorf("after check-in the counts are %+v, want %+v", got, want)
	}
	// The agent takes the passenger of PAX004 off.
	for _, p := range fl.Passengers {
		if p.Locator != "PAX004" {
			continue
		}
		off, err := ba.DCS.Offload(ctx, key, p.ID, "the passenger is not fit to fly")
		if err != nil {
			t.Fatal(err)
		}
		ba.OnOffload(ctx, fl, off)
	}
	want := all("C")
	want["PAX004"] = "BA0100 O"
	docs(want)

	if err := ba.Board(ctx, f, day, 14); err != nil {
		t.Fatal(err)
	}
	if fl, _ = ba.DCS.Flight(key); fl.Counts().Boarded != 12 {
		t.Fatalf("the gate boarded %d, want 12: %+v", fl.Counts().Boarded, fl.Counts())
	}
	want = all("L")
	want["PAX004"] = "BA0100 O"
	docs(want)
	if got, want := ba.Coupons(), (host.CouponCounts{Steps: 7, Records: 10, Written: 10, Changed: 26}); got != want {
		t.Errorf("after the gate the counts are %+v, want %+v", got, want)
	}

	if err := ba.Close(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	want = all("F")
	want["PAX004"] = "BA0100 O"
	docs(want)
	if got, want := ba.Coupons(), (host.CouponCounts{Steps: 8, Records: 15, Written: 14, Changed: 38}); got != want {
		t.Errorf("after the door the counts are %+v, want %+v", got, want)
	}

	// A refund and an exchange that name no segment do not touch a flown
	// coupon.
	if _, err := ba.Gateway.Refund(ctx, "PAX002", gateway.RefundOptions{By: "test", Reason: "after the flight"}); !errors.Is(err, gateway.ErrNothingToRefund) {
		t.Errorf("a refund of the booking of 4 after the flight: %v, want nothing to refund", err)
	}
	if _, err := ba.Gateway.Exchange(ctx, "PAX002", gateway.ExchangeOptions{By: "test"}); !errors.Is(err, gateway.ErrNothingToExchange) {
		t.Errorf("an exchange of the booking of 4 after the flight: %v, want nothing to exchange", err)
	}
	if _, err := ba.Gateway.Refund(ctx, "PAX004", gateway.RefundOptions{By: "test", Reason: "taken off"}); err != nil {
		t.Errorf("a refund of the passenger who was taken off: %v", err)
	}
	want["PAX004"] = "BA0100 R"
	docs(want)

	// Each fare is counted once, as before.
	if got := s.Ledger.Total(); got != 225000 {
		t.Errorf("the ledger has %d cents after the flight, want the 225000 that it had", got)
	}
	if got := w.scoreAt("BA", 660).Revenue; got != revenue {
		t.Errorf("BA's revenue at 11:00 is %d cents after the airport, want the %d that it was", got, revenue)
	}
	s.Settle(ctx)
	if got := s.Settlement().Gross; got != gross {
		t.Errorf("the settlement's gross is %d after the flight, want the %d that it was", got, gross)
	}
	// BA flew its own tickets: nobody bills anybody.
	s.Bill(ctx)
	if b := s.Billing(); b.Invoices != 0 {
		t.Errorf("the billing has %d invoices for a carrier's own tickets, want none", b.Invoices)
	}
}

// A flight that is cancelled after check-in gives each coupon back. The
// 13 of BA0100 are checked in (C). BA cancels the flight: departure
// control takes them off, and each coupon is open (O) before the
// passengers are moved. The reissue of a moved passenger's ticket then
// exchanges the open coupon (E), as in
// TestTheCarrierReissuesTheTicketOfAPassengerItMoves: with a coupon left
// at C the old ticket kept it, and the passenger had 2 tickets for 1 trip.
func TestACancelledFlightGivesItsCouponsBack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	if _, fl := atTheCounter(ctx, t, ba, dead, day, 13); fl.Counts().Accepted != 13 {
		t.Fatalf("check-in accepted %d of 13", fl.Counts().Accepted)
	}
	if got := documents(t, ba, "PAX003"); got != "BA0100 C, BA0100 C, BA0100 C, BA0100 C, BA0100 C" {
		t.Fatalf("the 5 hold %q before the cancellation, want 5 coupons checked in", got)
	}
	if _, err := (seatWorld{s}).Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passOver(t, ba, dead, 1)
	if r.Moved != 7 || r.Left != 5 {
		t.Fatalf("after the pass: %+v\nwant 7 moved and 5 left", r)
	}
	repeat := func(n int, doc string) string { return strings.TrimSuffix(strings.Repeat(doc+", ", n), ", ") }
	for loc, want := range map[string]string{
		"PAX001": repeat(2, "BA0100 E") + ", " + repeat(2, "new BA0102 O"),
		"PAX002": repeat(4, "BA0100 E") + ", " + repeat(4, "new BA0200 O+BA0302 O"),
		// The 5 are left on the cancelled flight: their coupons are open,
		// and a refund can take them.
		"PAX003": repeat(5, "BA0100 O"),
		"PAX005": "BA0100 O",
	} {
		if got := documents(t, ba, loc); got != want {
			t.Errorf("after the cancellation %s holds %q, want %q", loc, got, want)
		}
	}
}

// The 2 carriers of an interline ticket agree on what became of its
// coupon, and the billing reads that. This is the day of
// TestTheCarrierReissuesTheTicketOfAPassengerItMoves at its end: BA
// cancelled BA0100, and LH took the 5 of PAX003 on LH0902, each with a
// new BA ticket that has 1 open coupon for LH0902. LH's own book has the
// booking with those 5 tickets, as BA advised them.
//
// Nobody has flown yet, and LH bills nothing: until 24 December 2026 it
// billed the 5 coupons at once.
//
// LH's airport checks the 5 in. BA hears A (airport control) for each
// coupon. An agent takes 1 passenger off, and BA hears O for that coupon.
// The other 4 board and the door closes: LH's copy has 4 flown coupons
// and 1 open, and BA's tickets have the same, because LH told BA.
//
// LH then bills BA the 4 coupons that it flew. Each passenger's fare is
// 15,000 cents: 60,000, less the interline service charge of 9 per cent,
// 5,400, is 54,600 net. The fifth coupon is open and is not billed.
// BA's ledger has the 225,000 cents of the day's 15 fares before and
// after.
func TestTheCarrierThatFliesACouponTellsTheCarrierThatIssuedIt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, lh, day, dead := s.Tenants["BA"], s.Tenants["LH"], s.BookingDate, by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	passOver(t, ba, dead, 1)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Flight: "BA0100", Board: "XAA", Policy: "any"}); err != nil {
		t.Fatal(err)
	}
	if r := passOver(t, ba, dead, 2); r.Left != 0 || r.ByKind[kindOther] != 5 {
		t.Fatalf("after any carrier was allowed: %+v\nwant 5 on another airline and none left", r)
	}
	repeat := func(n int, doc string) string { return strings.TrimSuffix(strings.Repeat(doc+", ", n), ", ") }
	held := func(status string, n int, rest string) string {
		out := repeat(5, "BA0100 E") + ", " + repeat(n, "new LH0902 "+status)
		if rest != "" {
			out += ", " + rest
		}
		return out
	}
	if got, want := documents(t, ba, "PAX003"), held("O", 5, ""); got != want {
		t.Fatalf("the 5 hold %q, want %q", got, want)
	}
	s.Bill(ctx)
	if inv := s.Billing().ByPair[interline.PairKey("LH", "BA")]; inv != nil {
		t.Errorf("before LH has flown anybody it bills BA %+v, want nothing", inv)
	}

	// LH's book has the 5 tickets, as BA advised them.
	f := by["LH0902"]
	wire := strings.ToUpper(day.Format("02Jan"))
	lhLocator := ""
	within(t, "LH's book does not have the 5 tickets that BA advised", func() bool {
		recs, _ := lh.Store.FindPNRsByFlight(ctx, "LH0902", wire, 100)
		n := 0
		for _, rec := range recs {
			for _, tk := range rec.Tickets {
				if tk.AdvisedBy == "BA" && tk.Number.AirlineCode == s.accountingCode("BA") {
					n++
					lhLocator = rec.RecordLocator
				}
			}
		}
		return n == 5
	})
	key, fl := atTheCounter(ctx, t, lh, f, day, 5)
	if c := fl.Counts(); c.Accepted != 5 {
		t.Fatalf("LH's check-in accepted %d of 5: %+v", c.Accepted, c)
	}
	if got := documents(t, lh, lhLocator); got != repeat(5, "LH0902 C") {
		t.Errorf("LH's copy holds %q after check-in, want 5 coupons checked in", got)
	}
	within(t, "BA was not told that LH has the 5 coupons", func() bool { return documents(t, ba, "PAX003") == held("A", 5, "") })

	off, err := lh.DCS.Offload(ctx, key, fl.Passengers[4].ID, "the passenger is not fit to fly")
	if err != nil {
		t.Fatal(err)
	}
	lh.OnOffload(ctx, fl, off)
	within(t, "BA was not told that 1 coupon is open again", func() bool { return documents(t, ba, "PAX003") == held("A", 4, "new LH0902 O") })

	if err := lh.Board(ctx, f, day, 14); err != nil {
		t.Fatal(err)
	}
	if fl, _ = lh.DCS.Flight(key); fl.Counts().Boarded != 4 {
		t.Fatalf("LH's gate boarded %d, want 4: %+v", fl.Counts().Boarded, fl.Counts())
	}
	if err := lh.Close(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	if got, want := documents(t, lh, lhLocator), repeat(4, "LH0902 F")+", LH0902 O"; got != want {
		t.Errorf("LH's copy holds %q after the door, want %q", got, want)
	}
	within(t, "BA was not told that LH flew 4 coupons", func() bool { return documents(t, ba, "PAX003") == held("F", 4, "new LH0902 O") })
	// LH told BA 5 times at check-in, once for the passenger who was
	// taken off, and 4 times at the door.
	if got := lh.Coupons(); got.Told != 10 || got.Changed != 5+1+4+4 {
		t.Errorf("LH's counts are %+v, want 10 messages for 14 changes", got)
	}

	s.Bill(ctx)
	inv := s.Billing().ByPair[interline.PairKey("LH", "BA")]
	if inv == nil || inv.Coupons != 4 || inv.Prorate != 60000 || inv.ServiceCharge != 5400 || inv.Net != 54600 {
		t.Errorf("LH bills BA %+v\nwant 4 coupons of 60000 cents, a service charge of 5400 and 54600 net", inv)
	}
	if got := s.Ledger.Total(); got != 225000 {
		t.Errorf("the ledger has %d cents after LH told BA, want the 225000 that it had: a coupon that changes is no sale", got)
	}
}
