package dayplan

import (
	"fmt"
	"sort"

	"github.com/adamf/wholesky/internal/world"
)

// Recover is what an operations desk does about legs that have no
// aircraft, when nobody answers for it. It tries the ways that a person
// has, each on the day as it stands, and keeps the one that leaves the
// fewest passengers on cancelled flights. Of 2 that leave as many, it
// keeps the one with the fewer flights cancelled, then the fewer minutes
// of delay that the passengers have, then the fewer minutes of ferry
// flight, and then the fewer steps. Where the world does not say how many
// passengers a flight has, each flight counts as 1 passenger.
//
// The ways are these. A ferry takes the aircraft to where the leg begins.
// A swap gives the legs to an aircraft of the type that is at the
// station. A swap and a ferry together give the legs to that aircraft and
// bring the aircraft that was left behind to the legs it took in the
// swap. After each of them, a leg that has an aircraft and no crew gets a
// reserve crew, positioned from a crew base on a flight that still
// leaves. Nothing is tried that a seat cannot do with the levers swap,
// ferry and position.
//
// Each way is tried by doing it and reading the day, and then undone. A
// line that is worked again with nothing changed comes out as it was, so
// the day after a trial is the day before it. All of it is done with the
// plan's lock held: nobody reads a day that is half tried.

// Ride is a flight that a reserve crew can take from a crew base to a
// station.
type Ride struct {
	Base string
	On   world.Flight
}

// RideTries is the most flights that the desk tries as the ride of the
// pilots of 1 ferry. Each try works the lines of the aircraft again.
const RideTries = 3

// RecoverOptions is what the plan needs from the world to recover a line.
type RecoverOptions struct {
	// Spares are aircraft that a swap could give the legs to, the best
	// first: of the leg's type, at the leg's station.
	Spares []string
	// Block is the minutes that a ferry takes between 2 airports; 0 when
	// no ferry can fly between them, as when one of them is closed.
	Block func(from, to string) int
	// Rides are the flights from a crew base to a station that a reserve
	// crew can still report for, the first to land first.
	Rides func(station string) []Ride
	// Passengers is the passengers that a flight has booked. With nil,
	// each flight counts as 1.
	Passengers func(f world.Flight) int
}

// Recovery is what Recover did.
type Recovery struct {
	// Steps are the levers pulled, in words. None says nothing helped.
	Steps []string `json:"steps"`
	// NoFerry says why a ferry that the desk tried does not fly, and is
	// "" when it tried none or each one flew. With no step, it is why the
	// aircraft stays where it is.
	NoFerry string `json:"no_ferry,omitempty"`
	// Cancelled and DelayMin are the flights cancelled and the minutes of
	// delay among the legs concerned, before and after. Left is the
	// passengers on those cancelled flights. The legs concerned are those
	// of the lines that the desk works, and each leg of another line that
	// a way changed: 2 crews that change aircraft with each other join
	// their 2 lines, and a way that gets one line back can leave a leg of
	// the other with no crew.
	WasCancelled int `json:"was_cancelled"`
	WasDelayMin  int `json:"was_delay_min"`
	WasLeft      int `json:"was_left"`
	Cancelled    int `json:"cancelled"`
	DelayMin     int `json:"delay_min"`
	Left         int `json:"left"`
}

// toll is what a day costs among the legs that a recovery concerns, in the
// order in which the desk compares 2 ways.
type toll struct {
	// left is the passengers on cancelled flights, cancelled the flights,
	// delay the minutes of delay times the passengers who have them, and
	// plain the minutes of delay of the flights.
	left, cancelled, delay, plain int
	// ferry is the minutes of ferry flight, and steps the levers pulled.
	ferry, steps int
}

// less says a day costs less than another.
func (a toll) less(b toll) bool {
	for _, d := range [...]int{a.left - b.left, a.cancelled - b.cancelled, a.delay - b.delay, a.ferry - b.ferry, a.steps - b.steps} {
		if d != 0 {
			return d < 0
		}
	}
	return false
}

// way is one recovery to try: its steps, each with how to undo it, and
// the minutes of ferry flight in it.
type way struct {
	words []string
	undo  []func()
	ferry int
}

