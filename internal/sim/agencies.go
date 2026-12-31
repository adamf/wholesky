package sim

// The agencies of the distribution systems tell their customers, and the
// customers answer through them.
//
// A booking that an agency made through a distribution system is in that
// system's book, and the carrier has a copy. When the carrier cancels a
// flight or announces new times, the system hears the schedule message.
// Jetway puts the status of the change on the segment, and the booking on
// the system's schedule-change queue (gateway.ScheduleStatus, and
// pkg/gateway/accept.go for the pages that were read). The system's engine
// finds other flights for a cancelled one, and those have the status TK
// until the agent accepts them (irops.Engine.Advise).
//
// The agency is the world's. It works its queue some minutes after the
// task comes, tells its customer, and does what the customer says. The
// minutes are the world's own numbers, by the kind of agency: an online
// agency sends a message with no person in the way, a travel management
// company has a desk that works its queue at all hours, and a travel agent
// calls the customer.
//
//	online agency              10 minutes
//	travel management company  30 minutes
//	travel agent               120 minutes
//
// A booking has its own number, which puts it from half of those minutes
// to half as many again. No source was read for any of them.
//
// The customer answers as a passenger of the carrier's own book does, at
// the same shares (host/notices.go and host/delays.go): the notice does not
// make the right. A passenger who is at the airport before the agency has
// told them finds out there, and answers there. The change is made in the
// distribution system's booking in each case: an acceptance, another
// flight from the system's engine, or a refund of the ticket and the seats
// given back.
//
// The carrier may tell the passenger itself where the booking has a
// contact (SSR CTCE or CTCM), under its tell policy, and may not where the
// passenger refused one (SSR CTCR). The carrier's word can come first. The
// answer still goes through the agency, which holds the booking.
//
// A booking that no agency of the world made has nobody to tell its
// customer: its new flights are confirmed holdings, as before.

import (
	"context"
	"errors"
	"hash/fnv"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/rescode"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/rights"
	"github.com/adamf/wholesky/internal/world"
)

// agencyTells is the minutes from a task on an agency's queue to the
// agency's word to its customer, by the kind of agency. The world's
// numbers.
var agencyTells = map[string]int{market.OTA: 10, market.TMC: 30, market.Agency: 120}

// agencyMinutes is the minutes after which the agency of a booking tells
// its customer: from half of its kind's minutes to half as many again, by
// the booking's own number.
func agencyMinutes(kind, locator string) int {
	base := agencyTells[kind]
	h := fnv.New32a()
	h.Write([]byte(locator + "agency"))
	return base/2 + int(h.Sum32()%uint32(base+1))
}

// Who told a passenger of a booking that a distribution system holds.
const (
	toldByCarrier = "carrier"
	toldByAgency  = "agency"
	toldAtAirport = "airport"
)

// The events that an agency tells its customer of.
const (
	heldCancelled = "cancelled"
	heldRetimed   = "retimed"
)

// HeldBooking is 1 booking that a distribution system holds on a flight
// that was cancelled or has new times, and what its agency and its
// passengers did.
type HeldBooking struct {
	System  string `json:"system"`
	Locator string `json:"locator"`
	Flight  string `json:"flight"`
	Board   string `json:"board"`
	Off     string `json:"off"`
	// Event is cancelled or retimed. Agency is the agency's number, and
	// Kind its kind: ota, tmc or agency.
	Event  string `json:"event"`
	Agency string `json:"agency"`
	Kind   string `json:"kind"`
	Seats  int    `json:"seats"`
	// QueuedAt is the minute of the day at which the task came on the
	// agency's queue, TellsAt the minute at which the agency tells its
	// customer, and AirportAt the minute at which the party is at the
	// airport.
	QueuedAt  int `json:"queued_at"`
	TellsAt   int `json:"tells_at"`
	AirportAt int `json:"airport_at"`
	// Told says the party knows. ToldBy is who told it first: the carrier,
	// the agency, or nobody before the airport. ToldAt is that minute, and
	// AfterMin the minutes from the task to it.
	Told     bool   `json:"told"`
	ToldBy   string `json:"told_by,omitempty"`
	ToldAt   int    `json:"told_at,omitempty"`
	AfterMin int    `json:"after_min,omitempty"`
	// Answer is what the party said through the agency: accepted, another
	// flight, refund, or that no other flight had room. It is empty for a
	// party that was told of new times that give no right to the money,
	// and for a party that has no flight. Refunded says the party has the
	// money back, and Left that the system found it no flight.
	Answer   string   `json:"answer,omitempty"`
	Refunded bool     `json:"refunded,omitempty"`
	Left     bool     `json:"left,omitempty"`
	Way      string   `json:"way,omitempty"`
	To       []string `json:"to,omitempty"`

	g        *GDSNode
	pnrID    string
	ref      int
	own      string
	f        world.Flight
	refs     []int
	tomorrow bool
	moved    bool
	busy     bool
	done     bool
}

