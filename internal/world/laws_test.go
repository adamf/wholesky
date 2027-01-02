package world

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/refdata"
)

// The 3 laws of an aircraft's day, on legs with hand-worked minutes. The
// minimum turn of a network carrier's Airbus A320 with 150 seats is 36
// minutes.
//
// T1 flies AAA to BBB from minute 600 to 700, and BBB to CCC from 736:
// 36 minutes after it landed, which is its turn. T2 flies the same, and
// its second leg leaves at 735: 1 minute before its turn ends (L2). T3
// lands at BBB and its next leg leaves CCC (L1). T4 flies 1,000 km in 59
// minutes, and a jet needs 60 (L3). An ATR 72 needs 1,000 x 60 / 700 =
// 85 minutes. T5 has a leg between its 2 legs that the record has as
// cancelled: the aircraft did not fly it and stays at BBB, where its
// next leg leaves. T6 has a diverted leg that ended at DDD, and its
// next leg leaves DDD. A leg with no aircraft is in no chain.
//
// T7 has a recorded leg that landed at minute 700, and then a leg with
// no record that leaves at 735, as a ferry of the compiler: that leg is
// held to the minimum turn (L2). T8 has 2 recorded legs, and the second
// left 10 minutes after the first landed: the turn of the record is a
// fact, and T8 breaks no law. The first leg of T9 landed 20 minutes
// late by the record, at 720, and its second leg left at 715 (L2).
func TestTheLawsOfAnAircraftsDay(t *testing.T) {
	leg := func(tail, number, from, to string, dep, block, km int) Flight {
		return Flight{Carrier: "ZZ", Number: number, Tail: tail, From: from, To: to, DepMin: dep, ArrMin: dep + block, BlockMin: block, KM: km, Equipment: "320", Seats: 150}
	}
	if turn := equipment.MinimumTurn("320", 150, equipment.Network, 800); turn != 36 {
		t.Fatalf("the minimum turn is %d minutes, want 36", turn)
	}
	cancelled := leg("T5", "0052", "BBB", "CCC", 800, 100, 800)
	cancelled.Actual = &Actual{Cancelled: true}
	diverted := leg("T6", "0061", "AAA", "BBB", 600, 100, 800)
	diverted.Actual = &Actual{Diverted: true, DivertedTo: "DDD", EndedAt: "DDD"}
	prop := leg("", "0071", "AAA", "BBB", 600, 84, 1000)
	prop.Equipment, prop.Seats = "AT7", 70
	recorded := func(f Flight, late int) Flight {
		f.Actual = &Actual{DepDelay: late, ArrDelay: late}
		return f
	}
	m := &Manifest{Flights: []Flight{
		leg("T1", "0012", "BBB", "CCC", 736, 100, 800), leg("T1", "0011", "AAA", "BBB", 600, 100, 800),
		leg("T2", "0021", "AAA", "BBB", 600, 100, 800), leg("T2", "0022", "BBB", "CCC", 735, 100, 800),
		leg("T3", "0031", "AAA", "BBB", 600, 100, 800), leg("T3", "0032", "CCC", "AAA", 900, 100, 800),
		leg("T4", "0041", "AAA", "EEE", 600, 59, 1000), leg("T4", "0042", "EEE", "AAA", 700, 60, 1000),
		leg("T5", "0051", "AAA", "BBB", 600, 100, 800), cancelled, leg("T5", "0053", "BBB", "AAA", 1000, 100, 800),
		diverted, leg("T6", "0062", "DDD", "AAA", 900, 100, 800),
		prop, leg("", "0072", "CCC", "AAA", 600, 100, 800),
		recorded(leg("T7", "0081", "AAA", "BBB", 600, 100, 800), 0), leg("T7", "0082", "BBB", "CCC", 735, 100, 800),
		recorded(leg("T8", "0091", "AAA", "BBB", 600, 100, 800), 0), recorded(leg("T8", "0092", "BBB", "CCC", 710, 100, 800), 0),
		recorded(leg("T9", "0101", "AAA", "BBB", 600, 100, 800), 20), recorded(leg("T9", "0102", "BBB", "CCC", 715, 100, 800), 0),
	}}
	got := map[string]laws.Law{}
	for _, b := range LineLaws(m) {
		got[b.Subject] = b.Law
		if b.Text == "" {
			t.Errorf("the violation of %s has no text: %+v", b.Subject, b)
		}
	}
	// The subject of a violation of L1 or L2 is the aircraft, and of L3
	// the leg: its flight and its origin.
	want := map[string]laws.Law{"T2": LawTime, "T3": LawPlace, "ZZ0041/AAA": LawSpeed, "ZZ0071/AAA": LawSpeed, "T7": LawTime, "T9": LawTime}
	if len(got) != len(want) {
		t.Errorf("the breaches are %v, want %v", got, want)
	}
	for subject, law := range want {
		if got[subject] != law {
			t.Errorf("%s breaks %q, want %s", subject, got[subject], law)
		}
	}
	if by, subjects := LawCount(LineLaws(m)); by[LawPlace] != 1 || by[LawTime] != 3 || by[LawSpeed] != 2 || subjects != 6 {
		t.Errorf("the count is %v on %d subjects, want 1, 3 and 2 on 4 aircraft and 2 legs", by, subjects)
	}
}

