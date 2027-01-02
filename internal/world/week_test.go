package world

import (
	"encoding/csv"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/laws"
)

// weekLegs is the flights and the rotations of a test of the week of an
// aircraft. A row is "carrier from to out back days": the minute at
// which the flight out leaves, the minute at which the flight back
// leaves, and the days of the flight out, or - for each day. Each flight
// takes 60 minutes on an Airbus A320 with 180 seats over 600 km. A
// flight back that leaves before its flight out is of the next
// operating day.
func weekLegs(rows ...string) ([]Flight, []rotation) {
	var flights []Flight
	var rots []rotation
	for i, row := range rows {
		p := strings.Fields(row)
		out, _ := strconv.Atoi(p[3])
		back, _ := strconv.Atoi(p[4])
		days := strings.Trim(p[5], "-")
		leg := func(n int, from, to string, dep int) Flight {
			return Flight{Carrier: p[0], Number: "00" + strconv.Itoa(10+2*i+n), From: from, To: to, DepMin: dep, ArrMin: dep + 60, BlockMin: 60, KM: 600, Equipment: "320", Seats: 180}
		}
		flights = append(flights, leg(0, p[1], p[2], out), leg(1, p[2], p[1], back))
		r := rotation{out: 2 * i, back: 2*i + 1, quiet: days != "", on: weekBits(days)}
		if back < out {
			r.shift = 1
		}
		if days == "" {
			r.on = 0
		}
		rots = append(rots, r)
	}
	writeDays(flights, rots)
	return flights, rots
}

// An aircraft flies 1 rotation on Monday and another on Tuesday.
//
// ZZ is a network carrier, and the turn of its Airbus A320 is 50
// minutes. 4 rotations leave AAA. The first flies on Monday, Wednesday
// and Friday, and the second on Tuesday, Thursday and Saturday: both
// leave at 600 and are back by 830. The third flies each day and leaves
// at 900. The fourth flies on Monday and Friday and leaves at 600.
//
// 1 aircraft flies the first 3: at 600 it is free on each day of the
// first rotation and on each day of the second, and at 900 it is back
// and through its turn on each day of the week. The fourth has a second
// aircraft, because the first is in the air on Monday and Friday. Until
// 1 January 2027 a line was the same on each day, and the 3 rotations of
// 600 had 3 aircraft.
//
// A fifth rotation leaves XXX on Sunday at 600. The first aircraft has
// no leg on a Sunday before 900, and it is at AAA, where each of its
// days begins: the rotation of XXX has a third aircraft.
//
// Each of the 7 lines of an aircraft is held to the laws. The 3
// aircraft break none. With the fourth rotation on the first aircraft,
// that aircraft is in the air 2 times on a Monday: it breaks L1 and L2.
func TestAnAircraftFliesOneRotationOnMondayAndAnotherOnTuesday(t *testing.T) {
	flights, rots := weekLegs(
		"ZZ AAA BBB 600 710 135",
		"ZZ AAA CCC 600 710 246",
		"ZZ AAA DDD 900 1010 -",
		"ZZ AAA EEE 600 710 15",
		"ZZ XXX YYY 600 710 7",
	)
	if turn := ScheduledTurn("320", 180, equipment.Network, 600); turn != 50 {
		t.Fatalf("the turn is %d minutes, want 50", turn)
	}
	assignLocal(flights, rots)
	first, second, third := flights[0].Tail, flights[6].Tail, flights[8].Tail
	for i, want := range []string{first, first, first, first, first, first, second, second, third, third} {
		if flights[i].Tail != want || first == second || first == third || second == third || first == "" {
			t.Errorf("flight %d (%s to %s, days %q) has the aircraft %q, want %q: 3 aircraft, the second with the rotation of Monday and Friday and the third at XXX", i, flights[i].From, flights[i].To, flights[i].Days, flights[i].Tail, want)
		}
	}
	m := &Manifest{Clock: ClockLocal, Flights: flights}
	if got := LineLaws(m); len(got) != 0 {
		t.Errorf("the 3 aircraft break a law: %v", got)
	}
	flights[6].Tail, flights[7].Tail = first, first
	by, subjects := LawCount(LineLaws(m))
	if by[laws.Place] == 0 || by[laws.OneThing] == 0 || subjects != 1 {
		t.Errorf("1 aircraft with 2 rotations at 600 on a Monday: %v on %d subjects, want L1 and L2 on 1 aircraft", by, subjects)
	}
	// 2 legs at the same minute on days that are not the same break no
	// law, and the days are read from each leg.
	flights[6].Days, flights[7].Days = "7", "7"
	if got := LineLaws(m); len(got) != 0 {
		t.Errorf("the rotation of Sunday on the first aircraft breaks a law: %v", got)
	}
}

