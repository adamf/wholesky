package workforce

import (
	"encoding/binary"
	"fmt"
	"sort"
	"time"

	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/dayplan"
)

// A world that stops and starts again keeps its crews. A roster is built
// from the schedule, with a past for each member that is drawn from the
// member's number. The days that the world flies then go into the
// records, and the day that it is flying has its own state: who flies
// each duty, who was called out, who is sick, who came in on standby.
// None of that is in the schedule. State is the rosters as a file keeps
// them, Snapshot takes it, and Restore puts it on rosters that were built
// from the same schedule.
//
// The state has 2 parts, because they change at different times. The
// records change at midnight and are 200 bytes for each member. The state
// of the ops day changes with each callout and is small. A snapshot is
// taken with the records or without them.
//
// Each time in the state is a minute from the midnight of the ops day, so
// a world that starts again under another date has the same day.

// RecordBytes is the size of 1 member's record in RosterState.Records: 28
// days of 7 bytes, and 4 bytes for the year before them.
const RecordBytes = ringDays*7 + 4

// State is every roster as a state file keeps it.
type State struct {
	// DayN is how many days the workforce has worked.
	DayN int
	// Rosters is each roster that was built, in the order of the codes.
	Rosters []RosterState
}

// PoolState is a run of members of 1 pool, in the order of the roster.
type PoolState struct {
	Base    string
	Fleet   Fleet
	Group   Group
	Reserve bool
	// N is how many members the run has.
	N int
}

// RosterState is 1 carrier's roster.
type RosterState struct {
	Carrier string
	// Pools is the members who are not standby, as runs of 1 pool each in
	// the order of the roster. A state goes back whole only on a roster
	// that has the same runs.
	Pools []PoolState
	// Records is each such member's record, RecordBytes for each, in the
	// order of the roster. It is nil in a snapshot without the records.
	Records []byte
	// Behind is the days that the roster's day is before the day of the
	// workforce: 1 for a carrier that is still in the operating day before
	// the UTC day of the world, and 0 for each other.
	Behind int
	// Standby is the members who came in for the day, in their order after
	// the others, and StandbyN how many the roster has ever brought in.
	Standby  []Member
	StandbyN int
	// Duty is the duty of each member, standby too, as a place in Duties,
	// and -1 for none. Flags is each member's ops day: see the flag bits.
	Duty  []int32
	Flags []uint8
	// Cursor is the next member in turn of each pool.
	Cursor []CursorState
	// Duties is each duty as the roster staffed it, in the order of its
	// name, and ByTail the names of each tail's duties.
	Duties []DutyState
	ByTail map[string][]string
	// Contracts is the agreements as they stand.
	Contracts  []Contract
	Grievances int
	Junior     int
}

// The bits of a member's flags.
const (
	flagSick = 1 << iota
	flagShort
	flagCalled
	flagJunior
	flagRelieve
)

// CursorState is the next member in turn of 1 pool.
type CursorState struct {
	Base    string
	Fleet   Fleet
	Group   Group
	Reserve bool
	At      int
}

// DutyState is 1 duty as the roster staffed it. The members are places in
// the roster.
type DutyState struct {
	ID      string
	Sched   RefState
	Actual  TimesState
	Crew    []int32
	Off     []int32
	Called  []int32
	Failing []int32
	Layover bool
	Short   int
	Fleet   Fleet
	Base    string
	Reliefs []ReliefState
}

// RefState is a duty as the plan handed it to the roster.
type RefState struct {
	Carrier, Tail string
	N, Relief     int
	Duty          TimesState
	LongHaul      bool
	Equipment     string
	Seats         int
	From, To      string
	Keys          []string
	// Tails is the aircraft of each leg of Keys.
	Tails []string
	Whole bool
}

// TimesState is the times of a duty, in minutes from the midnight of the
// ops day.
type TimesState struct {
	Report  int
	Release int
	Legs    []LegState
}

