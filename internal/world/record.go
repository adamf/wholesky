package world

import (
	"math"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/adamf/wholesky/internal/equipment"
)

// The United States from the T-100 record.
//
// The route file is of June 2014. For each flight that touches the
// United States the schedule by the local clock reads the T-100 Segment
// (All Carriers) table of the Bureau of Transportation Statistics in its
// place: 12 months of each carrier's departures, seats and minutes ramp
// to ramp, by pair of airports and aircraft type. scripts/t100_table.py
// makes the 3 tables of the data directory from the monthly files, and
// scripts/selling_bts.py the table of the carriers that sell the
// regional flights. A data directory without the segments compiles
// without the record. The schedule by the UTC clock does not read it.
//
// What the compiler takes from the record:
//
//   - The routes. A route of the 2014 file that touches the United
//     States is not flown. A pair of the record is flown by the carrier
//     that sells it. A pair between 2 airports outside the United States
//     is not in the record and keeps its 2014 route.
//   - The flights a day. A pair's departures of the 12 months, the mean
//     of its 2 directions, divided by recordDays. The whole part is that
//     many rotations each day. A rest of 6/7 or more is 1 more rotation
//     each day, and a rest of 5/14 or more is 1 more rotation that does
//     not fly on the quiet days (5 days in 7). A pair with less than
//     5/14 of a flight a day is not in the schedule. A pair that the
//     record has in 1 direction only has its departures rounded.
//   - The types. The rotations of a pair have the types of the record
//     in the shares of its departures, by the largest rest.
//   - The seats. The cabins of an aircraft are by type and kind of
//     carrier (internal/cabins), so a flight has the seats of the layout
//     and not the seats of the record. A type with no layout has the
//     mean seats of a departure of that type of the carrier that flew
//     it.
//   - The block time. The minutes ramp to ramp of a direction divided
//     by its departures, when that is from blockLeast to blockMost of
//     the block time of the distance. The compiler does not take an
//     error of the record for a block time.
//   - The carrier that sells. The record has the carrier that flew each
//     flight. The table of the selling carriers has, for November 2025,
//     the flights that 1 carrier flew for another, by pair. A regional
//     carrier's departures of a pair go to its selling carriers in the
//     shares of that table. A pair that the table does not have takes
//     the shares of the pair in the other direction, then the selling
//     carrier with the most of the operator's flights at the 2 airports,
//     then the operator's largest selling carrier. A carrier that the
//     table does not have as an operator sells its own flights, but for
//     an operator of the table of operators (operators.csv): each of its
//     flights goes to the carrier that a page says it flies for.
//
// The status table goes before the record. A carrier of the record that
// ceased or merged in or after the record's first month is not in the
// world, or its departures go to its successor. A row of the status
// table with a date before that month is about an older holder of the
// code: the carrier of the record is another airline, and it is flying.
const (
	segmentsFile       = "t100-segments.csv"
	recordCarriersFile = "t100-carriers.csv"
	sellingFile        = "us-selling-carriers.csv"
	// operatorsFile has the carriers that fly each of their flights for
	// 1 other carrier, each row with the page that says so. The compiler
	// reads it for an operator that the selling table does not have: the
	// on-time record has no flight across a border.
	operatorsFile = "operators.csv"

	// recordFrom is the first month of the record and recordDays its days.
	recordFrom = "2025-07"
	recordDays = 365.0
)

// The bounds of a block time of the record, as parts of the block time
// of the distance. They are the world's own.
const (
	blockLeast = 0.6
	blockMost  = 1.8
)

// segment is the record of the flights that 1 carrier sells from 1
// airport to another and that 1 carrier flies.
type segment struct {
	// operator is the carrier that flies the flights, and empty when the
	// selling carrier flies them.
	operator string
	// departures and ramp are the departures and the minutes ramp to ramp
	// of the 12 months. types is the departures by type.
	departures, ramp float64
	types            map[string]float64
	// days is the days that the departures are of: 0 for the 12 months of
	// the record, and the days of the tables of the flights that were
	// flown for a pair of those tables (flown.go).
	days float64
}

// perDay is the departures of a day of the segment.
func (sg *segment) perDay() float64 {
	if sg.days > 0 {
		return sg.departures / sg.days
	}
	return sg.departures / recordDays
}

