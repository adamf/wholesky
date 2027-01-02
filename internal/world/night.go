package world

import (
	"time"

	"github.com/adamf/wholesky/internal/airport"
)

// The night rules in the schedule.
//
// An airport with a published night rule is closed to take-offs and to
// landings in the hours of the rule (internal/airport/curfew.go). The
// compiler plans no flight in those hours. It also leaves room before a
// ban begins: a flight that is NightRoom minutes late still takes off, or
// lands, before the ban. The schedule by the local clock has the room of
// each airport (nightRooms).
//
// A schedule has each flight at a minute of the UTC day, and the world
// flies it on any date. An airport's clock is 1 hour from UTC in the
// winter and another in the summer, and a rule is in the hours of that
// clock. A minute of the schedule is therefore closed when it is in the
// hours, or the room, under any offset that the airport's clock has in a
// year. The rule of Santa Ana ends 1 hour later on a Sunday morning, and
// the schedule takes that hour on each day.
//
// The minute of a take-off is the minute at which the flight leaves its
// gate and the airport's taxi time out. The minute of a landing is the
// minute at which the flight is at its gate less the taxi time in. The
// day's plan has the same 2 minutes (internal/dayplan/surface.go).

// NightRoom is the minutes that the schedule leaves between a take-off or
// a landing and the start of a ban. It is the world's number, and no
// public figure for it was read. It is the longest leave that a rule of
// the table gives a flight that is late: 60 minutes at Frankfurt, at
// Hamburg and at Long Beach.
const NightRoom = 60

// nightRooms is the room of each airport whose rule was read for the
// hour before its ban. Each of these rules has the hours to which a
// flight is planned, and a leave for a flight that is late: a flight is
// planned to the minute at which the ban begins, and the room is 0.
//
// Frankfurt: no planned flight from 2300 to 0500, and take-offs and
// landings that are late to 2400. An average of 133 movements a night is
// permitted from 2200 to 0600. Hamburg: the ban is from 2300 to 0600, and
// take-offs and landings that are late go to 2400. Duesseldorf: planned
// landings to 2300 and late landings to 2330. Zurich: take-offs and
// landings from 0600 to 2300, and a delay is flown off to 2330 with no
// permit. Each is from de.wikipedia.org/wiki/Nachtflugverbot, read on 31
// December 2026.
//
// The flights that were flown agree for Frankfurt: from 29 June to 27
// September 2026 the mean day of Lufthansa has 34 take-offs there from
// 2200 to 2244 by the clock of the airport, and none from 2245
// (data/adsb-times.csv). With 60 minutes of room the schedule by the
// local clock had no departure of Lufthansa there after 2100 of the
// winter clock.
//
// The schedule by the UTC clock has NightRoom at each airport, as
// before: its bytes do not change. The rule of each other airport of
// the table was not read for the hour before its ban, and it keeps
// NightRoom.
var nightRooms = map[string]int{"FRA": 0, "HAM": 0, "DUS": 0, "ZRH": 0}

// RoomAt is the minutes that the schedule by the local clock leaves
// between a take-off or a landing at an airport and the start of its
// ban.
func RoomAt(iata string) int {
	if room, ok := nightRooms[iata]; ok {
		return room
	}
	return NightRoom
}

// nightYear is the year whose clock changes the schedule is planned for.
const nightYear = 2027

// The operating day of the compiler: it draws each departure from
// firstDeparture to lastDeparture, in minutes of the UTC day.
const (
	firstDeparture = 6 * 60
	lastDeparture  = 22 * 60
)

// Nights is the night rules of the airports of a schedule, as minutes of
// the UTC day. A nil *Nights has no rule.
type Nights struct {
	// off and on are the minutes of the UTC day that are closed to a
	// take-off and to a landing, by airport.
	off, on map[string]*[24 * 60]bool
	// out and in are each airport's taxi times.
	out, in map[string]int
}

// NewNights reads the rules of a schedule's airports. flights is the
// schedule: an airport's taxi times follow its count of departures.
func NewNights(airports []Airport, flights []Flight) *Nights {
	return newNights(airports, flights, func(string) int { return NightRoom })
}