// agencyDesk is the bookings that the world's agencies have to tell their
// customers of today.
type agencyDesk struct {
	mu    sync.Mutex
	held  map[string]*HeldBooking
	order []string
	// work has the answers of the day made 1 at a time, and wg counts those
	// that are being made.
	work sync.Mutex
	wg   sync.WaitGroup
}

func heldKey(system, pnrID string, ref int, event string) string {
	return system + "/" + pnrID + "/" + strconv.Itoa(ref) + "/" + event
}

// reset forgets the day's bookings.
func (d *agencyDesk) reset() {
	d.mu.Lock()
	d.held, d.order = nil, nil
	d.mu.Unlock()
}

// agencyOf says a record is the booking of an agency of the world.
func (s *Sim) agencyOf(rec *pnr.PNR) bool {
	if s.commerce == nil || rec == nil {
		return false
	}
	_, ok := s.commerce.agency[rec.Origin.Agent]
	return ok
}

// agencyQueued hears a task that a distribution system put on its
// schedule-change queue. A cancellation or new times of a flight of today,
// on the booking of an agency of the world, is the agency's to tell.
func (s *Sim) agencyQueued(g *GDSNode, item *store.QueueItem) {
	event := map[string]string{"schedule_cnl": heldCancelled, "schedule_tim": heldRetimed}[item.Code]
	if event == "" || item.Queue != store.QueueScheduleChange || s.commerce == nil {
		return
	}
	rec, err := g.Store.GetPNRByID(context.Background(), item.PNRID)
	if err != nil {
		return
	}
	a, ok := s.commerce.agency[rec.Origin.Agent]
	sg := rec.SegmentByRef(item.SegmentRef)
	if !ok || sg == nil || sg.Status == "XX" {
		return
	}
	f, ok := s.legOf(sg.Carrier, sg.FlightNum, sg.Board)
	if !ok {
		return
	}
	hb := &HeldBooking{System: g.Designator, Locator: rec.RecordLocator, Flight: f.Carrier + f.Number, Board: f.From, Off: f.To, Event: event,
		Agency: a.Code, Kind: a.Kind, Seats: sg.Seats, g: g, pnrID: item.PNRID, ref: item.SegmentRef, f: f}
	for _, l := range rec.Locators {
		if l.Owner == sg.Carrier {
			hb.own = l.Value
		}
	}
	hb.QueuedAt = max(s.minuteOf(f.Carrier), 0)
	hb.TellsAt = hb.QueuedAt + agencyMinutes(a.Kind, rec.RecordLocator)
	hb.AirportAt = f.DepMin - 46
	if t := s.Tenants[f.Carrier]; t != nil && !s.External(f.Carrier) && len(rec.Passengers) > 0 {
		hb.AirportAt = t.CounterMinute(hb.own, rec.Passengers[0].Surname, sg.Class, f, s.dateOf(f.Carrier))
	}
	key := heldKey(g.Designator, item.PNRID, item.SegmentRef, event)
	d := &s.agencies
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.held == nil {
		d.held = map[string]*HeldBooking{}
	}
	if d.held[key] == nil {
		d.held[key] = hb
		d.order = append(d.order, key)
	}
}

