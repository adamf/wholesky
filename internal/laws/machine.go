package laws

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// The machines of the classes of things.
//
// The world has classes of things: a flight, an aircraft, a crew member, a
// passenger's coupon, the seats of a cabin, a slot, a sum of money that
// carriers share. A thing of a class is in 1 state at a time. An event
// moves it to another state, and the moves of the table of its class are
// the only moves that exist. Each move has the conditions that it needs,
// and the place where the world outside has the rule: a regulation, a
// resolution, a manual.
//
// The code that changes a thing asks its machine first. A change that the
// table does not have is refused, and the refusal says what the thing is,
// what was asked, why it cannot be, and what can be asked. That refusal is
// the answer of the command: a command cannot say "done" for a move that
// the machine did not make.
//
// Until 31 December 2026 the simulator had no such tables. Each command
// and each desk changed the fields of a flight, an aircraft or a crew by
// its own rule, and a state that no airline can be in was reached by 2
// rules that each looked right: an aircraft at 2 airports, a flight that
// left before the minute of the decision, a crew on 2 flights, a
// cancelled flight with more passengers moved than it had.

// Class is a class of thing that has a machine.
type Class string

// The classes.
const (
	// ClassFlight is 1 leg of 1 day: a flight with passengers, or a
	// ferry.
	ClassFlight Class = "flight"
	// ClassAircraft is 1 aircraft.
	ClassAircraft Class = "aircraft"
	// ClassCrew is 1 crew member.
	ClassCrew Class = "crew member"
	// ClassCoupon is the right of 1 passenger to 1 leg, and its money.
	ClassCoupon Class = "coupon"
	// ClassCabin is the seats of 1 cabin of 1 flight, and of each class
	// that sells from them.
	ClassCabin Class = "cabin"
	// ClassSlot is 1 time at a runway or an airport that a programme of
	// the flow gives a flight.
	ClassSlot Class = "slot"
	// ClassShare is a sum of money that 2 or more parties have a part
	// of: a fare over 2 carriers, a pool of a joint venture, an agency's
	// sale.
	ClassShare Class = "share"
	// ClassNotice is what 1 party knows of 1 flight: the time that it was
	// told, and whether it was told that the flight does not fly.
	ClassNotice Class = "notice"
)

// State is a state of a thing, and Event what moves it.
type (
	State string
	Event string
)

// Move is 1 move of a machine: a thing in From that has the event On is
// then in To.
type Move struct {
	From State
	On   Event
	To   State
	// By is the command by which a party asks the move: the name that the
	// party gives to ask it. It is empty for a move that no party asks,
	// and that happens by itself. It is 1 line. When more than 1 command
	// asks the move, By has each of them, with a comma and a space
	// between.
	By string
	// Needs is the conditions of the move, each in a few words. The code
	// of the class checks them with the facts of the thing, and a refusal
	// names the one that did not hold.
	Needs []string
	// Source is where the world outside has this move: a regulation, a
	// resolution, a manual, with the part. "the model" is a move that is
	// the simulator's own, and the docs say why it has it.
	Source string
}

// Machine is the states of a class of thing and the moves between them.
type Machine struct {
	Class Class
	// Name says which machine of the class this is: "the day of a
	// flight", "a duty of a crew member".
	Name string
	// Start is the state of a new thing.
	Start State
	Moves []Move
}

// Move is the move of a state on an event.
func (m *Machine) Move(from State, on Event) (Move, bool) {
	for _, mv := range m.Moves {
		if mv.From == from && mv.On == on {
			return mv, true
		}
	}
	return Move{}, false
}

// Next is the state of a thing after an event. A move that the machine
// does not have gives a *Refusal, and the thing stays as it is. subject
// names the thing in the refusal.
func (m *Machine) Next(subject string, from State, on Event) (State, error) {
	if mv, ok := m.Move(from, on); ok {
		return mv.To, nil
	}
	return from, m.Refuse(subject, from, on, "")
}

