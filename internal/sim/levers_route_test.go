package sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/world"
)

// The levers of recovery through the seat's route, with the fields of the
// answer that a tool of a seat gives as they are: ok and the moves (class,
// subject, was, on, is, what), or the refusal (class, subject, is, asked,
// why, can). The tool of skyagent gives the route's answer whole
// (TestARefusalOfAMachineIsTheAnswerOfTheTool in cmd/skyagent).

// routeWorld is a world of 1 carrier that a test makes by hand, with no
// booted system: United with the flights given, the plan of a calm day,
// and the seats' server. staff is the crews of the plan, or nil for a day
// in which each duty has a crew. The answer of act is the status and the
// body of POST /carrier/UA/act with the token of the seat's holder.
func routeWorld(t *testing.T, minute float64, staff dayplan.Staff, flights ...world.Flight) (*Sim, func(body map[string]any) (int, map[string]any)) {
	t.Helper()
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: flights}
	day := time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC)
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, airports: map[string]world.Airport{},
		Flights: map[string][]world.Flight{"UA": m.Flights}, Ledger: revenue.New(), BookingDate: day, Airline: airline.New(time.Minute),
		log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: staff})}
	s.clock.Sync(time.Now(), minute, 0)
	s.Tenants = map[string]*host.Tenant{"UA": nil}
	mux := http.NewServeMux()
	(&airline.Server{Reg: s.Airline, World: &lobbyCache{inner: seatWorld{s}}}).Routes(mux)
	_, token, err := s.Airline.Take("UA", "the holder")
	if err != nil {
		t.Fatal(err)
	}
	return s, func(body map[string]any) (int, map[string]any) {
		t.Helper()
		var buf bytes.Buffer
		json.NewEncoder(&buf).Encode(body) //nolint:errcheck
		req := httptest.NewRequest("POST", "/carrier/UA/act", &buf)
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out
	}
}

func routeLeg(n, tail, from, to string, dep, arr int) world.Flight {
	return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "738", Seats: 160}
}

// A swap through the seat's route. The world has 5 flights and 2 aircraft
// of 1 type, both at Chicago at 0600:
//
//	N1: UA1 ORD-BOS 0700-0900, UA2 BOS-ORD 1000-1200, UA3 ORD-BOS 1800-2000
//	N2: UA11 ORD-DEN 0800-1030, UA12 DEN-ORD 1130-1400
//
// At 0600 the seat swaps N1 and N2. Each of the 5 flights takes the other
// aircraft, and each leg has its aircraft at its airport: the answer is
// done with 5 moves, 1 for each flight, in the order of the schedule. UA1,
// UA2 and UA3 have N2 and had N1. UA11 and UA12 have N1 and had N2.
//
// At 2100 each of the 5 has left. The same swap gives no flight another
// aircraft: it is refused by the machine of the aircraft, with the
// commands that an aircraft on the ground can be asked. Until 1 January
// 2027 the answer was the plan's own error, "N1 and N2 have no legs still
// to fly", with the status 400 and no refusal of a machine.
func TestASwapThroughTheRouteTellsAMoveForEachFlight(t *testing.T) {
	s, act := routeWorld(t, 360, nil,
		routeLeg("0001", "N1", "ORD", "BOS", 420, 540), routeLeg("0002", "N1", "BOS", "ORD", 600, 720), routeLeg("0003", "N1", "ORD", "BOS", 1080, 1200),
		routeLeg("0011", "N2", "ORD", "DEN", 480, 630), routeLeg("0012", "N2", "DEN", "ORD", 690, 840))
	move := func(subject, has, had string) any {
		return map[string]any{"class": "flight", "subject": subject, "was": "scheduled", "on": "take another aircraft", "is": "scheduled", "what": "it has " + has + ", and had " + had}
	}
	code, out := act(map[string]any{"kind": "swap", "tail": "N1", "with": "N2"})
	want := map[string]any{"ok": "done", "result": "N1 and N2 have each other's legs from now. no flight changed", "moves": []any{
		move("UA0001 from ORD", "N2", "N1"), move("UA0002 from BOS", "N2", "N1"), move("UA0003 from ORD", "N2", "N1"),
		move("UA0011 from ORD", "N1", "N2"), move("UA0012 from DEN", "N1", "N2")}}
	if code != 200 || !reflect.DeepEqual(out, want) {
		t.Fatalf("the swap of N1 and N2 at 0600 answered %d %v\nwant 200 %v", code, out, want)
	}
	for _, f := range s.Flights["UA"] {
		other := map[string]string{"N1": "N2", "N2": "N1"}[f.Tail]
		if got := s.flightPlan(f).Aircraft(f); got != other {
			t.Errorf("after the swap UA%s has %s, want %s", f.Number, got, other)
		}
	}
	s.clock.Sync(time.Now(), 21*60, 0)
	code, out = act(map[string]any{"kind": "swap", "tail": "N1", "with": "N2"})
	const why = "N1 and N2 have no leg that has not left: a swap of the 2 changes nothing"
	want = map[string]any{"error": "aircraft N1 is on the ground, fit and cannot take a leg: " + why + ". It can: swap, ferry.",
		"refusal": map[string]any{"class": "aircraft", "subject": "N1", "is": "on the ground, fit", "asked": "take a leg", "why": why, "can": []any{"swap", "ferry"}}}
	if code != 409 || !reflect.DeepEqual(out, want) {
		t.Errorf("the swap at 2100, when each leg has left, answered %d %v\nwant 409 %v", code, out, want)
	}
}

// crewOfOneLeg is the crews of the test of the ferry: each duty has a
// crew, a crew has the hours for 1 leg more, and no reserve is on call.
type crewOfOneLeg struct{}

func (crewOfOneLeg) Assign(dayplan.DutyRef) (bool, string) { return true, "" }
func (crewOfOneLeg) Check(d dayplan.DutyRef) crew.Verdict {
	return crew.Verdict{Legal: len(d.Duty.Legs) <= 1}
}
func (c crewOfOneLeg) Could(d dayplan.DutyRef) crew.Verdict { return c.Check(d) }
func (crewOfOneLeg) Reserve(dayplan.DutyRef, string) bool   { return false }
func (crewOfOneLeg) Position(dayplan.DutyRef, string) bool  { return false }
func (crewOfOneLeg) Rewind(dayplan.DutyRef, int)            {}
func (crewOfOneLeg) Flown(dayplan.DutyRef)                  {}
func (crewOfOneLeg) Base(_, _, station string) bool         { return station == "ORD" }
func (crewOfOneLeg) BaseFor(_, _, _ string) string          { return "ORD" }
func (crewOfOneLeg) Ferry(dayplan.DutyRef, string) bool     { return false }
func (crewOfOneLeg) Unassign(dayplan.DutyRef)               {}

