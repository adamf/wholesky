package world

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adamf/wholesky/internal/airport"
	"github.com/adamf/wholesky/internal/equipment"
)

// The carriers outside the United States from the flights that were
// flown.
//
// The route file is of June 2014, and the T-100 record has only the
// flights that touch the United States. For the other flights the
// schedule by the local clock reads the tables that scripts/adsb_table.py
// makes from 1 file of flights that were flown from 29 June to 27
// September 2026. The file is the release
// "aircraft_flight_schedules_2026_quarter3" of
// github.com/MrAirspace/aircraft-flight-schedules: flights that the
// publisher put together from the ADS-B tracks of ADSB.lol, under the
// Open Database License 1.0. A data directory without the tables
// compiles without them. The schedule by the UTC clock does not read
// them.
//
// The file has the flights that a receiver heard. The table of the
// carriers has the rule that says the file has a carrier's flights
// (covered), with its figures. What the compiler takes for a covered
// carrier:
//
//   - The routes. A route of the 2014 file is not flown. A pair of the
//     tables with no airport in the United States is flown. A pair that
//     touches the United States is flown when the T-100 record has it:
//     that record is a count of each such flight, and the file is the
//     flights that were heard.
//   - The flights a day, the types and the days of a pair of the tables,
//     by the rules of a pair of the record (record.go), with the 91 days
//     of the tables.
//   - The block time. The middle value of the minutes in the air and the
//     taxi times of the 2 airports (internal/airport), which are flown
//     minutes, and the allowance of a schedule on them (blockOf), in the
//     bounds of a block time of the record.
//   - The hours. The tables have the minutes of the UTC day at which the
//     flights of a pair left the runway. Rotation i of the n of a pair
//     leaves at the minute at the place (i + 0.5) / n of the list, less
//     the taxi time out, at the same minute of the local clock in the
//     season of the schedule. The flight back is the first of the
//     minutes of the other direction that the turn of the aircraft lets
//     it take. A pair of the record takes its hours from the tables in
//     the same way. A night rule of the world moves a flight to the
//     nearest minute that it leaves open.
//   - The name and the country of the table of the carriers.
//
// A flight out leaves up to flownWait minutes after its minute of the
// tables, and a flight back up to 2 times flownWait: the tables have no
// line of an aircraft, and the turn of the schedule is not the turn
// that the carrier flew (flownLines).
//
// A carrier of the United States keeps the record for each part, and the
// tables do not have it. The seats are those of the layouts, as for each
// carrier. The file has no seats.
const (
	flownCarriersFile = "adsb-carriers.csv"
	flownSegmentsFile = "adsb-segments.csv"
	flownTimesFile    = "adsb-times.csv"

	// flownDays is the days of the tables: 13 weeks.
	flownDays = 91.0

	// FlownSource is the mark of a carrier of the manifest whose routes
	// are from the tables of the flights that were flown.
	FlownSource = "adsb-2026q3"
)

// flownTables is the tables of the flights that were flown, for the
// covered carriers.
type flownTables struct {
	// routes is the pairs of each carrier, by origin and destination.
	routes map[string]map[string]*segment
	// times is the minutes of the UTC day at which the flights of a
	// carrier's pair left the runway, by carrier, origin and destination.
	times map[string][]int
	// names and countries are those of the table of the carriers.
	names, countries map[string]string
	// perDay is the departures a day of the tables at each airport.
	perDay map[string]int
}

func pairKey(src, dst string) string { return src + "/" + dst }

