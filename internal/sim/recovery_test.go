package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/mvt"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// A seat cancels a flight, the aircraft stays where it is, and a ferry
// brings it to its next leg. On a world of real sockets: the lever says
// which legs have no aircraft, the aircraft list has them, the ferry gives
// the next leg its aircraft back on time, and the ferry is on the
// scorecard when it has left.
func TestACancelLeavesTheAircraftAndAFerryBringsIt(t *testing.T) {
	s := bootWorld(t, Options{DecisionWindow: 3 * time.Second})
	// The world's own server, with what it puts between a request and the
	// world: a route that the world answers and its server does not pass
	// on is a route that nobody can call.
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	call := func(method, path, token string, body any) (int, map[string]any) {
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
	// A line of the first carrier whose second leg leaves from where the
	// first one lands, and not from where it began.
	cc := s.Manifest.Carriers[0].Designator
	lines := map[string][]world.Flight{}
	for _, f := range s.Flights[cc] {
		lines[f.Tail] = append(lines[f.Tail], f)
	}
	var tails []string
	for tail := range lines {
		tails = append(tails, tail)
	}
	sort.Strings(tails)
	var first, second world.Flight
	for _, tail := range tails {
		legs := lines[tail]
		sort.Slice(legs, func(i, j int) bool { return legs[i].DepMin < legs[j].DepMin })
		if len(legs) >= 2 && legs[0].DepMin >= 300 && legs[1].From == legs[0].To && legs[1].From != legs[0].From && !s.fate.Of(legs[0]).Cancelled && !s.fate.Of(legs[1]).Cancelled {
			first, second = legs[0], legs[1]
			break
		}
	}
	if first.Tail == "" {
		t.Fatal("the world has no line of 2 legs to cancel the first of")
	}
	// What the day had for the second leg before anything was cancelled:
	// a slot of its own, on some days.
	planned := s.fate.Of(second)
	// 200 minutes before the first leg, with the clock stopped.
	now := first.DepMin - 200
	s.clock.Sync(time.Now(), float64(now), 0)
	_, taken := call("POST", "/carrier/"+cc+"/take", "", map[string]string{"holder": "ops"})
	token, _ := taken["token"].(string)
	// The seat runs operations control by hand. On autopilot the desk
	// recovers the line itself, at once, and this test pulls the levers.
	if code, res := call("POST", "/carrier/"+cc+"/departments", token, map[string]any{"department": "ops", "manual": true}); code != 200 {
		t.Fatalf("departments %d %v", code, res)
	}

	code, res := call("POST", "/carrier/"+cc+"/act", token, airline.Action{Kind: "cancel", Flight: first.Carrier + first.Number, Board: first.From})
	said, _ := res["result"].(string)
	if code != 200 || !strings.Contains(said, first.Tail+" stays at "+first.From) || !strings.Contains(said, flightName(second)) {
		t.Fatalf("the cancel lever answered %d %q, want the aircraft that stays and %s named", code, said, flightName(second))
	}
	if a := s.fate.Of(second); a.Reason != "no aircraft: "+first.Tail+" is at "+first.From {
		t.Fatalf("%s after the cancellation: %+v", flightName(second), a)
	}
	// The aircraft list has it among the aircraft that are out of place.
	// The day's own crew cancellations can leave others there.
	outOfPlace := func() map[string]any {
		code, fleet := call("GET", "/carrier/"+cc+"/aircraft", "", nil)
		if code != 200 {
			t.Fatalf("the aircraft list answered %d", code)
		}
		list, _ := fleet["out_of_place"].([]any)
		for _, x := range list {
			if one := x.(map[string]any); one["tail"] == first.Tail {
				return one
			}
		}
		return nil
	}
	if one := outOfPlace(); one == nil || one["at"] != first.From || !strings.Contains(strings.Join(texts(one["stranded"]), " "), flightName(second)) {
		t.Errorf("%s on the list of aircraft out of place: %v", first.Tail, one)
	}

	// The ferry leaves when its crew is at the aircraft: at the time the
	// cancelled leg was to leave. It takes the shortest block that the
	// schedule has over the pair. That is no longer than the first leg's,
	// so it lands no later than the first leg was due to, and the second
	// leg leaves on time.
	code, res = call("POST", "/carrier/"+cc+"/act", token, airline.Action{Kind: "ferry", Flight: second.Carrier + second.Number, Board: second.From})
	said, _ = res["result"].(string)
	if code != 200 || !strings.Contains(said, first.Tail+" flies "+first.From+"-"+second.From+" empty") {
		t.Fatalf("the ferry lever answered %d %q", code, res)
	}
	ferries := s.fate.Ferries(cc)
	if len(ferries) != 1 || ferries[0].Out != first.DepMin || ferries[0].In != ferries[0].Out+s.ferryBlock(first.From, second.From) || ferries[0].In > first.ArrMin {
		t.Fatalf("the ferry in the plan: %+v, want off at %d", ferries, first.DepMin)
	}
	if a := s.fate.Of(second); a.Cancelled || a.LateAircraft != 0 || a.DepDelay != planned.DepDelay-planned.LateAircraft {
		t.Errorf("%s after the ferry: %+v, and before the cancellation it was %+v", flightName(second), a, planned)
	}
	if one := outOfPlace(); one != nil {
		t.Errorf("after the ferry %s is still out of place: %v", first.Tail, one)
	}
	// A ferry of an aircraft that is where the leg begins is refused.
	if code, res := call("POST", "/carrier/"+cc+"/act", token, airline.Action{Kind: "ferry", Tail: first.Tail, To: first.From}); code == 200 {
		t.Errorf("a ferry to where the aircraft is was taken: %v", res)
	}
	// The ferry costs nothing until it leaves, and then what a flight
	// with nobody on it costs.
	fe := ferries[0]
	if c := (seatWorld{s}).scoreAt(cc, float64(fe.Out-1)).Costs["ferry flights"]; c != 0 {
		t.Errorf("the ferry cost %d before it left", c)
	}
	want := s.ferryCost(cc, fe.Aircraft, fe.From, fe.To, fe.In-fe.Out)
	if c := (seatWorld{s}).scoreAt(cc, float64(fe.Out)).Costs["ferry flights"]; c != want || c <= 0 {
		t.Errorf("the ferry cost %d on the scorecard, want %d", c, want)
	}
}

func texts(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

// A ferry says its movements as every flight does. The departure of
// UA9001, N1, from Chicago for Boston on the 26th: off the blocks at 0715,
// off the ground at 0727, expected at 0915, nobody on board. The arrival:
// on the ground at 0907, on the blocks at 0915. jetway reads both back.
func TestAFerrySaysItsMovements(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	fe := dayplan.Ferry{Carrier: "UA", Number: "9001", Aircraft: "N1", From: "ORD", To: "BOS", Out: 7*60 + 15, In: 9*60 + 15}
	dep, err := ferryMovement(fe, day, true).Build()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"MVT", "UA9001/26.N1.ORD", "AD0715/0727", "EA0915 BOS", "PX0", "SI FERRY FLIGHT NO PASSENGERS"} {
		if !strings.Contains(dep, want) {
			t.Errorf("the departure message has no %q:\n%s", want, dep)
		}
	}
	got, err := mvt.Parse(dep)
	if err != nil || got.Flight != "UA9001" || got.Registration != "N1" || got.Station != "ORD" || got.AD == nil || got.AD.First != "0715" || got.EA == nil || got.EA.Airport != "BOS" {
		t.Errorf("jetway reads the departure back as %+v (%v)", got, err)
	}
	arr, err := ferryMovement(fe, day, false).Build()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"UA9001/26.N1.BOS", "AA0907/0915"} {
		if !strings.Contains(arr, want) {
			t.Errorf("the arrival message has no %q:\n%s", want, arr)
		}
	}
}

