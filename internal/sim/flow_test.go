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
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/tfm"
	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// bootFlowWorld is a world of 2 carriers at Chicago O'Hare, held at 1100.
// No airport has 20 arrivals, so the day draws no weather, and each
// flight is on time. The flights to O'Hare from Indianapolis are those of
// the plan's tests of a substitution:
//
//	due    1400 1410 1420 1430 1440 1450 1500 1510 1520 1530
//	       AA   AA   AA   A    B    C    AA   AA   AA   D
//
// A is UA601 with 60 seats, B UA602 with 180, C UA603 with 120 and D
// UA604 with 250. 6 flights of AA in the morning give O'Hare its normal
// rate of 6 an hour. NTH and STH are 4 degrees of latitude apart on 1
// meridian. 6 flights of AA fly from NTH to STH in the morning, 1 each 10
// minutes, and 4 of UA enter the airspace between the 2 airports at 1400,
// 1405, 1410 and 1415. 4 more of UA leave NTH from 1700.
func bootFlowWorld(t *testing.T) (*Sim, map[string]world.Flight) {
	t.Helper()
	airport := func(iata string, lat, lon float64) world.Airport {
		return world.Airport{IATA: iata, ICAO: "K" + iata, Name: iata, City: iata, Country: "United States", Lat: lat, Lon: lon, TZ: "UTC"}
	}
	carrier := func(code, icao string) world.Carrier {
		return world.Carrier{Designator: code, Name: code + " Airways", Country: "United States", ICAO: icao, Hub: "ORD", TTYAddress: "ORDRM" + code, Format: "typeb", Transport: "tcp"}
	}
	m := &world.Manifest{
		Airports: []world.Airport{airport("ORD", 41.98, -87.90), airport("IND", 39.72, -86.29), airport("DEN", 39.86, -104.67),
			airport("NTH", 37, -90), airport("STH", 33, -90),
			{IATA: "YYZ", ICAO: "CYYZ", Name: "YYZ", City: "YYZ", Country: "Canada", Lat: 43.68, Lon: -79.63, TZ: "UTC"}},
		Carriers: []world.Carrier{carrier("UA", "UAL"), carrier("AA", "AAL")},
	}
	land := func(c string, n int, from, to string, arr, block, seats int) {
		m.Flights = append(m.Flights, world.Flight{Carrier: c, Number: fmt.Sprintf("%04d", n), From: from, To: to, DepMin: arr - block, ArrMin: arr, BlockMin: block, Seats: seats, KM: 400})
	}
	for i := 0; i < 6; i++ {
		land("AA", 100+i, "IND", "ORD", 8*60+i*10, 75, 100)
		land("AA", 200+i, "NTH", "STH", 9*60+45+i*10, 60, 100)
	}
	for i := 0; i < 3; i++ {
		land("AA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100)
		land("AA", 510+i, "IND", "ORD", 15*60+i*10, 75, 100)
	}
	land("UA", 601, "IND", "ORD", 14*60+30, 75, 60)
	land("UA", 602, "IND", "ORD", 14*60+40, 75, 180)
	land("UA", 603, "IND", "ORD", 14*60+50, 75, 120)
	land("UA", 604, "IND", "ORD", 15*60+30, 75, 250)
	for i := 0; i < 4; i++ {
		land("UA", 700+i, "NTH", "STH", 14*60+45+i*5, 60, 150)
		land("UA", 800+i, "NTH", "STH", 18*60+i*5, 60, 150)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	s, err := Boot(ctx, m, Options{GDSCount: 1, IROPSInterval: time.Hour, NoCrew: true, DecisionWindow: 20 * time.Second, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	s.DSP = nil
	s.clock.Sync(time.Now(), 11*60, 0)
	by := map[string]world.Flight{}
	for _, fs := range s.Flights {
		for _, f := range fs {
			by[f.Carrier+f.Number] = f
			flies(s, f)
		}
	}
	if cells, regs, _ := s.fate.Picture(); len(cells) != 0 || len(regs) != 0 {
		t.Fatalf("the world of the test has weather of its own: %+v %+v", cells, regs)
	}
	return s, by
}

// flowAPI is the world's own server over a world: the seats' routes
// behind the lobby's cache, and the route that adds an event.
func flowAPI(s *Sim) func(method, path, token string, body any) (int, map[string]any) {
	mux := http.NewServeMux()
	srv := &airline.Server{Reg: s.Airline, World: s.lobby}
	srv.Routes(mux)
	mux.HandleFunc("POST /noc/inject", s.serveInject)
	return func(method, path, token string, body any) (int, map[string]any) {
		var buf bytes.Buffer
		if body != nil {
			json.NewEncoder(&buf).Encode(body) //nolint:errcheck
		}
		req := httptest.NewRequest(method, path, &buf)
		if token != "" {
			req.Header.Set("X-Seat-Token", token)
		}
		req.Header.Set(secretHeader, s.linkSecret)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out
	}
}

// rowsOf is the rows of a carrier's flow desk, by flight, with the
// program that each is of.
func rowsOf(t *testing.T, flow map[string]any, kind string) (map[string]any, map[string]map[string]any) {
	t.Helper()
	progs, _ := flow["programs"].([]any)
	for _, p := range progs {
		pm := p.(map[string]any)
		if pm["kind"] != kind {
			continue
		}
		rows := map[string]map[string]any{}
		for _, r := range pm["rows"].([]any) {
			rm := r.(map[string]any)
			rows[rm["flight"].(string)] = rm
		}
		return pm, rows
	}
	t.Fatalf("the flow desk has no program of the kind %s: %v", kind, flow)
	return nil, nil
}

func num(v any) int {
	f, _ := v.(float64)
	return int(f)
}

// A carrier's flow desk through the world's own server. Weather is added
// at O'Hare at 1100 for 1400 to 1600, at half the rate. The command
// centre has 180 minutes of warning, calls 3 an hour and issues a ground
// delay program:
//
//	due    1400 1410 1420 1430 1440 1450 1500 1510 1520 1530
//	       AA   AA   AA   A    B    C    AA   AA   AA   D
//	slot   1400 1420 1440 1500 1520 1540 1600 1610 1620 1630
//	wait      0   10   20   30   40   50   60   60   60   60
//
// The desk sees its 4 flights with their times, the advisory in the form
// of the FAA's, and the exchange that the desk's rule finds for each. The
// seat exchanges the slots of A and B: B then waits 20 and A 50, and 180
// seats save 20 minutes where 60 lose 20: 2,400 seat-minutes. It then
// cancels B and gives its slot at 1500 to C, which waits 10. D takes the
// slot at 1540 that C leaves, by compression, and waits 10.
func TestTheFlowDeskThroughTheServer(t *testing.T) {
	s, by := bootFlowWorld(t)
	call := flowAPI(s)
	code, out := call("POST", "/noc/inject", "", map[string]any{"kind": "weather", "airport": "ORD", "start": 14 * 60, "duration": 120, "factor": 0.5, "wx": "snow"})
	if code != 200 || !strings.Contains(fmt.Sprint(out["ok"]), "flights changed") {
		t.Fatalf("the weather: %d %v", code, out)
	}
	name := fmt.Sprintf("KORDA%02dA", s.BookingDate.Day())
	code, flow := call("GET", "/carrier/UA/flow", "", nil)
	if code != 200 || num(flow["pos"]) != 660 {
		t.Fatalf("the flow desk: %d %v", code, flow)
	}
	prog, rows := rowsOf(t, flow, "gdp")
	if prog["name"] != name || prog["airport"] != "ORD" || prog["from"] != "1400" || prog["to"] != "1630" || !reflect.DeepEqual(prog["rates"], []any{3.0, 3.0, 6.0}) || num(prog["normal_rate"]) != 6 {
		t.Errorf("the program is %v", prog)
	}
	if num(prog["flights"]) != 9 || num(prog["delay_min"]) != 390 || num(prog["max_delay_min"]) != 60 || num(prog["mine"]) != 4 || num(prog["mine_min"]) != 180 ||
		prog["scope"] != "all departures of the contiguous United States" || prog["wx"] != "snow" || prog["cause"] != "WA 84" {
		t.Errorf("the program counts %v", prog)
	}
	out601, _ := s.fate.TaxiTimes("IND")
	for fl, want := range map[string][3]int{"UA0601": {30, 15 * 60, 60}, "UA0602": {40, 15*60 + 20, 180}, "UA0603": {50, 15*60 + 40, 120}, "UA0604": {60, 16*60 + 30, 250}} {
		r := rows[fl]
		f := by[fl]
		if r == nil || num(r["wait_min"]) != want[0] || r["cta"] != hhmm(want[1]) || num(r["seats"]) != want[2] || r["edct"] != hhmm(f.DepMin+want[0]+out601) || r["std"] != hhmm(f.DepMin) || r["binding"] != true || r["from"] != "IND" {
			t.Errorf("%s in the program is %v, want a wait of %d and the slot at %s", fl, r, want[0], hhmm(want[1]))
		}
	}
	// The desk's rule for D: the exchange with C saves 6,500 seat-minutes.
	if sub, _ := rows["UA0604"]["subs"].(map[string]any); sub == nil || sub["with"] != "UA0603" || sub["with_board"] != "IND" || num(sub["saves_seat_min"]) != 6500 || num(sub["wait_min"]) != 10 || num(sub["with_wait_min"]) != 100 {
		t.Errorf("the exchange that the rule finds for D is %v", rows["UA0604"]["subs"])
	}
	// The advisory is in the form of the FAA's: jetway reads it back.
	adv, err := tfm.Parse(fmt.Sprint(prog["text"]))
	if err != nil || num(prog["advisory"]) != 1 {
		t.Fatalf("the advisory %v: %v", prog["text"], err)
	}
	if adv.Kind != tfm.KindGDP || adv.Number != 1 || adv.Facility != "ORD/ZAU" || adv.Date != s.BookingDate.Format("01/02/2006") || adv.Program == nil {
		t.Fatalf("the advisory is %+v", adv)
	}
	day := s.BookingDate.Day()
	if p := adv.Program; !reflect.DeepEqual(p.Rates, []int{3, 3, 6}) || p.Scope.Name != "ALL" || len(p.Scope.Facilities) != 20 || !p.CanadianNone || p.MaxDelay != 60 || p.AvgDelay != 43 ||
		p.EstimatedFor != (tfm.Period{From: tfm.Time{Day: day, Hour: 14}, To: tfm.Time{Day: day, Hour: 16, Min: 29}}) || p.Condition != (tfm.Condition{Category: "WEATHER", Detail: "SNOW-ICE"}) || p.ADLTime != "1100" || p.DelayTable != "ZAU" {
		t.Errorf("the advisory says %+v", p)
	}
	// The carrier's own node hears the advisory over the network.
	var heard []any
	for wait := time.Now().Add(15 * time.Second); len(heard) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("UA's node did not hear the advisory: %v", s.Tenants["UA"].Advisories())
		}
		_, flow = call("GET", "/carrier/UA/flow", "", nil)
		heard, _ = flow["heard"].([]any)
	}
	if want := fmt.Sprintf("ATCSCC ADVZY 001 ORD/ZAU %s CDM GROUND DELAY PROGRAM", s.BookingDate.Format("01/02/2006")); heard[0] != want || len(heard) != 1 {
		t.Errorf("UA's node heard %v, want %q", heard, want)
	}
	if n := s.Tenants["UA"].Advisories(); len(n) != 1 || n[0].Kind != "GDP" || n[0].Element != "ORD" || n[0].Number != 1 || !strings.Contains(n[0].Text, "PROGRAM RATE: 3/3/6") {
		t.Errorf("UA's operations kept %+v", n)
	}
	if s.ANSP.AdvisoriesIssued() != 2 {
		t.Errorf("the command centre sent %d advisories, want 1 to each of the 2 carriers", s.ANSP.AdvisoriesIssued())
	}
	// The board and the operations centre have the program too.
	_, state := call("GET", "/carrier/UA/state", "", nil)
	found := false
	for _, f := range state["flights"].([]any) {
		fm := f.(map[string]any)
		if fm["flight"] == "UA0602" {
			found = true
			if fm["program"] != "gdp" || fm["regulation"] != name || num(fm["slot_min"]) != 40 || fm["cta"] != "1520" || fm["edct"] != hhmm(by["UA0602"].DepMin+40+out601) {
				t.Errorf("the board has UA602 as %v", fm)
			}
		}
	}
	if !found {
		t.Error("the board has no UA602")
	}
	_, desk := call("GET", "/carrier/UA/noc", "", nil)
	if regs, _ := desk["regulations"].([]any); len(regs) != 1 || regs[0].(map[string]any)["kind"] != "gdp" || regs[0].(map[string]any)["rate"] != "3/3/6 of 6 an hour" || regs[0].(map[string]any)["scope"] != "all departures of the contiguous United States" {
		t.Errorf("the operations centre has the regulations %v", desk["regulations"])
	}

	// The seat exchanges the slots of A and B.
	code, taken := call("POST", "/carrier/UA/take", "", map[string]string{"holder": "a test"})
	token, _ := taken["token"].(string)
	if code != 200 || token == "" {
		t.Fatalf("take: %d %v", code, taken)
	}
	code, act := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "subs", Flight: "UA0601", Board: "IND", With: "UA602", WithBoard: "IND"})
	if code != 200 || !strings.Contains(fmt.Sprint(act["result"]), "UA601 waits 50 (was 30), 60 seats, UA602 waits 20 (was 40), 180 seats; 2400 seat-minutes of waiting saved") {
		t.Fatalf("the exchange: %d %v", code, act)
	}
	_, flow = call("GET", "/carrier/UA/flow", "", nil)
	_, rows = rowsOf(t, flow, "gdp")
	if num(rows["UA0601"]["wait_min"]) != 50 || rows["UA0601"]["cta"] != "1520" || num(rows["UA0602"]["wait_min"]) != 20 || rows["UA0602"]["cta"] != "1500" || num(flow["subs"]) != 1 || num(flow["saved_seat_min"]) != 2400 {
		t.Errorf("after the exchange the desk has %v and %v, with %v substitutions", rows["UA0601"], rows["UA0602"], flow["subs"])
	}
	// The exchange that cannot be made is refused, with the reason: D is
	// due at 1530, and the slot at 1500 ends at 1520.
	code, act = call("POST", "/carrier/UA/act", token, airline.Action{Kind: "subs", Flight: "UA0604", Board: "IND", With: "UA0602", WithBoard: "IND"})
	if code == 200 || !strings.Contains(fmt.Sprint(act["error"]), "UA604 cannot use the slot of 1500: it is there at 1530 at the earliest") {
		t.Errorf("the exchange of D and B: %d %v", code, act)
	}
	// A flight in a program sends no REA.
	code, act = call("POST", "/carrier/UA/act", token, airline.Action{Kind: "ready", Flight: "UA0601", Board: "IND"})
	if code == 200 || !strings.Contains(fmt.Sprint(act["error"]), "takes no REA") {
		t.Errorf("the REA of a flight in a program: %d %v", code, act)
	}

	// The seat cancels B and gives its slot at 1500 to C.
	code, act = call("POST", "/carrier/UA/act", token, airline.Action{Kind: "moveup", Flight: "UA0602", Board: "IND", With: "UA0603", WithBoard: "IND"})
	if code != 200 || !strings.Contains(fmt.Sprint(act["result"]), "UA603 has its slot: it waits 10 minutes (was 50)") {
		t.Fatalf("the cancellation with a flight named: %d %v", code, act)
	}
	if a := s.fate.Of(by["UA0602"]); !a.Cancelled || a.Reason != "cancelled by the flow desk: its slot goes to UA603" {
		t.Errorf("B after the lever: %+v", a)
	}
	_, flow = call("GET", "/carrier/UA/flow", "", nil)
	_, rows = rowsOf(t, flow, "gdp")
	if num(rows["UA0603"]["wait_min"]) != 10 || rows["UA0603"]["cta"] != "1500" || num(rows["UA0604"]["wait_min"]) != 10 || rows["UA0604"]["cta"] != "1540" || num(rows["UA0601"]["wait_min"]) != 50 {
		t.Errorf("after the cancellation the desk has C %v, D %v and A %v", rows["UA0603"], rows["UA0604"], rows["UA0601"])
	}
	if rows["UA0602"] != nil {
		t.Errorf("the cancelled flight still has a row: %v", rows["UA0602"])
	}
	// 120 seats save 40 minutes: 4,800 more seat-minutes.
	if num(flow["subs"]) != 2 || num(flow["saved_seat_min"]) != 2400+4800 {
		t.Errorf("the desk counts %v substitutions and %v seat-minutes", flow["subs"], flow["saved_seat_min"])
	}
	// The lever needs the 2 flights, and a flight of another carrier is
	// not found.
	code, act = call("POST", "/carrier/UA/act", token, airline.Action{Kind: "subs", Flight: "UA0601", Board: "IND", With: "AA0500", WithBoard: "IND"})
	if code == 200 || !strings.Contains(fmt.Sprint(act["error"]), "no departure AA0500 from IND") {
		t.Errorf("an exchange with a flight of AA: %d %v", code, act)
	}
}

