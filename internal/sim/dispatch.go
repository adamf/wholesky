package sim

// The dispatch desk: the release of each flight before it leaves.
//
// Until 26 December 2026 the operations desk filed a flight plan with no
// alternate, load control had a fuel number of its own, and the scorecard
// gave a flight the fuel of its distance. A flight now has a dispatch
// release, 60 minutes before its time, when the desk files its flight
// plan. The release has the minutes of the route in the air, with the
// minutes of a route around an airspace; the alternate, and whether the
// rules require it with the day's weather at the destination; each part
// of the fuel; and the weights against the limits of the aircraft. The
// arithmetic is jetway's pkg/dispatch. The figures of the aircraft, the
// rules of each flight and the choice of the alternate are the world's:
// internal/dispatch and internal/dayplan/alternate.go say which page or
// which choice of the world each is from.
//
// What follows the release:
//
//   - The flight plan names the alternate in field 16 and the endurance in
//     item 19, and the loadsheet has the fuel of the release (host).
//   - The plan of the day has the alternate and the minutes that the
//     flight can hold. A flight in the air whose destination takes no
//     landing holds for those minutes and then flies to its alternate.
//   - The scorecard's fuel line is the fuel that each flight takes at its
//     gate, at the price of that airport: the fuel that it burns, less the
//     fuel that the leg before carried for it, and the fuel that it
//     carries for the next leg. The burn is the taxi out and in, the trip
//     with the minutes of its route and the fuel to carry fuel, a hold in
//     the air, and the flight to the alternate.
//   - A flight that is over a weight limit leaves cargo behind and then
//     checked bags, which follow on the next flight. It leaves no
//     passenger. A flight that needs more fuel than its tanks hold is not
//     landed for fuel: the release says that it is over.
//
// A carrier sets 2 things, each with a lever of operations. extrafuel is
// the minutes of holding fuel over the rules, and 0 is the default. tanker
// says whether a flight carries the fuel of the next leg of its aircraft
// when the fuel is cheaper where the flight leaves by more than the fuel
// that carries it, and on is the default. The dispatch desk gives the
// fuel cost of the day under a policy before the seat sets it
// (seatWorld.Dispatch). A release that the desk has given does not change
// when the policy does.
//
// The policy and the releases are not in the state file. A world that
// stops and starts again has the default policy, and works out the
// releases of the flights that have left again from the day as it is.

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	jd "github.com/adamf/jetway/pkg/dispatch"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/dispatch"
	"github.com/adamf/wholesky/internal/fuel"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// The limits of the policy, and the minutes before its time at which a
// flight is released.
const (
	maxExtraFuel   = 120
	releaseBefore  = 60
	releasesListed = 200
)

// dispatchPolicy is what a carrier has set for its releases. The zero
// value is the default: no extra minutes, and fuel for the next leg when
// it saves money.
type dispatchPolicy struct {
	extra    int
	noTanker bool
}

func (p dispatchPolicy) view() airline.DispatchPolicy {
	return airline.DispatchPolicy{ExtraMin: p.extra, Tanker: !p.noTanker}
}

// text is the policy in words.
func (p dispatchPolicy) text() string {
	tanker := "A flight carries the fuel of its aircraft's next leg when that saves money."
	if p.noTanker {
		tanker = "No flight carries fuel for the next leg."
	}
	if p.extra == 0 {
		return "Each flight carries the fuel of its rules and no more. " + tanker
	}
	return fmt.Sprintf("Each flight carries %d minutes of holding fuel over its rules. %s", p.extra, tanker)
}

// released is the release of a flight as the desk keeps it. A weight is
// in kilograms.
type released struct {
	rules                              string
	taxi, trip, contingency, alternate int32
	reserve, extra, tanker, carry      int32
	block, takeOff                     int32
	zeroFuel                           int32
	routeMin, altKM, altMin            int32
	extraMin, hold, endurance          int32
	alt, why                           string
	required, carried                  bool
	cargo, cargoLeft, bagsLeft         int32
	passengers                         int32
	over                               []jd.Excess
	// tankerIn is the fuel that the leg before carried for this flight,
	// and saving what the fuel for the next leg saves, in cents.
	tankerIn int32
	saving   int64
	// at is the minute of the day at which the desk released the flight,
	// and -1 for a release that the desk has not given.
	at int32
	// holdBurn and taxiBurn are the burn of the aircraft in a hold for 1
	// hour and on the ground for 1 minute, and altFuel the fuel of the
	// flight to the alternate.
	holdBurn, taxiBurn, altFuel float32
}

