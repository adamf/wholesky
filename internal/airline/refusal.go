package airline

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/adamf/wholesky/internal/laws"
)

// The answer of a command that the world refused.
//
// A seat gives the world 2 kinds of command: a lever (POST
// /carrier/{carrier}/act) and the answer to a decision (POST
// /carrier/{carrier}/decide). The world makes each change as a move of
// the machine of a class of thing (internal/laws). A move that the
// machine does not have, or whose conditions do not hold, is a
// *laws.Refusal: what the thing is, what was asked, the condition that did
// not hold, and what can be asked. The code of the world returns that
// error, wrapped or not, and this file gives it to the seat whole.
//
// The answer has 1 form on each route of the server and in each tool of
// cmd/skyagent:
//
//	{"error": "flight BA0117 from LHR is cancelled and cannot cancel. It can: reinstate.",
//	 "refusal": {"class": "flight", "subject": "BA0117 from LHR", "is": "cancelled",
//	             "asked": "cancel", "why": "", "can": ["reinstate"]}}
//
// error is the sentence of the refusal. refusal is its fields, and it is
// there only when a machine refused the move. The status is 409 for a
// refusal of a machine, 403 for a holder who may not use the lever, and
// 400 for a call whose arguments are wrong. A machine that refuses a
// move changes nothing.
//
// The world says "done" with what it changed. The code of a lever that
// moves a thing of a class tells the command each move that it made, with
// Made and the context of the command. The answer of the lever is then
//
//	{"ok": "done", "result": "...",
//	 "moves": [{"class": "flight", "subject": "UA0117 from ORD", "was": "scheduled",
//	            "on": "cancel", "is": "cancelled", "what": "..."}]}
//
// A lever that sets a value and moves no thing of a class, such as a fare
// or a policy, has no moves. Its answer has was and is: the value that
// the lever sets before and after it, where the world can say it
// (Policies) and the 2 differ. An answer that has an error and moves is
// of a command that made those moves and then stopped.

// NoMove is the word of an answer in place of "done", for a lever that
// moves a thing of a class and whose code told no move. Each lever that
// names a class tells its moves, and a test of the tools holds each one
// to it on a world that runs: the word in an answer is a fault of the
// lever's code.
const NoMove = "no move"

// classWith is the field that makes a lever a move, for a lever that is
// 2 levers with 1 name. reaccommodate with a flight moves the passengers
// of that flight, and the server holds its answer to a move or a refusal.
// With no flight it sets the carrier's policy, which is a value: its
// answer is done with no move. The cure is a lever of its own for the
// policy, and this table is then empty.
var classWith = map[string]string{"reaccommodate": "flight"}

// movesAThing says a request for a lever is a move of a thing of the
// lever's class: the lever names a class, and the request has the field
// that makes it a move, where the lever has such a field.
func (a ActionInfo) movesAThing(raw map[string]json.RawMessage) bool {
	if a.Class == "" {
		return false
	}
	field, ok := classWith[a.Kind]
	return !ok || given(raw[field])
}

// Refusal is the refusal of a machine as a seat reads it. Class is the
// class of the thing and Subject its name. Is is the state that the thing
// is in, and Asked the event that was asked of it. Why is the condition
// that did not hold, with its figures: it is empty when a thing in that
// state has no such move. Can is the events that can be asked of the
// thing in its state: an empty list says that nothing more can be asked.
type Refusal struct {
	Class   string   `json:"class"`
	Subject string   `json:"subject"`
	Is      string   `json:"is"`
	Asked   string   `json:"asked"`
	Why     string   `json:"why,omitempty"`
	Can     []string `json:"can"`
}

// RefusalOf is the refusal of a machine that an error is or wraps, as a
// seat reads it. It is nil for an error that no machine gave.
func RefusalOf(err error) *Refusal {
	var r *laws.Refusal
	if !errors.As(err, &r) || r == nil {
		return nil
	}
	out := &Refusal{Class: string(r.Class), Subject: r.Subject, Is: string(r.Is), Asked: string(r.Asked), Why: r.Why, Can: []string{}}
	for _, e := range r.Can {
		out.Can = append(out.Can, string(e))
	}
	return out
}

// RefusalBody is the body of the answer to a command that the world refused.
// Decided is there when the command was the answer to a decision that
// the world took and then could not carry out: the decision is closed,
// and it takes no second answer. Moves is the moves that the world made
// for the command before it stopped: a refusal of a machine has none.
type RefusalBody struct {
	Error   string   `json:"error"`
	Refusal *Refusal `json:"refusal,omitempty"`
	Decided *Decided `json:"decided,omitempty"`
	Moves   []Move   `json:"moves,omitempty"`
}

