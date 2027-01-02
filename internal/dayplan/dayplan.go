// Package dayplan decides how the day goes wrong before it begins, and for
// the right reasons. The synthetic delay model drew each flight's delay on
// its own; a real day's delays have causes that chain: weather closes half
// an airport's arrival rate and the Network Manager slots every arrival
// into what is left (a SAM with a calculated take-off time, a regulation
// cause of WA 84); the aircraft arrives late and its next departure waits
// for it (late aircraft, code 93); the crew that has flown it all day runs
// out of duty time under 14 CFR 117 and the last leg is cancelled unless a
// reserve crew is at the base. The plan computes all of that once from the
// schedule, deterministically from the day, so every machine in a
// federated world agrees on it and the simulation reads the fate of a
// flight instead of inventing it as it goes. On a recorded day the record
// is the plan: its delays stand, its NAS and weather minutes become the
// slots that explain them, and crew legality is reported, not enforced.
// A recorded day can still be changed while it runs: see record.go for
// what the record keeps when weather or a ground stop is added to it.
package dayplan

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/adamf/jetway/pkg/atfm"
	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/world"
)

// Flight is one flight's fate.
type Flight struct {
	// DepDelay and ArrDelay are the minutes the flight will run late; the
	// three parts of the departure delay are the flight's own (the
	// carrier's), the slot's (ATFM) and the inbound aircraft's.
	DepDelay, ArrDelay      int
	Own, ATFM, LateAircraft int
	// Drawn is the minutes of Own that the day drew for the flight, and
	// DrawnCause the cause that the day drew with them (DrawnCarrier and
	// the others). The other minutes of Own are those that the carrier
	// decided: a wait for passengers, a new time. A flight of a recorded
	// day has no drawn minutes.
	Drawn      int
	DrawnCause string
	// LateCrew is the minutes that the flight waits at its gate for its
	// crew, which comes off a late flight of another aircraft. They are
	// part of the departure delay. See pairing.go.
	LateCrew int
	// Recover is the minutes of its own delay that the flight makes up in
	// the air: it lands that much less late than it left. It is 0 in a
	// plan that draws the flown block of a leg (BlockOver).
	Recover int
	// BlockOver is the minutes that the leg flies over its scheduled
	// block on this day, from gate to gate: the draw of the plan
	// (Options.Flown). It is under 0 for a leg that flies less than its
	// block, which is most legs of a schedule with an allowance: such a
	// leg lands before its time when it leaves on time. The waits of the
	// day (the slot, the hold, the queue, the gate) come on it.
	BlockOver int
	// CTOT is the calculated take-off time the slot gave, minutes into the
	// day, when the flight is regulated; Regulation and Cause name why.
	CTOT       int
	Regulation string
	Cause      *atfm.Cause
	// Program is the kind of the initiative of the command centre of the
	// United States that holds the flight: KindGDP, KindGS, KindAFP,
	// KindMIT or KindReroute. It is empty for a regulation of the Network
	// Manager. CTOT is then the flight's expect departure clearance time
	// (EDCT). CTA is its controlled time at the airport or at the entry of
	// the airspace, in minutes into the day. See flow.go.
	Program string
	CTA     int
	// Route is the minutes of flying that a route around an airspace adds
	// to the flight: it lands that much later. RouteName is the reroute or
	// the airspace flow program that the route is for. RouteChoice is what
	// a seat chose for the flight, RouteAround or RouteGround, and empty
	// for the desk's own rule.
	Route       int
	RouteName   string
	RouteChoice string
	// Cancelled says the plan cancels the flight; Reason says why and Code
	// is the record's letter (A carrier, B weather, C airspace).
	Cancelled bool
	Reason    string
	Code      string
	// Duty is which of the tail's crew duties flies the leg; Extended says
	// the crew needed the two-hour extension; Reserve says a reserve crew
	// was called at the base, which is what the extra delay is.
	Duty     int
	Extended bool
	Reserve  bool
	// DutyTail is the aircraft on whose line the duty of the leg's crew
	// begins, when that is not the aircraft that the schedule gives the
	// leg: the crew changed aircraft. The duty's name has that aircraft.
	DutyTail string
	// Kept says the 2 crews that were to change aircraft with each other
	// for this leg did not: the leg has the crew of its own aircraft's
	// duty, which came in on that aircraft. It is "" where the crews
	// change as scheduled, and else the cause: KeptAbsent, KeptLate or
	// KeptOther. It is on the first leg that the crew flies after the
	// station. A leg that has left keeps it. See keep, in pairing.go.
	Kept string
	// Over says the duty was over the limits and flew all the same: the
	// record of a recorded day has it so.
	Over bool
	// ByHand says a seat called the reserve crew by hand, in a world with
	// no roster: the callout stands when the plan works the line again.
	ByHand bool
	// Left says the world has flown the departure: see Plan.Depart.
	Left bool
	// HeldTo is the minute of the day to which a recovery plan holds the
	// flight, and 0 when none does: see heldTo.
	HeldTo int
	// Queue is the minutes that the flight waits for the runway beyond the
	// wait that its schedule or its record has: it takes off and lands
	// that much later. Hold is the minutes that the tower holds it at its
	// gate because the queue for the runway is too long: it leaves the
	// gate and lands that much later. See surface.go.
	Queue, Hold int
	// Curfew is the minutes that the operations desk holds the flight at
	// its gate for an airport's night rule, and CurfewAt that airport.
	// Divert is the airport where the flight lands in place of its own,
	// which is closed to it. CurfewChoice is what a seat chose for the
	// flight: CurfewHold, CurfewCancel or CurfewDivert, and "" for the
	// desk's own rule. See surface.go.
	Curfew       int
	CurfewAt     string
	Divert       string
	CurfewChoice string
	// GateWait is the minutes that the flight waits after its landing for
	// a gate at the airport where it lands: the aircraft, its passengers
	// and its crew are at the gate that much later. The minutes are part
	// of the arrival delay. See gates.go.
	GateWait int
	// Remote says the operations desk sent the flight to a remote stand
	// when it had waited MaxGateWait minutes for a gate.
	Remote bool
	// DeIce is the minutes that the flight keeps its gate for de-icing:
	// its wait for a pad and the de-icing, 1 time or more. The minutes are
	// part of the departure delay, and the flight lands that much later.
	// DeIced is the count of the times that it is de-iced. See deice.go.
	DeIce, DeIced int
	// Fix is the minutes that the flight waits at its gate for the work on
	// a defect of its aircraft that the carrier fixes before it leaves.
	// The minutes are part of the departure delay. See defects.go.
	Fix int
	// DeIceHold is the minutes of DeIce for which the carrier's own policy
	// held the flight at its gate before a de-icing, so that it takes off
	// inside the holdover time (Plan.SetDeIceHold).
	DeIceHold int
	// GateSize is the size of the gate that the flight's aircraft has
	// where it lands: GateNarrow or GateWide. It is 0 for a flight whose
	// aircraft holds no gate there, and until the flight has its gate.
	GateSize int
	// GateChoice is what a seat chose for the flight when no gate is free
	// where it lands: GateWaits or GateRemote, and "" for the desk's own
	// rule. See gates.go.
	GateChoice string
	// Bus is the minutes that a bus takes from a remote stand to the
	// terminal with the flight's passengers, its bags and its crew. The
	// minutes are part of the arrival delay. It is 0 for a flight that
	// has a gate.
	Bus int
	// Stand is the minutes later that the flight leaves because a tug took
	// its aircraft off its gate to a remote stand, for an arrival: its
	// passengers go to the aircraft by bus. The minutes are part of the
	// departure delay. TowAt is the minute of the day at which the tug
	// has the aircraft off the gate. See Plan.Tow, in gates.go.
	Stand, TowAt int
	// Alternate is the alternate of the flight's dispatch release, AltMin
	// the minutes of the flight to it from the destination, and CanHold the
	// minutes that the flight can hold at its destination on its fuel
	// before it must leave for the alternate. The world sets the 3 when it
	// releases the flight (Plan.Released). AirHold is the minutes that the
	// flight holds in the air, and flies to its alternate, when its
	// destination takes no landing: it lands that much later. DivertWhy is
	// why the flight lands at its alternate, ShutClosed or ShutWeather, and
	// "" for a flight that a night rule sends to another airport. DivertAt
	// is the minute of the day at which such a flight leaves its hold at
	// its destination for its alternate: until then the plan works its
	// landing out again when the airport opens. See alternate.go.
	Alternate       string
	AltMin, CanHold int
	AirHold         int
	DivertWhy       string
	DivertAt        int
	// Off says the schedule does not have the flight on this day of the
	// week (world.Flight.Days, Plan.Calendar). The flight is not flown and
	// is not counted: it is in no line, it has no crew, and the summary
	// does not have it. Cancelled is true with it, so that each part of
	// the plan that passes over a cancelled flight passes over it.
	Off bool
}

