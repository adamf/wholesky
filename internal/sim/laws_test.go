package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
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
// minutes. The least block of 1,390 km: the route is 1.05 of that, 106
// minutes in the air at 829 km in an hour, and 16 on the ground are 122.
// The schedule of this test has 120, and the picture takes the smaller
// of the 2: 120. A leg needs 1 captain, 1 first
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
	if one.ID != "UA1 ORD-BOS" || one.Aircraft != "N1" || one.Dep != 420 || one.Arr != 540 || one.Turn != 30 || one.MinBlock != 120 || one.Fleet != "narrowbody" ||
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
	for now, want := range map[int]laws.State{1019: laws.FlightScheduled, 1020: laws.FlightOff, 1139: laws.FlightOff, 1140: laws.FlightIn} {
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
	if !errors.As(err, &no) || no.Is != laws.FlightOff || no.Asked != laws.FlightRetime || no.Error() != "flight UA0113 from DEN is off and cannot retime. Nothing can be asked of it." {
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
	if rec.Code != 409 || body.Refusal == nil || body.Refusal.Class != "flight" || body.Refusal.Is != "off" || body.Refusal.Asked != "retime" {
		t.Errorf("the route answers %d %s", rec.Code, rec.Body.String())
	}
	if _, err := s.inject(ctx, nocEvent{Kind: "aog", Flight: "UA0116", Board: "MSP"}); err != nil {
		t.Fatal(err)
	}
	if a := s.fateOf(later); a.Own != 150 || a.DepDelay < 150 {
		t.Errorf("UA116 after the defect: %+v, want 150 minutes of its own", a)
	}
}

// lawsSeat takes the seat of UA in the world of the laws, with operations
// and the crews by hand, and gives the act route of the world's own
// server: the route that the tool `act` calls. Each flight of the world is
// on time, so that a test has the same day on each date.
func lawsSeat(t *testing.T, s *Sim) func(a airline.Action) (int, map[string]any) {
	t.Helper()
	for _, f := range s.Flights["UA"] {
		flies(s, f)
	}
	for _, tail := range lawsTails {
		s.fate.Replan(s.Manifest, "UA", tail, lawsStart)
	}
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	call := func(path, token string, body any) (int, map[string]any) {
		var buf bytes.Buffer
		json.NewEncoder(&buf).Encode(body) //nolint:errcheck
		req := httptest.NewRequest("POST", path, &buf)
		if token != "" {
			req.Header.Set("X-Seat-Token", token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out
	}
	_, taken := call("/carrier/UA/take", "", map[string]string{"holder": "a test"})
	token, _ := taken["token"].(string)
	if token == "" {
		t.Fatalf("take: %v", taken)
	}
	for _, dep := range []string{"ops", "crew"} {
		if code, res := call("/carrier/UA/departments", token, map[string]any{"department": dep, "manual": true}); code != 200 {
			t.Fatalf("departments %d %v", code, res)
		}
	}
	return func(a airline.Action) (int, map[string]any) { return call("/carrier/UA/act", token, a) }
}

// refusalOf is the refusal in the answer of a route, as the edge gives it.
func refusalOf(body map[string]any) (class, is, asked, why string) {
	r, _ := body["refusal"].(map[string]any)
	str := func(k string) string { v, _ := r[k].(string); return v }
	return str("class"), str("is"), str("asked"), str("why")
}

// A ferry to an airport that the world does not have is not flown. The
// stream "tools" found it on 31 December 2026: `ferry` with a tail and to
// ZZZ answered done, and the aircraft was then at ZZZ. The lever gives the
// refusal of the aircraft's machine, the route answers no, the plan has no
// ferry, and N1 is at ORD.
//
// A ferry for a flight that has left is refused by the flight's machine.
// UA101 leaves ORD at 0600. At 0700 a ferry for UA101 is for a flight that
// is out.
func TestAFerryThroughTheToolIsALegOfTheWorld(t *testing.T) {
	s := bootLaws(t)
	act := lawsSeat(t, s)
	_, err := seatWorld{s}.Act(context.Background(), "UA", airline.Action{Kind: "ferry", Tail: "N1", To: "ZZZ"})
	var no *laws.Refusal
	if !errors.As(err, &no) || no.Class != laws.ClassAircraft || no.Is != laws.AircraftReady || no.Asked != laws.AircraftTake || no.Why != "ZZZ is no airport of the world" {
		t.Errorf("the lever for a ferry to ZZZ: %v", err)
	}
	if code, body := act(airline.Action{Kind: "ferry", Tail: "N1", To: "ZZZ"}); code == 200 {
		t.Errorf("the route took a ferry to ZZZ: %v", body)
	}
	if got := s.fate.Ferries("UA"); len(got) != 0 {
		t.Errorf("the plan has the ferries %+v", got)
	}
	if tl, _ := s.tailNow("UA", "N1", lawsStart); tl.At != "ORD" {
		t.Errorf("N1 is at %s after a ferry that was refused", tl.At)
	}
	// 0700: UA101 has left.
	s.clock.Sync(time.Now(), 7*60, 0)
	for _, f := range s.Flights["UA"] {
		s.fate.Depart(f, 7*60)
	}
	code, body := act(airline.Action{Kind: "ferry", Flight: "UA0101", Board: "ORD"})
	if class, is, asked, why := refusalOf(body); code != 409 || class != "flight" || is != "off" || asked != "be covered" || why != "a ferry is for a flight that is still to leave" {
		t.Errorf("a ferry for a flight that has left: %d %v", code, body)
	}
	if got := s.fate.Ferries("UA"); len(got) != 0 {
		t.Errorf("the plan has the ferries %+v", got)
	}
}

// A swap that leaves a leg with no aircraft is not made. The stream
// "tools" found it on 31 December 2026: `swap` by 2 flights answered done
// and 6 legs then had no aircraft.
//
// At 0500 N1 is at ORD and N2 at DEN. A swap by the flights UA101, of N1,
// and UA105, of N2, gives N2 the leg UA101 from ORD and N1 the leg UA105
// from DEN: the 2 legs have no aircraft. The route answers 409 with the
// refusal of the flight's machine for UA101, the first of the 2, and the
// day is as it was. A swap of N1 and N3, which are both at ORD, is made.
func TestASwapThroughTheToolLeavesNoLegWithNoAircraft(t *testing.T) {
	s := bootLaws(t)
	act := lawsSeat(t, s)
	before := s.lawsPictureAt("UA", lawsStart)
	code, body := act(airline.Action{Kind: "swap", Flight: "UA0101", Board: "ORD", With: "UA0105", WithBoard: "DEN"})
	const want = "with the swap of N1 and N2, 2 legs that have an aircraft have none: UA101 from ORD (N2 is at DEN), UA105 from DEN (N1 is at ORD)"
	if class, is, asked, why := refusalOf(body); code != 409 || class != "flight" || is != "scheduled" || asked != "take another aircraft" || why != want {
		t.Errorf("the swap of N1 and N2: %d %v", code, body)
	}
	after := s.lawsPictureAt("UA", lawsStart)
	if got := laws.Same(laws.Trial, "after a swap that was refused", before, after); len(got) != 0 {
		t.Errorf("the day changed: %v", got)
	}
	for _, l := range after.Legs {
		if l.Cancelled {
			t.Errorf("%s is cancelled after a swap that was refused", l.ID)
		}
	}
	code, body = act(airline.Action{Kind: "swap", Tail: "N1", With: "N3"})
	if said, _ := body["result"].(string); code != 200 || !strings.HasPrefix(said, "N1 and N3 have each other's legs from now.") {
		t.Errorf("the swap of N1 and N3: %d %v", code, body)
	}
	after = s.lawsPictureAt("UA", lawsStart)
	for _, l := range after.Legs {
		if l.Cancelled || (l.ID == "UA101 ORD-DEN" && l.Aircraft != "N3") || (l.ID == "UA109 ORD-BOS" && l.Aircraft != "N1") {
			t.Errorf("after the swap of N1 and N3: %+v", l)
		}
	}
	if got := laws.Check(after); len(got) != 0 {
		t.Errorf("after the swap of N1 and N3 the day breaks %v", got)
	}
}

// A standby crew is members on a day off, and a base has only so many.
// The stream "tools" found it on 31 December 2026: `standby` 2 times
// brought 2 times the crews, with no end.
//
// A seat asks for 10 standby crews at ORD. The crews that come are those
// that the members on a day off make: 1 captain, 1 first officer and 2
// flight attendants each. The second call finds nobody: the route answers
// 409 with the refusal of the crew member's machine, and the roster has
// no more standby members than after the first call.
func TestStandbyThroughTheToolBringsTheMembersOnADayOff(t *testing.T) {
	s := bootLaws(t)
	act := lawsSeat(t, s)
	standby := func() int {
		n := 0
		for _, m := range s.Workforce.Roster("UA").Members {
			if m.Standby {
				n++
			}
		}
		return n
	}
	code, body := act(airline.Action{Kind: "standby", Count: 10, Board: "ORD"})
	came := standby() / 4
	if said, _ := body["result"].(string); code != 200 || came < 1 || came >= 10 || standby() != 4*came || !strings.HasPrefix(said, itoa(came)+" standby crews at ORD") || !strings.Contains(said, "10 were asked for, and no more members of ORD are on a day off") {
		t.Fatalf("the first call: %d %v, and %d standby members", code, body, standby())
	}
	code, body = act(airline.Action{Kind: "standby", Count: 1, Board: "ORD"})
	if class, is, asked, why := refusalOf(body); code != 409 || class != "crew member" || is != "at rest" || asked != "go on call" || !strings.HasPrefix(why, "no more members of ORD are on a day off: ") {
		t.Errorf("the second call: %d %v", code, body)
	}
	if standby() != 4*came {
		t.Errorf("%d standby members after the second call, and %d after the first", standby(), 4*came)
	}
	// A station that is no crew base has no standby crew.
	code, body = act(airline.Action{Kind: "standby", Count: 1, Board: "BOS"})
	if _, _, _, why := refusalOf(body); code != 409 || why != "BOS is no crew base of UA" {
		t.Errorf("standby at BOS: %d %v", code, body)
	}
}

// The report of a running world has the laws of the picture. The world of
// the laws has 5 aircraft and 20 legs: L1 and L2 are held for 5 aircraft,
// L3, L6 and L7 for 20 legs, and L4 and L5 for the members of the roster
// who have a leg. No law is broken. Then UA116, which leaves MSP at 1440,
// is given a time 30 minutes before its schedule: L7 has 1 breach, and the
// first breach names the carrier and the leg.
func TestTheReportOfTheWorldHasTheLawsOfThePicture(t *testing.T) {
	s := bootLaws(t)
	var later world.Flight
	for _, f := range s.Flights["UA"] {
		flies(s, f)
		if f.Number == "0116" {
			later = f
		}
	}
	for _, tail := range lawsTails {
		s.fate.Replan(s.Manifest, "UA", tail, lawsStart)
	}
	members := len(s.lawsPicture("UA").Members)
	byLaw := func() map[string]LawCheck {
		out := map[string]LawCheck{}
		for _, c := range s.Invariants().Laws {
			out[c.Law] = c
		}
		return out
	}
	got := byLaw()
	for law, checked := range map[string]int{"L1": 5, "L2": 5, "L3": 20, "L4": members, "L5": members, "L6": 20, "L7": 20} {
		if c := got[law]; law == "L4" {
			// The first day of a world has no day before: L4 is not held
			// on it, and the report says so (night_test.go has day 2).
			if c.Checked != 0 || c.Breaches != 0 || c.NotHeld != checked || !strings.HasPrefix(c.WhyNot, "the first day of a world has no day before") || checked == 0 {
				t.Errorf("L4 in the report of the first day: %+v, want %d members not held, with the cause", c, checked)
			}
			continue
		}
		if c := got[law]; c.Checked != checked || c.Breaches != 0 || c.About == "" || checked == 0 {
			t.Errorf("%s in the report: %+v, want %d things and no breach", law, c, checked)
		}
	}
	// At 0700 the times of UA101, UA105, UA109 and UA113 have come, and no
	// loop has flown them in this test. A running world takes such a leg
	// for one that has left: L6 has no breach.
	s.clock.Sync(time.Now(), 7*60, 0)
	if c := byLaw()["L6"]; c.Checked != 20 || c.Breaches != 0 {
		t.Errorf("L6 at 0700, with 4 legs whose time has come: %+v", c)
	}
	s.fate.Update(later, func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay = -30, -30 })
	if c := byLaw()["L7"]; c.Breaches != 1 || c.First == nil || c.First.Subject != "UA UA116 MSP-DEN" || c.First.Text != "UA116 MSP-DEN leaves at 1410, before its time of 1440" {
		t.Errorf("L7 after UA116 was given a time before its schedule: %+v", c)
	}
}

// coverManifest is a world of 1 carrier and 3 aircraft of 1 type. ORD is
// the hub. DEN has 4 of the 11 departures and MSP 3: they are the crew
// bases with ORD. BOS has 2, and is no base: no reserve is on call there.
//
//	N1: UA1 ORD-BOS 0700-0930, UA2 BOS-ORD 1030-1300
//	N2: UA5 DEN-BOS 0600-0930, UA6 BOS-DEN 1500-1830
//	N3: UA7 DEN-MSP 0600, UA8 MSP-DEN 0830, UA9 DEN-MSP 1100, UA10 MSP-DEN 1330, UA11 DEN-MSP 1600, UA12 MSP-DEN 1830
func coverManifest() *world.Manifest {
	m := lawsManifest()
	m.Flights = nil
	leg := func(n, tail, from, to string, dep, block, km int) {
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + block, BlockMin: block,
			Equipment: "320", Seats: 150, KM: km, Tail: tail})
	}
	leg("0001", "N1", "ORD", "BOS", 7*60, 150, 1390)
	leg("0002", "N1", "BOS", "ORD", 10*60+30, 150, 1390)
	leg("0005", "N2", "DEN", "BOS", 6*60, 210, 2830)
	leg("0006", "N2", "BOS", "DEN", 15*60, 210, 2830)
	for i := 0; i < 6; i++ {
		from, to := "DEN", "MSP"
		if i%2 == 1 {
			from, to = to, from
		}
		leg(fmt.Sprintf("%04d", 7+i), "N3", from, to, 6*60+150*i, 110, 1090)
	}
	return m
}

