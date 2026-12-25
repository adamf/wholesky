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

// The ladder of brands through the tools. The brand lever of act sends
// the brand, its step and its cabin, and a step of 0 that was given is
// sent. rm_whatif sends a brand and a step to try. rm gives the ladder
// as the world answers it, with the unit of its money. The tools' texts
// say what each field is.
func TestTheBrandLadderThroughTheTools(t *testing.T) {
	sent := map[string]map[string]any{}
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		for _, end := range []string{"/act", "/rm/whatif"} {
			if strings.HasSuffix(r.URL.Path, end) {
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck
				sent[end] = body
			}
		}
		if strings.HasSuffix(r.URL.Path, "/rm") {
			json.NewEncoder(w).Encode(map[string]any{"carrier": "UA", "brands_default": true, "brands_words": "cabin Y: BASIC at -0.20 of the lowest regular fare on KLVSN, MAIN at the fare as filed", //nolint:errcheck
				"brands": []any{map[string]any{"cabin": "Y", "code": "BASIC", "step": -0.2, "classes": "KLVSN", "gives": "no refund", "booked": 40, "fares": 764000, "share": 0.25}}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": "done"}) //nolint:errcheck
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
	call("act", map[string]any{"kind": "brand", "unit": "FLEX", "step": 1.2, "class": "Y"})
	if want := map[string]any{"kind": "brand", "unit": "FLEX", "step": 1.2, "class": "Y"}; !reflect.DeepEqual(sent["/act"], want) {
		t.Errorf("the brand lever sent %v, want %v", sent["/act"], want)
	}
	call("act", map[string]any{"kind": "brand", "unit": "MAIN", "step": 0})
	if v, ok := sent["/act"]["step"]; !ok || v != float64(0) {
		t.Errorf("a step of 0 was not sent: %v", sent["/act"])
	}
	call("act", map[string]any{"kind": "brand", "status": "clear"})
	if want := map[string]any{"kind": "brand", "status": "clear"}; !reflect.DeepEqual(sent["/act"], want) {
		t.Errorf("clearing the ladder sent %v, want %v", sent["/act"], want)
	}
	call("rm_whatif", map[string]any{"brand": "BASIC", "step": -0.3, "cabin": "Y", "days": 2})
	if want := map[string]any{"brand": "BASIC", "step": -0.3, "cabin": "Y", "days": float64(2)}; !reflect.DeepEqual(sent["/rm/whatif"], want) {
		t.Errorf("the trial of a step sent %v, want %v", sent["/rm/whatif"], want)
	}
	call("rm_whatif", map[string]any{"brand": "MAIN", "step": 0})
	if v, ok := sent["/rm/whatif"]["step"]; !ok || v != float64(0) {
		t.Errorf("a trial of a step of 0 did not send the step: %v", sent["/rm/whatif"])
	}
	// The desk's answer has the ladder, and says that its money is cents.
	desk := call("rm", map[string]any{})
	for _, want := range []string{`"brands"`, `"BASIC"`, `"step": -0.2`, `"booked": 40`, `"fares": 764000`, `"share": 0.25`, `"brands_default": true`, "US cents"} {
		if !strings.Contains(desk, want) {
			t.Errorf("the rm tool's answer does not have %s:\n%s", want, desk)
		}
	}
	// What a model reads about the ladder before it uses it.
	for tool, words := range map[string][]string{
		"act":           {"- brand (", "lowest regular fare", "status clear goes back to the default ladder", "brands is the ladder of brands by cabin", "no_seat", "rm_whatif (brand and step)"},
		"rm":            {"ladder of brands", "brands_default", "share", "gives", "act (kind brand, unit and step)"},
		"rm_whatif":     {"give brand and step", "under brands the seats and the fares in cents of each brand", "kind brand"},
		"carrier_state": {"brands is the day's bookings on your flights by the brand"},
	} {
		for _, w := range words {
			if !strings.Contains(tools[tool], w) {
				t.Errorf("the %s tool does not say %q", tool, w)
			}
		}
	}
	text, err := brief("UA", "", "rm", "", false, "")
	if err != nil || !strings.Contains(text, "ladder of brands") || !strings.Contains(text, "act (kind brand, unit and step)") {
		t.Errorf("the revenue management brief does not have the ladder: %v", err)
	}
}
