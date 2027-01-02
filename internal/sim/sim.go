// Package sim boots and runs a world.
//
// There is exactly one wiring: skyd runs it as a daemon, the tests run it in
// a process and assert on it. A test standing on its own copy of the boot
// would be testing the copy -- the lesson Jetway's scenario suite already
// paid for.
package sim

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/adamf/jetway/pkg/bsp"
	"hash/fnv"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/adamf/jetway/pkg/acars"
	"github.com/adamf/jetway/pkg/api"
	"github.com/adamf/jetway/pkg/avail"
	"github.com/adamf/jetway/pkg/config"
	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/node"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/queue"
	"github.com/adamf/jetway/pkg/store"
	"github.com/adamf/jetway/pkg/transport"

	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/mvt"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/extras"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/eye"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/fleet"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/interline"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/settle"
	"github.com/adamf/wholesky/internal/stats"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
	"gopkg.in/yaml.v3"
)

// The GDS identity for phase one. There is exactly one so far; the design
// calls for five.
const (
	GDSDesignator = "1G"
	GDSAddress    = "LONDD1G"
)

// gdsSlots are the distribution systems the world can run, in boot order.
// The designators are the two-character codes the real distribution world
// uses on records; the cities anchor each system's teletype address. The
// first slot doubles as the movement watcher: operational traffic is copied
// to its address, the way a single OCC display would subscribe once.
var gdsSlots = []struct{ Designator, City, Name string }{
	{"1G", "LON", "gds golf"},
	{"1S", "DFW", "gds sierra"},
	{"1A", "NCE", "gds alpha"},
	{"1V", "DEN", "gds victor"},
	{"1P", "ATL", "gds papa"},
}

// switchLinks says which of the other systems the switch has a link for:
// how many shards of the other networks, and which distribution systems.
// A link that nothing dials reads as a link that is down. A world on one
// machine has 1 shard and the distribution systems that it starts. A
// core's regions and distribution systems are on other machines: each
// shard can be dialled, and the systems are the ones the deployment
// names, or every one when it names none.
func switchLinks(opts Options) (shards int, slots []struct{ Designator, City, Name string }) {
	if !opts.NoGDS {
		n := opts.GDSCount
		if n <= 0 || n > len(gdsSlots) {
			n = len(gdsSlots)
		}
		return 1, gdsSlots[:n]
	}
	if len(opts.GDSList) == 0 {
		return networkShards, gdsSlots
	}
	for _, slot := range gdsSlots {
		for _, d := range opts.GDSList {
			if d == slot.Designator {
				slots = append(slots, slot)
			}
		}
	}
	return networkShards, slots
}

func gdsAddress(slot struct{ Designator, City, Name string }) string {
	return slot.City + "DD" + slot.Designator
}

// gdsAddressIn is a slot's address in a world with the given city ("" for
// the slot's own).
func gdsAddressIn(city string, slot struct{ Designator, City, Name string }) string {
	if city != "" {
		return city + "DD" + slot.Designator
	}
	return gdsAddress(slot)
}

// gdsAddr is a distribution system's address in this world: the slot's
// city unless the world has its own, so two joined worlds' systems differ.
func (s *Sim) gdsAddr(slot struct{ Designator, City, Name string }) string {
	if s.gdsCity != "" {
		return s.gdsCity + "DD" + slot.Designator
	}
	return gdsAddress(slot)
}

// watcher is the address operational messages are copied to: the first
// distribution system's.
func (s *Sim) watcher() string { return s.gdsAddr(gdsSlots[0]) }

// worldCodeOf is the first switch's designator for a set of options.
func worldCodeOf(opts Options) string {
	if c := strings.ToUpper(strings.TrimSpace(opts.WorldCode)); len(c) == 2 {
		return c
	}
	return "1X"
}

// gdsCityOf is the distribution systems' city for a set of options.
func gdsCityOf(opts Options) string {
	if c := strings.ToUpper(strings.TrimSpace(opts.WorldCity)); len(c) == 3 {
		return c
	}
	return ""
}

// GDSNode is one running distribution system.
type GDSNode struct {
	Designator string
	Address    string
	Name       string
	GW         *gateway.Gateway
	Store      store.Store
	Bus        *gateway.Bus

	up atomic.Bool
}

// Options configure a boot.
type Options struct {
	// External names carriers this world does not run itself: their
	// addresses stay in the switch's routing table, their flights in the
	// schedule, but no tenant is booted -- a player's own jetway node
	// dials the switch as the carrier, with the token the start pack
	// (/carrier/XX/pack) gives it. PublicSwitch is the address that node
	// dials, when it is not the listener's own; LinkSecret keys the tokens
	// (random per boot when empty).
	External     []string
	PublicSwitch string
	LinkSecret   string
	// LinkPort, when set, is the port the first switch's subscriber
	// listener binds (the second switch's is one higher), so an address
	// can be published for nodes on the internet to dial; zero picks a
	// free port.
	LinkPort int
	// Reschedule makes the world stop at the end of a day on which a
	// service that a carrier ordered has come due. Its owner then starts
	// it again, and the service is in the schedule. Run sets it.
	Reschedule bool
	// StateFile, when set, is where the world keeps what a restart must
	// not forget: seats, claims, nodes, joined worlds. See state.go. The
	// day that the world is flying is in 2 files beside it, with ".day"
	// and ".crew" after its name. See daystate.go.
	StateFile string
	// KeepDays is how many closed days the world keeps for the reader of
	// the audit and for the export, with the day that it flies. 0 is
	// DefaultKeepDays, and a number below 0 keeps no closed day.
	KeepDays int
	// A world among worlds. WorldName names it to its peers; WorldCode is
	// its first switch's designator (1X unless set; a joined world needs its
	// own); WorldCity is the city its distribution systems' addresses
	// carry (LON unless set; joined worlds' GDS addresses must differ);
	// PublicURL is where peers reach this world's HTTP; PeerWorlds are the
	// worlds to join at boot, by URL. See docs/run-a-carrier.md.
	WorldName  string
	WorldCode  string
	WorldCity  string
	PublicURL  string
	PeerWorlds []string
	// WantPeerMovements asks a joined world to copy its carriers' movement
	// messages to this world's watcher, so its aircraft fly on this globe.
	// A big world's stream is more than a small machine can take, so a
	// world asks for it rather than gets it.
	WantPeerMovements bool
	// AllowPrivatePeers lets peer worlds and players' nodes live on
	// private, loopback or link-local addresses: a test, or a gate on one
	// machine. On the internet it stays off, and a URL a stranger gives is
	// fetched only if the internet could reach it too.
	AllowPrivatePeers bool
	// DecisionWindow is how long a seat has to answer a decision before the
	// autopilot's default, in real time; zero is forty-five seconds.
	DecisionWindow time.Duration
	// Carriers caps how many carriers run, largest first. Zero runs all.
	Carriers int
	// Coupons is when each carrier's departure control changes the coupons
	// of its passengers' tickets: "each step" (check-in, the gate and the
	// door), "the door" (1 write for each booking of a flight, from open to
	// flown) or "never". Empty is each step for books in memory, and the
	// door for books in a database (TenantDSN): a write is then 2 round
	// trips to the database. docs/run-a-carrier.md has the measured cost of
	// each, for books in memory and for books in Postgres.
	Coupons string
	// Regionals says which carrier has the flights that a regional
	// carrier flies for another carrier under a capacity purchase
	// agreement. Empty leaves them with the regional carrier: it sells
	// them itself, and the other carrier sells a share of the seats as
	// codeshares. RegionalsMainline puts each such flight under the
	// carrier that sells it, before the largest carriers are counted
	// (world.FoldRegionals). That carrier has the flight's schedule,
	// inventory, fares, operations centre and scorecard. The regional
	// carrier supplies the aircraft and the crews.
	Regionals string
	// SettleEvery is how often the settlement plan re-runs over the books
	// this machine holds; zero is every five minutes.
	SettleEvery time.Duration
	// Switches is how many message switches the fabric runs, one or two:
	// with two, every carrier is homed on one by hash and the switches are
	// joined by a trunk, so a message between carriers on different
	// switches crosses it the way the real network's inter-switch trunks
	// carry traffic between SITA and ARINC. Zero and one are one switch.
	Switches int
	// Console is the switch console address; empty skips the console.
	Console string
	// Capacity, when positive, overrides every cabin's seats at every
	// tenant. Zero means the aircraft's own cabins: a 737 has 174 seats
	// whatever the fare letter, and a full one waitlists, then refuses.
	Capacity int
	// AVSInterval is how often tenants rebroadcast availability; zero uses
	// the host default.
	AVSInterval time.Duration
	// MaxMessages and MaxRecords bound every node's in-memory store. Zero is
	// unbounded, which is right for a test that lives seconds and wrong for a
	// deployment that lives weeks: an unbounded store under continuous demand
	// and a looping flight day is a slow out-of-memory with extra steps.
	MaxMessages int
	MaxRecords  int
	// Day is the day and month the world sells and flies, taken as the
	// next such date. Zero is the recorded day of a replay, or 30 days
	// from the start for a synthetic world.
	Day time.Time
	// FillWorkers is how many carriers' books the fill writes at one
	// time. Zero is one for each processor. 1 writes them one after
	// another, which needs the least memory.
	FillWorkers int
	// TenantMaxMessages and TenantMaxRecords bound each carrier's store,
	// separately from the hub caps, because tenants are the multiplier: five
	// hundred ledgers at the hub cap is gigabytes of retained wire bytes --
	// the deployed demo learned this from the OOM killer. Zero inherits the
	// hub caps.
	TenantMaxMessages int
	TenantMaxRecords  int
	// Warp is sim minutes per wall minute, used by the flight day and by the
	// Eye's aircraft animation. Zero means 1.
	Warp int
	// GDSList names the distribution systems that exist in this
	// deployment, for a region machine whose own boot runs none of them.
	// Empty means all five.
	GDSList []string
	// NoGDS runs no distribution system at all: a core machine, whose
	// GDSes are peers on other machines.
	NoGDS bool
	// GDSCount is how many distribution systems run, in gdsSlots order.
	// Zero runs all five; the design calls for five because the real world
	// has several, and inter-GDS behaviour -- the same flight sold through
	// two channels, a schedule change fanning out to every subscriber -- only
	// exists when there is more than one.
	GDSCount int
	// IROPSInterval is how often each distribution system works its
	// schedule-change queue. Zero uses the engine's default.
	IROPSInterval time.Duration
	// SellDays is how many dates demand books for, starting the day before
	// the flown one: 1 sells only the day the world flies; 4 is the older
	// window of -1..+2. Zero means 1.
	SellDays int
	// Fill, when positive, is the load that the day's flights fly, as a
	// carrier's report has it: the share of the seats with a passenger
	// who comes. The bookings sold in the weeks before are for that load.
	// internal/fill writes them into each carrier's book of record before
	// the flight day runs, and again after each end-of-day purge. Meant
	// for a world whose tenants are on Postgres; in memory it is a lot of
	// records. FillSeed makes the fill reproducible.
	Fill     float64
	FillSeed int64
	// NoBrands has each carrier sell each class at its fare as filed, with
	// no ladder of brands, until a seat sets one (internal/brand).
	NoBrands bool
	// Groups has groups ask each carrier for space on the flights of the
	// next day, and hold seats in the day's booking windows when they are
	// accepted (groups.go). It needs Fill.
	Groups bool
	// Loyalty has each carrier run its frequent flyer programme: members
	// earn miles on their fares and book awards in the booking windows,
	// and the airport ranks and upgrades them (loyalty.go). It needs Fill.
	Loyalty bool
	// Refill purges and refills the day at boot even when the books already
	// hold it: the way to change the load factor on a running world.
	Refill bool
	// NoRevenueMemory stops the carriers keeping a record of their
	// flights' booking windows (internal/rm). Every flight is then sold
	// under the tariff's fixed class limits on every day, and the day's
	// forecaster reads the booking curve on the tariff's fixed mix.
	NoRevenueMemory bool
	// BurnIn is how many days of booking windows a world with no record
	// sells, without writing a booking, before its first day: the carriers
	// then begin with what their flights have taught them, and not with a
	// week on the fixed limits. Zero burns nothing in.
	BurnIn int
	// TenantDSN, when set, backs every carrier tenant's records with one
	// shared Postgres: each tenant is a node view of it, and its message
	// log stays in bounded memory. Records are purged when the simulated
	// day wraps, so the database is one day deep. A value starting with
	// "$" names an environment variable holding the DSN.
	TenantDSN string
	// GDSDSN, when set, backs every distribution system's records with
	// Postgres, each as its own node view of one database (the message log
	// stays in bounded memory, like the tenants'). Purged with the tenants
	// when the day wraps. A value starting with "$" names an environment
	// variable holding the DSN.
	GDSDSN string
	// LinkBind is the host the switch's subscriber listeners bind on. Empty
	// binds loopback, which is the single-box world; a core machine binds
	// "::" so subscribers on other machines can dial in over the private
	// network.
	LinkBind string
	// StatsSnapshot, when set, persists the stats rings to this path every
	// thirty seconds and restores them on boot, so a redeploy or a thawed
	// machine does not open on blank charts.
	StatsSnapshot string
	// LinkWait bounds how long Boot waits for the fabric.
	LinkWait time.Duration
	Log      *slog.Logger
	// Still makes each day of the world draw nothing of its own: no
	// weather, and so no de-icing and no regulation for it, no defect of
	// an aircraft, no delay of a flight's own, and the airports are not
	// worked (no gate, no queue for a runway, no night rule). It is for a test that says each delay and
	// each cancellation itself, so that it holds on each date of the
	// year. No flight has a delay of its own. A world that a person runs
	// does not set it, and
	// skyd has no flag for it (cmd/skyd, TestSkydHasNoFlagForAStillWorld).
	Still bool
	// NoCrew flies the day with any crew and reserves at every hub, as
	// before rosters: no named crews, no agreements, no labour. Rosters
	// for the whole sky take some hundreds of megabytes.
	NoCrew bool
	// Calendar has the days of the week and the months count. A flight
	// then flies on its days (world.Flight.Days), and the travellers of a
	// day follow its day of the week and its month (internal/market). The
	// date is the calendar date of the world's day: see Sim.Day. Without
	// it each flight flies each day, and each day has the same travellers.
	// A manifest whose aircraft have a line for each day of the week
	// (world.Manifest.Lines) is flown with the calendar whatever this says.
	Calendar bool
	// NOCAutopilot lets every carrier's operations centre on autopilot
	// project a forecast disruption and act on the cheapest policy; off,
	// only seats that run the operations centre by hand are asked.
	NOCAutopilot bool
	// NOCTrials is how many plays a live projection takes.
	NOCTrials int
	// LiveWeather reads the real terminal forecasts of the world's busiest
	// airports from aviationweather.gov and adds their weather to the day
	// as it comes. It means something at warp 1, when the world's clock is
	// the real one.
	LiveWeather bool
	// EconomyStart is the calendar date of the world's first day, for the
	// things that have a history: the price of fuel is the recorded price
	// for that date while the record lasts, so a world started in January
	// 2008 lives that year's spike. Zero starts on the day the world
	// sells.
	EconomyStart time.Time
	// crewFor says which carriers this machine staffs; nil staffs every
	// carrier it has.
	crewFor func(string) bool
	// StartMinute is the minute of the world's day at which its clock
	// starts, 0 to 1,439, when it is not nil. The clock goes on from there
	// at the pace of the world. With nil the clock has the minute that the
	// wall clock gives: each process and each restart of a world agree on
	// it, and the hours that a run flies are those of its start. A release
	// gate names the minute, so that each run flies the same hours, and
	// the midnight with them (scripts/gate.sh).
	StartMinute *float64
	// StallDir is a directory where the world writes what each goroutine
	// does when the day's loop has not turned for 30 seconds: 1 file for
	// each time that the loop stands. With "" it writes none.
	StallDir string
	// clockAt is the tests' clock: the minute of the day at which the
	// world starts, with the clock stopped. A world reads its clock when
	// it puts a saved day back, before a test can set it.
	clockAt *float64
	// climateOf is the tests' climate: each airport's mean temperature of
	// a month in place of the record's (dayplan.Options.Climate).
	climateOf func(iata string, month time.Month) (celsius float64, ok bool)
}

// RegionalsMainline is the value of Options.Regionals that puts a regional
// flight under the carrier that sells it.
const RegionalsMainline = "mainline"

// foldRegionals puts the regional flights of a manifest under the
// carriers that sell them, when the options ask for it. A second call on
// the same manifest changes nothing.
func foldRegionals(m *world.Manifest, opts Options) error {
	switch opts.Regionals {
	case "":
		return nil
	case RegionalsMainline:
	default:
		return fmt.Errorf("regionals: %q is not known; use %q, or leave it empty", opts.Regionals, RegionalsMainline)
	}
	if n := world.FoldRegionals(m, opts.Carriers); n > 0 {
		// A flight that has another carrier now has the minutes of that
		// carrier's operating day.
		days := m.IntoCarrierDays()
		if opts.Log != nil {
			opts.Log.Info("regional flights are under the carriers that sell them", "flights", n, "operators", len(m.Operators), "moved_into_the_day_of_the_seller", days)
		}
	}
	return nil
}

// severalMachines refuses a role of a world on several machines for a
// manifest by the local clock. Each carrier of such a world turns its own
// day, and the clock is held while it does. A region does not hold the
// clock of its core, and no test has flown the turn of a carrier's day
// on a region (docs/known-defects.md).
func severalMachines(m *world.Manifest, role string) error {
	if m.Clock != world.ClockLocal {
		return nil
	}
	return fmt.Errorf("-role %s: this manifest is by the local clock, and a world by the local clock runs on 1 machine (-role all). On several machines, use a manifest by the UTC clock: compile it with no -clock", role)
}

// Sim is a running world.
type Sim struct {
	// draw is the draw of a flight's delay for the plans of this world,
	// and delayFor when it is nil (drawOf). A test that needs a flight
	// late on a day names the delay here, and does not wait for the luck
	// of the world's draw.
	draw dayplan.Own
	// tenantDB is the shared Postgres behind every tenant's records, when
	// the deployment has one; dayStarted is the wall moment the current
	// simulated day began, which is what the end-of-day purge cuts at.
	tenantDB *store.Postgres
	gdsDB    *store.Postgres
	// tariff is the world's fare filing, derived from the schedule: what
	// the distribution systems price against and the filler prices with.
	tariff *tariff.Synthetic
	// Ledger is what the day's tickets were sold for, by leg: fed where the
	// price is known, read by the globe for the money in the air.
	Ledger *revenue.Ledger
	// marketedBy resolves a marketing carrier's number and boarding point
	// to the carrier that flies the leg.
	marketedBy map[string]string
	dayMu      sync.Mutex
	dayStarted time.Time
	sellDays   int
	fill       float64
	fillSeed   int64
	// brands says the carriers file their fares by ladders of brands.
	brands bool
	refill bool
	// grp is the groups that ask the carriers for space (groups.go).
	grp groupDesk
	// loyal says the carriers run frequent flyer programmes (loyalty.go),
	// and members is what each programme's members remember.
	loyal   atomic.Bool
	members memberMemory
	// The carriers' revenue management memory (revman.go).
	rm     *rm.Memory
	rmPath string
	rmBase atomic.Pointer[sync.Map]
	// depOf is each flight by carrier, number and boarding point, for a
	// booking that carries no departure time.
	depOf   map[string]world.Flight
	depOnce sync.Once
	// turn keeps a cancellation and the day's end apart. An announcement
	// holds it for reading while it goes out, and the day's end holds it
	// for writing while the plan is made again and the carriers let the
	// day's cancellations go.
	turn sync.RWMutex
	// acct is each carrier's ticket stock code, made once.
	acct     map[string]string
	acctOnce sync.Once
	burn     int
	// reschedules is Options.Reschedule. rescheduled closes when the
	// world has stopped its day for a schedule change, and consoleDone
	// when the console has let go of its address.
	reschedules bool
	rescheduled chan struct{}
	consoleDone chan struct{}
	Manifest    *world.Manifest
	// fate is the day's plan for every flight -- delays with their causes,
	// slots, late aircraft, crews -- decided once from the schedule so every
	// machine agrees; see internal/dayplan.
	fate *dayplan.Plan
	// od is which carriers are in the operating day before the UTC day,
	// and the plan of that day (opday.go).
	od opDays
	// econ is the world's money side: the calendar, the fuel market, the
	// fleets and what they cost. See economy.go.
	econ *economy
	// commerce is the world's selling side: partnerships, how each
	// carrier sells, and the markets travellers shop. See commerce.go.
	commerce *commerce
	// Workforce is the carriers' crews and agreements; nil without rosters.
	Workforce *workforce.Workforce
	// noc is the operations centres' state: projections, the decisions
	// asked, the injected events.
	noc *nocDesk
	// rec is the desks that solve a carrier's day (solve.go).
	rec recoveryDesk
	// Airline is the seats: who runs which carrier, their decisions and
	// their tape; announced remembers which cancellations went out.
	Airline    *airline.Registry
	airlineSrv *airline.Server
	lobby      *lobbyCache
	// readersAt is the count of the carriers of this machine when the
	// loops that read the tables started (startReaders).
	readersAt int
	// keep is Options.KeepDays: see keepDays, in audit.go. exports is the
	// tables of the closed days that the world keeps (export.go).
	keep        int
	exports     exportStore
	scoreMu     sync.Mutex
	scoreCache  map[string]airline.Scorecard
	scoreAt     time.Time
	revenueMu   sync.RWMutex
	revenueFeed map[string]int64
	accountFeed map[string]revenue.Account
	agentFeed   map[string]revenue.Agent
	seatsFeed   map[string]int
	// The world's own name and codes, and the worlds it has joined.
	worldName     string
	worldCode     string
	gdsCity       string
	publicURL     string
	wantMovements bool
	allowPrivate  bool
	// strangerTransport makes each connection to an address that a
	// stranger gave (stranger.go).
	strangerOnce      sync.Once
	strangerTransport *http.Transport
	joinLimiter       *ipLimiter
	chaosLimiter      *ipLimiter
	flightsMu         sync.RWMutex
	foreignMu         sync.RWMutex
	foreign           map[string]*foreignWorld
	// onWorldJoined, on a core, relays a joined world to its peers.
	onWorldJoined func(worldHello)
	// onInject, on a core, relays an event added to the day to its peers.
	onInject func(nocEvent)
	state    *stateKeeper
	// day keeps the day in its files beside the state file (daystate.go).
	day        *dayKeeper
	externalMu sync.RWMutex
	// On a machine without switches: where each carrier's switch is, the
	// core's URL, and the addresses the internet dials, from the welcome.
	switchOf map[string]string
	// nodeURL is where an external carrier's own node answers HTTP, when
	// its seat gave one, so the world can keep its ground story's hours.
	nodeURL  map[string]string
	coreURL  string
	external map[string]bool
	// claimToken is the link token of each carrier that a seat claimed.
	// A claim makes one, and it holds until the carrier is given back.
	claimToken   map[string]string
	linkSecret   string
	publicSwitch string
	announced    sync.Map
	ledgerSeen   sync.Map
	// refundAsked is the bookings whose passengers asked for the money
	// back after a cancellation, by locator. Their fares stay in the
	// ledger, and the scorecard has the refund (reaccom.go).
	refundAsked sync.Map
	// delayFares is the fares that a flight had when the carrier announced
	// a long delay of it, by the flight's key (delays.go).
	delayFares sync.Map
	// agencies is the bookings that the world's agencies tell their
	// customers of today (agencies.go).
	agencies agencyDesk
	// askedAircraft is the legs with no aircraft that a seat was asked
	// about, and deciding the legs whose cancellation waits for an answer
	// (recovery.go).
	askedAircraft sync.Map
	deciding      sync.Map
	// loopFrom is the minute of the day from which the day's loop has
	// flown this day: where the world started, or -1 after a midnight.
	loopFrom atomic.Int64
	// desksBusy counts the ground stories and the desks' decisions that
	// run beside the loop: the day does not close while they are at work.
	// desksBusyOf has the same count for each carrier, a *atomic.Int64 by
	// designator: the day of a carrier does not close while its own desks
	// are at work (deskAtWork, awaitDesks).
	desksBusy   atomic.Int64
	desksBusyOf sync.Map
	// hourAsked says an hour of the clock has come whose pass of the
	// desks is not made, and hourAtWork that a pass is at work: see
	// desksOfTheHour.
	hourAsked, hourAtWork atomic.Bool
	// hourPasses counts the passes of the hour that began.
	hourPasses atomic.Int64
	// askedEntrant is the rivals' services that a seat has been asked
	// about, by carrier and order.
	askedEntrant sync.Map
	// askedTomorrow is the aircraft that a desk has decided about for the
	// morning, and saidStays the ones that it has said it could not send.
	askedTomorrow sync.Map
	saidStays     sync.Map
	// The checks (maintenance.go). askedCheck is the aircraft whose check
	// a seat was asked about, and saidCheck the ones that the desk has
	// said it could not route. routedAt is the hour of the clock at which
	// each carrier's desk last looked, and checkPlans the swap that it
	// found for an aircraft and did not do yet.
	askedCheck sync.Map
	saidCheck  sync.Map
	routedAt   sync.Map
	checkPlans sync.Map
	// waits is the departures that wait for connecting passengers today
	// (connections.go).
	waits sync.Map
	// nightTold is the flights that a night rule stops and whose carrier
	// the desk has told, by the plan's key.
	nightTold sync.Map
	// gateTold is the arrivals that wait for a gate and whose carrier the
	// desk has told, by the plan's key (airports.go).
	gateTold sync.Map
	// desk is the dispatch desks of the carriers: the policy of each, and
	// the releases of the day's flights (dispatch.go).
	desk dispatchDesk
	// reinstated is the flights that were cancelled today and put back,
	// and announcing the lock of each flight whose cancellation is
	// announced or undone (reinstate.go). Both are by the plan's key.
	reinstated sync.Map
	announcing sync.Map
	// hold stops the clock while the day's books are written (hold.go).
	hold clockHold
	loop dayLoop
	// stallDir is where the world writes what each goroutine does when
	// the day's loop stands (Options.StallDir).
	stallDir string
	// fillWorkers is how many carriers' books are written at one time;
	// zero is one for each processor.
	fillWorkers int
	// rev is the revenue management desk: each carrier's strategies and
	// what its booking windows last did (revdesk.go).
	rev revDesk
	// runs is the run in progress and the runs before it (runs.go).
	runs runDesk
	// links is the world's watch on its message links (links.go).
	links linkWatch
	// ledgerFilled says the fill has just counted the carriers' books
	// into the ledger, so the rebuild that follows need not read them.
	ledgerFilled atomic.Bool
	// ledgerBook, when a test sets it, gives the store that a recount of
	// the ledger reads in place of a carrier's own. A test reads a book in
	// memory as a database gives it, and does not change the store of a
	// tenant that runs: the tenant's own goroutines read that field with
	// no lock, and the race detector found the 2 together on 30 December
	// 2026.
	ledgerBook func(store.Store) store.Store
	Switch     *node.Node
	// Switches is every switch in the fabric, Switch being the first: the
	// one with the console, the instruments and the distribution systems.
	Switches []*node.Node
	// plan is the settlement plan and settlement its latest day: the HOT
	// each airline was handed, and how it reconciled.
	plan     settle.Plan
	settleMu sync.Mutex
	// settleRunMu serialises runs of the plan, whose file sequence is shared.
	settleRunMu sync.Mutex
	settlement  *settle.Summary
	billing     *interline.Summary
	// GDSes are the running distribution systems; GDS and GDSStore alias the
	// first, which is also the movement watcher.
	GDSes       []*GDSNode
	GDS         *gateway.Gateway
	GDSStore    store.Store
	Tenants     map[string]*host.Tenant
	capacity    int // the cabin override every carrier was built with
	Flights     map[string][]world.Flight
	BookingDate time.Time
	// nights is the night rules of the schedule's airports, read when a
	// seat first asks about a new service: see nightRules.
	nights     *world.Nights
	nightsOnce sync.Once
	// calendar says the days of the week and the months count:
	// Options.Calendar.
	calendar bool
	// ofDay keeps the flights of each day of the week (calendar.go).
	ofDay dayLists
	// dayContinues says the world continues a day that it saved before
	// it stopped: the books that it finds are of that day.
	dayContinues bool
	// spareUsed is the spares that have a flight today, each with the
	// flight (spares.go).
	spareUsed sync.Map
	// Movements counts EvMovement events seen at the GDS: flights whose
	// departures and arrivals crossed the switch and were recognised.
	Movements atomic.Int64
	// Departures counts the departures the flight day issued from this
	// machine, and reportErrs the aircraft reports that failed to leave;
	// the run log carries both so a silent sky can be told from a quiet one.
	Departures atomic.Int64
	reportErrs atomic.Int64
	// Rebooked counts passengers the irops engines moved off cancelled
	// flights onto seats that were open.
	Rebooked atomic.Int64
	// Exchanged counts the involuntary reissues that followed a reprotection.
	Exchanged atomic.Int64
	irops     []*irops.Engine
	// DSP and ANSP are this machine's datalink provider and air navigation
	// service provider: the networks beside the airlines' own.
	DSP      *Datalink
	ANSP     *ANSP
	Border   *Border
	carriers map[string]world.Carrier
	// operators are the carriers that fly flights for the carriers of the
	// world (world.Flight.Operator). An operator can be one that the world
	// does not run.
	operators map[string]world.Carrier
	// Each GDSNode's up flag flips when its client link is established. The
	// switch counting a session is not enough: there is a window where the
	// listener has accepted the connection but the client has not yet marked
	// its link usable, and a booking placed in that window sends into a link
	// that is "not up" -- recorded, undeliverable, and with no router behind
	// this sender, never retried. The first live run's two "free sale"
	// bookings were actually this.

	maxMessages, maxRecords int
	clock                   *simClock

	closedMu sync.Mutex
	closed   map[string]bool

	flightsByOrigin map[string][]world.Flight
	// legs finds a flight by the code and number it is sold under and
	// its boarding point (reaccom.go).
	legsOnce sync.Once
	legs     map[string]world.Flight

	demMu sync.Mutex
	// DemCancelledLocs lists the locators demand cancelled, so a test can
	// hold the counter to account against the store.
	DemCancelledLocs []string

	// Demand's ledger, for the log line and the tests.
	DemBooked, DemFailed, DemInterline atomic.Int64
	// What the market did: travellers who found no way to make the trip,
	// travellers every fare was too dear for, bookings that connect and
	// that come back, business travellers, the directions flown and the
	// fare paid for them.
	DemNoOffer, DemPricedOut, DemConnecting, DemRoundTrip atomic.Int64
	DemBusiness, DemDirections, DemFarePaid               atomic.Int64
	// FareMoves counts the fares the pricing desks have filed.
	FareMoves atomic.Int64
	// DemDirect counts the sales made on carriers' own systems,
	// DemConnected the ones agencies made over a direct connection, and
	// DemRefused the ones a carrier's own inventory would not sell.
	DemDirect, DemConnected, DemRefused                      atomic.Int64
	DemTicketed, DemCancelled, DemRefunded, DemSplit, DemNDC atomic.Int64
	// SlotsImproved counts the flights of this machine's carriers that
	// took an earlier slot when one was given back.
	SlotsImproved atomic.Int64
	// events remembers the world events applied here; onEvent, on a core,
	// relays one to every peer; eventHandlers apply the kinds other parts
	// of the world register.
	events  eventLog
	onEvent func(worldEvent)
	// beforeMessages is for a test: it is called in the announcement of a
	// cancellation after the plan is told and before the first message.
	beforeMessages func()
	eventHandlers  map[string]func(context.Context, worldEvent)
	// flow is the command centre's advisories of the day and what the
	// carriers' flow desks did: see flow.go.
	flow flowDesk

	// Eye is the world's observer and map, mounted on the switch console.
	Eye *eye.Eye
	// Fleet is the cluster dashboard: every node's live ledger.
	Fleet *fleet.Collector
	// Stats is the instrument panel: the cluster as time series.
	Stats *stats.Collector

	// consoles holds one full Jetway console per embedded node, mounted at
	// /node/{code}/. The switch's own console stays at the root; these give
	// every tenant and the GDS the same face -- because each of them IS a
	// Jetway, and a system you cannot look inside is a diagram, not a system.
	consoles   map[string]http.Handler
	consolesMu sync.Mutex

	airports map[string]world.Airport

	fedMu      sync.RWMutex
	fedHandler http.Handler
	invHandler http.HandlerFunc
	// ConsoleProxy, when set, forwards a /node/{code}/ request to the
	// machine that owns the node. It reports whether it handled it.
	ConsoleProxy func(w http.ResponseWriter, r *http.Request, code string) bool

	log    *slog.Logger
	ctx    context.Context
	cancel context.CancelFunc
	// loops counts the day loops that run (FlyDay). Stop ends them and
	// waits for them, and for the desks at work, for stopWait at the most:
	// 0 is stopWaitDefault.
	loops    atomic.Int64
	stopWait time.Duration
}