// smallRecord is 1 date of a record of a test: 25 flights of United on
// 11 tail numbers. A row is the tail, the flight, the 2 airports, the
// local time of departure, the minutes, the miles, and then C for a
// cancelled flight, the airport of a diversion, or the minutes that the
// flight left and landed late, as +180.
const smallRecord = `N1 1 DEN ORD 0700 150 888
N1 2 ORD DEN 1200 170 888
N1 3 DEN LAX 1800 150 862
N2 4 LAX SFO 0800 90 337
N2 5 PHX LAX 1500 90 370
N3 6 SEA DEN 0900 150 1024
N3 7 DEN ORD 1220 150 888
N4 8 ORD DEN 0800 170 888
N4 9 DEN PHX 1200 110 602 C
N4 10 PHX DEN 1500 110 602 C
N4 11 DEN ORD 1800 150 888
N5 12 ORD DEN 0900 170 888
N5 13 DEN PHX 1300 110 602 C
N5 14 PHX LAX 1700 90 370
N6 15 SFO SEA 0900 120 679 PDX
N6 16 PDX SFO 1400 100 550
N7 17 LAX DEN 1000 140 862 COS
N7 18 DEN LAX 1600 150 862
N8 19 SFO DEN 1000 0 967
N9 20 LAX SEA 0700 160 954 PDX
N9 21 SFO LAX 1500 90 337
N10 22 DEN PHX 1500 110 602
N10 23 PHX DEN 1400 110 602 +180
N11 24 ORD DEN 0900 170 888
N11 25 LAX SFO 1215 90 337`

