package sim

// A cancelled flight that is put back. Until 24 December 2026 a
// cancellation was final: a seat that cancelled a flight by mistake, or
// whose aircraft or crew came back, had no way to fly it.
//
// The reinstate lever undoes each thing that the cancellation did.
//
//   - The plan works the leg again (dayplan.Reinstate). The flight flies
//     only when its aircraft and a crew are there and no night rule stops
//     it. When the plan cancels it again, the lever says why, and nothing
//     else is done. The flight asks for its slot again.
//   - Distribution hears an ad hoc schedule message with the action RIN,
//     under the marketing carrier's code too for a codeshare, as it heard
//     the cancellation. The carrier's classes go back to their ladder.
//   - The airport lets the closed departure go, and the flight's ground
//     timetable runs again, counted from the time at which the flight now
//     leaves: the name list, the counter, the flight plan, the gate and
//     the door.
//   - The passengers whom the carrier or a distribution system moved stay
//     on their new flights. The passengers who are still on the flight
//     fly on it.
//
// The money. A fare is revenue when its flight leaves, and the ledger has
// each fare once, on the leg that it was sold for. A cancelled flight's
// fares are counted when it is cancelled. Put back, the flight is a
// flight still to leave: its fares are not revenue until it leaves, and
// then they are counted once. The refunds go: nobody is left without a
// seat. What the carrier pays other carriers for the passengers whom they
// now fly stays, and so does what the law owes the passengers who were
// moved.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/world"
)

// reinstateNotice is the least number of minutes from the present to the
// departure of a flight that is put back. It is checkinCloses: the counter
// of a flight closes 45 minutes before it leaves, and a flight that is put
// back later than that has no counter for its passengers.
const reinstateNotice = checkinCloses

// evReinstate is a cancelled flight put back: every machine's copy of the
// day flies it again.
const evReinstate = "reinstate"

// listWait is how long a flight that is put back waits, by the wall
// clock, for its name list to reach the airport. A test shortens it.
var listWait = 5 * time.Second

// reinstatement is a flight that was cancelled today and put back.
type reinstatement struct {
	carrier string
	// at is the minute of the day at which the flight was put back. later
	// is the delay that it then had: its ground timetable is that many
	// minutes later than the schedule's.
	at, later int
	// staying is the passengers who were still on the flight and fly on
	// it, and moved those whom the cancellation moved to other flights.
	staying, moved int
	// others is what the carrier pays the other carriers that fly the
	// passengers who were moved to them, and owed what the law owes the
	// passengers who were moved, both in cents. refunded is the fares of
	// the passengers who were moved and asked for the money back.
	others, owed, refunded int64
}

// deskEvents are the steps of the ground timetable that ask a desk or
// draw a fault. A flight that is put back after their time does not have
// them: the seat that put it back chose its time, and its aircraft is the
// one that the plan gave it.
var deskEvents = map[string]bool{"retime": true, "aircraft substitution": true, "connections": true}

// passed is the steps of the ground timetable whose time had come when
// the flight was put back. They run at once, in order.
func (r *reinstatement) passed(f world.Flight) []groundEvent {
	var out []groundEvent
	for _, g := range groundEvents {
		if !deskEvents[g.what] && r.due(f, g) <= r.at {
			out = append(out, g)
		}
	}
	return out
}

// due is the minute at which a step of the ground timetable comes for the
// flight.
func (r *reinstatement) due(f world.Flight, g groundEvent) int {
	return f.DepMin + r.later - g.before
}

// because is an error with words of its own that unwraps to its cause.
type because struct {
	words string
	cause error
}

func (e *because) Error() string { return e.words }
func (e *because) Unwrap() error { return e.cause }

// reinstatedOf is a flight's record when it was put back today.
func (s *Sim) reinstatedOf(f world.Flight) *reinstatement {
	v, ok := s.reinstated.Load(dayplan.Key(f))
	if !ok {
		return nil
	}
	return v.(*reinstatement)
}

