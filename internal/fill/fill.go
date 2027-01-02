// Package fill writes the bookings a day already has before the day runs.
//
// The demand generator books the way a day of travel books: sells arriving
// through the distribution systems as the clock runs. That is the right
// shape for the trickle on the day, and the wrong one for the load a flight
// carries: on the morning of a real travel day nearly every seat that will
// fly was sold weeks ago. This package is those weeks. It reads a compiled
// schedule and produces, for each operating carrier, the records that would
// be holding seats at midnight -- parties, itineraries that connect on legs
// that actually connect, classes, special service requests, tickets, the
// carrier's own locator and the selling channel's -- deterministically from
// a seed, so a day can be filled again after it has been purged and come
// out the same.
//
// Who holds those seats is decided by the same market the day's own
// travellers are (internal/market). For each flight a pool of travellers
// is drawn, and they buy in the order they would have: the ones who book
// months ahead first. Each takes the fare that costs them least among
// those the rules will sell that far out, in the channel they shop in,
// in a class the flight's nested limits still have room in, or goes
// without when every fare left is more than they will pay. So the early
// leisure travellers take the deep discounts until those close, the
// later ones pay more, and the seats the limits held back go to the
// travellers who book in the last week at the fares that week sells.
// What a flight carries and what it earned both come out of that, and a
// carrier that raises its fares fills fewer seats.
//
// It writes only the carrier's book of record. A record sold through a
// distribution system carries that system's locator, but the system's own
// copy is not written: the recorded day treats what was sold before the day
// as already at the carrier, which is where check-in and the name list
// read it from.
package fill

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/fare"
	"github.com/adamf/jetway/pkg/inventory"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// Options shape a fill.
type Options struct {
	// LoadFactor is the load that the flights fly, as a carrier's report
	// has it: the share of the seats with a passenger who comes and has a
	// seat. The pool of each flight is drawn for it (pool), and the
	// bookings at midnight are more than it by the passengers who do not
	// come. Flights vary around it. Zero fills nothing.
	LoadFactor float64
	// Seed makes the fill reproducible; the same seed fills the same day.
	Seed int64
	// Day is the flown date: segments depart on it and carry its wire date.
	Day time.Time
	// Clock is the minute of the day at which a flight leaves by the clock
	// of its airport. A traveller books at a minute of a day that is no
	// later than that hour. Unset, it is the flight's own minute, which is
	// a minute of the UTC day.
	//
	// Until 1 January 2027 the fill read the flight's own minute in each
	// world. A world whose carrier begins its day 9 hours after 00:00 UTC
	// has a flight of 19:00 at the minute 240, so its bookings were made
	// at other minutes than in the same world at 00:00 UTC. The desk that
	// moves the passengers of a cancelled flight takes the first booked
	// first: it moved another passenger to the last seat, and the day had
	// another refund.
	Clock func(f world.Flight) int
	// Hour, when set, is the hour of the day at which a flight leaves, 0
	// to 23, by the clock of its airport: the bands of the load by the
	// hour are by that clock. Unset, the hour is of the UTC clock, as the
	// minutes of a schedule by the UTC clock are.
	Hour func(f world.Flight) int
	// Channels are the distribution systems that sold the records, by
	// designator; Direct is the share sold by the carrier itself. Default
	// 1G, 1S, 1A and a quarter direct.
	Channels []string
	Direct   float64
	// Connecting is the share of parties whose trip continues onto a second
	// leg of the same carrier from where the first one lands, where one
	// connects. Default a fifth. With a tariff, such a party takes the
	// first of up to 4 onward flights that sells it the whole trip, and
	// does not travel when none does.
	Connecting float64
	// Batch is how many records reach the sink at once. Default 2000.
	Batch int
	// Marketed is the share of a codeshare leg's parties sold under the
	// marketing carrier's code rather than the operator's. Default nine in
	// ten: a regional flying for a major sells almost nothing itself.
	Marketed float64
	// Cabins is the seats a flight offers by compartment, so a party is put
	// in a cabin that has room for it on every leg: the business share of
	// a Hawaii widebody is not the business cabin's size. Nil is one
	// economy cabin of the flight's seats.
	Cabins func(f world.Flight) map[string]int
	// Cellos is the share of parties travelling with an instrument too
	// precious for the hold. It rides in a seat of its own, booked as a
	// name of its own -- SURNAME/CBBG -- with the SSR that tells the
	// airport what is sitting in 14C. Default one party in three thousand.
	Cellos float64
	// Secret is the locator secret convention the carriers' systems use, so
	// filled locators are allocated from the same permutation as live ones
	// and cannot collide with them: the fill takes counters from the top of
	// the space, live selling from the bottom.
	Secret func(code string) []byte
	// Accounting gives a carrier's three-digit accounting code, which leads
	// its ticket numbers. Default derives one from the designator.
	Accounting func(code string) string
	// Tariff, when set, is the fares the travellers are shown and prices
	// every record as of the day it was booked: the fare basis on the
	// segment, the money on the record and on the coupons. Without one the
	// classes are drawn at random and nothing is priced.
	Tariff fare.Tariff
	// Base is a market's lowest regular fare in cents, from which a
	// traveller's willingness to pay is measured. Nil takes it from the
	// carrier's own full fare.
	Base func(origin, destination string, km int) int64
	// Mix is a market's travellers. Nil is the default mix for the
	// market's length.
	Mix func(origin, destination string, km int) market.Mix
	// Offered reports whether a carrier is sold in a channel. Nil is
	// everywhere.
	Offered func(carrier, channel string) bool
	// Seller names who sold a record that the carrier did not sell
	// itself: the agency's number, the distribution system it booked
	// through, and whether it booked over a direct connection to the
	// carrier, in which case no system's locator is on the record. Nil
	// leaves the agent a number of the system's own.
	Seller func(rng *rand.Rand, kind, carrier string, f world.Flight) (agent, system string, connected bool)
	// Connect is the least time a passenger needs between two flights at
	// the station where the first lands, in minutes: the minimum
	// connecting time. Nil is 45 minutes everywhere.
	Connect func(in, out world.Flight) int
	// Share scales a flight's pool of travellers: over one for a carrier
	// priced under the others in its market, under one for a carrier priced
	// over them. Nil is one.
	Share func(f world.Flight) float64
	// RM, when set, is the carriers' revenue management memory. Each
	// flight's booking window is written to it, frame by frame: which
	// class was the lowest on sale, for what share of the travellers who
	// looked, and what was sold. A flight whose record is long enough
	// (rm.Warm departures) is sold under the limits its own record sets,
	// worked out again at the start of each time frame. A flight without
	// one is sold under the tariff's fixed limits. Nil keeps no record and
	// sells every flight under the fixed limits.
	RM *rm.Memory
	// Remembered says the records already hold this day's booking
	// windows, as when a day is filled a second time: the flights are
	// sold under the records and nothing is added to them.
	Remembered bool
	// Dry sells the day and writes no records: the sink is not called.
	// The carriers' revenue management still gets its record, which is
	// what a burn-in is for, and the plan still counts what was sold.
	// Nobody flies a dry day, so the fill also tells each cabin's record
	// who came: on a day that is flown, departure control does that.
	Dry bool
	// Overbooks reports whether a carrier overbooks. A carrier that does
	// lets its main cabin hold more bookings than seats, by what the
	// cabin's record of who came allows (rm.Cabin.Authorize). Nil is
	// rm.Overbooks: every carrier but the 2 that say they do not. It needs
	// RM.
	Overbooks func(carrier string) bool
	// KindRule, when set, is the fares of children and infants on the
	// flights of a trip: the rule of the kind of market (laws.KindRuleOf).
	// With none, Day takes it from the countries of the manifest's
	// airports: a trip with each airport in the United States has the
	// fares that carriers file there.
	KindRule func(legs []world.Flight) laws.KindRule
	// International reports whether a flight crosses a border, for the
	// prices of the extras its passengers buy. Nil is taken from the
	// manifest's airports.
	International func(f world.Flight) bool
	// DeniedCost is what a carrier counts a denied boarding to cost it
	// when it sets a limit, in units of the cabin's average fare. Zero is
	// rm.DeniedCost.
	DeniedCost float64
	// Strategy, when set, is how a carrier's analyst has a flight sold,
	// over what the flight's record sets (rm.Strategy): the seats held
	// back for higher fares, the bookings taken over the seats, and the
	// lowest class on sale. It needs RM.
	Strategy func(f world.Flight) rm.Strategy
	// CabinStrategy, when set, is the strategy for 1 cabin of a flight
	// (rm.Plan.ForCabin). Nil sells each cabin under Strategy.
	CabinStrategy func(f world.Flight, cabin string) rm.Strategy
	// Oversold reports what a carrier's airport does with a passenger
	// whose cabin has no seat: whether it seats the passenger in a cabin
	// in front, and in a cabin behind when none in front has a seat
	// (rm.Plan.OversoldMoves). Nil does both.
	Oversold func(carrier string) (up, down bool)
	// Upgrades is a carrier's offer of a seat in the next cabin in front
	// for a price (rm.Upgrades). Nil makes no offer. It needs RM.
	Upgrades func(carrier string) rm.Upgrades
	// Rules, when set, is the rules of a carrier's analyst's own plan
	// for a flight (rm.Selling): the bookings each class may hold, the
	// bookings the cabin may take, the lowest class sold, the price of a
	// seat and a change to the forecast, each for a part of the booking
	// window. They stand over the record's answer and over Strategy.
	Rules func(f world.Flight) *rm.Selling
	// Network reports whether a carrier's network programme prices its
	// legs in the booking window (rm.Memory.Prices). A trip over 2 legs
	// is then sold when its fare is worth the 2 legs' prices together,
	// and it is nested on each leg by what it is worth there: its fare
	// less the other leg's price. Nil prices nothing, and a trip over 2
	// legs is sold when its class is on sale on both. It needs RM.
	Network func(carrier string) bool
	// Prices, when set, gives a carrier's network prices where they are
	// already worked out, as in a trial that sells several days from
	// the same records. Nil, or a nil answer, works them out.
	Prices func(carrier string) *rm.Prices
	// Forecaster, when set, is how a carrier's records are read for
	// this fill, in place of how the carrier reads them. A trial uses it
	// to try another forecaster and leave the carrier's as it is.
	Forecaster func(carrier string) (inventory.Method, bool)
	// Trial sells the day to see what it would do and leaves the
	// carriers' records as they are: nothing is added to them, and no
	// limit is kept. The limits are worked out from the records and the
	// strategy, as on a day that counts. It is used with Dry.
	Trial bool
	// Learn, with Trial, has the day go into the records as a day that
	// counts does: each booking window is added to its flight's record
	// and to its trips', and the limit is kept. The travellers are still
	// a trial's, drawn for each flight from the flight's own seed. A
	// trial uses it for the days that an arm learns from, with RM a copy
	// of the carrier's records: 2 arms that learn in 2 copies then meet
	// the same travellers on each day.
	Learn bool
	// Each, when set, is told what each flight did when its booking
	// window has closed. It is called from the carrier's own goroutine.
	Each func(f world.Flight, r Result)
	// Workers is how many carriers are filled at one time. The records
	// are the same for any number: each carrier's fill draws from its own
	// seed and takes its locators from its own part of each channel's
	// space. Zero fills the carriers one after another, in designator
	// order, when the fill writes records, and one for each processor
	// when it is dry. Above 1, the sink is called from several goroutines
	// at one time: never twice at one time for the same carrier, and a
	// carrier's own records in the same order each time. A negative
	// number is one for each processor.
	Workers int
	// Done, when set, is told when a carrier's fill has ended.
	Done func(carrier string)
	// Pool is how many travellers consider a flight for each seat that it
	// is meant to fly full, for a carrier of a kind that sells by brand: a
	// carrier whose default ladder has brands (brand.Default). Zero is the
	// package's own figure, which is also the figure of each other
	// carrier. BrandedPool is the figure for a world whose carriers sell by
	// brand. It goes by the carrier's kind and not by the ladder that the
	// carrier has on the day, so that the 2 arms of a trial meet the same
	// travellers, whatever ladder each arm has.
	Pool float64
	// Brands, when set, gives a carrier's ladder of brands
	// (internal/brand). A traveller is then shown each class that is on
	// sale as each brand that is filed on it, at the class's fare plus the
	// brand's step, and chooses 1. Nil, or an empty ladder, sells each
	// class at its fare as filed. It needs Tariff. A day that writes
	// records needs the tariff to file the same ladder, because the tariff
	// prices the records.
	Brands func(carrier string) brand.Ladder
	// Groups, when set, gives the groups that a carrier holds seats for on
	// the day's flights (groups.go). It needs Tariff.
	Groups func(carrier string) []Group
	// Awards, when set, has each carrier run its frequent flyer programme
	// (internal/loyalty, loyalty.go). It gives the share of the main
	// cabin of each flight that the carrier opens to awards, in per cent.
	// It needs Tariff.
	Awards func(carrier string) int
	// Found, when set with Awards, gives what the members of each
	// carrier's programme remember of the award seats that they found in
	// the days before: the share of their award wishes that were met,
	// from 0 to 1 (loyalty.Remember). The miles that a fare earns are
	// then worth a part of the fare to a member (loyalty.Worth), and the
	// carrier's partners buy miles (loyalty.Partners). Nil has the miles
	// worth nothing to a member, and the partners buy none.
	Found func(carrier string) float64
	// pool, when set, gives a flight's travellers in place of a draw, each
	// with the draws that are the traveller's own. A test sets it.
	pool func(f world.Flight) []drawn
}

// drawn is a traveller with the draws that are the traveller's own: what
// the traveller does about a connection, about coming, and about another
// departure when the one wanted is not sold. In a trial they are drawn
// with the traveller, so that the traveller is the same whatever the
// flight has sold.
type drawn struct {
	t             market.Traveller
	connect, come float64
	pick          int
	// move decides how far the traveller goes to another departure of
	// the carrier (market.Traveller.Moves).
	move float64
	// cancel decides whether the traveller cancels the booking before
	// the day, and when (tariff.Cancelled).
	cancel float64
	// need decides what the traveller needs of a brand beside its terms:
	// a seat chosen in advance (extras.Menu.WantsSeat). It is drawn only
	// where the carrier has a ladder or a programme. It is also the
	// traveller's number for the carrier's programme.
	need uint64
	// pulled says that the carrier's programme brought the traveller: a
	// member who shops the carrier for its miles (loyalty.Pulled).
	pulled bool
}

// BrandSales is what 1 brand sold: the seats booked in it at departure,
// and what their passengers paid, in cents.
type BrandSales struct {
	Seats int   `json:"seats"`
	Fares int64 `json:"fares"`
}

func addBrand(into map[string]BrandSales, code string, seats int, cents int64) {
	b := into[code]
	b.Seats, b.Fares = b.Seats+seats, b.Fares+cents
	into[code] = b
}

// pool is how many travellers consider a flight for each seat it is meant
// to fly full. Some find every fare left too dear and stay at home, and
// some who book do not come, so the pool is larger than the load.
// Measured over a filled world at the fares as filed, with each flight's
// limits set from its own record and the main cabins overbooked by the
// carriers that do so, 100 travellers in the pool put 66 passengers in
// seats. Some of the travellers whom a flight turns away take another
// departure of the carrier, which puts more of the pool in seats. Some
// bookings are cancelled before the day, which puts fewer. Before
// either, 100 travellers put 67 in seats. Before any traveller stayed
// away from a flight, the pool was 100 for each 80.
const pool = 1.0 / 0.684

// BrandedPool is the pool of a carrier that sells its main cabin as a
// ladder of brands. A basic brand costs less than the class's fare as
// filed, so more of the travellers who consider a flight will pay a fare
// of it, and fewer are needed for the same load. It is measured as pool
// is, by the same test, with the default ladders in force: 100 travellers
// in the pool put 71 passengers in seats.
const BrandedPool = 1.0 / 0.733

// CabinSales is what 1 cabin of a flight did, or 1 cabin of each flight
// of a day.
type CabinSales struct {
	// Seats is the cabin's seats and Limit the bookings it may hold.
	Seats int `json:"seats"`
	Limit int `json:"limit"`
	// Booked is the passengers booked in the cabin at departure. Those
	// who bought a seat in it as an upgrade are in it. Fares is what the
	// passengers who sit in the cabin paid for the leg in fares, in
	// cents. The fare of a passenger with an upgrade is in the fares of
	// the cabin that the passenger booked first.
	Booked int   `json:"booked"`
	Fares  int64 `json:"fares"`
	// NoShows is the booked passengers who do not come.
	NoShows int `json:"no_shows"`
	// Up is the passengers of the cabin whom the airport seats in a
	// cabin in front because this cabin has no seat. Down is those whom
	// it seats in a cabin behind, and Denied those with no seat.
	Up     int `json:"up"`
	Down   int `json:"down"`
	Denied int `json:"denied"`
	// Upgrades is the passengers who bought a seat in this cabin before
	// the day, with a booking in the cabin behind. UpgradeCents is what
	// they paid for the seats. It is revenue of the extras.
	Upgrades     int   `json:"upgrades"`
	UpgradeCents int64 `json:"upgrade_cents"`
}

// Plus is the sum of 2 counts of a cabin.
func (c CabinSales) Plus(o CabinSales) CabinSales { return c.plus(o) }

// Over is the count of n days as the mean of a day.
func (c CabinSales) Over(n int) CabinSales {
	if n <= 1 {
		return c
	}
	return CabinSales{Seats: c.Seats / n, Limit: c.Limit / n, Booked: c.Booked / n, Fares: c.Fares / int64(n), NoShows: c.NoShows / n,
		Up: c.Up / n, Down: c.Down / n, Denied: c.Denied / n, Upgrades: c.Upgrades / n, UpgradeCents: c.UpgradeCents / int64(n)}
}

func (c CabinSales) plus(o CabinSales) CabinSales {
	c.Seats, c.Limit, c.Booked, c.Fares, c.NoShows = c.Seats+o.Seats, c.Limit+o.Limit, c.Booked+o.Booked, c.Fares+o.Fares, c.NoShows+o.NoShows
	c.Up, c.Down, c.Denied = c.Up+o.Up, c.Down+o.Down, c.Denied+o.Denied
	c.Upgrades, c.UpgradeCents = c.Upgrades+o.Upgrades, c.UpgradeCents+o.UpgradeCents
	return c
}

