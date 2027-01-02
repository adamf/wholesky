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
// when that is not where its line begins.
func solveWorld(t *testing.T, starts map[string]string) (*Sim, func(method, path, token string, body any) (int, map[string]any)) {
	t.Helper()
	at := func(iata string, lat, lon float64) world.Airport {
		return world.Airport{IATA: iata, ICAO: "K" + iata, Country: "United States", Lat: lat, Lon: lon, TZ: "UTC"}
	}
	leg := func(n, from, to string, dep int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Tail: tail, Equipment: "738", Seats: 160, KM: 1400}
	}
	m := &world.Manifest{
		Airports: []world.Airport{at("ORD", 42, -88), at("BOS", 42, -71), at("DEN", 40, -105)},
		Carriers: []world.Carrier{{Designator: "UA", ICAO: "UAL", Country: "United States", Hub: "ORD"}},
		Flights: []world.Flight{leg("0001", "ORD", "BOS", 420, "N1"), leg("0002", "BOS", "ORD", 600, "N1"), leg("0021", "ORD", "DEN", 480, "N2"),
			leg("0022", "DEN", "ORD", 660, "N2"), leg("0031", "ORD", "BOS", 360, "N3")},
	}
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
// The plan gives N2, which is at Chicago, the 2 legs of N1, and they
// leave on time. N1 has the 2 legs of N2 and comes from Denver as a
// ferry: 120 minutes, 300,000. The ferry leaves 45 minutes from 0500 and
// lands at 0745, and UA21 leaves at 0815 after 30 minutes on the ground,
// 15 minutes late: no cost for the flight, and 20 passengers x 15 x 10 =
// 3,000. 4 legs have another aircraft: 200,000. The day costs 503,000. A
// ferry for UA1 with no swap has 100 passengers 75 minutes late and
// costs 843,000.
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
	if code != 200 || plan == nil || num(plan["before"]) != 5700000 || num(plan["cost"]) != 503000 || num(plan["flights"]) != 5 || num(plan["aircraft"]) != 3 || num(plan["passengers"]) != 180 {
		t.Fatalf("the plan that was asked for: %d %v", code, plan)
	}
	before, count := plan["before_count"].(map[string]any), plan["count"].(map[string]any)
	if num(before["cancelled"]) != 2 || num(before["no_seat"]) != 140 || num(before["aircraft_out"]) != 1 || num(count["cancelled"]) != 0 || num(count["no_seat"]) != 0 || num(count["ferries"]) != 1 || num(count["pax_delay_min"]) != 300 || num(count["delay_min"]) != 15 || num(count["late"]) != 0 {
		t.Errorf("the day with no move %v, and under the plan %v", before, count)
	}
	moves, _ := plan["moves"].([]any)
	if len(moves) != 5 {
		t.Fatalf("the moves of the plan: %v", moves)
	}
	if mv := moves[0].(map[string]any); mv["kind"] != "ferry" || mv["aircraft"] != "N1" || mv["from"] != "DEN" || mv["to"] != "ORD" || num(mv["minutes"]) != 120 || num(mv["cost"]) != 300000 || num(mv["saves"]) != 5197000 || mv["flight"] != "UA21/ORD" {
		t.Errorf("the ferry of the plan: %v", mv)
	}
	for _, x := range moves[1:] {
		mv := x.(map[string]any)
		if mv["kind"] != "swap" || num(mv["cost"]) != 50000 || (mv["flight"] == dayplan.Key(one) && (mv["aircraft"] != "N2" || mv["was"] != "N1" || num(mv["passengers"]) != 100)) {
			t.Errorf("a swap of the plan: %v", mv)
		}
	}
	lines := map[string][2]int{}
	for _, x := range plan["lines"].([]any) {
		l := x.(map[string]any)
		lines[fmt.Sprint(l["name"])] = [2]int{num(l["cost"]), num(l["before"])}
	}
	for name, want := range map[string][2]int{"swaps": {200000, 0}, "cancelled flights": {0, 1200000}, "passengers with no seat": {0, 4200000}, "ferries": {300000, 0}, "passenger delay": {3000, 0}, "aircraft out of place": {0, 300000}} {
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
	// no move, and 500,000 + 2 x 3,000 under the plan.
	_, v = call("GET", "/carrier/UA/recovery?plan=1", "", nil)
	if plan, _ = v["plan"].(map[string]any); num(plan["before"]) != 9900000 || num(plan["cost"]) != 506000 || num(v["policy"].(map[string]any)["cancels"]) != 0 {
		t.Errorf("with the passengers at 2 the plan is %v at %v, and the policy %v", plan["before"], plan["cost"], v["policy"])
	}
	call("POST", "/carrier/UA/act", token, airline.Action{Kind: "recovery", Policy: "passengers=1 morning=0"})
	// With the morning at 0, N1 at Denver tonight costs nothing: the day
	// with no move is 5,400,000.
	_, v = call("GET", "/carrier/UA/recovery?plan=1", "", nil)
	if plan, _ = v["plan"].(map[string]any); num(plan["before"]) != 5400000 {
		t.Errorf("with the morning at 0 the day with no move is %v, want 5400000", plan["before"])
	}
	// The lever that solves: the desk carries the plan out. N2 gets the 2
	// legs of N1, and N1 the 2 legs of N2. The ferry of N1 does not fly:
	// N1 is at Denver, which is no crew base of UA, and the 1 flight of UA
	// from Chicago to Denver is UA21, which waits for N1. No leg brings
	// pilots to N1, and the crew member's machine refuses them. Until 1
	// January 2027 the plan of the day had pilots of Chicago at N1 with
	// no leg that carried them, and the ferry flew.
	//
	// So UA21 has no aircraft, and UA22, which N1 can fly from Denver,
	// has its crew at Chicago: 2 cancelled flights, 1,200,000, and their
	// 40 passengers with no seat, 1,200,000. The day costs
	// 2,400,000, where it cost 5,700,000 with no move and where the plan
	// said 503,000. That the solver plans a ferry which no crew can fly
	// is an open entry of docs/known-defects.md ("The desk's solver plans
	// a ferry for an aircraft that no crew can come to"): when it is
	// closed, the plan that is asked for above has no ferry in it, and
	// this part has the figures of that plan.
	code, out = call("POST", "/carrier/UA/act", token, airline.Action{Kind: "solve"})
	if code != 200 || !strings.Contains(fmt.Sprint(out["result"]), "the desk solved the day (a seat asked) and carried the plan out") {
		t.Fatalf("the lever that solves: %d %v", code, out)
	}
	_, v = call("GET", "/carrier/UA/recovery", "", nil)
	last, _ := v["last"].(map[string]any)
	done, _ := last["done"].(map[string]any)
	if last == nil || last["choice"] != "take" || last["why"] != "a seat asked" || done == nil {
		t.Fatalf("the last plan of the desk: %v", last)
	}
	steps, _ := done["steps"].([]any)
	const noFerry = "no ferry N1 DEN-ORD: no crew is with N1 at DEN: the reserve crew is at ORD, and N1 is at DEN: a crew comes to an aircraft only on a leg that flies there"
	if num(done["swapped"]) != 4 || num(done["ferried"]) != 0 || num(done["refused"]) != 1 || num(done["cancelled"]) != 0 || len(steps) != 5 || steps[4] != noFerry {
		t.Errorf("the desk did %v: want 4 legs with another aircraft, and the ferry refused with the words %q", done, noFerry)
	}
	if then := done["then"].(map[string]any); num(then["cancelled"]) != 2 || num(then["no_seat"]) != 40 || num(then["delay_min"]) != 0 || num(then["late"]) != 0 || num(then["pax_delay_min"]) != 0 || num(then["ferries"]) != 0 || num(done["then_cost"]) != 2400000 {
		t.Errorf("the day after the plan: %v at %v, want 2 flights cancelled, 40 passengers with no seat, no delay and 2,400,000", then, done["then_cost"])
	}
	to, back := s.fate.Of(s.Manifest.Flights[2]), s.fate.Of(s.Manifest.Flights[3])
	if a := s.fate.Of(one); a.Cancelled || a.DepDelay != 0 || s.fate.Aircraft(one) != "N2" || !to.Cancelled || to.Reason != "no aircraft: N1 is at DEN" ||
		!back.Cancelled || back.Reason != "crew: the crew is at ORD" || len(s.fate.Ferries("UA")) != 0 {
		t.Errorf("UA1 after the plan: %+v with %s; UA21 is %q and UA22 %q; %d ferries: want UA1 on time with N2, UA21 with no aircraft, UA22 with its crew at ORD, and no ferry",
			a, s.fate.Aircraft(one), to.Reason, back.Reason, len(s.fate.Ferries("UA")))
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
