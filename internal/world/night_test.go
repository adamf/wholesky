package world

import (
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airport"
	"github.com/adamf/wholesky/internal/equipment"
)

// testNights is the night rules of the airports of the tests, with the
// taxi times that the hand-worked minutes of the tests have. The table of
// taxi times can have other figures for these airports.
func testNights(flights []Flight) *Nights {
	n := NewNights(nightAirports, flights)
	n.SetTaxi("FRA", 14, 9)
	n.SetTaxi("SNA", 11, 5)
	n.SetTaxi("SAN", 21, 9)
	n.SetTaxi("SYD", 11, 5)
	return n
}

// nightAirports is the airports of the tests. London Heathrow has no ban.
var nightAirports = []Airport{
	{IATA: "FRA", TZ: "Europe/Berlin"},
	{IATA: "HAM", TZ: "Europe/Berlin"},
	{IATA: "SNA", TZ: "America/Los_Angeles"},
	{IATA: "SAN", TZ: "America/Los_Angeles"},
	{IATA: "SYD", TZ: "Australia/Sydney"},
	{IATA: "LHR", TZ: "Europe/London"},
}

// Frankfurt has no take-off and no landing from 2300 to 0500. Its clock is
// UTC+1 in the winter and UTC+2 in the summer. With the room of 60
// minutes, the closed minutes of its clock are 2200 to 0500. They are 2100
// to 0400 UTC in the winter and 2000 to 0300 UTC in the summer: a minute
// from 2000 to 0400 UTC is closed on some date. Frankfurt's taxi times
// are 14 minutes out and 9 in.
func TestAMinuteIsClosedInTheHoursAndTheRoomUnderEachClock(t *testing.T) {
	n := testNights(nil)
	for _, c := range []struct {
		what     string
		from, to string
		dep, arr int
		closed   bool
	}{
		// A take-off is 14 minutes after the gate. 1945 and 14 is 1959.
		{"the last take-off before the room", "FRA", "LHR", 19*60 + 45, 21 * 60, false},
		{"a take-off at 2000 UTC, 2200 in the summer", "FRA", "LHR", 19*60 + 46, 21 * 60, true},
		{"a take-off at 0359 UTC, 0459 in the winter", "FRA", "LHR", 3*60 + 45, 5 * 60, true},
		{"a take-off at 0400 UTC, when the ban is over on each date", "FRA", "LHR", 3*60 + 46, 5 * 60, false},
		// A landing is 9 minutes before the gate. 2008 less 9 is 1959.
		{"the last landing before the room", "LHR", "FRA", 18 * 60, 20*60 + 8, false},
		{"a landing at 2000 UTC", "LHR", "FRA", 18 * 60, 20*60 + 9, true},
		{"a landing at 0359 UTC", "LHR", "FRA", 2 * 60, 4*60 + 8, true},
		{"a landing at 0400 UTC", "LHR", "FRA", 2 * 60, 4*60 + 9, false},
		// A minute of the next day is the same minute.
		{"a take-off at 2000 UTC of the next day", "FRA", "LHR", 24*60 + 19*60 + 46, 24*60 + 21*60, true},
		{"an airport with no rule, at night", "LHR", "LHR", 2 * 60, 3 * 60, false},
	} {
		if got := n.Closed(c.from, c.to, c.dep, c.arr); got != c.closed {
			t.Errorf("%s: closed %v, want %v", c.what, got, c.closed)
		}
	}
}

