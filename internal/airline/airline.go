// Package airline lets someone run one of the world's carriers. Every
// carrier flies on autopilot: the tenant answers sells, announces its
// delays, substitutes aircraft, rushes bags, and the day plan decides what
// its crews and slots do to it. A seat is a person or an agent taking a
// carrier over. Department by department they can switch the autopilot
// off; where it is off the simulation stops deciding and asks -- a
// decision with options, a default and a deadline -- and what comes back
// is what happens. Unanswered decisions fall to the default, so a slow
// player degrades into the autopilot, never into chaos. Levers are the
// actions a seat can pull at any time: cancel or retime a flight, swap the
// aircraft, close a booking class, move the fares, ask the Network Manager
// for a better slot, call reserves. The scorecard says how the day went in
// money and punctuality, against every other carrier's autopilot, which is
// the bar to beat.
//
// The seams are HTTP and JSON (a page for people, the same API for
// agents; cmd/skyagent wraps it as MCP tools) so the same carrier can be
// run by a human at the console, a model, or a script -- or handed between
// them mid-day.
package airline

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Department is one part of the airline the autopilot runs until told not to.
type Department struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	About string `json:"about"`
	// Autopilot is what the autopilot does in the department, and Decision
	// what the day asks the seat when the department is manual. A
	// department with no Decision has levers only: the day never asks,
	// and the seat acts when it chooses.
	Autopilot string `json:"autopilot"`
	Decision  string `json:"decision,omitempty"`
}

// Departments a seat can take off autopilot, and the 2 at the end that
// have levers and no decisions.
var Departments = []Department{
	{"ops", "Operations control", "delay announcements to distribution, cancellations and aircraft substitutions",
		"Announces a delay of 46 minutes or more to distribution 2 hours before departure, as a schedule message (ASM TIM). Puts a smaller aircraft on a flight whose aircraft goes technical after check-in opens.",
		"Announce this delay, or hold it. Substitute a smaller aircraft, or cancel."},
	{"crew", "Crew control", "the response to a crew that times out: reserves or cancellation",
		"Staffs each duty by name under the flight time limits (14 CFR 117). When a crew times out or calls in sick it uses a reserve on call at a crew base. With no reserve it cancels the flight.",
		"Cancel this flight, or bring in a standby crew. The standby crew is 90 minutes late and is paid half again."},
	{"slots", "Flow management", "the Network Manager's slots: accept them or request an improvement",
		"Takes each slot that the Network Manager gives a flight.",
		"Take this slot, or send a ready message (REA) for an earlier one."},
	{"pricing", "Pricing and revenue management", "the fares in each market, the classes on sale on each flight, and how far each cabin is overbooked",
		"Files fares 4 times a day and answers each rival's change: it matches a cut by a carrier of its own kind, and follows or refuses an increase. Sets each flight's class limits from the flight's own booking record, and overbooks the main cabin by its record of who came. The limits and the fares you set stand over these.",
		"A rival moved a fare in one of your markets: do what the desk would do, or hold your fares."},
	{"ground", "Ground and baggage", "bags left behind: rush them on the next flight or hold them for tomorrow",
		"Sends each bag that was left behind on the next flight over the sector.",
		"Rush these bags, or hold them for tomorrow and pay the claims."},
	{"noc", "Network operations centre", "a forecast disruption: absorb it, thin the schedule ahead of it, or bring in standby crews, with each choice's projected cost",
		"Flies the schedule into the forecast weather. In a world started with -noc-autopilot it projects the weather and acts on the cheapest policy.",
		"3 hours before weather reaches your stations: absorb it, thin the schedule by 15 % or 30 %, or bring in standby crews. Each choice has its projected cost."},
	{"labour", "Labour relations", "a union's proposal when an agreement is open: accept, counter or refuse",
		"At 06:00 it counters a union's open proposal at half of what the union asks.",
		"Accept the union's proposal, counter it, or refuse it."},
	{"network", "Network planning", "new services, and the answer in flights to a rival that enters a route from the hub",
		"When a weak rival begins a service from the hub it orders half as many flights again on that route, if they earn their cost.",
		"A rival entered a route from your hub: order a service, or do nothing. The autopilot no longer answers entrants for you."},
	{"sales", "Sales and distribution", "the channels the carrier sells in and what each costs it",
		"Keeps the carrier in the channels it sells in, on the terms it has.", ""},
	{"treasury", "Fuel and treasury", "the price the carrier pays for its fuel",
		"Keeps the fuel hedges the carrier has, and buys the rest at the day's price.", ""},
}

