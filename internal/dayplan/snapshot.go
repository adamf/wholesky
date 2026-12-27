package dayplan

import (
	"fmt"
	"sort"
	"time"

	"github.com/adamf/jetway/pkg/atfm"
	"github.com/adamf/wholesky/internal/world"
)

// A world that stops and starts again continues its day. The plan of a
// day is built from the schedule, and then the day changes it: a seat
// cancels a flight, a desk swaps 2 aircraft, a ferry flies, a crew is
// positioned, a slot is given back. None of that is in the schedule, so a
// plan that is built again does not have it. PlanState is the plan as a
// file keeps it: every part of the plan that the schedule and the date do
// not give. Snapshot takes it and Restore puts it on a plan that was
// built from the same schedule. The record of a recorded day and the
// count of the duties that the schedule cuts are in the plan that Restore
// is given, and not in the state.
//
// The state has no time of the clock in it. Each time is a minute of the
// day, so a world that starts again under another date has the same day.

// PlanState is the day's plan as a state file keeps it.
type PlanState struct {
	// Day is the date that the plan was of, for the log.
	Day string
	// Schedule is the mark of the schedule that the plan was built from
	// (ScheduleMark). A state goes back only on a plan of that schedule.
	Schedule uint64
	// Replay says the day was a recorded day.
	Replay bool
	// Calendar is the date whose day of the week the plan flew: see
	// Plan.Calendar. It is the zero time for a plan with no calendar, and
	// in a state that was saved before 26 December 2026.
	Calendar time.Time
	// Flights is each flight's fate as it stands, by the plan's key.
	Flights map[string]Flight
	// Released is the flights whose cancellation the world has heard, and
	// Ready the flights that have reported ready.
	Released, Ready []string
	Weather         []Cell
	Regulations     []RegulationState
	Summary         Summary
	// Shut is the times in which an airport takes no landing
	// (alternate.go). A state that was saved before 26 December 2026 has
	// none.
	Shut []Shut
	// Aircraft is the aircraft of each leg that a swap gave to another
	// aircraft, and Lines the line of each such leg.
	Aircraft, Lines map[string]string
	// Ferries is the day's positioning flights, each line's in the order
	// that they were asked for. FerrySeq numbers the next one.
	Ferries  []FerryState
	FerrySeq int
	// Positioned is the crews positioned, by the key of the leg.
	Positioned map[string]Positioning
	// Starts is where the day before left each aircraft that began this
	// day out of place, and Left where this day leaves each, by line.
	Starts map[string]string
	Left   map[string]Stand
	// Checks is the days since its check with which the aircraft of each
	// line began this day. Night is the aircraft that each line has for
	// the morning, and Maint what the day does for the check of each
	// aircraft. All are by line.
	Checks map[string]CheckState
	Night  map[string]NightState
	Maint  map[string]MaintState
	// Crews is each crew as it comes off its last leg on one aircraft to
	// fly on another, by the key of the leg that it goes to. CrewsSeen is
	// the same as the line of that leg was last worked with it. See
	// pairing.go.
	Crews, CrewsSeen map[string]Handoff
	// DayN is the day of the world that the plan was of. MxPolicies is
	// each carrier's policy for its defects, Fixes what a seat chose for a
	// defect, and Gate the defects that a carrier's policy fixes at the
	// gate. See defects.go. A state that was saved before 26 December
	// 2026 has none of them.
	DayN       int
	MxPolicies map[string][]PolicyFrom
	Fixes      map[string]FixChoice
	Gate       []string
	// DeIceHold is the carriers whose policy holds a departure at its gate
	// before a de-icing (Plan.SetDeIceHold). A state that was saved before
	// 26 December 2026 has none.
	DeIceHold []string
}

// Stand is an aircraft and the airport where the day leaves it.
type Stand struct{ Tail, At string }

// FerryState is one ferry with the duty whose crew flies it.
type FerryState struct {
	// Line is the line of the aircraft, by carrier and tail.
	Line  string
	Ferry Ferry
	// CrewLine and CrewDuty name the duty whose crew flies it, and
	// CrewPart the stint of that duty. Own says the ferry has pilots of
	// its own.
	CrewLine string
	CrewDuty int
	CrewPart int
	Own      bool
}

