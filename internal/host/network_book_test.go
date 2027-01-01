package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/inventory"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// countedBook is a book in memory that counts its reads of the whole book
// and its reads of 1 day.
type countedBook struct {
	*store.Mem
	whole, days int
	// fails is the error of each read of a day, when it is not nil.
	fails error
}

func (c *countedBook) ListPNRs(ctx context.Context, limit int) ([]*pnr.PNR, error) {
	c.whole++
	return c.Mem.ListPNRs(ctx, limit)
}

func (c *countedBook) PNRsOnDate(ctx context.Context, carrier, wire string, fn func(*pnr.PNR) error) error {
	c.days++
	if c.fails != nil {
		return c.fails
	}
	return c.Mem.PNRsOnDate(ctx, carrier, wire, fn)
}

// wholeBookOnly is a store that cannot read 1 day: it has the methods of
// store.Store and no other.
type wholeBookOnly struct{ store.Store }

// twoDayTenant is a carrier with a feeder of 150 seats into a trunk of 6
// seats, and a book of 70 records: 30 connecting trips on 26 November, each
// at a fare of its own, and 40 on 27 November.
//
// A tenant that is made with fill false reads a book that has its records.
func twoDayTenant(t *testing.T, book store.Store, fill bool) *Tenant {
	t.Helper()
	ctx := context.Background()
	m := &world.Manifest{
		Carriers: []world.Carrier{{Designator: "BA", Hub: "LHR", TTYAddress: "LONRMBA"}},
		Flights: []world.Flight{
			{Carrier: "BA", Number: "1390", From: "MAN", To: "LHR", DepMin: 700, ArrMin: 760, KM: 250},
			{Carrier: "BA", Number: "0117", From: "LHR", To: "JFK", DepMin: 800, ArrMin: 1300, KM: 5550},
		},
	}
	capacity := func(carrier, flightNum, wireDate, board string) (map[string]int, bool) {
		switch board {
		case "MAN":
			return map[string]int{"Y": 150}, true
		case "LHR":
			return map[string]int{"Y": 6}, true
		}
		return nil, false
	}
	for i := 0; fill && i < 70; i++ {
		wire := "26NOV"
		if i >= 30 {
			wire = "27NOV"
		}
		// The fares are not round figures: 1/3 of a cent has no exact
		// float, and a sum of them depends on its order.
		first, second := int64(5000+i*37), int64(15000+i*101)
		rec := &pnr.PNR{RecordLocator: fmt.Sprintf("CNX%03d", i), Status: pnr.StatusTicketed,
			Passengers: []pnr.Passenger{{Ref: 1, Surname: "THRU", Given: "A"}, {Ref: 2, Surname: "THRU", Given: "B"}, {Ref: 3, Surname: "THRU", Given: "C"}},
			Segments: []pnr.Segment{
				{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "1390", WireDate: wire, Board: "MAN", Off: "LHR", Class: "M", Status: "HK", Seats: 3},
				{Ref: 2, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0117", WireDate: wire, Board: "LHR", Off: "JFK", Class: "M", Status: "HK", Seats: 3}},
			Pricing: &pnr.Pricing{Currency: "USD", Base: first + second, Total: first + second, Passengers: []pnr.PassengerPricing{{Ref: 1, Segments: []int64{first, second}}}}}
		if err := book.CreatePNR(ctx, rec, nil); err != nil {
			t.Fatal(err)
		}
	}
	return &Tenant{Carrier: m.Carriers[0], Store: book, Inventory: inventory.New("BA", capacity), flights: m.Flights, capacity: capacity,
		tariff: tariff.FromManifest(m), dayPos: func() float64 { return 600 }, bookingDate: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), net: &networkRM{},
		log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

// The programme reads the book of its day and not the whole book. The
// book has 70 records, 30 of them on 26 November. A solve for that day
// reads the day 1 time and the whole book 0 times. It gets the 30 records,
// in the order in which the whole book gives them: the newest first. The
// prices of the 2 legs are the prices that a solve from the whole book
// gives, to the last bit.
func TestTheNetworkProgrammeReadsTheBookOfItsDay(t *testing.T) {
	ctx := context.Background()
	book := &countedBook{Mem: store.NewMem()}
	tn := twoDayTenant(t, book, true)

	day, err := tn.bookOfDay(ctx, "26NOV")
	if err != nil {
		t.Fatal(err)
	}
	all, err := book.Mem.ListPNRs(ctx, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, rec := range all {
		if rec.Segments[0].WireDate == "26NOV" {
			want = append(want, rec.ID)
		}
	}
	if len(all) != 70 || len(want) != 30 || len(day) != 30 {
		t.Fatalf("the book has %d records, %d of them on the day, and the read of the day gave %d: want 70, 30 and 30", len(all), len(want), len(day))
	}
	for i, rec := range day {
		if rec.ID != want[i] {
			t.Fatalf("record %d of the day is %s, and the whole book gives %s there", i, rec.ID, want[i])
		}
	}
	if day[0].ID <= day[29].ID {
		t.Errorf("the day comes with the oldest record first: %s then %s", day[0].ID, day[29].ID)
	}

	book.whole, book.days = 0, 0
	if err := tn.solveNetwork(ctx); err != nil {
		t.Fatal(err)
	}
	if book.whole != 0 || book.days != 1 {
		t.Errorf("a solve read the whole book %d times and a day %d times, want 0 and 1", book.whole, book.days)
	}

	// The same book behind a store that cannot read 1 day.
	old := twoDayTenant(t, wholeBookOnly{book.Mem}, false)
	if err := old.solveNetwork(ctx); err != nil {
		t.Fatal(err)
	}
	for _, leg := range []struct{ number, board string }{{"0117", "LHR"}, {"1390", "MAN"}} {
		got, ok := tn.BidPrice("BA", leg.number, "26NOV", leg.board, "Y")
		was, wasOK := old.BidPrice("BA", leg.number, "26NOV", leg.board, "Y")
		if !ok || !wasOK || got != was {
			t.Errorf("BA%s: the price from the book of the day is %v (%v), and from the whole book %v (%v)", leg.number, got, ok, was, wasOK)
		}
	}
	if trunk, _ := tn.BidPrice("BA", "0117", "26NOV", "LHR", "Y"); trunk <= 0 {
		t.Errorf("the trunk of 6 seats with 90 passengers has no price: %v", trunk)
	}
	if got, want := tn.Network(), old.Network(); got.Hubs != want.Hubs || got.Legs != want.Legs || got.Products != want.Products || got.Hubs != 1 {
		t.Errorf("the programme from the day is %+v, and from the whole book %+v", got, want)
	}
}

// A solve whose read of the day fails is an error, and it changes no
// price. The programme does not solve on a part of the day: a trunk with
// no connecting trip would have a price of 0 and sell its last seat at the
// lowest fare.
func TestASolveWhoseReadOfTheDayFailsKeepsThePrices(t *testing.T) {
	ctx := context.Background()
	book := &countedBook{Mem: store.NewMem()}
	tn := twoDayTenant(t, book, true)
	if err := tn.solveNetwork(ctx); err != nil {
		t.Fatal(err)
	}
	before, ok := tn.BidPrice("BA", "0117", "26NOV", "LHR", "Y")
	if !ok || before <= 0 {
		t.Fatalf("the trunk has no price before the read fails: %v %v", before, ok)
	}
	down := errors.New("the database is down")
	book.fails = down
	if err := tn.solveNetwork(ctx); !errors.Is(err, down) {
		t.Errorf("a solve whose read failed gave the error %v, want the error of the read", err)
	}
	if after, ok := tn.BidPrice("BA", "0117", "26NOV", "LHR", "Y"); !ok || after != before {
		t.Errorf("the price of the trunk was %v, and after a read that failed it is %v (%v)", before, after, ok)
	}
}
