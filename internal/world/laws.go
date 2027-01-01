package world

import (
	"sort"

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
