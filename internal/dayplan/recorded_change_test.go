package dayplan

import (
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// A recorded day flies the record until somebody changes it. Weather or a
// ground stop added while the day runs holds the recorded flights that
// are still on the ground, and the record is the floor: no flight leaves
// or lands earlier than the record has it. The figures in these tests are
// worked by hand from the slot lists.

var recordDay = time.Date(2025, 11, 26, 0, 0, 0, 0, time.UTC)

func find(t *testing.T, m *world.Manifest, carrier, number string) world.Flight {
	t.Helper()
	for _, f := range m.Flights {
		if f.Carrier == carrier && f.Number == number {
			return f
		}
	}
	t.Fatalf("no flight %s%s", carrier, number)
	return world.Flight{}
}

// recordedHub is a recorded day at one hub. 6 arrivals in the hour from
// 0800 set the hub's normal rate, 6 an hour, so a stop releases 1
// departure every 10 minutes.
func recordedHub() *world.Manifest {
	m := &world.Manifest{
		Replay: &world.Replay{Source: "a record"},
		Airports: []world.Airport{
			{IATA: "HUB", ICAO: "XHUB", Country: "United States", Lat: 40, Lon: -90},
			{IATA: "OUT", ICAO: "XOUT", Country: "United States", Lat: 42, Lon: -84},
			{IATA: "FAR", ICAO: "XFAR", Country: "United States", Lat: 33, Lon: -112},
		},
		Carriers: []world.Carrier{{Designator: "AA", Hub: "HUB"}, {Designator: "BB", Hub: "OUT"}},
	}
	for i := 0; i < 6; i++ {
		arr := 8*60 + i*10
		m.Flights = append(m.Flights, world.Flight{Carrier: "BB", Number: pad(100 + i), From: "OUT", To: "HUB", DepMin: arr - 90, ArrMin: arr, Actual: &world.Actual{}})
	}
	m.Flights = append(m.Flights,
		// Scheduled 10 minutes before the stop and recorded 15 late: it
		// would leave 5 minutes into the stop.
		world.Flight{Carrier: "BB", Number: "0010", From: "OUT", To: "HUB", DepMin: 590, ArrMin: 680, Actual: &world.Actual{DepDelay: 15, ArrDelay: 10}},
		// An aircraft's day of 3 legs, the first into the stop.
		world.Flight{Carrier: "AA", Number: "0001", From: "OUT", To: "HUB", DepMin: 600, ArrMin: 690, Tail: "N1", Actual: &world.Actual{DepDelay: 10, ArrDelay: 0}},
		world.Flight{Carrier: "AA", Number: "0002", From: "HUB", To: "OUT", DepMin: 750, ArrMin: 840, Tail: "N1", Actual: &world.Actual{DepDelay: 5, ArrDelay: -5}},
		world.Flight{Carrier: "AA", Number: "0003", From: "OUT", To: "HUB", DepMin: 900, ArrMin: 990, Tail: "N1", Actual: &world.Actual{DepDelay: 20, ArrDelay: 15}},
		// Scheduled inside the stop and recorded 150 late: it leaves an
		// hour after the stop lifts, and the stop is nothing to it.
		world.Flight{Carrier: "BB", Number: "0011", From: "OUT", To: "HUB", DepMin: 630, ArrMin: 720, Actual: &world.Actual{DepDelay: 150, ArrDelay: 140}},
		// An aircraft that the record turned in 10 minutes, where the
		// schedule gave 20 and the plan's least turn is 30.
		world.Flight{Carrier: "BB", Number: "0020", From: "FAR", To: "OUT", DepMin: 600, ArrMin: 700, Tail: "N9", Actual: &world.Actual{DepDelay: 40, ArrDelay: 45}},
		world.Flight{Carrier: "BB", Number: "0021", From: "OUT", To: "FAR", DepMin: 720, ArrMin: 820, Tail: "N9", Actual: &world.Actual{DepDelay: 35, ArrDelay: 30}},
	)
	return m
}

func TestAGroundStopAddedToARecordedDayHoldsTheFlightsOnTheGround(t *testing.T) {
	m := recordedHub()
	p := Build(m, recordDay, nil)
	// At 0930 a stop is called at the hub from 1000 to 1200.
	changed := p.Inject(m, nil, []GroundStop{{Airport: "HUB", Start: 600, End: 720}}, 570)

	// The stop lifts at 1200 and releases 1 departure every 10 minutes, in
	// the order of the schedule: BB10 at 1200, AA1 at 1210.
	// BB10 was to leave at 0950+15. It leaves at 1200, 130 late, which is
	// 115 later than the record, and lands 115 later than the record's 10.
	if a := p.Of(find(t, m, "BB", "0010")); a.DepDelay != 130 || a.ArrDelay != 125 || a.ATFM != 130 || a.Regulation != "XHUBGS26" || a.CTOT != 590+130+smallTaxi {
		t.Errorf("BB10, recorded to leave inside the stop: %+v", a)
	}
	// AA1 was to leave at 1000+10. It leaves at 1210, 130 late, 120 later
	// than the record, and lands 120 later than the record's 0: at 1330.
	if a := p.Of(find(t, m, "AA", "0001")); a.DepDelay != 130 || a.ArrDelay != 120 || a.ATFM != 130 {
		t.Errorf("AA1, the first leg of the aircraft: %+v", a)
	}
	// BB11 leaves at 1030+150, an hour after the stop lifts.
	if a := p.Of(find(t, m, "BB", "0011")); a.DepDelay != 150 || a.ArrDelay != 140 || a.ATFM != 0 || a.Regulation != "" {
		t.Errorf("BB11, recorded to leave after the stop: %+v", a)
	}
	// The aircraft lands at 1330. Its next leg was recorded off at 1235,
	// and the least turn is 30 minutes: it leaves at 1400, 85 later than
	// the record's 5, and lands 85 later than the record's 5 early.
	if a := p.Of(find(t, m, "AA", "0002")); a.DepDelay != 90 || a.ArrDelay != 80 || a.LateAircraft != 85 {
		t.Errorf("AA2, the second leg: %+v", a)
	}
	// It lands at 1400+80 = 1520. The third leg was recorded off at 1520,
	// so it waits the 30 minutes of the turn: 50 late, and 45 on arrival.
	if a := p.Of(find(t, m, "AA", "0003")); a.DepDelay != 50 || a.ArrDelay != 45 || a.LateAircraft != 30 {
		t.Errorf("AA3, the third leg: %+v", a)
	}
	got := map[string]bool{}
	for _, f := range changed {
		got[f.Carrier+f.Number] = true
	}
	for _, want := range []string{"BB0010", "AA0001", "AA0002", "AA0003"} {
		if !got[want] {
			t.Errorf("%s is later and was not reported as changed: %v", want, got)
		}
	}
	if len(changed) != 4 {
		t.Errorf("%d flights reported as changed, want 4: %v", len(changed), got)
	}
	_, regs, _ := p.Picture()
	var stop *Regulation
	for i := range regs {
		if regs[i].Name == "XHUBGS26" {
			stop = &regs[i]
		}
	}
	if stop == nil || stop.Flights != 2 || stop.DelayMin != 260 {
		t.Errorf("the stop holds 2 flights for 130 minutes each: %+v", stop)
	}
}

// A tail that is worked again with nothing changed keeps the record: the
// record's own turn is the turn, where it is shorter than the plan's.
func TestARecordedTailWorkedAgainKeepsTheRecord(t *testing.T) {
	m := recordedHub()
	p := Build(m, recordDay, nil)
	if changed := p.Replan(m, "BB", "N9", -1); len(changed) != 0 {
		t.Errorf("nothing changed on the tail, and %d legs were reported as changed", len(changed))
	}
	if a := p.Of(find(t, m, "BB", "0020")); a.DepDelay != 40 || a.ArrDelay != 45 {
		t.Errorf("BB20 as recorded is +40 and +45: %+v", a)
	}
	if a := p.Of(find(t, m, "BB", "0021")); a.DepDelay != 35 || a.ArrDelay != 30 || a.LateAircraft != 0 {
		t.Errorf("BB21 as recorded is +35 and +30, with a turn of 10 minutes: %+v", a)
	}
}

// recordedQueue is queueManifest as a record: an arrival at the hub every
// 10 minutes, each leg 75 minutes long, and each on time but for the 2
// that the test names. The hub is in Canada: its regulation has the slots
// of the Network Manager's way, and a slot that is given back stays with
// its carrier. An airport of the United States has a program of the
// command centre, with tests of its own in flow_test.go.
func recordedQueue() *world.Manifest {
	m := queueManifest("Canada", "AA")
	m.Replay = &world.Replay{Source: "a record"}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
	}
	held := inWindow(m)
	for i := range m.Flights {
		switch Key(m.Flights[i]) {
		case Key(held[5]):
			// Recorded 10 minutes early into the hub.
			m.Flights[i].Actual = &world.Actual{DepDelay: 0, ArrDelay: -10}
		case Key(held[6]):
			// Recorded 85 late into the hub, 60 of it the airspace's.
			m.Flights[i].Actual = &world.Actual{DepDelay: 90, ArrDelay: 85, NAS: 60, Carrier: 25}
		}
	}
	return m
}

