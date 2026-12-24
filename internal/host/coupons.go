package host

// The coupons at the airport.
//
// A ticket has 1 coupon for each flight, and the coupon has a status. It
// is open (O) from the sale. Until 24 December 2026 nothing in the world
// changed it after that: the coupon of a leg that had flown was open, and
// a refund or an exchange took it. The carrier's departure control now
// changes the coupons of the passengers of each flight, through jetway's
// gateway (gateway.ChangeCoupons):
//
//   - Check-in accepts a passenger: checked in (C).
//   - The passenger is through the gate: lifted (L).
//   - The door closes and the flight leaves: flown (F) for each passenger
//     on board.
//   - A passenger who does not come keeps an open coupon. A passenger who
//     was accepted and does not fly has an open coupon again. An agent
//     who takes a passenger off, and a flight that is cancelled after
//     check-in, give the coupon back at once. The door gives back the
//     coupon of a passenger who did not come to the gate, of one who gave
//     up the seat, and of one whom a smaller aircraft has no seat for:
//     between that step and the door the coupon reads checked in.
//   - A passenger who waits for a seat and has it when check-in closes is
//     not marked checked in. The coupon goes from open to lifted at the
//     gate.
//
// The statuses and the rule for which may follow which are jetway's. The
// steps and their times are the world's ground timetable.
//
// A ticket that another carrier or a distribution system issued is on the
// carrier's record as that party advised it. The gateway tells the party
// what became of the coupon: A (airport control) at check-in, and F or O
// at the door. The interline billing reads the coupon of the document that
// it bills (internal/interline), so 1 status says that a coupon was flown.

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"
)

// CouponMeaning says what the statuses of a coupon mean, for a seat and
// for a model that reads one. The letters are the industry's.
const CouponMeaning = "The status of a coupon: O open, from the sale and again when a passenger who was checked in does not fly. C checked in. L lifted: the passenger is through the gate. F flown: the flight left with the passenger, and no refund or exchange takes the coupon. A airport control: another carrier flies this coupon of our ticket and has the passenger at its airport. E exchanged: the ticket was reissued, and a ticket marked new has the coupon now. R refunded."

// When the carrier's departure control changes the coupons.
const (
	// CouponsAtEachStep changes them at check-in, at the gate and at the
	// door. It is the default.
	CouponsAtEachStep = "each step"
	// CouponsAtTheDoor writes each record once, when the door closes: the
	// coupon of a passenger on board goes from open to flown. The record
	// does not show that a passenger is checked in or on board, and a
	// refund or an exchange in those minutes takes the coupon.
	CouponsAtTheDoor = "the door"
	// CouponsNever leaves each coupon open, as before 24 December 2026.
	CouponsNever = "never"
)

// CouponCounts is what the carrier's departure control did to the coupons
// of the day, as jetway's gateway counted it.
type CouponCounts struct {
	// Steps is the steps of the ground timetable that changed a coupon or
	// tried to. Records is the records that were read for them, and
	// Written those of them that were written. Changed is the coupons
	// that have a new status.
	Steps   int64 `json:"steps"`
	Records int64 `json:"records"`
	Written int64 `json:"written"`
	Changed int64 `json:"changed"`
	// Told is the messages to the carriers and systems that issued a
	// document. Refused is the changes that the rule refused.
	Told    int64 `json:"told"`
	Refused int64 `json:"refused"`
	// Unticketed is the passengers of those steps for whom the airport
	// has no booking or no ticket number: their coupons, if they have
	// any, are not changed. Gone is the bookings that the book no longer
	// has.
	Unticketed int64 `json:"unticketed"`
	Gone       int64 `json:"gone"`
}

type couponCounters struct {
	steps, records, written, changed, told, refused, unticketed, gone atomic.Int64
}

// CouponModes is the choices for when the carrier's departure control
// changes the coupons, the default first.
func CouponModes() []string { return []string{CouponsAtEachStep, CouponsAtTheDoor, CouponsNever} }

// SetCoupons sets when the carrier's departure control changes the
// coupons: CouponsAtEachStep, CouponsAtTheDoor or CouponsNever.
func (t *Tenant) SetCoupons(mode string) {
	t.groundMu.Lock()
	t.couponMode = mode
	t.groundMu.Unlock()
}

// CouponsAt is when the carrier's departure control changes the coupons.
func (t *Tenant) CouponsAt() string {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	if t.couponMode == "" {
		return CouponsAtEachStep
	}
	return t.couponMode
}

// Coupons is the day's count of the coupons that departure control
// changed.
func (t *Tenant) Coupons() CouponCounts {
	c := &t.couponCount
	return CouponCounts{Steps: c.steps.Load(), Records: c.records.Load(), Written: c.written.Load(),
		Changed: c.changed.Load(), Told: c.told.Load(), Refused: c.refused.Load(),
		Unticketed: c.unticketed.Load(), Gone: c.gone.Load()}
}

