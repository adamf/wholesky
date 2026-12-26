package dayplan

import (
	"errors"
	"fmt"
	"sort"

	"github.com/adamf/wholesky/internal/refdata"
	"github.com/adamf/wholesky/internal/world"
)

// The gates. An aircraft that lands needs a gate, and a gate is free only
// when the aircraft that was at it has left. The surface pass has the
// gates of each carrier at each airport as 1 group: an arrival takes a
// gate of its carrier that is free, and waits on the taxiway when none
// is. The numbers of this file are the world's. docs/noc.md has them.
//
// The size. A gate has 1 of 2 sizes. A wide-body gate takes any aircraft.
// A narrow-body gate takes an aircraft with 1 aisle and does not take an
// aircraft with 2 (GateSizeOf). A wide-body aircraft therefore takes a
// wide-body gate only. A smaller aircraft takes a narrow-body gate when
// one is free, and a wide-body gate when none is. The 2 sizes are the
// code letters C and E of the aerodrome reference code of ICAO: a
// wingspan of 24 m to less than 36 m, and of 52 m to less than 65 m
// (https://skybrary.aero/articles/icao-aerodrome-reference-code). Each
// type of the world's fleets has 1 of those 2 letters.
//
// The count. A carrier's gates of a size at an airport are the most
// aircraft of that size that its schedule has at a gate there at 1 time,
// and 1 gate more for each 10 of those, or part of 10. The schedule itself
// says how many gates the carrier needs, as the busiest hour says what the
// runway gives. The gates beyond the schedule's own are those that an
// airline keeps for the day that does not go as planned. On a recorded day
// the count of a size is no less than the record's own most: the airline
// had a gate for each of those aircraft. Until 26 December 2026 a gate had
// no size, and the count was of all the carrier's aircraft together.
//
// Who holds a gate. An aircraft holds a gate from its arrival at the gate
// to the departure of the next leg of its line, when that leg leaves the
// same airport no more than GateStand minutes after the arrival, by the
// schedule or by the record. An aircraft that stands longer does not hold
// a gate: a tug takes it to a remote stand, and it takes no gate when it
// comes. So does the last arrival of a line, and the first departure. On
// the day no aircraft holds a gate for more than GateStand minutes. When
// its next leg is late by more than that, or does not fly, a tug takes it
// off the gate.
//
// The wait. An arrival that finds no gate free waits for one, behind the
// arrivals that asked before it. A gate that an aircraft leaves goes to
// the first arrival in that order that it can take. The wait is part of
// the arrival delay (Flight.GateWait): the passengers and the crew come
// off that much later, and the next leg of the aircraft can leave that
// much later. The operations desk does not let an arrival wait longer
// than MaxGateWait minutes. It then sends the aircraft to a remote stand,
// where it holds no gate (Flight.Remote).
//
// The remote stand. A bus takes the passengers, the bags and the crew of
// a flight at a remote stand to the terminal in RemoteStandMin minutes
// (Flight.Bus). The minutes are part of the arrival delay. Until 26
// December 2026 a remote stand had no minutes of its own.
//
// The choice. A seat can choose for an arrival (Flight.GateChoice). With
// GateWaits the arrival waits, as the desk has it. With GateRemote the
// arrival goes to a remote stand at the minute at which it asks, when no
// gate is free then, and does not wait. The plan lists the arrivals that
// wait longer than GateAsk minutes or go to a remote stand (GateWaiters),
// and the world asks the seat about each.
//
// The tow. A seat can also have a tug take an aircraft off a gate, so
// that the gate is free for the arrival (Tow). The departure of that
// aircraft then leaves from a remote stand, RemoteStandMin minutes later.
// The seat names the aircraft, and the plan has the tow as a fact with
// its minute: the pass does not choose an aircraft. A choice in the pass
// by the times of the departures had no answer that stands, because the
// time of a departure that the pass has not worked can change later in
// the same pass.
//
// One answer that stands. The pass does not know how long an arrival
// waits until a gate is free. A departure that waits for the aircraft or
// for the crew of such an arrival is therefore not worked until the
// arrival has its gate: its time is not known before. A flight that has
// landed keeps the wait that it had, and takes the gate that it had at
// that minute (Flight.GateSize).
const (
	// GateStand is the longest that an aircraft holds a gate, in minutes.
	// An aircraft whose schedule has it stand longer holds none.
	GateStand = 180
	// MaxGateWait is the longest that an arrival waits for a gate, in
	// minutes, before the operations desk sends it to a remote stand. It
	// is the same as MaxQueue.
	MaxGateWait = 60
	// RemoteStandMin is the minutes that a bus takes from a remote stand
	// to the terminal with the passengers, the bags and the crew of a
	// flight. It is the world's number: no figure was read.
	RemoteStandMin = 15
	// GateAsk is the wait for a gate, in minutes, beyond which a seat is
	// asked about an arrival. It is the same as RemoteStandMin: a remote
	// stand is the quicker way only for a longer wait.
	GateAsk = 15
	// TowMin is the minutes that a tug needs to have an aircraft off its
	// gate, from the order. It is the world's number: no figure was read.
	TowMin = 15
)

