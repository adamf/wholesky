package dayplan

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/adamf/jetway/pkg/atfm"
	"github.com/adamf/wholesky/internal/world"
)

// Traffic flow management in the way of the United States. The Air Traffic
// Control System Command Center of the FAA manages the flow of traffic
// with initiatives, and the world has a command centre that does the
// same. Each initiative is a Regulation of the plan with a Kind and a list
// of slots, so a flight that it holds has its wait, its cause and its time
// as a flight that the Network Manager holds has them.
//
// 1 flight is held by 1 system. A flight to an airport of the United
// States is the command centre's. Each other flight is the Network
// Manager's, as before: see regulate.
//
// The called rate. The airport arrival rate is the number of arrivals
// that an airport accepts in any 60 consecutive minutes under the
// conditions that it has (FAA Order JO 7210.3, paragraph 10-7-3,
// https://www.faa.gov/air_traffic/publications/atpubs/foa_html/chap10_section_7.html).
// The order has a rate for each runway configuration in each of 4 weather
// conditions. The world has no runway configurations. The command centre
// here calls the normal rate of the airport multiplied by the fraction
// that the weather system leaves, as a whole number rounded down, which is
// how the order rounds a capacity. Somebody who adds a program can call
// another rate.
//
// The program. When the arrivals of any 60 minutes of the weather are
// more than the called rate, the command centre issues a ground delay
// program (paragraph 18-10). The program has a slot each 60/rate minutes.
// After the weather it has the normal rate, until no flight waits. The
// flights take the slots by their scheduled times of arrival, each the
// first that is free at or after its own time. That is ration by
// schedule. A flight's expect departure clearance time (EDCT) is its slot
// less its time en route (paragraph 18-10-2).
//
// The scope. A program takes the departures of its scope: all of the
// contiguous United States, or those within a distance, or those of some
// centres, with the airports of Canada that it names. A flight from
// outside the scope is not held, and has its slot at its own time. That
// the flights from outside the scope take their slots first is the
// world's rule.
//
// The ground stop. A stop holds the departures of its scope until it
// ends (paragraph 18-13). The command centre issues one when the weather
// comes with less warning than GDPLead minutes. The stop begins at once,
// is for GSPeriod minutes at the most, and takes the departures that
// would land before it ends: those within 7 miles for each of its
// minutes. A ground delay program is issued with it when the weather
// lasts longer than the stop.
//
// Substitution and compression. A slot belongs to the carrier of the
// flight that was given it. A carrier exchanges the slots of 2 of its
// flights (paragraph 18-10-12), and names the flight that takes the slot
// of a flight that it cancels. An exchange for which the plan would cancel
// a flight is not made: see Substitute. Compression fills a slot that its
// owner does not use: see compress, in slots.go.
//
// The airspace flow program. A program over a flow constrained area gives
// each flight that enters the area a slot at its entry, as a ground delay
// program does at an airport (paragraph 18-11). A carrier can route a
// flight out of the program.
//
// The reroute. A required route takes the flights around an airspace: each
// flies longer (paragraph 18-20). An operator can refuse the route and
// take a ground delay in its place (paragraph 18-20-2).
//
// Miles-in-trail. The flights of 1 flow to an airport are kept a number of
// miles apart (paragraph 18-7-4). 7 miles are 1 minute of flight
// (paragraph 18-8-7), so the flights of the flow have slots miles/7
// minutes apart, and a flight that waits for its slot waits at its gate.
//
// docs/noc.md has the page of each rule and says which numbers are the
// world's.

// The kinds of an initiative of the command centre.
const (
	KindGDP     = "gdp"
	KindGS      = "gs"
	KindAFP     = "afp"
	KindMIT     = "mit"
	KindReroute = "reroute"
)

// The kinds of weather that an initiative can be for, beside KindSnow and
// KindFreezingRain: the words that a forecast gives (internal/noc/taf.go).
const (
	KindThunderstorm = "thunderstorm"
	KindRain         = "rain"
	KindCloud        = "cloud"
	KindWind         = "wind"
)

// The answers of a carrier to a route around an airspace.
const (
	// RouteAround is to fly the route: the flight lands later.
	RouteAround = "around"
	// RouteGround is to wait on the ground: for the slot of an airspace
	// flow program, or for the end of a required reroute.
	RouteGround = "ground"
)

const (
	// GDPLead is the least warning, in minutes, with which the command
	// centre issues a ground delay program alone. With less it issues a
	// ground stop first. The number is the world's.
	GDPLead = 60
	// GSPeriod is the longest ground stop that the command centre issues,
	// in minutes. The 6 ground stops that were read on the FAA's
	// advisories database ran for 69 to 90 minutes, 79 as a mean.
	GSPeriod = 75
	// MilesPerMinute is the miles of 1 minute of flight en route (FAA
	// Order JO 7210.3, paragraph 18-8-7).
	MilesPerMinute = 7
	// FlowFloor is the least normal rate, in flights an hour, of an
	// airport or an airspace for which the command centre issues a
	// program. It is the least rate that a regulation needs, and the
	// world's number.
	FlowFloor = 4
	// kmPerNM is the kilometres of a nautical mile, and kmPerDegree those
	// of a degree of latitude.
	kmPerNM     = 1.852
	kmPerDegree = 111.19
	// unitedStates is the country of an airport that the command centre
	// manages.
	unitedStates = "United States"
)

// Scope is the departures that an initiative takes. The zero Scope is all
// the departures of the contiguous United States.
type Scope struct {
	// DistanceNM is the distance from the airport within which departures
	// are taken, in nautical miles.
	DistanceNM int `json:"distance_nm,omitempty"`
	// Centres is the centres whose departures are taken.
	Centres []string `json:"centres,omitempty"`
	// Airports is airports outside the contiguous United States whose
	// departures are taken too: the airports of Canada of an advisory.
	Airports []string `json:"airports,omitempty"`
	// Exempt is airports whose departures are not taken.
	Exempt []string `json:"exempt,omitempty"`
}

// Area is an airspace: a circle on the map.
type Area struct {
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	RadiusKM float64 `json:"radius_km"`
}

