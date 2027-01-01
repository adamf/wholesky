package sim

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/rescode"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
)

// askSeats has the distribution system ask a carrier for seats in Y from
// XAA to XBB, 1 passenger for a seat, and waits for the answer. It says
// whether the system holds the seats confirmed.
func askSeats(ctx context.Context, t *testing.T, s *Sim, carrier, number string, seats int) bool {
	t.Helper()
	wire := strings.ToUpper(s.BookingDate.Format("02Jan"))
	var names []gateway.BookingPassenger
	for i := 0; i < seats; i++ {
		names = append(names, gateway.BookingPassenger{Surname: "COUNT" + string(rune('A'+i)), Given: "SIM", Title: "MR"})
	}
	res, err := s.GDS.Book(ctx, &gateway.BookingRequest{Passengers: names,
		Segments: []gateway.BookingSegment{{Carrier: carrier, FlightNum: number, Class: "Y", Date: wire, Board: "XAA", Off: "XBB", Seats: seats}},
		Agent:    "wholesky", Channel: "sim"})
	if err != nil {
		t.Fatal(err)
	}
	settleAll(t, s, []string{res.PNR.RecordLocator})
	rec, err := s.GDSes[0].Store.GetPNR(ctx, res.PNR.RecordLocator)
	if err != nil {
		t.Fatal(err)
	}
	for _, sg := range rec.Segments {
		if sg.Carrier == carrier && rescode.ActionCode(sg.Status).Confirmed() {
			return true
		}
	}
	return false
}

// counted is the seats that a carrier's inventory has sold on a flight,
// which the count names without the zeros at the start of its number.
func counted(tn *host.Tenant, flight string) int {
	n := 0
	for _, p := range tn.Inventory.Snapshot() {
		if p.Flight == flight {
			n += p.Sold
		}
	}
	return n
}

// inBook is the seats that live segments of a carrier's book hold on 1 of
// its numbers.
func inBook(ctx context.Context, t *testing.T, tn *host.Tenant, number string) int {
	t.Helper()
	rows, err := tn.Store.SoldSeats(ctx, tn.Carrier.Designator, "")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range rows {
		if strings.TrimLeft(r.FlightNum, "0") == strings.TrimLeft(number, "0") && holdsSeat(r.Status) {
			n += r.Seats
		}
	}
	return n
}

// cabinLaw is the check of law L14 in the report of the invariants.
func cabinLaw(t *testing.T, v Invariants) LawCheck {
	t.Helper()
	for _, l := range v.Laws {
		if l.Law == string(laws.Cabin) {
			return l
		}
	}
	t.Fatal("the report of the invariants has no check of law L14")
	return LawCheck{}
}

