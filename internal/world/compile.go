package world

import (
	"encoding/csv"
	"fmt"
	"github.com/adamf/wholesky/internal/equipment"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// CompileOptions steer a compilation.
type CompileOptions struct {
	// DataDir holds the OpenFlights snapshot: airports.dat, airlines.dat,
	// routes.dat.
	DataDir string
	// Seed makes the world reproducible. The same seed, data and options
	// always compile the same manifest.
	Seed int64
	// Scale is sigma: what fraction of the sky to keep. Carriers are dropped
	// smallest-first until roughly Scale of the world's flights remain, which
	// keeps the majors intact -- thinning every carrier equally would produce
	// airlines flying one flight a week, which is not what a small world is.
	Scale float64
	// Countries, when set, keeps only carriers based in these countries and
	// routes between airports in them. It is how "one continent" is spelled.
	Countries []string
	// MaxCarriers caps the carrier count after filtering, largest first.
	// Zero means no cap.
	MaxCarriers int
	// Clock is the clock that the schedule is drawn by. ClockUTC, or no
	// value, is the first compiler's schedule: each departure from 06:00
	// to 22:00 UTC, and a manifest that is the same as before the option
	// was there. ClockLocal is the schedule by the local clock of each
	// airport, with banks at the hubs and an operating day for each
	// carrier (local.go). The simulator does not fly that schedule yet.
	Clock string
}

// Compile builds a manifest from the vendored data.
func Compile(opts CompileOptions) (*Manifest, error) {
	if opts.Scale <= 0 || opts.Scale > 1 {
		opts.Scale = 1
	}
	if opts.Clock != "" && opts.Clock != ClockUTC && opts.Clock != ClockLocal {
		return nil, fmt.Errorf("clock %q: the clock of a schedule is %q or %q", opts.Clock, ClockUTC, ClockLocal)
	}
	local := opts.Clock == ClockLocal
	airports, err := readAirports(filepath.Join(opts.DataDir, "airports.dat"))
	if err != nil {
		return nil, err
	}
	airlines, err := readAirlines(filepath.Join(opts.DataDir, "airlines.dat"))
	if err != nil {
		return nil, err
	}
	routes, err := readRoutes(filepath.Join(opts.DataDir, "routes.dat"))
	if err != nil {
		return nil, err
	}

	inCountry := map[string]bool{}
	for _, c := range opts.Countries {
		inCountry[strings.ToLower(c)] = true
	}
	keepCountry := func(c string) bool {
		return len(inCountry) == 0 || inCountry[strings.ToLower(c)]
	}

	// Routes drive everything: an airport nobody flies to and an airline
	// flying nothing do not belong in the world.
	agg := map[string]*carrierAgg{}
	for _, r := range routes {
		al, ok := airlines[r.airlineID]
		if !ok || al.iata == "" || len(al.iata) != 2 {
			continue
		}
		src, ok1 := airports[r.src]
		dst, ok2 := airports[r.dst]
		if !ok1 || !ok2 {
			continue
		}
		if !keepCountry(src.Country) || !keepCountry(dst.Country) || !keepCountry(al.country) {
			continue
		}
		a := agg[al.iata]
		if a == nil {
			a = &carrierAgg{name: al.name, country: al.country, icao: al.icao, touch: map[string]int{}}
			agg[al.iata] = a
		}
		a.routes = append(a.routes, r)
		a.touch[r.src]++
	}

	// The schedule by the local clock reads what became of each carrier
	// since the route file was made, and the type of each equipment code
	// of the route file (tables.go).
	var equipmentOf map[string]string
	var rec *record
	var fl *flownTables
	if local {
		status, err := readStatus(filepath.Join(opts.DataDir, statusFile))
		if err != nil {
			return nil, err
		}
		foldCarriers(agg, status)
		// The record of the United States takes the place of the routes
		// of the 2014 file that touch it (record.go).
		if rec, err = readRecord(opts.DataDir, status); err != nil {
			return nil, err
		}
		if rec != nil {
			applyRecord(agg, rec, airports, status, keepCountry)
		}
		// The flights that were flown take the place of the routes of the
		// 2014 file of each carrier that the tables cover (flown.go).
		if fl, err = readFlown(opts.DataDir); err != nil {
			return nil, err
		}
		if fl != nil {
			applyFlown(agg, fl, rec, airports, keepCountry)
		}
		if equipmentOf, err = readEquipment(filepath.Join(opts.DataDir, equipmentFile)); err != nil {
			return nil, err
		}
	}

	// Designator collisions: OpenFlights reuses IATA codes across defunct and
	// live airlines. Two characters is all a Type B address has, so the
	// smaller twin is dropped -- and because aggregation above already merged
	// same-code carriers, the drop happens implicitly; what remains is one
	// carrier per code with the union of their routes, which is the least
	// wrong of the cheap options.

	var carriers []Carrier
	for code, a := range agg {
		if len(a.routes) == 0 {
			continue
		}
		hub, best := "", -1
		for apt, n := range a.touch {
			if n > best || (n == best && apt < hub) {
				hub, best = apt, n
			}
		}
		carriers = append(carriers, carrierOf(code, a.name, a.country, a.icao, hub, len(a.routes)))
		if a.flown {
			carriers[len(carriers)-1].Source = FlownSource
		}
	}
	sortCarriers(carriers)

	// Sigma: keep the majors whole, drop the tail. Count route entries as the
	// proxy for flights, walk from the largest carrier down until the kept
	// share reaches Scale.
	total := 0
	for _, c := range carriers {
		total += c.Routes
	}
	kept, sum := carriers[:0], 0
	for _, c := range carriers {
		if float64(sum) >= opts.Scale*float64(total) {
			break
		}
		if opts.MaxCarriers > 0 && len(kept) >= opts.MaxCarriers {
			break
		}
		kept = append(kept, c)
		sum += c.Routes
	}
	carriers = kept
	keptCode := map[string]bool{}
	for _, c := range carriers {
		keptCode[c.Designator] = true
	}

	// Flights: one daily rotation per directed route, plus a second frequency
	// where both ends are the carrier's own top airports -- a crude bank
	// structure that makes hubs look like hubs.
	var flights []Flight
	var rots []rotation
	usedAirport := map[string]bool{}
	numbers := map[string]int{}
	// flown is the count of the flights that each operator flies for
	// another carrier, for the operator's own numbers.
	flown := map[string]int{}
	for _, c := range carriers {
		a := agg[c.Designator]
		// Deterministic route order: the map walk above must not leak into
		// the manifest.
		rs := append([]rawRoute(nil), a.routes...)
		sortRoutes(rs)
		model := equipment.ModelOf(c.Designator)
		both := map[string]bool{}
		for _, r := range rs {
			both[r.operator()+"|"+r.src+"/"+r.dst] = true
		}
		for _, r := range rs {
			// A route flown both ways is flown out and back: the aircraft
			// leaves the carrier's busier station, turns round at the other
			// end and comes home. The return leg is scheduled from the
			// outbound, so it is made with it and not as a route of its
			// own.
			returns := both[r.operator()+"|"+r.dst+"/"+r.src]
			outward := a.touch[r.src] > a.touch[r.dst] || (a.touch[r.src] == a.touch[r.dst] && r.src < r.dst)
			if returns && !outward {
				continue
			}
			src, dst := airports[r.src], airports[r.dst]
			km := haversineKM(src.Lat, src.Lon, dst.Lat, dst.Lon)
			if km < 30 {
				continue // OpenFlights holds a few degenerate pairs
			}
			eq, seats := equipmentFor(km)
			// The seats of the schedule are the seats of the cabins that
			// a carrier of this kind fits to the type.
			seats = seatsAt(local, c.Designator, eq, seats)
			// The block time of a leg is by its type (ScheduledBlock). A
			// pair of a record has the block time of the record (blockOf).
			block := 0

			// Frequency by how busy both ends are, capped by stage length:
			// trunk routes between busy stations run several rotations a day,
			// and nobody flies four daily long-hauls with one airframe. The
			// tiers are calibrated so the full world flies about what the
			// real one does in a day -- roughly a hundred thousand legs.
			touchMin := a.touch[r.src]
			if a.touch[r.dst] < touchMin {
				touchMin = a.touch[r.dst]
			}
			freq := 1
			switch {
			case touchMin >= 10:
				freq = 4
			case touchMin >= 3:
				freq = 3
			case touchMin >= 2:
				freq = 2
			}
			switch {
			case km > 3500:
				freq = 1
			case km > 1800 && freq > 2:
				freq = 2
			}
			// A pair of the record has its flights a day, its types, its
			// block times and the carrier that flies it from the record
			// (record.go).
			blockBack, operator := block, r.operator()
			var plan []string
			quietLast, quietDays := false, 0
			// outs and backs are the minutes of the rotations of a pair of
			// a covered carrier, from the tables of the flights that were
			// flown (flown.go).
			var outs, backs []int
			if r.seg != nil {
				daily, quiet := rotationsOf(r.seg, r.back)
				if freq = daily; quiet {
					freq++
					quietDays = daysOf(r.seg, r.back)
				}
				plan, quietLast = typesFor(freq, r.seg, r.back), quiet
				main := mainType(r.seg, r.back)
				block, blockBack = blockOf(r.seg, main, km, model), blockOf(r.back, main, km, model)
				if a.flown {
					outs, backs = fl.gates(c.Designator, *src, *dst, freq), fl.gates(c.Designator, *dst, *src, freq)
				}
			}
			// operated gives the last flight its operator, and the
			// operator's own number for it.
			operated := func() {
				if operator == "" {
					return
				}
				flown[operator]++
				f := &flights[len(flights)-1]
				f.Operator, f.OperatorNumber = operator, fmt.Sprintf("%04d", flown[operator])
			}
			// The schedule by the local clock has the type that the route
			// file gives the route. A row with 2 or more types gives them
			// to the route's rotations of the day in turn, from a type
			// that is the route's own draw. A row with no type of the
			// world has the type of its distance.
			types := typesOf(equipmentOf, r.eq)
			first := 0
			if len(types) > 1 {
				// The lowest bit of the hash is the same for 2 names with
				// the same letters in another order: the draw is of the
				// bits above it.
				first = int(hash32(c.Designator+r.src+r.dst+"/type") >> 8 % uint32(len(types)))
			}
			for i := 0; i < freq; i++ {
				switch {
				case plan != nil:
					// A type with no layout has the seats of a departure of
					// the carrier that flies it, by the record.
					eq = plan[i]
					flies := c.Designator
					if operator != "" {
						flies = operator
					}
					seats = seatsAt(local, c.Designator, eq, rec.seatsOf(flies, eq))
				case len(types) > 0:
					// A carrier's aircraft of a type have 1 count of seats,
					// on its routes of the record and on its other routes.
					eq = types[(first+i)%len(types)]
					seats = seatsAt(local, c.Designator, eq, rec.seatsOf(c.Designator, eq))
				}
				if r.seg == nil {
					// A leg with no record has the block time of its type.
					block = ScheduledBlockFor(eq, seats, km, model)
					blockBack = block
				}
				numbers[c.Designator]++
				n := numbers[c.Designator]
				if n > 9999 {
					break
				}
				// Departure spread deterministically across the operating day,
				// offset per frequency so the second rotation is an evening one.
				name := c.Designator + operator + r.src + r.dst + strconv.Itoa(i) + strconv.FormatInt(opts.Seed, 10)
				h := hash32(name)
				dep := firstDeparture + int(h%(lastDeparture-firstDeparture))
				flights = append(flights, Flight{
					Carrier: c.Designator, Number: fmt.Sprintf("%04d", n),
					From: r.src, To: r.dst,
					DepMin: dep, ArrMin: dep + block, BlockMin: block,
					Equipment: eq, Seats: seats, KM: int(km),
				})
				operated()
				usedAirport[r.src], usedAirport[r.dst] = true, true
				// A route's second or later rotation of the day can be one
				// that does not fly on the quiet days (days.go).
				rot := rotation{out: len(flights) - 1, back: -1, draw: hash32(name + "/night"),
					quiet: i > 0 && hash32(name+"/days")%QuietOneIn == 0, i: i, of: freq, h: h}
				if r.seg != nil {
					// The record says that 1 rotation does not fly each day.
					// It is the first of the day, which comes back in the
					// day: a rotation that stands the night at the other
					// airport flies each day (days.go).
					if rot.quiet = quietLast && i == 0; rot.quiet {
						rot.days = quietDays
					}
				}
				if outs != nil {
					rot.fixed, rot.outMin = true, outs[i]
				}
				if !returns {
					rots = append(rots, rot)
					continue
				}
				numbers[c.Designator]++
				if n = numbers[c.Designator]; n > 9999 {
					rots = append(rots, rot)
					break
				}
				// Home again after the turnaround the type needs, and a
				// few minutes the schedule rounds up by.
				rot.ground = ScheduledTurn(eq, seats, model, int(km)) + int(h>>12%4)*5
				if rot.fixed {
					// The flight back of a rotation of the tables leaves at a
					// minute of the tables, after the turn of the schedule.
					rot.ground = ScheduledTurn(eq, seats, model, int(km))
					rot.backMin = backMinute(&backs, rot.outMin+block+rot.ground)
				}
				// A flight back that would leave after the day ends leaves
				// at that minute of the day: it is the flight back of the
				// aircraft that flew out the day before. Until 25 December
				// 2026 it had a minute after 1,440, and the day's loop gave
				// such a flight no name list, no check-in and no door.
				back := wrapDay(dep + block + rot.ground)
				flights = append(flights, Flight{
					Carrier: c.Designator, Number: fmt.Sprintf("%04d", n),
					From: r.dst, To: r.src,
					DepMin: back, ArrMin: back + blockBack, BlockMin: blockBack,
					Equipment: eq, Seats: seats, KM: int(km),
				})
				operated()
				rot.back = len(flights) - 1
				rots = append(rots, rot)
			}
		}
	}

	if local {
		// A carrier of the world by the local clock has a flight. The
		// record has carriers with less than 5/14 of a flight a day on
		// each of their pairs, and they are not in the world.
		flying := map[string]bool{}
		for _, f := range flights {
			flying[f.Carrier] = true
		}
		with := carriers[:0]
		for _, c := range carriers {
			if flying[c.Designator] {
				with = append(with, c)
			}
		}
		carriers = with
	}

	var apts []Airport
	for code := range usedAirport {
		apts = append(apts, *airports[code])
	}
	sortAirports(apts)

	// No flight is planned in the hours of an airport's night rule, or in
	// the room before one (night.go). The aircraft are given their legs
	// after that, from the times that the flights then have.
	if local {
		// The schedule by the local clock (local.go). The night rules are
		// in the minutes that it gives.
		off := make(map[string]int, len(apts))
		for _, a := range apts {
			off[a.IATA] = SeasonOffset(a)
		}
		// The days of the week of a rotation are before its minutes: a
		// rotation has its minutes where an aircraft is free on its days.
		weekdays, err := readWeekdays(filepath.Join(opts.DataDir, weekdaysFile))
		if err != nil {
			return nil, err
		}
		planWeek(flights, rots, weekdays)
		planLocal(carriers, flights, rots, off, NewLocalNights(apts, flights))
		writeDays(flights, rots)
		assignLocal(flights, rots)
	} else {
		planNights(flights, rots, NewNights(apts, flights))
		assignTails(flights, planDays(flights, rots))
	}

	hubs := make(map[string]string, len(carriers))
	for _, c := range carriers {
		hubs[c.Designator] = c.Hub
	}
	m := &Manifest{
		Seed: opts.Seed, Scale: opts.Scale,
		Region:   strings.Join(opts.Countries, ","),
		Airports: apts, Carriers: carriers, Flights: flights,
		Spares: planSpares(flights, hubs),
		Blocks: BlocksWithAllowance,
	}
	if local {
		m.Clock = ClockLocal
		m.Operators = operatorsOf(flights, rec)
		// The schedule by the local clock has the layout of each carrier,
		// and each aircraft has its cabins beside it.
		m.Layouts = LayoutsByCarrier
		m.Lines = LinesByWeek
		m.Follows, m.Positions = followLines(flights, apts)
		m.FitCabins()
	}
	return m, nil
}

// carrierOf is a carrier of the world, with the wire dialect and the
// transport that its designator draws.
func carrierOf(code, name, country, icao, hub string, routes int) Carrier {
	format := "typeb"
	// Roughly a third of the world speaks EDIFACT for reservations in
	// this simulation, assigned by stable hash so a world compiles the
	// same way every time.
	if hash32(code)%3 == 0 {
		format = "edifact"
	}
	// Among the teletype carriers, a share dials in over MATIP -- the
	// airline transport -- rather than the plain framed link. MATIP
	// carries Type B only, so EDIFACT carriers stay on the plain link.
	transport := "tcp"
	if format == "typeb" && hash32(code)%5 == 1 {
		transport = "matip"
	}
	return Carrier{
		Designator: code, Name: name, Country: country,
		ICAO:       icaoDesignator(code, icao),
		Hub:        hub,
		TTYAddress: ttyAddress(hub, code),
		Format:     format,
		Transport:  transport,
		Routes:     routes,
	}
}

// operatorsOf is the carriers that fly flights of a schedule for other
// carriers, in the order of their designators. An operator has the name
// of the record, and its hub is the airport with the most of its
// departures.
func operatorsOf(flights []Flight, rec *record) []Carrier {
	deps, routes := map[string]map[string]int{}, map[string]map[string]bool{}
	for _, f := range flights {
		if f.Operator == "" {
			continue
		}
		if deps[f.Operator] == nil {
			deps[f.Operator], routes[f.Operator] = map[string]int{}, map[string]bool{}
		}
		deps[f.Operator][f.From]++
		routes[f.Operator][f.From+"/"+f.To] = true
	}
	var out []Carrier
	for code, at := range deps {
		hub, best := "", -1
		for apt, n := range at {
			if n > best || (n == best && apt < hub) {
				hub, best = apt, n
			}
		}
		name := code
		if rec != nil && rec.names[code] != "" {
			name = rec.names[code]
		}
		out = append(out, carrierOf(code, name, "United States", "", hub, len(routes[code])))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Designator < out[j].Designator })
	return out
}