// Boot stands the topology up and waits for every link.
// bootBase stands up what every world shape shares: the Sim scaffolding,
// the clock, the collectors, and the switch with its console. withSwitch is
// false only for machines that dial someone else's switch.
func bootBase(ctx context.Context, m *world.Manifest, opts Options, withSwitch bool) (*Sim, error) {
	log := opts.Log
	if log == nil {
		log = slog.Default()
	}
	if err := foldRegionals(m, opts); err != nil {
		return nil, err
	}
	if err := m.CheckClock(); err != nil {
		return nil, err
	}
	if err := opts.dayNamed(m, time.Now().UTC()); err != nil {
		return nil, err
	}
	if at := opts.StartMinute; at != nil && (*at < 0 || *at >= dayMinutes) {
		return nil, fmt.Errorf("the world cannot start at minute %v: a day has the minutes 0 to 1,439", *at)
	}
	if opts.Carriers > 0 && opts.Carriers < len(m.Carriers) {
		m.Carriers = m.Carriers[:opts.Carriers]
	}
	kept := map[string]bool{}
	for _, c := range m.Carriers {
		kept[c.Designator] = true
	}
	flights := map[string][]world.Flight{}
	byOrigin := map[string][]world.Flight{}
	for _, f := range m.Flights {
		if kept[f.Carrier] {
			flights[f.Carrier] = append(flights[f.Carrier], f)
			byOrigin[f.From] = append(byOrigin[f.From], f)
		}
	}

	ctx, cancel := context.WithCancel(ctx)
	warp := opts.Warp
	if warp < 1 {
		warp = 1
	}
	// GDSCount zero means the single-box default of all five; NoGDS means
	// none at all, which is a core machine whose distribution systems live
	// on machines of their own.
	gdsCount := opts.GDSCount
	if gdsCount <= 0 || gdsCount > len(gdsSlots) {
		gdsCount = len(gdsSlots)
	}
	if opts.NoGDS {
		gdsCount = 0
	}
	var gdses []*GDSNode
	for _, slot := range gdsSlots[:gdsCount] {
		gdses = append(gdses, &GDSNode{
			Designator: slot.Designator, Address: gdsAddressIn(gdsCityOf(opts), slot), Name: slot.Name,
		})
	}

	s := &Sim{
		Manifest: m, GDSes: gdses, Tenants: map[string]*host.Tenant{}, Flights: flights,
		dayStarted:      time.Now(),
		tariff:          tariff.FromManifest(m),
		Ledger:          revenue.New(),
		marketedBy:      marketedIndex(m),
		fill:            opts.Fill,
		brands:          !opts.NoBrands,
		grp:             groupDesk{on: opts.Groups},
		fillWorkers:     opts.FillWorkers,
		fillSeed:        opts.FillSeed,
		refill:          opts.Refill,
		reschedules:     opts.Reschedule,
		rescheduled:     make(chan struct{}),
		flightsByOrigin: byOrigin,
		BookingDate:     opts.day(m),
		maxMessages:     opts.MaxMessages, maxRecords: opts.MaxRecords,
		clock: newSimClock(warp), Eye: eye.New(m, warp),
		closed:   map[string]bool{},
		airports: map[string]world.Airport{},
		consoles: map[string]http.Handler{},
		log:      log, ctx: ctx, cancel: cancel,
		stallDir: opts.StallDir,
	}
	s.loyal.Store(opts.Loyalty)
	if opts.StartMinute != nil {
		s.clock.Sync(time.Now(), *opts.StartMinute, warp)
	}
	if opts.clockAt != nil {
		s.clock.Sync(time.Now(), *opts.clockAt, 0)
	}
	for _, a := range m.Airports {
		s.airports[a.IATA] = a
	}
	s.carriers = map[string]world.Carrier{}
	for _, c := range m.Carriers {
		s.carriers[c.Designator] = c
	}
	s.operators = m.OperatorByCode()
	s.Eye.Chaos = s.chaos
	s.Eye.FlightPNRs = s.flightRecords
	s.Eye.FlightDCS = s.flightDCS
	s.Ledger.Resolve = func(carrier, number, board string) (string, bool) {
		op, ok := s.marketedBy[revenue.Key(carrier, number, board)]
		return op, ok
	}
	s.Eye.Aloft = s.Ledger.Sum
	// Bound late: the stats collector is built after the Eye's hooks are.
	s.Eye.Sold = func() int64 {
		if s.Stats == nil {
			return 0
		}
		return s.Stats.RevenueTotal()
	}
	s.Eye.Settled = func() int64 {
		if sum := s.Settlement(); sum != nil {
			return sum.Gross
		}
		return 0
	}
	s.Eye.WarpNow = s.clock.Warp
	var staff dayplan.Staff
	if !opts.NoCrew {
		s.Workforce = workforce.New(m, opts.day(m), opts.crewFor)
		s.watchRosters()
		staff = s.Workforce
	}
	s.initEconomy(m, opts)
	s.initCommerce(m)
	planOpts := dayplan.Options{Staff: staff, MinTurn: minTurn, Climate: opts.climateOf, DrawCause: drawCause, Flown: flownOf(m)}
	if opts.Still {
		planOpts.Calm, planOpts.NoAirports, planOpts.NoDefects, planOpts.OnTime = true, true, true, true
	}
	// A manifest whose aircraft have a line for each day of the week is
	// flown with the calendar (world.Manifest.Lines), whatever the option
	// says. With each flight on each day an aircraft of such a world has
	// the legs of 7 days on 1, and it cannot fly them.
	if opts.Calendar || m.Lines == world.LinesByWeek {
		s.calendar = true
		_, planOpts.Calendar = s.Day()
		if s.Workforce != nil {
			// The roster joins the duties of a day of the week, as the
			// plan of that day cuts them.
			d, date := s.Day()
			s.Workforce.SetCalendar(date.AddDate(0, 0, -d))
		}
	}
	if s.localClock() {
		s.bootPlans(m, opts.day(m), planOpts)
	} else {
		s.setUTCPlan(dayplan.BuildWith(m, opts.day(m), s.drawOf(), planOpts))
	}
	s.noc = newNOCDesk(opts)
	s.Airline = airline.New(opts.DecisionWindow)
	s.initAudit(opts)
	s.lobby = &lobbyCache{inner: seatWorld{s}}
	s.airlineSrv = &airline.Server{Reg: s.Airline, World: s.lobby, Local: s.runsCarrier, Proxy: s.proxyCarrier, Operator: s.secretOK}
	if opts.StateFile != "" {
		s.state = &stateKeeper{path: opts.StateFile}
	}
	s.initRevenueMemory(opts)
	s.initRevDesk()
	// Each carrier files its fares by the default ladder of brands of its
	// kind, until its plan has another (revplan.go).
	for _, c := range m.Carriers {
		s.tariff.SetLadder(c.Designator, s.ladderOf(nil, c.Designator))
	}
	s.Airline.OnChange = s.saveState
	// The flight recorder: every tape line carries the sim clock, every
	// finished run goes to the disk or the core, and the scorecard is
	// sampled while a seat is held.
	s.Airline.Pos = func() float64 { return s.utcPos(time.Now()) }
	s.Airline.OnRecording = s.storeRecording
	s.Airline.OnRelease = s.seatReleased
	s.airlineSrv.Recordings = s
	s.airlineSrv.OnRelease = func(code string) {
		// A seat that leaves while its carrier is claimed would strand it
		// dark; the world takes the carrier back.
		if _, ok := s.Tenants[code]; ok && s.External(code) {
			if err := s.Unclaim(code); err != nil {
				s.log.Warn("could not take a released carrier back", "carrier", code, "err", err)
			}
		}
	}
	s.external, s.claimToken = map[string]bool{}, map[string]string{}
	for _, d := range opts.External {
		if d = strings.ToUpper(strings.TrimSpace(d)); d != "" {
			s.external[d] = true
		}
	}
	s.linkSecret, s.publicSwitch = opts.LinkSecret, opts.PublicSwitch
	s.worldName, s.worldCode, s.gdsCity, s.publicURL = opts.WorldName, worldCodeOf(opts), gdsCityOf(opts), opts.PublicURL
	s.wantMovements = opts.WantPeerMovements
	s.allowPrivate = opts.AllowPrivatePeers
	s.joinLimiter = newIPLimiter(10*time.Second, 4096)
	s.chaosLimiter = newIPLimiter(30*time.Second, 4096)
	if s.worldName == "" {
		s.worldName = s.worldCode
	}
	s.foreign = map[string]*foreignWorld{}
	// One secret per world: the switch derives every link's token from
	// the same one the machines present on the control plane, so unset it
	// is the process's, shared by every machine booted in this process.
	if s.linkSecret == "" {
		s.linkSecret = linkSecretOf(opts)
	}
	if opts.LinkSecret == "" && opts.Console != "" {
		// The pace, a run and a planned event need the operator's key,
		// and a world that was given none makes its own. Its operator
		// finds it here.
		log.Info("the operator's key for this run of the world; set -link-secret to choose one", "key", s.linkSecret)
	}
	s.Eye.Weather = s.utcPlan().Picture
	s.Eye.SimPos = func() float64 { return s.utcPos(time.Now()) }
	s.Eye.SetWarp = s.SetWarp
	for _, g := range gdses {
		s.Eye.Hubs = append(s.Eye.Hubs, g.Designator)
	}
	s.Fleet = fleet.New()
	s.Stats = stats.New()
	s.Stats.SetSnapshotPath(opts.StatsSnapshot)

	if !withSwitch {
		return s, nil
	}
	nSwitches := switchCount(opts)
	// The instruments are public; their controls are the operator's,
	// behind the world's secret, and the weather is one act per visitor
	// per half-minute. The guards are set here, 1 time, before a handler
	// is built. Until 1 January 2027 the function below set them, and it
	// runs for each handler that is built from the switch's API: a second
	// handler (a test's own server on a world that serves its console)
	// wrote the 2 guards while the first read them.
	s.Eye.Guard, s.Fleet.Guard = s.requireSecret, s.requireSecret
	s.Eye.Allow = func(r *http.Request) bool { return s.chaosLimiter == nil || s.chaosLimiter.allow(clientIP(r)) }
	sw, err := buildSwitch(ctx, m, opts, 0, nSwitches, "", func(mux *http.ServeMux) {
		s.frontRoutes(mux)
		s.Eye.Routes(mux)
		s.Fleet.Routes(mux)
		s.Stats.Routes(mux)
		mux.HandleFunc("/node/", s.serveNodeConsole)
		// The federation surface is late-bound: a core installs its registry
		// here after boot; every other shape 404s the path.
		// The invariant check is federated the same way when a core is
		// installed, and answers for this process's carriers otherwise.
		mux.HandleFunc("GET /settlement.json", s.serveSettlement)
		mux.HandleFunc("GET /dayplan.json", s.serveDayPlan)
		mux.HandleFunc("GET /carrier/{carrier}/pack", s.servePack)
		mux.HandleFunc("POST /carrier/{carrier}/claim", s.serveClaim)
		mux.HandleFunc("GET /world/manifest.json", s.serveManifest)
		mux.HandleFunc("GET /worlds.json", s.serveWorlds)
		mux.HandleFunc("POST /federation/world", s.serveJoinWorld)
		mux.HandleFunc("POST /carrier/{carrier}/unclaim", s.serveClaim)
		mux.HandleFunc("POST /carrier/{carrier}/node", s.serveNode)
		mux.HandleFunc("/shard/revenue.json", s.serveRevenue)
		mux.HandleFunc("/shard/revenue", s.serveRevenue)
		mux.HandleFunc("POST /noc/inject", s.serveInject)
		mux.HandleFunc("GET /economy.json", s.serveEconomy)
		mux.HandleFunc("GET /fares.json", s.serveFares)
		mux.HandleFunc("GET /agencies.json", s.serveAgencies)
		mux.HandleFunc("GET /ventures.json", s.serveVentures)
		s.airlineSrv.Routes(mux)
		mux.HandleFunc("GET /settlement/", s.serveHOT)
		mux.HandleFunc("GET /billing.json", s.serveBilling)
		mux.HandleFunc("GET /billing/", s.serveInvoice)
		mux.HandleFunc("GET /ret/", s.serveRET)
		mux.HandleFunc("GET /invariants.json", func(w http.ResponseWriter, r *http.Request) {
			s.fedMu.RLock()
			h := s.invHandler
			s.fedMu.RUnlock()
			if h != nil {
				h(w, r)
				return
			}
			s.serveInvariants(w, r)
		})
		mux.HandleFunc("/federation/", func(w http.ResponseWriter, r *http.Request) {
			s.fedMu.RLock()
			h := s.fedHandler
			s.fedMu.RUnlock()
			if h == nil {
				http.NotFound(w, r)
				return
			}
			h.ServeHTTP(w, r)
		})
	}, log)
	if err != nil {
		cancel()
		return nil, err
	}
	s.Switch = sw
	s.Switches = []*node.Node{sw}
	// The world's address is the address of this switch, and the switch
	// has the API of a jetway node: it books, it takes an order, it sends
	// a stored message again, and it exports its records. Those are the
	// operator's. With the token set, the node refuses each change and
	// each read of its records without the operator's key. The console's
	// page reads under /switch/ (frontRoutes).
	if sw.API != nil {
		sw.API.AdminToken = s.linkSecret
	}
	if err := sw.Start(ctx); err != nil {
		s.Stop()
		return nil, err
	}
	for k := 1; k < nSwitches; k++ {
		other, err := buildSwitch(ctx, m, opts, k, nSwitches, sw.Addr("link-net"), nil, log)
		if err != nil {
			s.Stop()
			return nil, err
		}
		if err := other.Start(ctx); err != nil {
			s.Stop()
			return nil, err
		}
		s.Switches = append(s.Switches, other)
	}
	// The Eye watches the switch's message stream: every message in the world
	// crosses it, so its bus is the fabric firehose.
	go s.tapBus(ctx, sw.Bus, func(ev gateway.Event) {
		if ev.Type == gateway.EvMessage {
			if p, ok := ev.Data.(map[string]any); ok {
				s.Eye.OnMessage(p)
				s.Stats.OnMessage(p)
			}
		}
	})
	s.Fleet.Add(ctx, "1X", "the switch", fleet.KindSwitch, "typeb", "", "", 0, sw.Store, sw.Bus)
	s.Fleet.LivePeers = sw.LivePeers
	s.Fleet.LinkControl = s.LinkControl
	if opts.Console != "" {
		s.consoleDone = make(chan struct{})
		go func() {
			defer close(s.consoleDone)
			if err := sw.Serve(ctx, 10*time.Second); err != nil && ctx.Err() == nil {
				log.Error("switch console stopped", "err", err)
			}
		}()
	}
	return s, nil
}

// lobbyEvery and scoresEvery are how often the lobby refresher and the
// score sampler read the world's tables. A test shortens them.
var lobbyEvery, scoresEvery = 10 * time.Second, 30 * time.Second

// startReaders starts the 2 loops that read the world's tables on a
// timer: the lobby refresher, and the score sampler that feeds the flight
// recorder. A boot calls it when its tables are in place.
//
// Until 1 January 2027 bootBase started the 2 loops, and Boot and the
// boot of a region put their carriers into s.Tenants after bootBase. A
// boot that took longer than a timer had a loop read that map while the
// boot wrote it: the first read came after 10 seconds, and a world of 432
// carriers boots for minutes. The race detector found it in a test whose
// boot took more than 30 seconds on a machine with other work.
func (s *Sim) startReaders(ctx context.Context) {
	s.readersAt = len(s.Tenants)
	go s.lobby.run(ctx, lobbyEvery)
	go s.airlineSrv.RecordScores(ctx, scoresEvery)
}

func Boot(ctx context.Context, m *world.Manifest, opts Options) (*Sim, error) {
	if err := couponsOption(opts); err != nil {
		return nil, err
	}
	// A schedule changes when the world starts: the services the carriers
	// ordered that have come due are flown from here on.
	// The regional flights move first: a service that a carrier ordered
	// takes a number that the carrier's flights do not have.
	if err := foldRegionals(m, opts); err != nil {
		return nil, err
	}
	if err := m.CheckClock(); err != nil {
		return nil, err
	}
	if opts.StateFile != "" {
		if b, err := os.ReadFile(opts.StateFile); err == nil {
			if n := GrowManifest(m, b); n > 0 && opts.Log != nil {
				opts.Log.Info("schedule grown from the carriers' orders", "flights", n)
			}
		}
	}
	// The seats of each flight are the seats of the cabins that its
	// carrier fits to its type, whatever the world's file has.
	if n := m.FitCabins(); n > 0 && opts.Log != nil {
		opts.Log.Info("seats of the schedule set from the cabins", "flights", n)
	}
	s, err := bootBase(ctx, m, opts, true)
	if err != nil {
		return nil, err
	}
	log := s.log
	ctx = s.ctx
	sw := s.Switch
	gdses := s.GDSes
	flights := s.timetables()

	capacity := opts.Capacity
	s.capacity = capacity
	partners := partnerAddresses(m.Carriers, flights)
	flightsByFrom := indexByFrom(flights)
	marketed, operators := codeshares(m.Carriers, flights)
	var distribution []string
	for _, g := range gdses {
		distribution = append(distribution, g.Address)
	}
	tenantMsgs := opts.TenantMaxMessages
	if tenantMsgs == 0 {
		tenantMsgs = opts.MaxMessages
	}
	tenantStore, err := s.tenantStores(ctx, opts, tenantMsgs)
	if err != nil {
		s.Stop()
		return nil, err
	}
	if err := s.startNetworks(ctx, 0, sw.Addr("link-net"), log); err != nil {
		s.Stop()
		return nil, err
	}
	if len(opts.PeerWorlds) > 0 {
		s.joinPeerWorlds(ctx, opts.PeerWorlds)
	}
	for _, c := range m.Carriers {
		if s.external[c.Designator] {
			continue // run by someone's own jetway node; see Options.External
		}
		tenantBus := gateway.NewBus(64)
		s.tapTenantRevenue(ctx, c.Designator, tenantBus)
		switchAddr := s.switchAddrFor(c)
		tenantMaxMsgs, tenantMaxRecs := opts.TenantMaxMessages, opts.TenantMaxRecords
		if tenantMaxMsgs == 0 {
			tenantMaxMsgs = opts.MaxMessages
		}
		if tenantMaxRecs == 0 {
			tenantMaxRecs = opts.MaxRecords
		}
		// A carrier whose day is filled holds a record for each party
		// before the day runs. A bound under that count dropped the first
		// flights' bookings while the last were written: with the default
		// of 20,000 a carrier of 2,000 flights kept the bookings of its
		// last 150. The bound is at least what the fill can write, with as
		// much again for the day's own sales.
		if opts.Fill > 0 && tenantMaxRecs > 0 {
			seats := 0
			for _, f := range flights[c.Designator] {
				seats += f.Seats
			}
			for _, f := range marketed[c.Designator] {
				seats += f.Seats
			}
			if need := 2*seats + tenantMaxRecs; need > tenantMaxRecs {
				tenantMaxRecs = need
			}
		}
		t, err := host.Start(ctx, c, flights[c.Designator], host.Options{
			Coupons:               couponsFor(opts),
			SwitchAddr:            switchAddr,
			LinkToken:             linkToken(linkSecretOf(opts), c.Designator),
			DayPos:                func() float64 { return s.posOf(c.Designator, time.Now()) },
			ClockRuns:             func() bool { return s.clock == nil || s.clock.Warp() > 0 },
			PartnerRoom:           s.partnerRoom,
			Taxi:                  s.taxi,
			Tariff:                s.tariff,
			Miles:                 s.tariff.Miles,
			ChannelCost:           s.channelCost,
			WatchAddress:          s.watcher(),
			DistributionAddresses: distribution,
			PartnerAddresses:      partners[c.Designator],
			Interline:             interlineFor(c.Designator, partners, m.Carriers, flightsByFrom),
			Marketed:              marketed[c.Designator],
			OperatorAddresses:     operators[c.Designator],
			Border:                govPeer(0),
			CountryOf:             s.countryOf,
			Brands:                s.ladderFor,
			Loyalty:               s.loyal.Load(),
			Capacity:              capacity,
			BookingDate:           s.dateOf(c.Designator),
			Strategy:              s.strategyOfLeg,
			CabinStrategy:         s.cabinStrategyOfLeg,
			Rules:                 s.rulesOfLeg,
			Networked:             s.networked,
			MaxMessages:           tenantMaxMsgs,
			MaxRecords:            tenantMaxRecs,
			AVSInterval:           opts.AVSInterval,
			InboundDelay:          s.inboundDelay,
			InboundCancelled:      s.inboundCancelled,
			DayOfWeek:             func(date time.Time) (time.Weekday, bool) { return s.weekdayOf(c.Designator, date) },
			Connect:               s.connectTime,
			DepartureDelay:        s.departureDelay,
			DelayCodes:            s.delayCodes,
			Learned:               s.learned,
			Authorized:            s.authorized,
			MostAuthorized:        s.mostAuthorized,
			Shown:                 s.shown,
			RushDecision:          s.askRush,
			ICAO:                  s.icaoOf,
			Operators:             s.operators,
			Store:                 tenantStore(c.Designator),
			Bus:                   tenantBus,
			Log:                   log,
		})
		if err != nil {
			s.Stop()
			return nil, fmt.Errorf("start carrier %s: %w", c.Designator, err)
		}
		t.SetDay(s.dateOf(c.Designator))
		s.wireReaccommodation(t)
		who := c.Designator
		t.SetCabinPolicy(func() host.CabinPolicy { return s.cabinPolicyOf(who) })
		s.Tenants[c.Designator] = t
		s.Fleet.Add(ctx, c.Designator, c.Name, fleet.KindCarrier,
			c.Format, c.Transport, c.Hub, len(flights[c.Designator]), t.Store, tenantBus)
		s.mountConsole(c.Designator, tenantConsole(t, tenantBus, log.With("console", c.Designator)))
	}

	gdsStore, err := s.gdsStores(ctx, opts.GDSDSN, opts.MaxMessages)
	if err != nil {
		s.Stop()
		return nil, err
	}
	for i, g := range s.GDSes {
		if err := s.buildGDSNode(ctx, m, g,
			sw.Addr("link-net"), gdsStore, i == 0, log); err != nil {
			s.Stop()
			return nil, err
		}
		s.Fleet.Add(ctx, g.Designator, g.Name, fleet.KindGDS, "", "", "", 0, g.Store, nil)
		// The sweeper is what notices silence -- a request nobody answered, a
		// ticketing deadline that passed. Each distribution system runs its
		// own, because each holds its own records.
		sweeper := &queue.Sweeper{
			Records: g.Store, Queues: g.GW.Queues,
			Log: log.With("node", strings.ToLower(g.Designator)), Cancel: g.GW,
		}
		go sweeper.Run(ctx, 30*time.Second)
		s.irops = append(s.irops, s.startIROPS(ctx, g, opts.IROPSInterval, log.With("node", strings.ToLower(g.Designator))))
		s.mountConsole(g.Designator, &api.Server{
			Gateway: g.GW, Store: g.Store, Bus: g.Bus,
			Log: log.With("console", g.Designator), Console: true,
		})
	}
	s.GDS, s.GDSStore = s.GDSes[0].GW, s.GDSes[0].Store
	s.Fleet.Add(ctx, s.DSP.Name, "datalink provider", fleet.KindNetwork, "typeb", "", "", 0, s.DSP.Store, s.DSP.Bus)
	s.Fleet.Add(ctx, s.ANSP.Name, "air navigation services", fleet.KindNetwork, "aftn", "", "", 0, s.ANSP.Store, s.ANSP.Bus)

	wait := opts.LinkWait
	if wait <= 0 {
		wait = 30 * time.Second
	}
	if err := s.waitForLinks(ctx, len(m.Carriers)+len(s.GDSes)+2, wait); err != nil {
		s.Stop()
		return nil, err
	}

	s.Stats.Airborne = s.Eye.Airborne
	s.Stats.LinksUp = s.linksUp
	s.Stats.QueueDepths = func() map[string]int {
		out := map[string]int{}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, g := range s.GDSes {
			counts, err := g.Store.QueueCounts(ctx)
			if err != nil {
				continue
			}
			for q, n := range counts {
				out[q] += n
			}
		}
		return out
	}
	go s.Stats.Run(ctx.Done())
	if opts.LiveWeather {
		go s.liveWeather(ctx)
	}
	s.StartSettling(opts.SettleEvery)
	s.restoreState(ctx)
	s.startReaders(ctx)
	return s, nil
}