// Move is 1 move that a thing of a class made for a command, as a seat
// reads it: the thing, the state that it was in, the event, the state
// that it is in, and the facts of the move in a few words.
type Move struct {
	Class   string `json:"class"`
	Subject string `json:"subject"`
	Was     string `json:"was"`
	On      string `json:"on"`
	Is      string `json:"is"`
	What    string `json:"what,omitempty"`
}

// moves is the moves that the world made for 1 command.
type moves struct {
	mu   sync.Mutex
	list []Move
}

type movesKey struct{}

// Collect gives the context of 1 command, and the function that gives
// the moves that the world made for it. The server makes one for each
// lever, and AskThen one for each choice.
func Collect(ctx context.Context) (context.Context, func() []Move) {
	m := &moves{}
	return context.WithValue(ctx, movesKey{}, m), func() []Move {
		m.mu.Lock()
		defer m.mu.Unlock()
		return append([]Move(nil), m.list...)
	}
}

// Made tells a command the moves that the world made for it: the answer
// of the command has them under moves. ctx is the context that the world
// has from the command: the context of World.Act, or of the function that
// AskThen calls. With another context Made does nothing, so the code of a
// move calls it for a seat and for the autopilot alike.
func Made(ctx context.Context, made ...laws.Made) {
	m, _ := ctx.Value(movesKey{}).(*moves)
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range made {
		m.list = append(m.list, Move{Class: string(d.Class), Subject: d.Subject, Was: string(d.Was), On: string(d.On), Is: string(d.Is), What: d.What})
	}
}

// Decided is a decision that is closed, and the option that closed it.
type Decided struct {
	ID     string `json:"id"`
	Option string `json:"option"`
}

// RefusalBodyOf is the answer for an error, and its status: 409 and the
// fields of the refusal when a machine refused the move, and else the
// status that the caller gives.
func RefusalBodyOf(err error, status int) (RefusalBody, int) {
	out := RefusalBody{Error: err.Error(), Refusal: RefusalOf(err)}
	if out.Refusal != nil {
		status = http.StatusConflict
	}
	return out, status
}

// Outcome is what the world did with the choice of a decision. Known is
// false when the world did not say: the decision was asked with Ask, or
// the work was not done when the answer went back. Err is why the world
// did not do it, and it is a *laws.Refusal when a machine refused.
type Outcome struct {
	Known  bool
	Result string
	// Moves is the moves that the world made for the choice.
	Moves []Move
	Err   error
}

// DecideWait is how long the answer to a decision waits for the world to
// carry the choice out, so that the answer has the outcome. The outcome
// of a longer work is on the tape.
var DecideWait = 10 * time.Second

// AskThen puts a decision to the seat as Ask does, and then carries the
// choice out with do. do has a context for Made, and gives what the world
// did in words, or the error that stopped it: a *laws.Refusal when a
// machine refused the move. The holder who answered has that outcome in
// the answer to the decision, and the tape has it for each reader: an
// action with the words and the moves, or a line of the kind refused with
// the refusal whole. An outcome with no words, no move and no error puts
// no line on the tape. AskThen gives back the choice with the outcome.
func (r *Registry) AskThen(ctx context.Context, d Decision, do func(ctx context.Context, choice string) (string, error)) (choice, result string, err error) {
	asked := r.ask(ctx, d, true)
	choice = asked.Chosen
	var made []Move
	if do != nil {
		doing, list := Collect(ctx)
		result, err = do(doing, choice)
		made = list()
	}
	r.mu.Lock()
	asked.outcome = Outcome{Known: true, Result: result, Moves: made, Err: err}
	if asked.done != nil {
		close(asked.done)
	}
	r.mu.Unlock()
	r.did(asked.Carrier, asked.Title, result, made, err)
	return choice, result, err
}

// Did puts on a carrier's tape what the world did with a command that no
// answer carries: a move that a desk tried for the carrier. A work that
// was done is an action with its words. A work that was refused is a line
// of the kind refused, with the body of the refusal as its data: the wait
// tool and the tape tool give it whole.
func (r *Registry) Did(carrier, what, result string, err error) {
	r.did(carrier, what, result, nil, err)
}

func (r *Registry) did(carrier, what, result string, made []Move, err error) {
	switch {
	case err != nil:
		body, _ := RefusalBodyOf(err, 0)
		body.Moves = made
		r.Emit(carrier, "refused", what+": not done. "+body.Error, body)
	case result != "" || len(made) > 0:
		var data any
		if len(made) > 0 {
			data = map[string]any{"moves": made}
		}
		r.Emit(carrier, "action", what+": "+result, data)
	}
}
