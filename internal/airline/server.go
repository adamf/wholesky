package airline

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/ui"
)

// CarrierInfo is one carrier as the lobby lists it.
type CarrierInfo struct {
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Hub     string    `json:"hub"`
	Flights int       `json:"flights"`
	Seat    *Seat     `json:"seat,omitempty"`
	Score   Scorecard `json:"score"`
	// External says someone's own jetway node flies the carrier, not
	// this world. World names the joined world a carrier belongs to, when
	// it is not this one.
	External bool   `json:"external,omitempty"`
	World    string `json:"world,omitempty"`
}

// FlightState is one of the carrier's flights today as the seat sees it.
type FlightState struct {
	Flight string `json:"flight"`
	From   string `json:"from"`
	To     string `json:"to"`
	STD    string `json:"std"`
	ETD    string `json:"etd"`
	STA    string `json:"sta"`
	// DelayMin is the departure delay the day holds for the flight; Status
	// is where it is: scheduled, open (check-in), boarding, departed,
	// landed, cancelled.
	DelayMin int    `json:"delay_min"`
	Status   string `json:"status"`
	// Days is the days of the week on which the flight flies, as the
	// digits 1 for Monday to 7 for Sunday; empty is each day. Off says the
	// schedule does not have the flight on this day of the week, and
	// Status is then "off": the flight is not flown, sold or counted.
	Days string `json:"days,omitempty"`
	Off  string `json:"off,omitempty"`
	Tail string `json:"tail,omitempty"`
	Type string `json:"type,omitempty"`
	// Operator is the carrier that flies the flight for this one, with
	// its own aircraft and crews. Empty when the carrier flies it itself.
	Operator string `json:"operator,omitempty"`
	Seats    int    `json:"seats"`
	// Cabins is the configuration of the aircraft: the seats of each
	// cabin from the front, as F8C52W28Y216. F is first, C business, W
	// premium economy and Y the main cabin.
	Cabins  string `json:"cabins,omitempty"`
	Booked  int    `json:"booked"`
	Boarded int    `json:"boarded,omitempty"`
	Revenue int64  `json:"revenue"`
	// The day's account of the flight, as the panel has it.
	Delay string `json:"delay,omitempty"`
	Slot  string `json:"slot,omitempty"`
	// SlotMin is the minutes that flow management holds the flight at its
	// gate, and Regulation the regulation or the program that holds it.
	// Program is the kind of a program of the command centre of the
	// United States: gdp, gs, afp, mit or reroute. It is empty for a
	// regulation of the Network Manager. EDCT is then the flight's expect
	// departure clearance time, and CTA its controlled time at the airport
	// or at the entry of the airspace. RouteMin is the minutes of flying
	// that a route around an airspace adds, for the reroute or the program
	// RouteFor.
	SlotMin    int    `json:"slot_min,omitempty"`
	Regulation string `json:"regulation,omitempty"`
	Program    string `json:"program,omitempty"`
	EDCT       string `json:"edct,omitempty"`
	CTA        string `json:"cta,omitempty"`
	RouteMin   int    `json:"route_min,omitempty"`
	RouteFor   string `json:"route_for,omitempty"`
	// Airport is what the airports of the day do to the flight: its taxi
	// times, and its wait for the runway beyond its schedule's. TaxiOut
	// and TaxiIn are the minutes from its gate to its take-off and from
	// its landing to its gate, RunwayWait the minutes that it waits in the
	// queue for the runway beyond its schedule's wait, and GateHold the
	// minutes that the tower holds it at its gate for that queue.
	Airport    string `json:"airport,omitempty"`
	TaxiOut    int    `json:"taxi_out,omitempty"`
	TaxiIn     int    `json:"taxi_in,omitempty"`
	RunwayWait int    `json:"runway_wait,omitempty"`
	GateHold   int    `json:"gate_hold,omitempty"`
	// GateWait is the minutes that the flight waits after its landing for
	// a gate at the airport where it lands. They are in its arrival delay
	// and in TaxiIn. RemoteStand says the desk sent it to a remote stand
	// when it had waited 60 minutes.
	GateWait    int  `json:"gate_wait,omitempty"`
	RemoteStand bool `json:"remote_stand,omitempty"`
	// Bus is the minutes that a bus takes from the remote stand to the
	// terminal with the flight's passengers: they are in its arrival delay
	// and in TaxiIn. Gate is the size of the gate that its aircraft has
	// where it lands, narrow or wide, when it has one. GateChoice is what a
	// seat chose for it when no gate is free: wait or remote.
	Bus        int    `json:"bus,omitempty"`
	Gate       string `json:"gate,omitempty"`
	GateChoice string `json:"gate_choice,omitempty"`
	// Stand is the minutes later that the flight leaves because a tug took
	// its aircraft off its gate to a remote stand for an arrival: they are
	// in its departure delay. TowAt is the time at which the tug has the
	// aircraft off the gate, as HHMM.
	Stand int    `json:"stand,omitempty"`
	TowAt string `json:"tow_at,omitempty"`
	// DeIce is the minutes that the flight keeps its gate for de-icing:
	// its wait for a pad and the de-icing. They are in its departure
	// delay. DeIced is the times that it is de-iced.
	DeIce  int `json:"deice,omitempty"`
	DeIced int `json:"deiced,omitempty"`
	// Fix is the minutes that the flight waits at its gate for the work on
	// a defect of its aircraft. They are in its departure delay.
	Fix int `json:"fix,omitempty"`
	// DeIceHold is the minutes of DeIce for which the carrier's policy held
	// the flight at its gate before a de-icing. DeIceCost is what its
	// de-icings cost, in cents: the fluid and the service of each.
	DeIceHold int   `json:"deice_hold,omitempty"`
	DeIceCost int64 `json:"deice_cost,omitempty"`
	// NightHold is the minutes that the operations desk holds the flight
	// at its gate for the night rule of the airport NightAt, and Divert
	// the airport where the flight lands in place of its own, which that
	// rule closes to it.
	NightHold int    `json:"night_hold,omitempty"`
	NightAt   string `json:"night_at,omitempty"`
	Divert    string `json:"divert,omitempty"`
	// Diversion is what becomes of the passengers of a flight that lands
	// at the airport Divert, and what it costs.
	Diversion *Diversion `json:"diversion,omitempty"`
	// Release is the dispatch release of the flight in 1 line: its
	// alternate, its route, its fuel and its take-off weight. Alternate is
	// the alternate, and AlternateRequired says the rules require one with
	// the day's weather. FuelKg is the fuel at the gate, TakeOffKg the
	// take-off weight and MaxTakeOffKg its limit, in kilograms. LeftKg is
	// the cargo and the bags that the flight leaves behind. AirHold is the
	// minutes that the flight holds in the air, and flies to its alternate,
	// when its destination takes no landing. The dispatch desk has the
	// release in full (dispatch.go).
	Release           string `json:"release,omitempty"`
	Alternate         string `json:"alternate,omitempty"`
	AlternateRequired bool   `json:"alternate_required,omitempty"`
	FuelKg            int    `json:"fuel_kg,omitempty"`
	TakeOffKg         int    `json:"takeoff_kg,omitempty"`
	MaxTakeOffKg      int    `json:"max_takeoff_kg,omitempty"`
	LeftKg            int    `json:"left_kg,omitempty"`
	AirHold           int    `json:"air_hold,omitempty"`
	Crew              string `json:"crew,omitempty"`
	// CrewWait is the minutes that the flight waits at its gate for its
	// crew, which comes off a late flight of another aircraft. The crew
	// line names that flight.
	CrewWait int `json:"crew_wait,omitempty"`
	// CrewKept says the crew that came in on the flight's aircraft stayed
	// with it, where another crew was to take it, and why: "absent" when
	// that crew does not come, "late" when it is more than 90 minutes
	// late, and "other" when the cause is at the flight that this crew was
	// to take. The crew line says it in words.
	CrewKept    string `json:"crew_kept,omitempty"`
	Retimed     string `json:"retimed,omitempty"`
	Substituted string `json:"substituted,omitempty"`
	Rushed      string `json:"rushed,omitempty"`
	// CabinMoves is the passengers of a flight that has left who flew in
	// another cabin than the one that they booked because their cabin had
	// no seat, in words: how many, from which cabin to which, and why. A
	// seat that a passenger bought and a seat that the carrier gave to a
	// member are not among them.
	CabinMoves string `json:"cabin_moves,omitempty"`
	Cancelled  string `json:"cancelled,omitempty"`
	// Reinstated says the flight was cancelled today and put back, with
	// the passengers who stayed on it and those who were moved.
	Reinstated string `json:"reinstated,omitempty"`
}

// Diversion is a flight that lands at another airport than its own, and
// what becomes of its passengers.
type Diversion struct {
	Flight string `json:"flight"`
	Board  string `json:"board"`
	// At is the airport where the flight lands, To its own airport, and
	// KM the great circle between the 2.
	At string `json:"at"`
	To string `json:"to"`
	KM int    `json:"km"`
	// How is the way on of the passengers: road, or flown on when their
	// own airport opens.
	How string `json:"how"`
	// Landed is when the flight is at its gate at At, and There when the
	// passengers are at To, both as HHMM. Late is the minutes from the
	// scheduled arrival to There.
	Landed string `json:"landed"`
	There  string `json:"there"`
	Late   int    `json:"late"`
	// Passengers is the passengers on the flight, and Where says where
	// they are now.
	Passengers int    `json:"passengers"`
	Where      string `json:"where"`
	// Cost is what the way on costs the carrier, and Owed what the law
	// owes the passengers for the time at which they arrive, in cents.
	Cost int64 `json:"cost"`
	Owed int64 `json:"owed"`
	// Text is all of it in words.
	Text string `json:"text"`
}

