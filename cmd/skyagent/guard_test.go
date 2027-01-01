package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/adamf/wholesky/internal/airline"
)

// The guard for the next tool.
//
// It holds 3 things of each tool, from the tool's own schema, so that a
// tool or an argument that is added is held with no line of this file:
//
//  1. A call with an argument that the schema does not have is refused:
//     the schema takes no other property.
//  2. Each argument of the schema is read: a call with the argument asks
//     the world something else, or answers something else, than the call
//     without it. An argument that a handler takes and drops fails here.
//  3. The fields of the act tool are the fields of a lever, no more and no
//     fewer: a handler reads no field that the schema does not have,
//     because a handler has its arguments as the type that the schema is
//     made from, and the act tool sends on the fields that the schema let
//     through.
//
// TestNoLeverSaysDoneForAnArgumentThatIsNoValue, on a world that runs,
// holds the arguments of the levers: each field of each lever with a
// value that is no value is refused.

// toolSchema is the part of a tool's schema that the guard reads.
type toolSchema struct {
	Properties           map[string]struct{ Type any } `json:"properties"`
	Required             []string                      `json:"required"`
	AdditionalProperties any                           `json:"additionalProperties"`
}

func schemas(t *testing.T, sess *mcp.ClientSession, ctx context.Context) map[string]toolSchema {
	t.Helper()
	res, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]toolSchema{}
	for _, tl := range res.Tools {
		b, _ := json.Marshal(tl.InputSchema)
		var s toolSchema
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatalf("the schema of %s does not read: %v", tl.Name, err)
		}
		out[tl.Name] = s
	}
	return out
}

// typeOf is the JSON type of a property: the first that is not null.
func typeOf(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		for _, e := range x {
			if s, _ := e.(string); s != "" && s != "null" {
				return s
			}
		}
	}
	return ""
}

// recorder is a world that answers each route with the same small answer
// and keeps what it was asked.
type recorder struct {
	mu    sync.Mutex
	asked []string
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.asked = append(r.asked, req.Method+" "+req.URL.Path+"?"+req.URL.RawQuery+" "+strings.TrimSpace(string(body)))
	r.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case strings.HasSuffix(req.URL.Path, "/inbox"):
		// 1 open decision: wait answers at once.
		json.NewEncoder(w).Encode([]map[string]any{{"id": "d000001", "title": "a decision"}}) //nolint:errcheck
	case strings.HasSuffix(req.URL.Path, "/tape"):
		json.NewEncoder(w).Encode([]map[string]any{}) //nolint:errcheck
	case strings.Contains(req.URL.Path, "/export/"):
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("X-Export-Rows", "3")
		io.WriteString(w, "flight,from\nUA0117,ORD\nUA0118,DEN\nUA0119,ORD\n") //nolint:errcheck
	case strings.HasSuffix(req.URL.Path, "/state"):
		json.NewEncoder(w).Encode(map[string]any{"pos": 600, "flights": []map[string]any{ //nolint:errcheck
			{"flight": "UA0117", "from": "ORD", "to": "DEN", "std": "1200", "status": "scheduled"},
			{"flight": "UA0118", "from": "DEN", "to": "ORD", "std": "1500", "status": "scheduled"}}})
	case strings.HasSuffix(req.URL.Path, "/open"):
		json.NewEncoder(w).Encode(map[string]any{"mine": true, "role": "r1"}) //nolint:errcheck
	default:
		json.NewEncoder(w).Encode(map[string]any{"ok": "done", "token": "a token"}) //nolint:errcheck
	}
}

func (r *recorder) take() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := strings.Join(r.asked, "\n")
	r.asked = nil
	return out
}

// sampleArg is a value of an argument that is not the value of an
// argument that was not given.
func sampleArg(tool, name, typ string) any {
	switch tool + "." + name {
	case "audit.from", "audit.to":
		return "3"
	case "audit.kind":
		return "model"
	case "audit.act":
		return "lever"
	case "export.set":
		return "flights"
	case "export.format":
		return "jsonl"
	case "export.save":
		return "guard.csv"
	case "project.method":
		return "mc"
	case "recovery.event":
		return "closure"
	case "act.plan":
		return map[string]any{"name": "mine"}
	}
	if name == "carrier" {
		return "DL"
	}
	if name == "daily" {
		// 1 is the count of a call with no count.
		return 3
	}
	switch typ {
	case "integer", "number":
		return 1
	case "boolean":
		return true
	case "array":
		if tool == "project" && name == "events" {
			return []map[string]any{{"kind": "weather"}}
		}
		return []string{"ZZ9"}
	case "object":
		return map[string]any{"name": "mine"}
	}
	return "ZZ9"
}

