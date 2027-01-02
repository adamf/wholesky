package world

import (
	"reflect"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/laws"
)

// daily is a flight of ZZ that flies each day on an Airbus A320 with 180
// seats, over 600 km.
func daily(tail, number, from, to string, dep, arr int) Flight {
	return Flight{Carrier: "ZZ", Number: number, Tail: tail, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, KM: 600, Equipment: "320", Seats: 180}
}

// week is a manifest of some flights with the lines by the day of the
// week, and the lines that follow each other as the compiler names them.
func week(airports []Airport, flights ...Flight) *Manifest {
	m := &Manifest{Clock: ClockLocal, Lines: LinesByWeek, Airports: airports, Flights: flights}
	m.Follows, m.Positions = followLines(m.Flights, m.Airports)
	return m
}

// An aircraft goes from line to line.
//
// ZZ is a network carrier, and the turn of its Airbus A320 is 50
// minutes. The tail A flies AAA to BBB each day, from 600 to 660. The
// tail B flies BBB to AAA each day, from 720 to 780. The line of A ends
// at BBB, and its own next line begins at AAA: until 1 January 2027 the
// aircraft of A was at AAA each morning with no flight from BBB.
//
// The aircraft that is at BBB at 660 is through its turn at 710, and
// the line of B leaves at 720: it flies the line of B on the same day.
// It is at AAA at 780, and flies the line of A of the next day. So the
// line of A on a Monday is followed by the line of B on the Monday, and
// that one by the line of A on the Tuesday. The chain has the 14 lines
// of the week and takes 1 week: 1 aircraft flies the 2 tails, and no
// law is broken in a day or in a night.
//
// The tail K flies AAA to CCC and back each day. Its line ends where its
// own next line begins, so it keeps its aircraft and the manifest names
// no line after it. The tail W flies AAA to EEE and back on Wednesday
// only: its line is followed by itself, 1 week later. ZZ has 3 aircraft
// for the 4 tails.
//
// With no line that follows a line in the manifest, each aircraft goes
// on with its own tail: A and B break L1 on each night, and the 4 tails
// are 4 aircraft.
func TestAnAircraftGoesFromLineToLine(t *testing.T) {
	if turn := ScheduledTurn("320", 180, equipment.Network, 600); turn != 50 {
		t.Fatalf("the turn is %d minutes, want 50", turn)
	}
	wednesday := daily("W", "0005", "AAA", "EEE", 1000, 1060)
	wednesday.Days = "3"
	back := daily("W", "0006", "EEE", "AAA", 1110, 1170)
	back.Days = "3"
	m := week(nil, daily("A", "0001", "AAA", "BBB", 600, 660), daily("B", "0002", "BBB", "AAA", 720, 780),
		daily("K", "0003", "AAA", "CCC", 800, 860), daily("K", "0004", "CCC", "AAA", 910, 970), wednesday, back)
	want := map[string]string{}
	for d := 0; d < 7; d++ {
		want[LineKey("A", d)] = LineKey("B", d)
		want[LineKey("B", d)] = LineKey("A", (d+1)%7)
	}
	if !reflect.DeepEqual(m.Follows, want) || len(m.Positions) != 0 {
		t.Errorf("the lines follow each other as %v with %d empty legs, want %v and none", m.Follows, len(m.Positions), want)
	}
	chains, broken := m.Airframes()
	if len(chains) != 3 || len(broken) != 0 || len(chains[0].Lines) != 14 || chains[0].Weeks != 1 || chains[0].Lines[0] != "A/1" || chains[0].Lines[1] != "B/1" || chains[0].Lines[2] != "A/2" {
		t.Errorf("the chains are %+v and %v is broken, want 3, the first of 14 lines that takes 1 week: A/1, B/1, A/2", chains, broken)
	}
	if len(chains) == 3 && (len(chains[1].Lines) != 7 || chains[1].Weeks != 1 || len(chains[2].Lines) != 1 || chains[2].Weeks != 1) {
		t.Errorf("the chains of K and W are %+v and %+v, want 7 lines and 1 line, 1 week each", chains[1], chains[2])
	}
	if got := m.Aircraft(); got["ZZ"] != 3 {
		t.Errorf("ZZ has %d aircraft, want 3", got["ZZ"])
	}
	if got := LineLaws(m); len(got) != 0 {
		t.Errorf("the week breaks a law: %v", got)
	}
	m.Follows = nil
	by, subjects := LawCount(LineLaws(m))
	if by[laws.Place] != 14 || subjects != 2 || m.Aircraft()["ZZ"] != 4 {
		t.Errorf("with each aircraft on its own tail: %v on %d subjects and %d aircraft, want 14 of L1 on 2 and 4", by, subjects, m.Aircraft()["ZZ"])
	}
}

