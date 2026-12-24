package dayplan

import (
	"container/heap"
	"math"
	"sort"

	"github.com/adamf/wholesky/internal/airport"
	"github.com/adamf/wholesky/internal/world"
)

// The airports. A line is worked alone, leg by leg, and an airport is
// shared: the departures of every carrier use its runway. The plan
// therefore works the airports in a pass of its own, after the lines, in
// the order of time across the whole day. It is called the surface pass.
//
// The runway. A departure leaves its gate, taxies for the airport's taxi
// time, and asks for the runway. The runway gives 1 take-off each 60/rate
// minutes, to the departures in the order that they ask. A departure that
// finds the runway taken waits in the queue, and that wait is part of its
// taxi time.
//
// What the wait changes. The scheduled block time of a flight already has
// the airport's usual taxi time in it, queue and all: an airline plans a
// block time from the times that the flight took before. The plan
// therefore works the queue 2 times. The first time is the reference day:
// each departure at its scheduled time, or at its recorded time on a
// recorded day, with the runway at its normal rate. The wait that a
// flight has on the reference day is in its block time, or in its record.
// The second time is the day as it stands, with the rate that the weather
// leaves. Only the wait beyond the reference wait is a delay: the flight
// takes off that much later and lands that much later. Its time off the
// gate does not change. On a recorded day that nothing changed, the 2
// waits are equal and the record stands to the minute.
//
// The gate hold. A tower does not let a queue grow without limit, and an
// aircraft may not stay on the tarmac with its passengers for 3 hours (14
// CFR 259.4). A departure that would wait longer than MaxQueue for the
// runway keeps its place in the queue and waits the rest of the time at
// its gate: it leaves the gate later. This is departure metering. The
// limit is the world's number.
//
// The wait can be shorter than the reference wait, too. The flight then
// makes up that many minutes of its delay, and it does not land before
// the time that it had.
//
// The rate. The runway's normal rate is the busiest scheduled hour of
// departures at the airport, and no less than RunwayFloor. A weather cell
// over the airport cuts the rate to the cell's fraction for the cell's
// hours, as it cuts the arrivals.
//
// The pass changes a flight's wait, works the flight's line again, and
// goes on. A change at one minute changes only what comes after that
// minute: the flight lands later, and the legs of its aircraft after it
// can leave later. The pass therefore sees each event once, in order, and
// ends with a day that agrees with itself.
const (
	// MaxQueue is the longest that a departure waits in the queue for the
	// runway, in minutes. A longer wait is taken at the gate.
	MaxQueue = 60
	// RunwayFloor is the least rate of an airport's runway, in departures
	// an hour: 1 runway that the arrivals use too. A runway that only
	// departures use gives about 40 an hour when the queue for it is never
	// empty: 42 at New York JFK, 39.7 at Newark, 42.4 at Boston and 46 at
	// Philadelphia in visual conditions (Simaiakis and Balakrishnan,
	// "Queuing Models of Airport Departure Processes for Emissions
	// Reduction", Transportation Research Record 2184,
	// https://www.mit.edu/~hamsa/pubs/SimaiakisBalakrishnanTRR.pdf). The
	// floor is half of that, and the half is the world's number.
	RunwayFloor = 20
)

// ground is what the plan keeps of the airports of a schedule. It is built
// with the plan and does not change in the day.
type ground struct {
	of *world.Manifest
	// index is the place of each flight in the schedule, by the plan's key.
	index map[string]int
	keys  []string
	// out and in are each airport's taxi times, in minutes, and rate its
	// runway's normal rate, in departures an hour.
	out, in map[string]int
	rate    map[string]float64
	// base is each flight's wait for the runway on the reference day, in
	// minutes.
	base []int
	// free is each airport's taxi time from the gate to the runway with
	// no wait: its taxi time less the mean wait of its reference day, and
	// no less than half its taxi time.
	free map[string]int
}