// Depart is the world's word that a flight leaves, in the turn of its
// loop that ends at the minute by. The plan says no when it has cancelled
// the flight, or has it leave after that minute: the plan changed while
// the turn ran, and the flight does not leave in this turn. When it says
// yes the flight has left, whatever time a later change is made with.
//
// A change to the plan carries the minute at which it was asked for. A
// desk that waited for the plan while the loop flew the next half hour
// made its change with an old minute. The plan then took a flight that
// had left for one still to come, and could cancel it: the world had
// flown a flight that the plan held cancelled.
func (p *Plan) Depart(f world.Flight, by int) bool {
	if p == nil {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	pf := p.Flights[Key(f)]
	if pf == nil {
		return true
	}
	if pf.Cancelled || f.DepMin+pf.DepDelay > by {
		return false
	}
	pf.Left = true
	return true
}

// Cell is one weather system: a centre, a radius and a window during
// which the airports under it accept arrivals at a fraction of their rate.
type Cell struct {
	Name     string   `json:"name"`
	Lat      float64  `json:"lat"`
	Lon      float64  `json:"lon"`
	RadiusKM float64  `json:"radius_km"`
	Start    int      `json:"start"`
	End      int      `json:"end"`
	Factor   float64  `json:"factor"`
	Airports []string `json:"airports"`
	// Kind is the kind of weather that the system brings: KindSnow,
	// KindFreezingRain, or another word for a system that brings neither.
	// A system that the world draws has no kind, and brings neither: see
	// deice.go.
	Kind string `json:"kind,omitempty"`
	// Drawn says the world drew the system, which then says no kind. Air
	// is the difference of the temperature of the day under such a system
	// from the mean of the month, in degrees Celsius. Snow is the airports
	// under the system to which it brings snow, by their climate. De-icing
	// is in force at those airports for the hours of the system. See
	// climate.go.
	Drawn bool     `json:"drawn,omitempty"`
	Air   float64  `json:"air,omitempty"`
	Snow  []string `json:"snow,omitempty"`
}

// Regulation is one ATFM regulation: an airport's arrivals in a window
// held to a rate, and what it cost.
type Regulation struct {
	Name       string      `json:"name"`
	Airport    string      `json:"airport"`
	Start      int         `json:"start"`
	End        int         `json:"end"`
	Rate       int         `json:"rate"`
	NormalRate int         `json:"normal_rate"`
	Cause      *atfm.Cause `json:"-"`
	// Mode is the regime a slot given back is shared out under: ModeCASA
	// or ModeGDP. See slots.go.
	Mode      string `json:"mode,omitempty"`
	CauseText string `json:"cause"`
	Flights   int    `json:"flights"`
	DelayMin  int    `json:"delay_min"`
	// Recorded says the regulation is read from a record's causes: the
	// record gives its flights and their minutes, and no rate.
	Recorded bool `json:"recorded,omitempty"`
	// Kind is the kind of an initiative of the command centre of the
	// United States: KindGDP, KindGS, KindAFP, KindMIT or KindReroute. It
	// is empty for a regulation of the Network Manager. See flow.go.
	Kind string `json:"kind,omitempty"`
	// Rates is the rate that the command centre calls for each hour of a
	// program, from Start. Scope is the departures that the program
	// takes. MaxDelay is the longest wait of a flight, in minutes.
	Rates    []int  `json:"rates,omitempty"`
	Scope    *Scope `json:"scope,omitempty"`
	MaxDelay int    `json:"max_delay,omitempty"`
	// Wx is the kind of the weather that the initiative is for, when it
	// says one. Area is the airspace of an airspace flow program or of a
	// reroute. Miles is the miles of a miles-in-trail restriction. From
	// is the airports and centres whose departures a reroute or a
	// miles-in-trail restriction takes, when it does not take all.
	Wx    string   `json:"wx,omitempty"`
	Area  *Area    `json:"area,omitempty"`
	Miles int      `json:"miles,omitempty"`
	From  []string `json:"from,omitempty"`
	// Issued is the minute of the day at which the initiative was issued,
	// and -1 for one that the day began with.
	Issued int `json:"issued"`
	// book is the regulation's slot list; nil for a recorded regulation,
	// whose slots are read from the record and do not move.
	book *slotBook
}

// Summary is the day's plan in numbers, for the instruments.
type Summary struct {
	Flights      int `json:"flights"`
	Cells        int `json:"cells"`
	Regulations  int `json:"regulations"`
	Slotted      int `json:"slotted"`
	SlotDelayMin int `json:"slot_delay_min"`
	LateAircraft int `json:"late_aircraft"`
	// LateCrew is the flights that wait for a crew from another aircraft.
	LateCrew  int `json:"late_crew"`
	Duties    int `json:"duties"`
	Extended  int `json:"extended"`
	Reserves  int `json:"reserves"`
	TimedOut  int `json:"timed_out"`
	Cancelled int `json:"cancelled"`
	// Queued is the flights that wait for a runway longer than their
	// schedule has, in the queue or at the gate, and QueueMin the minutes.
	Queued   int `json:"queued"`
	QueueMin int `json:"queue_min"`
	// Night is the flights that an airport's night rule holds, cancels or
	// diverts.
	Night int `json:"night"`
	// Kept is the legs that fly with a crew that kept its aircraft, where
	// 2 crews were to change aircraft with each other.
	Kept int `json:"kept"`
	// GateWaits is the flights that wait for a gate after they land, and
	// GateWaitMin the minutes.
	GateWaits   int `json:"gate_waits"`
	GateWaitMin int `json:"gate_wait_min"`
	// DeIced is the flights that are de-iced before they leave, and
	// DeIceMin the minutes that they keep their gates for it.
	DeIced   int `json:"deiced"`
	DeIceMin int `json:"deice_min"`
}

// Plan is the day.
type Plan struct {
	Day time.Time
	// od is the operating day of each carrier on Day (opday.go). odNow
	// has it for a reader that holds no lock of the plan (Days).
	od    *Days
	odNow atomic.Pointer[Days]
	// Calendar is the date whose day of the week says which flights of
	// the schedule fly: a flight flies on its days (world.Flight.Days).
	// With no Calendar each flight flies. The plan draws its weather and
	// its delays from Day, and a new day keeps Day and moves Calendar on
	// by 1 day (Rebuild).
	Calendar    time.Time
	Replay      bool
	Flights     map[string]*Flight
	Weather     []Cell
	Regulations []Regulation
	Summary     Summary
	// Staff, when set, is the carriers' crew rosters: who flies each duty
	// and whether a reserve answers. Unset, any crew flies and reserves
	// wait at every carrier's hub.
	Staff Staff
	// MinTurn, when set, is the least time the aircraft of a leg needs on
	// the ground before it: the type's turnaround for the carrier's way
	// of working. Unset, every aircraft turns in MinTurnMin.
	MinTurn func(f world.Flight) int
	// mu guards Flights once the plan is in use: whoever runs a carrier may
	// change a flight's fate (call reserves, take a slot improvement) while
	// the simulation reads it.
	mu sync.RWMutex
	// released are the flights whose cancellation the world has heard:
	// they hold no slot. ready are the flights that have reported ready
	// and may take an earlier slot at short notice.
	released, ready map[string]bool
	// rec is the fate the record gives each flight of a recorded day, as
	// the plan was built. It does not change; see record.go.
	rec map[string]Flight
	// rot caches the schedule's rotations for the manifest the plan was
	// built from: a day with thousands of cancellations works thousands of
	// tails again, and each must not cost a pass over every flight.
	rotMu sync.Mutex
	rotOf *world.Manifest
	// rotDay is Calendar as the lines were last worked out with it, under
	// rotMu. rested is the lines of the day that had no leg on the day
	// before, cached with the rotations.
	rotDay time.Time
	// calNow is Calendar for a reader that holds no lock. The world asks
	// for the date in the work that the plan gives it to do, and the plan
	// holds its lock then.
	calNow atomic.Pointer[time.Time]
	rested map[string]bool
	rotAll map[string][]world.Flight
	// stands is the lines of each carrier whose aircraft has no leg on the
	// day and has a defect (stand.go).
	stands map[string][]string
	hubs   map[string]string
	// ac is the aircraft that flies a leg when it is not the schedule's,
	// and acLine is the line of each such leg. ferries are the day's
	// positioning flights by aircraft, and posn the crews positioned for
	// a leg. See lines.go.
	//
	// jn is the lines that the swaps join, kept as ac changes, and reads
	// the counts of what the readers go over: see joins.go. No code but
	// joins.go writes ac or acLine.
	ac, acLine map[string]string
	jn         joins
	reads      readCount
	ferries    map[string][]*Ferry
	ferrySeq   int
	// with is the crews that the last pass left with an aircraft, by the
	// line of the aircraft (noteCrew).
	with map[string][]crewWith
	posn map[string]*Positioning
	// pend is the legs that the pass at work put back to their own delay
	// and has not worked yet, by the plan's key (work, rides).
	pend map[string]bool
	// dutiesCut is the duties that the schedule cuts the day into.
	dutiesCut int
	// starts is where the aircraft of a line begins the day when the day
	// before left it out of place. left is the aircraft that the day as
	// planned leaves where its last leg was not to land, by the line of
	// that leg. Both are by carrier and line.
	starts map[string]string
	left   map[string]leftAt
	// The checks (maint.go). mm is the maintenance stations, cached with
	// the rotations. checks is the state with which the aircraft of each
	// line begins the day, night the aircraft that each line has for the
	// morning, and maint what the day does for each aircraft. All are by
	// carrier and line.
	mm     *maintMap
	checks map[string]CheckState
	night  map[string]NightState
	maint  map[string]MaintState
	// gr is the airports of the schedule, and dirty says the day changed
	// after the airports were last worked. See surface.go.
	gr    *ground
	dirty bool
	// nights is the flights that a night rule holds, cancels or diverts,
	// as the airports were last worked.
	nights []world.Flight
	// noAirports says the airports are not worked: Options.NoAirports.
	noAirports bool
	// calm says the day was built with no weather, and the next day is
	// built the same: Options.Calm. onTime says the same of the delays
	// of each flight's own: Options.OnTime.
	calm   bool
	onTime bool
	// drawCause is Options.DrawCause, kept for a plan that is built again.
	drawCause func(world.Flight, time.Time) string
	// taxi, when not nil, is each airport's taxi times in place of
	// airport.Taxi: Options.Taxi.
	taxi func(iata string, departuresPerDay int) (out, in int)
	// climate, when not nil, is each airport's mean temperature of a month
	// in place of airport.MeanTemp: Options.Climate.
	climate func(iata string, month time.Month) (celsius float64, ok bool)
	// flown is the draw of the flown block of a leg: Options.Flown.
	flown Flown
	// iceHold is the carriers whose policy holds a departure at its gate
	// before a de-icing: see SetDeIceHold, in deice.go.
	iceHold map[string]bool
	// gateWaits is the flights that wait longer than GateAsk minutes for a
	// gate or go to a remote stand, as the airports were last worked.
	gateWaits []world.Flight
	// The crews that change aircraft (pairing.go). cr is the duties of the
	// schedule, cached with the rotations. hand is each crew as it comes
	// off its last leg on one aircraft, by the key of the leg that it goes
	// to on another, and seen is the same as the line of that leg was last
	// worked with it. stale is the legs whose lines must be worked again.
	cr         *crewing
	hand, seen map[string]Handoff
	stale      map[string]bool
	// followDrops is the count of the lines that follow gave up: see
	// FollowDrops. forced is the legs whose lines follow works again
	// together with the line of the crew's first aircraft, because that
	// line took back a callout of theirs.
	followDrops int
	forced      map[string]bool
	// surfaceAgain and surfaceDrops are the counts of SurfacePasses.
	surfaceAgain, surfaceDrops int
	// ripple is the legs of the lines that follow works again, each as it
	// was, while a change keeps a record of them: see ripples.
	ripple map[string]rippled
	// geoAll is the airports of the schedule geoOf by code: see flow.go.
	geoOf  *world.Manifest
	geoAll *geography
	// The defects (defects.go). dayN is the day of the world that the plan
	// is of, from 0. mxPolicy is each carrier's policy for its defects,
	// with the minute of the day from which it stands. fix is what a seat
	// chose for a defect, and gate the defects that a carrier's policy
	// fixes at the gate, both by the ID of the defect. noDefects says the
	// plan finds none: Options.NoDefects. div is the time of each route
	// from an airport.
	dayN      int
	mxPolicy  map[string][]PolicyFrom
	fix       map[string]FixChoice
	gate      map[string]bool
	noDefects bool
	div       *diversions
	// byCarrier is the lines of each carrier, for a reader that asks for 1
	// carrier's defects many times.
	byCarrier carrierLines
	// alts is the airports of the schedule for the choice of an alternate,
	// and shut the times in which an airport takes no landing: see
	// alternate.go.
	alts *alternates
	shut []Shut
	// apAll is the airports of the manifest apOf, under rotMu: see
	// isAirport.
	apOf  *world.Manifest
	apAll map[string]bool
}

// isAirport says the world has an airport of a code: 1 of the manifest's
// airports, or the origin or the destination of a flight of the schedule.
func (p *Plan) isAirport(m *world.Manifest, code string) bool {
	p.rotMu.Lock()
	defer p.rotMu.Unlock()
	if p.apOf != m || p.apAll == nil {
		p.apOf, p.apAll = m, map[string]bool{}
		for _, a := range m.Airports {
			p.apAll[a.IATA] = true
		}
		for _, f := range m.Flights {
			p.apAll[f.From], p.apAll[f.To] = true, true
		}
	}
	return p.apAll[code]
}

// leftAt is an aircraft and the airport where the day leaves it.
type leftAt struct{ tail, at string }

// Update changes one flight's fate under the lock, and keeps the day's
// summary in step with it.
func (p *Plan) Update(f world.Flight, fn func(*Flight)) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	pf, ok := p.Flights[Key(f)]
	if !ok {
		return false
	}
	p.tally(pf, -1)
	fn(pf)
	p.tally(pf, +1)
	p.dirty = true
	return true
}