// stopWaitDefault is the longest time that Stop waits for the day's loop
// and for the desks at work.
const stopWaitDefault = 2 * time.Second

// Stop tears the world down. The day is written first, as it stands.
//
// Stop ends the day's loop, also one that flies with a context of its
// caller that has not ended, and it waits for the loop and for the desks
// at work before it closes the switches and the databases: they read and
// write the books. Until 1 January 2027 Stop returned at once. A loop with
// a context of its own flew on in a world that was stopped, and a fill or
// a desk that was at work met a database that was closed. The wait has a
// limit, and a line of the log says what did not end in it. The other
// goroutines of a world end when its context ends, within 50 ms of Stop on
// a machine with no other work, and Stop does not wait for them.
func (s *Sim) Stop() {
	s.stopDay()
	s.stopState()
	s.cancel()
	s.awaitStopped()
	if s.Airline != nil && s.Airline.Audit != nil {
		s.Airline.Audit.Close()
	}
	for _, sw := range s.Switches {
		sw.Close()
	}
	if s.tenantDB != nil {
		s.tenantDB.Close()
	}
	if s.gdsDB != nil {
		s.gdsDB.Close()
	}
}

// awaitStopped waits, when the context of the world has ended, until no
// day loop runs and no desk is at work, and for the limit of Stop at the
// most.
func (s *Sim) awaitStopped() {
	limit := s.stopWait
	if limit <= 0 {
		limit = stopWaitDefault
	}
	for wait := time.Now().Add(limit); s.loops.Load() > 0 || s.desksBusy.Load() > 0; time.Sleep(2 * time.Millisecond) {
		if time.Now().After(wait) {
			if s.log != nil {
				s.log.Warn("the world stops, and work that it started has not ended", "loops", s.loops.Load(), "desks", s.desksBusy.Load(), "waited", limit.String())
			}
			return
		}
	}
}

// gdsStores opens the distribution systems' shared database, when there
// is one, and hands out a node view per system with a bounded in-memory
// message log, the same shape the tenants take.
func (s *Sim) gdsStores(ctx context.Context, dsn string, maxMsgs int) (func(code string) store.Store, error) {
	if strings.HasPrefix(dsn, "$") {
		dsn = os.Getenv(strings.TrimPrefix(dsn, "$"))
	}
	if dsn == "" {
		return func(string) store.Store { return nil }, nil
	}
	pg, err := store.OpenPostgres(ctx, poolDSN(dsn))
	if err != nil {
		return nil, fmt.Errorf("gds database: %w", err)
	}
	pg.RetireGrace = time.Second
	if err := store.MigrateSchema(ctx, pg); err != nil {
		pg.Close()
		return nil, fmt.Errorf("gds database: migrate: %w", err)
	}
	s.gdsDB = pg
	return func(code string) store.Store {
		mem := store.NewMem()
		mem.MaxMessages = maxMsgs
		return store.Split{Messages: mem, Records: pg.Node(code)}
	}, nil
}

// poolDSN adds the pool settings a transaction-pooling proxy needs, unless
// the DSN already sets them.
func poolDSN(dsn string) string {
	for _, kv := range []string{"pool_max_conns=24", "default_query_exec_mode=cache_describe"} {
		key := strings.SplitN(kv, "=", 2)[0]
		if strings.Contains(dsn, key) {
			continue
		}
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		dsn += sep + kv
	}
	return dsn
}

// tenantStores opens the shared tenant database named by the options and
// returns a factory for one tenant's store: a node view of Postgres for the
// records, bounded memory for the message log. Without a DSN the factory
// returns nil and the tenant keeps everything in memory.
func (s *Sim) tenantStores(ctx context.Context, opts Options, maxMsgs int) (func(code string) store.Store, error) {
	dsn := opts.TenantDSN
	if strings.HasPrefix(dsn, "$") {
		dsn = os.Getenv(strings.TrimPrefix(dsn, "$"))
	}
	if dsn == "" {
		return func(string) store.Store { return nil }, nil
	}
	// One pool serves hundreds of tenants; the default of a handful of
	// connections would serialise them behind each other. And a managed
	// database is usually reached through a transaction-pooling proxy,
	// which cannot carry a cached prepared statement from one transaction
	// to the next, so statement descriptions are cached client-side and no statement is prepared on the server.
	pg, err := store.OpenPostgres(ctx, poolDSN(dsn))
	if err != nil {
		return nil, fmt.Errorf("tenant database: %w", err)
	}
	// A simulated day retires the moment it has flown: a record's
	// retirement day is its flight day, not three days on.
	pg.RetireGrace = time.Second
	if err := store.MigrateSchema(ctx, pg); err != nil {
		pg.Close()
		return nil, fmt.Errorf("tenant database: migrate: %w", err)
	}
	s.tenantDB = pg
	return func(code string) store.Store {
		mem := store.NewMem()
		mem.MaxMessages = maxMsgs
		return store.Split{Messages: mem, Records: pg.Node(code)}
	}, nil
}

// couponGrace is the longest that the end of a day waits for the answers
// to the coupon messages of its last doors, by the wall clock. The
// world's number: a message crosses 2 sockets and a switch, and an answer
// is back in less than a second on a machine that is not under load.
const couponGrace = 30 * time.Second

// awaitCoupons waits until each ticket control request that a node of
// this machine sent to a node of this machine has its response, and for
// limit at the most. It gives the requests that were still out, and has
// each node forget them.
//
// The carrier that flies a coupon of another carrier's document tells
// that carrier at the door, and the message can be on its way when the
// day ends. The day's books go after it. A carrier that is recording the
// word of a coupon when its record is taken away cannot record it: until
// 25 December 2026 the books went at once, and the carrier's gateway
// logged "could not record a coupon status change".
//
// The request is answered before the books go, and the books are not kept
// for it. The end of a day cannot know which records a message that is on
// its way will name, and the sender knows which of its requests have no
// answer. A coupon that was flown on the day is then flown in the
// document before a settlement or a billing reads the day.
//
// A party that is not on this machine is not waited for: nothing here
// takes its books away.
func (s *Sim) awaitCoupons(ctx context.Context, limit time.Duration) int {
	nodes := map[string]*gateway.Gateway{}
	for code, t := range s.Tenants {
		nodes[code] = t.Gateway
	}
	for _, g := range s.GDSes {
		nodes[g.Designator] = g.GW
	}
	out := func() int {
		n := 0
		for _, gw := range nodes {
			for party, k := range gw.TicketControlAwaited() {
				if _, here := nodes[party]; here {
					n += k
				}
			}
		}
		return n
	}
	left := out()
	for until := time.Now().Add(limit); left > 0 && time.Now().Before(until) && ctx.Err() == nil; left = out() {
		time.Sleep(10 * time.Millisecond)
	}
	for _, gw := range nodes {
		gw.ForgetTicketControl()
	}
	return left
}

// purgeTenants discards every tenant's records and messages older than a
// moment: the end of a simulated day, after which what was booked for it
// has flown or not, and the book of record starts the next day clean.
// Sequential and paced, because hundreds of deletes at once on the shared
// database is a stampede on the day's first departures.
//
// A world whose books go at a turn (booksGo) gives up each record of
// each carrier, whatever the dates of the record. A book in memory and a
// book in a database do the same. The world flies 1 date of the wire
// again and again. A booking for a later date of the wire is of a day
// that the world does not fly. In a world that writes its books again
// the new day's bookings have the locators of the day before, and in a
// world with the calendar each date is another day of the week.
func (s *Sim) purgeTenants(ctx context.Context, before time.Time) { s.purgeTenantsOf(ctx, before, nil) }

