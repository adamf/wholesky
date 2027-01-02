package laws

import (
	"fmt"
	"sort"
)

// The cabin.
//
// A cabin is the seats of 1 cabin of 1 flight on 1 day, and of each
// booking class that sells from them. The carrier that flies the flight
// has the count of the cabin, in its inventory (pkg/inventory of jetway).
// That inventory holds the rule: no request is confirmed while the cabin
// is at its authorised capacity or over it, whatever the status of its
// class. This file says what the inventory holds, as the machine of the
// class, and has the invariants that a running world is held against
// (L14). It adds no rule of its own: where the inventory refuses, the
// simulator passes the refusal on. docs/laws-cabin.md has the table, the
// sources and what was not read.

// The states of a cabin.
const (
	// CabinLoading: the book of the cabin's day is being written and
	// counted. No request is confirmed.
	CabinLoading State = "loading"
	// CabinOnSale: the count has each booking that the cabin holds, and a
	// request is answered by the count.
	CabinOnSale State = "on sale"
	// CabinClosed: the flight has left.
	CabinClosed State = "closed"
	// CabinCancelled: the flight is cancelled. No request is confirmed,
	// and a seat comes back when its passenger has another flight or the
	// money back.
	CabinCancelled State = "cancelled"
)

// The events of a cabin.
const (
	CabinOpen     Event = "open"
	CabinSell     Event = "sell"
	CabinGiveBack Event = "give back"
	// The 4 moves that a seat of revenue management asks, each by 1
	// lever. CabinAuthorize is the lever capacity, and the optimiser
	// makes the same move. CabinHoldClass is the lever authorize,
	// CabinForce the lever class and CabinLift the lever lift.
	CabinAuthorize Event = "authorize"
	CabinHoldClass Event = "hold a class"
	CabinForce     Event = "force a class"
	CabinLift      Event = "lift the holds"
	CabinChange    Event = "change the aircraft"
	// CabinDivide: the movable divider of the aircraft goes behind another
	// row, and the cabin in front and the cabin behind change their seats
	// in 1 step.
	CabinDivide    Event = "move the divider"
	CabinLoad      Event = "load again"
	CabinClose     Event = "close"
	CabinCancel    Event = "cancel"
	CabinReinstate Event = "reinstate"
)

// CabinMost is the most seats that a seat of revenue management can
// authorise a cabin, or a class of it, to hold: the seats of the cabin and
// a fifth of them. A carrier sells over its seats on purpose, to set off
// the passengers who do not come (en.wikipedia.org/wiki/Overselling). How
// far over is the carrier's policy. The fifth is the model's figure: the
// most that the model believes of a record of who came.
func CabinMost(seats int) int { return seats + seats/5 }

const (
	needUnderLevel = "the seats that are sold, with the seats of the request, are not over the authorised capacity of the cabin"
	needClass      = "the class is open: by its ladder, or by an analyst's forced status that confirms. A forced status opens the class to the capacity of its cabin and not past it"
	needHeld       = "the cabin has the seats sold that come back"
	sourceCount    = "inventory control counts the seats that are available in each fare class and opens and closes a class for sale, and overbooking is sold on purpose, to a level (en.wikipedia.org/wiki/Airline_reservations_system, en.wikipedia.org/wiki/Overselling). Seats are protected for the higher fares (en.wikipedia.org/wiki/Expected_marginal_seat_revenue). A partner that sells the flight under its own number asks the inventory of the carrier that flies, by message, for each sale: a free flow (en.wikipedia.org/wiki/Codeshare_agreement)"
	sourceBack     = "the seat of a passenger who has another flight or the money back is for sale again: not read. The model: the count falls by the seats of the coupon"
	sourceLevel    = "inventory control has an interface to the yield management system in real time (en.wikipedia.org/wiki/Airline_reservations_system). A level under the seats that are sold refuses each later request and takes no seat from a passenger"
	sourceAircraft = "what an inventory does when the aircraft changes: not read. The model: the seats are those of the new aircraft, the bookings stay, and the airport denies boarding or moves passengers"
	sourceLoad     = "a real inventory is not counted again from its bookings while it sells: not read. The model writes the book of a day at its start, and no request is confirmed until the count has the book"
	sourceEnd      = "a flight that has left or is cancelled is not sold: not read"
	needMost       = "the count is not over the seats of the cabin and a fifth of them"
	sourceMost     = "overbooking is sold to set off the passengers who do not come (en.wikipedia.org/wiki/Overselling). How far over its seats a carrier sells is its policy: not read. The fifth is the model's figure"
	sourceForce    = "inventory control opens and closes a class for sale (en.wikipedia.org/wiki/Airline_reservations_system). The inventory of jetway holds the rule of a forced status"
)