// oneAtATime is the lock of a flight's cancellation and reinstatement: a
// cancellation is announced whole, or undone whole, and never the 2 at
// once.
func (s *Sim) oneAtATime(f world.Flight) *sync.Mutex {
	v, _ := s.announcing.LoadOrStore(dayplan.Key(f), &sync.Mutex{})
	return v.(*sync.Mutex)
}

// reinstate is the reinstate lever.
func (s *Sim) reinstate(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, minutes int) (string, error) {
	name := flightName(f)
	switch {
	case !s.planned():
		return "", fmt.Errorf("the day has no plan")
	case s.External(f.Carrier):
		return "", fmt.Errorf("%s runs on its own node, which announces its own flights", f.Carrier)
	case minutes < 0:
		return "", fmt.Errorf("a flight is not put back earlier than its schedule: the minutes are 0 or more")
	case s.isClosed(f.From, f.To):
		return "", fmt.Errorf("%s is not reinstated: its airport is closed", name)
	}
	// The machine of the flight is asked first (laws.FlightDay). A flight
	// that is cancelled has the move reinstate. A flight that the plan
	// expects to cancel, and of which nobody has heard, is uncovered: to
	// put it back is the move that covers it. A flight in another state
	// has no such move, and the seat has the machine's refusal. Until 31
	// December 2026 the lever answered in words of its own.
	is := s.flightState(f, s.minuteOf(f.Carrier))
	on := laws.FlightReinstate
	if is == laws.FlightUncovered {
		on = laws.FlightCover
	}
	if _, ok := laws.FlightDay.Move(is, on); !ok {
		return "", laws.RefuseFlight(flightSubject(f), is, laws.FlightReinstate, "")
	}
	// A flight of a day leaves less than 24 hours after its schedule, as
	// for a retime. This need is asked before the plan: with 100,000
	// minutes the plan refused for the crew's duty, which is not the
	// cause.
	if minutes > dayplan.LatestDelay {
		return "", s.refuseFlight(f, laws.FlightReinstate, fmt.Sprintf("it cannot leave %d minutes after its schedule: a flight of a day leaves less than 24 hours after its schedule. The latest that it can leave is %s on the next day, with %d minutes",
			minutes, hhmm(f.DepMin+dayplan.LatestDelay), dayplan.LatestDelay))
	}
	s.turn.RLock()
	defer s.turn.RUnlock()
	mu := s.oneAtATime(f)
	mu.Lock()
	defer mu.Unlock()
	key := dayplan.Key(f)
	was := s.fateOf(f)
	pos := s.minuteOf(f.Carrier)
	changed, err := s.flightPlan(f).Reinstate(s.Manifest, f, minutes, pos, reinstateNotice)
	var soon *dayplan.TooSoonError
	var again *dayplan.AgainError
	switch {
	case errors.Is(err, dayplan.ErrNotCancelled):
		return "", fmt.Errorf("%s is not cancelled", name)
	case errors.Is(err, dayplan.ErrRecorded):
		return "", fmt.Errorf("%s is not reinstated: the record of the day cancelled it, and it did not fly", name)
	case errors.As(err, &soon):
		return "", fmt.Errorf("%s is not reinstated: it would leave at %s, less than %d minutes from now. Give it minutes: with %d it leaves %d minutes from now",
			name, hhmm(soon.Leaves), soon.Notice, pos+soon.Notice-f.DepMin, soon.Notice)
	case errors.As(err, &again):
		// The words are the lever's, and the cause is the plan's: when the
		// plan's error unwraps to the refusal of the flight's machine, the
		// seat has that refusal.
		return "", &because{words: fmt.Sprintf("%s is not reinstated: %s. Nothing is announced", name, again.Reason), cause: again}
	case err != nil:
		return "", err
	}
	now := s.fateOf(f)
	leaves := f.DepMin + now.DepDelay
	res := fmt.Sprintf("reinstated: %s leaves %s with %s", name, hhmm(leaves), s.reg(f))
	if now.DepDelay > 0 {
		res += fmt.Sprintf(" (+%d)", now.DepDelay)
	}
	// The desks decide about the flight afresh.
	s.nightTold.Delete(key)
	s.gateTold.Delete(key)
	s.askedAircraft.Delete(key)
	s.waits.Delete(key)
	if _, heard := s.announced.LoadAndDelete(key); !heard {
		res += ". The world had not heard of the cancellation, and no message goes out"
	} else {
		res += s.announceReinstatement(ctx, t, f, day, was, now, minutes, pos)
	}
	// A delay that is long enough to tell distribution of.
	if now.DepDelay >= announceFrom {
		if err := t.Retime(ctx, f, day, now.DepDelay, now.ArrDelay); err != nil {
			s.log.Debug("reinstated flight's new time not sent", "flight", f.Carrier+f.Number, "err", err)
		}
	}
	if s.Airline != nil {
		s.Airline.Emit(f.Carrier, "incident", fmt.Sprintf("%s reinstated: it leaves %s", name, hhmm(leaves)),
			map[string]any{"flight": f.Carrier + f.Number, "board": f.From, "delay": now.DepDelay, "cancelled": false})
	}
	// The other legs of the line: the ones that fly again, and the ones
	// that the aircraft now leaves behind.
	var others []world.Flight
	for _, g := range changed {
		if dayplan.Key(g) != key {
			others = append(others, g)
		}
	}
	if len(others) > 0 {
		res += ". " + s.tell(others)
		s.askStranded(context.WithoutCancel(ctx), others)
	}
	return res, nil
}

