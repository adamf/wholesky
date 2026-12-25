package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The flow desk through the tools, to the world: the flow tool asks for
// the carrier's flights in the programs of the command centre, the 3
// levers go through act with the fields that each needs, and inject
// carries the fields of an initiative.
func TestTheToolsOfTheFlowDesk(t *testing.T) {
	var asked []string
	var sent map[string]any
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		sent = nil
		if r.Method == "POST" {
			json.NewDecoder(r.Body).Decode(&sent) //nolint:errcheck
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/flow") {
			w.Write([]byte(`{"carrier":"UA","pos":660,"programs":[{"name":"KORDA26A","kind":"gdp","airport":"ORD","rates":[3,3,6],"mine":4,"mine_min":180,
				"rows":[{"flight":"UA0604","from":"IND","to":"ORD","std":"1415","edct":"1526","cta":"1630","wait_min":60,"seats":250,"booked":201,
				"subs":{"with":"UA0603","with_board":"IND","wait_min":10,"with_wait_min":100,"saves_seat_min":6500}}]}],"subs":0}`)) //nolint:errcheck
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"ok": "done"}) //nolint:errcheck
	}))
	defer world.Close()
	tools, sess, ctx := listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "UA", token: "tok"})
	answer := ""
	call := func(tool string, args map[string]any) {
		t.Helper()
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", tool, err, res)
		}
		answer = ""
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				answer += tc.Text
			}
		}
	}
	call("flow", map[string]any{})
	if asked[0] != "GET /carrier/UA/flow" {
		t.Errorf("the world was asked %v", asked)
	}
	// The answer has the row as the world gave it.
	for _, want := range []string{`"edct":"1526"`, `"cta":"1630"`, `"wait_min":60`, `"saves_seat_min":6500`, `"with":"UA0603"`, `"rates":[3,3,6]`} {
		if !strings.Contains(strings.Join(strings.Fields(answer), ""), want) {
			t.Errorf("the answer of flow does not have %s: %s", want, answer)
		}
	}
	// The 3 levers of the desk.
	call("act", map[string]any{"kind": "subs", "flight": "UA0604", "board": "IND", "with": "UA0603", "with_board": "IND"})
	if want := map[string]any{"kind": "subs", "flight": "UA0604", "board": "IND", "with": "UA0603", "with_board": "IND"}; !reflect.DeepEqual(sent, want) || asked[1] != "POST /carrier/UA/act" {
		t.Errorf("the exchange was sent as %v to %s, want %v", sent, asked[1], want)
	}
	call("act", map[string]any{"kind": "moveup", "flight": "UA0602", "board": "IND", "with": "UA0603", "with_board": "IND", "reason": "the crew of UA603 is near its limit"})
	if want := map[string]any{"kind": "moveup", "flight": "UA0602", "board": "IND", "with": "UA0603", "with_board": "IND", "reason": "the crew of UA603 is near its limit"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the cancellation with a flight named was sent as %v, want %v", sent, want)
	}
	call("act", map[string]any{"kind": "reroute", "flight": "UA0702", "board": "NTH", "choice": "around"})
	if want := map[string]any{"kind": "reroute", "flight": "UA0702", "board": "NTH", "choice": "around"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the answer to a route was sent as %v, want %v", sent, want)
	}
	// A model can be the traffic manager: each field of an initiative goes
	// to the world.
	call("inject", map[string]any{"kind": "gdp", "airport": "ORD", "in": 90, "duration": 240, "called": 40, "distance_nm": 1200, "airports": []string{"YYZ"}, "exempt": []string{"IND"}, "wx": "snow"})
	if want := map[string]any{"kind": "gdp", "airport": "ORD", "in": 90.0, "duration": 240.0, "called": 40.0, "distance_nm": 1200.0, "airports": []any{"YYZ"}, "exempt": []any{"IND"}, "wx": "snow"}; !reflect.DeepEqual(sent, want) || asked[4] != "POST /noc/inject" {
		t.Errorf("the program was sent as %v to %s, want %v", sent, asked[4], want)
	}
	call("inject", map[string]any{"kind": "afp", "name": "FCAJX7", "lat": 35.0, "lon": -90.0, "radius_km": 150.0, "factor": 0.5, "centres": []string{"ZNY", "ZDC"}})
	if want := map[string]any{"kind": "afp", "name": "FCAJX7", "lat": 35.0, "lon": -90.0, "radius_km": 150.0, "factor": 0.5, "centres": []any{"ZNY", "ZDC"}}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the airspace flow program was sent as %v, want %v", sent, want)
	}
	call("inject", map[string]any{"kind": "mit", "airport": "ORD", "miles": 20, "from": []string{"ZID"}})
	if want := map[string]any{"kind": "mit", "airport": "ORD", "miles": 20.0, "from": []any{"ZID"}}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the miles-in-trail restriction was sent as %v, want %v", sent, want)
	}
	// The tools say what each lever and each kind of event is.
	for _, want := range []string{"subs", "moveup", "reroute", "around", "ground", "30 minutes of notice"} {
		if !strings.Contains(tools["act"], want) {
			t.Errorf("the act tool does not say %q", want)
		}
	}
	for _, want := range []string{"gdp", "afp", "reroute", "mit", "called", "command centre", "60 minutes", "issues nothing"} {
		if !strings.Contains(tools["inject"], want) {
			t.Errorf("the inject tool does not say %q", want)
		}
	}
	for _, want := range []string{"slot_min", "program", "edct", "cta", "route_min", "route_for"} {
		if !strings.Contains(tools["flights"], want) {
			t.Errorf("the flights tool does not say %q", want)
		}
	}
	for _, want := range []string{"rates", "scope", "max_delay", "miles", "command centre"} {
		if !strings.Contains(tools["weather"], want) {
			t.Errorf("the weather tool does not say %q", want)
		}
	}
	for _, want := range []string{"minutes", "flights an hour", "HHMM", "7 miles are 1 minute", "kind subs", "kind moveup", "kind reroute", "On autopilot"} {
		if !strings.Contains(tools["flow"], want) {
			t.Errorf("the flow tool does not say %q", want)
		}
	}
}

