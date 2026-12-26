package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/adamf/wholesky/internal/airline"
)

// leverWorld is a world that takes each lever and keeps its kind.
type leverWorld struct {
	mu   sync.Mutex
	acts []string
}

func (w *leverWorld) Carriers() []airline.CarrierInfo      { return []airline.CarrierInfo{{Code: "UA"}} }
func (w *leverWorld) Flights(string) []airline.FlightState { return nil }
func (w *leverWorld) Score(code string) airline.Scorecard  { return airline.Scorecard{Carrier: code} }
func (w *leverWorld) Clock() (pos float64, warp int)       { return 600, 30 }
func (w *leverWorld) Act(_ context.Context, _ string, a airline.Action) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.acts = append(w.acts, a.Kind)
	return "done: " + a.Kind, nil
}

func (w *leverWorld) kinds() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.acts, " ")
}

// model is 1 model's session of tools on a world.
type model struct {
	t    *testing.T
	sess *mcp.ClientSession
	ctx  context.Context
}

// call calls a tool and gives its answer as an object, or the text of the
// refusal.
func (m model) call(tool string, args map[string]any) (map[string]any, string) {
	m.t.Helper()
	res, err := m.sess.CallTool(m.ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return nil, err.Error()
	}
	body := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		return nil, body
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		m.t.Fatalf("%s did not answer an object: %s", tool, body)
	}
	return out, ""
}

// ok calls a tool that must not be refused.
func (m model) ok(tool string, args map[string]any) map[string]any {
	m.t.Helper()
	out, refused := m.call(tool, args)
	if refused != "" {
		m.t.Fatalf("%s %v was refused: %s", tool, args, refused)
	}
	return out
}

