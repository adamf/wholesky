// Package dispatch is the world's dispatch desk: the figures of each
// aircraft type, the rules that a flight is planned under, and the release
// of a flight. The arithmetic of the fuel is jetway's pkg/dispatch, which
// has no aircraft data. The figures here are the world's.
//
// # The figures of a type
//
// The burn is from the table that the scorecard has used since the world
// had an economy (internal/refdata, aircraft.csv): EUROCONTROL's fuel of a
// landing and take-off cycle, and a line through its climb, cruise and
// descent fuel by stage length. The world reads the table in this way.
//
//   - The cruise burn for 1 hour is the table's burn for 1 kilometre times
//     the speed of the type.
//   - A route is RouteFactor times the great circle, as the scorecard had
//     it.
//   - The cycle has 26 minutes of taxi. The world takes TaxiShare of the
//     cycle's fuel as those minutes, and the rest as the fuel of the
//     take-off, the climb out and the approach.
//   - A hold burns HoldShare of the cruise burn.
//
// TaxiShare and HoldShare are the world's own numbers: no page was read
// for them. A flight with 26 minutes of taxi and no fuel to carry burns
// what the scorecard gave it before.
//
// The speeds of the Airbus A320 and A321 (829 km/h) and of the ATR 72 (510
// km/h) are from the specification tables of Wikipedia's pages for the
// types. Those tables give no cruise speed for the Boeing 787-9 and
// 777-300ER: 903 and 892 km/h are the world's own. The fuel that the
// tanks hold is from the same pages: 5,000 kg for the ATR 72, 27,200 and
// 30,030 litres for the A320 and the A321, 101,522 kg for the 787-9 and
// 145,538 kg for the 777-300ER. The weights of an aircraft are those that
// load control has (the fleet data of the carrier's departure control
// system), so that the release and the loadsheet agree. A type with no row
// has weights as shares of its maximum take-off weight, which are the
// world's own.
//
// # The fuel to carry fuel
//
// A heavier aircraft burns more. The world's rule is that the burn of the
// cruise is in proportion to the weight: 1 kilogram more at the landing
// costs, for each hour of the flight, the cruise burn of 1 hour divided by
// the maximum landing weight. That is 2.8 to 4.0 per cent for the 5 types
// of the compiled world. The rule and its numbers are the world's own. The
// world takes the figures of the table as those of a flight that lands
// with its payload and with the fuel that its rules give each flight: its
// contingency and its final reserve. Each kilogram more at the landing
// costs fuel at that rate: the fuel to an alternate, the carrier's extra
// minutes and the fuel for the next leg.
package dispatch

import (
	"math"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	jd "github.com/adamf/jetway/pkg/dispatch"

	"github.com/adamf/wholesky/internal/refdata"
	"github.com/adamf/wholesky/internal/world"
)

// The world's own numbers.
const (
	// RouteFactor is the length of a route for each kilometre of the great
	// circle.
	RouteFactor = 1.05
	// TaxiShare is the share of the fuel of a landing and take-off cycle
	// that its CycleTaxi minutes of taxi burn.
	TaxiShare = 0.40
	CycleTaxi = 26
	// HoldShare is the burn of a hold as a share of the cruise burn.
	HoldShare = 0.85
	// PassengerKg is the weight of a passenger with hand baggage as load
	// control has it (jetway's dcs.StandardWeights), and BagKg the world's
	// estimate of the checked bags of 1 passenger before they are weighed.
	PassengerKg = 84
	BagKg       = 16
	// TankerMargin is the kilograms of the room for fuel that the desk
	// leaves free when it loads fuel for the next leg: each part of the
	// fuel is rounded up to a kilogram.
	TankerMargin = 3
	// KMPerNM is the kilometres of a nautical mile.
	KMPerNM = 1.852
	// TwoRunways is the departures of a day from which the world takes an
	// airport to have 2 separate runways. The world has no runway data.
	TwoRunways = 250
	// The lowest minimum of an instrument approach at each airport of the
	// world, as a height in feet and a visibility in metres.
	ApproachMinimum    = 200
	ApproachVisibility = 800
)

// speeds is the cruise speed of a type in kilometres an hour.
var speeds = map[string]float64{"AT7": 510, "320": 829, "321": 829, "789": 903, "77W": 892}

// bodySpeed is the cruise speed of a type that has no row, by its body.
var bodySpeed = map[string]float64{"T": 510, "R": 800, "N": 829, "W": 900}

// tanks is the usable fuel that the tanks of a type hold, in kilograms. A
// figure in litres is at the weight of a gallon that the fuel market has
// (3.04 kg for 3.785 litres).
var tanks = map[string]int{"AT7": 5000, "320": 21846, "321": 24119, "789": 101522, "77W": 145538}