// Scorecard is how a carrier's day is going, in money and punctuality.
// Costs are the world's own shape of an airline's cost base -- block hours
// by aircraft class, delay minutes, cancellations, reserve callouts, bags
// mishandled -- and are labelled as such; the point is the comparison
// between carriers run by people and carriers run by the autopilot.
type Scorecard struct {
	Carrier    string  `json:"carrier"`
	Flights    int     `json:"flights"`
	Flown      int     `json:"flown"`
	Cancelled  int     `json:"cancelled"`
	Remaining  int     `json:"remaining"`
	OnTime     int     `json:"on_time"`
	OTP        float64 `json:"otp"`
	DelayMin   int     `json:"delay_min"`
	Passengers int     `json:"passengers"`
	Seats      int     `json:"seats"`
	LoadFactor float64 `json:"load_factor"`
	// Revenue is the fares of the flights that have left, with the
	// extras of their passengers. A fare is revenue when the flight
	// leaves, and not when the ticket is sold. Unflown is the fares sold
	// for the flights that are still to leave: in an airline's accounts
	// it is the air traffic liability. The fares of a cancelled flight
	// are counted when it is cancelled, with the refunds and the seats on
	// other carriers that are their cost.
	Revenue int64 `json:"revenue"`
	Unflown int64 `json:"unflown"`
	// CostShare is the share of the cost table of the United States that
	// the carrier's cost without fuel is held to, and CostShareFrom where
	// the share is from: the carrier's own report, the reports of the
	// carriers of its region, or an estimate. A margin whose share is an
	// estimate is an estimate.
	CostShare     float64          `json:"cost_share,omitempty"`
	CostShareFrom string           `json:"cost_share_from,omitempty"`
	Cost          int64            `json:"cost"`
	Profit        int64            `json:"profit"`
	Margin        float64          `json:"margin"`
	Costs         map[string]int64 `json:"costs"`
	// Score is the composite the leaderboard ranks by: margin points plus
	// punctuality points less a penalty per cancellation.
	Score float64 `json:"score"`
	Bags  struct {
		Rushed, Mishandled int
	} `json:"bags"`
	Slots    int `json:"slots"`
	Reserves int `json:"reserves"`
	// Misconnected is the passengers who missed a connection onto one of
	// the carrier's departures because their inbound flight was late.
	Misconnected int `json:"misconnected"`
	// Ancillary is what the carrier's passengers bought beside the seat,
	// in cents: bags, seats, and what they took on board. Extras is the
	// same by service. For every carrier but an ultra-low-cost one it is
	// part of Revenue on top of the fares. An ultra-low-cost carrier's
	// ticket price stands for the fare and the extras together, so there
	// it is a part of the fares already counted.
	Ancillary int64            `json:"ancillary"`
	Extras    map[string]int64 `json:"extras,omitempty"`
	// Denied is the passengers with a confirmed booking who came for a
	// flight and were denied boarding, and Volunteers those of them who
	// gave up the seat for the carrier's offer.
	Denied     int `json:"denied"`
	Volunteers int `json:"volunteers"`
	// Cabins is what the carrier's airports did with the cabins in front.
	Cabins CabinMoves `json:"cabins"`
	// NoShows is the passengers who did not come for a flight that left,
	// and what the carrier did with their bookings.
	NoShows   NoShows `json:"no_shows"`
	Decisions int     `json:"decisions"`
	Defaulted int     `json:"defaulted"`
	// Sales is where the carrier's tickets were sold and what the selling
	// cost and collected.
	Sales Sales `json:"sales"`
}

// NoShows is a carrier's passengers of the day who did not check in or did
// not come to the gate, in the bookings of the carrier's own book. Policy
// is what the carrier does with their later flights: cancel the rest, or
// keep the rest. Passengers is those passengers and Bookings their
// bookings. Cancelled is the later flights that the carrier cancelled for
// them, Seats the seats on its own flights that went back to sale, and
// Told the messages to other carriers that fly a later flight. Kept is
// the fares of the coupons that the passengers did not use and that the
// carrier keeps, in cents. Refunded is the fares that it paid back because
// the fare has a refund, in cents: it is in the cost line refunds.
// Elsewhere is the passengers who did not come and whose booking another
// system holds.
type NoShows struct {
	Policy     string `json:"policy"`
	Passengers int    `json:"passengers"`
	Bookings   int    `json:"bookings"`
	Cancelled  int    `json:"cancelled"`
	Seats      int    `json:"seats"`
	Told       int    `json:"told"`
	Kept       int64  `json:"kept"`
	Refunded   int64  `json:"refunded"`
	Elsewhere  int    `json:"elsewhere"`
}

// Sales is a carrier's selling: its tickets by channel, what it kept on
// coupons its partners flew, what it paid partners on coupons it flew
// for them, and the taxes it collected for governments and airports,
// which are not its revenue.
type Sales struct {
	Tickets  int            `json:"tickets"`
	Channels map[string]int `json:"channels,omitempty"`
	Kept     int64          `json:"kept_from_partners"`
	Paid     int64          `json:"paid_to_partners"`
	// Pooled is what the carrier received from its joint ventures' pools,
	// or below nothing what it paid into them.
	Pooled int64 `json:"joint_venture"`
	// Carried is what the carrier billed the other carriers whose
	// passengers it flew after they had moved them to it: a cancelled
	// flight, or a long delay. It is in the revenue. The other carrier has
	// the same amount as the cost "seats on other carriers".
	Carried int64 `json:"carried_for_others,omitempty"`
	Taxes   int64 `json:"taxes_collected"`
	// Brands is the day's bookings on the carrier's flights by the brand
	// of their fare, where the carrier sells by brand: the passengers of
	// each brand on each leg, and what the legs earn of their fares, in
	// cents. It is of every flight of the day, flown or not.
	Brands map[string]BrandSales `json:"brands,omitempty"`
	// Groups is the day's groups, in a world where groups ask for space.
	Groups *GroupSales `json:"groups,omitempty"`
	// Loyalty is the day of the carrier's frequent flyer programme, in a
	// world with programmes: the members booked by tier, the miles that
	// they earned and what those are in the accounts (the cost line miles
	// earned), the seats booked with awards, the miles that those cost
	// and what they are in the accounts (revenue when the flights leave),
	// the members who wanted an award and those who found no award seat,
	// the members whom the programme brought, the fare value of the
	// members' own travel, what the partners paid for miles with its part
	// that is revenue of the day and its part that is a liability, and
	// the upgrades.
	Loyalty *loyalty.Sales `json:"loyalty,omitempty"`
}

// GroupSales is a carrier's groups of the day. Asked is the groups that
// asked for space, and Accepted, Countered and Refused the carrier's
// answers. Declined is the groups that did not take a counter-offer.
// Groups is the groups that held seats, and Seats the seats that they
// held. Early is the seats that they gave back before their names were
// due, Late those given back after, and TooLate the late seats that left
// empty. Passengers is the group passengers booked at departure. Fares
// is what the groups paid, in cents: the fares of those passengers and
// the fares of the seats given back late.
type GroupSales struct {
	Asked      int   `json:"asked"`
	Accepted   int   `json:"accepted"`
	Countered  int   `json:"countered"`
	Refused    int   `json:"refused"`
	Declined   int   `json:"declined"`
	Groups     int   `json:"groups"`
	Seats      int   `json:"seats"`
	Early      int   `json:"given_back_early"`
	Late       int   `json:"given_back_late"`
	TooLate    int   `json:"too_late"`
	Passengers int   `json:"passengers"`
	Fares      int64 `json:"fares"`
}

// BrandSales is the bookings of 1 brand.
type BrandSales struct {
	Passengers int   `json:"passengers"`
	Fares      int64 `json:"fares"`
}

// Rank fills the derived figures. The composite is set by
// RankAgainstTheWorld once every carrier is in hand, because a day's
// revenue only means something against the day's: an unfilled world
// leaves every carrier in the red and a two-flight carrier with one
// lucky sale on top.
func (s *Scorecard) Rank() {
	s.Profit = s.Revenue - s.Cost
	if s.Revenue > 0 {
		s.Margin = float64(s.Profit) / float64(s.Revenue)
	}
	if s.Flown > 0 {
		s.OTP = float64(s.OnTime) / float64(s.Flown)
	}
	if s.Seats > 0 {
		s.LoadFactor = float64(s.Passengers) / float64(s.Seats)
	}
	s.Score = 50*s.OTP + 50*s.completion() - 2*float64(s.Cancelled)
}

// completion is the share of the carrier's day that flew or will.
func (s *Scorecard) completion() float64 {
	if s.Flights == 0 {
		return 0
	}
	return 1 - float64(s.Cancelled)/float64(s.Flights)
}

// RankAgainstTheWorld sets every carrier's composite against the whole
// table: punctuality and completion as before, plus how the carrier's
// revenue per seat flown stands against the world's, worth up to fifty
// points either way, and a small weight for having flown at all so a
// two-flight carrier cannot lead five hundred.
func RankAgainstTheWorld(rows []CarrierInfo) {
	var rev, seats int64
	for _, c := range rows {
		rev += c.Score.Revenue
		seats += int64(c.Score.Seats)
	}
	world := 0.0
	if seats > 0 {
		world = float64(rev) / float64(seats)
	}
	for i := range rows {
		sc := &rows[i].Score
		rel := 0.0
		if world > 0 && sc.Seats > 0 {
			rel = float64(sc.Revenue)/float64(sc.Seats)/world - 1
			rel = math.Max(-1, math.Min(1, rel))
		}
		size := math.Min(1, float64(sc.Flown)/20) // full weight from twenty flights flown
		sc.Score = size*(50*sc.OTP+50*sc.completion()+50*rel) - 2*float64(sc.Cancelled)
	}
}

// CabinMoves is the passengers of a day who sit in another cabin than
// the one that they booked first.
type CabinMoves struct {
	// MovedUp is the passengers who flew in a cabin in front of the
	// booked one because the booked cabin had no seat, or because a
	// smaller aircraft took the flight. MovedDown is those who flew in a
	// cabin behind it. The carrier owes each of those a part of the fare,
	// which is the cost "downgrades".
	MovedUp   int `json:"moved_up"`
	MovedDown int `json:"moved_down"`
	// UpgradesSold is the seats in the next cabin in front that the
	// carrier sold to passengers of the cabin behind, before the day and
	// at check-in. UpgradeCents is what they paid, in cents. It is in the
	// extras under UPG.
	UpgradesSold int   `json:"upgrades_sold"`
	UpgradeCents int64 `json:"upgrade_cents"`
	// UpgradesGiven is the seats in front that the carrier gave to
	// members with standing.
	UpgradesGiven int `json:"upgrades_given"`
}

