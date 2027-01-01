package host

// The carrier tells its passengers, and the passengers answer.
//
// Until 24 December 2026 the carrier moved the passengers of a cancelled
// flight and told nobody. Each passenger found out at the airport, and
// took the flight that the agent gave. The carrier now tells them, with
// jetway's notices (pkg/notify): 1 notice for each contact of a booking
// (an SSR CTCE or an SSR CTCM), by text message or by e-mail, with the
// passengers whom it is for. It tells them of a cancellation, of the
// flights that they are moved to, of a flight that is put back, and of
// the new times of a delay that it announces.
//
// The policy says whether and when the carrier tells its passengers of a
// cancellation. "at once" tells them when the airport hears, and again
// when each has a flight. "with the flight" holds the word until the
// reaccommodation has a flight for the passenger, or has found none.
// "nobody" tells nobody: each passenger finds out at the airport, as
// before. The desk of a carrier that nobody runs tells them at once.
//
// What a passenger does is made up, and each number here is the world's.
//
//   - A party with new flights accepts them, asks for another of the
//     flights that the carrier's policy allows, or asks for the money
//     back. A party asks for the money back more when the new flight is
//     tomorrow. The shares are the same for a party that was told and for
//     one that was not: the right to the money does not come from the
//     notice.
//   - A party that is told answers when it is told. A party that was not
//     reached finds out at the airport and answers there: at the minute
//     at which the counter's own draw has it at the counter of the
//     cancelled flight (arrival), or at once when that minute has passed.
//     Until then the carrier does not know that the party will not fly,
//     and the party holds its new seats.
//   - A party that is told before it leaves home waits at home. It does
//     not come to the counter of the cancelled flight, an agent does not
//     rebook it there, and the carrier owes it no meal (internal/rights).
//     The party leaves for the airport travelToAirport minutes before the
//     minute of the counter's draw. A party that connects off another
//     flight, or whose booking has a flight before the cancelled one, is
//     on its way and comes. A party that was not coming is at home
//     whenever it is told.
//
// So what telling changes is where a party is when it answers, the work of
// the agents, the care, and how soon the carrier knows who will not fly.
// It does not change who asks for the money back.
//
// The right to the money. A passenger whose flight is cancelled may have
// the fare back in place of another flight. In the United States 14 CFR
// 260.6(a) owes the refund when the passenger declines the rebooking, and
// in Europe Article 5(1)(a) of Regulation (EC) 261/2004 gives the choice
// of Article 8(1)(a). Where neither rule is in force the world takes the
// carrier's own conditions to give the same choice: that is the world's
// assumption, and internal/rights has it. So each party with a new flight
// may ask. The refund is of the cancelled leg: the coupons of the flights
// that the party was moved to in its place. The coupon of a leg that the
// party keeps for later is not refunded, and neither is the coupon of a
// leg that the party flew before: that one is flown (coupons.go).

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/notify"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/rescode"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// The policies: whether and when the carrier tells its passengers of a
// cancellation.
const (
	TellAtOnce     = "at once"
	TellWithFlight = "with the flight"
	TellNobody     = "nobody"
)

// TellPolicies is the policies, the one of the desk on autopilot first.
func TellPolicies() []string { return []string{TellAtOnce, TellWithFlight, TellNobody} }

// The answers of a party that is told of its new flights.
const (
	AnswerAccepted = "accepted"
	AnswerAnother  = "another flight"
	AnswerRefund   = "refund"
	// AnswerNoOther is a party that asked for another flight when no other
	// had room: it keeps the flight that it was given.
	AnswerNoOther = "another flight: none, keeps the flight"
	// AnswerNoRefund is a party that asked for the money back when it had
	// flown the flight that it was given, or was at the airport of another
	// carrier for it: it has no refund.
	AnswerNoRefund = "refund: none, the passenger is on the flight"
)

