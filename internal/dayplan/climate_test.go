package dayplan

import (
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// pinnedAir is the air of 3 systems as the draw gives it: see the test of
// the draw.
var pinnedAir = [3]float64{-1.3, 0.4, -5.5}

// snowWorld is a hub that the world draws a weather system over, and 3
// airports within 40 km of it.
//
// HUB has 24 arrivals from FAR, 1 in each hour, so it is the 1 busy
// airport of the world: the world draws 1 system for a day, centred on
// it, with the name HUBA. A system has a radius of 200 km or more. COLD,
// WARM and NONE each have 1 arrival from the hub, and are under the
// system. FAR is 2,500 km away. Each time of dep is a departure of 180
// seats from COLD, and one from WARM, to FAR.
func snowWorld(dep ...int) *world.Manifest {
	m := &world.Manifest{
		Airports: []world.Airport{
			{IATA: "HUB", Lat: 50, Lon: 8}, {IATA: "COLD", Lat: 50.2, Lon: 8.2}, {IATA: "WARM", Lat: 50.3, Lon: 8.1},
			{IATA: "NONE", Lat: 49.8, Lon: 7.8}, {IATA: "FAR", Lat: 35, Lon: 33},
		},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "HUB"}},
	}
	leg := func(n int, from, to string, at int) {
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: pad(n), From: from, To: to, DepMin: at, ArrMin: at + 180, BlockMin: 180,
			Tail: "N" + itoa(n), Equipment: "738", Seats: 180})
	}
	for i := 0; i < 24; i++ {
		leg(100+i, "FAR", "HUB", i*60)
	}
	leg(201, "HUB", "COLD", 300)
	leg(202, "HUB", "WARM", 310)
	leg(203, "HUB", "NONE", 320)
	for i, at := range dep {
		leg(301+2*i, "COLD", "FAR", at)
		leg(302+2*i, "WARM", "FAR", at)
	}
	return m
}

// A drawn system brings snow to an airport when the airport's mean of the
// month and the system's own difference from the mean are 1.0 degrees or
// less. The 2 are added in tenths of a degree.
//
// Chicago O'Hare has -3.5 degrees in January: it has snow under a system
// that is 4.5 degrees warmer than the mean, and none under one that is
// 4.6 warmer. New York JFK has 0.6: snow at 0.4 and none at 0.5. An
// airport of 9.0 degrees has snow only under the coldest system, and one
// of -7.0 under each system.
func TestSnowFallsAtOneDegreeAndBelow(t *testing.T) {
	for _, c := range []struct {
		mean, air float64
		want      bool
	}{
		{-3.5, 4.5, true}, {-3.5, 4.6, false}, {0.6, 0.4, true}, {0.6, 0.5, false},
		{9.0, -8.0, true}, {9.1, -8.0, false}, {-7.0, 8.0, true}, {-6.9, 8.0, false},
		{1.0, 0, true}, {1.1, 0, false}, {25, -8, false}, {-30, 8, true},
	} {
		if got := Snows(c.mean, c.air); got != c.want {
			t.Errorf("a mean of %v degrees under a system of %+v: snow %v, want %v", c.mean, c.air, got, c.want)
		}
	}
}

// The difference of a system's air from the mean of the month is a whole
// number of tenths of a degree from -8.0 to +8.0, and is the same each
// time that it is asked. The 2 values here are those that the draw gives:
// a change to the draw changes the weather of each day.
func TestTheAirOfASystemIsDrawnFromTheDateAndTheName(t *testing.T) {
	day := time.Date(2027, time.January, 24, 0, 0, 0, 0, time.UTC)
	low, high := 0.0, 0.0
	seen := map[float64]bool{}
	for i := 0; i < 2000; i++ {
		name := fmt.Sprintf("X%dA", i)
		air := SystemAir(day, name)
		if air < -SnowSpread || air > SnowSpread || math.Abs(air*10-math.Round(air*10)) > 1e-9 {
			t.Fatalf("the air of %s is %v", name, air)
		}
		if again := SystemAir(day, name); again != air {
			t.Fatalf("the air of %s is %v and then %v", name, air, again)
		}
		low, high = math.Min(low, air), math.Max(high, air)
		seen[air] = true
	}
	if low != -8 || high != 8 || len(seen) != 161 {
		t.Errorf("2,000 systems have air from %v to %v with %d values, want -8 to 8 with 161", low, high, len(seen))
	}
	for _, c := range []struct {
		day  time.Time
		name string
		want float64
	}{
		{day, "PEKA", pinnedAir[0]}, {day.AddDate(0, 0, 1), "PEKA", pinnedAir[1]}, {day, "ORDB", pinnedAir[2]},
	} {
		if got := SystemAir(c.day, c.name); got != c.want {
			t.Errorf("the air of %s on %s is %v, want %v", c.name, c.day.Format("2 January 2006"), got, c.want)
		}
	}
}

