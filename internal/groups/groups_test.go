package groups

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// What a group must pay, worked by hand. The group asks for 20 seats, and
// the desk expects 0.8 of them to fly: 16.
//
//   - The flight has 150 seats and held 140 bookings for 28,000.00, so
//     its mean fare is 200.00 and 10 seats were empty. The group keeps 6
//     passengers off: 6 x 200 = 1,200.00, over 16 seats, is 75.00 a seat.
//   - With a mean fare of 201.50 that is 75.5625, and so 76.00.
//   - The flight held 150 bookings: the group keeps 16 off, and must pay
//     the mean fare, 200.00.
//   - The flight held 100 bookings: 50 seats were empty, the group keeps
//     nobody off and must pay nothing.
//   - A flight of 10 seats that held no booking: the group keeps 6
//     passengers off, and nobody paid a fare to count them at. Nothing.
//   - A flight that was never sold has no seats in the view: nothing.
func TestWhatAGroupMustPay(t *testing.T) {
	r := Request{Size: 20, Quote: 15000}
	if r.Expected() != 16 {
		t.Fatalf("of 20 seats %d are expected to fly, want 16", r.Expected())
	}
	// 0.8 of 12 seats is 9.6, and so 10. 0.8 of 10 is 8.
	if a, b := (Request{Size: 12}).Expected(), (Request{Size: 10}).Expected(); a != 10 || b != 8 {
		t.Errorf("of 12 seats %d are expected to fly and of 10 seats %d; want 10 and 8", a, b)
	}
	for _, c := range []struct {
		v         View
		displaced int
		least     int64
	}{
		{View{Seats: 150, Booked: 140, Fares: 2800000}, 6, 7500},
		{View{Seats: 150, Booked: 140, Fares: 2821000}, 6, 7600},
		{View{Seats: 150, Booked: 150, Fares: 3000000}, 16, 20000},
		{View{Seats: 150, Booked: 100, Fares: 2000000}, 0, 0},
		{View{Seats: 150, Booked: 134, Fares: 2680000}, 0, 0},
		{View{Seats: 150, Booked: 135, Fares: 2700000}, 1, 1300},
		{View{Seats: 150, Booked: 160, Fares: 3200000}, 16, 20000},
		{View{Seats: 10, Booked: 0}, 6, 0},
		{View{}, 0, 0},
	} {
		if got := r.Displaced(c.v); got != c.displaced {
			t.Errorf("%+v: the group keeps %d passengers off, want %d", c.v, got, c.displaced)
		}
		if got := r.MinFare(c.v); got != c.least {
			t.Errorf("%+v: the group must pay %d cents a seat, want %d", c.v, got, c.least)
		}
	}
}

// The answer with no seat, and what a counter-offer asks.
//
// On the full flight the group must pay 200.00 a seat.
//
//   - A quote of 200.00 is accepted, and so is one of 250.00.
//   - A quote of 160.00 is 40.00 short. 200.00 is 1.25 times 160.00, the
//     limit: a counter-offer at 200.00.
//   - A quote of 159.00: 200.00 is more than 1.25 times it, 198.75.
//     Refused.
//   - A quote of 190.00: a counter-offer. The quote and a tenth of it is
//     209.00, which is more than the 200.00: the offer asks 209.00.
//
// On a flight with the seats empty a quote is accepted, and a seat that
// makes a counter-offer asks the quote and a tenth of it, in whole
// dollars: 165.00 for 150.00, and 166.00 for 150.01.
func TestTheAnswerToAGroup(t *testing.T) {
	full := View{Seats: 150, Booked: 150, Fares: 3000000}
	empty := View{Seats: 150, Booked: 100, Fares: 2000000}
	for _, c := range []struct {
		quote   int64
		v       View
		want    string
		counter int64
	}{
		{20000, full, Accept, 22000},
		{25000, full, Accept, 27500},
		{16000, full, Counter, 20000},
		{15900, full, Refuse, 20000},
		{19000, full, Counter, 20900},
		{15000, empty, Accept, 16500},
		{15001, empty, Accept, 16600},
		{100, empty, Accept, 200},
	} {
		r := Request{Size: 20, Quote: c.quote}
		if got := r.Default(c.v); got != c.want {
			t.Errorf("a quote of %d: the answer is %s, want %s", c.quote, got, c.want)
		}
		if got := r.CounterPrice(c.v); got != c.counter {
			t.Errorf("a quote of %d: a counter-offer asks %d, want %d", c.quote, got, c.counter)
		}
	}
}

// A request that is answered. A group whose limit is 180.00 a seat takes
// a counter-offer of 176.00 for its quote of 160.00, on a flight with the
// seats empty, and does not take the 200.00 of the full flight. A carrier
// that accepts holds the group at its quote. A carrier that refuses does
// not hold it, and no other answer does.
func TestAGroupTakesAPriceUpToItsLimit(t *testing.T) {
	r := Request{ID: "G1", Size: 20, Quote: 16000, most: 18000}
	full := View{Seats: 150, Booked: 150, Fares: 3000000}
	empty := View{Seats: 150, Booked: 100, Fares: 2000000}
	if h, ok := r.Answer(Accept, full); !ok || h.Fare != 16000 || h.ID != "G1" {
		t.Errorf("accepted: %+v %v, want the group at 16000", h, ok)
	}
	if h, ok := r.Answer(Counter, empty); !ok || h.Fare != 17600 {
		t.Errorf("a counter-offer on the empty flight: %+v %v, want the group at 17600", h, ok)
	}
	if h, ok := r.Answer(Counter, full); ok {
		t.Errorf("a counter-offer of 20000 was taken by a group that pays 18000 at the most: %+v", h)
	}
	r.most = 20000
	if h, ok := r.Answer(Counter, full); !ok || h.Fare != 20000 {
		t.Errorf("a counter-offer at the group's limit: %+v %v, want the group at 20000", h, ok)
	}
	for _, answer := range []string{Refuse, "", "later"} {
		if _, ok := r.Answer(answer, empty); ok {
			t.Errorf("the answer %q holds the group", answer)
		}
	}
}

