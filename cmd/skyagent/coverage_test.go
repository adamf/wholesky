package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/adamf/wholesky/internal/airline"
)

func jsonFields(t reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for i := 0; i < t.NumField(); i++ {
		name := strings.Split(t.Field(i).Tag.Get("json"), ",")[0]
		if name != "" && name != "-" {
			out[name] = t.Field(i).Type
		}
	}
	return out
}

// A lever the world has is a lever a model has. The act tool's arguments
// carry every field of an action, with the same type. The tool once left
// out from and to, so a model could not move the fares of one market or
// order a new service.
func TestTheActToolCarriesEveryFieldOfAnAction(t *testing.T) {
	tool, action := jsonFields(reflect.TypeOf(actArgs{})), jsonFields(reflect.TypeOf(airline.Action{}))
	if len(action) < 12 {
		t.Fatalf("an action has %d fields; the test is not reading them", len(action))
	}
	for name, typ := range action {
		got, ok := tool[name]
		if !ok {
			t.Errorf("an action's %q is not an argument of the act tool", name)
			continue
		}
		if got != typ {
			t.Errorf("an action's %q is a %s and the act tool's is a %s", name, typ, got)
		}
	}
	// Each field a lever's form asks for is one the tool takes.
	for _, a := range airline.Actions {
		for _, f := range a.Fields {
			if _, ok := tool[f.Name]; !ok {
				t.Errorf("the %s lever needs %q, which the act tool does not take", a.Kind, f.Name)
			}
		}
	}
}

func listTools(t *testing.T, s *seat) (map[string]string, *mcp.ClientSession, context.Context) {
	t.Helper()
	srv := newServer(s)
	ct, st := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	go srv.Run(ctx, st) //nolint:errcheck
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Close() })
	res, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, tl := range res.Tools {
		out[tl.Name] = tl.Description
	}
	return out, sess, ctx
}

// The tools' descriptions name every lever and every department, from the
// world's own lists.
func TestTheToolsDescribeEveryLeverAndDepartment(t *testing.T) {
	tools, _, _ := listTools(t, &seat{world: "http://unused", client: http.DefaultClient})
	for _, a := range airline.Actions {
		if !strings.Contains(tools["act"], "- "+a.Kind+" (") {
			t.Errorf("the act tool does not describe the %s lever", a.Kind)
		}
	}
	for _, d := range airline.Departments {
		if !strings.Contains(tools["set_department"], d.Key+" (") {
			t.Errorf("the set_department tool does not name the %s department", d.Key)
		}
	}
}

// The tool that lists the bookings of a cancelled flight says what the
// statuses of a coupon mean: a model reads the tickets as
// "5 x BA0100 E, 5 x new LH0902 F", and each letter is in the text with
// its meaning.
func TestTheReaccommodationToolSaysWhatACouponsStatusMeans(t *testing.T) {
	tools, _, _ := listTools(t, &seat{world: "http://unused", client: http.DefaultClient})
	for _, want := range []string{"(coupons)", "O open", "C checked in", "L lifted", "F flown", "A another carrier flies this coupon", "E exchanged", "R refunded",
		"bills you for it when it is F"} {
		if !strings.Contains(tools["reaccommodation"], want) {
			t.Errorf("the reaccommodation tool does not say %q", want)
		}
	}
}

// A market's fares, through the tool: from and to reach the world, and a
// field that was not given is not sent as an empty one.
func TestAMarketsFaresThroughTheActTool(t *testing.T) {
	var got map[string]any
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/act") {
			json.NewDecoder(r.Body).Decode(&got) //nolint:errcheck
		}
		json.NewEncoder(w).Encode(map[string]string{"ok": "done"}) //nolint:errcheck
	}))
	defer world.Close()
	_, sess, ctx := listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "UA", token: "tok"})
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "act", Arguments: map[string]any{"kind": "fares", "multiplier": 0.9, "from": "ORD", "to": "DEN"}})
	if err != nil || res.IsError {
		t.Fatalf("act: %v %+v", err, res)
	}
	want := map[string]any{"kind": "fares", "multiplier": 0.9, "from": "ORD", "to": "DEN"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the world was sent %v, want %v", got, want)
	}
	// A strategy's numbers may be 0, and a 0 that was given is sent.
	res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "act", Arguments: map[string]any{"kind": "strategy", "overbook": 0, "floor": ""}})
	if err != nil || res.IsError {
		t.Fatalf("act: %v %+v", err, res)
	}
	if v, ok := got["overbook"]; !ok || v != float64(0) {
		t.Errorf("an overbooking of 0 was not sent: %v", got)
	}
	if v, ok := got["floor"]; !ok || v != "" {
		t.Errorf("an empty floor was not sent: %v", got)
	}
	if _, ok := got["protect"]; ok {
		t.Errorf("a protection that was not given was sent: %v", got)
	}
	// The offer of a seat in front: a price of 0 and 0 days are sent, and
	// a field that was not given is not. A strategy for a cabin has the
	// cabin as class and an overflow of 0.
	got = nil
	res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "act", Arguments: map[string]any{"kind": "upgrades", "price": 0, "before": 0, "first": "standing"}})
	if err != nil || res.IsError {
		t.Fatalf("act: %v %+v", err, res)
	}
	want = map[string]any{"kind": "upgrades", "price": float64(0), "before": float64(0), "first": "standing"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the world was sent %v, want %v", got, want)
	}
	got = nil
	res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "act", Arguments: map[string]any{"kind": "strategy", "class": "C", "overbook": 1, "overflow": 0}})
	if err != nil || res.IsError {
		t.Fatalf("act: %v %+v", err, res)
	}
	want = map[string]any{"kind": "strategy", "class": "C", "overbook": float64(1), "overflow": float64(0)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the world was sent %v, want %v", got, want)
	}
}