func TestWeatherAddedToARecordedDaySlotsTheFlightsOnTheGround(t *testing.T) {
	m := recordedQueue()
	p := Build(m, recordDay, nil)
	held := inWindow(m)
	recorded := p.Of(held[6])
	if recorded.ATFM != 60 || recorded.DepDelay != 90 {
		t.Fatalf("the record of the late flight: %+v", recorded)
	}
	// At 1330 weather halves the hub's rate from 1400 to 1600: 3 an hour,
	// a slot every 20 minutes from 1400. The first 5 of the window have
	// left (off the blocks at 1245 to 1325) and land when they land, in
	// the slots at 1400 to 1520. The 7 on the ground take the slots from
	// 1540, every 20 minutes.
	p.Inject(m, hubWeather(), nil, 13*60+30)
	for i := 0; i < 5; i++ {
		if a := p.Of(held[i]); a.DepDelay != 0 || a.ArrDelay != 0 || a.ATFM != 0 {
			t.Errorf("arrival %d had left and was held: %+v", i, a)
		}
	}
	// Scheduled at 1450 and recorded 10 early. Its slot is 1540: it lands
	// 50 late, 60 later than the record, and leaves 60 later.
	if a := p.Of(held[5]); a.ArrDelay != 50 || a.DepDelay != 60 || a.ATFM != 50 || a.Regulation != "XHUBA26A" || a.CTOT != held[5].DepMin+60+smallTaxi {
		t.Errorf("the arrival that the record has early: %+v", a)
	}
	// Scheduled at 1500 and recorded 85 late. Its slot is 1600, 60 late:
	// the record is later, and the record's story stands.
	if a := p.Of(held[6]); a.ArrDelay != 85 || a.DepDelay != 90 || a.ATFM != 60 || a.Regulation != recorded.Regulation || a.Cause != recorded.Cause {
		t.Errorf("the arrival that the record has later than its slot: %+v, and the record was %+v", a, recorded)
	}
	// The 5 behind, each on time in the record: slots at 1620 to 1740
	// against 1510 to 1550.
	for i, want := range []int{70, 80, 90, 100, 110} {
		if a := p.Of(held[7+i]); a.ArrDelay != want || a.DepDelay != want || a.ATFM != want {
			t.Errorf("arrival %d waits %d for its slot: %+v", 7+i, want, a)
		}
	}
	_, regs, _ := p.Picture()
	var w *Regulation
	for i := range regs {
		if regs[i].Name == "XHUBA26A" {
			w = &regs[i]
		}
	}
	// 50+60+70+80+90+100+110: the regulation counts each wait against the
	// schedule, the late flight's too.
	if w == nil || w.Flights != 7 || w.DelayMin != 560 {
		t.Errorf("the regulation holds 7 flights for 560 minutes: %+v", w)
	}
}

