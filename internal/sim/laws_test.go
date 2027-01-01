package sim

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// The picture of a day, by hand. UA1 leaves ORD at 0700 and is at BOS at
// 0900, and UA2 leaves BOS at 1000 and is at ORD at 1200, with N1, a
// narrow-body of 150 seats. The 2 legs are 1 duty with a report at 0600.
//
// The picture has N1 at ORD at the start, and 2 legs with a turn of 30
// minutes. The least block of 1,390 km at 829 km in an hour is 100
// minutes in the air and 16 of taxi: 116. A leg needs 1 captain, 1 first
// officer and 3 flight attendants: 2 for 100 seats and 1 for the 50 above
// (14 CFR 121.391). Each of the 5 members has the 2 legs, begins at ORD
// and is of the narrow-body fleet. A pilot's duty of 2 legs with a report
// at 0600 is 13 hours, and 15 with the extension: 900 minutes. The flying
// is 9 hours: 540 minutes. The day breaks no law.
func TestThePictureOfADay(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 7 * 60, ArrMin: 9 * 60, Tail: "N1", Seats: 150, Equipment: "320", KM: 1390},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "ORD", DepMin: 10 * 60, ArrMin: 12 * 60, Tail: "N1", Seats: 150, Equipment: "320", KM: 1390},
	}}
	wf := workforce.New(m, day, nil)
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, Workforce: wf,
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: wf}), Flights: map[string][]world.Flight{"UA": m.Flights}}
	s.clock.Sync(time.Now(), 5*60, 0)
	p := s.lawsPicture("UA")
	if p.Now != 300 || !p.Crewed || len(p.Aircraft) != 1 || p.Aircraft[0] != (laws.Aircraft{Tail: "N1", Start: "ORD"}) || len(p.Legs) != 2 {
		t.Fatalf("the picture: %+v", p)
	}
	one, two := p.Legs[0], p.Legs[1]
	if one.ID != "UA1 ORD-BOS" || one.Aircraft != "N1" || one.Dep != 420 || one.Arr != 540 || one.Turn != 30 || one.MinBlock != 116 || one.Fleet != "narrowbody" ||
		one.Needs["captain"] != 1 || one.Needs["first officer"] != 1 || one.Needs["flight attendant"] != 3 || two.Dep != 600 || two.Earliest != 600 {
		t.Errorf("the legs: %+v and %+v", one, two)
	}
	if len(p.Members) != 5 {
		t.Fatalf("%d members, want 2 pilots and 3 flight attendants: %+v", len(p.Members), p.Members)
	}
	pilots := 0
	for _, mem := range p.Members {
		if len(mem.Tasks) != 2 || mem.Tasks[0].Leg != "UA1 ORD-BOS" || mem.Tasks[1].Leg != "UA2 BOS-ORD" || mem.Start != "ORD" || mem.Base != "ORD" || mem.Fleet != "narrowbody" || mem.Sick {
			t.Errorf("the member %+v", mem)
		}
		if mem.Position == "flight attendant" {
			if len(mem.FDP) != 0 {
				t.Errorf("a flight attendant has the limits %v", mem.FDP)
			}
			continue
		}
		pilots++
		if mem.Report != 360 || mem.Release != 15 || len(mem.FDP) < 2 || mem.FDP[1] != 900 || mem.Block != 540 {
			t.Errorf("the limits of %s: %+v", mem.ID, mem)
		}
	}
	if got := laws.Check(p); pilots != 2 || len(got) != 0 {
		t.Errorf("%d pilots, and the day breaks %v", pilots, got)
	}
	// A seat cancels UA1 at 0500, and the plan has no aircraft for UA2. The
	// world has heard neither: the 2 flights are uncovered, and no law is
	// broken. N1 stays at ORD.
	s.fate.Update(m.Flights[0], func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	s.replan(m.Flights[0])
	p = s.lawsPicture("UA")
	if got := laws.Check(p); len(got) != 0 || !p.Legs[1].Cancelled || p.Legs[1].Final {
		t.Errorf("after the cancellation the day breaks %v, and UA2 is %+v", got, p.Legs[1])
	}
	if a, b := s.flightState(m.Flights[0], 300), s.flightState(m.Flights[1], 300); a != laws.FlightUncovered || b != laws.FlightUncovered {
		t.Errorf("UA1 is %s and UA2 %s, want uncovered", a, b)
	}
}