// LegState is 1 leg of a duty.
type LegState struct {
	Flight   string
	Dep, Arr int
}

// ReliefState is 1 callout: the reserves that came, the members that they
// relieved, and the minute at which the reserves reported.
type ReliefState struct {
	Got, Out []int32
	Report   int
}

func (w *Workforce) minuteOf(t time.Time) int { return int(t.Sub(w.day) / time.Minute) }

func (w *Workforce) timeOf(min int) time.Time {
	return w.day.Add(time.Duration(min) * time.Minute)
}

func (w *Workforce) times(d crew.Duty) TimesState {
	st := TimesState{Report: w.minuteOf(d.Report), Release: int(d.Release / time.Minute)}
	for _, l := range d.Legs {
		st.Legs = append(st.Legs, LegState{Flight: l.Flight, Dep: w.minuteOf(l.Depart), Arr: w.minuteOf(l.Arrive)})
	}
	return st
}

// duty is a duty at the times of a state. The plan hands every duty to
// the roster under Part 117, and the roster reads the rules of a
// long-haul duty from the duty's reference.
func (w *Workforce) duty(st TimesState) crew.Duty {
	d := crew.Duty{Rules: crew.Part117, Report: w.timeOf(st.Report), Release: time.Duration(st.Release) * time.Minute}
	for _, l := range st.Legs {
		d.Legs = append(d.Legs, crew.Leg{Flight: l.Flight, Depart: w.timeOf(l.Dep), Arrive: w.timeOf(l.Arr)})
	}
	return d
}

func ints(list []int32) []int32 { return append([]int32(nil), list...) }

// pack writes a member's record into RecordBytes bytes.
func (h *history) pack(b []byte) {
	for i, d := range h.days {
		o := i * 7
		binary.LittleEndian.PutUint16(b[o:], d.report)
		binary.LittleEndian.PutUint16(b[o+2:], d.length)
		binary.LittleEndian.PutUint16(b[o+4:], d.flight)
		b[o+6] = d.kind
	}
	binary.LittleEndian.PutUint32(b[ringDays*7:], h.year)
}

// unpack reads a member's record from RecordBytes bytes.
func (h *history) unpack(b []byte) {
	for i := range h.days {
		o := i * 7
		h.days[i] = dayRec{report: binary.LittleEndian.Uint16(b[o:]), length: binary.LittleEndian.Uint16(b[o+2:]),
			flight: binary.LittleEndian.Uint16(b[o+4:]), kind: b[o+6]}
	}
	h.year = binary.LittleEndian.Uint32(b[ringDays*7:])
}

// staff is how many members of a roster are not standby. The standby
// members are after the others.
func (r *Roster) staff() int {
	n := len(r.Members)
	for n > 0 && r.Members[n-1].Standby {
		n--
	}
	return n
}

// runs is the members who are not standby as runs of 1 pool each.
func (r *Roster) runs() []PoolState {
	var out []PoolState
	for i := 0; i < r.staff(); i++ {
		m := &r.Members[i]
		if n := len(out); n > 0 && out[n-1].Base == m.Base && out[n-1].Fleet == m.Fleet && out[n-1].Group == m.Group && out[n-1].Reserve == m.Reserve {
			out[n-1].N++
			continue
		}
		out = append(out, PoolState{Base: m.Base, Fleet: m.Fleet, Group: m.Group, Reserve: m.Reserve, N: 1})
	}
	return out
}

