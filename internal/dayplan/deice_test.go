package dayplan

import (
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// iceWorld is runwayWorld with aircraft of 180 seats. RWY is at 50
// degrees north. Its runway gives 20 an hour, so its pads de-ice 10
// aircraft an hour: 1 each 6 minutes. An aircraft of 180 seats is 15
// minutes on the pad.
func iceWorld(at ...int) *world.Manifest {
	m := runwayWorld(at...)
	for i := range m.Flights {
		m.Flights[i].Seats = 180
	}
	return m
}

// snow is a system that brings snow to RWY from one minute to another and
// leaves the runway a share of its rate. A share of 1 leaves all of it.
func snow(from, to int, factor float64) []Cell {
	return []Cell{{Name: "RWYS", Lat: 50, Lon: 8, RadiusKM: 50, Start: from, End: to, Factor: factor, Airports: []string{"RWY"}, Kind: KindSnow}}
}

// A system that says its kind brings snow or does not. A system with no
// kind brings snow to an airport 35 degrees or more from the equator, in
// the 3 months of that airport's winter.
func TestWinterBringsSnowWhereTheDateAndTheLatitudeSay(t *testing.T) {
	day := func(month time.Month, d int) time.Time { return time.Date(2027, month, d, 0, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		kind string
		day  time.Time
		lat  float64
		want bool
	}{
		{KindSnow, day(time.July, 15), 0, true},
		{KindFreezingRain, day(time.July, 15), 0, true},
		{"rain", day(time.January, 15), 60, false},
		{"thunderstorm", day(time.January, 15), 60, false},
		{"", day(time.January, 15), 35, true},
		{"", day(time.January, 15), 34.9, false},
		{"", day(time.January, 15), -40, false},
		{"", day(time.July, 15), -40, true},
		{"", day(time.July, 15), -35, true},
		{"", day(time.July, 15), -34.9, false},
		{"", day(time.July, 15), 40, false},
		{"", day(time.November, 30), 50, false},
		{"", day(time.December, 1), 50, true},
		{"", day(time.February, 28), 50, true},
		{"", day(time.March, 1), 50, false},
		{"", day(time.May, 31), -50, false},
		{"", day(time.June, 1), -50, true},
		{"", day(time.August, 31), -50, true},
		{"", day(time.September, 1), -50, false},
	} {
		if got := Freezing(c.kind, c.day, c.lat); got != c.want {
			t.Errorf("a system of kind %q on %s at %v degrees: %v, want %v", c.kind, c.day.Format("2 January"), c.lat, got, c.want)
		}
	}
	// The day's plan has the rule. A system with no kind over RWY, at 50
	// degrees north, de-ices on 15 January and not on 26 November. A
	// system that says rain does not in January.
	m := iceWorld(600)
	cell := snow(600, 720, 1)
	cell[0].Kind = ""
	if a := fates(BuildWith(m, day(time.January, 15), calm, Options{Weather: cell}), m)["1"]; a.DeIce != 15 || a.DeIced != 1 {
		t.Errorf("a system with no kind over RWY in January brings snow: %+v", a)
	}
	if a := fates(BuildWith(m, testDay, calm, Options{Weather: cell}), m)["1"]; a.DeIce != 0 || a.DeIced != 0 {
		t.Errorf("a system with no kind over RWY in November brings none: %+v", a)
	}
	cell[0].Kind = "rain"
	if a := fates(BuildWith(m, day(time.January, 15), calm, Options{Weather: cell}), m)["1"]; a.DeIce != 0 {
		t.Errorf("a system of rain brings no snow: %+v", a)
	}
	// An airport at 30 degrees has no snow in January under a system with
	// no kind.
	cell[0].Kind = ""
	m.Airports[0].Lat = 30
	if a := fates(BuildWith(m, day(time.January, 15), calm, Options{Weather: cell}), m)["1"]; a.DeIce != 0 {
		t.Errorf("RWY at 30 degrees north has no snow: %+v", a)
	}
}

// The de-icing of an aircraft takes 10, 15 or 25 minutes, by its seats.
func TestTheSizeOfAnAircraftGivesItsDeIcingTime(t *testing.T) {
	for seats, want := range map[int]int{0: 10, 70: 10, 99: 10, 100: 15, 180: 15, 249: 15, 250: 25, 400: 25} {
		if got := DeIceTime(seats); got != want {
			t.Errorf("an aircraft of %d seats: %d minutes, want %d", seats, got, want)
		}
	}
}

// A departure in snow asks for a pad, and the pads take 1 aircraft each 6
// minutes. The minutes are a delay of the departure.
//
// Snow falls at RWY from 1000 to 1200 and leaves the runway its rate. UA4
// leaves at 0950, before the snow, and is not de-iced. UA1, UA2 and UA3
// are ready at 1000, with 70, 180 and 300 seats. UA1 has a pad at once
// and is off it at 1010. UA2 waits 6 minutes and is 15 on the pad: 21
// minutes. UA3 waits 12 and is 25 on the pad: 37 minutes. Each then asks
// for the runway 11 minutes later, and none waits. The schedule has the 3
// wait 0, 3 and 6 minutes for the runway, which they make up: they land
// 10, 18 and 31 minutes late.
//
// UA6 is ready at 1159 and is de-iced for 15 minutes. UA5 is ready at
// 1200, when the snow has gone, and is not.
func TestADepartureIsDeIcedInSnow(t *testing.T) {
	m := iceWorld(600, 600, 600, 590, 720, 719)
	m.Flights[0].Seats, m.Flights[2].Seats = 70, 300
	p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 720, 1)})
	got := fates(p, m)
	for n, want := range map[string][5]int{
		"1": {10, 1, 0, 10, 10}, "2": {21, 1, -3, 21, 18}, "3": {37, 1, -6, 37, 31},
		"4": {0, 0, 0, 0, 0}, "6": {15, 1, 0, 15, 15},
	} {
		if a := got[n]; a.DeIce != want[0] || a.DeIced != want[1] || a.Queue != want[2] || a.DepDelay != want[3] || a.ArrDelay != want[4] || a.Hold != 0 {
			t.Errorf("UA%s: de-icing %d minutes %d times, queue %d, delay %d out and %d in: %+v", n, want[0], want[1], want[2], want[3], want[4], a)
		}
	}
	if a := got["5"]; a.DeIce != 0 || a.DeIced != 0 || a.DepDelay != 0 || a.ArrDelay != 0 {
		t.Errorf("UA5 is ready when the snow has gone: %+v", a)
	}
	if _, _, sum := p.Picture(); sum.DeIced != 4 || sum.DeIceMin != 83 {
		t.Errorf("4 flights are de-iced in 83 minutes: %+v", sum)
	}
	for at, want := range map[int]bool{599: false, 600: true, 719: true, 720: false} {
		if on, rate := p.DeIcing("RWY", at); on != want || rate != 10 {
			t.Errorf("de-icing at RWY at minute %d: %v at %v an hour, want %v at 10", at, on, rate, want)
		}
	}
	if on, _ := p.DeIcing("OUT", 650); on {
		t.Errorf("no snow falls at OUT")
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)
	// A flight that is cancelled has no de-icing in the day's count.
	p.Update(m.Flights[2], cancelByOperations)
	if _, _, sum := p.Picture(); sum.DeIced != 3 || sum.DeIceMin != 46 {
		t.Errorf("UA3 is cancelled: 3 flights are de-iced in 46 minutes: %+v", sum)
	}
	// A flight with no aircraft named is de-iced in the same way.
	bare := iceWorld(600, 600, 600, 590, 720, 719)
	bare.Flights[0].Seats, bare.Flights[2].Seats = 70, 300
	bare.Flights[1].Tail = ""
	if a := fates(BuildWith(bare, testDay, calm, Options{Weather: snow(600, 720, 1)}), bare)["2"]; a.DeIce != 21 || a.DepDelay != 21 || a.ArrDelay != 18 {
		t.Errorf("UA2 with no aircraft named is de-iced in 21 minutes: %+v", a)
	}
	// With no airports, no flight is de-iced.
	off := BuildWith(m, testDay, calm, Options{Weather: snow(600, 720, 1), NoAirports: true})
	if a := fates(off, m)["3"]; a.DeIce != 0 || a.DepDelay != 0 {
		t.Errorf("with no airports UA3 is not de-iced: %+v", a)
	}
	if on, _ := off.DeIcing("RWY", 650); on {
		t.Errorf("with no airports, de-icing is not in force")
	}
}

