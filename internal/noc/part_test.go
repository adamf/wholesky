package noc

import (
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// The part of the world that a play is planned on has the clock of the
// world.
//
// XX flies XX0001 in a world by the local clock, and YY flies YY0002
// between 2 other airports. The part of a play of XX with nothing in
// the weather has the flight of XX and not the flight of YY, and the
// days of its plan are operating days. Until 31 December 2026 the part
// was a manifest made field by field, with no clock: the days of the
// plan were UTC days.
func TestThePartOfAPlayHasTheClockOfTheWorld(t *testing.T) {
	day := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	w := &world.Manifest{Clock: world.ClockLocal, Layouts: world.LayoutsByCarrier,
		Airports: []world.Airport{{IATA: "AAA"}, {IATA: "BBB"}, {IATA: "CCC"}, {IATA: "DDD"}},
		Carriers: []world.Carrier{{Designator: "XX", Hub: "AAA", DayStart: 300}, {Designator: "YY", Hub: "CCC"}},
		Flights: []world.Flight{
			{Carrier: "XX", Number: "0001", From: "AAA", To: "BBB", DepMin: 600, ArrMin: 700, BlockMin: 100},
			{Carrier: "YY", Number: "0002", From: "CCC", To: "DDD", DepMin: 600, ArrMin: 700, BlockMin: 100},
		}}
	sub := (&Model{World: w, Carrier: "XX", Day: day}).sub(Realisation{})
	if sub.Clock != world.ClockLocal || sub.Layouts != world.LayoutsByCarrier {
		t.Errorf("the part has the clock %q and the layouts %q, want those of the world", sub.Clock, sub.Layouts)
	}
	if len(sub.Flights) != 1 || sub.Flights[0].Carrier != "XX" || len(sub.Carriers) != 2 || len(sub.Airports) != 4 {
		t.Errorf("the part has %d flights, %d carriers and %d airports, want 1, 2 and 4", len(sub.Flights), len(sub.Carriers), len(sub.Airports))
	}
	if !dayplan.DaysOf(sub, day).Local {
		t.Error("the days of the plan of the part are UTC days")
	}
	if len(w.Flights) != 2 {
		t.Error("the world lost a flight when a part of it was made")
	}
}
