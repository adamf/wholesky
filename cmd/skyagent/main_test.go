package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The MCP server over a stand-in world: a client lists the tools, takes a
// seat (the token is kept and sent on every later call), reads the inbox
// and pulls a lever.
func TestToolsRunACarrierOverHTTP(t *testing.T) {
	var sawToken string
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/carriers.json":
			json.NewEncoder(w).Encode(map[string]any{"carriers": []map[string]any{{"code": "BA", "score": map[string]any{"score": 12.5}}}, "pos": 600, "warp": 6}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/take"):
			json.NewEncoder(w).Encode(map[string]any{"seat": map[string]any{"carrier": "BA"}, "token": "secret"}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/inbox"):
			sawToken = r.Header.Get("X-Seat-Token")
			json.NewEncoder(w).Encode([]map[string]any{{"id": "d1", "title": "BA117 late"}}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/act"):
			sawToken = r.Header.Get("X-Seat-Token")
			var a map[string]any
			json.NewDecoder(r.Body).Decode(&a) //nolint:errcheck
			if a["kind"] != "fares" {
				w.WriteHeader(400)
				json.NewEncoder(w).Encode(map[string]string{"error": "wrong kind"}) //nolint:errcheck
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"ok": "done", "result": "fares now ×1.10"}) //nolint:errcheck
		default:
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]string{"error": "no route " + r.URL.Path}) //nolint:errcheck
		}
	}))
	defer world.Close()

	s := &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}}
	srv := newServer(s)
	ct, st := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go srv.Run(ctx, st) //nolint:errcheck
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	sess, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	tools, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tl := range tools.Tools {
		names[tl.Name] = true
	}
	for _, want := range []string{"lobby", "take_seat", "carrier_state", "inbox", "set_department", "decide", "act", "tape", "weather", "release_seat", "pack", "claim", "unclaim", "register_node"} {
		if !names[want] {
			t.Errorf("no tool %s in %v", want, names)
		}
	}
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "lobby", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "12.5") {
		t.Fatalf("lobby: %+v %v", res, err)
	}
	if _, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "take_seat", Arguments: map[string]any{"carrier": "ba", "holder": "claude"}}); err != nil {
		t.Fatal(err)
	}
	res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "inbox", Arguments: map[string]any{}})
	if err != nil || res.IsError || sawToken != "secret" || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "BA117 late") {
		t.Fatalf("inbox: %+v %v token %q", res, err, sawToken)
	}
	res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "act", Arguments: map[string]any{"kind": "fares", "multiplier": 1.1}})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "1.10") {
		t.Fatalf("act: %+v %v", res, err)
	}
	// A world error comes back as a tool error, not a crash.
	res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "act", Arguments: map[string]any{"kind": "cancel", "flight": "BA0117"}})
	if err == nil && !res.IsError {
		t.Errorf("a refused action should be a tool error: %+v", res)
	}
}