// RegulationState is one regulation with its list of slots.
type RegulationState struct {
	Name       string
	Airport    string
	Start, End int
	Rate       int
	NormalRate int
	Cause      *atfm.Cause
	Mode       string
	CauseText  string
	Flights    int
	DelayMin   int
	Recorded   bool
	// The fields of an initiative of the command centre: see Regulation.
	Kind     string
	Rates    []int
	Scope    *Scope
	MaxDelay int
	Wx       string
	Area     *Area
	Miles    int
	From     []string
	Issued   int
	// Book is the list of slots. A recorded regulation has none.
	Book *BookState
}

// BookState is the slot list of one regulation.
type BookState struct {
	Start, Interval float64
	Depart          bool
	// Held is every flight that the regulation ever held, by key.
	Held  []string
	Slot  map[string]int
	Taken map[int]string
	Owner map[int]string
	Delay map[string]int
	// Frozen is the flights that had left when the regulation began.
	Frozen []string
	Open   []int
	// The slots of a program of the command centre: the end of each step
	// of its rates with the minutes between 2 slots, the minutes from each
	// flight's gate to its entry of an airspace, the flights that the
	// program does not hold, the heirs of slots, and the minutes of the
	// routes around an airspace.
	StepUntil, StepInterval []float64
	Entry                   map[string]int
	HasEntry                bool
	Exempt                  []string
	Heir                    map[string]string
	Route                   map[string]int
	HasRoute                bool
}

// ScheduleMark is a number that 2 schedules share only when they have the
// same flights in the same order, each with the same aircraft, airports
// and times, and the same carriers with the same hubs. The plan of a day
// depends on all of these.
func ScheduleMark(m *world.Manifest) uint64 {
	var h uint64 = 1469598103934665603
	str := func(s string) {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= 1099511628211
		}
		h ^= '/'
		h *= 1099511628211
	}
	num := func(n int) {
		h ^= uint64(uint32(n))
		h *= 1099511628211
	}
	for _, c := range m.Carriers {
		str(c.Designator)
		str(c.Hub)
	}
	for _, f := range m.Flights {
		str(f.Carrier)
		str(f.Number)
		str(f.From)
		str(f.To)
		str(f.Tail)
		str(f.Equipment)
		num(f.DepMin)
		num(f.ArrMin)
		num(f.Seats)
	}
	return h
}