func sameRuns(a, b []PoolState) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Snapshot is the rosters as they stand, for a state file. records says
// the members' records are in it: they change only at midnight, and a
// snapshot without them is small. The state shares nothing with the
// rosters.
func (w *Workforce) Snapshot(records bool) State {
	w.mu.Lock()
	defer w.mu.Unlock()
	st := State{DayN: w.dayN}
	codes := make([]string, 0, len(w.rosters))
	for code, r := range w.rosters {
		if r != nil {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	for _, code := range codes {
		st.Rosters = append(st.Rosters, w.rosterState(w.rosters[code], records))
	}
	return st
}

func (w *Workforce) rosterState(r *Roster, records bool) RosterState {
	n := r.staff()
	rs := RosterState{Carrier: r.Carrier, Pools: r.runs(), StandbyN: r.Standby, Grievances: r.Grievances, Junior: r.Junior, Behind: w.dayN - r.dayN}
	if records {
		rs.Records = make([]byte, n*RecordBytes)
		for i := 0; i < n; i++ {
			r.Members[i].hist.pack(rs.Records[i*RecordBytes:])
		}
	}
	for i := n; i < len(r.Members); i++ {
		m := r.Members[i]
		rs.Standby = append(rs.Standby, Member{ID: m.ID, Group: m.Group, Base: m.Base, Fleet: m.Fleet, Seniority: m.Seniority, Years: m.Years, Reserve: m.Reserve, Standby: m.Standby})
	}
	ids := make([]string, 0, len(r.duties))
	for id := range r.duties {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	place := make(map[string]int32, len(ids))
	for i, id := range ids {
		place[id] = int32(i)
		ds := r.duties[id]
		d := DutyState{ID: id, Actual: w.times(ds.actual), Crew: ints(ds.crew), Off: ints(ds.off), Called: ints(ds.called), Failing: ints(ds.failing),
			Layover: ds.layover, Short: ds.short, Fleet: ds.fleet, Base: ds.base}
		s := ds.sched
		d.Sched = RefState{Carrier: s.Carrier, Tail: s.Tail, N: s.N, Relief: s.Relief, Duty: w.times(s.Duty), LongHaul: s.LongHaul,
			Equipment: s.Equipment, Seats: s.Seats, From: s.From, To: s.To, Keys: append([]string(nil), s.Keys...), Tails: append([]string(nil), s.Tails...), Whole: s.Whole}
		for _, rl := range ds.reliefs {
			d.Reliefs = append(d.Reliefs, ReliefState{Got: ints(rl.got), Out: ints(rl.out), Report: w.minuteOf(rl.report)})
		}
		rs.Duties = append(rs.Duties, d)
	}
	rs.Duty = make([]int32, len(r.Members))
	rs.Flags = make([]uint8, len(r.Members))
	for i := range r.Members {
		m := &r.Members[i]
		rs.Duty[i] = -1
		if at, ok := place[m.duty]; ok && m.duty != "" {
			rs.Duty[i] = at
		}
		var f uint8
		if m.sick {
			f |= flagSick
		}
		if m.short {
			f |= flagShort
		}
		if m.called {
			f |= flagCalled
		}
		if m.junior {
			f |= flagJunior
		}
		if m.relieve {
			f |= flagRelieve
		}
		rs.Flags[i] = f
	}
	for k, at := range r.cursor {
		rs.Cursor = append(rs.Cursor, CursorState{Base: k.base, Fleet: k.fleet, Group: k.group, Reserve: k.reserve, At: at})
	}
	sort.Slice(rs.Cursor, func(i, j int) bool { return fmt.Sprint(rs.Cursor[i]) < fmt.Sprint(rs.Cursor[j]) })
	if len(r.byTail) > 0 {
		rs.ByTail = make(map[string][]string, len(r.byTail))
		for k, v := range r.byTail {
			rs.ByTail[k] = append([]string(nil), v...)
		}
	}
	for _, u := range []Unit{Pilots, FlightAttendants, Ground} {
		if c := r.Contracts[u]; c != nil {
			cp := *c
			cp.TopRate = make(map[Fleet]int64, len(c.TopRate))
			for k, v := range c.TopRate {
				cp.TopRate[k] = v
			}
			rs.Contracts = append(rs.Contracts, cp)
		}
	}
	return rs
}

// fits says a roster's state can go back whole on the roster: the roster
// has the same members in the same pools, and the state is whole.
func (rs *RosterState) fits(r *Roster) error {
	n := 0
	for _, p := range rs.Pools {
		n += p.N
	}
	all := n + len(rs.Standby)
	switch {
	case !sameRuns(rs.Pools, r.runs()):
		return fmt.Errorf("the roster of %s has other members than the state: it was built from another schedule", rs.Carrier)
	case rs.Records != nil && len(rs.Records) != n*RecordBytes:
		return fmt.Errorf("the state of %s has %d bytes of records for %d members", rs.Carrier, len(rs.Records), n)
	case len(rs.Duty) != all || len(rs.Flags) != all:
		return fmt.Errorf("the state of %s has the ops day of %d members, and the roster has %d", rs.Carrier, len(rs.Flags), all)
	}
	for _, d := range rs.Duties {
		for _, list := range [][]int32{d.Crew, d.Off, d.Called, d.Failing} {
			for _, i := range list {
				if i < 0 || int(i) >= all {
					return fmt.Errorf("the duty %s of the state names member %d of %d", d.ID, i, all)
				}
			}
		}
	}
	for _, at := range rs.Duty {
		if at < -1 || int(at) >= len(rs.Duties) {
			return fmt.Errorf("the state of %s names duty %d of %d", rs.Carrier, at, len(rs.Duties))
		}
	}
	return nil
}

// Fits says a state can go back whole on this workforce. Each roster of
// the state that this machine staffs must have the members of the state.
func (w *Workforce) Fits(st State) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.fits(st)
}

func (w *Workforce) fits(st State) error {
	for i := range st.Rosters {
		rs := &st.Rosters[i]
		r := w.roster(rs.Carrier)
		if r == nil {
			continue
		}
		if err := rs.fits(r); err != nil {
			return err
		}
	}
	return nil
}

// index builds a roster's pools and its list by number from its members.
func (r *Roster) index() {
	r.pools, r.byID = map[poolKey][]int32{}, map[string]int32{}
	for i := range r.Members {
		m := &r.Members[i]
		r.byID[m.ID] = int32(i)
		k := poolKey{m.Base, m.Fleet, m.Group, m.Reserve}
		r.pools[k] = append(r.pools[k], int32(i))
	}
}

func (r *Roster) agreements(list []Contract) {
	for i := range list {
		c := list[i]
		top := make(map[Fleet]int64, len(c.TopRate))
		for k, v := range c.TopRate {
			top[k] = v
		}
		c.TopRate = top
		r.Contracts[c.Unit] = &c
	}
}

// Restore puts a state back on the workforce. The rosters were built from
// the schedule that the state is of. When a roster has other members than
// the state, nothing changes and Restore says why: Carry is for that. A
// state without the records leaves each member's record as it is.
//
// The restored rosters are the rosters that were saved: each duty has the
// crew that it had, each callout stands, and the next member in turn of
// each pool is the one it was.
func (w *Workforce) Restore(st State) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.fits(st); err != nil {
		return err
	}
	for i := range st.Rosters {
		rs := &st.Rosters[i]
		r := w.roster(rs.Carrier)
		if r == nil {
			continue
		}
		n := r.staff()
		r.Members = r.Members[:n:n]
		for _, m := range rs.Standby {
			m.line = pattern{on: 1, off: 6}
			r.Members = append(r.Members, m)
		}
		r.index()
		for i := range r.Members {
			m := &r.Members[i]
			if rs.Records != nil && i < n {
				m.hist.unpack(rs.Records[i*RecordBytes:])
			}
			m.duty = ""
			if at := rs.Duty[i]; at >= 0 {
				m.duty = rs.Duties[at].ID
			}
			f := rs.Flags[i]
			m.sick, m.short, m.called = f&flagSick != 0, f&flagShort != 0, f&flagCalled != 0
			m.junior, m.relieve = f&flagJunior != 0, f&flagRelieve != 0
		}
		r.cursor = map[poolKey]int{}
		for _, c := range rs.Cursor {
			r.cursor[poolKey{c.Base, c.Fleet, c.Group, c.Reserve}] = c.At
		}
		r.duties = make(map[string]*dutyState, len(rs.Duties))
		for _, d := range rs.Duties {
			s := d.Sched
			ds := &dutyState{actual: w.duty(d.Actual), crew: ints(d.Crew), off: ints(d.Off), called: ints(d.Called), failing: ints(d.Failing),
				layover: d.Layover, short: d.Short, fleet: d.Fleet, base: d.Base, dirty: true}
			ds.sched = dayplan.DutyRef{Carrier: s.Carrier, Tail: s.Tail, N: s.N, Relief: s.Relief, Duty: w.duty(s.Duty), LongHaul: s.LongHaul,
				Equipment: s.Equipment, Seats: s.Seats, From: s.From, To: s.To, Keys: append([]string(nil), s.Keys...), Tails: append([]string(nil), s.Tails...), Whole: s.Whole}
			for _, rl := range d.Reliefs {
				ds.reliefs = append(ds.reliefs, relief{got: ints(rl.Got), out: ints(rl.Out), report: w.timeOf(rl.Report)})
			}
			r.duties[d.ID] = ds
		}
		r.byTail = make(map[string][]string, len(rs.ByTail))
		for k, v := range rs.ByTail {
			r.byTail[k] = append([]string(nil), v...)
		}
		r.agreements(rs.Contracts)
		r.Standby, r.Grievances, r.Junior = rs.StandbyN, rs.Grievances, rs.Junior
	}
	w.dayN = st.DayN
	// The state has 1 day number: each roster comes back in the day of
	// the world, and the roster of a carrier that was in the operating
	// day before comes back in that day.
	for _, r := range w.rosters {
		if r != nil {
			r.dayN = st.DayN
		}
	}
	for i := range st.Rosters {
		if r := w.rosters[st.Rosters[i].Carrier]; r != nil {
			r.dayN = st.DayN - st.Rosters[i].Behind
		}
	}
	return nil
}

// Carry takes the crews' records from a state of another schedule. The
// rosters of the new schedule have other members: a pool has grown, and
// the numbers of the members after it have moved. Each record goes to the
// member in the same place of the same pool, and a member whom the state
// does not have keeps the past that the roster drew. The day number and
// the agreements are the state's.
//
// The ops day of every roster is cleared: no duty has a crew, nobody is
// called out, and the sick calls of the day are drawn again. The plan
// must be built again after this, and it staffs the day afresh.
func (w *Workforce) Carry(st State) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.dayN = st.DayN
	saved := map[string]*RosterState{}
	for i := range st.Rosters {
		saved[st.Rosters[i].Carrier] = &st.Rosters[i]
		// A roster that the state has is built, as it was in the world
		// that stopped.
		w.roster(st.Rosters[i].Carrier)
	}
	for code, r := range w.rosters {
		if r == nil {
			continue
		}
		r.Members = r.Members[:r.staff()]
		r.index()
		r.duties, r.byTail = map[string]*dutyState{}, map[string][]string{}
		r.cursor = map[poolKey]int{}
		r.Junior, r.Grievances = 0, 0
		if rs := saved[code]; rs != nil {
			at, seen := 0, map[poolKey]int{}
			for _, p := range rs.Pools {
				k := poolKey{p.Base, p.Fleet, p.Group, p.Reserve}
				pool := r.pools[k]
				for n := 0; n < p.N; n, at = n+1, at+1 {
					if place := seen[k] + n; place < len(pool) && len(rs.Records) >= (at+1)*RecordBytes {
						r.Members[pool[place]].hist.unpack(rs.Records[at*RecordBytes:])
					}
				}
				seen[k] += p.N
			}
			for _, c := range rs.Cursor {
				r.cursor[poolKey{c.Base, c.Fleet, c.Group, c.Reserve}] = c.At
			}
			r.agreements(rs.Contracts)
			r.Standby = rs.StandbyN
		}
		r.dayN = w.dayN
		r.today(w.dayN)
	}
}
