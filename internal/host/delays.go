package host

// The passengers of a long delay answer.
//
// A carrier that announces a delay tells its passengers the new times
// (notices.go). Until 25 December 2026 nobody answered: each passenger
// flew at the new time. A passenger of a long delay may have the money
// back, and the world gives the carrier the length from which that is so
// (ReaccomWorld.MayRefund, from internal/rights):
//
//   - Regulation (EC) 261/2004, Article 6(1)(iii): when the delay is at
//     least 5 hours, the passenger is offered the reimbursement of Article
//     8(1)(a). The delay is of the departure.
//   - 14 CFR 260.2 and 260.6: a flight that arrives 3 hours or more late on
//     a domestic itinerary of the United States, or 6 hours or more on an
//     international one, is significantly delayed, and the fare is owed
//     back to a passenger who declines the flight.
//   - Where neither rule is in force the world takes the carrier's own
//     conditions to give the money back from 5 hours. No rule was read for
//     that.
//
// What a passenger does is made up, and each number here is the world's.
// A party of a flight that is that late accepts the new time, asks for
// another flight, or asks for the money back. The shares are those of a
// party with a new flight after a cancellation (answerFor): of 100
// parties, 8 ask for the money back, 12 ask for another flight and 80
// accept, and 25 ask for the money back when the flight now leaves on the
// next day. A party has its own number for a delay (DelayDraw).
//
// No regulation gives another flight for a delay. The carrier offers one
// by its own policy, as the rule of the United States takes it to
// ("rebooking"): a way of today, under the carrier's reaccommodation
// policy, that lands before the delayed flight now lands. With no such
// way the party keeps its flight.
//
// As with a cancellation, the notice does not make the right. A party that
// is told answers when it is told. A party that was not reached answers at
// the airport, at the minute of the counter's draw, or at once when that
// minute has passed. The shares are the same.
//
// A party whose booking has a flight onward that the delay makes it miss
// does not answer. The airport's own draw of who misses a connection has
// such a passenger on the carrier's next flight (ground.go), so a
// passenger answers 1 time. A party answers for 1 flight in a day, and
// answers again for that flight when its delay grows (answerDelay).

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/rescode"

	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// whyDelayed is the reason on the refund and on the cancelled segment of a
// party that asks for the money back for a delay.
const whyDelayed = "the flight is delayed, and the passenger asked for the money back"

// DelayedParty is 1 booking of a delayed flight and what it answered.
type DelayedParty struct {
	Locator string `json:"locator"`
	Seats   int    `json:"seats"`
	Class   string `json:"class,omitempty"`
	// Connects says the delay breaks the party's connection to a flight
	// onward: the party does not answer.
	Connects bool `json:"connects,omitempty"`
	// Told says a notice of the new times reached the party, and ToldAt is
	// the minute of the day.
	Told   bool `json:"told,omitempty"`
	ToldAt int  `json:"told_at,omitempty"`
	// Answer is accepted, another flight, refund, or that no other flight
	// lands sooner. A party that was not told answers at the airport, at
	// the minute AnswersAt: Answer is empty until then.
	Answer    string `json:"answer,omitempty"`
	AnswersAt int    `json:"answers_at,omitempty"`
	// Refunded says the party has the money back and holds no seat on the
	// flight.
	Refunded bool `json:"refunded,omitempty"`
	// Kind, To, Carrier and Reissued are as for a party of a cancelled
	// flight (Moved), for a party that has another flight.
	Kind     string   `json:"kind,omitempty"`
	To       []string `json:"to,omitempty"`
	Carrier  string   `json:"carrier,omitempty"`
	Reissued bool     `json:"reissued,omitempty"`
}

