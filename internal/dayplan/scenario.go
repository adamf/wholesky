package dayplan

import (
	"fmt"
	"sort"
	"time"

	"github.com/adamf/jetway/pkg/atfm"
	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/world"
)

// Options change how a day is built: a scenario's weather and ground stops
// in place of the drawn ones, flights cancelled before the day runs, and
// the crew roster that staffs the duties.
type Options struct {
	// DrawCause, when not nil, is the cause that the day draws with the
	// delay of a flight: DrawnCarrier or 1 of the others. The plan asks
	// it for a flight that the day's draw makes late.
	DrawCause func(world.Flight, time.Time) string
	// Weather, when not nil, is the day's weather. A cell with no airports
	// listed covers every airport with arrivals inside its radius.
	Weather []Cell
	// Calm builds the day with no weather at all: the baseline a
	// scenario's cost is measured against. The plan keeps it: the next day
	// that a calm plan builds is calm too.
	Calm bool
	// OnTime builds the day with no delay of a flight's own: a flight is
	// late only for what the plan works out. The plan keeps it, as it
	// keeps Calm.
	OnTime bool
	// Flown, when not nil, gives the minutes that a leg flies over its
	// scheduled block on a day, and under 0 for a leg that flies less
	// (Flight.BlockOver). The plan then takes the delay of a leg at its
	// gate from the own delay and the minutes of its block from here: it
	// does not read the arrival figure of the own delay. A leg can land
	// before its time, and no leg leaves before its time. A recorded
	// flight keeps its record, and a plan that is on time (OnTime) flies
	// each leg in its block. The plan keeps it, as it keeps Calm.
	Flown Flown
	// GroundStops hold departures to an airport for a window.
	GroundStops []GroundStop
	// Cancel are flights cancelled before the day runs, by Key, with the
	// reason: an operations centre thinning the schedule ahead of a
	// storm. A flight cancelled before the day takes no slot, so the
	// flights that still fly wait less.
	Cancel map[string]string
	// Flows is initiatives of the command centre of the United States:
	// ground delay programs with a called rate, airspace flow programs,
	// reroutes and miles-in-trail restrictions. See flow.go.
	Flows []Flow
	// Staff is the crew roster.
	Staff Staff
	// MinTurn is the least ground time before a leg; see Plan.MinTurn.
	MinTurn func(f world.Flight) int
	// Starts is where an aircraft begins the day when it is not where the
	// schedule has it, by carrier and tail ("UA/N123"): the airport where
	// the day before left it. See Plan.Left.
	Starts map[string]string
	// Checks is the maintenance state with which an aircraft begins the
	// day, by carrier and tail. See CheckState.
	Checks map[string]CheckState
	// NoAirports builds the day with no queue for a runway, no gates, no
	// de-icing and no night rule: each flight has its usual taxi time. It
	// is for the measure of what the airports cost a day.
	NoAirports bool
	// Taxi, when not nil, is each airport's taxi times in place of
	// airport.Taxi, by the airport's code and its departures a day.
	Taxi func(iata string, departuresPerDay int) (out, in int)
	// Calendar is the date whose day of the week says which flights fly:
	// see Plan.Calendar. The zero value has each flight fly.
	Calendar time.Time
	// DayN is the day of the world that the plan is of, from 0. The plan
	// takes the day of Checks when that is later. NoDefects builds a day
	// on which no aircraft finds a defect and none begins with one. Defects
	// is each carrier's policy for its defects. See defects.go.
	DayN      int
	NoDefects bool
	Defects   map[string]MxPolicy
	// Climate, when not nil, is each airport's mean temperature of a month
	// in degrees Celsius in place of airport.MeanTemp. ok is false for an
	// airport with no temperature.
	Climate func(iata string, month time.Month) (celsius float64, ok bool)
	// DeIceHold is the carriers whose policy holds a departure at its gate
	// before a de-icing: see Plan.SetDeIceHold.
	DeIceHold map[string]bool
}