// The world's numbers for what a passenger does.
const (
	// travelToAirport is the minutes from a party's home to the counter.
	travelToAirport = 45
	// refundToday is the share of the parties told of a new flight today
	// that ask for the money back, and refundTomorrow the share when the
	// new flight is tomorrow.
	refundToday    = 0.08
	refundTomorrow = 0.25
	// anotherShare is the share that asks for another flight.
	anotherShare = 0.12
)

// heard is the first word that a booking had of a cancellation: the
// minute of the day.
type heard struct {
	at int
}

// noticeSink is where jetway's notifier hands the carrier's notices. The
// world sends no e-mail: it keeps, for each cancelled flight, when each
// booking was first told.
type noticeSink struct {
	carrier string
	r       *reaccom
}

// Deliver implements notify.Sink.
func (s noticeSink) Deliver(_ context.Context, n notify.Notice) error {
	if n.Kind != notify.Cancelled && n.Kind != notify.Moved && n.Kind != notify.Retimed {
		return nil
	}
	at := 0
	if s.r.world.Minute != nil {
		at = s.r.world.Minute()
	}
	s.r.mu.Lock()
	defer s.r.mu.Unlock()
	if n.Kind == notify.Retimed {
		// The new times of a delay: the party answers when the delay is
		// long (delays.go).
		if n.Flight.Carrier == s.carrier {
			key := strings.TrimLeft(n.Flight.Number, "0") + "/" + n.Flight.Board
			s.r.heardTimes(key, n.Locator, at)
			// The booking holds the times of this notice (retime.go).
			s.r.toldTimes(key, n.Locator, at, n.Departs, n.Arrives)
		}
		return nil
	}
	fl := s.r.flights[strings.TrimLeft(n.Flight.Number, "0")+"/"+n.Flight.Board]
	if fl == nil || n.Flight.Carrier != s.carrier {
		return nil
	}
	if _, ok := fl.heard[n.Locator]; !ok {
		fl.heard[n.Locator] = heard{at: at}
	}
	return nil
}

// heardOf is the first word that a booking had of a flight's cancellation.
func (r *reaccom) heardOf(key, locator string) (heard, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fl := r.flights[key]
	if fl == nil {
		return heard{}, false
	}
	h, ok := fl.heard[locator]
	return h, ok
}

// telling is the notifier for what the reaccommodation does, or nil when
// the carrier tells nobody.
func (r *reaccom) telling() *notify.Notifier {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tell == TellNobody {
		return nil
	}
	return r.notifier
}

// TellPolicy is the carrier's policy for telling its passengers.
func (t *Tenant) TellPolicy() string {
	r := t.desk()
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tell
}

// SetTellPolicy sets the policy, for the cancellations and the delays to
// come.
func (t *Tenant) SetTellPolicy(policy string) error {
	r := t.desk()
	if r == nil {
		return fmt.Errorf("%s tells no passengers here", t.Carrier.Designator)
	}
	for _, p := range TellPolicies() {
		if p == policy {
			r.mu.Lock()
			r.tell = policy
			r.mu.Unlock()
			return nil
		}
	}
	return fmt.Errorf("no such policy %q: %s", policy, strings.Join(TellPolicies(), ", "))
}

// ownOnFlight is the bookings that the carrier tells of a change to a
// flight, each with its segment on the flight: those of its own book, and
// those that a distribution system holds when the carrier's copy has a
// contact (elsewhere.go). A booking on the waitlist is among them: its
// passenger is told too.
func (t *Tenant) ownOnFlight(ctx context.Context, f world.Flight, day time.Time) map[*pnr.PNR]*pnr.Segment {
	wire := strings.ToUpper(day.Format("02Jan"))
	recs, err := t.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wire, 5000)
	if err != nil {
		t.log.Warn("the bookings of a flight could not be read for its notices", "flight", f.Carrier+f.Number, "err", err)
	}
	out := map[*pnr.PNR]*pnr.Segment{}
	for _, rec := range recs {
		if sg := segmentOn(rec, f, wire); sg != nil && tells(rec) {
			out[rec] = sg
		}
	}
	return out
}

