package equipment

import (
	"fmt"
	"testing"
)

// The time of a leg, with figures worked by hand. The route is 1.05 of
// the great circle, and a leg has 16 minutes on the ground at the least.
//
// The minutes in the air are whole minutes and no less.
//
//   - The ATR 72 flies 510 km an hour. LTN to BFS is 496 km: 496 x 1.05 /
//     510 x 60 = 61.3 minutes in the air, and 62 + 16 = 78 at the least.
//     The compiler had 66 minutes for that leg until 1 January 2027: 496 /
//     820 x 60 + 30. The schedule has 78 + 14 = 92.
//   - The E75 flies 800. ORD to MSP is 540 km: 42.5 minutes in the air,
//     59 at the least, and 73 in the schedule. DEN to MSP is 1,090 km:
//     85.8 in the air, 102 at the least, and 126 in the schedule.
//   - The A320 flies 829. 400 km: 30.4 in the air, 47 at the least, 61 in
//     the schedule. 2,000 km: 152.0 in the air, 168 at the least, 192 in
//     the schedule.
//   - The 787-9 flies 903. 6,000 km: 418.6 in the air, 435 at the least,
//     459 in the schedule. The compiler had 479.
func TestTheTimeOfALeg(t *testing.T) {
	for _, c := range []struct {
		code                  string
		seats, km             int
		air                   string
		least, scheduled, old int
	}{
		{"AT7", 70, 496, "61.3", 78, 92, 66},
		{"E75", 76, 540, "42.5", 59, 73, 70},
		{"E75", 76, 1090, "85.8", 102, 126, 120},
		{"320", 150, 400, "30.4", 47, 61, 59},
		{"320", 150, 2000, "152.0", 168, 192, 186},
		{"789", 290, 6000, "418.6", 435, 459, 479},
	} {
		air := fmt.Sprintf("%.1f", AirMinutes(c.code, c.seats, c.km))
		if air != c.air || LeastBlock(c.code, c.seats, c.km) != c.least || ScheduledBlock(c.code, c.seats, c.km) != c.scheduled {
			t.Errorf("%s over %d km: %s minutes in the air, %d at the least and %d in the schedule; want %s, %d and %d", c.code, c.km, air,
				LeastBlock(c.code, c.seats, c.km), ScheduledBlock(c.code, c.seats, c.km), c.air, c.least, c.scheduled)
		}
	}
	if LeastBlock("320", 150, 0) != 0 || ScheduledBlock("320", 150, 0) != 0 || AirMinutes("320", 150, -5) != 0 {
		t.Error("a leg with no distance has a time")
	}
}

// A schedule is never under the least: for each type of the table of the
// speeds, for each body, and for 5 distances, the block of the schedule is
// the least block and 14 or 24 minutes.
func TestTheBlockOfAScheduleIsNotUnderTheLeast(t *testing.T) {
	types := []struct {
		code  string
		seats int
	}{{"AT7", 70}, {"320", 150}, {"321", 190}, {"789", 290}, {"77W", 350}, {"E75", 76}, {"", 50}, {"", 120}, {"", 300}}
	for _, ty := range types {
		if SpeedKMH(ty.code, ty.seats) <= 0 {
			t.Errorf("the type %q with %d seats has no speed", ty.code, ty.seats)
		}
		for _, km := range []int{150, 799, 800, 2500, 9000} {
			least, sched := LeastBlock(ty.code, ty.seats, km), ScheduledBlock(ty.code, ty.seats, km)
			want := 14
			if km >= 800 {
				want = 24
			}
			if least <= GroundMinutes || sched-least != want {
				t.Errorf("%q with %d seats over %d km: %d at the least and %d in the schedule, want %d minutes between them", ty.code, ty.seats, km, least, sched, want)
			}
		}
	}
}

// A schedule takes the block of a source that has one, and is never under
// the least. The 787-9 over 6,000 km has 435 minutes at the least. A table
// of the record that has 480 minutes for it gives 480. A table that has
// 70 minutes for the ATR 72 from LTN to BFS is under the least of 78: the
// block is 78. A table with no figure for the E75 leaves the allowance of
// the model: 59 + 14 = 73.
func TestTheBlockOfAScheduleFromASource(t *testing.T) {
	table := func(code string, seats, km int) (int, bool) {
		switch code {
		case "789":
			return 480, true
		case "AT7":
			return 70, true
		}
		return 0, false
	}
	for _, c := range []struct {
		code      string
		seats, km int
		want      int
	}{{"789", 290, 6000, 480}, {"AT7", 70, 496, 78}, {"E75", 76, 540, 73}} {
		if got := ScheduledBlockBy(c.code, c.seats, c.km, table); got != c.want {
			t.Errorf("%s over %d km with the table: %d minutes, want %d", c.code, c.km, got, c.want)
		}
	}
	if got := ScheduledBlockBy("789", 290, 0, table); got != 0 {
		t.Errorf("a leg with no distance has %d minutes from the table", got)
	}
	if ScheduledBlockBy("320", 150, 400, nil) != ScheduledBlock("320", 150, 400) {
		t.Error("with no source the block is not that of the model")
	}
}