// GroundStop holds every departure to an airport from Start to End:
// nothing leaves for it until the stop lifts, then departures resume at
// the airport's normal arrival rate. Departures also holds the flights
// leaving the airport, which is a closure. Cause is the regulation's
// reason, weather unless "ATC".
type GroundStop struct {
	Airport    string `json:"airport"`
	Start      int    `json:"start"`
	End        int    `json:"end"`
	Departures bool   `json:"departures,omitempty"`
	Cause      string `json:"cause,omitempty"`
	Regulation string `json:"regulation,omitempty"`
	// Scope is the departures that a stop at an airport of the United
	// States holds. When it is nil the stop holds all the departures of
	// the contiguous United States. A stop at another airport holds each
	// departure to it, as before. Wx is the kind of the weather that the
	// stop is for.
	Scope *Scope `json:"scope,omitempty"`
	Wx    string `json:"wx,omitempty"`
}

// Staff is a carrier's crew roster as the plan sees it: who flies each
// duty, whether they may fly it as the day runs, and whether a reserve
// answers when they may not.
type Staff interface {
	// Assign names a crew for a duty as scheduled. False says no legal
	// crew could be found, with the reason; the duty's legs are then
	// cancelled for crew.
	Assign(d DutyRef) (ok bool, reason string)
	// Check is the duty at its times on the day, for the crew that flies
	// it: Table B, and the limits of the crew's own history.
	Check(d DutyRef) crew.Verdict
	// Reserve asks for a reserve crew at the station to fly the duty's
	// remaining legs, which d carries with the callout's delay. True when
	// one answers.
	Reserve(d DutyRef, station string) bool
	// Rewind forgets the callouts on a duty after the first keep of them,
	// before the plan works the duty's legs that are still to come: the
	// reserves go back on call, and the members they relieved go back on
	// the duty. The crew that Assign named stays.
	Rewind(d DutyRef, keep int)
	// Position asks for a reserve crew from a crew base to fly the duty's
	// remaining legs, which d carries with the time the crew needs to
	// reach the station. True when one answers.
	Position(d DutyRef, base string) bool
	// Base says a station is a crew base of the carrier that flies an
	// aircraft. That is the carrier of the line, or the regional carrier
	// that flies the aircraft for it.
	Base(carrier, tail, station string) bool
	// BaseFor is the crew base whose crews fly a duty of the aircraft
	// that begins at a station: the station when it is a crew base, and
	// else the base whose crews are there on a layover.
	BaseFor(carrier, tail, station string) string
	// Ferry asks for reserve pilots at a crew base to fly a ferry, which
	// d carries as a duty of its own: an aircraft that has no crew with
	// it. They are 2, and more for a long ferry, as for a long-haul leg.
	// No cabin crew flies an empty aircraft. True when all answer.
	Ferry(d DutyRef, base string) bool
	// Unassign lets the crew of a ferry's own duty go back on call: the
	// ferry is worked again, or does not fly.
	Unassign(d DutyRef)
	// Could is the verdict that Check has for the duty, and the roster
	// keeps nothing of it: no record, and no member that cannot fly. The
	// members are those who fly the duty after d.Relief callouts, whatever
	// callouts came after. The plan asks it for a crew that could keep its
	// aircraft, before it decides (keep, in pairing.go).
	Could(d DutyRef) crew.Verdict
	// Flown gives the roster the duty as its crew has flown it, for the
	// member's record of the day. The plan says it when a crew keeps its
	// aircraft and the legs that it was to fly on another are no longer
	// its legs.
	Flown(d DutyRef)
}

