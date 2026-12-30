package airline

// The recovery desk of a carrier: the plan that a solver gives for the
// rest of a broken day, with each move and its cost. The route answers a
// plan for the day as it is, or with an event added, and carries nothing
// out. See docs/noc.md, "A desk that solves the day".

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// RecoveryPolicy is what a carrier wants of a recovery plan.
type RecoveryPolicy struct {
	// Passengers, Cost and Morning are the weights of the 3 parts of a
	// plan's cost: what the passengers have, what the day's flying costs
	// the carrier, and what the day leaves for the next one. 1 is the
	// cost as the world charges it.
	Passengers float64 `json:"passengers"`
	Cost       float64 `json:"cost"`
	Morning    float64 `json:"morning"`
	// Cancels is the most flights that a plan may cancel, over those that
	// the day has cancelled, for the desk to carry it out with no
	// question to the operations seat.
	Cancels int `json:"cancels"`
	// Auto says the desk solves the day by itself when 3 lines or more
	// are in trouble. With it off, the desk solves the day when a seat
	// pulls the lever solve, and mends line by line at other times. It is
	// off for a carrier that sets nothing.
	Auto bool `json:"auto"`
}

// String is the policy in the words of the lever.
func (p RecoveryPolicy) String() string {
	auto := "off"
	if p.Auto {
		auto = "on"
	}
	return fmt.Sprintf("passengers=%g cost=%g morning=%g cancels=%d auto=%s", p.Passengers, p.Cost, p.Morning, p.Cancels, auto)
}

// RecoveryCounts is a day in numbers, as the solver counts it.
type RecoveryCounts struct {
	// Cancelled is the flights that do not fly, Late those that leave
	// more than 15 minutes late, and DelayMin the minutes of delay of the
	// flights that fly.
	Cancelled int `json:"cancelled"`
	Late      int `json:"late"`
	DelayMin  int `json:"delay_min"`
	// NoSeat is the passengers who do not end their trip today, Missed
	// those who miss a connection, Moved those who fly on other flights
	// than they had, and PaxDelayMin the minutes by which the passengers
	// who arrive are late.
	NoSeat      int `json:"no_seat"`
	Missed      int `json:"missed"`
	Moved       int `json:"moved"`
	PaxDelayMin int `json:"pax_delay_min"`
	// Passengers is the passengers of the day, and Kept those who fly the
	// flights that they had: Passengers is the sum of Kept, Moved and
	// NoSeat.
	Passengers int `json:"passengers"`
	Kept       int `json:"kept"`
	// Ferries is the ferry flights, and AircraftOut the aircraft that end
	// the day where they must not.
	Ferries     int `json:"ferries"`
	AircraftOut int `json:"aircraft_out"`
}

// RecoveryLine is 1 line of a plan's cost, in cents: under the plan and on
// the day with no move.
type RecoveryLine struct {
	Name   string `json:"name"`
	Cost   int64  `json:"cost"`
	Before int64  `json:"before"`
}

