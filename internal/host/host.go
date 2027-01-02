// Package host runs carrier reservation systems as tenants.
//
// One process, many carriers: each tenant is a complete Jetway gateway --
// identity, inventory, PNR store -- holding one real TCP link to the message
// switch and reaching everything else by teletype address through it. That is
// not an efficiency hack. It is how the industry is actually shaped: most of
// the world's carriers are tenants of a handful of hosted reservation systems,
// and the ones that are not still hold one circuit to the network, not one per
// partner.
package host

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/adamf/jetway/pkg/atfm"
	"github.com/adamf/jetway/pkg/ats"
	"github.com/adamf/jetway/pkg/avail"
	"github.com/adamf/jetway/pkg/avs"
	"github.com/adamf/jetway/pkg/baggage"
	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/fare"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/inventory"
	"github.com/adamf/jetway/pkg/matip"
	"github.com/adamf/jetway/pkg/metrics"
	"github.com/adamf/jetway/pkg/mvt"
	"github.com/adamf/jetway/pkg/pnl"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/rescode"
	"github.com/adamf/jetway/pkg/store"
	"github.com/adamf/jetway/pkg/transport"
	"github.com/adamf/jetway/pkg/typeb"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"

	"math"
)

// Tenant is one carrier's running system.
// link is the shape both circuit clients share: the plain framed transport
// and MATIP. A tenant runs whichever its carrier's circuit uses.
type link interface {
	Run(ctx context.Context) error
	Send(ctx context.Context, peer string, raw []byte) error
}

// LinkUp reports whether the tenant's own side of its link to the switch
// has come up. The switch counts a link when it has the tenant's hello,
// and the tenant has the link a moment later: a tenant that sends in that
// moment is refused by its own link. A world's boot waits for both sides.
func (t *Tenant) LinkUp() bool {
	return t != nil && t.linkUp != nil && t.linkUp.Load()
}

type Tenant struct {
	// controller is the carrier's revenue management: the forecast and
	// the ladder each cabin sells under.
	controller *inventory.Controller
	// interline offers other carriers' flights to connect onto; pendingThrough
	// are through check-in requests awaiting their DCRCKA.
	interline func(f world.Flight) []world.Flight
	border    string
	overrides *equipmentOverrides
	// divided is the cabins of the legs whose divider a seat moved today
	// (divider.go).
	divided     *dividedCabins
	substituted map[dcs.Key]string
	countryOf   func(iata string) string
	// brands gives a carrier's ladder of brands, and legBrand is the brand
	// of each booking on a leg, by the leg and the booking's locator, as
	// the name lists read it from the records.
	brands   func(carrier string) brand.Ladder
	brandMu  sync.Mutex
	legBrand map[string]map[string]string
	// legBooked is, for each leg and each record on it, the days before
	// the day of departure on which the record was made. The airport
	// reads it for the offer of a seat in front (cabins.go).
	legBooked map[string]map[string]int
	// legEarlier is the earlier flights of the day of each party on a
	// leg, by the leg and the party's key on the airport's list, as the
	// name lists read them from the records: a party that does not come
	// for an earlier flight of its booking is not at this airport
	// (ground.go, drawn).
	legEarlier map[string]map[string][]earlierLeg
	// loyal says that the carrier runs its frequent flyer programme at
	// the airport, and upgrades is the members that it moved into a
	// higher cabin today, by tier (loyalty.go).
	loyal    bool
	loyMu    sync.Mutex
	upgrades map[string]int
	apisSent map[dcs.Key]int
	// pnrgovSent is how many records the last PNR push to the state named,
	// per flight; retimed is the day's time change on a flight, when the
	// carrier announced one.
	pnrgovSent map[dcs.Key]int
	retimed    map[dcs.Key]string
	// rushed describes the short-shipped bags a departure sent on after it,
	// and rushIn has the tags of the unaccompanied bags each of this
	// carrier's stations has been told to expect.
	rushed map[dcs.Key]string
	rushIn map[string]map[string]bool
	// The bag office (tracing.go): bags a departure left behind by the
	// flight that should have carried them and by the flight rushing them,
	// the AHL files open by tag, the panel's line per departure, the
	// counters, and the sender tests substitute.
	shortAt     map[dcs.Key][]shortBag
	rushTags    map[dcs.Key][]shortBag
	openAHL     map[string]*baggage.TracingFile
	traced      map[dcs.Key]string
	tracing     Tracing
	tracingSeq  int
	tracingSend func(ctx context.Context, from string, addrs []string, text, kind string) error
	// The network programme (network.go) and what it reads. seatPrice
	// is the price of a seat as the controller has it: an analyst's
	// where a rule sets one, and else the programme's.
	net          *networkRM
	seatPrice    func(carrier, flightNum, wireDate, board, compartment string) (float64, bool)
	rushDecision func(ctx context.Context, f world.Flight, day time.Time, bags int) bool
	dayPos       func() float64
	clockRuns    func() bool
	partnerRoom  atomic.Pointer[PartnerRoom]
	taxi         func(f world.Flight) (out, in int)
	tariff       fare.Tariff
	learned      func(carrier, flightNum, board, off, compartment string) []inventory.ClassDemand
	capacity     inventory.Capacity
	bookingDate  time.Time
	// begins is the minute of the UTC day at which the carrier's operating
	// day begins (world.Carrier.DayStart): the minutes of its flights are
	// from that minute to 1,440 after it.
	begins         int
	pendingMu      sync.Mutex
	pendingThrough map[string]throughPending
	// channelCost says whether the carrier holds seats for its own
	// channels (see Options.ChannelCost), and avsSent is what the
	// distribution systems were last told about each class of the day's
	// flights beyond the four every broadcast carries.
	channelCost func(carrier string) (int64, bool)
	avsSent     map[avail.Key]avail.Status
	// touched is the flights whose seats or classes have changed since
	// the last broadcast looked at them, by number and boarding point;
	// avsTurn counts the broadcasts.
	touchedMu  sync.Mutex
	touched    map[string]bool
	touchedAll bool
	avsTurn    int
	// avsDay is the day of the week of the date at the last look at the
	// ladders, when the calendar counts.
	avsDay      time.Weekday
	avsDayKnown bool
	// touchSignal wakes the broadcast of changes.
	touchSignal chan struct{}
	Carrier     world.Carrier
	Gateway     *gateway.Gateway
	Store       store.Store
	Inventory   *inventory.Inventory
	// doors keeps 2 things apart: a request that the inventory decides,
	// and the count that is made again from the book. loading says that
	// the book of the carrier's day is being written: no request is
	// confirmed until the count has it (BeginLoad). It is read without
	// the doors.
	doors   sync.RWMutex
	loading atomic.Bool
	// forced is the status that a seat of revenue management forced on a
	// class of a departure (ForceClass), under forcedMu.
	forcedMu sync.Mutex
	forced   map[string]string

	flights []world.Flight
	// dayOfWeek is Options.DayOfWeek, and ofDay keeps the flights of each
	// day of the week (calendar.go).
	dayOfWeek    func(time.Time) (time.Weekday, bool)
	ofDay        dayLists
	client       link
	linkUp       *atomic.Bool // the tenant's own side of the link has come up
	watch        string       // teletype address operational messages are copied to
	distribution []string
	distMu       sync.Mutex
	partners     []string
	log          *slog.Logger

	// pnlSent remembers what each flight's PNL said, keyed by flight/date,
	// so the ADL can carry the diff rather than the world.
	pnlMu   sync.Mutex
	pnlSent map[string]map[string]nameItem
	// listOut and listIn count, for a flight, the messages of its name
	// list and of the amendments that the carrier sent, and those that the
	// airport has taken. listLost has the flights whose list did not come
	// in the time of AwaitList. Each is under pnlMu.
	listOut, listIn map[string]int
	listLost        map[string]bool
	// off is the parties that the carrier has taken off a flight whose
	// name list has gone, by the flight's key at the airport and the
	// party's key on the list. offMu puts the 2 things that can meet at
	// the counter in an order: the wave that accepts a party, and the
	// amendment that takes it off (takenOff).
	offMu sync.Mutex
	off   map[string]bool

	// DCS is this carrier's departure control, fed through the gateway's
	// Ground seam; the rest of the ground side is in ground.go.
	DCS       *dcs.Station
	groundMu  sync.Mutex
	sortation map[string]map[string]bool // flight/date -> tags the sortation system holds
	// wires counts what the carrier's own desks have sent each other for
	// each departure, and what has arrived (wire.go).
	wires     map[string]*wire
	boarded   map[string]int // flight/date -> boarded count at close
	arrivals  map[dcs.Kind]int
	cancelled map[string]cancelMark // flight/date/board -> the day's cancellation
	// reaccom moves the passengers of a cancelled flight who are in the
	// carrier's own book (reaccom.go). Nil until the world gives it the
	// schedule to move them in.
	reaccom *reaccom
	// couponMode is when departure control changes the coupons, and
	// couponCount what it did to them today (coupons.go).
	couponMode  string
	couponCount CouponCounts
	// noShowPolicy is what the carrier does with the later flights of a
	// passenger who did not come, and noShowCount what it did today
	// (noshow.go).
	noShowPolicy string
	noShowCount  NoShowCounts
	flightsByNum map[string]world.Flight
	// marketed are the legs this carrier sells but does not fly, by
	// marketing number and boarding point.
	marketed       map[string]world.Flight
	codeshares     atomic.Int64
	partnerRefused atomic.Int64
	inboundDelay   func(world.Flight, time.Time) int
	// inboundCancelled is Options.InboundCancelled.
	inboundCancelled func(world.Flight, time.Time) bool
	// connect and departureDelay are Options.Connect and
	// Options.DepartureDelay; missed is the parties that missed a
	// connection today, each counted once.
	connect        func(in, out world.Flight) int
	departureDelay func(world.Flight, time.Time) int
	// delayCodes is Options.DelayCodes.
	delayCodes func(world.Flight, time.Time) []DelayCode
	missedMu   sync.Mutex
	missed     map[string]Missed
	// made is the parties that made a connection today, as missed is those
	// that missed one.
	made map[string]Missed
	// denied is the passengers denied boarding today, and shown is how
	// revenue management hears who came for a closed flight.
	denied []Denied
	shown  func(carrier, flightNum, board, compartment string, booked, away int)
	// mostAuthorized is the most bookings that a time frame of a cabin's
	// booking window was authorised (Options.MostAuthorized).
	mostAuthorized func(carrier, flightNum, board, compartment string, seats int) int
	// extras is what the day's passengers bought beside the seat, in
	// cents by service, and extraUnits how many of each.
	extras     map[string]int64
	extraUnits map[string]int
	// cabinPolicy is the carrier's policies for the cabins at the
	// airport (cabins.go). cabinMoves is the passengers of today's closed
	// flights who flew in another cabin for want of a seat, and upSold
	// the seats in front that were sold at check-in today.
	cabinPolicy func() CabinPolicy
	// upgradeDraw, when set, is the place of a passenger among the
	// travellers in the order of what room is worth to them, from 0 to
	// 1, in place of the draw from the passenger's record. toCome, when
	// set, is the bookings that a cabin's forecast still expects on the
	// day, in place of the carrier's own forecast.
	upgradeDraw func(p *dcs.Passenger) float64
	toCome      func(f world.Flight, day time.Time, cabin string) float64
	cabinMoves  []CabinMove
	upSold      int
	// carried is the passengers each of the day's departures left with,
	// as its door counted them. It outlives the departure control record,
	// which is forgotten when the flight lands.
	carried map[string]int
	// The operations desk: which day is being flown, the ICAO indicators
	// of the airports, and the air traffic services messages received.
	day  time.Time
	icao func(iata string) string
	// operators is Options.Operators. callsigns gives the carrier's
	// flight for the callsign of each flight that an operator flies for
	// it.
	operators map[string]world.Carrier
	callsigns map[string]string
	atsSeen   map[ats.Type]int
	// atfmSeen counts the Network Manager's slot messages by title; slots
	// is the current slot line per flight and date.
	atfmSeen map[atfm.Title]int
	slots    map[string]string
	// advisories is the advisories of the command centre of the United
	// States that operations heard today.
	advisories []AdvisoryNote
	// atsByFlight is what air traffic services said about each flight, and
	// filed which flights had a plan lodged: the ops desk's own record.
	atsByFlight map[string]map[ats.Type]int
	filed       map[string]bool
	// releases is what the dispatch desk gave the station for each flight
	// (dispatch.go).
	releases map[dcs.Key]Release

	// The link runs under its own sub-context so chaos can cut it without
	// touching the tenant. bootCtx is what a restored link derives from.
	linkMu     sync.Mutex
	bootCtx    context.Context
	linkCancel context.CancelFunc
	severed    bool

	// unpublish takes the hook of the inventory's gauges out of the
	// metrics registry of the process, and Stop calls it 1 time.
	unpublish func()
	stopOnce  sync.Once
}