// ttyAddress synthesises a reservations address: three letters of hub city
// code, the RM department, the carrier. Shaped like the real thing without
// claiming to be anyone's real address.
func ttyAddress(hub, code string) string {
	h := hub
	for len(h) < 3 {
		h += "X"
	}
	return h[:3] + "RM" + code
}

func hash32(s string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()
}

// --- raw file readers ---------------------------------------------------

type rawAirline struct {
	iata, icao, name, country string
}

type rawRoute struct {
	airlineID string
	src, dst  string
	// eq is the equipment codes of the row, with spaces between them.
	eq string
	// seg is the record of the route, for a route that is from the T-100
	// record and not from the route file, and back the record of the
	// other direction (record.go).
	seg, back *segment
}

// operator is the carrier that flies the route for the carrier that
// sells it, and empty when that carrier flies it.
func (r rawRoute) operator() string {
	if r.seg == nil {
		return ""
	}
	return r.seg.operator
}

func openCSV(path string) (*csv.Reader, *os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	r := csv.NewReader(f)
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	return r, f, nil
}

func readAirports(path string) (map[string]*Airport, error) {
	r, f, err := openCSV(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]*Airport{}
	for {
		rec, err := r.Read()
		if err != nil {
			break
		}
		if len(rec) < 12 {
			continue
		}
		iata := rec[4]
		if len(iata) != 3 || iata == "\\N" {
			continue
		}
		lat, err1 := strconv.ParseFloat(rec[6], 64)
		lon, err2 := strconv.ParseFloat(rec[7], 64)
		if err1 != nil || err2 != nil {
			continue
		}
		icao := rec[5]
		if len(icao) != 4 || icao == "\\N" {
			icao = ""
		}
		out[iata] = &Airport{
			IATA: iata, ICAO: icao, Name: rec[1], City: rec[2], Country: rec[3],
			Lat: lat, Lon: lon, TZ: rec[11],
		}
	}
	return out, nil
}

