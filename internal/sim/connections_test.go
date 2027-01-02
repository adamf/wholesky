package sim

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// waitWorld is a United of the tests below. UA20 leaves Chicago for
// Boston at 1000 and lands at 1200, and its aircraft N1 goes back as UA21
// at the minute given. UA30 is the next flight to Boston, at the minute
// given, and there is none when that is 0. 3 flights land at Chicago
// before UA20. Every airport is in the United States, where a passenger
// who misses a connection is owed a meal of $15 after 3 hours and a hotel
// of $150 for a night, when the carrier caused the delay.
func waitWorld(back, next int) (*Sim, world.Flight, []host.LateConnection) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "738", Seats: 150, KM: 1400}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}}, Flights: []world.Flight{
		leg("0020", "ORD", "BOS", 10*60, 12*60, "N1"),
		leg("0021", "BOS", "ORD", back, back+120, "N1"),
		leg("0010", "DEN", "ORD", 7*60, 9*60+20, "N3"),
		leg("0012", "MSP", "ORD", 7*60+50, 9*60+15, "N4"),
		leg("0014", "STL", "ORD", 8*60, 9*60+10, "N5"),
		// A flight that the schedule gives no aircraft by name.
		leg("0040", "DEN", "MSP", 10*60, 12*60, ""),
	}}
	if next > 0 {
		m.Flights = append(m.Flights, leg("0030", "ORD", "BOS", next, next+120, "N2"))
	}
	airports := map[string]world.Airport{}
	for _, iata := range []string{"ORD", "BOS", "DEN", "MSP", "STL"} {
		airports[iata] = world.Airport{IATA: iata, Country: "United States"}
	}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, airports: airports,
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true}), Flights: map[string][]world.Flight{"UA": m.Flights}}
	s.clock.Sync(time.Now(), 10*60-waitBefore, 0)
	// 6 passengers off UA10 need 7 minutes, 2 off UA12 need 19, and 1 off
	// UA14 is too late for any wait.
	late := []host.LateConnection{
		{Inbound: m.Flights[2], Pax: 6, Late: 12, Wait: 7},
		{Inbound: m.Flights[3], Pax: 2, Late: 24, Wait: 19},
		{Inbound: m.Flights[4], Pax: 1, Late: 50, Wait: 0},
	}
	return s, m.Flights[0], late
}

