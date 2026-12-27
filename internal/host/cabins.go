package host

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/cabin"
	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/world"
)

// What a carrier's airport does with the cabins in front. The policies
// are the carrier's revenue management's (rm.Plan), and docs/business.md
// has the pages that the defaults follow.
//
//   - A passenger whose cabin has no seat is seated in the nearest cabin
//     in front that has one, and in a cabin behind only when none in
//     front has one. A carrier can move no passenger down, or none at
//     all.
//   - When check-in closes, the free seats of a cabin in front are sold
//     to the passengers of the cabin behind for the carrier's price at
//     check-in, and given to the members with standing. The carrier's
//     policy says who is first.
//   - When the door closes, each passenger who flew in another cabin
//     than the booked one because the booked cabin had no seat is noted.
//     A passenger who was moved down is owed a part of the fare.

// CabinPolicy is a carrier's policies for the cabins at the airport.
type CabinPolicy struct {
	// Up says that a passenger whose cabin has no seat is seated in a
	// cabin in front, and Down that a passenger with no seat in front is
	// seated in a cabin behind.
	Up, Down bool
	// Upgrades is the carrier's offer of a seat in the next cabin in
	// front for a price.
	Upgrades rm.Upgrades
}

// SetCabinPolicy gives the tenant the carrier's policies for the cabins.
// The airport reads them each time it needs them. With none, a passenger
// moves up and then down, no seat is sold at check-in, and the members
// with standing have the free seats.
func (t *Tenant) SetCabinPolicy(policy func() CabinPolicy) {
	t.groundMu.Lock()
	t.cabinPolicy = policy
	t.groundMu.Unlock()
}

func (t *Tenant) cabinPolicyNow() CabinPolicy {
	t.groundMu.Lock()
	policy := t.cabinPolicy
	t.groundMu.Unlock()
	if policy == nil {
		return CabinPolicy{Up: true, Down: true, Upgrades: rm.NoUpgrades()}
	}
	return policy()
}

// otherCabins is the cabins that take a passenger whose own has no seat,
// for the airport's order (dcs.Station.OtherCabins).
func (t *Tenant) otherCabins(_ *dcs.Flight, p *dcs.Passenger) []string {
	pol := t.cabinPolicyNow()
	var out []string
	for _, c := range cabin.Others(p.Compartment) {
		if higher := cabin.Higher(c, p.Compartment); (higher && pol.Up) || (!higher && pol.Down) {
			out = append(out, c)
		}
	}
	return out
}

// CabinMove is one passenger who flew in another cabin than the booked one,
// because the booked cabin had no seat or a smaller aircraft took the
// flight.
type CabinMove struct {
	Flight world.Flight
	// Class is the booking class, From the cabin booked and To the cabin
	// that seated the passenger.
	Class    string
	From, To string
	Cause    dcs.Move
}

// Down reports whether the passenger was seated behind the booked cabin.
func (m CabinMove) Down() bool { return cabin.Higher(m.From, m.To) }

// CabinMoves is the passengers of today's closed flights who flew in another
// cabin than the booked one because the booked cabin had no seat.
func (t *Tenant) CabinMoves() []CabinMove {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return append([]CabinMove(nil), t.cabinMoves...)
}

// MovedNote says in words the passengers of a flight that has closed
// today who flew in another cabin than the booked one for want of a seat:
// how many, from which cabin to which, and why. The cabins are from the
// front. It is "" for a flight with none.
func (t *Tenant) MovedNote(f world.Flight) string {
	type move struct {
		from, to string
		cause    dcs.Move
	}
	count := map[move]int{}
	t.groundMu.Lock()
	for _, m := range t.cabinMoves {
		if m.Flight.Carrier == f.Carrier && m.Flight.Number == f.Number && m.Flight.From == f.From {
			count[move{m.From, m.To, m.Cause}]++
		}
	}
	t.groundMu.Unlock()
	if len(count) == 0 {
		return ""
	}
	place := map[string]int{}
	for i, c := range cabins.Order() {
		place[c] = i
	}
	list := make([]move, 0, len(count))
	for m := range count {
		list = append(list, m)
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.from != b.from {
			return place[a.from] < place[b.from]
		}
		if a.to != b.to {
			return place[a.to] < place[b.to]
		}
		return a.cause < b.cause
	})
	parts := make([]string, 0, len(list))
	for _, m := range list {
		why := "the cabin had no seat"
		if m.cause == dcs.MoveEquipment {
			why = "another aircraft has the flight"
		}
		parts = append(parts, fmt.Sprintf("%d from %s to %s: %s", count[m], cabins.Name(m.from), cabins.Name(m.to), why))
	}
	return strings.Join(parts, "; ")
}

