package sim

import (
	"bytes"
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
