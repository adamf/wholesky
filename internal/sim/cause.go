package sim

// The cause of a delay is the cause of the event that began it.
//
// A leg is late by minutes of its own (dayplan.Flight.Own), by the
// minutes of a slot of air traffic flow management (ATFM), by the
// minutes that it waits for its aircraft (LateAircraft) and by the
// minutes that it waits for a crew off another aircraft (LateCrew). The
// minutes of a late aircraft have the causes of the delay of the leg
// that the aircraft flew before, in the same shares, and so on back to
// the first leg of the aircraft's day. The minutes of a late crew have
// the causes of the leg that brought the crew.
//
// The sources. Canada's Air Passenger Protection Regulations, sections
// 10(2) and 11(2): a delay "that is directly attributable to an earlier
// delay or cancellation" outside the carrier's control "is considered to
// also be due to situations outside that carrier's control", if the
// carrier took all reasonable measures to mitigate the earlier one
// (gazette.gc.ca/rp-pr/p2/2019/2019-05-29/html/sor-dors150-eng.html).
// The Court of Justice in Transportes Aereos Portugueses, C-74/19, the
// ruling, point 2: a carrier may rely on an extraordinary circumstance
// "which affected a previous flight which it operated using the same
// aircraft", with a direct causal link to the delay of the later flight
// (eur-lex.europa.eu/legal-content/EN/TXT/HTML/?uri=CELEX:62019CJ0074).
// The judgment does not say that the flight is the one before: an
// aircraft flies several flights in 1 day (paragraph 52). It is of the
// same aircraft, so under Regulation 261 the minutes of a late crew stay
// the carrier's. The industry keeps the same record: a movement message
// gives the minutes of each delay code, and code 93 is "aircraft
// rotation, late arrival of aircraft from another flight or previous
// sector" (en.wikipedia.org/wiki/IATA_delay_codes); the on-time record
// of the Bureau of Transportation Statistics has LateAircraftDelay as a
// column beside CarrierDelay, WeatherDelay, NASDelay and SecurityDelay
// (internal/world/replay.go reads them).
//
// Not built: the condition of Canada's rule, that the carrier took all
// reasonable measures. The direct causal link is the plan's own: a leg
// waits for its aircraft by the minutes that its time on the ground did
// not take up. The other minutes of a leg are not weighed, as before: a
// night rule, a remote stand, the tower's hold, a de-icing and the wait
// for the runway.

import (
	"sort"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rights"
	"github.com/adamf/wholesky/internal/world"
)

// minutesBy is the minutes of a leg's delay by the cause that began them.
// The carrier's minutes are of the carrier and of its crews.
type minutesBy struct {
	carrier, weather, atc float64
}

func (m minutesBy) all() float64 { return m.carrier + m.weather + m.atc }

// share is m in the shares of its causes, for a number of minutes.
func (m minutesBy) share(minutes float64) minutesBy {
	all := m.all()
	if all <= 0 {
		// The leg before has no minutes of a cause: the wait is the
		// carrier's own.
		return minutesBy{carrier: minutes}
	}
	return minutesBy{carrier: minutes * m.carrier / all, weather: minutes * m.weather / all, atc: minutes * m.atc / all}
}

func (m minutesBy) plus(o minutesBy) minutesBy {
	return minutesBy{m.carrier + o.carrier, m.weather + o.weather, m.atc + o.atc}
}

// causer answers why the legs of a day are late. fate is the plan's word
// on a leg. before is the leg that the aircraft of a leg flew before it,
// and crewOff the leg on another aircraft that brought its crew.
type causer struct {
	fate            func(world.Flight) dayplan.Flight
	before, crewOff func(world.Flight) (world.Flight, bool)
	memo            map[string]minutesBy
}

// lookBack is what a regime lets a delay take its cause from: the legs
// that the same aircraft flew before, and the leg that brought the crew.
// The judgment on Regulation 261 is of the same aircraft. Canada's rule
// is of an earlier delay, with no word on the aircraft. The other
// regimes have no rule, and the model takes Canada's.
func lookBack(reg rights.Regime) (aircraft, crew bool) {
	switch reg {
	case rights.EU261, rights.UK261:
		return true, false
	}
	return true, true
}

// minutes is the minutes of a leg's delay by the cause that began them.
// It looks no further back than 24 legs.
func (c *causer) minutes(f world.Flight, reg rights.Regime, depth int) minutesBy {
	key := dayplan.Key(f) + "/" + string(reg)
	if m, ok := c.memo[key]; ok {
		return m
	}
	fate := c.fate(f)
	// The minutes of the leg's own and of its slot, with the cause that
	// the day drew for the drawn ones (dayplan.Flight.OwnBy).
	carrier, weather, airSystem := fate.OwnBy()
	// The wait at the gate for the work on a defect is the carrier's.
	m := minutesBy{carrier: float64(carrier + max(fate.Fix, 0)), weather: float64(weather), atc: float64(airSystem)}
	aircraft, crew := lookBack(reg)
	inherit := func(minutes int, may bool, from func(world.Flight) (world.Flight, bool)) {
		if minutes <= 0 {
			return
		}
		if g, ok := from(f); ok && may && depth < 24 {
			m = m.plus(c.minutes(g, reg, depth+1).share(float64(minutes)))
			return
		}
		m.carrier += float64(minutes)
	}
	inherit(fate.LateAircraft, aircraft, c.before)
	inherit(fate.LateCrew, crew, c.crewOff)
	if c.memo != nil {
		c.memo[key] = m
	}
	return m
}

