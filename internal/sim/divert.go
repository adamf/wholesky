package sim

// The passengers of a flight that lands at another airport.
//
// A night rule can close an airport to a flight that is in the air, or a
// seat can choose to fly to the nearest airport that is open
// (internal/dayplan/surface.go). Until 24 December 2026 the world sent the
// diversion message, let the flight's departure control record go, and
// did no more. Its passengers were taken as at their own airport at the
// flight's time: they made their connections there, and the scorecard had
// no cost.
//
// The passengers are now carried on, by 1 of 2 ways.
//
//   - By road, when the 2 airports are within roadWithin kilometres of
//     each other by the great circle. The coaches leave roadReady minutes
//     after the flight is at its gate, and make roadKMH kilometres of the
//     great circle in an hour.
//   - On a flight, when the airports are further apart. The airline flies
//     the passengers on when their own airport opens. The flight leaves
//     no sooner than dayplan.FerryTurn minutes after the aircraft came
//     in, and lands no sooner than the airport opens. It takes the time
//     of a ferry over the pair. An airport that a person closed has no
//     time at which it opens: the world takes the midnight after the
//     landing, until a person opens the airport (dayplan.Plan.ShutFor).
//
// Either way the passengers are at their own airport later than the
// flight's time, and a passenger who was to connect there is late for the
// connection by that much: the counter of the flight onward reads the
// same delay (inboundDelay), and counts a missed connection as it does
// behind any late flight.
//
// The scorecard has 2 costs for each passenger, from the minute at which
// the flight is at its gate. The first is the way on, on the line
// "diversions": the road, or a seat on the flight onward. The second is
// what the law owes a passenger who arrives that late, on the line
// "passenger rights", in place of what it owes for the flight's own
// delay. The second cost is not for a passenger who missed a connection
// at the airport: the law owes that passenger 1 time, by the delay at the
// final destination of the booking (owedHere).
//
// The aircraft is where it landed. The plan has it there, the next leg of
// its line has no aircraft, and the operations desk recovers the line or
// ferries the aircraft to where its line begins the next day, as for any
// aircraft out of place (recovery.go). The ferry lever has an aircraft
// land at an airport with a night rule when that airport opens, and the
// desk's own recovery flies no ferry that would land there sooner.

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/airport"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rights"
	"github.com/adamf/wholesky/internal/world"
)

// The numbers of a diversion. Each is the world's.
const (
	// roadWithin is the longest way, in kilometres by the great circle,
	// over which the passengers of a diverted flight go to their own
	// airport by road.
	roadWithin = 150
	// roadReady is the minutes from the flight's arrival at its gate to
	// the departure of the coaches: the passengers and the bags come off,
	// and the coaches come.
	roadReady = 60
	// roadKMH is the kilometres of the great circle that a coach makes in
	// an hour. The road is longer than the great circle.
	roadKMH = 50
	// costPerRoadKM is what the carrier pays for 1 passenger over 1
	// kilometre of the great circle by road, in cents. No source was read
	// for it. A passenger whom the airline flies on costs
	// costPerCancelledPax, the estimate for a passenger who is moved to
	// another flight.
	costPerRoadKM = 25
	// costDiversions is the scorecard's line for the way on of the
	// passengers of the flights that landed at another airport.
	costDiversions = "diversions"
)

// The 2 ways on.
const (
	byRoad  = "road"
	flownOn = "flown on"
)

// carriedOn is how the passengers of a flight that lands at another
// airport reach their own: the way, the minute at which the flight is at
// its gate at the other airport, the minute at which the passengers are
// at their own, and the kilometres between the 2. ok is false for a
// flight that lands at its own airport.
func (s *Sim) carriedOn(f world.Flight, fate dayplan.Flight) (how string, landed, there, km int, ok bool) {
	if fate.Divert == "" || fate.Cancelled {
		return "", 0, 0, 0, false
	}
	a, b := s.airports[fate.Divert], s.airports[f.To]
	km = int(math.Round(kmBetween(a.Lat, a.Lon, b.Lat, b.Lon)))
	landed = f.ArrMin + fate.ArrDelay
	if km <= roadWithin {
		return byRoad, landed, landed + roadReady + (km*60+roadKMH-1)/roadKMH, km, true
	}
	// The airport opens when its night rule ends, or when it takes
	// landings again after a closure or weather under the limits.
	opens := landed + max(s.opensIn(f.To, landed), s.flightPlan(f).ShutFor(f.To, landed))
	return flownOn, landed, max(opens, landed+dayplan.FerryTurn+s.ferryBlock(fate.Divert, f.To)), km, true
}

