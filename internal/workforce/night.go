package workforce

import (
	"fmt"
	"sort"
	"time"

	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// The night of a crew.
//
// A member has a place: the airport where the member's last duty or ride
// ended as it was flown, and the member's base when the member has had no
// duty. The place is written in 1 function (Roster.land, at the turn of
// the day) and nothing else writes it. A duty that begins at a station
// takes the members who are at that station. A member is moved only by a
// leg that flies: as crew, or as a passenger on a ride.
//
// The first day of a roster has no day before. A member has no place
// then, and begins where the member's first duty begins.
//
// The join of a day is made 1 time, when the roster's day begins, from the
// roster's own cut of the schedule (dayplan.CutsOf). It gives each duty
// the members whom the night left at its station, away from their base.
// The plan asks for the crew of a duty line by line, and not in the order
// of the clock: the join is made before the first of those questions, so
// that its answer does not depend on their order. The order of the join:
//
//   - A member away takes the duty that ends at the member's base, and the
//     member who was released first is asked first.
//   - Then each duty, in the order of the reports, takes the members at
//     its station who are left, the member released first before the
//     others.
//   - A pairing has MostDays days at most. On its last day a member takes
//     only a duty that ends at the member's base. A member with no way
//     home on that day is not held at the station: a duty can take the
//     member.
//   - A member whom no duty of the day takes stays, when a duty of the
//     next day from the station can take the member. If none can, the
//     member rides home: on a flight of the carrier, then on 2 flights of
//     the carrier, then on the flights of any carrier of the world with 1
//     connection at most. A seat on another carrier is a seat that the
//     carrier buys. With no such flight the member stays a night more.
//   - The pool of a crew base gives a duty the members that the night did
//     not, and only at that base (Assign, pick).
//
// The roster then looks 1 day on. A duty of the next day that begins at a
// station that is no base, and that the members who will be there do not
// fill, has a ride in on this day: a member of a base rides to the
// station by the same 3 steps, and lands with the rest before the report.
// With no such flight the duty has no crew: Assign refuses it with the
// refusal of the crew member's machine, and the desk can position a crew
// in the day.
//
// A trip is a "combination of flights starting at a crew base and
// returning to that crew base", and "returning crew to their base at the
// end of their trip" is called deadheading
// (https://en.wikipedia.org/wiki/Crew_scheduling, read on 1 January
// 2027). That page has no count of days.

const (
	// NightRest is the least time from the release of a member to the
	// report of the member's next duty or ride: 10 hours, for each position
	// and each carrier. 14 CFR 117.25(e) has 10 consecutive hours before a
	// flight duty period for a pilot (law.cornell.edu/cfr/text/14/117.25,
	// read on 1 January 2027). For a carrier of Europe it is the model:
	// ORO.FTL.235 was not read on a page. For cabin crew jetway has 14 CFR
	// 121.467(b) as 10 hours after a duty of 14 hours or less and 12 after
	// a longer one (jetway, pkg/crew/cabin.go): the rest of a night is the
	// same 10 hours, and it also holds a member whose last duty has not
	// ended at the report.
	NightRest = 600 * time.Minute
	// MostDays is the most days of a pairing: the days from the base to the
	// base. It is the model's number.
	MostDays = 4
	// rideDuty is the duty of a member who rides today.
	rideDuty = "ride"
	// seatFare and seatFareKM are the fare of a seat that a carrier buys
	// on another carrier for a ride, in cents: a sum for each flight and a
	// sum for each kilometre. They are the world's own numbers.
	seatFare   = 5000
	seatFareKM = 8
)

// Ride is the ride of a member on 1 day: 1 flight or 2, as a passenger.
type Ride struct {
	// Member is the member's number, with the position, the fleet and the
	// base.
	Member string `json:"member"`
	Group  Group  `json:"group"`
	Fleet  Fleet  `json:"fleet"`
	Base   string `json:"base"`
	// Home says the ride is to the member's base at the end of a pairing.
	// A ride that is not home is a ride in: to the station of a duty of
	// the next day, which For names.
	Home bool   `json:"home"`
	For  string `json:"for,omitempty"`
	// From is where the member is, and To where the ride ends.
	From string `json:"from"`
	To   string `json:"to"`
	// Legs is the flights of the ride, in order.
	Legs []world.Flight `json:"legs"`
	// Bought is the count of the seats on another carrier, and Fare what
	// they cost, in cents.
	Bought int   `json:"bought,omitempty"`
	Fare   int64 `json:"fare,omitempty"`

	report, release time.Time
}

// night is the join of 1 day of a roster.
type night struct {
	// joined is the members that the night left at the station of each
	// duty, by the duty's name, and of the duty of each such member. from
	// is the station of each duty of the roster's cut.
	joined map[string][]int32
	of     map[int32]string
	from   map[string]string
	// away is the members who began the day away from their base, by the
	// station, in the order of their release.
	away map[string][]int32
	// rides is the ride of each member who rides today.
	rides map[int32]*Ride
	// counts is what the join decided. ahead says the look 1 day on was
	// made.
	counts NightCounts
	ahead  bool
}

// NightCounts is what the join of a roster's day decided.
type NightCounts struct {
	// Away is the members who began the day away from their base. Joined
	// is those whom the join gave a duty, and OffDay those of them whose
	// line has the day as a day off: a member away flies what the pairing
	// has.
	Away, Joined, OffDay int
	// Stay is the members who stay for a duty of the next day, and Second
	// those who stay with no duty and no way home.
	Stay, Second int
	// RidesHome and RidesIn are the rides of the day, SeatsBought the
	// seats of those rides on another carrier, and SeatFares their cost in
	// cents.
	RidesHome, RidesIn, SeatsBought int
	SeatFares                       int64
	// NoRideIn is the positions of duties of the next day that nobody at
	// the station fills and that no ride in reaches.
	NoRideIn int
}

// SetCalendar gives the workforce the calendar date of day 0 of the
// world. With it the join of a day has the flights that fly on the day of
// the week (world.Flight.Days), as the plan of that day has them. The zero
// time is a world in which each flight flies each day.
func (w *Workforce) SetCalendar(day0 time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.day0 = day0
	w.rideIdx = nil
	for _, r := range w.rosters {
		if r != nil {
			r.cut = nil
		}
	}
}

// SetFlew gives the workforce the question that says a flight of the day
// that ends has flown to its destination, with the minutes of the day at
// which it left and landed. A member who rides goes as far as the flights
// carry the member (Carried). With no question each ride is taken as flown
// at the times of the schedule.
func (w *Workforce) SetFlew(flew func(world.Flight) (ok bool, out, in int)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flew = flew
}

// Carried is the count of the flights of a ride that carry the member, in
// their order. A member who rides goes as far as the flights carry the
// member, and no further. at says a flight flew to its destination, with
// the minutes at which it left and landed. A flight that did not fly
// carries nobody. A flight that leaves less than dayplan.PositionConnect
// minutes after the flight before it landed leaves without the member:
// the member is at the airport of the connection. No flight after such a
// flight carries the member.
//
// The roster decides a ride when its day begins, at the times of the
// schedule. Until 1 January 2027 nothing held the ride against the day as
// it was flown. On that day a release gate had 8 members of TUIfly on a
// ride from Duesseldorf to Munich by Palma: the first flight landed 24
// minutes late, 7 minutes before the second left, and the picture had the
// 8 on both. The law of a crew member's place was broken 8 times.
func Carried(legs []world.Flight, at func(world.Flight) (ok bool, out, in int)) int {
	n, landed := 0, 0
	for i, f := range legs {
		ok, out, in := at(f)
		if !ok || (i > 0 && out < landed+dayplan.PositionConnect) {
			break
		}
		n, landed = i+1, in
	}
	return n
}

// fliesOn says a flight flies on a day of the world.
func (w *Workforce) fliesOn(f world.Flight, dayN int) bool {
	if w.day0.IsZero() {
		return true
	}
	return f.Flies(w.od.Date(f.Carrier, w.day0.AddDate(0, 0, dayN)).Weekday())
}

// home says a member is at the member's base.
func (r *Roster) home(m *Member) bool { return m.at == "" || m.at == m.Base }

// released is the moment of a member's last release: the end of the last
// duty, ride or day on call of the member's record. It is the zero time
// for a member with no such day.
func (w *Workforce) released(m *Member) time.Time {
	v := view{h: &m.hist, day: w.day}
	var last time.Time
	for i := 0; i < 3; i++ {
		if _, b, rec := v.span(i); rec.kind != kindNone && b.After(last) {
			last = b
		}
	}
	return last
}

// rested says a member has the rest of a night before a report.
func (w *Workforce) rested(m *Member, report time.Time) bool {
	return !report.Before(w.released(m).Add(NightRest))
}

// jduty is 1 duty of the roster's cut of a day.
type jduty struct {
	ref   dayplan.DutyRef
	id    string
	fleet Fleet
	need  map[Group]int
	// end is the release of the duty as scheduled.
	end time.Time
}

// cuts is the duties of a day of the world as the plan of that day cuts
// them from the roster's flights, with the names that the plan gives
// them. The times are of the roster's ops day: a reader of the day after
// adds 24 hours.
func (w *Workforce) cuts(r *Roster, dayN int) []jduty {
	if list, ok := r.cut[dayN]; ok {
		return list
	}
	var fs []world.Flight
	for _, f := range w.flights[r.Carrier] {
		if (w.owns == nil || w.owns(f.Carrier)) && w.fliesOn(f, dayN) {
			fs = append(fs, f)
		}
	}
	at := func(min int) time.Time { return w.day.Add(time.Duration(min) * time.Minute) }
	var out []jduty
	for _, c := range dayplan.CutsOf(fs, w.od) {
		first, last := c.Legs[0], c.Legs[len(c.Legs)-1]
		ref := dayplan.DutyRef{Carrier: c.Carrier, Tail: c.Tail, N: c.N, LongHaul: c.Long, Equipment: first.Equipment, From: first.From, To: last.To, Ends: last.To}
		ref.Duty = crew.Duty{Rules: crew.Part117, Report: w.od.Report(c.Carrier, first.DepMin), Release: dayplan.Release}
		for _, f := range c.Legs {
			ref.Duty.Legs = append(ref.Duty.Legs, crew.Leg{Flight: f.Carrier + f.Number, Depart: at(f.DepMin), Arrive: at(f.ArrMin)})
			ref.Seats = max(ref.Seats, f.Seats)
		}
		block, length := dutySpan(ref.Duty)
		out = append(out, jduty{ref: ref, id: c.ID(), fleet: FleetOf(ref.Equipment, ref.Seats, c.Long), need: complement(ref.Seats, c.Long, block, length), end: ref.Duty.Report.Add(length)})
	}
	if r.cut == nil {
		r.cut = map[int][]jduty{}
	}
	for k := range r.cut {
		if k < dayN-1 {
			delete(r.cut, k)
		}
	}
	r.cut[dayN] = out
	return out
}

// tok is 1 member in a join: a member of the roster, or a member whom the
// pool of a base gives a duty of today, who has no name yet.
type tok struct {
	m        int32 // the place in the roster, and -1 with no name
	fleet    Fleet
	g        Group
	base, at string
	// free is the release of the member's last duty, and out the days of
	// the member's pairing so far.
	free time.Time
	out  int
	id   string
}

var nightGroups = []Group{Captain, FirstOfficer, FlightAttendant}

// match joins the members whom a night left at each station to the duties
// that begin there. shift is what the times of the duties are after the
// ops day: 24 hours for the day after. ok says the limits admit a member
// for a duty, and rides says a member has a way home on the day. took is
// the duty of each member, by its place in duties, and -1 for none. rem
// is the positions of each duty that no member at its station fills.
//
// No step reads the order of a map: the duties are in the order of their
// reports and then of their names, and the members in the order of their
// release and then of their numbers.
func match(duties []jduty, shift time.Duration, toks []tok, ok func(t *tok, d *jduty) bool, rides func(t *tok) bool, sent func(t *tok) string) (took []int, rem []map[Group]int) {
	key := func(station string, fl Fleet) string { return station + "/" + string(fl) }
	order := make([]int, len(duties))
	rem = make([]map[Group]int, len(duties))
	for i := range duties {
		order[i] = i
		rem[i] = map[Group]int{}
		for g, n := range duties[i].need {
			rem[i][g] = n
		}
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := &duties[order[i]], &duties[order[j]]
		if !a.ref.Duty.Report.Equal(b.ref.Duty.Report) {
			return a.ref.Duty.Report.Before(b.ref.Duty.Report)
		}
		return a.id < b.id
	})
	begin := map[string][]int{}
	for _, di := range order {
		k := key(duties[di].ref.From, duties[di].fleet)
		begin[k] = append(begin[k], di)
	}
	tord := make([]int, len(toks))
	took = make([]int, len(toks))
	for i := range toks {
		tord[i], took[i] = i, -1
	}
	sort.Slice(tord, func(i, j int) bool {
		a, b := &toks[tord[i]], &toks[tord[j]]
		if !a.free.Equal(b.free) {
			return a.free.Before(b.free)
		}
		return a.id < b.id
	})
	here := map[string][]int{}
	for _, ti := range tord {
		k := key(toks[ti].at, toks[ti].fleet)
		here[k] = append(here[k], ti)
	}
	rested := func(t *tok, d *jduty) bool { return !d.ref.Duty.Report.Add(shift).Before(t.free.Add(NightRest)) }
	// A member who rode in for a duty has that duty, before anybody is
	// asked: the roster sent the member because nobody else could fly it.
	// Without this the member, who was released early, was asked first for
	// a duty that ends at the member's base, and the duty of the ride had
	// nobody.
	if sent != nil {
		byID := map[string]int{}
		for i := range duties {
			byID[duties[i].id] = i
		}
		for _, ti := range tord {
			t := &toks[ti]
			di, has := byID[sent(t)]
			if d := &duties[di]; has && d.ref.From == t.at && d.fleet == t.fleet && rem[di][t.g] > 0 && rested(t, d) && ok(t, d) {
				took[ti] = di
				rem[di][t.g]--
			}
		}
	}
	// A member away takes the duty that ends at the member's base.
	for _, ti := range tord {
		t := &toks[ti]
		if took[ti] >= 0 {
			continue
		}
		for _, di := range begin[key(t.at, t.fleet)] {
			d := &duties[di]
			if rem[di][t.g] > 0 && d.ref.To == t.base && rested(t, d) && ok(t, d) {
				took[ti] = di
				rem[di][t.g]--
				break
			}
		}
	}
	// Each duty takes the members at its station who are left.
	for _, di := range order {
		d := &duties[di]
		for _, ti := range here[key(d.ref.From, d.fleet)] {
			t := &toks[ti]
			if took[ti] >= 0 || rem[di][t.g] == 0 || !rested(t, d) {
				continue
			}
			if d.ref.To != t.base && t.out+1 >= MostDays && rides(t) {
				// The last day of the pairing: the member goes home.
				continue
			}
			if !ok(t, d) {
				continue
			}
			took[ti] = di
			rem[di][t.g]--
		}
	}
	return took, rem
}

