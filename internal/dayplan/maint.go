package dayplan

import (
	"fmt"
	"sort"
	"strings"

	"github.com/adamf/wholesky/internal/world"
)

// Maintenance. Each aircraft has a routine check that mechanics do at a
// maintenance station of its carrier, and a limit of days that it flies
// between 2 checks. The plan counts the days, gives the check when the
// aircraft stands long enough at a station, and does not fly an aircraft
// that is over the limit.
//
// The rule is the one of Gopalan and Talluri, "The Aircraft Maintenance
// Routing Problem", Operations Research 46(2), 1998, and of Talluri, "The
// Four-Day Aircraft Maintenance Routing Problem", Transportation Science
// 32(1), 1998: the large carriers of the United States have each aircraft
// spend a night at a maintenance station at least each 3 or 4 days. The
// plan takes 4 days of flying. The hours of the check are from the weekly
// check of an Airbus A320, which is 11 man-hours ("A320 family maintenance
// analysis & budget", Aircraft Commerce 44, 2006): 2 mechanics do it in
// 5.5 hours, and the plan asks for 6 hours on the ground.
//
// The schedule is of 1 day and each aircraft flies the same line each
// day. A line that gives its aircraft no check gets one from a swap: the
// aircraft that is due takes the remaining legs of an aircraft whose day
// ends at a station. After the swap each of the 2 aircraft flies the line
// that it ended, under the name that the schedule gives that line, and
// its days since the check go with it.
const (
	// CheckDays is the days that an aircraft flies between 2 checks, at
	// the most.
	CheckDays = 4
	// CheckHours is the hours that an aircraft stands at a maintenance
	// station for its check.
	CheckHours = 6
	// StationAircraft is the aircraft of a carrier that end the day at an
	// airport, from which the carrier has a maintenance station there.
	StationAircraft = 2
	// RouteAhead is the nights before its limit from which the plan looks
	// for a swap that takes an aircraft to its check: 2 is the night of
	// this day and the night of the next.
	RouteAhead = 2
	// SwapsPerLine is the lines with no check that 1 line with a check
	// each night can serve. The aircraft of a line with no check needs a
	// swap each second or third day, and a line gives 1 night each day.
	SwapsPerLine = 2
)

// CheckState is the maintenance state of the aircraft of a line when a
// day begins.
type CheckState struct {
	// Days is the days that it has flown since its last check.
	Days int
	// Since is the minute at which it came to where it is. The minutes of
	// the day before are below 0.
	Since int
	// Was is the airport where the day before left it, when its line
	// begins at another: the plan takes it that the airline flew it there
	// in the night, and it had the night at the 2 airports.
	Was string
	// Waive says it is in place on a line that the schedule gives no
	// stand of CheckHours, and that no swap takes to a station: the check
	// is done in the time that the line has.
	Waive bool
	// Day is the day of the world of which this is the state: the plan
	// counts its days from 0, and an open defect has the day on which it
	// was found (defects.go).
	Day int
	// Defects is the open defects with which it begins the day, and Closed
	// those that the night before closed. Used is the minutes of that
	// night that the work on defects took: the routine check has the rest.
	Defects, Closed []Defect
	Used            int
}

// NightState is the aircraft that a line has for the morning, as the day
// is planned.
type NightState struct {
	// Tail is the aircraft by its name of this day, At is where the day
	// leaves it and Since the minute at which it came there.
	Tail, At string
	Since    int
	// Days is the days that it has flown since its last check when this
	// day ends.
	Days int
	// Check is the station where the night gives it its check; "" when
	// the night gives none.
	Check string
	// Place is the maintenance station where it has its night; "" for a
	// night at no station. Open is the defects that are still open when
	// the night ends, and Closed those that the night closes, each with
	// the minute of the next day. Used is the minutes of the night that
	// the work on defects takes.
	Place        string
	Open, Closed []Defect
	Used         int
	// Stood says the aircraft has no leg on the day: it stands where the
	// day began with it, and this is that stand (stand.go).
	Stood bool `json:",omitempty"`
}