// newGround builds the tables of a schedule's airports. ref is the minute
// at which each flight leaves its gate on the reference day, and false for
// a flight that does not fly on that day.
func newGround(m *world.Manifest, ref func(i int) (int, bool)) *ground {
	g := &ground{of: m, index: make(map[string]int, len(m.Flights)), keys: make([]string, len(m.Flights)),
		out: map[string]int{}, in: map[string]int{}, rate: map[string]float64{}, base: make([]int, len(m.Flights))}
	perDay := map[string]int{}
	perHour := map[string]map[int]int{}
	for i, f := range m.Flights {
		g.keys[i] = Key(f)
		g.index[g.keys[i]] = i
		perDay[f.From]++
		if perHour[f.From] == nil {
			perHour[f.From] = map[int]int{}
		}
		perHour[f.From][(f.DepMin/60)%24]++
	}
	for ap, n := range perDay {
		g.out[ap], g.in[ap] = airport.Taxi(ap, n)
		peak := 0
		for _, k := range perHour[ap] {
			peak = max(peak, k)
		}
		g.rate[ap] = math.Max(float64(peak), RunwayFloor)
	}
	for _, f := range m.Flights {
		if _, ok := g.in[f.To]; !ok {
			g.out[f.To], g.in[f.To] = airport.Taxi(f.To, 0)
			g.rate[f.To] = RunwayFloor
		}
	}
	// The reference day: each flight at its reference time, the runway at
	// its normal rate.
	var q runwayQueue
	q.init()
	waits, asked := map[string]int{}, map[string]int{}
	order := make([]surfEvent, 0, len(m.Flights))
	for i := range m.Flights {
		if at, ok := ref(i); ok {
			order = append(order, surfEvent{at: at, i: int32(i)})
		}
	}
	sort.Slice(order, func(a, b int) bool { return order[a].before(order[b]) })
	for _, e := range order {
		f := m.Flights[e.i]
		_, wait := q.take(f.From, float64(e.at+g.out[f.From]), 60/g.rate[f.From])
		g.base[e.i] = wait
		waits[f.From] += wait
		asked[f.From]++
	}
	// An airport's taxi time is the mean of its day, and the reference
	// day's waits are part of it.
	g.free = make(map[string]int, len(g.out))
	for ap, out := range g.out {
		mean := 0
		if asked[ap] > 0 {
			mean = int(math.Round(float64(waits[ap]) / float64(asked[ap])))
		}
		g.free[ap] = max(out-mean, (out+1)/2)
	}
	return g
}

// runwayQueue is the runways of the day's airports: the minute from which
// each is free.
type runwayQueue struct{ free map[string]float64 }

func (q *runwayQueue) init() { q.free = map[string]float64{} }

// take gives a departure that asks for an airport's runway at the minute
// want the first take-off time that is free, and returns that time and
// the whole minutes that the departure waits. The runway is then taken
// for iv minutes.
func (q *runwayQueue) take(ap string, want, iv float64) (slot float64, wait int) {
	slot = math.Max(want, q.free[ap])
	q.free[ap] = slot + iv
	return slot, int(math.Round(slot - want))
}

// surfEvent is one event of the surface pass: flight i does something at
// the minute at.
type surfEvent struct {
	at   int
	kind int8
	i    int32
}

// The kinds of event, in the order that they are worked at 1 minute.
const (
	evRunway = iota // a departure is ready to leave its gate
)

func (a surfEvent) before(b surfEvent) bool {
	if a.at != b.at {
		return a.at < b.at
	}
	if a.kind != b.kind {
		return a.kind < b.kind
	}
	return a.i < b.i
}

type surfHeap []surfEvent

func (h surfHeap) Len() int           { return len(h) }
func (h surfHeap) Less(i, j int) bool { return h[i].before(h[j]) }
func (h surfHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *surfHeap) Push(x any)        { *h = append(*h, x.(surfEvent)) }
func (h *surfHeap) Pop() any {
	old := *h
	e := old[len(old)-1]
	*h = old[:len(old)-1]
	return e
}

// grounds is the airports' tables for the plan's schedule. The reference
// day of a flight with a record is the record.
func (p *Plan) grounds(m *world.Manifest) *ground {
	if p.gr == nil || p.gr.of != m {
		p.gr = newGround(m, func(i int) (int, bool) {
			f := m.Flights[i]
			if f.Actual == nil {
				return f.DepMin, true
			}
			return f.DepMin + f.Actual.DepDelay, !f.Actual.Cancelled
		})
	}
	return p.gr
}

// taxiOut is the taxi time from the gate to the runway at an airport.
func (p *Plan) taxiOut(ap string) int {
	out, _ := p.TaxiTimes(ap)
	return out
}

// TaxiTimes is an airport's taxi times in the plan, in minutes: from the
// gate to the runway with no queue beyond the usual one, and from the
// runway to the gate.
func (p *Plan) TaxiTimes(iata string) (out, in int) {
	if p == nil || p.gr == nil {
		return airport.Taxi(iata, 0)
	}
	if o, ok := p.gr.out[iata]; ok {
		return o, p.gr.in[iata]
	}
	return airport.Taxi(iata, 0)
}

