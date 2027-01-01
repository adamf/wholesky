package dayplan

import (
	"errors"
	"fmt"
	"sort"

	"github.com/adamf/wholesky/internal/world"
)

// The time that a carrier gives a flight (docs/laws.md: the event retime
// of a flight, and what a party knows of a flight's time).
//
// A carrier that retimes a flight gives it a time of its own: the flight
// does not leave before it. The time is the schedule's with some minutes,
// and those minutes are the flight's own delay. The carrier can ask for a
// later time and for a sooner one. Until 31 December 2026 a retime took
// the larger of the delay that the flight had and the minutes asked: a
// carrier could make a delay longer and could not make it shorter.
//
// The flight can leave at the time asked when nothing else holds it
// later: the present, the record of a recorded day, its slot, its
// aircraft, its crew. Retime is a trial, as Reinstate is. It gives the
// flight the delay, works the line again, and reads what the day then
// has. When the flight leaves at the time asked, the day stays as it then
// is. When something holds the flight later, or the plan cancels it with
// that delay, the day goes back to what it was, and the caller has the
// reason and the soonest time at which the flight can leave. All of it is
// done with the plan's lock held, so nobody reads the day of the trial.
//
// What an airport adds to a flight comes on top of the time asked: the
// desk's hold for a night rule, the minutes of a remote stand, the
// tower's hold at the gate and the de-icing. So does the callout of a
// reserve crew that a seat called by hand. A flight that is asked to
// leave 60 minutes late and is de-iced for 12 minutes leaves 72 minutes
// late, and that is no refusal.

// ErrLeft says the flight has left: its time is what happened.
var ErrLeft = errors.New("the flight has left")

// ErrCancelled says the flight is cancelled and the plan does not take
// the cancellation back: the world has heard it, or somebody made it.
var ErrCancelled = errors.New("the flight is cancelled")

// The things that hold a flight later than the time asked.
const (
	HeldPast     = "the present"
	HeldSchedule = "its schedule"
	HeldRecord   = "the record of the day"
	HeldSlot     = "its slot"
	HeldAircraft = "its aircraft"
	HeldCrew     = "its crew"
	HeldDay      = "the day's plan"
)

// HeldError says a flight cannot leave at the time that was asked for.
type HeldError struct {
	// Asked is the minute of the day that was asked for, and Soonest the
	// soonest minute at which the flight can leave. By names what holds the
	// flight: HeldPast, HeldSchedule, HeldRecord, HeldSlot, HeldAircraft,
	// HeldCrew, or HeldDay for a delay whose cause the plan does not name.
	Asked, Soonest int
	By             string
}

func (e *HeldError) Error() string {
	return fmt.Sprintf("the flight cannot leave at minute %d: %s holds it, and the soonest is minute %d", e.Asked, e.By, e.Soonest)
}

// LatestDelay is the longest delay of its own that a flight can have, in
// minutes: 1 minute less than a day. A flight that leaves 24 hours or more
// after its schedule is no flight of its day: the next day's flight of
// the number leaves then. It is the world's number.
const LatestDelay = 24*60 - 1

// TooLateError says a flight cannot have the delay that was asked for:
// it would leave 24 hours or more after its schedule. Latest is the
// latest minute at which it can leave.
type TooLateError struct{ Asked, Latest int }

func (e *TooLateError) Error() string {
	return fmt.Sprintf("the flight cannot leave at minute %d: the latest is minute %d, 1 minute less than a day after its schedule", e.Asked, e.Latest)
}

// NotFlownError says the plan cancels the flight with the delay that was
// asked for. Reason is the plan's reason.
type NotFlownError struct{ Reason string }

func (e *NotFlownError) Error() string { return "the plan cancels the flight: " + e.Reason }

// onTop is the minutes that come on top of the time that a carrier gives
// a flight: what the airports add, and the callout of a reserve crew that
// a seat called by hand in a world with no roster.
func (p *Plan) onTop(pf *Flight) int {
	n := pf.Curfew + pf.Stand + pf.Hold + pf.DeIce
	if pf.ByHand && p.Staff == nil {
		n += ReserveCall
	}
	return n
}