// rideIndex is the flights of 1 day of the world, as places in the
// manifest: by origin and destination, and by destination, each in the
// order of the departures.
type rideIndex struct {
	pair, into map[string][]int32
}

func (w *Workforce) ridesOn(dayN int) *rideIndex {
	if ix := w.rideIdx[dayN]; ix != nil {
		return ix
	}
	ix := &rideIndex{pair: map[string][]int32{}, into: map[string][]int32{}}
	for i := range w.m.Flights {
		f := &w.m.Flights[i]
		if !w.fliesOn(*f, dayN) {
			continue
		}
		ix.pair[f.From+f.To] = append(ix.pair[f.From+f.To], int32(i))
		ix.into[f.To] = append(ix.into[f.To], int32(i))
	}
	byDep := func(list []int32) {
		sort.SliceStable(list, func(i, j int) bool {
			a, b := &w.m.Flights[list[i]], &w.m.Flights[list[j]]
			if a.DepMin != b.DepMin {
				return a.DepMin < b.DepMin
			}
			return a.Carrier+a.Number < b.Carrier+b.Number
		})
	}
	// Each list is sorted by itself: the order of the map does not reach
	// the lists.
	for _, list := range ix.pair {
		byDep(list)
	}
	for _, list := range ix.into {
		byDep(list)
	}
	if w.rideIdx == nil {
		w.rideIdx = map[int]*rideIndex{}
	}
	for k := range w.rideIdx {
		if k < dayN-1 {
			delete(w.rideIdx, k)
		}
	}
	w.rideIdx[dayN] = ix
	return ix
}