// The command centre's other initiatives through the server, and a
// carrier's answer to a route.
//
// An airspace flow program over the airspace between NTH and STH, with 3
// an hour called from 1400 to 1500. The normal rate is 6. The 4 flights
// of UA enter at 1400, 1405, 1410 and 1415:
//
//	slot  1400 1420 1440 1500
//	wait     0   15   30   45
//
// The path around the airspace is 12.78 per cent longer: 8 minutes for a
// flight of 60. The seat routes the third flight out: it flies 8 minutes
// more, and the fourth takes its slot at 1440 and waits 25.
func TestTheInitiativesAndTheAnswerToARouteThroughTheServer(t *testing.T) {
	s, by := bootFlowWorld(t)
	call := flowAPI(s)
	code, out := call("POST", "/noc/inject", "", map[string]any{"kind": "afp", "name": "fcajx7", "lat": 35, "lon": -90, "radius_km": 111.19, "start": 14 * 60, "duration": 60, "called": 3, "wx": "thunderstorm"})
	if code != 200 || !strings.Contains(fmt.Sprint(out["ok"]), "afp FCAJX7 from 1400 for 60m: 3 flights changed across 1 carriers") {
		t.Fatalf("the airspace flow program: %d %v", code, out)
	}
	_, flow := call("GET", "/carrier/UA/flow", "", nil)
	prog, rows := rowsOf(t, flow, "afp")
	if prog["name"] != "FCAJX7" || !reflect.DeepEqual(prog["rates"], []any{3.0}) || num(prog["normal_rate"]) != 6 || num(prog["mine"]) != 3 || num(prog["mine_min"]) != 90 || prog["to"] != "1500" {
		t.Errorf("the program is %v", prog)
	}
	for i, want := range []int{0, 15, 30, 45} {
		fl := fmt.Sprintf("UA07%02d", i)
		if r := rows[fl]; num(r["wait_min"]) != want || (want > 0 && r["cta"] != hhmm(14*60+i*5+want)) {
			t.Errorf("%s waits %v and is at the airspace at %v, want %d", fl, r["wait_min"], r["cta"], want)
		}
	}
	if route, _ := rows["UA0702"]["route"].(map[string]any); route == nil || num(route["around_min"]) != 8 || num(route["ground_min"]) != 30 || route["can_around"] != true || route["now"] != "ground" {
		t.Errorf("the choice of the third flight is %v", rows["UA0702"]["route"])
	}
	adv, err := tfm.Parse(fmt.Sprint(prog["text"]))
	if err != nil || adv.Kind != tfm.KindAFP || adv.Facility != "FCAJX7" || adv.Program.ElementType != "FCA" || adv.Program.FlightsIncluded != "ALL FLIGHTS IN FCAJX7 DYNAMIC FLIGHT LIST" ||
		adv.Program.Condition.Detail != "THUNDERSTORMS" || adv.Program.Comments != "WITHIN 60 NM OF 3500N09000W" {
		t.Errorf("the advisory is %+v %+v: %v", adv, adv.Program, err)
	}
	_, taken := call("POST", "/carrier/UA/take", "", map[string]string{"holder": "a test"})
	token, _ := taken["token"].(string)
	code, act := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "reroute", Flight: "UA0702", Board: "NTH", Choice: "around"})
	if code != 200 || !strings.Contains(fmt.Sprint(act["result"]), "UA702 flies the route around FCAJX7: 8 minutes more in the air, off the gate at 1355 and in at 1503") {
		t.Fatalf("the route out: %d %v", code, act)
	}
	_, flow = call("GET", "/carrier/UA/flow", "", nil)
	_, rows = rowsOf(t, flow, "afp")
	if r := rows["UA0702"]; num(r["wait_min"]) != 0 || num(r["route_min"]) != 8 || r["route"].(map[string]any)["now"] != "around" {
		t.Errorf("the flight that was routed out is %v", r)
	}
	if r := rows["UA0703"]; num(r["wait_min"]) != 25 || r["cta"] != "1440" {
		t.Errorf("the flight behind it is %v, want the slot at 1440 and a wait of 25", r)
	}
	if num(flow["routed_out"]) != 1 {
		t.Errorf("the desk counts %v flights routed out", flow["routed_out"])
	}
	_, state := call("GET", "/carrier/UA/state", "", nil)
	for _, f := range state["flights"].([]any) {
		if fm := f.(map[string]any); fm["flight"] == "UA0702" && (num(fm["route_min"]) != 8 || fm["route_for"] != "FCAJX7" || fm["program"] != nil) {
			t.Errorf("the board has the flight that was routed out as %v", fm)
		}
	}
	// An answer that is no answer is refused.
	code, act = call("POST", "/carrier/UA/act", token, airline.Action{Kind: "reroute", Flight: "UA0702", Board: "NTH", Choice: "over"})
	if code == 200 || !strings.Contains(fmt.Sprint(act["error"]), "around or ground") {
		t.Errorf("an answer that is no answer: %d %v", code, act)
	}

	// A required reroute around the same airspace, for the flights that
	// leave from 1655 and before 1715: the flights of UA at 1700, 1705 and
	// 1710. Each flies 8 minutes more. The flight at 1715 leaves when the
	// reroute ends, and is not taken. The seat has the second wait on the
	// ground: it leaves at 1715, 10 minutes late.
	code, out = call("POST", "/noc/inject", "", map[string]any{"kind": "reroute", "name": "no_j6", "airport": "NTH", "lat": 35, "lon": -90, "radius_km": 111.19, "start": 16*60 + 55, "duration": 20})
	if code != 200 || !strings.Contains(fmt.Sprint(out["ok"]), "reroute NO_J6 from 1655 for 20m: 3 flights changed") {
		t.Fatalf("the reroute: %d %v", code, out)
	}
	_, flow = call("GET", "/carrier/UA/flow", "", nil)
	prog, rows = rowsOf(t, flow, "reroute")
	if prog["name"] != "NO_J6" || num(prog["mine"]) != 3 || num(prog["mine_min"]) != 24 || num(rows["UA0801"]["route_min"]) != 8 || rows["UA0803"] != nil {
		t.Errorf("the reroute is %v", prog)
	}
	adv, err = tfm.Parse(fmt.Sprint(prog["text"]))
	if err != nil || adv.Kind != tfm.KindRoute || adv.Route.Action != "RQD" || adv.Route.Name != "NO_J6" || adv.Route.ValidBy != "ETD" || adv.Route.Valid.From.Compact() != fmt.Sprintf("%02d1655", s.BookingDate.Day()) ||
		!reflect.DeepEqual(adv.Route.Destinations, []string{"KSTH"}) || len(adv.Route.Routes) != 1 || adv.Route.Routes[0].Route != "UPT" {
		t.Errorf("the advisory of the reroute is %+v: %v", adv.Route, err)
	}
	code, act = call("POST", "/carrier/UA/act", token, airline.Action{Kind: "reroute", Flight: "UA0801", Board: "NTH", Choice: "ground"})
	if code != 200 || !strings.Contains(fmt.Sprint(act["result"]), "UA801 waits on the ground for NO_J6: off the gate at 1715 (+10) and in at 1815") {
		t.Fatalf("the wait on the ground: %d %v", code, act)
	}
	if a := s.fate.Of(by["UA0801"]); a.Route != 0 || a.ATFM != 10 || a.Program != dayplan.KindReroute || a.RouteChoice != dayplan.RouteGround {
		t.Errorf("the flight that waits on the ground has %+v", a)
	}

	// Miles-in-trail to O'Hare from Indianapolis. The flights are 10
	// minutes apart. 40 miles are 5.7 minutes, and nobody waits: the
	// command centre issues nothing. 100 miles are 14.3 minutes: of the 6
	// flights that are due from 1400 to 1450, the second has the slot at
	// 1414 and waits 4 minutes.
	code, out = call("POST", "/noc/inject", "", map[string]any{"kind": "mit", "airport": "ORD", "miles": 40, "from": []string{"ind"}, "start": 14 * 60, "duration": 60})
	if code != 200 || !strings.Contains(fmt.Sprint(out["ok"]), "the command centre issues nothing") {
		t.Errorf("40 miles in trail: %d %v", code, out)
	}
	code, out = call("POST", "/noc/inject", "", map[string]any{"kind": "mit", "airport": "ORD", "miles": 100, "from": []string{"ind"}, "start": 14 * 60, "duration": 60})
	if code != 200 || !strings.Contains(fmt.Sprint(out["ok"]), "flights changed") {
		t.Fatalf("100 miles in trail: %d %v", code, out)
	}
	_, flow = call("GET", "/carrier/AA/flow", "", nil)
	prog, rows = rowsOf(t, flow, "mit")
	if num(prog["miles"]) != 100 || prog["text"] != "ORD 100MIT 1400-1500 ZAU:ZID" || num(rows["AA0501"]["wait_min"]) != 4 || rows["AA0501"]["cta"] != "1414" {
		t.Errorf("the restriction is %v, and the second flight %v", prog, rows["AA0501"])
	}
	// An airport outside the United States has no program of the command
	// centre, and an airport that the world does not have is refused.
	code, out = call("POST", "/noc/inject", "", map[string]any{"kind": "gdp", "airport": "YYZ", "called": 2, "in": 60})
	if code == 200 || !strings.Contains(fmt.Sprint(out["error"]), "YYZ is not in the United States") {
		t.Errorf("a program at Toronto: %d %v", code, out)
	}
	code, out = call("POST", "/noc/inject", "", map[string]any{"kind": "gdp", "airport": "ZZZ", "called": 2})
	if code == 200 || !strings.Contains(fmt.Sprint(out["error"]), "no airport") {
		t.Errorf("a program at an airport that the world does not have: %d %v", code, out)
	}
	// A program with a called rate and a scope: 2 an hour at O'Hare from
	// 1400 for the departures within 300 miles.
	code, out = call("POST", "/noc/inject", "", map[string]any{"kind": "gdp", "airport": "ORD", "called": 2, "distance_nm": 300, "start": 14 * 60, "duration": 60})
	if code != 200 {
		t.Fatalf("the program with a called rate: %d %v", code, out)
	}
	_, flow = call("GET", "/carrier/AA/flow", "", nil)
	prog, _ = rowsOf(t, flow, "gdp")
	if !reflect.DeepEqual(prog["rates"].([]any)[0], 2.0) || prog["scope"] != "departures within 300 NM" {
		t.Errorf("the program with a called rate is %v", prog)
	}
	if adv, err := tfm.Parse(fmt.Sprint(prog["text"])); err != nil || adv.Program.Scope.DistanceNM != 300 || adv.Program.Rates[0] != 2 {
		t.Errorf("its advisory: %+v %v", adv, err)
	}
}

