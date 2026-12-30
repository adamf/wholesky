package sim

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/recovery"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// bookWorld is United with 40 flights and a book, for the desk that
// solves the day. Aircraft k of 20 flies flight 2k from Chicago to its
// station and flight 2k+1 back: the flights are numbered from 0100.
//
// The book, by hand. Each of the 40 flights has 3 bookings of 2
// passengers: 240 seats. 10 bookings of 3 passengers connect from flight
// 2k+1 to flight 2k+20, for k from 0 to 9: 60 seats. 3 bookings have 1
// flight of today each. The first has flight 2 today and the same flight
// on the next day, 2 passengers. The second has flight 4 and a flight of
// Lufthansa, 2 passengers. The third has flight 8, 4 passengers, with the
// date of today on the wire and a time of departure of the next day. That
// is 8 seats: the book has sold 308 seats on the flights of today.
//
// 2 bookings hold no seat: a cancelled booking of 5 passengers on flight
// 0, and a booking of 2 passengers on flight 6 whose segment the carrier
// cancelled (HX).
//
// The parties are 120, 10 and 3: 133, with 240, 30 and 8 passengers: 278.
func bookWorld(t *testing.T) (*Sim, *store.Mem, []world.Flight) {
	t.Helper()
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}}
	for k := 0; k < 20; k++ {
		st, tail := fmt.Sprintf("S%02d", k), fmt.Sprintf("N%02d", k)
		out := 6*60 + 10*k
		m.Flights = append(m.Flights,
			world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", 100+2*k), From: "ORD", To: st, DepMin: out, ArrMin: out + 120, BlockMin: 120, Seats: 150, KM: 1200, Tail: tail, Equipment: "738"},
			world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", 101+2*k), From: st, To: "ORD", DepMin: out + 180, ArrMin: out + 300, BlockMin: 120, Seats: 150, KM: 1200, Tail: tail, Equipment: "738"})
	}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	s := measureSim(m, day, dayplan.Options{Calm: true})
	f := m.Flights
	var recs []*pnr.PNR
	n := 0
	add := func(seats int, legs ...world.Flight) *pnr.PNR {
		n++
		rec := preDay(n, "BOOK", seats, day, "ota", legs...)
		recs = append(recs, rec)
		return rec
	}
	for i := range f {
		for j := 0; j < 3; j++ {
			add(2, f[i])
		}
	}
	for k := 0; k < 10; k++ {
		add(3, f[2*k+1], f[2*k+20])
	}
	next := day.AddDate(0, 0, 1)
	two := add(2, f[2], f[2])
	two.Segments[1].Depart, two.Segments[1].WireDate = next, strings.ToUpper(next.Format("02Jan"))
	// The flight of Lufthansa has the number of flight 4 and leaves
	// Chicago too: it is no flight of United.
	add(2, f[4], world.Flight{Carrier: "LH", Number: "0104", From: "ORD", To: "FRA", DepMin: 1000, ArrMin: 1500})
	add(4, f[8]).Segments[0].Depart = next
	add(5, f[0]).Status = pnr.StatusCancelled
	add(2, f[6]).Segments[0].Status = "HX"
	mem := store.NewMem()
	if err := mem.LoadPNRs(context.Background(), recs, "fill"); err != nil {
		t.Fatal(err)
	}
	s.Tenants = map[string]*host.Tenant{"UA": {Store: mem}}
	return s, mem, f
}

// flightByFlight is a store that gives no read of the day: the desk reads
// it flight by flight. It reads the first ok flights. After them each
// read fails as the read of a store does when its limit of time is over.
// ok below 0 reads each flight. The read of the flight full gives as many
// bookings as the read takes: the flight's own, and bookings of no flight.
type flightByFlight struct {
	store.Store
	ok, calls int
	full      string
}

func (b *flightByFlight) FindPNRsByFlight(ctx context.Context, key, wire string, limit int) ([]*pnr.PNR, error) {
	b.calls++
	if b.ok >= 0 && b.calls > b.ok {
		return nil, context.DeadlineExceeded
	}
	recs, err := b.Store.FindPNRsByFlight(ctx, key, wire, limit)
	for i := 0; key == b.full && len(recs) < limit; i++ {
		recs = append(recs, &pnr.PNR{RecordLocator: fmt.Sprintf("NONE%04d", i)})
	}
	return recs, err
}

// shortDayRead is a store whose read of the day leaves out the first 3
// bookings and gives no error: the 3 bookings of 2 passengers of flight 0.
type shortDayRead struct{ *store.Mem }

func (b shortDayRead) PNRsOnDate(ctx context.Context, carrier, wire string, fn func(*pnr.PNR) error) error {
	return b.Mem.PNRsOnDate(ctx, carrier, wire, func(rec *pnr.PNR) error {
		if rec.RecordLocator <= "PAX003" {
			return nil
		}
		return fn(rec)
	})
}