// announceReinstatement undoes what announceCancellation did, for a
// flight that the plan flies again, and returns what it did in words for
// the lever's answer. The caller holds the flight's lock.
func (s *Sim) announceReinstatement(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, was, now dayplan.Flight, minutes, pos int) string {
	key := dayplan.Key(f)
	s.sendSchedule(ctx, t, "RIN", f, day)
	out := t.Reinstate(ctx, f, day)
	re := &reinstatement{carrier: f.Carrier, at: pos, later: now.DepDelay, staying: out.Staying, moved: out.Moved}
	if out.HasRecord {
		_, re.others = faresByList(s.legRevenue(f), out.Record, func(flown string) int {
			if s.commerce == nil {
				return partners.InterlineCharge
			}
			return s.commerce.charge(f.Carrier, flown)
		})
		re.refunded = refundsAsked(s.legRevenue(f), out.Record)
	}
	// The passengers who were moved are owed for the cancellation. A
	// passenger who was moved and then asked for the money back is owed
	// for it too. Those of them who were told before they left home are
	// owed no care. The record of a flight that is put back has those
	// passengers, and not the passengers who stay on the flight.
	re.owed = s.owedCancelled(f, was, re.moved+out.Record.Refunded, out.Record.Home, out.Record.List)
	s.reinstated.Store(key, re)
	// The other machines of the world fly the flight again.
	body, _ := json.Marshal(map[string]int{"minutes": minutes})
	s.publish(worldEvent{Kind: evReinstate, Carrier: f.Carrier, Number: f.Number, From: f.From, Pos: pos, Body: body})
	res := ": ASM RIN to distribution, the airport told, the flight for sale and its check-in open again"
	// The slot message goes out 2 hours before the scheduled time. A
	// flight that is put back after that hears of its slot now.
	switch {
	case now.Program != "":
		s.flowTold(f, now, pos)
	case s.ANSP != nil && f.DepMin-slotBefore <= pos:
		if err := s.ANSP.Slot(ctx, s.carriers[f.Carrier], f, day, now); err != nil {
			s.log.Debug("slot not sent", "flight", f.Carrier+f.Number, "err", err)
		}
	}
	switch {
	case now.CTOT > 0 && now.Program != "":
		res += fmt.Sprintf(", a slot with EDCT %s in the %s %s", hhmm(now.CTOT), kindName(now.Program), now.Regulation)
	case now.CTOT > 0:
		res += fmt.Sprintf(", a slot with CTOT %s under %s", hhmm(now.CTOT), now.Regulation)
	}
	s.desksBusy.Add(1)
	go func() {
		defer s.desksBusy.Add(-1)
		s.groundAgain(context.WithoutCancel(ctx), t, f, day, re)
	}()
	res += fmt.Sprintf(". %d passengers are still on it and fly on it: %d of our own book, and %d whose bookings a distribution system holds", out.Staying, out.Own, out.Staying-out.Own)
	res += fmt.Sprintf(". %d of our own book were moved to other flights and stay there", out.Moved)
	return res
}

