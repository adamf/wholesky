package sim

import (
	"fmt"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// The legs of a duty are in the order of the schedule, also when a later
// leg leaves first. The duty of the day of 1 January 2027: US37 is to
// leave at 0846 and leaves at 1806, US516 at 1120 and 2008, US517 at 1349
// and 2202 with a crew that was sent, US134 at 1603 and 2356, and US135,
// which a swap gave to another aircraft, at 1817 and 1947 with a reserve
// crew. By the departures as flown US135 is the second leg, and the 2
// callouts are on the second and the fourth of the 5. By the schedule it
// is the fifth: the first crew flies US37 and US516, the crew that was
// sent US517 and US134, and the reserve crew US135. A ferry of the duty
// that leaves at 2140 is between US516 and US517.
func TestTheLegsOfADutyAreInTheOrderOfTheSchedule(t *testing.T) {
	leg := func(id string, sched, at int, reserve bool) dutyLeg {
		return dutyLeg{id: id, at: at, rank: 1, reserve: reserve, flies: true, f: &world.Flight{DepMin: sched}}
	}
	list := []dutyLeg{
		leg("US135", 1097, 1187, true),
		leg("US517", 829, 1322, true),
		{id: "ferry", at: 1300, flies: true},
		leg("US37", 526, 1086, false),
		leg("US134", 963, 1436, false),
		leg("US516", 680, 1208, false),
	}
	got, stage := "", 0
	for _, dl := range inDutyOrder(list) {
		if dl.reserve {
			stage++
		}
		got += fmt.Sprintf("%s/%d ", dl.id, stage)
	}
	if want := "US37/0 US516/0 ferry/0 US517/1 US134/1 US135/2 "; got != want {
		t.Errorf("the legs of the duty with their crews are %q, want %q", got, want)
	}
}