// dispatchDesk is the dispatch desks of the carriers of a world.
type dispatchDesk struct {
	mu       sync.Mutex
	policy   map[string]dispatchPolicy
	released map[string]*released
	// lines is the legs of each line of the schedule in the order of
	// time, by carrier and tail, and place the place of each leg in its
	// line.
	lines map[string][]world.Flight
	place map[string]int
	fleet *dcs.FleetData
	// price, when it is set, is the price of a gallon at an airport in
	// place of the economy's.
	price func(iata string) float64
}

// reset forgets the releases of the day that ends.
func (d *dispatchDesk) reset() {
	d.mu.Lock()
	d.released = nil
	d.mu.Unlock()
}

// resetOf is reset for the releases of some carriers.
func (d *dispatchDesk) resetOf(only map[string]bool) {
	d.mu.Lock()
	for key := range d.released {
		if keyOf(only, key) {
			delete(d.released, key)
		}
	}
	d.mu.Unlock()
}

// policyOf is the policy of a carrier.
func (s *Sim) dispatchPolicy(code string) dispatchPolicy {
	s.desk.mu.Lock()
	defer s.desk.mu.Unlock()
	return s.desk.policy[code]
}

// fuelPriceAt is the price that a carrier pays for a gallon at an airport
// on its operating day, and false in a world with no economy.
func (s *Sim) fuelPriceAt(carrier, iata string) (float64, bool) {
	if s.desk.price != nil {
		return s.desk.price(iata), true
	}
	if s.econ == nil {
		return 0, false
	}
	return s.econ.fuelPriceOn(s.econ.dayFor(carrier), iata), true
}

// lineOf is the legs of the line of a flight in the order of time, and
// the place of the flight in it. A flight with no tail is a line of 1.
func (s *Sim) lineOf(f world.Flight) ([]world.Flight, int) {
	if f.Tail == "" || s.Manifest == nil {
		return []world.Flight{f}, 0
	}
	return s.lineOfTail(f.Carrier, f.Tail), s.desk.place[dayplan.Key(f)]
}

// lineOfTail is the legs of the line with a name, in the order of time.
func (s *Sim) lineOfTail(carrier, tail string) []world.Flight {
	d := &s.desk
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lines == nil {
		d.lines, d.place = map[string][]world.Flight{}, map[string]int{}
		// The lines of the week: an index, which is made 1 time. A reader
		// of a line passes over a leg that does not fly today.
		for _, g := range s.everyFlight() {
			k := g.Carrier + "/" + g.Tail
			d.lines[k] = append(d.lines[k], g)
		}
		for _, legs := range d.lines {
			sort.SliceStable(legs, func(i, j int) bool { return legs[i].DepMin < legs[j].DepMin })
			for i, g := range legs {
				d.place[dayplan.Key(g)] = i
			}
		}
	}
	return d.lines[carrier+"/"+tail]
}

// nextLeg is the next leg that the aircraft of a flight flies, and false
// when the day has none. prevLeg is the leg that it flew before.
func (s *Sim) nextLeg(f world.Flight) (world.Flight, bool) { return s.flownBy(f, true) }

func (s *Sim) prevLeg(f world.Flight) (world.Flight, bool) { return s.flownBy(f, false) }

