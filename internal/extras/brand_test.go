package extras

import (
	"testing"
)

// stranger is a number of a passenger of a carrier who has no standing,
// takes no seat with more legroom, and would pay for boarding first or
// not, as asked. The numbers are found by the menu's own draws, so each
// passenger of the tests below is known.
func stranger(t *testing.T, m *Menu, priority bool) uint64 {
	t.Helper()
	for u := uint64(1); u < 200000; u++ {
		if draw(u, 1) >= m.elite+m.member && draw(u, 4) >= m.legroom && draw(u, 2) < m.prepaid && (draw(u, 6) < m.priority) == priority {
			return u
		}
	}
	t.Fatal("no such passenger in 200,000")
	return 0
}

func paid(sales []Sale, code string) (cents int64, units int) {
	for _, s := range sales {
		if s.Code == code {
			cents += s.Cents
			units += s.Units
		}
	}
	return
}

// What a brand includes is not sold to its passenger, and what it does
// not include is. The passenger flies United's main cabin for 1,500 km,
// has no standing with the carrier, checks 2 bags and pays in advance:
// 45.00 for the first bag and 55.00 for the second, and 22.00 for a seat
// on a fare that has none.
//
//   - With no brand, in class K: the 2 bags are 100.00, and no seat is
//     sold, because the fare has one.
//   - On a brand with no seat, when the booking asked for a seat: the
//     seat is 22.00. When it did not ask: nothing.
//   - On a brand with a seat, when the booking asked for one: nothing.
//   - On a brand with 1 bag in its price: the second bag alone, 55.00.
//     With 2 bags in its price: no bag is sold.
func TestWhatABrandIncludesIsNotSold(t *testing.T) {
	ua := For("UA")
	u := stranger(t, ua, false)
	base := Passenger{Class: "K", Cabin: "Y", KM: 1500, Minutes: 190, Bags: 2}
	zero, one, two := 0, 1, 2
	for _, c := range []struct {
		what       string
		p          func(Passenger) Passenger
		bags, seat int64
	}{
		{"no brand", func(p Passenger) Passenger { return p }, 10000, 0},
		{"no seat, asked", func(p Passenger) Passenger { p.Branded, p.NoSeat, p.SeatAsked = true, true, true; return p }, 10000, 2200},
		{"no seat, not asked", func(p Passenger) Passenger { p.Branded, p.NoSeat = true, true; return p }, 10000, 0},
		{"a seat, asked", func(p Passenger) Passenger { p.Branded, p.SeatAsked = true, true; return p }, 10000, 0},
		{"no bag in the price", func(p Passenger) Passenger { p.Branded, p.FreeBags = true, &zero; return p }, 10000, 0},
		{"1 bag in the price", func(p Passenger) Passenger { p.Branded, p.FreeBags = true, &one; return p }, 5500, 0},
		{"2 bags in the price", func(p Passenger) Passenger { p.Branded, p.FreeBags = true, &two; return p }, 0, 0},
		// The bag in the price is a bag: it is not the seat.
		{"1 bag in the price and no seat, asked", func(p Passenger) Passenger {
			p.Branded, p.FreeBags, p.NoSeat, p.SeatAsked = true, &one, true, true
			return p
		}, 5500, 2200},
	} {
		sales := ua.Buy(c.p(base), u)
		if bags, _ := paid(sales, Bag); bags != c.bags {
			t.Errorf("%s: the bags cost %d cents, want %d", c.what, bags, c.bags)
		}
		if seat, _ := paid(sales, Seat); seat != c.seat {
			t.Errorf("%s: the seat cost %d cents, want %d", c.what, seat, c.seat)
		}
	}
}

// Spirit sells each plain seat, on each fare, for 22.00. When a model
// gives Spirit a ladder, a brand with a seat has the seat in its price,
// and a passenger who asked for one pays nothing. On a brand with no
// seat the same passenger pays the 22.00.
func TestABrandWithASeatWhereEachSeatIsSold(t *testing.T) {
	nk := For("NK")
	u := stranger(t, nk, false)
	with := Passenger{Class: "K", Cabin: "Y", KM: 1500, Minutes: 190, Branded: true, SeatAsked: true}
	without := with
	without.NoSeat = true
	if got, n := paid(nk.Buy(with, u), Seat); got != 0 || n != 0 {
		t.Errorf("a brand with a seat sold %d seats for %d cents", n, got)
	}
	if got, n := paid(nk.Buy(without, u), Seat); got != 2200 || n != 1 {
		t.Errorf("a brand with no seat sold %d seats for %d cents, want 1 for 2200", n, got)
	}
}