// A cabin has 1 count, at the flight that flies.
//
// LH flies LH0960 from XAA with 10 seats, and 10 are authorised. BA sells
// the flight as BA5200. The distribution system sells 4 seats on BA5200
// and 3 on LH0960: LH's count has 7, BA's inventory has none, and the
// report of the invariants has 1 cabin with 7 seats sold. 4 more on
// BA5200 are refused, because LH has room for 3. 3 more are confirmed:
// LH's count has 10 of 10, and the next seat on LH0960 is refused.
//
// Then BA has no view of LH's count, as when LH is on another machine. BA
// confirms 1 seat on BA5200 and asks LH, and LH refuses: BA cancels the
// leg that it sold. BA's book has 7 seats on BA5200, LH's book and LH's
// count have 10, and law L14 has no breach.
//
// Until 31 December 2026 BA's inventory had the cabin of LH0960 again
// under BA5200: the report read 2 cabins with 8 seats after the first
// sale, BA sold its count to 10 with no regard for LH's sales, and a leg
// that LH refused stayed confirmed in BA's book.
func TestACabinHasOneCountAtTheFlightThatFlies(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s, _ := bootRerouteWorldIn(ctx, t, time.Hour, "", lhShared)
	ba, lh := s.Tenants["BA"], s.Tenants["LH"]
	if !askSeats(ctx, t, s, "BA", "5200", 4) {
		t.Fatal("4 seats on BA5200, with 10 free at LH, were not confirmed")
	}
	within(t, "LH's count does not have the 4 seats that BA sold", func() bool { return counted(lh, "LH960") == 4 })
	if !askSeats(ctx, t, s, "LH", "0960", 3) {
		t.Fatal("3 seats on LH0960, with 6 free, were not confirmed")
	}
	v := s.Invariants()
	if counted(lh, "LH960") != 7 || len(ba.Inventory.Snapshot()) != 0 || v.Cabins != 1 || v.Sold != 7 {
		t.Errorf("LH's count has %d seats, BA's inventory has %d cabins, and the report has %d cabins with %d seats; want 7, 0, 1 and 7",
			counted(lh, "LH960"), len(ba.Inventory.Snapshot()), v.Cabins, v.Sold)
	}
	if l := cabinLaw(t, v); l.Checked != 1 || l.Breaches != 0 {
		t.Errorf("law L14 checked %d cabins with %d breaches (%+v); want 1 and 0", l.Checked, l.Breaches, l.First)
	}
	if askSeats(ctx, t, s, "BA", "5200", 4) {
		t.Error("4 seats on BA5200 were confirmed with 3 free at LH")
	}
	if !askSeats(ctx, t, s, "BA", "5200", 3) {
		t.Fatal("3 seats on BA5200, with 3 free at LH, were not confirmed")
	}
	within(t, "LH's count does not have 10 seats", func() bool { return counted(lh, "LH960") == 10 })
	if askSeats(ctx, t, s, "LH", "0960", 1) {
		t.Error("seat 11 of 10 on LH0960 was confirmed")
	}
	if got := ba.PartnerRefused(); got != 0 {
		t.Errorf("LH refused %d of the seats that BA confirmed; want 0: BA saw LH's count", got)
	}

	ba.SetPartnerRoom(nil)
	askSeats(ctx, t, s, "BA", "5200", 1)
	within(t, "BA did not cancel the leg that LH refused", func() bool { return ba.PartnerRefused() == 1 && inBook(ctx, t, ba, "5200") == 7 })
	v = s.Invariants()
	if counted(lh, "LH960") != 10 || inBook(ctx, t, lh, "0960") != 10 || len(ba.Inventory.Snapshot()) != 0 || v.Sold != 10 || len(v.Oversold) != 0 {
		t.Errorf("LH's count has %d seats and its book %d, BA's inventory has %d cabins, and the report has %d seats with %d cabins over their seats; want 10, 10, 0, 10 and 0",
			counted(lh, "LH960"), inBook(ctx, t, lh, "0960"), len(ba.Inventory.Snapshot()), v.Sold, len(v.Oversold))
	}
	if l := cabinLaw(t, v); l.Breaches != 0 || v.L13.Short != 0 {
		t.Errorf("law L14 has %d breaches (%+v) and law L13 has %d flights short; want none", l.Breaches, l.First, v.L13.Short)
	}
}