// Can is the events that a thing in a state can have, in the order of the
// alphabet.
func (m *Machine) Can(from State) []Event {
	var out []Event
	for _, mv := range m.Moves {
		if mv.From == from {
			out = append(out, mv.On)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// States is each state of the machine: the start, then the others in the
// order of the table.
func (m *Machine) States() []State {
	seen := map[State]bool{m.Start: true}
	out := []State{m.Start}
	for _, mv := range m.Moves {
		for _, s := range []State{mv.From, mv.To} {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// Ends is the states that no move leaves.
func (m *Machine) Ends() []State {
	var out []State
	for _, s := range m.States() {
		if len(m.Can(s)) == 0 {
			out = append(out, s)
		}
	}
	return out
}

// Asked is the commands that a party can give for a thing in a state: the
// commands of the moves from the state that have one, in the order of the
// table, each 1 time. An event is not a command. A move that no party
// asks has none, and a command can have another name than its event.
func (m *Machine) Asked(from State) []string {
	var out []string
	seen := map[string]bool{}
	for _, mv := range m.Moves {
		if mv.From != from || mv.By == "" {
			continue
		}
		for _, by := range strings.Split(mv.By, ", ") {
			if by = strings.TrimSpace(by); by != "" && !seen[by] {
				seen[by] = true
				out = append(out, by)
			}
		}
	}
	return out
}

// Refuse is the refusal of an event for a thing in a state. why is 1
// sentence with the figures of the condition that did not hold, or empty
// when the machine has no such move at all.
func (m *Machine) Refuse(subject string, is State, asked Event, why string) *Refusal {
	return &Refusal{Class: m.Class, Subject: subject, Is: is, Asked: asked, Why: why, Can: m.Asked(is)}
}

// Sound reports what is wrong with the table: a name that is empty, 2
// moves for 1 state and 1 event, a state that no chain of moves reaches
// from the start, a move with no source, a command of a move that is more
// than 1 line.
func (m *Machine) Sound() error {
	if m.Class == "" || m.Name == "" || m.Start == "" {
		return fmt.Errorf("laws: a machine needs a class, a name and a start: %q, %q, %q", m.Class, m.Name, m.Start)
	}
	type key struct {
		from State
		on   Event
	}
	seen := map[key]bool{}
	for _, mv := range m.Moves {
		if mv.From == "" || mv.On == "" || mv.To == "" {
			return fmt.Errorf("laws: %s: a move has an empty state or event: %q on %q to %q", m.Name, mv.From, mv.On, mv.To)
		}
		if mv.Source == "" {
			return fmt.Errorf("laws: %s: the move from %q on %q has no source", m.Name, mv.From, mv.On)
		}
		if strings.ContainsAny(mv.By, "\n\r") {
			return fmt.Errorf("laws: %s: the command of the move from %q on %q is more than 1 line", m.Name, mv.From, mv.On)
		}
		k := key{mv.From, mv.On}
		if seen[k] {
			return fmt.Errorf("laws: %s: 2 moves from %q on %q", m.Name, mv.From, mv.On)
		}
		seen[k] = true
	}
	reached := map[State]bool{m.Start: true}
	for grew := true; grew; {
		grew = false
		for _, mv := range m.Moves {
			if reached[mv.From] && !reached[mv.To] {
				reached[mv.To], grew = true, true
			}
		}
	}
	for _, s := range m.States() {
		if !reached[s] {
			return fmt.Errorf("laws: %s: no chain of moves reaches %q from %q", m.Name, s, m.Start)
		}
	}
	return nil
}

// Made is 1 move that a thing made. It is what a command that the world
// carried out says: a command says "done" with the moves that were made,
// and a command that made no move does not say it.
type Made struct {
	Class   Class
	Subject string
	// Was is the state before the move, On the event, and Is the state
	// after it.
	Was State
	On  Event
	Is  State
	// What is the facts of the move in a few words with their figures:
	// the aircraft that came, the minutes, the flight that the passenger
	// now holds. It is empty when the 2 states say it all.
	What string
}

func (d Made) String() string {
	s := fmt.Sprintf("%s %s: %s, from %s to %s", d.Class, d.Subject, d.On, d.Was, d.Is)
	if d.What != "" {
		s += ": " + d.What
	}
	return s
}

// Make is Next for a caller that tells a seat what happened: the move
// that was made with its facts, or the refusal.
func (m *Machine) Make(subject string, from State, on Event, what string) (Made, error) {
	to, err := m.Next(subject, from, on)
	if err != nil {
		return Made{}, err
	}
	return Made{Class: m.Class, Subject: subject, Was: from, On: on, Is: to, What: what}, nil
}

// Refusal is why a thing cannot do what was asked. It is an error, and it
// is the answer of a command that the world refused.
type Refusal struct {
	Class   Class
	Subject string
	// Is is the state that the thing is in, and Asked the event that was
	// asked of it.
	Is    State
	Asked Event
	// Why is the condition that did not hold, with its figures. It is
	// empty when a thing in that state has no such move.
	Why string
	// Can is the commands that a party can give for the thing in its
	// state (Machine.Asked). It is empty when no move from the state has
	// a command.
	Can []string
}

// Named is a thing in words that a sentence can begin with. A subject that
// is a name has its class word before it: "flight UA0117 from ORD",
// "aircraft N1". A subject that begins with an article names its thing
// itself, and has no class word: "the slot of LH0511 from OUT", "a reserve
// crew of LGW for U20021 from BFS". Until 1 January 2027 each subject had
// the class word, and a refusal began "slot the slot of", "crew member a
// reserve crew of" or "coupon the passengers of".
func Named(class Class, subject string) string {
	for _, article := range []string{"the ", "a ", "an ", "each "} {
		if strings.HasPrefix(subject, article) {
			return subject
		}
	}
	return string(class) + " " + subject
}

func (r *Refusal) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s is %s and cannot %s", Named(r.Class, r.Subject), r.Is, r.Asked)
	if r.Why != "" {
		b.WriteString(": " + r.Why)
	}
	b.WriteString(". ")
	if len(r.Can) == 0 {
		b.WriteString("Nothing can be asked of it.")
		return b.String()
	}
	b.WriteString("It can: " + strings.Join(r.Can, ", ") + ".")
	return b.String()
}

var (
	registryMu sync.Mutex
	registry   []*Machine
)

// Register adds a machine to the machines of the world, and gives it
// back. A table that is not sound, or a second machine with the class and
// the name of another, stops the program: each test finds it.
func Register(m *Machine) *Machine {
	if err := m.Sound(); err != nil {
		panic(err)
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	for _, other := range registry {
		if other.Class == m.Class && other.Name == m.Name {
			panic(fmt.Sprintf("laws: 2 machines of the class %q have the name %q", m.Class, m.Name))
		}
	}
	registry = append(registry, m)
	return m
}

// Machines is each machine that was registered, by class and then by
// name. The docs of the laws are held against it.
func Machines() []*Machine {
	registryMu.Lock()
	defer registryMu.Unlock()
	out := append([]*Machine(nil), registry...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Class != out[j].Class {
			return out[i].Class < out[j].Class
		}
		return out[i].Name < out[j].Name
	})
	return out
}
