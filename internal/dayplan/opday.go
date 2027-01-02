package dayplan

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// The operating day of a carrier, as the plan has it.
//
// The plan is of 1 UTC date, and it has each flight at its own minutes:
// the minutes after 00:00 UTC of that date. A carrier's operating day
// begins at its own minute of the UTC day (world.Carrier.DayStart) and is
// 24 hours long, so its flights have the minutes from that minute to
// 1,440 after it. A bound of a carrier's day is Begins or Ends, and not 0
// or 1,440.
//
// A manifest says when its schedule is by the local clock of each airport
// (world.Manifest.Clock). In such a schedule:
//
//   - the date of a carrier's operating day is the date at its hub at
//     the minute that the day begins. A flight flies on its days by that
//     date, and its own delay is drawn from it;
//   - an hour that a person lives by is an hour of a local clock: the
//     hour at which a crew reports is by the clock of the carrier's hub,
//     and the hour from which pilots are at an aircraft that stood the
//     night is by the clock of the airport.
//
// In a schedule by the UTC clock each carrier has DayStart 0, the date is
// the UTC date and each clock is the UTC clock: the plan of before a
// carrier had a day of its own.

// Days is the operating days of the carriers of a schedule on a UTC date.
type Days struct {
	// Local says the schedule is by the local clock of each airport.
	Local  bool
	day    time.Time
	begins map[string]int
	ahead  map[string]int
	zone   map[string]*time.Location
	hub    map[string]string
}

// zones keeps each time zone that a plan has asked for: a world has some
// 300 of them for 2,900 airports, and a plan is built many times.
var zones sync.Map

func zoneOf(name string) *time.Location {
	if name == "" {
		return nil
	}
	if loc, ok := zones.Load(name); ok {
		return loc.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		loc = nil
	}
	zones.Store(name, loc)
	return loc
}

// DaysOf is the operating days of a schedule's carriers on a UTC date.
func DaysOf(m *world.Manifest, day time.Time) *Days {
	// The manifest says which clock its schedule is by.
	d := &Days{day: day, begins: map[string]int{}, Local: m.Clock == world.ClockLocal}
	for _, c := range m.Carriers {
		if c.DayStart != 0 {
			d.begins[c.Designator] = c.DayStart
		}
	}
	if !d.Local {
		return d
	}
	d.zone, d.hub, d.ahead = map[string]*time.Location{}, map[string]string{}, map[string]int{}
	for _, a := range m.Airports {
		if loc := zoneOf(a.TZ); loc != nil {
			d.zone[a.IATA] = loc
		}
	}
	for _, c := range m.Carriers {
		d.hub[c.Designator] = c.Hub
		loc := d.zone[c.Hub]
		if loc == nil || day.IsZero() {
			continue
		}
		// The date at the hub at the minute that the day begins, as days
		// after the UTC date: -1, 0 or 1.
		at := day.Add(time.Duration(c.DayStart) * time.Minute).In(loc)
		local := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
		utc := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		d.ahead[c.Designator] = int(math.Round(local.Sub(utc).Hours() / 24))
	}
	return d
}

// Begins is the minute at which a carrier's operating day begins: its
// DayStart, and 0 for a carrier that the schedule does not have.
func (d *Days) Begins(carrier string) int {
	if d == nil {
		return 0
	}
	return d.begins[carrier]
}

// Ends is the first minute that is not of a carrier's operating day.
func (d *Days) Ends(carrier string) int { return d.Begins(carrier) + 24*60 }

// Date is the date of a carrier's operating day that begins in a UTC
// date: that date in a schedule by the UTC clock, and the date at the
// carrier's hub at the minute that the day begins in a schedule by the
// local clock. The zero time, which is no date, stays the zero time.
func (d *Days) Date(carrier string, utc time.Time) time.Time {
	if d == nil || !d.Local || utc.IsZero() {
		return utc
	}
	return utc.AddDate(0, 0, d.ahead[carrier])
}

// Clock is the moment of a minute of the plan by the clock that a
// carrier's crews live by: the clock of its hub in a schedule by the local
// clock, and the UTC clock in a schedule by the UTC clock.
func (d *Days) Clock(carrier string, minute int) time.Time {
	at := d.day.Add(time.Duration(minute) * time.Minute)
	if !d.Local {
		return at
	}
	if loc := d.zone[d.hub[carrier]]; loc != nil {
		return at.In(loc)
	}
	return at
}

// ClockAt is the moment of a minute of the plan by the clock of an
// airport, in a schedule by the local clock, and by the UTC clock in a
// schedule by the UTC clock.
func (d *Days) ClockAt(iata string, minute int) time.Time {
	at := d.day.Add(time.Duration(minute) * time.Minute)
	if !d.Local {
		return at
	}
	if loc := d.zone[iata]; loc != nil {
		return at.In(loc)
	}
	return at
}

// Report is the moment at which the crew of a carrier reports for a leg
// that leaves at a minute of the plan, by the clock that the crews live
// by.
func (d *Days) Report(carrier string, minute int) time.Time {
	return d.Clock(carrier, minute).Add(-ReportLead)
}

