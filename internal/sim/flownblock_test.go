package sim

import (
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// The draw of the flown block of a leg, for an Airbus A320 over 1,000 km
// with 122 minutes in the schedule.
//
// The flown figure of the leg is 117. The spread of its band has the
// points -16.8, -13.4, -11.3, -9.5, -8.1, -6.8, -5.6, -4.5, -3.4, -2.2,
// -1.0, 0.3, 1.7, 3.3, 5.1, 7.4, 10.4, 14.9 and 23.4, whose sum is -16.1.
// The mean of the straight lines between them is (-16.1 - (-16.8 +
// 23.4) / 2) / 18 = -1.08: the mean leg flies 117 - 1.08 = 115.9 minutes,
// which is 6.1 under its block. The least is 100 minutes, 22 under the
// block, and the most 140, 18 over. The leg is in its block 787 times in
// 1,000 (world.FlownBlock).
//
// 4,000 flights of 1 day: the mean is -6.1 to 0.6 of a minute (4 times
// the 0.15 of a mean of 4,000 draws with a spread of 9.5), and the share
// in the block is 78.7 in 100 to 2.5 (4 times 0.65).
//
// The same flight has the same minutes each time on 1 date, and 2 dates
// have their own. A flight with no distance flies its block. Only a
// manifest whose blocks have the allowance has the draw.
func TestTheFlownBlockIsDrawnByTheFlightAndTheDate(t *testing.T) {
	day := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	sum, met, moved := 0, 0, 0
	const n = 4000
	for i := 0; i < n; i++ {
		f := world.Flight{Carrier: "ZZ", Number: fmt.Sprintf("%04d", i+1), From: "AAA", To: "BBB", Equipment: "320", Seats: 180, KM: 1000, BlockMin: 122}
		over := flownOver(f, day)
		if over < -22 || over > 18 {
			t.Fatalf("%s%s flies %d minutes over its block, want -22 to 18", f.Carrier, f.Number, over)
		}
		if again := flownOver(f, day); again != over {
			t.Fatalf("%s%s flies %d minutes over its block and then %d on the same date", f.Carrier, f.Number, over, again)
		}
		if p := blockPoint(f, day); p < 5 || p >= 95 {
			t.Fatalf("%s%s is at the point %v, want 5 to 95", f.Carrier, f.Number, p)
		}
		if flownOver(f, day.AddDate(0, 0, 1)) != over {
			moved++
		}
		sum += over
		if over <= 0 {
			met++
		}
	}
	if mean := float64(sum) / n; mean < -6.7 || mean > -5.5 {
		t.Errorf("the mean leg flies %.2f minutes over its block, want -6.1", mean)
	}
	if share := 100 * float64(met) / n; share < 76.2 || share > 81.2 {
		t.Errorf("%.1f legs in 100 are in their block, want 78.7", share)
	}
	if moved < n*8/10 {
		t.Errorf("%d of %d flights have other minutes on the next date, want most", moved, n)
	}
	if got := flownOver(world.Flight{Carrier: "ZZ", Number: "0001", Equipment: "320", BlockMin: 122}, day); got != 0 {
		t.Errorf("a flight with no distance flies %d minutes over its block, want 0", got)
	}
	if flownOf(&world.Manifest{}) != nil || flownOf(nil) != nil {
		t.Errorf("a manifest whose blocks have no allowance has the draw")
	}
	if flownOf(&world.Manifest{Blocks: world.BlocksWithAllowance}) == nil {
		t.Errorf("a manifest whose blocks have the allowance has no draw")
	}
}

// A booted world flies the flown block of each leg. The small world is
// compiled, so its blocks have the allowance: the plan of its day has the
// draw of each flight, makes up nothing more of a delay in the air, and
// lands a leg before its time when the leg leaves on time and flies less
// than its block. 62 legs in 100 have no delay of their own and 3 legs in
// 4 fly their block or less: the test wants 30 legs in 100 or more that
// land before their time, and none that leaves before its time.
func TestABootedWorldFliesTheFlownBlockOfALeg(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	m := smallWorld(t)
	if m.Blocks != world.BlocksWithAllowance {
		t.Fatalf("the compiled world says %q of its blocks", m.Blocks)
	}
	s, err := Boot(ctx, m, Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatalf("boot: %v", err)
	}
	defer s.Stop()
	day := s.utcPlan().Day
	flights, early := 0, 0
	for _, f := range m.Flights {
		pf := s.fateOf(f)
		if pf.Off || pf.Cancelled {
			continue
		}
		flights++
		if want := flownOver(f, day); pf.BlockOver != want || pf.Recover != 0 {
			t.Fatalf("%s%s flies %d minutes over its block and makes up %d: want the draw, %d, and 0", f.Carrier, f.Number, pf.BlockOver, pf.Recover, want)
		}
		if pf.DepDelay < 0 {
			t.Fatalf("%s%s leaves %d minutes before its time", f.Carrier, f.Number, -pf.DepDelay)
		}
		if pf.ArrDelay < 0 {
			early++
		}
	}
	if flights < 100 || early*100 < flights*30 {
		t.Errorf("%d of %d legs land before their time, want 30 in 100 or more", early, flights)
	}
}