// A reserve crew rides the first flight from a crew base that it can
// still report for. The hub is Los Angeles. UA5 from Chicago is cancelled
// for crew: UA4 comes in 7 hours late and its crew is over the limits. At
// 2000, 3 flights are still to leave Los Angeles for Chicago: UA4 itself,
// which lands at 0500 on the next morning, UA40 at 0600 and UA41 at 0700.
// The reserve rides UA4, the aircraft that UA5 waits for. UA5 leaves when
// that aircraft has turned, at 0530, 390 minutes late: no later than it
// was to leave with its own crew.
func TestAReserveRidesTheFirstFlightFromABase(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "LAX"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 7 * 60, ArrMin: 9 * 60, Tail: "N1"},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "ORD", DepMin: 9*60 + 50, ArrMin: 12 * 60, Tail: "N1"},
		{Carrier: "UA", Number: "0003", From: "ORD", To: "LAX", DepMin: 13 * 60, ArrMin: 17 * 60, Tail: "N1"},
		{Carrier: "UA", Number: "0004", From: "LAX", To: "ORD", DepMin: 18 * 60, ArrMin: 22 * 60, Tail: "N1"},
		{Carrier: "UA", Number: "0005", From: "ORD", To: "BOS", DepMin: 23 * 60, ArrMin: 25 * 60, Tail: "N1"},
		{Carrier: "UA", Number: "0041", From: "LAX", To: "ORD", DepMin: 27 * 60, ArrMin: 31 * 60, Tail: "N5"},
		{Carrier: "UA", Number: "0040", From: "LAX", To: "ORD", DepMin: 26 * 60, ArrMin: 30 * 60, Tail: "N4"},
	}}
	late := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0004" {
			return 420, 420
		}
		return 0, 0
	}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		fate: dayplan.BuildWith(m, day, late, dayplan.Options{Calm: true}), Flights: map[string][]world.Flight{"UA": m.Flights}}
	s.clock.Sync(time.Now(), 20*60, 0)
	five := m.Flights[4]
	if a := s.fate.Of(five); !a.ForCrew() {
		t.Fatalf("UA5 away from the base: %+v", a)
	}
	list := s.rides("UA", "UA", "ORD", "", 20*60)
	if len(list) != 3 || list[0].on.Number != "0004" || list[0].in != 29*60 || list[1].on.Number != "0040" || list[2].on.Number != "0041" {
		t.Fatalf("the flights that a reserve can ride to ORD, the first to land first: %+v", list)
	}
	// A reserve reports an hour before the flight that it rides. At 0030
	// UA4 leaves in 30 minutes, and it is no longer a ride.
	if later := s.rides("UA", "UA", "ORD", "", 24*60+30); len(later) != 2 || later[0].on.Number != "0040" {
		t.Errorf("the rides at 0030: %+v", later)
	}
	// From a crew base that the carrier does not have, nothing.
	if none := s.rides("UA", "UA", "ORD", "BOS", 20*60); len(none) != 0 {
		t.Errorf("rides from a station that is no crew base: %+v", none)
	}
	res, err := s.positionCrew(five, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res, "a reserve crew from LAX rides UA4 LAX-ORD, in at 0500") || !strings.Contains(res, "UA5 ORD-BOS leaves 0530 (+390)") {
		t.Errorf("the lever said %q", res)
	}
	if a := s.fate.Of(five); a.Cancelled || !a.Reserve || a.DepDelay != 390 {
		t.Errorf("UA5 with the positioned crew: %+v", a)
	}
	// A flight with a crew is not given another.
	if _, err := s.positionCrew(m.Flights[0], ""); err == nil || !strings.Contains(err.Error(), "flight UA0001 from ORD is in and cannot be covered") {
		t.Errorf("a crew positioned for a flight that has one: %v", err)
	}
}

// A cancellation that the world has heard is final. A seat is asked about
// a crew in real time, and at a fast pace its answer can come after the
// cancellation was announced. Until 23 December 2026 that answer brought
// the flight back, with its passengers moved and its flight plan
// withdrawn.
func TestAnAnswerAfterTheAnnouncementBringsNoFlightBack(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 7 * 60, ArrMin: 9 * 60, Tail: "N1", Seats: 150},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "ORD", DepMin: 10 * 60, ArrMin: 12 * 60, Tail: "N1", Seats: 150},
	}}
	wf := workforce.New(m, day, nil)
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, Workforce: wf,
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Staff: wf}), Flights: map[string][]world.Flight{"UA": m.Flights}}
	s.clock.Sync(time.Now(), 5*60, 0)
	f := m.Flights[0]
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "crew duty limit: a test" })
	// Before the announcement a standby crew brings the flight back.
	if _, err := s.callStandbyReserve(f); err != nil || s.fate.Of(f).Cancelled {
		t.Fatalf("a standby crew before the announcement: %v, %+v", err, s.fate.Of(f))
	}
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "crew duty limit: a test" })
	s.announced.Store(dayplan.Key(f), true)
	// The answer is the refusal of the flight's machine: a flight whose
	// cancellation the world has heard is cancelled, and it has no move
	// that covers it. Until 1 January 2027 the lever said "too late" in
	// words of its own.
	var refused *laws.Refusal
	if _, err := s.callStandbyReserve(f); !errors.As(err, &refused) || refused.Is != laws.FlightCancelled || !strings.Contains(refused.Why, "the world has heard the cancellation") {
		t.Errorf("a standby crew after the announcement: %v", err)
	}
	if !s.fate.Of(f).Cancelled {
		t.Error("the flight came back after its cancellation was announced")
	}
}