// An aircraft that would take off more than 45 minutes after its de-icing
// is de-iced again.
//
// 6 flights of 180 seats are ready at 1000. Snow falls to 1500 and leaves
// the runway a tenth of its rate: 1 take-off each 30 minutes. The pads
// take the 6 at 1000, 1006 and so on, and they are off the pads at 1015,
// 1021, 1027, 1033, 1039 and 1045. Each asks for the runway 11 minutes
// later. The schedule has them wait 0, 3, 6, 9, 12 and 15 minutes, a mean
// of 8: RWY is 6 minutes from the gate to the runway with no wait.
//
//	1015  UA1 asks for 1026 and takes off then. The runway is free at 1056.
//	1021  UA2 asks for 1032 and waits 24 minutes: 30 from the pad. It takes
//	      the runway at 1056.
//	1027  UA3 asks for 1038, and the runway is free at 1126: 48 minutes, 54
//	      from the pad. It waits to 1112 and goes back to the pads.
//	1033  UA4 asks for 1044: 42 minutes, 48 from the pad. Back at 1118.
//	1039  UA5 asks for 1050: 36 minutes, 42 from the pad. It takes 1126.
//	1045  UA6 asks for 1056, and the runway is free at 1156: 60 minutes.
//	      Back at 1130.
//	1112  UA3 has a pad at once, and is off it at 1127.
//	1118  UA4 is off the pad at 1133.
//	1127  UA3 asks for 1138 and waits 18 minutes for 1156.
//	1130  UA6 is off the pad at 1145.
//	1133  UA4 asks for 1144, and the runway is free at 1226: 42 minutes.
//	      Back at 1218.
//	1145  UA6 asks for 1156 and waits 30 minutes for 1226.
//	1218  UA4 is off the pad at 1233, asks for 1244 and waits 12 minutes
//	      for 1256.
//
// The de-icing of a flight is the minutes from the time that it was ready
// to the time that it is off the pads for the last time. Its wait for the
// runway is its last one, less the wait that its schedule has.
func TestAnAircraftIsDeIcedAgainAfterItsHoldoverTime(t *testing.T) {
	m := iceWorld(600, 600, 600, 600, 600, 600)
	p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.1)})
	got := fates(p, m)
	for n, want := range map[string][5]int{
		"1": {15, 1, 0, 15, 15}, "2": {21, 1, 21, 21, 42}, "3": {87, 2, 12, 87, 99},
		"4": {153, 3, 3, 153, 156}, "5": {39, 1, 24, 39, 63}, "6": {105, 2, 15, 105, 120},
	} {
		if a := got[n]; a.DeIce != want[0] || a.DeIced != want[1] || a.Queue != want[2] || a.DepDelay != want[3] || a.ArrDelay != want[4] || a.Hold != 0 {
			t.Errorf("UA%s: de-icing %d minutes %d times, queue %d, delay %d out and %d in: %+v", n, want[0], want[1], want[2], want[3], want[4], a)
		}
	}
	if _, _, sum := p.Picture(); sum.DeIced != 6 || sum.DeIceMin != 420 || sum.Queued != 5 || sum.QueueMin != 75 {
		t.Errorf("6 flights are de-iced in 420 minutes, and 5 wait 75 minutes for the runway: %+v", sum)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)
	// A plan that is saved and put back has the de-icing, and its airports
	// worked again change nothing.
	st := p.Snapshot(m)
	fresh := BuildWith(m, testDay, calm, Options{Calm: true})
	if err := fresh.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	if changed := fresh.Surface(m, 0); len(changed) != 0 {
		t.Errorf("the airports of the plan put back changed %v", changed)
	}
	for n, a := range fates(fresh, m) {
		if a != got[n] {
			t.Errorf("UA%s is %+v after the restart, and was %+v", n, a, got[n])
		}
	}
	if _, _, sum := fresh.Picture(); sum.DeIced != 6 || sum.DeIceMin != 420 {
		t.Errorf("the plan put back has 6 flights de-iced in 420 minutes: %+v", sum)
	}
}