// The sizes of a gate, in Flight.GateSize.
const (
	// GateNarrow is a gate for an aircraft with 1 aisle.
	GateNarrow = 1
	// GateWide is a gate for an aircraft with 2 aisles. A smaller aircraft
	// can take it.
	GateWide = 2
)

// The choices of a seat for an arrival that finds no gate free, in
// Flight.GateChoice.
const (
	GateWaits  = "wait"
	GateRemote = "remote"
)

// GateSizeOf is the size of the gate that an aircraft needs: GateWide for
// a type with 2 aisles, and GateNarrow for each other type. A type that
// the reference table does not have is a wide-body from 250 seats, as it
// is for the time of its de-icing.
func GateSizeOf(equipment string, seats int) int {
	if a, ok := refdata.AircraftType(equipment); ok {
		if a.Widebody() {
			return GateWide
		}
		return GateNarrow
	}
	if seats >= 250 {
		return GateWide
	}
	return GateNarrow
}

// gatesFor is the count of gates of a size that a carrier has at an
// airport where its schedule has at most peak of its aircraft of that
// size at a gate at 1 time.
func gatesFor(peak int) int { return peak + (peak+9)/10 }

// holdsGate says an aircraft that comes to its gate at the minute in and
// leaves at the minute out holds a gate between the 2.
func holdsGate(in, out int) bool { return out >= in && out-in <= GateStand }

// gateKey names the gates of a carrier at an airport.
func gateKey(carrier, ap string) string { return carrier + "/" + ap }

// gateCount is the count of the gates of a group by their size: at 0 the
// narrow-body gates, and at 1 the wide-body gates.
type gateCount [2]int

// gateTick is an aircraft of a size that takes a gate of a group at a
// minute, or leaves it.
type gateTick struct {
	at    int
	leave bool
	group string
	size  int
}

// gatePeaks is the most aircraft of each size that each group has at a
// gate at 1 time. An aircraft that leaves at a minute frees its gate for
// one that comes at that minute.
func gatePeaks(ticks []gateTick) map[string]gateCount {
	sort.Slice(ticks, func(a, b int) bool {
		x, y := ticks[a], ticks[b]
		if x.at != y.at {
			return x.at < y.at
		}
		if x.leave != y.leave {
			return x.leave
		}
		if x.group != y.group {
			return x.group < y.group
		}
		return x.size < y.size
	})
	now, peak := map[string]gateCount{}, map[string]gateCount{}
	for _, t := range ticks {
		n, k := now[t.group], t.size-GateNarrow
		if t.leave {
			n[k]--
			now[t.group] = n
			continue
		}
		n[k]++
		now[t.group] = n
		if pk := peak[t.group]; n[k] > pk[k] {
			pk[k] = n[k]
			peak[t.group] = pk
		}
	}
	return peak
}