// The flow desk's decision. 2 hours before a flight in a program leaves
// its gate, the carrier hears its time. A seat that runs flow management
// is asked: take the time, or exchange the slot with the slot that the
// desk's rule finds. The rule's exchange is the default, and a carrier on
// autopilot makes it.
func TestTheFlowDeskIsAskedAboutATimeInAProgram(t *testing.T) {
	s, by := bootFlowWorld(t)
	ctx := context.Background()
	if _, err := s.inject(ctx, nocEvent{Kind: "weather", Airport: "ORD", Start: 14 * 60, Duration: 120, Factor: 0.5}); err != nil {
		t.Fatal(err)
	}
	_, token, err := s.Airline.Take("UA", "a test")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "slots", true); err != nil {
		t.Fatal(err)
	}
	// D is UA604, with 250 seats and a wait of 60 minutes.
	d := by["UA0604"]
	go s.askEDCT(ctx, d, s.fate.Of(d))
	asked := answer(t, s, "UA", token, "accept")
	out, _ := s.fate.TaxiTimes("IND")
	if asked.Department != "slots" || asked.Title != fmt.Sprintf("UA604 IND-ORD has an EDCT: %s (+60)", hhmm(d.DepMin+60+out)) || asked.Default != "accept" || asked.Size != 60 {
		t.Errorf("the question: %+v", asked)
	}
	if got := optionKeys(asked); got != "accept, subs" {
		t.Errorf("the choices are %q, want accept and subs", got)
	}
	if !strings.Contains(asked.Options[1].Label, "exchange slots with UA603 (120 seats): UA604 then waits 10 and UA603 100") || !strings.Contains(asked.Detail, "saves 6500 seat-minutes") {
		t.Errorf("the exchange on offer: %q, %q", asked.Options[1].Label, asked.Detail)
	}
	time.Sleep(100 * time.Millisecond)
	if a := s.fate.Of(d); a.ATFM != 60 {
		t.Errorf("the seat took the time, and D waits %d", a.ATFM)
	}
	// The carrier's operations have the time on file.
	slot, _, _, _ := s.Tenants["UA"].DayNotes(d, s.BookingDate)
	if want := fmt.Sprintf("EDCT %s (+60) · GDP KORDA%02dA · CTA 1630", hhmm(d.DepMin+60+out), s.BookingDate.Day()); slot != want {
		t.Errorf("operations have %q on file, want %q", slot, want)
	}
	// On autopilot the desk takes the time, and makes no exchange.
	if err := s.Airline.SetManual("UA", token, "slots", false); err != nil {
		t.Fatal(err)
	}
	s.askEDCT(ctx, d, s.fate.Of(d))
	if a, c := s.fate.Of(d), s.fate.Of(by["UA0603"]); a.ATFM != 60 || c.ATFM != 50 {
		t.Errorf("on autopilot D waits %d and C %d, want 60 and 50", a.ATFM, c.ATFM)
	}
	// The seat is asked again, and takes the exchange: the tape says so.
	if err := s.Airline.SetManual("UA", token, "slots", true); err != nil {
		t.Fatal(err)
	}
	quiet(t, s, "UA")
	go s.askEDCT(ctx, d, s.fate.Of(d))
	answer(t, s, "UA", token, "subs")
	for wait := time.Now().Add(10 * time.Second); s.fate.Of(d).ATFM != 10; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("after the seat took the exchange D waits %d and C %d, want 10 and 100", s.fate.Of(d).ATFM, s.fate.Of(by["UA0603"]).ATFM)
		}
	}
	if c := s.fate.Of(by["UA0603"]); c.ATFM != 100 {
		t.Errorf("after the exchange C waits %d, want 100", c.ATFM)
	}
	quiet(t, s, "UA")
	exchanged := func() bool {
		for _, ev := range s.Airline.Tape("UA") {
			if ev.Kind == "action" && strings.Contains(ev.Text, "flow desk: slots exchanged: UA604 waits 10 (was 60), 250 seats, UA603 waits 100 (was 50), 120 seats; 6500 seat-minutes of waiting saved") {
				return true
			}
		}
		return false
	}
	for wait := time.Now().Add(10 * time.Second); !exchanged(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the tape does not say what the desk did: %+v", s.Airline.Tape("UA"))
		}
	}
	if slot, _, _, _ := s.Tenants["UA"].DayNotes(d, s.BookingDate); !strings.Contains(slot, "(+10)") || !strings.Contains(slot, "CTA 1540") {
		t.Errorf("after the exchange operations have %q on file", slot)
	}
	// A flight that no exchange helps has the time alone on offer. D now
	// has the slot at 1540 and the most seats. It cannot use the slot of A
	// at 1500, and in the slot of B at 1520 it would save 10 minutes for
	// 250 seats where B would lose 20 for 180. The question is of 10
	// minutes, and the seat asks to hear of each.
	if err := s.Airline.SetAskFrom("UA", token, "slots", 0); err != nil {
		t.Fatal(err)
	}
	go s.askEDCT(ctx, d, s.fate.Of(d))
	if asked := answer(t, s, "UA", token, "accept"); optionKeys(asked) != "accept" || asked.Default != "accept" || asked.Size != 10 {
		t.Errorf("the question about D after the exchange: %+v", asked)
	}
}

// A flight of a required reroute is asked about 2 hours before it leaves.
// The route adds 8 minutes. The reroute is for the departures to 1715. A
// flight that leaves at 1700 would wait 15 minutes on the ground, and the
// desk flies the route. A flight that leaves at 1710 would wait 5
// minutes: the desk waits, because the flight then lands sooner.
func TestTheFlowDeskAnswersARequiredReroute(t *testing.T) {
	s, by := bootFlowWorld(t)
	ctx := context.Background()
	if _, err := s.inject(ctx, nocEvent{Kind: "reroute", Name: "NO_J6", Lat: 35, Lon: -90, RadiusKM: 111.19, Start: 16*60 + 55, Duration: 20}); err != nil {
		t.Fatal(err)
	}
	first, third := by["UA0800"], by["UA0802"]
	s.askRoute(ctx, first)
	s.askRoute(ctx, third)
	if a := s.fate.Of(first); a.Route != 8 || a.ATFM != 0 || a.ArrDelay != 8 {
		t.Errorf("the flight that leaves at 1700 has %+v, want the route", a)
	}
	if a := s.fate.Of(third); a.Route != 0 || a.ATFM != 5 || a.DepDelay != 5 || a.ArrDelay != 5 || a.Program != dayplan.KindReroute {
		t.Errorf("the flight that leaves at 1710 has %+v, want 5 minutes on the ground", a)
	}
	said := false
	for _, ev := range s.Airline.Tape("UA") {
		said = said || (ev.Kind == "action" && strings.Contains(ev.Text, "flow desk: UA802 waits on the ground for NO_J6: off the gate at 1715 (+5)"))
	}
	if !said {
		t.Errorf("the tape does not say what the desk did: %+v", s.Airline.Tape("UA"))
	}
	// A seat is asked, with the 2 choices and their minutes.
	_, token, err := s.Airline.Take("UA", "a test")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "slots", true); err != nil {
		t.Fatal(err)
	}
	// The question is of 8 minutes, and a seat is asked from 30: this one
	// asks to hear of each.
	if err := s.Airline.SetAskFrom("UA", token, "slots", 0); err != nil {
		t.Fatal(err)
	}
	second := by["UA0801"]
	go s.askRoute(ctx, second)
	asked := answer(t, s, "UA", token, "ground")
	if asked.Title != "UA801 NTH-STH has a required reroute: 8 minutes more in the air" || asked.Default != "around" || optionKeys(asked) != "around, ground" ||
		!strings.Contains(asked.Options[1].Label, "+10 minutes at the gate") {
		t.Errorf("the question: %+v", asked)
	}
	for wait := time.Now().Add(10 * time.Second); s.fate.Of(second).ATFM != 10; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the flight after the seat answered ground: %+v", s.fate.Of(second))
		}
	}
}

