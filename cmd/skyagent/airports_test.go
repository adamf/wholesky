package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The de-icing and the gates through the tools, to the world. The noc tool
// has the size of the gates, the cost of the de-icing and the carrier's
// policy as the world gives them. The flights tool has the stand, the bus
// and the cost of each flight. The policy for de-icing goes through act,
// and the answer to an arrival that waits for a gate through decide.
func TestTheDeIcingAndTheGatesThroughTheTools(t *testing.T) {
	var asked []string
	var sent map[string]any
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		sent = nil
		if r.Method == "POST" {
			json.NewDecoder(r.Body).Decode(&sent) //nolint:errcheck
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/noc"):
			w.Write([]byte(`{"carrier":"UA","deice_policy":"hold",
				"weather":[{"name":"ORDA","airports":["MKE","ORD"],"start":"1000","end":"1400","factor":0.6,"state":"forecast","arrivals":12,"drawn":true,"air":-2.5,"deicing":["ORD"]}],
				"gates":[{"airport":"ORD","gates":28,"narrow_gates":22,"wide_gates":6,"flights":3,"minutes":61,"longest":35,"remote":1,"wide_flights":1,"wide_minutes":35}],
				"deicing":[{"airport":"ORD","rate":30,"in_force":true,"flights":40,"minutes":900,"again":2,"held":5,"cost":21000000}],
				"day":{"gate_waits":3,"gate_wait_min":61,"gate_waits_wide":1,"gate_wait_min_wide":35,"remote_stands":1,"deiced":40,"deice_min":900,"deicings":42,"deice_cost":21000000,"deice_held":5}}`)) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/state"):
			w.Write([]byte(`{"pos":600,"flights":[
				{"flight":"UA0031","from":"CCC","to":"ORD","std":"0940","status":"departed","delay_min":0,"remote_stand":true,"bus":15,"gate_choice":"remote","taxi_in":20,"airport":"taxi 11m out at CCC, 20m in at ORD"},
				{"flight":"UA0061","from":"FFF","to":"ORD","std":"0905","status":"departed","delay_min":0,"gate_wait":35,"gate":"wide","taxi_in":40,"airport":"taxi 11m out at FFF, 40m in at ORD"},
				{"flight":"UA0003","from":"ORD","to":"DEN","std":"1000","status":"scheduled","delay_min":36,"deice":36,"deiced":1,"deice_hold":21,"deice_cost":500000,"airport":"taxi 28m out at ORD, 9m in at DEN"},
				{"flight":"UA0022","from":"ORD","to":"BBB","std":"1130","status":"scheduled","delay_min":100,"stand":15,"tow_at":"1140"}]}`)) //nolint:errcheck
		default:
			json.NewEncoder(w).Encode(map[string]string{"ok": "done"}) //nolint:errcheck
		}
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
		answer = strings.Join(strings.Fields(answer), "")
	}
	call("noc", map[string]any{})
	if asked[0] != "GET /carrier/UA/noc" {
		t.Errorf("the world was asked %v", asked)
	}
	for _, want := range []string{`"deice_policy":"hold"`, `"drawn":true`, `"air":-2.5`, `"narrow_gates":22`, `"wide_gates":6`, `"wide_flights":1`, `"wide_minutes":35`,
		`"held":5`, `"cost":21000000`, `"gate_waits_wide":1`, `"gate_wait_min_wide":35`, `"deicings":42`, `"deice_cost":21000000`, `"deice_held":5`, `"money_unit":"UScents.`} {
		if !strings.Contains(answer, want) {
			t.Errorf("the answer of noc does not have %s: %s", want, answer)
		}
	}
	call("flights", map[string]any{"find": "ORD"})
	for _, want := range []string{`"remote_stand":true`, `"bus":15`, `"gate_choice":"remote"`, `"gate":"wide"`, `"gate_wait":35`, `"deice_hold":21`, `"deice_cost":500000`, `"stand":15`, `"tow_at":"1140"`, `"money_unit":"UScents.`} {
		if !strings.Contains(answer, want) {
			t.Errorf("the answer of flights does not have %s: %s", want, answer)
		}
	}
	// The policy for de-icing, and the answer about an arrival.
	call("act", map[string]any{"kind": "deice", "policy": "hold"})
	if want := map[string]any{"kind": "deice", "policy": "hold"}; !reflect.DeepEqual(sent, want) || asked[len(asked)-1] != "POST /carrier/UA/act" {
		t.Errorf("the policy was sent as %v to %s, want %v", sent, asked[len(asked)-1], want)
	}
	call("decide", map[string]any{"id": "d7", "option": "tow"})
	if want := map[string]any{"id": "d7", "option": "tow"}; !reflect.DeepEqual(sent, want) || asked[len(asked)-1] != "POST /carrier/UA/decide" {
		t.Errorf("the answer was sent as %v to %s, want %v", sent, asked[len(asked)-1], want)
	}
	// The tools say what each new field is, with its unit, and what a model
	// can do about it.
	for tool, words := range map[string][]string{
		"act":     {"- deice (", "hold", "again", "45 minutes", "$2,500", "$5,000", "$10,000", "not a place in the queue"},
		"flights": {"gate is narrow or wide", "wide-body gate only", "remote_stand", "bus is then the minutes", "gate_choice remote", "more than 15 minutes", "decide", "wait, remote, and tow", "stand on that flight", "tow_at, the time HHMM", "deice_cost", "in cents", "deice_hold", "kind deice"},
		"noc":     {"narrow_gates", "wide_gates", "wide_flights", "wide_minutes", "held", "cost", "deice_policy", "hold or again", "gate_waits_wide", "gate_wait_min_wide", "deicings", "deice_cost", "deice_held", "drawn true", "degrees Celsius", "1.0 degrees or less"},
		"weather": {"drawn true", "air is the degrees Celsius", "snow is the airports", "1.0 degrees or less"},
	} {
		for _, want := range words {
			if !strings.Contains(tools[tool], want) {
				t.Errorf("the %s tool does not say %q", tool, want)
			}
		}
	}
	if b, _ := brief("UA", "", "ops", "", false, ""); !strings.Contains(b, "kind deice, policy hold") || !strings.Contains(b, "go to a remote stand at once") || !strings.Contains(b, "have a tug take an aircraft off a gate") || !strings.Contains(b, "wide-body gate only") || !strings.Contains(b, "cold enough on the day") {
		t.Errorf("the brief of operations does not have the de-icing and the gates: %s", b)
	}
}