// A retime of a flight that is uncovered is the move that covers it: the
// flight gets an aircraft and a crew at the new time.
//
// At 0500 a seat gives UA1 240 minutes: it leaves ORD at 1100 and is at
// BOS at 1330. UA5 left DEN at 0600 with N2, and N2 has been at BOS since
// 0930. At 1105, with UA1 in the air, the seat swaps N1 and N2. UA2, BOS
// to ORD at 1030, now has N2. Its crew is in the air on UA1 with N1 until
// 1330, and needs 40 minutes from N1 to N2: it is at N2 at 1410. UA2 could
// leave at 1105 at the earliest, and its crew is 185 minutes late. The
// desk waits 180 minutes at the most, and BOS has no reserve: the plan
// expects to cancel UA2, and the world has not heard. UA2 is uncovered.
//
// The seat gives UA2 100 minutes, to 1210. The crew is not there before
// 1410: the answer is the refusal of an uncovered flight, with the soonest
// time, 1410 with 220 minutes, and UA2 stays uncovered. The seat gives it
// 220 minutes. UA2 leaves at 1410 with N2 and its crew, and lands at 1640.
// The move that the seat hears is not a retime of a scheduled flight: UA2
// was uncovered, it got an aircraft and a crew, and it is scheduled.
func TestARetimeCoversAFlightThatWaitsForItsCrew(t *testing.T) {
	s := bootLawsOf(t, coverManifest())
	act := lawsSeat(t, s)
	by := map[string]world.Flight{}
	for _, f := range s.Flights["UA"] {
		by[f.Number] = f
	}
	two := by["0002"]
	code, body := act(airline.Action{Kind: "retime", Flight: "UA0001", Board: "ORD", Minutes: 240})
	if said, _ := body["result"].(string); code != 200 || !strings.Contains(said, "UA1 ORD-BOS leaves at 1100 (+240) and lands at 1330 (+240)") {
		t.Fatalf("the retime of UA1: %d %v", code, body)
	}
	// The loop to 1105: UA5, UA7 and UA8 have left at their times, and UA1
	// and UA9 at 1100.
	const now = 11*60 + 5
	left := 0
	for _, f := range s.Flights["UA"] {
		if at := f.DepMin + s.fateOf(f).DepDelay; at <= now && s.fate.Depart(f, at) {
			left++
		}
	}
	if left != 5 {
		t.Fatalf("%d flights have left at 1105, want 5", left)
	}
	s.clock.Sync(time.Now(), now, 0)
	code, body = act(airline.Action{Kind: "swap", Tail: "N1", With: "N2"})
	if code != 200 {
		t.Fatalf("the swap of N1 and N2: %d %v", code, body)
	}
	if a := s.fateOf(two); !a.Cancelled || a.Reason != "crew: the crew is 185 minutes late off UA1" || s.fate.Aircraft(two) != "N2" || s.flightState(two, now) != laws.FlightUncovered {
		t.Fatalf("UA2 after the swap: %+v with %s, %s\nwant a flight with N2 that the plan expects to cancel for a crew that is 185 minutes late", a, s.fate.Aircraft(two), s.flightState(two, now))
	}
	code, body = act(airline.Action{Kind: "retime", Flight: "UA0002", Board: "BOS", Minutes: 100})
	if class, is, asked, why := refusalOf(body); code != 409 || class != "flight" || is != "uncovered" || asked != "be covered" || !strings.Contains(why, "it cannot leave at 1210, 100 minutes after its schedule") || !strings.Contains(why, "The soonest that it can leave is 1410, with 220 minutes") {
		t.Errorf("a retime of UA2 to 1210: %d %v\nwant the refusal of an uncovered flight with the soonest time, 1410", code, body)
	}
	if a := s.fateOf(two); !a.Cancelled || s.flightState(two, now) != laws.FlightUncovered {
		t.Errorf("UA2 after the refusal: %+v, want the flight as it was", a)
	}
	code, body = act(airline.Action{Kind: "retime", Flight: "UA0002", Board: "BOS", Minutes: 220})
	if said, _ := body["result"].(string); code != 200 || !strings.Contains(said, "UA2 BOS-ORD leaves at 1410 (+220) and lands at 1640 (+220)") {
		t.Fatalf("a retime of UA2 to 1410: %d %v", code, body)
	}
	moves, _ := body["moves"].([]any)
	if len(moves) == 0 {
		t.Fatalf("the retime of UA2 has no move: %v", body)
	}
	first, _ := moves[0].(map[string]any)
	if first["class"] != "flight" || first["subject"] != "UA0002 from BOS" || first["was"] != "uncovered" || first["on"] != "be covered" || first["is"] != "scheduled" {
		t.Errorf("the first move of the retime is %v\nwant UA0002 from BOS: uncovered, be covered, scheduled", first)
	}
	if a := s.fateOf(two); a.Cancelled || a.DepDelay != 220 || a.ArrDelay != 220 || s.fate.Aircraft(two) != "N2" || s.flightState(two, now) != laws.FlightScheduled {
		t.Errorf("UA2 after the retime: %+v with %s, %s", a, s.fate.Aircraft(two), s.flightState(two, now))
	}
	if got := laws.Check(s.lawsPictureAt("UA", now)); len(got) != 0 {
		t.Errorf("after the retime the day breaks %v", got)
	}
}

