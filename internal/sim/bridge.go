package sim

import (
	"fmt"
	"math"
	"sort"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/refdata"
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

// publishedSet is what the airlines of a region and a kind published for
// a seat-mile, in US cents.
type publishedSet struct {
	// Peers are the airlines, and Year the year of their reports.
	Peers  string
	Year   int
	Source string
	// Note says what a reader must know of the set: its haul, and what
	// was worked out.
	Note string
	// Passenger is passenger revenue: the fares, the award travel and the
	// fees of a trip. Other is the revenue that is no passenger's and no
	// cargo, without the sales of Delta's refinery.
	Passenger, Other, Cargo, Revenue float64
	// Each line of cost as the reports name it. Aircraft is depreciation,
	// amortization and aircraft rent. Airports is landing fees and other
	// rent, where the reports have the handling in other lines. Fees is
	// the fees and charges of the airports and the airspace with the
	// handling, where the reports have them as 1 line. A set has 1 of the
	// 2. Crews is the pay of the crews where a report has it apart. Cost
	// is each operating expense, without the sales of Delta's refinery.
	Fuel, Maintenance, Aircraft, Airports, Fees, Selling, Crews, Regional, Cost float64
	// Margin is operating income over operating revenue, and Load the
	// passenger load factor.
	Margin, Load float64
}

// publishedFor is the published figures by the region and the kind of a
// carrier. A region and a kind that are not here have no figure: no
// report was read. A regional carrier has none.
//
// The figures of Europe are in euros or pounds for a seat-kilometre in
// the reports. A euro cent for a seat-kilometre is 1.8186 US cents for a
// seat-mile, at 1.13 dollars for a euro. A penny is 2.1224 US cents, at
// 1.3188 dollars for a pound.
var publishedFor = map[string]map[equipment.Model]publishedSet{
	refdata.NorthAmerica: {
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
			Note:      "The 3 paid 2.30 to 2.44 dollars for a gallon of fuel. Their seat-miles have their long international flights and the flights of their regional carriers.",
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
			Note:      "Southwest paid 2.41 dollars for a gallon of fuel. Its flights are 780 miles.",
			Passenger: 14.18, Other: 1.31, Cargo: 0.09, Revenue: 15.59,
			Fuel: 2.91, Maintenance: 0.68, Aircraft: 0.87, Airports: 1.21, Cost: 15.35,
			Margin: 0.015, Load: 0.774},
	},
	refdata.Europe: {
		// Lufthansa Group's passenger airlines and Air France-KLM in 2025:
		// 338,552 and 336,521 million seat-kilometres, 675,073 in all.
		// Revenue 30,576 and 33,007 million euros: 9.419 cents. Passenger
		// revenue 28,623, and 24,828 with Transavia's 3,451: 8.429 cents.
		// Fuel 6,922 and 6,406: 1.974. Maintenance 2,273 and 3,494: 0.854.
		// Depreciation and amortization 1,872 and 3,054: 0.730. Fees and
		// charges 5,157, and landing fees, route charges and handling 2,331
		// and 2,178: 1.432. Expenses 30,688 and 31,003: 9.138. Operating
		// result 1,087 and 2,004 of 63,583. Passenger-kilometres 281,765 and
		// 293,485.
		equipment.Network: {Peers: "Lufthansa Group's passenger airlines and Air France-KLM", Year: 2025, Source: "the groups' reports for 2025 (report.lufthansagroup.com, and Air France-KLM's release of 19 February 2026)",
			Note:      "The 2 groups fly long routes too: a passenger's mean trip is 1,300 and 1,770 miles. A network of Europe alone has a shorter haul, and costs and earns more for a seat-mile. Lufthansa's flights of Europe earn 9.68 euro cents for a seat-kilometre, which is 17.6 US cents for a seat-mile, at a load of 0.814. Other revenue has the cargo and the maintenance for others.",
			Passenger: 15.33, Other: 1.80, Revenue: 17.13,
			Fuel: 3.59, Maintenance: 1.55, Aircraft: 1.33, Fees: 2.60, Cost: 16.62,
			Margin: 0.049, Load: 0.852},
		// easyJet's airline in the year to 30 September 2025, in pence for
		// a seat-kilometre: revenue 6.45, fuel 1.68, airports and ground
		// handling 1.60 and navigation 0.40, crew 0.89, maintenance 0.34,
		// depreciation 0.50 and amortisation 0.04, selling and marketing
		// 0.16, headline cost 6.14 with 0.05 of finance. Headline profit
		// before tax 415 of 8,666 million pounds.
		equipment.LowCost: {Peers: "easyJet", Year: 2025, Source: "the carrier's results for the year to 30 September 2025",
			Note:      "easyJet's flights are 803 miles. Its cost has its finance charges, and its margin is before tax. It paid 761 dollars for a tonne of fuel.",
			Passenger: 13.69, Revenue: 13.69,
			Fuel: 3.57, Maintenance: 0.72, Aircraft: 1.15, Fees: 4.24, Selling: 0.34, Crews: 1.89, Cost: 13.03,
			Margin: 0.048, Load: 0.898},
		// Ryanair in the year to 31 March 2026, in millions of euros:
		// revenue 15,544.3, fuel 5,418.6, airport and handling charges
		// 1,762.3 and route charges 1,318.2, depreciation 1,373.4,
		// maintenance 552.6, marketing, distribution and other 888.5,
		// expenses 13,170.1. It gives no seat-kilometres: 208.4 million
		// passengers over a load factor of 0.94, at 1,271.4 kilometres a
		// sector, are 281,868 million.
		equipment.UltraLowCost: {Peers: "Ryanair", Year: 2026, Source: "the carrier's Form 20-F for the year to 31 March 2026 (sec.gov)",
			Note:      "Ryanair's flights are 790 miles. It gives no seat-miles: they are worked out from its passengers, its load factor and its sector length. Selling has its other costs.",
			Passenger: 10.03, Revenue: 10.03,
			Fuel: 3.50, Maintenance: 0.36, Aircraft: 0.89, Fees: 1.99, Selling: 0.57, Cost: 8.50,
			Margin: 0.153, Load: 0.94},
	},
	refdata.LatinAmerica: {
		// Copa and LATAM in 2025, in thousands of dollars: 32,408 million
		// seat-miles, and 170,812 million seat-kilometres which are 106,138
		// million seat-miles. Revenue 3,617,822 and 14,494,990. Passenger
		// revenue 3,431,253 and 12,611,528. Cargo 115,718 and 1,653,528.
		// Fuel 932,251 and 3,804,821. Maintenance 156,741 and 862,647.
		// Depreciation and amortization 365,136 and 1,736,098. Airport
		// facilities and handling charges 270,041, and other rental and
		// landing fees 1,638,809. Sales and distribution 208,289, and
		// commissions 252,670. Expenses 2,798,862 and 12,159,452.
		equipment.Network: {Peers: "Copa and LATAM", Year: 2025, Source: "the carriers' reports for 2025 (sec.gov)",
			Note:      "Copa's flights are 1,242 miles, and a LATAM passenger's mean trip is 1,025 miles.",
			Passenger: 11.58, Other: 0.22, Cargo: 1.28, Revenue: 13.07,
			Fuel: 3.42, Maintenance: 0.74, Aircraft: 1.52, Fees: 1.38, Selling: 0.33, Cost: 10.80,
			Margin: 0.174, Load: 0.850},
		// Azul in 2025, in centavos for a seat-kilometre at 5.59 reais for
		// a dollar: revenue 42.97, passenger revenue 39.74, cost 35.81.
		// Over 50,908 million seat-kilometres, in millions of reais: fuel
		// 5,710.3, maintenance 781.2, depreciation, amortization and other
		// rent 3,600.0, airport fees 1,257.3, sales and marketing 891.0. A
		// centavo for a seat-kilometre is 0.2879 US cents for a seat-mile.
		equipment.LowCost: {Peers: "Azul", Year: 2025, Source: "the carrier's report for 2025 (sec.gov)",
			Note:      "Azul's flights are 800 miles. Other revenue has its cargo.",
			Passenger: 11.44, Other: 0.93, Revenue: 12.37,
			Fuel: 3.23, Maintenance: 0.44, Aircraft: 2.04, Airports: 0.71, Selling: 0.50, Cost: 10.31,
			Margin: 0.166, Load: 0.832},
		// Volaris in 2025, in millions of dollars over 36,118 million
		// seat-miles: revenue 3,038 (passenger 2,883), fuel 886, landing,
		// take-off and navigation 544, maintenance 130, leases and
		// depreciation 196, 208 and 449, sales 144, expenses 2,903.
		equipment.UltraLowCost: {Peers: "Volaris", Year: 2025, Source: "the carrier's report for 2025",
			Note:      "Volaris gives no sector length.",
			Passenger: 7.98, Other: 0.43, Revenue: 8.41,
			Fuel: 2.45, Maintenance: 0.36, Aircraft: 2.36, Fees: 1.51, Selling: 0.40, Cost: 8.04,
			Margin: 0.044, Load: 0.843},
	},
}