// purgeTenantsOf is purgeTenants for the books of some carriers: only has
// them, and nil is each book of the world. A purge for some carriers does
// not retire a day of the database, which has the days of each carrier,
// and does not purge the book of a distribution system.
func (s *Sim) purgeTenantsOf(ctx context.Context, before time.Time, only map[string]bool) {
	// whole is the records that went because their book goes whole. On a
	// database they are the records of other days: the day's partitions
	// have gone before.
	var msgs, recs, parts, whole int
	codes := make([]string, 0, len(s.Tenants))
	for code := range s.Tenants {
		if only == nil || only[code] {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	stores := map[string]store.Store{}
	for _, code := range codes {
		stores[code] = s.Tenants[code].Store
	}
	// The distribution systems' books go with the day too, when they are
	// on the database; in memory they are bounded and forget on their own.
	if s.gdsDB != nil && only == nil {
		for _, g := range s.GDSes {
			codes = append(codes, g.Designator)
			stores[g.Designator] = g.Store
		}
	}
	// On a database the day's records leave as partitions: one call per
	// database, whatever the cutoff, for the day the world flew. The
	// in-memory message logs are purged node by node as before.
	cutoff := s.utcDate().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	for _, db := range []*store.Postgres{s.tenantDB, s.gdsDB} {
		if db == nil || only != nil {
			continue
		}
		got, err := db.RetireBefore(ctx, cutoff)
		if err != nil {
			s.log.Warn("end-of-day retirement failed", "err", err)
			continue
		}
		parts += got.Partitions
		recs += got.Records
	}
	for _, code := range codes {
		if ctx.Err() != nil {
			return
		}
		book := stores[code]
		st := book
		if sp, ok := st.(store.Split); ok && (s.tenantDB != nil || s.gdsDB != nil) {
			st = sp.Messages // the records were retired above
		}
		got, err := st.Purge(ctx, before)
		if err != nil {
			s.log.Warn("end-of-day purge failed", "node", code, "err", err)
			continue
		}
		msgs += got.Messages
		recs += got.Records
		// A book that is written again for each day gives up each record
		// that is left. A purge by time leaves the bookings that were made
		// late. The bookings of the fill have the dates on which they were
		// made, and the day that the world sells is weeks after the wall
		// clock. A retirement by day leaves each record with a segment on
		// a later date. One is a passenger of a cancelled flight who was
		// moved to the flight of tomorrow, and one is a return on another
		// day. The next day's fill met its own locators in what was left.
		// On a database the store refused each batch that had one, and
		// the carrier's fill ended there. Until 30 December 2026 only a
		// book in memory gave up each record. The partitions of the day
		// are dropped above, so the store reads only what is left.
		if s.wholeBook(code) {
			if pr, ok := book.(store.Pruner); ok {
				got, err := pr.PruneRecords(ctx, func(*pnr.PNR) bool { return false })
				if err != nil {
					s.log.Warn("end-of-day purge failed", "node", code, "err", err)
				}
				recs += got.Records
				whole += got.Records
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.log.Info("end-of-day purge", "before", before.UTC().Format(time.RFC3339), "retired_through", cutoff.Format("2006-01-02"),
		"partitions", parts, "records", recs, "with_whole_books", whole, "messages", msgs)
}

// wholeBook says the end of a day takes each record of a node's book. It
// does in a world whose books go at a turn (booksGo). A carrier's book
// goes whole in memory and in a database. A distribution system's book
// goes whole in a database, where nothing else bounds it. Each of its
// records that the day's retirement left is of a booking that the
// carriers no longer have. In memory a distribution system's book has a
// bound and is not purged at all.
func (s *Sim) wholeBook(code string) bool {
	if !s.booksGo() {
		return false
	}
	if _, tenant := s.Tenants[code]; tenant {
		return true
	}
	return s.gdsDB != nil
}

// Warp is the sim clock's current rate.
func (s *Sim) Warp() int { return s.clock.Warp() }

// RunStats is the run log's line: what this machine's day has done.
func (s *Sim) RunStats() []any {
	out := []any{"movements", s.Movements.Load(),
		"departures", s.Departures.Load(), "report_failures", s.reportErrs.Load(),
		"pos", int(s.utcPos(time.Now())), "warp", s.clock.Warp()}
	// Only the machine that runs the switch has links to count; a region or
	// a distribution machine holds none of its own.
	if s.Switch != nil {
		out = append([]any{"links", len(s.Switch.LivePeers())}, out...)
	}
	return out
}

// marketedIndex maps marketing code + number + board to the operating
// carrier, for the legs sold under another carrier's code.
func marketedIndex(m *world.Manifest) map[string]string {
	out := map[string]string{}
	for _, f := range m.Flights {
		if f.Marketing != "" && f.Marketing != f.Carrier && f.MarketingNumber != "" {
			out[revenue.Key(f.Marketing, f.MarketingNumber, f.From)] = f.Carrier
		}
	}
	return out
}

// rebuildLedger counts every book on this machine into the revenue ledger:
// what each leg's priced records paid, from the carriers' books and the
// distribution systems' alike. The live sells add to it from here on.
func (s *Sim) rebuildLedger(ctx context.Context) {
	// A rebuilt ledger starts the tenant-side count over.
	s.ledgerSeen.Range(func(k, _ any) bool { s.ledgerSeen.Delete(k); return true })
	s.refundAsked.Range(func(k, _ any) bool { s.refundAsked.Delete(k); return true })
	s.delayFares.Range(func(k, _ any) bool { s.delayFares.Delete(k); return true })
	s.agencies.reset()
	started := time.Now()
	// A fill that has just run counted the carriers' books as it wrote
	// them; only the distribution systems' are left to read.
	filled := s.ledgerFilled.Swap(false)
	if !filled {
		s.Ledger.Reset()
	}
	epoch := s.Ledger.Epoch()
	wire := strings.ToUpper(s.utcDate().Format("02Jan"))
	books, legs, failed := 0, 0, 0
	// sold is the channel locators the carriers' books hold priced, so a
	// sale both the carrier and its distribution system hold counts once.
	sold := map[string]bool{}
	var slow []slowBook
	var coarse []store.LegRevenue
	count := func(code string, st store.Store, system bool) {
		books++
		// A store that can stream its records is counted record by
		// record, which is what gives each carrier its account: the fare
		// without the taxes, the channel, what the sale cost. One that
		// cannot gives each leg's total, taxes in, and no accounts.
		ex, ok := st.(store.Exporter)
		if _, mem := st.(*store.Mem); !ok || !mem {
			rows, err := st.RevenueByLeg(ctx, wire)
			if err != nil {
				failed++
				s.log.Warn("ledger rebuild failed", "node", code, "err", err)
				return
			}
			s.Ledger.Fill(rows)
			legs += len(rows)
			if ok {
				// The books are a database's: the aggregate is the answer
				// for now, and the count record by record follows behind.
				slow = append(slow, slowBook{code: code, ex: ex, system: system})
				coarse = append(coarse, rows...)
			}
			return
		}
		err := ex.ExportPNRs(ctx, func(r *pnr.PNR) error {
			if r.Status == pnr.StatusCancelled || r.Pricing == nil || r.Origin.Channel == "codeshare" {
				return nil
			}
			if system {
				if !sold[code+"/"+r.RecordLocator] {
					s.Ledger.Record(r)
				}
				return nil
			}
			for _, l := range r.Locators {
				sold[l.Owner+"/"+l.Value] = true
			}
			s.Ledger.Load(r)
			return nil
		})
		if err != nil {
			failed++
			s.log.Warn("ledger rebuild failed", "node", code, "err", err)
		}
	}
	if !filled {
		for code, t := range s.Tenants {
			st := t.Store
			if s.ledgerBook != nil {
				st = s.ledgerBook(st)
			}
			count(code, st, false)
		}
	}
	for _, g := range s.GDSes {
		count(g.Designator, g.Store, true)
	}
	s.log.Info("ledger rebuilt", "books", books, "legs", legs, "total_cents", s.Ledger.Total(), "failed", failed, "took", time.Since(started).Round(time.Millisecond).String())
	if len(slow) > 0 {
		go s.recountLedger(ctx, slow, coarse, started, epoch)
	}
}

// slowBook is a book kept in a database: read in one aggregate at boot,
// and counted record by record afterwards.
type slowBook struct {
	code   string
	ex     store.Exporter
	system bool
}

// recountLedger counts the database books record by record, as the
// in-memory books are counted at boot, and puts the result in the place
// of the aggregates. It gives each carrier its account back after a
// restart: the fares without the taxes, the channels, what the sales
// cost.
//
// The world sells while the count runs, and the ledger records each of
// those sales as it is made. The count must not add them again. A record
// made since a minute before the rebuild began is young: the count keeps
// it by its locator, and the ledger settles the two when it takes the
// count in (revenue.Ledger.Replace). A sale a distribution system on
// this machine made is recorded from that system's copy, so the
// carrier's young copy of it is left out here.
func (s *Sim) recountLedger(ctx context.Context, books []slowBook, coarse []store.LegRevenue, began time.Time, epoch int64) {
	started := time.Now()
	exact := revenue.New()
	exact.Resolve, exact.Wire, exact.Charge, exact.Sale = s.Ledger.Resolve, s.Ledger.Wire, s.Ledger.Charge, s.Ledger.Sale
	young := func(r *pnr.PNR) bool {
		return r.CreatedAt.After(began.Add(-time.Minute)) && r.CreatedAt.Before(time.Now().Add(time.Minute))
	}
	here := map[string]store.Store{}
	for _, g := range s.GDSes {
		here[g.Designator] = g.Store
	}
	// sells says a distribution system on this machine has the sale
	// priced in its own book. The ledger records such a sale from the
	// system's copy: now, or in a moment for a sale that is being made.
	// A young record whose system has no priced copy is not a sale in
	// the making, and nobody else counts it. Until 24 December 2026 the
	// count left out every young record that a system sold. The fill
	// gives its bookings times of creation on the days before the
	// flight, and some fall in the minutes of a count: at most hours of
	// a day a count lost 1 to 3 of 103,000 tickets.
	sells := func(r *pnr.PNR) bool {
		for _, l := range r.Locators {
			st := here[l.Owner]
			if st == nil {
				continue
			}
			if g, err := st.GetPNR(ctx, l.Value); err == nil && g != nil && g.Pricing != nil && g.Status != pnr.StatusCancelled {
				return true
			}
		}
		return false
	}
	// The carriers' books first: a sale a carrier holds priced is not
	// counted again from its distribution system's copy.
	sort.SliceStable(books, func(i, j int) bool { return !books[i].system && books[j].system })
	sold := map[string]bool{}
	records := 0
	for _, b := range books {
		err := b.ex.ExportPNRs(ctx, func(r *pnr.PNR) error {
			if r.Status == pnr.StatusCancelled || r.Pricing == nil || r.Origin.Channel == "codeshare" {
				return nil
			}
			if b.system {
				if !sold[b.code+"/"+r.RecordLocator] {
					exact.Record(r)
					records++
				}
				return nil
			}
			system := false
			for _, l := range r.Locators {
				if here[l.Owner] != nil {
					system = true
					if s.Ledger.Holds(l.Value) {
						return nil // recorded from the system's copy
					}
				}
			}
			switch {
			case young(r) && system && sells(r):
				return nil // the system's copy is the one that counts
			case young(r):
				exact.Record(r)
			default:
				exact.Load(r)
			}
			for _, l := range r.Locators {
				sold[l.Owner+"/"+l.Value] = true
			}
			records++
			return nil
		})
		if err != nil {
			// A count that stopped part way would replace a whole answer
			// with part of one: the aggregates stand.
			s.log.Warn("ledger recount failed; the aggregates stand", "node", b.code, "err", err)
			return
		}
	}
	if !s.Ledger.Replace(coarse, exact, epoch) {
		s.log.Info("ledger recount dropped: the books were counted again while it ran")
		return
	}
	s.scoreMu.Lock()
	s.scoreAt = time.Time{}
	s.scoreMu.Unlock()
	s.log.Info("ledger recounted record by record", "books", len(books), "records", records, "total_cents", s.Ledger.Total(), "took", time.Since(started).Round(time.Millisecond).String())
}

// rebuildInventories counts every tenant's book of record into its seat
// inventory, after a fill or a purge and at boot: what is sold is what the
// store says is sold.
func (s *Sim) rebuildInventories(ctx context.Context) { s.rebuildInventoriesOf(ctx, nil) }

// beginLoad closes the doors of some carriers while their books are
// written, and endLoad opens them when their counts have the books
// (host.Tenant.BeginLoad). only has the carriers, and nil is each carrier.
func (s *Sim) beginLoad(only map[string]bool) {
	for code, t := range s.Tenants {
		if only == nil || only[code] {
			t.BeginLoad()
		}
	}
}

func (s *Sim) endLoad(only map[string]bool) {
	for code, t := range s.Tenants {
		if only == nil || only[code] {
			t.EndLoad()
		}
	}
}

// rebuildInventoriesOf is rebuildInventories for some carriers: only has
// them, and nil is each carrier.
func (s *Sim) rebuildInventoriesOf(ctx context.Context, only map[string]bool) {
	started := time.Now()
	seats, failed := 0, 0
	for code, t := range s.Tenants {
		if ctx.Err() != nil {
			return
		}
		if only != nil && !only[code] {
			continue
		}
		n, err := t.RebuildInventory(ctx)
		if err != nil {
			failed++
			s.log.Warn("inventory rebuild failed", "carrier", code, "err", err)
			continue
		}
		seats += n
	}
	s.log.Info("inventories rebuilt", "carriers", len(s.Tenants), "seats_held", seats, "failed", failed, "took", time.Since(started).Round(time.Millisecond).String())
}

// keepsBooks reports whether a world that starts keeps the books that it
// finds: they hold the day that it flies. The books are of a date of the
// wire, and the world flies the same date each day. With the calendar the
// books of that date are of 1 day of the week, with its flights: the
// world keeps them when it continues a saved day, and writes them again
// when it does not know which day they are of.
func (s *Sim) keepsBooks(ctx context.Context) bool {
	return booksKept(s.refill, s.calendar, s.dayContinues) && s.dayFilled(ctx)
}

// booksKept says a world that finds the books of its date keeps them: the
// day is not new, and with the calendar the world continues a saved day.
func booksKept(refill, calendar, continues bool) bool {
	return !refill && (!calendar || continues)
}

// dayFilled reports whether the books already hold the flown day: the
// filler's records for it exist at the carrier with the most flights. A
// day interrupted mid-fill counts as filled and is finished by hand with a
// purge; that is rarer than a redeploy.
func (s *Sim) dayFilled(ctx context.Context) bool {
	var biggest *host.Tenant
	most := 0
	for code, t := range s.Tenants {
		if n := len(s.timetable(code)); n > most {
			biggest, most = t, n
		}
	}
	if biggest == nil {
		return false
	}
	wire := strings.ToUpper(s.utcDate().Format("02Jan"))
	rows, err := biggest.Store.SoldSeats(ctx, biggest.Carrier.Designator, wire)
	if err != nil {
		return false
	}
	seats := 0
	for _, r := range rows {
		seats += r.Seats
	}
	// More seats than the day's own selling could have put there by now.
	return seats > most*10
}

// fillDay writes the day's pre-sold bookings into this machine's tenants'
// books of record: the manifest's flights for the carriers run here, at
// the configured load factor, deterministically from the seed. See
// internal/fill for what a filled record is.
func (s *Sim) fillDay(ctx context.Context) { s.fillDayOf(ctx, nil) }

// fillDayOf is fillDay for the books of some carriers, when their
// operating day begins: only has them, and nil is each carrier, on the UTC
// day of the world. The carriers of only are in 1 day of the world.
func (s *Sim) fillDayOf(ctx context.Context, only map[string]bool) {
	if s.fill <= 0 || len(s.Tenants) == 0 {
		return
	}
	sub := s.part(s.flightsOn(s.calendarDay()))
	if only != nil {
		// A fill writes 1 date of the wire. The carriers of a world by the
		// local clock have the date at their hubs, which can be 2 dates.
		by := map[time.Time]map[string]bool{}
		for code := range only {
			date := s.dateOf(code)
			if by[date] == nil {
				by[date] = map[string]bool{}
			}
			by[date][code] = true
		}
		if len(by) > 1 {
			for _, some := range by {
				s.fillDayOf(ctx, some)
			}
			return
		}
		sub.Flights = s.flightsOfDay(only)
	}
	started := time.Now()
	sink := func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
		t, ok := s.Tenants[carrier]
		if !ok {
			return nil
		}
		if err := t.Store.LoadPNRs(ctx, recs, "fill"); err != nil {
			return err
		}
		pax := 0
		for _, r := range recs {
			pax += len(r.Passengers)
		}
		s.wrote(pax)
		// The pre-sold day's money, by leg and by carrier. A codeshare is
		// two records of one sale; the operator's copy carries the
		// marketing carrier's locator and is not counted again.
		for _, r := range recs {
			if r.Origin.Channel == "codeshare" {
				continue
			}
			s.Ledger.Load(r)
		}
		return nil
	}
	if only == nil {
		s.Ledger.Reset()
	}
	for code, t := range s.Tenants {
		if only != nil && !only[code] {
			continue
		}
		if only != nil {
			// The ledger has the days of the other carriers.
			s.Ledger.Drop(code)
		}
		// The upgrades of the day before are not today's.
		t.ResetUpgrades()
	}
	day := s.utcDay()
	opts := s.fillOptions(day)
	for code := range only {
		// The day and the date of the carriers whose day begins.
		day = s.dayOf(code)
		opts = s.fillOptionsOn(day, s.calendarDayOf(code))
		opts.Day = s.dateOf(code)
		break
	}
	if s.localClock() {
		// The bands of the load are by the clock of each airport.
		days := s.utcPlan().Days()
		opts.Hour = func(f world.Flight) int { return days.ClockAt(f.From, f.DepMin).Hour() }
		opts.Clock = func(f world.Flight) int {
			at := days.ClockAt(f.From, f.DepMin)
			return at.Hour()*60 + at.Minute()
		}
	}
	opts.Remembered = s.remembered(day)
	opts.Done = s.filled
	// What each flight's booking window did, for the revenue management
	// desk.
	s.rev.mu.Lock()
	if only == nil || s.rev.window == nil {
		s.rev.window = map[string]fill.Result{}
	}
	s.rev.mu.Unlock()
	opts.Each = func(f world.Flight, r fill.Result) {
		s.windowed(f, r)
		s.groupSeen(f, r)
		// A booking that was cancelled in the window has no record. The
		// fare that the carrier kept of it is revenue of the leg, and so
		// is what the miles of the leg's awards are in the accounts.
		s.Ledger.Keep(f.Carrier, f.Number, f.From, r.Kept)
		s.Ledger.Award(f.Carrier, f.Number, f.From, r.Loyalty.AwardRevenue)
		// The seats in front that the carrier sold before the day are
		// extras of the day.
		if t := s.Tenants[f.Carrier]; t != nil {
			for _, c := range r.Cabins {
				t.NoteExtras(extras.Upgrade, c.UpgradeCents, c.Upgrades)
			}
		}
	}
	// The carriers' books are written side by side. The sink writes one
	// carrier's records to that carrier's store, and the ledger and the
	// progress count have their own locks.
	opts.Workers = s.fillWorkers
	if opts.Workers == 0 {
		opts.Workers = -1
	}
	plan, err := fill.Day(ctx, sub, opts, sink)
	if err != nil {
		s.log.Error("filling the day failed", "err", err, "records_written", plan.Records)
		return
	}
	if s.rm != nil && !opts.Remembered && only == nil {
		// In a world by the local clock the records have a day when each
		// carrier has sold it: at the next 00:00 UTC (turnWorld).
		s.rm.SetDay(day)
		s.saveRevenueMemory()
	}
	s.remember(day, plan)
	// Each carrier's network prices for the day's windows, for the desk.
	for code, p := range plan.By {
		s.priced(code, p.Network)
	}
	s.rmBase.Store(&sync.Map{})
	if only == nil {
		s.ledgerFilled.Store(true)
	}
	s.log.Info("day filled", "load_factor", s.fill, "carriers", plan.Carriers, "flights", plan.Flights,
		"records", plan.Records, "passengers", plan.Passengers, "seats", plan.Seats,
		"connecting", plan.Connecting, "seats_overbooked", plan.Over, "took", time.Since(started).Round(time.Millisecond).String())
}

// flightRecords is the globe's drill-through: every booking any channel
// holds on a flight, straight from the stores. A plane on the map becomes
// the people on it in one click, which is the whole point of drawing it.
func (s *Sim) flightRecords(flight, board string) []eye.FlightRecord {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var out []eye.FlightRecord
	seen := map[string]bool{}
	add := func(fr eye.FlightRecord) bool {
		if fr.Locator == "" || seen[fr.Locator] {
			return len(out) < 200
		}
		seen[fr.Locator] = true
		out = append(out, fr)
		return len(out) < 200
	}
	// A number flies several legs a day; a booking rides this one only if
	// one of its segments boards here.
	onLeg := func(r *pnr.PNR) bool {
		if board == "" {
			return true
		}
		for _, sg := range r.Segments {
			if sg.Board == board && sg.Carrier+strings.TrimLeft(sg.FlightNum, "0") == flight[:2]+strings.TrimLeft(flight[2:], "0") {
				return true
			}
		}
		return false
	}
	// The carrier's own system is the book of record for its flight, and it
	// keeps every booking for the day. A distribution system's ledger is
	// bounded and turns over in minutes at real volume, so asking only the
	// GDSes said "no records" about flights that were full.
	if len(flight) >= 3 {
		if t, ok := s.Tenants[flight[:2]]; ok {
			// Ever on the flight, not only still on it: a cancelled flight's
			// panel is the list of who was booked and what became of them.
			recs, err := t.Store.FindPNRsEverOnFlight(ctx, flight, "", 400)
			if err == nil {
				for _, r := range recs {
					if !onLeg(r) {
						continue
					}
					fr := eye.FlightRecord{Locator: r.RecordLocator, Party: len(r.Passengers),
						Status: string(r.Status), GDS: t.Carrier.Designator, Fare: fareOf(r)}
					// Shown under the locator the passenger was given, which
					// is the selling channel's, when the record carries it.
					for _, l := range r.Locators {
						for _, g := range gdsSlots {
							if l.Owner == g.Designator && l.Value != "" {
								fr.Locator, fr.GDS = l.Value, l.Owner
							}
						}
					}
					if len(r.Passengers) > 0 {
						fr.Surname = r.Passengers[0].Surname
					}
					if !add(fr) {
						return out
					}
				}
			}
		}
	}
	for _, g := range s.GDSes {
		recs, err := g.Store.FindPNRsEverOnFlight(ctx, flight, "", 200)
		if err != nil {
			continue
		}
		for _, r := range recs {
			if !onLeg(r) {
				continue
			}
			fr := eye.FlightRecord{
				Locator: r.RecordLocator, Party: len(r.Passengers),
				Status: string(r.Status), GDS: g.Designator, Fare: fareOf(r),
			}
			if len(r.Passengers) > 0 {
				fr.Surname = r.Passengers[0].Surname
			}
			if !add(fr) {
				return out
			}
		}
	}
	s.fates(ctx, out)
	return out
}

// fareOf renders a record's price for the panel: total and the fare basis.
func fareOf(r *pnr.PNR) string {
	if r.Pricing == nil {
		return ""
	}
	basis := ""
	if len(r.Pricing.Passengers) > 0 && len(r.Pricing.Passengers[0].Bases) > 0 {
		basis = " · " + strings.Join(r.Pricing.Passengers[0].Bases, "/")
	}
	return fmt.Sprintf("%s %d.%02d%s", r.Pricing.Currency, r.Pricing.Total/100, r.Pricing.Total%100, basis)
}

// fates fills in what the selling channel did about each booking after the
// flight failed it: the latest note on its queue, or that it still waits.
// A distribution system on this machine answers for the locators it
// issued; the carrier's copies carry those locators too.
func (s *Sim) fates(ctx context.Context, recs []eye.FlightRecord) {
	byCode := map[string]*GDSNode{}
	for _, g := range s.GDSes {
		byCode[g.Designator] = g
	}
	for i := range recs {
		g, ok := byCode[recs[i].GDS]
		if !ok {
			continue
		}
		rec, err := g.Store.GetPNR(ctx, recs[i].Locator)
		if err != nil {
			continue
		}
		items, err := g.Store.ListQueue(ctx, store.QueueFilter{PNRID: rec.ID, IncludeWorked: true, Limit: 10})
		if err != nil || len(items) == 0 {
			continue
		}
		// The most recent thing that happened wins: a worked item's note
		// over an older pending one, a pending one over nothing.
		var latest *store.QueueItem
		for _, it := range items {
			if latest == nil || it.PlacedAt.After(latest.PlacedAt) {
				latest = it
			}
		}
		for _, it := range items {
			if it.WorkedAt != nil && (latest.WorkedAt == nil || it.WorkedAt.After(*latest.WorkedAt)) {
				latest = it
			}
		}
		if latest.WorkedAt != nil {
			recs[i].Queue = latest.Note
			if recs[i].Queue == "" {
				recs[i].Queue = "worked"
			}
		} else {
			recs[i].Queue = latest.Reason
			recs[i].Waiting = true
		}
	}
}

// simClock is the world's one adjustable timepiece: a position in the sim
// day that advances at warp sim-minutes per wall-minute, and can be re-paced
// or paused while the world runs. Changing the warp re-anchors the clock at
// its current position, so time never jumps -- it just starts passing at the
// new rate. Anchors are stored with their monotonic reading stripped: a
// suspended machine's monotonic clock freezes with it, and a thaw must jump
// the day forward the way the wall did.
type simClock struct {
	mu         sync.Mutex
	anchorWall time.Time
	anchorPos  float64 // sim minutes into the day at anchorWall
	warp       int
}

func newSimClock(warp int) *simClock {
	now := time.Now()
	// The boot anchor derives from absolute wall time, so every process --
	// and every restart -- agrees where today is.
	pos := math.Mod(float64(now.Unix())/60*float64(warp), dayMinutes)
	return &simClock{anchorWall: now.Round(0), anchorPos: pos, warp: warp}
}

// Pos returns sim minutes into the day at a wall instant.
func (c *simClock) Pos(now time.Time) float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.posLocked(now)
}

func (c *simClock) posLocked(now time.Time) float64 {
	elapsed := now.Round(0).Sub(c.anchorWall).Minutes()
	pos := math.Mod(c.anchorPos+elapsed*float64(c.warp), dayMinutes)
	if pos < 0 {
		pos += dayMinutes
	}
	return pos
}

// Warp returns the current rate.
func (c *simClock) Warp() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.warp
}

// SetWarp re-paces the day from this instant. Zero pauses it.
func (c *simClock) SetWarp(now time.Time, w int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.anchorPos = c.posLocked(now)
	c.anchorWall = now.Round(0)
	c.warp = w
}

// Sync sets the clock to a position and rate somebody else holds -- the
// core's, over federation -- from this instant. A world across machines has
// one clock, and it is the core's: every peer booted at its own default
// warp, anchored its own day from the wall, and drifted hours from the
// switch's before this existed.
func (c *simClock) Sync(now time.Time, pos float64, w int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.anchorPos = math.Mod(pos, dayMinutes)
	c.anchorWall = now.Round(0)
	c.warp = w
}

// SetWarp is the time control: how many sim minutes pass per wall minute.
// Zero pauses the day -- aircraft hold, departures wait -- while the
// reservations world keeps moving, because bookings do not stop when
// aircraft do. The ceiling keeps one tick's catch-up sane.
func (s *Sim) SetWarp(w int) error {
	if w < 0 || w > 600 {
		return fmt.Errorf("warp %d is outside 0..600", w)
	}
	// While the books are being written the clock stays held, and the
	// pace asked for is the one it takes up afterwards.
	// The pace is set under the hold's lock, as the hold sets it: a pace
	// set in the moment a hold began would else start the clock again
	// under the hold.
	s.hold.mu.Lock()
	defer s.hold.mu.Unlock()
	// A pace that the operator sets is the pace asked from here on: the
	// watch on the messages starts again from it (links.go).
	s.links.asked.Store(0)
	if s.hold.active {
		s.hold.state.Resume = w
		s.log.Info("chaos: warp set for the end of the hold", "warp", w)
		return nil
	}
	s.clock.SetWarp(time.Now(), w)
	s.log.Info("chaos: warp set", "warp", w)
	return nil
}

// SetFederationHandler installs the handler behind /federation/ on the
// switch console: the core's registry.
func (s *Sim) SetFederationHandler(h http.Handler) {
	s.fedMu.Lock()
	s.fedHandler = h
	s.fedMu.Unlock()
}

// settledIn reports whether a record in st has no segment still awaiting an
// answer.
func settledIn(ctx context.Context, st store.Store, locator string) (bool, error) {
	rec, err := st.GetPNR(ctx, locator)
	if err != nil {
		return false, err
	}
	for _, sg := range rec.Segments {
		if sg.Status == "HN" || sg.Status == "NN" {
			return false, nil
		}
	}
	return true, nil
}

// Book places one booking through the GDS and returns its locator.
func (s *Sim) Book(ctx context.Context, f world.Flight, class string, dayOffset int, surname string) (*gateway.BookResult, error) {
	date := s.dateOf(f.Carrier).AddDate(0, 0, dayOffset)
	return s.GDS.Book(ctx, &gateway.BookingRequest{
		Passengers: []gateway.BookingPassenger{{Surname: surname, Given: "SIM", Title: "MR"}},
		Segments: []gateway.BookingSegment{{
			Carrier: f.Carrier, FlightNum: f.Number, Class: class,
			Date:  strings.ToUpper(date.Format("02Jan")),
			Board: f.From, Off: f.To, Seats: 1,
		}},
		Agent: "wholesky", Channel: "sim",
	})
}

// Settled reports whether every air segment of a record has been answered.
func (s *Sim) Settled(ctx context.Context, locator string) (bool, error) {
	return settledIn(ctx, s.GDSStore, locator)
}

// fillAtStart writes the books of the day at the start of a world: 1 fill
// for each carrier in a world by the UTC clock, and 1 fill for the carriers
// of each operating day in a world by the local clock.
//
// A fill counts into the ledger each book that it writes. After the fill
// of each carrier the ledger that is rebuilt reads the books of the
// distribution systems and no book of a carrier (ledgerFilled). In a world
// by the local clock each carrier is in 1 of the sets of daysNow, so the
// same holds after the fills of the sets. Until 1 January 2027 only the
// fill of each carrier said so, and a world by the local clock read each
// book again at its start, with the clock held: 3.2 seconds for the
// 294,000 records of 6 carriers, and each record back from a database.
//
// That recount also lost money. A fill tells the ledger the fares that a
// carrier kept of bookings that were cancelled before the day, and the
// money of the awards: no record holds them (Ledger.Keep, Ledger.Award).
// A ledger that is made again from the books has not those sums. The
// first day of a world by the local clock had them not, and each later
// day had them: in a world of 2 carriers the kept fares were 3 in 100 of
// the money of the day.
func (s *Sim) fillAtStart(ctx context.Context) {
	if !s.localClock() {
		s.fillDay(ctx)
		return
	}
	for _, in := range s.daysNow() {
		s.fillDayOf(ctx, in)
	}
	s.ledgerFilled.Store(true)
}

// FlyDay walks the schedule and emits departures and arrivals as they come
// due, at warp sim-minutes per wall-minute.
//
// The day's position is anchored to wall-clock time, not to process start.
// The deployed demo suspends when nobody is watching, and a suspended
// process's monotonic clock freezes with it -- anchored to process start, the
// world spent its life stuck before dawn, thawing for a few seconds at a time
// and never reaching the first departure bank. Anchored to the wall clock,
// a thaw jumps the day to where it should be; the catch-up is clamped so the
// first tick replays the recent past rather than a whole frozen week.
func (s *Sim) FlyDay(ctx context.Context) {
	// The loop ends when the context of its caller ends, and when the
	// world stops: Stop waits for it (awaitStopped).
	s.loops.Add(1)
	defer s.loops.Add(-1)
	ctx, end := context.WithCancel(ctx)
	defer end()
	if s.ctx != nil {
		defer context.AfterFunc(s.ctx, end)()
	}
	pos := func(at time.Time) int { return int(s.utcPos(at)) }
	// The day the world flies is the day it sold: bookings are for the
	// selling date, so that is the date the name lists ask the stores about
	// and the date on every message. Flying the calendar day instead sent
	// the airport empty lists.
	day := s.utcDate()
	// The carriers' records are read by the kind of the day that is flown.
	if s.rm != nil {
		s.rm.SetKind(market.KindOfDay(s.calendarDay()))
	}
	// A filled world starts its day with the books loaded: whatever an
	// earlier run left is purged and the day's bookings written before the
	// first tick, so the first name lists out are the full ones.
	release := func() {}
	// The carriers sell nothing until their counts have their books: the
	// books that the world writes now, and the books that it keeps.
	s.beginLoad(nil)
	if s.fill > 0 {
		// A restart in the middle of a filled day keeps the day: the books
		// already hold it, and refilling would cost the first departures
		// their name lists while a million records were rewritten.
		if s.keepsBooks(ctx) {
			s.log.Info("day already filled; keeping the books", "date", day.Format("2006-01-02"))
			s.od.mu.Lock()
			rolled := s.od.rolledDown
			s.od.rolledDown = nil
			s.od.mu.Unlock()
			if len(rolled) > 0 {
				// The books that were kept have, for these carriers, the
				// day that ended while the world was down.
				release = s.holdClock("writing the books of the carriers whose day began while the world was down", len(rolled))
				s.purgeTenantsOf(ctx, time.Now(), rolled)
				s.fillDayOf(ctx, rolled)
			}
		} else {
			// The clock waits for the books (hold.go).
			release = s.holdClock("writing the bookings that the day's flights already hold", len(s.Tenants))
			s.purgeTenants(ctx, time.Now())
			s.burnIn(ctx)
			s.fillAtStart(ctx)
		}
	}
	s.rebuildInventories(ctx)
	s.endLoad(nil)
	if s.fill > 0 {
		// The groups that want space on tomorrow's flights ask today.
		// They ask when the counts have the books: until 31 December 2026
		// they asked before the count, and each group was answered
		// against a count of 0.
		s.askGroups(ctx, s.utcDay()+1)
	}
	s.holdFor("settling what was sold before the day")
	s.rebuildLedger(ctx)
	// The plan settles what was sold for the day: the advance sales the
	// agents ticketed, handed to each airline as its HOT before the day
	// flies, the way yesterday's sales reach an airline's accountants; and
	// the carriers bill each other for the codeshare coupons.
	s.Settle(ctx)
	s.Bill(ctx)
	s.setOverheads()
	// The loop says when it turns, and the world says when it does not
	// (behind.go). The clock is let go when the loop is about to turn,
	// and not when the books are in: the ledger, the settlement and the
	// billing above took 10 minutes on a large world under load, and a
	// clock that ran through them went past 2 midnights with no flights.
	s.loopTurned(time.Now())
	release()
	s.retellCancellations(ctx, day)
	prev := pos(time.Now()) // no replay of history on boot
	s.loopFrom.Store(int64(prev))
	sky := s.aloftAt(day, prev)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	go s.watchLoop(ctx)
	go s.watchLinks(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		cur := pos(time.Now())
		var ended bool
		if prev, ended = s.loopTurn(ctx, day, prev, cur, sky); ended {
			return
		}
		s.loopTurned(time.Now())
	}
}

// loopTurn is 1 turn of the loop of the day: what the world owes the
// minutes from prev to cur of the clock. It returns the minute to which
// the loop has flown, and whether the world has ended its day to take a
// schedule change.
func (s *Sim) loopTurn(ctx context.Context, day time.Time, prev, cur int, sky *skyState) (int, bool) {
	// The largest backlog one tick will replay after a pause.
	const maxCatchUp = 120
	switch {
	case steppedBack(prev, cur):
		// A step back is not midnight: a peer set this clock to the
		// core's, or the wall clock moved. Nothing is flown twice, and
		// the day is not closed in the middle of its afternoon.
		prev = cur
	case wrapped(prev, cur):
		// The day wrapped. Its last minutes are flown first: a tick
		// that crosses midnight would otherwise drop them. What has
		// not left or landed by midnight is carried into the morning
		// with the fate it had. Then the books close and the tenants'
		// books of record start the new day clean.
		s.loopAt("flying the last minutes of the day")
		s.flyFlights(ctx, day, prev, dayMinutes, sky)
		if s.localClock() {
			// A world by the local clock: the UTC day of the world
			// turns here, and each carrier's day at its own minute
			// (roll.go).
			s.turnWorld(ctx)
			prev = -1
			s.loopFrom.Store(-1)
			break
		}
		s.lastCall(ctx, day)
		sky.overnight(s, day)
		// The new day starts before its first minute, so that what is
		// due at 00:00 is in the first window.
		prev = -1
		s.loopFrom.Store(-1)
		if s.wrapDay(ctx) {
			return prev, true
		}
	}
	if cur-prev > maxCatchUp {
		prev = cur - maxCatchUp
	}
	s.loopAt("the day's weather, operations centres and labour")
	s.weatherIncidents(prev, cur)
	s.defectTick(ctx, prev, cur)
	s.advise(ctx, cur)
	s.nocTick(ctx, cur)
	s.recoveryTick(ctx, prev, cur)
	s.labourTick(ctx, prev, cur)
	// Four times a day the fares are filed: the desks see what moved
	// since the last filing and answer it.
	s.loopAt("the pricing desks")
	s.pricingTicks(ctx, prev, cur)
	s.loopAt("the flights due")
	// The carriers whose operating day begins in these minutes: the
	// loop flies each of them to the end of its day and turns it.
	prev = s.flyToRolls(ctx, day, prev, cur, sky)
	s.flyFlights(ctx, day, prev, cur, sky)
	if prev >= 0 && cur/60 != prev/60 {
		// Each hour the desks look at the aircraft that the day
		// leaves where their lines do not begin.
		s.desksOfTheHour(ctx)
	}
	return cur, false
}

// wrapped reports whether the clock went through midnight between 2
// readings: it fell by more than half a day. steppedBack reports a
// smaller fall, which is the clock being set and not a new day.
func wrapped(prev, cur int) bool     { return cur < prev && prev-cur > 12*60 }
func steppedBack(prev, cur int) bool { return cur < prev && prev-cur <= 12*60 }

// aloft is a flight that has left and has not landed, or one of
// yesterday's that leaves after midnight. due is a minute of the clock's
// day: when it lands, or when it leaves.
type aloft struct {
	t                  *host.Tenant
	f                  world.Flight
	reg                string
	due                int
	depDelay, arrDelay int
	// today says the flight is of the plan of the day that is flown.
	today bool
	// said says the carrier has sent the diversion message of a flight
	// that left its hold for its alternate (dispatch.go).
	said bool
}

// land gives a flight in the air the delay with which the plan now has it
// at its gate. A flight that has left keeps its fate in the plan, but for
// its wait for a gate: the plan gives an arrival that wait when the gates
// of its airport are known, and that can be after the flight left. A
// flight of the day before keeps the time that it has: the plan is of
// another day.
func (x *aloft) land(arrDelay int) {
	if x.today {
		x.due, x.arrDelay = x.f.ArrMin+arrDelay, arrDelay
	}
}

// skyState is what the day's loop keeps of the flights between their
// departure and their arrival. A flight lands because it left, and at the
// time its own day gave it, whatever the clock or the plan has done
// since: midnight, a new day's plan, a closed airport behind it.
type skyState struct {
	air  map[string]*aloft // left, not landed
	late map[string]*aloft // yesterday's, still to leave
	// gone is today's cancelled flights whose departure time has passed.
	// Nothing lands for them. due is the hour each would have landed,
	// when the airport lets its departure go.
	gone map[string]*aloft
}

// aloftAt is the flights in the air at a position of the day, for a
// world that starts in the middle of one: they land.
func (s *Sim) aloftAt(day time.Time, pos int) *skyState {
	sky := &skyState{air: map[string]*aloft{}, late: map[string]*aloft{}, gone: map[string]*aloft{}}
	for code, t := range s.Tenants {
		// The minute and the date of the carrier's own day.
		pos, day := s.minuteAt(code, pos), s.dayDate(code, day)
		yesterday := day.AddDate(0, 0, -1)
		for _, f := range s.timetable(code) {
			today := s.fliesOn(f, day)
			fate := s.fateOf(f)
			depDelay, arrDelay := s.flightDelays(f, day)
			d, a := f.DepMin+depDelay, f.ArrMin+arrDelay
			if today && fate.Cancelled && !s.External(code) {
				if d <= pos && a > pos {
					sky.gone[dayplan.Key(f)] = &aloft{t: t, f: f, due: a}
				}
				continue
			}
			switch {
			case today && d <= pos && a > pos:
				// A flight that left its hold for its alternate before this
				// minute has said so.
				sky.air[dayplan.Key(f)] = &aloft{t: t, f: f, reg: regOf(f), due: a, depDelay: depDelay, arrDelay: arrDelay, today: true, said: leftItsHold(fate, pos)}
			case d-dayMinutes <= pos && a-dayMinutes > pos && s.fliesOn(f, yesterday):
				// It left yesterday evening and lands this morning: it is
				// a flight of yesterday, and the schedule had it then.
				sky.air[dayplan.Key(f)] = &aloft{t: t, f: f, reg: regOf(f), due: a - dayMinutes, depDelay: depDelay, arrDelay: arrDelay}
			}
		}
	}
	return sky
}

// overnight carries the day that is ending into the morning. A flight in
// the air lands at its time on the new day's clock. A flight that its
// delay has pushed past midnight leaves then, with the delay it had: the
// new day's plan is for the new day's flights.
func (sky *skyState) overnight(s *Sim, day time.Time) { sky.overnightOf(s, day, nil) }

// overnightOf is overnight for the flights of some carriers: only has
// them, and nil is each carrier.
func (sky *skyState) overnightOf(s *Sim, day time.Time, only map[string]bool) {
	for _, x := range sky.air {
		if only != nil && !only[x.f.Carrier] {
			continue
		}
		x.due -= dayMinutes
		x.today = false
	}
	// A cancellation ends with its day: each carrier lets its cancelled
	// flights go when the day turns. The hour one of them would have
	// landed, if it is after midnight, belongs to no flight.
	if only == nil {
		sky.gone = map[string]*aloft{}
	}
	for key, x := range sky.gone {
		if only[x.f.Carrier] {
			delete(sky.gone, key)
		}
	}
	for code, t := range s.Tenants {
		if only != nil && !only[code] {
			continue
		}
		day := s.dayDate(code, day)
		for _, f := range s.flying(code) {
			if s.fateOf(f).Cancelled && !s.External(code) {
				continue
			}
			depDelay, arrDelay := s.flightDelays(f, day)
			if d := f.DepMin + depDelay; d > s.dayEnds(code) {
				sky.late[dayplan.Key(f)] = &aloft{t: t, f: f, reg: s.reg(f), due: d - dayMinutes, depDelay: depDelay, arrDelay: arrDelay}
			}
		}
	}
}

// regOf is the registration a flight's aircraft reports under.
func regOf(f world.Flight) string {
	if f.Tail != "" {
		return f.Tail
	}
	return fmt.Sprintf("SKY%03d", regHash(f)%1000)
}

// flyFlights runs what the flights owe the minutes from prev to cur: the
// cancellations announced, the slots given, each departure's ground
// story, and the departures and arrivals.
func (s *Sim) flyFlights(ctx context.Context, day time.Time, prev, cur int, sky *skyState) {
	// The airports of the day are worked again when the day has changed:
	// the queues for the runways follow the flights as they now leave.
	s.workAirports(ctx, cur)
	// The agencies whose minute has come tell their customers (agencies.go).
	s.agenciesAt(ctx, cur)
	// Yesterday's flights that leave after midnight.
	for key, x := range sky.late {
		if x.due <= s.minuteAt(x.f.Carrier, cur) {
			day := s.dayDate(x.f.Carrier, day)
			s.departure(ctx, x.t, x.f, day, x.reg, x.depDelay)
			x.due = x.f.ArrMin + x.arrDelay - dayMinutes
			sky.air[key] = x
			delete(sky.late, key)
		}
	}
	{
		for code, t := range s.Tenants {
			// A carrier someone's own node flies: the world still runs the
			// network side of its day -- the Network Manager's slot, the
			// aircraft's datalink reports, the towers -- and leaves the
			// carrier's own story (name lists, check-in, the door, the
			// cancellation it announces) to the node.
			external := s.External(code)
			// The minutes of the carrier's own day: a carrier that is in
			// the day before has them 1,440 later, and its day begins at
			// its own minute.
			prev, cur := s.windowOf(code, prev, cur)
			begins, day := s.dayBegins(code), s.dayDate(code, day)
			local := s.localClock()
			if !external {
				// The parties of cancelled flights that were not told, and
				// are at the airport by now, answer (host/notices.go).
				t.AtTheAirport(cur)
				s.flyFerries(ctx, t, code, day, prev, cur)
			}
			for _, f := range s.timetable(code) {
				// A flight of the schedule is 2 flights in a turn of the
				// loop: the flight of today, and the flight of tomorrow.
				// A flight that leaves in the first hours of a day has
				// its first steps on the evening before, and those are
				// of tomorrow's flight: they run when the schedule has
				// the flight tomorrow.
				today, next := s.fliesOn(f, day), s.fliesOn(f, day.AddDate(0, 0, 1))
				if !today && !next {
					continue
				}
				// mine says a step at a minute from the flight's own
				// midnight is of a flight that flies: a minute before
				// the midnight is on this evening, for tomorrow.
				//
				// In a world by the local clock no step is on the evening
				// before. The book of a carrier's day is written when the
				// day begins. A step that the timetable has before that
				// minute is of today's flight, and it is done when the
				// day begins (roll.go, openEarly).
				mine := func(at int) bool {
					if at < begins && !local {
						return next
					}
					return today
				}
				// stepAt is the minute of the loop for a step that the
				// timetable has at a minute of the flight's day.
				stepAt := func(at int) int {
					if local {
						return max(at, begins)
					}
					return wrapFrom(begins, at)
				}
				fate := s.fateOf(f)
				if !today {
					// The plan of today has the flight as off, with the
					// fate of a cancelled flight. Tomorrow's flight is
					// not cancelled: the plan of tomorrow has its fate.
					fate = dayplan.Flight{}
				}
				reg := s.reg(f)
				depDelay, arrDelay := s.flightDelays(f, day)
				closed := s.isClosed(f.From, f.To)
				if d := f.DepMin + depDelay; today && closed && !external && !fate.Cancelled && d > prev && d <= cur {
					// A flight that comes due at a closed airport does
					// not leave, so it is cancelled now. The closure's
					// own cancellations go out one flight at a time and
					// stop if the airport opens again. A flight they
					// had not reached was passed over here: it did not
					// leave and it was not cancelled.
					at := f.From
					if !s.closedAt(at) {
						at = f.To
					}
					reason := "airport " + at + " closed"
					s.flightPlan(f).Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, reason, "B" })
					fate = s.fateOf(f)
				}
				cancelled := fate.Cancelled
				// announceAfter says the flight's cancellation is announced
				// when its desks have been asked, in this turn.
				announceAfter := false
				// The ground story of a departure, at the hours it really
				// happens: reservations sends the airport the name list,
				// the counter fills in waves, the amendments follow, the
				// counter closes, the gate boards, the sortation system
				// reports the hold, and the door closes. The events due
				// this tick run in order in one goroutine: at high warp
				// several fall in one tick, and a door that closed before
				// the counter opened would be a different story.
				if cancelled && !external {
					// The record says this one never went. The airport
					// hears it two hours out, after the counter opened;
					// nothing departs or arrives, and the manifest is let
					// go at the hour it would have landed. This is done
					// for a flight at a closed airport too: skipped
					// there, its cancellation was never let go.
					//
					// A flight that the day cancels later than that is
					// announced at once: a crew that times out an hour
					// before departure, a world that starts after the
					// moment. Left unannounced it kept its flight plan,
					// its checked-in passengers and its slots.
					//
					// A flight that waits on the ground can be cancelled
					// after its own time: it waited for a positioned crew,
					// and the flight that the crew rode was cancelled. It
					// is announced at once too, when its time came while
					// this loop ran. Left alone it was neither flown nor
					// closed for sale, and its passengers were not let go.
					// A flight that this loop flew is not announced,
					// whatever the plan is told of it afterwards.
					//
					// The desks are asked about a cancelled flight 150
					// minutes before it, and a desk can get the flight back:
					// it positions a crew, or ferries the aircraft. A turn
					// of more than 30 minutes has the question and the
					// announcement in it. The announcement then follows the
					// question, in the flight's own ground story below. The
					// 2 once ran side by side, and a flight could be
					// announced cancelled while its desk got it back.
					_, asking := s.deciding.Load(dayplan.Key(f))
					if _, done := s.announced.Load(dayplan.Key(f)); !done && !asking && !fate.Left {
						at, due := f.DepMin-cancelledBefore, f.DepMin+depDelay
						if w := stepAt(at); (w > prev && w <= cur) || (at <= prev && (prev < due || due >= int(s.loopFrom.Load()))) {
							if w := stepAt(f.DepMin - deskBefore); w > prev && w <= cur {
								announceAfter = true
							} else {
								go s.announceCancellation(ctx, t, f, day, fate.Reason)
							}
							if due <= prev {
								if _, ok := sky.gone[dayplan.Key(f)]; !ok {
									sky.gone[dayplan.Key(f)] = &aloft{t: t, f: f, due: max(f.ArrMin+arrDelay, cur+30)}
								}
							}
						}
					}
					// The hour it would have landed is counted from
					// the departure that did not happen. Taken as a
					// minute of the day, 01:00 for a flight due out at
					// 23:00 came 20 hours before the cancellation and
					// never after it.
					if d := f.DepMin + depDelay; d > prev && d <= cur {
						sky.gone[dayplan.Key(f)] = &aloft{t: t, f: f, due: f.ArrMin + arrDelay}
					}
				}
				if closed {
					continue
				}
				// Flow management: two hours before off-block the Network
				// Manager gives a regulated flight its slot. A flight to the
				// United States has the time of the command centre's
				// program, and a flight of a required reroute has its
				// route: see flow.go.
				if w := stepAt(f.DepMin - slotBefore); !cancelled && mine(f.DepMin-slotBefore) && w > prev && w <= cur {
					switch {
					case fate.Program != "":
						go s.askEDCT(ctx, f, fate)
					case fate.CTOT > 0 && s.ANSP != nil:
						go func(f world.Flight, fate dayplan.Flight) {
							if err := s.ANSP.Slot(ctx, s.carriers[f.Carrier], f, day, fate); err != nil {
								s.log.Debug("slot not sent", "flight", f.Carrier+f.Number, "err", err)
								return
							}
							s.askSlot(ctx, t, f, fate)
						}(f, fate)
					case fate.Route > 0:
						go s.askRoute(ctx, f)
					}
				}
				if external && !cancelled {
					// The node keeps the carrier's side of the day; where its
					// seat gave the world its URL, the world keeps the hours.
					for _, step := range []struct {
						before int
						name   string
					}{{180, "pnl"}, {45, "run"}} {
						w := f.DepMin - step.before
						if !mine(w) {
							continue
						}
						if w < begins {
							w = stepAt(w)
						}
						if w > prev && w <= cur && s.NodeURL(code) != "" {
							go func(f world.Flight, step string) {
								if err := s.driveExternal(ctx, f, day, step); err != nil {
									s.log.Debug("external node did not take the step", "flight", f.Carrier+f.Number, "step", step, "err", err)
								}
							}(f, step.name)
						}
					}
				}
				var due []groundEvent
				// A flight that was put back has its timetable from the
				// time that it then had. The steps whose time had come ran
				// when it was put back (reinstate.go).
				back := s.reinstatedOf(f)
				for _, g := range groundEvents {
					if external || (cancelled && g.before < cancelledBefore) {
						continue
					}
					w := f.DepMin - g.before
					if back != nil {
						if w = back.due(f, g); w <= back.at {
							continue
						}
					}
					w += s.groundLater(f, w, prev)
					if !mine(w) {
						continue
					}
					if w < begins {
						if local {
							// The airport had this step when the carrier's
							// day began (roll.go, openEarly).
							continue
						}
						// A departure in the first hours after midnight
						// opens its counter the evening before. Left
						// negative, these windows never came and the
						// flights before 03:00 flew with no ground story.
						w += dayMinutes
					}
					if w > prev && w <= cur {
						due = append(due, g)
					}
				}
				if len(due) > 0 || announceAfter {
					done := s.deskAtWork(f.Carrier)
					go func(f world.Flight, due []groundEvent, announce bool) {
						defer done()
						for _, g := range due {
							err := g.do(ctx, s, t, f, day)
							if err == nil || errors.Is(err, dcs.ErrFlightNotFound) {
								// Not under control: the flight's list went out
								// before this process started. Nothing to say.
								continue
							}
							s.log.Debug(g.what+" failed", "flight", f.Carrier+f.Number, "err", err)
						}
						if !announce {
							return
						}
						// The desks have answered. A flight that is still
						// cancelled is announced now; one that a desk is
						// still asked about, by another question, waits
						// for the next turn.
						if _, asking := s.deciding.Load(dayplan.Key(f)); asking {
							return
						}
						if now := s.fateOf(f); now.Cancelled {
							s.announceCancellation(ctx, t, f, day, now.Reason)
						}
					}(f, due, announceAfter)
				}
				if cancelled && !external {
					continue
				}
				// A flight that is off today does not leave: the plan
				// holds it, and does not let it depart.
				if d := f.DepMin + depDelay; d > prev && d <= cur {
					if !s.flightPlan(f).Depart(f, cur) {
						// The plan changed while this turn ran: the flight
						// is cancelled, or waits. The next turn takes it
						// as the plan then has it.
						continue
					}
					s.departure(ctx, t, f, day, reg, depDelay)
					sky.air[dayplan.Key(f)] = &aloft{t: t, f: f, reg: reg, due: f.ArrMin + arrDelay, depDelay: depDelay, arrDelay: arrDelay, today: true}
				}
				if f.Actual != nil && f.Actual.Diverted && f.Actual.DivertedTo != "" {
					// The record says the aircraft landed somewhere else
					// first. Seven tenths of the way there is where a
					// diversion is usually decided; the record does not say.
					if w := f.DepMin + depDelay + f.BlockMin*7/10; w > prev && w <= cur {
						go s.recordedDiversion(ctx, t, f, day, reg)
					}
				}
			}
		}
	}
	// What left lands, when its time comes. A flight to an airport that
	// takes no landing holds on the fuel of its release, and then flies to
	// its alternate: its carrier sends the diversion message at the minute
	// at which it leaves its hold, and the flight lands at the other
	// airport (dispatch.go). The plan has no other airport for a flight of
	// the day before, and for a flight whose schedule has none: when a
	// person has closed its airport, its departure control record is let
	// go, and nothing arrives at the closed field.
	for key, x := range sky.air {
		// The minute and the date of the flight's carrier.
		cur, day := s.minuteAt(x.f.Carrier, cur), s.dayDate(x.f.Carrier, day)
		fate := s.fateOf(x.f)
		x.land(fate.ArrDelay)
		if !x.said && leftItsHold(fate, cur) {
			x.said = true
			s.diversion(ctx, x.t, x.f, day, x.reg, fate.Divert, day.Add(time.Duration(x.f.ArrMin+fate.ArrDelay)*time.Minute))
		}
		if x.due > cur {
			continue
		}
		if alt := fate.Divert; alt != "" {
			// A night rule closed its airport to it, or the airport takes
			// no landing.
			s.landedElsewhere(ctx, x.t, x.f, day, x.reg, alt, x.said)
		} else if s.closedAt(x.f.To) {
			x.t.Forget(ctx, x.f, day)
		} else {
			s.arrival(ctx, x.t, x.f, day, x.reg, x.arrDelay)
		}
		delete(sky.air, key)
	}
	// A cancelled flight is let go at the hour it would have landed. It
	// stays closed for sale until the day ends.
	for key, x := range sky.gone {
		if x.due <= s.minuteAt(x.f.Carrier, cur) {
			// A flight that was put back since is not let go: it flies,
			// and its departure control record is the one of its new time.
			if s.fateOf(x.f).Cancelled {
				x.t.ForgetCancelled(ctx, x.f, s.dayDate(x.f.Carrier, day))
			}
			delete(sky.gone, key)
		}
	}
}

