// Package workforce is the people who fly the world's carriers and the
// agreements they work under. Every carrier has a roster sized from its
// schedule: captains, first officers and flight attendants at its crew
// bases, by fleet, each with a seniority, years of service, a line of days
// on and off, and a record of the last 28 days. The day plan cuts each
// tail's day into duties; the roster staffs each duty by name with
// members who are legal for it under jetway's crew rules -- Part 117's
// tables, its cumulative limits and its rest for pilots, 121.467 for
// cabin crew -- reaching for a reserve when the line runs out and for a
// member on a day off, at the agreement's premium, when the reserves do.
// As the day runs late the named crews are checked again against their
// own records, and a pilot pushed over a limit, or a member who calls in
// sick, needs a reserve at a crew base or the leg does not fly.
//
// The agreements set what all of it costs: credit by block, rig and
// minimum day, pay protection when a duty is cancelled, premiums for
// extensions and day-off assignments, per diem away from base, hotels on
// layovers, and the ground staff's overtime when the day runs late. An
// agreement's standing -- in force, amendable, in talks, at an impasse --
// moves how many members call in sick and how often the union grieves.
//
// Everything is drawn deterministically from the carrier and the day, so
// every machine that staffs a carrier staffs it the same way.
package workforce

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// Group is a crew position.
type Group string

const (
	Captain         Group = "captain"
	FirstOfficer    Group = "first officer"
	FlightAttendant Group = "flight attendant"
)

func (g Group) unit() Unit {
	if g == FlightAttendant {
		return FlightAttendants
	}
	return Pilots
}

func (g Group) code() string {
	switch g {
	case Captain:
		return "CA"
	case FirstOfficer:
		return "FO"
	}
	return "FA"
}

// Fleet is the pay and qualification class of an aircraft.
type Fleet string

const (
	Regional   Fleet = "regional"
	Narrowbody Fleet = "narrowbody"
	Widebody   Fleet = "widebody"
)

// FleetOf classes an aircraft for its crews. A wide-body type has the
// crews of a wide-body, and so has any long-haul flight. An aircraft of
// fewer than 100 seats has those of a regional aircraft.
//
// The type says what a wide-body is, in the place where the gates of 2
// sizes have it (dayplan.GateSizeOf): the seats of a cabin do not change
// the crews that fly a type. Until 27 December 2026 an aircraft of 230
// seats or more was a wide-body here. A low-cost carrier fits 230 seats
// to the Airbus A321 (internal/cabins), and its crews were wide-body
// crews.
func FleetOf(equipment string, seats int, longHaul bool) Fleet {
	switch {
	case longHaul || dayplan.GateSizeOf(equipment, seats) == dayplan.GateWide:
		return Widebody
	case seats > 0 && seats < 100:
		return Regional
	}
	return Narrowbody
}

// Member is one crew member.
type Member struct {
	ID        string `json:"id"`
	Group     Group  `json:"group"`
	Base      string `json:"base"`
	Fleet     Fleet  `json:"fleet"`
	Seniority int    `json:"seniority"`
	Years     int    `json:"years"`
	// Reserve says the member holds a reserve line this month.
	Reserve bool `json:"reserve"`
	// Standby says the member was brought in for the day on top of the
	// roster: a volunteer on a day off, paid a premium to sit reserve.
	Standby bool `json:"standby,omitempty"`

	line pattern
	hist history

	// at is the airport where the member is when the ops day begins: where
	// the member's last duty or ride ended as it was flown, or the base.
	// It is "" for a member with no day before. out is the days of the
	// member's pairing so far: 0 at the base. Roster.land writes both, and
	// nothing else does (night.go).
	at  string
	out uint8
	// sent is the duty of today for which the member rode to the station
	// the day before, and "" for each other member. The join gives the
	// member that duty before it asks anybody (nightOf).
	sent string

	// The ops day: whether the member works it, the duty they fly, and
	// what happened.
	duty  string
	sick  bool
	short bool // the sick call comes after the roster is made
	// sickAt is the minute of a sick call that came while the day ran. It
	// is the zero time for a call that the day began with.
	sickAt  time.Time
	called  bool // a reserve called out
	junior  bool // assigned on a day off
	relieve bool // taken off the duty part way
}

// poolKey names one pool of interchangeable members.
type poolKey struct {
	base    string
	fleet   Fleet
	group   Group
	reserve bool
}

// dutyState is one duty as the roster staffed it.
type dutyState struct {
	sched   dayplan.DutyRef
	actual  crew.Duty
	crew    []int32
	off     []int32 // members relieved part way, sick or timed out
	called  []int32 // reserves called out to it
	failing []int32
	layover bool
	// short counts the flight attendants the duty flies without, seats
	// blocked.
	short int
	fleet Fleet
	base  string
	// reliefs are the callouts on the duty, in the order they were made.
	reliefs []relief
	pay     int64
	premium int64
	perDiem int64
	hotel   int64
	dirty   bool
	// why is why the roster gave the duty no whole crew, for a duty with a
	// position open (Assign).
	why string
	// end is the airport where the duty, as the roster's record has it,
	// leaves its crew (dayplan.DutyRef.Ends).
	end string
}

// relief is one callout: the reserves that took a duty over part way,
// the members they relieved, and when the reserves reported. at is the
// station where the reserves took the duty over: the members they
// relieved are there.
type relief struct {
	got, out []int32
	report   time.Time
	at       string
	// before is the legs that the crew flew before the callout and after
	// the callout before it: a member who stays on the duty has them in
	// the member's own duty (Check). A roster that starts again from a
	// saved day does not have them.
	before []crew.Leg
}

// flownBefore is the legs of the roster's record of a duty that its crew
// flew before a callout: those that are not legs of the callout, and that
// left before its first leg.
func flownBefore(ds *dutyState, d dayplan.DutyRef) []crew.Leg {
	if len(d.Duty.Legs) == 0 {
		return nil
	}
	var out []crew.Leg
	for _, l := range ds.actual.Legs {
		later := !l.Depart.Before(d.Duty.Legs[0].Depart)
		for _, g := range d.Duty.Legs {
			later = later || g.Flight == l.Flight
		}
		if !later {
			out = append(out, l)
		}
	}
	return out
}

// endOf is the airport where a duty leaves its crew, as the plan
// describes it.
func endOf(d dayplan.DutyRef) string {
	switch {
	case d.Ends != "":
		return d.Ends
	case len(d.Duty.Legs)+len(d.Later) > 0:
		return d.To
	}
	return d.From
}

// Roster is one carrier's crew.
type Roster struct {
	// whyNot is why the last relief of a duty that the roster refused was
	// refused, by the duty (WhyNoRelief).
	whyNot map[string]string
	// dayN is the number of the day of the world that the roster is in.
	// A roster turns its day when its carrier's operating day begins, and
	// that can be after the UTC day of the world has turned (NextDayOf).
	dayN      int
	Carrier   string
	Country   string
	Hub       string
	Bases     []string
	Contracts map[Unit]*Contract
	Members   []Member

	pools  map[poolKey][]int32
	cursor map[poolKey]int
	duties map[string]*dutyState
	byTail map[string][]string
	// Grievances are the day-off assignments the union grieved.
	Grievances int
	// Junior counts the day-off assignments made.
	Junior int
	// Standby counts members brought in for the day.
	Standby int
	byID    map[string]int32
	planned map[poolKey]int // members working today the schedule needs
	// flown is the block minutes that the roster's schedule flies for
	// each carrier that sells its flights, the roster's own carrier among
	// them, and flownAll is their sum.
	flown    map[string]int
	flownAll int
	// night is the join of the roster's day, and nil until it is made.
	// placed says the roster has had a day: each member has a place. cut
	// is the duties of a day as the plan cuts them, by the day's number
	// (night.go).
	night  *night
	placed bool
	cut    map[int][]jduty
	// ended is where the duty of a day that a state carried left each of
	// its members, by the member's place in the roster (Carry). The turn
	// of the day reads it, and the join of a day forgets it.
	ended map[int32]string
}

// share is the part of the roster's flying that it does for a carrier, by
// scheduled block minutes. The costs that belong to no duty, which are
// the reserves on call and the grievances, are divided by it.
func (r *Roster) share(carrier string) float64 {
	if r.flownAll == 0 {
		if carrier == r.Carrier {
			return 1
		}
		return 0
	}
	return float64(r.flown[carrier]) / float64(r.flownAll)
}

// Workforce is every carrier's roster that this machine staffs.
type Workforce struct {
	mu  sync.Mutex
	m   *world.Manifest
	day time.Time
	// od is the operating day of each carrier on day (dayplan.Days), and
	// behind says a carrier is still in the day before the UTC day.
	od     *dayplan.Days
	behind func(carrier string) bool
	dayN   int
	// Owns says which carriers this machine staffs; the plan falls back to
	// any crew and hub reserves for the rest.
	owns     func(string) bool
	rosters  map[string]*Roster
	carriers map[string]world.Carrier
	// flights are each carrier's flights that its own crews fly: the
	// flights that it flies for itself, and the flights that it flies for
	// another carrier (world.Flight.Operator).
	flights map[string][]world.Flight
	// operator is the carrier whose crews fly a line that another carrier
	// sells, by the line's carrier and tail. operators are the carriers
	// that fly for each carrier, and sellers the carriers that each
	// operator flies for.
	operator  map[string]string
	operators map[string][]string
	sellers   map[string][]string
	// copies counts the copies taken of this workforce (Clone). A copy is
	// made with the lock held.
	copies atomic.Int64
	// day0 is the calendar date of day 0 of the world, and the zero time
	// in a world with no calendar. flew says a flight of the day that ends
	// has flown. rideIdx is the flights of a day for a ride (night.go).
	day0    time.Time
	flew    func(world.Flight) (ok bool, out, in int)
	flown   func(carrier string) map[string]string
	rideIdx map[int]*rideIndex
}