// Action is a lever pulled.
type Action struct {
	Kind string `json:"kind"`
	// Flight and Board name the departure most actions act on.
	Flight string `json:"flight,omitempty"`
	Board  string `json:"board,omitempty"`
	// Minutes is a retime's delay, or the delay with which a flight that
	// is put back leaves; Class and Status a booking class and
	// the status to force it to (closed "C", open "" ); Multiplier the
	// fares' factor over the filing; Reason free text for the record.
	Minutes    int     `json:"minutes,omitempty"`
	Class      string  `json:"class,omitempty"`
	Status     string  `json:"status,omitempty"`
	Multiplier float64 `json:"multiplier,omitempty"`
	// From and To are the 2 ends of a market, for the fares, the strategy
	// and the grow levers. With neither, the fares lever is for each
	// market that the carrier files. 1 of the 2 alone is refused.
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Count is how many standby crews; Unit and Choice answer a union
	// (pilots, flight attendants, ground; accept, counter, refuse); Policy
	// names the operations centre's plan for the forecast.
	Count int `json:"count,omitempty"`
	// Row is the rows in front of the movable divider of a cabin, for the
	// lever divider. 0 is a value: the aircraft then has 1 cabin.
	Row    int    `json:"row,omitempty"`
	Unit   string `json:"unit,omitempty"`
	Choice string `json:"choice,omitempty"`
	Policy string `json:"policy,omitempty"`
	// Tail names an aircraft for a swap or a ferry, in place of a flight
	// that it is to fly. With is the other aircraft of a swap, as a tail
	// or as a flight, and WithBoard that flight's boarding point.
	Tail      string `json:"tail,omitempty"`
	With      string `json:"with,omitempty"`
	WithBoard string `json:"with_board,omitempty"`
	// Days is the days of the week on which a service that is ordered
	// flies, as the digits 1 for Monday to 7 for Sunday: 13457 is each day
	// but Tuesday and Saturday. Empty is each day.
	Days string `json:"days,omitempty"`
	// Protect, Overbook and Floor are a revenue management strategy: the
	// lean on the seats held back for higher fares, the lean on the
	// bookings taken over the seats, and the lowest class sold. A field
	// that is not given leaves what the scope has.
	Protect  *float64 `json:"protect,omitempty"`
	Overbook *float64 `json:"overbook,omitempty"`
	Floor    *string  `json:"floor,omitempty"`
	// Overflow is the strategy lever's share of the seats expected empty
	// in front that the main cabin may sell over its own seats.
	Overflow *float64 `json:"overflow,omitempty"`
	// The offer of a seat in the next cabin in front, for the upgrades
	// lever: the price before the day and the price at check-in, each as
	// a share of the difference of the lowest fares of the 2 cabins, the
	// days before departure of the offer, the seats of each cabin kept
	// out of it, and who has a free seat first at the airport.
	Price   *float64 `json:"price,omitempty"`
	Before  *int     `json:"before,omitempty"`
	CheckIn *float64 `json:"check_in,omitempty"`
	Keep    *int     `json:"keep,omitempty"`
	First   string   `json:"first,omitempty"`
	// Step is the price of a brand over the fare as filed, for the brand
	// lever: a share of the market's lowest regular fare. Unit names the
	// brand and Class its cabin.
	Step *float64 `json:"step,omitempty"`
	// Plan is a whole revenue management plan, for the plan lever: the
	// strategies, the rules of the analyst's own, the forecaster and
	// whether the network programme prices the legs, and the ladder of
	// brands.
	Plan PlanJSON `json:"plan,omitempty"`
}

// PlanJSON is a revenue management plan as a lever carries it: a JSON
// object, which the world reads and checks. A form sends the plan as
// text, so a string that holds the object is read as the object.
type PlanJSON map[string]any

// UnmarshalJSON reads the object, or a string that holds it.
func (p *PlanJSON) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var text string
		if err := json.Unmarshal(b, &text); err != nil {
			return err
		}
		if b = bytes.TrimSpace([]byte(text)); len(b) == 0 {
			*p = nil
			return nil
		}
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("a plan is a JSON object: %w", err)
	}
	*p = m
	return nil
}

// Field is one thing an action needs, as a form asks for it.
type Field struct {
	// Name is the action's JSON field. Label is what a form calls it and
	// Hint an example. Type is number or select; text when empty.
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Hint    string   `json:"hint,omitempty"`
	Type    string   `json:"type,omitempty"`
	Options []string `json:"options,omitempty"`
	// Optional says the action works without it.
	Optional bool `json:"optional,omitempty"`
}

// ActionInfo describes a lever: the department it belongs to, what it
// needs and what it does.
type ActionInfo struct {
	Kind       string  `json:"Kind"`
	Department string  `json:"department"`
	Label      string  `json:"label"`
	Needs      string  `json:"Needs"`
	About      string  `json:"About"`
	Fields     []Field `json:"fields"`
	// Danger marks a lever that a form confirms before it sends.
	Danger bool `json:"danger,omitempty"`
	// Class is the class of thing that the lever moves, for a lever that
	// is a move of a machine of internal/laws: its answer says "done" with
	// the moves that were made (refusal.go). It is empty for a lever that
	// sets a value and moves no thing of a class, such as a fare or a
	// policy, and for a lever that its stream has not moved to a machine.
	Class laws.Class `json:"class,omitempty"`
}

var (
	fFlight = Field{Name: "flight", Label: "flight", Hint: "UA0117"}
	fBoard  = Field{Name: "board", Label: "from", Hint: "ORD"}
)

