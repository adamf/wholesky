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
	"github.com/adamf/jetway/pkg/notify"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/queue"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/laws"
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
	// Minute, when set, is the minute of the world's day. The carrier
	// reads it for when a passenger was told of a cancellation
	// (notices.go). Unset, every passenger was told at minute 0. Now is
	// the same moment as a date and a time, for the notices: a passenger
	// whose flight leaves on that day is told by text message.
	Minute func() int
	Now    func() time.Time
	// Refunded, when set, is told a booking whose passenger asks for the
	// money back, before the booking is cancelled. The world has counted
	// the fare, and counts the refund: it must not take the cancelled
	// record for a traveller who cancelled before the day.
	Refunded func(locator string)
	// MayRefund, when set, says a passenger of a flight that is this late
	// may have the money back, by the law that covers the flight
	// (delays.go). Unset, no passenger answers a delay.
	MayRefund func(f world.Flight, depDelay, arrDelay int) bool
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
	// Told says a notice of the cancellation or of the new flights reached
	// the party, and ToldAt is the minute of the day of the first one.
	// Home says the party was told before it left home, and its trip
	// begins on the cancelled flight: it waits at home, and does not come
	// to the counter of the cancelled flight (notices.go).
	Told   bool `json:"told,omitempty"`
	ToldAt int  `json:"told_at,omitempty"`
	Home   bool `json:"home,omitempty"`
	// Answer is what a party with new flights answered: accepted, another
	// flight, or refund. A party that was told answers when it is told. A
	// party that was not told answers at the airport, and AnswersAt is the
	// minute of the day at which it is there: Answer is empty until then.
	// Refunded says the party asked for the money back and has it: it
	// holds no flight, and its seats are counted apart from the seats
	// moved and the seats left.
	Answer    string `json:"answer,omitempty"`
	AnswersAt int    `json:"answers_at,omitempty"`
	Refunded  bool   `json:"refunded,omitempty"`
	// Late is the minutes by which the flights that the pass gave the
	// party reach the end of its trip later than the flights that it held,
	// by the schedules. Early is the minutes by which the first of them
	// leaves before the cancelled flight was to leave, and 0 when it
	// leaves later. The law reads both for what the party is owed
	// (offered.go). A party that then asked for another flight, or for the
	// money back, keeps the times of the flights that it was offered.
	Late  int `json:"late,omitempty"`
	Early int `json:"early,omitempty"`
	// Coupons is the booking's tickets as they are when the list is read:
	// each ticket as the flights of its coupons with the status of each
	// (CouponMeaning), and equal tickets counted. It is on the list of 1
	// flight, and not in the day's sums.
	Coupons string `json:"coupons,omitempty"`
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
	// flight: each booking that the flight had at a time when it was
	// cancelled, 1 time. A booking that was moved before the flight was put
	// back is in the count, and so is one that was sold after it came back
	// and is on it when it is cancelled again. Elsewhere is the seats of
	// the bookings that a distribution system holds and moves itself,
	// counted in the same way.
	Bookings  int `json:"bookings"`
	Seats     int `json:"seats"`
	Elsewhere int `json:"elsewhere"`
	// OnFlight is the seats of Seats that no pass has come to: they are
	// on the flight still. On a flight that was put back they fly on it.
	// OnFlight, Moved, Left and Refunded add up to Seats at each moment
	// (laws.Counted).
	OnFlight int `json:"on_flight"`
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
	// Told is the seats of the parties that a notice reached, and Home
	// those of them who were told before they left home. Answers is the
	// parties with new flights, by what they answered. ToAnswer is the
	// seats of the parties that were not told and have not been to the
	// airport yet: they are in Moved, and have no answer. Refunded is the
	// seats of the parties that asked for the money back: they are not in
	// Moved and not in Left.
	Told     int            `json:"told"`
	Home     int            `json:"home"`
	Answers  map[string]int `json:"answers,omitempty"`
	ToAnswer int            `json:"to_answer"`
	Refunded int            `json:"refunded"`
}