// DutyRef is one duty as the plan hands it to the roster.
type DutyRef struct {
	Carrier, Tail string
	// N is the duty's number in the tail's day; Relief counts the reserve
	// crews that have taken it over, 0 for the crew scheduled to it.
	N, Relief int
	// Duty is the legs with their times: scheduled for Assign, as the day
	// has them for Check and Reserve. Cancelled legs are left out of the
	// day's version.
	Duty      crew.Duty
	LongHaul  bool
	Equipment string
	Seats     int
	// From is where the duty starts and To where its last leg lands.
	From, To string
	// Ends is the airport where the duty leaves its crew, as the legs of
	// Duty and of Later have it: where the last of them lands, and From
	// when the duty has no leg. A leg that was diverted lands at the
	// airport of the diversion. The roster has a member's place from it
	// (workforce, night.go).
	Ends string
	// Keys are the plan's keys of every leg of the duty, cancelled or not.
	// Tails is the aircraft that the schedule gives each of those legs: 2
	// aircraft where the crew changes from one to the other. Tail is the
	// aircraft of the duty's name, which is that of its first leg.
	Keys  []string
	Tails []string
	// Whole says nobody of the duty's crew is at the station: a reserve
	// must take every position, the cabin's too.
	Whole bool
	// CrewAt is the airport where the members of the duty are when the
	// legs of Duty begin, when that is not From: a leg of the duty that
	// did not fly left them where it began. It is "" when the crew is at
	// From, or comes to it on its own legs. The plan says it with each
	// callout (relieve), and the roster keeps a member on the duty only
	// when the member is at the station of the leg (workforce, crewPlace).
	CrewAt string
	// Later and Kept are for the roster's record of the duty as the day
	// flies it, and not for a check. A crew that changes aircraft has legs
	// on 2 lines, and the plan works a line alone. A check from the line
	// of the first aircraft describes the legs that the crew has flown
	// there. Later is the legs that the crew then flies on the other
	// aircraft, as the day has them: the record has them too. Kept says
	// the roster keeps the record that it has. The crew flew a ferry on
	// the other aircraft, and the line of that aircraft gave the roster
	// the record with the ferry in it.
	Later []crew.Leg
	Kept  bool
}

// ID names the duty on the tail, whoever flies it.
func (d DutyRef) ID() string { return fmt.Sprintf("%s/%s/%d", d.Carrier, d.Tail, d.N) }

// placeCells gives each cell that lists no airports the airports with
// arrivals inside its radius.
func placeCells(m *world.Manifest, cells []Cell) []Cell {
	arrivals := map[string]bool{}
	for _, f := range m.Flights {
		arrivals[f.To] = true
	}
	out := make([]Cell, len(cells))
	for i, c := range cells {
		if len(c.Airports) == 0 {
			for _, a := range m.Airports {
				if arrivals[a.IATA] && distKM(c.Lat, c.Lon, a.Lat, a.Lon) <= c.RadiusKM {
					c.Airports = append(c.Airports, a.IATA)
				}
			}
			sort.Strings(c.Airports)
		}
		out[i] = c
	}
	return out
}

// groundStops holds the departures to each stopped airport: a flight due
// to leave inside the window waits for the end, and the flights released
// together leave at the airport's normal rate. A flight that has left by
// `now` keeps its fate. Before the day a flight is due when the schedule
// says. On a day that is running it is due when the day has it: a flight
// that is late into the window is held, and one that is late out of it
// is not.
func (p *Plan) groundStops(m *world.Manifest, stops []GroundStop, now int) {
	if len(stops) == 0 {
		return
	}
	icao, country := map[string]string{}, map[string]string{}
	for _, a := range m.Airports {
		icao[a.IATA] = a.ICAO
		country[a.IATA] = a.Country
	}
	if p.released == nil {
		p.released = map[string]bool{}
	}
	g := p.geo(m)
	geo := g.airports
	for _, gs := range stops {
		var held []world.Flight
		perHour := map[int]int{}
		// A stop at an airport of the United States is the command
		// centre's, and holds the departures of its scope.
		us := country[gs.Airport] == unitedStates
		scope := Scope{}
		if gs.Scope != nil {
			scope = *gs.Scope
		}
		for _, f := range m.Flights {
			if f.To != gs.Airport && !(gs.Departures && f.From == gs.Airport) {
				continue
			}
			perHour[(f.ArrMin/60)%24]++
			if us && f.To == gs.Airport && !scope.takes(g, geo[f.From], geo[f.To]) {
				continue
			}
			pf := p.Flights[Key(f)]
			if pf == nil || pf.Cancelled {
				continue
			}
			due := f.DepMin
			if now >= 0 {
				due += pf.DepDelay
			}
			if due >= gs.Start && due < gs.End {
				held = append(held, f)
			}
		}
		normal := 1
		for _, n := range perHour {
			normal = max(normal, n)
		}
		sort.Slice(held, func(i, j int) bool {
			if held[i].DepMin != held[j].DepMin {
				return held[i].DepMin < held[j].DepMin
			}
			return Key(held[i]) < Key(held[j])
		})
		cause := atfm.NewCause(atfm.CauseWeather, 'A')
		if gs.Cause == "ATC" {
			cause = atfm.NewCause(atfm.CauseATCCapacity, 'A')
		}
		loc := icao[gs.Airport]
		if loc == "" {
			loc = gs.Airport
		}
		name := gs.Regulation
		if name == "" {
			name = p.regName(fmt.Sprintf("%sGS%02d", loc, p.Day.Day()))
		}
		reg := Regulation{Name: name, Airport: gs.Airport, Start: gs.Start, End: gs.End, Rate: 0, NormalRate: normal, Cause: cause, CauseText: cause.String(), Mode: modeFor(country[gs.Airport]), Issued: now}
		if us {
			reg.Kind, reg.Scope, reg.Wx = KindGS, &scope, gs.Wx
		}
		// The stop lifts at its end and the held departures leave in turn,
		// one slot each at the airport's normal rate. The list is kept so
		// that a held flight cancelled lets the ones behind it leave
		// sooner.
		book := newSlotBook(float64(gs.End), 60.0/float64(normal), true)
		var placed []world.Flight
		for _, f := range held {
			key := Key(f)
			pf := p.Flights[key]
			if p.released[key] || (now >= 0 && f.DepMin+pf.DepDelay <= now) {
				continue
			}
			at := book.take(f, float64(f.DepMin))
			if d := int(at) - f.DepMin; d > 0 {
				book.delay[key] = d
			}
			placed = append(placed, f)
		}
		reg.book = book
		reg.Flights, reg.DelayMin = book.counts()
		if reg.Flights == 0 {
			continue
		}
		p.Regulations = append(p.Regulations, reg)
		p.Summary.Regulations++
		for _, f := range placed {
			if p.settle(f) {
				p.hold(f)
			}
		}
	}
	p.recount()
}