// Options configure a tenant.
type Options struct {
	// SwitchAddr is the tenant's listener on the message switch.
	SwitchAddr string
	// LinkToken is the shared secret the tenant's hello carries: the switch
	// takes nobody's word for a name.
	LinkToken string
	// DistributionAddresses are every distribution system's teletype
	// addresses. Availability and schedule traffic goes to all of them --
	// a seat count or a cancellation only one channel hears about is a
	// divergence by construction. Empty falls back to WatchAddress alone.
	DistributionAddresses []string
	// WatchAddress receives this tenant's operational traffic -- availability
	// and movements -- the way a network's ops centre address does.
	WatchAddress string
	// PartnerAddresses are the teletype addresses of this carrier's interline
	// partners. Availability is broadcast to them as well as to the watch:
	// free sale between partners is the whole point of AVS, and a partner who
	// never hears your availability is not a partner.
	PartnerAddresses []string
	// Interline lists other carriers' flights a passenger arriving on f can
	// connect onto, so a share of connections cross carriers and are
	// through-checked by the IATCI dialogue. Nil keeps connections on own
	// metal.
	Interline func(f world.Flight) []world.Flight
	// Border is the switch peer standing for the border control agency, and
	// Brands gives a carrier's ladder of brands (internal/brand). What a
	// passenger's brand includes is then what the passenger does not pay
	// for at the airport. Nil is no brands.
	Brands func(carrier string) brand.Ladder
	// Loyalty has the carrier run its frequent flyer programme at the
	// airport and after a cancellation: the order of those who wait for a
	// seat, the upgrades when check-in closes, and the order in which the
	// passengers of a cancelled flight are moved (loyalty.go).
	Loyalty bool
	// CountryOf the country an airport is in: a flight whose ends are in
	// different countries sends the agency its passenger list at the door.
	Border    string
	CountryOf func(iata string) string
	// Capacity, when positive, overrides every cabin's seats: a harness that
	// wants headroom or a demonstration that wants single digits. Zero
	// means the aircraft's own cabins, from the fleet data and the schedule.
	Capacity int
	// Marketed are the legs this carrier sells under its own code but does
	// not fly: the codeshares. It answers for their seats from the operating
	// leg's cabins and forwards every sale to the operator, the way a
	// marketing carrier does. OperatorAddresses are the operating carriers'
	// teletype addresses, so the forwarded sell can be routed.
	Marketed          []world.Flight
	OperatorAddresses map[string]string
	// BookingDate is the date the world sells, for availability broadcasts.
	BookingDate time.Time
	// DayOfWeek is the world's calendar: the day of the week of a date of
	// the wire. A flight is a flight of a date when its days have that
	// day (calendar.go). It reports false, or is nil, when the calendar
	// does not count: each flight then flies each day.
	DayOfWeek func(day time.Time) (time.Weekday, bool)
	// DayPos is the world's clock, in minutes into the selling day, for
	// the revenue management forecaster to read the booking curve by; nil
	// forecasts as if the day had not begun.
	DayPos func() float64
	// ClockRuns reports whether the world's clock runs. A desk that waits
	// for a message of its own carrier counts its limit in the time in
	// which the clock runs (wire.go). Unset, the clock runs always.
	ClockRuns func() bool
	// PartnerRoom is the view that the carrier has of the counts of the
	// carriers that fly the legs which it sells. Unset, each sale of such
	// a leg is confirmed and the answer of the carrier that flies decides.
	PartnerRoom PartnerRoom
	// Taxi is a flight's taxi times on the day, in minutes: from the gate
	// to the take-off, and from the landing to the gate. Unset, a flight
	// taxies 12 minutes out and 8 in.
	Taxi func(f world.Flight) (out, in int)
	// Learned, when set, is the demand a flight's cabin draws over its
	// booking window, by class, as the carrier's own record of the
	// flight's past departures has it (internal/rm). The forecaster then
	// reads the booking curve on that in place of the tariff's fixed mix.
	// Nil, or a nil answer, keeps the fixed mix: a flight that has not
	// flown long enough to have a record.
	Learned func(carrier, flightNum, board, off, compartment string) []inventory.ClassDemand
	// Strategy, when set, is the carrier's analyst's standing strategy for
	// a flight (rm.Strategy): the lean on the seats held back and the
	// lowest class sold. The overbooking it sets comes through Authorized.
	Strategy func(carrier, flightNum, board string) rm.Strategy
	// CabinStrategy, when set, is Strategy for 1 cabin of a flight
	// (rm.Plan.ForCabin). It stands in place of Strategy.
	CabinStrategy func(carrier, flightNum, board, compartment string) rm.Strategy
	// Rules, when set, is what the rules of the carrier's analyst's own
	// plan set for a flight on the day of departure (rm.Frame): the
	// bookings a class may hold, the lowest class sold, and the price of
	// a seat. Nil, or a nil answer, sets nothing. They stand over the
	// ladder that the optimiser makes and over Strategy.
	Rules func(carrier, flightNum, board string) *rm.Frame
	// Networked reports whether the network programme prices the
	// carrier's legs. Nil is that it does. Where it does not, a request
	// over 2 legs is valued by the legs' own ladders.
	Networked func(carrier string) bool
	// Authorized, when set, is the bookings a flight's cabin may hold, as
	// the carrier's revenue management set it from its record of who
	// comes (internal/rm): the cabin's seats, or more where the carrier
	// overbooks. Nil, or an answer under the seats, sells the seats.
	Authorized func(carrier, flightNum, board, compartment string, seats int) int
	// MostAuthorized, when set, is the most bookings that a time frame
	// of the cabin's booking window was authorised: Authorized's answer,
	// or more where the carrier let an earlier frame hold the bookings
	// that it expected to be cancelled. The live invariant reads it.
	MostAuthorized func(carrier, flightNum, board, compartment string, seats int) int
	// Shown, when set, is told who came for each cabin of a flight when
	// its door closes: the bookings the cabin held, and how many of them
	// did not fly because the passenger stayed away. A passenger denied
	// boarding came, and is not among them.
	Shown func(carrier, flightNum, board, compartment string, booked, away int)
	// Tariff prices the forecaster's classes in money, which is what lets
	// bid-price control hold a connecting passenger's through fare against
	// the seats it displaces; nil leaves network control off.
	Tariff fare.Tariff
	// Miles, when set, is the ticketed mileage between two points, for
	// the pricing of a sale the carrier makes on its own system.
	Miles func(a, b string) int
	// ChannelCost, when set, is what a sale that arrives through a
	// distribution system costs the carrier over a sale on its own
	// system, for each segment, in minor units. ok is false while the
	// carrier treats every channel alike. When it is true the carrier
	// holds the last seats of each class for its own channels: it values
	// a request at the fare less this cost, and tells the distribution
	// systems a class is closed when the class under it is.
	ChannelCost func(carrier string) (cents int64, ok bool)
	// RushDecision, when set, is asked before short-shipped bags are rushed
	// on the next flight: false holds them for tomorrow. Nil rushes.
	RushDecision func(ctx context.Context, f world.Flight, day time.Time, bags int) bool
	// MaxMessages and MaxRecords bound the tenant's store; zero is unbounded.
	MaxMessages int
	MaxRecords  int
	// AVSInterval is how often availability is rebroadcast. Zero uses the
	// default; a planet-sized deployment breathes slower than a demo.
	AVSInterval time.Duration
	// Connect is the least time a passenger needs between two flights at
	// the station where the first lands, in minutes: the station's
	// minimum connecting time. Nil is 45 minutes everywhere.
	Connect func(in, out world.Flight) int
	// DepartureDelay reports how late one of this carrier's departures
	// leaves on a day, in minutes: a late departure waits for a late
	// connection without meaning to.
	DepartureDelay func(f world.Flight, day time.Time) int
	// DelayCodes is the parts of the delay of a departure as the day has
	// them, each with its delay code, for the movement message.
	DelayCodes func(f world.Flight, day time.Time) []DelayCode
	// InboundDelay reports how late one of this carrier's arrivals runs on
	// a day, so a connecting passenger can miss their onward flight for the
	// reason people really do. Nil means every inbound is on time.
	InboundDelay func(f world.Flight, day time.Time) int
	// InboundCancelled reports whether the day has cancelled a flight. A
	// passenger who was to connect off it does not come.
	InboundCancelled func(f world.Flight, day time.Time) bool
	// AccountingCode is the carrier's three-digit numeric code, which leads
	// its bag tags. Empty derives a stable stand-in from the designator.
	AccountingCode string
	// Coupons is when the carrier's departure control changes the coupons
	// of its passengers' tickets: CouponsAtEachStep, CouponsAtTheDoor or
	// CouponsNever (coupons.go). Empty is at each step.
	Coupons string
	// ICAO resolves an airport's IATA code to its ICAO location indicator,
	// for flight plans and the aircraft's reports. Nil files no plans.
	ICAO func(iata string) string
	// Operators are the carriers that fly flights for this carrier under
	// a capacity purchase agreement (world.Flight.Operator), by
	// designator. Such a flight has its operator's callsign on its flight
	// plan and in the air traffic services messages.
	Operators map[string]world.Carrier
	// Store, when set, is the tenant's book of record -- a node view of a
	// shared Postgres, wrapped so the message log stays in memory. Nil
	// keeps everything in a bounded in-memory store.
	Store store.Store
	Log   *slog.Logger
	Bus   *gateway.Bus
}