// Flow is an initiative that somebody asks the command centre for, or
// the weather that it answers.
type Flow struct {
	// Kind is KindGDP for an airport, KindAFP and KindReroute for an
	// airspace, and KindMIT for the flow to an airport.
	Kind string `json:"kind"`
	// Name is the name of an airspace flow program or of a reroute. The
	// plan gives one when it is empty.
	Name string `json:"name,omitempty"`
	// Airport is the airport of a ground delay program or of a
	// miles-in-trail restriction.
	Airport string `json:"airport,omitempty"`
	// Start and End are minutes into the day: of the arrivals of a ground
	// delay program or a miles-in-trail restriction, of the entries of an
	// airspace flow program, and of the departures of a reroute.
	Start int `json:"start"`
	End   int `json:"end"`
	// Rate is the called rate, in flights an hour. When it is 0 the rate
	// is the normal rate multiplied by Factor.
	Rate   int     `json:"rate,omitempty"`
	Factor float64 `json:"factor,omitempty"`
	Scope  Scope   `json:"scope"`
	// Area is the airspace of an airspace flow program or of a reroute.
	Area Area `json:"area"`
	// Miles is the miles of a miles-in-trail restriction.
	Miles int `json:"miles,omitempty"`
	// From is the airports and the centres whose departures a reroute
	// takes. When it is empty the reroute takes each flight that crosses
	// its airspace.
	From []string `json:"from,omitempty"`
	// Wx is the kind of the weather, for the advisory.
	Wx string `json:"wx,omitempty"`
}

// geo is the airports of the plan's schedule.
func (p *Plan) geo(m *world.Manifest) *geography {
	if p.geoOf != m || p.geoAll == nil {
		p.geoAll, p.geoOf = newGeography(m.Airports), m
	}
	return p.geoAll
}

// Contiguous says an airport is in the contiguous United States: the 48
// states and the District of Columbia. The world's airports have a
// country and no state, so the plan reads the place: north of 24 degrees,
// and between 125 and 66 degrees west. Alaska is west of that, and so are
// the islands of the Pacific. Puerto Rico is south of it. An airport of
// the United States with no place is taken to be there.
func Contiguous(a world.Airport) bool {
	if a.Country != unitedStates {
		return false
	}
	return (a.Lat == 0 && a.Lon == 0) || (a.Lat > 24 && a.Lon > -125 && a.Lon < -66)
}

// nmBetween is the great circle between 2 airports in nautical miles.
func nmBetween(a, b world.Airport) float64 {
	return distKM(a.Lat, a.Lon, b.Lat, b.Lon) / kmPerNM
}

// takes says a scope takes the departures of an airport for a flight to
// another.
func (s Scope) takes(g *geography, from, to world.Airport) bool {
	for _, x := range s.Exempt {
		if x == from.IATA {
			return false
		}
	}
	for _, x := range s.Airports {
		if x == from.IATA {
			return true
		}
	}
	if !Contiguous(from) {
		return false
	}
	if s.DistanceNM > 0 && nmBetween(from, to) > float64(s.DistanceNM) {
		return false
	}
	if len(s.Centres) > 0 {
		c := g.centre(from)
		for _, x := range s.Centres {
			if x == c {
				return true
			}
		}
		return false
	}
	return true
}

// over says the flights at the times are more than the rate in some 60
// consecutive minutes. The times are minutes, in any order.
func over(times []int, rate int) bool {
	sort.Ints(times)
	lo := 0
	for hi := range times {
		for times[hi]-times[lo] >= 60 {
			lo++
		}
		if hi-lo+1 > rate {
			return true
		}
	}
	return false
}

// project is an airport on the flat map of an area, in kilometres from
// its centre.
func (ar Area) project(a world.Airport) (x, y float64) {
	return (a.Lon - ar.Lon) * math.Cos(ar.Lat*math.Pi/180) * kmPerDegree, (a.Lat - ar.Lat) * kmPerDegree
}

// Cross says the straight path from one airport to another enters the
// area, and at which fraction of the path. The path is a straight line on
// a flat map about the centre of the area. A path that begins in the area
// enters it at 0.
func (ar Area) Cross(from, to world.Airport) (at float64, ok bool) {
	ax, ay := ar.project(from)
	bx, by := ar.project(to)
	dx, dy := bx-ax, by-ay
	a := dx*dx + dy*dy
	if a == 0 {
		return 0, ax*ax+ay*ay < ar.RadiusKM*ar.RadiusKM
	}
	b := 2 * (ax*dx + ay*dy)
	c := ax*ax + ay*ay - ar.RadiusKM*ar.RadiusKM
	disc := b*b - 4*a*c
	if disc <= 0 {
		return 0, false
	}
	root := math.Sqrt(disc)
	t1, t2 := (-b-root)/(2*a), (-b+root)/(2*a)
	if t2 <= 0 || t1 >= 1 {
		return 0, false
	}
	return math.Max(t1, 0), true
}

// Around is the fraction by which the shortest path around the area is
// longer than the straight path. It says false when an end of the path is
// in the area: no path goes around. A path that does not enter the area
// is no longer.
func (ar Area) Around(from, to world.Airport) (more float64, ok bool) {
	ax, ay := ar.project(from)
	bx, by := ar.project(to)
	r := ar.RadiusKM
	la, lb := math.Hypot(ax, ay), math.Hypot(bx, by)
	if la <= r || lb <= r {
		return 0, false
	}
	if _, crosses := ar.Cross(from, to); !crosses {
		return 0, true
	}
	direct := math.Hypot(bx-ax, by-ay)
	// The path is the tangent from each end and the arc between the 2
	// tangent points.
	theta := math.Acos(math.Max(-1, math.Min(1, (ax*bx+ay*by)/(la*lb))))
	arc := theta - math.Acos(r/la) - math.Acos(r/lb)
	path := math.Sqrt(la*la-r*r) + math.Sqrt(lb*lb-r*r) + r*arc
	return path/direct - 1, true
}

// aroundMin is the minutes of flying that the route around an area adds
// to a flight: its block time multiplied by the fraction that the path is
// longer, rounded up.
func aroundMin(f world.Flight, more float64) int {
	return int(math.Ceil(float64(f.ArrMin-f.DepMin)*more - 1e-9))
}

// controlled is the time that a program controls a flight at, in minutes
// into the day: its slot at the airport, or at the entry of the
// airspace. A ground stop and a regulation of the Network Manager control
// no such time.
func (r *Regulation) controlled(f world.Flight, wait int) int {
	if r.book == nil || (r.Kind != KindGDP && r.Kind != KindAFP && r.Kind != KindMIT) {
		return 0
	}
	return int(math.Round(r.book.eto(f))) + wait
}

// flowName is the name of an initiative: the location, a mark for the
// kind and the day, with a number when the day has the name already.
func (p *Plan) flowName(m *world.Manifest, ap, mark string) string {
	loc := ap
	if a, ok := p.geo(m).airports[ap]; ok && a.ICAO != "" {
		loc = a.ICAO
	}
	return p.regName(fmt.Sprintf("%s%s%02d", loc, mark, p.Day.Day()))
}

