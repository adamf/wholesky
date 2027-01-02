package world

// A recorded day. The Bureau of Transportation Statistics publishes every
// US scheduled passenger flight with its tail number, scheduled and actual
// times, delay causes, cancellations and diversions. CompileReplay turns one
// day of that file into a manifest whose flights are real -- real schedule,
// real airframes, real fates -- so the sky can fly a day that happened
// rather than a day it made up.
//
// What stays synthetic, and is labelled so: aircraft type (BTS carries the
// tail, not the type; the type is inferred from carrier and stage length),
// seat counts, and everything about passengers, who BTS does not count.

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adamf/wholesky/internal/equipment"
)

// Actual is what really happened to a flight, from the record.
type Actual struct {
	// DepDelay and ArrDelay are minutes against schedule; negative is early.
	DepDelay int `json:"dep_delay"`
	ArrDelay int `json:"arr_delay"`
	// Causes attributes the delay the way the record does, in minutes, so
	// the movement message can carry the industry's reason codes.
	Carrier      int `json:"carrier,omitempty"`
	Weather      int `json:"weather,omitempty"`
	NAS          int `json:"nas,omitempty"`
	Security     int `json:"security,omitempty"`
	LateAircraft int `json:"late_aircraft,omitempty"`
	// Cancelled flights carry the recorded reason: A carrier, B weather, C
	// national airspace, D security.
	Cancelled  bool   `json:"cancelled,omitempty"`
	CancelCode string `json:"cancel_code,omitempty"`
	// Diverted flights landed somewhere else first.
	Diverted   bool   `json:"diverted,omitempty"`
	DivertedTo string `json:"diverted_to,omitempty"`
	// EndedAt is the airport at which a diverted flight ended, when that
	// is not its destination: the next leg of its aircraft in the record
	// leaves from there. A recorded day by the local clock has it.
	EndedAt string `json:"ended_at,omitempty"`
}

// Replay says what day a manifest is a recording of.
type Replay struct {
	Source    string    `json:"source"`
	Date      time.Time `json:"date"`
	Flights   int       `json:"flights"`
	Cancelled int       `json:"cancelled"`
	Diverted  int       `json:"diverted"`
	Tails     int       `json:"tails"`
	// A recorded day by the local clock says what it made of the tail
	// numbers whose legs are no day of 1 aircraft (replayLocal). Ended is
	// the diverted legs that ended at the other airport. Apart is the
	// aircraft that it named beside a tail number because a leg left an
	// airport at which the aircraft was not, and Tight those that it named
	// because a leg left before the turn after the leg before it.
	Ended int `json:"ended,omitempty"`
	Apart int `json:"apart,omitempty"`
	Tight int `json:"tight,omitempty"`
	// Ferries is the ferries that it added, and Late the legs that its
	// aircraft flew after a leg that the schedule has later: the leg
	// keeps its aircraft and its time of the schedule, and it is late.
	Ferries int `json:"ferries,omitempty"`
	Late    int `json:"late,omitempty"`
}

// ReplayOptions name the recording.
type ReplayOptions struct {
	// DataDir holds the OpenFlights snapshot, for airports and airline names.
	DataDir string
	// BTS is the on-time performance CSV (the marketing-carrier file, or a
	// day extracted from it).
	BTS string
	// Date is the day to replay, YYYY-MM-DD. Rows for other days are skipped.
	Date string
	// Clock is ClockLocal for a recorded day in operating days
	// (replayLocal). With ClockUTC, or no value, each minute is in the UTC
	// day of the date, as before 31 December 2026.
	Clock string
	// Ferries says a recorded day in operating days has a ferry where the
	// record has no leg between 2 legs of an aircraft and the time for
	// one (Flight.Ferry). Without it the second leg has an aircraft with
	// a name of its own. The simulator of 31 December 2026 sells each
	// flight of a manifest and does not know a ferry: compile with it
	// only for a simulator that does.
	Ferries bool
}