// Start brings one carrier up and dials its link.
func Start(ctx context.Context, c world.Carrier, flights []world.Flight, opts Options) (*Tenant, error) {
	if opts.SwitchAddr == "" {
		return nil, fmt.Errorf("host: carrier %s has no switch address", c.Designator)
	}
	log := opts.Log
	if log == nil {
		log = slog.Default()
	}
	bus := opts.Bus
	if bus == nil {
		bus = gateway.NewBus(64)
	}

	var st store.Store = opts.Store
	if st == nil {
		mem := store.NewMem()
		mem.MaxMessages, mem.MaxRecords = opts.MaxMessages, opts.MaxRecords
		st = mem
	}
	gw := gateway.New(gateway.Identity{
		Designator: c.Designator,
		TTYAddress: c.TTYAddress,
		Name:       c.Name,
	}, st, bus, log.With("carrier", c.Designator), []byte("wholesky-"+c.Designator))

	base := capacityFor(c.Designator, append(append([]world.Flight{}, flights...), opts.Marketed...), opts.Capacity)
	// An aircraft substitution changes a leg's cabins for the day; the
	// override is consulted before the schedule's type.
	overrides := &equipmentOverrides{by: map[string]string{}}
	// A divider that a seat moved changes the 2 cabins of a leg for the
	// day. An aircraft that was substituted has the cabins of its type.
	divided := &dividedCabins{by: map[string]map[string]int{}, rows: map[string]int{}}
	fleet := groundFleet(c.Designator, flights)
	capacity := func(cr, flightNum, wireDate, board string) (map[string]int, bool) {
		if typ := overrides.get(cr, flightNum, board); typ != "" {
			if t, ok := fleet.Type(typ); ok {
				comps := map[string]int{}
				for _, sec := range t.Cabin.Sections {
					perRow := len(strings.ReplaceAll(sec.Letters, " ", ""))
					comps[sec.Compartment] += perRow * (sec.ToRow - sec.FromRow + 1)
				}
				return comps, true
			}
		}
		if cr == c.Designator {
			if comps, _, ok := divided.get(cr, flightNum, board); ok {
				return comps, true
			}
		}
		return base(cr, flightNum, wireDate, board)
	}
	// A flight has cabins on the dates that the schedule has it
	// (calendar.go).
	capacity = onItsDays(capacity, c.Designator, append(append([]world.Flight{}, flights...), opts.Marketed...), opts.DayOfWeek, opts.BookingDate)
	inv := inventory.New(c.Designator, capacity)
	inv.Classes = cabins.Classes
	// The registry of the process holds the inventory for as long as its
	// gauges are published, and the inventory holds the tenant through
	// Capacity. Stop takes the gauges' hook out.
	unpublish := inv.Publish(metrics.Default)
	// Revenue management, leg-based: a controller sets each cabin's nested
	// authorisations by EMSR-b from the forecaster's view of demand, so
	// the last seats go at the higher fares and the deep discounts close
	// as the flight fills. The forecaster reads the booking curve: what
	// the cabin has sold by class plus the share of its baseline demand
	// still to come before departure, so the ladder moves through the day
	// -- a flight selling behind its curve reopens its discounts, one
	// ahead of it protects harder. The controller re-optimises on every
	// question.
	type legInfo struct {
		dep int
		to  string
	}
	legs := map[string]legInfo{}
	for _, f := range append(append([]world.Flight{}, flights...), opts.Marketed...) {
		legs[f.Carrier+strings.TrimLeft(f.Number, "0")+"/"+f.From] = legInfo{dep: f.DepMin, to: f.To}
	}
	rm := &inventory.Controller{Capacity: capacity, Forecast: func(carrier, flightNum, wireDate, board, compartment string, seats int) []inventory.ClassDemand {
		remaining := 1.0
		var full int64
		if leg, ok := legs[carrier+strings.TrimLeft(flightNum, "0")+"/"+board]; ok {
			if opts.DayPos != nil && leg.dep > 0 {
				// The share of the carrier's day before the flight that is
				// still to come: its day begins at its own minute.
				if from := float64(leg.dep - c.DayStart); from > 0 {
					remaining = (float64(leg.dep) - opts.DayPos()) / from
				}
			}
			full = tariff.FullFare(opts.Tariff, carrier, board, leg.to)
			if opts.Learned != nil {
				if base := opts.Learned(carrier, flightNum, board, leg.to, compartment); base != nil {
					return tariff.PickupFrom(base, inv.SoldByClass(carrier, flightNum, wireDate, board, compartment), remaining,
						func(class string) float64 { return tariff.Share(class) * float64(full) })
				}
			}
		}
		return tariff.PickupPriced(compartment, seats, inv.SoldByClass(carrier, flightNum, wireDate, board, compartment), remaining, full)
	}}
	inv.Levels = rm.Levels
	// A cabin the carrier overbooks sells to its authorised capacity, and
	// its ladder is nested under that. The limit the ladder nests under is
	// the inventory's own, so that an analyst's hold on a cabin's capacity
	// nests the ladder too.
	// The limit is the carrier's own: its seats, more where it overbooks,
	// and fewer only where an analyst's plan holds seats back.
	if opts.Authorized != nil {
		inv.Authorized = func(carrier, flightNum, wireDate, board, compartment string, seats int) int {
			if n := opts.Authorized(carrier, flightNum, board, compartment, seats); n > 0 {
				return n
			}
			return seats
		}
	}
	rm.Authorized = inv.CabinLimit
	// The analyst's standing strategy leans on each ladder the optimiser
	// makes, for the day's own selling as for the booking window.
	if opts.Strategy != nil || opts.CabinStrategy != nil || opts.Rules != nil {
		rm.Adjust = func(carrier, flightNum, wireDate, board, compartment string, lv []inventory.Level) []inventory.Level {
			switch {
			case opts.CabinStrategy != nil:
				lv = opts.CabinStrategy(carrier, flightNum, board, compartment).Levels(lv)
			case opts.Strategy != nil:
				lv = opts.Strategy(carrier, flightNum, board).Levels(lv)
			}
			if opts.Rules == nil || compartment != "Y" {
				return lv
			}
			set := opts.Rules(carrier, flightNum, board)
			if set == nil {
				return lv
			}
			// A class under the analyst's price of a seat is not sold: its
			// fare is the leg's own, as the desk shows it. The fares are
			// read only where a rule sets a price.
			var fares map[string]int64
			return set.Levels(lv, func(class string) int64 {
				if fares == nil {
					fares = ClassFares(opts.Tariff, carrier, board, legs[carrier+strings.TrimLeft(flightNum, "0")+"/"+board].to)
				}
				return fares[class]
			})
		}
	}
	// Network control: with the forecast in money, a connecting itinerary
	// must pay for the seats it displaces on every leg.
	if opts.Tariff != nil {
		inv.Network = rm
	}
	// The carrier sells on its own system too: its website and its call
	// centre book here, at the fare its own filing gives or the one the
	// traveller was quoted.
	gw.Tariff, gw.AcceptQuotes, gw.Miles = opts.Tariff, true, opts.Miles
	// What a request is worth by the channel it came through. A sale on
	// the carrier's own system is worth its fare. One that came over the
	// network is worth the fare less what the distribution system and the
	// agency cost, and a single leg is then nested by that: it sells only
	// while the class under it is still open.
	if opts.Tariff != nil && opts.ChannelCost != nil {
		rm.Value = func(p *pnr.PNR, asked []*pnr.Segment, peer *gateway.Peer) (float64, bool) {
			extra, on := opts.ChannelCost(c.Designator)
			if !on {
				return 0, false
			}
			var worth float64
			for _, sg := range asked {
				leg, ok := legs[sg.Carrier+strings.TrimLeft(sg.FlightNum, "0")+"/"+sg.Board]
				if !ok {
					return 0, false
				}
				full, share := tariff.FullFare(opts.Tariff, sg.Carrier, sg.Board, leg.to), tariff.Share(sg.Class)
				if full == 0 || share == 0 {
					return 0, false
				}
				v := share * float64(full)
				if peer != nil {
					v -= float64(extra)
				}
				worth += v * float64(max(sg.Seats, 1))
			}
			// A hair over, so that dividing by the seats again does not
			// leave an own sale a rounding error under its own fare.
			return worth * (1 + 1e-9), true
		}
	}

	// The switch identifies this tenant by the listener it dialled, the way
	// a real circuit identifies its subscriber. Which client dials depends on
	// the carrier's circuit: most use the plain framed link, and a share of
	// the teletype world uses MATIP, the airline transport.
	var client link
	onMessage := func(ctx context.Context, raw []byte) error {
		_, err := gw.Ingest(ctx, "net", raw)
		return err
	}
	// linkUp is set when the tenant's own side of the link is up. The
	// switch has the link when it has the tenant's hello, which is a
	// moment before: see Tenant.LinkUp.
	linkUp := &atomic.Bool{}
	if c.Transport == "matip" {
		client = &matip.Client{
			Addr: opts.SwitchAddr,
			Log:  log.With("carrier", c.Designator),
			OnUp: func() { linkUp.Store(true) },
			OnMessage: func(ctx context.Context, raw []byte) error {
				return onMessage(ctx, raw)
			},
		}
	} else {
		client = &transport.Client{
			Addr:   opts.SwitchAddr,
			Framer: transport.DefaultFramer(),
			Hello:  transport.Hello{Peer: c.Designator, Role: "carrier", Format: c.Format, Token: opts.LinkToken},
			Log:    log.With("carrier", c.Designator),
			OnUp:   func() { linkUp.Store(true) },
			OnMessage: func(ctx context.Context, peer string, raw []byte) error {
				return onMessage(ctx, raw)
			},
		}
	}
	gw.Sender = client

	// From the tenant's side the peer is the network. Whoever a message is
	// really from is read off its origin line; the network is just the wire.
	// The peer's format is this carrier's own dialect, because it is what
	// replies built for traffic arriving over the network are encoded in.
	format := store.FormatTypeB
	if c.Format == "edifact" {
		format = store.FormatEDIFACT
	}
	// The link to the switch is a relay: each carrier is behind it.
	gw.AddPeer(&gateway.Peer{
		Name: "net", Format: format, TTYAddress: opts.WatchAddress, SpeaksFor: RelayLink(),
	})
	t := &Tenant{
		Carrier: c, Gateway: gw, Store: st, Inventory: inv, controller: rm,
		flights: flights, marketed: marketedBy(opts.Marketed), client: client, linkUp: linkUp, watch: opts.WatchAddress,
		distribution: opts.DistributionAddresses,
		partners:     opts.PartnerAddresses, log: log, bootCtx: ctx,
		pnlSent:          map[string]map[string]nameItem{},
		arrivals:         map[dcs.Kind]int{},
		atsSeen:          map[ats.Type]int{},
		atfmSeen:         map[atfm.Title]int{},
		slots:            map[string]string{},
		atsByFlight:      map[string]map[ats.Type]int{},
		filed:            map[string]bool{},
		inboundDelay:     opts.InboundDelay,
		inboundCancelled: opts.InboundCancelled,
		dayOfWeek:        opts.DayOfWeek,
		connect:          opts.Connect,
		departureDelay:   opts.DepartureDelay,
		delayCodes:       opts.DelayCodes,
		missed:           map[string]Missed{},
		icao:             opts.ICAO,
	}
	t.setOperators(opts.Operators)
	// The operating carriers of the legs this carrier markets are peers in
	// their own right: a forwarded sell is addressed to them by name and
	// carried down the one circuit like everything else.
	for code, addr := range opts.OperatorAddresses {
		gw.AddPeer(&gateway.Peer{Name: code, Carrier: code, Format: store.FormatTypeB, TTYAddress: addr})
	}
	gw.Responder = &codeshareResponder{inv: inv, t: t}
	// Another carrier's departure control may through-check its connecting
	// passengers onto our flights; ours asks theirs the same way, and hears
	// the answer here.
	gw.ThroughCheckIn = throughStation{t}
	gw.ThroughCheckInResponses = t.onThroughCheckIn
	t.interline = opts.Interline
	t.pendingThrough = map[string]throughPending{}
	t.border, t.countryOf = opts.Border, opts.CountryOf
	t.brands, t.legBrand = opts.Brands, map[string]map[string]string{}
	t.loyal = opts.Loyalty
	t.overrides = overrides
	t.divided = divided
	t.substituted = map[dcs.Key]string{}
	t.apisSent = map[dcs.Key]int{}
	t.pnrgovSent = map[dcs.Key]int{}
	t.retimed = map[dcs.Key]string{}
	t.rushed = map[dcs.Key]string{}
	t.rushIn = map[string]map[string]bool{}
	t.shortAt = map[dcs.Key][]shortBag{}
	t.rushTags = map[dcs.Key][]shortBag{}
	t.openAHL = map[string]*baggage.TracingFile{}
	t.traced = map[dcs.Key]string{}
	t.dayPos, t.tariff, t.capacity, t.bookingDate = opts.DayPos, opts.Tariff, capacity, opts.BookingDate
	t.clockRuns = opts.ClockRuns
	t.SetPartnerRoom(opts.PartnerRoom)
	t.begins = c.DayStart
	t.couponMode = opts.Coupons
	t.taxi = opts.Taxi
	t.learned, t.shown = opts.Learned, opts.Shown
	t.mostAuthorized = opts.MostAuthorized
	t.channelCost, t.avsSent, t.touched = opts.ChannelCost, map[avail.Key]avail.Status{}, map[string]bool{}
	t.touchSignal = make(chan struct{}, 1)
	t.rushDecision = opts.RushDecision
	if opts.ICAO != nil {
		gw.Identity.AFTNAddress = t.AFTNAddress(c.Hub)
	}
	t.startGround(opts.AccountingCode)
	linkCtx, linkCancel := context.WithCancel(ctx)
	t.linkCancel = linkCancel
	go t.runLink(linkCtx)
	// The network programme prices the legs over the ladders' heuristic
	// once the world has a clock and a tariff to read; see network.go.
	if opts.Tariff != nil && opts.DayPos != nil {
		t.net = &networkRM{}
		// The price of a seat on a leg is the analyst's where a rule sets
		// one, and else the programme's, unless the analyst has the legs
		// sold by their own ladders.
		t.seatPrice = func(carrier, flightNum, wireDate, board, compartment string) (float64, bool) {
			if opts.Rules != nil && compartment == "Y" {
				if set := opts.Rules(carrier, flightNum, board); set != nil && set.Bid != nil {
					return float64(*set.Bid), true
				}
			}
			if opts.Networked != nil && !opts.Networked(carrier) {
				return 0, false
			}
			return t.BidPrice(carrier, flightNum, wireDate, board, compartment)
		}
		rm.BidPrice = t.seatPrice
		go t.runNetwork(linkCtx, 30*time.Second)
	}
	interval := opts.AVSInterval
	if interval <= 0 {
		interval = availabilityInterval
	}
	go t.broadcastAvailability(ctx, opts.BookingDate, interval, log)
	t.unpublish = unpublish
	// A tenant whose context ends is stopped, also when nobody calls Stop.
	context.AfterFunc(ctx, t.Stop)
	return t, nil
}

// Stop lets go of what the tenant gave the process when it started: the
// hook of its inventory's gauges in the metrics registry. The registry is
// a variable of the process. It held the inventory of each tenant that was
// ever started, and through the inventory the tenant and its world: a
// process that booted and stopped 10 worlds held 10 worlds. The last
// values of the gauges stay on the page. Stop can be called 2 times.
func (t *Tenant) Stop() {
	t.stopOnce.Do(func() {
		if t.unpublish != nil {
			t.unpublish()
		}
	})
}

// runLink keeps the switch link up until its sub-context is cancelled.
func (t *Tenant) runLink(ctx context.Context) {
	if err := t.client.Run(ctx); err != nil && ctx.Err() == nil {
		t.log.Error("carrier link ended", "carrier", t.Carrier.Designator, "err", err)
	}
}

// Sever cuts the tenant's link to the switch and keeps it down until Restore.
// The TCP connection really closes: the tenant's sends start failing, the
// switch loses the session and marks its own sends undeliverable, and every
// dashboard sees exactly what a cut circuit looks like -- because that is
// what this is.
func (t *Tenant) Sever() {
	t.linkMu.Lock()
	defer t.linkMu.Unlock()
	if t.severed {
		return
	}
	t.severed = true
	t.linkCancel()
}

// Restore dials the switch again after a Sever. The reconnect goes through
// the same client and the same backoff as a real circuit repair.
func (t *Tenant) Restore() {
	t.linkMu.Lock()
	defer t.linkMu.Unlock()
	if !t.severed {
		return
	}
	t.severed = false
	linkCtx, cancel := context.WithCancel(t.bootCtx)
	t.linkCancel = cancel
	go t.runLink(linkCtx)
}