// The state of a flight has 1 reader, and the world has heard a
// cancellation when 1 of 3 holds it: the simulator that announced it, the
// plan, which is told first, and the carrier's departure control, which
// is told last. The flight is cancelled from the first of them.
//
// In the world of the laws at 0500, with no program:
//
//	UA103: the plan expects to cancel it, and nobody has heard. Uncovered.
//	UA107: the same, and the plan holds the announcement. Cancelled.
//	UA111: the same, and the simulator has announced it. Cancelled.
//	UA115: the airport has it cancelled, and the plan flies it. Cancelled.
//	UA119: scheduled.
//
// A seat that cancels UA107, UA111 or UA115 has the refusal of a flight
// that is cancelled and can be reinstated. The picture of the laws has
// UA107 and UA111 as cancellations that the world has heard, and UA103 as
// one that the plan can take back.
func TestTheWorldHasHeardACancellationFromTheFirstThatHoldsIt(t *testing.T) {
	s := bootLawsOf(t, lawsManifest())
	act := lawsSeat(t, s)
	ctx := context.Background()
	by := map[string]world.Flight{}
	for _, f := range s.Flights["UA"] {
		by[f.Number] = f
	}
	expects := func(n string) world.Flight {
		f := by[n]
		s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "crew: no reserve", "A" })
		return f
	}
	expects("0103")
	if _, held := s.fate.Announce(s.Manifest, expects("0107"), lawsStart); !held {
		t.Fatal("the plan does not hold the cancellation of UA107")
	}
	s.announced.Store(dayplan.Key(expects("0111")), true)
	if err := s.Tenants["UA"].CancelFlight(ctx, by["0115"], s.dateOf("UA"), "a test"); err != nil {
		t.Fatal(err)
	}
	for n, want := range map[string]laws.State{"0103": laws.FlightUncovered, "0107": laws.FlightCancelled, "0111": laws.FlightCancelled,
		"0115": laws.FlightCancelled, "0119": laws.FlightScheduled} {
		if got := s.flightState(by[n], lawsStart); got != want {
			t.Errorf("UA%s is %s, want %s", n[1:], got, want)
		}
	}
	for _, n := range []string{"0107", "0111", "0115"} {
		code, body := act(airline.Action{Kind: "cancel", Flight: "UA" + n, Board: by[n].From})
		if class, is, asked, _ := refusalOf(body); code != 409 || class != "flight" || is != "cancelled" || asked != "cancel" {
			t.Errorf("a cancel of UA%s: %d %v\nwant the refusal of a flight that is cancelled", n[1:], code, body)
		}
		if said, _ := body["error"].(string); !strings.HasSuffix(said, "It can: reinstate.") {
			t.Errorf("a cancel of UA%s says %q, want what the flight can do: reinstate", n[1:], said)
		}
	}
	final := map[string]bool{}
	for _, l := range s.lawsPictureAt("UA", lawsStart).Legs {
		final[l.ID] = l.Final
	}
	if final["UA103 ORD-DEN"] || !final["UA107 DEN-ORD"] || !final["UA111 ORD-DEN"] {
		t.Errorf("the picture has heard UA103 %v, UA107 %v, UA111 %v\nwant false, true, true", final["UA103 ORD-DEN"], final["UA107 DEN-ORD"], final["UA111 ORD-DEN"])
	}
}

