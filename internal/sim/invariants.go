package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// Oversold is a cabin holding more confirmed seats than it may: more
// than its seats, and more than the bookings its carrier authorised when
// the carrier overbooks it.
type Oversold struct {
	Carrier, Flight, Date, Board, Compartment string
	Seats, Sold                               int
	Authorized                                int `json:",omitempty"`
}

// Invariants is what a running world reports about the laws it must obey,
// so a deployment can be checked from outside while it flies. Cabins and
// Sold are the population the check ran over; Oversold is empty when the
// law holds. The in-process suite in invariants_test.go covers the laws
// that need the wire stopped (message conservation, interline
// convergence); this is the one that can be asked of a live sky.
type Invariants struct {
	Shards   int        `json:"shards"`
	Cabins   int        `json:"cabins"`
	Sold     int        `json:"sold"`
	Oversold []Oversold `json:"oversold"`
	// Downgauged counts cabins holding more than the aircraft that took the
	// flight today has: an aircraft substitution, not an oversell, and the
	// agents' queue knows.
	Downgauged int `json:"downgauged,omitempty"`
	// Overbooked counts cabins holding more bookings than seats and no
	// more than their carrier authorised: overbooking, which the carrier
	// meant, and the airport resolves.
	Overbooked int `json:"overbooked,omitempty"`
	// NotCancelled counts the cabins of Overbooked that hold more than
	// their limit at departure, and no more than a time frame of their
	// booking window was authorised. The carrier let that frame hold the
	// bookings that it expected to be cancelled, and they were not.
	NotCancelled int `json:"not_cancelled,omitempty"`
	// L13 is the law of the bookings: a passenger's booking is in the book
	// until the flight has left, or the passenger has another flight or
	// the money back (checkBooks).
	L13 BooksLaw `json:"l13_bookings"`
	// Laws is the laws of the coupon and of the time of a flight
	// (invariants_laws.go).
	Laws []LawCheck `json:"laws,omitempty"`
}

// BooksLaw is what the law of the bookings found. Flights is the flights
// that the check read: each flight of a carrier's day that has not left,
// and each that is cancelled. Short is those whose books have fewer seats
// than their inventory counts as sold, Seats the seats that the books do
// not have, and First the first of those flights. Unread is the carriers
// whose book gave no read of the day: the law is not checked for them.
type BooksLaw struct {
	Flights int    `json:"flights"`
	Short   int    `json:"short"`
	Seats   int    `json:"seats"`
	First   string `json:"first,omitempty"`
	Unread  int    `json:"unread,omitempty"`
}

// OK is whether every law held.
func (v Invariants) OK() bool { return len(v.Oversold) == 0 }

// Merge folds another shard's report into this one.
func (v *Invariants) Merge(o Invariants) {
	v.Shards += o.Shards
	v.Cabins += o.Cabins
	v.Sold += o.Sold
	v.Downgauged += o.Downgauged
	v.Overbooked += o.Overbooked
	v.NotCancelled += o.NotCancelled
	v.L13.Flights += o.L13.Flights
	v.L13.Short += o.L13.Short
	v.L13.Seats += o.L13.Seats
	v.L13.Unread += o.L13.Unread
	if v.L13.First == "" {
		v.L13.First = o.L13.First
	}
	v.Oversold = append(v.Oversold, o.Oversold...)
	v.Laws = mergeLaws(v.Laws, o.Laws)
}

// What a cabin that holds more bookings than seats is.
const (
	oversold     = iota // more than the carrier authorised at any time
	overbooked          // no more than its limit at departure
	notCancelled        // over that limit, and no more than a time frame was authorised
)

// overTheSeats says what a cabin with sold bookings over its seats is.
// authorized is its limit at departure. most is the most that a time
// frame of its booking window was authorised, or 0 where the carrier
// keeps none: a carrier that counts the bookings that will be cancelled
// lets an earlier frame hold more than the limit at departure, and when
// those bookings are not cancelled the cabin ends over that limit. A
// cabin at its limit, or at that most, is as the carrier meant.
func overTheSeats(sold, authorized, most int) int {
	switch {
	case sold <= authorized:
		return overbooked
	case sold <= most:
		return notCancelled
	}
	return oversold
}

// checkInventories reads every tenant's inventory. It is the live half of
// TestInvariantNoOversell: the same law, asked of the seats the carriers
// are actually holding rather than a booted fixture.
func checkInventories(tenants map[string]*host.Tenant) Invariants {
	v := Invariants{Shards: 1, Oversold: []Oversold{}}
	codes := make([]string, 0, len(tenants))
	for code := range tenants {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		t := tenants[code]
		if t == nil || t.Inventory == nil {
			continue
		}
		for _, p := range t.Inventory.Snapshot() {
			v.Cabins++
			v.Sold += p.Sold
			if p.Sold > p.Seats {
				if t.Downgauged(strings.TrimPrefix(p.Flight, code), p.Board) {
					v.Downgauged++
					continue
				}
				switch overTheSeats(p.Sold, p.Authorized, t.MostAuthorized(strings.TrimPrefix(p.Flight, code), p.Board, p.Compartment, p.Seats)) {
				case overbooked:
					v.Overbooked++
					continue
				case notCancelled:
					v.Overbooked++
					v.NotCancelled++
					continue
				}
				v.Oversold = append(v.Oversold, Oversold{Carrier: code, Flight: p.Flight, Date: p.Date, Board: p.Board,
					Compartment: p.Compartment, Seats: p.Seats, Sold: p.Sold, Authorized: p.Authorized})
			}
		}
	}
	return v
}