// Recover tries the ways to give a leg its aircraft back and keeps the
// best. f is the first leg that has no aircraft. It returns what it did
// and the legs whose fate changed.
func (p *Plan) Recover(m *world.Manifest, f world.Flight, now int, opt RecoverOptions) (Recovery, []world.Flight) {
	if p == nil {
		return Recovery{}, nil
	}
	all, _ := p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	if pf := p.Flights[Key(f)]; pf == nil || !pf.NoAircraft() || p.released[Key(f)] {
		return Recovery{}, nil
	}
	carrier, mine := f.Carrier, p.aircraft(f)
	// The legs concerned: the lines of the leg, of its aircraft and of
	// each spare, with what a swap has joined to them.
	lines := map[string]bool{}
	for _, t := range append([]string{f.Tail, mine}, opt.Spares...) {
		for _, lk := range p.group(lineKey(carrier, t)) {
			lines[lk] = true
		}
	}
	var legs []world.Flight
	for lk := range lines {
		legs = append(legs, all[lk]...)
	}
	sort.Slice(legs, func(i, j int) bool { return Key(legs[i]) < Key(legs[j]) })
	before := map[string]Flight{}
	for _, g := range legs {
		before[Key(g)] = *p.Flights[Key(g)]
	}
	// A crew that changes aircraft takes a change to a line that is not
	// one of these: the legs of such lines are in the answer too, and in
	// what a way costs.
	rippled := p.ripples()
	pax := map[string]int{}
	paxOf := func(g world.Flight) int {
		n, ok := pax[Key(g)]
		if !ok {
			n = 1
			if opt.Passengers != nil {
				n = max(opt.Passengers(g), 0)
			}
			pax[Key(g)] = n
		}
		return n
	}
	add := func(t *toll, g world.Flight, pf *Flight) {
		switch {
		case pf.Cancelled && p.rec[Key(g)].Cancelled:
		case pf.Cancelled:
			t.cancelled++
			t.left += paxOf(g)
		case !gone(g, pf, now):
			t.plain += pf.DepDelay
			t.delay += pf.DepDelay * paxOf(g)
		}
	}
	// measure is the toll of the day as it is, and with it the toll of
	// the day as it was among the legs of other lines that a way has
	// changed (others). The desk works the lines of the leg, of its
	// aircraft and of each spare. Until 24 December 2026 it counted the
	// legs of those lines alone. A way that got them back by a swap could
	// take a crew from a leg of another line, and the desk did not see
	// that leg: it called 3 flights cancelled where 2 were a recovery.
	measure := func() (t, others toll) {
		for _, g := range legs {
			add(&t, g, p.Flights[Key(g)])
		}
		for k, r := range p.ripple {
			if _, mine := before[k]; mine {
				continue
			}
			add(&t, r.f, p.Flights[k])
			b := r.was
			add(&others, r.f, &b)
		}
		return t, others
	}
	// where is the airport an aircraft is at for its next leg.
	where := func(tail string) (Tail, bool) {
		for _, t := range p.fleet(m, carrier, now) {
			if t.Tail == tail {
				return t, true
			}
		}
		return Tail{}, false
	}
	// noFerry is why the last ferry that the desk tried and that did not
	// fly does not. The ferries of 1 recovery are of 1 aircraft, from where
	// it is to where the first leg of its line leaves.
	noFerry := ""
	ferry := func(w *way, tail string, to world.Flight) bool {
		t, ok := where(tail)
		if !ok || t.At == "" || t.At == to.From || opt.Block == nil {
			return false
		}
		block := opt.Block(t.At, to.From)
		if block <= 0 {
			return false
		}
		ask := Ferry{Carrier: carrier, Aircraft: tail, From: t.At, To: to.From, Dep: now + FerryNotice, Block: block, Before: Key(to)}
		fe, _ := p.addFerry(m, ask, now)
		how := ""
		if fe.Failed != "" && opt.Rides != nil {
			// No crew is with the aircraft and none is on call where it
			// is: a crew from a crew base rides a flight to it. The desk
			// tries the first RideTries flights that fly. A flight that the
			// plan holds cancelled is no ride, and is not 1 of the tries:
			// the flights of the aircraft's own line to the station are
			// the first in the list, and they have no aircraft.
			tried := 0
			for _, r := range opt.Rides(t.At) {
				if pg := p.Flights[Key(r.On)]; pg == nil || pg.Cancelled {
					continue
				}
				if tried++; tried > RideTries {
					break
				}
				on := r.On
				ask.Base, ask.Ride = r.Base, &on
				if fe, _ = p.addFerry(m, ask, now); fe.Failed == "" {
					how = fmt.Sprintf(" with a crew from %s", r.Base)
					break
				}
			}
		}
		if fe.Failed != "" {
			noFerry = fmt.Sprintf("The ferry of %s from %s to %s does not fly: %s", tail, t.At, to.From, fe.Failed)
			return false
		}
		w.ferry += fe.Block
		w.words = append(w.words, fmt.Sprintf("ferry %s %s-%s%s", tail, fe.From, fe.To, how))
		w.undo = append(w.undo, func() { p.removeFerry(m, carrier, tail, fe.Number, now) })
		return true
	}
	swap := func(w *way, other string) bool {
		if _, err := p.swap(m, carrier, mine, other, now, -1); err != nil {
			return false
		}
		w.words = append(w.words, fmt.Sprintf("swap %s with %s", mine, other))
		w.undo = append(w.undo, func() { p.swap(m, carrier, mine, other, now, -1) }) //nolint:errcheck
		return true
	}
	// crews positions a reserve for each leg that has an aircraft and no
	// crew, where a flight from a crew base gets there.
	crews := func(w *way) {
		if opt.Rides == nil {
			return
		}
		for _, g := range legs {
			pf := p.Flights[Key(g)]
			if !pf.ForCrew() || p.released[Key(g)] || gone(g, pf, now) {
				continue
			}
			for _, r := range opt.Rides(g.From) {
				pos, _ := p.position(m, g, r.Base, r.On, now)
				if pos.Used {
					g := g
					w.words = append(w.words, fmt.Sprintf("position a crew from %s for %s%s", r.Base, g.Carrier, shortNumber(g.Number)))
					w.undo = append(w.undo, func() {
						delete(p.posn, Key(g))
						p.rework(m, lineKey(g.Carrier, g.Tail), now)
					})
					break
				}
			}
		}
	}
	// stranded is the first leg of an aircraft that it cannot reach.
	stranded := func(tail string) (world.Flight, bool) {
		if t, ok := where(tail); ok && len(t.Stranded) > 0 {
			return t.Stranded[0], true
		}
		return world.Flight{}, false
	}
	back := func(w *way) {
		for i := len(w.undo) - 1; i >= 0; i-- {
			w.undo[i]()
		}
	}
	// The ways, each as a function that pulls its levers.
	tries := []func(w *way){
		func(w *way) { ferry(w, mine, f) },
	}
	for _, sp := range opt.Spares {
		sp := sp
		tries = append(tries,
			func(w *way) { swap(w, sp) },
			func(w *way) {
				if !swap(w, sp) {
					return
				}
				// The aircraft that was left behind has the spare's legs
				// now: bring it to the first of them.
				if g, ok := stranded(mine); ok {
					ferry(w, mine, g)
				}
			})
	}
	rec := Recovery{}
	// base is the toll of the lines that the desk works, as the day is. A
	// way is held against it with the legs of other lines that some way
	// changed, each as it was: the 2 tolls are then of the same legs.
	base, _ := measure()
	wasWith := func(others toll) toll {
		return toll{left: base.left + others.left, cancelled: base.cancelled + others.cancelled, delay: base.delay + others.delay, plain: base.plain + others.plain}
	}
	// A way is kept when it leaves fewer passengers, fewer flights or
	// less delay than the day as it is: a ferry that changes nothing is
	// not flown. Of the ways that do, the desk keeps the one that costs
	// least.
	// least is what the best way changes: its toll less the toll of the
	// day as it was, among the same legs. 2 ways are compared by what each
	// changes, because the legs of other lines that one way changed are
	// not those that another did.
	best, least := -1, toll{}
	for i, try := range tries {
		w := &way{}
		try(w)
		if len(w.undo) > 0 {
			crews(w)
			t, others := measure()
			was := wasWith(others)
			d := toll{left: t.left - was.left, cancelled: t.cancelled - was.cancelled, delay: t.delay - was.delay, plain: t.plain - was.plain, ferry: w.ferry, steps: len(w.undo)}
			if better := d.left < 0 || (d.left == 0 && (d.cancelled < 0 || (d.cancelled == 0 && d.delay < 0))); better && (best < 0 || d.less(least)) {
				best, least = i, d
			}
		}
		back(w)
	}
	if best >= 0 {
		w := &way{}
		tries[best](w)
		crews(w)
		rec.Steps = w.words
	}
	rec.NoFerry = noFerry
	now2, others := measure()
	was := wasWith(others)
	rec.WasCancelled, rec.WasDelayMin, rec.WasLeft = was.cancelled, was.plain, was.left
	rec.Cancelled, rec.DelayMin, rec.Left = now2.cancelled, now2.plain, now2.left
	p.Summary.Duties = p.dutiesCut + p.Summary.Reserves
	var changed []world.Flight
	for _, g := range legs {
		pf, b := p.Flights[Key(g)], before[Key(g)]
		if b.DepDelay != pf.DepDelay || p.landsLater(g, b, pf) || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve || b.Reason != pf.Reason {
			changed = append(changed, g)
		}
	}
	return rec, append(changed, rippled(before)...)
}

// shortNumber is a flight number without the zeros that fill it out.
func shortNumber(n string) string {
	for len(n) > 1 && n[0] == '0' {
		n = n[1:]
	}
	return n
}
