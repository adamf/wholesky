package sim

import (
	"fmt"
	"math"
	"sort"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/equipment"
)

// The bridge from a carrier's money to an airline's.
//
// A carrier's scorecard has its revenue and its cost by line. The bridge
// gives each line for a seat-mile, beside the figure that the airlines
// of the carrier's kind published for the line, with the year. A seat
// reads it in the finance tool, and sees where its airline is not like
// an airline of the record. It has no lever of its own: each line is
// moved by the levers of its department.
//
// The published figures are of 2025, from the carriers' reports of the
// fourth quarter of 2025 on sec.gov and on Southwest's investor pages:
// each line of the report over the carrier's available seat-miles. The
// 3 network carriers are summed. Their seat-miles have the flights of
// their regional carriers, so a seat-mile of the bridge has them too.
// The reports are of a year and of all the carrier's flights, with its
// long international ones. A day of the world is 1 day.

// publishedSet is what the airlines of a kind published for a seat-mile,
// in cents.
type publishedSet struct {
	// Peers are the airlines, and Year the year of their reports.
	Peers  string
	Year   int
	Source string
	// Passenger is passenger revenue: the fares, the award travel and the
	// fees of a trip. Other is the revenue that is no passenger's and no
	// cargo, without the sales of Delta's refinery.
	Passenger, Other, Cargo, Revenue float64
	// Each line of cost as the reports name it. Aircraft is depreciation,
	// amortization and aircraft rent. Cost is each operating expense,
	// without the sales of Delta's refinery.
	Fuel, Maintenance, Aircraft, Airports, Selling, Regional, Cost float64
	// Margin is operating income over operating revenue, and Load the
	// passenger load factor.
	Margin, Load float64
}

// publishedFor is the published figures by the kind of a carrier. No
// report of an ultra-low-cost carrier was read, and a regional carrier
// has none.
var publishedFor = map[equipment.Model]publishedSet{
	// United, Delta and American in 2025: 927,740 million seat-miles,
	// $171,990 million of revenue without Delta's refinery ($154,849
	// million of it passenger revenue, $3,518 million cargo), and
	// $159,987 million of operating expenses without the refinery. Fuel
	// $31,933 million, maintenance materials and outside repairs $9,570
	// million, depreciation, amortization and aircraft rent $9,286
	// million, landing fees and other rent $10,889 million, selling and
	// distribution $6,591 million, regional carriers $10,694 million.
	// Operating income $12,002 million of $177,067 million. 771,491
	// million passenger miles.
	equipment.Network: {Peers: "United, Delta and American", Year: 2025, Source: "the carriers' reports of the fourth quarter of 2025 (sec.gov)",
		Passenger: 16.69, Other: 1.47, Cargo: 0.38, Revenue: 18.54,
		Fuel: 3.44, Maintenance: 1.03, Aircraft: 1.00, Airports: 1.17, Selling: 0.71, Regional: 1.15, Cost: 17.24,
		Margin: 0.068, Load: 0.832},
	// Southwest in 2025: 180,046 million seat-miles, $28,063 million of
	// revenue ($25,535 million passenger, $171 million freight) and
	// $27,635 million of operating expenses. Fuel $5,240 million,
	// maintenance $1,227 million, depreciation $1,560 million, landing
	// fees and rentals $2,178 million. Its report has no line for
	// selling. Operating income $428 million.
	equipment.LowCost: {Peers: "Southwest", Year: 2025, Source: "the carrier's report of the fourth quarter of 2025 (investors.southwest.com)",
		Passenger: 14.18, Other: 1.31, Cargo: 0.09, Revenue: 15.59,
		Fuel: 2.91, Maintenance: 0.68, Aircraft: 0.87, Airports: 1.21, Cost: 15.35,
		Margin: 0.015, Load: 0.774},
}