// way is a ride from one airport to another on the roster's day. The
// member reports no earlier than notBefore, and is released no later than
// notAfter when that is not the zero time. The steps: a flight of the
// roster's carrier, then 2 flights of it, then a flight of any carrier of
// the world, then 2 flights of any carriers. A step that has a ride ends
// the search. Among the rides of a step, late takes the last that lands
// (a ride in: the least time away), and else the first that leaves (a
// ride home). It is nil when the day has no such flights.
//
// In a world by the local clock the minutes of 2 carriers are not of 1
// day, and a ride is on the flights of the roster's carrier only.
func (w *Workforce) way(r *Roster, from, to string, notBefore, notAfter time.Time, late bool) *Ride {
	if from == to {
		return nil
	}
	ix := w.ridesOn(r.dayN)
	at := func(min int) time.Time { return w.day.Add(time.Duration(min) * time.Minute) }
	own := func(f *world.Flight) bool { return f.Carrier == r.Carrier || f.FlownBy() == r.Carrier }
	fits := func(first, last *world.Flight) bool {
		if at(first.DepMin).Add(-dayplan.ReportLead).Before(notBefore) {
			return false
		}
		return notAfter.IsZero() || !at(last.ArrMin).Add(dayplan.Release).After(notAfter)
	}
	better := func(a, b []*world.Flight) bool {
		if b == nil {
			return true
		}
		la, lb := a[len(a)-1], b[len(b)-1]
		if late {
			if la.ArrMin != lb.ArrMin {
				return la.ArrMin > lb.ArrMin
			}
			return a[0].DepMin > b[0].DepMin
		}
		if a[0].DepMin != b[0].DepMin {
			return a[0].DepMin < b[0].DepMin
		}
		return la.ArrMin < lb.ArrMin
	}
	for step := 1; step <= 4; step++ {
		any := step > 2
		if any && w.od.Local {
			break
		}
		use := func(f *world.Flight) bool { return any || own(f) }
		var best []*world.Flight
		if step%2 == 1 {
			for _, i := range ix.pair[from+to] {
				if f := &w.m.Flights[i]; use(f) && fits(f, f) && better([]*world.Flight{f}, best) {
					best = []*world.Flight{f}
				}
			}
		} else {
			for _, j := range ix.into[to] {
				g := &w.m.Flights[j]
				if !use(g) || g.From == from {
					continue
				}
				for _, i := range ix.pair[from+g.From] {
					f := &w.m.Flights[i]
					if use(f) && g.DepMin >= f.ArrMin+dayplan.PositionConnect && fits(f, g) && better([]*world.Flight{f, g}, best) {
						best = []*world.Flight{f, g}
					}
				}
			}
		}
		if best == nil {
			continue
		}
		rd := &Ride{From: from, To: to, report: at(best[0].DepMin).Add(-dayplan.ReportLead), release: at(best[len(best)-1].ArrMin).Add(dayplan.Release)}
		for _, f := range best {
			rd.Legs = append(rd.Legs, *f)
			if !own(f) {
				rd.Bought++
				rd.Fare += seatFare + seatFareKM*int64(f.KM)
			}
		}
		return rd
	}
	return nil
}

