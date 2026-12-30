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

// The desk that solves the day through the tools: the recovery tool asks
// the world for the desk, for a plan of the day as it is and for a plan
// with an event, and the 2 levers are levers of act.
func TestTheToolsOfTheDeskThatSolvesTheDay(t *testing.T) {
	var asked []string
	var sent map[string]any
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		sent = nil
		if r.Method == "POST" {
			json.NewDecoder(r.Body).Decode(&sent) //nolint:errcheck
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": "done", "plan": map[string]any{"cost": 307000, "before": 5700000, "not_in_day": 7, //nolint:errcheck
			"count": map[string]any{"passengers": 183, "kept": 123}, "book": map[string]any{"read": "flights", "flights": 40, "unread": 15, "sold": 308, "in_parties": 218, "missing": 90, "whole": false}}})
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
	}
	call("recovery", map[string]any{})
	if !strings.Contains(answer, "307000") || !strings.Contains(answer, "5700000") {
		t.Errorf("the answer of recovery does not have the costs of the plan: %s", answer)
	}
	// The plan says how much of the book it was made from, and the tool
	// passes each figure on and says what it is.
	for _, want := range []string{`"unread":15`, `"missing":90`, `"sold":308`, `"in_parties":218`, `"whole":false`, `"read":"flights"`, `"not_in_day":7`, `"kept":123`, `"passengers":183`} {
		if !strings.Contains(strings.ReplaceAll(answer, " ", ""), want) {
			t.Errorf("the answer of recovery does not have %s of the plan's book: %s", want, answer)
		}
	}
	for _, want := range []string{"book is how much of your book the plan was made from", "unread (flights whose bookings could not be read)", "missing (seats sold that are in no party)", "the desk carries no such plan out", "not_in_day is the passengers of bookings with no flight that has not landed", "passengers is the sum of kept, moved and no_seat"} {
		if !strings.Contains(tools["recovery"], want) {
			t.Errorf("the recovery tool does not say %q", want)
		}
	}
	call("recovery", map[string]any{"plan": true})
	call("recovery", map[string]any{"event": "closure", "airport": "ORD", "in": 60, "duration": 180})
	call("recovery", map[string]any{"event": "rate", "airport": "ORD", "rate": 20, "seconds": 10})
	want := []string{"GET /carrier/UA/recovery", "GET /carrier/UA/recovery?plan=1", "GET /carrier/UA/recovery?airport=ORD&duration=180&event=closure&in=60",
		"GET /carrier/UA/recovery?airport=ORD&event=rate&rate=20&seconds=10"}
	if !reflect.DeepEqual(asked, want) {
		t.Errorf("the world was asked %v, want %v", asked, want)
	}
	call("act", map[string]any{"kind": "recovery", "policy": "passengers=2 cancels=0"})
	if want := map[string]any{"kind": "recovery", "policy": "passengers=2 cancels=0"}; !reflect.DeepEqual(sent, want) || asked[4] != "POST /carrier/UA/act" {
		t.Errorf("the world was sent %v to %s, want %v", sent, asked[4], want)
	}
	call("act", map[string]any{"kind": "solve"})
	if want := map[string]any{"kind": "solve"}; !reflect.DeepEqual(sent, want) {
		t.Errorf("the world was sent %v, want %v", sent, want)
	}
	// The act tool says what each lever does and what its policy takes.
	for _, want := range []string{"- recovery (policy)", "- solve", "passengers=, cost= and morning=", "weights from 0 to 10", "cancels= is the most flights", "with no question to you", "auto=off has it solve only when you pull the lever solve", "The recovery tool shows a plan and carries nothing out", "Department ops"} {
		if !strings.Contains(tools["act"], want) {
			t.Errorf("the act tool does not say %q", want)
		}
	}
	// The briefs tell a model of the desk, of its tool and of its 2 levers.
	for _, focus := range []string{"all", "ops"} {
		b, err := brief("UA", "", focus, "", false, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"recovery", "kind recovery", "kind solve", "a closure or a rate"} {
			if !strings.Contains(b, want) {
				t.Errorf("the brief %s does not name %q", focus, want)
			}
		}
	}
}

// The recovery tool says what each field of the world's answer means, with
// its unit. The fields are read from the source of the answer, so a field
// that is added there and not here fails the test.
func TestTheRecoveryToolNamesEachFieldOfTheDesk(t *testing.T) {
	tools, _, _ := listTools(t, &seat{world: "http://unused", client: http.DefaultClient})
	src, err := os.ReadFile("../../internal/airline/recovery.go")
	if err != nil {
		t.Fatal(err)
	}
	tags := regexp.MustCompile("json:\"([a-z_]+)").FindAllStringSubmatch(string(src), -1)
	if len(tags) < 60 {
		t.Fatalf("found %d fields of the recovery desk in the source; the test is not reading them", len(tags))
	}
	for _, m := range tags {
		if !regexp.MustCompile(`\b` + m[1] + `\b`).MatchString(tools["recovery"]) {
			t.Errorf("the recovery tool does not say what %s is", m[1])
		}
	}
	for _, unit := range []string{"minutes (min)", "US cents", "milliseconds"} {
		if !strings.Contains(tools["recovery"], unit) {
			t.Errorf("the recovery tool does not say the unit %q", unit)
		}
	}
}