// Severed reports whether the link is deliberately down.
func (t *Tenant) Severed() bool {
	t.linkMu.Lock()
	defer t.linkMu.Unlock()
	return t.severed
}

// avsPhase spreads the broadcast herd: a stable per-carrier offset within
// the interval, so the cycle's load lands flat instead of in one second.
func avsPhase(designator string, interval time.Duration) time.Duration {
	h := 0
	for _, r := range designator {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	return time.Duration(h) * interval / time.Duration(1<<16) % interval
}

// availabilityInterval is how often a tenant re-broadcasts.
//
// The four classes of every flight go out on this timer, which keeps the
// distribution systems' belief fresh and exercises the cache's rule that
// an old assertion never moves state backwards. A change to any class of
// the day's flights does not wait for it: see the broadcast of changes.
const availabilityInterval = 30 * time.Second

func (t *Tenant) broadcastAvailability(ctx context.Context, date time.Time, interval time.Duration, log *slog.Logger) {
	// A Type B message holds sixty lines and four kilobytes, and a carrier
	// with a thousand flights holds neither. Availability goes out in chunks
	// of flight-dates, each chunk one legal message -- which is also how the
	// real network carries it: nobody broadcasts an airline in one telex.
	const flightDatesPerMessage = 24

	// The round goes on from the part at which the round before it
	// stopped, and waits while a link of the world is filling
	// (avsround.go).
	var round avsRound
	send := func(until time.Time) {
		groups := t.flightDates(date)
		if len(groups) == 0 {
			return
		}
		parts := (len(groups) + flightDatesPerMessage - 1) / flightDatesPerMessage
		sent, failed := 0, 0
		wait := func() bool {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(roundLook):
			}
			return time.Now().Before(until)
		}
		done := round.run(parts, linksFilling, wait, func(part int) {
			if ctx.Err() != nil {
				return
			}
			i := part * flightDatesPerMessage
			end := min(i+flightDatesPerMessage, len(groups))
			entries := t.availabilityOf(groups[i:end], date, time.Now().UTC())
			if len(entries) == 0 {
				return
			}
			if err := t.sendTypeBTo(ctx, append(t.distributionList(), t.partners...), avs.Build(entries), "AVS"); err != nil {
				failed++
			} else {
				sent++
			}
		})
		if failed > 0 {
			// Loud, not debug: an undelivered broadcast is a carrier the
			// network has stopped hearing from, and it hid at debug level
			// once already.
			log.Warn("availability broadcast partly undelivered",
				"carrier", t.Carrier.Designator, "sent", sent, "failed", failed)
		}
		if done < parts {
			log.Debug("the round of availability waited for the links",
				"carrier", t.Carrier.Designator, "parts", done, "of", parts)
		}
	}
	// The rest of the ladder, for the day the world flies: a class whose
	// status has changed since the distribution systems were last told.
	// The four classes above go out on the timer and keep the systems'
	// belief fresh. These go out when they move, which is what a
	// carrier's availability messages are for: a sale, a cancellation or
	// a class closed by hand wakes this at once, and it does not wait
	// behind the timer's broadcast.
	news := func() {
		var changed []avail.Entry
		for _, e := range t.ladderOfTheDay(date) {
			if was, told := t.avsSent[e.Key]; (told && was == e.Status) || (!told && e.Status == avail.Open) {
				continue
			}
			t.avsSent[e.Key] = e.Status
			changed = append(changed, e)
		}
		failed := 0
		var why error
		for _, msg := range avsMessages(changed) {
			if err := t.sendTypeBTo(ctx, append(t.distributionList(), t.partners...), avs.Build(msg), "AVS"); err != nil {
				failed++
				why = err
				// Not heard: say it again next time.
				for _, e := range msg {
					delete(t.avsSent, e.Key)
				}
			}
			if ctx.Err() != nil {
				return
			}
		}
		if failed > 0 {
			log.Warn("availability changes partly undelivered", "carrier", t.Carrier.Designator, "failed", failed, "err", why)
		}
	}
	go func() {
		// The timer here is the round of the flights nothing has happened
		// to, whose classes move as the day does.
		round := time.NewTicker(interval)
		defer round.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.touchSignal:
				// A moment for the rest of the same booking to land.
				select {
				case <-ctx.Done():
					return
				case <-time.After(100 * time.Millisecond):
				}
			case <-round.C:
			}
			news()
		}
	}()
	// Each carrier broadcasts on its own phase of the interval. Started in
	// lockstep, five hundred carriers all broadcast in the same second and
	// the switch takes a thundering herd every cycle -- and again, worst of
	// all, in the first minute of a cold boot.
	select {
	case <-ctx.Done():
		return
	case <-time.After(2*time.Second + avsPhase(t.Carrier.Designator, interval)):
		send(time.Now().Add(interval))
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			send(time.Now().Add(interval))
		}
	}
}

// flightDate is the 4 classes of a flight on a date, for the broadcast.
// off says that the schedule does not have the flight on that date.
type flightDate struct {
	keys []avail.Key
	off  bool
}

// flightDates is each flight of the carrier, and each leg that it
// markets, on the date before a date, on the date and on the date after
// it.
func (t *Tenant) flightDates(date time.Time) []flightDate {
	var groups []flightDate
	for d := -1; d <= 1; d++ {
		day := date.AddDate(0, 0, d)
		wd, counts := t.weekdayOf(day)
		for _, f := range t.timetable() {
			g := flightDate{off: counts && !f.Flies(wd)}
			for _, cls := range []string{"F", "J", "Y", "M"} {
				g.keys = append(g.keys, avail.NewKey(f.Carrier, f.Number, day, f.From, f.To, cls))
			}
			groups = append(groups, g)
		}
		// The legs this carrier markets are its to advertise too, under
		// its own code and number.
		for _, f := range t.marketedLegs() {
			g := flightDate{off: counts && !f.Flies(wd)}
			for _, cls := range []string{"F", "J", "Y", "M"} {
				g.keys = append(g.keys, avail.NewKey(f.Marketing, f.MarketingNumber, day, f.From, f.To, cls))
			}
			groups = append(groups, g)
		}
	}
	return groups
}

// availabilityOf is what the broadcast says of some flight-dates. A
// flight that the schedule does not have on a date is told as closed.
// The world flies the same date of the wire each day, and a system that
// heard "open" on a day that the flight flew would keep it.
func (t *Tenant) availabilityOf(groups []flightDate, date time.Time, now time.Time) []avail.Entry {
	var keys, off []avail.Key
	for _, g := range groups {
		if g.off {
			off = append(off, g.keys...)
		} else {
			keys = append(keys, g.keys...)
		}
	}
	entries := t.Inventory.Availability(keys, now)
	t.asThePartnerShows(entries)
	t.forDistribution(entries, date)
	return append(entries, notFlown(off, now)...)
}

// every broadcast names these four classes of each flight.
var broadcastClasses = map[string]bool{"F": true, "J": true, "Y": true, "M": true}

// TouchAll says every flight's classes may have changed: the carrier
// has changed how it sells through the distribution systems. The next
// availability broadcast looks at every ladder again.
func (t *Tenant) TouchAll() {
	t.touchedMu.Lock()
	t.touchedAll = true
	t.touchedMu.Unlock()
	t.wake()
}

// ladderOfTheDay is the availability of every class the four-class
// broadcast leaves out, on the day's flights that have not left, as the
// distribution systems are to see it. A ladder is revenue management's
// arithmetic for a cabin, and a carrier has thousands of cabins, so each
// broadcast looks at the flights something has happened to since the
// last one and at a twentieth of the rest: a class that closes because a
// seat sold is told at the next broadcast, and one that moves because
// the day has moved on is told within twenty.
func (t *Tenant) ladderOfTheDay(date time.Time) []avail.Entry {
	pos := -1.0
	if t.dayPos != nil {
		pos = t.dayPos()
	}
	wd, counts := t.weekdayOf(date)
	t.touchedMu.Lock()
	touched, all := t.touched, t.touchedAll
	t.touched, t.touchedAll = map[string]bool{}, false
	turn := t.avsTurn
	t.avsTurn++
	// The day of the week of the date moves at each midnight of the
	// world. On the first look after it, each flight that the new day
	// does not have is told as closed, and each that the day before did
	// not have is looked at again.
	was, known := t.avsDay, t.avsDayKnown
	turned := counts && (!known || was != wd)
	if counts {
		t.avsDay, t.avsDayKnown = wd, true
	}
	t.touchedMu.Unlock()
	now := time.Now().UTC()
	var out []avail.Entry
	n := 0
	view := func(carrier, number string, f world.Flight) {
		n++
		due := all || touched[strings.TrimLeft(number, "0")+"/"+f.From] || n%20 == turn%20
		var keys []avail.Key
		ladder := func() {
			for _, cls := range tariff.Ladder() {
				keys = append(keys, avail.NewKey(carrier, number, date, f.From, f.To, cls))
			}
		}
		if counts && !f.Flies(wd) {
			// Not a flight of the date: each class is closed, and no
			// ladder is worked out.
			if due || turned {
				ladder()
				for _, e := range notFlown(keys, now) {
					if !broadcastClasses[e.Key.Class] {
						out = append(out, e)
					}
				}
			}
			return
		}
		if pos >= 0 && float64(f.DepMin) < pos {
			return // gone: nothing left to sell
		}
		if !due && !(turned && known && !f.Flies(was)) {
			return
		}
		ladder()
		es := t.Inventory.Availability(keys, now)
		t.asThePartnerShows(es)
		t.forDistribution(es, date)
		for _, e := range es {
			if !broadcastClasses[e.Key.Class] {
				out = append(out, e)
			}
		}
	}
	for _, f := range t.timetable() {
		view(f.Carrier, f.Number, f)
	}
	for _, f := range t.marketedLegs() {
		view(f.Marketing, f.MarketingNumber, f)
	}
	return out
}

// The limits of a message of changed availability. A Type B message
// holds 60 lines of 63 characters. The message has 2 lines for a flight
// on a date: its name, and its classes, each with its seats, as C/O220.
// 9 such classes are 62 characters, and the ladder has 10 classes that
// the broadcast of the 4 leaves out.
//
// The changes went out 96 classes to a message. When 96 flights had a
// change each, as at a midnight, the message had 192 lines. When the
// whole ladder of a flight moved at once, as when a flight that was off
// flies again, its line had 69 characters. Each such message was refused
// when it was made, and was tried again at each turn: the distribution
// systems never heard the changes.
const (
	// avsFlights is the most flights on a date that 1 message has.
	avsFlights = 24
	// avsClasses is the most classes of 1 flight on a date that 1
	// message has.
	avsClasses = 8
)

// avsMessages divides the changed classes into messages that the network
// takes: each has avsFlights flights at the most, and avsClasses classes
// of each. The classes of a flight keep their order.
func avsMessages(entries []avail.Entry) [][]avail.Entry {
	type flight struct{ carrier, number, date, board, off string }
	type place struct{ msg, classes int }
	at := map[flight]*place{}
	var msgs [][]avail.Entry
	var flights []int // the flights in each message
	for _, e := range entries {
		k := flight{e.Key.Carrier, e.Key.FlightNum, e.Key.Date, e.Key.Board, e.Key.Off}
		pl := at[k]
		if pl == nil || pl.classes == avsClasses {
			// The flight begins a line: in the first message with room,
			// after the message that has its line before this one.
			i := 0
			if pl != nil {
				i = pl.msg + 1
			}
			for i < len(msgs) && flights[i] >= avsFlights {
				i++
			}
			if i == len(msgs) {
				msgs, flights = append(msgs, nil), append(flights, 0)
			}
			flights[i]++
			pl = &place{msg: i}
			at[k] = pl
		}
		msgs[pl.msg] = append(msgs[pl.msg], e)
		pl.classes++
	}
	return msgs
}

// notFlown is the availability of the classes of flights on dates that
// the schedule does not have them: each is closed.
func notFlown(keys []avail.Key, asOf time.Time) []avail.Entry {
	out := make([]avail.Entry, 0, len(keys))
	for _, k := range keys {
		out = append(out, avail.Entry{Key: k, Source: avail.SourceAVS, AsOf: asOf, Status: avail.Closed})
	}
	return out
}

// forDistribution turns the carrier's own view of its classes into the
// one the distribution systems are told. They are the same while the
// carrier treats every channel alike. A carrier that holds its last
// seats for its own channels sells a class through a distribution
// system only while the class under it is open, so that is the status
// it sends: each class of the day's flights takes the status of the
// next class down in its cabin. The entries are changed in place; a
// class whose lower neighbour is not among them is asked for.
func (t *Tenant) forDistribution(entries []avail.Entry, date time.Time) {
	if t.channelCost == nil {
		return
	}
	if _, on := t.channelCost(t.Carrier.Designator); !on {
		return
	}
	day := date.Format("2006-01-02")
	ladder := tariff.Ladder()
	below := map[string]string{} // class -> the next class down in its cabin
	for i := 0; i+1 < len(ladder); i++ {
		if cabinOf(ladder[i]) == cabinOf(ladder[i+1]) {
			below[ladder[i]] = ladder[i+1]
		}
	}
	have := map[avail.Key]avail.Status{}
	for _, e := range entries {
		have[e.Key] = e.Status
	}
	now := time.Now().UTC()
	for i := range entries {
		k := entries[i].Key
		lower, ok := below[k.Class]
		if !ok || k.Date != day {
			continue
		}
		lk := k
		lk.Class = lower
		st, known := have[lk]
		if !known {
			if es := t.Inventory.Availability([]avail.Key{lk}, now); len(es) == 1 {
				st, known = es[0].Status, true
			}
		}
		if known && st != avail.Open && entries[i].Status == avail.Open {
			entries[i].Status = st
		}
	}
}

