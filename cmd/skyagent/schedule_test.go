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

// The schedule through the tools, to the world. The schedule tool asks
// for the carrier's flights by the day of the week and gives the answer
// as the world has it. An order goes through act with its days. The
// aircraft tool has the aircraft out of the lines, and the state of a
// carrier counts a flight that is off and does not list it as a flight
// to watch.
func TestTheToolsOfTheSchedule(t *testing.T) {
	var asked []string
	var sent map[string]any
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		sent = nil
		if r.Method == "POST" {
			json.NewDecoder(r.Body).Decode(&sent) //nolint:errcheck
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/schedule"):
			w.Write([]byte(`{"calendar":true,"date":"2027-01-26","weekday":"Tuesday","flying_today":4,"off_today":2,
				"week":[{"day":"Monday","digit":"1","flights":6,"seats":960},{"day":"Tuesday","digit":"2","flights":4,"seats":640}],
				"services":[{"from":"ORD","to":"DEN","days":"13457","flights":["UA0003"]}],
				"demand":{"business":1.093,"leisure":0.626,"kind_of_day":"quiet"},"note":"A flight's days are digits."}`)) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/aircraft"):
			w.Write([]byte(`{"carrier":"UA","clock":"1200","out_of_place":[],"stranded":0,"ferries":[],"morning":[],"checks":[],"stations":["ORD"],"check_days":4,"check_hours":6,
				"spares":[{"tail":"SUA001","type":"738","seats":160,"at":"ORD","state":"spare"},{"tail":"SUA002","type":"738","seats":160,"at":"ORD","state":"heavy check","days_left":9,"back_on_day":40}],
				"spares_free":1,"heavy_checks":1,"heavy_days":21}`)) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/growth"):
			w.Write([]byte(`{"service":{"carrier":"UA","from":"ORD","to":"SNA","type":"738","daily":12,"fits":9,"night_room_min":60,
				"night_rules":["SNA has no take-off from 2200 to 0700, by its own clock."]},"market":{},"projection":{"notes":[]}}`)) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/state"):
			w.Write([]byte(`{"carrier":"UA","pos":600,"flights":[
				{"flight":"UA0001","from":"ORD","to":"BOS","std":"1030","status":"scheduled"},
				{"flight":"UA0003","from":"ORD","to":"DEN","std":"1100","status":"off","days":"13457","off":"not flown on a Tuesday"}]}`)) //nolint:errcheck
		default:
			json.NewEncoder(w).Encode(map[string]string{"ok": "ordered"}) //nolint:errcheck
		}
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
		answer = strings.Join(strings.Fields(answer), "")
	}
	call("schedule", map[string]any{})
	if asked[0] != "GET /carrier/UA/schedule" {
		t.Errorf("the world was asked %v", asked)
	}
	for _, want := range []string{`"weekday":"Tuesday"`, `"off_today":2`, `"flights":4`, `"days":"13457"`, `"kind_of_day":"quiet"`, `"business":1.093`} {
		if !strings.Contains(answer, want) {
			t.Errorf("the answer of schedule does not have %s: %s", want, answer)
		}
	}
	call("act", map[string]any{"kind": "grow", "from": "ORD", "to": "DEN", "policy": "320", "count": 2, "days": "13457"})
	if want := map[string]any{"kind": "grow", "from": "ORD", "to": "DEN", "policy": "320", "count": float64(2), "days": "13457"}; !reflect.DeepEqual(sent, want) || asked[1] != "POST /carrier/UA/act" {
		t.Errorf("the order was sent as %v to %s, want %v", sent, asked[1], want)
	}
	call("aircraft", map[string]any{})
	for _, want := range []string{`"state":"heavycheck"`, `"days_left":9`, `"back_on_day":40`, `"spares_free":1`, `"heavy_checks":1`} {
		if !strings.Contains(answer, want) {
			t.Errorf("the answer of aircraft does not have %s: %s", want, answer)
		}
	}
	call("carrier_state", map[string]any{})
	if !strings.Contains(answer, `"off":1`) || strings.Contains(answer, "UA0003") || !strings.Contains(answer, "UA0001") {
		t.Errorf("the state counts 1 flight off and lists the other: %s", answer)
	}
	// What the night rules leave room for, before an order.
	call("growth", map[string]any{"from": "ORD", "to": "SNA", "type": "738", "daily": 12})
	if got := asked[len(asked)-1]; got != "GET /carrier/UA/growth?from=ORD&to=SNA&type=738&daily=12" {
		t.Errorf("the world was asked %s", got)
	}
	for _, want := range []string{`"fits":9`, `"night_room_min":60`, `SNAhasnotake-offfrom2200to0700`} {
		if !strings.Contains(answer, want) {
			t.Errorf("the answer of growth does not have %s: %s", want, answer)
		}
	}
	// Each tool's text says what the new fields are and what a model can do.
	texts := tools
	for tool, words := range map[string][]string{
		"schedule": {"off_today", "kind_of_day", "kind grow", "13457", "do not change"},
		"aircraft": {"heavy check", "days_left", "back_on_day", "spares_free", "answer spare"},
		"flights":  {"status off", "1 for Monday to 7 for Sunday"},
		"growth":   {"fits", "night_rules", "night_room_min", "is refused", "days (the digits 1 for Monday to 7 for Sunday)"},
	} {
		for _, w := range words {
			if !strings.Contains(texts[tool], w) {
				t.Errorf("the text of the tool %s does not say %q", tool, w)
			}
		}
	}
}

// A model is told what a flight that is off is, in each brief whose work
// has flights: it is not a cancellation, and a lever that names it is
// refused. The brief for the revenue desk says that the desk has the
// flights of today.
func TestTheBriefSaysWhatAFlightThatIsOffIs(t *testing.T) {
	for _, focus := range []string{"all", "ops"} {
		if work := focuses[focus].work; !strings.Contains(work, "not a cancellation") || !strings.Contains(work, "refused with its days") {
			t.Errorf("the brief %q does not say that a flight that is off is not a cancellation and that a lever on it is refused", focus)
		}
	}
	if work := focuses["rm"].work; !strings.Contains(work, "the desk has the flights of today") || !strings.Contains(work, "a day of a trial is a day like today") {
		t.Error("the brief for the revenue desk does not say that the desk and a trial have the flights of today")
	}
}