// The aircraft that came in first goes out first, after its turn.
//
// The tail X flies GGG to HHH each day and is in at 1,430. The tail Y
// flies HHH to GGG each day. When Y leaves at 1,480, 50 minutes after X
// is in, the aircraft of X flies it on the same day, and 1 aircraft
// flies the 2 tails. When Y leaves at 1,445, 15 minutes after X is in,
// the aircraft of X has not had its turn: Y has the aircraft that came
// in the day before, and 2 aircraft fly the 2 tails. No flight has
// another minute for it.
//
// 2 lines end at HHH on each day, at 1,000 and at 1,100, and 2 begin
// there, at 300 and at 400 of the next day: the aircraft of 1,000 has
// the line of 300.
func TestTheAircraftThatCameInFirstGoesOutFirst(t *testing.T) {
	for dep, want := range map[int]int{1480: 1, 1445: 2} {
		m := week(nil, daily("X", "0001", "GGG", "HHH", 1370, 1430), daily("Y", "0002", "HHH", "GGG", dep, dep+60))
		if got := m.Aircraft()["ZZ"]; got != want {
			t.Errorf("Y leaves at %d: %d aircraft, want %d", dep, got, want)
		}
		if got := LineLaws(m); len(got) != 0 {
			t.Errorf("Y leaves at %d: the week breaks a law: %v", dep, got)
		}
		if m.Flights[1].DepMin != dep {
			t.Errorf("the flight of Y leaves at %d, want %d", m.Flights[1].DepMin, dep)
		}
		if next := map[int]string{1480: "Y/1", 1445: "Y/2"}[dep]; m.Follows["X/1"] != next {
			t.Errorf("Y leaves at %d: the line of X on a Monday is followed by %s, want %s", dep, m.Follows["X/1"], next)
		}
	}
	m := week(nil,
		daily("P", "0001", "PPP", "HHH", 900, 1000), daily("Q", "0002", "QQQ", "HHH", 1000, 1100),
		daily("R", "0003", "HHH", "PPP", 300, 400), daily("S", "0004", "HHH", "QQQ", 400, 500))
	if m.Follows["P/1"] != "R/2" || m.Follows["Q/1"] != "S/2" || m.Follows["R/2"] != "P/2" || m.Follows["S/2"] != "Q/2" {
		t.Errorf("the lines of HHH follow each other as %v, want P/1 then R/2, and Q/1 then S/2", m.Follows)
	}
	if got := LineLaws(m); len(got) != 0 || m.Aircraft()["ZZ"] != 2 {
		t.Errorf("the 4 tails have %d aircraft and break %v, want 2 aircraft and no law", m.Aircraft()["ZZ"], got)
	}
}

