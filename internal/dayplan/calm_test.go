package dayplan

import "testing"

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
