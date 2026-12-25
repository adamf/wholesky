// Package groups is the groups that ask a carrier for space: 10 or more
// passengers who travel together and pay 1 price for each seat.
//
// A group asks months before the flight and offers a price. The carrier
// accepts at that price, answers with a price of its own, or refuses. An
// accepted group holds its seats with no names. It gives the names of its
// passengers by a day before departure, and gives some seats back.
//
// What the carriers' own pages say is in docs/business.md with the page
// that each rule was read on. Each number that is not from such a page is
// the world's own, and the comment on it says so.
package groups

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"sort"

	"github.com/adamf/wholesky/internal/world"
)

const (
	// Min is the passengers that make a group. Travelport's help says
	// "Ten or more passengers traveling together constitutes a group",
	// and Delta's and JetBlue's pages have the same 10.
	Min = 10
	// NamesDue is the days before departure by which a group gives the
	// names of its passengers. JetBlue's page says "All customer names are
	// due 30 days prior to departure". Until that day a group gives seats
	// back at no cost: Delta's page says that "100% of the seats may be
	// cancelled without a cancellation fee" until the last day to reduce.
	NamesDue = 30
	// MaxSize is the most seats that a group asks for, and MaxShare the
	// most as a share of the main cabin. The world's own.
	MaxSize  = 40
	MaxShare = 0.25
	// PerRequest is the flights of a carrier's day for each group that
	// asks. The world's own.
	PerRequest = 40
	// Materialise is the share of a group's seats that the desk expects
	// to fly when it works out what the group displaces. The world's own.
	Materialise = 0.80
	// Reach is the most that a group pays over its own quote, as a share
	// of the quote: each group has a limit from 0 to it. CounterOver is
	// what a counter-offer asks over the quote when the seats are worth
	// less than that. The world's own.
	Reach       = 0.25
	CounterOver = 0.10
	// EarlyMost and LateMost are the most that a group gives back before
	// its names are due and after, as shares of its seats. The world's
	// own.
	EarlyMost = 0.30
	LateMost  = 0.10
	// LateWindow is the days before departure in which a group gives its
	// late seats back: from 1 to it. The world's own.
	LateWindow = 14
)

// The answers of a carrier to a group.
const (
	Accept  = "accept"
	Counter = "counter"
	Refuse  = "refuse"
)

// Request is a group that asks a carrier for seats on 1 flight.
type Request struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Carrier string `json:"carrier"`
	// Flight is the flight's number, and From and To its airports.
	Flight string `json:"flight"`
	From   string `json:"from"`
	To     string `json:"to"`
	// Size is the seats asked for, and Quote what the group offers for
	// each, in cents.
	Size  int   `json:"size"`
	Quote int64 `json:"quote"`
	// Asked is the days before departure at which the group asks.
	Asked int `json:"asked_days"`

	// What the group does, which the carrier does not know: the most it
	// pays for a seat, the seats it gives back before its names are due
	// and after, and the days before departure at which the late seats
	// come back.
	most                int64
	early, late, lateAt int
}

// View is what a carrier knows of the flight that a group asks for: the
// main cabin's seats, the bookings that it held at departure on the last
// day that was sold, and the fares of those bookings in cents.
type View struct {
	Seats  int   `json:"seats"`
	Booked int   `json:"booked"`
	Fares  int64 `json:"fares"`
}

// kinds is what the groups are, for their names.
var kinds = []string{"SKI TOUR", "CHOIR", "ROTARY", "SCHOOL", "WEDDING", "CONFERENCE", "FOOTBALL", "ORCHESTRA"}