// Figures is the world's figures of an aircraft of a type with a count of
// seats.
type Figures struct {
	// Body is T for a turboprop, R for a regional jet, N for a narrow-body
	// and W for a wide-body.
	Body string
	// Performance is the burn, the speed in knots and the cost of weight.
	// Its Weight is not set: a flight sets it from its own weights.
	Performance jd.Performance
	// SpeedKMH is the cruise speed in kilometres an hour.
	SpeedKMH float64
	// Weights is the dry operating weight and the limits. Its Payload is
	// not set.
	Weights jd.Weights
}

// Of is the figures of a type. fleet is the fleet data of load control.
func Of(equipment string, seats int, fleet *dcs.FleetData) Figures {
	a, ok := refdata.AircraftType(equipment)
	if !ok {
		a = nearest(seats)
	}
	speed := speeds[strings.ToUpper(equipment)]
	if speed == 0 {
		speed = bodySpeed[a.Body]
	}
	// A denser cabin is heavier: a tenth of the difference in seats, as
	// the scorecard had it.
	dense := 1.0
	if seats > 0 && a.Seats > 0 && seats != a.Seats {
		dense = 1 + 0.1*(float64(seats)/float64(a.Seats)-1)
	}
	cruise := a.BurnPerKM * speed * dense
	f := Figures{Body: a.Body, SpeedKMH: speed, Performance: jd.Performance{
		Cruise: cruise, Hold: cruise * HoldShare, Taxi: a.LTOFuel * TaxiShare / CycleTaxi * dense,
		Speed: speed / KMPerNM, Climb: (a.LTOFuel*(1-TaxiShare) + a.BurnFixed) * dense,
	}}
	mtow := int(math.Round(a.MTOW * 1000))
	f.Weights = jd.Weights{DryOperating: mtow * 55 / 100, MaxZeroFuel: mtow * 80 / 100, MaxTakeOff: mtow, MaxLanding: mtow * 85 / 100, MaxFuel: mtow * 26 / 100}
	if fleet != nil {
		if t, ok := fleet.Type(equipment); ok {
			f.Weights = jd.Weights{DryOperating: t.DOW, MaxZeroFuel: t.MZFW, MaxTakeOff: t.MTOW, MaxLanding: t.MLW, MaxFuel: t.MTOW * 26 / 100}
		}
	}
	if kg, ok := tanks[strings.ToUpper(equipment)]; ok {
		f.Weights.MaxFuel = kg
	}
	f.Performance.Carry = cruise / float64(f.Weights.MaxLanding)
	return f
}

// nearest is the type of the table that is nearest by seats.
func nearest(seats int) refdata.Aircraft {
	var best refdata.Aircraft
	for i, a := range refdata.AircraftTypes() {
		if i == 0 || math.Abs(float64(a.Seats-seats)) < math.Abs(float64(best.Seats-seats)) {
			best = a
		}
	}
	return best
}

// UnitedStates is the country of a carrier that plans under 14 CFR Part
// 121.
const UnitedStates = "United States"

// RulesFor is the rules that a flight is planned under. A carrier of the
// United States plans a flight between 2 airports of the 48 contiguous
// states under 14 CFR 121.639, and each other flight under 121.645, or
// 121.641 for a turboprop: 14 CFR 110.2 has those flights as flag
// operations. Each other carrier plans under the European scheme. That
// last choice is the world's own: the rules of the other states were not
// read.
func RulesFor(carrierCountry string, contiguous bool, body string) jd.Rules {
	switch {
	case carrierCountry != UnitedStates:
		return jd.EASA
	case contiguous:
		return jd.Domestic
	case body == "T":
		return jd.FlagPropeller
	}
	return jd.Flag
}

// AirMinutes is the minutes of a route of km kilometres of great circle in
// still air, at the speed of the type. The world has no wind.
func (f Figures) AirMinutes(km int) float64 {
	return float64(km) * RouteFactor / f.SpeedKMH * 60
}

// Input is what the desk knows of a flight when it releases it.
type Input struct {
	Flight world.Flight
	Rules  jd.Rules
	// Figures is the figures of the aircraft.
	Figures Figures
	// TaxiOut is the minutes from the gate to the take-off. Route is the
	// minutes that a route around an airspace adds to the flight.
	TaxiOut, Route int
	// Alternate is the alternate of the release and AlternateKM the great
	// circle to it from the destination. Alternate is "" when the schedule
	// has no airport for it.
	Alternate   string
	AlternateKM int
	// Destination is the forecast of the destination and what the rules
	// ask about it.
	Destination jd.Destination
	// Passengers is the passengers that the desk expects, and Cargo the
	// cargo and the mail in kilograms.
	Passengers, Cargo int
	// ExtraMinutes is the carrier's policy: minutes of a hold over the
	// rules. Tanker is the fuel that the carrier wants to carry for the
	// next leg, in kilograms.
	ExtraMinutes int
	Tanker       int
}

