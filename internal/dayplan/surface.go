package dayplan

import (
	"container/heap"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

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
// The night. An airport with a published night rule is closed to a
// take-off or a landing in its hours (internal/airport/curfew.go). A
// flight that the schedule or the record has in those hours has the
// airport's leave, and the rule does not touch it. A flight that the day
// pushes into them cannot leave or land there. The operations desk then
// holds it at its gate until the airport opens, when that is no more than
// MaxCurfewHold minutes away, and cancels it when it is more: the night
// is longer than that from its start, so a flight that misses the evening
// is cancelled in most cases. A seat can choose the other, or have a
// flight that cannot land fly to the nearest airport that is open. A
// flight that is in the air when its landing falls in the hours goes to
// that airport: nobody can hold it.
//
// The pads and the gates. In snow a departure is de-iced before it asks
// for the runway, and the pads of an airport have a rate of their own
// (deice.go). An arrival needs a gate of its carrier, and waits for one
// that a late departure still holds (gates.go). Both are worked in this
// pass, in the same order of time.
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
	// MaxCurfewHold is the longest that the operations desk holds a flight
	// for an airport's night rule, in minutes, before it cancels it. It is
	// the world's number, and the same as MaxSlotDelay.
	MaxCurfewHold = 180
	// maxStops is the most times that the desk holds 1 flight for night
	// rules in 1 pass. A flight that is held at one airport can come to
	// the hours of the other, and is then held again. The hours of 2
	// airports leave a time that is open to a flight after 1 or 2 holds.
	// The pass cancels a flight that it would hold more often than this,
	// so that no fault in a rule can keep the pass from its end.
	maxStops = 4
)

// The choices of a seat for a flight that a night rule stops, in
// Flight.CurfewChoice.
const (
	CurfewHold   = "hold"
	CurfewCancel = "cancel"
	CurfewDivert = "divert"
)

// reasonCurfew begins the reason of a flight that is cancelled for an
// airport's night rule.
const reasonCurfew = "curfew"

// ForCurfew says a flight is cancelled for an airport's night rule.
func (f Flight) ForCurfew() bool { return f.Cancelled && strings.HasPrefix(f.Reason, reasonCurfew) }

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
	// night is the airports with a night rule, each with its own clock,
	// and day the date of the plan. leaveOut and leaveIn say a flight's
	// reference day has its take-off or its landing in the hours of the
	// rule: the flight has the airport's leave.
	night             map[string]nightRule
	day               time.Time
	leaveOut, leaveIn []bool
	// where is each airport's place, for the nearest airport that is open.
	where map[string][2]float64
	// gates is the count of the gates of each carrier at each airport by
	// their size, by gateKey. after is, for each flight whose aircraft
	// holds a gate when it has landed, the place of the next leg of its
	// line, and before the place of the flight for that leg; -1 for each
	// other flight. size is the size of the gate that the aircraft of each
	// flight needs. See gates.go.
	gates         map[string]gateCount
	after, before []int32
	size          []int8
}

// roundMin and ceilMin are a time in whole minutes: the nearest, and the
// next.
func roundMin(x float64) int { return int(math.Round(x)) }
func ceilMin(x float64) int  { return int(math.Ceil(x)) }

// nightRule is an airport's night rule and its clock.
type nightRule struct {
	airport.Curfew
	loc *time.Location
}

// closed says an airport is closed at a minute of the plan's day to a
// take-off or a landing, and for how many minutes. late says the flight
// was planned outside the hours.
func (g *ground) closed(ap string, minute int, departure, late bool) (bool, int) {
	r, ok := g.night[ap]
	if !ok {
		return false, 0
	}
	return r.Closed(g.day.Add(time.Duration(minute)*time.Minute).In(r.loc), departure, late)
}

// open is the nearest airport to one that is closed to a landing at a
// minute, that is itself open then; "" when the schedule has none.
func (g *ground) open(ap string, minute int) string {
	from, ok := g.where[ap]
	best, bestKM := "", 0.0
	for other, at := range g.where {
		if _, used := g.out[other]; !ok || !used {
			continue
		}
		if shut, _ := g.closed(other, minute, false, true); shut {
			continue
		}
		if km := distKM(from[0], from[1], at[0], at[1]); best == "" || km < bestKM || (km == bestKM && other < best) {
			best, bestKM = other, km
		}
	}
	return best
}

