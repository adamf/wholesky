package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The finance tool says what each field of the bridge and of the basis of
// the rate for staff and overheads means. The fields are read from the
// source of the world's answer, so a field that is added there and not
// here fails the test.
func TestTheFinanceToolNamesEachFieldOfTheBridge(t *testing.T) {
	tools, _, _ := listTools(t, &seat{world: "http://unused", client: http.DefaultClient})
	fields := 0
	for file, typ := range map[string]string{"../../internal/sim/bridge.go": "bridge|bridgeLine", "../../internal/sim/overheads.go": "overheadBasis"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, body := range regexp.MustCompile(`(?s)\ntype (?:`+typ+`) struct \{(.*?)\n\}`).FindAllStringSubmatch(string(src), -1) {
			for _, m := range regexp.MustCompile("json:\"([a-z_]+)").FindAllStringSubmatch(body[1], -1) {
				fields++
				if !regexp.MustCompile(`\b` + m[1] + `\b`).MatchString(tools["finance"]) {
					t.Errorf("the finance tool does not say what %s is", m[1])
				}
			}
		}
	}
	if fields < 30 {
		t.Fatalf("found %d fields of the bridge in the source; the test is not reading them", fields)
	}
	for _, want := range []string{"cents for a seat-mile", "The bridge has no lever", "Money is in cents"} {
		if !strings.Contains(tools["finance"], want) {
			t.Errorf("the finance tool does not say %q", want)
		}
	}
}

// The finance tool asks the world for the carrier's finance view and
// gives the bridge as the world has it, with the unit of the amounts of
// money.
func TestTheFinanceToolHasTheBridge(t *testing.T) {
	asked := ""
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.Method + " " + r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"cash": 755171, "bridge": map[string]any{"of": "day 3, closed", "kind": "network", //nolint:errcheck
			"cost":                []any{map[string]any{"line": "fuel", "cents_a_seat_mile": 4.3, "published_cents_a_seat_mile": 3.44, "published_year": 2025, "off": 0.25, "more_than_a_fifth_off": true}},
			"staff_and_overheads": map[string]any{"models": 2, "rate_cents": 5.405}}})
	}))
	defer world.Close()
	_, sess, ctx := listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "UA", token: "tok"})
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "finance", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("finance: %v %+v", err, res)
	}
	answer := ""
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			answer += tc.Text
		}
	}
	if asked != "GET /carrier/UA/finance" {
		t.Errorf("the world was asked %q, want GET /carrier/UA/finance", asked)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(answer), &got); err != nil {
		t.Fatalf("the answer of finance is no JSON: %v: %s", err, answer)
	}
	b, _ := got["bridge"].(map[string]any)
	lines, _ := b["cost"].([]any)
	if b == nil || b["of"] != "day 3, closed" || len(lines) != 1 || got["money_unit"] == nil {
		t.Fatalf("the answer of finance: %s", answer)
	}
	if l := lines[0].(map[string]any); l["line"] != "fuel" || l["cents_a_seat_mile"] != 4.3 || l["published_cents_a_seat_mile"] != 3.44 || l["published_year"] != 2025.0 || l["off"] != 0.25 || l["more_than_a_fifth_off"] != true {
		t.Errorf("the line of fuel in the answer of finance: %v", l)
	}
	if o, _ := b["staff_and_overheads"].(map[string]any); o["models"] != 2.0 || o["rate_cents"] != 5.405 {
		t.Errorf("the basis of the rate in the answer of finance: %v", b["staff_and_overheads"])
	}
}