// Santa Ana has no take-off from 2200 to 0700 and no landing from 2300 to
// 0700, and both end at 0800 on a Sunday. The schedule takes the Sunday
// hour on each day. The clock is UTC-8 in the winter and UTC-7 in the
// summer. A take-off is closed from 2100 to 0800 of the clock: from 0400
// to 1600 UTC. A landing is closed from 2200 to 0800: from 0500 to 1600
// UTC. Santa Ana has the taxi times of a small airport: 11 minutes out
// and 5 in. San Diego has a ban on take-offs and none on landings.
func TestTheScheduleTakesTheSundayHourOfSantaAnaOnEachDay(t *testing.T) {
	n := testNights(nil)
	for _, c := range []struct {
		what     string
		from, to string
		dep, arr int
		closed   bool
	}{
		{"a take-off at 0359 UTC", "SNA", "LHR", 3*60 + 48, 14 * 60, false},
		{"a take-off at 0400 UTC, 2100 in the summer", "SNA", "LHR", 3*60 + 49, 14 * 60, true},
		{"a take-off at 1559 UTC, 0759 in the winter", "SNA", "LHR", 15*60 + 48, 26 * 60, true},
		{"a take-off at 1600 UTC, 0800 in the winter", "SNA", "LHR", 15*60 + 49, 26 * 60, false},
		{"a landing at 0459 UTC", "LHR", "SNA", 0, 5*60 + 4, false},
		{"a landing at 0500 UTC, 2200 in the summer", "LHR", "SNA", 0, 5*60 + 5, true},
		{"a landing at 1559 UTC", "LHR", "SNA", 0, 16*60 + 4, true},
		{"a landing at 1600 UTC", "LHR", "SNA", 0, 16*60 + 5, false},
		// San Diego: take-offs are closed from 2230 to 0630 of its clock,
		// 0530 to 1430 UTC, and its taxi time out is 21 minutes.
		{"a take-off at San Diego at 0529 UTC", "SAN", "LHR", 5*60 + 8, 16 * 60, false},
		{"a take-off at San Diego at 0530 UTC", "SAN", "LHR", 5*60 + 9, 16 * 60, true},
		{"a landing at San Diego in the night", "LHR", "SAN", 0, 10 * 60, false},
	} {
		if got := n.Closed(c.from, c.to, c.dep, c.arr); got != c.closed {
			t.Errorf("%s: closed %v, want %v", c.what, got, c.closed)
		}
	}
}

// A ban from 0200 to 0500 of a clock that is UTC all year does not cross
// midnight. With the room it closes the minutes from 0100 to 0459. A ban
// with its 2 times equal is no ban.
func TestABanThatDoesNotCrossMidnight(t *testing.T) {
	closed := closedMinutes(time.UTC, 2*60, 5*60, NightRoom)
	for minute, want := range map[int]bool{59: false, 60: true, 299: true, 300: false, 23 * 60: false} {
		if closed[minute] != want {
			t.Errorf("minute %d: closed %v, want %v", minute, closed[minute], want)
		}
	}
	if closedMinutes(time.UTC, 0, 0, NightRoom) != nil {
		t.Error("a ban from 0000 to 0000 closes minutes, and it is no ban")
	}
}

// A test can give an airport taxi times of its own. With 30 minutes out
// and 20 in at Frankfurt, a flight that leaves its gate at 1929 UTC takes
// off at 1959, and one that is at its gate at 2019 landed at 1959.
func TestTheTaxiTimesOfATest(t *testing.T) {
	n := NewNights(nightAirports, nil)
	n.SetTaxi("FRA", 30, 20)
	for _, c := range []struct {
		from, to string
		dep, arr int
		closed   bool
	}{
		{"FRA", "LHR", 19*60 + 29, 21 * 60, false}, {"FRA", "LHR", 19*60 + 30, 21 * 60, true},
		{"LHR", "FRA", 18 * 60, 20*60 + 19, false}, {"LHR", "FRA", 18 * 60, 20*60 + 20, true},
	} {
		if got := n.Closed(c.from, c.to, c.dep, c.arr); got != c.closed {
			t.Errorf("%s to %s, from the gate at %d and at the gate at %d: closed %v, want %v", c.from, c.to, c.dep, c.arr, got, c.closed)
		}
	}
}

