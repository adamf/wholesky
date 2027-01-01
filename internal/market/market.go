// Package market is the people who buy the tickets: who a traveller is,
// what they will pay, what a fare's conditions cost them, and which of
// the offers in front of them they take.
//
// The model is the passenger choice model of the Passenger Origin
// Destination Simulator, the simulator Boeing built and MIT has run
// since 1994 to test revenue management systems against each other, as
// Peter Belobaba's lectures for MIT course 16.75J describe it. It is
// used here because it is the one published model with its constants
// that has been shown to make competing airlines' systems behave like
// the real ones. A traveller is a business or a leisure traveller. Each
// has a most they will pay, drawn so that half of leisure travellers
// will pay 1.2 times the lowest fare and half of business travellers
// three times a base two and a half times higher. Each puts a price on
// a fare's restrictions: the Saturday night away, the money that cannot
// be had back, the fee to change. Each puts a price on a connection, on
// leaving at another hour than the one wanted, and on flying an airline
// that is not theirs. A traveller throws out the offers that cost more
// than they will pay and takes the one whose fare plus all those prices
// is least. One airline's closed class is then another airline's
// booking, and a fare cut wins the travellers it was aimed at.
//
// The constants PODS publishes are used as published. The ones it does
// not publish -- the booking curves by day, the cost of an hour, how
// much loyalty is worth, who books where -- are estimates and say so.
package market

import (
	"math"
	"math/rand"

	"github.com/adamf/wholesky/internal/cabins"
)

// Kind is the kind of traveller.
type Kind int

const (
	Leisure Kind = iota
	Business
)

func (k Kind) String() string {
	if k == Business {
		return "business"
	}
	return "leisure"
}

// The channels a traveller books through.
const (
	Direct = "direct" // the carrier's own site, app or call centre
	OTA    = "ota"    // an online travel agency
	TMC    = "tmc"    // a travel management company, for an employer
	Agency = "agency" // a travel agent
)

// Traveller is one person, or one party, wanting to make one trip.
type Traveller struct {
	Kind  Kind
	Party int
	// Children is how many of the party are children of 2 to 11 years,
	// each in a seat. Infant says that the party has an infant under 2
	// years on an adult's lap, with no seat. The advance sales draw them
	// for a traveller before they sell (fill.partyKinds), so that each
	// count of the sale has the fare of each kind (internal/laws, fare.go).
	// Draw leaves them at 0.
	Children int
	Infant   bool
	// Lead is how many days before departure they buy.
	Lead int
	// RoundTrip says they come back, after Stay days; SaturdayNight says
	// the stay they want holds one already.
	RoundTrip     bool
	Stay          int
	SaturdayNight bool
	// Channel is where they shop; Account the contract their employer
	// has, when it has one.
	Channel string
	Account string
	// Cabin is the cabin that the traveller shops in where a seller shows
	// 1 cabin at a time: "" for the main cabin, "W" for premium economy,
	// "C" for business, "F" for first. The traveller chooses it (Pick).
	Cabin string
	// Comfort is what 1 hour in a seat with the room of 1 more main cabin
	// seat is worth to the traveller, in cents.
	Comfort int64
	// Paid is the highest cabin that the traveller's employer pays for,
	// and PaidFrom the minutes of flight from which it does. A traveller
	// with no such employer has "".
	Paid     string
	PaidFrom int
	// Most is the most they will pay for one direction, in cents.
	Most int64
	// What a restriction costs them, in cents: a Saturday night they did
	// not want, a fare they cannot get back, a fee to change.
	SaturdayCost, NonRefundableCost, ChangeCost int64
	// What the journey costs them beyond the fare: a connection, each
	// hour off the departure time they wanted, booking outside their own
	// channel.
	ConnectionCost, HourCost, SwitchCost int64
	// Preferred is the departure they want, in minutes of the day.
	Preferred int
	// Loyal is the carrier whose programme they belong to, and
	// LoyaltyValue what flying it is worth to them; a partner of that
	// carrier is worth half.
	Loyal        string
	LoyaltyValue int64
	// Number is their number in that programme, in a world whose carriers
	// run programmes (internal/loyalty). Flying the carrier is then worth
	// to them what the miles of each fare are worth (Offer.Reward), and
	// LoyaltyValue is nothing.
	Number string
}

