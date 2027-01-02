package world

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/equipment"
)

// flownWorld is a small world with the tables of the flights that were
// flown. Each airport is on the equator. AAA, BBB and DDD have the clock
// of Berlin, which is 1 hour ahead of UTC on 15 January 2027 and 2 hours
// on 15 August 2026. CCC has the clock of Accra, which is UTC. UUU is in
// the United States.
//
// The 2014 file has ZY from AAA to BBB, DDD and UUU, and QQ from AAA to
// DDD. The table of the carriers covers ZY and does not cover QQ.
//
// The tables for ZY, in the 91 days:
//
//	AAA-BBB 320  182 out, 182 back   40 and 44 minutes in the air
//	AAA-CCC 73H   91 out,  91 back   80 and 82
//	AAA-CCC 320   46 out,  45 back   84 and 82
//	BBB-CCC 320   30 out,  30 back   50 and 50
//	AAA-UUU 73H  182 out, 182 back  230 and 230
//
// and for QQ 182 each way between AAA and BBB.
func flownWorld(t *testing.T, later string) string {
	t.Helper()
	dir := localData(t,
		[]string{"AAA 0 0 Europe/Berlin", "BBB 0 5 Europe/Berlin", "CCC 0 9 Africa/Accra", "DDD 0 12 Europe/Berlin", "UUU 0 30 Africa/Accra United_States"},
		[]string{"ZY Old Name", "QQ Thin Air"},
		append(append(append(both("ZY", "AAA", "BBB"), both("ZY", "AAA", "DDD")...), both("ZY", "AAA", "UUU")...), both("QQ", "AAA", "DDD")...))
	files := map[string]string{
		flownCarriersFile: "carrier,name,country,flights,tracked,aircraft,pairs,joined,covered\n" +
			"ZY,Covered Airways,Testland,1000,900,3,990,980,1\nQQ,Thin Air,Testland,1000,100,3,990,700,0\n",
		flownSegmentsFile: "carrier,origin,dest,type,departures,air_minutes\n" +
			"ZY,AAA,BBB,320,182,40\nZY,BBB,AAA,320,182,44\n" +
			"ZY,AAA,CCC,73H,91,80\nZY,AAA,CCC,320,46,84\nZY,CCC,AAA,73H,91,82\nZY,CCC,AAA,320,45,82\n" +
			"ZY,BBB,CCC,320,30,50\nZY,CCC,BBB,320,30,50\n" +
			"ZY,AAA,UUU,73H,182,230\nZY,UUU,AAA,73H,182,230\n" +
			"QQ,AAA,BBB,320,182,40\nQQ,BBB,AAA,320,182,44\n",
		flownTimesFile: "carrier,origin,dest,minutes\n" +
			"ZY,AAA,BBB,0711 " + later + "\nZY,BBB,AAA,0918 1720\n" +
			"ZY,AAA,CCC,0500 1200\nZY,CCC,AAA,0805 1540\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// legsOf is the flights of a carrier from 1 airport to another, in the
// order of their minutes of the UTC day.
func legsOf(m *Manifest, carrier, from, to string) []Flight {
	var out []Flight
	for _, f := range m.Flights {
		if f.Carrier == carrier && f.From == from && f.To == to {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(a, b int) bool { return wrapDay(out[a].DepMin) < wrapDay(out[b].DepMin) })
	return out
}

// The schedule of the tables, worked by hand.
//
// The routes. ZY is covered: it flies AAA-BBB and AAA-CCC of the tables.
// Its route to DDD of the 2014 file is not flown. Its pair to UUU
// touches the United States, and this data directory has no T-100
// record: it is not flown. BBB-CCC has 30 departures in 91 days, which is
// 0.33 of a flight a day and less than 5/14: it is not in the schedule.
// QQ is not covered: it keeps its route to DDD of the 2014 file and has
// no pair of the tables. ZY has the name of the table and the mark of
// the tables. The world by the UTC clock reads no table.
//
// The flights a day. AAA-BBB has 182 departures in 91 days: 2 rotations
// each day. AAA-CCC has 137 out and 136 back: 1.5 a day, which is 1
// rotation each day and 1 that does not fly each day. This data
// directory has no table of the days of the week, so that rotation does
// not fly on a Tuesday or a Saturday.
//
// The types. AAA-CCC has 182 departures of the 737-800 and 91 of the
// A320: 1.33 and 0.67 of the 2 rotations, so each type has 1.
//
// The block time. A small airport has 11 minutes of taxi out and 5 in.
// AAA to BBB is 40 + 16 = 56 minutes flown and BBB to AAA 44 + 16 = 60.
// AAA to CCC is (96 x 91 + 100 x 46) / 137 = 97.3, which is 97. Each
// pair is 500 km or more apart, and a schedule has 5 minutes on the
// flown minutes of such a leg (BlockAllowance): the blocks are 61, 65
// and 102. Until 1 January 2027 they were 56, 60 and 97, and the second
// flight from AAA to BBB left the runway at 16:00 and the first from CCC
// at 08:00 in this test: each is 5 minutes another way now, so that the
// aircraft still has its flight back 30 minutes after a minute of the
// tables.
//
// The hours. The first flight from AAA to BBB left the runway at 07:11
// UTC in August: it left its gate at 07:00 UTC, which is 09:00 in AAA.
// In the season of the schedule 09:00 in AAA is 08:00 UTC, minute 480.
// The second left the runway at 15:55: 15:44 UTC at the gate, 17:44 in
// AAA, and 17:45 in steps of 5 minutes, which is minute 1005. From CCC,
// whose clock does not change, the runway minute 15:40 is the gate
// minute 15:29, and 15:30 in steps of 5: minute 930. The runway minute
// 08:05 there is the gate minute 07:54, and 07:55 in steps of 5: 475.
//
// The flight back. The aircraft of the first rotation to BBB lands at
// minute 541 and has had its turn of 50 minutes at 591. The minutes of
// the other direction are 605 and 1,090 (09:18 and 17:20 on the runway
// at BBB): the flight back leaves at 605. The aircraft of the second
// rotation lands at 1,066 and has had its turn at 1,116, which is 1,120
// in steps of 5. The minute 1,090 is 30 minutes before that: the flight
// back is that flight, and it leaves at 1,120. The turn is the turn of
// the schedule, with no minutes more.
func TestACoveredCarrierFliesTheFlightsOfTheTables(t *testing.T) {
	dir := flownWorld(t, "1555")
	m, err := Compile(CompileOptions{DataDir: dir, Seed: 1, Clock: ClockLocal})
	if err != nil {
		t.Fatal(err)
	}
	pairs := map[string]int{}
	for _, f := range m.Flights {
		pairs[f.Carrier+" "+f.From+"-"+f.To]++
	}
	want := map[string]int{"ZY AAA-BBB": 2, "ZY BBB-AAA": 2, "ZY AAA-CCC": 2, "ZY CCC-AAA": 2, "QQ AAA-DDD": 1, "QQ DDD-AAA": 1}
	if !reflect.DeepEqual(pairs, want) {
		t.Errorf("the flights by pair are %v, want %v", pairs, want)
	}
	for _, c := range m.Carriers {
		switch c.Designator {
		case "ZY":
			if c.Name != "Covered Airways" || c.Source != FlownSource {
				t.Errorf("ZY has the name %q and the source %q, want those of the tables", c.Name, c.Source)
			}
		case "QQ":
			if c.Name != "Thin Air" || c.Source != "" {
				t.Errorf("QQ has the name %q and the source %q, want those of the 2014 file", c.Name, c.Source)
			}
		}
	}

	out, back := legsOf(m, "ZY", "AAA", "BBB"), legsOf(m, "ZY", "BBB", "AAA")
	if len(out) != 2 || len(back) != 2 {
		t.Fatalf("%d flights from AAA to BBB and %d back, want 2 and 2", len(out), len(back))
	}
	if turn := ScheduledTurn("320", out[0].Seats, equipment.Network, out[0].KM); turn != 50 {
		t.Fatalf("the turn of the A320 is %d minutes: the figures of this test are for 50", turn)
	}
	for i, f := range []Flight{out[0], out[1], back[0], back[1]} {
		wantDep := []int{480, 1005, 605, 1120}[i]
		wantBlock := []int{61, 61, 65, 65}[i]
		if wrapDay(f.DepMin) != wantDep || f.BlockMin != wantBlock || f.Equipment != "320" || f.Days != "" {
			t.Errorf("%s%s from %s leaves at %d with %d minutes of block time, a %s, on the days %q: want %d, %d, a 320 on each day",
				f.Carrier, f.Number, f.From, wrapDay(f.DepMin), f.BlockMin, f.Equipment, f.Days, wantDep, wantBlock)
		}
	}
	if out[0].Tail != back[0].Tail || out[0].Tail != out[1].Tail || out[0].Tail != back[1].Tail {
		t.Errorf("the 4 flights between AAA and BBB have the aircraft %s, %s, %s and %s, want 1", out[0].Tail, back[0].Tail, out[1].Tail, back[1].Tail)
	}

	far, home := legsOf(m, "ZY", "AAA", "CCC"), legsOf(m, "ZY", "CCC", "AAA")
	if len(far) != 2 || len(home) != 2 {
		t.Fatalf("%d flights from AAA to CCC and %d back, want 2 and 2", len(far), len(home))
	}
	types, days := map[string]int{}, map[string]string{}
	for _, f := range far {
		types[f.Equipment]++
		days[f.Equipment] = f.Days
		if f.BlockMin != 102 {
			t.Errorf("%s%s from AAA to CCC has %d minutes of block time, want 102", f.Carrier, f.Number, f.BlockMin)
		}
	}
	// The record's rule gives the days to the first rotation of the day,
	// which is the A320 (typesFor).
	if types["320"] != 1 || types["73H"] != 1 || days["320"] != "13457" || days["73H"] != "" {
		t.Errorf("AAA-CCC has the types %v and the days %v, want 1 of each, the A320 on 5 days", types, days)
	}
	// The 737-800 flies each day. It leaves the runway of AAA at 12:00
	// UTC in August: 11:49 at the gate, 13:49 in AAA, 13:50 in steps of
	// 5, minute 770. It lands at 872 and has had its turn at 922, which
	// is 925 in steps of 5. The A320 left at minute 350, landed at 452
	// and had its turn at 502, which is 505: the minute 475 of the tables
	// is 30 minutes before that, and is its flight back. The flight back
	// of the 737-800 leaves at the other minute of the tables, 930.
	for _, f := range append(far, home...) {
		if f.Equipment != "73H" {
			continue
		}
		if want := map[string]int{"AAA": 770, "CCC": 930}[f.From]; wrapDay(f.DepMin) != want {
			t.Errorf("the 737-800 from %s leaves at %d, want %d", f.From, wrapDay(f.DepMin), want)
		}
	}

	old, err := Compile(CompileOptions{DataDir: dir, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range old.Carriers {
		if c.Source != "" || c.Name == "Covered Airways" {
			t.Errorf("the world by the UTC clock has %s with the name %q and the source %q", c.Designator, c.Name, c.Source)
		}
	}
	if n := len(legsOf(old, "ZY", "AAA", "DDD")); n != 1 {
		t.Errorf("the world by the UTC clock has %d flights of ZY from AAA to DDD, want the 1 of the 2014 file", n)
	}
	if n := len(legsOf(old, "ZY", "AAA", "CCC")); n != 0 {
		t.Errorf("the world by the UTC clock has %d flights of ZY from AAA to CCC, want none", n)
	}
}

// The minutes of a pair. A list of 4 minutes for 2 rotations: the places
// 0.25 and 0.75 of the list are its second and its fourth minute. A list
// of 2 for 3 rotations: the places 1/6, 1/2 and 5/6 are the first, the
// second and the second. An airport with the clock of Accra and 11
// minutes of taxi: the runway minute 10:00 is the gate minute 09:49, and
// 09:50 in steps of 5. A runway minute of 00:05 is a gate minute of the
// day before, 23:54, and 23:55 in steps of 5.
func TestTheMinutesOfAPairOfTheTables(t *testing.T) {
	from, to := Airport{IATA: "AAA", TZ: "Africa/Accra"}, Airport{IATA: "BBB", TZ: "Africa/Accra"}
	fl := &flownTables{times: map[string][]int{"ZY/AAA/BBB": {360, 600, 900, 1200}, "ZY/BBB/AAA": {5, 700}}, perDay: map[string]int{}}
	if got := fl.gates("ZY", from, to, 2); !reflect.DeepEqual(got, []int{590, 1190}) {
		t.Errorf("2 rotations of a list of 4 leave at %v, want 590 and 1190", got)
	}
	if got := fl.gates("ZY", to, from, 3); !reflect.DeepEqual(got, []int{1435, 690, 690}) {
		t.Errorf("3 rotations of a list of 2 leave at %v, want 1435, 690 and 690", got)
	}
	if got := fl.gates("ZY", from, Airport{IATA: "CCC"}, 2); got != nil {
		t.Errorf("a pair with no minute in the tables has %v", got)
	}
}

// The minute of a flight back. The aircraft has landed and had its turn
// at minute 497, which is 500 in steps of 5. The other direction has the
// minutes 470 and 890. 470 is 30 minutes before 500: the flight back is
// that flight, and it leaves at 500. With the turn at an end at 505, 470
// is more than 30 minutes before: the flight back is the flight of 890.
// With the list used up, the flight back leaves when the turn ends. A
// minute of the day before the turn ends is a minute of the next day:
// with only 100 in the list and the turn at an end at 1,300, the flight
// back leaves at 1,540, and with the turn at an end at 2,900 it leaves at
// 2,980, 2 days after the minute 100.
func TestTheFlightBackOfARotationOfTheTables(t *testing.T) {
	list := []int{470, 890}
	if got := backMinute(&list, 497); got != 500 || !reflect.DeepEqual(list, []int{890}) {
		t.Errorf("the flight back leaves at %d and the list is %v, want 500 and the minute 890 left", got, list)
	}
	list = []int{470, 890}
	if got := backMinute(&list, 505); got != 890 || !reflect.DeepEqual(list, []int{470}) {
		t.Errorf("the flight back leaves at %d and the list is %v, want 890 and the minute 470 left", got, list)
	}
	list = nil
	if got := backMinute(&list, 497); got != 500 {
		t.Errorf("with no minute in the list the flight back leaves at %d, want 500", got)
	}
	list = []int{100}
	if got := backMinute(&list, 1300); got != 1540 {
		t.Errorf("the flight back leaves at %d, want 1540", got)
	}
	list = []int{100}
	if got := backMinute(&list, 2900); got != 2980 {
		t.Errorf("the flight back leaves at %d, want 2980", got)
	}
}

// tabled is the flights and the rotations of a test of the lines of the
// tables: each rotation is from AAA, whose clock is UTC, to BBB and
// back, 60 minutes each way with a turn of 50 at BBB. A rotation is
// "minute", "minute quiet", "minute back" with the minute of its flight
// back, or "minute back quiet".
func tabled(rows ...string) ([]Flight, []rotation) {
	return tabledWith(60, rows...)
}

// tabledWith is tabled with another block time.
func tabledWith(block int, rows ...string) ([]Flight, []rotation) {
	var flights []Flight
	var rots []rotation
	for i, row := range rows {
		var out, back int
		p := strings.Fields(row)
		fmt.Sscan(p[0], &out)
		back = out + block + 50
		quiet := p[len(p)-1] == "quiet"
		if len(p) > 1 && p[1] != "quiet" {
			fmt.Sscan(p[1], &back)
		}
		flights = append(flights,
			Flight{Carrier: "ZZ", Number: fmt.Sprintf("%04d", 2*i+1), From: "AAA", To: "BBB", BlockMin: block, Equipment: "320", Seats: 180, KM: 600},
			Flight{Carrier: "ZZ", Number: fmt.Sprintf("%04d", 2*i+2), From: "BBB", To: "AAA", BlockMin: block, Equipment: "320", Seats: 180, KM: 600})
		rots = append(rots, rotation{out: 2 * i, back: 2*i + 1, ground: 50, fixed: true, outMin: out, backMin: back, quiet: quiet})
	}
	return flights, rots
}

func plan(flights []Flight, rots []rotation) {
	p := &localPlan{flights: flights, off: map[string]int{"AAA": 0, "BBB": 0}}
	ns := make([]int, len(rots))
	for i := range ns {
		ns[i] = i
	}
	p.flownLines(ns, rots, equipment.Network)
	assignLocal(flights, rots)
}

// The rotations of the tables that fly each day. The turn of the A320
// of a network carrier is 50 minutes.
//
// The first leaves at 600, its minute. It is back at 770, and the
// aircraft is free at 820. The second has the minute 800: the aircraft
// is free 20 minutes after it, and the rotation leaves at 820. It is
// back at 990 and the aircraft is free at 1,040. The third has the
// minute 1,005: 1,040 is 35 minutes after it, which is more than 30. It
// has 1 more aircraft and leaves at 1,005. That aircraft is free at
// 1,225.
//
// The fourth has the minute 1,220. The first aircraft is free. The
// second is free 5 minutes after the minute. The rotation takes the
// aircraft that lets it leave the soonest: the first, at 1,220. It is
// back at 1,390 and the first aircraft is free at 1,440.
//
// The fifth has the minute 1,420. The first aircraft is free 20 minutes
// after it and the second is free: the rotation takes the second, and
// leaves at 1,420.
func TestTheRotationsOfTheTablesThatFlyEachDay(t *testing.T) {
	if turn := ScheduledTurn("320", 180, equipment.Network, 600); turn != 50 {
		t.Fatalf("the turn of the A320 is %d minutes: the figures of this test are for 50", turn)
	}
	flights, rots := tabled("600", "800", "1005", "1220", "1420")
	plan(flights, rots)
	for i, want := range []int{600, 710, 820, 930, 1005, 1115, 1220, 1330, 1420, 1530} {
		if flights[i].DepMin != want {
			t.Errorf("flight %d leaves at %d, want %d", i, flights[i].DepMin, want)
		}
	}
	if flights[0].Tail != flights[2].Tail || flights[0].Tail == flights[4].Tail || flights[6].Tail != flights[0].Tail {
		t.Errorf("the 4 rotations have the aircraft %s, %s, %s and %s: want the first, the second and the fourth on 1 aircraft", flights[0].Tail, flights[2].Tail, flights[4].Tail, flights[6].Tail)
	}
}

// A rotation of the tables whose aircraft is not back in the day. The
// flight out leaves at 600 and the flight back at 1,500: the aircraft is
// at its gate at 1,560 and through its turn at 1,610, which is 1,010
// minutes after it left and more than the 960 of a line. The rotation
// has the minutes of the tables and is in no line: a rotation with the
// minute 1,590 does not wait for its aircraft, and leaves at 1,590.
func TestARotationOfTheTablesThatStandsTheNightAway(t *testing.T) {
	flights, rots := tabled("600 1500", "1590")
	plan(flights, rots)
	for i, want := range []int{600, 1500, 1590, 1700} {
		if flights[i].DepMin != want {
			t.Errorf("flight %d leaves at %d, want %d", i, flights[i].DepMin, want)
		}
	}
}

// The rotations of the tables that do not fly each day. 2 rotations fly
// each day, from 600 to 770 and from 1,200 to 1,370. The day of AAA is
// from 05:00 to 22:30: a rotation leaves from minute 300, and its flight
// back by minute 1,350. A rotation is 110 minutes to its flight back and
// 170 to the gate of AAA. The 4 quiet rotations take their times in the
// order of their minutes of the tables: 310, 330, 630 and 720.
//
// 310. Before the first rotation of the aircraft it can leave from 300
// to 380: it leaves at 380, as late as that rotation lets it. Between
// the 2 rotations it can leave from 820, when the aircraft is free, to
// 980. 380 is 70 minutes from its minute and 820 is 510. It is back at
// 550.
//
// 330. The aircraft has no time before 600 now. Between its rotations of
// 600 and 1,200 the rotation leaves when the aircraft is free, at 820.
// It is back at 990.
//
// 630. The aircraft is free at 1,040 and must leave by 980 to be back
// for its rotation of 1,200: the line has no time. The rotation has 1
// more aircraft, the second of the base, whose minute of the first wave
// is 200 minutes after 05:00: it leaves at 500, which is before its
// minute of the tables. It is back at 670.
//
// 720. The second aircraft is free at 720, and the rotation leaves then.
//
// A base with 1 rotation, quiet, with the minute 310: the minute of the
// first wave of its first aircraft is 65 minutes after 05:00, which is
// after the minute of the tables. The rotation leaves at 310.
//
// A block time of 56 minutes: the flight back leaves 106 minutes after
// the flight out, which is 110 in steps of 5, and the aircraft is at
// the gate of AAA 166 minutes after it left. Before a rotation of 600
// the quiet rotation leaves by 380: 600 less the turn of 50 and less 166
// is 384. From 380 it is back at 546, and the aircraft is free at 596.
//
// A quiet rotation with the minute 630, whose flight back left at 900 in
// the tables: the aircraft stood 160 minutes more than its turn at BBB.
// After a rotation of 600 it leaves at 820, which is not its minute. Its
// flight back then leaves when the turn ends, at 930, and not 270
// minutes after the flight out.
func TestTheRotationsOfTheTablesThatDoNotFlyEachDay(t *testing.T) {
	flights, rots := tabled("600", "1200", "630 quiet", "330 quiet", "720 quiet", "310 quiet")
	plan(flights, rots)
	for i, want := range []int{600, 710, 1200, 1310, 500, 610, 820, 930, 720, 830, 380, 490} {
		if flights[i].DepMin != want {
			t.Errorf("flight %d leaves at %d, want %d", i, flights[i].DepMin, want)
		}
	}
	first, second := flights[0].Tail, flights[4].Tail
	for i, want := range map[int]string{2: first, 6: first, 10: first, 8: second} {
		if flights[i].Tail != want || first == second {
			t.Errorf("flight %d has the aircraft %s, want %s: 2 aircraft, the second with the rotations of 500 and 720", i, flights[i].Tail, want)
		}
	}
	flights, rots = tabled("310 quiet")
	plan(flights, rots)
	if flights[0].DepMin != 310 || flights[1].DepMin != 420 {
		t.Errorf("the 1 rotation of a base leaves at %d and comes back at %d, want 310 and 420", flights[0].DepMin, flights[1].DepMin)
	}
	flights, rots = tabled("600", "630 900 quiet")
	plan(flights, rots)
	if flights[2].DepMin != 820 || flights[3].DepMin != 930 {
		t.Errorf("the quiet rotation leaves at %d and comes back at %d, want 820 and 930", flights[2].DepMin, flights[3].DepMin)
	}
	flights, rots = tabledWith(56, "600", "590 quiet")
	plan(flights, rots)
	if flights[2].DepMin != 380 || flights[3].DepMin != 490 || flights[2].Tail != flights[0].Tail {
		t.Errorf("the quiet rotation leaves at %d and comes back at %d with the aircraft %s, want 380 and 490 with %s", flights[2].DepMin, flights[3].DepMin, flights[2].Tail, flights[0].Tail)
	}
}

// The taxi times of a block time of the tables follow the departures of
// the tables at the airport. AAA has 18,746 departures in the 91 days,
// which is 206 a day: 14 minutes out and 7 in. BBB has 91, which is 1 a
// day: 11 minutes out and 5 in. With 40 minutes in the air, AAA to BBB
// is 40 + 14 + 5 = 59 minutes and BBB to AAA 40 + 11 + 7 = 58.
func TestTheTaxiTimesOfTheTables(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		flownCarriersFile: "carrier,name,country,flights,tracked,aircraft,pairs,joined,covered\nZY,Covered Airways,Testland,1000,900,3,990,980,1\n",
		flownSegmentsFile: "carrier,origin,dest,type,departures,air_minutes\nZY,AAA,BBB,320,18746,40\nZY,BBB,AAA,320,91,40\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fl, err := readFlown(dir)
	if err != nil {
		t.Fatal(err)
	}
	out, back := fl.routes["ZY"]["AAA/BBB"], fl.routes["ZY"]["BBB/AAA"]
	if out.ramp/out.departures != 59 || back.ramp/back.departures != 58 {
		t.Errorf("the block times are %v and %v, want 59 and 58", out.ramp/out.departures, back.ramp/back.departures)
	}
}

// A night rule moves a flight of the tables. Frankfurt has no take-off
// and no landing from 23:00 to 05:00, and with the room of 60 minutes
// and its 2 clocks the minutes from 20:00 to 04:00 UTC are closed. Its
// taxi times are 14 minutes out and 9 in.
//
// A flight with the gate minute 19:55 UTC would take off at 20:09. The
// nearest open minute is 19:45, from which it takes off at 19:59. Its
// flight back has the minute of the tables 22:00 UTC, 1,320. The
// aircraft lands at 1,285 and has had its turn at 1,335. From 1,335 the
// flight back would land at Frankfurt at 1,426, which is closed. It does
// not leave before 1,335: it leaves at 1,590, the first minute from
// which it lands at 04:00 or later.
//
// A flight with the gate minute 19:40 takes off at 19:54 and keeps its
// minute. A flight with the gate minute 03:30 would take off at 03:44:
// the nearest open minute is 03:50.
//
// A flight to Frankfurt with the minute 1,150 and 100 minutes of block
// time would land at 1,241. When it can leave from 1,000 the nearest
// open minute is 1,105, with a landing at 1,196. When it cannot leave
// before 1,120 it leaves at 1,590.
func TestANightRuleMovesAFlightOfTheTables(t *testing.T) {
	flights := []Flight{
		{Carrier: "ZZ", Number: "0001", From: "FRA", To: "LHR", BlockMin: 100, Equipment: "320", Seats: 180, KM: 650},
		{Carrier: "ZZ", Number: "0002", From: "LHR", To: "FRA", BlockMin: 100, Equipment: "320", Seats: 180, KM: 650},
		{Carrier: "ZZ", Number: "0003", From: "FRA", To: "LHR", BlockMin: 100, Equipment: "320", Seats: 180, KM: 650},
		{Carrier: "ZZ", Number: "0005", From: "FRA", To: "LHR", BlockMin: 100, Equipment: "320", Seats: 180, KM: 650},
	}
	p := &localPlan{flights: flights, off: map[string]int{"FRA": 60, "LHR": 0}, nights: testNights(flights)}
	p.fix(&rotation{out: 0, back: 1, ground: 50, fixed: true, outMin: 1195, backMin: 1320}, 1195, 1195)
	p.fix(&rotation{out: 2, back: -1, fixed: true, outMin: 1180}, 1180, 1180)
	p.fix(&rotation{out: 3, back: -1, fixed: true, outMin: 210}, 210, 210)
	if flights[0].DepMin != 1185 || flights[1].DepMin != 1590 || flights[2].DepMin != 1180 || flights[3].DepMin != 230 {
		t.Errorf("the flights leave at %d, %d, %d and %d, want 1185, 1590, 1180 and 230", flights[0].DepMin, flights[1].DepMin, flights[2].DepMin, flights[3].DepMin)
	}
	if early, late := p.open(&flights[1], 1150, 1000), p.open(&flights[1], 1150, 1120); early != 1105 || late != 1590 {
		t.Errorf("the flight to Frankfurt leaves at %d and at %d, want 1105 and 1590", early, late)
	}
}

// A carrier that the tables and the record both have. In the world of
// the record (recordWorld), MA flies from UAA, in the United States, to
// XDD: 730 departures each way in the record, which is 2 rotations each
// day. The tables have 455 departures each way for that pair, which is 5
// a day, and 4 runway minutes from UAA: 10:00, 14:00, 18:00 and 22:00.
// The record is a count of each flight that touches the United States:
// the pair has the 2 rotations of the record. They take their hours from
// the tables: the places 0.25 and 0.75 of the list are 14:00 and 22:00,
// and with 11 minutes of taxi the gate minutes are 13:50 and 21:50.
//
// The tables have MA from XDD to XEE, outside the United States, with
// 273 departures each way: 3 rotations each day of the A320, where the
// 2014 file had 1 of the A220-100. They have MA from UFF, in the United
// States, to XEE, which the record does not have: it is not flown.
func TestTheRecordAndTheTables(t *testing.T) {
	dir := recordWorld(t)
	files := map[string]string{
		flownCarriersFile: "carrier,name,country,flights,tracked,aircraft,pairs,joined,covered\nMA,Main Air Lines,Testland,1000,900,3,990,980,1\n",
		flownSegmentsFile: "carrier,origin,dest,type,departures,air_minutes\n" +
			"MA,UAA,XDD,320,455,180\nMA,XDD,UAA,320,455,180\n" +
			"MA,XDD,XEE,320,273,70\nMA,XEE,XDD,320,273,70\n" +
			"MA,UFF,XEE,320,273,70\nMA,XEE,UFF,320,273,70\n",
		flownTimesFile: "carrier,origin,dest,minutes\nMA,UAA,XDD,1000 1400 1800 2200\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := Compile(CompileOptions{DataDir: dir, Seed: 1, Clock: ClockLocal})
	if err != nil {
		t.Fatal(err)
	}
	long := legsOf(m, "MA", "UAA", "XDD")
	if len(long) != 2 || wrapDay(long[0].DepMin) != 830 || wrapDay(long[1].DepMin) != 1310 {
		t.Errorf("MA from UAA to XDD: %d flights at %v, want 2 at 830 and 1310", len(long), minutesOf(long))
	}
	for _, f := range long {
		if f.Equipment == "320" {
			t.Errorf("MA%s from UAA to XDD has the A320 of the tables, want a type of the record", f.Number)
		}
	}
	short := legsOf(m, "MA", "XDD", "XEE")
	if len(short) != 3 || short[0].Equipment != "320" {
		t.Errorf("MA from XDD to XEE: %d flights, want 3 of the A320", len(short))
	}
	if n := len(legsOf(m, "MA", "UFF", "XEE")) + len(legsOf(m, "MA", "XEE", "UFF")); n != 0 {
		t.Errorf("MA has %d flights between UFF and XEE, want none", n)
	}
}

func minutesOf(flights []Flight) []int {
	var out []int
	for _, f := range flights {
		out = append(out, wrapDay(f.DepMin))
	}
	return out
}

// The tables of the data directory, in the Germany of the world. The
// table of the segments has 1,150 departures of Lufthansa from Frankfurt
// to Munich in the 91 days and 1,127 from Munich: 12.5 a day, which is
// 12 rotations each day and 1 that does not fly each day. The table of
// the times has 13 runway minutes from Frankfurt, the first at 05:30 UTC
// and the last at 20:36 UTC.
//
// Frankfurt has 14 minutes of taxi out, and its clock is 1 hour later
// in the season of the schedule: the runway minute 06:33 UTC is the gate
// minute 07:19 UTC of the schedule, and 07:20 in steps of 5. A flight
// that flies each day leaves at its minute or up to 60 minutes after it
// (flown.go). The night rule of Frankfurt closes the last of the 13
// minutes, and 1 of the 13 is the minute of the rotation that does not
// fly each day: 11 of the other 12 minutes have a flight of their own
// that flies each day.
func TestLufthansaFliesTheHoursOfTheTables(t *testing.T) {
	m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Clock: ClockLocal, Countries: []string{"Germany"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range m.Carriers {
		if c.Designator == "LH" && c.Source != FlownSource {
			t.Errorf("Lufthansa has its routes from %q, want the tables", c.Source)
		}
	}
	flights := legsOf(m, "LH", "FRA", "MUC")
	if back := legsOf(m, "LH", "MUC", "FRA"); len(flights) != 13 || len(back) != 13 {
		t.Fatalf("Lufthansa has %d flights from Frankfurt to Munich and %d back, want 13 and 13", len(flights), len(back))
	}
	var each []int
	for _, f := range flights {
		if f.Days == "" {
			each = append(each, wrapDay(f.DepMin))
		}
	}
	if len(each) != 12 {
		t.Fatalf("%d flights from Frankfurt to Munich fly each day, want 12", len(each))
	}
	found := 0
	for _, runway := range []int{530, 633, 737, 832, 1039, 1139, 1331, 1429, 1537, 1620, 1726, 1833} {
		want := down5(runway/100*60 + runway%100 - 14 + 60 + 2)
		for i, at := range each {
			if at >= want && at <= want+60 {
				each = append(each[:i], each[i+1:]...)
				found++
				break
			}
		}
	}
	if found != 11 {
		t.Errorf("%d of the 12 minutes of the tables have a flight that flies each day, want 11: the flights with no minute leave at %v", found, each)
	}
}
