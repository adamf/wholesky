package world

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/equipment"
)

// localData writes the 3 files of a small world of a test. An airport is
// "IATA lat lon zone" or "IATA lat lon zone country", with _ for a space
// in the country. An airline is "code name", and a route "code from to"
// or "code from to equipment". It returns the directory.
func localData(t *testing.T, airports, airlines, routes []string) string {
	t.Helper()
	dir := t.TempDir()
	var a, l, r strings.Builder
	ids := map[string]int{}
	for i, line := range airports {
		p := strings.Fields(line)
		country := "Testland"
		if len(p) > 4 {
			country = strings.ReplaceAll(p[4], "_", " ")
		}
		fmt.Fprintf(&a, "%d,\"%s field\",\"%s town\",\"%s\",\"%s\",\"T%s\",%s,%s,0,0,\"N\",\"%s\"\n", i+1, p[0], p[0], country, p[0], p[0], p[1], p[2], p[3])
	}
	for i, line := range airlines {
		p := strings.SplitN(line, " ", 2)
		ids[p[0]] = i + 1
		fmt.Fprintf(&l, "%d,\"%s\",\\N,\"%s\",\"T%s\",\"\",\"Testland\",\"Y\"\n", i+1, p[1], p[0], p[0])
	}
	for _, line := range routes {
		p := strings.Fields(line)
		eq := ""
		if len(p) > 3 {
			eq = strings.Join(p[3:], " ")
		}
		fmt.Fprintf(&r, "%s,%d,%s,0,%s,0,,0,%s\n", p[0], ids[p[0]], p[1], p[2], eq)
	}
	for name, text := range map[string]string{"airports.dat": a.String(), "airlines.dat": l.String(), "routes.dat": r.String()} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// both is a route and its route back.
func both(code, a, b string) []string {
	return []string{code + " " + a + " " + b, code + " " + b + " " + a}
}

// localMinute is a UTC minute by the clock of an airport of a manifest.
func localMinute(m *Manifest, iata string, min int) int {
	return wrapDay(min + SeasonOffset(*m.ByIATA()[iata]))
}

// A carrier has 1 route between 2 airports on the equator, 11.57 degrees of
// longitude apart, and both have the clock of Tokyo: 9 hours ahead of UTC.
// The route is 1,286 kilometres and its block time is 143 minutes for
// an Airbus A320: the 138 minutes flown of the table of the block times
// (42.5 + 1,286 x 60 / 808) and the allowance of 5 of its distance. The
// carrier has no hub with banks, so its aircraft leaves the base in the
// first wave. The first aircraft of a base has minute 65 of the wave
// (TestTheFirstWaveOfABase): 06:05 by the clock of the base, which is
// 21:05 UTC, minute 1,265. It lands at minute 1,408. The flight back leaves after
// the turn, which is after the UTC midnight: its minute is over 1,440.
// The carrier's quiet minute nearest to 04:00 at the hub is 19:00 UTC,
// minute 1,140, and no aircraft is in the air then.
func TestADepartureIsByTheClockOfItsAirport(t *testing.T) {
	dir := localData(t,
		[]string{"EAA 0 135 Asia/Tokyo", "EAB 0 146.57 Asia/Tokyo"},
		[]string{"ZZ East Air"}, both("ZZ", "EAA", "EAB"))
	m, err := Compile(CompileOptions{DataDir: dir, Seed: 1, Clock: ClockLocal})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Flights) != 2 {
		t.Fatalf("%d flights, want 2", len(m.Flights))
	}
	out, back := m.Flights[0], m.Flights[1]
	if out.From != "EAA" || out.KM != 1286 || out.BlockMin != 143 {
		t.Fatalf("the flight out is %+v", out)
	}
	if out.DepMin != 1265 || out.ArrMin != 1408 {
		t.Errorf("the flight out leaves at %d and lands at %d, want 1265 and 1408", out.DepMin, out.ArrMin)
	}
	if got := localMinute(m, "EAA", out.DepMin); got != 6*60+5 {
		t.Errorf("the flight out leaves at minute %d of its airport's day, want 365", got)
	}
	turn := ScheduledTurn(out.Equipment, out.Seats, equipment.Network, out.KM)
	if back.DepMin <= 1440 || back.DepMin < out.ArrMin+turn || back.DepMin > out.ArrMin+turn+19 || back.DepMin%5 != 0 {
		t.Errorf("the flight back leaves at %d: want a minute over 1440, from %d to %d, in steps of 5", back.DepMin, out.ArrMin+turn, out.ArrMin+turn+19)
	}
	if back.ArrMin != back.DepMin+143 {
		t.Errorf("the flight back lands at %d", back.ArrMin)
	}
	// The manifest says that its clock is the local clock, and a manifest
	// of the default clock says nothing.
	if old, err := Compile(CompileOptions{DataDir: dir, Seed: 1}); err != nil || m.Clock != ClockLocal || old.Clock != "" {
		t.Errorf("the clock of the manifest is %q, and %q by default (%v)", m.Clock, old.Clock, err)
	}
	c := m.Carriers[0]
	if c.DayStart != 1140 {
		t.Errorf("the operating day begins at %d, want 1140", c.DayStart)
	}
	for _, f := range m.Flights {
		if f.DepMin < c.DayStart || f.DepMin >= c.DayStart+24*60 {
			t.Errorf("%s%s leaves at %d, outside the operating day from %d", f.Carrier, f.Number, f.DepMin, c.DayStart)
		}
	}
	if out.Tail == "" || out.Tail != back.Tail {
		t.Errorf("the 2 flights have the aircraft %q and %q", out.Tail, back.Tail)
	}
}

// A long flight has the windows of a long flight. The route is 60
// degrees of longitude on the equator: 6,953 kilometres and a block time
// of 536 minutes for a Boeing 787-9: the 528 minutes flown of the table
// (54.5 + 6,953 x 60 / 881) and the allowance of 8 of its distance. The
// clock of the west airport is UTC and the clock of the east airport is
// 4 hours ahead. The block was 528 minutes until 1 January 2027, and
// each hour below was 8 minutes another way.
//
// To the east the flight lands 536 + 240 = 776 minutes later by the
// clocks. It leaves in the morning from 06:00 to 12:00 and lands from
// 18:56 to 00:56, or it leaves in the evening from 17:00 to 23:00 and
// lands from 05:56 to 11:56.
//
// To the west the flight lands 536 - 240 = 296 minutes later by the
// clocks. No evening departure lands in a morning. The window is a
// departure from 07:05 to 12:55 and a landing from 12:01 to 17:51. An
// aircraft that is ready after 12:55 is 18 hours before the next window,
// which is more than it waits: it leaves when it has had its turn, and
// it lands in the afternoon. An aircraft that is ready in the night
// waits for the window: a departure before 06:00 is in no hour of the
// airport's day.
func TestALongFlightHasItsWindows(t *testing.T) {
	seen := map[bool]int{}
	defer func() {
		if seen[true] < 20 || seen[false] == 0 {
			t.Errorf("%d flights west left in the window and %d after it", seen[true], seen[false])
		}
	}()
	for seed := int64(1); seed <= 40; seed++ {
		dir := localData(t,
			[]string{"WAA 0 0 Africa/Accra", "WAB 0 62.53 Asia/Dubai"},
			[]string{"ZX Long Air"}, both("ZX", "WAA", "WAB"))
		m, err := Compile(CompileOptions{DataDir: dir, Seed: seed, Clock: ClockLocal})
		if err != nil {
			t.Fatal(err)
		}
		out, back := m.Flights[0], m.Flights[1]
		if out.From != "WAA" || out.KM != 6953 || out.BlockMin != 536 {
			t.Fatalf("the flight out is %+v", out)
		}
		dep, arr := localMinute(m, "WAA", out.DepMin), localMinute(m, "WAB", out.ArrMin)
		morning := dep >= 360 && dep <= 720
		evening := dep >= 1020 && dep <= 1380
		if !morning && !evening {
			t.Errorf("seed %d: the flight east leaves at minute %d of its airport's day", seed, dep)
		}
		if arr != wrapDay(dep+776) || (arr >= 60 && arr < 300) {
			t.Errorf("seed %d: the flight east lands at minute %d of its airport's day", seed, arr)
		}
		dep, arr = localMinute(m, "WAB", back.DepMin), localMinute(m, "WAA", back.ArrMin)
		turn := ScheduledTurn(out.Equipment, out.Seats, equipment.Network, out.KM)
		waited := back.DepMin - out.ArrMin
		if waited < 0 {
			waited += 24 * 60
		}
		window := dep >= 425 && dep <= 775
		atOnce := dep > 775 && dep < 900 && waited <= turn+19
		if (!window && !atOnce) || arr != dep+296 || waited < turn {
			t.Errorf("seed %d: the flight west leaves at minute %d and lands at minute %d of the airports' days, %d minutes after the flight east landed", seed, dep, arr, waited)
		}
		seen[window]++
		c := m.Carriers[0]
		for _, f := range m.Flights {
			if f.DepMin < c.DayStart || f.DepMin >= c.DayStart+24*60 {
				t.Errorf("seed %d: %s%s leaves at %d, outside the operating day from %d", seed, f.Carrier, f.Number, f.DepMin, c.DayStart)
			}
		}
	}
}