// bridgeLine is 1 line of the bridge: the carrier's figure for a
// seat-mile, and the published figure where a report has the line.
type bridgeLine struct {
	Line string `json:"line"`
	// Cents is the carrier's figure, in cents for a seat-mile.
	Cents float64 `json:"cents_a_seat_mile"`
	// Published is the figure of the reports, and Year its year. A line
	// that no report has gives neither.
	Published float64 `json:"published_cents_a_seat_mile,omitempty"`
	Year      int     `json:"published_year,omitempty"`
	// Off is the carrier's figure over the published one, less 1. Far
	// says that the line is more than a fifth off.
	Off *float64 `json:"off,omitempty"`
	Far bool     `json:"more_than_a_fifth_off,omitempty"`
	// Parts are the lines of the scorecard that the line sums, each in
	// cents for a seat-mile.
	Parts map[string]float64 `json:"parts,omitempty"`
	Note  string             `json:"note,omitempty"`
}

// bridge is a carrier's revenue and cost for a seat-mile, by line,
// beside the published figures of the airlines of its kind.
type bridge struct {
	// Of says which day the bridge is of.
	Of   string `json:"of"`
	Kind string `json:"kind"`
	// Peers are the airlines of the published figures, and Source the
	// pages.
	Peers  string `json:"published_for,omitempty"`
	Source string `json:"published_source,omitempty"`
	// SeatMiles are the seat-miles of the flights that have left, with
	// those that other carriers fly for this one. OwnSeatMiles leaves
	// those out. Haul is the carrier's haul in miles: its own seat-miles
	// over its own seats.
	SeatMiles    float64 `json:"seat_miles"`
	OwnSeatMiles float64 `json:"own_seat_miles"`
	Haul         float64 `json:"haul_miles"`
	// Load is the passengers over the seats of the flights that have
	// left.
	Load          float64      `json:"load_factor"`
	PublishedLoad float64      `json:"published_load_factor,omitempty"`
	Revenue       []bridgeLine `json:"revenue"`
	Cost          []bridgeLine `json:"cost"`
	// Margin is the day's profit over its revenue, with the refunds and
	// the miles earned taken from the revenue as an airline's accounts
	// take them.
	Margin          float64 `json:"operating_margin"`
	PublishedMargin float64 `json:"published_operating_margin,omitempty"`
	// Overheads is what the rate for staff and overheads was worked out
	// from.
	Overheads *overheadBasis `json:"staff_and_overheads,omitempty"`
	LeftOut   []string       `json:"left_out"`
	Note      string         `json:"note"`
}

// The lines of the scorecard that each line of the bridge sums.
var (
	bridgeFuel     = []string{"fuel", "fuel hedges"}
	bridgeCrews    = []string{"crew", "crew premiums", "reserves", "labour"}
	bridgeAircraft = []string{"aircraft rent", "aircraft ownership"}
	bridgeAirports = []string{"airports", "navigation"}
	bridgeSelling  = []string{"distribution", "card fees"}
	// bridgeContra are cost lines of the scorecard that an airline's
	// accounts take from revenue: a fare that is paid back was never
	// revenue, and the miles that a member earns are revenue deferred.
	bridgeContra = []string{"refunds", costMiles}
)

// bridgeLeftOut is what an operating margin leaves out, and what the
// world has no revenue and no cost for.
var bridgeLeftOut = []string{
	"Interest and income tax: an operating margin is before both. United paid $1,373 million of interest in 2025, which is 2.3 % of its revenue.",
	"Cargo: the world carries none. It is 2 % of the revenue of the 3 network carriers.",
	"A year: the day is 1 day. A peak day has a higher margin than a year, and a week has quiet days.",
	"The lines of a report that the world has as 1 rate: the staff who are no crews, catering, insurance, computers and offices are in staff and overheads.",
}

// kindWords is the kind of a carrier in the words of the Airline Data
// Project's table.
func kindWords(model equipment.Model) string {
	switch model {
	case equipment.LowCost:
		return "hybrid"
	case equipment.UltraLowCost:
		return "ultra-low-cost"
	}
	return string(model)
}