// Key names a flight the way the plan does: carrier, number and boarding
// point, because one number flies several legs a day.
func Key(f world.Flight) string { return f.Carrier + strings.TrimLeft(f.Number, "0") + "/" + f.From }

// Of is a flight's fate; the zero fate for one the plan never saw.
func (p *Plan) Of(f world.Flight) Flight {
	if p == nil {
		return Flight{}
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if pf, ok := p.Flights[Key(f)]; ok {
		return *pf
	}
	return Flight{}
}

// Lookup is a flight's fate and whether the plan knows the flight.
func (p *Plan) Lookup(f world.Flight) (Flight, bool) {
	if p == nil {
		return Flight{}, false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	pf, ok := p.Flights[Key(f)]
	if !ok {
		return Flight{}, false
	}
	return *pf, true
}

// Own is the flight's own delay model: what the carrier does to itself.
type Own func(f world.Flight, day time.Time) (dep, arr int)

// Flown is the minutes that a leg flies over its scheduled block on a
// day, and under 0 for a leg that flies less. See Options.Flown.
type Flown func(f world.Flight, day time.Time) int

// The plan's constants: the minimum turnaround a tail needs, the report
// lead and release a crew has, the reserve callout, and how far a slot may
// push a flight before the regulation would suspend it instead. The taxi
// time that a CTOT stands off from off-block is the airport's: see
// surface.go.
const (
	MinTurnMin   = 30
	ReportLead   = 60 * time.Minute
	Release      = 15 * time.Minute
	ReserveCall  = 90
	MaxSlotDelay = 180
	// LongHaulMin is the block time from which a leg is flown augmented.
	LongHaulMin = 8 * 60
)

// Build computes the day.
// The causes that a day draws with the delay of a flight: the 4 causes
// of the on-time record of the United States that are not the late
// aircraft (14 CFR 234.4). The air system's is weather that is not
// extreme, the operations of an airport, heavy traffic and air traffic
// control.
const (
	DrawnCarrier   = "carrier"
	DrawnAirSystem = "air system"
	DrawnWeather   = "weather"
	DrawnSecurity  = "security"
)

// OwnBy is the minutes of a flight's own delay and of its slot by who
// controls their cause: the carrier, the weather, and the air system
// with security. The drawn minutes have the cause that the day drew, and
// the carrier's when it drew none. The minutes of Own beyond the drawn
// ones are the carrier's. A slot is the weather's when its regulation is
// for weather, and else the air system's.
func (f Flight) OwnBy() (carrier, weather, airSystem int) {
	own := max(f.Own, 0)
	drawn := min(own, max(f.Drawn, 0))
	switch f.DrawnCause {
	case DrawnWeather:
		weather += drawn
	case DrawnAirSystem, DrawnSecurity:
		airSystem += drawn
	default:
		carrier += drawn
	}
	carrier += own - drawn
	if f.ATFM > 0 {
		if f.Cause != nil && strings.HasPrefix(f.Cause.String(), "W") {
			weather += f.ATFM
		} else {
			airSystem += f.ATFM
		}
	}
	return carrier, weather, airSystem
}

func Build(m *world.Manifest, day time.Time, own Own) *Plan {
	return BuildWith(m, day, own, Options{})
}

// BuildWith computes the day with a scenario's weather, ground stops and
// cancellations in place of the drawn ones, and a crew roster.
func BuildWith(m *world.Manifest, day time.Time, own Own, opts Options) *Plan {
	p := &Plan{Day: day, Calendar: opts.Calendar, rotDay: opts.Calendar, Replay: m.Replay != nil, Flights: map[string]*Flight{}, drawCause: opts.DrawCause, Staff: opts.Staff, MinTurn: opts.MinTurn, released: map[string]bool{}, ready: map[string]bool{},
		starts: opts.Starts, left: map[string]leftAt{}, checks: opts.Checks, noAirports: opts.NoAirports, calm: opts.Calm, onTime: opts.OnTime, taxi: opts.Taxi,
		climate: opts.Climate, iceHold: copySet(opts.DeIceHold), flown: opts.Flown}
	p.calNow.Store(&opts.Calendar)
	if opts.OnTime {
		own = nil
	}
	p.od = DaysOf(m, day)
	p.odNow.Store(p.od)
	p.startDefects(opts)
	p.grounds(m)
	for _, f := range m.Flights {
		pf := &Flight{}
		if on := p.od.Date(f.Carrier, opts.Calendar); !fliesOn(f, on) {
			// The schedule does not have the flight on this day. It takes
			// no slot, and no line has it.
			p.Flights[Key(f)] = &Flight{Off: true, Cancelled: true, Reason: ReasonOff + on.Weekday().String()}
			p.released[Key(f)] = true
			continue
		}
		if f.Actual != nil {
			pf.DepDelay, pf.ArrDelay = f.Actual.DepDelay, f.Actual.ArrDelay
			pf.Own = pf.DepDelay
			if f.Actual.Cancelled {
				pf.Cancelled, pf.Code, pf.Reason = true, f.Actual.CancelCode, "cancelled as recorded, code "+f.Actual.CancelCode
			}
		} else if own != nil {
			pf.Own, pf.ArrDelay = own(f, p.od.Date(f.Carrier, day))
			pf.DepDelay, pf.Recover = pf.Own, pf.Own-pf.ArrDelay
			if opts.Flown != nil {
				// The minutes of the leg against its block are the plan's
				// draw. The arrival figure of the own delay is not read:
				// what a leg makes up in the air is in the draw, and the
				// 2 would count it 2 times.
				pf.Recover, pf.BlockOver = 0, opts.Flown(f, p.od.Date(f.Carrier, day))
				pf.ArrDelay = pf.Own + pf.BlockOver
			}
			if pf.Drawn = max(pf.Own, 0); pf.Drawn > 0 && opts.DrawCause != nil {
				pf.DrawnCause = opts.DrawCause(f, p.od.Date(f.Carrier, day))
			}
		}
		if reason, ok := opts.Cancel[Key(f)]; ok && !pf.Cancelled {
			pf.Cancelled, pf.Code, pf.Reason = true, "A", reason
		}
		if pf.Cancelled {
			// Cancelled before the day: the world already knows, and the
			// flight takes no slot.
			p.released[Key(f)] = true
		}
		p.Flights[Key(f)] = pf
	}
	p.Summary.Flights, _ = p.Flying()
	if p.Replay {
		p.recordedSlots(m)
		p.keepRecord(m)
	} else {
		switch {
		case opts.Weather != nil:
			p.Weather = placeCells(m, opts.Weather)
			p.Summary.Cells = len(p.Weather)
		case !opts.Calm:
			p.weather(m)
		}
		p.regulate(m, p.Weather, -1)
		p.groundStops(m, opts.GroundStops, -1)
		p.flows(m, opts.Flows, -1)
	}
	for _, pf := range p.Flights {
		p.tally(pf, +1)
	}
	p.workAll(m)
	p.leaveStood(m)
	p.surface(m, -1)
	return p
}

// workAll works every line of the schedule for the first time: the late
// aircraft down each line, where each aircraft is, and the crews. Lines
// are worked in a fixed order so every machine staffs the same crews.
func (p *Plan) workAll(m *world.Manifest) {
	all, _ := p.lines(m)
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := all[keys[i]][0], all[keys[j]][0]
		if a.DepMin != b.DepMin {
			return a.DepMin < b.DepMin
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		p.work(m, []string{k}, -1, false)
	}
	// A line that was worked before the line that its crew comes off is
	// worked again with that crew as the day has it.
	p.follow(m, -1, nil)
	p.Summary.Duties = p.dutiesCut + p.Summary.Reserves
	// The day is staffed. A roster that looks 1 day on does it now, with
	// the crews that it named: a station that will have no crew for a duty
	// of the next day has a ride in today (workforce, ahead).
	if roster, ok := p.Staff.(interface{ Staffed() }); ok {
		roster.Staffed()
	}
}

// ReasonOff begins the reason of a flight that the schedule does not have
// on the day of the week, before the name of the day.
const ReasonOff = "not flown on a "

// fliesOn says the schedule has a flight on the day of the week of a
// date. With no date each flight flies.
func fliesOn(f world.Flight, day time.Time) bool {
	return day.IsZero() || f.Flies(day.Weekday())
}

// Flying is the count of the flights that the schedule has on the plan's
// day of the week, and the count that it does not have.
func (p *Plan) Flying() (flying, off int) {
	if p == nil {
		return 0, 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, pf := range p.Flights {
		if pf.Off {
			off++
		} else {
			flying++
		}
	}
	return flying, off
}

// hash is the plan's deterministic draw.
func hash(parts ...string) uint64 {
	var h uint64 = 1469598103934665603
	for _, s := range parts {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= 1099511628211
		}
		h ^= '/'
		h *= 1099511628211
	}
	return h
}

// weather draws the day's cells: two to four systems centred on busy
// airports, each a few hundred kilometres across for three to six hours,
// cutting arrival rates to between half and three quarters.
func (p *Plan) weather(m *world.Manifest) {
	arrivals := map[string]int{}
	for _, f := range m.Flights {
		arrivals[f.To]++
	}
	byIATA := map[string]world.Airport{}
	var busy []world.Airport
	for _, a := range m.Airports {
		byIATA[a.IATA] = a
		if arrivals[a.IATA] >= 20 {
			busy = append(busy, a)
		}
	}
	if len(busy) == 0 {
		return
	}
	sort.Slice(busy, func(i, j int) bool {
		if arrivals[busy[i].IATA] != arrivals[busy[j].IATA] {
			return arrivals[busy[i].IATA] > arrivals[busy[j].IATA]
		}
		return busy[i].IATA < busy[j].IATA
	})
	if len(busy) > 60 {
		busy = busy[:60]
	}
	// The world flies 1 date again and again, and each day of the world
	// has the systems of that date. A plan of a schedule by the UTC clock
	// has them 1 time, for its own day. A plan of a schedule by the local
	// clock has flights at minutes over 1,440, and a carrier reads it until
	// its own day ends: it has the systems of the day of the world before,
	// of its own day and of the day after, each at the minutes of this
	// plan. The plan of a day and the plan of the day before then have the
	// same weather at 1 moment.
	if p.od == nil || !p.od.Local {
		p.cells(m, busy, arrivals, 0, "")
	} else {
		for _, ahead := range []int{-1, 0, 1} {
			p.cells(m, busy, arrivals, ahead*24*60, strconv.Itoa(p.dayN+ahead))
		}
	}
	p.Summary.Cells = len(p.Weather)
}

// cells draws the weather systems of the plan's date and gives them to
// the plan shift minutes later than they are drawn: 0 for the plan's own
// day of the world, and 1,440 less or more for the day before or after.
// day is the number of that day of the world, when the plan has the
// systems of more than 1 day: a system has it at the end of its name, and
// 2 plans have 1 name for the system of 1 moment.
func (p *Plan) cells(m *world.Manifest, busy []world.Airport, arrivals map[string]int, shift int, day string) {
	dayKey := p.Day.Format("20060102")
	n := 2 + int(hash(dayKey, "cells")%3)
	used := map[string]bool{}
	for i := 0; i < n; i++ {
		h := hash(dayKey, "cell", fmt.Sprint(i))
		centre := busy[int(h%uint64(len(busy)))]
		if used[centre.IATA] {
			continue
		}
		used[centre.IATA] = true
		drawn := fmt.Sprintf("%s%s", centre.IATA, string(rune('A'+i)))
		c := Cell{
			Name: drawn + day, Lat: centre.Lat, Lon: centre.Lon,
			RadiusKM: 200 + float64(h>>8%300), Start: 6*60 + int(h>>16%(14*60)),
			Factor: 0.5 + float64(h>>24%26)/100,
		}
		c.End = c.Start + 180 + int(h>>32%180)
		if c.Start, c.End = c.Start+shift, c.End+shift; c.End <= 0 {
			// A system of the day before that ended before this day
			// began.
			continue
		}
		for _, a := range m.Airports {
			if arrivals[a.IATA] > 0 && distKM(c.Lat, c.Lon, a.Lat, a.Lon) <= c.RadiusKM {
				c.Airports = append(c.Airports, a.IATA)
			}
		}
		sort.Strings(c.Airports)
		c.Drawn = true
		// The air of a system is drawn from the name that it has on
		// each day.
		c.Air, c.Snow = p.snow(drawn, c.Airports)
		p.Weather = append(p.Weather, c)
	}
}

func distKM(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	toRad := math.Pi / 180
	dLat := (lat2 - lat1) * toRad
	dLon := (lon2 - lon1) * toRad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*toRad)*math.Cos(lat2*toRad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(a)))
}

