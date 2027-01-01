package laws

import (
	"errors"
	"strings"
	"testing"
)

// The table of a cabin, move by move. A cabin begins while its book is
// written. It is on sale when the count has the book, it sells and takes
// seats back while it is on sale, and it ends when the flight has left.
func TestTheMovesOfACabin(t *testing.T) {
	if err := CabinSeats.Sound(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		from State
		on   Event
		to   State
	}{
		{CabinLoading, CabinOpen, CabinOnSale},
		{CabinOnSale, CabinSell, CabinOnSale},
		{CabinOnSale, CabinGiveBack, CabinOnSale},
		{CabinOnSale, CabinAuthorize, CabinOnSale},
		{CabinOnSale, CabinHoldClass, CabinOnSale},
		{CabinOnSale, CabinForce, CabinOnSale},
		{CabinOnSale, CabinLift, CabinOnSale},
		{CabinOnSale, CabinChange, CabinOnSale},
		{CabinOnSale, CabinLoad, CabinLoading},
		{CabinOnSale, CabinClose, CabinClosed},
		{CabinOnSale, CabinCancel, CabinCancelled},
		{CabinCancelled, CabinGiveBack, CabinCancelled},
		{CabinCancelled, CabinReinstate, CabinOnSale},
		{CabinCancelled, CabinLoad, CabinLoading},
		{CabinClosed, CabinGiveBack, CabinClosed},
		{CabinClosed, CabinLoad, CabinLoading},
	} {
		if to, err := CabinSeats.Next("a cabin", c.from, c.on); err != nil || to != c.to {
			t.Errorf("from %s on %s: %s, %v; want %s", c.from, c.on, to, err, c.to)
		}
	}
	if n := len(CabinSeats.Moves); n != 16 {
		t.Errorf("the table has %d moves, and the test names 16", n)
	}
	// Revenue management changes no cabin that is not on sale: not while
	// the book is written, not after the flight has left, and not while
	// the flight is cancelled.
	for _, from := range []State{CabinLoading, CabinClosed, CabinCancelled} {
		for _, on := range []Event{CabinAuthorize, CabinHoldClass, CabinForce, CabinLift} {
			var r *Refusal
			if _, err := CabinSeats.Next("a cabin", from, on); !errors.As(err, &r) || r.Is != from || r.Asked != on {
				t.Errorf("%s from %s: %v; want a refusal", on, from, err)
			}
		}
	}
	// A cabin of 180 seats is authorised to hold 216 at the most, and a
	// cabin of 64 seats 76: the seats and a fifth of them, less a part of
	// a seat.
	if CabinMost(180) != 216 || CabinMost(64) != 76 || CabinMost(10) != 12 {
		t.Errorf("the most of 180, 64 and 10 seats: %d, %d and %d; want 216, 76 and 12", CabinMost(180), CabinMost(64), CabinMost(10))
	}
	// No sale while the book is written, after the flight has left, or
	// when the flight is cancelled.
	for _, from := range []State{CabinLoading, CabinClosed, CabinCancelled} {
		var r *Refusal
		if _, err := CabinSeats.Next("a cabin", from, CabinSell); !errors.As(err, &r) || r.Is != from || r.Asked != CabinSell {
			t.Errorf("a sale from %s: %v; want a refusal", from, err)
		}
	}
}

