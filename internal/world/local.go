package world

import (
	"fmt"
	"math"
	"sort"
	"strings"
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

	// A flight of longKM kilometres or less leaves from dayEarly to
	// dayShuts by the clock of its origin, and it does not land from
	// lastIn to firstIn by the clock of its destination. The compiler
	// puts a flight before dayOpens only where the on-time record has
	// one: in the first wave of a base, and from another airport to the
	// first banks of a hub.
	dayEarly = 5 * 60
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
	// begins bankConnect minutes after its wave of arrivals ends. The
	// wave of the dawn begins at dawnBank.
	bankSize  = 25
	minBanks  = 4
	maxBanks  = 10
	firstBank = 7 * 60
	dawnBank  = 7 * 60
	// The flight out of a night rotation of a hub is in a wave of
	// departures that begins at or after nightFrom, and its flight back
	// in a wave of arrivals that begins before morningBefore. A hub with
	// 9 or 10 banks has 3 such waves in the evening and 2 in the morning.
	nightFrom     = 18*60 + 30
	morningBefore = 9 * 60
	nightBank     = 23 * 60
	bankConnect   = 45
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

	// dayStartBy is the minute of the hub's day before which a carrier's
	// operating day begins.
	dayStartBy = 6 * 60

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
	// moved is the flights that a night rule moved to each step of 5
	// minutes of each airport with a rule (open, in flown.go).
	moved map[string]int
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
		return out >= dayEarly && out <= dayShuts && (in <= lastIn || in >= firstIn)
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

// firstWaveShare is the share in 100 of the aircraft of a base that leave
// it for their first flight of the day in each half hour from dayEarly
// to 10:00. It is the first departure of each of the 1,388 aircraft of
// Southwest, Frontier, Spirit, Allegiant and JetBlue in the on-time
// record of 26 November 2025, by its scheduled local time: 0.8 in 100
// left before 05:00 and 8.5 from 10:00, and they are not in the wave.
var firstWaveShare = [10]float64{12.5, 11.1, 22.1, 13.5, 13.5, 7.3, 6.1, 2.7, 1.1, 0.9}

// hubWaveShare is the same for the aircraft of a network carrier that
// stand the night at a hub: the first departure of each of the 407
// aircraft of American, Delta and United that began the day of the
// record at Dallas/Fort Worth, Charlotte, Atlanta, Chicago O'Hare,
// Denver or Houston. 29.2 in 100 left from 10:00, and the table has
// them in equal parts to 13:00, which is the world's own.
var hubWaveShare = [16]float64{2.0, 0.2, 4.4, 0.5, 24.1, 10.1, 13.5, 5.9, 2.7, 7.4, 4.9, 4.9, 4.9, 4.9, 4.8, 4.8}

// firstWaveMinute is the minutes after dayEarly at which aircraft j of a
// base leaves it for its first rotation.
func firstWaveMinute(j int) int { return waveMinute(firstWaveShare[:], j) }

// waveMinute is the minutes after dayEarly of aircraft j in a table of
// shares by half hour. Aircraft j has the part (j + 0.5) x 0.618 of the
// table, less its whole part, so that an airport with few aircraft has
// them across the wave in the shares of the record.
func waveMinute(shares []float64, j int) int {
	total := 0.0
	for _, s := range shares {
		total += s
	}
	_, u := math.Modf((float64(j) + 0.5) * 0.6180339887)
	u *= total
	for k, s := range shares {
		if u < s {
			return k*30 + down5(int(u/s*30))
		}
		u -= s
	}
	return 0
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
	h := &hub{off: off, width: width, dep: []int{dawnBank}}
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
// arrivals that the turn at the other airport lets it reach. The wave of
// the flight out is one from which the rotation comes back in a day,
// when there is one (inDay). It reports false when no wave is open to
// the flight out.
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
	if r.back < 0 {
		p.set(r.out, h.dep[waves[share(r, len(waves))]]+s1-h.off)
		return true
	}
	// returns is the minute of the flight back when the flight out
	// leaves at d.
	back := &p.flights[r.back]
	returns := func(d int) int {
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
			return t
		}
		return p.after(back, earliest)
	}
	// Of the waves, those from which the rotation comes back in a day:
	// first in the windows that the schedule prefers, and then in the
	// hours of the airports' days (inDay).
	for level := 0; level < 2; level++ {
		var day []int
		for k := range h.dep {
			if d := h.dep[k] + s1 - h.off; p.fits(out, d, level) && p.inDay(r, d, returns(d)) {
				day = append(day, k)
			}
		}
		if len(day) > 0 {
			waves = day
			break
		}
	}
	d := h.dep[waves[share(r, len(waves))]] + s1 - h.off
	p.set(r.out, d)
	p.set(r.back, returns(d))
	return true
}