// Actions a seat can take, with what each needs.
var Actions = []ActionInfo{
	{"cancel", "ops", "Cancel a flight", "flight, board, reason", "cancel the departure. An ASM CNL goes to distribution, the airport is informed, the flight plan is withdrawn, and IROPS reprotects the passengers",
		[]Field{fFlight, fBoard, {Name: "reason", Label: "reason", Hint: "cancelled by operations", Optional: true}}, true, laws.ClassFlight},
	{"reinstate", "ops", "Reinstate a cancelled flight", "flight, board, optionally minutes", "put back a flight that the day cancelled: a seat, the desk or the plan. With minutes it leaves that much later than its schedule. It must leave 45 minutes from now or later: its check-in opens again. The plan works the leg again, and the flight flies only if its aircraft and a crew are there and no night rule stops it: if not, the answer says why and nothing is announced. An ASM RIN goes to distribution, the airport opens the flight again, the flight plan is filed again and the flight asks for its slot again. The passengers who were moved to other flights stay there, and those who are still on the flight fly on it: the answer counts both. A flight that the record of a recorded day cancelled is not put back",
		[]Field{fFlight, fBoard, {Name: "minutes", Label: "minutes late", Hint: "60", Type: "number", Optional: true}}, false, laws.ClassFlight},
	{"retime", "ops", "Retime a flight", "flight, board, minutes", "give the flight a time: it leaves that many minutes after its schedule, more than it has or fewer, and 0 is its schedule. The flight cannot leave before the present, its aircraft, its crew or its slot: the refusal then says what holds it and the soonest time. Each party hears the time that the flight then has, each time that it moves: distribution as an ASM TIM, the airport, and the passengers of your own book. A passenger whose delay is then long enough for the money back answers again. The same time again changes nothing, and is refused",
		[]Field{fFlight, fBoard, {Name: "minutes", Label: "minutes late", Hint: "45", Type: "number"}}, false, laws.ClassFlight},
	{"substitute", "ops", "Substitute the aircraft", "flight, board", "replace the aircraft with a smaller type. The cabin is re-seated and distribution receives an ASM EQT",
		[]Field{fFlight, fBoard}, false, laws.ClassFlight},
	{"class", "pricing", "Close or reopen a class", "flight, board, class, status", "close a booking class on the departure (status C) or return it to the ladder (empty status)",
		[]Field{fFlight, fBoard, {Name: "class", Label: "class", Hint: "K"}, {Name: "status", Label: "set it", Type: "select", Options: []string{"C", ""}}}, false, laws.ClassCabin},
	{"fares", "pricing", "Move the fares", "multiplier, optionally from and to", "multiply the carrier's fares. With from and to, the 2 ends of a market that the carrier flies, the lever moves the fares of that market in both directions. With neither it moves the fares of each market of the carrier. from with no to, or to with no from, is refused: half of a market is not each market. multiplier is over the filing: 0.9 is a sale, 1.2 a premium, and 0 restores the filing. It is 0, or from 0.1 to 10. The multiplier of a market stands over the multiplier of the carrier: with 0.8 for each market and 0.9 for 1 market, the fares of that market are at 0.72. Fares above the filing lose price-sensitive passengers. The answer says the multiplier in force, and the fares tool has each one",
		[]Field{{Name: "multiplier", Label: "multiplier", Hint: "0.95", Type: "number"}, {Name: "from", Label: "market from", Hint: "ORD", Optional: true}, {Name: "to", Label: "to", Hint: "DEN", Optional: true}}, false, ""},
	{"fuelfares", "pricing", "Set the fuel part of the fares", "count, or status off, or status clear", "set the share of the change in the cost of jet fuel that your prices carry. count is the per cent, from 1 to 200: 100 is the change in the cost of the fuel that you burn for a passenger, and it is the rule of the autopilot. status off carries none of it, and status clear goes back to the rule. The world compares what you pay for a gallon over 60 days, with your hedges, with what carriers paid in the months that the fares are of, in whole steps of 15 cents. Each fare of a flight has the amount, the same for each class, and the amount follows the distance. A ticket that is sold keeps its price. A traveller measures what to pay from the lowest regular fare with the fuel part of the market, which is the mean of what its carriers carry at 100. A higher price loses the travellers who will not pay it, and a carrier that carries less than its rivals takes travellers from them. The economy tool has the amounts (fuel.fares)",
		[]Field{{Name: "count", Label: "per cent of the change in the cost of fuel", Hint: "100", Type: "number", Optional: true}, {Name: "status", Label: "or", Type: "select", Options: []string{"", "off", "clear"}, Optional: true}}, false, ""},
	{"authorize", "pricing", "Hold a class's limit", "flight, board, class, count", "hold a booking class's authorisation on the departure at count bookings, over what the optimiser sets: the class and every class below it may hold that many. The ladder stays nested around the hold. The hold ends with the day, or when it is lifted",
		[]Field{fFlight, fBoard, {Name: "class", Label: "class", Hint: "K"}, {Name: "count", Label: "bookings", Hint: "20", Type: "number"}}, false, laws.ClassCabin},
	{"capacity", "pricing", "Hold a cabin's limit", "flight, board, count, optionally class", "hold the bookings a cabin may take on the departure at count: over its seats is overbooking by hand, under them holds seats back. class names the cabin (Y, W, C or F), Y when not given. No more than a fifth over the seats",
		[]Field{fFlight, fBoard, {Name: "count", Label: "bookings", Hint: "186", Type: "number"}, {Name: "class", Label: "cabin", Type: "select", Options: []string{"Y", "W", "C", "F"}, Optional: true}}, false, laws.ClassCabin},
	{"lift", "pricing", "Lift the holds on a flight", "flight, board", "take every hold and every forced class status off the departure, and give it back to the optimiser",
		[]Field{fFlight, fBoard}, false, laws.ClassCabin},
	{"divider", "pricing", "Move the divider of a cabin", "flight, board, row", "put the movable divider of the aircraft behind row: the rows in front are business, with 4 seats sold of a row of 6, and the rows behind are the main cabin. The 2 cabins change their seats in 1 step, for the day, and the bookings stay. Refused for an aircraft with no divider, for a row that the layout does not have, and when a cabin has more seats sold than it would have. Read rm_flight for the row of now and the most",
		[]Field{fFlight, fBoard, {Name: "row", Label: "rows in front", Hint: "8", Type: "number"}}, false, laws.ClassCabin},
	{"strategy", "pricing", "Set the booking strategy", "protect, overbook, floor or overflow, for a flight (flight, board), a market (from, to) or every flight, optionally class for 1 cabin", "lean on what each flight's own record sets, from now on: for the day's selling at once and for each later day's booking window. protect multiplies the seats held back for higher fares (1 as the record sets, 0 first come first served, 1.5 half as many again). overbook multiplies the bookings taken over the seats (0 none, 1 as the record of who came sets). floor is the lowest class sold. Name a flight, or a market in both directions, or neither for all the carrier's flights; the narrowest stands. class names 1 cabin (F, C, W or Y): a strategy for a cabin stands over each strategy with no cabin. A carrier overbooks its main cabin alone, and overbook with class C, W or F makes it overbook that cabin by its own record of who came. overflow is of the main cabin: the share, from 0 to 1, of the seats that the records expect empty in the cabins in front that the main cabin may sell over its own seats in the last 7 days. The airport seats those passengers in front, and denies boarding when the front fills. status clear takes the scope's strategy away. Try it first with the what-if of the revenue management desk",
		[]Field{{Name: "protect", Label: "protect ×", Hint: "1.2", Type: "number", Optional: true}, {Name: "overbook", Label: "overbook ×", Hint: "1", Type: "number", Optional: true}, {Name: "floor", Label: "lowest class sold", Hint: "Q", Optional: true},
			{Name: "overflow", Label: "overflow, share of the empty seats in front", Hint: "0.5", Type: "number", Optional: true}, {Name: "class", Label: "cabin", Type: "select", Options: []string{"", "Y", "W", "C", "F"}, Optional: true},
			{Name: "from", Label: "market from", Hint: "ORD", Optional: true}, {Name: "to", Label: "to", Hint: "DEN", Optional: true}, {Name: "flight", Label: "or flight", Hint: "UA0117", Optional: true}, {Name: "board", Label: "from", Hint: "ORD", Optional: true},
			{Name: "status", Label: "or", Type: "select", Options: []string{"", "clear"}, Optional: true}}, false, ""},
	{"plan", "pricing", "Set a revenue management plan", "plan, or status clear", "put a whole plan of your own in force, in place of the plan before it: for the day's selling at once and for each later day's booking window. plan is an object. name is your name for it. cabins is the strategies for 1 cabin, by a scope, an at sign and the cabin: @C is business on every flight, DEN-ORD@W premium economy on a market, and 117/ORD@Y the main cabin of a flight. upgrades is the offer of a seat in front, as the upgrades lever sets one: price, days, check_in, keep and first. oversold is the policy for a passenger whose cabin has no seat: up then down, up or stay. rules is a list, and each rule has a scope, a part of the booking window and what it sets. The scope is flight and board, or from and to for a market in both directions, or neither for every flight: of 2 rules that set the same thing the narrower scope stands, and then the later rule. days_from and days_to are the days before departure that the rule is in force, both counted, and without them it is the whole window. A rule sets any of: limits, the bookings that a class and every class below it may hold, by class, as {\"Q\": 40, \"V\": 12}; cabin_limit, the bookings the main cabin may take, over its seats or under them; floor, the lowest class sold; bid_price, the least a seat on the leg is sold for in cents, with a trip over 2 legs needing the 2 prices together; demand, which multiplies the forecast by class or for every class under *, as {\"*\": 1.3}. all, markets (by DEN-ORD) and flights (by 117/ORD) are strategies as the strategy lever sets them. forecaster is as the forecaster lever. network false has each leg sold by its own classes, with no network programme. brands is the ladder of brands by cabin (Y, C or F), the lowest first, as {\"Y\": [{\"code\": \"BASIC\", \"step\": -0.2, \"classes\": \"KLVSN\", \"refund\": \"no\", \"changes\": \"none\", \"no_seat\": true, \"bags\": 0, \"miles\": 0}, {\"code\": \"MAIN\", \"step\": 0}, {\"code\": \"FLEX\", \"step\": 1.75, \"classes\": \"BMHQKLVSN\", \"refund\": \"yes\", \"changes\": \"free\", \"bags\": 1, \"priority\": true}]}: step is the brand's price over the class's fare as filed, as a share of the market's lowest regular fare, 1 brand of a cabin has step 0 and is the fare as filed, classes is the classes that the brand is filed on (each class when not given), refund is yes or no, changes is free or none, and each of the 2 is the rule of the class when not given; {} sells with no brands, and a plan with no brands keeps the default ladder of the carrier's kind. awards is the per cent of each main cabin that is open to the awards of your frequent flyer programme, from 0 to 30, and a plan with no awards keeps the default of 8. What a plan does not name is as each flight's record sets. status clear takes the plan away. Try a plan first with rm_whatif",
		[]Field{{Name: "plan", Label: "the plan, as JSON", Hint: `{"name":"mine","rules":[{"from":"ORD","to":"DEN","days_to":8,"floor":"Q"}]}`, Optional: true}, {Name: "status", Label: "or", Type: "select", Options: []string{"", "clear"}, Optional: true}}, false, ""},
	{"brand", "pricing", "Set a step of the brand ladder", "unit and step, optionally class; or status clear", "set the price of 1 brand of the ladder that the carrier sells a cabin as. unit is the brand's code: BASIC, MAIN or FLEX on the default ladder of a network or a low-cost carrier. step is the brand's price over the fare of the class as filed, as a share of the market's lowest regular fare, which is the fare of class V: -0.2 is a fifth of that fare under the class's fare, and 1.75 is that fare and three quarters over. The brand of step 0 is the fare as filed, and a cabin's ladder has 1. class names the cabin (Y, W, C or F), Y when not given. status clear goes back to the default ladder of the carrier's kind. A traveller is shown each class that is on sale as each brand that is filed on it, and chooses 1. A brand with no refund or no change costs a traveller what that traveller puts on them, and a brand with no seat costs the price of a seat to a traveller who wants one. The answer says what the ladder is now. The day's own sales follow it at once, and each booking window from the next midnight. To add or remove a brand, or to change what a brand includes, set a whole ladder under brands with the plan lever. Try a step first with rm_whatif (brand and step)",
		[]Field{{Name: "unit", Label: "brand", Hint: "BASIC", Optional: true}, {Name: "step", Label: "step, as a share of the lowest regular fare", Hint: "-0.2", Type: "number", Optional: true},
			{Name: "class", Label: "cabin", Type: "select", Options: []string{"Y", "W", "C", "F"}, Optional: true}, {Name: "status", Label: "or", Type: "select", Options: []string{"", "clear"}, Optional: true}}, false, ""},
	{"awards", "pricing", "Open award seats", "count, or status closed, or status clear", "set the share of the main cabin of each flight that a member of your frequent flyer programme can book with miles. count is the per cent, from 1 to 30. status closed opens no award seat, and status clear goes back to the default of 8. Of 100 members 30 want to pay for a trip of 1 flight with miles: a member has an award when the flight has an award seat left, and shops for a fare when it has none. An award seat earns no fare. It earns what its miles are in your accounts when the flight leaves: 100 miles for each dollar of the market's lowest regular fare, at 0.83 cents a mile. Your members remember the award seats that they find: found on rm is the share of their award wishes that they remember as met, and each day moves it 1 part in 3 of the way to that day's share. With a lower found the miles are worth less to a member, the programme brings fewer members to your flights, and your partners buy fewer miles. So fewer award seats sell more fares on the first day, and cost members and partners' cash on the days after. The answer says how many seats in 100 are open now, and each booking window follows it from the next midnight. Read rm for what the programme did today",
		[]Field{{Name: "count", Label: "per cent of each main cabin", Hint: "8", Type: "number", Optional: true}, {Name: "status", Label: "or", Type: "select", Options: []string{"", "closed", "clear"}, Optional: true}}, false, ""},
	{"upgrades", "pricing", "Offer seats in front for a price", "price, before, check_in, keep, first; or status clear", "set the carrier's offer of a seat in the next cabin in front to a passenger whom it has booked in the cabin behind. price is the price before the day, as a share of the difference between the lowest fares of the 2 cabins on the flight: 0.5 is half of it, 0 makes no offer before the day, and 1.5 is the most. before is the days before departure on which the carrier makes that offer, from 0 to 30. A cabin offers the seats that it has over its bookings, the bookings that its own record still expects, and keep, which is the seats of each cabin that you keep out of the offer. A flight offers none until its cabins have 7 departures on record. check_in is the price of a seat that is still free when check-in closes, as a share of the same difference: 0 sells none then. first says who has a free seat first at the airport: paid (the passengers who pay at check-in, then the members with standing) or standing. A passenger takes a seat when it is worth its price to that passenger, and a passenger in a brand that earns no miles has no offer. A field that you do not give stays as it is. A cabin sells at check-in the seats that it has free over the bookings that its own forecast still expects today and over keep. A passenger who had your offer before the day did not take it at its price, so that passenger takes a seat at check-in only for a lower price. status clear puts the default back: 0.5 at 2 days, 0.5 at check-in, paid first. With 1 price the seats sold at check-in are those of the passengers who booked after the day of the offer, and a lower price at check-in fills the cabin in front before your members have a seat. The money is revenue of the extras, under UPG. The answer says the offer as it is now. Read rm for the seats sold, and try an offer first with the what-if: a plan with upgrades",
		[]Field{{Name: "price", Label: "price before the day, share of the fare difference", Hint: "0.5", Type: "number", Optional: true}, {Name: "before", Label: "days before departure", Hint: "2", Type: "number", Optional: true},
			{Name: "check_in", Label: "price at check-in, share", Hint: "0.3", Type: "number", Optional: true}, {Name: "keep", Label: "seats kept in each cabin", Hint: "0", Type: "number", Optional: true},
			{Name: "first", Label: "first at the airport", Type: "select", Options: []string{"", "paid", "standing"}, Optional: true}, {Name: "status", Label: "or", Type: "select", Options: []string{"", "clear"}, Optional: true}}, false, ""},
	{"oversold", "pricing", "Set the policy for an oversold cabin", "status", "say what your airports do with a passenger who has a booking and whose cabin has no seat when check-in closes. up then down, the default: the passenger sits in the nearest cabin in front that has a free seat, and in a cabin behind when none in front has one. up: no passenger is moved down, and one with no seat in front is denied boarding. stay: no passenger is moved to another cabin. A passenger who is moved up pays nothing. A passenger who is moved down is owed a part of the fare, which is the cost downgrades: 30, 50 or 75 per cent of the fare by the distance under Regulation 261, and the difference of the 2 fares elsewhere. A denied boarding costs what the law gives. status clear puts the default back. The answer says the policy as it is now",
		[]Field{{Name: "status", Label: "policy", Type: "select", Options: []string{"up then down", "up", "stay", "clear"}}}, false, ""},
	{"forecaster", "pricing", "Choose the forecaster", "policy", "choose how the carrier reads its flights' booking records: fare adjusted (by which class was the lowest on sale, with the marginal revenue transformation), unconstrained (each class's bookings over the time it was on sale), or sales as demand (each class's bookings as they are, which spirals down)",
		[]Field{{Name: "policy", Label: "method", Type: "select", Options: []string{"fare adjusted", "unconstrained", "sales as demand"}}}, false, ""},
	{"reaccommodate", "ops", "Move a cancelled flight's passengers", "policy, optionally flight and board", "say how far the carrier goes to carry the passengers of a cancelled flight: own (its own flights, direct or over a connection, today or tomorrow), partners (and its joint venture, codeshare and alliance partners) or any (and every other carrier). With a flight, the passengers still on that cancelled flight are tried again under the policy. With no flight, the policy stands for the cancellations to come. Read /carrier/XX/reaccom for where each passenger went",
		[]Field{{Name: "policy", Label: "policy", Type: "select", Options: []string{"own", "partners", "any"}}, {Name: "flight", Label: "cancelled flight", Hint: "UA0117", Optional: true}, {Name: "board", Label: "from", Hint: "ORD", Optional: true}}, false, laws.ClassCoupon},
	{"tell", "ops", "Tell the passengers of a cancellation", "policy", "say whether and when the carrier tells its passengers of a cancelled flight, at the e-mail address or the mobile number of each booking: at once (when the airport hears, and again when each passenger has a flight), with the flight (when the reaccommodation has a flight for the passenger, or has found none) or nobody. A passenger who is told before leaving for the airport does not come to the counter, and the agents there have less to do. A passenger who is told of a new flight accepts it, asks for another, or asks for the money back, which is a refund on the scorecard. A passenger who hears of the cancellation with no flight yet asks for the money back more. The policy stands for the cancellations to come. Under nobody no notice goes out for a delay either. A passenger of a long delay accepts the new time, asks for another flight or asks for the money back, told or not. The policy holds for a passenger whose booking a distribution system holds, when the carrier's copy has a contact: the agency tells the others, some minutes or hours later. Read /carrier/XX/reaccom for the notices and the answers",
		[]Field{{Name: "policy", Label: "tell them", Type: "select", Options: []string{"at once", "with the flight", "nobody"}}}, false, ""},
	{"noshow", "ops", "Set the no-show policy", "policy", "say what the carrier does with the later flights of a booking when its passengers do not come for a flight: cancel the rest (the seats on your own later flights go back to sale, and a carrier that flies a later flight is told) or keep the rest (the passengers keep those seats, and the seats leave empty if they do not come). A passenger who does not come has the coupon of the flight suspended, and you keep the fare. A fare that has a refund is paid back, on the line refunds. The policy stands for the flights that are still to leave. Read /carrier/XX/reaccom, under no_shows, for the passengers who did not come, the seats that came back to sale and the fares that you kept",
		[]Field{{Name: "policy", Label: "their later flights", Type: "select", Options: []string{"cancel the rest", "keep the rest"}}}, false, ""},
	{"deice", "ops", "Set the policy for de-icing", "policy", "say what a departure of yours does in snow or freezing rain when the queue for the runway is long. again is the tower's rule: the departure is de-iced when it is ready, and when it would take off more than 45 minutes after its de-icing it waits those 45 minutes and is de-iced again, 3 times at the most. hold keeps the departure at its gate before the de-icing: the tower plans its take-off behind the departures that asked for a pad before it, and it goes to the pads at the minute at which its de-icing ends 45 minutes before that time. A de-icing costs $2,500 for an aircraft of fewer than 100 seats, $5,000 for one of fewer than 250 and $10,000 for a larger one, each time (the line de-icing of the scorecard). With hold a departure is de-iced fewer times. Its planned time is not a place in the queue: a departure of a carrier that does not hold can take the runway before it, and it is then de-iced again. The policy stands for each day until it is set again, and the answer says what it is now",
		[]Field{{Name: "policy", Label: "when the queue for the runway is long", Type: "select", Options: []string{"hold", "again"}}}, false, ""},
	{"recovery", "ops", "Set the policy for recovery", "policy", "say what the carrier wants of a recovery plan, as name=value parts: passengers=, cost= and morning= are the weights from 0 to 10 of what the passengers have, of what the day's flying costs and of what the day leaves for the next one (1 is the cost as the world charges it), and cancels= is the most flights that a plan may cancel over those that the day has cancelled for the desk to carry it out with no question to you. auto=on has the desk solve the day by itself when 3 lines or more are in trouble, and auto=off has it solve only when you pull the lever solve. A carrier that sets nothing has auto=off. The answer says the policy as it is now",
		[]Field{{Name: "policy", Label: "the policy", Hint: "passengers=1 cost=1 morning=1 cancels=5 auto=on"}}, false, ""},
	{"solve", "ops", "Solve the day", "", "have the desk give the rest of your day to the solver now and carry the plan out: the aircraft of each leg, the flights that are cancelled, the flights that wait and the ferries. A plan that cancels more flights than your policy for recovery takes comes to you as a decision. The recovery tool shows a plan and carries nothing out",
		[]Field{}, false, ""},
	{"extrafuel", "ops", "Carry extra fuel", "minutes", "set the minutes of holding fuel that each of your flights carries over what its rules require: 0, or no minutes, is the rules alone, and 120 is the most. A flight with extra fuel can hold longer at a destination that takes no landing before it goes to its alternate. The fuel is weight: each kilogram costs fuel to carry, and a flight that is over a weight limit carries none of it. The flights that the desk has released keep their fuel. The dispatch tool gives the fuel cost of the day under a value before you set it (GET /carrier/{carrier}/dispatch?extra=20)",
		[]Field{{Name: "minutes", Label: "minutes over the rules", Hint: "0", Type: "number", Optional: true}}, false, ""},
	{"tanker", "ops", "Carry fuel for the next leg", "policy", "say whether a flight carries the fuel of the next leg of its aircraft: on (the default: a flight carries it when the fuel is cheaper where the flight leaves by more than the fuel that carries it, in the room that its weight limits and its tanks leave) or off (no flight carries it). The dispatch tool gives the fuel cost of the day under each before you set it (GET /carrier/{carrier}/dispatch?tanker=off)",
		[]Field{{Name: "policy", Label: "fuel for the next leg", Type: "select", Options: []string{"on", "off"}}}, false, ""},
	{"ready", "slots", "Ask for a better slot", "flight, board", "send REA (ready) to the Network Manager and request a slot improvement. A flight in a program of the command centre of the United States sends none: see subs and moveup",
		[]Field{fFlight, fBoard}, false, laws.ClassSlot},
	{"subs", "slots", "Exchange the slots of 2 flights", "flight, board, with, with_board", "exchange the slots of 2 of the carrier's flights in 1 ground delay program or airspace flow program of the command centre of the United States. Each flight then has the other's time. The flight that takes the earlier slot must be able to use it: it cannot be at the airport before its own time, and it needs 30 minutes of notice before its new time off the gate. The exchange is not made when the plan would cancel a flight for it: the longer wait takes a crew out of its duty time. The answer then names that flight. Read flow first: each row has its wait, its seats, and the exchange that saves the most seat-minutes",
		[]Field{fFlight, fBoard, {Name: "with", Label: "with flight", Hint: "UA0602"}, {Name: "with_board", Label: "that flight's from", Hint: "IND", Optional: true}}, false, ""},
	{"moveup", "slots", "Cancel a flight and give its slot to another", "flight, board, with, with_board, optionally reason", "cancel a flight that is in a ground delay program or an airspace flow program, and give its slot to another of the carrier's flights in that program, which with names. The flight with must have a later slot and be able to use the earlier one. The cancellation is as the cancel lever makes it. With no such lever the slot goes to the carrier's next flight that can use it, by compression",
		[]Field{fFlight, fBoard, {Name: "with", Label: "the flight that takes its slot", Hint: "UA0602"}, {Name: "with_board", Label: "that flight's from", Hint: "IND", Optional: true}, {Name: "reason", Label: "reason", Optional: true}}, true, ""},
	{"reroute", "slots", "Answer a route around an airspace", "flight, board, choice", "answer for a flight that a required reroute or an airspace flow program takes. choice around flies the route around the airspace: the flight is longer in the air, and a flight in an airspace flow program gives its slot back and has no wait. choice ground waits at the gate: until a required reroute ends, or for a slot of the airspace flow program. Read flow first: each such row has the minutes of each choice",
		[]Field{fFlight, fBoard, {Name: "choice", Label: "answer", Type: "select", Options: []string{"around", "ground"}}}, false, ""},
	{"reserves", "crew", "Call reserves for a flight", "flight, board", "call a reserve crew for a flight whose crew has timed out, instead of cancelling the flight. The flight must leave a crew base",
		[]Field{fFlight, fBoard}, false, laws.ClassCrew},
	{"swap", "ops", "Swap 2 aircraft", "flight and board (or tail), with, optionally with_board", "give 2 aircraft of one type each other's remaining legs: the aircraft that was to fly the flight (or the tail) and the other, which with names as a tail or as a flight (with_board is that flight's boarding point). The crews stay with their legs. An aircraft that is not where its new leg begins does not fly it: read aircraft first, and ferry what a swap leaves in the wrong place",
		[]Field{{Name: "flight", Label: "flight", Hint: "UA0117", Optional: true}, {Name: "board", Label: "from", Hint: "ORD", Optional: true}, {Name: "tail", Label: "or tail", Hint: "N12345", Optional: true}, {Name: "with", Label: "with tail or flight", Hint: "N67890"}, {Name: "with_board", Label: "that flight's from", Hint: "ORD", Optional: true}}, false, laws.ClassFlight},
	{"ferry", "ops", "Ferry an aircraft", "flight and board, or tail and to; optionally minutes", "fly an aircraft empty to where a leg needs it: the aircraft of the flight goes to the flight's boarding point, or the tail goes to the airport to. It leaves 45 minutes from now, or in minutes when that is more, with the crew that is with it. When no crew is with it, or its crew cannot fly, reserve pilots fly it: those on call at the crew base where it is, or pilots of a crew base who ride a flight of the carrier to it. A crew comes to an aircraft only on a leg that flies there: with no such flight the ferry does not fly, and the answer says so. The leg waits for it. With tail and to, the lever sends an aircraft to where its line begins the next day. A cancelled flight leaves its aircraft where it is, and a ferry is how the aircraft gets to its next leg",
		[]Field{{Name: "flight", Label: "for flight", Hint: "UA0117", Optional: true}, {Name: "board", Label: "from", Hint: "ORD", Optional: true}, {Name: "tail", Label: "or tail", Hint: "N12345", Optional: true}, {Name: "to", Label: "to", Hint: "DEN", Optional: true}, {Name: "minutes", Label: "leaves in minutes", Hint: "45", Type: "number", Optional: true}}, false, laws.ClassAircraft},
	{"defects", "maintenance", "Set the policy for defects", "policy, choice, or the 2", "say what the carrier does with a defect that an aircraft finds in service, and that its equipment list lets the aircraft fly with. policy is for a defect that is found at a maintenance station which has the part: limits fixes it at the gate when its limit stops a later leg of the aircraft today, and defers each other defect; fix fixes each such defect at the gate; defer defers each. The desk holds a flight 120 minutes at the most for the work, and a deferred defect flies with the limit of its item until a station closes it. choice is the order in which a station closes the open defects of an aircraft when the stand does not have the hours for all: due takes first the defect whose repair interval ends first, limits a defect that has a limit on the operation, short the defect with the least work. The hours of a stand do 1 thing at a time: the routine check has them first when the aircraft must have it in the next 2 nights, and else the defects have them first. The answer says what the policy is now. It stands from now, and for the days to come. Read aircraft for the open defects (defects)",
		[]Field{{Name: "policy", Label: "at the gate", Type: "select", Options: []string{"", "limits", "fix", "defer"}, Optional: true}, {Name: "choice", Label: "order at a station", Type: "select", Options: []string{"", "due", "limits", "short"}, Optional: true}}, false, ""},
	{"fix", "maintenance", "Fix or defer 1 defect", "tail, unit, optionally choice", "choose for 1 open defect of an aircraft. tail is the aircraft and unit the defect: its id, or the number of its item, as aircraft lists them (defects). choice fix has it fixed at the gate: at the next stand of the aircraft at a maintenance station that has the part, the aircraft does not leave before the work is done, and the leg or the ferry that it is to fly waits for it. There is no longest wait. choice defer takes that back, and the defect is closed in a stand that has the hours. With no choice it is fix. The answer says when the work is done, or that today has no stand for it",
		[]Field{{Name: "tail", Label: "tail", Hint: "N12345"}, {Name: "unit", Label: "defect id or item", Hint: "49-11"}, {Name: "choice", Label: "choice", Type: "select", Options: []string{"fix", "defer"}, Optional: true}}, false, ""},
	{"position", "crew", "Position a reserve crew", "flight, board, optionally from", "send a reserve crew from a crew base to the station of a flight that is cancelled for crew, on one of the carrier's own flights there. from names the crew base, and the first flight to land is taken when it is not given. The flight waits for the crew and 30 minutes more",
		[]Field{fFlight, fBoard, {Name: "from", Label: "crew base", Hint: "ORD", Optional: true}}, false, laws.ClassCrew},
	{"hedge", "treasury", "Hedge fuel", "policy, count, minutes", "fix the price of fuel: policy is swap, cap or collar, count the per cent of the fuel to cover, minutes the days it runs, from 1 to 730 (180 when not given)",
		[]Field{{Name: "policy", Label: "kind", Type: "select", Options: []string{"swap", "cap", "collar"}}, {Name: "count", Label: "per cent of the fuel", Hint: "30", Type: "number"}, {Name: "minutes", Label: "days", Hint: "180", Type: "number", Optional: true}}, false, ""},
	{"channel", "sales", "Change a channel", "choice, unit, count", "change how the carrier sells. choice is the lever and unit the channel (ota, tmc or agency) where the lever needs one: leave or join a channel, surcharge it by count cents, pay it an override of count hundredths of a percent, webonly (count 1 keeps the lowest fares to the carrier's own site), directfirst (count 1 holds the last seats of each class for its own channels and gives up the full-content deal), fullcontent (count 1 takes the deal back), connect (count 1 offers agencies a direct connection). For webonly, directfirst, fullcontent and connect, count 1 is on, and count 0 or no count is off: they are for each channel and take no unit. A surcharge or an override of 0 takes it off, an override is 1000 at the most, and leave and join take no count. The answer says the selling policy as it is now",
		[]Field{{Name: "choice", Label: "lever", Type: "select", Options: []string{"leave", "join", "surcharge", "override", "webonly", "directfirst", "fullcontent", "connect"}}, {Name: "unit", Label: "channel", Type: "select", Options: []string{"", "ota", "tmc", "agency"}, Optional: true}, {Name: "count", Label: "amount, or 1 and 0 for on and off", Hint: "1", Type: "number", Optional: true}}, false, ""},
	{"grow", "network", "Order a new service", "from, to, policy, count, days", "order a new service: count daily round trips between from and to on the aircraft type that policy names (320, 738, 77W). days is the days of the week on which it flies, as the digits 1 for Monday to 7 for Sunday (13457 is each day but Tuesday and Saturday), and empty is each day. A world with no calendar flies each flight each day, and refuses days. No flight of it is planned in the hours of an airport's night rule: the order is refused when the rules leave no room for it, and the answer says how many round trips fit. The lessors' deposits and the price of any slots leave the cash now. The service comes due in 6 weeks, or 3 months at a new station, and a world on one machine starts again at the end of that day and flies it. Ask /carrier/XX/growth first for what it would do, and /carrier/XX/schedule for the flights of each day of the week",
		[]Field{{Name: "from", Label: "from", Hint: "ORD"}, {Name: "to", Label: "to", Hint: "AUS"}, {Name: "policy", Label: "aircraft type", Hint: "738"}, {Name: "count", Label: "round trips a day", Hint: "2", Type: "number"},
			{Name: "days", Label: "days of the week, 1 for Monday to 7 for Sunday", Hint: "13457", Optional: true}}, true, ""},
	{"standby", "crew", "Bring in standby crews", "board, count", "bring standby crews in at a crew base for the rest of the day: volunteers on a day off, paid half again to sit reserve. board is the crew base, and the hub when it is not given. count is from 1 to 10 crews",
		[]Field{{Name: "board", Label: "crew base", Hint: "ORD"}, {Name: "count", Label: "crews", Hint: "2", Type: "number"}}, false, laws.ClassCrew},
	{"noc", "noc", "Act on the forecast now", "policy", "act on the operations centre's forecast now: absorb, thin 15%, thin 30% or standby crews",
		[]Field{{Name: "policy", Label: "policy", Type: "select", Options: []string{"absorb", "thin 15%", "thin 30%", "standby crews"}}}, false, ""},
	{"respond", "labour", "Answer a union", "unit, choice", "answer a union's open proposal: accept, counter or refuse",
		[]Field{{Name: "unit", Label: "union", Type: "select", Options: []string{"pilots", "flight attendants", "ground"}}, {Name: "choice", Label: "answer", Type: "select", Options: []string{"accept", "counter", "refuse"}}}, false, ""},
}