// scheduleNotices is the ad hoc schedule message with an action for a
// flight, for each code that the flight is sold under: the code of the
// carrier that flies it, and the marketing carrier's for a codeshare. A
// message that 1 of the 2 codes does not hear leaves that code's bookings
// as they were.
func scheduleNotices(action string, f world.Flight, day time.Time) map[string]string {
	date := strings.ToUpper(day.Format("02Jan"))
	out := map[string]string{f.Carrier: fmt.Sprintf("ASM\nUTC\n%s\n%s%s/%s\n%s %s", action, f.Carrier, f.Number, date, f.From, f.To)}
	if f.Marketing != "" && f.Marketing != f.Carrier {
		out[f.Marketing] = fmt.Sprintf("ASM\nUTC\n%s\n%s%s/%s\n%s %s", action, f.Marketing, f.MarketingNumber, date, f.From, f.To)
	}
	return out
}

// sendSchedule sends a flight's schedule message with an action to
// distribution: from the carrier t that flies the flight, and from the
// marketing carrier of a codeshare when this machine runs it.
func (s *Sim) sendSchedule(ctx context.Context, t *host.Tenant, action string, f world.Flight, day time.Time) {
	for code, text := range scheduleNotices(action, f, day) {
		from := t
		if code != f.Carrier {
			from = s.Tenants[code]
		}
		if from == nil {
			continue
		}
		if err := from.SendSchedule(ctx, text); err != nil {
			s.log.Debug("schedule message not sent", "action", action, "flight", code+f.Number, "err", err)
		}
	}
}

// groundAgain runs the steps of a reinstated flight's ground timetable
// whose time has passed: the name list to the airport, and the waves of
// the counter that are due. The steps that are still to come are the
// day's loop's, at their times.
func (s *Sim) groundAgain(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, re *reinstatement) {
	for _, g := range re.passed(f) {
		err := g.do(ctx, s, t, f, day)
		if err != nil && !errors.Is(err, dcs.ErrFlightNotFound) {
			s.log.Debug(g.what+" failed for a reinstated flight", "flight", f.Carrier+f.Number, "err", err)
		}
		if g.what == "pnl" {
			s.awaitListed(ctx, t, f, day)
		}
	}
}

// awaitListed waits until departure control has opened a flight from its
// name list, for listWait at the most.
func (s *Sim) awaitListed(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time) {
	key := dcs.Key{Flight: f.Carrier + f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: f.From}
	for until := time.Now().Add(listWait); time.Now().Before(until) && ctx.Err() == nil; time.Sleep(2 * time.Millisecond) {
		if _, err := t.DCS.Flight(key); err == nil {
			return
		}
	}
}

// reinstateHere is another machine's reinstatement of a flight, done on
// this machine's copy of the day.
func (s *Sim) reinstateHere(ev worldEvent, f world.Flight) {
	var body struct {
		Minutes int `json:"minutes"`
	}
	json.Unmarshal(ev.Body, &body) //nolint:errcheck
	if _, err := s.flightPlan(f).Reinstate(s.Manifest, f, body.Minutes, ev.Pos, 0); err != nil {
		s.log.Warn("a flight that another machine reinstated is not reinstated here", "flight", f.Carrier+f.Number, "err", err)
		return
	}
	// The record keeps this machine's distribution systems from moving
	// the flight's passengers (reaccom.go).
	s.reinstated.Store(dayplan.Key(f), &reinstatement{carrier: f.Carrier, at: ev.Pos, later: s.fateOf(f).DepDelay})
}
