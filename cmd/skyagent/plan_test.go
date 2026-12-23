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

// A plan of a model's own, through the tools: the plan lever of act
// sends the plan as the object it is, rm_whatif sends a plan and a
// second plan to try it against, and rm_trips asks for a flight's whole
// trips or a market's.
func TestAPlanAndTheTripsThroughTheTools(t *testing.T) {
	sent := map[string]map[string]any{}
	asked := ""
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		for _, end := range []string{"/act", "/rm/whatif"} {
			if strings.HasSuffix(r.URL.Path, end) {
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck
				sent[end] = body
			}
		}
		if strings.HasSuffix(r.URL.Path, "/rm/trips") {
			asked = r.URL.Path + "?" + r.URL.RawQuery
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": "done", "trips": []any{}}) //nolint:errcheck
	}))
	defer world.Close()
	tools, sess, ctx := listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "UA", token: "tok"})
	plan := map[string]any{"name": "mine", "network": false, "rules": []any{
		map[string]any{"from": "ORD", "to": "DEN", "days_from": float64(21), "days_to": float64(8), "limits": map[string]any{"Q": float64(40)}, "bid_price": float64(9900)},
		map[string]any{"flight": "UA0117", "board": "ORD", "cabin_limit": float64(170), "floor": "", "demand": map[string]any{"*": 1.3}},
	}}
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "act", Arguments: map[string]any{"kind": "plan", "plan": plan}})
	if err != nil || res.IsError {
		t.Fatalf("act: %v %+v", err, res)
	}
	if want := map[string]any{"kind": "plan", "plan": plan}; !reflect.DeepEqual(sent["/act"], want) {
		t.Errorf("the plan lever sent %v, want %v", sent["/act"], want)
	}
	// Clearing a plan sends no plan.
	if res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "act", Arguments: map[string]any{"kind": "plan", "status": "clear"}}); err != nil || res.IsError {
		t.Fatalf("act: %v %+v", err, res)
	}
	if want := map[string]any{"kind": "plan", "status": "clear"}; !reflect.DeepEqual(sent["/act"], want) {
		t.Errorf("clearing the plan sent %v, want %v", sent["/act"], want)
	}
	// A trial of the plan against the plan that sets nothing.
	if res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "rm_whatif", Arguments: map[string]any{"plan": plan, "against": map[string]any{}, "days": 3}}); err != nil || res.IsError {
		t.Fatalf("rm_whatif: %v %+v", err, res)
	}
	if want := map[string]any{"plan": plan, "against": map[string]any{}, "days": float64(3)}; !reflect.DeepEqual(sent["/rm/whatif"], want) {
		t.Errorf("the trial of a plan sent %v, want %v", sent["/rm/whatif"], want)
	}
	// A trial that learns sends how many days each arm learns from.
	if res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "rm_whatif", Arguments: map[string]any{"plan": plan, "days": 7, "learn": 14}}); err != nil || res.IsError {
		t.Fatalf("rm_whatif: %v %+v", err, res)
	}
	if want := map[string]any{"plan": plan, "days": float64(7), "learn": float64(14)}; !reflect.DeepEqual(sent["/rm/whatif"], want) {
		t.Errorf("the trial that learns sent %v, want %v", sent["/rm/whatif"], want)
	}
	// A trial of a strategy sends no plan.
	if res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "rm_whatif", Arguments: map[string]any{"overbook": 0, "days": 2}}); err != nil || res.IsError {
		t.Fatalf("rm_whatif: %v %+v", err, res)
	}
	if want := map[string]any{"overbook": float64(0), "days": float64(2)}; !reflect.DeepEqual(sent["/rm/whatif"], want) {
		t.Errorf("the trial of a strategy sent %v, want %v", sent["/rm/whatif"], want)
	}
	// The whole trips of a flight, and of a market.
	if res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "rm_trips", Arguments: map[string]any{"flight": "UA0117", "board": "ORD"}}); err != nil || res.IsError {
		t.Fatalf("rm_trips: %v %+v", err, res)
	}
	if asked != "/carrier/UA/rm/trips?board=ORD&flight=UA0117" {
		t.Errorf("a flight's trips were asked for as %q", asked)
	}
	if res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "rm_trips", Arguments: map[string]any{"from": "ORD", "to": "DEN"}}); err != nil || res.IsError {
		t.Fatalf("rm_trips: %v %+v", err, res)
	}
	if asked != "/carrier/UA/rm/trips?from=ORD&to=DEN" {
		t.Errorf("a market's trips were asked for as %q", asked)
	}
	// The tools say what a plan is.
	for _, word := range []string{"limits", "cabin_limit", "floor", "bid_price", "demand", "days_from", "days_to", "network false", "status clear"} {
		if !strings.Contains(tools["act"], word) {
			t.Errorf("the act tool does not say %q of a plan", word)
		}
	}
	if !strings.Contains(tools["rm_whatif"], "against") || !strings.Contains(tools["rm_trips"], "onward") {
		t.Error("rm_whatif does not name a second plan, or rm_trips the trips that go on")
	}
	if !strings.Contains(tools["rm_whatif"], "Give learn") || !strings.Contains(tools["rm_whatif"], "first effect only") {
		t.Error("rm_whatif does not say what a trial with no learning shows, or how to have the arms learn")
	}
}