// cabinOf is the cabin a booking class sells: first, business, premium
// economy or the main cabin.
func cabinOf(class string) string { return cabins.Of(class) }

// taxiOf is a flight's taxi times on the day, out and in, in minutes.
func (t *Tenant) taxiOf(f world.Flight) (out, in int) {
	if t.taxi == nil {
		return 12, 8
	}
	return t.taxi(f)
}

// estimate is the time at which a flight that leaves delayMin minutes
// late lands, for its movement message: the scheduled arrival and the
// minutes that the day has the flight land late, or before its time
// (Options.InboundDelay). A leg of a schedule with an allowance flies
// less than its block on most days, and the day knows it when the leg
// leaves. A tenant with no such figure estimates the scheduled arrival
// and the delay of the departure. Until 1 January 2027 each estimate was
// that: it was later than the landing for 3 legs in 4, by 7 minutes at
// the middle.
func (t *Tenant) estimate(f world.Flight, day time.Time, delayMin int) time.Time {
	late := delayMin
	if t.inboundDelay != nil {
		late = t.inboundDelay(f, day)
	}
	return day.Add(time.Duration(f.ArrMin+late) * time.Minute)
}

// Depart emits the movement message for a flight leaving now.
func (t *Tenant) Depart(ctx context.Context, f world.Flight, day time.Time, reg string, delayMin int) error {
	dep := day.Add(time.Duration(f.DepMin+delayMin) * time.Minute)
	out, _ := t.taxiOf(f)
	off := dep.Add(time.Duration(out) * time.Minute)
	eta := t.estimate(f, day, delayMin)
	m := &mvt.Message{
		Kind:         mvt.KindMVT,
		Flight:       f.Carrier + strings.TrimLeft(f.Number, "0"),
		Day:          fmt.Sprintf("%02d", day.Day()),
		Registration: reg,
		Station:      f.From,
		AD:           &mvt.TimePair{First: dep.Format("1504"), Second: off.Format("1504")},
		EA:           &mvt.ETA{Time: eta.Format("1504"), Airport: f.To},
		Pax:          []int{t.boardedFor(f, day)},
	}
	m.Delays, m.ExtraDelays = t.MovementDelays(f, day, delayMin)

	text, err := m.Build()
	if err != nil {
		return err
	}
	return t.sendTypeB(ctx, text, "MVT")
}

// Arrive emits the movement message for a flight landing now.
func (t *Tenant) Arrive(ctx context.Context, f world.Flight, day time.Time, reg string, delayMin int) error {
	on := day.Add(time.Duration(f.ArrMin+delayMin) * time.Minute)
	_, in := t.taxiOf(f)
	m := &mvt.Message{
		Kind:         mvt.KindMVT,
		Flight:       f.Carrier + strings.TrimLeft(f.Number, "0"),
		Day:          fmt.Sprintf("%02d", day.Day()),
		Registration: reg,
		Station:      f.To,
		AA:           &mvt.TimePair{First: on.Add(-time.Duration(in) * time.Minute).Format("1504"), Second: on.Format("1504")},
		FLD:          fmt.Sprintf("%02d", day.Day()),
	}
	text, err := m.Build()
	if err != nil {
		return err
	}
	// The arrival station's bag office: the bags that did not come, and
	// the ones that came without their passengers.
	if err := t.bagOffice(ctx, f, day); err != nil {
		t.log.Debug("bag office", "flight", f.Carrier+f.Number, "err", err)
	}
	// The flight has landed; departure control's record of it has done its
	// work and the ledger holds every message it produced.
	t.Forget(ctx, f, day)
	return t.sendTypeB(ctx, text, "MVT")
}

// SendOps transmits an operational message this tenant authored -- a
// diversion, a delay revision -- built by the caller.
func (t *Tenant) SendOps(ctx context.Context, m *mvt.Message) error {
	text, err := m.Build()
	if err != nil {
		return err
	}
	return t.sendTypeB(ctx, text, string(m.Kind))
}

// SendSchedule transmits a schedule message -- an ASM cancellation, a
// retiming -- to the network, the way this carrier's schedule bureau would.
func (t *Tenant) SendSchedule(ctx context.Context, text string) error {
	// A schedule change only some channels hear about strands the others'
	// bookings; it goes to every distribution system.
	return t.sendTypeBTo(ctx, t.distributionList(), text, "ASM")
}

// distributionList is every distribution address, or the watcher alone when
// none were configured.
// AddDistribution adds an address every schedule and operational message
// is copied to from now on: a joined world's watcher, so its globe sees
// this carrier's aircraft.
func (t *Tenant) AddDistribution(addr string) {
	if addr == "" {
		return
	}
	t.distMu.Lock()
	defer t.distMu.Unlock()
	for _, a := range t.distribution {
		if a == addr {
			return
		}
	}
	t.distribution = append(t.distribution, addr)
}

// RemoveDistribution stops copying to an address added with
// AddDistribution: a joined world that no longer wants this carrier's
// movements.
func (t *Tenant) RemoveDistribution(addr string) {
	t.distMu.Lock()
	defer t.distMu.Unlock()
	for i, a := range t.distribution {
		if a == addr {
			t.distribution = append(t.distribution[:i], t.distribution[i+1:]...)
			return
		}
	}
}

func (t *Tenant) distributionList() []string {
	t.distMu.Lock()
	defer t.distMu.Unlock()
	if len(t.distribution) > 0 {
		return append([]string(nil), t.distribution...)
	}
	return []string{t.watch}
}

func (t *Tenant) sendTypeB(ctx context.Context, text, kind string) error {
	return t.sendTypeBTo(ctx, []string{t.watch}, text, kind)
}

// sendTypeBTo transmits one message to several addressees. One message: the
// address block carries them all, and the switch fans it out, which is what
// the address block is for.
func (t *Tenant) sendTypeBTo(ctx context.Context, addrs []string, text, kind string) error {
	return t.sendTypeBFrom(ctx, t.Carrier.TTYAddress, addrs, text, kind)
}

// sendTypeBFrom is sendTypeBTo with the originating desk named: departure
// control writes from its station address, not from reservations', and the
// switch tells the two apart on the origin line.
func (t *Tenant) sendTypeBFrom(ctx context.Context, from string, addrs []string, text, kind string) error {
	dests := make([]typeb.Address, 0, len(addrs))
	for _, a := range addrs {
		d, err := typeb.ParseAddress(a)
		if err != nil {
			return fmt.Errorf("host: address %q: %w", a, err)
		}
		dests = append(dests, d)
	}
	origin, err := typeb.ParseAddress(from)
	if err != nil {
		return fmt.Errorf("host: own address: %w", err)
	}
	now := time.Now().UTC()
	out := &typeb.Message{
		Priority:     "QU",
		Destinations: dests,
		Origin:       origin,
		OriginTime:   typeb.OriginTime{Present: true, Day: now.Day(), Hour: now.Hour(), Minute: now.Minute()},
		Text:         text,
	}
	raw, err := out.Encode(typeb.EncodeOptions{Charset: typeb.CharsetITA2, CRLF: true})
	if err != nil {
		return err
	}
	peer := t.Gateway.Peer("net")
	_, err = t.Gateway.Send(ctx, peer, raw, kind, "", "")
	return err
}

// nameItem is one name item as the list will carry it, with the booking
// class that decides which group heading it sits under.
type nameItem struct {
	name  pnl.Name
	class string
}

// nameItems lists the flight's booked parties from the tenant's own store:
// what this carrier believes it is boarding, which is exactly what a name
// list asserts. Keyed by locator so the ADL can say what changed. Each item
// carries the elements check-in reads forward: the locator, the service
// requests, and the ticket number as a TKNE.
func (t *Tenant) nameItems(ctx context.Context, f world.Flight, day time.Time) (map[string]nameItem, string, error) {
	wireDate := strings.ToUpper(day.Format("02Jan"))
	recs, err := t.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wireDate, 5000)
	if err != nil {
		return nil, wireDate, err
	}
	items := map[string]nameItem{}
	var groups []*pnr.PNR
	// The brand of each booking on the leg, for what its passengers pay
	// for at the airport (ground.go, sellExtras).
	brandOf := map[string]string{}
	bookedOf := map[string]int{}
	// The earlier flights of the day of each party that has one, for who
	// comes to the counter (ground.go, drawn).
	earlier := map[string][]earlierLeg{}
	defer func() {
		t.brandMu.Lock()
		if t.legBrand == nil {
			t.legBrand = map[string]map[string]string{}
		}
		t.legBrand[brandKey(f)] = brandOf
		if t.legBooked == nil {
			t.legBooked = map[string]map[string]int{}
		}
		t.legBooked[brandKey(f)] = bookedOf
		if t.legEarlier == nil {
			t.legEarlier = map[string]map[string][]earlierLeg{}
		}
		t.legEarlier[brandKey(f)] = earlier
		t.brandMu.Unlock()
	}()
	for _, r := range recs {
		if len(r.Passengers) == 0 {
			continue
		}
		// A number flies several legs in a day; the list for this one
		// carries the passengers boarding here, not everyone on the number.
		class, onLeg, leg := "Y", false, 0
		for _, sg := range r.Segments {
			if sg.Carrier != f.Carrier || sg.FlightNum != f.Number {
				continue
			}
			if sg.Board != "" && sg.Board != f.From {
				continue
			}
			// The list is of the passengers who hold a seat. One on the
			// waitlist, or one the carrier could not seat, is not on it.
			if sg.Status != "" && !rescode.ActionCode(sg.Status).Confirmed() {
				continue
			}
			onLeg, leg = true, sg.Ref
			if sg.Class != "" {
				class = sg.Class
			}
			if r.RecordLocator != "" && !r.CreatedAt.IsZero() {
				bookedOf[r.RecordLocator] = max(int(math.Ceil(day.Sub(r.CreatedAt).Hours()/24)), 0)
			}
			if sg.Brand != "" && r.RecordLocator != "" {
				brandOf[r.RecordLocator] = sg.Brand
			}
		}
		if !onLeg {
			continue
		}
		if before := t.earlierLegs(r, leg, wireDate); len(before) > 0 {
			for _, p := range r.Passengers {
				earlier[r.RecordLocator+"/"+p.Surname] = before
			}
		}
		if r.Group != nil {
			// A group's passengers have surnames of their own. Each
			// surname is 1 item, and each item has the group's
			// identification and its name.
			groups = append(groups, r)
			continue
		}
		n := pnl.Name{
			Party:   len(r.Passengers),
			Surname: r.Passengers[0].Surname,
		}
		nameOf := map[int]string{}
		for _, p := range r.Passengers {
			n.Givens = append(n.Givens, p.Given+p.Title)
			nameOf[p.Ref] = p.Surname + "/" + p.Given + p.Title
		}
		if r.RecordLocator != "" {
			n.Elements = append(n.Elements, ".L/"+r.RecordLocator)
		}
		// An element that belongs to one passenger of the party names them
		// at the end -- the child's CHLD, the wheelchair's WCHR -- so the
		// airport attaches it to that name and not to the whole item. One
		// with no passenger reference is the party's.
		for _, ssr := range r.SSRs {
			// The passenger's contact is for the carrier's notices, and the
			// airport's list does not carry it: no address, no number, and
			// no refusal.
			if ssr.Code == "" || ssr.Sensitive || pnr.IsContactSSR(ssr.Code) {
				continue
			}
			// The request with which another carrier advised a ticket is
			// not for the airport: the ticket is on the list below, with
			// its number.
			if ssr.Code == "TKNE" {
				continue
			}
			// A member's number goes in the form of the name list: the
			// programme's airline and the number, and the passenger after
			// a hyphen when the item has more than 1.
			if ff, ok := pnr.ParseFrequentFlyer(ssr.Text); ok && pnr.IsFrequentFlyerSSR(ssr.Code) {
				name := ""
				if who, ok := nameOf[ssr.PaxRef]; ok && len(r.Passengers) > 1 {
					name = who
				}
				n.Elements = append(n.Elements, pnl.FrequentFlyerElement(ssr.Code, ff.Carrier, ff.Number, name))
				continue
			}
			el := fmt.Sprintf(".R/%s HK%d", ssr.Code, max(1, ssr.Count))
			if who, ok := nameOf[ssr.PaxRef]; ok && len(r.Passengers) > 1 {
				el += " " + who
			}
			n.Elements = append(n.Elements, el)
		}
		// Each name flies on its own ticket: the document that has the
		// passenger's coupon for this leg, with the number of that coupon.
		// The list gave each document of the record as coupon 1. A
		// passenger whose ticket was reissued then had 2 numbers on the
		// list, and the airport kept the old one.
		for _, tk := range legTickets(r, leg) {
			el := ".R/TKNE HK1 " + tk.number
			if who, ok := nameOf[tk.pax]; ok && len(r.Passengers) > 1 {
				el += " " + who
			}
			n.Elements = append(n.Elements, el)
		}
		items[r.RecordLocator+"/"+n.Surname] = nameItem{name: n, class: class}
	}
	// The groups of the flight, in the order of their locators: the first
	// is group A on the list, the second B.
	sort.Slice(groups, func(i, j int) bool { return groups[i].RecordLocator < groups[j].RecordLocator })
	for k, r := range groups {
		class, leg := "Y", 0
		for _, sg := range r.Segments {
			if sg.Carrier == f.Carrier && sg.FlightNum == f.Number && (sg.Board == "" || sg.Board == f.From) &&
				(sg.Status == "" || rescode.ActionCode(sg.Status).Confirmed()) {
				leg = sg.Ref
				if sg.Class != "" {
					class = sg.Class
				}
			}
		}
		for surname, n := range groupItems(r, groupLetters(k), legTickets(r, leg)) {
			items[r.RecordLocator+"/"+surname] = nameItem{name: n, class: class}
		}
	}
	return items, wireDate, nil
}