// LocalMinute is the minute of a carrier's operating day at which the
// clock of an airport reads a time of day, given in minutes after its
// midnight. In a schedule by the UTC clock it is that time of day.
func (d *Days) LocalMinute(carrier, iata string, clock int) int {
	if d == nil || !d.Local {
		return clock
	}
	loc := d.zone[iata]
	if loc == nil {
		loc = time.UTC
	}
	_, east := d.day.Add(12 * time.Hour).In(loc).Zone()
	utc := ((clock-east/60)%(24*60) + 24*60) % (24 * 60)
	if utc < d.Begins(carrier) {
		utc += 24 * 60
	}
	return utc
}

// Days is the operating days of the carriers on the plan's UTC date. A
// plan that was not built from a schedule has each carrier's day from
// 00:00 UTC.
func (p *Plan) Days() *Days {
	if p == nil {
		return &Days{}
	}
	// No lock of the plan: a caller can hold one, and the days of a plan
	// change only when the plan is built for the next day.
	if d := p.odNow.Load(); d != nil {
		return d
	}
	return &Days{}
}

// clock is Days.Clock for the plan's day. A plan that was not built from
// a schedule has the UTC clock.
func (p *Plan) clock(carrier string, minute int) time.Time {
	if p.od == nil {
		return p.at(minute)
	}
	return p.od.Clock(carrier, minute)
}

// report is Days.Report for the plan's day.
func (p *Plan) report(carrier string, minute int) time.Time {
	return p.clock(carrier, minute).Add(-ReportLead)
}

// The plans of 2 days.
//
// A world by the local clock has 2 plans for some hours of each UTC day:
// the plan of the UTC day, and the plan of the day before, which a
// carrier reads until its own day begins. Next makes the plan of the next
// day as a plan of its own, at 00:00 UTC, from the day that ends as it is
// planned then. A carrier whose day has not ended is in it with the state
// that the plan of its day has for its end at that moment. StartCarrier
// gives the carrier its true state when its day begins.

// Next is the plan of the day after the plan's day, as a plan of its own:
// the plan stays as it is. day is the date of the calendar of that day,
// and staff its rosters. RebuildOn makes the next day in the plan itself.
func (p *Plan) Next(m *world.Manifest, own Own, day time.Time, staff Staff) *Plan {
	left, checks := p.Left(), p.nextChecks(m)
	for lk, at := range p.restedAt(m) {
		left[lk] = at
	}
	return BuildWith(m, p.Day, own, Options{DrawCause: p.drawCause, Staff: staff, MinTurn: p.MinTurn, Starts: left, Checks: checks, NoAirports: p.noAirports, Taxi: p.taxi, Calendar: day,
		Calm: p.calm, OnTime: p.onTime, DayN: p.DayN() + 1, NoDefects: p.noDefects, Defects: p.mxPolicies(), Climate: p.climate, DeIceHold: p.deIceHolds(), Flown: p.flown})
}

// StartCarrier begins a carrier's operating day in the plan: before is the
// plan of the day before, in which the carrier's day has ended. Each
// aircraft of the carrier begins where that day left it, with the check
// and the defects that its night gives it, and the lines of the carrier
// are worked again from the first minute. It returns the legs whose fate
// changed.
func (p *Plan) StartCarrier(m *world.Manifest, before *Plan, carrier string) []world.Flight {
	if p == nil || before == nil {
		return nil
	}
	left, checks := before.Left(), before.nextChecks(m)
	for lk, at := range before.restedAt(m) {
		left[lk] = at
	}
	policy, set := before.mxPolicies()[carrier]
	hold := before.DeIceHold(carrier)
	all, _ := p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	mine := func(lk string) bool { return strings.HasPrefix(lk, carrier+"/") }
	for lk := range p.starts {
		if mine(lk) {
			delete(p.starts, lk)
		}
	}
	for lk := range p.checks {
		if mine(lk) {
			delete(p.checks, lk)
		}
	}
	for lk, at := range left {
		if mine(lk) {
			if p.starts == nil {
				p.starts = map[string]string{}
			}
			p.starts[lk] = at
		}
	}
	for lk, c := range checks {
		if mine(lk) {
			if p.checks == nil {
				p.checks = map[string]CheckState{}
			}
			p.checks[lk] = c
		}
	}
	// The policies of the carrier are those with which its day ended.
	if set {
		if p.mxPolicy == nil {
			p.mxPolicy = map[string][]PolicyFrom{}
		}
		p.mxPolicy[carrier] = []PolicyFrom{{MxPolicy: policy, From: -never}}
	}
	if hold {
		if p.iceHold == nil {
			p.iceHold = map[string]bool{}
		}
		p.iceHold[carrier] = true
	} else {
		delete(p.iceHold, carrier)
	}
	// The lines in the order of the first build: by the first departure.
	lines := append([]string(nil), p.linesOf(all, carrier)...)
	sort.Slice(lines, func(i, j int) bool {
		a, b := all[lines[i]][0], all[lines[j]][0]
		if a.DepMin != b.DepMin {
			return a.DepMin < b.DepMin
		}
		return lines[i] < lines[j]
	})
	var changed []world.Flight
	seen := map[string]bool{}
	for _, lk := range lines {
		if seen[lk] {
			continue
		}
		group := p.group(lk)
		for _, o := range group {
			seen[o] = true
		}
		changed = append(changed, p.reworkLines(m, group, -1)...)
	}
	// The aircraft of the carrier that have no leg on the day stand.
	for lk, week := range rotations(m, nil) {
		if mine(lk) && len(all[lk]) == 0 {
			delete(p.night, lk)
			delete(p.maint, lk)
			p.stand(lk, week)
		}
	}
	p.stands = stoodLines(p.night)
	return changed
}
