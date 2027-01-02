package sim

import (
	"math"
	"strings"

	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/refdata"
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
// The table is of the carriers of the United States. A carrier of another
// region has a share of it, from the reports of the carriers of its
// region where a page gave them (regionCost).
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
//	3  27 December 2026: the table by the region of the carrier
//	   (regionCost). Until then each carrier of the world had the table
//	   of the carriers of the United States.
//	4  27 December 2026: the events of a day for each kind of carrier,
//	   from a week with the cabins. Until then an ultra-low-cost carrier
//	   had none taken out, and the 2 other kinds had the figures of 1 day
//	   of before the cabins.
//	5  1 January 2027: a carrier whose own report was read has its own
//	   share of the table (carrierCost): the network airlines of
//	   Lufthansa Group and of Air France-KLM. Until then each had the
//	   mean of the 2 groups.
const overheadModels = 5

// regionCost is what a carrier of a region and a kind spends without fuel
// for an equivalent seat-mile, as a share of the table's figure for the
// kind. The table is of the carriers of the United States, so a carrier
// of North America has the whole of it. A region that is not here has
// the whole of it too.
//
// The shares of Europe and of Latin America are from the carriers'
// reports, read on 27 December 2026: for 2025, but for easyJet, whose
// year ends on 30 September 2025, and Ryanair, whose year ends on 31
// March 2026. Each cost is brought to US
// cents for a seat-mile (1.13 dollars for a euro and 1.3188 for a pound,
// the means of 2025 of the European Central Bank; 1.609344 kilometres
// for a mile), and to the table's haul as the table does it: times the
// square root of the carrier's haul over 1,152 miles. The haul is the
// sector length where the report has one, and the passenger's mean trip
// where it has not.
//
//   - Europe, network, 0.97. Lufthansa Group's passenger airlines: 23,766
//     million euros without fuel over 338,552 million seat-kilometres is
//     7.02 cents, 12.77 US cents for a seat-mile at 1,297 miles, and
//     13.55 at the table's haul: 0.955 of the table's 14.185. Air
//     France-KLM: 8.10 cents less 1.90 of fuel is 6.20, 11.27 US cents at
//     1,773 miles, and 13.98 at the table's haul: 0.986.
//   - Europe, hybrid, 0.76. easyJet: 4.46 pence without fuel, 9.47 US
//     cents at 803 miles, and 7.90 at the table's haul, over 10.383.
//   - Europe, ultra-low-cost, 0.61. Ryanair: 7,751.5 million euros
//     without fuel. It gives no seat-kilometres: 208.4 million passengers
//     over a load factor of 0.94, at 790 miles a sector, are 281,900
//     million. 2.75 cents, 5.00 US cents at 790 miles, and 4.14 at the
//     table's haul, over 6.782.
//   - Latin America, network, 0.47. Copa: 5.8 US cents at 1,242 miles is
//     6.02 at the table's haul, 0.42. LATAM: 4.9 US cents for a
//     seat-kilometre, 7.89 for a seat-mile at 1,025 miles, 7.44 at the
//     table's haul, 0.52.
//   - Latin America, hybrid, 0.57. Azul: 24.60 centavos at 5.59 reais
//     for a dollar is 4.40 US cents for a seat-kilometre, 7.08 for a
//     seat-mile at 800 miles, and 5.90 at the table's haul.
//
// Each other share is an estimate and the world's own: the share of the
// region's fares (tariff's regionFare), on the ground that the costs of
// a region follow its fares. No report of a carrier of Asia, the Middle
// East, Africa or Oceania had its cost without fuel on a page that was
// read, and Volaris gives no sector length.
var regionCost = map[string]map[equipment.Model]float64{
	refdata.Europe:       {equipment.Network: 0.97, equipment.LowCost: 0.76, equipment.UltraLowCost: 0.61},
	refdata.LatinAmerica: {equipment.Network: 0.47, equipment.LowCost: 0.57, equipment.UltraLowCost: 0.70},
	refdata.Asia:         {equipment.Network: 0.55, equipment.LowCost: 0.55, equipment.UltraLowCost: 0.55},
	refdata.MiddleEast:   {equipment.Network: 0.75, equipment.LowCost: 0.75, equipment.UltraLowCost: 0.75},
	refdata.Africa:       {equipment.Network: 0.90, equipment.LowCost: 0.90, equipment.UltraLowCost: 0.90},
	refdata.Oceania:      {equipment.Network: 0.80, equipment.LowCost: 0.80, equipment.UltraLowCost: 0.80},
}

// regionCostRead names the reports that a share is from. A share that is
// not here is an estimate.
var regionCostRead = map[string]map[equipment.Model]string{
	refdata.Europe: {
		equipment.Network:      "the reports of Lufthansa Group and Air France-KLM for 2025",
		equipment.LowCost:      "easyJet's report for the year to September 2025",
		equipment.UltraLowCost: "Ryanair's report for the year to March 2026",
	},
	refdata.LatinAmerica: {
		equipment.Network: "the reports of Copa and LATAM for 2025",
		equipment.LowCost: "Azul's report for 2025",
	},
}

// regionShare is the share of the table that a carrier of a region and a
// kind has, and where the share is from.
func regionShare(region string, model equipment.Model) (share float64, source string) {
	if region == "" || region == refdata.NorthAmerica {
		return 1, "the table is of the carriers of the United States"
	}
	share, ok := regionCost[region][model]
	if !ok {
		return 1, "no share for this region: the table of the United States"
	}
	if read := regionCostRead[region][model]; read != "" {
		return share, read
	}
	return share, "an estimate: the share of the region's fares"
}

// carrierCost is the share of the table of a carrier whose own report was
// read: the figure of its group, for each network airline of the group.
// It goes before the share of the region (regionCost), which for Europe
// is the mean of these 2 groups. The working from the reports' figures is
// in the test of the table. A group's low-cost airline is not here: the
// group's figure is of its network, and that airline has the share of
// its kind.
//
// Read on a page: Lufthansa Group's annual report for 2025, "Passenger
// Airlines business segment" (report.lufthansagroup.com). Air
// France-KLM's figure is from its results for 2025, read on 27 December
// 2026. The reports of IAG, Emirates, Qantas and Air Canada were not
// read on a page: their carriers have the share of their region.
var carrierCost = map[string]struct {
	share  float64
	source string
}{
	"LH": {0.955, lufthansaRead}, "LX": {0.955, lufthansaRead}, "OS": {0.955, lufthansaRead}, "SN": {0.955, lufthansaRead},
	"AF": {0.986, airFranceRead}, "KL": {0.986, airFranceRead},
}

const (
	lufthansaRead = "Lufthansa Group's own report for 2025"
	airFranceRead = "Air France-KLM's own report for 2025"
)

// shareOf is the share of the table that a carrier has, and where the
// share is from: its own report where one was read, and if not the share
// of its region and its kind, which is from the reports of the region's
// carriers or is an estimate (regionShare).
func shareOf(code, region string, model equipment.Model) (share float64, source string) {
	if own, ok := carrierCost[strings.ToUpper(code)]; ok && model == equipment.Network {
		return own.share, own.source
	}
	return regionShare(region, model)
}

// basisOfCarrier is what a carrier's rate was worked out from, when it
// has one.
func (e *economy) basisOfCarrier(code string) (overheadBasis, bool) {
	if e == nil {
		return overheadBasis{}, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	b, ok := e.overheadBasis[code]
	return b, ok
}

// eventsPerESM is what the events of a day cost a carrier for an
// equivalent seat-mile, in cents, by its kind. The plan of a day has no
// price for them: a defect, a de-icing, a delay and what the law owes a
// passenger come with the day. Form 41 has them in its total, and the
// world charges them as lines of their own, so they come out of the
// rate.
//
// The figures are the world's own. They are of the week of 26 January to
// 1 February 2026 in the measure (TestWhatAWeekOfMoneyIsOnAWorld with
// WHOLESKY_MONEY=week, 27 December 2026, with the cabins): United for
// the network carriers, Southwest for the hybrid carriers, and Spirit
// and Frontier for the ultra-low-cost carriers. That week is in the
// months of the fares and has each day of the week. It is a week of
// winter, so it has more de-icing than a week of the year.
//
// The working, for each kind: each cost line of a carrier's day that is
// no line of the plan (the delays, the de-icing, what the law owes, the
// agents of a late flight and the denied boardings), and the work on
// defects, in cents. Each day's sum is brought to the table's haul:
// times the square root of the carrier's haul over 1,152 miles. The 7
// days of the carriers of the kind are added, and divided by the
// seat-miles of their own flights as scheduled. United has 0.358 cents,
// of it 0.19 of delays, 0.07 of work on defects and 0.05 of what the law
// owes. Southwest has 0.421, of it 0.32 of delays. Spirit and Frontier
// have 0.523, of it 0.35 of delays and 0.10 of what the law owes.
//
// Until this version the figures were 0.42 and 0.33 from 1 day of before
// the cabins, and an ultra-low-cost carrier had none: it paid for its
// events 2 times.
var eventsPerESM = map[equipment.Model]float64{
	equipment.Network:      0.36,
	equipment.LowCost:      0.42,
	equipment.UltraLowCost: 0.52,
}

// tableAt is the table's figure for a carrier of a kind in costYear, in
// cents for an equivalent seat-mile. It is of the carriers of the United
// States.
func tableAt(model equipment.Model) float64 { return nonFuelPerESM[model] * sinceTable[model] }

// tableIn is the table's figure for a carrier of a kind and a region.
func tableIn(model equipment.Model, region string) float64 {
	share, _ := regionShare(region, model)
	return tableAt(model) * share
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
// a seat-mile: the table's figure for a carrier of the kind and the
// region at its haul, less what the events of a day cost at that haul,
// less what the world's models cost for the plan. It is never less than
// nothing.
func overheadRate(model equipment.Model, region string, haulMiles, modelled float64) float64 {
	return rateAt(tableIn(model, region), model, haulMiles, modelled)
}

// rateAt is overheadRate from the table's figure for the carrier, in
// cents for an equivalent seat-mile.
func rateAt(table float64, model equipment.Model, haulMiles, modelled float64) float64 {
	if haulMiles <= 0 {
		return 0
	}
	return math.Max(0, (table-eventsPerESM[model])*math.Sqrt(baseHaul/haulMiles)-modelled)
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
	// carrier of the kind in the United States, in cents, brought to
	// Year. Region is the region of the carrier's hub, Share the share of
	// the table that a carrier of the region and the kind has, and Source
	// where the share is from. Haul is the carrier's haul in miles, and
	// AtHaul the table's figure for the region there.
	Table  float64 `json:"table_cents"`
	Year   int     `json:"table_year"`
	Region string  `json:"region"`
	Share  float64 `json:"region_share"`
	Source string  `json:"region_source"`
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

// basisOf works the rate of a carrier of a kind and a region out from its
// plan, with the share of the region.
func basisOf(model equipment.Model, region string, p costPlan, day int64) overheadBasis {
	return basisFor("", model, region, p, day)
}

// basisFor works a carrier's rate out from its plan, with the carrier's
// own share where its report was read (shareOf).
func basisFor(code string, model equipment.Model, region string, p costPlan, day int64) overheadBasis {
	haul := p.seatMiles / p.seats
	adjust := math.Sqrt(baseHaul / haul)
	share, source := shareOf(code, region, model)
	table := tableAt(model) * share
	b := overheadBasis{Models: overheadModels, Day: day, Kind: kindWords(model), Table: tableAt(model), Year: costYear,
		Region: region, Share: share, Source: source, Haul: haul,
		AtHaul: table * adjust, Events: eventsPerESM[model] * adjust, Modelled: float64(p.nonFuel) / p.seatMiles}
	if p.seats/p.flights < regionalSeats {
		b.Regional = true
		return b
	}
	b.Rate = rateAt(table, model, haul, b.Modelled)
	return b
}

// regionOf is the region of a carrier: that of its hub.
func (s *Sim) regionOf(code string) string {
	if s.econ == nil {
		return ""
	}
	return s.econ.region[s.carriers[code].Hub]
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
		b := basisFor(code, equipment.ModelOf(code), s.regionOf(code), p, e.utcDay())
		e.mu.Lock()
		if e.overhead == nil {
			e.overhead = map[string]float64{}
		}
		if e.overheadBasis == nil {
			e.overheadBasis = map[string]overheadBasis{}
		}
		e.overhead[code], e.overheadBasis[code] = b.Rate, b
		e.mu.Unlock()
		s.log.Info("staff and overheads that the world does not model", "carrier", code, "kind", b.Kind, "region", b.Region, "region_share", b.Share, "models", b.Models,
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