// A long international flight of United has the first bag in the fare.
// A fare with no brand in class K has it, and so has a brand that leaves
// the price list to say. A brand with no bag in its price does not: its
// passenger pays 45.00 for the first bag, in advance. A passenger with 1
// bag then pays nothing on the first 2 fares and 45.00 on the third.
func TestABrandWithNoBagPaysWhereTheFareHasOne(t *testing.T) {
	ua := For("UA")
	u := stranger(t, ua, false)
	zero := 0
	long := Passenger{Class: "K", Cabin: "Y", KM: 6000, Minutes: 480, International: true, Bags: 1}
	branded, bare := long, long
	branded.Branded = true
	bare.Branded, bare.FreeBags = true, &zero
	for what, c := range map[string]struct {
		p    Passenger
		want int64
	}{"no brand": {long, 0}, "a brand that says nothing of bags": {branded, 0}, "a brand with no bag": {bare, 4500}} {
		if got, _ := paid(ua.Buy(c.p, u), Bag); got != c.want {
			t.Errorf("%s: the bag cost %d cents, want %d", what, got, c.want)
		}
	}
}

// A passenger who would pay 24.00 for boarding first pays nothing for it
// on a brand that includes it.
func TestABrandWithPriorityIncludesIt(t *testing.T) {
	ua := For("UA")
	u := stranger(t, ua, true)
	who := Passenger{Class: "K", Cabin: "Y", KM: 1500, Minutes: 190}
	if got, _ := paid(ua.Buy(who, u), Priority); got != 2400 {
		t.Fatalf("the passenger paid %d cents for boarding first, want 2400", got)
	}
	who.Branded, who.Priority = true, true
	if got, _ := paid(ua.Buy(who, u), Priority); got != 0 {
		t.Errorf("the passenger paid %d cents for boarding first on a brand that includes it", got)
	}
}

// A fare with no brand is sold with no seat in the classes N and S, as
// before the brands: 45 in 100 of its passengers pay 22.00 for one.
func TestAFareWithNoBrandKeepsItsClasses(t *testing.T) {
	ua := For("UA")
	n, k := 0, 0
	for u := uint64(1); u <= 4000; u++ {
		if draw(u, 4) < ua.legroom {
			continue
		}
		if c, _ := paid(ua.Buy(Passenger{Class: "N", Cabin: "Y", KM: 1500, Minutes: 190}, u), Seat); c == 2200 {
			n++
		}
		if c, _ := paid(ua.Buy(Passenger{Class: "K", Cabin: "Y", KM: 1500, Minutes: 190}, u), Seat); c != 0 {
			k++
		}
	}
	// 4,000 passengers less the 8.5 in 100 who take the legroom is about
	// 3,660, and 45 in 100 of them is about 1,650.
	if n < 1550 || n > 1750 || k != 0 {
		t.Errorf("%d passengers in N paid for a seat, and %d in K; want about 1,650 and 0", n, k)
	}
}

// 45 parties in 100 ask United for seats, and a seat on a fare with none
// is 22.00 at United, 18.00 at JetBlue and 22.00 at Frontier, which
// sells each seat.
func TestWhoAsksForASeat(t *testing.T) {
	ua := For("UA")
	asks := 0
	for u := uint64(1); u <= 10000; u++ {
		if ua.WantsSeat(u) {
			asks++
		}
	}
	if asks < 4300 || asks > 4700 {
		t.Errorf("%d parties in 10,000 ask for seats, want about 4,500", asks)
	}
	who := Passenger{Class: "Y", Cabin: "Y", KM: 1500, Minutes: 190}
	for carrier, want := range map[string]int64{"UA": 2200, "B6": 1800, "F9": 2200} {
		if got := For(carrier).SeatPrice(who); got != want {
			t.Errorf("a seat at %s is %d cents, want %d", carrier, got, want)
		}
	}
}