// The published PODS constants.
const (
	// A leisure traveller's willingness to pay starts at the lowest fare
	// and half will pay 1.2 times it; a business traveller's starts at
	// 2.5 times the lowest fare and half will pay three times that.
	leisureMult  = 1.2
	businessBase = 2.5
	businessMult = 3.0
	// The mean cost of each restriction as a multiple of the lowest fare,
	// from the PODS example structure with a lowest fare of 200 dollars:
	// Saturday night 450 business and 350 leisure, non-refundable 150 and
	// 50, change fee 150 and 50.
	satBusiness, satLeisure       = 2.25, 1.75
	nonrefBusiness, nonrefLeisure = 0.75, 0.25
	changeBusiness, changeLeisure = 0.75, 0.25
	// A connection is a path quality index of 3 against a nonstop's 1.
	pathSteps = 2
)

// Estimates: what PODS has and does not print.
const (
	// The unit cost of path quality as a share of the lowest fare.
	pathBusiness, pathLeisure = 0.30, 0.10
	// An hour off the wanted departure, as a share of the lowest fare.
	hourBusiness, hourLeisure = 0.08, 0.03
	// The spread of each restriction's cost around its mean.
	spread = 0.30
	// Booking outside one's own channel: a traveller whose company books
	// through a travel management company pays in trouble to go round it
	// (moving a booking off the distribution system cost the large
	// agencies about fifteen dollars); a leisure traveller hardly at all.
	switchBusiness, switchLeisure = 2000, 300
)

// leisureCurve and businessCurve are the share of each kind's bookings
// made by each number of days before departure: the PODS time frames,
// with the shares read from its booking-curve chart and shaped to "about
// half of business demand inside two weeks". Estimates.
var curveDays = []int{63, 56, 49, 42, 35, 31, 28, 24, 21, 17, 14, 10, 7, 5, 3, 1, 0}
var leisureCurve = []float64{.08, .15, .22, .30, .39, .46, .53, .61, .68, .76, .83, .90, .94, .97, .99, 1, 1}
var businessCurve = []float64{.01, .03, .05, .08, .12, .16, .20, .26, .32, .41, .50, .63, .75, .85, .93, .98, 1}

// lead draws the days before departure a traveller buys.
func lead(rng *rand.Rand, k Kind) int {
	curve := leisureCurve
	if k == Business {
		curve = businessCurve
	}
	// curve[i] is the share who have booked by curveDays[i] days out, so
	// a draw between curve[i-1] and curve[i] is a traveller who books from
	// curveDays[i] days out up to the day before curveDays[i-1].
	u := rng.Float64()
	for i, c := range curve {
		if u > c {
			continue
		}
		lo := curveDays[i]
		if i == 0 {
			// The earliest bookers: nine weeks to five months out.
			return lo + rng.Intn(90)
		}
		hi := curveDays[i-1] - 1
		if hi <= lo {
			return lo
		}
		return lo + rng.Intn(hi-lo+1)
	}
	return 0
}

// Mix says who a market's travellers are and where they book.
type Mix struct {
	// Business is the share of travellers on business: about a third on
	// a short business route, a fifth on long haul. An estimate.
	Business float64
	// Channels is where each kind books, as shares that add to one, in
	// the order Direct, OTA, TMC, Agency.
	Leisure, Corporate [4]float64
	// Comfort is the mean of what 1 hour in a seat with the room of 1
	// more main cabin seat is worth to a traveller, in cents.
	Comfort float64
	// PaidPremium and PaidBusiness are the shares of the travellers on
	// business whose employer pays for premium economy, and for business,
	// on a flight of PaidFrom minutes or more.
	PaidPremium, PaidBusiness float64
	PaidFrom                  int
}

// The choice of a cabin. Each number is the world's own, and
// docs/business.md says what holds it ("Who chooses which cabin").
const (
	// comfortMean is the mean of what 1 hour in a seat with the room of 1
	// more main cabin seat is worth to a traveller, in cents.
	comfortMean = 18000
	// paidPremium and paidBusiness are the shares of the travellers on
	// business whose employer pays for premium economy, and for business,
	// on a long flight. paidFrom is the minutes of such a flight.
	paidPremium, paidBusiness = 0.25, 0.35
	paidFrom                  = 6 * 60
	// paidWorth multiplies the worth of a cabin that the employer pays
	// for: the money is not the traveller's.
	paidWorth = 10
)