// arrivalName is the name of a regulation or a program for the arrivals
// of an airport: the location, the letter A, the day, and a letter for the
// part of the day in which it begins.
func (p *Plan) arrivalName(m *world.Manifest, ap string, start int) string {
	loc := ap
	if a, ok := p.geo(m).airports[ap]; ok && a.ICAO != "" {
		loc = a.ICAO
	}
	period := "M"
	switch {
	case start >= 21*60 || start < 5*60:
		period = "N"
	case start >= 12*60:
		period = "A"
	case start < 7*60:
		period = "E"
	}
	return p.regName(fmt.Sprintf("%sA%02d%s", loc, p.Day.Day(), period))
}

// normalArrivals is an airport's normal arrival rate: the busiest hour of
// its schedule.
func normalArrivals(arr []world.Flight) int {
	perHour := map[int]int{}
	for _, f := range arr {
		perHour[(f.ArrMin/60)%24]++
	}
	normal := 0
	for _, n := range perHour {
		normal = max(normal, n)
	}
	return normal
}

// called is the rate that the command centre calls: the rate that
// somebody gave, or the normal rate multiplied by the fraction that the
// weather leaves, rounded down. It is 1 at the least.
func called(fl Flow, normal int) int {
	if fl.Rate > 0 {
		return fl.Rate
	}
	return max(1, int(math.Floor(float64(normal)*fl.Factor)))
}

// terminal is what the command centre does about the arrivals of an
// airport of the United States from Start to End: nothing when the
// demand is not over the called rate, a ground delay program when it is,
// and a ground stop first when the weather comes with little warning.
func (p *Plan) terminal(m *world.Manifest, fl Flow, now int) {
	g := p.geo(m)
	geo := g.airports
	dest, ok := geo[fl.Airport]
	if !ok {
		return
	}
	var arr []world.Flight
	for _, f := range m.Flights {
		if f.To == fl.Airport {
			arr = append(arr, f)
		}
	}
	normal := normalArrivals(arr)
	if normal < FlowFloor {
		return
	}
	rate := called(fl, normal)
	// The demand: the flights that are to land in the weather.
	var due []int
	for _, f := range arr {
		pf := p.Flights[Key(f)]
		if pf == nil || p.released[Key(f)] || f.ArrMin < fl.Start || f.ArrMin >= fl.End {
			continue
		}
		due = append(due, f.ArrMin)
	}
	if !over(due, rate) {
		return
	}
	cause := atfm.NewCause(atfm.CauseWeather, 'A')
	if now >= 0 && fl.Start-now < GDPLead {
		// Little warning: a ground stop from the present, for the
		// departures that would land before it ends.
		from := max(now, 0)
		until := min(fl.End, from+GSPeriod)
		scope := Scope{DistanceNM: MilesPerMinute * (until - from)}
		p.groundStops(m, []GroundStop{{Airport: fl.Airport, Start: from, End: until, Scope: &scope, Wx: fl.Wx}}, now)
		if fl.End <= until {
			return
		}
	}
	p.gdp(m, fl, dest, arr, rate, normal, cause, now)
}

// gdp issues a ground delay program: see the head of this file.
func (p *Plan) gdp(m *world.Manifest, fl Flow, dest world.Airport, arr []world.Flight, rate, normal int, cause *atfm.Cause, now int) {
	g := p.geo(m)
	geo := g.airports
	book := newSlotBook(float64(fl.Start), 60.0/float64(normal), false)
	book.steps = []rateStep{{until: float64(fl.End), iv: 60.0 / float64(rate)}}
	book.exempt = map[string]bool{}
	sort.Slice(arr, func(i, j int) bool {
		if arr[i].ArrMin != arr[j].ArrMin {
			return arr[i].ArrMin < arr[j].ArrMin
		}
		return Key(arr[i]) < Key(arr[j])
	})
	// The flights that the program does not hold take their slots first: a
	// flight that has left, at the time at which it lands, and a flight
	// from outside the scope, at its own time.
	var held []world.Flight
	for _, f := range arr {
		key := Key(f)
		pf := p.Flights[key]
		if pf == nil || p.released[key] || f.ArrMin < fl.Start {
			continue
		}
		switch {
		case now >= 0 && f.DepMin+pf.DepDelay <= now:
			book.take(f, float64(f.ArrMin+pf.ArrDelay))
			book.frozen[key] = true
		case !fl.Scope.takes(g, geo[f.From], dest):
			book.take(f, float64(f.ArrMin))
			book.exempt[key] = true
		default:
			held = append(held, f)
		}
	}
	// Ration by schedule: each other flight takes the first free slot at or
	// after its scheduled arrival. The program ends with the first flight
	// after the weather that does not wait.
	end := fl.End
	var placed []world.Flight
	for _, f := range held {
		key := Key(f)
		k := book.bucket(float64(f.ArrMin))
		for book.taken[k] != "" {
			k++
		}
		d := book.wait(f, k, float64(f.ArrMin))
		if f.ArrMin >= fl.End && (d == 0 || book.timeOf(k) <= float64(f.ArrMin)) {
			break
		}
		at := book.take(f, float64(f.ArrMin))
		if d > 0 && at > float64(f.ArrMin) {
			book.delay[key] = d
			end = max(end, int(math.Ceil(at)))
		}
		placed = append(placed, f)
	}
	flights, minutes := book.counts()
	if flights == 0 {
		return
	}
	scope := fl.Scope
	reg := Regulation{Name: p.arrivalName(m, fl.Airport, fl.Start), Kind: KindGDP, Airport: fl.Airport, Start: fl.Start, End: end,
		Rate: rate, NormalRate: normal, Cause: cause, CauseText: cause.String(), Mode: ModeGDP, Scope: &scope, Wx: fl.Wx,
		Flights: flights, DelayMin: minutes, MaxDelay: book.longest(), Issued: now, book: book}
	// The rate of each hour of the program: the called rate in the
	// weather, and the normal rate after it.
	for at := fl.Start; at < end; at += 60 {
		if at < fl.End {
			reg.Rates = append(reg.Rates, rate)
		} else {
			reg.Rates = append(reg.Rates, normal)
		}
	}
	p.Regulations = append(p.Regulations, reg)
	p.Summary.Regulations++
	for _, f := range placed {
		if p.settle(f) {
			p.hold(f)
		}
	}
}

