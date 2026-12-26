package host

// A passenger who does not come.
//
// A flight leaves, and a booked passenger did not check in or did not come
// to the gate. Until 25 December 2026 the booking stayed as it was: each
// coupon was open, and the passenger kept the seats of the later flights
// of the booking, which then left with those seats empty or took a
// passenger whom the airport's own draw had on the second flight.
//
// The carrier's reservation system now does what a carrier's tariff says,
// with jetway's process (gateway.NoShow): it cancels the later flights of
// the booking, gives the seats of its own flights back to sale, and tells
// a carrier that flies a later flight. The coupons that the passenger did
// not use are suspended (S), and the carrier keeps the fare. A fare that
// has a refund is paid back, and its coupons are refunded (R).
// docs/run-a-carrier.md has the pages that the rule was read on.
//
// These are the world's own.
//
//   - Who does not come is the counter's draw and the gate's draw, as
//     before (ground.go, arrival and Board). No new draw is made.
//   - A passenger who misses a connection off the carrier's own late
//     flight is no no-show: the carrier brought the passenger late.
//   - A passenger whose fare has a refund asks for it, each time.
//   - A fare has a refund when its brand says so, and else when its class
//     is filed so (internal/brand, internal/tariff).
//   - The process runs for a flight whose airport had the whole list and
//     whose counter opened. A world that starts after a flight's check-in
//     closes that flight with nobody on board, and those passengers are
//     not taken for no-shows.
//
// These are not done.
//
//   - A booking whose party came in part is not divided: its later
//     flights stand for the whole party.
//   - A booking that a distribution system holds, and the operating
//     carrier's copy of a codeshare booking, are left as they are. No
//     message of the gateway tells the system or the marketing carrier
//     that a carrier cancelled a segment.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The policies: what the carrier does with the later flights of a
// passenger who did not come.
const (
	// NoShowCancels cancels them. It is the default.
	NoShowCancels = "cancel the rest"
	// NoShowKeeps leaves them: the passenger keeps the seats.
	NoShowKeeps = "keep the rest"
)

// NoShowPolicies is the policies, the default first.
func NoShowPolicies() []string { return []string{NoShowCancels, NoShowKeeps} }

// NoShowMeaning says what the day's figures for the passengers who did not
// come mean, for a seat and for a model that reads them.
const NoShowMeaning = "A passenger who does not check in or does not come to the gate is a no-show when the flight leaves. policy is what the carrier then does with the later flights of that booking: cancel the rest (the default) or keep the rest. passengers is the passengers who did not come, and bookings their bookings. cancelled is the later flights that the carrier cancelled for them, seats the seats on the carrier's own flights that went back to sale, and told the messages to other carriers that fly a later flight. kept is the fares of the coupons that those passengers did not use and that the carrier keeps, in cents: the flight that left and the flights that were cancelled. refunded is the fares that the carrier paid back, in cents, because the fare has a refund: it is in the cost line refunds. elsewhere is the passengers who did not come and whose booking another system holds: the carrier changes nothing for them. A passenger who misses a connection off the carrier's own late flight is not counted here."

// NoShowCounts is what the carrier did today with the passengers who did
// not come.
type NoShowCounts struct {
	// Passengers is the passengers who did not come for a flight and whose
	// booking the carrier's own book holds, and Bookings their bookings.
	Passengers int `json:"passengers"`
	Bookings   int `json:"bookings"`
	// Cancelled is the later flights that the carrier cancelled for them.
	// Seats is the seats on the carrier's own flights that went back to
	// sale, and Told the messages to other carriers that fly a later
	// flight.
	Cancelled int `json:"cancelled"`
	Seats     int `json:"seats"`
	Told      int `json:"told"`
	// Kept is the fares of the coupons that the passengers did not use and
	// that the carrier keeps, in cents. Refunded is the fares that it paid
	// back, because the fare has a refund.
	Kept     int64 `json:"kept"`
	Refunded int64 `json:"refunded"`
	// Elsewhere is the passengers who did not come and whose booking a
	// distribution system or a marketing carrier holds.
	Elsewhere int `json:"elsewhere"`
}

// NoShowPolicy is what the carrier does with the later flights of a
// passenger who did not come.
func (t *Tenant) NoShowPolicy() string {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	if t.noShowPolicy == "" {
		return NoShowCancels
	}
	return t.noShowPolicy
}

// SetNoShowPolicy sets the policy, for the flights that are still to
// leave.
func (t *Tenant) SetNoShowPolicy(policy string) error {
	for _, p := range NoShowPolicies() {
		if p == policy {
			t.groundMu.Lock()
			t.noShowPolicy = policy
			t.groundMu.Unlock()
			return nil
		}
	}
	return fmt.Errorf("no such policy %q: %s", policy, strings.Join(NoShowPolicies(), ", "))
}

// NoShows is the day's count of the passengers who did not come.
func (t *Tenant) NoShows() NoShowCounts {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return t.noShowCount
}

// StaysAway is the counter's own draw for 1 flight: whether a party does
// not come for it. The draw is made from the date of the flight, so a test
// of the world reads it to choose its bookings, and does not assume it. It
// does not read the party's earlier flights.
func StaysAway(locator, surname, class string, f world.Flight, day time.Time) bool {
	return staysAway(hashOf(locator+"/"+surname+f.Carrier+f.Number+day.Format("0102")), class)
}