// bridgeAt is a carrier's bridge from a scorecard of a position of the
// clock.
func (w seatWorld) bridgeAt(code string, sc airline.Scorecard, pos float64, of string) bridge {
	s := w.s
	model := equipment.ModelOf(code)
	b := bridge{Of: of, Kind: kindWords(model), LeftOut: bridgeLeftOut}
	// The seat-miles and the fares of the flights that have left. The
	// fares of a cancelled flight are counted, as the scorecard counts
	// them.
	var fares int64
	var ownSeats float64
	for _, f := range s.flying(code) {
		switch w.flightStatus(f, s.fate.Of(f), pos) {
		case "cancelled":
			fares += s.legRevenue(f)
		case "departed", "landed":
			fares += s.legRevenue(f)
			_, seats := w.booked(f)
			miles := float64(seats) * float64(f.KM) * milesPerKM
			b.SeatMiles += miles
			if f.Operator == "" {
				b.OwnSeatMiles += miles
				ownSeats += float64(seats)
			}
		}
	}
	if sc.Seats > 0 {
		b.Load = math.Round(1000*float64(sc.Passengers)/float64(sc.Seats)) / 1000
	}
	if ownSeats > 0 {
		b.Haul = math.Round(b.OwnSeatMiles / ownSeats)
	}
	s.econ.mu.Lock()
	if basis, ok := s.econ.overheadBasis[code]; ok {
		b.Overheads = &basis
	}
	s.econ.mu.Unlock()
	if b.SeatMiles <= 0 {
		b.Note = "No flight has left: the bridge has no seat-mile to divide by."
		return b
	}
	pub, has := publishedFor[model]
	if has {
		b.Peers, b.Source, b.PublishedLoad, b.PublishedMargin = fmt.Sprintf("%s, %d", pub.Peers, pub.Year), pub.Source, pub.Load, pub.Margin
	}
	per := func(cents int64) float64 { return math.Round(1000*float64(cents)/b.SeatMiles) / 1000 }
	line := func(name string, cents int64, published float64, note string, parts map[string]int64) bridgeLine {
		l := bridgeLine{Line: name, Cents: per(cents), Note: note}
		for k, v := range parts {
			if v != 0 {
				if l.Parts == nil {
					l.Parts = map[string]float64{}
				}
				l.Parts[k] = per(v)
			}
		}
		if has && published > 0 {
			off := math.Round(1000*(float64(cents)/b.SeatMiles/published-1)) / 1000
			l.Published, l.Year, l.Off, l.Far = published, pub.Year, &off, math.Abs(off) > 0.2
		}
		return l
	}
	// take sums lines of the scorecard and marks them as used.
	used := map[string]bool{}
	take := func(names ...string) (int64, map[string]int64) {
		var sum int64
		parts := map[string]int64{}
		for _, n := range names {
			used[n] = true
			sum += sc.Costs[n]
			parts[n] = sc.Costs[n]
		}
		return sum, parts
	}

	// The revenue. The share of the day's fares that is revenue now is the
	// share of each other revenue that the scorecard counts.
	earned := 1.0
	if fares+sc.Unflown > 0 {
		earned = float64(fares) / float64(fares+sc.Unflown)
	}
	part := func(cents int64) int64 { return int64(math.Round(float64(cents) * earned)) }
	var partners int64
	if sc.Sales.Loyalty != nil {
		partners = part(sc.Sales.Loyalty.PartnerRevenue)
	}
	others := part(sc.Sales.Kept) + part(sc.Sales.Pooled)
	extras := sc.Revenue - fares - partners - others
	contra, contraParts := take(bridgeContra...)
	passenger := fares + extras - contra
	revenueParts := map[string]int64{"fares": fares, "extras": extras}
	for k, v := range contraParts {
		revenueParts[k] = -v
	}
	revenue := sc.Revenue - contra
	b.Revenue = []bridgeLine{
		line("fares and extras", passenger, pub.Passenger, "The reports have the fees of a trip and the award travel in passenger revenue. The refunds and the miles earned are cost lines of the scorecard, and an airline's accounts take them from revenue.", revenueParts),
		line("partners and other", partners+others, pub.Other, "The miles that the partners of the programme buy, the coupons that partners flew, and the pools of the joint ventures.",
			map[string]int64{"partners' miles": partners, "partners' coupons and joint ventures": others}),
		line("cargo", 0, pub.Cargo, "The world carries no cargo.", nil),
		line("revenue", revenue, pub.Revenue, "", nil),
	}

	// The cost.
	fuel, fuelParts := take(bridgeFuel...)
	crews, crewParts := take(bridgeCrews...)
	maintenance, _ := take("maintenance")
	aircraft, aircraftParts := take(bridgeAircraft...)
	airports, airportParts := take(bridgeAirports...)
	handling, _ := take("ground handling")
	selling, sellingParts := take(bridgeSelling...)
	overheads, _ := take("staff and overheads")
	regional, _ := take(regionalLine)
	// Each other line is an event of the day: a delay, a de-icing, what
	// the law owes a passenger.
	var events int64
	eventParts := map[string]int64{}
	var names []string
	for name := range sc.Costs {
		if !used[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		events += sc.Costs[name]
		eventParts[name] = sc.Costs[name]
	}
	cost := sc.Cost - contra
	rest := crews + handling + events + overheads
	var restPublished float64
	if has {
		restPublished = math.Round(100*(pub.Cost-pub.Fuel-pub.Maintenance-pub.Aircraft-pub.Airports-pub.Selling-pub.Regional)) / 100
	}
	b.Cost = []bridgeLine{
		line("fuel", fuel, pub.Fuel, "The world's fuel has the price of the world's own day. The reports are of 2025, when the 4 carriers paid 2.30 to 2.44 dollars a gallon.", fuelParts),
		line("maintenance", maintenance, pub.Maintenance, "The world's rate has the wages of the mechanics, and the work on defects. The reports' line is materials and outside repairs: the wages of an airline's own mechanics are in its salaries.", nil),
		line("aircraft", aircraft, pub.Aircraft, "The reports' line is depreciation, amortization and aircraft rent. It has the depreciation of buildings and equipment. The world's line has the interest on the aircraft that the carrier owns, which an airline's operating expenses leave out.", aircraftParts),
		line("airports and airspace", airports, pub.Airports, "The reports' line is landing fees and other rent.", airportParts),
		line("selling", selling, pub.Selling, "", sellingParts),
		line("crews", crews, 0, "No report has the crews as 1 line: they are in salaries.", crewParts),
		line("ground handling", handling, 0, "In the reports it is in salaries and in contracted services.", nil),
		line("events of the day", events, 0, "Delays, de-icing, what the law owes a passenger, and each other cost that comes with the day.", eventParts),
		line("staff and overheads", overheads, 0, "The rate for what the world does not model. See staff_and_overheads.", nil),
		line("crews, handling, events, staff and overheads", rest, restPublished, "The 4 lines above, beside the salaries and each other line of the reports.", nil),
		line("regional carriers", regional, pub.Regional, "", nil),
		line("cost", cost, pub.Cost, "", nil),
	}
	if b.Overheads != nil && b.OwnSeatMiles > 0 && !b.Overheads.Regional {
		// The carrier's own cost without fuel, for a seat-mile of its own
		// flights, beside the table that the rate is worked out from.
		own := cost - fuel - regional
		l := bridgeLine{Line: "cost without fuel and without the regional carriers, for a seat-mile of the carrier's own flights",
			Cents: math.Round(1000*float64(own)/b.OwnSeatMiles) / 1000, Published: math.Round(1000*b.Overheads.AtHaul) / 1000, Year: b.Overheads.Year,
			Note: fmt.Sprintf("The published figure is Form 41 for 2019 from the MIT Airline Data Project, for a %s carrier at this carrier's haul, brought to %d by the carriers' reports.", b.Kind, b.Overheads.Year)}
		if l.Published > 0 {
			off := math.Round(1000*(l.Cents/l.Published-1)) / 1000
			l.Off, l.Far = &off, math.Abs(off) > 0.2
		}
		b.Cost = append(b.Cost, l)
	}
	if revenue > 0 {
		b.Margin = math.Round(1000*float64(revenue-cost)/float64(revenue)) / 1000
	}
	b.Note = "Cents for a seat-mile of the flights that have left. A line that is more than a fifth off the published figure is marked. The published figures are of a year and of all the flights of the airlines, at their own haul: a short haul costs more and earns more for a seat-mile. The lines that are charged by the hour (aircraft, staff and overheads) are high early in a day: read the bridge of a closed day. The bridge has no lever. Each line is moved by the levers of its department."
	if !has {
		b.Note = "No report of an airline of this kind was read, so the lines have no published figure. " + b.Note
	}
	return b
}
