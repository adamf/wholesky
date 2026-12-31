package noc

import (
	"reflect"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// nightWorld is a carrier of France with 1 aircraft and 4 flights. start
// is the minute of the UTC day at which its day begins, and the times of
// the flights are by the clock of its airports, which is start minutes
// behind the UTC clock:
//
//	0001 HUB-OUT 2000-2100, late by 180 minutes
//	0002 OUT-HUB 0600-0700
//	0003 OUT-HUB 1800-1900, late by 60 minutes
//	0004 HUB-OUT 2230-2330, late by 180 minutes when night is set
func nightWorld(start int, zone, clock string) *world.Manifest {
	m := &world.Manifest{Clock: clock,
		Airports: []world.Airport{{IATA: "HUB", Country: "France", Lat: 48, Lon: 2, TZ: zone}, {IATA: "OUT", Country: "France", Lat: 44, Lon: 5, TZ: zone}},
		Carriers: []world.Carrier{{Designator: "XX", Country: "France", Hub: "HUB", DayStart: start}},
	}
	leg := func(num, from, to string, dep, arr int) {
		m.Flights = append(m.Flights, world.Flight{Carrier: "XX", Number: num, From: from, To: to, DepMin: dep/100*60 + dep%100 + start, ArrMin: arr/100*60 + arr%100 + start,
			BlockMin: 60, Tail: "N" + num, Equipment: "320", Seats: 180, KM: 500})
	}
	leg("0001", "HUB", "OUT", 2000, 2100)
	leg("0002", "OUT", "HUB", 600, 700)
	leg("0003", "OUT", "HUB", 1800, 1900)
	leg("0004", "HUB", "OUT", 2230, 2330)
	return m
}

// A passenger's night is by the carrier's day and by the clock of the
// airport.
//
// The carrier's day begins at 09:00 UTC, which is 00:00 at its airports.
// Flight 0001 leaves at 20:00 by that clock and is 180 minutes late: it
// leaves at 23:00, in the same day, and its 100 passengers have meals and
// no hotel. Flight 0003 lands at the hub at 19:00 and is 60 minutes late:
// 13 of its 100 passengers miss a connection, and their next flight is at
// 21:30 by the clock of the hub, which is before 22:30: they have no
// night. 50 passengers of flight 0001 miss a connection too, and their
// next flight is after the end of the day: 63 together. Each figure of
// the play is the same as in the world whose day begins at 00:00 UTC with
// the UTC clock at its airports.
//
// With flight 0004 also 180 minutes late, from 22:30 to 01:30 of the next
// day, its 100 passengers have a meal and a hotel, 1,500 and 15,000 cents
// each, and the model gives the same again to the 50 of them who miss a
// connection: 150 times 16,500 is 2,475,000 cents more of care.
//
// Until 31 December 2026 the model counted the night from minute 1,440
// and from 22:30 UTC. The flight at 20:00 by the clock of its airport is
// at minute 1,740 of a day that begins at minute 540, and its passengers
// had a hotel.
func TestThePassengersNightIsByTheCarriersDay(t *testing.T) {
	play := func(start int, zone, clock string, night bool) Impact {
		late := map[string]int{"0001": 180, "0003": 60}
		if night {
			late["0004"] = 180
		}
		m := &Model{World: nightWorld(start, zone, clock), Carrier: "XX", Day: day, Connecting: 0.5,
			Own:    func(f world.Flight, _ time.Time) (int, int) { return late[f.Number], late[f.Number] },
			Booked: func(world.Flight) int { return 100 }}
		if err := m.Prepare(); err != nil {
			t.Fatal(err)
		}
		return m.Play(m.Realise(Scenario{}, []float64{0.5, 0.5, 0.5, 0.5, 0.5}, 1), Decided{})
	}
	utc, local := play(0, "Etc/UTC", "", false), play(540, "Etc/GMT+9", world.ClockLocal, false)
	if utc.Care == 0 || utc.PaxMisconnected != 63 {
		t.Fatalf("the world at 00:00 UTC has %d cents of care and %d passengers who miss a connection; want care, and 63 passengers", utc.Care, utc.PaxMisconnected)
	}
	if !reflect.DeepEqual(utc, local) {
		t.Errorf("the play of the world whose day begins at 09:00 UTC is not that of the world at 00:00 UTC:\n\tat 00:00 UTC: %+v\n\tat 09:00 UTC: %+v", utc, local)
	}
	for _, c := range []struct {
		name  string
		start int
		zone  string
		clock string
	}{{"00:00 UTC", 0, "Etc/UTC", ""}, {"09:00 UTC", 540, "Etc/GMT+9", world.ClockLocal}} {
		with := play(c.start, c.zone, c.clock, true)
		if got := with.Care - utc.Care; got != 2475000 {
			t.Errorf("day start %s: the night of flight 0004 adds %d cents of care; want 2,475,000: a meal and a hotel for 100 passengers and for the 50 who miss a connection", c.name, got)
		}
	}
}
