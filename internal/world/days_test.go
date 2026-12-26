package world

import (
	"sort"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/equipment"
)

// A flight with the days "13457" flies on Monday, Wednesday, Thursday,
// Friday and Sunday. A flight with no days flies each day.
func TestAFlightFliesOnItsDays(t *testing.T) {
	quiet, daily := Flight{Days: "13457"}, Flight{}
	for day, want := range map[time.Weekday]bool{
		time.Monday: true, time.Tuesday: false, time.Wednesday: true, time.Thursday: true,
		time.Friday: true, time.Saturday: false, time.Sunday: true,
	} {
		if got := quiet.Flies(day); got != want {
			t.Errorf("a flight of the days 13457 on a %s: flies %v, want %v", day, got, want)
		}
		if !daily.Flies(day) {
			t.Errorf("a flight of each day does not fly on a %s", day)
		}
	}
	if got := Without(QuietDays); got != "13457" {
		t.Errorf("the week less Tuesday and Saturday is %q, want 13457", got)
	}
	if got := Without(""); got != EachDay {
		t.Errorf("the week less no day is %q", got)
	}
	// 3 flights: one of each day, one of 5 days, one of Tuesday alone.
	got := Weekdays([]Flight{{}, {Days: "13457"}, {Days: "2"}})
	if want := [7]int{2, 2, 2, 2, 2, 1, 2}; got != want {
		t.Errorf("the flights of each day from Monday: %v, want %v", got, want)
	}
}

