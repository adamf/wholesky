package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/laws"
)

// gate is a machine of these tests: a flight that is scheduled is
// cancelled, and a cancelled flight is put back.
var gate = &laws.Machine{Class: laws.ClassFlight, Name: "the gate of the refusal tests", Start: "scheduled", Moves: []laws.Move{
	{From: "scheduled", On: "cancel", To: "cancelled", By: "cancel", Source: "the model"},
	{From: "cancelled", On: "reinstate", To: "scheduled", By: "reinstate", Needs: []string{"45 minutes before the flight leaves"}, Source: "the model"},
}}

// gateWorld is a world of 1 flight, UA0117 from ORD, that changes only by
// the moves of gate.
type gateWorld struct {
	leverWorld
	state laws.State
}

func (w *gateWorld) Act(ctx context.Context, _ string, a airline.Action) (string, error) {
	const subject = "UA0117 from ORD"
	if a.Kind == "reinstate" && w.state == "cancelled" && a.Minutes < 45 {
		// The machine has the move, and its condition does not hold.
		return "", fmt.Errorf("the desk tried: %w", gate.Refuse(subject, w.state, "reinstate", fmt.Sprintf("it leaves in %d minutes, and a flight is put back 45 minutes before it leaves or sooner", a.Minutes)))
	}
	if a.Kind == "substitute" {
		// A lever that makes a move and then stops with an error that no
		// machine gave. The kind is a lever of the table: the server
		// refuses a kind that is none before the world has it.
		made, err := gate.Make(subject, w.state, "cancel", "")
		if err != nil {
			return "", err
		}
		w.state = made.Is
		airline.Made(ctx, made)
		return "", fmt.Errorf("the airport did not answer")
	}
	made, err := gate.Make(subject, w.state, laws.Event(a.Kind), a.Reason)
	if err != nil {
		return "", err
	}
	w.state = made.Is
	airline.Made(ctx, made)
	return made.String(), nil
}

func (w *gateWorld) Policy(string, airline.Action) (string, bool) {
	return "UA0117 " + string(w.state), true
}

