package sim

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// A recorded day flies the record's delays. Until 20 December 2026 its
// plan took no added weather and no stop, and the world answered as it
// does for an event that it took: "0 flights changed across 0 carriers".
// The event went on the forecast of each operations centre. A model in a
// seat projected such a ground stop, was told that to thin the schedule
// was the cheapest plan, and cancelled 12 flights ahead of a stop that
// never came. The plan of a recorded day now takes the event: the
// recorded flights still on the ground are held, and the answer counts
// them. The figures are those of the plan's own test of the same day.
func TestAnEventAddedToARecordedDayChangesItsFlights(t *testing.T) {
	m := &world.Manifest{
		Replay: &world.Replay{Source: "a record"},
		Airports: []world.Airport{
			{IATA: "HUB", ICAO: "XHUB", Country: "United States", Lat: 40, Lon: -90},
			{IATA: "OUT", ICAO: "XOUT", Country: "United States", Lat: 42, Lon: -84},
		},
		Carriers: []world.Carrier{{Designator: "AA", Hub: "HUB"}, {Designator: "BB", Hub: "OUT"}},
		Flights: []world.Flight{
			{Carrier: "BB", Number: "0010", From: "OUT", To: "HUB", DepMin: 590, ArrMin: 680, Actual: &world.Actual{DepDelay: 15, ArrDelay: 10}},
			{Carrier: "AA", Number: "0001", From: "OUT", To: "HUB", DepMin: 600, ArrMin: 690, Tail: "N1", Actual: &world.Actual{DepDelay: 10, ArrDelay: 0}},
			{Carrier: "AA", Number: "0002", From: "HUB", To: "OUT", DepMin: 750, ArrMin: 840, Tail: "N1", Actual: &world.Actual{DepDelay: 5, ArrDelay: -5}},
			{Carrier: "BB", Number: "0011", From: "OUT", To: "HUB", DepMin: 630, ArrMin: 720, Actual: &world.Actual{DepDelay: 150, ArrDelay: 140}},
			// A carrier of the schedule that this world does not fly. The
			// stop holds its flight, to 1220, and the answer does not count it.
			{Carrier: "CC", Number: "0007", From: "OUT", To: "HUB", DepMin: 610, ArrMin: 700, Actual: &world.Actual{}},
		},
	}
	// 6 arrivals in the hour from 0800: the hub's rate is 6 an hour.
	for i := 0; i < 6; i++ {
		arr := 8*60 + i*10
		m.Flights = append(m.Flights, world.Flight{Carrier: "BB", Number: "010" + string(rune('0'+i)), From: "OUT", To: "HUB", DepMin: arr - 90, ArrMin: arr, Actual: &world.Actual{}})
	}
	day := time.Date(2025, 11, 26, 0, 0, 0, 0, time.UTC)
	s := &Sim{
		clock:    &simClock{},
		noc:      &nocDesk{},
		airports: map[string]world.Airport{"HUB": m.Airports[0], "OUT": m.Airports[1]},
		Manifest: m,
		fate:     dayplan.Build(m, day, nil),
		// The world flies AA and BB, and the schedule has a third carrier.
		Flights: map[string][]world.Flight{"AA": nil, "BB": nil},
	}
	// 0930, and the day paused.
	s.clock.Sync(time.Now(), 570, 0)
	res, err := s.applyInject(context.Background(), nocEvent{Kind: "groundstop", Airport: "HUB", Start: 600, Duration: 120})
	if err != nil {
		t.Fatalf("a ground stop added to a recorded day: %v", err)
	}
	// BB10 and AA1 are held to 1200 and 1210, and AA2 waits for the
	// aircraft of AA1. BB11 leaves after the stop, as recorded.
	if !strings.Contains(res, "3 flights changed across 2 carriers") {
		t.Errorf("the world answered %q, want 3 flights changed across 2 carriers", res)
	}
	if a := s.fate.Of(m.Flights[1]); a.DepDelay != 130 || a.ArrDelay != 120 || a.Regulation != "XHUBGS26" {
		t.Errorf("AA1 leaves at 1210, 130 late, and lands 120 late: %+v", a)
	}
	if a := s.fate.Of(m.Flights[2]); a.DepDelay != 90 || a.LateAircraft != 85 {
		t.Errorf("AA2 waits for the aircraft and leaves 90 late: %+v", a)
	}
	if a := s.fate.Of(m.Flights[3]); a.DepDelay != 150 || a.Regulation != "" {
		t.Errorf("BB11 leaves after the stop, as recorded: %+v", a)
	}
	if n := len(s.noc.events); n != 1 {
		t.Errorf("the forecast has %d events after 1 was taken, want 1", n)
	}
}