// Delayed is 1 flight whose announced delay lets its passengers ask for
// the money back, and what they answered.
type Delayed struct {
	Flight   string `json:"flight"`
	Board    string `json:"board"`
	Off      string `json:"off"`
	DepMin   int    `json:"dep_min"`
	DepDelay int    `json:"dep_delay"`
	ArrDelay int    `json:"arr_delay"`
	// Bookings and Seats are what the carrier's own book held on the flight
	// when the delay was announced, and Elsewhere the seats of the bookings
	// that a distribution system holds. Working says an answer is waiting
	// or is being taken.
	Bookings  int  `json:"bookings"`
	Seats     int  `json:"seats"`
	Elsewhere int  `json:"elsewhere"`
	Working   bool `json:"working"`
	// Connecting is the seats of the parties whose connection the delay
	// breaks: they do not answer. Told is the seats of the parties that a
	// notice reached. Answers is the parties by what they answered.
	// ToAnswer is the seats of the parties that were not told and have not
	// been to the airport yet. Refunded is the seats of the parties that
	// have the money back, and Moved the seats of the parties that have
	// another flight, by the kind of way in ByKind.
	Connecting int            `json:"connecting"`
	Told       int            `json:"told"`
	Answers    map[string]int `json:"answers,omitempty"`
	ToAnswer   int            `json:"to_answer"`
	Refunded   int            `json:"refunded"`
	Moved      int            `json:"moved"`
	ByKind     map[string]int `json:"by_kind,omitempty"`
	// List is each booking, in the order of the locators.
	List []DelayedParty `json:"list,omitempty"`
}

// delayedFlight is the desk's record of a delayed flight.
type delayedFlight struct {
	Delayed
	// right says the delay as it is now gives the right to the money back.
	right   bool
	waiting int
	by      map[string]DelayedParty
	// waits are the parties that were not told and are not at the airport
	// yet, by their locators.
	waits map[string]reaccomJob
}

// DelayDraw is a party's own number for its answer to a delay, from 0 to
// 1. It is made from the booking's locator, and it is another number than
// the party has for a cancellation (AnswerDraw). A test of the world reads
// it to choose its bookings.
func DelayDraw(locator string) float64 {
	return (float64((hashOf(locator+"delayed")/7)%1000) + 0.5) / 1000
}

// heardTimes is told that a notice of new times reached a booking. The
// caller holds the lock.
func (r *reaccom) heardTimes(key, locator string, at int) {
	if r.newTimes == nil {
		r.newTimes = map[string]map[string]int{}
	}
	if r.newTimes[key] == nil {
		r.newTimes[key] = map[string]int{}
	}
	if _, ok := r.newTimes[key][locator]; !ok {
		r.newTimes[key][locator] = at
	}
}