// The desk makes a departure wait where the wait costs less than the
// missed connections, by what the scorecard charges: $50 for each minute
// of a departure's delay past 15, and what the law owes each passenger who
// misses the flight. 9 passengers miss UA20: 6 need 7 minutes, 2 need 19,
// and no wait brings the last.
//
// The next flight to Boston is 4 hours later, so each passenger left is
// owed a meal, $15. No wait: 9 meals, $135. 7 minutes: the flight is
// within 15 minutes and UA21 has 40 minutes on the ground where it needs
// 30, so the delay costs nothing, and 3 meals are $45. 19 minutes: 4
// minutes past 15 are $200, UA21 leaves 9 minutes late for nothing, and 1
// meal makes $215. The desk waits 7 minutes.
//
// When UA20 is the last flight to Boston, each passenger left waits the
// night and is owed a meal and a hotel, $165. No wait: $1,485. 7 minutes: 3
// passengers, $495. 19 minutes: $200 and 1 passenger, $365. The desk waits
// 19 minutes. It waits 7 when UA21 has no more than its 30 minutes on the
// ground: 19 minutes then make UA21 19 minutes late too, $200 more, and
// $565 is more than $495.
//
// When the next flight is 2 hours later, nothing is owed, and no wait and
// 7 minutes both cost nothing. The desk waits the 7 minutes for the 6
// passengers. It does not wait 19 for $200.
//
// UA20 is 10 minutes late already, and the next flight is 4 hours later.
// 7 minutes more are 2 minutes past 15, $100, and 3 meals, $145. That is
// more than the 9 meals, $135, and the flight does not wait.
func TestTheDeskWaitsWhereAWaitCostsLess(t *testing.T) {
	type want struct {
		minutes, saved, left int
		delay, missed        int64
	}
	for _, c := range []struct {
		name       string
		back, next int
		already    int
		choices    []want
		pick       int
	}{
		{"the next flight is 4 hours later", 12*60 + 40, 14 * 60, 0,
			[]want{{0, 0, 9, 0, 13500}, {7, 6, 3, 0, 4500}, {19, 8, 1, 20000, 1500}}, 7},
		{"the last flight of the day", 12*60 + 40, 0, 0,
			[]want{{0, 0, 9, 0, 148500}, {7, 6, 3, 0, 49500}, {19, 8, 1, 20000, 16500}}, 19},
		{"the last flight, and the aircraft has no room in its turn", 12*60 + 30, 0, 0,
			[]want{{0, 0, 9, 0, 148500}, {7, 6, 3, 0, 49500}, {19, 8, 1, 40000, 16500}}, 7},
		{"the next flight is 2 hours later", 12*60 + 40, 12 * 60, 0,
			[]want{{0, 0, 9, 0, 0}, {7, 6, 3, 0, 0}, {19, 8, 1, 20000, 0}}, 7},
		{"10 minutes late already", 12*60 + 40, 14 * 60, 10,
			[]want{{0, 0, 9, 0, 13500}, {7, 6, 3, 10000, 4500}, {19, 8, 1, 90000, 1500}}, 0},
	} {
		s, f, late := waitWorld(c.back, c.next)
		if c.already > 0 {
			s.fate.Update(f, func(pf *dayplan.Flight) { pf.Own, pf.DepDelay, pf.ArrDelay = c.already, c.already, c.already })
		}
		choices := s.waitChoices(f, late)
		if len(choices) != len(c.choices) {
			t.Fatalf("%s: %d choices, want %d: %+v", c.name, len(choices), len(c.choices), choices)
		}
		for i, w := range c.choices {
			if got := choices[i]; got != (waitChoice{Minutes: w.minutes, Saved: w.saved, Left: w.left, Delay: w.delay, Missed: w.missed}) {
				t.Errorf("%s: a wait of %d minutes is %+v, want %+v", c.name, w.minutes, got, w)
			}
		}
		if got := bestWait(choices); got.Minutes != c.pick {
			t.Errorf("%s: the desk waits %d minutes, want %d", c.name, got.Minutes, c.pick)
		}
	}
}