// A flight of 6,953 kilometres between 2 airports with the clock of UTC
// lands 536 minutes later by the clocks (528 until 1 January 2027, when
// a block had no allowance). It leaves in the morning from 06:00 to
// 12:55 and lands from 14:56 to 21:51, or it leaves in the evening from
// 20:05 to 23:55 and lands from 05:01 to 08:51. A departure from 13:00
// to 20:00 is in neither window: it is not in the morning, or
// it lands in the small hours.
func TestALongFlightLeavesInTheMorningOrTheEvening(t *testing.T) {
	seen := map[bool]int{}
	for seed := int64(1); seed <= 40; seed++ {
		dir := localData(t,
			[]string{"WAA 0 0 Africa/Accra", "WAC 62.53 0 Africa/Accra"},
			[]string{"ZW North Air"}, both("ZW", "WAA", "WAC"))
		m, err := Compile(CompileOptions{DataDir: dir, Seed: seed, Clock: ClockLocal})
		if err != nil {
			t.Fatal(err)
		}
		out := m.Flights[0]
		if out.From != "WAA" || out.BlockMin != 536 {
			t.Fatalf("the flight out is %+v", out)
		}
		dep := wrapDay(out.DepMin)
		morning, evening := dep >= 360 && dep <= 775, dep >= 1205 && dep <= 1435
		if !morning && !evening {
			t.Errorf("seed %d: the flight leaves at minute %d", seed, dep)
		}
		seen[morning]++
	}
	if seen[true] == 0 || seen[false] == 0 {
		t.Errorf("%d flights left in the morning and %d in the evening", seen[true], seen[false])
	}
}

// The hubs of a network carrier. The carrier has 400 departures in a
// day: 30 at AAA, which is its Hub, 20 at BBB, 19 at CCC and 331 at
// other airports, each with 1. AAA is a hub: it has 12 departures or
// more. BBB is a hub: it has 20 departures, and 20 in 400 is 5 in 100.
// CCC has 19 and is no hub. With 20 more departures at other airports
// BBB has 20 in 420, which is less than 5 in 100, and is no hub. A hub
// with 11 departures has no banks. A low-cost carrier has no hub.
func TestTheHubsOfACarrier(t *testing.T) {
	fleet := func(code string, at map[string]int, others int) []Flight {
		var out []Flight
		for apt, n := range at {
			for i := 0; i < n; i++ {
				out = append(out, Flight{Carrier: code, From: apt, To: "XXX"})
			}
		}
		for i := 0; i < others; i++ {
			out = append(out, Flight{Carrier: code, From: fmt.Sprintf("Q%02d", i%100), To: "AAA"})
		}
		// A flight of another carrier is not counted.
		return append(out, Flight{Carrier: "QQ", From: "CCC", To: "AAA"})
	}
	c := Carrier{Designator: "ZY", Hub: "AAA"}
	many := fleet("ZY", map[string]int{"AAA": 30, "BBB": 20, "CCC": 19}, 0)
	for i := 0; i < 331; i++ {
		many = append(many, Flight{Carrier: "ZY", From: fmt.Sprintf("%03d", i), To: "AAA"})
	}
	if got, want := HubsOf(many, c), (map[string]int{"AAA": 30, "BBB": 20}); !reflect.DeepEqual(got, want) {
		t.Errorf("the hubs with 400 departures are %v, want %v", got, want)
	}
	for i := 0; i < 20; i++ {
		many = append(many, Flight{Carrier: "ZY", From: fmt.Sprintf("X%02d", i), To: "AAA"})
	}
	if got, want := HubsOf(many, c), (map[string]int{"AAA": 30}); !reflect.DeepEqual(got, want) {
		t.Errorf("the hubs with 420 departures are %v, want %v", got, want)
	}
	if got := HubsOf(fleet("ZY", map[string]int{"AAA": 11}, 0), c); len(got) != 0 {
		t.Errorf("an airport with 11 departures is a hub: %v", got)
	}
	if got := HubsOf(fleet("ZY", map[string]int{"AAA": 12}, 0), c); !reflect.DeepEqual(got, map[string]int{"AAA": 12}) {
		t.Errorf("the hubs with 12 departures at the Hub are %v", got)
	}
	if got := HubsOf(fleet("FR", map[string]int{"AAA": 30, "BBB": 20}, 0), Carrier{Designator: "FR", Hub: "AAA"}); len(got) != 0 {
		t.Errorf("a low-cost carrier has the hubs %v", got)
	}
}

// The banks of a hub. A hub with 12 departures in a day has 4 banks,
// which is the least, and a wave is 15 minutes wide. The first wave of
// arrivals begins at 07:00 and the last at 22:30 - 15 - 45 - 15 = 21:15.
// The 4 are 285 minutes apart: 07:00, 11:45, 16:30 and 21:15. The wave
// of the night begins at 23:00. A wave of departures begins 15 + 45 = 60
// minutes after its wave of arrivals, and the wave of the dawn at 07:00.
//
// A hub with 230 departures has (230 + 12) / 25 = 9 banks. A wave has
// 230 / 10 = 23 flights and is 15 minutes wide. A hub with 900
// departures has 10 banks, which is the most, and a wave of 900 / 11 =
// 81 flights is 40 minutes wide.
func TestTheBanksOfAHub(t *testing.T) {
	h := newHub(12, 0)
	if want := []int{420, 705, 990, 1275, 1380}; !reflect.DeepEqual(h.arr, want) {
		t.Errorf("the waves of arrivals begin at %v, want %v", h.arr, want)
	}
	if want := []int{420, 480, 765, 1050, 1335}; !reflect.DeepEqual(h.dep, want) {
		t.Errorf("the waves of departures begin at %v, want %v", h.dep, want)
	}
	for _, c := range []struct{ departures, banks, width int }{{12, 4, 15}, {112, 4, 15}, {113, 5, 15}, {230, 9, 15}, {900, 10, 40}, {600, 10, 30}} {
		if b, w := Banks(c.departures); b != c.banks || w != c.width {
			t.Errorf("a hub with %d departures has %d banks and waves of %d minutes, want %d and %d", c.departures, b, w, c.banks, c.width)
		}
	}
}

