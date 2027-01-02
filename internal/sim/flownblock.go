package sim

import (
	"hash/fnv"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// The flown block of a leg. A schedule gives a leg more minutes than the
// leg takes on the mean day (world.ScheduledBlockFor), and the minutes
// that a leg flies on a day are drawn around its flown figure, which is
// its scheduled block less that allowance (world.FlownBlock). Most legs
// then fly less than their block: a leg that leaves on time lands before
// its time, and a late aircraft gets minutes back on each leg of its
// line. The draw is the plan's (dayplan.Options.Flown). The delay of a
// leg at its gate is another draw (delayFor), and the plan does not read
// the arrival figure of that one.
//
// The spread of the draw is the on-time record's, from its point 5 to its
// point 95 in 100. The ends of the record are not drawn: they are the
// slot, the hold, the queue for the runway, the de-icing and the
// diversion, which the plan makes itself.

// flownOf is the plan's draw of the flown block for a manifest whose
// blocks have the allowance of a schedule (world.Manifest.Blocks), and
// nil for a manifest whose blocks do not: each leg of such a manifest is
// flown in its block, as before 1 January 2027.
func flownOf(m *world.Manifest) dayplan.Flown {
	if m == nil || m.Blocks != world.BlocksWithAllowance {
		return nil
	}
	return flownOver
}

// flownOver is the minutes that a leg flies over its scheduled block on
// a day, and under 0 for a leg that flies less.
func flownOver(f world.Flight, day time.Time) int {
	if f.BlockMin <= 0 || f.KM <= 0 {
		return 0
	}
	return world.FlownBlock(f, blockPoint(f, day)) - f.BlockMin
}

// blockPoint is the point in 100 of the flights of its distance at which
// a leg is on a day, from 5 to 95, by the flight and the date. The plan
// of a day that is built again has the same point. The hash is not that
// of the delay at the gate: a leg that is late at its gate is at any
// point of its block.
func blockPoint(f world.Flight, day time.Time) float64 {
	h := fnv.New32a()
	h.Write([]byte("block " + dayplan.Key(f) + " " + day.Format("20060102")))
	return 5 + float64(h.Sum32()%9000)/100
}