// record is the T-100 record as the compiler reads it.
type record struct {
	// us is the airports that the record has in the United States.
	us map[string]bool
	// routes is the segments of each selling carrier, by operator, origin
	// and destination.
	routes map[string]map[string]*segment
	// names is the name of each carrier, and seats the mean seats of a
	// departure by carrier that flew it and type.
	names map[string]string
	seats map[string]int
	// domestic is each carrier's share of departures inside the United
	// States.
	domestic map[string]float64
}

func segmentKey(operator, src, dst string) string { return operator + "/" + src + "/" + dst }

// readRecord reads the tables of the record. It returns nil for a data
// directory without the segments. status is the status table.
func readRecord(dir string, status map[string]carrierStatus) (*record, error) {
	rows, err := readTable(filepath.Join(dir, segmentsFile))
	if err != nil || rows == nil {
		return nil, err
	}
	sold, err := readTable(filepath.Join(dir, sellingFile))
	if err != nil {
		return nil, err
	}
	named, err := readTable(filepath.Join(dir, recordCarriersFile))
	if err != nil {
		return nil, err
	}
	stated, err := readTable(filepath.Join(dir, operatorsFile))
	if err != nil {
		return nil, err
	}
	fliesFor := map[string]string{}
	for _, r := range stated {
		fliesFor[r["operator"]] = r["carrier"]
	}
	rec := &record{us: map[string]bool{}, routes: map[string]map[string]*segment{}, names: map[string]string{}, seats: map[string]int{}, domestic: map[string]float64{}}
	for _, r := range named {
		rec.names[r["code"]] = r["name"]
	}

	// sells is the flights of each selling carrier by operator and pair,
	// at is the same by operator and airport, and all by operator.
	sells, at, all := map[string]map[string]float64{}, map[string]map[string]float64{}, map[string]map[string]float64{}
	add := func(m map[string]map[string]float64, key, carrier string, n float64) {
		if m[key] == nil {
			m[key] = map[string]float64{}
		}
		m[key][carrier] += n
	}
	for _, r := range sold {
		n, _ := strconv.ParseFloat(r["flights"], 64)
		add(sells, segmentKey(r["operator"], r["origin"], r["dest"]), r["carrier"], n)
		add(at, r["operator"]+"/"+r["origin"], r["carrier"], n)
		add(at, r["operator"]+"/"+r["dest"], r["carrier"], n)
		add(all, r["operator"], r["carrier"], n)
	}
	most := func(ms ...map[string]float64) map[string]float64 {
		sum := map[string]float64{}
		for _, m := range ms {
			for c, n := range m {
				sum[c] += n
			}
		}
		best := ""
		for c, n := range sum {
			if best == "" || n > sum[best] || (n == sum[best] && c < best) {
				best = c
			}
		}
		if best == "" {
			return nil
		}
		return map[string]float64{best: 1}
	}
	// shares is the selling carriers of an operator's pair, each with its
	// share.
	shares := func(op, src, dst string) map[string]float64 {
		if all[op] == nil {
			if carrier := fliesFor[op]; carrier != "" {
				return map[string]float64{carrier: 1}
			}
			return map[string]float64{op: 1}
		}
		m := sells[segmentKey(op, src, dst)]
		if m == nil {
			m = sells[segmentKey(op, dst, src)]
		}
		if m == nil {
			m = most(at[op+"/"+src], at[op+"/"+dst])
		}
		if m == nil {
			m = most(all[op])
		}
		total := 0.0
		for _, n := range m {
			total += n
		}
		out := make(map[string]float64, len(m))
		for c, n := range m {
			out[c] = n / total
		}
		return out
	}
	// now is the carrier of the world for a carrier of the record, and
	// false for one that ceased.
	now := func(code string) (string, bool) {
		for step := 0; step < 8; step++ {
			s, ok := status[code]
			if !ok || len(s.date) < len(recordFrom) || s.date[:len(recordFrom)] < recordFrom {
				return code, true
			}
			switch {
			case s.status == "ceased":
				return code, false
			case s.status != "merged" || s.successor == "" || s.successor == code:
				return code, true
			}
			code = s.successor
		}
		return code, true
	}

	flown, seats := map[string]float64{}, map[string]float64{}
	home, total := map[string]float64{}, map[string]float64{}
	for _, r := range rows {
		dep, _ := strconv.ParseFloat(r["departures"], 64)
		st, _ := strconv.ParseFloat(r["seats"], 64)
		ramp, _ := strconv.ParseFloat(r["ramp_minutes"], 64)
		src, dst, typ := r["origin"], r["dest"], r["type"]
		if dep <= 0 || typ == "" {
			continue
		}
		switch r["us"] {
		case "D":
			rec.us[src], rec.us[dst] = true, true
		case "O":
			rec.us[src] = true
		case "I":
			rec.us[dst] = true
		}
		flew, ok := now(r["carrier"])
		if !ok {
			continue
		}
		flown[flew+"/"+typ] += dep
		seats[flew+"/"+typ] += st
		for carrier, share := range shares(r["carrier"], src, dst) {
			carrier, ok := now(carrier)
			if !ok {
				continue
			}
			op := ""
			if carrier != flew {
				op = flew
			}
			if rec.routes[carrier] == nil {
				rec.routes[carrier] = map[string]*segment{}
			}
			key := segmentKey(op, src, dst)
			sg := rec.routes[carrier][key]
			if sg == nil {
				sg = &segment{operator: op, types: map[string]float64{}}
				rec.routes[carrier][key] = sg
			}
			sg.departures += dep * share
			sg.ramp += ramp * share
			sg.types[typ] += dep * share
			total[carrier] += dep * share
			if r["us"] == "D" {
				home[carrier] += dep * share
			}
		}
	}
	for key, n := range flown {
		rec.seats[key] = int(math.Round(seats[key] / n))
	}
	for carrier, n := range total {
		rec.domestic[carrier] = home[carrier] / n
	}
	return rec, nil
}