// bankWorld is a network carrier with a hub on the equator and 12 other
// airports, each 1 degree of longitude after the one before, from 2
// degrees to 13. Each airport has the clock of UTC. The hub has 12
// departures in a day.
func bankWorld(t *testing.T, seed int64) *Manifest {
	airports := []string{"HBB 0 0 Africa/Accra"}
	var routes []string
	for i := 0; i < 12; i++ {
		code := "S" + string(rune('A'+i)) + string(rune('A'+i))
		airports = append(airports, fmt.Sprintf("%s 0 %d Africa/Accra", code, i+2))
		routes = append(routes, both("ZY", "HBB", code)...)
	}
	m, err := Compile(CompileOptions{DataDir: localData(t, airports, []string{"ZY Hub Air"}, routes), Seed: seed, Clock: ClockLocal})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Each flight from the hub leaves in a wave of departures, and each
// flight to the hub lands in a wave of arrivals. A flight that lands in
// wave k and a flight that leaves in the wave that follows are 45 to 79
// minutes apart: 45 from the end of the wave of arrivals to the start of
// the wave of departures, 15 for each wave, and 4 because a departure is
// at a minute in steps of 5. A wave of departures is 345 minutes after
// the wave of arrivals before the last, and the dawn is 480 minutes
// after the night. The connections in 45 to 180 minutes are therefore
// the pairs of 1 flight in a wave of arrivals and 1 flight in the wave
// of departures that follows, less the pairs that go back to the airport
// that they came from.
func TestTheFlightsOfAHubAreInItsBanks(t *testing.T) {
	arr, dep := []int{420, 705, 990, 1275, 1380}, []int{420, 480, 765, 1050, 1335}
	for seed := int64(1); seed <= 8; seed++ {
		m := bankWorld(t, seed)
		c := m.Carriers[0]
		if got := HubsOf(m.Flights, c); !reflect.DeepEqual(got, map[string]int{"HBB": 12}) {
			t.Fatalf("the hubs are %v", got)
		}
		if len(m.Flights) != 24 {
			t.Fatalf("%d flights", len(m.Flights))
		}
		in, out := make([][]Flight, 5), make([][]Flight, 5)
		for _, f := range m.Flights {
			wave := -1
			if f.From == "HBB" {
				at := wrapDay(f.DepMin)
				for k, d := range dep {
					if at >= d && at <= d+15 {
						wave = k
					}
				}
				if wave < 0 {
					t.Errorf("seed %d: %s%s leaves the hub at %d, in no wave of %v", seed, f.Carrier, f.Number, at, dep)
					continue
				}
				out[wave] = append(out[wave], f)
				continue
			}
			at := wrapDay(f.ArrMin)
			for k, a := range arr {
				if at >= a-4 && at <= a+15 {
					wave = k
				}
			}
			if wave < 0 {
				t.Errorf("seed %d: %s%s lands at the hub at %d, in no wave of %v", seed, f.Carrier, f.Number, at, arr)
				continue
			}
			in[wave] = append(in[wave], f)
		}
		want := 0
		for k := 0; k < 4; k++ {
			for _, a := range in[k] {
				for _, d := range out[k+1] {
					if d.To != a.From {
						want++
					}
				}
			}
		}
		pairs, arrivals := Connections(m.Flights, "ZY", "HBB", 45, 180)
		if arrivals != 12 || pairs != want || pairs == 0 {
			t.Errorf("seed %d: %d connections for %d arrivals, want %d for 12", seed, pairs, arrivals, want)
		}
		if tight, _ := Connections(m.Flights, "ZY", "HBB", 45, 79); tight != want {
			t.Errorf("seed %d: %d connections in 45 to 79 minutes, want %d", seed, tight, want)
		}
		// The flight back of a rotation lands after the flight out, the
		// turn at the other airport and its own block time.
		for i := 0; i+1 < len(m.Flights); i += 2 {
			a, b := m.Flights[i], m.Flights[i+1]
			if a.From != "HBB" {
				a, b = b, a
			}
			turn := ScheduledTurn(a.Equipment, a.Seats, equipment.Network, a.KM)
			if gap := wrapDay(b.DepMin - a.ArrMin); gap < turn {
				t.Errorf("seed %d: %s%s turns in %d minutes at %s, want %d or more", seed, b.Carrier, b.Number, gap, b.From, turn)
			}
		}
	}
}

// The count of connections. At the airport HHH the carrier has 2
// arrivals: from XXX at minute 600 and from YYY at minute 1,430. It has
// 4 departures: to XXX at 660, to YYY at 690, to ZZZ at minute 30 and to
// WWW at minute 1,490, which is minute 50 of the day.
//
// From the arrival at 600: the flight to XXX at 660 goes back where the
// passenger came from. The flight to YYY at 690 is 90 minutes later: 1
// connection. The 2 others are more than 14 hours later.
//
// From the arrival at 1,430: the flight to ZZZ is 40 minutes later,
// which is too soon. The flight to WWW is 60 minutes later, in the next
// day: 1 connection. The flights at 660 and 690 are more than 11 hours
// later.
//
// The flight of another carrier is not counted.
func TestTheConnectionsOfAnAirportAreCounted(t *testing.T) {
	flights := []Flight{
		{Carrier: "CC", From: "XXX", To: "HHH", DepMin: 500, ArrMin: 600},
		{Carrier: "CC", From: "YYY", To: "HHH", DepMin: 1330, ArrMin: 1430},
		{Carrier: "CC", From: "HHH", To: "XXX", DepMin: 660, ArrMin: 760},
		{Carrier: "CC", From: "HHH", To: "YYY", DepMin: 690, ArrMin: 790},
		{Carrier: "CC", From: "HHH", To: "ZZZ", DepMin: 30, ArrMin: 130},
		{Carrier: "CC", From: "HHH", To: "WWW", DepMin: 1490, ArrMin: 1590},
		{Carrier: "DD", From: "HHH", To: "VVV", DepMin: 700, ArrMin: 800},
	}
	if pairs, arrivals := Connections(flights, "CC", "HHH", 45, 180); pairs != 2 || arrivals != 2 {
		t.Errorf("%d connections for %d arrivals, want 2 for 2", pairs, arrivals)
	}
	if pairs, _ := Connections(flights, "CC", "HHH", 40, 180); pairs != 3 {
		t.Errorf("%d connections from 40 minutes, want 3", pairs)
	}
	if pairs, _ := Connections(flights, "CC", "HHH", 45, 89); pairs != 1 {
		t.Errorf("%d connections to 89 minutes, want 1", pairs)
	}
}

// An aircraft whose last leg lands after its day ends is not free for
// its first leg of the next day before it has landed and turned. The
// carrier's day begins at minute 240. Its flight out leaves at 600 and
// lands at 1,260. Its flight back leaves at 1,500 and lands at 2,160,
// which is minute 720 of the next day: after the flight out of that day
// leaves. 1 aircraft cannot fly both each day, so the 2 flights have 2
// aircraft.
//
// With a flight back that lands at 1,560 the aircraft is on the ground
// from minute 120 of the next day to minute 600: 1 aircraft flies both.
func TestAnAircraftIsNotInTwoDays(t *testing.T) {
	rots := []rotation{{out: 0, back: 1}}
	far := []Flight{
		{Carrier: "ZZ", Number: "0001", From: "AAA", To: "BBB", DepMin: 600, ArrMin: 1260, BlockMin: 660, Equipment: "789", Seats: 285, KM: 8000},
		{Carrier: "ZZ", Number: "0002", From: "BBB", To: "AAA", DepMin: 1500, ArrMin: 2160, BlockMin: 660, Equipment: "789", Seats: 285, KM: 8000},
	}
	assignLocal(far, rots)
	if far[0].Tail != "WZZ001" || far[1].Tail != "WZZ002" {
		t.Errorf("the flights of 2 days have the aircraft %q and %q, want 2 aircraft", far[0].Tail, far[1].Tail)
	}
	near := []Flight{
		{Carrier: "ZZ", Number: "0001", From: "AAA", To: "BBB", DepMin: 600, ArrMin: 960, BlockMin: 360, Equipment: "789", Seats: 285, KM: 4000},
		{Carrier: "ZZ", Number: "0002", From: "BBB", To: "AAA", DepMin: 1200, ArrMin: 1560, BlockMin: 360, Equipment: "789", Seats: 285, KM: 4000},
	}
	assignLocal(near, rots)
	if near[0].Tail != "WZZ001" || near[1].Tail != "WZZ001" {
		t.Errorf("the flights of 1 day have the aircraft %q and %q, want 1 aircraft", near[0].Tail, near[1].Tail)
	}
	// The turn of the type is counted: a landing at minute 590 of the
	// next day, 10 minutes before the first leg, is too late.
	tight := []Flight{
		{Carrier: "ZZ", Number: "0001", From: "AAA", To: "BBB", DepMin: 600, ArrMin: 960, BlockMin: 360, Equipment: "789", Seats: 285, KM: 4000},
		{Carrier: "ZZ", Number: "0002", From: "BBB", To: "AAA", DepMin: 1670, ArrMin: 2030, BlockMin: 360, Equipment: "789", Seats: 285, KM: 4000},
	}
	assignLocal(tight, rots)
	if tight[0].Tail == tight[1].Tail {
		t.Errorf("an aircraft that lands 10 minutes before its first leg has both flights")
	}
}

// The lines of a compiled world by the local clock. An aircraft has a
// line for each day of the week: the legs that fly on that day. No
// aircraft is in 2 places: each leg of a day begins where the leg before
// ended, after the turn of the type. The turn holds also from the last
// leg of a day to the first leg of the next day on which the aircraft
// flies. Each flight leaves in its carrier's operating day.
//
// The test compiles 2 worlds. The first is from a data directory
// without the tables of the flights that were flown (flown.go): the
// world of the route file, with the hours and the first wave that the
// compiler plans. The second is from the data directory as it is. The
// tables cover 4 of its 6 carriers: easyJet, British Airways, Air France
// and Transavia France. A flight of the tables has the hour at which it
// was flown,
// and an aircraft begins its day where the tables have its first
// flight. The hours of the airports' days are a law of the carriers of
// the route file. The first wave, and the count of the aircraft that
// end the day where they begin it, are laws of the first world only.
func TestTheLinesOfTheLocalClockHoldAcrossTheDay(t *testing.T) {
	for _, c := range []struct {
		name, dir string
		flights   int
		planned   bool
	}{
		// The world by the UTC clock has 1,389 flights. Flybe, which
		// ceased, had 103 of them, and the status table takes it out
		// (tables.go).
		{"the route file", withoutFlown(t), 1286, true},
		// The count of the flights of this world is that of the tables,
		// which the script makes again from each file: the test does not
		// hold it.
		{"the tables of the flights that were flown", "../../data", 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			linesHold(t, c.dir, c.flights, c.planned)
		})
	}
}