// agencyMoved hears that a distribution system's engine has other flights
// for a booking of a cancelled flight. The carrier tells the passenger of
// them where it has a contact and its policy says so.
func (s *Sim) agencyMoved(ctx context.Context, g *GDSNode, item *store.QueueItem, out irops.Outcome) {
	d := &s.agencies
	d.mu.Lock()
	hb := d.held[heldKey(g.Designator, item.PNRID, item.SegmentRef, heldCancelled)]
	if hb == nil {
		d.mu.Unlock()
		return
	}
	wire := strings.ToUpper(s.dateOf(hb.f.Carrier).Format("02Jan"))
	hb.refs, hb.tomorrow = nil, false
	for _, sg := range out.Held {
		hb.refs = append(hb.refs, sg.Ref)
		hb.tomorrow = hb.tomorrow || sg.WireDate != wire
	}
	hb.moved, hb.Way, hb.To, hb.Left = true, out.Kind, out.Legs, false
	if hb.done && hb.Answer == "" {
		// The agency told its customer that there was no flight. It tells
		// the customer again now.
		hb.done = false
		hb.TellsAt = max(s.minuteOf(hb.f.Carrier), hb.TellsAt)
	}
	own, f, ref := hb.own, hb.f, hb.ref
	d.mu.Unlock()
	t := s.Tenants[f.Carrier]
	if t == nil || s.External(f.Carrier) || own == "" {
		return
	}
	if rec, err := g.Store.GetPNRByID(ctx, item.PNRID); err == nil {
		if was := rec.SegmentByRef(ref); was != nil {
			t.TellMoved(ctx, own, *was, out.Held)
		}
	}
}

// agenciesAt has each agency whose minute has come tell its customer, and
// the customer answer. A party that is at the airport by the minute, and
// was not told, finds out there. The answers are made 1 at a time, behind
// the day's loop.
func (s *Sim) agenciesAt(ctx context.Context, minute int) {
	d := &s.agencies
	d.mu.Lock()
	var due []*HeldBooking
	for _, key := range d.order {
		hb := d.held[key]
		if hb != nil && !hb.done && !hb.busy && min(hb.TellsAt, hb.AirportAt) <= s.minuteAt(hb.f.Carrier, minute) {
			hb.busy = true
			due = append(due, hb)
		}
	}
	d.mu.Unlock()
	if len(due) == 0 {
		return
	}
	sort.SliceStable(due, func(i, j int) bool {
		if a, b := min(due[i].TellsAt, due[i].AirportAt), min(due[j].TellsAt, due[j].AirportAt); a != b {
			return a < b
		}
		return due[i].Locator < due[j].Locator
	})
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		d.work.Lock()
		defer d.work.Unlock()
		for _, hb := range due {
			s.agencyAnswer(ctx, hb)
		}
	}()
}

// agencyAnswer is 1 booking's turn: who told the party first and when, and
// what the party says.
func (s *Sim) agencyAnswer(ctx context.Context, hb *HeldBooking) {
	word, heard := 0, false
	if t := s.Tenants[hb.f.Carrier]; t != nil && !s.External(hb.f.Carrier) && hb.own != "" {
		word, heard = t.WordOf(hb.f, hb.own, hb.Event == heldRetimed)
	}
	at, by := firstWord(hb.TellsAt, hb.AirportAt, word, heard)
	var answer string
	var refunded, left bool
	switch hb.Event {
	case heldCancelled:
		answer, refunded, left = s.answerCancelled(ctx, hb)
	case heldRetimed:
		answer, refunded = s.answerRetimed(ctx, hb)
	}
	d := &s.agencies
	d.mu.Lock()
	hb.Told, hb.ToldBy, hb.ToldAt, hb.AfterMin = true, by, at, max(at-hb.QueuedAt, 0)
	hb.Answer, hb.Refunded, hb.Left = answer, refunded, left
	hb.busy, hb.done = false, true
	d.mu.Unlock()
}

// firstWord is who told a party first, and at which minute of the day. The
// agency tells at its minute. A party that is at the airport before that
// minute finds out there. The carrier's own notice, when one reached the
// party, is first when it is no later than both.
func firstWord(tells, airport, word int, heard bool) (at int, by string) {
	at, by = tells, toldByAgency
	if airport < tells {
		at, by = airport, toldAtAirport
	}
	if heard && word <= at {
		at, by = word, toldByCarrier
	}
	return at, by
}

// accept is the agent's acceptance of what a booking now holds.
func (s *Sim) accept(ctx context.Context, hb *HeldBooking, note string) {
	if _, err := hb.g.GW.AcceptSchedule(ctx, hb.Locator, gateway.AcceptOptions{By: "agency " + hb.Agency, Note: note}); err != nil && !errors.Is(err, gateway.ErrNothingToAccept) {
		s.log.Debug("an agency's acceptance was not recorded", "locator", hb.Locator, "err", err)
	}
}