// Copies is how many copies have been taken of this workforce.
func (w *Workforce) Copies() int64 { return w.copies.Load() }

// New is the workforce for a world's day. owns, when set, limits the
// rosters to the carriers this machine runs.
//
// A flight that one carrier flies for another (world.Flight.Operator) is
// staffed from the roster of the carrier that flies it, under that
// carrier's agreements. Each flight of an aircraft has one operator
// (world.FoldRegionals), so a duty has the crews of one carrier.
func New(m *world.Manifest, day time.Time, owns func(string) bool) *Workforce {
	w := &Workforce{m: m, day: day, od: dayplan.DaysOf(m, day), owns: owns, rosters: map[string]*Roster{}, carriers: map[string]world.Carrier{}, flights: map[string][]world.Flight{},
		operator: map[string]string{}, operators: map[string][]string{}, sellers: map[string][]string{}}
	// An operator that the world does not run has a roster too.
	for _, c := range m.Operators {
		w.carriers[c.Designator] = c
	}
	for _, c := range m.Carriers {
		w.carriers[c.Designator] = c
	}
	for _, f := range m.Flights {
		w.flights[f.FlownBy()] = append(w.flights[f.FlownBy()], f)
		if f.Operator == "" || f.Operator == f.Carrier {
			continue
		}
		// A flight with no tail is in no line, and the plan cuts no duty
		// for it.
		if _, ok := w.operator[lineOf(f.Carrier, f.Tail)]; !ok && f.Tail != "" {
			w.operator[lineOf(f.Carrier, f.Tail)] = f.Operator
		}
		w.operators[f.Carrier] = appendOnce(w.operators[f.Carrier], f.Operator)
		w.sellers[f.Operator] = appendOnce(w.sellers[f.Operator], f.Carrier)
	}
	for _, list := range w.operators {
		sort.Strings(list)
	}
	return w
}

// lineOf names a line: an aircraft's flights under the carrier that sells
// them.
func lineOf(carrier, tail string) string { return carrier + "/" + tail }

// staffs says this machine keeps a carrier's roster: the roster of a
// carrier that it runs, or of a carrier that flies for one that it runs.
func (w *Workforce) staffs(code string) bool {
	if w.owns == nil || w.owns(code) {
		return true
	}
	for _, seller := range w.sellers[code] {
		if w.owns(seller) {
			return true
		}
	}
	return false
}

// crew is the roster that staffs a line: the roster of the carrier that
// flies it. It is nil for a line of a carrier that this machine does not
// run. The caller holds w.mu.
func (w *Workforce) crew(carrier, tail string) *Roster {
	if w.owns != nil && !w.owns(carrier) {
		return nil
	}
	if op, ok := w.operator[lineOf(carrier, tail)]; ok {
		return w.roster(op)
	}
	return w.roster(carrier)
}

// crewOf is the same roster when it is built, and does not build it. The
// caller holds w.mu.
func (w *Workforce) crewOf(carrier, tail string) *Roster {
	if op, ok := w.operator[lineOf(carrier, tail)]; ok {
		return w.rosters[op]
	}
	return w.rosters[carrier]
}

// Day is the ops day and how many days the workforce has worked.
func (w *Workforce) Day() (time.Time, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.day, w.dayN
}

// roster is a carrier's roster, built on first use; nil for a carrier
// this machine does not staff. The caller holds w.mu.
func (w *Workforce) roster(code string) *Roster {
	if r, ok := w.rosters[code]; ok {
		return r
	}
	if !w.staffs(code) {
		w.rosters[code] = nil
		return nil
	}
	c, ok := w.carriers[code]
	if !ok {
		w.rosters[code] = nil
		return nil
	}
	r := w.build(c)
	w.rosters[code] = r
	return r
}

// Roster is a carrier's roster for reading; nil when not staffed here.
func (w *Workforce) Roster(code string) *Roster {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.roster(strings.ToUpper(code))
}

// BaseLines is the count of lines that makes a station a crew base of a
// carrier: that many lines or more begin their day at the station, and
// that many or more end it there. It is the model's number. A page of
// easyJet has "29 bases across Europe"
// (https://en.wikipedia.org/wiki/EasyJet, read on 1 January 2027), and no
// page that was read says what makes a station a base.
const BaseLines = 2

// bases are where the carrier keeps crews: its hub, and each station
// where BaseLines or more of its lines begin their day and BaseLines or
// more end it. A line is the flights of 1 aircraft under the carrier that
// sells them. The stations after the hub are in the order of their codes.
//
// Until 1 January 2027 the bases were the hub and no more than 2 stations
// with a tenth of the carrier's departures each. A carrier whose aircraft
// spend the night at 30 airports had 1 base, and a crew of that base began
// each duty at each of the 30.
func bases(c world.Carrier, fs []world.Flight) []string {
	first, last := map[string]world.Flight{}, map[string]world.Flight{}
	for _, f := range fs {
		if f.Tail == "" {
			continue
		}
		k := lineOf(f.Carrier, f.Tail)
		if g, ok := first[k]; !ok || f.DepMin < g.DepMin {
			first[k] = f
		}
		if g, ok := last[k]; !ok || f.DepMin > g.DepMin {
			last[k] = f
		}
	}
	begin, end := map[string]int{}, map[string]int{}
	for k := range first {
		begin[first[k].From]++
		end[last[k].To]++
	}
	var more []string
	for st, n := range begin {
		if st != c.Hub && n >= BaseLines && end[st] >= BaseLines {
			more = append(more, st)
		}
	}
	sort.Strings(more)
	return append([]string{c.Hub}, more...)
}

// complement is the crew a duty needs: two pilots, or three or four on an
// augmented long haul, and the cabin crew 121.391 requires for the seats
// plus what 121.467 needs for a scheduled duty over fourteen hours.
func complement(seats int, longHaul bool, block, duty time.Duration) map[Group]int {
	need := map[Group]int{Captain: 1, FirstOfficer: 1}
	if longHaul {
		need[FirstOfficer] = 2
		if block > 12*time.Hour {
			need[Captain] = 2
		}
	}
	fa := crew.MinFlightAttendants(max(seats, 1))
	switch {
	case duty > 18*time.Hour:
		fa += 3
	case duty > 16*time.Hour:
		fa += 2
	case duty > 14*time.Hour:
		fa++
	}
	need[FlightAttendant] = fa
	return need
}

// cabinExtra is how many flight attendants above the minimum a duty of
// that length carries.
func cabinExtra(duty time.Duration) int {
	switch {
	case duty > 18*time.Hour:
		return 3
	case duty > 16*time.Hour:
		return 2
	case duty > 14*time.Hour:
		return 1
	}
	return 0
}

func dutySpan(d crew.Duty) (block, length time.Duration) {
	if len(d.Legs) == 0 {
		return 0, 0
	}
	last := d.Legs[0].Arrive
	for _, l := range d.Legs {
		block += l.Arrive.Sub(l.Depart)
		if l.Arrive.After(last) {
			last = l.Arrive
		}
	}
	return block, last.Add(d.Release).Sub(d.Report)
}