// A lever that is a move of a machine answers with its moves, and not with
// "done" alone. The stream "tools" found on 31 December 2026 that the
// levers reinstate, swap, ferry, standby, position, reserves and ready
// named no class and told no move.
//
// In the world of the laws at 0500, through the route of a seat:
//
//   - standby, 1 crew at ORD: 1 move of the class crew member, "go on
//     call", from at rest to on reserve.
//   - swap of N1 and N3: each has 4 legs that have not left. 8 flights take
//     another aircraft: 8 moves of the class flight, each from scheduled to
//     scheduled.
//   - cancel of UA120, then reinstate: the move of the reinstate is of the
//     class flight, from cancelled to scheduled.
//   - cancel of UA113, DEN to MSP at 0700: N4 stays at DEN, and UA114 has no
//     aircraft at MSP. The ferry of N4 to MSP is for UA114: the first move
//     is of the class aircraft, "take a leg", and the second is of the
//     flight UA114, which gets an aircraft and a crew.
//   - a ferry of N2 to BOS, by tail. N2 has 4 legs, and no leg from BOS
//     waits for an aircraft: the ferry is for no leg, and flies when N2
//     has flown its last leg. UA108 is at DEN at 1845, and the ferry
//     leaves 30 minutes later, at 1915. No leg loses its aircraft, and the
//     answer has the move of N2. A ferry that takes an aircraft from a leg
//     is refused: the test of that is in internal/dayplan.
func TestTheLeversOfRecoveryTellTheirMoves(t *testing.T) {
	s := bootLawsOf(t, lawsManifest())
	act := lawsSeat(t, s)
	moves := func(body map[string]any) []map[string]any {
		var out []map[string]any
		list, _ := body["moves"].([]any)
		for _, m := range list {
			mv, _ := m.(map[string]any)
			out = append(out, mv)
		}
		return out
	}
	code, body := act(airline.Action{Kind: "standby", Board: "ORD", Count: 1})
	if mv := moves(body); code != 200 || len(mv) != 1 || mv[0]["class"] != "crew member" || mv[0]["on"] != "go on call" || mv[0]["was"] != "at rest" || mv[0]["is"] != "on reserve" {
		t.Errorf("standby: %d %v", code, body)
	}
	code, body = act(airline.Action{Kind: "swap", Tail: "N1", With: "N3"})
	mv := moves(body)
	if code != 200 || len(mv) != 8 {
		t.Fatalf("the swap of N1 and N3: %d with %d moves, want 8: %v", code, len(mv), body)
	}
	for _, m := range mv {
		if m["class"] != "flight" || m["on"] != "take another aircraft" || m["was"] != "scheduled" || m["is"] != "scheduled" {
			t.Errorf("a move of the swap: %v", m)
		}
	}
	if code, body = act(airline.Action{Kind: "cancel", Flight: "UA0120", Board: "MSP"}); code != 200 {
		t.Fatalf("cancel of UA120: %d %v", code, body)
	}
	code, body = act(airline.Action{Kind: "reinstate", Flight: "UA0120", Board: "MSP"})
	if mv := moves(body); code != 200 || len(mv) == 0 || mv[0]["class"] != "flight" || mv[0]["subject"] != "UA0120 from MSP" || mv[0]["on"] != "reinstate" || mv[0]["was"] != "cancelled" || mv[0]["is"] != "scheduled" {
		t.Errorf("reinstate of UA120: %d %v", code, body)
	}
	if code, body = act(airline.Action{Kind: "cancel", Flight: "UA0113", Board: "DEN"}); code != 200 {
		t.Fatalf("cancel of UA113: %d %v", code, body)
	}
	code, body = act(airline.Action{Kind: "ferry", Tail: "N4", To: "MSP"})
	mv = moves(body)
	if code != 200 || len(mv) != 2 || mv[0]["class"] != "aircraft" || mv[0]["subject"] != "N4" || mv[0]["on"] != "take a leg" ||
		mv[1]["class"] != "flight" || mv[1]["subject"] != "UA0114 from MSP" || mv[1]["on"] != "be covered" || mv[1]["was"] != "uncovered" || mv[1]["is"] != "scheduled" {
		t.Errorf("the ferry of N4 to MSP: %d %v", code, body)
	}
	code, body = act(airline.Action{Kind: "ferry", Tail: "N2", To: "BOS"})
	mv = moves(body)
	if said, _ := body["result"].(string); code != 200 || len(mv) != 1 || mv[0]["class"] != "aircraft" || mv[0]["subject"] != "N2" || !strings.Contains(said, "off 1915") {
		t.Errorf("the ferry of N2 to BOS: %d %v", code, body)
	}
	for _, l := range s.lawsPictureAt("UA", lawsStart).Legs {
		if l.Cancelled && l.ID != "UA113 DEN-MSP" {
			t.Errorf("%s is cancelled after the ferries", l.ID)
		}
	}
}