// World is what the simulation gives the seats to act on.
type World interface {
	Carriers() []CarrierInfo
	Flights(carrier string) []FlightState
	Score(carrier string) Scorecard
	Act(ctx context.Context, carrier string, a Action) (string, error)
	// Clock is the day's position in minutes and the warp.
	Clock() (pos float64, warp int)
}

// Server is the seats' HTTP surface.
type Server struct {
	// streams counts the open event streams, capped at maxStreams.
	streams atomic.Int32
	Reg     *Registry
	World   World
	// world, when set by SetWorld, replaces World: a federating core swaps
	// its view in after boot, while requests may already be arriving.
	worldMu sync.RWMutex
	world   World
	// Local says whether this machine runs the carrier; Proxy, when set,
	// forwards a request for one it does not to the machine that does. A
	// federated world's core runs no carriers and forwards everything;
	// its lobby merges the peers' lists.
	Local func(carrier string) bool
	Proxy func(w http.ResponseWriter, r *http.Request, carrier string) bool
	// OnRelease, when set, is told when a seat is released, so the world
	// can take back anything the seat had claimed.
	OnRelease func(carrier string)
	// Recordings, when set, holds finished runs beyond this process: the
	// world's disk, or the core's. The registry's own memory is asked first.
	Recordings RecordingStore
	// Operator, when set, says whether a request carries the operator's
	// secret. The check of the audit's chain needs it, and the export of
	// a carrier that the request has no token for.
	Operator func(r *http.Request) bool
}

