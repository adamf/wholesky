package laws

import "fmt"

// The coupon of a passenger: the right to 1 leg.
//
// This file has 2 machines of the class coupon. The first is the status
// of the coupon of an electronic ticket, which the carriers pass to each
// other. The second is the passenger of a disrupted leg: a flight that is
// cancelled, or that is delayed long enough for the money back. Its 4
// states are a view of the booking and of the coupon. docs/laws.md has
// the tables, the sources that were read and the rules that were not.

// The statuses of a coupon. The letter of each is jetway's (pkg/pnr).
const (
	CouponOpen      State = "open"
	CouponAirport   State = "airport control"
	CouponCheckedIn State = "checked in"
	CouponLifted    State = "lifted"
	CouponFlown     State = "flown"
	CouponExchanged State = "exchanged"
	CouponRefunded  State = "refunded"
	CouponSuspended State = "suspended"
)

// The events of a coupon.
const (
	TakeControl Event = "take control"
	CheckIn     Event = "check in"
	GiveBack    Event = "give back"
	Board       Event = "board"
	Offload     Event = "offload"
	Fly         Event = "fly"
	Exchange    Event = "exchange"
	Refund      Event = "refund"
	Suspend     Event = "suspend"
)

// travelport is the page of the coupon statuses that was read.
const travelport = "Travelport, Electronic ticket, the coupon statuses"

// Coupon is the status of the coupon of an electronic ticket.
var Coupon = Register(&Machine{Class: ClassCoupon, Name: "the coupon of a leg", Start: CouponOpen, Moves: []Move{
	{CouponOpen, TakeControl, CouponAirport, []string{"another carrier flies the leg"}, travelport + ": ARPT"},
	{CouponOpen, CheckIn, CouponCheckedIn, []string{"the passenger holds the leg", "the flight is not cancelled"}, travelport + ": CKIN"},
	{CouponAirport, CheckIn, CouponCheckedIn, []string{"the passenger holds the leg", "the flight is not cancelled"}, travelport + ": CKIN"},
	{CouponAirport, GiveBack, CouponOpen, []string{"the carrier that flies the leg gives the coupon back"}, "the model"},
	{CouponCheckedIn, Board, CouponLifted, []string{"the passenger is at the gate"}, travelport + ": LFTD"},
	{CouponCheckedIn, Offload, CouponOpen, []string{"the door is open"}, "the model"},
	{CouponLifted, Offload, CouponOpen, []string{"the door is open"}, "the model"},
	{CouponLifted, Fly, CouponFlown, []string{"the flight has left"}, travelport + ": FLWN"},
	{CouponOpen, Exchange, CouponExchanged, []string{"the passenger holds another leg in its place"}, travelport + ": an OPEN or ARPT coupon can be exchanged"},
	{CouponAirport, Exchange, CouponExchanged, []string{"the passenger holds another leg in its place"}, travelport + ": an OPEN or ARPT coupon can be exchanged"},
	{CouponOpen, Refund, CouponRefunded, []string{"the right to the money by the last delay, or by the fare"}, travelport + ": an OPEN or ARPT coupon can be refunded"},
	{CouponAirport, Refund, CouponRefunded, []string{"the right to the money by the last delay, or by the fare"}, travelport + ": an OPEN or ARPT coupon can be refunded"},
	{CouponOpen, Suspend, CouponSuspended, []string{"the flight left, and the passenger did not come"}, travelport + ": SUSP"},
}})

// couponLetters is the state of each status letter of jetway's pkg/pnr
// that the simulator makes.
var couponLetters = map[string]State{
	"O": CouponOpen, "A": CouponAirport, "C": CouponCheckedIn, "L": CouponLifted,
	"F": CouponFlown, "E": CouponExchanged, "R": CouponRefunded, "S": CouponSuspended,
}

// CouponOf is the state of a coupon from its status letter. It says false
// for a letter that the machine does not have.
func CouponOf(letter string) (State, bool) {
	s, ok := couponLetters[letter]
	return s, ok
}

// The states of the passenger of a disrupted leg.
const (
	OnTheFlight State = "on the flight"
	PaxMoved    State = "moved"
	PaxLeft     State = "left"
	PaxRefunded State = "refunded"
)

// The events of the passenger of a disrupted leg. Refund is the coupon's.
const (
	MoveToAnother Event = "move"
	FindNoFlight  Event = "find no flight"
	PutBack       Event = "put back"
)