// NewLocalNights is NewNights for the schedule by the local clock: each
// airport has its own room (RoomAt).
func NewLocalNights(airports []Airport, flights []Flight) *Nights {
	return newNights(airports, flights, RoomAt)
}

func newNights(airports []Airport, flights []Flight, room func(string) int) *Nights {
	n := &Nights{off: map[string]*[24 * 60]bool{}, on: map[string]*[24 * 60]bool{}, out: map[string]int{}, in: map[string]int{}}
	perDay := map[string]int{}
	for _, f := range flights {
		perDay[f.From]++
	}
	for _, a := range airports {
		rule, ok := airport.CurfewOf(a.IATA)
		if !ok || a.TZ == "" {
			continue
		}
		loc, err := time.LoadLocation(a.TZ)
		if err != nil {
			continue
		}
		n.out[a.IATA], n.in[a.IATA] = airport.Taxi(a.IATA, perDay[a.IATA])
		n.off[a.IATA] = closedMinutes(loc, rule.DepFrom, rule.DepTo+rule.Sunday, room(a.IATA))
		n.on[a.IATA] = closedMinutes(loc, rule.ArrFrom, rule.ArrTo+rule.Sunday, room(a.IATA))
	}
	return n
}

// SetTaxi gives an airport taxi times of its own, in place of the times
// of the table (internal/airport). It is for a test whose hand-worked
// minutes must not move when the table has other figures.
func (n *Nights) SetTaxi(iata string, out, in int) {
	n.out[iata], n.in[iata] = out, in
}

// closedMinutes is the minutes of the UTC day at which a ban from from to
// to, in minutes of the airport's clock, is in force or begins within
// room minutes, under any offset of that clock in nightYear. It is nil
// for a ban with from and to equal, which is no ban.
func closedMinutes(loc *time.Location, from, to, room int) *[24 * 60]bool {
	if from == to {
		return nil
	}
	start, end := wrapDay(from-room), wrapDay(to)
	var closed [24 * 60]bool
	for month := time.January; month <= time.December; month++ {
		_, sec := time.Date(nightYear, month, 15, 12, 0, 0, 0, time.UTC).In(loc).Zone()
		for utc := range closed {
			local := wrapDay(utc + sec/60)
			if start < end {
				closed[utc] = closed[utc] || (local >= start && local < end)
			} else {
				closed[utc] = closed[utc] || local >= start || local < end
			}
		}
	}
	return &closed
}

// wrapDay is a minute as a minute of the day.
func wrapDay(min int) int { return ((min % (24 * 60)) + 24*60) % (24 * 60) }

// Closed says a night rule, with its room, closes an airport to a flight
// that leaves its gate at dep and is at its gate at arr. Both are minutes
// from 0000 UTC, on any day.
func (n *Nights) Closed(from, to string, dep, arr int) bool {
	if n == nil {
		return false
	}
	if t := n.off[from]; t != nil && t[wrapDay(dep+n.out[from])] {
		return true
	}
	if t := n.on[to]; t != nil && t[wrapDay(arr-n.in[to])] {
		return true
	}
	return false
}

// Moves says which airport's rule closes a flight that leaves its gate at
// dep and is at its gate at arr, and the minute of the day at which the
// flight takes off there, or lands there: the airport where it leaves
// first, and "" for a flight that no rule closes. at is that minute for
// the same flight at other minutes of its gates, dep2 and arr2.
func (n *Nights) Moves(from, to string, dep, arr, dep2, arr2 int) (airport string, at int) {
	if n == nil {
		return "", 0
	}
	if t := n.off[from]; t != nil && t[wrapDay(dep+n.out[from])] {
		return from, wrapDay(dep2 + n.out[from])
	}
	if t := n.on[to]; t != nil && t[wrapDay(arr-n.in[to])] {
		return to, wrapDay(arr2 - n.in[to])
	}
	return "", 0
}

// Next is the first minute at or after dep at which a flight of block
// minutes can leave its gate, with no night rule in its way at either
// airport. It reports false when no minute of a day is open to the
// flight, and dep is then as given.
func (n *Nights) Next(from, to string, dep, block int) (int, bool) {
	for d := dep; d < dep+24*60; d++ {
		if !n.Closed(from, to, d, d+block) {
			return d, true
		}
	}
	return dep, false
}