// bootCrewFlowWorld is a world of 2 carriers at Chicago O'Hare, held at
// 1100, with the flights of the plan's test of an exchange that cancels a
// flight. 8 flights are due at O'Hare from 1600, 1 each 10 minutes:
//
//	due    1600 1610 1620 1630 1640 1650 1700 1710
//	       AA   AA   AA   AA   AA   A    AA   B
//
// A is UA601 with 60 seats and B UA602 with 180. A is the second leg of
// the aircraft N1. Its crew flew UA600 from O'Hare at 0610, and reported
// at 0510.
func bootCrewFlowWorld(t *testing.T) (*Sim, map[string]world.Flight) {
	t.Helper()
	airport := func(iata string, lat, lon float64) world.Airport {
		return world.Airport{IATA: iata, ICAO: "K" + iata, Name: iata, City: iata, Country: "United States", Lat: lat, Lon: lon, TZ: "UTC"}
	}
	carrier := func(code, icao string) world.Carrier {
		return world.Carrier{Designator: code, Name: code + " Airways", Country: "United States", ICAO: icao, Hub: "ORD", TTYAddress: "ORDRM" + code, Format: "typeb", Transport: "tcp"}
	}
	m := &world.Manifest{
		Airports: []world.Airport{airport("ORD", 41.98, -87.90), airport("IND", 39.72, -86.29)},
		Carriers: []world.Carrier{carrier("UA", "UAL"), carrier("AA", "AAL")},
	}
	land := func(c string, n int, from, to string, arr, seats int, tail string) {
		m.Flights = append(m.Flights, world.Flight{Carrier: c, Number: fmt.Sprintf("%04d", n), From: from, To: to, DepMin: arr - 75, ArrMin: arr, BlockMin: 75, Seats: seats, KM: 400, Tail: tail})
	}
	for i := 0; i < 6; i++ {
		land("AA", 100+i, "IND", "ORD", 8*60+i*10, 100, "")
	}
	land("UA", 600, "ORD", "IND", 7*60+25, 60, "N1")
	for i := 0; i < 5; i++ {
		land("AA", 500+i, "IND", "ORD", 16*60+i*10, 100, "")
	}
	land("UA", 601, "IND", "ORD", 16*60+50, 60, "N1")
	land("AA", 506, "IND", "ORD", 17*60, 100, "")
	land("UA", 602, "IND", "ORD", 17*60+10, 180, "")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	s, err := Boot(ctx, m, Options{GDSCount: 1, IROPSInterval: time.Hour, NoCrew: true, DecisionWindow: 20 * time.Second, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	s.DSP = nil
	s.clock.Sync(time.Now(), 11*60, 0)
	by := map[string]world.Flight{}
	for _, fs := range s.Flights {
		for _, f := range fs {
			by[f.Carrier+f.Number] = f
			flies(s, f)
		}
	}
	if cells, regs, _ := s.fate.Picture(); len(cells) != 0 || len(regs) != 0 {
		t.Fatalf("the world of the test has weather of its own: %+v %+v", cells, regs)
	}
	return s, by
}

// An exchange that cancels a flight, through the world's own server.
// Somebody adds a ground delay program at O'Hare with 2 an hour from 1600
// to 2000: flight i has the slot at 1600 plus 30 i minutes. A waits 100
// minutes in the slot at 1830, and B 140 in the slot at 1930.
//
// The desk's rule finds the exchange for B: 180 seats wait 60 minutes
// less and 60 seats 60 more, which saves 7,200 seat-minutes. In the slot
// at 1930 A is at the gate at 1930, and the duty of its crew ends at
// 1945. The crew reported at 0510 and has 12 hours, and 14 with the
// extension: to 1910. The plan would cancel A, so the exchange is not
// made: for a seat that pulls the lever, and for the desk on autopilot.
func TestAnExchangeThatCancelsAFlightIsRefusedThroughTheServer(t *testing.T) {
	s, by := bootCrewFlowWorld(t)
	call := flowAPI(s)
	code, out := call("POST", "/noc/inject", "", map[string]any{"kind": "gdp", "airport": "ORD", "start": 16 * 60, "duration": 240, "called": 2})
	if code != 200 {
		t.Fatalf("the program: %d %v", code, out)
	}
	waits := func() (a, b int, flow map[string]any) {
		_, flow = call("GET", "/carrier/UA/flow", "", nil)
		_, rows := rowsOf(t, flow, "gdp")
		return num(rows["UA0601"]["wait_min"]), num(rows["UA0602"]["wait_min"]), flow
	}
	a, b, flow := waits()
	if a != 100 || b != 140 {
		t.Fatalf("A waits %d and B %d, want 100 and 140", a, b)
	}
	_, rows := rowsOf(t, flow, "gdp")
	if sub, _ := rows["UA0602"]["subs"].(map[string]any); sub == nil || sub["with"] != "UA0601" || num(sub["saves_seat_min"]) != 7200 || num(sub["wait_min"]) != 80 || num(sub["with_wait_min"]) != 160 {
		t.Errorf("the exchange that the rule finds for B is %v", rows["UA0602"]["subs"])
	}
	code, taken := call("POST", "/carrier/UA/take", "", map[string]string{"holder": "a test"})
	token, _ := taken["token"].(string)
	if code != 200 || token == "" {
		t.Fatalf("take: %d %v", code, taken)
	}
	const why = "the exchange is not made: with it the plan cancels UA601 (crew duty limit: duty 14h35m0s over the 12h0m0s limit even extended)"
	code, act := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "subs", Flight: "UA0602", Board: "IND", With: "UA0601", WithBoard: "IND"})
	if code == 200 || !strings.Contains(fmt.Sprint(act["error"]), why) {
		t.Errorf("the exchange: %d %v", code, act)
	}
	if a, b, flow := waits(); a != 100 || b != 140 || num(flow["subs"]) != 0 || s.fate.Of(by["UA0601"]).Cancelled {
		t.Errorf("after the lever A waits %d and B %d, with %v substitutions", a, b, flow["subs"])
	}
	// The seat runs the desk, and takes the exchange when it is asked
	// about B: the tape says that the exchange was not made.
	if err := s.Airline.SetManual("UA", token, "slots", true); err != nil {
		t.Fatal(err)
	}
	go s.askEDCT(context.Background(), by["UA0602"], s.fate.Of(by["UA0602"]))
	if asked := answer(t, s, "UA", token, "subs"); asked.Default != "accept" || optionKeys(asked) != "accept, subs" {
		t.Errorf("the question about B: %+v", asked)
	}
	said := func() bool {
		for _, ev := range s.Airline.Tape("UA") {
			if ev.Kind == "action" && strings.Contains(ev.Text, "flow desk: not done: "+why) {
				return true
			}
		}
		return false
	}
	for wait := time.Now().Add(10 * time.Second); !said(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the tape does not say that the exchange was not made: %+v", s.Airline.Tape("UA"))
		}
	}
	if a, b, flow := waits(); a != 100 || b != 140 || num(flow["subs"]) != 0 || s.fate.Of(by["UA0601"]).Cancelled {
		t.Errorf("after the desk's try A waits %d and B %d, with %v substitutions", a, b, flow["subs"])
	}
}

// A carrier's operations keep the time of a flight in a program, and the
// advisories that the carrier's node heard. A time is taken away again
// when no program holds the flight. Operations keep the last 100
// advisories of a day.
func TestOperationsKeepTheTimesAndTheAdvisories(t *testing.T) {
	s, by := bootFlowWorld(t)
	ctx := context.Background()
	tn := s.Tenants["UA"]
	f := by["UA0601"]
	held := dayplan.Flight{CTOT: 14*60 + 5, ATFM: 40, Program: dayplan.KindGDP, Regulation: "KORDA26A", CTA: 15*60 + 20}
	onFile := func() string {
		slot, _, _, _ := tn.DayNotes(f, s.BookingDate)
		return slot
	}
	s.control(f, held)
	if got := onFile(); got != "EDCT 1405 (+40) · GDP KORDA26A · CTA 1520" {
		t.Errorf("operations have %q on file", got)
	}
	// A flight that is cancelled, a flight that no program holds, and a
	// flight with no time: no line.
	for name, fate := range map[string]dayplan.Flight{
		"cancelled":  {CTOT: 14*60 + 5, ATFM: 40, Program: dayplan.KindGDP, Regulation: "KORDA26A", Cancelled: true},
		"no program": {CTOT: 14*60 + 5, ATFM: 40, Regulation: "EDDFA26A"},
		"no time":    {Program: dayplan.KindReroute, Regulation: "RTE261"},
	} {
		s.control(f, held)
		s.control(f, fate)
		if got := onFile(); got != "" {
			t.Errorf("%s: operations have %q on file", name, got)
		}
	}
	if n := tn.SlotsHeard()["EDCT"]; n != 7 {
		t.Errorf("operations counted %d times, want 7", n)
	}
	// A carrier that this machine does not run has no operations here.
	s.control(world.Flight{Carrier: "ZZ", Number: "0001", From: "IND"}, held)

	// The node hears the advisory of a program, which has the number 1.
	// It then hears 100 more, with the numbers 2 to 101.
	if _, err := s.inject(ctx, nocEvent{Kind: "weather", Airport: "ORD", Start: 14 * 60, Duration: 120, Factor: 0.5}); err != nil {
		t.Fatal(err)
	}
	var text string
	for _, pr := range s.fate.Programs("UA", 11*60) {
		if text, _ = s.advisoryOf(pr, 1); text != "" {
			break
		}
	}
	adv, err := tfm.Parse(text)
	if err != nil {
		t.Fatalf("the advisory %q: %v", text, err)
	}
	for wait := time.Now().Add(15 * time.Second); len(tn.Advisories()) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("UA's node did not hear the advisory")
		}
	}
	for n := 2; n <= 101; n++ {
		adv.Number = n
		if err := tn.Advisory(ctx, adv, nil); err != nil {
			t.Fatal(err)
		}
	}
	kept := tn.Advisories()
	if len(kept) != 100 || kept[0].Number != 2 || kept[99].Number != 101 || kept[99].Kind != "GDP" || kept[99].Element != "ORD" ||
		!strings.HasPrefix(kept[99].Title, "ATCSCC ADVZY 101 ORD/ZAU") || !strings.Contains(kept[99].Text, "PROGRAM RATE: 3/3/6") {
		t.Errorf("operations kept %d advisories, from %d to %d: want the 100 from 2 to 101", len(kept), kept[0].Number, kept[len(kept)-1].Number)
	}
	tn.NewDay()
	if kept := tn.Advisories(); len(kept) != 0 {
		t.Errorf("after the day operations keep %d advisories", len(kept))
	}
}

// The command centre sends no advisory to a carrier with no address on
// the aeronautical fixed network.
func TestACarrierWithNoAddressHearsNoAdvisory(t *testing.T) {
	s, _ := bootFlowWorld(t)
	ctx := context.Background()
	before := s.ANSP.AdvisoriesIssued()
	for _, c := range []world.Carrier{{Designator: "ZZ", Hub: "ORD"}, {Designator: "ZZ", ICAO: "ZZZ", Hub: "XXX"}} {
		if err := s.ANSP.Advise(ctx, c, "ATCSCC ADVZY 001 DCC 01/01/2027 OPERATIONS PLAN", "TEXT"); err != nil {
			t.Errorf("the carrier %+v: %v", c, err)
		}
	}
	if got := s.ANSP.AdvisoriesIssued(); got != before {
		t.Errorf("the command centre sent %d advisories to carriers with no address", got-before)
	}
	if err := s.ANSP.Advise(ctx, s.carriers["UA"], "ATCSCC ADVZY 001 DCC 01/01/2027 OPERATIONS PLAN", "TEXT"); err != nil || s.ANSP.AdvisoriesIssued() != before+1 {
		t.Errorf("an advisory to UA: %v, and %d sent", err, s.ANSP.AdvisoriesIssued()-before)
	}
}

