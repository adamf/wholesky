package sim

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/edifact"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/padis"
	"github.com/adamf/jetway/pkg/pnr"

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
//   - Check-in accepts the 13: each coupon is checked in (C). 5 bookings
//     are read and written.
//   - An agent takes the passenger of PAX004 off: that coupon is open
//     again. 1 booking.
//   - The gate has 1 wave. The passenger of PAX005 does not come to it:
//     the gate's own draw for that passenger is 0, and a draw of 0 in 300
//     stays away. The other 11 are through the gate: lifted (L). 3
//     bookings.
//   - The door closes: the 11 coupons are flown (F). Departure control
//     takes the passenger of PAX005 off, and that coupon is open again.
//     The door reads the 5 bookings and writes 4: the booking of PAX004
//     has its open coupon already.
//
// That is 13 + 1 + 11 + 12 = 37 coupons changed with 5 + 1 + 3 + 4 = 13
// writes, in 8 steps: a step is 1 call for 1 party at check-in and for
// the agent, and 1 call for the gate's wave and for the door.
//
// After the flight a refund that names no segment finds nothing in the
// booking of the 4, and an exchange finds nothing. The booking of the
// passenger who was taken off has an open coupon, and the refund takes
// it.
//
// The money is as it was. The ledger has the 15 fares of 150 dollars
// before the first step and after the last, 225,000 cents. BA's revenue
// at 11:00 is the 13 fares of BA0100, which left at 10:00: 195,000 cents
// before the airport's steps and after them. The 2 fares of BA0104 are
// not revenue yet. The settlement's gross does not change.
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
	if revenue != 195000 {
		t.Fatalf("before the airport BA's revenue at 11:00 is %d cents, want 195000", revenue)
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
	// The manifest that a seat reads has each passenger's ticket and the
	// status of its coupon.
	if sum, ok := ba.Summarise("BA0100", "XAA"); !ok || len(sum.Passengers) != 13 || sum.Passengers[0].Coupon != "C" || !strings.HasSuffix(sum.Passengers[0].Ticket, "C1") {
		t.Errorf("the manifest of BA0100 has the first line %+v, want a ticket with coupon 1 checked in", sum.Passengers)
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
	if fl, _ = ba.DCS.Flight(key); fl.Counts().Boarded != 11 {
		t.Fatalf("the gate boarded %d, want 11: %+v", fl.Counts().Boarded, fl.Counts())
	}
	want = all("L")
	want["PAX004"], want["PAX005"] = "BA0100 O", "BA0100 C"
	docs(want)
	if got, want := ba.Coupons(), (host.CouponCounts{Steps: 7, Records: 9, Written: 9, Changed: 25}); got != want {
		t.Errorf("after the gate the counts are %+v, want %+v", got, want)
	}

	if err := ba.Close(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	want = all("F")
	want["PAX004"], want["PAX005"] = "BA0100 O", "BA0100 O"
	docs(want)
	if got, want := ba.Coupons(), (host.CouponCounts{Steps: 8, Records: 14, Written: 13, Changed: 37}); got != want {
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
	// The revenue has the fares and what the passengers who flew bought
	// beside the seat, which is sold at the door. The fares are as they
	// were.
	if sc := w.scoreAt("BA", 660); sc.Revenue-sc.Ancillary != revenue {
		t.Errorf("BA's fares at 11:00 are %d cents after the airport (revenue %d less %d beside the seat), want the %d that they were", sc.Revenue-sc.Ancillary, sc.Revenue, sc.Ancillary, revenue)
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
	// The seat reads the same on the list of the cancelled flight.
	list, _ := ba.ReaccommodationOf(dead)
	for _, m := range list.List {
		if want := "5 x BA0100 E, 4 x new LH0902 F, new LH0902 O"; m.Locator == "PAX003" && m.Coupons != want {
			t.Errorf("the list has the tickets of the 5 as %q, want %q", m.Coupons, want)
		}
		if m.Coupons == "" {
			t.Errorf("the list has no tickets for %s", m.Locator)
		}
	}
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

// tells is a ticket control request from a carrier that says what became
// of coupon 1 of a document.
func tells(t *testing.T, from, to string, number pnr.TicketNumber, status pnr.CouponStatus, ref string) []byte {
	t.Helper()
	ic, err := padis.BuildTKCREQ(nil, number, 1, []padis.CouponRef{{Number: 1, Status: status}}, padis.BuildOptions{
		Sender: edifact.Party{ID: from, Qualifier: "ZZ"}, Recipient: edifact.Party{ID: to, Qualifier: "ZZ"}, ControlRef: ref, MessageRef: "1"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ic.Encode(edifact.EncodeOptions{SegmentPerLine: true})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A coupon that another carrier changes is no sale. BA sold a passenger
// a seat on LH0902 on its own site for 150 dollars, before the day: the
// fill counted the fare, and the ledger has 15,000 cents. LH tells BA that
// it has the coupon (A), and then that it gives the coupon back (O). Each
// message changes BA's record, and BA's reservation system says so on its
// bus. The world heard of the booking there for the first time, and
// counted its fare as a new sale: the ledger had 30,000.
//
// A sale that BA makes afterwards for 100 dollars is counted: 25,000.
//
// A distribution system that is told of a coupon does not count a
// booking either. The system holds a booking, BA tells it that the coupon
// is flown, and the world's count of bookings is as it was. The next
// booking that the system makes is counted: 1 more.
func TestACouponThatAnotherCarrierChangesIsNoSale(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day := s.Tenants["BA"], s.BookingDate
	own := func(n int, cents int64) *pnr.PNR {
		rec := priced(ticketed(preDay(n, "OWNER", 1, day, "direct", by["LH0902"]), s.accountingCode("BA"), n), cents)
		rec.Origin = pnr.Origin{Party: "BA", Agent: "web", Channel: "direct"}
		return rec
	}
	sold := own(7, 15000)
	s.Ledger.Load(sold)
	if err := ba.Store.LoadPNRs(ctx, []*pnr.PNR{sold}, "fill"); err != nil {
		t.Fatal(err)
	}
	if got := s.Ledger.Total(); got != 15000 {
		t.Fatalf("the ledger has %d cents for 1 fare of 150 dollars, want 15000", got)
	}
	for i, status := range []pnr.CouponStatus{pnr.CouponAirport, pnr.CouponOpen} {
		res, err := ba.Gateway.Ingest(ctx, "net", tells(t, "LH", "BA", sold.Tickets[0].Number, status, "CPN"+string(rune('1'+i))))
		if err != nil || res.Err != nil {
			t.Fatalf("LH's message that the coupon is %s: %v %v", status, err, res.Err)
		}
		if got := documents(t, ba, "PAX007"); got != "LH0902 "+string(status) {
			t.Fatalf("after LH's message BA's ticket is %q, want LH0902 %s", got, status)
		}
	}
	// A sale of the day, as BA's reservation system says it.
	fresh := own(8, 10000)
	fresh.Version = 1
	ba.Gateway.Bus.Publish(gateway.EvPNR, map[string]any{"record": fresh})
	within(t, "the world did not count BA's sale of the day", func() bool { return s.Ledger.Holds("PAX008") })
	if got := s.Ledger.Total(); got != 25000 {
		t.Errorf("the ledger has %d cents, want 25000: the 15000 of the fare that was sold before the day, and the 10000 of the sale of the day", got)
	}

	g := s.GDSes[0]
	theirs := priced(ticketed(preDay(9, "AGENT", 1, day, "ota", by["BA0102"]), s.accountingCode("BA"), 9), 15000)
	if err := g.Store.LoadPNRs(ctx, []*pnr.PNR{theirs}, "fill"); err != nil {
		t.Fatal(err)
	}
	before := s.Stats.BookingsTotal()
	res, err := g.GW.Ingest(ctx, "net", tells(t, "BA", g.Designator, theirs.Tickets[0].Number, pnr.CouponFlown, "CPN3"))
	if err != nil || res.Err != nil {
		t.Fatalf("BA's message to the distribution system: %v %v", err, res.Err)
	}
	held, _ := g.Store.GetPNR(ctx, "PAX009")
	if held.Tickets[0].Coupons[0].Status != pnr.CouponFlown {
		t.Fatalf("the distribution system has the coupon at %s, want F", held.Tickets[0].Coupons[0].Status)
	}
	booking := priced(preDay(10, "NEWONE", 1, day, "ota", by["BA0102"]), 10000)
	booking.Version = 1
	g.Bus.Publish(gateway.EvPNR, map[string]any{"record": booking})
	within(t, "the world did not count the distribution system's booking", func() bool { return s.Ledger.Holds("PAX010") })
	if got := s.Stats.BookingsTotal(); got != before+1 {
		t.Errorf("the world counts %d bookings more, want 1: the message of a coupon is no booking", got-before)
	}
}

// asPlaced checks each ticketed passenger of a departure against the
// carrier's book: the coupon for the flight has the status that the
// passenger's place in the departure means. It gives the passengers by
// their place.
//
// After the door a passenger who did not come, or did not come to the
// gate, has had the carrier's process for a no-show (host/noshow.go). The
// bookings of bookCancelledDay are in Y and in J, and both have a refund
// as the tariff files them: the coupon is refunded (R). The booking that a
// distribution system holds is left as it is, with an open coupon.
func asPlaced(t *testing.T, tn *host.Tenant, key dcs.Key, departed bool) map[dcs.Status]int {
	t.Helper()
	fl, err := tn.DCS.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	places := map[dcs.Status]int{}
	for _, p := range fl.Passengers {
		places[p.Status]++
		rec, err := tn.Store.GetPNR(context.Background(), p.Locator)
		if err != nil {
			t.Fatalf("%s: %v", p.Locator, err)
		}
		_, c, ok := gateway.CouponOf(rec, key, p.Ticket)
		want := gateway.CouponStatusFor(p.Status, departed)
		if departed && (p.Status == dcs.StatusNoShow || p.Status == dcs.StatusOffloaded) && rec.Origin.Channel != "typeb" {
			want = pnr.CouponRefunded
		}
		if !ok || c.Status != want {
			t.Errorf("%s/%s of %s is %s, and the coupon is %q (found %v), want %s", p.Surname, p.Given, p.Locator, p.Status, c.Status, ok, want)
		}
	}
	return places
}

// The counter's own waves check the coupons in, and the gate's waves and
// the door do the rest. Who comes for BA0100 is the world's draw for the
// date, so the test reads the places from departure control and holds the
// book to them: after each step each of the 13 passengers has the coupon
// that the place means. At least 1 party comes. After the door a passenger
// who did not come has the fare back, and the coupon is refunded.
func TestTheWavesOfTheAirportLeaveTheCouponsAsThePlacesAre(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day, f := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	key := dcs.Key{Flight: "BA0100", Date: strings.ToUpper(day.Format("02Jan")), Board: f.From}
	if err := ba.SendPNL(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	within(t, "the airport does not have the name list of BA0100", func() bool {
		fl, err := ba.DCS.Flight(key)
		return err == nil && fl.Complete && len(fl.Passengers) == 13
	})
	if places := asPlaced(t, ba, key, false); places[dcs.StatusListed] != 13 {
		t.Fatalf("before the counter opens the places are %v, want 13 listed", places)
	}
	for _, out := range []int{150, 120, 90, 60, 46} {
		if err := ba.CheckIn(ctx, f, day, out); err != nil {
			t.Fatal(err)
		}
	}
	places := asPlaced(t, ba, key, false)
	if places[dcs.StatusAccepted] == 0 || places[dcs.StatusAccepted]+places[dcs.StatusListed] != 13 {
		t.Fatalf("after the counter's waves the places are %v, want the 13 accepted or listed, and somebody accepted", places)
	}
	came := places[dcs.StatusAccepted]
	if err := ba.CloseCheckIn(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	for _, out := range []int{30, 20, 14} {
		if err := ba.Board(ctx, f, day, out); err != nil {
			t.Fatal(err)
		}
		asPlaced(t, ba, key, false)
	}
	if err := ba.Close(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	places = asPlaced(t, ba, key, true)
	if places[dcs.StatusBoarded] == 0 || places[dcs.StatusBoarded]+places[dcs.StatusOffloaded] != came || places[dcs.StatusNoShow] != 13-came {
		t.Errorf("after the door the places are %v, want the %d who came on board or taken off, and %d who did not come", places, came, 13-came)
	}
}

// A distribution system that ticketed a booking is told what became of
// its coupon. The system 1G books 1 passenger on BA0102 and issues the
// ticket on BA's stock. BA's book has the ticket as 1G advised it. BA's
// airport checks the passenger in: 1G's ticket has the coupon at A. The
// passenger boards and the door closes: BA's copy has the coupon at F,
// and so has 1G's ticket. A refund at the system then finds nothing to
// refund.
func TestADistributionSystemIsToldOfTheCouponOfItsTicket(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day, f := s.Tenants["BA"], s.BookingDate, by["BA0102"]
	g := s.GDSes[0]
	res, err := s.Book(ctx, f, "Y", 0, "AGENCY")
	if err != nil {
		t.Fatal(err)
	}
	locator := res.PNR.RecordLocator
	settleAll(t, s, []string{locator})
	if _, err := g.GW.IssueTickets(ctx, locator, gateway.IssueOptions{AirlineCode: s.accountingCode("BA"), IssuedBy: g.Designator}); err != nil {
		t.Fatal(err)
	}
	theirs := func() pnr.CouponStatus {
		rec, err := g.Store.GetPNR(ctx, locator)
		if err != nil || len(rec.Tickets) != 1 || len(rec.Tickets[0].Coupons) != 1 {
			t.Fatalf("the system's booking: %+v %v", rec, err)
		}
		return rec.Tickets[0].Coupons[0].Status
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	ours := func() (pnr.CouponStatus, string) {
		recs, _ := ba.Store.FindPNRsByFlight(ctx, "BA0102", wire, 100)
		for _, rec := range recs {
			for _, tk := range rec.Tickets {
				if len(tk.Coupons) == 1 {
					return tk.Coupons[0].Status, tk.AdvisedBy
				}
			}
		}
		return "", ""
	}
	within(t, "BA's book does not have the ticket that the system advised", func() bool {
		status, by := ours()
		return status == pnr.CouponOpen && by == g.Designator
	})
	if _, fl := atTheCounter(ctx, t, ba, f, day, 1); fl.Counts().Accepted != 1 {
		t.Fatalf("check-in accepted %d of 1", fl.Counts().Accepted)
	}
	within(t, "the system was not told that BA has the coupon", func() bool { return theirs() == pnr.CouponAirport })
	if err := ba.Board(ctx, f, day, 14); err != nil {
		t.Fatal(err)
	}
	if err := ba.Close(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	if status, _ := ours(); status != pnr.CouponFlown {
		t.Errorf("BA's copy has the coupon at %s after the door, want F", status)
	}
	within(t, "the system was not told that BA flew the coupon", func() bool { return theirs() == pnr.CouponFlown })
	if _, err := g.GW.Refund(ctx, locator, gateway.RefundOptions{By: "agent", Reason: "after the flight"}); !errors.Is(err, gateway.ErrNothingToRefund) {
		t.Errorf("a refund at the system after the flight: %v, want nothing to refund", err)
	}
}

// A world says when its carriers change the coupons. With no choice each
// carrier writes at each step. A world that names the door has each
// carrier write there, and a choice that is none of the 3 starts no world.
func TestAWorldSaysWhenItsCarriersChangeTheCoupons(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for choice, want := range map[string]string{"": host.CouponsAtEachStep, host.CouponsAtTheDoor: host.CouponsAtTheDoor} {
		s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Coupons: choice, Log: log})
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Tenants) == 0 {
			t.Fatal("the world has no carrier")
		}
		for code, tn := range s.Tenants {
			if got := tn.CouponsAt(); got != want {
				t.Errorf("with the choice %q %s changes the coupons at %q, want %q", choice, code, got, want)
			}
		}
		s.Stop()
	}
	// With no choice, books in a database are written at the door: each
	// write is a round trip. A choice stands.
	for _, c := range []struct{ choice, dsn, want string }{
		{"", "", ""}, {"", "postgres://books", host.CouponsAtTheDoor},
		{host.CouponsAtEachStep, "postgres://books", host.CouponsAtEachStep}, {host.CouponsNever, "", host.CouponsNever},
	} {
		if got := couponsFor(Options{Coupons: c.choice, TenantDSN: c.dsn}); got != c.want {
			t.Errorf("with the choice %q and the books at %q the carriers change the coupons at %q, want %q", c.choice, c.dsn, got, c.want)
		}
	}
	if s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Coupons: "sometimes", Log: log}); err == nil || !strings.Contains(err.Error(), `no such choice for the coupons "sometimes": each step, the door, never`) {
		if s != nil {
			s.Stop()
		}
		t.Errorf("a world with the choice \"sometimes\": %v, want no world and the 3 choices", err)
	}
}