// An aircraft is de-iced no more than 3 times. It then takes off after
// the wait that it has.
//
// 5 flights of 180 seats are ready at 1000, and the snow leaves the runway
// a twentieth of its rate: 1 take-off an hour. They are off the pads at
// 1015, 1021, 1027, 1033 and 1039. The schedule's waits are 0, 3, 6, 9
// and 12 minutes, a mean of 6: RWY is 6 minutes from the gate to the
// runway.
//
//	1015  UA1 takes off at 1026. The runway is free at 1126.
//	1021  UA2 asks for 1032: 54 minutes. Back at the pads at 1106.
//	1027  UA3 asks for 1038: 48 minutes. Back at 1112.
//	1033  UA4 asks for 1044: 42 minutes, 48 from the pad. Back at 1118.
//	1039  UA5 asks for 1050: 36 minutes, 42 from the pad. It takes 1126.
//	1121  UA2 is off the pad and asks for 1132. The runway is free at
//	      1226: 54 minutes. Back at 1206.
//	1127  UA3 asks for 1138: 48 minutes. Back at 1212.
//	1133  UA4 asks for 1144: 42 minutes. Back at 1218.
//	1221  UA2 is off the pad for the third time, asks for 1232 and takes
//	      off then. The runway is free at 1332.
//	1227  UA3 is off the pad for the third time and asks for 1238: 54
//	      minutes. It is not de-iced again, and takes off at 1332.
//	1233  UA4 is off the pad for the third time and asks for 1244. The
//	      runway is free at 1432: 108 minutes. The tower holds it 48
//	      minutes at its gate, and it waits 60 in the queue.
func TestAnAircraftIsDeIcedNoMoreThan3Times(t *testing.T) {
	m := iceWorld(600, 600, 600, 600, 600)
	p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.05)})
	got := fates(p, m)
	for n, want := range map[string][6]int{
		"1": {15, 1, 0, 0, 15, 15}, "2": {141, 3, -3, 0, 141, 138}, "3": {147, 3, 48, 0, 147, 195},
		"4": {153, 3, 51, 48, 201, 252}, "5": {39, 1, 24, 0, 39, 63},
	} {
		if a := got[n]; a.DeIce != want[0] || a.DeIced != want[1] || a.Queue != want[2] || a.Hold != want[3] || a.DepDelay != want[4] || a.ArrDelay != want[5] {
			t.Errorf("UA%s: de-icing %d minutes %d times, queue %d, hold %d, delay %d out and %d in: %+v", n, want[0], want[1], want[2], want[3], want[4], want[5], a)
		}
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)
}