// A seat that runs operations control is asked whether a departure waits.
// The size of the question is the delay of the flight with the longest
// wait on offer, 19 minutes. A seat that asks from 90 minutes, which is
// where operations control starts, is not asked, and the autopilot's 7
// minutes stand. So does a seat that asks from 20. A seat that asks from
// 19 gets the question with 3 choices and their costs, $135, $45 and $215,
// and the autopilot's choice as the default. It answers 19 minutes.
//
// The question closes 2 minutes before the counter's last wave, at 0912
// for the flight at 1000, and the default then stands.
func TestTheSeatIsAskedWhetherADepartureWaits(t *testing.T) {
	s, f, late := waitWorld(12*60+40, 14*60)
	s.Airline = airline.New(20 * time.Second)
	_, token, err := s.Airline.Take("UA", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	fate, choices := s.fate.Of(f), s.waitChoices(f, late)
	for _, from := range []int{90, 20} {
		if err := s.Airline.SetAskFrom("UA", token, "ops", from); err != nil {
			t.Fatal(err)
		}
		if got := s.askWait(context.Background(), f, fate, late, choices); got.Minutes != 7 || len(s.Airline.Inbox("UA")) != 0 {
			t.Fatalf("a seat that asks from %d minutes: the flight waits %d, with %d questions open; want the autopilot's 7 and none", from, got.Minutes, len(s.Airline.Inbox("UA")))
		}
	}
	if seat, _ := s.Airline.Seat("UA"); seat.Passed != 2 {
		t.Errorf("%d events went to the autopilot, want 2", seat.Passed)
	}
	if err := s.Airline.SetAskFrom("UA", token, "ops", 19); err != nil {
		t.Fatal(err)
	}
	took := make(chan waitChoice, 1)
	go func() { took <- s.askWait(context.Background(), f, fate, late, choices) }()
	d := answer(t, s, "UA", token, "wait 19")
	if d.Department != "ops" || d.Title != "UA20 ORD-BOS: 9 connecting passengers miss it" || d.Default != "wait 7" || d.Size != 19 {
		t.Errorf("the question: %+v", d)
	}
	if got := optionKeys(d); got != "go, wait 7, wait 19" {
		t.Fatalf("the choices are %q, want go, wait 7, wait 19", got)
	}
	for i, want := range []airline.Option{
		{Key: "go", Label: "leave at 1000: 9 passengers miss the flight", Cost: 13500},
		{Key: "wait 7", Label: "wait 7 minutes, until 1007: 6 of the 9 make the flight", Cost: 4500},
		{Key: "wait 19", Label: "wait 19 minutes, until 1019: 8 of the 9 make the flight", Cost: 21500},
	} {
		if d.Options[i] != want {
			t.Errorf("choice %d is %+v, want %+v", i, d.Options[i], want)
		}
	}
	for _, words := range []string{"6 off UA10 from DEN, which lands at 0932, 12 minutes late", "2 off UA12 from MSP, which lands at 0939, 24 minutes late", "The next UA flight to BOS leaves at 1400."} {
		if !strings.Contains(d.Detail, words) {
			t.Errorf("the question does not say %q: %s", words, d.Detail)
		}
	}
	select {
	case got := <-took:
		if got.Minutes != 19 || got.Saved != 8 {
			t.Errorf("the seat answered 19 minutes and the flight waits %+v", got)
		}
	case <-time.After(worldWait):
		t.Fatal("the answer never came back")
	}

	// Nobody answers. At 0912 the question closes with the default.
	go func() { took <- s.askWait(context.Background(), f, fate, late, choices) }()
	for wait := time.Now().Add(worldWait); len(s.Airline.Inbox("UA")) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("the seat was not asked again")
		}
	}
	select {
	case got := <-took:
		t.Fatalf("at 0845 the question closed by itself with %+v", got)
	case <-time.After(300 * time.Millisecond):
	}
	s.clock.Sync(time.Now(), 9*60+12, 0)
	select {
	case got := <-took:
		if got.Minutes != 7 {
			t.Errorf("the question closed with a wait of %d minutes, want the default, 7", got.Minutes)
		}
	case <-time.After(worldWait):
		t.Fatal("at 0912 the question is still open: the default would come after the counter's last wave")
	}

	// The seat is shown when the question closes. At 0845 with the clock
	// at 600 times real time, 0912 is 27 minutes of the world and 2.7
	// seconds away. The seat's own window is 20 seconds, and the question
	// once said that.
	s.clock.Sync(time.Now(), 8*60+45, 600)
	asked := time.Now()
	go func() { took <- s.askWait(context.Background(), f, fate, late, choices) }()
	var shown time.Time
	for wait := time.Now().Add(worldWait); shown.IsZero(); time.Sleep(5 * time.Millisecond) {
		if in := s.Airline.Inbox("UA"); len(in) == 1 {
			shown = in[0].Deadline
		}
		if time.Now().After(wait) {
			t.Fatal("the seat was not asked a third time")
		}
	}
	if d := shown.Sub(asked); d < 2*time.Second || d > 3500*time.Millisecond {
		t.Errorf("the question says that it closes %s after it was asked, want about 2.7 s", d)
	}
	select {
	case got := <-took:
		if got.Minutes != 7 {
			t.Errorf("the question closed with a wait of %d minutes, want the default, 7", got.Minutes)
		}
	case <-time.After(worldWait):
		t.Fatal("the question did not close by the world's clock")
	}
}

