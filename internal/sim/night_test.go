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

// The operations desk asks a seat about a flight that a night rule stops.
// Santa Ana lets no flight take off from 2200 to 0700 of its clock, and
// lets none land from 2300, with 30 minutes more for a late flight. Its
// 2200 is 0600 of the plan's day.
//
// UA1 leaves Santa Ana at 2100 and is 79 minutes late: it would take off
// at 2230, and the desk cancels it, because the airport opens in 510
// minutes. The seat is asked, and holds it: it leaves 510 minutes later.
// Its crew is then over the limit of its duty. Santa Ana is the carrier's
// hub, a reserve crew answers there, and the flight leaves 90 minutes
// after the hold: 679 minutes late, at 1619 of the plan's day. UA3 from
// Denver is 55 minutes late and would land at 2330: the desk
// cancels it, and the seat has it fly to the nearest airport that is
// open, which is Ontario. While a seat is asked, the cancellation is not
// announced. A carrier is told of a flight once.
func TestTheDeskAsksASeatAboutAFlightThatANightRuleStops(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "738"}
	}
	m := &world.Manifest{
		Airports: []world.Airport{
			{IATA: "SNA", Lat: 33.68, Lon: -117.87, TZ: "America/Los_Angeles"},
			{IATA: "ONT", Lat: 34.06, Lon: -117.60, TZ: "America/Los_Angeles"},
			{IATA: "DEN", Lat: 39.86, Lon: -104.67, TZ: "America/Denver"},
		},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "SNA"}},
		Flights: []world.Flight{
			leg("0001", "SNA", "DEN", 300, 420, "N1"),
			leg("0003", "DEN", "SNA", 240, 400, "N3"),
			leg("0009", "DEN", "ONT", 600, 760, "N9"),
		},
	}
	late := func(f world.Flight, _ time.Time) (int, int) {
		switch f.Number {
		case "0001":
			return 79, 79
		case "0003":
			return 55, 55
		}
		return 0, 0
	}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		fate: dayplan.BuildWith(m, day, late, dayplan.Options{Calm: true, Taxi: nightTaxi}), Flights: map[string][]world.Flight{"UA": m.Flights},
		Airline: airline.New(20 * time.Second), Tenants: map[string]*host.Tenant{"UA": {}}}
	s.clock.Sync(time.Now(), 60, 0)
	one, three := m.Flights[0], m.Flights[1]
	if a, b := s.fate.Of(one), s.fate.Of(three); !a.ForCurfew() || !b.ForCurfew() {
		t.Fatalf("the desk cancels UA1 and UA3 for the night rule: %+v, %+v", a, b)
	}
	if text, choice := nightText(one, s.fate.Of(one)); choice != dayplan.CurfewCancel || text != "is cancelled: curfew at SNA: the flight cannot take off there for 510 minutes" {
		t.Errorf("what the rule does to UA1: %q, %q", text, choice)
	}
	_, token, err := s.Airline.Take("UA", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	go s.askNight(ctx, one)
	d := answer(t, s, "UA", token, dayplan.CurfewHold)
	if d.Department != "ops" || d.Default != dayplan.CurfewCancel || optionKeys(d) != "hold, cancel" || !strings.HasPrefix(d.Title, "UA1 SNA-DEN is cancelled: curfew at SNA") {
		t.Errorf("the question about UA1: %+v", d)
	}
	if !strings.Contains(d.Detail, "ocair.com") {
		t.Errorf("the question names the airport's rule: %q", d.Detail)
	}
	held := func(f world.Flight, want func(dayplan.Flight) bool, what string) {
		t.Helper()
		for wait := time.Now().Add(10 * time.Second); !want(s.fate.Of(f)); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(wait) {
				t.Fatalf("%s: %+v", what, s.fate.Of(f))
			}
		}
	}
	held(one, func(a dayplan.Flight) bool { return !a.Cancelled && a.Curfew == 510 && a.Reserve && a.DepDelay == 679 }, "UA1 is held 510 minutes after the seat chose it, and waits 90 more for a reserve crew")
	if text, choice := nightText(one, s.fate.Of(one)); choice != dayplan.CurfewHold || text != "is held 510 minutes at its gate and leaves at 1619: SNA is closed for the night" {
		t.Errorf("what the rule does to UA1 now: %q, %q", text, choice)
	}
	free := func(f world.Flight) {
		t.Helper()
		for wait := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if _, asking := s.deciding.Load(dayplan.Key(f)); !asking {
				return
			}
			if time.Now().After(wait) {
				t.Fatalf("%s is still held from its announcement after the answer", flightName(f))
			}
		}
	}
	free(one)

	// UA3 cannot land. The cancellation is held while the seat is asked.
	go s.askNight(ctx, three)
	for wait := time.Now().Add(10 * time.Second); len(s.Airline.Inbox("UA")) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("the seat was not asked about UA3")
		}
	}
	if _, asking := s.deciding.Load(dayplan.Key(three)); !asking {
		t.Error("the cancellation of UA3 is not held while the seat is asked about it")
	}
	d = answer(t, s, "UA", token, dayplan.CurfewDivert)
	if optionKeys(d) != "hold, cancel, divert" || d.Default != dayplan.CurfewCancel {
		t.Errorf("the question about UA3: %+v", d)
	}
	held(three, func(a dayplan.Flight) bool { return !a.Cancelled && a.Divert == "ONT" && a.DepDelay == 55 }, "UA3 flies to Ontario after the seat chose it")
	if text, choice := nightText(three, s.fate.Of(three)); choice != dayplan.CurfewDivert || text != "lands at ONT: SNA is closed for the night when it comes" {
		t.Errorf("what the rule does to UA3 now: %q, %q", text, choice)
	}
	free(three)
	// The board's lines have both.
	if delay, _ := fateLines(s.fate.Of(one), ""); !strings.Contains(delay, "held for the night rule of SNA 510m") {
		t.Errorf("the board's line for the delay of UA1: %q", delay)
	}
	if line := s.airportLine(three, s.fate.Of(three)); !strings.Contains(line, "lands at ONT: SNA is closed for the night") {
		t.Errorf("the board's line for the airports of UA3: %q", line)
	}

	// The seat has chosen for both: the desk asks nothing more, and tells
	// the carrier of each flight once.
	s.nightDesk(ctx)
	s.nightDesk(ctx)
	time.Sleep(200 * time.Millisecond)
	if open := s.Airline.Inbox("UA"); len(open) != 0 {
		t.Errorf("the seat is asked again: %+v", open)
	}
	n := 0
	s.nightTold.Range(func(_, _ any) bool { n++; return true })
	if n != 2 {
		t.Errorf("the desk told the carrier of %d flights, want 2", n)
	}
}
