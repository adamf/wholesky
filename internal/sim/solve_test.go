package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/world"
)

// solveWorld is a world of 3 aircraft of 1 carrier at 0500. N1 flies
// Chicago to Boston and back, N2 Chicago to Denver and back, and N3 flies
// to Boston at 0600 and stays. UA1 has 100 passengers, UA2 has 40, and
// UA21 and UA22 have 20 each. starts is where an aircraft begins the day
// when that is not where its line begins. more is flights that a test
// adds to the 5, each with no passenger until the test gives it some.
func solveWorld(t *testing.T, starts map[string]string, more ...world.Flight) (*Sim, func(method, path, token string, body any) (int, map[string]any)) {
	t.Helper()
	at := func(iata string, lat, lon float64) world.Airport {
		return world.Airport{IATA: iata, ICAO: "K" + iata, Country: "United States", Lat: lat, Lon: lon, TZ: "UTC"}
	}
	leg := solveLeg
	m := &world.Manifest{
		Airports: []world.Airport{at("ORD", 42, -88), at("BOS", 42, -71), at("DEN", 40, -105)},
		Carriers: []world.Carrier{{Designator: "UA", ICAO: "UAL", Country: "United States", Hub: "ORD"}},
		Flights: []world.Flight{leg("0001", "ORD", "BOS", 420, "N1"), leg("0002", "BOS", "ORD", 600, "N1"), leg("0021", "ORD", "DEN", 480, "N2"),
			leg("0022", "DEN", "ORD", 660, "N2"), leg("0031", "ORD", "BOS", 360, "N3")},
	}
	m.Flights = append(m.Flights, more...)
	day := time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC)
	airports := map[string]world.Airport{}
	for _, a := range m.Airports {
		airports[a.IATA] = a
	}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, airports: airports,
		Flights: map[string][]world.Flight{"UA": m.Flights}, Ledger: revenue.New(), BookingDate: day, Airline: airline.New(time.Second),
		log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		seatsFeed: map[string]int{revenue.Key("UA", "0001", "ORD"): 100, revenue.Key("UA", "0002", "BOS"): 40, revenue.Key("UA", "0021", "ORD"): 20, revenue.Key("UA", "0022", "DEN"): 20},
		fate:      dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Starts: starts})}
	s.clock.Sync(time.Now(), 300, 0)
	s.Tenants = map[string]*host.Tenant{"UA": nil}
	mux := http.NewServeMux()
	(&airline.Server{Reg: s.Airline, World: &lobbyCache{inner: seatWorld{s}}}).Routes(mux)
	return s, func(method, path, token string, body any) (int, map[string]any) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			json.NewEncoder(&buf).Encode(body) //nolint:errcheck
		}
		req := httptest.NewRequest(method, path, &buf)
		if token != "" {
			req.Header.Set("X-Seat-Token", token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out
	}
}

// solveOptionsOf is what the desk gives the plan of the day for a problem
// of the solver, with nothing added at the airports.
func (s *Sim) solveOptionsOf(code string) dayplan.SolveOptions {
	opt, _ := s.solveOptions(code, nil)
	return opt
}

// solveLeg is a flight of solveWorld: 120 minutes on a 738 of 160 seats.
func solveLeg(n, from, to string, dep int, tail string) world.Flight {
	return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Tail: tail, Equipment: "738", Seats: 160, KM: 1400}
}

