package sim

import (
	"math"

	"github.com/adamf/wholesky/internal/equipment"
)

// The staff and the overheads that the world does not model.
//
// The scorecard prices what the world flies: the fuel a flight burned,
// its crew, its maintenance, the airports and the airspace, the handler
// at the gate, the aircraft, and what its sale cost. An airline pays for
// more than its flights: the people who are not crews or handlers, in
// reservations, sales, stations, planning and management, and the
// catering, the insurance, the computers and the offices. The world has
// no model of them. On 20 December 2026 a day of 4 large United States
// carriers ended with margins of 43 to 48 %. Their revenue for a
// seat-mile was what Form 41 gives, and their cost was two thirds of it.
//
// One line now carries what is not modelled. The carriers of the United
// States report their costs to the Department of Transportation on Form
// 41, and the Airline Data Project of the Massachusetts Institute of
// Technology tabulates them by kind of carrier. Its table "System Total
// Expense per Equivalent Seat Mile (CESM ex fuel and Transport
// Related)" has, for 2019, 11.24 cents for the network carriers, 8.03
// for the hybrid carriers and 5.34 for the ultra-low-cost carriers. An
// equivalent seat-mile is a seat-mile at the average haul of the 15
// carriers, 1,152 miles: a carrier's cost for a seat-mile at its own
// haul is that figure times the square root of 1,152 over the haul.
//
// The line is set once for a carrier, from its first day's plan: the
// table's figure at the carrier's haul, less what the world's own models
// cost for a seat-mile of that plan, and less what the events of a day
// cost. It is then a rate for each seat-mile that the carrier schedules,
// and the day is charged it by the hour whether its flights fly or not,
// as it is charged for its aircraft. It does not move when a seat saves
// on a line that the world does model: a rate that was worked out again
// each day would take each saving back.
//
// The table stops at 2020, and the fares are of 2025 and 2026. The
// figures of 2019 are brought to 2025 by what the carriers' own cost for
// a seat-mile without fuel did between the 2 years, from their reports
// (sinceTable). A carrier whose aircraft have fewer than 100 seats on
// average is a regional carrier: the table has none, they are paid by
// the departure and not by the seat, and the world gives them no such
// line.
//
// The rate has the version of the world's models (overheadModels). A
// world that starts from a state file whose rates are of another version
// works each rate out again. Inside a run a rate does not move.

// nonFuelPerESM is a carrier's cost other than fuel for an equivalent
// seat-mile, in cents, by its kind: Form 41 for 2019.
var nonFuelPerESM = map[equipment.Model]float64{
	equipment.Network:      11.24,
	equipment.LowCost:      8.03,
	equipment.UltraLowCost: 5.34,
}

// costYear is the year that the table's figures are brought to. It is
// the year of most of the quarters of the fares.
const costYear = 2025

// sinceTable is a carrier's cost for a seat-mile without fuel in
// costYear over that of 2019, by its kind, from the carriers' reports of
// the fourth quarter of each year.
//
// A network carrier: United 12.64 cents over 10.21, Delta 13.86 over
// 10.52 and American 14.12 over 11.46, which are 1.238, 1.317 and 1.232.
// Weighted by their seat-miles of 2025 that is 1.262. A hybrid carrier:
// Southwest 12.44 over 9.62. No report of an ultra-low-cost carrier was
// read: its factor is the mean of the 4, and it is an estimate.
var sinceTable = map[equipment.Model]float64{
	equipment.Network:      1.262,
	equipment.LowCost:      1.293,
	equipment.UltraLowCost: 1.270,
}

// overheadModels is the version of the world's models that a rate is
// worked out against. Add 1 when a model begins to charge, or stops
// charging, a cost that Form 41 has in its total: the rate of each
// carrier is then worked out again at the next start, and the new cost
// is not charged a second time in the rate.
//
//	1  20 December 2026: the plan's crews, maintenance, airports,
//	   airspace, handling, aircraft and selling. Form 41 for 2019.
//	2  27 December 2026: the figures of 2025, and the events of a day
//	   for a network carrier and a hybrid carrier: the work on defects,
//	   de-icing, delays, passenger rights, denied boarding, bags,
//	   diversions, ferry flights, the agents of a late or cancelled
//	   flight and the seats on other carriers.
const overheadModels = 2