const (
	needDivider   = "the aircraft has a movable divider, and the row is one that its layout allows and not the row of now"
	needFront     = "the seats that are sold in front of the divider are not over the seats of the rows in front: 4 of a row of 6"
	needBehind    = "the seats that are sold behind the divider are not over the seats behind it, and a hold of a cabin is not over the most that the cabin then has"
	sourceDivider = "European carriers have \"a curtain to separate business from economy class, based on demand\" (en.wikipedia.org/wiki/Business_class), and \"the middle seat of the standard Airbus configured cabin is left free\" (en.wikipedia.org/wiki/British_Airways). How late a carrier moves it, and what it tells the airport: not read. The model: the 2 cabins change in 1 step, and the bookings stay"
)

// Dividing is the facts of a move of the divider of 1 flight: the rows in
// front of it that are asked, the layout, and what each of the 2 cabins
// has sold.
type Dividing struct {
	Flight, Board string
	// Movable says that the aircraft has a movable divider and that the 2
	// cabins of the flight are those of a place of it.
	Movable bool
	// Rows is the rows in front of the divider that are asked, Now those
	// of now, and Most the most that the layout allows.
	Rows, Now, Most int
	// PerRow seats of a row of Across seats are sold in front.
	PerRow, Across int
	// Front and Behind are the 2 cabins, as C and Y.
	Front, Behind string
	// SoldFront and SoldBehind are the seats that each has sold, and
	// SeatsBehind the seats of the cabin behind after the move.
	SoldFront, SoldBehind, SeatsBehind int
	// HeldFront and HeldBehind are the bookings that a hold of a seat lets
	// each cabin take, and 0 for a cabin with no hold.
	HeldFront, HeldBehind int
}

// Check is nil for a move that the machine has, and the refusal of the
// cabin in front when a condition does not hold.
func (d Dividing) Check() error {
	no := func(why string) error {
		return CabinSeats.Refuse(CabinCount{Flight: d.Flight, Board: d.Board, Cabin: d.Front}.Subject(), CabinOnSale, CabinDivide, why)
	}
	rows := func(n int) string {
		if n == 1 {
			return "1 row has"
		}
		return fmt.Sprintf("%d rows have", n)
	}
	switch {
	case !d.Movable:
		return no("the aircraft has no movable divider: each of its cabins has its own seats")
	case d.Rows < 0 || d.Rows > d.Most:
		return no(fmt.Sprintf("row %d is outside the layout: the divider stands behind 0 to %d rows", d.Rows, d.Most))
	case d.Rows == d.Now:
		return no(fmt.Sprintf("the divider stands behind row %d already", d.Now))
	case d.SoldFront > d.Rows*d.PerRow:
		return no(fmt.Sprintf("%d seats are sold in front of the divider, and %s %d at the most: %d of a row of %d", d.SoldFront, rows(d.Rows), d.Rows*d.PerRow, d.PerRow, d.Across))
	case d.SoldBehind > d.SeatsBehind:
		return no(fmt.Sprintf("%d seats are sold in cabin %s, and it has %d seats with the divider behind row %d", d.SoldBehind, d.Behind, d.SeatsBehind, d.Rows))
	case d.HeldFront > CabinMost(d.Rows*d.PerRow):
		return no(fmt.Sprintf("cabin %s is held at %d bookings, and with %d seats it holds %d at the most: lift the hold first", d.Front, d.HeldFront, d.Rows*d.PerRow, CabinMost(d.Rows*d.PerRow)))
	case d.HeldBehind > CabinMost(d.SeatsBehind):
		return no(fmt.Sprintf("cabin %s is held at %d bookings, and with %d seats it holds %d at the most: lift the hold first", d.Behind, d.HeldBehind, d.SeatsBehind, CabinMost(d.SeatsBehind)))
	}
	return nil
}