// Requests is the groups that ask a carrier for space on the flights of
// the day numbered day. The same carrier, flights, day and seed give the
// same groups. seats is a flight's main cabin, and low its market's
// lowest regular fare in cents.
//
// A carrier has 1 group for each PerRequest flights of its day whose main
// cabin can hold one, and 1 more with the probability of the rest. A
// group asks for Min seats or more, up to MaxSize and to MaxShare of the
// main cabin. It offers from 0.85 to 1.35 of the market's lowest regular
// fare for each seat, and asks 70 to 299 days before departure. Those
// numbers are the world's own.
func Requests(carrier string, flights []world.Flight, day, seed int64, seats func(world.Flight) int, low func(world.Flight) int64) []Request {
	var can []world.Flight
	for _, f := range flights {
		if f.Carrier == carrier && int(float64(seats(f))*MaxShare) >= Min && low(f) > 0 {
			can = append(can, f)
		}
	}
	if len(can) == 0 {
		return nil
	}
	sort.SliceStable(can, func(i, j int) bool {
		if can[i].Number != can[j].Number {
			return can[i].Number < can[j].Number
		}
		return can[i].From < can[j].From
	})
	h := fnv.New64a()
	fmt.Fprintf(h, "groups/%s/%d/%d", carrier, day, seed)
	rng := rand.New(rand.NewSource(int64(h.Sum64())))
	n := len(can) / PerRequest
	if rng.Float64() < float64(len(can)%PerRequest)/PerRequest {
		n++
	}
	out := make([]Request, 0, n)
	for k := 0; k < n; k++ {
		f := can[rng.Intn(len(can))]
		most := min(MaxSize, int(float64(seats(f))*MaxShare))
		r := Request{
			ID:      fmt.Sprintf("G%s%d-%d", carrier, day, k+1),
			Name:    fmt.Sprintf("%s %d", kinds[rng.Intn(len(kinds))], 100+rng.Intn(900)),
			Carrier: carrier, Flight: f.Number, From: f.From, To: f.To,
			Size:  Min + rng.Intn(most-Min+1),
			Asked: 70 + rng.Intn(230),
		}
		r.Quote = dollars(float64(low(f)) * (0.85 + 0.5*rng.Float64()))
		r.most = int64(float64(r.Quote) * (1 + Reach*rng.Float64()))
		r.early = int(float64(r.Size)*EarlyMost*rng.Float64() + 0.5)
		r.late = int(float64(r.Size)*LateMost*rng.Float64() + 0.5)
		r.lateAt = 1 + rng.Intn(LateWindow)
		if r.Size-r.early < Min {
			// Frontier's page says "Groups that reduce to fewer than 10
			// passengers must cancel." The group gives each seat back
			// when its names are due.
			r.early, r.late = r.Size, 0
		}
		out = append(out, r)
	}
	return out
}

// dollars is an amount in cents, up to the next whole dollar.
func dollars(cents float64) int64 {
	return int64(math.Ceil(cents/100-1e-9)) * 100
}

// Expected is the seats of the group that the desk expects to fly.
func (r Request) Expected() int {
	return int(math.Ceil(float64(r.Size)*Materialise - 1e-9))
}

// Displaced is the passengers that the group keeps off the flight: the
// seats that the group is expected to fly, less the seats that the
// flight had empty at departure on the last day that was sold.
func (r Request) Displaced(v View) int {
	if v.Seats <= 0 {
		return 0
	}
	return max(0, r.Expected()-max(0, v.Seats-v.Booked))
}

// MinFare is the least that the group must pay for each seat to earn
// what its seats earn without it, in cents: the fares of the passengers
// that it displaces, at the flight's mean fare, divided by the seats that
// the group is expected to fly, up to the next dollar. It is 0 when the
// flight has the seats empty.
func (r Request) MinFare(v View) int64 {
	d := r.Displaced(v)
	if d == 0 || v.Booked <= 0 {
		return 0
	}
	mean := float64(v.Fares) / float64(v.Booked)
	return dollars(float64(d) * mean / float64(r.Expected()))
}

// CounterPrice is what a counter-offer asks for each seat: the least
// that the group must pay, or the quote and CounterOver of it, whichever
// is more, in whole dollars.
func (r Request) CounterPrice(v View) int64 {
	return max(r.MinFare(v), dollars(float64(r.Quote)*(1+CounterOver)))
}

// Default is the answer that a carrier gives when no seat answers. It
// accepts at the quote when the quote is the least that the group must
// pay or more. It makes a counter-offer when that least is no more than
// Reach over the quote. If not, it refuses.
func (r Request) Default(v View) string {
	least := r.MinFare(v)
	switch {
	case r.Quote >= least:
		return Accept
	case float64(least) <= float64(r.Quote)*(1+Reach):
		return Counter
	}
	return Refuse
}

// Takes reports whether the group pays a price for each seat.
func (r Request) Takes(price int64) bool { return price <= r.most }

// Outcome is what the group does with its seats when it has them: the
// seats that it gives back before its names are due, the seats that it
// gives back after, and the days before departure at which those come
// back.
func (r Request) Outcome() (early, late, lateAt int) { return r.early, r.late, r.lateAt }

// Held is a group that a carrier accepted: the request, and the price
// for each seat that the 2 agreed, in cents.
type Held struct {
	Request
	Fare int64 `json:"fare"`
}

// Answer settles a request with a carrier's answer. held is false when
// the carrier refused, or when the group did not take the counter-offer.
func (r Request) Answer(answer string, v View) (h Held, held bool) {
	switch answer {
	case Accept:
		return Held{Request: r, Fare: r.Quote}, true
	case Counter:
		if price := r.CounterPrice(v); r.Takes(price) {
			return Held{Request: r, Fare: price}, true
		}
	}
	return Held{}, false
}