// Hamburg has no taxi times of its own. With 206 departures a day it has
// the 14 minutes of a large airport, and with 205 the 11 minutes of a
// small one. Its take-offs are closed from 2000 UTC, as Frankfurt's are.
func TestTheTaxiTimeOfANightRuleFollowsTheAirportsDepartures(t *testing.T) {
	flights := make([]Flight, 206)
	for i := range flights {
		flights[i] = Flight{From: "HAM", To: "LHR"}
	}
	large := NewNights(nightAirports, flights)
	small := NewNights(nightAirports, flights[:205])
	for _, c := range []struct {
		n      *Nights
		dep    int
		closed bool
	}{
		{large, 19*60 + 45, false}, {large, 19*60 + 46, true},
		{small, 19*60 + 48, false}, {small, 19*60 + 49, true},
	} {
		if got := c.n.Closed("HAM", "LHR", c.dep, c.dep+90); got != c.closed {
			t.Errorf("a departure from the gate at %d: closed %v, want %v", c.dep, got, c.closed)
		}
	}
}

// A flight from Frankfurt that would leave its gate at 1946 UTC waits for
// 0346 UTC of the next day, when its take-off at 0400 is open: minute
// 1,666. A flight of 100 minutes to Frankfurt lands in the closed minutes
// when it leaves from 1829 to 0228 UTC, and the next open minute is 0229
// of the next day: minute 1,589.
func TestTheNextOpenMinuteOfAFlight(t *testing.T) {
	n := testNights(nil)
	for _, c := range []struct {
		from, to         string
		dep, block, want int
	}{
		{"FRA", "LHR", 19*60 + 46, 100, 24*60 + 3*60 + 46},
		{"FRA", "LHR", 10 * 60, 100, 10 * 60},
		{"LHR", "FRA", 18*60 + 28, 100, 18*60 + 28},
		{"LHR", "FRA", 18*60 + 29, 100, 24*60 + 2*60 + 29},
		// Santa Ana is closed to a take-off for 12 hours: a flight that
		// would leave its gate at 0349 UTC waits for 1549.
		{"SNA", "LHR", 3*60 + 49, 600, 15*60 + 49},
	} {
		got, ok := n.Next(c.from, c.to, c.dep, c.block)
		if got != c.want || !ok {
			t.Errorf("%s to %s from minute %d: next %d (%v), want %d", c.from, c.to, c.dep, got, ok, c.want)
		}
	}
	// A rule that closes each minute of the day leaves no minute, and the
	// flight keeps its time. No airport of the table has such a rule.
	var all [24 * 60]bool
	for i := range all {
		all[i] = true
	}
	shut := &Nights{off: map[string]*[24 * 60]bool{"XXX": &all}, on: map[string]*[24 * 60]bool{}, out: map[string]int{}, in: map[string]int{}}
	if got, ok := shut.Next("XXX", "LHR", 600, 100); ok || got != 600 {
		t.Errorf("an airport that is closed all day: next %d (%v), want 600 and false", got, ok)
	}
	var none *Nights
	if got, ok := none.Next("FRA", "LHR", 19*60+46, 100); !ok || got != 19*60+46 {
		t.Errorf("a schedule with no rules: next %d (%v)", got, ok)
	}
}

