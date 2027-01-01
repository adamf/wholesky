package world

import (
	"sort"

	"github.com/adamf/wholesky/internal/equipment"
)

// The week of an aircraft.
//
// A planner makes the lines of the aircraft for each day of the week.
// A rotation that flies on Monday, Wednesday and Friday has its place
// in the line of an aircraft on those 3 days, and on the other days the
// aircraft flies another rotation at that hour. The aircraft of a base
// are those that its day with the most work needs.
//
// The on-time record of the United States has the tail number of each
// flight. From 1 to 22 November 2025 Frontier flew 632 pairs of airports
// with a direction in the week of 2 November, and 181 to 536 of them on
// a day. 148 of its aircraft flew on a Monday, 96 on a Tuesday and 150
// on a Sunday, and the record has 163 of them in the 22 days. Allegiant
// flew 736 pairs in that week and 68 to 416 on a day, with 28 aircraft
// on a Tuesday and 103 on a Sunday.
//
// Until 1 January 2027 a line of the schedule by the local clock was the
// same on each day: a rotation that flies on 3 days of 7 held its place
// in a line on each day. Ryanair had 1,114 aircraft in lines for the
// flights that 633 aircraft flew, and 60 in 100 of its flights are in
// rotations that do not fly each day.
//
// The rules, in the order in which the compiler uses them:
//
//  1. The days of the week of a rotation are before its minutes
//     (planWeek). The rotations of a base of a carrier with bases have
//     their days so that each day has the same work (levelWeek). The
//     other rotations have the days of the record of their carrier.
//  2. A rotation of a base of the tables has its minutes where an
//     aircraft of the base is free on each of its days (flownLines).
//  3. An aircraft has a line for each day of the week, and takes a leg
//     when it is free on each day of the leg (assignLocal).
//  4. Each of the 7 lines of an aircraft is held to laws L1 to L3
//     (LineLaws).
//
// The base of a rotation is the airport that the compiler made it from:
// the first of its pair. A rule that put the base at the end at which
// the aircraft waits less, by the 2 minutes of the tables, gave Ryanair
// 118 bases and 709 aircraft where this has 94 and 694, and the carrier
// has about 95 bases: the rule is not in the compiler.

// eachDay is the bits of a flight that flies each day: Monday is bit 0.
const eachDay uint8 = 1<<7 - 1

// weekBits is the days of a flight as bits. A flight with no days
// written flies each day.
func weekBits(days string) uint8 {
	if days == "" {
		return eachDay
	}
	var on uint8
	for _, d := range days {
		if d >= '1' && d <= '7' {
			on |= 1 << (d - '1')
		}
	}
	return on
}

// weekDays is the digits of the days of some bits, as 135.
func weekDays(on uint8) string {
	days := ""
	for d := 0; d < 7; d++ {
		if on&(1<<d) != 0 {
			days += string(EachDay[d])
		}
	}
	return days
}

// week is the days of the week of the flight out of a rotation, as bits.
func (r *rotation) week() uint8 {
	if r.on == 0 {
		return eachDay
	}
	return r.on
}

// based says a carrier flies from bases and has no banks: a low-cost or
// an ultra-low-cost carrier. Its aircraft go out from a base and come
// back after the turn, and the hour of a flight is the hour at which an
// aircraft of the base is free.
func based(carrier string) bool { return equipment.ModelOf(carrier) != equipment.Network }

// levelWeek gives the quiet rotations of 1 base their days of the week
// so that each day has the same work: a planner has each aircraft of a
// base fly on each day. ns is the rotations, which are of 1 type and 1
// operator.
//
// The rotations take their days in the order of their draws. A rotation
// takes the days that have the fewest rotations of the base so far. Of
// 2 days with the same count, the first is the one that is nearer after
// the day of the base's draw: the draw of its first rotation, so that
// the bases of a carrier do not each begin on Monday. 2 rotations of 3
// and 4 days are then on each day of the week 1 time, and 7 rotations
// of 4 days are 4 on each day.
func levelWeek(rots []rotation, ns []int) {
	sort.SliceStable(ns, func(a, b int) bool {
		if ha, hb := rots[ns[a]].h, rots[ns[b]].h; ha != hb {
			return ha < hb
		}
		return ns[a] < ns[b]
	})
	start := int(rots[ns[0]].h % 7)
	var count [7]int
	for _, n := range ns {
		r := &rots[n]
		if r.days == 0 {
			r.days = len(EachDay) - len(QuietDays)
		}
		order := make([]int, 7)
		for k := range order {
			order[k] = (start + k) % 7
		}
		sort.SliceStable(order, func(a, b int) bool { return count[order[a]] < count[order[b]] })
		r.on = 0
		for _, d := range order[:min(r.days, 7)] {
			r.on |= 1 << d
			count[d]++
		}
	}
}