// build sizes a carrier's roster from its schedule: for each base and
// fleet, the members a day's duties need, a sixth more for the ones who
// cannot fly a given duty, divided by the share of a line that is on, and
// the agreement's share of reserves on top.
func (w *Workforce) build(c world.Carrier) *Roster {
	fs := w.flights[c.Designator]
	if w.owns != nil {
		// A machine that runs some of the carriers that this one flies
		// for keeps the part of the roster that flies for them.
		var here []world.Flight
		for _, f := range fs {
			if w.owns(f.Carrier) {
				here = append(here, f)
			}
		}
		fs = here
	}
	r := &Roster{dayN: w.dayN, Carrier: c.Designator, Country: c.Country, Hub: c.Hub, Bases: bases(c, fs),
		Contracts: map[Unit]*Contract{}, pools: map[poolKey][]int32{}, cursor: map[poolKey]int{},
		duties: map[string]*dutyState{}, byTail: map[string][]string{}, byID: map[string]int32{}, planned: map[poolKey]int{}, flown: map[string]int{}}
	if w.behind != nil && w.behind(w.dayCarrier(c.Designator)) {
		// The carrier's day has not begun: the roster is in the day before.
		r.dayN--
	}
	for _, f := range fs {
		block := f.BlockMin
		if block <= 0 {
			block = f.ArrMin - f.DepMin
		}
		r.flown[f.Carrier] += block
		r.flownAll += block
	}
	for _, u := range []Unit{Pilots, FlightAttendants, Ground} {
		r.Contracts[u] = NewContract(c.Designator, c.Country, u, w.day)
	}
	// The day's duties as scheduled, the way the plan cuts them, give the
	// demand: a duty starting away from a base is flown by a crew of the
	// hub on a layover.
	need := map[poolKey]int{}
	hours := map[poolKey]time.Duration{}
	for _, d := range scheduledDutiesOf(fs, w.day, w.od) {
		base := r.baseFor(d.from)
		block, length := dutySpan(d.duty)
		fl := FleetOf(d.equipment, d.seats, d.long)
		for g, n := range complement(d.seats, d.long, block, length) {
			need[poolKey{base, fl, g, false}] += n
			hours[poolKey{base, fl, g, false}] += block * time.Duration(n)
		}
	}
	keys := make([]poolKey, 0, len(need))
	for k := range need {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j]) })
	seq := map[Group]int{}
	for _, k := range keys {
		r.planned[k] = need[k]
		c := r.Contracts[k.group.unit()]
		// A line is on four days in seven; a fifth more members than the
		// duties need work each day, for the ones who cannot fly a given
		// duty under the rules.
		line := (need[k]*6*7 + 5*4 - 1) / (5 * 4)
		if k.group != FlightAttendant {
			// A pool of pilots is also no smaller than its flying needs.
			// A pool sized by its duties alone gave the line holders of
			// long duties 180 block hours in 28 days, where the limit is
			// 100. The world flew 8 days on the past that the roster
			// began with, and then lost more flights to crew each day.
			line = max(line, int(math.Ceil(hours[k].Hours()*28/LineHours)))
		}
		reserves := max(1, int(float64(line)*c.ReserveShare+0.5))
		for i := 0; i < line+reserves; i++ {
			seq[k.group]++
			id := fmt.Sprintf("%s-%s-%05d", r.Carrier, k.group.code(), seq[k.group])
			m := Member{ID: id, Group: k.group, Base: k.base, Fleet: k.fleet, Reserve: i >= line,
				Years: 1 + int(draw(id, "years")*24)}
			n := i
			if m.Reserve {
				n = i - line
			}
			m.line = linePattern(n)
			m.hist = synthesise(id, m.line, r.dayN, m.Reserve, w.clockOf(r.Carrier))
			r.add(m)
		}
	}
	r.rank()
	r.today(r.dayN)
	return r
}

func (r *Roster) add(m Member) int32 {
	idx := int32(len(r.Members))
	r.Members = append(r.Members, m)
	r.byID[m.ID] = idx
	k := poolKey{m.Base, m.Fleet, m.Group, m.Reserve}
	r.pools[k] = append(r.pools[k], idx)
	return idx
}

// rank numbers each position's seniority by years of service.
func (r *Roster) rank() {
	byGroup := map[Group][]int32{}
	for i := range r.Members {
		byGroup[r.Members[i].Group] = append(byGroup[r.Members[i].Group], int32(i))
	}
	for _, idx := range byGroup {
		sort.Slice(idx, func(a, b int) bool {
			ma, mb := r.Members[idx[a]], r.Members[idx[b]]
			if ma.Years != mb.Years {
				return ma.Years > mb.Years
			}
			return ma.ID < mb.ID
		})
		for n, i := range idx {
			r.Members[i].Seniority = n + 1
		}
	}
}

// LineHours is the block hours that a pool of pilots is sized for: what
// a line holder flies in 28 days, on average, when the pool's flying is
// spread over its line holders. 14 CFR 117.23(b) allows 100 hours in 672
// consecutive hours and 1,000 in 365 days. 70 in 28 days is 913 in a
// year, and it leaves room for a pilot whose duties are the long ones of
// the pool.
const LineHours = 70

// shortNotice is the share of sick calls that come at report, after the
// roster is made, rather than the evening before.
const shortNotice = 0.08

// today draws the ops day's sick calls: most come the evening before and
// keep the member off the roster; a few come at report.
func (r *Roster) today(dayN int) {
	d := itoaN(dayN)
	for i := range r.Members {
		m := &r.Members[i]
		m.duty, m.called, m.junior, m.relieve = "", false, false, false
		rate := r.Contracts[m.Group.unit()].SickToday()
		m.sick = draw(m.ID, d, "sick") < rate
		m.short = m.sick && draw(m.ID, d, "short") < shortNotice
	}
}

// baseFor is the crew base that flies a duty starting at the station: the
// station itself when it is one, else the hub, on a layover.
func (r *Roster) baseFor(station string) string {
	for _, b := range r.Bases {
		if b == station {
			return b
		}
	}
	return r.Hub
}

// IsBase says the station is a crew base.
func (r *Roster) IsBase(station string) bool {
	for _, b := range r.Bases {
		if b == station {
			return true
		}
	}
	return false
}

// schedDuty is a duty as the schedule cuts it, for sizing.
type schedDuty struct {
	from string
	// equipment is the aircraft type of the first leg and seats the most
	// seats of a leg, as the plan's duty has them (dayplan.DutyRef).
	equipment string
	seats     int
	long      bool
	duty      crew.Duty
}

// dayCarrier is the carrier whose operating day a roster has: the
// roster's own carrier, and for an operator that sells no flight of its
// own, or has no day of its own, the first carrier that it flies for
// whose day does not begin at 00:00 UTC.
func (w *Workforce) dayCarrier(code string) string {
	if _, sells := w.carriers[code]; !sells || w.od.Begins(code) == 0 {
		for _, seller := range w.sellers[code] {
			if w.od.Begins(seller) != 0 {
				return seller
			}
		}
	}
	return code
}

// clockOf gives the minute of a carrier's operating day at which the
// clock that its crews live by has a time of day: the clock of the
// carrier's hub in a schedule by the local clock, and the UTC clock in a
// schedule by the UTC clock, where the minute is the time of day. An
// operator has the day and the clock of its day carrier.
func (w *Workforce) clockOf(code string) func(clock int) int {
	if !w.od.Local {
		return func(clock int) int { return clock }
	}
	of := w.dayCarrier(code)
	hub := w.carriers[of].Hub
	return func(clock int) int { return w.od.LocalMinute(of, hub, clock) }
}

// scheduledDuties cuts each tail's day the way the plan does, as
// scheduled, so the roster is sized for the duties it will be asked for.
//
// The duties are the plan's own (dayplan.Duties): a line is an aircraft's
// flights under the carrier that sells them, and a crew can change from
// one aircraft to another. Until 24 December 2026 this function cut each
// line again by the plan's rule, and each duty had the legs of 1 aircraft.
func scheduledDuties(fs []world.Flight, day time.Time) []schedDuty {
	return scheduledDutiesOf(fs, day, dayplan.DaysOf(&world.Manifest{}, day))
}

// scheduledDutiesOf is scheduledDuties for the operating days of the
// schedule's carriers: a crew reports by the clock that the plan gives it.
func scheduledDutiesOf(fs []world.Flight, day time.Time, od *dayplan.Days) []schedDuty {
	at := func(min int) time.Time { return day.Add(time.Duration(min) * time.Minute) }
	var out []schedDuty
	for _, legs := range dayplan.DutiesOf(fs, od) {
		d := schedDuty{from: legs[0].From, equipment: legs[0].Equipment, long: len(legs) == 1 && legs[0].ArrMin-legs[0].DepMin >= dayplan.LongHaulMin,
			duty: crew.Duty{Rules: crew.Part117, Report: od.Report(legs[0].Carrier, legs[0].DepMin), Release: dayplan.Release}}
		for _, f := range legs {
			d.duty.Legs = append(d.duty.Legs, crew.Leg{Depart: at(f.DepMin), Arrive: at(f.ArrMin)})
			d.seats = max(d.seats, f.Seats)
		}
		out = append(out, d)
	}
	return out
}

// augmented are the rules a long-haul duty is checked under. Part 117's
// Table C, the augmented crew's limits by rest facility and crew size, is
// not transcribed in jetway, so the duty's own length is not limited
// here; the cumulative limits and the rest rules apply as they do to any
// duty.
var augmented = func() crew.Rules {
	r := crew.Part117
	r.FDP = func(int, int) [6]float64 { return [6]float64{24, 24, 24, 24, 24, 24} }
	r.FlightTime = func(int, int) float64 { return 24 }
	return r
}()

func rulesFor(long bool) crew.Rules {
	if long {
		return augmented
	}
	return crew.Part117
}

// legal says whether a member may fly the duty.
func (w *Workforce) legal(m *Member, d dayplan.DutyRef, scheduled bool) crew.Verdict {
	v := view{h: &m.hist, day: w.day}
	if scheduled && !w.rested(m, d.Duty.Report) {
		// The rest of a night, for each position (NightRest).
		return crew.Verdict{Reason: fmt.Sprintf("rest of %s before report, under the %s of a night", d.Duty.Report.Sub(w.released(m)).Round(time.Minute), NightRest)}
	}
	if m.Group == FlightAttendant {
		if !scheduled {
			// 121.467(b)(14): a cabin crew is not over its limit when the
			// day runs late; the schedule was legal or they were not on it.
			return crew.Verdict{Legal: true}
		}
		_, length := dutySpan(d.Duty)
		return crew.Part121Cabin.Admits(v, d.Duty, cabinExtra(length), true)
	}
	duty := d.Duty
	duty.Rules = rulesFor(d.LongHaul)
	return duty.Admits(v)
}