// airspace issues an airspace flow program: each flight that enters the
// area from Start to End has a slot at its entry.
func (p *Plan) airspace(m *world.Manifest, fl Flow, now int) {
	g := p.geo(m)
	geo := g.airports
	// The flights of the command centre that enter the area, each with the
	// minutes from its gate to its entry.
	type entry struct {
		f   world.Flight
		min int
	}
	var all []entry
	perHour := map[int]int{}
	for _, f := range m.Flights {
		from, to := geo[f.From], geo[f.To]
		if !Contiguous(from) || !Contiguous(to) {
			continue
		}
		at, ok := fl.Area.Cross(from, to)
		if !ok {
			continue
		}
		e := entry{f: f, min: int(math.Round(at * float64(f.ArrMin-f.DepMin)))}
		all = append(all, e)
		perHour[((f.DepMin+e.min)/60)%24]++
	}
	normal := 0
	for _, n := range perHour {
		normal = max(normal, n)
	}
	if normal < FlowFloor {
		return
	}
	rate := called(fl, normal)
	sort.Slice(all, func(i, j int) bool {
		if a, b := all[i].f.DepMin+all[i].min, all[j].f.DepMin+all[j].min; a != b {
			return a < b
		}
		return Key(all[i].f) < Key(all[j].f)
	})
	var due []int
	for _, e := range all {
		pf := p.Flights[Key(e.f)]
		if at := e.f.DepMin + e.min; pf != nil && !p.released[Key(e.f)] && at >= fl.Start && at < fl.End {
			due = append(due, at)
		}
	}
	if !over(due, rate) {
		return
	}
	book := newSlotBook(float64(fl.Start), 60.0/float64(normal), false)
	book.steps = []rateStep{{until: float64(fl.End), iv: 60.0 / float64(rate)}}
	book.exempt, book.entry, book.route = map[string]bool{}, map[string]int{}, map[string]int{}
	var held []entry
	for _, e := range all {
		f, key := e.f, Key(e.f)
		pf := p.Flights[key]
		at := f.DepMin + e.min
		if pf == nil || p.released[key] || at < fl.Start {
			continue
		}
		switch {
		case now >= 0 && f.DepMin+pf.DepDelay <= now:
			book.entry[key] = e.min
			book.take(f, float64(at+pf.DepDelay))
			book.frozen[key] = true
		case p.terminalHolds(key) > 0:
			// A ground delay program or a ground stop holds it. Its slot
			// there stands, and it enters the airspace when that gives.
			book.entry[key] = e.min
			book.take(f, float64(at+p.terminalHolds(key)))
			book.exempt[key] = true
		case !fl.Scope.takes(g, geo[f.From], geo[f.To]):
			book.entry[key] = e.min
			book.take(f, float64(at))
			book.exempt[key] = true
		default:
			held = append(held, e)
		}
	}
	end := fl.End
	var placed []world.Flight
	for _, e := range held {
		f, key := e.f, Key(e.f)
		book.entry[key] = e.min
		own := book.eto(f)
		k := book.bucket(own)
		for book.taken[k] != "" {
			k++
		}
		d := book.wait(f, k, own)
		if own >= float64(fl.End) && (d == 0 || book.timeOf(k) <= own) {
			delete(book.entry, key)
			break
		}
		at := book.take(f, own)
		if d > 0 && at > own {
			book.delay[key] = d
			end = max(end, int(math.Ceil(at)))
		}
		placed = append(placed, f)
	}
	flights, minutes := book.counts()
	if flights == 0 {
		return
	}
	name := fl.Name
	if name == "" {
		name = fmt.Sprintf("FCA%02d%d", p.Day.Day(), 1+p.count(KindAFP))
	}
	cause := atfm.NewCause(atfm.CauseWeather, 'E')
	scope, area := fl.Scope, fl.Area
	reg := Regulation{Name: p.regName(name), Kind: KindAFP, Start: fl.Start, End: end, Rate: rate, NormalRate: normal,
		Cause: cause, CauseText: cause.String(), Mode: ModeGDP, Scope: &scope, Area: &area, Wx: fl.Wx,
		Flights: flights, DelayMin: minutes, MaxDelay: book.longest(), Issued: now, book: book}
	for at := fl.Start; at < end; at += 60 {
		if at < fl.End {
			reg.Rates = append(reg.Rates, rate)
		} else {
			reg.Rates = append(reg.Rates, normal)
		}
	}
	p.Regulations = append(p.Regulations, reg)
	p.Summary.Regulations++
	for _, f := range placed {
		if p.settle(f) {
			p.hold(f)
		}
	}
}

// terminalHolds is the minutes for which a ground delay program or a
// ground stop holds a flight.
func (p *Plan) terminalHolds(key string) int {
	most := 0
	for i := range p.Regulations {
		r := &p.Regulations[i]
		if r.book != nil && (r.Kind == KindGDP || r.Kind == KindGS) {
			most = max(most, r.book.delay[key])
		}
	}
	return most
}

// count is the number of the day's initiatives of a kind.
func (p *Plan) count(kind string) int {
	n := 0
	for i := range p.Regulations {
		if p.Regulations[i].Kind == kind {
			n++
		}
	}
	return n
}

// leaves says an airport is one of the airports of a list, or is in one of
// its centres. An empty list takes each airport.
func leaves(g *geography, list []string, a world.Airport) bool {
	if len(list) == 0 {
		return true
	}
	c := g.centre(a)
	for _, x := range list {
		if x == a.IATA || x == c {
			return true
		}
	}
	return false
}

// reroute issues a required reroute: each flight of the command centre
// that is to leave from Start to End, and whose path enters the area,
// flies around it. A flight that begins or ends in the area is not
// taken: no route goes around.
func (p *Plan) reroute(m *world.Manifest, fl Flow, now int) {
	g := p.geo(m)
	geo := g.airports
	// A flight that waits on the ground in place of the route leaves when
	// the reroute ends.
	book := newSlotBook(float64(fl.End), 1.0/64, true)
	book.route = map[string]int{}
	var took []world.Flight
	for _, f := range m.Flights {
		key := Key(f)
		pf := p.Flights[key]
		from, to := geo[f.From], geo[f.To]
		if pf == nil || p.released[key] || pf.Cancelled || !Contiguous(from) || !Contiguous(to) || !leaves(g, fl.From, from) {
			continue
		}
		due := f.DepMin
		if now >= 0 {
			due += pf.DepDelay
		}
		if due < fl.Start || due >= fl.End || (now >= 0 && f.DepMin+pf.DepDelay <= now) {
			continue
		}
		// The path is no longer when it does not enter the area, and when
		// no route goes around.
		more, _ := fl.Area.Around(from, to)
		if more <= 0 {
			continue
		}
		book.flights[key] = f
		book.route[key] = max(1, aroundMin(f, more))
		took = append(took, f)
	}
	if len(took) == 0 {
		return
	}
	name := fl.Name
	if name == "" {
		name = fmt.Sprintf("RTE%02d%d", p.Day.Day(), 1+p.count(KindReroute))
	}
	cause := atfm.NewCause(atfm.CauseWeather, 'E')
	area := fl.Area
	flights, minutes := book.counts()
	reg := Regulation{Name: p.regName(name), Kind: KindReroute, Start: fl.Start, End: fl.End, Cause: cause, CauseText: cause.String(),
		Mode: ModeCASA, Area: &area, Wx: fl.Wx, From: append([]string(nil), fl.From...), Flights: flights, DelayMin: minutes, Issued: now, book: book}
	p.Regulations = append(p.Regulations, reg)
	p.Summary.Regulations++
	for _, f := range took {
		pf := p.Flights[Key(f)]
		pf.Route, pf.RouteName = book.route[Key(f)], reg.Name
		p.hold(f)
	}
}