// regionalCarriers fly regional jets for the majors under capacity
// purchase agreements. Their fleets are small jets whatever the distance.
var regionalCarriers = map[string]bool{
	"OO": true, "YX": true, "MQ": true, "OH": true, "9E": true, "PT": true,
	"QX": true, "G7": true, "C5": true, "YV": true, "ZW": true, "EV": true,
	"CP": true, "AX": true,
}

// hawaii is where the domestic record's wide bodies go. Distance cannot
// tell Honolulu from Newark: SFO-EWR and LAX-HNL are both 4,100 km, and
// one is flown by a narrow body and the other is not.
var hawaii = map[string]bool{"HNL": true, "OGG": true, "KOA": true, "LIH": true, "ITO": true}

// replayEquipment infers a type from what BTS does not record: the
// regionals fly 76-seat jets, Southwest flies 737s, the majors fly narrow
// bodies domestically -- the longest transcontinental legs on the larger
// one -- and wide bodies to Hawaii.
func replayEquipment(carrier, from, to string, km float64) (string, int) {
	switch {
	case regionalCarriers[carrier]:
		return "E75", 76
	case carrier == "WN":
		return "73H", 174
	case hawaii[from] || hawaii[to]:
		return "789", 290
	case km > 3000:
		return "321", 220
	default:
		return "320", 180
	}
}