// groupLetters is the party or group identification of the nth group of
// a name list, from 0: A to Z, and then AA to ZZ.
func groupLetters(n int) string {
	if n < 26 {
		return string(rune('A' + n))
	}
	n -= 26
	return string(rune('A'+(n/26)%26)) + string(rune('A'+n%26))
}

// groupItems is the name items of a group record, by surname. The
// passengers of 1 surname are 1 item. Each item has the group's
// identification, which is the letters and the seats of the whole group,
// the record locator, and the group's name with a slash for each space.
// A service request or a ticket of 1 passenger is on that passenger's
// item. The first item has the requests of the whole group.
func groupItems(r *pnr.PNR, letters string, tickets []legTicket) map[string]pnl.Name {
	out := map[string]pnl.Name{}
	var order []string
	in := map[int]string{}
	nameOf := map[int]string{}
	for _, p := range r.Passengers {
		n, ok := out[p.Surname]
		if !ok {
			order = append(order, p.Surname)
			n = pnl.Name{Surname: p.Surname, Group: letters, GroupSeats: r.Group.Size}
			if r.RecordLocator != "" {
				n.Elements = append(n.Elements, ".L/"+r.RecordLocator)
			}
			if r.Group.Name != "" {
				n.Elements = append(n.Elements, ".C/"+strings.ReplaceAll(r.Group.Name, " ", "/"))
			}
		}
		n.Givens = append(n.Givens, p.Given+p.Title)
		n.Party = len(n.Givens)
		out[p.Surname] = n
		in[p.Ref], nameOf[p.Ref] = p.Surname, p.Surname+"/"+p.Given+p.Title
	}
	if len(order) == 0 {
		return out
	}
	add := func(surname, el string, pax int) {
		n := out[surname]
		if who, ok := nameOf[pax]; ok && n.Party > 1 {
			el += " " + who
		}
		n.Elements = append(n.Elements, el)
		out[surname] = n
	}
	for _, ssr := range r.SSRs {
		if ssr.Code == "" || ssr.Sensitive || pnr.IsContactSSR(ssr.Code) || ssr.Code == "TKNE" {
			continue
		}
		surname, ok := in[ssr.PaxRef]
		if !ok {
			surname = order[0]
		}
		add(surname, fmt.Sprintf(".R/%s HK%d", ssr.Code, max(1, ssr.Count)), ssr.PaxRef)
	}
	for _, tk := range tickets {
		if surname, ok := in[tk.pax]; ok {
			add(surname, ".R/TKNE HK1 "+tk.number, tk.pax)
		}
	}
	return out
}

// brandKey names a leg of the day for the table of the bookings' brands.
func brandKey(f world.Flight) string { return f.Carrier + f.Number + "/" + f.From }

// earlierLeg is a flight of the day that a booking has before another of
// its flights, with the class that the booking holds on it.
type earlierLeg struct {
	f     world.Flight
	class string
}

// earlierLegs is the carrier's own flights of a date that a record holds
// a seat on before the segment of a reference. A flight that the carrier
// does not have in its schedule is not among them.
func (t *Tenant) earlierLegs(r *pnr.PNR, ref int, wireDate string) []earlierLeg {
	var out []earlierLeg
	for _, sg := range r.Segments {
		if sg.Ref == ref {
			break
		}
		if sg.Type != pnr.SegmentAir || sg.Carrier != t.Carrier.Designator || sg.WireDate != wireDate || !rescode.ActionCode(sg.Status).Confirmed() {
			continue
		}
		// A lookup by the number and the airport of a seat that the record
		// holds: the timetable has the flight, whatever its days.
		for _, g := range t.timetable() {
			if g.Carrier == sg.Carrier && g.Number == sg.FlightNum && g.From == sg.Board {
				out = append(out, earlierLeg{f: g, class: sg.Class})
			}
		}
	}
	return out
}

// earlierOf is the earlier flights of the day of a party on a leg, as the
// last name list of the leg read them.
func (t *Tenant) earlierOf(f world.Flight, party string) []earlierLeg {
	t.brandMu.Lock()
	defer t.brandMu.Unlock()
	return t.legEarlier[brandKey(f)][party]
}

// brandFor is the brand of a passenger's fare on a leg, where the booking
// has one and the carrier's ladder has the brand.
func (t *Tenant) brandFor(f world.Flight, p *dcs.Passenger) (brand.Brand, bool) {
	if t.brands == nil || p.Locator == "" {
		return brand.Brand{}, false
	}
	t.brandMu.Lock()
	code := t.legBrand[brandKey(f)][p.Locator]
	t.brandMu.Unlock()
	if code == "" {
		return brand.Brand{}, false
	}
	return t.brands(f.Carrier).Find(code)
}

// legTicket is the document that a passenger flies a leg on, as the name
// list writes it: the number, and the coupon after the letter C.
type legTicket struct {
	number string
	pax    int
}

// legTickets is the documents that the passengers of a record fly a leg
// on, in the order of the record's tickets. A passenger's document is the
// one with a coupon for the leg's segment that can still be used. A
// passenger with no such coupon has each of their documents on the list
// as coupon 1, as the list had them before: a document that another
// system advised with no segment for its coupon.
//
// A document that another carrier advised over a teletype link has the
// type of a ticket, and a document of the fill has no type: both are
// tickets. The list had the second kind alone, and the airport had no
// ticket for a passenger whom another carrier had moved to the flight.
func legTickets(r *pnr.PNR, leg int) []legTicket {
	var out []legTicket
	has := map[int]bool{}
	for _, tk := range r.Tickets {
		if tk.Type.IsEMD() {
			continue // an EMD is not the document they fly on
		}
		if c := tk.CouponFor(leg); c != nil && c.Status.Usable() {
			has[tk.PaxRef] = true
			out = append(out, legTicket{number: fmt.Sprintf("%sC%d", tk.Number, c.Number), pax: tk.PaxRef})
		}
	}
	for _, tk := range r.Tickets {
		if !tk.Type.IsEMD() && !has[tk.PaxRef] {
			out = append(out, legTicket{number: tk.Number.String() + "C1", pax: tk.PaxRef})
		}
	}
	return out
}

// capacityFor is the carrier's schedule as the inventory asks it: the seats
// each leg offers per cabin, from the fleet's cabin layout for the type the
// leg flies, or the schedule's seat count in one economy cabin when the
// type is unknown. An override puts the same number in every cabin. A leg
// the carrier markets but does not fly is registered under the marketing
// number with the operating aircraft's cabins: the marketing carrier sells
// the whole aeroplane and the operator flies it.
// Cabins is the seats a flight offers by compartment: the fleet's cabin
// sections for its type, or one economy cabin of the schedule's seat count
// when the type is not known. The filler and the inventory must agree on
// this, or the filler sells cabins the inventory does not have.
func Cabins(f world.Flight, override int) map[string]int {
	return cabinsOf(fleetOf(f.Carrier), f, override)
}

func cabinsOf(fleet *dcs.FleetData, f world.Flight, override int) map[string]int {
	comps := map[string]int{}
	// An aircraft of a manifest with the layouts by carrier names its
	// cabins (world.Flight.Cabins).
	if own, ok := f.Layout(); ok {
		for cab, n := range own {
			if comps[cab] = n; override > 0 {
				comps[cab] = override
			}
		}
		if override > 0 {
			comps["Y"] = override
		}
		return comps
	}
	if override > 0 {
		comps["Y"] = override
		if t, ok := fleet.Type(f.Equipment); ok {
			for _, sec := range t.Cabin.Sections {
				comps[sec.Compartment] = override
			}
		}
	} else if t, ok := fleet.Type(f.Equipment); ok {
		for _, sec := range t.Cabin.Sections {
			perRow := len(strings.ReplaceAll(sec.Letters, " ", ""))
			comps[sec.Compartment] += perRow * (sec.ToRow - sec.FromRow + 1)
		}
	} else {
		comps["Y"] = f.Seats
	}
	return comps
}

func capacityFor(carrier string, flights []world.Flight, override int) inventory.Capacity {
	type leg struct{ num, board string }
	byLeg := map[leg]map[string]int{}
	first := map[string]map[string]int{}
	for _, f := range flights {
		// The cabins are the operating carrier's: a marketing carrier
		// sells the aircraft its partner flies.
		comps := cabinsOf(fleetOf(f.Carrier), f, override)
		num := strings.TrimLeft(f.Number, "0")
		if f.Carrier != carrier && f.Marketing == carrier {
			num = strings.TrimLeft(f.MarketingNumber, "0")
		}
		byLeg[leg{num, f.From}] = comps
		if _, ok := first[num]; !ok {
			first[num] = comps
		}
	}
	return func(cr, flightNum, wireDate, board string) (map[string]int, bool) {
		if cr != carrier {
			return nil, false
		}
		num := strings.TrimLeft(flightNum, "0")
		if board != "" {
			c, ok := byLeg[leg{num, board}]
			return c, ok
		}
		c, ok := first[num]
		return c, ok
	}
}

// codeshareResponder answers sells from the carrier's inventory and, for a
// leg the carrier markets but does not fly, forwards each confirmed sale to
// the operating carrier: the interline sell a marketing carrier's system
// makes so the operator's book, name list and check-in know the passenger.
type codeshareResponder struct {
	inv *inventory.Inventory
	t   *Tenant
}

func (r *codeshareResponder) Decide(ctx context.Context, p *pnr.PNR, peer *gateway.Peer) (map[string]string, error) {
	// A request is decided with the doors open, and not while the count
	// is made again (RebuildInventory).
	r.t.doors.RLock()
	defer r.t.doors.RUnlock()
	if r.t.loading.Load() {
		// The book of the day is being written: the count does not have
		// it yet, and a request that was decided now was decided against
		// a count of 0. The cabin is not on sale.
		out := map[string]string{}
		for _, s := range p.Segments {
			if s.Type == pnr.SegmentAir && s.Carrier == r.t.Carrier.Designator && awaitsDecision(s.Status) {
				out[s.Key()] = "UC"
			}
		}
		return out, nil
	}
	// A leg that the carrier sells under its own number and a partner
	// flies has no count here. The number is a door to the count of the
	// flight that flies: the seat is asked for from that carrier, by
	// message (forwardCodeshare), and its inventory decides. The request
	// is confirmed here when that inventory shows room for it, and the
	// passenger is taken off the leg when the partner then refuses the
	// seat.
	//
	// Until 31 December 2026 this inventory had the whole cabin of such a
	// leg under the carrier's own number, and the carrier that flies it
	// had the cabin again: 1 cabin had 2 counts, each sold to its own
	// limit, and /invariants.json read both.
	own := *p
	own.Segments = append([]pnr.Segment(nil), p.Segments...)
	doors := map[string]world.Flight{}
	for i := range own.Segments {
		s := &own.Segments[i]
		if s.Type != pnr.SegmentAir || s.Carrier != r.t.Carrier.Designator || !awaitsDecision(s.Status) {
			continue
		}
		if op, sells := r.t.marketedLeg(s.FlightNum, s.Board); sells {
			doors[s.Key()] = op
			// The inventory is not asked for this segment.
			s.Status = "HK"
		}
	}
	out, err := r.inv.Decide(ctx, &own, peer)
	if err != nil {
		return out, err
	}
	if out == nil {
		out = map[string]string{}
	}
	for _, s := range p.Segments {
		op, door := doors[s.Key()]
		if !door {
			continue
		}
		out[s.Key()] = "KK"
		if room, known := r.t.roomAt(op, s.WireDate, s.Class); known && s.Seats > room {
			out[s.Key()] = "UC"
		}
	}
	for _, s := range p.Segments {
		if _, decided := out[s.Key()]; decided {
			r.t.Touch(s.FlightNum, s.Board)
		}
	}
	for _, s := range p.Segments {
		if op, door := doors[s.Key()]; door && out[s.Key()] == "KK" {
			go r.t.forwardCodeshare(p.RecordLocator, s, op)
		}
	}
	return out, nil
}