// withoutFlown is a data directory with each file of the data directory
// but the tables of the flights that were flown.
func withoutFlown(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files, err := os.ReadDir("../../data")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.IsDir() || strings.HasPrefix(f.Name(), "adsb-") {
			continue
		}
		from, err := filepath.Abs(filepath.Join("../../data", f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(from, filepath.Join(dir, f.Name())); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func linesHold(t *testing.T, dir string, flights int, planned bool) {
	m, err := Compile(CompileOptions{
		DataDir: dir, Seed: 1, Clock: ClockLocal,
		Countries: []string{"United Kingdom", "France"}, MaxCarriers: 6,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Flights) != flights && (flights != 0 || len(m.Flights) == 0) {
		t.Fatalf("%d flights, want %d", len(m.Flights), flights)
	}
	starts, tabled := map[string]int{}, map[string]bool{}
	for _, c := range m.Carriers {
		starts[c.Designator] = c.DayStart
		if c.DayStart < 0 || c.DayStart >= 24*60 {
			t.Errorf("the day of %s begins at %d", c.Designator, c.DayStart)
		}
		if c.Source != "" {
			tabled[c.Designator] = true
		}
	}
	if want := map[bool]int{true: 0, false: 4}[planned]; len(tabled) != want {
		t.Errorf("%d carriers have their routes from the tables, want %d: %v", len(tabled), want, tabled)
	}
	byTail := map[string][]Flight{}
	for _, f := range m.Flights {
		if ds := starts[f.Carrier]; f.DepMin < ds || f.DepMin >= ds+24*60 || f.ArrMin != f.DepMin+f.BlockMin {
			t.Errorf("%s%s leaves at %d and lands at %d: the day of its carrier begins at %d", f.Carrier, f.Number, f.DepMin, f.ArrMin, ds)
		}
		byTail[f.Tail] = append(byTail[f.Tail], f)
	}
	closed, days, first := 0, 0, map[bool]int{}
	for tail, legs := range byTail {
		sort.Slice(legs, func(a, b int) bool { return legs[a].DepMin < legs[b].DepMin })
		model := equipment.ModelOf(legs[0].Carrier)
		// An aircraft has a line for each day of the week: the legs that
		// fly on that day (week.go).
		var week [7][]Flight
		for _, f := range legs {
			for d := range week {
				if weekBits(f.Days)&(1<<d) != 0 {
					week[d] = append(week[d], f)
				}
			}
		}
		for d, line := range week {
			if len(line) == 0 {
				continue
			}
			days++
			for i := range line {
				prev, night := line[i], 0
				var next Flight
				if i < len(line)-1 {
					if next = line[i+1]; next.From != prev.To {
						t.Errorf("aircraft %s is in 2 places on day %d: it lands at %s and leaves %s", tail, d+1, prev.To, next.From)
					}
				} else {
					// The first leg of the next day on which the aircraft
					// flies.
					for night = 1; len(week[(d+night)%7]) == 0; night++ {
					}
					if next = week[(d+night)%7][0]; next.From == prev.To {
						closed++
					}
				}
				turn := ScheduledTurn(next.Equipment, next.Seats, model, max(prev.KM, next.KM))
				if next.DepMin+night*24*60 < prev.ArrMin+turn {
					t.Errorf("aircraft %s has %d minutes from %s%s to %s%s on day %d, want %d", tail, next.DepMin+night*24*60-prev.ArrMin, prev.Carrier, prev.Number, next.Carrier, next.Number, d+1, turn)
				}
			}
		}
		if tabled[legs[0].Carrier] {
			continue
		}
		// No airport of this world has a night rule, so each flight is in
		// the hours of its airports' days: it leaves from 06:00 to 22:30
		// and does not land from 00:31 to 04:59.
		for _, f := range legs {
			out, in := localMinute(m, f.From, f.DepMin), localMinute(m, f.To, f.ArrMin)
			if f.KM <= 3500 && (out < 5*60 || out > 22*60+30 || (in > 30 && in < 5*60)) {
				t.Errorf("%s%s leaves at minute %d and lands at minute %d of its airports' days", f.Carrier, f.Number, out, in)
			}
		}
		// The aircraft of a low-cost carrier leave in the first wave.
		if model != equipment.Network {
			at := localMinute(m, legs[0].From, legs[0].DepMin)
			first[at >= 5*60 && at < 10*60]++
		}
	}
	t.Logf("%d flights, %d aircraft, %d of their %d days end where the next begins; low-cost first wave %v; from the tables %v", len(m.Flights), len(byTail), closed, days, first, tabled)
	if !planned {
		return
	}
	if closed*10 < days*7 {
		t.Errorf("%d of the %d days of the aircraft end where the next begins", closed, days)
	}
	if first[true] == 0 || first[false]*10 > first[true] {
		t.Errorf("%d aircraft of the low-cost carriers leave from 05:00 to 10:00 and %d do not", first[true], first[false])
	}
}

// No flight of the schedule by the local clock is in the hours or the
// room of a night rule. The Germany of the route file has 5 airports
// with a rule: Frankfurt, Munich, Duesseldorf, Hamburg and Stuttgart.
//
// The room is that of each airport (RoomAt). Frankfurt has none, and
// the schedule has flights that leave its gates from 2100 to 2159 by
// its winter clock, which is 2200 to 2259 in the summer: with 60 minutes
// of room it had none after 2059. The rule of Frankfurt permits an
// average of 133 movements a night from 2200 to 0600, and the schedule
// of this world has fewer there by each of the 2 clocks. The whole world
// has 47 by the winter clock.
func TestTheLocalClockPlansNoFlightIntoANightRule(t *testing.T) {
	m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Clock: ClockLocal, Countries: []string{"Germany"}})
	if err != nil {
		t.Fatal(err)
	}
	n := NewLocalNights(m.Airports, m.Flights)
	if len(n.off) != 5 {
		t.Fatalf("%d airports with a night rule, want 5", len(n.off))
	}
	ruled := 0
	for _, f := range m.Flights {
		if n.off[f.From] != nil || n.on[f.To] != nil {
			ruled++
		}
		if n.Closed(f.From, f.To, f.DepMin, f.ArrMin) {
			t.Errorf("%s%s %s-%s leaves at %d and lands at %d, in a night rule", f.Carrier, f.Number, f.From, f.To, f.DepMin, f.ArrMin)
		}
	}
	if ruled < 100 {
		t.Errorf("%d flights at an airport with a night rule", ruled)
	}
	late, night := 0, [2]int{}
	for _, f := range m.Flights {
		if out := wrapDay(f.DepMin + 60); f.From == "FRA" && out >= 21*60 && out < 22*60 {
			late++
		}
		// A movement from 2200 to 0600 by the winter clock, 1 hour from
		// UTC, and by the summer clock, 2 hours from UTC.
		for k, off := range []int{60, 120} {
			for _, at := range []struct {
				apt    string
				minute int
			}{{f.From, f.DepMin + n.out[f.From]}, {f.To, f.ArrMin - n.in[f.To]}} {
				if local := wrapDay(at.minute + off); at.apt == "FRA" && (local >= 22*60 || local < 6*60) {
					night[k]++
				}
			}
		}
	}
	if late == 0 {
		t.Error("no flight leaves a gate of Frankfurt from 2100 to 2159 by its winter clock")
	}
	if night[0] > 133 || night[1] > 133 || night[0]+night[1] == 0 {
		t.Errorf("Frankfurt has %d movements from 2200 to 0600 by its winter clock and %d by its summer clock, and its rule permits 133", night[0], night[1])
	}
}

// The default clock compiles the manifests that the compiler made before
// it had a clock, byte for byte. The 4 sums are of the files that
// `worldc` wrote on 1 January 2027, with the time of the compilation
// taken out. Until that day the sums were those of 277a94b: the block
// time of a leg was by its distance only, and it is now by its type
// (ScheduledBlock). The sums changed a second time on that day: a block
// has the allowance of a schedule on the flown figure, and the manifest
// says so (Manifest.Blocks).
func TestTheDefaultClockCompilesTheSameWorld(t *testing.T) {
	for _, c := range []struct {
		name string
		opts CompileOptions
		sum  string
	}{
		{"the United Kingdom and France", CompileOptions{Countries: []string{"United Kingdom", "France"}, MaxCarriers: 6}, "bf31d0e3d30247c28bd84e2237182496f5b7aa623d0ab73642ff6ddebc27ae3f"},
		{"the United States", CompileOptions{Countries: []string{"United States"}, MaxCarriers: 12}, "ad5fc8062c5d7b961cce6d9aca57cff5ce7fe77a7befb9424529b2ae31d2ac1e"},
		{"1 part in 20", CompileOptions{Scale: 0.05}, "f0339e59edcd433db439b52ccb63973691e5f1c46720ee07caae6e228aeb7ee9"},
		{"the whole sky", CompileOptions{}, "0aaaf7a36319af807f83c9cf47083a40483596a068eff671cc293cd389eb5ac6"},
	} {
		for _, clock := range []string{"", ClockUTC} {
			opts := c.opts
			opts.DataDir, opts.Seed, opts.Clock = "../../data", 1, clock
			m, err := Compile(opts)
			if err != nil {
				t.Fatal(err)
			}
			var b bytes.Buffer
			enc := json.NewEncoder(&b)
			enc.SetIndent("", " ")
			if err := enc.Encode(m); err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprintf("%x", sha256.Sum256(b.Bytes())); got != c.sum {
				t.Errorf("%s with the clock %q: the manifest has the sum %s, want %s", c.name, clock, got, c.sum)
			}
		}
	}
	if _, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Clock: "zulu"}); err == nil {
		t.Error("a clock that the compiler does not have gave no error")
	}
}

