package world

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/adamf/wholesky/internal/equipment"
)

// The schedule by the local clock.
//
// The first compiler drew each departure in 06:00 to 22:00 UTC for the
// whole world. A flight from Tokyo then left in the afternoon and the
// night of Tokyo, and no airport had a morning. The schedule by the
// local clock (CompileOptions.Clock "local") gives each flight a minute
// by the clocks of its 2 airports, gives the hubs of the network
// carriers their banks, and gives each carrier an operating day that
// begins at its own quiet minute (Carrier.DayStart).
//
// The simulator does not fly this schedule yet: it closes each day at
// 00:00 UTC. The default clock is "utc", and a world that is compiled
// with it is the world of the first compiler, byte for byte.
//
// The season. A minute of the manifest is a UTC minute, and the world
// flies it on each date of the year. The compiler reads the clock of
// each airport on 15 January 2027 (SeasonOffset). In the northern
// summer a flight from an airport with summer time leaves 1 hour later
// by its local clock. The night rules of the airports hold in each
// season, as NewNights has them.
//
// The windows. Each number is the world's own unless docs/noc.md gives
// a page for it ("The schedule by the local clock").
const (
	// ClockUTC is the clock of the first compiler, and ClockLocal the
	// schedule by the local clock.
	ClockUTC   = "utc"
	ClockLocal = "local"

	// A flight of longKM kilometres or less leaves from dayOpens to
	// dayShuts by the clock of its origin, and it does not land from
	// lastIn to firstIn by the clock of its destination.
	dayOpens = 6 * 60
	dayShuts = 22*60 + 30
	lastIn   = 30
	firstIn  = 5 * 60
	// A flight of more than longKM kilometres is a long flight. It
	// leaves from dayOpens to midnight and does not land from longLastIn
	// to firstIn. The schedule prefers 2 patterns: a departure from
	// eveningFrom with a landing before noon, and a departure before
	// morningTo with a landing after noon.
	longKM      = 3500
	longLastIn  = 60
	eveningFrom = 17 * 60
	morningTo   = 13 * 60
	noon        = 12 * 60

	// A hub has 1 bank for each bankSize departures of its carrier in a
	// day, minBanks at the least and maxBanks at the most. The first
	// wave of arrivals begins at firstBank by the hub's clock and the
	// wave of the night at nightBank. The wave of departures of a bank
	// begins bankConnect minutes after its wave of arrivals ends.
	bankSize    = 25
	minBanks    = 4
	maxBanks    = 10
	firstBank   = 7*60 + 30
	nightBank   = 23 * 60
	bankConnect = 45
	// A wave is as wide as half of its flights in minutes, from waveMin
	// to waveMax.
	waveMin = 15
	waveMax = 40

	// An airport is a hub of a network carrier when the carrier has
	// hubLeast departures a day there and it is the carrier's Hub, or
	// when the carrier has hubSecond departures a day there and they are
	// hubShare in 100 of the carrier's departures.
	hubLeast  = 12
	hubSecond = 20
	hubShare  = 5

	// windowWait is the minutes that an aircraft waits for a window that
	// the schedule prefers, when an hour of the airports' days is open to
	// it before.
	windowWait = 8 * 60

	// firstWave is the minutes from dayOpens in which the aircraft of a
	// base leave it for their first rotation of the day.
	firstWave = 2 * 60

	// lineDay is the minutes of flying and turns that the compiler plans
	// for 1 aircraft of a base in a day, when it counts the aircraft of
	// the base's first wave.
	lineDay = 16 * 60
)

// SeasonOffset is the minutes that an airport's clock is ahead of UTC in
// the season of the schedule: on 15 January 2027. An airport with no
// time zone in the data has the hour of its longitude.
func SeasonOffset(a Airport) int {
	if a.TZ != "" && a.TZ != "\\N" {
		if loc, err := time.LoadLocation(a.TZ); err == nil {
			_, sec := time.Date(nightYear, time.January, 15, 12, 0, 0, 0, time.UTC).In(loc).Zone()
			return sec / 60
		}
	}
	return int(math.Round(a.Lon/15)) * 60
}

