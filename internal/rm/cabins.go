package rm

import (
	"fmt"
	"math"
	"strings"

	"github.com/adamf/wholesky/internal/cabins"
)

// A carrier's policies for the cabins in front: what it does with a
// passenger whose cabin has no seat, and the seats in front that it
// sells to the passengers of a cabin behind. docs/business.md has the
// pages that each default follows ("An oversold cabin", "Upgrades").

// What the airport does with a passenger whose cabin has no seat.
const (
	// OversoldUpThenDown seats the passenger in the nearest cabin in
	// front that has a free seat, and in a cabin behind when none in
	// front has one. It is the default.
	OversoldUpThenDown = "up then down"
	// OversoldUp seats the passenger in a cabin in front, and denies
	// boarding when none has a seat: no passenger is moved down.
	OversoldUp = "up"
	// OversoldStay moves no passenger to another cabin.
	OversoldStay = "stay"
)

// OversoldPolicy is the policy that a name gives, and whether the name
// is one. An empty name is the default.
func OversoldPolicy(name string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", OversoldUpThenDown:
		return OversoldUpThenDown, true
	case OversoldUp:
		return OversoldUp, true
	case OversoldStay:
		return OversoldStay, true
	}
	return "", false
}

// OversoldMoves is the plan's policy for a passenger whose cabin has no
// seat: whether the airport moves the passenger up, and whether it moves
// the passenger down when no cabin in front has a seat.
func (p *Plan) OversoldMoves() (up, down bool) {
	name := OversoldUpThenDown
	if p != nil {
		name, _ = OversoldPolicy(p.Oversold)
	}
	return name != OversoldStay, name == OversoldUpThenDown
}

// Who has a free seat in front first at the airport.
const (
	// PaidFirst sells the free seats at check-in before a member is
	// given one.
	PaidFirst = "paid"
	// StandingFirst gives the free seats to the members with standing
	// before one is sold at check-in.
	StandingFirst = "standing"
)

// Upgrades is a carrier's offer of a seat in the next cabin in front for
// a price, to a passenger whom it has booked in the cabin behind.
type Upgrades struct {
	// Price is the price of the seat before the day, as a share of the
	// difference between the lowest fares of the 2 cabins on the flight.
	// 0 makes no offer before the day.
	Price float64 `json:"price"`
	// Days is the days before departure on which the carrier makes the
	// offer.
	Days int `json:"days"`
	// CheckIn is the price of a seat that is still free when check-in
	// closes, as a share of the same difference. 0 sells none then.
	CheckIn float64 `json:"check_in"`
	// Keep is the seats of each cabin that the offer leaves for the
	// cabin's own late bookings, beside the seats that the cabin's
	// forecast says it still sells.
	Keep int `json:"keep"`
	// First is who has a free seat first at the airport: PaidFirst or
	// StandingFirst.
	First string `json:"first"`
}

// The limits of an offer.
const (
	// MaxUpgradePrice is the most that a seat is offered for, as a share
	// of the difference between the lowest fares of the 2 cabins.
	MaxUpgradePrice = 1.5
	// MaxUpgradeDays is the earliest day of an offer before departure.
	MaxUpgradeDays = 30
)

// DefaultUpgrades is the offer of a carrier that sets none: the seat for
// half of the difference of the 2 lowest fares, 2 days before departure,
// and for the same price at check-in, with the passenger who pays before
// the member. The price is the world's own. At 1 price a passenger who
// had the offer before the day does not take it at check-in, so the
// seats sold at check-in are those of the passengers who booked after
// the day of the offer. That is few seats, as at an airline: of American
// Airlines' upgrades in 2019, 5.6 in 100 were paid for on the day of
// departure. docs/business.md has the pages ("Upgrades").
func DefaultUpgrades() Upgrades {
	return Upgrades{Price: 0.5, Days: 2, CheckIn: 0.5, First: PaidFirst}
}

// NoUpgrades is the policy of a carrier that sells no seat in front to a
// passenger of a cabin behind, with the member before the passenger who
// pays.
func NoUpgrades() Upgrades { return Upgrades{First: StandingFirst} }

// UpgradesOf is the plan's offer, or the default.
func (p *Plan) UpgradesOf() Upgrades {
	if p == nil || p.Upgrades == nil {
		return DefaultUpgrades()
	}
	u := *p.Upgrades
	if u.First == "" {
		u.First = PaidFirst
	}
	return u
}

// Check reports what is wrong with an offer, or nil.
func (u Upgrades) Check() error {
	switch {
	case math.IsNaN(u.Price) || u.Price < 0 || u.Price > MaxUpgradePrice:
		return fmt.Errorf("the price of an upgrade is from 0 to %.1f of the difference of the 2 lowest fares: 0 makes no offer before the day", MaxUpgradePrice)
	case math.IsNaN(u.CheckIn) || u.CheckIn < 0 || u.CheckIn > MaxUpgradePrice:
		return fmt.Errorf("the price of an upgrade at check-in is from 0 to %.1f of the difference of the 2 lowest fares: 0 sells none then", MaxUpgradePrice)
	case u.Days < 0 || u.Days > MaxUpgradeDays:
		return fmt.Errorf("the day of the offer is from 0 to %d days before departure", MaxUpgradeDays)
	case u.Keep < 0 || u.Keep > 50:
		return fmt.Errorf("the seats kept out of the offer are from 0 to 50")
	case u.First != "" && u.First != PaidFirst && u.First != StandingFirst:
		return fmt.Errorf("the first at the airport is %q or %q", PaidFirst, StandingFirst)
	}
	return nil
}

// Cents is the price of a seat in the next cabin in front, in whole
// dollars as cents: the share of the difference between the lowest fares
// of the 2 cabins, both in cents. It is 0 when the share is 0 or the
// cabin in front has no dearer fare.
func UpgradeCents(share float64, lower, upper int64) int64 {
	if share <= 0 || upper <= lower {
		return 0
	}
	return int64(math.Round(share*float64(upper-lower)/100)) * 100
}

// String says the offer in words.
func (u Upgrades) String() string {
	var parts []string
	if u.Price > 0 {
		parts = append(parts, fmt.Sprintf("a seat in the next cabin for %.2f of the fare difference from %d days before departure", u.Price, u.Days))
	} else {
		parts = append(parts, "no offer before the day")
	}
	if u.CheckIn > 0 {
		parts = append(parts, fmt.Sprintf("for %.2f of it at check-in", u.CheckIn))
	} else {
		parts = append(parts, "none sold at check-in")
	}
	if u.Keep > 0 {
		parts = append(parts, fmt.Sprintf("%d seats of each cabin kept", u.Keep))
	}
	first := u.First
	if first == "" {
		first = PaidFirst
	}
	return strings.Join(parts, ", ") + ", " + first + " first at the airport"
}

// NextCabin is the nearest cabin in front of a cabin among those that an
// aircraft has, or "".
func NextCabin(cab string, have map[string]int) string {
	order := cabins.Order()
	for i := len(order) - 1; i >= 0; i-- {
		if order[i] != cab {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if have[order[j]] > 0 {
				return order[j]
			}
		}
	}
	return ""
}