// pick finds a member for a position: the line first, in turn, so the
// flying spreads; the reserves next, which is open time covered before the
// day; a member on a day off last, at the agreement's premium.
func (w *Workforce) pick(r *Roster, base string, fl Fleet, g Group, d dayplan.DutyRef) (int32, string) {
	dayN := r.dayN
	try := func(k poolKey, eligible func(m *Member) bool) int32 {
		pool := r.pools[k]
		if len(pool) == 0 {
			return -1
		}
		start := r.cursor[k] % len(pool)
		for n := 0; n < len(pool); n++ {
			i := pool[(start+n)%len(pool)]
			m := &r.Members[i]
			if m.duty != "" || m.called || (m.sick && !m.short) || !r.home(m) || !eligible(m) {
				// A member who is away is not in the pool of the base.
				continue
			}
			if !w.legal(m, d, true).Legal {
				continue
			}
			r.cursor[k] = (start + n + 1) % len(pool)
			return i
		}
		return -1
	}
	line := poolKey{base, fl, g, false}
	if i := try(line, func(m *Member) bool { return m.line.On(dayN) }); i >= 0 {
		return i, "line"
	}
	if i := try(poolKey{base, fl, g, true}, func(m *Member) bool { return m.line.On(dayN) || m.Standby }); i >= 0 {
		r.Members[i].called = true
		return i, "reserve"
	}
	if r.Contracts[g.unit()].JuniorAllowed {
		if i := try(line, func(m *Member) bool { return !m.line.On(dayN) }); i >= 0 {
			r.Members[i].junior = true
			r.Junior++
			if draw(r.Members[i].ID, itoaN(dayN), "grieve") < r.Contracts[g.unit()].GrievanceOdds() {
				r.Grievances++
			}
			return i, "junior"
		}
	}
	return -1, ""
}

// Assign implements dayplan.Staff.
func (w *Workforce) Assign(d dayplan.DutyRef) (bool, string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.crew(d.Carrier, d.Tail)
	if r == nil {
		return true, ""
	}
	id := d.ID()
	if old, ok := r.duties[id]; ok {
		// A duty keeps the crew that it was given. Until 23 December 2026
		// a line that was worked again was staffed again from its first
		// leg: the crews of duties that had flown changed, and so did the
		// crews of every duty that the next member in turn would have
		// had.
		if len(old.crew) > 0 {
			if len(r.lack(old)) == 0 {
				return true, ""
			}
			// A position is open. The members who are at the station stay
			// on the duty, and the answer is the one that the roster gave.
			return false, old.why
		}
		r.free(old)
	}
	block, length := dutySpan(d.Duty)
	fl := FleetOf(d.Equipment, d.Seats, d.LongHaul)
	base := r.baseFor(d.From)
	night := w.nightOf(r)
	ds := &dutyState{sched: d, actual: d.Duty, end: endOf(d), layover: base != d.From, fleet: fl, base: base, dirty: true}
	need := complement(d.Seats, d.LongHaul, block, length)
	// The pool of a base is at the base. On the first day of a roster no
	// member has a place, and each begins where the duty begins.
	pool := r.IsBase(d.From) || !r.placed
	for _, g := range []Group{Captain, FirstOfficer, FlightAttendant} {
		for n := 0; n < need[g]; n++ {
			// The members whom the night left at the station, and then
			// the pool of the base when the station is that base.
			i := w.present(r, night, d, fl, g)
			if i >= 0 && r.Members[i].Reserve {
				r.Members[i].called = true
			}
			if i < 0 && pool {
				i, _ = w.pick(r, base, fl, g, d)
			}
			if i < 0 && pool {
				r.free(ds)
				return false, fmt.Sprintf("no legal %s at %s for the %s duty", g, base, d.Duty.Report.Add(dayplan.ReportLead).Format("1504"))
			}
			if i < 0 {
				// The station is no base: the position is open, and the
				// other positions are asked. The first that is open says
				// why.
				if ds.why == "" {
					ds.why = w.whyOpen(r, night, d, fl, g, base)
				}
				continue
			}
			r.Members[i].duty = id
			ds.crew = append(ds.crew, i)
		}
	}
	if ds.why != "" {
		// A duty with a position open is not a duty with no crew. The
		// members who are at the station are on it, and a member of a base
		// who rides there takes the open position (Position). The plan
		// does not fly the duty as it stands.
		if len(ds.crew) > 0 {
			r.duties[id] = ds
			tailKey := d.Carrier + "/" + d.Tail
			r.byTail[tailKey] = appendOnce(r.byTail[tailKey], id)
		}
		return false, ds.why
	}
	r.duties[id] = ds
	tailKey := d.Carrier + "/" + d.Tail
	r.byTail[tailKey] = appendOnce(r.byTail[tailKey], id)
	return true, ""
}

func appendOnce(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}

// free lets a duty's members go, as if it had never been staffed.
func (r *Roster) free(ds *dutyState) {
	for _, set := range [][]int32{ds.crew, ds.off, ds.called} {
		for _, i := range set {
			m := &r.Members[i]
			m.duty, m.relieve = "", false
			if m.junior {
				m.junior = false
				r.Junior--
			}
			if m.Reserve {
				m.called = false
			}
		}
	}
	ds.crew, ds.off, ds.called = nil, nil, nil
}

// Check implements dayplan.Staff.
func (w *Workforce) Check(d dayplan.DutyRef) crew.Verdict {
	w.mu.Lock()
	defer w.mu.Unlock()
	fallback := func() crew.Verdict {
		if d.LongHaul {
			return crew.Verdict{Legal: true}
		}
		return d.Duty.Check()
	}
	r := w.crew(d.Carrier, d.Tail)
	if r == nil {
		return fallback()
	}
	ds, ok := r.duties[d.ID()]
	if !ok {
		return fallback()
	}
	// The record of the duty as the day flies it: the legs of the check,
	// and the legs that the crew then flies on another aircraft. The
	// record stands when the line of that aircraft gave it (DutyRef.Kept).
	if !d.Kept {
		ds.actual, ds.end = d.Duty, endOf(d)
		if len(d.Later) > 0 {
			ds.actual.Legs = append(append([]crew.Leg(nil), d.Duty.Legs...), d.Later...)
		}
	}
	ds.dirty = true
	ds.failing = ds.failing[:0]
	// Short-notice sick calls are found at report, by the crew scheduled.
	// A pilot must be replaced. A flight attendant need not: while another
	// remains, the flight goes one short with seats blocked, as carriers
	// do, and the sick member comes off the duty.
	if d.Relief == 0 {
		var sick []string
		var cabinSick []int32
		cabin := 0
		for _, i := range ds.crew {
			m := &r.Members[i]
			if m.Group == FlightAttendant {
				cabin++
			}
			if !m.sick || !m.short {
				continue
			}
			if m.Group == FlightAttendant {
				cabinSick = append(cabinSick, i)
				continue
			}
			ds.failing = append(ds.failing, i)
			sick = append(sick, string(m.Group)+" "+m.ID)
		}
		if len(cabinSick) > 0 && len(cabinSick) < cabin {
			keep := ds.crew[:0]
			for _, i := range ds.crew {
				off := false
				for _, j := range cabinSick {
					off = off || i == j
				}
				if off {
					r.Members[i].relieve = true
					ds.off = append(ds.off, i)
					ds.short++
				} else {
					keep = append(keep, i)
				}
			}
			ds.crew = keep
		} else if len(cabinSick) > 0 {
			for _, i := range cabinSick {
				ds.failing = append(ds.failing, i)
				sick = append(sick, string(r.Members[i].Group)+" "+r.Members[i].ID)
			}
		}
		if len(sick) > 0 {
			return crew.Verdict{Reason: strings.Join(sick, ", ") + " called in sick"}
		}
	}
	var out crew.Verdict
	out.Legal = true
	for _, i := range ds.crew {
		m := &r.Members[i]
		if m.Group == FlightAttendant {
			continue
		}
		// A pilot who was on the duty before its last callout reported
		// before the members who came at that callout, and flew the legs
		// before it: the duty of that pilot is from the pilot's own report,
		// with those legs. Until 1 January 2027 each leg after a callout
		// was held against the report of the members who came, with the
		// legs from the callout on. A pilot who reported at 2316 flew to
		// 1224 behind a member who was sent, 803 minutes with a limit of
		// 720. A first officer who stayed when a reserve captain came flew
		// a fifth leg to 2217, 911 minutes after the report, with a limit
		// of 870 for 5 legs.
		mine := d
		if d.Relief > 0 && ds.came(i) < len(ds.reliefs) {
			mine = ds.own(i, d, nil)
		}
		v := w.legal(m, mine, false)
		if v.Extended {
			out.Extended = true
		}
		if !v.Legal {
			ds.failing = append(ds.failing, i)
			if out.Legal {
				out = v
				out.Reason = string(m.Group) + " " + m.ID + ": " + v.Reason
			}
		}
	}
	return out
}