// Worth is what a seat in a cabin is worth to the traveller over a seat
// in the main cabin on 1 flight, in cents. It is the hours of the flight,
// multiplied by the room of the seat over 1 main cabin seat, multiplied
// by what an hour of that room is worth to the traveller. room is the
// seat's room in main cabin seats (cabins.Room). A cabin that the
// traveller's employer pays for on the flight is worth paidWorth times
// as much.
func (t Traveller) Worth(cab string, minutes int, room float64) int64 {
	if room <= 1 || minutes <= 0 {
		return 0
	}
	w := float64(t.Comfort) * float64(minutes) / 60 * (room - 1)
	if t.Pays(cab, minutes) {
		w *= paidWorth
	}
	return int64(w)
}

// ComfortAt is what 1 hour of room is worth, in cents, to the traveller
// at the place u among the travellers, from 0 to 1, in the order of that
// worth. With below over 0 the travellers are those to whom an hour is
// worth less than below cents: the travellers who did not take an offer
// at that worth. It is the draw of Draw, for a passenger whose traveller
// is not on the record.
func ComfortAt(u, below float64) int64 {
	share := 1.0
	if below > 0 {
		share = 1 - math.Exp(-below/comfortMean)
	}
	return int64(comfortMean * -math.Log(1-u*share))
}

// Pays reports whether the traveller's employer pays for a cabin on a
// flight of some minutes: the cabin of the employer's policy and each
// cabin behind it.
func (t Traveller) Pays(cab string, minutes int) bool {
	return t.Paid != "" && minutes >= t.PaidFrom && cab != cabins.Main && cab != "" && !cabins.Higher(cab, t.Paid)
}

// CabinOffer is the lowest price of 1 cabin for a trip, as a traveller
// who picks a cabin sees it.
type CabinOffer struct {
	Cabin string
	// Price is the lowest price of the cabin for one direction, in cents.
	Price int64
	// Worth is what the cabin's seats are worth to the traveller over the
	// main cabin on the flights of the trip (Worth).
	Worth int64
}

// Pick is the cabin that the traveller shops in, where a seller shows 1
// cabin at a time: the cabin whose lowest price less its worth is least,
// among those whose price the traveller will pay. It is "" for the main
// cabin, and for a traveller who will pay for none.
func (t Traveller) Pick(offers []CabinOffer) string {
	best, bestCost := "", int64(0)
	found := false
	for _, o := range offers {
		if o.Price > t.Most {
			continue
		}
		if c := o.Price - o.Worth; !found || c < bestCost {
			best, bestCost, found = o.Cabin, c, true
		}
	}
	if best == cabins.Main {
		return ""
	}
	return best
}

// MixFor is the travellers of a market by the part of the world it is
// in. Where travellers book is from carriers' reports and court
// findings: US network carriers sold 55 to 65 per cent direct in 2019 to
// 2024, and the indirect ticket carried about 1.5 times the fare, which
// is the business traveller booking through a travel management
// company. Elsewhere agencies hold more. Estimates around those.
func MixFor(region string, longHaul bool) Mix {
	m := Mix{Business: 0.30, Leisure: [4]float64{0.60, 0.30, 0.00, 0.10}, Corporate: [4]float64{0.35, 0.08, 0.52, 0.05}}
	// Who sits at the front is each traveller's choice (Worth).
	m.Comfort, m.PaidPremium, m.PaidBusiness, m.PaidFrom = comfortMean, paidPremium, paidBusiness, paidFrom
	if longHaul {
		m.Business = 0.20
	}
	switch region {
	case "North America", "Europe", "Oceania", "":
	default:
		m.Leisure = [4]float64{0.40, 0.30, 0.00, 0.30}
		m.Corporate = [4]float64{0.25, 0.10, 0.40, 0.25}
	}
	return m
}

var channels = [4]string{Direct, OTA, TMC, Agency}