// awaitsDecision says a segment asks the inventory for an answer: a
// request code, or a holding that is requested or pending.
func awaitsDecision(status string) bool {
	return status == "HN" || status == "PN" || rescode.ActionCode(status).NeedsReply()
}

// BeginLoad says that the book of the carrier's day is given up and
// written again. From now each request is answered as unable, until
// EndLoad: the cabins are not on sale while the count does not have the
// bookings that they hold.
//
// Until 31 December 2026 the carrier sold while the fill wrote its book.
// The inventory was counted from the book after the fill, so each sale of
// those minutes was decided against a count of 0, and the fill's bookings
// came on top: a cabin of 64 seats with 68 authorised had 73 sold on the
// first day.
//
// A request that is being decided at this moment can still be confirmed.
// Its record goes into the book, and the count that is made before
// EndLoad has it.
func (t *Tenant) BeginLoad() { t.loading.Store(true) }

// EndLoad says that the count has the book: the cabins are on sale.
func (t *Tenant) EndLoad() { t.loading.Store(false) }

// Loading reports whether the book of the carrier's day is being written.
// It takes no lock: a carrier asks it of a partner while its own doors
// are held.
func (t *Tenant) Loading() bool { return t.loading.Load() }

func (r *codeshareResponder) Release(ctx context.Context, s pnr.Segment, was string) {
	// A leg that a partner flies has no count here to give a seat back
	// to: the partner is told, and its inventory gives the seat back.
	if _, sells := r.t.marketedLeg(s.FlightNum, s.Board); !sells || s.Carrier != r.t.Carrier.Designator {
		r.inv.Release(ctx, s, was)
	}
	r.t.Touch(s.FlightNum, s.Board)
}

// Touch says a flight's seats or classes have changed: a sale, a
// cancellation, a class closed by hand. The next availability broadcast
// looks at the whole of its class ladder again.
func (t *Tenant) Touch(flightNum, board string) {
	t.touchedMu.Lock()
	t.touched[strings.TrimLeft(flightNum, "0")+"/"+board] = true
	t.touchedMu.Unlock()
	t.wake()
}

// wake starts the broadcast of changes, if it is not already due.
func (t *Tenant) wake() {
	select {
	case t.touchSignal <- struct{}{}:
	default:
	}
}

// forwardCodeshare puts the operating leg on the record and requests it from
// the operator. It runs after the decision has been written, so the record
// it adds to already carries the confirmed marketed leg.
func (t *Tenant) forwardCodeshare(locator string, sold pnr.Segment, op world.Flight) {
	if locator == "" {
		return
	}
	time.Sleep(300 * time.Millisecond)
	ctx, cancel := context.WithTimeout(t.bootCtx, 20*time.Second)
	defer cancel()
	seg := gateway.BookingSegment{
		Carrier: op.Carrier, FlightNum: op.Number, Class: sold.Class, Date: sold.WireDate,
		Board: sold.Board, Off: sold.Off, Seats: sold.Seats,
		DepartTime: sold.DepartTime, ArriveTime: sold.ArriveTime,
		// The leg is the same flight under the operator's number. A ticket
		// for the flight as it was sold is then passed on to the operator
		// (jetway, pnr.Segment.LegOf). Until 25 December 2026 the operator
		// had no ticket for a codeshare booking of the day: its airport
		// changed no coupon, and the interline billing had none to bill.
		LegOf: sold.Ref,
	}
	if _, err := t.Gateway.AddSegment(ctx, locator, seg, "codeshare",
		fmt.Sprintf("operating leg of %s%s", sold.Carrier, strings.TrimLeft(sold.FlightNum, "0"))); err != nil {
		t.log.Debug("codeshare forward failed", "locator", locator, "marketed", sold.Carrier+sold.FlightNum, "operator", op.Carrier+op.Number, "err", err)
		// The carrier that flies was not asked, so no count has the
		// seat: the leg that was sold goes.
		t.withoutASeat(locator, sold, op, nil, "was not asked for the seat: "+err.Error())
		return
	}
	t.codeshares.Add(1)
	t.awaitPartner(locator, sold, op)
}

// partnerLooks is the times, after the carrier that flies a leg was asked
// for a seat, at which the carrier that sold the leg looks at the answer.
var partnerLooks = []time.Duration{200 * time.Millisecond, 400 * time.Millisecond, 1200 * time.Millisecond, 3600 * time.Millisecond, 10800 * time.Millisecond}

// legOf is the segment of a record that is the leg as the partner flies
// it, for a leg that this carrier sold under its own number.
func legOf(rec *pnr.PNR, sold pnr.Segment, op world.Flight) *pnr.Segment {
	if rec == nil {
		return nil
	}
	var leg *pnr.Segment
	for i := range rec.Segments {
		if s := &rec.Segments[i]; s.Type == pnr.SegmentAir && s.LegOf == sold.Ref && s.Carrier == op.Carrier {
			leg = s
		}
	}
	return leg
}

// awaitPartner looks at the answer of the carrier that flies a leg which
// this carrier sold under its own number. When that carrier does not
// confirm the seat, the passenger has no seat on the flight: the leg as it
// was sold is cancelled, and the record says why. The count of the cabin
// is the partner's, and its answer is the answer.
//
// The leg is looked at each time. A leg that the gateway held at once,
// from the availability that the partner sent, is confirmed before the
// partner answers, and the partner can still refuse it.
//
// Until 31 December 2026 the leg that was sold stayed confirmed when the
// partner refused the seat.
func (t *Tenant) awaitPartner(locator string, sold pnr.Segment, op world.Flight) {
	for _, gap := range partnerLooks {
		select {
		case <-t.bootCtx.Done():
			return
		case <-time.After(gap):
		}
		ctx, cancel := context.WithTimeout(t.bootCtx, 20*time.Second)
		rec, err := t.Store.GetPNR(ctx, locator)
		cancel()
		if err != nil {
			return
		}
		leg := legOf(rec, sold, op)
		if leg == nil {
			return
		}
		if !awaitsDecision(leg.Status) && !rescode.ActionCode(leg.Status).Confirmed() {
			// Refused, or on the partner's waitlist: no seat.
			t.withoutASeat(locator, sold, op, leg, "did not confirm the seat ("+leg.Status+")")
			return
		}
	}
}

// withoutASeat cancels a leg that this carrier sold under its own number,
// and the leg as the partner flies it when the record has one that is
// live: the carrier that flies has no seat for the passenger.
func (t *Tenant) withoutASeat(locator string, sold pnr.Segment, op world.Flight, leg *pnr.Segment, why string) {
	ctx, cancel := context.WithTimeout(t.bootCtx, 20*time.Second)
	defer cancel()
	if leg == nil {
		// The record can have the leg from an earlier request.
		rec, err := t.Store.GetPNR(ctx, locator)
		if err != nil {
			return
		}
		if have := legOf(rec, sold, op); have != nil && (awaitsDecision(have.Status) || rescode.ActionCode(have.Status).Confirmed()) {
			return
		}
	}
	refs := []int{sold.Ref}
	if leg != nil && leg.Status != "XX" {
		refs = append(refs, leg.Ref)
	}
	_, err := t.Gateway.Cancel(ctx, locator, gateway.CancelOptions{Segments: refs, By: "codeshare",
		Reason: fmt.Sprintf("%s%s %s", op.Carrier, op.Number, why)})
	switch {
	case err == nil:
		t.partnerRefused.Add(1)
	case !errors.Is(err, gateway.ErrNothingToCancel):
		t.log.Debug("a leg that the partner did not confirm was not cancelled", "locator", locator, "marketed", sold.Carrier+sold.FlightNum, "err", err)
	}
}

// PartnerRoom is the seats that a class of a flight of another carrier
// can still sell on a date of the wire, as that carrier's inventory shows
// it: the view that a partner has of the count. A carrier that sells the
// flight under its own number asks it before it confirms a sale, and
// shows those seats as the availability of its own number. known is false
// when that inventory is not here to ask.
type PartnerRoom func(op world.Flight, wireDate, class string) (room int, known bool)

// SetPartnerRoom gives the carrier its view of the counts of the carriers
// that fly the legs which it sells (Options.PartnerRoom). nil is no view:
// the answer of the carrier that flies decides alone.
func (t *Tenant) SetPartnerRoom(room PartnerRoom) {
	if room == nil {
		t.partnerRoom.Store(nil)
		return
	}
	t.partnerRoom.Store(&room)
}

// roomAt asks the view of a partner's count.
func (t *Tenant) roomAt(op world.Flight, wireDate, class string) (int, bool) {
	view := t.partnerRoom.Load()
	if view == nil {
		return 0, false
	}
	return (*view)(op, wireDate, class)
}

// asThePartnerShows gives each class of a leg that a partner flies the
// seats that the partner's count has left. The carrier has no count of
// such a leg: what its own inventory says of it is the whole cabin, at
// each hour of the day. With no view of the partner's count the entry
// stays as it is.
func (t *Tenant) asThePartnerShows(entries []avail.Entry) {
	for i := range entries {
		e := &entries[i]
		op, sells := t.marketedLeg(e.Key.FlightNum, e.Key.Board)
		if !sells || e.Key.Carrier != t.Carrier.Designator {
			continue
		}
		day, err := time.Parse("2006-01-02", e.Key.Date)
		if err != nil {
			continue
		}
		room, known := t.roomAt(op, strings.ToUpper(day.Format("02Jan")), e.Key.Class)
		if !known {
			continue
		}
		e.Seats, e.SeatsKnown, e.Status = max(room, 0), true, avail.Open
		if room <= 0 {
			e.Status = avail.Closed
		}
	}
}

// PartnerRefused reports how many sales of a leg under this carrier's own
// number the carrier that flies the leg did not confirm.
func (t *Tenant) PartnerRefused() int64 { return t.partnerRefused.Load() }

// Codeshares reports how many marketed sales this carrier forwarded to the
// operating carriers.
func (t *Tenant) Codeshares() int64 { return t.codeshares.Load() }

// RebuildInventory counts the carrier's book of record into its inventory:
// every seat a live record holds on every flight, so the first sell after
// a start is answered from what was already sold, not from an empty cabin.
func (t *Tenant) RebuildInventory(ctx context.Context) (int, error) {
	// No request is decided while the count is made: the doors are held
	// for the read of the book and for the seeding. A request that was
	// decided before them can still be on its way to the book. Its record
	// is written a moment after its decision, so when the carrier sells
	// the book is read until 2 reads agree.
	t.doors.Lock()
	defer t.doors.Unlock()
	rows, err := t.Store.SoldSeats(ctx, t.Carrier.Designator, "")
	if err != nil {
		return 0, err
	}
	for tries := 0; !t.loading.Load() && tries < recountReads; tries++ {
		time.Sleep(recountGap)
		again, err := t.Store.SoldSeats(ctx, t.Carrier.Designator, "")
		if err != nil {
			return 0, err
		}
		same := reflect.DeepEqual(rows, again)
		rows = again
		if same {
			break
		}
	}
	t.Inventory.Reset()
	seats := 0
	for _, r := range rows {
		// A leg that the carrier sells and a partner flies is counted in
		// the partner's inventory, from the partner's own book.
		if _, sells := t.marketedLeg(r.FlightNum, r.Board); sells {
			continue
		}
		t.Inventory.Seed(pnr.Segment{Type: pnr.SegmentAir, Carrier: r.Carrier, FlightNum: r.FlightNum, WireDate: r.WireDate,
			Board: r.Board, Class: r.Class, Status: r.Status, Seats: r.Seats})
		seats += r.Seats
	}
	return seats, nil
}

// recountReads is the most reads of the book that a count takes while the
// carrier sells, and recountGap the time between 2 of them.
var (
	recountReads = 20
	recountGap   = 50 * time.Millisecond
)

// airportAddresses is where a name list goes: the carrier's check-in at the
// departure airport, and the operations watch that sees everything.
func (t *Tenant) airportAddresses(f world.Flight) []string {
	return []string{t.stationAddress(f.From, deptCheckIn), t.watch}
}