// The compiler draws another time for a rotation that a rule is in the
// way of. Each case is worked by hand from the closed minutes of the
// tests above. Sydney's take-offs and landings are closed from 2200 to
// 0600 of its clock, which is UTC+10 or UTC+11: from 1100 to 2000 UTC.
// Its taxi times are 11 minutes out and 5 in.
func TestTheCompilerDrawsARotationAgainForANightRule(t *testing.T) {
	n := testNights(nil)
	leg := func(from, to string, dep, block int) Flight {
		return Flight{From: from, To: to, DepMin: dep, ArrMin: dep + block, BlockMin: block}
	}
	t.Run("a rotation that is open stays", func(t *testing.T) {
		fl := []Flight{leg("LHR", "FRA", 600, 100), leg("FRA", "LHR", 750, 100)}
		moved, shut := planNights(fl, []rotation{{out: 0, back: 1, ground: 50, draw: 700}}, n)
		if moved != 0 || shut != 0 || fl[0].DepMin != 600 || fl[1].DepMin != 750 {
			t.Errorf("moved %d, shut %d, out at %d, back at %d", moved, shut, fl[0].DepMin, fl[1].DepMin)
		}
	})
	t.Run("the flight back is in the room: both legs open in the operating day", func(t *testing.T) {
		// The flight out lands in the closed minutes when it leaves at
		// 1109 or later. The flight back leaves 150 minutes after it, and
		// takes off in them when the flight out leaves at 1036 or later.
		// The rotation is open from 360 to 1035: 676 minutes. The draw 700
		// takes the minute at place 24, which is 384.
		fl := []Flight{leg("LHR", "FRA", 1100, 100), leg("FRA", "LHR", 1250, 100)}
		moved, shut := planNights(fl, []rotation{{out: 0, back: 1, ground: 50, draw: 700}}, n)
		if moved != 1 || shut != 0 {
			t.Errorf("moved %d, shut %d, want 1 and 0", moved, shut)
		}
		if fl[0].DepMin != 384 || fl[0].ArrMin != 484 || fl[1].DepMin != 534 || fl[1].ArrMin != 634 {
			t.Errorf("out %d to %d, back %d to %d; want 384 to 484 and 534 to 634", fl[0].DepMin, fl[0].ArrMin, fl[1].DepMin, fl[1].ArrMin)
		}
	})
	t.Run("no minute has both legs open: the aircraft waits at the other airport", func(t *testing.T) {
		// The flight out of 305 minutes lands at Sydney in the closed
		// minutes when it leaves from 360 to 899, and is open from 900 to
		// 1319: 420 minutes. The flight back leaves 900 minutes after the
		// landing, and its take-off is then in the closed minutes of the
		// next day for each of those 420. The draw 1000 takes the minute at
		// place 160: 1060. The flight out is at its gate at 1365. The
		// flight back would leave at 2265 and take off at 2276, which is
		// 1356 UTC of the next day. Take-offs open at 2000 UTC, minute
		// 2640, so the flight would leave its gate at 2629. That is after
		// the day ends, and the flight back of each day leaves at 1189.
		fl := []Flight{leg("LHR", "SYD", 600, 305), leg("SYD", "LHR", 1805, 305)}
		moved, shut := planNights(fl, []rotation{{out: 0, back: 1, ground: 900, draw: 1000}}, n)
		if moved != 1 || shut != 0 {
			t.Errorf("moved %d, shut %d, want 1 and 0", moved, shut)
		}
		if fl[0].DepMin != 1060 || fl[0].ArrMin != 1365 || fl[1].DepMin != 1189 || fl[1].ArrMin != 1494 {
			t.Errorf("out %d to %d, back %d to %d; want 1060 to 1365 and 1189 to 1494", fl[0].DepMin, fl[0].ArrMin, fl[1].DepMin, fl[1].ArrMin)
		}
	})
	t.Run("no minute of the operating day is open: a minute of the whole day", func(t *testing.T) {
		// A take-off at Santa Ana is closed for a flight that leaves its
		// gate from 229 to 948. A flight of 1,200 minutes lands at Sydney
		// in the closed minutes when it leaves from 905 to 1444, and from
		// 0 to 4. The open minutes of the day are 5 to 228: 224 minutes.
		// The draw 300 takes the minute at place 76: 81.
		fl := []Flight{leg("SNA", "SYD", 700, 1200)}
		moved, shut := planNights(fl, []rotation{{out: 0, back: -1, draw: 300}}, n)
		if moved != 1 || shut != 0 || fl[0].DepMin != 81 || fl[0].ArrMin != 1281 {
			t.Errorf("moved %d, shut %d, out %d to %d; want 1, 0, 81 to 1281", moved, shut, fl[0].DepMin, fl[0].ArrMin)
		}
	})
	t.Run("no minute is open to a flight: it stays, and is counted", func(t *testing.T) {
		var all [24 * 60]bool
		for i := range all {
			all[i] = true
		}
		shutAll := &Nights{off: map[string]*[24 * 60]bool{"XXX": &all}, on: map[string]*[24 * 60]bool{}, out: map[string]int{}, in: map[string]int{}}
		fl := []Flight{leg("XXX", "LHR", 700, 100), leg("LHR", "XXX", 850, 100), leg("LHR", "XXX", 500, 100), leg("XXX", "LHR", 650, 100)}
		moved, shut := planNights(fl, []rotation{{out: 0, back: 1, ground: 50, draw: 7}, {out: 2, back: 3, ground: 50, draw: 7}}, shutAll)
		// The first rotation has no open minute for its flight out: 2
		// flights. The second has its flight out open at each minute, and
		// its flight back at none: 1 flight. The draw 7 takes minute 367.
		if moved != 2 || shut != 3 {
			t.Errorf("moved %d, shut %d, want 2 and 3", moved, shut)
		}
		if fl[0].DepMin != 700 || fl[1].DepMin != 850 || fl[2].DepMin != 367 || fl[3].DepMin != 517 {
			t.Errorf("the flights are at %d, %d, %d and %d; want 700, 850, 367 and 517", fl[0].DepMin, fl[1].DepMin, fl[2].DepMin, fl[3].DepMin)
		}
	})
}