// overflowDays is the days before departure from which a main cabin
// sells on the empty seats in front (rm.Strategy.Overflow). A paper of
// Escovar-Alvarez and Belobaba (2022) says that a carrier does this in
// the last part of the booking window alone. The 7 days are the world's
// own.
const overflowDays = 7

// upCand is a party that takes the carrier's offer of a seat in the next
// cabin in front when the carrier has a seat to offer.
type upCand struct {
	// rec is the party's record, which is written when the offer is
	// made. It is nil on a dry day.
	rec *pnr.PNR
	// from is the cabin that the party booked and to the cabin in front.
	from, to string
	party    int
	// cents is the price of 1 seat.
	cents int64
	// away says that the party does not come for the flight.
	away bool
	// frame and nest are where the cabin's limits count the booking.
	frame, nest int
}

// Result is what one flight's booking window did.
type Result struct {
	// Seats is the aircraft's seats and Limit the bookings its cabins
	// were authorised in all.
	Seats, Limit int
	// Booked is the passengers booked at departure. Fares is what the
	// leg earned in cents: what those passengers paid for it, a fare over
	// 2 legs counted by the distance of each, and Kept.
	Booked int
	Fares  int64
	// Cancelled is the seats of the bookings that were cancelled before
	// the day. They are not in Booked. Kept is the fares of those
	// bookings that the carrier did not give back, in cents: a fare that
	// cannot be refunded.
	Cancelled int
	Kept      int64
	// NoShows is the booked passengers who do not come, Boarded those
	// who fly, Denied those who come and have no seat, and Spoiled the
	// seats that leave empty from a cabin that had reached its limit.
	NoShows, Boarded, Denied, Spoiled int
	// Classes is the passengers booked by class.
	Classes map[string]int
	// Spilled is the travellers whom the flight's limits turned away: a
	// fare that they would pay was not on sale. Recaptured is the
	// passengers booked here whom another departure of the carrier had
	// turned away. They are in Booked.
	Spilled, Recaptured int
	// Target is the seats that the pool of the flight is drawn for. Pool
	// is the travellers of that pool who looked at the flight, as
	// passengers. Refused is those of them who bought nothing and whom no
	// limit turned away: each fare that the rules sell them is over what
	// they will pay, or the rules sell them none.
	Target, Pool, Refused int
	// Brands is the passengers booked by brand, with the leg's part of
	// what they paid, where the carrier has a ladder of brands.
	Brands map[string]BrandSales
	// MainSeats is the seats of the main cabin, and MainBooked the
	// passengers booked in it at departure.
	MainSeats, MainBooked int
	// Cabins is what each cabin of the flight did.
	Cabins map[string]CabinSales
	// Groups is what the groups on the flight did. Their passengers are
	// in Booked and their fares in Fares.
	Groups GroupSales
	// Loyalty is what the carrier's frequent flyer programme did on the
	// flight. The passengers with an award are in Booked, and what their
	// miles are in the accounts is in Loyalty and not in Fares.
	Loyalty loyalty.Sales
}

// Plan is what a fill produced.
type Plan struct {
	Carriers   int
	Flights    int
	Records    int
	Passengers int
	Seats      int // seats offered on the flights filled
	Connecting int // records with two legs
	// Marketed counts the records sold under a marketing carrier's code on
	// a leg another carrier flies: each is two records, one at each.
	Marketed int
	// Sold is the seats that the market's travellers hold at departure,
	// leg by leg, and Classes those seats by booking class. Fares is what
	// the booking windows earned in cents at the adult fare: what those
	// travellers were asked, and Kept.
	Sold    int
	Fares   int64
	Classes map[string]int
	// Cancelled is the seats of the bookings that were cancelled before
	// the day, leg by leg. They are not in Sold. Kept is the fares of
	// those bookings that the carriers did not give back, in cents: the
	// fares that cannot be refunded. Refunded is the fares given back.
	Cancelled      int
	Kept, Refunded int64
	// The day as it would fly, for the seats sold to the market's
	// travellers. NoShows is the booked passengers who do not come.
	// Boarded is those who fly. Denied is those who come and have no seat
	// in any cabin. Spoiled is the seats that leave empty from a cabin
	// that had reached its limit. Over is the bookings the cabins were
	// authorised above their seats.
	NoShows, Boarded, Denied, Spoiled, Over int
	// Cabins is what each cabin did, on the flights that the market's
	// travellers were sold. Up is the passengers whom the airport seats
	// in a cabin in front because their own has no seat, and Down those
	// whom it seats in a cabin behind.
	Cabins   map[string]CabinSales
	Up, Down int
	// Upgrades is the passengers who bought a seat in the next cabin in
	// front before the day, and UpgradeCents what they paid. That amount
	// is in Extras.
	Upgrades     int
	UpgradeCents int64
	// Extras is what the passengers who come buy beside the seat, in
	// cents, and ExtrasBy the same by service (internal/extras). Bags is
	// the bags they check and PaidBags those of them that pay a fee.
	Extras         int64
	ExtrasBy       map[string]int64
	Bags, PaidBags int
	// Shoppers is the passengers the menu was put to, flight by flight:
	// those who come.
	Shoppers int
	// Spilled is the travellers whom the limits of the flight they wanted
	// turned away: a fare that they would pay was not on sale. Recaptured
	// is those of them who took another departure of the carrier over the
	// same 2 airports. The others do not travel.
	Spilled, Recaptured int
	// Brands is the seats sold by brand, leg by leg, with what their
	// passengers paid, where a carrier has a ladder of brands. The seats
	// add up to the seats of Sold that were sold in a class with brands.
	Brands map[string]BrandSales
	// Groups is what the day's groups did. Their passengers are in Sold
	// and their fares in Fares.
	Groups GroupSales
	// Loyalty is what the carriers' frequent flyer programmes did. The
	// seats booked with an award are in Sold, and what their miles are in
	// the accounts is in Loyalty and not in Fares.
	Loyalty loyalty.Sales
	// By is the plan carrier by carrier.
	By map[string]Plan
	// Network is a carrier's network prices for the day's booking
	// windows, where its programme ran. The day's total has none.
	Network *rm.Prices
}

// Sink receives one carrier's records in batches, in a stable order.
type Sink func(ctx context.Context, carrier string, recs []*pnr.PNR) error

// counterBase is where filled locator counters start: the top half of the
// locator space, which live selling, counting up from one, never reaches.
const counterBase = uint64(1) << 29

func (o Options) defaults() Options {
	if len(o.Channels) == 0 {
		o.Channels = []string{"1G", "1S", "1A"}
	}
	if o.Direct == 0 {
		o.Direct = 0.25
	}
	if o.Connecting == 0 {
		o.Connecting = 0.2
	}
	if o.Batch <= 0 {
		o.Batch = 2000
	}
	if o.Cellos == 0 {
		o.Cellos = 1.0 / 3000
	}
	if o.Marketed == 0 {
		o.Marketed = 0.9
	}
	if o.Secret == nil {
		o.Secret = func(code string) []byte { return []byte("wholesky-" + code) }
	}
	if o.Accounting == nil {
		o.Accounting = func(code string) string {
			h := fnv.New32a()
			h.Write([]byte(code))
			return fmt.Sprintf("%03d", h.Sum32()%1000)
		}
	}
	if o.Day.IsZero() {
		o.Day = time.Now().UTC().Truncate(24 * time.Hour)
	}
	if o.DeniedCost <= 0 {
		o.DeniedCost = rm.DeniedCost
	}
	return o
}

// Day fills every carrier's flights for the day and hands each carrier's
// records to the sink. A carrier's flights are filled in departure order,
// and the carriers side by side (Options.Workers), so the records are the
// same for a seed and a carrier's own records reach the sink in the same
// order each time.
func Day(ctx context.Context, m *world.Manifest, opts Options, sink Sink) (Plan, error) {
	opts = opts.defaults()
	var plan Plan
	if opts.LoadFactor <= 0 {
		return plan, nil
	}
	byCarrier := map[string][]world.Flight{}
	for _, f := range m.Flights {
		byCarrier[f.Carrier] = append(byCarrier[f.Carrier], f)
	}
	if opts.International == nil {
		country := make(map[string]string, len(m.Airports))
		for _, a := range m.Airports {
			country[a.IATA] = a.Country
		}
		opts.International = func(f world.Flight) bool {
			a, b := country[f.From], country[f.To]
			return a != "" && b != "" && a != b
		}
	}
	if opts.KindRule == nil {
		// A trip with each airport in the United States has the fares
		// of children that carriers file there. Each other trip has the
		// international fares.
		us := make(map[string]bool, len(m.Airports))
		for _, a := range m.Airports {
			us[a.IATA] = a.Country == "United States"
		}
		opts.KindRule = func(legs []world.Flight) laws.KindRule {
			for _, f := range legs {
				if !us[f.From] || !us[f.To] {
					return laws.KindRuleOf(laws.FareInternational)
				}
			}
			if len(legs) == 0 {
				return laws.KindRuleOf(laws.FareInternational)
			}
			return laws.KindRuleOf(laws.FareUnitedStates)
		}
	}
	codes := make([]string, 0, len(byCarrier))
	for c := range byCarrier {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	// Each carrier takes its channel locators from its own part of the
	// channel's space, so a channel's locators are unique across the day,
	// the way they are in the channel's own system, and the same whatever
	// order the carriers are filled in. A carrier's part is 2 locators for
	// each seat it flies, which is more than it can sell.
	starts := make([]uint64, len(codes))
	next := counterBase
	for i, code := range codes {
		starts[i] = next
		for _, f := range byCarrier[code] {
			next += 2 * uint64(max(f.Seats, 0))
		}
		next += 1024
	}
	channelsFor := func(i int) map[string]*allocator {
		out := map[string]*allocator{}
		for _, ch := range opts.Channels {
			out[ch] = &allocator{a: pnr.NewLocatorAllocator(opts.Secret(ch)), next: starts[i]}
		}
		return out
	}
	// A carrier's fill writes records to the books of the carriers that
	// market its flights. Two carriers' fills may write to one book at one
	// time, and the sink's own work for a carrier is kept whole by a lock
	// for each.
	if sink != nil && !opts.Dry {
		var mu sync.Mutex
		locks := map[string]*sync.Mutex{}
		inner := sink
		sink = func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
			mu.Lock()
			l := locks[carrier]
			if l == nil {
				l = &sync.Mutex{}
				locks[carrier] = l
			}
			mu.Unlock()
			l.Lock()
			defer l.Unlock()
			return inner(ctx, carrier, recs)
		}
	}
	workers := opts.Workers
	if workers < 0 || (workers == 0 && opts.Dry) {
		workers = runtime.GOMAXPROCS(0)
	}
	workers = max(workers, 1)
	plans, errs := make([]Plan, len(codes)), make([]error, len(codes))
	var wg sync.WaitGroup
	gate := make(chan struct{}, workers)
	for i, code := range codes {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		gate <- struct{}{}
		go func() {
			defer func() { <-gate; wg.Done() }()
			plans[i], errs[i] = fillCarrier(ctx, code, byCarrier[code], opts, channelsFor(i), sink)
			if opts.Done != nil {
				opts.Done(code)
			}
		}()
	}
	wg.Wait()
	for i, code := range codes {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		p, err := plans[i], errs[i]
		if err != nil {
			return plan, fmt.Errorf("fill %s: %w", code, err)
		}
		plan.Carriers++
		plan.Flights += p.Flights
		plan.Records += p.Records
		plan.Passengers += p.Passengers
		plan.Seats += p.Seats
		plan.Connecting += p.Connecting
		plan.Marketed += p.Marketed
		plan.Sold += p.Sold
		plan.Fares += p.Fares
		plan.NoShows += p.NoShows
		plan.Boarded += p.Boarded
		plan.Denied += p.Denied
		plan.Spoiled += p.Spoiled
		plan.Over += p.Over
		plan.Up += p.Up
		plan.Down += p.Down
		plan.Upgrades += p.Upgrades
		plan.UpgradeCents += p.UpgradeCents
		for comp, c := range p.Cabins {
			if plan.Cabins == nil {
				plan.Cabins = map[string]CabinSales{}
			}
			plan.Cabins[comp] = plan.Cabins[comp].plus(c)
		}
		plan.Extras += p.Extras
		plan.Bags += p.Bags
		plan.PaidBags += p.PaidBags
		plan.Shoppers += p.Shoppers
		plan.Spilled += p.Spilled
		plan.Recaptured += p.Recaptured
		plan.Cancelled += p.Cancelled
		plan.Kept += p.Kept
		plan.Refunded += p.Refunded
		plan.Groups.add(p.Groups)
		plan.Loyalty.Add(p.Loyalty)
		for code, b := range p.Brands {
			if plan.Brands == nil {
				plan.Brands = map[string]BrandSales{}
			}
			addBrand(plan.Brands, code, b.Seats, b.Fares)
		}
		if plan.ExtrasBy == nil {
			plan.ExtrasBy, plan.By = map[string]int64{}, map[string]Plan{}
		}
		for k, v := range p.ExtrasBy {
			plan.ExtrasBy[k] += v
		}
		plan.By[code] = p
		if plan.Classes == nil {
			plan.Classes = map[string]int{}
		}
		for c, n := range p.Classes {
			plan.Classes[c] += n
		}
	}
	return plan, nil
}

type allocator struct {
	a    *pnr.LocatorAllocator
	next uint64
}

func (a *allocator) take() string {
	l := a.a.Allocate(a.next)
	a.next++
	return l
}