// Draw makes a traveller for a market whose lowest regular fare is base
// cents one way.
func Draw(rng *rand.Rand, base int64, mix Mix) Traveller {
	t := Traveller{Kind: Leisure, Party: 1}
	if rng.Float64() < mix.Business {
		t.Kind = Business
	}
	b := float64(base)
	// The most they will pay: P(pay at least f) falls by half for each
	// (mult - 1) x base over the starting fare.
	start, step := b, (leisureMult-1)*b
	if t.Kind == Business {
		start, step = businessBase*b, (businessMult-1)*businessBase*b
	}
	t.Most = int64(start + step*(-math.Log2(1-rng.Float64())))
	cost := func(mean float64) int64 {
		v := mean * b * (1 + spread*rng.NormFloat64())
		if v < 0 {
			v = 0
		}
		return int64(v)
	}
	shares := mix.Leisure
	if t.Kind == Business {
		t.SaturdayCost, t.NonRefundableCost, t.ChangeCost = cost(satBusiness), cost(nonrefBusiness), cost(changeBusiness)
		t.ConnectionCost, t.HourCost, t.SwitchCost = int64(pathSteps*pathBusiness*b), int64(hourBusiness*b), switchBusiness
		shares = mix.Corporate
		// Business travel is day trips and short stays, home for the
		// weekend: one stay in five holds a Saturday night.
		t.RoundTrip = rng.Float64() < 0.80
		t.Stay = 1 + rng.Intn(4)
		t.SaturdayNight = rng.Float64() < 0.20
		// Morning and evening.
		t.Preferred = []int{7 * 60, 8 * 60, 17 * 60, 18 * 60}[rng.Intn(4)] + rng.Intn(60)
	} else {
		t.SaturdayCost, t.NonRefundableCost, t.ChangeCost = cost(satLeisure), cost(nonrefLeisure), cost(changeLeisure)
		t.ConnectionCost, t.HourCost, t.SwitchCost = int64(pathSteps*pathLeisure*b), int64(hourLeisure*b), switchLeisure
		t.RoundTrip = rng.Float64() < 0.70
		t.Stay = 3 + rng.Intn(12)
		t.SaturdayNight = rng.Float64() < 0.75
		t.Preferred = 6*60 + rng.Intn(14*60)
		// Holidays are taken together.
		switch r := rng.Float64(); {
		case r < 0.45:
			t.Party = 2
		case r < 0.60:
			t.Party = 3
		case r < 0.68:
			t.Party = 4
		}
	}
	if t.SaturdayNight && t.Stay < 2 {
		t.Stay = 2
	}
	// What room is worth to the traveller: an exponential draw around
	// the mean. PODS has 1 cabin, so this part is the world's own.
	t.Comfort = int64(mix.Comfort * -math.Log(1-rng.Float64()))
	if u := rng.Float64(); t.Kind == Business {
		// Who pays: the employer of some travellers on business pays for
		// a cabin in front on a long flight.
		switch {
		case u < mix.PaidBusiness:
			t.Paid, t.PaidFrom = cabins.Business, mix.PaidFrom
		case u < mix.PaidBusiness+mix.PaidPremium:
			t.Paid, t.PaidFrom = cabins.PremiumEconomy, mix.PaidFrom
		}
	}
	t.Lead = lead(rng, t.Kind)
	u := rng.Float64()
	for i, s := range shares {
		if u < s || i == 3 {
			t.Channel = channels[i]
			break
		}
		u -= s
	}
	if t.Channel == TMC && rng.Float64() < 0.6 {
		t.Account = "CORP"
	}
	return t
}

// A traveller whom a departure turns away may take another departure of
// the same carrier on the same day. Airlines call that recapture, and
// the share of travellers who do so the recapture rate. Practitioners
// report rates of 15 to 55 percent (Ja and others, 2001, as later
// papers on recapture cite them). The rate falls as the other departure
// is less like the one wanted. The Passenger Origin Destination
// Simulator adds a replanning cost to a path that is not at the time
// the traveller wants (Carrier, 2003). No source that was read gives the
// rate by the hours between the 2 departures. The numbers here are this
// world's. They put the top of the reported range at a departure at the
// same hour. They put the bottom of it at 8 hours away for a leisure
// traveller and at 4 hours away for a business traveller.
const (
	// recaptureMost is the share of travellers who take another
	// departure of the carrier that leaves at the hour they wanted.
	recaptureMost = 0.55
	// The hours over which that share falls by half.
	recaptureHalfBusiness, recaptureHalfLeisure = 2.0, 4.0
	// recaptureDay is the most a traveller moves: the day is the same.
	recaptureDay = 24 * 60
)

// Moves is how far a traveller whom a departure turns away will move to
// another departure of the same carrier, in minutes before or after the
// departure wanted. u is the traveller's own draw from 0 to 1. The share
// of travellers who will move m minutes is recaptureMost, halved for
// each half-life of their kind in m. ok is false for a traveller who
// takes no other departure.
func (t Traveller) Moves(u float64) (minutes int, ok bool) {
	if u >= recaptureMost {
		return 0, false
	}
	half := recaptureHalfLeisure
	if t.Kind == Business {
		half = recaptureHalfBusiness
	}
	if u <= 0 {
		return recaptureDay, true
	}
	return min(int(60*half*math.Log2(recaptureMost/u)), recaptureDay), true
}