// A route that is flown both ways has its flight back after the flight
// out, with the next number. The flight back leaves when the aircraft has
// had its scheduled turnaround, and 0, 5, 10 or 15 minutes more. The
// world of the test serves no airport with a night rule, so no rotation
// is drawn again.
func TestTheFlightBackLeavesAfterTheTurnaround(t *testing.T) {
	m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Countries: []string{"United Kingdom", "France"}, MaxCarriers: 6})
	if err != nil {
		t.Fatal(err)
	}
	more := map[int]int{}
	pairs := 0
	for i := 0; i+1 < len(m.Flights); i++ {
		out, back := m.Flights[i], m.Flights[i+1]
		if out.Carrier != back.Carrier || out.From != back.To || out.To != back.From {
			continue
		}
		turn := ScheduledTurn(out.Equipment, out.Seats, equipment.ModelOf(out.Carrier), out.KM)
		// A flight back that would leave after the day ends leaves at
		// that minute of the day.
		more[wrapDay(back.DepMin-out.ArrMin-turn)]++
		pairs++
		// The flight after a flight back is the next flight out.
		i++
	}
	if len(more) != 4 || more[0] == 0 || more[5] == 0 || more[10] == 0 || more[15] == 0 {
		t.Errorf("the flights back leave these minutes after the turnaround (minutes: count): %v; want 0, 5, 10 and 15", more)
	}
	if pairs == 0 || 2*pairs > len(m.Flights) {
		t.Errorf("%d routes flown both ways in %d flights", pairs, len(m.Flights))
	}
}