// CompileReplay builds a manifest from one recorded day.
func CompileReplay(opts ReplayOptions) (*Manifest, error) {
	date, err := time.Parse("2006-01-02", opts.Date)
	if err != nil {
		return nil, fmt.Errorf("replay: date %q: %w", opts.Date, err)
	}
	if opts.Clock != "" && opts.Clock != ClockUTC && opts.Clock != ClockLocal {
		return nil, fmt.Errorf("replay: clock %q: the clock of a recorded day is %q or %q", opts.Clock, ClockUTC, ClockLocal)
	}
	local := opts.Clock == ClockLocal
	airports, err := readAirports(filepath.Join(opts.DataDir, "airports.dat"))
	if err != nil {
		return nil, err
	}
	byID, err := readAirlines(filepath.Join(opts.DataDir, "airlines.dat"))
	if err != nil {
		return nil, err
	}
	// The snapshot keys airlines by its own id; the record speaks IATA.
	airlines := map[string]rawAirline{}
	for _, al := range byID {
		if _, taken := airlines[al.iata]; !taken || al.country == "United States" {
			airlines[al.iata] = al
		}
	}
	fh, err := os.Open(opts.BTS)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	r := csv.NewReader(fh)
	r.ReuseRecord = true
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("replay: %s: %w", opts.BTS, err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.TrimSpace(h)] = i
	}
	need := []string{"FlightDate", "IATA_Code_Operating_Airline", "Flight_Number_Operating_Airline",
		"Origin", "Dest", "CRSDepTime", "CRSElapsedTime", "Distance", "Cancelled", "Diverted"}
	for _, n := range need {
		if _, ok := col[n]; !ok {
			return nil, fmt.Errorf("replay: %s lacks column %s", opts.BTS, n)
		}
	}
	get := func(rec []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	num := func(rec []string, name string) int {
		v := get(rec, name)
		if v == "" {
			return 0
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return 0
		}
		return int(f)
	}
	flag := func(rec []string, name string) bool { return num(rec, name) == 1 }

	locs := map[string]*time.Location{}
	locFor := func(a *Airport) *time.Location {
		if l, ok := locs[a.TZ]; ok {
			return l
		}
		l, err := time.LoadLocation(a.TZ)
		if err != nil {
			l = time.UTC
		}
		locs[a.TZ] = l
		return l
	}
	dayStart := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)

	type agg struct {
		touch  map[string]int
		routes map[string]bool
	}
	carriers := map[string]*agg{}
	used := map[string]bool{}
	tails := map[string]bool{}
	rep := &Replay{Source: filepath.Base(opts.BTS), Date: dayStart}
	var flights []Flight
	// left is the minute at which each flight left, from 0000 UTC of the
	// date: a flight of the evening of the west has a minute over 1,440.
	var left []int
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("replay: %s: %w", opts.BTS, err)
		}
		if get(rec, "FlightDate") != opts.Date {
			continue
		}
		carrier := get(rec, "IATA_Code_Operating_Airline")
		from, to := get(rec, "Origin"), get(rec, "Dest")
		origin, ok1 := airports[from]
		_, ok2 := airports[to]
		if carrier == "" || !ok1 || !ok2 {
			continue // an airport the snapshot does not know cannot be drawn
		}
		crs := get(rec, "CRSDepTime")
		if len(crs) != 4 {
			continue
		}
		hh, _ := strconv.Atoi(crs[:2])
		mm, _ := strconv.Atoi(crs[2:])
		at := time.Date(date.Year(), date.Month(), date.Day(), hh, mm, 0, 0, locFor(origin))
		atUTC := int(at.UTC().Sub(dayStart).Minutes())
		// The world's day is 0..1440 UTC; a west-coast evening departure is
		// the next UTC morning and wraps, as the flight day expects.
		depMin := ((atUTC % 1440) + 1440) % 1440
		miles := num(rec, "Distance")
		km := float64(miles) * 1.609
		block := num(rec, "CRSElapsedTime")
		if block <= 0 {
			// The record has no time for the leg. By the local clock it has
			// the block time of its distance: 60 minutes for each distance
			// is less than a long leg takes.
			block = 60
		}
		equip, seats := replayEquipment(carrier, from, to, km)
		if local && num(rec, "CRSElapsedTime") <= 0 {
			block = ScheduledBlockFor(equip, seats, km, equipment.ModelOf(carrier))
		}
		seats = seatsAt(false, carrier, equip, seats)
		number := fmt.Sprintf("%04d", num(rec, "Flight_Number_Operating_Airline"))
		f := Flight{
			Carrier: carrier, Number: number, From: from, To: to,
			DepMin: depMin, ArrMin: depMin + block, BlockMin: block,
			Equipment: equip, Seats: seats, KM: int(km),
			Tail:      get(rec, "Tail_Number"),
			Marketing: get(rec, "IATA_Code_Marketing_Airline"),
		}
		if f.Marketing != "" {
			f.MarketingNumber = fmt.Sprintf("%04d", num(rec, "Flight_Number_Marketing_Airline"))
			if f.Marketing == carrier && f.MarketingNumber == number {
				f.Marketing, f.MarketingNumber = "", ""
			}
		}
		a := &Actual{
			DepDelay: num(rec, "DepDelay"), ArrDelay: num(rec, "ArrDelay"),
			Carrier: num(rec, "CarrierDelay"), Weather: num(rec, "WeatherDelay"),
			NAS: num(rec, "NASDelay"), Security: num(rec, "SecurityDelay"),
			LateAircraft: num(rec, "LateAircraftDelay"),
			Cancelled:    flag(rec, "Cancelled"), CancelCode: get(rec, "CancellationCode"),
			Diverted: flag(rec, "Diverted"), DivertedTo: get(rec, "Div1Airport"),
		}
		if a.Cancelled {
			rep.Cancelled++
			a.DepDelay, a.ArrDelay = 0, 0
		}
		if a.Diverted {
			rep.Diverted++
			if _, ok := airports[a.DivertedTo]; !ok {
				a.DivertedTo = ""
			}
		}
		f.Actual = a
		// Two rows for one operating flight -- a duplicate in the record --
		// would fly the aircraft twice.
		key := carrier + number + from + to + crs
		if used[key] {
			continue
		}
		used[key] = true
		if f.Tail != "" {
			tails[f.Tail] = true
		}
		flights = append(flights, f)
		left = append(left, atUTC)
		c := carriers[carrier]
		if c == nil {
			c = &agg{touch: map[string]int{}, routes: map[string]bool{}}
			carriers[carrier] = c
		}
		c.touch[from]++
		c.touch[to]++
		c.routes[from+"-"+to] = true
	}
	if len(flights) == 0 {
		return nil, fmt.Errorf("replay: no flights on %s in %s", opts.Date, opts.BTS)
	}
	rep.Flights, rep.Tails = len(flights), len(tails)

	var cs []Carrier
	for code, a := range carriers {
		hub, best := "", -1
		for apt, n := range a.touch {
			if n > best || (n == best && apt < hub) {
				hub, best = apt, n
			}
		}
		name, country, icao := code, "United States", ""
		if al, ok := airlines[code]; ok {
			if al.name != "" {
				name = al.name
			}
			if al.country != "" {
				country = al.country
			}
			icao = al.icao
		}
		format := "typeb"
		if hash32(code)%3 == 0 {
			format = "edifact"
		}
		transport := "tcp"
		if format == "typeb" && hash32(code)%5 == 1 {
			transport = "matip"
		}
		cs = append(cs, Carrier{
			Designator: code, Name: name, Country: country, Hub: hub,
			ICAO:       icaoDesignator(code, icao),
			TTYAddress: ttyAddress(hub, code), Format: format, Transport: transport,
			Routes: len(a.routes),
		})
	}
	sortCarriers(cs)
	if local {
		flights = replayLocal(cs, flights, left, rep, airports, opts.Ferries)
	}

	seen := map[string]bool{}
	var as []Airport
	for _, f := range flights {
		to := ""
		if f.Actual != nil {
			to = f.Actual.DivertedTo
		}
		for _, code := range []string{f.From, f.To, to} {
			if code == "" || seen[code] {
				continue
			}
			seen[code] = true
			as = append(as, *airports[code])
		}
	}
	sortAirports(as)
	sort.SliceStable(flights, func(i, j int) bool {
		if flights[i].Carrier != flights[j].Carrier {
			return flights[i].Carrier < flights[j].Carrier
		}
		if flights[i].DepMin != flights[j].DepMin {
			return flights[i].DepMin < flights[j].DepMin
		}
		return flights[i].Number < flights[j].Number
	})
	m := &Manifest{
		Seed: 0, Scale: 1, Region: "United States",
		Airports: as, Carriers: cs, Flights: flights,
		Replay:      rep,
		GeneratedAt: time.Now().UTC(),
	}
	if local {
		m.Clock = ClockLocal
	}
	return m, nil
}

