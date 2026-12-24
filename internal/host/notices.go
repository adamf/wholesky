package host

// The carrier tells its passengers, and the passengers answer.
//
// Until 24 December 2026 the carrier moved the passengers of a cancelled
// flight and told nobody. Each passenger found out at the airport. The
// carrier now tells them, with jetway's notices (pkg/notify): 1 notice for
// each passenger whose booking has a contact (an SSR CTCE or an SSR CTCM),
// by text message or by e-mail. It tells them of a cancellation, of the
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
//   - A party that is told before it leaves for the airport does not come
//     to the counter of the cancelled flight. The counter's own draw says
//     when the party would be there (arrival), and the party leaves for
//     the airport travelToAirport minutes before that. A party that
//     connects off another flight is on its way and comes. A party that
//     was not coming is at home whenever it is told.
//   - A party that is told of its new flights accepts them, asks for
//     another of the flights that the carrier's policy allows, or asks
//     for the money back. A party asks for the money back more when the
//     new flight is tomorrow, and more when it was told of the
//     cancellation before it had a flight.
//   - A party that was not reached finds out at the airport and takes the
//     flight that the agent gives it, as every party did before.
//
// The right to the money. A passenger whose flight is cancelled may have
// the fare back in place of another flight. In the United States 14 CFR
// 260.6(a) owes the refund when the passenger declines the rebooking, and
// in Europe Article 5(1)(a) of Regulation (EC) 261/2004 gives the choice
// of Article 8(1)(a). Where neither rule is in force the world takes the
// carrier's own conditions to give the same choice: that is the world's
// assumption, and internal/rights has it. So each party that is told of a
// new flight may ask.

import (
	"context"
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
	// refundCancelFirst is added for a party that was told of the
	// cancellation before it had a flight: it has looked for another way.
	refundCancelFirst = 0.06
	// anotherShare is the share that asks for another flight.
	anotherShare = 0.12
)