// A day that is worked again with nothing changed is the same day. Each
// line of a compiled world, with its crews by name, is worked again before
// the day and at 4 times in it. No leg changes and the day's summary
// stands. The plan works a line again each time something touches it, so
// a pass that is not the same twice changes flights that nothing touched:
// it lost the minutes a flight makes up in the air, and it took a late
// leg still on the ground to have left at its scheduled time.
//
// 1 thing of a leg follows the day: the reason of a leg that has no
// aircraft says where its aircraft is. The test makes such a leg itself.
// It takes the first aircraft of the world with a line of this form: a
// leg that comes in to an airport B, a leg from B to an airport A, a leg
// from A, and a later leg from B that leaves between 1205 and 1700. It
// cancels the leg from B to A before the day. The aircraft stays at B,
// the leg from A has no aircraft, and the later leg leaves B with the
// aircraft. At 1800 the reason of the leg from A names the last leg on
// which the aircraft has left, and at 2300 a later one. The test takes
// such a change of a reason, of a leg that had no aircraft and has none,
// and no other change. Until 31 December 2026 the reason of such a leg
// named an airport that the aircraft had left.
//
// With the blocks of 1 January 2027 the aircraft is WU2014 of easyJet.
// U244 from MAN is in at BFS at 0905. The test cancels U229 from BFS to
// LPL, which leaves at 1124. U230 from LPL at 1257 has no aircraft:
// "WU2014 is at BFS". WU2014 leaves BFS at 1447 on U23 and BRS at 1652 on
// U24, and its next leg leaves BFS at 1903. At 1800 the reason of U230
// is "no aircraft: WU2014 left BRS at 1652 on U24". Until that day the
// test named a leg that the draw of 26 November left with no aircraft
// (U2526 from BOD). The schedule of the world has other minutes now, and
// on none of the 90 days from 26 November does the draw leave such a leg.
func TestADayWorkedAgainIsTheSameDay(t *testing.T) {
	m := smallWorld(t)
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	lines, order := map[string][]world.Flight{}, []string{}
	for _, f := range m.Flights {
		if f.Tail == "" {
			continue
		}
		k := f.Carrier + "/" + f.Tail
		if lines[k] == nil {
			order = append(order, k)
		}
		lines[k] = append(lines[k], f)
	}
	var p *dayplan.Plan
	var legs []world.Flight
	var bare world.Flight
	for _, k := range order {
		l := lines[k]
		sort.SliceStable(l, func(a, b int) bool { return l[a].DepMin < l[b].DepMin })
		for i := 1; i+1 < len(l) && p == nil; i++ {
			in, cancelled, none := l[i-1], l[i], l[i+1]
			if in.To != cancelled.From || none.From != cancelled.To || none.From == cancelled.From {
				continue
			}
			for _, later := range l[i+2:] {
				if later.From != cancelled.From {
					continue
				}
				if later.DepMin > 12*60+5 && later.DepMin < 17*60 {
					wf := workforce.New(m, day, nil)
					q := dayplan.BuildWith(m, day, delayFor, dayplan.Options{Staff: wf, Cancel: map[string]string{dayplan.Key(cancelled): "cancelled by the test"}})
					if !q.Of(in).Cancelled && q.Of(none).NoAircraft() && q.Of(none).Reason == "no aircraft: "+none.Tail+" is at "+cancelled.From && !q.Of(later).Cancelled {
						p, legs, bare = q, l, none
						t.Logf("the test cancels %s, which leaves at %s: %s at %s has %q, and %s leaves %s at %s", flightName(cancelled), hhmm(cancelled.DepMin), flightName(none), hhmm(none.DepMin), q.Of(none).Reason, flightName(later), later.From, hhmm(later.DepMin+q.Of(later).DepDelay))
					}
				}
				break
			}
		}
	}
	if p == nil {
		t.Fatal("no aircraft of the world has a line for the test's cancellation")
	}
	_, _, built := p.Picture()
	if built.LateAircraft == 0 || built.Duties == 0 {
		t.Fatalf("the day has no late aircraft or no duties to work again: %+v", built)
	}
	followed := map[int][]string{}
	for _, now := range []int{-1, 6 * 60, 12 * 60, 18 * 60, 23 * 60} {
		was := map[string]dayplan.Flight{}
		for _, f := range m.Flights {
			was[dayplan.Key(f)] = p.Of(f)
		}
		seen := map[string]bool{}
		for _, f := range m.Flights {
			if k := f.Carrier + "/" + f.Tail; f.Tail != "" && !seen[k] {
				seen[k] = true
				for _, g := range p.Replan(m, f.Carrier, f.Tail, now) {
					before, after := was[dayplan.Key(g)], p.Of(g)
					if before.NoAircraft() && after.NoAircraft() {
						reason := after.Reason
						if after.Reason = before.Reason; after == before {
							followed[now] = append(followed[now], flightName(g)+": "+reason)
							continue
						}
					}
					t.Errorf("worked again at %d with nothing changed, %s is now %+v", now, flightName(g), p.Of(g))
				}
			}
		}
		if _, _, sum := p.Picture(); sum != built {
			t.Errorf("after the day was worked again at %d its summary is %+v, and it was %+v", now, sum, built)
		}
	}
	// The last leg on which the aircraft has left at 1800.
	var gone world.Flight
	for _, l := range legs {
		if a := p.Of(l); !a.Cancelled && l.DepMin+a.DepDelay < 18*60 {
			gone = l
		}
	}
	want := flightName(bare) + ": no aircraft: " + bare.Tail + " left " + gone.From + " at " + hhmm(gone.DepMin+p.Of(gone).DepDelay) + " on " + gone.Carrier + strings.TrimLeft(gone.Number, "0")
	if got := followed[18*60]; len(got) != 1 || got[0] != want || gone.DepMin <= bare.DepMin {
		t.Errorf("the reasons that followed an aircraft at 1800: %q, want %q", got, want)
	}
	if len(followed[-1])+len(followed[6*60])+len(followed[12*60]) != 0 {
		t.Errorf("a reason followed an aircraft before 1800: %v", followed)
	}
	for _, r := range followed[23*60] {
		if !strings.Contains(r, ": no aircraft: W") || !strings.Contains(r, " left ") {
			t.Errorf("at 2300 the reason %q does not say which leg the aircraft left on", r)
		}
	}
}

// The world's own server passes on every part of the world. A request
// goes to the lobby's cache, and the cache hands it to the world. A part
// of the world that the cache does not pass on answers 404 in a running
// world and 200 in a test that asks the world itself. That happened to
// the list of aircraft and to the list of a cancelled flight's
// passengers, on the day each was written.
func TestTheWorldsServerPassesEveryPartOn(t *testing.T) {
	world, cache := reflect.TypeOf(seatWorld{}), reflect.TypeOf(&lobbyCache{})
	for i := 0; i < world.NumMethod(); i++ {
		name := world.Method(i).Name
		if _, ok := cache.MethodByName(name); !ok {
			t.Errorf("the world answers %s and the lobby's cache does not pass it on", name)
		}
	}
}

// answer waits for a carrier's 1 open decision and answers it.
func answer(t *testing.T, s *Sim, code, token, option string) airline.Decision {
	t.Helper()
	var inbox []airline.Decision
	for wait := time.Now().Add(worldWait); len(inbox) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("%s was asked nothing", code)
		}
		inbox = s.Airline.Inbox(code)
	}
	if len(inbox) != 1 {
		t.Fatalf("%s has %d decisions open, want 1: %+v", code, len(inbox), inbox)
	}
	if err := s.Airline.Answer(code, token, inbox[0].ID, option); err != nil {
		t.Fatalf("the answer %q: %v", option, err)
	}
	return inbox[0]
}

func optionKeys(d airline.Decision) string {
	var keys []string
	for _, o := range d.Options {
		keys = append(keys, o.Key)
	}
	return strings.Join(keys, ", ")
}

// The operations seat is asked about legs that have no aircraft. At 0600
// UA1 from Chicago is cancelled and N1 stays there: UA2 from Boston has
// no aircraft. N2 of the same type lands at Boston at 0700, and its next
// leg leaves at 1500. The seat is asked once, for the aircraft, with 4
// choices: let the desk recover the line, which is what happens when
// nobody answers, cancel the legs, ferry N1 to Boston, or swap with N2. While the
// question is open the cancellation of UA2 is not announced. The seat
// answers ferry: N1 flies to Boston with its crew, and UA2 flies.
func TestTheSeatIsAskedAboutLegsWithNoAircraft(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "738"}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		leg("0002", "BOS", "ORD", 9*60+50, 12*60, "N1"),
		leg("0003", "ORD", "LAX", 13*60, 17*60, "N1"),
		leg("0021", "ORD", "BOS", 5*60, 7*60, "N2"),
		leg("0022", "BOS", "JFK", 15*60, 16*60, "N2"),
	}}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true}), Flights: map[string][]world.Flight{"UA": m.Flights},
		Airline: airline.New(20 * time.Second)}
	s.clock.Sync(time.Now(), 6*60, 0)
	_, token, err := s.Airline.Take("UA", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	one, two := m.Flights[0], m.Flights[1]
	s.fate.Update(one, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	s.askStranded(context.Background(), s.replan(one))
	var asked []airline.Decision
	for wait := time.Now().Add(worldWait); len(asked) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("the seat was asked nothing")
		}
		asked = s.Airline.Inbox("UA")
	}
	if _, held := s.deciding.Load(dayplan.Key(two)); !held {
		t.Error("the cancellation of UA2 is not held while the seat is asked about it")
	}
	// The seat is asked once for a leg, however often the day comes to it.
	go s.askAircraft(context.Background(), two)
	time.Sleep(100 * time.Millisecond)
	d := answer(t, s, "UA", token, "ferry")
	if d.Department != "ops" || d.Title != "UA2 BOS-ORD has no aircraft: N1 is at ORD" || d.Default != "recover" {
		t.Errorf("the question: %+v", d)
	}
	if got := optionKeys(d); got != "recover, cancel, ferry, swap N2" {
		t.Errorf("the choices are %q, want recover, cancel, ferry, swap N2", got)
	}
	if !strings.Contains(d.Options[2].Label, "ferry N1 ORD-BOS, 120 minutes in the air") || !strings.Contains(d.Options[3].Label, "its next leg UA22 BOS-JFK leaves at 1500") {
		t.Errorf("the labels: %q and %q", d.Options[2].Label, d.Options[3].Label)
	}
	for wait := time.Now().Add(worldWait); s.fate.Of(two).Cancelled; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("UA2 after the seat answered ferry: %+v", s.fate.Of(two))
		}
	}
	// The crew of UA1 is at the aircraft at 0700: off then, in at 0900.
	if fe := s.fate.Ferries("UA"); len(fe) != 1 || fe[0].Out != 7*60 || fe[0].In != 9*60 || fe[0].To != "BOS" {
		t.Errorf("the ferry: %+v", fe)
	}
	for wait := time.Now().Add(worldWait); ; time.Sleep(10 * time.Millisecond) {
		if _, held := s.deciding.Load(dayplan.Key(two)); !held {
			break
		}
		if time.Now().After(wait) {
			t.Fatal("UA2 is still held after the answer")
		}
	}
}

