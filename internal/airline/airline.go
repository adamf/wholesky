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
	"crypto/subtle"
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
	// Measure is what the size of one of the department's decisions
	// counts, for a department whose events come by the hundred: minutes
	// of delay, bags. AskFrom is the least size that the day asks the seat
	// about when the seat has set no other: a smaller event goes to the
	// autopilot. A department with no Measure asks about each event.
	Measure string `json:"measure,omitempty"`
	AskFrom int    `json:"ask_from,omitempty"`
}

// Departments a seat can take off autopilot, and the 2 at the end that
// have levers and no decisions.
var Departments = []Department{
	{"ops", "Operations control", "delay announcements to distribution, cancellations and aircraft substitutions",
		"Announces a delay of 46 minutes or more to distribution 2 hours before departure, as a schedule message (ASM TIM). Puts a smaller aircraft on a flight whose aircraft goes technical after check-in opens. Recovers a line whose legs have no aircraft: it ferries or swaps the aircraft and positions a reserve crew, whichever leaves the fewest passengers on cancelled flights. Ferries an aircraft that has no more legs to where its line begins the next day. Makes a departure wait up to 20 minutes for passengers off a late inbound flight, when the wait costs no more than their missed connections. Holds a flight that the day pushes into the hours of an airport's night rule until the airport opens, when that is no more than 3 hours away, and cancels it when it is more. Has an arrival that finds none of its gates free wait for one, and sends it to a remote stand when it has waited 60 minutes.",
		"Announce this delay, or hold it. Substitute a smaller aircraft, or cancel. These legs have no aircraft: let the desk recover the line, cancel them, ferry the aircraft, or swap it. This aircraft ends the day where its line does not begin: ferry it there, or leave it. A night rule closes an airport to this flight: hold it until the airport opens, cancel it, or fly it to the nearest airport that is open when it is the landing that the rule stops. This arrival would wait more than 15 minutes for a gate: wait, go to a remote stand at once, which is 15 minutes of bus to the terminal, or have a tug take an aircraft off a gate, whose next leg then leaves 15 minutes later. Passengers off a late inbound flight miss this departure: leave at its time, or wait for them. The size of that last question is the flight's delay and the longest wait on offer: 20 minutes at the most for a flight on time, and often less. Ask from 1 to get each one: you are then also asked about each delay of 46 minutes or more.", "minutes of delay", 90},
	{"crew", "Crew control", "the response to a crew that times out: reserves or cancellation",
		"Staffs each duty by name under the flight time limits (14 CFR 117). When a crew times out or calls in sick it uses a reserve on call at a crew base. Away from a crew base it positions a reserve crew on a flight from a crew base, when the flight then leaves no more than 3 hours late. With no reserve it cancels the flight.",
		"Cancel this flight, or bring in a standby crew. The standby crew is 90 minutes late and is paid half again. Away from a crew base: cancel, or position a reserve crew on a flight from a crew base.", "", 0},
	{"slots", "Flow management", "the Network Manager's slots, and the programs of the command centre of the United States: the time of each flight, substitutions and routes",
		"Takes each slot that the Network Manager gives a flight. In a program of the command centre of the United States it takes the time of each flight. It routes a flight out of an airspace flow program when the route around the airspace lands the flight sooner than the wait for its slot. It flies a required reroute, unless the wait on the ground to the end of the reroute is shorter than the minutes that the route adds.",
		"Take this slot, or send a ready message (REA) for an earlier one. This flight has an expect departure clearance time in a program: take it, exchange slots with another of your flights, or route the flight out of an airspace flow program. A required reroute takes this flight: fly the route, or wait on the ground until it ends.", "minutes that the slot or the program holds the flight, or that a route adds", 30},
	{"pricing", "Pricing and revenue management", "the fares in each market, the classes on sale on each flight, and how far each cabin is overbooked",
		"Files fares 4 times a day and answers each rival's change: it matches a cut by a carrier of its own kind, and follows or refuses an increase. Sets each flight's class limits from the flight's own booking record, and overbooks the main cabin by its record of who came. Answers each group that asks for seats: it accepts a quote that earns what the seats earn without the group, makes a counter-offer up to a quarter over the quote, and refuses the others. The limits and the fares you set stand over these.",
		"A rival moved a fare in one of your markets: do what the desk would do, or hold your fares. A group asks for seats on a flight of tomorrow: accept its quote, make a counter-offer, or refuse.", "", 0},
	{"ground", "Ground and baggage", "bags left behind: rush them on the next flight or hold them for tomorrow",
		"Sends each bag that was left behind on the next flight over the sector.",
		"Rush these bags, or hold them for tomorrow and pay the claims.", "bags left behind", 10},
	{"noc", "Network operations centre", "a forecast disruption: absorb it, thin the schedule ahead of it, or bring in standby crews, with each choice's projected cost",
		"Flies the schedule into the forecast weather. In a world started with -noc-autopilot it projects the weather and acts on the cheapest policy.",
		"3 hours before weather reaches your stations: absorb it, thin the schedule by 15 % or 30 %, or bring in standby crews. Each choice has its projected cost.", "", 0},
	{"labour", "Labour relations", "a union's proposal when an agreement is open: accept, counter or refuse",
		"At 06:00 it counters a union's open proposal at half of what the union asks.",
		"Accept the union's proposal, counter it, or refuse it.", "", 0},
	{"maintenance", "Maintenance control", "where each aircraft has its routine check, and the swap or the ferry that takes it there; the defects that are found in service: fix now or defer, and a leg that a limit stops",
		"Each aircraft flies 4 days between 2 routine checks, and has its check when it stands 6 hours at a maintenance station of the carrier. The desk swaps an aircraft that is due with an aircraft of its type whose day ends at a station. It ferries an aircraft that is over its limit, and does not fly, to the nearest station. A defect that is found in service is deferred under the equipment list and closed at a station inside its repair interval. The desk fixes a defect at the gate when its limit stops a later leg of the aircraft today. For a leg that a limit stops it swaps the aircraft, has the flight wait for the weather, or has the defect fixed at the gate. When none of these helps the flight is cancelled, and an aircraft that then has no leg to fly today goes empty to the nearest station that has the part, and does not leave before the work is done.",
		"This aircraft must have its check in the next nights, and the day leaves it at no station: swap it with the aircraft that the desk found, or leave it. This aircraft is over its limit and does not fly: ferry it to a station, or leave it. The levers swap and ferry of operations control do the same by hand. A defect was found at a station that can fix it: fix it at the gate, or defer it. A limit of a defect stops this leg: let the desk decide, hold the flight, fix the defect, or cancel.", "minutes of work that close the defect", 0},
	{"network", "Network planning", "new services, and the answer in flights to a rival that enters a route from the hub",
		"When a weak rival begins a service from the hub it orders half as many flights again on that route, if they earn their cost.",
		"A rival entered a route from your hub: order flights in answer, or do nothing. You are asked once for each of a rival's services, at the end of the day on which it began. The autopilot no longer answers entrants for you.", "", 0},
	{"sales", "Sales and distribution", "the channels the carrier sells in and what each costs it",
		"Keeps the carrier in the channels it sells in, on the terms it has.", "", "", 0},
	{"treasury", "Fuel and treasury", "the price the carrier pays for its fuel",
		"Keeps the fuel hedges the carrier has, and buys the rest at the day's price.", "", "", 0},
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

// departmentOf is a department by its key.
func departmentOf(key string) (Department, bool) {
	for _, d := range Departments {
		if d.Key == key {
			return d, true
		}
	}
	return Department{}, false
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
	// Answered and Defaulted count the seat's decisions. Passed counts the
	// events of a manual department that were smaller than the seat asks
	// about, and went to the autopilot.
	Answered  int `json:"answered"`
	Defaulted int `json:"defaulted"`
	Passed    int `json:"passed"`
	// AskFrom is, for each manual department that has a measure, the
	// least size of event that the day asks the seat about.
	AskFrom map[string]int `json:"ask_from,omitempty"`
	// Recording is the id of the run being recorded for this seat.
	Recording string `json:"recording,omitempty"`
	// Kind says who holds the seat: a person, or a model. Model names the
	// model, as its runner gave it. Both are what the holder said when it
	// took the seat, and the world does not check them.
	Kind  string `json:"kind"`
	Model string `json:"model,omitempty"`
	// Roles is the parts of the seat that its holder gave to other
	// holders, and Holds says who holds each department that was given:
	// the seat's holder has every department that is not in it. A seat
	// with 1 holder has neither. See roles.go.
	Roles   []Role            `json:"roles,omitempty"`
	Holds   map[string]string `json:"holds,omitempty"`
	token   string            // returned once, on Take
	roleSeq int               // the roles given so far, for the id of the next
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
	ID         string   `json:"id"`
	Carrier    string   `json:"carrier"`
	Department string   `json:"department"`
	Flight     string   `json:"flight,omitempty"`
	Board      string   `json:"board,omitempty"`
	Title      string   `json:"title"`
	Detail     string   `json:"detail"`
	Options    []Option `json:"options"`
	Default    string   `json:"default"`
	// Size is how large the event is, in the department's measure: the
	// minutes of the delay, the bags left behind. Zero is an event with
	// no size, which is always asked.
	Size   int       `json:"size,omitempty"`
	Opened time.Time `json:"opened"`
	// Deadline is when the question closes and the default is taken:
	// the seat's window from the time it was opened, or the time that the
	// asker gave when that is sooner.
	Deadline time.Time `json:"deadline"`
	// Chosen is set once the decision is closed, and By says who: the seat
	// or the deadline.
	Chosen string `json:"chosen,omitempty"`
	By     string `json:"by,omitempty"`
	chosen chan string
	// who is the holder that answered, when one did, and asked the
	// holder of the department when the decision was opened.
	who   Who
	asked string
	// done is closed when the world has carried the choice out, for a
	// decision that was asked with AskThen, and outcome is what it did.
	done    chan struct{}
	outcome Outcome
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
	// OnRelease, when set, is called with a seat as it was when it was
	// released, before Release returns: a run keeps who sat in it.
	OnRelease func(Seat)
	// Pos, when set, is the sim clock in minutes of the day; every tape
	// line and sample carries it.
	Pos func() float64
	// OnRecording, when set, is handed every finished run, so the world
	// can keep it somewhere a restart does not reach.
	OnRecording func(*Recording)
	// Audit, when set, gets a record of each change to a seat and each
	// answer to a decision (audit.go).
	Audit *Audit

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
	Passed    int             `json:"passed,omitempty"`
	AskFrom   map[string]int  `json:"ask_from,omitempty"`
	Kind      string          `json:"kind,omitempty"`
	Model     string          `json:"model,omitempty"`
	// Roles is the seat's roles, each with its token, and RoleSeq the
	// roles given so far.
	Roles   []RoleState `json:"roles,omitempty"`
	RoleSeq int         `json:"role_seq,omitempty"`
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
		st := SeatState{Carrier: s.Carrier, Holder: s.Holder, Token: s.token, Since: s.Since, Manual: m, Answered: s.Answered, Defaulted: s.Defaulted,
			Passed: s.Passed, AskFrom: copyInts(s.AskFrom), Kind: s.Kind, Model: s.Model, RoleSeq: s.roleSeq}
		for _, role := range s.Roles {
			st.Roles = append(st.Roles, RoleState{ID: role.ID, Holder: role.Holder, Kind: role.Kind, Model: role.Model, Departments: append([]string(nil), role.Departments...),
				Token: role.token, Since: role.Since, Answered: role.Answered, Defaulted: role.Defaulted})
		}
		out = append(out, st)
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
		s := &Seat{Carrier: code, Holder: st.Holder, Since: st.Since, Manual: m, Answered: st.Answered, Defaulted: st.Defaulted,
			Passed: st.Passed, AskFrom: copyInts(st.AskFrom), Kind: seatKind(st.Kind), Model: st.Model, token: st.Token, roleSeq: st.RoleSeq}
		for _, rs := range st.Roles {
			// A role with no token or no department holds nothing.
			if rs.Token == "" || len(rs.Departments) == 0 {
				continue
			}
			s.Roles = append(s.Roles, Role{ID: rs.ID, Holder: rs.Holder, Kind: seatKind(rs.Kind), Model: rs.Model, Departments: append([]string(nil), rs.Departments...),
				Since: rs.Since, Answered: rs.Answered, Defaulted: rs.Defaulted, token: rs.Token})
		}
		r.seats[code] = s
		// The run before the restart is wherever the world kept it; a new
		// one starts here.
		r.startRecordingLocked(s)
		r.emit(Event{At: r.Now(), Carrier: code, Kind: "seat", Text: st.Holder + "'s seat restored after a restart"})
	}
}

