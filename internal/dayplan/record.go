package dayplan

import "github.com/adamf/wholesky/internal/world"

// A recorded day flies the record until somebody changes it. Weather or
// a ground stop that is added while the day runs, an aircraft gone
// technical, a seat's retime: each makes some flights later than the
// record has them. The plan then works from 4 rules.
//
// The record is the floor. No flight leaves or lands earlier than the
// record has it. A flight that a new regulation holds lands at the later
// of its recorded time and its slot, and leaves that much later than the
// record. A flight that a ground stop holds leaves at the later of its
// recorded time and its release, and lands that much later than the
// record. The record's time in the air stands in each case.
//
// The record's story stands until a regulation moves the flight. A
// flight whose record is later than its new slot keeps the cause that
// the record gives it. The regulation counts the flight's wait against
// the schedule, as it does for every flight, and the flight's fate does
// not change.
//
// The record's turn is the turn. A leg waits for its aircraft, as on any
// day. Where the record shows a turn shorter than the plan's least turn,
// the record's is taken: the airline did it. A tail that nothing changed
// is the record again, to the minute, however many times it is worked.
//
// The crews are held to the limits only where the change breaks a duty
// that the record kept. The plan's duties are its own: the record does
// not say who flew what. A duty that is over the limits at the record's
// own times was flown, and it is reported, as before. A duty that was
// within the limits at the record's times and is over them now is the
// change's doing, and it is worked as on any other day: a reserve where
// one answers, and a cancellation for crew where none does.

// keepRecord copies the fate that the record gives each flight.
func (p *Plan) keepRecord(m *world.Manifest) {
	p.rec = make(map[string]Flight, len(m.Flights))
	for _, f := range m.Flights {
		if f.Actual == nil {
			continue
		}
		r := *p.Flights[Key(f)]
		r.Cancelled = f.Actual.Cancelled
		p.rec[Key(f)] = r
	}
}

// own is a recorded flight's delay with what was added to its own: a
// seat's retime, or an aircraft gone technical.
func own(pf *Flight, r Flight) (dep, arr int) {
	add := max(pf.Own-r.Own, 0)
	return r.DepDelay + add, r.ArrDelay + add
}

// standing is a leg's delay without the chain down its tail. On a day
// that is not a record it is the leg's own delay or its slot's,
// whichever is longer, and the leg lands as much less late as it makes
// up of its own delay in the air. On a recorded day it is the record's,
// with what was added to the leg's own and what each regulation with a
// slot list holds it for. A reserve callout is on top where no roster
// works it. The minutes of a remote stand are not in it: only a leg of a
// line has them, and the line's work adds them (workLeg).
//
// A line that is worked again with nothing changed must come out as it
// was. Until 23 December 2026 a leg that was worked again landed as late
// as it left: the minutes that it made up in the air were lost, the legs
// after it left later, and working every line of a day of 103,688
// flights again changed 4,945 of them.
func (p *Plan) standing(f world.Flight, pf *Flight) (dep, arr int) {
	dep, arr = p.unqueued(f, pf)
	return dep + pf.Curfew + pf.Hold + pf.DeIce, landed(arr+pf.Curfew+pf.Hold+pf.DeIce, p.queued(pf))
}

// queued is the wait of a leg in the queue for the runway beyond the
// reference wait, as it moves the time at which the leg lands. In a plan
// that flies each leg in its block, a wait that is shorter than the
// reference wait makes up delay (landed). In a plan that draws the flown
// block of a leg (Options.Flown) it makes up nothing: the draw has the
// waits of an ordinary day in it, and it is not under the least block of
// the type. On a flown Tuesday of 1 January 2027 the 2 together took 110
// of 7,405 landed legs under the least block, 1 of them by 24 minutes.
func (p *Plan) queued(pf *Flight) int {
	if p.flown != nil {
		return max(pf.Queue, 0)
	}
	return pf.Queue
}

// landed is the delay with which a leg lands, from its delay before the
// queue for the runway and its wait in that queue beyond the reference
// wait. A wait that is shorter than the reference wait makes up delay,
// and does not make the leg land before the time that it had.
func landed(arr, queue int) int { return max(arr+queue, min(arr, 0)) }