// sickCrewAtAnOutstation is the world of the crew tests at noon: the crew
// of UA2 from Los Angeles has called in sick, Chicago is the only crew
// base, and a standby crew is at Chicago. UA13 leaves Chicago at 1345 and
// lands at Los Angeles at 1815. UA2 has the times given.
func sickCrewAtAnOutstation(t *testing.T, backDep, backArr int) (*Sim, world.Flight) {
	t.Helper()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "E75", Seats: 50}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}}, Flights: []world.Flight{
		leg("0001", "ORD", "LAX", 8*60, 12*60+30, "N0"),
		leg("0002", "LAX", "ORD", backDep, backArr, "N0"),
		leg("0011", "ORD", "BOS", 8*60, 10*60, "N2"),
		leg("0012", "BOS", "ORD", 10*60+45, 13*60, "N2"),
		leg("0013", "ORD", "LAX", 13*60+45, 18*60+15, "N2"),
	}}
	wf := workforce.New(m, day, nil)
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, Workforce: wf,
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Staff: wf}), Flights: map[string][]world.Flight{"UA": m.Flights},
		Airline: airline.New(20 * time.Second)}
	s.clock.Sync(time.Now(), 12*60, 0)
	back := m.Flights[1]
	if r := wf.Roster("UA"); r.IsBase("LAX") || s.fate.Of(back).Duty != 2 {
		t.Fatalf("UA2 is the second duty's, and LAX is no crew base: bases %v, fate %+v", r.Bases, s.fate.Of(back))
	}
	wf.SickCalls("UA", 1, "noon", day.Add(12*time.Hour))
	s.fate.Replan(m, "UA", "N0", 12*60)
	s.fate.Replan(m, "UA", "N2", 12*60)
	if a := s.fate.Of(back); !a.ForCrew() {
		t.Fatalf("UA2 from LAX with a sick crew: %+v", a)
	}
	if a := s.fate.Of(m.Flights[4]); a.Cancelled {
		t.Fatalf("UA13 is flown by a crew that was at work at noon: %+v", a)
	}
	if got := wf.AddStandby("UA", "ORD", 1); got != 1 {
		t.Fatalf("%d standby crews came", got)
	}
	return s, back
}

// The crew desk of a carrier that nobody runs positions a reserve when the
// flight then leaves no more than 3 hours late. UA13 is in at 1815, and a
// crew that rides it can leave at 1845. A flight that was due out at 1700
// is then 105 minutes late, and the desk positions the crew. A flight that
// was due out at 1530 would be 195 minutes late: the desk cancels it, and
// so would a seat that did not answer. Until 23 December 2026 the desk
// cancelled both.
func TestTheCrewDeskPositionsAReserveByItself(t *testing.T) {
	s, back := sickCrewAtAnOutstation(t, 17*60, 21*60)
	s.askCrew(context.Background(), back, s.fate.Of(back))
	if a := s.fate.Of(back); a.Cancelled || !a.Reserve || a.DepDelay != 105 {
		t.Errorf("the 1700 of a carrier that nobody runs: %+v", a)
	}
	positioned := false
	for _, e := range s.Airline.Tape("UA") {
		if e.Kind == "action" && strings.Contains(e.Text, "a reserve crew from ORD rides UA13 ORD-LAX, in at 1815. UA2 LAX-ORD leaves 1845 (+105)") {
			positioned = true
		}
	}
	if !positioned {
		t.Errorf("the tape does not say that the desk positioned a crew: %+v", s.Airline.Tape("UA"))
	}

	s, back = sickCrewAtAnOutstation(t, 15*60+30, 20*60+30)
	s.askCrew(context.Background(), back, s.fate.Of(back))
	if a := s.fate.Of(back); !a.ForCrew() {
		t.Errorf("the 1530 when a crew can leave at 1845: %+v", a)
	}
	_, token, err := s.Airline.Take("UA", "crew")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "crew", true); err != nil {
		t.Fatal(err)
	}
	go s.askCrew(context.Background(), back, s.fate.Of(back))
	if d := answer(t, s, "UA", token, "cancel"); d.Default != "cancel" || optionKeys(d) != "cancel, position" {
		t.Errorf("the question when the flight would leave 195 minutes late: default %q, choices %q", d.Default, optionKeys(d))
	}
}

// The crew seat may position a reserve. Chicago is the only crew base.
// N0 flies to Los Angeles in the morning, and a second crew brings it back
// at 1700. At noon every crew member who has not reported calls in sick:
// the second crew does, at Los Angeles, and so do the reserves. A standby
// crew then comes in at Chicago. The seat is asked about the 1700: cancel
// it, or position a reserve crew on UA13, which leaves Chicago at 1345
// with a crew that was at work at noon and lands at 1815. The seat
// positions the crew, and the 1700 leaves at 1845, 105 minutes late.
func TestTheCrewSeatMayPositionAReserve(t *testing.T) {
	s, back := sickCrewAtAnOutstation(t, 17*60, 21*60)
	_, token, err := s.Airline.Take("UA", "crew")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "crew", true); err != nil {
		t.Fatal(err)
	}
	go s.askCrew(context.Background(), back, s.fate.Of(back))
	// While the seat is asked, the cancellation is not announced.
	for wait := time.Now().Add(worldWait); len(s.Airline.Inbox("UA")) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("the seat was asked nothing")
		}
	}
	if _, held := s.deciding.Load(dayplan.Key(back)); !held {
		t.Error("the cancellation of the 1700 is not held while the crew seat is asked about it")
	}
	d := answer(t, s, "UA", token, "position")
	if got := optionKeys(d); d.Department != "crew" || got != "cancel, position" || d.Default != "position" {
		t.Errorf("the crew question is of %q with the choices %q and the default %q", d.Department, got, d.Default)
	}
	if want := "position a reserve crew from ORD on UA13 ORD-LAX (leaves 1845)"; d.Options[1].Label != want {
		t.Errorf("the choice reads %q, want %q", d.Options[1].Label, want)
	}
	for wait := time.Now().Add(worldWait); s.fate.Of(back).Cancelled; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the 1700 after the seat positioned a crew: %+v", s.fate.Of(back))
		}
	}
	if a := s.fate.Of(back); !a.Reserve || a.DepDelay != 105 {
		t.Errorf("the 1700 with the positioned crew: %+v", a)
	}
}

