package sim

import (
	"context"
	"strings"
	"testing"
	"time"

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
// UA20 is the last flight to Boston: each passenger left waits the night
// and is owed a meal and a hotel, $165. No wait: $1,485. 7 minutes: 3
// passengers, $495. 19 minutes: $200 and 1 passenger, $365. The desk waits
// 19 minutes. It waits 7 when UA21 has no more than its 30 minutes on the
// ground: 19 minutes then make UA21 19 minutes late too, $200 more, and
// $565 is more than $495.
//
// The next flight is 2 hours later: nothing is owed, and no wait and 7
// minutes both cost nothing. The desk waits the 7 minutes for the 6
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
	case <-time.After(5 * time.Second):
		t.Fatal("the answer never came back")
	}

	// Nobody answers. At 0912 the question closes with the default.
	go func() { took <- s.askWait(context.Background(), f, fate, late, choices) }()
	for wait := time.Now().Add(5 * time.Second); len(s.Airline.Inbox("UA")) == 0; time.Sleep(10 * time.Millisecond) {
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
	case <-time.After(3 * time.Second):
		t.Fatal("at 0912 the question is still open: the default would come after the counter's last wave")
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
}