// regulate runs the flow management over every airport under the cells:
// its arrivals in the window are held to the reduced rate. The regulation
// is a list of slots, one every 60/rate minutes; each arrival takes the
// first free slot at or after its scheduled time, first planned first
// served, and one that has to wait gets a calculated take-off time -- its
// off-block plus the wait plus the taxi -- with the weather cause. A
// flight whose cancellation the world has heard takes no slot. A flight
// that has left by `now` (minutes into the day; -1 before the day) keeps
// its fate and holds the slot it will land in: a cell that develops in
// the afternoon slots the arrivals still on the ground behind the ones in
// the air. The slot lists are kept; see slots.go for what happens to a
// slot that is given back.
func (p *Plan) regulate(m *world.Manifest, cells []Cell, now int) {
	country := map[string]string{}
	for _, a := range m.Airports {
		country[a.IATA] = a.Country
	}
	arrivalsAt := map[string][]world.Flight{}
	for _, f := range m.Flights {
		arrivalsAt[f.To] = append(arrivalsAt[f.To], f)
	}
	if p.released == nil {
		p.released = map[string]bool{}
	}
	for _, c := range cells {
		for _, ap := range c.Airports {
			arr := arrivalsAt[ap]
			if len(arr) == 0 {
				continue
			}
			// The airport's normal rate is its busiest hour of arrivals.
			perHour := map[int]int{}
			for _, f := range arr {
				perHour[(f.ArrMin/60)%24]++
			}
			normal := 0
			for _, n := range perHour {
				normal = max(normal, n)
			}
			if normal < 4 {
				continue
			}
			rate := max(1, int(math.Floor(float64(normal)*c.Factor)))
			if country[ap] == unitedStates {
				// The command centre of the United States calls a rate and
				// issues a program: see flow.go.
				p.terminal(m, Flow{Kind: KindGDP, Airport: ap, Start: c.Start, End: c.End, Factor: c.Factor, Wx: c.KindAt(ap)}, now)
				continue
			}
			reg := Regulation{Name: p.arrivalName(m, ap, c.Start), Airport: ap, Start: c.Start, End: c.End, Issued: now,
				Rate: rate, NormalRate: normal, Cause: atfm.NewCause(atfm.CauseWeather, 'A'), Mode: modeFor(country[ap])}
			reg.CauseText = reg.Cause.String()
			book := newSlotBook(float64(c.Start), 60.0/float64(rate), false)
			var held []world.Flight
			for _, f := range arr {
				if p.released[Key(f)] || p.Flights[Key(f)] == nil {
					continue
				}
				if f.ArrMin >= c.Start && f.ArrMin < c.End {
					held = append(held, f)
				}
			}
			sort.Slice(held, func(i, j int) bool {
				if held[i].ArrMin != held[j].ArrMin {
					return held[i].ArrMin < held[j].ArrMin
				}
				return Key(held[i]) < Key(held[j])
			})
			for _, f := range held {
				key := Key(f)
				pf := p.Flights[key]
				if now >= 0 && f.DepMin+pf.DepDelay <= now {
					// In the air already: it lands when it lands, and the
					// flights behind it are rationed around it.
					book.take(f, float64(f.ArrMin+pf.ArrDelay))
					book.frozen[key] = true
					continue
				}
				at := book.take(f, float64(f.ArrMin))
				if d := book.wait(f, book.slot[key], float64(f.ArrMin)); d > 0 && at > float64(f.ArrMin) {
					book.delay[key] = d
				}
			}
			reg.book = book
			reg.Flights, reg.DelayMin = book.counts()
			if reg.Flights == 0 {
				continue
			}
			p.Regulations = append(p.Regulations, reg)
			p.Summary.Regulations++
			for _, f := range held {
				if p.settle(f) {
					p.hold(f)
				}
			}
		}
	}
	p.recount()
}

