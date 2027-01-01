package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/pricing"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/workforce"
)

// The world gives the audit its clock and its file. A world with a state
// file keeps the records in a file beside it, and the world that starts
// again from that file goes on with the chain. The day of a record is the
// world's day and its minute the clock's. The closed days that a world
// keeps are its option: 2 when the option says nothing, and none when it
// is below 0.
func TestTheWorldGivesTheAuditItsClockAndItsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	world := func(keep int) *Sim {
		s := &Sim{clock: &simClock{}, Airline: airline.New(time.Minute), log: quiet, econ: &economy{}}
		s.clock.Sync(time.Now(), 10*60+15, 0)
		s.econ.day.Store(6)
		s.initAudit(Options{StateFile: path, KeepDays: keep})
		return s
	}
	s := world(0)
	if _, _, err := s.Airline.Take("UA", "Avery"); err != nil {
		t.Fatal(err)
	}
	recs, _, _ := s.Airline.Audit.Find(airline.AuditFilter{})
	if len(recs) != 1 || recs[0].Day != 6 || recs[0].Minute != 615 || recs[0].Seq != 1 {
		t.Fatalf("the record of a seat taken at 1015 on day 6: %+v", recs)
	}
	if got := s.Airline.Audit.Path(); got != path+".audit" || s.Airline.Audit.KeepDays != 2 || DefaultKeepDays != 2 {
		t.Errorf("the audit's file is %q and it keeps %d closed days, want %q and 2", got, s.Airline.Audit.KeepDays, path+".audit")
	}
	s.Airline.Audit.Close()
	// The world that starts again goes on with the chain.
	again := world(5)
	again.econ.day.Store(7)
	if _, _, err := again.Airline.Take("DL", "Sam"); err != nil {
		t.Fatal(err)
	}
	next, _, _ := again.Airline.Audit.Find(airline.AuditFilter{Carrier: "DL"})
	if len(next) != 1 || next[0].Seq != 2 || next[0].Prev != recs[0].Hash || next[0].Day != 7 || again.Airline.Audit.KeepDays != 5 {
		t.Errorf("the first record after the restart: %+v, and the world keeps %d closed days; want the number 2, after the first record's hash, on day 7, and 5 days", next, again.Airline.Audit.KeepDays)
	}
	again.Airline.Audit.Close()
	b, err := os.ReadFile(path + ".audit")
	if c := airline.VerifyAudit(bytes.NewReader(b)); err != nil || !c.OK || c.Records != 2 {
		t.Errorf("the file after 2 worlds wrote to it: %+v %v", c, err)
	}
	if none := world(-1); none.keepDays() != 0 || none.Airline.Audit.KeepDays != 0 {
		t.Errorf("a world that keeps no closed day keeps %d", none.keepDays())
	}
	// A world with no state file keeps the audit in memory.
	mem := &Sim{clock: &simClock{}, Airline: airline.New(time.Minute), log: quiet}
	mem.initAudit(Options{})
	mem.Airline.Take("UA", "Avery") //nolint:errcheck
	if seq, _, kept := mem.Airline.Audit.Head(); mem.Airline.Audit.Path() != "" || seq != 1 || kept != 1 {
		t.Errorf("a world with no state file: the audit's file is %q, and it has %d records", mem.Airline.Audit.Path(), kept)
	}
}