// seatsOf is the seats of a type with no cabin layout at the carrier that
// flies it: the mean seats of a departure of that carrier and type in
// the record, or the seats of the reference table. A nil record has the
// seats of the reference table.
func (rec *record) seatsOf(flies, eq string) int {
	if rec != nil {
		if n := rec.seats[flies+"/"+eq]; n > 0 {
			return n
		}
	}
	return equipment.Type(eq, 0).Seats
}

// touches says a pair of airports touches the United States: by the
// record, or by the country of an airport in the data.
func (rec *record) touches(airports map[string]*Airport, src, dst string) bool {
	for _, code := range []string{src, dst} {
		if rec.us[code] {
			return true
		}
		if a := airports[code]; a != nil && a.Country == "United States" {
			return true
		}
	}
	return false
}

// applyRecord puts the routes of the record in the place of the routes
// of the 2014 file that touch the United States. A carrier of the
// record that the world does not have comes into it, with the name of
// the record. A carrier that the world has and that the status table
// does not settle takes the name of the record, which is newer than the
// name of the 2014 file. keep says a country is in the world.
func applyRecord(agg map[string]*carrierAgg, rec *record, airports map[string]*Airport, status map[string]carrierStatus, keep func(string) bool) {
	for _, a := range agg {
		kept := a.routes[:0]
		a.touch = map[string]int{}
		for _, r := range a.routes {
			if rec.touches(airports, r.src, r.dst) {
				continue
			}
			kept = append(kept, r)
			a.touch[r.src]++
		}
		a.routes = kept
	}
	carriers := make([]string, 0, len(rec.routes))
	for code := range rec.routes {
		carriers = append(carriers, code)
	}
	sort.Strings(carriers)
	for _, code := range carriers {
		// A designator of the world has 2 characters: the record's own
		// codes of 3 characters, for carriers with no designator, are not
		// in the world.
		if len(code) != 2 {
			continue
		}
		a := agg[code]
		country := ""
		if a != nil {
			country = a.country
		} else if rec.domestic[code] >= 0.5 {
			country = "United States"
		}
		if !keep(country) {
			continue
		}
		keys := make([]string, 0, len(rec.routes[code]))
		for key := range rec.routes[code] {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			sg := rec.routes[code][key]
			src, dst := key[len(sg.operator)+1:len(sg.operator)+4], key[len(sg.operator)+5:]
			from, to := airports[src], airports[dst]
			if from == nil || to == nil || !keep(from.Country) || !keep(to.Country) {
				continue
			}
			if a == nil {
				a = &carrierAgg{name: rec.names[code], country: country, touch: map[string]int{}}
				if a.name == "" {
					a.name = code
				}
				agg[code] = a
			}
			a.routes = append(a.routes, rawRoute{src: src, dst: dst, seg: sg, back: rec.routes[code][segmentKey(sg.operator, dst, src)]})
			a.touch[src]++
		}
		if a == nil || rec.names[code] == "" {
			continue
		}
		if s := status[code].status; s != "flying" && s != "merged" {
			a.name = rec.names[code]
		}
	}
}

