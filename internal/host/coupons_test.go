package host

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/edifact"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/padis"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/world"
)

// couponTenant is BA with a book, a reservation system and no airport: a
// test gives it the passengers as departure control would. sent has each
// message that the reservation system sends, by the link.
func couponTenant(t *testing.T) (*Tenant, *sentMessages) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st := store.NewMem()
	gw := gateway.New(gateway.Identity{Designator: "BA", TTYAddress: "XAARMBA", Name: "BA"}, st, gateway.NewBus(10), log, []byte("secret"))
	gw.AddPeer(&gateway.Peer{Name: "net", Format: store.FormatTypeB, TTYAddress: "XCHDD1X"})
	sent := &sentMessages{by: map[string][][]byte{}}
	gw.Sender = gateway.SenderFunc(func(_ context.Context, peer string, raw []byte) error {
		sent.mu.Lock()
		defer sent.mu.Unlock()
		sent.by[peer] = append(sent.by[peer], append([]byte(nil), raw...))
		return nil
	})
	return &Tenant{Carrier: world.Carrier{Designator: "BA"}, Store: st, Gateway: gw, log: log}, sent
}

type sentMessages struct {
	mu sync.Mutex
	by map[string][][]byte
}

var couponDay = time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)

// booked is a booking on BA0100 from XAA to XBB and on BA0600 from XBB to
// XCC, both on 26 November. Each passenger has a BA ticket, numbered from
// first, with coupon 1 for BA0100 and coupon 2 for BA0600.
func booked(t *testing.T, tn *Tenant, locator string, first int, givens ...string) {
	t.Helper()
	rec := &pnr.PNR{RecordLocator: locator, Status: pnr.StatusTicketed, CreatedAt: couponDay, UpdatedAt: couponDay,
		Segments: []pnr.Segment{
			{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0100", Class: "Y", Depart: couponDay, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: "HK", Seats: len(givens)},
			{Ref: 2, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0600", Class: "Y", Depart: couponDay, WireDate: "26NOV", Board: "XBB", Off: "XCC", Status: "HK", Seats: len(givens)},
		}}
	for i, g := range givens {
		rec.Passengers = append(rec.Passengers, pnr.Passenger{Ref: i + 1, Surname: "SMITH", Given: g, Title: "MR"})
		rec.Tickets = append(rec.Tickets, pnr.Ticket{Number: ticketNo(first + i), PaxRef: i + 1, IssuedAt: couponDay, IssuedBy: "FILL",
			Coupons: []pnr.Coupon{{Number: 1, SegmentRef: 1, Status: pnr.CouponOpen}, {Number: 2, SegmentRef: 2, Status: pnr.CouponOpen}}})
	}
	if err := tn.Store.LoadPNRs(context.Background(), []*pnr.PNR{rec}, "fill"); err != nil {
		t.Fatal(err)
	}
}

func ticketNo(n int) pnr.TicketNumber {
	return pnr.TicketNumber{AirlineCode: "125", Serial: strings.Repeat("0", 9) + string(rune('0'+n))}
}

// at is a passenger as departure control has them: the booking, the
// ticket as the name list gave it for the first flight, and the place in
// the departure.
func at(locator string, ticket int, s dcs.Status) *dcs.Passenger {
	return &dcs.Passenger{Surname: "SMITH", Locator: locator, Ticket: ticketNo(ticket).String() + "C1", Status: s}
}

// statuses is the statuses of a booking's coupons, document by document,
// and the version of the record.
func statuses(t *testing.T, tn *Tenant, locator string) (string, int64) {
	t.Helper()
	rec, err := tn.Store.GetPNR(context.Background(), locator)
	if err != nil {
		t.Fatal(err)
	}
	var docs []string
	for _, tk := range rec.Tickets {
		s := ""
		for _, c := range tk.Coupons {
			s += string(c.Status)
		}
		docs = append(docs, s)
	}
	return strings.Join(docs, " "), rec.Version
}

var ba0100 = dcs.Key{Flight: "BA0100", Date: "26NOV", Board: "XAA"}

// The carrier's departure control changes the coupons of BA0100 at each
// step. 5 passengers are booked: ANN, BOB and CAT in the booking FAM001
// with the tickets 1, 2 and 3, DAN in SOLO01 with ticket 4, and EVE in
// NOSH01 with ticket 5. Each has a second coupon for a later flight,
// which no step touches.
//
//   - Check-in accepts ANN, BOB, CAT and DAN. FAM001 is "CO CO CO" and
//     SOLO01 "CO": 2 records read and written, 4 coupons.
//   - ANN and BOB are through the gate: "LO LO CO". 1 record, 2 coupons.
//   - The door closes with ANN and BOB on board. CAT did not come to the
//     gate and was offloaded. DAN gave up his seat for the carrier's
//     offer: he was denied boarding. EVE never came. FAM001 is "FO FO OO"
//     and SOLO01 "OO": 2 records, 4 coupons. NOSH01 is "OO" and is not
//     read: its version is as it was.
//
// In all: 3 steps, 5 records read, 5 written, 10 coupons changed.
func TestDepartureControlChangesTheCouponsAtEachStep(t *testing.T) {
	ctx := context.Background()
	tn, sent := couponTenant(t)
	booked(t, tn, "FAM001", 1, "ANN", "BOB", "CAT")
	booked(t, tn, "SOLO01", 4, "DAN")
	booked(t, tn, "NOSH01", 5, "EVE")
	_, v0 := statuses(t, tn, "NOSH01")
	want := func(step string, fam, solo string, counts CouponCounts) {
		t.Helper()
		if got, _ := statuses(t, tn, "FAM001"); got != fam {
			t.Errorf("after %s FAM001 has %q, want %q", step, got, fam)
		}
		if got, _ := statuses(t, tn, "SOLO01"); got != solo {
			t.Errorf("after %s SOLO01 has %q, want %q", step, got, solo)
		}
		if got := tn.Coupons(); got != counts {
			t.Errorf("after %s the counts are %+v, want %+v", step, got, counts)
		}
	}
	tn.couponsAt(ctx, ba0100, false, at("FAM001", 1, dcs.StatusAccepted), at("FAM001", 2, dcs.StatusAccepted), at("FAM001", 3, dcs.StatusAccepted), at("SOLO01", 4, dcs.StatusAccepted))
	want("check-in", "CO CO CO", "CO", CouponCounts{Steps: 1, Records: 2, Written: 2, Changed: 4})
	tn.couponsAt(ctx, ba0100, false, at("FAM001", 1, dcs.StatusBoarded), at("FAM001", 2, dcs.StatusBoarded))
	want("the gate", "LO LO CO", "CO", CouponCounts{Steps: 2, Records: 3, Written: 3, Changed: 6})
	// A step with nobody is no step.
	tn.couponsAt(ctx, ba0100, false)
	want("a wave of the gate with nobody", "LO LO CO", "CO", CouponCounts{Steps: 2, Records: 3, Written: 3, Changed: 6})
	// A go-show has no ticket at the airport, and a booking that the
	// book does not have is gone: the 2 are counted, and no coupon
	// changes.
	other, _ := couponTenant(t)
	other.couponsAt(ctx, ba0100, false, &dcs.Passenger{Surname: "GOSHOW", Status: dcs.StatusBoarded}, at("LOST01", 9, dcs.StatusBoarded))
	if got := other.Coupons(); got != (CouponCounts{Steps: 1, Unticketed: 1, Gone: 1}) {
		t.Errorf("a go-show and a lost booking: %+v, want 1 step, 1 unticketed and 1 gone", got)
	}
	other.NewDay()
	if got := other.Coupons(); got != (CouponCounts{}) {
		t.Errorf("the counts of a new day are %+v, want none", got)
	}
	closed := &dcs.Flight{Key: ba0100, State: dcs.StateClosed, Passengers: []*dcs.Passenger{
		at("FAM001", 1, dcs.StatusBoarded), at("FAM001", 2, dcs.StatusBoarded), at("FAM001", 3, dcs.StatusOffloaded),
		at("SOLO01", 4, dcs.StatusDenied), at("NOSH01", 5, dcs.StatusNoShow),
	}}
	tn.doorCoupons(ctx, closed)
	want("the door", "FO FO OO", "OO", CouponCounts{Steps: 3, Records: 5, Written: 5, Changed: 10})
	if got, v := statuses(t, tn, "NOSH01"); got != "OO" || v != v0 {
		t.Errorf("the booking of the passenger who never came has %q at version %d, want OO at version %d: it is not read", got, v, v0)
	}
	// A late word that ANN was taken off is refused: her coupon is flown.
	// The refusal is counted, and the booking is read and not written.
	tn.couponsAt(ctx, ba0100, false, at("FAM001", 1, dcs.StatusOffloaded))
	want("a late word after the door", "FO FO OO", "OO", CouponCounts{Steps: 4, Records: 6, Written: 5, Changed: 10, Refused: 1})
	// The tickets are BA's own, and nobody is told.
	if len(sent.by) != 0 {
		t.Errorf("messages went to %d links for BA's own tickets, want none", len(sent.by))
	}
	// The day's counts end with the day.
	tn.NewDay()
	if got := tn.Coupons(); got != (CouponCounts{}) {
		t.Errorf("the counts of a new day are %+v, want none", got)
	}
}

// A carrier that writes at the door only changes nothing before it. At
// the door each passenger on board goes from open to flown, with 1 write
// for each booking, and the record of a passenger who is not on board is
// not read: "FO FO OO" for FAM001, and SOLO01 as it was. 1 step, 1 record
// read and written, 2 coupons.
//
// A carrier that never changes a coupon leaves each as it was.
func TestACarrierThatWritesAtTheDoorOnly(t *testing.T) {
	ctx := context.Background()
	closed := &dcs.Flight{Key: ba0100, State: dcs.StateClosed, Passengers: []*dcs.Passenger{
		at("FAM001", 1, dcs.StatusBoarded), at("FAM001", 2, dcs.StatusBoarded), at("FAM001", 3, dcs.StatusOffloaded),
		at("SOLO01", 4, dcs.StatusOffloaded),
	}}
	for mode, c := range map[string]struct {
		fam    string
		counts CouponCounts
	}{
		CouponsAtTheDoor: {"FO FO OO", CouponCounts{Steps: 1, Records: 1, Written: 1, Changed: 2}},
		CouponsNever:     {"OO OO OO", CouponCounts{}},
	} {
		tn, _ := couponTenant(t)
		tn.SetCoupons(mode)
		booked(t, tn, "FAM001", 1, "ANN", "BOB", "CAT")
		booked(t, tn, "SOLO01", 4, "DAN")
		_, v0 := statuses(t, tn, "SOLO01")
		tn.couponsAt(ctx, ba0100, false, at("FAM001", 1, dcs.StatusAccepted), at("SOLO01", 4, dcs.StatusAccepted))
		if got, _ := statuses(t, tn, "FAM001"); got != "OO OO OO" || tn.Coupons() != (CouponCounts{}) {
			t.Errorf("%s: check-in left %q with the counts %+v, want each coupon open and no count", mode, got, tn.Coupons())
		}
		tn.doorCoupons(ctx, closed)
		if got, _ := statuses(t, tn, "FAM001"); got != c.fam {
			t.Errorf("%s: after the door FAM001 has %q, want %q", mode, got, c.fam)
		}
		if got, v := statuses(t, tn, "SOLO01"); got != "OO" || v != v0 {
			t.Errorf("%s: SOLO01 has %q at version %d, want OO at version %d", mode, got, v, v0)
		}
		if got := tn.Coupons(); got != c.counts {
			t.Errorf("%s: the counts are %+v, want %+v", mode, got, c.counts)
		}
	}
}

// A ticket that another carrier issued. LH sold the 2 passengers of
// THEIRS a trip on BA0100, on LH's own documents, and advised BA of them.
// BA's departure control checks both in, and flies 1: the other does not
// come to the gate.
//
// LH is told down the network's link, with a ticket control request in
// EDIFACT for each document: A for each at check-in, then F for the
// passenger who flew and O for the one who did not. 4 messages, each
// addressed to LH from BA.
func TestTheCarrierThatIssuedATicketIsTold(t *testing.T) {
	ctx := context.Background()
	tn, sent := couponTenant(t)
	booked(t, tn, "THEIRS", 1, "ANN", "BOB")
	rec, _ := tn.Store.GetPNR(ctx, "THEIRS")
	for i := range rec.Tickets {
		rec.Tickets[i].Number.AirlineCode, rec.Tickets[i].AdvisedBy = "220", "LH"
	}
	if err := tn.Store.UpdatePNR(ctx, rec, rec.Version, nil); err != nil {
		t.Fatal(err)
	}
	lh := func(n int, s dcs.Status) *dcs.Passenger {
		p := at("THEIRS", n, s)
		p.Ticket = "220" + p.Ticket[3:]
		return p
	}
	tn.couponsAt(ctx, ba0100, false, lh(1, dcs.StatusAccepted), lh(2, dcs.StatusAccepted))
	tn.couponsAt(ctx, ba0100, false, lh(1, dcs.StatusBoarded))
	tn.doorCoupons(ctx, &dcs.Flight{Key: ba0100, State: dcs.StateClosed, Passengers: []*dcs.Passenger{lh(1, dcs.StatusBoarded), lh(2, dcs.StatusOffloaded)}})
	if got, _ := statuses(t, tn, "THEIRS"); got != "FO OO" {
		t.Errorf("BA's copy has %q, want FO OO", got)
	}
	if got := tn.Coupons(); got != (CouponCounts{Steps: 3, Records: 3, Written: 3, Changed: 5, Told: 4}) {
		t.Errorf("the counts are %+v, want 3 steps, 3 writes, 5 coupons and 4 messages", got)
	}
	var told []string
	for _, raw := range sent.by["net"] {
		ic, err := edifact.Parse(raw, edifact.ParseOptions{})
		if err != nil {
			t.Fatalf("a message on the network's link is not EDIFACT: %v", err)
		}
		tc, err := padis.ParseTicketControl(ic.Messages[0])
		if err != nil {
			t.Fatal(err)
		}
		told = append(told, tc.Number.String()+" "+string(tc.Coupons[0].Status)+" from "+ic.Sender().ID+" to "+ic.Recipient().ID)
	}
	want := "220-0000000001 A from BA to LH, 220-0000000002 A from BA to LH, 220-0000000001 F from BA to LH, 220-0000000002 O from BA to LH"
	if got := strings.Join(told, ", "); got != want || len(sent.by) != 1 {
		t.Errorf("LH was told\n%s\nwant\n%s", got, want)
	}
}

// The name list gives each passenger the document that the passenger
// flies the leg on, with the coupon of the leg. FAM001 has ANN and BOB on
// BA0100 and BA0600.
//
//   - For BA0100 each has coupon 1 of their ticket, and for BA0600 coupon
//     2.
//   - ANN's ticket is reissued: the old document has 2 exchanged coupons,
//     and 125-0000000007 has coupon 1 for BA0600 alone. The list for
//     BA0600 has the new number for ANN, and not the old one. The list
//     for BA0100 has no coupon of ANN's that can be used, and gives each
//     of her documents as coupon 1, as the list did before.
//   - An EMD is not a document that a passenger flies on. ANN has one for
//     a bag on BA0600, and it is on neither list.
//   - A ticket that another carrier advised has the type of a ticket, and
//     is on the list. The request that advised it is not on the list a
//     second time with no number.
func TestTheNameListHasTheCouponOfTheLeg(t *testing.T) {
	ctx := context.Background()
	tn, _ := couponTenant(t)
	booked(t, tn, "FAM001", 1, "ANN", "BOB")
	list := func(number string) string {
		t.Helper()
		f := world.Flight{Carrier: "BA", Number: number, From: map[string]string{"0100": "XAA", "0600": "XBB"}[number]}
		items, _, err := tn.nameItems(ctx, f, couponDay)
		if err != nil || len(items) != 1 {
			t.Fatalf("the list of BA%s has %d items (%v), want 1", number, len(items), err)
		}
		var tkne []string
		for _, el := range items["FAM001/SMITH"].name.Elements {
			if strings.HasPrefix(el, ".R/TKNE") {
				tkne = append(tkne, strings.TrimPrefix(el, ".R/TKNE HK1 "))
			}
		}
		return strings.Join(tkne, " | ")
	}
	if got, want := list("0100"), "125-0000000001C1 SMITH/ANNMR | 125-0000000002C1 SMITH/BOBMR"; got != want {
		t.Errorf("the list of BA0100 has the tickets %q, want %q", got, want)
	}
	if got, want := list("0600"), "125-0000000001C2 SMITH/ANNMR | 125-0000000002C2 SMITH/BOBMR"; got != want {
		t.Errorf("the list of BA0600 has the tickets %q, want %q", got, want)
	}
	rec, _ := tn.Store.GetPNR(ctx, "FAM001")
	old := rec.Tickets[0].Number
	rec.Tickets[0].Coupons[0].Status, rec.Tickets[0].Coupons[1].Status = pnr.CouponExchanged, pnr.CouponExchanged
	rec.Tickets = append(rec.Tickets,
		pnr.Ticket{Number: ticketNo(7), PaxRef: 1, ExchangedFrom: &old, Coupons: []pnr.Coupon{{Number: 1, SegmentRef: 2, Status: pnr.CouponOpen}}},
		pnr.Ticket{Number: ticketNo(8), Type: pnr.DocEMDA, PaxRef: 1, Coupons: []pnr.Coupon{{Number: 1, SegmentRef: 2, Status: pnr.CouponOpen}}})
	if err := tn.Store.UpdatePNR(ctx, rec, rec.Version, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := list("0600"), "125-0000000002C2 SMITH/BOBMR | 125-0000000007C1 SMITH/ANNMR"; got != want {
		t.Errorf("after the reissue the list of BA0600 has the tickets %q, want %q", got, want)
	}
	if got, want := list("0100"), "125-0000000002C1 SMITH/BOBMR | 125-0000000001C1 SMITH/ANNMR | 125-0000000007C1 SMITH/ANNMR"; got != want {
		t.Errorf("after the reissue the list of BA0100 has the tickets %q, want %q", got, want)
	}
	rec, _ = tn.Store.GetPNR(ctx, "FAM001")
	rec.Tickets[1].Type, rec.Tickets[1].AdvisedBy = pnr.DocTicket, "LH"
	rec.SSRs = append(rec.SSRs, pnr.SSR{Code: "TKNE", Carrier: "BA", Status: "HK", Count: 1, SegmentRef: 2, Text: "/1250000000002C2"})
	if err := tn.Store.UpdatePNR(ctx, rec, rec.Version, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := list("0600"), "125-0000000002C2 SMITH/BOBMR | 125-0000000007C1 SMITH/ANNMR"; got != want {
		t.Errorf("with a ticket that another carrier advised the list of BA0600 has the tickets %q, want %q", got, want)
	}
}

// countingStore counts the bookings that are read by their locator.
type countingStore struct {
	store.Store
	reads int
}

func (s *countingStore) GetPNR(ctx context.Context, locator string) (*pnr.PNR, error) {
	s.reads++
	return s.Store.GetPNR(ctx, locator)
}

// The manifest of a flight has the status of each passenger's coupon for
// it, from the carrier's record. ANN of FAM001 is on board and BOB is
// checked in: their coupons are L and C. DAN of SOLO01 has not come: O.
// A go-show has no ticket and no coupon, and neither has a passenger
// whose booking the book does not have. The 2 bookings and the lost one
// are read once each: 3 reads for 5 lines.
func TestTheManifestHasTheCouponOfEachPassenger(t *testing.T) {
	ctx := context.Background()
	tn, _ := couponTenant(t)
	booked(t, tn, "FAM001", 1, "ANN", "BOB")
	booked(t, tn, "SOLO01", 4, "DAN")
	tn.couponsAt(ctx, ba0100, false, at("FAM001", 1, dcs.StatusBoarded), at("FAM001", 2, dcs.StatusAccepted))
	counting := &countingStore{Store: tn.Store}
	tn.Store = counting
	rows := []PassengerRow{
		{Name: "SMITH/ANNMR", Locator: "FAM001", Ticket: "125-0000000001C1"},
		{Name: "SMITH/BOBMR", Locator: "FAM001", Ticket: "125-0000000002C1"},
		{Name: "SMITH/DANMR", Locator: "SOLO01", Ticket: "125-0000000004C1"},
		{Name: "GOSHOW/PAX01MR"},
		{Name: "LOST/ONEMR", Locator: "GONE01", Ticket: "125-0000000009C1"},
	}
	tn.rowCoupons(ba0100, rows)
	got := ""
	for _, r := range rows {
		got += r.Coupon + ","
	}
	if got != "L,C,O,,," {
		t.Errorf("the coupons of the 5 lines are %q, want L,C,O and 2 with none", got)
	}
	if counting.reads != 3 {
		t.Errorf("the 5 lines read the book %d times, want 3: each booking once", counting.reads)
	}
}

// A seat reads the tickets of a booking as the flights of their coupons
// with the status of each. FAM001 has ANN and BOB on BA0100 and BA0600.
// ANN flew BA0100, and BA0600 was replaced: her old ticket has a flown
// and an exchanged coupon, and a new ticket has 1 open coupon for the
// flight that the record's segment 2 is. BOB's ticket is as it was sold.
// An EMD is not a ticket of the list.
//
// The tickets of a party of 3 that are alike are given once, with the
// count.
func TestASeatReadsTheTicketsOfABooking(t *testing.T) {
	ctx := context.Background()
	tn, _ := couponTenant(t)
	booked(t, tn, "FAM001", 1, "ANN", "BOB")
	rec, _ := tn.Store.GetPNR(ctx, "FAM001")
	old := rec.Tickets[0].Number
	rec.Tickets[0].Coupons[0].Status, rec.Tickets[0].Coupons[1].Status = pnr.CouponFlown, pnr.CouponExchanged
	rec.Tickets = append(rec.Tickets,
		pnr.Ticket{Number: ticketNo(7), PaxRef: 1, ExchangedFrom: &old, Coupons: []pnr.Coupon{{Number: 1, SegmentRef: 2, Status: pnr.CouponOpen}}},
		pnr.Ticket{Number: ticketNo(8), Type: pnr.DocEMDA, PaxRef: 2, Coupons: []pnr.Coupon{{Number: 1, SegmentRef: 2, Status: pnr.CouponOpen}}},
		pnr.Ticket{Number: ticketNo(9), PaxRef: 2, Coupons: []pnr.Coupon{{Number: 1, SegmentRef: 5, Status: pnr.CouponOpen}}})
	if got, want := documentsOf(rec), "BA0100 F+BA0600 E, BA0100 O+BA0600 O, new BA0600 O, ? O"; got != want {
		t.Errorf("the tickets of FAM001 read %q, want %q", got, want)
	}
	booked(t, tn, "TRIO01", 4, "CAT", "DAN", "EVE")
	trio, _ := tn.Store.GetPNR(ctx, "TRIO01")
	if got, want := documentsOf(trio), "3 x BA0100 O+BA0600 O"; got != want {
		t.Errorf("the tickets of a party of 3 read %q, want %q", got, want)
	}
}