// A ferry that would leave a leg with no aircraft is refused through the
// seat's route, with that leg. The world is the world of the plan's own
// test (TestAFerryLeavesNoLegWithNoAircraft), less the flight from MSP:
//
//	N1: UA1 ORD-BOS 0700-0900, UA2 BOS-ORD 1000-1200, UA3 ORD-DEN 1300-1530
//
// The crew of N1 has the hours for 1 leg more. At 0500 UA1 is cancelled:
// N1 stays at Chicago, UA2 has no aircraft at Boston, and UA3 leaves
// Chicago with N1. The seat ferries N1 for UA2. The crew flies the ferry
// and has no hours for UA2 after it, so N1 is at Boston and UA3, which had
// an aircraft, would have none. The answer is the refusal of the machine
// of the aircraft with UA3, the plan has no ferry, and UA3 flies.
func TestAFerryThatLeavesALegIsRefusedThroughTheRoute(t *testing.T) {
	s, act := routeWorld(t, 300, crewOfOneLeg{},
		routeLeg("0001", "N1", "ORD", "BOS", 420, 540), routeLeg("0002", "N1", "BOS", "ORD", 600, 720), routeLeg("0003", "N1", "ORD", "DEN", 780, 930))
	fs := s.Flights["UA"]
	s.fate.Update(fs[0], func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	s.fate.Replan(s.Manifest, "UA", "N1", 300)
	if a, b := s.fateOf(fs[1]), s.fateOf(fs[2]); a.Reason != "no aircraft: N1 is at ORD" || b.Cancelled {
		t.Fatalf("after UA1 was cancelled UA2 is %+v and UA3 is %+v", a, b)
	}
	code, out := act(map[string]any{"kind": "ferry", "flight": "UA0002", "board": "BOS"})
	const why = "with the ferry of N1 from ORD to BOS, 1 leg that has an aircraft has none: UA3 from ORD"
	want := map[string]any{"error": "the ferry does not fly: aircraft N1 is on the ground, fit and cannot take a leg: " + why + ". It can: swap, ferry.",
		"refusal": map[string]any{"class": "aircraft", "subject": "N1", "is": "on the ground, fit", "asked": "take a leg", "why": why, "can": []any{"swap", "ferry"}}}
	if code != 409 || !reflect.DeepEqual(out, want) {
		t.Errorf("the ferry of N1 for UA2 answered %d %v\nwant 409 %v", code, out, want)
	}
	if n := len(s.fate.Ferries("UA")); n != 0 {
		t.Errorf("the plan has %d ferries after the refusal", n)
	}
	if a, b := s.fateOf(fs[1]), s.fateOf(fs[2]); a.Reason != "no aircraft: N1 is at ORD" || b.Cancelled {
		t.Errorf("after the refusal UA2 is %+v and UA3 is %+v: the day is not as it was", a, b)
	}
}

// The reaccommodate lever through the seat's route. It names the class of
// a coupon: with a flight its answer is done with 1 move for each booking
// that went from left to moved, or the refusal of the machine of the
// passenger of a disrupted leg. With no flight it sets the policy, which
// is a value, and its answer is done with the policy before and after.
//
// The world is the booted world of the reroute tests: 2 carriers, BA and
// LH, and 14 flights. BA's own book has 12 seats on BA0100 in 4 bookings:
// PAX001 with 2, PAX002 with 4, PAX003 with 5 and PAX004 with 1.
//
// BA0100 is not cancelled: the lever is refused, because a passenger of a
// flight that flies on time has no right to another flight. BA cancels
// BA0100. The pass under the policy partners moves 7: the 2 of PAX001 to
// BA0102, and the 4 and the 1 over a connection. The 5 of PAX003 are left:
// BA's own flights have no 5 seats. The seat pulls the lever with the
// policy any. LH0902 takes the 5: the answer is done with 1 move, of the
// booking PAX003, from left to moved. The same lever again is refused: 12
// of the 12 passengers have another flight, and nothing can be asked.
func TestTheReaccommodateLeverThroughTheRouteTellsAMoveForEachBooking(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	if len(s.Manifest.Flights) != 14 || len(s.Manifest.Carriers) != 2 {
		t.Fatalf("the world has %d flights and %d carriers, and the test was written for 14 and 2", len(s.Manifest.Flights), len(s.Manifest.Carriers))
	}
	ba, dead := s.Tenants["BA"], by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	mux := http.NewServeMux()
	(&airline.Server{Reg: s.Airline, World: &lobbyCache{inner: seatWorld{s}}}).Routes(mux)
	_, token, err := s.Airline.Take("BA", "the holder")
	if err != nil {
		t.Fatal(err)
	}
	act := func(body map[string]any) (int, map[string]any) {
		t.Helper()
		var buf bytes.Buffer
		json.NewEncoder(&buf).Encode(body) //nolint:errcheck
		req := httptest.NewRequest("POST", "/carrier/BA/act", &buf)
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out
	}
	again := map[string]any{"kind": "reaccommodate", "policy": "any", "flight": "BA0100", "board": "XAA"}
	refusal := func(is, why string, can []any) map[string]any {
		said := "the group of passengers of BA0100 from XAA is " + is + " and cannot be moved: " + why + ". "
		if len(can) == 0 {
			said += "Nothing can be asked of it."
		} else {
			said += "It can: reaccommodate."
		}
		return map[string]any{"error": said, "refusal": map[string]any{"class": "coupon", "subject": "the group of passengers of BA0100 from XAA", "is": is, "asked": "be moved", "why": why, "can": can}}
	}
	// The flight flies: no passenger of it has the right to another flight.
	code, out := act(again)
	if want := refusal("on the flight", "the flight is not cancelled, and its delay as it is now, 0 minutes at departure and 0 at arrival, gives no right to the money back", []any{"reaccommodate"}); code != 409 || !reflect.DeepEqual(out, want) {
		t.Fatalf("the lever on a flight that flies answered %d %v\nwant 409 %v", code, out, want)
	}
	if code, out := act(map[string]any{"kind": "cancel", "flight": "BA0100", "board": "XAA", "reason": "aircraft unserviceable"}); code != 200 {
		t.Fatalf("the cancel answered %d %v", code, out)
	}
	if r := passOver(t, ba, dead, 1); r.Seats != 12 || r.Moved != 7 || r.Left != 5 {
		t.Fatalf("after the first pass the flight has %d seats, %d moved and %d left, want 12, 7 and 5", r.Seats, r.Moved, r.Left)
	}
	// The 5 who are left go to LH: 1 booking, 1 move.
	code, out = act(again)
	date := strings.ToUpper(s.BookingDate.Format("02Jan"))
	want := map[string]any{"ok": "done",
		"result": `5 passengers of BA100 XAA-XBB in 1 bookings have another flight under the policy "any" (5 other airline, 5 own connection, 2 own flight); 0 are still left. Read reaccommodation for each booking`,
		"moves":  []any{map[string]any{"class": "coupon", "subject": "booking PAX003 of BA0100 from XAA", "was": "left", "on": "be moved", "is": "moved", "what": "5 passengers, other airline: LH0902 XAA-XBB " + date + " 1010"}}}
	if code != 200 || !reflect.DeepEqual(out, want) {
		t.Fatalf("the lever with the policy any answered %d %v\nwant 200 %v", code, out, want)
	}
	if r := passOver(t, ba, dead, 2); r.Left != 0 || r.ByKind[kindOther] != 5 {
		t.Errorf("after the lever the flight has %d left and %d on another airline, want 0 and 5", r.Left, r.ByKind[kindOther])
	}
	// Nobody is left: the machine refuses, and nothing can be asked.
	code, out = act(again)
	if want := refusal("moved", "nobody is left on the flight: 12 of the 12 passengers of our own book have another flight, and 0 have the money back", []any{}); code != 409 || !reflect.DeepEqual(out, want) {
		t.Errorf("the lever a second time answered %d %v\nwant 409 %v", code, out, want)
	}
	// With no flight the lever sets a value: done, with the policy before
	// and after, and no move.
	code, out = act(map[string]any{"kind": "reaccommodate", "policy": "own"})
	if want := map[string]any{"ok": "done", "result": `the passengers of a cancelled flight now go under the policy "own"`, "was": "partners", "is": "own"}; code != 200 || !reflect.DeepEqual(out, want) {
		t.Errorf("the policy alone answered %d %v\nwant 200 %v", code, out, want)
	}
}

// bootedRoute is the seats' server of a booted world with the route that
// adds an event, and the holder of 1 carrier's seat. The answer of post
// is the status and the body.
func bootedRoute(t *testing.T, s *Sim, code string) func(path string, body map[string]any) (int, map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	(&airline.Server{Reg: s.Airline, World: s.lobby}).Routes(mux)
	mux.HandleFunc("POST /noc/inject", s.serveInject)
	_, token, err := s.Airline.Take(code, "the holder")
	if err != nil {
		t.Fatal(err)
	}
	return func(path string, body map[string]any) (int, map[string]any) {
		t.Helper()
		var buf bytes.Buffer
		json.NewEncoder(&buf).Encode(body) //nolint:errcheck
		req := httptest.NewRequest("POST", path, &buf)
		req.Header.Set("X-Seat-Token", token)
		req.Header.Set(secretHeader, s.linkSecret)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out
	}
}

// queueOf is a world of 1 carrier, 2 airports and 48 flights in 1 country:
// LH has an arrival at HUB each 10 minutes from 0800 to 1550, each 75
// minutes from OUT. LH0500 to LH0511 land from 1400. In the United States
// the 2 airports are inside the contiguous states, where a program of the
// command centre takes the departures.
func queueOf(country string) *world.Manifest {
	m := &world.Manifest{Airports: []world.Airport{{IATA: "HUB", ICAO: "XHUB", Country: country, Lat: 50, Lon: 8}, {IATA: "OUT", ICAO: "XOUT", Country: country, Lat: 48, Lon: 11}},
		Carriers: []world.Carrier{{Designator: "LH", ICAO: "DLH", Hub: "HUB"}}}
	if country == "United States" {
		m.Airports[0].Lat, m.Airports[0].Lon = 41, -88
		m.Airports[1].Lat, m.Airports[1].Lon = 39, -85
	}
	arrival := func(number, arr int) {
		m.Flights = append(m.Flights, world.Flight{Carrier: "LH", Number: fmt.Sprintf("%04d", number), From: "OUT", To: "HUB", DepMin: arr - 75, ArrMin: arr, BlockMin: 75, KM: 400, Seats: 100})
	}
	for i := 0; i < 36; i++ {
		arrival(100+i, 8*60+i*10)
	}
	for i := 0; i < 12; i++ {
		arrival(500+i, 14*60+i*10)
	}
	return m
}

// A ready message for a flight in a program of the command centre of the
// United States is refused by the machine of the slot: the slot is held,
// and the condition of the move does not hold, because a program takes no
// such message. The world is the queue of 48 flights in the United States,
// booted. Weather halves the rate of HUB from 1400 to 1600, and the
// command centre issues a ground delay program: LH0511 has a slot of it.
// Until 1 January 2027 the answer was an error in plain words with the
// status 400.
func TestAReadyMessageInAProgramIsRefusedByTheSlot(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, err := Boot(ctx, queueOf("United States"), Options{GDSCount: 1, NoCrew: true, Still: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	s.clock.Sync(time.Now(), 360, 0)
	post := bootedRoute(t, s, "LH")
	if code, out := post("/noc/inject", map[string]any{"kind": "weather", "airport": "HUB", "start": 840, "duration": 120, "factor": 0.5}); code != 200 {
		t.Fatalf("the weather at HUB: %d %v", code, out)
	}
	var f world.Flight
	for _, g := range s.flying("LH") {
		if g.Number == "0511" {
			f = g
		}
	}
	fate := s.fateOf(f)
	if fate.Program != "gdp" || fate.CTOT <= 0 || fate.Regulation == "" {
		t.Fatalf("LH0511 is in the program %q %q with the controlled time %d, want a ground delay program", fate.Program, fate.Regulation, fate.CTOT)
	}
	subject := "the slot of LH0511 from OUT in " + fate.Regulation
	why := "it is in the ground delay program " + fate.Regulation + " of the command centre of the United States, which takes no REA: its time improves by compression, by subs or by moveup"
	want := map[string]any{"error": subject + " is held and cannot be improved: " + why + ". It can: subs, ready.",
		"refusal": map[string]any{"class": "slot", "subject": subject, "is": "held", "asked": "be improved", "why": why, "can": []any{"subs", "ready"}}}
	if code, out := post("/carrier/LH/act", map[string]any{"kind": "ready", "flight": "LH0511", "board": "OUT"}); code != 409 || !reflect.DeepEqual(out, want) {
		t.Errorf("LH0511 ready in a program answered %d %v\nwant 409 %v", code, out, want)
	}
	if now := s.fateOf(f); now.CTOT != fate.CTOT {
		t.Errorf("the refused message moved the controlled time from %d to %d", fate.CTOT, now.CTOT)
	}
	// The view of the departure for revenue management, which the tool
	// rm_flight reads, has the fares of a child and an infant. The 2
	// airports are in the United States: a child pays the adult's fare, an
	// infant on a lap pays nothing, and an infant in a seat pays the
	// adult's fare.
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/carrier/LH/rm/flight?flight=LH0511&board=OUT", nil))
	var dep struct {
		Kinds map[string]any `json:"kinds"`
	}
	json.Unmarshal(rec.Body.Bytes(), &dep) //nolint:errcheck
	if wantKinds := map[string]any{"market": "United States", "child": 1.0, "lap_infant": 0.0, "seat_infant": 1.0}; rec.Code != 200 || !reflect.DeepEqual(dep.Kinds, wantKinds) {
		t.Errorf("the departure of a flight inside the United States has the fares %v (%d), want %v", dep.Kinds, rec.Code, wantKinds)
	}
}

// whyNoCrew holds the why of a crew member's refusal to its 4 forms. The
// roster's count of the reserves adds up: "of 13, 8 sick, 3 called out, 2
// on a day off" is 13 reserves, and none is free.
var (
	noFigures  = regexp.MustCompile(`\b\d+\b`)
	noReserve  = regexp.MustCompile(`^no reserve (captain|first officer|flight attendant) of [A-Z]{3} is free for the duty: of (\d+), (\d+) sick, (\d+) called out, (\d+) on a day off(?:, (\d+) over a limit of the duty \(.+\))?$`)
	noRideForm = regexp.MustCompile(`^(?:[A-Z0-9]{2} flies no leg from a crew base \([A-Z, ]+\) to [A-Z]{3}, and a reserve crew rides a flight of the carrier|each of the \d+ legs of [A-Z0-9]{2} from a crew base to [A-Z]{3} is cancelled or leaves before \d{4}: a reserve crew reports 60 minutes before its ride)$`)
)

func whyNoCrew(why string) bool {
	if m := noReserve.FindStringSubmatch(why); m != nil {
		sum := 0
		for _, x := range m[3:] {
			n, _ := strconv.Atoi(x)
			sum += n
		}
		of, _ := strconv.Atoi(m[2])
		return sum == of
	}
	return noRideForm.MatchString(why) || strings.HasPrefix(why, "the standby crew cannot fly it either: ") || regexp.MustCompile(`^[A-Z]{3} has no reserve `).MatchString(why)
}

// noSlot is the answer of the ready lever for a flight that no regulation
// and no program holds: the refusal of the slot's machine for a slot that
// is open. Until 1 January 2027 it was "LH0511 holds no slot", with the
// status 400.
func noSlot(flight string) map[string]any {
	why := "no regulation and no program holds the flight: it has no controlled time"
	return map[string]any{"error": "the slot of " + flight + " is open and cannot be improved: " + why + ". Nothing can be asked of it.",
		"refusal": map[string]any{"class": "slot", "subject": "the slot of " + flight, "is": "open", "asked": "be improved", "why": why, "can": []any{}}}
}

// The 3 outcomes of the ready lever through the seat's route, on a booted
// world of 1 carrier, 2 airports and 48 flights: the queue of the plan's
// own tests of a slot. LH has an arrival at HUB each 10 minutes from 0800,
// 6 an hour, each 75 minutes from OUT. LH0500 to LH0511 land from 1400.
//
// Weather halves the rate of HUB from 1400 to 1600: 3 arrivals an hour, a
// slot each 20 minutes. LH0500 has the slot of 1400 and no wait. LH0501
// lands at 1410 and has the slot of 1420: 10 minutes. Each flight behind
// waits 10 minutes more, and LH0511 waits 110.
//
// At 0600 LH0511 reports ready. No slot before its own is free: the
// message is sent, and the answer is the refusal of the machine of the
// slot, with the controlled time that stays, 1636.
//
// At 1256 LH0501 is cancelled, and its slot of 1420 is free. LH0502 leaves
// at 1325 with its wait of 20 minutes: that is less than 30 minutes away,
// so the cancellation does not move it. It reports ready. A ready flight
// needs 5 minutes, and 1420 is the time at which it lands with no wait:
// it has the slot of 1420, it is no longer held, and it leaves at 1305.
// The answer is done with the move of the slot, which is given back. Each
// flight behind then moves up 1 slot: LH0504 has the slot of 1500 and a
// wait of 20 minutes, and LH0505 the slot of 1520 and a wait of 30: it
// leaves at 1405, and its controlled time, 11 minutes of taxi later, is
// 1416.
//
// At 1336 LH0504 is cancelled, and the slot of 1500 is free. LH0505
// leaves in 29 minutes and reports ready. It lands at 1450 with no wait,
// and the first slot that it can have is the one of 1500: its wait is 10
// minutes and not 30, it leaves at 1345, and its controlled time is 1356.
// The answer is done with the move of the slot, which is improved and
// still held. The same lever again is refused: no time before 1356 is
// free.
func TestTheReadyLeverThroughTheRouteHasThreeOutcomes(t *testing.T) {
	m := queueOf("Germany")
	ctx, cancel := testContext(t)
	defer cancel()
	// The world is still: it draws no weather and no delay of its own, so
	// the day holds on each date of the year and the test names no day.
	// Until 1 January 2027 the test named 31 January, a day with no weather
	// system over HUB, and put each flight on time by hand.
	s, err := Boot(ctx, m, Options{GDSCount: 1, NoCrew: true, Still: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	s.clock.Sync(time.Now(), 360, 0)
	post := bootedRoute(t, s, "LH")
	by := map[string]world.Flight{}
	for _, f := range s.flying("LH") {
		by[f.Number] = f
	}
	// Before the weather no regulation holds LH0511: its slot is open, and
	// an open slot has no move that a command asks.
	if code, out := post("/carrier/LH/act", map[string]any{"kind": "ready", "flight": "LH0511", "board": "OUT"}); code != 409 || !reflect.DeepEqual(out, noSlot("LH0511 from OUT")) {
		t.Fatalf("LH0511 ready with no slot answered %d %v\nwant 409 %v", code, out, noSlot("LH0511 from OUT"))
	}
	if code, out := post("/noc/inject", map[string]any{"kind": "weather", "airport": "HUB", "start": 840, "duration": 120, "factor": 0.5}); code != 200 {
		t.Fatalf("the weather at HUB: %d %v", code, out)
	}
	for i := 1; i < 12; i++ {
		if fate := s.fateOf(by[fmt.Sprintf("%04d", 500+i)]); fate.ATFM != 10*i || fate.Program != "" {
			t.Fatalf("LH05%02d waits %d minutes for its slot (program %q), want %d under the Network Manager", i, fate.ATFM, fate.Program, 10*i)
		}
	}
	reg := s.fateOf(by["0511"]).Regulation
	act := func(kind, number string) (int, map[string]any) {
		return post("/carrier/LH/act", map[string]any{"kind": kind, "flight": "LH" + number, "board": "OUT"})
	}
	refused := func(number, before string) map[string]any {
		subject, why := "the slot of LH"+number+" from OUT in "+reg, "the message was sent, and no time is free before "+before+" in "+reg
		return map[string]any{"error": subject + " is held and cannot be improved: " + why + ". It can: subs, ready.",
			"refusal": map[string]any{"class": "slot", "subject": subject, "is": "held", "asked": "be improved", "why": why, "can": []any{"subs", "ready"}}}
	}
	// No time is free: the refusal of the slot's machine.
	code, out := act("ready", "0511")
	if want := refused("0511", "1636"); code != 409 || !reflect.DeepEqual(out, want) {
		t.Fatalf("LH0511 ready at 0600 answered %d %v\nwant 409 %v", code, out, want)
	}
	if fate := s.fateOf(by["0511"]); fate.ATFM != 110 {
		t.Errorf("after the refusal LH0511 waits %d minutes, want 110", fate.ATFM)
	}
	// The slot is given back: the flight is no longer held.
	s.clock.Sync(time.Now(), 12*60+56, 0)
	if code, out := act("cancel", "0501"); code != 200 {
		t.Fatalf("the cancel of LH0501: %d %v", code, out)
	}
	if fate := s.fateOf(by["0502"]); fate.ATFM != 20 {
		t.Fatalf("the cancellation of LH0501 moved LH0502, which leaves in 29 minutes: it waits %d", fate.ATFM)
	}
	code, out = act("ready", "0502")
	want := map[string]any{"ok": "done", "result": "REA sent; SLC: the flight is no longer held", "was": "LH502 OUT-HUB scheduled, leaves 1325", "is": "LH502 OUT-HUB scheduled, leaves 1305",
		"moves": []any{map[string]any{"class": "slot", "subject": "the slot of LH0502 from OUT in " + reg, "was": "held", "on": "be given back", "is": "open", "what": "the flight is no longer held, and leaves at 1305"}}}
	if code != 200 || !reflect.DeepEqual(out, want) {
		t.Fatalf("LH0502 ready at 1256 answered %d %v\nwant 200 %v", code, out, want)
	}
	if a, b, c := s.fateOf(by["0502"]), s.fateOf(by["0504"]), s.fateOf(by["0505"]); a.ATFM != 0 || a.CTOT != 0 || b.ATFM != 20 || c.ATFM != 30 || hhmm(c.CTOT) != "1416" {
		t.Fatalf("after it LH0502 waits %d (CTOT %d), LH0504 waits %d and LH0505 waits %d with the controlled time %s, want 0, 0, 20, 30 and 1416", a.ATFM, a.CTOT, b.ATFM, c.ATFM, hhmm(c.CTOT))
	}
	// The slot is improved, and the flight is still held.
	s.clock.Sync(time.Now(), 13*60+36, 0)
	if code, out := act("cancel", "0504"); code != 200 {
		t.Fatalf("the cancel of LH0504: %d %v", code, out)
	}
	if fate := s.fateOf(by["0505"]); fate.ATFM != 30 {
		t.Fatalf("the cancellation of LH0504 moved LH0505, which leaves in 29 minutes: it waits %d", fate.ATFM)
	}
	code, out = act("ready", "0505")
	want = map[string]any{"ok": "done", "result": "REA sent; SRM: new CTOT 1356", "was": "LH505 OUT-HUB scheduled, leaves 1405", "is": "LH505 OUT-HUB scheduled, leaves 1345",
		"moves": []any{map[string]any{"class": "slot", "subject": "the slot of LH0505 from OUT in " + reg, "was": "held", "on": "be improved", "is": "held", "what": "the controlled time is 1356, and was 1416"}}}
	if code != 200 || !reflect.DeepEqual(out, want) {
		t.Fatalf("LH0505 ready at 1336 answered %d %v\nwant 200 %v", code, out, want)
	}
	if fate := s.fateOf(by["0505"]); fate.ATFM != 10 {
		t.Errorf("after it LH0505 waits %d minutes, want 10", fate.ATFM)
	}
	code, out = act("ready", "0505")
	if want := refused("0505", "1356"); code != 409 || !reflect.DeepEqual(out, want) {
		t.Errorf("LH0505 ready a second time answered %d %v\nwant 409 %v", code, out, want)
	}
}

// The reserves lever and the position lever through the seat's route, each
// with a move of a crew member. The world is the small world of these
// tests, booted: 4 carriers, 76 airports and 1,501 flights, with a roster
// for each carrier. The seat has the carrier with the most flights.
//
// The way to a flight with no crew is the sick-call event, which a seat
// or an operator adds to the day: at 0600, 1 member in 2 of those who have
// not reported calls in sick. The reserves on call take some duties. The
// plan expects to cancel each other flight, for crew.
//
// Such a flight that leaves an airport which is no crew base: the seat
// positions a reserve crew. The answer is done with 2 moves. A crew
// member goes from on reserve to on duty: it rides a flight from its base.
// The flight goes from uncovered to scheduled, and leaves no sooner than
// its schedule and no sooner than 30 minutes after the crew is in.
//
// Such a flight that leaves a crew base: the seat calls a standby crew.
// The answer is done with 2 moves: a crew member from on reserve to on
// duty, and the flight from uncovered to scheduled.
//
// The test takes the first flight of each kind that the lever moves. It
// does not name a flight: who is sick is by the date of the world.
func TestTheCrewLeversThroughTheRouteMoveACrewMember(t *testing.T) {
	s := bootWorld(t, Options{DecisionWindow: 5 * time.Minute})
	s.clock.Sync(time.Now(), 360, 0)
	cc := ""
	for code := range s.Tenants {
		if cc == "" || len(s.Flights[code]) > len(s.Flights[cc]) || (len(s.Flights[code]) == len(s.Flights[cc]) && code < cc) {
			cc = code
		}
	}
	post := bootedRoute(t, s, cc)
	if code, out := post("/noc/inject", map[string]any{"kind": "sickout", "carrier": cc, "rate": 0.5}); code != 200 {
		t.Fatalf("the sick-out of %s: %d %v", cc, code, out)
	}
	roster := s.Workforce.Roster(cc)
	timeIn := regexp.MustCompile(`is at [A-Z]{3} at (\d{4})$`)
	leaves := regexp.MustCompile(`leaves at (\d{4}) \(\+(\d+)\)$`)
	minute := func(hhmm string) int {
		n, _ := strconv.Atoi(hhmm)
		return n/100*60 + n%100
	}
	// The flight's machine refuses a crew lever for a flight that has its
	// crew: a scheduled flight has no move "be covered". It refuses the
	// reserves lever at an airport that is no crew base, with the way that
	// is open. It refuses a call that is too late: at 0600 the carrier has
	// announced the cancellation of each flight that leaves before 0800.
	var flies, away, soon *world.Flight
	for _, f := range s.flying(cc) {
		f, fate := f, s.fateOf(f)
		switch {
		case flies == nil && !fate.Cancelled && f.DepMin > 10*60:
			flies = &f
		case away == nil && fate.ForCrew() && !s.heard(f) && f.DepMin > 10*60 && !roster.IsBase(f.From):
			away = &f
		case soon == nil && fate.ForCrew() && !s.heard(f) && f.DepMin > 6*60 && f.DepMin <= 8*60 && roster.IsBase(f.From):
			soon = &f
		}
	}
	if flies == nil || away == nil {
		t.Fatalf("the world has no flight that flies after 1000, or no flight with no crew away from a base: %v %v", flies, away)
	}
	flightRefusal := func(f world.Flight, is, why string, can ...any) map[string]any {
		said := "flight " + flightSubject(f) + " is " + is + " and cannot be covered"
		r := map[string]any{"class": "flight", "subject": flightSubject(f), "is": is, "asked": "be covered", "can": can}
		if why != "" {
			said += ": " + why
			r["why"] = why
		}
		return map[string]any{"error": said + ". It can: " + strings.Join(strings.Fields(fmt.Sprint(can...)), ", ") + ".", "refusal": r}
	}
	scheduled := []any{"retime", "swap", "substitute", "wait N", "cancel"}
	uncovered := []any{"swap", "ferry", "position", "reserves", "retime", "reinstate", "cancel"}
	for _, kind := range []string{"reserves", "position"} {
		want := flightRefusal(*flies, "scheduled", "", scheduled...)
		want["error"] = "flight " + flightSubject(*flies) + " is scheduled and cannot be covered. It can: retime, swap, substitute, wait N, cancel."
		if code, out := post("/carrier/"+cc+"/act", map[string]any{"kind": kind, "flight": flies.Carrier + flies.Number, "board": flies.From}); code != 409 || !reflect.DeepEqual(out, want) {
			t.Errorf("%s for %s, which has its crew, answered %d %v\nwant 409 %v", kind, flightName(*flies), code, out, want)
		}
	}
	{
		why := away.From + " is no crew base of " + cc + ", and no reserve is on call there: a reserve crew of a base can ride to it (position)"
		want := flightRefusal(*away, "uncovered", why, uncovered...)
		want["error"] = "flight " + flightSubject(*away) + " is uncovered and cannot be covered: " + why + ". It can: swap, ferry, position, reserves, retime, reinstate, cancel."
		if code, out := post("/carrier/"+cc+"/act", map[string]any{"kind": "reserves", "flight": away.Carrier + away.Number, "board": away.From}); code != 409 || !reflect.DeepEqual(out, want) {
			t.Errorf("reserves for %s, away from a base, answered %d %v\nwant 409 %v", flightName(*away), code, out, want)
		}
	}
	if soon != nil {
		why := "it is too late: the carrier announces a cancellation 120 minutes before the flight, and that was at " + hhmm(soon.DepMin-120)
		want := flightRefusal(*soon, "uncovered", why, uncovered...)
		want["error"] = "flight " + flightSubject(*soon) + " is uncovered and cannot be covered: " + why + ". It can: swap, ferry, position, reserves, retime, reinstate, cancel."
		if code, out := post("/carrier/"+cc+"/act", map[string]any{"kind": "reserves", "flight": soon.Carrier + soon.Number, "board": soon.From}); code != 409 || !reflect.DeepEqual(out, want) {
			t.Errorf("reserves for %s, which leaves at %s, answered %d %v\nwant 409 %v", flightName(*soon), hhmm(soon.DepMin), code, out, want)
		}
	} else {
		t.Log("no flight with no crew leaves a base before 0800 on this date: the refusal of a call that is too late was not asked")
	}
	reasons := map[string]int{}
	defer func() {
		for why, n := range reasons {
			t.Logf("refused %d: %s", n, why)
		}
	}()
	// try asks a lever for each flight with no crew until 1 call moves a
	// crew member.
	var try func(kind string) (tried int, found bool)
	try = func(kind string) (tried int, found bool) {
		for _, f := range s.flying(cc) {
			fate := s.fateOf(f)
			if !fate.ForCrew() || s.heard(f) || f.DepMin <= 10*60 || roster.IsBase(f.From) != (kind == "reserves") {
				continue
			}
			tried++
			code, out := post("/carrier/"+cc+"/act", map[string]any{"kind": kind, "flight": f.Carrier + f.Number, "board": f.From})
			if code != 200 {
				// No reserve can take this duty, or no flight goes there in
				// time: the answer is the refusal of the crew member's
				// machine, and the next flight is tried.
				r, _ := out["refusal"].(map[string]any)
				crew := map[string]string{"position": "a reserve crew of ", "reserves": "a reserve crew at " + f.From}[kind]
				if why, _ := r["why"].(string); code != 409 || r["class"] != "crew member" || r["is"] != "on reserve" || r["asked"] != "be called out" || why == "" ||
					!reflect.DeepEqual(r["can"], []any{"reserves", "position"}) || !strings.HasPrefix(fmt.Sprint(r["subject"]), crew) || !strings.HasSuffix(fmt.Sprint(r["subject"]), " for "+flightSubject(f)) {
					t.Errorf("%s for %s answered %d %v\nwant 409 with the refusal of a crew member on reserve that is asked to be called out, with why and the commands reserves and position", kind, flightName(f), code, out)
				} else if !whyNoCrew(why) {
					t.Errorf("%s for %s is refused with %q: want the count of the reserves, which adds up, or the legs from a base, or the standby crew", kind, flightName(f), why)
				} else {
					reasons[kind+": "+noFigures.ReplaceAllString(why, "N")]++
				}
				continue
			}
			found = true
			now := s.fateOf(f)
			moves, _ := out["moves"].([]any)
			if out["ok"] != "done" || len(moves) != 2 || now.Cancelled {
				t.Fatalf("%s for %s answered %v, and the flight is %+v: want done with 2 moves and a flight that flies", kind, flightName(f), out, now)
			}
			member, _ := moves[0].(map[string]any)
			flight, _ := moves[1].(map[string]any)
			subject := flightSubject(f)
			wantFlight := map[string]any{"class": "flight", "subject": subject, "was": "uncovered", "on": "be covered", "is": "scheduled", "what": flight["what"]}
			if !reflect.DeepEqual(flight, wantFlight) {
				t.Errorf("%s: the move of the flight is %v, want %v", kind, flight, wantFlight)
			}
			if member["class"] != "crew member" || member["was"] != "on reserve" || member["on"] != "be called out" || member["is"] != "on duty" {
				t.Errorf("%s: the move of the crew member is %v, want from on reserve to on duty by a call", kind, member)
			}
			if kind == "reserves" {
				result := "standby crew called: " + flightName(f)[:len(f.Carrier)] + strings.TrimLeft(f.Number, "0") + " departs " + hhmm(f.DepMin+now.DepDelay)
				if out["result"] != result || member["subject"] != "a reserve crew at "+f.From+" for "+subject || member["what"] != result || flight["what"] != result {
					t.Errorf("reserves for %s answered %v, want the result %q in the 2 moves", flightName(f), out, result)
				}
				break
			}
			in := timeIn.FindStringSubmatch(fmt.Sprint(member["what"]))
			out2 := leaves.FindStringSubmatch(fmt.Sprint(flight["what"]))
			if in == nil || out2 == nil || !strings.HasPrefix(fmt.Sprint(member["subject"]), "a reserve crew of ") || !strings.HasSuffix(fmt.Sprint(member["subject"]), " for "+subject) {
				t.Fatalf("position for %s: the moves are %v and %v", flightName(f), member, flight)
			}
			at, off := minute(in[1]), minute(out2[1])
			if delay, _ := strconv.Atoi(out2[2]); off != f.DepMin+now.DepDelay || delay != now.DepDelay || off < f.DepMin || off < at+dayplan.PositionConnect {
				t.Errorf("position for %s: the crew is in at %s and the flight leaves at %s (+%s); the plan has %s (+%d), and the flight leaves no sooner than its schedule %s and 30 minutes after the crew",
					flightName(f), in[1], out2[1], out2[2], hhmm(f.DepMin+now.DepDelay), now.DepDelay, hhmm(f.DepMin))
			}
			break
		}
		return tried, found
	}
	for _, kind := range []string{"reserves", "position"} {
		tried, found := try(kind)
		if !found && kind == "position" {
			// A crew member is where the member's day before ended, and a
			// reserve answers only at the member's own base (1 January
			// 2027). After a sick-out of half of the members the reserves
			// of a base can all be sick or called out. The carrier then has
			// 2 standby crews come in at each crew base, and the lever is
			// asked again.
			for _, base := range roster.Bases {
				s.Workforce.AddStandby(cc, base, 2)
			}
			more, again := try(kind)
			tried, found = tried+more, again
		}
		if !found {
			t.Errorf("the lever %s moved no crew member: %d flights with no crew were tried", kind, tried)
		}
	}
}

// A broken law is on the page of the operations centre with its words,
// and the view that the page and the noc tool read has the same words.
// The world is the booted world of 2 carriers and 14 flights.
//
// BA0102 leaves XAA at 1200 and lands at 1340. At 0600 the seat gives it
// 60 minutes: the carrier tells departure control and distribution 1300
// and 1440, and no law is broken. Then the plan moves the flight by 90
// minutes with no command, as a late aircraft does: it leaves at 1330 and
// lands at 1510. Until the carrier tells the 2 parties, each holds 1300
// for a flight that leaves at 1330: law N1 has 2 breaches in 1 flight, and
// the first is of departure control. No flight is cancelled, so C1 was
// held against no flight.
//
// The view has the 2 laws. The page's script gives 1 line, for N1, with
// the count of the breaches, the count of the flights that were held, the
// words of the law, and the first breach.
func TestABrokenLawIsOnTheOperationsCentreWithItsWords(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	s.clock.Sync(time.Now(), 360, 0)
	f := by["BA0102"]
	post := bootedRoute(t, s, "BA")
	if code, out := post("/carrier/BA/act", map[string]any{"kind": "retime", "flight": "BA0102", "board": "XAA", "minutes": 60}); code != 200 {
		t.Fatalf("the retime of BA0102: %d %v", code, out)
	}
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	get := func(path string) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 {
			t.Fatalf("GET %s: %d", path, rec.Code)
		}
		return rec.Body.Bytes()
	}
	view := func() []any {
		t.Helper()
		var v struct {
			Laws []any `json:"laws"`
		}
		json.Unmarshal(get("/carrier/BA/noc"), &v) //nolint:errcheck
		return v.Laws
	}
	c1 := map[string]any{"law": "C1", "about": "the passengers of a cancelled flight are on the flight, moved, left or refunded, and the counts add up", "checked": 0.0, "breaches": 0.0}
	about := "each party that was told a time of a flight holds the time that the day's plan has, and each party of the carrier knows of a cancellation"
	// The view has each law of the carrier's things: C1 and N1, and then
	// the 7 laws of the picture of the day, L1 to L7. No law of the
	// picture is broken in this world.
	picture := func(all []any) {
		t.Helper()
		if len(all) != 9 {
			t.Fatalf("the view has %d laws, want 9: C1, N1 and L1 to L7", len(all))
		}
		for i, x := range all[2:] {
			if l, _ := x.(map[string]any); l["law"] != fmt.Sprintf("L%d", i+1) || l["breaches"] != 0.0 || l["about"] == "" {
				t.Errorf("law %d of the view is %v, want L%d with no breach", i+3, l, i+1)
			}
		}
	}
	if got, want := view(), []any{c1, map[string]any{"law": "N1", "about": about, "checked": 1.0, "breaches": 0.0}}; !reflect.DeepEqual(got[:min(2, len(got))], want) {
		t.Fatalf("with each party at 1300 the view has the laws\n%v\nwant first\n%v", got, want)
	} else {
		picture(got)
	}
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.LateAircraft = 90, 90, 90 })
	first := "departure control has the departure at 1300 and the arrival at 1440, and the flight leaves at 1330 and lands at 1510"
	// The 2 breaches are of 1 flight: the 2 parties of the carrier, and
	// the view has the words of each.
	second := "distribution has the departure at 1300 and the arrival at 1440, and the flight leaves at 1330 and lands at 1510"
	broken := []any{c1, map[string]any{"law": "N1", "about": about, "checked": 1.0, "breaches": 2.0,
		"first":  map[string]any{"law": "N1", "subject": "BA0102 from XAA", "text": first},
		"firsts": []any{map[string]any{"law": "N1", "subject": "BA0102 from XAA", "text": first}, map[string]any{"law": "N1", "subject": "BA0102 from XAA", "text": second}}}}
	got := view()
	if !reflect.DeepEqual(got[:min(2, len(got))], broken) {
		t.Fatalf("with the plan at 1330 and the parties at 1300 the view has the laws\n%v\nwant first\n%v", got, broken)
	}
	picture(got)
	// The page: its script on the laws of the view.
	page := string(get("/noc/BA"))
	if !strings.Contains(page, `<div id="laws"></div>`) || !strings.Contains(page, `lawLines($("laws"), v.laws)`) {
		t.Errorf("the page of the operations centre has no place for a broken law, or does not fill it from the view")
	}
	script := regexp.MustCompile(`(?ms)^function lawText\(l\).*?^function lawTexts\(laws\)[^\n]*$`).FindString(page)
	if script == "" {
		t.Fatal("the page has no script for the words of a broken law")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	raw, _ := json.Marshal(got)
	file := filepath.Join(t.TempDir(), "laws.js")
	if err := os.WriteFile(file, []byte(script+"\nconsole.log(lawTexts("+string(raw)+").join(\"\\n\")); console.log("+string(raw)+".slice(0,2).map(lawTile).join(\"\\n\")); console.log("+string(raw)+".slice(0,2).map(l=>lawRow(l).join(\" | \")).join(\"\\n\")); console.log(lawRow({law:\"L4\",about:\"a crew member is in 1 place\",checked:0,breaches:0,not_held:40,why_not_held:\"a recorded day\"}).join(\" | \"));\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, file).CombinedOutput()
	if err != nil {
		t.Fatalf("the script of the laws does not run: %v\n%s", err, out)
	}
	if want := "law N1 is broken: 2 breaches. The world held 1 thing against it. The law: " + about + ". The first breach: BA0102 from XAA: " + first + ".\n" +
		"law C1: breaches (0 things held against it)\nlaw N1: breaches (1 thing held against it)\n" +
		"C1 | " + fmt.Sprint(c1["about"]) + " | 0 | 0 | 0 | \n" +
		"N1 | " + about + " | 1 | 2 | 0 | BA0102 from XAA: " + first + " · BA0102 from XAA: " + second + "\n" +
		// A law that a recorded day is not held to says so in its row.
		"L4 | a crew member is in 1 place | 0 | 0 | 40 | not held: a recorded day\n"; string(out) != want {
		t.Errorf("the page shows\n%s\nwant\n%s", out, want)
	}
}

// dividerWorld is a world of 1 carrier, 2 airports and 2 flights, with the
// layouts of each carrier. BA0100 is an Airbus A319 of British Airways: a
// row has 6 seats, 4 of a row are sold in front of the movable divider,
// and the aircraft has 143 seats with no row in front. The sale starts
// with the divider behind row 2: 8 seats of business and 131 of the main
// cabin. BA0300 is a wide-body, which has no divider.
func dividerWorld(t *testing.T) *world.Manifest {
	t.Helper()
	wide, ok := cabins.At("BA", "77W")
	if !ok || wide.Divider != nil {
		t.Fatalf("the Boeing 777-300ER of British Airways has the layout %+v (%v), want a layout with no divider", wide, ok)
	}
	airport := func(iata string, lon float64) world.Airport {
		return world.Airport{IATA: iata, ICAO: "X" + iata, Name: iata, City: iata, Country: "Testland", Lat: 50, Lon: lon, TZ: "UTC"}
	}
	return &world.Manifest{Layouts: world.LayoutsByCarrier,
		Airports: []world.Airport{airport("XAA", 0), airport("XBB", 7)},
		Carriers: []world.Carrier{{Designator: "BA", Name: "BA Airways", Country: "Testland", ICAO: "BAX", Hub: "XAA", TTYAddress: "XAARMBA", Format: "typeb", Transport: "tcp"}},
		Flights: []world.Flight{
			{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700, BlockMin: 100, KM: 500, Equipment: "319", Seats: 139, Cabins: "C8Y131"},
			{Carrier: "BA", Number: "0300", From: "XAA", To: "XBB", DepMin: 900, ArrMin: 1000, BlockMin: 100, KM: 500, Equipment: "77W", Seats: wide.Total(), Cabins: wide.Version()},
		}}
}

// The lever divider through the seat's route, with each figure by hand.
// The world is dividerWorld, booted and still. At 0600 BA0100 has its
// divider behind row 2: 8 seats of business and 131 of the main cabin. 8
// seats of business are sold.
//
// Behind row 4 the cabins have 16 and 143 - 24 = 119 seats: the answer is
// done with 2 moves, 1 of each cabin, and the bookings stay. Behind row 2
// again: done with 2 moves, because 8 seats hold the 8 that are sold.
// Behind row 1 the cabin in front has 4 seats for 8 that are sold: the
// machine of the cabin refuses. It refuses row 11, which the layout does
// not have, and row 2 a second time, which changes nothing.
//
// Then 84 seats of the main cabin are sold. Behind row 10 the main cabin
// has 143 - 60 = 83 seats: refused. Behind row 9 it has 89, and business
// has 36: done. The view of the departure and the list of the flights
// then have 36 and 89 seats, with 8 and 84 sold. BA0300 has no divider:
// refused.
func TestTheDividerLeverThroughTheRoute(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, err := Boot(ctx, dividerWorld(t), Options{GDSCount: 1, NoCrew: true, Still: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	s.clock.Sync(time.Now(), 360, 0)
	post := bootedRoute(t, s, "BA")
	var f world.Flight
	for _, g := range s.flying("BA") {
		if g.Number == "0100" {
			f = g
		}
	}
	book := func(class string, n int) {
		t.Helper()
		var locators []string
		for i := 0; i < n; i++ {
			res, err := s.Book(ctx, f, class, 0, fmt.Sprintf("%s%03d", map[string]string{"J": "FRONT", "Y": "MAIN"}[class], i))
			if err != nil {
				t.Fatalf("booking %d in %s: %v", i+1, class, err)
			}
			locators = append(locators, res.PNR.RecordLocator)
		}
		settleAll(t, s, locators)
	}
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	view := func() (divider map[string]any, cabinSeats, cabinSold map[string]float64, layout string) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/carrier/BA/rm/flight?flight=BA0100&board=XAA", nil))
		var dep struct {
			Divider map[string]any `json:"divider"`
			Cabins  []struct {
				Cabin   string  `json:"cabin"`
				Seats   float64 `json:"seats"`
				Sold    float64 `json:"sold"`
				State   string  `json:"state"`
				Most    float64 `json:"most"`
				InBooks float64 `json:"in_books"`
			} `json:"cabins"`
		}
		json.Unmarshal(rec.Body.Bytes(), &dep) //nolint:errcheck
		cabinSeats, cabinSold = map[string]float64{}, map[string]float64{}
		for _, c := range dep.Cabins {
			cabinSeats[c.Cabin], cabinSold[c.Cabin] = c.Seats, c.Sold
			// The figures of the cabin's machine: the cabin is on sale, the
			// bookings of the book hold the seats that the count has as
			// sold, and the cabin was authorised for its bookings when it
			// sold them.
			if c.State != "on sale" || c.InBooks != c.Sold || c.Most < c.Sold {
				t.Fatalf("cabin %s is %q with %v seats in the books, %v sold and %v at the most: want on sale, the same seats in the books as sold, and a most that is not under them", c.Cabin, c.State, c.InBooks, c.Sold, c.Most)
			}
		}
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/carrier/BA/state", nil))
		var st struct {
			Flights []struct {
				Flight string `json:"flight"`
				Cabins string `json:"cabins"`
			} `json:"flights"`
		}
		json.Unmarshal(rec.Body.Bytes(), &st) //nolint:errcheck
		for _, x := range st.Flights {
			if x.Flight == "BA0100" {
				layout = x.Cabins
			}
		}
		return dep.Divider, cabinSeats, cabinSold, layout
	}
	dividerIs := func(row, c, y, soldC, soldY float64) {
		t.Helper()
		want := map[string]any{"row": row, "most": 10.0, "front": "C", "behind": "Y", "sold_of_a_row": 4.0, "row_seats": 6.0,
			"seats": map[string]any{"C": c, "Y": y}, "sold": map[string]any{"C": soldC, "Y": soldY}}
		got, seats, sold, layout := view()
		if !reflect.DeepEqual(got, want) || seats["C"] != c || seats["Y"] != y || sold["C"] != soldC || sold["Y"] != soldY || layout != fmt.Sprintf("C%.0fY%.0f", c, y) {
			t.Fatalf("the departure has the divider %v, the seats %v, the bookings %v and the layout %q\nwant %v, with the same seats and bookings in its cabins and in the list of the flights", got, seats, sold, layout, want)
		}
	}
	move := func(flight string, row int) (int, map[string]any) {
		return post("/carrier/BA/act", map[string]any{"kind": "divider", "flight": flight, "board": "XAA", "row": row})
	}
	done := func(row, was int, c, y, cWas, yWas, soldC, soldY int) {
		t.Helper()
		code, out := move("BA0100", row)
		result := fmt.Sprintf("the divider of BA100 stands behind row %d, and stood behind row %d: cabin C has %d seats and cabin Y has %d, for the day. The bookings stay: %d in cabin C and %d in cabin Y", row, was, c, y, soldC, soldY)
		cabin := func(name string, seats, before, sold int) map[string]any {
			return map[string]any{"class": "cabin", "subject": "BA0100 from XAA, cabin " + name, "was": "on sale", "on": "move the divider", "is": "on sale",
				"what": fmt.Sprintf("it has %d seats with the divider behind row %d, and had %d with it behind row %d; %d are sold", seats, row, before, was, sold)}
		}
		if moves := []any{cabin("C", c, cWas, soldC), cabin("Y", y, yWas, soldY)}; code != 200 || out["ok"] != "done" || out["result"] != result || !reflect.DeepEqual(out["moves"], moves) {
			t.Fatalf("the divider behind row %d answered %d %v\nwant done with the result %q and the moves %v", row, code, out, result, moves)
		}
		dividerIs(float64(row), float64(c), float64(y), float64(soldC), float64(soldY))
	}
	refused := func(flight string, row int, why string) {
		t.Helper()
		subject := flight + " from XAA, cabin C"
		want := map[string]any{"error": "cabin " + subject + " is on sale and cannot move the divider: " + why + ". It can: capacity, authorize, class, divider, lift.",
			"refusal": map[string]any{"class": "cabin", "subject": subject, "is": "on sale", "asked": "move the divider", "why": why, "can": []any{"capacity", "authorize", "class", "divider", "lift"}}}
		if code, out := move(flight, row); code != 409 || !reflect.DeepEqual(out, want) {
			t.Errorf("the divider of %s behind row %d answered %d %v\nwant 409 %v", flight, row, code, out, want)
		}
	}
	book("J", 8)
	dividerIs(2, 8, 131, 8, 0)
	done(4, 2, 16, 119, 8, 131, 8, 0)
	done(2, 4, 8, 131, 16, 119, 8, 0)
	refused("BA0100", 1, "8 seats are sold in front of the divider, and 1 row has 4 at the most: 4 of a row of 6")
	refused("BA0100", 11, "row 11 is outside the layout: the divider stands behind 0 to 10 rows")
	refused("BA0100", 2, "the divider stands behind row 2 already")
	dividerIs(2, 8, 131, 8, 0)
	book("Y", 84)
	refused("BA0100", 10, "84 seats are sold in cabin Y, and it has 83 seats with the divider behind row 10")
	done(9, 2, 36, 89, 8, 131, 8, 84)
	refused("BA0300", 2, "the aircraft has no movable divider: each of its cabins has its own seats")
	// A call with no row is an error of the arguments, and moves nothing.
	if code, out := post("/carrier/BA/act", map[string]any{"kind": "divider", "flight": "BA0100", "board": "XAA"}); code != 400 || out["refusal"] != nil {
		t.Errorf("the divider lever with no row answered %d %v, want 400", code, out)
	}
	dividerIs(9, 36, 89, 8, 84)
	// The airport has the same cabins. The name list of BA0100 goes out
	// with the divider behind row 9, and the departure control opens the
	// flight with the type of that place: "319/9", with 36 + 89 = 125
	// seats. Then the divider goes behind row 8: 32 and 143 - 48 = 95
	// seats. The airport takes the type "319/8", with 127 seats.
	ba := s.Tenants["BA"]
	if err := ba.SendPNL(ctx, f, s.BookingDate); err != nil {
		t.Fatal(err)
	}
	key := dcs.Key{Flight: "BA0100", Date: strings.ToUpper(s.BookingDate.Format("02Jan")), Board: "XAA"}
	airport := func(typ string, seats int) {
		t.Helper()
		var last string
		for end := time.Now().Add(worldWait); time.Now().Before(end); time.Sleep(25 * time.Millisecond) {
			fl, err := ba.DCS.Flight(key)
			if err != nil {
				last = err.Error()
				continue
			}
			if last = fmt.Sprintf("the type %q with %d seats (%s) and %d passengers", fl.Equipment, fl.Cabin.Seats(), fl.Version, len(fl.Passengers)); fl.Equipment == typ && fl.Cabin.Seats() == seats && len(fl.Passengers) == 92 {
				return
			}
		}
		t.Fatalf("the airport has %s for BA0100, want the type %q with %d seats and the 92 passengers", last, typ, seats)
	}
	airport("319/9", 125)
	done(8, 9, 32, 95, 36, 89, 8, 84)
	airport("319/8", 127)
}

// The time of 1 flight as each party holds it, at the seat's route. The
// world is the booted world of 2 carriers and 14 flights. BA0102 leaves
// XAA at 1200 and lands at 1340.
//
// Before a telling the view has no party: the carrier told no time, and
// each party holds the schedule. The seat gives the flight 60 minutes:
// the carrier tells departure control and distribution 1300 and 1440,
// and each agrees with the plan. Then the plan moves the flight by 90
// minutes with no command: it leaves at 1330 and lands at 1510, the 2
// parties hold 1300 and 1440, and neither agrees. That is the state that
// law N1 has as 2 breaches.
func TestTheTimesThatEachPartyHoldsForAFlight(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	s.clock.Sync(time.Now(), 360, 0)
	post := bootedRoute(t, s, "BA")
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	times := func() map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/carrier/BA/times?flight=BA0102&board=XAA", nil))
		var v map[string]any
		if json.Unmarshal(rec.Body.Bytes(), &v); rec.Code != 200 {
			t.Fatalf("GET the times of BA0102: %d %s", rec.Code, rec.Body.String())
		}
		return v
	}
	base := func(leaves, lands string, told bool) map[string]any {
		return map[string]any{"flight": "BA0102", "from": "XAA", "to": "XBB", "std": "1200", "sta": "1340", "leaves": leaves, "lands": lands, "told": told}
	}
	want := base("1200", "1340", false)
	want["parties"], want["note"] = []any{}, "the carrier told no time of the flight today: each party holds the schedule"
	if got := times(); !reflect.DeepEqual(got, want) {
		t.Fatalf("before a telling the view is\n%v\nwant\n%v", got, want)
	}
	if code, out := post("/carrier/BA/act", map[string]any{"kind": "retime", "flight": "BA0102", "board": "XAA", "minutes": 60}); code != 200 {
		t.Fatalf("the retime of BA0102: %d %v", code, out)
	}
	party := func(name string, agrees bool) map[string]any {
		return map[string]any{"party": name, "holds": "holds a new time", "dep": "1300", "arr": "1440", "agrees": agrees}
	}
	want = base("1300", "1440", true)
	want["parties"] = []any{party("departure control", true), party("distribution", true)}
	if got := times(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after the retime the view is\n%v\nwant\n%v", got, want)
	}
	s.fate.Update(by["BA0102"], func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.LateAircraft = 90, 90, 90 })
	want = base("1330", "1510", true)
	want["parties"] = []any{party("departure control", false), party("distribution", false)}
	if got := times(); !reflect.DeepEqual(got, want) {
		t.Errorf("with the plan at 1330 the view is\n%v\nwant\n%v", got, want)
	}
	// A flight that the carrier does not have is no view.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/carrier/BA/times?flight=BA9999&board=XAA", nil))
	if rec.Code != 404 {
		t.Errorf("the times of a flight that BA does not have: %d, want 404", rec.Code)
	}
}

// The line of 1 aircraft for each day of the week, at the seat's route.
// The world is made by hand, with no booted system: United with 2
// aircraft and a schedule that has a line for each day of the week. N1
// flies UA1 and UA2 from Monday to Friday (days 12345), UA3 and UA4 on a
// Saturday and a Sunday (days 67), and UA5 on a Saturday alone (day 6).
// N2 flies UA11 on each day. The world flies Sunday 24 January 2027.
//
// The view of N1 has 7 days: 2 legs on each of the 5 first days, 3 on the
// Saturday and 2 on the Sunday, which is marked as today. The view of N2
// has the same leg on each day. An aircraft that no flight names is no
// view.
func TestTheLineOfAnAircraftByTheDayOfTheWeek(t *testing.T) {
	leg := func(number, tail, from, to string, dep, arr int, days string) world.Flight {
		f := routeLeg(number, tail, from, to, dep, arr)
		f.Days = days
		return f
	}
	s, _ := routeWorld(t, 6*60, nil,
		leg("0001", "N1", "ORD", "BOS", 7*60, 9*60, "12345"), leg("0002", "N1", "BOS", "ORD", 10*60, 12*60, "12345"),
		leg("0003", "N1", "ORD", "DEN", 9*60, 11*60+30, "67"), leg("0004", "N1", "DEN", "ORD", 13*60, 15*60+30, "67"),
		leg("0005", "N1", "ORD", "BOS", 17*60, 19*60, "6"), leg("0011", "N2", "ORD", "DEN", 8*60, 10*60+30, ""))
	s.Manifest.Lines = world.LinesByWeek
	mux := http.NewServeMux()
	(&airline.Server{Reg: s.Airline, World: &lobbyCache{inner: seatWorld{s}}}).Routes(mux)
	line := func(tail string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/carrier/UA/line?tail="+tail, nil))
		var v map[string]any
		json.Unmarshal(rec.Body.Bytes(), &v) //nolint:errcheck
		return rec.Code, v
	}
	l := func(flight, from, to, std, sta string) map[string]any {
		return map[string]any{"flight": flight, "from": from, "to": to, "std": std, "sta": sta}
	}
	weekday := []any{l("UA0001", "ORD", "BOS", "0700", "0900"), l("UA0002", "BOS", "ORD", "1000", "1200")}
	weekend := []any{l("UA0003", "ORD", "DEN", "0900", "1130"), l("UA0004", "DEN", "ORD", "1300", "1530")}
	var week []any
	for i, name := range []string{"Mon", "Tue", "Wed", "Thu", "Fri"} {
		week = append(week, map[string]any{"day": name, "digit": float64(i + 1), "legs": weekday})
	}
	week = append(week, map[string]any{"day": "Sat", "digit": 6.0, "legs": append(append([]any{}, weekend...), l("UA0005", "ORD", "BOS", "1700", "1900"))},
		map[string]any{"day": "Sun", "digit": 7.0, "today": true, "legs": weekend})
	code, got := line("N1")
	// Each leg of this world is a Boeing 737-800 of 160 seats in 1 cabin.
	if want := map[string]any{"tail": "N1", "type": "738", "cabins": "Y160", "by_week": true, "today": "Sun", "week": week}; code != 200 || !reflect.DeepEqual(got, want) {
		t.Errorf("the line of N1 is %d\n%v\nwant\n%v", code, got, want)
	}
	code, got = line("n2")
	days, _ := got["week"].([]any)
	for _, d := range days {
		if day, _ := d.(map[string]any); !reflect.DeepEqual(day["legs"], []any{l("UA0011", "ORD", "DEN", "0800", "1030")}) {
			t.Errorf("N2 on %v has the legs %v, want UA0011 on each day", day["day"], day["legs"])
		}
	}
	if code != 200 || len(days) != 7 || got["tail"] != "N2" {
		t.Errorf("the line of N2 is %d %v, want 7 days", code, got)
	}
	if code, got := line("N9"); code != 404 {
		t.Errorf("the line of an aircraft that no flight names: %d %v, want 404", code, got)
	}
}