// TaxiOut is the minutes from a flight's gate to its take-off on the day:
// the airport's taxi time with no wait, the wait for the runway that the
// flight's schedule or record has, and the wait that the day adds to it
// or takes from it.
func (p *Plan) TaxiOut(f world.Flight) int {
	if p == nil || p.gr == nil {
		out, _ := airport.Taxi(f.From, 0)
		return out
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	i, ok := p.gr.index[Key(f)]
	pf := p.Flights[Key(f)]
	if !ok || pf == nil {
		return p.gr.out[f.From]
	}
	return p.gr.free[f.From] + p.gr.base[i] + pf.Queue
}

// TaxiIn is the minutes from a flight's landing to its gate.
func (p *Plan) TaxiIn(f world.Flight) int {
	_, in := p.TaxiTimes(f.To)
	return in
}

// RunwayRate is an airport's normal rate of departures an hour in the
// plan, and the rate at a minute of the day with the weather.
func (p *Plan) RunwayRate(iata string, at int) (normal, now float64) {
	if p == nil || p.gr == nil {
		return 0, 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	normal = p.gr.rate[iata]
	return normal, normal * p.rateFactor(iata, float64(at))
}

// rateFactor is the fraction of its normal rate that an airport's runway
// gives at a minute: the least fraction of the weather cells over it.
func (p *Plan) rateFactor(ap string, at float64) float64 {
	f := 1.0
	for i := range p.Weather {
		c := &p.Weather[i]
		if at < float64(c.Start) || at >= float64(c.End) || c.Factor <= 0 || c.Factor >= f {
			continue
		}
		for _, a := range c.Airports {
			if a == ap {
				f = c.Factor
				break
			}
		}
	}
	return f
}

// Surface works the airports of the day again when the day has changed
// since they were last worked: see the head of this file. now is the
// minute of the day, or -1 before the day. A flight that has left its gate
// keeps its fate. It returns the flights whose fate changed.
func (p *Plan) Surface(m *world.Manifest, now int) []world.Flight {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.dirty {
		return nil
	}
	return p.surface(m, now)
}

// surface is the surface pass. The caller holds the lock, or is the only
// user of the plan.
func (p *Plan) surface(m *world.Manifest, now int) []world.Flight {
	if p.noAirports {
		p.dirty = false
		return nil
	}
	g := p.grounds(m)
	all, _ := p.lines(m)
	done := make([]bool, len(m.Flights))
	h := &surfHeap{}
	// ready is the minute at which a flight is ready to leave its gate:
	// its time off the gate without the tower's hold.
	ready := func(f world.Flight, pf *Flight) int { return f.DepMin + pf.DepDelay - pf.Hold }
	push := func(i int) {
		pf := p.Flights[g.keys[i]]
		if pf == nil || pf.Cancelled || done[i] {
			return
		}
		*h = append(*h, surfEvent{at: ready(m.Flights[i], pf), kind: evRunway, i: int32(i)})
	}
	for i := range m.Flights {
		push(i)
	}
	heap.Init(h)
	before := map[string]Flight{}
	var touched []world.Flight
	note := func(f world.Flight) {
		if _, ok := before[Key(f)]; !ok {
			before[Key(f)] = *p.Flights[Key(f)]
			touched = append(touched, f)
		}
	}
	// again works a flight's line again after the pass changed the flight,
	// and puts the events of the line that are still to come back in the
	// order.
	again := func(f world.Flight, pf *Flight) {
		lk := lineKey(f.Carrier, f.Tail)
		if f.Tail == "" || len(all[lk]) == 0 {
			pf.DepDelay, pf.ArrDelay = p.standing(f, pf)
			return
		}
		group := p.group(lk)
		for _, l := range group {
			for _, leg := range all[l] {
				note(leg)
			}
		}
		p.work(m, group, now, true)
		p.Summary.Duties = p.dutiesCut + p.Summary.Reserves
		for _, l := range group {
			for _, leg := range all[l] {
				i := g.index[Key(leg)]
				if pl := p.Flights[g.keys[i]]; pl != nil && !pl.Cancelled && !done[i] {
					heap.Push(h, surfEvent{at: ready(leg, pl), kind: evRunway, i: int32(i)})
				}
			}
		}
	}
	var q runwayQueue
	q.init()
	for h.Len() > 0 {
		e := heap.Pop(h).(surfEvent)
		f := m.Flights[e.i]
		pf := p.Flights[g.keys[e.i]]
		if done[e.i] || pf == nil || pf.Cancelled || ready(f, pf) != e.at {
			// Worked already, or the line was worked again and the flight
			// has another event at its new time.
			continue
		}
		done[e.i] = true
		want := float64(e.at + g.out[f.From])
		iv := 60 / (g.rate[f.From] * p.rateFactor(f.From, want))
		_, wait := q.take(f.From, want, iv)
		if gone(f, pf, now) {
			// It has left its gate, and keeps the wait that it had. The
			// runway is taken for it.
			continue
		}
		limit := max(MaxQueue, g.base[e.i])
		hold := max(0, wait-limit)
		queue := min(wait, limit) - g.base[e.i]
		if hold == pf.Hold && queue == pf.Queue {
			continue
		}
		note(f)
		p.tally(pf, -1)
		pf.Hold, pf.Queue = hold, queue
		p.tally(pf, +1)
		again(f, pf)
	}
	p.dirty = false
	var changed []world.Flight
	for _, f := range touched {
		b, pf := before[Key(f)], p.Flights[Key(f)]
		if b.DepDelay != pf.DepDelay || b.ArrDelay != pf.ArrDelay || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve || b.Reason != pf.Reason {
			changed = append(changed, f)
		}
	}
	return changed
}