type reaccomJob struct {
	f      world.Flight
	day    time.Time
	reason string
	policy string
	// again is the booking of a party that answers, or that asked for
	// another flight than the one it was moved to, and refs the segments
	// that it was moved to. It is empty for a pass over the flight.
	again string
	refs  []int
	// asks says the party has not answered yet: it was not told, and
	// answers at the airport at the minute at. tomorrow says a flight that
	// it was moved to leaves on another day.
	asks     bool
	at       int
	tomorrow bool
	// delay says the party answers a long delay of the flight, and not a
	// cancellation. sooner is then the minute of the day at which the
	// delayed flight now lands: another flight for the party lands before
	// it (delays.go).
	delay  bool
	sooner int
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
	// tell says whether and when the carrier tells its passengers of a
	// cancellation, and notifier makes the notices (notices.go).
	tell     string
	notifier *notify.Notifier
	// delays are the flights whose announced delay lets their passengers
	// ask for the money back. newTimes is the minute at which a notice of
	// new times reached each booking of a flight, and answered the
	// bookings that have answered a delay today (delays.go).
	delays   map[string]*delayedFlight
	newTimes map[string]map[string]int
	// answered is the flight whose delay each booking has answered today,
	// by the booking's locator: a party answers for 1 flight in a day, and
	// again for that flight when its delay grows.
	answered map[string]string
	// times is what each party holds of the time of each flight
	// (retime.go). timeMu is held for 1 telling, and sweeping says the
	// minute's pass is telling.
	times    map[string]*flightTimes
	timeMu   sync.Mutex
	sweeping bool
}

type reaccomFlight struct {
	Reaccommodated
	waiting int
	by      map[string]Moved
	// stopped says the flight was put back, and no more of its passengers
	// are moved (reinstate.go).
	stopped bool
	// heard is the first word that each booking had of the cancellation,
	// by its locator.
	heard map[string]heard
	// waits are the parties that were not told and are not at the airport
	// yet, by their locators: each answers when it is there (notices.go).
	waits map[string]reaccomJob
	// had is the seats of each booking of the carrier's own book that the
	// flight had at a time when it was cancelled, by the locator, and
	// elsewhere the same for the bookings that a distribution system holds.
	had, elsewhere map[string]int
}

// count takes the bookings that a pass found on the flight into the
// flight's count. on is the seats of each booking of the carrier's own
// book that holds the flight now, and elsewhere those of the bookings
// that a distribution system holds. The caller holds the lock.
//
// A booking is counted 1 time, however many times the flight is cancelled.
// Until 31 December 2026 the count was that of the first pass. A flight
// that was put back, sold more seats and was cancelled again then had more
// passengers moved, left and refunded than passengers.
func (fl *reaccomFlight) count(on, elsewhere map[string]int) {
	for loc, m := range fl.by {
		_, here := on[loc]
		switch {
		case !here && m.Left != "":
			// A party that a pass left with no flight, and that holds the
			// flight no more, is no passenger of it.
			delete(fl.by, loc)
		case here && m.Left == "":
			// A party that was moved, and holds the flight again: it is on
			// the flight, and this pass says what becomes of it.
			delete(fl.by, loc)
		}
	}
	fl.had = map[string]int{}
	for loc, n := range on {
		fl.had[loc] = n
	}
	for loc, m := range fl.by {
		if _, here := fl.had[loc]; !here {
			fl.had[loc] = m.Seats
		}
	}
	if fl.elsewhere == nil {
		fl.elsewhere = map[string]int{}
	}
	for loc, n := range elsewhere {
		fl.elsewhere[loc] = n
	}
	fl.Bookings, fl.Seats, fl.Elsewhere = len(fl.had), 0, 0
	for _, n := range fl.had {
		fl.Seats += n
	}
	for _, n := range fl.elsewhere {
		fl.Elsewhere += n
	}
	fl.tally()
}

// Counted is the passengers of the flight by their state, for the
// invariant that the states add up (laws.Counted).
func (r Reaccommodated) Counted() laws.Counted {
	return laws.Counted{Flight: r.Flight + " from " + r.Board, Had: r.Seats, OnFlight: r.OnFlight, Moved: r.Moved, Left: r.Left, Refunded: r.Refunded}
}