// mit issues a miles-in-trail restriction: the flights of the scope that
// are to land at the airport from Start to End have slots Miles /
// MilesPerMinute minutes apart, in the order of their scheduled arrivals.
func (p *Plan) mit(m *world.Manifest, fl Flow, now int) {
	g := p.geo(m)
	geo := g.airports
	dest, ok := geo[fl.Airport]
	if !ok || dest.Country != unitedStates || fl.Miles <= 0 {
		return
	}
	var arr []world.Flight
	for _, f := range m.Flights {
		if f.To == fl.Airport && f.ArrMin >= fl.Start && f.ArrMin < fl.End && fl.Scope.takes(g, geo[f.From], dest) && leaves(g, fl.From, geo[f.From]) {
			arr = append(arr, f)
		}
	}
	sort.Slice(arr, func(i, j int) bool {
		if arr[i].ArrMin != arr[j].ArrMin {
			return arr[i].ArrMin < arr[j].ArrMin
		}
		return Key(arr[i]) < Key(arr[j])
	})
	book := newSlotBook(float64(fl.Start), float64(fl.Miles)/MilesPerMinute, false)
	var held []world.Flight
	for _, f := range arr {
		key := Key(f)
		pf := p.Flights[key]
		if pf == nil || p.released[key] {
			continue
		}
		if now >= 0 && f.DepMin+pf.DepDelay <= now {
			book.take(f, float64(f.ArrMin+pf.ArrDelay))
			book.frozen[key] = true
			continue
		}
		held = append(held, f)
	}
	for _, f := range held {
		at := book.take(f, float64(f.ArrMin))
		if d := book.wait(f, book.slot[Key(f)], float64(f.ArrMin)); d > 0 && at > float64(f.ArrMin) {
			book.delay[Key(f)] = d
		}
	}
	flights, minutes := book.counts()
	if flights == 0 {
		return
	}
	cause := atfm.NewCause(atfm.CauseATCCapacity, 'E')
	scope := fl.Scope
	reg := Regulation{Name: p.flowName(m, fl.Airport, "MIT"), Kind: KindMIT, Airport: fl.Airport, Start: fl.Start, End: fl.End,
		Cause: cause, CauseText: cause.String(), Mode: ModeCASA, Scope: &scope, Miles: fl.Miles, From: append([]string(nil), fl.From...),
		Flights: flights, DelayMin: minutes, MaxDelay: book.longest(), Issued: now, book: book}
	p.Regulations = append(p.Regulations, reg)
	p.Summary.Regulations++
	for _, f := range held {
		if p.settle(f) {
			p.hold(f)
		}
	}
}

// flows issues each initiative of a list.
func (p *Plan) flows(m *world.Manifest, list []Flow, now int) {
	for _, fl := range list {
		switch fl.Kind {
		case KindGDP:
			if a, ok := p.geo(m).airports[fl.Airport]; ok && a.Country == unitedStates {
				p.terminal(m, fl, now)
			}
		case KindAFP:
			p.airspace(m, fl, now)
		case KindReroute:
			p.reroute(m, fl, now)
		case KindMIT:
			p.mit(m, fl, now)
		}
	}
	p.recount()
}

// Flows adds initiatives of the command centre to a day that is running,
// as Inject adds weather: the flights that they hold wait, and each line
// that they touch is worked again. now is the minute of the day. It
// returns the flights whose fate changed.
func (p *Plan) Flows(m *world.Manifest, list []Flow, now int) []world.Flight {
	if p == nil {
		return nil
	}
	return p.change(m, now, func() { p.flows(m, list, now) })
}

// change makes a change to the slots of the day under the lock, works
// each line that the change touches again, and then the airports. It
// returns the flights whose fate changed.
func (p *Plan) change(m *world.Manifest, now int, do func()) []world.Flight {
	p.mu.Lock()
	before := map[string]Flight{}
	for k, pf := range p.Flights {
		before[k] = *pf
	}
	do()
	touched := map[string]world.Flight{}
	for _, f := range m.Flights {
		b, ok := before[Key(f)]
		if pf := p.Flights[Key(f)]; ok && f.Tail != "" && (b.ATFM != pf.ATFM || b.DepDelay != pf.DepDelay || b.AirHold != pf.AirHold || p.landsLater(f, b, pf)) {
			touched[f.Carrier+"/"+f.Tail] = f
		}
	}
	p.mu.Unlock()
	keys := make([]string, 0, len(touched))
	for k := range touched {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		f := touched[k]
		p.Replan(m, f.Carrier, f.Tail, now)
	}
	// The airports are worked again. Weather changes the rate of the
	// runways under it, and a flight that waits is at its gate longer.
	p.mu.Lock()
	p.surface(m, now)
	p.mu.Unlock()
	var changed []world.Flight
	p.mu.RLock()
	for _, f := range m.Flights {
		b, ok := before[Key(f)]
		pf := p.Flights[Key(f)]
		if ok && pf != nil && (b.DepDelay != pf.DepDelay || b.ArrDelay != pf.ArrDelay || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve) {
			changed = append(changed, f)
		}
	}
	p.mu.RUnlock()
	return changed
}

// The errors of a substitution.
var (
	// ErrNoProgram says the 2 flights are in no program together.
	ErrNoProgram = errors.New("the 2 flights are in no ground delay program or airspace flow program together")
	// ErrNotOwn says the 2 flights are of 2 carriers.
	ErrNotOwn = errors.New("the 2 flights are not of 1 carrier")
)

// CannotUseError says a flight cannot be at the airport or the airspace
// by the time of the slot that a substitution gives it.
type CannotUseError struct {
	Flight   string
	Slot     int
	Earliest int
}

func (e *CannotUseError) Error() string {
	return fmt.Sprintf("%s cannot use the slot of %s: it is there at %s at the earliest", e.Flight, clock(e.Slot), clock(e.Earliest))
}

// RefusedError says the plan does not make an exchange of 2 slots. The
// flight that takes the later slot leaves later, and the legs of its
// aircraft and of its crew after it. With the lines of the 2 flights
// worked again, the plan cancels a flight that it did not cancel before,
// or a reserve crew flies a flight that its own crew flew before.
type RefusedError struct {
	// Flight is the first flight that the exchange harms. Reserve says a
	// reserve crew flies it, and Reason is the plan's reason when the plan
	// cancels it. Count is the flights that are harmed.
	Flight  string
	Reserve bool
	Reason  string
	Count   int
}