// The compact state is the flights that a seat acts on: the ones that the
// day has touched and that have not landed, the gravest first, then the
// ones that leave in the next 3 hours. The clock is at 1000, minute 600,
// and the day has 14 flights. 9 are touched, and they come in this order:
// the cancellation, the crew that timed out, the slot and then the 3 that
// an airport stops (a hold at the gate for the runway, a hold for a night
// rule, and a landing at another airport), the crew on the extension, then
// the 2 delays: the one at 1700 that is still to leave, and then the flight
// in the air that left at 0930. 2 more leave before
// 1300. The other 3 are not shown: a flight that landed late, one that
// leaves at 1300, and one with a delay of 14 minutes at 1800. Every flight
// of a crewed world has a crew line, and "legal" on it does not make a
// flight one that the day touched.
func TestCompactStateShowsTheFlightsThatADayTouched(t *testing.T) {
	legal := "duty 1 of the tail's day · legal"
	row := func(flight, std, status string, delay float64, more map[string]any) map[string]any {
		m := map[string]any{"flight": flight, "std": std, "status": status, "delay_min": delay, "crew": legal}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	names := func(out map[string]any) string {
		var got []string
		for _, f := range out["flights"].([]any) {
			got = append(got, f.(map[string]any)["flight"].(string))
		}
		return strings.Join(got, " ")
	}
	flights := []any{
		row("UA1", "0900", "landed", 30, nil),
		row("UA2", "1030", "scheduled", 0, nil),
		row("UA3", "1400", "scheduled", 0, map[string]any{"crew": "duty 2 of the tail's day · timed out, reserves called at the base"}),
		row("UA4", "1500", "scheduled", 0, map[string]any{"crew": "duty 2 of the tail's day · legal on the two-hour extension"}),
		row("UA5", "1600", "cancelled", 0, map[string]any{"cancelled": "no aircraft"}),
		row("UA6", "1700", "scheduled", 15, nil),
		row("UA7", "1800", "scheduled", 14, nil),
		row("UA8", "1259", "scheduled", 0, nil),
		row("UA9", "1300", "scheduled", 0, nil),
		row("UA10", "0930", "departed", 20, nil),
		row("UA11", "2000", "scheduled", 0, map[string]any{"slot": "slot 12m (KORD arrivals)"}),
		row("UA12", "2100", "scheduled", 0, map[string]any{"gate_hold": 20.0}),
		row("UA13", "2110", "scheduled", 0, map[string]any{"night_hold": 60.0, "night_at": "SNA"}),
		row("UA14", "2120", "scheduled", 0, map[string]any{"divert": "ONT"}),
		// A crew that changes aircraft does not make its flight one that
		// the day touched: UA16 is not shown. UA15 waits 10 minutes for
		// such a crew, and is shown with the flights that an airport holds.
		row("UA15", "2130", "scheduled", 10, map[string]any{"crew_wait": 10.0, "crew": "duty 1 of the day of N1 · the crew comes off UA7 on N1, in at 2100 · legal"}),
		row("UA16", "2140", "scheduled", 0, map[string]any{"crew": "duty 1 of the day of N1 · the crew comes off UA7 on N1, in at 2100 · legal"}),
		// A crew that kept its aircraft leaves on time, and the day has
		// not touched its flight either: UA17 is not shown.
		row("UA17", "2150", "scheduled", 0, map[string]any{"crew_kept": "late", "crew": "duty 2 of the tail's day · its crew stayed with the aircraft: the crew that was to come off UA7 on N1, in at 2330, is more than 90 minutes late · legal"}),
		// A flight that waits for a gate where it lands leaves on time, and
		// so can a flight that is de-iced for fewer than 15 minutes: UA18
		// and UA19 are shown with the flights that an airport holds.
		row("UA18", "2200", "scheduled", 0, map[string]any{"gate_wait": 12.0}),
		row("UA19", "2210", "scheduled", 10, map[string]any{"deice": 10.0, "deiced": 1.0}),
		// A flight that goes to a remote stand at once waits for no gate,
		// and is shown with them: UA20.
		row("UA20", "2220", "scheduled", 0, map[string]any{"remote_stand": true, "bus": 15.0}),
		// A flight whose aircraft a tug took to a remote stand leaves 14
		// minutes late here, and is shown with them: UA21.
		row("UA21", "2230", "scheduled", 14, map[string]any{"stand": 15.0, "tow_at": "2200"}),
	}
	out := compactState(map[string]any{"pos": 600.0, "flights": flights})
	if got, want := names(out), "UA5 UA3 UA11 UA12 UA13 UA14 UA15 UA18 UA19 UA20 UA21 UA4 UA6 UA10 UA2 UA8"; got != want {
		t.Errorf("the compact state shows %s, want %s", got, want)
	}
	sum := out["flights_summary"].(map[string]any)
	by := sum["by_status"].(map[string]int)
	if sum["total"] != 21 || sum["touched"] != 14 || by["scheduled"] != 18 || by["landed"] != 1 || by["departed"] != 1 || by["cancelled"] != 1 {
		t.Errorf("the summary counts %v flights, %v touched, %v by status; want 21 and 14: 18 scheduled, 1 landed, 1 departed, 1 cancelled", sum["total"], sum["touched"], by)
	}
	if shown, _ := sum["shown"].(string); !strings.HasPrefix(shown, "14 of the 14 that the day has touched") || !strings.Contains(shown, "Then 2 that leave in the next three hours") {
		t.Errorf("the summary says %q, want 14 of 14 touched and 2 that leave", shown)
	}
}

// A day with more touched flights than the list holds keeps the gravest.
// 45 flights are 20 minutes late, 1 a minute from 1001 to 1045, and the
// last flight of the day, at 2359, is cancelled. Until 24 December 2026
// the list was the last 40 by time, and on a day with hundreds of delays
// the cancellations were not in it. The list is the cancellation and then
// the 39 delays that leave soonest, 1001 to 1039, and the summary counts
// all 46. A delayed flight that left at 0959 comes after every flight
// that is still to leave: with it the day has 47, and it is not shown.
func TestCompactStateKeepsTheGravestOfManyFlights(t *testing.T) {
	var flights []any
	flights = append(flights, map[string]any{"flight": "UA0959", "std": "0959", "status": "departed", "delay_min": 20.0})
	for i := 1; i <= 45; i++ {
		std := fmt.Sprintf("10%02d", i)
		flights = append(flights, map[string]any{"flight": "UA" + std, "std": std, "status": "scheduled", "delay_min": 20.0})
	}
	flights = append(flights, map[string]any{"flight": "UA2359", "std": "2359", "status": "cancelled", "delay_min": 0.0, "cancelled": "no aircraft"})
	out := compactState(map[string]any{"pos": 600.0, "flights": flights})
	shown := out["flights"].([]any)
	if len(shown) != 40 {
		t.Fatalf("the compact state shows %d flights, want 40", len(shown))
	}
	name := func(i int) string { return shown[i].(map[string]any)["flight"].(string) }
	if name(0) != "UA2359" || name(1) != "UA1001" || name(39) != "UA1039" {
		t.Errorf("the list begins %s, %s and ends %s; want the cancelled UA2359, then UA1001 to UA1039", name(0), name(1), name(39))
	}
	if sum := out["flights_summary"].(map[string]any); sum["touched"] != 47 || !strings.HasPrefix(sum["shown"].(string), "40 of the 47 that the day has touched") {
		t.Errorf("the summary: %v touched, %q; want 47 and 40 of the 47", sum["touched"], sum["shown"])
	}
}

// The economy tool's answer is in dollars, and says so: the other tools'
// money is in cents. The list of each aircraft is left out, and the
// lessors' offers are cut at 24.
func TestTheEconomyAnswerSaysItsUnit(t *testing.T) {
	var offers []any
	for range 30 {
		offers = append(offers, map[string]any{"type": "320", "rent_month": 260367.0})
	}
	out := compactEconomy(map[string]any{"day": 3.0, "fleet": map[string]any{"aircraft": 2.0, "tails": []any{"N1", "N2"}, "offers": offers}})
	if unit, _ := out["money_unit"].(string); !strings.HasPrefix(unit, "US dollars, not cents.") {
		t.Errorf("the economy answer gives its unit as %q, want US dollars", unit)
	}
	fleet := out["fleet"].(map[string]any)
	if _, has := fleet["tails"]; has || len(fleet["offers"].([]any)) != 24 || fleet["aircraft"] != 2.0 {
		t.Errorf("the fleet in the answer: tails %v, %d offers, %v aircraft; want no tails, 24 offers, 2 aircraft", has, len(fleet["offers"].([]any)), fleet["aircraft"])
	}
}

// A flight that was cancelled and put back is one that the day touched:
// the compact state shows it with the flights that the day changed, and a
// search for changed flights finds it.
func TestCompactStateShowsAFlightThatWasPutBack(t *testing.T) {
	legal := "duty 1 of the tail's day · legal"
	flights := []any{
		map[string]any{"flight": "UA1", "std": "2000", "status": "scheduled", "delay_min": 0.0, "crew": legal},
		map[string]any{"flight": "UA2", "std": "2100", "status": "scheduled", "delay_min": 0.0, "crew": legal, "reinstated": "cancelled and put back at 0900: 6 passengers stayed on it, 7 were moved and stay on their new flights"},
	}
	out := compactState(map[string]any{"pos": 600.0, "flights": flights})
	got := out["flights"].([]any)
	if len(got) != 1 || got[0].(map[string]any)["flight"] != "UA2" {
		t.Errorf("the compact state shows %v, want UA2 alone: UA1 leaves in more than 3 hours and the day has not touched it", got)
	}
	if sum := out["flights_summary"].(map[string]any); sum["touched"] != 1 {
		t.Errorf("the summary counts %v touched flights, want 1", sum["touched"])
	}
	found := findFlights(map[string]any{"flights": flights}, flightsArgs{Changed: true})
	if hit := found["flights"].([]any); len(hit) != 1 || hit[0].(map[string]any)["flight"] != "UA2" {
		t.Errorf("a search for the flights that the day changed finds %v, want UA2 alone", hit)
	}
}