// Release is the dispatch release of a flight.
type Release struct {
	// Plan is the fuel plan.
	Plan *jd.Plan
	// RouteMin is the minutes of the route in the air: the still air time
	// and the minutes of a route around an airspace.
	RouteMin int
	// Alternate is the alternate that the release names. Required says the
	// rules require it with the forecast, and Why the reason. Carried says
	// the flight carries the fuel to it.
	Alternate   string
	AlternateKM int
	Required    bool
	Why         string
	Carried     bool
	// ExtraMinutes and Tanker are what the plan has of the carrier's
	// policy. The desk cuts both before it leaves payload behind.
	ExtraMinutes int
	Tanker       int
	// CargoLeft is the cargo and BagsLeft the checked bags that the flight
	// leaves behind to be within its limits, in kilograms. Over is the
	// limits that the flight is still over: with no cargo and no bag left
	// to leave, or with more fuel than its tanks hold.
	CargoLeft int
	BagsLeft  int
	Over      []jd.Excess
	// Passengers is the passengers of the plan, and Cargo the cargo that
	// the flight carries.
	Passengers, Cargo int
}

// Plan works out the release of a flight. The flight carries the fuel to
// its alternate when the rules require one. When a weight is over its
// limit the desk first takes off the carrier's extra minutes, then the
// cargo, and then checked bags. It leaves no passenger behind. The fuel
// for the next leg is loaded only in the room that the limits leave.
func Plan(in Input) (*Release, error) {
	fig := in.Figures
	r := &Release{Alternate: in.Alternate, AlternateKM: in.AlternateKM, ExtraMinutes: in.ExtraMinutes, Tanker: in.Tanker,
		Passengers: in.Passengers, Cargo: in.Cargo}
	air := fig.AirMinutes(in.Flight.KM) + float64(in.Route)
	r.RouteMin = int(math.Round(air))
	dest := in.Destination
	if dest.Flight == 0 {
		dest.Flight = time.Duration(air * float64(time.Minute))
	}
	if in.Rules.Alternate != nil {
		r.Required, r.Why = in.Rules.Alternate(dest)
	}
	r.Carried = r.Required && in.Alternate != ""
	build := func() (*jd.Plan, error) {
		perf, w := fig.Performance, fig.Weights
		w.Payload = r.Passengers*(PassengerKg+BagKg) + r.Cargo - r.BagsLeft
		req := jd.Request{Rules: in.Rules, Performance: perf, Trip: jd.Leg{Minutes: air}, TaxiMinutes: float64(in.TaxiOut),
			ExtraMinutes: float64(r.ExtraMinutes), Tanker: float64(r.Tanker), Weights: &w}
		if r.Carried {
			req.Alternates = []jd.Alternate{{Aerodrome: in.Alternate, Leg: jd.Leg{Minutes: fig.AirMinutes(in.AlternateKM)}}}
		}
		// The figures hold for a flight that lands with its payload, its
		// contingency and its final reserve. A plan with no weight to carry
		// gives the 2.
		perf.Carry = 0
		bare, err := jd.Build(jd.Request{Rules: in.Rules, Performance: perf, Trip: req.Trip, Weights: &w})
		if err != nil {
			return nil, err
		}
		req.Performance.Weight = float64(w.DryOperating + w.Payload + bare.Contingency + bare.Reserve)
		return jd.Build(req)
	}
	// The fuel for the next leg comes last, in the room that is left.
	r.Tanker = 0
	p, err := build()
	if err != nil {
		return nil, err
	}
	if len(p.Over) > 0 && r.ExtraMinutes > 0 {
		r.ExtraMinutes = 0
		if p, err = build(); err != nil {
			return nil, err
		}
	}
	// Payload: the cargo, and then the checked bags. The weight that the
	// flight is over comes off, and no more.
	if p.Underload < 0 {
		over := -p.Underload
		r.CargoLeft = min(r.Cargo, over)
		r.Cargo -= r.CargoLeft
		r.BagsLeft = min(r.Passengers*BagKg, over-r.CargoLeft)
		if p, err = build(); err != nil {
			return nil, err
		}
	}
	// Each kilogram for the next leg is a kilogram at the landing. At the
	// take-off it is that kilogram, the fuel to carry it, and the
	// contingency that the rules add for that fuel. The contingency is
	// weight at the landing too: it costs fuel to carry, and that fuel has
	// its contingency. With k for the fuel that carries 1 kg and c for the
	// share of the contingency, the sums settle at k(1+c)/(1-kc) kg for
	// each kilogram. Until 27 December 2026 the desk took k(1+c): on a leg
	// of 4 hours or more under the European scheme it loaded 1 to 4 kg too
	// many, and the release had the flight over its tanks or its take-off
	// weight by that much. TankerMargin kilograms of the room stay free
	// for the rounding of the parts.
	if in.Tanker > 0 {
		k, c := fig.Performance.Carry*air/60, in.Rules.ContingencyFuel
		carry := k * (1 + c) / (1 - k*c)
		if r.Tanker = min(in.Tanker, int(float64(p.FuelRoom)/(1+carry))-TankerMargin); r.Tanker > 0 {
			if p, err = build(); err != nil {
				return nil, err
			}
		} else {
			r.Tanker = 0
		}
	}
	r.Plan, r.Over = p, p.Over
	return r, nil
}
