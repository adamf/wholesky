package world

import (
	"encoding/csv"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The script of the tables, on a file of rows that the test writes. The
// test needs the `duckdb` command and `python3`, and it is skipped on a
// machine without them.
//
// Lufthansa has 1 aircraft that flies 3 times a day from Frankfurt to
// Munich, at 06:00, 10:00 and 14:00 UTC, and back at 08:00, 12:00 and
// 16:00, on each of the 91 days. Each flight is 60 minutes, with both
// ends of the track on the ground.
//
// The short day. On Saturday 1 August the file has 3 rows, where the
// middle Saturday has 6: the first flight out, the first flight back,
// and a flight at 23:00 with the callsign of the first flight of a day.
// The day is short, and its flights are in no table. The 12 other
// Saturdays have 36 departures from Frankfurt, which count 13/12 times:
// 39. With the 234 of the other 78 days the pair has 273 departures, as
// if the Saturday was whole. The row of 23:00 is not in the count of the
// rows either: the flight of 06:00 of 2 August, 7 hours after it with
// the same callsign, is a flight and not its second part.
//
// The track and the route. On each Monday a second aircraft flies from
// Frankfurt to Amsterdam and back. Both ends of the track are on the
// ground. The route of the callsign says Frankfurt to Paris: the track
// has the airports, and the pair is Frankfurt to Amsterdam. On the
// flight back the track ends near 2 airports, Frankfurt and ETOU, and
// the callsign has no route: the airport is the one with the most ends
// of Lufthansa, Frankfurt.
//
// An end by the route. On each Tuesday a third aircraft flies from
// Frankfurt to London. The track ends at 35,000 ft, and the route of the
// callsign gives London Heathrow. The track of the flight back begins at
// 30,000 ft: it has no minute of a runway, and the pair from London has
// no row in the table of the times.
//
// A flight in 2 parts. On each Wednesday a fourth aircraft flies from
// Frankfurt to Paris. The file has 2 rows with the same callsign, 40
// minutes apart: the first ends at 36,000 ft and the second begins
// there. They are 1 flight: the pair has 13 departures and not 26. It
// has no minutes in the air, because no row has both ends.
//
// A half. A fifth aircraft flies from Frankfurt to Hamburg on the first
// 7 Mondays and on 6 Saturdays that are not short. The 6 flights of a
// Saturday count 13/12 times, which is 6.5: the pair has 13.5 departures,
// and 14 in the table. The script sums whole parts of 360,360, and a half
// is 1 more.
//
// The rule in whole parts of 100. A sixth aircraft flies from Frankfurt
// to Stuttgart on 12 Fridays and to Cologne on 11 Sundays, and does not
// fly back. Each pair has less than 13 departures and is in no table of
// the pairs. Its 22 pairs of flights do not join.
//
// The days of the rule. An aircraft of Air France flies between Paris
// and Amsterdam on the 90 days that are not short: 5 flights on 45 of
// them and 4 on the other 45, which is 405 flights and 4.5 a day. That
// is 5 a day in whole parts, and Air France is covered. On the 91 days
// of the window it is 4.45 a day.
//
// On each Thursday a Boeing 777 freighter of Lufthansa flies from
// Frankfurt to Munich, and an aircraft with no callsign operator flies
// there too. Neither is in the tables.
//
// The carrier has 540 flights of the first aircraft on the 90 days that
// are not short, 26, 26 and 26 of the next 3, 13 of the fifth and 23 of
// the sixth: 654. The track has both airports for 540, 26, 13, 13 and 23
// of them: 615. The 6 aircraft have 648 pairs of flights one after the
// other. The 12 pairs of the fifth and the 22 of the sixth do not join,
// and 614 do: 94.75 in 100, which is 95 in 100 in whole parts, and the
// carrier is covered. 0.95 of 648 is 615.6.
func TestTheScriptOfTheTables(t *testing.T) {
	for _, tool := range []string{"duckdb", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("this machine has no %s", tool)
		}
	}
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "rows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	w := csv.NewWriter(f)
	w.Write([]string{"ICAO_Hex", "Reg", "AC_Type", "AC_Type_Description", "AC_Type_Detailed", "Airline", "Callsign",
		"Track_Origin_Lat", "Track_Origin_Lon", "Track_Origin_FL_Ft", "Track_Origin_DateTime_UTC", "Track_Origin_ApplicableAirports",
		"Track_Destination_Lat", "Track_Destination_Lon", "Track_Destination_FL_Ft", "Track_Destination_DateTime_UTC", "Track_Destination_ApplicableAirports",
		"Route_Validation_Based_on_Callsign"})
	row := func(day time.Time, hex, typ, det, al, cs, level, at, apts, toLevel, toAt, toApts, route string) {
		d := day.Format("2006-01-02 ")
		w.Write([]string{hex, "-", typ, "-", det, al, cs, "-", "-", level, d + at, apts, "-", "-", toLevel, d + toAt, toApts, route})
	}
	const fra, muc = "['EDDF']", "['EDDM']"
	whole, legs := 0, 0
	for i := 0; i < 91; i++ {
		day := time.Date(2026, time.June, 29, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i)
		if i != 33 {
			for j := 0; j < 5-whole%2; j++ {
				from, to, route := "['LFPG']", "['EHAM']", "LFPG-EHAM"
				if legs%2 == 1 {
					from, to, route = to, from, "EHAM-LFPG"
				}
				row(day, "kkkkk9", "A320", "A320 214", "AFR", fmt.Sprint("AFR", 100+j), "ground", fmt.Sprintf("%02d:00:00", 5+3*j), from, "ground", fmt.Sprintf("%02d:00:00", 6+3*j), to, route)
				legs++
			}
			whole++
		}
		for k := 0; k < 3; k++ {
			if day.Month() == time.August && day.Day() == 1 && k > 0 {
				row(day, "aaaaa1", "A320", "A320 214", "DLH", "DLH10", "ground", "23:00:00", fra, "ground", "23:59:00", muc, "EDDF-EDDM")
				break
			}
			row(day, "aaaaa1", "A320", "A320 214", "DLH", fmt.Sprint("DLH", 10+2*k), "ground", fmt.Sprintf("%02d:00:00", 6+4*k), fra, "ground", fmt.Sprintf("%02d:00:00", 7+4*k), muc, "EDDF-EDDM")
			row(day, "aaaaa1", "A320", "A320 214", "DLH", fmt.Sprint("DLH", 11+2*k), "ground", fmt.Sprintf("%02d:00:00", 8+4*k), muc, "ground", fmt.Sprintf("%02d:00:00", 9+4*k), fra, "EDDM-EDDF")
		}
		if (day.Weekday() == time.Monday && i < 49) || (day.Weekday() == time.Saturday && i != 33 && i < 54) {
			row(day, "ggggg7", "A320", "A320 214", "DLH", "DLH950", "ground", "13:00:00", fra, "ground", "14:00:00", "['EDDH']", "EDDF-EDDH")
		}
		if day.Weekday() == time.Friday && i >= 7 {
			row(day, "hhhhh8", "A320", "A320 214", "DLH", "DLH960", "ground", "13:00:00", fra, "ground", "13:40:00", "['EDDS']", "EDDF-EDDS")
		}
		if day.Weekday() == time.Sunday && i >= 14 {
			row(day, "hhhhh8", "A320", "A320 214", "DLH", "DLH961", "ground", "13:00:00", fra, "ground", "13:40:00", "['EDDK']", "EDDF-EDDK")
		}
		switch day.Weekday() {
		case time.Monday:
			row(day, "bbbbb2", "A320", "A320 214", "DLH", "DLH900", "ground", "07:00:00", fra, "ground", "08:10:00", "['EHAM']", "EDDF-LFPG")
			row(day, "bbbbb2", "A320", "A320 214", "DLH", "DLH901", "ground", "09:00:00", "['EHAM']", "ground", "10:10:00", "['EDDF', 'ETOU']", "nan")
		case time.Tuesday:
			row(day, "ccccc3", "A320", "A320 214", "DLH", "DLH902", "ground", "07:00:00", fra, "35000", "08:00:00", "['EGLL', 'EGKK']", "EDDF-EGLL")
			row(day, "ccccc3", "A320", "A320 214", "DLH", "DLH903", "30000", "09:30:00", "['EGLL']", "ground", "10:30:00", fra, "EGLL-EDDF")
		case time.Wednesday:
			row(day, "ddddd4", "A320", "A320 214", "DLH", "DLH904", "ground", "18:00:00", fra, "36000", "18:30:00", "['ELLX']", "EDDF-LFPG")
			row(day, "ddddd4", "A320", "A320 214", "DLH", "DLH904", "36000", "18:40:00", "['ELLX']", "ground", "19:20:00", "['LFPG']", "EDDF-LFPG")
			row(day, "ddddd4", "A320", "A320 214", "DLH", "DLH905", "ground", "20:30:00", "['LFPG']", "ground", "21:40:00", fra, "LFPG-EDDF")
		case time.Thursday:
			row(day, "eeeee5", "B77L", "777 F", "DLH", "DLH8000", "ground", "02:00:00", fra, "ground", "03:00:00", muc, "EDDF-EDDM")
			row(day, "fffff6", "C172", "-", "-", "DEABC", "ground", "11:00:00", fra, "ground", "12:00:00", muc, "nan")
		}
	}
	w.Flush()
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
	}
	run("duckdb", "-c", "copy (select * from read_csv('rows.csv', header=true, all_varchar=true)) to 'rows.parquet' (format parquet)")
	script, _ := filepath.Abs("../../scripts/adsb_table.py")
	data, _ := filepath.Abs("../../data")
	out := filepath.Join(dir, "out")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	run("python3", "-I", script, filepath.Join(dir, "rows.parquet"), data, out)
	for name, want := range map[string]string{
		flownCarriersFile: "carrier,name,country,flights,tracked,route_only,aircraft,pairs,joined,covered\n" +
			"LH,Lufthansa,Germany,654,615,0,6,648,614,1\nAF,Air France,France,405,405,0,1,404,404,1\n",
		flownSegmentsFile: "carrier,origin,dest,type,departures,air_minutes\n" +
			"LH,AMS,FRA,320,13,70\nLH,CDG,FRA,320,13,70\nLH,FRA,AMS,320,13,70\nLH,FRA,CDG,320,13,0\n" +
			"LH,FRA,HAM,320,14,60\n" +
			"LH,FRA,LHR,320,13,0\nLH,FRA,MUC,320,273,60\nLH,LHR,FRA,320,13,0\nLH,MUC,FRA,320,273,60\n",
		flownTimesFile: "carrier,origin,dest,minutes\n" +
			"LH,AMS,FRA,0900\nLH,CDG,FRA,2030\nLH,FRA,AMS,0700\nLH,FRA,CDG,1800\nLH,FRA,HAM,1300\nLH,FRA,LHR,0700\n" +
			"LH,FRA,MUC,0600 1000 1400\nLH,MUC,FRA,0800 1200 1600\n",
		"adsb-fleet.csv": "carrier,type,aircraft,flights\nLH,320,6,654\n",
	} {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		// The test holds the rows of Air France only in the table of the
		// carriers.
		got := ""
		for _, line := range strings.SplitAfter(string(b), "\n") {
			if name == flownCarriersFile || !strings.HasPrefix(line, "AF,") {
				got += line
			}
		}
		if got != want {
			t.Errorf("%s is\n%swant\n%s", name, got, want)
		}
	}
}