// An aircraft keeps its gate until its de-icing is done, and an arrival
// waits for that gate.
//
// The world is the world of the gates. UA12 is 55 minutes late and UA22
// is 40 minutes late. On a day with no snow UA12 leaves at 1135, and UA31
// has its gate at 1140. Snow then falls at the hub from 1130. UA12 is
// ready at 1135 and is de-iced to 1150: UA31 waits 10 minutes for its
// gate. UA32 is ready at 1210, 10 minutes late for its aircraft, with
// UA22: UA22 has the pad first, and UA32 waits 6 minutes and is 15 on the
// pad. UA42 is de-iced at its time.
func TestAnAircraftKeepsItsGateUntilItsDeIcingIsDone(t *testing.T) {
	m := gateWorld()
	late := delays(map[string][2]int{"0012": {55, 55}, "0022": {40, 40}})
	if a := fates(BuildWith(m, testDay, late, Options{Calm: true}), m)["31"]; a.GateWait != 0 {
		t.Fatalf("with no snow UA31 has a gate at once: %+v", a)
	}
	cell := []Cell{{Name: "HUBS", Start: 690, End: 900, Factor: 1, Airports: []string{"HUB"}, Kind: KindSnow}}
	p := BuildWith(m, testDay, late, Options{Weather: cell})
	got := fates(p, m)
	if a := got["12"]; a.DeIce != 15 || a.DepDelay != 70 || a.ArrDelay != 70 {
		t.Errorf("UA12 is ready at 1135 and de-iced to 1150: %+v", a)
	}
	if a := got["31"]; a.GateWait != 10 || a.ArrDelay != 10 {
		t.Errorf("UA31 waits 10 minutes for the gate of N1: %+v", a)
	}
	if a := got["22"]; a.DeIce != 15 || a.DepDelay != 55 {
		t.Errorf("UA22 is de-iced from 1210 to 1225: %+v", a)
	}
	if a := got["32"]; a.LateAircraft != 10 || a.DeIce != 21 || a.DepDelay != 31 || a.ArrDelay != 31 {
		t.Errorf("UA32 waits 10 minutes for its aircraft and is de-iced in 21: %+v", a)
	}
	if a := got["42"]; a.DeIce != 15 || a.DepDelay != 15 {
		t.Errorf("UA42 is de-iced at its time: %+v", a)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)
}