// noteMoved keeps the passengers of a closed flight who flew in another
// cabin than the booked one for want of a seat. A seat that the
// passenger bought, and a seat that the carrier gave to a member, are
// not among them.
func (t *Tenant) noteMoved(leg world.Flight, fl *dcs.Flight) {
	var list []CabinMove
	for _, p := range fl.Passengers {
		if p.Status != dcs.StatusBoarded || (p.Moved != dcs.MoveOversold && p.Moved != dcs.MoveEquipment) {
			continue
		}
		if from := p.Booked(); from != p.Compartment {
			list = append(list, CabinMove{Flight: leg, Class: p.Class, From: from, To: p.Compartment, Cause: p.Moved})
		}
	}
	if len(list) == 0 {
		return
	}
	t.groundMu.Lock()
	t.cabinMoves = append(t.cabinMoves, list...)
	t.groundMu.Unlock()
}

// UpgradesSold is the seats in front that the carrier sold at check-in
// today.
func (t *Tenant) UpgradesSold() int {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return t.upSold
}

// NoteExtras adds a sale that the carrier made away from the airport to
// the day's extras: the seats in front that it sold before the day.
func (t *Tenant) NoteExtras(code string, cents int64, units int) {
	if cents == 0 && units == 0 {
		return
	}
	t.groundMu.Lock()
	if t.extras == nil {
		t.extras, t.extraUnits = map[string]int64{}, map[string]int{}
	}
	t.extras[code] += cents
	t.extraUnits[code] += units
	t.groundMu.Unlock()
}

// lowestOf is the lowest fare of a cabin in a leg's market, in cents, or
// 0 for a cabin with no fare.
func lowestOf(fares map[string]int64, cab string) int64 {
	var low int64
	for class, cents := range fares {
		if cabins.Of(class) == cab && cents > 0 && (low == 0 || cents < low) {
			low = cents
		}
	}
	return low
}

// frontSeats gives out the free seats of the cabins in front when
// check-in has closed: to the passengers who pay the carrier's price at
// check-in, and to the members with standing. The carrier's policy says
// who is first. The passengers who wait for a seat with a claim to one
// were seated before this.
func (t *Tenant) frontSeats(ctx context.Context, f world.Flight, day time.Time, key dcs.Key) {
	pol := t.cabinPolicyNow().Upgrades
	if pol.First == rm.StandingFirst {
		t.upgradeMembers(ctx, f, key)
		t.sellUpgrades(ctx, f, day, key, pol)
		return
	}
	t.sellUpgrades(ctx, f, day, key, pol)
	t.upgradeMembers(ctx, f, key)
}

// stillToCome is the bookings that a cabin's own forecast still expects
// on the day of departure: for each class, the forecast less what the
// class has sold. A carrier with no forecast of the day expects none.
func (t *Tenant) stillToCome(f world.Flight, day time.Time, cab string) float64 {
	if t.toCome != nil {
		return t.toCome(f, day, cab)
	}
	rev, ok := t.Revenue(f, day)
	if !ok {
		return 0
	}
	sum := 0.0
	for _, c := range rev {
		if c.Cabin != cab {
			continue
		}
		for _, cl := range c.Classes {
			sum += cl.ToCome
		}
	}
	return sum
}

// hadTheOffer reports whether a passenger's booking was made on or
// before the day of the carrier's offer before the day. A booking whose
// day is not known counts as one that had the offer.
func (t *Tenant) hadTheOffer(f world.Flight, p *dcs.Passenger, pol rm.Upgrades) bool {
	if pol.Price <= 0 {
		return false
	}
	t.brandMu.Lock()
	days, known := t.legBooked[brandKey(f)][p.Locator]
	t.brandMu.Unlock()
	return !known || days >= pol.Days
}