// minutesOfHHMM reads a record's HHMM as minutes of the day, and false for a
// text that is no time.
func minutesOfHHMM(hhmm string) (int, bool) {
	if len(hhmm) != 4 {
		return 0, false
	}
	n := 0
	for _, c := range hhmm {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n/100*60 + n%100, true
}

// breaksConnection says a delay of a flight makes a booking miss a flight
// onward: the booking has a seat on a flight of the same date that boards
// where the delayed flight lands, and the delayed flight now lands later
// than the station's minimum connecting time before that flight leaves.
// The flight onward leaves at the time that the day gives it, when the
// carrier flies it.
func (t *Tenant) breaksConnection(r *reaccom, rec *pnr.PNR, sg *pnr.Segment, f world.Flight, day time.Time, arrDelay int) bool {
	lands := f.ArrMin + arrDelay
	for i := range rec.Segments {
		on := &rec.Segments[i]
		if on == sg || on.Type != pnr.SegmentAir || on.Board != f.To || on.WireDate != sg.WireDate || !rescode.ActionCode(on.Status).Confirmed() {
			continue
		}
		leaves, connect := 0, minimumConnection
		if g, ok := r.legs[strings.TrimLeft(on.FlightNum, "0")+"/"+on.Board]; ok && on.Carrier == t.Carrier.Designator {
			leaves, connect = g.DepMin, t.connectTime(f, g)
			if t.departureDelay != nil {
				leaves += t.departureDelay(g, day)
			}
		} else if m, ok := minutesOfHHMM(on.DepartTime); ok {
			leaves = m
		} else {
			continue
		}
		if leaves < f.DepMin {
			// A flight that the booking has before the delayed one.
			continue
		}
		if lands+connect > leaves {
			return true
		}
	}
	return false
}

// answerDelay has the passengers of a flight answer a delay that the
// carrier has announced, when the delay is long enough for the money back.
// The parties that were told answer now, on the desk's list. The others
// answer at the airport (AtTheAirport).
//
// A right follows the last time (docs/laws.md, C3). The carrier calls
// this each time that it tells a time of the flight. When the delay grows,
// each party that still holds the flight answers again, against the new
// times: a party that accepted 3 hours can ask for the money back when the
// flight now leaves on the next day. When the delay is shorter and still
// long, the parties that wait answer against the new times. When the delay
// falls under the limit, a party that has not answered has no refund and
// no other flight. Until 31 December 2026 the passengers answered the
// first delay that the carrier announced, and no other.
func (t *Tenant) answerDelay(ctx context.Context, f world.Flight, day time.Time, depDelay, arrDelay int) {
	r := t.desk()
	if r == nil || r.world.MayRefund == nil {
		return
	}
	key := reaccomKey(f)
	may := r.world.MayRefund(f, depDelay, arrDelay)
	r.mu.Lock()
	fl := r.delays[key]
	if !may {
		if fl != nil {
			// The delay as it is now gives no right.
			fl.DepDelay, fl.ArrDelay, fl.right = depDelay, arrDelay, false
			// A party that waits for the airport is no longer to answer.
			// Its question stays on the list: the machine of the passenger
			// refuses it when its minute comes, as it refuses an answer
			// that is in the desk's queue now (answerDelayed).
			for loc := range fl.waits {
				if m, ok := fl.by[loc]; ok {
					m.AnswersAt = 0
					fl.by[loc] = m
				}
			}
			fl.tally()
		}
		r.mu.Unlock()
		return
	}
	if r.delays == nil {
		r.delays = map[string]*delayedFlight{}
	}
	first := fl == nil
	if first {
		fl = &delayedFlight{by: map[string]DelayedParty{}, waits: map[string]reaccomJob{}}
		fl.Flight, fl.Board, fl.Off, fl.DepMin = f.Carrier+f.Number, f.From, f.To, f.DepMin
		r.delays[key] = fl
	}
	grew := first || !fl.right || depDelay > fl.DepDelay || arrDelay > fl.ArrDelay
	fl.DepDelay, fl.ArrDelay, fl.right = depDelay, arrDelay, true
	sooner, tomorrow := f.ArrMin+arrDelay, t.leavesNextDay(f.DepMin+depDelay)
	if !grew {
		for loc, w := range fl.waits {
			w.sooner, w.tomorrow = sooner, tomorrow
			fl.waits[loc] = w
		}
		fl.tally()
		r.mu.Unlock()
		return
	}
	policy := r.policy
	heard := map[string]int{}
	for loc, at := range r.newTimes[key] {
		heard[loc] = at
	}
	if ft := r.times[key]; ft != nil {
		// The minute of the last notice: the one of the times as they are.
		for loc, at := range ft.at {
			heard[loc] = at
		}
	}
	r.mu.Unlock()

	wire := strings.ToUpper(day.Format("02Jan"))
	recs, err := t.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wire, 5000)
	if err != nil {
		t.log.Warn("the bookings of a delayed flight could not be read for their answers", "flight", f.Carrier+f.Number, "err", err)
		return
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].RecordLocator < recs[j].RecordLocator })
	now := 0
	if r.world.Minute != nil {
		now = r.world.Minute()
	}
	// Each party of the carrier's own book, and the question for it. The
	// counter's draw and the day's times are read with no lock held.
	type asked struct {
		m    DelayedParty
		ask  reaccomJob
		asks bool
	}
	var parties []asked
	elsewhere := 0
	for _, rec := range recs {
		sg := segmentOn(rec, f, wire)
		if sg == nil || !rescode.ActionCode(sg.Status).Confirmed() {
			continue
		}
		if !reaccomMoves(rec) {
			elsewhere += sg.Seats
			continue
		}
		a := asked{m: DelayedParty{Locator: rec.RecordLocator, Seats: sg.Seats, Class: sg.Class}}
		if at, ok := heard[rec.RecordLocator]; ok {
			a.m.Told, a.m.ToldAt = true, at
		}
		if t.breaksConnection(r, rec, sg, f, day, arrDelay) {
			a.m.Connects = true
		} else {
			lead := ""
			if len(rec.Passengers) > 0 {
				lead = rec.Passengers[0].Surname
			}
			a.asks = true
			a.ask = reaccomJob{f: f, day: day, reason: whyDelayed, policy: policy, again: rec.RecordLocator, refs: []int{sg.Ref},
				delay: true, sooner: sooner, tomorrow: tomorrow}
			a.ask.at = t.CounterMinute(rec.RecordLocator, lead, sg.Class, f, day)
		}
		parties = append(parties, a)
	}

	r.mu.Lock()
	if r.answered == nil {
		r.answered = map[string]string{}
	}
	fl.Elsewhere = max(fl.Elsewhere, elsewhere)
	asksAgain := map[string]bool{}
	var due []reaccomJob
	var known []string
	for _, a := range parties {
		// A party answers for 1 flight in a day, and again for that flight
		// when its delay grows.
		if on := r.answered[a.m.Locator]; a.asks && (on == "" || on == key) {
			r.answered[a.m.Locator] = key
			asksAgain[a.m.Locator] = true
			known = append(known, a.m.Locator)
			delete(fl.waits, a.m.Locator)
			if !a.m.Told && now < a.ask.at {
				a.m.AnswersAt = a.ask.at
				fl.waits[a.m.Locator] = a.ask
			} else {
				due = append(due, a.ask)
			}
		}
		fl.by[a.m.Locator] = a.m
	}
	// An answer to the delay as it was, which the desk has not taken yet,
	// is not taken: the party answers the delay as it is.
	rest := r.jobs[:0]
	for _, job := range r.jobs {
		if job.delay && reaccomKey(job.f) == key && asksAgain[job.again] {
			fl.waiting--
			continue
		}
		rest = append(rest, job)
	}
	r.jobs = rest
	fl.waiting += len(due)
	fl.tally()
	r.jobs = append(r.jobs, due...)
	start := len(due) > 0 && !r.running
	if start {
		r.running = true
	}
	r.mu.Unlock()
	// The world has counted the fare of each of these bookings, and must
	// not take a changed record for a new sale.
	if r.world.Known != nil {
		for _, loc := range known {
			r.world.Known(loc)
		}
	}
	if start {
		go t.workReaccom(r)
	}
}