// refund gives a party its money back through the agency: the coupons of
// the segments named are refunded, and the seats are given back to the
// carrier. The fare stays in the ledger, and the scorecard has the refund.
func (s *Sim) refund(ctx context.Context, hb *HeldBooking, refs []int, why string) {
	s.refundAsked.Store(hb.Locator, true)
	by := "agency " + hb.Agency
	if _, err := hb.g.GW.Refund(ctx, hb.Locator, gateway.RefundOptions{By: by, Reason: why, Segments: refs}); err != nil {
		s.log.Debug("a refund through an agency was not recorded on a ticket", "locator", hb.Locator, "err", err)
	}
	if _, err := hb.g.GW.Cancel(ctx, hb.Locator, gateway.CancelOptions{Segments: refs, By: by, Reason: why}); err != nil {
		s.log.Warn("a passenger who asked an agency for the money back still holds the flight", "locator", hb.Locator, "err", err)
	}
}

// another asks the distribution system's engine for another way than the
// segment that the party declines. routes, when set, narrows the ways. It
// gives the outcome, or nil when no other way had room.
func (s *Sim) another(ctx context.Context, hb *HeldBooking, declined int, routes func(irops.Router) irops.Router) *irops.Outcome {
	rec, err := hb.g.Store.GetPNR(ctx, hb.Locator)
	if err != nil {
		return nil
	}
	sg := rec.SegmentByRef(declined)
	if sg == nil || !rescode.ActionCode(sg.Status).Confirmed() {
		return nil
	}
	const code = "passenger_asked"
	if _, err := hb.g.GW.Queues.PlaceForSegment(ctx, rec, sg, store.QueueScheduleChange, code, sg.Describe()+": the passenger asked for another flight", ""); err != nil {
		return nil
	}
	items, _ := hb.g.Store.ListQueue(ctx, store.QueueFilter{Queue: store.QueueScheduleChange, PNRID: rec.ID})
	for _, it := range items {
		if !it.Pending() || it.Code != code || it.SegmentRef != declined {
			continue
		}
		e := s.iropsEngine(hb.g, s.log)
		if routes != nil {
			e.Routes = routes(e.Routes)
		}
		out, err := e.Rebook(ctx, it)
		if err != nil {
			if err := hb.g.GW.Queues.Work(ctx, it.ID, "agency "+hb.Agency, "no other flight has room: the passenger keeps this one"); err != nil {
				s.log.Debug("a passenger's request for another flight stays on the queue", "locator", hb.Locator, "err", err)
			}
			return nil
		}
		e.OnRebooked(ctx, it, *out)
		// The task of the flight that the passenger declined is done.
		for _, old := range items {
			if old.Pending() && old.ID != it.ID && old.SegmentRef == declined {
				if err := hb.g.GW.Queues.Work(ctx, old.ID, "agency "+hb.Agency, "the passenger asked for another flight"); err != nil {
					s.log.Debug("the task of a declined flight stays on the queue", "locator", hb.Locator, "err", err)
				}
			}
		}
		return out
	}
	return nil
}

// answerCancelled is what the party of a cancelled flight says through its
// agency. A party with no flight is told so, and has nothing to accept.
func (s *Sim) answerCancelled(ctx context.Context, hb *HeldBooking) (answer string, refunded, left bool) {
	s.agencies.mu.Lock()
	moved, refs, tomorrow := hb.moved, append([]int(nil), hb.refs...), hb.tomorrow
	s.agencies.mu.Unlock()
	if !moved {
		if re := s.reinstatedOf(hb.f); re != nil && !s.fateOf(hb.f).Cancelled {
			// The flight was put back, and the passenger flies on it.
			s.accept(ctx, hb, "the flight flies again")
			return "", false, false
		}
		return "", false, true
	}
	switch answer = host.AnswerOf(hb.Locator, tomorrow); answer {
	case host.AnswerRefund:
		s.refund(ctx, hb, refs, "the flight was cancelled, and the passenger asked for the money back")
		return answer, true, false
	case host.AnswerAnother:
		out := s.another(ctx, hb, refs[0], nil)
		if out == nil {
			answer = host.AnswerNoOther
		} else {
			s.agencies.mu.Lock()
			hb.Way, hb.To = out.Kind, out.Legs
			s.agencies.mu.Unlock()
		}
	}
	s.accept(ctx, hb, "the customer was told: "+answer)
	return answer, false, false
}