// rotationsOf is the rotations of a pair of the record in a day: the
// count of those that fly each day, and whether 1 more does not fly on
// the quiet days. back is the record of the other direction, or nil.
func rotationsOf(sg, back *segment) (daily int, quiet bool) {
	if back == nil {
		return int(math.Round(sg.perDay())), false
	}
	perDay := (sg.perDay() + back.perDay()) / 2
	daily = int(perDay)
	switch rest := perDay - float64(daily); {
	case rest >= 6.0/7:
		daily++
	case rest >= 5.0/14:
		quiet = true
	}
	return daily, quiet
}

// daysOf is the count of the days of a week on which the rotation of a
// pair of the record that does not fly each day flies: 7 times the rest
// of the pair's flights a day, rounded. A rest of 5/14 is 3 days and a
// rest under 6/7 is 6 days at the most. Until 31 December 2026 each such
// rotation had 5 days.
func daysOf(sg, back *segment) int {
	perDay := (sg.perDay() + back.perDay()) / 2
	return int(math.Round(7 * (perDay - math.Floor(perDay))))
}

// typesFor is the type of each of n rotations of a pair of the record,
// in the shares of the departures of the types, by the largest rest.
// The types are in the order of their codes, and so is a rest that 2
// types have.
func typesFor(n int, sg, back *segment) []string {
	deps := map[string]float64{}
	for _, s := range []*segment{sg, back} {
		if s == nil {
			continue
		}
		for typ, d := range s.types {
			deps[typ] += d
		}
	}
	codes := make([]string, 0, len(deps))
	for typ := range deps {
		codes = append(codes, typ)
	}
	sort.Strings(codes)
	// The sum is in the order of the codes: a sum of parts of a flight
	// in the order of a map is not the same number each time.
	total := 0.0
	for _, typ := range codes {
		total += deps[typ]
	}
	count := map[string]int{}
	given := 0
	for _, typ := range codes {
		count[typ] = int(deps[typ] / total * float64(n))
		given += count[typ]
	}
	rest := func(typ string) float64 { return deps[typ]/total*float64(n) - float64(count[typ]) }
	for ; given < n; given++ {
		best := ""
		for _, typ := range codes {
			if best == "" || rest(typ) > rest(best) {
				best = typ
			}
		}
		count[best]++
	}
	// The types take the rotations of the day in turn, so that 2 types
	// of a pair are apart in the day.
	var out []string
	for len(out) < n {
		for _, typ := range codes {
			if count[typ] > 0 {
				count[typ]--
				out = append(out, typ)
			}
		}
	}
	return out
}

// mainType is the type with the most departures of a pair of a record,
// and the first by code of 2 types with the same count. back is the
// record of the other direction, or nil.
func mainType(sg, back *segment) string {
	deps := map[string]float64{}
	for _, s := range []*segment{sg, back} {
		if s != nil {
			for typ, d := range s.types {
				deps[typ] += d
			}
		}
	}
	best := ""
	for typ, d := range deps {
		if best == "" || d > deps[best] || (d == deps[best] && typ < best) {
			best = typ
		}
	}
	return best
}

// blockOf is the scheduled block of a direction of the record, or the
// block time of the schedule for the main type of the pair when the
// record has none that can be right (ScheduledBlockFor). The ramp minutes
// of the record are minutes that were flown, and a sum of them gives a
// mean: the scheduled block is that mean and the allowance of a schedule
// (BlockAllowance), as for a figure of the table. The record has no
// schedule. Such a block can be under the least block of the type, which
// has no wind: the compiler keeps it.
func blockOf(sg *segment, typ string, km float64, model equipment.Model) int {
	plain := ScheduledBlockFor(typ, 0, km, model)
	if sg == nil || sg.departures <= 0 {
		return plain
	}
	b := sg.ramp/sg.departures + float64(BlockAllowance(int(km)))
	if b < blockLeast*float64(plain) || b > blockMost*float64(plain) {
		return plain
	}
	return int(math.Round(b))
}