// segmentOn is a record's segment on a flight of a date, or nil. A flight
// number can fly 2 legs: the segment is the one that boards where the
// flight does.
func segmentOn(rec *pnr.PNR, f world.Flight, wire string) *pnr.Segment {
	for i := range rec.Segments {
		sg := &rec.Segments[i]
		if store.SegmentOnFlight(sg, f.Carrier+f.Number, wire) && sg.Board == f.From {
			return sg
		}
	}
	return nil
}

// tell hands the notifier an event for each booking of the carrier's own
// book on a flight, in the order of the locators. make gives the event for
// a booking's segment. It returns the notices that the sink took, and the
// passengers whom they were for.
func (t *Tenant) tell(ctx context.Context, f world.Flight, day time.Time, event func(sg pnr.Segment) notify.Event) (notices, passengers int) {
	r := t.desk()
	if r == nil {
		return 0, 0
	}
	n := r.telling()
	if n == nil {
		return 0, 0
	}
	on := t.ownOnFlight(ctx, f, day)
	recs := make([]*pnr.PNR, 0, len(on))
	for rec := range on {
		recs = append(recs, rec)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].RecordLocator < recs[j].RecordLocator })
	for _, rec := range recs {
		for _, sent := range n.Notify(ctx, rec, event(*on[rec])).Notices {
			notices++
			passengers += len(sent.Passengers)
		}
	}
	return notices, passengers
}

// tellCancelled tells the passengers of a flight that it is cancelled,
// when the carrier tells them at once. The flight has its record first, so
// that the record has when each booking was told.
func (t *Tenant) tellCancelled(ctx context.Context, r *reaccom, f world.Flight, day time.Time, reason string) {
	// The airport and distribution know of the cancellation, whatever the
	// policy for the passengers is (retime.go).
	t.toldCancelled(r, f, day)
	r.mu.Lock()
	r.flight(f, reason)
	at := r.tell == TellAtOnce
	r.mu.Unlock()
	if !at {
		return
	}
	t.tell(ctx, f, day, func(sg pnr.Segment) notify.Event { return notify.Event{Kind: notify.Cancelled, Segment: sg} })
}

// tellRetimed tells the passengers of a flight its new times, when the
// carrier announces a delay. It returns the notices and the passengers
// whom they were for.
func (t *Tenant) tellRetimed(ctx context.Context, f world.Flight, day time.Time, depDelay, arrDelay int) (notices, passengers int) {
	return t.tell(ctx, f, day, func(sg pnr.Segment) notify.Event {
		return notify.Event{Kind: notify.Retimed, Segment: sg, Departs: hhmmOf(f.DepMin + depDelay), Arrives: hhmmOf(f.ArrMin + arrDelay)}
	})
}

// tellReinstated tells the passengers who are still on a flight that it
// flies again. Jetway's notifier tells those who were told that it was
// cancelled, and no others.
func (t *Tenant) tellReinstated(ctx context.Context, f world.Flight, day time.Time) {
	if r := t.desk(); r != nil {
		// The airport and distribution know that the flight flies again,
		// and a party that held a time of it has the time of now
		// (retime.go).
		t.toldFliesAgain(ctx, r, f, day)
	}
	t.tell(ctx, f, day, func(sg pnr.Segment) notify.Event { return notify.Event{Kind: notify.Reinstated, Segment: sg} })
}

// counterAt is the minutes before a departure at which a party with the
// number h is at the counter: from 46 to 170.
func counterAt(h int) int { return 46 + (h/100)%125 }

// CounterMinute is the minute of the day at which a party is at the
// counter of a flight, by the counter's own draw for the party. A party
// that was not told of a cancellation finds out then. The draw is made
// from the date of the flight, so a test of the world reads the minute
// and does not assume it.
func (t *Tenant) CounterMinute(locator, surname, class string, f world.Flight, day time.Time) int {
	h, _, _, _ := t.drawn(party{key: locator + "/" + surname, lead: &dcs.Passenger{Class: class}}, f, day)
	return f.DepMin - counterAt(h)
}

