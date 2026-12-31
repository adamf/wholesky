package host

import (
	"math"
	"reflect"
	"testing"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/world"
)

// A type that the fleet does not have is made from the type of the fleet
// with the nearest seats. The fleet here has 1 type of 100 seats in 25
// rows. A type of 200 seats has 33 rows of 6 seats and 1 row of 2 seats,
// which is 34 rows: the weights are 2 times those of the fleet's type,
// and the arms are 34/25 = 1.36 times.
func TestATypeThatTheFleetDoesNotHaveIsMadeFromItsSeats(t *testing.T) {
	fleet := &dcs.FleetData{DefaultType: "AAA", Types: map[string]*dcs.AircraftType{"AAA": {
		Code: "AAA", Name: "Type A",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 25, Letters: "AB CD"}}},
		DOW:   20000, DOWArm: 10, MZFW: 30000, MTOW: 40000, MLW: 34000,
		RefArm: 10, C: 500, K: 50, LEMAC: 9, MAC: 2.5, FwdMAC: 15, AftMAC: 35, FuelArm: 11,
		Compartments: []dcs.Compartment{{Name: "1", Max: 1000, Arm: 5}, {Name: "3", Max: 2000, Arm: 15}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 10, Arm: 6}, {Name: "OB", FromRow: 11, ToRow: 25, Arm: 14}},
	}}}
	got := typeOfSeats(fleet, "ZZZ", 200)
	if got.Code != "ZZZ" || layoutSeats(got.Cabin) != 200 {
		t.Fatalf("the type is %s with %d seats; want ZZZ with 200", got.Code, layoutSeats(got.Cabin))
	}
	rows := []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 33, Letters: "ABC DEF"}, {Compartment: "Y", FromRow: 34, ToRow: 34, Letters: "AB"}}
	if !reflect.DeepEqual(got.Cabin.Sections, rows) {
		t.Errorf("the rows are %+v; want %+v", got.Cabin.Sections, rows)
	}
	if got.DOW != 40000 || got.MZFW != 60000 || got.MTOW != 80000 || got.MLW != 68000 {
		t.Errorf("the weights are %d, %d, %d and %d; want 40000, 60000, 80000 and 68000", got.DOW, got.MZFW, got.MTOW, got.MLW)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if !near(got.DOWArm, 13.6) || !near(got.RefArm, 13.6) || !near(got.LEMAC, 12.24) || !near(got.MAC, 3.4) || !near(got.FuelArm, 14.96) {
		t.Errorf("the arms are %v, %v, %v, %v and %v; want 13.6, 13.6, 12.24, 3.4 and 14.96", got.DOWArm, got.RefArm, got.LEMAC, got.MAC, got.FuelArm)
	}
	if got.C != 500 || got.K != 50 || got.FwdMAC != 15 || got.AftMAC != 35 {
		t.Errorf("the constants of the index and the limits of the trim changed: %v %v %v %v", got.C, got.K, got.FwdMAC, got.AftMAC)
	}
	if len(got.Compartments) != 2 || got.Compartments[0].Max != 2000 || !near(got.Compartments[0].Arm, 6.8) || got.Compartments[1].Max != 4000 || !near(got.Compartments[1].Arm, 20.4) {
		t.Errorf("the holds are %+v; want 2000 kg at 6.8 and 4000 kg at 20.4", got.Compartments)
	}
	// Row 10 of 25 is row 13.6 of 34, which is row 14.
	if len(got.Zones) != 2 || got.Zones[0].FromRow != 1 || got.Zones[0].ToRow != 14 || !near(got.Zones[0].Arm, 8.16) ||
		got.Zones[1].FromRow != 15 || got.Zones[1].ToRow != 34 || !near(got.Zones[1].Arm, 19.04) {
		t.Errorf("the zones are %+v; want rows 1 to 14 at 8.16 and rows 15 to 34 at 19.04", got.Zones)
	}
	if a := fleet.Types["AAA"]; a.MTOW != 40000 || a.Zones[0].ToRow != 10 || len(fleet.Types) != 1 {
		t.Errorf("the fleet changed: %+v", a)
	}
}

// The departure control of a carrier has each type of its timetable. A
// type that the fleet of the world does not have has the most seats of
// the carrier's flights of that type: 503 here, which is 83 rows of 6
// seats and 1 row of 5. Each zone of the load sheet has its rows, and
// together they have rows 1 to 84.
func TestTheDepartureControlHasEachTypeOfTheTimetable(t *testing.T) {
	whole := fleetOf("ZZ")
	if _, ok := whole.Type("388"); ok {
		t.Skip("the fleet of the world has the type 388: the test needs a type that it does not have")
	}
	flights := seatsOfTypes{{"320", 180}, {"388", 454}, {"388", 503}}
	own := groundFleet("ZZ", flights.list())
	if own == whole {
		t.Fatal("the carrier has the fleet of the world, which does not have its type 388")
	}
	if own.Types["320"] != whole.Types["320"] || own.DefaultType != whole.DefaultType {
		t.Errorf("a type of the fleet of the world is not that type at the carrier")
	}
	big, ok := own.Type("388")
	if !ok || layoutSeats(big.Cabin) != 503 || lastRow(big.Cabin) != 84 {
		t.Fatalf("the type 388 of the carrier: %v, %d seats in %d rows; want 503 seats in 84 rows", ok, layoutSeats(big.Cabin), lastRow(big.Cabin))
	}
	next := 1
	for _, z := range big.Zones {
		if z.FromRow != next || z.ToRow < z.FromRow {
			t.Errorf("the zone %s has rows %d to %d; want it to begin at row %d", z.Name, z.FromRow, z.ToRow, next)
		}
		next = z.ToRow + 1
	}
	if next != 85 {
		t.Errorf("the zones end at row %d; want 84", next-1)
	}
	if _, ok := whole.Type("388"); ok {
		t.Errorf("the fleet of the world, which each carrier of the kind has, got the type of 1 carrier")
	}
	// A carrier with only types of the fleet has the fleet itself.
	if same := groundFleet("ZZ", flights[:1].list()); same != whole {
		t.Errorf("a carrier whose types the fleet has got a fleet of its own")
	}
}

// seatsOfType is a type and its seats, for a timetable of a test.
type seatsOfType struct {
	equipment string
	seats     int
}

type seatsOfTypes []seatsOfType

func (fs seatsOfTypes) list() []world.Flight {
	var out []world.Flight
	for _, f := range fs {
		out = append(out, world.Flight{Carrier: "ZZ", Equipment: f.equipment, Seats: f.seats})
	}
	return out
}

// A flight that is delayed leaves tomorrow when its new time is 1,440
// minutes or more after the first minute of its carrier's day. The day of
// a carrier that begins at minute 540 ends at minute 1,980: a departure
// at minute 1,979 is of today, and at minute 1,980 of tomorrow. In a
// world by the UTC clock the day ends at minute 1,440.
func TestADelayedFlightLeavesTomorrowByItsCarriersDay(t *testing.T) {
	local, utc := &Tenant{begins: 540}, &Tenant{}
	for _, c := range []struct {
		t      *Tenant
		minute int
		want   bool
	}{{local, 1440, false}, {local, 1979, false}, {local, 1980, true}, {utc, 1439, false}, {utc, 1440, true}} {
		if got := c.t.leavesNextDay(c.minute); got != c.want {
			t.Errorf("a carrier whose day begins at minute %d: a departure at minute %d leaves tomorrow: %v, want %v", c.t.begins, c.minute, got, c.want)
		}
	}
}
