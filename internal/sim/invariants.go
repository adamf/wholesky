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

	"github.com/adamf/jetway/pkg/inventory"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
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
	// The counts are read before the books and after them: a sale or a
	// cancellation of that time is then no breach.
	before, flights := s.cabinPools(), s.openFlights()
	books := s.readBooks(ctx)
	v.L13 = s.checkBooks(flights, books)
	v.Laws = append(s.lawChecks(s.Tenants), s.checkCabins(before, books))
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

// bookSeats is the seats that the book of each carrier here holds on the
// flights that the carrier flies, on its day: by flight, and by flight and
// cabin. unread has the carriers whose book gave no read.
type bookSeats struct {
	codes    []string
	byFlight map[string]int
	byCabin  map[string]int
	unread   map[string]bool
}

// readBooks reads the store's count of seats by flight of each carrier
// here, 1 read for a carrier and no record. A seat of a leg that a carrier
// sells under its own number and a partner flies is not counted for the
// seller: the carrier that flies has the booking in its own book, and the
// seat is counted there, 1 time.
func (s *Sim) readBooks(ctx context.Context) bookSeats {
	b := bookSeats{byFlight: map[string]int{}, byCabin: map[string]int{}, unread: map[string]bool{}}
	if !s.planned() {
		return b
	}
	b.codes = tenantCodesOf(s)
	all, cancel := context.WithTimeout(ctx, booksRead)
	defer cancel()
	for _, code := range b.codes {
		t := s.Tenants[code]
		wire := strings.ToUpper(s.dateOf(code).Format("02Jan"))
		rows, err := t.Store.SoldSeats(all, code, "")
		if err != nil {
			b.unread[code] = true
			continue
		}
		for _, r := range rows {
			if !holdsSeat(r.Status) {
				continue
			}
			f, own := s.ownFlight(code, r.FlightNum, r.Board)
			if !own {
				continue
			}
			key := dayplan.Key(f)
			if r.WireDate == wire {
				b.byFlight[key] += r.Seats
			}
			b.byCabin[cabinOn(key, r.WireDate, inventory.CompartmentIn(t.Inventory.Classes, r.Class, host.Cabins(f, s.capacity)))] += r.Seats
		}
	}
	return b
}

// holdsSeat says a segment of a book has a confirmed seat: the statuses
// that the inventory counts as sold (jetway, inventory.Seed). A segment
// on the waitlist is a booking with no seat.
func holdsSeat(status string) bool {
	switch status {
	case "HK", "KK", "KL", "TK":
		return true
	}
	return false
}

// ownFlight is the flight of a carrier's own schedule with a number from
// a boarding point. A number that the carrier sells and a partner flies
// is not one.
func (s *Sim) ownFlight(code, number, board string) (world.Flight, bool) {
	if _, known := s.scheduled(pnr.Segment{Carrier: code, FlightNum: number, Board: board}); !known {
		return world.Flight{}, false
	}
	f := s.depOf[code+strings.TrimLeft(number, "0")+"/"+board]
	return f, f.Carrier == code
}

// openFlight is a flight that law L13 is about, with the seats that its
// inventory had sold before the books were read.
type openFlight struct {
	f    world.Flight
	sold int
}

// openFlights is each flight of a carrier here that has not left and has
// a seat sold, with its count.
func (s *Sim) openFlights() []openFlight {
	var out []openFlight
	if !s.planned() {
		return out
	}
	for _, code := range tenantCodesOf(s) {
		for _, f := range s.flying(code) {
			if s.flightHasLeft(f) {
				continue
			}
			sold, _, ok := (seatWorld{s}).inInventory(f)
			if !ok || sold == 0 {
				continue
			}
			out = append(out, openFlight{f, sold})
		}
	}
	return out
}