// RecordingStore keeps finished runs where a restart does not reach.
type RecordingStore interface {
	Recording(id string) (*Recording, bool)
	Recordings() []Summary
}

// SetWorld replaces the world the server answers from.
func (s *Server) SetWorld(w World) {
	s.worldMu.Lock()
	defer s.worldMu.Unlock()
	s.world = w
}

// view is the world in force.
func (s *Server) view() World {
	s.worldMu.RLock()
	defer s.worldMu.RUnlock()
	if s.world != nil {
		return s.world
	}
	return s.World
}

// forwarded handles a carrier-scoped request that belongs to another
// machine; true when it did.
func (s *Server) forwarded(w http.ResponseWriter, r *http.Request) bool {
	code := strings.ToUpper(r.PathValue("carrier"))
	if s.Local == nil || s.Proxy == nil || s.Local(code) {
		return false
	}
	return s.Proxy(w, r, code)
}

// Routes mounts the API and the pages.
func (s *Server) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /ops/{$}", s.lobbyPage)
	mux.HandleFunc("GET /ops/{carrier}", s.opsPage)
	mux.HandleFunc("GET /carriers.json", s.carriers)
	mux.HandleFunc("GET /carrier/{carrier}/state", s.state)
	mux.HandleFunc("GET /carrier/{carrier}/inbox", s.inbox)
	mux.HandleFunc("GET /carrier/{carrier}/open", s.open)
	mux.HandleFunc("GET /carrier/{carrier}/events", s.events)
	mux.HandleFunc("GET /carrier/{carrier}/tape", s.tape)
	mux.HandleFunc("POST /carrier/{carrier}/take", s.take)
	mux.HandleFunc("POST /carrier/{carrier}/release", s.release)
	// A seat by role: its holder gives departments to another holder, and
	// takes them back.
	mux.HandleFunc("POST /carrier/{carrier}/roles", s.giveRole)
	mux.HandleFunc("POST /carrier/{carrier}/roles/back", s.takeRoleBack)
	mux.HandleFunc("POST /carrier/{carrier}/departments", s.departments)
	mux.HandleFunc("POST /carrier/{carrier}/decide", s.decide)
	mux.HandleFunc("POST /carrier/{carrier}/act", s.act)
	// The flight recorder: the seat's own words onto the tape, the run so
	// far, the runs kept, and the page that plays one back.
	mux.HandleFunc("POST /carrier/{carrier}/note", s.note)
	mux.HandleFunc("GET /carrier/{carrier}/recording.json", s.liveRecording)
	mux.HandleFunc("GET /recordings.json", s.recordings)
	mux.HandleFunc("GET /recording/{id}", s.recording)
	mux.HandleFunc("GET /replay/{id}", s.replayPage)
	s.operationsRoutes(mux)
	s.auditRoutes(mux)
	s.exportRoutes(mux)
}