// An aircraft that flies the flight back of a rotation that stands the
// night away begins the other days at the base of the rotation.
//
// ZZ flies a rotation from HHH to SSS on Monday, Wednesday and Friday at
// 1,300, and its flight back leaves SSS at 300 of the next day: on
// Tuesday, Thursday and Saturday. A rotation to TTT flies each day: out
// at 500 and back at 650, at HHH again at 710.
//
// 1 aircraft flies all 4 flights. On a Tuesday it begins at SSS, is at
// HHH at 360 and through its turn at 410, and flies the rotation of 500.
// On a Monday it begins at HHH, which is the base of the night
// rotation, flies the rotation of 500, and leaves for SSS at 1,300.
// With each day begun at SSS the aircraft is not at HHH on a Monday at
// 500, and the 4 flights take 2 aircraft.
func TestAnAircraftBeginsTheDayWhereItStoodTheNight(t *testing.T) {
	flights, rots := weekLegs(
		"ZZ HHH SSS 1300 300 135",
		"ZZ HHH TTT 500 650 -",
	)
	if flights[0].Days != "135" || flights[1].Days != "246" {
		t.Fatalf("the night rotation flies out on %q and back on %q, want 135 and 246", flights[0].Days, flights[1].Days)
	}
	assignLocal(flights, rots)
	for i, f := range flights {
		if f.Tail != flights[0].Tail || f.Tail == "" {
			t.Errorf("flight %d (%s to %s) has the aircraft %q, want %q: 1 aircraft", i, f.From, f.To, f.Tail, flights[0].Tail)
		}
	}
	if got := LineLaws(&Manifest{Clock: ClockLocal, Flights: flights}); len(got) != 0 {
		t.Errorf("the aircraft breaks a law: %v", got)
	}
}

// The days of the rotations of a base are level.
//
// 2 rotations of 3 and of 4 days, with the draws 10 and 20. The day of
// the base's draw is 10 less 7, which is 3: Thursday. The first has
// Thursday, Friday and Saturday, and the second the 4 other days: each
// day has 1 rotation. 7 rotations of 4 days are 28 days of rotations: 4
// on each day of the week. A rotation with no count of days has 5.
func TestTheDaysOfABaseAreLevel(t *testing.T) {
	rots := []rotation{{h: 20, days: 4}, {h: 10, days: 3}}
	levelWeek(rots, []int{0, 1})
	if a, b := weekDays(rots[1].on), weekDays(rots[0].on); a != "456" || b != "1237" {
		t.Errorf("the rotation of 3 days flies on %q and the rotation of 4 days on %q, want 456 and 1237", a, b)
	}
	rots = make([]rotation, 7)
	ns := make([]int, 7)
	for i := range rots {
		rots[i], ns[i] = rotation{h: uint32(i + 1), days: 4}, i
	}
	levelWeek(rots, ns)
	var count [7]int
	for _, r := range rots {
		for d := range count {
			if r.on&(1<<d) != 0 {
				count[d]++
			}
		}
	}
	if count != [7]int{4, 4, 4, 4, 4, 4, 4} {
		t.Errorf("7 rotations of 4 days: %v rotations on the days of the week, want 4 on each", count)
	}
	rots = []rotation{{h: 7}}
	levelWeek(rots, []int{0})
	if got := weekDays(rots[0].on); got != "12345" {
		t.Errorf("a rotation with no count of days flies on %q, want 12345", got)
	}
}

