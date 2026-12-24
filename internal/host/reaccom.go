package host

// Reaccommodation: what the carrier does with the passengers of a flight
// that it has cancelled.
//
// Nearly every seat that flies on a day was sold before the day, and
// those bookings are in the carrier's own book and nowhere else. A
// distribution system moves the bookings that it holds, when it hears the
// schedule message. Nobody moved the others: until 23 December 2026 a
// cancelled flight kept its passengers and its sold count to the end of
// the day. Now the carrier's own reservation system moves them, with
// jetway's reaccommodation function (pkg/irops), as an airline's does.
//
// The world gives the routings, because the world has the schedule, the
// day's delays and the other carriers. The carrier's own inventory
// decides each seat, as it decides any sale.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/queue"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The policies: how far from its own flights a carrier goes to carry a
// cancelled flight's passengers.
const (
	// ReaccomOwn keeps them on the carrier's own flights and the flights
	// it sells under its own code.
	ReaccomOwn = "own"
	// ReaccomPartners adds its partners: joint venture, codeshare and
	// alliance. It is the default.
	ReaccomPartners = "partners"
	// ReaccomAny adds every other carrier.
	ReaccomAny = "any"
)

// ReaccomPolicies is the policies in order, the narrowest first.
func ReaccomPolicies() []string { return []string{ReaccomOwn, ReaccomPartners, ReaccomAny} }

// ReaccomWorld is what the world gives a carrier's reaccommodation.
type ReaccomWorld struct {
	// Router gives the routings for the passengers of one cancelled
	// flight under a policy. It is asked for once for each pass over a
	// flight, so it can remember the seats it has given out in the pass.
	Router func(carrier string, f world.Flight, day time.Time, policy string) irops.Router
	// Departed says a segment's flight has left.
	Departed func(s pnr.Segment) bool
	// Address is another carrier's teletype address, to ask it for a
	// seat. Empty means the carrier cannot be asked.
	Address func(carrier string) string
	// Known, when set, is told each booking of a cancelled flight before
	// the pass changes it. The world has counted the booking's fare, and
	// must not take the changed record for a new sale.
	Known func(locator string)
	// Done, when set, is told the result of each pass over a flight.
	Done func(r Reaccommodated, pass []Moved)
}

// Moved is one booking of a cancelled flight and what became of it.
type Moved struct {
	Locator string `json:"locator"`
	Seats   int    `json:"seats"`
	Class   string `json:"class,omitempty"`
	// Kind is how the party now travels: the routing's kind. It is empty
	// for a party that is still on the cancelled flight, and Left then
	// says why.
	Kind string   `json:"kind,omitempty"`
	To   []string `json:"to,omitempty"`
	Left string   `json:"left,omitempty"`
	// Carrier is the first other carrier that the party now holds a seat
	// on. It is empty when every flight is sold under the carrier's own
	// code. The world reads it to know whom the carrier pays for the seat.
	Carrier string `json:"carrier,omitempty"`
	// Reissued says the pass reissued the party's tickets for the flights
	// that it now holds.
	Reissued bool `json:"reissued,omitempty"`
}

// Reaccommodated is one cancelled departure and its passengers.
type Reaccommodated struct {
	Flight string `json:"flight"`
	Board  string `json:"board"`
	Off    string `json:"off"`
	DepMin int    `json:"dep_min"`
	Reason string `json:"reason,omitempty"`
	// Policy is the policy of the last pass, and Passes how many there
	// have been. Working says a pass is waiting or running.
	Policy  string `json:"policy"`
	Passes  int    `json:"passes"`
	Working bool   `json:"working"`
	// Bookings and Seats are what the carrier's own book held on the
	// flight. Elsewhere is the seats of the bookings that a distribution
	// system holds and moves itself.
	Bookings  int `json:"bookings"`
	Seats     int `json:"seats"`
	Elsewhere int `json:"elsewhere"`
	// Moved is the seats that have another way to travel, and ByKind the
	// same by the kind of routing. Left is the seats still on the
	// cancelled flight.
	Moved  int            `json:"moved"`
	ByKind map[string]int `json:"by_kind,omitempty"`
	Left   int            `json:"left"`
	// Reissued is the bookings whose tickets were reissued for the
	// flights that they now hold.
	Reissued int `json:"reissued"`
	// List is each booking, the ones left behind first.
	List []Moved `json:"list,omitempty"`
	// Reinstated says the flight was put back: it flies. Staying is the
	// seats that were still held on it then. Those passengers fly on it,
	// and the passengers who were moved stay on their new flights.
	Reinstated bool `json:"reinstated,omitempty"`
	Staying    int  `json:"staying,omitempty"`
}