// copyInts is a copy of a seat's map, so that no two seats share one.
func copyInts(m map[string]int) map[string]int {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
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
	// A holder's name and a model's name have 80 characters at the most
	// and no control character (freetext.go).
	holder, model = FreeText(holder, MaxHolderChars), FreeText(model, MaxHolderChars)
	if carrier == "" || holder == "" {
		return Seat{}, "", fmt.Errorf("airline: a seat needs a carrier and a holder")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, held := r.seats[carrier]; held {
		return Seat{}, "", ErrHeld
	}
	kind = seatKind(kind)
	if kind != Model {
		model = ""
	}
	s := &Seat{Carrier: carrier, Holder: holder, Since: r.Now(), Manual: map[string]bool{}, Kind: kind, Model: strings.TrimSpace(model), token: newToken()}
	r.seats[carrier] = s
	r.startRecordingLocked(s)
	r.emit(Event{At: r.Now(), Carrier: carrier, Kind: "seat", Text: holder + kindWords(kind, s.Model) + " took the seat"})
	r.audit(carrier, s.whoHolds(""), "", ActSeat, "take", nil, Autopilot, holder, "", "")
	r.changed()
	return s.public(), s.token, nil
}

// Release hands the carrier back to the autopilot; open decisions fall to
// their defaults. Only the seat's own holder releases it, and each role
// of the seat ends with it.
func (r *Registry) Release(carrier, token string) error {
	carrier = strings.ToUpper(carrier)
	r.mu.Lock()
	s, ok := r.seats[carrier]
	if !ok || !tokenMatch(s.token, token) {
		r.mu.Unlock()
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
	r.audit(carrier, Who{Holder: s.Holder, Kind: s.Kind, Model: s.Model, Role: SeatRole}, "", ActSeat, "release", nil, s.Holder, Autopilot, "", "")
	var kept *Recording
	if rec := r.finishRecordingLocked(s); rec != nil {
		kept = rec.clone()
	}
	was := s.public()
	was.Manual, was.AskFrom = nil, nil
	r.mu.Unlock()
	// The hook runs with no lock of the registry's held, and before the
	// release is answered: whoever reads the run next finds the seat in it.
	if r.OnRelease != nil {
		r.OnRelease(was)
	}
	r.changed()
	if kept != nil && r.OnRecording != nil {
		go r.OnRecording(kept)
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
	return s.public(), true
}

// Authorised says the token is the seat's own: its holder's, and not a
// role's. The acts on the whole carrier need it: its release, its claim
// for a node, and the work at its console.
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
	if !ok {
		return ErrNotHeld
	}
	modes := map[bool]string{false: "autopilot", true: "manual"}
	who, err := s.may(token, dept)
	if err != nil {
		r.auditRefusal(carrier, who, dept, ActDepartment, modes[manual], err)
		return err
	}
	was := s.Manual[dept]
	s.Manual[dept] = manual
	if !manual {
		delete(s.Manual, dept)
		delete(s.AskFrom, dept)
	}
	r.audit(carrier, who, dept, ActDepartment, modes[manual], nil, modes[was], modes[manual], "", "")
	mode := "autopilot"
	if manual {
		mode = "manual"
		// A department whose events come by the hundred starts at the
		// size its own description gives. The seat can set another.
		if d, _ := departmentOf(dept); d.Measure != "" && !was {
			if s.AskFrom == nil {
				s.AskFrom = map[string]int{}
			}
			s.AskFrom[dept] = d.AskFrom
			mode += fmt.Sprintf(", and asks from %d %s", d.AskFrom, d.Measure)
		}
	}
	r.emit(Event{At: r.Now(), Carrier: carrier, Kind: "department", Text: dept + " is now " + mode})
	r.changed()
	return nil
}

// SetAskFrom sets the least size of event that a manual department asks
// its seat about. 0 asks about each event.
func (r *Registry) SetAskFrom(carrier, token, dept string, from int) error {
	if err := checkAskFrom(dept, from); err != nil {
		return err
	}
	d, _ := departmentOf(dept)
	carrier = strings.ToUpper(carrier)
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[carrier]
	if !ok {
		return ErrNotHeld
	}
	who, err := s.may(token, dept)
	if err != nil {
		r.auditRefusal(carrier, who, dept, ActDepartment, "ask from", err)
		return err
	}
	if !s.Manual[dept] {
		return fmt.Errorf("airline: %s is on autopilot: set it to manual first", dept)
	}
	if s.AskFrom == nil {
		s.AskFrom = map[string]int{}
	}
	r.audit(carrier, who, dept, ActDepartment, "ask from", nil, fmt.Sprintf("%d %s", s.AskFrom[dept], d.Measure), fmt.Sprintf("%d %s", from, d.Measure), "", "")
	s.AskFrom[dept] = from
	r.emit(Event{At: r.Now(), Carrier: carrier, Kind: "department", Text: fmt.Sprintf("%s now asks from %d %s", dept, from, d.Measure)})
	r.changed()
	return nil
}

// checkAskFrom says what is wrong with a size to ask from for a
// department: the department has no measure, or the size is out of range.
func checkAskFrom(dept string, from int) error {
	d, ok := departmentOf(dept)
	if !ok {
		return fmt.Errorf("airline: no department %q", dept)
	}
	if d.Measure == "" {
		return fmt.Errorf("airline: %s asks about each of its events: they have no size", dept)
	}
	if from < 0 || from > 100000 {
		return fmt.Errorf("airline: the size to ask from is from 0 to 100000 %s", d.Measure)
	}
	return nil
}

// holderKind says what is wrong with the kind of a holder. Until 31
// December 2026 a kind that is not one was taken as a person.
func holderKind(kind string) error {
	switch kind {
	case "", Person, Model:
		return nil
	}
	return fmt.Errorf("airline: a holder is a %s or a %s, and %q is neither", Person, Model, kind)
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
// back is always one of the options' keys. AskThen is Ask for a choice
// that the world then carries out, with the outcome for the holder who
// answered (refusal.go).
func (r *Registry) Ask(ctx context.Context, d Decision) string {
	return r.ask(ctx, d, false).Chosen
}

// ask is Ask, and gives the decision back as it was closed. then says the
// asker carries the choice out and says what came of it: the answer to
// the decision waits for that.
func (r *Registry) ask(ctx context.Context, d Decision, then bool) *Decision {
	d.Carrier = strings.ToUpper(d.Carrier)
	if d.Default == "" && len(d.Options) > 0 {
		d.Default = d.Options[0].Key
	}
	if !r.Manual(d.Carrier, d.Department) {
		d.Chosen, d.By = d.Default, Autopilot
		return &d
	}
	r.mu.Lock()
	if s, ok := r.seats[d.Carrier]; ok && d.Size > 0 && d.Size < s.AskFrom[d.Department] {
		// Smaller than the seat asks about: the autopilot's.
		s.Passed++
		r.mu.Unlock()
		d.Chosen, d.By = d.Default, Autopilot
		return &d
	}
	r.seq++
	d.ID = fmt.Sprintf("d%06d", r.seq)
	d.Opened = r.Now()
	// A question closes when the seat's window ends. The world closes
	// some sooner, by its own clock: it gives the time, and the seat is
	// shown the time at which the question closes, and not a later one.
	window := r.Window
	if at := d.Deadline; !at.IsZero() && at.Before(d.Opened.Add(window)) {
		window = max(at.Sub(d.Opened), 0)
	}
	d.Deadline = d.Opened.Add(window)
	if s, ok := r.seats[d.Carrier]; ok {
		d.asked = s.whoHolds(d.Department).Holder
	}
	d.chosen = make(chan string, 1)
	if then {
		d.done = make(chan struct{})
	}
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
	// Whoever closed the decision said so on it: a holder's answer, or the
	// release of the seat, which takes the decision out of the inbox.
	if d.Chosen != "" {
		chosen, by = d.Chosen, d.By
	}
	delete(r.inbox[d.Carrier], d.ID)
	keys := make([]string, 0, len(d.Options))
	for _, o := range d.Options {
		keys = append(keys, o.Key)
	}
	detail := map[string]any{"id": d.ID, "options": keys, "default": d.Default, "chosen": chosen, "by": by}
	if d.Flight != "" {
		detail["flight"], detail["board"] = d.Flight, d.Board
	}
	if d.Size > 0 {
		detail["size"] = d.Size
	}
	if by == "seat" {
		r.audit(d.Carrier, d.who, d.Department, ActDecision, d.Title, detail, "", "", label(d.Options, chosen), "")
	} else {
		// A decision that took its default is the autopilot's: the record
		// says whom the world had asked.
		detail["asked"] = d.asked
		r.audit(d.Carrier, autopilot, d.Department, ActDefault, d.Title, detail, "", "", label(d.Options, chosen), "")
	}
	said := by
	data := map[string]string{"id": d.ID, "chosen": chosen, "by": by}
	if s, ok := r.seats[d.Carrier]; ok {
		// The decision counts for the seat, and for the role that holds
		// its department when one does.
		role := s.roleOf(d.Department)
		if by == "seat" {
			s.Answered++
			if role != nil {
				role.Answered++
				said, data["holder"], data["role"] = role.Holder, role.Holder, role.ID
			}
		} else {
			s.Defaulted++
			if role != nil {
				role.Defaulted++
			}
		}
	}
	r.emit(Event{At: r.Now(), Carrier: d.Carrier, Kind: "decided", Text: d.Title + " → " + label(d.Options, chosen) + " (" + said + ")", Data: data})
	d.Chosen, d.By = chosen, by
	r.mu.Unlock()
	r.changed()
	return &d
}

func label(opts []Option, key string) string {
	for _, o := range opts {
		if o.Key == key {
			return o.Label
		}
	}
	return key
}

// Answer closes a decision with one of its options. The token is that of
// the holder of the decision's department.
func (r *Registry) Answer(carrier, token, id, key string) error {
	_, err := r.AnswerFor(carrier, token, id, key, 0)
	return err
}

// AnswerFor is Answer, and waits as long as wait for the world to carry
// the choice out: the outcome is what the world then did, for a decision
// that was asked with AskThen. A decision takes 1 answer. The same answer
// a second time changes nothing and is no error, so that a holder whose
// first answer was lost can send it again. Another answer to a decision
// that has one is refused: until 31 December 2026 the second answer
// stood, and the first holder had been told that the first was taken.
func (r *Registry) AnswerFor(carrier, token, id, key string, wait time.Duration) (Outcome, error) {
	carrier = strings.ToUpper(carrier)
	r.mu.Lock()
	s, ok := r.seats[carrier]
	if !ok {
		r.mu.Unlock()
		return Outcome{}, ErrNotHeld
	}
	if _, _, known := s.identify(token); !known {
		r.mu.Unlock()
		return Outcome{}, ErrNotHeld
	}
	d, ok := r.inbox[carrier][id]
	if !ok {
		open := make([]string, 0, len(r.inbox[carrier]))
		for other := range r.inbox[carrier] {
			open = append(open, other)
		}
		sort.Strings(open)
		r.mu.Unlock()
		if id == "" {
			return Outcome{}, fmt.Errorf("airline: a decision is answered by its id: the open decisions are %s", listOr(open, "none"))
		}
		return Outcome{}, fmt.Errorf("airline: no open decision %s: it is closed, or it was never asked. The open decisions are %s", id, listOr(open, "none"))
	}
	// A decision is answered by the holder of its department.
	who, err := s.may(token, d.Department)
	if err != nil {
		r.auditRefusal(carrier, who, d.Department, ActDecision, d.Title, err)
		r.mu.Unlock()
		return Outcome{}, err
	}
	keys := make([]string, 0, len(d.Options))
	valid := false
	for _, o := range d.Options {
		keys = append(keys, o.Key)
		if o.Key == key {
			valid = true
		}
	}
	if !valid {
		r.mu.Unlock()
		return Outcome{}, fmt.Errorf("airline: %q is not one of the options of %s: they are %s", key, id, strings.Join(keys, ", "))
	}
	switch {
	case d.Chosen == "":
		d.Chosen, d.By, d.who = key, "seat", who
		select {
		case d.chosen <- key:
		default:
		}
	case d.Chosen != key:
		was := d.Chosen
		r.mu.Unlock()
		return Outcome{}, fmt.Errorf("airline: decision %s has the answer %q already, and takes no second answer", id, was)
	}
	done := d.done
	r.mu.Unlock()
	if done == nil || wait <= 0 {
		return Outcome{}, nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		return Outcome{}, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return d.outcome, nil
}

// listOr is a list in words, or the word for an empty list.
func listOr(list []string, empty string) string {
	if len(list) == 0 {
		return empty
	}
	return strings.Join(list, ", ")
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
		out = append(out, s.public())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Carrier < out[j].Carrier })
	return out
}