// RecordedRegulation is the least number of flights that a record must
// hold into one airport in one part of the day, for one cause, before the
// plan calls it a regulation. A record gives each flight its minutes of
// airspace and of weather delay, and does not say which programme held
// it. A programme holds many flights. In the record of 26 November 2025,
// half of the 524 groups are 1 flight, and the groups of 5 or more hold 2
// in 3 of the flights: Chicago's has 235. The number is the world's.
const RecordedRegulation = 5

// recordedSlots reads the record's causes back into slots: a flight the
// record delays for the national airspace or for weather was held, and
// the plan says for which cause. Where the record holds
// RecordedRegulation flights or more together, the plan names the
// regulation and gives each its calculated take-off time. A flight held
// on its own keeps its minutes and its cause, and no regulation.
func (p *Plan) recordedSlots(m *world.Manifest) {
	icao := map[string]string{}
	for _, a := range m.Airports {
		icao[a.IATA] = a.ICAO
	}
	regs := map[string]*Regulation{}
	held := map[string][]world.Flight{}
	for _, f := range m.Flights {
		if f.Actual == nil || f.Actual.Cancelled {
			continue
		}
		var cause *atfm.Cause
		mins := 0
		switch {
		case f.Actual.Weather >= 15 && f.Actual.Weather >= f.Actual.NAS:
			cause, mins = atfm.NewCause(atfm.CauseWeather, 'A'), f.Actual.Weather
		case f.Actual.NAS >= 15:
			cause, mins = atfm.NewCause(atfm.CauseATCCapacity, 'A'), f.Actual.NAS
		default:
			continue
		}
		loc := icao[f.To]
		if loc == "" {
			loc = f.To
		}
		period := "M"
		if f.ArrMin >= 12*60 {
			period = "A"
		}
		if f.ArrMin >= 21*60 {
			period = "N"
		}
		name := fmt.Sprintf("%sA%02d%s", loc, p.Day.Day(), period)
		group := name + cause.String()
		reg := regs[group]
		if reg == nil {
			reg = &Regulation{Name: name, Airport: f.To, Start: f.ArrMin, End: f.ArrMin, Cause: cause, CauseText: cause.String(), Recorded: true}
			regs[group] = reg
		}
		// The window is the hours that its flights were due in.
		reg.Start, reg.End = min(reg.Start, (f.ArrMin/60)*60), max(reg.End, (f.ArrMin/60+1)*60)
		pf := p.Flights[Key(f)]
		pf.ATFM, pf.Cause = mins, cause
		held[group] = append(held[group], f)
		reg.Flights++
		reg.DelayMin += mins
	}
	groups := make([]string, 0, len(regs))
	for k := range regs {
		groups = append(groups, k)
	}
	sort.Strings(groups)
	for _, k := range groups {
		// Every flight that the record holds is counted, in a regulation
		// or not.
		p.Summary.Slotted += regs[k].Flights
		p.Summary.SlotDelayMin += regs[k].DelayMin
		if regs[k].Flights < RecordedRegulation {
			continue
		}
		reg := *regs[k]
		// 2 causes at 1 airport in 1 part of the day are 2 regulations,
		// and each has a name of its own.
		reg.Name = p.regName(reg.Name)
		for _, f := range held[k] {
			pf := p.Flights[Key(f)]
			pf.Regulation = reg.Name
			pf.CTOT = f.DepMin + pf.DepDelay + p.taxiOut(f.From)
		}
		p.Regulations = append(p.Regulations, reg)
	}
	p.Summary.Regulations = len(p.Regulations)
}