// flownBy is the leg that the aircraft of a flight flies after it, or
// flew before it, among the legs that fly.
//
// The fuel that a flight carries for the next leg is in its aircraft. A
// swap of the plan gives the later legs of a line to another aircraft
// (dayplan.Plan.Aircraft), and the aircraft of the flight then flies legs
// of that aircraft's line. The desk looks at the line of the flight, and
// at the line of each aircraft that flies a leg of it.
func (s *Sim) flownBy(f world.Flight, after bool) (world.Flight, bool) {
	own, _ := s.lineOf(f)
	ac := s.flightPlan(f).Aircraft(f)
	names, lines := []string{f.Tail}, [][]world.Flight{own}
	for _, g := range own {
		if name := s.flightPlan(g).Aircraft(g); !slices.Contains(names, name) {
			names, lines = append(names, name), append(lines, s.lineOfTail(f.Carrier, name))
		}
	}
	var best world.Flight
	found := false
	for _, legs := range lines {
		for _, g := range legs {
			if g.DepMin == f.DepMin || (g.DepMin > f.DepMin) != after || s.flightPlan(g).Aircraft(g) != ac || s.fateOf(g).Cancelled {
				continue
			}
			// The nearest in time.
			if !found || (g.DepMin < best.DepMin) == after {
				best, found = g, true
			}
		}
	}
	return best, found
}

// figuresOf is the world's figures of the aircraft of a flight.
func (s *Sim) figuresOf(f world.Flight) dispatch.Figures {
	d := &s.desk
	d.mu.Lock()
	if d.fleet == nil {
		d.fleet = host.Fleet()
	}
	fleet := d.fleet
	d.mu.Unlock()
	return dispatch.Of(f.Equipment, f.Seats, fleet)
}

// rulesOf is the rules that a flight is planned under. A carrier of the
// United States is a carrier that the world file has with that country,
// or whose hub is an airport of that country: the compiled world has
// Alaska Airlines with the country ALASKA.
func (s *Sim) rulesOf(f world.Flight, body string) jd.Rules {
	c := s.carriers[f.Carrier]
	country := c.Country
	if s.airports[c.Hub].Country == dispatch.UnitedStates {
		country = dispatch.UnitedStates
	}
	return dispatch.RulesFor(country, dayplan.Contiguous(s.airports[f.From]) && dayplan.Contiguous(s.airports[f.To]), body)
}

// destinationOf is what the rules ask about the destination of a flight:
// the forecast that the plan has for it, and the world's own minima.
func (s *Sim) destinationOf(f world.Flight, fate dayplan.Flight) jd.Destination {
	// The rules read the forecast around the time of the arrival: each
	// time is a minute of the day that is flown.
	at := func(minute int) time.Time { return s.dateOf(f.Carrier).Add(time.Duration(minute) * time.Minute) }
	d := jd.Destination{ETA: at(f.ArrMin + fate.ArrDelay), Runways: 1, Minimum: dispatch.ApproachMinimum, MinimumVisibility: dispatch.ApproachVisibility,
		Forecast: []jd.Forecast{{From: at(-dayMinutes), To: at(3 * dayMinutes), Ceiling: jd.NoCeiling, Visibility: dayplan.ClearVisibility}}}
	if s.flightPlan(f).Departures(s.Manifest, f.To) >= dispatch.TwoRunways {
		d.Runways = 2
	}
	for _, sky := range s.flightPlan(f).Forecast(f.To) {
		d.Forecast = append(d.Forecast, jd.Forecast{From: at(sky.Start), To: at(sky.End), Ceiling: sky.Ceiling, Visibility: sky.Visibility})
	}
	return d
}

// tankerFor is the fuel that a flight would carry for the next leg of its
// line under the policy: the fuel that the next leg burns, when a kilogram
// is cheaper here than there by more than the fuel that carries it. It is
// 0 when the carrier carries none, when the line has no next leg, and in
// a world with no fuel prices.
func (s *Sim) tankerFor(f world.Flight, fig dispatch.Figures, pol dispatchPolicy) (kg int, next world.Flight) {
	if pol.noTanker {
		return 0, next
	}
	// A line with no next leg has a leg with no airport.
	next, _ = s.nextLeg(f)
	if next.From != f.To {
		return 0, next
	}
	// A world with no fuel prices has a price of 0 at each airport, and
	// no saving.
	here, _ := s.fuelPriceAt(f.Carrier, f.From)
	there, _ := s.fuelPriceAt(f.Carrier, next.From)
	if t := jd.Tanker(1, fig.AirMinutes(f.KM), fig.Performance.Carry, here, there); t.Saving <= 0 {
		return 0, next
	}
	// What the next leg burns with no fuel to carry: its taxi out and in,
	// and its trip.
	nf := s.figuresOf(next)
	_, in := s.flightPlan(f).TaxiTimes(next.To)
	burn := nf.Performance.Taxi*float64(s.flightPlan(next).TaxiOut(next)+in) + nf.Performance.Climb + nf.Performance.Cruise*nf.AirMinutes(next.KM)/60
	return int(math.Ceil(burn)), next
}