// gateTables gives the ground its gates: which aircraft hold a gate
// between 2 legs, the size of the gate that each flight needs, and the
// count of the gates of each carrier at each airport by their size. all
// is the lines of the schedule. ref is the minute at which each flight
// leaves its gate on the reference day, and false for a flight that does
// not fly on that day.
func (g *ground) gateTables(m *world.Manifest, all map[string][]world.Flight, ref func(i int) (int, bool)) {
	g.after, g.before = make([]int32, len(m.Flights)), make([]int32, len(m.Flights))
	g.size = make([]int8, len(m.Flights))
	for i, f := range m.Flights {
		g.after[i], g.before[i] = -1, -1
		g.size[i] = int8(GateSizeOf(f.Equipment, f.Seats))
	}
	var sched, flown []gateTick
	for _, legs := range all {
		for n := 1; n < len(legs); n++ {
			a, b := legs[n-1], legs[n]
			if a.To != b.From {
				continue
			}
			group := gateKey(b.Carrier, b.From)
			ia, ib := g.index[Key(a)], g.index[Key(b)]
			// The aircraft that comes in is the one that holds the gate.
			size := int(g.size[ia])
			if holdsGate(a.ArrMin, b.DepMin) {
				sched = append(sched, gateTick{at: a.ArrMin, group: group, size: size}, gateTick{at: b.DepMin, leave: true, group: group, size: size})
			}
			_, flies := ref(ia)
			out, leaves := ref(ib)
			if !flies || !leaves {
				continue
			}
			if in := a.ArrMin + refArr(a); holdsGate(in, out) {
				g.after[ia], g.before[ib] = int32(ib), int32(ia)
				flown = append(flown, gateTick{at: in, group: group, size: size}, gateTick{at: out, leave: true, group: group, size: size})
			}
		}
	}
	g.gates = map[string]gateCount{}
	for group, peak := range gatePeaks(sched) {
		g.gates[group] = gateCount{gatesFor(peak[0]), gatesFor(peak[1])}
	}
	// The record's own most: on a day that is not a record it is the
	// schedule's.
	for group, peak := range gatePeaks(flown) {
		n := g.gates[group]
		g.gates[group] = gateCount{max(n[0], gatesFor(peak[0])), max(n[1], gatesFor(peak[1]))}
	}
}

// Gates is the count of the gates of a carrier at an airport in the plan:
// 0 when no aircraft of the carrier holds a gate there.
func (p *Plan) Gates(carrier, iata string) int {
	narrow, wide := p.GatesBySize(carrier, iata)
	return narrow + wide
}

// GatesBySize is the count of the narrow-body gates and of the wide-body
// gates of a carrier at an airport in the plan.
func (p *Plan) GatesBySize(carrier, iata string) (narrow, wide int) {
	if p == nil {
		return 0, 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.gr == nil {
		return 0, 0
	}
	n := p.gr.gates[gateKey(carrier, iata)]
	return n[0], n[1]
}

// GateWaiters is the flights that wait longer than GateAsk minutes for a
// gate where they land, or go to a remote stand, as the airports were last
// worked, in the order of the schedule. A seat is asked about each.
func (p *Plan) GateWaiters() []world.Flight {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]world.Flight(nil), p.gateWaits...)
}

// GateAt is the minute of the day at which a flight asks for a gate where
// it lands: its time at the gate without its wait for one and without the
// bus from a remote stand. A choice of a seat for the flight is in time
// before that minute.
func (p *Plan) GateAt(f world.Flight) int {
	fate := p.Of(f)
	return gateAt(f, &fate)
}

// gateAt is the minute at which a flight asks for a gate.
func gateAt(f world.Flight, pf *Flight) int {
	return f.ArrMin + pf.ArrDelay - pf.GateWait - pf.Bus
}

// Holder is an aircraft that holds a gate of a carrier at an airport at a
// minute, by the next leg of its line.
type Holder struct {
	// Next is the leg that the aircraft is to fly from the gate.
	Next world.Flight
	// Leaves is the minute of the day at which the aircraft leaves the
	// gate as the plan stands: the time of Next, or the minute at which a
	// tug takes it off when Next does not fly. NoLeg says Next does not
	// fly.
	Leaves int
	NoLeg  bool
	// Size is the size of the gate that it holds.
	Size int
}

// GateHolders is the aircraft that hold a gate of a carrier at an airport
// at a minute of the day, as the plan stands, in the order of the
// schedule. An aircraft that a tug is to take off its gate is not one of
// them. It is for the question to a seat about an arrival that waits: see
// Tow.
func (p *Plan) GateHolders(m *world.Manifest, carrier, iata string, at int) []Holder {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	g := p.gr
	if g == nil || g.of != m || p.noAirports {
		return nil
	}
	var out []Holder
	for i, f := range m.Flights {
		d := g.after[i]
		pf := p.Flights[g.keys[i]]
		if d < 0 || f.Carrier != carrier || f.To != iata || pf == nil || pf.Cancelled || pf.GateSize == 0 {
			continue
		}
		in := f.ArrMin + pf.ArrDelay
		next, pn := m.Flights[d], p.Flights[g.keys[d]]
		if pn == nil || pn.TowAt > 0 || in > at {
			continue
		}
		h := Holder{Next: next, Leaves: next.DepMin + pn.DepDelay, Size: pf.GateSize}
		if pn.Cancelled {
			h.Leaves, h.NoLeg = in+GateStand, true
		}
		if h.Leaves > at {
			out = append(out, h)
		}
	}
	return out
}