// inDay says a rotation whose flight out leaves at dep and whose flight
// back leaves at ret comes back in a day: the aircraft has landed and
// had its turn 1,440 minutes after dep at the latest. 1 aircraft then
// flies the rotation each day.
//
// Until 31 December 2026 the flight out of a rotation with a minute of
// its own draw (bank, loose) had any minute that its windows prefer, and
// the flight back waited up to windowWait for a window. No aircraft was
// in the draw. Most such rotations are long. A Boeing 777-300ER of
// Emirates stood 7.0 hours at the other airport of the mean long
// rotation from Dubai, where its turn is 2 hours, and Emirates had 192
// aircraft in lines for flights that 170 fly now.
//
// A planner turns a long-haul aircraft back when its turn ends. Of the
// minutes at which the flight out can leave, the draw is now among
// those from which the rotation comes back in a day: first the minutes
// of the windows that the schedule prefers, then the minutes of the
// hours of the airports' days. A rotation with no such minute has its
// minute as before.
func (p *localPlan) inDay(r *rotation, dep, ret int) bool {
	return ret+p.flights[r.back].BlockMin+r.ground <= dep+24*60
}

// The aircraft of a hub. The on-time record of 26 November 2025 has 407
// aircraft of American, Delta and United that begin the day at 6 large
// hubs and 1,916 that begin it at another airport: most aircraft of a
// network carrier stand the night away from the hub and fly to its
// first banks in the morning. hubLines plans the rotations of a hub in
// that way, by type and operator.
//
// A night rotation has its flight out in 1 of the waves of departures
// that begin at or after nightFrom and that its hours let it take. The
// aircraft stands the night at the other airport, and the flight back
// lands in 1 of the waves of arrivals that begin before morningBefore
// and that its hours let it reach. Which of the waves is the rotation's own draw. The last
// rotation of the day of a route with 2 or more is a night rotation.
//
// Each other rotation takes the aircraft that is free first at the hub,
// in the order of the rotations' parts of the day. The flight out
// leaves in the first wave of departures after the aircraft is free,
// and the flight back lands in the first wave of arrivals that the turn
// at the other airport lets it reach. A rotation that no aircraft at
// the hub can fly and be back in the day has 1 more aircraft, which
// stood the night at the hub. That aircraft is free from its minute of
// hubWaveShare, and leaves in the first wave of departures from then.
//
// A long rotation and a flight with no flight back have a wave of their
// own (bank). hubLines returns the rotations that it gave no minute.
func (p *localPlan) hubLines(h *hub, ns []int, rots []rotation) (rest []int) {
	slots := uint32(h.width/5 + 1)
	groups := map[string][]int{}
	for _, n := range ns {
		r := &rots[n]
		out := p.flights[r.out]
		if r.back < 0 || out.KM > longKM {
			if !p.bank(r, h) {
				rest = append(rest, n)
			}
			continue
		}
		key := out.Equipment + "/" + out.Operator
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
	// first is the place of the aircraft that is free first.
	first := func(free []int) int {
		best := -1
		for j := range free {
			if best == -1 || free[j] < free[best] {
				best = j
			}
		}
		return best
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
		// free is the minute from which each aircraft at the hub can
		// leave it: first the aircraft that the night rotations bring.
		var free, days []int
		for _, n := range g {
			if r := &rots[n]; r.of >= 2 && r.i == r.of-1 {
				if at, ok := p.night(r, h, slots); ok {
					free = append(free, at)
					continue
				}
			}
			days = append(days, n)
		}
		stood := 0
		for _, n := range days {
			r := &rots[n]
			if best := first(free); best >= 0 {
				if at, ok := p.turnAtHub(r, h, slots, free[best]); ok {
					free[best] = at
					continue
				}
			}
			// 1 more aircraft that stood the night at the hub.
			from := dayEarly - h.off + waveMinute(hubWaveShare[:], stood)/30*30
			if at, ok := p.turnAtHub(r, h, slots, from); ok {
				free = append(free, at)
				stood++
			} else if !p.bank(r, h) {
				rest = append(rest, n)
			}
		}
	}
	return rest
}

// night gives a rotation its minutes as a night rotation, when its hours
// let it be one. It returns the minute from which the aircraft that it
// brings to the hub in the morning can leave again.
func (p *localPlan) night(r *rotation, h *hub, slots uint32) (int, bool) {
	out, back := &p.flights[r.out], &p.flights[r.back]
	s1, s2 := 5*int(r.h>>4%slots), 5*int(r.h>>9%slots)
	var evening []int
	for k := len(h.dep) - 1; k >= 1 && (h.dep[k] >= nightFrom || k == len(h.dep)-1); k-- {
		if d := h.dep[k] + s1 - h.off; p.fits(out, d, 0) {
			evening = append(evening, d)
		}
	}
	if len(evening) == 0 {
		return 0, false
	}
	d := evening[int(r.h>>14%uint32(len(evening)))]
	// The flight back is in 1 of the waves of arrivals that begin before
	// morningBefore and that its hours let it reach, or in the first wave
	// after them that they let it reach.
	var morning []int
	for k, a := range h.arr[:len(h.arr)-1] {
		if k > 0 && a >= morningBefore && len(morning) > 0 {
			break
		}
		if t := down5(a + s2 - h.off - back.BlockMin); p.fits(back, t, 0) {
			morning = append(morning, t)
		}
	}
	if len(morning) == 0 {
		return 0, false
	}
	t := morning[int(r.h>>17%uint32(len(morning)))]
	// The aircraft has its turn at the other airport in the night. A
	// flight out that lands there from 05:00 has no night there.
	if t+24*60-(d+out.BlockMin) < r.ground {
		return 0, false
	}
	p.set(r.out, d)
	p.set(r.back, t)
	return t + back.BlockMin + r.ground, true
}

// turnAtHub gives a rotation its minutes on an aircraft that is free at
// the hub from a minute: out in the first wave of departures from then,
// and back in the first wave of arrivals that the turn at the other
// airport lets it reach in the day. It returns the minute from which the
// aircraft can leave the hub again.
func (p *localPlan) turnAtHub(r *rotation, h *hub, slots uint32, from int) (int, bool) {
	out, back := &p.flights[r.out], &p.flights[r.back]
	s1, s2 := 5*int(r.h>>4%slots), 5*int(r.h>>9%slots)
	for k := range h.dep {
		d := h.dep[k] + s1 - h.off
		if d < from || !p.fits(out, d, 0) {
			continue
		}
		for _, a := range h.arr {
			t := down5(a + s2 - h.off - back.BlockMin)
			if t >= d+out.BlockMin+r.ground && p.fits(back, t, 0) {
				p.set(r.out, d)
				p.set(r.back, t)
				return t + back.BlockMin + r.ground, true
			}
		}
		return 0, false
	}
	return 0, false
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
// The minute of a rotation is one from which it comes back in a day,
// when there is one (inDay).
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
	if r.back >= 0 {
		// Of the minutes of the origin's day, those from which the
		// rotation comes back in a day: first in the windows that the
		// schedule prefers, and then in the hours of the airports' days
		// (inDay).
		back := &p.flights[r.back]
		for level := 0; level < 2; level++ {
			var day []int
			for t := open; t < open+18*60; t += 5 {
				if p.fits(out, t, level) && p.inDay(r, t, p.after(back, t+out.BlockMin+r.ground)) {
					day = append(day, t)
				}
			}
			if len(day) > 0 {
				minutes = day
				break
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
	if at < dayEarly || at > dayShuts {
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
		open := dayEarly - p.off[base]
		total := 0
		for _, n := range g {
			total += 2 * (p.flights[rots[n].out].BlockMin + rots[n].ground)
		}
		// free is the minute from which each aircraft of the base can
		// leave it: its minute of the first wave.
		wave := func(j int) int { return open + firstWaveMinute(j) }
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

// dayStart is the minute of the UTC day, from 00:00 to dayStartBy by the
// clock of the carrier's hub, at which the fewest of the carrier's
// aircraft are in the air or in the turn after a landing.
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
	// The day begins in the hours from midnight to dayStartBy by the
	// clock of the hub: the date of an operating day is the date at the
	// hub at the minute that the day begins.
	best := -1
	for m := 0; m < 24*60; m++ {
		if wrapDay(m+p.off[c.Hub]) >= dayStartBy {
			continue
		}
		if best == -1 || busy[m] < busy[best] || (busy[m] == busy[best] && far(m) < far(best)) {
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
		var rest, tabled []int
		byHub := map[string][]int{}
		for _, n := range byCarrier[c.Designator] {
			r := &rots[n]
			if r.fixed {
				// The rotation has its minutes from the tables of the
				// flights that were flown (flown.go).
				tabled = append(tabled, n)
				continue
			}
			from, to := flights[r.out].From, flights[r.out].To
			switch {
			case hubs[from] != nil:
				byHub[from] = append(byHub[from], n)
				continue
			case hubs[to] != nil && r.back >= 0:
				r.out, r.back = r.back, r.out
				byHub[to] = append(byHub[to], n)
				continue
			case hubs[to] != nil:
				if p.inbound(r, hubs[to]) {
					continue
				}
			}
			rest = append(rest, n)
		}
		at := make([]string, 0, len(byHub))
		for apt := range byHub {
			at = append(at, apt)
		}
		sort.Strings(at)
		for _, apt := range at {
			rest = append(rest, p.hubLines(hubs[apt], byHub[apt], rots)...)
		}
		sort.Ints(rest)
		p.lines(rest, rots)
		p.flownLines(tabled, rots, equipment.ModelOf(c.Designator))
		c.DayStart = p.dayStart(*c, idx)
		// The operating day of each flight back, counted from the day of
		// its flight out: the flight back is the first one after the
		// flight out lands and the aircraft has its turn.
		day := func(m int) int {
			if m -= c.DayStart; m < 0 {
				return -((-m + 24*60 - 1) / (24 * 60))
			}
			return m / (24 * 60)
		}
		for _, n := range byCarrier[c.Designator] {
			if r := &rots[n]; r.back >= 0 {
				back := flights[r.back].DepMin
				for back < flights[r.out].ArrMin+r.ground {
					back += 24 * 60
				}
				r.shift = day(back) - day(flights[r.out].DepMin)
			}
		}
		for _, i := range idx {
			d := c.DayStart + wrapDay(flights[i].DepMin-c.DayStart)
			p.set(i, d)
		}
	}
}

// planLocalDays gives the days to the rotations that do not fly each
// day: the quiet rotations. The flight back of a rotation that comes
// back in the operating day has the days of its flight out. The flight
// back of a rotation that stands 1 night or more away is in a later
// operating day, and flies on the days that are that count of days
// after. planDays, of the schedule by the UTC clock, leaves such a
// rotation on each day.
//
// weekdays is the weekdays table, and nil for a data directory without
// it. Without the table a quiet rotation does not fly on the quiet days,
// Tuesday and Saturday, as before 31 December 2026. The on-time record
// of the United States has other days for a carrier. On the 22 dates
// from 1 November 2025, before the week of Thanksgiving, all carriers
// flew 0.935 of their mean day on a Tuesday, 0.945 on a Wednesday and
// 0.900 on a Saturday. Frontier flew 0.447, 0.451 and 0.885, and United
// 0.963, 0.991 and 0.921. The schedule had 0.52 of Frontier's mean day
// on a Tuesday and on a Saturday and 1.19 on a Wednesday, and 0.82 of
// United's on a Tuesday and on a Saturday.
//
// With the table a quiet rotation flies on its count of days (days), or
// on 5 when it has none. A carrier's rotations take their days in the
// order of their draws. A day of the week needs the carrier's rotations
// of the mean day times the share of that day in the table. A rotation
// takes the days that need the most, and each day that it takes needs 1
// less. The rotations that fly each day are on each day, and take
// nothing from the order of the days. Of 2 days with the same
// need, the earlier day is first. A carrier that the table does not have
// has the shares of all carriers.
func planLocalDays(flights []Flight, rots []rotation, weekdays map[string][7]float64) {
	planWeek(flights, rots, weekdays)
	writeDays(flights, rots)
}

// planWeek gives each quiet rotation the days of the week of its flight
// out (rotation.on), by the rule of planLocalDays. The compiler calls it
// before it gives the rotations their minutes: the minutes of a rotation
// are those at which an aircraft is free on its days (week.go).
func planWeek(flights []Flight, rots []rotation, weekdays map[string][7]float64) {
	if weekdays == nil {
		for n := range rots {
			if r := &rots[n]; r.quiet && r.back >= 0 {
				r.on = weekBits(Without(QuietDays))
			}
		}
		return
	}
	// each is the count of a carrier's rotations that fly each day, and
	// thin its quiet rotations. level is the quiet rotations of the
	// tables of each base of a carrier with bases (levelWeek).
	each, thin, level := map[string]int{}, map[string][]int{}, map[string][]int{}
	for n, r := range rots {
		out := flights[r.out]
		switch {
		case !r.quiet || r.back < 0:
			each[out.Carrier]++
		case r.fixed && based(out.Carrier):
			key := out.Carrier + "/" + out.From + "/" + out.Equipment + "/" + out.Operator
			level[key] = append(level[key], n)
		default:
			thin[out.Carrier] = append(thin[out.Carrier], n)
		}
	}
	for _, key := range sortedKeys(level) {
		levelWeek(rots, level[key])
	}
	for _, code := range sortedKeys(thin) {
		ns := thin[code]
		sort.SliceStable(ns, func(a, b int) bool {
			if ha, hb := rots[ns[a]].h, rots[ns[b]].h; ha != hb {
				return ha < hb
			}
			return ns[a] < ns[b]
		})
		share, ok := weekdays[code]
		if !ok {
			share = weekdays[allCarriers]
		}
		week := 0
		for _, n := range ns {
			if rots[n].days == 0 {
				rots[n].days = len(EachDay) - len(QuietDays)
			}
			week += rots[n].days
		}
		var need [7]float64
		for d := range need {
			need[d] = (float64(each[code]) + float64(week)/7) * share[d]
		}
		for _, n := range ns {
			order := []int{0, 1, 2, 3, 4, 5, 6}
			sort.SliceStable(order, func(a, b int) bool { return need[order[a]] > need[order[b]] })
			rots[n].on = 0
			for _, d := range order[:min(rots[n].days, 7)] {
				rots[n].on |= 1 << d
				need[d]--
			}
		}
	}
}

// writeDays writes the days of each quiet rotation on its 2 flights. The
// flight back of a rotation that stands 1 night or more away flies on
// the days that are that count of days after (rotation.shift).
func writeDays(flights []Flight, rots []rotation) {
	for _, r := range rots {
		if !r.quiet || r.back < 0 || r.on == 0 {
			continue
		}
		days := weekDays(r.on)
		back := days
		for k := 0; k < r.shift; k++ {
			back = dayAfter(back)
		}
		flights[r.out].Days, flights[r.back].Days = days, back
	}
}

// sortedKeys is the keys of some lists by carrier, in order.
func sortedKeys(by map[string][]int) []string {
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// dayAfter is the days of the week that are 1 day after some days, in
// order.
func dayAfter(days string) string {
	out := ""
	for _, d := range EachDay {
		before := d - 1
		if before < '1' {
			before = '7'
		}
		if strings.ContainsRune(days, before) {
			out += string(d)
		}
	}
	return out
}

// holdRotations is each flight back that leaves after its flight out
// lands, in the same operating day, with its flight out: the flight back has
// the aircraft of the flight out (assignLocal). nightOut is the flights
// out of the other rotations: the aircraft stands the night at the
// other airport and comes back in the morning.
func holdRotations(flights []Flight, rots []rotation) (held map[int]int, nightOut map[int]bool) {
	held, nightOut = map[int]int{}, map[int]bool{}
	for _, r := range rots {
		switch {
		case r.back < 0:
		case r.shift == 0:
			held[r.back] = r.out
		default:
			nightOut[r.out] = true
		}
	}
	return held, nightOut
}

// nightBacks is the flight back of each rotation that stands the night
// at the other airport, with the base of the rotation: the airport at
// which its aircraft is on the other days.
func nightBacks(flights []Flight, rots []rotation) map[int]string {
	back := map[int]string{}
	for _, r := range rots {
		if r.back >= 0 && r.shift != 0 {
			back[r.back] = flights[r.out].From
		}
	}
	return back
}

// assignLocal chains each carrier's flights into the lines of its
// aircraft, in the carrier's operating day. It is assignTails with 3
// more rules.
//
// An aircraft has a line for each day of the week (week.go). It takes a
// leg when it is at the airport of the leg and through its turn on each
// day on which the leg flies. A leg that flies on Monday and a leg that
// flies on Tuesday can then have the same aircraft at the same minute.
// On a day on which the aircraft has no leg yet it is at the airport at
// which it begins that day: the airport of its first leg. The aircraft
// of the flight back of a rotation that stands the night away begins
// there the days of that flight, and the other days at the base of the
// rotation.
//
// An aircraft whose last leg of a day lands at a minute is not free on
// the next day before that minute less 1,440 and its turn. An aircraft
// therefore takes a leg only when that leg, as the last of its day,
// leaves it the turn before its first leg of the day after. assignTails
// gave each aircraft its day free at minute 0.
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
	nightBack := nightBacks(flights, rots)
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
		// A tail has a state for each day of the week: where the aircraft
		// is, from which minute it is free, and its first leg of the day.
		// On a day with no leg yet the aircraft is where it begins that
		// day (start).
		type tail struct {
			eq, op          string
			start, at       [7]string
			freeMin, lastKM [7]int
			first, firstKM  [7]int
			held            [7]bool
			legs            [7]int
		}
		var tails []*tail
		turn := func(f *Flight, km int) int {
			return ScheduledTurn(f.Equipment, f.Seats, model, max(f.KM, km))
		}
		// again says the aircraft has its turn between the leg, as the
		// last of each of its days, and its first leg of the day after.
		again := func(tl *tail, f *Flight, on uint8) bool {
			for d := 0; d < 7; d++ {
				next := (d + 1) % 7
				if on&(1<<d) == 0 || tl.legs[next] == 0 {
					continue
				}
				if f.ArrMin-24*60+turn(f, tl.firstKM[next]) > tl.first[next] {
					return false
				}
			}
			return true
		}
		// sleeps says the aircraft begins, at the airport at which the leg
		// ends, the day after each day of the leg: the leg, as the last
		// of its day, leaves the aircraft where its next day begins.
		sleeps := func(tl *tail, f *Flight, on uint8) bool {
			for d := 0; d < 7; d++ {
				if on&(1<<d) != 0 && tl.start[(d+1)%7] != f.To {
					return false
				}
			}
			return true
		}
		// ready says the aircraft is at the airport of the leg and through
		// its turn on each day of the leg, and gives the last minute at
		// which 1 of those days left it free.
		ready := func(tl *tail, f *Flight, on uint8) (int, bool) {
			last := math.MinInt
			for d := 0; d < 7; d++ {
				switch {
				case on&(1<<d) == 0:
				case tl.legs[d] == 0:
					if tl.start[d] != f.From {
						return 0, false
					}
				case tl.held[d] || tl.at[d] != f.From || tl.freeMin[d]+turn(f, tl.lastKM[d]) > f.DepMin:
					return 0, false
				default:
					last = max(last, tl.freeMin[d])
				}
			}
			return last, true
		}
		for _, i := range idx {
			f := &flights[i]
			on := weekBits(f.Days)
			best := -1
			if out, ok := held[i]; ok {
				if j, flown := flew[out]; flown {
					if again(tails[j], f, on) {
						best = j
					} else {
						for d := 0; d < 7; d++ {
							if on&(1<<d) != 0 {
								tails[j].held[d] = false
							}
						}
					}
				}
			}
			if best == -1 {
				home, last := false, 0
				for j, tl := range tails {
					if tl.eq != f.Equipment || tl.op != f.Operator {
						continue
					}
					at, ok := ready(tl, f, on)
					if !ok || !again(tl, f, on) {
						continue
					}
					isHome := nightOut[i] && sleeps(tl, f, on)
					switch {
					case best == -1, isHome && !home:
						best, home, last = j, isHome, at
					case isHome == home && at > last:
						best, last = j, at
					}
				}
			}
			if best == -1 {
				// 1 more aircraft. It begins each day at the airport of
				// this leg. The flight back of a rotation that stands the
				// night away begins the days of the flight there, and the
				// other days at the base of the rotation: the aircraft is
				// at the other airport only after the nights on which it
				// flew out.
				tl := &tail{eq: f.Equipment, op: f.Operator}
				base, night := nightBack[i]
				for d := range tl.start {
					if tl.start[d] = f.From; night && on&(1<<d) == 0 {
						tl.start[d] = base
					}
				}
				tails = append(tails, tl)
				best = len(tails) - 1
			}
			f.Tail = fmt.Sprintf("W%s%03d", code, best+1)
			_, wait := waits[i]
			tl := tails[best]
			for d := 0; d < 7; d++ {
				if on&(1<<d) == 0 {
					continue
				}
				if tl.legs[d] == 0 {
					tl.first[d], tl.firstKM[d] = f.DepMin, f.KM
				}
				tl.at[d], tl.freeMin[d], tl.lastKM[d], tl.held[d] = f.To, f.ArrMin, f.KM, wait
				tl.legs[d]++
			}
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