// answerRetimed is what the party of a flight with new times says through
// its agency. New times that give no right to the money are accepted, and
// so are those of a party that misses its flight onward: the airport's
// draw has that party on the next flight.
func (s *Sim) answerRetimed(ctx context.Context, hb *HeldBooking) (answer string, refunded bool) {
	f := hb.f
	fate := s.fateOf(f)
	if fate.Cancelled {
		// The cancellation has its own task.
		return "", false
	}
	rec, err := hb.g.Store.GetPNR(ctx, hb.Locator)
	if err != nil {
		return "", false
	}
	long := rights.For(s.disrupted(f, fate, false)).RefundRight
	if !long || s.missesOnward(rec, hb.ref, f) {
		s.accept(ctx, hb, "the customer was told of the new times")
		return "", false
	}
	lands := f.ArrMin + fate.ArrDelay
	switch answer = host.DelayAnswerOf(hb.Locator, f.DepMin+fate.DepDelay >= s.dayEnds(f.Carrier)); answer {
	case host.AnswerRefund:
		s.refund(ctx, hb, []int{hb.ref}, "the flight is delayed, and the passenger asked for the money back")
		return answer, true
	case host.AnswerAnother:
		out := s.another(ctx, hb, hb.ref, func(inner irops.Router) irops.Router {
			return irops.RouterFunc(func(ctx context.Context, tr irops.Trip) ([]irops.Routing, error) {
				all, err := inner.Routings(ctx, tr)
				if err != nil {
					return nil, err
				}
				var sooner []irops.Routing
				for _, rt := range all {
					if s.landsBefore(rt, lands) {
						sooner = append(sooner, rt)
					}
				}
				return sooner, nil
			})
		})
		if out == nil {
			answer = host.AnswerNoOther
		} else {
			s.agencies.mu.Lock()
			hb.Way, hb.To = out.Kind, out.Legs
			s.agencies.mu.Unlock()
		}
	}
	s.accept(ctx, hb, "the customer was told: "+answer)
	return answer, false
}

// missesOnward says a record has a flight of today onward from a delayed
// flight that the delay makes it miss, by the day's times.
func (s *Sim) missesOnward(rec *pnr.PNR, ref int, f world.Flight) bool {
	lands := f.ArrMin + s.fateOf(f).ArrDelay
	wire := strings.ToUpper(s.dateOf(f.Carrier).Format("02Jan"))
	for i := range rec.Segments {
		on := &rec.Segments[i]
		if on.Ref == ref || on.Type != pnr.SegmentAir || on.Board != f.To || on.WireDate != wire || !rescode.ActionCode(on.Status).Confirmed() {
			continue
		}
		g, ok := s.legOf(on.Carrier, on.FlightNum, on.Board)
		if !ok || g.DepMin < f.DepMin {
			continue
		}
		if lands+s.connectTime(f, g) > g.DepMin+s.fateOf(g).DepDelay {
			return true
		}
	}
	return false
}

// landsBefore says a routing is of today and lands before a minute of the
// day, by the day's times.
func (s *Sim) landsBefore(rt irops.Routing, minute int) bool {
	if len(rt.Legs) == 0 {
		return false
	}
	for _, c := range rt.Legs {
		if !c.Depart.Equal(s.utcDate()) {
			return false
		}
	}
	last := rt.Legs[len(rt.Legs)-1]
	g, ok := s.legOf(last.Carrier, last.FlightNum, last.Board)
	return ok && g.ArrMin+s.fateOf(g).ArrDelay < minute
}

// heldKind is the bookings of 1 kind of agency.
type heldKind struct {
	Bookings   int `json:"bookings"`
	Passengers int `json:"passengers"`
	Told       int `json:"told"`
	// AfterMin is the mean minutes from the task on the agency's queue to
	// the first word that a passenger had, over the passengers told.
	AfterMin float64 `json:"after_min"`
	after    int
}

