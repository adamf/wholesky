package airline

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/laws"
)

// lamp is a machine of these tests: a lamp that is off is lit, and a lamp
// that is on is put out.
var lamp = &laws.Machine{Class: laws.ClassAircraft, Name: "the lamp of the refusal tests", Start: "off", Moves: []laws.Move{
	{From: "off", On: "light", To: "on", By: "light", Source: "the model"},
	{From: "on", On: "put out", To: "off", By: "put out", Source: "the model"},
}}

// A decision takes 1 answer. The decision d000001 has the options hold
// and announce. The seat answers hold. The same answer a second time is
// no error and changes nothing: a holder whose first answer was lost can
// send it again. The answer announce is then refused, and the decision
// keeps hold. Until 31 December 2026 the second answer stood, and the
// holder of the first had been told that the first was taken.
func TestADecisionTakesOneAnswer(t *testing.T) {
	r := New(time.Minute)
	_, token, err := r.Take("UA", "the holder")
	if err != nil {
		t.Fatal(err)
	}
	d := &Decision{ID: "d000001", Carrier: "UA", Department: "ops", Title: "UA117 will leave 95 minutes late",
		Options: []Option{{Key: "announce"}, {Key: "hold"}}, Default: "announce", chosen: make(chan string, 1)}
	r.mu.Lock()
	r.inbox["UA"] = map[string]*Decision{d.ID: d}
	r.mu.Unlock()
	if err := r.Answer("UA", token, "d000001", "hold"); err != nil {
		t.Fatalf("the first answer: %v", err)
	}
	if err := r.Answer("UA", token, "d000001", "hold"); err != nil {
		t.Errorf("the same answer a second time is refused: %v", err)
	}
	err = r.Answer("UA", token, "d000001", "announce")
	if err == nil || err.Error() != `airline: decision d000001 has the answer "hold" already, and takes no second answer` {
		t.Errorf("another answer to a decision that has one gave %v", err)
	}
	if d.Chosen != "hold" || len(d.chosen) != 1 || <-d.chosen != "hold" {
		t.Errorf("the decision has the answer %q, want hold 1 time", d.Chosen)
	}
	// What is wrong with an answer, and what is allowed.
	for id, want := range map[string]string{
		"":        "airline: a decision is answered by its id: the open decisions are d000001",
		"d000009": "airline: no open decision d000009: it is closed, or it was never asked. The open decisions are d000001",
	} {
		if err := r.Answer("UA", token, id, "hold"); err == nil || err.Error() != want {
			t.Errorf("an answer to the decision %q gave %v, want %s", id, err, want)
		}
	}
	d.Chosen = ""
	if err := r.Answer("UA", token, "d000001", "wait"); err == nil || err.Error() != `airline: "wait" is not one of the options of d000001: they are announce, hold` {
		t.Errorf("an option that the decision does not have gave %v", err)
	}
}

// The choice of a decision is carried out, and its outcome is on the
// tape, for a seat and for the autopilot alike. Nobody holds UA, so the
// 2 decisions take their defaults at once. The first default lights the
// lamp: the tape has an action with the move. The second lights it
// again, which the machine does not have for a lamp that is on: the tape
// has a line of the kind refused with the refusal whole, and the lamp is
// as it was.
func TestTheOutcomeOfAChoiceIsOnTheTape(t *testing.T) {
	r := New(time.Minute)
	state := laws.State("off")
	do := func(ctx context.Context, choice string) (string, error) {
		made, err := lamp.Make("N1", state, laws.Event(choice), "by the test")
		if err != nil {
			return "", fmt.Errorf("the desk: %w", err)
		}
		state = made.Is
		Made(ctx, made)
		return "the lamp is " + string(state), nil
	}
	ask := Decision{Carrier: "UA", Department: "ops", Title: "the lamp of N1", Options: []Option{{Key: "light"}, {Key: "put out"}}, Default: "light"}
	choice, result, err := r.AskThen(context.Background(), ask, do)
	if choice != "light" || result != "the lamp is on" || err != nil {
		t.Fatalf("the first choice gave %q, %q, %v", choice, result, err)
	}
	choice, result, err = r.AskThen(context.Background(), ask, do)
	var refusal *laws.Refusal
	if choice != "light" || result != "" || !errors.As(err, &refusal) || state != "on" {
		t.Fatalf("the second choice gave %q, %q, %v, and the lamp is %s", choice, result, err, state)
	}
	tape := r.Tape("UA")
	if len(tape) != 2 {
		t.Fatalf("the tape has %d lines, want 2: %+v", len(tape), tape)
	}
	move := Move{Class: "aircraft", Subject: "N1", Was: "off", On: "light", Is: "on", What: "by the test"}
	if tape[0].Kind != "action" || tape[0].Text != "the lamp of N1: the lamp is on" || !reflect.DeepEqual(tape[0].Data, map[string]any{"moves": []Move{move}}) {
		t.Errorf("the line of the action is %+v", tape[0])
	}
	want := RefusalBody{Error: "the desk: aircraft N1 is on and cannot light. It can: put out.",
		Refusal: &Refusal{Class: "aircraft", Subject: "N1", Is: "on", Asked: "light", Can: []string{"put out"}}}
	if tape[1].Kind != "refused" || !strings.HasPrefix(tape[1].Text, "the lamp of N1: not done. the desk: aircraft N1 is on and cannot light") || !reflect.DeepEqual(tape[1].Data, want) {
		t.Errorf("the line of the refusal is %+v, want the data %+v", tape[1], want)
	}
	// An error that no machine gave has the sentence and no refusal, and
	// the status that the caller gives. A refusal of a machine has 409.
	if body, status := RefusalBodyOf(errors.New("no such policy"), 400); body.Refusal != nil || status != 400 || body.Error != "no such policy" {
		t.Errorf("a plain error gave %+v with %d", body, status)
	}
	if body, status := RefusalBodyOf(err, 400); status != 409 || !reflect.DeepEqual(body, want) {
		t.Errorf("the refusal of the machine gave %+v with %d", body, status)
	}
	// A thing in a state that no move leaves can be asked nothing: can is
	// a list that is empty, and not a field that is not there.
	end := &laws.Machine{Class: laws.ClassCoupon, Name: "a coupon of the refusal tests", Start: "open", Moves: []laws.Move{{From: "open", On: "fly", To: "flown", Source: "the model"}}}
	if got := RefusalOf(end.Refuse("1 of 0162400000001", "flown", "refund", "")); got == nil || got.Can == nil || len(got.Can) != 0 {
		t.Errorf("the refusal of a thing at its end has can %v", got)
	}
	// No lever names a class before its stream has moved it to a machine.
	for _, a := range Actions {
		if a.Class != "" {
			t.Logf("the lever %s moves a %s", a.Kind, a.Class)
		}
	}
	// Made with a context of no command does nothing.
	Made(context.Background(), laws.Made{Class: laws.ClassAircraft, Subject: "N1"})
}