// The hours of a flight, minute by minute. The 3 airports of the test
// have the clocks UTC, UTC+4 and UTC-3, and no night rule.
//
// A flight of 1,000 kilometres and 100 minutes between 2 airports with
// the clock of UTC leaves from 05:00 to 22:30. With 130 minutes it lands
// at 00:30 when it leaves at 22:20, and that is the last minute: 5
// minutes later it lands at 00:35. To the airport 3 hours behind, a
// flight of 100 minutes that leaves at 06:00 lands at 04:40 by the clock
// there, which is in the small hours, and the first minute is 06:20.
//
// A flight of 6,672 kilometres and 528 minutes to the airport 4 hours
// ahead lands 768 minutes later by the clocks. At 05:55 it is before the
// day of its airport. At 06:00 it lands at 18:48: the morning window. At
// 12:15 it lands at 01:03, in the small hours. At 16:15 it lands at
// 05:03: an hour of the 2 days, and in no window, because 16:15 is not
// the evening. At 17:00 it lands at 05:48: the evening window. At 23:15
// it lands at 12:03, after noon: no window. Level 2 is the night rules
// only, and each minute is open.
//
// A flight of 3,500 kilometres is not a long flight, and one of 3,501
// is: at 23:00, with a landing at 08:00, the first is after its day and
// the second is in the evening window.
func TestTheHoursOfAFlight(t *testing.T) {
	p := &localPlan{off: map[string]int{"UTC": 0, "EST": 240, "WST": -180}}
	short := Flight{From: "UTC", To: "UTC", KM: 1000, BlockMin: 100}
	longer := Flight{From: "UTC", To: "UTC", KM: 1000, BlockMin: 130}
	west := Flight{From: "UTC", To: "WST", KM: 1000, BlockMin: 100}
	long := Flight{From: "UTC", To: "EST", KM: 6671, BlockMin: 528}
	for _, c := range []struct {
		f     Flight
		dep   int
		level [3]bool
	}{
		{short, 4*60 + 55, [3]bool{false, false, true}},
		{short, 5 * 60, [3]bool{true, true, true}},
		{short, 22*60 + 30, [3]bool{true, true, true}},
		{short, 22*60 + 35, [3]bool{false, false, true}},
		{longer, 22*60 + 20, [3]bool{true, true, true}},
		{longer, 22*60 + 25, [3]bool{false, false, true}},
		{west, 6 * 60, [3]bool{false, false, true}},
		{west, 6*60 + 15, [3]bool{false, false, true}},
		{west, 6*60 + 20, [3]bool{true, true, true}},
		{long, 5*60 + 55, [3]bool{false, false, true}},
		{long, 6 * 60, [3]bool{true, true, true}},
		{long, 12*60 + 10, [3]bool{true, true, true}},
		{long, 12*60 + 15, [3]bool{false, false, true}},
		{long, 16*60 + 10, [3]bool{false, false, true}},
		{long, 16*60 + 15, [3]bool{false, true, true}},
		{long, 17 * 60, [3]bool{true, true, true}},
		{long, 23*60 + 10, [3]bool{true, true, true}},
		{long, 23*60 + 15, [3]bool{false, true, true}},
		{long, 6*60 - 24*60, [3]bool{true, true, true}},
		{Flight{From: "UTC", To: "UTC", KM: 3500, BlockMin: 540}, 23 * 60, [3]bool{false, false, true}},
		{Flight{From: "UTC", To: "UTC", KM: 3501, BlockMin: 540}, 23 * 60, [3]bool{true, true, true}},
	} {
		for level, want := range c.level {
			if got := p.fits(&c.f, c.dep, level); got != want {
				t.Errorf("a flight of %d km and %d minutes to %s at minute %d, level %d: %v, want %v", c.f.KM, c.f.BlockMin, c.f.To, c.dep, level, got, want)
			}
		}
	}
}

// The first wave of a base. The table has the share of the aircraft in
// each half hour from 05:00: 12.5, 11.1, 22.1, 13.5, 13.5, 7.3, 6.1, 2.7,
// 1.1 and 0.9, which are 90.8 together. Aircraft j has the part
// (j + 0.5) x 0.618 of the 90.8, less its whole part.
//
//	Aircraft 0: 0.309 x 90.8 = 28.06. The first 2 half hours have 23.6,
//	and 4.46 of the 22.1 of the third is 6 minutes of its 30: minute 65.
//	Aircraft 1: 0.927 x 90.8 = 84.18. 6 half hours have 80.0, and 4.18
//	of 6.1 is 20 minutes: minute 200.
//	Aircraft 2: 0.545 x 90.8 = 49.49. 3 half hours have 45.7, and 3.79
//	of 13.5 is 8 minutes: minute 95.
//
// Of 1,000 aircraft each half hour has its share of the table to 1 in
// 100. The table of a hub has 24.1 in 100 from 07:00 to 07:30, and
// aircraft 0 of a hub has 30.9 of 100, which is in that half hour.
func TestTheFirstWaveOfABase(t *testing.T) {
	for j, want := range []int{65, 200, 95} {
		if got := firstWaveMinute(j); got != want {
			t.Errorf("aircraft %d of a base leaves at minute %d of the wave, want %d", j, got, want)
		}
	}
	var half [10]int
	for j := 0; j < 1000; j++ {
		m := firstWaveMinute(j)
		if m < 0 || m >= 300 || m%5 != 0 {
			t.Fatalf("aircraft %d leaves at minute %d of the wave", j, m)
		}
		half[m/30]++
	}
	for k, share := range firstWaveShare {
		if want := share / 90.8 * 1000; float64(half[k]) < want-10 || float64(half[k]) > want+10 {
			t.Errorf("half hour %d has %d of 1,000 aircraft, want %.0f", k, half[k], want)
		}
	}
	if got := waveMinute(hubWaveShare[:], 0); got/30 != 4 {
		t.Errorf("aircraft 0 of a hub is at minute %d of the wave, want the half hour from 07:00", got)
	}
}