// localPlan gives the flights of a schedule their minutes by the local
// clock. A minute is a UTC minute on a line of time: it can be negative
// or more than a day, and the compiler puts it in the carrier's
// operating day at the end.
type localPlan struct {
	flights []Flight
	off     map[string]int
	nights  *Nights
}

// fits says a flight can leave its gate at the UTC minute dep. Level 0
// is the windows that the schedule prefers, level 1 the hours of the 2
// airports' days, and level 2 the night rules only. A night rule closes
// a minute at each level.
func (p *localPlan) fits(f *Flight, dep, level int) bool {
	if p.nights.Closed(f.From, f.To, dep, dep+f.BlockMin) {
		return false
	}
	if level >= 2 {
		return true
	}
	out := wrapDay(dep + p.off[f.From])
	in := wrapDay(dep + f.BlockMin + p.off[f.To])
	if f.KM <= longKM {
		return out >= dayOpens && out <= dayShuts && (in <= lastIn || in >= firstIn)
	}
	if out < dayOpens || (in >= longLastIn && in < firstIn) {
		return false
	}
	if level == 1 {
		return true
	}
	evening := out >= eveningFrom && in >= firstIn && in <= noon
	morning := out < morningTo && (in >= noon || in < longLastIn)
	return evening || morning
}

// set gives a flight its minute.
func (p *localPlan) set(i, dep int) {
	p.flights[i].DepMin, p.flights[i].ArrMin = dep, dep+p.flights[i].BlockMin
}

// soonest is the minute that a flight takes of some minutes, which are
// in the order of time. It is the first minute of level 0, when that is
// not more than windowWait after the first minute of level 1: an
// aircraft waits that long for a window that the schedule prefers, and
// no longer. It is the first minute of level 1 when not, and the first
// of level 2 when no minute is of level 1. It reports false when no
// minute is open to the flight.
func (p *localPlan) soonest(f *Flight, minutes []int) (int, bool) {
	hours, rules := -1, -1
	for _, t := range minutes {
		if hours >= 0 && t-minutes[hours] > windowWait {
			break
		}
		if !p.fits(f, t, 2) {
			continue
		}
		if rules < 0 {
			rules = len(minutes)
			for i, m := range minutes {
				if m == t {
					rules = i
					break
				}
			}
		}
		if !p.fits(f, t, 1) {
			continue
		}
		if p.fits(f, t, 0) {
			return t, true
		}
		if hours < 0 {
			for i, m := range minutes {
				if m == t {
					hours = i
					break
				}
			}
		}
	}
	switch {
	case hours >= 0:
		return minutes[hours], true
	case rules >= 0:
		return minutes[rules], true
	}
	return 0, false
}

// after is the minute at or after from, in steps of 5 and inside 2
// days, that the flight takes (soonest). A flight that no minute is
// open to leaves at from.
func (p *localPlan) after(f *Flight, from int) int {
	from = up5(from)
	minutes := make([]int, 0, 2*24*12)
	for t := from; t < from+2*24*60; t += 5 {
		minutes = append(minutes, t)
	}
	if t, ok := p.soonest(f, minutes); ok {
		return t
	}
	return from
}

func up5(m int) int   { return m + ((5-m%5)%5+5)%5 }
func down5(m int) int { return m - ((m%5)+5)%5 }

// share is the place in a list of n that the rotation takes: the i-th of
// a route's rotations of the day takes the i-th part of the list, at a
// place in it that is the rotation's own.
func share(r *rotation, n int) int {
	of := max(r.of, 1)
	at := int((float64(r.i) + float64(r.h%997)/997) / float64(of) * float64(n))
	return min(max(at, 0), n-1)
}

// hub is the banks of a carrier at an airport, in minutes of the hub's
// clock. arr[k] is the minute at which wave k of arrivals begins, and
// dep[k] the minute at which wave k of departures begins. dep[0] is the
// wave of the dawn, which has no arrivals before it: the aircraft that
// stood the night at the hub leave in it. dep[k+1] follows arr[k]. The
// last wave of arrivals is the wave of the night, and no wave of
// departures follows it.
type hub struct {
	off      int
	arr, dep []int
	width    int
}