// own is the duty of a member who is on a duty after a callout at which
// the member did not come, as the member flies it: d, which has the legs
// from the last callout on, with the report of the member and the legs
// that the member flew before. more is the legs of the crew before a
// callout that the roster is about to make.
func (ds *dutyState) own(i int32, d dayplan.DutyRef, more []crew.Leg) dayplan.DutyRef {
	n := ds.came(i)
	d.Duty.Report = ds.sched.Duty.Report
	if n > 0 {
		d.Duty.Report = ds.reliefs[n-1].report
	}
	var legs []crew.Leg
	for _, rl := range ds.reliefs[n:] {
		legs = append(legs, rl.before...)
	}
	d.Duty.Legs = append(append(legs, more...), d.Duty.Legs...)
	return d
}

// came is the number of the callout at which a member came on the duty,
// from 1: a reserve, or a member whom the plan sent from a crew base. It
// is 0 for a member of the crew that the roster first gave the duty.
func (ds *dutyState) came(i int32) int {
	at := 0
	for n, rl := range ds.reliefs {
		for _, j := range rl.got {
			if j == i {
				at = n + 1
			}
		}
	}
	return at
}

// Could implements dayplan.Staff: the verdict of Check for the duty, and
// the roster is as it was. The members are those who fly the duty after
// d.Relief callouts: each later callout is taken back for the question,
// with the reserves off and the members that they relieved on. The plan
// asks it about a crew that could keep its aircraft, and a callout that
// the other aircraft's line made for the duty must not decide the answer.
func (w *Workforce) Could(d dayplan.DutyRef) crew.Verdict {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.crew(d.Carrier, d.Tail)
	var ds *dutyState
	if r != nil {
		ds = r.duties[d.ID()]
	}
	if ds == nil {
		if d.LongHaul {
			return crew.Verdict{Legal: true}
		}
		return d.Duty.Check()
	}
	members := append([]int32(nil), ds.crew...)
	for n := len(ds.reliefs) - 1; n >= d.Relief && n >= 0; n-- {
		members = append(without(members, ds.reliefs[n].got), ds.reliefs[n].out...)
	}
	// A pilot who called in sick at report cannot fly, and neither can a
	// cabin with every member sick: see Check.
	if d.Relief == 0 {
		var sick []string
		cabin, cabinSick := 0, 0
		for _, i := range members {
			m := &r.Members[i]
			switch {
			case m.Group != FlightAttendant && m.sick && m.short:
				sick = append(sick, string(m.Group)+" "+m.ID)
			case m.Group == FlightAttendant:
				cabin++
				if m.sick && m.short {
					cabinSick++
				}
			}
		}
		if cabin > 0 && cabinSick == cabin {
			sick = append(sick, "each flight attendant")
		}
		if len(sick) > 0 {
			return crew.Verdict{Reason: strings.Join(sick, ", ") + " called in sick"}
		}
	}
	out := crew.Verdict{Legal: true}
	for _, i := range members {
		m := &r.Members[i]
		if m.Group == FlightAttendant {
			continue
		}
		v := w.legal(m, d, false)
		if v.Extended {
			out.Extended = true
		}
		if !v.Legal && out.Legal {
			out = v
			out.Reason = string(m.Group) + " " + m.ID + ": " + v.Reason
		}
	}
	return out
}

// Flown implements dayplan.Staff: the duty as its crew has flown it is
// the roster's record of the duty.
func (w *Workforce) Flown(d dayplan.DutyRef) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.crewOf(d.Carrier, d.Tail)
	if r == nil {
		return
	}
	if ds, ok := r.duties[d.ID()]; ok {
		ds.actual, ds.end, ds.dirty = d.Duty, endOf(d), true
	}
}

// Reserve implements dayplan.Staff: every member the last check found
// unable to fly is replaced by a reserve on call at the station, which
// must be a crew base, of the same fleet and position and legal for the
// rest of the duty. All of them or none.
func (w *Workforce) Reserve(d dayplan.DutyRef, station string) bool {
	return w.relieve(d, station)
}

// Position implements dayplan.Staff: the same, with reserves on call at
// another crew base, who ride a flight to the station. d carries the
// duty from the time they report for that flight.
func (w *Workforce) Position(d dayplan.DutyRef, base string) bool {
	return w.relieve(d, base)
}

// noRelief keeps why no reserve of a pool takes a position of a duty: the
// count of the reserves of the base for the position, and what each one
// that is not free is. A reserve who is sick, called out or on a day off
// is not asked. A reserve who is free and whom the limits of the duty do
// not admit is counted with the limit. The caller holds the lock.
//
// Until 1 January 2027 the plan said "no reserve at LGW can fly the rest
// of the duty" for each of these. After a sick-out of 1 member in 2 at
// easyJet that was the answer to 107 of 134 calls, and in each that was
// looked at no reserve was over a limit: none was free.
func (w *Workforce) noRelief(r *Roster, d dayplan.DutyRef, k poolKey) {
	n, sick, busy, off, over, limit := 0, 0, 0, 0, 0, ""
	for _, j := range r.pools[k] {
		m := &r.Members[j]
		n++
		switch {
		case m.sick:
			sick++
		case m.called || m.duty != "":
			busy++
		case !(m.line.On(r.dayN) || m.Standby):
			off++
		default:
			if v := w.legal(m, d, true); !v.Legal {
				over++
				limit = v.Reason
			}
		}
	}
	why := fmt.Sprintf("no reserve %s of %s is free for the duty: of %d, %d sick, %d called out, %d on a day off", k.group, k.base, n, sick, busy, off)
	if over > 0 {
		why += fmt.Sprintf(", %d over a limit of the duty (%s)", over, limit)
	}
	if n == 0 {
		why = fmt.Sprintf("%s has no reserve %s for the type of the flight", k.base, k.group)
	}
	if r.whyNot == nil {
		r.whyNot = map[string]string{}
	}
	r.whyNot[d.ID()] = why
}

// WhyNoRelief is why the roster last refused a reserve crew of a base for
// a duty (Reserve and Position), in words for a person, or "" when it
// refused none.
func (w *Workforce) WhyNoRelief(d dayplan.DutyRef) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if r := w.crew(d.Carrier, d.Tail); r != nil {
		return r.whyNot[d.ID()]
	}
	return ""
}

// relieve replaces members of a duty with reserves on call at a crew base.
func (w *Workforce) relieve(d dayplan.DutyRef, base string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.crew(d.Carrier, d.Tail)
	if r == nil {
		return false
	}
	if !r.IsBase(base) {
		return false
	}
	ds, ok := r.duties[d.ID()]
	if !ok || len(ds.crew) == 0 || (d.Whole && len(r.lack(ds)) > 0) {
		// The roster gave the duty no whole crew: its own base had no
		// legal member for a position, or a position is open at a station
		// that is no base. Members of the base that is asked take each
		// position that is open. Until 31 December 2026 the answer was no:
		// a relief replaced members of a crew, and this duty had none.
		return d.Whole && w.wholeCrew(r, d, base)
	}
	failing := append([]int32(nil), ds.failing...)
	switch {
	case d.Whole:
		// Nobody of the crew is at the station.
		failing = append([]int32(nil), ds.crew...)
	case len(failing) == 0:
		for _, i := range ds.crew {
			if r.Members[i].Group != FlightAttendant {
				failing = append(failing, i)
			}
		}
	default:
		// A pilot who stays flies the rest of the duty as d has it, with
		// the wait for the reserve: the pilot's own duty, from the pilot's
		// own report, must still be within its limits. A pilot for whom it
		// is not comes off with the others, and a reserve takes that
		// position too. Until 1 January 2027 nobody asked: a first officer
		// who was legal at the gate flew behind a reserve captain who came
		// 90 minutes later, 41 minutes over the limit.
		before := flownBefore(ds, d)
		for _, i := range ds.crew {
			m := &r.Members[i]
			stays := m.Group != FlightAttendant
			for _, j := range failing {
				stays = stays && j != i
			}
			if stays && !w.legal(m, ds.own(i, d, before), false).Legal {
				failing = append(failing, i)
			}
		}
	}
	var got []int32
	for _, i := range failing {
		g := r.Members[i].Group
		found := int32(-1)
		k := poolKey{base, ds.fleet, g, true}
		for _, j := range r.pools[k] {
			m := &r.Members[j]
			if m.called || m.duty != "" || m.sick || !r.home(m) || !(m.line.On(r.dayN) || m.Standby) {
				continue
			}
			if !w.legal(m, d, true).Legal {
				continue
			}
			found = j
			break
		}
		if found < 0 {
			w.noRelief(r, d, k)
			for _, j := range got {
				r.Members[j].called, r.Members[j].duty = false, ""
			}
			return false
		}
		r.Members[found].called = true
		r.Members[found].duty = d.ID()
		got = append(got, found)
	}
	// The relieved come off the duty; the reserves go on.
	keep := ds.crew[:0]
	for _, i := range ds.crew {
		off := false
		for _, f := range failing {
			if f == i {
				off = true
			}
		}
		if off {
			r.Members[i].relieve = true
			ds.off = append(ds.off, i)
		} else {
			keep = append(keep, i)
		}
	}
	ds.crew = append(keep, got...)
	ds.called = append(ds.called, got...)
	ds.reliefs = append(ds.reliefs, relief{got: got, out: failing, report: d.Duty.Report, at: crewPlace(d), before: flownBefore(ds, d)})
	ds.failing = nil
	ds.dirty = true
	return true
}