// unqueued is standing before what the airports add to the leg: the
// desk's hold for a night rule, the tower's hold at the gate, the
// de-icing and the wait in the queue for the runway. Those come on the
// leg's delay with its late aircraft: see workLeg and surface.go. The
// wait for a gate is not in standing. Only a leg of a line has one, and
// the line's work adds it (workLeg).
func (p *Plan) unqueued(f world.Flight, pf *Flight) (dep, arr int) {
	key := Key(f)
	r, ok := p.rec[key]
	if !ok {
		// A leg lands as late as it left, less what it makes up of its
		// own delay in the air (Recover), or with the minutes that it
		// flies over its block on the day (BlockOver, which is under 0
		// for most legs). A plan has 1 of the 2, and the other is 0.
		dep = max(pf.Own, pf.ATFM)
		arr = max(pf.Own-pf.Recover, pf.ATFM) + pf.BlockOver
	} else {
		dep, arr = own(pf, r)
		for i := range p.Regulations {
			b := p.Regulations[i].book
			if b == nil {
				continue
			}
			w := b.delay[key]
			switch {
			case w <= 0:
			case b.depart && w > dep:
				// Off the blocks at the slot, and the record's time in the air.
				arr += w - dep
				dep = w
			case !b.depart && b.entry != nil && w > dep:
				// At the airspace at the slot: held on the ground for it,
				// and the record's time in the air.
				arr += w - dep
				dep = w
			case !b.depart && b.entry == nil && w > arr:
				// Over the airport at the slot, and held on the ground for it.
				dep += w - arr
				arr = w
			}
		}
	}
	if pf.ByHand && p.Staff == nil {
		dep += ReserveCall
		arr += ReserveCall
	}
	// A route around an airspace is more minutes in the air.
	return dep, arr + pf.Route
}

// hold makes a flight as late as its slot does, after a regulation took
// it. The delay only grows here: the chain down a tail is worked again
// by whoever added the regulation.
func (p *Plan) hold(f world.Flight) {
	pf := p.Flights[Key(f)]
	if _, ok := p.rec[Key(f)]; !ok {
		// The slot, and the minutes of a route around an airspace.
		dep, arr := p.unqueued(f, pf)
		pf.DepDelay = max(pf.DepDelay, dep)
		pf.ArrDelay = max(pf.ArrDelay, arr)
		return
	}
	dep, arr := p.standing(f, pf)
	pf.DepDelay = max(pf.DepDelay, dep)
	pf.ArrDelay = max(pf.ArrDelay, arr)
}

// settleRecorded works out a recorded flight's slot. A regulation with a
// slot list is the flight's story only when it makes the flight later
// than the record: the longest such wait names the regulation and the
// cause, and the calculated take-off time is the taxi after the flight's
// new off-block time. With no such regulation the record's own slot
// stands. It reports whether the slot changed.
func (p *Plan) settleRecorded(f world.Flight, pf *Flight, r Flight) bool {
	key := Key(f)
	dep, arr := own(pf, r)
	best := 0
	var by *Regulation
	for i := range p.Regulations {
		reg := &p.Regulations[i]
		if reg.book == nil {
			continue
		}
		w := reg.book.delay[key]
		if w <= best {
			continue
		}
		if at := reg.book.depart || reg.book.entry != nil; (at && w > dep) || (!at && w > arr) {
			best, by = w, reg
		}
	}
	was, wasReg := pf.ATFM, pf.Regulation
	if by == nil {
		pf.ATFM, pf.Regulation, pf.Cause, pf.CTOT = r.ATFM, r.Regulation, r.Cause, r.CTOT
		pf.Program, pf.CTA = "", 0
	} else {
		pf.ATFM, pf.Regulation, pf.Cause = best, by.Name, by.Cause
		pf.Program, pf.CTA = by.Kind, by.controlled(f, best)
		byHand := pf.ByHand
		pf.ByHand = false
		off, _ := p.unqueued(f, pf)
		pf.ByHand = byHand
		pf.CTOT = f.DepMin + off + p.taxiOut(f.From)
	}
	return was != pf.ATFM || wasReg != pf.Regulation
}

// recordedTurn is the turn a leg needs after the leg before it on the
// tail: the plan's, or the record's own when the record shows a shorter
// one. The record's turn can be less than nothing, where the record has
// a leg off before the leg ahead of it is in: the tail was changed on
// the day, and a delay to the first leg then passes whole to the second.
func (p *Plan) recordedTurn(prev, f world.Flight, turn int) int {
	r, ok := p.rec[Key(f)]
	rp, okp := p.rec[Key(prev)]
	if !ok || !okp || rp.Cancelled {
		return turn
	}
	return min(turn, (f.DepMin+r.DepDelay)-(prev.ArrMin+rp.ArrDelay))
}

// landsLater says a recorded leg's arrival changed. On a recorded day a
// leg has a time in the air of its own, and its arrival can move when
// its departure does not. On a day that is not a record a leg lands as
// late as it leaves once its tail is worked, so its departure says all.
func (p *Plan) landsLater(f world.Flight, was Flight, pf *Flight) bool {
	_, recorded := p.rec[Key(f)]
	return recorded && was.ArrDelay != pf.ArrDelay
}

// changed says the day has one of these legs at other times than the
// record does.
func (p *Plan) changed(legs []world.Flight, idx []int) bool {
	for _, i := range idx {
		pf := p.Flights[Key(legs[i])]
		r, ok := p.rec[Key(legs[i])]
		if !ok || pf == nil {
			continue
		}
		if pf.DepDelay != r.DepDelay || pf.ArrDelay != r.ArrDelay {
			return true
		}
	}
	return false
}