// The rule of coverage is in whole parts. A carrier with 1,000 flights on
// 100 days, both airports by the track for 495 of them and 945 of 1,000
// pairs that join has 49.5 and 94.5 in 100, which are 50 and 95: it is
// covered. With 494 flights by the track it has 49.4 in 100 and is not.
// With 944 pairs that join it has 94.4 in 100 and is not. A carrier with
// 450 flights on 100 days has 4.5 a day, which is 5, and is covered. With
// 449 it has 4.49 a day and is not. The test needs `python3`.
func TestTheRuleOfCoverageIsInWholeParts(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("this machine has no python3")
	}
	script, _ := filepath.Abs("../../scripts/adsb_table.py")
	code := `import importlib.util, sys
spec = importlib.util.spec_from_file_location("adsb_table", sys.argv[1])
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
print(m.covered_by(1000, 100, 495, 1000, 945), m.covered_by(1000, 100, 494, 1000, 945), m.covered_by(1000, 100, 495, 1000, 944),
      m.covered_by(450, 100, 450, 449, 449), m.covered_by(449, 100, 449, 448, 448))`
	// -B: the interpreter writes no file beside the script.
	out, err := exec.Command("python3", "-I", "-B", "-c", code, script).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got, want := string(out), "True False False True False\n"; got != want {
		t.Errorf("the rule says %q, want %q", got, want)
	}
}