// RecoveryMove is 1 move of a plan.
type RecoveryMove struct {
	// Kind is delay, cancel, swap, ferry or spare. Flight is the flight
	// with its airport of departure, Aircraft the aircraft that flies it
	// and Was the aircraft that the day had for it. Minutes is the
	// minutes of a delay or of a ferry, and From and To the airports of a
	// ferry.
	Kind     string `json:"kind"`
	Flight   string `json:"flight,omitempty"`
	Aircraft string `json:"aircraft,omitempty"`
	Was      string `json:"was,omitempty"`
	Minutes  int    `json:"minutes,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	// Forced says the plan did not choose the move: the day forces it.
	Forced bool `json:"forced,omitempty"`
	// Cost is what the move costs in the plan, in cents, with the costs
	// of its passengers. Saves is the cents by which the day's cost fell
	// with the step that has the move. Why says what the step changed.
	Cost  int64  `json:"cost"`
	Saves int64  `json:"saves"`
	Why   string `json:"why,omitempty"`
	// Passengers is the passengers of the flight, and Connecting those of
	// them with another flight in their trip today.
	Passengers int `json:"passengers"`
	Connecting int `json:"connecting"`
}

// RecoveryDone is what the desk did with a plan.
type RecoveryDone struct {
	Steps     []string `json:"steps"`
	Swapped   int      `json:"swapped"`
	Cancelled int      `json:"cancelled"`
	Held      int      `json:"held"`
	Ferried   int      `json:"ferried"`
	Refused   int      `json:"refused"`
	// Then is the day after the plan was carried out, as the solver
	// counts it, and ThenCost its cost in cents. They are other than the
	// plan's Count and Cost where the day's own rules gave another day
	// than the solver has: the crews, the queues and the gates.
	Then     RecoveryCounts `json:"then"`
	ThenCost int64          `json:"then_cost"`
}

// RecoveryPlan is a plan of the solver for a carrier's day.
type RecoveryPlan struct {
	// At is the time of the world at which the plan was made. Why is what
	// the desk made it for, and Event the event that was added to the
	// day for a plan that somebody asked for.
	At    string `json:"at"`
	Why   string `json:"why,omitempty"`
	Event string `json:"event,omitempty"`
	// Flights, Aircraft and Passengers are the size of the problem: the
	// flights that have not landed, the aircraft, and the passengers of
	// the parties.
	Flights    int `json:"flights"`
	Aircraft   int `json:"aircraft"`
	Parties    int `json:"parties"`
	Passengers int `json:"passengers"`
	// NotInDay is the passengers of the parties with no flight among the
	// flights that have not landed: no count of the plan has them. Book
	// is how much of the carrier's book the parties were read from.
	NotInDay int           `json:"not_in_day"`
	Book     *RecoveryBook `json:"book,omitempty"`
	// Cost is the cost of the day under the plan and Before the cost of
	// the day with no move, in cents. Bound is a cost that no plan can be
	// under. Lines has the 2 costs line by line.
	Cost   int64          `json:"cost"`
	Before int64          `json:"before"`
	Bound  int64          `json:"bound"`
	Lines  []RecoveryLine `json:"lines"`
	// Count is the day under the plan and BeforeCount the day with no
	// move.
	Count       RecoveryCounts `json:"count"`
	BeforeCount RecoveryCounts `json:"before_count"`
	Moves       []RecoveryMove `json:"moves"`
	// SolveMS is the milliseconds that the solver took. Stopped says its
	// limit of time ended the search. Steps is the steps that it kept.
	SolveMS int  `json:"solve_ms"`
	Stopped bool `json:"stopped,omitempty"`
	Steps   int  `json:"steps"`
	// Choice is what was chosen for the plan: take, lines or leave. It
	// is empty for a plan that somebody asked for. Done is what the desk
	// did.
	Choice string        `json:"choice,omitempty"`
	Done   *RecoveryDone `json:"done,omitempty"`
}

// RecoveryBook is how much of a carrier's book the desk read for the
// parties of a plan. A plan that is made from a part of the passengers
// moves the others with no count, so the desk carries out no plan whose
// book is not whole.
type RecoveryBook struct {
	// Read is how the desk read the book. "day" is 1 read of the bookings
	// of the day. "flights" is 1 read for each flight. "counts" is the
	// count of each flight's passengers, for a carrier whose book the
	// world does not have. "given" is the parties of a measure.
	Read string `json:"read"`
	// Flights is the flights of the carrier today. Unread is those whose
	// bookings the desk could not read. Limited is those whose read gave
	// as many bookings as 1 read takes, so that more can be in the book.
	Flights int `json:"flights"`
	Unread  int `json:"unread"`
	Limited int `json:"limited"`
	// Sold is the seats that the book has sold on the flights of today.
	// InParties is the passengers of the parties, each on each of the
	// flights of today. Short is the flights where the 2 are not equal,
	// and Missing the seats sold that no party has.
	Sold      int `json:"sold"`
	InParties int `json:"in_parties"`
	Short     int `json:"short"`
	Missing   int `json:"missing"`
	// Whole says the parties have each passenger of the book: no flight
	// is unread or limited, and the parties of each flight have the seats
	// that the book has sold on it. Error is the first failure of a read,
	// in words. A count of the seats sold that fails is 1 flight unread.
	Whole bool   `json:"whole"`
	Error string `json:"error,omitempty"`
}

// RecoveryView is the recovery desk of a carrier.
type RecoveryView struct {
	Carrier string         `json:"carrier"`
	Clock   string         `json:"clock"`
	Policy  RecoveryPolicy `json:"policy"`
	// Trouble is the lines of the carrier that the day has broken now: an
	// aircraft with a leg that has no aircraft or no crew, or that leaves
	// more than LateMin minutes late. The desk solves the day from
	// SolveAt such lines, and mends a line alone under that.
	Trouble int `json:"trouble"`
	SolveAt int `json:"solve_at"`
	LateMin int `json:"late_min"`
	// Plan is the plan that the request asked for. Last is the last plan
	// that the desk made by itself, with what it did.
	Plan *RecoveryPlan `json:"plan,omitempty"`
	Last *RecoveryPlan `json:"last,omitempty"`
}

// RecoveryQuery is what a request for a plan names.
type RecoveryQuery struct {
	// Plan asks the solver for a plan of the day as it is.
	Plan bool
	// Event adds an event to the day of the plan, and to nothing else:
	// closure or rate. Airport is its airport, In the minutes from the
	// present to its start, Duration its minutes, and Rate the arrivals
	// in an hour that the airport takes under a rate.
	Event    string
	Airport  string
	In       int
	Duration int
	Rate     int
	// Seconds is the most seconds that the solver works. 0 is the desk's
	// own limit.
	Seconds int
}

// Recoverer is a world whose carriers have a recovery desk.
type Recoverer interface {
	Recovery(carrier string, q RecoveryQuery) (RecoveryView, error)
}

// recovery is GET /carrier/{carrier}/recovery. It changes nothing, so it
// needs no seat. With plan=1 it has a plan for the day as it is. With
// event (closure or rate), airport, in, duration and rate it has a plan
// for the day with that event added.
func (s *Server) recovery(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	d, ok := s.view().(Recoverer)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world has no recovery desks"))
		return
	}
	v := r.URL.Query()
	q := RecoveryQuery{Plan: v.Get("plan") != "", Event: strings.ToLower(v.Get("event")), Airport: strings.ToUpper(v.Get("airport"))}
	for name, into := range map[string]*int{"in": &q.In, "duration": &q.Duration, "rate": &q.Rate, "seconds": &q.Seconds} {
		if raw := v.Get(name); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 {
				fail(w, http.StatusBadRequest, fmt.Errorf("%s is a number that is not below 0", name))
				return
			}
			*into = n
		}
	}
	out, err := d.Recovery(strings.ToUpper(r.PathValue("carrier")), q)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, out)
}
