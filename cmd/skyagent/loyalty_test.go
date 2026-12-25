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
// cost and which is revenue, and how the award seats are set. They say
// what the programme earns beside what it costs: the members that it
// brings, the cash of the partners and the revenue of the award seats,
// each of which falls with the award seats that the members remember.
func TestTheProgrammeThroughTheTools(t *testing.T) {
	var sent map[string]any
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		today := map[string]any{"members": map[string]any{"member": 300, "silver": 20, "gold": 5, "platinum": 2}, "miles_earned": 250000, "deferred": 207500,
			"awards": 40, "miles_spent": 732000, "award_revenue": 607560, "awards_wanted": 39, "awards_refused": 12, "upgrades": 3,
			"members_pulled": 21, "members_travel": 8670000, "partner_cash": 4421700, "partner_revenue": 2210850, "partner_deferred": 2210850}
		switch {
		case strings.HasSuffix(r.URL.Path, "/act"):
			sent = nil
			json.NewDecoder(r.Body).Decode(&sent)                                                                            //nolint:errcheck
			json.NewEncoder(w).Encode(map[string]any{"result": "12 in 100 seats of each main cabin are now open to awards"}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/rm"):
			json.NewEncoder(w).Encode(map[string]any{"carrier": "UA", "loyalty": map[string]any{"award_seats": 8, "award_seats_default": true, "found": 0.6, "today": today, "words": "Of 100 travellers on leisure 25 are members."}}) //nolint:errcheck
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
		`"award_revenue": 607560`, `"awards_refused": 12`, `"upgrades": 3`, `"silver": 20`, "US cents",
		`"found": 0.6`, `"awards_wanted": 39`, `"members_pulled": 21`, `"members_travel": 8670000`, `"partner_cash": 4421700`, `"partner_revenue": 2210850`, `"partner_deferred": 2210850`} {
		if !strings.Contains(desk, want) {
			t.Errorf("the rm tool's answer does not have %s:\n%s", want, desk)
		}
	}
	state := call("carrier_state", map[string]any{})
	for _, want := range []string{`"loyalty"`, `"miles earned": 207500`, `"award_revenue": 607560`, `"platinum": 2`, `"partner_cash": 4421700`, `"partner_revenue": 2210850`, `"members_pulled": 21`} {
		if !strings.Contains(state, want) {
			t.Errorf("the carrier_state tool's answer does not have %s:\n%s", want, state)
		}
	}
	// What a model reads about the programme before it sets the lever.
	for tool, words := range map[string][]string{
		"act": {"- awards (", "count is the per cent, from 1 to 30", "status closed opens no award seat", "status clear goes back to the default of 8", "at 0.83 cents a mile",
			"awards is the per cent of each main cabin that is open to the awards of your frequent flyer programme",
			"Your members remember the award seats that they find", "each day moves it 1 part in 3 of the way to that day's share",
			"the programme brings fewer members to your flights, and your partners buy fewer miles", "fewer award seats sell more fares on the first day, and cost members and partners' cash on the days after"},
		"rm": {"your frequent flyer programme (loyalty", "award_seats is the per cent of each main cabin that is open to awards",
			"found is the share of their award wishes that your members remember as met, from 0 to 1", "words says what the programme earns and costs",
			"how many members the programme brings, and what your partners pay for miles"},
		"carrier_state": {"Under sales, loyalty is the day of your frequent flyer programme", "What it costs: deferred (what the miles that your members earned are in your accounts, in cents: it is the cost line miles earned), and an award seat has no fare",
			"What it earns: award_revenue (what the miles that were spent are in your accounts, in cents: it is revenue when the flights leave)",
			"partner_revenue (the half of partner_cash that is revenue of the day, and is in revenue", "partner_deferred is the half that is a liability and no revenue",
			"the fares of the members whom the programme brought to your flights (members_pulled, who are in members)",
			"So the cost line miles earned is not the programme's result", "awards_wanted and awards_refused", "members_travel (the fare value of the members' own seats, in cents)",
			"upgrades (the members moved into a higher cabin when check-in closed)", "Read rm for found"},
		"rm_whatif": {"In a world with frequent flyer programmes net has the programme's day too", "Each arm's members remember the award seats that they found on the arm's own days", "measure 5 days or more"},
	} {
		for _, w := range words {
			if !strings.Contains(tools[tool], w) {
				t.Errorf("the %s tool does not say %q", tool, w)
			}
		}
	}
	text, err := brief("UA", "", "rm", "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"Your frequent flyer programme is on rm under loyalty", "It costs the miles that your members earn, which are the cost line miles earned, and an award seat has no fare",
		"It earns the revenue of the award seats, a half of the cash that your partners pay for miles, and the fares of the members whom it brings to your flights",
		"Each of the 3 falls, day after day, when your members find fewer award seats: found is what they remember", "act (kind awards, count)",
		"rm_whatif (plan with awards) over 5 days or more"} {
		if !strings.Contains(text, w) {
			t.Errorf("the revenue management brief does not say %q", w)
		}
	}
}
