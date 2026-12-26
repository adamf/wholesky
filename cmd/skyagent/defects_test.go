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

// The defects through the tools, to the world. The aircraft tool gives the
// open defects of each aircraft as the world has them: the day by which
// each is closed and the legs of today that each stops. The levers defects
// and fix go through act with each of their fields. The state of a carrier
// lists a flight that waits at its gate for the work on a defect, and the
// texts of the tools say what each new field is and what a model can do
// about it.
func TestTheToolsOfTheDefects(t *testing.T) {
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
		case strings.HasSuffix(r.URL.Path, "/aircraft"):
			w.Write([]byte(`{"carrier":"UA","clock":"1200","out_of_place":[],"stranded":0,"ferries":[],"morning":[],"stations":["ORD"],"check_days":4,"check_hours":6,
				"checks":[{"tail":"N2","type":"738","at":"DEN","days_since_check":0,"days_left":3,"due":"a defect must be closed in the night to come","for_defect":true,"defect_days_left":0}],
				"spares":[],"spares_free":0,"heavy_checks":0,"heavy_days":21,
				"defects":{"world_day":7,"policy":{"fix":"limits","order":"due"},"policy_words":"a defect whose limit stops a later leg is fixed at the gate",
					"open":[{"id":"N2#5","tail":"N2","item":"22-11","ata_chapter":22,"title":"automatic landing system","category":"C","limit":"no landing with a runway visual range under 550 m",
						"found_day":5,"found_at":"DEN","due_day":15,"days_left":8,"work_min":120,"part":"ordered at DEN: at each station for a stand that begins on day 8 or later","night_at":"DEN","stops":["UA11 DEN-BOS 0600"]}],
					"closed":[{"id":"N1#7","tail":"N1","item":"25-21","ata_chapter":25,"title":"passenger seat","category":"C","found_day":7,"found":"0910","found_at":"ORD","due_day":17,"days_left":10,"work_min":60,
						"closed_at":"ORD","closed":"1010","cost":18000}],
					"found_today":1,"cost":18000,
					"list":[{"number":"22-11","title":"automatic landing system","category":"C","limits":{"min_rvr_m":550},"share":40,"work_min":120,"part":true,"part_cost":1500000,"limit":"no landing with a runway visual range under 550 m"}]}}`)) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/state"):
			w.Write([]byte(`{"carrier":"UA","pos":600,"flights":[
				{"flight":"UA0001","from":"ORD","to":"SFO","std":"0800","status":"departed","delay_min":80,"fix":80,"delay":"80m: work on a defect at the gate 80m"},
				{"flight":"UA0003","from":"ORD","to":"DEN","std":"2300","status":"scheduled"}]}`)) //nolint:errcheck
		default:
			json.NewEncoder(w).Encode(map[string]string{"ok": "done", "result": "the policy for defects is now: each defect is deferred (defer)"}) //nolint:errcheck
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
	call("aircraft", map[string]any{})
	if asked[0] != "GET /carrier/UA/aircraft" {
		t.Errorf("the world was asked %v", asked)
	}
	for _, want := range []string{`"world_day":7`, `"id":"N2#5"`, `"ata_chapter":22`, `"category":"C"`, `"due_day":15`, `"days_left":8`, `"work_min":120`,
		`"stops":["UA11DEN-BOS0600"]`, `"night_at":"DEN"`, `"part":"orderedatDEN:`, `"limit":"nolandingwitharunwayvisualrangeunder550m"`,
		`"closed_at":"ORD"`, `"cost":18000`, `"found_today":1`, `"policy":{"fix":"limits","order":"due"}`, `"for_defect":true`, `"defect_days_left":0`, `"share":40`} {
		if !strings.Contains(answer, want) {
			t.Errorf("the answer of aircraft does not have %s: %s", want, answer)
		}
	}
	// The 2 levers, each with its fields.
	call("act", map[string]any{"kind": "defects", "policy": "defer", "choice": "short"})
	if want := map[string]any{"kind": "defects", "policy": "defer", "choice": "short"}; !reflect.DeepEqual(sent, want) || asked[len(asked)-1] != "POST /carrier/UA/act" {
		t.Errorf("the lever defects was sent as %v to %s, want %v", sent, asked[len(asked)-1], want)
	}
	if !strings.Contains(answer, "eachdefectisdeferred(defer)") {
		t.Errorf("the answer of the lever does not say what the policy is now: %s", answer)
	}
	call("act", map[string]any{"kind": "fix", "tail": "N2", "unit": "22-11", "choice": "fix"})
	if want := map[string]any{"kind": "fix", "tail": "N2", "unit": "22-11", "choice": "fix"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the lever fix was sent as %v, want %v", sent, want)
	}
	// A flight that waits for the work on a defect is a flight that the day
	// has touched: the state lists it, and not the flight of 2300.
	call("carrier_state", map[string]any{})
	if !strings.Contains(answer, `"fix":80`) || !strings.Contains(answer, "UA0001") || strings.Contains(answer, "UA0003") {
		t.Errorf("the state of the carrier: %s", answer)
	}
	// Each tool's text says what the new fields are and what a model can do.
	for tool, words := range map[string][]string{
		"aircraft": {"defects has the defects", "world_day", "ata_chapter", "category: B is 3 days, C is 10 and D is 120", "due_day", "days_left", "over_interval", "work_min", "closes_tonight_at", "night_at",
			"stops (the legs of today that its limit stops", "act kind swap", "act kind retime", "closed_at", "maintenance line of your scorecard", "policy_words", "act (kind defects)", "act (kind fix, tail, unit)",
			"The hours of a stand do 1 thing at a time", "found_today", "for_defect", "defect_days_left", "share, in 1,000"},
		"flights": {"fix is the minutes that the flight waits at its gate for the work on a defect"},
		"act":     {"- defects (policy, choice, or the 2)", "limits fixes it at the gate when its limit stops a later leg", "short the defect with the least work", "- fix (tail, unit, optionally choice)", "Department maintenance", "unit the defect: its id, or the number of its item", "There is no longest wait"},
	} {
		for _, w := range words {
			if !strings.Contains(tools[tool], w) {
				t.Errorf("the text of the tool %s does not say %q", tool, w)
			}
		}
	}
	// The brief of a model that works operations says what the defects are.
	for _, focus := range []string{"all", "ops"} {
		text, err := brief("UA", "a model", focus, "", false, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []string{"defects", "act (kind defects)", "kind fix"} {
			if !strings.Contains(text, w) {
				t.Errorf("the brief for %s does not say %q", focus, w)
			}
		}
	}
}