// stayedHome says a party that was told of a cancellation at a minute of
// the day had not left for the airport. It reads the counter's own draw
// for the party.
func (t *Tenant) stayedHome(locator, surname, class string, f world.Flight, day time.Time, toldAt int) bool {
	h, _, comes, connects := t.drawn(party{key: locator + "/" + surname, lead: &dcs.Passenger{Class: class}}, f, day)
	switch {
	case connects:
		// On the way from another airport.
		return false
	case !comes:
		return true
	}
	return toldAt <= f.DepMin-counterAt(h)-travelToAirport
}

// StaysHome is stayedHome for a test of the world. The draw is made from
// the date of the flight, and on some dates it has a party on its way from
// another airport. A test reads it to choose a booking, and does not
// assume it.
func (t *Tenant) StaysHome(locator, surname, class string, f world.Flight, day time.Time, toldAt int) bool {
	return t.stayedHome(locator, surname, class, f, day, toldAt)
}

// AnswerDraw is a party's own number for its answer, from 0 to 1. It is
// made from the booking's locator, so a party answers the same way each
// time it is asked. A test of the world reads it to choose its bookings.
func AnswerDraw(locator string) float64 {
	return (float64((hashOf(locator+"answer")/7)%1000) + 0.5) / 1000
}

// answerOf is what a party with new flights answers. The party's own
// number decides, against the world's shares.
func answerOf(locator string, tomorrow bool) string {
	return answerFor(AnswerDraw(locator), tomorrow)
}

// answerFor is the answer of a party whose own number is u. The shares
// are the world's: of 100 parties with a new flight today, 8 ask for the
// money back, 12 ask for another flight and 80 accept. 25 ask for the
// money back when the new flight is tomorrow. They are the same for a
// party that was told and for a party that finds out at the airport.
func answerFor(u float64, tomorrow bool) string {
	refund := refundToday
	if tomorrow {
		refund = refundTomorrow
	}
	switch {
	case u < refund:
		return AnswerRefund
	case u < refund+anotherShare:
		return AnswerAnother
	}
	return AnswerAccepted
}

// refundAsked gives a party its money back for the cancelled leg. The
// refund is of the coupons of the flights that the party was moved to:
// the pass reissued its tickets for them. The refund names those
// segments, and it must: the party keeps the legs of its trip that are
// still to come, their coupons are open, and a refund of each open coupon
// pays them back too. The coupon of a leg that the party flew before is
// flown since 24 December 2026, when the doors began to lift the coupons,
// and no refund takes it, named or not. The seats that the party was moved
// to are given up. The world is told first. It then counts the refund, and
// not a traveller who cancelled.
//
// A booking with no ticket has no coupon to refund, and neither has one
// whose tickets the pass could not reissue: the scorecard counts the
// refund, and no document has it.
//
// The order is: the party is taken off the flight, the coupon is open
// again, and then the refund takes it. A party answers at the minute of
// the counter's draw for the cancelled flight, and the counter of its new
// flight can accept it before that minute. Until 25 December 2026 the
// refund came first. It found a coupon that was checked in and left it,
// the passenger stayed on the airport's list, and the scorecard counted a
// refund that no ticket had.
//
// It reports whether the party has the money back. A party that has flown
// the flight has none, and neither has one whose coupon another carrier's
// airport has: it keeps the flight.
func (t *Tenant) refundAsked(ctx context.Context, r *reaccom, job reaccomJob) bool {
	// The machine of the passenger is asked 2 times (laws.Disrupted): for
	// the right to the money before the party is taken off the flight, and
	// for the coupons after it.
	p := t.passengerOf(r, job)
	if _, err := p.Ask(laws.Refund); err != nil {
		t.log.Debug("a refund was refused", "locator", job.again, "err", err)
		return false
	}
	if !t.takeOff(ctx, job.again, job.refs) {
		return false
	}
	p.Coupons = t.couponsOf(ctx, job)
	if _, err := p.Ask(laws.Refund); err != nil {
		t.log.Debug("a refund was refused", "locator", job.again, "err", err)
		return false
	}
	t.refund(ctx, r, job)
	return true
}