// Tow has a tug take the aircraft of a departure off its gate to a remote
// stand, so that the gate is free for an arrival at the minute at. now is
// the minute of the day, or -1 before the day.
//
// The gate is free from the minute at. The departure leaves from the
// stand, and its passengers go to the aircraft by bus: it leaves
// RemoteStandMin minutes later than it would (Flight.Stand). The tow is a
// fact of the plan, as a retime is, and the surface pass does not decide
// it: the pass frees the gate at that minute each time that it is worked.
// The line of the departure is worked again, and then the airports.
//
// It refuses a departure that leaves its gate before the tug has the
// aircraft off, one whose aircraft holds no gate at that minute, and one
// that a tug takes already. It returns the flights whose fate changed.
func (p *Plan) Tow(m *world.Manifest, f world.Flight, at, now int) ([]world.Flight, error) {
	if p == nil {
		return nil, errors.New("the day has no plan")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.noAirports {
		return nil, errors.New("the plan has no gates")
	}
	g := p.grounds(m)
	i, ok := g.index[Key(f)]
	pf := p.Flights[Key(f)]
	switch {
	case !ok || pf == nil:
		return nil, errors.New("the plan does not have the flight")
	case pf.TowAt > 0:
		return nil, fmt.Errorf("a tug has the aircraft off its gate at minute %d already", pf.TowAt)
	case now >= 0 && at < now:
		return nil, errors.New("the minute of the tow is before the present")
	case gone(f, pf, now) || (!pf.Cancelled && f.DepMin+pf.DepDelay <= at):
		return nil, errors.New("the flight leaves its gate before the tug has the aircraft off")
	}
	b := g.before[i]
	if b < 0 {
		return nil, errors.New("the aircraft of the flight holds no gate")
	}
	in, pb := m.Flights[b], p.Flights[g.keys[b]]
	if pb == nil || pb.Cancelled || pb.GateSize == 0 || in.ArrMin+pb.ArrDelay > at || in.ArrMin+pb.ArrDelay+GateStand <= at {
		return nil, errors.New("the aircraft of the flight is not at a gate at that minute")
	}
	p.tally(pf, -1)
	pf.TowAt, pf.Stand = at, RemoteStandMin
	p.tally(pf, +1)
	p.dirty = true
	// The aircraft holds a gate, so the flight is a leg of a line.
	changed := append([]world.Flight{f}, p.rework(m, lineKey(f.Carrier, f.Tail), now)...)
	changed = append(changed, p.surface(m, now)...)
	seen := map[string]bool{}
	out := changed[:0]
	for _, c := range changed {
		if !seen[Key(c)] {
			seen[Key(c)] = true
			out = append(out, c)
		}
	}
	return out, nil
}

// gateRun is the gates of the day's airports as the surface pass works
// them: the gates of each size that are taken in each group, and the
// arrivals that wait for one, in the order that they asked.
type gateRun struct {
	used  map[string]gateCount
	queue map[string][]int32
}

func (r *gateRun) init() { r.used, r.queue = map[string]gateCount{}, map[string][]int32{} }

// free is the size of the gate of a group that an aircraft takes at the
// present, and 0 when no gate that it can take is free. have is the count
// of the gates of the group, and size the size that the aircraft needs. A
// smaller aircraft takes a narrow-body gate before a wide-body gate.
func (r *gateRun) free(group string, have gateCount, size int) int {
	used := r.used[group]
	if size == GateNarrow && used[0] < have[0] {
		return GateNarrow
	}
	if used[1] < have[1] {
		return GateWide
	}
	return 0
}

// take has an aircraft take a gate of a size of a group, and leave has it
// leave one.
func (r *gateRun) take(group string, size int) {
	used := r.used[group]
	used[size-GateNarrow]++
	r.used[group] = used
}

func (r *gateRun) leave(group string, size int) {
	used := r.used[group]
	used[size-GateNarrow]--
	r.used[group] = used
}
