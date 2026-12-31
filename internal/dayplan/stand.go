package dayplan

import (
	"sort"
	"strings"

	"github.com/adamf/wholesky/internal/world"
)

// The aircraft that stand a day.
//
// A day works the lines that have a leg on it. With the calendar an
// aircraft can have no leg on a day (world.Flight.Days). It stands where
// the day began with it, from the minute at which it came there to its
// first leg of a later day. That stand is its night and its day in 1.
//
// A plan with no state for such an aircraft loses its defects. The open
// ones are gone on the next morning: they are never closed, and their work
// is never costed. Those that the night before closed are in no list on
// the day of the stand, and their cost is in no count of that day.
//
// So an aircraft that stands with a defect has a night of its own
// (NightState.Stood). A maintenance station where it stands does the work
// in that stand, as in a night (nightWork), and the next day has what the
// stand closed and what is still open (checksAfter). The aircraft is
// in the list of the carrier's defects on the day of its stand, and a seat
// can choose for 1 of them (FixDefect). No leg waits for a stand: an
// aircraft with no leg has no limit to hold, and the desk routes no such
// aircraft to a station on that day.

// nextLegs is the legs of a line on the first day after the plan's day
// that has one, from the legs of its week.
func (p *Plan) nextLegs(week []world.Flight) []world.Flight {
	for i := 1; i < 7; i++ {
		day := p.Calendar.AddDate(0, 0, i)
		var legs []world.Flight
		for _, f := range week {
			if fliesOn(f, day) {
				legs = append(legs, f)
			}
		}
		if len(legs) > 0 {
			return legs
		}
	}
	// A leg with no day of the week is on no day.
	return week
}

// leaveStood gives each aircraft that has no leg on the day, and has a
// defect, its stand, when the day is built.
func (p *Plan) leaveStood(m *world.Manifest) {
	p.rotMu.Lock()
	all := p.rotAll
	p.rotMu.Unlock()
	// The lines of the schedule with each leg of the week.
	for lk, week := range rotations(m, nil) {
		if len(all[lk]) == 0 {
			p.stand(lk, week)
		}
	}
	p.stands = stoodLines(p.night)
}

// stand works the stand of 1 aircraft that has no leg on the day, from
// the legs of its week. An aircraft with no defect has no stand.
//
// The aircraft stands where the day began with it: where the day before
// left it when that is not where its next leg leaves, and where its next
// leg leaves when it is in place. It came there before the day began, and
// the plan of the day has its stand as far as the minute of the next day
// at which that leg leaves, also when the leg is of a later day: the next
// day goes on with the same stand. The work of the day does not begin
// before the first minute of the day. The hours before it were those of
// the day before, which used what it could of them.
func (p *Plan) stand(lk string, week []world.Flight) {
	c := p.checkOf(lk, nil)
	if len(c.Defects)+len(c.Closed) == 0 {
		return
	}
	next := p.nextLegs(week)
	carrier := next[0].Carrier
	at, dep := next[0].From, next[0].DepMin
	if s, ok := p.starts[lk]; ok {
		// It is out of place. It flies its line from the leg that leaves
		// the airport where it is, or it is ferried: a ferry can leave at
		// the first minute of the day (nightCheck).
		at, dep = s, p.od.Begins(carrier)
		for _, f := range next {
			if f.From == at {
				dep = f.DepMin
				break
			}
		}
	}
	n := NightState{Tail: lk[strings.Index(lk, "/")+1:], At: at, Since: c.Since, Days: c.Days, Stood: true}
	if p.station(carrier, at) {
		n.Place = at
	}
	if len(c.Defects) > 0 {
		// The stand began on a day before, when the aircraft had flown 1
		// day fewer (standOf).
		_, n.Open, n.Closed, n.Used = p.nightWork(carrier, n.Place, c.Since, 24*60+dep, c.Days-1, max(c.Used, p.od.Begins(carrier)-c.Since), false, c.Defects)
	}
	if p.night == nil {
		p.night = map[string]NightState{}
	}
	if p.maint == nil {
		p.maint = map[string]MaintState{}
	}
	p.night[lk] = n
	// The defects of the day: those that the night before closed, and
	// those that are open in the stand.
	p.maint[lk] = MaintState{Defects: append(append([]Defect(nil), c.Closed...), c.Defects...)}
}

// stoodLines is the lines of each carrier whose aircraft stands the day, in
// order, from the nights of a day.
func stoodLines(night map[string]NightState) map[string][]string {
	var out map[string][]string
	for lk, n := range night {
		if !n.Stood {
			continue
		}
		if out == nil {
			out = map[string][]string{}
		}
		carrier := lk[:strings.Index(lk, "/")]
		out[carrier] = append(out[carrier], lk)
	}
	for _, list := range out {
		sort.Strings(list)
	}
	return out
}