// The tools say what the fields of the cabins mean, and what a model can
// do about each.
func TestTheToolsSayWhatTheCabinsAre(t *testing.T) {
	tools, _, _ := listTools(t, &seat{world: "http://unused", client: http.DefaultClient})
	for tool, words := range map[string][]string{
		"rm":            {"window.cabins", "W premium economy", "upgrades_sold", "upgrade_cents", "moved_down", "act (kind upgrades)", "act (kind oversold)", "up then down, up or stay", "overflow"},
		"rm_flight":     {"window.cabins", "upgrade_cents", "kind capacity, class the cabin"},
		"rm_whatif":     {"plan and against", "@C, DEN-ORD@W or 117/ORD@Y", "Each arm has cabins", "upgrade_cents"},
		"rm_trips":      {"Each trip is of 1 cabin", "each cabin has its own record of the trip", "bid_price is of the main cabin"},
		"flights":       {"cabins is the configuration", "F8C52W28Y216"},
		"aircraft":      {"C12Y138", "nearest cabin behind"},
		"carrier_state": {"moved_up and moved_down", "The cost line downgrades", "under UPG"},
		"act":           {"upgrades", "oversold", "check_in", "of the seats that the records expect empty"},
	} {
		for _, want := range words {
			if !strings.Contains(tools[tool], want) {
				t.Errorf("the %s tool does not say %q", tool, want)
			}
		}
	}
}