// A leg that waits less for the runway than the schedule has is not too
// short. The gate's world of the CI had 73 legs of 4,752 that broke L3 by
// 1 to 3 minutes on 1 January 2027: "4U146 LEJ-DUS takes 54 minutes from
// LEJ to DUS, and the least is 56".
//
// N1 is an E75, which flies 800 km in an hour. UA1 is ORD to MSP, 540 km:
// the route is 567 km, 43 minutes in the air, and 16 on the ground at the
// 2 ends are 59. The schedule of this test has those 59 minutes, 0700 to
// 0759. UA1 leaves 10 minutes late for a cause of its own. The block of a
// schedule has a reference wait for the runway in it, and UA1 waits 2
// minutes less than that: it is in 8 minutes late, at 0807, after 57
// minutes. It made up 2 minutes on the ground, and the least of the law is
// 57. A leg that is in at 0806, after 56 minutes, with the same 2 minutes,
// is too short by 1.
func TestALegThatWaitsLessForTheRunwayIsNotTooShort(t *testing.T) {
	m := lawsManifest()
	m.Flights = []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "MSP", DepMin: 420, ArrMin: 479, BlockMin: 59, Equipment: "E75", Seats: 76, KM: 540, Tail: "N1"},
		{Carrier: "UA", Number: "0002", From: "MSP", To: "ORD", DepMin: 540, ArrMin: 599, BlockMin: 59, Equipment: "E75", Seats: 76, KM: 540, Tail: "N1"},
	}
	s := bootLawsOf(t, m)
	one := s.Flights["UA"][0]
	for _, f := range s.Flights["UA"] {
		flies(s, f)
	}
	short := func(arr int) []string {
		s.fate.Update(one, func(pf *dayplan.Flight) { pf.Own, pf.DepDelay, pf.ArrDelay, pf.Queue = 10, 10, arr, -2 })
		var out []string
		for _, v := range laws.Check(s.lawsPictureAt("UA", lawsStart)) {
			if v.Law == laws.TakesTime {
				out = append(out, v.Text)
			}
		}
		return out
	}
	if got := short(8); len(got) != 0 {
		t.Errorf("UA1 in at 0807 after 57 minutes, with 2 minutes made up on the ground: %q", got)
	}
	if got := short(7); len(got) != 1 || got[0] != "UA1 ORD-MSP takes 56 minutes from ORD to MSP, and the least is 57" {
		t.Errorf("UA1 in at 0806 after 56 minutes: %q, want 1 breach of L3 with the least of 57", got)
	}
	// What the desk had at the gate. The tower holds UA1 for 4 minutes
	// after the decision, and UA1 holds 3 minutes in the air and waits 2
	// for a gate: it leaves at 0714 and is in at 0818. The desk had 0710
	// and 0809 (its own 10 minutes, and the 59 of the schedule).
	s.fate.Update(one, func(pf *dayplan.Flight) {
		pf.Own, pf.Queue, pf.Hold, pf.AirHold, pf.GateWait = 10, 0, 4, 3, 2
		pf.DepDelay, pf.ArrDelay = 14, 19
	})
	for _, l := range s.lawsPictureAt("UA", lawsStart).Legs {
		if l.ID == "UA1 ORD-MSP" && (l.Dep != 434 || l.Arr != 498 || l.GateDep != 430 || l.GateArr != 489) {
			t.Errorf("UA1 leaves at %d and is in at %d, and the desk had %d and %d: want 434, 498, 430 and 489", l.Dep, l.Arr, l.GateDep, l.GateArr)
		}
	}
}