// sellUpgrades sells the free seats of each cabin in front to the
// accepted passengers of the next cabin behind, for the carrier's price
// at check-in: a share of the difference between the lowest fares of the
// 2 cabins. A cabin sells the seats that it has free, less the bookings
// that its own forecast still expects today and the seats that the
// carrier keeps. The cabins are served from the front, and the
// passengers in the order in which they checked in. A passenger takes
// the seat when it is worth its price: the hours of the flight,
// multiplied by the room that the seat adds, multiplied by what an hour
// of room is worth to the passenger. That worth is drawn from the
// passenger's record. A passenger who had the carrier's offer before
// the day did not take it at its price, so the draw is among the
// travellers to whom the seat was worth less than that price. A
// passenger whose brand earns no miles has no offer: Delta's page says
// that its basic fares have "no complimentary or paid upgrades".
func (t *Tenant) sellUpgrades(ctx context.Context, f world.Flight, day time.Time, key dcs.Key, pol rm.Upgrades) {
	if pol.CheckIn <= 0 {
		return
	}
	fl, err := t.DCS.Flight(key)
	if err != nil || fl.Cabin == nil {
		return
	}
	have := map[string]int{}
	for _, c := range fl.Cabin.Compartments() {
		have[c] = 1
	}
	fares := t.classFares(f)
	hours := float64(f.BlockMin) / 60
	if f.BlockMin <= 0 {
		hours = float64(f.ArrMin-f.DepMin) / 60
	}
	for _, to := range cabins.Order() {
		if have[to] == 0 {
			continue
		}
		var from string
		for _, c := range cabin.Others(to) {
			if !cabin.Higher(c, to) && have[c] > 0 {
				from = c
				break
			}
		}
		room := cabins.Room(fl.Equipment, to) - cabins.Room(fl.Equipment, from)
		price := rm.UpgradeCents(pol.CheckIn, lowestOf(fares, from), lowestOf(fares, to))
		if from == "" || price <= 0 || room <= 0 || hours <= 0 {
			continue
		}
		// A passenger to whom the seat was worth the price before the
		// day took it then.
		before := 0.0
		if cents := rm.UpgradeCents(pol.Price, lowestOf(fares, from), lowestOf(fares, to)); cents > 0 {
			before = float64(cents) / (hours * room)
		}
		// The seats that the cabin sells: its free seats, less what its
		// forecast still expects today and what the carrier keeps.
		seats := fl.Cabin.Free(to) - int(math.Ceil(t.stillToCome(f, day, to)-1e-6)) - pol.Keep
		var who []*dcs.Passenger
		for _, p := range fl.Passengers {
			if p.Status != dcs.StatusAccepted || p.Compartment != from || p.Type == dcs.PaxInfant || p.Booked() != from {
				continue
			}
			if b, ok := t.brandFor(f, p); ok && b.Earns() == 0 {
				continue
			}
			who = append(who, p)
		}
		sort.SliceStable(who, func(i, j int) bool {
			if who[i].Sequence != who[j].Sequence {
				return who[i].Sequence < who[j].Sequence
			}
			return who[i].ID < who[j].ID
		})
		for _, p := range who {
			if seats <= 0 {
				break
			}
			u := float64(hashOf(p.Locator+"/"+p.Surname+"/"+p.Given+"/"+key.Flight+"/upgrade")%100000) / 100000
			if t.upgradeDraw != nil {
				u = t.upgradeDraw(p)
			}
			below := 0.0
			if t.hadTheOffer(f, p, pol) {
				below = before
			}
			worth := float64(market.ComfortAt(u, below)) * hours * room
			if worth < float64(price) {
				continue
			}
			if _, err := t.DCS.UpgradeFor(ctx, key, p.ID, to, dcs.MovePaid); err != nil {
				break // the cabin has no free seat
			}
			seats--
			t.groundMu.Lock()
			if t.extras == nil {
				t.extras, t.extraUnits = map[string]int64{}, map[string]int{}
			}
			t.extras[extras.Upgrade] += price
			t.extraUnits[extras.Upgrade]++
			t.upSold++
			t.groundMu.Unlock()
		}
	}
}

// standingCabin is the cabin that a member with standing in the main
// cabin is moved into: the next cabin in front on an aircraft with 2
// cabins. A wide-body gives no seat for standing. Delta's page says that
// its complimentary upgrades "are not permitted to Delta Premium Select
// or Delta One" outside the 50 states.
func standingCabin(equipment string, have []string) string {
	if cabins.Wide(equipment) {
		return ""
	}
	on := map[string]int{}
	for _, c := range have {
		on[c] = 1
	}
	return rm.NextCabin(cabins.Main, on)
}