func someFlights(n, seats int) []world.Flight {
	var out []world.Flight
	for i := 0; i < n; i++ {
		out = append(out, world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", n-i), From: "ORD", To: "DEN", Seats: seats})
	}
	return out
}

// The groups that ask a carrier. A carrier with 80 flights of 160 seats
// has 2 groups each day, and one with 39 flights has 1 or none. Each
// group asks for 10 to 40 seats and offers 0.85 to 1.35 of the lowest
// regular fare of 200.00, in whole dollars: 170.00 to 270.00. It asks 70
// to 299 days before departure. It gives back up to 0.3 of its seats
// before its names are due and up to 0.1 after, 1 to 14 days before
// departure. A group that would have fewer than 10 passengers left gives
// each seat back. A flight whose main cabin has 39 seats is never asked:
// a quarter of it is 9 seats. The same day gives the same groups, and
// another day gives others.
func TestTheGroupsThatAsk(t *testing.T) {
	seats := func(f world.Flight) int { return f.Seats }
	low := func(world.Flight) int64 { return 20000 }
	flights := someFlights(80, 160)
	some, none, sizes, cancels := 0, 0, map[int]bool{}, 0
	var first []Request
	for day := int64(1); day <= 400; day++ {
		got := Requests("UA", flights, day, 7, seats, low)
		if len(got) != 2 {
			t.Fatalf("day %d: %d groups ask a carrier with 80 flights, want 2", day, len(got))
		}
		if again := Requests("UA", flights, day, 7, seats, low); !reflect.DeepEqual(got, again) {
			t.Fatalf("day %d: the groups are not the same the second time", day)
		}
		if day == 1 {
			first = got
		} else if day == 2 && reflect.DeepEqual(got[0].Quote, first[0].Quote) && got[0].Size == first[0].Size && got[0].Flight == first[0].Flight {
			t.Errorf("day 2 has the group of day 1: %+v", got[0])
		}
		for k, r := range got {
			if r.ID != fmt.Sprintf("GUA%d-%d", day, k+1) || r.Carrier != "UA" || r.From != "ORD" || r.To != "DEN" || r.Name == "" {
				t.Fatalf("day %d: %+v", day, r)
			}
			if r.Size < Min || r.Size > 40 || r.Quote < 17000 || r.Quote > 27000 || r.Quote%100 != 0 || r.Asked < 70 || r.Asked > 299 {
				t.Fatalf("day %d: %d seats at %d cents, asked %d days out", day, r.Size, r.Quote, r.Asked)
			}
			if r.most < r.Quote || float64(r.most) > float64(r.Quote)*1.25 {
				t.Fatalf("day %d: a quote of %d and a limit of %d", day, r.Quote, r.most)
			}
			early, late, at := r.Outcome()
			whole := early == r.Size && late == 0
			if whole {
				cancels++
			} else if float64(early) > float64(r.Size)*0.3+0.5 || float64(late) > float64(r.Size)*0.1+0.5 || r.Size-early < Min {
				t.Fatalf("day %d: of %d seats %d come back early and %d late", day, r.Size, early, late)
			}
			if at < 1 || at > 14 {
				t.Fatalf("day %d: the late seats come back %d days out", day, at)
			}
			sizes[r.Size] = true
		}
		switch n := len(Requests("UA", flights[:39], day, 7, seats, low)); n {
		case 0:
			none++
		case 1:
			some++
		default:
			t.Fatalf("day %d: %d groups ask a carrier with 39 flights", day, n)
		}
	}
	if !sizes[Min] || !sizes[40] || len(sizes) != 31 {
		t.Errorf("in 800 groups the sizes are %d different ones, with 10: %v and 40: %v; want each from 10 to 40", len(sizes), sizes[Min], sizes[40])
	}
	// 39 flights of 40 give a group with 0.975.
	if some < 370 || none == 0 {
		t.Errorf("a carrier with 39 flights had a group on %d days of 400 and none on %d; want about 390 and 10", some, none)
	}
	if cancels == 0 || cancels > 200 {
		t.Errorf("%d of 800 groups gave each seat back; want some, and few", cancels)
	}
	// The main cabin sets the most. A cabin of 60 has groups of 10 to 15,
	// and a cabin of 39 has none.
	for day := int64(1); day <= 50; day++ {
		for _, r := range Requests("UA", someFlights(80, 60), day, 7, seats, low) {
			if r.Size < 10 || r.Size > 15 {
				t.Fatalf("a group asks for %d seats of a cabin of 60", r.Size)
			}
		}
		if got := Requests("UA", someFlights(80, 39), day, 7, seats, low); len(got) != 0 {
			t.Fatalf("%d groups ask for a cabin of 39 seats", len(got))
		}
		// A quarter of a cabin of 40 is 10 seats: a group of 10 alone.
		if got := Requests("UA", someFlights(80, 40), day, 7, seats, low); len(got) != 2 || got[0].Size != 10 || got[1].Size != 10 {
			t.Fatalf("the groups that ask for a cabin of 40 seats: %+v", got)
		}
		if got := Requests("DL", flights, day, 7, seats, low); len(got) != 0 {
			t.Fatalf("%d groups ask a carrier with no flights", len(got))
		}
		if got := Requests("UA", flights, day, 7, seats, func(world.Flight) int64 { return 0 }); len(got) != 0 {
			t.Fatalf("%d groups ask for a market with no fare", len(got))
		}
	}
}