// CabinSeats is the machine of the seats of a cabin.
var CabinSeats = Register(&Machine{Class: ClassCabin, Name: "the seats of a cabin", Start: CabinLoading, Moves: []Move{
	{CabinLoading, CabinOpen, CabinOnSale, "", []string{"the count has the seats of each booking of the flight that the books hold"}, sourceLoad},
	{CabinOnSale, CabinSell, CabinOnSale, "", []string{needUnderLevel, needClass, "the request is for the flight that flies: a partner's number is a door to that flight's count, and has no count of its own"}, sourceCount},
	{CabinOnSale, CabinGiveBack, CabinOnSale, "", []string{needHeld}, sourceBack},
	// By the lever capacity, and by the optimiser.
	{CabinOnSale, CabinAuthorize, CabinOnSale, "capacity", []string{"the new capacity is not under 0", needMost}, sourceLevel + ". " + sourceMost},
	// By the lever authorize.
	{CabinOnSale, CabinHoldClass, CabinOnSale, "authorize", []string{"the class is on the ladder of the flight", "the count is 0 or more", needMost}, sourceMost},
	// By the lever class.
	{CabinOnSale, CabinForce, CabinOnSale, "class", []string{"the class is on the ladder of the flight", "the status is a reply code or a holding code, or none: the inventory refuses another word", "a status that confirms opens the class to the authorised capacity of its cabin and not past it"}, sourceForce},
	// By the lever divider.
	{CabinOnSale, CabinDivide, CabinOnSale, "divider", []string{needDivider, needFront, needBehind}, sourceDivider},
	// By the lever lift.
	{CabinOnSale, CabinLift, CabinOnSale, "lift", []string{"none: each hold and each forced status of the flight goes, and the optimiser has the cabins again"}, sourceLevel},
	{CabinOnSale, CabinChange, CabinOnSale, "", []string{"the flight has an aircraft of another layout (the machine of the flight)"}, sourceAircraft},
	{CabinOnSale, CabinLoad, CabinLoading, "", []string{"the day of the carrier ended, or the world started again: the book is written again"}, sourceLoad},
	{CabinOnSale, CabinClose, CabinClosed, "", []string{"the flight is out (the machine of the flight)"}, sourceEnd},
	{CabinOnSale, CabinCancel, CabinCancelled, "", []string{"the flight is cancelled (the machine of the flight)"}, sourceEnd},
	{CabinCancelled, CabinGiveBack, CabinCancelled, "", []string{needHeld}, sourceBack},
	{CabinCancelled, CabinReinstate, CabinOnSale, "", []string{"the flight is reinstated (the machine of the flight)"}, sourceEnd},
	{CabinCancelled, CabinLoad, CabinLoading, "", []string{"the day of the carrier ended"}, sourceLoad},
	{CabinClosed, CabinGiveBack, CabinClosed, "", []string{"a passenger who was not on board has the money back or another flight"}, sourceBack},
	{CabinClosed, CabinLoad, CabinLoading, "", []string{"the day of the carrier ended"}, sourceLoad},
}})

// CabinCount is the count of 1 cabin of 1 flight, as the inventory of the
// carrier that flies the flight has it.
type CabinCount struct {
	// Flight is the flight as the carrier that flies it names it, Board
	// its boarding point and Cabin the compartment: "UA3397", "LAX", "Y".
	Flight, Board, Cabin string
	// Date is the date of the wire of the flight, for a cabin of another
	// date than the one that its carrier flies: "08FEB". It is empty for
	// the cabin of the flight of the day.
	Date string
	// State is the state of the cabin.
	State State
	// Seats is the seats of the aircraft in the cabin. Authorized is the
	// most that the carrier lets the cabin hold now. Most is the most
	// that it was authorised to hold at a time when it sold, where the
	// carrier keeps that figure, and 0 where it does not.
	Seats, Authorized, Most int
	// Sold is the seats that the count has as confirmed.
	Sold int
	// InBooks is the seats of the bookings of the flight that hold a
	// seat, in the book of each carrier that sells the flight. It is
	// under 0 when the books were not read.
	InBooks int
	// Downgauged says that the aircraft of the flight has fewer seats
	// than the one that the cabin was sold for.
	Downgauged bool
	// Others is the seats that another count holds for the same cabin: a
	// partner's own count under its own flight number, by the partner's
	// flight.
	Others map[string]int
}