// wholeCrew gives a duty that has no crew a crew, with reserves of a crew
// base that is asked. The duty's own base lacks a legal member for 1
// position or more (Assign). Each position is filled by a member of the
// duty's own base who is free and legal, where it has one: a member of the
// line who works today, and then a reserve on call. A position that the
// own base cannot fill has a reserve who is on call at the base that is
// asked. Each member is of the duty's fleet, not called, not sick and
// legal for the duty as d has it. All of the positions or none.
//
// The members are looked for in the order of the roster, and no member
// is brought in from a day off: the plan takes the crew back and asks
// again each time it works the line (Rewind), and the answer is the same
// each time. The crew is 1 callout of the duty. The caller holds the
// lock.
func (w *Workforce) wholeCrew(r *Roster, d dayplan.DutyRef, base string) bool {
	id := d.ID()
	block, length := dutySpan(d.Duty)
	fl := FleetOf(d.Equipment, d.Seats, d.LongHaul)
	own := r.baseFor(d.From)
	free := func(k poolKey) int32 {
		if k.base != base && k.base != d.From {
			// The members of the duty's own base are not at a station that
			// is no base, and nobody asked them to ride there.
			return -1
		}
		for _, j := range r.pools[k] {
			m := &r.Members[j]
			if m.called || m.duty != "" || m.sick || !r.home(m) || !(m.line.On(r.dayN) || (k.reserve && m.Standby)) {
				continue
			}
			if w.legal(m, d, true).Legal {
				return j
			}
		}
		return -1
	}
	// The members of the duty who are at its station stay on it, when the
	// limits of each still hold at the times that d has. A pilot over a
	// limit comes off, and that position is open too.
	var kept, dropped []int32
	have := map[Group]int{}
	if ds := r.duties[id]; ds != nil {
		// The members who are there reported when the duty began, and not
		// when those who come report for their ride: their duty is from
		// that report to the end of the legs as d has them, with the wait.
		before := flownBefore(ds, d)
		// A member stays only when the member is at the station of the
		// leg. A leg of the duty that did not fly left its members where
		// it began (crewPlace): they come off, and each position is open.
		// Until 1 January 2027 nobody asked where they were. On that day a
		// release gate had 2 flight attendants who were at Nuremberg on
		// AF29 from Paris: their duty began at Nuremberg with a position
		// open, its first leg did not fly, and a reserve took that
		// position at Paris.
		here := crewPlace(d) == d.From
		for _, i := range ds.crew {
			// A member who called in sick does not fly, and that position
			// is open too: the check of a duty at its report finds a call
			// only for the crew that the roster first gave it.
			if m := &r.Members[i]; !here || m.sick || (m.Group != FlightAttendant && !w.legal(m, ds.own(i, d, before), false).Legal) {
				dropped = append(dropped, i)
				continue
			}
			kept = append(kept, i)
			have[r.Members[i].Group]++
		}
	}
	need := complement(d.Seats, d.LongHaul, block, length)
	var got []int32
	for _, g := range []Group{Captain, FirstOfficer, FlightAttendant} {
		for n := have[g]; n < need[g]; n++ {
			found := free(poolKey{own, fl, g, false})
			if found < 0 {
				found = free(poolKey{own, fl, g, true})
			}
			if found < 0 && base != own {
				found = free(poolKey{base, fl, g, true})
			}
			if found < 0 {
				w.noRelief(r, d, poolKey{base, fl, g, true})
				for _, j := range got {
					r.Members[j].called, r.Members[j].duty = false, ""
				}
				return false
			}
			m := &r.Members[found]
			m.called, m.duty = m.Reserve, id
			got = append(got, found)
		}
	}
	ds := r.duties[id]
	if ds == nil {
		ds = &dutyState{sched: d, fleet: fl, base: own, layover: own != d.From}
		r.duties[id] = ds
		tailKey := d.Carrier + "/" + d.Tail
		r.byTail[tailKey] = appendOnce(r.byTail[tailKey], id)
	}
	before := flownBefore(ds, d)
	ds.actual, ds.end = d.Duty, endOf(d)
	ds.crew = append(append([]int32(nil), kept...), got...)
	for _, i := range dropped {
		r.Members[i].relieve = true
		ds.off = append(ds.off, i)
	}
	for _, j := range got {
		if r.Members[j].called {
			ds.called = append(ds.called, j)
		}
	}
	ds.reliefs = append(ds.reliefs, relief{got: got, out: dropped, report: d.Duty.Report, at: crewPlace(d), before: before})
	ds.failing = nil
	ds.dirty = true
	return true
}

// SickSince is the minute from which the roster knows that the members
// of a duty who cannot fly are sick: the last of their sick calls. It says
// no when the last check of the duty found a member who cannot fly for
// another cause, or when a call was not made while the day ran. The plan
// asks it when it calls a reserve: the callout counts from that minute.
func (w *Workforce) SickSince(d dayplan.DutyRef) (time.Time, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.crew(d.Carrier, d.Tail)
	if r == nil {
		return time.Time{}, false
	}
	ds, ok := r.duties[d.ID()]
	if !ok || len(ds.failing) == 0 {
		return time.Time{}, false
	}
	var since time.Time
	for _, i := range ds.failing {
		m := &r.Members[i]
		if !m.sick || m.sickAt.IsZero() {
			return time.Time{}, false
		}
		if m.sickAt.After(since) {
			since = m.sickAt
		}
	}
	return since, true
}

// Base implements dayplan.Staff. The bases are those of the carrier that
// flies the aircraft.
func (w *Workforce) Base(carrier, tail, station string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.crew(carrier, tail)
	return r != nil && r.IsBase(station)
}

// BaseFor implements dayplan.Staff.
func (w *Workforce) BaseFor(carrier, tail, station string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if r := w.crew(carrier, tail); r != nil {
		return r.baseFor(station)
	}
	return ""
}

// Ferry implements dayplan.Staff: reserve pilots at a crew base take a
// ferry as a duty of its own. They are the pilots that a leg of its
// length needs: 2, and relief pilots for a long ferry.
func (w *Workforce) Ferry(d dayplan.DutyRef, base string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	// The pilots are of the carrier that flies the aircraft: a regional
	// carrier's own, for an aircraft that it flies for another.
	r := w.crew(d.Carrier, d.Tail)
	if r == nil || !r.IsBase(base) {
		return false
	}
	id := d.ID()
	if old, ok := r.duties[id]; ok {
		r.free(old)
		delete(r.duties, id)
	}
	fl := FleetOf(d.Equipment, d.Seats, d.LongHaul)
	ds := &dutyState{sched: d, actual: d.Duty, end: endOf(d), layover: base != d.From, fleet: fl, base: base, dirty: true}
	block, length := dutySpan(d.Duty)
	need := complement(d.Seats, d.LongHaul, block, length)
	for _, g := range []Group{Captain, FirstOfficer} {
		for n := 0; n < need[g]; n++ {
			found := int32(-1)
			for _, j := range r.pools[poolKey{base, fl, g, true}] {
				m := &r.Members[j]
				if m.called || m.duty != "" || m.sick || !r.home(m) || !(m.line.On(r.dayN) || m.Standby) {
					continue
				}
				if !w.legal(m, d, true).Legal {
					continue
				}
				found = j
				break
			}
			if found < 0 {
				r.free(ds)
				return false
			}
			r.Members[found].called, r.Members[found].duty = true, id
			ds.crew = append(ds.crew, found)
			ds.called = append(ds.called, found)
		}
	}
	r.duties[id] = ds
	tailKey := d.Carrier + "/" + d.Tail
	r.byTail[tailKey] = appendOnce(r.byTail[tailKey], id)
	return true
}

// Unassign implements dayplan.Staff: a duty's crew goes back to the
// roster, and the duty is forgotten.
func (w *Workforce) Unassign(d dayplan.DutyRef) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.crewOf(d.Carrier, d.Tail)
	if r == nil {
		return
	}
	id := d.ID()
	if ds, ok := r.duties[id]; ok {
		r.free(ds)
		delete(r.duties, id)
	}
	key := d.Carrier + "/" + d.Tail
	list := r.byTail[key][:0]
	for _, x := range r.byTail[key] {
		if x != id {
			list = append(list, x)
		}
	}
	r.byTail[key] = list
}

// without is a list with some members taken out.
func without(list, out []int32) []int32 {
	keep := list[:0]
	for _, i := range list {
		gone := false
		for _, j := range out {
			gone = gone || i == j
		}
		if !gone {
			keep = append(keep, i)
		}
	}
	return keep
}

// Rewind implements dayplan.Staff: the callouts on a duty after the first
// keep of them are forgotten. The reserves go back on call, and the
// members they relieved go back on the duty. The plan then works the
// duty's legs that are still to come, and calls a reserve again where one
// is needed. The crew that Assign named is not changed.
func (w *Workforce) Rewind(d dayplan.DutyRef, keep int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.crewOf(d.Carrier, d.Tail)
	if r == nil {
		return
	}
	ds, ok := r.duties[d.ID()]
	if !ok || len(ds.reliefs) <= keep {
		return
	}
	for n := len(ds.reliefs) - 1; n >= keep; n-- {
		rl := ds.reliefs[n]
		for _, j := range rl.got {
			r.Members[j].called, r.Members[j].duty = false, ""
		}
		ds.crew, ds.called = without(ds.crew, rl.got), without(ds.called, rl.got)
		for _, j := range rl.out {
			r.Members[j].relieve = false
		}
		ds.off = without(ds.off, rl.out)
		ds.crew = append(ds.crew, rl.out...)
	}
	ds.reliefs = ds.reliefs[:keep]
	ds.failing = nil
	ds.dirty = true
}