// readFlown reads the tables. It returns nil for a data directory
// without the table of the carriers.
func readFlown(dir string) (*flownTables, error) {
	carriers, err := readTable(filepath.Join(dir, flownCarriersFile))
	if err != nil || carriers == nil {
		return nil, err
	}
	rows, err := readTable(filepath.Join(dir, flownSegmentsFile))
	if err != nil {
		return nil, err
	}
	timed, err := readTable(filepath.Join(dir, flownTimesFile))
	if err != nil {
		return nil, err
	}
	fl := &flownTables{routes: map[string]map[string]*segment{}, times: map[string][]int{}, names: map[string]string{}, countries: map[string]string{}, perDay: map[string]int{}}
	for _, r := range carriers {
		if r["covered"] == "1" {
			fl.names[r["carrier"]], fl.countries[r["carrier"]] = r["name"], r["country"]
			fl.routes[r["carrier"]] = map[string]*segment{}
		}
	}
	deps := map[string]float64{}
	for _, r := range rows {
		if fl.routes[r["carrier"]] != nil {
			n, _ := strconv.ParseFloat(r["departures"], 64)
			deps[r["origin"]] += n
		}
	}
	for apt, n := range deps {
		fl.perDay[apt] = int(n / flownDays)
	}
	for _, r := range rows {
		routes := fl.routes[r["carrier"]]
		dep, _ := strconv.ParseFloat(r["departures"], 64)
		air, _ := strconv.ParseFloat(r["air_minutes"], 64)
		if routes == nil || dep <= 0 || r["type"] == "" {
			continue
		}
		src, dst := r["origin"], r["dest"]
		sg := routes[pairKey(src, dst)]
		if sg == nil {
			sg = &segment{types: map[string]float64{}, days: flownDays}
			routes[pairKey(src, dst)] = sg
		}
		sg.departures += dep
		sg.types[r["type"]] += dep
		// The block time of a flight is its minutes in the air and the
		// taxi times of its 2 airports. A pair with no minutes in the air
		// has the block time of its distance (blockOf).
		if air > 0 {
			out, _ := airport.Taxi(src, fl.perDay[src])
			_, in := airport.Taxi(dst, fl.perDay[dst])
			sg.ramp += (air + float64(out+in)) * dep
		}
	}
	for _, r := range timed {
		if fl.routes[r["carrier"]] == nil {
			continue
		}
		var minutes []int
		for _, s := range strings.Fields(r["minutes"]) {
			if n, err := strconv.Atoi(s); err == nil && len(s) == 4 && n/100 < 24 && n%100 < 60 {
				minutes = append(minutes, n/100*60+n%100)
			}
		}
		fl.times[r["carrier"]+"/"+pairKey(r["origin"], r["dest"])] = minutes
	}
	return fl, nil
}

// FlownOffset is the minutes that an airport's clock is ahead of UTC in
// the season of the tables: on 15 August 2026. An airport with no time
// zone in the data has the hour of its longitude, as SeasonOffset.
func FlownOffset(a Airport) int {
	if a.TZ != "" && a.TZ != "\\N" {
		if loc, err := time.LoadLocation(a.TZ); err == nil {
			_, sec := time.Date(2026, time.August, 15, 12, 0, 0, 0, time.UTC).In(loc).Zone()
			return sec / 60
		}
	}
	return SeasonOffset(a)
}

// gates is the minutes of the UTC day, in the season of the schedule, at
// which the n rotations of a carrier's pair leave the gate at from. It
// is nil for a pair with no minute in the tables.
//
// Rotation i has the minute at the place (i + 0.5) / n of the list of the
// pair. That minute is a minute of a runway in the season of the tables.
// The flight leaves its gate the taxi time out before it, at the same
// minute of the local clock in the season of the schedule, in steps of 5
// minutes.
func (fl *flownTables) gates(carrier string, from, to Airport, n int) []int {
	list := fl.times[carrier+"/"+pairKey(from.IATA, to.IATA)]
	if len(list) == 0 || n <= 0 {
		return nil
	}
	taxi, _ := airport.Taxi(from.IATA, fl.perDay[from.IATA])
	out := make([]int, n)
	for i := range out {
		m := list[(2*i+1)*len(list)/(2*n)]
		out[i] = wrapDay(down5(m - taxi + FlownOffset(from) - SeasonOffset(from) + 2))
	}
	return out
}

// touchesUS says a pair of airports touches the United States, by the
// record when the data directory has one.
func touchesUS(rec *record, airports map[string]*Airport, src, dst string) bool {
	if rec != nil {
		return rec.touches(airports, src, dst)
	}
	for _, code := range []string{src, dst} {
		if a := airports[code]; a != nil && a.Country == "United States" {
			return true
		}
	}
	return false
}