// delaysDue takes the parties of delayed flights that were not told and
// are at the airport by a minute. The caller holds the lock.
func (r *reaccom) delaysDue(minute int) []reaccomJob {
	var due []reaccomJob
	for _, fl := range r.delays {
		for loc, w := range fl.waits {
			if w.at <= minute {
				due = append(due, w)
				delete(fl.waits, loc)
				fl.waiting++
				fl.Working = true
			}
		}
	}
	return due
}

// endDelay counts 1 answer of a delayed flight's party as done, and
// changes the party's line.
func (r *reaccom) endDelay(key, locator string, change func(m *DelayedParty)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fl := r.delays[key]
	if fl == nil {
		return
	}
	fl.waiting--
	if m, ok := fl.by[locator]; ok {
		change(&m)
		fl.by[locator] = m
	}
	fl.tally()
}

// answerDelayed is the answer of 1 party to a long delay: it accepts the
// new time, asks for another flight, or asks for the money back.
//
// A party that no longer holds the flight does not answer, and neither
// does a party of a flight that has been cancelled since: the passes of
// the cancellation have that party.
func (t *Tenant) answerDelayed(r *reaccom, job reaccomJob) {
	key := reaccomKey(job.f)
	ctx, cancel := context.WithTimeout(t.bootCtx, 2*time.Minute)
	defer cancel()
	rec, err := t.partyOf(ctx, job)
	if err != nil {
		// The party is still to answer: the list of the flight has it so.
		r.endDelay(key, job.again, func(*DelayedParty) {})
		return
	}
	var sg *pnr.Segment
	if rec != nil && len(job.refs) > 0 {
		sg = rec.SegmentByRef(job.refs[0])
	}
	if sg == nil || !rescode.ActionCode(sg.Status).Confirmed() || t.isCancelled(job.f, job.day) {
		r.endDelay(key, job.again, func(m *DelayedParty) { m.AnswersAt = 0 })
		return
	}
	// The machine of the passenger is asked first (laws.Disrupted): a
	// refund and another flight need the right by the delay as it is now.
	if _, err := t.passengerOf(r, job).Ask(laws.MoveToAnother); err != nil {
		r.endDelay(key, job.again, func(m *DelayedParty) { m.AnswersAt = 0 })
		return
	}
	switch answer := answerFor(DelayDraw(job.again), job.tomorrow); answer {
	case AnswerRefund:
		touched := map[string]world.Flight{}
		t.ownLegs(r, strings.ToUpper(job.day.Format("02Jan")), touched, *sg)
		// A party that the counter has accepted is taken off the flight
		// first. A party that cannot give the flight back has no refund.
		if !t.refundAsked(ctx, r, job) {
			r.endDelay(key, job.again, func(m *DelayedParty) { m.Answer = AnswerNoRefund })
			return
		}
		t.amendLists(ctx, touched, job.day)
		r.endDelay(key, job.again, func(m *DelayedParty) { m.Answer, m.Refunded = answer, true })
	case AnswerAnother:
		t.moveOffDelay(ctx, r, job)
	default:
		r.endDelay(key, job.again, func(m *DelayedParty) { m.Answer = answer })
	}
}