type reaccomJob struct {
	f      world.Flight
	day    time.Time
	reason string
	policy string
}

// reaccom is a tenant's reaccommodation desk.
type reaccom struct {
	world  ReaccomWorld
	queues *queue.Manager

	mu      sync.Mutex
	policy  string
	jobs    []reaccomJob
	running bool
	flights map[string]*reaccomFlight
	// stop ends the pass that is running, when the day ends under it.
	stop context.CancelFunc
	// deaf are the carriers that did not answer a request today.
	deaf map[string]int
	legs map[string]world.Flight
}

type reaccomFlight struct {
	Reaccommodated
	waiting int
	by      map[string]Moved
	// stopped says the flight was put back, and no more of its passengers
	// are moved (reinstate.go).
	stopped bool
}

// view is the flight's record as a caller reads it, with each booking
// when list says so.
func (fl *reaccomFlight) view(list bool) Reaccommodated {
	v := fl.Reaccommodated
	v.ByKind = map[string]int{}
	for k, n := range fl.ByKind {
		v.ByKind[k] = n
	}
	v.List = nil
	if list {
		v.List = append([]Moved(nil), fl.List...)
	}
	return v
}

// SetReaccommodation gives the carrier's reservation system the world it
// moves passengers in. From then on a cancellation that the airport hears
// moves the bookings in the carrier's own book.
func (t *Tenant) SetReaccommodation(w ReaccomWorld) {
	r := &reaccom{world: w, policy: ReaccomPartners, flights: map[string]*reaccomFlight{}, deaf: map[string]int{}, legs: map[string]world.Flight{},
		queues: &queue.Manager{Store: t.Store, Log: t.log}}
	for _, f := range t.flights {
		r.legs[strings.TrimLeft(f.Number, "0")+"/"+f.From] = f
	}
	t.groundMu.Lock()
	t.reaccom = r
	t.groundMu.Unlock()
}

func (t *Tenant) desk() *reaccom {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return t.reaccom
}

// ReaccomPolicy is the carrier's standing policy.
func (t *Tenant) ReaccomPolicy() string {
	r := t.desk()
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.policy
}

// SetReaccomPolicy sets the policy for the cancellations to come.
func (t *Tenant) SetReaccomPolicy(policy string) error {
	r := t.desk()
	if r == nil {
		return fmt.Errorf("%s moves no passengers here", t.Carrier.Designator)
	}
	if !validPolicy(policy) {
		return fmt.Errorf("no such policy %q: %s", policy, strings.Join(ReaccomPolicies(), ", "))
	}
	r.mu.Lock()
	r.policy = policy
	r.mu.Unlock()
	return nil
}

func validPolicy(p string) bool {
	for _, x := range ReaccomPolicies() {
		if x == p {
			return true
		}
	}
	return false
}

// Reaccommodate asks for a pass over a cancelled flight's bookings under
// a policy, or under the carrier's standing policy when it is empty. The
// pass runs after the passes already asked for. It is an error to ask for
// a flight that the airport has not heard is cancelled.
func (t *Tenant) Reaccommodate(f world.Flight, day time.Time, policy string) error {
	r := t.desk()
	if r == nil {
		return fmt.Errorf("%s moves no passengers here", t.Carrier.Designator)
	}
	if policy != "" && !validPolicy(policy) {
		return fmt.Errorf("no such policy %q: %s", policy, strings.Join(ReaccomPolicies(), ", "))
	}
	t.groundMu.Lock()
	m, ok := t.cancelled[legKey(flightKey(f, day))]
	t.groundMu.Unlock()
	if !ok {
		return fmt.Errorf("%s%s from %s is not cancelled", f.Carrier, strings.TrimLeft(f.Number, "0"), f.From)
	}
	t.enqueueReaccom(r, f, day, m.reason, policy)
	return nil
}