// Invariants reports on this process's carriers.
func (s *Sim) Invariants() Invariants { return s.invariants(context.Background()) }

func (s *Sim) invariants(ctx context.Context) Invariants {
	v := checkInventories(s.Tenants)
	v.L13 = s.checkBooks(ctx)
	v.Laws = s.lawChecks(s.Tenants)
	return v
}

func (s *Sim) serveInvariants(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.invariants(r.Context())) //nolint:errcheck
}

// booksRead is the most time that the law of the bookings gives the
// reads of the carriers' books together. A carrier whose read did not
// come in that time is in the count of the books that were not read.
var booksRead = 30 * time.Second

// checkBooks is law L13: a passenger's booking is in the book until the
// flight has left, or the passenger has another flight or the money back.
//
// The inventory of a carrier counts a seat as sold from the sale until
// the passenger is moved or gets the money back, and the book has a
// place on the flight for the same time. So for each flight of a
// carrier's day that has not left, and for each that is cancelled, the
// books have no fewer seats on the flight than its inventory has sold.
// The books are those of each carrier here: a seat of a flight that 2
// carriers sell is in the book of the carrier that sold it, under that
// carrier's flight number.
//
// A sale that is made while the check reads is in the inventory and not
// yet in the book, or the other way. The check reads the inventory
// before the books and after them and takes the smaller count, so such a
// sale is not a flight that is short.
func (s *Sim) checkBooks(ctx context.Context) BooksLaw {
	var law BooksLaw
	if !s.planned() {
		return law
	}
	codes := make([]string, 0, len(s.Tenants))
	for code, t := range s.Tenants {
		if t != nil && t.Inventory != nil && !s.External(code) {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	// The flights that the law is about, and what their inventories have
	// sold before the books are read.
	type open struct {
		f    world.Flight
		sold int
	}
	var flights []open
	for _, code := range codes {
		for _, f := range s.flying(code) {
			if s.flightHasLeft(f) {
				continue
			}
			sold, _, ok := (seatWorld{s}).inInventory(f)
			if !ok || sold == 0 {
				continue
			}
			flights = append(flights, open{f, sold})
		}
	}
	// The seats that the books have on each flight, by the flight that
	// flies them.
	inBook := map[string]int{}
	unread := map[string]bool{}
	all, cancel := context.WithTimeout(ctx, booksRead)
	defer cancel()
	for _, code := range codes {
		wire := strings.ToUpper(s.dateOf(code).Format("02Jan"))
		// The store counts the seats of its records by flight, class and
		// status: 1 read for a carrier, and no record comes here.
		rows, err := s.Tenants[code].Store.SoldSeats(all, code, "")
		if err != nil {
			unread[code] = true
			continue
		}
		for _, r := range rows {
			if !liveSegment(r.Status) || r.WireDate != wire {
				continue
			}
			sg := pnr.Segment{Carrier: r.Carrier, FlightNum: r.FlightNum, Board: r.Board}
			if _, known := s.scheduled(sg); !known {
				continue
			}
			f := s.depOf[sg.Carrier+strings.TrimLeft(sg.FlightNum, "0")+"/"+sg.Board]
			inBook[dayplan.Key(f)] += r.Seats
		}
	}
	law.Unread = len(unread)
	for _, o := range flights {
		if unread[o.f.Carrier] {
			continue
		}
		law.Flights++
		sold := o.sold
		if again, _, ok := (seatWorld{s}).inInventory(o.f); ok && again < sold {
			sold = again
		}
		if have := inBook[dayplan.Key(o.f)]; have < sold {
			law.Short++
			law.Seats += sold - have
			if law.First == "" {
				law.First = fmt.Sprintf("%s%s from %s: the inventory has %d seats sold and the books have %d", o.f.Carrier, o.f.Number, o.f.From, sold, have)
			}
		}
	}
	return law
}

// federatedInvariants asks every live shard and adds the core's own
// carriers, if it has any. A shard that does not answer is a failed check,
// not a silent pass: the gate must not go green because a machine was
// down.
func (c *Core) federatedInvariants(w http.ResponseWriter, r *http.Request) {
	client := &http.Client{Timeout: 10 * 1e9}
	v := c.Sim.Invariants()
	var unreachable []string
	for _, p := range c.livePeers() {
		resp, err := client.Get(p.URL + "/shard/invariants.json")
		if err != nil {
			unreachable = append(unreachable, p.Name)
			continue
		}
		var o Invariants
		err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&o)
		resp.Body.Close()
		if err != nil {
			unreachable = append(unreachable, p.Name)
			continue
		}
		v.Merge(o)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct { //nolint:errcheck
		Invariants
		Unreachable []string `json:"unreachable,omitempty"`
	}{v, unreachable})
}