// plan works out the release of a flight under a policy, with the fuel
// that the leg before carried for it.
func (s *Sim) planRelease(f world.Flight, fate dayplan.Flight, pol dispatchPolicy, tankerIn int32) (*released, error) {
	fig := s.figuresOf(f)
	rules := s.rulesOf(f, fig.Body)
	alt, km := s.flightPlan(f).Alternate(s.Manifest, f)
	booked, seats := seatWorld{s}.booked(f)
	cargo, mail := host.DeadLoad(f, s.dateOf(f.Carrier))
	want, next := s.tankerFor(f, fig, pol)
	in := dispatch.Input{Flight: f, Rules: rules, Figures: fig, TaxiOut: s.flightPlan(f).TaxiOut(f), Route: fate.Route, Alternate: alt, AlternateKM: km,
		Destination: s.destinationOf(f, fate), Passengers: min(booked, seats), Cargo: cargo + mail, ExtraMinutes: pol.extra, Tanker: want}
	r, err := dispatch.Plan(in)
	if err != nil {
		return nil, err
	}
	p := r.Plan
	out := &released{rules: rules.Name, taxi: int32(p.Taxi), trip: int32(p.Trip), contingency: int32(p.Contingency), alternate: int32(p.Alternate),
		reserve: int32(p.Reserve), extra: int32(p.Extra), tanker: int32(p.Tanker), carry: int32(p.Carry), block: int32(p.Block), takeOff: int32(p.TakeOff),
		zeroFuel: int32(p.ZeroFuelWeight), routeMin: int32(r.RouteMin), altKM: int32(km), altMin: int32(math.Round(fig.AirMinutes(km))),
		extraMin: int32(r.ExtraMinutes), hold: int32(p.HoldMinutes), endurance: int32(p.Endurance / time.Minute), alt: alt, why: r.Why,
		required: r.Required, carried: r.Carried, cargo: int32(r.Cargo), cargoLeft: int32(r.CargoLeft), bagsLeft: int32(r.BagsLeft),
		passengers: int32(r.Passengers), over: r.Over, tankerIn: tankerIn, at: -1,
		holdBurn: float32(fig.Performance.Hold), taxiBurn: float32(fig.Performance.Taxi)}
	out.altFuel = float32(fig.Performance.Climb + fig.Performance.Cruise*fig.AirMinutes(km)/60)
	if r.Carried {
		// The fuel that it carries to the alternate.
		out.altFuel = float32(p.Alternate)
	} else if alt != "" {
		// A flight with no fuel for an alternate holds on what it has over
		// its final reserve and the fuel to reach one.
		out.hold = int32(math.Max(0, p.HoldMinutes-float64(out.altFuel)/fig.Performance.Hold*60))
	}
	if r.Tanker > 0 {
		here, _ := s.fuelPriceAt(f.Carrier, f.From)
		there, _ := s.fuelPriceAt(f.Carrier, next.From)
		t := jd.Tanker(float64(r.Tanker), fig.AirMinutes(f.KM)+float64(fate.Route), fig.Performance.Carry, here/fuel.KgPerGallon, there/fuel.KgPerGallon)
		out.saving = cents(t.Saving)
	}
	return out, nil
}

