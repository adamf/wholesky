package host

import (
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// A flight that is over a weight limit leaves bags behind: 1 bag for each
// 20 kg, and no more bags than the hold has.
func TestTheBagsThatAFlightLeavesBehind(t *testing.T) {
	tn := &Tenant{}
	day := time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "UA", Number: "0001", From: "HUB", To: "OUT"}
	other := world.Flight{Carrier: "UA", Number: "0002", From: "OUT", To: "HUB"}
	if got := tn.bagsToLeave(f, day, 10); got != 0 {
		t.Errorf("a flight with no release leaves %d bags", got)
	}
	tn.SetRelease(f, day, Release{BagsLeft: 50})
	for n, want := range map[int]int{10: 3, 3: 3, 2: 2, 0: 0} {
		if got := tn.bagsToLeave(f, day, n); got != want {
			t.Errorf("50 kg of %d bags: the flight leaves %d, want %d", n, got, want)
		}
	}
	tn.SetRelease(f, day, Release{BagsLeft: 40})
	if got := tn.bagsToLeave(f, day, 10); got != 2 {
		t.Errorf("40 kg are %d bags, want 2", got)
	}
	// The release is of 1 flight and of 1 day.
	if got := tn.bagsToLeave(other, day, 10); got != 0 {
		t.Errorf("another flight leaves %d bags", got)
	}
	if got := tn.bagsToLeave(f, day.AddDate(0, 0, 1), 10); got != 0 {
		t.Errorf("the flight of the next day leaves %d bags", got)
	}
	tn.SetRelease(f, day, Release{CargoLeft: 600})
	if got := tn.bagsToLeave(f, day, 10); got != 0 {
		t.Errorf("a flight that leaves cargo and no bag leaves %d bags", got)
	}
	if r, ok := tn.releaseOf(f, day); !ok || r.CargoLeft != 600 {
		t.Errorf("the station has the release %+v", r)
	}
	// The cargo and the mail of a flight are those that load control has.
	cargo, mail := DeadLoad(f, day)
	if c, m := cargoFor(f, hashOf("UA0001"+"0124")); cargo != c || mail != m {
		t.Errorf("the dead load is %d and %d kg, and load control has %d and %d", cargo, mail, c, m)
	}
	if Fleet().Types["320"] == nil || Fleet().Types["E75"] == nil {
		t.Error("the fleet data has no A320 or no E175")
	}
}