// A flight that is ready keeps the de-icing that it has, and snow that
// comes in the day de-ices the flights that are ready after it comes.
//
// The 3 flights of 1000 are de-iced in 10, 21 and 37 minutes, as in the
// first test. At 1000 a seat cancels UA1. UA2 and UA3 have asked for
// their pads, and keep their 21 and 37 minutes. When the seat cancels UA1
// at 0959, UA2 has the first pad and UA3 the second: 15 and 31 minutes.
//
// UA4 is ready at 1003. With UA1 it has the fourth pad, at 1018, and is
// de-iced in 30 minutes. With no UA1 it has the third, at 1012, and is
// de-iced in 24: the pads are taken for the 2 flights that keep their
// de-icing.
func TestAFlightThatIsReadyKeepsItsDeIcing(t *testing.T) {
	for now, want := range map[int][2]int{600: {21, 37}, 599: {15, 31}} {
		m := iceWorld(600, 600, 600, 603)
		m.Flights[0].Seats, m.Flights[2].Seats = 70, 300
		p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 720, 1)})
		if a := fates(p, m)["4"]; a.DeIce != 30 {
			t.Fatalf("UA4 has the fourth pad and is de-iced in 30 minutes: %+v", a)
		}
		p.Update(m.Flights[0], cancelByOperations)
		p.Replan(m, "UA", "N1", now)
		p.Surface(m, now)
		got := fates(p, m)
		if a, b := got["2"], got["3"]; a.DeIce != want[0] || a.DepDelay != want[0] || b.DeIce != want[1] || b.DepDelay != want[1] {
			t.Errorf("UA1 is cancelled at %d: UA2 and UA3 are de-iced in %d and %d minutes: %+v, %+v", now, want[0], want[1], a, b)
		}
		if a := got["4"]; a.DeIce != 24 || a.DepDelay != 24 {
			t.Errorf("UA1 is cancelled at %d: UA4 has the third pad and is de-iced in 24 minutes: %+v", now, a)
		}
		unchanged(t, p, m, now)
	}
	// A flight that is put back has none of the de-icing that it had. UA3
	// was de-iced in 37 minutes, to 1037, and a seat cancels it. At 0920 it
	// is put back with 60 minutes of notice. It would leave at 1000 with no
	// de-icing, and that is too soon: with the 37 minutes it would not be.
	back := iceWorld(600, 600, 600)
	back.Flights[0].Seats, back.Flights[2].Seats = 70, 300
	q := BuildWith(back, testDay, calm, Options{Weather: snow(600, 720, 1)})
	q.Update(back.Flights[2], cancelByOperations)
	if _, err := q.Reinstate(back, back.Flights[2], 0, 560, 60); err == nil {
		t.Errorf("UA3 is put back at 0920 with 60 minutes of notice, and it leaves at 1000")
	}
	// Snow that comes at 1001 does not de-ice the 3 flights that were
	// ready at 1000, and they take no pad. UA4 is ready at 1002 and has a
	// pad at once: it is de-iced in 15 minutes.
	m := iceWorld(600, 600, 600, 602)
	p := BuildWith(m, testDay, calm, Options{Calm: true})
	p.Inject(m, snow(590, 720, 1), nil, 601)
	got := fates(p, m)
	for _, n := range []string{"1", "2", "3"} {
		if a := got[n]; a.DeIce != 0 || a.DeIced != 0 || a.DepDelay != 0 {
			t.Errorf("UA%s was ready before the snow came: %+v", n, a)
		}
	}
	if a := got["4"]; a.DeIce != 15 || a.DeIced != 1 || a.DepDelay != 15 {
		t.Errorf("UA4 is ready at 1002 and is de-iced in 15 minutes: %+v", a)
	}
	unchanged(t, p, m, 601)
}