// The world's loop asks the flow desk 2 hours before a flight leaves its
// gate. D is UA604 in the ground delay program at O'Hare, and is due off
// its gate at 1415: the loop tells UA its time in the minute to 1215, and
// the desk on autopilot makes the exchange with C. C is cancelled before
// its own minute, 1135, and the loop does not ask about it. UA802 is in a
// required reroute and is due off its gate at 1710: the loop asks in the
// minute to 1510, and the desk waits on the ground.
func TestTheLoopAsksTheFlowDeskTwoHoursBeforeAFlight(t *testing.T) {
	s, by := bootFlowWorld(t)
	ctx := context.Background()
	if _, err := s.inject(ctx, nocEvent{Kind: "weather", Airport: "ORD", Start: 14 * 60, Duration: 120, Factor: 0.5}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.inject(ctx, nocEvent{Kind: "reroute", Name: "NO_J6", Lat: 35, Lon: -90, RadiusKM: 111.19, Start: 16*60 + 55, Duration: 20}); err != nil {
		t.Fatal(err)
	}
	day := s.BookingDate
	said := func(kind, text string) bool {
		for _, ev := range s.Airline.Tape("UA") {
			if ev.Kind == kind && strings.Contains(ev.Text, text) {
				return true
			}
		}
		return false
	}
	fly := func(f world.Flight) {
		at := f.DepMin - slotBefore
		s.flyFlights(ctx, day, at-1, at, s.aloftAt(day, at-1))
	}
	wait := func(what string, done func() bool) {
		t.Helper()
		for until := time.Now().Add(15 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(until) {
				t.Fatalf("%s: the tape is %+v", what, s.Airline.Tape("UA"))
			}
		}
	}
	c, d, third := by["UA0603"], by["UA0604"], by["UA0802"]
	s.fate.Update(c, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	fly(c)
	fly(d)
	wait("the time of D", func() bool { return said("incident", "UA604 IND-ORD has an EDCT") })
	fly(third)
	wait("the route of UA802", func() bool {
		return said("incident", "UA802 NTH-STH is in the required reroute NO_J6") && said("action", "flow desk: UA802 waits on the ground for NO_J6")
	})
	if said("incident", "UA603 IND-ORD has an EDCT") {
		t.Error("the loop told UA the time of a flight that is cancelled")
	}
	// No slot message of the Network Manager goes to a flight of a
	// program.
	if n := s.Tenants["UA"].SlotsHeard(); n["SAM"] != 0 || n["EDCT"] == 0 {
		t.Errorf("UA's operations heard %v, want the times of the program and no SAM", n)
	}
}

// The advisory of each kind of initiative, read back with jetway.
func TestTheAdvisoryOfEachKindOfInitiative(t *testing.T) {
	s, by := bootFlowWorld(t)
	area := &dayplan.Area{Lat: 35, Lon: -90, RadiusKM: 111.12}
	held := dayplan.ProgramFlight{Flight: by["UA0601"], Wait: 40}
	other := dayplan.ProgramFlight{Flight: world.Flight{Carrier: "UA", Number: "0999", From: "DEN", To: "ORD"}, Exempt: true}
	// A ground stop at an airport that has no centre: the facility is the
	// airport alone. The scope is the centres of the departures that the
	// stop holds: Indianapolis is in ZID. Denver, whose flight the stop
	// does not hold, is not in the scope.
	stop := dayplan.Program{Regulation: dayplan.Regulation{Kind: dayplan.KindGS, Name: "PANCGS26", Airport: "ANC", Start: 13 * 60, End: 14*60 + 15,
		Flights: 2, DelayMin: 90, MaxDelay: 50, Wx: dayplan.KindSnow, CauseText: "WA 84", Issued: 13 * 60}, Mine: []dayplan.ProgramFlight{held, other}}
	text, err := s.advisoryOf(stop, 7)
	adv, perr := tfm.Parse(text)
	if err != nil || perr != nil || adv.Kind != tfm.KindGS || adv.Number != 7 || adv.Facility != "ANC" || adv.Stop == nil {
		t.Fatalf("the advisory of the stop: %v %v\n%s", err, perr, text)
	}
	if st := adv.Stop; st.Element != "ANC" || !reflect.DeepEqual(st.Scope.Facilities, []string{"ZID"}) || st.New != (tfm.Delays{Total: 90, Max: 50, Avg: 45}) ||
		st.Condition != (tfm.Condition{Category: "WEATHER", Detail: "SNOW-ICE"}) {
		t.Errorf("the stop says %+v", st)
	}
	// A stop that holds no flight has no mean wait.
	stop.Flights, stop.DelayMin, stop.MaxDelay = 0, 0, 0
	if text, err := s.advisoryOf(stop, 8); err != nil || !strings.Contains(text, "ADVZY 008 ANC ") {
		t.Errorf("the advisory of a stop with no flight: %v\n%s", err, text)
	}

	// A ground delay program for the departures of 2 centres and of
	// Toronto, but for those of Teterboro.
	gdp := dayplan.Program{Regulation: dayplan.Regulation{Kind: dayplan.KindGDP, Name: "KORDA26A", Airport: "ORD", Start: 14 * 60, End: 16 * 60, Rates: []int{3, 3}, NormalRate: 6,
		Flights: 2, DelayMin: 30, MaxDelay: 20, CauseText: "WA 84", Issued: 11 * 60,
		Scope: &dayplan.Scope{Centres: []string{"ZID", "ZAU"}, Airports: []string{"YYZ"}, Exempt: []string{"TEB"}}}, Mine: []dayplan.ProgramFlight{held}}
	text, err = s.advisoryOf(gdp, 4)
	adv, perr = tfm.Parse(text)
	if err != nil || perr != nil || adv.Kind != tfm.KindGDP || adv.Facility != "ORD/ZAU" || adv.Program == nil {
		t.Fatalf("the advisory of the program: %v %v\n%s", err, perr, text)
	}
	if p := adv.Program; p.CanadianNone || !reflect.DeepEqual(p.Canadian, []string{"CYYZ"}) || !reflect.DeepEqual(p.Exempt, []string{"TEB"}) ||
		p.Scope.Name != "MANUAL" || !reflect.DeepEqual(p.Scope.Facilities, []string{"ZID", "ZAU"}) || p.AvgDelay != 15 || p.MaxDelay != 20 {
		t.Errorf("the program says %+v", p)
	}

	// An airspace flow program with its airspace, and with none.
	afp := dayplan.Program{Regulation: dayplan.Regulation{Kind: dayplan.KindAFP, Name: "FCAJX7", Start: 14 * 60, End: 15 * 60, Rates: []int{3}, NormalRate: 6,
		Flights: 3, DelayMin: 90, MaxDelay: 45, Wx: dayplan.KindThunderstorm, CauseText: "WE 81", Issued: 11 * 60, Area: area}, Mine: []dayplan.ProgramFlight{held}}
	text, err = s.advisoryOf(afp, 2)
	adv, perr = tfm.Parse(text)
	if err != nil || perr != nil || adv.Kind != tfm.KindAFP || adv.Facility != "FCAJX7" || adv.Program == nil || adv.Program.Element != "FCAJX7" ||
		!strings.Contains(text, "WITHIN 60 NM OF 3500N09000W") || !strings.Contains(text, "ALL FLIGHTS IN FCAJX7 DYNAMIC FLIGHT LIST") {
		t.Errorf("the advisory of the airspace flow program: %v %v\n%s", err, perr, text)
	}
	afp.Area = nil
	if text, err := s.advisoryOf(afp, 2); err != nil || strings.Contains(text, "WITHIN") {
		t.Errorf("the advisory of a program with no airspace: %v\n%s", err, text)
	}

	// A required reroute for the departures of 2 places has those as its
	// origins, and a route for each. With none it has the centres of the
	// flights that it takes.
	rte := dayplan.Program{Regulation: dayplan.Regulation{Kind: dayplan.KindReroute, Name: "NO_J6", Start: 14 * 60, End: 15 * 60, Flights: 1, DelayMin: 8,
		CauseText: "WE 81", Issued: 11 * 60, Area: area, From: []string{"ZNY", "IND"}}, Mine: []dayplan.ProgramFlight{held, other}}
	text, err = s.advisoryOf(rte, 3)
	adv, perr = tfm.Parse(text)
	if err != nil || perr != nil || adv.Kind != tfm.KindRoute || adv.Facility != "DCC" || adv.Route == nil || adv.Route.Action != "RQD" || adv.Route.Name != "NO_J6" ||
		!reflect.DeepEqual(adv.Route.Facilities, []string{"ZID"}) || len(adv.Route.Routes) != 2 || !reflect.DeepEqual(adv.Route.Routes[0].Origins, []string{"ZNY"}) ||
		!reflect.DeepEqual(adv.Route.Routes[1].Origins, []string{"IND"}) || !reflect.DeepEqual(adv.Route.Routes[0].Destinations, []string{"KORD"}) ||
		adv.Route.ConstrainedArea != "WITHIN 60 NM OF 3500N09000W" {
		t.Errorf("the advisory of the reroute: %v %v\n%+v\n%s", err, perr, adv.Route, text)
	}
	rte.From, rte.Area = nil, nil
	text, err = s.advisoryOf(rte, 3)
	adv, perr = tfm.Parse(text)
	if err != nil || perr != nil || len(adv.Route.Routes) != 1 || !reflect.DeepEqual(adv.Route.Routes[0].Origins, []string{"ZID"}) || adv.Route.ConstrainedArea != "" {
		t.Errorf("the advisory of a reroute for all departures: %v %v\n%s", err, perr, text)
	}

	// Miles-in-trail is a row of the page of restrictions, and an
	// initiative of no kind has no advisory.
	mit := dayplan.Program{Regulation: dayplan.Regulation{Kind: dayplan.KindMIT, Name: "KORDMIT26", Airport: "ORD", Miles: 20, Start: 14 * 60, End: 15 * 60}, Mine: []dayplan.ProgramFlight{held, other}}
	if text, err := s.advisoryOf(mit, 0); err != nil || text != "ORD 20MIT 1400-1500 ZAU:ZID" {
		t.Errorf("the restriction is %q, %v", text, err)
	}
	if _, err := s.advisoryOf(dayplan.Program{Regulation: dayplan.Regulation{Name: "EDDFA26A"}}, 1); err == nil {
		t.Error("a regulation of the Network Manager has an advisory")
	}
}

// The command centre sends the advisory of an initiative 1 time, to each
// carrier that it holds a flight of, and says the count of those flights.
// A flight of the program that does not wait is not counted: AA has 6
// flights in the program at O'Hare, and 5 of them wait 210 minutes.
// Miles-in-trail has no advisory.
func TestTheCommandCentreSendsAnAdvisoryOnce(t *testing.T) {
	s, _ := bootFlowWorld(t)
	ctx := context.Background()
	if _, err := s.inject(ctx, nocEvent{Kind: "weather", Airport: "ORD", Start: 14 * 60, Duration: 120, Factor: 0.5}); err != nil {
		t.Fatal(err)
	}
	if got := s.ANSP.AdvisoriesIssued(); got != 2 {
		t.Fatalf("the command centre sent %d advisories, want 1 to each of the 2 carriers", got)
	}
	name := fmt.Sprintf("KORDA%02dA", s.BookingDate.Day())
	for code, want := range map[string]string{"UA": "4 of your flights, 180 minutes", "AA": "5 of your flights, 210 minutes"} {
		said := false
		for _, ev := range s.Airline.Tape(code) {
			said = said || (ev.Kind == "incident" && ev.Text == "ADVZY 001 ground delay program "+name+" at ORD, 1400 to 1630, 3/3/6 an hour of 6: "+want)
		}
		if !said {
			t.Errorf("the tape of %s does not say %q: %+v", code, want, s.Airline.Tape(code))
		}
	}
	s.advise(ctx, 11*60)
	s.advise(ctx, 11*60+1)
	if got := s.ANSP.AdvisoriesIssued(); got != 2 {
		t.Errorf("after 2 more turns the command centre sent %d advisories", got)
	}
	if _, err := s.inject(ctx, nocEvent{Kind: "mit", Airport: "ORD", Miles: 100, Start: 14 * 60, Duration: 60}); err != nil {
		t.Fatal(err)
	}
	if got := s.ANSP.AdvisoriesIssued(); got != 2 {
		t.Errorf("after the miles-in-trail the command centre sent %d advisories", got)
	}
	said := false
	for _, ev := range s.Airline.Tape("AA") {
		said = said || (ev.Kind == "incident" && strings.HasPrefix(ev.Text, "miles-in-trail ") && strings.Contains(ev.Text, ": 100 miles to ORD, 1400 to 1500: "))
	}
	if !said {
		t.Errorf("the tape of AA does not have the restriction: %+v", s.Airline.Tape("AA"))
	}
}

// quiet waits until a carrier has no decision open: the answer to the
// last question is taken.
func quiet(t *testing.T, s *Sim, code string) {
	t.Helper()
	for wait := time.Now().Add(10 * time.Second); len(s.Airline.Inbox(code)) != 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("%s has a decision open still: %+v", code, s.Airline.Inbox(code))
		}
	}
}