// AddStandby brings members in for the day at a base: volunteers on a day
// off who sit reserve at the agreement's premium. It returns how many
// crews came. See Standby for the limit.
func (w *Workforce) AddStandby(carrier, base string, n int) int {
	came, _ := w.Standby(carrier, base, n)
	return came
}

// dayOff is the members of a base, a fleet and a position who are on a
// day off and can come in: with no duty of the day, and not a standby
// member of today. A sick call of the model is for a duty, and a member on
// a day off has none: the draw of such a member does not keep the member
// from coming in.
func (r *Roster) dayOff(base string, fl Fleet, g Group) (off, cameIn int) {
	for i := range r.Members {
		m := &r.Members[i]
		if m.Base != base || m.Fleet != fl || m.Group != g {
			continue
		}
		switch {
		case m.Standby:
			cameIn++
		case m.duty == "" && !m.junior && !m.called && !m.line.On(r.dayN):
			off++
		}
	}
	return off, cameIn
}

// Standby is AddStandby with the answer of the crew member's machine. A
// standby crew is 1 captain, 1 first officer and 2 flight attendants on a
// day off, who go on call for the day. The crews that can come at a base
// are no more than the members of the base who are on a day off, less
// those who came in today. A standby member of the roster stands for 1 of
// those members: the model does not say which. When no crew can come the
// error is the refusal of the move, with the counts.
//
// Until 31 December 2026 each call made new members, and a second call
// brought a second set: a base of 4 captains could have 10 standby
// captains on 1 day.
func (w *Workforce) Standby(carrier, base string, n int) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	who := "a standby crew of " + carrier + " at " + base
	r := w.roster(carrier)
	if r == nil || !r.IsBase(base) {
		return 0, laws.CrewDay.Refuse(who, laws.CrewRest, laws.CrewStandby, base+" is no crew base of "+carrier)
	}
	// Each pilot position and the cabin on the base's busiest fleet.
	fl, most := Narrowbody, -1
	for k, v := range r.planned {
		if k.base == base && k.group == Captain && v > most {
			fl, most = k.fleet, v
		}
	}
	// The crews that the members on a day off make: 1 captain, 1 first
	// officer and 2 flight attendants each.
	can, counts := n, ""
	for _, g := range []Group{Captain, FirstOfficer, FlightAttendant} {
		off, in := r.dayOff(base, fl, g)
		each := 1
		if g == FlightAttendant {
			each = 2
		}
		can = min(can, max(off-in, 0)/each)
		if counts != "" {
			counts += ", "
		}
		counts += fmt.Sprintf("%d of %d %ss on a day off came in", in, off, g)
	}
	if can <= 0 {
		return 0, laws.CrewDay.Refuse(who, laws.CrewRest, laws.CrewStandby, "no more members of "+base+" are on a day off: "+counts)
	}
	n = can
	added := 0
	for i := 0; i < n; i++ {
		for _, g := range []Group{Captain, FirstOfficer, FlightAttendant, FlightAttendant} {
			r.Standby++
			id := fmt.Sprintf("%s-%s-S%04d", r.Carrier, g.code(), r.Standby)
			m := Member{ID: id, Group: g, Base: base, Fleet: fl, Reserve: true, Standby: true, Years: 1 + int(draw(id, "years")*24)}
			if r.placed {
				// A member who comes in from a day off is at the base.
				m.at = base
			}
			m.line = pattern{on: 1, off: 6}
			r.add(m)
		}
		added++
	}
	return added, nil
}

// Withdraw takes the last n standby crews that came in today at a base
// off call: no duty takes a member of them from now. A crew is 1 captain,
// 1 first officer and 2 flight attendants. The plan then works its lines
// again and gives back each duty that had such a member, and SendHome
// takes the crews off the roster. It gives the count of the crews.
func (w *Workforce) Withdraw(carrier, base string, n int) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.roster(carrier)
	if r == nil {
		return 0
	}
	took := 0
	for last := len(r.Members); took < n && last >= 4; last, took = last-4, took+1 {
		for i := last - 4; i < last; i++ {
			if m := &r.Members[i]; !m.Standby || m.Base != base {
				return took
			}
		}
		for i := last - 4; i < last; i++ {
			// A duty that has a member of the crew gives its whole crew
			// back, and is forgotten: the plan asks for it again.
			if id := r.Members[i].duty; id != "" {
				if ds, ok := r.duties[id]; ok {
					r.free(ds)
					delete(r.duties, id)
				}
				for key, list := range r.byTail {
					keep := list[:0]
					for _, x := range list {
						if x != id {
							keep = append(keep, x)
						}
					}
					r.byTail[key] = keep
				}
			}
			r.Members[i].duty, r.Members[i].called = "", false
			r.Members[i].sick = true
		}
	}
	return took
}

// SendHome takes standby crews that came in today at a base off the
// roster again: the last n that came, when each of the 4 members of a
// crew is on no duty. It gives the count of the crews that went. A crew
// with a member on a duty stays, and so does each crew that came before
// it.
//
// A reserves call that is refused uses the 2: the call brings a standby
// crew in and then asks the plan, and a crew that cannot fly the flight
// goes home with no pay. Until 1 January 2027 that crew stayed on call
// for the day, at the premium of the agreement, and the plan gave its
// members to other duties of the line.
func (w *Workforce) SendHome(carrier, base string, n int) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.roster(carrier)
	if r == nil {
		return 0
	}
	went := 0
	for ; went < n; went++ {
		last := len(r.Members)
		if last < 4 {
			break
		}
		free := true
		for _, m := range r.Members[last-4:] {
			free = free && m.Standby && m.Base == base && !m.called && m.duty == ""
		}
		if !free {
			break
		}
		for i := last - 1; i >= last-4; i-- {
			m := r.Members[i]
			delete(r.byID, m.ID)
			k := poolKey{m.Base, m.Fleet, m.Group, m.Reserve}
			pool := r.pools[k]
			for j := len(pool) - 1; j >= 0; j-- {
				if pool[j] == int32(i) {
					r.pools[k] = append(pool[:j], pool[j+1:]...)
					break
				}
			}
			r.Standby--
		}
		r.Members = r.Members[:last-4]
	}
	return went
}

// NextDay closes the ops day: every member's record takes the day as it
// was flown, the line moves on a day, the sick calls are drawn again, and
// every duty is forgotten. The plan staffs the new day afresh.
func (w *Workforce) NextDay() {
	de := w.dayEnd(func(string) bool { return true })
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range w.rosters {
		if r != nil {
			w.turn(r, de)
		}
	}
	w.dayN++
}

// TurnDay moves the day of the world on by 1 for a world in which each
// carrier has an operating day of its own: no roster turns with it. The
// roster of a carrier turns when the carrier's day begins (NextDayOf).
func (w *Workforce) TurnDay() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.dayN++
}

// NextDayOf is NextDay for the rosters that have the day of 1 carrier:
// its own, and that of each operator that flies for it and has its day
// (dayCarrier).
func (w *Workforce) NextDayOf(carrier string) {
	de := w.dayEnd(func(code string) bool { return w.dayCarrier(code) == carrier })
	w.mu.Lock()
	defer w.mu.Unlock()
	for code, r := range w.rosters {
		if r != nil && w.dayCarrier(code) == carrier {
			w.turn(r, de)
		}
	}
}

// SetBehind gives the workforce the question that says a carrier is still
// in the operating day before the UTC day of the world: a roster that is
// made for such a carrier begins in that day.
func (w *Workforce) SetBehind(behind func(carrier string) bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.behind = behind
}