// regName is a regulation's name, with a number after it when the day
// already has a regulation of that name.
func (p *Plan) regName(name string) string {
	taken := func(n string) bool {
		for i := range p.Regulations {
			if p.Regulations[i].Name == n {
				return true
			}
		}
		return false
	}
	if !taken(name) {
		return name
	}
	for i := 2; ; i++ {
		if n := fmt.Sprintf("%s%d", name, i); !taken(n) {
			return n
		}
	}
}

// Replan works a line again after someone changed one of its legs: a
// cancellation, a retime, reserves called. now is the minute of the day,
// or -1 before the day. The legs that have left keep their fate and their
// crews. For the legs still to come, their own delays, slots and reserve
// callouts stand; the chain of the late aircraft, where the aircraft and
// the crews are, and the crews' legality are worked again down the line.
// A leg whose aircraft is at another airport is cancelled, and so is a
// leg whose crew now times out away from a base. It returns the legs
// whose fate changed, for the world to announce.
func (p *Plan) Replan(m *world.Manifest, carrier, tail string, now int) []world.Flight {
	if p == nil || tail == "" {
		return nil
	}
	if all, _ := p.lines(m); len(all[lineKey(carrier, tail)]) == 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rework(m, lineKey(carrier, tail), now)
}

// rotations groups a carrier's flights by tail in departure order. flies
// says a flight is in the schedule of the day, and nil has each flight.
func rotations(m *world.Manifest, flies func(world.Flight) bool) map[string][]world.Flight {
	tails := map[string][]world.Flight{}
	for _, f := range m.Flights {
		if f.Tail == "" || (flies != nil && !flies(f)) {
			continue
		}
		tails[f.Carrier+"/"+f.Tail] = append(tails[f.Carrier+"/"+f.Tail], f)
	}
	for k := range tails {
		legs := tails[k]
		sort.Slice(legs, func(i, j int) bool { return legs[i].DepMin < legs[j].DepMin })
		tails[k] = legs
	}
	return tails
}