// The desk's rule for a flight of an airspace flow program. The airspace
// is a circle of 1.2 degrees between NTH and STH: a flight enters it 12
// minutes after it leaves its gate, and the path around it is 18.6 per
// cent longer, 12 minutes for a flight of 60. 3 an hour are called from
// 1354. The 4 flights of UA enter at 1357, 1402, 1407 and 1412:
//
//	slot  1354 1414 1434 1454
//	wait     0   12   27   42
//
// The second flight waits 12 minutes, and the route adds 12: the desk
// takes the time. The third waits 27: the desk routes it out, and the
// fourth takes its slot and waits 22.
func TestTheDeskRoutesAFlightOutWhenTheRouteIsShorter(t *testing.T) {
	s, by := bootFlowWorld(t)
	ctx := context.Background()
	if _, err := s.inject(ctx, nocEvent{Kind: "afp", Name: "FCAJX7", Lat: 35, Lon: -90, RadiusKM: 1.2 * 111.19, Start: 13*60 + 54, Duration: 60, Called: 3}); err != nil {
		t.Fatal(err)
	}
	second, third, fourth := by["UA0701"], by["UA0702"], by["UA0703"]
	if a, b, c := s.fate.Of(second), s.fate.Of(third), s.fate.Of(fourth); a.ATFM != 12 || b.ATFM != 27 || c.ATFM != 42 {
		t.Fatalf("the 3 flights wait %d, %d and %d: want 12, 27 and 42", a.ATFM, b.ATFM, c.ATFM)
	}
	s.askEDCT(ctx, second, s.fate.Of(second))
	if a := s.fate.Of(second); a.ATFM != 12 || a.Route != 0 {
		t.Errorf("the second flight has %+v, want the wait of 12 minutes", a)
	}
	s.askEDCT(ctx, third, s.fate.Of(third))
	if a, c := s.fate.Of(third), s.fate.Of(fourth); a.ATFM != 0 || a.Route != 12 || a.ArrDelay != 12 || c.ATFM != 22 {
		t.Errorf("the third flight has %+v and the fourth waits %d: want the route of 12 minutes, and 22", a, c.ATFM)
	}
	said := false
	for _, ev := range s.Airline.Tape("UA") {
		said = said || (ev.Kind == "action" && strings.Contains(ev.Text, "flow desk: UA702 flies the route around FCAJX7: 12 minutes more in the air"))
	}
	if !said {
		t.Errorf("the tape does not say what the desk did: %+v", s.Airline.Tape("UA"))
	}
	call := flowAPI(s)
	if _, flow := call("GET", "/carrier/UA/flow", "", nil); num(flow["routed_out"]) != 1 {
		t.Errorf("the desk counts %v flights routed out, want 1", flow["routed_out"])
	}
	// The loop asks about a flight that flies a route. The third flight
	// flies around an airspace flow program, and that is no required
	// reroute: it keeps its route.
	s.askRoute(ctx, third)
	if a := s.fate.Of(third); a.Route != 12 || a.ATFM != 0 {
		t.Errorf("after the question about a reroute the third flight has %+v", a)
	}
	for _, ev := range s.Airline.Tape("UA") {
		if strings.Contains(ev.Text, "is in the required reroute") {
			t.Errorf("the tape says that a flight of an airspace flow program is in a reroute: %q", ev.Text)
		}
	}
	// A seat is asked about the fourth flight, with the route on offer:
	// 12 minutes are less than 22. It is asked about the third flight with
	// the time alone: that flight flies the route already.
	_, token, err := s.Airline.Take("UA", "a test")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "slots", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetAskFrom("UA", token, "slots", 0); err != nil {
		t.Fatal(err)
	}
	go s.askEDCT(ctx, fourth, s.fate.Of(fourth))
	if asked := answer(t, s, "UA", token, "accept"); optionKeys(asked) != "accept, around" || asked.Default != "around" || !strings.Contains(asked.Options[1].Label, "route out of FCAJX7: 12 minutes more in the air") {
		t.Errorf("the question about the fourth flight: %+v", asked)
	}
	quiet(t, s, "UA")
	go s.askEDCT(ctx, third, s.fate.Of(third))
	if asked := answer(t, s, "UA", token, "accept"); optionKeys(asked) != "accept" || asked.Default != "accept" {
		t.Errorf("the question about the third flight: %+v", asked)
	}
}

// A flight that begins in the airspace has no route around it, and a
// flight that waits on the ground in place of a required reroute is asked
// about its time alone. NTH is in a circle of 1 degree about 36.5 north:
// the flights from NTH enter the airspace at their gates.
func TestTheDeskOffersNoRouteThatDoesNotExist(t *testing.T) {
	s, by := bootFlowWorld(t)
	ctx := context.Background()
	if _, err := s.inject(ctx, nocEvent{Kind: "afp", Name: "FCAJX7", Lat: 36.5, Lon: -90, RadiusKM: 111.19, Start: 13*60 + 45, Duration: 60, Called: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.inject(ctx, nocEvent{Kind: "reroute", Name: "NO_J6", Lat: 34, Lon: -90, RadiusKM: 44, Start: 16*60 + 55, Duration: 18}); err != nil {
		t.Fatal(err)
	}
	second := by["UA0701"]
	if a := s.fate.Of(second); a.ATFM != 15 || a.Program != dayplan.KindAFP {
		t.Fatalf("the second flight has %+v, want 15 minutes in the program", a)
	}
	_, token, err := s.Airline.Take("UA", "a test")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "slots", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetAskFrom("UA", token, "slots", 0); err != nil {
		t.Fatal(err)
	}
	go s.askEDCT(ctx, second, s.fate.Of(second))
	if asked := answer(t, s, "UA", token, "accept"); optionKeys(asked) != "accept" {
		t.Errorf("the question about a flight that begins in the airspace: %+v", asked)
	}
	// The reroute is for the departures from 1655 to 1712. Its airspace is
	// a circle of 44 km, and the route around it adds 2 minutes. UA802
	// leaves at 1710: it would wait 3 minutes on the ground, and the
	// desk's default is the route. The seat waits on the ground, and is
	// then asked about the time alone.
	third := by["UA0802"]
	offer, ok := s.fate.Offer(s.Manifest, third, 11*60)
	if !ok || offer.Around != 2 || offer.Ground != 3 || offer.Now != dayplan.RouteAround {
		t.Fatalf("the choice of UA802 is %+v, want 2 minutes around and 3 on the ground", offer)
	}
	quiet(t, s, "UA")
	go s.askRoute(ctx, third)
	if asked := answer(t, s, "UA", token, "ground"); asked.Default != "around" {
		t.Errorf("the question about the reroute: %+v", asked)
	}
	for wait := time.Now().Add(10 * time.Second); s.fate.Of(third).ATFM != 3; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the flight after the seat answered ground: %+v", s.fate.Of(third))
		}
	}
	quiet(t, s, "UA")
	go s.askEDCT(ctx, third, s.fate.Of(third))
	if asked := answer(t, s, "UA", token, "accept"); optionKeys(asked) != "accept" {
		t.Errorf("the question about a flight that waits in place of a reroute: %+v", asked)
	}
}

// A reroute in which the wait on the ground is as long as the route: the
// desk flies the route, and counts no flight as routed out by its choice.
// The reroute is for the departures to 1713. UA801 leaves at 1705: 8
// minutes on the ground, and 8 minutes more in the air.
func TestTheDeskFliesTheRouteWhenTheGroundIsAsLong(t *testing.T) {
	s, by := bootFlowWorld(t)
	ctx := context.Background()
	if _, err := s.inject(ctx, nocEvent{Kind: "reroute", Name: "NO_J6", Lat: 35, Lon: -90, RadiusKM: 111.19, Start: 16*60 + 55, Duration: 18}); err != nil {
		t.Fatal(err)
	}
	second := by["UA0801"]
	if offer, ok := s.fate.Offer(s.Manifest, second, 11*60); !ok || offer.Around != 8 || offer.Ground != 8 {
		t.Fatalf("the choice of UA801 is %+v, want 8 and 8", offer)
	}
	s.askRoute(ctx, second)
	if a := s.fate.Of(second); a.Route != 8 || a.ATFM != 0 {
		t.Errorf("UA801 has %+v, want the route", a)
	}
	for _, ev := range s.Airline.Tape("UA") {
		if ev.Kind == "action" && strings.Contains(ev.Text, "flow desk:") {
			t.Errorf("the desk says that it did something: %q", ev.Text)
		}
	}
	call := flowAPI(s)
	if _, flow := call("GET", "/carrier/UA/flow", "", nil); num(flow["routed_out"]) != 0 {
		t.Errorf("the desk counts %v flights routed out", flow["routed_out"])
	}
}

// A machine does what a flow desk did on another machine of the world.
func TestAMachineDoesWhatAFlowDeskDidOnAnother(t *testing.T) {
	s, by := bootFlowWorld(t)
	ctx := context.Background()
	if _, err := s.inject(ctx, nocEvent{Kind: "weather", Airport: "ORD", Start: 14 * 60, Duration: 120, Factor: 0.5}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.inject(ctx, nocEvent{Kind: "afp", Name: "FCAJX7", Lat: 35, Lon: -90, RadiusKM: 111.19, Start: 14 * 60, Duration: 60, Called: 3}); err != nil {
		t.Fatal(err)
	}
	event := func(kind, number, from string, body any) worldEvent {
		raw, _ := json.Marshal(body)
		return worldEvent{Kind: kind, Carrier: "UA", Number: number, From: from, Pos: 11 * 60, Body: raw}
	}
	// A and B exchange their slots.
	s.eventHandlers[evSubs](ctx, event(evSubs, "0601", "IND", map[string]string{"Number": "0602", "From": "IND"}))
	if a, b := s.fate.Of(by["UA0601"]), s.fate.Of(by["UA0602"]); a.ATFM != 50 || b.ATFM != 20 {
		t.Errorf("after the exchange A waits %d and B %d, want 50 and 20", a.ATFM, b.ATFM)
	}
	call := flowAPI(s)
	if _, flow := call("GET", "/carrier/UA/flow", "", nil); num(flow["subs"]) != 1 || num(flow["saved_seat_min"]) != 2400 {
		t.Errorf("this machine counts %v substitutions and %v seat-minutes for UA, want 1 and 2,400", flow["subs"], flow["saved_seat_min"])
	}
	// C is named for the slot of B, and B is cancelled.
	s.eventHandlers[evHeir](ctx, event(evHeir, "0602", "IND", map[string]string{"Number": "0603", "From": "IND"}))
	b := by["UA0602"]
	s.fate.Update(b, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	s.fate.Release(s.Manifest, b, 11*60)
	if c := s.fate.Of(by["UA0603"]); c.ATFM != 10 {
		t.Errorf("C waits %d in the slot of B, want 10", c.ATFM)
	}
	// The third flight of the airspace flow program is routed out.
	s.eventHandlers[evRoute](ctx, event(evRoute, "0702", "NTH", map[string]string{"Choice": "around"}))
	if a := s.fate.Of(by["UA0702"]); a.Route != 8 || a.ATFM != 0 {
		t.Errorf("the third flight has %+v, want the route", a)
	}
	// An event with a flight that the day does not have, or with no
	// body, changes nothing.
	s.eventHandlers[evSubs](ctx, event(evSubs, "9999", "IND", map[string]string{"Number": "0601", "From": "IND"}))
	s.eventHandlers[evSubs](ctx, event(evSubs, "0601", "IND", map[string]string{"Number": "9999", "From": "IND"}))
	s.eventHandlers[evRoute](ctx, event(evRoute, "9999", "NTH", map[string]string{"Choice": "around"}))
	bad := worldEvent{Kind: evRoute, Carrier: "UA", Number: "0703", From: "NTH", Pos: 11 * 60, Body: []byte("{")}
	s.eventHandlers[evRoute](ctx, bad)
	bad.Kind = evSubs
	s.eventHandlers[evSubs](ctx, bad)
	if a, d := s.fate.Of(by["UA0601"]), s.fate.Of(by["UA0703"]); a.ATFM != 50 || d.Route != 0 {
		t.Errorf("after the events that name nothing A waits %d and the fourth flight has %+v", a.ATFM, d)
	}
}

// The levers of the flow desk say what they need, and the desk of a
// carrier that this world does not have is not found. A seat that cancels
// a flight for its slot can give the reason.
func TestTheLeversOfTheFlowDeskSayWhatTheyNeed(t *testing.T) {
	s, by := bootFlowWorld(t)
	call := flowAPI(s)
	if code, out := call("POST", "/noc/inject", "", map[string]any{"kind": "weather", "airport": "ORD", "start": 14 * 60, "duration": 120, "factor": 0.5}); code != 200 {
		t.Fatalf("the weather: %d %v", code, out)
	}
	if code, out := call("GET", "/carrier/ZZ/flow", "", nil); code != 404 || !strings.Contains(fmt.Sprint(out["error"]), "no carrier ZZ") {
		t.Errorf("the desk of ZZ: %d %v", code, out)
	}
	code, taken := call("POST", "/carrier/UA/take", "", map[string]string{"holder": "a test"})
	token, _ := taken["token"].(string)
	if code != 200 || token == "" {
		t.Fatalf("take: %d %v", code, taken)
	}
	for _, c := range []struct {
		a    airline.Action
		want string
	}{
		{airline.Action{Kind: "subs", Flight: "UA9999", Board: "IND", With: "UA0602", WithBoard: "IND"}, "no departure UA9999 from IND today"},
		{airline.Action{Kind: "moveup", Flight: "UA0601", Board: "IND"}, "with names the other flight"},
		{airline.Action{Kind: "reroute", Flight: "UA0601", Board: "IND", Choice: "over"}, "the answer to a route is around or ground"},
		{airline.Action{Kind: "reroute", Flight: "UA0601", Board: "IND", Choice: " Around "}, "UA601 is in no airspace flow program and no reroute"},
		{airline.Action{Kind: "moveup", Flight: "UA0603", Board: "IND", With: "UA0601", WithBoard: "IND"}, "UA601 has an earlier slot than UA603"},
	} {
		if code, out := call("POST", "/carrier/UA/act", token, c.a); code == 200 || !strings.Contains(fmt.Sprint(out["error"]), c.want) {
			t.Errorf("the lever %+v: %d %v, want %q", c.a, code, out, c.want)
		}
	}
	if a := s.fate.Of(by["UA0603"]); a.Cancelled {
		t.Error("a cancellation with a slot that cannot be given was made")
	}
	code, act := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "moveup", Flight: "UA0601", Board: "IND", With: "UA0602", WithBoard: "IND", Reason: "a crew is short"})
	if code != 200 {
		t.Fatalf("the cancellation with a reason: %d %v", code, act)
	}
	if a := s.fate.Of(by["UA0601"]); !a.Cancelled || a.Reason != "a crew is short" {
		t.Errorf("A after the lever: %+v", a)
	}
}

