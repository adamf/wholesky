package sim

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/interline"
	"github.com/adamf/wholesky/internal/world"
)

// lhShared is LH0960, which LH flies from XAA to XBB at 14:00 and BA sells
// under its own number as BA5200.
var lhShared = world.Flight{Carrier: "LH", Number: "0960", From: "XAA", To: "XBB", DepMin: 840, ArrMin: 940, BlockMin: 100, Seats: 10, KM: 500,
	Marketing: "BA", MarketingNumber: "5200"}

// A codeshare booking that a distribution system sells on the day is
// billed when it is flown. The system 1G sells 1 passenger a seat on
// BA5200, which LH flies as LH0960, and issues the ticket on BA's stock.
//
// BA holds the booking that the passenger made, and asks LH for the seat
// on LH0960: LH has a record of its own. 1G advises BA of the ticket, and
// BA passes it on to LH: LH's record has the ticket, as BA advised it,
// with 1 open coupon. Until 25 December 2026 LH's record had no ticket.
//
// LH's airport has the ticket number on its list. LH checks the passenger
// in, the passenger boards and the door closes: LH's copy of the coupon is
// flown (F). LH tells BA, and BA tells 1G: each has the coupon at F.
//
// LH then bills BA the coupon: the fare that the system priced, less the
// codeshare service charge of 7 per cent. Until 25 December 2026 LH
// changed no coupon, and the billing had no invoice between the 2.
func TestACodeshareSaleOfTheDayIsBilledWhenItIsFlown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "", lhShared)
	ba, lh, day, f := s.Tenants["BA"], s.Tenants["LH"], s.BookingDate, by["LH0960"]
	g := s.GDSes[0]
	wire := strings.ToUpper(day.Format("02Jan"))
	res, err := s.GDS.Book(ctx, &gateway.BookingRequest{
		Passengers: []gateway.BookingPassenger{{Surname: "SHARE", Given: "SIM", Title: "MR"}},
		Segments:   []gateway.BookingSegment{{Carrier: "BA", FlightNum: "5200", Class: "Y", Date: wire, Board: "XAA", Off: "XBB", Seats: 1}},
		Agent:      "wholesky", Channel: "sim",
	})
	if err != nil {
		t.Fatal(err)
	}
	locator := res.PNR.RecordLocator
	settleAll(t, s, []string{locator})
	theirs := func() *pnr.PNR {
		recs, _ := lh.Store.FindPNRsByFlight(ctx, "LH0960", wire, 100)
		if len(recs) != 1 {
			return nil
		}
		return recs[0]
	}
	within(t, "LH does not hold the seat that BA asked for", func() bool {
		rec := theirs()
		return rec != nil && len(rec.Segments) == 1 && rec.Segments[0].Status == "HK"
	})
	issued, err := g.GW.IssueTickets(ctx, locator, gateway.IssueOptions{AirlineCode: s.accountingCode("BA"), IssuedBy: g.Designator})
	if err != nil || len(issued.Tickets) != 1 {
		t.Fatalf("the system's ticket: %+v %v", issued, err)
	}
	number := issued.Tickets[0].Number
	if issued.Pricing == nil || len(issued.Pricing.Passengers) != 1 || len(issued.Pricing.Passengers[0].Segments) != 1 {
		t.Fatalf("the system's booking has the price %+v, want 1 fare for 1 flight", issued.Pricing)
	}
	fare := issued.Pricing.Passengers[0].Segments[0]
	if fare <= 0 {
		t.Fatalf("the fare is %d cents", fare)
	}
	status := func(rec *pnr.PNR, advisedBy string) pnr.CouponStatus {
		if rec == nil {
			return ""
		}
		for _, tk := range rec.Tickets {
			if tk.Number == number && tk.AdvisedBy == advisedBy && len(tk.Coupons) == 1 {
				return tk.Coupons[0].Status
			}
		}
		return ""
	}
	bas := func() *pnr.PNR {
		recs, _ := ba.Store.FindPNRsByFlight(ctx, "BA5200", wire, 100)
		if len(recs) != 1 {
			return nil
		}
		return recs[0]
	}
	within(t, "BA's record does not have the ticket that the system advised", func() bool { return status(bas(), g.Designator) == pnr.CouponOpen })
	within(t, "LH's record does not have the ticket that BA passed on", func() bool { return status(theirs(), "BA") == pnr.CouponOpen })
	s.Bill(ctx)
	if inv := s.Billing().ByPair[interline.PairKey("LH", "BA")]; inv != nil {
		t.Errorf("before LH has flown the passenger it bills BA %+v, want nothing", inv)
	}

	all := func(*dcs.Passenger) bool { return true }
	key := flyWith(ctx, t, lh, f, day, 1, all, all)
	if fl, _ := lh.DCS.Flight(key); fl.Counts().Boarded != 1 {
		t.Fatalf("LH0960 left with %d on board, want 1", fl.Counts().Boarded)
	}
	if got := status(theirs(), "BA"); got != pnr.CouponFlown {
		t.Errorf("LH's copy has the coupon at %q after the door, want F", got)
	}
	within(t, "BA was not told that LH flew the coupon", func() bool { return status(bas(), g.Designator) == pnr.CouponFlown })
	within(t, "the system was not told that LH flew the coupon", func() bool {
		rec, err := g.Store.GetPNR(ctx, locator)
		return err == nil && status(rec, "") == pnr.CouponFlown
	})
	// LH told BA at check-in and at the door, and changed 2 coupons.
	if got := lh.Coupons(); got.Told != 2 || got.Changed != 2 || got.Unticketed != 0 {
		t.Errorf("LH's counts are %+v, want 2 messages for 2 changes and no passenger without a ticket", got)
	}

	s.Bill(ctx)
	charge := (fare*7 + 50) / 100
	inv := s.Billing().ByPair[interline.PairKey("LH", "BA")]
	if inv == nil || inv.Coupons != 1 || inv.Prorate != fare || inv.ServiceCharge != charge || inv.Net != fare-charge {
		t.Fatalf("LH bills BA %+v\nwant 1 coupon of %d cents, a service charge of %d and %d net", inv, fare, charge, fare-charge)
	}
	if ln := inv.Lines[0]; ln.Document != number.Compact() || ln.Flight != "LH0960" || ln.Sold != "BA5200" {
		t.Errorf("the line of the invoice is %+v, want the system's document, flown as LH0960 and sold as BA5200", ln)
	}
}