// The audit of a world that flies, read through the world's own server.
// A holder's levers have the value of their policy before and after: the
// fares' multiplier, the strategy of a scope, the policy for telling
// passengers, and the state of a flight that is cancelled. The autopilot's
// levers are in it too: a fare that a rival's desk files in answer to a
// cut, the counter-offer to a union at 06:00, and the policy that an
// operations centre takes for forecast weather. The records are saved
// beside the world's state, and the operator checks the chain.
func TestTheWorldsAuditHasTheSeatsAndTheAutopilot(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state.json")
	s := bootWorld(t, Options{GDSCount: 1, DecisionWindow: 3 * time.Second, NOCTrials: 16, StateFile: state, NOCAutopilot: true})
	// The day is held at 05:50, so the test reads the same at any hour.
	s.clock.Sync(time.Now(), 350, 0)
	ctx := context.Background()
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	mux.HandleFunc("POST /carrier/{carrier}/node", s.serveNode)
	mux.HandleFunc("POST /carrier/{carrier}/claim", s.serveClaim)
	mux.HandleFunc("POST /carrier/{carrier}/unclaim", s.serveClaim)
	mux.HandleFunc("POST /noc/inject", s.serveInject)
	call := func(method, path, token string, body any) (int, map[string]any) {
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
	last := func(f airline.AuditFilter) airline.AuditRecord {
		t.Helper()
		recs, _, err := s.Airline.Audit.Find(f)
		if err != nil || len(recs) == 0 {
			t.Fatalf("the audit has no record for %+v: %v", f, err)
		}
		return recs[len(recs)-1]
	}
	cc := ""
	for code := range s.Tenants {
		if cc == "" || len(s.Flights[code]) > len(s.Flights[cc]) || (len(s.Flights[code]) == len(s.Flights[cc]) && code < cc) {
			cc = code
		}
	}
	code, taken := call("POST", "/carrier/"+cc+"/take", "", map[string]string{"holder": "Avery"})
	token, _ := taken["token"].(string)
	if code != 200 {
		t.Fatalf("take: %d %v", code, taken)
	}
	if r := last(airline.AuditFilter{Carrier: cc}); r.Act != "seat" || r.What != "take" || r.Day != s.today() || r.Minute != 350 || r.Holder != "Avery" {
		t.Errorf("the record of the seat that was taken at 0550: %+v", r)
	}

	// A flight that leaves 4 hours from now or later, for the lever on a flight.
	var fl = s.Flights[cc][0]
	for _, f := range s.Flights[cc] {
		if f.DepMin >= 350+240 && (fl.DepMin < 350+240 || f.DepMin < fl.DepMin) {
			fl = f
		}
	}
	name, leaves := flightName(fl), hhmm(fl.DepMin+s.fate.Of(fl).DepDelay)
	number := fl.Carrier + strings.TrimLeft(fl.Number, "0")
	// What the carrier has before the levers: its ladder of brands with
	// the step of its basic brand, how it sells, and its fuel hedged.
	ladder := s.ladderFor(cc).String()
	if !strings.Contains(ladder, "BASIC at -0.") || strings.Contains(ladder, "BASIC at -0.30") {
		t.Fatalf("%s begins with the ladder %q: the brand lever of this test does not change it", cc, ladder)
	}
	basic := "BASIC at " + strings.SplitN(strings.SplitN(ladder, "BASIC at ", 2)[1], " ", 2)[0] + " of"
	policy := s.policyOf(cc)
	sells, _ := json.Marshal(policy)
	policy.WebOnly = true
	webOnly, _ := json.Marshal(policy)
	hedged := s.econ.hedgedShare(cc)
	if string(sells) == string(webOnly) || hedged > 0.9 {
		t.Fatalf("%s begins with the policy %s and %.2f of its fuel hedged: the levers of this test change neither", cc, sells, hedged)
	}
	for _, c := range []struct {
		lever         airline.Action
		before, after string
	}{
		{airline.Action{Kind: "fares", Multiplier: 0.9}, "×1.00 over the filing", "×0.90 over the filing"},
		// A market's multiplier is over the carrier's own: 1.1 times 0.9 is 0.99.
		{airline.Action{Kind: "fares", Multiplier: 1.1, From: fl.From, To: fl.To}, fl.From + "-" + fl.To + " ×0.90 over the filing", fl.From + "-" + fl.To + " ×0.99 over the filing"},
		// The share of the change in the cost of fuel that the prices carry.
		{airline.Action{Kind: "fuelfares", Count: 50}, "100 % of the fuel, the rule of the autopilot", "50 % of the fuel"},
		{airline.Action{Kind: "strategy", Protect: ptr(1.2)}, "every flight: as the record sets", "every flight: protection ×1.20"},
		{airline.Action{Kind: "strategy", Overbook: ptr(0.0), Flight: fl.Carrier + fl.Number, Board: fl.From}, number + " from " + fl.From + ": as the record sets", number + " from " + fl.From + ": no overbooking"},
		// A plan takes the place of the 2 strategies that the seat has set.
		{airline.Action{Kind: "plan", Plan: airline.PlanJSON{"name": "mine", "all": map[string]any{"floor": "Q"}}}, "2 strategies", `"mine": 1 strategies`},
		{airline.Action{Kind: "brand", Unit: "BASIC", Step: ptr(-0.3)}, ladder, strings.Replace(ladder, basic, "BASIC at -0.30 of", 1)},
		// The offer of a seat in front: the price and the day change, and
		// the price at check-in and the order stay as they are.
		{airline.Action{Kind: "upgrades", Price: ptr(0.8), Before: ptr(7)}, rm.DefaultUpgrades().String(),
			"a seat in the next cabin for 0.80 of the fare difference from 7 days before departure, for 0.50 of it at check-in, paid first at the airport"},
		{airline.Action{Kind: "oversold", Status: "up"}, "up then down", "up"},
		// A strategy for 1 cabin: business on each flight is overbooked.
		{airline.Action{Kind: "strategy", Class: "c", Overbook: ptr(1.0)}, "every flight, business: as the record sets", "every flight, business: overbooking ×1.00"},
		{airline.Action{Kind: "channel", Choice: "webonly", Count: 1}, string(sells), string(webOnly)},
		{airline.Action{Kind: "hedge", Policy: "swap", Count: 5}, fmt.Sprintf("%.0f %% of the fuel hedged", 100*hedged), fmt.Sprintf("%.0f %% of the fuel hedged", 100*hedged+5)},
		{airline.Action{Kind: "tell", Policy: "nobody"}, "at once", "nobody"},
		{airline.Action{Kind: "deice", Policy: "hold"}, "again", "hold"},
		// What the carrier wants of a recovery plan.
		{airline.Action{Kind: "recovery", Policy: "passengers=2 cancels=0"}, "passengers=1 cost=1 morning=1 cancels=5 auto=off", "passengers=2 cost=1 morning=1 cancels=0 auto=off"},
		{airline.Action{Kind: "reaccommodate", Policy: "own"}, "partners", "own"},
		{airline.Action{Kind: "noshow", Policy: "keep the rest"}, "cancel the rest", "keep the rest"},
		// What the carrier does with a defect: fix each at the gate, and the
		// least work first.
		{airline.Action{Kind: "defects", Policy: "fix", Choice: "short"}, "fix limits, order due", "fix fix, order short"},
		{airline.Action{Kind: "extrafuel", Minutes: 20}, "0 minutes over the rules", "20 minutes over the rules"},
		{airline.Action{Kind: "tanker", Policy: "off"}, "on", "off"},
		{airline.Action{Kind: "cancel", Flight: fl.Carrier + fl.Number, Board: fl.From}, name + " scheduled, leaves " + leaves, name + " cancelled"},
	} {
		if code, out := call("POST", "/carrier/"+cc+"/act", token, c.lever); code != 200 {
			t.Fatalf("the lever %+v: %d %v", c.lever, code, out)
		}
		r := last(airline.AuditFilter{Carrier: cc, Act: "lever"})
		if r.What != c.lever.Kind || r.Before != c.before || r.After != c.after || r.Result == "" || r.Holder != "Avery" || r.Kind != "person" || r.Role != "seat" {
			t.Errorf("the record of the lever %s has the value %q before and %q after, by %s; want %q and %q", c.lever.Kind, r.Before, r.After, r.Holder, c.before, c.after)
		}
		if dept, _ := airline.DepartmentOfAction(c.lever.Kind); r.Department != dept {
			t.Errorf("the record of the lever %s is of the department %q, want %q", c.lever.Kind, r.Department, dept)
		}
	}
	// A lever that the world refuses is a record with the refusal, and no values.
	if code, _ := call("POST", "/carrier/"+cc+"/act", token, airline.Action{Kind: "cancel", Flight: fl.Carrier + fl.Number, Board: fl.From}); code != 409 {
		t.Fatalf("a second cancellation of the flight answered %d", code)
	}
	if r := last(airline.AuditFilter{Carrier: cc, Act: "lever"}); !strings.Contains(r.Refused, "is cancelled and cannot cancel") || r.Before != "" || r.After != "" || r.Result != "" {
		t.Errorf("the record of the lever that the world refused: %+v", r)
	}
	// The levers of the cabins that the world refuses, each with what is
	// wrong, and the desk with the 2 policies as they are now.
	for want, lever := range map[string]airline.Action{
		"price of an upgrade is from 0":   {Kind: "upgrades", Price: ptr(2.0)},
		"sets price, before, check_in":    {Kind: "upgrades"},
		"the first at the airport":        {Kind: "upgrades", First: "nobody"},
		"the oversold lever takes status": {Kind: "oversold", Status: "sideways"},
		"A passenger is now moved up":     {Kind: "oversold"},
		"overflow is of the main cabin":   {Kind: "strategy", Class: "C", Overflow: ptr(0.5)},
		"a cabin is F, C, W or Y":         {Kind: "strategy", Class: "X", Overbook: ptr(1.0)},
	} {
		if code, out := call("POST", "/carrier/"+cc+"/act", token, lever); code != 400 || !strings.Contains(fmt.Sprint(out), want) {
			t.Errorf("the lever %+v answered %d %v; want a refusal with %q", lever, code, out, want)
		}
	}
	if code, out := call("GET", "/carrier/"+cc+"/rm", "", nil); code != 200 || out["oversold"] != "up" {
		t.Errorf("the desk has the policy for an oversold cabin %v (%d), want up", out["oversold"], code)
	} else if up, _ := out["upgrades"].(map[string]any); up == nil || up["default"] != false || !strings.Contains(fmt.Sprint(up["words"]), "0.80 of the fare difference from 7 days") {
		t.Errorf("the desk has the offer %v", out["upgrades"])
	} else if offer, _ := up["offer"].(map[string]any); offer["price"] != 0.8 || offer["days"] != 7.0 || offer["check_in"] != 0.5 || offer["first"] != "paid" {
		t.Errorf("the desk has the offer %v", offer)
	}
	// The seat says where its own node is, and that it has none.
	if code, out := call("POST", "/carrier/"+cc+"/node", token, map[string]string{"url": ""}); code != 200 {
		t.Fatalf("node: %d %v", code, out)
	}
	if r := last(airline.AuditFilter{Carrier: cc, Act: "seat"}); r.What != "node" || r.Holder != "Avery" {
		t.Errorf("the record of the node that the seat named: %+v", r)
	}

	// The autopilot's desks answer a cut: the fare that a rival files is
	// a record of the rival, by the autopilot.
	w := seatWorld{s}
	tick := 0
	file := func() []pricing.Move { tick++; return s.pricingTick(ctx, tick) }
	file()
	answered := false
	for key, by := range s.commerce.seats {
		if len(by) < 2 || answered {
			continue
		}
		p := strings.SplitN(key, "/", 2)
		for cutter := range by {
			if cutter == cc || answered {
				continue
			}
			if _, err := w.Act(ctx, cutter, airline.Action{Kind: "fares", From: p[1], To: p[0], Multiplier: 0.8}); err != nil {
				t.Fatal(err)
			}
			for _, m := range file() {
				if m.Proposal || m.Carrier == cc {
					continue
				}
				answered = true
				// A desk can file in several markets at 1 filing: the
				// record of this move is the last one of its market.
				want := fmt.Sprintf("%s-%s ×%.2f over the filing", m.A, m.B, m.Mult)
				recs, _, _ := s.Airline.Audit.Find(airline.AuditFilter{Carrier: m.Carrier, Kind: "autopilot", Department: "pricing", Limit: 1000})
				var r airline.AuditRecord
				for _, x := range recs {
					if strings.HasPrefix(x.After, m.A+"-"+m.B+" ×") {
						r = x
					}
				}
				if r.Act != "lever" || r.What != "fares" || r.Holder != "autopilot" || r.Role != "" || r.After != want || r.Result != m.Why || !strings.HasPrefix(r.Before, m.A+"-"+m.B+" ×") {
					t.Errorf("the record of the fare that %s's desk filed in %s-%s: %+v, want the value %q after it and the result %q", m.Carrier, m.A, m.B, r, want, m.Why)
				}
			}
			w.Act(ctx, cutter, airline.Action{Kind: "fares", From: p[0], To: p[1], Multiplier: 1}) //nolint:errcheck
			file()
		}
	}
	if !answered {
		t.Error("no desk of the autopilot answered a cut of a fifth in any market with 2 carriers")
	}

	// The unions' morning: the autopilot counters each open proposal of a
	// carrier whose labour relations nobody runs.
	open := map[string]int{}
	for carrier := range s.Tenants {
		for _, u := range []workforce.Unit{workforce.Pilots, workforce.FlightAttendants, workforce.Ground} {
			if c, ok := s.Workforce.Contract(carrier, u); ok && c.Proposal != 0 {
				open[carrier]++
			}
		}
	}
	s.labourTick(ctx, 359, 360)
	asked := 0
	for carrier, n := range open {
		asked += n
		recs, matched, _ := s.Airline.Audit.Find(airline.AuditFilter{Carrier: carrier, Department: "labour", Kind: "autopilot"})
		if matched != n || recs[0].What != "respond" || recs[0].Act != "lever" || recs[0].Result == "" || !strings.Contains(string(recs[0].Detail), `"choice":"counter"`) {
			t.Errorf("%s had %d open proposals and the audit has %d answers of the autopilot: %+v", carrier, n, matched, recs)
		}
	}
	if asked == 0 {
		t.Error("no union of the small world has an open proposal: the autopilot's answer is not tested")
	}

	// Forecast weather at the hub of a carrier that nobody holds: its
	// operations centre projects it and takes the cheapest policy.
	other := ""
	for carrier := range s.Tenants {
		if carrier != cc && (other == "" || len(s.Flights[carrier]) > len(s.Flights[other]) || (len(s.Flights[carrier]) == len(s.Flights[other]) && carrier < other)) {
			other = carrier
		}
	}
	hub := s.carriers[other].Hub
	if code, out := call("POST", "/noc/inject", "", map[string]any{"kind": "weather", "airport": hub, "start": 600, "duration": 300, "factor": 0.4}); code != 200 {
		t.Fatalf("inject: %d %v", code, out)
	}
	cells, _, _ := s.fate.Picture()
	storm := cells[len(cells)-1]
	if s.arrivalsUnder(other, storm) == 0 {
		t.Fatalf("%s has no arrivals at %s in the storm", other, hub)
	}
	s.nocDecide(ctx, other, storm)
	if r := last(airline.AuditFilter{Carrier: other, Department: "noc"}); r.Kind != "autopilot" || r.Act != "lever" || r.What != "noc" || r.Result == "" ||
		!strings.Contains(string(r.Detail), `"weather":"`+storm.Name+`"`) || !strings.Contains(string(r.Detail), `"policy":"`) {
		t.Errorf("the record of the policy that %s's operations centre took: %+v", other, r)
	}

	// The records are in a file beside the state, and the operator checks
	// the chain through the world's server.
	seq, head, _ := s.Airline.Audit.Head()
	b, err := os.ReadFile(state + ".audit")
	if c := airline.VerifyAudit(bytes.NewReader(b)); err != nil || !c.OK || int64(c.Records) != seq || c.Head != head {
		t.Errorf("the audit's file beside the state: %+v %v, want %d records that hold", c, err, seq)
	}
	req := httptest.NewRequest("GET", "/audit/check.json", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("the check of the chain with no key answered %d, want 403", rec.Code)
	}
	req.Header.Set(secretHeader, s.linkSecret)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var check airline.AuditCheck
	if json.Unmarshal(rec.Body.Bytes(), &check) != nil || !check.OK || int64(check.Records) != seq {
		t.Errorf("the check of the chain with the operator's key: %d %s", rec.Code, rec.Body.String())
	}
	// The seat claims the carrier for a node of its own, and gives it back
	// to the world: each is a record of the seat's holder.
	for _, c := range []struct{ what, before, after string }{{"claim", "the world", "the holder's own node"}, {"unclaim", "the holder's own node", "the world"}} {
		if code, out := call("POST", "/carrier/"+cc+"/"+c.what, token, nil); code != 200 {
			t.Fatalf("%s: %d %v", c.what, code, out)
		}
		if r := last(airline.AuditFilter{Carrier: cc, Act: "seat"}); r.What != c.what || r.Before != c.before || r.After != c.after || r.Holder != "Avery" || r.Refused != "" {
			t.Errorf("the record of the %s: %+v", c.what, r)
		}
	}
	// The route of the carrier gives its holder's levers: the 21 that the
	// world took and the 8 that it refused.
	code, out := call("GET", "/carrier/"+cc+"/audit?act=lever&kind=person", "", nil)
	if recs, _ := out["records"].([]any); code != 200 || len(recs) != 29 || out["matched"] != 29.0 || out["saved"] != true {
		t.Errorf("GET /carrier/%s/audit?act=lever&kind=person: %d, %v records, saved %v; want 29", cc, code, out["matched"], out["saved"])
	}
	// The 2 levers of the dispatch desk, through the same server: the
	// policy that they set, the release of a flight on the board, and the
	// desk in the operations centre's view.
	dispatchThroughTheServer(t, s, cc, call)
	// The bridge of the carrier's money, through the same server.
	financeThroughTheServer(t, s, cc, call)
	// The fuel part of the carrier's prices, through the same server.
	fuelFaresThroughTheServer(t, s, cc, token, call)
}

// financeThroughTheServer reads a carrier's money through the world's own
// server: the finance view has the bridge, and the bridge has the revenue
// and the cost of the carrier's state.
func financeThroughTheServer(t *testing.T, s *Sim, cc string, call func(method, path, token string, body any) (int, map[string]any)) {
	t.Helper()
	code, out := call("GET", "/carrier/"+cc+"/finance", "", nil)
	b, _ := out["bridge"].(map[string]any)
	if code != 200 || b == nil {
		t.Fatalf("GET /carrier/%s/finance: %d, and the bridge is %v", cc, code, out["bridge"])
	}
	if b["of"] != "the day so far" || b["kind"] != kindWords(equipment.ModelOf(cc)) || b["note"] == "" || len(b["left_out"].([]any)) != len(bridgeLeftOut) {
		t.Errorf("the bridge of %s through the server: of %v, kind %v, %v things left out", cc, b["of"], b["kind"], b["left_out"])
	}
	miles, _ := b["seat_miles"].(float64)
	if miles <= 0 {
		// No flight of the carrier has left at this minute of the test's
		// day: the bridge says so and has no line.
		if lines, _ := b["cost"].([]any); len(lines) != 0 {
			t.Errorf("the bridge of %s has no seat-mile and %d lines of cost", cc, len(lines))
		}
		return
	}
	_, state := call("GET", "/carrier/"+cc+"/state", "", nil)
	score, _ := state["score"].(map[string]any)
	costs, _ := score["costs"].(map[string]any)
	num := func(v any) float64 { f, _ := v.(float64); return f }
	contra := num(costs["refunds"]) + num(costs[costMiles])
	for side, total := range map[string]float64{"revenue": num(score["revenue"]) - contra, "cost": num(score["cost"]) - contra} {
		lines, _ := b[side].([]any)
		found := false
		for _, l := range lines {
			if m, _ := l.(map[string]any); m["line"] == side {
				found = true
				// The day goes on between the 2 reads, so the figures are
				// held within a tenth of a cent.
				if got, want := num(m["cents_a_seat_mile"]), total/miles; math.Abs(got-want) > 0.1 {
					t.Errorf("the bridge of %s has %.3f cents of %s for a seat-mile, and its state %.3f", cc, got, side, want)
				}
			}
		}
		if !found {
			t.Errorf("the bridge of %s through the server has no line %q: %v", cc, side, lines)
		}
	}
}

func ptr[T any](v T) *T { return &v }