// Banks is the count of the banks of a hub with some departures of its
// carrier in a day, and the minutes that a wave is wide.
func Banks(departures int) (banks, width int) {
	banks = min(max((departures+bankSize/2)/bankSize, minBanks), maxBanks)
	width = min(max(up5(departures/(banks+1)/2), waveMin), waveMax)
	return banks, width
}

func newHub(departures, off int) *hub {
	banks, width := Banks(departures)
	h := &hub{off: off, width: width, dep: []int{dayOpens}}
	// The last wave of departures ends when the day shuts.
	last := dayShuts - 2*width - bankConnect
	for k := 0; k < banks; k++ {
		a := down5(firstBank + k*(last-firstBank)/(banks-1))
		h.arr = append(h.arr, a)
		h.dep = append(h.dep, a+width+bankConnect)
	}
	h.arr = append(h.arr, nightBank)
	return h
}

// HubsOf is the hubs of a carrier in a schedule, each with its count of
// the carrier's departures in a day, by the rule of the constants. A
// low-cost or ultra-low-cost carrier has none.
func HubsOf(flights []Flight, c Carrier) map[string]int {
	out := map[string]int{}
	if equipment.ModelOf(c.Designator) != equipment.Network {
		return out
	}
	deps, total := map[string]int{}, 0
	for _, f := range flights {
		if f.Carrier == c.Designator {
			deps[f.From]++
			total++
		}
	}
	for apt, n := range deps {
		if (apt == c.Hub && n >= hubLeast) || (n >= hubSecond && n*100 >= hubShare*total) {
			out[apt] = n
		}
	}
	return out
}

// bank gives a rotation from a hub its minutes: the flight out leaves in
// a wave of departures, and the flight back lands in the first wave of
// arrivals that the turn at the other airport lets it reach. It reports
// false when no wave is open to the flight out.
func (p *localPlan) bank(r *rotation, h *hub) bool {
	out := &p.flights[r.out]
	slots := uint32(h.width/5 + 1)
	s1, s2 := 5*int(r.h>>4%slots), 5*int(r.h>>9%slots)
	var waves []int
	for level := 0; level < 3 && len(waves) == 0; level++ {
		for k := range h.dep {
			if p.fits(out, h.dep[k]+s1-h.off, level) {
				waves = append(waves, k)
			}
		}
	}
	if len(waves) == 0 {
		return false
	}
	d := h.dep[waves[share(r, len(waves))]] + s1 - h.off
	p.set(r.out, d)
	if r.back < 0 {
		return true
	}
	back := &p.flights[r.back]
	earliest := d + out.BlockMin + r.ground
	var minutes []int
	for day := 0; day < 3; day++ {
		for _, a := range h.arr {
			if t := down5(a + s2 + day*24*60 - h.off - back.BlockMin); t >= earliest {
				minutes = append(minutes, t)
			}
		}
	}
	if t, ok := p.soonest(back, minutes); ok {
		p.set(r.back, t)
	} else {
		p.set(r.back, p.after(back, earliest))
	}
	return true
}

// inbound gives a flight with no flight back its minute when only its
// destination is a hub: it lands in a wave of arrivals.
func (p *localPlan) inbound(r *rotation, h *hub) bool {
	f := &p.flights[r.out]
	s := 5 * int(r.h>>9%uint32(h.width/5+1))
	var minutes []int
	for level := 0; level < 3 && len(minutes) == 0; level++ {
		for _, a := range h.arr {
			if t := down5(a + s - h.off - f.BlockMin); p.fits(f, t, level) {
				minutes = append(minutes, t)
			}
		}
	}
	if len(minutes) == 0 {
		return false
	}
	p.set(r.out, minutes[share(r, len(minutes))])
	return true
}

