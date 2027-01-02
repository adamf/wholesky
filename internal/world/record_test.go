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
	"github.com/adamf/wholesky/internal/refdata"
)

// recordWorld is a small world with a record of the United States.
//
// UAA, UBB and UCC are in the United States, 5 and 9 degrees of
// longitude from UAA on the equator. XDD and XEE are outside it, at 20
// and 30 degrees. UFF, at 15 degrees, is in the United States. So is
// UGG, at 25 degrees, by its country in the airport file: the record
// does not have it.
//
// The 2014 file has 1 carrier, MA, with 5 pairs: UAA-UBB, UAA-XDD,
// UBB-UCC, XDD-XEE and UGG-XEE.
//
// The record, in departures of the 12 months each way:
//
//	MA UAA-UBB 73H 1,460, 75 minutes ramp to ramp out and 85 back
//	HW UAA-UBB 73H   365, the same minutes
//	SP UAA-UBB 73H   730
//	RG UAA-UBB CR7 1,460
//	MA UAA-XDD 73H 500 out and 480 back, 221 230 out and 250 back
//	RJ UBB-UCC CR7   365
//	MA UAA-UCC 73H   950
//	RG UAA-UCC CR7   730
//	RG UBB-UCC CR7   365
//	NW UBB-UCC 73H   730
//	RG UFF-XDD CR7   365
//	LNY UAA-UBB CNC  365, a carrier with a code of 3 characters
//	TH UAA-UBB 73H   100, which is 0.27 of a flight a day
//
// The table of the selling carriers has RG from UAA to UBB with 30
// flights for MA and 10 for OB, and between UAA and UCC with 60 for MA
// each way. It has 500 flights of RG for OB between 2 airports that are
// not in the world: OB sells the most of RG's flights. It has no flight
// of RJ. The table of the operators has RJ: it flies for MA.
//
// The status table: SP ceased in May 2026. HW merged into MA in April
// 2026. NW ceased in March 2015: that row is about an older holder of
// the code.
func recordWorld(t *testing.T) string {
	dir := localData(t,
		[]string{"UAA 0 0 Africa/Accra", "UBB 0 5 Africa/Accra", "UCC 0 9 Africa/Accra",
			"XDD 0 20 Africa/Accra", "XEE 0 30 Africa/Accra", "UFF 0 15 Africa/Accra", "UGG 0 25 Africa/Accra United_States"},
		[]string{"MA Main Air"},
		append(append(append(append(both("MA", "UAA", "UBB"), both("MA", "UAA", "XDD")...), both("MA", "UBB", "UCC")...), []string{"MA XDD XEE 221", "MA XEE XDD 221"}...), both("MA", "UGG", "XEE")...))
	seg := "carrier,origin,dest,type,departures,seats,ramp_minutes,us\n"
	row := func(carrier, a, b, typ string, out, back, seats, rampOut, rampBack int, us string) {
		flip := map[string]string{"D": "D", "O": "I"}[us]
		seg += fmt.Sprintf("%s,%s,%s,%s,%d,%d,%d,%s\n", carrier, a, b, typ, out, out*seats, out*rampOut, us)
		seg += fmt.Sprintf("%s,%s,%s,%s,%d,%d,%d,%s\n", carrier, b, a, typ, back, back*seats, back*rampBack, flip)
	}
	row("MA", "UAA", "UBB", "73H", 1460, 1460, 160, 75, 85, "D")
	row("HW", "UAA", "UBB", "73H", 365, 365, 160, 75, 85, "D")
	row("SP", "UAA", "UBB", "73H", 730, 730, 160, 75, 85, "D")
	row("RG", "UAA", "UBB", "CR7", 1460, 1460, 65, 80, 80, "D")
	row("MA", "UAA", "XDD", "73H", 500, 480, 160, 200, 200, "O")
	row("MA", "UAA", "XDD", "221", 230, 250, 109, 200, 200, "O")
	row("RJ", "UBB", "UCC", "CR7", 365, 365, 65, 60, 60, "D")
	row("MA", "UAA", "UCC", "73H", 950, 950, 160, 0, 500, "D")
	row("RG", "UAA", "UCC", "CR7", 730, 730, 65, 110, 110, "D")
	row("RG", "UBB", "UCC", "CR7", 365, 365, 65, 60, 60, "D")
	row("NW", "UBB", "UCC", "73H", 730, 730, 189, 60, 60, "D")
	row("RG", "UFF", "XDD", "CR7", 365, 365, 65, 70, 70, "O")
	row("LNY", "UAA", "UBB", "CNC", 365, 365, 9, 75, 75, "D")
	row("TH", "UAA", "UBB", "73H", 100, 100, 160, 75, 75, "D")
	files := map[string]string{
		segmentsFile:       seg,
		equipmentFile:      "code,type,rule,rows,note\n221,221,T,2,\n",
		operatorsFile:      "operator,carrier,source_url,note\nRJ,MA,https://example.org/rj,flies for MA\n",
		recordCarriersFile: "code,name,departures,t100_name\nMA,Main Air Lines,1,Main Air Lines Inc.\nRG,Regional One,1,Regional One LLC\nRJ,Regional Jay,1,Regional Jay\nOB,Other Brand,1,Other Brand\nNW,Newco Airlines,1,Newco\n",
		sellingFile:        "operator,origin,dest,carrier,flights\nRG,UAA,UBB,MA,30\nRG,UAA,UBB,OB,10\nRG,UAA,UCC,MA,60\nRG,UCC,UAA,MA,60\nRG,XXA,XXB,OB,500\n",
		statusFile: "code,name,status,date,successor_code,successor_name,note,source_url\n" +
			"MA,Main Air,flying,,,,known,\nSP,Spent Air,ceased,2026-05,,,ended,https://example.org/sp\n" +
			"HW,Hawk Air,merged,2026-04,MA,Main Air,one certificate,https://example.org/hw\nNW,Old Northwest,ceased,2015-03,,,an older holder,https://example.org/nw\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The schedule of the record, worked by hand.
//
// MA between UAA and UBB: its own 1,460 departures and the 365 of HW,
// which merged into it: 1,825, which is 5 a day. 5 rotations of a
// 737-800, with 80 minutes of block time from UAA and 90 back: the 75
// and the 85 minutes ramp to ramp of the record are flown minutes, and
// the schedule has the allowance of 5 of the distance on them. Each
// block of this test has its allowance: 5 minutes, and 4 between UBB and
// UCC, which are under 500 km apart. Until 1 January 2027 a block was
// the minutes of the record. The seats are those of the layout, 172, and
// not the 160 of the record.
//
// RG between UAA and UBB has 1,460 departures, 4 a day. 30 in 40 of its
// flights from UAA were sold by MA and 10 in 40 by OB: 3 rotations for
// MA and 1 for OB, each flown by RG, with a CRJ700 of 70 seats. The
// table has no row from UBB to UAA, and that direction has the shares of
// the other.
//
// MA between UAA and XDD: 730 departures each way, 2 a day. The 737-800
// has 980 of the 1,460 and the A220-100 480: 1.34 and 0.66 rotations.
// Each has 1. The A220-100 has no layout: it has the 109 seats of the
// record. The block time of the schedule for the type is 213 minutes
// (208 flown and 5), and the record has 200 flown: the block is 205.
//
// MA between UAA and UCC: 950 departures, 2.60 a day: 2 rotations each
// day and 1 that does not fly on a Tuesday or a Saturday. The record
// has no minutes from UAA, and 500 back, which with the 5 is more than
// 1.8 times the 121 of a Boeing 737-800 over the distance (116 flown
// and 5): both block times are the 121 of the schedule for the type.
//
// RG between UAA and UCC, 2 a day, is sold by MA. RG between UBB and
// UCC, 1 a day, is not in the table of the selling carriers: MA has the
// most of RG's flights at the 2 airports, 90 against 10, and sells it.
// RG between UFF and XDD, 1 a day: the table has no flight of RG at
// those airports, and OB, which sells the most of RG's flights, sells
// it. RJ between UBB and UCC, 1 a day, is in no row of the table of the
// selling carriers: the table of the operators says that it flies for
// MA, and MA sells it.
//
// NW between UBB and UCC: 2 a day. NW is not in the 2014 file and comes
// into the world with the name of the record. An ultra-low-cost
// carrier's 737-800 has 189 seats; NW is a network carrier and has 172.
//
// SP ceased in the months of the record and is not in the world. LNY
// has no designator of 2 characters and is not in the world. TH has no
// pair with 5/14 of a flight a day: it has no flight, and it is not a
// carrier of the world. The pair
// UBB-UCC of MA in the 2014 file is not in the record for MA's own
// aircraft, and MA does not fly it. The pair UGG-XEE touches the United
// States and is not in the record: MA does not fly it. XDD-XEE is outside the
// United States and keeps its 2014 route: 1 rotation of the type that
// the route file gives it, the A220-100. A carrier's aircraft of a type
// have 1 count of seats: the 109 of the record, as on the pair of the
// record.
func TestTheUnitedStatesIsFromTheRecord(t *testing.T) {
	m, err := Compile(CompileOptions{DataDir: recordWorld(t), Seed: 1, Clock: ClockLocal})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	days := map[string]int{}
	byTail := map[string]map[string]bool{}
	for _, f := range m.Flights {
		a, b := f.From, f.To
		if a > b {
			a, b = b, a
		}
		key := fmt.Sprintf("%s %s-%s %s/%d by %q", f.Carrier, a, b, f.Equipment, f.Seats, f.Operator)
		got[key]++
		if f.Days != "" {
			days[key+" "+f.Days]++
		}
		if byTail[f.Tail] == nil {
			byTail[f.Tail] = map[string]bool{}
		}
		byTail[f.Tail][f.Carrier+"/"+f.Operator] = true
		if (f.Operator == "") != (f.OperatorNumber == "") {
			t.Errorf("%s%s has the operator %q and the operator's number %q", f.Carrier, f.Number, f.Operator, f.OperatorNumber)
		}
	}
	want := map[string]int{
		`MA UAA-UBB 73H/172 by ""`:  10,
		`MA UAA-UBB CR7/70 by "RG"`: 6,
		`OB UAA-UBB CR7/70 by "RG"`: 2,
		`MA UAA-XDD 73H/172 by ""`:  2,
		`MA UAA-XDD 221/109 by ""`:  2,
		`MA UBB-UCC CR7/70 by "RJ"`: 2,
		`MA UAA-UCC 73H/172 by ""`:  6,
		`MA UAA-UCC CR7/70 by "RG"`: 4,
		`MA UBB-UCC CR7/70 by "RG"`: 2,
		`NW UBB-UCC 73H/172 by ""`:  4,
		`OB UFF-XDD CR7/70 by "RG"`: 2,
		`MA XDD-XEE 221/109 by ""`:  2,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the flights are %v, want %v", got, want)
	}
	if want := map[string]int{`MA UAA-UCC 73H/172 by "" 13457`: 2}; !reflect.DeepEqual(days, want) {
		t.Errorf("the flights that do not fly each day are %v, want %v", days, want)
	}
	for tail, who := range byTail {
		if len(who) != 1 {
			t.Errorf("the aircraft %s flies for %v", tail, who)
		}
	}
	for _, f := range m.Flights {
		block := map[string]int{"MA UAA>UBB ": 80, "MA UBB>UAA ": 90, "MA UAA>XDD ": 205, "MA XDD>UAA ": 205, "MA UAA>UCC ": 121, "MA UCC>UAA ": 121,
			"MA UAA>UBB RG": 85, "MA UAA>UCC RG": 115, "MA UBB>UCC RG": 64, "NW UBB>UCC ": 64, "OB UFF>XDD RG": 75}[f.Carrier+" "+f.From+">"+f.To+" "+f.Operator]
		if block != 0 && f.BlockMin != block {
			t.Errorf("%s%s %s-%s has %d minutes of block time, want %d", f.Carrier, f.Number, f.From, f.To, f.BlockMin, block)
		}
	}
	names := carrierNames(m)
	if want := map[string]string{"MA": "Main Air", "OB": "Other Brand", "NW": "Newco Airlines"}; !reflect.DeepEqual(names, want) {
		t.Errorf("the carriers are %v, want %v", names, want)
	}
	if len(m.Operators) != 2 || m.Operators[0].Designator != "RG" || m.Operators[0].Name != "Regional One" || m.Operators[0].Hub != "UAA" || m.Operators[1].Designator != "RJ" || m.Operators[1].Name != "Regional Jay" {
		t.Errorf("the operators are %+v", m.Operators)
	}
	// The operator's own numbers are 1 for each of its flights, and a
	// flight out and its flight back have 2 numbers in a row.
	var own []string
	legs := map[string]Flight{}
	for _, f := range m.Flights {
		if f.Operator == "RG" {
			own = append(own, f.OperatorNumber)
			legs[f.OperatorNumber] = f
		}
	}
	sort.Strings(own)
	if len(own) != 16 || own[0] != "0001" || own[15] != "0016" {
		t.Errorf("the numbers of the operator are %v", own)
	}
	for i := 0; i+1 < len(own); i += 2 {
		if out, back := legs[own[i]], legs[own[i+1]]; out.From != back.To || out.To != back.From || out.Carrier != back.Carrier {
			t.Errorf("the flights %s and %s of the operator are %s-%s and %s-%s", own[i], own[i+1], out.From, out.To, back.From, back.To)
		}
	}
	// The schedule by the UTC clock does not read the record.
	old, err := Compile(CompileOptions{DataDir: recordWorld(t), Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	// MA has 2 routes from UAA, from UBB, from XDD and from XEE: 2
	// rotations between UAA and UBB, between UAA and XDD and between XDD
	// and XEE, and 1 on each of the 2 other pairs.
	if got := carrierNames(old); len(got) != 1 || len(old.Flights) != 16 || len(old.Operators) != 0 {
		t.Errorf("the world by the UTC clock has the carriers %v, %d flights and %d operators", got, len(old.Flights), len(old.Operators))
	}
}

// The flights a day of a pair of the record. 365 departures each way
// are 1 a day.
//
//	1,044 each way are 2.860 a day: the rest is 6/7 or more, 3 each day.
//	1,040 are 2.849: 2 each day and 1 on 5 days of 7.
//	131 are 0.359: 1 rotation on 5 days of 7.
//	130 are 0.356: less than 5/14, and the pair is not in the schedule.
//	1,460 out and 1,095 back are 3.5 a day: 3 and 1 on 5 days.
//	A pair that the record has in 1 direction: 548 are 1.501, 2 a day,
//	and 547 are 1.499, 1 a day.
func TestTheFlightsADayOfAPairOfTheRecord(t *testing.T) {
	seg := func(n float64) *segment { return &segment{departures: n} }
	for _, c := range []struct {
		out, back *segment
		daily     int
		quiet     bool
	}{
		{seg(365), seg(365), 1, false}, {seg(1044), seg(1044), 3, false}, {seg(1040), seg(1040), 2, true},
		{seg(131), seg(131), 0, true}, {seg(130), seg(130), 0, false}, {seg(1460), seg(1095), 3, true},
		{seg(548), nil, 2, false}, {seg(547), nil, 1, false},
	} {
		if daily, quiet := rotationsOf(c.out, c.back); daily != c.daily || quiet != c.quiet {
			t.Errorf("%v departures out: %d rotations each day and quiet %v, want %d and %v", c.out.departures, daily, quiet, c.daily, c.quiet)
		}
	}
}

// The types of a pair of the record. 10 rotations of a pair with 700
// departures of the 737-800, 250 of the A320 and 50 of the A319: 7.0,
// 2.5 and 0.5, which are 7, 2 and 0 and 1 more by the largest rest. The
// A319 and the A320 have the same rest, and the A319 is first by its
// code. The types take the rotations in turn.
//
// 3 rotations with 2 types that have the same departures: 1.5 each, and
// the first by its code has 2.
func TestTheTypesOfAPairOfTheRecord(t *testing.T) {
	out := &segment{types: map[string]float64{"73H": 400, "320": 250}}
	back := &segment{types: map[string]float64{"73H": 300, "319": 50}}
	if got, want := typesFor(10, out, back), strings.Fields("319 320 73H 320 73H 73H 73H 73H 73H 73H"); !reflect.DeepEqual(got, want) {
		t.Errorf("the types are %v, want %v", got, want)
	}
	if got, want := typesFor(3, &segment{types: map[string]float64{"E75": 10, "CR9": 10}}, nil), []string{"CR9", "E75", "CR9"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the types are %v, want %v", got, want)
	}
}

// The block time of the record. 1,000 kilometres have 122 minutes for an
// Airbus A320 in a schedule: 42.5 minutes and 1,000 km at 808 km an hour,
// which is 74.3, are the 117 minutes flown of the table, and the
// allowance of 1,000 km is 5. The mean ramp minutes of a record are flown
// minutes too, and its scheduled block is that mean and the same 5: 120
// minutes flown are a block of 125. The block of a record is taken from
// 0.6 to 1.8 of the 122, which is 73.2 to 219.6: a mean of 69 gives 74
// and is taken, 68 gives 73 and is not, 214 gives 219, and 215 gives 220
// and is not. The kind of the carrier changes nothing.
//
// Until 1 January 2027 a record had its mean as its block (120), and the
// limits were 71 and 210 of a plain block of 117.
func TestTheBlockTimeOfTheRecord(t *testing.T) {
	for _, model := range []equipment.Model{equipment.Network, equipment.LowCost, equipment.UltraLowCost} {
		for _, c := range []struct{ ramp, departures, want int }{{120 * 50, 50, 125}, {69 * 50, 50, 74}, {68 * 50, 50, 122}, {214 * 50, 50, 219}, {215 * 50, 50, 122}, {0, 50, 122}, {100, 0, 122}, {0, 0, 122}} {
			if got := blockOf(&segment{ramp: float64(c.ramp), departures: float64(c.departures)}, "320", 1000, model); got != c.want {
				t.Errorf("%s: %d minutes in %d departures: a block time of %d, want %d", model, c.ramp, c.departures, got, c.want)
			}
		}
		if got := blockOf(nil, "320", 1000, model); got != 122 {
			t.Errorf("%s: no record: a block time of %d, want 122", model, got)
		}
	}
}

// The tables of the record in the data directory. Each type of the
// aircraft table is a type of the reference table, or none for a
// helicopter. The world of the United States by the local clock has
// Breeze and Avelo, which began after 2014, with the names of the
// record. It has no Spirit, which ceased in the months of the record,
// and no Hawaiian, whose flights are Alaska's. SkyWest flies for 4
// carriers and sells no flight of its own: it is an operator and not a
// carrier of the world.
func TestTheRecordOfTheUnitedStates(t *testing.T) {
	rows, err := readTable("../../data/t100-aircraft.csv")
	if err != nil || len(rows) != 88 {
		t.Fatalf("%d aircraft codes of the record (%v), want 88", len(rows), err)
	}
	for _, r := range rows {
		if _, ok := refdata.AircraftType(r["type"]); !ok && r["type"] != "" {
			t.Errorf("the code %s has the type %s, which the reference table does not have", r["code"], r["type"])
		}
	}
	m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Countries: []string{"United States"}, Clock: ClockLocal})
	if err != nil {
		t.Fatal(err)
	}
	names := carrierNames(m)
	if names["MX"] != "Breeze" || names["XP"] != "Avelo Airlines" || names["AA"] != "American Airlines" {
		t.Errorf("Breeze is %q, Avelo %q and American %q", names["MX"], names["XP"], names["AA"])
	}
	for _, code := range []string{"NK", "HA", "US", "OO", "YX", "MQ"} {
		if name, ok := names[code]; ok {
			t.Errorf("%s (%s) is a carrier of the world", code, name)
		}
	}
	sold := map[string]int{}
	hawaii := 0
	for _, f := range m.Flights {
		if f.Operator == "OO" {
			sold[f.Carrier]++
		}
		if f.Carrier == "AS" && f.From == "HNL" {
			hawaii++
		}
	}
	if len(sold) != 4 || sold["UA"] < sold["DL"] || sold["DL"] < sold["AA"] || sold["AA"] < sold["AS"] || sold["AS"] == 0 {
		t.Errorf("SkyWest flies for %v", sold)
	}
	if hawaii < 50 {
		t.Errorf("Alaska has %d flights from Honolulu", hawaii)
	}
	ops := m.OperatorByCode()
	if ops["OO"].Name != "SkyWest Airlines" || ops["YX"].Name != "Republic Airline" {
		t.Errorf("the operators are %+v", m.Operators)
	}
	// An aircraft has 1 operator and 1 carrier that sells its flights, and
	// the aircraft out of the lines are by that fleet: SkyWest's Embraer
	// 175s for United have their own spares, with SkyWest as operator.
	who := map[string]string{}
	lines := map[string]map[string]bool{}
	for _, f := range m.Flights {
		if !strings.HasPrefix(f.Tail, "W"+f.Carrier) || (who[f.Tail] != "" && who[f.Tail] != f.Carrier+"/"+f.Operator) {
			t.Fatalf("the aircraft %s flies for %s and for %s/%s", f.Tail, who[f.Tail], f.Carrier, f.Operator)
		}
		who[f.Tail] = f.Carrier + "/" + f.Operator
		k := f.Carrier + "/" + f.Operator + "/" + f.Equipment
		if lines[k] == nil {
			lines[k] = map[string]bool{}
		}
		lines[k][f.Tail] = true
	}
	out := map[string]int{}
	for _, sp := range m.Spares {
		out[sp.Carrier+"/"+sp.Operator+"/"+sp.Equipment]++
	}
	for k, tails := range lines {
		if spare, check := SparesFor(len(tails)); out[k] != spare+check {
			t.Errorf("the fleet %s has %d lines and %d aircraft out of them, want %d", k, len(tails), out[k], spare+check)
		}
	}
	if len(lines["UA/OO/E75"]) < 40 || out["UA/OO/E75"] == 0 || len(lines["DL/OO/E75"]) == 0 {
		t.Errorf("SkyWest's Embraer 175s: %d lines and %d out of them for United, %d lines for Delta", len(lines["UA/OO/E75"]), out["UA/OO/E75"], len(lines["DL/OO/E75"]))
	}
	if len(m.Flights) < 20000 || len(m.Flights) > 24000 {
		t.Errorf("%d flights a day inside the United States: the record has 22,868 departures a day", len(m.Flights))
	}
}

// An aircraft flies the flights of 1 operator. The carrier's own flight
// lands at BBB at minute 700, and a flight that RG flies for it leaves
// BBB at 800 with the same type: it has another aircraft. With no
// operator the second flight has the aircraft of the first.
func TestAnAircraftFliesForOneOperator(t *testing.T) {
	legs := func(operator string) []Flight {
		return []Flight{
			{Carrier: "MA", Number: "0001", From: "AAA", To: "BBB", DepMin: 600, ArrMin: 700, BlockMin: 100, Equipment: "CR7", Seats: 70, KM: 900},
			{Carrier: "MA", Number: "0002", From: "BBB", To: "AAA", DepMin: 800, ArrMin: 900, BlockMin: 100, Equipment: "CR7", Seats: 70, KM: 900, Operator: operator},
		}
	}
	two := legs("RG")
	assignLocal(two, nil)
	if two[0].Tail != "WMA001" || two[1].Tail != "WMA002" {
		t.Errorf("the carrier's flight and the operator's flight have the aircraft %q and %q", two[0].Tail, two[1].Tail)
	}
	one := legs("")
	assignLocal(one, nil)
	if one[0].Tail != "WMA001" || one[1].Tail != "WMA001" {
		t.Errorf("2 flights of the carrier have the aircraft %q and %q", one[0].Tail, one[1].Tail)
	}
}

// The aircraft of a base that fly its lines are the aircraft of 1
// operator. 2 rotations from AAA have the same type: the carrier flies 1
// and RG the other. Each has its own aircraft, and both leave in the
// first wave at 06:05, the minute of the first aircraft of a base. With no operator 1 aircraft flies both, and the
// second rotation leaves after the first is back.
func TestTheLinesOfABaseAreOfOneOperator(t *testing.T) {
	plan := func(operator string) []Flight {
		flights := []Flight{
			{Carrier: "MA", From: "AAA", To: "BBB", BlockMin: 100, Equipment: "CR7", Seats: 70, KM: 900},
			{Carrier: "MA", From: "BBB", To: "AAA", BlockMin: 100, Equipment: "CR7", Seats: 70, KM: 900},
			{Carrier: "MA", From: "AAA", To: "CCC", BlockMin: 100, Equipment: "CR7", Seats: 70, KM: 900, Operator: operator},
			{Carrier: "MA", From: "CCC", To: "AAA", BlockMin: 100, Equipment: "CR7", Seats: 70, KM: 900, Operator: operator},
		}
		p := &localPlan{flights: flights, off: map[string]int{"AAA": 0, "BBB": 0, "CCC": 0}}
		p.lines([]int{0, 1}, []rotation{{out: 0, back: 1, ground: 50, of: 1}, {out: 2, back: 3, ground: 50, of: 1, h: 500}})
		return flights
	}
	if f := plan("RG"); f[0].DepMin != 365 || f[2].DepMin != 365 {
		t.Errorf("the rotations of 2 operators leave at %d and %d, want 365 and 365", f[0].DepMin, f[2].DepMin)
	}
	// 100 minutes out, 50 on the ground, 100 back and 50 on the ground:
	// the aircraft is free at minute 665.
	if f := plan(""); f[0].DepMin != 365 || f[2].DepMin != 665 {
		t.Errorf("the rotations of 1 carrier leave at %d and %d, want 365 and 665", f[0].DepMin, f[2].DepMin)
	}
}

// The same data and options compile the same world by the local clock
// each time: the United States, which is from the record, and a world of
// Europe, which is from the route file.
func TestTheLocalClockCompilesTheSameWorldEachTime(t *testing.T) {
	for _, countries := range [][]string{{"United States"}, {"United Kingdom", "France", "Germany"}} {
		opts := CompileOptions{DataDir: "../../data", Seed: 1, Countries: countries, Clock: ClockLocal}
		first, err := Compile(opts)
		if err != nil {
			t.Fatal(err)
		}
		for n := 0; n < 2; n++ {
			again, err := Compile(opts)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(first, again) {
				t.Fatalf("%v: 2 compilations are not the same world", countries)
			}
		}
	}
}

// A quiet rotation that stands the night away. The flight out does not
// fly on a Tuesday or a Saturday. The flight back of a rotation that
// comes back in the day has the same days. The flight back of a
// rotation with 1 night away is in the next operating day and does not
// fly on a Wednesday or a Sunday, and with 2 nights away not on a
// Thursday or a Monday. A rotation that the draw left on each day is not
// changed.
//
// A rotation whose flight back leaves 24 hours and 7 minutes after its
// flight out lands has that flight back at a minute of the day that is
// 7 minutes after the landing. It is in the next operating day: it has
// another aircraft than the flight out, which is still on the ground
// for its turn.
func TestAQuietRotationThatStandsTheNightAway(t *testing.T) {
	flights := []Flight{
		{DepMin: 1300, ArrMin: 1400}, {DepMin: 400, ArrMin: 500},
		{DepMin: 600, ArrMin: 700}, {DepMin: 800, ArrMin: 900},
		{DepMin: 1300, ArrMin: 1400}, {DepMin: 400, ArrMin: 500},
		{DepMin: 1300, ArrMin: 1400}, {DepMin: 400, ArrMin: 500},
	}
	planLocalDays(flights, []rotation{{out: 0, back: 1, quiet: true, shift: 1}, {out: 2, back: 3, quiet: true}, {out: 4, back: 5, shift: 1}, {out: 6, back: 7, quiet: true, shift: 2}}, nil)
	want := []string{"13457", "12456", "13457", "13457", "", "", "13457", "23567"}
	for i, f := range flights {
		if f.Days != want[i] {
			t.Errorf("flight %d flies on %q, want %q", i, f.Days, want[i])
		}
	}
	late := []Flight{
		{Carrier: "ZZ", Number: "0001", From: "AAA", To: "BBB", DepMin: 1160, ArrMin: 1423, BlockMin: 263, Equipment: "320", Seats: 150, KM: 3052},
		{Carrier: "ZZ", Number: "0002", From: "BBB", To: "AAA", DepMin: 1430, ArrMin: 1693, BlockMin: 263, Equipment: "320", Seats: 150, KM: 3052},
	}
	assignLocal(late, []rotation{{out: 0, back: 1, shift: 1}})
	if late[0].Tail == late[1].Tail {
		t.Errorf("a flight back 7 minutes of the day after the landing has the aircraft of the flight out")
	}
	same := []Flight{late[0], late[1]}
	same[1].DepMin, same[1].ArrMin = 1500, 1763
	if assignLocal(same, []rotation{{out: 0, back: 1}}); same[0].Tail != same[1].Tail {
		t.Errorf("a flight back in the day has another aircraft than its flight out")
	}
	for days, want := range map[string]string{"13457": "12456", "7": "1", "1234567": "1234567", "26": "37", "": ""} {
		if got := dayAfter(days); got != want {
			t.Errorf("the days after %q are %q, want %q", days, got, want)
		}
	}
}

// The days of a pair's rotation that does not fly each day: 7 times the
// rest of its flights a day, rounded. 131 departures a year each way are
// 0.359 of a flight a day: 2.51, which is 3 days. 183 are 0.501: 3.51,
// which is 4. 1,040 are 2.849: the rest is 0.849, and 5.95 is 6 days.
// 1,460 one way and 1,095 the other are 3.5 a day: 3.5 is 4 days.
func TestTheDaysOfARotationOfTheRecord(t *testing.T) {
	seg := func(n float64) *segment { return &segment{departures: n} }
	for _, c := range []struct {
		out, back float64
		want      int
	}{{131, 131, 3}, {183, 183, 4}, {1040, 1040, 6}, {1460, 1095, 4}, {220, 220, 4}, {240, 240, 5}} {
		if got := daysOf(seg(c.out), seg(c.back)); got != c.want {
			t.Errorf("%v and %v departures: %d days, want %d", c.out, c.back, got, c.want)
		}
	}
}

// The days of the quiet rotations of a carrier, by the weekdays table.
//
// ZZ has 2 rotations that fly each day and 2 quiet rotations of 4 days
// each. Its mean day has 2 + 8/7 = 3.143 rotations. Its shares of the
// days from Monday are 1.2, 0.6, 0.6, 1.2, 1.2, 0.8 and 1.4. A day needs
// 3.143 times its share: 3.771, 1.886, 1.886, 3.771, 3.771, 2.514 and
// 4.400. The first rotation takes Sunday, and then Monday,
// Thursday and Friday, which have the same need, in the order of the
// days. Those 4 days then need 1 less, and they need
// the most still: the second rotation has the same days, 1457.
//
// YY is not in the table and has the shares of all carriers: 1.0, 0.9,
// 0.9, 1.1, 1.1, 0.8 and 1.2. It has 1 rotation that flies each day and
// 2 quiet rotations with no count of days, which have 5 each. Its mean
// day has 1 + 10/7 = 2.429 rotations, and the days need 2.429, 2.186,
// 2.186, 2.671, 2.671, 1.943 and 2.914. The first rotation takes Sunday,
// Thursday, Friday, Monday and then Tuesday, which is before Wednesday:
// 12457. The days then need 1.429, 1.186, 2.186, 1.671, 1.671, 1.943 and
// 1.914: the second takes Wednesday, Saturday, Sunday, Thursday and
// Friday, 34567. Its flight back is in the next operating day and flies
// on the days after those: 14567.
//
// The order of 2 quiet rotations is that of their draws.
func TestTheDaysOfTheQuietRotationsFollowTheRecord(t *testing.T) {
	var flights []Flight
	for _, code := range []string{"ZZ", "ZZ", "ZZ", "ZZ", "YY", "YY", "YY"} {
		flights = append(flights, Flight{Carrier: code}, Flight{Carrier: code})
	}
	rots := []rotation{
		{out: 0, back: 1}, {out: 2, back: 3}, {out: 4, back: 5, quiet: true, days: 4, h: 9}, {out: 6, back: 7, quiet: true, days: 4, h: 3},
		{out: 8, back: 9}, {out: 10, back: 11, quiet: true, h: 7, shift: 1}, {out: 12, back: 13, quiet: true, h: 2},
	}
	planLocalDays(flights, rots, map[string][7]float64{
		"ZZ":        {1.2, 0.6, 0.6, 1.2, 1.2, 0.8, 1.4},
		allCarriers: {1.0, 0.9, 0.9, 1.1, 1.1, 0.8, 1.2},
	})
	want := []string{"", "", "", "", "1457", "1457", "1457", "1457", "", "", "34567", "14567", "12457", "12457"}
	for i, f := range flights {
		if f.Days != want[i] {
			t.Errorf("flight %d of %s flies on %q, want %q", i, f.Carrier, f.Days, want[i])
		}
	}
}

// The weekdays table of the data, and the schedule of the United States
// with it. The table is of the 22 dates from 1 November 2025: all
// carriers have 0.935 of their mean day on a Tuesday and 0.900 on a
// Saturday, Frontier 0.447 and 0.885, and United 0.963 and 0.921.
//
// United's flights of each day of the week in the schedule are within
// 0.01 of those parts. Frontier's rotations that fly each day are 0.61
// of its mean day, so its Tuesday and its Wednesday have no other
// flight and are over the record's 0.447 and 0.451. Its Saturday is
// between them and its other days. Until 31 December 2026 Frontier had
// 0.52 of its mean day on a Tuesday and on a Saturday, and 1.19 on a
// Wednesday.
func TestTheDaysOfTheWeekAreThoseOfTheRecord(t *testing.T) {
	table, err := readWeekdays("../../data/" + weekdaysFile)
	if err != nil || len(table) != 11 {
		t.Fatalf("the weekdays table has %d rows: %v", len(table), err)
	}
	if all, f9, ua := table[allCarriers], table["F9"], table["UA"]; all[1] != 0.935 || all[5] != 0.900 || f9[1] != 0.447 || f9[2] != 0.451 || f9[5] != 0.885 || ua[1] != 0.963 || ua[5] != 0.921 {
		t.Errorf("the table has %v for all carriers, %v for Frontier and %v for United", all, f9, ua)
	}
	for code, s := range table {
		sum := 0.0
		for _, x := range s {
			sum += x
		}
		if sum < 6.99 || sum > 7.01 {
			t.Errorf("the 7 parts of %s have the sum %.3f, want 7", code, sum)
		}
	}
	m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Countries: []string{"United States"}, Clock: ClockLocal})
	if err != nil {
		t.Fatal(err)
	}
	// A rotation that does not fly each day flies on 3, 4, 5 or 6 days.
	by, count := map[string][]Flight{}, map[int]int{}
	for _, f := range m.Flights {
		by[f.Carrier] = append(by[f.Carrier], f)
		count[f.DaysAWeek()]++
	}
	if count[3] == 0 || count[4] == 0 || count[5] == 0 || count[6] == 0 || count[1]+count[2] != 0 || count[7] == 0 {
		t.Errorf("the flights by their count of days in a week are %v", count)
	}
	parts := func(code string) (out [7]float64) {
		per, sum := Weekdays(by[code]), 0
		for _, n := range per {
			sum += n
		}
		for d, n := range per {
			out[d] = float64(n) * 7 / float64(sum)
		}
		return out
	}
	ua := parts("UA")
	for d, want := range table["UA"] {
		if ua[d] < want-0.01 || ua[d] > want+0.01 {
			t.Errorf("United has %.3f of its mean day on day %d of the week, want %.3f", ua[d], d+1, want)
		}
	}
	f9 := parts("F9")
	if f9[1] < 0.55 || f9[1] > 0.66 || f9[2] < 0.55 || f9[2] > 0.66 || f9[5] < 0.78 || f9[5] > 0.93 || f9[6] < 1.2 {
		t.Errorf("Frontier has %.3f, %.3f, %.3f and %.3f of its mean day on Tuesday, Wednesday, Saturday and Sunday", f9[1], f9[2], f9[5], f9[6])
	}
	for d := range f9 {
		if d != 1 && d != 2 && (f9[d] <= f9[1] || f9[d] <= f9[2]) {
			t.Errorf("Frontier's day %d has %.3f of its mean day, which is not over its Tuesday and its Wednesday", d+1, f9[d])
		}
	}
}
