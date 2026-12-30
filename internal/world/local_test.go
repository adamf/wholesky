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

// A carrier has 1 route between 2 airports on the equator, 12 degrees of
// longitude apart, and both have the clock of Tokyo: 9 hours ahead of UTC.
// The route is 1,334 kilometres and its block time is 138 minutes. The
// carrier has no hub with banks, so its aircraft leaves the base in the
// first wave: at 06:00 by the clock of the base, which is 21:00 UTC,
// minute 1,260. It lands at minute 1,398. The flight back leaves after
// the turn, which is after the UTC midnight: its minute is over 1,440.
// The carrier's quiet minute nearest to 04:00 at the hub is 19:00 UTC,
// minute 1,140, and no aircraft is in the air then.
func TestADepartureIsByTheClockOfItsAirport(t *testing.T) {
	dir := localData(t,
		[]string{"EAA 0 135 Asia/Tokyo", "EAB 0 147 Asia/Tokyo"},
		[]string{"ZZ East Air"}, both("ZZ", "EAA", "EAB"))
	m, err := Compile(CompileOptions{DataDir: dir, Seed: 1, Clock: ClockLocal})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Flights) != 2 {
		t.Fatalf("%d flights, want 2", len(m.Flights))
	}
	out, back := m.Flights[0], m.Flights[1]
	if out.From != "EAA" || out.KM != 1334 || out.BlockMin != 138 {
		t.Fatalf("the flight out is %+v", out)
	}
	if out.DepMin != 1260 || out.ArrMin != 1398 {
		t.Errorf("the flight out leaves at %d and lands at %d, want 1260 and 1398", out.DepMin, out.ArrMin)
	}
	if got := localMinute(m, "EAA", out.DepMin); got != 6*60 {
		t.Errorf("the flight out leaves at minute %d of its airport's day, want 360", got)
	}
	turn := ScheduledTurn(out.Equipment, out.Seats, equipment.Network, out.KM)
	if back.DepMin <= 1440 || back.DepMin < out.ArrMin+turn || back.DepMin > out.ArrMin+turn+19 || back.DepMin%5 != 0 {
		t.Errorf("the flight back leaves at %d: want a minute over 1440, from %d to %d, in steps of 5", back.DepMin, out.ArrMin+turn, out.ArrMin+turn+19)
	}
	if back.ArrMin != back.DepMin+138 {
		t.Errorf("the flight back lands at %d", back.ArrMin)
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
// degrees of longitude on the equator: 6,672 kilometres and a block time
// of 528 minutes. The clock of the west airport is UTC and the clock of
// the east airport is 4 hours ahead.
//
// To the east the flight lands 528 + 240 = 768 minutes later by the
// clocks. It leaves in the morning from 06:00 to 12:10 and lands from
// 18:48 to 00:58, or it leaves in the evening from 17:00 to 23:10 and
// lands from 05:48 to 11:58.
//
// To the west the flight lands 528 - 240 = 288 minutes later by the
// clocks. No evening departure lands in a morning. The window is a
// departure from 07:15 to 12:55 and a landing from 12:03 to 17:43. An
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
			[]string{"WAA 0 0 Africa/Accra", "WAB 0 60 Asia/Dubai"},
			[]string{"ZX Long Air"}, both("ZX", "WAA", "WAB"))
		m, err := Compile(CompileOptions{DataDir: dir, Seed: seed, Clock: ClockLocal})
		if err != nil {
			t.Fatal(err)
		}
		out, back := m.Flights[0], m.Flights[1]
		if out.From != "WAA" || out.KM != 6671 || out.BlockMin != 528 {
			t.Fatalf("the flight out is %+v", out)
		}
		dep, arr := localMinute(m, "WAA", out.DepMin), localMinute(m, "WAB", out.ArrMin)
		morning := dep >= 360 && dep <= 730
		evening := dep >= 1020 && dep <= 1390
		if !morning && !evening {
			t.Errorf("seed %d: the flight east leaves at minute %d of its airport's day", seed, dep)
		}
		if arr != wrapDay(dep+768) || (arr >= 60 && arr < 300) {
			t.Errorf("seed %d: the flight east lands at minute %d of its airport's day", seed, arr)
		}
		dep, arr = localMinute(m, "WAB", back.DepMin), localMinute(m, "WAA", back.ArrMin)
		turn := ScheduledTurn(out.Equipment, out.Seats, equipment.Network, out.KM)
		waited := back.DepMin - out.ArrMin
		if waited < 0 {
			waited += 24 * 60
		}
		window := dep >= 435 && dep <= 775
		atOnce := dep > 775 && dep < 900 && waited <= turn+19
		if (!window && !atOnce) || arr != dep+288 || waited < turn {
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

// A flight of 6,672 kilometres between 2 airports with the clock of UTC
// lands 528 minutes later by the clocks. It leaves in the morning from
// 06:00 to 12:55 and lands from 14:48 to 21:43, or it leaves in the
// evening from 20:15 to 23:55 and lands from 05:03 to 08:43. A departure
// from 13:00 to 20:10 is in neither window: it is not in the morning, or
// it lands in the small hours.
func TestALongFlightLeavesInTheMorningOrTheEvening(t *testing.T) {
	seen := map[bool]int{}
	for seed := int64(1); seed <= 40; seed++ {
		dir := localData(t,
			[]string{"WAA 0 0 Africa/Accra", "WAC 60 0 Africa/Accra"},
			[]string{"ZW North Air"}, both("ZW", "WAA", "WAC"))
		m, err := Compile(CompileOptions{DataDir: dir, Seed: seed, Clock: ClockLocal})
		if err != nil {
			t.Fatal(err)
		}
		out := m.Flights[0]
		if out.From != "WAA" || out.BlockMin != 528 {
			t.Fatalf("the flight out is %+v", out)
		}
		dep := wrapDay(out.DepMin)
		morning, evening := dep >= 360 && dep <= 775, dep >= 1215 && dep <= 1435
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
// arrivals begins at 07:30 and the last at 22:30 - 15 - 45 - 15 = 21:15.
// The 4 are 275 minutes apart: 07:30, 12:05, 16:40 and 21:15. The wave
// of the night begins at 23:00. A wave of departures begins 15 + 45 = 60
// minutes after its wave of arrivals, and the wave of the dawn at 06:00.
//
// A hub with 230 departures has (230 + 12) / 25 = 9 banks. A wave has
// 230 / 10 = 23 flights and is 15 minutes wide. A hub with 900
// departures has 10 banks, which is the most, and a wave of 900 / 11 =
// 81 flights is 40 minutes wide.
func TestTheBanksOfAHub(t *testing.T) {
	h := newHub(12, 0)
	if want := []int{450, 725, 1000, 1275, 1380}; !reflect.DeepEqual(h.arr, want) {
		t.Errorf("the waves of arrivals begin at %v, want %v", h.arr, want)
	}
	if want := []int{360, 510, 785, 1060, 1335}; !reflect.DeepEqual(h.dep, want) {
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
// at a minute in steps of 5. A wave of departures is 335 minutes after
// the wave of arrivals before the last, and the dawn is 420 minutes
// after the night. The connections in 45 to 180 minutes are therefore
// the pairs of 1 flight in a wave of arrivals and 1 flight in the wave
// of departures that follows, less the pairs that go back to the airport
// that they came from.
func TestTheFlightsOfAHubAreInItsBanks(t *testing.T) {
	arr, dep := []int{450, 725, 1000, 1275, 1380}, []int{360, 510, 785, 1060, 1335}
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

// The lines of a compiled world by the local clock. No aircraft is in 2
// places: each leg begins where the leg before ended, after the turn of
// the type. The same holds from the last leg of a day to the first leg
// of the next day, which is 1,440 minutes after the first leg of this
// day. Each flight leaves in its carrier's operating day.
func TestTheLinesOfTheLocalClockHoldAcrossTheDay(t *testing.T) {
	m, err := Compile(CompileOptions{
		DataDir: "../../data", Seed: 1, Clock: ClockLocal,
		Countries: []string{"United Kingdom", "France"}, MaxCarriers: 6,
	})
	if err != nil {
		t.Fatal(err)
	}
	// The world by the UTC clock has 1,389 flights. Flybe, which ceased,
	// had 103 of them, and the status table takes it out (tables.go).
	if len(m.Flights) != 1286 {
		t.Fatalf("%d flights, want 1,286", len(m.Flights))
	}
	starts := map[string]int{}
	for _, c := range m.Carriers {
		starts[c.Designator] = c.DayStart
		if c.DayStart < 0 || c.DayStart >= 24*60 {
			t.Errorf("the day of %s begins at %d", c.Designator, c.DayStart)
		}
	}
	byTail := map[string][]Flight{}
	for _, f := range m.Flights {
		if ds := starts[f.Carrier]; f.DepMin < ds || f.DepMin >= ds+24*60 || f.ArrMin != f.DepMin+f.BlockMin {
			t.Errorf("%s%s leaves at %d and lands at %d: the day of its carrier begins at %d", f.Carrier, f.Number, f.DepMin, f.ArrMin, ds)
		}
		byTail[f.Tail] = append(byTail[f.Tail], f)
	}
	closed, first := 0, map[bool]int{}
	for tail, legs := range byTail {
		sort.Slice(legs, func(a, b int) bool { return legs[a].DepMin < legs[b].DepMin })
		model := equipment.ModelOf(legs[0].Carrier)
		for i := range legs {
			prev, next, day := legs[i], legs[(i+1)%len(legs)], 0
			if i == len(legs)-1 {
				day = 24 * 60
				if next.From == prev.To {
					closed++
				}
			} else if next.From != prev.To {
				t.Errorf("aircraft %s is in 2 places: it lands at %s and leaves %s", tail, prev.To, next.From)
			}
			turn := ScheduledTurn(next.Equipment, next.Seats, model, max(prev.KM, next.KM))
			if next.DepMin+day < prev.ArrMin+turn {
				t.Errorf("aircraft %s has %d minutes from %s%s to %s%s, want %d", tail, next.DepMin+day-prev.ArrMin, prev.Carrier, prev.Number, next.Carrier, next.Number, turn)
			}
		}
		// No airport of this world has a night rule, so each flight is in
		// the hours of its airports' days: it leaves from 06:00 to 22:30
		// and does not land from 00:31 to 04:59.
		for _, f := range legs {
			out, in := localMinute(m, f.From, f.DepMin), localMinute(m, f.To, f.ArrMin)
			if f.KM <= 3500 && (out < 6*60 || out > 22*60+30 || (in > 30 && in < 5*60)) {
				t.Errorf("%s%s leaves at minute %d and lands at minute %d of its airports' days", f.Carrier, f.Number, out, in)
			}
		}
		// The aircraft of a low-cost carrier leave in the first wave.
		if model != equipment.Network {
			at := localMinute(m, legs[0].From, legs[0].DepMin)
			first[at >= 6*60 && at <= 8*60+5]++
		}
	}
	if closed*10 < len(byTail)*7 {
		t.Errorf("%d of %d aircraft end the day where they begin it", closed, len(byTail))
	}
	if first[true] == 0 || first[false]*10 > first[true] {
		t.Errorf("%d aircraft of the low-cost carriers leave from 06:00 to 08:05 and %d do not", first[true], first[false])
	}
	t.Logf("%d aircraft, %d end the day where they begin it; low-cost first wave %v", len(byTail), closed, first)
}

// No flight of the schedule by the local clock is in the hours or the
// room of a night rule. The Germany of the route file has 5 airports
// with a rule: Frankfurt, Munich, Duesseldorf, Hamburg and Stuttgart.
func TestTheLocalClockPlansNoFlightIntoANightRule(t *testing.T) {
	m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Clock: ClockLocal, Countries: []string{"Germany"}})
	if err != nil {
		t.Fatal(err)
	}
	n := NewNights(m.Airports, m.Flights)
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
}

// The default clock compiles the manifests that the compiler made before
// it had a clock, byte for byte. The 4 sums are of the files that
// `worldc` of 277a94b wrote, with the time of the compilation taken out.
func TestTheDefaultClockCompilesTheSameWorld(t *testing.T) {
	for _, c := range []struct {
		name string
		opts CompileOptions
		sum  string
	}{
		{"the United Kingdom and France", CompileOptions{Countries: []string{"United Kingdom", "France"}, MaxCarriers: 6}, "0c9256eb6c79668a58e5d17dff0232d6c1142196e40f5e80c7e784b311a0d8e1"},
		{"the United States", CompileOptions{Countries: []string{"United States"}, MaxCarriers: 12}, "248b02bcc99239776a6c0f7b2152078d0d0a4d5c072c3787275ec0573111de94"},
		{"1 part in 20", CompileOptions{Scale: 0.05}, "cac6c7d526c9bd978fc933ff2f5509663ffe197531fa62f1824c12e0552a72c4"},
		{"the whole sky", CompileOptions{}, "1079c20f65045b5cd6958adba0825018651af36b1eb1c32d9a5181513ed91e4e"},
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
// the clock of UTC leaves from 06:00 to 22:30. With 130 minutes it lands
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
		{short, 5*60 + 55, [3]bool{false, false, true}},
		{short, 6 * 60, [3]bool{true, true, true}},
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

// The first wave of a base is 2 hours wide. 40 rotations leave AAA, each
// with 250 minutes of block time each way and 60 minutes on the ground
// at each end: 620 minutes for 1 aircraft, and 24,800 for the 40. The
// compiler plans 960 minutes for an aircraft in a day, so the base has
// 26 aircraft at the start. The wave has 25 minutes in steps of 5, from
// 360 to 480, and aircraft j has minute 7 x j of the 25: the first 25
// aircraft have each minute once, and the 26th has 360 again. A second
// rotation would land after 00:30, so each of the other 14 rotations has
// 1 more aircraft, which leaves in the same wave. Aircraft 1 and 26 have
// minute 7 x 1 = 7 of the wave, which is 395. Aircraft 7 and 32 have
// minute 49 - 25 = 24, which is 480. Aircraft 18 has minute 126 - 125 =
// 1, which is 365, and aircraft 19 has minute 133 - 125 = 8, which is
// 400: the next aircraft with those minutes would be the 43rd and 44th.
func TestTheFirstWaveOfABase(t *testing.T) {
	var flights []Flight
	var rots []rotation
	var ns []int
	for n := 0; n < 40; n++ {
		to := fmt.Sprintf("B%02d", n)
		flights = append(flights,
			Flight{Carrier: "ZL", From: "AAA", To: to, BlockMin: 250, Equipment: "320", Seats: 180, KM: 3000},
			Flight{Carrier: "ZL", From: to, To: "AAA", BlockMin: 250, Equipment: "320", Seats: 180, KM: 3000})
		rots = append(rots, rotation{out: 2 * n, back: 2*n + 1, ground: 60, of: 1, h: uint32(n * 37)})
		ns = append(ns, n)
	}
	p := &localPlan{flights: flights, off: map[string]int{}}
	p.lines(ns, rots)
	at := map[int]int{}
	for n := range rots {
		dep := flights[2*n].DepMin
		at[dep]++
		if dep < 360 || dep > 480 || flights[2*n+1].DepMin != dep+310 {
			t.Errorf("rotation %d leaves at %d and comes back at %d", n, dep, flights[2*n+1].DepMin)
		}
	}
	if at[360] != 2 || at[480] != 2 || at[395] != 2 || at[365] != 1 || at[400] != 1 || len(at) != 25 {
		t.Errorf("the aircraft leave at %v", at)
	}
}
