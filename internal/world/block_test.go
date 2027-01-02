package world

import (
	"testing"

	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/refdata"
)

// The block time of a type over a distance, by the table of the block
// times (internal/refdata/data/block-times.csv), which has the flown
// figure, and the table of the allowance of a schedule
// (block-allowance.csv), which has 4.1, 4.8, 5.4, 5.4, 7.3 and 8.4
// minutes for the bands from 0, 500, 1,000, 1,500, 2,500 and 4,000 km.
//
// An Airbus A320 has 42.5 minutes and 808 km an hour: 1,000 km are 42.5
// + 74.3 = 116.8, which is 117 minutes flown. The allowance of 1,000 km
// is 5: the schedule has 122. Its least block is 92.
//
// An ATR 72 has 24.1 minutes and 453 km an hour: the 496 km from London
// Luton to Belfast are 24.1 + 65.7 = 89.8, which is 90 minutes flown,
// and 94 with the 4 minutes of a leg of less than 500 km. The least
// block of the type there is 78, and the schedule had 66.
//
// A Boeing 777-300ER has 56.9 minutes and 886 km an hour: 10,000 km are
// 56.9 + 677.2 = 734 minutes flown and 742 in the schedule, where the
// least block is 723 and the schedule had 772.
//
// An Airbus A380 is not in the T-100 table. Its line is of the flown
// flights: 50.5 minutes and 926 km an hour in the air, and the 35.2
// minutes on the ground of a wide-body of the T-100 table. 5,500 km are
// 85.7 + 356.4 = 442 minutes flown and 450 in the schedule. With the 16
// minutes of a small airport the table had 66.5, and the leg 423. The
// ATR 72 is a turboprop and keeps 16 minutes on the ground: its 24.1
// are 8.1 in the air and 16.
//
// A Dash 8-300 has 42.2 minutes and 862 km an hour in the table, from
// short legs. Over 1,500 km that is 147 minutes flown and 152 with the
// allowance, and the least block of a turboprop is 202: the block of
// the schedule is 202.
//
// A type that the table does not have has no figure. With 180 seats it
// is taken for a narrow-body: 1,000 km have the least block of 92 and
// the allowance of the model, 24, which is 116.
//
// The figures were 117, 90, 734, 442, 202 and 116 until 1 January 2027,
// when the scheduled block was the flown figure with no allowance.
func TestTheBlockTimeOfATypeIsFromTheTable(t *testing.T) {
	for _, c := range []struct {
		code      string
		seats, km int
		want      int
	}{{"320", 180, 1000, 122}, {"AT7", 70, 496, 94}, {"77W", 360, 10000, 742}, {"388", 500, 5500, 450}, {"DH3", 50, 1500, 202}, {"ZZZ", 180, 1000, 116}} {
		if got := ScheduledBlock(c.code, c.seats, float64(c.km)); got != c.want {
			t.Errorf("%s over %d km: a block of %d minutes, want %d", c.code, c.km, got, c.want)
		}
		if least := equipment.LeastBlock(c.code, c.seats, c.km); ScheduledBlock(c.code, c.seats, float64(c.km)) < least {
			t.Errorf("%s over %d km is under the least block of %d", c.code, c.km, least)
		}
	}
	for _, c := range []struct {
		code      string
		seats, km int
		want      int
	}{{"320", 180, 1000, 117}, {"AT7", 70, 496, 90}, {"77W", 360, 10000, 734}, {"388", 500, 5500, 442}} {
		if got, ok := TableBlock(c.code, c.seats, c.km); !ok || got != c.want {
			t.Errorf("%s over %d km: the table has %d minutes flown, want %d", c.code, c.km, got, c.want)
		}
	}
	if m, ok := TableBlock("ZZZ", 180, 1000); ok {
		t.Errorf("a type that the table does not have has %d minutes", m)
	}
	if m, ok := TableBlock("320", 180, 0); ok {
		t.Errorf("a leg of 0 km has %d minutes", m)
	}
	if m, ok := TableBlock("DH3", 50, 1500); !ok || m != 147 {
		t.Errorf("the table has %d minutes for the Dash 8-300 over 1,500 km, want 147", m)
	}
	for _, a := range refdata.AircraftTypes() {
		if _, kmh, ok := refdata.BlockTime(a.IATA); !ok || kmh < 300 || kmh > 1000 {
			t.Errorf("the table of the block times has %v km an hour for %s", kmh, a.IATA)
		}
	}
}

// The main type of a pair of a record has the most departures of the 2
// directions: 980 of the 737-800 and 480 of the A220-100. Of 2 types
// with the same count it is the first by code.
func TestTheMainTypeOfAPair(t *testing.T) {
	out := &segment{types: map[string]float64{"73H": 500, "221": 230}}
	back := &segment{types: map[string]float64{"73H": 480, "221": 250}}
	if got := mainType(out, back); got != "73H" {
		t.Errorf("the main type is %s, want 73H", got)
	}
	// The order of a map is not the same each time: 50 times.
	for i := 0; i < 50; i++ {
		if got := mainType(&segment{types: map[string]float64{"73H": 100, "320": 100}}, nil); got != "320" {
			t.Fatalf("of 2 types with the same count the main type is %s, want 320", got)
		}
	}
}

// No leg of a compiled schedule of the route file is under the least
// block of its type, by either clock, in 1 part in 20 of the world.
func TestNoLegOfTheScheduleIsUnderTheLeastBlock(t *testing.T) {
	m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Scale: 0.05})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range m.Flights {
		if least := equipment.LeastBlock(f.Equipment, f.Seats, f.KM); f.BlockMin < least || f.BlockMin != ScheduledBlock(f.Equipment, f.Seats, float64(f.KM)) {
			t.Fatalf("%s%s, a %s over %d km, has %d minutes: the least block is %d and the table has %d", f.Carrier, f.Number, f.Equipment, f.KM, f.BlockMin, least, ScheduledBlock(f.Equipment, f.Seats, float64(f.KM)))
		}
	}
}