// An aircraft with no line flies an empty leg to a line with no
// aircraft.
//
// The tail C flies CCC to DDD each day, from 600 to 700, and the
// schedule has no flight back. CCC and DDD are 600 km apart. Each day
// an aircraft is at DDD with no line, and a line at CCC has no
// aircraft. An empty leg has the flown figure of its type, with no
// allowance of a schedule (emptyBlock). The line of the Airbus A320 in
// the table of the block times has 42.5 minutes on the ground and 808
// km an hour: 42.5 + 600 x 60 / 808 = 87.05, and the empty leg of 600
// km takes 87 minutes. With a turn of 50 minutes at each end the
// aircraft can be at the gate of CCC 187 minutes after it is in at
// DDD. Until 1 January 2027 the empty leg had the block of the
// distance at 820 km an hour, 600 x 60 / 820 + 30 = 74 minutes, and
// the aircraft had 174. The line of a Tuesday has the aircraft of the
// Monday, which waits the least for it. The manifest has 7 empty legs
// in the week, and 1 aircraft flies the tail. Without the empty legs
// the aircraft breaks L1 on each night.
func TestAnAircraftWithNoLineFliesAnEmptyLeg(t *testing.T) {
	airports := []Airport{{IATA: "CCC", Lat: 0, Lon: 0}, {IATA: "DDD", Lat: 0, Lon: 5.4}}
	m := week(airports, daily("C", "0001", "CCC", "DDD", 600, 700))
	if len(m.Positions) != 7 || m.Positions[0] != (Position{Line: "C", Day: 1, From: "DDD", To: "CCC", KM: 600, BlockMin: 87}) {
		t.Fatalf("the empty legs are %+v, want 7, the first after the line of a Monday from DDD to CCC: 600 km and 87 minutes", m.Positions)
	}
	if m.Follows["C/1"] != "C/2" || m.Follows["C/7"] != "C/1" {
		t.Errorf("the lines follow each other as %v, want C/1 then C/2, and C/7 then C/1", m.Follows)
	}
	if got := LineLaws(m); len(got) != 0 || m.Aircraft()["ZZ"] != 1 {
		t.Errorf("the tail has %d aircraft and breaks %v, want 1 aircraft and no law", m.Aircraft()["ZZ"], got)
	}
	m.Positions = nil
	if by, _ := LawCount(LineLaws(m)); by[laws.Place] != 7 {
		t.Errorf("with no empty leg the aircraft breaks %v, want 7 of L1", by)
	}
	// A second tail flies CCC to DDD each day too. When it leaves at 890,
	// 190 minutes after the first is in, the aircraft of the first has
	// the time for the empty leg (187 minutes) and flies it on the same
	// day: 1 aircraft flies the 2 tails with 14 empty legs. When it leaves
	// at 880 the aircraft has 180 minutes, and 2 aircraft fly them.
	for dep, want := range map[int]int{890: 1, 880: 2} {
		m = week(airports, daily("C", "0001", "CCC", "DDD", 600, 700), daily("G", "0002", "CCC", "DDD", dep, dep+100))
		if got := m.Aircraft()["ZZ"]; got != want || len(m.Positions) != 14 || len(LineLaws(m)) != 0 {
			t.Errorf("the second tail leaves at %d: %d aircraft, %d empty legs and %v, want %d aircraft, 14 and no law broken", dep, got, len(m.Positions), LineLaws(m), want)
		}
	}
	// A manifest that names a line that it does not have breaks L1 2
	// times: the aircraft of the line of Tuesday has no line after it,
	// and no aircraft has the line of Wednesday. A manifest that gives
	// the line of Thursday to 2 aircraft breaks it 2 times too: no
	// aircraft has the line of Wednesday, and 2 have the line of
	// Thursday. The 7 lines of the tail are then in no chain that closes.
	for next, lines := range map[string]int{"C/9": 7, "C/4": 7} {
		m = week(airports, daily("C", "0001", "CCC", "DDD", 600, 700))
		m.Follows["C/2"] = next
		by, _ := LawCount(LineLaws(m))
		if _, broken := m.Airframes(); by[laws.Place] != 2 || len(by) != 1 || len(broken) != lines {
			t.Errorf("the line of Tuesday is followed by %s: %v and %d lines in no chain, want 2 of L1 and %d", next, by, len(broken), lines)
		}
	}
}