// The picture of a duty that a reserve takes over. UA1 leaves BOS at 0700
// and UA2 leaves ORD, the hub and the crew base, at 1000. UA1 leaves 600
// minutes late, at 1700, and is at ORD at 1900. UA2 waits 570 minutes for
// N1 and its turn, to 1930, and would be at BOS at 2130. Its crew reported
// at 0600: with the 15 minutes after the arrival the duty is 945 minutes,
// and the limit with 2 legs is 13 hours and 15 with the extension, 900. A
// reserve at ORD takes the 2 seats of the pilots, and UA2 leaves 90
// minutes later, at 2100.
//
// The picture has the 2 pilots of the duty on UA1 only. It has 2 reserve
// pilots on UA2 only, who begin at their base ORD and report at 2000, 60
// minutes before UA2. Their limit with 1 leg is 12 hours and 14 with the
// extension, 840 minutes. The 3 flight attendants fly the 2 legs. The 660
// minutes of UA2 have their causes, and the day breaks no law.
func TestThePictureOfAReserve(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "BOS", To: "ORD", DepMin: 7 * 60, ArrMin: 9 * 60, Tail: "N1", Seats: 150, Equipment: "320", KM: 1390},
		{Carrier: "UA", Number: "0002", From: "ORD", To: "BOS", DepMin: 10 * 60, ArrMin: 12 * 60, Tail: "N1", Seats: 150, Equipment: "320", KM: 1390},
	}}
	wf := workforce.New(m, day, nil)
	if wf.AddStandby("UA", "ORD", 1) != 1 {
		t.Fatal("no standby crew at ORD")
	}
	late := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0001" {
			return 600, 600
		}
		return 0, 0
	}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, Workforce: wf,
		fate: dayplan.BuildWith(m, day, late, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: wf}), Flights: map[string][]world.Flight{"UA": m.Flights}}
	s.clock.Sync(time.Now(), 5*60, 0)
	if a := s.fateOf(m.Flights[1]); a.Cancelled || !a.Reserve || a.LateAircraft != 570 || a.DepDelay != 660 {
		t.Fatalf("UA2 with a reserve: %+v", a)
	}
	p := s.lawsPicture("UA")
	if got := laws.Check(p); len(got) != 0 {
		t.Errorf("the day breaks %v", got)
	}
	if two := p.Legs[1]; two.Dep != 1260 || two.Arr != 1380 {
		t.Errorf("UA2 in the picture: %+v", two)
	}
	first, reserves, cabin := 0, 0, 0
	for _, mem := range p.Members {
		legs := ""
		for _, task := range mem.Tasks {
			legs += task.Leg + ";"
		}
		switch {
		case mem.Position == "flight attendant" && legs == "UA1 BOS-ORD;UA2 ORD-BOS;" && mem.Start == "BOS":
			cabin++
		case legs == "UA1 BOS-ORD;" && mem.Start == "BOS" && mem.Report == 360 && mem.FDP[0] == 900:
			first++
		case legs == "UA2 ORD-BOS;" && mem.Start == "ORD" && mem.Base == "ORD" && mem.Report == 1200 && mem.FDP[0] == 840 && mem.Block == 480:
			reserves++
		default:
			t.Errorf("the member %+v", mem)
		}
	}
	if first != 2 || reserves != 2 || cabin != 3 {
		t.Errorf("%d pilots of the duty, %d reserve pilots and %d flight attendants, want 2, 2 and 3", first, reserves, cabin)
	}
	// A flight whose time has passed is out, also when the loop has not
	// flown it, and it is in at its time of arrival: UA1 leaves at 1700
	// (1020) and is at ORD at 1900 (1140).
	for now, want := range map[int]laws.State{1019: laws.FlightScheduled, 1020: laws.FlightOut, 1139: laws.FlightOut, 1140: laws.FlightIn} {
		if got := s.flightState(m.Flights[0], now); got != want {
			t.Errorf("UA1 at %s is %s, want %s", laws.Clock(now), got, want)
		}
	}
}

// A defect delays a flight that is scheduled, and no other. UA116 leaves
// MSP at 1440. At 0800 an aircraft goes technical before it: it leaves
// 150 minutes later, at 1710. UA113 left DEN at 0700 and is in the air at
// 0800: the event is refused with the refusal of the flight's machine, and
// UA113 keeps its time.
func TestADefectDoesNotDelayAFlightThatHasLeft(t *testing.T) {
	s := bootLaws(t)
	ctx := context.Background()
	var left, later world.Flight
	for _, f := range s.Flights["UA"] {
		flies(s, f)
		switch f.Number {
		case "0113":
			left = f
		case "0116":
			later = f
		}
	}
	s.clock.Sync(time.Now(), 8*60, 0)
	if !s.fate.Depart(left, 8*60) {
		t.Fatal("UA113 has not left at 0800")
	}
	_, err := s.inject(ctx, nocEvent{Kind: "aog", Flight: "UA0113", Board: "DEN"})
	var no *laws.Refusal
	if !errors.As(err, &no) || no.Is != laws.FlightOut || no.Asked != laws.FlightRetime || !strings.HasPrefix(no.Error(), "flight UA0113 from DEN is out and cannot retime. It can: ") {
		t.Errorf("a defect before a flight that has left: %v", err)
	}
	if a := s.fateOf(left); a.DepDelay != 0 || a.Own != 0 {
		t.Errorf("UA113 left at 0700, and now it is %+v", a)
	}
	// The route of the events gives the refusal whole, with the status 409.
	rec := httptest.NewRecorder()
	s.serveInject(rec, httptest.NewRequest("POST", "/noc/inject", strings.NewReader(`{"kind":"aog","flight":"UA0113","board":"DEN"}`)))
	var body struct {
		Error   string `json:"error"`
		Refusal *struct {
			Class, Is, Asked string
		} `json:"refusal"`
	}
	json.Unmarshal(rec.Body.Bytes(), &body) //nolint:errcheck
	if rec.Code != 409 || body.Refusal == nil || body.Refusal.Class != "flight" || body.Refusal.Is != "out" || body.Refusal.Asked != "retime" {
		t.Errorf("the route answers %d %s", rec.Code, rec.Body.String())
	}
	if _, err := s.inject(ctx, nocEvent{Kind: "aog", Flight: "UA0116", Board: "MSP"}); err != nil {
		t.Fatal(err)
	}
	if a := s.fateOf(later); a.Own != 150 || a.DepDelay < 150 {
		t.Errorf("UA116 after the defect: %+v, want 150 minutes of its own", a)
	}
}