// The compiled sky has no flight in the hours of a night rule, and none
// that a delay of NightRoom minutes takes into them. The test asks the
// airport's own rule (internal/airport), at the airport's own clock, on 4
// dates: a Sunday in the winter, a day in the summer, and the 2 Sundays
// on which Europe and the United States change their clocks. The count of
// flights is the count of the sky before the compiler knew the rules.
func TestTheCompiledSkyPlansNoFlightIntoANightRule(t *testing.T) {
	m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Flights) != 103688 {
		t.Errorf("the sky has %d flights, and it had 103,688 before the night rules", len(m.Flights))
	}
	// Each flight leaves in the day. A flight can land after it.
	for _, f := range m.Flights {
		if f.DepMin < 0 || f.DepMin >= 24*60 || f.ArrMin != f.DepMin+f.BlockMin {
			t.Fatalf("%s%s %s-%s leaves at minute %d and lands at %d, with %d minutes of block", f.Carrier, f.Number, f.From, f.To, f.DepMin, f.ArrMin, f.BlockMin)
		}
	}
	perDay := map[string]int{}
	for _, f := range m.Flights {
		perDay[f.From]++
	}
	type place struct {
		rule    airport.Curfew
		loc     *time.Location
		out, in int
	}
	rules := map[string]place{}
	for _, a := range m.Airports {
		if r, ok := airport.CurfewOf(a.IATA); ok {
			loc, err := time.LoadLocation(a.TZ)
			if err != nil {
				t.Fatal(err)
			}
			out, in := airport.Taxi(a.IATA, perDay[a.IATA])
			rules[a.IATA] = place{r, loc, out, in}
		}
	}
	if len(rules) != 13 {
		t.Fatalf("the sky serves %d airports with a night rule, want 13", len(rules))
	}
	movements := 0
	for _, date := range []time.Time{
		time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC), time.Date(2027, 7, 15, 0, 0, 0, 0, time.UTC),
		time.Date(2027, 3, 28, 0, 0, 0, 0, time.UTC), time.Date(2027, 11, 7, 0, 0, 0, 0, time.UTC),
	} {
		for _, f := range m.Flights {
			for _, mv := range []struct {
				at        string
				minute    int
				departure bool
			}{{f.From, 0, true}, {f.To, 0, false}} {
				p, ok := rules[mv.at]
				if !ok {
					continue
				}
				mv.minute = f.ArrMin - p.in
				if mv.departure {
					mv.minute = f.DepMin + p.out
				}
				movements++
				for _, late := range []int{0, NightRoom} {
					local := date.Add(time.Duration(mv.minute+late) * time.Minute).In(p.loc)
					if closed, _ := p.rule.Closed(local, mv.departure, false); closed {
						t.Errorf("%s%s %s-%s on %s: %d minutes late it is at %s at %s, in the hours of the rule (take-off %v)",
							f.Carrier, f.Number, f.From, f.To, date.Format("2 January"), late, mv.at, local.Format("1504"), mv.departure)
					}
				}
			}
		}
	}
	// 3,457 departures and 3,449 arrivals a day at the 13 airports.
	if movements != 4*(3457+3449) {
		t.Errorf("the test looked at %d movements, want %d", movements, 4*(3457+3449))
	}
}

// The schedule by the local clock has the room of each airport.
//
// Frankfurt has no planned flight from 2300 to 0500 by its clock, and a
// flight is planned to the minute at which the ban begins: its room is
// 0. The clock of Frankfurt is 2 hours from UTC in the summer and 1 hour
// in the winter, so the ban is from 2100 to 0300 UTC on a summer date and
// from 2200 to 0400 UTC on a winter date. A minute of the schedule is
// closed when it is closed on either: from 2100 to 0359 UTC. With the 60
// minutes of the schedule by the UTC clock the closed minutes begin at
// 2000 UTC.
//
// Sydney keeps the 60 minutes: its rule was not read for the hour before
// the ban. A flight that takes off from Frankfurt at 2030 UTC is open to
// the schedule by the local clock and closed to the schedule by the UTC
// clock, and a flight from Sydney is the same for both.
func TestTheRoomBeforeABanIsThatOfTheAirport(t *testing.T) {
	for iata, want := range map[string]int{"FRA": 0, "HAM": 0, "DUS": 0, "ZRH": 0, "SYD": 60, "MUC": 60, "LHR": 60} {
		if got := RoomAt(iata); got != want {
			t.Errorf("the room at %s is %d minutes, want %d", iata, got, want)
		}
	}
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	closed, before := closedMinutes(berlin, 23*60, 5*60, 0), closedMinutes(berlin, 23*60, 5*60, NightRoom)
	for minute, want := range map[int][2]bool{
		19*60 + 59: {false, false}, 20 * 60: {false, true}, 20*60 + 59: {false, true}, 21 * 60: {true, true},
		3*60 + 59: {true, true}, 4 * 60: {false, false},
	} {
		if closed[minute] != want[0] || before[minute] != want[1] {
			t.Errorf("minute %d UTC at Frankfurt: closed %v with no room and %v with 60 minutes, want %v and %v", minute, closed[minute], before[minute], want[0], want[1])
		}
	}
	local, utc := NewLocalNights(nightAirports, nil), NewNights(nightAirports, nil)
	for _, n := range []*Nights{local, utc} {
		n.SetTaxi("FRA", 0, 0)
		n.SetTaxi("SYD", 0, 0)
	}
	// 2030 UTC is 2230 at Frankfurt in the summer. 1130 UTC is 2230 at
	// Sydney in its summer, when its clock is 11 hours from UTC.
	if local.Closed("FRA", "LHR", 20*60+30, 22*60) || !utc.Closed("FRA", "LHR", 20*60+30, 22*60) {
		t.Errorf("a take-off from Frankfurt at 2030 UTC: closed %v by the local clock and %v by the UTC clock, want false and true",
			local.Closed("FRA", "LHR", 20*60+30, 22*60), utc.Closed("FRA", "LHR", 20*60+30, 22*60))
	}
	if !local.Closed("SYD", "LHR", 11*60+30, 13*60) || !utc.Closed("SYD", "LHR", 11*60+30, 13*60) {
		t.Error("a take-off from Sydney at 1130 UTC, 30 minutes before its ban, is open")
	}
	if local.Closed("LHR", "FRA", 19*60, 20*60+30) || !utc.Closed("LHR", "FRA", 19*60, 20*60+30) {
		t.Error("a landing at Frankfurt at 2030 UTC: want open by the local clock and closed by the UTC clock")
	}
	if local.Closed("FRA", "LHR", 21*60, 22*60) == false {
		t.Error("a take-off from Frankfurt at 2100 UTC, which is 2300 in the summer, is open")
	}
}