// toolFor says which tool gives a model each route of the world, or why
// a model has no use for the route. A route that is in the source and not
// here fails the test: whoever adds a route decides which it is.
var toolFor = map[string]string{
	"GET /carriers.json":                    "lobby",
	"GET /world.json":                       "world",
	"POST /carrier/{carrier}/take":          "take_seat",
	"POST /carrier/{carrier}/release":       "release_seat",
	"POST /carrier/{carrier}/roles":         "give_role",
	"POST /carrier/{carrier}/roles/back":    "take_back_role",
	"GET /carrier/{carrier}/state":          "carrier_state",
	"GET /carrier/{carrier}/inbox":          "inbox",
	"POST /carrier/{carrier}/departments":   "set_department",
	"POST /carrier/{carrier}/decide":        "decide",
	"POST /carrier/{carrier}/act":           "act",
	"POST /carrier/{carrier}/note":          "note",
	"GET /carrier/{carrier}/tape":           "tape",
	"GET /carrier/{carrier}/audit":          "audit",
	"GET /carrier/{carrier}/export":         "export",
	"GET /carrier/{carrier}/export/{file}":  "export",
	"GET /audit.json":                       "audit",
	"GET /audit/check.json":                 "- the operator's: the check of the audit's chain reads its whole file, and needs the world's key",
	"GET /audit":                            "- a page",
	"GET /audit/{carrier}":                  "- a page",
	"GET /carrier/{carrier}/crew":           "crew",
	"GET /carrier/{carrier}/crew/{id}":      "crew_member",
	"GET /carrier/{carrier}/noc":            "noc",
	"GET /carrier/{carrier}/aircraft":       "aircraft",
	"GET /carrier/{carrier}/flow":           "flow",
	"POST /carrier/{carrier}/noc/project":   "project",
	"GET /carrier/{carrier}/rm":             "rm",
	"GET /carrier/{carrier}/rm/flight":      "rm_flight",
	"POST /carrier/{carrier}/rm/whatif":     "rm_whatif",
	"GET /carrier/{carrier}/rm/trips":       "rm_trips",
	"GET /rm/{carrier}":                     "- a page",
	"GET /carrier/{carrier}/economy":        "economy",
	"GET /carrier/{carrier}/turn":           "turnaround",
	"GET /carrier/{carrier}/finance":        "finance",
	"GET /carrier/{carrier}/growth":         "growth",
	"GET /carrier/{carrier}/schedule":       "schedule",
	"GET /carrier/{carrier}/reaccom":        "reaccommodation",
	"GET /carrier/{carrier}/dispatch":       "dispatch",
	"GET /carrier/{carrier}/recovery":       "recovery",
	"GET /carrier/{carrier}/pack":           "pack",
	"POST /carrier/{carrier}/claim":         "claim",
	"POST /carrier/{carrier}/unclaim":       "unclaim",
	"POST /carrier/{carrier}/node":          "register_node",
	"GET /runs.json":                        "run",
	"GET /run/{id}":                         "- a run that is over, for the runs page",
	"GET /runs":                             "- a page",
	"POST /run/start":                       "- the operator's: starting a run needs the world's key",
	"POST /run/stop":                        "- the operator's",
	"POST /run/event":                       "- the operator's; a seat adds an event to the day with inject",
	"GET /dayplan.json":                     "weather",
	"GET /fares.json":                       "fares",
	"POST /noc/inject":                      "inject",
	"GET /carrier/{carrier}/events":         "- a stream; the wait tool asks the inbox and the tape in its place",
	"GET /carrier/{carrier}/open":           "- the count of open decisions for the bar of each page; inbox and wait give a model the decisions",
	"GET /carrier/{carrier}/recording.json": "- the run so far, for the replay page; the tape tool has its lines",
	"GET /recordings.json":                  "- the runs kept for replay, which a seat does not act on",
	"GET /recording/{id}":                   "- a kept run, for the replay page",
	"GET /replay/{id}":                      "- a page",
	"GET /ops/{$}":                          "- a page",
	"GET /ops/{carrier}":                    "- a page",
	"GET /noc/{carrier}":                    "- a page",
	"GET /{$}":                              "- a page",
	"GET /switch/{$}":                       "- a page",
	"GET /settlement.json":                  "- the settlement plan's files, after the day; not a seat's to act on",
	"GET /settlement/":                      "- a settlement file",
	"GET /billing.json":                     "- interline billing, after the day",
	"GET /billing/":                         "- an invoice file",
	"GET /ret/":                             "- an agency's sales report file",
	"GET /economy.json":                     "- the world's fuel price; the economy tool gives the carrier's view of it",
	"GET /agencies.json":                    "- the agencies' sales; the carrier's own are in carrier_state",
	"GET /ventures.json":                    "- the joint ventures' pools; the carrier's share is in carrier_state",
	"GET /invariants.json":                  "laws",
	"GET /carrier/{carrier}/times":          "times_held",
	"GET /carrier/{carrier}/line":           "aircraft",
	"GET /worlds.json":                      "- the worlds joined, an operator's concern",
	"GET /world/manifest.json":              "- the whole schedule, megabytes of it, for a world that joins",
	"POST /federation/world":                "- the handshake of 2 worlds",
	"POST /federation/register":             "- the control plane between machines",
	"POST /federation/token":                "- the control plane between machines",
	"POST /federation/event":                "- the control plane between machines",
	"PUT /federation/recording/{id}":        "- the control plane between machines",
	"GET /healthz":                          "- liveness",
}

// Every route of the world is a tool or is known not to be one.
func TestEveryRouteIsAToolOrIsKnownNotToBe(t *testing.T) {
	tools, _, _ := listTools(t, &seat{world: "http://unused", client: http.DefaultClient})
	pat := regexp.MustCompile(`HandleFunc\("((?:GET|POST|PUT|DELETE) /[^"]*)"`)
	seen := map[string]bool{}
	for _, dir := range []string{"../../internal/airline", "../../internal/sim"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no source in %s: %v", dir, err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range pat.FindAllSubmatch(src, -1) {
				route := string(m[1])
				if strings.Contains(route, "/shard/") {
					continue // one machine of a world to another
				}
				seen[route] = true
			}
		}
	}
	if len(seen) < 40 {
		t.Fatalf("found %d routes in the source; the test is not reading them", len(seen))
	}
	var missing []string
	for route := range seen {
		tool, ok := toolFor[route]
		switch {
		case !ok:
			missing = append(missing, route)
		case strings.HasPrefix(tool, "- "):
		case tools[tool] == "":
			t.Errorf("%s is given to models by the %s tool, and there is no such tool", route, tool)
		}
	}
	sort.Strings(missing)
	for _, route := range missing {
		t.Errorf("%s has no tool: add one, or say in toolFor why a model does not need it", route)
	}
	for route := range toolFor {
		if !seen[route] {
			t.Errorf("toolFor names %s, which is not a route of the world", route)
		}
	}
}
