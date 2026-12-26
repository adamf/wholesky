package host

// What the dispatch desk gives the station for a flight.
//
// The world's dispatch desk releases each flight before it leaves
// (internal/sim/dispatch.go). 3 things at the station follow the release.
// The flight plan that operations file names the alternates of the
// release in field 16 and its endurance in item 19. Load control has the
// fuel of the release on the loadsheet, in place of a number of its own.
// A flight that is over a weight limit leaves cargo behind, and then
// checked bags: the hold does not report those bags as loaded, and they
// follow on the carrier's next flight as any bag that was not loaded
// does (rushBags).

import (
	"time"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/world"
)

// Release is what the station reads of a dispatch release.
type Release struct {
	// Alternates is the location indicators of the alternates.
	Alternates []string
	// Endurance is the time that the fuel at the take-off lasts.
	Endurance time.Duration
	// Fuel is the fuel at the take-off and the fuel of the trip, in
	// kilograms.
	Fuel dcs.FuelPlan
	// CargoLeft is the cargo and BagsLeft the checked bags that the flight
	// leaves behind, in kilograms.
	CargoLeft, BagsLeft int
}

// BagKg is the weight of 1 checked bag for the count of the bags that a
// flight leaves behind. The world's bags are 12 to 28 kg.
const BagKg = 20

// SetRelease gives the station the release of a flight.
func (t *Tenant) SetRelease(f world.Flight, day time.Time, r Release) {
	key := flightKey(f, day)
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	if t.releases == nil {
		t.releases = map[dcs.Key]Release{}
	}
	t.releases[key] = r
}

// releaseOf is the release of a flight, when the desk has given one.
func (t *Tenant) releaseOf(f world.Flight, day time.Time) (Release, bool) {
	key := flightKey(f, day)
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	r, ok := t.releases[key]
	return r, ok
}

// Fleet is the fleet data of load control: the weights of each type.
func Fleet() *dcs.FleetData { return fleetData() }

// DeadLoad is the cargo and the mail of a flight, in kilograms.
func DeadLoad(f world.Flight, day time.Time) (cargo, mail int) {
	return cargoFor(f, hashOf(f.Carrier+f.Number+day.Format("0102")))
}

// bagsToLeave is the count of the bags that a flight leaves behind, of
// the n that the hold has.
func (t *Tenant) bagsToLeave(f world.Flight, day time.Time, n int) int {
	r, ok := t.releaseOf(f, day)
	if !ok || r.BagsLeft <= 0 {
		return 0
	}
	return min(n, (r.BagsLeft+BagKg-1)/BagKg)
}