// The compiler levels the days of a base of a carrier with bases, and a
// carrier with a hub has the days of the record.
//
// easyJet (U2) is a low-cost carrier, and 2 of its quiet rotations of
// the tables leave AAA: they are level, as above. Lufthansa (LH) is a
// network carrier, and its 2 quiet rotations have the days that the
// shares of the record need. The 2 rotations fly 7 days of rotations,
// so the need of a day is its share: 1.1 on 5 days, 0.5 on a Tuesday and
// 1 on a Sunday. The rotation of 3 days has Monday, Wednesday and
// Thursday, and the need of each is then 0.1. The rotation of 4 days
// has Friday, Saturday, Sunday and Tuesday.
func TestTheDaysOfACarrierWithBasesAreLevelAtEachBase(t *testing.T) {
	var flights []Flight
	var rots []rotation
	for i, code := range []string{"U2", "U2", "LH", "LH"} {
		flights = append(flights, Flight{Carrier: code, From: "AAA", To: "BBB", Equipment: "320"}, Flight{Carrier: code, From: "BBB", To: "AAA", Equipment: "320"})
		rots = append(rots, rotation{out: 2 * i, back: 2*i + 1, quiet: true, fixed: true, days: 3 + i%2, h: uint32(10 * (i + 1))})
	}
	share := [7]float64{1.1, 0.5, 1.1, 1.1, 1.1, 1.1, 1}
	planWeek(flights, rots, map[string][7]float64{allCarriers: share})
	writeDays(flights, rots)
	for i, want := range []string{"456", "1237", "134", "2567"} {
		if got := flights[2*i].Days; got != want {
			t.Errorf("the rotation %d of %s flies on %q, want %q", i, flights[2*i].Carrier, got, want)
		}
	}
}

// A base of a carrier with bases fills the day of its aircraft.
//
// easyJet is a low-cost carrier: the turn of its Airbus A320 is 30
// minutes, at the base and at the other airport. A flight takes 60
// minutes, so a rotation is at the gate of the base again 150 minutes
// after it left it.
//
// In the tables the flight back of each rotation left 200 minutes after
// the flight out. The aircraft of a base comes back when its turn ends:
// the flight back leaves 90 minutes after the flight out.
//
// The first rotation flies each day and has the minute 360 in the
// tables. The base has no aircraft yet: it leaves at 360 and is back at
// 510. The second flies each day and has the minute 370. The aircraft
// is through its turn at 540, and the rotation leaves then: the base
// does not get 1 more aircraft while the first has the time in its day.
// It is back at 690, and the aircraft is free at 720.
//
// 2 rotations do not fly each day, and both have the minute 720: the
// first on Monday, Wednesday and Friday, the second on the 4 other days.
// Both leave at 720 with the 1 aircraft, each on its days. A third, of
// Monday and Tuesday, has the minute 720 too. The aircraft is back at
// 870 on those 2 days and through its turn at 900: the rotation leaves
// at 900.
//
// A carrier with a hub keeps the minutes of the tables for the
// rotations that fly each day: the flight back of the first leaves at
// 560, and the second rotation leaves at 370 with a second aircraft.
func TestABaseOfTheTablesFillsTheDayOfItsAircraft(t *testing.T) {
	build := func(code string, model equipment.Model) ([]Flight, []rotation) {
		var flights []Flight
		var rots []rotation
		for i, row := range []struct {
			out  int
			days string
		}{{360, ""}, {370, ""}, {720, "135"}, {720, "2467"}, {720, "12"}} {
			turn := ScheduledTurn("320", 180, model, 600)
			flights = append(flights,
				Flight{Carrier: code, Number: "00" + strconv.Itoa(10+2*i), From: "AAA", To: "BBB", BlockMin: 60, Equipment: "320", Seats: 180, KM: 600},
				Flight{Carrier: code, Number: "00" + strconv.Itoa(11+2*i), From: "BBB", To: "AAA", BlockMin: 60, Equipment: "320", Seats: 180, KM: 600})
			r := rotation{out: 2 * i, back: 2*i + 1, ground: turn, fixed: true, outMin: row.out, backMin: row.out + 200, quiet: row.days != ""}
			if r.quiet {
				r.on = weekBits(row.days)
			}
			rots = append(rots, r)
		}
		p := &localPlan{flights: flights, off: map[string]int{"AAA": 0, "BBB": 0}}
		p.flownLines([]int{0, 1, 2, 3, 4}, rots, model)
		writeDays(flights, rots)
		assignLocal(flights, rots)
		return flights, rots
	}
	flights, _ := build("U2", equipment.LowCost)
	if turn := ScheduledTurn("320", 180, equipment.LowCost, 600); turn != 30 {
		t.Fatalf("the turn is %d minutes, want 30", turn)
	}
	for i, want := range []int{360, 450, 540, 630, 720, 810, 720, 810, 900, 990} {
		if flights[i].DepMin != want || flights[i].Tail != flights[0].Tail {
			t.Errorf("flight %d (days %q) leaves at %d with the aircraft %s, want %d with %s", i, flights[i].Days, flights[i].DepMin, flights[i].Tail, want, flights[0].Tail)
		}
	}
	if got := LineLaws(&Manifest{Clock: ClockLocal, Flights: flights}); len(got) != 0 {
		t.Errorf("the aircraft of the base breaks a law: %v", got)
	}
	flights, _ = build("LH", equipment.Network)
	if flights[1].DepMin != 560 || flights[2].DepMin != 370 || flights[2].Tail == flights[0].Tail {
		t.Errorf("the flight back of a carrier with a hub leaves at %d and its second rotation at %d with the aircraft %s, want 560 and 370 with a second aircraft", flights[1].DepMin, flights[2].DepMin, flights[2].Tail)
	}
}