// closedAt reports whether one airport is closed.
func (s *Sim) closedAt(iata string) bool {
	s.closedMu.Lock()
	defer s.closedMu.Unlock()
	return s.closed[iata]
}

// sellingDate is the day the world sells and flies: the recorded day on a
// replay, thirty days out on a synthetic one.
func sellingDate(m *world.Manifest) time.Time { return world.SellingDate(m) }

// day is the date this world sells and flies: the day and month asked
// for, as the next such date, or else the manifest's own. Much of what a
// day draws is drawn from its date (who comes for a flight, which
// aircraft goes technical), so a world that names its day has the same
// draws each time it runs.
func (o Options) day(m *world.Manifest) time.Time {
	day := o.Day
	if day.IsZero() && m.Replay == nil {
		day = defaultDay
	}
	if !day.IsZero() {
		if d, err := pnr.ResolveDate(strings.ToUpper(day.Format("02Jan")), time.Now().UTC()); err == nil {
			return d
		}
	}
	return sellingDate(m)
}

// dayNamed refuses a day that a world names and cannot fly today. A
// message has a day and a month and no year, and the gateway reads it as
// a date from 14 days back to 350 days ahead (pnr.ResolveDate). So a day
// and a month of the last 14 days is a date that is past, and a day and a
// month of the 1 or 2 dates after the 350 days, as 18 December is on 1
// January, is no date of a booking. The world flies a date from today on.
//
// Until 1 January 2027 a world that named a day of the first kind flew a
// date that was past, and a world that named a day of the second kind
// flew the day 30 days out and said nothing.
func (o Options) dayNamed(m *world.Manifest, now time.Time) error {
	if o.Day.IsZero() || m.Replay != nil {
		return nil
	}
	return canFly(o.Day, now)
}

// canFly says whether a world can fly a day and a month from a day on: a
// message of that day can name it, and the date is not before that day.
func canFly(day, now time.Time) error {
	d, err := pnr.ResolveDate(strings.ToUpper(day.Format("02Jan")), now)
	if err != nil {
		return fmt.Errorf("the world cannot fly %s today: a message names a date from 14 days back to 350 days ahead, and that day and month is neither", day.Format("2 January"))
	}
	if d.Before(now.Truncate(24 * time.Hour)) {
		return fmt.Errorf("the world cannot fly %s today: a message reads that day and month as %s, which is past", day.Format("2 January"), d.Format("2 January 2006"))
	}
	return nil
}

// defaultDay names the day of every synthetic world that does not name
// its own. It is zero outside the tests, which set it to run the whole
// suite on a date of their choosing.
var defaultDay time.Time

// slotBefore is when the Network Manager issues a regulated flight its
// slot: two hours before off-block, the manual's SIT1.
const slotBefore = 120

// flightDelays is what the day will do to a flight: the plan's fate --
// the record's delays on a replay, the model's with its slots, late
// aircraft and crews on a synthetic day -- or, before the plan exists,
// the record or the model alone.
func (s *Sim) flightDelays(f world.Flight, day time.Time) (dep, arr int) {
	if s.planned() {
		if pf, ok := s.flightPlan(f).Lookup(f); ok {
			return pf.DepDelay, pf.ArrDelay
		}
	}
	if d, a, ok := f.RecordedDelay(); ok {
		return d, a
	}
	return s.drawOf()(f, day)
}

// SetNodeURL remembers where an external carrier's node answers HTTP; ""
// forgets it. With one, the world drives the node's ground story on the
// timetable its own tenants keep: the name list three hours out, the
// counter, the door and the load at forty-five minutes.
func (s *Sim) SetNodeURL(code, url string) {
	s.externalMu.Lock()
	defer s.externalMu.Unlock()
	if s.nodeURL == nil {
		s.nodeURL = map[string]string{}
	}
	code = strings.ToUpper(code)
	if url == "" {
		delete(s.nodeURL, code)
		go s.saveState()
		return
	}
	s.nodeURL[code] = strings.TrimRight(url, "/")
	go s.saveState()
}

// NodeURL is an external carrier's node, if its seat gave one.
func (s *Sim) NodeURL(code string) string {
	s.externalMu.RLock()
	defer s.externalMu.RUnlock()
	return s.nodeURL[strings.ToUpper(code)]
}

// driveExternal asks an external carrier's node to run one step of its
// ground story: "pnl" sends the name list, "run" does the rest.
func (s *Sim) driveExternal(ctx context.Context, f world.Flight, day time.Time, step string) error {
	u := s.NodeURL(f.Carrier)
	if u == "" {
		return nil
	}
	client := s.strangerClient(30 * time.Second)
	path := fmt.Sprintf("%s/api/ops/flight/%s%s/%s/%s/%s", u, f.Carrier, f.Number, strings.ToUpper(day.Format("02Jan")), f.From, step)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("node answered %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// serveNode is POST /carrier/{XX}/node: the seat naming its node's URL.
func (s *Sim) serveNode(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(r.PathValue("carrier"))
	if _, local := s.Tenants[code]; !local && s.ConsoleProxy != nil {
		if s.ConsoleProxy(w, r, code) {
			return
		}
	}
	token := r.Header.Get("X-Seat-Token")
	w.Header().Set("Content-Type", "application/json")
	if s.Airline == nil || !s.Airline.Authorised(code, token) {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]string{"error": "take the seat first; naming a node needs its token"}) //nolint:errcheck
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "malformed request"}) //nolint:errcheck
		return
	}
	if req.URL != "" {
		// The world will call this URL on the timetable: it has to be
		// somewhere the internet reaches, not this machine's own network.
		u, err := s.checkedURL(r.Context(), req.URL)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": "the node's URL was refused: " + err.Error()}) //nolint:errcheck
			return
		}
		req.URL = u
	}
	was := s.nodeURLOf(code)
	s.SetNodeURL(code, req.URL)
	if s.Airline != nil {
		s.Airline.AuditSeat(code, token, "node", was, req.URL, "", nil)
		s.Airline.Emit(code, "seat", code+"'s node is at "+req.URL+"; the world keeps its ground story's hours", nil)
	}
	json.NewEncoder(w).Encode(map[string]string{"ok": "node registered", "url": req.URL}) //nolint:errcheck
}

// runsCarrier says this machine hosts the carrier's tenant.
func (s *Sim) runsCarrier(code string) bool {
	_, ok := s.Tenants[strings.ToUpper(code)]
	return ok
}

// proxyCarrier forwards a seat's request to the machine that runs the
// carrier, when this one federates; false when nobody does. A carrier of
// a joined world is run by a stranger, and its answer is sent under this
// world's own headers (proxyWorld). A carrier of this world on another
// machine of the deployment is run by a region, whose answer is passed on
// as it is (proxyPass). The code of the carrier decides which, before
// any answer is read.
func (s *Sim) proxyCarrier(w http.ResponseWriter, r *http.Request, code string) bool {
	if u := s.worldURLOf(code); u != "" {
		return s.proxyWorld(w, r, strings.TrimRight(u, "/"))
	}
	if s.ConsoleProxy == nil {
		return false
	}
	return s.ConsoleProxy(w, r, code)
}

// External says whether a carrier is run by someone's own node now:
// flagged at boot, or claimed since.
func (s *Sim) External(code string) bool {
	s.externalMu.RLock()
	defer s.externalMu.RUnlock()
	return s.external[strings.ToUpper(code)]
}