// Law L14 names each cabin that breaks it.
//
// LH0960 has 10 seats and 10 authorised, and the distribution system
// holds 6 of them: LH's book and LH's count have 6.
//
// A count of 2 seats under BA5200 in BA's inventory is a second count of
// the cabin: 1 breach, which names BA5200. BA's count is made again from
// its book and has no seat under that number.
//
// LH's count loses 1 seat that its book holds: the book has 6 and the
// count 5, 1 breach. LH's count is made again: 6, and no breach.
//
// LH's count gets 5 seats that nobody was sold: 11 are sold, 10 are the
// most that were authorised, 1 breach. While LH's book is written the
// book is not held against the count.
func TestTheLawOfTheCabinNamesEachBreach(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s, _ := bootRerouteWorldIn(ctx, t, time.Hour, "", lhShared)
	ba, lh := s.Tenants["BA"], s.Tenants["LH"]
	wire := strings.ToUpper(s.BookingDate.Format("02Jan"))
	if !askSeats(ctx, t, s, "LH", "0960", 6) {
		t.Fatal("6 seats on LH0960 were not confirmed")
	}
	within(t, "LH's book does not have the 6 seats", func() bool { return inBook(ctx, t, lh, "0960") == 6 })
	breaches := func(want int, has string) {
		t.Helper()
		l := cabinLaw(t, s.Invariants())
		if l.Breaches != want || (want > 0 && (l.First == nil || !strings.Contains(l.First.Text, has))) {
			t.Errorf("law L14 has %d breaches, the first %+v; want %d with %q", l.Breaches, l.First, want, has)
		}
	}
	breaches(0, "")

	ba.Inventory.Seed(pnr.Segment{Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "5200", WireDate: wire, Board: "XAA", Class: "Y", Status: "HK", Seats: 2})
	breaches(1, "BA5200")
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	breaches(0, "")

	lh.Inventory.Release(ctx, pnr.Segment{Type: pnr.SegmentAir, Carrier: "LH", FlightNum: "0960", WireDate: wire, Board: "XAA", Class: "Y", Seats: 1}, "HK")
	breaches(1, "the books hold 6 seats of the cabin and the count has 5: the count is 1 short")
	lh.BeginLoad()
	breaches(0, "")
	lh.EndLoad()
	if _, err := lh.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	if counted(lh, "LH960") != 6 {
		t.Errorf("LH's count has %d seats after it was made again; want 6", counted(lh, "LH960"))
	}
	breaches(0, "")

	lh.Inventory.Seed(pnr.Segment{Type: pnr.SegmentAir, Carrier: "LH", FlightNum: "0960", WireDate: wire, Board: "XAA", Class: "Y", Status: "HK", Seats: 5})
	breaches(1, "11 seats are sold, and the cabin was never authorised to hold more than 10")
}

// A carrier sells nothing while its book is written, under its own number
// or a partner's.
//
// LH0960 has 10 seats and none sold. LH's book is being written: 1 seat on
// LH0960 is refused, and 1 seat on BA5200, which is the same flight, is
// refused by BA, which sees that LH's cabins are not on sale. LH's count
// has no seat. The book is in: 1 seat on LH0960 is confirmed.
func TestACarrierSellsNothingWhileItsBookIsWritten(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s, _ := bootRerouteWorldIn(ctx, t, time.Hour, "", lhShared)
	ba, lh := s.Tenants["BA"], s.Tenants["LH"]
	s.beginLoad(map[string]bool{"LH": true})
	if !lh.Loading() || ba.Loading() {
		t.Fatalf("LH loads: %v, BA loads: %v; want true and false", lh.Loading(), ba.Loading())
	}
	if askSeats(ctx, t, s, "LH", "0960", 1) {
		t.Error("1 seat on LH0960 was confirmed while LH's book was written")
	}
	if askSeats(ctx, t, s, "BA", "5200", 1) {
		t.Error("1 seat on BA5200 was confirmed while the book of LH, which flies it, was written")
	}
	if counted(lh, "LH960") != 0 || ba.Codeshares() != 0 {
		t.Errorf("LH's count has %d seats and BA asked LH %d times; want 0 and 0", counted(lh, "LH960"), ba.Codeshares())
	}
	s.endLoad(map[string]bool{"LH": true})
	if lh.Loading() {
		t.Fatal("LH loads after its book is in")
	}
	if !askSeats(ctx, t, s, "LH", "0960", 1) {
		t.Error("1 seat on LH0960 was not confirmed when the book was in")
	}
}

// whileLoaded is a book that calls a function at the first batch of
// records that a fill writes into it.
type whileLoaded struct {
	store.Store
	once sync.Once
	then func()
}

func (w *whileLoaded) LoadPNRs(ctx context.Context, recs []*pnr.PNR, actor string) error {
	w.once.Do(w.then)
	return w.Store.LoadPNRs(ctx, recs, actor)
}