func reaccomKey(f world.Flight) string { return strings.TrimLeft(f.Number, "0") + "/" + f.From }

// enqueueReaccom puts a pass on the desk's list and starts the desk if it
// is idle. One pass runs at a time for a carrier: the passengers of the
// flight that was cancelled first have the first call on the seats.
func (t *Tenant) enqueueReaccom(r *reaccom, f world.Flight, day time.Time, reason, policy string) {
	r.mu.Lock()
	if policy == "" {
		policy = r.policy
	}
	fl := r.flights[reaccomKey(f)]
	if fl == nil {
		fl = &reaccomFlight{by: map[string]Moved{}}
		fl.Flight, fl.Board, fl.Off, fl.DepMin, fl.Reason = f.Carrier+f.Number, f.From, f.To, f.DepMin, reason
		r.flights[reaccomKey(f)] = fl
	}
	// A flight that was put back and is cancelled again is moved again.
	fl.stopped, fl.Reinstated, fl.Staying = false, false, 0
	fl.waiting++
	fl.Working = true
	fl.Policy = policy
	r.jobs = append(r.jobs, reaccomJob{f: f, day: day, reason: reason, policy: policy})
	start := !r.running
	r.running = true
	r.mu.Unlock()
	if start {
		go t.workReaccom(r)
	}
}

func (t *Tenant) workReaccom(r *reaccom) {
	for {
		r.mu.Lock()
		if len(r.jobs) == 0 {
			r.running = false
			r.mu.Unlock()
			return
		}
		job := r.jobs[0]
		r.jobs = r.jobs[1:]
		r.mu.Unlock()
		t.reaccommodate(r, job)
	}
}

// reaccomMoves says the carrier moves a record itself. A record that came
// over the link from a distribution system is that system's to move: it
// holds a copy, hears the schedule message and works its own queue.
func reaccomMoves(rec *pnr.PNR) bool {
	return rec.Origin.Channel != "typeb" && rec.Origin.Channel != "edifact"
}

// ReaccomClasses is the classes to ask for, for a passenger who held one:
// their own, and then the highest class of the cabin they paid for. A
// carrier moves a disrupted passenger into that cabin when the fare class
// is closed. It does not move them down a cabin without asking.
func ReaccomClasses(own string) []string {
	top := map[string]string{"F": "F", "C": "J", "Y": "Y"}[cabinOf(own)]
	if own == "" || own == top {
		return []string{top}
	}
	return []string{own, top}
}

// classRank orders the classes for the call on the last seat: the cabins
// from the front, and in a cabin the higher fare first.
func classRank(class string) int {
	for i, c := range tariff.Ladder() {
		if c == class {
			return i
		}
	}
	return len(tariff.Ladder())
}

