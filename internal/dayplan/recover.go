package dayplan

import (
	"fmt"
	"sort"

	"github.com/adamf/wholesky/internal/world"
)

// Recover is what an operations desk does about legs that have no
// aircraft, when nobody answers for it. It tries the ways that a person
// has, each on the day as it stands, and keeps the one that leaves the
// fewest flights cancelled. Of 2 that leave as many, it keeps the one
// with the fewer minutes of delay, and then the one with the fewer steps.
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
}

// Recovery is what Recover did.
type Recovery struct {
	// Steps are the levers pulled, in words. None says nothing helped.
	Steps []string `json:"steps"`
	// Cancelled and DelayMin are the flights cancelled and the minutes of
	// delay among the legs concerned, before and after.
	WasCancelled int `json:"was_cancelled"`
	WasDelayMin  int `json:"was_delay_min"`
	Cancelled    int `json:"cancelled"`
	DelayMin     int `json:"delay_min"`
}

// way is one recovery to try: its steps, each with how to undo it.
type way struct {
	words []string
	undo  []func()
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
	measure := func() (cancelled, delay int) {
		for _, g := range legs {
			pf := p.Flights[Key(g)]
			switch {
			case pf.Cancelled && p.rec[Key(g)].Cancelled:
			case pf.Cancelled:
				cancelled++
			case !gone(g, pf, now):
				delay += pf.DepDelay
			}
		}
		return cancelled, delay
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
			// is: a crew from a crew base rides a flight to it.
			for _, r := range opt.Rides(t.At) {
				on := r.On
				ask.Base, ask.Ride = r.Base, &on
				if fe, _ = p.addFerry(m, ask, now); fe.Failed == "" {
					how = fmt.Sprintf(" with a crew from %s", r.Base)
					break
				}
			}
		}
		if fe.Failed != "" {
			return false
		}
		w.words = append(w.words, fmt.Sprintf("ferry %s %s-%s%s", tail, fe.From, fe.To, how))
		w.undo = append(w.undo, func() { p.removeFerry(m, carrier, tail, fe.Number, now) })
		return true
	}
	swap := func(w *way, other string) bool {
		if _, err := p.swap(m, carrier, mine, other, now); err != nil {
			return false
		}
		w.words = append(w.words, fmt.Sprintf("swap %s with %s", mine, other))
		w.undo = append(w.undo, func() { p.swap(m, carrier, mine, other, now) }) //nolint:errcheck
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
	rec.WasCancelled, rec.WasDelayMin = measure()
	best, bestC, bestD, bestN := -1, rec.WasCancelled, rec.WasDelayMin, 0
	for i, try := range tries {
		w := &way{}
		try(w)
		if len(w.undo) > 0 {
			crews(w)
			c, d := measure()
			if c < bestC || (c == bestC && d < bestD) || (c == bestC && d == bestD && best >= 0 && len(w.undo) < bestN) {
				best, bestC, bestD, bestN = i, c, d, len(w.undo)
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
	rec.Cancelled, rec.DelayMin = measure()
	p.Summary.Duties = p.dutiesCut + p.Summary.Reserves
	var changed []world.Flight
	for _, g := range legs {
		pf, b := p.Flights[Key(g)], before[Key(g)]
		if b.DepDelay != pf.DepDelay || p.landsLater(g, b, pf) || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve || b.Reason != pf.Reason {
			changed = append(changed, g)
		}
	}
	return rec, changed
}

// shortNumber is a flight number without the zeros that fill it out.
func shortNumber(n string) string {
	for len(n) > 1 && n[0] == '0' {
		n = n[1:]
	}
	return n
}