// filledShare is a world of 15 flights, each with 10 seats, with LH0960
// that BA sells as BA5200, whose books are written at the start of the day
// and at midnight. Each flight is on time.
func filledShare(ctx context.Context, t *testing.T) *Sim {
	t.Helper()
	_, m, _ := rerouteWorld(t)
	for i := range m.Flights {
		m.Flights[i].Seats = 10
	}
	m.Flights = append(m.Flights, lhShared)
	s, err := Boot(ctx, m, Options{GDSCount: 1, Fill: 0.8, FillSeed: 3, IROPSInterval: time.Hour, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	s.DSP = nil
	// Each flight flies on time, whatever the day drew: the tests sell
	// seats on LH0960, and a flight that the day cancelled sells none.
	for _, fs := range s.Flights {
		for _, f := range fs {
			flies(s, f)
		}
	}
	return s
}

// soldInTheFill has the distribution system ask LH for the 10 seats of
// LH0960 at the moment that the fill writes the first batch of LH's book,
// and gives what the system was told.
func soldInTheFill(ctx context.Context, t *testing.T, s *Sim) (asked, confirmed *atomic.Bool) {
	t.Helper()
	lh := s.Tenants["LH"]
	asked, confirmed = &atomic.Bool{}, &atomic.Bool{}
	lh.Store = &whileLoaded{Store: lh.Store, then: func() {
		if !lh.Loading() {
			t.Error("the fill writes LH's book, and LH does not say that its book is being written")
		}
		confirmed.Store(askSeats(ctx, t, s, "LH", "0960", 10))
		asked.Store(true)
	}}
	return asked, confirmed
}

// afterTheFill checks LH0960 when the book is in: the cabin has 10 seats,
// and the 10 that were asked for while the fill wrote are not in it.
func afterTheFill(ctx context.Context, t *testing.T, s *Sim, asked, confirmed *atomic.Bool) {
	t.Helper()
	lh := s.Tenants["LH"]
	if !asked.Load() {
		t.Fatal("the fill wrote no booking into LH's book")
	}
	if confirmed.Load() {
		t.Error("10 seats on LH0960 were confirmed while the fill wrote LH's book: the count did not have the book")
	}
	count, book := counted(lh, "LH960"), inBook(ctx, t, lh, "0960")
	if count != book || count > 10 {
		t.Errorf("LH's count has %d seats on LH0960 and its book has %d; want the same, and no more than the 10 seats", count, book)
	}
	v := s.Invariants()
	if l := cabinLaw(t, v); len(v.Oversold) != 0 || l.Breaches != 0 {
		t.Errorf("%d cabins are over their seats (%s) and law L14 has %d breaches (%+v); want none", len(v.Oversold), fmt.Sprint(v.Oversold), l.Breaches, l.First)
	}
	// The cabin sells to its 10 seats, and no more.
	if room := 10 - count; room > 0 && !askSeats(ctx, t, s, "LH", "0960", room) {
		t.Errorf("%d seats on LH0960, with %d of 10 sold, were not confirmed", room, count)
	}
	if askSeats(ctx, t, s, "LH", "0960", 1) {
		t.Error("seat 11 of 10 on LH0960 was confirmed")
	}
}

// A sale while the first day's books are written is refused: the count
// does not have the book.
//
// LH0960 has 10 seats. While the fill writes LH's book the distribution
// system asks for the 10 seats, and LH refuses. When the books are in,
// LH's count is its book, the cabin sells to its 10 seats, and seat 11 is
// refused.
//
// Until 31 December 2026 LH confirmed the 10 seats against a count of 0,
// and the bookings of the fill came on top: the first day began with
// cabins sold over their authorised capacity.
func TestASaleWhileTheFirstDaysBooksAreWrittenIsRefused(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s := filledShare(ctx, t)
	s.clock.Sync(time.Now(), 5*60, 0)
	asked, confirmed := soldInTheFill(ctx, t, s)
	go s.FlyDay(ctx)
	within(t, "the first day's books were not written", func() bool { return asked.Load() && !s.Tenants["LH"].Loading() })
	afterTheFill(ctx, t, s, asked, confirmed)
}

// A sale while the new day's books are written at midnight is refused,
// and the count that is made then has each seat of the book.
func TestASaleWhileTheBooksAreWrittenAtMidnightIsRefused(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s := filledShare(ctx, t)
	s.clock.Sync(time.Now(), 0, 0)
	asked, confirmed := soldInTheFill(ctx, t, s)
	if s.wrapDay(ctx) {
		t.Fatal("the world ended at midnight")
	}
	within(t, "the new day's books were not written", func() bool {
		_, held := s.Held()
		return asked.Load() && !held && !s.Tenants["LH"].Loading()
	})
	afterTheFill(ctx, t, s, asked, confirmed)
}

// The lever of a class passes on the refusal of the inventory.
//
// LH0960 has 10 seats in cabin Y. The lever closes class Y with the word
// C: a request for 1 seat is refused. The word OPEN is no status: the
// inventory refuses it, the lever answers with that refusal, and the
// class is closed as before. A request code, NN, is refused the same way.
// With no status the class is back on the ladder, and 4 seats are sold.
//
// The status KK forces the class open, to the capacity of its cabin and
// not past it: 6 more seats are confirmed, which makes 10 of 10, and seat
// 11 is refused.
//
// Until 31 December 2026 the lever did not read the answer of the
// inventory, and had a rule of its own for the words.
func TestTheLeverOfAClassPassesOnTheRefusalOfTheInventory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s, _ := bootRerouteWorldIn(ctx, t, time.Hour, "", lhShared)
	lh := s.Tenants["LH"]
	lever := func(status string) (string, error) {
		return (seatWorld{s}).Act(ctx, "LH", airline.Action{Kind: "class", Flight: "LH0960", Board: "XAA", Class: "Y", Status: status})
	}
	if said, err := lever("C"); err != nil || said != "Y forced UC on LH0960" {
		t.Fatalf("the lever with C answered %q, %v; want the class forced to UC", said, err)
	}
	if askSeats(ctx, t, s, "LH", "0960", 1) {
		t.Error("1 seat in a class that is closed was confirmed")
	}
	for _, word := range []string{"open", "NN"} {
		_, err := lever(word)
		want := fmt.Sprintf("class Y of LH0960 keeps the status that it had: inventory: %q is not an answer to a request", strings.ToUpper(word))
		if err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("the lever with %q answered %v; want the refusal of the inventory: %s", word, err, want)
		}
		if askSeats(ctx, t, s, "LH", "0960", 1) {
			t.Errorf("after the refused word %q the closed class sold a seat", word)
		}
	}
	if said, err := lever(""); err != nil || said != "Y back on the ladder" {
		t.Fatalf("the lever with no status answered %q, %v", said, err)
	}
	if !askSeats(ctx, t, s, "LH", "0960", 4) {
		t.Fatal("4 seats of 10 were not confirmed with the class back on the ladder")
	}
	if said, err := lever("KK"); err != nil || said != "Y forced KK on LH0960" {
		t.Fatalf("the lever with KK answered %q, %v", said, err)
	}
	if !askSeats(ctx, t, s, "LH", "0960", 6) {
		t.Error("6 seats, which make 10 of 10, were not confirmed in a class that is forced open")
	}
	if askSeats(ctx, t, s, "LH", "0960", 1) {
		t.Error("seat 11 of 10 was confirmed in a class that is forced open")
	}
	if counted(lh, "LH960") != 10 {
		t.Errorf("LH's count has %d seats; want 10", counted(lh, "LH960"))
	}
}

