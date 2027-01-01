package laws

import (
	"errors"
	"strings"
	"testing"
)

// walk moves a thing of a machine through events and gives the states.
func walk(t *testing.T, m *Machine, events ...Event) string {
	t.Helper()
	at, out := m.Start, []string{string(m.Start)}
	for _, e := range events {
		next, err := m.Next("x", at, e)
		if err != nil {
			t.Fatalf("%s: %v", m.Name, err)
		}
		at = next
		out = append(out, string(at))
	}
	return strings.Join(out, " > ")
}

// The life of a coupon, by each path that the simulator makes.
//
//   - A passenger checks in, boards and flies: open, checked in, lifted,
//     flown.
//   - A passenger who is checked in and is taken off has an open coupon
//     again, and the carrier then exchanges it for a new ticket.
//   - Another carrier flies the leg: it takes control, checks the
//     passenger in and boards. Or it gives the coupon back, and the
//     coupon is refunded.
//   - A passenger does not come: the coupon is suspended.
func TestTheLifeOfACoupon(t *testing.T) {
	for _, c := range []struct {
		events []Event
		want   string
	}{
		{[]Event{CheckIn, Board, Fly}, "open > checked in > lifted > flown"},
		{[]Event{CheckIn, Offload, Exchange}, "open > checked in > open > exchanged"},
		{[]Event{CheckIn, Board, Offload, Refund}, "open > checked in > lifted > open > refunded"},
		{[]Event{TakeControl, CheckIn, Board, Fly}, "open > airport control > checked in > lifted > flown"},
		{[]Event{TakeControl, GiveBack, Refund}, "open > airport control > open > refunded"},
		{[]Event{TakeControl, Exchange}, "open > airport control > exchanged"},
		{[]Event{TakeControl, Refund}, "open > airport control > refunded"},
		{[]Event{Suspend}, "open > suspended"},
	} {
		if got := walk(t, Coupon, c.events...); got != c.want {
			t.Errorf("%v: %s, want %s", c.events, got, c.want)
		}
	}
	if got := len(Coupon.Moves); got != 13 {
		t.Errorf("the table of the coupon has %d moves, and the paths above walk 13", got)
	}
	ends := map[State]bool{}
	for _, s := range Coupon.Ends() {
		ends[s] = true
	}
	if len(ends) != 4 || !ends[CouponFlown] || !ends[CouponExchanged] || !ends[CouponRefunded] || !ends[CouponSuspended] {
		t.Errorf("the ends of a coupon are %v, want flown, exchanged, refunded and suspended", Coupon.Ends())
	}
}

// A coupon that is checked in or lifted is not refunded and not
// exchanged: the passenger is taken off first. A flown coupon has no move.
func TestACouponThatIsNotOpenIsNotRefunded(t *testing.T) {
	for _, c := range []struct {
		is    State
		asked Event
		can   string
	}{
		{CouponCheckedIn, Refund, "board, offload"},
		{CouponCheckedIn, Exchange, "board, offload"},
		{CouponLifted, Refund, "fly, offload"},
		{CouponFlown, Refund, ""},
		{CouponRefunded, Refund, ""},
		{CouponSuspended, Exchange, ""},
	} {
		_, err := Coupon.Next("PAX001 BA0100", c.is, c.asked)
		var r *Refusal
		if !errors.As(err, &r) {
			t.Errorf("a coupon that is %s takes the event %s: %v", c.is, c.asked, err)
			continue
		}
		// The events of the table from the state. A refusal lists the
		// commands of a party, and a coupon at the airport has none.
		events := Coupon.Can(c.is)
		can := make([]string, len(events))
		for i, e := range events {
			can[i] = string(e)
		}
		if got := strings.Join(can, ", "); got != c.can || r.Is != c.is || r.Asked != c.asked {
			t.Errorf("the refusal of %s for a coupon that is %s says it can %q, want %q", c.asked, c.is, got, c.can)
		}
	}
}

// The letters of jetway's coupons are states of the machine.
func TestTheLettersOfACoupon(t *testing.T) {
	for letter, want := range map[string]State{"O": CouponOpen, "A": CouponAirport, "C": CouponCheckedIn, "L": CouponLifted, "F": CouponFlown, "E": CouponExchanged, "R": CouponRefunded, "S": CouponSuspended} {
		if got, ok := CouponOf(letter); !ok || got != want {
			t.Errorf("the letter %s is %q (%v), want %q", letter, got, ok, want)
		}
	}
	if s, ok := CouponOf("V"); ok {
		t.Errorf("the simulator makes no void coupon, and the letter V is %q", s)
	}
}