// newGround builds the tables of a schedule's airports. ref is the minute
// at which each flight leaves its gate on the reference day, and false for
// a flight that does not fly on that day.
func newGround(m *world.Manifest, day time.Time, all map[string][]world.Flight, taxi func(string, int) (int, int), ref func(i int) (int, bool)) *ground {
	g := &ground{of: m, index: make(map[string]int, len(m.Flights)), keys: make([]string, len(m.Flights)),
		out: map[string]int{}, in: map[string]int{}, rate: map[string]float64{}, base: make([]int, len(m.Flights)),
		night: map[string]nightRule{}, day: day, where: map[string][2]float64{},
		leaveOut: make([]bool, len(m.Flights)), leaveIn: make([]bool, len(m.Flights))}
	for _, a := range m.Airports {
		g.where[a.IATA] = [2]float64{a.Lat, a.Lon}
		if c, ok := airport.CurfewOf(a.IATA); ok && a.TZ != "" {
			if loc, err := time.LoadLocation(a.TZ); err == nil {
				g.night[a.IATA] = nightRule{Curfew: c, loc: loc}
			}
		}
	}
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
		g.out[ap], g.in[ap] = taxi(ap, n)
		peak := 0
		for _, k := range perHour[ap] {
			peak = max(peak, k)
		}
		g.rate[ap] = math.Max(float64(peak), RunwayFloor)
	}
	for _, f := range m.Flights {
		if _, ok := g.in[f.To]; !ok {
			g.out[f.To], g.in[f.To] = taxi(f.To, 0)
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
	// The flights that the reference day has in the hours of a night rule.
	if len(g.night) > 0 {
		for i, f := range m.Flights {
			at, ok := ref(i)
			if !ok {
				continue
			}
			g.leaveOut[i], _ = g.closed(f.From, at+g.out[f.From]+g.base[i], true, false)
			g.leaveIn[i], _ = g.closed(f.To, f.ArrMin+refArr(f)-g.in[f.To], false, false)
		}
	}
	g.gateTables(m, all, ref)
	return g
}

// refArr is the delay with which a flight lands on its reference day.
func refArr(f world.Flight) int {
	if f.Actual == nil {
		return 0
	}
	return f.Actual.ArrDelay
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

// The kinds of event, in the order that they are worked at 1 minute. An
// arrival that has landed takes the gate that it had before any other is
// given one. An aircraft that leaves a gate at a minute frees it for an
// arrival that waits: the event that frees the gate is put in the order
// when the departure is worked, and it is the next that the pass works.
// The desk sends an arrival to a remote stand when the departures of the
// minute have left.
const (
	evTake   = iota // an arrival that has landed takes the gate that it had
	evFree          // an aircraft leaves its gate, or a tug takes it off
	evGate          // an arrival asks for a gate
	evPad           // a departure is ready to leave its gate
	evRunway        // a departure is off the pads and asks for the runway
	evRemote        // an arrival has waited MaxGateWait minutes for a gate
)

// The states of an arrival in the surface pass.
const (
	arrNone  = iota // it has not asked for a gate
	arrWaits        // it waits for one
	arrIn           // it has its gate, or needs none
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
		all, _ := p.lines(m)
		p.gr = newGround(m, p.Day, all, p.taxiOf, func(i int) (int, bool) {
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
	out, _ := p.taxiTimes(ap)
	return out
}

// TaxiTimes is an airport's taxi times in the plan, in minutes: from the
// gate to the runway with no queue beyond the usual one, and from the
// runway to the gate.
//
// It holds the plan's lock for the reading. The plan of a new day takes
// the airports' tables of that day under the lock (rebuild), and a
// reader with no lock read the tables while the midnight wrote them: the
// race detector found it on 30 December 2026 in the lobby's reading of
// the taxi times.
func (p *Plan) TaxiTimes(iata string) (out, in int) {
	if p == nil {
		return airport.Taxi(iata, 0)
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.taxiTimes(iata)
}

// taxiTimes is TaxiTimes for a caller that holds the plan's lock, or that
// builds a plan which no other goroutine has yet.
func (p *Plan) taxiTimes(iata string) (out, in int) {
	if p.gr != nil {
		if o, ok := p.gr.out[iata]; ok {
			return o, p.gr.in[iata]
		}
	}
	return p.taxiOf(iata, 0)
}

// taxiOf is an airport's taxi times by its code and its departures a day:
// those of the plan's own table when it has one (Options.Taxi), and the
// published means when it has none.
func (p *Plan) taxiOf(iata string, departuresPerDay int) (out, in int) {
	if p.taxi != nil {
		return p.taxi(iata, departuresPerDay)
	}
	return airport.Taxi(iata, departuresPerDay)
}

// TaxiOut is the minutes from a flight's gate to its take-off on the day:
// the airport's taxi time with no wait, the wait for the runway that the
// flight's schedule or record has, and the wait that the day adds to it
// or takes from it.
func (p *Plan) TaxiOut(f world.Flight) int {
	if p == nil {
		out, _ := airport.Taxi(f.From, 0)
		return out
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.gr == nil {
		out, _ := p.taxiOf(f.From, 0)
		return out
	}
	i, ok := p.gr.index[Key(f)]
	pf := p.Flights[Key(f)]
	if !ok || pf == nil {
		return p.gr.out[f.From]
	}
	return p.gr.free[f.From] + p.gr.base[i] + pf.Queue
}

// TaxiIn is the minutes from a flight's landing to its gate on the day:
// the airport's taxi time, and the flight's wait for a gate.
func (p *Plan) TaxiIn(f world.Flight) int {
	if p == nil {
		_, in := airport.Taxi(f.To, 0)
		return in
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, in := p.taxiTimes(f.To)
	if p.gr == nil {
		return in
	}
	if pf := p.Flights[Key(f)]; pf != nil {
		in += pf.GateWait + pf.Bus
	}
	return in
}

// RunwayRate is an airport's normal rate of departures an hour in the
// plan, and the rate at a minute of the day with the weather.
func (p *Plan) RunwayRate(iata string, at int) (normal, now float64) {
	if p == nil {
		return 0, 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.gr == nil {
		return 0, 0
	}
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

// night says a night rule holds, cancels or diverts the flight.
func (f *Flight) night() bool { return f.Curfew > 0 || f.Divert != "" || f.ForCurfew() }

// Nights is the flights that a night rule holds, cancels or diverts, as
// the airports were last worked, in the order of the schedule.
func (p *Plan) Nights() []world.Flight {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]world.Flight(nil), p.nights...)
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
	// ready is the minute at which a flight is ready to leave its gate:
	// its time off the gate without its de-icing and the tower's hold.
	ready := func(f world.Flight, pf *Flight) int { return f.DepMin + pf.DepDelay - pf.Hold - pf.DeIce }
	before := map[string]Flight{}
	var touched []world.Flight
	note := func(f world.Flight) {
		if _, ok := before[Key(f)]; !ok {
			before[Key(f)] = *p.Flights[Key(f)]
			touched = append(touched, f)
		}
	}
	// The pass works each event once, in the order of time, and a change
	// at one minute changes what comes after that minute. One thing can
	// change what came before. Where a crew is more than ReserveCall
	// minutes late for a leg, the crew that is at the station keeps its
	// aircraft and the leg leaves at its own time (keep, in pairing.go).
	// The flight that the late crew is on can take the runway after that
	// time, and land some minutes sooner or later than it was to: the
	// crew is then no longer too late, or is too late where it was not,
	// and the leg has another time. The pass has worked the leg at the
	// first time. It then begins again from the day as it now stands, and
	// works each flight at the time that it has. again says the pass can
	// begin again. It returns false when it must.
	pass := func(again bool) bool { return p.surfaceOnce(m, now, g, all, ready, note, again) }
	for n := 0; !pass(n < maxPasses); n++ {
		p.surfaceAgain++
	}
	p.nights, p.gateWaits = p.nights[:0], p.gateWaits[:0]
	for i, f := range m.Flights {
		pf := p.Flights[g.keys[i]]
		if pf == nil {
			continue
		}
		if pf.night() {
			p.nights = append(p.nights, f)
		}
		if !pf.Cancelled && (pf.GateWait > GateAsk || pf.Remote) {
			p.gateWaits = append(p.gateWaits, f)
		}
	}
	p.dirty = false
	// The reserves that the lines called when they were worked again are
	// duties of the day.
	p.Summary.Duties = p.dutiesCut + p.Summary.Reserves
	var changed []world.Flight
	for _, f := range touched {
		b, pf := before[Key(f)], p.Flights[Key(f)]
		if b.DepDelay != pf.DepDelay || b.ArrDelay != pf.ArrDelay || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve || b.Reason != pf.Reason {
			changed = append(changed, f)
		}
	}
	return changed
}

// maxPasses is the most times that the surface pass begins again in 1
// call. The limit is there so that no fault in a rule can keep the pass
// from its end: SurfacePasses counts the times that it was reached. A
// test sets it.
var maxPasses = 8

// SurfacePasses is the count of the times that the surface pass began
// again because a flight that it had worked had another time, and the
// count of the times that it did not begin again because it had done so
// maxPasses times. A plan with a second count that is not 0 can have a
// flight whose wait for the runway is of another time than its own.
func (p *Plan) SurfacePasses() (again, gaveUp int) {
	if p == nil {
		return 0, 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.surfaceAgain, p.surfaceDrops
}

// surfaceOnce is the surface pass from its first event to its last. again
// says it can stop and ask to begin again: it then returns false.
func (p *Plan) surfaceOnce(m *world.Manifest, now int, g *ground, all map[string][]world.Flight, ready func(world.Flight, *Flight) int, note func(world.Flight), restart bool) bool {
	// done says the pass has worked the departure of a flight to its end,
	// and doneAt is the minute at which the flight was ready when the pass
	// began to work it.
	done := make([]bool, len(m.Flights))
	doneAt := make([]int, len(m.Flights))
	// ice is the de-icing of each departure, arr the state of each arrival,
	// arrAt the minute at which it asked for a gate, and holds the size of
	// the gate that its aircraft is at, or 0.
	ice := make([]iceRun, len(m.Flights))
	for i := range ice {
		ice[i].from = -1
	}
	arr := make([]int8, len(m.Flights))
	arrAt := make([]int, len(m.Flights))
	holds := make([]int8, len(m.Flights))
	h := &surfHeap{}
	push := func(i int) {
		pf := p.Flights[g.keys[i]]
		if pf == nil || pf.Cancelled || done[i] {
			return
		}
		*h = append(*h, surfEvent{at: ready(m.Flights[i], pf), kind: evPad, i: int32(i)})
	}
	// What the desk did for a night rule is worked out again from a day
	// with none of it: a flight that the day no longer pushes into the
	// night leaves at its time. A cancellation that the world has heard
	// stands.
	var undone []world.Flight
	for i, f := range m.Flights {
		pf := p.Flights[g.keys[i]]
		if pf == nil || gone(f, pf, now) || (pf.Curfew == 0 && pf.Divert == "" && !(pf.ForCurfew() && !p.released[g.keys[i]])) {
			continue
		}
		note(f)
		p.tally(pf, -1)
		if pf.ForCurfew() {
			pf.Cancelled, pf.Code, pf.Reason = false, "", ""
		}
		pf.Curfew, pf.CurfewAt, pf.Divert = 0, "", ""
		p.tally(pf, +1)
		undone = append(undone, f)
	}
	// noteLines notes the legs of some lines before they are worked again.
	noteLines := func(lines []string) {
		for _, l := range lines {
			for _, leg := range all[l] {
				note(leg)
			}
		}
	}
	worked := map[string]bool{}
	for _, f := range undone {
		lk := lineKey(f.Carrier, f.Tail)
		if f.Tail == "" || len(all[lk]) == 0 {
			pf := p.Flights[Key(f)]
			pf.DepDelay, pf.ArrDelay = p.standing(f, pf)
			continue
		}
		if !worked[lk] {
			group := p.group(lk)
			for _, l := range group {
				worked[l] = true
			}
			noteLines(group)
			p.work(m, group, now, true)
		}
	}
	// A line that has a crew from an aircraft of one of those lines is
	// worked again with the crew as the day now has it (pairing.go). So is
	// a line that a change to the day left in that state.
	p.follow(m, now, noteLines)
	for i := range m.Flights {
		push(i)
	}
	heap.Init(h)
	// cur is the event that the pass works, and moved says the pass must
	// begin again: see the wait for the runway below.
	var cur surfEvent
	moved := false
	// A flight asks for a gate at its time at the gate without its wait
	// for one and without the bus from a remote stand (gateAt). asked says
	// the flight has asked in the day as it is flown: it keeps the wait
	// that it has.
	asked := func(f world.Flight, pf *Flight) bool { return now >= 0 && gateAt(f, pf) <= now }
	// arrive puts the arrival of a flight in the order, when the pass has
	// worked the departure of the flight. A flight whose aircraft holds no
	// gate where it lands has no event: it does not wait.
	arrive := func(i int32) {
		f, pf := m.Flights[i], p.Flights[g.keys[i]]
		if g.after[i] < 0 {
			return
		}
		if asked(f, pf) {
			// It has its gate, or is at its remote stand, when its wait is
			// over: the bus comes after that.
			heap.Push(h, surfEvent{at: gateAt(f, pf) + pf.GateWait, kind: evTake, i: i})
			return
		}
		heap.Push(h, surfEvent{at: gateAt(f, pf), kind: evGate, i: i})
	}
	// again works a flight's line again after the pass changed the flight,
	// and puts the events of the line that are still to come back in the
	// order. It says whether a flight is then out of the order of the
	// pass: a flight that the pass worked has another time or does not
	// fly, or a flight has a time before the event that the pass works.
	again := func(f world.Flight, pf *Flight) (out bool) {
		lk := lineKey(f.Carrier, f.Tail)
		if f.Tail == "" || len(all[lk]) == 0 {
			pf.DepDelay, pf.ArrDelay = p.standing(f, pf)
			if i := g.index[Key(f)]; !done[i] && !pf.Cancelled {
				heap.Push(h, surfEvent{at: ready(f, pf), kind: evPad, i: int32(i)})
			}
			return false
		}
		// The lines that are worked: the flight's own, and each line that
		// has a crew from an aircraft of a line that this changes.
		var lines []string
		step := func(group []string) {
			lines = append(lines, group...)
			noteLines(group)
		}
		group := p.group(lk)
		step(group)
		p.work(m, group, now, true)
		p.follow(m, now, step)
		for _, l := range lines {
			for _, leg := range all[l] {
				i := g.index[Key(leg)]
				pl := p.Flights[g.keys[i]]
				if pl == nil {
					continue
				}
				ev := surfEvent{at: ready(leg, pl), kind: evPad, i: int32(i)}
				switch {
				case done[i] || ice[i].from >= 0:
					// The flight that the pass works has the time of its
					// event: its wait for the runway is not in that time. So
					// has a flight that is at the pads.
					if pl.Cancelled || ev.at != doneAt[i] {
						out = true
						if !done[i] && !pl.Cancelled {
							// It asks for a pad again at the time that it now
							// has.
							heap.Push(h, ev)
						}
					}
				case !pl.Cancelled:
					if ev.before(cur) {
						out = true
					}
					heap.Push(h, ev)
				}
			}
		}
		return out
	}
	var q, pads runwayQueue
	q.init()
	pads.init()
	icy := p.icing()
	// meter is, for each airport, the time from which the runway is free
	// in the tower's plan for the departures that have asked for a pad:
	// see deice.go. planned gives a departure that asks for a pad at a
	// minute its planned take-off time, slot: the first time that the
	// runway is free after its de-icing and its taxi, behind the
	// departures that asked for a pad before it. want is the minute at
	// which it would ask for the runway.
	meter := map[string]float64{}
	planned := func(f world.Flight, at int) (want int, slot float64) {
		padWait := max(0, roundMin(pads.free[f.From]-float64(at)))
		want = at + padWait + DeIceTime(f.Seats) + g.out[f.From]
		slot = math.Max(float64(want), math.Max(q.free[f.From], meter[f.From]))
		meter[f.From] = slot + 60/(g.rate[f.From]*p.rateFactor(f.From, slot))
		return want, slot
	}
	var gates gateRun
	gates.init()
	// taxiing is the arrival that waits for a gate, by its aircraft, and
	// onTaxi the aircraft of each such arrival. held is the departures
	// that the pass has not worked because they wait for such an arrival,
	// by the arrival.
	taxiing := map[string]int32{}
	onTaxi := map[int32]string{}
	held := map[int32][]int32{}
	cr := p.crews(m)
	// waitsFor says a departure waits for an arrival that waits for a
	// gate: the arrival of its aircraft, or the flight that its crew comes
	// off. The time of such a departure is not known until the arrival has
	// its gate.
	waitsFor := func(i int32, f world.Flight, pf *Flight) (int32, bool) {
		if len(onTaxi) == 0 {
			return 0, false
		}
		if k, ok := taxiing[lineKey(f.Carrier, p.aircraft(f))]; ok {
			return k, true
		}
		if pf.Reserve {
			// A reserve flies it, and does not wait for the crew.
			return 0, false
		}
		ref, ok := cr.of[g.keys[i]]
		if !ok || ref.k == 0 {
			return 0, false
		}
		if k, ok := g.index[Key(ref.d.legs[ref.k-1])]; ok && arr[k] == arrWaits {
			return int32(k), true
		}
		return 0, false
	}
	// settle gives an arrival its wait for a gate, and its gate when it
	// takes one: size is the size of that gate, and 0 for none. remote says
	// that it goes to a remote stand, and bus is the minutes of the bus
	// from there. The departures that waited for the arrival are put back
	// in the order.
	settle := func(i int32, wait, size int, remote bool, bus int) {
		f, pf := m.Flights[i], p.Flights[g.keys[i]]
		if key, ok := onTaxi[i]; ok {
			delete(taxiing, key)
			delete(onTaxi, i)
		}
		arr[i] = arrIn
		if size > 0 {
			gates.take(gateKey(f.Carrier, f.To), size)
			holds[i] = int8(size)
			// A tug takes it off the gate when it has stood GateStand
			// minutes.
			heap.Push(h, surfEvent{at: cur.at + GateStand, kind: evFree, i: i})
			if d := g.after[i]; d >= 0 {
				if pd := p.Flights[g.keys[d]]; pd != nil && pd.TowAt > 0 {
					// A tug takes it off the gate sooner, for an arrival:
					// see Plan.Tow.
					heap.Push(h, surfEvent{at: max(pd.TowAt, cur.at), kind: evFree, i: i})
				}
			}
		}
		if wait != pf.GateWait || remote != pf.Remote || bus != pf.Bus || size != pf.GateSize {
			note(f)
			p.tally(pf, -1)
			later := wait + bus - pf.GateWait - pf.Bus
			pf.ArrDelay += later
			pf.GateWait, pf.Remote, pf.Bus, pf.GateSize = wait, remote, bus, size
			p.tally(pf, +1)
			// The wait stays when the pass begins again, as a wait for the
			// runway does. A flight that only has its gate has the time
			// that it had, and its line is not worked again.
			if later != 0 && again(f, pf) {
				moved = true
			}
		}
		for _, d := range held[i] {
			heap.Push(h, surfEvent{at: ready(m.Flights[d], p.Flights[g.keys[d]]), kind: evPad, i: d})
		}
		delete(held, i)
	}
	// leave has a flight leave its gate at a minute: the gate that its
	// aircraft held is free then, and the flight comes to the gates of the
	// airport where it lands.
	leave := func(i int32, off int) {
		if b := g.before[i]; b >= 0 && holds[b] != 0 {
			heap.Push(h, surfEvent{at: off, kind: evFree, i: b})
		}
		arrive(i)
	}
	stops := map[int32]int{}
	for h.Len() > 0 {
		e := heap.Pop(h).(surfEvent)
		f := m.Flights[e.i]
		pf := p.Flights[g.keys[e.i]]
		if pf == nil {
			continue
		}
		switch e.kind {
		case evFree:
			if holds[e.i] == 0 {
				// The aircraft left the gate before the tug came.
				continue
			}
			cur = e
			group := gateKey(f.Carrier, f.To)
			gates.leave(group, int(holds[e.i]))
			holds[e.i] = 0
			// The arrivals that wait take the gates that are free, in the
			// order that they asked: each takes a gate that it can take,
			// and one that can take none waits on.
			waits := gates.queue[group]
			rest := waits[:0]
			for _, k := range waits {
				if arr[k] != arrWaits {
					continue
				}
				size := gates.free(group, g.gates[group], int(g.size[k]))
				if size == 0 {
					rest = append(rest, k)
					continue
				}
				settle(k, e.at-arrAt[k], size, false, 0)
			}
			gates.queue[group] = rest
			continue
		case evRemote:
			if arr[e.i] == arrWaits {
				cur = e
				settle(e.i, MaxGateWait, 0, true, RemoteStandMin)
			}
			continue
		case evTake:
			// It has landed, and keeps the wait and the gate that it had.
			cur = e
			size := pf.GateSize
			switch {
			case pf.Divert != "" || pf.Remote:
				size = 0
			case size == 0:
				// A state that was saved before a gate had a size.
				size = int(g.size[e.i])
			}
			settle(e.i, pf.GateWait, size, pf.Remote, pf.Bus)
			continue
		case evGate:
			cur = e
			arrAt[e.i] = e.at
			group := gateKey(f.Carrier, f.To)
			size := gates.free(group, g.gates[group], int(g.size[e.i]))
			switch {
			case pf.Divert != "":
				// It lands at another airport, and takes no gate here.
				settle(e.i, 0, 0, false, 0)
			case size > 0:
				settle(e.i, 0, size, false, 0)
			case pf.GateChoice == GateRemote:
				// The seat has it go to a remote stand at once.
				settle(e.i, 0, 0, true, RemoteStandMin)
			default:
				arr[e.i] = arrWaits
				gates.queue[group] = append(gates.queue[group], e.i)
				key := lineKey(f.Carrier, p.aircraft(f))
				taxiing[key], onTaxi[e.i] = e.i, key
				heap.Push(h, surfEvent{at: e.at + MaxGateWait, kind: evRemote, i: e.i})
			}
			continue
		}
		// A departure.
		if done[e.i] || pf.Cancelled {
			continue
		}
		base := ready(f, pf)
		st := &ice[e.i]
		if st.from >= 0 && st.from != base {
			// The line was worked again and the flight has another time: it
			// asks for a pad again at that time.
			*st = iceRun{from: -1}
		}
		switch {
		case st.from < 0:
			if e.kind != evPad || e.at != base {
				// Worked already, or the line was worked again and the
				// flight has another event at its new time.
				continue
			}
		case e.at != st.at || (e.kind == evPad) != st.again:
			continue
		}
		left := gone(f, pf, now)
		if st.from < 0 && !left {
			if k, waits := waitsFor(e.i, f, pf); waits {
				held[k] = append(held[k], e.i)
				continue
			}
		}
		cur, doneAt[e.i] = e, base
		if e.kind == evPad {
			iv := 60 / g.padRate(f.From)
			if st.kept {
				// It keeps its de-icing, and the pad is taken for it at the
				// minute at which it was ready, or at which its carrier's hold
				// ended.
				pads.take(f.From, float64(e.at), iv)
				st.kept, st.again, st.at = false, false, base+pf.DeIce
				heap.Push(h, surfEvent{at: st.at, kind: evRunway, i: e.i})
				continue
			}
			switch {
			case st.from < 0 && now >= 0 && base <= now:
				// It was ready before the present, and keeps the de-icing
				// that it has. The pad is taken for it when it was de-iced.
				// The tower has its planned time, as when it asked.
				if pf.DeIce > 0 {
					planned(f, base)
					if pf.DeIced > 0 {
						// It took its pad when it was ready, or when its
						// carrier's hold ended.
						*st = iceRun{from: base, at: base + pf.DeIceHold, again: true, kept: true, n: pf.DeIced, held: pf.DeIceHold}
						heap.Push(h, surfEvent{at: st.at, kind: evPad, i: e.i})
						continue
					}
					// It was held, and left with no de-icing: it takes no pad.
					*st = iceRun{from: base, at: base + pf.DeIce, n: pf.DeIced, held: pf.DeIceHold}
					heap.Push(h, surfEvent{at: st.at, kind: evRunway, i: e.i})
					continue
				}
			case iced(icy[f.From], e.at):
				if st.metered {
					// Its carrier held it for this de-icing, and it has its
					// planned time.
					st.metered = false
				} else {
					want, slot := planned(f, e.at)
					if p.iceHold[f.Carrier] && g.free[f.From]+roundMin(slot-float64(want)) > Holdover {
						// It would take off after its holdover time, and its
						// carrier holds it at the gate: see deice.go. The minute
						// is after the present by its wait for a pad and 1
						// minute, or more.
						until := ceilMin(slot) - g.out[f.From] - (Holdover - g.free[f.From]) - DeIceTime(f.Seats)
						st.from, st.at, st.again, st.metered = base, until, true, true
						st.held += until - e.at
						heap.Push(h, surfEvent{at: until, kind: evPad, i: e.i})
						continue
					}
				}
				_, wait := pads.take(f.From, float64(e.at), iv)
				st.from, st.at, st.again, st.n = base, e.at+wait+DeIceTime(f.Seats), false, st.n+1
				heap.Push(h, surfEvent{at: st.at, kind: evRunway, i: e.i})
				continue
			}
		}
		// The flight asks for the runway: at the minute that it is ready,
		// or at the minute that it is off the pads.
		deice, times, held := 0, 0, 0
		if st.from >= 0 {
			deice, times, held = e.at-base, st.n, st.held
		}
		done[e.i] = true
		want := float64(e.at + g.out[f.From])
		// The runway is taken at the rate of the minute at which the flight
		// takes it, and not of the minute at which the flight asks for it.
		// A flight that asks in bad weather and takes the runway after the
		// weather has gone takes it at the airport's own rate. Until 1
		// January 2027 the rate was that of the minute of the asking, and
		// the queue that the weather left took off at the rate of the
		// weather for as long as it lasted.
		iv := 60 / (g.rate[f.From] * p.rateFactor(f.From, math.Max(want, q.free[f.From])))
		was := q.free[f.From]
		_, wait := q.take(f.From, want, iv)
		if left {
			// It has left its gate, and keeps the wait that it had. The
			// runway is taken for it. When its landing falls in the hours
			// of a night rule, it goes to the nearest airport that is open.
			if land := gateAt(f, pf) - g.in[f.To]; land > now && !g.leaveIn[e.i] {
				if shut, _ := g.closed(f.To, land, false, true); shut {
					if alt := g.open(f.To, land); alt != "" && alt != pf.Divert {
						note(f)
						p.tally(pf, -1)
						pf.Divert, pf.CurfewAt = alt, f.To
						p.tally(pf, +1)
						again(f, pf)
					}
				}
			}
			leave(e.i, f.DepMin+pf.DepDelay)
			continue
		}
		// stop has the desk act on a night rule that closes an airport to
		// the flight for some minutes: it gives the runway back, and the
		// flight asks again when it is ready.
		stop := func(ap string, minutes int, landing bool) {
			q.free[f.From] = was
			note(f)
			p.tally(pf, -1)
			stops[e.i]++
			// The pass has not worked the flight: it asks again after a
			// hold, or it does not fly.
			done[e.i] = false
			switch {
			case stops[e.i] > maxStops:
				pf.Cancelled, pf.Code = true, "A"
				pf.Reason = fmt.Sprintf("%s at %s: no time is open to the flight", reasonCurfew, ap)
			case pf.CurfewChoice == CurfewHold || (pf.CurfewChoice == "" && minutes <= MaxCurfewHold):
				pf.Curfew, pf.CurfewAt = pf.Curfew+minutes, ap
			default:
				what := "take off"
				if landing {
					what = "land"
				}
				pf.Cancelled, pf.Code = true, "A"
				pf.Reason = fmt.Sprintf("%s at %s: the flight cannot %s there for %d minutes", reasonCurfew, ap, what, minutes)
			}
			p.tally(pf, +1)
			again(f, pf)
		}
		if times > 0 && times < MaxDeIce && g.free[f.From]+wait > Holdover {
			// The aircraft would take off after its holdover time. It waits
			// those minutes, gives its place back and is de-iced again.
			q.free[f.From] = was
			done[e.i] = false
			st.at, st.again = e.at+Holdover, true
			heap.Push(h, surfEvent{at: st.at, kind: evPad, i: e.i})
			continue
		}
		limit := max(MaxQueue, g.base[e.i])
		hold := max(0, wait-limit)
		queue := min(wait, limit) - g.base[e.i]
		if !g.leaveOut[e.i] {
			if shut, minutes := g.closed(f.From, e.at+g.out[f.From]+wait, true, true); shut {
				stop(f.From, minutes, false)
				continue
			}
		}
		if hold != pf.Hold || queue != pf.Queue || deice != pf.DeIce {
			note(f)
			p.tally(pf, -1)
			pf.Hold, pf.Queue, pf.DeIce, pf.DeIced, pf.DeIceHold = hold, queue, deice, times, held
			p.tally(pf, +1)
			// The pass begins again when the new wait puts a flight out of
			// its order. A wait stays when the pass begins again, so the
			// next pass has each flight at the time that it then has. What
			// the desk does for a night rule does not stay: each pass works
			// it out again from a day with none of it, and a pass that
			// began again for it would come to the same event with the same
			// answer. For that, the pass goes on as it did before a crew
			// could keep its aircraft, and works a flight that has a time
			// before the event next.
			if again(f, pf) {
				moved = true
			}
		}
		if !g.leaveIn[e.i] {
			land := gateAt(f, pf) - g.in[f.To]
			shut, minutes := g.closed(f.To, land, false, true)
			switch {
			case !shut:
			case pf.CurfewChoice == CurfewDivert:
				if alt := g.open(f.To, land); alt != "" {
					note(f)
					p.tally(pf, -1)
					pf.Divert, pf.CurfewAt = alt, f.To
					p.tally(pf, +1)
					again(f, pf)
				}
			default:
				stop(f.To, minutes, true)
				continue
			}
		}
		leave(e.i, f.DepMin+pf.DepDelay)
	}
	switch {
	case moved && restart:
		return false
	case moved:
		p.surfaceDrops++
	}
	return true
}