func keysOf(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k, v := range set {
		if v {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func setOf(keys []string) map[string]bool {
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out
}

// copyStrings copies a map. A map with nothing in it is no map: a swap
// that the plan tried and took back leaves the state as it was.
func copyStrings(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyMap[V any](m map[string]V) map[string]V {
	if m == nil {
		return nil
	}
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyScope(s *Scope) *Scope {
	if s == nil {
		return nil
	}
	c := Scope{DistanceNM: s.DistanceNM, Centres: append([]string(nil), s.Centres...), Airports: append([]string(nil), s.Airports...), Exempt: append([]string(nil), s.Exempt...)}
	return &c
}

func copyArea(a *Area) *Area {
	if a == nil {
		return nil
	}
	c := *a
	return &c
}

func copyCause(c *atfm.Cause) *atfm.Cause {
	if c == nil {
		return nil
	}
	cp := *c
	return &cp
}

func copyFerry(fe Ferry) Ferry {
	if fe.Ride != nil {
		ride := *fe.Ride
		fe.Ride = &ride
	}
	return fe
}

func (b *slotBook) state() *BookState {
	if b == nil {
		return nil
	}
	st := &BookState{Start: b.start, Interval: b.iv, Depart: b.depart,
		Slot: make(map[string]int, len(b.slot)), Taken: make(map[int]string, len(b.taken)),
		Owner: make(map[int]string, len(b.owner)), Delay: make(map[string]int, len(b.delay)),
		Frozen: keysOf(b.frozen), Open: append([]int(nil), b.open...)}
	for k := range b.flights {
		st.Held = append(st.Held, k)
	}
	sort.Strings(st.Held)
	for k, v := range b.slot {
		st.Slot[k] = v
	}
	for k, v := range b.taken {
		st.Taken[k] = v
	}
	for k, v := range b.owner {
		st.Owner[k] = v
	}
	for k, v := range b.delay {
		st.Delay[k] = v
	}
	for _, s := range b.steps {
		st.StepUntil, st.StepInterval = append(st.StepUntil, s.until), append(st.StepInterval, s.iv)
	}
	st.Entry, st.HasEntry = copyMap(b.entry), b.entry != nil
	st.Exempt = keysOf(b.exempt)
	st.Heir = copyStrings(b.heir)
	st.Route, st.HasRoute = copyMap(b.route), b.route != nil
	return st
}

func (st *BookState) book(byKey map[string]world.Flight) *slotBook {
	if st == nil {
		return nil
	}
	b := newSlotBook(st.Start, st.Interval, st.Depart)
	for _, k := range st.Held {
		if f, ok := byKey[k]; ok {
			b.flights[k] = f
		}
	}
	for k, v := range st.Slot {
		b.slot[k] = v
	}
	for k, v := range st.Taken {
		b.taken[k] = v
	}
	for k, v := range st.Owner {
		b.owner[k] = v
	}
	for k, v := range st.Delay {
		b.delay[k] = v
	}
	b.frozen = setOf(st.Frozen)
	b.open = append([]int(nil), st.Open...)
	for i := range st.StepUntil {
		b.steps = append(b.steps, rateStep{until: st.StepUntil[i], iv: st.StepInterval[i]})
	}
	if b.entry = copyMap(st.Entry); b.entry == nil && st.HasEntry {
		b.entry = map[string]int{}
	}
	if b.exempt = setOf(st.Exempt); b.exempt == nil {
		b.exempt = map[string]bool{}
	}
	b.heir = copyStrings(st.Heir)
	if b.route = copyMap(st.Route); b.route == nil && st.HasRoute {
		b.route = map[string]int{}
	}
	return b
}

// Snapshot is the plan as it stands, for a state file. m is the schedule
// that the plan was built from. The state shares nothing with the plan:
// the caller writes it to a file after the plan's lock is let go.
//
// Each function of with runs while the plan is held still. It is for the
// state of what changes together with the plan: the roster, whose duties
// the plan staffs with its lock held. A function of with must not call
// the plan.
func (p *Plan) Snapshot(m *world.Manifest, with ...func()) PlanState {
	if p == nil {
		return PlanState{}
	}
	mark := ScheduleMark(m)
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, fn := range with {
		fn()
	}
	st := PlanState{Day: p.Day.Format("2006-01-02"), Schedule: mark, Replay: p.Replay, Calendar: p.Calendar}
	st.Flights = make(map[string]Flight, len(p.Flights))
	for k, pf := range p.Flights {
		f := *pf
		f.Cause = copyCause(pf.Cause)
		st.Flights[k] = f
	}
	st.Released = keysOf(p.released)
	st.Ready = keysOf(p.ready)
	st.Shut = append([]Shut(nil), p.shut...)
	for _, c := range p.Weather {
		c.Airports, c.Snow = append([]string(nil), c.Airports...), append([]string(nil), c.Snow...)
		st.Weather = append(st.Weather, c)
	}
	st.DeIceHold = keysOf(p.iceHold)
	for i := range p.Regulations {
		r := &p.Regulations[i]
		st.Regulations = append(st.Regulations, RegulationState{Name: r.Name, Airport: r.Airport, Start: r.Start, End: r.End,
			Rate: r.Rate, NormalRate: r.NormalRate, Cause: copyCause(r.Cause), Mode: r.Mode, CauseText: r.CauseText,
			Flights: r.Flights, DelayMin: r.DelayMin, Recorded: r.Recorded, Book: r.book.state(),
			Kind: r.Kind, Rates: append([]int(nil), r.Rates...), Scope: copyScope(r.Scope), MaxDelay: r.MaxDelay, Wx: r.Wx,
			Area: copyArea(r.Area), Miles: r.Miles, From: append([]string(nil), r.From...), Issued: r.Issued})
	}
	st.Summary = p.Summary
	st.Aircraft = copyStrings(p.ac)
	st.Lines = copyStrings(p.acLine)
	lines := make([]string, 0, len(p.ferries))
	for lk := range p.ferries {
		lines = append(lines, lk)
	}
	sort.Strings(lines)
	for _, lk := range lines {
		for _, fe := range p.ferries[lk] {
			st.Ferries = append(st.Ferries, FerryState{Line: lk, Ferry: copyFerry(*fe), CrewLine: fe.crewLine, CrewDuty: fe.crewDuty, CrewPart: fe.crewPart, Own: fe.own})
		}
	}
	st.FerrySeq = p.ferrySeq
	if len(p.posn) > 0 {
		st.Positioned = make(map[string]Positioning, len(p.posn))
		for k, pos := range p.posn {
			st.Positioned[k] = *pos
		}
	}
	st.Starts = copyStrings(p.starts)
	if len(p.left) > 0 {
		st.Left = make(map[string]Stand, len(p.left))
		for k, l := range p.left {
			st.Left[k] = Stand{Tail: l.tail, At: l.at}
		}
	}
	st.Checks, st.Night, st.Maint = copyMap(p.checks), copyMap(p.night), copyMap(p.maint)
	st.Crews, st.CrewsSeen = copyHands(p.hand), copyHands(p.seen)
	st.DayN, st.Fixes, st.Gate = p.dayN, copyMap(p.fix), keysOf(p.gate)
	if len(p.mxPolicy) > 0 {
		st.MxPolicies = make(map[string][]PolicyFrom, len(p.mxPolicy))
		for c, list := range p.mxPolicy {
			st.MxPolicies[c] = append([]PolicyFrom(nil), list...)
		}
	}
	return st
}

// copyHands copies the handoffs of the crews. A map with nothing in it is
// no map.
func copyHands(m map[string]Handoff) map[string]Handoff {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]Handoff, len(m))
	for k, h := range m {
		h.Extra = append([]HandLeg(nil), h.Extra...)
		out[k] = h
	}
	return out
}

// Fits says a state can go back on this plan: the plan was built from the
// schedule that the state is of. m is the schedule of the plan.
func (p *Plan) Fits(m *world.Manifest, st PlanState) error {
	switch {
	case p == nil:
		return fmt.Errorf("the day has no plan")
	case st.Schedule != ScheduleMark(m):
		return fmt.Errorf("the state is of another schedule")
	case st.Replay != p.Replay:
		return fmt.Errorf("the state is of a recorded day and the plan is not, or the plan is and the state is not")
	case len(st.Flights) != len(p.Flights):
		return fmt.Errorf("the state has %d flights and the plan has %d", len(st.Flights), len(p.Flights))
	}
	return nil
}

// Restore puts a state back on the plan. The plan was built from the
// schedule m, with the roster and the turn times that the world has. When
// the state is of another schedule the plan does not change, and Restore
// says why. The roster's own state goes back apart from this: the plan
// holds no crew by name.
//
// The restored plan is the plan that was saved. A line that is worked
// again with nothing changed comes out as it was, as on the plan before
// the stop.
func (p *Plan) Restore(m *world.Manifest, st PlanState) error {
	if err := p.Fits(m, st); err != nil {
		return err
	}
	byKey := make(map[string]world.Flight, len(m.Flights))
	for _, f := range m.Flights {
		byKey[Key(f)] = f
	}
	flights := make(map[string]*Flight, len(st.Flights))
	for k, f := range st.Flights {
		pf := f
		pf.Cause = copyCause(f.Cause)
		flights[k] = &pf
	}
	var weather []Cell
	for _, c := range st.Weather {
		c.Airports, c.Snow = append([]string(nil), c.Airports...), append([]string(nil), c.Snow...)
		weather = append(weather, c)
	}
	var regs []Regulation
	for _, r := range st.Regulations {
		regs = append(regs, Regulation{Name: r.Name, Airport: r.Airport, Start: r.Start, End: r.End,
			Rate: r.Rate, NormalRate: r.NormalRate, Cause: copyCause(r.Cause), Mode: r.Mode, CauseText: r.CauseText,
			Flights: r.Flights, DelayMin: r.DelayMin, Recorded: r.Recorded, book: r.Book.book(byKey),
			Kind: r.Kind, Rates: append([]int(nil), r.Rates...), Scope: copyScope(r.Scope), MaxDelay: r.MaxDelay, Wx: r.Wx,
			Area: copyArea(r.Area), Miles: r.Miles, From: append([]string(nil), r.From...), Issued: r.Issued})
	}
	var ferries map[string][]*Ferry
	for _, fs := range st.Ferries {
		if ferries == nil {
			ferries = map[string][]*Ferry{}
		}
		fe := copyFerry(fs.Ferry)
		fe.crewLine, fe.crewDuty, fe.crewPart, fe.own = fs.CrewLine, fs.CrewDuty, fs.CrewPart, fs.Own
		ferries[fs.Line] = append(ferries[fs.Line], &fe)
	}
	var posn map[string]*Positioning
	for k, pos := range st.Positioned {
		if posn == nil {
			posn = map[string]*Positioning{}
		}
		cp := pos
		posn[k] = &cp
	}
	left := make(map[string]leftAt, len(st.Left))
	for k, l := range st.Left {
		left[k] = leftAt{tail: l.Tail, at: l.At}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !st.Calendar.IsZero() && !st.Calendar.Equal(p.Calendar) {
		// The saved day is of another date of the calendar than the plan:
		// the world's day number moved on while the day was saved. The
		// plan has the saved day, with the lines of its day of the week,
		// and the new day that follows is the day after it.
		p.rotMu.Lock()
		p.Calendar, p.rotDay, p.rotAll = st.Calendar, st.Calendar, nil
		p.calNow.Store(&st.Calendar)
		p.rotMu.Unlock()
	}
	p.Flights = flights
	p.released = setOf(st.Released)
	p.ready = setOf(st.Ready)
	p.Weather = weather
	p.iceHold = copySet(setOf(st.DeIceHold))
	p.Regulations = regs
	p.shut = append([]Shut(nil), st.Shut...)
	p.Summary = st.Summary
	p.ac = copyStrings(st.Aircraft)
	p.acLine = copyStrings(st.Lines)
	p.ferries = ferries
	p.ferrySeq = st.FerrySeq
	p.posn = posn
	p.starts = copyStrings(st.Starts)
	p.left = left
	p.checks, p.night, p.maint = copyMap(st.Checks), copyMap(st.Night), copyMap(st.Maint)
	p.stands = stoodLines(p.night)
	p.dayN, p.fix, p.gate, p.mxPolicy = st.DayN, copyMap(st.Fixes), nil, nil
	for _, id := range st.Gate {
		if p.gate == nil {
			p.gate = map[string]bool{}
		}
		p.gate[id] = true
	}
	for c, list := range st.MxPolicies {
		if p.mxPolicy == nil {
			p.mxPolicy = map[string][]PolicyFrom{}
		}
		p.mxPolicy[c] = append([]PolicyFrom(nil), list...)
	}
	// The crews that change aircraft, and the lines that must be worked
	// again for them: each leg whose line was last worked with another
	// handoff than the present one.
	p.hand, p.seen, p.stale = copyHands(st.Crews), copyHands(st.CrewsSeen), map[string]bool{}
	if p.hand == nil {
		p.hand = map[string]Handoff{}
	}
	if p.seen == nil {
		p.seen = map[string]Handoff{}
	}
	for k, h := range p.hand {
		if s, ok := p.seen[k]; !ok || !s.same(h) {
			p.stale[k] = true
		}
	}
	p.dirty = true
	return nil
}

// RebuildFrom works the day out again from the schedule, as Rebuild does,
// with each aircraft where the caller says it begins the day. It is for a
// world that starts again on a changed schedule: the state of the day
// before does not go back on the new plan, and the aircraft are still
// where that day left them. An aircraft that the new schedule does not
// have is passed over. checks is the days since its check with which each
// aircraft begins the day; an aircraft that it does not have begins as on
// a first day.
func (p *Plan) RebuildFrom(m *world.Manifest, own Own, starts map[string]string, checks map[string]CheckState) {
	if p == nil {
		return
	}
	// The schedule has an aircraft when it has a line on some day of the
	// week: an aircraft that has no leg on this day still stands where
	// the day before left it.
	all := rotations(m, func(world.Flight) bool { return true })
	kept := map[string]string{}
	for lk, at := range starts {
		if len(all[lk]) > 0 {
			kept[lk] = at
		}
	}
	state := map[string]CheckState{}
	for lk, c := range checks {
		if len(all[lk]) > 0 {
			state[lk] = c
		}
	}
	// The day of the world is in the state of the aircraft: the plan that
	// is built takes it from there.
	p.rebuild(m, own, kept, state, p.calendar(), p.DayN())
}
