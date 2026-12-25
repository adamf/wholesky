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

// The groups through the tools. rm gives the requests as the world
// answers them, and says that the money is cents. decide sends the answer
// to a request's decision. The tools' texts say what each field of a
// request is, what each number of the day's groups counts, and how a
// request is answered.
func TestTheGroupsThroughTheTools(t *testing.T) {
	var decided map[string]any
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/decide"):
			json.NewDecoder(r.Body).Decode(&decided)                //nolint:errcheck
			json.NewEncoder(w).Encode(map[string]any{"ok": "done"}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/rm"):
			json.NewEncoder(w).Encode(map[string]any{"carrier": "UA", "groups": map[string]any{ //nolint:errcheck
				"today": map[string]any{"asked": 4, "accepted": 2, "countered": 1, "refused": 1, "declined": 1, "groups": 2, "seats": 38,
					"given_back_early": 5, "given_back_late": 3, "too_late": 2, "passengers": 30, "fares": 495000},
				"requests": []any{},
				"tomorrow": []any{map[string]any{"id": "GUA7-1", "name": "SKI TOUR 101", "flight": "0117", "from": "ORD", "to": "DEN", "size": 20, "quote": 15000, "asked_days": 100,
					"cabin": map[string]any{"seats": 150, "booked": 140, "fares": 2800000}, "expected": 16, "displaced": 6, "min_fare": 7500, "counter_price": 16500, "default": "accept", "held": false}},
				"words": "A group asks on the day before its flight."}})
		default:
			json.NewEncoder(w).Encode(map[string]any{"score": map[string]any{"sales": map[string]any{"groups": map[string]any{"asked": 4, "too_late": 2, "fares": 495000}}}}) //nolint:errcheck
		}
	}))
	defer world.Close()
	tools, sess, ctx := listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "UA", token: "tok"})
	call := func(tool string, args map[string]any) string {
		t.Helper()
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", tool, err, res)
		}
		return res.Content[0].(*mcp.TextContent).Text
	}
	desk := call("rm", map[string]any{})
	for _, want := range []string{`"groups"`, `"tomorrow"`, `"SKI TOUR 101"`, `"quote": 15000`, `"min_fare": 7500`, `"counter_price": 16500`, `"displaced": 6`, `"default": "accept"`,
		`"too_late": 2`, `"given_back_late": 3`, `"fares": 495000`, "US cents"} {
		if !strings.Contains(desk, want) {
			t.Errorf("the rm tool's answer does not have %s:\n%s", want, desk)
		}
	}
	state := call("carrier_state", map[string]any{})
	for _, want := range []string{`"groups"`, `"too_late": 2`, `"asked": 4`} {
		if !strings.Contains(state, want) {
			t.Errorf("the carrier_state tool's answer does not have %s:\n%s", want, state)
		}
	}
	call("decide", map[string]any{"id": "d000007", "option": "counter"})
	if want := map[string]any{"id": "d000007", "option": "counter"}; !reflect.DeepEqual(decided, want) {
		t.Errorf("decide sent %v, want %v", decided, want)
	}
	// What a model reads about a group before it answers one.
	for tool, words := range map[string][]string{
		"rm": {"the groups that asked for space", "quote in cents a seat", "min_fare (cents a seat that the group must pay to earn what the seats earn without it)",
			"counter_price (cents a seat that a counter-offer asks)", "displaced (the passengers those keep off the flight)", "answer it with decide, option accept, counter or refuse"},
		"carrier_state": {"Under sales, groups is the day's groups", "too_late (the late seats that left empty)", "declined (the groups that did not take a counter-offer)", "fares in cents"},
	} {
		for _, w := range words {
			if !strings.Contains(tools[tool], w) {
				t.Errorf("the %s tool does not say %q", tool, w)
			}
		}
	}
	text, err := brief("UA", "", "rm", "", false, "")
	if err != nil || !strings.Contains(text, "Groups of 10 or more ask for seats") || !strings.Contains(text, "decide (accept, counter or refuse)") {
		t.Errorf("the revenue management brief does not have the groups: %v", err)
	}
}
