package host

import (
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// The estimate of the arrival in the movement message of a departure is
// the day's arrival of the flight.
//
// The flight leaves at 11:00 and lands at 14:00 by its schedule. It
// leaves 25 minutes late and flies 7 minutes less than its block: the
// day has it land 18 minutes late, and the estimate is 14:18. Until 1
// January 2027 it was 14:25, the delay of the departure on the scheduled
// arrival. A flight that leaves on time and flies 7 minutes less lands
// at 13:53, before its time. A tenant whose world gives no arrival
// estimates 14:25.
func TestTheEstimateOfADepartureIsTheDaysArrival(t *testing.T) {
	day := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "ZZ", Number: "0100", From: "DEN", To: "SFO", DepMin: 11 * 60, ArrMin: 14 * 60, BlockMin: 180}
	lands := 18
	tn := &Tenant{inboundDelay: func(g world.Flight, _ time.Time) int {
		if g.Number != "0100" {
			t.Errorf("the tenant asks the arrival of %s%s", g.Carrier, g.Number)
		}
		return lands
	}}
	if got := tn.estimate(f, day, 25).Format("1504"); got != "1418" {
		t.Errorf("a flight that leaves 25 minutes late and lands 18 late has the estimate %s, want 1418", got)
	}
	lands = -7
	if got := tn.estimate(f, day, 0).Format("1504"); got != "1353" {
		t.Errorf("a flight that leaves on time and lands 7 minutes early has the estimate %s, want 1353", got)
	}
	if got := (&Tenant{}).estimate(f, day, 25).Format("1504"); got != "1425" {
		t.Errorf("a tenant with no arrival of the day has the estimate %s, want 1425", got)
	}
}