// fillCarrier fills one carrier's day.
func fillCarrier(ctx context.Context, code string, flights []world.Flight, opts Options, channels map[string]*allocator, sink Sink) (Plan, error) {
	plan := Plan{Classes: map[string]int{}, ExtrasBy: map[string]int64{}}
	menu := extras.For(code)
	// The pool of travellers for each seat: the fill's own, or the day's
	// for a carrier of a kind that sells by brand.
	pool := pool
	if opts.Pool > 0 && !brand.Default(code).Empty() {
		pool = opts.Pool
	}
	// The carrier's ladder of brands. With none, each class is sold at
	// its fare as filed, and nothing below draws or counts for a brand.
	var ladder brand.Ladder
	if opts.Brands != nil && opts.Tariff != nil {
		ladder = opts.Brands(code)
	}
	branded := !ladder.Empty()
	if branded {
		plan.Brands = map[string]BrandSales{}
	}
	// The carrier's frequent flyer programme, and the share of each main
	// cabin that it opens to awards.
	loyal := opts.Awards != nil && opts.Tariff != nil
	awardsOpen := 0
	// found is what the programme's members remember of the award seats
	// that they found in the days before.
	found := 0.0
	if loyal {
		awardsOpen = opts.Awards(code)
		if opts.Found != nil {
			found = opts.Found(code)
		}
	}
	// rewardOf gives what the miles of a fare are worth to a traveller, by
	// the fare and by what the fare's brand multiplies the miles by. It is
	// nothing to a traveller who is no member, and nothing when the
	// members remember no award seat: with no programme they remember
	// none.
	rewardOf := func(t market.Traveller, need uint64) func(amount int64, earns float64) int64 {
		if !loyalty.IsMember(need, t.Kind == market.Business) {
			return func(int64, float64) int64 { return 0 }
		}
		tier := loyalty.TierOf(loyalty.Number(code, need))
		return func(amount int64, earns float64) int64 { return loyalty.Worth(amount, tier, earns, found) }
	}
	sort.Slice(flights, func(i, j int) bool {
		if flights[i].DepMin != flights[j].DepMin {
			return flights[i].DepMin < flights[j].DepMin
		}
		if flights[i].Number != flights[j].Number {
			return flights[i].Number < flights[j].Number
		}
		return flights[i].From < flights[j].From
	})
	h := fnv.New64a()
	h.Write([]byte(code))
	rng := rand.New(rand.NewSource(opts.Seed ^ int64(h.Sum64())))
	// Who comes is drawn apart from who books, so a carrier that changes
	// its limits meets the same travellers.
	showRng := rand.New(rand.NewSource(opts.Seed ^ int64(h.Sum64()) ^ 0x5bd1e995))
	// What a traveller does when the flight wanted is not sold is drawn
	// apart too, so that it does not move the draws of who books.
	moveRng := rand.New(rand.NewSource(opts.Seed ^ int64(h.Sum64()) ^ 0x2545f4914f6cdd1d))
	// So is whether a booking is cancelled before the day.
	cancelRng := rand.New(rand.NewSource(opts.Seed ^ int64(h.Sum64()) ^ 0x4cf5ad432745937f))
	// So is what a traveller needs of a brand.
	needRng := rand.New(rand.NewSource(opts.Seed ^ int64(h.Sum64()) ^ 0x1f83d9abfb41bd6b))
	// So are the names of a group's passengers.
	groupRng := rand.New(rand.NewSource(opts.Seed ^ int64(h.Sum64()) ^ 0x51ed270b3c6ef372))
	// So are the names of the passengers who fly on an award.
	awardRng := rand.New(rand.NewSource(opts.Seed ^ int64(h.Sum64()) ^ 0x2f0b4a8e11c3d7a5))
	// The kinds of each party have their own stream, as the need has: a
	// flight draws as many travellers under each arm of a trial, so each
	// arm gives a traveller the same children.
	kindRng := rand.New(rand.NewSource(opts.Seed ^ int64(h.Sum64()) ^ 0x3c6ef372fe94f82b))
	overbooks := opts.RM != nil && ((opts.Overbooks == nil && rm.Overbooks(code)) || (opts.Overbooks != nil && opts.Overbooks(code)))
	own := &allocator{a: pnr.NewLocatorAllocator(opts.Secret(code)), next: counterBase}
	acct := opts.Accounting(code)
	var ticketSeq uint64 = 2_000_000_000
	// The marketing carriers' records go to their own books; each marketing
	// carrier allocates its own locators, from a range no live sale reaches.
	others := map[string]*allocator{}
	marketedOut := map[string][]*pnr.PNR{}
	ownerFor := func(cr string) *allocator {
		a, ok := others[cr]
		if !ok {
			// The same base for every carrier would repeat itself across
			// books; offset by the operating carrier so the marketing
			// carrier's records from different operators do not collide.
			h := fnv.New32a()
			h.Write([]byte(code))
			a = &allocator{a: pnr.NewLocatorAllocator(opts.Secret(cr)), next: counterBase + uint64(h.Sum32()%1000)*100000}
			others[cr] = a
		}
		return a
	}

	// Targets per flight, and what connections have already put on each.
	target := make([]int, len(flights))
	assigned := make([]int, len(flights))
	// wanted is the travellers of earlier flights whose trip goes on over
	// each flight: those for whom it is the first choice of onward
	// flight, whether or not the carrier sells them the trip. A flight's
	// own pool of travellers is drawn for the seats that those are not
	// expected to take. It is counted in who asks and not in who is
	// sold, so that the travellers a flight meets do not depend on how
	// the carrier sells: a trial of 2 ways to sell meets the same ones.
	wanted := make([]float64, len(flights))
	// spoken is the seats of a flight that are spoken for before its own
	// travellers come.
	spoken := func(j int) int {
		if opts.Tariff != nil {
			return int(wanted[j] / pool)
		}
		return assigned[j]
	}
	byFrom := map[string][]int{} // flight indexes by boarding point, in departure order
	byPair := map[string][]int{} // and by boarding point and destination
	for i, f := range flights {
		if opts.Hour != nil {
			// The hour by the clock of the airport that the flight leaves.
			target[i] = int(math.Round(float64(f.Seats) * loadFactorAt(opts.LoadFactor, opts.Hour(f), rng)))
		} else {
			target[i] = int(math.Round(float64(f.Seats) * loadFactor(opts.LoadFactor, f, rng)))
		}
		byFrom[f.From] = append(byFrom[f.From], i)
		byPair[f.From+"/"+f.To] = append(byPair[f.From+"/"+f.To], i)
		plan.Seats += f.Seats
	}
	// What each flight's limits turned away, and what it took in from
	// another departure.
	spilled, recaptured := make([]int, len(flights)), make([]int, len(flights))
	// What each flight's pool was, and who of it refused each fare.
	pooled, refused := make([]int, len(flights)), make([]int, len(flights))
	// The seats of each flight that were booked and cancelled before the
	// day, and the fares of those bookings that the carrier kept.
	dropped, keptBy := make([]int, len(flights)), make([]float64, len(flights))
	plan.Flights = len(flights)

	// A trial sells a day twice, under 2 strategies, to compare them. On a
	// day that counts, the carrier's travellers come from one stream of
	// draws, flight after flight, and a seat sold differently on the first
	// flight would move every later flight's travellers along the stream.
	// In a trial each flight's travellers come from the flight's own
	// stream, and what each does about a connection is drawn with them.
	// Both strategies then meet the same travellers on each flight.
	pickOnward := rng.Intn
	stays := showRng.Float64
	quits := cancelRng.Float64
	draws := rng
	flightStream := func(i int) *rand.Rand {
		fh := fnv.New64a()
		fh.Write([]byte(code + "/" + flights[i].Number + "/" + flights[i].From))
		return rand.New(rand.NewSource(opts.Seed ^ int64(fh.Sum64())))
	}
	// connecting gives each later leg of this carrier out of where a
	// flight lands that makes the connection, in departure order, until
	// each says to stop: from the station's minimum connecting time to
	// five hours after arrival, the way a connection is built.
	connecting := func(i int, each func(j int) bool) {
		f := flights[i]
		cands := byFrom[f.To]
		lo, hi := f.ArrMin+45, f.ArrMin+300
		if opts.Connect != nil {
			lo = f.ArrMin + 20 // no station connects faster
		}
		start := sort.Search(len(cands), func(k int) bool { return flights[cands[k]].DepMin >= lo })
		for k := start; k < len(cands) && flights[cands[k]].DepMin <= hi; k++ {
			j := cands[k]
			if opts.Connect != nil && flights[j].DepMin < f.ArrMin+opts.Connect(f, flights[j]) {
				continue
			}
			if j != i && flights[j].To != f.From && !each(j) {
				return
			}
		}
	}
	// onward finds the legs that connect from f that a party of n can
	// still be put on. The answer is up to 4 of them, beginning with one
	// that is drawn: the traveller's first choice, and the others in turn.
	onward := func(i, n int) []int {
		var fit []int
		connecting(i, func(j int) bool {
			if spoken(j)+n <= target[j] {
				fit = append(fit, j)
			}
			return len(fit) < 4
		})
		if len(fit) == 0 {
			return nil
		}
		first := pickOnward(len(fit))
		return append(append([]int(nil), fit[first:]...), fit[:first]...)
	}
	// via finds the legs that connect from a flight to an airport: up to
	// 4 of them, in departure order.
	via := func(i int, to string) []int {
		var fit []int
		connecting(i, func(j int) bool {
			if flights[j].To == to {
				fit = append(fit, j)
			}
			return len(fit) < 4
		})
		return fit
	}
	// nearby is the carrier's other departures over a flight's 2 airports
	// that leave within reach minutes of it, the nearest in time first.
	// Of 2 that are as near, the earlier is first.
	nearby := func(i, reach int) []int {
		f := flights[i]
		off := func(j int) int {
			if d := flights[j].DepMin - f.DepMin; d >= 0 {
				return d
			} else {
				return -d
			}
		}
		var out []int
		for _, j := range byPair[f.From+"/"+f.To] {
			if j != i && off(j) <= reach {
				out = append(out, j)
			}
		}
		sort.SliceStable(out, func(a, b int) bool { return off(out[a]) < off(out[b]) })
		return out
	}

	// Seats sold per compartment on each flight; the class a party draws
	// has to fit its cabin on every leg, or it is moved.
	sold := make([]map[string]int, len(flights))
	away := make([]map[string]int, len(flights)) // of them, the passengers who will not come
	for i := range sold {
		sold[i], away[i] = map[string]int{}, map[string]int{}
	}
	// What each leg was paid, and its passengers by class, for Each.
	var legFares []float64
	var legClasses []map[string]int
	var legBrands []map[string]BrandSales
	if opts.Each != nil {
		legFares, legClasses = make([]float64, len(flights)), make([]map[string]int, len(flights))
		if branded {
			legBrands = make([]map[string]BrandSales, len(flights))
		}
	}
	strategyOf := func(i int) rm.Strategy {
		if opts.Strategy == nil {
			return rm.Strategy{}
		}
		return opts.Strategy(flights[i])
	}
	strategyFor := func(i int, comp string) rm.Strategy {
		if opts.CabinStrategy != nil {
			return opts.CabinStrategy(flights[i], comp)
		}
		// A strategy with no cabin overbooks the main cabin alone.
		return strategyOf(i).In(comp)
	}
	rulesOf := func(i int) *rm.Selling {
		if opts.Rules == nil {
			return nil
		}
		return opts.Rules(flights[i])
	}
	// The fares of each cabin of each flight, in cents: what the
	// passengers who sit in the cabin paid for the leg.
	cabFares := make([]map[string]float64, len(flights))
	addFare := func(i int, comp string, cents float64) {
		if cabFares[i] == nil {
			cabFares[i] = map[string]float64{}
		}
		cabFares[i][comp] += cents
	}
	// The carrier's offer of a seat in front, and the parties of each
	// flight that take it when the carrier has a seat to offer.
	var offering rm.Upgrades
	if opts.Upgrades != nil && opts.RM != nil {
		offering = opts.Upgrades(code)
	}
	cands := make([][]*upCand, len(flights))
	offerMade := make([]bool, len(flights))
	upSold := make([]map[string]CabinSales, len(flights))
	// waiting is the party whose record waits for the offer: emit gives the
	// record to it and does not write it.
	var waiting *upCand
	// soldAway says that the last traveller who bought does not come for
	// the flight, and soldFrame and soldNest where the cabin's limits
	// count the booking on the first leg.
	var soldAway bool
	var soldFrame, soldNest int
	// soldAmount is what the last traveller who bought paid for 1 seat,
	// in cents.
	var soldAmount int64
	// still says that the day leaves the carrier's records as they are:
	// a trial's day that the carrier does not learn from.
	still := opts.Trial && !opts.Learn
	// How the carrier's records are read for this fill, where it is not
	// how the carrier reads them.
	var reading *inventory.Method
	if opts.Forecaster != nil {
		if m, ok := opts.Forecaster(code); ok {
			reading = &m
		}
	}
	seatsBy := make([]map[string]int, len(flights))
	cabinsOf := func(i int) map[string]int {
		if seatsBy[i] != nil {
			return seatsBy[i]
		}
		seatsBy[i] = map[string]int{"Y": flights[i].Seats}
		if opts.Cabins != nil {
			if c := opts.Cabins(flights[i]); len(c) > 0 {
				seatsBy[i] = c
			}
		}
		return seatsBy[i]
	}
	fits := func(idx []int, class string, size int) bool {
		for _, i := range idx {
			cab := cabinsOf(i)
			if comp := cabins.For(class, cab); sold[i][comp]+size > cab[comp] {
				return false
			}
		}
		return true
	}
	// place draws a class the cabins can take on every leg and books the
	// seats in them. A full premium cabin sends the party to economy; a
	// full economy cabin upgrades it if a premium cabin has room; when no
	// cabin has room the answer is empty and the flight is full.
	place := func(idx []int, size int) string {
		class := bookingClass(rng)
		if !fits(idx, class, size) {
			alts := []string{"Y", "B", "M", "H", "Q", "K", "J", "F"}
			switch class {
			case "F", "A", "P", "R", "J", "C", "D", "I", "Z":
				alts = alts[:6]
			default:
				alts = alts[6:]
			}
			class = ""
			for _, alt := range alts[rng.Intn(len(alts)):] {
				if fits(idx, alt, size) {
					class = alt
					break
				}
			}
			if class == "" {
				return ""
			}
		}
		for _, i := range idx {
			sold[i][cabins.For(class, cabinsOf(i))] += size
		}
		return class
	}

	// The market the travellers shop: each market's fares, cheapest
	// first, and each cabin's nested limits.
	rungsOf := map[string][]rung{}
	rungs := func(o, d string) []rung {
		if r, ok := rungsOf[o+"/"+d]; ok {
			return r
		}
		out := faresShown(opts.Tariff, code, o, d)
		rungsOf[o+"/"+d] = out
		return out
	}
	// across is the fares for a trip over two legs: the carrier's through
	// fares where it files them, and otherwise each class's two local
	// fares end on end (faresAcross).
	across := func(a, b world.Flight) []rung {
		key := a.From + "/" + a.To + "/" + b.To
		if r, ok := rungsOf[key]; ok {
			return r
		}
		out := faresAcross(rungs(a.From, b.To), a.To, rungs(a.From, a.To), rungs(b.From, b.To))
		rungsOf[key] = out
		return out
	}
	// lows is the lowest regular fare of each market that the fares shown
	// for the legs are fares of: 1 market, or 2 where the carrier files no
	// through fare and the trip is paid with a fare for each leg. A
	// brand's step is a share of each.
	lowsOf := map[string][]int64{}
	lows := func(idx []int) []int64 {
		a := flights[idx[0]]
		z := flights[idx[len(idx)-1]]
		key := a.From + "/" + a.To + "/" + z.To
		if out, ok := lowsOf[key]; ok {
			return out
		}
		out := []int64{tariff.LowestFare(opts.Tariff, code, a.From, z.To)}
		if len(idx) == 2 && len(rungs(a.From, z.To)) == 0 {
			out = []int64{tariff.LowestFare(opts.Tariff, code, a.From, a.To), tariff.LowestFare(opts.Tariff, code, z.From, z.To)}
		}
		lowsOf[key] = out
		return out
	}
	// seatFee is what a seat chosen in advance costs a passenger on a
	// flight, on a fare that has none in its price, in cents.
	seatFees := map[int]int64{}
	seatFee := func(i int) int64 {
		if v, ok := seatFees[i]; ok {
			return v
		}
		f := flights[i]
		minutes := f.BlockMin
		if minutes <= 0 {
			minutes = f.ArrMin - f.DepMin
		}
		v := menu.SeatPrice(extras.Passenger{Class: "Y", Cabin: "Y", KM: f.KM, Minutes: minutes, International: opts.International != nil && opts.International(f)})
		seatFees[i] = v
		return v
	}
	// sold is what the last traveller who bought was sold beside the
	// class: the brand, or nil, and whether the party asked for seats.
	var soldBrand *brand.Brand
	var soldSeat bool
	// forMiles says that the traveller who shops now is a member whom the
	// programme brought. Such a member buys no fare that earns no miles.
	forMiles := false
	// withPulled adds the members whom the programme brings to a flight's
	// travellers: beside a member, 1 more member like that one, with the
	// chance of loyalty.Pulled. With no programme the members remember no
	// award seat, and the chance is nothing.
	withPulled := func(out []drawn) []drawn {
		all := make([]drawn, 0, len(out)+len(out)/8)
		for _, d := range out {
			all = append(all, d)
			business := d.t.Kind == market.Business
			if !loyalty.IsMember(d.need, business) {
				continue
			}
			if more, ok := loyalty.Pulled(code, d.need, found); ok {
				d.need, d.pulled = more, true
				all = append(all, d)
			}
		}
		return all
	}
	// soldMember is the number of the member who made the last sale, or
	// empty when a traveller who is no member made it.
	var soldMember string
	// The seats of each flight's main cabin that are open to awards, and
	// what the programme did on each flight.
	var awardLeft []int
	var legLoyal []loyalty.Sales
	if loyal {
		awardLeft, legLoyal = make([]int, len(flights)), make([]loyalty.Sales, len(flights))
		for i := range flights {
			awardLeft[i] = cabinsOf(i)["Y"] * awardsOpen / 100
		}
	}
	limits := make([]map[string]int, len(flights)) // by class, the seats it and the classes under it may take
	limitOf := func(i int, class string) (int, bool) {
		if limits[i] == nil {
			limits[i] = map[string]int{}
			for comp, seats := range cabinsOf(i) {
				for _, a := range tariff.Authorizations(comp, seats) {
					limits[i][a.Class] = a.Authorized
				}
			}
		}
		n, ok := limits[i][class]
		return n, ok
	}
	has := func(list []string, v string) bool {
		if len(list) == 0 {
			return true
		}
		for _, x := range list {
			if strings.EqualFold(x, v) {
				return true
			}
		}
		return false
	}
	// Revenue management, cabin by cabin: the record the carrier keeps of
	// this departure, and the limits its earlier departures set.
	revman := make([]map[string]*cabinRM, len(flights))
	rmOf := func(i int, comp string) *cabinRM {
		if opts.RM == nil {
			return nil
		}
		if c := revman[i][comp]; c != nil {
			return c
		}
		f := flights[i]
		c := &cabinRM{seats: cabinsOf(i)[comp], at: map[string]int{}, st: strategyFor(i, comp), rules: rulesOf(i)}
		c.limit = c.seats
		for _, cl := range tariff.Ladder() {
			if cabins.Of(cl) == comp {
				c.at[cl] = len(c.classes)
				c.classes = append(c.classes, cl)
			}
		}
		c.fare, c.ap = classFares(c.classes, c.at, rungs(f.From, f.To))
		// The record is kept in shares of the cabin's highest fare, so a
		// carrier that moves all its fares does not find its record in
		// yesterday's money.
		c.top = 1
		if len(c.fare) > 0 && c.fare[0] > 0 {
			c.top = c.fare[0]
		}
		c.cab = opts.RM.Cabin(rm.Key(code, f.Number, f.From, comp), c.classes)
		c.log, c.learned = c.cab.Begin(), c.cab.Learned()
		// The analyst's change to the forecast: another reading of the
		// record, and the rules' demand multipliers.
		c.influence.Method = reading
		if c.rules.Influences() {
			rules := c.rules
			c.influence.Demand = func(frame int, class string) float64 { return rules.At(frame).Demand(class) }
		}
		c.nest, c.held = make([][]int, rm.Frames), make([]int, len(c.classes))
		for g := range c.nest {
			c.nest[g] = make([]int, len(c.classes))
		}
		// A cabin may hold more bookings than seats, once the flight has
		// its record. A carrier that overbooks does so in the main cabin.
		// A cabin in front is overbooked only when the analyst's strategy
		// for that cabin says so. A day sold a second time keeps the
		// limit it had. The analyst's strategy leans on the limit the
		// record sets, and can stop a carrier overbooking or start it.
		own := overbooks && comp == cabins.Main
		if c.learned && (own || c.st.Overbook != nil) && opts.RM != nil {
			switch {
			case opts.Remembered && !still:
				c.limit = c.cab.Limit(c.seats)
			case c.st.Overbooks(own):
				c.limit = c.st.Limit(c.seats, c.cab.Optimal(c.seats, 0, opts.DeniedCost, 1))
			}
		}
		// A rule may set the bookings the main cabin may take, frame by
		// frame. The limit kept for the day is the last frame's.
		if comp == cabins.Main || c.limit > c.seats {
			// A carrier that overbooks counts the bookings that will be
			// cancelled as well as the passengers who will not come: in a
			// time frame the cabin may hold the limit at departure over
			// the share of its bookings that stays, by the cabin's record
			// of cancellations. A day sold a second time has the limit of
			// its last frame.
			var profile [rm.Frames]int
			for g := range profile {
				profile[g] = c.limit
			}
			if c.learned && c.st.Overbooks(own) {
				at := rm.Frames
				if opts.Remembered && !still {
					at = rm.Frames - 1
				}
				profile = c.cab.Profile(c.seats, c.limit, at)
			}
			// A main cabin may sell on the seats that the record expects
			// empty in the cabins in front, in the last days of the
			// window, where the analyst's strategy says so. A day sold a
			// second time has those seats in the limit that it kept.
			extra := 0
			if comp == cabins.Main && c.learned && c.st.Overflow != nil && !(opts.Remembered && !still) {
				empty := 0.0
				for front, seats := range cabinsOf(i) {
					if !cabins.Higher(front, comp) {
						continue
					}
					if rec := opts.RM.Peek(rm.Key(code, f.Number, f.From, front)); rec != nil && rec.Learned() {
						empty += math.Max(float64(seats)-rec.Booked(), 0)
					}
				}
				extra = c.st.Overflows(empty)
			}
			for g := 0; g < rm.Frames; g++ {
				n := profile[g]
				if rm.FrameFrom(g) <= overflowDays {
					n += extra
				}
				if comp == cabins.Main {
					n = c.rules.At(g).CabinLimit(c.seats, n)
				}
				c.limits[g] = n
				c.most = max(c.most, c.limits[g])
			}
			if !opts.Remembered && !still && c.learned {
				c.cab.SetLimit(c.seats, c.limits[rm.Frames-1])
				c.cab.SetMost(c.most)
			}
			plan.Over += max(c.limits[rm.Frames-1]-c.seats, 0)
		} else {
			for g := range c.limits {
				c.limits[g] = c.limit
			}
			c.most = c.limit
		}
		for g := range c.book {
			c.book[g] = make([]int, len(c.classes))
		}
		if revman[i] == nil {
			revman[i] = map[string]*cabinRM{}
		}
		revman[i][comp] = c
		return c
	}
	// room is the bookings a cabin may hold: its seats, or its authorised
	// capacity where the carrier overbooks it. over is what a flight's
	// cabins may hold above the aircraft's seats.
	room := func(i int, comp string, frame int) int {
		if c := revman[i][comp]; c != nil {
			return c.limits[frame]
		}
		return cabinsOf(i)[comp]
	}
	over := func(i int) int {
		seats, ok := cabinsOf(i)["Y"]
		if !ok || opts.RM == nil {
			return 0
		}
		return rmOf(i, "Y").most - seats
	}
	// done says that a flight's own travellers have all come. A traveller
	// whom a later departure turns away can still book it, in the time
	// frame of that traveller's booking.
	done := make([]bool, len(flights))
	// pending is, for each flight, the bookings that will be cancelled
	// before the day and still hold their seats. The booking that is
	// cancelled first is last.
	pending := make([][]hold, len(flights))
	// release gives back the seats of the bookings on a flight that are
	// cancelled lead days before departure or earlier. A later traveller
	// can buy them.
	release := func(i, lead int) {
		p := pending[i]
		for len(p) > 0 && p[len(p)-1].at >= lead {
			h := p[len(p)-1]
			p = p[:len(p)-1]
			sold[i][h.comp] -= h.party
			assigned[i] -= h.party
			if h.nest >= 0 {
				revman[i][h.comp].free(h.frame, h.nest, h.party)
			}
		}
		pending[i] = p
	}
	// roomy reports whether a cabin may hold a party more in a time
	// frame. A booking on a flight whose own travellers have all come
	// must also fit the limit of the last frame, because no later frame
	// is left to sell in.
	roomy := func(i int, comp string, frame, party int) bool {
		if sold[i][comp]+party > room(i, comp, frame) {
			return false
		}
		return !done[i] || sold[i][comp]+party <= room(i, comp, rm.Frames-1)
	}
	// isOpen reports whether a class has room for a party on a flight: in
	// the cabin, and under the class's limit. The limit is the tariff's
	// fixed one, counted on all the cabin has sold, until the flight's own
	// record sets it. Then it is the seats left at the start of the time
	// frame, less the seats the record holds back from the class, less
	// what the frame has sold in the class and below it.
	isOpen := func(i int, comp, class string, frame, party int) bool {
		cab := cabinsOf(i)
		c := rmOf(i, comp)
		if !roomy(i, comp, frame, party) {
			return false
		}
		if c != nil && c.st.Below(class, c.classes) {
			return false // under the analyst's floor
		}
		if c != nil {
			// The analyst's own rules: a floor, and the bookings a class
			// may hold. Where a limit decides, the record does not.
			set := c.rules.At(frame)
			if set.Below(class, c.classes) {
				return false
			}
			if k, ok := c.at[class]; ok {
				if may, said := set.May(c.classes, c.held, k, party); said {
					return may
				}
			}
		}
		if c != nil && c.learned {
			if k, ok := c.at[class]; ok {
				ctl := c.controls(frame)[k]
				if ctl.Closed {
					return false
				}
				left := c.limits[frame] - int(math.Round(c.st.Held(ctl.Protect)))
				for g := 0; g < frame; g++ {
					left -= c.total[g]
				}
				for _, n := range c.nest[frame][k:] {
					left -= n
				}
				return left >= party
			}
		}
		limit, ok := limitOf(i, class)
		if !ok || limit > cab[comp] {
			limit = cab[comp]
		}
		if c != nil && c.st.Protect != nil {
			// The tariff's fixed limit holds back the rest of the cabin.
			limit = cab[comp] - int(math.Round(c.st.Held(float64(cab[comp]-limit))))
		}
		return sold[i][comp]+party <= limit
	}
	// lowest is the lowest class on sale in a cabin for a party in a time
	// frame: the strategy in force, as the carrier's record names it. A
	// class is on sale when its fare is filed, its advance purchase days
	// are met through the frame, and it is open.
	lowest := func(i int, c *cabinRM, comp string, frame, party int) string {
		floor := 0.0
		if set := c.rules.At(frame); set != nil && set.Bid != nil {
			floor = float64(*set.Bid) // the analyst's price of a seat
		}
		for k := len(c.classes) - 1; k >= 0; k-- {
			if c.ap[k] >= 0 && c.ap[k] <= rm.FrameFrom(frame) && c.fare[k] >= floor && isOpen(i, comp, c.classes[k], frame, party) {
				return c.classes[k]
			}
		}
		return ""
	}
	// The network programme: the price of each leg's next seat at each
	// time frame, from the carrier's record of whole trips.
	networked := opts.RM != nil && opts.Tariff != nil && opts.Network != nil && opts.Network(code)
	var prices *rm.Prices
	// bid is the price of a seat on a flight in a time frame, in cents:
	// the analyst's where a rule sets one, and else the programme's. own
	// says that the analyst set it.
	// A rule's price is of the main cabin. Each cabin has the price of
	// its own programme.
	bid := func(i, frame int, comp string) (price float64, own bool) {
		if comp == cabins.Main {
			if c := revman[i]["Y"]; c != nil && c.rules != nil {
				if set := c.rules.At(frame); set != nil && set.Bid != nil {
					return float64(*set.Bid), true
				}
			}
		}
		return prices.In(comp).Bid(flights[i].Number, flights[i].From, frame), false
	}
	// programmed reports whether the network programme priced the legs
	// of a cabin.
	programmed := func(comp string) bool {
		p := prices.In(comp)
		return p != nil && p.Legs > 0
	}
	// The record of whole trips: each trip looked at in this booking
	// window, in each cabin that each of its legs has. A trip's record
	// is read on every day, and is written on a day that counts. A trip
	// is of its cabin, its first flight and, over 2 legs, its second.
	type tripAt struct {
		comp string
		a, b int
	}
	trips := map[tripAt]*tripRM{}
	tripOf := func(idx []int, comp string) *tripRM {
		if opts.RM == nil {
			return nil
		}
		at := tripAt{comp, idx[0], -1}
		if len(idx) == 2 {
			at.b = idx[1]
		}
		if t := trips[at]; t != nil {
			return t
		}
		y := rmOf(idx[0], comp)
		t := &tripRM{classes: y.classes, at: y.at, influence: y.influence}
		trips[at] = t
		hops := []rm.Hop{{Number: flights[idx[0]].Number, Board: flights[idx[0]].From}}
		if len(idx) == 1 {
			t.fare, t.ap, t.top = y.fare, y.ap, y.top
		} else {
			hops = append(hops, rm.Hop{Number: flights[idx[1]].Number, Board: flights[idx[1]].From})
			t.fare, t.ap = classFares(t.classes, t.at, across(flights[idx[0]], flights[idx[1]]))
			t.top = rm.Top(t.classes, func(class string) float64 { return t.fare[t.at[class]] })
			// A trip over 2 legs takes the mean of its legs' changes to
			// the forecast.
			if z := rmOf(idx[1], comp); y.influence.Demand != nil || z.influence.Demand != nil {
				one, two := y.rules, z.rules
				t.influence.Demand = func(frame int, class string) float64 {
					return (one.At(frame).Demand(class) + two.At(frame).Demand(class)) / 2
				}
			}
		}
		name := rm.TripKeyIn(code, comp, hops...)
		if opts.Remembered || still {
			t.cab = opts.RM.PeekTrip(name)
		} else {
			t.name = name
			t.cab = opts.RM.Trip(name, t.classes)
			t.log = t.cab.Begin()
			for g := range t.book {
				t.book[g] = make([]int, len(t.classes))
			}
		}
		t.learned = t.cab != nil && t.cab.Learned()
		return t
	}
	// valued reports whether a leg has room for a party whose trip is
	// worth an amount to it, and the class the party is counted as there.
	// The leg sells by value and not by class: it holds back the seats
	// that the demand still to come that is worth more is expected to
	// want (EMSRb's protection, from the leg's own record), and sells the
	// party while more seats than that are left. What an analyst set by
	// class stands for the class of the fare: a floor, and the bookings a
	// class may hold. judged says that the trip's own record has said
	// what a sale in the class adds. Where it has not, the leg's record
	// says whether the class is worth having on sale. A leg with no
	// record yet sells by the fare's class.
	valued := func(i int, comp, class string, worth float64, judged bool, frame, party int) (nest int, ok bool) {
		c := rmOf(i, comp)
		own, known := c.at[class]
		if !known || !c.learned {
			return own, isOpen(i, comp, class, frame, party)
		}
		if !roomy(i, comp, frame, party) || c.st.Below(class, c.classes) {
			return own, false
		}
		if c.rules != nil {
			set := c.rules.At(frame)
			if set.Below(class, c.classes) {
				return own, false
			}
			if may, said := set.May(c.classes, c.held, own, party); said {
				return own, may
			}
		}
		if !judged && c.controls(frame)[own].Closed {
			return own, false
		}
		// The party is counted with the class whose fare its worth
		// covers, and under every class when it covers none.
		nest = inventory.VirtualClass(worth, c.floors())
		if nest < 0 {
			nest = len(c.classes) - 1
		}
		protect := c.protection(frame).For(worth / c.top)
		if math.IsInf(protect, 1) {
			return nest, false
		}
		left := c.limits[frame] - int(math.Round(c.st.Held(protect)))
		for g := 0; g < frame; g++ {
			left -= c.total[g]
		}
		for _, n := range c.nest[frame][nest:] {
			left -= n
		}
		return nest, left >= party
	}
	// through is how a trip over 2 legs is sold in the main cabin under
	// network control: by what it is worth, and not by its class on each
	// leg. What a sale brings is the fare, or less where the trip's own
	// record says that travellers who would have paid more buy the
	// class: its marginal revenue there. That must be worth the 2 legs'
	// prices together. To each leg the trip is worth that amount less
	// the other leg's price, which is what its seat there displaces, and
	// each leg must have room for a party of that worth. This is
	// displacement-adjusted virtual nesting. nest is the class the party
	// is counted as on each leg.
	through := func(idx []int, trip *tripRM, comp, class string, amount float64, frame, party int) (nest [2]int, ok bool) {
		var price [2]float64
		for li, i := range idx {
			price[li], _ = bid(i, frame, comp)
		}
		judged := false
		if trip != nil && trip.learned {
			if k, known := trip.at[class]; known {
				ctl := trip.controls(frame)[k]
				if ctl.Closed {
					return nest, false
				}
				amount, judged = math.Min(amount, ctl.Value*trip.top), true
			}
		}
		if amount < price[0]+price[1] {
			return nest, false
		}
		for li, i := range idx {
			k, ok := valued(i, comp, class, inventory.NetworkValue(amount, price[1-li]), judged, frame, party)
			if !ok {
				return nest, false
			}
			nest[li] = k
		}
		return nest, true
	}
	// sells reports whether a fare is on sale for the legs to a party in
	// a time frame. nested says that the trip is sold by its worth under
	// network control, with nest as through gives it.
	sells := func(idx []int, trip *tripRM, class string, amount float64, frame, party int) (nest [2]int, nested, ok bool) {
		if len(idx) == 2 && prices != nil {
			// A trip over 2 legs in 1 cabin, where the programme priced
			// the legs of that cabin.
			if comp := cabins.For(class, cabinsOf(idx[0])); comp == cabins.For(class, cabinsOf(idx[1])) && programmed(comp) {
				nest, ok = through(idx, trip, comp, class, amount, frame, party)
				return nest, true, ok
			}
		}
		var price float64
		for _, i := range idx {
			comp := cabins.For(class, cabinsOf(i))
			if !isOpen(i, comp, class, frame, party) {
				return nest, false, false
			}
			// An analyst's price of a seat stands on every request. The
			// programme's own is for trips over 2 legs.
			if comp == "Y" {
				if b, own := bid(i, frame, comp); own {
					price += b
				}
			}
		}
		return nest, false, amount >= price
	}
	// faresFor is the fares that a traveller is shown for the legs.
	faresFor := func(idx []int) []rung {
		if len(idx) == 2 {
			return across(flights[idx[0]], flights[idx[1]])
		}
		return rungs(flights[idx[0]].From, flights[idx[0]].To)
	}
	// offered reports whether a class is shown for the legs. A class of
	// the main cabin is. A class of a cabin in front is shown when the
	// aircraft of each leg has that cabin.
	offered := func(idx []int, class string) bool {
		cab := cabins.Of(class)
		if cab == cabins.Main {
			return true
		}
		for _, i := range idx {
			if _, ok := cabinsOf(i)[cab]; !ok {
				return false
			}
		}
		return true
	}
	// worth is what the cabin of a class is worth to a traveller over
	// the main cabin on the legs, in cents: the traveller's own value of
	// the room of its seats for the hours of each flight
	// (market.Traveller.Worth).
	worth := func(idx []int, t market.Traveller, class string) int64 {
		cab := cabins.Of(class)
		if cab == cabins.Main {
			return 0
		}
		var w int64
		for _, i := range idx {
			f := flights[i]
			minutes := f.BlockMin
			if minutes <= 0 {
				minutes = f.ArrMin - f.DepMin
			}
			w += t.Worth(cab, minutes, cabins.Room(f.Equipment, cab))
		}
		return w
	}
	// ruled reports whether the rules of a fare sell it to a traveller
	// for the legs: the cabin, the advance purchase, the channel and the
	// account. A fare of a round trip, or one that wants a Saturday night
	// away, is sold to a traveller who comes back. A traveller whose stay
	// has no such night has the fare with the cost of the night (choose).
	ruled := func(idx []int, r rung, want market.Traveller) bool {
		return offered(idx, r.class) && r.ap <= want.Lead && has(r.channels, want.Channel) &&
			(len(r.accts) == 0 || (want.Account != "" && has(r.accts, want.Account))) &&
			(!r.back || comesBack(want))
	}
	// pays reports whether some fare for the legs that the rules sell a
	// traveller costs no more than the traveller will pay. A member holds
	// the fare less what its miles are worth against that.
	pays := func(idx []int, t market.Traveller, need uint64) bool {
		want := t
		reward := rewardOf(t, need)
		for _, r := range faresFor(idx) {
			if ruled(idx, r, want) && r.amount-reward(r.amount, 1) <= t.Most {
				return true
			}
		}
		return false
	}
	// choose is the class a traveller buys for the legs: the fare that
	// costs them least in all among those they can be sold and will pay.
	// looked says, leg by leg, that the carrier's record already has this
	// traveller's look at the flight. spill says that the traveller buys
	// nothing and that the carrier's limits are the cause: a fare that
	// the rules sell the traveller, at no more than the traveller will
	// pay, was not on sale. gone says that the traveller buys the class
	// and cancels the booking before the day.
	choose := func(idx []int, t market.Traveller, need uint64, looked []bool) (class string, spill, gone bool) {
		shown := faresFor(idx)
		want := t
		frame := rm.FrameOf(t.Lead)
		// What the traveller needs of a brand: a seat chosen in advance.
		wantsSeat := branded && menu.WantsSeat(need)
		// What the miles of each fare are worth to the traveller.
		reward := rewardOf(t, need)
		// The traveller looks at each cabin of each leg. state is the
		// lowest class on sale in each, and the record of each cabin has
		// the look.
		var state [2]map[string]string
		if opts.RM != nil {
			for li, i := range idx {
				state[li] = map[string]string{}
				for _, comp := range cabins.Order() {
					if _, ok := cabinsOf(i)[comp]; !ok {
						continue
					}
					c := rmOf(i, comp)
					state[li][comp] = lowest(i, c, comp, frame, t.Party)
					if !looked[li] {
						c.log.Expose(frame, state[li][comp], 1)
					}
				}
				looked[li] = true
			}
		}
		// The whole trip's record in each cabin that each leg has: the
		// lowest class on sale for the trip in the cabin, and this
		// traveller's look at it. For a trip over 1 leg that class is the
		// leg's.
		tripIn, tripState := map[string]*tripRM{}, map[string]string{}
		for _, comp := range cabins.Order() {
			common := opts.RM != nil
			for _, i := range idx {
				if _, ok := cabinsOf(i)[comp]; !ok {
					common = false
				}
			}
			if !common {
				continue
			}
			trip := tripOf(idx, comp)
			tripIn[comp] = trip
			if trip == nil || trip.log == nil {
				continue
			}
			if len(idx) == 1 {
				tripState[comp] = state[0][comp]
			} else {
				for k := len(trip.classes) - 1; k >= 0; k-- {
					if trip.ap[k] < 0 || trip.ap[k] > rm.FrameFrom(frame) {
						continue
					}
					if _, _, ok := sells(idx, trip, trip.classes[k], trip.fare[k], frame, t.Party); ok {
						tripState[comp] = trip.classes[k]
						break
					}
				}
			}
			trip.log.Expose(frame, tripState[comp], 1)
		}
		var offers []market.Offer
		var classes []string
		var amounts []int64
		// nests is, for each offer, the class the party is counted as on
		// each leg, or -1 for the fare's own.
		var nests [][2]int
		// brands is, for each offer, its brand, or nil for a class with no
		// brands. terms is what each offer's fare lets the traveller do.
		var brands []*brand.Brand
		var terms []tariff.Terms
		for _, r := range shown {
			if !ruled(idx, r, want) {
				continue
			}
			// What the seats of the class's cabin are worth to the
			// traveller over the main cabin.
			comfort := worth(idx, t, r.class)
			// A class is on sale or not for each of its brands together:
			// the brands of a class share its seats.
			nest, nested, ok := sells(idx, tripIn[cabins.Of(r.class)], r.class, float64(r.amount), frame, t.Party)
			if !ok {
				spill = spill || r.amount-reward(r.amount, 1) <= t.Most
				continue
			}
			if !nested {
				nest = [2]int{-1, -1}
			}
			list := ladder.For(r.class)
			if len(list) == 0 {
				offers = append(offers, market.Offer{Price: r.amount, Refundable: r.refundable, ChangeFee: r.fee, Channel: t.Channel, Depart: t.Preferred, Reward: reward(r.amount, 1), Comfort: comfort, SaturdayNight: r.back})
				classes, amounts, nests = append(classes, r.class), append(amounts, r.amount), append(nests, nest)
				brands, terms = append(brands, nil), append(terms, tariff.TermsOf(r.class))
				continue
			}
			for k := range list {
				b := &list[k]
				if forMiles && b.Earns() <= 0 {
					continue
				}
				amount := r.amount
				for _, low := range lows(idx) {
					amount += b.StepCents(low)
				}
				as := tariff.Terms{Refundable: r.refundable, NoChanges: tariff.TermsOf(r.class).NoChanges}.Under(*b)
				o := market.Offer{Price: amount, Refundable: as.Refundable, ChangeFee: r.fee, Channel: t.Channel, Depart: t.Preferred, Reward: reward(amount, b.Earns()), Comfort: comfort, SaturdayNight: r.back}
				switch b.Changes {
				case brand.ChangesFree:
					o.ChangeFee = false
				case brand.ChangesNone:
					o.ChangeFee, o.NoChanges = true, true
				}
				// A party that wants seats pays for them on a brand that
				// has none in its price, on each leg.
				if b.NoSeat && wantsSeat {
					for _, i := range idx {
						o.Fees += seatFee(i)
					}
				}
				offers = append(offers, o)
				classes, amounts, nests = append(classes, r.class), append(amounts, amount), append(nests, nest)
				brands, terms = append(brands, b), append(terms, as)
			}
		}
		pick := t.Choose(offers)
		if pick < 0 {
			return "", spill, false
		}
		soldBrand, soldSeat = brands[pick], wantsSeat
		// What the party pays: each passenger the fare of its kind. Until
		// 31 December 2026 each seat was counted at the adult's fare here,
		// and the record of the same party was priced with a child at 75 %
		// and an infant on a lap at 10 %: 1 sale had 2 sums.
		legsOf := make([]world.Flight, 0, len(idx))
		for _, i := range idx {
			legsOf = append(legsOf, flights[i])
		}
		due := partyFare(amounts[pick], t, opts.KindRule, legsOf)
		km := 0
		for _, i := range idx {
			km += max(flights[i].KM, 1)
		}
		if at, cancelled := tariff.CancelledOn(terms[pick], t.Lead, quits()); cancelled {
			// The traveller cancels the booking at days before departure.
			// It holds its seats on each leg until then. The records of
			// bookings are of the bookings held at departure, so they have
			// the traveller's look and no sale, and the cabin's record of
			// cancellations has the booking. The carrier gives back a fare
			// that can be refunded and keeps one that cannot.
			var kept int64
			if !offers[pick].Refundable {
				kept = due
			}
			plan.Cancelled += t.Party * len(idx)
			plan.Kept += kept
			plan.Refunded += due - kept
			plan.Fares += kept
			for li, i := range idx {
				comp := cabins.For(classes[pick], cabinsOf(i))
				dropped[i] += t.Party
				// A fare over two legs is each leg's by its distance.
				share := float64(kept) * float64(max(flights[i].KM, 1)) / float64(km)
				keptBy[i] += share
				addFare(i, comp, share)
				if legFares != nil {
					legFares[i] += share
				}
				c := rmOf(i, comp)
				if c != nil {
					c.cancelled(frame, rm.FrameOf(at), t.Party)
				}
				if done[i] {
					// The flight's own travellers have all come, so nobody
					// is left to buy the seats when they come back.
					continue
				}
				h := hold{at: at, comp: comp, party: t.Party, frame: frame, nest: -1}
				if c != nil {
					h.nest = c.hold(frame, classes[pick], t.Party, nests[pick][li])
				}
				sold[i][comp] += t.Party
				assigned[i] += t.Party
				p := pending[i]
				n := sort.Search(len(p), func(k int) bool { return p[k].at >= at })
				p = append(p, hold{})
				copy(p[n+1:], p[n:])
				p[n] = h
				pending[i] = p
			}
			return classes[pick], false, true
		}
		if in := cabins.Of(classes[pick]); tripIn[in] != nil && tripIn[in].log != nil {
			// The forecaster's record has each seat at the fare of its
			// class, and not at what the party paid: see worth, below.
			tripIn[in].sell(frame, tripState[in], classes[pick], t.Party, float64(amounts[pick])*float64(t.Party))
		}
		plan.Sold += t.Party * len(idx)
		plan.Fares += due
		plan.Classes[classes[pick]] += t.Party * len(idx)
		if b := brands[pick]; b != nil {
			addBrand(plan.Brands, b.Code, t.Party*len(idx), due)
		}
		if loyal && loyalty.IsMember(need, t.Kind == market.Business) {
			// The member of the party earns miles on the member's own
			// fare, by the member's tier and the fare's brand. The miles
			// are counted on the trip's first flight.
			number := loyalty.Number(code, need)
			tier, by := loyalty.TierOf(number), 1.0
			if b := brands[pick]; b != nil {
				by = b.Earns()
			}
			miles := loyalty.Earned(amounts[pick], tier, by)
			did := loyalty.Sales{Members: map[string]int{tier.String(): 1}, Earned: miles, Deferred: loyalty.Deferred(miles), Travel: amounts[pick]}
			if forMiles {
				did.Pulled = 1
			}
			plan.Loyalty.Add(did)
			legLoyal[idx[0]].Add(did)
			soldMember = number
		}
		// Whether the party comes for the trip is theirs alone, and the
		// fare they bought says how likely they are to.
		stays := stays() < tariff.NoShowOn(terms[pick])
		for li, i := range idx {
			comp := cabins.For(classes[pick], cabinsOf(i))
			sold[i][comp] += t.Party
			if stays {
				away[i][comp] += t.Party
			}
			if !stays {
				// What each passenger who comes buys beside the seat. The
				// party's bags are on its first passenger and are paid
				// for once, where the journey begins.
				f := flights[i]
				minutes := f.BlockMin
				if minutes <= 0 {
					minutes = f.ArrMin - f.DepMin
				}
				plan.Shoppers += t.Party
				for n := 0; n < t.Party; n++ {
					u := showRng.Uint64()
					who := extras.Passenger{Class: classes[pick], Cabin: comp, KM: f.KM, Minutes: minutes,
						International: opts.International != nil && opts.International(f), Continuing: li > 0}
					if b := brands[pick]; b != nil {
						// What the brand gives is what the passenger does
						// not pay for at the airport.
						who.Branded, who.NoSeat, who.SeatAsked, who.FreeBags, who.Priority = true, b.NoSeat, wantsSeat, b.Bags, b.Priority
					}
					if n == 0 && li == 0 {
						who.Bags = len(menu.Bags(u))
						plan.Bags += who.Bags
					}
					for _, s := range menu.Buy(who, u) {
						plan.Extras += s.Cents
						plan.ExtrasBy[s.Code] += s.Cents
						if s.Code == extras.Bag {
							plan.PaidBags += s.Units
						}
					}
				}
			}
			// A fare over two legs is each leg's by its distance.
			paid := float64(due) * float64(max(flights[i].KM, 1)) / float64(km)
			addFare(i, comp, paid)
			if li == 0 {
				soldAway, soldFrame, soldNest, soldAmount = stays, frame, nests[pick][li], amounts[pick]
			}
			if legFares != nil {
				legFares[i] += paid
				if legClasses[i] == nil {
					legClasses[i] = map[string]int{}
				}
				legClasses[i][classes[pick]] += t.Party
				if b := brands[pick]; b != nil {
					if legBrands[i] == nil {
						legBrands[i] = map[string]BrandSales{}
					}
					addBrand(legBrands[i], b.Code, t.Party, int64(math.Round(paid)))
				}
			}
			if c := rmOf(i, comp); c != nil {
				// The leg's record has the sale at the leg's share of the
				// fare. Under network control the party is counted with
				// the class that its worth on the leg covers.
				// worth is the leg's part of the party's seats at the fare
				// of the class. The record that revenue management learns
				// from has it, and the counts of the revenue have what the
				// party paid. A class is open or closed for each passenger,
				// so the value of a seat that it protects is the fare that
				// an adult pays. With the fares of the kinds in the record,
				// a class in which a family had booked had a value under
				// its own fare, and an analyst's price of a seat at the
				// fare of class B closed class Y.
				worth := float64(amounts[pick]) * float64(t.Party) * float64(max(flights[i].KM, 1)) / float64(km)
				c.sell(frame, state[li][comp], classes[pick], t.Party, worth, nests[pick][li])
			}
		}
		return classes[pick], false, false
	}
	// baseOf is a market's lowest regular fare, from which what a
	// traveller will pay is measured.
	baseOf := func(from, to string, km int, shown []rung) int64 {
		if opts.Base != nil {
			return opts.Base(from, to, km)
		}
		for _, r := range shown {
			if r.class == "Y" {
				return int64(float64(r.amount) / 3.6)
			}
		}
		return 0
	}
	// travellers draws the pool for a flight with room for need more
	// seats, earliest bookers first. In a trial each traveller's own
	// draws are drawn with the traveller.
	travellers := func(f world.Flight, need int) []drawn {
		if opts.pool != nil {
			out := withPulled(append([]drawn(nil), opts.pool(f)...))
			sort.SliceStable(out, func(a, b int) bool { return out[a].t.Lead > out[b].t.Lead })
			return out
		}
		share := 1.0
		if opts.Share != nil {
			share = opts.Share(f)
		}
		base := baseOf(f.From, f.To, f.KM, rungs(f.From, f.To))
		mix := market.MixFor("", f.KM > 4000)
		if opts.Mix != nil {
			mix = opts.Mix(f.From, f.To, f.KM)
		}
		seats := int(float64(need)*pool*share + 0.5)
		var out []drawn
		for n := 0; n < seats; {
			d := drawn{t: market.Draw(draws, base, mix)}
			d.t.Children, d.t.Infant = partyKinds(kindRng, d.t.Party)
			if opts.Trial {
				d.connect, d.come, d.pick = draws.Float64(), draws.Float64(), draws.Intn(1<<30)
				d.move, d.cancel = draws.Float64(), draws.Float64()
			}
			if branded || loyal {
				// The need has its own stream, so that it takes no draw
				// from the draws of who books. A flight draws as many
				// travellers under each arm of a trial, so each arm
				// gives a traveller the same need.
				d.need = needRng.Uint64()
			}
			if opts.Offered != nil && !opts.Offered(code, d.t.Channel) {
				// Not sold where this traveller shops: two in three find
				// the carrier's own site.
				if draws.Intn(3) == 0 {
					n += d.t.Party
					continue
				}
				d.t.Channel = market.Direct
			}
			n += d.t.Party
			out = append(out, d)
		}
		out = withPulled(out)
		sort.SliceStable(out, func(a, b int) bool { return out[a].t.Lead > out[b].t.Lead })
		return out
	}

	batch := make([]*pnr.PNR, 0, opts.Batch)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := sink(ctx, code, batch); err != nil {
			return err
		}
		batch = make([]*pnr.PNR, 0, opts.Batch)
		return nil
	}
	// emit writes one party's record and the marketing carrier's copy of
	// it.
	emit := func(legs []world.Flight, size int, class string, t *market.Traveller) error {
		var sold *brand.Brand
		if t != nil {
			sold = soldBrand
		}
		member := ""
		if t != nil {
			member = soldMember
		}
		rec := record(rng, code, acct, legs, size, class, sold, sold != nil && soldSeat, t, member, opts, own, channels, &ticketSeq)
		plan.Records++
		plan.Passengers += len(rec.Passengers)
		// A codeshare leg sold under the marketing carrier's code: the
		// marketing carrier holds the booking the passenger made, and
		// the operator holds the record its interline sell created,
		// each pointing at the other.
		if m := legs[0]; len(legs) == 1 && m.Marketing != "" && m.Marketing != code && m.MarketingNumber != "" && rng.Float64() < opts.Marketed {
			mrec := marketedCopy(rec, m, ownerFor(m.Marketing), opts.Accounting(m.Marketing), &ticketSeq)
			rec.Locators = []pnr.ExternalLocator{{Owner: m.Marketing, Value: mrec.RecordLocator}}
			rec.Origin = pnr.Origin{Party: m.Marketing, Agent: "interline", Channel: "codeshare"}
			// The operator's copy came over the interline link, which
			// carries no fare: the marketing carrier holds the price.
			rec.Pricing = nil
			for i := range rec.Tickets {
				for j := range rec.Tickets[i].Coupons {
					rec.Tickets[i].Coupons[j].Amount, rec.Tickets[i].Coupons[j].Currency = "", ""
				}
				// The documents are the marketing carrier's, and the
				// operator's copy has them as that carrier advised them.
				// The operator flies the coupon and tells the marketing
				// carrier that it did. The copy had documents of the
				// operator's own stock, which no passenger held.
				rec.Tickets[i].Number, rec.Tickets[i].AdvisedBy = mrec.Tickets[i].Number, m.Marketing
			}
			marketedOut[m.Marketing] = append(marketedOut[m.Marketing], mrec)
			plan.Marketed++
			if len(marketedOut[m.Marketing]) >= opts.Batch {
				if err := sink(ctx, m.Marketing, marketedOut[m.Marketing]); err != nil {
					return err
				}
				marketedOut[m.Marketing] = nil
			}
		}
		if waiting != nil {
			// The record waits for the carrier's offer of a seat in front.
			waiting.rec, waiting = rec, nil
			return nil
		}
		batch = append(batch, rec)
		if len(batch) >= opts.Batch {
			return flush()
		}
		return nil
	}

	if networked {
		if opts.Prices != nil {
			prices = opts.Prices(code)
		}
		// programme is the network programme of 1 cabin: the legs that
		// have the cabin, the bookings that the cabin may take on each,
		// and the fares of each trip in the cabin's classes. The cabins
		// of an aircraft share no seat, so each has its own programme.
		programme := func(comp string) *rm.Prices {
			at := map[string]int{}
			var legs []rm.NetLeg
			for i, f := range flights {
				if _, ok := cabinsOf(i)[comp]; ok {
					at[rm.FlightKey(f.Number, f.From)] = i
					legs = append(legs, rm.NetLeg{Number: f.Number, Board: f.From, Off: f.To, Limit: rmOf(i, comp).limits[rm.Frames-1]})
				}
			}
			return opts.RM.PricesIn(code, comp, legs, rm.Programme{
				Fares: func(over []rm.NetLeg) map[string]float64 {
					a := flights[at[rm.FlightKey(over[0].Number, over[0].Board)]]
					shown := rungs(a.From, a.To)
					if len(over) == 2 {
						shown = across(a, flights[at[rm.FlightKey(over[1].Number, over[1].Board)]])
					}
					y := rmOf(at[rm.FlightKey(over[0].Number, over[0].Board)], comp)
					fare, _ := classFares(y.classes, y.at, shown)
					out := make(map[string]float64, len(fare))
					for k, cl := range y.classes {
						out[cl] = fare[k]
					}
					return out
				},
				Influence: func(leg rm.NetLeg) inventory.Influence {
					return rmOf(at[rm.FlightKey(leg.Number, leg.Board)], comp).influence
				},
			})
		}
		if prices == nil {
			prices = programme(cabins.Main)
			for _, comp := range cabins.Order() {
				if comp != cabins.Main {
					prices = prices.With(comp, programme(comp))
				}
			}
		}
		plan.Network = prices
	}
	// crowded reports that an aircraft has no room for a party, and puts
	// the traveller's look in the flight's record: nothing was on sale.
	crowded := func(i int, t market.Traveller) bool {
		if assigned[i]+t.Party <= flights[i].Seats+over(i) {
			return false
		}
		if opts.RM != nil {
			for comp := range cabinsOf(i) {
				rmOf(i, comp).log.Expose(rm.FrameOf(t.Lead), "", 1)
			}
		}
		return true
	}
	// recapture is what a traveller does whom the limits of flight i
	// turned away. The traveller looks at the carrier's other departures
	// over the same 2 airports on the day, the nearest in time first, as
	// far from the departure wanted as the traveller will move, and
	// takes the first that sells a fare the traveller accepts. to is
	// where the trip goes on to over a second leg, or "". Such a
	// traveller takes another first leg with a leg that connects from it
	// to the same airport. The answer is the legs and the class, or no
	// class for a traveller who does not travel. gone says that the
	// traveller cancels the booking before the day.
	recapture := func(i int, t market.Traveller, need uint64, move float64, to string) (legs []int, class string, gone bool) {
		reach, ok := t.Moves(move)
		if !ok {
			return nil, "", false
		}
		for _, k := range nearby(i, reach) {
			if crowded(k, t) {
				continue
			}
			if to == "" {
				var looked [1]bool
				if class, _, gone := choose([]int{k}, t, need, looked[:]); class != "" {
					return []int{k}, class, gone
				}
				continue
			}
			var looked [2]bool
			for _, j := range via(k, to) {
				looked[1] = false
				if class, _, gone := choose([]int{k, j}, t, need, looked[:]); class != "" {
					return []int{k, j}, class, gone
				}
			}
		}
		return nil, "", false
	}
	// The groups that hold seats on the day's flights. A group booked
	// before the booking window opened, so its seats are held before the
	// first traveller comes. The seats that it gives back are held until
	// the day that they come back, as a booking that is cancelled is.
	var groupBy []GroupSales
	var lateBy []int
	if opts.Groups != nil && opts.Tariff != nil {
		groupBy, lateBy = make([]GroupSales, len(flights)), make([]int, len(flights))
		at := map[string]int{}
		for i, f := range flights {
			at[f.Number+"/"+f.From] = i
		}
		for _, g := range opts.Groups(code) {
			i, ok := at[g.Flight+"/"+g.From]
			seats, has := 0, false
			if ok {
				seats, has = cabinsOf(i)["Y"]
			}
			if !ok || !has || g.Size <= 0 || g.Fare <= 0 || sold[i]["Y"]+g.Size > seats {
				continue // no such flight, or its main cabin cannot hold the group
			}
			early := min(max(g.Early, 0), g.Size)
			late := min(max(g.Late, 0), g.Size-early)
			final := g.Size - early - late
			c := rmOf(i, "Y")
			frame := rm.FrameOf(g.Asked)
			class := groupClass(c, g.Fare)
			// take holds seats of the group. back is the days before
			// departure at which they come back, or -1 for the seats of the
			// passengers who fly.
			take := func(n, back int) {
				if n <= 0 {
					return
				}
				h := hold{at: back, comp: "Y", party: n, frame: frame, nest: -1}
				if c != nil {
					h.nest = c.hold(frame, class, n, -1)
				}
				sold[i]["Y"] += n
				assigned[i] += n
				if back < 0 {
					return
				}
				p := pending[i]
				k := sort.Search(len(p), func(k int) bool { return p[k].at >= back })
				p = append(p, hold{})
				copy(p[k+1:], p[k:])
				p[k] = h
				pending[i] = p
			}
			take(final, -1)
			take(early, g.Due)
			take(late, g.LateAt)
			// The passengers who fly pay the group's fare, and the group
			// pays for each seat that it gives back after its names are
			// due. A seat given back before that costs it nothing.
			paid, fee := g.Fare*int64(final), g.Fare*int64(late)
			plan.Sold += final
			plan.Fares += paid + fee
			plan.Kept += fee
			plan.Classes[class] += final
			keptBy[i] += float64(fee)
			addFare(i, cabins.Main, float64(paid+fee))
			if legFares != nil {
				legFares[i] += float64(paid + fee)
				if legClasses[i] == nil {
					legClasses[i] = map[string]int{}
				}
				legClasses[i][class] += final
			}
			did := GroupSales{Groups: 1, Seats: g.Size, Early: early, Late: late, Passengers: final, Fares: paid + fee}
			groupBy[i].add(did)
			plan.Groups.add(did)
			lateBy[i] += late
			if final == 0 {
				continue
			}
			if opts.Dry {
				plan.Records++
				plan.Passengers += final
				continue
			}
			rec := groupRecord(groupRng, code, acct, flights[i], g, final, class, opts, own, &ticketSeq)
			plan.Records++
			plan.Passengers += len(rec.Passengers)
			batch = append(batch, rec)
			if len(batch) >= opts.Batch {
				if err := flush(); err != nil {
					return plan, err
				}
			}
		}
	}
	// award books a member's trip of 1 flight with miles, when the member
	// wants an award and the flight has an award seat for each of the
	// party. The seats are in the cabin's limits and not in the flight's
	// record of demand. An award costs each passenger 100 miles for each
	// dollar of the market's lowest regular fare. The carrier has what
	// those miles are in its accounts when the flight leaves, and no
	// fare. A member who finds no award seat shops as any traveller does.
	award := func(i int, t market.Traveller, need uint64) (bool, error) {
		if !loyalty.IsMember(need, t.Kind == market.Business) || !loyalty.WantsAward(need) {
			return false, nil
		}
		frame := rm.FrameOf(t.Lead)
		legLoyal[i].Wanted++
		plan.Loyalty.Wanted++
		if awardLeft[i] < t.Party || assigned[i]+t.Party > flights[i].Seats+over(i) || !roomy(i, "Y", frame, t.Party) {
			legLoyal[i].Refused++
			plan.Loyalty.Refused++
			return false, nil
		}
		c := rmOf(i, "Y")
		class := groupClass(c, 0)
		if c != nil {
			c.hold(frame, class, t.Party, -1)
		}
		sold[i]["Y"] += t.Party
		assigned[i] += t.Party
		awardLeft[i] -= t.Party
		number := loyalty.Number(code, need)
		// The fare value of the member's own seat is the market's lowest
		// regular fare.
		low := lows([]int{i})[0]
		each := loyalty.AwardMiles(low)
		miles := each * int64(t.Party)
		did := loyalty.Sales{Members: map[string]int{loyalty.TierOf(number).String(): 1}, Awards: t.Party, Spent: miles, AwardRevenue: loyalty.Deferred(miles), Travel: low}
		if forMiles {
			did.Pulled = 1
		}
		legLoyal[i].Add(did)
		plan.Loyalty.Add(did)
		plan.Sold += t.Party
		plan.Classes[class] += t.Party
		if legClasses != nil {
			if legClasses[i] == nil {
				legClasses[i] = map[string]int{}
			}
			legClasses[i][class] += t.Party
		}
		if opts.Dry {
			plan.Records++
			plan.Passengers += t.Party
			return true, nil
		}
		rec := record(awardRng, code, acct, []world.Flight{flights[i]}, t.Party, class, nil, false, &t, number, opts, own, channels, &ticketSeq)
		awardRecord(rec, class, each)
		plan.Records++
		plan.Passengers += len(rec.Passengers)
		batch = append(batch, rec)
		if len(batch) >= opts.Batch {
			return true, flush()
		}
		return true, nil
	}
	// lowOf is the lowest fare that a cabin of a flight files, in cents,
	// or 0 for a cabin with no fare.
	lowOf := func(i int, comp string) int64 {
		c := rmOf(i, comp)
		if c == nil {
			return 0
		}
		low := 0.0
		for k := range c.classes {
			if c.ap[k] >= 0 && c.fare[k] > 0 && (low == 0 || c.fare[k] < low) {
				low = c.fare[k]
			}
		}
		return int64(low)
	}
	// wantsUp is the party as one that takes the carrier's offer of a
	// seat in the next cabin in front, or nil. The party booked 1 flight
	// before the day of the offer, in a brand that earns miles or in no
	// brand. The seat is worth more to the traveller than its price: the
	// worth of the cabin in front less the worth of the cabin booked
	// (market.Traveller.Worth). The fare and the price together are no
	// more than the traveller will pay.
	wantsUp := func(i int, class string, t market.Traveller) *upCand {
		// A party that books after the day of the offer finds the offer
		// made already.
		if offering.Price <= 0 || offerMade[i] || flights[i].Marketing != "" {
			return nil
		}
		if soldBrand != nil && soldBrand.Earns() == 0 {
			return nil
		}
		from := cabins.For(class, cabinsOf(i))
		to := rm.NextCabin(from, cabinsOf(i))
		if to == "" {
			return nil
		}
		cents := rm.UpgradeCents(offering.Price, lowOf(i, from), lowOf(i, to))
		f := flights[i]
		minutes := f.BlockMin
		if minutes <= 0 {
			minutes = f.ArrMin - f.DepMin
		}
		gain := t.Worth(to, minutes, cabins.Room(f.Equipment, to)) - t.Worth(from, minutes, cabins.Room(f.Equipment, from))
		if cents <= 0 || gain < cents || soldAmount+cents > t.Most {
			return nil
		}
		nest := soldNest
		if c := rmOf(i, from); nest < 0 && c != nil {
			nest = c.at[class]
		}
		return &upCand{from: from, to: to, party: t.Party, cents: cents, away: soldAway, frame: soldFrame, nest: nest}
	}
	// push writes a record that waited for the offer.
	push := func(rec *pnr.PNR) error {
		batch = append(batch, rec)
		if len(batch) >= opts.Batch {
			return flush()
		}
		return nil
	}
	// offer makes the carrier's offer on a flight, 1 time: on the day of
	// the offer, or when the flight's window closes. The cabins are
	// served from the front. A seat that a passenger leaves for the cabin
	// in front is then offered to the cabin behind. A cabin has
	// seats to offer when it has more seats than its bookings, the
	// bookings that its record still expects, and the seats that the
	// policy keeps. A cabin with no record of its own offers none. The
	// parties are served in the order of their bookings. A party that
	// has the seat leaves its seat in the cabin behind on sale. The
	// price is revenue of the extras.
	offer := func(i int) error {
		if offerMade[i] {
			return nil
		}
		offerMade[i] = true
		list := cands[i]
		cands[i] = nil
		g := rm.FrameOf(offering.Days)
		for _, to := range cabins.Order() {
			seats, has := cabinsOf(i)[to]
			if !has || len(list) == 0 {
				continue
			}
			cu := rmOf(i, to)
			if cu == nil || !cu.learned || len(cu.classes) == 0 {
				continue
			}
			need := 0.0
			for _, d := range cu.cab.ToComeUnder(cu.influence, g, 1, func(class string) float64 { return cu.fare[cu.at[class]] / cu.top }) {
				need += d.Mean
			}
			free := seats - sold[i][to] - offering.Keep - int(math.Ceil(need))
			for _, c := range list {
				if c.to != to || c.party > free {
					continue
				}
				free -= c.party
				sold[i][c.from] -= c.party
				sold[i][to] += c.party
				if c.away {
					away[i][c.from] -= c.party
					away[i][to] += c.party
				}
				if cl := rmOf(i, c.from); cl != nil && c.nest >= 0 {
					cl.free(c.frame, c.nest, c.party)
				}
				low := cu.classes[len(cu.classes)-1]
				cu.hold(g, low, c.party, -1)
				paid := c.cents * int64(c.party)
				if upSold[i] == nil {
					upSold[i] = map[string]CabinSales{}
				}
				s := upSold[i][to]
				s.Upgrades, s.UpgradeCents = s.Upgrades+c.party, s.UpgradeCents+paid
				upSold[i][to] = s
				plan.Upgrades += c.party
				plan.UpgradeCents += paid
				plan.Extras += paid
				plan.ExtrasBy[extras.Upgrade] += paid
				if c.rec != nil {
					// The booking is now of the cabin in front: the
					// segment has the lowest class of that cabin, and the
					// fare of the record is the fare that was bought.
					for k := range c.rec.Segments {
						c.rec.Segments[k].Class = low
					}
				}
				c.to = ""
			}
		}
		for _, c := range list {
			if c.rec != nil {
				if err := push(c.rec); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for i, f := range flights {
		if opts.Tariff != nil {
			// The market: the pool buys in booking order until the flight
			// has its load or the pool is spent.
			if opts.Trial {
				draws = flightStream(i)
			}
			for _, who := range travellers(f, target[i]-spoken(i)) {
				t := who.t
				pooled[i] += t.Party
				// The day of the carrier's offer of a seat in front has
				// come when a traveller books after it.
				if offering.Price > 0 && !offerMade[i] && t.Lead < offering.Days {
					if err := offer(i); err != nil {
						return plan, err
					}
				}
				// The seats of the bookings that were cancelled before
				// this traveller's day are on sale again.
				release(i, t.Lead)
				// The draws that are the traveller's own.
				connect, move := who.connect, who.move
				if opts.Trial || opts.pool != nil {
					pickOnward = func(n int) int { return who.pick % n }
					stays = func() float64 { return who.come }
					quits = func() float64 { return who.cancel }
				} else {
					connect, move = rng.Float64(), -1
				}
				// What the traveller wants: the flight alone, or a trip
				// that goes on from where the flight lands. It is counted
				// before the carrier answers, so that a flight's travellers
				// do not depend on what an earlier flight sold.
				var fits []int
				if connect < opts.Connecting {
					fits = onward(i, t.Party)
					if len(fits) > 0 {
						wanted[fits[0]] += float64(t.Party)
					}
				}
				// A member who wants an award books the flight alone with
				// miles when it has an award seat on sale.
				soldMember = ""
				forMiles = who.pulled
				if loyal && len(fits) == 0 {
					booked, err := award(i, t, who.need)
					if err != nil {
						return plan, err
					}
					if booked {
						continue
					}
				}
				idx, class, spill, gone := []int{i}, "", false, false
				switch {
				case crowded(i, t):
					// The aircraft is full. The limits turned the traveller
					// away if a fare was within what the traveller pays.
					first := idx
					if len(fits) > 0 {
						first = []int{i, fits[0]}
					}
					spill = pays(first, t, who.need)
				case len(fits) > 0:
					// The trip goes on over a second leg. The traveller
					// takes the first onward flight that sells the trip:
					// nobody buys the half of a trip.
					var looked [2]bool
					for _, j := range fits {
						looked[1] = false
						c, s, g := choose([]int{i, j}, t, who.need, looked[:])
						if c != "" {
							idx, class, gone = []int{i, j}, c, g
							break
						}
						spill = spill || s
					}
				default:
					var looked [1]bool
					class, spill, gone = choose(idx, t, who.need, looked[:])
				}
				if class == "" && !spill {
					refused[i] += t.Party
				}
				if class == "" && spill {
					// The carrier's limits turned the traveller away. The
					// record of this flight has the look and no sale. Some
					// of these travellers take another departure.
					spilled[i] += t.Party
					plan.Spilled += t.Party
					if move < 0 {
						move = moveRng.Float64()
					}
					to := ""
					if len(fits) > 0 {
						to = flights[fits[0]].To
					}
					if idx, class, gone = recapture(i, t, who.need, move, to); class != "" && !gone {
						recaptured[idx[0]] += t.Party
						plan.Recaptured += t.Party
					}
				}
				if class == "" || gone {
					continue // the traveller does not travel
				}
				legs := make([]world.Flight, len(idx))
				for n, k := range idx {
					assigned[k] += t.Party
					legs[n] = flights[k]
				}
				if len(idx) > 1 {
					plan.Connecting++
				}
				// A party that will take the carrier's offer of a seat in
				// front waits for it.
				var cand *upCand
				if len(idx) == 1 && idx[0] == i {
					if cand = wantsUp(i, class, t); cand != nil {
						cands[i] = append(cands[i], cand)
					}
				}
				if opts.Dry {
					plan.Records++
					plan.Passengers += t.Party
					continue
				}
				waiting = cand
				if err := emit(legs, t.Party, class, &t); err != nil {
					return plan, err
				}
				waiting = nil
			}
			// The carrier makes its offer of a seat in front, if the day
			// of the offer did not come in the window.
			if err := offer(i); err != nil {
				return plan, err
			}
			// The flight leaves: every booking that is cancelled has been.
			release(i, 0)
			done[i] = true
			continue
		}
		for assigned[i] < target[i] {
			size := partySize(rng)
			if left := target[i] - assigned[i]; size > left {
				size = left
			}
			legs := []world.Flight{f}
			idx := []int{i}
			j := -1
			if rng.Float64() < opts.Connecting {
				if fit := onward(i, size); len(fit) > 0 {
					j = fit[0]
					idx = append(idx, j)
				}
			}
			class := place(idx, size)
			if class == "" && j >= 0 {
				// The connection's cabins will not take the party; travel
				// the one leg.
				idx, j = idx[:1], -1
				class = place(idx, size)
			}
			if class == "" {
				// Cabin by cabin the aircraft is full: the target over the
				// whole seat count overstated what its cabins can take.
				assigned[i] = target[i]
				break
			}
			assigned[i] += size
			if j >= 0 {
				assigned[j] += size
				legs = append(legs, flights[j])
				plan.Connecting++
			}
			if err := emit(legs, size, class, nil); err != nil {
				return plan, err
			}
		}
	}
	if err := flush(); err != nil {
		return plan, err
	}
	// The day as it would fly. A cabin with more passengers than seats
	// puts the rest in the seats another cabin has empty, as the airport
	// does when check-in closes, and denies boarding to those still left.
	if opts.Tariff != nil {
		for i := range flights {
			cab := cabinsOf(i)
			spoiled := 0
			var r Result
			r.Cabins = map[string]CabinSales{}
			shortBy, freeBy := map[string]int{}, map[string]int{}
			for comp, seats := range cab {
				d := inventory.Departure{Capacity: seats, Authorized: room(i, comp, rm.Frames-1), Booked: sold[i][comp], NoShows: away[i][comp]}
				plan.NoShows += d.Booked - d.ShowUps()
				plan.Boarded += d.Boarded()
				shortBy[comp], freeBy[comp] = d.Denied(), seats-d.Boarded()
				spoiled += d.Spoiled()
				r.Seats, r.Limit, r.Booked = r.Seats+seats, r.Limit+d.Authorized, r.Booked+d.Booked
				r.NoShows, r.Boarded = r.NoShows+d.Booked-d.ShowUps(), r.Boarded+d.Boarded()
				if comp == "Y" {
					r.MainSeats, r.MainBooked = seats, d.Booked
				}
				s := upSold[i][comp]
				s.Seats, s.Limit, s.Booked, s.NoShows = seats, max(d.Authorized, seats), d.Booked, d.Booked-d.ShowUps()
				s.Fares = int64(math.Round(cabFares[i][comp]))
				r.Cabins[comp] = s
			}
			// The passengers whom their own cabins cannot seat: in a
			// cabin in front first, and behind only when none in front
			// has a seat, as the carrier's policy says.
			moveUp, moveDown := true, true
			if opts.Oversold != nil {
				moveUp, moveDown = opts.Oversold(code)
			}
			ups, downs, lost := cabins.Seat(shortBy, freeBy, moveUp, moveDown)
			short, empty := 0, 0
			for comp := range cab {
				s := r.Cabins[comp]
				s.Up, s.Down, s.Denied = ups[comp], downs[comp], lost[comp]
				r.Cabins[comp] = s
				short += shortBy[comp]
				empty += ups[comp] + downs[comp]
				plan.Up += ups[comp]
				plan.Down += downs[comp]
				if plan.Cabins == nil {
					plan.Cabins = map[string]CabinSales{}
				}
				plan.Cabins[comp] = plan.Cabins[comp].plus(s)
			}
			if legLoyal != nil {
				// The partners buy miles by the members' own travel on the
				// flight.
				legLoyal[i].Sell(found)
				plan.Loyalty.PartnerCash += legLoyal[i].PartnerCash
				plan.Loyalty.PartnerRevenue += legLoyal[i].PartnerRevenue
				plan.Loyalty.PartnerDeferred += legLoyal[i].PartnerDeferred
			}
			if groupBy != nil && lateBy[i] > 0 {
				// The seats that a group gave back late and that left
				// empty: the main cabin's seats with no booking, up to the
				// seats that came back late.
				late := min(lateBy[i], max(cab["Y"]-sold[i]["Y"], 0))
				groupBy[i].TooLate = late
				plan.Groups.TooLate += late
			}
			// empty is here the passengers who were seated in another
			// cabin.
			moved := min(short, empty)
			plan.Boarded += moved
			plan.Denied += short - moved
			plan.Spoiled += max(spoiled-moved, 0)
			if opts.Each != nil {
				r.Boarded, r.Denied, r.Spoiled = r.Boarded+moved, short-moved, max(spoiled-moved, 0)
				r.Fares, r.Classes = int64(math.Round(legFares[i])), legClasses[i]
				r.Spilled, r.Recaptured = spilled[i], recaptured[i]
				r.Target, r.Pool, r.Refused = target[i], pooled[i], refused[i]
				r.Cancelled, r.Kept = dropped[i], int64(math.Round(keptBy[i]))
				if legBrands != nil {
					r.Brands = legBrands[i]
				}
				if groupBy != nil {
					r.Groups = groupBy[i]
				}
				if legLoyal != nil {
					r.Loyalty = legLoyal[i]
				}
				opts.Each(flights[i], r)
			}
		}
	}
	// The booking windows close: each flight's goes into its record. On
	// a dry day so does who came, which on a flown day the airport tells.
	for i, cabins := range revman {
		for comp, c := range cabins {
			if !opts.Remembered && !still {
				c.cab.Record(c.log)
				c.cab.Sold(c.book)
				c.cab.Cancelled(c.onHand(), c.lost, c.taken)
				if opts.Dry {
					c.cab.Show(sold[i][comp], away[i][comp])
				}
			}
		}
	}
	// Each trip has its own record, so the order of the trips does not
	// count.
	written := map[string]bool{}
	for _, t := range trips {
		if t.log != nil {
			t.cab.Record(t.log)
			t.cab.Sold(t.book)
			written[t.name] = true
		}
	}
	// A trip that the carrier keeps a record of, and that nobody looked
	// at in this booking window, had a departure too: one with no
	// demand. Left out, the record would be of the departures in which
	// somebody looked, and a trip that few look at would be forecast at
	// what it draws when somebody does.
	if opts.RM != nil && !opts.Remembered && !still {
		flown := make(map[string]bool, len(flights))
		for _, f := range flights {
			flown[rm.FlightKey(f.Number, f.From)] = true
		}
		for _, name := range opts.RM.TripKeys(code) {
			if written[name] {
				continue
			}
			_, hops, ok := rm.TripHops(name)
			for _, h := range hops {
				ok = ok && flown[rm.FlightKey(h.Number, h.Board)]
			}
			if rec := opts.RM.PeekTrip(name); ok && rec != nil {
				rec.Record(rec.Begin())
				rec.Sold([rm.Frames][]int{})
			}
		}
	}
	codes := make([]string, 0, len(marketedOut))
	for cr := range marketedOut {
		codes = append(codes, cr)
	}
	sort.Strings(codes)
	for _, cr := range codes {
		if len(marketedOut[cr]) == 0 {
			continue
		}
		if err := sink(ctx, cr, marketedOut[cr]); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

// cabinRM is one flight's cabin as its carrier's revenue management has
// it while the booking window is sold: the record being written, and
// the controls the flight's earlier departures give.
type cabinRM struct {
	cab     *rm.Cabin
	log     *inventory.Log
	seats   int
	classes []string // highest fare first
	at      map[string]int
	st      rm.Strategy // the analyst's lean on the record's controls
	// rules is the analyst's own rules for the flight, and influence
	// what they and a trial's forecaster change in the forecast.
	rules     *rm.Selling
	influence inventory.Influence
	limit     int // the bookings the cabin may hold: its seats, or more
	// limits is the bookings the cabin may hold in each time frame: the
	// limit, or what a rule sets. most is the greatest of them.
	limits  [rm.Frames]int
	most    int
	fare    []float64 // the leg's own fare by class
	top     float64   // the fare of the cabin's highest class
	ap      []int     // advance purchase days by class; -1 when not filed
	learned bool
	ctl     [rm.Frames][]inventory.Control
	protect [rm.Frames]*inventory.Protection
	book    [rm.Frames][]int // seats sold by time frame and class
	total   [rm.Frames]int   // seats sold by time frame
	// nest is the seats sold by time frame and by the class each sale
	// was counted as, and held the same over the whole window. A trip
	// sold by its worth under network control is counted with the class
	// that its worth on the leg covers, and every other sale as its own.
	nest [][]int
	held []int
	// floor is the least value of each class for nesting: its fare, or
	// more than any value where the class has no fare here.
	floor []float64
	// The bookings that were cancelled before the day, by time frame.
	// taken is those cancelled in the frame. lost is those that the
	// cabin held when the frame began and that were cancelled in it or
	// later.
	lost, taken [rm.Frames]int
}

// hold is a booking on a flight that is cancelled before the day, while
// it still holds its seats: the days before departure at which it is
// cancelled, its cabin and seats, the time frame in which it was made,
// and the place of the class that it is counted as, or -1.
type hold struct {
	at                 int
	comp               string
	party, frame, nest int
}

// hold takes the seats of a booking that is cancelled before the day.
// The seats count against the limits until then. nest is as for sell.
// The answer is the place of the class that the seats are counted as,
// or -1 when the cabin does not sell the class.
func (c *cabinRM) hold(frame int, class string, seats, nest int) int {
	k, ok := c.at[class]
	if !ok {
		return -1
	}
	if nest < 0 || nest >= len(c.classes) {
		nest = k
	}
	c.nest[frame][nest] += seats
	c.held[nest] += seats
	c.total[frame] += seats
	return nest
}

// free gives back the seats that hold took.
func (c *cabinRM) free(frame, nest, seats int) {
	c.nest[frame][nest] -= seats
	c.held[nest] -= seats
	c.total[frame] -= seats
}

// cancelled writes a booking to the cabin's count of cancellations: it
// was made in one time frame and is cancelled in until.
func (c *cabinRM) cancelled(frame, until, seats int) {
	c.taken[until] += seats
	for g := frame + 1; g <= until; g++ {
		c.lost[g] += seats
	}
}

// onHand is the bookings that the cabin held when each time frame
// began: those made before it that stay to the day, and those made
// before it that are cancelled in it or later.
func (c *cabinRM) onHand() (held [rm.Frames]int) {
	stay := 0
	for g := 0; g < rm.Frames; g++ {
		held[g] = stay + c.lost[g]
		for _, n := range c.book[g] {
			stay += n
		}
	}
	return held
}

// controls is how the cabin's classes are sold in a time frame, worked
// out when the frame is first reached.
func (c *cabinRM) controls(frame int) []inventory.Control {
	if c.ctl[frame] == nil {
		c.ctl[frame] = c.cab.ControlsUnder(c.influence, frame, 1, func(class string) float64 { return c.fare[c.at[class]] / c.top })
	}
	return c.ctl[frame]
}

// protection is the demand still to come for the cabin from a time
// frame on, in order of what it is worth: the seats to hold back from a
// request of any worth. It is worked out when it is first asked for.
func (c *cabinRM) protection(frame int) *inventory.Protection {
	if c.protect[frame] == nil {
		c.protect[frame] = c.cab.ProtectionUnder(c.influence, frame, 1, func(class string) float64 { return c.fare[c.at[class]] / c.top })
	}
	return c.protect[frame]
}

// floors is the least value of each class of the cabin, the highest
// class first: what a request must be worth on the leg to be nested as
// the class.
func (c *cabinRM) floors() []float64 {
	if c.floor == nil {
		c.floor = make([]float64, len(c.classes))
		for k := range c.floor {
			c.floor[k] = math.Inf(1)
			if c.ap[k] >= 0 && c.fare[k] > 0 {
				c.floor[k] = c.fare[k]
			}
		}
	}
	return c.floor
}

// sell writes a sale to the record and to the frame's counts. revenue
// is what the record has the sale at. nest is the place of the class
// the sale is nested as, or -1 for its own.
func (c *cabinRM) sell(frame int, lowest, class string, seats int, revenue float64, nest int) {
	k, ok := c.at[class]
	if !ok {
		return
	}
	if nest < 0 || nest >= len(c.classes) {
		nest = k
	}
	c.book[frame][k] += seats
	c.nest[frame][nest] += seats
	c.held[nest] += seats
	c.total[frame] += seats
	c.log.Sale(frame, lowest, class, seats, revenue/c.top)
}

// tripRM is the record being written of one whole trip: its legs' main
// cabin classes, the trip's fare by class, and what this booking window
// sold.
type tripRM struct {
	// cab is the trip's record, nil on a day that does not count for a
	// trip that has none. log is this booking window's part of it, nil
	// on a day that does not count.
	cab       *rm.Cabin
	log       *inventory.Log
	name      string
	learned   bool
	influence inventory.Influence
	classes   []string
	at        map[string]int
	fare      []float64
	ap        []int
	top       float64
	ctl       [rm.Frames][]inventory.Control
	book      [rm.Frames][]int
}

// controls is how the trip's classes are sold in a time frame by the
// trip's own record: what a sale in each is worth, and the classes that
// add nothing.
func (t *tripRM) controls(frame int) []inventory.Control {
	if t.ctl[frame] == nil {
		t.ctl[frame] = t.cab.ControlsUnder(t.influence, frame, 1, func(class string) float64 { return t.fare[t.at[class]] / t.top })
	}
	return t.ctl[frame]
}

// sell writes a sale of the whole trip to its record.
func (t *tripRM) sell(frame int, lowest, class string, seats int, paid float64) {
	k, ok := t.at[class]
	if !ok {
		return
	}
	t.book[frame][k] += seats
	t.log.Sale(frame, lowest, class, seats, paid/t.top)
}

// classFares is each class's fare among the fares shown, and its
// advance purchase days, in the order of classes. The class's fare is
// the one anyone may buy; a contract's fare in the same class is a
// discount on it. A class with no fare has -1 days.
func classFares(classes []string, at map[string]int, shown []rung) (fare []float64, ap []int) {
	fare, ap = make([]float64, len(classes)), make([]int, len(classes))
	for k := range ap {
		ap[k] = -1
	}
	for _, r := range shown {
		if k, ok := at[r.class]; ok && (ap[k] < 0 || (len(r.accts) == 0 && float64(r.amount) > fare[k])) {
			fare[k], ap[k] = float64(r.amount), r.ap
		}
	}
	return fare, ap
}

// rung is one fare of a market as a traveller is shown it: the class,
// the amount in cents, the advance purchase days, what the fare allows,
// and who may buy it. back says that the fare is a fare of a round trip,
// or wants a Saturday night away. The amount is then of 1 direction.
type rung struct {
	class           string
	amount          int64
	ap              int
	refundable, fee bool
	channels, accts []string
	back            bool
	// via is the points of the fare's routing where a trip may connect,
	// and anyRoute says that the route is free.
	via      []string
	anyRoute bool
}

// marketedCopy is the marketing carrier's record of a sale on a leg it
// does not fly: the same party, the segment under the marketing code with
// the operator named, its own locator and tickets, and the channel's
// locator where the operator's copy carries the marketing carrier's.
func marketedCopy(op *pnr.PNR, leg world.Flight, owner *allocator, acct string, ticketSeq *uint64) *pnr.PNR {
	m := *op
	m.ID = ""
	m.RecordLocator = owner.take()
	m.Passengers = append([]pnr.Passenger(nil), op.Passengers...)
	m.Segments = make([]pnr.Segment, len(op.Segments))
	for i, sg := range op.Segments {
		sg.Carrier, sg.FlightNum, sg.OperatingCarrier = leg.Marketing, leg.MarketingNumber, leg.Carrier
		m.Segments[i] = sg
	}
	m.SSRs = append([]pnr.SSR(nil), op.SSRs...)
	for i := range m.SSRs {
		m.SSRs[i].Carrier = leg.Marketing
	}
	m.Remarks = []pnr.Remark{{Text: fmt.Sprintf("OPERATED BY %s AS %s%s", leg.Carrier, leg.Carrier, strings.TrimLeft(leg.Number, "0"))}}
	if op.Pricing != nil {
		pc := *op.Pricing
		pc.Passengers = append([]pnr.PassengerPricing(nil), op.Pricing.Passengers...)
		m.Pricing = &pc
	}
	m.Tickets = make([]pnr.Ticket, len(op.Tickets))
	for i, t := range op.Tickets {
		*ticketSeq++
		t.Number = pnr.TicketNumber{AirlineCode: acct, Serial: fmt.Sprintf("%010d", *ticketSeq)}
		t.Coupons = append([]pnr.Coupon(nil), t.Coupons...)
		m.Tickets[i] = t
	}
	// The channel's locator stays on the record the passenger booked; the
	// operator's copy carries this record's locator instead.
	m.Locators = append([]pnr.ExternalLocator(nil), op.Locators...)
	return &m
}

// loadFactor is one flight's share of seats sold before the day: the
// target, moved by the hour (the banks people want run fuller than the
// late evening) and by the flight's own luck.
func loadFactor(base float64, f world.Flight, rng *rand.Rand) float64 {
	return loadFactorAt(base, (f.DepMin/60)%24, rng)
}

// loadFactorAt is loadFactor for a flight that leaves in an hour of the
// day, by the clock that its passengers live by.
func loadFactorAt(base float64, hour int, rng *rand.Rand) float64 {
	lf := base + (rng.Float64()*0.22 - 0.12)
	switch {
	case hour >= 6 && hour <= 9, hour >= 15 && hour <= 19:
		lf += 0.05
	case hour >= 21 || hour < 5:
		lf -= 0.10
	}
	return math.Max(0.30, math.Min(0.98, lf))
}

// partySize is how many seats one booking takes: holiday travel skews to
// pairs and families.
func partySize(rng *rand.Rand) int {
	r := rng.Float64()
	switch {
	case r < 0.42:
		return 1
	case r < 0.74:
		return 2
	case r < 0.87:
		return 3
	case r < 0.96:
		return 4
	case r < 0.99:
		return 5
	default:
		return 6
	}
}

// record is one booking: a party on one or two legs, with everything a
// record at the carrier carries.
func record(rng *rand.Rand, carrier, acct string, legs []world.Flight, seats int, class string, sold *brand.Brand, seat bool, who *market.Traveller, member string, opts Options, own *allocator, channels map[string]*allocator, ticketSeq *uint64) *pnr.PNR {
	day := opts.Day
	surname := surnames[rng.Intn(len(surnames))]
	// Booked between a week and five months out, most of it six to ten
	// weeks before: a holiday is planned. A traveller from the market
	// booked when they did.
	booked := day.AddDate(0, 0, -(7 + int(math.Abs(rng.NormFloat64())*35) + rng.Intn(21)))
	if who != nil {
		booked = day.AddDate(0, 0, -who.Lead)
	}
	if who != nil {
		// At some minute of that day no later than the hour the flight
		// leaves, so the days in hand are whole.
		leaves := legs[0].DepMin
		if opts.Clock != nil {
			leaves = opts.Clock(legs[0])
		}
		booked = booked.Add(time.Duration(rng.Intn(max(leaves, 1))) * time.Minute)
	} else {
		booked = booked.Add(time.Duration(rng.Intn(14*60)+7*60) * time.Minute)
	}
	rec := &pnr.PNR{
		RecordLocator: own.take(),
		Status:        pnr.StatusTicketed,
		CreatedAt:     booked,
		UpdatedAt:     booked.Add(time.Duration(rng.Intn(48)) * time.Hour),
		ReceivedFrom:  "P",
		Contacts:      []pnr.Contact{{Type: "phone", Text: fmt.Sprintf("%s %03d-%03d-%04d-M", homeCity(legs[0]), 200+rng.Intn(800), rng.Intn(1000), rng.Intn(10000))}},
	}

	// The party: adults, a share of children in parties of two or more, and
	// now and then an infant on an adult's lap, who takes no seat. One party
	// in a few thousand has a cello: it takes the last seat of the party,
	// under the passenger's surname, and is as real a seat as any.
	cello := seats >= 2 && rng.Float64() < opts.Cellos
	people := seats
	if cello {
		people--
	}
	kids := 0
	if people >= 2 && rng.Float64() < 0.28 {
		kids = 1 + rng.Intn(min(people-1, 3))
	}
	for i := 0; i < people; i++ {
		p := pnr.Passenger{Ref: i + 1, Surname: surname, Type: pnr.PaxAdult}
		if i < kids {
			p.Type = pnr.PaxChild
			p.Given = givenChild[rng.Intn(len(givenChild))]
			if rng.Intn(2) == 0 {
				p.Title = "MSTR"
			} else {
				p.Title = "MISS"
			}
		} else if rng.Intn(2) == 0 {
			p.Given, p.Title = givenM[rng.Intn(len(givenM))], "MR"
		} else {
			p.Given = givenF[rng.Intn(len(givenF))]
			p.Title = []string{"MRS", "MS", "MS"}[rng.Intn(3)]
		}
		if p.Type == pnr.PaxAdult && rng.Float64() < 0.35 && opts.Awards == nil {
			// With no programme a passenger in 3 has a number that nothing
			// reads. With a programme the members have theirs, below.
			p.FrequentFlyer = []string{fmt.Sprintf("%s%09d", carrier, rng.Intn(1_000_000_000))}
		}
		rec.Passengers = append(rec.Passengers, p)
	}
	// The member of the party is its first adult. The record has the
	// member's number, and a request FQTV for the carrier with it.
	memberRef := 0
	if ff, ok := pnr.ParseFrequentFlyer(member); ok {
		for i := range rec.Passengers {
			if rec.Passengers[i].Type == pnr.PaxAdult {
				rec.Passengers[i].FrequentFlyer = []string{ff.String()}
				memberRef = rec.Passengers[i].Ref
				break
			}
		}
		if memberRef > 0 {
			rec.SSRs = append(rec.SSRs, pnr.FrequentFlyerSSR(pnr.SSRFrequentFlyer, carrier, ff, memberRef))
		}
	}
	if cello {
		rec.Passengers = append(rec.Passengers, pnr.Passenger{Ref: len(rec.Passengers) + 1, Surname: surname, Given: "CBBG", Type: pnr.PaxAdult})
	}
	if kids < people && rng.Float64() < 0.03 {
		rec.Passengers = append(rec.Passengers, pnr.Passenger{Ref: len(rec.Passengers) + 1, Surname: surname,
			Given: givenChild[rng.Intn(len(givenChild))], Title: "INF", Type: pnr.PaxInfant, Infant: true})
	}

	// The itinerary, in one booking class throughout.
	for k, f := range legs {
		dep := day.Add(time.Duration(f.DepMin) * time.Minute)
		arr := day.Add(time.Duration(f.ArrMin) * time.Minute)
		sg := pnr.Segment{
			Ref: k + 1, Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, Class: class,
			Depart: day, WireDate: strings.ToUpper(day.Format("02Jan")),
			DepartTime: dep.Format("1504"), ArriveTime: arr.Format("1504"),
			Board: f.From, Off: f.To, Status: "HK", Seats: seats,
		}
		if sold != nil {
			sg.Brand = sold.Code
		}
		rec.Segments = append(rec.Segments, sg)
		if f.Marketing != "" && rng.Float64() < 0.7 {
			rec.Remarks = append(rec.Remarks, pnr.Remark{Text: fmt.Sprintf("CODESHARE SOLD AS %s%s OPERATED BY %s%s",
				f.Marketing, strings.TrimLeft(f.MarketingNumber, "0"), f.Carrier, strings.TrimLeft(f.Number, "0"))})
		}
	}

	// Special service requests, at the rates a holiday day runs them.
	for _, p := range rec.Passengers {
		switch {
		case p.Given == "CBBG":
			rec.SSRs = append(rec.SSRs, ssr("CBBG", carrier, p.Ref, len(legs), "CELLO"))
		case p.Type == pnr.PaxInfant:
			rec.SSRs = append(rec.SSRs, ssr("INFT", carrier, p.Ref, len(legs), fmt.Sprintf("%s/%s", p.Surname, p.Given)))
		case p.Type == pnr.PaxChild:
			rec.SSRs = append(rec.SSRs, ssr("CHLD", carrier, p.Ref, len(legs), ""))
			if rng.Float64() < 0.04 {
				rec.SSRs = append(rec.SSRs, ssr("UMNR", carrier, p.Ref, len(legs), "UM12"))
			}
		default:

			r := rng.Float64()
			switch {
			case r < 0.025:
				rec.SSRs = append(rec.SSRs, ssr([]string{"WCHR", "WCHR", "WCHS", "WCHC"}[rng.Intn(4)], carrier, p.Ref, len(legs), ""))
			case r < 0.035:
				rec.SSRs = append(rec.SSRs, ssr([]string{"VGML", "KSML", "GFML", "DBML"}[rng.Intn(4)], carrier, p.Ref, len(legs), ""))
			case r < 0.041:
				rec.SSRs = append(rec.SSRs, ssr("PETC", carrier, p.Ref, len(legs), "1 DOG 6KG"))
			case r < 0.046:
				rec.SSRs = append(rec.SSRs, ssr("BLND", carrier, p.Ref, len(legs), ""))
			}
		}
	}

	// The kinds of a traveller's party were drawn before the sale, and the
	// fares that the sale counted are theirs (partyKinds). The record is
	// made to agree with them here, after each draw of its own passengers.
	if who != nil {
		agreeKinds(rec, who.Children, who.Infant, carrier, len(legs))
	}

	// The party asked for seats chosen in advance. The request is the
	// party's: it names no passenger. A passenger whose brand has no seat
	// in its price pays for the seat.
	if seat {
		rec.SSRs = append(rec.SSRs, pnr.SSR{Code: brand.SeatRequest, Carrier: carrier, Status: "HK", Count: seats})
	}

	// Tickets: one per name, a coupon per leg, issued when the record was
	// made or within the day.
	issued := booked.Add(time.Duration(rng.Intn(24)) * time.Hour)
	for _, p := range rec.Passengers {
		*ticketSeq++
		t := pnr.Ticket{Number: pnr.TicketNumber{AirlineCode: acct, Serial: fmt.Sprintf("%010d", *ticketSeq)},
			PaxRef: p.Ref, IssuedAt: issued, IssuedBy: "FILL"}
		for k := range legs {
			c := pnr.Coupon{Number: k + 1, SegmentRef: k + 1, Status: pnr.CouponOpen}
			if sold != nil {
				// The coupon prints the brand's free baggage allowance,
				// where the brand states one.
				c.Baggage = sold.Allowance()
			}
			t.Coupons = append(t.Coupons, c)
		}
		rec.Tickets = append(rec.Tickets, t)
	}

	// Who sold it: a distribution system, with its own locator on the
	// record, or the carrier direct. A traveller from the market bought
	// where they shop: on the carrier's own site, or from an online
	// agency, a travel management company or an agent, each of which
	// books through a distribution system.
	direct := rng.Float64() < opts.Direct
	kind := "gds"
	if who != nil {
		direct, kind = who.Channel == market.Direct, who.Channel
	}
	if direct {
		rec.Origin = pnr.Origin{Party: carrier, Agent: "web", Channel: "direct"}
		for i := range rec.Tickets {
			rec.Tickets[i].IssuedBy = carrier
		}
	} else {
		ch := opts.Channels[rng.Intn(len(opts.Channels))]
		agent, connected := fmt.Sprintf("%s%04d", ch, rng.Intn(10000)), false
		if who != nil && opts.Seller != nil {
			if a, system, direct := opts.Seller(rng, kind, carrier, legs[0]); a != "" {
				agent, connected = a, direct
				if channels[system] != nil {
					ch = system
				}
			}
		}
		if connected {
			// The agency booked on the carrier's own system: the record
			// is the carrier's alone, and names the agency.
			rec.Origin = pnr.Origin{Party: carrier, Agent: agent, Channel: "ndc"}
			ch = carrier
		} else {
			rec.Locators = []pnr.ExternalLocator{{Owner: ch, Value: channels[ch].take()}}
			rec.Origin = pnr.Origin{Party: ch, Agent: agent, Channel: kind}
		}
		for i := range rec.Tickets {
			rec.Tickets[i].IssuedBy = ch
		}
	}
	if who != nil {
		rec.Origin.Account = who.Account
	}
	// The contact for operations, by the channel that sold the booking
	// (contacts.go).
	rec.SSRs = append(rec.SSRs, contactsOf(rec)...)
	// A traveller who comes back, with a Saturday night away, is priced
	// for this direction of a round trip (oneDirection).
	priced := opts.Tariff
	if priced != nil && who != nil && comesBack(*who) {
		priced = oneDirection{priced}
	}
	rule := laws.KindRuleOf(laws.FareInternational)
	if opts.KindRule != nil {
		rule = opts.KindRule(legs)
	}
	if priced != nil && !price(rec, priced, booked, legs, rule) && who != nil {
		// The traveller chose a fare the pricing would not sell them: the
		// two disagree about a rule, and the record says so.
		rec.Remarks = append(rec.Remarks, pnr.Remark{Text: "FARE AS CHOSEN NOT SOLD - REPRICED Y FROM " + class})
	}
	return rec
}

func ssr(code, carrier string, pax, legs int, text string) pnr.SSR {
	return pnr.SSR{Code: code, Carrier: carrier, Status: "HK", Count: 1, PaxRef: pax, Text: text}
}

// bookingClass draws the class a party sits in: mostly economy fare
// buckets, a business share, a few first.
func bookingClass(rng *rand.Rand) string {
	r := rng.Float64()
	switch {
	case r < 0.02:
		return "F"
	case r < 0.11:
		return []string{"J", "C", "D"}[rng.Intn(3)]
	case r < 0.30:
		return "Y"
	case r < 0.55:
		return []string{"B", "M", "H"}[rng.Intn(3)]
	default:
		return []string{"Q", "K", "L", "V", "S", "N"}[rng.Intn(6)]
	}
}

// homeCity is where the phone number is from: the boarding point, mostly.
func homeCity(f world.Flight) string { return f.From }

func legKM(legs []world.Flight, k int) int {
	if k < len(legs) {
		return legs[k].KM
	}
	return 0
}

// price prices a record against the tariff as of its booking date. The
// class was drawn at random; if the rules will not sell it this far out the
// party is moved to full fare, which is what the passenger would have been
// offered.
func price(rec *pnr.PNR, t fare.Tariff, booked time.Time, legs []world.Flight, rule laws.KindRule) (asChosen bool) {
	asChosen = true
	req := fare.Request{Purchased: booked, Sale: fare.Sale{Channel: rec.Origin.Channel, Account: rec.Origin.Account}}
	for k, s := range rec.Segments {
		// The times are the schedule's, counted from the start of the day:
		// a leg that leaves after midnight leaves after the one before it.
		dep, arr := s.Depart, time.Time{}
		if k < len(legs) {
			dep = s.Depart.Add(time.Duration(legs[k].DepMin) * time.Minute)
			arr = s.Depart.Add(time.Duration(legs[k].ArrMin) * time.Minute)
		}
		req.Segments = append(req.Segments, fare.Segment{Carrier: s.Carrier, FlightNum: s.FlightNum, Origin: s.Board, Destination: s.Off, Class: s.Class,
			Depart: dep, Arrive: arr, Miles: int(float64(legKM(legs, k)) / 1.609), Brand: s.Brand})
	}
	// The fare of each kind is the tariff's for the kind of market
	// (laws.KindRuleOf). The fare engine has 1 table for each market: a
	// child at 75 % and an infant on a lap at 10 %. Where the rule of the
	// market gives a child the adult's fare, the child is priced as an
	// adult. Where it gives an infant on a lap nothing, the engine is not
	// asked for the infant, and the record has a line of 0 for it.
	var refs, free []int
	var kinds []string
	for _, p := range rec.Passengers {
		kind := fare.Adult
		switch {
		case p.Infant:
			if rule.LapInfant == 0 {
				free = append(free, p.Ref)
				continue
			}
			kind = fare.Infant
		case p.Type == pnr.PaxChild:
			kind = fare.Child
		}
		asked := kind
		if kind == fare.Child && rule.Child == 1 {
			asked = fare.Adult
		}
		req.Passengers = append(req.Passengers, asked)
		refs, kinds = append(refs, p.Ref), append(kinds, string(kind))
	}
	q, err := fare.Price(t, req)
	if err != nil {
		for i := range req.Segments {
			req.Segments[i].Class, req.Segments[i].Brand = "Y", ""
		}
		q, err = fare.Price(t, req)
		if err != nil {
			return false
		}
		for i := range rec.Segments {
			rec.Segments[i].Class, rec.Segments[i].Brand = "Y", ""
		}
		asChosen = false
	}
	pr := &pnr.Pricing{Currency: q.Currency, Base: q.Base.Amount, Taxes: q.Taxes.Amount, Total: q.Total.Amount, PricedAt: booked,
		CarrierFees: q.CarrierFees.Amount, Calc: q.Calc}
	for i, pq := range q.Passengers {
		pp := pnr.PassengerPricing{Ref: refs[i], Type: kinds[i], Base: pq.Base.Amount, Total: pq.Total.Amount}
		for _, tl := range pq.Taxes {
			pp.Taxes += tl.Amount.Amount
		}
		for _, sf := range pq.Segments {
			pp.Bases = append(pp.Bases, sf.Basis)
			pp.Segments = append(pp.Segments, sf.Base.Amount)
		}
		pr.Passengers = append(pr.Passengers, pp)
	}
	for _, ref := range free {
		pr.Passengers = append(pr.Passengers, pnr.PassengerPricing{Ref: ref, Type: string(fare.Infant)})
	}
	for i := range rec.Segments {
		if i < len(q.Passengers[0].Segments) {
			rec.Segments[i].FareBasis = q.Passengers[0].Segments[i].Basis
			rec.Segments[i].Brand = q.Passengers[0].Segments[i].Brand
		}
	}
	for _, c := range q.Components {
		pr.Components = append(pr.Components, pnr.FareComponent{Carrier: c.Fare.Carrier, Basis: c.Fare.Basis, Brand: c.Fare.Brand, From: c.From, To: c.To, Amount: c.Amount.Amount, Unit: c.Unit})
	}
	rec.Pricing = pr
	// The coupons carry the value: the segment's base plus the passenger's
	// taxes spread across their coupons.
	for ti := range rec.Tickets {
		tk := &rec.Tickets[ti]
		var pp *pnr.PassengerPricing
		for k := range pr.Passengers {
			if pr.Passengers[k].Ref == tk.PaxRef {
				pp = &pr.Passengers[k]
			}
		}
		if pp == nil {
			continue
		}
		for ci := range tk.Coupons {
			idx := tk.Coupons[ci].SegmentRef - 1
			if idx < 0 || idx >= len(pp.Segments) {
				continue
			}
			v := pp.Segments[idx] + pp.Taxes/int64(len(pp.Segments))
			tk.Coupons[ci].Amount = fmt.Sprintf("%d.%02d", v/100, v%100)
			tk.Coupons[ci].Currency = pr.Currency
		}
	}
	return asChosen
}

// partyKinds draws the kinds of a party before the sale: how many of it
// are children, and whether it has an infant on a lap. 28 parties in 100
// of 2 or more have 1 to 3 children, and 1 adult at the least. 3 parties
// in 100 have an infant on an adult's lap, who takes no seat. Each party
// takes 3 draws, so that the stream of the next party does not depend on
// this one.
func partyKinds(rng *rand.Rand, party int) (children int, infant bool) {
	some, many, lap := rng.Float64(), rng.Intn(6), rng.Float64()
	if party >= 2 && some < 0.28 {
		children = 1 + many%min(party-1, 3)
	}
	return children, lap < 0.03
}

// partyFare is what a party pays for a trip at 1 adult's fare: each
// passenger the fare of its kind by the rule of the kind of market
// (laws.FareOf). A party with no child and no infant pays the adult's
// fare for each seat.
func partyFare(adult int64, t market.Traveller, rule func(legs []world.Flight) laws.KindRule, legs []world.Flight) int64 {
	if t.Children == 0 && !t.Infant {
		return adult * int64(t.Party)
	}
	r := laws.KindRuleOf(laws.FareInternational)
	if rule != nil {
		r = rule(legs)
	}
	kinds := make([]laws.Kind, 0, t.Party+1)
	for i := 0; i < t.Party; i++ {
		if i < t.Children {
			kinds = append(kinds, laws.KindChild)
			continue
		}
		kinds = append(kinds, laws.KindAdult)
	}
	if t.Infant {
		kinds = append(kinds, laws.KindLapInfant)
	}
	fares, _ := laws.PartyFare(kinds, adult, r)
	return fares
}

// agreeKinds makes the kinds of a record's passengers those that were
// drawn for the party before the sale (partyKinds), so that the record is
// priced with the fares that the sale counted: so many children in seats,
// and an infant on a lap or none.
//
// The record draws its own passengers first, as it did when it alone
// knew their kinds, and this changes them after. Those draws stay because
// the records and the travellers of a day have 1 stream: a draw less here
// is another traveller on each later flight, and each figure of the day
// then moves with it.
//
// A child that the party does not have is an adult, the last child first.
// A child that the record does not have is made of an adult, the last
// adult first. A party has 1 adult at the least, so the first adult, who
// is the member of the party, stays an adult. A party whose seats are all
// its passengers' has no cello: the cello's seat is an adult's.
func agreeKinds(rec *pnr.PNR, children int, infant bool, carrier string, legs int) {
	var people []int
	cello, lap := -1, -1
	for i, p := range rec.Passengers {
		switch {
		case p.Infant:
			lap = i
		case p.Given == "CBBG":
			cello = i
		default:
			people = append(people, i)
		}
	}
	drop := func(ref int, codes ...string) {
		kept := rec.SSRs[:0]
		for _, s := range rec.SSRs {
			gone := false
			for _, c := range codes {
				gone = gone || (s.PaxRef == ref && s.Code == c)
			}
			if !gone {
				kept = append(kept, s)
			}
		}
		rec.SSRs = kept
	}
	if cello >= 0 && children > len(people)-1 {
		p := &rec.Passengers[cello]
		p.Given, p.Title = givenF[len(p.Surname)%len(givenF)], "MS"
		drop(p.Ref, "CBBG")
		people = append(people, cello)
	}
	children = max(min(children, len(people)-1), 0)
	have := 0
	for _, i := range people {
		if rec.Passengers[i].Type == pnr.PaxChild {
			have++
		}
	}
	for k := len(people) - 1; k >= 0 && have > children; k-- {
		p := &rec.Passengers[people[k]]
		if p.Type != pnr.PaxChild {
			continue
		}
		p.Type, p.Title = pnr.PaxAdult, []string{"MR", "MS"}[k%2]
		drop(p.Ref, "CHLD", "UMNR")
		have--
	}
	for k := len(people) - 1; k >= 0 && have < children; k-- {
		p := &rec.Passengers[people[k]]
		if p.Type == pnr.PaxChild {
			continue
		}
		p.Type, p.Title, p.FrequentFlyer = pnr.PaxChild, []string{"MSTR", "MISS"}[k%2], nil
		rec.SSRs = append(rec.SSRs, ssr("CHLD", carrier, p.Ref, legs, ""))
		have++
	}
	switch {
	case lap >= 0 && !infant:
		ref := rec.Passengers[lap].Ref
		rec.Passengers = append(rec.Passengers[:lap], rec.Passengers[lap+1:]...)
		drop(ref, "INFT")
	case lap < 0 && infant && len(rec.Passengers) > 0:
		surname := rec.Passengers[0].Surname
		p := pnr.Passenger{Ref: len(rec.Passengers) + 1, Surname: surname, Given: givenChild[len(surname)%len(givenChild)], Title: "INF", Type: pnr.PaxInfant, Infant: true}
		rec.Passengers = append(rec.Passengers, p)
		rec.SSRs = append(rec.SSRs, ssr("INFT", carrier, p.Ref, legs, fmt.Sprintf("%s/%s", p.Surname, p.Given)))
	}
}
