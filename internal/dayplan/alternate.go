package dayplan

// The alternate of a flight, and the flight that goes to it.
//
// The world's dispatch desk releases each flight before it leaves
// (internal/dispatch, internal/sim/dispatch.go). The plan has 3 parts of
// that: the airport that a release names as the alternate, the weather
// that the rules read at a destination, and what a flight in the air does
// when its destination takes no landing. Each rule here is the world's
// own.
//
// The alternate is the nearest airport to the destination, by the great
// circle, that passes each of these at the minute of the landing.
//
//   - The schedule has departures from it.
//   - It is suitable for the type: the schedule has a flight there of an
//     aircraft of the same body or of a larger one. The bodies are, from
//     the smallest, the turboprop, the regional jet, the narrow-body and
//     the wide-body.
//   - No night rule closes it to a landing.
//   - It takes landings: it is not closed and its weather is not under the
//     limits.
//   - No weather system is over it. 14 CFR 121.625 asks for weather at an
//     alternate at or above minima that a carrier's operations
//     specifications give, and the world has no such minima.
//
// A weather system has a factor, which is the share of an airport's
// arrival rate that it leaves. The world has no ceiling and no
// visibility, so it reads them from the factor: Ceiling and Visibility. A
// system of the world's own day has a factor of 0.50 to 0.75, which is a
// ceiling of 1,000 to 1,500 feet: under the 2,000 feet with which each of
// the rules requires an alternate. A system with a factor under 0.10 is
// under the limits of a landing: its ceiling is under MinCeiling, and its
// visibility is under MinVisibility at the same factor. The airports
// under it take no landing while it lasts. A closure takes none either.
//
// A flight in the air to an airport that takes no landing at its time
// holds there on the fuel that its release gave it (Flight.CanHold). When
// the airport takes landings again within that time, the flight lands
// then. When it does not, the flight holds for all of that time and flies
// to its alternate. A flight that was not released, or whose alternate
// takes no landing either, goes to the nearest airport that passes the
// rules above. The flight lands later by the minutes of the hold and of
// the flight to the alternate (Flight.AirHold), and its aircraft, its crew
// and its passengers are where it landed, as for a flight that a night
// rule sends to another airport (surface.go).

import (
	"math"
	"sort"
	"sync"
	"time"

	"github.com/adamf/wholesky/internal/airport"
	"github.com/adamf/wholesky/internal/refdata"
	"github.com/adamf/wholesky/internal/world"
)

// The world's own numbers for the weather that the rules read.
const (
	// CeilingFt and VisibilityM are the ceiling in feet and the visibility
	// in metres under a weather system with a factor of 1. A system with a
	// smaller factor has that share of each.
	CeilingFt   = 2000
	VisibilityM = 8000
	// MinCeiling is the limit of a landing: an airport with a lower ceiling
	// takes none. MinVisibility is the visibility at the factor that has
	// that ceiling.
	MinCeiling    = 200
	MinVisibility = 800
	// ClearVisibility is the visibility with no weather system.
	ClearVisibility = 9999
	// nearKept is the nearest airports that the plan keeps for each
	// destination and body.
	nearKept = 16
)

// Ceiling is the ceiling in feet under a weather system with a factor.
func Ceiling(factor float64) int { return int(math.Round(CeilingFt * factor)) }

// Visibility is the visibility in metres under a weather system with a
// factor.
func Visibility(factor float64) int { return int(math.Round(VisibilityM * factor)) }

// UnderLimits says the weather of a system with a factor is under the
// limits of a landing.
func UnderLimits(factor float64) bool { return Ceiling(factor) < MinCeiling }

// The reasons for which an airport takes no landing.
const (
	ShutClosed  = "closed"
	ShutWeather = "weather"
)