// moveOffDelay moves a party that asked for another flight than the
// delayed one. Jetway's engine takes the first way with room under the
// carrier's policy, and the ways are those of today that land before the
// delayed flight now lands. With no such way the party keeps its flight.
func (t *Tenant) moveOffDelay(ctx context.Context, r *reaccom, job reaccomJob) {
	key := reaccomKey(job.f)
	keeps := func(m *DelayedParty) { m.Answer = AnswerNoOther }
	item, declined := t.declinedTask(ctx, r, job)
	if item == nil {
		r.endDelay(key, job.again, keeps)
		return
	}
	reissued := map[string]bool{}
	e := t.reaccomEngine(r, job, reissued)
	inner := e.Routes
	e.Routes = irops.RouterFunc(func(ctx context.Context, tr irops.Trip) ([]irops.Routing, error) {
		all, err := inner.Routings(ctx, tr)
		if err != nil {
			return nil, err
		}
		out := all[:0]
		for _, rt := range all {
			if t.landsBefore(r, rt, job) {
				out = append(out, rt)
			}
		}
		return out, nil
	})
	out, err := e.Rebook(ctx, item)
	if err != nil {
		if err := r.queues.Work(ctx, item.ID, "reaccom", "no other flight lands sooner: the passenger keeps this one"); err != nil {
			t.log.Debug("a passenger's request for another flight stays on the queue", "locator", job.again, "err", err)
		}
		r.endDelay(key, job.again, keeps)
		return
	}
	e.OnRebooked(ctx, item, *out)
	touched := map[string]world.Flight{}
	t.ownLegs(r, strings.ToUpper(job.day.Format("02Jan")), touched, append(append([]pnr.Segment{*declined}, out.Held...), out.Dropped...)...)
	t.amendLists(ctx, touched, job.day)
	r.endDelay(key, job.again, func(m *DelayedParty) {
		now := t.movedOf(*out, m.Class, reissued[job.again])
		m.Answer, m.Kind, m.To, m.Carrier, m.Reissued = AnswerAnother, now.Kind, now.To, now.Carrier, now.Reissued
	})
}