// RecordScores samples every held seat's scorecard into its recording,
// for the life of the world.
func (s *Server) RecordScores(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			for _, seat := range s.Reg.Seats() {
				if s.Local != nil && !s.Local(seat.Carrier) {
					continue
				}
				s.Reg.Sample(seat.Carrier, s.view().Score(seat.Carrier))
			}
		}
	}
}

func (s *Server) note(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("malformed request: %w", err))
		return
	}
	again, err := s.Reg.NoteOnce(r.PathValue("carrier"), s.token(r), req.Text)
	if err != nil {
		code := http.StatusForbidden
		if !Refused(err) {
			code = http.StatusBadRequest
		}
		fail(w, code, err)
		return
	}
	if again {
		writeJSON(w, map[string]string{"ok": "noted already", "note": "the same note is the last note of the tape, and it is not written a second time"})
		return
	}
	writeJSON(w, map[string]string{"ok": "noted"})
}

func (s *Server) liveRecording(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	rec, ok := s.Reg.LiveRecording(r.PathValue("carrier"))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("nobody holds %s; a run is recorded while a seat is held", strings.ToUpper(r.PathValue("carrier"))))
		return
	}
	writeJSON(w, rec)
}

func (s *Server) recordings(w http.ResponseWriter, r *http.Request) {
	seen := map[string]bool{}
	var out []Summary
	for _, sum := range s.Reg.Recordings() {
		seen[sum.ID] = true
		out = append(out, sum)
	}
	if s.Recordings != nil {
		for _, sum := range s.Recordings.Recordings() {
			if !seen[sum.ID] {
				out = append(out, sum)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	if len(out) > 200 {
		out = out[:200]
	}
	writeJSON(w, map[string]any{"recordings": out})
}

func (s *Server) recording(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSuffix(r.PathValue("id"), ".json")
	if !ValidRecordingID(id) {
		http.NotFound(w, r)
		return
	}
	if rec, ok := s.Reg.Recording(id); ok {
		writeJSON(w, rec)
		return
	}
	if s.Recordings != nil {
		if rec, ok := s.Recordings.Recording(id); ok {
			writeJSON(w, rec)
			return
		}
	}
	http.NotFound(w, r)
}

// replayPage plays a run back: by recording id, or a held seat's live by
// carrier code. Anything else is not a page.
func (s *Server) replayPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	title := id
	switch {
	case ValidRecordingID(id):
	case codeRe.MatchString(strings.ToUpper(id)):
		id = strings.ToUpper(id)
		title = id
	default:
		http.NotFound(w, r)
		return
	}
	page := strings.ReplaceAll(replayHTML, "{{ID}}", html.EscapeString(id))
	page = strings.ReplaceAll(page, "{{TITLE}}", html.EscapeString(title))
	// A held seat's run is one of the carrier's pages. A run that is over
	// is played by its id and belongs to no carrier's tabs.
	tabs := ""
	if codeRe.MatchString(id) {
		tabs = ui.CarrierTabs(id, "run")
	}
	page = strings.ReplaceAll(page, "{{NAV}}", ui.Nav("airlines"))
	page = strings.ReplaceAll(page, "{{TABS}}", tabs)
	ui.WritePage(w, page)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v) //nolint:errcheck
}

// fail answers a request that the world refused: the sentence of the
// error, and the refusal whole with the status 409 when a machine of
// internal/laws refused the move (refusal.go).
func fail(w http.ResponseWriter, code int, err error) {
	body, code := RefusalBodyOf(err, code)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(body) //nolint:errcheck
}

func (s *Server) token(r *http.Request) string {
	if t := r.Header.Get("X-Seat-Token"); t != "" {
		return t
	}
	return r.URL.Query().Get("token")
}

// Policies is the optional half of World that says what a lever's policy
// is now: the fares' multiplier for the fares lever, the plan in a line
// for the plan lever, a flight's state for a lever on a flight. The
// server asks it before and after a lever, for the audit. ok is false for
// a lever that sets no value that the world can say.
type Policies interface {
	Policy(carrier string, a Action) (value string, ok bool)
}

// HasCarrier is the optional half of World that answers whether a carrier
// exists without building the whole lobby, which a take must not wait for.
type HasCarrier interface {
	Has(code string) bool
}

// OwnCarriers is the optional half of World a federating lobby needs: this
// world's carriers alone, without the joined worlds' rows, so two worlds
// asking each other for their lobbies do not ask forever.
type OwnCarriers interface {
	OwnCarriers() []CarrierInfo
}

func (s *Server) carriers(w http.ResponseWriter, r *http.Request) {
	var list []CarrierInfo
	if own, ok := s.view().(OwnCarriers); ok && r.URL.Query().Get("own") == "1" {
		list = own.OwnCarriers()
	} else {
		list = s.view().Carriers()
	}
	// The rows are the world's, and the world can give the same list to
	// each request: the answer is made on a copy. Until 31 December 2026
	// the seats were written into the world's own rows and the rows were
	// sorted in place, by each request at the same time, and a seat that
	// was released stayed in the lobby until the world made its rows again.
	list = append([]CarrierInfo(nil), list...)
	for i := range list {
		// The seat of a carrier of this machine is as the registry has it
		// now. The row of a carrier of another machine keeps the seat that
		// its machine gave.
		if seat, ok := s.Reg.Seat(list[i].Code); ok {
			list[i].Seat = &seat
		} else if s.Local == nil || s.Local(list[i].Code) {
			list[i].Seat = nil
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Score.Score != list[j].Score.Score {
			return list[i].Score.Score > list[j].Score.Score
		}
		return list[i].Code < list[j].Code
	})
	pos, warp := s.view().Clock()
	writeJSON(w, map[string]any{"carriers": list, "pos": pos, "warp": warp, "departments": Departments, "actions": Actions})
}

// known says the world has a carrier.
func (s *Server) known(code string) bool {
	if h, ok := s.view().(HasCarrier); ok {
		return h.Has(code)
	}
	for _, c := range s.view().Carriers() {
		if c.Code == code {
			return true
		}
	}
	return false
}

// unknown answers a read of a carrier that the world does not have, and
// says true when it did. Until 31 December 2026 such a read gave a state
// with no flight, an inbox with no decision and a tape of null, with the
// status 200: a model that wrote a wrong code read an airline with
// nothing in it.
func (s *Server) unknown(w http.ResponseWriter, r *http.Request) bool {
	code := strings.ToUpper(r.PathValue("carrier"))
	if s.known(code) {
		return false
	}
	fail(w, http.StatusNotFound, fmt.Errorf("no carrier %s in this world: the lobby lists the carriers", code))
	return true
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) || s.unknown(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	var seatp *Seat
	if seat, ok := s.Reg.Seat(code); ok {
		seatp = &seat
	}
	pos, warp := s.view().Clock()
	out := map[string]any{
		"carrier": code, "seat": seatp, "pos": pos, "warp": warp,
		"score": s.view().Score(code), "flights": s.view().Flights(code),
		"inbox": s.Reg.Inbox(code), "departments": Departments, "actions": Actions,
	}
	// The position beside a carrier's flights is the carrier's own: the
	// flights have the minutes of its operating day.
	if c, ok := s.view().(CarrierClock); ok {
		day := c.OperatingDay(code)
		out["pos"], out["operating_day"] = day.Pos, day
	}
	writeJSON(w, out)
}

// inbox is GET /carrier/{carrier}/inbox: the open decisions. With mine=1
// and the token of a holder, it is the decisions of the departments that
// the holder has.
func (s *Server) inbox(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) || s.unknown(w, r) {
		return
	}
	if r.URL.Query().Get("mine") == "1" {
		writeJSON(w, s.Reg.InboxOf(r.PathValue("carrier"), s.token(r)))
		return
	}
	writeJSON(w, s.Reg.Inbox(r.PathValue("carrier")))
}

// open is GET /carrier/{carrier}/open: how many decisions wait, and
// whether the token that came with the request holds the seat or a role
// of it. For a holder the count is of the decisions of its departments,
// role is "seat" or the role's id, and departments is what it holds. The
// bar across each page asks it for each seat that the browser has taken,
// and marks the page when a decision is open.
func (s *Server) open(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	who, depts, mine := s.Reg.Holder(code, s.token(r))
	out := map[string]any{"carrier": code, "open": len(s.Reg.InboxOf(code, s.token(r))), "mine": mine}
	if mine {
		out["role"], out["holder"], out["departments"] = who.Role, who.Holder, depts
	}
	writeJSON(w, out)
}

func (s *Server) tape(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) || s.unknown(w, r) {
		return
	}
	// A carrier with no line yet has a tape that is an empty list.
	tape := s.Reg.Tape(r.PathValue("carrier"))
	if tape == nil {
		tape = []Event{}
	}
	writeJSON(w, tape)
}