// heldBy names what holds a flight later than its own delay, after the
// line was worked.
func (p *Plan) heldBy(f world.Flight, pf *Flight) string {
	_, recorded := p.rec[Key(f)]
	switch {
	case pf.LateAircraft > 0:
		return HeldAircraft
	case pf.LateCrew > 0 || pf.Reserve:
		return HeldCrew
	case pf.ATFM > 0 || pf.CTOT > 0:
		return HeldSlot
	case recorded:
		return HeldRecord
	}
	return HeldDay
}

// Retime gives a flight the time of its schedule with minutes, at now
// minutes into the day (-1 before the day). The minutes are the flight's
// own delay: more than it had, or fewer.
//
// It returns the legs whose fate changed: the flight, the later legs of
// its line, and the legs of another line whose crew comes off this one.
// With no change it returns none. When it returns an error the plan is as
// it was.
func (p *Plan) Retime(m *world.Manifest, f world.Flight, minutes, now int) ([]world.Flight, error) {
	if p == nil {
		return nil, errors.New("the day has no plan")
	}
	all, _ := p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	changed, _, _, err := p.retime(m, all, f, func(Flight) int { return minutes }, now)
	return changed, err
}

// WaitError says a flight does not wait: the wait would make a leg later
// by more than the minutes of the wait, or would cancel a leg.
type WaitError struct {
	// Leg is the leg, Later the minutes by which it would leave later, and
	// Reason the plan's reason when the wait would cancel it.
	Leg    world.Flight
	Later  int
	Reason string
}

func (e *WaitError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("the wait would cancel %s%s: %s", e.Leg.Carrier, shortNumber(e.Leg.Number), e.Reason)
	}
	return fmt.Sprintf("the wait would make %s%s leave %d minutes later", e.Leg.Carrier, shortNumber(e.Leg.Number), e.Later)
}