// The crews. A line's day is cut into duties as scheduled: a duty runs as
// many legs as Part 117 allows, then a fresh crew takes the aircraft. A
// long-haul leg is a duty of its own, flown augmented. When the plan has a
// roster, each duty is staffed by name, and a duty no legal crew can be
// found for is cancelled for crew. Then each duty is checked again with
// the day's delays (and, with a roster, against the named crew's own
// history): one that only fits on the two-hour extension is noted, and one
// that does not fit at all is either rescued by a reserve crew where one
// answers -- at the carrier's hub without a roster, at a crew base with
// reserves left with one -- or cancelled for crew, a carrier-caused
// cancellation, code A. On a recorded day the duties are reported and
// nothing is cancelled: the record already says what did not fly. The
// exception is a duty that the record kept and a change to the day breaks;
// see record.go. The pass that does this is in lines.go.

// cutDuty is one duty of a tail's day as scheduled: the legs, by index.
type cutDuty struct {
	idx  []int
	long bool
}

// cut divides a tail's legs into duties as scheduled.
func (p *Plan) cut(legs []world.Flight) []cutDuty {
	var out []cutDuty
	var cur crew.Duty
	var idx []int
	flush := func() {
		if len(idx) > 0 {
			out = append(out, cutDuty{idx: idx})
			idx = nil
		}
	}
	for i, f := range legs {
		leg := crew.Leg{Flight: f.Carrier + f.Number, Depart: p.at(f.DepMin), Arrive: p.at(f.ArrMin)}
		// A long-haul leg flies with an augmented crew: relief pilots and
		// rest on board, its own duty, outside Table B (Part 117 Table C
		// allows up to seventeen hours with four pilots). The unaugmented
		// tables would cancel every eleven-hour flight.
		if f.ArrMin-f.DepMin >= LongHaulMin {
			flush()
			out = append(out, cutDuty{idx: []int{i}, long: true})
			continue
		}
		if len(idx) > 0 {
			trial := cur
			trial.Legs = append(append([]crew.Leg(nil), cur.Legs...), leg)
			if v := trial.Check(); !v.Legal || v.Extended {
				flush()
			}
		}
		if len(idx) == 0 {
			cur = crew.Duty{Rules: crew.Part117, Report: p.report(f.Carrier, f.DepMin), Release: Release}
		}
		cur.Legs = append(cur.Legs, leg)
		idx = append(idx, i)
	}
	flush()
	return out
}

