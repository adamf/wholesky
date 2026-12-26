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

// The 2 tools for a cancelled flight's passengers, through to the world:
// the view asks for the carrier's list or for one flight, and the lever
// is the reaccommodate lever of act, with a flight only when one is
// given.
func TestTheToolsForACancelledFlightsPassengers(t *testing.T) {
	var asked []string
	var sent map[string]any
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		sent = nil
		if r.Method == "POST" {
			json.NewDecoder(r.Body).Decode(&sent) //nolint:errcheck
		}
		w.Header().Set("Content-Type", "application/json")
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
	call("reaccommodation", map[string]any{})
	// The answer has the fares that passengers asked back, so it says its
	// unit.
	if !strings.Contains(answer, "money_unit") || !strings.Contains(answer, "cents") {
		t.Errorf("the answer of reaccommodation does not say the unit of its amounts: %s", answer)
	}
	call("reaccommodation", map[string]any{"flight": "UA0117", "board": "ORD"})
	want := []string{"GET /carrier/UA/reaccom", "GET /carrier/UA/reaccom?flight=UA0117&board=ORD"}
	if !reflect.DeepEqual(asked, want) {
		t.Errorf("the world was asked %v, want %v", asked, want)
	}
	call("reaccommodate", map[string]any{"policy": "any", "flight": "UA0117", "board": "ORD"})
	if want := map[string]any{"kind": "reaccommodate", "policy": "any", "flight": "UA0117", "board": "ORD"}; !reflect.DeepEqual(sent, want) || asked[2] != "POST /carrier/UA/act" {
		t.Errorf("the world was sent %v to %s, want %v", sent, asked[2], want)
	}
	call("reaccommodate", map[string]any{"policy": "own"})
	if want := map[string]any{"kind": "reaccommodate", "policy": "own"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the standing policy was sent as %v, want %v", sent, want)
	}
	// Whether and when the passengers are told is the tell lever of act.
	call("act", map[string]any{"kind": "tell", "policy": "with the flight"})
	if want := map[string]any{"kind": "tell", "policy": "with the flight"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the policy of the notices was sent as %v, want %v", sent, want)
	}
	if d := tools["act"]; !strings.Contains(d, "tell") || !strings.Contains(d, "with the flight") {
		t.Error("the act tool does not describe the tell lever")
	}
	for _, want := range []string{"notices", "not_reached", "refund_asked", "kind tell", "to_answer", "answers_at", "1 notice for each contact", "delays", "connecting", "dep_delay", "lands sooner", "late and early", "no more than 60 minutes early", "distribution", "after_min", "told_by", "by the kind of agency",
		"is taken off that flight first, and then has the refund", "refund: none, the passenger is on the flight"} {
		if !strings.Contains(tools["reaccommodation"], want) {
			t.Errorf("the reaccommodation tool does not say %q", want)
		}
	}
}
