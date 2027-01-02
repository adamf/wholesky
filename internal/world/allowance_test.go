package world

import (
	"testing"

	"github.com/adamf/wholesky/internal/equipment"
)

// The allowance of a schedule is by the distance of the leg, in 6 bands.
// The table has 4.1, 4.8, 5.4, 5.4, 7.3 and 8.4 minutes, which are 4, 5,
// 5, 5, 7 and 8 whole minutes. A band starts at its first kilometre: 499
// km have 4 minutes and 500 km have 5, 2,499 have 5 and 2,500 have 7,
// 3,999 have 7 and 4,000 have 8. A leg of 0 km has the first band.
func TestTheAllowanceOfAScheduleIsByTheDistance(t *testing.T) {
	for _, c := range [][2]int{{0, 4}, {499, 4}, {500, 5}, {999, 5}, {1000, 5}, {1499, 5}, {1500, 5}, {2499, 5}, {2500, 7}, {3999, 7}, {4000, 8}, {12000, 8}} {
		if got := BlockAllowance(c[0]); got != c[1] {
			t.Errorf("%d km: an allowance of %d minutes, want %d", c[0], got, c[1])
		}
	}
}

// The scheduled block of a leg is its flown figure and the allowance. A
// Boeing 737-800 has 41.2 minutes and 802 km an hour in the table: the
// 1,463 km from London Stansted to Malaga are 41.2 + 109.5 = 150.7, which
// is 151 minutes flown, and 156 in the schedule. 2,600 km are 41.2 +
// 194.5 = 235.7, which is 236 flown and 243 with the 7 minutes of that
// band. The kind of the carrier changes nothing: the figure is 1 for the
// 3 kinds.
func TestTheScheduledBlockIsTheFlownFigureAndTheAllowance(t *testing.T) {
	for _, c := range []struct{ km, flown, want int }{{1463, 151, 156}, {2600, 236, 243}} {
		if got, ok := TableBlock("73H", 189, c.km); !ok || got != c.flown {
			t.Errorf("%d km: the table has %d minutes flown, want %d", c.km, got, c.flown)
		}
		for _, model := range []equipment.Model{equipment.Network, equipment.LowCost, equipment.UltraLowCost} {
			if got := ScheduledBlockFor("73H", 189, float64(c.km), model); got != c.want {
				t.Errorf("%d km, %s: a scheduled block of %d minutes, want %d", c.km, model, got, c.want)
			}
		}
		if got := ScheduledBlock("73H", 189, float64(c.km)); got != c.want {
			t.Errorf("%d km: a scheduled block of %d minutes, want %d", c.km, got, c.want)
		}
	}
}

// The minutes that a leg flies on a day are drawn around its flown
// figure, and not around its scheduled block.
//
// An Airbus A320 over 1,000 km has 122 minutes in the schedule, and its
// flown figure is 122 less the allowance of 5, which is 117. The spread
// of the band from 1,000 km has -16.8 at the point 5, -2.2 at 50, 3.3 at
// 70, 5.1 at 75, 7.4 at 80 and 23.4 at 95.
//
//	point 50:   117 - 2.2 = 114.8, 115 minutes: 7 under the schedule
//	point 5:    117 - 16.8 = 100.2, 100 minutes
//	point 0:    as the point 5, 100 minutes
//	point 95:   117 + 23.4 = 140.4, 140 minutes: 18 over the schedule
//	point 100:  as the point 95, 140 minutes
//	point 72.5: half of the way from 3.3 to 5.1 is 4.2, 121 minutes
//	point 77.5: half of the way from 5.1 to 7.4 is 6.25, 123 minutes
//
// The leg is in its scheduled block while the figure of the spread is
// under 5.5, which is to the point 75.87. Of the 1,000 points from 5.045
// to 94.955 in steps of 0.09, the first 787 are under it: the leg meets
// its schedule by its block 787 times in 1,000. The record has 75.4 in
// 100 for the band, with the ends that the table does not have.
//
// A Dash 8-300 over 1,500 km has the least block of its type, 202
// minutes, as its schedule. Its flown figure is 197: at the point 5 that
// is 197 - 18.6 = 178.4, and the leg flies the least block, 202. At the
// point 95 it is 197 + 25.0 = 222.
//
// A pair of a record can have a block under the least block of its type,
// which has no wind: 90 minutes for an A320 over 1,000 km, where the
// least is 92. At the point 5 the figure is 85 - 16.8 = 68.2: the leg
// flies its schedule, 90, and not 92.
func TestTheFlownBlockIsDrawnAroundTheFlownFigure(t *testing.T) {
	a320 := Flight{Equipment: "320", Seats: 180, KM: 1000, BlockMin: 122}
	for _, c := range []struct {
		q    float64
		want int
	}{{50, 115}, {5, 100}, {0, 100}, {95, 140}, {100, 140}, {72.5, 121}, {77.5, 123}} {
		if got := FlownBlock(a320, c.q); got != c.want {
			t.Errorf("an A320 over 1,000 km at the point %v flies %d minutes, want %d", c.q, got, c.want)
		}
	}
	met := 0
	for i := 0; i < 1000; i++ {
		if FlownBlock(a320, 5+90*(float64(i)+0.5)/1000) <= a320.BlockMin {
			met++
		}
	}
	if met != 787 {
		t.Errorf("the block meets its schedule %d times in 1,000, want 787", met)
	}
	dash := Flight{Equipment: "DH3", Seats: 50, KM: 1500, BlockMin: 202}
	if got := FlownBlock(dash, 5); got != 202 {
		t.Errorf("a Dash 8-300 at its least block flies %d minutes at the point 5, want 202", got)
	}
	if got := FlownBlock(dash, 95); got != 222 {
		t.Errorf("a Dash 8-300 at its least block flies %d minutes at the point 95, want 222", got)
	}
	record := Flight{Equipment: "320", Seats: 180, KM: 1000, BlockMin: 90}
	if got := FlownBlock(record, 5); got != 90 {
		t.Errorf("a leg of a record under the least block flies %d minutes at the point 5, want 90", got)
	}
}

// The compiler writes what its blocks are into the manifest, by either
// clock: the simulator draws the flown minutes of a leg around the flown
// figure only for such a manifest.
func TestTheCompilerSaysThatItsBlocksHaveTheAllowance(t *testing.T) {
	for _, clock := range []string{"", ClockLocal} {
		m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Scale: 0.02, Clock: clock})
		if err != nil {
			t.Fatal(err)
		}
		if m.Blocks != BlocksWithAllowance {
			t.Errorf("clock %q: the manifest says %q of its blocks, want %q", clock, m.Blocks, BlocksWithAllowance)
		}
		if p := m.Part(); p.Blocks != BlocksWithAllowance {
			t.Errorf("clock %q: a part of the manifest says %q of its blocks", clock, p.Blocks)
		}
	}
}
