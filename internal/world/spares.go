package world

import (
	"fmt"
	"sort"
)

// The aircraft out of the lines.
//
// An airline does not fly each of its aircraft each day. Some stand as
// spares, for the day on which an aircraft goes technical. Some are in a
// heavy check, which takes an aircraft out of service for weeks. The
// compiler gives each fleet both, beside the aircraft of its lines. A
// fleet is the aircraft of 1 type of 1 carrier.
//
// Spares. US Airways had 13 spare aircraft against 340 lines of flying on
// its mainline in February 2012, 1 for each 26 lines, as the airline told
// the author of
// https://crankyflier.com/2012/02/28/how-many-extra-airplanes-does-an-airline-need-ask-cranky/.
// Republic Airways had 5 spare aircraft beside the 306 of its committed
// fleet at the end of 2025, 1 for each 61 (its annual report,
// https://www.sec.gov/Archives/edgar/data/810332/000162828026014403/republicairwaysholdingsinc.htm).
// SpareOneIn is between the 2, and is the world's number. The spares
// stand at the carrier's hub: the agreement of ExpressJet with Continental
// of 2008 has 1 spare aircraft at each hub airport at the least
// (https://www.sec.gov/Archives/edgar/data/1144331/000114433108000092/xjt10q063008e101.htm).
// The hub is a maintenance station of the carrier in the day's plan.
//
// Heavy checks. JetBlue's heavy checks took 1 to 4 weeks, once each 15
// months, in 2012
// (https://www.sec.gov/Archives/edgar/data/1158463/000115846313000010/a201210-k.htm).
// Spirit's took 1 to 4 weeks about each 36 months in 2023
// (https://www.sec.gov/Archives/edgar/data/1498710/000149871024000117/save-20231231.htm),
// and Mesa's 1 to 4 weeks about each 28 months
// (https://www.sec.gov/Archives/edgar/data/810332/000095017024007799/mesa-20230930.htm).
// HeavyDays of each HeavyEvery days are inside those, and are the world's
// numbers: 3 weeks each 2 years. A fleet of 100 lines then has 100 x 21 /
// 730 = 2.9 aircraft in a heavy check on a day, and the compiler gives it
// 3. No public figure for the share of a fleet that is in a heavy check
// was read.
//
// Each page was read on 25 December 2026.
const (
	// SpareOneIn is the lines of a fleet for which the fleet has 1 spare.
	SpareOneIn = 40
	// HeavyDays is the days that a heavy check takes, and HeavyEvery the
	// days from one heavy check of an aircraft to its next.
	HeavyDays  = 21
	HeavyEvery = 730
)

// Spare is an aircraft that the schedule keeps out of the lines: it has
// no flight. It stands at a station of its carrier as a spare, or it is
// in a heavy check (internal/dayplan, Standings).
type Spare struct {
	Carrier   string `json:"carrier"`
	Tail      string `json:"tail"`
	Equipment string `json:"equipment"`
	Seats     int    `json:"seats"`
	// Cabins is the configuration of the aircraft in a manifest with the
	// layouts by carrier, as Flight.Cabins.
	Cabins string `json:"cabins,omitempty"`
	// Operator is the carrier that flies the fleet for Carrier, and empty
	// when Carrier flies it.
	Operator string `json:"operator,omitempty"`
	// At is the airport where it stands.
	At string `json:"at"`
	// Checks is the count of the aircraft of its fleet that are in a heavy
	// check on a day. The aircraft out of the lines of a fleet take the
	// checks in turn.
	Checks int `json:"checks,omitempty"`
}

// SparesFor is the spares and the aircraft in a heavy check on a day of a
// fleet of some lines.
func SparesFor(lines int) (spares, checks int) {
	return lines / SpareOneIn, (lines*HeavyDays + HeavyEvery/2) / HeavyEvery
}

// planSpares gives each fleet of a schedule its aircraft out of the
// lines, in the order of the carriers and of the types. hubs is each
// carrier's hub. An aircraft has the name S, its carrier and a number.
func planSpares(flights []Flight, hubs map[string]string) []Spare {
	type fleet struct {
		carrier, equipment string
		operator           string
		seats              int
		tails              map[string]bool
	}
	fleets := map[string]*fleet{}
	for _, f := range flights {
		// A fleet is the aircraft of 1 type that 1 carrier flies for 1
		// carrier.
		k := f.Carrier + "/" + f.Equipment + "/" + f.Operator
		fl := fleets[k]
		if fl == nil {
			fl = &fleet{carrier: f.Carrier, equipment: f.Equipment, operator: f.Operator, tails: map[string]bool{}}
			fleets[k] = fl
		}
		fl.tails[f.Tail] = true
		fl.seats = max(fl.seats, f.Seats)
	}
	keys := make([]string, 0, len(fleets))
	for k := range fleets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []Spare
	next := map[string]int{}
	for _, k := range keys {
		fl := fleets[k]
		spares, checks := SparesFor(len(fl.tails))
		for i := 0; i < spares+checks; i++ {
			next[fl.carrier]++
			out = append(out, Spare{Carrier: fl.carrier, Tail: fmt.Sprintf("S%s%03d", fl.carrier, next[fl.carrier]),
				Equipment: fl.equipment, Operator: fl.operator, Seats: fl.seats, At: hubs[fl.carrier], Checks: checks})
		}
	}
	return out
}