// passengerOf is the party of a job as the machine of the passenger of a
// disrupted leg has it (laws.Disrupted). A party of a cancelled flight
// answers with new flights: it is moved. A party of a delayed flight is on
// the flight, and its right is by the delay as it is now.
func (t *Tenant) passengerOf(r *reaccom, job reaccomJob) laws.Passenger {
	p := laws.Passenger{Booking: job.again, Is: laws.PaxMoved, Cancelled: true}
	if !job.delay {
		return p
	}
	p.Is, p.Cancelled = laws.OnTheFlight, false
	r.mu.Lock()
	defer r.mu.Unlock()
	if fl := r.delays[reaccomKey(job.f)]; fl != nil {
		p.DepDelay, p.ArrDelay, p.RefundRight = fl.DepDelay, fl.ArrDelay, fl.right
	}
	return p
}

// couponsOf is the states of the coupons of the segments that a job
// names, as the book has them now. A booking with no ticket has none.
func (t *Tenant) couponsOf(ctx context.Context, job reaccomJob) []laws.State {
	rec, err := t.Store.GetPNR(ctx, job.again)
	if err != nil {
		return nil
	}
	named := map[int]bool{}
	for _, ref := range job.refs {
		named[ref] = true
	}
	var out []laws.State
	for _, tk := range rec.FlightTickets() {
		for _, c := range tk.Coupons {
			if !named[c.SegmentRef] || c.Status == pnr.CouponExchanged || c.Status == pnr.CouponExchFIM {
				// An exchanged coupon of the old ticket can name the segment
				// too: the coupon of the new ticket is the right.
				continue
			}
			state, ok := laws.CouponOf(string(c.Status))
			if !ok {
				state = laws.State(c.Status)
			}
			out = append(out, state)
		}
	}
	return out
}

// refund is the refund of a party that no airport has on the flights that
// it gives back: a party that the pass moved a moment before, or a party
// that takeOff has taken off.
func (t *Tenant) refund(ctx context.Context, r *reaccom, job reaccomJob) {
	locator := job.again
	if r.world.Refunded != nil {
		r.world.Refunded(locator)
	}
	why := "the flight was cancelled, and the passenger asked for the money back"
	if job.delay {
		why = job.reason
	}
	if _, err := t.Gateway.Refund(ctx, locator, gateway.RefundOptions{By: "passenger", Reason: why, Segments: job.refs}); err != nil {
		t.log.Debug("a passenger's refund was not recorded on a ticket", "locator", locator, "err", err)
	}
	if _, err := t.Gateway.Cancel(ctx, locator, gateway.CancelOptions{Segments: job.refs, By: "passenger", Reason: why}); err != nil {
		t.log.Warn("a passenger who asked for the money back still holds the new flight", "locator", locator, "err", err)
	}
}