// replayStep is the minutes between 2 minutes at which the day of a
// carrier of a recorded day can begin.
const replayStep = 5

// replayLocal makes a recorded day a schedule in operating days, in
// which each aircraft obeys the laws of an aircraft's day (LineLaws).
//
// The record is of a date by the clock of each airport. Its flights
// leave from 0500 UTC of the date, which is midnight in the east of the
// United States, to 1000 UTC of the next day, which is midnight in
// Hawaii. Until 31 December 2026 the compiler put each flight in the UTC
// day of the date. A flight of the evening then had a minute before the
// flights of its aircraft's morning, and the aircraft began its day
// where it would be 20 hours later: 3,557 legs of the 22,889 of 26
// November 2025 left an airport at which their aircraft was not, on
// 3,547 of 5,313 aircraft.
//
// The day of a carrier. Each carrier has an operating day that begins at
// its DayStart, as in the schedule by the local clock: the first minute
// of the UTC day, in steps of replayStep, at which the fewest of its
// aircraft are between their first departure and their last landing of
// the record. A flight's minute is from that start to 1,440 after it.
// left is the minute at which each flight left, from 0000 UTC of the
// date.
//
// The order of an aircraft's legs. The record has the tail that flew a
// leg and the time of its schedule. A carrier that gives a flight
// another aircraft flies it when that aircraft is there: by the schedule
// such a leg is before a leg that its aircraft flew first, or in the air
// with it. The replay flies the recorded times, so the legs of a tail are
// in the order of the recorded times (outAt), and the aircraft keeps its
// name. The leg keeps the minute of its schedule in the manifest: the
// plan of the day has it there, its aircraft is not there, and the
// flight leaves late by its recorded delay. Replay.Late counts those
// legs.
//
// What the record does not have. The record has the flights of the
// carriers of the United States inside the United States. It has no
// flight to another country, no ferry and no flight that a carrier flew
// for a charter. A leg that it has as cancelled did not fly, and its
// aircraft is where the leg before left it. replayLocal reads each case
// from the record:
//
//   - A diverted leg whose aircraft leaves next from the airport of the
//     diversion ended there (Actual.EndedAt, Replay.Ended).
//   - A leg that leaves an airport at which the aircraft is not, when
//     the aircraft has the time to fly there: the block time of the
//     distance and a turn at each end. The aircraft flew there, and the
//     record does not have the leg. With ferries the day has a ferry
//     for it, a leg with no seats that is marked (Flight.Ferry,
//     Replay.Ferries), and the aircraft keeps its name. A ferry has a
//     number from 9999 down that the carrier does not use, leaves when
//     the turn after the leg before it ends, and has the block time of
//     its distance.
//   - Each other leg that leaves an airport at which the aircraft is not
//     is the leg of another aircraft, with a name of its own: the tail
//     number and a count, as N123AB-2 (Replay.Apart). The record does
//     not say how the aircraft came there, or it has 1 tail number on 2
//     aircraft.
//   - A leg that left before the leg before it landed, by the recorded
//     times, is the leg of another aircraft in the same way
//     (Replay.Tight).
//
// It returns the flights, with the ferries.
func replayLocal(carriers []Carrier, flights []Flight, left []int, rep *Replay, airports map[string]*Airport, ferries bool) []Flight {
	// The day of each tail number: from its first departure to its last
	// landing, by the carrier that flies its first leg.
	type span struct {
		carrier  string
		from, to int
	}
	spans := map[string]*span{}
	for i, f := range flights {
		if f.Tail == "" || !flown(f) {
			continue
		}
		sp := spans[f.Tail]
		if sp == nil {
			sp = &span{carrier: f.Carrier, from: left[i], to: left[i] + f.BlockMin}
			spans[f.Tail] = sp
		}
		sp.from, sp.to = min(sp.from, left[i]), max(sp.to, left[i]+f.BlockMin)
	}
	start := map[string]int{}
	for ci := range carriers {
		c := &carriers[ci]
		var busy [24 * 60]int
		for _, sp := range spans {
			if sp.carrier != c.Designator {
				continue
			}
			for t := sp.from; t < sp.to && t < sp.from+24*60; t++ {
				busy[wrapDay(t)]++
			}
		}
		best := 0
		for m := 0; m < 24*60; m += replayStep {
			if busy[m] < busy[best] {
				best = m
			}
		}
		c.DayStart, start[c.Designator] = best, best
	}
	byTail := map[string][]int{}
	for i := range flights {
		f := &flights[i]
		f.DepMin = start[f.Carrier] + wrapDay(left[i]-start[f.Carrier])
		f.ArrMin = f.DepMin + f.BlockMin
		if f.Tail != "" && flown(*f) {
			byTail[f.Tail] = append(byTail[f.Tail], i)
		}
	}
	// used is the numbers of each carrier, for the number of a ferry.
	used, next := map[string]bool{}, map[string]int{}
	for _, f := range flights {
		used[f.Carrier+f.Number] = true
	}
	var added []Flight
	for _, tail := range sortedKeys(byTail) {
		legs := byTail[tail]
		sort.SliceStable(legs, func(a, b int) bool {
			fa, fb := flights[legs[a]], flights[legs[b]]
			if oa, ob := outAt(fa), outAt(fb); oa != ob {
				return oa < ob
			}
			return fa.Number < fb.Number
		})
		name, parts := tail, 1
		flights[legs[0]].Tail = name
		for k := 1; k < len(legs); k++ {
			before, f := &flights[legs[k-1]], &flights[legs[k]]
			if a := before.Actual; a != nil && a.Diverted && a.DivertedTo == f.From && before.To != f.From {
				a.EndedAt = a.DivertedTo
				rep.Ended++
			}
			if f.DepMin < before.DepMin {
				rep.Late++
			}
			at := endOf(*before)
			switch {
			case at == f.From && !tooSoon(*before, *f):
			case at == f.From:
				parts++
				name = fmt.Sprintf("%s-%d", tail, parts)
				rep.Tight++
			default:
				if ferry, ok := ferryBetween(*before, *f, airports); ok && ferries {
					if next[ferry.Carrier] == 0 {
						next[ferry.Carrier] = 10000
					}
					for ferry.Number == "" || used[ferry.Carrier+ferry.Number] {
						next[ferry.Carrier]--
						ferry.Number = fmt.Sprintf("%04d", next[ferry.Carrier])
					}
					used[ferry.Carrier+ferry.Number] = true
					ferry.Tail = name
					added = append(added, ferry)
					rep.Ferries++
					break
				}
				parts++
				name = fmt.Sprintf("%s-%d", tail, parts)
				rep.Apart++
			}
			f.Tail = name
		}
	}
	return append(flights, added...)
}