// A system that the world draws brings snow to the airports under it that
// are cold enough on the day, and de-icing is in force there for the hours
// of the system.
//
// The system HUBA has air of some difference from the mean, the same at
// each airport. COLD has a mean that makes the day 1.0 degrees there, and
// WARM one that makes it 1.1. NONE has no temperature, and the hub has -30
// degrees. The system brings snow to COLD and to the hub. A departure of
// 180 seats from COLD in the hours of the system is de-iced in 15 minutes.
// One from WARM is not, and neither is one from COLD at the minute at
// which the system ends.
func TestADrawnSystemBringsSnowByTheClimate(t *testing.T) {
	air := SystemAir(testDay, "HUBA")
	climate := func(iata string, month time.Month) (float64, bool) {
		if month != time.November {
			t.Errorf("the plan of 26 November asks for the mean of %s", month)
		}
		switch iata {
		case "HUB":
			return -30, true
		case "COLD":
			return 1.0 - air, true
		case "WARM":
			return 1.1 - air, true
		}
		// An airport with no temperature has none, whatever the number.
		return -50, false
	}
	first := BuildWith(snowWorld(), testDay, calm, Options{Climate: climate})
	if len(first.Weather) != 1 {
		t.Fatalf("the world draws 1 system: %+v", first.Weather)
	}
	start, end := first.Weather[0].Start, first.Weather[0].End
	m := snowWorld(start+10, end)
	p := BuildWith(m, testDay, calm, Options{Climate: climate})
	cells, _, _ := p.Picture()
	c := cells[0]
	if len(cells) != 1 || c.Name != "HUBA" || c.Kind != "" || !c.Drawn || c.Air != air || c.Start != start || c.End != end {
		t.Fatalf("the system is HUBA with air of %v from %d to %d: %+v", air, start, end, cells)
	}
	if want := []string{"COLD", "HUB", "NONE", "WARM"}; !reflect.DeepEqual(c.Airports, want) {
		t.Fatalf("the system is over %v, want %v", c.Airports, want)
	}
	if want := []string{"COLD", "HUB"}; !reflect.DeepEqual(c.Snow, want) {
		t.Errorf("the system brings snow to %v, want %v", c.Snow, want)
	}
	for ap, want := range map[string]string{"COLD": KindSnow, "HUB": KindSnow, "WARM": "", "NONE": "", "FAR": ""} {
		if got := c.KindAt(ap); got != want {
			t.Errorf("the system brings %q to %s, want %q", got, ap, want)
		}
	}
	inForce := func(p *Plan, ap string, at int) bool {
		on, _ := p.DeIcing(ap, at)
		return on
	}
	for _, c := range []struct {
		ap   string
		at   int
		want bool
	}{{"COLD", start, true}, {"COLD", start - 1, false}, {"COLD", end - 1, true}, {"COLD", end, false}, {"HUB", start, true}, {"WARM", start, false}, {"NONE", start, false}, {"FAR", start, false}} {
		if got := inForce(p, c.ap, c.at); got != c.want {
			t.Errorf("de-icing at %s at minute %d: %v, want %v", c.ap, c.at, got, c.want)
		}
	}
	got := fates(p, m)
	if a := got["301"]; a.DeIce != 15 || a.DeIced != 1 || a.DepDelay != 15 || a.ArrDelay != 15 {
		t.Errorf("the departure from COLD in the snow is de-iced in 15 minutes: %+v", a)
	}
	for _, n := range []string{"302", "303", "304"} {
		if a := got[n]; a.DeIce != 0 || a.DeIced != 0 || a.DepDelay != 0 {
			t.Errorf("UA%s is not de-iced: %+v", n, a)
		}
	}
	if _, _, sum := p.Picture(); sum.DeIced != 1 || sum.DeIceMin != 15 {
		t.Errorf("1 flight is de-iced in 15 minutes: %+v", sum)
	}
	noRestart(t, p)
	unchanged(t, p, m, -1)

	// The same day is drawn the same.
	if again, _, _ := BuildWith(m, testDay, calm, Options{Climate: climate}).Picture(); !reflect.DeepEqual(again, cells) {
		t.Errorf("the day is drawn as %+v and then as %+v", cells, again)
	}
	// A plan that is saved and put back has the snow, on a plan of a world
	// where each airport is warm. Its airports worked again change nothing.
	warm := func(string, time.Month) (float64, bool) { return 25, true }
	fresh := BuildWith(m, testDay, calm, Options{Climate: warm})
	if cells, _, _ := fresh.Picture(); len(cells) != 1 || len(cells[0].Snow) != 0 || inForce(fresh, "COLD", start) {
		t.Fatalf("a warm world has no snow: %+v", cells)
	}
	if a := fates(fresh, m)["301"]; a.DeIce != 0 || a.DepDelay != 0 {
		t.Errorf("in a warm world the departure from COLD is not de-iced: %+v", a)
	}
	if err := fresh.Restore(m, p.Snapshot(m)); err != nil {
		t.Fatal(err)
	}
	if changed := fresh.Surface(m, 0); len(changed) != 0 || !inForce(fresh, "COLD", start) || inForce(fresh, "WARM", start) {
		t.Errorf("the plan put back has snow at COLD only, and its airports change nothing: %v", changed)
	}
	for n, a := range fates(fresh, m) {
		if a != got[n] {
			t.Errorf("UA%s is %+v after the restart, and was %+v", n, a, got[n])
		}
	}
	// A new day of the plan is drawn with the same temperatures.
	p.Rebuild(m, calm)
	if cells, _, _ := p.Picture(); len(cells) != 1 || !reflect.DeepEqual(cells[0].Snow, []string{"COLD", "HUB"}) {
		t.Errorf("the new day has snow at %+v", cells)
	}
	if a := fates(p, m)["301"]; a.DeIce != 15 {
		t.Errorf("on the new day the departure from COLD is de-iced: %+v", a)
	}
	// With no airports, no flight is de-iced.
	off := BuildWith(m, testDay, calm, Options{Climate: climate, NoAirports: true})
	if a := fates(off, m)["301"]; a.DeIce != 0 || a.DepDelay != 0 || inForce(off, "COLD", start) {
		t.Errorf("with no airports the departure from COLD is not de-iced: %+v", a)
	}
	// The table of the record has no airport of this world: with no
	// temperatures of its own the plan draws no snow.
	bare := BuildWith(m, testDay, calm, Options{})
	if cells, _, _ := bare.Picture(); len(cells) != 1 || len(cells[0].Snow) != 0 {
		t.Errorf("airports that the record does not have are drawn snow: %+v", cells)
	}
}

