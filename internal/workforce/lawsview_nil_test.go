package workforce

import (
	"testing"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// A machine that does not staff a carrier has no roster for it: the
// workforce keeps nil under its name when it is asked for. The crews of
// the duties for the laws are then those of the carriers that the machine
// staffs. United has 2 duties in this world, 1 for each aircraft, and a
// second carrier, which this machine does not staff, has 1 flight.
//
// Until 1 January 2027 DutyCrews read the duties of each roster and did
// not pass one that is nil. The report of a world's invariants asks for
// the picture of each carrier, so a world that does not staff each of its
// carriers (skyd -carriers 12 of 20) answered /invariants.json with a
// closed connection, and the release gate of the CI failed.
func TestTheCrewsOfTheDutiesPassACarrierThatIsNotStaffed(t *testing.T) {
	m := crewWorld()
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "ZZ", Hub: "DEN", Country: "United States"})
	m.Flights = append(m.Flights, world.Flight{Carrier: "ZZ", Number: "0001", From: "DEN", To: "MSP", DepMin: 9 * 60, ArrMin: 11 * 60, BlockMin: 120, Seats: 180, Equipment: "320", Tail: "N9"})
	w := New(m, day, func(code string) bool { return code == "UA" })
	// The plan of the day asks the roster for the crew of each duty.
	dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: w})
	if r := w.Roster("ZZ"); r != nil {
		t.Fatalf("a carrier that the machine does not staff has a roster")
	}
	if r := w.Roster("UA"); r == nil {
		t.Fatalf("United has no roster")
	}
	if got := len(w.DutyCrews("UA")); got != 2 {
		t.Errorf("United has %d duties with a crew, want 2: 1 for each aircraft", got)
	}
	if got := len(w.DutyCrews("ZZ")); got != 0 {
		t.Errorf("a carrier that the machine does not staff has %d duties with a crew, want 0", got)
	}
}