// releaseOf is the release of a flight. With keep the desk gives the
// release, and it does not change again: the flight is at its time, or
// has left. Without keep it is what the desk would give now. It is nil
// for a flight that cannot be planned.
func (s *Sim) releaseOf(f world.Flight, keep bool) *released {
	key := dayplan.Key(f)
	d := &s.desk
	fate := s.fateOf(f)
	if fate.Cancelled {
		// Cancelled, or not of this day of the week (Off): a flight that
		// does not fly has no release.
		return nil
	}
	if r := s.given(f); r != nil {
		return r
	}
	// The fuel that the leg before carried for this flight.
	var in int32
	if prev, ok := s.prevLeg(f); ok && prev.To == f.From {
		if pr := s.releaseOf(prev, keep); pr != nil {
			in = pr.tanker
		}
	}
	r, err := s.planRelease(f, fate, s.dispatchPolicy(f.Carrier), in)
	if err != nil || !keep {
		return r
	}
	r.at = int32(max(s.minuteOf(f.Carrier), 0))
	// 2 callers at the same moment each work the release out, and the desk
	// keeps the second: both are of the same day and the same policy.
	d.mu.Lock()
	if d.released == nil {
		d.released = map[string]*released{}
	}
	d.released[key] = r
	d.mu.Unlock()
	s.flightPlan(f).Released(f, r.alt, int(r.altMin), int(r.hold))
	return r
}

// given is the release that the desk gave a flight, and nil for a flight
// with none.
func (s *Sim) given(f world.Flight) *released {
	s.desk.mu.Lock()
	defer s.desk.mu.Unlock()
	return s.desk.released[dayplan.Key(f)]
}

// burn is the fuel that a flight burns, in kilograms: the taxi out and
// in, the trip, a hold in the air and the flight to the alternate.
func (r *released) burn(fate dayplan.Flight, taxiIn int) float64 {
	kg := float64(r.taxi) + float64(r.trip) + float64(taxiIn)*float64(r.taxiBurn)
	hold := fate.AirHold
	if fate.Divert != "" && fate.DivertWhy != "" {
		// The minutes to the alternate are of the flight to it.
		hold = max(0, hold-int(r.altMin))
		kg += float64(r.altFuel)
	}
	return kg + float64(hold)*float64(r.holdBurn)/60
}

// uplift is the fuel that a flight takes at its gate, in kilograms: what
// it burns, less the fuel that the leg before carried for it, and the
// fuel that it carries for the next leg.
func (r *released) uplift(fate dayplan.Flight, taxiIn int) float64 {
	return math.Max(0, r.burn(fate, taxiIn)-float64(r.tankerIn)) + float64(r.tanker)
}

// fuelCost is the fuel line of a flight that has left, in cents: the fuel
// that it takes at its gate at the price of that airport. was is the
// cost by the flight's distance, which stands for a flight that the desk
// cannot plan.
func (s *Sim) fuelCost(f world.Flight, fate dayplan.Flight, was int64) int64 {
	price, ok := s.fuelPriceAt(f.Carrier, f.From)
	r := s.releaseOf(f, true)
	if !ok || r == nil {
		return was
	}
	_, in := s.flightPlan(f).TaxiTimes(f.To)
	return cents(fuel.Gallons(r.uplift(fate, in)) * price)
}