// turn closes the day of 1 roster and begins its next. Each member's
// record takes the day, and each member's place is where the day left the
// member as it was flown (Roster.land). de is what the world says of the
// day. The caller holds w.mu.
func (w *Workforce) turn(r *Roster, de dayEnd) {
	for i := range r.Members {
		m := &r.Members[i]
		rec := dayRec{}
		var rd *Ride
		if r.night != nil {
			rd = r.night.rides[int32(i)]
		}
		if ds, ok := r.duties[m.duty]; ok && m.duty != "" {
			block, length := dutySpan(ds.actual)
			if length > 0 {
				rep := ds.actual.Report.Sub(w.day)
				rec = dayRec{report: uint16(max(0, int(rep/time.Minute))), length: uint16(length / time.Minute), flight: uint16(block / time.Minute), kind: kindFlight}
			}
			r.land(int32(i), r.left(int32(i), m.duty, ds, length > 0, de), ds.sched.From)
		} else if rd != nil {
			// A ride is duty and no flight time. The member goes as far as
			// the flights of the ride carried the member (Carried): a ride
			// on a flight that did not fly moves nobody, and a member who
			// did not make the connection is at its airport, released when
			// the flight that carried the member was in.
			where, release := "", rd.release
			n := Carried(rd.Legs, de.ride)
			if n > 0 {
				where = rd.Legs[n-1].To
				if n < len(rd.Legs) {
					release = w.day.Add(time.Duration(rd.Legs[n-1].ArrMin) * time.Minute).Add(dayplan.Release)
				}
				rep := rd.report.Sub(w.day)
				rec = dayRec{report: uint16(max(0, int(rep/time.Minute))), length: uint16(release.Sub(rd.report) / time.Minute), kind: kindRide}
			}
			r.land(int32(i), where, m.Base)
			m.hist.roll(rec)
			// A member who rode in has the duty that the ride was for, when
			// the ride reached its station.
			m.sent = ""
			if n == len(rd.Legs) && !rd.Home {
				m.sent = rd.For
			}
			continue
		} else {
			if m.Reserve && m.line.On(r.dayN) && !m.sick {
				rec = dayRec{report: uint16(w.clockOf(r.Carrier)(reserveFrom)), length: reserveFor, kind: kindReserve}
			}
			// A day with no duty: the member is where the member was, or
			// where the day of a state that was carried left the member.
			r.land(int32(i), r.ended[int32(i)], m.Base)
		}
		m.sent = ""
		m.hist.roll(rec)
	}
	r.night, r.ended, r.placed = nil, nil, true
	// Standby members came for one day.
	keep := r.Members[:0]
	for _, m := range r.Members {
		if !m.Standby {
			keep = append(keep, m)
		}
	}
	r.Members = keep
	r.pools, r.byID = map[poolKey][]int32{}, map[string]int32{}
	for i := range r.Members {
		m := r.Members[i]
		r.byID[m.ID] = int32(i)
		k := poolKey{m.Base, m.Fleet, m.Group, m.Reserve}
		r.pools[k] = append(r.pools[k], int32(i))
	}
	r.duties, r.byTail = map[string]*dutyState{}, map[string][]string{}
	r.Junior, r.Grievances = 0, 0
	r.dayN++
	r.today(r.dayN)
}

// Clone is an independent copy of the carrier's roster as it stood before
// the day was staffed, for a simulation to staff its own versions of the
// day without touching the world's.
func (w *Workforce) Clone(carriers ...string) *Workforce {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.copies.Add(1)
	c := &Workforce{m: w.m, day: w.day, od: w.od, behind: w.behind, dayN: w.dayN, owns: w.owns, rosters: map[string]*Roster{}, carriers: w.carriers, flights: w.flights,
		operator: w.operator, operators: w.operators, sellers: w.sellers, day0: w.day0}
	mine := map[string]bool{}
	for _, code := range carriers {
		mine[code] = true
	}
	// The copy has the rosters of the carriers, and of the carriers that
	// fly for them.
	var codes []string
	for _, code := range carriers {
		codes = appendOnce(codes, code)
		for _, op := range w.operators[code] {
			codes = appendOnce(codes, op)
		}
	}
	for _, code := range codes {
		r := w.roster(code)
		if r == nil {
			continue
		}
		// The copy has the join of the day that the roster has: the
		// members whom the night left at each station, and the rides. A
		// member who rides today is not free in the copy.
		w.nightOf(r)
		cp := *r
		cp.cut = nil
		// A copy begins with no refused relief of its own. Until 1
		// January 2027 a copy had the map of the world's roster, and
		// each projection wrote its refusals into it: 2 projections at
		// work together ended a flown world with "concurrent map
		// writes". A test holds each map, slice and pointer of a roster
		// against its copy (TestACopyOfARosterSharesNoMapThatACopyWrites).
		cp.whyNot = nil
		cp.night = r.night.copy()
		cp.Members = append([]Member(nil), r.Members...)
		for i := range cp.Members {
			// A member who flies today for a carrier that the copy does
			// not staff is not free in the copy.
			if seller, _, _ := strings.Cut(cp.Members[i].duty, "/"); seller != "" && !mine[seller] {
				continue
			}
			cp.Members[i].duty, cp.Members[i].called, cp.Members[i].relieve = "", false, false
			cp.Members[i].junior = false
		}
		cp.Contracts = map[Unit]*Contract{}
		for u, k := range r.Contracts {
			kc := *k
			cp.Contracts[u] = &kc
		}
		cp.pools = map[poolKey][]int32{}
		for k, v := range r.pools {
			cp.pools[k] = append([]int32(nil), v...)
		}
		cp.cursor = map[poolKey]int{}
		cp.duties, cp.byTail = map[string]*dutyState{}, map[string][]string{}
		cp.byID = make(map[string]int32, len(r.byID))
		for k, v := range r.byID {
			cp.byID[k] = v
		}
		cp.Junior, cp.Grievances = 0, 0
		c.rosters[code] = &cp
	}
	// A clone staffs only the carriers it was made for.
	c.owns = func(code string) bool { return mine[code] }
	return c
}

// SetSickRate overrides the share of a carrier's crews who call in sick
// today, as a scenario's sick-out does, and draws the calls again. The
// plan must then staff the carrier's tails again for the calls to bite.
func (w *Workforce) SetSickRate(carrier string, rate float64, seed string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.roster(carrier)
	if r == nil {
		return
	}
	for i := range r.Members {
		m := &r.Members[i]
		m.sick = draw(m.ID, seed, "sickout") < rate
		m.short = m.sick && draw(m.ID, seed, "short") < shortNotice
	}
}

// SickCalls draws sick calls while the day runs, at a share of the
// carrier's crews, and returns how many called. Only a member who has not
// reported can call in sick: a member who is flying, or who has flown,
// is not asked. A member with a duty still to come calls at report, and
// the plan finds the call when it works that duty. A reserve who calls
// is off the list of reserves. The plan must work the carrier's lines
// again for the calls to bite.
//
// Until 23 December 2026 a sick-out added to a day drew every member
// again, the ones in the air too, and the plan then staffed each line
// again from its first leg. Flights that had landed became cancelled.
func (w *Workforce) SickCalls(carrier string, rate float64, seed string, now time.Time) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.roster(carrier)
	if r == nil {
		return 0
	}
	// When each member with a duty reports, or reported.
	report := map[int32]time.Time{}
	for _, ds := range r.duties {
		for _, i := range ds.crew {
			report[i] = ds.sched.Duty.Report
		}
		for _, i := range ds.off {
			// Relieved: the member reported, or is sick already.
			report[i] = time.Time{}
		}
		for _, rl := range ds.reliefs {
			for _, i := range rl.got {
				report[i] = rl.report
			}
		}
	}
	n := 0
	for i := range r.Members {
		m := &r.Members[i]
		if m.sick {
			continue
		}
		at, onDuty := report[int32(i)]
		if onDuty && !at.After(now) {
			continue
		}
		if draw(m.ID, seed, "sickout") >= rate {
			continue
		}
		w.sickCall(r, int32(i), onDuty, now)
		n++
	}
	return n
}

// sickCall is the call of 1 member who has not reported, at a minute of
// the day. onDuty says the member has a duty still to come: the call is
// then known at the report of that duty. The caller holds w.mu.
//
// A pilot whom the roster named for a ferry's own duty comes off that
// duty at the call. The plan finds the call of a member of a line's duty
// when it checks the duty at its report (Check). It checks no duty of a
// ferry: it asks the roster for the pilots 1 time, at the callout (Ferry).
// The next reserve of the same base, fleet and position who is on call and
// can fly the ferry takes the position. With none the position is open:
// the ferry has no crew, and it does not fly when its line is worked
// again.
//
// Until 1 January 2027 the pilot stayed on the ferry. An aircraft whose
// only leg to come was the ferry was not worked again after a sick-out,
// and the ferry left with a pilot who was sick: 2 live worlds had "LS9047
// has first officer LS-FO-00312, who is sick" as a breach of L5.
func (w *Workforce) sickCall(r *Roster, i int32, onDuty bool, now time.Time) {
	m := &r.Members[i]
	m.sick, m.short, m.sickAt = true, onDuty, now
	id := m.duty
	ds := r.duties[id]
	if id == "" || ds == nil || len(ds.sched.Keys) != 0 {
		return
	}
	// A ferry's own duty has no leg of the schedule. The member is off it,
	// and off the list of reserves: the call is known now, and not at a
	// report.
	ds.crew, ds.called = without(ds.crew, []int32{i}), without(ds.called, []int32{i})
	m.duty, m.called, m.short = "", false, false
	ds.dirty = true
	for _, j := range r.pools[poolKey{ds.base, ds.fleet, m.Group, true}] {
		next := &r.Members[j]
		if next.called || next.duty != "" || next.sick || !r.home(next) || !(next.line.On(r.dayN) || next.Standby) || !w.legal(next, ds.sched, true).Legal {
			continue
		}
		next.called, next.duty = true, id
		ds.crew, ds.called = append(ds.crew, j), append(ds.called, j)
		return
	}
}

// CrewOf names the crew on a duty: position and employee number.
func (w *Workforce) CrewOf(carrier, tail string, n int) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.crewOf(carrier, tail)
	if r == nil {
		return nil
	}
	ds, ok := r.duties[fmt.Sprintf("%s/%s/%d", carrier, tail, n)]
	if !ok {
		return nil
	}
	var out []string
	for _, i := range ds.crew {
		m := &r.Members[i]
		tag := m.Group.code() + " " + m.ID
		if m.called {
			tag += " (reserve)"
		}
		if m.junior {
			tag += " (day off)"
		}
		out = append(out, tag)
	}
	return out
}

var _ dayplan.Staff = (*Workforce)(nil)