// opensIn is the minutes from a minute of the day until an airport is
// open to a landing: 0 when it is open at that minute, or has no night
// rule. The landing is of a flight that the day made late, so it has the
// minutes that the airport gives a late flight. It reads the airports'
// rules and not the plan: the plan asks the desk about a ferry with its
// lock held (deskRecovers).
func (s *Sim) opensIn(iata string, minute int) int {
	// An airport with no rule has a rule with no hours.
	rule, _ := airport.CurfewOf(iata)
	loc, err := time.LoadLocation(s.airports[iata].TZ)
	if err != nil || s.airports[iata].TZ == "" {
		return 0
	}
	_, minutes := rule.Closed(s.utcPlan().Day.Add(time.Duration(minute)*time.Minute).In(loc), false, true)
	return minutes
}

// diversionOf is a flight that lands at another airport with what becomes
// of its passengers, as the board, the operations centre and the
// scorecard have it at a minute of the day. passengers is the passengers
// on the flight. It is nil for a flight that lands at its own airport.
func (s *Sim) diversionOf(f world.Flight, fate dayplan.Flight, passengers int, pos float64) *airline.Diversion {
	how, landed, there, km, ok := s.carriedOn(f, fate)
	if !ok {
		return nil
	}
	d := &airline.Diversion{Flight: f.Carrier + f.Number, Board: f.From, At: fate.Divert, To: f.To, KM: km, How: how,
		Landed: hhmm(landed), There: hhmm(there), Late: there - f.ArrMin, Passengers: passengers}
	each := int64(costPerCancelledPax)
	if how == byRoad {
		each = int64(km) * costPerRoadKM
	}
	d.Cost = int64(passengers) * each
	// What the law owes a passenger who is that late at the airport of the
	// ticket. A passenger who waits for the airport to open waits a night.
	from, to := s.airports[f.From], s.airports[f.To]
	reg := rights.Of(from.Country, to.Country, s.carriers[f.Carrier].Country)
	intra := rights.Intra(reg, from.Country, to.Country)
	owed := rights.For(rights.Disruption{Regime: reg, KM: f.KM, Intra: intra, Domestic: intra, Cause: s.causeOf(f, fate, reg),
		ArrDelay: d.Late, DepDelay: d.Late, Overnight: how == flownOn})
	d.Owed = int64(s.owedHere(f, passengers))*(owed.Compensation+owed.Care) + s.madeCost(f, passengers)
	switch {
	case pos < float64(landed):
		d.Where = "on the flight"
	case pos >= float64(there):
		d.Where = "at " + f.To
	case how == byRoad:
		d.Where = "on the road from " + fate.Divert + " to " + f.To
	default:
		d.Where = "at " + fate.Divert + ", until " + f.To + " opens"
	}
	way := "go the %d km to %s by road"
	if how == flownOn {
		way = "are flown the %d km to %s when it opens"
	}
	d.Text = fmt.Sprintf("lands at %s at %s. Its %d passengers "+way+" and are there at %s, %d minutes late. They are %s. The way on costs $%.2f, and the law owes them $%.2f",
		d.At, d.Landed, passengers, km, d.To, d.There, d.Late, d.Where, float64(d.Cost)/100, float64(d.Owed)/100)
	return d
}

// onBoard is the passengers of a flight for a diversion: those that its
// door counted, or those booked on it before the door has.
func (w seatWorld) onBoard(f world.Flight) int {
	booked, seats := w.booked(f)
	if t := w.s.Tenants[f.Carrier]; t != nil {
		if n, ok := t.Carried(f, w.s.dateOf(f.Carrier)); ok {
			booked = n
		}
	}
	return min(booked, seats)
}

// diversions is a carrier's flights of the day that land at another
// airport, in the order of the schedule.
func (w seatWorld) diversions(code string, pos float64) []airline.Diversion {
	out := []airline.Diversion{}
	for _, f := range w.s.flying(code) {
		fate := w.s.fateOf(f)
		if fate.Divert == "" {
			continue
		}
		if d := w.s.diversionOf(f, fate, w.onBoard(f), pos); d != nil {
			out = append(out, *d)
		}
	}
	return out
}

// landedElsewhere is the world's part when a flight is at its gate at
// another airport: the diversion message, and a line on the carrier's
// tape that says where the passengers go and what it costs. said says the
// carrier sent the message before: a flight that goes to its alternate
// says so when it leaves its hold.
func (s *Sim) landedElsewhere(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, reg, alt string, said bool) {
	s.divert(ctx, t, f, day, reg, alt, said)
	fate := s.fateOf(f)
	if d := s.diversionOf(f, fate, seatWorld{s}.onBoard(f), float64(f.ArrMin+fate.ArrDelay)); d != nil && s.Airline != nil {
		s.Airline.Emit(f.Carrier, "incident", flightName(f)+" "+d.Text, map[string]any{"flight": f.Carrier + f.Number, "board": f.From, "divert": alt})
	}
}
