package dayplan

import (
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/atfm"
	"github.com/adamf/wholesky/internal/world"
)

// The day draws a cause with the delay of a flight, and the plan keeps
// both with the flight. The first flight of the manifest is drawn 60
// minutes late for the air system, and the others are on time: the plan
// has 60 drawn minutes with that cause for the first, and no drawn
// minutes and no cause for the second. A plan that is built again has
// the same.
//
// The minutes by who controls their cause (OwnBy), by hand:
//
//	60 of its own, 60 drawn for the air system          0, 0, 60
//	the carrier gives a new time, 90: 60 drawn          30, 0, 60
//	the carrier gives a new time, 20: 60 drawn weather  0, 20, 0
//	60 drawn with no cause, or the carrier's            60, 0, 0
//	60 drawn for security                               0, 0, 60
//	10 of its own and a slot of 30 for weather          10, 30, 0
//	10 drawn for weather and a slot of 30 for staff     0, 10, 30
func TestTheDayDrawsACauseWithADelay(t *testing.T) {
	m := testManifest()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	first := m.Flights[0]
	own := func(f world.Flight, _ time.Time) (int, int) {
		if Key(f) == Key(first) {
			return 60, 50
		}
		return 0, 0
	}
	asked := 0
	p := BuildWith(m, day, own, Options{DrawCause: func(world.Flight, time.Time) string { asked++; return DrawnAirSystem }})
	check := func(what string) {
		t.Helper()
		if a := p.Of(first); a.Own != 60 || a.Drawn != 60 || a.DrawnCause != DrawnAirSystem {
			t.Errorf("%s: the first flight has %d minutes of its own, %d drawn, and the cause %q\nwant 60, 60 and the air system", what, a.Own, a.Drawn, a.DrawnCause)
		}
		if b := p.Of(m.Flights[1]); b.Drawn != 0 || b.DrawnCause != "" {
			t.Errorf("%s: a flight that the day draws on time has %d drawn minutes and the cause %q, want none", what, b.Drawn, b.DrawnCause)
		}
	}
	check("the plan")
	if asked != 1 {
		t.Errorf("the plan asked for the cause of %d flights, want the 1 that the day draws late", asked)
	}
	p.Rebuild(m, own)
	check("the plan built again")
	if a := Build(m, day, own).Of(first); a.Drawn != 60 || a.DrawnCause != "" {
		t.Errorf("with no draw of a cause the first flight has %d drawn minutes and the cause %q, want 60 and none", a.Drawn, a.DrawnCause)
	}
	weather, staff := &atfm.Cause{Code: 'W', Location: 'A', IATA: "BOS"}, &atfm.Cause{Code: 'S', Location: 'A', IATA: "BOS"}
	for _, c := range []struct {
		what string
		f    Flight
		want [3]int
	}{
		{"60 drawn for the air system", Flight{Own: 60, Drawn: 60, DrawnCause: DrawnAirSystem}, [3]int{0, 0, 60}},
		{"a new time of 90 minutes", Flight{Own: 90, Drawn: 60, DrawnCause: DrawnAirSystem}, [3]int{30, 0, 60}},
		{"a new time of 20 minutes", Flight{Own: 20, Drawn: 60, DrawnCause: DrawnWeather}, [3]int{0, 20, 0}},
		{"60 drawn with no cause", Flight{Own: 60, Drawn: 60}, [3]int{60, 0, 0}},
		{"60 drawn for the carrier", Flight{Own: 60, Drawn: 60, DrawnCause: DrawnCarrier}, [3]int{60, 0, 0}},
		{"60 drawn for security", Flight{Own: 60, Drawn: 60, DrawnCause: DrawnSecurity}, [3]int{0, 0, 60}},
		{"a slot for weather", Flight{Own: 10, ATFM: 30, Cause: weather}, [3]int{10, 30, 0}},
		{"10 drawn for weather and a slot for staff", Flight{Own: 10, Drawn: 10, DrawnCause: DrawnWeather, ATFM: 30, Cause: staff}, [3]int{0, 10, 30}},
	} {
		if a, b, d := c.f.OwnBy(); [3]int{a, b, d} != c.want {
			t.Errorf("%s: the carrier %d, the weather %d, the air system %d; want %v", c.what, a, b, d, c.want)
		}
	}
}
