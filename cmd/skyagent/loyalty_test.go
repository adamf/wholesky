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

// The frequent flyer programme through the tools. The awards lever of
// act sends the per cent, or closed, or clear. rm and carrier_state give
// the programme as the world answers it, and say that the money is
// cents. The tools' texts say what each figure counts, which figure is a
// cost and which is revenue, and how the award seats are set.
func TestTheProgrammeThroughTheTools(t *testing.T) {
	var sent map[string]any
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		today := map[string]any{"members": map[string]any{"member": 300, "silver": 20, "gold": 5, "platinum": 2}, "miles_earned": 250000, "deferred": 207500,
			"awards": 40, "miles_spent": 732000, "award_revenue": 607560, "awards_refused": 12, "upgrades": 3}
		switch {
		case strings.HasSuffix(r.URL.Path, "/act"):
			sent = nil
			json.NewDecoder(r.Body).Decode(&sent)                                                                            //nolint:errcheck
			json.NewEncoder(w).Encode(map[string]any{"result": "12 in 100 seats of each main cabin are now open to awards"}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/rm"):
			json.NewEncoder(w).Encode(map[string]any{"carrier": "UA", "loyalty": map[string]any{"award_seats": 8, "award_seats_default": true, "today": today, "words": "Of 100 travellers on leisure 25 are members."}}) //nolint:errcheck
		default:
			json.NewEncoder(w).Encode(map[string]any{"score": map[string]any{"costs": map[string]any{"miles earned": 207500}, "sales": map[string]any{"loyalty": today}}}) //nolint:errcheck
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
	if text := call("act", map[string]any{"kind": "awards", "count": 12}); !strings.Contains(text, "12 in 100 seats") {
		t.Errorf("the answer of the awards lever is %q", text)
	}
	if want := map[string]any{"kind": "awards", "count": float64(12)}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the awards lever sent %v, want %v", sent, want)
	}
	call("act", map[string]any{"kind": "awards", "status": "closed"})
	if want := map[string]any{"kind": "awards", "status": "closed"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("closing the award seats sent %v, want %v", sent, want)
	}
	call("act", map[string]any{"kind": "awards", "status": "clear"})
	if want := map[string]any{"kind": "awards", "status": "clear"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the default again sent %v, want %v", sent, want)
	}
	desk := call("rm", map[string]any{})
	for _, want := range []string{`"loyalty"`, `"award_seats": 8`, `"award_seats_default": true`, `"miles_earned": 250000`, `"deferred": 207500`, `"awards": 40`, `"miles_spent": 732000`,
		`"award_revenue": 607560`, `"awards_refused": 12`, `"upgrades": 3`, `"silver": 20`, "US cents"} {
		if !strings.Contains(desk, want) {
			t.Errorf("the rm tool's answer does not have %s:\n%s", want, desk)
		}
	}
	state := call("carrier_state", map[string]any{})
	for _, want := range []string{`"loyalty"`, `"miles earned": 207500`, `"award_revenue": 607560`, `"platinum": 2`} {
		if !strings.Contains(state, want) {
			t.Errorf("the carrier_state tool's answer does not have %s:\n%s", want, state)
		}
	}
	// What a model reads about the programme before it sets the lever.
	for tool, words := range map[string][]string{
		"act": {"- awards (", "count is the per cent, from 1 to 30", "status closed opens no award seat", "status clear goes back to the default of 8", "at 0.83 cents a mile",
			"awards is the per cent of each main cabin that is open to the awards of your frequent flyer programme"},
		"rm": {"your frequent flyer programme (loyalty", "award_seats is the per cent of each main cabin that is open to awards"},
		"carrier_state": {"Under sales, loyalty is the day of your frequent flyer programme", "deferred (what those miles are in your accounts, in cents: it is the cost line miles earned)",
			"award_revenue (what those miles are in your accounts, in cents: it is revenue when the flights leave)", "awards_refused", "upgrades (the members moved into a higher cabin when check-in closed)"},
	} {
		for _, w := range words {
			if !strings.Contains(tools[tool], w) {
				t.Errorf("the %s tool does not say %q", tool, w)
			}
		}
	}
	text, err := brief("UA", "", "rm", "", false, "")
	if err != nil || !strings.Contains(text, "Your frequent flyer programme is on rm under loyalty") || !strings.Contains(text, "act (kind awards, count)") {
		t.Errorf("the revenue management brief does not have the programme: %v", err)
	}
}