// An aircraft that takes off 45 minutes after its de-icing is not de-iced
// again, and one that would take off after 46 minutes is.
//
// 7 flights are ready at 1000, 1000, 1000, 1009, 1012, 1015 and 1018. UA6
// has 70 seats and the others 180. The schedule has the 3 of 1000 wait 0,
// 3 and 6 minutes for the runway and the others none: a mean of 1 minute,
// so RWY is 10 minutes from the gate to the runway. The snow leaves the
// runway a quarter of its rate: 1 take-off each 12 minutes.
//
// The pads take the 7 at 1000, 1006, and so on to 1036. They are off the
// pads at 1015, 1021, 1027, 1033, 1039, 1040 and 1051, and ask for the
// runway for 1026, 1032, 1038, 1044, 1050, 1051 and 1102. The runway
// gives 1026, 1038, 1050, 1102, 1114 and 1126 to the first 6. UA6 waits
// 35 minutes, and takes off 45 minutes after it left the pad. UA7 would
// have 1138: 36 minutes, and 46 from the pad. It goes back to the pads at
// 1136, is off them at 1151, and takes off at 1202 with no wait.
func TestAnAircraftTakesOffAtItsHoldoverTime(t *testing.T) {
	m := iceWorld(600, 600, 600, 609, 612, 615, 618)
	m.Flights[5].Seats = 70
	p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 0.25)})
	got := fates(p, m)
	if a := got["6"]; a.DeIce != 25 || a.DeIced != 1 || a.Queue != 35 || a.DepDelay != 25 || a.ArrDelay != 60 {
		t.Errorf("UA6 takes off 45 minutes after its de-icing: %+v", a)
	}
	if a := got["7"]; a.DeIce != 93 || a.DeIced != 2 || a.Queue != 0 || a.DepDelay != 93 || a.ArrDelay != 93 {
		t.Errorf("UA7 is de-iced again: %+v", a)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)
}

// The pads of an airport de-ice half as many aircraft an hour as its
// runway gives take-offs in its normal hour.
//
// 30 flights leave RWY 2 minutes apart from 1000, so the runway gives 30
// an hour and the pads 15: 1 aircraft each 4 minutes. The flights ask
// each 2 minutes. The first has a pad at once, and each flight after it
// waits 2 minutes more than the flight before. UA5 waits 8 minutes and is
// 15 on the pad, and UA30 waits 58. They ask for the runway 4 minutes
// apart, and none waits for it.
func TestThePadsHaveHalfTheRateOfTheRunway(t *testing.T) {
	var apart []int
	for i := 0; i < 30; i++ {
		apart = append(apart, 600+2*i)
	}
	m := iceWorld(apart...)
	p := BuildWith(m, testDay, calm, Options{Weather: snow(600, 900, 1)})
	if on, rate := p.DeIcing("RWY", 600); !on || rate != 15 {
		t.Errorf("the pads of RWY de-ice 15 aircraft an hour: %v, %v", on, rate)
	}
	got := fates(p, m)
	for n, want := range map[string]int{"1": 15, "5": 23, "30": 73} {
		if a := got[n]; a.DeIce != want || a.DeIced != 1 || a.Queue != 0 || a.DepDelay != want || a.ArrDelay != want {
			t.Errorf("UA%s is de-iced in %d minutes: %+v", n, want, a)
		}
	}
}

