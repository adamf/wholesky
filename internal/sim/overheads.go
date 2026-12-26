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
// cost for a seat-mile of that plan. It is then a rate for each
// seat-mile that the carrier schedules, and the day is charged it by the
// hour whether its flights fly or not, as it is charged for its
// aircraft. It does not move when a seat saves on a line that the world
// does model: a rate that was worked out again each day would take each
// saving back.
//
// 2019 is the year of the world's other Form 41 figures. A carrier whose
// aircraft have fewer than 100 seats on average is a regional carrier:
// the table has none, they are paid by the departure and not by the
// seat, and the world gives them no such line.

// nonFuelPerESM is a carrier's cost other than fuel for an equivalent
// seat-mile, in cents, by its kind: Form 41 for 2019.
var nonFuelPerESM = map[equipment.Model]float64{
	equipment.Network:      11.24,
	equipment.LowCost:      8.03,
	equipment.UltraLowCost: 5.34,
}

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
// less what the world's models cost. It is never less than nothing.
func overheadRate(model equipment.Model, haulMiles, modelled float64) float64 {
	if haulMiles <= 0 {
		return 0
	}
	return math.Max(0, nonFuelPerESM[model]*math.Sqrt(baseHaul/haulMiles)-modelled)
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
		rate, haul := 0.0, p.seatMiles/p.seats
		modelled := float64(p.nonFuel) / p.seatMiles
		if p.seats/p.flights >= regionalSeats {
			rate = overheadRate(equipment.ModelOf(code), haul, modelled)
		}
		e.mu.Lock()
		if e.overhead == nil {
			e.overhead = map[string]float64{}
		}
		e.overhead[code] = rate
		e.mu.Unlock()
		s.log.Info("staff and overheads that the world does not model", "carrier", code, "kind", string(equipment.ModelOf(code)),
			"haul_miles", math.Round(haul), "modelled_cents_a_seat_mile", math.Round(modelled*100)/100, "rate_cents_a_seat_mile", math.Round(rate*100)/100)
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