// heldView is what a seat reads of the passengers that a distribution
// system holds on its cancelled and delayed flights of the day.
type heldView struct {
	// Bookings and Passengers are those of the agencies of the world.
	// Told is the passengers who know, By the same by who told them first
	// (carrier, agency, airport), and ToTell those who do not know yet.
	// AfterMin is the mean minutes from the task on the agency's queue to
	// the first word, over the passengers told.
	Bookings   int            `json:"bookings"`
	Passengers int            `json:"passengers"`
	Told       int            `json:"told"`
	By         map[string]int `json:"by"`
	ToTell     int            `json:"to_tell"`
	AfterMin   float64        `json:"after_min"`
	// Answers is the bookings by what they said through the agency.
	// Refunded is the passengers with the money back, and Left those for
	// whom the system found no flight.
	Answers  map[string]int `json:"answers"`
	Refunded int            `json:"refunded"`
	Left     int            `json:"left"`
	// Kinds is the same by the kind of agency: ota, tmc, agency.
	Kinds map[string]*heldKind `json:"kinds"`
	// Minutes is the world's minutes for each kind of agency to tell its
	// customer.
	Minutes map[string]int `json:"minutes"`
	List    []HeldBooking  `json:"list,omitempty"`
}

// heldOf is the bookings that distribution systems hold on a carrier's
// flights, or on 1 of them, as a seat reads them.
func (s *Sim) heldOf(carrier string, only *world.Flight, list bool) heldView {
	v := heldView{By: map[string]int{}, Answers: map[string]int{}, Kinds: map[string]*heldKind{}, Minutes: agencyTells}
	d := &s.agencies
	d.mu.Lock()
	defer d.mu.Unlock()
	after := 0
	for _, key := range d.order {
		hb := d.held[key]
		if hb == nil || hb.f.Carrier != carrier || (only != nil && (hb.f.Number != only.Number || hb.f.From != only.From)) {
			continue
		}
		k := v.Kinds[hb.Kind]
		if k == nil {
			k = &heldKind{}
			v.Kinds[hb.Kind] = k
		}
		v.Bookings++
		k.Bookings++
		v.Passengers += hb.Seats
		k.Passengers += hb.Seats
		if hb.Told {
			v.Told += hb.Seats
			k.Told += hb.Seats
			v.By[hb.ToldBy] += hb.Seats
			after += hb.AfterMin * hb.Seats
			k.after += hb.AfterMin * hb.Seats
		} else {
			v.ToTell += hb.Seats
		}
		if hb.Answer != "" {
			v.Answers[hb.Answer]++
		}
		if hb.Refunded {
			v.Refunded += hb.Seats
		}
		if hb.Left {
			v.Left += hb.Seats
		}
		if list {
			v.List = append(v.List, *hb)
		}
	}
	if v.Told > 0 {
		v.AfterMin = float64(after) / float64(v.Told)
	}
	for _, k := range v.Kinds {
		if k.Told > 0 {
			k.AfterMin = float64(k.after) / float64(k.Told)
		}
	}
	return v
}

// heldSeats is the seats of the bookings that distribution systems hold on
// a flight after 1 event, by what the world knows of them: those with the
// money back, those with no flight, and those that keep a flight.
func (s *Sim) heldSeats(f world.Flight, event string) (refunded, left, kept int) {
	d := &s.agencies
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, hb := range d.held {
		if hb.f.Carrier != f.Carrier || hb.f.Number != f.Number || hb.f.From != f.From || hb.Event != event || !hb.done {
			continue
		}
		switch {
		case hb.Refunded:
			refunded += hb.Seats
		case hb.Left:
			left += hb.Seats
		default:
			kept += hb.Seats
		}
	}
	return refunded, left, kept
}

// elsewhereRefunds is the change to the refunds of a cancelled flight for
// the seats held elsewhere whose passengers have answered through their
// agencies. The list of the carrier's own book took a quarter of the fares
// of each seat held elsewhere (faresByList). A passenger with the money
// back, or with no flight, has the fare back in full, and a passenger who
// keeps a flight has none back. total is the seats that the flight had.
func elsewhereRefunds(fares int64, total, back, left, kept int) int64 {
	if total <= 0 {
		return 0
	}
	share := func(seats int) int64 { return fares * int64(seats) / int64(total) }
	return share(back+left) - int64(float64(share(back+left+kept))*refundShare)
}

// cancelledRefunds is the refunds and the seats on other carriers of 1
// cancelled flight, as the scorecard counts them.
func (s *Sim) cancelledRefunds(f world.Flight) (refunds, others int64) {
	sold, _ := seatWorld{s}.booked(f)
	_, _, refunds, others, _ = s.cancelledFlight(f, sold)
	return refunds, others
}