// The desk that solves the day through the world's own server: the desk,
// a plan that is asked for, the policy and the lever that solves.
//
// N1 begins the day at Denver, and UA1 and UA2 have no aircraft. By hand,
// in cents, with the world's costs: 600,000 for a cancelled flight,
// 30,000 for a passenger with no seat today, 5,000 for a minute of delay
// past 15, 10 for a minute of a passenger's delay, 2,500 for a minute of a
// ferry, 50,000 for a leg with another aircraft and 300,000 for an
// aircraft out of place tonight.
//
// With no move 2 flights are cancelled, 1,200,000. Their 140 passengers
// have no seat, 4,200,000. N1 ends the day at Denver, 300,000. The day
// costs 5,700,000.
//
// No crew is with N1 at Denver, which is no crew base of UA. Pilots of
// Chicago can ride UA21, which lands at Denver at 1000: N1 can leave as a
// ferry at 1030, 30 minutes after it, and is at Chicago at 1230. Each
// flight from Chicago has left by then, so the plan has no ferry. Until 1
// January 2027 the solver had pilots at each airport after 45 minutes: its
// plan had a ferry of N1 at 0545 and cost 503,000, the plan of the day
// refused that ferry, and the day cost 2,400,000.
//
// The problem names UA21 as the flight that the pilots ride, and not a
// minute alone. A plan can give UA21 to N1: UA21 then waits for the ferry,
// and the pilots of the ferry wait for UA21. The solver flies no such
// ferry. With a minute alone, 1030, and the passengers at 2, its plan had
// that ferry and said 3,548,000.
//
// N3 is at Chicago for UA31 at 0600, which has no passenger. UA31 costs
// 600,000 to lose, and UA1 600,000 + 100 x 30,000 = 3,600,000. The plan
// has N3 leave UA31 and fly the 2 legs of N1, on time: 2 legs with another
// aircraft, 100,000. UA31 has N1, which is at Denver, and does not fly:
// 600,000. N1 and N3 are out of place tonight, 600,000. The day costs
// 1,300,000. Until 1 January 2027 the search gave a flight in trouble only
// an aircraft that was at the station when the flight left: N2 flew UA1
// and UA2, its own 2 flights and their 40 passengers were lost, and the
// plan cost 2,800,000.
func TestTheDeskThatSolvesTheDayThroughTheWorldsServer(t *testing.T) {
	s, call := solveWorld(t, map[string]string{"UA/N1": "DEN"})
	one := s.Manifest.Flights[0]
	code, taken := call("POST", "/carrier/UA/take", "", map[string]string{"holder": "a test"})
	token, _ := taken["token"].(string)
	if code != 200 || token == "" {
		t.Fatalf("take: %d %v", code, taken)
	}
	code, v := call("GET", "/carrier/UA/recovery", "", nil)
	pol, _ := v["policy"].(map[string]any)
	if code != 200 || num(v["trouble"]) != 1 || num(v["solve_at"]) != 3 || num(v["late_min"]) != 60 || v["clock"] != "0500" || v["plan"] != nil || v["last"] != nil ||
		num(pol["passengers"]) != 1 || num(pol["cost"]) != 1 || num(pol["morning"]) != 1 || num(pol["cancels"]) != 5 || pol["auto"] != false {
		t.Fatalf("the desk: %d %v", code, v)
	}
	if s.recoveryDue("UA", 300) {
		t.Error("the desk solves the day with 1 line in trouble")
	}
	code, v = call("GET", "/carrier/UA/recovery?plan=1", "", nil)
	plan, _ := v["plan"].(map[string]any)
	if code != 200 || plan == nil || num(plan["before"]) != 5700000 || num(plan["cost"]) != 1300000 || num(plan["flights"]) != 5 || num(plan["aircraft"]) != 3 || num(plan["passengers"]) != 180 {
		t.Fatalf("the plan that was asked for: %d %v", code, plan)
	}
	before, count := plan["before_count"].(map[string]any), plan["count"].(map[string]any)
	if num(before["cancelled"]) != 2 || num(before["no_seat"]) != 140 || num(before["aircraft_out"]) != 1 || num(count["cancelled"]) != 1 || num(count["no_seat"]) != 0 || num(count["ferries"]) != 0 || num(count["pax_delay_min"]) != 0 || num(count["delay_min"]) != 0 || num(count["late"]) != 0 || num(count["aircraft_out"]) != 2 {
		t.Errorf("the day with no move %v, and under the plan %v", before, count)
	}
	// The problem says when each aircraft can leave as a ferry: N1 after
	// its pilots ride UA21, and the 2 aircraft at Chicago, a crew base, 90
	// minutes after a callout at 0500.
	ferry := map[string]string{}
	for _, ac := range s.fate.Problem(s.Manifest, "UA", 300, s.solveOptionsOf("UA")).Aircraft {
		ferry[ac.Tail] = fmt.Sprintf("%d %s", ac.FerryFrom, ac.FerryRide)
	}
	if ferry["N1"] != "0 UA21/ORD" || ferry["N2"] != "390 " || ferry["N3"] != "390 " {
		t.Errorf("the aircraft can leave as a ferry from %v: want N1 after the ride UA21/ORD, and N2 and N3 from 390", ferry)
	}
	moves, _ := plan["moves"].([]any)
	if len(moves) != 3 {
		t.Fatalf("the moves of the plan: %v", moves)
	}
	for _, x := range moves[:2] {
		mv := x.(map[string]any)
		if mv["kind"] != "swap" || num(mv["cost"]) != 50000 || mv["aircraft"] != "N3" || mv["was"] != "N1" || num(mv["saves"]) != 4400000 || (mv["flight"] == dayplan.Key(one) && num(mv["passengers"]) != 100) {
			t.Errorf("a swap of the plan: %v", mv)
		}
	}
	if mv := moves[2].(map[string]any); mv["kind"] != "cancel" || mv["forced"] != true || mv["flight"] != "UA31/ORD" || mv["aircraft"] != "N1" || num(mv["cost"]) != 600000 || num(mv["passengers"]) != 0 {
		t.Errorf("the flight that the plan does not fly: %v", mv)
	}
	for _, x := range moves {
		if mv := x.(map[string]any); mv["kind"] == "ferry" {
			t.Errorf("the plan has a ferry: %v", mv)
		}
	}
	lines := map[string][2]int{}
	for _, x := range plan["lines"].([]any) {
		l := x.(map[string]any)
		lines[fmt.Sprint(l["name"])] = [2]int{num(l["cost"]), num(l["before"])}
	}
	for name, want := range map[string][2]int{"swaps": {100000, 0}, "cancelled flights": {600000, 1200000}, "passengers with no seat": {0, 4200000}, "ferries": {0, 0}, "passenger delay": {0, 0}, "aircraft out of place": {600000, 300000}} {
		if lines[name] != want {
			t.Errorf("the line %q is %v under the plan and with no move, want %v", name, lines[name], want)
		}
	}
	// A plan that is asked for carries nothing out.
	if !s.fate.Of(one).NoAircraft() || len(s.fate.Ferries("UA")) != 0 {
		t.Fatalf("after a plan that was asked for, UA1 is %+v and the day has %d ferries", s.fate.Of(one), len(s.fate.Ferries("UA")))
	}
	// A plan with an event: Chicago closed from 0500 for 10 hours. No
	// ferry lands there, and the 2 flights from Chicago wait.
	code, v = call("GET", "/carrier/UA/recovery?event=closure&airport=ord&duration=600", "", nil)
	plan, _ = v["plan"].(map[string]any)
	if code != 200 || plan["event"] != "ORD closed from 0500 for 600 minutes" || num(plan["before"]) <= 5700000 {
		t.Fatalf("the plan with a closure: %d %v", code, plan)
	}
	for _, bad := range []string{"event=storm&airport=ORD", "event=closure&airport=XXX", "event=rate&airport=ORD", "plan=1&seconds=-1"} {
		if code, v := call("GET", "/carrier/UA/recovery?"+bad, "", nil); code != 400 {
			t.Errorf("the world answered %d to %s: %v", code, bad, v)
		}
	}
	if code, v := call("GET", "/carrier/UA/recovery?event=rate&airport=BOS&rate=1&in=60&duration=120", "", nil); code != 200 || v["plan"].(map[string]any)["event"] != "BOS takes 1 arrivals an hour from 0600 for 120 minutes" {
		t.Errorf("the plan with a rate: %d %v", code, v["plan"])
	}
	// The policy.
	// A weight that is not a number is below nothing and over nothing.
	// The lever took it, and the route of the recovery then had no answer.
	for _, bad := range []string{"", "passengers", "passengers=11", "cancels=-1", "cancels=x", "speed=2", "auto=maybe", "passengers=NaN", "cost=nan", "morning=-0.5"} {
		if code, out := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "recovery", Policy: bad}); code != 400 {
			t.Errorf("the lever took the policy %q: %d %v", bad, code, out)
		}
	}
	code, out := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "recovery", Policy: "passengers=2, cancels=0"})
	if code != 200 || !strings.Contains(fmt.Sprint(out["result"]), "the policy for recovery is now passengers=2 cost=1 morning=1 cancels=0 auto=off:") {
		t.Fatalf("the lever: %d %v", code, out)
	}
	if got, ok := (seatWorld{s}).Policy("UA", airline.Action{Kind: "recovery"}); !ok || got != "passengers=2 cost=1 morning=1 cancels=0 auto=off" {
		t.Errorf("the audit has the policy %q", got)
	}
	// With the passengers at 2: 1,200,000 + 2 x 4,200,000 + 300,000 with
	// no move. The plan has no passenger with a cost, and is the same
	// 1,300,000.
	_, v = call("GET", "/carrier/UA/recovery?plan=1", "", nil)
	if plan, _ = v["plan"].(map[string]any); num(plan["before"]) != 9900000 || num(plan["cost"]) != 1300000 || num(plan["count"].(map[string]any)["ferries"]) != 0 || num(v["policy"].(map[string]any)["cancels"]) != 0 {
		t.Errorf("with the passengers at 2 the plan is %v at %v, and the policy %v", plan["before"], plan["cost"], v["policy"])
	}
	call("POST", "/carrier/UA/act", token, airline.Action{Kind: "recovery", Policy: "passengers=1 morning=0"})
	// With the morning at 0, N1 at Denver tonight costs nothing: the day
	// with no move is 5,400,000.
	_, v = call("GET", "/carrier/UA/recovery?plan=1", "", nil)
	if plan, _ = v["plan"].(map[string]any); num(plan["before"]) != 5400000 {
		t.Errorf("with the morning at 0 the day with no move is %v, want 5400000", plan["before"])
	}
	// The lever that solves: the desk carries the plan out. N3 gets the 2
	// legs of N1, and N1 gets UA31, which the plan does not fly. The desk
	// asks for no ferry, and no move is refused. With the morning at 0 the
	// plan costs 100,000 + 600,000 = 700,000, and the day with no move
	// 5,400,000.
	//
	// The day after the plan is the day that the plan said. UA31 has N1,
	// which is at Denver, and the plan of the day cancels it for its
	// aircraft: 600,000, with no passenger. N3 flies UA1 and UA2 on time.
	// The day as flown costs 600,000: the plan's 700,000 less the 100,000
	// of 2 legs with another aircraft, which the count of the day as flown
	// does not have. The desk once left a leg that the plan did not fly
	// with its own aircraft: UA31 then flew with N3 at 0600, and UA1 had no
	// aircraft.
	code, out = call("POST", "/carrier/UA/act", token, airline.Action{Kind: "solve"})
	if code != 200 || !strings.Contains(fmt.Sprint(out["result"]), "the desk solved the day (a seat asked) and carried the plan out") {
		t.Fatalf("the lever that solves: %d %v", code, out)
	}
	_, v = call("GET", "/carrier/UA/recovery", "", nil)
	last, _ := v["last"].(map[string]any)
	done, _ := last["done"].(map[string]any)
	if last == nil || last["choice"] != "take" || last["why"] != "a seat asked" || done == nil || num(last["cost"]) != 700000 || num(last["before"]) != 5400000 {
		t.Fatalf("the last plan of the desk: %v", last)
	}
	steps, _ := done["steps"].([]any)
	if num(done["swapped"]) != 2 || num(done["ferried"]) != 0 || num(done["refused"]) != 0 || num(done["cancelled"]) != 0 || len(steps) != 3 || steps[2] != "N1 has UA31/ORD in place of N3, and the plan does not fly it" {
		t.Errorf("the desk did %v: want 2 legs with another aircraft, UA31 with N1, no ferry and no move refused", done)
	}
	for _, x := range steps {
		if strings.Contains(fmt.Sprint(x), "ferry") {
			t.Errorf("the desk asked for a ferry: %v", x)
		}
	}
	planned := last["count"].(map[string]any)
	if then := done["then"].(map[string]any); num(then["cancelled"]) != 1 || num(then["no_seat"]) != 0 || num(then["delay_min"]) != 0 || num(then["late"]) != 0 || num(then["pax_delay_min"]) != 0 || num(then["ferries"]) != 0 || num(done["then_cost"]) != 600000 ||
		num(then["cancelled"]) != num(planned["cancelled"]) || num(then["no_seat"]) != num(planned["no_seat"]) || num(done["then_cost"]) != num(last["cost"])-100000 {
		t.Errorf("the day after the plan: %v at %v, and the plan said %v at %v: want 1 flight cancelled and no passenger with no seat in each, and 600,000 after the plan", then, done["then_cost"], planned, last["cost"])
	}
	early := s.Manifest.Flights[4]
	if a := s.fate.Of(one); a.Cancelled || a.DepDelay != 0 || s.fate.Aircraft(one) != "N3" || !s.fate.Of(early).NoAircraft() || s.fate.Aircraft(early) != "N1" || s.fate.Of(s.Manifest.Flights[2]).Cancelled || s.fate.Of(s.Manifest.Flights[3]).Cancelled || len(s.fate.Ferries("UA")) != 0 {
		t.Errorf("UA1 after the plan: %+v with %s; UA31 is %q with %s; %d ferries: want UA1 on time with N3, UA31 with N1 and no aircraft, UA21 and UA22 on time, and no ferry",
			a, s.fate.Aircraft(one), s.fate.Of(early).Reason, s.fate.Aircraft(early), len(s.fate.Ferries("UA")))
	}
	// A day on which N3 does not leave UA31: UA31 has 110 passengers, and
	// the passengers are at 2 in the policy. UA31 costs 600,000 + 110 x
	// 60,000 = 7,200,000 to lose and UA1 6,600,000. The plan is then the
	// one with N2. N2 flies UA1 and UA2, is at Chicago again at 1200, and
	// flies its own UA21 at 1230, 270 minutes late: 255 x 5,000 =
	// 1,275,000 for the flight, 20 passengers x 270 x 20 = 108,000, and 20
	// x 3,000 for 3 hours late, 1,443,000. UA22 is cancelled, 600,000, and
	// its 20 passengers have no seat, 1,200,000. N1 and N2 are at Denver
	// tonight, 600,000, and 2 legs have another aircraft, 100,000:
	// 3,943,000, which is 57,000 less than with UA21 cancelled. The plan
	// has no ferry: the pilots of a ferry of N1 ride UA21. No move is
	// refused. The desk holds UA21 for 270 minutes, as the plan says.
	//
	// The day after the plan is the day that the plan said. The plan of
	// the day works UA21 at the place of its hold, 1230, after the 2 legs
	// that N2 flies first, as the solver did: UA21 leaves 270 minutes
	// late, 1,443,000. UA22 is cancelled, 600,000, and its 20 passengers
	// have no seat, 1,200,000. The day as flown costs 3,243,000: the
	// plan's 3,943,000 less the 100,000 of the legs with another aircraft
	// and the 600,000 of the morning, which the count of the day as flown
	// does not have. Until 1 January 2027 the plan of the day worked UA21
	// at the place of 0800, when N2 was at Boston, and cancelled it: 2
	// flights cancelled where the plan said 1, and 3,600,000.
	s2, call2 := solveWorld(t, map[string]string{"UA/N1": "DEN"})
	s2.seatsFeed[revenue.Key("UA", "0031", "ORD")] = 110
	_, taken = call2("POST", "/carrier/UA/take", "", map[string]string{"holder": "a test"})
	token, _ = taken["token"].(string)
	call2("POST", "/carrier/UA/act", token, airline.Action{Kind: "recovery", Policy: "passengers=2 cancels=0"})
	if code, out := call2("POST", "/carrier/UA/act", token, airline.Action{Kind: "solve"}); code != 200 || !strings.Contains(fmt.Sprint(out["result"]), "carried the plan out: 2 legs with another aircraft, 0 flights cancelled, 1 held, 0 ferries") {
		t.Fatalf("the lever that solves, with the passengers at 2: %d %v", code, out)
	}
	_, v = call2("GET", "/carrier/UA/recovery", "", nil)
	last, _ = v["last"].(map[string]any)
	done, _ = last["done"].(map[string]any)
	planned = last["count"].(map[string]any)
	if then := done["then"].(map[string]any); num(last["cost"]) != 3943000 || num(done["refused"]) != 0 || num(done["ferried"]) != 0 || num(done["held"]) != 1 || num(then["cancelled"]) != 1 || num(then["no_seat"]) != 20 ||
		num(then["delay_min"]) != 270 || num(then["late"]) != 1 || num(then["pax_delay_min"]) != 5400 || num(done["then_cost"]) != 3243000 || num(done["then_cost"]) != num(last["cost"])-100000-600000 ||
		num(then["cancelled"]) != num(planned["cancelled"]) || num(then["no_seat"]) != num(planned["no_seat"]) || num(then["delay_min"]) != num(planned["delay_min"]) || len(s2.fate.Ferries("UA")) != 0 {
		t.Errorf("with the passengers at 2 the plan said %v at %v, the desk did %v, and the day is %v at %v: want 3,943,000, no ferry and none refused, and the plan's day: 1 flight cancelled, 1 flight 270 minutes late, 3,243,000", planned, last["cost"], done, then, done["then_cost"])
	}
	if a := s2.fate.Of(s2.Manifest.Flights[2]); a.Cancelled || a.DepDelay != 270 || a.Reserve || s2.fate.Aircraft(s2.Manifest.Flights[2]) != "N2" {
		t.Errorf("UA21 after the plan: %+v, want it 270 minutes late with N2 and its own crew", a)
	}
}