// A recorded flight that is cancelled on the day gives its slot back, and
// the flights behind it move up, as on a day that is not a record.
func TestASlotGivenBackOnARecordedDayMovesTheQueueUp(t *testing.T) {
	m := recordedQueue()
	p := Build(m, recordDay, nil)
	held := inWindow(m)
	p.Inject(m, hubWeather(), nil, 13*60+30)
	// At 1335 the flight in the slot at 1620 is cancelled. The 4 behind it
	// each move up 1 slot: 20 minutes.
	p.Update(held[7], func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	changes := p.Release(m, held[7], 13*60+35)
	if len(changes) != 4 {
		t.Errorf("%d flights took an earlier slot, want 4", len(changes))
	}
	for i, want := range []int{60, 70, 80, 90} {
		if a := p.Of(held[8+i]); a.ArrDelay != want || a.DepDelay != want || a.ATFM != want {
			t.Errorf("arrival %d waits %d after the move: %+v", 8+i, want, a)
		}
	}
}

// longDay is one aircraft's day of 5 legs from 0700 to 0100, on time in
// the record: the day of TestReplanChainsASeatsRetimeDownTheTail.
func longDay(fourth, fifth *world.Actual) *world.Manifest {
	return &world.Manifest{
		Replay:   &world.Replay{Source: "a record"},
		Airports: []world.Airport{{IATA: "ORD", ICAO: "KORD", Country: "United States"}, {IATA: "BOS", ICAO: "KBOS", Country: "United States"}, {IATA: "LAX", ICAO: "KLAX", Country: "United States"}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "LAX"}},
		Flights: []world.Flight{
			{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 7 * 60, ArrMin: 9 * 60, Tail: "N1", Actual: &world.Actual{}},
			{Carrier: "UA", Number: "0002", From: "BOS", To: "ORD", DepMin: 9*60 + 50, ArrMin: 12 * 60, Tail: "N1", Actual: &world.Actual{}},
			{Carrier: "UA", Number: "0003", From: "ORD", To: "LAX", DepMin: 13 * 60, ArrMin: 17 * 60, Tail: "N1", Actual: &world.Actual{}},
			{Carrier: "UA", Number: "0004", From: "LAX", To: "ORD", DepMin: 18 * 60, ArrMin: 22 * 60, Tail: "N1", Actual: fourth},
			{Carrier: "UA", Number: "0005", From: "ORD", To: "BOS", DepMin: 23 * 60, ArrMin: 25 * 60, Tail: "N1", Actual: fifth},
		}}
}