// tenantCodesOf is the carriers of this process that have an inventory,
// in order.
func tenantCodesOf(s *Sim) []string {
	var codes []string
	for code, t := range s.Tenants {
		if t != nil && t.Inventory != nil && !s.External(code) {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	return codes
}

// checkBooks is law L13: a passenger's booking is in the book until the
// flight has left, or the passenger has another flight or the money back.
//
// The inventory of a carrier counts a seat as sold from the sale until
// the passenger is moved or gets the money back, and the book has a
// place on the flight for the same time. So for each flight of a
// carrier's day that has not left, and for each that is cancelled, the
// book of the carrier that flies it has no fewer confirmed seats on the
// flight than its inventory has sold. A seat that a partner sold under
// its own number is in that book too: the partner asked for it, and the
// carrier that flies has a record of its own.
//
// A sale that is made while the check reads is in the inventory and not
// yet in the book, or the other way. The check reads the inventory
// before the books and after them and takes the smaller count, so such a
// sale is not a flight that is short. A carrier whose book is being
// written is not read: its cabins are not on sale.
func (s *Sim) checkBooks(flights []openFlight, books bookSeats) BooksLaw {
	var law BooksLaw
	law.Unread = len(books.unread)
	for _, o := range flights {
		if books.unread[o.f.Carrier] || s.Tenants[o.f.Carrier].Loading() {
			continue
		}
		law.Flights++
		sold := o.sold
		if again, _, ok := (seatWorld{s}).inInventory(o.f); ok && again < sold {
			sold = again
		}
		if have := books.byFlight[dayplan.Key(o.f)]; have < sold {
			law.Short++
			law.Seats += sold - have
			if law.First == "" {
				law.First = fmt.Sprintf("%s%s from %s: the inventory has %d seats sold and the books have %d", o.f.Carrier, o.f.Number, o.f.From, sold, have)
			}
		}
	}
	return law
}

// cabinPools is the count of each cabin with a seat sold, by carrier.
func (s *Sim) cabinPools() map[string][]inventory.Pool {
	out := map[string][]inventory.Pool{}
	for code, t := range s.Tenants {
		if t != nil && t.Inventory != nil && !s.External(code) {
			out[code] = t.Inventory.Snapshot()
		}
	}
	return out
}

// booksAgainst is the seats of the books of a cabin that are held against
// its count. before is the count before the books were read and after is
// the count after them. A seat that was given back while the books were
// read is in the first count, and a seat that was sold then is in the
// second: the books are over the count only when they are over both.
func booksAgainst(before, after, inBooks int) int {
	if inBooks > max(before, after) {
		return inBooks
	}
	return min(inBooks, after)
}

// checkCabins is law L14: a cabin has 1 count, at the flight that flies;
// the count allowed each sale; and no booking holds a seat that the count
// does not have (laws.CabinCount.Breaks).
//
// before is the counts as they were before the books were read. A seat
// that was given back while the check read is in the first count and not
// in the books, and a seat that was sold then is in the second: the check
// takes the larger count of a cabin, so neither is a seat in no count.
func (s *Sim) checkCabins(before map[string][]inventory.Pool, books bookSeats) LawCheck {
	law := LawCheck{Law: string(laws.Cabin), About: "a cabin has 1 count, at the flight that flies; the count allowed each sale; no booking holds a seat that the count does not have"}
	was := map[string]int{}
	for code, pools := range before {
		for _, p := range pools {
			was[cabinOn(code+"/"+p.Flight+"/"+p.Board, p.Date, p.Compartment)] = p.Sold
		}
	}
	counts := map[string]*laws.CabinCount{}
	var order []string
	second := map[string]map[string]int{}
	named := map[string]laws.CabinCount{}
	for _, code := range books.codes {
		t := s.Tenants[code]
		today := strings.ToUpper(s.dateOf(code).Format("02Jan"))
		for _, p := range t.Inventory.Snapshot() {
			number := strings.TrimPrefix(p.Flight, code)
			// A cabin of the date that the carrier flies is named with
			// no date, as the board names its flight.
			date := strings.ToUpper(p.Date)
			if date == today {
				date = ""
			}
			if op, sells := t.Markets(number, p.Board); sells {
				// A count of the partner under its own number: a second
				// count of the cabin of the flight that flies.
				flies := op.Carrier + strings.TrimLeft(op.Number, "0")
				k := cabinOn(op.Carrier+"/"+flies+"/"+p.Board, p.Date, p.Compartment)
				if second[k] == nil {
					second[k] = map[string]int{}
				}
				second[k][p.Flight] += p.Sold
				named[k] = laws.CabinCount{Flight: flies, Date: date, Board: p.Board, Cabin: p.Compartment}
				continue
			}
			c := &laws.CabinCount{Flight: p.Flight, Date: date, Board: p.Board, Cabin: p.Compartment, State: laws.CabinOnSale,
				Seats: p.Seats, Authorized: p.Authorized, Most: t.MostAuthorized(number, p.Board, p.Compartment, p.Seats),
				Sold: p.Sold, InBooks: -1, Downgauged: t.Downgauged(number, p.Board)}
			k := cabinOn(code+"/"+p.Flight+"/"+p.Board, p.Date, p.Compartment)
			if f, own := s.ownFlight(code, number, p.Board); own {
				// The flight of a later date is not cancelled and has not
				// left: the plan of the day is about the date that the
				// carrier flies.
				switch {
				case t.Loading():
					c.State = laws.CabinLoading
				case date != "":
				case s.planned() && s.fateOf(f).Cancelled:
					c.State = laws.CabinCancelled
				case s.flightHasLeft(f):
					c.State = laws.CabinClosed
				}
				// The books are held against the count of a cabin that is
				// on sale: the pass that forgets flown records takes the
				// bookings of a flight that has left, and a book that is
				// being written is not whole. The books of a date are held
				// against the count of that date.
				if c.State == laws.CabinOnSale && !books.unread[code] {
					c.InBooks = booksAgainst(was[k], c.Sold, books.byCabin[cabinOn(dayplan.Key(f), p.Date, p.Compartment)])
				}
			}
			counts[k], order = c, append(order, k)
		}
	}
	for k, others := range second {
		c := counts[k]
		if c == nil {
			// The cabin of the flight that flies has no seat sold in its
			// own count: the second count is the only one.
			n := named[k]
			c = &laws.CabinCount{Flight: n.Flight, Date: n.Date, Board: n.Board, Cabin: n.Cabin, State: laws.CabinOnSale, InBooks: -1, Downgauged: true}
			counts[k], order = c, append(order, k)
		}
		c.Others = others
	}
	sort.Strings(order)
	for _, k := range order {
		law.Checked++
		law.add(counts[k].Breaks())
	}
	return law
}

// cabinOn is the key of a cabin of a flight on a date of the wire. The
// inventory has 1 count for each date of a flight, and the books have the
// date of each segment: the check holds the 2 of the same date together.
//
// Until 1 January 2027 the key had no date. A flight with a seat sold on
// 2 dates, as the flight out of 1 traveller and the flight home of
// another, was 1 cabin with the count of 1 of the dates, and the books of
// the date that the world flies were held against it. In a live world of
// 12 carriers the law then had "the books hold 2 seats of the cabin and
// the count has 1" for a cabin that was sold to its books.
func cabinOn(flight, date, cabin string) string {
	return flight + "/" + strings.ToUpper(date) + "/" + cabin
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
