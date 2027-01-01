package dayplan

import (
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// A calm plan of 2 days draws no weather on the second. The plan is
// built calm, and the next day that it builds has no weather system: in
// the plan itself (Rebuild), and as a plan of its own (Next), which is the
// way of a world by the local clock. The same plan that is not calm draws
// weather on each of the 3.
//
// Until 31 December 2026 the plan did not keep Options.Calm. The day
// after a calm day drew its weather, so a baseline with no weather had
// weather from its second day.
func TestACalmPlanBuildsACalmNextDay(t *testing.T) {
	m := testManifest()
	for _, calm := range []bool{false, true} {
		p := BuildWith(m, testDay, nil, Options{Calm: calm})
		first := len(p.Weather)
		next := len(p.Next(m, nil, testDay.AddDate(0, 0, 1), nil).Weather)
		p.Rebuild(m, nil)
		again := len(p.Weather)
		if calm && (first != 0 || next != 0 || again != 0) {
			t.Errorf("a calm plan has %d weather systems, its next day as a plan of its own %d, and its next day in the plan %d; want none", first, next, again)
		}
		if !calm && (first == 0 || next == 0 || again == 0) {
			t.Fatalf("a plan that is not calm has %d weather systems, %d and %d on the next day; the test needs weather on each", first, next, again)
		}
	}
}

// A plan that is built on time has no delay of a flight's own, on its
// first day and on the next day that it builds, by each of the 2 ways.
// own gives each flight 7 minutes, and the same plan that is not built on
// time has them on each of the 3.
func TestAPlanOnTimeBuildsTheNextDayOnTime(t *testing.T) {
	m := testManifest()
	own := func(world.Flight, time.Time) (int, int) { return 7, 7 }
	minutes := func(p *Plan) int {
		n := 0
		for _, f := range m.Flights {
			n += p.Of(f).Own
		}
		return n
	}
	for _, onTime := range []bool{false, true} {
		p := BuildWith(m, testDay, own, Options{Calm: true, NoAirports: true, NoDefects: true, OnTime: onTime})
		first := minutes(p)
		next := minutes(p.Next(m, own, testDay.AddDate(0, 0, 1), nil))
		p.Rebuild(m, own)
		again := minutes(p)
		want := 0
		if !onTime {
			want = 7 * len(m.Flights)
		}
		if first != want || next != want || again != want {
			t.Errorf("on time %v: the flights have %d minutes of their own, %d on the next day as a plan of its own and %d on the next day in the plan; want %d on each", onTime, first, next, again, want)
		}
	}
}