// ferryBetween is the ferry of an aircraft from the airport at which a
// leg ended to the airport that its next leg leaves, and whether the
// aircraft has the time for it: the ferry leaves when the minimum turn
// after the leg before it ends, at a minute in steps of 5, takes the
// block time of its distance, and lands a minimum turn or more before
// the next leg leaves. The times are the recorded times of the 2 legs.
func ferryBetween(before, next Flight, airports map[string]*Airport) (Flight, bool) {
	from, to := airports[endOf(before)], airports[next.From]
	if from == nil || to == nil {
		return Flight{}, false
	}
	km := haversineKM(from.Lat, from.Lon, to.Lat, to.Lon)
	// An empty leg has no passengers and no published time: its block is
	// the flown figure of its type, with no allowance of a schedule, and
	// never under the least block.
	ferry := Flight{
		Carrier: before.Carrier, From: from.IATA, To: to.IATA,
		BlockMin: equipment.ScheduledBlockBy(before.Equipment, before.Seats, int(km), TableBlock), KM: int(km), Equipment: before.Equipment, Ferry: true,
	}
	ferry.DepMin = up5(inAt(before) + leastTurn(before, ferry))
	ferry.ArrMin = ferry.DepMin + ferry.BlockMin
	return ferry, ferry.ArrMin+leastTurn(ferry, next) <= outAt(next)
}

// RecordedDelay is the flight's recorded departure and arrival delay, in
// minutes, when the manifest is a replay; ok is false for a synthetic
// flight, whose delays the flight day invents.
func (f Flight) RecordedDelay() (dep, arr int, ok bool) {
	if f.Actual == nil {
		return 0, 0, false
	}
	return f.Actual.DepDelay, f.Actual.ArrDelay, true
}

// DelayCodes renders the recorded causes as the industry's two-digit
// reason codes with durations, longest first: 93 late arrival of the
// aircraft, 71 weather, 81 air traffic flow, 61 flight operations and crew
// (the carrier's own), 86 security. The mapping from BTS's five causes to
// IATA's codes is this project's; BTS does not use the codes.
func (a *Actual) DelayCodes() []struct {
	Code    string
	Minutes int
} {
	type dc = struct {
		Code    string
		Minutes int
	}
	var out []dc
	for _, c := range []dc{{"93", a.LateAircraft}, {"71", a.Weather}, {"81", a.NAS}, {"61", a.Carrier}, {"86", a.Security}} {
		if c.Minutes > 0 {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Minutes > out[j].Minutes })
	return out
}