// Externals is every carrier run by someone's own node.
func (s *Sim) Externals() []string {
	s.externalMu.RLock()
	defer s.externalMu.RUnlock()
	var out []string
	for c := range s.external {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// rememberSwitch keeps what a region learned from the core's welcome, for
// the start packs it hands out and the tokens it asks the core to set.
func (s *Sim) rememberSwitch(code, internal, public, coreURL string) {
	s.externalMu.Lock()
	defer s.externalMu.Unlock()
	if s.switchOf == nil {
		s.switchOf = map[string]string{}
	}
	s.switchOf[strings.ToUpper(code)] = internal
	if public != "" {
		s.publicSwitch = public
	}
	s.coreURL = coreURL
}

// setToken makes every switch demand (or stop demanding) a carrier's
// token: this machine's switches directly, the core's over HTTP when the
// switches are elsewhere.
func (s *Sim) setToken(code, token string) {
	for _, sw := range s.Switches {
		sw.SetPeerToken(code, s.switchToken(code, token))
	}
	s.externalMu.RLock()
	core := s.coreURL
	s.externalMu.RUnlock()
	if len(s.Switches) == 0 && core != "" {
		body, _ := json.Marshal(map[string]string{"carrier": code, "token": token})
		client := &http.Client{Timeout: 5 * time.Second}
		if resp, err := s.fedPost(client, core+"/federation/token", body); err == nil {
			resp.Body.Close()
		} else {
			s.log.Warn("the core did not take the token", "carrier", code, "err", err)
		}
	}
}

// switchToken is the token that a switch asks of a hello in a carrier's
// name: the token of the claim, or with no claim the token of the
// world's own tenant. The link listener refuses a name that has no
// token. A carrier that is given back gets the tenant's token again.
func (s *Sim) switchToken(code, claim string) string {
	if claim != "" {
		return claim
	}
	return linkToken(s.linkSecret, code)
}

// packToken is the link token in a carrier's start pack: the token of
// its claim. A carrier that the world was started without (-external)
// has no claim, and its token is the token of its name.
func (s *Sim) packToken(code string) string {
	s.externalMu.RLock()
	defer s.externalMu.RUnlock()
	return s.switchToken(code, s.claimToken[code])
}

// newClaimToken makes the link token of 1 claim: 128 bits from the
// system's source, as 32 characters.
func newClaimToken() string {
	b := make([]byte, 16)
	rand.Read(b) //nolint:errcheck
	return hex.EncodeToString(b)
}

// Claim hands a carrier this world runs to someone's own node: the tenant
// is severed from the switch and stops being driven, every switch demands
// the claim's token on the hello from now on, and the start pack comes
// back. The seat that holds the carrier is the one that may claim it.
//
// The token is the claim's own. The token of the carrier's name is the
// token of the world's own tenant, and no pack has it: a person who had
// a claim before would hold the link of the tenant and of each later
// claim. A claim of a carrier that is claimed already keeps its token.
func (s *Sim) Claim(code string) (*StartPack, error) { return s.claimWith(code, "") }

// claimWith is Claim with the token that the state file kept for the
// claim. With no token it makes one.
func (s *Sim) claimWith(code, token string) (*StartPack, error) {
	code = strings.ToUpper(code)
	t, ok := s.Tenants[code]
	if !ok {
		if s.External(code) {
			// No claim: the pack of this carrier is the operator's
			// (servePack).
			return nil, fmt.Errorf("this world was started without %s: its start pack is the operator's, at GET /carrier/%s/pack with the operator's key", code, code)
		}
		return nil, fmt.Errorf("this machine does not run %s", code)
	}
	s.externalMu.Lock()
	if token == "" {
		token = s.claimToken[code]
	}
	if token == "" {
		token = newClaimToken()
	}
	fresh := s.claimToken[code] != token
	s.external[code] = true
	s.claimToken[code] = token
	s.externalMu.Unlock()
	t.Sever()
	if fresh {
		s.setToken(code, token)
	}
	s.saveState()
	if s.Airline != nil {
		s.Airline.Emit(code, "seat", code+" handed to an external node: the tenant is severed, the switch wants the token", nil)
	}
	return s.Pack(code)
}

// Unclaim gives a claimed carrier back to the world: the token is cleared,
// the tenant dials the switch again and the day drives it as before.
func (s *Sim) Unclaim(code string) error {
	code = strings.ToUpper(code)
	t, ok := s.Tenants[code]
	if !ok {
		return fmt.Errorf("%s has no tenant on this machine to give it back to", code)
	}
	s.externalMu.Lock()
	delete(s.external, code)
	delete(s.claimToken, code)
	s.externalMu.Unlock()
	s.setToken(code, "")
	t.Restore()
	s.saveState()
	if s.Airline != nil {
		s.Airline.Emit(code, "seat", code+" taken back by the world: the tenant is dialling the switch again", nil)
	}
	return nil
}

// isExternal says a carrier is run by someone's own node, not a tenant.
func isExternal(opts Options, designator string) bool {
	for _, d := range opts.External {
		if strings.EqualFold(strings.TrimSpace(d), designator) {
			return true
		}
	}
	return false
}

// processSecret is the per-process link secret when none was configured,
// so the switch and the start pack agree on the tokens.
var processSecret = func() string {
	b := make([]byte, 16)
	rand.Read(b) //nolint:errcheck
	return hex.EncodeToString(b)
}()

func linkSecretOf(opts Options) string {
	if opts.LinkSecret != "" {
		return opts.LinkSecret
	}
	return processSecret
}

// linkToken is a carrier's shared secret for its link: an HMAC of the
// designator under the world's secret, so every machine derives the same.
func linkToken(secret, designator string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strings.ToUpper(designator)))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// StartPack is what a player's own jetway node needs to fly one of the
// world's carriers: the node's configuration, the carrier's schedule as an
// SSIM file, and the notes that go with them.
type StartPack struct {
	Carrier    string   `json:"carrier"`
	Name       string   `json:"name"`
	Hub        string   `json:"hub"`
	Switch     string   `json:"switch"`
	Token      string   `json:"token"`
	Flights    int      `json:"flights"`
	ConfigYAML string   `json:"config_yaml"`
	SSIM       string   `json:"ssim"`
	Notes      []string `json:"notes"`
}

// Pack builds the start pack for an external carrier.
func (s *Sim) Pack(designator string) (*StartPack, error) {
	code := strings.ToUpper(designator)
	c, ok := s.carriers[code]
	if !ok {
		return nil, fmt.Errorf("no carrier %s in this world", code)
	}
	if !s.External(code) {
		return nil, fmt.Errorf("%s is run by this world; claim it (POST /carrier/%s/claim with the seat's token) or boot with -external %s", code, code, code)
	}
	// The node dials the carrier's home switch: the one that accepts its
	// link and routes its traffic.
	home := 0
	if len(s.Switches) > 1 {
		home = homeSwitch(code, len(s.Switches))
	}
	switchAddr := ""
	if pub := strings.Split(s.publicSwitch, ","); len(pub) > home && strings.TrimSpace(pub[home]) != "" {
		switchAddr = strings.TrimSpace(pub[home])
	} else if pub[0] != "" {
		switchAddr = strings.TrimSpace(pub[0])
	} else if home < len(s.Switches) && s.Switches[home] != nil {
		switchAddr = s.Switches[home].Addr("link-net")
	} else if s.Switch != nil {
		switchAddr = s.Switch.Addr("link-net")
	} else {
		s.externalMu.RLock()
		switchAddr = s.switchOf[code]
		s.externalMu.RUnlock()
	}
	firstDesignator, firstTTY := switchIdentity(home, s.worldCode)
	cfg := config.Default()
	cfg.Identity = config.Identity{Designator: code, TTYAddress: c.TTYAddress, Name: c.Name}
	cfg.Store = config.Store{Backend: "mem"}
	cfg.Spool.Enabled = false
	cfg.Demo.Carriers = false
	cfg.HTTP.Addr = ":8080"
	cfg.HTTP.Console = true
	cfg.Ingress = nil
	// The node's link to the switch is a relay: the replies of each other
	// carrier and the words of the distribution systems come down it.
	cfg.Peers = []config.Peer{{Name: firstDesignator, Carrier: firstDesignator, TTYAddress: firstTTY, Format: "typeb", SpeaksFor: host.RelayLink(),
		Token: s.packToken(code), Egress: config.Egress{Type: "link_dial", Addr: switchAddr, Role: "carrier"}}}
	for _, g := range s.GDSes {
		cfg.Peers = append(cfg.Peers, config.Peer{Name: g.Designator, Carrier: g.Designator, TTYAddress: g.Address, Format: "typeb", Egress: config.Egress{Type: "via", Via: firstDesignator}})
	}
	// The operations desk: the schedule beside the configuration, movements
	// to the distribution systems and the world's watcher, the way the
	// world's own tenants file theirs.
	movementsTo := []string{s.watcher()}
	for _, g := range s.GDSes {
		if g.Address != s.watcher() {
			movementsTo = append(movementsTo, g.Address)
		}
	}
	cfg.Ops = config.Ops{Schedule: strings.ToLower(code) + ".ssim", Via: firstDesignator, MovementsTo: movementsTo, AccountingCode: s.accountingCode(code)}
	cfg.Peers = append(cfg.Peers,
		config.Peer{Name: dspPeer(0), TTYAddress: dspAddress(0), Format: "typeb", Egress: config.Egress{Type: "via", Via: firstDesignator}},
		config.Peer{Name: atcPeer(0), TTYAddress: atcAddress(0), Format: "aftn", Egress: config.Egress{Type: "via", Via: firstDesignator}},
		config.Peer{Name: govPeer(0), Carrier: govPeer(0), TTYAddress: govAddress(0), Format: "edifact", Egress: config.Egress{Type: "via", Via: firstDesignator}})
	y, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	sub := s.part(s.timetable(code))
	sub.Airports, sub.Carriers = s.Manifest.Airports, []world.Carrier{c}
	var ssim bytes.Buffer
	if err := world.WriteSSIM(&ssim, sub, s.dateOf(designator)); err != nil {
		return nil, err
	}
	return &StartPack{Carrier: code, Name: c.Name, Hub: c.Hub, Switch: switchAddr, Token: s.packToken(code), Flights: len(s.timetable(code)),
		ConfigYAML: string(y), SSIM: ssim.String(), Notes: []string{
			"Save the YAML as carrier.yaml and the SSIM as " + strings.ToLower(code) + ".ssim beside it, then: jetwayd -config carrier.yaml. The node dials the world's switch with link_dial and the token; the world's distribution systems sell into your inventory over the same link.",
			"The ops block makes your node a carrier: departure control opens your flights from your own name lists, the aircraft's OOOI reports from the world's datalink become the MVTs the globe draws, the towers' and the Network Manager's messages are filed. The ground story -- sending the PNL, checking in, closing the door -- is yours to drive from the console or the API.",
			"The schedule is the SSIM file; load it into whatever you run, or read it with jetway's pkg/ssim.",
			"The token is the token of this claim. It holds until the carrier is given back to the world, and a later claim has another.",
			"Would rather watch than work the counter? POST /carrier/" + code + "/node {\"url\": \"http://your-node:8080\"} with the seat's token and the world keeps your ground story's hours: the name list three hours out, the counter, the door and the load at forty-five minutes.",
		}}, nil
}

// serveClaim is POST /carrier/{XX}/claim and /unclaim: the seat that holds
// the carrier hands it to its own node, or gives it back. Where this
// machine does not run the carrier the request is forwarded to the one
// that does.
func (s *Sim) serveClaim(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(r.PathValue("carrier"))
	// The machine that runs the tenant holds the seat and answers; a
	// core forwards, claimed or not. A world booted -external has no tenant
	// anywhere and no proxy, and answers itself.
	if _, local := s.Tenants[code]; !local && s.ConsoleProxy != nil {
		if s.ConsoleProxy(w, r, code) {
			return
		}
	}
	token := r.Header.Get("X-Seat-Token")
	if token == "" {
		token = r.URL.Query().Get("token")
	}
	w.Header().Set("Content-Type", "application/json")
	if s.Airline == nil || !s.Airline.Authorised(code, token) {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]string{"error": "take the seat first; claiming needs its token"}) //nolint:errcheck
		return
	}
	if strings.HasSuffix(r.URL.Path, "/unclaim") {
		err := s.Unclaim(code)
		s.Airline.AuditSeat(code, token, "unclaim", "the holder's own node", "the world", "", err)
		if err != nil {
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()}) //nolint:errcheck
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"ok": "the world flies " + code + " again"}) //nolint:errcheck
		return
	}
	pack, err := s.Claim(code)
	s.Airline.AuditSeat(code, token, "claim", "the world", "the holder's own node", "", err)
	if err != nil {
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()}) //nolint:errcheck
		return
	}
	json.NewEncoder(w).Encode(pack) //nolint:errcheck
}

// servePack is GET /carrier/{XX}/pack: the start pack of a carrier that a
// node of its holder runs. The pack has the link token, and a hello with
// that token takes the carrier's link. It is for the holder of the seat,
// with the seat's own token, and for the operator. Before, it answered
// each request.
func (s *Sim) servePack(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(r.PathValue("carrier"))
	if !s.secretOK(r) {
		// The seat is on the machine that runs the carrier.
		if _, local := s.Tenants[code]; !local && s.ConsoleProxy != nil {
			if s.ConsoleProxy(w, r, code) {
				return
			}
		}
		// A carrier that the world was started without (-external) has no
		// claim. Its token is the token of its name, for the life of the
		// link secret, and a person who held its seat 1 time would keep
		// it. Its pack is the operator's, who gives it to the person who
		// runs the carrier.
		_, tenant := s.Tenants[code]
		if !tenant || s.Airline == nil || !s.Airline.Authorised(code, r.Header.Get("X-Seat-Token")) {
			reason := "the start pack of " + code + " has its link token: it needs the token of the seat, in X-Seat-Token, or the operator's key, in " + secretHeader
			if !tenant && s.External(code) {
				reason = "this world was started without " + code + ", and the start pack of such a carrier is the operator's: it needs the operator's key, in " + secretHeader
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]string{"error": reason}) //nolint:errcheck
			return
		}
	}
	pack, err := s.Pack(code)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()}) //nolint:errcheck
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(pack) //nolint:errcheck
}

// tapTenantRevenue feeds the revenue ledger from a carrier's own book.
// A sale the carrier made on its own system is in no other book, and is
// counted here wherever the carrier runs. A sale a distribution system
// made is counted from that system's copy when one runs on this machine,
// so the two never double; on a machine that runs none, a region, the
// carrier's priced copy is the only copy there is and is counted here.
func (s *Sim) tapTenantRevenue(ctx context.Context, carrier string, bus *gateway.Bus) {
	go s.tapBus(ctx, bus, func(ev gateway.Event) {
		if ev.Type != gateway.EvPNR {
			return
		}
		p, ok := ev.Data.(map[string]any)
		if !ok {
			return
		}
		rec, ok := p["record"].(*pnr.PNR)
		if !ok || rec == nil || rec.Pricing == nil || rec.Origin.Channel == "codeshare" {
			return
		}
		own := rec.Origin.Party == carrier && len(rec.Locators) == 0
		if len(s.GDSes) > 0 && !own {
			return
		}
		if rec.Status == pnr.StatusCancelled {
			// A passenger who asked for the money back after a cancellation
			// has the refund on the scorecard, and the fare stays where it
			// was counted. Taken out here too, the fare was lost twice.
			if _, asked := s.refundAsked.Load(rec.RecordLocator); asked {
				return
			}
			s.Ledger.Reverse(rec.RecordLocator)
			return
		}
		if couponTaken(rec) {
			// Another carrier flies a coupon of this record and has told
			// this one: the record was sold before the passenger came to
			// the airport, and its fare is counted. The fill counts a
			// booking with no word here, and this is then the first that
			// is heard of it: it is not a sale, now or when the coupon is
			// open again.
			s.ledgerSeen.Store(rec.RecordLocator, true)
			return
		}
		// The carrier's copy is priced when the fare reaches it, which
		// may be a version or two after the sell; count each record the
		// first time it is seen priced.
		if _, seen := s.ledgerSeen.LoadOrStore(rec.RecordLocator, true); !seen {
			s.Ledger.Record(rec)
			if own {
				s.Eye.OnBooking()
				s.Stats.OnBooking()
				s.Stats.OnRevenue(rec.Pricing.Total)
			}
		}
	})
}

// couponsFor is when the carriers of a world change the coupons: the
// choice of the options, and with no choice each step for books in memory
// and the door for books in a database. A write at each step is 3 to 4
// writes for each booking of a flight where the door has 1, and each is 2
// round trips to the database. On 25 December 2026 a day of 1 carrier with
// its books in Postgres on the same machine was flown with each choice.
// The writes at each step added 79 % to the time of the ground timetable,
// and the writes at the door 23 %. docs/run-a-carrier.md has the measure.
func couponsFor(opts Options) string {
	if opts.Coupons == "" && opts.TenantDSN != "" {
		return host.CouponsAtTheDoor
	}
	return opts.Coupons
}

// couponsOption says the option for the coupons is 1 of the choices, or
// is not set.
func couponsOption(opts Options) error {
	if opts.Coupons == "" {
		return nil
	}
	for _, mode := range host.CouponModes() {
		if mode == opts.Coupons {
			return nil
		}
	}
	return fmt.Errorf("no such choice for the coupons %q: %s", opts.Coupons, strings.Join(host.CouponModes(), ", "))
}

// couponTaken says a record has a coupon that a departure control has
// taken: at an interim status, as under airport control or checked in, or
// flown.
func couponTaken(rec *pnr.PNR) bool {
	for _, tk := range rec.Tickets {
		for _, c := range tk.Coupons {
			if c.Status.Class() == pnr.ClassInterim || c.Status == pnr.CouponFlown {
				return true
			}
		}
	}
	return false
}

// serveDayPlan is the day's weather, regulations and fate in numbers.
func (s *Sim) serveDayPlan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if !s.planned() {
		w.Write([]byte("{}")) //nolint:errcheck
		return
	}
	cells, regs, sum := s.utcPlan().Picture()
	json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
		"day": s.utcPlan().Day, "replay": s.utcPlan().Replay, "summary": sum,
		"weather": cells, "regulations": regs,
	})
}

// crewFrom says which flight the crew of a flight comes off, when the crew
// changes aircraft for it: the flight, its aircraft and when it is in.
// It is "" for a flight whose crew is on the aircraft already.
func (s *Sim) crewFrom(f world.Flight) string {
	if !s.planned() || s.Manifest == nil {
		return ""
	}
	from, ok := s.flightPlan(f).CrewChange(s.Manifest, f)
	if !ok {
		return ""
	}
	name := fmt.Sprintf("%s%s on %s", from.Carrier, strings.TrimLeft(from.Number, "0"), s.flightPlan(from).Aircraft(from))
	switch fate := s.fateOf(from); {
	case fate.Cancelled:
		return name + ", which is cancelled"
	case fate.Divert != "":
		return name + ", which lands at " + fate.Divert
	default:
		return name + ", in at " + hhmm(from.ArrMin+fate.ArrDelay)
	}
}

// fateLines are the panel's lines for a flight's fate: the delay in its
// parts, and the crew. from is the flight that the crew comes off when it
// changes aircraft for this one (crewFrom), and "" when it does not.
//
// A duty has the name of the aircraft of its first leg. A crew that has
// changed aircraft is in a duty of another aircraft than the flight's, and
// the line names that aircraft.
//
// Where the 2 crews that were to change aircraft each kept its own
// (dayplan.Flight.Kept), the line says so, with the flight that the crew
// that was to take this aircraft comes off, and why it did not take it.
func fateLines(f dayplan.Flight, from string) (delay, crew string) {
	var parts []string
	if f.Own > 0 {
		parts = append(parts, fmt.Sprintf("carrier %dm", f.Own))
	}
	if f.ATFM > 0 {
		parts = append(parts, fmt.Sprintf("slot %dm (%s)", f.ATFM, f.Regulation))
	}
	if f.LateAircraft > 0 {
		parts = append(parts, fmt.Sprintf("late aircraft %dm", f.LateAircraft))
	}
	if f.Fix > 0 {
		parts = append(parts, fmt.Sprintf("work on a defect at the gate %dm", f.Fix))
	}
	if f.LateCrew > 0 {
		parts = append(parts, fmt.Sprintf("late crew from another aircraft %dm", f.LateCrew))
	}
	if f.Reserve {
		parts = append(parts, fmt.Sprintf("reserve crew callout %dm", dayplan.ReserveCall))
	}
	if f.Hold > 0 {
		parts = append(parts, fmt.Sprintf("held at the gate for the runway %dm", f.Hold))
	}
	switch {
	case f.DeIced > 1:
		parts = append(parts, fmt.Sprintf("de-icing %dm, %d times", f.DeIce, f.DeIced))
	case f.DeIce > 0 && f.DeIced == 0:
		parts = append(parts, fmt.Sprintf("held for de-icing %dm, and not de-iced: the snow ended", f.DeIce))
	case f.DeIce > 0:
		parts = append(parts, fmt.Sprintf("de-icing %dm", f.DeIce))
	}
	if f.DeIceHold > 0 && f.DeIced > 0 {
		parts[len(parts)-1] += fmt.Sprintf(", of them %dm held at the gate by your policy", f.DeIceHold)
	}
	if f.Curfew > 0 {
		parts = append(parts, fmt.Sprintf("held for the night rule of %s %dm", f.CurfewAt, f.Curfew))
	}
	if f.Stand > 0 {
		parts = append(parts, fmt.Sprintf("leaves from a remote stand %dm: a tug has its aircraft off the gate at %s", f.Stand, hhmm(f.TowAt)))
	}
	if len(parts) > 0 {
		delay = fmt.Sprintf("%dm: %s", f.DepDelay, strings.Join(parts, " · "))
	}
	if f.Duty > 0 {
		crew = fmt.Sprintf("duty %d of the tail's day", f.Duty)
		if f.DutyTail != "" {
			crew = fmt.Sprintf("duty %d of the day of %s", f.Duty, f.DutyTail)
		}
		switch {
		case from == "":
		case f.Kept == dayplan.KeptAbsent:
			crew += " · its crew stayed with the aircraft: the crew that was to come off " + from + ", does not come"
		case f.Kept == dayplan.KeptLate:
			crew += fmt.Sprintf(" · its crew stayed with the aircraft: the crew that was to come off %s, is more than %d minutes late", from, dayplan.ReserveCall)
		case f.Kept != "":
			crew += " · its crew stayed with the aircraft: the crew that was to come off " + from + ", stayed with its own"
		default:
			crew += " · the crew comes off " + from
		}
		switch {
		case f.Cancelled && strings.HasPrefix(f.Reason, "crew"):
			crew += " · timed out, cancelled"
		case f.Reserve:
			crew += " · timed out, reserves called at the base"
		case f.Extended:
			crew += " · legal on the two-hour extension"
		default:
			crew += " · legal"
		}
	}
	return delay, crew
}

// airportLine is the panel's line for what the airports of the day do to
// a flight: its taxi times, its wait for the runway where that is longer
// than its schedule has, and its wait for a gate where it lands.
func (s *Sim) airportLine(f world.Flight, fate dayplan.Flight) string {
	if !s.planned() || fate.Cancelled {
		return ""
	}
	out, in := s.taxi(f)
	line := fmt.Sprintf("taxi %dm out at %s, %dm in at %s", out, f.From, in, f.To)
	if fate.Queue > 0 {
		line += fmt.Sprintf(" · waits %dm more than its schedule for the runway, and lands that much later", fate.Queue)
	}
	switch {
	case fate.Remote && fate.GateWait == 0:
		line += fmt.Sprintf(" · goes to a remote stand at %s with no wait", f.To)
	case fate.Remote:
		line += fmt.Sprintf(" · waits %dm for a gate at %s, and goes to a remote stand", fate.GateWait, f.To)
	case fate.GateWait > 0:
		line += fmt.Sprintf(" · waits %dm for a gate at %s", fate.GateWait, f.To)
	}
	if fate.Bus > 0 {
		line += fmt.Sprintf(", %dm from the terminal by bus", fate.Bus)
	}
	if fate.GateSize == dayplan.GateWide && dayplan.GateSizeOf(f.Equipment, f.Seats) != dayplan.GateWide {
		line += " · has a wide-body gate: no narrow-body gate was free"
	}
	if fate.Divert != "" {
		line += fmt.Sprintf(" · lands at %s: %s is closed for the night", fate.Divert, fate.CurfewAt)
	}
	return line
}

// cancelledBefore is when a recorded cancellation is announced: two hours
// before the scheduled departure, which is a typical notice and, unlike
// the record, a moment -- BTS says a flight was cancelled, not when.
const cancelledBefore = 120

// groundEvent is one step of a departure's ground story, at a number of
// minutes before scheduled departure.
type groundEvent struct {
	before int
	what   string
	do     func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error
}

// groundEvents is the timetable every departure follows. Check-in opens
// three hours out and closes at forty-five minutes; boarding runs from
// thirty; the door closes at ten.
// deskBefore is the minutes before a departure at which the crew desk and
// the operations desk are asked about a flight that the plan has
// cancelled.
const deskBefore = 150

// announceFrom is the delay, in minutes, from which a carrier tells
// distribution of it with a schedule message. A shorter delay is learned
// at the airport.
const announceFrom = 46

var groundEvents = []groundEvent{
	{180, "pnl", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.SendPNL(ctx, f, day)
	}},
	{170, "pnr push", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		// A state's PNR regime hears the records before departure and
		// again at the door; the international flight's first push goes
		// once the name list has.
		return t.PushPNRGOV(ctx, f, day)
	}},
	{deskBefore, "crew", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		// A crew the plan times out: the seat may call reserves before
		// the cancellation is announced at two hours.
		if fate := s.fateOf(f); fate.Cancelled && strings.HasPrefix(fate.Reason, "crew") {
			s.askCrew(ctx, f, fate)
		}
		// A leg whose aircraft is at another airport: the seat may ferry
		// the aircraft or swap it.
		if fate := s.fateOf(f); fate.NoAircraft() {
			s.askAircraft(ctx, f)
		}
		return nil
	}},
	{150, "check-in", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.CheckIn(ctx, f, day, 150)
	}},
	{125, "retime", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		// The day's delay is known to the record (or the hash) from the
		// start; the carrier learns it about two hours out, and announces
		// the ones long enough to matter: forty-six minutes and up.
		dep, arr := s.flightDelays(f, day)
		if dep < announceFrom {
			return nil
		}
		if !s.askRetime(ctx, f, dep, arr) {
			return nil
		}
		return t.Retime(ctx, f, day, dep, arr)
	}},
	{110, "aircraft substitution", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		// One flight in a hundred and fifty goes technical after check-in
		// has opened: a smaller aircraft takes it, the cabin is re-seated,
		// distribution hears the EQT.
		if aogHash(f.Carrier+f.Number+day.Format("0102"))%150 != 0 {
			return nil
		}
		return s.goneTechnical(ctx, t, f, day)
	}},
	{120, "check-in", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.CheckIn(ctx, f, day, 120)
	}},
	{90, "check-in", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.CheckIn(ctx, f, day, 90)
	}},
	{waitBefore, "connections", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		// The departure may wait for the passengers of a late inbound
		// flight. The events after this one then come later by the wait
		// (connections.go).
		return s.waitForConnections(ctx, t, f, day)
	}},
	{60, "flight plan", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		// The dispatch desk releases the flight, and operations file the
		// flight plan with its alternate (dispatch.go).
		return s.fileFlightPlan(ctx, t, f, day)
	}},
	{60, "adl", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.SendADL(ctx, f, day)
	}},
	{60, "check-in", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.CheckIn(ctx, f, day, 60)
	}},
	{46, "check-in", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.CheckIn(ctx, f, day, 46)
	}},
	{45, "close check-in", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.CloseCheckIn(ctx, f, day)
	}},
	{30, "boarding", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.Board(ctx, f, day, 30)
	}},
	{20, "boarding", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.Board(ctx, f, day, 20)
	}},
	{14, "boarding", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.Board(ctx, f, day, 14)
	}},
	{12, "bag report", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.ReportBags(ctx, f, day)
	}},
	{10, "close", func(ctx context.Context, s *Sim, t *host.Tenant, f world.Flight, day time.Time) error {
		return t.Close(ctx, f, day)
	}},
}

// Settle runs the settlement plan over the day the agents have sold: one
// HOT per airline from the distribution systems' ticketed records, each
// reconciled against the carrier's own book when this process runs the
// carrier. The result is kept for the instruments and served as files.
func (s *Sim) Settle(ctx context.Context) {
	if len(s.GDSes) == 0 && len(s.Tenants) == 0 {
		return // a core with neither books nor agents federates instead
	}
	agents, airlines := s.settleInputs()
	if s.plan.BSP == "" {
		s.plan = settle.Plan{BSP: "WSK", Country: "XX", Currency: "USD2", CommissionRate: 100}
	}
	s.settleRunMu.Lock()
	sum, err := s.plan.Run(ctx, s.utcDate(), agents, airlines)
	s.settleRunMu.Unlock()
	if err != nil {
		s.log.Warn("settlement failed", "err", err)
		return
	}
	// The numbers are kept; the files are not. Two hundred airlines' HOT
	// files were most of a region's memory, and a file is asked for
	// rarely: serveHOT builds the one it is asked for.
	for code, st := range sum.Statements {
		st.File = nil
		sum.Statements[code] = st
	}
	s.settleMu.Lock()
	s.settlement = sum
	s.settleMu.Unlock()
	s.log.Info("settled", "airlines", sum.Airlines, "transactions", sum.Transactions, "gross", sum.Gross,
		"remittance", sum.Remittance, "matched", sum.Matched, "unreported", sum.Unreported, "unknown", sum.Unknown, "unverified", sum.Unverified)
}

// settleInputs is what the plan runs over: the agents are the distribution
// systems -- those on this machine with their books, the rest by name, so a
// region can attribute the sales its carriers' books carry to the system
// that made them -- and the airlines are the world's, with the books this
// machine holds.
func (s *Sim) settleInputs() ([]settle.Agent, []settle.Airline) {
	local := map[string]bool{}
	agents := make([]settle.Agent, 0, len(gdsSlots))
	for _, g := range s.GDSes {
		agents = append(agents, settle.Agent{Designator: g.Designator, Name: g.Name, Store: g.Store})
		local[g.Designator] = true
	}
	for _, slot := range gdsSlots {
		if !local[slot.Designator] {
			agents = append(agents, settle.Agent{Designator: slot.Designator, Name: slot.Name})
		}
	}
	var airlines []settle.Airline
	for _, c := range s.Manifest.Carriers {
		a := settle.Airline{Designator: c.Designator, Accounting: s.accountingCode(c.Designator)}
		if t, ok := s.Tenants[c.Designator]; ok {
			a.Store = t.Store
		}
		airlines = append(airlines, a)
	}
	return agents, airlines
}

// hotFor builds one airline's HOT file now, from the books this machine
// holds; nil when the airline is not settled here.
func (s *Sim) hotFor(ctx context.Context, code string) *bsp.File {
	agents, airlines := s.settleInputs()
	var one []settle.Airline
	for _, a := range airlines {
		if a.Designator == code {
			one = append(one, a)
		}
	}
	if len(one) == 0 || s.plan.BSP == "" {
		return nil
	}
	s.settleRunMu.Lock()
	sum, err := s.plan.Run(ctx, s.dateOf(code), agents, one)
	s.settleRunMu.Unlock()
	if err != nil {
		s.log.Warn("could not build HOT", "airline", code, "err", err)
		return nil
	}
	return sum.Statements[code].File
}

// StartSettling runs the plan on a timer for the life of the world: every
// few minutes over what the books hold now, so a machine that only holds
// agents' books -- a distribution system's -- or carriers' books alone
// builds its statement through the day rather than at the wrap alone.
// Each role calls it once its books and agents are in place; started any
// earlier, the loop read them while the boot was still writing them.
func (s *Sim) StartSettling(every time.Duration) {
	if every <= 0 {
		every = 5 * time.Minute
	}
	go s.settleLoop(s.ctx, every)
	// Flown records leave on the same footing: the books exist by now.
	go s.retentionLoop(s.ctx, 10*time.Minute)
}

// settleLoop re-runs the plan on a timer; a run still going is not
// doubled.
func (s *Sim) settleLoop(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	var running atomic.Bool
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if !running.CompareAndSwap(false, true) {
			continue
		}
		go func() {
			defer running.Store(false)
			s.Settle(ctx)
			s.Bill(ctx)
		}()
	}
}