func writeRecord(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("FlightDate,IATA_Code_Marketing_Airline,Flight_Number_Marketing_Airline,IATA_Code_Operating_Airline,Tail_Number,Flight_Number_Operating_Airline,Origin,Dest,CRSDepTime,DepDelay,ArrDelay,Cancelled,CancellationCode,Diverted,CRSElapsedTime,Distance,Div1Airport\n")
	for _, line := range strings.Split(smallRecord, "\n") {
		p := strings.Fields(line)
		cancelled, diverted, to, block, late := "0.00", "0.00", "", p[5], "0.00"
		switch {
		case len(p) > 7 && p[7] == "C":
			cancelled = "1.00"
		case len(p) > 7 && p[7][0] == '+':
			late = p[7][1:] + ".00"
		case len(p) > 7:
			diverted, to = "1.00", p[7]
		}
		if block == "0" {
			block = ""
		}
		b.WriteString(strings.Join([]string{"2025-11-26", "UA", p[1], "UA", p[0], p[1], p[2], p[3], p[4], late, late, cancelled, "", diverted, block, p[6] + ".00", to}, ",") + "\n")
	}
	path := filepath.Join(t.TempDir(), "record.csv")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A recorded day in operating days, on a record of 11 tail numbers with
// 1 case each. Denver and Phoenix are 7 hours behind UTC on the date,
// Chicago 6, and the airports of the west coast 8. The minimum turn of
// the Airbus A320 is 36 minutes.
//
// The day. The aircraft of the record are in their days from minute 840,
// when N1 and N4 leave at 1400 UTC, to minute 1,650: N1 and N4 leave
// Denver at 1800, which is 0100 UTC of the next day and minute 1,500,
// and land 150 minutes later. Minute 1,650 is minute 210 of the UTC day.
// It is the first minute with no aircraft in its day, and United's day
// begins there.
//
// N1 flies Denver to Chicago at minute 840, back at 1,080, and Denver to
// Los Angeles at 1800, minute 1,500. By the UTC clock that leg has
// minute 60 and is the first of the day: the aircraft is then at Los
// Angeles when its flight to Chicago leaves Denver.
//
// N10 is a tail that flew its legs in another order than the schedule.
// Its flight from Phoenix is scheduled at minute 1,260 and its flight to
// Phoenix at 1,320, which lands at 1,430. The record has the flight from
// Phoenix 180 minutes late, at 1,440: the aircraft flew to Phoenix first.
// It keeps its name and the flight keeps minute 1,260: it is late for
// its aircraft, as the record says.
//
// N3 lands at Denver at minute 1,170 and its next flight left at 1,160:
// 2 legs in the air together, N3-2. N4 has 2 cancelled flights between 2
// flights at Denver, and is 1 aircraft. The diverted flight of N6 went
// to Portland and its next flight leaves Portland: it ended there. The
// diverted flight of N7 went to Colorado Springs and its next flight
// leaves Denver, where it was going: it came there. The flight of N8
// has no time in the record. Its 967 miles are 1,555 km, and the block
// time of a Boeing 737-800 over that distance is 41.2 + 1,555 x 60 / 802
// = 158 minutes flown, by the table of the block times, and 163 with the
// allowance of 5 of a schedule (158 until 1 January 2027). By the
// UTC clock it has 60, where a jet needs 93.
//
// 4 aircraft are at 1 airport when their next flight leaves another. N2
// lands at San Francisco at minute 1,050 and its flight leaves Phoenix
// at 1,320. The 1,049 km take 120 minutes: a ferry leaves at 1,090, when
// the turn of 36 ends, in steps of 5, and lands at 1,210, 110 minutes
// before the flight. N5 lands at Denver at 1,070, its flight to Phoenix
// is cancelled, and its next flight leaves Phoenix at 1,440: a ferry
// from 1,110 to 1,224. The diverted flight of N9 has no end in the
// record: it lands at Seattle at 1,060 by its schedule, and a ferry to
// San Francisco from 1,100 to 1,224 is before its flight of 1,380. N11
// lands at Denver at 1,070 and its next flight leaves Los Angeles at
// 1,215: the 1,387 km take 141 minutes, a ferry would land at 1,251, and
// the flight has the aircraft N11-2.
//
// Without ferries each of the 4 has an aircraft with a name of its own.
// With ferries the day has 3 ferries, with the numbers 9999, 9998 and
// 9997 in the order of the tails, no seats and no record.
func TestARecordedDayInOperatingDays(t *testing.T) {
	path := writeRecord(t)
	type leg struct {
		tail     string
		dep, arr int
	}
	want := map[string]leg{
		"0001": {"N1", 840, 990}, "0002": {"N1", 1080, 1250}, "0003": {"N1", 1500, 1650},
		"0004": {"N2", 960, 1050}, "0005": {"N2-2", 1320, 1410},
		"0006": {"N3", 1020, 1170}, "0007": {"N3-2", 1160, 1310},
		"0008": {"N4", 840, 1010}, "0009": {"N4", 1140, 1250}, "0010": {"N4", 1320, 1430}, "0011": {"N4", 1500, 1650},
		"0012": {"N5", 900, 1070}, "0013": {"N5", 1200, 1310}, "0014": {"N5-2", 1440, 1530},
		"0015": {"N6", 1020, 1140}, "0016": {"N6", 1320, 1420},
		"0017": {"N7", 1080, 1220}, "0018": {"N7", 1380, 1530},
		"0019": {"N8", 1080, 1243},
		"0020": {"N9", 900, 1060}, "0021": {"N9-2", 1380, 1470},
		"0022": {"N10", 1320, 1430}, "0023": {"N10", 1260, 1370},
		"0024": {"N11", 900, 1070}, "0025": {"N11-2", 1215, 1305},
	}
	ferries := map[string]leg{"9999": {"N2", 1090, 1210}, "9998": {"N5", 1110, 1224}, "9997": {"N9", 1100, 1224}}
	for _, with := range []bool{false, true} {
		m, err := CompileReplay(ReplayOptions{DataDir: "../../data", BTS: path, Date: "2025-11-26", Clock: ClockLocal, Ferries: with})
		if err != nil {
			t.Fatal(err)
		}
		flights := map[bool]int{false: 25, true: 28}[with]
		if m.Clock != ClockLocal || len(m.Carriers) != 1 || m.Carriers[0].DayStart != 210 || len(m.Flights) != flights {
			t.Fatalf("ferries %v: the clock is %q, and the day of %d carriers begins at %d, with %d flights", with, m.Clock, len(m.Carriers), m.Carriers[0].DayStart, len(m.Flights))
		}
		for _, f := range m.Flights {
			w, ok := want[f.Number]
			if with && (f.Number == "0005" || f.Number == "0014" || f.Number == "0021") {
				// The aircraft came by its ferry and keeps its name.
				w.tail = strings.TrimSuffix(w.tail, "-2")
			}
			if fw, is := ferries[f.Number]; is {
				if w, ok = fw, with; !f.Ferry || f.Seats != 0 || f.Actual != nil || f.Equipment != "320" || f.Carrier != "UA" {
					t.Errorf("the ferry UA%s is %+v", f.Number, f)
				}
			} else if f.Ferry {
				t.Errorf("UA%s is a ferry", f.Number)
			}
			if !ok || f.Tail != w.tail || f.DepMin != w.dep || f.ArrMin != w.arr {
				t.Errorf("ferries %v: UA%s has the aircraft %s from minute %d to %d, want %s from %d to %d", with, f.Number, f.Tail, f.DepMin, f.ArrMin, w.tail, w.dep, w.arr)
			}
			ended := ""
			if f.Number == "0015" {
				ended = "PDX"
			}
			if f.Actual != nil && f.Actual.EndedAt != ended {
				t.Errorf("UA%s ended at %q, want %q", f.Number, f.Actual.EndedAt, ended)
			}
		}
		apart, added := map[bool]int{false: 4, true: 1}[with], map[bool]int{false: 0, true: 3}[with]
		if r := m.Replay; r.Ended != 1 || r.Apart != apart || r.Tight != 1 || r.Ferries != added || r.Late != 1 || r.Tails != 11 || r.Cancelled != 3 || r.Diverted != 3 {
			t.Errorf("ferries %v, the record: %+v", with, r)
		}
		if got := LineLaws(m); len(got) != 0 {
			t.Errorf("ferries %v: the recorded day in operating days breaks a law: %+v", with, got)
		}
	}
	// By the UTC clock, which is the default, each minute is in the UTC
	// day of the date. The evening flight of N1 has minute 60, and the
	// aircraft is at Los Angeles when its flight of minute 840 leaves
	// Denver. The flight of N5 from Phoenix has minute 0 and ends at Los
	// Angeles, and its flight of minute 900 leaves Chicago. N2, N9 and N11
	// break L1 at the flight that leaves another airport, and N6 at its
	// flight from Portland: no leg ends at the airport of a diversion
	// there. N3 breaks L2 and the flight of N8 breaks L3. The evening
	// flight of N4 ends at Chicago, where its morning flight leaves: N4
	// breaks no law, and N10 flew its 2 legs in the order of the record.
	utc, err := CompileReplay(ReplayOptions{DataDir: "../../data", BTS: path, Date: "2025-11-26"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]laws.Law{}
	for _, b := range LineLaws(utc) {
		got[b.Subject] = b.Law
	}
	for tail, law := range map[string]laws.Law{"N1": LawPlace, "N2": LawPlace, "N5": LawPlace, "N6": LawPlace, "N3": LawTime, "UA0019/SFO": LawSpeed, "N9": LawPlace, "N11": LawPlace} {
		if got[tail] != law {
			t.Errorf("by the UTC clock %s breaks %q, want %s", tail, got[tail], law)
		}
	}
	if utc.Clock != "" || utc.Carriers[0].DayStart != 0 || len(got) != 8 {
		t.Errorf("by the UTC clock: clock %q, day start %d, breaches %v", utc.Clock, utc.Carriers[0].DayStart, got)
	}
}

// The whole recorded day of 26 November 2025, and the 2 compiled
// schedules. By the UTC clock 3,480 legs of the recorded day leave an
// airport at which their aircraft is not, and 69 left before the leg
// before them landed, on 3,445 of its 5,313 aircraft: each flight of the
// evening is in the morning of the UTC day. 62 of the 69 also leave an
// airport at which the aircraft is not: internal/laws holds a leg to
// each law, and such a leg breaks 2. In operating days no
// aircraft breaks a law. 56 legs are before, by the schedule, a leg that
// their aircraft flew first, and 2 diverted legs ended at the other
// airport. 126 legs leave an airport at which the aircraft is not and 3
// are in the air with the leg before: each has an aircraft with a name
// of its own, and the day has 5,442 aircraft. With ferries 95 of the
// 126 have a ferry, 34 legs have an aircraft of their own, and the day
// has 22,984 flights and 5,347 aircraft. The schedule by the UTC clock
// and the schedule by the local clock break no law.
//
// The turn of a schedule is the minimum turn of its type at the least,
// for each type of the reference table at each kind of carrier and on a
// leg of 500, 3,000 and 6,000 km. A Boeing 747-400 with 344 seats had 71
// minutes on a short leg, and its minimum is 75.
func TestNoAircraftOfAScheduleBreaksALaw(t *testing.T) {
	for _, a := range refdata.AircraftTypes() {
		for _, model := range []equipment.Model{equipment.Network, equipment.LowCost, equipment.UltraLowCost} {
			for _, km := range []int{500, 3000, 6000} {
				if turn, least := ScheduledTurn(a.IATA, a.Seats, model, km), equipment.MinimumTurn(a.IATA, a.Seats, model, km); turn < least {
					t.Errorf("the turn of a %s of a %s carrier on %d km is %d minutes, under its minimum of %d", a.IATA, model, km, turn, least)
				}
			}
		}
	}
	if turn := ScheduledTurn("744", 344, equipment.Network, 500); turn != 75 {
		t.Errorf("the turn of a 747-400 with 344 seats on a short leg is %d minutes, want 75", turn)
	}
	record := "../../data/bts/2025-11-26.csv"
	if _, err := os.Stat(record); err != nil {
		t.Skip("the record of 26 November 2025 is not in the data directory")
	}
	utc, err := CompileReplay(ReplayOptions{DataDir: "../../data", BTS: record, Date: "2025-11-26"})
	if err != nil {
		t.Fatal(err)
	}
	if by, tails := LawCount(LineLaws(utc)); by[LawPlace] != 3480 || by[LawTime] != 69 || by[LawSpeed] != 0 || tails != 3445 {
		t.Errorf("the recorded day by the UTC clock: %v on %d aircraft, want 3,480 and 69 on 3,445", by, tails)
	}
	for _, c := range []struct {
		ferries                         bool
		apart, added, aircraft, flights int
	}{{false, 126, 0, 5442, 22889}, {true, 31, 95, 5347, 22984}} {
		local, err := CompileReplay(ReplayOptions{DataDir: "../../data", BTS: record, Date: "2025-11-26", Clock: ClockLocal, Ferries: c.ferries})
		if err != nil {
			t.Fatal(err)
		}
		if got := LineLaws(local); len(got) != 0 {
			t.Errorf("ferries %v: the recorded day in operating days has %d breaches, and the first is %s", c.ferries, len(got), got[0].Text)
		}
		aircraft, ferries := map[string]bool{}, 0
		for _, f := range local.Flights {
			aircraft[f.Tail] = true
			if f.Ferry {
				ferries++
				if f.Seats != 0 || f.Actual != nil || f.Number == "" || f.Tail == "" || f.BlockMin <= 0 || f.ArrMin != f.DepMin+f.BlockMin {
					t.Errorf("the ferry %s%s is %+v", f.Carrier, f.Number, f)
				}
			}
		}
		if r := local.Replay; r.Ended != 2 || r.Apart != c.apart || r.Tight != 3 || r.Late != 56 || r.Ferries != c.added || ferries != c.added || len(aircraft) != c.aircraft || len(local.Flights) != c.flights {
			t.Errorf("ferries %v, the recorded day in operating days: %+v, %d aircraft and %d flights", c.ferries, r, len(aircraft), len(local.Flights))
		}
	}
	// The 2 compiled schedules, with the largest carriers of 1 part in 20
	// of the sky: 6,155 flights by the UTC clock and 5,480 by the local.
	for _, clock := range []string{ClockUTC, ClockLocal} {
		m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Scale: 0.05, Clock: clock})
		if err != nil {
			t.Fatal(err)
		}
		if got := LineLaws(m); len(got) != 0 {
			t.Errorf("the schedule by the %s clock has %d breaches, and the first is %s", clock, len(got), got[0].Text)
		}
	}
}