// The checks of a law of 2 parts of a world add up, with the things that
// were not held: 3 and 4 members are 7.
func TestTheChecksOfALawOf2PartsAddUp(t *testing.T) {
	got := mergeLaws([]LawCheck{{Law: "L4", NotHeld: 3, WhyNot: "a recorded day"}}, []LawCheck{{Law: "L4", Checked: 2, NotHeld: 4, WhyNot: "a recorded day"}, {Law: "L5", Checked: 1}})
	if len(got) != 2 || got[0].NotHeld != 7 || got[0].Checked != 2 || got[0].WhyNot != "a recorded day" || got[1].Law != "L5" {
		t.Errorf("the checks of 2 parts are %+v, want L4 with 7 not held and 2 checked, and L5", got)
	}
	got = mergeLaws([]LawCheck{{Law: "L4", Checked: 5}}, []LawCheck{{Law: "L4", NotHeld: 4, WhyNot: "a recorded day"}})
	if got[0].NotHeld != 4 || got[0].WhyNot != "a recorded day" || got[0].Checked != 5 {
		t.Errorf("a part that is recorded and a part that is not: %+v", got)
	}
}

// The report of the world has the first 20 breaches of a law with their
// words, and the view of a carrier's operations centre the first 3. A
// part of the world with 15 breaches and a part with 10 are 25 breaches:
// the report has the 15 and the first 5 of the 10, and the view of a
// carrier with 15 has 3.
func TestTheReportHasTheFirst20BreachesOfALaw(t *testing.T) {
	part := func(tag string, n int) LawCheck {
		c := LawCheck{Law: "L4"}
		for i := 0; i < n; i++ {
			c.add([]laws.Violation{{Law: laws.CrewPlace, Subject: fmt.Sprintf("%s%02d", tag, i+1)}})
		}
		return c
	}
	a := part("A", 15)
	if a.Breaches != 15 || len(a.Firsts) != 15 || a.First == nil || a.First.Subject != "A01" {
		t.Fatalf("a part with 15 breaches has %d, %d with their words and the first %+v", a.Breaches, len(a.Firsts), a.First)
	}
	if b := part("B", 25); b.Breaches != 25 || len(b.Firsts) != 20 || b.Firsts[19].Subject != "B20" {
		t.Errorf("a part with 25 breaches has %d, and %d with their words: want 25 and the first 20", b.Breaches, len(b.Firsts))
	}
	got := mergeLaws([]LawCheck{a}, []LawCheck{part("B", 10)})
	if len(got) != 1 || got[0].Breaches != 25 || len(got[0].Firsts) != 20 || got[0].Firsts[14].Subject != "A15" || got[0].Firsts[19].Subject != "B05" {
		t.Errorf("the report of the 2 parts has %d breaches and %d with their words, want 25 and 20: A01 to A15 and B01 to B05", got[0].Breaches, len(got[0].Firsts))
	}
	if view := brief([]LawCheck{part("A", 15), part("B", 2)}); len(view[0].Firsts) != 3 || view[0].Firsts[2].Subject != "A03" || view[0].Breaches != 15 || len(view[1].Firsts) != 2 {
		t.Errorf("the view of a carrier has %d and %d breaches with their words, want 3 of the 15 and the 2", len(view[0].Firsts), len(view[1].Firsts))
	}
}