// rotation is a route's flight out and its flight back, as places in the
// list of flights. back is -1 for a route that is flown one way. ground
// is the minutes from the arrival of the flight out to the departure of
// the flight back, and draw is the rotation's own number, for a second
// draw of its time. quiet says the draw of the days took the rotation off
// the quiet days (days.go).
type rotation struct {
	out, back int
	ground    int
	draw      uint32
	quiet     bool
	// days is the count of the days of the week on which a quiet
	// rotation flies, and 0 for the week less the quiet days. The
	// schedule by the local clock reads it (planWeek).
	days int
	// on is the days of the week on which the flight out of the rotation
	// flies, 1 bit for each day from Monday, and 0 for each day. The
	// schedule by the local clock gives it before the minutes
	// (planWeek): an aircraft of a base flies 1 rotation on Monday and
	// another on Tuesday at the same hour (week.go).
	on uint8
	// i is the place of the rotation among its route's rotations of the
	// day, of is their count, and h is the rotation's first draw. The
	// schedule by the local clock reads them (local.go).
	i, of int
	h     uint32
	// fixed says the rotation has its minutes from the tables of the
	// flights that were flown: outMin for the flight out and backMin for
	// the flight back, in minutes of the UTC day (flown.go).
	fixed           bool
	outMin, backMin int
	// shift is the count of the carrier's operating days from the day of
	// the flight out to the day of the flight back: 0 for a rotation that
	// comes back in the day.
	shift int
}

// planNights moves each rotation that a night rule is in the way of. A
// rotation stays at the time that the compiler drew when no leg of it is
// in the hours or the room of a rule. The compiler draws another time for
// the others, in 3 steps, and takes the first step that has a minute.
//
//  1. A minute of the operating day at which the flight out and the
//     flight back are both open.
//  2. A minute of the operating day at which the flight out is open. The
//     aircraft then waits at the other airport, and the flight back
//     leaves at the first minute that is open to it. When that minute is
//     after the day ends, the flight back leaves at that minute of the
//     day: it is the flight back of the day before.
//  3. A minute of the whole day at which the flight out is open.
//
// It returns the counts of the rotations that it moved and of the flights
// that no minute is open to. Such a flight stays where it was drawn.
func planNights(flights []Flight, rots []rotation, n *Nights) (moved, shut int) {
	open := func(r rotation, d int, withBack bool) bool {
		f := flights[r.out]
		if n.Closed(f.From, f.To, d, d+f.BlockMin) {
			return false
		}
		if !withBack || r.back < 0 {
			return true
		}
		b := flights[r.back]
		at := d + f.BlockMin + r.ground
		return !n.Closed(b.From, b.To, at, at+b.BlockMin)
	}
	for _, r := range rots {
		f := &flights[r.out]
		d := f.DepMin
		if open(r, d, true) {
			continue
		}
		moved++
		var minutes []int
		for _, step := range []struct {
			from, to int
			withBack bool
		}{{firstDeparture, lastDeparture, true}, {firstDeparture, lastDeparture, false}, {0, 24 * 60, false}} {
			for at := step.from; at < step.to; at++ {
				if open(r, at, step.withBack) {
					minutes = append(minutes, at)
				}
			}
			if len(minutes) > 0 {
				break
			}
		}
		if len(minutes) == 0 {
			shut++
			if r.back >= 0 {
				shut++
			}
			continue
		}
		d = minutes[int(r.draw%uint32(len(minutes)))]
		f.DepMin, f.ArrMin = d, d+f.BlockMin
		if r.back < 0 {
			continue
		}
		b := &flights[r.back]
		at, ok := n.Next(b.From, b.To, f.ArrMin+r.ground, b.BlockMin)
		if !ok {
			shut++
		}
		// The flight back is a flight of each day, at its minute of the day.
		at = wrapDay(at)
		b.DepMin, b.ArrMin = at, at+b.BlockMin
	}
	return moved, shut
}