// departmentAsks reports whether the day puts decisions to a department's
// seat when it is manual.
func departmentAsks(key string) bool {
	for _, d := range Departments {
		if d.Key == key {
			return d.Decision != ""
		}
	}
	return false
}

func departmentKnown(key string) bool {
	for _, d := range Departments {
		if d.Key == key {
			return true
		}
	}
	return false
}

// Seat is who runs a carrier and which departments they have taken.
type Seat struct {
	Carrier string          `json:"carrier"`
	Holder  string          `json:"holder"`
	Since   time.Time       `json:"since"`
	Manual  map[string]bool `json:"manual"`
	// Answered and Defaulted count the seat's decisions.
	Answered  int `json:"answered"`
	Defaulted int `json:"defaulted"`
	// Recording is the id of the run being recorded for this seat.
	Recording string `json:"recording,omitempty"`
	// Kind says who holds the seat: a person, or a model. Model names the
	// model, as its runner gave it. Both are what the holder said when it
	// took the seat, and the world does not check them.
	Kind  string `json:"kind"`
	Model string `json:"model,omitempty"`
	token string // returned once, on Take
}

// Option is one way a decision can go; Cost is what the world thinks it
// costs, in cents, for the player's benefit.
type Option struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Cost  int64  `json:"cost,omitempty"`
}

// Decision is the simulation asking the seat something.
type Decision struct {
	ID         string    `json:"id"`
	Carrier    string    `json:"carrier"`
	Department string    `json:"department"`
	Flight     string    `json:"flight,omitempty"`
	Board      string    `json:"board,omitempty"`
	Title      string    `json:"title"`
	Detail     string    `json:"detail"`
	Options    []Option  `json:"options"`
	Default    string    `json:"default"`
	Opened     time.Time `json:"opened"`
	Deadline   time.Time `json:"deadline"`
	// Chosen is set once the decision is closed, and By says who: the seat
	// or the deadline.
	Chosen string `json:"chosen,omitempty"`
	By     string `json:"by,omitempty"`
	chosen chan string
}

// Event is one line of a carrier's tape: a decision opened or closed, an
// action taken, an incident the day threw.
type Event struct {
	At time.Time `json:"at"`
	// Pos is the sim clock at the event, in minutes of the day.
	Pos     float64 `json:"pos,omitempty"`
	Carrier string  `json:"carrier"`
	Kind    string  `json:"kind"`
	Text    string  `json:"text"`
	Data    any     `json:"data,omitempty"`
}

// Registry holds the seats, their inboxes and their tapes.
type Registry struct {
	// Window is how long a decision waits for the seat before the default,
	// in real time.
	Window time.Duration
	Now    func() time.Time

	// OnChange, when set, is called after a seat is taken, released or
	// changed, so the world can persist the seats.
	OnChange func()
	// Pos, when set, is the sim clock in minutes of the day; every tape
	// line and sample carries it.
	Pos func() float64
	// OnRecording, when set, is handed every finished run, so the world
	// can keep it somewhere a restart does not reach.
	OnRecording func(*Recording)

	mu    sync.Mutex
	seats map[string]*Seat
	inbox map[string]map[string]*Decision
	tape  map[string][]Event
	subs  map[string]map[chan Event]struct{}
	seq   int
	// recs are the runs in progress, by carrier; done the finished ones.
	recs map[string]*Recording
	done []*Recording
}

// SeatState is a seat as persisted: the token included, since the seat
// is the token.
type SeatState struct {
	Carrier   string          `json:"carrier"`
	Holder    string          `json:"holder"`
	Token     string          `json:"token"`
	Since     time.Time       `json:"since"`
	Manual    map[string]bool `json:"manual"`
	Answered  int             `json:"answered"`
	Defaulted int             `json:"defaulted"`
	Kind      string          `json:"kind,omitempty"`
	Model     string          `json:"model,omitempty"`
}