// Bill runs the interline billing plan over the books this machine holds:
// every ticketed coupon flown by one carrier on another's document,
// prorated by mileage, less the service charge, as an invoice per pair.
func (s *Sim) Bill(ctx context.Context) {
	if len(s.GDSes) == 0 && len(s.Tenants) == 0 {
		return
	}
	var books []interline.Book
	for _, g := range s.GDSes {
		books = append(books, interline.Book{Name: g.Designator, Store: g.Store})
	}
	for code, t := range s.Tenants {
		books = append(books, interline.Book{Name: code, Store: t.Store})
	}
	p := &interline.Plan{ServiceCharge: partners.InterlineCharge, Accounting: s.accountingCode}
	if s.commerce != nil {
		// Each pair settles on the terms of what they are to each other.
		p.Charge = func(ticketed, flown string) (int, string) {
			return s.commerce.charge(ticketed, flown), s.commerce.partners.Between(ticketed, flown).String()
		}
	}
	sum, err := p.Run(ctx, s.utcDate(), s.Manifest, books)
	if err != nil {
		s.log.Warn("interline billing failed", "err", err)
		return
	}
	s.settleMu.Lock()
	s.billing = sum
	s.settleMu.Unlock()
	s.log.Info("billed", "invoices", sum.Invoices, "coupons", sum.Coupons, "prorate", sum.Prorate, "service_charge", sum.ServiceCharge, "net", sum.Net)
}

// Billing is the latest interline billing summary, or nil before the first.
func (s *Sim) Billing() *interline.Summary {
	s.settleMu.Lock()
	defer s.settleMu.Unlock()
	return s.billing
}

// SetBilling installs a billing view assembled elsewhere: the core's merge.
func (s *Sim) SetBilling(sum *interline.Summary) {
	s.settleMu.Lock()
	s.billing = sum
	s.settleMu.Unlock()
}