// The desk that solves holds a ferry to its pilots: the solver's plan has
// the ferry at the minute at which the plan of the day then flies it, and
// the day after the plan is the day that the plan said. 2 cases: pilots
// who ride a flight to the aircraft, and reserves at a crew base. By hand,
// in cents, with the costs of the test above.
//
// The ride. N5 begins the day at Denver, and its 1 flight UA51 leaves
// Chicago for Boston at 1250 with 50 passengers. With no move UA51 is
// cancelled, 600,000, its passengers have no seat, 1,500,000, and N5 is
// out of place tonight, 300,000: 2,400,000. Denver is no crew base. Pilots
// of Chicago ride UA21, which lands at Denver at 1000, and the ferry
// leaves at 1030, 30 minutes after it. The problem names UA21 as their
// ride, and the solver has the minute from its own plan. It lands at 1230: 120 minutes,
// 300,000. N5 is ready at 1300 and UA51 leaves 10 minutes late: no cost
// for the flight, and 50 passengers x 10 x 10 = 5,000. The plan costs
// 305,000. N1 is at Chicago at 1200 and can fly UA51 on time: 50,000, and
// 2 aircraft out of place, 600,000. The day as flown costs the 5,000: the
// plan's 305,000 less the ferry, which the count of the day as flown does
// not have.
//
// The crew base. N6 begins the day at Chicago, and its 1 flight UA61
// leaves Boston for Denver at 0850 with 30 passengers. With no move:
// 600,000, 900,000 and 300,000, 1,800,000. No crew is with N6. Chicago is
// a crew base: the reserves are called at 0500 and the ferry leaves at
// 0630, 90 minutes later. It lands at Boston at 0830, 300,000. N6 is ready
// at 0900 and UA61 leaves 10 minutes late: 30 x 10 x 10 = 3,000. The plan
// costs 303,000. With the 45 minutes of the solver before 1 January 2027
// the ferry left at 0545 in the plan, UA61 was on time, and the plan said
// 300,000. N3 is at Boston at 0800 and can fly UA61 on time: 50,000, and
// 2 aircraft out of place, 600,000. The day as flown costs the 3,000.
func TestTheDeskThatSolvesHoldsAFerryToItsPilots(t *testing.T) {
	for _, c := range []struct {
		name         string
		start        string
		more         world.Flight
		pax          int
		before, cost int
		paxDelay     int
		step         string
		out, in      int
		ride         string
		reserve      bool
		thenCost     int
		ferry        string
	}{
		{name: "a ride", start: "DEN", more: solveLeg("0051", "ORD", "BOS", 770, "N5"), pax: 50, before: 2400000, cost: 305000, paxDelay: 500,
			step: "ferry N5 DEN-ORD with a crew from ORD", out: 630, in: 750, ride: "0021", reserve: true, thenCost: 5000, ferry: "0 UA21/ORD"},
		{name: "a crew base", start: "ORD", more: solveLeg("0061", "BOS", "DEN", 530, "N6"), pax: 30, before: 1800000, cost: 303000, paxDelay: 300,
			step: "ferry N6 ORD-BOS", out: 390, in: 510, reserve: true, thenCost: 3000, ferry: "390 "},
	} {
		tail := c.more.Tail
		s, call := solveWorld(t, map[string]string{"UA/" + tail: c.start}, c.more)
		s.seatsFeed[revenue.Key("UA", c.more.Number, c.more.From)] = c.pax
		_, taken := call("POST", "/carrier/UA/take", "", map[string]string{"holder": "a test"})
		token, _ := taken["token"].(string)
		for _, ac := range s.fate.Problem(s.Manifest, "UA", 300, s.solveOptionsOf("UA")).Aircraft {
			if got := fmt.Sprintf("%d %s", ac.FerryFrom, ac.FerryRide); ac.Tail == tail && got != c.ferry {
				t.Errorf("%s: %s can leave as a ferry from %q, want %q: the minute, and the flight that its pilots ride", c.name, tail, got, c.ferry)
			}
		}
		code, v := call("GET", "/carrier/UA/recovery?plan=1", "", nil)
		plan, _ := v["plan"].(map[string]any)
		if code != 200 || plan == nil || num(plan["before"]) != c.before || num(plan["cost"]) != c.cost {
			t.Fatalf("%s: the plan that was asked for: %d %v", c.name, code, plan)
		}
		if count := plan["count"].(map[string]any); num(count["ferries"]) != 1 || num(count["cancelled"]) != 0 || num(count["delay_min"]) != 10 || num(count["late"]) != 0 || num(count["pax_delay_min"]) != c.paxDelay {
			t.Errorf("%s: under the plan %v: want 1 ferry, and 1 flight 10 minutes late", c.name, count)
		}
		code, out := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "solve"})
		if code != 200 || !strings.Contains(fmt.Sprint(out["result"]), "carried the plan out: 0 legs with another aircraft, 0 flights cancelled, 0 held, 1 ferries") {
			t.Fatalf("%s: the lever that solves: %d %v", c.name, code, out)
		}
		_, v = call("GET", "/carrier/UA/recovery", "", nil)
		last, _ := v["last"].(map[string]any)
		done, _ := last["done"].(map[string]any)
		steps, _ := done["steps"].([]any)
		if num(done["ferried"]) != 1 || num(done["refused"]) != 0 || len(steps) != 1 || steps[0] != c.step {
			t.Errorf("%s: the desk did %v: want 1 ferry, none refused, and the step %q", c.name, done, c.step)
		}
		if then := done["then"].(map[string]any); num(then["cancelled"]) != 0 || num(then["no_seat"]) != 0 || num(then["delay_min"]) != 10 || num(then["pax_delay_min"]) != c.paxDelay || num(done["then_cost"]) != c.thenCost || num(done["then_cost"]) != num(last["cost"])-300000 {
			t.Errorf("%s: the day after the plan: %v at %v, and the plan said %v: want 1 flight 10 minutes late, and the plan's cost less the 300,000 of the ferry", c.name, then, done["then_cost"], last["cost"])
		}
		ferries := s.fate.Ferries("UA")
		if len(ferries) != 1 {
			t.Fatalf("%s: the day has %d ferries, want 1", c.name, len(ferries))
		}
		fe, rode := ferries[0], ""
		if fe.Ride != nil {
			rode = fe.Ride.Number
		}
		if fe.Aircraft != tail || fe.Out != c.out || fe.In != c.in || fe.Failed != "" || rode != c.ride || fe.Reserve != c.reserve {
			t.Errorf("%s: the ferry of the day is %+v (ride %q): want %s out at %d and in at %d, with the ride %q", c.name, fe, rode, tail, c.out, c.in, c.ride)
		}
		if a := s.fate.Of(c.more); a.Cancelled || a.DepDelay != 10 {
			t.Errorf("%s: the flight of %s after the plan: %+v, want 10 minutes late", c.name, tail, a)
		}
	}
	// The pilots of a ferry are of the carrier that flies the aircraft. N7
	// is flown by the regional carrier OO, whose crew base is Denver, and
	// begins the day at Denver. Its flight UA71 leaves Chicago at 1250 with
	// 50 passengers. The world has no roster, and the plan of the day has
	// reserves only at the hub of UA: no crew is with N7. No flight goes to
	// Denver from a crew base of OO, so UA21 from Chicago is no ride for
	// its pilots, and no pilots come: the plan has no ferry. N1 is at
	// Chicago at 1200 and flies UA71 on time: 50,000, and N1 and N7 are
	// out of place tonight, 600,000. The plan costs 650,000.
	more := solveLeg("0071", "ORD", "BOS", 770, "N7")
	more.Operator = "OO"
	s, call := solveWorld(t, map[string]string{"UA/N7": "DEN"}, more)
	s.operators = map[string]world.Carrier{"OO": {Designator: "OO", ICAO: "SKW", Country: "United States", Hub: "DEN"}}
	s.seatsFeed[revenue.Key("UA", "0071", "ORD")] = 50
	for _, ac := range s.fate.Problem(s.Manifest, "UA", 300, s.solveOptionsOf("UA")).Aircraft {
		if got := fmt.Sprintf("%d %s", ac.FerryFrom, ac.FerryRide); ac.Tail == "N7" && got != "-1 " {
			t.Errorf("an aircraft of a regional carrier: N7 can leave as a ferry from %q, want -1 and no ride", got)
		}
	}
	_, v := call("GET", "/carrier/UA/recovery?plan=1", "", nil)
	plan, _ := v["plan"].(map[string]any)
	if plan == nil || num(plan["before"]) != 2400000 || num(plan["cost"]) != 650000 || num(plan["count"].(map[string]any)["ferries"]) != 0 {
		t.Errorf("an aircraft of a regional carrier: the plan is %v: want 650,000 with no ferry, where the day with no move costs 2,400,000", plan)
	}
}