// The aircraft of a hub. The hub has 4 banks: waves of arrivals at 420,
// 705, 990 and 1,275, waves of departures at 420 (the dawn), 480, 765,
// 1,050 and 1,335, and the clock of UTC. A route has 2 rotations a day,
// with 60 minutes of block time and 50 minutes on the ground.
//
// The second rotation is a night rotation. The only wave of departures
// from 18:30 is the one at 1,335: the flight out leaves then and lands
// at 1,395. The only wave of arrivals before 09:00 is the one at 420:
// the flight back leaves the other airport at 360 and lands at 420. The
// aircraft can leave the hub again at 470.
//
// The first rotation takes that aircraft: out in the wave at 480, at the
// other airport from 540, and back in the first wave of arrivals that
// it can reach with its 50 minutes, the one at 705: it leaves at 645.
//
// 1 aircraft flies the 4 legs. A route with 1 rotation a day and no
// aircraft at the hub has an aircraft that stood the night there: the
// first such aircraft is free from 07:00 and leaves in the wave of the
// dawn at 420.
func TestTheAircraftOfAHubStandTheNightAway(t *testing.T) {
	legs := func(n int) []Flight {
		var out []Flight
		for i := 0; i < n; i++ {
			out = append(out,
				Flight{Carrier: "ZH", Number: fmt.Sprintf("%04d", 2*i+1), From: "HHH", To: "SSS", BlockMin: 60, Equipment: "320", Seats: 150, KM: 600},
				Flight{Carrier: "ZH", Number: fmt.Sprintf("%04d", 2*i+2), From: "SSS", To: "HHH", BlockMin: 60, Equipment: "320", Seats: 150, KM: 600})
		}
		return out
	}
	flights := legs(2)
	p := &localPlan{flights: flights, off: map[string]int{}}
	rots := []rotation{{out: 0, back: 1, ground: 50, i: 0, of: 2}, {out: 2, back: 3, ground: 50, i: 1, of: 2}}
	if rest := p.hubLines(newHub(12, 0), []int{0, 1}, rots); len(rest) != 0 {
		t.Fatalf("%d rotations have no minute", len(rest))
	}
	if got, want := []int{flights[0].DepMin, flights[1].DepMin, flights[2].DepMin, flights[3].DepMin}, []int{480, 645, 1335, 360}; !reflect.DeepEqual(got, want) {
		t.Errorf("the 4 flights leave at %v, want %v", got, want)
	}
	// The flight back of the night rotation is in the next operating day.
	rots[1].shift = 1
	assignLocal(flights, rots)
	for _, f := range flights {
		if f.Tail != "WZH001" {
			t.Errorf("the flight at %d has the aircraft %s, want 1 aircraft for the 4", f.DepMin, f.Tail)
		}
	}
	// The waves of a night rotation are its own draw among the waves of
	// the evening and of the morning. This hub has 1 of each, so a
	// rotation with another draw has the same 2 waves.
	flights = legs(2)
	p = &localPlan{flights: flights, off: map[string]int{}}
	rots[1].h = 1<<14 | 1<<17
	if p.hubLines(newHub(12, 0), []int{0, 1}, rots); flights[2].DepMin != 1335 || flights[3].DepMin != 360 {
		t.Errorf("a night rotation with another draw leaves at %d and comes back at %d, want 1335 and 360", flights[2].DepMin, flights[3].DepMin)
	}
	// A rotation takes the aircraft that is free first. A second route
	// has 130 minutes of block time: the flight back of its night
	// rotation would leave at 04:50 for the wave at 420, which is before
	// the day. It leaves at 575, lands in the wave at 705, and its
	// aircraft is free at 755. The first
	// rotation of the first route takes the aircraft that is free at 470
	// and leaves in the wave at 480, and not the one at 765.
	flights = legs(4)
	for i := 4; i < 8; i++ {
		flights[i].BlockMin, flights[i].To, flights[i].From = 130, flights[i].To+"2", flights[i].From+"2"
	}
	flights[4].From, flights[6].From, flights[5].To, flights[7].To = "HHH", "HHH", "HHH", "HHH"
	p = &localPlan{flights: flights, off: map[string]int{}}
	two := []rotation{{out: 0, back: 1, ground: 50, i: 0, of: 2}, {out: 2, back: 3, ground: 50, i: 1, of: 2},
		{out: 4, back: 5, ground: 50, i: 0, of: 2}, {out: 6, back: 7, ground: 50, i: 1, of: 2}}
	if p.hubLines(newHub(12, 0), []int{0, 1, 2, 3}, two); flights[7].DepMin != 575 || flights[0].DepMin != 480 || flights[4].DepMin != 765 {
		t.Errorf("the flight back of the long night rotation leaves at %d, and the 2 first rotations at %d and %d, want 575, 480 and 765", flights[7].DepMin, flights[0].DepMin, flights[4].DepMin)
	}
	// A flight out that lands in the morning has no night at the other
	// airport. The other airport is 150 minutes ahead of the hub and 263
	// minutes away. The flight out of 1,335 lands at 1,598, which is
	// 05:08 there. The flight back for the wave at 420 leaves at 155,
	// which is 05:05 there: 3 minutes before the aircraft lands. The
	// rotation is not a night rotation.
	east := []Flight{
		{Carrier: "ZH", From: "HHH", To: "EEE", BlockMin: 263, Equipment: "320", Seats: 150, KM: 3052},
		{Carrier: "ZH", From: "EEE", To: "HHH", BlockMin: 263, Equipment: "320", Seats: 150, KM: 3052},
	}
	p = &localPlan{flights: east, off: map[string]int{"EEE": 150}}
	if _, ok := p.night(&rotation{out: 0, back: 1, ground: 50, i: 1, of: 2}, newHub(12, 0), 4); ok {
		t.Errorf("a rotation with no night at the other airport is a night rotation: out at %d, back at %d", east[0].DepMin, east[1].DepMin)
	}
	flights = legs(1)
	p = &localPlan{flights: flights, off: map[string]int{}}
	if rest := p.hubLines(newHub(12, 0), []int{0}, []rotation{{out: 0, back: 1, ground: 50, i: 0, of: 1}}); len(rest) != 0 || flights[0].DepMin != 420 || flights[1].DepMin != 645 {
		t.Errorf("the rotation of an aircraft that stood the night at the hub leaves at %d and comes back at %d, want 420 and 645", flights[0].DepMin, flights[1].DepMin)
	}
}

// The day of a carrier begins from 00:00 to 06:00 by the clock of its
// hub. The carrier has 1 aircraft, in the air from minute 0 to minute
// 420 and in its turn after that. Each minute from 00:00 to 06:00 at a
// hub with the clock of UTC has that 1 aircraft: the day begins at the
// minute nearest to 04:00, minute 240. The quiet minutes of the carrier
// are after 07:00, and its day does not begin there.
//
// With a hub 4 hours ahead of UTC the hours from 00:00 to 06:00 are the
// minutes 1,200 to 1,439 and 0 to 119. The aircraft is not in the air
// in the first of those. 04:00 at the hub is minute 0, and the nearest
// minute with no aircraft is 1,439.
func TestTheDayOfACarrierBeginsInTheNightOfItsHub(t *testing.T) {
	flights := []Flight{{Carrier: "ZD", From: "HHH", To: "SSS", DepMin: 0, ArrMin: 420, BlockMin: 420, Equipment: "320", Seats: 150, KM: 3000}}
	p := &localPlan{flights: flights, off: map[string]int{"HHH": 0}}
	c := Carrier{Designator: "ZD", Hub: "HHH"}
	if got := p.dayStart(c, []int{0}); got != 240 {
		t.Errorf("the day of a carrier with a hub at UTC begins at %d, want 240", got)
	}
	p.off["HHH"] = 240
	if got := p.dayStart(c, []int{0}); got != 1439 {
		t.Errorf("the day of a carrier with a hub 4 hours ahead begins at %d, want 1439", got)
	}
}

// tailsOf is the count of the aircraft that fly some flights.
func tailsOf(flights []Flight) int {
	seen := map[string]bool{}
	for _, f := range flights {
		seen[f.Tail] = true
	}
	return len(seen)
}