// view is the flight's record as a caller reads it, with each booking
// when list says so.
func (fl *reaccomFlight) view(list bool) Reaccommodated {
	v := fl.Reaccommodated
	v.ByKind = map[string]int{}
	for k, n := range fl.ByKind {
		v.ByKind[k] = n
	}
	v.Answers = nil
	for k, n := range fl.Answers {
		if v.Answers == nil {
			v.Answers = map[string]int{}
		}
		v.Answers[k] = n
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
		queues: &queue.Manager{Store: t.Store, Log: t.log}, tell: TellAtOnce}
	r.notifier = &notify.Notifier{Sink: noticeSink{carrier: t.Carrier.Designator, r: r}, Log: t.log, Keep: 200000, Now: w.Now}
	for _, f := range t.timetable() {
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
	fl := r.flight(f, reason)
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

// flight is the record of a cancelled flight, made when the flight has
// none. The caller holds the lock.
func (r *reaccom) flight(f world.Flight, reason string) *reaccomFlight {
	fl := r.flights[reaccomKey(f)]
	if fl == nil {
		fl = &reaccomFlight{by: map[string]Moved{}, heard: map[string]heard{}, waits: map[string]reaccomJob{}}
		fl.Flight, fl.Board, fl.Off, fl.DepMin, fl.Reason = f.Carrier+f.Number, f.From, f.To, f.DepMin, reason
		r.flights[reaccomKey(f)] = fl
	}
	return fl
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
		switch {
		case job.delay:
			t.answerDelayed(r, job)
		case job.asks:
			t.answerAtAirport(r, job)
		case job.again != "":
			t.moveAgain(r, job)
		default:
			t.reaccommodate(r, job)
		}
	}
}

// reaccomMoves says the carrier moves a record itself. A record that came
// over the link from a distribution system is that system's to move: it
// holds a copy, hears the schedule message and works its own queue.
//
// Jetway gives a record that a teletype link made the channel typeb. A
// record that an EDIFACT link made has the system that sent it as its
// party, from the message's own segment for the originator, and no
// channel. Until 26 December 2026 only the channel was read: a carrier that
// speaks EDIFACT took such a record for its own, and the carrier and the
// distribution system both moved the passenger. Each record that the
// carrier or the day's fill makes has a channel.
func reaccomMoves(rec *pnr.PNR) bool {
	switch rec.Origin.Channel {
	case "typeb", "edifact":
		return false
	case "":
		return rec.Origin.Party == ""
	}
	return true
}

// ReaccomClasses is the classes to ask for, for a passenger who held one:
// their own, and then the highest class of the cabin they paid for. A
// carrier moves a disrupted passenger into that cabin when the fare class
// is closed. It does not move them down a cabin without asking.
func ReaccomClasses(own string) []string {
	top := map[string]string{"F": "F", "C": "J", "W": "W", "Y": "Y"}[cabinOf(own)]
	if own == "" || own == top {
		return []string{top}
	}
	return []string{own, top}
}

// classRank orders the classes for the call on the last seat: the cabins
// from the front, and in a cabin the higher fare first.
func classRank(class string) int {
	order := tariff.ByCabin()
	for i, c := range order {
		if c == class {
			return i
		}
	}
	return len(order)
}

// callOrder is the order in which the bookings of a cancelled flight are
// moved. class is the class that each booking holds on the flight, by
// its locator.
func (t *Tenant) callOrder(class map[string]string) func(a, b *pnr.PNR) bool {
	return func(a, b *pnr.PNR) bool {
		ca, cb := classRank(class[a.RecordLocator]), classRank(class[b.RecordLocator])
		if cabinOf(class[a.RecordLocator]) != cabinOf(class[b.RecordLocator]) {
			return ca < cb
		}
		if ra, rb := t.recordRank(a), t.recordRank(b); ra != rb {
			return ra > rb
		}
		if ca != cb {
			return ca < cb
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		return a.RecordLocator < b.RecordLocator
	}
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
	onFlight := func(rec *pnr.PNR) *pnr.Segment { return segmentOn(rec, f, wire) }
	// What the book holds on the flight before the pass.
	recs, err := t.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wire, 5000)
	if err != nil {
		t.log.Warn("reaccommodation could not read the flight's bookings", "flight", f.Carrier+f.Number, "err", err)
		done(nil)
		return
	}
	class := map[string]string{}
	// lead is the surname that each booking's party has on the airport's
	// list: the first passenger's. begins says the booking's trip
	// begins on this flight.
	lead := map[string]string{}
	begins := map[string]bool{}
	// held is the other flights that each booking holds before the pass.
	held := map[string]map[string]bool{}
	on, elsewhere := map[string]int{}, map[string]int{}
	for _, rec := range recs {
		sg := onFlight(rec)
		if sg == nil {
			continue
		}
		if !reaccomMoves(rec) {
			elsewhere[rec.RecordLocator] = sg.Seats
			continue
		}
		on[rec.RecordLocator] = sg.Seats
		class[rec.RecordLocator] = sg.Class
		if len(rec.Passengers) > 0 {
			lead[rec.RecordLocator] = rec.Passengers[0].Surname
		}
		begins[rec.RecordLocator] = beginsOn(rec, sg)
		held[rec.RecordLocator] = heldBeside(rec, sg)
		if r.world.Known != nil {
			r.world.Known(rec.RecordLocator)
		}
	}
	r.mu.Lock()
	if fl := r.flights[key]; fl != nil {
		fl.count(on, elsewhere)
	}
	r.mu.Unlock()

	reissued := map[string]bool{}
	e := t.reaccomEngine(r, job, reissued)
	// A flight that is put back while the pass is at work keeps the
	// passengers that the pass has not come to.
	e.Moves = func(rec *pnr.PNR) bool { return reaccomMoves(rec) && !r.stopped(key) }
	// The call on the seats: the cabins from the front, the higher fare
	// first in a cabin, and then the first booked. Where the carrier runs
	// its frequent flyer programme, a member's booking is before another
	// in a cabin, and a higher tier before a lower (loyalty.go).
	e.Before = t.callOrder(class)
	outs, err := e.Reaccommodate(ctx, irops.FlightRef{Carrier: f.Carrier, FlightNum: f.Number, Date: job.day, Board: f.From}, job.reason)
	if err != nil {
		t.log.Warn("reaccommodation did not finish", "flight", f.Carrier+f.Number, "err", err)
	}
	// The flights that gained or lost a passenger tell their airports, if
	// their name lists have gone.
	touched := map[string]world.Flight{}
	touch := func(segs ...pnr.Segment) { t.ownLegs(r, wire, touched, segs...) }
	now := 0
	if r.world.Minute != nil {
		now = r.world.Minute()
	}
	pass := make([]Moved, 0, len(outs))
	var again, waits []reaccomJob
	for _, o := range outs {
		m := t.movedOf(o, class[o.Locator], reissued[o.Locator])
		m.Late, m.Early = t.offered(r, f, wire, o, held[o.Locator])
		touch(o.Held...)
		touch(o.Dropped...)
		// What the party was told, and what it answers (notices.go).
		h, told := r.heardOf(key, o.Locator)
		if told {
			m.Told, m.ToldAt = true, h.at
			m.Home = begins[o.Locator] && t.stayedHome(o.Locator, lead[o.Locator], m.Class, f, job.day, h.at)
		}
		if m.Left == "" {
			ask := reaccomJob{f: f, day: job.day, reason: job.reason, policy: job.policy, again: o.Locator}
			for _, sg := range o.Held {
				ask.refs = append(ask.refs, sg.Ref)
				ask.tomorrow = ask.tomorrow || sg.WireDate != wire
			}
			// A party that was told answers now. A party that was not told
			// answers at the airport: now when it is there, and when it
			// comes when it is not.
			ask.at = t.CounterMinute(o.Locator, lead[o.Locator], m.Class, f, job.day)
			if !told && now < ask.at {
				ask.asks, m.AnswersAt = true, ask.at
				waits = append(waits, ask)
			} else {
				switch m.Answer = answerOf(o.Locator, ask.tomorrow); m.Answer {
				case AnswerRefund:
					// The party was moved in this pass. No airport has it on
					// the new flight yet, and it has the refund.
					if _, err := (laws.Passenger{Booking: o.Locator, Is: laws.PaxMoved, Cancelled: true}).Ask(laws.Refund); err != nil {
						m.Answer = AnswerNoRefund
						break
					}
					t.refund(ctx, r, ask)
					m.Refunded = true
				case AnswerAnother:
					again = append(again, ask)
				}
			}
		}
		pass = append(pass, m)
	}
	t.amendLists(ctx, touched, job.day)
	// The parties that asked for another flight are tried when the pass
	// has ended, in the order of the pass and behind the passes that wait.
	// They are on the desk's list before the pass is counted as ended, so
	// that the flight reads as at work until the last of them is done. A
	// party that answers at the airport waits there (AtTheAirport).
	r.mu.Lock()
	if fl := r.flights[key]; fl != nil && !fl.stopped {
		fl.waiting += len(again)
		r.jobs = append(r.jobs, again...)
		for _, w := range waits {
			fl.waits[w.again] = w
		}
	}
	r.mu.Unlock()
	done(pass)
}

// beginsOn says a booking's trip begins on a segment: no other flight
// of the booking is before it.
func beginsOn(rec *pnr.PNR, sg *pnr.Segment) bool {
	for i := range rec.Segments {
		if rec.Segments[i].Type == pnr.SegmentAir {
			return &rec.Segments[i] == sg
		}
	}
	return false
}

// reaccomEngine is the engine of 1 pass, or of 1 party that asks for
// another flight: jetway's reaccommodation with the world's routings, the
// carrier's cabins, and the reissue of the tickets. reissued is told each
// booking whose tickets the engine reissues.
func (t *Tenant) reaccomEngine(r *reaccom, job reaccomJob, reissued map[string]bool) *irops.Engine {
	inner := r.world.Router(job.f.Carrier, job.f, job.day, job.policy)
	return &irops.Engine{
		Gateway: t.Gateway, Store: t.Store, Queues: r.queues, By: "reaccom",
		MaxCandidates: 6, ReplyTimeout: 4 * time.Second, Log: t.log,
		Departed: r.world.Departed, ClassOrder: ReaccomClasses,
		// The passengers are told what the engine did, unless the carrier
		// tells nobody.
		Notify: r.telling(),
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
		// moves. A record with no ticket has nothing to reissue. A leg
		// that the passenger flew before has a flown coupon, which stays
		// on the old document: the new one has no coupon for that leg.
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
}

// movedOf is a booking of a cancelled flight as the list has it, from the
// engine's outcome for it.
func (t *Tenant) movedOf(o irops.Outcome, class string, reissued bool) Moved {
	m := Moved{Locator: o.Locator, Seats: o.Seats, Class: class, Kind: o.Kind, Left: o.Left, Reissued: reissued}
	for _, sg := range o.Held {
		m.To = append(m.To, fmt.Sprintf("%s%s %s-%s %s %s", sg.Carrier, sg.FlightNum, sg.Board, sg.Off, sg.WireDate, sg.DepartTime))
		if m.Carrier == "" && sg.Carrier != t.Carrier.Designator {
			m.Carrier = sg.Carrier
		}
	}
	return m
}

// ownLegs puts the carrier's own flights of a date, among the segments
// given, into a list of the flights that gained or lost a passenger.
func (t *Tenant) ownLegs(r *reaccom, wire string, touched map[string]world.Flight, segs ...pnr.Segment) {
	for _, sg := range segs {
		if g, ok := r.legs[strings.TrimLeft(sg.FlightNum, "0")+"/"+sg.Board]; ok && sg.Carrier == t.Carrier.Designator && sg.WireDate == wire {
			touched[reaccomKey(g)] = g
		}
	}
}

// amendLists sends the airport of each flight that gained or lost a
// passenger an amended name list, in the order of the flights' keys.
func (t *Tenant) amendLists(ctx context.Context, touched map[string]world.Flight, day time.Time) {
	keys := make([]string, 0, len(touched))
	for k := range touched {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := t.SendADL(ctx, touched[k], day); err != nil {
			t.log.Debug("reaccommodation: the name list was not amended", "flight", touched[k].Carrier+touched[k].Number, "err", err)
		}
	}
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
	fl.Told, fl.Home, fl.Refunded, fl.Answers, fl.ToAnswer = 0, 0, 0, nil, 0
	fl.List = fl.List[:0]
	for _, m := range fl.by {
		if m.Reissued {
			fl.Reissued++
		}
		switch {
		case m.Refunded:
			// A party that has its money back holds no flight.
			fl.Refunded += m.Seats
		case m.Left != "":
			fl.Left += m.Seats
		default:
			fl.Moved += m.Seats
			fl.ByKind[m.Kind] += m.Seats
			if m.Answer == "" && m.AnswersAt > 0 {
				fl.ToAnswer += m.Seats
			}
		}
		if m.Told {
			fl.Told += m.Seats
		}
		if m.Home {
			fl.Home += m.Seats
		}
		if m.Answer != "" {
			if fl.Answers == nil {
				fl.Answers = map[string]int{}
			}
			fl.Answers[m.Answer]++
		}
		fl.List = append(fl.List, m)
	}
	fl.OnFlight = fl.Seats - fl.Moved - fl.Left - fl.Refunded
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
	fl, ok := r.flights[reaccomKey(f)]
	if !ok {
		r.mu.Unlock()
		return Reaccommodated{}, false
	}
	v := fl.view(true)
	r.mu.Unlock()
	// The tickets of each booking, as the book has them now: a coupon
	// changes at the airport after the pass has ended.
	for i := range v.List {
		if rec, err := t.Store.GetPNR(context.Background(), v.List[i].Locator); err == nil {
			v.List[i].Coupons = documentsOf(rec)
		}
	}
	return v, true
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
	r.delays, r.newTimes, r.answered, r.times = nil, nil, nil, nil
	r.deaf = map[string]int{}
	if r.stop != nil {
		r.stop()
	}
	r.mu.Unlock()
	// The notices are a day's too: the next day's flight of the same
	// number is another flight.
	r.notifier.Reset()
}