// Snapshot is every seat, for persisting.
func (r *Registry) Snapshot() []SeatState {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []SeatState
	for _, s := range r.seats {
		m := map[string]bool{}
		for k, v := range s.Manual {
			m[k] = v
		}
		out = append(out, SeatState{Carrier: s.Carrier, Holder: s.Holder, Token: s.token, Since: s.Since, Manual: m, Answered: s.Answered, Defaulted: s.Defaulted, Kind: s.Kind, Model: s.Model})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Carrier < out[j].Carrier })
	return out
}

// Restore puts persisted seats back, tokens and all; a seat already held
// is left alone.
func (r *Registry) Restore(states []SeatState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, st := range states {
		code := strings.ToUpper(st.Carrier)
		if _, held := r.seats[code]; held || st.Token == "" {
			continue
		}
		m := st.Manual
		if m == nil {
			m = map[string]bool{}
		}
		s := &Seat{Carrier: code, Holder: st.Holder, Since: st.Since, Manual: m, Answered: st.Answered, Defaulted: st.Defaulted, Kind: seatKind(st.Kind), Model: st.Model, token: st.Token}
		r.seats[code] = s
		// The run before the restart is wherever the world kept it; a new
		// one starts here.
		r.startRecordingLocked(s)
		r.emit(Event{At: r.Now(), Carrier: code, Kind: "seat", Text: st.Holder + "'s seat restored after a restart"})
	}
}

// changed tells the world the seats changed.
func (r *Registry) changed() {
	if r.OnChange != nil {
		go r.OnChange()
	}
}

// New makes an empty registry; window is the decision deadline.
func New(window time.Duration) *Registry {
	if window <= 0 {
		window = 45 * time.Second
	}
	return &Registry{Window: window, Now: time.Now, seats: map[string]*Seat{}, inbox: map[string]map[string]*Decision{},
		tape: map[string][]Event{}, subs: map[string]map[chan Event]struct{}{}}
}

// SetWindow changes how long a decision waits for its seat, for the
// decisions asked from now on. One that is open keeps its deadline.
func (r *Registry) SetWindow(d time.Duration) {
	if d <= 0 {
		return
	}
	r.mu.Lock()
	r.Window = d
	r.mu.Unlock()
}

// WindowNow is how long a decision waits for its seat.
func (r *Registry) WindowNow() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Window
}

// ErrHeld is a seat someone already has.
var ErrHeld = fmt.Errorf("airline: seat is held")

// ErrNotHeld is a seat nobody has, or a token that is not its holder's.
var ErrNotHeld = fmt.Errorf("airline: seat is not held by this token")

// Take gives the carrier to a person. The token comes back once; every
// change to the seat needs it.
func (r *Registry) Take(carrier, holder string) (Seat, string, error) {
	return r.TakeAs(carrier, holder, Person, "")
}

// The kinds of holder a seat has.
const (
	Person = "person"
	Model  = "model"
)

// seatKind is a kind as the seat keeps it: a model, or else a person.
func seatKind(kind string) string {
	if strings.EqualFold(strings.TrimSpace(kind), Model) {
		return Model
	}
	return Person
}