// reaccommodate is one pass over one flight.
func (t *Tenant) reaccommodate(r *reaccom, job reaccomJob) {
	f, key := job.f, reaccomKey(job.f)
	done := func(pass []Moved) {
		r.mu.Lock()
		fl := r.flights[key]
		var view Reaccommodated
		if fl != nil {
			fl.waiting--
			fl.Working = fl.waiting > 0
			fl.Passes++
			for _, m := range pass {
				fl.by[m.Locator] = m
			}
			fl.tally()
			view = fl.Reaccommodated
		}
		r.mu.Unlock()
		if fl != nil && r.world.Done != nil {
			r.world.Done(view, pass)
		}
	}
	t.groundMu.Lock()
	today := t.day
	t.groundMu.Unlock()
	if !today.IsZero() && !today.Equal(job.day) {
		// The day ended while the pass waited: the book is the next day's.
		done(nil)
		return
	}
	ctx, cancel := context.WithTimeout(t.bootCtx, 10*time.Minute)
	defer cancel()
	r.mu.Lock()
	r.stop = cancel
	r.mu.Unlock()
	wire := strings.ToUpper(job.day.Format("02Jan"))
	onFlight := func(rec *pnr.PNR) *pnr.Segment {
		for i := range rec.Segments {
			sg := &rec.Segments[i]
			if store.SegmentOnFlight(sg, f.Carrier+f.Number, wire) && sg.Board == f.From {
				return sg
			}
		}
		return nil
	}
	// What the book holds on the flight before the pass.
	recs, err := t.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wire, 5000)
	if err != nil {
		t.log.Warn("reaccommodation could not read the flight's bookings", "flight", f.Carrier+f.Number, "err", err)
		done(nil)
		return
	}
	class := map[string]string{}
	bookings, seats, elsewhere := 0, 0, 0
	for _, rec := range recs {
		sg := onFlight(rec)
		if sg == nil {
			continue
		}
		if !reaccomMoves(rec) {
			elsewhere += sg.Seats
			continue
		}
		bookings++
		seats += sg.Seats
		class[rec.RecordLocator] = sg.Class
		if r.world.Known != nil {
			r.world.Known(rec.RecordLocator)
		}
	}
	r.mu.Lock()
	if fl := r.flights[key]; fl != nil && fl.Passes == 0 {
		fl.Bookings, fl.Seats, fl.Elsewhere = bookings, seats, elsewhere
	}
	r.mu.Unlock()

	inner := r.world.Router(f.Carrier, f, job.day, job.policy)
	reissued := map[string]bool{}
	e := &irops.Engine{
		Gateway: t.Gateway, Store: t.Store, Queues: r.queues, By: "reaccom",
		MaxCandidates: 6, ReplyTimeout: 4 * time.Second, Log: t.log,
		Departed: r.world.Departed, ClassOrder: ReaccomClasses,
		// A flight that is put back while the pass is at work keeps the
		// passengers that the pass has not come to.
		Moves: func(rec *pnr.PNR) bool { return reaccomMoves(rec) && !r.stopped(key) },
		// The call on the seats: the cabins from the front, the higher
		// fare first in a cabin, and then the first booked.
		Before: func(a, b *pnr.PNR) bool {
			ca, cb := classRank(class[a.RecordLocator]), classRank(class[b.RecordLocator])
			if ca != cb {
				return ca < cb
			}
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.Before(b.CreatedAt)
			}
			return a.RecordLocator < b.RecordLocator
		},
		Routes: irops.RouterFunc(func(ctx context.Context, tr irops.Trip) ([]irops.Routing, error) {
			all, err := inner.Routings(ctx, tr)
			if err != nil {
				return nil, err
			}
			out := all[:0]
			for _, rt := range all {
				if t.reachable(r, rt) {
					out = append(out, rt)
				}
			}
			return out, nil
		}),
		OnAsked: func(c irops.Candidate, class, status string) {
			if c.Carrier == t.Carrier.Designator {
				return
			}
			// Another carrier that does not answer is not asked all day.
			r.mu.Lock()
			if status == "" || status == "HN" || status == "PN" {
				r.deaf[c.Carrier]++
			} else {
				r.deaf[c.Carrier] = 0
			}
			r.mu.Unlock()
		},
		// The ticket of a passenger who is moved has a coupon for the
		// cancelled flight and none for the new flights. The involuntary
		// reissue exchanges it for a document over the flights now held, as
		// a distribution system's engine does for the bookings that it
		// moves. A record with no ticket has nothing to reissue.
		OnRebooked: func(ctx context.Context, item *store.QueueItem, out irops.Outcome) {
			rec, err := t.Store.GetPNR(ctx, out.Locator)
			if err != nil || len(rec.FlightTickets()) == 0 {
				return
			}
			if _, err := t.Gateway.Exchange(ctx, out.Locator, gateway.ExchangeOptions{By: "reaccom", Reason: item.Reason}); err != nil {
				t.log.Debug("reaccommodation: the ticket was not reissued", "locator", out.Locator, "err", err)
				return
			}
			reissued[out.Locator] = true
		},
	}
	outs, err := e.Reaccommodate(ctx, irops.FlightRef{Carrier: f.Carrier, FlightNum: f.Number, Date: job.day, Board: f.From}, job.reason)
	if err != nil {
		t.log.Warn("reaccommodation did not finish", "flight", f.Carrier+f.Number, "err", err)
	}
	// The flights that gained or lost a passenger tell their airports, if
	// their name lists have gone.
	touched := map[string]world.Flight{}
	pass := make([]Moved, 0, len(outs))
	for _, o := range outs {
		m := Moved{Locator: o.Locator, Seats: o.Seats, Class: class[o.Locator], Kind: o.Kind, Left: o.Left, Reissued: reissued[o.Locator]}
		for _, sg := range o.Held {
			m.To = append(m.To, fmt.Sprintf("%s%s %s-%s %s %s", sg.Carrier, sg.FlightNum, sg.Board, sg.Off, sg.WireDate, sg.DepartTime))
			if m.Carrier == "" && sg.Carrier != t.Carrier.Designator {
				m.Carrier = sg.Carrier
			}
		}
		pass = append(pass, m)
		for _, sg := range append(append([]pnr.Segment(nil), o.Held...), o.Dropped...) {
			if g, ok := r.legs[strings.TrimLeft(sg.FlightNum, "0")+"/"+sg.Board]; ok && sg.Carrier == t.Carrier.Designator && sg.WireDate == wire {
				touched[reaccomKey(g)] = g
			}
		}
	}
	keys := make([]string, 0, len(touched))
	for k := range touched {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := t.SendADL(ctx, touched[k], job.day); err != nil {
			t.log.Debug("reaccommodation: the name list was not amended", "flight", touched[k].Carrier+touched[k].Number, "err", err)
		}
	}
	done(pass)
}