// noCount is a store that cannot count the seats that it has sold.
type noCount struct{ store.Store }

func (noCount) SoldSeats(context.Context, string, string) ([]store.SoldSeats, error) {
	return nil, context.DeadlineExceeded
}

// brokenDayRead is a store whose read of the day fails after 50 bookings.
type brokenDayRead struct{ *store.Mem }

func (b brokenDayRead) PNRsOnDate(ctx context.Context, carrier, wire string, fn func(*pnr.PNR) error) error {
	n := 0
	err := b.Mem.PNRsOnDate(ctx, carrier, wire, func(rec *pnr.PNR) error {
		if n++; n > 50 {
			return context.DeadlineExceeded
		}
		return fn(rec)
	})
	return err
}

// onFlights is the passengers of some parties on each flight, by the
// plan's key of the flight.
func onFlights(parties []recovery.Party) map[string]int {
	out := map[string]int{}
	for _, pt := range parties {
		for _, leg := range pt.Legs {
			out[leg] += pt.Count
		}
	}
	return out
}

// The passengers of the parties on each flight are the seats that the
// book has sold on it, with 1 read of the day and with a read for each
// flight. The figures are those of bookWorld: 133 parties, 278
// passengers, and 308 seats on the 40 flights.
func TestThePartiesOfACarrierAreTheSeatsThatItsBookHasSold(t *testing.T) {
	s, mem, flights := bookWorld(t)
	rows, err := mem.SoldSeats(context.Background(), "UA", "26NOV")
	if err != nil {
		t.Fatal(err)
	}
	sold := map[string]int{}
	for _, r := range rows {
		if liveSegment(r.Status) {
			sold[r.FlightNum+"/"+r.Board] += r.Seats
		}
	}
	var first []recovery.Party
	for _, tc := range []struct {
		read  string
		store store.Store
	}{{"day", mem}, {"flights", &flightByFlight{Store: mem, ok: -1}}} {
		s.Tenants["UA"].Store = tc.store
		parties, book := s.partiesOf("UA")
		want := airline.RecoveryBook{Read: tc.read, Flights: 40, Sold: 308, InParties: 308, Whole: true}
		if book != want {
			t.Errorf("a read by %s: the book is %+v, want %+v", tc.read, book, want)
		}
		pax := 0
		for _, pt := range parties {
			pax += pt.Count
		}
		if len(parties) != 133 || pax != 278 {
			t.Errorf("a read by %s: %d parties with %d passengers, want 133 with 278", tc.read, len(parties), pax)
		}
		on := onFlights(parties)
		for _, f := range flights {
			k := strings.TrimLeft(f.Number, "0") + "/" + f.From
			if on[dayplan.Key(f)] != sold[k] || sold[k] < 6 {
				t.Errorf("a read by %s: the parties have %d passengers on %s, and the book has sold %d seats", tc.read, on[dayplan.Key(f)], flightName(f), sold[k])
			}
		}
		// By hand: flight 2 has 6 seats and the 2 of the booking with the
		// next day, flight 8 has 6 and 4, flight 0 has 6 and not the 5 of
		// the cancelled booking, flight 6 has 6 and not the 2 of the
		// cancelled segment, and flight 20 has 6 and 3 who connect.
		for i, n := range map[int]int{2: 8, 4: 8, 8: 10, 0: 6, 6: 6, 20: 9, 1: 9} {
			if got := on[dayplan.Key(flights[i])]; got != n {
				t.Errorf("a read by %s: the parties have %d passengers on %s, want %d", tc.read, got, flightName(flights[i]), n)
			}
		}
		sort.Slice(parties, func(i, j int) bool { return parties[i].ID < parties[j].ID })
		if first == nil {
			first = parties
		} else if fmt.Sprint(first) != fmt.Sprint(parties) {
			t.Errorf("the 2 reads give other parties")
		}
	}
}