// FillICAO gives every airport of a manifest compiled before airports
// carried their ICAO location indicators the one the data knows. It
// returns how many it filled.
func FillICAO(m *Manifest, dataDir string) (int, error) {
	known, err := readAirports(filepath.Join(dataDir, "airports.dat"))
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range m.Airports {
		if m.Airports[i].ICAO != "" {
			continue
		}
		if a, ok := known[m.Airports[i].IATA]; ok && a.ICAO != "" {
			m.Airports[i].ICAO = a.ICAO
			n++
		}
	}
	return n, nil
}

// Designators is every carrier designator the data knows, for Mirror.
func Designators(dataDir string) (map[string]bool, error) {
	airlines, err := readAirlines(filepath.Join(dataDir, "airlines.dat"))
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(airlines))
	for _, a := range airlines {
		if a.iata != "" {
			out[a.iata] = true
		}
	}
	return out, nil
}

func readAirlines(path string) (map[string]rawAirline, error) {
	r, f, err := openCSV(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]rawAirline{}
	for {
		rec, err := r.Read()
		if err != nil {
			break
		}
		if len(rec) < 8 || rec[7] != "Y" {
			continue // the active flag is unreliable, but inactive is a clear no
		}
		iata := rec[3]
		if len(iata) != 2 || iata == "\\N" || iata == "-" {
			continue
		}
		out[rec[0]] = rawAirline{iata: iata, icao: rec[4], name: rec[1], country: rec[6]}
	}
	return out, nil
}