// heard is the first word that a booking had of a cancellation: the
// minute of the day, and whether it was the cancellation alone, with no
// flight yet.
type heard struct {
	at          int
	cancelFirst bool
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
	if n.Kind != notify.Cancelled && n.Kind != notify.Moved {
		return nil
	}
	at := 0
	if s.r.world.Minute != nil {
		at = s.r.world.Minute()
	}
	s.r.mu.Lock()
	defer s.r.mu.Unlock()
	fl := s.r.flights[strings.TrimLeft(n.Flight.Number, "0")+"/"+n.Flight.Board]
	if fl == nil || n.Flight.Carrier != s.carrier {
		return nil
	}
	if _, ok := fl.heard[n.Locator]; !ok {
		fl.heard[n.Locator] = heard{at: at, cancelFirst: n.Kind == notify.Cancelled}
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

// ownOnFlight is the bookings of the carrier's own book on a flight, each
// with its segment on the flight. A booking on the waitlist is among them:
// its passenger is told too. A booking that a distribution system holds is
// not: that system tells its own customers.
func (t *Tenant) ownOnFlight(ctx context.Context, f world.Flight, day time.Time) map[*pnr.PNR]*pnr.Segment {
	wire := strings.ToUpper(day.Format("02Jan"))
	recs, err := t.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wire, 5000)
	if err != nil {
		t.log.Warn("the bookings of a flight could not be read for its notices", "flight", f.Carrier+f.Number, "err", err)
	}
	out := map[*pnr.PNR]*pnr.Segment{}
	for _, rec := range recs {
		if sg := segmentOn(rec, f, wire); sg != nil && reaccomMoves(rec) {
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
// a booking's segment.
func (t *Tenant) tell(ctx context.Context, f world.Flight, day time.Time, event func(sg pnr.Segment) notify.Event) {
	r := t.desk()
	if r == nil {
		return
	}
	n := r.telling()
	if n == nil {
		return
	}
	on := t.ownOnFlight(ctx, f, day)
	recs := make([]*pnr.PNR, 0, len(on))
	for rec := range on {
		recs = append(recs, rec)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].RecordLocator < recs[j].RecordLocator })
	for _, rec := range recs {
		n.Notify(ctx, rec, event(*on[rec]))
	}
}

// tellCancelled tells the passengers of a flight that it is cancelled,
// when the carrier tells them at once. The flight has its record first, so
// that the record has when each booking was told.
func (t *Tenant) tellCancelled(ctx context.Context, r *reaccom, f world.Flight, day time.Time, reason string) {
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
// carrier announces a delay.
func (t *Tenant) tellRetimed(ctx context.Context, f world.Flight, day time.Time, depDelay, arrDelay int) {
	t.tell(ctx, f, day, func(sg pnr.Segment) notify.Event {
		return notify.Event{Kind: notify.Retimed, Segment: sg, Departs: hhmmOf(f.DepMin + depDelay), Arrives: hhmmOf(f.ArrMin + arrDelay)}
	})
}

// tellReinstated tells the passengers who are still on a flight that it
// flies again. Jetway's notifier tells those who were told that it was
// cancelled, and no others.
func (t *Tenant) tellReinstated(ctx context.Context, f world.Flight, day time.Time) {
	t.tell(ctx, f, day, func(sg pnr.Segment) notify.Event { return notify.Event{Kind: notify.Reinstated, Segment: sg} })
}

// counterAt is the minutes before a departure at which a party with the
// number h is at the counter: from 46 to 170.
func counterAt(h int) int { return 46 + (h/100)%125 }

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

// AnswerDraw is a party's own number for its answer, from 0 to 1. It is
// made from the booking's locator, so a party answers the same way each
// time it is asked. A test of the world reads it to choose its bookings.
func AnswerDraw(locator string) float64 {
	return (float64((hashOf(locator+"answer")/7)%1000) + 0.5) / 1000
}

// answerOf is what a party that is told of its new flights answers. The
// party's own number decides, against the world's shares.
func answerOf(locator string, tomorrow, cancelFirst bool) string {
	return answerFor(AnswerDraw(locator), tomorrow, cancelFirst)
}

// answerFor is the answer of a party whose own number is u. The shares
// are the world's: of 100 parties told of a new flight today, 8 ask for
// the money back, 12 ask for another flight and 80 accept. 25 ask for the
// money back when the new flight is tomorrow, and 6 more in each case
// when the party was told of the cancellation before it had a flight.
func answerFor(u float64, tomorrow, cancelFirst bool) string {
	refund := refundToday
	if tomorrow {
		refund = refundTomorrow
	}
	if cancelFirst {
		refund += refundCancelFirst
	}
	switch {
	case u < refund:
		return AnswerRefund
	case u < refund+anotherShare:
		return AnswerAnother
	}
	return AnswerAccepted
}

// refundAsked gives a party its money back: the open coupons of its
// tickets are refunded, and the seats that it was moved to are given up.
// The world is told first, so that it counts the refund and not a
// traveller who cancelled.
func (t *Tenant) refundAsked(ctx context.Context, r *reaccom, locator string, refs []int) {
	if r.world.Refunded != nil {
		r.world.Refunded(locator)
	}
	const why = "the flight was cancelled, and the passenger asked for the money back"
	if _, err := t.Gateway.Refund(ctx, locator, gateway.RefundOptions{By: "passenger", Reason: why}); err != nil {
		// A booking with no ticket has no coupon to refund.
		t.log.Debug("a passenger's refund was not recorded on a ticket", "locator", locator, "err", err)
	}
	if _, err := t.Gateway.Cancel(ctx, locator, gateway.CancelOptions{Segments: refs, By: "passenger", Reason: why}); err != nil {
		t.log.Warn("a passenger who asked for the money back still holds the new flight", "locator", locator, "err", err)
	}
}

// moveAgain moves a party that asked for another flight than the one it
// was given. The flight that it declines is to jetway's engine the flight
// to move it off: the engine takes the next way with room under the
// carrier's policy, holds it whole, and gives up the declined seats. With
// no other way the party keeps the flight that it was given.
func (t *Tenant) moveAgain(r *reaccom, job reaccomJob) {
	key := reaccomKey(job.f)
	end := func(change func(m *Moved)) {
		r.mu.Lock()
		if fl := r.flights[key]; fl != nil {
			fl.waiting--
			fl.Working = fl.waiting > 0
			if m, ok := fl.by[job.again]; ok {
				change(&m)
				fl.by[job.again] = m
				fl.tally()
			}
		}
		r.mu.Unlock()
	}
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
	wire := strings.ToUpper(job.day.Format("02Jan"))
	touched := map[string]world.Flight{}
	for _, sg := range append(append([]pnr.Segment{*declined}, out.Held...), out.Dropped...) {
		if g, ok := r.legs[strings.TrimLeft(sg.FlightNum, "0")+"/"+sg.Board]; ok && sg.Carrier == t.Carrier.Designator && sg.WireDate == wire {
			touched[reaccomKey(g)] = g
		}
	}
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
	// to 1 passenger.
	Sent   map[string]int `json:"sent"`
	ByKind map[string]int `json:"by_kind"`
	// NotReached is the passengers whom a notice could not reach, by the
	// reason: no contact, or refused.
	NotReached map[string]int `json:"not_reached"`
	// Home is the passengers of cancelled flights who were told before
	// they left for the airport. Answers is the bookings that were told of
	// a new flight, by what they answered. Refunded is the passengers who
	// asked for the money back.
	Home     int            `json:"home"`
	Answers  map[string]int `json:"answers"`
	Refunded int            `json:"refunded"`
}

// Notices is the day's notices of the carrier.
func (t *Tenant) Notices() (Notices, bool) {
	r := t.desk()
	if r == nil {
		return Notices{}, false
	}
	st := r.notifier.Stats()
	out := Notices{Policies: TellPolicies(), Sent: map[string]int{}, ByKind: map[string]int{}, NotReached: map[string]int{}, Answers: map[string]int{}}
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
		for k, n := range fl.Answers {
			out.Answers[k] += n
		}
	}
	return out, true
}