// MaintState is what the day as planned does for the check of 1 aircraft.
type MaintState struct {
	// Days is the days that it has flown since its last check when the
	// day begins, or 0 when the day gives it its check.
	Days int
	// Done is the station where the day gives it its check.
	Done string
	// Defects is each defect that the aircraft has on the day: those with
	// which it began, those that the night before closed, and the one
	// that the day finds. A defect that the day closes has the station and
	// the minute. Stops is the legs of the day that a limit of each defect
	// stops, by the ID of the defect.
	Defects []Defect
	Stops   map[string][]string
}

// maintMap is the maintenance stations of each carrier, and the lines
// that are not held to the hours of a check.
type maintMap struct {
	st     map[string]map[string]bool
	exempt map[string]bool
}

// lineStand is one stand of an aircraft on its line as scheduled: the
// airport, and the minutes at which it comes and leaves.
type lineStand struct {
	at      string
	in, out int
}

const never = 1 << 30

// standsOf is the stands of a line as scheduled. The first begins before
// the day and the last does not end in it.
func standsOf(legs []world.Flight) []lineStand {
	out := []lineStand{{at: legs[0].From, in: -never, out: legs[0].DepMin}}
	for i, f := range legs {
		st := lineStand{at: f.To, in: f.ArrMin, out: never}
		if i+1 < len(legs) {
			if legs[i+1].From != f.To {
				continue
			}
			st.out = legs[i+1].DepMin
		}
		out = append(out, st)
	}
	return out
}

// together says 2 aircraft that stand at 1 airport can take each other's
// next legs: one of them has a leg to fly, and each has the time of a turn
// before the leg that it takes. The 2 are then there in the same minutes.
func together(a, b lineStand) bool {
	if a.at != b.at || min(a.out, b.out) == never {
		return false
	}
	return (a.out == never || a.out-b.in >= MinTurnMin) && (b.out == never || b.out-a.in >= MinTurnMin)
}

// nightStand is the minutes from the last arrival of a line to its first
// departure of the next day.
func nightStand(legs []world.Flight) int {
	return 24*60 - legs[len(legs)-1].ArrMin + legs[0].DepMin
}

// byNight says a line gives its aircraft a check each night: the line ends
// or begins at a station, and the night is long enough.
func (mm *maintMap) byNight(legs []world.Flight) bool {
	st := mm.st[legs[0].Carrier]
	return (st[legs[len(legs)-1].To] || st[legs[0].From]) && nightStand(legs) >= CheckHours*60
}

// byDay says a line gives its aircraft a check in the day: the aircraft
// stands long enough at a station between 2 legs.
func (mm *maintMap) byDay(legs []world.Flight) bool {
	st := mm.st[legs[0].Carrier]
	for i := 0; i+1 < len(legs); i++ {
		if st[legs[i].To] && legs[i+1].From == legs[i].To && legs[i+1].DepMin-legs[i].ArrMin >= CheckHours*60 {
			return true
		}
	}
	return false
}