// The flights that a night rule moves take the steps before the ban in
// turn, 4 at a step of 5 minutes.
//
// Frankfurt has no room by the local clock, and its ban closes the
// minutes from 2100 UTC to 0359 UTC. The taxi times of the test are 0.
// 10 flights of the tables leave Frankfurt at 2130 UTC. The nearest open
// step is 2055: 4 flights leave then, 4 at 2050 and 2 at 2045. Until 1
// January 2027 the 10 left at 2055.
//
// 6 flights land at Frankfurt at 2150 UTC, after 60 minutes. A take-off
// and a landing are each 1 movement of the runway. The steps of 2055 and
// 2050 have their 4 movements, and the step of 2045 has 2: 2 flights
// land at 2045, which is a gate at 1945, and 4 land at 2040. Hamburg has
// its own count: 4 flights of 2130 leave it at 2055. A flight of 2000 is open, is not moved and takes no place: 5
// of them leave at 2000.
func TestTheFlightsThatANightRuleMovesTakeTheStepsInTurn(t *testing.T) {
	nights := NewLocalNights(nightAirports, nil)
	for _, iata := range []string{"FRA", "HAM", "LHR"} {
		nights.SetTaxi(iata, 0, 0)
	}
	p := &localPlan{nights: nights}
	at := func(from, to string, minute, block, n int) map[int]int {
		got := map[int]int{}
		for i := 0; i < n; i++ {
			f := &Flight{From: from, To: to, BlockMin: block}
			got[p.open(f, minute, minute-24*60)]++
		}
		return got
	}
	same := func(got, want map[int]int) bool {
		if len(got) != len(want) {
			return false
		}
		for k, v := range want {
			if got[k] != v {
				return false
			}
		}
		return true
	}
	if got := at("FRA", "LHR", 20*60, 90, 5); !same(got, map[int]int{20 * 60: 5}) {
		t.Errorf("5 flights of 2000, which is open, leave at %v, want 5 at 1200", got)
	}
	if got := at("FRA", "LHR", 21*60+30, 90, 10); !same(got, map[int]int{20*60 + 55: 4, 20*60 + 50: 4, 20*60 + 45: 2}) {
		t.Errorf("10 flights of 2130 leave Frankfurt at %v, want 4 at 1255, 4 at 1250 and 2 at 1245", got)
	}
	if got := at("LHR", "FRA", 20*60+50, 60, 6); !same(got, map[int]int{19*60 + 45: 2, 19*60 + 40: 4}) {
		t.Errorf("6 flights that land at Frankfurt at 2150 leave at %v, want 2 at 1185 and 4 at 1180", got)
	}
	if got := at("HAM", "LHR", 21*60+30, 90, 4); !same(got, map[int]int{20*60 + 55: 4}) {
		t.Errorf("4 flights of 2130 leave Hamburg at %v, want 4 at 1255", got)
	}
}