// Shut is a time in which an airport takes no landing: from Start to End,
// in minutes of the day. Why is ShutClosed or ShutWeather.
type Shut struct {
	Airport string `json:"airport"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Why     string `json:"why"`
}

// Sky is the weather at an airport for a time: the ceiling in feet and
// the visibility in metres, from Start to End in minutes of the day.
type Sky struct {
	Start, End          int
	Ceiling, Visibility int
}

// alternates is the airports of a schedule as the choice of an alternate
// reads them.
type alternates struct {
	of    *world.Manifest
	where map[string]world.Airport
	// size is the largest body that the schedule has at an airport, and
	// deps its departures of a day.
	size, deps map[string]int
	night      map[string]nightRule
	mu         sync.Mutex
	near       map[string][]near
}

// near is an airport and its distance from another.
type near struct {
	iata string
	km   float64
}

// bodyRank is the size of an aircraft type: 0 for a turboprop, 1 for a
// regional jet, 2 for a narrow-body and 3 for a wide-body. A type that
// the table does not have is a narrow-body.
func bodyRank(equipment string) int {
	a, ok := refdata.AircraftType(equipment)
	if !ok {
		return 2
	}
	switch a.Body {
	case "T":
		return 0
	case "R":
		return 1
	case "W":
		return 3
	}
	return 2
}

// alternatesOf is the airports of a schedule. The caller holds the lock.
func (p *Plan) alternatesOf(m *world.Manifest) *alternates {
	if p.alts != nil && p.alts.of == m {
		return p.alts
	}
	a := &alternates{of: m, where: map[string]world.Airport{}, size: map[string]int{}, deps: map[string]int{},
		night: map[string]nightRule{}, near: map[string][]near{}}
	for _, ap := range m.Airports {
		a.where[ap.IATA] = ap
		if c, ok := airport.CurfewOf(ap.IATA); ok && ap.TZ != "" {
			if loc, err := time.LoadLocation(ap.TZ); err == nil {
				a.night[ap.IATA] = nightRule{Curfew: c, loc: loc}
			}
		}
	}
	for _, f := range m.Flights {
		a.deps[f.From]++
		rank := bodyRank(f.Equipment)
		a.size[f.From], a.size[f.To] = max(a.size[f.From], rank), max(a.size[f.To], rank)
	}
	p.alts = a
	return a
}

// nearest is the airports that are suitable for a body, the nearest to an
// airport first. With all false it is the nearKept nearest, which the
// plan keeps.
func (a *alternates) nearest(to string, rank int, all bool) []near {
	key := to + "/" + string(rune('0'+rank))
	if !all {
		a.mu.Lock()
		list, ok := a.near[key]
		a.mu.Unlock()
		if ok {
			return list
		}
	}
	from, ok := a.where[to]
	if !ok {
		return nil
	}
	var list []near
	for iata, ap := range a.where {
		if iata == to || a.deps[iata] == 0 || a.size[iata] < rank {
			continue
		}
		list = append(list, near{iata, distKM(from.Lat, from.Lon, ap.Lat, ap.Lon)})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].km != list[j].km {
			return list[i].km < list[j].km
		}
		return list[i].iata < list[j].iata
	})
	if all {
		return list
	}
	list = append([]near(nil), list[:min(len(list), nearKept)]...)
	a.mu.Lock()
	a.near[key] = list
	a.mu.Unlock()
	return list
}

// takes says an airport takes a landing at a minute of the day: no night
// rule closes it, it is not closed, and no weather system is over it. The
// caller holds the lock.
func (p *Plan) takes(a *alternates, iata string, minute int) bool {
	if r, ok := a.night[iata]; ok {
		if shut, _ := r.Closed(p.Day.Add(time.Duration(minute)*time.Minute).In(r.loc), false, true); shut {
			return false
		}
	}
	for _, s := range p.shut {
		if s.Airport == iata && minute >= s.Start && minute < s.End {
			return false
		}
	}
	for _, c := range p.Weather {
		if minute < c.Start || minute >= c.End {
			continue
		}
		for _, under := range c.Airports {
			if under == iata {
				return false
			}
		}
	}
	return true
}

// alternate is the alternate for a landing at an airport at a minute of
// the day, for an aircraft of a type, and its distance in kilometres. It
// is "" when the schedule has none. The caller holds the lock.
func (p *Plan) alternate(m *world.Manifest, to, equipment string, minute int) (string, int) {
	a := p.alternatesOf(m)
	rank := bodyRank(equipment)
	for _, all := range []bool{false, true} {
		for _, n := range a.nearest(to, rank, all) {
			if p.takes(a, n.iata, minute) {
				return n.iata, int(math.Round(n.km))
			}
		}
	}
	return "", 0
}

// Alternate is the alternate of a flight as the day now has it: the
// nearest airport to its destination that is open at the minute of its
// landing and suitable for its type, and the kilometres to it from the
// destination. It is "" when the schedule has none.
func (p *Plan) Alternate(m *world.Manifest, f world.Flight) (iata string, km int) {
	if p == nil {
		return "", 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	land := f.ArrMin
	if pf := p.Flights[Key(f)]; pf != nil {
		land += pf.ArrDelay
	}
	return p.alternate(m, f.To, f.Equipment, land)
}

// Departures is the departures of a day from an airport of the schedule.
func (p *Plan) Departures(m *world.Manifest, iata string) int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.alternatesOf(m).deps[iata]
}

// Forecast is the weather at an airport as the day now has it: a Sky for
// each weather system over the airport and for each time in which the
// airport is closed. A time with no Sky has no ceiling and a visibility
// of ClearVisibility.
func (p *Plan) Forecast(iata string) []Sky {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []Sky
	for _, c := range p.Weather {
		for _, under := range c.Airports {
			if under == iata {
				out = append(out, Sky{Start: c.Start, End: c.End, Ceiling: Ceiling(c.Factor), Visibility: Visibility(c.Factor)})
				break
			}
		}
	}
	for _, s := range p.shut {
		if s.Airport == iata && s.Why == ShutClosed {
			out = append(out, Sky{Start: s.Start, End: s.End})
		}
	}
	return out
}

// Shuts is the times of the day in which an airport takes no landing.
func (p *Plan) Shuts() []Shut {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]Shut(nil), p.shut...)
}

// ShutFor is the minutes from a minute of the day until an airport takes
// landings again: 0 when it takes them at that minute.
func (p *Plan) ShutFor(iata string, minute int) int {
	if p == nil {
		return 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.shutFor(iata, minute)
}

func (p *Plan) shutFor(iata string, minute int) int {
	until := minute
	// A time can begin when another ends: the airport opens at the end of
	// the last of them.
	for again := true; again; {
		again = false
		for _, s := range p.shut {
			if s.Airport == iata && until >= s.Start && until < s.End {
				until, again = s.End, true
			}
		}
	}
	return until - minute
}

// Released gives the plan what the release of a flight says of its fuel
// and its alternate: the alternate, the minutes of the flight to it from
// the destination, and the minutes that the flight can hold at its
// destination before it must leave for the alternate. A flight in the air
// whose destination takes no landing acts on them.
func (p *Plan) Released(f world.Flight, alternate string, altMin, canHold int) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if pf := p.Flights[Key(f)]; pf != nil {
		pf.Alternate, pf.AltMin, pf.CanHold = alternate, altMin, canHold
	}
}

// flyMinutes is the minutes of a flight of km kilometres to an alternate
// for a flight whose release gave none: the block time of the schedule
// compiler for the distance, less its 30 minutes on the ground.
func flyMinutes(km int) int { return int(math.Round(float64(km)/820*60)) + 10 }

// airborne has the flights in the air act on the airports that take no
// landing from now: the closures among the stops, and the airports under
// the cells whose weather is under the limits. It keeps those times for
// the choice of an alternate. The caller holds the lock.
func (p *Plan) airborne(m *world.Manifest, cells []Cell, stops []GroundStop, now int) {
	fresh := map[string][]Shut{}
	add := func(s Shut) {
		fresh[s.Airport] = append(fresh[s.Airport], s)
		p.shut = append(p.shut, s)
	}
	for _, gs := range stops {
		if gs.Departures {
			add(Shut{Airport: gs.Airport, Start: gs.Start, End: gs.End, Why: ShutClosed})
		}
	}
	for _, c := range cells {
		if !UnderLimits(c.Factor) {
			continue
		}
		for _, ap := range c.Airports {
			add(Shut{Airport: ap, Start: c.Start, End: c.End, Why: ShutWeather})
		}
	}
	if len(fresh) == 0 {
		return
	}
	a := p.alternatesOf(m)
	for _, f := range m.Flights {
		shuts := fresh[f.To]
		pf := p.Flights[Key(f)]
		if len(shuts) == 0 || pf == nil || pf.Cancelled || pf.Divert != "" || !gone(f, pf, now) {
			continue
		}
		land := f.ArrMin + pf.ArrDelay
		if land <= now {
			continue
		}
		// The minutes until the airport takes landings again, and none
		// when it takes them at the minute of the landing.
		wait := p.shutFor(f.To, land)
		if wait == 0 {
			continue
		}
		p.tally(pf, -1)
		alt, fly := pf.Alternate, pf.AltMin
		if leaves := land + pf.CanHold; wait > pf.CanHold && (alt == "" || !p.takes(a, alt, leaves)) {
			var km int
			alt, km = p.alternate(m, f.To, f.Equipment, leaves)
			fly = flyMinutes(km)
		}
		if wait <= pf.CanHold || alt == "" {
			// The airport opens while the flight can hold, or the schedule
			// has no airport for the flight: it waits.
			pf.AirHold += wait
			pf.ArrDelay += wait
		} else {
			pf.Divert, pf.CurfewAt, pf.DivertWhy = alt, f.To, shuts[0].Why
			pf.AirHold += pf.CanHold + fly
			pf.ArrDelay += pf.CanHold + fly
		}
		p.tally(pf, +1)
	}
}