// A carrier that nobody runs recovers a line by itself. UA1 from Chicago
// is cancelled at 0600 and UA2 from Boston has no aircraft. Nobody holds
// the seat. The desk ferries N1 to Boston with the crew of UA1, UA2 flies,
// and the carrier's tape says what the desk did. Until 23 December 2026 a
// carrier on autopilot cancelled every leg that its aircraft could not
// reach.
func TestACarrierThatNobodyRunsRecoversALine(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "738"}
	}
	// N2 is at Boston from 0700 and is due out at 1500, and UA30 leaves
	// Chicago for Boston at 0730. The desk tries a swap with N2, which
	// leaves UA2 with an aircraft and no crew, and asks for a ride for a
	// reserve. It keeps the ferry, which is 1 step. The answer about rides
	// once read the day's plan while the plan waited for it, and a world
	// with a spare aircraft stopped here.
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		leg("0002", "BOS", "ORD", 9*60+50, 12*60, "N1"),
		leg("0003", "ORD", "LAX", 13*60, 17*60, "N1"),
		leg("0021", "ORD", "BOS", 5*60, 7*60, "N2"),
		leg("0022", "BOS", "JFK", 15*60, 16*60, "N2"),
		leg("0030", "ORD", "BOS", 7*60+30, 9*60+20, "N3"),
	}}
	build := func() *Sim {
		s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
			fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true}), Flights: map[string][]world.Flight{"UA": m.Flights},
			Airline: airline.New(20 * time.Second)}
		s.clock.Sync(time.Now(), 6*60, 0)
		return s
	}
	one, two := m.Flights[0], m.Flights[1]
	cancel := func(s *Sim) {
		s.fate.Update(one, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
		s.askStranded(context.Background(), s.replan(one))
	}
	said := func(s *Sim, words string) bool {
		for wait := time.Now().Add(worldWait); time.Now().Before(wait); time.Sleep(10 * time.Millisecond) {
			for _, e := range s.Airline.Tape("UA") {
				if e.Kind == "action" && strings.Contains(e.Text, words) {
					return true
				}
			}
		}
		return false
	}
	s := build()
	cancel(s)
	if !said(s, "the desk recovered the line of UA2 BOS-ORD: ferry N1 ORD-BOS. 1 flights cancelled where 2 were") {
		// Fatal: when the desk has stopped with the plan's lock held, the
		// next read of the plan would wait for ever.
		t.Fatalf("the tape does not say what the desk did: %+v", s.Airline.Tape("UA"))
	}
	if a := s.fate.Of(two); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA2 after the desk's recovery: %+v", a)
	}
	if fe := s.fate.Ferries("UA"); len(fe) != 1 || fe[0].Out != 7*60 || fe[0].To != "BOS" {
		t.Errorf("the desk's ferry: %+v", fe)
	}
	// Boston is closed: no ferry flies there, and the desk leaves the leg.
	s = build()
	s.closed = map[string]bool{"BOS": true}
	cancel(s)
	if !said(s, "the desk leaves UA2 BOS-ORD: its airport is closed") {
		t.Errorf("the tape with Boston closed: %+v", s.Airline.Tape("UA"))
	}
	if a := s.fate.Of(two); !a.NoAircraft() || len(s.fate.Ferries("UA")) != 0 {
		t.Errorf("UA2 with Boston closed: %+v, and %d ferries", a, len(s.fate.Ferries("UA")))
	}
}

// The desk's night: an aircraft that the day before left where its line
// does not begin is brought back before the morning. The line of N1 is
// UA41 BOS-ORD 0800-1000 and UA42 ORD-DEN 1100-1300.
//
// N1 begins the day at Chicago, the crew base, and UA41 has no aircraft.
// At 0000 the desk of a carrier that nobody runs asks for a ferry. No crew
// is with N1: reserve pilots are at it 90 minutes after the call, off at
// 0130, 2 hours, in at 0330. UA41 flies, and no flight is cancelled where
// 1 was. A seat that holds operations by hand is left to decide.
//
// The whole path: operations cancel UA42 at noon, N1 stays at Chicago,
// the day turns, and the tape of the new day has the desk's ferry.
func TestTheDeskBringsBackAnAircraftThatTheNightLeft(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0041", From: "BOS", To: "ORD", DepMin: 8 * 60, ArrMin: 10 * 60, Tail: "N1", Equipment: "738"},
		{Carrier: "UA", Number: "0042", From: "ORD", To: "DEN", DepMin: 11 * 60, ArrMin: 13 * 60, Tail: "N1", Equipment: "738"},
	}}
	one, two := m.Flights[0], m.Flights[1]
	build := func(starts map[string]string, minute float64) *Sim {
		s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
			fate:    dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Starts: starts}),
			Flights: map[string][]world.Flight{"UA": m.Flights}, Airline: airline.New(20 * time.Second)}
		s.clock.Sync(time.Now(), minute, 0)
		return s
	}
	said := func(s *Sim, words string) bool {
		for _, e := range s.Airline.Tape("UA") {
			if e.Kind == "action" && strings.Contains(e.Text, words) {
				return true
			}
		}
		return false
	}
	const ferried = "the desk recovered the line of UA41 BOS-ORD: ferry N1 ORD-BOS. 0 flights cancelled where 1 were"
	night := map[string]string{"UA/N1": "ORD"}

	s := build(night, 0)
	if a := s.fate.Of(one); a.Reason != "no aircraft: N1 is at ORD" {
		t.Fatalf("UA41 with N1 at Chicago: %+v", a)
	}
	s.recoverOvernight()
	if !said(s, ferried) {
		t.Fatalf("the tape after the desk's night: %+v", s.Airline.Tape("UA"))
	}
	if fe := s.fate.Ferries("UA"); len(fe) != 1 || fe[0].Out != 90 || fe[0].In != 210 || !fe[0].Reserve {
		t.Errorf("the desk's ferry: %+v", fe)
	}
	if a := s.fate.Of(one); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA41 after the desk's night: %+v", a)
	}

	// A seat holds operations by hand: the night is the seat's.
	s = build(night, 0)
	_, token, err := s.Airline.Take("UA", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	s.recoverOvernight()
	if said(s, "the desk") || !s.fate.Of(one).NoAircraft() || len(s.fate.Ferries("UA")) != 0 {
		t.Errorf("with operations held by hand the desk acted in the night: %+v", s.Airline.Tape("UA"))
	}

	// The whole path, from a cancellation at noon over midnight.
	s = build(nil, 12*60)
	s.fate.Update(two, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	s.replan(two)
	if left := s.fate.Left(); !reflect.DeepEqual(left, night) {
		t.Fatalf("the day leaves %v, want N1 at ORD", left)
	}
	s.clock.Sync(time.Now(), 0, 0)
	s.newDay()
	if !reflect.DeepEqual(s.fate.Starts(), night) {
		t.Fatalf("the new day begins with %v, want N1 at ORD", s.fate.Starts())
	}
	if !said(s, ferried) {
		t.Errorf("the tape of the new day: %+v", s.Airline.Tape("UA"))
	}
	if a := s.fate.Of(one); a.Cancelled {
		t.Errorf("UA41 on the new day: %+v", a)
	}
}

// The ferry lever finds pilots for an aircraft whose crew cannot fly it.
// At noon the crew of UA2, the 1700 from Los Angeles, has called in sick.
// N0 is at Los Angeles with that crew, Los Angeles is no crew base, and a
// standby crew is at Chicago. UA13 leaves Chicago at 1345 and lands at Los
// Angeles at 1815. The lever asks for a ferry to Chicago: the standby
// pilots ride UA13, are at N0 at 1845, and fly it in 4 hours, in at 2245.
//
// An aircraft that stood for the night away from a crew base has no
// pilots with it: they come on a flight. N1 is at Denver, and its line
// begins at Chicago at 1200. UA61 leaves Chicago at 0600 and is at Denver
// at 0800. At 0000 the lever asks for a ferry: the pilots of Chicago report
// at 0500 and ride UA61, the ferry leaves 30 minutes after it is in, at
// 0830, flies the 2 hours of the shortest block from Denver to Chicago,
// and is in at 1030. UA51 leaves on time at 1200. Until 1 January 2027
// the pilots were at N1 at 0600 with no leg that carried them.
//
// Without UA61 no flight goes from Chicago to Denver. The ferry does not
// fly, and the answer is the refusal of the aircraft's machine with the
// need of the crew member's machine: the leg has no flight crew. With
// UA63 in place of UA61, which is at Denver at 2350, the pilots have a
// ride, and the ferry would leave at 0020 of the next day: the refusal
// says that too.
func TestTheFerryLeverFindsPilots(t *testing.T) {
	s, back := sickCrewAtAnOutstation(t, 17*60, 21*60)
	res, err := s.ferryTail("UA", "N0", "ORD", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := "with reserve pilots from ORD, who ride UA13 ORD-LAX: off 1845, in 2245"; !strings.Contains(res, want) {
		t.Errorf("the lever says %q, want it to say %q", res, want)
	}
	if a := s.fate.Of(back); !a.ForCrew() {
		t.Errorf("UA2 stays cancelled for crew: %+v", a)
	}

	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0051", From: "ORD", To: "BOS", DepMin: 12 * 60, ArrMin: 14 * 60, Tail: "N1", Equipment: "738"},
		{Carrier: "UA", Number: "0052", From: "BOS", To: "ORD", DepMin: 15 * 60, ArrMin: 17 * 60, Tail: "N1", Equipment: "738"},
		{Carrier: "UA", Number: "0062", From: "DEN", To: "ORD", DepMin: 9 * 60, ArrMin: 11 * 60, Tail: "N2", Equipment: "738"},
	}}
	one := m.Flights[0]
	build := func() *Sim {
		s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
			fate:    dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Starts: map[string]string{"UA/N1": "DEN"}}),
			Flights: map[string][]world.Flight{"UA": m.Flights}, Airline: airline.New(20 * time.Second)}
		s.clock.Sync(time.Now(), 0, 0)
		return s
	}
	s = build()
	_, err = s.ferryTail("UA", "N1", "ORD", &one, 0)
	var no *laws.Refusal
	const why = "no crew is with N1 at DEN: the reserve crew is at ORD, and N1 is at DEN: a crew comes to an aircraft only on a leg that flies there. No flight of UA goes from a crew base to DEN that a crew can still report for"
	if !errors.As(err, &no) || no.Class != laws.ClassAircraft || no.Subject != "N1" || no.Is != laws.AircraftReady || no.Asked != laws.AircraftTake || no.Why != why {
		t.Errorf("with no flight from Chicago to Denver the lever says %v\nwant the refusal of the aircraft N1: %s", err, why)
	}
	if fe := s.fate.Ferries("UA"); len(fe) != 0 || !s.fate.Of(one).NoAircraft() {
		t.Errorf("after the refusal the plan has the ferries %+v, and UA51 is %+v", fe, s.fate.Of(one))
	}
	// A flight that lands at Denver at 2350 is a ride, and the ferry that
	// waits for it cannot leave before midnight: the refusal has the need
	// of the first try and what the ride gave.
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0063", From: "ORD", To: "DEN", DepMin: 21*60 + 50, ArrMin: 23*60 + 50, Tail: "N3", Equipment: "738"})
	s = build()
	_, err = s.ferryTail("UA", "N1", "ORD", &one, 0)
	const late = "no crew is with N1 at DEN: the reserve crew is at ORD, and N1 is at DEN: a crew comes to an aircraft only on a leg that flies there. With a ride on UA63 ORD-DEN from ORD: it cannot leave before midnight"
	if !errors.As(err, &no) || no.Why != late {
		t.Errorf("with a ride that lands at 2350 the lever says %v\nwant the refusal: %s", err, late)
	}
	m.Flights = append(m.Flights[:len(m.Flights)-1], world.Flight{Carrier: "UA", Number: "0061", From: "ORD", To: "DEN", DepMin: 6 * 60, ArrMin: 8 * 60, Tail: "N2", Equipment: "738"})
	s = build()
	res, err = s.ferryTail("UA", "N1", "ORD", &one, 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := "with reserve pilots from ORD, who ride UA61 ORD-DEN: off 0830, in 1030."; !strings.HasPrefix(res, "N1 flies DEN-ORD empty as UA90") || !strings.Contains(res, want) {
		t.Errorf("the lever says %q, want it to say %q", res, want)
	}
	if a := s.fate.Of(one); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA51 after the ferry: %+v", a)
	}
}