// eventsPerESM is what the events of a day cost a carrier for an
// equivalent seat-mile, in cents, by its kind. The plan of a day has no
// price for them: a defect, a de-icing, a delay and what the law owes a
// passenger come with the day. Form 41 has them in its total, and the
// world charges them as lines of their own, so they come out of the
// rate. The figures are the world's own, and they are of 1 day: the
// recorded day of American, Delta, United and Southwest in the measure
// (TestWhatAWeekOfMoneyIsOnAWorld with WHOLESKY_MONEY=day, 27 December
// 2026). The delays, what the law owes, the agents of a late flight, the
// denied boardings and the work on defects cost 0.42 cents for an
// equivalent seat-mile of the 3 network carriers, and 0.33 of Southwest.
// No ultra-low-cost carrier was in that day, so that kind has no figure
// and nothing is taken out for it. A week was not measured.
var eventsPerESM = map[equipment.Model]float64{
	equipment.Network:      0.42,
	equipment.LowCost:      0.33,
	equipment.UltraLowCost: 0,
}

// tableAt is the table's figure for a carrier of a kind in costYear, in
// cents for an equivalent seat-mile.
func tableAt(model equipment.Model) float64 { return nonFuelPerESM[model] * sinceTable[model] }

const (
	// baseHaul is the haul of an equivalent seat-mile, in miles.
	baseHaul = 1152.0
	// regionalSeats is the average number of seats under which a carrier
	// is a regional one.
	regionalSeats = 100
	milesPerKM    = 1 / 1.609344
)

// overheadRate is the cost that the world does not model, in cents for
// a seat-mile: the table's figure for a carrier of the kind at its haul,
// less what the events of a day cost at that haul, less what the world's
// models cost for the plan. It is never less than nothing.
func overheadRate(model equipment.Model, haulMiles, modelled float64) float64 {
	if haulMiles <= 0 {
		return 0
	}
	return math.Max(0, (tableAt(model)-eventsPerESM[model])*math.Sqrt(baseHaul/haulMiles)-modelled)
}

// overheadBasis is what a carrier's rate was worked out from. A seat
// reads it in the finance tool.
type overheadBasis struct {
	// Models is the version of the world's models, and Day the day of the
	// world on which the rate was worked out.
	Models int    `json:"models"`
	Day    int64  `json:"day"`
	Kind   string `json:"kind"`
	// Table is the table's figure for an equivalent seat-mile of a
	// carrier of the kind, in cents, brought to Year. Haul is the
	// carrier's haul in miles, and AtHaul the table's figure there.
	Table  float64 `json:"table_cents"`
	Year   int     `json:"table_year"`
	Haul   float64 `json:"haul_miles"`
	AtHaul float64 `json:"at_haul_cents"`
	// Events is what the events of a day cost at the haul, Modelled what
	// the world's models cost for a seat-mile of the plan, and Rate what
	// is left: each in cents for a seat-mile.
	Events   float64 `json:"events_cents"`
	Modelled float64 `json:"modelled_cents"`
	Rate     float64 `json:"rate_cents"`
	// Regional says that the carrier's aircraft have fewer than 100 seats
	// on average, and that it has no rate.
	Regional bool `json:"regional,omitempty"`
}

// basisOf works a carrier's rate out from its plan.
func basisOf(model equipment.Model, p costPlan, day int64) overheadBasis {
	haul := p.seatMiles / p.seats
	adjust := math.Sqrt(baseHaul / haul)
	b := overheadBasis{Models: overheadModels, Day: day, Kind: kindWords(model), Table: tableAt(model), Year: costYear, Haul: haul,
		AtHaul: tableAt(model) * adjust, Events: eventsPerESM[model] * adjust, Modelled: float64(p.nonFuel) / p.seatMiles}
	if p.seats/p.flights < regionalSeats {
		b.Regional = true
		return b
	}
	b.Rate = overheadRate(model, haul, b.Modelled)
	return b
}