// A base and 2 stations, with 2 long rotations of the Boeing 787-9, and
// each airport with the clock of UTC. WAC is 6,953 kilometres and 536
// minutes from the base, and WAD 5,763 kilometres and 455 minutes: the
// 528 and the 447 minutes flown of the table, and the allowance of 8 of
// a leg of 4,000 km or more. The turn of the type is 90 minutes, and the
// schedule rounds it up by 0 to 15 more.
//
// The count of aircraft that a planner needs is 2. A rotation to WAC is
// 536 + 90 + 536 = 1,162 minutes at the least, so no aircraft flies 2
// rotations in 1,440 minutes. And 1 aircraft flies each rotation each
// day when it is back, with its turn, 1,440 minutes after it left.
//
// The flight back from WAC does not land from 01:00 to 05:00, so it
// leaves at 20:05 at the earliest and lands at 05:01. With its turn the
// aircraft is free at 06:31 at the earliest. A flight out that leaves
// at 06:00 is therefore the flight of a second aircraft, and the windows
// of a long flight open at 06:00. Until 31 December 2026 the draw of the
// flight out was among each minute of the windows: 6 of these 40 worlds
// had 3 aircraft.
func TestALongRotationComesBackInADay(t *testing.T) {
	for seed := int64(1); seed <= 40; seed++ {
		dir := localData(t,
			[]string{"WAA 0 0 Africa/Accra", "WAC 62.53 0 Africa/Accra", "WAD 0 51.83 Africa/Accra"},
			[]string{"ZW North Air"}, append(both("ZW", "WAA", "WAC"), both("ZW", "WAA", "WAD")...))
		m, err := Compile(CompileOptions{DataDir: dir, Seed: seed, Clock: ClockLocal})
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Flights) != 4 || m.Flights[0].BlockMin != 536 || m.Flights[2].BlockMin != 455 {
			t.Fatalf("seed %d: the flights are %+v", seed, m.Flights)
		}
		for i := 0; i < 4; i += 2 {
			out, back := m.Flights[i], m.Flights[i+1]
			turn := ScheduledTurn(out.Equipment, out.Seats, equipment.Network, out.KM)
			if out.From != "WAA" || out.Equipment != "789" || turn != 90 {
				t.Fatalf("seed %d: the flight out is %+v, with a turn of %d", seed, out, turn)
			}
			ret := back.DepMin
			for ret < out.ArrMin+turn {
				ret += 24 * 60
			}
			if free := ret + back.BlockMin + turn; free > out.DepMin+24*60 {
				t.Errorf("seed %d: the aircraft of %s%s is free %d minutes after the flight leaves again", seed, out.Carrier, out.Number, free-out.DepMin-24*60)
			}
			if out.Tail != back.Tail {
				t.Errorf("seed %d: %s%s has aircraft %s and its flight back %s", seed, out.Carrier, out.Number, out.Tail, back.Tail)
			}
		}
		if at := wrapDay(m.Flights[0].DepMin); at >= 360 && at < 393 {
			t.Errorf("seed %d: the flight to WAC leaves at minute %d, before its aircraft is free", seed, at)
		}
		if n := tailsOf(m.Flights); n != 2 {
			t.Errorf("seed %d: %d aircraft, want 2", seed, n)
		}
	}
}

// A rotation that comes back in a day only outside the windows that the
// schedule prefers. WAH is 536 minutes from the base (528 flown and the
// allowance of 8) and its clock is 10 hours behind. A flight out that
// leaves at minute d lands at d - 64 by the clock of WAH. No minute is
// in a window that the schedule prefers: a morning flight lands before
// noon, and an evening flight after it. The hours of the airports' days
// are open from 06:05 to 23:55, which is 215 minutes in steps of 5.
//
// The flight back lands at the base 304 minutes before its minute of
// departure by the clock of WAH. It does not land from 01:00 to 05:00,
// so it leaves from 10:04, and its windows are 06:00 and 17:00 by the
// clock of WAH. The aircraft has had its turn of 90 minutes at d + 26 by
// that clock. After a flight out to 16:30 the flight back leaves at
// 17:00 and lands at 11:56: the aircraft is free at 13:26, so a flight
// out of 13:30 or later has its aircraft back. A flight out from 21:30
// has had its turn from 21:56, which is 22:00 in steps of 5 and 8 hours
// before 06:00: the flight back waits for 06:00. So the rotation comes
// back in a day when the flight out leaves from 13:30 to 21:25. Until
// 31 December 2026 the draw was among the minutes of the day. With the
// block of 528 minutes that a leg had until 1 January 2027 the limits
// were 13:20 and 21:35.
func TestALongRotationComesBackInADayOutsideItsWindows(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		dir := localData(t,
			[]string{"WAA 0 0 Africa/Accra", "WAH 62.53 0 Pacific/Honolulu"},
			[]string{"ZW North Air"}, both("ZW", "WAA", "WAH"))
		m, err := Compile(CompileOptions{DataDir: dir, Seed: seed, Clock: ClockLocal})
		if err != nil {
			t.Fatal(err)
		}
		out, back := m.Flights[0], m.Flights[1]
		if out.From != "WAA" || out.BlockMin != 536 || len(m.Flights) != 2 {
			t.Fatalf("seed %d: the flights are %+v", seed, m.Flights)
		}
		if at := wrapDay(out.DepMin); at < 810 || at > 1285 {
			t.Errorf("seed %d: the flight out leaves at minute %d, want 810 to 1285", seed, at)
		}
		if out.Tail != back.Tail || tailsOf(m.Flights) != 1 {
			t.Errorf("seed %d: the aircraft are %s and %s, want 1", seed, out.Tail, back.Tail)
		}
	}
}

// The same at a hub. The hub of bankWorld has its 12 short rotations
// and 1 long rotation of 455 minutes (447 flown and the allowance of 8:
// the minutes below were for 447 until 1 January 2027), and its waves of
// departures begin
// at 07:00, 08:00, 12:45, 17:30 and 22:15. A wave is 15 minutes wide.
//
// With the clock of UTC at the other airport, the flight out is in a
// window that the schedule prefers in 4 of the waves. From the waves of
// 07:00 and 08:00 it lands at 14:35 and 15:35, the flight back leaves at
// 23:25 for the wave of arrivals of 07:00, and with a turn of 90 minutes
// the aircraft is free at 08:30 at the earliest: after its flight out
// of the next day. From the wave of 12:45 it is free at the same minute,
// and from the wave of 22:15 the flight back lands in the wave of 16:30.
// So the flight out leaves at 12:45 or at 22:15.
//
// With a clock 8 hours behind at the other airport, the flight out is
// in a window only in the wave of 12:45. The flight back then lands in
// the wave of 11:45 of the next day, and with its turn of 90 minutes the
// aircraft is free after 12:45: it is late. From the wave of 17:30, which is in the
// hours of the airports' days and in no window, the flight back lands
// in the same wave of arrivals. So the flight out leaves at 17:30.
func TestALongRotationOfAHubComesBackInADay(t *testing.T) {
	for _, c := range []struct {
		zone  string
		waves []int
	}{{"Africa/Accra", []int{765, 1335}}, {"America/Los_Angeles", []int{1050}}} {
		for seed := int64(1); seed <= 12; seed++ {
			airports := []string{"HBB 0 0 Africa/Accra", "LSS 51.83 0 " + c.zone}
			routes := both("ZY", "HBB", "LSS")
			for i := 0; i < 12; i++ {
				code := "S" + string(rune('A'+i)) + string(rune('A'+i))
				airports = append(airports, fmt.Sprintf("%s 0 %d Africa/Accra", code, i+2))
				routes = append(routes, both("ZY", "HBB", code)...)
			}
			m, err := Compile(CompileOptions{DataDir: localData(t, airports, []string{"ZY Hub Air"}, routes), Seed: seed, Clock: ClockLocal})
			if err != nil {
				t.Fatal(err)
			}
			if got := HubsOf(m.Flights, m.Carriers[0]); !reflect.DeepEqual(got, map[string]int{"HBB": 13}) {
				t.Fatalf("the hubs are %v", got)
			}
			var out, back Flight
			for _, f := range m.Flights {
				switch {
				case f.To == "LSS":
					out = f
				case f.From == "LSS":
					back = f
				}
			}
			if out.BlockMin != 455 || back.BlockMin != 455 || out.Equipment != "789" {
				t.Fatalf("%s, seed %d: the long flights are %+v and %+v", c.zone, seed, out, back)
			}
			at, in := wrapDay(out.DepMin), false
			for _, w := range c.waves {
				in = in || (at >= w && at <= w+15)
			}
			if !in {
				t.Errorf("%s, seed %d: the flight out leaves the hub at minute %d, want a wave of %v", c.zone, seed, at, c.waves)
			}
			if out.Tail != back.Tail {
				t.Errorf("%s, seed %d: the flight out has aircraft %s and the flight back %s", c.zone, seed, out.Tail, back.Tail)
			}
		}
	}
}