// The desk sends home an aircraft that has no more legs. The line of N1 is
// UA1 ORD-BOS 0700, UA2 BOS-ORD 0950, UA3 ORD-LAX 1300-1700, UA4 LAX-ORD
// 1800-2200 and UA5 ORD-BOS 2300. At 1230 operations cancel UA4 and UA5.
// N1 has UA3 still to fly, and the desk does nothing.
//
// At 1730 N1 is at Los Angeles with no more legs, and its line begins at
// Chicago tomorrow. The desk of a carrier that nobody runs ferries it: the
// crew of UA4 is with it, off at 1815, 4 hours, in at 2215. The new day
// begins with N1 at Chicago and no leg without an aircraft.
//
// A seat that holds operations is asked once, and may leave the aircraft.
func TestTheDeskSendsHomeAnAircraftThatHasNoMoreLegs(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string, dep, arr int) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: "N1", Equipment: "738"}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "ORD", "BOS", 7*60, 9*60),
		leg("0002", "BOS", "ORD", 9*60+50, 12*60),
		leg("0003", "ORD", "LAX", 13*60, 17*60),
		leg("0004", "LAX", "ORD", 18*60, 22*60),
		leg("0005", "ORD", "BOS", 23*60, 25*60),
	}}
	four, five := m.Flights[3], m.Flights[4]
	ctx := context.Background()
	build := func(cancel ...world.Flight) *Sim {
		s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
			fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true}), Flights: map[string][]world.Flight{"UA": m.Flights},
			Airline: airline.New(20 * time.Second)}
		s.clock.Sync(time.Now(), 12*60+30, 0)
		for _, f := range cancel {
			s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
		}
		s.replan(four)
		return s
	}
	said := func(s *Sim, words string) bool {
		for wait := time.Now().Add(worldWait); time.Now().Before(wait); time.Sleep(10 * time.Millisecond) {
			for _, e := range s.Airline.Tape("UA") {
				if e.Kind == "action" && strings.Contains(e.Text, words) {
					return true
				}
			}
		}
		return false
	}
	const home = "N1 goes to ORD, where its line begins tomorrow. N1 flies LAX-ORD empty as UA9001 with the crew that is with it: off 1815, in 2215."

	s := build(four, five)
	s.positionForTomorrow(ctx, "UA")
	time.Sleep(100 * time.Millisecond)
	if len(s.fate.Ferries("UA")) != 0 || len(s.Airline.Tape("UA")) != 0 {
		t.Fatalf("at 1230 N1 has UA3 to fly, and the desk acted: %+v, %+v", s.fate.Ferries("UA"), s.Airline.Tape("UA"))
	}
	// The list of aircraft says which the day leaves out of place.
	s.Tenants = map[string]*host.Tenant{"UA": nil}
	view, _ := seatWorld{s}.Aircraft("UA")
	if raw, _ := json.Marshal(view); !strings.Contains(string(raw), `"morning":[{"tail":"N1","at":"LAX","line":"N1","begins":"ORD"}]`) {
		t.Errorf("the list of aircraft at 1230: %s", raw)
	}
	s.clock.Sync(time.Now(), 17*60+30, 0)
	s.positionForTomorrow(ctx, "UA")
	if !said(s, home) {
		t.Fatalf("the tape at 1730: %+v", s.Airline.Tape("UA"))
	}
	view, _ = seatWorld{s}.Aircraft("UA")
	if raw, _ := json.Marshal(view); !strings.Contains(string(raw), `"morning":[]`) {
		t.Errorf("the list of aircraft after the ferry: %s", raw)
	}
	s.Tenants = nil
	s.positionForTomorrow(ctx, "UA")
	time.Sleep(100 * time.Millisecond)
	if fe := s.fate.Ferries("UA"); len(fe) != 1 || fe[0].Out != 18*60+15 || fe[0].In != 22*60+15 {
		t.Errorf("the ferry for the morning: %+v", fe)
	}
	s.clock.Sync(time.Now(), 0, 0)
	s.newDay()
	if got := s.fate.Starts(); !reflect.DeepEqual(got, map[string]string{"UA/N1": "ORD"}) {
		t.Errorf("the new day begins with %v, want N1 at ORD", got)
	}
	for _, f := range m.Flights {
		if a := s.fate.Of(f); a.NoAircraft() {
			t.Errorf("UA%s on the new day: %+v", f.Number, a)
		}
	}

	// The day's own recovery comes first. UA4 alone is cancelled, and UA5
	// has no aircraft. The desk has not been asked about UA5, and N1 is
	// not sent home. When the desk is asked, it ferries N1 for UA5, which
	// flies, and N1 ends the day where its last leg lands.
	s = build(four)
	s.clock.Sync(time.Now(), 17*60+30, 0)
	s.positionForTomorrow(ctx, "UA")
	time.Sleep(100 * time.Millisecond)
	if len(s.fate.Ferries("UA")) != 0 {
		t.Fatalf("N1 was sent home before the desk was asked about UA5: %+v", s.Airline.Tape("UA"))
	}
	s.askAircraft(ctx, five)
	if !said(s, "the desk recovered the line of UA5 ORD-BOS: ferry N1 LAX-ORD. 1 flights cancelled where 2 were") {
		t.Errorf("the tape after the desk was asked about UA5: %+v", s.Airline.Tape("UA"))
	}
	time.Sleep(100 * time.Millisecond)
	if a := s.fate.Of(five); a.Cancelled || len(s.fate.Ferries("UA")) != 1 || len(s.fate.Strays(m, "UA")) != 0 {
		t.Errorf("UA5 after the recovery: %+v, %d ferries, out of place %+v", a, len(s.fate.Ferries("UA")), s.fate.Strays(m, "UA"))
	}

	// A seat that holds operations decides, and is asked once.
	s = build(four, five)
	_, token, err := s.Airline.Take("UA", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	s.clock.Sync(time.Now(), 17*60+30, 0)
	s.positionForTomorrow(ctx, "UA")
	s.positionForTomorrow(ctx, "UA")
	d := answer(t, s, "UA", token, "leave")
	if d.Department != "ops" || d.Title != "N1 ends the day at LAX, and its line begins at ORD" || d.Default != "ferry" || optionKeys(d) != "ferry, leave" {
		t.Errorf("the question: %+v", d)
	}
	if want := "ferry N1 LAX-ORD, 240 minutes in the air"; d.Options[0].Label != want {
		t.Errorf("the choice reads %q, want %q", d.Options[0].Label, want)
	}
	time.Sleep(200 * time.Millisecond)
	if len(s.fate.Ferries("UA")) != 0 || len(s.Airline.Inbox("UA")) != 0 {
		t.Errorf("after the seat left it, %d ferries and %d questions open", len(s.fate.Ferries("UA")), len(s.Airline.Inbox("UA")))
	}
}

