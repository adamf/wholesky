// Package refdata is the real data the world's economy is built on, kept
// in one place so it can be read and checked: what jet fuel has cost
// every trading day since 1990, what travellers paid and how many flew
// in the thousand largest domestic markets of the United States, what
// each aircraft type burns, costs to lease and to maintain, what
// airports charge and how long a connection needs at them, and which
// carriers belong to which alliance.
//
// Two of the files are public data sets as their publishers serve them:
// the US Energy Information Administration's Gulf Coast jet fuel and
// Brent spot prices, and the US Department of Transportation's Consumer
// Airfare Report. The others are tables compiled by hand from public
// sources, and every row says how each number is known: S for a figure
// read from a named source, R for one recalled and not checked again, E
// for an estimate, C for a value computed from sourced data. SOURCES.md
// beside this file names the sources and the dates they were read.
// Nothing here is licensed data: no filed fare, no schedule, no
// appraiser's database.
package refdata

import (
	"embed"
	"encoding/csv"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed data/*.csv
var files embed.FS

func rows(name string) [][]string {
	f, err := files.Open("data/" + name)
	if err != nil {
		panic("refdata: " + err.Error())
	}
	defer f.Close()
	r := csv.NewReader(f)
	all, err := r.ReadAll()
	if err != nil || len(all) < 2 {
		panic(fmt.Sprintf("refdata: %s: %v", name, err))
	}
	return all[1:]
}

func num(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

// Aircraft is one aircraft type.
type Aircraft struct {
	IATA, ICAO, Name string
	// Body is T for a turboprop, R for a regional jet, N for a
	// narrow-body and W for a wide-body.
	Body  string
	Seats int
	// MTOW is the maximum take-off weight in tonnes, which landing and
	// en-route charges are levied on.
	MTOW float64
	// A flight of d kilometres burns LTOFuel + BurnFixed + BurnPerKM x d
	// kilograms: the landing and take-off cycle with 26 minutes of taxi,
	// and a line fitted to EUROCONTROL's climb, cruise and descent fuel
	// by stage length.
	LTOFuel, BurnFixed, BurnPerKM float64
	// ValueNew is the market value of a new aircraft in millions of
	// dollars, zero for a type out of production. LeaseNew and Lease10
	// are the monthly dry operating lease rent, in thousands of dollars,
	// of a new aircraft and of one ten to twelve years old.
	ValueNew, LeaseNew, Lease10 float64
	// Maintenance is the direct maintenance cost per block hour at mature
	// age, in dollars.
	Maintenance float64
	// TurnFull and TurnMinimum are the manufacturer's full-service
	// turnaround and its minimum or transit turnaround, in minutes.
	TurnFull, TurnMinimum float64
	// Basis says how each group of numbers is known.
	Basis string
}

// Widebody reports whether the type has two aisles.
func (a Aircraft) Widebody() bool { return a.Body == "W" }

var (
	aircraftOnce sync.Once
	aircraft     []Aircraft
	aircraftBy   map[string]Aircraft
)

func loadAircraft() {
	aircraftBy = map[string]Aircraft{}
	for _, r := range rows("aircraft.csv") {
		a := Aircraft{IATA: r[0], ICAO: r[1], Name: r[2], Body: r[3], Seats: int(num(r[4])), MTOW: num(r[5]),
			LTOFuel: num(r[6]), BurnFixed: num(r[7]), BurnPerKM: num(r[8]), ValueNew: num(r[9]), LeaseNew: num(r[10]), Lease10: num(r[11]),
			Maintenance: num(r[12]), TurnFull: num(r[13]), TurnMinimum: num(r[14]), Basis: r[15]}
		aircraft = append(aircraft, a)
		aircraftBy[a.IATA] = a
		aircraftBy[a.ICAO] = a
	}
}

// AircraftTypes is every type in the table.
func AircraftTypes() []Aircraft {
	aircraftOnce.Do(loadAircraft)
	return aircraft
}

// AircraftType finds a type by its IATA or ICAO code.
func AircraftType(code string) (Aircraft, bool) {
	aircraftOnce.Do(loadAircraft)
	a, ok := aircraftBy[strings.ToUpper(code)]
	return a, ok
}

// Price is one day's or one month's price.
type Price struct {
	Date  time.Time
	Value float64
}

var (
	fuelOnce  sync.Once
	jetDaily  []Price
	brentMon  []Price
	firstDay  time.Time
	jetByDate map[int]float64
)

func loadFuel() {
	jetByDate = map[int]float64{}
	for _, r := range rows("jet-fuel-gulf-coast-daily.csv") {
		d, err := time.Parse("2006-01-02", r[0])
		if err != nil {
			continue
		}
		jetDaily = append(jetDaily, Price{d, num(r[1])})
	}
	for _, r := range rows("brent-monthly.csv") {
		d, err := time.Parse("2006-01", r[0])
		if err != nil {
			continue
		}
		brentMon = append(brentMon, Price{d, num(r[1])})
	}
	firstDay = jetDaily[0].Date
}

// JetFuel is the US Gulf Coast kerosene-type jet fuel spot price, in
// dollars per US gallon, for every trading day the series has.
func JetFuel() []Price {
	fuelOnce.Do(loadFuel)
	return jetDaily
}

// Brent is the monthly average Brent spot price in dollars per barrel.
func Brent() []Price {
	fuelOnce.Do(loadFuel)
	return brentMon
}

// JetFuelOn is the Gulf Coast spot price on a date: that day's, or the
// last trading day's before it. ok is false before the series begins or
// after it ends.
func JetFuelOn(day time.Time) (float64, bool) {
	fuelOnce.Do(loadFuel)
	d := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	last := jetDaily[len(jetDaily)-1].Date
	if d.Before(firstDay) || d.After(last.AddDate(0, 0, 4)) {
		return 0, false
	}
	i := sort.Search(len(jetDaily), func(i int) bool { return jetDaily[i].Date.After(d) })
	if i == 0 {
		return 0, false
	}
	return jetDaily[i-1].Value, true
}

// Market is one city pair or airport pair of the Consumer Airfare Report
// for one quarter: the passengers a day each way and the average one-way
// fare they paid, with the carrier that carried most of them and the
// carrier with the lowest average fare.
type Market struct {
	Year, Quarter             int
	City1, City2              string // city market names, or airport codes for an airport pair
	Miles                     int
	Passengers, Fare          float64
	Largest                   string
	LargestShare, LargestFare float64
	Lowest                    string
	LowestShare, LowestFare   float64
}

var (
	marketOnce sync.Once
	cityPairs  []Market
	airports   []Market
)

func loadMarkets() {
	read := func(name string) []Market {
		var out []Market
		for _, r := range rows(name) {
			out = append(out, Market{Year: int(num(r[0])), Quarter: int(num(r[1])), City1: r[4], City2: r[5], Miles: int(num(r[6])),
				Passengers: num(r[7]), Fare: num(r[8]), Largest: r[9], LargestShare: num(r[10]), LargestFare: num(r[11]),
				Lowest: r[12], LowestShare: num(r[13]), LowestFare: num(r[14])})
		}
		return out
	}
	cityPairs = read("airfare-city-pairs.csv")
	airports = read("airfare-airport-pairs.csv")
}

// CityPairs is the report's Table 1: the thousand largest city-pair
// markets of the contiguous United States, four quarters.
func CityPairs() []Market {
	marketOnce.Do(loadMarkets)
	return cityPairs
}

// AirportPairs is the report's Table 1a: the airport pairs within those
// markets, where City1 and City2 are airport codes.
func AirportPairs() []Market {
	marketOnce.Do(loadMarkets)
	return airports
}

// AirportFacts is what the table knows about one airport.
type AirportFacts struct {
	IATA string
	// SlotTier is how hard a slot is to get: S when the airport is full
	// all day and entry is by purchase, A when it is capped or full most
	// of the day, B when it is full at the peaks, C when it is
	// coordinated and slots can be had off-peak. Empty is not
	// coordinated. The tiers are estimates.
	SlotTier string
	// Charges is the airport's charges for a landing and a take-off per
	// passenger, in SDR, from the Jacobs review of 2024; zero when the
	// airport is not one of its fifty.
	Charges float64
	// MCT is the station's minimum connecting times in minutes: domestic
	// to domestic, domestic to international, international to domestic,
	// international to international. All zero when none is known.
	MCT [4]int
	// MCTBasis is P for a published reproduction of the station table, X
	// for a value in an IATA example, R recalled, E an estimate.
	MCTBasis string
}

var (
	airportOnce sync.Once
	airportBy   map[string]AirportFacts
)

func loadAirports() {
	airportBy = map[string]AirportFacts{}
	for _, r := range rows("airports.csv") {
		airportBy[r[0]] = AirportFacts{IATA: r[0], SlotTier: r[1], Charges: num(r[2]),
			MCT: [4]int{int(num(r[3])), int(num(r[4])), int(num(r[5])), int(num(r[6]))}, MCTBasis: r[7]}
	}
}

// Airport is the table's facts about an airport, the zero value with ok
// false when it has none.
func Airport(iata string) (AirportFacts, bool) {
	airportOnce.Do(loadAirports)
	a, ok := airportBy[strings.ToUpper(iata)]
	return a, ok
}

// Airports is every airport the table has facts about, by code.
func Airports() []AirportFacts {
	airportOnce.Do(loadAirports)
	out := make([]AirportFacts, 0, len(airportBy))
	for _, a := range airportBy {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IATA < out[j].IATA })
	return out
}

var (
	allianceOnce sync.Once
	allianceOf   map[string]string
)

// Alliance is the alliance a carrier belonged to in November 2026, or "".
func Alliance(carrier string) string {
	allianceOnce.Do(func() {
		allianceOf = map[string]string{}
		for _, r := range rows("alliances.csv") {
			allianceOf[r[0]] = r[1]
		}
	})
	return allianceOf[strings.ToUpper(carrier)]
}

var (
	modelOnce sync.Once
	modelOf   map[string]string
)

// CarrierModel is "lcc" or "ulcc" for a carrier the table names as a
// low-cost or ultra-low-cost carrier, and "" for any other. The list is
// recalled, not sourced.
func CarrierModel(carrier string) string {
	modelOnce.Do(func() {
		modelOf = map[string]string{}
		for _, r := range rows("carrier-models.csv") {
			modelOf[r[0]] = r[1]
		}
	})
	return modelOf[strings.ToUpper(carrier)]
}

var (
	regionOnce sync.Once
	regionOf   map[string]string
)

// CarrierRegion is the region of a carrier of the world: the region of
// the country and the time zone of its hub (Region), for each carrier of
// the 2 schedules of 31 December 2026. It is "" for a carrier that the
// table does not have.
func CarrierRegion(carrier string) string {
	regionOnce.Do(func() {
		regionOf = map[string]string{}
		for _, r := range rows("carrier-regions.csv") {
			regionOf[r[0]] = r[1]
		}
	})
	return regionOf[strings.ToUpper(carrier)]
}

// CabinLayout is 1 row of the table of cabin layouts: the seats of each
// cabin of an aircraft type at a carrier, or at each carrier of a kind.
type CabinLayout struct {
	// Carrier is a carrier's designator, or a kind of carrier: network,
	// lcc or ulcc.
	Carrier string
	// Type is the IATA code of the aircraft type.
	Type string
	// First, Business, PremiumEconomy and Main are the seats of the 4
	// cabins. A cabin that the aircraft does not have has 0.
	First, Business, PremiumEconomy, Main int
	// Aircraft is the count of the carrier's aircraft of the type on the
	// page, and 0 in a row of a kind.
	Aircraft int
	// Sold and Row are the divider of a cabin in front that has the seats
	// of the main cabin: Sold seats of a row of Row seats are sold in
	// front of the divider, as 4 of 6 with the middle seat of each side
	// kept free. Both are 0 for an aircraft whose cabins have their own
	// seats. Business and Main are then the seats with the divider as
	// far back as the page has it, and Business is 0 when the page has
	// no figure.
	Sold, Row int
	// Source says which aircraft and which configuration the row is, and
	// Page is the page that it was read on. A row with no source is the
	// world's own.
	Source, Page string
}

var (
	layoutOnce sync.Once
	layouts    []CabinLayout
)

// CabinLayouts is the table of cabin layouts, in the order of the file.
// SOURCES.md says how each row was read.
func CabinLayouts() []CabinLayout {
	layoutOnce.Do(func() {
		for _, r := range rows("cabin-layouts.csv") {
			l := CabinLayout{
				Carrier: r[0], Type: r[1],
				First: int(num(r[2])), Business: int(num(r[3])), PremiumEconomy: int(num(r[4])), Main: int(num(r[5])),
				Aircraft: int(num(r[6])), Source: r[7], Page: r[8],
			}
			if sold, row, ok := strings.Cut(r[9], "/"); ok {
				l.Sold, l.Row = int(num(sold)), int(num(row))
			}
			layouts = append(layouts, l)
		}
	})
	return append([]CabinLayout(nil), layouts...)
}

// Region names the part of the world a country is in, for the things
// that are known by region and not by airport: fuel differentials,
// airport charges, how sensitive demand is to price. The time zone name
// settles the continent and the country the rest.
func Region(country, tz string) string {
	switch country {
	case "United States", "Canada":
		return NorthAmerica
	case "United Arab Emirates", "Qatar", "Saudi Arabia", "Bahrain", "Kuwait", "Oman", "Israel", "Jordan", "Lebanon", "Iraq", "Iran", "Syria", "Yemen":
		return MiddleEast
	case "Australia", "New Zealand":
		return Oceania
	}
	switch {
	case strings.HasPrefix(tz, "Europe/"), strings.HasPrefix(tz, "Atlantic/Reykjavik"), strings.HasPrefix(tz, "Atlantic/Canary"), strings.HasPrefix(tz, "Atlantic/Madeira"), strings.HasPrefix(tz, "Atlantic/Azores"), strings.HasPrefix(tz, "Atlantic/Faroe"):
		return Europe
	case strings.HasPrefix(tz, "America/"), strings.HasPrefix(tz, "Atlantic/"):
		return LatinAmerica
	case strings.HasPrefix(tz, "Africa/"), strings.HasPrefix(tz, "Indian/"):
		return Africa
	case strings.HasPrefix(tz, "Australia/"), strings.HasPrefix(tz, "Pacific/"):
		return Oceania
	case strings.HasPrefix(tz, "Asia/"):
		return Asia
	}
	return Asia
}

// The regions.
const (
	NorthAmerica = "North America"
	LatinAmerica = "Latin America"
	Europe       = "Europe"
	MiddleEast   = "Middle East"
	Africa       = "Africa"
	Asia         = "Asia"
	Oceania      = "Oceania"
)

var (
	blockOnce sync.Once
	blockBy   map[string][2]float64
)

// BlockTime is the line of the block time of a type: the minutes of a
// leg from gate to gate are ground + kilometres of great circle x 60 /
// kmh. The table is block-times.csv, which scripts/block_table.py makes.
// The figure is the mean of the minutes that were flown, and no schedule:
// a schedule has the allowance of BlockAllowance on it.
// For 33 types it is the line of the minutes ramp to ramp of the T-100
// Segment table of the Bureau of Transportation Statistics, July 2025 to
// June 2026. For 6 types it is the line of the minutes in the air of
// flights that were flown in the summer of 2026 (data/adsb-segments.csv)
// and the minutes on the ground of its body. 6 types have the figures of the nearest
// type of their body, which the table names. It reports false for a type
// that the table does not have.
func BlockTime(code string) (ground, kmh float64, ok bool) {
	blockOnce.Do(func() {
		blockBy = map[string][2]float64{}
		for _, r := range rows("block-times.csv") {
			blockBy[r[0]] = [2]float64{num(r[4]), num(r[5])}
		}
	})
	b, ok := blockBy[strings.ToUpper(code)]
	return b[0], b[1], ok && b[1] > 0
}

// BlockBand is 1 band of distance of the table of the allowance of a
// scheduled block (block-allowance.csv, which scripts/block_allowance.py
// makes from the on-time record of the carriers of the United States for
// November 2025).
type BlockBand struct {
	// FromKM is the first kilometre of great circle of the band. The band
	// ends where the next one starts, and the last has no end.
	FromKM int
	// Allowance is the minutes that a schedule has over the mean flown
	// minutes of a leg: the mean of the scheduled minutes less the flown
	// minutes of the flown flights of the band.
	Allowance float64
	// Spread is the points 5, 10, ... 95 in 100 of the flown minutes of a
	// flight less the mean flown minutes of its carrier and pair.
	Spread [19]float64
}

var (
	bandOnce sync.Once
	bands    []BlockBand
)

// BlockAllowance is the band of the table for a leg of km kilometres of
// great circle. A distance under the first band has the first band.
func BlockAllowance(km int) BlockBand {
	bandOnce.Do(func() {
		for _, r := range rows("block-allowance.csv") {
			b := BlockBand{FromKM: int(num(r[0])), Allowance: num(r[3])}
			for i := range b.Spread {
				b.Spread[i] = num(r[5+i])
			}
			bands = append(bands, b)
		}
	})
	at := bands[0]
	for _, b := range bands {
		if km >= b.FromKM {
			at = b
		}
	}
	return at
}

// Over is the flown minutes of a leg of the band less the mean flown
// minutes, at the point q in 100 of the flights, with a straight line
// between 2 points of the table. A point under 5 has the figure of 5,
// and a point over 95 that of 95: the table does not have the ends of
// the record.
func (b BlockBand) Over(q float64) float64 {
	at := (min(max(q, 5), 95) - 5) / 5
	i := min(int(at), len(b.Spread)-2)
	return b.Spread[i] + (b.Spread[i+1]-b.Spread[i])*(at-float64(i))
}