// loose gives a rotation that is in no bank and in no line a minute of
// its origin's day: a long rotation, or a flight with no flight back.
func (p *localPlan) loose(r *rotation) {
	out := &p.flights[r.out]
	open := dayOpens - p.off[out.From]
	var minutes []int
	for level := 0; level < 3 && len(minutes) == 0; level++ {
		for t := open; t < open+18*60; t += 5 {
			if p.fits(out, t, level) {
				minutes = append(minutes, t)
			}
		}
	}
	d := open
	if len(minutes) > 0 {
		d = minutes[share(r, len(minutes))]
	}
	p.set(r.out, d)
	if r.back >= 0 {
		p.set(r.back, p.after(&p.flights[r.back], d+out.BlockMin+r.ground))
	}
}

// place is the first minutes at or after from at which a rotation of a
// line can leave its base and come back in the base's day.
func (p *localPlan) place(r *rotation, from int) (dep, back int, ok bool) {
	out, in := &p.flights[r.out], &p.flights[r.back]
	at := wrapDay(from + p.off[out.From])
	if at < dayOpens || at > dayShuts {
		// from is in the night of the base.
		return 0, 0, false
	}
	for t := up5(from); t <= from+dayShuts-at; t += 5 {
		if !p.fits(out, t, 0) {
			continue
		}
		first := up5(t + out.BlockMin + r.ground)
		for b := first; b <= first+4*60; b += 5 {
			if p.fits(in, b, 0) {
				return t, b, true
			}
		}
	}
	return 0, 0, false
}