// The crews of a recorded day are held to the limits where a change
// breaks a duty that the record kept. A stop that holds the fourth leg
// for 7 hours times its crew out, as the same delay does on a day that is
// not a record: the fifth leg leaves a station with no reserve, and is
// cancelled for crew.
func TestAChangeToARecordedDayCanTimeACrewOut(t *testing.T) {
	m := longDay(&world.Actual{}, &world.Actual{})
	p := Build(m, recordDay, nil)
	if five := p.Of(m.Flights[4]); five.Cancelled {
		t.Fatalf("the record flew the fifth leg: %+v", five)
	}
	// A stop at ORD from 1800 to 0100 the next day holds the fourth leg,
	// off LAX at 1800, for 420 minutes.
	changed := p.Inject(m, nil, []GroundStop{{Airport: "ORD", Start: 18 * 60, End: 25 * 60}}, 17*60)
	if four := p.Of(m.Flights[3]); four.Cancelled || four.DepDelay < 420 {
		t.Errorf("the fourth leg is held 420 minutes: %+v", four)
	}
	five := p.Of(m.Flights[4])
	if !five.Cancelled || !strings.HasPrefix(five.Reason, "crew") {
		t.Errorf("the fifth leg after the stop: %+v", five)
	}
	found := false
	for _, f := range changed {
		found = found || f.Number == "0005"
	}
	if !found {
		t.Errorf("the cancelled fifth leg was not reported: %v", changed)
	}
}

// A duty that is over the limits in the record itself was flown: the
// plan's crews are not the airline's. A change to the day does not cancel
// it, and the legs that the change makes later are still later.
func TestADutyThatTheRecordFlewOverTheLimitsIsNotCancelled(t *testing.T) {
	// The record has the fourth leg 420 late and the fifth 390 late: the
	// fifth lands at 0730, 14 hours 45 minutes after the crew of the
	// fourth reported at 1700. The limit is 12 hours, 14 with the
	// extension.
	late := &world.Actual{DepDelay: 420, ArrDelay: 420, Carrier: 420}
	m := longDay(late, &world.Actual{DepDelay: 390, ArrDelay: 390, LateAircraft: 390})
	p := Build(m, recordDay, nil)
	// The fourth leg is retimed to 430 late, 10 more than the record, and
	// the tail is worked again.
	p.Update(m.Flights[3], func(pf *Flight) { pf.Own, pf.DepDelay, pf.ArrDelay = 430, 430, 430 })
	p.Replan(m, "UA", "N1", -1)
	if four := p.Of(m.Flights[3]); four.Cancelled || four.DepDelay != 430 || four.ArrDelay != 430 {
		t.Errorf("the fourth leg after its retime: %+v", four)
	}
	// The record turned the aircraft in 30 minutes, 0500 to 0530. It now
	// lands at 0510 and leaves at 0540: 10 later than the record.
	if five := p.Of(m.Flights[4]); five.Cancelled || five.DepDelay != 400 || five.ArrDelay != 400 || five.LateAircraft != 10 {
		t.Errorf("the fifth leg flew in the record, and is now 10 later: %+v", five)
	}
}