// The report of a recorded day says which laws the day is not held to, and
// does not count them as broken. The owner's world of Thanksgiving, a
// recorded day, had 1,765 breaches of L4, 215 of L5 and 1,471 of L7 with
// no minute flown on 1 January 2027.
//
// A recorded day has the times of each leg from the record, and the plan
// flies each leg at those times. It makes no decision for a crew or for a
// slot. In the world of the laws, as a recorded day: a sick call of the
// crews leaves sick members on the legs that the record flies, and UA116
// has a time 30 minutes before its schedule. The picture of the day breaks
// L5 and L7. The report has the 20 legs of L7 and the members of L4 and L5
// as not held, each with its cause, with 0 checked and 0 breaches. The 5
// aircraft of L1 and L2 and the 20 legs of L3 and L6 are held.
func TestTheReportOfARecordedDaySaysWhatItIsNotHeldTo(t *testing.T) {
	s := bootLaws(t)
	var later world.Flight
	for _, f := range s.Flights["UA"] {
		flies(s, f)
		if f.Number == "0116" {
			later = f
		}
	}
	s.fate.Replay = true
	if _, err := s.inject(context.Background(), nocEvent{Kind: "sickout", Carrier: "UA", Rate: 0.5}); err != nil {
		t.Fatal(err)
	}
	for _, tail := range lawsTails {
		s.fate.Replan(s.Manifest, "UA", tail, lawsStart)
	}
	s.fate.Update(later, func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay = -30, -30 })
	pic := s.lawsPictureAt("UA", lawsStart)
	raw := map[laws.Law]int{}
	for _, v := range laws.Check(pic) {
		raw[v.Law]++
	}
	if raw[laws.HasCrew] == 0 || raw[laws.Causes] == 0 {
		t.Fatalf("the picture of the recorded day breaks %v, want breaches of L5 and of L7 for the report to leave out", raw)
	}
	members := len(pic.Members)
	got := map[string]LawCheck{}
	for _, c := range s.Invariants().Laws {
		got[c.Law] = c
	}
	for law, n := range map[string]int{"L4": members, "L5": members, "L7": 20} {
		if c := got[law]; c.Checked != 0 || c.Breaches != 0 || c.First != nil || c.NotHeld != n || !strings.HasPrefix(c.WhyNot, "a recorded day: ") || n == 0 {
			t.Errorf("%s of the recorded day: %+v, want %d things not held, with the cause, and none checked", law, c, n)
		}
	}
	for law, n := range map[string]int{"L1": 5, "L2": 5, "L3": 20, "L6": 20} {
		if c := got[law]; c.Checked != n || c.NotHeld != 0 || c.WhyNot != "" {
			t.Errorf("%s of the recorded day: %+v, want %d things held", law, c, n)
		}
	}
	// The same day, not recorded: the laws are held, and L7 has the breach
	// of UA116.
	s.fate.Replay = false
	got = map[string]LawCheck{}
	for _, c := range s.Invariants().Laws {
		got[c.Law] = c
	}
	if c := got["L7"]; c.Checked != 20 || c.NotHeld != 0 || c.Breaches == 0 {
		t.Errorf("L7 of the same day when it is not recorded: %+v, want 20 legs held and a breach", c)
	}
	if c := got["L5"]; c.Checked != members || c.NotHeld != 0 {
		t.Errorf("L5 of the same day when it is not recorded: %+v, want the members held", c)
	}
}