// with is the arguments that an argument goes with: alone it is refused
// or is not of the call, and the guard then does not see that it is read.
var argGoesWith = map[string]map[string]any{
	"export.format":              {"set": "flights"},
	"export.rows":                {"set": "flights"},
	"export.world_day":           {"set": "flights"},
	"export.save":                {"set": "flights"},
	"set_department.ask_from":    {"manual": true},
	"rm_whatif.step":             {"brand": "BASIC"},
	"rm_whatif.against":          {"plan": map[string]any{"name": "mine"}},
	"take_back_role.departments": {"role": "r1"},
}

// notSeen is the arguments that change neither what the world is asked
// nor the answer on the recorder, each with the reason. An entry that is
// not needed fails the test, so the list stays true.
var notSeen = map[string]string{
	"wait.seconds": "it is the time that the tool waits when no decision is open, and the recorder has 1 open",
}

func TestEachArgumentOfEachToolIsRead(t *testing.T) {
	rec := &recorder{}
	world := httptest.NewServer(rec)
	defer world.Close()
	dir := t.TempDir()
	newSeat := func() *seat {
		return &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "UA", token: "tok", exportDir: dir}
	}
	_, sess, ctx := listTools(t, newSeat())
	all := schemas(t, sess, ctx)
	if len(all) < 45 {
		t.Fatalf("the guard read %d tools, and the seat has 45 or more", len(all))
	}
	var names []string
	for n := range all {
		names = append(names, n)
	}
	sort.Strings(names)
	answer := func(tool string, args map[string]any) string {
		// The tools that take or release a seat change the session: each
		// call of them has a session of its own, with no seat for the 2
		// that take one.
		sess, ctx := sess, ctx
		switch tool {
		case "take_seat", "take_role":
			_, sess, ctx = listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, exportDir: dir})
		case "release_seat":
			_, sess, ctx = listTools(t, newSeat())
		}
		rec.take()
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		said := ""
		if err != nil {
			said = "protocol: " + err.Error()
		} else {
			for _, c := range res.Content {
				if tc, ok := c.(*mcp.TextContent); ok {
					said += tc.Text
				}
			}
			said = fmt.Sprintf("error=%v %s", res.IsError, said)
		}
		return rec.take() + "\n=> " + said
	}
	seen := map[string]bool{}
	for _, tool := range names {
		s := all[tool]
		// 1. No other property.
		if s.AdditionalProperties != false {
			t.Errorf("the schema of %s takes a property that it does not name: a call with an argument that the tool does not know is not refused", tool)
		}
		if got := answer(tool, map[string]any{"an_argument_that_is_none": 1}); !strings.Contains(got, "an_argument_that_is_none") || !strings.HasSuffix(strings.SplitN(got, "\n=> ", 2)[0], "") || strings.Contains(strings.SplitN(got, "\n=> ", 2)[0], "/") {
			t.Errorf("%s with an argument that it does not know asked the world or was not refused:\n%s", tool, got)
		}
		// 2. Each argument is read.
		base := map[string]any{}
		for _, name := range s.Required {
			base[name] = sampleArg(tool, name, typeOf(s.Properties[name].Type))
		}
		var props []string
		for name := range s.Properties {
			props = append(props, name)
		}
		sort.Strings(props)
		for _, name := range props {
			key := tool + "." + name
			without, with := map[string]any{}, map[string]any{}
			for k, v := range base {
				without[k], with[k] = v, v
			}
			for k, v := range argGoesWith[key] {
				without[k], with[k] = v, v
			}
			delete(without, name)
			with[name] = sampleArg(tool, name, typeOf(s.Properties[name].Type))
			if answer(tool, without) != answer(tool, with) {
				seen[key] = true
				continue
			}
			if notSeen[key] == "" {
				t.Errorf("the argument %s of %s is not read: the call with it (%v) asks the world and answers as the call without it", name, tool, with[name])
			}
		}
	}
	for key, why := range notSeen {
		if seen[key] {
			t.Errorf("%s is in the list of the arguments that are not seen (%s), and the guard sees it: take it out", key, why)
		}
	}
	// 3. The fields of the act tool are the fields of a lever.
	lever := map[string]bool{}
	typ := reflect.TypeOf(airline.Action{})
	for i := 0; i < typ.NumField(); i++ {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		lever[name] = true
	}
	for name := range all["act"].Properties {
		if name != "carrier" && !lever[name] {
			t.Errorf("the act tool has the argument %s, and a lever has no such field: the world drops it", name)
		}
		delete(lever, name)
	}
	for name := range lever {
		t.Errorf("a lever has the field %s, and the act tool has no such argument: a model cannot give it", name)
	}
}