// 1 function says which line an aircraft flies on a day.
//
// The tail X flies GGG to HHH each day and is in at 1,430, and the tail
// Y flies HHH to GGG each day from 1,445: 2 aircraft fly the 2 tails,
// and each flies the line of X on 1 day and the line of Y on the next
// (TestTheAircraftThatCameInFirstGoesOutFirst). The chain has the line
// of X of Monday, of Y of Tuesday, of X of Wednesday, and so on, and
// takes 2 weeks.
//
// An aircraft has the name of the first line that it flies in the week
// of the epoch, which is the week of Monday 4 January 2027. The aircraft
// X flies the line of X on that Monday and the line of Y on the Tuesday,
// from HHH, where Monday left it. The aircraft Y flies the line of Y on
// the Monday and the line of X on the Tuesday. 1 week later they have
// changed: the aircraft Y flies the line of X on Monday 11 January. On
// Sunday 3 January, the day before the epoch, the aircraft X flies the
// line of Y, which ends at GGG, where its line of the Monday begins.
// After 2 weeks each aircraft is on its first line again.
//
// The tail A flies AAA to BBB each day, and the tail B flies back after
// its turn: 1 aircraft flies both lines on each day, and its name is A.
// A tail with no line on a day has no aircraft then.
func TestOneFunctionSaysWhichLineAnAircraftFlies(t *testing.T) {
	wednesday := daily("W", "0005", "AAA", "EEE", 1000, 1060)
	wednesday.Days = "3"
	back := daily("W", "0006", "EEE", "AAA", 1110, 1170)
	back.Days = "3"
	m := week(nil, daily("X", "0001", "GGG", "HHH", 1370, 1430), daily("Y", "0002", "HHH", "GGG", 1445, 1505),
		daily("A", "0003", "AAA", "BBB", 600, 660), daily("B", "0004", "BBB", "AAA", 720, 780), wednesday, back)
	r := m.Rotations()
	if got := r.Names(); !reflect.DeepEqual(got, []string{"A", "W", "X", "Y"}) {
		t.Fatalf("the aircraft are %v, want A, W, X and Y", got)
	}
	day := func(n int) time.Time { return RotationEpoch.AddDate(0, 0, n) }
	for _, c := range []struct {
		tail     string
		day      int
		aircraft string
	}{
		{"X", 0, "X"}, {"Y", 0, "Y"}, {"Y", 1, "X"}, {"X", 1, "Y"}, {"X", 2, "X"},
		{"X", 7, "Y"}, {"Y", 7, "X"}, {"X", 14, "X"}, {"X", -1, "Y"}, {"Y", -1, "X"}, {"X", -7, "Y"},
		{"A", 0, "A"}, {"B", 0, "A"}, {"B", 6, "A"}, {"A", 7, "A"}, {"W", 2, "W"}, {"W", 9, "W"},
	} {
		if got, ok := r.Aircraft(c.tail, day(c.day)); got != c.aircraft || !ok {
			t.Errorf("day %d: the line of %s has the aircraft %s (%v), want %s", c.day, c.tail, got, ok, c.aircraft)
		}
	}
	for _, c := range []struct {
		aircraft string
		day      int
		lines    []string
	}{
		{"X", 0, []string{"X"}}, {"X", 1, []string{"Y"}}, {"Y", 1, []string{"X"}}, {"X", 7, []string{"Y"}},
		{"A", 0, []string{"A", "B"}}, {"A", 13, []string{"A", "B"}}, {"W", 2, []string{"W"}}, {"W", 3, nil}, {"Q", 0, nil},
	} {
		if got := r.Lines(c.aircraft, day(c.day)); !reflect.DeepEqual(got, c.lines) {
			t.Errorf("day %d: the aircraft %s flies the lines %v, want %v", c.day, c.aircraft, got, c.lines)
		}
	}
	if got, ok := r.Aircraft("W", day(0)); ok || got != "W" {
		t.Errorf("the tail W has the aircraft %s on a Monday (%v), and it has no line then", got, ok)
	}
	// 2 aircraft of 1 tail. The tail C flies CCC to DDD each day, and DDD
	// is at the other side of the earth: the empty leg back takes more
	// than a day, so the aircraft of Monday has the line of Wednesday.
	// The chain takes 2 weeks, and both aircraft fly the line of C first:
	// their names are C and C-2. C flies on Monday and Wednesday of the
	// week of the epoch, and C-2 on Tuesday.
	far := week([]Airport{{IATA: "CCC"}, {IATA: "DDD", Lon: 180}}, daily("C", "0001", "CCC", "DDD", 600, 700))
	fr := far.Rotations()
	if got := fr.Names(); !reflect.DeepEqual(got, []string{"C", "C-2"}) {
		t.Fatalf("the aircraft of the far tail are %v, want C and C-2", got)
	}
	for n, want := range []string{"C", "C-2", "C", "C-2", "C", "C-2", "C", "C-2", "C"} {
		if got, _ := fr.Aircraft("C", day(n)); got != want {
			t.Errorf("day %d: the line of C has the aircraft %s, want %s", n, got, want)
		}
	}
	// 3 aircraft of 1 tail. The flight takes 1,700 minutes, and with the
	// empty leg back an aircraft has the line 3 days later: the chain
	// takes 3 weeks. The aircraft C flies on Monday, Thursday and Sunday
	// of the week of the epoch, C-2 on Wednesday and Saturday, and C-3 on
	// Tuesday and Friday: each flies each third day, also in the second
	// week.
	farther := week([]Airport{{IATA: "CCC"}, {IATA: "DDD", Lon: 180}}, daily("C", "0001", "CCC", "DDD", 600, 2300)).Rotations()
	if got := farther.Names(); !reflect.DeepEqual(got, []string{"C", "C-2", "C-3"}) {
		t.Fatalf("the aircraft of the farther tail are %v, want C, C-2 and C-3", got)
	}
	for n := 0; n < 14; n++ {
		want := []string{"C", "C-3", "C-2"}[n%3]
		if got, _ := farther.Aircraft("C", day(n)); got != want {
			t.Errorf("day %d: the line of the farther tail has the aircraft %s, want %s", n, got, want)
		}
		if got := farther.Lines(want, day(n)); !reflect.DeepEqual(got, []string{"C"}) || farther.Lines(want, day(n+1)) != nil {
			t.Errorf("day %d: the aircraft %s flies %v, and %v on the next day; want the line of C and none", n, want, got, farther.Lines(want, day(n+1)))
		}
	}
	// The tail N is in at HHH at 1,430 and the tail M leaves HHH at 1,480:
	// 1 aircraft flies N and then M on each day. Its chain begins at the
	// line of M, which is the first by its name, and its name is M.
	nm := week(nil, daily("N", "0001", "GGG", "HHH", 1370, 1430), daily("M", "0002", "HHH", "GGG", 1480, 1540)).Rotations()
	if got := nm.Lines("M", day(0)); !reflect.DeepEqual(nm.Names(), []string{"M"}) || !reflect.DeepEqual(got, []string{"N", "M"}) {
		t.Errorf("the aircraft are %v, and M flies %v on a Monday; want 1 aircraft M that flies N and then M", nm.Names(), got)
	}
	// The line of each tail of each day of 3 weeks has 1 aircraft, and
	// that aircraft has that line.
	for n := -7; n < 14; n++ {
		for _, tail := range []string{"X", "Y", "A", "B"} {
			a, _ := r.Aircraft(tail, day(n))
			found := false
			for _, l := range r.Lines(a, day(n)) {
				found = found || l == tail
			}
			if !found {
				t.Errorf("day %d: the line of %s has the aircraft %s, which flies %v", n, tail, a, r.Lines(a, day(n)))
			}
		}
	}
}