// stationsOf derives the maintenance stations of each carrier from the
// schedule. There are 3 rules.
//
// The hub of a carrier is a station. An airport where at least
// StationAircraft aircraft of the carrier end the day is a station.
//
// The third rule is for a line that gives no check and that no swap
// takes to one: no aircraft of its type, on a line that gives a check each
// night, stands at an airport together with its aircraft. A line that
// gives a check serves SwapsPerLine lines that give none, in the order of
// the tails, and is no partner for more. The carrier buys the check from
// a contractor at the airport where a line with no partner has its
// longest stand, and the airport is a station of the carrier. A line whose
// longest stand is shorter than the check is not held to the hours: no
// airline flies such a line with 1 aircraft.
func stationsOf(m *world.Manifest, all map[string][]world.Flight) *maintMap {
	mm := &maintMap{st: map[string]map[string]bool{}, exempt: map[string]bool{}}
	add := func(carrier, airport string) {
		if airport == "" {
			return
		}
		if mm.st[carrier] == nil {
			mm.st[carrier] = map[string]bool{}
		}
		mm.st[carrier][airport] = true
	}
	for _, c := range m.Carriers {
		add(c.Designator, c.Hub)
	}
	keys := make([]string, 0, len(all))
	ends := map[string]int{}
	for lk, legs := range all {
		keys = append(keys, lk)
		ends[legs[0].Carrier+"/"+legs[len(legs)-1].To]++
	}
	sort.Strings(keys)
	for k, n := range ends {
		if n >= StationAircraft {
			i := strings.Index(k, "/")
			add(k[:i], k[i+1:])
		}
	}
	// The stands of the lines that give a check each night, by carrier,
	// type and airport, and the lines that each of them serves.
	type givenStand struct {
		lineStand
		line string
	}
	given := map[string][]givenStand{}
	serves := map[string]int{}
	var rest []string
	for _, lk := range keys {
		legs := all[lk]
		switch {
		case mm.byNight(legs):
			for _, st := range standsOf(legs) {
				k := legs[0].Carrier + "/" + legs[0].Equipment + "/" + st.at
				given[k] = append(given[k], givenStand{st, lk})
			}
		case !mm.byDay(legs):
			rest = append(rest, lk)
		}
	}
	for _, lk := range rest {
		legs := all[lk]
		found := false
		for _, st := range standsOf(legs) {
			for _, o := range given[legs[0].Carrier+"/"+legs[0].Equipment+"/"+st.at] {
				if together(st, o.lineStand) && serves[o.line] < SwapsPerLine {
					serves[o.line]++
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if found {
			continue
		}
		at, longest := legs[len(legs)-1].To, nightStand(legs)
		for i := 0; i+1 < len(legs); i++ {
			if d := legs[i+1].DepMin - legs[i].ArrMin; legs[i+1].From == legs[i].To && d > longest {
				at, longest = legs[i].To, d
			}
		}
		if longest >= CheckHours*60 {
			add(legs[0].Carrier, at)
		} else {
			mm.exempt[lk] = true
		}
	}
	return mm
}

// station says an airport is a maintenance station of a carrier.
func (p *Plan) station(carrier, airport string) bool {
	return p.mm != nil && p.mm.st[carrier][airport]
}

// Stations is the maintenance stations of a carrier, in order.
func (p *Plan) Stations(m *world.Manifest, carrier string) []string {
	if p == nil {
		return nil
	}
	p.lines(m)
	out := make([]string, 0, len(p.mm.st[carrier]))
	for a := range p.mm.st[carrier] {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}

// checkOf is the maintenance state with which the aircraft of a line
// begins the day. A plan that has no state for the line takes it that the
// aircraft flew the line on the day before, and had its last check a
// number of days ago that depends on its name: the checks of a fleet do
// not all come due on 1 day.
func (p *Plan) checkOf(lk string, legs []world.Flight) CheckState {
	if c, ok := p.checks[lk]; ok {
		return c
	}
	c := CheckState{Days: int(hash(lk, "check") % CheckDays), Since: -24 * 60, Day: p.dayN}
	if p.dayN <= 0 && p.defects() {
		// The first day of a world by the UTC clock is day 0. A world by
		// the local clock begins with the plan of the day before too,
		// for the carriers whose day 0 has not begun (Plan.Next).
		c.Defects = seedDefects(lk, p.dayN)
	}
	if p.rested[lk] {
		// The schedule had no leg for the aircraft on the day before. It
		// stood that day, and the plan takes it that it had its check.
		c.Days = 0
	}
	if len(legs) == 0 {
		return c
	}
	first, last := legs[0], legs[len(legs)-1]
	c.Since = last.ArrMin - 24*60
	if _, out := p.starts[lk]; !out {
		if last.To != first.From {
			c.Was = last.To
		}
		c.Waive = p.mm != nil && p.mm.exempt[lk]
	}
	return c
}

// stood gives an aircraft its check when it has stood long enough at a
// maintenance station by the minute at which it leaves. The stand of an
// aircraft with an open defect does the work on its defects too, and the
// check has the hours that this work leaves (workStand, in defects.go).
func (p *Plan) stood(a *acRun, dep int) {
	if p.find(a, dep); len(a.mx.open) > 0 {
		p.workDefects(a, dep)
		return
	}
	place := ""
	switch {
	case p.station(a.carrier, a.at):
		place = a.at
	case a.was != "" && p.station(a.carrier, a.was):
		place = a.was
	}
	switch {
	case a.waive:
		if place == "" {
			place = a.at
		}
	case place == "" || dep-a.since-a.mx.used < CheckHours*60:
		return
	}
	a.days, a.done = 0, place
}

// came says an aircraft is at another airport from a minute.
func (a *acRun) came(in int) {
	a.since, a.was, a.waive = in, "", false
	a.mx.used, a.mx.checked, a.mx.fresh = 0, false, ""
}

// due says an aircraft does not fly: it is over the limit of its check, or
// a defect of it is over its repair interval. The record of a recorded day
// is trusted: the plan holds no aircraft of such a day.
func (p *Plan) due(a *acRun) bool { return p.dueWhy(a) != "" }

// nightOf is the night of an aircraft that a line has for the morning. a
// is the aircraft as the pass left it, or nil for one that the pass did
// not work, and at is where the day leaves it.
func (p *Plan) nightOf(all map[string][]world.Flight, lk, found string, a *acRun, at string) NightState {
	n := p.nightCheck(all, lk, found, a, at)
	legs := all[lk]
	first, last := legs[0], legs[len(legs)-1]
	carrier := first.Carrier
	// The station of the night, the minute of the next day at which the
	// aircraft leaves, and whether the line is held to the hours.
	dep, exempt := first.DepMin, at == last.To && p.mm != nil && p.mm.exempt[lk]
	switch {
	case at != last.To:
		dep = p.od.Begins(carrier)
		for _, f := range legs {
			if f.From == at {
				dep = f.DepMin
				break
			}
		}
		if p.station(carrier, at) {
			n.Place = at
		}
	case p.station(carrier, at):
		n.Place = at
	case p.station(carrier, first.From):
		n.Place = first.From
	case exempt:
		n.Place = at
	}
	// The open defects of the aircraft, and the minutes of its stand that
	// the work on defects has taken (defects.go).
	var open []Defect
	used := 0
	if a != nil {
		open, used = a.mx.open, a.mx.used
	} else {
		c := p.checkOf(found, all[found])
		open, used = c.Defects, c.Used
	}
	if len(open) == 0 {
		return n
	}
	// The night of an aircraft with an open defect is planned as 1 stand.
	// An aircraft that is over the limit of its check on the next day does
	// not leave a station before the check, whatever the hours.
	held := n.Check != "" && at != last.To && 24*60-n.Since+dep < CheckHours*60
	check, rest, closed, took := p.nightWork(carrier, n.Place, n.Since, 24*60+dep, n.Days-1, used, exempt, open)
	n.Open, n.Closed, n.Used = rest, closed, took
	switch {
	case held:
	case check:
		n.Check = n.Place
	default:
		n.Check = ""
	}
	return n
}

// nightCheck is the night of an aircraft for its routine check alone.
func (p *Plan) nightCheck(all map[string][]world.Flight, lk, found string, a *acRun, at string) NightState {
	legs := all[lk]
	first, last := legs[0], legs[len(legs)-1]
	n := NightState{Tail: found[strings.Index(found, "/")+1:], At: at}
	if a != nil {
		n.Since, n.Days = a.since, a.days+1
	} else {
		c := p.checkOf(found, all[found])
		n.Since, n.Days = c.Since, c.Days+1
	}
	if at != last.To {
		// It is out of place. It flies the line from the leg that leaves
		// the airport where it is, or it is ferried: a ferry can leave at
		// the first minute of the day. An aircraft that is over its limit
		// on the next day does not leave a station before its check.
		dep := p.od.Begins(first.Carrier)
		for _, f := range legs {
			if f.From == at {
				dep = f.DepMin
				break
			}
		}
		if p.station(first.Carrier, at) && (24*60-n.Since+dep >= CheckHours*60 || n.Days >= CheckDays) {
			n.Check = at
		}
		return n
	}
	long := 24*60-n.Since+first.DepMin >= CheckHours*60
	switch {
	case p.station(first.Carrier, at) && long:
		n.Check = at
	case p.station(first.Carrier, first.From) && long:
		n.Check = first.From
	case p.mm != nil && p.mm.exempt[lk]:
		n.Check = at
	}
	return n
}

// nextChecks is the maintenance state with which each line's aircraft
// begins the next day: the state of the aircraft that the line has for
// the morning.
func (p *Plan) nextChecks(m *world.Manifest) map[string]CheckState {
	p.mu.RLock()
	night, day := copyMap(p.night), p.dayN
	p.mu.RUnlock()
	return p.checksAfter(m, night, day)
}

// ChecksAfter is the maintenance state with which each line's aircraft
// begins the day after a saved day. It is for a world that starts again
// after the saved day ended, on a plan that the state does not go back on.
func (p *Plan) ChecksAfter(m *world.Manifest, st PlanState) map[string]CheckState {
	if p == nil {
		return nil
	}
	// The day of the world of the saved day is in its own state.
	day := 0
	for _, c := range st.Checks {
		day = max(day, c.Day)
	}
	return p.checksAfter(m, st.Night, day)
}

// checksAfter is the state of the next day from the nights of a day of
// the world.
func (p *Plan) checksAfter(m *world.Manifest, night map[string]NightState, day int) map[string]CheckState {
	all, _ := p.lines(m)
	out := make(map[string]CheckState, len(night))
	for lk, n := range night {
		legs := all[lk]
		if len(legs) == 0 {
			if n.Stood {
				// The aircraft had no leg on the day. The defects that
				// its stand did not close are still open, and the stand
				// goes on: it began when the aircraft came there. It has
				// flown 0 days: it stood the day, and the plan takes it
				// that it had its check (checkOf).
				out[lk] = CheckState{Since: n.Since - 24*60, Day: day + 1, Used: n.Used,
					Defects: append([]Defect(nil), n.Open...), Closed: append([]Defect(nil), n.Closed...)}
			}
			continue
		}
		c := CheckState{Days: n.Days, Since: n.Since - 24*60, Day: day + 1, Used: n.Used,
			Defects: append([]Defect(nil), n.Open...), Closed: append([]Defect(nil), n.Closed...)}
		if last := legs[len(legs)-1]; n.At == last.To {
			if last.To != legs[0].From {
				c.Was = last.To
			}
			c.Waive = p.mm.exempt[lk]
		}
		out[lk] = c
	}
	return out
}

// Check is the routine check of 1 aircraft as the day has it.
type Check struct {
	Tail string `json:"tail"`
	// Days is the days that it has flown since its last check when the
	// day begins; 0 when the day gives it its check.
	Days int `json:"days"`
	// Left is the days after this one that it can fly with no check: with
	// 0 it must have its check in the night to come. It is below 0 for an
	// aircraft that is over its limit.
	Left int `json:"left"`
	// Done is the station where this day gives it its check: in the night
	// before, or in a stand of the day.
	Done string `json:"done,omitempty"`
	// Tonight is the station where the day as planned gives it its check
	// in the night to come.
	Tonight string `json:"tonight,omitempty"`
	// Overdue says it is over its limit: it does not fly until it has
	// stood for its check at a station.
	Overdue bool `json:"overdue,omitempty"`
}

// DefectNeed is what the open defects of 1 aircraft ask of the day.
type DefectNeed struct {
	Tail string `json:"tail"`
	// Open is the count of its open defects when the day ends, before the
	// work of the night.
	Open int `json:"open"`
	// Left is the days after this one on which it can fly with the defects
	// that the night as planned leaves open: with 0 they must be closed in
	// the night to come, and below 0 a defect is over its repair interval
	// and the aircraft does not fly. It is NoDefect when the night leaves
	// none open.
	Left int `json:"days_left"`
	// NightAt is the maintenance station where it has the night to come;
	// "" for a night at no station.
	NightAt string `json:"night_at,omitempty"`
}

// NoDefect is DefectNeed.Left for an aircraft that the night leaves with
// no open defect.
const NoDefect = 999

// Station says the day as planned does not take the aircraft to the
// station that it must come to in the next RouteAhead nights for a defect
// whose repair interval ends.
func (n DefectNeed) Station() bool { return n.NightAt == "" && n.Left < RouteAhead }

// Grounded says a defect of the aircraft is over its repair interval, and
// the day as planned does not close it: the aircraft does not fly.
func (n DefectNeed) Grounded() bool { return n.Left < 0 }

// defectLeft is the days after the plan's day on which an aircraft can fly
// with some open defects.
func (p *Plan) defectLeft(open []Defect) int {
	left := NoDefect
	for _, d := range open {
		left = min(left, d.Last-p.dayN)
	}
	return left
}

// DefectNeeds is what the open defects of each aircraft of a carrier ask
// of the day, by the tail. Each aircraft of the carrier is in it.
func (p *Plan) DefectNeeds(m *world.Manifest, carrier string) map[string]DefectNeed {
	if p == nil {
		return nil
	}
	all, _ := p.lines(m)
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.defectNeeds(all, carrier)
}

// defectNeeds is DefectNeeds with the lock held.
func (p *Plan) defectNeeds(all map[string][]world.Flight, carrier string) map[string]DefectNeed {
	// The desk asks for each carrier each hour: the lines of the carrier
	// are from the index, and not from a pass over each line of the sky.
	mine := p.linesOf(all, carrier)
	out := make(map[string]DefectNeed, len(mine))
	for _, lk := range mine {
		n := DefectNeed{Tail: lk[len(carrier)+1:], Left: NoDefect}
		for _, d := range p.maint[lk].Defects {
			if d.At == "" {
				n.Open++
			}
		}
		out[n.Tail] = n
	}
	for _, lk := range mine {
		night := p.night[lk]
		if n, ok := out[night.Tail]; ok {
			n.NightAt, n.Left = night.Place, p.defectLeft(night.Open)
			out[night.Tail] = n
		}
	}
	return out
}

// Checks is the routine check of each aircraft of a carrier, in the order
// of the tails.
func (p *Plan) Checks(m *world.Manifest, carrier string) []Check {
	if p == nil {
		return nil
	}
	all, _ := p.lines(m)
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.checksOf(all, carrier)
}

// checksOf is Checks with the lock held.
func (p *Plan) checksOf(all map[string][]world.Flight, carrier string) []Check {
	tonight := map[string]string{}
	var out []Check
	for _, lk := range p.linesOf(all, carrier) {
		if n, ok := p.night[lk]; ok && n.Check != "" {
			tonight[n.Tail] = n.Check
		}
		c := Check{Tail: lk[len(carrier)+1:]}
		if rec, ok := p.maint[lk]; ok {
			c.Days, c.Done = rec.Days, rec.Done
		} else {
			c.Days = p.checkOf(lk, all[lk]).Days
		}
		c.Left = CheckDays - 1 - c.Days
		c.Overdue = c.Left < 0 && !p.Replay
		out = append(out, c)
	}
	for i := range out {
		out[i].Tonight = tonight[out[i].Tail]
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tail < out[j].Tail })
	return out
}

// Routing is a swap that takes an aircraft to its check.
type Routing struct {
	// Tail is the aircraft that is due, and With the aircraft whose
	// remaining legs it takes.
	Tail string `json:"tail"`
	With string `json:"with"`
	// At is the airport where the 2 aircraft stand together, and From the
	// minute from which each has the other's legs.
	At   string `json:"at"`
	From int    `json:"from"`
	// Night is the station where Tail then has its check in the night.
	Night string `json:"night"`
}

func (r Routing) String() string {
	return fmt.Sprintf("swap %s with %s at %s from %02d%02d: %s has its check at %s in the night", r.Tail, r.With, r.At, r.From/60, r.From%60, r.Tail, r.Night)
}

// RouteToCheck looks for a swap that takes an aircraft to its check in
// the night to come. The aircraft takes the remaining legs of another
// aircraft of its type, from a minute at which the 2 stand at 1 airport,
// and that aircraft takes its legs. The plan keeps a swap only when the
// night then gives the aircraft its check, the other aircraft can fly on
// the next day, and no more flights are cancelled or late than before. It
// tries first the aircraft that can fly 2 days more: an aircraft that
// can fly only the next day needs a swap of its own on that day. Each
// swap is tried by doing it and reading the day, as Recover does. With
// keep false the plan says what it found and leaves the day as it was. It
// returns the swap, the legs whose fate changed, and whether it found
// one.
func (p *Plan) RouteToCheck(m *world.Manifest, carrier, tail string, now int, keep bool) (Routing, []world.Flight, bool) {
	if p == nil {
		return Routing{}, nil, false
	}
	all, _ := p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	// The aircraft of the type of the one that is due: no other can take
	// its legs. A desk of a large carrier comes here for each aircraft
	// that is due, and the whole fleet each time was 2 of 5 parts of the
	// time of the pass of the hour. A schedule that names no type has
	// each aircraft in the list.
	fleet := p.fleetOfType(m, carrier, now, typeOf(all, carrier, tail))
	var mine *Tail
	for i := range fleet {
		if fleet[i].Tail == tail {
			mine = &fleet[i]
		}
	}
	if mine == nil {
		return Routing{}, nil, false
	}
	state := map[string]Check{}
	for _, c := range p.checksOf(all, carrier) {
		state[c.Tail] = c
	}
	// The aircraft comes for its check, or for a defect whose repair
	// interval ends and that the night as planned does not close.
	needs := p.defectNeeds(all, carrier)
	need, fix := state[tail], needs[tail]
	if need.Overdue || fix.Grounded() || need.Tonight != "" {
		return Routing{}, nil, false
	}
	// The stands of an aircraft from the present, on the day as planned.
	stands := func(t *Tail) []lineStand {
		var out []lineStand
		at, in := t.At, t.Since
		if in < 0 {
			in = -never
		}
		for _, f := range t.Next {
			if f.From == at {
				out = append(out, lineStand{at: at, in: in, out: f.DepMin})
			}
			at, in = f.To, f.ArrMin+p.Flights[Key(f)].ArrDelay
		}
		return append(out, lineStand{at: at, in: in, out: never})
	}
	type try struct {
		with string
		at   string
		from int
		// last says the other aircraft can fly only the next day after it
		// gave its night away.
		last bool
	}
	var tries []try
	own := stands(mine)
	for i := range fleet {
		o := &fleet[i]
		// The other aircraft gives its night away. It must be able to fly
		// on the next day, when the desk finds it a check.
		c := state[o.Tail]
		if o.Tail == tail || o.Type != mine.Type || c.Left < 1 {
			continue
		}
		theirs := stands(o)
		// The night that the aircraft has when it ends the day of the other.
		last := theirs[len(theirs)-1]
		if n := len(o.Next); n > 0 {
			lk := lineKey(carrier, o.Next[n-1].Tail)
			if p.nightOf(all, lk, lk, &acRun{since: last.in}, last.at).Check == "" {
				continue
			}
		}
		for _, a := range own {
			found := false
			for _, b := range theirs {
				if together(a, b) {
					tries = append(tries, try{with: o.Tail, at: a.at, from: min(a.out, b.out), last: c.Left < RouteAhead})
					found = true
					break
				}
			}
			if found {
				break
			}
		}
	}
	sort.Slice(tries, func(i, j int) bool {
		if tries[i].last != tries[j].last {
			return tries[j].last
		}
		if tries[i].from != tries[j].from {
			return tries[i].from < tries[j].from
		}
		return tries[i].with < tries[j].with
	})
	for _, t := range tries[:min(len(tries), 8)] {
		group := map[string]bool{}
		for _, lk := range append(p.group(lineKey(carrier, tail)), p.group(lineKey(carrier, t.with))...) {
			group[lk] = true
		}
		before := map[string]Flight{}
		var legs []world.Flight
		for lk := range group {
			for _, f := range all[lk] {
				legs = append(legs, f)
				before[Key(f)] = *p.Flights[Key(f)]
			}
		}
		sort.Slice(legs, func(i, j int) bool { return Key(legs[i]) < Key(legs[j]) })
		cost := func() (cancelled, delay int) {
			for _, f := range legs {
				if pf := p.Flights[Key(f)]; pf.Cancelled {
					cancelled++
				} else {
					delay += pf.DepDelay
				}
			}
			return cancelled, delay
		}
		wasCancelled, wasDelay := cost()
		// A crew that changes aircraft takes a change to a line that the
		// swap does not join: the legs of such lines are in the answer.
		rippled := p.ripples()
		if _, err := p.swap(m, carrier, tail, t.with, now, t.from); err != nil {
			rippled(nil)
			continue
		}
		night, spare, again, fixed := "", false, false, true
		for lk := range group {
			switch n := p.night[lk]; n.Tail {
			case tail:
				night = n.Check
				// The night must also close the defect that the aircraft
				// came for, when it came for one.
				fixed = !fix.Station() || (n.Place != "" && p.defectLeft(n.Open) >= RouteAhead)
			case t.with:
				spare = (n.Check != "" || n.Days < CheckDays) && p.defectLeft(n.Open) >= 1
				// again says the other aircraft then ends the day 1 day
				// from its limit or at it. Its days before the swap do
				// not say so when the day had a check for it that the
				// swap takes.
				again = CheckDays-n.Days < RouteAhead
			}
		}
		cancelled, delay := cost()
		// An aircraft that can fly the next day takes no night from one
		// that the swap leaves as near its limit. The other would then be
		// due, and would take the night back when the desk next looks: on
		// 24 December 2026 a world on the recorded day had 2 aircraft of
		// United take 1 night from each other each hour. The aircraft
		// waits a day, and on its last day it takes the night of any
		// aircraft that can fly the day after.
		//
		// A swap can make a flight later: the crews stay with their legs,
		// and a crew whose leg is on the other aircraft needs the minutes
		// of a connection (workLeg). An aircraft that can wait a day waits
		// for a day on which the swap costs no delay. On its last day it
		// has no other day, and the swap is kept when it cancels no flight:
		// an aircraft that is due does not fly, and its legs are cancelled.
		lastDay := min(need.Left, fix.Left) < 1
		good := night != "" && fixed && spare && (!again || lastDay) && cancelled <= wasCancelled && (delay <= wasDelay || lastDay)
		if !good || !keep {
			p.swap(m, carrier, tail, t.with, now, t.from) //nolint:errcheck
		}
		if !good {
			rippled(nil)
			continue
		}
		p.Summary.Duties = p.dutiesCut + p.Summary.Reserves
		var changed []world.Flight
		for _, f := range legs {
			pf, b := p.Flights[Key(f)], before[Key(f)]
			if b.DepDelay != pf.DepDelay || p.landsLater(f, b, pf) || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve || b.Reason != pf.Reason {
				changed = append(changed, f)
			}
		}
		changed = append(changed, rippled(before)...)
		return Routing{Tail: tail, With: t.with, At: t.at, From: t.from, Night: night}, changed, true
	}
	return Routing{}, nil, false
}
