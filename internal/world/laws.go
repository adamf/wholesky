package world

import (
	"sort"
	"strconv"

	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/refdata"
)

// The laws of an aircraft's day.
//
// The owner of the repository saw aircraft go from 1 city to another
// with no flight between them, on the recorded day of 26 November 2025.
// LineLaws checks each aircraft of a manifest against the 3 laws of
// internal/laws that an aircraft cannot break. It reads the manifest
// only, so a checker of a world that runs can call it on the schedule
// that the world booted.
//
//	L1. An aircraft is in 1 place. Its legs of the day, in the order of
//	    their departures, are a chain: each leaves the airport at which
//	    the leg before it ended.
//	L2. An aircraft does 1 thing at a time. A leg leaves the minimum
//	    turn of its type, or more, after the leg before it landed.
//	L3. A leg takes time. Its block time is not less than its distance
//	    at JetKMH kilometres an hour, or at PropKMH for a turboprop.
//
// A leg that the record has as cancelled did not fly, and is in no
// chain. A leg that the record has as diverted ends at the airport of
// Actual.EndedAt when it has one. The legs of a day are those of the
// manifest in the order in which the aircraft flies them: the day of a
// carrier of a schedule by the local clock begins at its DayStart, and
// each minute of its legs is from there on.
//
// A recorded leg has 2 times: the time of its schedule and the time at
// which it left (Actual). The record has the tail that flew a leg, and a
// carrier that changes the aircraft of a flight flies it late: by the
// schedule the leg is then before the leg that its aircraft flew first.
// The replay flies the recorded times. So the legs of a recorded day
// are in the order of the recorded times, and 2 recorded legs break L2
// when the second left before the first landed by those times. The turn
// that the record has between them is a fact, and it is not held to the
// minimum turn of the model. A leg with no record (a compiled schedule,
// a ferry that the compiler adds) is held to its minutes and to the
// minimum turn. The laws are of 1 day. The night from the
// last leg of a day to the first leg of the next is not in them: a line
// of a compiled schedule can end the day where it does not begin it
// (docs/known-defects.md).
const (
	LawPlace = laws.Place
	LawTime  = laws.OneThing
	LawSpeed = laws.TakesTime

	// JetKMH and PropKMH are speeds from gate to gate that no leg has: a
	// jet cruises at about 900 kilometres an hour and a turboprop at 500
	// to 670. They are the world's own.
	JetKMH  = 1000
	PropKMH = 700
)

// flown says a leg flew: the record does not have it as cancelled.
func flown(f Flight) bool { return f.Actual == nil || !f.Actual.Cancelled }

// endOf is the airport at which a leg ended.
func endOf(f Flight) string {
	if f.Actual != nil && f.Actual.EndedAt != "" {
		return f.Actual.EndedAt
	}
	return f.To
}

// outAt is the minute at which a leg leaves: the recorded minute of a
// recorded leg, and the minute of the schedule of each other.
func outAt(f Flight) int {
	if f.Actual != nil {
		return f.DepMin + f.Actual.DepDelay
	}
	return f.DepMin
}

// inAt is the minute at which a leg lands, in the same way. The record
// has no time of arrival for a diverted leg: it lands its block time
// after it left, at the earliest.
func inAt(f Flight) int {
	switch {
	case f.Actual == nil:
		return f.ArrMin
	case f.Actual.Diverted:
		return outAt(f) + f.BlockMin
	}
	return f.ArrMin + f.Actual.ArrDelay
}

// tooSoon says a leg leaves before its aircraft can, after the leg
// before it. 2 recorded legs are held to the recorded times only.
func tooSoon(before, f Flight) bool {
	if before.Actual != nil && f.Actual != nil {
		return outAt(f) < inAt(before)
	}
	return outAt(f) < inAt(before)+leastTurn(before, f)
}

// legID names a leg for the laws: its flight and its origin, as
// UA0123/DEN.
func legID(f Flight) string { return f.Carrier + f.Number + "/" + f.From }

// byOut puts the legs of 1 aircraft in the order in which it flies them,
// which is the order of laws.Check: the minute at which a leg leaves, and
// then its name.
func byOut(legs []Flight) {
	sort.SliceStable(legs, func(a, b int) bool {
		if oa, ob := outAt(legs[a]), outAt(legs[b]); oa != ob {
			return oa < ob
		}
		return legID(legs[a]) < legID(legs[b])
	})
}

