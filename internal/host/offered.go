package host

// When the flights that a party is offered leave and land, against the
// trip that it had.
//
// Regulation (EC) 261/2004 owes the passenger of a cancelled flight a
// compensation, and reads the re-routing for it. Article 5(1)(c)(iii)
// takes the compensation away when the new flights leave no more than 1
// hour before the old departure and reach the final destination less than
// 2 hours after the old arrival. Article 7(2) halves it when they arrive no
// more than 2, 3 or 4 hours late, by the distance. The carrier's list keeps
// the 2 numbers that those rules read, for each party that the pass moves
// (Moved.Late and Moved.Early), and internal/rights has the rules.
//
// The times are the schedules' and not the day's delays: the rule reads
// what the passenger is offered.

import (
	"strings"

	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/world"
)

// flightOf names a segment's flight for the list of what a booking held.
func flightOf(sg *pnr.Segment) string {
	return sg.Carrier + strings.TrimLeft(sg.FlightNum, "0") + "/" + sg.Board + "/" + sg.WireDate
}

// heldBeside is the flights that a booking holds beside the segment on the
// cancelled flight.
func heldBeside(rec *pnr.PNR, dead *pnr.Segment) map[string]bool {
	out := map[string]bool{}
	for i := range rec.Segments {
		sg := &rec.Segments[i]
		if sg != dead && sg.Type == pnr.SegmentAir && sg.Status != "XX" {
			out[flightOf(sg)] = true
		}
	}
	return out
}

// scheduled is the minutes of the day at which a segment's flight leaves
// and lands by its schedule, counted from the day of the wire date given: a
// flight of another date is a day later. The carrier's own flight has the
// times of the schedule, and another carrier's those of the segment. ok is
// false for a segment with no times.
func (t *Tenant) scheduled(r *reaccom, sg *pnr.Segment, wire string) (dep, arr int, ok bool) {
	if g, own := r.legs[strings.TrimLeft(sg.FlightNum, "0")+"/"+sg.Board]; own && sg.Carrier == t.Carrier.Designator {
		dep, arr = g.DepMin, g.ArrMin
	} else {
		d, okd := minutesOfHHMM(sg.DepartTime)
		a, oka := minutesOfHHMM(sg.ArriveTime)
		if !okd || !oka {
			return 0, 0, false
		}
		if a < d {
			a += 24 * 60
		}
		dep, arr = d, a
	}
	if sg.WireDate != wire {
		dep, arr = dep+24*60, arr+24*60
	}
	return dep, arr, true
}

// offered is how the flights that a pass gave a party compare with the
// trip that the party had. late is the minutes by which the last of them
// lands after the trip was to end: after the cancelled flight, or after the
// last flight onward that the party gave up for the new way. It is below 0
// for a way that lands sooner, and 0 when the party reaches the end of its
// trip on a flight that it held before. early is the minutes by which the
// first of them leaves before the cancelled flight was to leave, and 0
// when it leaves later or is a flight that the party held before. held is
// the flights that the booking held before the pass.
func (t *Tenant) offered(r *reaccom, f world.Flight, wire string, o irops.Outcome, held map[string]bool) (late, early int) {
	if len(o.Held) == 0 {
		return 0, 0
	}
	first, last := &o.Held[0], &o.Held[len(o.Held)-1]
	if !held[flightOf(last)] {
		if _, lands, ok := t.scheduled(r, last, wire); ok {
			was := f.ArrMin
			for i := range o.Dropped {
				if _, arr, ok := t.scheduled(r, &o.Dropped[i], wire); ok && arr > was {
					was = arr
				}
			}
			late = lands - was
		}
	}
	if !held[flightOf(first)] {
		if leaves, _, ok := t.scheduled(r, first, wire); ok && leaves < f.DepMin {
			early = f.DepMin - leaves
		}
	}
	return late, early
}
