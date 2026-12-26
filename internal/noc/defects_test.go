package noc

import (
	"fmt"
	"testing"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// A projection finds no defect.
//
// An aircraft finds a defect of its air conditioning pack before 0600 at
// Denver, which is no station of the carrier. It was to fly UA11 DEN-BOS
// 0600-0930, which is 210 minutes, and with 1 pack it flies no leg of more
// than 180 minutes. The plan of the world has UA11 with no aircraft, and
// UA12 after it. A projection plays the day from the schedule, with the
// weather and the crews: it has the 4 flights of the carrier, and cancels
// none.
func TestAProjectionFindsNoDefect(t *testing.T) {
	tail := ""
	for i := 100; i < 400000 && tail == ""; i++ {
		name := fmt.Sprintf("N%d", i)
		if it, minute, ok := dayplan.Drawn("UA/"+name, 0); ok && it.Number == "21-52" && minute < 6*60 {
			tail = name
		}
	}
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: 150, Tail: tail, Equipment: "738"}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		leg("0002", "BOS", "ORD", 10*60, 12*60, "N1"),
		leg("0011", "DEN", "BOS", 6*60, 9*60+30, tail),
		leg("0012", "BOS", "DEN", 11*60, 15*60, tail),
	}}
	state := map[string]dayplan.CheckState{"UA/N1": {Days: 1, Since: 12*60 - 24*60}, "UA/" + tail: {Days: 0, Since: 15*60 - 24*60}}
	plan := dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Checks: state})
	if !plan.Of(m.Flights[2]).ForLimit() || !plan.Of(m.Flights[3]).NoAircraft() {
		t.Fatalf("the plan of the world: UA11 %+v, UA12 %+v", plan.Of(m.Flights[2]), plan.Of(m.Flights[3]))
	}
	model := &Model{World: m, Carrier: "UA", Day: day}
	if err := model.Prepare(); err != nil {
		t.Fatal(err)
	}
	im := model.Play(Realisation{}, Decided{})
	if im.Flights != 4 || im.Cancelled != 0 {
		t.Errorf("the projection has %d flights and cancels %d, want 4 and 0", im.Flights, im.Cancelled)
	}
}
