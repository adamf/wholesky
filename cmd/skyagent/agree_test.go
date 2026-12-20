package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tools say one thing in one way. On 20 December 2026 2 models ran
// airlines for a day through them, and their records showed where the
// tools did not agree: inbox answered with items and wait with
// decisions, flights did not find DL367 because the world prints DL0367,
// world had 2 fields named day, and a loss of 755,171 cents was noted as
// "755k".
func TestTheToolsAgreeWithEachOther(t *testing.T) {
	var deptBody map[string]any
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/inbox"):
			json.NewEncoder(w).Encode([]map[string]any{{"id": "d1", "title": "DL367 will leave 95 minutes late", "options": []map[string]any{{"key": "hold", "cost": 755171}}}}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/tape"):
			json.NewEncoder(w).Encode([]map[string]any{}) //nolint:errcheck
		case r.URL.Path == "/world.json":
			json.NewEncoder(w).Encode(map[string]any{"day": 0, "pos": 600, "warp": 30, "run": map[string]any{"name": "league", "day": 1, "days": 2}}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/state"):
			json.NewEncoder(w).Encode(map[string]any{"pos": 600, "flights": []map[string]any{ //nolint:errcheck
				{"flight": "DL0367", "from": "ATL", "to": "MSP", "status": "scheduled", "revenue": 1234500},
				{"flight": "DL3670", "from": "ATL", "to": "DTW", "status": "scheduled"},
				{"flight": "DL0036", "from": "JFK", "to": "ATL", "status": "scheduled"}}})
		case strings.HasSuffix(r.URL.Path, "/departments"):
			deptBody = map[string]any{}
			json.NewDecoder(r.Body).Decode(&deptBody)                                                          //nolint:errcheck
			json.NewEncoder(w).Encode(map[string]any{"carrier": "DL", "manual": map[string]bool{"ops": true}}) //nolint:errcheck
		default:
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]string{"error": "no route " + r.URL.Path}) //nolint:errcheck
		}
	}))
	defer world.Close()
	s := &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "DL", token: "t"}
	ct, st := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go newServer(s).Run(ctx, st) //nolint:errcheck
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	call := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %+v %v", tool, res, err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &out); err != nil {
			t.Fatalf("%s did not answer an object: %v", tool, err)
		}
		return out
	}

	// inbox and wait give the open decisions under one name.
	inbox, wait := call("inbox", nil), call("wait", map[string]any{"seconds": 1})
	for name, out := range map[string]map[string]any{"inbox": inbox, "wait": wait} {
		list, _ := out["decisions"].([]any)
		if len(list) != 1 || out["items"] != nil {
			t.Errorf("%s gives the open decisions as %v, want 1 under decisions and nothing under items", name, out)
		}
		// Each answer with money in it says the unit.
		if u, _ := out["money_unit"].(string); !strings.Contains(u, "cents") {
			t.Errorf("%s has a cost of 755171 and says of its unit %q", name, u)
		}
	}

	// A flight is found by its number with the zeros or without them,
	// and by no other flight's number.
	for find, want := range map[string]string{"DL367": "DL0367", "dl0367": "DL0367", "DL36": "DL0036", "ATL MSP": "DL0367"} {
		out := call("flights", map[string]any{"find": find})
		list, _ := out["flights"].([]any)
		if len(list) == 0 {
			t.Errorf("flights with find %q found nothing, want %s", find, want)
			continue
		}
		found := false
		for _, f := range list {
			found = found || f.(map[string]any)["flight"] == want
		}
		if !found {
			t.Errorf("flights with find %q found %v, want %s", find, list, want)
		}
	}
	if out := call("flights", map[string]any{"find": "DL367"}); out["matched"] != float64(1) {
		t.Errorf("DL367 matched %v flights, want DL0367 alone", out["matched"])
	}

	// The world's day and the run's day each have a name of their own.
	w := call("world", nil)
	run, _ := w["run"].(map[string]any)
	if w["day"] != nil || w["world_day"] != float64(1) || run == nil || run["day"] != nil || run["run_day"] != float64(1) || run["run_days"] != float64(2) {
		t.Errorf("the world's days: %v", w)
	}

	// A department is set to manual with the size it asks from.
	call("set_department", map[string]any{"department": "ops", "manual": true, "ask_from": 120})
	if deptBody["department"] != "ops" || deptBody["manual"] != true || deptBody["ask_from"] != float64(120) {
		t.Errorf("set_department sent %v", deptBody)
	}
	call("set_department", map[string]any{"department": "ops", "manual": true})
	if _, sent := deptBody["ask_from"]; sent {
		t.Errorf("set_department with no size sent one: %v", deptBody)
	}
	if d := departmentsText(); !strings.Contains(d, "asks from 90 minutes of delay") || !strings.Contains(d, "ask_from") {
		t.Errorf("the tool does not say the size that operations control asks from:\n%s", d)
	}
}