func (e *RefusedError) Error() string {
	what := fmt.Sprintf("the plan cancels %s (%s)", e.Flight, e.Reason)
	if e.Reserve {
		what = e.Flight + " needs a reserve crew"
	}
	more := ""
	if e.Count > 1 {
		more = fmt.Sprintf(", and harms %d more flights", e.Count-1)
	}
	return "the exchange is not made: with it " + what + more
}

func clock(min int) string {
	min = ((min % 1440) + 1440) % 1440
	return fmt.Sprintf("%02d%02d", min/60, min%60)
}

// substitutable is the program in which 2 flights of 1 carrier can
// exchange their slots: a ground delay program or an airspace flow
// program that holds both.
func (p *Plan) substitutable(a, b world.Flight) (*Regulation, error) {
	if a.Carrier != b.Carrier {
		return nil, ErrNotOwn
	}
	for i := range p.Regulations {
		r := &p.Regulations[i]
		if r.book == nil || (r.Kind != KindGDP && r.Kind != KindAFP) {
			continue
		}
		_, ina := r.book.slot[Key(a)]
		_, inb := r.book.slot[Key(b)]
		if ina && inb {
			return r, nil
		}
	}
	return nil, ErrNoProgram
}

// free says a flight's slot in a book can be given to another flight: the
// flight has not left, is not cancelled, and the program holds it.
func (p *Plan) free(b *slotBook, f world.Flight, now int) bool {
	key := Key(f)
	pf := p.Flights[key]
	return pf != nil && !pf.Cancelled && !b.exempt[key] && !gone(f, pf, now)
}

// exchange gives 2 flights each other's slots in a book. The caller has
// checked that each can use its new slot.
func (p *Plan) exchange(b *slotBook, x, y world.Flight, now int) {
	kx, ky := b.slot[Key(x)], b.slot[Key(y)]
	b.slot[Key(x)], b.slot[Key(y)] = ky, kx
	b.taken[kx], b.taken[ky] = Key(y), Key(x)
	for _, f := range []world.Flight{x, y} {
		key := Key(f)
		if d := b.wait(f, b.slot[key], p.earliest(b, f, now)); d > 0 {
			b.delay[key] = d
		} else {
			delete(b.delay, key)
		}
	}
}

// usable says a flight can use slot k of a book: it can be at the point
// by the end of the slot.
func (p *Plan) usable(b *slotBook, f world.Flight, k, now int) bool {
	return b.bucket(p.earliest(b, f, now)) <= k
}

// Substitute exchanges the slots of 2 flights of 1 carrier in the program
// that holds both. The flight that takes the earlier slot must be able to
// use it: it cannot be at the airport before its own time, and it needs
// ImproveNotice minutes before its new time off the gate. The lines of
// the 2 flights are worked again. When the plan then cancels a flight
// that it did not cancel before, or has a reserve crew fly a flight, the
// exchange is taken back and the error is a RefusedError. A carrier that
// wants a slot for a flight at that price cancels a flight itself and
// names the flight that takes its slot (Heir).
//
// The airports are not worked for the trial. They are worked when the day
// next works them, and the queues for the pads, the runways and the gates
// then move: see "What flow management costs a day" in docs/noc.md.
// Substitute returns the 2 flights with the fate that each had.
func (p *Plan) Substitute(m *world.Manifest, a, b world.Flight, now int) ([]Change, error) {
	if p == nil {
		return nil, ErrNoProgram
	}
	p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.substitutable(a, b)
	if err != nil {
		return nil, err
	}
	book := r.book
	for _, f := range []world.Flight{a, b} {
		if !p.free(book, f, now) {
			return nil, fmt.Errorf("%s%s has left, is cancelled or is not held by %s", f.Carrier, shortNumber(f.Number), r.Name)
		}
	}
	early, late := a, b
	if book.slot[Key(early)] > book.slot[Key(late)] {
		early, late = late, early
	}
	if k := book.slot[Key(early)]; !p.usable(book, late, k, now) {
		return nil, &CannotUseError{Flight: late.Carrier + shortNumber(late.Number), Slot: int(book.timeOf(k)), Earliest: int(math.Ceil(p.earliest(book, late, now)))}
	}
	was := []Change{{Flight: a, Was: *p.Flights[Key(a)]}, {Flight: b, Was: *p.Flights[Key(b)]}}
	// The slots and the waits as they are, for an exchange that is taken
	// back.
	type place struct {
		slot, delay int
		waits       bool
	}
	had := map[string]place{}
	for _, f := range []world.Flight{a, b} {
		d, waits := book.delay[Key(f)]
		had[Key(f)] = place{book.slot[Key(f)], d, waits}
	}
	p.exchange(book, a, b, now)
	p.resettle([]world.Flight{a, b})
	// The lines of the 2 flights are worked again. The airports are
	// worked when the day next works them (Surface): the plan is marked.
	harmed := p.reworkTails(m, was, now)
	if len(harmed) == 0 {
		return was, nil
	}
	e := harmed[0]
	e.Count = len(harmed)
	for _, f := range []world.Flight{a, b} {
		key := Key(f)
		h := had[key]
		book.slot[key], book.taken[h.slot] = h.slot, key
		if delete(book.delay, key); h.waits {
			book.delay[key] = h.delay
		}
	}
	p.resettle([]world.Flight{a, b})
	p.reworkTails(m, was, now)
	return nil, &e
}

// reworkTails works the lines of some flights again, and returns the
// flights that the plan then cancels and did not cancel before, and
// those that a reserve crew then flies. The caller holds the lock.
func (p *Plan) reworkTails(m *world.Manifest, changes []Change, now int) []RefusedError {
	var harmed []RefusedError
	for _, c := range changes {
		// A flight with no aircraft is of no line, and the work of no line
		// changes nothing.
		lk := lineKey(c.Flight.Carrier, c.Flight.Tail)
		changed, before := p.reworkWas(m, p.group(lk), now)
		for _, f := range changed {
			pf, b := p.Flights[Key(f)], before[Key(f)]
			e := RefusedError{Flight: f.Carrier + shortNumber(f.Number)}
			switch {
			case b.Cancelled:
				// The plan cancelled it before the exchange.
				continue
			case pf.Cancelled:
				e.Reason = pf.Reason
			case pf.Reserve && !b.Reserve:
				e.Reserve = true
			default:
				continue
			}
			harmed = append(harmed, e)
		}
	}
	return harmed
}