// couponsAt gives the coupons of passengers of 1 departure the statuses
// that their places in it mean. door says the step is the closed door: the
// flight has left, and a passenger on board has flown. A step before the
// door changes nothing when the carrier writes at the door only.
func (t *Tenant) couponsAt(ctx context.Context, key dcs.Key, door bool, pax ...*dcs.Passenger) {
	t.groundMu.Lock()
	mode := t.couponMode
	t.groundMu.Unlock()
	if mode == CouponsNever || (!door && mode == CouponsAtTheDoor) || len(pax) == 0 {
		return
	}
	sum, err := t.Gateway.AirportCoupons(ctx, key, door, pax, gateway.CouponOptions{By: "dcs", Peer: issuerLink})
	if err != nil {
		t.log.Debug("the coupons of a departure were not all changed", "flight", key.Flight, "board", key.Board, "err", err)
	}
	c := &t.couponCount
	c.steps.Add(1)
	c.records.Add(int64(sum.Records))
	c.written.Add(int64(sum.Written))
	c.changed.Add(int64(sum.Changed))
	c.told.Add(int64(sum.Told))
	c.refused.Add(int64(sum.Refused))
	c.unticketed.Add(int64(sum.Unticketed))
	c.gone.Add(int64(sum.Gone))
}

// issuerLink is the link to the carrier or the system that issued a
// document: the network, with the party as the addressee. Ticket control
// is an EDIFACT message whatever the party's own dialect is, as the
// through check-in is.
func issuerLink(party string) *gateway.Peer {
	return &gateway.Peer{Name: "net", Carrier: party, Format: store.FormatEDIFACT}
}

// doorCoupons is the coupons of a flight whose door has closed. Each
// passenger on board has flown. A passenger who was accepted and is not on
// board has an open coupon again: one whom departure control took off, and
// one who was denied boarding. A passenger who never came has an open
// coupon still, and the record is not read for it. A carrier that writes
// at the door only has changed no coupon before, and reads the records of
// the passengers on board alone.
func (t *Tenant) doorCoupons(ctx context.Context, fl *dcs.Flight) {
	t.groundMu.Lock()
	each := t.couponMode != CouponsAtTheDoor
	t.groundMu.Unlock()
	var pax []*dcs.Passenger
	for _, p := range fl.Passengers {
		switch p.Status {
		case dcs.StatusBoarded:
			pax = append(pax, p)
		case dcs.StatusOffloaded, dcs.StatusDenied:
			if each {
				pax = append(pax, p)
			}
		}
	}
	t.couponsAt(ctx, fl.Key, true, pax...)
}

// rowCoupons gives each line of a manifest the status of the passenger's
// coupon for the flight, from the carrier's record of the booking. Each
// booking is read once.
func (t *Tenant) rowCoupons(key dcs.Key, rows []PassengerRow) {
	recs := map[string]*pnr.PNR{}
	for i := range rows {
		r := &rows[i]
		if r.Ticket == "" {
			continue
		}
		rec, read := recs[r.Locator]
		if !read {
			rec, _ = t.Store.GetPNR(context.Background(), r.Locator)
			recs[r.Locator] = rec
		}
		if rec == nil {
			continue
		}
		if _, c, ok := gateway.CouponOf(rec, key, r.Ticket); ok {
			r.Coupon = string(c.Status)
		}
	}
}

// documentsOf is the tickets of a booking as a seat reads them. Each
// ticket is the flights of its coupons with the status of each, and a
// ticket that was issued in exchange for another begins with "new". The
// tickets of a party are alike, and each kind is given once with its
// count, in the order of the record: "5 x BA0100 E, 5 x new LH0902 O".
func documentsOf(rec *pnr.PNR) string {
	var order []string
	count := map[string]int{}
	for _, tk := range rec.Tickets {
		if tk.Type != "" && tk.Type != pnr.DocTicket {
			continue
		}
		var coupons []string
		for _, c := range tk.Coupons {
			flight := "?"
			if sg := rec.SegmentByRef(c.SegmentRef); sg != nil {
				flight = sg.Carrier + sg.FlightNum
			}
			coupons = append(coupons, flight+" "+string(c.Status))
		}
		doc := strings.Join(coupons, "+")
		if tk.ExchangedFrom != nil {
			doc = "new " + doc
		}
		if count[doc] == 0 {
			order = append(order, doc)
		}
		count[doc]++
	}
	for i, doc := range order {
		if n := count[doc]; n > 1 {
			order[i] = fmt.Sprintf("%d x %s", n, doc)
		}
	}
	return strings.Join(order, ", ")
}