// publishedOf is the published figures for a carrier of a region and a
// kind. A carrier with no region has those of North America, which was
// the 1 set until 27 December 2026.
func publishedOf(region string, model equipment.Model) (publishedSet, bool) {
	if region == "" {
		region = refdata.NorthAmerica
	}
	set, ok := publishedFor[region][model]
	return set, ok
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
	// Region is the region of the carrier's hub. The published figures
	// are of airlines of that region and of the carrier's kind.
	Region string `json:"region"`
	// Peers are the airlines of the published figures, Source the pages,
	// and PublishedNote what a reader must know of them.
	Peers         string `json:"published_for,omitempty"`
	Source        string `json:"published_source,omitempty"`
	PublishedNote string `json:"published_note,omitempty"`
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
	return w.bridgeIn(code, w.s.regionOf(code), sc, pos, of)
}

// bridgeIn is the bridge of a carrier as a carrier of a region.
func (w seatWorld) bridgeIn(code, region string, sc airline.Scorecard, pos float64, of string) bridge {
	s := w.s
	model := equipment.ModelOf(code)
	b := bridge{Of: of, Kind: kindWords(model), Region: region, LeftOut: bridgeLeftOut}
	// The seat-miles and the fares of the flights that have left. The
	// fares of a cancelled flight are counted, as the scorecard counts
	// them.
	var fares int64
	var ownSeats float64
	for _, f := range s.flying(code) {
		switch w.flightStatus(f, s.fateOf(f), pos) {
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
	pub, has := publishedOf(region, model)
	if has {
		b.Peers, b.Source, b.PublishedNote, b.PublishedLoad, b.PublishedMargin = fmt.Sprintf("%s, %d", pub.Peers, pub.Year), pub.Source, pub.Note, pub.Load, pub.Margin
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
	// What the carrier billed for the passengers of other carriers that it
	// flew is counted in full when the other carrier has the cost.
	others := part(sc.Sales.Kept) + part(sc.Sales.Pooled) + sc.Sales.Carried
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
	// rest is the cost less the fuel, the regional carriers and each line
	// that has a published figure, on both sides.
	rest, restPublished := cost-fuel-regional, pub.Cost-pub.Fuel-pub.Regional
	both := func(name string, cents int64, published float64, note string, parts map[string]int64) bridgeLine {
		if has && published > 0 {
			rest -= cents
			restPublished -= published
		}
		return line(name, cents, published, note, parts)
	}
	b.Cost = []bridgeLine{
		line("fuel", fuel, pub.Fuel, "The world's fuel has the price of the world's own day. The reports are of their own year.", fuelParts),
		both("maintenance", maintenance, pub.Maintenance, "The world's rate has the wages of the mechanics, and the work on defects. A report's line can be materials and outside repairs, with the wages of the airline's own mechanics in its staff costs.", nil),
		both("aircraft", aircraft, pub.Aircraft, "The reports' line is depreciation, amortization and aircraft rent. It has the depreciation of buildings and equipment. The world's line has the interest on the aircraft that the carrier owns, which an airline's operating expenses leave out.", aircraftParts),
		both("airports and airspace", airports, pub.Airports, "Landing fees, passenger charges and the charges for the airspace. A report of the United States has landing fees and other rent here.", airportParts),
		both("selling", selling, pub.Selling, "", sellingParts),
		both("crews", crews, pub.Crews, "Most reports have the crews in their staff costs and not as 1 line.", crewParts),
		line("ground handling", handling, 0, "In the reports it is in staff costs and in contracted services, or in fees and charges.", nil),
		both("airports, airspace and ground handling", airports+handling, pub.Fees, "The 2 lines together. A report outside the United States has the fees and charges of the airports and the airspace as 1 line, with the handling in it.", nil),
		line("events of the day", events, 0, "Delays, de-icing, what the law owes a passenger, and each other cost that comes with the day.", eventParts),
		line("staff and overheads", overheads, 0, "The rate for what the world does not model. See staff_and_overheads.", nil),
	}
	if !has {
		restPublished = 0
	}
	b.Cost = append(b.Cost,
		line("each line with no published figure", rest, math.Round(100*restPublished)/100, "The cost less the fuel, the regional carriers and each line above that has a published figure, on both sides.", nil),
		line("regional carriers", regional, pub.Regional, "", nil),
		line("cost", cost, pub.Cost, "", nil),
	)
	if b.Overheads != nil && b.OwnSeatMiles > 0 && !b.Overheads.Regional {
		// The carrier's own cost without fuel, for a seat-mile of its own
		// flights, beside the table that the rate is worked out from.
		own := cost - fuel - regional
		l := bridgeLine{Line: "cost without fuel and without the regional carriers, for a seat-mile of the carrier's own flights",
			Cents: math.Round(1000*float64(own)/b.OwnSeatMiles) / 1000, Published: math.Round(1000*b.Overheads.AtHaul) / 1000, Year: b.Overheads.Year,
			Note: fmt.Sprintf("The published figure is Form 41 for 2019 from the MIT Airline Data Project, for a %s carrier of the United States at this carrier's haul, brought to %d by the carriers' reports, times %.2f for the carrier's region (%s).", b.Kind, b.Overheads.Year, b.Overheads.Share, b.Overheads.Source)}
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
		b.Note = "No figure was read: no report of an airline of this region and this kind was on a page that was read, so the lines have no published figure. " + b.Note
	}
	return b
}
