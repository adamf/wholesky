package sim

import (
	"testing"

	"github.com/adamf/jetway/pkg/atfm"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/rights"
	"github.com/adamf/wholesky/internal/world"
)

// A delay has the cause of the event that began it. An aircraft flies
// ZZ1, ZZ2 and ZZ3. A slot of air traffic control holds ZZ1 for 90
// minutes. ZZ2 and ZZ3 wait 90 minutes for the late aircraft. Each of the
// 90 minutes of ZZ3 began with the slot: the cause is air traffic
// control under each rule. Before 1 January 2027 the cause of ZZ3 was the
// carrier's, because ZZ3 has no slot of its own.
//
// With 90 minutes of the carrier's own on ZZ1 the cause of ZZ3 is the
// carrier's.
//
// The shares. ZZ1 has a slot of 60 minutes and 30 minutes of its own.
// ZZ2 waits 90 minutes for the aircraft, 60 of the slot and 30 of the
// carrier, and has 30 minutes of its own: 60 and 60. ZZ3 waits 120
// minutes, 60 and 60: the minutes of air traffic control are no fewer
// than the carrier's, and the cause is air traffic control. With 31
// minutes of its own on ZZ2, ZZ3 waits 121 minutes, 60 of the slot and
// 61 of the carrier: the cause is the carrier's.
//
// A crew. ZZ3 waits 90 minutes for a crew off ZZ9, which a slot held for
// 90 minutes. The judgment on Regulation 261 is of the same aircraft, and
// the cause is the carrier's. Canada's rule is of an earlier delay, and
// the cause is air traffic control. The rule of the United States has no
// word, and the model takes Canada's.
func TestADelayHasTheCauseOfTheEventThatBeganIt(t *testing.T) {
	leg := func(n string, dep int) world.Flight {
		return world.Flight{Carrier: "ZZ", Number: n, From: "AAA", To: "BBB", DepMin: dep, ArrMin: dep + 60}
	}
	one, two, three, nine := leg("0001", 300), leg("0002", 420), leg("0003", 540), leg("0009", 400)
	var fates map[string]dayplan.Flight
	var crews map[string]world.Flight
	lines := map[string]world.Flight{dayplan.Key(two): one, dayplan.Key(three): two}
	ask := func(reg rights.Regime) rights.Cause {
		c := &causer{memo: map[string]minutesBy{},
			fate:    func(f world.Flight) dayplan.Flight { return fates[dayplan.Key(f)] },
			before:  func(f world.Flight) (world.Flight, bool) { g, ok := lines[dayplan.Key(f)]; return g, ok },
			crewOff: func(f world.Flight) (world.Flight, bool) { g, ok := crews[dayplan.Key(f)]; return g, ok }}
		return c.of(three, reg)
	}
	late := func(minutes int) dayplan.Flight {
		return dayplan.Flight{LateAircraft: minutes, DepDelay: minutes, ArrDelay: minutes}
	}
	regimes := []rights.Regime{rights.EU261, rights.Canada, rights.US}
	check := func(what string, want ...rights.Cause) {
		t.Helper()
		for i, reg := range regimes {
			if got := ask(reg); got != want[i] {
				t.Errorf("%s, under %s: the cause of ZZ3 is %q, want %q", what, reg, got, want[i])
			}
		}
	}
	set := func(a, b, c dayplan.Flight) {
		fates = map[string]dayplan.Flight{dayplan.Key(one): a, dayplan.Key(two): b, dayplan.Key(three): c}
	}
	slot := func(minutes, own int) dayplan.Flight {
		return dayplan.Flight{ATFM: minutes, Own: own, DepDelay: minutes + own, ArrDelay: minutes + own}
	}
	set(slot(90, 0), late(90), late(90))
	check("a slot of 90 minutes on ZZ1", rights.ATC, rights.ATC, rights.ATC)
	if got := ownCause(fates[dayplan.Key(three)]); got != rights.Carrier {
		t.Errorf("by what happened to ZZ3 itself the cause is %q, want the carrier's, as it was before", got)
	}
	weather := slot(90, 0)
	weather.Cause = &atfm.Cause{Code: 'W', Location: 'A', IATA: "BBB"}
	set(weather, late(90), late(90))
	check("a slot of 90 minutes for weather on ZZ1", rights.Weather, rights.Weather, rights.Weather)
	set(dayplan.Flight{Own: 90, DepDelay: 90, ArrDelay: 90}, late(90), late(90))
	check("90 minutes of the carrier's own on ZZ1", rights.Carrier, rights.Carrier, rights.Carrier)
	// The shares: 60 and 60, and then 60 and 61.
	second := late(90)
	second.Own, second.DepDelay, second.ArrDelay = 30, 120, 120
	set(slot(60, 30), second, late(120))
	check("a slot of 60 minutes, and 30 and 30 of the carrier's own", rights.ATC, rights.ATC, rights.ATC)
	first := slot(60, 30)
	first.Cause = &atfm.Cause{Code: 'W', Location: 'A', IATA: "BBB"}
	set(first, second, late(120))
	check("a slot of 60 minutes for weather, and 30 and 30 of the carrier's own", rights.Weather, rights.Weather, rights.Weather)
	second.Own, second.DepDelay, second.ArrDelay = 31, 121, 121
	set(slot(60, 30), second, late(121))
	check("a slot of 60 minutes, and 30 and 31 of the carrier's own", rights.Carrier, rights.Carrier, rights.Carrier)
	// The time on the ground takes up 60 of the 90 minutes of the slot:
	// ZZ2 waits 30 minutes for the aircraft and has 40 of its own. ZZ3
	// waits 70 minutes, 30 of the slot and 40 of the carrier.
	second = late(30)
	second.Own, second.DepDelay, second.ArrDelay = 40, 70, 70
	set(slot(90, 0), second, late(70))
	check("a slot of 90 minutes of which ZZ2 waits 30, and 40 of the carrier's own", rights.Carrier, rights.Carrier, rights.Carrier)
	// The aircraft of ZZ3 came late, and no leg before it is in the plan:
	// the wait is the carrier's own.
	delete(lines, dayplan.Key(three))
	set(slot(90, 0), late(90), late(90))
	check("no leg before ZZ3", rights.Carrier, rights.Carrier, rights.Carrier)
	lines[dayplan.Key(three)] = two
	// A crew off ZZ9.
	crews = map[string]world.Flight{dayplan.Key(three): nine}
	set(dayplan.Flight{}, dayplan.Flight{}, dayplan.Flight{LateCrew: 90, DepDelay: 90, ArrDelay: 90})
	fates[dayplan.Key(nine)] = slot(90, 0)
	check("a crew off ZZ9, which a slot held", rights.Carrier, rights.ATC, rights.ATC)
	// The wait at the gate for the work on a defect is the carrier's: 50
	// minutes of it are more than a slot of 40.
	set(dayplan.Flight{}, dayplan.Flight{}, dayplan.Flight{Fix: 50, ATFM: 40, DepDelay: 90, ArrDelay: 90})
	check("a slot of 40 minutes and 50 for a defect", rights.Carrier, rights.Carrier, rights.Carrier)
	// A cancelled flight has the cause of its cancellation.
	set(slot(90, 0), late(90), dayplan.Flight{Cancelled: true, Code: "A", Reason: "crew: no crew", LateAircraft: 90})
	check("ZZ3 cancelled for its crew", rights.Crew, rights.Crew, rights.Crew)
}