// The passenger of a disrupted leg, by each path.
//
// BA0100 is cancelled. A is moved, and then asks for the money back. B
// has no flight, and a later pass moves it. C has no flight, and the
// flight is put back: C is on the flight again. BA0200 is 200 minutes
// late at departure and at arrival, which gives the right to the money
// back on a domestic flight of the United States: D has the money back.
func TestThePassengerOfADisruptedLeg(t *testing.T) {
	cancelled := Passenger{Booking: "A", Is: OnTheFlight, Cancelled: true}
	step := func(p Passenger, on Event) Passenger {
		t.Helper()
		next, err := p.Ask(on)
		if err != nil {
			t.Fatalf("%s, %s on %s: %v", p.Booking, p.Is, on, err)
		}
		p.Is = next
		return p
	}
	a := step(step(cancelled, MoveToAnother), Refund)
	b := step(step(cancelled, FindNoFlight), MoveToAnother)
	c := step(step(cancelled, FindNoFlight), PutBack)
	d := step(Passenger{Booking: "D", Is: OnTheFlight, DepDelay: 200, ArrDelay: 200, RefundRight: true, Coupons: []State{CouponOpen}}, Refund)
	if a.Is != PaxRefunded || b.Is != PaxMoved || c.Is != OnTheFlight || d.Is != PaxRefunded {
		t.Errorf("A is %s, B is %s, C is %s and D is %s: want refunded, moved, on the flight and refunded", a.Is, b.Is, c.Is, d.Is)
	}
	if got := len(Disrupted.Moves); got != 6 {
		t.Errorf("the table of the passenger has %d moves, and the paths above walk 6", got)
	}
}

// A move of a passenger needs its facts. Each case is 1 need that does
// not hold, and the refusal names it with the figures.
//
//   - A flight that is 50 minutes late gives no right: no refund and no
//     other flight.
//   - A passenger of a flight that flies is not left with no flight.
//   - A refund needs each coupon open: a passenger who is checked in is
//     taken off first.
//   - A passenger who has the money back has no move, and a passenger who
//     was moved is not put back on the flight.
func TestAMoveOfAPassengerNeedsItsFacts(t *testing.T) {
	short := Passenger{Booking: "PAX001", Is: OnTheFlight, DepDelay: 50, ArrDelay: 50}
	for _, c := range []struct {
		name string
		p    Passenger
		on   Event
		why  string
	}{
		{"a refund for 50 minutes", short, Refund, "50 minutes at departure and 50 at arrival"},
		{"another flight for 50 minutes", short, MoveToAnother, "gives no right"},
		{"left, on a flight that flies", Passenger{Booking: "PAX001", Is: OnTheFlight, RefundRight: true}, FindNoFlight, "the flight is not cancelled"},
		{"a refund of a coupon that is checked in", Passenger{Booking: "PAX001", Is: PaxMoved, Cancelled: true, Coupons: []State{CouponOpen, CouponCheckedIn}}, Refund, "is checked in"},
		{"a refund of a flown coupon", Passenger{Booking: "PAX001", Is: PaxMoved, Cancelled: true, Coupons: []State{CouponFlown}}, Refund, "is flown"},
		{"a second refund", Passenger{Booking: "PAX001", Is: PaxRefunded, Cancelled: true}, Refund, ""},
		{"a moved passenger put back", Passenger{Booking: "PAX001", Is: PaxMoved, Cancelled: true}, PutBack, ""},
	} {
		got, err := c.p.Ask(c.on)
		var r *Refusal
		if !errors.As(err, &r) || got != c.p.Is {
			t.Errorf("%s: the passenger is %s with %v, want a refusal and the state %s", c.name, got, err, c.p.Is)
			continue
		}
		if r.Class != ClassCoupon || r.Subject != "PAX001" || !strings.Contains(r.Why, c.why) || (c.why == "") != (r.Why == "") {
			t.Errorf("%s: the refusal says %q, want %q in it", c.name, r.Why, c.why)
		}
	}
}

// The states of a cancelled flight's passengers add up (C1). BA0100 had
// 20 passengers: 3 on the flight, 12 moved, 3 left and 2 refunded are 20.
// With 13 more moved after the flight came back and was cancelled again,
// and the 20 of the first time as the passengers, the list has 33 for 20.
func TestTheStatesOfACancelledFlightAddUp(t *testing.T) {
	ok := Counted{Flight: "BA0100", Had: 20, OnFlight: 3, Moved: 12, Left: 3, Refunded: 2}
	if b := ok.Breaches(); len(b) != 0 {
		t.Errorf("3 + 12 + 3 + 2 are 20, and the count has %v", b)
	}
	over := Counted{Flight: "BA0100", Had: 20, Moved: 25, Left: 3, Refunded: 5}
	b := over.Breaches()
	if len(b) != 1 || b[0].Law != "C1" || b[0].Subject != "BA0100" || !strings.Contains(b[0].Text, "had 20 passengers, and its list has 33") {
		t.Errorf("25 + 3 + 5 are 33 for 20 passengers: %v", b)
	}
	under := Counted{Flight: "BA0100", Had: 20, OnFlight: -5, Moved: 25}
	if b := under.Breaches(); len(b) != 1 || !strings.Contains(b[0].Text, "below 0") {
		t.Errorf("a count of -5 on the flight: %v", b)
	}
}