// rider is a member of a base who is free to ride today: a member of the
// line who works today, the last in turn first, and then a reserve on
// call. can says the member can fly what the ride is for. It is -1 when
// the base has none.
func (w *Workforce) rider(r *Roster, base string, fl Fleet, g Group, report time.Time, can func(m *Member) bool) int32 {
	try := func(k poolKey, back bool) int32 {
		pool := r.pools[k]
		for n := range pool {
			i := pool[n]
			if back {
				i = pool[len(pool)-1-n]
			}
			m := &r.Members[i]
			if m.duty != "" || m.called || m.sick || !r.home(m) || !(m.line.On(r.dayN) || m.Standby) || !w.rested(m, report) || !can(m) {
				continue
			}
			return i
		}
		return -1
	}
	if i := try(poolKey{base, fl, g, false}, true); i >= 0 {
		return i
	}
	if i := try(poolKey{base, fl, g, true}, false); i >= 0 {
		r.Members[i].called = true
		return i
	}
	return -1
}

// nightOf is the join of the roster's day, made on the first call of the
// day: the members whom the night left away from their base, the duty of
// each, and the rides home. The look 1 day on is made when the plan has
// staffed the day (ahead). The caller holds w.mu.
func (w *Workforce) nightOf(r *Roster) *night {
	if r.night != nil {
		return r.night
	}
	n := &night{joined: map[string][]int32{}, of: map[int32]string{}, from: map[string]string{}, away: map[string][]int32{}, rides: map[int32]*Ride{}}
	r.night, r.ended = n, nil
	today := w.cuts(r, r.dayN)
	for i := range today {
		n.from[today[i].id] = today[i].ref.From
	}
	// The members whom the night left away from their base.
	var toks []tok
	for i := range r.Members {
		m := &r.Members[i]
		if r.home(m) || m.duty != "" || m.called || (m.sick && !m.short) {
			continue
		}
		toks = append(toks, tok{m: int32(i), fleet: m.Fleet, g: m.Group, base: m.Base, at: m.at, free: w.released(m), out: int(m.out), id: m.ID})
	}
	n.counts.Away = len(toks)
	wayHome := w.waysHome(r)
	legal := func(t *tok, d *jduty) bool { return w.legal(&r.Members[t.m], d.ref, true).Legal }
	took, _ := match(today, 0, toks, legal, func(t *tok) bool { return wayHome(t, 0) != nil }, func(t *tok) string { return r.Members[t.m].sent })
	next := w.cuts(r, r.dayN+1)
	const day = 24 * time.Hour
	// stays says a duty of the next day from the station can take the
	// member, with a night more of rest.
	stays := func(t *tok) bool {
		if t.out+1 >= MostDays {
			return false
		}
		for i := range next {
			d := &next[i]
			if d.ref.From == t.at && d.fleet == t.fleet && d.need[t.g] > 0 && (d.ref.To == t.base || t.out+2 < MostDays) && !d.ref.Duty.Report.Add(day).Before(t.free.Add(NightRest)) {
				return true
			}
		}
		return false
	}
	order := make([]int, len(toks))
	for i := range toks {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := &toks[order[i]], &toks[order[j]]
		if !a.free.Equal(b.free) {
			return a.free.Before(b.free)
		}
		return a.id < b.id
	})
	for _, ti := range order {
		t := toks[ti]
		m := &r.Members[t.m]
		n.away[t.at] = append(n.away[t.at], t.m)
		if di := took[ti]; di >= 0 {
			d := &today[di]
			n.joined[d.id] = append(n.joined[d.id], t.m)
			n.of[t.m] = d.id
			n.counts.Joined++
			if !m.line.On(r.dayN) {
				n.counts.OffDay++
			}
			continue
		}
		if stays(&t) {
			n.counts.Stay++
			continue
		}
		if rd := wayHome(&t, 0); rd != nil {
			ride := *rd
			ride.Member, ride.Group, ride.Fleet, ride.Base, ride.Home = m.ID, m.Group, m.Fleet, m.Base, true
			n.rides[t.m] = &ride
			m.duty = rideDuty
			n.counts.RidesHome++
			n.counts.SeatsBought += ride.Bought
			n.counts.SeatFares += ride.Fare
			continue
		}
		n.counts.Second++
	}
	return n
}