// The days of a service as somebody writes them.
func TestTheDaysOfAServiceAreRead(t *testing.T) {
	for in, want := range map[string]string{
		"13457": "13457", "75431": "13457", "1 3 4 5 7": "13457", "1.345.7": "13457", "1,3": "13",
		"1133": "13", "": "", "1234567": "", "7654321": "", "6": "6",
	} {
		got, err := CleanDays(in)
		if err != nil || got != want {
			t.Errorf("the days %q: %q (%v), want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"8", "0", "mon", "1-5", "12x"} {
		if got, err := CleanDays(bad); err == nil {
			t.Errorf("the days %q were read as %q", bad, got)
		}
	}
}

// The draw takes a rotation off the quiet days when it has a flight back
// that leaves after its flight out lands. A rotation that is flown one
// way keeps each day, and so does one whose flight back leaves on the
// day after: its minute of the day is before the landing of the flight
// out.
func TestTheDaysGoToARotationThatComesBackInTheDay(t *testing.T) {
	leg := func(dep, block int) Flight { return Flight{DepMin: dep, ArrMin: dep + block, BlockMin: block} }
	flights := []Flight{
		leg(600, 100), leg(750, 100), // out and back in the day, drawn
		leg(600, 100), leg(750, 100), // the same, not drawn
		leg(600, 100),                // one way, drawn
		leg(1300, 100), leg(10, 100), // the flight back leaves at 0010 of the next day, drawn
		leg(600, 100), leg(700, 100), // the flight back leaves at the minute of the landing, drawn
	}
	held := planDays(flights, []rotation{
		{out: 0, back: 1, quiet: true}, {out: 2, back: 3}, {out: 4, back: -1, quiet: true},
		{out: 5, back: 6, quiet: true}, {out: 7, back: 8, quiet: true},
	})
	want := []string{"13457", "13457", "", "", "", "", "", "13457", "13457"}
	for i, f := range flights {
		if f.Days != want[i] {
			t.Errorf("flight %d has the days %q, want %q", i, f.Days, want[i])
		}
	}
	if len(held) != 2 || held[1] != 0 || held[8] != 7 {
		t.Errorf("the flights back that keep their aircraft: %v, want 1 with 0 and 8 with 7", held)
	}
}

// A rotation that does not fly each day keeps 1 aircraft for its 2
// flights. The flight out lands at BBB at 660. A flight of each day
// leaves BBB for CCC before the flight back does. With no rule that
// flight has the aircraft that landed, which is the tightest connection,
// and the flight back has a second aircraft. With the rule the aircraft
// waits for the flight back, and the flight to CCC has the second.
func TestTheFlightBackOfAQuietRotationHasTheAircraftOfTheFlightOut(t *testing.T) {
	turn := ScheduledTurn("320", 180, equipment.ModelOf("ZZ"), 700)
	make3 := func() []Flight {
		leg := func(n, from, to string, dep int) Flight {
			return Flight{Carrier: "ZZ", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 60, BlockMin: 60, Equipment: "320", Seats: 180, KM: 700}
		}
		return []Flight{leg("0001", "AAA", "BBB", 600), leg("0002", "BBB", "AAA", 660+turn+15), leg("0003", "BBB", "CCC", 660+turn)}
	}
	free := make3()
	assignTails(free, nil)
	if free[0].Tail != "WZZ001" || free[2].Tail != "WZZ001" || free[1].Tail != "WZZ002" {
		t.Errorf("with no rule the aircraft are %s, %s and %s; want WZZ001, WZZ002 and WZZ001", free[0].Tail, free[1].Tail, free[2].Tail)
	}
	kept := make3()
	assignTails(kept, map[int]int{1: 0})
	if kept[0].Tail != "WZZ001" || kept[1].Tail != "WZZ001" || kept[2].Tail != "WZZ002" {
		t.Errorf("with the rule the aircraft are %s, %s and %s; want WZZ001, WZZ001 and WZZ002", kept[0].Tail, kept[1].Tail, kept[2].Tail)
	}
	// After the flight back the aircraft is free again: a flight from AAA
	// a turnaround later has it.
	more := append(make3(), Flight{Carrier: "ZZ", Number: "0004", From: "AAA", To: "BBB", DepMin: 660 + turn + 15 + 60 + turn, ArrMin: 660 + 2*turn + 135, BlockMin: 60, Equipment: "320", Seats: 180, KM: 700})
	assignTails(more, map[int]int{1: 0})
	if more[3].Tail != "WZZ001" {
		t.Errorf("the flight after the flight back has %s, want WZZ001", more[3].Tail)
	}
}

// In a compiled world each aircraft's line is whole on each day of the
// week: of the legs that fly on the day, each leaves the airport where
// the one before it landed. 1 flight in 10 does not fly on a Tuesday or a
// Saturday, and each other day has each flight.
func TestALineIsWholeOnEachDayOfTheWeek(t *testing.T) {
	m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	byTail := map[string][]Flight{}
	patterns := map[string]int{}
	for _, f := range m.Flights {
		byTail[f.Carrier+"/"+f.Tail] = append(byTail[f.Carrier+"/"+f.Tail], f)
		patterns[f.Days]++
	}
	if len(patterns) != 2 || patterns[""]+patterns["13457"] != len(m.Flights) {
		t.Fatalf("the days of the sky's flights: %v", patterns)
	}
	if share := float64(patterns["13457"]) / float64(len(m.Flights)); share < 0.09 || share > 0.11 {
		t.Errorf("%.3f of the flights do not fly on the quiet days, want 1 in 10", share)
	}
	per := Weekdays(m.Flights)
	for i, n := range per {
		want := len(m.Flights)
		if i == 1 || i == 5 {
			want = patterns[""]
		}
		if n != want {
			t.Errorf("day %d of the week has %d flights, want %d", i+1, n, want)
		}
	}
	for day := time.Sunday; day <= time.Saturday; day++ {
		for tail, legs := range byTail {
			sort.Slice(legs, func(a, b int) bool { return legs[a].DepMin < legs[b].DepMin })
			at := ""
			for _, f := range legs {
				if !f.Flies(day) {
					continue
				}
				if at != "" && f.From != at {
					t.Fatalf("on a %s the aircraft %s is at %s, and %s%s leaves %s", day, tail, at, f.Carrier, f.Number, f.From)
				}
				at = f.To
			}
		}
	}
	// The flight out and the flight back of a rotation have the same
	// days.
	for i := 0; i+1 < len(m.Flights); i++ {
		out, back := m.Flights[i], m.Flights[i+1]
		if out.Carrier != back.Carrier || out.From != back.To || out.To != back.From {
			continue
		}
		if out.Days != back.Days {
			t.Fatalf("%s%s has the days %q and its flight back %s%s has %q", out.Carrier, out.Number, out.Days, back.Carrier, back.Number, back.Days)
		}
		i++
	}
}

// A flight flies on 7 days of a week when it has no days, and on its days
// when it has some.
func TestTheDaysOfAWeekOnWhichAFlightFlies(t *testing.T) {
	for days, want := range map[string]int{"": 7, "1234567": 7, "13457": 5, "2": 1, "67": 2} {
		if got := (Flight{Days: days}).DaysAWeek(); got != want {
			t.Errorf("a flight with the days %q flies on %d days of a week, want %d", days, got, want)
		}
	}
}