// A regulation's rate is said in the words that are true of it.
func TestARegulationsRateInWords(t *testing.T) {
	for _, c := range []struct {
		r    dayplan.Regulation
		want string
	}{
		{dayplan.Regulation{Rate: 3, NormalRate: 6}, "3 of 6 an hour"},
		{dayplan.Regulation{Rate: 0, NormalRate: 6}, "none, then 6 an hour"},
		{dayplan.Regulation{Recorded: true}, "from the record"},
	} {
		if got := rateText(c.r); got != c.want {
			t.Errorf("the rate of %+v reads %q, want %q", c.r, got, c.want)
		}
	}
}

// The list of regulations on a carrier's page. On 20 December 2026 the
// operations centre of UA listed about 80 regulations on a recorded day,
// each at "0 of 0 an hour" and most with 1 flight. A regulation that was
// added to the day has a line of its own, and so has a recorded one with
// 3 of the carrier's flights or more. The others are 1 line, and the
// flights that the record holds in no regulation are another.
func TestTheRegulationsOnACarriersPage(t *testing.T) {
	regs := []dayplan.Regulation{
		{Name: "KORDA26A", Airport: "ORD", Start: 720, End: 1260, Recorded: true, CauseText: "CA 83"},
		{Name: "KATLA26A", Airport: "ATL", Start: 780, End: 840, Recorded: true, CauseText: "CA 83"},
		{Name: "KBNAA26N", Airport: "BNA", Start: 1320, End: 1380, Recorded: true, CauseText: "CA 83"},
		{Name: "KDENA26A", Airport: "DEN", Start: 900, End: 1080, Recorded: true, CauseText: "WA 84"},
		{Name: "KSFOA26A", Airport: "SFO", Start: 900, End: 1080, Recorded: true, CauseText: "CA 83"},
		{Name: "KORDGS26", Airport: "ORD", Start: 600, End: 720, Rate: 0, NormalRate: 6, CauseText: "WA 84"},
	}
	// The carrier's flights in each, and their minutes. It has none at SFO.
	mine := map[string][2]int{"KORDA26A": {66, 4258}, "KATLA26A": {1, 38}, "KBNAA26N": {2, 54}, "KDENA26A": {3, 116}, "KORDGS26": {1, 130}, "": {40, 900}}
	rows := regulationRows(regs, mine)
	want := []regSignal{
		{Name: "KORDA26A", Airport: "ORD", Window: "1200-2100", Rate: "from the record", Cause: "CA 83", Flights: 66, DelayMin: 4258},
		// Added to the day: a line of its own with 1 flight.
		{Name: "KORDGS26", Airport: "ORD", Window: "1000-1200", Rate: "none, then 6 an hour", Cause: "WA 84", Flights: 1, DelayMin: 130},
		{Name: "KDENA26A", Airport: "DEN", Window: "1500-1800", Rate: "from the record", Cause: "WA 84", Flights: 3, DelayMin: 116},
		// ATL and BNA, with 1 and 2 flights: 3 flights and 92 minutes.
		{Name: "2 more of the record's", Window: "the day", Rate: "from the record", Cause: "airspace or weather, with 1 or 2 of your flights in each", Flights: 3, DelayMin: 92},
		{Name: "held on their own", Window: "the day", Rate: "from the record", Cause: "airspace or weather, in no regulation", Flights: 40, DelayMin: 900},
	}
	if len(rows) != len(want) {
		t.Fatalf("%d lines, want %d: %+v", len(rows), len(want), rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("line %d is %+v, want %+v", i+1, rows[i], want[i])
		}
	}
}
