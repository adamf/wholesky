package laws

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// door is a machine of 3 states for these tests: a door that is closed
// opens or is locked, an open door closes, and a locked door is unlocked.
func door() *Machine {
	return &Machine{Class: "door", Name: "a door", Start: "closed", Moves: []Move{
		{From: "closed", On: "open", To: "open", By: "open", Source: "the model"},
		{From: "open", On: "close", To: "closed", By: "close", Source: "the model"},
		{From: "closed", On: "lock", To: "locked", By: "lock", Needs: []string{"the key"}, Source: "the model"},
		{From: "locked", On: "unlock", To: "closed", By: "unlock", Needs: []string{"the key"}, Source: "the model"},
	}}
}

// A closed door that is opened is open. A locked door cannot be opened:
// the door stays locked, and the refusal says what the door is, what was
// asked, and that it can be unlocked.
func TestAMachineMovesByItsTableAndRefusesTheRest(t *testing.T) {
	m := door()
	if err := m.Sound(); err != nil {
		t.Fatal(err)
	}
	if to, err := m.Next("1", "closed", "open"); err != nil || to != "open" {
		t.Errorf("a closed door that is opened is %q (%v), want open", to, err)
	}
	to, err := m.Next("1", "locked", "open")
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("a locked door that is opened gave %v, want a refusal", err)
	}
	if to != "locked" {
		t.Errorf("a locked door that cannot open is %q, want locked", to)
	}
	if r.Class != "door" || r.Subject != "1" || r.Is != "locked" || r.Asked != "open" || fmt.Sprint(r.Can) != "[unlock]" {
		t.Errorf("the refusal is %+v, want a door 1 that is locked, was asked to open and can unlock", *r)
	}
	if got, want := r.Error(), "door 1 is locked and cannot open. It can: unlock."; got != want {
		t.Errorf("the refusal says %q, want %q", got, want)
	}
	// A refusal with the condition that did not hold.
	if got, want := m.Refuse("1", "closed", "lock", "the key is with the agent at gate 4").Error(),
		"door 1 is closed and cannot lock: the key is with the agent at gate 4. It can: open, lock."; got != want {
		t.Errorf("the refusal says %q, want %q", got, want)
	}
}

// The states are the start and then the others as the table has them: 3.
// A closed door can be locked or opened. No state of a door is an end. A
// machine with a state that nothing leaves has that state as its end, and
// a refusal there says that nothing more can be asked.
func TestTheStatesAndTheEndsOfAMachine(t *testing.T) {
	m := door()
	if got := fmt.Sprint(m.States()); got != "[closed open locked]" {
		t.Errorf("the states are %s, want [closed open locked]", got)
	}
	if got := fmt.Sprint(m.Can("closed")); got != "[lock open]" {
		t.Errorf("a closed door can %s, want [lock open]", got)
	}
	if got := m.Ends(); len(got) != 0 {
		t.Errorf("the ends of a door are %v, want none", got)
	}
	m.Moves = append(m.Moves, Move{From: "open", On: "take off its hinges", To: "gone", By: "unhinge", Source: "the model"})
	if got := fmt.Sprint(m.Ends()); got != "[gone]" {
		t.Errorf("the ends are %s, want [gone]", got)
	}
	_, err := m.Next("1", "gone", "open")
	if err == nil || !strings.HasSuffix(err.Error(), "Nothing can be asked of it.") {
		t.Errorf("a door that is gone and is opened gave %v, want a refusal that says nothing can be asked", err)
	}
	// A command is not an event. The wind slams an open door: the move has
	// no command, because no party asks it. An open door can be closed or
	// taken off its hinges, and a refusal there does not list the wind. A
	// move whose command has another name than its event is listed by the
	// command. 2 moves with 1 command list it 1 time.
	m.Moves = append(m.Moves, Move{From: "open", On: "slam in the wind", To: "closed", Source: "the model"},
		Move{From: "open", On: "be propped", To: "open", By: "wedge, close", Source: "the model"})
	if got := fmt.Sprint(m.Can("open")); got != "[be propped close slam in the wind take off its hinges]" {
		t.Errorf("the events of an open door are %s", got)
	}
	if got := fmt.Sprint(m.Asked("open")); got != "[close unhinge wedge]" {
		t.Errorf("the commands for an open door are %s, want [close unhinge wedge]", got)
	}
	if got, want := m.Refuse("1", "open", "lock", "").Error(), "door 1 is open and cannot lock. It can: close, unhinge, wedge."; got != want {
		t.Errorf("the refusal says %q, want %q", got, want)
	}
	m.Moves = []Move{{From: "closed", On: "rust", To: "stuck", Source: "the model"}}
	if got, want := m.Refuse("1", "closed", "open", "").Error(), "door 1 is closed and cannot open. Nothing can be asked of it."; got != want {
		t.Errorf("a door whose only move has no command: the refusal says %q, want %q", got, want)
	}
	if err := (&Machine{Class: "door", Name: "a door", Start: "closed", Moves: []Move{{From: "closed", On: "open", To: "open", By: "open\nnow", Source: "the model"}}}).Sound(); err == nil {
		t.Error("a command of 2 lines is sound")
	}
}