func readRoutes(path string) ([]rawRoute, error) {
	r, f, err := openCSV(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []rawRoute
	for {
		rec, err := r.Read()
		if err != nil {
			break
		}
		if len(rec) < 9 {
			continue
		}
		// Codeshare rows describe a marketing overlay on someone else's
		// metal; the operating flight appears as its own row. Multi-stop
		// entries are through-services this world does not model.
		if rec[6] == "Y" || rec[7] != "0" {
			continue
		}
		out = append(out, rawRoute{airlineID: rec[1], src: rec[2], dst: rec[4], eq: rec[8]})
	}
	return out, nil
}

func sortRoutes(rs []rawRoute) {
	for i := 1; i < len(rs); i++ {
		for j := i; j > 0 && less(rs[j], rs[j-1]); j-- {
			rs[j], rs[j-1] = rs[j-1], rs[j]
		}
	}
}

func less(a, b rawRoute) bool {
	if a.src != b.src {
		return a.src < b.src
	}
	return a.dst < b.dst
}

func sortAirports(as []Airport) {
	for i := 1; i < len(as); i++ {
		for j := i; j > 0 && as[j].IATA < as[j-1].IATA; j-- {
			as[j], as[j-1] = as[j-1], as[j]
		}
	}
}

// assignTails chains each carrier's flights into aircraft rotations. Greedy
// and deterministic: flights in departure order, each taken by a tail of
// its own type that last arrived at its origin and has had its
// turnaround, or by a fresh tail when none has. The turnaround is the
// type's, for the way the carrier works: a low-cost carrier's A320 is
// scheduled 25 or 30 minutes on the ground, a network carrier's 50, and
// a wide-body going long haul an hour and a half. The result is what a
// real day of tails looks like from the movement stream: registrations
// that work their way around the network.
//
// held is the flights back that must have the aircraft of their flight
// out, by place in the list, each with the place of that flight out: the
// rotations that do not fly each day (planDays). The aircraft takes no
// other flight between the 2, so that it is where its next leg begins on
// a day on which the rotation does not fly.
func assignTails(flights []Flight, held map[int]int) {
	// waits is the flights out of those rotations, each with its flight
	// back.
	waits := make(map[int]int, len(held))
	for back, out := range held {
		waits[out] = back
	}
	flew := map[int]int{} // the aircraft of each such flight out
	byCarrier := map[string][]int{}
	for i, f := range flights {
		byCarrier[f.Carrier] = append(byCarrier[f.Carrier], i)
	}
	var codes []string
	for code := range byCarrier {
		codes = append(codes, code)
	}
	sort.Strings(codes)

	for _, code := range codes {
		idx := byCarrier[code]
		model := equipment.ModelOf(code)
		sort.SliceStable(idx, func(a, b int) bool {
			fa, fb := flights[idx[a]], flights[idx[b]]
			if fa.DepMin != fb.DepMin {
				return fa.DepMin < fb.DepMin
			}
			return fa.Number < fb.Number
		})
		type tail struct {
			at, eq  string
			freeMin int
			lastKM  int
			// held says the aircraft waits for the flight back of a
			// rotation that does not fly each day.
			held bool
		}
		var tails []tail
		for _, i := range idx {
			f := &flights[i]
			best := -1
			if out, ok := held[i]; ok {
				best = flew[out]
			}
			for j, tl := range tails {
				if best != -1 || tl.held || tl.at != f.From || tl.eq != f.Equipment {
					continue
				}
				if tl.freeMin+ScheduledTurn(f.Equipment, f.Seats, model, max(tl.lastKM, f.KM)) > f.DepMin {
					continue
				}
				// The tightest connection wins, which is how schedules are
				// actually built: aircraft do not idle when they could fly.
				if best == -1 || tl.freeMin > tails[best].freeMin {
					best = j
				}
			}
			if best == -1 {
				tails = append(tails, tail{})
				best = len(tails) - 1
			}
			f.Tail = fmt.Sprintf("W%s%03d", code, best+1)
			_, wait := waits[i]
			tails[best] = tail{at: f.To, eq: f.Equipment, freeMin: f.ArrMin, lastKM: f.KM, held: wait}
			if wait {
				flew[i] = best
			}
		}
	}
}

// ScheduledTurn is the ground time a schedule gives an aircraft between
// two legs, in minutes: the turnaround its tasks take with a full cabin,
// and the carrier's buffer. km is the longer of the two legs.
func ScheduledTurn(code string, seats int, model equipment.Model, km int) int {
	full := seats * 9 / 10
	t := equipment.TurnFor(equipment.Ground{Type: code, Seats: seats, Off: full, On: full, NextKM: km, Model: model, LongHaul: km >= 4500})
	// The turn of a schedule is not under the minimum turn of the type.
	// Until 31 December 2026 a Boeing 747-400 with 344 seats had 71
	// minutes on a short leg, and the manufacturer's minimum is 75: 39
	// legs of the schedule by the local clock left before their aircraft
	// could (LineLaws).
	return max(int(t.Scheduled), equipment.MinimumTurn(code, seats, model, km))
}