// The airports begin again when a leg that is at the pads has another
// time.
//
// The world is the world of the crews, with UA11 from Milwaukee at 0915
// and 156 minutes late, as in the test of the leg that has another time.
// Snow falls at Chicago from 1100 to 1400, and the aircraft have no seats
// in the schedule: each is 10 minutes on the pad. ZZ3 leaves Chicago at
// 1146.
//
// Before the airports are worked, the crew of UA11 would be 91 minutes
// late for UA22, and the crew of N2 keeps N2. The airports have UA22 ask
// for a pad at 1145, and ZZ3 at 1146: ZZ3 waits 5 minutes behind it. They
// then work UA11 at 1151. It lands at 1233, its crew is 88 minutes late,
// and UA22 waits for it to 1313. UA22 was at the pads at another time,
// and the airports begin again. ZZ3 then has a pad at once.
//
// When the airports cannot begin again, they go on: UA22 asks for a pad
// at 1313, and ZZ3 keeps the wait that it had behind it.
func TestTheAirportsBeginAgainWhenALegAtThePadsHasAnotherTime(t *testing.T) {
	world11 := func() *world.Manifest {
		m := crewWorld("DEN")
		m.Carriers = append(m.Carriers, world.Carrier{Designator: "ZZ", Hub: "MKE"})
		other := func(n, from, to string, dep int, tail string) world.Flight {
			return world.Flight{Carrier: "ZZ", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Tail: tail, Equipment: "320"}
		}
		m.Flights[0].From, m.Flights[0].DepMin, m.Flights[0].BlockMin = "MKE", 9*60+15, 45
		m.Flights = append([]world.Flight{other("0001", "MKE", "MSP", 9*60+15, "Z1")}, m.Flights...)
		m.Flights = append(m.Flights, other("0003", "ORD", "MSP", 11*60+46, "Z3"))
		return m
	}
	cell := []Cell{{Name: "ORDS", Start: 660, End: 840, Factor: 1, Airports: []string{"ORD"}, Kind: KindSnow}}
	late := delays(map[string][2]int{"0011": {156, 156}})
	m := world11()
	p := BuildWith(m, testDay, late, Options{Weather: cell})
	got := fates(p, m)
	if a := got["11"]; a.Queue != -3 || a.DepDelay != 156 || a.ArrDelay != 153 {
		t.Fatalf("UA11 waits 3 minutes less than its schedule has, and lands 153 minutes late: %+v", a)
	}
	if a := got["22"]; a.Kept != "" || a.LateCrew != 88 || a.DeIce != 10 || a.DepDelay != 98 || a.ArrDelay != 98 {
		t.Errorf("UA22 waits 88 minutes for its crew and is de-iced in 10: %+v", a)
	}
	if a := got["3"]; a.DeIce != 10 || a.DepDelay != 10 {
		t.Errorf("ZZ3 has a pad at once: %+v", a)
	}
	if again, gaveUp := p.SurfacePasses(); again != 1 || gaveUp != 0 {
		t.Errorf("the airports began again %d times and gave up %d times, want 1 and 0", again, gaveUp)
	}
	unchanged(t, p, m, -1)

	defer func(n int) { maxPasses = n }(maxPasses)
	maxPasses = 0
	m = world11()
	p = BuildWith(m, testDay, late, Options{Weather: cell})
	got = fates(p, m)
	if a := got["22"]; a.Kept != "" || a.LateCrew != 88 || a.DeIce != 10 || a.DepDelay != 98 {
		t.Errorf("UA22 asks for a pad at 1313 and is de-iced in 10 minutes: %+v", a)
	}
	if a := got["3"]; a.DeIce != 15 {
		t.Errorf("ZZ3 keeps its wait of 5 minutes for a pad: %+v", a)
	}
	if again, gaveUp := p.SurfacePasses(); again != 0 || gaveUp != 1 {
		t.Errorf("the airports began again %d times and gave up %d times, want 0 and 1", again, gaveUp)
	}
}