// The flow tool says what each field of the world's answer means. The
// fields are read from the source of the answer, so a field that is added
// there and not here fails the test.
func TestTheFlowToolNamesEachFieldOfTheFlowDesk(t *testing.T) {
	tools, _, _ := listTools(t, &seat{world: "http://unused", client: http.DefaultClient})
	src, err := os.ReadFile("../../internal/sim/flow.go")
	if err != nil {
		t.Fatal(err)
	}
	// The types of the answer are after the levers in the file.
	at := strings.Index(string(src), "type flowFlight struct")
	if at < 0 {
		t.Fatal("the source has no flowFlight")
	}
	tags := regexp.MustCompile("json:\"([a-z_]+)").FindAllStringSubmatch(string(src[at:]), -1)
	if len(tags) < 40 {
		t.Fatalf("found %d fields of the flow desk in the source; the test is not reading them", len(tags))
	}
	for _, m := range tags {
		if !regexp.MustCompile(`\b` + m[1] + `\b`).MatchString(tools["flow"]) {
			t.Errorf("the flow tool does not say what %s is", m[1])
		}
	}
}

// A flight that a program holds, or that flies a route around an
// airspace, is a flight that the day has touched: the compact state shows
// it before the delays.
func TestCompactStateShowsAFlightInAProgram(t *testing.T) {
	flight := func(n, std string, more map[string]any) map[string]any {
		m := map[string]any{"flight": n, "std": std, "status": "scheduled", "crew": "duty 1 · legal"}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	out := compactState(map[string]any{"pos": 600.0, "flights": []any{
		flight("UA0001", "1800", map[string]any{"delay_min": 45.0}),
		flight("UA0002", "1900", map[string]any{"slot_min": 40.0, "program": "gdp", "edct": "2010", "delay_min": 40.0}),
		flight("UA0003", "2000", map[string]any{"route_min": 8.0, "route_for": "NO_J6"}),
		flight("UA0004", "2100", nil),
	}})
	var got []string
	for _, f := range out["flights"].([]any) {
		got = append(got, f.(map[string]any)["flight"].(string))
	}
	if want := []string{"UA0002", "UA0003", "UA0001"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the compact state shows %v, want %v", got, want)
	}
	if s := out["flights_summary"].(map[string]any); s["touched"] != 3 || !strings.Contains(s["shown"].(string), "program or route of flow management") {
		t.Errorf("the summary is %v", s)
	}
}