// europe is the countries of the carriers of Europe that the tables of
// the flights that were flown cover, and of each airport that Ryanair
// flies to.
var europe = strings.Split("Ireland,United Kingdom,Spain,Portugal,France,Italy,Germany,Poland,Belgium,Netherlands,Greece,Morocco,Malta,Croatia,Hungary,Romania,Bulgaria,Czech Republic,Slovakia,Austria,Sweden,Denmark,Norway,Finland,Lithuania,Latvia,Estonia,Cyprus,Israel,Jordan,Switzerland,Luxembourg,Serbia,Montenegro,Albania,Bosnia and Herzegovina,North Macedonia,Macedonia,Turkey,Slovenia", ",")

// The aircraft in the lines of a low-cost carrier of the tables are the
// aircraft that were seen, to 15 in 100.
//
// The tables have the aircraft that flew the flights of a carrier from
// 29 June to 27 September 2026 (data/adsb-carriers.csv): 647 of Ryanair,
// 366 of easyJet and 226 of Wizz Air. The schedule by the local clock
// of the carriers of Europe has 711, 336 and 243 in lines. Until 1
// January 2027 it had 1,114, 468 and 293: a line was the same on each
// day of the week, and a rotation left at its minute of the tables with
// 1 more aircraft when none of the base was free within 30 minutes.
//
// 2 carriers of the tables with a hub keep their lines: British Airways
// has 175 and Air France 142, where they had 178 and 141. Lufthansa has
// 227 where it had 244, and that is the room of Frankfurt and the steps
// before a ban (nightRooms, nightStep).
//
// The counts of this test are the output of the compiler, and no hand
// works them: the test prints the tails and the flights of each of the
// 6 carriers. The counts changed when the block of a leg became the
// flown figure of its type with the allowance of a schedule, which is 4
// to 8 minutes (ScheduledBlockFor, 1 January 2027). The flights of the
// week are the same, and a line has fewer of them. Ryanair has its 4,425
// flights in 711 lines where it had 694, easyJet 1,870 in 336 where it
// had 328, Wizz Air 1,347 in 243 where it had 238, Lufthansa 983 in 227
// where it had 224, and Air France 560 in 142 where it had 141. British
// Airways has 683 in 175 where it had 177: the cause of that count was
// not looked for. The lines that follow another tail were 6,817 in
// 4,186 chains, with the same 742 empty legs. With the blocks of before,
// Lufthansa had 244 lines again when Frankfurt had 60 minutes of room:
// that was not measured with the blocks of now.
func TestTheLinesOfALowCostCarrierAreTheAircraftThatWereSeen(t *testing.T) {
	m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Clock: ClockLocal, Countries: europe})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	f, err := os.Open("../../data/adsb-carriers.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows[1:] {
		seen[row[0]], _ = strconv.Atoi(row[6])
	}
	tails := map[string]map[string]bool{}
	for _, fl := range m.Flights {
		if tails[fl.Carrier] == nil {
			tails[fl.Carrier] = map[string]bool{}
		}
		tails[fl.Carrier][fl.Tail] = true
	}
	legs := map[string]int{}
	for _, fl := range m.Flights {
		legs[fl.Carrier]++
	}
	for _, code := range []string{"FR", "U2", "W6", "LH", "BA", "AF"} {
		t.Logf("%s has %d tails in lines, with %d flights of the week", code, len(tails[code]), legs[code])
	}
	for code, want := range map[string]int{"FR": 647, "U2": 366, "W6": 226} {
		got := len(tails[code])
		if seen[code] != want {
			t.Errorf("the tables have %d aircraft of %s, want %d", seen[code], code, want)
		}
		if got*100 < want*85 || got*100 > want*115 {
			t.Errorf("%s has %d aircraft in lines and the tables have %d: more than 15 in 100 apart", code, got, want)
		}
	}
	for code, want := range map[string]int{"LH": 227, "BA": 175, "AF": 142} {
		if got := len(tails[code]); got != want {
			t.Errorf("%s has %d aircraft in lines, want %d", code, got, want)
		}
	}
	if got := LineLaws(m); len(got) != 0 {
		t.Errorf("the schedule has %d violations of the laws, and the first is %s", len(got), got[0])
	}
	// An aircraft goes from line to line (follow.go), and each line of
	// the week is in a chain that closes.
	chains, broken := m.Airframes()
	aircraft := m.Aircraft()
	t.Logf("%d chains, %d lines that follow another tail, %d empty legs; aircraft %v", len(chains), len(m.Follows), len(m.Positions), map[string]int{"FR": aircraft["FR"], "U2": aircraft["U2"], "W6": aircraft["W6"], "LH": aircraft["LH"], "BA": aircraft["BA"], "AF": aircraft["AF"]})
	if len(broken) != 0 || len(m.Follows) != 7111 || len(m.Positions) != 742 || len(chains) != 4237 {
		t.Errorf("%d lines are in no chain that closes; %d lines follow another tail, with %d empty legs in %d chains, want none, 7,111, 742 and 4,237", len(broken), len(m.Follows), len(m.Positions), len(chains))
	}
	// The aircraft of a carrier are the weeks of its chains. Ryanair has
	// 711 for its 711 tails, easyJet 335 for 336 and Wizz Air 242 for
	// 243. A carrier with a hub has more aircraft than tails in this
	// schedule of Europe alone, which has no flight of it to another
	// continent: Lufthansa 240 for 227.
	for code, want := range map[string]int{"FR": 711, "U2": 335, "W6": 242, "LH": 240, "BA": 192, "AF": 151} {
		if aircraft[code] != want {
			t.Errorf("%s has %d aircraft, want %d", code, aircraft[code], want)
		}
	}
	// The manifest says that its lines are by the day of the week. The
	// day on which each flight flies is no day of these aircraft: with
	// the days taken off each flight, the aircraft break L1 and L2.
	if m.Lines != LinesByWeek {
		t.Errorf("the manifest has the lines %q, want %q", m.Lines, LinesByWeek)
	}
	each := *m
	each.Flights = append([]Flight(nil), m.Flights...)
	for i := range each.Flights {
		each.Flights[i].Days = ""
	}
	if by, _ := LawCount(LineLaws(&each)); by[laws.Place] == 0 || by[laws.OneThing] == 0 {
		t.Errorf("with each flight on 1 day the aircraft break %v, want L1 and L2: the lines are by the day of the week", by)
	}
	utc, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Countries: []string{"Ireland"}})
	if err != nil {
		t.Fatal(err)
	}
	if utc.Lines != "" {
		t.Errorf("the schedule by the UTC clock has the lines %q, want none", utc.Lines)
	}
}