// A store that is slow gives the desk a part of the book, and the desk
// says how much. The store reads 25 flights of 40 and then fails. Before
// 30 December 2026 the desk had the 88 parties that the 25 flights gave,
// with no word of the others, and it carried a plan out.
//
// By hand: the 15 flights from 25 to 39 are not read. Each has 3 bookings
// of 2 passengers that no other flight has: 90 seats are in no party. The
// 7 bookings that connect to the flights 26 to 38 come with their first
// flights, which were read. The book has sold 308 seats, and the parties
// have 218. The parties are 133 less 45: 88.
func TestASlowStoreGivesAPartOfTheBookAndTheDeskSaysSo(t *testing.T) {
	s, mem, _ := bookWorld(t)
	s.Tenants["UA"].Store = &flightByFlight{Store: mem, ok: 25}
	parties, book := s.partiesOf("UA")
	if len(parties) != 88 {
		t.Errorf("the desk has %d parties, want 88", len(parties))
	}
	if book.Read != "flights" || book.Flights != 40 || book.Unread != 15 || book.Limited != 0 || book.Sold != 308 || book.InParties != 218 || book.Short != 15 || book.Missing != 90 || book.Whole {
		t.Errorf("the book of a store that fails after 25 flights: %+v, want 15 flights unread, 308 seats sold, 218 in the parties, 90 missing on 15 flights, and not whole", book)
	}
	if book.Error != "the read of UA125 S12-ORD: context deadline exceeded" {
		t.Errorf("the first failure is %q, want the read of UA125 and the limit of time", book.Error)
	}

	// A read of 1 flight that gives as many bookings as it takes can have
	// left some in the book: the desk counts the flight, and the book is
	// not whole. The parties are the 133 of the whole book.
	s.Tenants["UA"].Store = &flightByFlight{Store: mem, ok: -1, full: "UA0110"}
	parties, book = s.partiesOf("UA")
	if want := (airline.RecoveryBook{Read: "flights", Flights: 40, Limited: 1, Sold: 308, InParties: 308}); book != want || len(parties) != 133 {
		t.Errorf("a flight whose read is full: %d parties and the book %+v, want 133 and %+v", len(parties), book, want)
	}

	// A read that leaves bookings out and gives no error: the parties of
	// flight 0 have none of the 6 seats that the book has sold on it.
	s.Tenants["UA"].Store = shortDayRead{mem}
	parties, book = s.partiesOf("UA")
	if want := (airline.RecoveryBook{Read: "day", Flights: 40, Sold: 308, InParties: 302, Short: 1, Missing: 6}); book != want || len(parties) != 130 {
		t.Errorf("a read of the day that leaves 3 bookings out: %d parties and the book %+v, want 130 and %+v", len(parties), book, want)
	}

	// A store that cannot count its seats sold: the parties cannot be held
	// to the book, and the desk takes the book as not whole.
	s.Tenants["UA"].Store = noCount{mem}
	parties, book = s.partiesOf("UA")
	if want := (airline.RecoveryBook{Read: "flights", Flights: 40, Unread: 1, InParties: 308, Short: 40, Error: "the count of the seats sold: context deadline exceeded"}); book != want || len(parties) != 133 {
		t.Errorf("a store that cannot count its seats: %d parties and the book %+v, want 133 and %+v", len(parties), book, want)
	}

	// A read of the day that fails gives a part of the day. The desk
	// reads each flight then, and has the whole book.
	s.Tenants["UA"].Store = brokenDayRead{mem}
	parties, book = s.partiesOf("UA")
	if want := (airline.RecoveryBook{Read: "flights", Flights: 40, Sold: 308, InParties: 308, Whole: true, Error: "the read of the day: context deadline exceeded"}); book != want || len(parties) != 133 {
		t.Errorf("a read of the day that fails: %d parties and the book %+v, want 133 and %+v", len(parties), book, want)
	}

	// The desk solves the day and carries no plan out. It says why.
	s.Tenants["UA"].Store = &flightByFlight{Store: mem, ok: 25}
	s.rec.limit = 2 * time.Second
	res := s.solveDay(context.Background(), "UA", "a seat asked")
	want := "the plan is not carried out: the desk does not have the whole book. Of 40 flights, the bookings of 15 were not read and the read of 0 gave as many bookings as 1 read takes. The book has sold 308 seats on the flights of today, and 90 of them are in no party"
	if !strings.HasPrefix(res, "the desk mends line by line (a seat asked; "+want) {
		t.Errorf("the desk says %q, want that it mends line by line because %q", res, want)
	}
	v, err := seatWorld{s}.Recovery("UA", airline.RecoveryQuery{})
	if err != nil || v.Last == nil || v.Last.Choice != "lines" || v.Last.Book == nil || v.Last.Book.Unread != 15 || v.Last.Book.Missing != 90 || v.Last.Book.Whole {
		t.Fatalf("the last plan of the desk: %+v, %v", v.Last, err)
	}
	if c := v.Last.Count; c.Passengers != 188 || c.Kept+c.Moved+c.NoSeat != 188 || v.Last.Passengers != 188 || v.Last.NotInDay != 0 {
		t.Errorf("the plan has %d passengers, of whom %d are kept, %d moved and %d have no seat, and %d are not in the day: want the 188 of the 88 parties", c.Passengers, c.Kept, c.Moved, c.NoSeat, v.Last.NotInDay)
	}

	// With the whole book the desk does not say so.
	s.Tenants["UA"].Store = mem
	s.clock.Sync(time.Now(), 120, 0)
	res = s.solveDay(context.Background(), "UA", "a seat asked")
	v, err = seatWorld{s}.Recovery("UA", airline.RecoveryQuery{})
	if strings.Contains(res, "whole book") || err != nil || v.Last == nil || v.Last.Book == nil || !v.Last.Book.Whole || v.Last.Passengers != 278 || v.Last.Count.Passengers != 278 {
		t.Errorf("with the whole book the desk says %q, and its last plan is %+v", res, v.Last)
	}
}