// release is the release of a flight as the pages and the tools read it.
func (s *Sim) releaseView(f world.Flight, fate dayplan.Flight, r *released) airline.Release {
	w := s.figuresOf(f).Weights
	v := airline.Release{Flight: f.Carrier + f.Number, Board: f.From, To: f.To, Type: f.Equipment, Rules: r.rules, RouteMin: int(r.routeMin),
		Alternate: r.alt, AlternateKM: int(r.altKM), AlternateRequired: r.required, AlternateWhy: r.why,
		TaxiKg: int(r.taxi), TripKg: int(r.trip), ContingencyKg: int(r.contingency), AlternateKg: int(r.alternate), ReserveKg: int(r.reserve),
		ExtraKg: int(r.extra), ExtraMin: int(r.extraMin), TankerKg: int(r.tanker), BlockKg: int(r.block), CarryKg: int(r.carry),
		HoldMin: int(r.hold), EnduranceMin: int(r.endurance),
		ZeroFuelKg: int(r.zeroFuel), TakeOffKg: int(r.zeroFuel + r.takeOff), LandingKg: int(r.zeroFuel + r.takeOff - r.trip),
		MaxZeroFuelKg: w.MaxZeroFuel, MaxTakeOffKg: w.MaxTakeOff, MaxLandingKg: w.MaxLanding, TanksKg: w.MaxFuel,
		Passengers: int(r.passengers), CargoKg: int(r.cargo), CargoLeftKg: int(r.cargoLeft), BagsLeftKg: int(r.bagsLeft),
		TankerInKg: int(r.tankerIn), TankerSaving: r.saving, AirHoldMin: fate.AirHold}
	if r.at >= 0 {
		v.Released = hhmm(int(r.at))
	}
	for _, o := range r.over {
		v.Over = append(v.Over, fmt.Sprintf("%s by %d kg", o.Limit, o.Kg))
	}
	v.Landed = fate.Divert
	if price, ok := s.fuelPriceAt(f.Carrier, f.From); ok {
		_, in := s.flightPlan(f).TaxiTimes(f.To)
		v.FuelCost = cents(fuel.Gallons(r.uplift(fate, in)) * price)
	}
	v.Text = v.Line()
	return v
}

// notable says a release has something to say on the operations centre's
// list.
func notable(r *released, fate dayplan.Flight) bool {
	return r.required || r.cargoLeft > 0 || r.bagsLeft > 0 || len(r.over) > 0 || r.tanker > 0 || fate.AirHold > 0
}

// count adds a release to the day's numbers.
func (s *Sim) countRelease(d *airline.DispatchDay, f world.Flight, fate dayplan.Flight, r *released) {
	_, in := s.flightPlan(f).TaxiTimes(f.To)
	d.Flights++
	if r.required {
		d.Required++
	}
	if r.carried {
		d.Carried++
	}
	d.BlockKg += int64(r.block)
	d.BurnKg += int64(math.Round(r.burn(fate, in)))
	if price, ok := s.fuelPriceAt(f.Carrier, f.From); ok {
		d.FuelCost += cents(fuel.Gallons(r.uplift(fate, in)) * price)
	}
	d.ExtraKg += int64(r.extra)
	d.CarryKg += int64(r.carry)
	if r.tanker > 0 {
		d.Tankered++
		d.TankerKg += int64(r.tanker)
		d.TankerSaving += r.saving
	}
	if r.cargoLeft > 0 || r.bagsLeft > 0 {
		d.LeftBehind++
		d.CargoLeftKg += int64(r.cargoLeft)
		d.BagsLeftKg += int64(r.bagsLeft)
	}
	if len(r.over) > 0 {
		d.Over++
	}
	switch {
	case fate.DivertWhy != "":
		d.Diverted++
	case fate.AirHold > 0:
		d.Held++
	}
}

// dayUnder is the releases of all the flights of a carrier that fly, as
// the desk would give them now under a policy. It keeps none of them.
func (s *Sim) dayUnder(code string, pol dispatchPolicy) airline.DispatchDay {
	day := airline.DispatchDay{Policy: pol.view()}
	// The fuel that a flight carries for the next leg, by that leg.
	carried := map[string]int32{}
	flights := append([]world.Flight(nil), s.flying(code)...)
	sort.SliceStable(flights, func(i, j int) bool { return flights[i].DepMin < flights[j].DepMin })
	for _, f := range flights {
		fate := s.fateOf(f)
		if fate.Cancelled {
			// A flight that does not fly, or that the schedule does not have
			// on the day (Off), has no release.
			continue
		}
		r, err := s.planRelease(f, fate, pol, carried[dayplan.Key(f)])
		if err != nil {
			continue
		}
		if r.tanker > 0 {
			if next, ok := s.nextLeg(f); ok {
				carried[dayplan.Key(next)] = r.tanker
			}
		}
		s.countRelease(&day, f, fate, r)
	}
	return day
}

