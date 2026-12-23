package sim

import (
	"bytes"
	"context"
	"encoding/json"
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
	list := s.rides("UA", "ORD", "", 20*60)
	if len(list) != 3 || list[0].on.Number != "0004" || list[0].in != 29*60 || list[1].on.Number != "0040" || list[2].on.Number != "0041" {
		t.Fatalf("the flights that a reserve can ride to ORD, the first to land first: %+v", list)
	}
	// A reserve reports an hour before the flight that it rides. At 0030
	// UA4 leaves in 30 minutes, and it is no longer a ride.
	if later := s.rides("UA", "ORD", "", 24*60+30); len(later) != 2 || later[0].on.Number != "0040" {
		t.Errorf("the rides at 0030: %+v", later)
	}
	// From a crew base that the carrier does not have, nothing.
	if none := s.rides("UA", "ORD", "BOS", 20*60); len(none) != 0 {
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
	if _, err := s.positionCrew(m.Flights[0], ""); err == nil || !strings.Contains(err.Error(), "UA1 ORD-BOS is not cancelled for crew") {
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
	if _, err := s.callStandbyReserve(f); err == nil || !strings.Contains(err.Error(), "too late") {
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
func TestADayWorkedAgainIsTheSameDay(t *testing.T) {
	m := smallWorld(t)
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	wf := workforce.New(m, day, nil)
	p := dayplan.BuildWith(m, day, delayFor, dayplan.Options{Staff: wf})
	_, _, built := p.Picture()
	if built.LateAircraft == 0 || built.Duties == 0 {
		t.Fatalf("the day has no late aircraft or no duties to work again: %+v", built)
	}
	for _, now := range []int{-1, 6 * 60, 12 * 60, 18 * 60, 23 * 60} {
		seen := map[string]bool{}
		for _, f := range m.Flights {
			if k := f.Carrier + "/" + f.Tail; f.Tail != "" && !seen[k] {
				seen[k] = true
				for _, g := range p.Replan(m, f.Carrier, f.Tail, now) {
					t.Errorf("worked again at %d with nothing changed, %s is now %+v", now, flightName(g), p.Of(g))
				}
			}
		}
		if _, _, sum := p.Picture(); sum != built {
			t.Errorf("after the day was worked again at %d its summary is %+v, and it was %+v", now, sum, built)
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
	for wait := time.Now().Add(10 * time.Second); len(inbox) == 0; time.Sleep(10 * time.Millisecond) {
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
	for wait := time.Now().Add(10 * time.Second); len(asked) == 0; time.Sleep(10 * time.Millisecond) {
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
	for wait := time.Now().Add(10 * time.Second); s.fate.Of(two).Cancelled; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("UA2 after the seat answered ferry: %+v", s.fate.Of(two))
		}
	}
	// The crew of UA1 is at the aircraft at 0700: off then, in at 0900.
	if fe := s.fate.Ferries("UA"); len(fe) != 1 || fe[0].Out != 7*60 || fe[0].In != 9*60 || fe[0].To != "BOS" {
		t.Errorf("the ferry: %+v", fe)
	}
	for wait := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, held := s.deciding.Load(dayplan.Key(two)); !held {
			break
		}
		if time.Now().After(wait) {
			t.Fatal("UA2 is still held after the answer")
		}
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
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "E75", Seats: 50}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}}, Flights: []world.Flight{
		leg("0001", "ORD", "LAX", 8*60, 12*60+30, "N0"),
		leg("0002", "LAX", "ORD", 17*60, 21*60, "N0"),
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
		t.Fatalf("the 1700 is the second duty's, and LAX is no crew base: bases %v, fate %+v", r.Bases, s.fate.Of(back))
	}
	wf.SickCalls("UA", 1, "noon", day.Add(12*time.Hour))
	s.fate.Replan(m, "UA", "N0", 12*60)
	s.fate.Replan(m, "UA", "N2", 12*60)
	if a := s.fate.Of(back); !a.ForCrew() {
		t.Fatalf("the 1700 from LAX with a sick crew: %+v", a)
	}
	if a := s.fate.Of(m.Flights[4]); a.Cancelled {
		t.Fatalf("UA13 is flown by a crew that was at work at noon: %+v", a)
	}
	if got := wf.AddStandby("UA", "ORD", 1); got != 1 {
		t.Fatalf("%d standby crews came", got)
	}
	_, token, err := s.Airline.Take("UA", "crew")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "crew", true); err != nil {
		t.Fatal(err)
	}
	go s.askCrew(context.Background(), back, s.fate.Of(back))
	d := answer(t, s, "UA", token, "position")
	if got := optionKeys(d); d.Department != "crew" || got != "cancel, position" {
		t.Errorf("the crew question is of %q with the choices %q", d.Department, got)
	}
	if want := "position a reserve crew from ORD on UA13 ORD-LAX (leaves 1845)"; d.Options[1].Label != want {
		t.Errorf("the choice reads %q, want %q", d.Options[1].Label, want)
	}
	for wait := time.Now().Add(10 * time.Second); s.fate.Of(back).Cancelled; time.Sleep(10 * time.Millisecond) {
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
		for wait := time.Now().Add(10 * time.Second); time.Now().Before(wait); time.Sleep(10 * time.Millisecond) {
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