// A table that is not sound is not a machine: 2 moves for 1 state and 1
// event, a state that the start does not reach, a move with no source, a
// machine with no name.
func TestATableThatIsNotSound(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(m *Machine)
		want string
	}{
		{"2 moves", func(m *Machine) {
			m.Moves = append(m.Moves, Move{From: "closed", On: "open", To: "locked", Source: "the model"})
		}, `2 moves from "closed" on "open"`},
		{"not reached", func(m *Machine) {
			m.Moves = append(m.Moves, Move{From: "broken", On: "mend", To: "closed", Source: "the model"})
		}, `reaches "broken"`},
		{"no source", func(m *Machine) { m.Moves[1].Source = "" }, `from "open" on "close" has no source`},
		{"no name", func(m *Machine) { m.Name = "" }, "needs a class, a name and a start"},
		{"empty event", func(m *Machine) { m.Moves[0].On = "" }, "an empty state or event"},
	} {
		m := door()
		c.edit(m)
		if err := m.Sound(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: the table gave %v, want an error with %q", c.name, err, c.want)
		}
	}
}

// A machine is registered 1 time, and the machines come back by class and
// name. A table that is not sound, and a second machine with the class
// and the name of another, stop the program.
func TestTheRegisterOfTheMachines(t *testing.T) {
	registryMu.Lock()
	was := registry
	registry = nil
	registryMu.Unlock()
	defer func() {
		registryMu.Lock()
		registry = was
		registryMu.Unlock()
	}()

	b := door()
	b.Class, b.Name = "window", "a window"
	Register(b)
	a := Register(door())
	if a.Name != "a door" {
		t.Fatalf("Register gave back %q", a.Name)
	}
	var got []string
	for _, m := range Machines() {
		got = append(got, string(m.Class))
	}
	if fmt.Sprint(got) != "[door window]" {
		t.Errorf("the machines are %v, want [door window]", got)
	}
	stops := func(what string, f func()) {
		defer func() {
			if recover() == nil {
				t.Errorf("%s did not stop the program", what)
			}
		}()
		f()
	}
	stops("a second door", func() { Register(door()) })
	stops("a table that is not sound", func() {
		m := door()
		m.Name, m.Moves[0].Source = "another door", ""
		Register(m)
	})
}

// A move that is made is said with what the thing was, the event and what
// it is, and with the facts of the move. A move that the table does not
// have is not made: the caller has the refusal and no move.
func TestAMoveThatIsMadeSaysWhatChanged(t *testing.T) {
	m := door()
	d, err := m.Make("1", "closed", "lock", "by the agent at gate 4")
	if err != nil {
		t.Fatal(err)
	}
	if d != (Made{Class: "door", Subject: "1", Was: "closed", On: "lock", Is: "locked", What: "by the agent at gate 4"}) {
		t.Errorf("the move is %+v", d)
	}
	if got, want := d.String(), "door 1: lock, from closed to locked: by the agent at gate 4"; got != want {
		t.Errorf("the move says %q, want %q", got, want)
	}
	d, err = m.Make("1", "open", "close", "")
	if err != nil || d.String() != "door 1: close, from open to closed" {
		t.Errorf("a door that is closed says %q (%v)", d.String(), err)
	}
	d, err = m.Make("1", "locked", "open", "by the agent at gate 4")
	var r *Refusal
	if !errors.As(err, &r) || d != (Made{}) {
		t.Errorf("a locked door that is opened gave the move %+v and %v, want no move and a refusal", d, err)
	}
}