// Subject names the cabin in a refusal and in a violation.
func (c CabinCount) Subject() string {
	if c.Date != "" {
		return fmt.Sprintf("%s of %s from %s, cabin %s", c.Flight, c.Date, c.Board, c.Cabin)
	}
	return fmt.Sprintf("%s from %s, cabin %s", c.Flight, c.Board, c.Cabin)
}

// Room is the seats that a request can still be confirmed for: the
// authorised capacity less the seats that are sold, and not under 0.
func (c CabinCount) Room() int { return max(c.Authorized-c.Sold, 0) }

// Sell is the move of a sale of seats, or the refusal with the figures.
// It says what the inventory of the carrier does with the request: the
// inventory decides, and a caller that has the inventory's answer does
// not ask this function for a second one.
func (c CabinCount) Sell(seats int) (Made, error) {
	if _, ok := CabinSeats.Move(c.State, CabinSell); !ok {
		return Made{}, CabinSeats.Refuse(c.Subject(), c.State, CabinSell, "")
	}
	if seats > c.Room() {
		return Made{}, CabinSeats.Refuse(c.Subject(), c.State, CabinSell, fmt.Sprintf(
			"the cabin has %d seats, %d are authorised and %d are sold: %d more are over the authorised capacity", c.Seats, c.Authorized, c.Sold, seats))
	}
	return CabinSeats.Make(c.Subject(), c.State, CabinSell, fmt.Sprintf("%d seats, %d of %d authorised then sold", seats, c.Sold+seats, c.Authorized))
}

// Breaks is the invariants of a cabin that the count breaks (L14).
//
//   - The count is 1: no other count holds seats of the cabin. A partner
//     that sells the flight under its own number asks this count.
//   - The count allowed each sale: the seats that are sold are not over
//     each capacity that the cabin was authorised to hold. A cabin whose
//     capacity was put under the seats that are sold is over it and
//     breaks no law: Most has the capacity that it had when it sold. A
//     cabin whose aircraft changed is not held against this.
//   - The count is the books: no booking holds a seat that the count
//     does not have. The other side, a seat of the count with no
//     booking, is the law of the bookings (L13).
func (c CabinCount) Breaks() []Violation {
	var out []Violation
	others := make([]string, 0, len(c.Others))
	for flight := range c.Others {
		others = append(others, flight)
	}
	sort.Strings(others)
	for _, flight := range others {
		if seats := c.Others[flight]; seats > 0 {
			out = append(out, Violation{Law: Cabin, Subject: c.Subject(), Text: fmt.Sprintf("a second count holds %d seats of the cabin, under the number %s: a seat is counted 1 time, at the flight that flies", seats, flight)})
		}
	}
	if most := max(c.Authorized, c.Most, c.Seats); c.Sold > most && !c.Downgauged {
		out = append(out, Violation{Law: Cabin, Subject: c.Subject(), Text: fmt.Sprintf("%d seats are sold, and the cabin was never authorised to hold more than %d (%d seats, %d authorised now): a request was confirmed over the capacity, or a door did not ask the count", c.Sold, most, c.Seats, c.Authorized)})
	}
	if c.InBooks > c.Sold {
		out = append(out, Violation{Law: Cabin, Subject: c.Subject(), Text: fmt.Sprintf("the books hold %d seats of the cabin and the count has %d: the count is %d short", c.InBooks, c.Sold, c.InBooks-c.Sold)})
	}
	return out
}