func (p *Plan) at(min int) time.Time { return p.Day.Add(time.Duration(min) * time.Minute) }

// The times a duty is described at: the schedule's, the day's as it now
// stands, or the record's.
const (
	asScheduled = iota
	asFlown
	asRecorded
)

// ref describes a duty to the roster: some of its legs, at scheduled times,
// as the day has them, or as the record has them. The duty has the name
// that it was cut with, on whichever aircraft the legs are. A leg that the
// crew flies on another aircraft after the stint that is worked is
// described at its scheduled time. The line of that aircraft is worked
// after this one, with the crew as this line leaves it, and its fate must
// not decide what this line does: the 2 lines would then have no answer
// that stands.
func (p *Plan) ref(dr *dutyRun, idx []int, relief int, times int, report time.Time) DutyRef {
	legs := dr.legs
	f := legs[idx[0]]
	r := DutyRef{Carrier: f.Carrier, Tail: dr.tail, N: dr.n, Relief: relief, LongHaul: dr.d.long, Equipment: f.Equipment, Seats: f.Seats, From: f.From, To: legs[idx[len(idx)-1]].To, Ends: f.From}
	r.Duty = crew.Duty{Rules: crew.Part117, Report: report, Release: Release}
	for _, i := range idx {
		g := legs[i]
		pf := p.Flights[Key(g)]
		r.Keys = append(r.Keys, Key(g))
		r.Tails = append(r.Tails, g.Tail)
		fate := *pf
		if rec, ok := p.rec[Key(g)]; ok && times == asRecorded {
			fate = rec
		}
		times := times
		if times == asFlown && i >= dr.hi {
			if fate.Cancelled && (!fate.own() || p.released[Key(g)]) {
				continue
			}
			times = asScheduled
		}
		if times != asScheduled && fate.Cancelled {
			continue
		}
		dep, arr := g.DepMin, g.ArrMin
		if times != asScheduled {
			dep, arr = dep+fate.DepDelay, arr+fate.ArrDelay
		}
		r.Duty.Legs = append(r.Duty.Legs, crew.Leg{Flight: g.Carrier + g.Number, Depart: p.at(dep), Arrive: p.at(arr)})
		r.Seats = max(r.Seats, g.Seats)
		if r.Ends = g.To; times != asScheduled && fate.Divert != "" {
			r.Ends = fate.Divert
		}
	}
	return r
}