// The desk is told the passengers of each flight. UA1 from Chicago has
// 100 passengers and is cancelled at 0600. UA2 from Boston, a flight of 10
// hours with a crew of its own, has 250 and no aircraft: 350 passengers
// are on cancelled flights. The desk ferries N1 to Boston, UA2 flies, and
// the tape has the 100 who are left.
func TestTheDeskIsToldThePassengers(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "789"}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		leg("0002", "BOS", "HNL", 10*60, 20*60, "N1"),
		leg("0021", "ORD", "BOS", 5*60, 7*60, "N2"),
		leg("0022", "BOS", "JFK", 11*60, 12*60, "N2"),
	}}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true}), Flights: map[string][]world.Flight{"UA": m.Flights},
		Airline: airline.New(20 * time.Second), Ledger: revenue.New(),
		seatsFeed: map[string]int{"UA1/ORD": 100, "UA2/BOS": 250, "UA21/ORD": 80, "UA22/BOS": 40}}
	s.clock.Sync(time.Now(), 6*60, 0)
	one, two := m.Flights[0], m.Flights[1]
	s.fate.Update(one, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	s.replan(one)
	got := s.deskRecovers(two)
	if want := "the desk recovered the line of UA2 BOS-HNL: ferry N1 ORD-BOS. 1 flights cancelled where 2 were, with 100 passengers where 350 were."; !strings.HasPrefix(got, want) {
		t.Errorf("the desk says %q, want it to begin %q", got, want)
	}
}

// A regional carrier's crew rides from its own crew base. AA's hub is XAA.
// RR flies NRA1 for AA, and RR's hub is XCC. 3 of AA's flights land at
// XBB: AA5003 from XAA at 0700, AA5001 from XCC at 0800 and AA1 from XAA
// at 0900. A crew of RR rides AA5001, the 1 flight from XCC. A crew of AA
// rides AA5003 or AA1, the first to land first.
func TestARegionalCrewRidesFromItsOwnBase(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string, dep, arr int, tail, flown string) world.Flight {
		return world.Flight{Carrier: "AA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "E75", Operator: flown}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "AA", Hub: "XAA"}}, Flights: []world.Flight{
		leg("0001", "XAA", "XBB", 8*60, 9*60, "NA1", ""),
		leg("5001", "XCC", "XBB", 7*60, 8*60, "NRA1", "RR"),
		leg("5003", "XAA", "XBB", 6*60, 7*60, "NRA2", "RR"),
	}}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"AA": m.Carriers[0]},
		operators: map[string]world.Carrier{"RR": {Designator: "RR", Hub: "XCC"}},
		fate:      dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true}), Flights: map[string][]world.Flight{"AA": m.Flights}}
	if got := s.flies("AA", "NRA1"); got != "RR" {
		t.Errorf("NRA1 is flown by %q, want RR", got)
	}
	if got := s.flies("AA", "NA1"); got != "AA" {
		t.Errorf("NA1 is flown by %q, want AA", got)
	}
	numbers := func(list []ride) string {
		var out []string
		for _, r := range list {
			out = append(out, r.base+" "+r.on.Number)
		}
		return strings.Join(out, ", ")
	}
	if got := numbers(s.rides("AA", "RR", "XBB", "", 0)); got != "XCC 5001" {
		t.Errorf("a crew of RR can ride %q to XBB, want XCC 5001", got)
	}
	if got := numbers(s.rides("AA", "AA", "XBB", "", 0)); got != "XAA 5003, XAA 0001" {
		t.Errorf("a crew of AA can ride %q to XBB, want XAA 5003, XAA 0001", got)
	}
}