// resettle works out the fate of flights whose slots changed, later or
// sooner, and brings the tallies into line. A leg of a line is worked
// again by the caller. Called under the lock.
func (p *Plan) resettle(flights []world.Flight) {
	for _, f := range flights {
		pf := p.Flights[Key(f)]
		if pf == nil {
			continue
		}
		p.settle(f)
		if f.Tail == "" {
			pf.DepDelay, pf.ArrDelay = p.standing(f, pf)
		}
	}
	p.recount()
	p.dirty = true
}

// Heir names the flight that takes the slot of another flight of its
// carrier when that flight does not fly. The carrier says it before it
// cancels the flight. When the cancellation is announced the heir takes
// the slot, if it can use it, and compression then fills the slot that
// the heir leaves.
func (p *Plan) Heir(of, heir world.Flight, now int) error {
	if p == nil {
		return ErrNoProgram
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.substitutable(of, heir)
	if err != nil {
		return err
	}
	book := r.book
	if !p.free(book, heir, now) {
		return fmt.Errorf("%s%s has left, is cancelled or is not held by %s", heir.Carrier, shortNumber(heir.Number), r.Name)
	}
	k := book.slot[Key(of)]
	if book.slot[Key(heir)] <= k {
		return fmt.Errorf("%s%s has an earlier slot than %s%s in %s", heir.Carrier, shortNumber(heir.Number), of.Carrier, shortNumber(of.Number), r.Name)
	}
	if !p.usable(book, heir, k, now) {
		return &CannotUseError{Flight: heir.Carrier + shortNumber(heir.Number), Slot: int(book.timeOf(k)), Earliest: int(math.Ceil(p.earliest(book, heir, now)))}
	}
	if book.heir == nil {
		book.heir = map[string]string{}
	}
	book.heir[Key(of)] = Key(heir)
	return nil
}

// inherit moves the flight that a carrier named into slot k, which the
// flight of the key gave back. The slot that the heir leaves is then
// open. It returns the heir when it moved.
func (p *Plan) inherit(b *slotBook, of string, k, now int) []world.Flight {
	heir, ok := b.heir[of]
	if !ok {
		return nil
	}
	delete(b.heir, of)
	f, held := b.flights[heir]
	old, has := b.slot[heir]
	if !held || !has || old <= k || b.taken[k] != "" || !p.free(b, f, now) || !p.usable(b, f, k, now) {
		return nil
	}
	delete(b.taken, old)
	b.taken[k], b.slot[heir] = heir, k
	if d := b.wait(f, k, p.earliest(b, f, now)); d > 0 {
		b.delay[heir] = min(b.delay[heir], d)
	} else {
		delete(b.delay, heir)
	}
	for i, s := range b.open {
		if s == k {
			b.open[i] = old
		}
	}
	return []world.Flight{f}
}

// Sub is a substitution that the desk's rule finds or makes: the 2
// flights, and the minutes that each waits before and after.
type Sub struct {
	Program  string
	Up, Down world.Flight
	// UpWas and UpNow are the wait of the flight that takes the earlier
	// slot, and DownWas and DownNow that of the flight that takes the
	// later one.
	UpWas, UpNow, DownWas, DownNow int
	// Gain is the weighted minutes that the substitution saves.
	Gain int
}

// gain is the weighted minutes that the exchange of 2 flights' slots
// saves, and false when the flight with the later slot cannot use the
// earlier one.
func (p *Plan) gain(r *Regulation, x, y world.Flight, weight func(world.Flight) int, now int) (Sub, bool) {
	b := r.book
	if b.slot[Key(x)] > b.slot[Key(y)] {
		x, y = y, x
	}
	kx, ky := b.slot[Key(x)], b.slot[Key(y)]
	if kx == ky || !p.usable(b, y, kx, now) {
		return Sub{}, false
	}
	s := Sub{Program: r.Name, Up: y, Down: x, UpWas: b.delay[Key(y)], DownWas: b.delay[Key(x)],
		UpNow: b.wait(y, kx, p.earliest(b, y, now)), DownNow: b.wait(x, ky, p.earliest(b, x, now))}
	s.Gain = weight(y)*(s.UpWas-s.UpNow) + weight(x)*(s.DownWas-s.DownNow)
	return s, true
}

// BestSub is the substitution that saves a flight's carrier the most
// weighted minutes: the exchange of the flight's slot with the slot of
// another flight of the carrier in the same program. weight is what a
// minute of a flight's wait costs, the passengers of the flight for one.
// It says false when no exchange saves any.
func (p *Plan) BestSub(m *world.Manifest, f world.Flight, weight func(world.Flight) int, now int) (Sub, bool) {
	if p == nil {
		return Sub{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var best Sub
	found := false
	for i := range p.Regulations {
		r := &p.Regulations[i]
		if r.book == nil || (r.Kind != KindGDP && r.Kind != KindAFP) {
			continue
		}
		if _, in := r.book.slot[Key(f)]; !in || !p.free(r.book, f, now) {
			continue
		}
		for _, g := range r.book.held() {
			if g.Carrier != f.Carrier || Key(g) == Key(f) || !p.free(r.book, g, now) {
				continue
			}
			s, ok := p.gain(r, f, g, weight, now)
			if !ok || s.Gain <= 0 {
				continue
			}
			// Of 2 exchanges that save the same, the first stands: the one
			// with the flight that is due first.
			if !found || s.Gain > best.Gain {
				best, found = s, true
			}
		}
	}
	return best, found
}

// Answer is a carrier's answer to a route around an airspace for 1 of
// its flights. RouteAround is to fly the route. For a flight in an
// airspace flow program it takes the flight out of the program: the
// flight gives its slot back and flies longer. RouteGround is to wait on
// the ground. For a flight of a required reroute the flight then leaves
// when the reroute ends. For a flight that was routed out of an airspace
// flow program it takes the first free slot of the program again. It
// returns the flights whose fate changed.
func (p *Plan) Answer(m *world.Manifest, f world.Flight, choice string, now int) ([]world.Flight, error) {
	if p == nil {
		return nil, ErrNoProgram
	}
	if choice != RouteAround && choice != RouteGround {
		return nil, fmt.Errorf("the answer to a route is %s or %s", RouteAround, RouteGround)
	}
	key := Key(f)
	p.mu.Lock()
	pf := p.Flights[key]
	if pf == nil || pf.Cancelled || gone(f, pf, now) {
		p.mu.Unlock()
		return nil, fmt.Errorf("%s%s has left or is cancelled", f.Carrier, shortNumber(f.Number))
	}
	geo := p.geo(m).airports
	var r *Regulation
	for i := range p.Regulations {
		x := &p.Regulations[i]
		if x.book == nil || (x.Kind != KindAFP && x.Kind != KindReroute) {
			continue
		}
		if _, held := x.book.flights[key]; held {
			r = x
			break
		}
	}
	if r == nil {
		p.mu.Unlock()
		return nil, fmt.Errorf("%s%s is in no airspace flow program and no reroute", f.Carrier, shortNumber(f.Number))
	}
	b := r.book
	// The fate of each flight of the program before the answer: the
	// flights behind this one can move up.
	before := map[string]Flight{}
	for k := range b.flights {
		if x := p.Flights[k]; x != nil {
			before[k] = *x
		}
	}
	_, slotted := b.slot[key]
	switch {
	case choice == RouteGround && slotted:
		// It waits on the ground already, and keeps its slot. A flight
		// with a slot flies no route around the airspace.
		p.mu.Unlock()
		return nil, nil
	case choice == RouteAround:
		more, ok := r.Area.Around(geo[f.From], geo[f.To])
		if !ok {
			p.mu.Unlock()
			return nil, fmt.Errorf("no route goes around %s for %s%s: it begins or ends in the airspace", r.Name, f.Carrier, shortNumber(f.Number))
		}
		if slotted {
			k := b.slot[key]
			delete(b.slot, key)
			delete(b.taken, k)
			delete(b.delay, key)
			if r.Kind == KindAFP {
				b.open = append(b.open, k)
				p.fill(r, now)
			}
		}
		b.route[key] = max(1, aroundMin(f, more))
		pf.Route, pf.RouteName = b.route[key], r.Name
	default:
		delete(b.route, key)
		pf.Route, pf.RouteName = 0, ""
		own := p.earliest(b, f, now)
		at := b.take(f, own)
		if d := int(math.Round(at - b.eto(f))); d > 0 {
			b.delay[key] = d
		}
	}
	pf.RouteChoice = choice
	// Each flight of the program whose slot or route is another has its
	// fate worked out again, and its line is worked again.
	var changed []world.Flight
	var was []Change
	keys := make([]string, 0, len(before))
	for k := range before {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g, x, cur := b.flights[k], before[k], p.Flights[k]
		p.settle(g)
		if cur.ATFM == x.ATFM && cur.Route == x.Route && cur.Regulation == x.Regulation {
			continue
		}
		if g.Tail == "" {
			cur.DepDelay, cur.ArrDelay = p.standing(g, cur)
		}
		changed = append(changed, g)
		was = append(was, Change{Flight: g, Was: x})
	}
	p.recount()
	p.dirty = true
	p.mu.Unlock()
	p.replanTails(m, was, now)
	return changed, nil
}

// RouteOffer is what a carrier chooses between for a flight that a
// required reroute or an airspace flow program takes.
type RouteOffer struct {
	Program string
	Kind    string
	// Around is the minutes of flying that the route adds, and Ground the
	// minutes that the flight waits on the ground if it does not fly the
	// route. CanAround says a route goes around the airspace.
	Around, Ground int
	CanAround      bool
	// Now is the answer that the flight has: RouteAround or RouteGround.
	Now string
}

// Offer is the choice of a flight that a required reroute or an airspace
// flow program takes, and false for a flight that neither takes.
func (p *Plan) Offer(m *world.Manifest, f world.Flight, now int) (RouteOffer, bool) {
	if p == nil {
		return RouteOffer{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	key := Key(f)
	pf := p.Flights[key]
	if pf == nil {
		return RouteOffer{}, false
	}
	g := p.geo(m)
	geo := g.airports
	for i := range p.Regulations {
		r := &p.Regulations[i]
		b := r.book
		if b == nil || (r.Kind != KindAFP && r.Kind != KindReroute) {
			continue
		}
		if _, held := b.flights[key]; !held || b.frozen[key] || b.exempt[key] {
			continue
		}
		o := RouteOffer{Program: r.Name, Kind: r.Kind, Now: RouteGround}
		if more, ok := r.Area.Around(geo[f.From], geo[f.To]); ok {
			o.Around, o.CanAround = max(1, aroundMin(f, more)), true
		}
		switch {
		case b.route[key] > 0:
			o.Now = RouteAround
			// The wait that the flight would have on the ground.
			if r.Kind == KindReroute {
				o.Ground = max(0, r.End-f.DepMin)
			} else {
				k := b.bucket(p.earliest(b, f, now))
				for b.taken[k] != "" {
					k++
				}
				o.Ground = b.wait(f, k, p.earliest(b, f, now))
			}
		default:
			o.Ground = b.delay[key]
		}
		return o, true
	}
	return RouteOffer{}, false
}

// ProgramFlight is one flight of a carrier in an initiative.
type ProgramFlight struct {
	Flight world.Flight
	// Slot is the time of the flight's slot, and Wait the minutes that the
	// initiative holds it. Both are 0 for a flight that flies a route
	// around the airspace: Route is then the minutes that the route adds.
	Slot, Wait, Route int
	// Exempt says the initiative does not hold the flight, and Left that
	// the flight has left.
	Exempt, Left bool
	// Owner is the carrier that the slot belongs to.
	Owner string
}

// Program is an initiative with the flights of a carrier in it.
type Program struct {
	Regulation
	Mine []ProgramFlight
}

// Programs is the day's initiatives of the command centre that have
// flights of a carrier, each with those flights in the order of their
// slots. An empty carrier is each carrier.
func (p *Plan) Programs(carrier string, now int) []Program {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []Program
	for i := range p.Regulations {
		r := p.Regulations[i]
		b := r.book
		if b == nil || r.Kind == "" {
			continue
		}
		pr := Program{Regulation: r}
		for key, f := range b.flights {
			if carrier != "" && f.Carrier != carrier {
				continue
			}
			pf := p.Flights[key]
			k, slotted := b.slot[key]
			if pf == nil || (!slotted && b.route[key] == 0) {
				continue
			}
			row := ProgramFlight{Flight: f, Wait: b.delay[key], Route: b.route[key], Exempt: b.exempt[key] || b.frozen[key], Left: gone(f, pf, now)}
			if slotted {
				row.Slot, row.Owner = int(math.Round(math.Max(b.timeOf(k), b.eto(f)))), b.owner[k]
				if row.Wait > 0 {
					row.Slot = int(math.Round(b.eto(f))) + row.Wait
				}
			}
			pr.Mine = append(pr.Mine, row)
		}
		if len(pr.Mine) == 0 {
			continue
		}
		sort.Slice(pr.Mine, func(x, y int) bool {
			a, c := pr.Mine[x], pr.Mine[y]
			if a.Slot != c.Slot {
				return a.Slot < c.Slot
			}
			return Key(a.Flight) < Key(c.Flight)
		})
		pr.Regulation.book = nil
		out = append(out, pr)
	}
	return out
}