// takeOff takes the passengers of a booking off the flights of the
// segments that are named, where the carrier's own airport has accepted
// them or has them on board. Departure control frees their seats, their
// coupons are open again and their bags come off, as when an agent takes a
// passenger off (OnOffload).
//
// It reports false when the party cannot give a flight back. The book
// does not have the booking. A coupon of a named segment is flown, or
// another carrier's airport has it: nobody is taken off then. Or the door
// of a flight has closed with a passenger of the booking on board.
func (t *Tenant) takeOff(ctx context.Context, locator string, refs []int) bool {
	rec, err := t.Store.GetPNR(ctx, locator)
	if err != nil {
		// The book does not have the booking: it has nothing to give back.
		return false
	}
	named := map[int]bool{}
	for _, ref := range refs {
		named[ref] = true
	}
	for _, tk := range rec.FlightTickets() {
		for _, c := range tk.Coupons {
			if named[c.SegmentRef] && (c.Status == pnr.CouponFlown || c.Status == pnr.CouponAirport) {
				return false
			}
		}
	}
	for _, ref := range refs {
		sg := rec.SegmentByRef(ref)
		if sg == nil || sg.Carrier != t.Carrier.Designator {
			continue
		}
		key := dcs.Key{Flight: sg.Carrier + sg.FlightNum, Date: sg.WireDate, Board: sg.Board}
		fl, err := t.DCS.Flight(key)
		if err != nil {
			// The airport does not have the flight yet: nobody is accepted.
			continue
		}
		for _, p := range fl.Passengers {
			if p.Locator != locator || !p.Flying() {
				continue
			}
			off, err := t.DCS.Offload(ctx, key, p.ID, "the passenger asked for the money back")
			if err != nil {
				// The door has closed: the passenger flew.
				return false
			}
			t.OnOffload(ctx, fl, off)
		}
	}
	return true
}

// AtTheAirport is the world's minute of the day. Each party that was not
// told of its cancelled flight, and is at the airport by that minute,
// answers: the desk takes the answers in the order of the minutes, then
// of the locators, and then of the flights.
func (t *Tenant) AtTheAirport(minute int) {
	r := t.desk()
	if r == nil {
		return
	}
	r.mu.Lock()
	var due []reaccomJob
	for _, fl := range r.flights {
		for loc, w := range fl.waits {
			if w.at <= minute {
				due = append(due, w)
				delete(fl.waits, loc)
				fl.waiting++
				fl.Working = true
			}
		}
	}
	due = append(due, r.delaysDue(minute)...)
	sort.Slice(due, func(i, j int) bool {
		if due[i].at != due[j].at {
			return due[i].at < due[j].at
		}
		if due[i].again != due[j].again {
			return due[i].again < due[j].again
		}
		return reaccomKey(due[i].f) < reaccomKey(due[j].f)
	})
	r.jobs = append(r.jobs, due...)
	start := len(due) > 0 && !r.running
	if start {
		r.running = true
	}
	r.mu.Unlock()
	if start {
		go t.workReaccom(r)
	}
	// Each party of a flight whose time moved hears the new time
	// (retime.go).
	t.timesMoved(minute)
}

// endAnswer counts 1 answer of a flight's party as done, and changes the
// party's line in the flight's record.
func (r *reaccom) endAnswer(key, locator string, change func(m *Moved)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fl := r.flights[key]
	if fl == nil {
		return
	}
	fl.waiting--
	fl.Working = fl.waiting > 0
	if m, ok := fl.by[locator]; ok {
		change(&m)
		fl.by[locator] = m
		fl.tally()
	}
}

// partyReads is the times that the desk reads the booking of a party that
// answers before it gives the read up.
const partyReads = 3

