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

// The passengers who do not come, through the tools. The noshow lever of
// act sends the policy. carrier_state and reaccommodation give the day's
// figures as the world answers them, and say that the money is cents. The
// tools' texts say what each figure counts and what the 2 policies do.
func TestThePassengersWhoDoNotComeThroughTheTools(t *testing.T) {
	var sent map[string]any
	figures := map[string]any{"policy": "cancel the rest", "passengers": 6, "bookings": 5, "cancelled": 3, "seats": 3, "told": 1, "kept": 120000, "refunded": 30000, "elsewhere": 1}
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/act"):
			sent = nil
			json.NewDecoder(r.Body).Decode(&sent)                                                  //nolint:errcheck
			json.NewEncoder(w).Encode(map[string]any{"result": "the policy is \"keep the rest\""}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/reaccom"):
			json.NewEncoder(w).Encode(map[string]any{"carrier": "UA", "no_shows": figures}) //nolint:errcheck
		default:
			json.NewEncoder(w).Encode(map[string]any{"score": map[string]any{"costs": map[string]any{"refunds": 30000}, "no_shows": figures}}) //nolint:errcheck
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
	if text := call("act", map[string]any{"kind": "noshow", "policy": "keep the rest"}); !strings.Contains(text, "keep the rest") {
		t.Errorf("the answer of the noshow lever is %q", text)
	}
	if want := map[string]any{"kind": "noshow", "policy": "keep the rest"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the noshow lever sent %v, want %v", sent, want)
	}
	for _, tool := range []string{"carrier_state", "reaccommodation"} {
		answer := call(tool, map[string]any{})
		for _, want := range []string{`"no_shows"`, `"policy": "cancel the rest"`, `"passengers": 6`, `"bookings": 5`, `"cancelled": 3`, `"seats": 3`, `"told": 1`,
			`"kept": 120000`, `"refunded": 30000`, `"elsewhere": 1`, "US cents"} {
			if !strings.Contains(answer, want) {
				t.Errorf("the %s tool's answer does not have %s:\n%s", tool, want, answer)
			}
		}
	}
	// What a model reads before it sets the lever.
	for tool, words := range map[string][]string{
		"act": {"- noshow (", "cancel the rest (the seats on your own later flights go back to sale, and a carrier that flies a later flight is told)",
			"keep the rest (the passengers keep those seats, and the seats leave empty if they do not come)",
			"A fare that has a refund is paid back, on the line refunds", "under no_shows"},
		"carrier_state": {"no_shows on the scorecard is the passengers who did not check in or did not come to the gate when their flight left",
			"seats (the seats on your own later flights that went back to sale)", "kept (the fares of the coupons that those passengers did not use and that you keep, in cents)",
			"refunded (the fares that you paid back because the fare has a refund, in cents: they are in the cost line refunds)",
			"elsewhere (the passengers who did not come and whose booking another system holds", "act (kind noshow, policy cancel the rest or keep the rest)",
			"A passenger who misses a connection off your own late flight is under misconnected"},
		"reaccommodation": {"S suspended, when the passenger did not come for the flight", "no_shows is the passengers who did not check in or did not come to the gate",
			"the seats on your own flights that went back to sale (seats)", "act (kind noshow, policy cancel the rest or keep the rest)"},
	} {
		for _, w := range words {
			if !strings.Contains(tools[tool], w) {
				t.Errorf("the %s tool does not say %q", tool, w)
			}
		}
	}
	text, err := brief("UA", "", "ops", "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"is a no-show when the flight leaves", "cancels the later flights of that booking and sells the seats again",
		"no_shows in carrier_state and in reaccommodation", "act (kind noshow, policy keep the rest)"} {
		if !strings.Contains(text, w) {
			t.Errorf("the operations brief does not say %q", w)
		}
	}
}