// classesOf lists the booking classes present, in list order.
func classesOf(items map[string]nameItem) []string {
	seen := map[string]bool{}
	var out []string
	for _, k := range sortedKeys(items) {
		c := items[k].class
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

// SendPNL builds the passenger name list for one departure from the store
// and sends it, remembering what it said so a later ADL can send the diff.
func (t *Tenant) SendPNL(ctx context.Context, f world.Flight, day time.Time) error {
	if t.isCancelled(f, day) {
		return nil
	}
	items, wireDate, err := t.nameItems(ctx, f, day)
	if err != nil {
		return err
	}
	var groups []pnl.Group
	for _, class := range classesOf(items) {
		g := pnl.Group{Dest: f.To, Class: class}
		for _, k := range sortedKeys(items) {
			if items[k].class != class {
				continue
			}
			g.Names = append(g.Names, items[k].name)
			g.Count += items[k].name.Party
		}
		groups = append(groups, g)
	}
	if len(groups) == 0 {
		// An empty list is still a list: it tells the airport the flight
		// exists and nobody is booked on it.
		groups = []pnl.Group{{Dest: f.To, Class: "Y"}}
	}
	parts, err := pnl.BuildParts(pnl.KindPNL, f.Carrier+f.Number, wireDate, f.From, groups)
	if err != nil {
		return err
	}
	// A new list begins the count of the flight's messages again. The
	// parts are counted before the first goes: a step that reads the list
	// between 2 parts waits for the second.
	k := listKey(f.Carrier+f.Number, wireDate, f.From)
	t.pnlMu.Lock()
	delete(t.listOut, k)
	delete(t.listIn, k)
	delete(t.listLost, k)
	t.pnlMu.Unlock()
	t.listWent(k, len(parts))
	for i, part := range parts {
		if err := t.sendTypeBTo(ctx, t.airportAddresses(f), part, "PNL"); err != nil {
			t.listWent(k, i-len(parts))
			return err
		}
	}
	t.pnlMu.Lock()
	t.pnlSent[f.Carrier+f.Number+"/"+wireDate] = items
	t.pnlMu.Unlock()
	return nil
}

// ListWait is how long a step of a flight waits for the flight's name list
// and its amendments to be at the airport, in the time in which the
// world's clock runs (waitFor). A test shortens it.
var ListWait = 30 * time.Second

// listKey is the key of the messages of a flight's name list: the
// flight, the date of the wire and the boarding point.
func listKey(flight, date, board string) string {
	return normaliseFlight(flight) + "/" + date + "/" + board
}

// listWent counts messages of a flight's name list that the carrier
// sends, and listCame 1 that the airport has taken.
func (t *Tenant) listWent(k string, n int) {
	t.pnlMu.Lock()
	defer t.pnlMu.Unlock()
	if t.listOut == nil {
		t.listOut = map[string]int{}
	}
	t.listOut[k] += n
}

func (t *Tenant) listCame(k string) {
	t.pnlMu.Lock()
	defer t.pnlMu.Unlock()
	if t.listIn == nil {
		t.listIn = map[string]int{}
	}
	t.listIn[k]++
}

// ListArrived reports whether the airport has the name list of a flight
// and each amendment of it that the carrier sent: it has taken as many
// messages of the list as went. The list and its amendments go as
// messages, in parts. A flight with no list sent has nothing to wait for.
//
// The record of the flight does not answer this. An amendment that
// deletes a party and an amendment that adds it again can be on their
// way while the record has the party as before.
func (t *Tenant) ListArrived(f world.Flight, day time.Time) bool {
	k := listKey(f.Carrier+f.Number, flightKey(f, day).Date, f.From)
	t.pnlMu.Lock()
	defer t.pnlMu.Unlock()
	return t.listIn[k] >= t.listOut[k]
}

// ListOnItsWay says that 1 message of a flight's name list went, and
// gives the call that says that the airport has taken it. It is for the
// test of the steps that wait for the list: a test cannot hold a message
// on its way.
func (t *Tenant) ListOnItsWay(f world.Flight, day time.Time) (came func()) {
	k := listKey(f.Carrier+f.Number, flightKey(f, day).Date, f.From)
	t.listWent(k, 1)
	return func() { t.listCame(k) }
}

// AwaitList waits until the airport has the name list of a flight and
// each amendment that the carrier sent before now, for ListWait at most,
// and reports whether it has. Each step of a flight that reads the list
// begins with it: a wave of the counter, the close of the counter, the
// gate and the door.
//
// A wave of the counter takes the parties that are in the record of the
// flight at that moment. The list comes to the record as messages, and
// until 31 December 2026 a wave did not wait for them. A party whose
// name came after the last wave was not accepted, and the door then had
// a whole list and nobody on board.
//
// When the list does not come, 1 line says so, the step runs with the
// record as it is, and the later steps of that flight wait no more: a
// world does not stop for a message that is lost.
func (t *Tenant) AwaitList(ctx context.Context, f world.Flight, day time.Time) bool {
	k := listKey(f.Carrier+f.Number, flightKey(f, day).Date, f.From)
	t.pnlMu.Lock()
	lost := t.listLost[k]
	t.pnlMu.Unlock()
	if lost {
		return false
	}
	if t.waitFor(ctx, ListWait, func() bool { return t.ListArrived(f, day) }) {
		return true
	}
	if ctx.Err() != nil {
		return false
	}
	t.pnlMu.Lock()
	first := !t.listLost[k]
	if t.listLost == nil {
		t.listLost = map[string]bool{}
	}
	t.listLost[k] = true
	t.pnlMu.Unlock()
	if first && t.log != nil {
		t.log.Warn("the name list of a flight is not whole at the airport: the steps of the flight go on without it", "flight", f.Carrier+f.Number, "from", f.From)
	}
	return false
}

// ListSent reports whether a name list went for a flight and is still
// kept: an amendment list is the changes since it.
func (t *Tenant) ListSent(f world.Flight, day time.Time) bool {
	t.pnlMu.Lock()
	defer t.pnlMu.Unlock()
	return t.pnlSent[f.Carrier+f.Number+"/"+flightKey(f, day).Date] != nil
}

// ForgetNameLists lets go what the name lists of the day that ended
// said. The world flies 1 date of the wire again and again, so the flight
// of today and the flight of yesterday have 1 key. With yesterday's list
// kept, a passenger who was moved to a flight hours before its own name
// list had an amendment list sent for it: each name of today's book as an
// addition, to the airport's record of yesterday's flight. The airport
// refused it when that record was closed and not yet let go ("dcs: flight
// closed"), and opened today's flight from it when it was.
//
// A world by the local clock calls it when a carrier's day begins, before
// the first name list of the new day goes. A world by the UTC clock does
// not: there the list of a flight of the first hours goes on the evening
// before, and it is the list of the new day's flight.
func (t *Tenant) ForgetNameLists() {
	t.pnlMu.Lock()
	t.pnlSent = map[string]map[string]nameItem{}
	t.listOut, t.listIn, t.listLost = nil, nil, nil
	t.pnlMu.Unlock()
}

// offKey is the key of a party on the list of a flight at the airport.
func offKey(key dcs.Key, party string) string {
	return key.Flight + "/" + key.Date + "/" + key.Board + "/" + party
}

// takenOff is told that the carrier's book no longer has some parties on
// a flight whose name list has gone, and has others on it again. A party
// that is gone is not accepted at the counter from here on, and one that
// the counter has accepted already is taken off the flight, with its
// bags.
//
// The amendment list that says the same goes as a message, and the
// departure control does not take an accepted passenger off for it. The
// steps of 2 flights that are due in 1 turn of the day's loop work side by
// side. So a party that did not board its first flight, and lost its
// second flight when the door of the first closed, was accepted for the
// second flight in 1 run of a world and not in the next: the counter of
// the second flight and the door of the first met in an order that the
// machine chose. The party then flew with no booking. On 30 December
// 2026 1 world of 20 flights had 71, 74 or 75 passengers on 1 flight in 6
// runs. The party does not fly now, in each order.
func (t *Tenant) takenOff(ctx context.Context, f world.Flight, day time.Time, gone, back []string) {
	if len(gone)+len(back) == 0 || t.DCS == nil {
		return
	}
	key := flightKey(f, day)
	is := map[string]bool{}
	t.offMu.Lock()
	if t.off == nil {
		t.off = map[string]bool{}
	}
	for _, party := range back {
		delete(t.off, offKey(key, party))
	}
	for _, party := range gone {
		t.off[offKey(key, party)] = true
		is[party] = true
	}
	var out []*dcs.Passenger
	fl, err := t.DCS.Flight(key)
	if err == nil && fl.State != dcs.StateClosed {
		for _, p := range fl.Passengers {
			if !is[p.Party] || (p.Status != dcs.StatusAccepted && p.Status != dcs.StatusBoarded) {
				continue
			}
			if off, err := t.DCS.Offload(ctx, key, p.ID, "no longer booked on the flight"); err == nil {
				out = append(out, off)
			}
		}
	}
	t.offMu.Unlock()
	// The coupon of each is open again, and the bags come off.
	for _, p := range out {
		t.OnOffload(ctx, fl, p)
	}
}

// TakenOff reports whether the carrier has taken a party off a flight
// whose name list has gone: the party is not accepted at its counter.
func (t *Tenant) TakenOff(f world.Flight, day time.Time, party string) bool {
	t.offMu.Lock()
	defer t.offMu.Unlock()
	return t.off[offKey(flightKey(f, day), party)]
}

// SendADL sends the additions and deletions since the PNL, or nothing when
// nothing changed -- an empty ADL is noise a check-in agent never wants.
func (t *Tenant) SendADL(ctx context.Context, f world.Flight, day time.Time) error {
	if t.isCancelled(f, day) {
		return nil
	}
	items, wireDate, err := t.nameItems(ctx, f, day)
	if err != nil {
		return err
	}
	t.pnlMu.Lock()
	before := t.pnlSent[f.Carrier+f.Number+"/"+wireDate]
	t.pnlMu.Unlock()
	if before == nil {
		return nil // no PNL went out; there is nothing to amend
	}
	del, add := map[string][]pnl.Name{}, map[string][]pnl.Name{}
	changed := false
	var gone, back []string
	for _, k := range sortedKeys(before) {
		if _, ok := items[k]; !ok {
			del[before[k].class] = append(del[before[k].class], before[k].name)
			gone = append(gone, k)
			changed = true
		}
	}
	for _, k := range sortedKeys(items) {
		if _, ok := before[k]; !ok {
			add[items[k].class] = append(add[items[k].class], items[k].name)
			back = append(back, k)
			changed = true
		}
	}
	// The counter knows of each change at once: the list goes as a
	// message, and comes to the airport later.
	t.takenOff(ctx, f, day, gone, back)
	if !changed {
		return nil
	}
	classes := map[string]bool{}
	for c := range del {
		classes[c] = true
	}
	for c := range add {
		classes[c] = true
	}
	var groups []pnl.Group
	for _, class := range sortedKeys(classes) {
		g := pnl.Group{Dest: f.To, Class: class}
		for _, it := range items {
			if it.class == class {
				g.Count += it.name.Party
			}
		}
		if len(del[class]) > 0 {
			g.Sections = append(g.Sections, pnl.Section{Change: pnl.ChangeDEL, Names: del[class]})
		}
		if len(add[class]) > 0 {
			g.Sections = append(g.Sections, pnl.Section{Change: pnl.ChangeADD, Names: add[class]})
		}
		groups = append(groups, g)
	}
	parts, err := pnl.BuildParts(pnl.KindADL, f.Carrier+f.Number, wireDate, f.From, groups)
	if err != nil {
		return err
	}
	k := listKey(f.Carrier+f.Number, wireDate, f.From)
	t.listWent(k, len(parts))
	for i, part := range parts {
		if err := t.sendTypeBTo(ctx, t.airportAddresses(f), part, "ADL"); err != nil {
			t.listWent(k, i-len(parts))
			return err
		}
	}
	t.pnlMu.Lock()
	t.pnlSent[f.Carrier+f.Number+"/"+wireDate] = items
	t.pnlMu.Unlock()
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func hashOf(s string) int {
	h := 0
	for _, r := range s {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	return h
}

// throughStation hands a through check-in to the tenant's departure control,
// which is built after the gateway and so cannot be given to it directly.
type throughStation struct{ t *Tenant }

func (ts throughStation) ThroughCheckIn(ctx context.Context, req dcs.ThroughRequest) (*dcs.ThroughResult, error) {
	if ts.t.DCS == nil {
		return &dcs.ThroughResult{}, nil
	}
	return ts.t.DCS.ThroughCheckIn(ctx, req)
}

// equipmentOverrides holds the aircraft type a leg flies today when it is
// not the schedule's: an AOG substitution, keyed by carrier, flight number
// and boarding point.
type equipmentOverrides struct {
	mu sync.Mutex
	by map[string]string
}

func overrideKey(cr, flightNum, board string) string {
	return cr + "/" + strings.TrimLeft(flightNum, "0") + "/" + board
}

func (o *equipmentOverrides) get(cr, flightNum, board string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.by[overrideKey(cr, flightNum, board)]
}

func (o *equipmentOverrides) clear(cr, flightNum, board string) {
	o.mu.Lock()
	delete(o.by, overrideKey(cr, flightNum, board))
	o.mu.Unlock()
}

func (o *equipmentOverrides) set(cr, flightNum, board, typ string) {
	o.mu.Lock()
	o.by[overrideKey(cr, flightNum, board)] = typ
	o.mu.Unlock()
}