// Dispatch implements airline.Dispatcher.
func (w seatWorld) Dispatch(carrier string, q airline.DispatchQuery) (airline.DispatchView, error) {
	code := strings.ToUpper(carrier)
	if _, ok := w.s.timetables()[code]; !ok {
		return airline.DispatchView{}, fmt.Errorf("no carrier %s", code)
	}
	pol := w.s.dispatchPolicy(code)
	v := airline.DispatchView{Carrier: code, Policy: pol.view(), PolicyText: pol.text(), Releases: []airline.Release{}}
	v.Day.Policy = pol.view()
	pos, _ := w.Clock()
	// The list has 3 groups, and the releases of each group are in the
	// order of the flights' times.
	var listed [3][]airline.Release
	flights := append([]world.Flight(nil), w.s.flying(code)...)
	sort.SliceStable(flights, func(i, j int) bool { return flights[i].DepMin < flights[j].DepMin })
	for _, f := range flights {
		fate := w.s.fateOf(f)
		if fate.Cancelled {
			// Cancelled, or not of this day of the week (Off).
			continue
		}
		left := fate.Left || pos >= float64(f.DepMin+fate.DepDelay)
		r := w.s.releaseOf(f, left)
		if r == nil {
			continue
		}
		if r.at >= 0 {
			w.s.countRelease(&v.Day, f, fate, r)
		}
		named := q.Flight != "" && strings.EqualFold(q.Flight, f.Carrier+f.Number) && (q.Board == "" || q.Board == f.From)
		if named && v.Flight == nil {
			rv := w.s.releaseView(f, fate, r)
			v.Flight = &rv
		}
		if notable(r, fate) && (r.at >= 0 || r.required || len(r.over) > 0 || r.cargoLeft > 0) {
			// The flights that hold in the air are first on the list, then
			// the flights that leave payload or are over a limit, then the
			// others: each of a carrier's flights can have an alternate
			// that the rules require.
			rank := 2
			switch {
			case fate.AirHold > 0:
				rank = 0
			case r.cargoLeft+r.bagsLeft > 0 || len(r.over) > 0:
				rank = 1
			}
			if len(listed[rank]) < releasesListed {
				listed[rank] = append(listed[rank], w.s.releaseView(f, fate, r))
			}
		}
	}
	for _, part := range listed {
		v.Releases = append(v.Releases, part[:min(len(part), releasesListed-len(v.Releases))]...)
	}
	if q.Flight != "" && v.Flight == nil {
		return v, fmt.Errorf("no flight %s that flies today", q.Flight)
	}
	if q.Extra != nil || q.Tanker != nil {
		try := pol
		if q.Extra != nil {
			if *q.Extra < 0 || *q.Extra > maxExtraFuel {
				return v, fmt.Errorf("extra is 0 to %d minutes", maxExtraFuel)
			}
			try.extra = *q.Extra
		}
		if q.Tanker != nil {
			try.noTanker = !*q.Tanker
		}
		t := &airline.DispatchTrial{InForce: w.s.dayUnder(code, pol), Trial: w.s.dayUnder(code, try)}
		t.Saving = t.InForce.FuelCost - t.Trial.FuelCost
		word := "saves"
		if t.Saving < 0 {
			word = "costs"
		}
		t.Text = fmt.Sprintf("For the %d flights of the day that fly, with %d extra minutes and fuel for the next leg %s: fuel at the gates %d kg and a fuel cost of $%.2f, against %d kg and $%.2f under the policy in force. The policy %s $%.2f a day. %d flights would carry %d kg for their next legs, and %d would leave payload behind.",
			t.Trial.Flights, try.extra, onOff(!try.noTanker), t.Trial.BlockKg, float64(t.Trial.FuelCost)/100, t.InForce.BlockKg, float64(t.InForce.FuelCost)/100,
			word, math.Abs(float64(t.Saving))/100, t.Trial.Tankered, t.Trial.TankerKg, t.Trial.LeftBehind)
		v.Trial = t
	}
	return v, nil
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// actDispatch is the 2 levers of the dispatch desk.
func (s *Sim) actDispatch(code string, a airline.Action) (string, error) {
	d := &s.desk
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.policy == nil {
		d.policy = map[string]dispatchPolicy{}
	}
	pol := d.policy[code]
	switch a.Kind {
	case "extrafuel":
		if a.Minutes < 0 || a.Minutes > maxExtraFuel {
			return "", fmt.Errorf("minutes is 0 to %d", maxExtraFuel)
		}
		pol.extra = a.Minutes
	case "tanker":
		switch strings.ToLower(strings.TrimSpace(a.Policy)) {
		case "on":
			pol.noTanker = false
		case "off":
			pol.noTanker = true
		default:
			return "", fmt.Errorf("policy is on or off")
		}
	}
	d.policy[code] = pol
	return "the dispatch policy is now: " + pol.text() + " The flights that the desk has released keep their fuel.", nil
}

// dispatchPolicyText is the value of a lever of the dispatch desk, for the
// audit.
func (s *Sim) dispatchPolicyText(code, kind string) string {
	pol := s.dispatchPolicy(code)
	if kind == "tanker" {
		return onOff(!pol.noTanker)
	}
	return fmt.Sprintf("%d minutes over the rules", pol.extra)
}

// fileFlightPlan releases a flight and files its flight plan: the
// station has the alternate, the endurance, the fuel and what the flight
// leaves behind, and the carrier's tape has a release that leaves payload
// or is over a limit.
func (s *Sim) fileFlightPlan(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time) error {
	if r := s.releaseOf(f, true); r != nil {
		rel := host.Release{Endurance: time.Duration(r.endurance) * time.Minute, CargoLeft: int(r.cargoLeft), BagsLeft: int(r.bagsLeft),
			Fuel: dcs.FuelPlan{TakeOff: int(r.takeOff), Trip: int(r.trip)}}
		if icao := s.icaoOf(r.alt); icao != "" {
			rel.Alternates = []string{icao}
		}
		t.SetRelease(f, day, rel)
		if s.Airline != nil && (r.cargoLeft > 0 || r.bagsLeft > 0 || len(r.over) > 0) {
			v := s.releaseView(f, s.fateOf(f), r)
			s.Airline.Emit(f.Carrier, "incident", flightName(f)+" is released: "+v.Text, map[string]any{"flight": f.Carrier + f.Number, "board": f.From})
		}
	}
	return t.FileFlightPlan(ctx, f, day)
}

// diversionReason is the reason that the diversion message of a flight
// gives, from why it lands at another airport.
func diversionReason(why string) string {
	switch why {
	case dayplan.ShutClosed:
		return "AIRPORT CLOSED"
	case dayplan.ShutWeather:
		return "WEATHER"
	}
	return "NIGHT RULE"
}

// alternateText is what the desk says of a flight that goes to its
// alternate, or holds, for a destination that takes no landing.
func alternateText(f world.Flight, fate dayplan.Flight) string {
	why := "is closed"
	if fate.DivertWhy == dayplan.ShutWeather {
		why = "has weather under the limits"
	}
	return fmt.Sprintf("lands at its alternate %s, %d minutes later than its time: %s %s when it comes", fate.Divert, fate.AirHold, fate.CurfewAt, why)
}

// dispatchSignal is the dispatch desk in the operations centre's view.
type dispatchSignal struct {
	Policy     airline.DispatchPolicy `json:"policy"`
	PolicyText string                 `json:"policy_text"`
	Day        airline.DispatchDay    `json:"day"`
}

// dispatchSignalOf is the dispatch desk of a carrier for the operations
// centre: the policy and the releases that the desk has given.
func (w seatWorld) dispatchSignalOf(code string) *dispatchSignal {
	pol := w.s.dispatchPolicy(code)
	sig := &dispatchSignal{Policy: pol.view(), PolicyText: pol.text()}
	sig.Day.Policy = pol.view()
	for _, f := range w.s.flying(code) {
		// A flight that was released and then cancelled is not counted.
		if fate := w.s.fateOf(f); !fate.Cancelled {
			if r := w.s.given(f); r != nil {
				w.s.countRelease(&sig.Day, f, fate, r)
			}
		}
	}
	return sig
}