func (s *Sim) serveBilling(w http.ResponseWriter, r *http.Request) {
	sum := s.Billing()
	if sum == nil {
		http.Error(w, "no billing yet", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(sum.AsView()) //nolint:errcheck
}

// serveInvoice hands out one pair's invoice, lines and all, proxying to
// the machine that holds it when this one does not.
func (s *Sim) serveInvoice(w http.ResponseWriter, r *http.Request) {
	key := strings.ToUpper(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/billing/"), ".json"))
	sum := s.Billing()
	if sum == nil {
		http.NotFound(w, r)
		return
	}
	inv, ok := sum.ByPair[key]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if inv.Lines == nil && inv.Peer != "" {
		if proxyPass(w, r, inv.Peer) {
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(inv) //nolint:errcheck
}

// SetSettlement installs a settlement view assembled elsewhere: the core's
// merge of what its regions settled.
func (s *Sim) SetSettlement(sum *settle.Summary) {
	s.settleMu.Lock()
	s.settlement = sum
	s.settleMu.Unlock()
}

// Settlement is the latest settlement summary, or nil before the first.
func (s *Sim) Settlement() *settle.Summary {
	s.settleMu.Lock()
	defer s.settleMu.Unlock()
	return s.settlement
}

// serveRET hands out one distribution system's agent reporting file for
// the day: GET /ret/{designator}.txt.
func (s *Sim) serveRET(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/ret/"), ".txt"))
	var g *GDSNode
	for _, x := range s.GDSes {
		if x.Designator == code {
			g = x
		}
	}
	if g == nil {
		http.NotFound(w, r)
		return
	}
	var airlines []settle.Airline
	for _, c := range s.Manifest.Carriers {
		airlines = append(airlines, settle.Airline{Designator: c.Designator, Accounting: s.accountingCode(c.Designator)})
	}
	p := s.plan
	if p.BSP == "" {
		p = settle.Plan{BSP: "WSK", Country: "XX", Currency: "USD2", CommissionRate: 100}
	}
	ret, err := p.WriteRET(r.Context(), s.utcDate(), settle.Agent{Designator: g.Designator, Name: g.Name, Store: g.Store}, airlines)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=us-ascii")
	if err := ret.Write(w); err != nil {
		s.log.Warn("could not write RET", "gds", code, "err", err)
	}
}

func (s *Sim) serveSettlement(w http.ResponseWriter, r *http.Request) {
	sum := s.Settlement()
	if sum == nil {
		http.Error(w, "no settlement yet", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(sum.AsView()) //nolint:errcheck
}

// serveHOT hands out one airline's file as the plan produced it.
func (s *Sim) serveHOT(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/settlement/"), ".hot"))
	sum := s.Settlement()
	if sum == nil {
		http.NotFound(w, r)
		return
	}
	st, ok := sum.Statements[code]
	if !ok {
		http.NotFound(w, r)
		return
	}
	file := st.File
	if file == nil {
		// Another machine holds the books: the region whose carriers'
		// the plan ran over. Otherwise the books are here and the file is
		// built for the asking.
		if st.Peer != "" && proxyPass(w, r, st.Peer) {
			return
		}
		if file = s.hotFor(r.Context(), code); file == nil {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Content-Type", "text/plain; charset=us-ascii")
	if err := file.Write(w); err != nil {
		s.log.Warn("could not write HOT", "airline", code, "err", err)
	}
}

// switchCount is how many switches the options ask for, at least one.
func switchCount(opts Options) int {
	if opts.Switches < 1 {
		return 1
	}
	return opts.Switches
}

// homeSwitch is the switch a carrier is homed on: deterministic by
// designator, so every process in a multi-machine world agrees.
func homeSwitch(designator string, n int) int {
	if n <= 1 {
		return 0
	}
	return aogHash(designator) % n
}

// switchIdentity names switch k: 1X is the first, 1Y the second.
func switchIdentity(k int, code string) (designator, tty string) {
	if len(code) != 2 {
		code = "1X"
	}
	d := code[:1] + string(rune(code[1])+rune(k))
	return d, "XCHDD" + d
}

// buildSwitch assembles switch k of n. Subscribers homed here are links
// it accepts; those homed elsewhere are reached via the trunk to the
// first switch (from a later one) or via the trunk the later switch
// dialled in on (from the first). The distribution systems, the
// networks and the border agencies live on the first switch, as do the
// console and the instruments; trunkTo is the first switch's listener,
// which a later switch dials.
func buildSwitch(ctx context.Context, m *world.Manifest, opts Options, k, n int, trunkTo string, extend func(*http.ServeMux), log *slog.Logger) (*node.Node, error) {
	console := opts.Console
	if k > 0 {
		console = ""
	}
	firstDesignator, firstTTY := switchIdentity(0, worldCodeOf(opts))
	cfg := config.Default()
	// jetway spools every inbound message to disk by default, which is
	// right for a carrier and wrong for a switch relaying sixteen thousand a
	// second on a machine that forgets its day at midnight anyway.
	cfg.Spool.Enabled = false
	designator, tty := switchIdentity(k, worldCodeOf(opts))
	name := "wholesky switch"
	if n > 1 {
		name = fmt.Sprintf("wholesky switch %d of %d", k+1, n)
	}
	cfg.Identity = config.Identity{Designator: designator, TTYAddress: tty, Name: name}
	// Traffic for a subscriber on another switch goes down the trunk. The
	// first switch's trunk to switch k is the link switch k dialled in on;
	// a later switch's trunk is the link it holds to the first.
	viaTrunk := func(home int) config.Egress {
		if home == k {
			return config.Egress{Type: "tcp_accept"}
		}
		if k == 0 {
			d, _ := switchIdentity(home, worldCodeOf(opts))
			return config.Egress{Type: "via", Via: d}
		}
		return config.Egress{Type: "via", Via: firstDesignator}
	}
	cfg.HTTP.Addr = console
	if console == "" {
		cfg.HTTP.Addr = "127.0.0.1:0"
	}
	// The switch sees every message in the world, so it hits any cap first.
	cfg.Store = config.Store{Backend: "mem",
		MaxMessages: opts.MaxMessages, MaxRecords: opts.MaxRecords}
	cfg.Spool.Enabled = false
	cfg.Demo.Carriers = false
	// The switch that carries the world's pages gives the root of its
	// address to the world's front door. Its console is at /switch/.
	if extend != nil {
		cfg.HTTP.Console = false
	}
	cfg.Routing.Relay = true
	cfg.Ingress = nil
	cfg.Peers = nil

	// One network access point serves every plain-TCP subscriber: each
	// connection names itself in its hello frame, the way v0.1.16's
	// by_hello identification allows. MATIP circuits keep a listener per
	// carrier -- a MATIP session is a host-to-host circuit, and its own
	// session-open is the identification.
	bind := opts.LinkBind
	if bind == "" {
		bind = "127.0.0.1"
	}
	linkPort := "0"
	if opts.LinkPort > 0 {
		linkPort = fmt.Sprint(opts.LinkPort + k)
	}
	cfg.Ingress = append(cfg.Ingress, config.Ingress{
		Name: "link-net", Type: "tcp", Addr: net.JoinHostPort(bind, linkPort),
		Identify: config.Identify{ByHello: true},
		// The listener the internet reaches: every hello carries a token
		// the switch knows, a link that says nothing for half an hour is
		// reaped, and a full house closes the door.
		RequireToken: true, IdleTimeout: 30 * time.Minute,
	})
	addPeer := func(designator, tty, format string, home int) {
		cfg.Peers = append(cfg.Peers, config.Peer{
			Name: designator, Carrier: designator, TTYAddress: tty,
			Format: format,
			Egress: viaTrunk(home),
		})
	}
	for _, c := range m.Carriers {
		home := homeSwitch(c.Designator, n)
		if c.Transport == "matip" && home == k {
			cfg.Ingress = append(cfg.Ingress, config.Ingress{
				Name: "link-" + strings.ToLower(c.Designator), Type: "matip",
				Addr: net.JoinHostPort(bind, "0"), Identify: config.Identify{Peer: c.Designator},
			})
		}
		addPeer(c.Designator, c.TTYAddress, c.Format, home)
		// The carrier's ICAO designator routes its AFTN traffic here too.
		cfg.Peers[len(cfg.Peers)-1].ICAO = c.ICAO
		// Whoever dials in as this carrier -- the world's own tenant on a
		// region, or someone else's node from the pack -- has to know the
		// secret: a name alone is not an identity on a port the internet
		// can reach.
		cfg.Peers[len(cfg.Peers)-1].Token = linkToken(linkSecretOf(opts), c.Designator)
	}
	// The other networks: a datalink provider and an ANSP per region shard.
	shards, slots := switchLinks(opts)
	for shard := 0; shard < shards; shard++ {
		cfg.Peers = append(cfg.Peers, config.Peer{
			Name: dspPeer(shard), TTYAddress: dspAddress(shard), Format: "typeb",
			Egress: viaTrunk(0),
		})
		// One link takes the aeronautical network's unclaimed indicators --
		// the towers' -- so the flight plans land on one ANSP; the other
		// shard's ANSP still sends its own towers' messages.
		cfg.Peers = append(cfg.Peers, config.Peer{
			Name: atcPeer(shard), TTYAddress: atcAddress(shard), Format: "aftn", AFTN: shard == 0,
			Egress: viaTrunk(0),
		})
		// The border control agency receives passenger lists as EDIFACT
		// interchanges addressed to it, so it is a carrier-like peer: the
		// switch routes on the UNB recipient.
		cfg.Peers = append(cfg.Peers, config.Peer{
			Name: govPeer(shard), Carrier: govPeer(shard), TTYAddress: govAddress(shard), Format: "edifact",
			Egress: viaTrunk(0),
		})
	}
	for _, slot := range slots {
		addPeer(slot.Designator, gdsAddressIn(gdsCityOf(opts), slot), "typeb", 0)
	}
	// The trunks. The first switch accepts each later switch's link; a
	// later switch holds its link to the first open itself.
	if k == 0 {
		for j := 1; j < n; j++ {
			d, t := switchIdentity(j, worldCodeOf(opts))
			cfg.Peers = append(cfg.Peers, config.Peer{Name: d, Carrier: d, TTYAddress: t, Format: "typeb", Trunk: true, SpeaksFor: host.RelayLink(),
				Egress: config.Egress{Type: "tcp_accept"}})
		}
	} else {
		cfg.Peers = append(cfg.Peers, config.Peer{Name: firstDesignator, Carrier: firstDesignator, TTYAddress: firstTTY, Format: "typeb", Trunk: true, SpeaksFor: host.RelayLink(),
			Egress: config.Egress{Type: "link_dial", Addr: trunkTo, Role: "switch"}})
	}

	// Every peer that dials in presents its own name's token; the trunk a
	// later switch holds to the first presents the later switch's.
	ownDesignator, _ := switchIdentity(k, worldCodeOf(opts))
	for i := range cfg.Peers {
		if cfg.Peers[i].Token != "" {
			continue
		}
		switch cfg.Peers[i].Egress.Type {
		case "tcp_accept":
			cfg.Peers[i].Token = linkToken(linkSecretOf(opts), cfg.Peers[i].Name)
		case "link_dial":
			cfg.Peers[i].Token = linkToken(linkSecretOf(opts), ownDesignator)
		}
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("switch config: %w", err)
	}
	return node.Build(ctx, cfg, log.With("node", strings.ToLower(designator)), node.Options{
		LocatorSecret: []byte("wholesky-switch"),
		SkipConsole:   console == "",
		ExtendAPI:     extend,
	})
}

// buildGDSNode assembles one distribution system: a gateway with an
// availability cache and queues, dialled into its own listener on the
// switch. watcher marks the node whose bus flies the aircraft -- movement
// traffic is copied to its address, and only its movement events reach the
// Eye, so each flight is flown once.
func (s *Sim) buildGDSNode(ctx context.Context, m *world.Manifest, g *GDSNode,
	switchAddr string, backing func(code string) store.Store, watcher bool, log *slog.Logger) error {

	log = log.With("node", strings.ToLower(g.Designator))
	st := backing(g.Designator)
	if st == nil {
		mem := store.NewMem()
		mem.MaxMessages, mem.MaxRecords = s.maxMessages, s.maxRecords
		st = mem
	}
	bus := gateway.NewBus(256)
	gw := gateway.New(gateway.Identity{
		Designator: g.Designator, TTYAddress: g.Address, Name: g.Name,
	}, st, bus, log, []byte("wholesky-"+g.Designator))
	gw.Avail = avail.NewCache()
	gw.Tariff = s.tariff
	// The world's travellers shop before they book, and what they were
	// quoted is what they pay.
	gw.AcceptQuotes = true
	gw.Miles = s.tariff.Miles
	// The world keeps every clock on UTC: a flight's times are UTC minutes
	// and the segments sold from them are written the same way, so a UTC
	// schedule message applies to a held segment with no offset at all.
	gw.LocalClock = func(string, time.Time) (time.Duration, bool) { return 0, true }
	// Without a queue manager a schedule change has nowhere to put the
	// bookings it touches -- applySchedule quietly does nothing. The halos on
	// the map are these placements.
	gw.Queues = &queue.Manager{Store: st, Log: log,
		Notify: func(item *store.QueueItem) {
			bus.Publish(gateway.EvQueue, item)
			// A schedule change on the booking of an agency is the agency's
			// to tell its customer of (agencies.go).
			s.agencyQueued(g, item)
		}}
	// A cancelled flight's segment shows that it does not operate, and a
	// flight that is put back shows that it flies again.
	gw.ScheduleStatus = true

	client := &transport.Client{
		Addr: switchAddr, Framer: transport.DefaultFramer(),
		Hello: transport.Hello{Peer: g.Designator, Role: "gds", Format: "typeb", Token: linkToken(s.linkSecret, g.Designator)},
		Log:   log,
	}
	gw.Sender = client
	client.OnMessage = func(ctx context.Context, peer string, raw []byte) error {
		_, err := gw.Ingest(ctx, "net", raw)
		return err
	}
	client.OnUp = func() { g.up.Store(true) }
	_, netTTY := switchIdentity(0, s.worldCode)
	// The link to the switch is a relay: each carrier is behind it.
	gw.AddPeer(&gateway.Peer{Name: "net", Format: store.FormatTypeB, TTYAddress: netTTY, SpeaksFor: host.RelayLink()})
	for _, c := range m.Carriers {
		format := store.FormatTypeB
		if c.Format == "edifact" {
			format = store.FormatEDIFACT
		}
		gw.AddPeer(&gateway.Peer{
			Name: c.Designator, Carrier: c.Designator,
			Format: format, TTYAddress: c.TTYAddress,
		})
	}
	g.GW, g.Store, g.Bus = gw, st, bus

	go s.tapBus(ctx, bus, func(ev gateway.Event) {
		switch ev.Type {
		case gateway.EvMessage:
			// Each GDS row was registered without a bus, because the bus is
			// born here; feed it by hand.
			if p, ok := ev.Data.(map[string]any); ok {
				s.Fleet.Count(g.Designator, p)
			}
		case gateway.EvMovement:
			if !watcher {
				return
			}
			s.Movements.Add(1)
			s.Stats.OnMovement()
			if p, ok := ev.Data.(map[string]any); ok {
				s.Eye.OnMovement(p)
			}
		case gateway.EvPNR:
			// A carrier that tells the system what became of a coupon
			// changes the record, and that is no booking.
			if p, ok := ev.Data.(map[string]any); ok {
				if rec, ok := p["record"].(*pnr.PNR); ok && rec != nil && couponTaken(rec) {
					return
				}
			}
			s.Eye.OnBooking()
			s.Stats.OnBooking()
			// The price rides the record; count it once, when the record
			// is first written.
			if p, ok := ev.Data.(map[string]any); ok {
				rec, ok := p["record"].(*pnr.PNR)
				if !ok || rec == nil || rec.Pricing == nil {
					return
				}
				switch {
				case rec.Status == pnr.StatusCancelled:
					// A passenger who asked an agency for the money back
					// after a schedule change has the refund on the
					// scorecard, and the fare stays where it was counted
					// (agencies.go).
					if _, asked := s.refundAsked.Load(rec.RecordLocator); asked {
						return
					}
					// The traveller cancelled: the fare goes back.
					s.Ledger.Reverse(rec.RecordLocator)
				case rec.Version <= 1:
					s.Stats.OnRevenue(rec.Pricing.Total)
					s.Ledger.Record(rec)
				}
			}
		case gateway.EvQueue:
			if qi, ok := ev.Data.(*store.QueueItem); ok {
				s.Eye.OnQueue(string(qi.Queue), qi.Reason)
			}
		}
	})
	go func() {
		if err := client.Run(ctx); err != nil && ctx.Err() == nil {
			log.Error("gds link ended", "err", err)
		}
	}()
	return nil
}

// chaos is the Eye's control surface: close an airport and the world reacts
// through its own machinery, or reopen it and the day resumes.
//
// Closing does 3 things. The flight day stops departing anything that
// touches the airport. Every operating carrier sends a real ASM
// cancellation for each affected flight -- one message per flight, paced,
// exactly as a schedule bureau would -- which the GDS ingests through the
// same applySchedule path production traffic uses, placing a queue item for
// every booking it holds on those flights. The halos on the map are those
// queue items arriving; nothing is drawn that did not happen. And the day's
// plan has the airport take no landing, with no end: each flight in the air
// to it holds on the fuel of its dispatch release and then flies to the
// alternate of its release, as for a closure that is added to the day
// (dayplan.Plan.Close, dispatch.go). The carrier of such a flight sends its
// DIV message when the flight leaves its hold, and the Eye reroutes the
// aircraft when the message reaches it.
//
// Reopening has the airport take landings again. A flight that still holds
// there, or that has not come there, lands there.
func (s *Sim) chaos(action, iata string) error {
	if _, ok := s.Eye.Airport(iata); !ok {
		return fmt.Errorf("no airport %s in this world", iata)
	}
	switch action {
	case "close":
		s.closedMu.Lock()
		already := s.closed[iata]
		s.closed[iata] = true
		s.closedMu.Unlock()
		if already {
			return nil
		}
		s.log.Info("chaos: airport closed", "airport", iata)
		// The closure is at a UTC moment: each live plan has it at its
		// own minute of that moment.
		for _, p := range s.livePlans() {
			p.Close(s.Manifest, iata, s.utcMinute()+p.shift)
		}
		go s.cancelFlightsTouching(iata)
		return nil
	case "reopen":
		s.closedMu.Lock()
		delete(s.closed, iata)
		s.closedMu.Unlock()
		s.log.Info("chaos: airport reopened", "airport", iata)
		s.landsAfterAll(iata)
		s.Eye.ClearHalo(iata)
		return nil
	}
	return fmt.Errorf("unknown chaos action %q", action)
}

// landsAfterAll has the day's plan open an airport that a person closed,
// and tells the carrier of each flight that the plan had at its alternate
// and that lands at the airport after all: the flight held there, or had
// not come there.
func (s *Sim) landsAfterAll(iata string) {
	var back []world.Flight
	for _, p := range s.livePlans() {
		_, flights := p.Reopen(s.Manifest, iata, s.utcMinute()+p.shift)
		back = append(back, s.readersOf(p, flights)...)
	}
	for _, f := range back {
		// A later closure of the airport is a new thing to tell of.
		s.nightTold.Delete(dayplan.Key(f))
		if hold := s.fateOf(f).AirHold; s.Airline != nil {
			s.Airline.Emit(f.Carrier, "incident", landsAfterAllText(flightName(f), iata, hold),
				map[string]any{"flight": f.Carrier + f.Number, "board": f.From, "air_hold": hold})
		}
	}
}

// landsAfterAllText is the line of a carrier's tape for a flight that the
// plan had at its alternate and that lands at its own airport after all.
// A flight that had not come to the airport when it opened has no hold.
func landsAfterAllText(flight, iata string, hold int) string {
	if hold <= 0 {
		return fmt.Sprintf("%s lands at %s after all: the airport is open again", flight, iata)
	}
	return fmt.Sprintf("%s lands at %s after all, after a hold of %d minutes in the air: the airport is open again", flight, iata, hold)
}

// leftItsHold says a flight has left its hold for its alternate by a
// minute of the day: its destination takes no landing, and the fuel of
// its release for a hold is used. A flight that a night rule sends to
// another airport has no hold, and no reason in DivertWhy.
func leftItsHold(fate dayplan.Flight, minute int) bool {
	return fate.DivertWhy != "" && fate.DivertAt <= minute
}

// LinkControl severs or restores a carrier's circuit to the switch: the
// fleet page's per-node chaos. A severed carrier keeps flying and keeps
// trying to talk -- its sends fail, the switch's copies to it go
// undeliverable, and the gap is visible on every instrument. Restore dials
// back in through the same reconnect path a real circuit repair uses.
func (s *Sim) LinkControl(code, action string) error {
	t := s.Tenants[strings.ToUpper(strings.TrimSpace(code))]
	if t == nil {
		return fmt.Errorf("no carrier %s in this world", code)
	}
	switch action {
	case "sever":
		s.log.Info("chaos: link severed", "carrier", t.Carrier.Designator)
		t.Sever()
		return nil
	case "restore":
		s.log.Info("chaos: link restored", "carrier", t.Carrier.Designator)
		t.Restore()
		return nil
	}
	return fmt.Errorf("unknown link action %q", action)
}

func (s *Sim) isClosed(a, b string) bool {
	s.closedMu.Lock()
	defer s.closedMu.Unlock()
	return s.closed[a] || s.closed[b]
}

// cancelFlightsTouching sends one ASM CNL per affected flight, paced so the
// cascade is a stream rather than a detonation.
func (s *Sim) cancelFlightsTouching(iata string) {
	ctx := context.Background()
	reason := "airport " + iata + " closed"
	n := 0
	for code, fs := range s.timetables() {
		t := s.Tenants[code]
		if t == nil {
			continue
		}
		for _, f := range fs {
			if f.From != iata && f.To != iata {
				continue
			}
			// A flight that has left is not cancelled by what closes
			// behind it or ahead of it: it flew, or it is in the air and
			// lands or diverts. Only what has not left is cancelled, and
			// through the day's plan, so that the cancellation stands
			// after the airport reopens, the flight plan is withdrawn and
			// the slots go back.
			fate := s.fateOf(f)
			if fate.Cancelled || s.minuteOf(f.Carrier) >= f.DepMin+fate.DepDelay {
				continue
			}
			s.flightPlan(f).Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, reason, "B" })
			s.announceCancellation(ctx, t, f, s.dateOf(f.Carrier), reason)
			n++
			time.Sleep(8 * time.Millisecond)
			s.closedMu.Lock()
			still := s.closed[iata]
			s.closedMu.Unlock()
			if !still {
				return // reopened mid-cascade; stop cancelling
			}
		}
	}
	s.log.Info("chaos: cascade complete", "airport", iata, "flights_cancelled", n)
}

// mountConsole registers one node's console handler.
func (s *Sim) mountConsole(code string, srv *api.Server) {
	h := srv.Handler()
	s.consolesMu.Lock()
	s.consoles[strings.ToUpper(code)] = h
	s.consolesMu.Unlock()
}

// departure is the aircraft leaving. With a datalink provider on this
// machine the aircraft reports OUT and OFF, the provider forwards the report
// to the airline, and the airline's operations desk derives the MVT from it;
// the tower sends its own DEP over the AFTN. Without one, the tenant asserts
// the movement itself, as the world did before it had aircraft that talk.
func (s *Sim) departure(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, reg string, delay int) {
	c := s.carriers[f.Carrier]
	dep := day.Add(time.Duration(f.DepMin+delay) * time.Minute)
	out, _ := s.taxi(f)
	off := dep.Add(time.Duration(out) * time.Minute)
	s.Departures.Add(1)
	if s.DSP == nil {
		if err := t.Depart(ctx, f, day, reg, delay); err != nil {
			s.log.Debug("departure not sent", "flight", f.Carrier+f.Number, "err", err)
		}
		return
	}
	go func() {
		if err := s.DSP.Report(ctx, c, f, reg, acars.KindDEP, dep, off); err != nil {
			// The first few are worth a warning: a provider that cannot
			// report is a sky with no aircraft in it. After that the count
			// in the run log carries the story.
			if s.reportErrs.Add(1) <= 20 {
				s.log.Warn("aircraft report not sent", "flight", f.Carrier+f.Number, "carrier", c.Designator, "err", err)
			}
		}
		if s.ANSP != nil {
			if err := s.ANSP.Departure(ctx, c, f, day, off); err != nil {
				s.log.Debug("tower departure not sent", "flight", f.Carrier+f.Number, "err", err)
			}
		}
	}()
}

// arrival is the aircraft landing: ON and IN from the aircraft, ARR from
// the tower.
func (s *Sim) arrival(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, reg string, delay int) {
	c := s.carriers[f.Carrier]
	in := day.Add(time.Duration(f.ArrMin+delay) * time.Minute)
	_, taxiIn := s.taxi(f)
	on := in.Add(-time.Duration(taxiIn) * time.Minute)
	if s.DSP == nil {
		if err := t.Arrive(ctx, f, day, reg, delay); err != nil {
			s.log.Debug("arrival not sent", "flight", f.Carrier+f.Number, "err", err)
		}
		return
	}
	go func() {
		if err := s.DSP.Report(ctx, c, f, reg, acars.KindARR, on, in); err != nil {
			s.log.Debug("aircraft report not sent", "flight", f.Carrier+f.Number, "err", err)
		}
		if s.ANSP != nil {
			if err := s.ANSP.Arrival(ctx, c, f, f.To, on); err != nil {
				s.log.Debug("tower arrival not sent", "flight", f.Carrier+f.Number, "err", err)
			}
		}
	}()
}

// taxi is a flight's taxi times on the day, in minutes: from its gate to
// its take-off, with the wait for the runway that the day gives it, and
// from its landing to its gate.
func (s *Sim) taxi(f world.Flight) (out, in int) {
	return s.flightPlan(f).TaxiOut(f), s.flightPlan(f).TaxiIn(f)
}

// wrapFrom folds a minute into the day of a carrier that begins at a
// minute: from that minute to 1,440 after it. With 0 it is wrapMin.
func wrapFrom(begins, m int) int { return begins + wrapMin(m-begins) }

// wrapMin folds a minute of the day into 0..1440.
func wrapMin(m int) int {
	m %= dayMinutes
	if m < 0 {
		m += dayMinutes
	}
	return m
}

// recordedDiversion sends the DIV a replayed flight really made, to the
// airport the record names.
func (s *Sim) recordedDiversion(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, reg string) {
	now := time.Now().UTC()
	m := &mvt.Message{
		Kind: mvt.KindDIV, Flight: f.Carrier + strings.TrimLeft(f.Number, "0"),
		Day: fmt.Sprintf("%02d", day.Day()), Registration: reg, Station: f.To,
		EA: &mvt.ETA{Time: now.Add(25 * time.Minute).Format("1504"), Airport: f.Actual.DivertedTo},
		SI: "DIVERSION AS RECORDED BTS",
	}
	if err := t.SendOps(ctx, m); err != nil {
		s.log.Debug("recorded diversion not sent", "flight", f.Carrier+f.Number, "err", err)
	}
}

// tenantConsole is a carrier's console: the gateway's pages plus the
// departures board, with the agent's actions wired to the wire.
func tenantConsole(t *host.Tenant, bus *gateway.Bus, log *slog.Logger) *api.Server {
	return &api.Server{
		Gateway: t.Gateway, Store: t.Store, Bus: bus, Log: log, Console: true,
		Ground: t.DCS, OnAccept: t.OnAccept, OnOffload: t.OnOffload, OnClose: t.SendClosure,
	}
}

// inboundCancelled reports whether the day's plan has cancelled a flight.
// A flight that is off on the day is not cancelled. The airport asks
// about the arrivals of a day, and one that lands after midnight left the
// day before: the plan of today has it as off, with the fate of a
// cancelled flight, when the schedule had it then and does not have it
// today.
func (s *Sim) inboundCancelled(f world.Flight, day time.Time) bool {
	return s.planned() && s.fliesOn(f, day) && s.fateOf(f).Cancelled
}

// departureDelay is how late the flight day will send a flight off.
func (s *Sim) departureDelay(f world.Flight, day time.Time) int {
	dep, _ := s.flightDelays(f, day)
	return dep
}

// inboundDelay is the arrival delay the flight day will give a flight, for
// the connecting passengers who depend on it.
func (s *Sim) inboundDelay(f world.Flight, day time.Time) int {
	_, arr := s.flightDelays(f, day)
	// The passengers of a flight that lands at another airport are at
	// their own airport when they have been carried on (divert.go).
	if s.planned() {
		if _, _, there, _, ok := s.carriedOn(f, s.fateOf(f)); ok {
			return there - f.ArrMin
		}
	}
	return arr
}

// flightDCS is the globe's other drill-through: what departure control
// says about the aircraft, if this machine runs the carrier.
func (s *Sim) flightDCS(flight, board string) any {
	if len(flight) < 3 {
		return nil
	}
	t, ok := s.Tenants[flight[:2]]
	if !ok {
		return nil
	}
	sum, ok := t.Summarise(flight, board)
	if !ok {
		return nil
	}
	for _, f := range s.timetable(flight[:2]) {
		if f.Carrier+f.Number == flight && f.From == board {
			sum.Delay, sum.CrewDuty = fateLines(s.fateOf(f), s.crewFrom(f))
			break
		}
	}
	return sum
}

// serveNodeConsole dispatches /node/{code}/... to that node's own console,
// stripping the prefix so the console's relative paths resolve beneath it.
func (s *Sim) serveNodeConsole(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/node/")
	code, sub, ok := strings.Cut(rest, "/")
	if !ok {
		// /node/FR -> /node/FR/ so the page's relative fetches resolve.
		http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
		return
	}
	code = strings.ToUpper(code)
	// The consoles are a window on the carriers' systems for everyone, and
	// a door for one person: whoever holds the carrier's seat runs the
	// airline, its reservation system included, so their bookings,
	// cancellations and boardings go through. Nobody reaches the admin
	// surface from here. The console's own page learns the seat's token
	// from the browser (see consoleSeatScript), so the seat holder just
	// works the console.
	if strings.HasPrefix(sub, "api/admin/") {
		consoleRefused(w, http.StatusForbidden, "the node's admin surface is not public")
		return
	}
	s.consolesMu.Lock()
	h := s.consoles[code]
	s.consolesMu.Unlock()
	mutating := r.Method != http.MethodGet && r.Method != http.MethodHead
	if mutating && h != nil {
		// The node is here, so the seat is here too.
		if s.Airline == nil || !s.Airline.Authorised(code, r.Header.Get("X-Seat-Token")) {
			consoleRefused(w, http.StatusForbidden, "this console is read-only unless you hold "+code+"'s seat: take it at /ops/"+code+", then work the airline from here")
			return
		}
	}
	if h == nil {
		// Not one of ours. On a core machine the consoles live on the peer
		// that runs the node; the same ownership map the fleet drill-downs
		// use says where, and the whole page proxies through.
		if s.ConsoleProxy != nil && s.ConsoleProxy(w, r, strings.ToUpper(code)) {
			return
		}
		http.Error(w, "no such node", http.StatusNotFound)
		return
	}
	r2 := r.Clone(r.Context())
	r2.URL.Path = "/" + sub
	if sub == "" && codeShape.MatchString(code) {
		// The console page itself: hand it the seat's token.
		iw := &injectWriter{ResponseWriter: w}
		h.ServeHTTP(iw, r2)
		_, carrier := s.Tenants[code]
		iw.finish(consoleSeatScript(code) + consoleWayBack(code, carrier))
		return
	}
	h.ServeHTTP(w, r2)
}

// codeShape is a designator as the console path carries it.
var codeShape = regexp.MustCompile(`^[A-Z0-9]{2,3}$`)

// consoleRefused answers the console's page the way it expects: JSON with
// the reason, which it shows under the form.
func consoleRefused(w http.ResponseWriter, status int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": reason}) //nolint:errcheck
}

// consoleSeatScript is appended to a proxied console page: every request
// the page makes carries the seat's token the ops centre left in the
// browser, so the seat holder works the console as the airline.
func consoleSeatScript(code string) string {
	return `<script>(function(){var c=` + strconv.Quote(code) + `,f=window.fetch;window.fetch=function(u,o){o=o||{};var t=null;try{t=localStorage.getItem("seat:"+c)}catch(e){}if(t){var h=new Headers(o.headers||{});h.set("X-Seat-Token",t);o.headers=h}return f(u,o)}})()</script>`
}

// consoleWayBack puts the way back to the world's pages into a jetway
// console's own header: a link to the front door, and for a carrier's
// console the carrier's other pages. The console is jetway's page and
// knows nothing of the world it is running in. code has passed codeShape,
// or is empty for the switch.
func consoleWayBack(code string, carrier bool) string {
	links := `[["/","← wholesky","the world's front door"]`
	if carrier {
		links += `,["/ops/` + code + `","` + code + `: the airline","the scorecard, the decisions and the levers"],["/rm/` + code + `","revenue management",""],["/noc/` + code + `","operations centre",""]`
	}
	links += `]`
	return `<script>(function(){var h=document.querySelector("header");if(!h)return;var box=document.createElement("span");box.style.cssText="display:flex;gap:12px;align-items:center;margin-right:8px;font:12px ui-monospace,Menlo,monospace";` +
		links[:0] + `var L=` + links + `;L.forEach(function(l){var a=document.createElement("a");a.href=l[0];a.textContent=l[1];a.title=l[2];a.style.cssText="color:#8fa6bc;text-decoration:none;white-space:nowrap";box.appendChild(a)});h.insertBefore(box,h.firstChild)})()</script>`
}

// injectWriter buffers an HTML response so a script can be appended; any
// other content type passes straight through.
type injectWriter struct {
	http.ResponseWriter
	status      int
	html        bool
	wroteHeader bool
	buf         bytes.Buffer
}

func (iw *injectWriter) WriteHeader(code int) {
	if iw.wroteHeader {
		return
	}
	iw.wroteHeader = true
	iw.status = code
	iw.html = strings.HasPrefix(iw.Header().Get("Content-Type"), "text/html")
	if !iw.html {
		iw.ResponseWriter.WriteHeader(code)
	}
}

func (iw *injectWriter) Write(b []byte) (int, error) {
	if !iw.wroteHeader {
		iw.WriteHeader(http.StatusOK)
	}
	if iw.html {
		return iw.buf.Write(b)
	}
	return iw.ResponseWriter.Write(b)
}

// finish writes the buffered page with the script appended. The console's
// page is served with a policy that runs only a script element with the
// nonce of the answer, so each script element that is appended gets it.
func (iw *injectWriter) finish(script string) {
	if !iw.wroteHeader {
		iw.WriteHeader(http.StatusOK)
	}
	if !iw.html {
		return
	}
	iw.Header().Del("Content-Length")
	if nonce := api.PageNonce(iw.Header()); nonce != "" {
		script = strings.ReplaceAll(script, "<script>", `<script nonce="`+nonce+`">`)
	}
	iw.ResponseWriter.WriteHeader(iw.status)
	iw.ResponseWriter.Write(iw.buf.Bytes()) //nolint:errcheck
	iw.ResponseWriter.Write([]byte(script)) //nolint:errcheck
}

// partnerAddresses derives each carrier's interline partners: the carriers
// it shares the most airports with, capped small the way a real partner list
// is. Deterministic -- same manifest, same partners -- because the web the
// map draws should be a property of the world, not of a map iteration.
// codeshares lists, per marketing carrier, the legs it sells under its own
// code but does not fly, and the teletype addresses of the carriers that
// fly them.
func codeshares(carriers []world.Carrier, flights map[string][]world.Flight) (map[string][]world.Flight, map[string]map[string]string) {
	tty := map[string]string{}
	for _, c := range carriers {
		tty[c.Designator] = c.TTYAddress
	}
	marketed := map[string][]world.Flight{}
	operators := map[string]map[string]string{}
	for _, fs := range flights {
		for _, f := range fs {
			if f.Marketing == "" || f.Marketing == f.Carrier || f.MarketingNumber == "" {
				continue
			}
			marketed[f.Marketing] = append(marketed[f.Marketing], f)
			if operators[f.Marketing] == nil {
				operators[f.Marketing] = map[string]string{}
			}
			operators[f.Marketing][f.Carrier] = tty[f.Carrier]
		}
	}
	return marketed, operators
}

func partnerAddresses(carriers []world.Carrier, flights map[string][]world.Flight) map[string][]string {
	const maxPartners = 4
	touch := map[string]map[string]bool{}
	for code, fs := range flights {
		t := map[string]bool{}
		for _, f := range fs {
			t[f.From], t[f.To] = true, true
		}
		touch[code] = t
	}
	tty := map[string]string{}
	for _, c := range carriers {
		tty[c.Designator] = c.TTYAddress
	}
	out := map[string][]string{}
	for _, c := range carriers {
		type cand struct {
			code  string
			score int
		}
		var cs []cand
		for _, o := range carriers {
			if o.Designator == c.Designator {
				continue
			}
			n := 0
			for apt := range touch[c.Designator] {
				if touch[o.Designator][apt] {
					n++
				}
			}
			if n >= 2 {
				cs = append(cs, cand{o.Designator, n})
			}
		}
		sort.Slice(cs, func(i, j int) bool {
			if cs[i].score != cs[j].score {
				return cs[i].score > cs[j].score
			}
			return cs[i].code < cs[j].code
		})
		for i := 0; i < len(cs) && i < maxPartners; i++ {
			out[c.Designator] = append(out[c.Designator], tty[cs[i].code])
		}
	}
	return out
}

// tapBus runs fn for every event on a bus until the context ends.
func (s *Sim) tapBus(ctx context.Context, bus *gateway.Bus, fn func(gateway.Event)) {
	sub, unsub := bus.Subscribe()
	defer unsub()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-sub:
			fn(ev)
		}
	}
}

// switchAddrFor is the listener a carrier dials: its home switch's shared
// subscriber listener, or its own MATIP listener there.
func (s *Sim) switchAddrFor(c world.Carrier) string {
	sw := s.Switches[homeSwitch(c.Designator, len(s.Switches))]
	if c.Transport == "matip" {
		return sw.Addr("link-" + strings.ToLower(c.Designator))
	}
	return sw.Addr("link-net")
}

// linksUp is how many subscriber links the fabric holds: every switch's
// live peers, less the trunks between them, which are the fabric's own.
func (s *Sim) linksUp() int {
	n := 0
	for _, sw := range s.Switches {
		n += len(sw.LivePeers())
	}
	if t := len(s.Switches) - 1; t > 0 {
		n -= 2 * t
	}
	if n < 0 {
		n = 0
	}
	return n
}

func (s *Sim) waitForLinks(ctx context.Context, want int, within time.Duration) error {
	deadline := time.Now().Add(within)
	for {
		allGDSUp := true
		for _, g := range s.GDSes {
			if !g.up.Load() {
				allGDSUp = false
			}
		}
		// The datalink provider, the air navigation services and the
		// border agency dial the switch as a distribution system does. The
		// switch has such a link when it has the node's hello, and the node
		// has it a moment later: a node that sends in that moment is
		// refused by its own link.
		netsUp := (s.DSP == nil || s.DSP.netNode == nil || s.DSP.up.Load()) &&
			(s.ANSP == nil || s.ANSP.netNode == nil || s.ANSP.up.Load()) &&
			(s.Border == nil || s.Border.netNode == nil || s.Border.up.Load())
		// A carrier's tenant dials the switch too. A carrier that a seat's
		// holder runs on a node of its own has no tenant's link here.
		var carriersDown []string
		for code, t := range s.Tenants {
			if t != nil && !s.External(code) && !t.LinkUp() {
				carriersDown = append(carriersDown, code)
			}
		}
		if s.linksUp() >= want && allGDSUp && netsUp && len(carriersDown) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			var live []string
			for _, sw := range s.Switches {
				live = append(live, sw.LivePeers()...)
			}
			sort.Strings(carriersDown)
			return fmt.Errorf("only %d of %d links came up: %v (each distribution system has its link: %v; the datalink provider, the air navigation services and the border agency have theirs: %v; the carriers whose own side is not up: %v)", s.linksUp(), want, live, allGDSUp, netsUp, carriersDown)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// The shares of the causes of a drawn delay, in 1,000. They are the
// minutes of delay of the on-time record of the United States for
// November 2025 (data/bts, 630,188 flights) that are not of a late
// aircraft: the carrier 49.1 in 100, the air system 43.1, weather 7.5 and
// security 0.2. Weather has the 1 in 1,000 that the rounding leaves. The
// late aircraft is not drawn: the plan makes it (dayplan.Flight.LateAircraft).
//
// The model: the record of the United States, for each flight of the
// world. No page with the shares of another region was read.
const (
	drawnCarrierIn1000   = 491
	drawnAirSystemIn1000 = 431
	drawnWeatherIn1000   = 76
)

// drawCause is the cause that a day draws with the delay of a flight.
// It is drawn from the flight and the date, as the delay is: the same
// day has the same causes in each run.
func drawCause(f world.Flight, day time.Time) string {
	// The draw of the delay moves a flight by 1 in 100 from a day to the
	// next (delayFor). The cause has a hash that mixes: a flight's cause
	// on a day says nothing of its cause on the next, or of its delay.
	h := fnv.New64a()
	h.Write([]byte(f.Carrier + f.Number + day.Format("20060102") + "cause"))
	switch r := int(h.Sum64() % 1000); {
	case r < drawnCarrierIn1000:
		return dayplan.DrawnCarrier
	case r < drawnCarrierIn1000+drawnAirSystemIn1000:
		return dayplan.DrawnAirSystem
	case r < drawnCarrierIn1000+drawnAirSystemIn1000+drawnWeatherIn1000:
		return dayplan.DrawnWeather
	}
	return dayplan.DrawnSecurity
}

// drawOf is the draw of a flight's delay that each plan of this world is
// built with.
func (s *Sim) drawOf() dayplan.Own {
	if s.draw != nil {
		return s.draw
	}
	return delayFor
}

// delayFor is one day's operational noise for one flight: how late it goes
// out and how much of that it makes back in the air. Deterministic in the
// flight and the calendar day, so a replayed day delays the same flights the
// same way and two observers of one world agree. The mix is the familiar
// shape of a network's day: most flights on time, a fat middle of minor
// delays, and a thin tail of the ones the arrivals board apologises for.
//
// The sizes are those of the first leg of an aircraft's day in the
// on-time record of the United States for November 2025 (data/bts,
// 153,673 first legs): a first leg waits for no aircraft, so its delay at
// the gate is the delay that no late aircraft made. The record has 21.2
// first legs in 100 late by 1 minute or more, 10.9 by 15 or more, 5.8 by
// 45 or more and 2.2 by 120 or more. The draw has 21, 11, 6 and 2. The
// plan makes the late aircraft of the later legs itself. Until 1 January
// 2027 the draw had 38, 19, 6 and 1, which are near the record's whole
// delay at the gate (34.0, 19.7, 9.9 and 3.1), and the plan then added
// the late aircraft a second time. The tail is 4 hours at the most, so a
// late flight of the draw is 43.4 minutes late where the record has 48.5.
func delayFor(f world.Flight, day time.Time) (depMin, arrMin int) {
	h := 0
	for _, r := range f.Carrier + f.Number + day.Format("20060102") {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	r := h % 100
	spread := h / 100
	switch {
	case r < 79:
		depMin = 0
	case r < 89:
		depMin = 1 + spread%14
	case r < 94:
		depMin = 15 + spread%30
	case r < 98:
		depMin = 45 + spread%75
	default:
		depMin = 120 + spread%121
	}
	// A late departure recovers a little en route; an on-time one lands on
	// time, because inventing early arrivals would move a flight before its
	// own schedule.
	arrMin = depMin - spread%9
	if arrMin < 0 {
		arrMin = 0
	}
	return depMin, arrMin
}

func regHash(f world.Flight) int {
	h := 0
	for _, r := range f.Carrier + f.Number {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	return h
}

// indexByFrom lists every carrier's flights by boarding point, for
// connections that cross carriers.
func indexByFrom(flights map[string][]world.Flight) map[string][]world.Flight {
	out := map[string][]world.Flight{}
	for _, fs := range flights {
		for _, f := range fs {
			out[f.From] = append(out[f.From], f)
		}
	}
	return out
}

// interlineFor is the flights of a carrier's interline partners that leave
// from where its own flight lands: what a connecting passenger can be
// through-checked onto. Partners are the carriers whose teletype addresses
// the carrier holds, resolved back to their codes.
func interlineFor(code string, partners map[string][]string, carriers []world.Carrier, byFrom map[string][]world.Flight) func(world.Flight) []world.Flight {
	byAddr := map[string]string{}
	for _, c := range carriers {
		byAddr[c.TTYAddress] = c.Designator
	}
	partner := map[string]bool{}
	for _, a := range partners[code] {
		if p := byAddr[a]; p != "" && p != code {
			partner[p] = true
		}
	}
	if len(partner) == 0 {
		return nil
	}
	return func(f world.Flight) []world.Flight {
		var out []world.Flight
		for _, g := range byFrom[f.To] {
			if partner[g.Carrier] {
				out = append(out, g)
			}
		}
		return out
	}
}

// countryOf is the country an airport is in, for deciding whether a flight
// crosses a border and owes the agency a passenger list.
func (s *Sim) countryOf(iata string) string {
	if a, ok := s.airports[iata]; ok {
		return a.Country
	}
	return ""
}

// aogHash spreads the day's technical failures over the schedule
// deterministically: the same flight goes technical on the same day of
// every run, so a story can be found again.
func aogHash(key string) int {
	h := 0
	for _, r := range key {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	return h
}

// wrapDay ends a day and begins the next: the carriers' books close, the
// books of record are purged, the calendar moves on, and the books are
// written again for the new day. It reports true when the world has instead
// stopped for a schedule change, and its owner must start it again.
func (s *Sim) wrapDay(ctx context.Context) bool {
	s.dayMu.Lock()
	before := s.dayStarted
	s.dayStarted = time.Now()
	s.dayMu.Unlock()
	// The clock waits while the day turns, as it waits for the books
	// (hold.go). The close reads each carrier's costs, and the new day
	// waits for each cancellation that is being announced. Under load
	// the 2 took 3 minutes. The clock ran on for 17 hours of the new day
	// meanwhile, and the flights of those hours never left.
	release := s.holdClock("closing the day and starting the next", len(s.Tenants))
	s.loopAt("closing the day into the books")
	s.closeDay()
	// The book of the day that ends goes before the world is in the new
	// day, and the counts with it, as at the turn of a carrier's own day
	// (rollCarriers): the 2 kinds of turn have 1 order. The seats of a
	// flight are those of the day that the world is in, so a flight that
	// is off on the new day of the week has no seat from the moment that
	// the day turns. Until 1 January 2027 this turn moved the day first
	// and took the book after it, beside the loop: for that time each
	// cabin of such a flight had the bookings of the day before and no
	// seat, and /invariants.json had it as sold over its seats.
	//
	// A world that ends here for a schedule change keeps its books: the
	// world that starts from its state reads them.
	ends := s.reschedules && s.scheduleDueIn(1)
	if !ends {
		s.booksOfTheDayGo(ctx, before)
	}
	s.loopAt("starting the new day: it waits for each cancellation that is being announced")
	s.newDay()
	s.loopAt("the new day's books")
	if s.reschedules && s.scheduleDue() {
		release()
		// The schedule changes overnight: this world ends here, and the
		// one that starts from its state flies the new service.
		if s.state != nil {
			if err := s.writeState(); err != nil {
				s.log.Warn("state not saved before the schedule change", "err", err)
			}
		}
		s.log.Info("a service has come due; the world starts again with it in the schedule")
		close(s.rescheduled)
		return true
	}
	if ends {
		// The schedule was due before the day turned and is not now.
		s.booksOfTheDayGo(ctx, before)
	}
	// A world that writes its books at midnight keeps the hold until
	// they are in.
	filled := s.fill > 0 && len(s.Tenants) > 0
	if filled {
		s.holdFor("writing the new day's bookings")
	} else {
		release()
	}
	go func() {
		// The carriers sell nothing until the new day's books are
		// written and counted: the doors are closed from the moment that
		// the book of the day before went.
		if filled {
			s.fillDay(ctx)
			s.rebuildInventories(ctx)
		}
		s.endLoad(nil)
		if filled {
			release()
		}
		s.askGroups(ctx, s.utcDay()+1)
		s.rebuildLedger(ctx)
		s.Settle(ctx)
		s.Bill(ctx)
		s.setOverheads()
	}()
	return false
}

// booksOfTheDayGo takes the book of the day that ends at a turn of the
// UTC day, and makes the counts again from what is left. The carriers
// sell nothing from here until the new day's books are counted (endLoad).
func (s *Sim) booksOfTheDayGo(ctx context.Context, before time.Time) {
	s.loopAt("the books of the day that ends")
	// The coupon messages of the day's last doors are answered before the
	// day's books go.
	if left := s.awaitCoupons(ctx, couponGrace); left > 0 {
		s.log.Warn("the day's books go, and coupon messages of the day have no answer", "messages", left)
	}
	s.beginLoad(nil)
	s.purgeTenants(ctx, before)
	s.rebuildInventories(ctx)
}

// Rescheduled closes when the world has ended its day to take a schedule
// change. It never closes in a world booted without Options.Reschedule.
func (s *Sim) Rescheduled() <-chan struct{} { return s.rescheduled }

// scheduleDue reports whether a service a carrier ordered has come due
// and is not in the schedule this world was built from.
func (s *Sim) scheduleDue() bool { return s.scheduleDueIn(0) }

// scheduleDueIn is scheduleDue for the day that is some days after the
// day of the world: the turn asks it about the day that begins, before
// it is in that day.
func (s *Sim) scheduleDueIn(days int64) bool {
	if s.econ == nil {
		return false
	}
	day := s.utcDay() + days
	s.econ.mu.Lock()
	defer s.econ.mu.Unlock()
	for _, b := range s.econ.books {
		for _, o := range b.Orders {
			if !o.Flying && int64(o.Due) <= day {
				return true
			}
		}
	}
	return false
}

// Run boots a world and keeps it running until ctx ends. It calls
// started after each boot, with that boot's context, to set the world
// going: its flight day and its demand.
//
// A schedule changes overnight, as an airline's does. When a service a
// carrier ordered comes due, the world ends that day, stops, and boots
// again from the same manifest and its own state, and the service is in
// the schedule. The clock is the wall's, so the new world is at the same
// minute of the day. What a restart keeps is what the state file keeps:
// the calendar, the carriers' books, fares, policies and hedges. With no
// state file named, Run keeps one in a temporary directory.
//
// A world on several machines does not do this. Its machines must all
// start from one world file, which the world compiler writes.
func Run(ctx context.Context, m *world.Manifest, opts Options, started func(ctx context.Context, s *Sim)) error {
	if opts.StateFile == "" {
		dir, err := os.MkdirTemp("", "wholesky-state-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir) //nolint:errcheck
		opts.StateFile = filepath.Join(dir, "state.json")
	}
	opts.Reschedule = true
	for boot := 0; ; boot++ {
		bctx, cancel := context.WithCancel(ctx)
		// Each world grows its own copy: the orders are added to the
		// schedule the manifest came with, once.
		start := func() (*Sim, error) {
			world := *m
			world.Flights = append(m.Flights[:0:0], m.Flights...)
			world.Carriers = append(m.Carriers[:0:0], m.Carriers...)
			return Boot(bctx, &world, opts)
		}
		s, err := start()
		for try := 0; err != nil && boot > 0 && try < 10 && ctx.Err() == nil; try++ {
			// The world before this one may not have let go of an
			// address yet.
			time.Sleep(2 * time.Second)
			s, err = start()
		}
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return nil // ended while it was starting
			}
			return err
		}
		started(bctx, s)
		select {
		case <-ctx.Done():
			cancel()
			s.Stop()
			return nil
		case <-s.Rescheduled():
		}
		cancel()
		s.Stop()
		if s.consoleDone != nil {
			select {
			case <-s.consoleDone:
			case <-time.After(15 * time.Second):
			}
		}
		// The new world's day is a new day: its books are written again.
		opts.Refill = true
	}
}