// leastBlock is the least minutes that a leg of some kilometres takes.
func leastBlock(code string, km int) int {
	kmh := JetKMH
	if a, ok := refdata.AircraftType(code); ok && a.Body == "T" {
		kmh = PropKMH
	}
	return km * 60 / kmh
}

// leastTurn is the least minutes between 2 legs of an aircraft.
func leastTurn(before, next Flight) int {
	return equipment.MinimumTurn(next.Equipment, next.Seats, equipment.ModelOf(next.Carrier), max(before.KM, next.KM))
}

// LineLaws is each violation of the 3 laws in a manifest, as
// laws.Lines finds them: the laws are those of internal/laws, and this
// function gives it the legs of the manifest. The subject of a violation
// of L1 or L2 is the aircraft, and of L3 the leg (legID). A leg with no
// aircraft is held to L3 only.
//
// A leg has the minutes at which it left and landed (outAt, inAt), and
// ends where endOf says. The turn before a leg is 0 when it and the leg
// before it on its aircraft are recorded, and the minimum turn when not.
//
// The laws are of 1 day. An aircraft of a schedule that has a leg that
// does not fly each day has a line for each day of the week (week.go),
// and each of the 7 lines is held to the laws: the legs of a day are
// those that fly on it. A violation that 2 days have is in the answer 1
// time.
func LineLaws(m *Manifest) []laws.Violation {
	if m.Lines == LinesByWeek {
		return weekLaws(m)
	}
	leg := func(f Flight, turn int) laws.Leg {
		return laws.Leg{
			ID: legID(f), Ferry: f.Ferry, Aircraft: f.Tail,
			From: f.From, To: endOf(f), SchedDep: outAt(f), SchedArr: inAt(f),
			Turn: turn, MinBlock: leastBlock(f.Equipment, f.KM),
		}
	}
	// chain is the legs of 1 aircraft on 1 day, each with its turn.
	chain := func(of []Flight) []laws.Leg {
		out := make([]laws.Leg, len(of))
		for i, f := range of {
			turn := 0
			if i > 0 && (of[i-1].Actual == nil || f.Actual == nil) {
				turn = leastTurn(of[i-1], f)
			}
			out[i] = leg(f, turn)
		}
		return out
	}
	var each []laws.Leg
	var byDay [7][]laws.Leg
	byTail, weekly := map[string][]Flight{}, map[string]bool{}
	for _, f := range m.Flights {
		switch {
		case !flown(f):
		case f.Tail == "":
			each = append(each, leg(f, 0))
		default:
			byTail[f.Tail] = append(byTail[f.Tail], f)
			if weekBits(f.Days) != eachDay {
				weekly[f.Tail] = true
			}
		}
	}
	tails := make([]string, 0, len(byTail))
	for tail := range byTail {
		tails = append(tails, tail)
	}
	sort.Strings(tails)
	for _, tail := range tails {
		of := byTail[tail]
		byOut(of)
		if !weekly[tail] {
			each = append(each, chain(of)...)
			continue
		}
		for d := range byDay {
			var on []Flight
			for _, f := range of {
				if weekBits(f.Days)&(1<<d) != 0 {
					on = append(on, f)
				}
			}
			byDay[d] = append(byDay[d], chain(on)...)
		}
	}
	found := laws.Lines(each)
	if len(weekly) == 0 {
		return found
	}
	seen := map[string]bool{}
	for d := range byDay {
		for _, v := range laws.Lines(byDay[d]) {
			if key := v.String(); !seen[key] {
				seen[key] = true
				found = append(found, v)
			}
		}
	}
	sort.SliceStable(found, func(a, b int) bool {
		if found[a].Law != found[b].Law {
			return found[a].Law < found[b].Law
		}
		return found[a].Subject < found[b].Subject
	})
	return found
}

// LawCount is the count of the violations of each law, and of the
// subjects that break one.
func LawCount(found []laws.Violation) (by map[laws.Law]int, subjects int) {
	by = map[laws.Law]int{}
	seen := map[string]bool{}
	for _, v := range found {
		by[v.Law]++
		seen[v.Subject] = true
	}
	return by, len(seen)
}

