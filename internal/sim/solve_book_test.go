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
// The read of the day is the read of the holdings, which the desk takes
// where a store has it.
type shortDayRead struct{ *store.Mem }

func (b shortDayRead) HoldingsOnDate(ctx context.Context, carrier, wire string, fn func(*store.Holding) error) error {
	return b.Mem.HoldingsOnDate(ctx, carrier, wire, func(h *store.Holding) error {
		if h.RecordLocator <= "PAX003" {
			return nil
		}
		return fn(h)
	})
}

// wholeRecords is a store that reads the day as whole bookings and has no
// read of the holdings: a store of jetway before v0.1.141. short leaves
// out the first 3 bookings, as shortDayRead does.
type wholeRecords struct {
	store.Store
	day   dayReader
	short bool
}

func (w wholeRecords) PNRsOnDate(ctx context.Context, carrier, wire string, fn func(*pnr.PNR) error) error {
	return w.day.PNRsOnDate(ctx, carrier, wire, func(rec *pnr.PNR) error {
		if w.short && rec.RecordLocator <= "PAX003" {
			return nil
		}
		return fn(rec)
	})
}

// stuckFlights is a store with no read of the day whose read of a flight
// answers ok times. Each later read does not answer: it waits until its
// limit of time ends, or for 25 seconds.
type stuckFlights struct {
	store.Store
	ok, calls, answered int
}

func (b *stuckFlights) FindPNRsByFlight(ctx context.Context, key, wire string, limit int) ([]*pnr.PNR, error) {
	b.calls++
	if b.calls > b.ok {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(25 * time.Second):
			return nil, context.DeadlineExceeded
		}
	}
	b.answered++
	return b.Store.FindPNRsByFlight(ctx, key, wire, limit)
}

// noCount is a store that cannot count the seats that it has sold.
type noCount struct{ store.Store }

func (noCount) SoldSeats(context.Context, string, string) ([]store.SoldSeats, error) {
	return nil, context.DeadlineExceeded
}

// brokenDayRead is a store whose read of the day fails after 50 bookings.
type brokenDayRead struct{ *store.Mem }

