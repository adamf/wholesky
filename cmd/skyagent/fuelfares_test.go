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

// The fuel part of a carrier's prices through the tools. The fuelfares
// lever of act sends the per cent, or off, or clear. economy gives the
// carrier's part as the world answers it, and fares the part of each
// carrier. The tools' texts say what each field is, with its unit, and
// what a model can do about it.
func TestTheFuelPartThroughTheTools(t *testing.T) {
	var sent map[string]any
	var asked []string
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		asked = append(asked, r.Method+" "+r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/act"):
			sent = nil
			json.NewDecoder(r.Body).Decode(&sent)                                                                                                //nolint:errcheck
			json.NewEncoder(w).Encode(map[string]any{"result": "the fuel part of your prices is now: 60 % of the fuel. You pay $3.47 a gallon"}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/economy"):
			json.NewEncoder(w).Encode(map[string]any{"day": 3, "fuel": map[string]any{"reference": 3.33, "index": 3.47, "fares": map[string]any{ //nolint:errcheck
				"share": 0.6, "default": false, "policy": "60 % of the fuel", "index": 3.47, "paid": 3.26, "fare_months": 2.12, "step": 0.15, "steps": 7,
				"parts": []any{map[string]any{"miles": 1000, "gallons": 13.3, "cents": 800, "market_cents": 2100}},
				"text":  "60 % of the fuel. You pay $3.26 a gallon over 60 days"}}})
		case r.URL.Path == "/fares.json":
			json.NewEncoder(w).Encode(map[string]any{"moves": 0, "fuel": map[string]any{"index": 3.47, "fare_months": 2.12, "step": 0.15, "market_cents_at_1000_miles": 2100, //nolint:errcheck
				"carriers": map[string]any{"UA": map[string]any{"share": 0.6, "default": false, "paid": 3.26, "steps": 7, "cents_at_1000_miles": 800},
					"DL": map[string]any{"share": 1, "default": true, "paid": 3.47, "steps": 9, "cents_at_1000_miles": 1800}}}})
		default:
			json.NewEncoder(w).Encode(map[string]any{}) //nolint:errcheck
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
	if text := call("act", map[string]any{"kind": "fuelfares", "count": 60}); !strings.Contains(text, "60 % of the fuel") {
		t.Errorf("the answer of the fuelfares lever is %q", text)
	}
	if want := map[string]any{"kind": "fuelfares", "count": float64(60)}; !reflect.DeepEqual(sent, want) || asked[len(asked)-1] != "POST /carrier/UA/act" {
		t.Errorf("the fuelfares lever sent %v to %s, want %v", sent, asked[len(asked)-1], want)
	}
	call("act", map[string]any{"kind": "fuelfares", "status": "off"})
	if want := map[string]any{"kind": "fuelfares", "status": "off"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("taking the fuel part off sent %v, want %v", sent, want)
	}
	call("act", map[string]any{"kind": "fuelfares", "status": "clear"})
	if want := map[string]any{"kind": "fuelfares", "status": "clear"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the rule of the autopilot again sent %v, want %v", sent, want)
	}
	// The economy has the carrier's part, with each field of the world.
	economy := call("economy", map[string]any{})
	for _, want := range []string{`"fares"`, `"share": 0.6`, `"default": false`, `"policy": "60 % of the fuel"`, `"paid": 3.26`, `"fare_months": 2.12`, `"step": 0.15`, `"steps": 7`,
		`"miles": 1000`, `"gallons": 13.3`, `"cents": 800`, `"market_cents": 2100`, `"text": "60 % of the fuel. You pay $3.26 a gallon over 60 days"`, "money_unit"} {
		if !strings.Contains(economy, want) {
			t.Errorf("the economy tool's answer does not have %s:\n%s", want, economy)
		}
	}
	if asked[len(asked)-1] != "GET /carrier/UA/economy" {
		t.Errorf("the economy tool asked %s", asked[len(asked)-1])
	}
	// The list of fares has each carrier's part.
	fares := call("fares", map[string]any{})
	for _, want := range []string{`"fuel"`, `"index": 3.47`, `"fare_months": 2.12`, `"step": 0.15`, `"cents_at_1000_miles": 800`, `"cents_at_1000_miles": 1800`, `"market_cents_at_1000_miles": 2100`, `"default": true`, `"paid": 3.26`, `"steps": 9`, `"share": 0.6`} {
		if !strings.Contains(fares, want) {
			t.Errorf("the fares tool's answer does not have %s:\n%s", want, fares)
		}
	}
	// What a model reads before it sets the lever. The fields of the
	// world's answer are read from its source, so a field that is added
	// there and not to the tool's text fails the test.
	src, err := os.ReadFile("../../internal/sim/fuelfare.go")
	if err != nil {
		t.Fatal(err)
	}
	tags := regexp.MustCompile("json:\"([a-z_0-9]+)").FindAllStringSubmatch(string(src), -1)
	if len(tags) < 13 {
		t.Fatalf("found %d fields of the fuel part in the source; the test is not reading them", len(tags))
	}
	for _, m := range tags {
		if !regexp.MustCompile(`\b` + m[1] + `\b`).MatchString(tools["economy"]) {
			t.Errorf("the economy tool does not say what %s is", m[1])
		}
	}
	for tool, words := range map[string][]string{
		"act": {"- fuelfares (", "count is the per cent, from 1 to 200", "status off carries none of it", "status clear goes back to the rule", "in whole steps of 15 cents",
			"Each fare of a flight has the amount, the same for each class", "A ticket that is sold keeps its price",
			"a carrier that carries less than its rivals takes travellers from them", "Department pricing",
			"A traveller measures what to pay from the lowest regular fare with the fuel part of the market, which is the mean of what its carriers carry at 100"},
		"economy": {"fuel.fares is the fuel part of your prices", "each is in US dollars a gallon", "in US cents, as fares are", "April 2025 to March 2026",
			"act with kind fuelfares and count sets the per cent", "A hedge changes paid", "The amount is steps times step times gallons times share, in whole dollars",
			"market_cents (the amount of a carrier with no hedge at a share of 1 for that flight, in US cents)",
			"The fuel part of a market is the mean of what its carriers carry at a share of 1, each with its hedges, by their seats",
			"travellers answer an amount over the part of the market as they answer a dear fare"},
		"fares": {"fuel is the fuel part of the prices of each carrier", "each is in US dollars a gallon", "cents_at_1000_miles (the fuel part of its fare for a flight of 1,000 miles, in US cents)",
			"paid (what the carrier pays for a gallon with its hedges, in US dollars)", "fare_months", "default (true when no lever set the share", "act with kind fuelfares sets your share",
			"market_cents_at_1000_miles is the amount of a carrier with no hedge at a share of 1 for that flight, in US cents", "with an elasticity of -0.8"},
	} {
		for _, w := range words {
			if !strings.Contains(tools[tool], w) {
				t.Errorf("the %s tool does not say %q", tool, w)
			}
		}
	}
	// The briefs tell a model of the lever and of where the part is.
	for _, focus := range []string{"all", "rm"} {
		b, err := brief("UA", "", focus, "", false, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"kind fuelfares", "economy (fuel.fares)", "fares (fuel)"} {
			if !strings.Contains(b, want) {
				t.Errorf("the brief %s does not name %q", focus, want)
			}
		}
	}
	// The arguments of act say what count and status are for the lever.
	raw, _ := json.Marshal(actBody(actArgs{Kind: "fuelfares", Count: 60, Status: "off"}))
	if string(raw) != `{"count":60,"kind":"fuelfares","status":"off"}` {
		t.Errorf("act sends %s", raw)
	}
}