// The layouts of a world are in its manifest. A manifest with the
// layouts by carrier gives Emirates' Boeing 777-300ER the 324 seats of
// its page and its Airbus A380 468, and each flight and each spare has
// its configuration beside it. A manifest with nothing written has the
// layouts of each kind: 304 seats, no configuration, and the A380 keeps
// the seats that it has. No low-cost carrier has an A380 on a page, so
// Southwest's keeps its seats and has no configuration in both.
//
// 2 worlds of 1 process have their own. The test fits a manifest of each
// kind in each order, and each has its own seats after the other.
func TestTheLayoutsOfAWorldAreInItsManifest(t *testing.T) {
	flights := func() []Flight {
		return []Flight{{Carrier: "EK", Equipment: "77W", Seats: 360}, {Carrier: "EK", Equipment: "388", Seats: 500}, {Carrier: "AA", Equipment: "77W", Seats: 304}, {Carrier: "WN", Equipment: "388", Seats: 500}}
	}
	spares := func() []Spare { return []Spare{{Carrier: "EK", Equipment: "388", Seats: 500}} }
	check := func(m *Manifest, changed int) {
		t.Helper()
		type want struct {
			seats  int
			cabins string
		}
		byKind := []want{{304, ""}, {500, ""}, {304, ""}, {500, ""}}
		byCarrier := []want{{324, "F6C38W24Y256"}, {468, "F14C76W56Y322"}, {304, "F8C52W28Y216"}, {500, ""}}
		wants, spare, n := byKind, want{500, ""}, 1
		if m.Layouts == LayoutsByCarrier {
			wants, spare, n = byCarrier, want{468, "F14C76W56Y322"}, 2
		}
		if changed != n {
			t.Errorf("layouts %q: %d flights changed, want %d", m.Layouts, changed, n)
		}
		for i, f := range m.Flights {
			if f.Seats != wants[i].seats || f.Cabins != wants[i].cabins {
				t.Errorf("layouts %q: %s %s has %d seats and the cabins %q, want %d and %q", m.Layouts, f.Carrier, f.Equipment, f.Seats, f.Cabins, wants[i].seats, wants[i].cabins)
			}
		}
		if sp := m.Spares[0]; sp.Seats != spare.seats || sp.Cabins != spare.cabins {
			t.Errorf("layouts %q: the spare has %d seats and the cabins %q", m.Layouts, sp.Seats, sp.Cabins)
		}
	}
	for _, order := range [][]string{{"", LayoutsByCarrier}, {LayoutsByCarrier, ""}} {
		var worlds []*Manifest
		for _, layouts := range order {
			m := &Manifest{Layouts: layouts, Flights: flights(), Spares: spares()}
			check(m, m.FitCabins())
			worlds = append(worlds, m)
		}
		// Each world has its own after the other was fitted, and a second
		// fit changes nothing.
		for _, m := range worlds {
			check(m, m.FitCabins()+map[bool]int{true: 2, false: 1}[m.Layouts == LayoutsByCarrier])
		}
	}
	// A copy of the flights of a fitted world in a manifest with no
	// layouts written, as a copy field by field makes: each aircraft
	// keeps the cabins that it names. A flight that names cabins with
	// another sum than its seats has the seats of its cabins.
	fitted := &Manifest{Layouts: LayoutsByCarrier, Flights: flights(), Spares: spares()}
	fitted.FitCabins()
	copied := &Manifest{Flights: append([]Flight(nil), fitted.Flights...), Spares: append([]Spare(nil), fitted.Spares...)}
	copied.Flights = append(copied.Flights, Flight{Carrier: "ZZ", Equipment: "320", Seats: 150, Cabins: "C8Y150"})
	if n := copied.FitCabins(); n != 1 {
		t.Errorf("a copy with no layouts written: %d flights changed, want 1", n)
	}
	for i, want := range []struct {
		seats  int
		cabins string
	}{{324, "F6C38W24Y256"}, {468, "F14C76W56Y322"}, {304, "F8C52W28Y216"}, {500, ""}, {158, "C8Y150"}} {
		if f := copied.Flights[i]; f.Seats != want.seats || f.Cabins != want.cabins {
			t.Errorf("a copy with no layouts written: %s %s has %d seats and the cabins %q, want %d and %q", f.Carrier, f.Equipment, f.Seats, f.Cabins, want.seats, want.cabins)
		}
	}
	if sp := copied.Spares[0]; sp.Seats != 468 || sp.Cabins != "F14C76W56Y322" {
		t.Errorf("a copy with no layouts written: the spare has %d seats and the cabins %q", sp.Seats, sp.Cabins)
	}
	by, kind := &Manifest{Layouts: LayoutsByCarrier}, &Manifest{}
	if a, b := by.SeatsOf("UA", "73H", 0), kind.SeatsOf("UA", "73H", 0); a != 166 || b != 172 {
		t.Errorf("United's 737-800 has %d seats by carrier and %d by kind, want 166 and 172", a, b)
	}
	if a, b := by.CabinsOf("EK", "388", 500), kind.CabinsOf("EK", "388", 500); a["F"] != 14 || len(a) != 4 || b["Y"] != 500 || len(b) != 1 {
		t.Errorf("Emirates' A380 has the cabins %v by carrier and %v by kind", a, b)
	}
	named, plain := Flight{Equipment: "333", Cabins: "C34W21Y227"}, Flight{Equipment: "333"}
	if got, ok := named.Layout(); !ok || got["W"] != 21 || named.Room("C") != 4 || plain.Room("C") != 1.5 {
		t.Errorf("an A330 with its cabins named: %v, room %v; with none: room %v", got, named.Room("C"), plain.Room("C"))
	}
	if _, ok := plain.Layout(); ok {
		t.Error("a flight with no cabins named has a layout")
	}
	if a, b := configuration(Flight{Carrier: "EK", Equipment: "388", Seats: 468}, true), configuration(Flight{Carrier: "EK", Equipment: "388", Seats: 468}, false); a != "F14C76W56Y322" || b != "Y468" {
		t.Errorf("the configuration of Emirates' A380 is %q by carrier and %q by kind", a, b)
	}
}

// The schedule by the local clock is a manifest with the layouts by
// carrier, and the schedule by the UTC clock has none written. United
// has 166 seats on a Boeing 737-800 by the local clock, in 16 and 150.
func TestTheCompilerWritesTheLayoutsOfASchedule(t *testing.T) {
	for _, clock := range []string{ClockLocal, ClockUTC} {
		m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Countries: []string{"United States"}, MaxCarriers: 6, Clock: clock})
		if err != nil {
			t.Fatal(err)
		}
		local := clock == ClockLocal
		if (m.Layouts == LayoutsByCarrier) != local {
			t.Errorf("the schedule by the %s clock has the layouts %q", clock, m.Layouts)
		}
		seen := 0
		for _, f := range m.Flights {
			own, named := f.Layout()
			if named != (local && f.Cabins != "") || (!local && f.Cabins != "") {
				t.Fatalf("%s clock: %s%s has the cabins %q", clock, f.Carrier, f.Number, f.Cabins)
			}
			sum := 0
			for _, n := range own {
				sum += n
			}
			if named && sum != f.Seats {
				t.Fatalf("%s clock: %s%s has %d seats and the cabins %q", clock, f.Carrier, f.Number, f.Seats, f.Cabins)
			}
			if local && f.Carrier == "UA" && f.Equipment == "73H" {
				seen++
				if f.Seats != 166 || f.Cabins != "C16Y150" {
					t.Fatalf("United's 737-800 has %d seats and the cabins %q", f.Seats, f.Cabins)
				}
			}
		}
		if local && seen == 0 {
			t.Error("the schedule has no 737-800 of United")
		}
	}
}

// A manifest that has its cabins is not written when it is fitted again.
//
// A world that comes back from its state boots from the manifest that
// the world before it still reads. The test reads each flight and each
// spare of a fitted manifest while the manifest is fitted 50 times more.
// Under the race detector a write of a value that did not change fails
// it: until 1 January 2027 FitCabins wrote each aircraft each time, and
// a part of the tests of the simulator under the race detector failed
// on it 1 time in some runs.
func TestAFittedManifestIsNotWrittenAgain(t *testing.T) {
	for _, layouts := range []string{"", LayoutsByCarrier} {
		m := &Manifest{Layouts: layouts,
			Flights: []Flight{{Carrier: "EK", Equipment: "77W", Seats: 354}, {Carrier: "WN", Equipment: "73H", Seats: 175}, {Carrier: "ZZ", Equipment: "ZZZ", Seats: 9}},
			Spares:  []Spare{{Carrier: "EK", Equipment: "388", Seats: 500}}}
		m.FitCabins()
		want := [4]int{m.Flights[0].Seats, m.Flights[1].Seats, m.Flights[2].Seats, m.Spares[0].Seats}
		done := make(chan [4]int)
		go func() {
			var got [4]int
			for k := 0; k < 200; k++ {
				got = [4]int{m.Flights[0].Seats + len(m.Flights[0].Cabins)*0, m.Flights[1].Seats, m.Flights[2].Seats, m.Spares[0].Seats + len(m.Spares[0].Cabins)*0}
			}
			done <- got
		}()
		for k := 0; k < 50; k++ {
			if changed := m.FitCabins(); changed != 0 {
				t.Errorf("layouts %q: a fitted manifest has %d flights with other seats when it is fitted again", layouts, changed)
			}
		}
		if got := <-done; got != want {
			t.Errorf("layouts %q: the seats are %v after the manifest was fitted again, want %v", layouts, got, want)
		}
	}
}