// A system that somebody adds to the day brings the kind that it says. One
// that says no kind brings no snow, however cold the airport is: only the
// world's own draw is by the climate. A system that has the airports of a
// draw brings snow to those airports.
//
// 1 departure of 180 seats leaves COLD and 1 leaves WARM at 1000, under a
// system from 0900 to 1200 that leaves the runway its rate.
func TestASystemThatIsAddedBringsTheKindThatItSays(t *testing.T) {
	cold := func(string, time.Month) (float64, bool) { return -30, true }
	m := snowWorld(600)
	for _, c := range []struct {
		name       string
		cell       Cell
		cold, warm int
	}{
		{"no kind", Cell{}, 0, 0},
		{"snow", Cell{Kind: KindSnow}, 15, 15},
		{"freezing rain", Cell{Kind: KindFreezingRain}, 15, 15},
		{"rain", Cell{Kind: KindRain}, 0, 0},
		{"no kind with the snow of a draw at COLD", Cell{Snow: []string{"COLD"}}, 15, 0},
		{"rain with the snow of a draw at COLD", Cell{Kind: KindRain, Snow: []string{"COLD"}}, 0, 0},
	} {
		cell := c.cell
		cell.Name, cell.Start, cell.End, cell.Factor, cell.Airports = "ADDED", 540, 720, 1, []string{"COLD", "WARM"}
		p := BuildWith(m, testDay, calm, Options{Weather: []Cell{cell}, Climate: cold})
		got := fates(p, m)
		if a, b := got["301"], got["302"]; a.DeIce != c.cold || b.DeIce != c.warm {
			t.Errorf("a system that says %s: %d minutes at COLD and %d at WARM, want %d and %d", c.name, a.DeIce, b.DeIce, c.cold, c.warm)
		}
		cells, _, _ := p.Picture()
		if len(cells) != 1 || cells[0].Drawn || cells[0].Air != 0 || !reflect.DeepEqual(cells[0].Snow, c.cell.Snow) {
			t.Fatalf("a system that says %s is as it was added: %+v", c.name, cells)
		}
		// The kind at an airport is the kind that the system says, and snow
		// where a system that says none has the snow of a draw.
		want := c.cell.Kind
		if want == "" && len(c.cell.Snow) > 0 {
			want = KindSnow
		}
		if got, warm := cells[0].KindAt("COLD"), cells[0].KindAt("WARM"); got != want || warm != c.cell.Kind {
			t.Errorf("a system that says %s brings %q to COLD and %q to WARM, want %q and %q", c.name, got, warm, want, c.cell.Kind)
		}
	}
}

// A ground delay program for a drawn system says snow when the system
// brings snow to the airport, and says no weather when it does not.
//
// The hub of the queue is in the United States, and has 6 arrivals an
// hour from 0800 to 1600. On each of 30 days the world draws 1 system
// over it. On the days on which the system holds an arrival, the command
// centre issues a program.
func TestAProgramForADrawnSystemSaysSnow(t *testing.T) {
	m := queueManifest("United States", "UA")
	programs := 0
	for d := 0; d < 30; d++ {
		day := testDay.AddDate(0, 0, d)
		for want, mean := range map[string]float64{KindSnow: -30, "": 25} {
			p := BuildWith(m, day, calm, Options{Climate: func(string, time.Month) (float64, bool) { return mean, true }})
			_, regs, _ := p.Picture()
			for _, r := range regs {
				if r.Kind != KindGDP {
					continue
				}
				programs++
				if r.Wx != want {
					t.Errorf("on day %d the program at %s says %q at %v degrees, want %q", d, r.Airport, r.Wx, mean, want)
				}
			}
		}
	}
	if programs < 10 {
		t.Errorf("30 days have %d programs: the test shows nothing", programs)
	}
}
