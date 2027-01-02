package world

import (
	"math"

	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/refdata"
)

// The block of a leg has 2 figures. The flown figure is the mean of the
// minutes that such a leg takes from gate to gate: the table of the block
// times has it for a type over a distance (TableBlock), and a pair of a
// record has its own. The scheduled block is the flown figure and the
// allowance of a schedule (BlockAllowance). A carrier schedules a leg for
// more minutes than the mean day takes, so that the leg ends in its time
// on most days: in the on-time record of the carriers of the United States
// for November 2025 the flown minutes were not over the scheduled minutes
// for 75 flights in 100. The minutes that a leg flies on a day are drawn
// around the flown figure (FlownBlock). See docs/noc.md, "The block time
// of a leg".
//
// Until 1 January 2027 the scheduled block was the flown figure. Each leg
// then flew its scheduled block to the minute, and a late aircraft got no
// minutes back on its line: on a flown Tuesday a carrier with bases had 76
// legs in 100 on time on the first leg of a line and 30 on the seventh.

// TableBlock is the flown block of a type over km kilometres of great
// circle by the table of the block times (refdata.BlockTime): the line
// of the mean minutes ramp to ramp that were flown. It has no allowance
// of a schedule, and it has no figure for a type that the table does not
// have.
func TableBlock(code string, seats, km int) (int, bool) {
	ground, kmh, ok := refdata.BlockTime(code)
	if !ok || km <= 0 {
		return 0, false
	}
	return int(math.Round(ground + float64(km)*60/kmh)), true
}

// BlockAllowance is the whole minutes that a schedule has over the flown
// figure of a leg of km kilometres of great circle (refdata.BlockAllowance):
// 4 minutes for a leg of less than 500 km, and 8 for one of 4,000 km or
// more. It is the same for each kind of carrier.
func BlockAllowance(km int) int {
	return int(math.Round(refdata.BlockAllowance(km).Allowance))
}

// scheduledTable is the block that carriers schedule for a type over a
// distance: the flown figure of the table and the allowance. It is a
// source of equipment.ScheduledBlockBy.
func scheduledTable(code string, seats, km int) (int, bool) {
	flown, ok := TableBlock(code, seats, km)
	if !ok {
		return 0, false
	}
	return flown + BlockAllowance(km), true
}

// ScheduledBlockFor is the block time that the schedule of a carrier of
// a kind gives a leg of a type over km kilometres of great circle: the
// flown figure of the table of the block times and the allowance of a
// schedule, and never under the least block of the type
// (equipment.ScheduledBlockBy). A type that the table does not have has
// the least block and the allowance of the model.
//
// The allowance does not read the kind of the carrier. The record has 2
// carriers of the low-cost kind and 3 of the ultra-low-cost kind, and 1
// carrier is most of the figure of its kind: that is the choice of a
// carrier, and no rule of a kind.
//
// Until 1 January 2027 each type had the block of the distance at 820
// kilometres an hour and 30 or 40 minutes. An ATR 72 flies 510 kilometres
// an hour: its leg of 496 km from London Luton to Belfast had 66 minutes
// in the schedule, and the least that the type can fly is 78.
func ScheduledBlockFor(code string, seats int, km float64, model equipment.Model) int {
	return equipment.ScheduledBlockBy(code, seats, int(km), scheduledTable)
}

// ScheduledBlock is ScheduledBlockFor for a network carrier.
func ScheduledBlock(code string, seats int, km float64) int {
	return ScheduledBlockFor(code, seats, km, equipment.Network)
}

// FlownBlock is the minutes that a leg flies from gate to gate on a day
// on which it is at the point q in 100 of the flights of its distance.
// The flown figure of the leg is its scheduled block less the allowance,
// and the leg flies that and the figure of the spread of its distance at
// q (refdata.BlockBand.Over), which is under 0 for 6 flights in 10. A leg
// does not fly less than the least block of its type, and a leg whose
// schedule is under that least (a pair of a record can be) does not fly
// less than its schedule.
//
// It is for a flight of a manifest whose blocks have the allowance
// (Manifest.Blocks).
func FlownBlock(f Flight, q float64) int {
	flown := int(math.Round(float64(f.BlockMin-BlockAllowance(f.KM)) + refdata.BlockAllowance(f.KM).Over(q)))
	least := equipment.LeastBlock(f.Equipment, f.Seats, f.KM)
	return max(flown, min(least, f.BlockMin), 1)
}
