package dayplan

import (
	"errors"
	"fmt"

	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// A flight that the day cancelled can be put back. Reinstate is the
// plan's part of it, and it is a trial: the plan takes the cancellation
// away, works the day again, and reads what the day then has. When the
// flight flies, the day stays as it then is. When the plan cancels the
// flight again, the day goes back to what it was, and the caller has the
// reason: the aircraft is at another airport, no crew can fly the leg, or
// a night rule closes an airport to it. A line that is worked again with
// nothing changed comes out as it was, so the day after a trial that
// fails is the day before it (recover.go tries its ways in the same way).
// All of it is done with the plan's lock held.
//
// The slot. A cancellation that the world heard gave the flight's slots
// back, and the flights behind it moved up (Release). A flight that is
// put back asks again: in each regulation that held it, it takes the
// first slot that is free at or after its own time. The flights that
// moved up keep their slots, so the flight can wait longer than it did.
// A regulation that began while the flight was cancelled never held it,
// and does not hold it now.

// ErrNotCancelled says the plan does not hold the flight cancelled.
var ErrNotCancelled = errors.New("the flight is not cancelled")

// ErrRecorded says the record of a recorded day cancelled the flight. The
// record is what happened, and the plan does not fly a flight that the
// record has not.
var ErrRecorded = errors.New("the record of the day cancelled the flight")

// TooSoonError says a flight cannot be put back because it would leave
// too soon after the present.
type TooSoonError struct {
	// Leaves is the minute of the day at which the flight would leave, and
	// Notice the least minutes from the present to that minute.
	Leaves, Notice int
}

func (e *TooSoonError) Error() string {
	return fmt.Sprintf("the flight would leave at minute %d, less than %d minutes from the present", e.Leaves, e.Notice)
}

// AgainError says the plan cancelled the flight again when it worked the
// day with the flight put back. Reason is the plan's reason.
type AgainError struct {
	Reason string
	// subject names the flight, and is its state before the trial:
	// cancelled, or uncovered when the world had heard no cancellation.
	subject string
	is      laws.State
}

func (e *AgainError) Error() string { return "the plan cancels the flight again: " + e.Reason }

// Unwrap is the refusal of the flight's machine: the flight stays as it
// is, and Reason is the need that did not hold. A lever that returns the
// error with %w gives the seat the refusal whole.
func (e *AgainError) Unwrap() error {
	// The move that a reinstatement asks of a flight that the world has
	// not heard cancelled is the move that covers it: the refusal names
	// the event of the table, and the command is the table's too.
	on := laws.FlightReinstate
	if e.is == laws.FlightUncovered {
		on = laws.FlightCover
	}
	return laws.FlightDay.Refuse(e.subject, e.is, on, e.Reason)
}

// Reinstate puts back a flight that the day cancelled, at now minutes
// into the day (-1 before the day). With minutes, the flight leaves at
// least that much later than its schedule: the minutes are a delay of its
// own, as a retime's are. notice is the least number of minutes from the
// present to the flight's departure.
//
// It returns the legs whose fate changed: the flight, the legs of its
// line, and the legs of another line whose crew comes off this one. When
// it returns an error the plan is as it was.
func (p *Plan) Reinstate(m *world.Manifest, f world.Flight, minutes, now, notice int) ([]world.Flight, error) {
	if p == nil {
		return nil, errors.New("the day has no plan")
	}
	all, _ := p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	key := Key(f)
	pf := p.Flights[key]
	switch {
	case pf == nil || !pf.Cancelled:
		return nil, ErrNotCancelled
	case p.rec[key].Cancelled:
		return nil, ErrRecorded
	}
	was, heard := *pf, p.released[key]
	lk := lineKey(f.Carrier, f.Tail)
	onLine := f.Tail != "" && len(all[lk]) > 0
	// The legs that the line's work can change, as they are now.
	before := map[string]Flight{key: was}
	if onLine {
		for _, l := range p.group(lk) {
			for _, g := range all[l] {
				before[Key(g)] = *p.Flights[Key(g)]
			}
		}
	}
	// The flight with no cancellation, with no choice of a seat for a
	// night rule, and with nothing of the airports: the surface pass gives
	// it its de-icing and its waits for the runway and for a gate, and
	// decides about the night again.
	p.tally(pf, -1)
	pf.Cancelled, pf.Reason, pf.Code = false, "", ""
	pf.CurfewChoice, pf.Curfew, pf.CurfewAt, pf.Divert = "", 0, "", ""
	pf.Hold, pf.Queue = 0, 0
	pf.GateWait, pf.Remote, pf.DeIce, pf.DeIced = 0, false, 0, 0
	pf.DeIceHold, pf.GateSize, pf.GateChoice, pf.Bus = 0, 0, "", 0
	pf.Stand, pf.TowAt = 0, 0
	pf.Own = max(pf.Own, minutes)
	p.tally(pf, +1)
	delete(p.released, key)
	giveBack := p.slotsAgain(f, pf, now)
	p.settle(f)
	p.recount()
	pf.DepDelay, pf.ArrDelay = p.standing(f, pf)
	// back puts the plan back as it was.
	back := func() {
		p.tally(pf, -1)
		*pf = was
		p.tally(pf, +1)
		if heard {
			p.released[key] = true
		}
		giveBack()
		p.recount()
	}
	if leaves := f.DepMin + pf.DepDelay; now >= 0 && leaves < now+notice {
		back()
		return nil, &TooSoonError{Leaves: leaves, Notice: notice}
	}
	// The flight's line is worked again, and then the airports. A crew
	// that changes aircraft takes the change to the line of another
	// aircraft: a leg that had no crew, because its crew was to come off
	// this flight, has its crew again.
	again := func() {
		if onLine {
			p.rework(m, lk, now)
		}
		p.surface(m, now)
	}
	rippled := p.ripples()
	again()
	if pf.Cancelled {
		// The day is worked again with the flight as it was. The pass that
		// cancelled the flight again worked the lines with it cancelled,
		// and for a late aircraft that is the day as it was. It is not for
		// 2 crews that change aircraft with each other (pairing.go). A
		// flight that somebody cancelled is free, and the crew that was to
		// take it can keep its own aircraft. A flight that the plan cancels
		// for its crew is not free, and the trial had that crew change
		// aircraft as scheduled.
		reason := pf.Reason
		back()
		again()
		rippled(before)
		is := laws.FlightUncovered
		if heard {
			is = laws.FlightCancelled
		}
		return nil, &AgainError{Reason: reason, subject: f.Carrier + f.Number + " from " + f.From, is: is}
	}
	var changed []world.Flight
	if onLine {
		for _, l := range p.group(lk) {
			for _, g := range all[l] {
				if before[Key(g)] != *p.Flights[Key(g)] {
					changed = append(changed, g)
				}
			}
		}
	} else {
		changed = append(changed, f)
	}
	return append(changed, rippled(before)...), nil
}

// slotsAgain gives a flight that holds no slot a slot in each regulation
// that held it before: the first that is free at or after the flight's
// own time at the regulated point. The flight is held when that slot is
// later than its own time. It returns how to give the slots back.
func (p *Plan) slotsAgain(f world.Flight, pf *Flight, now int) (giveBack func()) {
	key := Key(f)
	type taken struct {
		b *slotBook
		k int
		// owned says the slot had an owner before the flight took it.
		owned bool
		open  []int
	}
	var took []taken
	dep, arr := p.unqueued(f, pf)
	for i := range p.Regulations {
		b := p.Regulations[i].book
		if b == nil {
			continue
		}
		if _, held := b.flights[key]; !held {
			continue
		}
		if _, has := b.slot[key]; has {
			continue
		}
		// The flight's own time at the point, with its own delay, and no
		// earlier than it can be told and be off the blocks.
		e := b.eto(f) + float64(arr)
		if b.depart || b.entry != nil {
			e = b.eto(f) + float64(dep)
		}
		e = max(e, p.earliest(b, f, now))
		open := append([]int(nil), b.open...)
		k := b.bucket(e)
		for b.taken[k] != "" {
			k++
		}
		_, owned := b.owner[k]
		at := b.take(f, e)
		// A slot that was given back and not taken since is taken now.
		rest := b.open[:0]
		for _, s := range b.open {
			if s != k {
				rest = append(rest, s)
			}
		}
		b.open = rest
		if d := b.wait(f, k, e); d > 0 && at > e {
			b.delay[key] = d
		}
		took = append(took, taken{b: b, k: k, owned: owned, open: open})
	}
	return func() {
		for _, t := range took {
			delete(t.b.slot, key)
			delete(t.b.taken, t.k)
			delete(t.b.delay, key)
			if !t.owned {
				delete(t.b.owner, t.k)
			}
			t.b.open = t.open
		}
	}
}