// reachable says every carrier of a routing can be asked for a seat, and
// makes the link to one that has none yet.
func (t *Tenant) reachable(r *reaccom, rt irops.Routing) bool {
	for _, c := range rt.Legs {
		if c.Carrier == t.Carrier.Designator {
			continue
		}
		r.mu.Lock()
		deaf := r.deaf[c.Carrier] >= 2
		r.mu.Unlock()
		if deaf {
			return false
		}
		if t.Gateway.PeerForCarrier(c.Carrier) != nil {
			continue
		}
		addr := ""
		if r.world.Address != nil {
			addr = r.world.Address(c.Carrier)
		}
		if addr == "" {
			return false
		}
		t.Gateway.AddPeer(&gateway.Peer{Name: c.Carrier, Carrier: c.Carrier, Format: store.FormatTypeB, TTYAddress: addr})
	}
	return true
}

// tally counts a flight's bookings by what became of them, and orders
// the list: the parties left behind first, then the largest.
func (fl *reaccomFlight) tally() {
	fl.Moved, fl.Left, fl.Reissued, fl.ByKind = 0, 0, 0, map[string]int{}
	fl.List = fl.List[:0]
	for _, m := range fl.by {
		if m.Reissued {
			fl.Reissued++
		}
		if m.Left != "" {
			fl.Left += m.Seats
		} else {
			fl.Moved += m.Seats
			fl.ByKind[m.Kind] += m.Seats
		}
		fl.List = append(fl.List, m)
	}
	sort.Slice(fl.List, func(i, j int) bool {
		a, b := fl.List[i], fl.List[j]
		if (a.Left != "") != (b.Left != "") {
			return a.Left != ""
		}
		if a.Seats != b.Seats {
			return a.Seats > b.Seats
		}
		return a.Locator < b.Locator
	})
}

// Reaccommodation is the day's cancelled flights and what became of
// their passengers, the latest departure last. list says whether each
// flight carries its bookings.
func (t *Tenant) Reaccommodation(list bool) []Reaccommodated {
	r := t.desk()
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Reaccommodated, 0, len(r.flights))
	for _, fl := range r.flights {
		out = append(out, fl.view(list))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DepMin != out[j].DepMin {
			return out[i].DepMin < out[j].DepMin
		}
		return out[i].Flight+out[i].Board < out[j].Flight+out[j].Board
	})
	return out
}

// ReaccommodationOf is one cancelled flight with its bookings.
func (t *Tenant) ReaccommodationOf(f world.Flight) (Reaccommodated, bool) {
	r := t.desk()
	if r == nil {
		return Reaccommodated{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	fl, ok := r.flights[reaccomKey(f)]
	if !ok {
		return Reaccommodated{}, false
	}
	return fl.view(true), true
}

// resetReaccom forgets the day's passes when the day ends. The standing
// policy stays.
func (t *Tenant) resetReaccom() {
	r := t.desk()
	if r == nil {
		return
	}
	r.mu.Lock()
	r.jobs = nil
	r.flights = map[string]*reaccomFlight{}
	r.deaf = map[string]int{}
	if r.stop != nil {
		r.stop()
	}
	r.mu.Unlock()
}