// Offer is one way to make the trip at one price.
type Offer struct {
	// Carriers are the airlines that fly it, the first being the one that
	// sells it.
	Carriers []string
	// Connections is how many times the traveller changes aircraft.
	Connections int
	// Depart is the departure, in minutes of the day.
	Depart int
	// Price is what one traveller pays for one direction, in cents, taxes
	// and the carrier's own fees in.
	Price int64
	// What the fare allows.
	Refundable    bool
	ChangeFee     bool
	SaturdayNight bool // the fare wants one
	// NoChanges says the offer is of a brand that allows no change at all.
	// It costs the traveller the price of a change fee a second time: the
	// traveller who must change loses the whole fare. The factor is the
	// world's own.
	NoChanges bool
	// Fees is what the traveller will pay the carrier beside the fare for
	// what the traveller needs and the offer's brand does not include, in
	// cents: the carrier's price of a seat chosen in advance.
	Fees int64
	// Channel is where the offer is bought; it differs from the
	// traveller's own when the carrier is not sold there.
	Channel string
	// Partner says a carrier of the traveller's own programme's alliance
	// flies it, when the seller is not that carrier itself.
	Partner bool
	// Bonus is what the place a channel gives the offer on its display is
	// worth, in cents: the seller is paid to show it first.
	Bonus int64
	// Comfort is what the seats of the offer's cabin are worth to this
	// traveller over seats in the main cabin, in cents (Worth). It is in
	// what the offer costs the traveller in all. It is not in what the
	// traveller will pay: the most that a traveller pays is the budget of
	// the traveller, or of the employer.
	Comfort int64
	// Reward is what the miles that the offer earns are worth to this
	// traveller, in cents, when the traveller is a member of the seller's
	// programme (internal/loyalty, Worth). The traveller has that part of
	// the price back: the price less the reward is what the traveller
	// holds against the most that the traveller will pay.
	Reward int64
}

// Cost is what an offer costs a traveller in all: the price and the
// price they put on everything about it they would rather not have. ok
// is false when the fare is more than they will pay.
func (t Traveller) Cost(o Offer) (cost int64, ok bool) {
	if o.Price-o.Reward > t.Most {
		return 0, false
	}
	cost = o.Price + int64(o.Connections)*t.ConnectionCost
	if !o.Refundable {
		cost += t.NonRefundableCost
	}
	if o.ChangeFee {
		cost += t.ChangeCost
	}
	if o.NoChanges {
		cost += t.ChangeCost
	}
	cost += o.Fees
	if o.SaturdayNight && !t.SaturdayNight {
		// They can have the fare by staying over a weekend they did not
		// plan to.
		cost += t.SaturdayCost
	}
	off := o.Depart - t.Preferred
	if off < 0 {
		off = -off
	}
	cost += int64(off) * t.HourCost / 60
	if o.Channel != t.Channel {
		cost += t.SwitchCost
	}
	cost -= o.Bonus + o.Reward + o.Comfort
	if t.Loyal != "" && len(o.Carriers) > 0 {
		switch {
		case o.Carriers[0] == t.Loyal:
			cost -= t.LoyaltyValue
		case o.Partner:
			cost -= t.LoyaltyValue / 2
		}
	}
	return cost, true
}

// Choose is the offer a traveller takes: the one that costs them least
// in all among those they will pay for, or -1 when there is none.
func (t Traveller) Choose(offers []Offer) int {
	best, bestCost := -1, int64(0)
	for i, o := range offers {
		c, ok := t.Cost(o)
		if !ok {
			continue
		}
		if best < 0 || c < bestCost {
			best, bestCost = i, c
		}
	}
	return best
}

// Sells reports whether a booking class is of the cabin that the
// traveller shops in (Cabin). The classes of each cabin are the world's
// table (internal/cabins).
func (t Traveller) Sells(class string) bool {
	want := t.Cabin
	if want == "" {
		want = cabins.Main
	}
	return cabins.Of(class) == want
}

// Join enrols a traveller in a carrier's programme. Business travellers
// mostly belong to one, and what it is worth to them is an estimate: 15
// per cent of the lowest fare, which is about the fare premium a
// dominant carrier keeps at its own hub.
func (t *Traveller) Join(rng *rand.Rand, carrier string, base int64) {
	share := 0.25
	if t.Kind == Business {
		share = 0.65
	}
	if carrier == "" || rng.Float64() >= share {
		return
	}
	t.Loyal = carrier
	t.LoyaltyValue = base * 15 / 100
}