// Disrupted is the passenger of a flight that is cancelled, or delayed
// long enough for the money back.
var Disrupted = Register(&Machine{Class: ClassCoupon, Name: "the passenger of a disrupted leg", Start: OnTheFlight, Moves: []Move{
	{OnTheFlight, MoveToAnother, PaxMoved, []string{"the flight is cancelled, or its delay gives the right", "a way with room under the carrier's policy"}, "Regulation (EC) 261/2004, Article 8(1)(b)"},
	{OnTheFlight, FindNoFlight, PaxLeft, []string{"the flight is cancelled", "a pass tried each way of the policy"}, "the model"},
	{OnTheFlight, Refund, PaxRefunded, []string{"the delay as it is now gives the right to the money", "the coupon is open"}, "Regulation 261, Article 6(1)(iii); 14 CFR 260.2"},
	{PaxLeft, MoveToAnother, PaxMoved, []string{"a later pass finds a way"}, "Regulation 261, Article 8(1)(b)"},
	{PaxLeft, PutBack, OnTheFlight, []string{"the flight is reinstated"}, "the model"},
	{PaxMoved, Refund, PaxRefunded, []string{"the passenger declines the new flights", "no coupon of them is flown or at another carrier's airport"}, "Regulation 261, Article 8(1)(a); 14 CFR 260.2, automatic refund"},
}})

// Passenger is the facts of 1 booking of a disrupted leg, for the needs
// of a move.
type Passenger struct {
	// Booking names the booking, and Is is its state.
	Booking string
	Is      State
	// Cancelled says the world has heard that the flight is cancelled.
	// DepDelay and ArrDelay are the delay of the flight as it is now, in
	// minutes, and RefundRight says that delay gives the right to the
	// money back by the law that covers the flight.
	Cancelled          bool
	DepDelay, ArrDelay int
	RefundRight        bool
	// Coupons are the states of the coupons that a refund gives back.
	Coupons []State
}

// Ask is the state of the passenger after an event. A move that the
// table does not have, or whose needs do not hold, gives a *Refusal, and
// the passenger stays as it is.
func (p Passenger) Ask(on Event) (State, error) {
	mv, ok := Disrupted.Move(p.Is, on)
	if !ok {
		return p.Is, Disrupted.Refuse(p.Booking, p.Is, on, "")
	}
	entitled := p.Cancelled || p.RefundRight
	switch on {
	case MoveToAnother, Refund:
		if !entitled {
			return p.Is, Disrupted.Refuse(p.Booking, p.Is, on, fmt.Sprintf("the flight is not cancelled, and its delay as it is now, %d minutes at departure and %d at arrival, gives no right to the money back", p.DepDelay, p.ArrDelay))
		}
	case FindNoFlight:
		if !p.Cancelled {
			return p.Is, Disrupted.Refuse(p.Booking, p.Is, on, "the flight is not cancelled: the passenger flies on it")
		}
	}
	if on == Refund {
		for _, c := range p.Coupons {
			if c != CouponOpen {
				return p.Is, Disrupted.Refuse(p.Booking, p.Is, on, fmt.Sprintf("a coupon that the refund gives back is %s, and a refund needs it open", c))
			}
		}
	}
	return mv.To, nil
}

// Breach is 1 thing of the world that breaks an invariant of its class.
// It is this stream's own small type: the stream "laws" has a type for
// the violations of each class, and the 2 are joined when both are on
// main.
type Breach struct {
	// Law is the name of the invariant: C1, N1.
	Law string `json:"law"`
	// Subject names the thing, and Text says what is wrong, with the
	// figures.
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

// Counted is the passengers of 1 cancelled flight in the carrier's own
// book, by their state.
type Counted struct {
	Flight string
	// Had is the passengers that the flight had: each one that it had at
	// a time when it was cancelled, 1 time.
	Had int
	// OnFlight is the passengers that no pass has come to.
	OnFlight, Moved, Left, Refunded int
}

// Breaches holds the counts of a cancelled flight against C1: the states
// add up to the passengers that the flight had, and no count is below 0.
func (c Counted) Breaches() []Breach {
	var out []Breach
	if c.Had < 0 || c.OnFlight < 0 || c.Moved < 0 || c.Left < 0 || c.Refunded < 0 {
		out = append(out, Breach{Law: "C1", Subject: c.Flight, Text: fmt.Sprintf("a count is below 0: %d passengers, %d on the flight, %d moved, %d left, %d refunded", c.Had, c.OnFlight, c.Moved, c.Left, c.Refunded)})
	}
	if sum := c.OnFlight + c.Moved + c.Left + c.Refunded; sum != c.Had {
		out = append(out, Breach{Law: "C1", Subject: c.Flight, Text: fmt.Sprintf("the flight had %d passengers, and its list has %d: %d on the flight, %d moved, %d left, %d refunded", c.Had, sum, c.OnFlight, c.Moved, c.Left, c.Refunded)})
	}
	return out
}