// When the desk solves the day, and what it asks. UA31 has a slot 5
// hours after its time and no passenger. Its delay costs 285 x 5,000 =
// 1,425,000. Cancelled, it costs 600,000, and N3 is not at Boston
// tonight, 300,000: the plan cancels it, at 900,000. The policy takes no
// cancelled flight with no question, so the plan is a decision: take,
// lines or leave, and lines is the default. The day as flown is counted
// with its flights and its passengers, and with no aircraft out of place:
// it costs 600,000 after the plan.
func TestThePlanThatCancelsIsADecisionOfTheSeat(t *testing.T) {
	late := func(s *Sim, numbers ...string) {
		for _, f := range s.Manifest.Flights {
			for _, n := range numbers {
				if f.Number == n {
					s.fate.Update(f, func(pf *dayplan.Flight) { pf.Own, pf.DepDelay, pf.ArrDelay = 300, 300, 300 })
				}
			}
		}
	}
	s, call := solveWorld(t, nil)
	three := s.Manifest.Flights[4]
	late(s, "0031")
	if n := s.fate.Trouble(s.Manifest, "UA", 300, recoveryLate); n != 1 || s.recoveryDue("UA", 300) {
		t.Fatalf("%d lines are in trouble, and the desk solves: want 1 and no", n)
	}
	// With nobody in the seat the desk asks nobody: a plan that cancels
	// more than the policy takes is not carried out, and the desk mends
	// line by line, which has nothing to mend here.
	s.rec.policy = map[string]airline.RecoveryPolicy{"UA": {Passengers: 1, Cost: 1, Morning: 1, Cancels: 0}}
	res := s.solveDay(context.Background(), "UA", "")
	if !strings.Contains(res, "the desk mends line by line (1 lines are in trouble): it worked 0 lines") || s.fate.Of(three).Cancelled {
		t.Fatalf("the desk of a carrier that nobody runs: %q, UA31 %+v", res, s.fate.Of(three))
	}
	if last := s.rec.last["UA"]; last.Choice != "lines" || last.Cost != 900000 || last.Before != 1425000 || last.Count.Cancelled != 1 || last.Done != nil {
		t.Fatalf("the last plan: %+v", last)
	}
	// With a seat: the decision, and the plan carried out.
	_, taken := call("POST", "/carrier/UA/take", "", map[string]string{"holder": "a test"})
	token, _ := taken["token"].(string)
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	answered := make(chan string, 1)
	go func() {
		_, out := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "solve"})
		answered <- fmt.Sprint(out["result"])
	}()
	d := answer(t, s, "UA", token, "take")
	if d.Department != "ops" || d.Default != "lines" || len(d.Options) != 3 || d.Options[0].Key != "take" || d.Options[0].Cost != 900000 || d.Options[1].Key != "lines" || d.Options[2].Key != "leave" || d.Options[2].Cost != 1425000 ||
		!strings.Contains(d.Title, "A recovery plan cancels 1 flights more than the day has") || !strings.Contains(d.Detail, "1 flights cancelled where 0 are") {
		t.Errorf("the decision: %+v", d)
	}
	if res := <-answered; !strings.Contains(res, "carried the plan out: 0 legs with another aircraft, 1 flights cancelled, 0 held, 0 ferries") {
		t.Errorf("the lever's answer: %q", res)
	}
	if a := s.fate.Of(three); !a.Cancelled || a.Reason != dayplan.ReasonPlan {
		t.Errorf("UA31 after the plan: %+v", a)
	}
	if last := s.rec.last["UA"]; last.Choice != "take" || last.Done == nil || last.Done.Cancelled != 1 || last.Done.Then.Cancelled != 1 || last.Done.ThenCost != 600000 {
		t.Errorf("the last plan: %+v, done %+v", last, last.Done)
	}
	// A policy that takes 1 cancelled flight: the desk asks nobody and
	// carries the plan out. A day that nothing breaks has no plan.
	s3, _ := solveWorld(t, nil)
	late(s3, "0031")
	s3.rec.policy = map[string]airline.RecoveryPolicy{"UA": {Passengers: 1, Cost: 1, Morning: 1, Cancels: 1}}
	if res := s3.solveDay(context.Background(), "UA", ""); !strings.Contains(res, "carried the plan out") || !s3.fate.Of(s3.Manifest.Flights[4]).Cancelled || s3.rec.last["UA"].Choice != "take" {
		t.Errorf("with 1 cancelled flight in the policy: %q, choice %s", res, s3.rec.last["UA"].Choice)
	}
	s4, _ := solveWorld(t, nil)
	if res := s4.solveDay(context.Background(), "UA", ""); !strings.Contains(res, "found no plan that costs less than the day as it is, $0") || s4.rec.last["UA"].Choice != "leave" || s4.rec.taken != 0 {
		t.Errorf("a day that nothing breaks: %q, choice %s", res, s4.rec.last["UA"].Choice)
	}
	// A day that the solver does not have as the plan of the day has it.
	// The plan of the day has UA31 cancelled for its aircraft, and the
	// solver has N3 at Chicago and the flight on time. With no flight of
	// difference allowed, the desk does not carry a plan out. With the 5
	// flights of the world, the day has no plan to carry out.
	s5, _ := solveWorld(t, nil)
	late(s5, "0001")
	s5.fate.Update(s5.Manifest.Flights[4], func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "no aircraft: N3 is at BOS", "A" })
	if n := s5.brokenNow("UA", 300); n != 1 {
		t.Fatalf("the plan of the day has %d flights that do not fly, want 1", n)
	}
	s5.rec.drift = -1
	if res := s5.solveDay(context.Background(), "UA", ""); !strings.Contains(res, "the plan is not carried out: the solver has 0 flights that do not fly with no move, and the day has 1") || s5.rec.last["UA"].Choice != "lines" || s5.rec.taken != 0 {
		t.Errorf("a day that the solver does not have: %q, choice %s", res, s5.rec.last["UA"].Choice)
	}
	s5.rec.drift = 0
	if res := s5.solveDay(context.Background(), "UA", ""); strings.Contains(res, "not carried out") || s5.rec.last["UA"].Choice == "lines" {
		t.Errorf("with 5 flights of difference allowed: %q, choice %s", res, s5.rec.last["UA"].Choice)
	}
	// 3 lines in trouble. The desk of a carrier that sets nothing does not
	// solve the day by itself. With auto on it solves, 1 time in the hour,
	// and again when more lines are in trouble.
	s2, _ := solveWorld(t, nil)
	late(s2, "0001", "0021", "0031")
	if n := s2.fate.Trouble(s2.Manifest, "UA", 300, recoveryLate); n != 3 || s2.recoveryDue("UA", 300) {
		t.Fatalf("%d lines are in trouble, want 3, and the desk of a carrier that sets nothing solves by itself: %v", n, s2.recoveryDue("UA", 300))
	}
	s2.rec.policy = map[string]airline.RecoveryPolicy{"UA": {Passengers: 1, Cost: 1, Morning: 1, Cancels: recoveryCancels, Auto: true}}
	if !s2.recoveryDue("UA", 300) {
		t.Fatal("3 lines are in trouble, the policy has auto on, and the desk does not solve")
	}
	s2.rec.off = true
	if s2.recoveryDue("UA", 300) {
		t.Error("a world with no desk that solves has one")
	}
	s2.rec.off = false
	// The plan cancels UA31, which the policy does not take with no
	// question: the desk mends line by line, and the 3 lines stay in
	// trouble.
	s2.rec.policy = map[string]airline.RecoveryPolicy{"UA": {Passengers: 1, Cost: 1, Morning: 1, Cancels: 0}}
	if s2.recoveryDue("UA", 300) {
		t.Error("a carrier whose policy has auto off has a desk that solves by itself")
	}
	if res, done, err := (seatWorld{s2}).actSolve(context.Background(), "UA", airline.Action{Kind: "recovery", Policy: "auto=on"}); !done || err != nil || !strings.Contains(res, "auto=on: ") || !strings.Contains(res, "The desk solves the day by itself from 3 lines in trouble") || !s2.recoveryDue("UA", 300) {
		t.Errorf("the lever auto=on: %q, %v", res, err)
	}
	s2.solveDay(context.Background(), "UA", "")
	if s2.rec.plans != 1 || s2.recoveryDue("UA", 300) || s2.recoveryDue("UA", 400) {
		t.Errorf("after %d plans the desk solves again in the hour, or with no more lines in trouble", s2.rec.plans)
	}
	if s2.rec.seen["UA"] != 3 || s2.rec.last["UA"].Choice != "lines" {
		t.Fatalf("after the plan %d lines are in trouble and the choice was %s: want 3 and lines", s2.rec.seen["UA"], s2.rec.last["UA"].Choice)
	}
	s2.rec.seen["UA"] = 2
	if s2.recoveryDue("UA", 330) || !s2.recoveryDue("UA", 360) {
		t.Error("with more lines in trouble the desk solves again in the hour, or does not after it")
	}
}