// partyOf reads the booking of a party that answers. A booking that the
// book does not have is nil with no error: the party holds nothing. A
// read that fails is no such answer. The desk once took a failed read
// for a party that held its flight no more, and the party lost its
// refund or its other flight with no word. The desk reads 3 times, and
// then says in the log that the party did not answer.
func (t *Tenant) partyOf(ctx context.Context, job reaccomJob) (*pnr.PNR, error) {
	var err error
	for try := 0; try < partyReads; try++ {
		var rec *pnr.PNR
		if rec, err = t.Store.GetPNR(ctx, job.again); err == nil {
			return rec, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
	}
	t.log.Warn("the booking of a party that answers could not be read, and the party did not answer", "flight", job.f.Carrier+job.f.Number, "booking", job.again, "reads", partyReads, "err", err)
	return nil, err
}

// answerAtAirport is the answer of a party that was not told, when it is
// at the airport: it accepts its new flights, asks for another, or asks
// for the money back, as a party that was told does.
//
// A party that no longer holds the flights that it was given does not
// answer for this flight: one of them was cancelled in its turn, and the
// party answers for that one.
func (t *Tenant) answerAtAirport(r *reaccom, job reaccomJob) {
	key := reaccomKey(job.f)
	ctx, cancel := context.WithTimeout(t.bootCtx, 2*time.Minute)
	defer cancel()
	rec, err := t.partyOf(ctx, job)
	if err != nil {
		// The party is still to answer: the list of the flight has it so.
		r.endAnswer(key, job.again, func(*Moved) {})
		return
	}
	holds := rec != nil
	for _, ref := range job.refs {
		if !holds {
			break
		}
		sg := rec.SegmentByRef(ref)
		holds = sg != nil && rescode.ActionCode(sg.Status).Confirmed()
	}
	if !holds {
		r.endAnswer(key, job.again, func(m *Moved) { m.AnswersAt = 0 })
		return
	}
	switch answer := answerOf(job.again, job.tomorrow); answer {
	case AnswerRefund:
		// The flights that lose the party tell their airports.
		touched := map[string]world.Flight{}
		for _, ref := range job.refs {
			t.ownLegs(r, strings.ToUpper(job.day.Format("02Jan")), touched, *rec.SegmentByRef(ref))
		}
		if !t.refundAsked(ctx, r, job) {
			r.endAnswer(key, job.again, func(m *Moved) { m.Answer = AnswerNoRefund })
			return
		}
		t.amendLists(ctx, touched, job.day)
		r.endAnswer(key, job.again, func(m *Moved) { m.Answer, m.Refunded = answer, true })
	case AnswerAnother:
		r.mu.Lock()
		if fl := r.flights[key]; fl != nil {
			if m, ok := fl.by[job.again]; ok {
				m.Answer = answer
				fl.by[job.again] = m
			}
		}
		r.mu.Unlock()
		t.moveAgain(r, job)
	default:
		r.endAnswer(key, job.again, func(m *Moved) { m.Answer = answer })
	}
}

// moveAgain moves a party that asked for another flight than the one it
// was given. The flight that it declines is to jetway's engine the flight
// to move it off: the engine takes the next way with room under the
// carrier's policy, holds it whole, and gives up the declined seats. With
// no other way the party keeps the flight that it was given.
func (t *Tenant) moveAgain(r *reaccom, job reaccomJob) {
	key := reaccomKey(job.f)
	end := func(change func(m *Moved)) { r.endAnswer(key, job.again, change) }
	keeps := func(m *Moved) { m.Answer = AnswerNoOther }
	ctx, cancel := context.WithTimeout(t.bootCtx, 2*time.Minute)
	defer cancel()
	item, declined := t.declinedTask(ctx, r, job)
	if item == nil {
		// The book no longer has the flight that the party was given: the
		// day ended, or the booking changed.
		end(keeps)
		return
	}
	reissued := map[string]bool{}
	e := t.reaccomEngine(r, job, reissued)
	out, err := e.Rebook(ctx, item)
	if err != nil {
		// No other way with room: the task is done, and the party flies
		// on what it holds.
		if err := r.queues.Work(ctx, item.ID, "reaccom", "no other flight has room: the passenger keeps this one"); err != nil {
			t.log.Debug("a passenger's request for another flight stays on the queue", "locator", job.again, "err", err)
		}
		end(keeps)
		return
	}
	e.OnRebooked(ctx, item, *out)
	touched := map[string]world.Flight{}
	t.ownLegs(r, strings.ToUpper(job.day.Format("02Jan")), touched, append(append([]pnr.Segment{*declined}, out.Held...), out.Dropped...)...)
	t.amendLists(ctx, touched, job.day)
	end(func(m *Moved) {
		now := t.movedOf(*out, m.Class, m.Reissued || reissued[job.again])
		m.Kind, m.To, m.Carrier, m.Reissued = now.Kind, now.To, now.Carrier, now.Reissued
	})
}

// declinedTask puts the task of a party's request for another flight on
// the carrier's queue, and gives it with the first of the flights that the
// party declines. It gives nil when the book does not have that flight as
// a confirmed seat of the booking.
func (t *Tenant) declinedTask(ctx context.Context, r *reaccom, job reaccomJob) (*store.QueueItem, *pnr.Segment) {
	rec, err := t.Store.GetPNR(ctx, job.again)
	if err != nil {
		return nil, nil
	}
	const code = "passenger_asked"
	for _, ref := range job.refs {
		declined := rec.SegmentByRef(ref)
		if declined == nil || !rescode.ActionCode(declined.Status).Confirmed() {
			continue
		}
		if _, err := r.queues.PlaceForSegment(ctx, rec, declined, store.QueueScheduleChange, code, declined.Describe()+": the passenger asked for another flight", ""); err != nil {
			t.log.Debug("a passenger's request for another flight was not queued", "locator", job.again, "err", err)
		}
		items, _ := t.Store.ListQueue(ctx, store.QueueFilter{Queue: store.QueueScheduleChange, PNRID: rec.ID})
		for _, it := range items {
			if it.Pending() && it.Code == code && it.SegmentRef == declined.Ref {
				return it, declined
			}
		}
	}
	return nil, nil
}

// Notices is what the carrier told its passengers today, and what they
// answered.
type Notices struct {
	// Policy is whether and when the carrier tells its passengers of a
	// cancellation, and Policies the choices.
	Policy   string   `json:"policy"`
	Policies []string `json:"policies"`
	// Sent is the notices by channel (sms, email), and ByKind the same by
	// what they told: cancelled, moved, retimed, reinstated. A notice is
	// to 1 contact.
	Sent   map[string]int `json:"sent"`
	ByKind map[string]int `json:"by_kind"`
	// NotReached is the passengers whom a notice could not reach, by the
	// reason: no contact, or refused.
	NotReached map[string]int `json:"not_reached"`
	// Passengers is the passengers whom the notices were for: a notice to
	// the contact of a booking of 4 is 1 notice for 4 passengers.
	Passengers int `json:"passengers"`
	// Home is the passengers of cancelled flights who were told before
	// they left home. Answers is the bookings with a new flight, by what
	// they answered: a booking that was told answers when it is told, and
	// one that was not answers at the airport. ToAnswer is the passengers
	// who were not told and have not been to the airport yet. Refunded is
	// the passengers who asked for the money back.
	Home     int            `json:"home"`
	Answers  map[string]int `json:"answers"`
	ToAnswer int            `json:"to_answer"`
	Refunded int            `json:"refunded"`
}

// Notices is the day's notices of the carrier.
func (t *Tenant) Notices() (Notices, bool) {
	r := t.desk()
	if r == nil {
		return Notices{}, false
	}
	st := r.notifier.Stats()
	out := Notices{Policies: TellPolicies(), Sent: map[string]int{}, ByKind: map[string]int{}, NotReached: map[string]int{}, Answers: map[string]int{}, Passengers: st.Passengers}
	for k, n := range st.Sent {
		out.Sent[string(k)] = n
	}
	for k, n := range st.ByKind {
		out.ByKind[string(k)] = n
	}
	// A passenger who could not be told of a cancellation and then of a
	// new flight is 1 passenger who was not reached.
	seen := map[string]bool{}
	for _, u := range r.notifier.Unreached() {
		who := fmt.Sprintf("%s/%d", u.Locator, u.PaxRef)
		if !seen[who] {
			seen[who] = true
			out.NotReached[u.Why]++
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out.Policy = r.tell
	for _, fl := range r.flights {
		out.Home += fl.Home
		out.Refunded += fl.Refunded
		out.ToAnswer += fl.ToAnswer
		for k, n := range fl.Answers {
			out.Answers[k] += n
		}
	}
	return out, true
}