// The books of a cabin are over its count only when they are over the
// count before the read and the count after it.
//
// The count had 6 seats, 1 was given back while the books were read, and
// the books still have 6: 5 are held against the count of 5, no breach.
// The count had 5 seats, 1 was sold while the books were read, and the
// books have it: 6 against 6. The count had 5 and has 5, and the books
// have 6: 6 against 5, the count is 1 short. Books under the count are
// the business of law L13: 4 against 5.
func TestTheBooksAreHeldAgainstTheCountBeforeAndAfterTheRead(t *testing.T) {
	for _, c := range []struct{ before, after, books, want int }{
		{6, 5, 6, 5},
		{5, 6, 6, 6},
		{5, 5, 6, 6},
		{5, 5, 4, 4},
		{0, 5, 7, 7},
	} {
		if got := booksAgainst(c.before, c.after, c.books); got != c.want {
			t.Errorf("a count of %d before and %d after, with %d seats in the books: %d are held against the count; want %d", c.before, c.after, c.books, got, c.want)
		}
	}
}

// Revenue management changes the cabins of a flight that is on sale, each
// lever with a move of the cabin, and no cabin of a flight that is
// cancelled. A flight that is put back has its cabins as they were.
//
// LH0960 has 10 seats in cabin Y. The most that a cabin of 10 seats is
// authorised to hold is 12: the seats and a fifth of them. A seat of
// revenue management closes class Y, holds the class at 5 bookings and
// holds the cabin at 12. Each lever answers with its move of the cabin. A
// hold of 13 is refused for the class and for the cabin, and so is a hold
// of 100,000 for the class: the cabin keeps 12 and the class 5.
//
// LH cancels the flight. Each of the 4 levers is refused: the cabin is
// cancelled, and the reason has the state of the flight. LH puts the
// flight back. The cabin is at 12, the class is at 5 and is closed, as
// the seat left them: 1 seat is refused. The seat lifts the holds: the
// cabin has its 10 seats, and 1 seat is confirmed. A status that was
// lifted, or that the seat took back, does not come back when the flight
// is cancelled and put back again.
//
// Until 31 December 2026 the 4 levers answered "done" for a cancelled
// flight, a class took a hold of 100,000 bookings, and a class that a
// seat had closed was open after its flight was put back.
func TestRevenueManagementChangesNoCabinOfACancelledFlight(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s, _ := bootRerouteWorldIn(ctx, t, time.Hour, "", lhShared)
	lh, w := s.Tenants["LH"], seatWorld{s}
	wire := strings.ToUpper(s.BookingDate.Format("02Jan"))
	// lever pulls a lever of LH on LH0960, and gives its answer and the
	// moves that the world told the seat.
	lever := func(kind, class, status string, count int) (string, []airline.Move, error) {
		c, moves := airline.Collect(ctx)
		said, err := w.Act(c, "LH", airline.Action{Kind: kind, Flight: "LH0960", Board: "XAA", Class: class, Status: status, Count: count})
		return said, moves(), err
	}
	// cabin is the capacity of cabin Y and whether a seat holds it, and
	// the limit of class Y and whether a seat holds it.
	cabin := func() (limit int, held bool, class int, classHeld bool) {
		cabins, _ := lh.Inventory.Departure("LH", "0960", wire, "XAA")
		for _, c := range cabins {
			if c.Compartment != "Y" {
				continue
			}
			limit, held = c.Limit, c.LimitHeld
			for _, cl := range c.Classes {
				if cl.Class == "Y" {
					class, classHeld = cl.Authorized, cl.Held
				}
			}
		}
		return
	}
	moved := func(what string, moves []airline.Move, err error, on laws.Event) {
		t.Helper()
		if err != nil || len(moves) != 1 || moves[0].Class != string(laws.ClassCabin) || moves[0].Subject != "LH0960 from XAA" || moves[0].On != string(on) || moves[0].Was != "on sale" || moves[0].Is != "on sale" {
			t.Errorf("%s: %v with the moves %+v; want 1 move of the cabin of LH0960 from XAA, %q", what, err, moves, on)
		}
	}
	_, moves, err := lever("class", "Y", "C", 0)
	moved("the class is closed", moves, err, laws.CabinForce)
	_, moves, err = lever("authorize", "Y", "", 5)
	moved("the class is held at 5", moves, err, laws.CabinHoldClass)
	_, moves, err = lever("capacity", "Y", "", 12)
	moved("the cabin is held at 12", moves, err, laws.CabinAuthorize)
	for _, c := range []struct {
		kind  string
		count int
		want  string
	}{
		{"capacity", 13, "cabin Y of LH0960 has 10 seats: a limit of 13 is more than a fifth over them"},
		{"authorize", 13, "class Y of LH0960 sells from a cabin of 10 seats: a limit of 13 is more than a fifth over them"},
		{"authorize", 100000, "class Y of LH0960 sells from a cabin of 10 seats: a limit of 100000 is more than a fifth over them"},
	} {
		if said, moves, err := lever(c.kind, "Y", "", c.count); err == nil || err.Error() != c.want || len(moves) != 0 {
			t.Errorf("%s with %d answered %q, %v, with the moves %+v; want the refusal %q and no move", c.kind, c.count, said, err, moves, c.want)
		}
	}
	if limit, held, class, classHeld := cabin(); limit != 12 || !held || class != 5 || !classHeld {
		t.Fatalf("the cabin may hold %d (held: %v) and the class %d (held: %v); want 12 and 5, each held", limit, held, class, classHeld)
	}

	if _, err := w.Act(ctx, "LH", airline.Action{Kind: "cancel", Flight: "LH0960", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		kind, status string
		count        int
		on           laws.Event
	}{
		{"class", "", 0, laws.CabinForce},
		{"authorize", "", 9, laws.CabinHoldClass},
		{"capacity", "", 10, laws.CabinAuthorize},
		{"lift", "", 0, laws.CabinLift},
	} {
		said, moves, err := lever(c.kind, "Y", c.status, c.count)
		var r *laws.Refusal
		if !errors.As(err, &r) || r.Class != laws.ClassCabin || r.Is != laws.CabinCancelled || r.Asked != c.on || !strings.HasPrefix(r.Why, "the flight is cancelled") || len(moves) != 0 {
			t.Errorf("%s on the cancelled flight answered %q, %v, with the moves %+v; want the refusal of %q by a cancelled cabin", c.kind, said, err, moves, c.on)
		}
	}
	if _, err := w.Act(ctx, "LH", airline.Action{Kind: "reinstate", Flight: "LH0960", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	if limit, held, class, classHeld := cabin(); limit != 12 || !held || class != 5 || !classHeld {
		t.Errorf("after the flight is put back the cabin may hold %d (held: %v) and the class %d (held: %v); want 12 and 5, each held, as they were", limit, held, class, classHeld)
	}
	if askSeats(ctx, t, s, "LH", "0960", 1) {
		t.Error("a class that a seat closed sold a seat after its flight was put back")
	}
	_, moves, err = lever("lift", "", "", 0)
	moved("the holds are lifted", moves, err, laws.CabinLift)
	if limit, held, _, classHeld := cabin(); limit != 10 || held || classHeld {
		t.Errorf("after the lift the cabin may hold %d (held: %v), and the class is held: %v; want its 10 seats and no hold", limit, held, classHeld)
	}
	if !askSeats(ctx, t, s, "LH", "0960", 1) {
		t.Error("1 seat of 10 was not confirmed after the holds were lifted")
	}
	// The carrier does not remember a status that was lifted, or one
	// that the seat took back: the flight is cancelled and put back 2
	// more times, and class Y sells each time.
	again := func(what string) {
		t.Helper()
		for _, kind := range []string{"cancel", "reinstate"} {
			if _, err := w.Act(ctx, "LH", airline.Action{Kind: kind, Flight: "LH0960", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
				t.Fatal(err)
			}
		}
		if !askSeats(ctx, t, s, "LH", "0960", 1) {
			t.Errorf("%s, and the class sold no seat after its flight was put back", what)
		}
	}
	again("the holds were lifted")
	for _, status := range []string{"C", ""} {
		if _, _, err := lever("class", "Y", status, 0); err != nil {
			t.Fatal(err)
		}
	}
	again("the seat closed the class and gave it back to the ladder")
	// While LH's book is written, and after the flight has left at 14:00,
	// the cabin takes no move of revenue management.
	refused := func(what string, is laws.State) {
		t.Helper()
		_, moves, err := lever("class", "Y", "C", 0)
		var r *laws.Refusal
		if !errors.As(err, &r) || r.Is != is || r.Asked != laws.CabinForce || len(moves) != 0 {
			t.Errorf("%s: the lever answered %v with the moves %+v; want the refusal of a cabin that is %s", what, err, moves, is)
		}
	}
	lh.BeginLoad()
	refused("LH's book is written", laws.CabinLoading)
	lh.EndLoad()
	s.clock.Sync(time.Now(), 15*60, 0)
	refused("the flight has left", laws.CabinClosed)
}