// Picture is the day's weather, regulations and summary, copied under the
// lock: cells and stops can be added while the day runs.
func (p *Plan) Picture() ([]Cell, []Regulation, Summary) {
	if p == nil {
		return nil, nil, Summary{}
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]Cell(nil), p.Weather...), append([]Regulation(nil), p.Regulations...), p.Summary
}

// Inject adds weather and ground stops to a day already running: the
// arrivals still on the ground are slotted, the stopped departures held,
// and every tail they touch worked again down the day -- late aircraft,
// crews, reserves. now is the day's position in minutes; nothing that has
// left changes. A recorded day takes them too, with the record as the
// floor; see record.go. It returns the flights whose fate changed.
func (p *Plan) Inject(m *world.Manifest, cells []Cell, stops []GroundStop, now int) []world.Flight {
	if p == nil {
		return nil
	}
	cells = placeCells(m, cells)
	return p.change(m, now, func() {
		p.Weather = append(p.Weather, cells...)
		p.Summary.Cells = len(p.Weather)
		p.regulate(m, cells, now)
		p.groundStops(m, stops, now)
		p.airborne(m, cells, stops, now)
	})
}

// Rebuild works the day out again from the schedule, as it was first
// built, for a new day of the same schedule: the weather and slots drawn
// for the date, and crews staffed afresh from the roster, whose records
// have moved on a day. What was added to yesterday -- a seat's
// cancellation, weather injected, a reserve called by hand -- is gone
// with it.
func (p *Plan) Rebuild(m *world.Manifest, own Own) {
	if p == nil {
		return
	}
	day := p.calendar()
	if !day.IsZero() {
		day = day.AddDate(0, 0, 1)
	}
	p.RebuildOn(m, own, day)
}

// RebuildOn is Rebuild for a date of the calendar that the caller gives.
// A world keeps the number of its day, and gives the plan the date of
// that day at each midnight: the plan then does not count the days by
// itself, and the 2 do not part. The zero time is a day with no
// calendar.
func (p *Plan) RebuildOn(m *world.Manifest, own Own, day time.Time) {
	if p == nil {
		return
	}
	// An aircraft that the day left out of place begins the new day
	// there, and not where the schedule has it. Both are of the lines of
	// the day that ends.
	left, checks := p.Left(), p.nextChecks(m)
	// An aircraft whose line had no leg on the day that ends stood that
	// day: it is still where the day began with it. The day worked only
	// the lines that had a leg, and an aircraft that rested out of place
	// was at the start of its line on the next morning.
	for lk, at := range p.restedAt(m) {
		left[lk] = at
	}
	p.rebuild(m, own, left, checks, day, p.DayN()+1)
}