func (b brokenDayRead) HoldingsOnDate(ctx context.Context, carrier, wire string, fn func(*store.Holding) error) error {
	n := 0
	err := b.Mem.HoldingsOnDate(ctx, carrier, wire, func(h *store.Holding) error {
		if n++; n > 50 {
			return context.DeadlineExceeded
		}
		return fn(h)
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
	inOrder := ""
	for _, tc := range []struct {
		read  string
		store store.Store
	}{{"day", mem}, {"day", wholeRecords{Store: mem, day: mem}}, {"flights", &flightByFlight{Store: mem, ok: -1}}} {
		s.Tenants["UA"].Store = tc.store
		parties, book := s.partiesOf("UA")
		// The read of the holdings gives the parties in the order of the
		// read of whole bookings, which is the order of the ids of the
		// bookings: PAX001 to PAX133 with the 2 that hold no seat left out.
		// The store in memory gives its holdings in another order each
		// time.
		if tc.read == "day" {
			if len(parties) < 2 || parties[0].ID != "PAX001" || parties[1].ID != "PAX002" || parties[len(parties)-1].ID != "PAX133" {
				t.Errorf("a read of the day with %T: the parties are not in the order of their bookings", tc.store)
			}
			if inOrder == "" {
				inOrder = fmt.Sprint(parties)
			} else if inOrder != fmt.Sprint(parties) {
				t.Errorf("the read of the holdings and the read of whole bookings give the parties in 2 orders")
			}
		}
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

	// The same with a store that reads the day as whole bookings.
	s.Tenants["UA"].Store = wholeRecords{Store: mem, day: mem, short: true}
	parties, book = s.partiesOf("UA")
	if want := (airline.RecoveryBook{Read: "day", Flights: 40, Sold: 308, InParties: 302, Short: 1, Missing: 6}); book != want || len(parties) != 130 {
		t.Errorf("a read of whole bookings that leaves 3 out: %d parties and the book %+v, want 130 and %+v", len(parties), book, want)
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

// The reads of the flights of a carrier have a limit of time together. A
// store answers the reads of 2 flights and then no read. The desk has the
// limit of 200 milliseconds here: it waits for the third flight until the
// limit ends, and it asks for no flight after that. Before, each of the 38
// flights had its own 20 seconds, one after the other.
//
// By hand: the flights 0 and 1 are read. Flight 0 has 3 bookings of 2
// passengers, and flight 1 has 3 of 2 and the booking of 3 that connects
// to flight 20: 7 parties, with 6 seats on flight 0, 9 on flight 1 and 3 on
// flight 20. 38 flights are not read. The book has sold 308 seats and the
// parties have 18: 290 are in no party, on the 38 flights.
func TestTheReadsOfTheFlightsHaveALimitTogether(t *testing.T) {
	s, mem, _ := bookWorld(t)
	st := &stuckFlights{Store: mem, ok: 2}
	s.Tenants["UA"].Store = st
	s.rec.flightsRead = 200 * time.Millisecond
	start := time.Now()
	parties, book := s.partiesOf("UA")
	if st.calls != st.answered+1 {
		t.Fatalf("the desk asked the store for %d flights and %d were answered: want 1 read that the limit ended, and no read after it", st.calls, st.answered)
	}
	if st.answered != 2 {
		// The machine gave the 2 reads no time in the 200 milliseconds.
		t.Skipf("the store answered %d reads of 2 before the limit: the machine is too slow for the figures by hand", st.answered)
	}
	want := airline.RecoveryBook{Read: "flights", Flights: 40, Unread: 38, Sold: 308, InParties: 18, Short: 38, Missing: 290,
		Error: "the read of UA102 ORD-S01: context deadline exceeded"}
	if book != want || len(parties) != 7 {
		t.Errorf("%d parties and the book %+v, want 7 and %+v", len(parties), book, want)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the read took %s: the flights after the limit had time of their own", took)
	}
	// The desk carries no plan out, and says what it does not have.
	s.rec.limit = 2 * time.Second
	st.calls, st.answered = 0, 0
	res := s.solveDay(context.Background(), "UA", "a seat asked")
	if !strings.Contains(res, "the plan is not carried out: the desk does not have the whole book. Of 40 flights, the bookings of 38 were not read") || !strings.Contains(res, "The book has sold 308 seats on the flights of today, and 290 of them are in no party") {
		t.Errorf("the desk says %q, want no plan carried out, 38 flights not read and 290 seats in no party", res)
	}
}

// bigBook is United with 2 flights and a book of some bookings on them,
// in a store in memory.
func bigBook(tb testing.TB, bookings int) (*Sim, *store.Mem) {
	tb.Helper()
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0100", From: "ORD", To: "DEN", DepMin: 360, ArrMin: 480, BlockMin: 120, Seats: 150, KM: 1200, Tail: "N01", Equipment: "738"},
		{Carrier: "UA", Number: "0101", From: "DEN", To: "ORD", DepMin: 540, ArrMin: 660, BlockMin: 120, Seats: 150, KM: 1200, Tail: "N01", Equipment: "738"}}}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	s := measureSim(m, day, dayplan.Options{Calm: true})
	recs := make([]*pnr.PNR, 0, bookings)
	for n := 1; n <= bookings; n++ {
		recs = append(recs, preDay(n, "BOOK", 2, day, "ota", m.Flights[n%2]))
	}
	mem := store.NewMem()
	if err := mem.LoadPNRs(context.Background(), recs, "fill"); err != nil {
		tb.Fatal(err)
	}
	s.Tenants = map[string]*host.Tenant{"UA": {Store: mem}}
	return s, mem
}

// The desk's read of a book of 20,000 bookings in memory, as the holdings
// of the day and as whole bookings. The parties are the same 20,000 in
// the same order.
func BenchmarkTheDeskReadsTheBookOfADay(b *testing.B) {
	s, mem := bigBook(b, 20000)
	for _, tc := range []struct {
		name  string
		store store.Store
	}{{"holdings", mem}, {"whole bookings", wholeRecords{Store: mem, day: mem}}} {
		b.Run(tc.name, func(b *testing.B) {
			s.Tenants["UA"].Store = tc.store
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				parties, book := s.partiesOf("UA")
				if len(parties) != 20000 || !book.Whole || book.Read != "day" {
					b.Fatalf("%d parties, book %+v", len(parties), book)
				}
			}
		})
	}
}