// landsBefore says a way is of the day of a delayed flight and lands
// before that flight now lands. A flight of the carrier's own lands at the
// time that the day gives it, and another carrier's at its schedule.
func (t *Tenant) landsBefore(r *reaccom, rt irops.Routing, job reaccomJob) bool {
	if len(rt.Legs) == 0 {
		return false
	}
	for _, c := range rt.Legs {
		if !c.Depart.Equal(job.day) {
			return false
		}
	}
	last := rt.Legs[len(rt.Legs)-1]
	lands := 0
	if g, ok := r.legs[strings.TrimLeft(last.FlightNum, "0")+"/"+last.Board]; ok && last.Carrier == t.Carrier.Designator {
		lands = g.ArrMin
		if t.inboundDelay != nil {
			lands += t.inboundDelay(g, job.day)
		}
	} else {
		dep, okd := minutesOfHHMM(last.DepartTime)
		arr, oka := minutesOfHHMM(last.ArriveTime)
		if !okd || !oka {
			return false
		}
		if arr < dep {
			arr += 24 * 60
		}
		lands = arr
	}
	return lands < job.sooner
}

// tally counts a delayed flight's bookings by what they answered, and
// orders the list by the locators.
func (fl *delayedFlight) tally() {
	fl.Working = fl.waiting > 0
	fl.Connecting, fl.Told, fl.ToAnswer, fl.Refunded, fl.Moved = 0, 0, 0, 0, 0
	fl.Bookings, fl.Seats = len(fl.by), 0
	fl.Answers, fl.ByKind = nil, nil
	fl.List = fl.List[:0]
	for _, m := range fl.by {
		fl.Seats += m.Seats
		if m.Connects {
			fl.Connecting += m.Seats
		}
		if m.Told {
			fl.Told += m.Seats
		}
		switch {
		case m.Refunded:
			fl.Refunded += m.Seats
		case m.Kind != "":
			fl.Moved += m.Seats
			if fl.ByKind == nil {
				fl.ByKind = map[string]int{}
			}
			fl.ByKind[m.Kind] += m.Seats
		case m.Answer == "" && m.AnswersAt > 0:
			fl.ToAnswer += m.Seats
		}
		if m.Answer != "" {
			if fl.Answers == nil {
				fl.Answers = map[string]int{}
			}
			fl.Answers[m.Answer]++
		}
		fl.List = append(fl.List, m)
	}
	sort.Slice(fl.List, func(i, j int) bool { return fl.List[i].Locator < fl.List[j].Locator })
}

// view is the flight's record as a caller reads it, with each booking when
// list says so.
func (fl *delayedFlight) view(list bool) Delayed {
	v := fl.Delayed
	v.Answers, v.ByKind, v.List = nil, nil, nil
	for k, n := range fl.Answers {
		if v.Answers == nil {
			v.Answers = map[string]int{}
		}
		v.Answers[k] = n
	}
	for k, n := range fl.ByKind {
		if v.ByKind == nil {
			v.ByKind = map[string]int{}
		}
		v.ByKind[k] = n
	}
	if list {
		v.List = append([]DelayedParty(nil), fl.List...)
	}
	return v
}

// Delays is the day's flights whose announced delay let the passengers ask
// for the money back, the first to leave first. list says whether each
// flight carries its bookings.
func (t *Tenant) Delays(list bool) []Delayed {
	r := t.desk()
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Delayed, 0, len(r.delays))
	for _, fl := range r.delays {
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

// DelayOf is 1 delayed flight with its bookings.
func (t *Tenant) DelayOf(f world.Flight) (Delayed, bool) {
	r := t.desk()
	if r == nil {
		return Delayed{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	fl, ok := r.delays[reaccomKey(f)]
	if !ok {
		return Delayed{}, false
	}
	return fl.view(true), true
}

// leavesNextDay reports whether a minute of a carrier's operating day is
// of the day after it: 1,440 minutes or more after the minute at which
// the day begins. A flight that is delayed to such a minute leaves
// tomorrow for its passengers.
func (t *Tenant) leavesNextDay(minute int) bool { return minute >= t.begins+24*60 }