// restedAt is where the day began with each aircraft that was out of place
// and whose line has no leg on the day.
func (p *Plan) restedAt(m *world.Manifest) map[string]string {
	all, _ := p.lines(m)
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := map[string]string{}
	for lk, at := range p.starts {
		if len(all[lk]) == 0 {
			out[lk] = at
		}
	}
	return out
}

// calendar is the date of the plan's day of the week.
func (p *Plan) calendar() time.Time {
	if day := p.calNow.Load(); day != nil {
		return *day
	}
	return time.Time{}
}

// CalendarDay is the date whose day of the week the plan flies, and the
// zero time for a plan with no calendar.
func (p *Plan) CalendarDay() time.Time {
	if p == nil {
		return time.Time{}
	}
	return p.calendar()
}

// SetCalendar builds the day again from the schedule for another date of
// the calendar, when the plan is not of that date. It is for a world that
// learns its day after its plan was built, from its state file. Each
// aircraft begins where the schedule has it.
func (p *Plan) SetCalendar(m *world.Manifest, own Own, day time.Time) {
	if p == nil || day.Equal(p.calendar()) {
		return
	}
	p.rebuild(m, own, nil, nil, day, p.DayN())
}

// rebuild is Rebuild with each aircraft where starts has it, with the
// days since its check that checks has, with the date calendar for its
// day of the week, and as the day dayN of the world.
func (p *Plan) rebuild(m *world.Manifest, own Own, starts map[string]string, checks map[string]CheckState, calendar time.Time, dayN int) {
	fresh := BuildWith(m, p.Day, own, Options{DrawCause: p.drawCause, Staff: p.Staff, MinTurn: p.MinTurn, Starts: starts, Checks: checks, NoAirports: p.noAirports, Taxi: p.taxi, Calendar: calendar,
		Calm: p.calm, OnTime: p.onTime, DayN: dayN, NoDefects: p.noDefects, Defects: p.mxPolicies(), Climate: p.climate, DeIceHold: p.deIceHolds(), Flown: p.flown})
	p.mu.Lock()
	// The lines, the stations and the duties are of the legs that fly on
	// the day of the week. The new day worked them out, and the plan
	// takes them with the day: a reader that holds either lock has the
	// lines of the day whose flights it reads.
	p.rotMu.Lock()
	fresh.rotMu.Lock()
	p.rotOf, p.rotAll, p.hubs, p.mm, p.cr, p.rested = fresh.rotOf, fresh.rotAll, fresh.hubs, fresh.mm, fresh.cr, fresh.rested
	fresh.rotMu.Unlock()
	p.Calendar, p.rotDay, p.od = calendar, calendar, fresh.od
	p.odNow.Store(fresh.od)
	p.calNow.Store(&calendar)
	p.rotMu.Unlock()
	p.Flights, p.Weather, p.Regulations, p.Summary = fresh.Flights, fresh.Weather, fresh.Regulations, fresh.Summary
	p.released, p.ready, p.rec = fresh.released, fresh.ready, fresh.rec
	p.setSwaps(nil, nil)
	// The crews that the new day's own plan sent for a position that is
	// open are of the new day (send). A crew that a seat positioned on the
	// day before is not.
	p.ferries, p.posn, p.dutiesCut = nil, fresh.posn, fresh.dutiesCut
	p.starts, p.left = fresh.starts, fresh.left
	p.checks, p.night, p.maint, p.stands = fresh.checks, fresh.night, fresh.maint, fresh.stands
	// A choice for a defect is of its day: a defect that is still open has
	// the choice in its own state. The policies stand.
	p.dayN, p.mxPolicy, p.fix, p.gate = fresh.dayN, fresh.mxPolicy, nil, fresh.gate
	p.gr, p.dirty, p.noAirports, p.nights, p.gateWaits = fresh.gr, false, fresh.noAirports, fresh.nights, fresh.gateWaits
	p.iceHold = fresh.iceHold
	p.hand, p.seen, p.stale = fresh.hand, fresh.seen, fresh.stale
	p.shut = nil
	// The counts of the times that the plan gave up are of the plan from
	// its first day.
	p.forced, p.followDrops = fresh.forced, p.followDrops+fresh.followDrops
	p.surfaceAgain, p.surfaceDrops = p.surfaceAgain+fresh.surfaceAgain, p.surfaceDrops+fresh.surfaceDrops
	p.mu.Unlock()
}