// Wait has a flight leave minutes later than the day has it, for its
// connecting passengers (docs/laws.md, the event wait for connections). The minutes come on the
// time that the flight has: its own delay, its slot, its late aircraft and
// its late crew. What the airports add to the flight is not counted a
// second time. Until 31 December 2026 the whole delay of the flight, with
// the hold for a night rule, the de-icing and the tower's hold in it,
// became the flight's own delay, and the plan then added those minutes
// again: a wait of 5 minutes for a flight that a night rule held for 180
// minutes made the flight leave 185 minutes later.
//
// A wait is those minutes and no more. The flight leaves that many
// minutes later. A later leg of its aircraft, or a leg whose crew comes
// off it, leaves later by those minutes at the most, and less by each
// buffer on the way. When the wait would make a leg later by more, or
// would cancel a leg, the flight does not wait: Wait gives a *WaitError,
// and the plan is as it was.
//
// It returns the legs whose fate changed.
func (p *Plan) Wait(m *world.Manifest, f world.Flight, minutes, now int) ([]world.Flight, error) {
	if p == nil {
		return nil, errors.New("the day has no plan")
	}
	if minutes <= 0 {
		return nil, errors.New("a wait is 1 minute or more")
	}
	all, _ := p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	changed, before, undo, err := p.retime(m, all, f, func(was Flight) int { return was.DepDelay - p.onTop(&was) + minutes }, now)
	if err != nil {
		return nil, err
	}
	// The legs in the order of the plan's keys, so that the same wait is
	// refused for the same leg each time.
	keys := make([]string, 0, len(before))
	for k := range before {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	byKey := map[string]world.Flight{Key(f): f}
	for _, g := range changed {
		byKey[Key(g)] = g
	}
	for _, k := range keys {
		was, pf := before[k], p.Flights[k]
		g, ok := byKey[k]
		if !ok || pf == nil {
			continue
		}
		var bad *WaitError
		switch later := pf.DepDelay - was.DepDelay; {
		case pf.Cancelled && !was.Cancelled:
			bad = &WaitError{Leg: g, Reason: pf.Reason}
		case later > minutes, k == Key(f) && later != minutes:
			bad = &WaitError{Leg: g, Later: later}
		}
		if bad != nil {
			undo()
			return nil, bad
		}
	}
	return changed, nil
}

// retime is the trial of Retime and of Wait. minutes gives the delay to
// ask for from the flight as it is. It returns the legs whose fate
// changed, the fate that each leg of the lines that were worked had
// before, and how to put the plan back. The caller holds the lock.
func (p *Plan) retime(m *world.Manifest, all map[string][]world.Flight, f world.Flight, ask func(was Flight) int, now int) ([]world.Flight, map[string]Flight, func(), error) {
	key := Key(f)
	pf := p.Flights[key]
	switch {
	case pf == nil || pf.Off:
		return nil, nil, nil, errors.New("the day does not fly the flight")
	case pf.Left:
		return nil, nil, nil, ErrLeft
	case pf.Cancelled && (p.released[key] || !pf.own() || p.rec[key].Cancelled):
		return nil, nil, nil, ErrCancelled
	}
	lk := lineKey(f.Carrier, f.Tail)
	onLine := f.Tail != "" && len(all[lk]) > 0
	// legs is the fate of each leg that the line's work can change, as it
	// is now.
	legs := func() map[string]Flight {
		out := map[string]Flight{key: *pf}
		if onLine {
			for _, l := range p.group(lk) {
				for _, g := range all[l] {
					out[Key(g)] = *p.Flights[Key(g)]
				}
			}
		}
		return out
	}
	// The line is worked first with nothing changed. A change that
	// somebody made to a leg, and that the line has not been worked with,
	// is then in the day before the trial: what the trial changes is the
	// trial's own. first has the day before that work, for the legs that
	// the caller is told of.
	first := legs()
	rippled := p.ripples()
	if onLine {
		p.dirty = true
		p.rework(m, lk, now)
	}
	was := *pf
	minutes := ask(was)
	if minutes < 0 {
		rippled(first)
		return nil, nil, nil, &HeldError{Asked: f.DepMin + minutes, Soonest: f.DepMin + was.DepDelay, By: HeldSchedule}
	}
	if minutes > LatestDelay {
		rippled(first)
		return nil, nil, nil, &TooLateError{Asked: f.DepMin + minutes, Latest: f.DepMin + LatestDelay}
	}
	before := legs()
	// try gives the flight a delay of its own and works the day with it.
	// On a recorded day the record is the floor, and the flight's own
	// delay is counted from the record's.
	try := func(delay int) {
		own := delay
		if r, ok := p.rec[key]; ok {
			own = r.Own + max(delay-r.DepDelay, 0)
		}
		p.tally(pf, -1)
		pf.Own = own
		p.tally(pf, +1)
		if onLine {
			p.rework(m, lk, now)
			return
		}
		// A flight with no line has no work of a line. Its time moves by
		// what its own delay moves. A delay that it had beyond its causes
		// is a floor: the day has the flight that late for a cause that
		// the plan does not name.
		old := was
		dep0, arr0 := p.standing(f, &old)
		dep1, arr1 := p.standing(f, pf)
		moved := func(had, from, to int) int {
			if had > from {
				return max(to, had)
			}
			return had + to - from
		}
		pf.DepDelay, pf.ArrDelay = moved(was.DepDelay, dep0, dep1), moved(was.ArrDelay, arr0, arr1)
	}
	// back puts the plan back as it was.
	back := func() {
		p.tally(pf, -1)
		*pf = was
		p.tally(pf, +1)
		if onLine {
			p.rework(m, lk, now)
		}
	}
	p.dirty = true
	try(minutes)
	if pf.Cancelled {
		reason := pf.Reason
		back()
		rippled(before)
		return nil, nil, nil, &NotFlownError{Reason: reason}
	}
	past := now >= 0 && f.DepMin+minutes < now
	if held := pf.DepDelay-p.onTop(pf) > minutes; held || past {
		by := HeldPast
		if !past {
			by = p.heldBy(f, pf)
		} else if f.DepMin+pf.DepDelay < now {
			// The soonest time: the present, or what holds the flight later
			// than the present.
			back()
			try(now - f.DepMin)
		}
		soonest := f.DepMin + pf.DepDelay
		back()
		rippled(before)
		return nil, nil, nil, &HeldError{Asked: f.DepMin + minutes, Soonest: soonest, By: by}
	}
	var changed []world.Flight
	if onLine {
		for _, l := range p.group(lk) {
			for _, g := range all[l] {
				if first[Key(g)] != *p.Flights[Key(g)] {
					changed = append(changed, g)
				}
			}
		}
	} else if first[key] != *pf {
		changed = append(changed, f)
	}
	others := rippled(first)
	for _, g := range others {
		if _, ok := before[Key(g)]; !ok {
			// A leg of another line whose crew comes off this one: its fate
			// before is not known here, and Wait holds it to the wait by
			// the fate that it has now.
			before[Key(g)] = *p.Flights[Key(g)]
		}
	}
	return append(changed, others...), before, func() { back() }, nil
}