// waysHome gives the way home of a member on the roster's day, asked 1
// time for each station, base and minute. shift is what the member's
// release is after the ops day: 24 hours for a member of the evening, who
// is asked about the next day with the flights of today.
func (w *Workforce) waysHome(r *Roster) func(t *tok, shift time.Duration) *Ride {
	ways := map[string]*Ride{}
	return func(t *tok, shift time.Duration) *Ride {
		k := fmt.Sprintf("%s>%s@%d", t.at, t.base, t.free.Add(-shift).Unix())
		rd, ok := ways[k]
		if !ok {
			rd = w.way(r, t.at, t.base, t.free.Add(NightRest-shift), time.Time{}, false)
			ways[k] = rd
		}
		return rd
	}
}

// Staffed is the plan's word that it has staffed the day: each roster
// then looks 1 day on (ahead). The plan says it when it has worked each
// line of a new day (dayplan, workAll).
func (w *Workforce) Staffed() { w.StaffedFor(nil) }

// StaffedFor is Staffed for the rosters whose carrier's day in says is
// the plan's day, and for each roster when in is nil.
func (w *Workforce) StaffedFor(in func(carrier string) bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	codes := make([]string, 0, len(w.rosters))
	for code, r := range w.rosters {
		if r != nil && r.night != nil && !r.night.ahead && (in == nil || in(w.dayCarrier(code))) {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	for _, code := range codes {
		w.ahead(w.rosters[code])
	}
}

// lack is the positions of a duty that have no member: what the duty
// needs, less the flight attendants that it flies without, less the
// members that it has.
func (r *Roster) lack(ds *dutyState) map[Group]int {
	block, length := dutySpan(ds.sched.Duty)
	need := complement(ds.sched.Seats, ds.sched.LongHaul, block, length)
	if len(ds.sched.Keys) == 0 {
		// A ferry's own duty has pilots only.
		delete(need, FlightAttendant)
	}
	need[FlightAttendant] = max(need[FlightAttendant]-ds.short, 0)
	for _, i := range ds.crew {
		need[r.Members[i].Group]--
	}
	for g, n := range need {
		if n <= 0 {
			delete(need, g)
		}
	}
	return need
}

// ahead is the look 1 day on, made when the plan has staffed the day. The
// members of the evening are those whom the duties of today leave away
// from their base, by name, and those who stay away with no duty. Each is
// held against the duties of the next day as the join of that day will
// hold the member: the rest of the night, the limits of the member's own
// record with the duty of today in it, and the days of the pairing. A
// position of a duty of the next day at a station that is no base, which
// no member of the evening fills, has a ride in today (rideIn). The caller
// holds w.mu.
//
// Until 1 January 2027 the look was made before the day was staffed: a
// member whom the pool of a base gave a duty had no name in it, and the
// rest of the night was all that it asked. On a calm day of the gate's
// world 37 duties of day 2 had no crew at their station, and the roster
// had sent a ride in for all but 10 positions.
func (w *Workforce) ahead(r *Roster) {
	n := r.night
	n.ahead = true
	next := w.cuts(r, r.dayN+1)
	const day = 24 * time.Hour
	ids := make([]string, 0, len(r.duties))
	for id := range r.duties {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	// recs is the record that each member of a duty of today has of it
	// when the day ends as it is scheduled.
	recs := map[int32]dayRec{}
	var evening []tok
	for _, id := range ids {
		ds := r.duties[id]
		if len(ds.crew) == 0 || len(r.lack(ds)) > 0 {
			// A duty with a position open does not fly as it stands.
			continue
		}
		block, length := dutySpan(ds.sched.Duty)
		rec := dayRec{report: uint16(max(0, int(ds.sched.Duty.Report.Sub(w.day)/time.Minute))), length: uint16(length / time.Minute), flight: uint16(block / time.Minute), kind: kindFlight}
		for _, i := range ds.crew {
			m := &r.Members[i]
			recs[i] = rec
			if to := endOf(ds.sched); to != m.Base {
				evening = append(evening, tok{m: i, fleet: m.Fleet, g: m.Group, base: m.Base, at: to, free: ds.sched.Duty.Report.Add(length), out: int(m.out) + 1, id: m.ID})
			}
		}
	}
	for i := range r.Members {
		if m := &r.Members[i]; !r.home(m) && m.duty == "" {
			evening = append(evening, tok{m: int32(i), fleet: m.Fleet, g: m.Group, base: m.Base, at: m.at, free: w.released(m), out: int(m.out) + 1, id: m.ID})
		}
	}
	wayHome := w.waysHome(r)
	legal := func(t *tok, d *jduty) bool {
		tomorrow := r.Members[t.m]
		tomorrow.hist.roll(recs[t.m])
		return w.legal(&tomorrow, d.ref, true).Legal
	}
	_, lack := match(next, day, evening, legal, func(t *tok) bool { return wayHome(t, day) != nil }, nil)
	for di := range next {
		d := &next[di]
		if r.IsBase(d.ref.From) {
			continue
		}
		limit := d.ref.Duty.Report.Add(day - NightRest)
		for _, g := range nightGroups {
			for k := 0; k < lack[di][g]; k++ {
				if !w.rideIn(r, n, d, g, limit) {
					n.counts.NoRideIn++
				}
			}
		}
	}
}

// rideIn sends 1 member of a base to the station of a duty of the next
// day, on flights of today that land with the rest before the report.
// The bases are asked in the roster's order, the hub first.
func (w *Workforce) rideIn(r *Roster, n *night, d *jduty, g Group, limit time.Time) bool {
	for _, b := range r.Bases {
		rd := w.way(r, b, d.ref.From, time.Time{}, limit, true)
		if rd == nil {
			continue
		}
		// The member who rides can fly the duty of the next day, with the
		// ride of today in the member's record.
		rec := dayRec{report: uint16(max(0, int(rd.report.Sub(w.day)/time.Minute))), length: uint16(rd.release.Sub(rd.report) / time.Minute), kind: kindRide}
		i := w.rider(r, b, d.fleet, g, rd.report, func(m *Member) bool {
			tomorrow := *m
			tomorrow.hist.roll(rec)
			return w.legal(&tomorrow, d.ref, true).Legal
		})
		if i < 0 {
			continue
		}
		m := &r.Members[i]
		rd.Member, rd.Group, rd.Fleet, rd.Base, rd.For = m.ID, m.Group, m.Fleet, m.Base, d.id
		m.duty = rideDuty
		n.rides[i] = rd
		n.counts.RidesIn++
		n.counts.SeatsBought += rd.Bought
		n.counts.SeatFares += rd.Fare
		return true
	}
	return false
}

// present is a member whom the night left at the station of a duty, away
// from the member's base, for a position of the duty: a member that the
// join gave the duty, and else a member at the station whom the join gave
// no duty, the member released first before the others. A duty that the
// join does not have is of a line that was worked again in the day. It is
// -1 when nobody is there. The caller holds w.mu.
func (w *Workforce) present(r *Roster, n *night, d dayplan.DutyRef, fl Fleet, g Group) int32 {
	id := d.ID()
	can := func(i int32) bool {
		m := &r.Members[i]
		return m.Group == g && m.Fleet == fl && m.at == d.From && m.duty == "" && !m.called && !(m.sick && !m.short) && w.legal(m, d, true).Legal
	}
	if n.from[id] == d.From {
		for _, i := range n.joined[id] {
			if can(i) {
				return i
			}
		}
	}
	for _, i := range n.away[d.From] {
		if of := n.of[i]; of != "" && of != id {
			continue
		}
		if can(i) {
			return i
		}
	}
	return -1
}

// land writes the place of a member when the day ends. It is the 1
// function that writes a place, and it has 1 input: where the day left the
// member as it was flown. where is that airport, and "" for a member whom
// no leg moved. began is where a member with no place began the day: the
// first station of the member's duty, or the base.
func (r *Roster) land(i int32, where, began string) {
	m := &r.Members[i]
	switch {
	case where != "":
		m.at = where
	case m.at == "":
		// The first day of a roster: no leg moved the member.
		m.at = began
	}
	switch {
	case m.at == m.Base:
		m.out = 0
	case m.out < 250:
		m.out++
	}
}

// left is where a duty left 1 of its members, as the day flew it, and ""
// for a member who flew no leg of it. A member who came off the duty at
// the report flew none. A member whom a reserve relieved part way is at
// the station where the reserve took the duty over. A member who was on
// the duty at its end is where the last leg that flew landed: the plan
// says it when the day ends (dayEnd). A roster with no plan to ask, which
// is a roster in a test of its own, has the duty as the plan last
// described it.
//
// Until 1 January 2027 the roster had the end of the duty as the plan had
// last described it to Check, on each day. A leg that the desk cancelled
// after the crew's last check was still in that description: the aircraft
// stayed at Chicago, and the roster had the crew at Boston.
func (r *Roster) left(i int32, id string, ds *dutyState, flew bool, de dayEnd) string {
	at, on := "", true
	for _, j := range ds.off {
		if j == i {
			on = false
		}
	}
	for _, rl := range ds.reliefs {
		for _, j := range rl.out {
			if j == i {
				at, on = rl.at, false
			}
		}
		for _, j := range rl.got {
			if j == i {
				at, on = "", true
			}
		}
	}
	switch {
	case !on:
		return at
	case de.told[ds.sched.Carrier]:
		return de.ends[id]
	case flew:
		return ds.end
	}
	return ""
}

// crewPlace is the airport where the members of a duty are when the legs
// of a callout begin. The plan says it when a leg of the duty that did not
// fly left them at another airport (dayplan.DutyRef.CrewAt). Else they are
// at the station of the first of those legs. A member who comes off the
// duty at a callout is there (relief.at), and left gives that place to the
// turn of the day: the roster has no second way to know it.
func crewPlace(d dayplan.DutyRef) string {
	if d.CrewAt != "" {
		return d.CrewAt
	}
	return d.From
}

// Rides is the rides of today of a carrier's own roster, in the order of
// the members' numbers. It is nil before the join of the day is made.
func (w *Workforce) Rides(carrier string) []Ride {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.rosters[carrier]
	if r == nil || r.night == nil {
		return nil
	}
	out := make([]Ride, 0, len(r.night.rides))
	for _, rd := range r.night.rides {
		out = append(out, *rd)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Member < out[j].Member })
	return out
}

// Night is what the join of today decided for a carrier's own roster. ok
// is false for a carrier that this machine does not staff.
func (w *Workforce) Night(carrier string) (NightCounts, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.roster(carrier)
	if r == nil {
		return NightCounts{}, false
	}
	return w.nightOf(r).counts, true
}

// FirstDay says the roster of a carrier is in its first day: it has no
// day before, and no member has a place yet.
func (w *Workforce) FirstDay(carrier string) bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.rosters[carrier]
	return r != nil && !r.placed
}

// Place is the airport where a member is when the roster's day begins,
// and "" for a member with no place yet, or with no such number.
func (w *Workforce) Place(carrier, member string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.rosters[carrier]
	if r == nil {
		return ""
	}
	if i, ok := r.byID[member]; ok {
		return r.Members[i].at
	}
	return ""
}

// dayEnd is what the world says of a day that ends, for the places of
// the members.
type dayEnd struct {
	// rode is the world's answer for each flight of the day's rides, by
	// the plan's key. It is nil when the world has no answer: each ride is
	// then taken as flown at the times of the schedule.
	rode map[string]rideLeg
	// ends is the airport where the last leg of each duty that flew
	// landed, by the duty's name. told is the carriers whose plan
	// answered: a duty of such a carrier that is not in ends flew no leg.
	ends map[string]string
	told map[string]bool
}

// rideLeg is the world's answer for 1 flight of a ride: it flew to its
// destination, and the minutes at which it left and landed.
type rideLeg struct {
	ok      bool
	out, in int
}

// ride is the answer for a flight of a ride, in the form that Carried
// asks.
func (de dayEnd) ride(f world.Flight) (ok bool, out, in int) {
	if de.rode == nil {
		return true, f.DepMin, f.ArrMin
	}
	l := de.rode[dayplan.Key(f)]
	return l.ok, l.out, l.in
}

// SetFlown gives the workforce the question that says how each duty of a
// carrier's lines was flown when its day ends: the airport where the last
// leg of the duty that flew landed, by the duty's name
// (dayplan.Plan.DutyEnds). The answer is nil when the world has no plan
// for the carrier.
func (w *Workforce) SetFlown(flown func(carrier string) map[string]string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flown = flown
}

// dayEnd asks the world how the day ended, for the rosters that turn
// their day. It asks with no lock held: the world's answer reads the plan,
// and the plan asks the roster under its own lock.
func (w *Workforce) dayEnd(turns func(code string) bool) dayEnd {
	w.mu.Lock()
	flew, flown := w.flew, w.flown
	var legs []world.Flight
	var sellers []string
	codes := make([]string, 0, len(w.rosters))
	for code, r := range w.rosters {
		if r != nil && turns(code) {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	for _, code := range codes {
		r := w.rosters[code]
		if flew != nil && r.night != nil {
			for _, rd := range r.night.rides {
				legs = append(legs, rd.Legs...)
			}
		}
		if flown != nil {
			for _, ds := range r.duties {
				sellers = appendOnce(sellers, ds.sched.Carrier)
			}
		}
	}
	w.mu.Unlock()
	de := dayEnd{ends: map[string]string{}, told: map[string]bool{}}
	if flew != nil {
		de.rode = map[string]rideLeg{}
		for _, f := range legs {
			ok, out, in := flew(f)
			de.rode[dayplan.Key(f)] = rideLeg{ok, out, in}
		}
	}
	sort.Strings(sellers)
	for _, code := range sellers {
		ends := flown(code)
		if ends == nil {
			continue
		}
		de.told[code] = true
		for id, at := range ends {
			de.ends[id] = at
		}
	}
	return de
}

// CrewAt is the airport where the crew of a duty was when the day began:
// the place of the first member that the roster gave the duty. It is ""
// for a duty with no crew, and on the first day of a roster, which has no
// day before. The plan asks it before it has a crew report at another
// airport than the first of its duty (dayplan, reportAtAircraft).
func (w *Workforce) CrewAt(d dayplan.DutyRef) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.crewOf(d.Carrier, d.Tail)
	if r == nil {
		return ""
	}
	ds := r.duties[d.ID()]
	if ds == nil || len(ds.crew) == 0 || !r.placed {
		// A roster with no day before: each member begins where the duty
		// begins.
		return ""
	}
	return r.Members[ds.crew[0]].at
}

// whyOpen is why a position of a duty is open at a station that is no
// base, in the words of the crew member's machine: a member who is there
// is sick, a member who is there is over a limit of the member's own
// record, or nobody of the position and the fleet is there. The caller
// holds w.mu.
func (w *Workforce) whyOpen(r *Roster, n *night, d dayplan.DutyRef, fl Fleet, g Group, base string) string {
	at := d.Duty.Report.Add(dayplan.ReportLead).Format("1504")
	leg := "the " + at + " duty from " + d.From
	for i := range r.Members {
		// Each member of the position and the fleet who is at the station
		// with no duty: a member who called in sick the evening before is
		// not in the join, and is there.
		m := &r.Members[i]
		if m.Group != g || m.Fleet != fl || m.duty != "" || m.at != d.From {
			continue
		}
		who := string(g) + " " + m.ID
		if m.sick {
			return laws.Boarding{Who: who, Leg: leg, Sick: who + " is at " + d.From + " and called in sick: the position is open"}.Check().Error()
		}
		if v := w.legal(m, d, true); !v.Legal {
			return laws.Boarding{Who: who, Leg: leg, Over: who + " is at " + d.From + " and is over a limit of the member's record (" + v.Reason + "): the position is open"}.Check().Error()
		}
	}
	// Nobody of a base is at the station without a leg that flew there.
	return laws.Sending{Who: fmt.Sprintf("a %s of %s for the %s duty", g, base, at), Aircraft: "the duty", At: d.From, Base: base}.Check().Error()
}

// copy is the join for a copy of the roster: the copy can look 1 day on,
// and send rides of its own, and the roster's join is as it was.
func (n *night) copy() *night {
	c := *n
	c.joined, c.of, c.from, c.away, c.rides = map[string][]int32{}, map[int32]string{}, map[string]string{}, map[string][]int32{}, map[int32]*Ride{}
	for k, v := range n.joined {
		c.joined[k] = v
	}
	for k, v := range n.of {
		c.of[k] = v
	}
	for k, v := range n.from {
		c.from[k] = v
	}
	for k, v := range n.away {
		c.away[k] = v
	}
	for k, v := range n.rides {
		c.rides[k] = v
	}
	return &c
}

// PartOpen says a duty has members who can fly it and a position or more
// with no member who can: a position that is open, or a member whom the
// last check found sick or over a limit. The plan asks it before it sends
// the members who are missing from a crew base (dayplan, send). A duty
// with no member at all is not such a duty.
func (w *Workforce) PartOpen(d dayplan.DutyRef) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.crewOf(d.Carrier, d.Tail)
	if r == nil {
		return false
	}
	ds := r.duties[d.ID()]
	if ds == nil || len(ds.crew) == 0 {
		return false
	}
	return len(r.lack(ds)) > 0 || (len(ds.failing) > 0 && len(ds.failing) < len(ds.crew))
}