// 2 models run 1 carrier through the tools, on the world's own server.
// The first takes United and gives pricing to the second. Each sets its
// own department to manual, reads its own decisions, answers them and
// uses its own levers. The world refuses each in the other's department:
// a mode, an answer and a lever. Both read who holds what.
func TestTwoModelsShareACarrierByRole(t *testing.T) {
	reg := airline.New(time.Minute)
	lw := &leverWorld{}
	mux := http.NewServeMux()
	(&airline.Server{Reg: reg, World: lw}).Routes(mux)
	world := httptest.NewServer(mux)
	defer world.Close()
	seatOf := func(name string) model {
		_, sess, ctx := listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, model: name})
		return model{t, sess, ctx}
	}
	ops, rm := seatOf("opus"), seatOf("sonnet")

	ops.ok("take_seat", map[string]any{"carrier": "UA", "holder": "the operations model"})
	gave := ops.ok("give_role", map[string]any{"holder": "the pricing model", "kind": "model", "model": "sonnet", "departments": []string{"pricing"}})
	token, _ := gave["token"].(string)
	if role := gave["role"].(map[string]any); token == "" || role["id"] != "r1" || role["holder"] != "the pricing model" {
		t.Fatalf("give_role answered %v", gave)
	}
	if _, refused := rm.call("take_role", map[string]any{"carrier": "UA", "token": "not a token"}); !strings.Contains(refused, "holds nothing of UA") {
		t.Errorf("a token of nothing took a role: %q", refused)
	}
	took := rm.ok("take_role", map[string]any{"carrier": "UA", "token": token})
	if took["role"] != "r1" || !reflect.DeepEqual(took["departments"], []any{"pricing"}) || took["holder"] != "the pricing model" {
		t.Errorf("take_role answered %v", took)
	}

	// Each sets its own department to manual.
	rm.ok("set_department", map[string]any{"department": "pricing", "manual": true})
	ops.ok("set_department", map[string]any{"department": "ops", "manual": true, "ask_from": 0})
	if _, refused := rm.call("set_department", map[string]any{"department": "ops", "manual": false}); !strings.Contains(refused, "the operations model holds ops, and the pricing model holds pricing") {
		t.Errorf("the pricing model set operations control: %q", refused)
	}
	if _, refused := ops.call("set_department", map[string]any{"department": "pricing", "manual": false}); !strings.Contains(refused, "the pricing model holds pricing") {
		t.Errorf("the operations model set pricing: %q", refused)
	}

	// The world asks 1 question of each department.
	answers := make(chan string, 2)
	for dept, title := range map[string]string{"pricing": "a rival cut a fare", "ops": "UA1 will leave 95 minutes late"} {
		go func() {
			answers <- dept + "=" + reg.Ask(context.Background(), airline.Decision{Carrier: "UA", Department: dept, Title: title,
				Options: []airline.Option{{Key: "yes"}, {Key: "no"}}, Default: "no"})
		}()
	}
	for wait := time.Now().Add(10 * time.Second); len(reg.Inbox("UA")) < 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("the world's 2 questions did not open")
		}
	}
	mine := func(m model, tool string) (id, dept string) {
		t.Helper()
		args := map[string]any{}
		if tool == "wait" {
			args["seconds"] = 1
		}
		list, _ := m.ok(tool, args)["decisions"].([]any)
		if len(list) != 1 {
			t.Fatalf("%s gives %d decisions, want the 1 of the model's own department: %v", tool, len(list), list)
		}
		d := list[0].(map[string]any)
		return d["id"].(string), d["department"].(string)
	}
	rmID, rmDept := mine(rm, "inbox")
	opsID, opsDept := mine(ops, "wait")
	if rmDept != "pricing" || opsDept != "ops" {
		t.Fatalf("the pricing model reads a decision of %s and the operations model 1 of %s", rmDept, opsDept)
	}
	if _, dept := mine(rm, "wait"); dept != "pricing" {
		t.Errorf("wait gives the pricing model a decision of %s", dept)
	}
	if _, refused := rm.call("decide", map[string]any{"id": opsID, "option": "yes"}); !strings.Contains(refused, "the operations model holds ops") {
		t.Errorf("the pricing model answered a decision of operations control: %q", refused)
	}
	if _, refused := ops.call("decide", map[string]any{"id": rmID, "option": "yes"}); !strings.Contains(refused, "the pricing model holds pricing") {
		t.Errorf("the operations model answered a decision of pricing: %q", refused)
	}
	rm.ok("decide", map[string]any{"id": rmID, "option": "yes"})
	ops.ok("decide", map[string]any{"id": opsID, "option": "no"})
	if got := map[string]bool{<-answers: true, <-answers: true}; !got["pricing=yes"] || !got["ops=no"] {
		t.Errorf("the world heard %v, want yes for pricing and no for ops", got)
	}

	// Each uses its own levers.
	rm.ok("act", map[string]any{"kind": "fares", "multiplier": 0.9})
	ops.ok("act", map[string]any{"kind": "cancel", "flight": "UA0001", "board": "ORD"})
	if _, refused := rm.call("act", map[string]any{"kind": "cancel", "flight": "UA0002", "board": "ORD"}); !strings.Contains(refused, "the operations model holds ops, and the pricing model holds pricing") {
		t.Errorf("the pricing model cancelled a flight: %q", refused)
	}
	if _, refused := ops.call("act", map[string]any{"kind": "fares", "multiplier": 1.2}); !strings.Contains(refused, "the pricing model holds pricing") {
		t.Errorf("the operations model moved the fares: %q", refused)
	}
	if _, refused := ops.call("reaccommodate", map[string]any{"policy": "any"}); refused != "" {
		t.Errorf("the operations model's lever of its own department was refused: %q", refused)
	}
	if _, refused := rm.call("reaccommodate", map[string]any{"policy": "own"}); !strings.Contains(refused, "the operations model holds ops") {
		t.Errorf("the pricing model set the reaccommodation: %q", refused)
	}
	if got := lw.kinds(); got != "fares cancel reaccommodate" {
		t.Errorf("the world was given the levers %q, want fares cancel reaccommodate", got)
	}
	rm.ok("note", map[string]any{"text": "I cut the fares by a tenth"})

	// Both read who holds what, and so does a model with no seat.
	for name, m := range map[string]model{"the pricing model": rm, "the operations model": ops, "a model with no seat": seatOf("haiku")} {
		st := m.ok("carrier_state", map[string]any{"carrier": "UA"})["seat"].(map[string]any)
		roles, _ := st["roles"].([]any)
		if st["holder"] != "the operations model" || len(roles) != 1 || roles[0].(map[string]any)["holder"] != "the pricing model" ||
			!reflect.DeepEqual(st["holds"], map[string]any{"pricing": "the pricing model"}) || roles[0].(map[string]any)["answered"] != 1.0 {
			t.Errorf("%s reads the seat as %v", name, st)
		}
	}

	// The pricing model gives its role back with release_seat. The seat
	// stays with the operations model, which then has pricing again.
	if out := rm.ok("release_seat", nil); out["ok"] != "the role is given back" {
		t.Errorf("release_seat with a role's token answered %v", out)
	}
	if s, held := reg.Seat("UA"); !held || len(s.Roles) != 0 {
		t.Fatalf("the seat after the role was given back: held %v, %+v", held, s)
	}
	ops.ok("act", map[string]any{"kind": "fares", "multiplier": 1})

	// A role that the seat's holder takes back ends, and its token with it.
	gave = ops.ok("give_role", map[string]any{"holder": "the pricing model", "kind": "model", "departments": []string{"pricing", "sales"}})
	rm.ok("take_role", map[string]any{"carrier": "UA", "token": gave["token"]})
	rm.ok("act", map[string]any{"kind": "fares", "multiplier": 0.95})
	ops.ok("take_back_role", map[string]any{"role": "r2"})
	if _, refused := rm.call("act", map[string]any{"kind": "fares", "multiplier": 0.8}); !strings.Contains(refused, "not held by this token") {
		t.Errorf("the model of a role that was taken back moved the fares: %q", refused)
	}

	// What a model reads about roles before it uses them.
	tools, _, _ := listTools(t, &seat{world: "http://unused", client: http.DefaultClient})
	for tool, words := range map[string][]string{
		"give_role":      {"hand the token to the other holder", "Only the holder of the seat gives a role", "seat.holds"},
		"take_back_role": {"the role ends"},
		"take_role":      {"the world refuses you in the others", "release_seat gives the role back"},
		"release_seat":   {"With the token of a role it gives the role back"},
		"act":            {"the holder of that department uses it", "Department pricing.", "Department ops."},
		"carrier_state":  {"roles, each with its id, holder, kind, departments", "holds, the holder of each department that was given"},
		"inbox":          {"the decisions of the departments that you hold"},
		"decide":         {"the holder of the decision's department answers it"},
		"set_department": {"you set the departments that you hold"},
	} {
		for _, w := range words {
			if !strings.Contains(tools[tool], w) {
				t.Errorf("the %s tool does not say %q", tool, w)
			}
		}
	}
	text, err := brief("UA", "", "rm", "", false, "")
	if err != nil || !strings.Contains(text, "call take_role with carrier UA and the token") || !strings.Contains(text, "another holder has the department") {
		t.Errorf("the brief does not say how a model takes a role: %v", err)
	}
}