func (s *Server) take(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	var req struct {
		Holder string `json:"holder"`
		// Kind is person or model, and Model the model's name.
		Kind  string `json:"kind"`
		Model string `json:"model"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("malformed request: %w", err))
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	if !s.known(code) {
		fail(w, http.StatusNotFound, fmt.Errorf("no carrier %s in this world", code))
		return
	}
	if err := holderKind(req.Kind); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	seat, token, err := s.Reg.TakeAs(code, req.Holder, req.Kind, req.Model)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, map[string]any{"seat": seat, "token": token})
}

func (s *Server) release(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	// The holder of a role gives the role back, and the seat stays held.
	if left, _ := s.Reg.LeaveRole(r.PathValue("carrier"), s.token(r)); left {
		writeJSON(w, map[string]string{"ok": "the role is given back"})
		return
	}
	if err := s.Reg.Release(r.PathValue("carrier"), s.token(r)); err != nil {
		fail(w, http.StatusForbidden, err)
		return
	}
	if s.OnRelease != nil {
		s.OnRelease(strings.ToUpper(r.PathValue("carrier")))
	}
	writeJSON(w, map[string]string{"ok": "released"})
}

// giveRole is POST /carrier/{carrier}/roles: the seat's holder gives
// departments to another holder. The answer has the role and its token,
// once.
func (s *Server) giveRole(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	var req struct {
		Holder      string   `json:"holder"`
		Kind        string   `json:"kind"`
		Model       string   `json:"model"`
		Departments []string `json:"departments"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("malformed request: %w", err))
		return
	}
	if err := holderKind(req.Kind); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	role, token, err := s.Reg.Give(r.PathValue("carrier"), s.token(r), req.Holder, req.Kind, req.Model, req.Departments)
	if err != nil {
		code := http.StatusBadRequest
		if Refused(err) {
			code = http.StatusForbidden
		}
		fail(w, code, err)
		return
	}
	seat, _ := s.Reg.Seat(r.PathValue("carrier"))
	writeJSON(w, map[string]any{"role": role, "token": token, "seat": seat})
}

// takeRoleBack is POST /carrier/{carrier}/roles/back: the seat's holder
// takes departments back from a role, or the whole role when the request
// names no department.
func (s *Server) takeRoleBack(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	var req struct {
		Role        string   `json:"role"`
		Departments []string `json:"departments"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("malformed request: %w", err))
		return
	}
	if err := s.Reg.TakeBack(r.PathValue("carrier"), s.token(r), req.Role, req.Departments); err != nil {
		code := http.StatusBadRequest
		if Refused(err) {
			code = http.StatusForbidden
		}
		fail(w, code, err)
		return
	}
	seat, _ := s.Reg.Seat(r.PathValue("carrier"))
	writeJSON(w, map[string]any{"ok": "taken back", "seat": seat})
}

func (s *Server) departments(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	// manual takes the department off autopilot or gives it back. ask_from
	// is the least size of event that the day asks the seat about, for a
	// department that has a measure. Either can be sent without the other.
	var req struct {
		Department string `json:"department"`
		Manual     *bool  `json:"manual"`
		AskFrom    *int   `json:"ask_from"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("malformed request: %w", err))
		return
	}
	refuse := func(err error) {
		code := http.StatusBadRequest
		if Refused(err) {
			code = http.StatusForbidden
		}
		fail(w, code, err)
	}
	if req.Manual == nil && req.AskFrom == nil {
		refuse(fmt.Errorf("airline: say manual (true or false), ask_from (a size), or both"))
		return
	}
	// The whole request is checked before a part of it is done. Until 31
	// December 2026 a request with manual true and a size that the
	// department does not take set the department to manual and was then
	// refused, and a size with manual false was dropped with no word.
	if req.AskFrom != nil {
		if req.Manual != nil && !*req.Manual {
			refuse(fmt.Errorf("airline: ask_from is the size from which a manual department asks: it does not go with manual false"))
			return
		}
		if err := checkAskFrom(req.Department, *req.AskFrom); err != nil {
			refuse(err)
			return
		}
	}
	if req.Manual != nil {
		if err := s.Reg.SetManual(r.PathValue("carrier"), s.token(r), req.Department, *req.Manual); err != nil {
			refuse(err)
			return
		}
	}
	if req.AskFrom != nil && (req.Manual == nil || *req.Manual) {
		if err := s.Reg.SetAskFrom(r.PathValue("carrier"), s.token(r), req.Department, *req.AskFrom); err != nil {
			refuse(err)
			return
		}
	}
	seat, _ := s.Reg.Seat(r.PathValue("carrier"))
	writeJSON(w, seat)
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	var req struct {
		ID     string `json:"id"`
		Option string `json:"option"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("malformed request: %w", err))
		return
	}
	out, err := s.Reg.AnswerFor(r.PathValue("carrier"), s.token(r), req.ID, req.Option, DecideWait)
	if err != nil {
		code := http.StatusBadRequest
		if Refused(err) {
			code = http.StatusForbidden
		}
		fail(w, code, err)
		return
	}
	// The world took the answer and could not carry the choice out: the
	// decision is closed, and the answer has why.
	if out.Err != nil {
		body, code := RefusalBodyOf(out.Err, http.StatusConflict)
		body.Decided, body.Moves = &Decided{ID: req.ID, Option: req.Option}, out.Moves
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(body) //nolint:errcheck
		return
	}
	answer := map[string]any{"ok": "decided", "id": req.ID, "option": req.Option}
	if out.Result != "" {
		answer["result"] = out.Result
	}
	if len(out.Moves) > 0 {
		answer["moves"] = out.Moves
	}
	switch {
	case !out.Known:
		answer["note"] = "the world carries the choice out now: the tape has what it did, and a line of the kind refused when it could not"
	}
	writeJSON(w, answer)
}

func (s *Server) act(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	if _, _, known := s.Reg.Holder(code, s.token(r)); !known {
		fail(w, http.StatusForbidden, ErrNotHeld)
		return
	}
	var a Action
	// A plan of revenue management can be a rule for each flight.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("malformed request: %w", err))
		return
	}
	// The request is read 2 times: as the lever, and as the fields that
	// were given, which the check of the arguments needs.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("malformed request: a lever is a JSON object: %w", err))
		return
	}
	if err := json.Unmarshal(body, &a); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("malformed request: %w", err))
		return
	}
	a.clean()
	// A lever is used by the holder of its department. A kind that is no
	// lever is refused by the check of the arguments, with the levers.
	who, _, _ := s.Reg.Holder(code, s.token(r))
	dept, isLever := DepartmentOfAction(a.Kind)
	if isLever {
		if _, err := s.Reg.May(code, s.token(r), dept); err != nil {
			s.Reg.AuditLever(code, who, dept, a, "", "", "", err)
			fail(w, http.StatusForbidden, err)
			return
		}
	}
	// The fields of the request against the table of the levers: a field
	// that the lever does not take, a field that it needs, half of a pair
	// (check.go). The world does not have a lever that is refused here.
	if err := CheckAction(raw); err != nil {
		if isLever {
			s.Reg.AuditLever(code, who, dept, a, "", "", "", err)
		}
		fail(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	// What the lever's policy is before and after it, where the world
	// says so: the audit has both.
	before, after := "", ""
	policies, _ := s.view().(Policies)
	if policies != nil && isLever {
		before, _ = policies.Policy(code, a)
	}
	// The moves of machines that the world makes for the lever: its code
	// tells them with Made, and the answer has them.
	ctx, made := Collect(ctx)
	result, err := s.view().Act(ctx, code, a)
	if policies != nil && isLever && err == nil {
		after, _ = policies.Policy(code, a)
	}
	if isLever {
		s.Reg.AuditLever(code, who, dept, a, before, after, result, err)
	}
	if err != nil {
		body, status := RefusalBodyOf(err, http.StatusBadRequest)
		body.Moves = made()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(body) //nolint:errcheck
		return
	}
	s.Reg.Emit(code, "action", a.Kind+" "+a.Flight+": "+result, a)
	answer := map[string]any{"ok": "done", "result": result}
	list := made()
	if len(list) > 0 {
		answer["moves"] = list
	}
	// "Done" is said with what was done. A lever that moves a thing of a
	// class (ActionInfo.Class) and whose code told no move does not have
	// the word: the world did not say what it changed, and the answer
	// says that.
	if info, _ := ActionOf(a.Kind); info.movesAThing(raw) && len(list) == 0 {
		answer["ok"] = NoMove
		answer["note"] = fmt.Sprintf("the lever %s moves a %s, and the world told no move of one: it did not say what it changed. Read the %s again before you go on", a.Kind, info.Class, info.Class)
	}
	if before != after {
		// What the lever changed, where the world says the value that it
		// sets.
		answer["was"], answer["is"] = before, after
	}
	writeJSON(w, answer)
}

// events streams a carrier's tape as server-sent events.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	if s.streams.Add(1) > maxStreams {
		s.streams.Add(-1)
		http.Error(w, "too many open streams", http.StatusServiceUnavailable)
		return
	}
	defer s.streams.Add(-1)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	ch, cancel := s.Reg.Subscribe(r.PathValue("carrier"))
	defer cancel()
	for _, e := range s.Reg.Tape(r.PathValue("carrier")) {
		b, _ := json.Marshal(e)
		fmt.Fprintf(w, "data: %s\n\n", b)
	}
	fl.Flush()
	keep := time.NewTicker(15 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-ch:
			b, _ := json.Marshal(e)
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		case <-keep.C:
			fmt.Fprint(w, ": keep\n\n")
			fl.Flush()
		}
	}
}

// Each page is served by ui.WritePage: the scripts that run are the
// page's own, which have the nonce of the answer, the fetches go to this
// origin, nobody frames it, and the browser guesses no type.

// codeRe is the shape of a designator the page may reflect: two or three
// letters or digits. Anything else is not a carrier and never reaches the
// markup.
// maxStreams caps the event streams held open at once: a page reconnects,
// a script opening thousands does not get to.
const maxStreams = 256

var codeRe = regexp.MustCompile(`^[A-Z0-9]{2,3}$`)

func (s *Server) lobbyPage(w http.ResponseWriter, r *http.Request) {
	ui.WritePage(w, lobbyHTML)
}

func (s *Server) opsPage(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(r.PathValue("carrier"))
	if !codeRe.MatchString(code) {
		http.NotFound(w, r)
		return
	}
	ui.WritePage(w, carrierPage(opsHTML, code, "airline"))
}

// carrierPage fills a carrier's page: its code, the bar and its tabs.
// The code has passed codeRe.
func carrierPage(page, code, desk string) string {
	page = strings.ReplaceAll(page, "{{NAV}}", ui.Nav("airlines"))
	page = strings.ReplaceAll(page, "{{TABS}}", ui.CarrierTabs(code, desk))
	page = strings.ReplaceAll(page, "{{CODE}}", html.EscapeString(code))
	// The script that shows the answer of a command (answerpage.go).
	page = strings.ReplaceAll(page, "{{ANSWER}}", answerJS)
	return strings.ReplaceAll(page, "{{CARRIER}}", html.EscapeString(code))
}