// lines gives the rotations that are in no bank their minutes. The
// aircraft of a base leave it in a first wave from dayOpens and fly
// rotation after rotation, each after its turn, until the night. A
// route's rotations of the day are apart: the rotations take the
// aircraft in the order of their parts of the day.
func (p *localPlan) lines(ns []int, rots []rotation) {
	groups := map[string][]int{}
	for _, n := range ns {
		r := &rots[n]
		out := p.flights[r.out]
		if r.back < 0 || out.KM > longKM {
			p.loose(r)
			continue
		}
		// The aircraft of an operator fly only its flights.
		key := out.From + "/" + out.Equipment + "/" + out.Operator
		groups[key] = append(groups[key], n)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	part := func(r rotation) float64 {
		return (float64(r.i) + float64(r.h%997)/997) / float64(max(r.of, 1))
	}
	for _, key := range keys {
		g := groups[key]
		sort.SliceStable(g, func(a, b int) bool {
			pa, pb := part(rots[g[a]]), part(rots[g[b]])
			if pa != pb {
				return pa < pb
			}
			return rots[g[a]].out < rots[g[b]].out
		})
		base := p.flights[rots[g[0]].out].From
		open := dayOpens - p.off[base]
		total := 0
		for _, n := range g {
			total += 2 * (p.flights[rots[n].out].BlockMin + rots[n].ground)
		}
		// free is the minute from which each aircraft of the base can
		// leave it. The first wave is firstWave minutes wide, and the
		// aircraft take its minutes in steps of 35, so that a base with
		// few aircraft has them across the wave.
		wave := func(j int) int { return open + 5*(j*7%(firstWave/5+1)) }
		free := make([]int, (total+lineDay-1)/lineDay)
		for j := range free {
			free[j] = wave(j)
		}
		for _, n := range g {
			r := &rots[n]
			best := 0
			for j := range free {
				if free[j] < free[best] {
					best = j
				}
			}
			d, b, ok := p.place(r, free[best])
			if !ok {
				// No aircraft of the base has the time: 1 more leaves
				// in the first wave.
				free = append(free, wave(len(free)))
				best = len(free) - 1
				d, b, ok = p.place(r, free[best])
			}
			if !ok {
				free = free[:len(free)-1]
				p.loose(r)
				continue
			}
			p.set(r.out, d)
			p.set(r.back, b)
			free[best] = b + p.flights[r.back].BlockMin + r.ground
		}
	}
}

// dayStart is the minute of the UTC day at which the fewest of a
// carrier's aircraft are in the air or in the turn after a landing.
// Where 2 minutes are equal it is the one nearest to 04:00 by the clock
// of the hub, and then the earlier one.
func (p *localPlan) dayStart(c Carrier, idx []int) int {
	model := equipment.ModelOf(c.Designator)
	var busy [24 * 60]int
	for _, i := range idx {
		f := p.flights[i]
		for t := f.DepMin; t < f.ArrMin+ScheduledTurn(f.Equipment, f.Seats, model, f.KM); t++ {
			busy[wrapDay(t)]++
		}
	}
	want := wrapDay(4*60 - p.off[c.Hub])
	far := func(m int) int {
		d := wrapDay(m - want)
		return min(d, 24*60-d)
	}
	best := 0
	for m := 1; m < 24*60; m++ {
		if busy[m] < busy[best] || (busy[m] == busy[best] && far(m) < far(best)) {
			best = m
		}
	}
	return best
}

// planLocal gives each flight its minutes by the local clock, and each
// carrier the minute at which its operating day begins. At its end a
// flight's DepMin is from the carrier's DayStart to 1,440 minutes after
// it. A rotation whose flight out is to a hub and not from one is
// turned: its flight out is then the flight from the hub.
func planLocal(carriers []Carrier, flights []Flight, rots []rotation, off map[string]int, nights *Nights) {
	p := &localPlan{flights: flights, off: off, nights: nights}
	byCarrier := map[string][]int{}
	for n, r := range rots {
		code := flights[r.out].Carrier
		byCarrier[code] = append(byCarrier[code], n)
	}
	for ci := range carriers {
		c := &carriers[ci]
		var own []Flight
		var idx []int
		for _, n := range byCarrier[c.Designator] {
			idx = append(idx, rots[n].out)
			if rots[n].back >= 0 {
				idx = append(idx, rots[n].back)
			}
		}
		for _, i := range idx {
			own = append(own, flights[i])
		}
		hubs := map[string]*hub{}
		for apt, n := range HubsOf(own, *c) {
			hubs[apt] = newHub(n, off[apt])
		}
		var rest []int
		for _, n := range byCarrier[c.Designator] {
			r := &rots[n]
			from, to := flights[r.out].From, flights[r.out].To
			switch {
			case hubs[from] != nil:
				if p.bank(r, hubs[from]) {
					continue
				}
			case hubs[to] != nil && r.back >= 0:
				r.out, r.back = r.back, r.out
				if p.bank(r, hubs[to]) {
					continue
				}
			case hubs[to] != nil:
				if p.inbound(r, hubs[to]) {
					continue
				}
			}
			rest = append(rest, n)
		}
		p.lines(rest, rots)
		c.DayStart = p.dayStart(*c, idx)
		for _, i := range idx {
			d := c.DayStart + wrapDay(flights[i].DepMin-c.DayStart)
			p.set(i, d)
		}
	}
}

// holdRotations is each flight back that leaves after its flight out
// lands in the operating day, with its flight out: the flight back has
// the aircraft of the flight out (assignLocal). nightOut is the flights
// out of the other rotations: the aircraft stands the night at the
// other airport and comes back in the morning.
func holdRotations(flights []Flight, rots []rotation) (held map[int]int, nightOut map[int]bool) {
	held, nightOut = map[int]int{}, map[int]bool{}
	for _, r := range rots {
		switch {
		case r.back < 0:
		case flights[r.back].DepMin >= flights[r.out].ArrMin:
			held[r.back] = r.out
		default:
			nightOut[r.out] = true
		}
	}
	return held, nightOut
}

// assignLocal chains each carrier's flights into the lines of its
// aircraft, in the carrier's operating day. It is assignTails with 3
// more rules.
//
// Each day is the same day. An aircraft whose last leg lands at a
// minute is not free on the next day before that minute less 1,440 and
// its turn. An aircraft therefore takes a leg only when that leg, as
// the last of its day, leaves it the turn before its own first leg of
// the day. assignTails gave each aircraft its day free at minute 0.
//
// The flight back of each rotation has the aircraft of its flight out,
// when the rule above lets it: the aircraft waits at the other airport.
//
// An aircraft flies the flights of 1 operator: the aircraft of a regional
// carrier do not fly the selling carrier's own flights.
//
// The flight out of a rotation that stands the night at the other
// airport takes an aircraft whose first leg of the day was from that
// airport, when one is free: the aircraft then ends its day where it
// began it.
func assignLocal(flights []Flight, rots []rotation) {
	held, nightOut := holdRotations(flights, rots)
	waits := make(map[int]int, len(held))
	for back, out := range held {
		waits[out] = back
	}
	flew := map[int]int{}
	byCarrier := map[string][]int{}
	for i, f := range flights {
		byCarrier[f.Carrier] = append(byCarrier[f.Carrier], i)
	}
	codes := make([]string, 0, len(byCarrier))
	for code := range byCarrier {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		idx := byCarrier[code]
		model := equipment.ModelOf(code)
		sort.SliceStable(idx, func(a, b int) bool {
			fa, fb := flights[idx[a]], flights[idx[b]]
			if fa.DepMin != fb.DepMin {
				return fa.DepMin < fb.DepMin
			}
			return fa.Number < fb.Number
		})
		type tail struct {
			at, eq, home, op string
			freeMin, lastKM  int
			first, firstKM   int
			held             bool
			legs             int
		}
		var tails []tail
		// again says the aircraft has its turn between the leg, as the
		// last of its day, and its first leg of the next day.
		again := func(tl tail, f *Flight) bool {
			return f.ArrMin-24*60+ScheduledTurn(f.Equipment, f.Seats, model, max(f.KM, tl.firstKM)) <= tl.first
		}
		for _, i := range idx {
			f := &flights[i]
			best := -1
			if out, ok := held[i]; ok {
				if j, flown := flew[out]; flown {
					if again(tails[j], f) {
						best = j
					} else {
						tails[j].held = false
					}
				}
			}
			if best == -1 {
				home := false
				for j, tl := range tails {
					if tl.held || tl.at != f.From || tl.eq != f.Equipment || tl.op != f.Operator {
						continue
					}
					if tl.freeMin+ScheduledTurn(f.Equipment, f.Seats, model, max(tl.lastKM, f.KM)) > f.DepMin || !again(tl, f) {
						continue
					}
					isHome := nightOut[i] && tl.home == f.To
					switch {
					case best == -1, isHome && !home:
						best, home = j, isHome
					case isHome == home && tl.freeMin > tails[best].freeMin:
						best = j
					}
				}
			}
			if best == -1 {
				tails = append(tails, tail{home: f.From, op: f.Operator, first: f.DepMin, firstKM: f.KM})
				best = len(tails) - 1
			}
			f.Tail = fmt.Sprintf("W%s%03d", code, best+1)
			_, wait := waits[i]
			tl := &tails[best]
			tl.at, tl.eq, tl.freeMin, tl.lastKM, tl.held = f.To, f.Equipment, f.ArrMin, f.KM, wait
			tl.legs++
			if wait {
				flew[i] = best
			}
		}
	}
}

// Connections counts the connections that a carrier's schedule makes at
// an airport: the pairs of a flight of the carrier that lands there and
// a flight of the carrier that leaves from least to most minutes later,
// to another airport than the one that the first flight came from. Each
// day is the same day, so a flight that lands late in the day connects
// to a flight early in it. It counts each flight as on a day of the
// full schedule. arrivals is the carrier's flights that land there.
func Connections(flights []Flight, carrier, at string, least, most int) (pairs, arrivals int) {
	var out [24 * 60][]string
	for _, f := range flights {
		if f.Carrier == carrier && f.From == at {
			out[wrapDay(f.DepMin)] = append(out[wrapDay(f.DepMin)], f.To)
		}
	}
	for _, f := range flights {
		if f.Carrier != carrier || f.To != at {
			continue
		}
		arrivals++
		for wait := least; wait <= most && wait < 24*60; wait++ {
			for _, to := range out[wrapDay(f.ArrMin+wait)] {
				if to != f.From {
					pairs++
				}
			}
		}
	}
	return pairs, arrivals
}