// costPlan is a carrier's day as scheduled: its seat-miles, its seats,
// its flights, and what the world's models cost for it other than fuel,
// in cents.
//
// With the calendar the day is the average day of the week: each flight
// counts for the share of the days on which it flies. A flight on 5 days
// of 7 was in the plan as a flight of each day.
type costPlan struct {
	seatMiles float64
	seats     float64
	flights   float64
	nonFuel   int64
}

// costPlanOf prices a carrier's scheduled day with the world's own models,
// leaving out the fuel.
func (s *Sim) costPlanOf(code string) costPlan {
	var p costPlan
	e := s.econ
	w := seatWorld{s}
	roster := s.Workforce != nil && s.Workforce.Roster(code) != nil
	s.flightsMu.RLock()
	flights := s.timetable(code)
	s.flightsMu.RUnlock()
	for _, f := range flights {
		// The table's figure leaves out what a carrier pays its regional
		// carriers, which Form 41 has under transport-related expenses.
		// The plan leaves out the flights that they fly for it.
		if f.Operator != "" {
			continue
		}
		booked, seats := w.booked(f)
		if seats <= 0 {
			seats = f.Seats
		}
		if booked <= 0 {
			// A world with no fill: a flight as full as the average.
			booked = seats * 82 / 100
		}
		share := s.perDay(f)
		fc := e.flightCost(f, min(booked, seats))
		cost := fc.Maintenance + fc.Reserves + fc.Airports + fc.Navigation + fc.Handling
		if !roster {
			block := f.BlockMin
			if block <= 0 {
				block = f.ArrMin - f.DepMin
			}
			cost += int64(block) * costPerBlockMinCrew
		}
		p.nonFuel += int64(math.Round(share * float64(cost)))
		p.seatMiles += share * float64(seats) * float64(f.KM) * milesPerKM
		p.seats += share * float64(seats)
		p.flights += share
	}
	if roster {
		if wc, ok := s.Workforce.Costs(code, dayEnd); ok {
			p.nonFuel += wc.Pay + wc.PerDiem + wc.Hotels + wc.Premium + wc.Reserves
		}
	}
	rent, own := e.fixedCosts(code, 1)
	acct := s.accountOf(code)
	p.nonFuel += rent + own + acct.System + acct.Commission + acct.Own + acct.Payment
	return p
}

// setOverheads gives each carrier that has none its rate for the staff
// and the overheads that the world does not model. It is called when a
// day's books are in, and a carrier's rate is set once.
func (s *Sim) setOverheads() {
	e := s.econ
	if e == nil {
		return
	}
	for code := range s.Tenants {
		e.mu.Lock()
		_, set := e.overhead[code]
		e.mu.Unlock()
		if set {
			continue
		}
		p := s.costPlanOf(code)
		if p.flights == 0 || p.seatMiles <= 0 {
			continue
		}
		b := basisOf(equipment.ModelOf(code), p, e.day.Load())
		e.mu.Lock()
		if e.overhead == nil {
			e.overhead = map[string]float64{}
		}
		if e.overheadBasis == nil {
			e.overheadBasis = map[string]overheadBasis{}
		}
		e.overhead[code], e.overheadBasis[code] = b.Rate, b
		e.mu.Unlock()
		s.log.Info("staff and overheads that the world does not model", "carrier", code, "kind", b.Kind, "models", b.Models,
			"haul_miles", math.Round(b.Haul), "modelled_cents_a_seat_mile", math.Round(b.Modelled*100)/100, "rate_cents_a_seat_mile", math.Round(b.Rate*100)/100)
	}
}

// overheadFor is what a carrier's unmodelled staff and overheads cost
// for a share of a day, in cents: its rate for each seat-mile scheduled.
func (s *Sim) overheadFor(code string, seatMiles, share float64) int64 {
	e := s.econ
	if e == nil {
		return 0
	}
	e.mu.Lock()
	rate := e.overhead[code]
	e.mu.Unlock()
	return int64(math.Round(rate * seatMiles * share))
}