// The rows of the flow desk. A flight that does not wait has no time of
// its own in the program. A flight in 2 initiatives has the longer wait,
// and the row of the other initiative says that it does not bind: AA501
// waits 10 minutes in the ground delay program and 4 for 100 miles in
// trail.
func TestTheRowsOfTheFlowDeskThroughTheServer(t *testing.T) {
	s, by := bootFlowWorld(t)
	call := flowAPI(s)
	for _, ev := range []map[string]any{
		{"kind": "weather", "airport": "ORD", "start": 14 * 60, "duration": 120, "factor": 0.5},
		{"kind": "mit", "airport": "ORD", "miles": 100, "start": 14 * 60, "duration": 60},
	} {
		if code, out := call("POST", "/noc/inject", "", ev); code != 200 {
			t.Fatalf("the event %v: %d %v", ev, code, out)
		}
	}
	_, flow := call("GET", "/carrier/AA/flow", "", nil)
	_, rows := rowsOf(t, flow, "gdp")
	if r := rows["AA0500"]; r == nil || num(r["wait_min"]) != 0 || r["edct"] != nil || r["cta"] != nil || r["binding"] != nil {
		t.Errorf("the flight that does not wait has the row %v", r)
	}
	out, _ := s.fate.TaxiTimes("IND")
	if r := rows["AA0501"]; r == nil || num(r["wait_min"]) != 10 || r["binding"] != true || r["cta"] != "1420" || r["edct"] != hhmm(by["AA0501"].DepMin+10+out) {
		t.Errorf("AA501 in the program has the row %v", r)
	}
	_, rows = rowsOf(t, flow, "mit")
	if r := rows["AA0501"]; r == nil || num(r["wait_min"]) != 4 || r["binding"] != nil || r["cta"] != "1414" || r["subs"] != nil {
		t.Errorf("AA501 in the restriction has the row %v", r)
	}
	// The board has no time of a program for a flight that is in none,
	// and none for a flight that is cancelled.
	b := by["UA0602"]
	s.fate.Update(b, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	_, state := call("GET", "/carrier/UA/state", "", nil)
	seen := 0
	for _, f := range state["flights"].([]any) {
		fm := f.(map[string]any)
		switch fm["flight"] {
		case "UA0800":
			seen++
			if fm["edct"] != nil || fm["cta"] != nil || fm["program"] != nil || num(fm["slot_min"]) != 0 {
				t.Errorf("the board has UA800, which is in no program, as %v", fm)
			}
		case "UA0602":
			seen++
			if fm["edct"] != nil || fm["cta"] != nil || fm["program"] != nil || num(fm["slot_min"]) != 0 {
				t.Errorf("the board has UA602, which is cancelled, as %v", fm)
			}
		case "UA0603":
			seen++
			if fm["edct"] == nil || fm["cta"] != "1540" || fm["program"] != "gdp" || num(fm["slot_min"]) != 50 {
				t.Errorf("the board has UA603 as %v", fm)
			}
		}
	}
	if seen != 3 {
		t.Errorf("the board has %d of the 3 flights", seen)
	}
	// The desk counts the flights that fly: B is cancelled, and its 40
	// minutes are not UA's.
	_, flow = call("GET", "/carrier/UA/flow", "", nil)
	prog, rows := rowsOf(t, flow, "gdp")
	if r := rows["UA0602"]; r == nil || r["cancelled"] != true || num(prog["mine"]) != 3 || num(prog["mine_min"]) != 140 {
		t.Errorf("with B cancelled the program counts %v flights and %v minutes for UA, and B is %v", prog["mine"], prog["mine_min"], r)
	}
	// The rule's exchange for C is in its row of the program, and not in
	// its row of the restriction: the slots of a flow are no carrier's.
	if sub, _ := rows["UA0603"]["subs"].(map[string]any); sub == nil || sub["with"] != "UA0604" || num(sub["saves_seat_min"]) != 6500 {
		t.Errorf("the exchange that the rule finds for C is %v", rows["UA0603"]["subs"])
	}
	_, rows = rowsOf(t, flow, "mit")
	if r := rows["UA0603"]; r == nil || r["subs"] != nil || num(r["wait_min"]) != 21 {
		t.Errorf("C in the restriction has the row %v", r)
	}
}

// A ground stop that somebody adds at O'Hare from 1320 to 1340 holds the
// departures of its scope. UA602 and UA603 are due off their gates at
// Indianapolis at 1325 and 1335, 154 miles away. They leave from 1340, 1
// each 10 minutes: each waits 15 minutes. A stop has no controlled time
// at the airport.
func TestAGroundStopWithAScopeThroughTheServer(t *testing.T) {
	for _, c := range []struct {
		scope map[string]any
		want  string
		held  bool
	}{
		{map[string]any{}, "all departures of the contiguous United States", true},
		{map[string]any{"distance_nm": 200}, "departures within 200 NM", true},
		{map[string]any{"centres": []string{"zid"}}, "departures of ZID", true},
		{map[string]any{"exempt": []string{"den"}}, "all departures of the contiguous United States but for DEN", true},
		{map[string]any{"distance_nm": 100}, "", false},
	} {
		s, _ := bootFlowWorld(t)
		call := flowAPI(s)
		ev := map[string]any{"kind": "groundstop", "airport": "ORD", "start": 13*60 + 20, "duration": 20, "wx": "thunderstorm"}
		for k, v := range c.scope {
			ev[k] = v
		}
		if code, out := call("POST", "/noc/inject", "", ev); code != 200 {
			t.Fatalf("the stop %v: %d %v", c.scope, code, out)
		}
		_, flow := call("GET", "/carrier/UA/flow", "", nil)
		if !c.held {
			if progs, _ := flow["programs"].([]any); len(progs) != 0 {
				t.Errorf("a stop for the departures within 100 miles holds %v", progs)
			}
			continue
		}
		prog, rows := rowsOf(t, flow, "gs")
		if prog["scope"] != c.want || prog["airport"] != "ORD" || prog["wx"] != "thunderstorm" || num(prog["mine"]) != 2 || num(prog["mine_min"]) != 30 {
			t.Errorf("the stop with the scope %v is %v, want the scope %q and 2 flights for 30 minutes", c.scope, prog, c.want)
		}
		if r := rows["UA0602"]; r == nil || num(r["wait_min"]) != 15 || r["cta"] != nil || r["edct"] == nil || r["subs"] != nil || r["route"] != nil {
			t.Errorf("the row of UA602 in the stop is %v", r)
		}
	}
}

// The rows of a required reroute and of an airspace flow program as the
// day goes on. The reroute is for the departures from 1655 to 1715: 3
// flights of UA fly 8 minutes more each.
func TestTheRowsOfARouteThroughTheServer(t *testing.T) {
	s, by := bootFlowWorld(t)
	call := flowAPI(s)
	if code, out := call("POST", "/noc/inject", "", map[string]any{"kind": "reroute", "name": "no_j6", "lat": 35, "lon": -90, "radius_km": 111.19, "start": 16*60 + 55, "duration": 20}); code != 200 {
		t.Fatalf("the reroute: %d %v", code, out)
	}
	said := false
	for _, ev := range s.Airline.Tape("UA") {
		said = said || (ev.Kind == "incident" && ev.Text == "ADVZY 001 required reroute NO_J6, departures 1655 to 1715: 3 of your flights, 24 minutes")
	}
	if !said {
		t.Errorf("the tape does not have the reroute with its 24 minutes: %+v", s.Airline.Tape("UA"))
	}
	_, flow := call("GET", "/carrier/UA/flow", "", nil)
	prog, rows := rowsOf(t, flow, "reroute")
	if num(prog["mine"]) != 3 || num(prog["mine_min"]) != 24 {
		t.Errorf("the reroute counts %v flights and %v minutes for UA", prog["mine"], prog["mine_min"])
	}
	if route, _ := rows["UA0802"]["route"].(map[string]any); route == nil || num(route["around_min"]) != 8 || num(route["ground_min"]) != 5 || route["now"] != "around" || num(rows["UA0802"]["route_min"]) != 8 {
		t.Errorf("the row of UA802 is %v", rows["UA0802"])
	}
	code, taken := call("POST", "/carrier/UA/take", "", map[string]string{"holder": "a test"})
	token, _ := taken["token"].(string)
	if code != 200 || token == "" {
		t.Fatalf("take: %d %v", code, taken)
	}
	if code, act := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "reroute", Flight: "UA0802", Board: "NTH", Choice: "ground"}); code != 200 {
		t.Fatalf("the answer: %d %v", code, act)
	}
	_, flow = call("GET", "/carrier/UA/flow", "", nil)
	prog, rows = rowsOf(t, flow, "reroute")
	r := rows["UA0802"]
	if route, _ := r["route"].(map[string]any); route == nil || route["now"] != "ground" || num(r["wait_min"]) != 5 || r["cta"] != nil || r["edct"] == nil || num(prog["mine_min"]) != 21 {
		t.Errorf("after the answer the row of UA802 is %v, and UA has %v minutes", r, prog["mine_min"])
	}

	// An airspace flow program with 3 an hour from 1400: the 4 flights of
	// UA wait 0, 15, 30 and 45 minutes. At 1410 the first 2 have left: a
	// flight that has left has no choice of a route, and the desk counts
	// its wait still. The fourth flight is cancelled: it has no choice,
	// and its 45 minutes are not counted.
	if code, out := call("POST", "/noc/inject", "", map[string]any{"kind": "afp", "name": "fcajx7", "lat": 35, "lon": -90, "radius_km": 111.19, "start": 14 * 60, "duration": 60, "called": 3}); code != 200 {
		t.Fatalf("the program: %d %v", code, out)
	}
	s.clock.Sync(time.Now(), 14*60+10, 0)
	s.fate.Update(by["UA0703"], func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	_, flow = call("GET", "/carrier/UA/flow", "", nil)
	prog, rows = rowsOf(t, flow, "afp")
	if num(prog["mine"]) != 2 || num(prog["mine_min"]) != 45 {
		t.Errorf("at 1410 the program counts %v flights and %v minutes for UA, want 2 and 45", prog["mine"], prog["mine_min"])
	}
	if r := rows["UA0701"]; r == nil || r["left"] != true || num(r["wait_min"]) != 15 || r["route"] != nil {
		t.Errorf("the row of the flight that has left is %v", r)
	}
	if r := rows["UA0702"]; r == nil || r["left"] != nil || r["route"] == nil {
		t.Errorf("the row of the third flight is %v", r)
	}
	if r := rows["UA0703"]; r == nil || r["cancelled"] != true || r["route"] != nil {
		t.Errorf("the row of the flight that is cancelled is %v", r)
	}
}