// A sale is made while the seats that are sold, with the seats of the
// request, are not over the authorised capacity.
//
// The cabin has 64 seats and 68 are authorised. With 67 sold, 1 seat is
// sold: 68 of 68. With 68 sold, 1 seat is refused, and the refusal has
// the 3 figures. With 66 sold, 3 seats are refused and 2 are sold. The
// capacity is then put at 60, under the 68 that are sold: the cabin has
// room for none, and it breaks no law. While its book is written the
// cabin sells nothing, with room or without.
func TestACabinSellsToItsAuthorisedCapacity(t *testing.T) {
	c := CabinCount{Flight: "UA3397", Board: "LAX", Cabin: "Y", State: CabinOnSale, Seats: 64, Authorized: 68, Sold: 67, InBooks: -1}
	made, err := c.Sell(1)
	if err != nil || made.Class != ClassCabin || made.On != CabinSell || made.Is != CabinOnSale || !strings.Contains(made.What, "68 of 68") {
		t.Errorf("seat 68 of 68: %+v, %v; want the move sell, with 68 of 68", made, err)
	}
	c.Sold = 68
	var r *Refusal
	if _, err := c.Sell(1); !errors.As(err, &r) || r.Subject != "UA3397 from LAX, cabin Y" || !strings.Contains(r.Why, "64 seats, 68 are authorised and 68 are sold") {
		t.Errorf("seat 69 of 68: %v; want a refusal with 64 seats, 68 authorised and 68 sold", err)
	}
	c.Sold = 66
	if _, err := c.Sell(3); err == nil {
		t.Error("3 seats with 66 sold of 68 were sold; want a refusal")
	}
	if _, err := c.Sell(2); err != nil {
		t.Errorf("2 seats with 66 sold of 68: %v; want the move", err)
	}
	c.Sold, c.Authorized, c.Most = 68, 60, 68
	if c.Room() != 0 {
		t.Errorf("with 68 sold and 60 authorised the cabin has room for %d; want 0", c.Room())
	}
	if b := c.Breaks(); len(b) != 0 {
		t.Errorf("a cabin whose capacity was put under its seats sold breaks %v; want no law: it was authorised to hold 68 when it sold", b)
	}
	c = CabinCount{Flight: "UA3397", Board: "LAX", Cabin: "Y", State: CabinLoading, Seats: 64, Authorized: 68, InBooks: -1}
	// The table has 1 move from loading: the cabin opens. No party asks
	// that move, so the refusal lists no command.
	if _, err := c.Sell(1); !errors.As(err, &r) || r.Is != CabinLoading || len(r.Can) != 0 {
		t.Errorf("a sale while the book is written: %v; want a refusal that says the cabin is loading, with no command", err)
	}
	if events := CabinSeats.Can(CabinLoading); len(events) != 1 || events[0] != CabinOpen {
		t.Errorf("a cabin that is loading has the events %v; want open and no other", events)
	}
}

// The invariants of a cabin (L14), each with a count that breaks it.
//
//   - 73 sold in 64 seats with 68 authorised, and never more: 1 breach. The
//     same count is no breach when the cabin was authorised to hold 73 at
//     a sale, and none when a smaller aircraft took the flight.
//   - A partner's count holds 12 seats of the cabin under its own number:
//     1 breach. A count of the partner with 0 seats is none.
//   - The books hold 70 seats and the count has 68: 2 seats are in no
//     count, 1 breach. Books with 60 seats are the law of the bookings,
//     not this one, and books that were not read break nothing.
func TestTheInvariantsOfACabin(t *testing.T) {
	base := CabinCount{Flight: "UA3397", Board: "LAX", Cabin: "Y", State: CabinOnSale, Seats: 64, Authorized: 68, Sold: 68, InBooks: -1}
	for _, c := range []struct {
		name  string
		count func(CabinCount) CabinCount
		want  string
	}{
		{"at its capacity", func(c CabinCount) CabinCount { return c }, ""},
		{"sold over each capacity", func(c CabinCount) CabinCount { c.Sold = 73; return c }, "73 seats are sold, and the cabin was never authorised to hold more than 68"},
		{"sold under the most that was authorised", func(c CabinCount) CabinCount { c.Sold, c.Most = 73, 73; return c }, ""},
		{"a smaller aircraft", func(c CabinCount) CabinCount { c.Sold, c.Downgauged = 73, true; return c }, ""},
		{"a partner's count", func(c CabinCount) CabinCount { c.Others = map[string]int{"AC5412": 12}; return c }, "a second count holds 12 seats of the cabin, under the number AC5412"},
		{"a partner's count of 0", func(c CabinCount) CabinCount { c.Others = map[string]int{"AC5412": 0}; return c }, ""},
		{"a seat of the books in no count", func(c CabinCount) CabinCount { c.InBooks = 70; return c }, "the books hold 70 seats of the cabin and the count has 68: the count is 2 short"},
		{"a seat of the count with no booking", func(c CabinCount) CabinCount { c.InBooks = 60; return c }, ""},
	} {
		got := c.count(base).Breaks()
		switch {
		case c.want == "" && len(got) != 0:
			t.Errorf("%s: %v; want no breach", c.name, got)
		case c.want != "" && (len(got) != 1 || got[0].Law != Cabin || got[0].Subject != "UA3397 from LAX, cabin Y" || !strings.Contains(got[0].Text, c.want)):
			t.Errorf("%s: %v; want 1 breach of L14 that says %q", c.name, got, c.want)
		}
	}
}