// A wait is in the day's plan, and the ground events that are still to
// come follow it. UA20 is due out at 1000, and UA21 leaves Boston at 1230,
// 30 minutes after UA20 lands. At 0845 the desk makes UA20 wait 19
// minutes for 8 passengers. UA20 leaves at 1019 and lands 19 minutes late.
// The delay is the flight's own, so it stands when the plan works the
// line again, and UA21 leaves 19 minutes late because its aircraft does.
//
// The day's loop had flown up to 0845 when it first saw the wait. The
// event of 0845 has run and does not come again. The counter's wave of
// 0900 comes at 0919, and the door, which the timetable closes at 0950,
// closes at 1009: 10 minutes before the flight leaves. UA21 does not wait,
// and its own events keep their times.
//
// A wait is made before the counter's last wave, at 0914. At 0913 it is
// made. At 0914 it is refused, and the plan does not change.
func TestAWaitIsInThePlanAndTheGroundFollows(t *testing.T) {
	s, f, _ := waitWorld(12*60+30, 14*60)
	back := s.Manifest.Flights[1]
	if got := s.groundLater(f, 9*60+50, 9*60+40); got != 0 {
		t.Fatalf("before any wait the door is %d minutes later than the timetable", got)
	}
	minutes, err := s.planWait(f, 19, 8)
	if err != nil || minutes != 19 {
		t.Fatalf("the wait: %d minutes, %v", minutes, err)
	}
	if a := s.fate.Of(f); a.DepDelay != 19 || a.ArrDelay != 19 || a.Own != 19 {
		t.Errorf("UA20 after the wait: %+v, want 19 minutes late out and in, by its own delay", a)
	}
	if a := s.fate.Of(back); a.DepDelay != 19 || a.LateAircraft != 19 {
		t.Errorf("UA21 after the wait: %+v, want 19 minutes late for its aircraft", a)
	}
	if n, min, saved := s.waitsToday("UA"); n != 1 || min != 19 || saved != 8 {
		t.Errorf("the day's count: %d departures waited %d minutes for %d passengers, want 1, 19 and 8", n, min, saved)
	}
	for _, c := range []struct {
		what           string
		at, prev, want int
	}{
		{"the event of 0845", 8*60 + 45, 8*60 + 45, 0},
		{"the counter's wave of 0900", 9 * 60, 8*60 + 50, 19},
		{"the door", 9*60 + 50, 9*60 + 40, 19},
	} {
		if got := s.groundLater(f, c.at, c.prev); got != c.want {
			t.Errorf("%s comes %d minutes later than the timetable, want %d", c.what, got, c.want)
		}
	}
	if got := s.groundLater(back, 12*60+20, 12*60+10); got != 0 {
		t.Errorf("the door of UA21, which does not wait, is %d minutes later", got)
	}
	// A flight with no aircraft by name has no line for the plan to work
	// again. It leaves and lands 12 minutes later all the same.
	plain := s.Manifest.Flights[5]
	if _, err := s.planWait(plain, 12, 3); err != nil {
		t.Fatal(err)
	}
	if a := s.fate.Of(plain); a.DepDelay != 12 || a.ArrDelay != 12 {
		t.Errorf("UA40 after a wait of 12 minutes: %+v, want 12 minutes late out and in", a)
	}

	// The loop first sees a wait after the counter's last wave has run:
	// that wave and the counter's close do not come again, and boarding
	// follows the wait.
	s, f, _ = waitWorld(12*60+30, 14*60)
	s.clock.Sync(time.Now(), 9*60+13, 0)
	if _, err := s.planWait(f, 7, 6); err != nil {
		t.Fatalf("a wait at 0913: %v", err)
	}
	if last, boarding := s.groundLater(f, 9*60+14, 9*60+16), s.groundLater(f, 9*60+30, 9*60+16); last != 0 || boarding != 7 {
		t.Errorf("seen at 0916, the wave of 0914 is %d minutes later and boarding %d, want 0 and 7", last, boarding)
	}
	s, f, _ = waitWorld(12*60+30, 14*60)
	s.clock.Sync(time.Now(), 9*60+14, 0)
	if _, err := s.planWait(f, 7, 6); err == nil || !strings.Contains(err.Error(), "the counter has taken its last passengers") {
		t.Errorf("a wait at 0914: %v, want it refused", err)
	}
	if a, n := s.fate.Of(f), s.groundLater(f, 9*60+50, 9*60+40); a.DepDelay != 0 || n != 0 {
		t.Errorf("after the refused wait UA20 is %d minutes late and its door %d minutes later", a.DepDelay, n)
	}
	// A flight that the day already has later than the wait does not wait.
	s.clock.Sync(time.Now(), 8*60+45, 0)
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.Own, pf.DepDelay, pf.ArrDelay = 25, 25, 25 })
	if _, err := s.planWait(f, 19, 8); err == nil {
		t.Error("a flight that is 25 minutes late was made to wait until 19 minutes late")
	}
	if n, _, _ := s.waitsToday("UA"); n != 0 {
		t.Errorf("%d departures are counted as waiting, want none", n)
	}
	// The longest wait is 20 minutes. The door closes by midnight. A
	// flight due out at 2355 has its door at 2345 and may wait 15 minutes.
	// A flight due out at 0030 is decided on the evening before, and does
	// not wait. A flight that holds a slot or is cancelled does not wait.
	for _, c := range []struct{ dep, want int }{{10 * 60, 20}, {23*60 + 50, 20}, {23*60 + 55, 15}, {75, 20}, {30, 0}} {
		if got := waitLimit(world.Flight{DepMin: c.dep}, dayplan.Flight{}); got != c.want {
			t.Errorf("a flight at %s may wait %d minutes, want %d", hhmm(c.dep), got, c.want)
		}
	}
	if slot, cancelled := waitLimit(f, dayplan.Flight{CTOT: 10*60 + 30, ATFM: 15}), waitLimit(f, dayplan.Flight{Cancelled: true}); slot != 0 || cancelled != 0 {
		t.Errorf("a flight with a slot may wait %d minutes and a cancelled flight %d, want 0 for each", slot, cancelled)
	}
}