// A carrier hears the better time of a flight in a program when it has
// heard the first: from 2 hours before the flight leaves its gate. No
// message of the Network Manager goes to a flight of a program.
//
// UA cancels B, which has the slot at 1520. C takes it and waits 30
// minutes, and D takes the slot at 1540 and waits 10. C is due off its
// gate at 1335, and D at 1415.
func TestACarrierHearsTheBetterTimeOfAFlightInAProgram(t *testing.T) {
	onFile := func(s *Sim, f world.Flight) string {
		slot, _, _, _ := s.Tenants[f.Carrier].DayNotes(f, s.BookingDate)
		return slot
	}
	cancel := func(s *Sim, f world.Flight, pos int) {
		s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
		s.slotsImproved(context.Background(), s.fate.Release(s.Manifest, f, pos), flightNo(f)+" was cancelled", pos)
	}
	said := func(s *Sim, code, text string) bool {
		for _, ev := range s.Airline.Tape(code) {
			if ev.Kind == "incident" && ev.Text == text {
				return true
			}
		}
		return false
	}
	// At 1100 neither has heard its time, and neither hears the better one.
	s, by := bootFlowWorld(t)
	ctx := context.Background()
	if _, err := s.inject(ctx, nocEvent{Kind: "weather", Airport: "ORD", Start: 14 * 60, Duration: 120, Factor: 0.5}); err != nil {
		t.Fatal(err)
	}
	out, _ := s.fate.TaxiTimes("IND")
	sent := s.ANSP.seq.Load()
	cancel(s, by["UA0602"], 11*60)
	c, d := by["UA0603"], by["UA0604"]
	if a, b := s.fate.Of(c), s.fate.Of(d); a.ATFM != 30 || b.ATFM != 10 {
		t.Fatalf("after the cancellation C waits %d and D %d, want 30 and 10", a.ATFM, b.ATFM)
	}
	if got := onFile(s, c) + onFile(s, d); got != "" {
		t.Errorf("at 1100 operations have %q on file", got)
	}
	if want := fmt.Sprintf("UA603 IND-ORD: slot improved, EDCT %s (+30, was +50): UA602 was cancelled", hhmm(c.DepMin+30+out)); !said(s, "UA", want) {
		t.Errorf("the tape does not say %q: %+v", want, s.Airline.Tape("UA"))
	}
	if got := s.ANSP.seq.Load(); got != sent {
		t.Errorf("%d messages went out for the better times of flights in a program", got-sent)
	}

	// At 1200 C has heard its time, and hears the better one. D has not.
	// The weather is known at 1200: the world tells each carrier at once
	// of its flights that are less than 2 hours from their gates, 3 of UA
	// and 4 of AA.
	s, by = bootFlowWorld(t)
	s.clock.Sync(time.Now(), 12*60, 0)
	if _, err := s.inject(ctx, nocEvent{Kind: "weather", Airport: "ORD", Start: 14 * 60, Duration: 120, Factor: 0.5}); err != nil {
		t.Fatal(err)
	}
	heard := func(code string) int {
		n := 0
		for _, ev := range s.Airline.Tape(code) {
			if ev.Kind == "incident" && strings.Contains(ev.Text, " has an EDCT: ") {
				n++
			}
		}
		return n
	}
	for wait := time.Now().Add(15 * time.Second); heard("UA") != 3 || heard("AA") != 4; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("UA heard %d times and AA %d, want 3 and 4", heard("UA"), heard("AA"))
		}
	}
	c, d = by["UA0603"], by["UA0604"]
	s.control(c, s.fate.Of(c))
	if got := onFile(s, c); !strings.Contains(got, "(+50)") {
		t.Fatalf("before the cancellation operations have %q on file for C", got)
	}
	sent = s.ANSP.seq.Load()
	cancel(s, by["UA0602"], 12*60)
	if got := onFile(s, c); !strings.Contains(got, "(+30)") || !strings.Contains(got, "CTA 1520") {
		t.Errorf("after the cancellation operations have %q on file for C, want 30 minutes and the slot at 1520", got)
	}
	if got := onFile(s, d); got != "" {
		t.Errorf("operations have %q on file for D, which is due off its gate at 1415", got)
	}
	// AA cancels AA501, which has the slot at 1420. AA502 is due at 1420
	// and takes it: it waits no minute, and no program holds it. Its time
	// is taken off the file, and no message says that a slot is lifted.
	e := by["AA0502"]
	s.control(e, s.fate.Of(e))
	if got := onFile(s, e); !strings.Contains(got, "(+20)") {
		t.Fatalf("before the cancellation operations have %q on file for AA502", got)
	}
	cancel(s, by["AA0501"], 12*60)
	if a := s.fate.Of(e); a.ATFM != 0 || a.Program != "" {
		t.Fatalf("after the cancellation AA502 has %+v, want no wait", a)
	}
	if got := onFile(s, e); got != "" {
		t.Errorf("operations have %q on file for AA502, which no program holds", got)
	}
	if want := "AA502 IND-ORD: slot lifted, was +20: AA501 was cancelled"; !said(s, "AA", want) {
		t.Errorf("the tape does not say %q: %+v", want, s.Airline.Tape("AA"))
	}
	if got := s.ANSP.seq.Load(); got != sent {
		t.Errorf("%d messages of the Network Manager went to flights of a program", got-sent)
	}
}

// A flight that is put back takes a slot of its program again, and its
// carrier hears the time when the flight is less than 2 hours from its
// gate. D is cancelled at 1100 and put back at 1230: it has the slot at
// 1630 again, 60 minutes late, and no slot message of the Network Manager.
func TestAFlightThatIsPutBackHearsItsTimeInAProgram(t *testing.T) {
	s, by := bootFlowWorld(t)
	ctx := context.Background()
	if _, err := s.inject(ctx, nocEvent{Kind: "weather", Airport: "ORD", Start: 14 * 60, Duration: 120, Factor: 0.5}); err != nil {
		t.Fatal(err)
	}
	w := seatWorld{s}
	d := by["UA0604"]
	if _, err := w.Act(ctx, "UA", airline.Action{Kind: "cancel", Flight: "UA0604", Board: "IND"}); err != nil {
		t.Fatal(err)
	}
	s.clock.Sync(time.Now(), 12*60+30, 0)
	sams := s.ANSP.SlotsIssued()
	res, err := w.Act(ctx, "UA", airline.Action{Kind: "reinstate", Flight: "UA0604", Board: "IND"})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := s.fate.TaxiTimes("IND")
	name := fmt.Sprintf("KORDA%02dA", s.BookingDate.Day())
	if want := fmt.Sprintf(", a slot with EDCT %s in the ground delay program %s", hhmm(d.DepMin+60+out), name); !strings.Contains(res, want) {
		t.Errorf("the lever's answer is %q, want it to say %q", res, want)
	}
	if a := s.fate.Of(d); a.Cancelled || a.ATFM != 60 || a.Program != dayplan.KindGDP {
		t.Errorf("D put back has %+v", a)
	}
	if slot, _, _, _ := s.Tenants["UA"].DayNotes(d, s.BookingDate); !strings.Contains(slot, "(+60)") || !strings.Contains(slot, "CTA 1630") {
		t.Errorf("operations have %q on file for D", slot)
	}
	if got := s.ANSP.SlotsIssued(); got != sams {
		t.Errorf("the Network Manager sent %d slots to a flight of a program", got-sams)
	}
}

// A carrier hears the time of a flight 2 hours before the flight leaves
// its gate. When a program is issued, a flight that is nearer to its gate
// than that hears at once. The weather is known at 1200: A, B and C are
// due off their gates at 1315, 1325 and 1335, and D at 1415. C is
// cancelled, and hears nothing. Miles-in-trail that are added then hold
// A for less than the program does, and A is not told again.
func TestACarrierHearsAtOnceOfAFlightThatIsNearItsGate(t *testing.T) {
	s, by := bootFlowWorld(t)
	ctx := context.Background()
	s.clock.Sync(time.Now(), 12*60, 0)
	c := by["UA0603"]
	s.fate.Update(c, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	if _, err := s.inject(ctx, nocEvent{Kind: "weather", Airport: "ORD", Start: 14 * 60, Duration: 120, Factor: 0.5}); err != nil {
		t.Fatal(err)
	}
	onFile := func(f world.Flight) string {
		slot, _, _, _ := s.Tenants[f.Carrier].DayNotes(f, s.BookingDate)
		return slot
	}
	told := func(text string) int {
		n := 0
		for _, ev := range s.Airline.Tape("UA") {
			if ev.Kind == "incident" && strings.Contains(ev.Text, text) {
				n++
			}
		}
		return n
	}
	a, b, d := by["UA0601"], by["UA0602"], by["UA0604"]
	for wait := time.Now().Add(15 * time.Second); told("UA601 IND-ORD has an EDCT") == 0 || told("UA602 IND-ORD has an EDCT") == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("UA did not hear the times of A and B: %+v", s.Airline.Tape("UA"))
		}
	}
	if got := onFile(a); !strings.Contains(got, "(+30)") || !strings.Contains(got, "CTA 1500") {
		t.Errorf("operations have %q on file for A", got)
	}
	if got := onFile(b); !strings.Contains(got, "(+40)") {
		t.Errorf("operations have %q on file for B", got)
	}
	if got := onFile(c) + onFile(d); got != "" || told("UA603 IND-ORD has an EDCT")+told("UA604 IND-ORD has an EDCT") != 0 {
		t.Errorf("operations have %q on file for C and D, and UA heard of them %d times", got, told("UA603")+told("UA604"))
	}
	// 100 miles in trail hold A for 13 minutes, and the program for 30.
	if _, err := s.inject(ctx, nocEvent{Kind: "mit", Airport: "ORD", Miles: 100, Start: 14 * 60, Duration: 60}); err != nil {
		t.Fatal(err)
	}
	// A required reroute for the departures from 1655 to 1715 is added at
	// 1500. UA800 is due off its gate at 1700 and is asked at once, and
	// UA801, which is due at 1705, is not.
	s.clock.Sync(time.Now(), 15*60, 0)
	if _, err := s.inject(ctx, nocEvent{Kind: "reroute", Name: "NO_J6", Lat: 35, Lon: -90, RadiusKM: 111.19, Start: 16*60 + 55, Duration: 20}); err != nil {
		t.Fatal(err)
	}
	for wait := time.Now().Add(15 * time.Second); told("UA800 NTH-STH is in the required reroute NO_J6") == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("UA was not asked about the route of UA800: %+v", s.Airline.Tape("UA"))
		}
	}
	time.Sleep(200 * time.Millisecond)
	if n := told("UA801 NTH-STH is in the required reroute"); n != 0 {
		t.Errorf("UA was asked about UA801 %d times", n)
	}
	if n := told("UA601 IND-ORD has an EDCT"); n != 1 {
		t.Errorf("UA heard the time of A %d times, want 1", n)
	}
}