// TakeAs gives the carrier to the holder, who says what it is: a person
// or a model, and which model.
func (r *Registry) TakeAs(carrier, holder, kind, model string) (Seat, string, error) {
	carrier = strings.ToUpper(strings.TrimSpace(carrier))
	holder = strings.TrimSpace(holder)
	if carrier == "" || holder == "" {
		return Seat{}, "", fmt.Errorf("airline: a seat needs a carrier and a holder")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, held := r.seats[carrier]; held {
		return Seat{}, "", ErrHeld
	}
	b := make([]byte, 12)
	rand.Read(b) //nolint:errcheck
	kind = seatKind(kind)
	if kind != Model {
		model = ""
	}
	if len(model) > 80 {
		model = model[:80]
	}
	s := &Seat{Carrier: carrier, Holder: holder, Since: r.Now(), Manual: map[string]bool{}, Kind: kind, Model: strings.TrimSpace(model), token: hex.EncodeToString(b)}
	r.seats[carrier] = s
	r.startRecordingLocked(s)
	what := ""
	if kind == Model {
		what = ", a model"
		if s.Model != "" {
			what += " (" + s.Model + ")"
		}
	}
	r.emit(Event{At: r.Now(), Carrier: carrier, Kind: "seat", Text: holder + what + " took the seat"})
	r.changed()
	return *s, s.token, nil
}

// Release hands the carrier back to the autopilot; open decisions fall to
// their defaults.
func (r *Registry) Release(carrier, token string) error {
	carrier = strings.ToUpper(carrier)
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[carrier]
	if !ok || !tokenMatch(s.token, token) {
		return ErrNotHeld
	}
	delete(r.seats, carrier)
	for id, d := range r.inbox[carrier] {
		d.Chosen, d.By = d.Default, "release"
		select {
		case d.chosen <- d.Default:
		default:
		}
		delete(r.inbox[carrier], id)
	}
	r.emit(Event{At: r.Now(), Carrier: carrier, Kind: "seat", Text: s.Holder + " released the seat; autopilot resumes"})
	rec := r.finishRecordingLocked(s)
	r.changed()
	if rec != nil && r.OnRecording != nil {
		go r.OnRecording(rec.clone())
	}
	return nil
}

// Seat is the seat as others may see it: no token.
func (r *Registry) Seat(carrier string) (Seat, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[strings.ToUpper(carrier)]
	if !ok {
		return Seat{}, false
	}
	return *s, true
}

// Authorised says the token holds the seat.
func (r *Registry) Authorised(carrier, token string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[strings.ToUpper(carrier)]
	return ok && tokenMatch(s.token, token)
}

// SetManual takes a department off autopilot (manual true) or gives it back.
func (r *Registry) SetManual(carrier, token, dept string, manual bool) error {
	if !departmentKnown(dept) {
		return fmt.Errorf("airline: no department %q", dept)
	}
	if !departmentAsks(dept) {
		return fmt.Errorf("airline: %s has no decisions to take over; its levers work at any time", dept)
	}
	carrier = strings.ToUpper(carrier)
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[carrier]
	if !ok || !tokenMatch(s.token, token) {
		return ErrNotHeld
	}
	s.Manual[dept] = manual
	if !manual {
		delete(s.Manual, dept)
	}
	mode := "autopilot"
	if manual {
		mode = "manual"
	}
	r.emit(Event{At: r.Now(), Carrier: carrier, Kind: "department", Text: dept + " is now " + mode})
	r.changed()
	return nil
}

// Manual says whether a department of a carrier is run by its seat.
func (r *Registry) Manual(carrier, dept string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[strings.ToUpper(carrier)]
	return ok && s.Manual[dept]
}

// Ask puts a decision to the seat and waits for the answer, the deadline
// or the context; on autopilot it returns the default at once. What comes
// back is always one of the options' keys.
func (r *Registry) Ask(ctx context.Context, d Decision) string {
	d.Carrier = strings.ToUpper(d.Carrier)
	if d.Default == "" && len(d.Options) > 0 {
		d.Default = d.Options[0].Key
	}
	if !r.Manual(d.Carrier, d.Department) {
		return d.Default
	}
	r.mu.Lock()
	r.seq++
	d.ID = fmt.Sprintf("d%06d", r.seq)
	d.Opened = r.Now()
	window := r.Window
	d.Deadline = d.Opened.Add(window)
	d.chosen = make(chan string, 1)
	if r.inbox[d.Carrier] == nil {
		r.inbox[d.Carrier] = map[string]*Decision{}
	}
	r.inbox[d.Carrier][d.ID] = &d
	r.emit(Event{At: d.Opened, Carrier: d.Carrier, Kind: "decision", Text: d.Title, Data: d})
	r.mu.Unlock()

	timer := time.NewTimer(window)
	defer timer.Stop()
	var chosen, by string
	select {
	case chosen = <-d.chosen:
		by = "seat"
	case <-timer.C:
		chosen, by = d.Default, "deadline"
	case <-ctx.Done():
		chosen, by = d.Default, "cancelled"
	}
	r.mu.Lock()
	if cur, ok := r.inbox[d.Carrier][d.ID]; ok {
		if cur.Chosen != "" {
			chosen, by = cur.Chosen, cur.By
		}
		delete(r.inbox[d.Carrier], d.ID)
	}
	if s, ok := r.seats[d.Carrier]; ok {
		if by == "seat" {
			s.Answered++
		} else {
			s.Defaulted++
		}
	}
	r.emit(Event{At: r.Now(), Carrier: d.Carrier, Kind: "decided", Text: d.Title + " → " + label(d.Options, chosen) + " (" + by + ")",
		Data: map[string]string{"id": d.ID, "chosen": chosen, "by": by}})
	r.mu.Unlock()
	r.changed()
	return chosen
}

func label(opts []Option, key string) string {
	for _, o := range opts {
		if o.Key == key {
			return o.Label
		}
	}
	return key
}

// Answer closes a decision with one of its options.
func (r *Registry) Answer(carrier, token, id, key string) error {
	carrier = strings.ToUpper(carrier)
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[carrier]
	if !ok || !tokenMatch(s.token, token) {
		return ErrNotHeld
	}
	d, ok := r.inbox[carrier][id]
	if !ok {
		return fmt.Errorf("airline: no open decision %s", id)
	}
	valid := false
	for _, o := range d.Options {
		if o.Key == key {
			valid = true
		}
	}
	if !valid {
		return fmt.Errorf("airline: %q is not one of the options", key)
	}
	d.Chosen, d.By = key, "seat"
	select {
	case d.chosen <- key:
	default:
	}
	return nil
}

// Inbox is a carrier's open decisions, oldest first.
func (r *Registry) Inbox(carrier string) []Decision {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Decision
	for _, d := range r.inbox[strings.ToUpper(carrier)] {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Emit writes a line on a carrier's tape and to its subscribers.
func (r *Registry) Emit(carrier, kind, text string, data any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.emit(Event{At: r.Now(), Carrier: strings.ToUpper(carrier), Kind: kind, Text: text, Data: data})
}

// emit is Emit under the lock.
func (r *Registry) emit(e Event) {
	if e.Pos == 0 {
		e.Pos = r.pos()
	}
	r.recordLocked(e)
	tape := append(r.tape[e.Carrier], e)
	if len(tape) > 200 {
		tape = tape[len(tape)-200:]
	}
	r.tape[e.Carrier] = tape
	for _, key := range []string{e.Carrier, ""} {
		for ch := range r.subs[key] {
			select {
			case ch <- e:
			default:
			}
		}
	}
}

// Tape is a carrier's recent events, oldest first.
func (r *Registry) Tape(carrier string) []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.tape[strings.ToUpper(carrier)]...)
}

// Subscribe follows a carrier's events ("" for every carrier's) until the
// cancel is called.
func (r *Registry) Subscribe(carrier string) (<-chan Event, func()) {
	carrier = strings.ToUpper(carrier)
	ch := make(chan Event, 64)
	r.mu.Lock()
	if r.subs[carrier] == nil {
		r.subs[carrier] = map[chan Event]struct{}{}
	}
	r.subs[carrier][ch] = struct{}{}
	r.mu.Unlock()
	return ch, func() {
		r.mu.Lock()
		delete(r.subs[carrier], ch)
		if len(r.subs[carrier]) == 0 {
			// The key was the caller's to choose; an empty table under it
			// would outlive the stream that made it.
			delete(r.subs, carrier)
		}
		r.mu.Unlock()
	}
}

// tokenMatch compares a seat's token with the one presented, in constant
// time, and never matches an empty one.
func tokenMatch(want, got string) bool {
	return got != "" && subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

// Seats is every held seat, without tokens, by carrier.
func (r *Registry) Seats() []Seat {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Seat
	for _, s := range r.seats {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Carrier < out[j].Carrier })
	return out
}
