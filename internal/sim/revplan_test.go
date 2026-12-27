package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/world"
)

// An analyst's own plan, from the lever to the next booking window, and
// the whole trips of a flight. Every request goes through the world's
// own server, as a page's or a model's does.
//
// One carrier's day is filled after 9 days of burn-in, so each cabin
// sells under its own record and each trip has a record of 10
// departures.
func TestAPlanOfTheAnalystsOwnFromTheLeverToTheNextWindow(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world and fills 12 days")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	state := filepath.Join(t.TempDir(), "state.json")
	// The economy of the world is of 26 November 2025, in the months that
	// the fares are of: the fares have no fuel part, and the flight of the
	// test has the bookings that the limits below are worked from.
	s, err := Boot(ctx, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, FillSeed: 3, BurnIn: 9, StateFile: state, Day: oversoldDay, EconomyStart: time.Date(2025, 11, 26, 0, 0, 0, 0, time.UTC),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	// The clock is at 00:00 before the world sells anything: see
	// TestTheRevenueDeskFromTheLeversToTheNextWindow.
	s.clock.Sync(time.Now(), 0, s.clock.Warp())
	s.burnIn(ctx)
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	s.clock.Sync(time.Now(), 0, s.clock.Warp())
	var code string
	for c := range s.Tenants {
		if len(s.Flights[c]) > len(s.Flights[code]) {
			code = c
		}
	}
	tn := s.Tenants[code]
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	_, token, err := s.Airline.Take(code, "an analyst")
	if err != nil {
		t.Fatal(err)
	}
	// call sends a request to the world's server and reads its answer.
	call := func(method, path string, body any, into any) (int, string) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			rd = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, rd)
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code == 200 && into != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatalf("%s %s: %v in %s", method, path, err, rec.Body.String())
			}
		}
		return rec.Code, rec.Body.String()
	}

	// said is the error that an answer carries.
	said := func(body string) string {
		var e struct {
			Error string `json:"error"`
		}
		json.Unmarshal([]byte(body), &e) //nolint:errcheck
		return e.Error
	}

	// The network programme priced the day's booking windows, from the
	// records of whole trips that the burn-in made.
	var desk RevDesk
	if c, body := call("GET", "/carrier/"+code+"/rm?limit=1000", nil, &desk); c != 200 {
		t.Fatalf("the desk: %d %s", c, body)
	}
	if n := desk.Network; !n.On || !n.Ran || n.Legs == 0 || n.Trips == 0 || n.Records < n.Trips || len(desk.Rules) != 0 {
		t.Fatalf("the desk's network programme: %+v, and %d rules", desk.Network, len(desk.Rules))
	}

	// A flight late in the day with 1 cabin that sells under its record
	// and has passengers who connect.
	var f world.Flight
	var whole RevTrips
	for _, g := range s.Flights[code] {
		cab := s.rm.Peek(rm.Key(code, g.Number, g.From, "Y"))
		if g.DepMin < 14*60 || g.Marketing != "" || cab == nil || !cab.Learned() || len(host.Cabins(g, s.capacity)) != 1 {
			continue
		}
		var tr RevTrips
		if c, body := call("GET", "/carrier/"+code+"/rm/trips?flight="+g.Carrier+g.Number+"&board="+g.From, nil, &tr); c != 200 {
			t.Fatalf("the flight's trips: %d %s", c, body)
		}
		if tr.Connecting >= 5 && tr.Local >= 20 {
			f, whole = g, tr
			break
		}
	}
	if f.Number == "" {
		t.Fatal("no afternoon flight with 20 local passengers and 5 who connect")
	}
	name := f.Carrier + f.Number
	seats := host.Cabins(f, s.capacity)["Y"]

	// Who is on the flight: a trip over the leg alone, and trips over 2
	// legs that go on from it or come in to it, each with what the
	// record booked, what this departure's window sold and a forecast.
	if len(whole.BidPrice) != rm.Frames || len(whole.Frames) != rm.Frames || whole.Frames[0] != 63 || whole.Frames[rm.Frames-1] != 0 {
		t.Errorf("the flight's price by time frame: %v at %v", whole.BidPrice, whole.Frames)
	}
	kinds := map[string]int{}
	for _, tr := range whole.Trips {
		kinds[tr.Kind]++
		switch {
		case tr.Kind == "local" && (tr.Via != "" || tr.From != f.From || tr.To != f.To || tr.Net != 0):
			t.Errorf("the flight's own trip: %+v", tr)
		case tr.Kind == "onward" && (tr.From != f.From || tr.Via != f.To || tr.To == f.To):
			t.Errorf("a trip that goes on from the flight: %+v", tr)
		case tr.Kind == "inbound" && (tr.To != f.To || tr.Via != f.From || tr.From == f.From):
			t.Errorf("a trip that comes in to the flight: %+v", tr)
		}
		if tr.Departures != 10 || tr.Booked < 0 || tr.Record < 0 || tr.Forecast < 0 || tr.ToCome > tr.Forecast+0.05 || (tr.Forecast > 0 && tr.Worth <= 0) {
			t.Errorf("the trip %s: %+v", tr.Trip, tr)
		}
	}
	if kinds["local"] != 1 || kinds["onward"]+kinds["inbound"] == 0 || kinds["nonstop"]+kinds["connecting"] != 0 {
		t.Errorf("the flight's trips by kind: %v", kinds)
	}
	// A market's trips are its nonstop flights and the trips over 2 legs
	// between its 2 airports.
	var market RevTrips
	if c, body := call("GET", "/carrier/"+code+"/rm/trips?from="+f.To+"&to="+f.From, nil, &market); c != 200 {
		t.Fatalf("the market's trips: %d %s", c, body)
	}
	nonstop := 0
	for _, tr := range market.Trips {
		if rm.MarketKey(tr.From, tr.To) != rm.MarketKey(f.From, f.To) || (tr.Kind != "nonstop" && tr.Kind != "connecting") || (tr.Kind == "nonstop") != (tr.Via == "") {
			t.Errorf("a trip of the market %s-%s: %+v", f.From, f.To, tr)
		}
		if tr.Kind == "nonstop" {
			nonstop++
		}
	}
	if nonstop == 0 || len(market.BidPrice) != 0 {
		t.Errorf("the market's trips: %d nonstop of %d, and a price by frame of %v", nonstop, len(market.Trips), market.BidPrice)
	}
	if c, _ := call("GET", "/carrier/"+code+"/rm/trips", nil, nil); c != 400 {
		t.Errorf("trips of neither a flight nor a market answered %d", c)
	}

	// The flight's main cabin before any plan.
	cabin := func() host.CabinRM {
		cs, ok := tn.Revenue(f, s.BookingDate)
		if !ok {
			t.Fatalf("no revenue view of %s", name)
		}
		for _, c := range cs {
			if c.Cabin == "Y" {
				return c
			}
		}
		t.Fatalf("%s has no main cabin", name)
		return host.CabinRM{}
	}
	auth := func(c host.CabinRM, class string) int {
		for _, x := range c.Classes {
			if x.Class == class {
				return x.Authorized
			}
		}
		t.Fatalf("%s has no class %s", name, class)
		return 0
	}
	before := cabin()

	// A plan that is wrong is refused, and says what is wrong.
	for want, plan := range map[string]any{
		"unknown field":     map[string]any{"rulez": []any{}},
		`no class "X"`:      map[string]any{"rules": []any{map[string]any{"limits": map[string]int{"X": 3}}}},
		"no departure":      map[string]any{"rules": []any{map[string]any{"flight": code + "9999", "board": "ZZZ", "floor": "Q"}}},
		"flies nothing":     map[string]any{"rules": []any{map[string]any{"from": "ZZZ", "to": f.To, "floor": "Q"}}},
		"no forecaster":     map[string]any{"forecaster": "guesswork"},
		"sets nothing":      map[string]any{},
		"rule 2: bid_price": map[string]any{"rules": []any{map[string]any{"floor": "Q"}, map[string]any{"bid_price": -5}}},
	} {
		c, body := call("POST", "/carrier/"+code+"/act", map[string]any{"kind": "plan", "plan": plan}, nil)
		if c != 400 || !strings.Contains(said(body), want) {
			t.Errorf("a plan that should be refused for %q answered %d %s", want, c, body)
		}
	}
	if c, body := call("POST", "/carrier/"+code+"/act", map[string]any{"kind": "plan"}, nil); c != 400 || !strings.Contains(body, "needs a plan") {
		t.Errorf("the plan lever with no plan answered %d %s", c, body)
	}

	// The plan: on the flight M and below may hold 3 bookings more than
	// they hold now, the cabin may take 4 bookings fewer than its seats,
	// and a seat is worth the fare of B. In the flight's market nothing
	// is sold under Q until 8 days out, and the forecast is half as much
	// again.
	held := func(c host.CabinRM, class string) int {
		n, seen := 0, false
		for _, x := range c.Classes {
			if seen = seen || x.Class == class; seen {
				n += x.Sold
			}
		}
		return n
	}
	var fareB int64
	for _, x := range before.Classes {
		if x.Class == "B" {
			fareB = x.Fare
		}
	}
	limitM := held(before, "M") + 3
	plan := map[string]any{
		"name": "mine",
		"rules": []any{
			map[string]any{"from": f.To, "to": f.From, "days_to": 8, "floor": "q", "demand": map[string]float64{"*": 1.5}},
			map[string]any{"flight": name, "board": f.From, "limits": map[string]int{"M": limitM}, "cabin_limit": seats - 4, "bid_price": fareB},
		},
	}
	var done map[string]string
	if c, body := call("POST", "/carrier/"+code+"/act", map[string]any{"kind": "plan", "plan": plan}, &done); c != 200 || !strings.Contains(done["result"], `"mine": 2 rules over 2 scopes`) {
		t.Fatalf("the plan lever: %d %s", c, body)
	}
	// The desk reads it back.
	if c, body := call("GET", "/carrier/"+code+"/rm?limit=1000", nil, &desk); c != 200 {
		t.Fatalf("the desk: %d %s", c, body)
	}
	if desk.Plan.Name != "mine" || len(desk.Plan.Rules) != 2 || len(desk.Rules) != 2 || desk.Rules[0].Scope != rm.MarketKey(f.From, f.To) || desk.Rules[1].Scope != rm.FlightKey(f.Number, f.From) ||
		*desk.Plan.Rules[0].Floor != "Q" || desk.Plan.Rules[1].Flight != name || !strings.Contains(desk.Rules[1].Words, "the cabin may take") {
		t.Errorf("the desk's plan: %+v, rules %+v", desk.Plan, desk.Rules)
	}
	// The seat's tape has the lever with the plan, for the run's record.
	found := false
	for _, e := range s.Airline.Tape(code) {
		if a, ok := e.Data.(airline.Action); ok && e.Kind == "action" && a.Kind == "plan" && a.Plan["name"] == "mine" {
			found = true
		}
	}
	if !found {
		t.Error("the seat's tape has no plan lever with its plan")
	}

	// The day's own selling follows it at once. The cabin may take 4
	// fewer than its seats. M and below may hold the limit, the classes
	// below no more, and the classes above no fewer. A class whose fare
	// is under the price of a seat is not sold, and the price of the
	// next seat is the analyst's.
	now := cabin()
	if now.Limit != seats-4 || now.BidPrice != fareB {
		t.Errorf("under the plan the cabin may take %d and its next seat is %d cents; want %d and %d", now.Limit, now.BidPrice, seats-4, fareB)
	}
	for _, x := range now.Classes {
		switch {
		case x.Class == "Y" || x.Class == "B":
			// M's limit is more than the cabin may take, so the classes
			// above it may hold all that the cabin may.
			if x.Authorized != seats-4 {
				t.Errorf("%s, above the held class, may hold %d; the cabin may take %d and M is held at %d", x.Class, x.Authorized, seats-4, limitM)
			}
		default:
			// M and every class under it have a fare under B's.
			if x.Authorized != 0 {
				t.Errorf("%s has a fare under the price of a seat and may hold %d", x.Class, x.Authorized)
			}
		}
	}
	// The flight's page has the rules that reach it.
	var page RevDeparture
	if c, body := call("GET", "/carrier/"+code+"/rm/flight?flight="+name+"&board="+f.From, nil, &page); c != 200 || len(page.Rules) != 2 || !strings.Contains(page.Rules[0], "market") || !strings.Contains(page.Rules[1], "flight") {
		t.Errorf("the flight's page: %d, rules %v %s", c, page.Rules, body)
	}

	// The price of a seat is taken off the flight, and the limit on M
	// then shows: M may hold it, the classes below no more, and B no
	// fewer.
	plan["rules"].([]any)[1] = map[string]any{"flight": name, "board": f.From, "limits": map[string]int{"M": limitM}}
	if c, body := call("POST", "/carrier/"+code+"/act", map[string]any{"kind": "plan", "plan": plan}, nil); c != 200 {
		t.Fatalf("the plan lever: %d %s", c, body)
	}
	// A class may hold no more than the cabin. The flight has 1 cabin,
	// and on a carrier whose regional jets have 2 it is a turboprop of
	// 70 seats, sold in its low classes: M and the classes under it hold
	// all but 2 of the bookings that the cabin may take. So M shows its
	// limit, or the cabin's where that is less.
	now = cabin()
	shown := min(limitM, now.Limit)
	if now.Limit != before.Limit || auth(now, "M") != shown || auth(now, "B") < shown || auth(now, "Q") > shown {
		t.Errorf("with M held at %d: the cabin may take %d (before, %d), B %d, M %d, Q %d", limitM, now.Limit, before.Limit, auth(now, "B"), auth(now, "M"), auth(now, "Q"))
	}
	// The limit shows: M's figure is not what it was before the plan. It
	// is over that figure where M held few seats, and under it where
	// the record gave M the whole cabin.
	if auth(now, "M") == auth(before, "M") {
		t.Errorf("M is held at %d and may hold %d, as before the plan: the limit does not show", limitM, auth(now, "M"))
	}

	// The plan is in the world's state, and a world that starts again
	// has it.
	if err := s.writeState(); err != nil {
		t.Fatal(err)
	}
	again := &Sim{log: s.log, Flights: s.Flights, rm: rm.New(), state: &stateKeeper{path: state}, Airline: airline.New(0), external: map[string]bool{}, nodeURL: map[string]string{}}
	again.initRevDesk()
	again.restoreState(ctx)
	if got := again.rulesFor(f).At(rm.FrameOf(30)); got == nil || got.Limits["M"] != limitM || *got.Floor != "Q" || got.Demand("V") != 1.5 || again.planOf(code).Name != "mine" {
		t.Errorf("after a restart the flight's rules 30 days out are %+v", got)
	}
	if got := again.rulesFor(f).At(rm.Frames - 1); got == nil || got.Floor != nil || got.Limits["M"] != limitM {
		t.Errorf("after a restart the flight's rules on the day are %+v", got)
	}

	// A trial of a plan against the plan in force, and of 2 plans
	// against each other. It needs no seat and changes nothing.
	deps := s.rm.Peek(rm.Key(code, f.Number, f.From, "Y")).Departures()
	tripsBefore := s.rm.Trips()
	var trial RevTrial
	strict := map[string]any{"name": "nothing under Q", "rules": []any{map[string]any{"floor": "Q"}}}
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"plan": strict, "days": 2}, &trial); c != 200 {
		t.Fatalf("a trial of a plan: %d %s", c, body)
	}
	low := func(w RevWindow) int {
		return w.Classes["K"] + w.Classes["L"] + w.Classes["V"] + w.Classes["S"] + w.Classes["N"]
	}
	if trial.Days != 2 || trial.Against || trial.Tried != `"nothing under Q": 1 rules over 1 scopes` || !strings.Contains(trial.Now, `"mine"`) || low(trial.Trial) != 0 || low(trial.InForce) == 0 || trial.Trial.Yield <= trial.InForce.Yield {
		t.Errorf("a plan with a floor of Q against the plan in force: now %q, tried %q, %d and %d seats under Q, a booking at %.0f and %.0f", trial.Now, trial.Tried, low(trial.InForce), low(trial.Trial), trial.InForce.Yield, trial.Trial.Yield)
	}
	// The scopes that either plan names are given apart: the market and
	// the flight of the plan in force.
	if len(trial.Scopes) != 2 || trial.Scopes[0].Scope != rm.MarketKey(f.From, f.To) || trial.Scopes[1].Scope != rm.FlightKey(f.Number, f.From) || trial.Scopes[1].InForce.Flights != 1 || trial.Scopes[0].InForce.Flights < 1 {
		t.Errorf("the trial's scopes: %+v", trial.Scopes)
	}
	// 2 plans against each other: the legs by their own classes against
	// the network programme. Both sell the same travellers, and the
	// programme sells more parties over 2 legs' worth of seats.
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"plan": map[string]any{}, "against": map[string]any{"network": false}, "days": 2}, &trial); c != 200 {
		t.Fatalf("a trial of 2 plans: %d %s", c, body)
	}
	if !trial.Against || trial.NetworkInForce || !trial.NetworkTrial || trial.InForce.Flights != trial.Trial.Flights || trial.InForce.Seats != trial.Trial.Seats || trial.InForce.Booked == trial.Trial.Booked || trial.Now != "each leg by its own classes" {
		t.Errorf("the programme against the legs' own classes: %+v", trial)
	}
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"plan": map[string]any{"rules": []any{map[string]any{"floor": "X"}}}}, nil); c != 400 || !strings.Contains(said(body), `no class "X"`) {
		t.Errorf("a trial of a plan that is wrong answered %d %s", c, body)
	}
	if got := s.planOf(code); got.Name != "mine" || len(got.Rules) != 2 {
		t.Errorf("the trials changed the plan in force: %+v", got)
	}
	if got := s.rm.Peek(rm.Key(code, f.Number, f.From, "Y")).Departures(); got != deps || s.rm.Trips() != tripsBefore {
		t.Errorf("the trials changed the records: %d departures were %d, %d trips were %d", got, deps, s.rm.Trips(), tripsBefore)
	}

	// The next day's booking window is sold under the plan: in the
	// flight's market nothing under Q is sold until 8 days out, so K, L,
	// V, S and N, which need 14 days of advance purchase, sell nothing
	// there, and M and below hold no more than the limit on the flight.
	s.rm.SetDay(s.today() - 1) // the records are yesterday's again
	s.purgeTenants(ctx, time.Now())
	s.fillDay(ctx)
	sold := func(g world.Flight, classes ...string) int {
		s.rev.mu.RLock()
		defer s.rev.mu.RUnlock()
		n := 0
		for _, c := range classes {
			n += s.rev.window[legName(code, g.Number, g.From)].Classes[c]
		}
		return n
	}
	inMarket, elsewhere := 0, 0
	for _, g := range s.Flights[code] {
		if rm.MarketKey(g.From, g.To) == rm.MarketKey(f.From, f.To) {
			inMarket += sold(g, "K", "L", "V", "S", "N")
		} else {
			elsewhere += sold(g, "K", "L", "V", "S", "N")
		}
	}
	if inMarket != 0 || elsewhere == 0 {
		t.Errorf("the next day's windows sold %d seats under Q in the market and %d in the others", inMarket, elsewhere)
	}
	if n := sold(f, "M", "H", "Q", "K", "L", "V", "S", "N"); n > limitM {
		t.Errorf("the next day's window sold %d seats in M and below on %s, which may hold %d", n, name, limitM)
	}

	// The plan is cleared, and the flight is the optimiser's again.
	if c, body := call("POST", "/carrier/"+code+"/act", map[string]any{"kind": "plan", "status": "clear"}, nil); c != 200 {
		t.Fatalf("clearing the plan: %d %s", c, body)
	}
	if got := s.planOf(code); len(got.Rules) != 0 || got.Name != "" || s.rulesFor(f) != nil {
		t.Errorf("after the plan was cleared it is %+v", got)
	}
	if c, body := call("POST", "/carrier/"+code+"/act", map[string]any{"kind": "plan", "status": "clear"}, nil); c != 400 || !strings.Contains(body, "no plan to clear") {
		t.Errorf("clearing no plan answered %d %s", c, body)
	}
}
