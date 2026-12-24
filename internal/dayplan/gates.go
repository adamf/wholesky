package dayplan

import (
	"sort"

	"github.com/adamf/wholesky/internal/world"
)

// The gates. An aircraft that lands needs a gate, and a gate is free only
// when the aircraft that was at it has left. The surface pass has the
// gates of each carrier at each airport as 1 group: an arrival takes any
// gate of its carrier that is free, and waits on the taxiway when none
// is. The numbers of this file are the world's. docs/noc.md has them.
//
// The count. A carrier's gates at an airport are the most aircraft that
// its schedule has at a gate there at 1 time, and 1 gate more for each 10
// of those, or part of 10. The schedule itself says how many gates the
// carrier needs, as the busiest hour says what the runway gives. The
// gates beyond the schedule's own are those that an airline keeps for the
// day that does not go as planned. On a recorded day the count is no less
// than the record's own most: the airline had a gate for each of those
// aircraft.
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
// arrivals that asked before it. Its wait is part of its arrival delay
// (Flight.GateWait): the passengers and the crew come off that much
// later, and the next leg of the aircraft can leave that much later. The
// operations desk does not let an arrival wait longer than MaxGateWait
// minutes. It then sends the aircraft to a remote stand, where it holds no
// gate (Flight.Remote).
//
// One answer that stands. The pass does not know how long an arrival
// waits until a gate is free. A departure that waits for the aircraft or
// for the crew of such an arrival is therefore not worked until the
// arrival has its gate: its time is not known before. A flight that has
// landed keeps the wait that it had, and takes its gate at that minute.
const (
	// GateStand is the longest that an aircraft holds a gate, in minutes.
	// An aircraft whose schedule has it stand longer holds none.
	GateStand = 180
	// MaxGateWait is the longest that an arrival waits for a gate, in
	// minutes, before the operations desk sends it to a remote stand. It
	// is the same as MaxQueue.
	MaxGateWait = 60
)

// gatesFor is the count of gates of a carrier at an airport whose
// schedule has at most peak of its aircraft at a gate at 1 time.
func gatesFor(peak int) int { return peak + (peak+9)/10 }

// holdsGate says an aircraft that comes to its gate at the minute in and
// leaves at the minute out holds a gate between the 2.
func holdsGate(in, out int) bool { return out >= in && out-in <= GateStand }

// gateKey names the gates of a carrier at an airport.
func gateKey(carrier, ap string) string { return carrier + "/" + ap }

// gateTick is an aircraft that takes a gate of a group at a minute, or
// leaves it.
type gateTick struct {
	at    int
	leave bool
	group string
}

// gatePeaks is the most aircraft that each group has at a gate at 1 time.
// An aircraft that leaves at a minute frees its gate for one that comes
// at that minute.
func gatePeaks(ticks []gateTick) map[string]int {
	sort.Slice(ticks, func(a, b int) bool {
		x, y := ticks[a], ticks[b]
		if x.at != y.at {
			return x.at < y.at
		}
		if x.leave != y.leave {
			return x.leave
		}
		return x.group < y.group
	})
	now, peak := map[string]int{}, map[string]int{}
	for _, t := range ticks {
		if t.leave {
			now[t.group]--
			continue
		}
		now[t.group]++
		peak[t.group] = max(peak[t.group], now[t.group])
	}
	return peak
}

// gateTables gives the ground its gates: which aircraft hold a gate
// between 2 legs, and the count of the gates of each carrier at each
// airport. all is the lines of the schedule. ref is the minute at which
// each flight leaves its gate on the reference day, and false for a
// flight that does not fly on that day.
func (g *ground) gateTables(m *world.Manifest, all map[string][]world.Flight, ref func(i int) (int, bool)) {
	g.after, g.before = make([]int32, len(m.Flights)), make([]int32, len(m.Flights))
	for i := range g.after {
		g.after[i], g.before[i] = -1, -1
	}
	var sched, flown []gateTick
	for _, legs := range all {
		for n := 1; n < len(legs); n++ {
			a, b := legs[n-1], legs[n]
			if a.To != b.From {
				continue
			}
			group := gateKey(b.Carrier, b.From)
			if holdsGate(a.ArrMin, b.DepMin) {
				sched = append(sched, gateTick{at: a.ArrMin, group: group}, gateTick{at: b.DepMin, leave: true, group: group})
			}
			ia, ib := g.index[Key(a)], g.index[Key(b)]
			_, flies := ref(ia)
			out, leaves := ref(ib)
			if !flies || !leaves {
				continue
			}
			if in := a.ArrMin + refArr(a); holdsGate(in, out) {
				g.after[ia], g.before[ib] = int32(ib), int32(ia)
				flown = append(flown, gateTick{at: in, group: group}, gateTick{at: out, leave: true, group: group})
			}
		}
	}
	g.gates = map[string]int{}
	for group, peak := range gatePeaks(sched) {
		g.gates[group] = gatesFor(peak)
	}
	// The record's own most: on a day that is not a record it is the
	// schedule's.
	for group, peak := range gatePeaks(flown) {
		g.gates[group] = max(g.gates[group], gatesFor(peak))
	}
}

// Gates is the count of the gates of a carrier at an airport in the plan:
// 0 when no aircraft of the carrier holds a gate there.
func (p *Plan) Gates(carrier, iata string) int {
	if p == nil {
		return 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.gr == nil {
		return 0
	}
	return p.gr.gates[gateKey(carrier, iata)]
}

// gateRun is the gates of the day's airports as the surface pass works
// them: the aircraft at the gates of each group, and the arrivals that
// wait for one, in the order that they asked.
type gateRun struct {
	used  map[string]int
	queue map[string][]int32
}

func (r *gateRun) init() { r.used, r.queue = map[string]int{}, map[string][]int32{} }