// The position lever says why no reserve crew can ride, in 1 of 2 ways,
// and each is the refusal of the crew member's machine. The world is that
// of the test above: the hub and the 1 crew base is Los Angeles.
//
// At 0500 UA2 from Boston has no crew. United flies no leg from Los
// Angeles to Boston on this day, at any time: the answer says that.
//
// At 2000 UA5 from Chicago has no crew. 3 legs go from Los Angeles to
// Chicago: UA4, UA40 and UA41. Each is cancelled. A reserve reports 60
// minutes before its ride, so a ride leaves at 2100 or later: the answer
// has the 3 legs and that time. Until 1 January 2027 the answer to the 2
// was "no flight of UA goes from a crew base to the airport in time",
// with no machine.
func TestThePositionLeverSaysWhyNoCrewCanRide(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "LAX"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 7 * 60, ArrMin: 9 * 60, Tail: "N1"},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "ORD", DepMin: 9*60 + 50, ArrMin: 12 * 60, Tail: "N1"},
		{Carrier: "UA", Number: "0003", From: "ORD", To: "LAX", DepMin: 13 * 60, ArrMin: 17 * 60, Tail: "N1"},
		{Carrier: "UA", Number: "0004", From: "LAX", To: "ORD", DepMin: 18 * 60, ArrMin: 22 * 60, Tail: "N1"},
		{Carrier: "UA", Number: "0005", From: "ORD", To: "BOS", DepMin: 23 * 60, ArrMin: 25 * 60, Tail: "N1"},
		{Carrier: "UA", Number: "0041", From: "LAX", To: "ORD", DepMin: 27 * 60, ArrMin: 31 * 60, Tail: "N5"},
		{Carrier: "UA", Number: "0040", From: "LAX", To: "ORD", DepMin: 26 * 60, ArrMin: 30 * 60, Tail: "N4"},
	}}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true}), Flights: map[string][]world.Flight{"UA": m.Flights}}
	noCrew := func(f world.Flight) {
		s.fate.Update(f, func(pf *dayplan.Flight) {
			pf.Cancelled, pf.Reason, pf.Code = true, "crew: the captain called in sick", "A"
		})
	}
	refused := func(f world.Flight, why string) {
		t.Helper()
		_, err := s.positionCrew(f, "")
		var r *laws.Refusal
		want := "a reserve crew of a base of UA for " + flightSubject(f) + " is on reserve and cannot be called out: " + why + ". It can: reserves, position."
		if !errors.As(err, &r) || r.Class != laws.ClassCrew || r.Is != laws.CrewReserve || r.Asked != laws.CrewCall || r.Why != why || err.Error() != want {
			t.Errorf("the position lever for %s answered %v\nwant %s", flightName(f), err, want)
		}
	}
	s.clock.Sync(time.Now(), 5*60, 0)
	two, five := m.Flights[1], m.Flights[4]
	noCrew(two)
	refused(two, "UA flies no leg from a crew base (LAX) to BOS, and a reserve crew rides a flight of the carrier")
	s.clock.Sync(time.Now(), 20*60, 0)
	noCrew(five)
	for _, i := range []int{3, 5, 6} {
		s.fate.Update(m.Flights[i], func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	}
	refused(five, "each of the 3 legs of UA from a crew base to ORD is cancelled or leaves before 2100: a reserve crew reports 60 minutes before its ride")
}

// A reserves call that is refused changes nothing. The world is the world
// of the laws: United with its hub and a crew base at Chicago, aircraft of
// 150 seats and of 76, and a roster. Each member of United who has not
// reported calls in sick, so no flight has a crew, and the plan cancels
// each for its crew. Each call of the lever here is the lever's own
// function.
//
// A standby crew is 1 captain, 1 first officer and 2 flight attendants
// who come in from a day off. Chicago has such members: 1 crew comes in,
// the roster has 4 members more, and it sends them home again.
//
// The seat calls reserves at 0500 for UA106, from Chicago at 0945. N2
// flies it, and N2 starts its day at Denver: UA105 is to bring it to
// Chicago, and UA105 is cancelled for its crew. A standby crew comes in
// at Chicago, and it has no aircraft there to fly: the plan cancels UA106
// again, and the answer is the refusal of the crew member's machine.
//
// After the refusal the roster has the members that it had, no standby
// crew is on call, and the flight is cancelled with the reason of before.
// No other flight of the day changed. The pay of the reserves at 0500 is
// what it was. Until 1 January 2027 the 4 members stayed on call for the
// day at 1.5 times the pay of a reserve day: at 0500, 300 of the 1,440
// minutes of the day, the carrier owed 300/1440 of 1.5 times each of
// their 4 reserve days more, and the plan gave the crew to UA108, a later
// flight of the same aircraft, which then had a crew and no aircraft.
func TestAReservesCallThatIsRefusedLeavesNoStandbyCrew(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := lawsManifest()
	wf := workforce.New(m, day, nil)
	wf.SetSickRate("UA", 1, "each member")
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, Workforce: wf,
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Staff: wf}), Flights: map[string][]world.Flight{"UA": m.Flights}}
	s.clock.Sync(time.Now(), 5*60, 0)
	var f world.Flight
	for _, g := range m.Flights {
		if g.Number == "0106" {
			f = g
		}
	}
	was := s.fate.Of(f)
	if f.From != "ORD" || f.Tail != "N2" || !was.ForCrew() {
		t.Fatalf("UA106 is %+v with %+v, want a flight of N2 from ORD that is cancelled for its crew", f, was)
	}
	r := wf.Roster("UA")
	members, standby := len(r.Members), r.Standby
	day1 := func() string {
		var b strings.Builder
		for _, g := range m.Flights {
			a := s.fate.Of(g)
			fmt.Fprintf(&b, "%s cancelled %v for %q, +%d\n", flightName(g), a.Cancelled, a.Reason, a.DepDelay)
		}
		return b.String()
	}
	plan := day1()
	// A standby crew can come in at ORD, and it can go home again.
	if came, err := wf.Standby("UA", "ORD", 1); came != 1 || err != nil || len(r.Members) != members+4 {
		t.Fatalf("a standby crew at ORD: %d came (%v), and the roster has %d members, want 1 and %d", came, err, len(r.Members), members+4)
	}
	with, _ := wf.Costs("UA", 5*60)
	// The pay of the crew by hand: a standby member has 1.5 times the pay
	// of a reserve day of the agreement, and at 0500 the day has 300 of its
	// 1,440 minutes. The pay is in whole cents for each member.
	var owed int64
	for _, mb := range r.Members[members:] {
		unit := workforce.Pilots
		if mb.Group == workforce.FlightAttendant {
			unit = workforce.FlightAttendants
		}
		k, _ := wf.Contract("UA", unit)
		owed += int64(float64(k.Rules(mb.Fleet, mb.Group == workforce.Captain, mb.Years).ReserveDay()*3/2) * 300 / 1440)
	}
	if went := wf.SendHome("UA", "ORD", 1); went != 1 || len(r.Members) != members || r.Standby != standby {
		t.Fatalf("the standby crew sent home: %d went, and the roster has %d members and %d standby members, want 1, %d and %d", went, len(r.Members), r.Standby, members, standby)
	}
	pay, _ := wf.Costs("UA", 5*60)
	if owed <= 0 || with.Reserves-pay.Reserves != owed {
		t.Fatalf("a standby crew on call costs %d cents at 0500 and no standby crew %d: want %d more with the crew, by the agreement", with.Reserves, pay.Reserves, owed)
	}
	_, err := s.callStandbyReserve(f)
	var no *laws.Refusal
	if !errors.As(err, &no) || no.Class != laws.ClassCrew || no.Is != laws.CrewReserve || no.Asked != laws.CrewCall || !strings.HasPrefix(no.Why, "the standby crew cannot fly it either: ") {
		t.Fatalf("the reserves call for %s answered %v, want the refusal of a crew member that the standby crew cannot fly the flight", flightName(f), err)
	}
	if got := len(r.Members); got != members || r.Standby != standby {
		t.Errorf("after the refusal the roster has %d members and %d standby members, and it had %d and %d: the crew that came in did not go home", got, r.Standby, members, standby)
	}
	if now := s.fate.Of(f); !now.Cancelled || now.Reason != was.Reason || now.Code != was.Code {
		t.Errorf("after the refusal the plan has %s with the reason %q and the code %q, and it had %q and %q", flightName(f), now.Reason, now.Code, was.Reason, was.Code)
	}
	// No other flight of the day changed: the plan did not give a member
	// of the crew to another duty of the line.
	if now := day1(); now != plan {
		t.Errorf("after the refusal the day is\n%s\nand it was\n%s", now, plan)
	}
	if after, _ := wf.Costs("UA", 5*60); after.Reserves != pay.Reserves {
		t.Errorf("after the refusal the reserves cost %d cents at 0500, and they cost %d before it: a crew that cannot fly is paid %d", after.Reserves, pay.Reserves, with.Reserves-pay.Reserves)
	}
	// A second call brings a crew in again and sends it home again.
	if _, err := s.callStandbyReserve(f); err == nil || len(r.Members) != members || r.Standby != standby {
		t.Errorf("a second call: %v, with %d members and %d standby members, want the refusal and %d and %d", err, len(r.Members), r.Standby, members, standby)
	}
}