// A departure waits for its connecting passengers, from the desk's
// decision to the door, on a world of real sockets. The departure is a
// carrier's last flight of the day over its pair, with 90 passengers in
// the carrier's book and no delay of its own, and each earlier leg of its
// aircraft flies to its times: the test sets the plan of each of them, so
// the departure waits for no aircraft. Until 1 January 2027 the test set
// the plan of the legs that a passenger can connect off, and no other.
// On 8 June the leg before those has a slot of 32 minutes and flies 5
// minutes over its block: the aircraft was then at the gate 3 minutes
// after the departure's time. Each of the carrier's
// arrivals that a passenger can connect off, on another aircraft, is made
// 22 minutes later than the station's connecting time allows. On the
// curve of internal/airport 917 in 1,000 of the passengers off such a
// flight miss the departure, and 168 in 1,000 still miss it when it waits
// 20 minutes.
//
// Nobody runs the carrier. 75 minutes before the departure the desk takes
// the wait that costs least, which the test works out from the same list,
// and the day's plan has it. The counter's wave of 60 minutes then comes
// that much later, and the counter is still open at the minute the
// timetable closes it. The counter's last wave accepts the passengers
// that the flight waits for: the carrier's count of missed connections
// falls to the passengers that the desk left. The door closes 10 minutes
// before the new time and not at its time by the timetable, and the
// flight leaves at the new time. The operations centre counts 1 departure,
// its minutes and the passengers.
func TestADepartureWaitsForItsConnections(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{GDSCount: 1, Day: testDay(time.June, 8), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.DSP = nil
	// The departure, and the arrivals that its passengers connect off.
	var f world.Flight
	var others, own []world.Flight
	for _, c := range m.Carriers {
		for _, g := range s.Flights[c.Designator] {
			cabins := host.Cabins(g, s.capacity)
			if _, last := s.nextFlight(g); f.Number != "" || !last || len(cabins) != 1 || cabins["Y"] < 100 || g.Marketing != "" || g.Tail == "" || g.DepMin < 9*60 || g.DepMin > 21*60 {
				continue
			}
			var in, same []world.Flight
			for _, h := range s.Flights[g.Carrier] {
				if gap := g.DepMin - h.ArrMin%1440; h.To != g.From || gap < s.connectTime(h, g) || gap > 300 {
					continue
				}
				if h.Tail == g.Tail {
					same = append(same, h)
				} else {
					in = append(in, h)
				}
			}
			if len(in) >= 2 {
				f, others, own = g, in, same
			}
		}
	}
	if f.Number == "" {
		t.Fatal("the world has no last flight of the day with 2 arrivals to connect off")
	}
	tn, day, T := s.Tenants[f.Carrier], s.BookingDate, f.DepMin
	wire := strings.ToUpper(day.Format("02Jan"))
	key := dcs.Key{Flight: f.Carrier + f.Number, Date: wire, Board: f.From}
	s.clock.Sync(time.Now(), float64(T-200), 0)
	s.fate.Update(f, func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty} })
	for _, h := range own {
		s.fate.Update(h, func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty} })
	}
	// Each earlier leg of the departure's aircraft, and not only those
	// that a passenger can connect off: a leg before them that is late, or
	// that flies over its block, makes the departure wait for its aircraft.
	for _, h := range s.Flights[f.Carrier] {
		if h.Tail == f.Tail && h.DepMin < f.DepMin {
			s.fate.Update(h, func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty} })
		}
	}
	for _, h := range others {
		late := T - h.ArrMin%1440 - s.connectTime(h, f) + 22
		s.fate.Update(h, func(pf *dayplan.Flight) {
			*pf = dayplan.Flight{Duty: pf.Duty, Own: late, DepDelay: late, ArrDelay: late}
		})
	}
	// The airports are worked with these delays before the counter and the
	// desk read them, as the day's loop works them. The arrivals come in
	// within minutes of each other, and one that finds no gate waits for
	// it: its passengers are that much later.
	s.fate.Surface(s.Manifest, T-200)
	const booked = 90
	for i := 0; i < booked; i++ {
		rec := &pnr.PNR{RecordLocator: fmt.Sprintf("CX%04d", i), Status: pnr.StatusTicketed,
			Passengers: []pnr.Passenger{{Ref: 1, Surname: fmt.Sprintf("WAIT%c%c", 'A'+i/26, 'A'+i%26), Given: "PAX", Title: "MR", Type: pnr.PaxAdult}},
			Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Depart: day, WireDate: wire,
				DepartTime: hhmmDigits(T), Board: f.From, Off: f.To, Status: "HK", Seats: 1}},
		}
		if err := tn.Store.CreatePNR(ctx, rec, nil); err != nil {
			t.Fatal(err)
		}
		tn.Inventory.Seed(rec.Segments[0])
	}
	if err := tn.SendPNL(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	at := func() *dcs.Flight {
		fl, err := tn.DCS.Flight(key)
		if err != nil {
			return &dcs.Flight{}
		}
		return fl
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for wait := time.Now().Add(worldWait); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(wait) {
				t.Fatalf("%s: never. The airport has %+v, state %q", what, at().Counts(), at().State)
			}
		}
	}
	// steady waits until a count has not changed for half a second.
	steady := func(count func() int) int {
		last, since := count(), time.Now()
		for wait := time.Now().Add(worldWait); time.Since(since) < 500*time.Millisecond && time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
			if n := count(); n != last {
				last, since = n, time.Now()
			}
		}
		return last
	}
	until("the name list", func() bool { return at().Counts().Listed == booked })
	for _, out := range []int{150, 120, 90} {
		if err := tn.CheckIn(ctx, f, day, out); err != nil {
			t.Fatalf("the counter's wave of %d: %v", out, err)
		}
	}
	missedOn := func() int {
		n := 0
		for _, x := range tn.Missed() {
			if x.Flight.Number == f.Number && x.Flight.From == f.From {
				n += x.Pax
			}
		}
		return n
	}

	// 75 minutes before the departure: what the desk reads, and what it
	// then takes.
	s.clock.Sync(time.Now(), float64(T-waitBefore), 0)
	late, err := tn.LateConnections(f, day, waitBound)
	if err != nil {
		t.Fatal(err)
	}
	choices := s.waitChoices(f, late)
	pick := bestWait(choices)
	h := pick.Minutes
	t.Logf("%s at %s, %d arrivals made late: %d passengers miss it; the choices are %+v; the desk waits %d minutes for %d and leaves %d", flightName(f), hhmm(T), len(others), choices[0].Left, choices, h, pick.Saved, pick.Left)
	if missed := missedOn(); missed != choices[0].Left || missed == 0 {
		t.Fatalf("the desk reads %d passengers in late connections; the counter counts %d missed", choices[0].Left, missed)
	}
	if h < 2 || pick.Saved == 0 {
		t.Fatalf("the desk takes a wait of %d minutes for %d passengers: the test needs a wait of 2 minutes or more", h, pick.Saved)
	}
	// The desk decides once for a departure. With a wait on record for the
	// flight, it makes no other.
	on := &flightWait{carrier: f.Carrier}
	on.from.Store(unseen)
	s.waits.Store(dayplan.Key(f), on)
	if err := s.waitForConnections(ctx, tn, f, day); err != nil || s.fate.Of(f).DepDelay != 0 {
		t.Fatalf("the desk decided again for a flight that waits: %v, and the plan has it %d minutes late", err, s.fate.Of(f).DepDelay)
	}
	s.waits.Delete(dayplan.Key(f))
	sky := s.aloftAt(day, T-waitBefore-1)
	s.flyFlights(ctx, day, T-waitBefore-1, T-waitBefore, sky)
	said := fmt.Sprintf("%s waits %d minutes for %d connecting passengers and leaves at %s", flightName(f), h, pick.Saved, hhmm(T+h))
	until("the tape says "+said, func() bool {
		for _, e := range s.Airline.Tape(f.Carrier) {
			if e.Kind == "action" && strings.Contains(e.Text, said) {
				return true
			}
		}
		return false
	})
	// The flight lands that much late, and later by its wait for the
	// runway: the aircraft of the late arrivals leave near its new time.
	if a := s.fate.Of(f); a.DepDelay != h || a.Own != h || a.ArrDelay != max(h+a.Queue, 0) || a.Hold != 0 {
		t.Errorf("the plan after the wait: %+v, want %d minutes late by the flight's own delay", a, h)
	}
	// A wait of 19 minutes is learned at the gate.
	if _, retimed, _, _ := tn.DayNotes(f, day); retimed != "" {
		t.Errorf("distribution was told %q of a wait of %d minutes, want nothing", retimed, h)
	}

	// Up to the minute at which the timetable has the counter closed. The
	// wave of 60 minutes comes, and the last wave and the close do not.
	accepted := func() int { c := at().Counts(); return c.Accepted + c.Boarded }
	before := accepted()
	s.clock.Sync(time.Now(), float64(T-47+h), 0)
	s.flyFlights(ctx, day, T-waitBefore, T-47+h, sky)
	if now := steady(accepted); now <= before {
		t.Fatalf("the wave of 60 minutes accepted nobody: %d before it and %d after", before, now)
	}
	if st, missed := at().State, missedOn(); st != dcs.StateOpen || missed != choices[0].Left {
		t.Fatalf("at %s, when the timetable has the counter closed, the counter is %q and %d are counted missed; want it open and the %d not yet accepted", hhmm(T-47+h), st, missed, choices[0].Left)
	}
	// The last wave and the close, 46 and 45 minutes before the new time.
	s.clock.Sync(time.Now(), float64(T-45+h), 0)
	s.flyFlights(ctx, day, T-47+h, T-45+h, sky)
	until("the counter closes", func() bool { return at().State == dcs.StateCheckInClosed })
	if missed := missedOn(); missed != pick.Left {
		t.Errorf("after the counter's last wave %d passengers are counted missed, want the %d that the desk left: the flight waited for %d", missed, pick.Left, pick.Saved)
	}
	if sc := (seatWorld{s}).scoreAt(f.Carrier, float64(T)); sc.Misconnected != pick.Left {
		t.Errorf("the scorecard has %d missed connections, want %d", sc.Misconnected, pick.Left)
	}
	// Boarding and the bag report. The door stays open at the minute the
	// timetable closes it.
	boarded := func() int { return at().Counts().Boarded }
	s.clock.Sync(time.Now(), float64(T-doorCloses-1+h), 0)
	s.flyFlights(ctx, day, T-45+h, T-doorCloses-1+h, sky)
	if n := steady(boarded); n == 0 {
		t.Fatal("nobody boarded")
	}
	if st := at().State; st == dcs.StateClosed {
		t.Fatalf("the door closed by %s: it follows the timetable and not the wait", hhmm(T-doorCloses-1+h))
	}
	s.clock.Sync(time.Now(), float64(T-doorCloses+h), 0)
	s.flyFlights(ctx, day, T-doorCloses-1+h, T-doorCloses+h, sky)
	until("the door closes", func() bool { return at().State == dcs.StateClosed })
	// The carrier has its count when the closure's messages are sent, and
	// that is after the door has the state closed. On a machine under
	// load the count was read between the 2, and the test failed.
	until("the carrier has the door's count", func() bool { _, ok := tn.Carried(f, day); return ok })
	if n, ok := tn.Carried(f, day); !ok || n != boarded() || n == 0 {
		t.Errorf("the carrier counts %d carried (%v); the door counted %d", n, ok, boarded())
	}
	// It leaves at the new time.
	s.flyFlights(ctx, day, T-doorCloses+h, T+h-1, sky)
	if sky.air[dayplan.Key(f)] != nil {
		t.Errorf("the flight left before %s", hhmm(T+h))
	}
	s.flyFlights(ctx, day, T+h-1, T+h, sky)
	if sky.air[dayplan.Key(f)] == nil {
		t.Errorf("the flight did not leave at %s", hhmm(T+h))
	}
	v, ok := (seatWorld{s}).NOC(f.Carrier)
	if !ok {
		t.Fatal("no operations centre")
	}
	if d := v.(nocView).Day; d.Waited != 1 || d.WaitMin != h || d.Connected != pick.Saved {
		t.Errorf("the operations centre counts %d departures that waited %d minutes for %d passengers; want 1, %d and %d", d.Waited, d.WaitMin, d.Connected, h, pick.Saved)
	}
	// Distribution is told of a flight that is 46 minutes late or more
	// with its wait: one that was 40 minutes late and waits 10 more.
	var slow world.Flight
	for _, g := range s.Flights[f.Carrier] {
		if g.DepMin > T+180 && g.Marketing == "" && !s.fate.Of(g).Cancelled && s.fate.Of(g).DepDelay == 0 {
			slow = g
			break
		}
	}
	if slow.Number == "" {
		t.Fatal("the carrier has no later flight on time")
	}
	s.fate.Update(slow, func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.Own = 40, 40, 40 })
	if _, err := s.applyWait(ctx, tn, slow, day, 50, 1); err != nil {
		t.Fatal(err)
	}
	if _, retimed, _, _ := tn.DayNotes(slow, day); !strings.Contains(retimed, "ASM TIM") || !strings.Contains(retimed, "(+50)") {
		t.Errorf("distribution was told %q of a flight that is 50 minutes late with its wait, want an ASM TIM", retimed)
	}
	// The count is a day's, and so is the wait. The next day's flight
	// follows the timetable.
	s.newDay()
	if n, _, _ := s.waitsToday(f.Carrier); n != 0 || s.groundLater(f, T-doorCloses, T-doorCloses-1) != 0 {
		t.Errorf("the new day begins with %d departures that wait, and the door of %s %d minutes later", n, flightName(f), s.groundLater(f, T-doorCloses, T-doorCloses-1))
	}
}