// weekLaws holds a manifest whose lines are by the day of the week to
// laws L1 to L3, over each day and each night of the week.
//
// An aircraft of such a manifest flies a chain of lines (follow.go). The
// legs of a chain are the legs of 1 aircraft, each at its minute from
// the first leg of the chain, and the first leg is there a second time
// at the end: the chain closes. laws.Lines holds those legs. So a line
// that begins at another airport than the line before it ended breaks
// L1, and a line that leaves before the aircraft is in and through its
// least turn breaks L2. An empty leg of a night (Position) is a leg of
// the chain. The subject of such a violation is the first line of the
// chain.
//
// A line that no aircraft flies next, or that 2 aircraft fly next,
// breaks L1: the subject is the line.
func weekLaws(m *Manifest) []laws.Violation {
	lines, at := weekLines(m.Flights)
	m.linkLines(lines, at)
	var found []laws.Violation
	var legs []laws.Leg
	for _, f := range m.Flights {
		if f.Tail == "" && flown(f) {
			legs = append(legs, laws.Leg{ID: legID(f), From: f.From, To: endOf(f), SchedDep: outAt(f), SchedArr: inAt(f), MinBlock: leastBlock(f.Equipment, f.KM)})
		}
	}
	before := make([]int, len(lines))
	for i := range lines {
		if n := lines[i].next; n >= 0 {
			before[n]++
		}
	}
	for i := range lines {
		key := LineKey(lines[i].tail, lines[i].day)
		switch {
		case lines[i].next < 0:
			found = append(found, laws.Violation{Law: laws.Place, Subject: key, Text: "the aircraft of the line " + key + " has no line after it: the manifest names a line that it does not have"})
		case before[i] == 0:
			found = append(found, laws.Violation{Law: laws.Place, Subject: key, Text: "no aircraft has the line " + key + " as its next line"})
		case before[i] > 1:
			found = append(found, laws.Violation{Law: laws.Place, Subject: key, Text: strconv.Itoa(before[i]) + " aircraft have the line " + key + " as their next line"})
		}
	}
	seen := make([]bool, len(lines))
	for i := range lines {
		if seen[i] || lines[i].next < 0 {
			continue
		}
		name := LineKey(lines[i].tail, lines[i].day)
		t := 0
		var last *Flight
		add := func(f Flight, day int, at int, again bool) {
			id := legID(f) + "." + string(rune('1'+day))
			if again {
				id += " again"
			}
			turn := 0
			if last != nil {
				turn = leastTurn(*last, f)
			}
			legs = append(legs, laws.Leg{ID: id, Aircraft: name, From: f.From, To: f.To, SchedDep: at, SchedArr: at + f.ArrMin - f.DepMin, Turn: turn, MinBlock: leastBlock(f.Equipment, f.KM)})
		}
		j := i
		for !seen[j] {
			seen[j] = true
			l := &lines[j]
			first := m.Flights[l.legs[0]]
			for _, k := range l.legs {
				f := m.Flights[k]
				add(f, l.day, t+f.DepMin-first.DepMin, false)
				last = &m.Flights[k]
			}
			if p := l.ferry; p != nil {
				// The empty leg leaves when the turn of the schedule ends.
				empty := Flight{Carrier: last.Carrier, Number: "position", From: p.From, To: p.To, BlockMin: p.BlockMin, KM: p.KM, Equipment: last.Equipment, Seats: last.Seats}
				at := t + last.ArrMin - first.DepMin + ScheduledTurn(last.Equipment, last.Seats, equipment.ModelOf(last.Carrier), max(last.KM, p.KM))
				empty.DepMin, empty.ArrMin = at, at+p.BlockMin
				legs = append(legs, laws.Leg{ID: "the empty leg after " + LineKey(l.tail, l.day), Ferry: true, Aircraft: name, From: p.From, To: p.To, SchedDep: at, SchedArr: at + p.BlockMin, Turn: leastTurn(*last, empty), MinBlock: leastBlock(last.Equipment, p.KM)})
				last = &empty
			}
			t += l.gap
			if j = l.next; j < 0 {
				break
			}
		}
		// The chain closes when the walk is at its first line again.
		if j == i {
			add(m.Flights[lines[i].legs[0]], lines[i].day, t, true)
		}
	}
	found = append(found, laws.Lines(legs)...)
	sort.SliceStable(found, func(a, b int) bool {
		if found[a].Law != found[b].Law {
			return found[a].Law < found[b].Law
		}
		return found[a].Subject < found[b].Subject
	})
	return found
}
