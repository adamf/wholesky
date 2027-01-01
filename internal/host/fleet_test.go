package host

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/equipment"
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

// The cabins of an aircraft are in its manifest, and each world of a
// process has its own at each door: the inventory and the fill (Cabins,
// capacityFor), the departure control (the rows of the type) and the
// load sheet (the zones over those rows).
//
// In a world with the layouts by carrier Emirates' flights name their
// cabins. Its Boeing 777-300ER has 6, 38, 24 and 256 seats: 1 row of 4
// and 1 of 2, 9 rows of 4 and 1 of 2, 3 rows of 8, and 25 rows of 10 and
// 1 of 6, which is 41 rows. Its Airbus A380 has 14, 76, 56 and 322: 3
// rows of 4 and 1 of 2, 19 rows of 4, 7 rows of 8, and 32 rows of 10 and
// 1 of 2, which is 63 rows. In a world with the layouts of each kind the
// flights name none: the 777-300ER has American's 8, 52, 28 and 216, and
// the A380 has 1 main cabin of the 500 seats of the schedule, in 83 rows
// of 6 and 1 of 2.
//
// The test has the 2 worlds in each order, and looks at the first again
// after the second.
func TestEachWorldHasItsOwnCabinsAtEachDoor(t *testing.T) {
	type world2 struct {
		flights []world.Flight
		cabins  []map[string]int
		rows    []int
	}
	byCarrier := world2{
		flights: []world.Flight{
			{Carrier: "EK", Number: "0001", From: "DXB", To: "LHR", Equipment: "77W", Seats: 324, Cabins: "F6C38W24Y256"},
			{Carrier: "EK", Number: "0002", From: "DXB", To: "JFK", Equipment: "388", Seats: 468, Cabins: "F14C76W56Y322"},
		},
		cabins: []map[string]int{{"F": 6, "C": 38, "W": 24, "Y": 256}, {"F": 14, "C": 76, "W": 56, "Y": 322}},
		rows:   []int{41, 63},
	}
	byKind := world2{
		flights: []world.Flight{
			{Carrier: "EK", Number: "0001", From: "DXB", To: "LHR", Equipment: "77W", Seats: 304},
			{Carrier: "EK", Number: "0002", From: "DXB", To: "JFK", Equipment: "388", Seats: 500},
		},
		cabins: []map[string]int{{"F": 8, "C": 52, "W": 28, "Y": 216}, {"Y": 500}},
		rows:   []int{0, 84},
	}
	doors := func(name string, w world2) {
		t.Helper()
		capacity := capacityFor("EK", w.flights, 0)
		fleet := groundFleet("EK", w.flights)
		for i, f := range w.flights {
			// The inventory and the fill.
			if got := Cabins(f, 0); !reflect.DeepEqual(got, w.cabins[i]) {
				t.Errorf("%s: the cabins of EK%s are %v, want %v", name, f.Number, got, w.cabins[i])
			}
			if got, ok := capacity("EK", f.Number, "26NOV", f.From); !ok || !reflect.DeepEqual(got, w.cabins[i]) {
				t.Errorf("%s: the inventory of EK%s has %v, want %v", name, f.Number, got, w.cabins[i])
			}
			// The departure control: the seats of each cabin in the rows of
			// the type.
			at, ok := fleet.Type(f.Equipment)
			if !ok {
				t.Fatalf("%s: the departure control has no type %s", name, f.Equipment)
			}
			seats := map[string]int{}
			for _, sec := range at.Cabin.Sections {
				seats[sec.Compartment] += len(strings.ReplaceAll(sec.Letters, " ", "")) * (sec.ToRow - sec.FromRow + 1)
			}
			if !reflect.DeepEqual(seats, w.cabins[i]) || (w.rows[i] > 0 && lastRow(at.Cabin) != w.rows[i]) {
				t.Errorf("%s: the %s of the departure control has %v in %d rows, want %v in %d", name, f.Equipment, seats, lastRow(at.Cabin), w.cabins[i], w.rows[i])
			}
			// The load sheet: the zones have each row, and the type has its
			// weights. The 777-300ER of the fleet of a kind is not held to
			// it: its zones are those of jetway's type, as on main.
			if w.rows[i] == 0 {
				continue
			}
			next := 1
			for _, z := range at.Zones {
				if z.FromRow != next || z.ToRow < z.FromRow {
					t.Errorf("%s: the zone %s of the %s has rows %d to %d; want it to begin at row %d", name, z.Name, f.Equipment, z.FromRow, z.ToRow, next)
				}
				next = z.ToRow + 1
			}
			if next != w.rows[i]+1 || at.MTOW <= 0 {
				t.Errorf("%s: the zones of the %s end at row %d, want %d", name, f.Equipment, next-1, w.rows[i])
			}
		}
		// A capacity of a test is each cabin of the aircraft.
		if got := Cabins(w.flights[0], 9); len(got) != 4 || got["F"] != 9 || got["Y"] != 9 {
			t.Errorf("%s: with a capacity of 9 the cabins are %v", name, got)
		}
	}
	for _, order := range [][]world2{{byKind, byCarrier}, {byCarrier, byKind}} {
		for _, w := range order {
			doors(w.flights[0].Cabins, w)
		}
		doors("the first world again: "+order[0].flights[0].Cabins, order[0])
	}
	// The fleet of a kind is 1 value, and no world changes it: it has
	// American's 777-300ER and no Airbus A380.
	kind := fleetFor(equipment.Network)
	if _, ok := kind.Type("388"); ok || fleetOf("EK") != kind {
		t.Errorf("the fleet of the kind has the type of 1 world, or Emirates has another fleet")
	}
	if got := Cabins(world.Flight{Carrier: "EK", Equipment: "77W", Seats: 1}, 0); got["F"] != 8 || got["C"] != 52 {
		t.Errorf("a flight that names no cabins has %v, want American's", got)
	}
	// A carrier whose flights name no cabins and whose types the fleet
	// has keeps the fleet of its kind.
	if groundFleet("EK", byKind.flights[:1]) != kind {
		t.Errorf("a carrier with only types of the fleet got a fleet of its own")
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