// applyFlown puts the pairs of the tables in the place of the routes of
// the 2014 file of each covered carrier. The routes of the record stay.
// A carrier of the tables that the world does not have comes into it. A
// covered carrier has the name and the country of the table. keep says a
// country is in the world.
func applyFlown(agg map[string]*carrierAgg, fl *flownTables, rec *record, airports map[string]*Airport, keep func(string) bool) {
	codes := make([]string, 0, len(fl.routes))
	for code := range fl.routes {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		if len(code) != 2 || !keep(fl.countries[code]) {
			continue
		}
		a := agg[code]
		if a == nil {
			a = &carrierAgg{touch: map[string]int{}}
		}
		kept := a.routes[:0]
		a.touch = map[string]int{}
		for _, r := range a.routes {
			if r.seg != nil {
				kept = append(kept, r)
				a.touch[r.src]++
			}
		}
		a.routes = kept
		keys := make([]string, 0, len(fl.routes[code]))
		for key := range fl.routes[code] {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			src, dst, _ := strings.Cut(key, "/")
			from, to := airports[src], airports[dst]
			if from == nil || to == nil || !keep(from.Country) || !keep(to.Country) || touchesUS(rec, airports, src, dst) {
				continue
			}
			a.routes = append(a.routes, rawRoute{src: src, dst: dst, seg: fl.routes[code][key], back: fl.routes[code][pairKey(dst, src)]})
			a.touch[src]++
		}
		if len(a.routes) == 0 {
			continue
		}
		a.name, a.country, a.flown = fl.names[code], fl.countries[code], true
		agg[code] = a
	}
}

// backMinute is the minute at which the flight back of a rotation leaves
// its gate. ready is the minute from which the aircraft has landed and
// had its turn. The flight back takes the first of the minutes of the
// other direction, on that day or a later one, that is not more than
// flownWait minutes before ready, and leaves at that minute or at ready,
// whichever is later. It takes the minute from the list. With no minute
// in the list, the flight back leaves at ready.
func backMinute(free *[]int, ready int) int {
	ready = up5(ready)
	best, at := -1, 0
	for j, m := range *free {
		t := m
		for t < ready-flownWait {
			t += 24 * 60
		}
		if best == -1 || t < at {
			best, at = j, t
		}
	}
	if best == -1 {
		return ready
	}
	*free = append((*free)[:best], (*free)[best+1:]...)
	return max(at, ready)
}

// nightStep is the most flights that a night rule moves to 1 step of 5
// minutes at an airport. It is the world's own: 4 in 5 minutes are 48 in
// an hour, and the tables have 41 take-offs at Frankfurt in the hour
// before its ban.
const nightStep = 4

// open is the minute nearest to from, in steps of 5 and not before
// floor, that no night rule closes to the flight. Of 2 minutes that are
// as near, it is the earlier one. A flight that each minute of a day is
// closed to leaves at from.
//
// A flight that a rule moves does not take a step of 5 minutes in which
// the rule has moved nightStep flights to the runway of that airport:
// it takes the nearest step with room. Until 1 January 2027 each flight
// that a rule moved took the same last minute before the ban. 37 flights
// left the gates of Frankfurt at 20:45 UTC and 29 those of Munich, and
// no runway takes 37 aircraft in 1 minute.
func (p *localPlan) open(f *Flight, from, floor int) int {
	from = max(from, floor)
	ruled, _ := p.nights.Moves(f.From, f.To, from, from+f.BlockMin, from, from+f.BlockMin)
	if ruled == "" {
		// No rule closes the minute: the flight is not moved.
		return from
	}
	for k := 5; k < 24*60; k += 5 {
		for _, t := range []int{from - k, from + k} {
			if t < floor || p.nights.Closed(f.From, f.To, t, t+f.BlockMin) {
				continue
			}
			_, at := p.nights.Moves(f.From, f.To, from, from+f.BlockMin, t, t+f.BlockMin)
			step := ruled + "/" + strconv.Itoa(at/5)
			if p.moved[step] >= nightStep {
				continue
			}
			if p.moved == nil {
				p.moved = map[string]int{}
			}
			p.moved[step]++
			return t
		}
	}
	return from
}

// fix gives a rotation of the tables its minutes. want is the minute of
// the tables for the flight out, on the line of time of the base, and d
// the minute at which its aircraft lets it leave. The flight out leaves
// at d, or at the minute nearest to d that the night rules leave open:
// a flight that a rule closes in the evening leaves before the rule, and
// the compiler gives it another aircraft when its own is not yet free
// (assignLocal). The flight back leaves at its minute of the tables, and
// not before the aircraft has landed and had its turn. fix returns the
// minute at which the aircraft is at its gate again, or at the gate of
// the other airport for a flight with no flight back.
func (p *localPlan) fix(r *rotation, want, d int) int {
	out := &p.flights[r.out]
	d = p.open(out, d, d-24*60)
	p.set(r.out, d)
	if r.back < 0 {
		return d + out.BlockMin
	}
	least := up5(d + out.BlockMin + r.ground)
	back := &p.flights[r.back]
	b := p.open(back, want+r.backMin-r.outMin, least)
	p.set(r.back, b)
	return b + back.BlockMin
}

