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

// The dispatch desk through the tools: the dispatch tool asks the world
// for the desk, for 1 flight and for the trial of a policy, and the 2
// levers are levers of act.
func TestTheToolsOfTheDispatchDesk(t *testing.T) {
	var asked []string
	var sent map[string]any
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		sent = nil
		if r.Method == "POST" {
			json.NewDecoder(r.Body).Decode(&sent) //nolint:errcheck
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": "done", "day": map[string]any{"fuel_cost": 519656}}) //nolint:errcheck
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
	call("dispatch", map[string]any{})
	// The answer has a fuel cost, so it says its unit.
	if !strings.Contains(answer, "money_unit") || !strings.Contains(answer, "cents") || !strings.Contains(answer, "519656") {
		t.Errorf("the answer of dispatch does not say the unit of its amounts: %s", answer)
	}
	call("dispatch", map[string]any{"flight": "UA0117", "board": "ORD"})
	call("dispatch", map[string]any{"extra": 20, "tanker": "off"})
	// A trial of 0 minutes is a trial.
	call("dispatch", map[string]any{"extra": 0})
	want := []string{"GET /carrier/UA/dispatch", "GET /carrier/UA/dispatch?board=ORD&flight=UA0117", "GET /carrier/UA/dispatch?extra=20&tanker=off", "GET /carrier/UA/dispatch?extra=0"}
	if !reflect.DeepEqual(asked, want) {
		t.Errorf("the world was asked %v, want %v", asked, want)
	}
	call("act", map[string]any{"kind": "extrafuel", "minutes": 20})
	if want := map[string]any{"kind": "extrafuel", "minutes": 20.0}; !reflect.DeepEqual(sent, want) || asked[4] != "POST /carrier/UA/act" {
		t.Errorf("the world was sent %v to %s, want %v", sent, asked[4], want)
	}
	call("act", map[string]any{"kind": "tanker", "policy": "off"})
	if want := map[string]any{"kind": "tanker", "policy": "off"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the world was sent %v, want %v", sent, want)
	}
	// The act tool says what each lever does, its unit and where its trial
	// is.
	for _, want := range []string{"- extrafuel (minutes)", "- tanker (policy)", "minutes of holding fuel", "0, or no minutes, is the rules alone", "120 is the most", "dispatch?extra=20", "on (the default", "dispatch?tanker=off", "Department ops"} {
		if !strings.Contains(tools["act"], want) {
			t.Errorf("the act tool does not say %q", want)
		}
	}
	// The flights tool has the release of each flight.
	for _, want := range []string{"release", "alternate_required", "fuel_kg", "takeoff_kg", "max_takeoff_kg", "left_kg", "air_hold", "kind"} {
		if !regexp.MustCompile(`\b` + want + `\b`).MatchString(tools["flights"]) {
			t.Errorf("the flights tool does not say what %s is", want)
		}
	}
	// The briefs tell a model of the desk and of its 2 levers.
	for _, focus := range []string{"all", "ops"} {
		b, err := brief("UA", "", focus, "", false, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"dispatch", "kind extrafuel", "tanker"} {
			if !strings.Contains(b, want) {
				t.Errorf("the brief %s does not name %q", focus, want)
			}
		}
	}
}

// The dispatch tool says what each field of the world's answer means, with
// its unit. The fields are read from the source of the answer, so a field
// that is added there and not here fails the test.
func TestTheDispatchToolNamesEachFieldOfTheDesk(t *testing.T) {
	tools, _, _ := listTools(t, &seat{world: "http://unused", client: http.DefaultClient})
	src, err := os.ReadFile("../../internal/airline/dispatch.go")
	if err != nil {
		t.Fatal(err)
	}
	tags := regexp.MustCompile("json:\"([a-z_]+)").FindAllStringSubmatch(string(src), -1)
	if len(tags) < 70 {
		t.Fatalf("found %d fields of the dispatch desk in the source; the test is not reading them", len(tags))
	}
	for _, m := range tags {
		if !regexp.MustCompile(`\b` + m[1] + `\b`).MatchString(tools["dispatch"]) {
			t.Errorf("the dispatch tool does not say what %s is", m[1])
		}
	}
	for _, unit := range []string{"kg (kilograms)", "minutes (min)", "US cents"} {
		if !strings.Contains(tools["dispatch"], unit) {
			t.Errorf("the dispatch tool does not say the unit %q", unit)
		}
	}
}

// A flight that holds in the air, or that leaves payload behind, is a
// flight that the day has touched: the compact state shows it.
func TestAFlightThatHoldsOrLeavesPayloadIsInTheCompactState(t *testing.T) {
	flight := func(n string, more map[string]any) map[string]any {
		f := map[string]any{"flight": n, "from": "ORD", "to": "DEN", "std": "10:00", "status": "scheduled"}
		for k, v := range more {
			f[k] = v
		}
		return f
	}
	state := map[string]any{"flights": []any{
		flight("UA0001", nil),
		flight("UA0002", map[string]any{"air_hold": 35.0}),
		flight("UA0003", map[string]any{"left_kg": 600.0}),
		flight("UA0004", map[string]any{"alternate_required": true, "release": "alternate MKE 108 km (required: ceiling 1200 ft is under 2,000 ft)"}),
	}}
	out := compactState(state)
	var got []string
	touched, _ := out["flights"].([]any)
	for _, x := range touched {
		if f, ok := x.(map[string]any); ok {
			got = append(got, f["flight"].(string))
		}
	}
	// A flight whose rules require an alternate is a flight as planned.
	if want := []string{"UA0002", "UA0003"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the compact state has the flights %v, want %v", got, want)
	}
}