// fareRefunds says the fare of a booking's segment has a refund: the
// brand's rule where the segment has a brand of the carrier's ladder, and
// else the rule of the class as the tariff files it.
func (t *Tenant) fareRefunds(sg pnr.Segment) bool {
	terms := tariff.TermsOf(sg.Class)
	if t.brands != nil && sg.Brand != "" {
		if b, ok := t.brands(sg.Carrier).Find(sg.Brand); ok {
			terms = terms.Under(b)
		}
	}
	return terms.Refundable
}

// faresOn is the fares of n passengers of a record on the segments that
// are named, in cents. The record has the fare of each passenger on each
// air segment, in the order of the segments. A party's passengers pay 1
// fare in this world, and the n passengers are counted at the mean of the
// party.
func faresOn(rec *pnr.PNR, n int, refs map[int]bool) int64 {
	if rec.Pricing == nil || len(rec.Pricing.Passengers) == 0 {
		return 0
	}
	var sum int64
	idx := 0
	for _, sg := range rec.Segments {
		if sg.Type != pnr.SegmentAir {
			continue
		}
		if refs[sg.Ref] {
			for _, pp := range rec.Pricing.Passengers {
				if idx < len(pp.Segments) {
					sum += pp.Segments[idx]
				}
			}
		}
		idx++
	}
	return sum * int64(n) / int64(len(rec.Pricing.Passengers))
}

// noShows is the carrier's process for the passengers who did not come
// for a flight whose door has closed. gone is the passengers whom the door
// took off because they did not come to the gate.
//
// Each booking is read once and written once. The flights that lose a
// passenger tell their airports, if their name lists have gone.
func (t *Tenant) noShows(ctx context.Context, leg world.Flight, fl *dcs.Flight, gone []*dcs.Passenger) {
	atGate := map[int]bool{}
	for _, p := range gone {
		atGate[p.ID] = true
	}
	type absent struct {
		n    int
		docs []string
	}
	var order []string
	by := map[string]*absent{}
	for _, p := range fl.Passengers {
		away := atGate[p.ID]
		if p.Status == dcs.StatusNoShow {
			// A party that missed its connection is not here because the
			// carrier's own flight was late or did not fly.
			t.missedMu.Lock()
			_, late := t.missed[p.Party+leg.Carrier+leg.Number]
			t.missedMu.Unlock()
			away = !late
		}
		if !away {
			continue
		}
		a := by[p.Locator]
		if a == nil {
			a = &absent{}
			by[p.Locator] = a
			order = append(order, p.Locator)
		}
		a.n++
		// A passenger with no ticket number at the airport has an empty
		// one here: the gateway counts the passenger, and refuses the
		// number.
		a.docs = append(a.docs, p.Ticket)
	}
	if len(order) == 0 {
		return
	}
	policy := t.NoShowPolicy()
	var w ReaccomWorld
	if r := t.desk(); r != nil {
		w = r.world
	}
	wire := fl.Date
	var did NoShowCounts
	touched := map[string]world.Flight{}
	for _, locator := range order {
		a := by[locator]
		rec, err := t.Store.GetPNR(ctx, locator)
		if err != nil {
			continue
		}
		sg := segmentOn(rec, leg, wire)
		if sg == nil {
			continue
		}
		if !reaccomMoves(rec) || rec.Origin.Channel == "codeshare" {
			did.Elsewhere += a.n
			continue
		}
		refund := t.fareRefunds(*sg)
		// A carrier that flies a later flight of the booking is told over
		// its own link, which is made when the carrier has none.
		for _, later := range rec.Segments {
			if c := later.Carrier; c != "" && c != t.Carrier.Designator && t.Gateway.PeerForCarrier(c) == nil && w.Address != nil {
				if addr := w.Address(c); addr != "" {
					t.Gateway.AddPeer(&gateway.Peer{Name: c, Carrier: c, Format: store.FormatTypeB, TTYAddress: addr})
				}
			}
		}
		if w.Known != nil {
			// The world has counted the booking's fare, and must not take
			// the changed record for a new sale.
			w.Known(locator)
		}
		res, err := t.Gateway.NoShow(ctx, gateway.NoShowRequest{Locator: locator, Flight: fl.Key, Documents: a.docs},
			gateway.NoShowOptions{By: "host", Keep: policy == NoShowKeeps, Refund: refund, Departed: w.Departed})
		if err != nil {
			t.log.Debug("a passenger who did not come was not recorded", "locator", locator, "flight", fl.Flight, "err", err)
			continue
		}
		did.Passengers += a.n
		did.Bookings++
		unused := map[int]bool{sg.Ref: true}
		for _, c := range res.Cancelled {
			unused[c.Ref] = true
			did.Cancelled++
			if c.Carrier != t.Carrier.Designator {
				continue
			}
			did.Seats += c.Seats
			if g, ok := t.legOf(c.Carrier+c.FlightNum, c.Board); ok && c.WireDate == wire {
				touched[reaccomKey(g)] = g
			}
		}
		did.Told += len(res.Notified)
		if fares := faresOn(res.Record, a.n, unused); refund {
			did.Refunded += fares
		} else {
			did.Kept += fares
		}
	}
	t.groundMu.Lock()
	c := &t.noShowCount
	c.Passengers += did.Passengers
	c.Bookings += did.Bookings
	c.Cancelled += did.Cancelled
	c.Seats += did.Seats
	c.Told += did.Told
	c.Kept += did.Kept
	c.Refunded += did.Refunded
	c.Elsewhere += did.Elsewhere
	t.groundMu.Unlock()
	// The name list of a flight is of its date, and the date is the
	// departure's own: 26NOV.
	if day, err := time.Parse("02Jan", wire); err == nil {
		t.amendLists(ctx, touched, day)
	}
}