// of is why a flight was disrupted, as the law of a regime weighs it. A
// cancelled flight has the cause of its cancellation. A late flight has
// the cause of the most minutes of its delay: weather or air traffic
// control when their minutes are no fewer than the carrier's.
func (c *causer) of(f world.Flight, reg rights.Regime) rights.Cause {
	fate := c.fate(f)
	if fate.Cancelled {
		return ownCause(fate)
	}
	m := c.minutes(f, reg, 0)
	switch outside := m.weather + m.atc; {
	case outside > 0 && outside >= m.carrier && m.weather >= m.atc:
		return rights.Weather
	case outside > 0 && outside >= m.carrier:
		return rights.ATC
	case fate.Reserve:
		return rights.Crew
	}
	return rights.Carrier
}

// causer is the causer of the day as the plan has it now. The lines of
// the aircraft are read when a leg first asks for the leg before it.
func (s *Sim) causer() *causer {
	lines := map[string]map[string][]world.Flight{}
	before := func(f world.Flight) (world.Flight, bool) {
		tail := s.flightPlan(f).Aircraft(f)
		if tail == "" {
			return world.Flight{}, false
		}
		byTail, ok := lines[f.Carrier]
		if !ok {
			byTail = map[string][]world.Flight{}
			for _, g := range s.flying(f.Carrier) {
				if t := s.flightPlan(g).Aircraft(g); t != "" && !s.fateOf(g).Cancelled {
					byTail[t] = append(byTail[t], g)
				}
			}
			for _, legs := range byTail {
				sort.SliceStable(legs, func(i, j int) bool { return legs[i].DepMin < legs[j].DepMin })
			}
			lines[f.Carrier] = byTail
		}
		var prev world.Flight
		found := false
		for _, g := range byTail[tail] {
			if g.DepMin >= f.DepMin {
				break
			}
			prev, found = g, true
		}
		return prev, found
	}
	crewOff := func(f world.Flight) (world.Flight, bool) {
		if !s.planned() || s.Manifest == nil {
			return world.Flight{}, false
		}
		return s.flightPlan(f).CrewChange(s.Manifest, f)
	}
	return &causer{fate: s.fateOf, before: before, crewOff: crewOff, memo: map[string]minutesBy{}}
}

// causeOf is why a flight was disrupted, as the law of a regime weighs
// it, with the plan as it is now.
func (s *Sim) causeOf(f world.Flight, fate dayplan.Flight, reg rights.Regime) rights.Cause {
	if fate.Cancelled || (fate.LateAircraft <= 0 && fate.LateCrew <= 0) {
		// Nothing to look back for: the flight's own word decides.
		c := &causer{fate: func(world.Flight) dayplan.Flight { return fate }}
		return c.of(f, reg)
	}
	c := s.causer()
	own := c.fate
	c.fate = func(g world.Flight) dayplan.Flight {
		if dayplan.Key(g) == dayplan.Key(f) {
			return fate
		}
		return own(g)
	}
	return c.of(f, reg)
}

// delayCodes is the parts of the delay of a departure, each with the
// delay code that its movement message has (host/delaycodes.go). The
// drawn minutes have the code of the cause that the day drew. The other
// minutes of the flight's own are a wait for connecting passengers, when
// the desk has one on record for the flight, and a new time of the
// carrier's.
func (s *Sim) delayCodes(f world.Flight, _ time.Time) []host.DelayCode {
	if !s.planned() {
		return nil
	}
	fate := s.fateOf(f)
	own := max(fate.Own, 0)
	drawn := min(own, max(fate.Drawn, 0))
	code := host.CodeCarrier
	switch fate.DrawnCause {
	case dayplan.DrawnAirSystem:
		code = host.CodeAirSystem
	case dayplan.DrawnWeather:
		code = host.CodeWeather
	case dayplan.DrawnSecurity:
		code = host.CodeSecurity
	}
	parts := []host.DelayCode{{Code: code, Minutes: drawn}}
	wait := 0
	if v, ok := s.waits.Load(dayplan.Key(f)); ok {
		wait = min(v.(*flightWait).minutes, own-drawn)
	}
	parts = append(parts, host.DelayCode{Code: host.CodeConnection, Minutes: wait}, host.DelayCode{Code: host.CodeNewTime, Minutes: own - drawn - wait})
	slot := host.CodeAirSystem
	switch c := fate.Cause; {
	case c != nil && c.Code == 'W':
		slot = host.CodeSlotWeather
	case c != nil && c.Location == 'A':
		slot = host.CodeSlotAtArrival
	}
	return append(parts,
		host.DelayCode{Code: slot, Minutes: fate.ATFM},
		host.DelayCode{Code: host.CodeLateAircraft, Minutes: fate.LateAircraft},
		host.DelayCode{Code: host.CodeLateCrew, Minutes: fate.LateCrew},
		host.DelayCode{Code: host.CodeDefect, Minutes: fate.Fix},
		host.DelayCode{Code: host.CodeDeIcing, Minutes: fate.DeIce},
		host.DelayCode{Code: host.CodeStand, Minutes: fate.Stand},
		host.DelayCode{Code: host.CodeNightRule, Minutes: fate.Curfew},
		host.DelayCode{Code: host.CodeTowerHold, Minutes: fate.Hold})
}