// flownWait is the minutes that a rotation of the tables that flies each
// day leaves after its minute of the tables, at the most, when an
// aircraft of its base is in its turn at that minute. It is the world's
// own.
const flownWait = 30

// flownLines gives the rotations of the tables their minutes.
//
// The tables have the hour of each flight of the mean day of a pair, and
// no line of an aircraft. The turn of the schedule is not the turn that
// the carrier flew, and a pair that is not flown each day has 1 hour in
// the tables where its flights left at 3 or 4 hours of the week. With
// each rotation at the minute of the tables, Ryanair had 1,317 aircraft
// in lines for the flights that 632 aircraft flew.
//
// A flight with no flight back, and a rotation whose aircraft is not
// back at its base and through its turn lineDay minutes after it left,
// have the minutes of the tables (fix). The other rotations of a base
// are in lines by type and operator, as the rotations of lines.
//
// First the rotations that fly each day, in the order of their minutes
// of the tables. A rotation takes the aircraft of the base that lets it
// leave the soonest at or after its minute, and the first of 2 such
// aircraft, when that is not more than flownWait minutes after its
// minute. With no such aircraft it has 1 more, and leaves at its minute.
//
// Then the rotations that do not fly each day, in the same order. The
// flights of such a rotation left at other hours on other days of the
// week, and the tables have 1 hour for them. The rotation takes a time
// between 2 rotations of an aircraft of the base on the days of the week
// on which it flies, or before the first or after the last of them, in
// which it leaves from dayEarly and its flight back leaves by dayShuts
// by the clock of the base. A rotation of Monday, Wednesday and Friday
// and a rotation of the 4 other days can then have the same time of
// the same aircraft (week.go). It leaves when the
// aircraft is free. Before the first rotation of an aircraft it leaves
// as late as that rotation lets it. Of those times it takes the one
// nearest to its minute of the tables. With no such time it has 1 more
// aircraft, and leaves at that aircraft's minute of the first wave of a
// base (firstWaveMinute), or at its minute of the tables when that is
// earlier. Each such rotation was at its minute of the tables at first,
// and Ryanair then had 1,132 aircraft in lines.
//
// A carrier with bases and no banks, which is a low-cost carrier, has
// the second rule for each of its rotations. Its aircraft go out and
// come back when the turn at the other airport ends, and the hour of a
// flight is the hour at which an aircraft of the base is free: the
// minute of the tables says where in the day the planner looks first.
// The base has 1 more aircraft only when no aircraft has the time in
// its day. With the first rule, and the flight back at its minute of
// the tables, an aircraft of Ryanair flew 3.2 legs on a day, and the
// tables have 5.9 for an aircraft and a day.
func (p *localPlan) flownLines(ns []int, rots []rotation, model equipment.Model) {
	groups := map[string][]int{}
	// bases says the carrier flies from bases and has no banks: a
	// low-cost carrier. The hour of a flight of such a carrier is the
	// hour at which an aircraft of the base is free (week.go).
	bases := model != equipment.Network
	for _, n := range ns {
		r := &rots[n]
		out := p.flights[r.out]
		if bases && r.back >= 0 {
			// The aircraft comes back when its turn at the other airport
			// ends.
			r.backMin = r.outMin + up5(out.BlockMin+r.ground)
		}
		if r.back < 0 || r.backMin-r.outMin+p.flights[r.back].BlockMin+r.ground > lineDay {
			p.fix(r, r.outMin, r.outMin)
			continue
		}
		key := out.From + "/" + out.Equipment + "/" + out.Operator
		groups[key] = append(groups[key], n)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// leg is 1 rotation in the line of an aircraft: from the minute at
	// which it leaves the base to the minute at which it is back at its
	// gate.
	type leg struct{ from, to, km int }
	for _, key := range keys {
		g := groups[key]
		base := p.flights[rots[g[0]].out].From
		// The day of the base begins at 03:00 by its clock. at is the
		// minute of the tables of a rotation on the line of time of that
		// day.
		day := 3*60 - p.off[base]
		at := func(r *rotation) int { return day + wrapDay(r.outMin-day) }
		sort.SliceStable(g, func(a, b int) bool {
			ra, rb := &rots[g[a]], &rots[g[b]]
			if ra.quiet != rb.quiet {
				return !ra.quiet
			}
			if at(ra) != at(rb) {
				return at(ra) < at(rb)
			}
			return ra.out < rb.out
		})
		turn := func(r *rotation, km int) int {
			f := p.flights[r.out]
			return ScheduledTurn(f.Equipment, f.Seats, model, max(f.KM, km))
		}
		// lines is the line of each aircraft of the base on each day of
		// the week, in the order of the minutes. A rotation is in the
		// lines of its days (week.go).
		var lines [][7][]leg
		put := func(j int, on uint8, l leg) {
			for d := 0; d < 7; d++ {
				if on&(1<<d) == 0 {
					continue
				}
				line := append(lines[j][d], leg{})
				k := len(line) - 1
				for ; k > 0 && line[k-1].from > l.from; k-- {
					line[k] = line[k-1]
				}
				line[k] = l
				lines[j][d] = line
			}
		}
		// busy is the rotations of an aircraft on some days, in the order
		// of the minutes at which they leave.
		busy := func(j int, on uint8) []leg {
			var all []leg
			for d := 0; d < 7; d++ {
				if on&(1<<d) != 0 {
					all = append(all, lines[j][d]...)
				}
			}
			sort.SliceStable(all, func(a, b int) bool { return all[a].from < all[b].from })
			return all
		}
		for _, n := range g {
			r := &rots[n]
			out, back := p.flights[r.out], p.flights[r.back]
			want := at(r)
			best, d := -1, want
			if !r.quiet && !bases {
				for j := range lines {
					// A rotation that flies each day is after each
					// rotation of the aircraft: those are of each day too.
					free := want
					for _, last := range lines[j][0] {
						free = max(free, up5(last.to+turn(r, last.km)))
					}
					if free <= want+flownWait && (best == -1 || free < d) {
						best, d = j, free
					}
				}
				if best == -1 {
					lines = append(lines, [7][]leg{})
					best = len(lines) - 1
				}
				to := p.fix(r, want, d)
				put(best, eachDay, leg{p.flights[r.out].DepMin, to, out.KM})
				continue
			}
			// span is the minutes from the gate of the base to the gate of
			// the base again, with the turn of the schedule at the other
			// airport, and away the minutes to the flight back, in steps
			// of 5.
			away := up5(out.BlockMin + r.ground)
			span := away + back.BlockMin
			first, last := day+dayEarly-3*60, day+dayShuts-3*60
			far := 0
			for j := range lines {
				// The times between 2 rotations of the aircraft on the
				// days of this rotation. lo is the minute from which the
				// aircraft is free of each rotation before the time.
				line := busy(j, r.week())
				lo := first
				for k := 0; k <= len(line); k++ {
					hi := last - away
					if k < len(line) {
						hi = min(hi, down5(line[k].from-turn(r, line[k].km)-span))
					}
					if lo <= hi {
						// The rotation leaves when the aircraft is free, or
						// as late as the first rotation of the aircraft
						// lets it.
						t := lo
						if k == 0 {
							t = hi
						}
						if gap := max(t-want, want-t); best == -1 || gap < far {
							best, far, d = j, gap, t
						}
					}
					if k < len(line) {
						lo = max(lo, up5(line[k].to+turn(r, line[k].km)))
					}
				}
			}
			if best == -1 {
				// 1 more aircraft: it leaves at its minute of the first
				// wave of a base, or at the minute of the tables when
				// that is before it.
				d = min(want, first+firstWaveMinute(len(lines)))
				lines = append(lines, [7][]leg{})
				best = len(lines) - 1
			}
			// The flight back of a rotation that has another minute than
			// that of the tables leaves when the turn ends.
			if d != want {
				r.backMin = r.outMin + away
			}
			to := p.fix(r, d, d)
			put(best, r.week(), leg{p.flights[r.out].DepMin, to, out.KM})
		}
	}
}