// A command that the world refuses by the machine of a class of thing
// answers with the refusal whole, in 1 form in each tool: an error result
// with 1 object. error is the sentence. refusal has class, subject, is,
// asked, why and can. The world's own answer has the same 2 names, with
// the status 409.
//
// UA0117 is cancelled. A second cancel is a move that the machine does
// not have for a cancelled flight: the refusal has no why, and can is
// reinstate. A reinstate 30 minutes before the flight leaves is a move
// whose condition does not hold: why has the 30 and the 45. A reinstate
// with 60 minutes is made, and the answer says done with what changed.
func TestARefusalOfAMachineIsTheAnswerOfTheTool(t *testing.T) {
	reg := airline.New(time.Minute)
	gw := &gateWorld{state: "scheduled"}
	mux := http.NewServeMux()
	(&airline.Server{Reg: reg, World: gw}).Routes(mux)
	world := httptest.NewServer(mux)
	defer world.Close()
	st := &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}}
	_, sess, ctx := listTools(t, st)
	call := func(tool string, args map[string]any) (map[string]any, bool) {
		t.Helper()
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s %v: %v", tool, args, err)
		}
		if len(res.Content) != 1 {
			t.Fatalf("%s %v answered %d parts, want 1", tool, args, len(res.Content))
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &out); err != nil {
			t.Fatalf("%s %v did not answer an object: %s", tool, args, res.Content[0].(*mcp.TextContent).Text)
		}
		return out, res.IsError
	}
	if _, refused := call("take_seat", map[string]any{"carrier": "UA", "holder": "the model"}); refused {
		t.Fatal("the seat was not taken")
	}
	flight := map[string]any{"flight": "UA0117", "board": "ORD"}
	with := func(kind string, minutes int) map[string]any {
		args := map[string]any{"kind": kind}
		for k, v := range flight {
			args[k] = v
		}
		if minutes > 0 {
			args["minutes"] = minutes
		}
		return args
	}

	// The move is made: done, with the move, and with the value of the
	// lever before and after it.
	args := with("cancel", 0)
	args["reason"] = "no crew"
	done, refused := call("act", args)
	if want := map[string]any{"ok": "done", "result": "flight UA0117 from ORD: cancel, from scheduled to cancelled: no crew", "was": "UA0117 scheduled", "is": "UA0117 cancelled",
		"moves": []any{map[string]any{"class": "flight", "subject": "UA0117 from ORD", "was": "scheduled", "on": "cancel", "is": "cancelled", "what": "no crew"}}}; refused || !reflect.DeepEqual(done, want) {
		t.Fatalf("the cancel answered %v (an error: %v), want %v", done, refused, want)
	}

	// A move that the machine does not have.
	got, refused := call("act", with("cancel", 0))
	want := map[string]any{
		"error":   "flight UA0117 from ORD is cancelled and cannot cancel. It can: reinstate.",
		"refusal": map[string]any{"class": "flight", "subject": "UA0117 from ORD", "is": "cancelled", "asked": "cancel", "can": []any{"reinstate"}},
	}
	if !refused || !reflect.DeepEqual(got, want) {
		t.Errorf("the second cancel answered %v (an error: %v), want the refusal %v", got, refused, want)
	}
	if gw.state != "cancelled" {
		t.Errorf("a refused move changed the flight to %s", gw.state)
	}

	// A move whose condition does not hold, in an error that wraps it.
	got, refused = call("act", with("reinstate", 30))
	why := "it leaves in 30 minutes, and a flight is put back 45 minutes before it leaves or sooner"
	want = map[string]any{
		"error":   "the desk tried: flight UA0117 from ORD is cancelled and cannot reinstate: " + why + ". It can: reinstate.",
		"refusal": map[string]any{"class": "flight", "subject": "UA0117 from ORD", "is": "cancelled", "asked": "reinstate", "why": why, "can": []any{"reinstate"}},
	}
	if !refused || !reflect.DeepEqual(got, want) {
		t.Errorf("the early reinstate answered %v (an error: %v), want the refusal %v", got, refused, want)
	}

	// The world's own answer has the same 2 names, and the status 409.
	req, _ := http.NewRequest("POST", world.URL+"/carrier/UA/act", strings.NewReader(`{"kind":"cancel","flight":"UA0117","board":"ORD"}`))
	req.Header.Set("X-Seat-Token", st.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var body airline.RefusalBody
	if err := json.Unmarshal(raw, &body); err != nil || resp.StatusCode != http.StatusConflict || body.Refusal == nil ||
		!reflect.DeepEqual(*body.Refusal, airline.Refusal{Class: "flight", Subject: "UA0117 from ORD", Is: "cancelled", Asked: "cancel", Can: []string{"reinstate"}}) {
		t.Errorf("the world answered %d %s", resp.StatusCode, raw)
	}

	// A refusal that no machine gave has the sentence and no refusal.
	got, refused = call("decide", map[string]any{"id": "d000009", "option": "hold"})
	if _, has := got["refusal"]; !refused || has || !strings.Contains(fmt.Sprint(got["error"]), "no open decision d000009") {
		t.Errorf("a decision that is not open answered %v (an error: %v)", got, refused)
	}

	// The move with its condition: done.
	done, refused = call("act", with("reinstate", 60))
	if want := []any{map[string]any{"class": "flight", "subject": "UA0117 from ORD", "was": "cancelled", "on": "reinstate", "is": "scheduled"}}; refused || done["ok"] != "done" ||
		done["was"] != "UA0117 cancelled" || done["is"] != "UA0117 scheduled" || !reflect.DeepEqual(done["moves"], want) {
		t.Errorf("the reinstate answered %v (an error: %v)", done, refused)
	}

	// A lever that made a move and then stopped says the error and the
	// move, and no refusal of a machine.
	got, refused = call("act", with("substitute", 0))
	if want := (map[string]any{"error": "the airport did not answer",
		"moves": []any{map[string]any{"class": "flight", "subject": "UA0117 from ORD", "was": "scheduled", "on": "cancel", "is": "cancelled"}}}); !refused || !reflect.DeepEqual(got, want) {
		t.Errorf("the lever that stopped after a move answered %v (an error: %v), want %v", got, refused, want)
	}

	// The choice of a decision that the world cannot carry out. The seat
	// answers cancel for a flight that the world then finds cancelled: the
	// answer of decide has the refusal and says that the decision is
	// closed, and wait gives the line of the tape with the refusal whole.
	if _, refused := call("set_department", map[string]any{"department": "ops", "manual": true}); refused {
		t.Fatal("operations control is not manual")
	}
	gw.state = "cancelled"
	asked := make(chan string, 1)
	go func() {
		choice, _, _ := reg.AskThen(context.Background(), airline.Decision{Carrier: "UA", Department: "ops", Flight: "UA0117", Board: "ORD",
			Title: "UA117 ORD-DEN has no crew", Options: []airline.Option{{Key: "cancel", Label: "cancel the flight"}, {Key: "keep", Label: "keep it"}}, Default: "keep"},
			func(ctx context.Context, choice string) (string, error) {
				if choice == "keep" {
					return "kept", nil
				}
				return gw.Act(ctx, "UA", airline.Action{Kind: choice})
			})
		asked <- choice
	}()
	var id string
	for end := time.Now().Add(10 * time.Second); id == "" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if inbox := reg.Inbox("UA"); len(inbox) == 1 {
			id = inbox[0].ID
		}
	}
	got, refused = call("decide", map[string]any{"id": id, "option": "cancel"})
	want = map[string]any{
		"error":   "flight UA0117 from ORD is cancelled and cannot cancel. It can: reinstate.",
		"refusal": map[string]any{"class": "flight", "subject": "UA0117 from ORD", "is": "cancelled", "asked": "cancel", "can": []any{"reinstate"}},
		"decided": map[string]any{"id": id, "option": "cancel"},
	}
	if !refused || !reflect.DeepEqual(got, want) {
		t.Errorf("the answer to the decision was %v (an error: %v), want %v", got, refused, want)
	}
	if choice := <-asked; choice != "cancel" {
		t.Errorf("the world had the choice %q", choice)
	}
	waited, _ := call("wait", map[string]any{"seconds": 1})
	var line map[string]any
	events, _ := waited["events"].([]any)
	for _, e := range events {
		if m, _ := e.(map[string]any); m["kind"] == "refused" {
			line = m
		}
	}
	if line == nil || !reflect.DeepEqual(line["refusal"], want["refusal"]) || !strings.HasPrefix(fmt.Sprint(line["text"]), "UA117 ORD-DEN has no crew: not done. flight UA0117 from ORD is cancelled and cannot cancel") {
		t.Errorf("wait gave no line of the kind refused with the refusal whole: %v", events)
	}

	// A choice that the world carries out: the answer to the decision has
	// the words and the move.
	go func() {
		reg.AskThen(context.Background(), airline.Decision{Carrier: "UA", Department: "ops", Flight: "UA0117", Board: "ORD", //nolint:errcheck
			Title: "UA117 ORD-DEN can fly again", Options: []airline.Option{{Key: "reinstate", Label: "put it back"}, {Key: "keep", Label: "leave it"}}, Default: "keep"},
			func(ctx context.Context, choice string) (string, error) {
				return gw.Act(ctx, "UA", airline.Action{Kind: choice, Minutes: 60})
			})
	}()
	id = ""
	for end := time.Now().Add(10 * time.Second); id == "" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if inbox := reg.Inbox("UA"); len(inbox) == 1 {
			id = inbox[0].ID
		}
	}
	got, refused = call("decide", map[string]any{"id": id, "option": "reinstate"})
	if want := (map[string]any{"ok": "decided", "id": id, "option": "reinstate", "result": "flight UA0117 from ORD: reinstate, from cancelled to scheduled",
		"moves": []any{map[string]any{"class": "flight", "subject": "UA0117 from ORD", "was": "cancelled", "on": "reinstate", "is": "scheduled"}}}); refused || !reflect.DeepEqual(got, want) {
		t.Errorf("the answer to the second decision was %v (an error: %v), want %v", got, refused, want)
	}
	// wait gives the line of that action with its move.
	waited, _ = call("wait", map[string]any{"seconds": 1})
	line = nil
	events, _ = waited["events"].([]any)
	for _, e := range events {
		if m, _ := e.(map[string]any); m["kind"] == "action" && m["moves"] != nil {
			line = m
		}
	}
	if want := []any{map[string]any{"class": "flight", "subject": "UA0117 from ORD", "was": "cancelled", "on": "reinstate", "is": "scheduled"}}; line == nil || !reflect.DeepEqual(line["moves"], want) ||
		line["text"] != "UA117 ORD-DEN can fly again: flight UA0117 from ORD: reinstate, from cancelled to scheduled" {
		t.Errorf("wait gave no line of the action with its move: %v", events)
	}
	gw.state = "cancelled"

	// What a model reads before it calls says the form of each answer.
	texts, _, _ := listTools(t, &seat{world: world.URL, client: http.DefaultClient})
	for tool, words := range map[string][]string{
		"act": {"moves is each move that a thing made for the lever: class and subject", "was (its state before), on (the event), is (its state after) and what",
			"refusal is there when the thing cannot make the move in the state that it is in: class, subject, is (its state), asked (the event that was asked), why (the condition that did not hold, with its figures) and can",
			"A lever that such a refusal stops changed nothing", "An error with moves is a lever that made those moves and then stopped",
			"ok is no move in place of done, with a note, for a lever that moves a thing and told no move", "a call that names another carrier is refused"},
		"note":   {"The same note a second time within 2 minutes is not written again, and the answer is then noted already"},
		"decide": {"A decision takes 1 answer", "another option for a decision that has its answer is refused", "decided has the id and the option (the decision is closed, and takes no second answer)", "wait and tape then have what it did"},
		"wait":   {"A tape line of the kind refused is a move that the world tried for you and could not make", "A line of the kind action has moves"},
	} {
		for _, w := range words {
			if !strings.Contains(texts[tool], w) {
				t.Errorf("the %s tool does not say %q", tool, w)
			}
		}
	}

	// The brief of a seat says the form of a refusal.
	for _, focus := range []string{"all", "ops", "rm"} {
		said, err := brief("UA", "the model", focus, "", false, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []string{"A call that is refused answers with an object", "refusal is there when the thing cannot do what you asked in the state that it is in: is says its state, and can lists what can be asked of it now",
			"A lever that is done says what changed under moves, and under was and is"} {
			if !strings.Contains(said, w) {
				t.Errorf("the brief %s does not say %q", focus, w)
			}
		}
	}

	// The tools over HTTP give the same object, with the status 409.
	h, stop, err := toolsOverHTTP(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	over := httptest.NewServer(h)
	defer over.Close()
	resp, err = http.Post(over.URL+"/call/act", "application/json", strings.NewReader(`{"kind":"cancel","flight":"UA0117","board":"ORD"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || resp.StatusCode != http.StatusConflict || !reflect.DeepEqual(obj["refusal"], want["refusal"]) {
		t.Errorf("the tools over HTTP answered %d %s", resp.StatusCode, raw)
	}
	resp, err = http.Post(over.URL+"/call/decide", "application/json", strings.NewReader(`{"id":"d000009","option":"hold"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	obj = nil
	if err := json.Unmarshal(raw, &obj); err != nil || resp.StatusCode != http.StatusBadRequest || obj["refusal"] != nil || !strings.Contains(fmt.Sprint(obj["error"]), "no open decision d000009") {
		t.Errorf("a plain refusal over HTTP answered %d %s", resp.StatusCode, raw)
	}
	// A choice that the world took and could not carry out, for a cause
	// that no machine gave: the status is 409, and decided says that the
	// decision is closed.
	go func() {
		reg.AskThen(context.Background(), airline.Decision{Carrier: "UA", Department: "ops", Title: "UA117 ORD-DEN waits for a crew", //nolint:errcheck
			Options: []airline.Option{{Key: "call", Label: "call a reserve"}, {Key: "keep", Label: "wait"}}, Default: "keep"},
			func(context.Context, string) (string, error) { return "", fmt.Errorf("the roster did not answer") })
	}()
	id = ""
	for end := time.Now().Add(10 * time.Second); id == "" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if inbox := reg.Inbox("UA"); len(inbox) == 1 {
			id = inbox[0].ID
		}
	}
	resp, err = http.Post(over.URL+"/call/decide", "application/json", strings.NewReader(`{"id":"`+id+`","option":"call"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	obj = nil
	if err := json.Unmarshal(raw, &obj); err != nil || resp.StatusCode != http.StatusConflict || obj["refusal"] != nil || obj["error"] != "the roster did not answer" ||
		!reflect.DeepEqual(obj["decided"], map[string]any{"id": id, "option": "call"}) {
		t.Errorf("a choice that the world could not carry out answered %d %s over HTTP", resp.StatusCode, raw)
	}
}
